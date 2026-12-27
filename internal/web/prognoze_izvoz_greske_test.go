package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/xlsxw"
)

type sitoIzvozaKvar struct{}

func (sitoIzvozaKvar) ProsijOcitanja(context.Context, string, []models.Reading) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("kvar sita u testu")
}

// Kad se satna mjerenja ili godišnje vrijednosti iz arhive ne daju pročitati,
// Excel izvoz to mora napisati u naslovu grafa i na listu godišnjih vrijednosti.
func TestExcelIzvozPiseGreskuCitanjaGrafovaIGodisnjih(t *testing.T) {
	izdanoSat := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	putProg := bazaPrognozaIzmisljena(t, izdanoSat)
	c, err := OtvoriPrognoze(putProg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// Zatvorena arhiva za godišnje vrijednosti.
	koren := t.TempDir()
	bazaArh := filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := arhiva.Upisi(koren, "sliv", "s-donja", "hv-uzivo", "vodostaj", "dnevni", []arhiva.Redak{
		{Vrijeme: time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC), Vrijednost: 150},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(koren, bazaArh, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	arh, err := repository.OpenArhiva(bazaArh)
	if err != nil {
		t.Fatal(err)
	}
	arh.Close() // zatvorena arhiva -> greška čitanja godišnjih vrijednosti

	o := novaOkolinaSastavljaca(t)
	if _, err := o.baza.Exec(`UPDATE stations SET code = 's-donja', name = 'Donja Rijeka', watercourse = 'Dunav' WHERE id = ?`, o.letva.ID.String()); err != nil {
		t.Fatal(err)
	}

	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, o.stations)
	h.SetReadings(o.readings)
	h.sitoIzvoza = func() SitoIzvoza { return sitoIzvozaKvar{} }
	h.arhiva = func() *repository.ArhivaRepository { return arh }

	dnevnik := hvatajDnevnik(t)
	w := izvezi(h, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	txt := tekstZipa(t, w.Body.Bytes())
	if !strings.Contains(txt, "mjerenja se nisu dala pročitati") {
		t.Errorf("u naslovu grafa nema napomene da se mjerenja nisu dala pročitati")
	}
	if !strings.Contains(txt, "Podaci iz arhive trenutačno se nisu dali pročitati za: Donja Rijeka") {
		t.Errorf("na listu godišnjih vrijednosti nema poruke da se arhiva nije dala pročitati")
	}
	if strings.Contains(txt, "kvar sita u testu") || strings.Contains(txt, "database is closed") {
		t.Errorf("sirova greška baze procurila u Excel")
	}
	if !strings.Contains(dnevnik.String(), "kvar sita u testu") {
		t.Errorf("greška mjerenja nije zapisana u dnevnik: %q", dnevnik.String())
	}
}

// Kad se izdanja ne daju pročitati iz baze prognoza, izdanja.csv se ne preuzima,
// nego se korisnik vraća na stranicu O prognozi s porukom, a uzrok ide u dnevnik.
// Kad je sve pročitano, CSV ostaje isti do slova.
func TestIzvozIzdanjaCSVGreskaIDoSlova(t *testing.T) {
	put := filepath.Join(t.TempDir(), "p.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(db, []prognoza.Izdana{
		{Letva: "s-donja", Velicina: "vodostaj", Izdano: 496832, Ciljni: 496832, Vrijednost: 100, Dolje: 100, Gore: 100, Model: "lanac-1"},
		{Letva: "s-donja", Velicina: "vodostaj", Izdano: 496832, Ciljni: 496856, Vrijednost: 105.4, Dolje: 100, Gore: 111, Model: "lanac-1"},
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	h := &PrognozeHandler{citac: func() *CitacPrognoza { return c }}

	// 1. Kad je sve pročitano, datoteka ostaje ista do slova (osim izvezeno_utc koje čitamo iz retka).
	recOK := httptest.NewRecorder()
	h.IzvoziIzdanja(recOK, httptest.NewRequest(http.MethodGet, "/prognoze/izdanja.csv?od=2026-09-01&do=2026-09-30", nil))
	if recOK.Code != http.StatusOK {
		t.Fatalf("ispravan CSV: status %d", recOK.Code)
	}
	linije := strings.Split(strings.TrimSuffix(recOK.Body.String(), "\n"), "\n")
	if len(linije) != 3 {
		t.Fatalf("očekivana 3 retka, dobio %d: %q", len(linije), recOK.Body.String())
	}
	wantGlava := "\ufeffizdano_utc;letva;velicina;ciljni_utc;doseg_h;prognoza;dolje;gore;model;iz_krivulje;izmjereno;razlog;izvezeno_utc"
	if linije[0] != wantGlava {
		t.Errorf("zaglavlje:\n %q\nželim:\n %q", linije[0], wantGlava)
	}
	polja1 := strings.Split(linije[1], ";")
	polja2 := strings.Split(linije[2], ";")
	if got := strings.Join(polja1[:12], ";"); got != "2026-09-05 08:00;s-donja;vodostaj;2026-09-05 08:00;0;100;100;100;lanac-1;ne;;" {
		t.Errorf("redak 1 do slova: %q", got)
	}
	if got := strings.Join(polja2[:12], ";"); got != "2026-09-05 08:00;s-donja;vodostaj;2026-09-06 08:00;24;105.4;100;111;lanac-1;ne;;" {
		t.Errorf("redak 2 do slova: %q", got)
	}

	// 2. Kad se baza ne da pročitati: nema preuzimanja, poruka na stranici O prognozi, uzrok u dnevniku.
	c.Close()
	dnevnik := hvatajDnevnik(t)
	recErr := httptest.NewRecorder()
	h.IzvoziIzdanja(recErr, httptest.NewRequest(http.MethodGet, "/prognoze/izdanja.csv?od=2026-09-01&do=2026-09-30", nil))
	if recErr.Code != http.StatusSeeOther {
		t.Fatalf("greška CSV: status %d, želim 303 (tijelo=%q)", recErr.Code, recErr.Body.String())
	}
	if cd := recErr.Header().Get("Content-Disposition"); cd != "" {
		t.Errorf("pri grešci ne smije slati Content-Disposition: %q", cd)
	}
	loc := recErr.Header().Get("Location")
	if !strings.HasPrefix(loc, "/prognoze/o-prognozi?") || !strings.Contains(loc, "error=") || strings.Contains(loc, "#") {
		t.Errorf("preusmjeravanje bez poruke na stranici: %q", loc)
	}
	if strings.Contains(loc, "database") {
		t.Errorf("tekst baze procurio u adresu: %q", loc)
	}
	if !strings.Contains(dnevnik.String(), "database is closed") {
		t.Errorf("uzrok nije zapisan u dnevnik: %q", dnevnik.String())
	}

	// Stranica O prognozi prikazuje tu poruku iz upita.
	m := h.metoda(httptest.NewRequest(http.MethodGet, loc, nil))
	if !strings.Contains(m.ErrorMessage, "ne daju pročitati") {
		t.Errorf("O prognozi ne prenosi ErrorMessage: %q", m.ErrorMessage)
	}

	// nil čitač i razdoblje dulje od godine dana.
	var nilC *CitacPrognoza
	if iz, err := nilC.Izdanja(time.Now().Add(-time.Hour), time.Now()); iz != nil || err != nil {
		t.Errorf("nil Izdanja: %v %v", iz, err)
	}
	od, do := razdobljeIzdanja(httptest.NewRequest(http.MethodGet, "/prognoze/izdanja.csv?od=2020-01-01&do=2026-09-30", nil))
	if do.Sub(od) > 366*24*time.Hour {
		t.Errorf("razdoblje dulje od godine nije ograničeno: %v", do.Sub(od))
	}
}

// Djelomična greška godišnjih vrijednosti: čitljiva letva stoji u tablici,
// a tumač lista navodi letvu koja se nije dala pročitati; bez greške i bez
// podataka list se ne stvara.
func TestListGodisnjihDjelomicnaGreska(t *testing.T) {
	k := &xlsxw.Knjiga{}
	letve := []letvaGrafa{{kod: "s-gornja", ime: "Gornji Most"}, {kod: "s-donja", ime: "Donja Rijeka"}}
	po := map[string][]repository.GodinaVodostaja{
		"s-gornja": {{Godina: 2024, Srednjak: 120, Min: 80, Max: 240, Dana: 365, ImaVrijednost: true}},
	}
	listSkupineGodisnjih(k, ZaglavljeIzvoza{}, "Dunav", letve, po, map[string]bool{"s-donja": true}, godisnjiVodostajiVrsta)
	// Skupina bez podataka i bez greške ne dodaje novi list.
	listSkupineGodisnjih(k, ZaglavljeIzvoza{}, "Prazna", letve, nil, nil, godisnjiVodostajiVrsta)
	if len(k.Listovi) != 1 {
		t.Fatalf("očekivan 1 list, dobio %d", len(k.Listovi))
	}
	var b bytes.Buffer
	if err := k.Zapisi(&b); err != nil {
		t.Fatal(err)
	}
	txt := tekstZipa(t, b.Bytes())
	if !strings.Contains(txt, "Podaci iz arhive nisu se dali pročitati za: Donja Rijeka.") || !strings.Contains(txt, "Gornji Most") {
		t.Errorf("djelomična greška godišnjih: nedostaje napomena ili čitljiva letva")
	}
}

// Kad je sve pročitano za Excel graf i godišnje vrijednosti, u datoteci nema
// nikakve napomene o grešci čitanja.
func TestExcelIzvozCistKadJeSveProcitano(t *testing.T) {
	k := &xlsxw.Knjiga{}
	g := letvaGrafa{kod: "s-donja", ime: "Donja Rijeka", izmjereno: make([]float64, GrafUnatragSati+GrafNaprijedSati+1),
		prognoza: make([]float64, GrafUnatragSati+GrafNaprijedSati+1), dolje: make([]float64, GrafUnatragSati+GrafNaprijedSati+1),
		gore: make([]float64, GrafUnatragSati+GrafNaprijedSati+1)}
	g.prognoza[GrafUnatragSati+1] = 120
	gr := grafLetve(g, make([]float64, GrafUnatragSati+GrafNaprijedSati+1), 1, 0)
	if gr.Naslov != "Donja Rijeka" {
		t.Errorf("čist naslov grafa promijenjen: %q", gr.Naslov)
	}
	listGrafova(k, ZaglavljeIzvoza{}, PrognozePageData{Izdano: "4.11.2026. u 09:00", IzdanoSat: 498272}, []letvaGrafa{g})
	var b bytes.Buffer
	if err := k.Zapisi(&b); err != nil {
		t.Fatal(err)
	}
	txt := tekstZipa(t, b.Bytes())
	if strings.Contains(txt, "nisu dala pročitati") || strings.Contains(txt, "nisu dali pročitati") {
		t.Errorf("lažna napomena o grešci u čistom izvozu")
	}
}
