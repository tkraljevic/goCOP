package web

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
)

// bazaPrognozaIzmisljena stvara bazu s jednim izdanjem dviju izmišljenih letvi.
func bazaPrognozaIzmisljena(t *testing.T, izdano int64) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pojasi := []prognoza.Pojas{
		{Letva: "s-donja", Velicina: "vodostaj", Od: -100, Do: 500, Rasap: 7,
			Ulazi: []prognoza.Ulaz{{Letva: "s-gornja", Velicina: "vodostaj", PomakH: 6, Sirina: 3, Nagib: 0.9}}},
	}
	if err := prognoza.Spremi(db, pojasi, "proba"); err != nil {
		t.Fatal(err)
	}
	var izdane []prognoza.Izdana
	for _, letva := range []string{"s-donja", "s-gornja"} {
		for sat := int64(0); sat <= 48; sat++ {
			v := 110 + float64(sat)
			izdane = append(izdane, prognoza.Izdana{
				Letva: letva, Velicina: "vodostaj", Izdano: izdano, Ciljni: izdano + sat,
				Vrijednost: v, Dolje: v - 4, Gore: v + 4, Model: "proba",
			})
		}
	}
	if err := prognoza.SpremiIzdane(db, izdane); err != nil {
		t.Fatal(err)
	}
	return put
}

// citacBezTablice briše tablicu iz baze prognoza i otvara je za čitanje: tako
// se ne da pročitati samo jedan dio izdanja.
func citacBezTablice(t *testing.T, put, tablica string) *CitacPrognoza {
	t.Helper()
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE ` + tablica); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// uhvacenDnevnik čuva zapise dnevnika programa za provjeru u testu. Zaključava
// se jer u njega mogu pisati i poslovi koje je stranica ostavila u pozadini.
type uhvacenDnevnik struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (d *uhvacenDnevnik) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.Write(p)
}

func (d *uhvacenDnevnik) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.String()
}

// Reset briše dosad uhvaćene retke dnevnika.
func (d *uhvacenDnevnik) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.b.Reset()
}

// hvatajDnevnik preusmjerava log.Printf u spremnik dok test traje.
func hvatajDnevnik(t *testing.T) *uhvacenDnevnik {
	t.Helper()
	d := &uhvacenDnevnik{}
	stari := log.Writer()
	log.SetOutput(d)
	t.Cleanup(func() { log.SetOutput(stari) })
	return d
}

// Kad se baza prognoza ne da pročitati, stranica i izvoz ne smiju tvrditi da
// nijedna prognoza još nije izdana, nego javljaju grešku, nude novi pokušaj i
// bilježe uzrok u dnevnik programa.
func TestPrognozeGreskaCitanjaBaze(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	c.Close() // zatvorena veza simulira kvar čitanja baze

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	r := httptest.NewRequest(http.MethodGet, "/prognoze?sektor=Z", nil)
	data := h.podaci(r, "")
	if !data.Nema {
		t.Fatal("očekivano data.Nema = true")
	}
	if strings.Contains(data.Razlog, "Nijedna prognoza još nije izdana") {
		t.Errorf("pri grešci čitanja ne smije pisati da nijedna nije izdana: %q", data.Razlog)
	}
	if !strings.Contains(data.Razlog, "ne da pročitati") || !strings.Contains(data.Razlog, "Pokušaj ponovno") {
		t.Errorf("poruka ne kaže da se ne da pročitati uz novi pokušaj: %q", data.Razlog)
	}
	if strings.Contains(data.Razlog, "sql:") {
		t.Errorf("tekst baze procurio korisniku: %q", data.Razlog)
	}
	if !strings.Contains(dnevnik.String(), "prognoze:") {
		t.Errorf("uzrok nije zapisan u dnevnik programa: %q", dnevnik.String())
	}

	// HTML stranice nudi novi pokušaj, bez teksta za praznu bazu.
	data.CurrentUser = &models.User{FullName: "Iva Ivić"}
	html := iscrtaj(t, "prognoze.html", data)
	if !strings.Contains(html, "Pokušaj ponovno") || !strings.Contains(html, "/prognoze?sektor=Z") {
		t.Errorf("stranica ne nudi poveznicu za novi pokušaj")
	}
	if strings.Contains(html, "Prognoza se uvijek može izračunati iznova") {
		t.Errorf("pri grešci čitanja prikazana poruka za praznu bazu")
	}

	// „O prognozi” tada ne tvrdi da lanac još nije namješten.
	if m := h.metoda(r); !strings.Contains(m.BezLetvi, "ne da pročitati") {
		t.Errorf("O prognozi pri grešci čitanja: %q", m.BezLetvi)
	}

	// Izvoz pri grešci čitanja ne daje 404 ni poruku za praznu bazu.
	w := izvezi(h, "")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("izvoz pri grešci čitanja: status %d, želim 500 (%s)", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Nijedna prognoza još nije izdana") || strings.Contains(w.Body.String(), "sql:") {
		t.Errorf("izvoz pri grešci čitanja: %q", w.Body.String())
	}

	// Raniji izvoz pri grešci čitanja ne daje 404 ni poruku za praznu bazu.
	w = izvezi(h, "?dan=2026-11-04&sat=9")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("raniji izvoz pri grešci čitanja: status %d, želim 500 (%s)", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Nijedna prognoza još nije izdana") {
		t.Errorf("raniji izvoz pri grešci čitanja kaže da nijedna nije izdana: %q", w.Body.String())
	}
}

// Kad se ne daju pročitati samo dnevne prognoze, stranica pokazuje satne, a
// upozorenje i svaki dan kažu da se dnevne ne daju pročitati, ne da ih u
// izdanju nema.
func TestPrognozeGreskaCitanjaDnevnih(t *testing.T) {
	izmisljeniCiljevi(t)
	prognoza.DnevniCiljevi = append(prognoza.DnevniCiljevi, prognoza.DnevniCilj{Letva: "s-donja"})
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c := citacBezTablice(t, put, "dnevne")

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze?sektor=Z", nil), "")
	if data.Nema || data.NeProcitano || len(data.Letve) != 2 {
		t.Fatalf("satne prognoze su sakrivene: Nema=%v letvi=%d %q", data.Nema, len(data.Letve), data.Razlog)
	}
	if !strings.Contains(data.BezDnevnih, "ne daju pročitati") || data.PonovnoURL != "/prognoze?sektor=Z" {
		t.Errorf("upozorenje %q, novi pokušaj %q", data.BezDnevnih, data.PonovnoURL)
	}
	if !strings.Contains(dnevnik.String(), "no such table") {
		t.Errorf("uzrok nije zapisan u dnevnik programa: %q", dnevnik.String())
	}
	i := slices.IndexFunc(data.Letve, func(l LetvaPrognoze) bool { return l.Kod == "s-donja" })
	dani := data.Letve[i].Dani
	if dani[0].Cm == "" || dani[0].Model() != "satni" {
		t.Errorf("prvi dan bez satne prognoze: %+v", dani[0])
	}
	zadnji := dani[len(dani)-1]
	if zadnji.Cm != "" || zadnji.Model() != "nema (dnevni nije pročitan)" ||
		zadnji.ZastoPrazno() != "Dnevna prognoza trenutačno se ne da pročitati, a satna ne seže do ovog dana (+48 h)" {
		t.Errorf("zadnji dan: %q, model %q, %q", zadnji.Cm, zadnji.Model(), zadnji.ZastoPrazno())
	}

	data.CurrentUser = &models.User{FullName: "Iva Ivić"}
	html := iscrtaj(t, "prognoze.html", data)
	for _, want := range []string{"prog-bez-dnevnih", "pa su pokazane samo satne", `href="/prognoze?sektor=Z"`, "Pokušaj ponovno", "prog-kartica",
		"u drugoj boji znači da se dnevni model sad ne da pročitati"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	for _, nema := range []string{"Dnevne prognoze u ovom izdanju nema", "dnevnog modela u tom izdanju", "no such table"} {
		if strings.Contains(html, nema) {
			t.Errorf("na stranici je %q", nema)
		}
	}

	// Graf na stranici letve ima satnu prognozu i kaže zašto dnevne nema;
	// letva koja dnevnu ni inače nema to ne piše.
	if p := h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj"); p == nil || !strings.Contains(p.Upitno, "Dnevna prognoza trenutačno se ne da pročitati") {
		t.Errorf("graf letve: %+v", p)
	}
	if p := h.PrikazZaLetvu(context.Background(), "s-gornja", "vodostaj"); p == nil || p.Upitno != "" {
		t.Errorf("graf letve bez dnevnog modela: %+v", p)
	}
}

// Dan iz satne prognoze uz nepročitanu dnevnu nosi oznaku s u drugoj boji, a
// naslov ne tvrdi da dnevna nije izračunata.
func TestOznakaDanaBezProcitaneDnevne(t *testing.T) {
	o := CelijaDana{Cm: "101", IzSatne: true, DnevneNeprocitane: true}.Oznaka()
	if o.Tekst != "s" || !o.Upozorenje || !strings.Contains(o.Naslov, "ne da pročitati") || strings.Contains(o.Naslov, "izračunata") {
		t.Errorf("oznaka: %+v", o)
	}
}

// Izvoz uz nepročitane dnevne prognoze ima satne, a sažetak i svaki list to
// kažu; kad je sve pročitano, o tome ne piše ništa.
func TestIzvozBezProcitanihDnevnih(t *testing.T) {
	put := bazaDvaIzdanja(t)
	const poruka = "Dnevne prognoze trenutačno se ne daju pročitati"
	if w := izvezi(rukovateljBaze(t, put), ""); w.Code != http.StatusOK || strings.Contains(tekstZipa(t, w.Body.Bytes()), poruka) {
		t.Errorf("izvoz pročitanog izdanja: status %d ili poruka o dnevnima", w.Code)
	}
	citacBezTablice(t, put, "dnevne")
	w := izvezi(rukovateljBaze(t, put), "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz s nečitljivim dnevnima: status %d (%s)", w.Code, w.Body.String())
	}
	tekst := tekstZipa(t, w.Body.Bytes())
	if n := strings.Count(tekst, poruka); n < 2 || !strings.Contains(tekst, "Letve koje imaju samo dnevnu prognozu nisu u ovom izvozu.") {
		t.Errorf("poruka o dnevnima stoji %d puta, želim je u sažetku i na listu", n)
	}
	if strings.Contains(tekst, "dnevni nije izdan") {
		t.Error("izvoz tvrdi da dnevni nije izdan, a nije se dao pročitati")
	}
}

// Ista se greška u dnevnik programa ne zapisuje ponovno odmah, a poslije
// razmakIsteGreske i druga vrsta greške se zapisuju.
func TestDnevnikGresakaBezPonavljanja(t *testing.T) {
	dnevnik := hvatajDnevnik(t)
	var d dnevnikGresaka
	sad := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	d.zapisi(sad, "a", "prva %d", 1)
	d.zapisi(sad.Add(razmakIsteGreske-time.Second), "a", "prva %d", 2)
	d.zapisi(sad, "b", "druga")
	d.zapisi(sad.Add(razmakIsteGreske), "a", "prva %d", 3)
	got := dnevnik.String()
	if !strings.Contains(got, "prva 1") || strings.Contains(got, "prva 2") || !strings.Contains(got, "druga") || !strings.Contains(got, "prva 3") {
		t.Errorf("dnevnik: %q", got)
	}
}

// Dok se dnevne ne daju pročitati, stranica se otvara mnogo puta, a u
// dnevnik programa ide jedan redak.
func TestOtvaranjeStraniceNeZatrpavaDnevnik(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	c := citacBezTablice(t, bazaPrognozaIzmisljena(t, izdano), "dnevne")
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	dnevnik := hvatajDnevnik(t)
	for range 5 {
		if d := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), ""); d.BezDnevnih == "" {
			t.Fatal("stranica ne kaže da se dnevne ne daju pročitati")
		}
	}
	if n := strings.Count(dnevnik.String(), "čitanje dnevnih prognoza"); n != 1 {
		t.Errorf("%d redaka u dnevniku, želim 1: %q", n, dnevnik.String())
	}
}

// Kad se upozorenja izdanja ne daju pročitati, stranica to jasno kaže i
// zapisuje grešku u dnevnik, umjesto da tvrdi da ih stariji program ne šalje.
func TestPrognozeGreskaCitanjaUpozorenja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	c := citacBezTablice(t, bazaPrognozaIzmisljena(t, izdano), "izdanja")

	dnevnik := hvatajDnevnik(t)
	data := PrognozePageData{IzdaoCvor: "cvor-udaljeni"}
	u, zapisano, err := c.Upozorenja(satOdEpohe(izdano))
	primijeniUpozorenjaStranice(&data, u, zapisano, err, satOdEpohe(izdano), satOdEpohe(izdano), nil)
	if len(data.Upozorenja) != 1 || !strings.Contains(data.Upozorenja[0].Sto, "ne daju pročitati") {
		t.Errorf("očekivano upozorenje da se upozorenja ne daju pročitati: %+v", data.Upozorenja)
	}
	for _, n := range data.Napomene {
		if strings.Contains(n.Sto, "stariji program") {
			t.Errorf("greška čitanja prikazana kao stariji program: %+v", n)
		}
	}
	if !strings.Contains(dnevnik.String(), "no such table") {
		t.Errorf("uzrok upozorenja nije zapisan u dnevnik: %q", dnevnik.String())
	}
	// ZaLetvu i PrikazZaLetvu i dalje vraćaju prognozu letve uz zapis u dnevnik.
	if p := c.ZaLetvu("s-donja", "vodostaj"); p == nil {
		t.Error("ZaLetvu ne smije ostati bez prognoze zbog greške čitanja upozorenja")
	}
	var nilC *CitacPrognoza
	if nilC.ZaLetvu("s-donja", "vodostaj") != nil || c.ZaLetvu("nema-takve", "vodostaj") != nil {
		t.Error("ZaLetvu bez baze ili bez letve mora vratiti nil")
	}
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	if p := h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj"); p == nil {
		t.Error("PrikazZaLetvu ne smije ostati bez prognoze zbog greške čitanja upozorenja")
	}
}

// Računalo koje stvarno nema nijednu izdanu prognozu i dalje pokazuje staru
// poruku, bez poruke o grešci čitanja.
func TestPrognozePraznaBazaOstajeIsta(t *testing.T) {
	put := filepath.Join(t.TempDir(), "prazna.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "")
	if !data.Nema || data.Razlog != "Nijedna prognoza još nije izdana." {
		t.Errorf("prazna baza: Nema=%v Razlog=%q", data.Nema, data.Razlog)
	}
	data.CurrentUser = &models.User{FullName: "Iva Ivić"}
	html := iscrtaj(t, "prognoze.html", data)
	if !strings.Contains(html, "Nijedna prognoza još nije izdana.") || !strings.Contains(html, "Prognoza se uvijek može izračunati iznova") {
		t.Errorf("prazna baza HTML se promijenio")
	}
	if strings.Contains(html, "Pokušaj ponovno") {
		t.Errorf("prazna baza ne smije nuditi gumb za grešku čitanja")
	}
	if w := izvezi(h, ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Nijedna prognoza još nije izdana.") {
		t.Errorf("izvoz prazne baze: %d %q", w.Code, w.Body.String())
	}
	if w := izvezi(h, "?dan=2026-11-04&sat=9"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Nijedna prognoza još nije izdana.") {
		t.Errorf("raniji izvoz prazne baze: %d %q", w.Code, w.Body.String())
	}

	// Bez otvorene baze prognoza ostaje poruka da baza nije otvorena.
	bezBaze := NewPrognozeHandler(nil, nil, nil)
	if d := bezBaze.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), ""); !d.Nema || d.NeProcitano || d.Razlog != "Baza prognoza nije otvorena." {
		t.Errorf("bez baze: %+v", d)
	}
}

// PrvoIzdanje, IzdanjeDo i bezRanijeg razlikuju praznu bazu od greške
// čitanja, a Postavke prognoze to i kažu.
func TestRanijeGreskeCitanja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	trazeno := satOdEpohe(izdano)

	var nilCitac *CitacPrognoza
	if _, ok, err := nilCitac.PrvoIzdanje(); ok || err != nil {
		t.Errorf("nil PrvoIzdanje: %v %v", ok, err)
	}
	if _, ok, err := nilCitac.IzdanjeDo(trazeno); ok || err != nil {
		t.Errorf("nil IzdanjeDo: %v %v", ok, err)
	}

	// Zatvorena baza: bezRanijegStatus vraća 500 i zapisuje grešku.
	putZat := bazaPrognozaIzmisljena(t, izdano)
	cZat, err := OtvoriPrognoze(putZat)
	if err != nil {
		t.Fatal(err)
	}
	cZat.Close()
	dnevnik := hvatajDnevnik(t)
	poruka, status := bezRanijegStatus(cZat, trazeno)
	if status != http.StatusInternalServerError || !strings.Contains(poruka, "ne da pročitati") {
		t.Errorf("bezRanijegStatus na zatvorenoj bazi: %d %q", status, poruka)
	}
	if !strings.Contains(dnevnik.String(), "najstarije izdanje") {
		t.Errorf("greška bezRanijeg nije u dnevniku: %q", dnevnik.String())
	}

	// Postavke tada kažu da se ranije prognoze ne daju pročitati, umjesto da
	// odjeljak nestane kao da izdanja nema.
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return cZat }, nil)
	h.SetPostavke(predlozakStranice(t, "prognoze_postavke.html"))
	w := httptest.NewRecorder()
	h.ShowPostavke(w, zahtjevOsobe(http.MethodGet, "/prognoze/postavke", "", &models.UserPermissions{}))
	if html := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(html, "Ranije prognoze trenutačno se ne daju pročitati") ||
		strings.Contains(html, "Pronađi izdanje") {
		t.Errorf("Postavke na zatvorenoj bazi: status %d", w.Code)
	}
}

// Dio ranijeg izdanja koji se ne da pročitati ne zaustavlja izvoz: poruka i
// napomena izvoza kažu što nedostaje, a ne da uz izdanje nije zapisano.
func TestRanijeIzdanjeBezProcitanogDijela(t *testing.T) {
	const upit = "?dan=2026-10-05&sat=10"
	for tablica, slucaj := range map[string]struct{ nedostaje, ostaje []string }{
		"dnevne": {[]string{"pa u izvozu nema: dnevna prognoza."}, []string{"su brojke, upozorenja, kiša po međuslivovima i tuđe prognoze"}},
		"izdanja": {[]string{"pa u izvozu nema: upozorenja; kiša po međuslivovima.", "Ne da se pročitati ni koje je tuđe prognoze izdavač tada imao"},
			[]string{"su brojke i dnevna prognoza"}},
		"kisa_izdanja": {[]string{"pa u izvozu nema: kiša po međuslivovima."}, []string{"su brojke, dnevna prognoza, upozorenja i tuđe prognoze"}},
	} {
		t.Run(tablica, func(t *testing.T) {
			dnevnik := hvatajDnevnik(t)
			put := bazaDvaIzdanja(t)
			citacBezTablice(t, put, tablica)
			h := rukovateljBaze(t, put)
			iz := h.ranijiIzvoz(httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil))
			if iz.URL == "" || iz.Od == "" || strings.Contains(iz.Poruka, "nije zapisano") {
				t.Errorf("odjeljak: %+v", iz)
			}
			w := izvezi(h, upit)
			if w.Code != http.StatusOK {
				t.Fatalf("izvoz: status %d (%s)", w.Code, w.Body.String())
			}
			tekst := tekstZipa(t, w.Body.Bytes())
			for _, want := range slucaj.nedostaje {
				if !strings.Contains(iz.Poruka, want) || !strings.Contains(tekst, want) {
					t.Errorf("nema %q u poruci %q ili u izvozu", want, iz.Poruka)
				}
			}
			for _, want := range append(slucaj.ostaje, ">36<") {
				if !strings.Contains(tekst, want) {
					t.Errorf("u izvozu nema %q", want)
				}
			}
			if !strings.Contains(dnevnik.String(), "no such table") {
				t.Errorf("uzrok nije u dnevniku: %q", dnevnik.String())
			}
		})
	}
}

// Pomoćnik na zatvorenoj bazi vraća grešku čitanja, ne „nije izdana nijedna
// prognoza”. Kad se ne da pročitati samo dio izdanja, prognozu i dalje daje i
// zna što nedostaje.
func TestPomocnikPrognozeGreskeCitanja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	s := &Server{prognoze: c, prognozeH: NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)}
	for _, sat := range []time.Time{{}, satOdEpohe(izdano)} { // zadnje izdanje i zadani sat
		if _, _, err := s.PrognozePomocnika().citac(sat); err == nil || !strings.Contains(err.Error(), "database is closed") {
			t.Errorf("citac za sat %v na zatvorenoj bazi: %v", sat, err)
		}
	}
	dnevnik := hvatajDnevnik(t)
	if sada := satOdEpohe(izdano); !granicaSata(c, sada).Equal(sada) || !s.izdanjePorasta(context.Background(), nil).IsZero() {
		t.Error("zadnje izdanje koje se ne da pročitati ipak je nađeno")
	}
	if n := strings.Count(dnevnik.String(), "database is closed"); n != 2 {
		t.Errorf("uzrok nije u dnevniku: %q", dnevnik.String())
	}

	for tablica, want := range map[string]pomocnik.Izdanje{"izdanja": {UpozorenjaNeprocitana: true}, "dnevne": {DnevneNeprocitane: true}} {
		cu := citacBezTablice(t, bazaPrognozaIzmisljena(t, izdano), tablica)
		su := &Server{prognoze: cu, prognozeH: NewPrognozeHandler(nil, func() *CitacPrognoza { return cu }, nil)}
		o, err := su.PrognozePomocnika().osnovaIzdanja(context.Background(), time.Time{})
		if err != nil {
			t.Fatalf("osnovaIzdanja bez tablice %s ne smije pasti: %v", tablica, err)
		}
		if got := o.zajednicko.Izdanje; got.DnevneNeprocitane != want.DnevneNeprocitane || got.UpozorenjaNeprocitana != want.UpozorenjaNeprocitana {
			t.Errorf("bez tablice %s pomoćnik ne zna što nije pročitano: %+v", tablica, got)
		}
		if !strings.Contains(dnevnik.String(), "no such table: "+tablica) {
			t.Errorf("uzrok za %s nije u dnevniku: %q", tablica, dnevnik.String())
		}
	}
}

// Kad se izdanje prognoze ne da pročitati, graf na stranici letve i dalje
// prikazuje mjerenja, a ispod grafa stoji jedna kratka rečenica da se
// prognoza trenutačno ne da pročitati; za praznu bazu te rečenice nema.
func TestPrikazZaLetvuGreskaCitanjaIzdanja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	put := bazaPrognozaIzmisljena(t, izdano.Unix()/3600)
	c := citacBezTablice(t, put, "izdane")

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	p := h.PrikazZaLetvu(context.Background(), "osijek", "vodostaj")
	if p == nil || len(p.Tocke) != 0 {
		t.Fatalf("očekivan odgovor s porukom bez točaka prognoze, dobiveno: %+v", p)
	}
	if !strings.Contains(dnevnik.String(), "no such table: izdane") {
		t.Errorf("greška čitanja izdanja nije u dnevniku: %q", dnevnik.String())
	}
	if bez := h.PrikazZaLetvu(context.Background(), "s-bez-prognoze", "vodostaj"); bez != nil {
		t.Errorf("letva koju prognoza ne čita ne smije dobiti poruku: %+v", bez)
	}

	g := crtajNizSPrognozom(nizOcitanja(izdano, 24), "vodostaj", nil, nil, p)
	if g == nil || g.ImaPrognozu || len(g.Points) == 0 {
		t.Fatalf("graf mjerenja mora ostati bez crte prognoze: %+v", g)
	}
	if g.PrognozaNatpis != "Prognoza se trenutačno ne da pročitati." {
		t.Errorf("natpis ispod grafa: %q", g.PrognozaNatpis)
	}

	html := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "Iva Ivić"}, ActiveNav: "readings",
		GaugeName: "Donja", Chart: g,
	})
	if !strings.Contains(html, "<svg") || !strings.Contains(html, "Prognoza se trenutačno ne da pročitati.") {
		t.Errorf("stranica letve nema graf ili poruku nepročitane prognoze")
	}
	if strings.Contains(html, "s prognozom") || strings.Contains(html, "graf-legenda") || strings.Contains(html, "graf-odabir") {
		t.Errorf("stranica letve pokazuje legendu prognoze iako prognoza nije pročitana")
	}

	// Prazna baza prognoza (bez izdanja): i dalje vraća nil, bez poruke greške.
	praznaPut := filepath.Join(t.TempDir(), "prazna.db")
	db, err := prognoza.Otvori(praznaPut)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	cPrazna, err := OtvoriPrognoze(praznaPut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cPrazna.Close() })
	hPrazna := NewPrognozeHandler(nil, func() *CitacPrognoza { return cPrazna }, nil)
	if got := hPrazna.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj"); got != nil {
		t.Errorf("prazna baza mora vratiti nil, dobiveno: %+v", got)
	}
}

// Kad se tuđe prognoze ili izbor rezervi ne daju pročitati, stranica Prognoze
// i dalje prikazuje satne prognoze, a uz kartice i u izvozu piše što nije
// pročitano.
func TestPrognozeGreskaCitanjaTudihIRezervi(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	var nilC *CitacPrognoza
	if m, err := nilC.Izbor(satOdEpohe(izdano)); err != nil || len(m) != 0 {
		t.Errorf("nil Izbor: %v %v", m, err)
	}
	if m, err := nilC.Tude("hv", satOdEpohe(izdano)); err != nil || len(m) != 0 {
		t.Errorf("nil Tude: %v %v", m, err)
	}

	for tablica, trazeniTekst := range map[string]string{
		"tude":  "tuđe prognoze",
		"izbor": "podaci o rezervama",
	} {
		put := bazaPrognozaIzmisljena(t, izdano)
		c := citacBezTablice(t, put, tablica)
		dnevnik := hvatajDnevnik(t)
		h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
		data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze?sektor=Z", nil), "")
		if data.Nema || len(data.Letve) != 2 {
			t.Fatalf("%s: satne prognoze ne smiju nestati: Nema=%v letvi=%d", tablica, data.Nema, len(data.Letve))
		}
		if !strings.Contains(dnevnik.String(), "no such table: "+tablica) {
			t.Errorf("%s: greška nije u dnevniku: %q", tablica, dnevnik.String())
		}
		data.CurrentUser = &models.User{FullName: "Iva Ivić"}
		html := iscrtaj(t, "prognoze.html", data)
		if !strings.Contains(html, trazeniTekst) || !strings.Contains(html, "Pokušaj ponovno") {
			t.Errorf("%s: na stranici nedostaje %q ili Pokušaj ponovno", tablica, trazeniTekst)
		}
	}

	// Kad istodobno zakažu i izbor rezervi i tuđe prognoze, oba dijela ulaze
	// u istu rečenicu na stranici i u Excel izvozu, a pomoćnik i dalje radi.
	putOba := bazaPrognozaIzmisljena(t, izdano)
	db, err := prognoza.Otvori(putOba)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE izbor; DROP TABLE tude`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	cOba, err := OtvoriPrognoze(putOba)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cOba.Close() })

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return cOba }, nil)
	data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze?sektor=Z", nil), "")
	const oba = "Trenutačno se ne daju pročitati: podaci o rezervama i kiši, tuđe prognoze."
	if data.BezDijelova != oba {
		t.Errorf("BezDijelova = %q, želim %q", data.BezDijelova, oba)
	}
	w := izvezi(h, "")
	if w.Code != http.StatusOK || !strings.Contains(tekstZipa(t, w.Body.Bytes()), oba) {
		t.Errorf("izvoz bez rezervi i tuđih: status %d", w.Code)
	}
	s := &Server{prognoze: cOba, prognozeH: h}
	if _, err := s.PrognozePomocnika().osnovaIzdanja(context.Background(), time.Time{}); err != nil {
		t.Errorf("pomoćnik osnovaIzdanja: %v", err)
	}
	if _, err := s.PrognozePomocnika().Kisa(context.Background(), time.Time{}); err != nil {
		t.Errorf("pomoćnik Kisa: %v", err)
	}
	if _, err := s.PrognozePomocnika().Skupine(context.Background(), satOdEpohe(izdano)); err == nil || !strings.Contains(err.Error(), "no such table: tude") {
		t.Errorf("pomoćnik Skupine mora javiti da se tuđe prognoze ne daju pročitati: %v", err)
	}
	if !strings.Contains(dnevnik.String(), "no such table: izbor") || !strings.Contains(dnevnik.String(), "no such table: tude") {
		t.Errorf("greške pomoćnika nisu u dnevniku: %q", dnevnik.String())
	}
}

// Kad se polazišta prognoze ne daju pročitati za karticu kiše po slivovima,
// kartica i dalje prikazuje kišu, a uz nju piše da polazišta nisu pročitana.
func TestKisaSlivovaGreskaCitanjaPolazista(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	put := bazaPrognozaIzmisljena(t, izdano.Unix()/3600)

	// Ispravna baza: polazišta se pročitaju bez napomene o grešci.
	cOK, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cOK.Close() })
	sOK := &Server{
		prognoze: cOK,
		kisaSlivova: func(context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
			return []prognoza.StanjeSliva{{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Pragovi: probniPragovi()}},
				map[string][]prognoza.DnevnaIzdana{"s-donja": {{Letva: "s-donja", Izdano: izdano.Unix() / 3600, Dan: 1, Vrijednost: 150}}},
				nil
		},
	}
	if pOK := sOK.podaciKiseSlivova(context.Background()); strings.Contains(pOK.Djelomicno, "Polazišta prognoze") {
		t.Errorf("ispravna baza ne smije imati napomenu o polazištima: %q", pOK.Djelomicno)
	}

	c := citacBezTablice(t, put, "izdane")
	dnevnik := hvatajDnevnik(t)
	s := &Server{
		prognoze: c,
		kisaSlivova: func(context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
			return []prognoza.StanjeSliva{{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Pragovi: probniPragovi()}},
				map[string][]prognoza.DnevnaIzdana{"s-donja": {{Letva: "s-donja", Izdano: izdano.Unix() / 3600, Dan: 1, Vrijednost: 150}}},
				nil
		},
	}
	p := s.podaciKiseSlivova(context.Background())
	if !strings.Contains(p.Djelomicno, "Polazišta prognoze trenutačno se ne daju pročitati") {
		t.Errorf("kartica kiše bez napomene o polazištima: Djelomicno=%q", p.Djelomicno)
	}
	// Drugo otvaranje kartice ne zatrpava dnevnik programa istom greškom.
	_ = s.podaciKiseSlivova(context.Background())
	if n := strings.Count(dnevnik.String(), "no such table: izdane"); n != 1 {
		t.Errorf("greška čitanja polazišta zapisana %d puta, želim 1: %q", n, dnevnik.String())
	}
	// Kad kartica već ima poruku o djelomičnim podacima, napomena o polazištima
	// nadovezuje se iza nje.
	pDjel := kisaSlivovaPodaci{Djelomicno: "Za 1 međusliv podaci trenutačno nisu dostupni."}
	dodajNapomenuPolazista(&pDjel, true)
	if !strings.HasPrefix(pDjel.Djelomicno, "Za 1 međusliv") || !strings.Contains(pDjel.Djelomicno, "Polazišta prognoze trenutačno se ne daju pročitati") {
		t.Errorf("spojena napomena: %q", pDjel.Djelomicno)
	}
}

// Kad u bazi još nema izdanja (pa podaci nisu javili grešku čitanja), a
// tablica namještenih pojasa ili promašaja se ne da pročitati, „O prognozi”
// ne smije tvrditi da lanac još nije namješten, nego javlja grešku čitanja i
// bilježi uzrok u dnevnik programa. Za ispravnu praznu bazu poruka ostaje ista.
func TestMetodaGreskaCitanjaLanca(t *testing.T) {
	praznaBaza := func(t *testing.T) string {
		t.Helper()
		put := filepath.Join(t.TempDir(), "bez_izdanja.db")
		db, err := prognoza.Otvori(put)
		if err != nil {
			t.Fatal(err)
		}
		db.Close()
		return put
	}

	// Ispravna baza bez izdanja i bez lanca: i dalje piše da nema namještenog lanca.
	var nilC *CitacPrognoza
	if p, pr, err := nilC.Namjesteno(); err != nil || p != nil || pr != nil {
		t.Errorf("nil Namjesteno: %v %v %v", p, pr, err)
	}
	cPrazna, err := OtvoriPrognoze(praznaBaza(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cPrazna.Close() })
	hPrazna := NewPrognozeHandler(nil, func() *CitacPrognoza { return cPrazna }, nil)
	if m := hPrazna.metoda(httptest.NewRequest(http.MethodGet, "/prognoze/o-prognozi", nil)); !strings.Contains(m.BezLetvi, "još nema namještenog lanca") {
		t.Errorf("ispravna prazna baza: %q", m.BezLetvi)
	}

	// Bez tablice pojasi ili promasaji (dok je izdane prazna, pa Pregled ne pada):
	// „O prognozi” mora javiti grešku čitanja i zapisati uzrok u dnevnik.
	for _, tablica := range []string{"pojasi", "promasaji"} {
		c := citacBezTablice(t, praznaBaza(t), tablica)
		dnevnik := hvatajDnevnik(t)
		h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
		m := h.metoda(httptest.NewRequest(http.MethodGet, "/prognoze/o-prognozi", nil))
		if strings.Contains(m.BezLetvi, "još nema namještenog lanca") {
			t.Errorf("%s: O prognozi tvrdi da lanac nije namješten pri grešci čitanja: %q", tablica, m.BezLetvi)
		}
		if !strings.Contains(m.BezLetvi, "ne da pročitati") {
			t.Errorf("%s: O prognozi bez poruke o grešci čitanja: %q", tablica, m.BezLetvi)
		}
		if !strings.Contains(dnevnik.String(), "no such table: "+tablica) {
			t.Errorf("%s: greška čitanja nije u dnevniku: %q", tablica, dnevnik.String())
		}
		// Ostali pozivatelji (stanjaModela i racuniModela) ne padaju pri grešci.
		_ = h.stanjaModela()
		_ = h.racuniModela()
	}

	// Lanac je namješten, a samo se rasponi ne daju pročitati: tablica letvi i
	// slika lanca ostaju, uz napomenu na stranici.
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	r := httptest.NewRequest(http.MethodGet, "/prognoze/o-prognozi", nil)
	data, m := h.podaci(r, ""), h.metoda(r)
	if m.BezRaspona != "" {
		t.Errorf("napomena uz ispravnu bazu: %q", m.BezRaspona)
	}
	m.Letve, m.Lanac = nil, nil
	h.popuniPostajeMetode(r, citacBezTablice(t, put, "promasaji"), data, &m)
	if len(m.Letve) == 0 || m.Lanac == nil || m.BezLetvi != "" {
		t.Errorf("tablica i lanac su nestali kad se ne daju pročitati samo rasponi: letvi %d, lanac %v, %q", len(m.Letve), m.Lanac != nil, m.BezLetvi)
	}
	m.CurrentUser = &models.User{FullName: "Iva Ivić"}
	if html := iscrtaj(t, "prognoze_metoda.html", m); !strings.Contains(html, "Raspon se trenutačno ne da pročitati. Pokušaj ponovno.") {
		t.Error("stranica ne kaže da se rasponi ne daju pročitati")
	}
}

// Kad se opcije načina prikaza ne daju pročitati, stranica Prognoze i izvoz
// koriste zadani način prikaza i kratko javljaju da je prikaz zadani jer se
// spremljene opcije ne daju pročitati.
func TestPrognozeGreskaCitanjaOpcijaPrikaza(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(predlozakStranice(t, "prognoze.html"), func() *CitacPrognoza { return c }, nil)
	h.SetOpcije(func(context.Context) (models.Opcije, error) {
		return models.Opcije{}, errors.New("oštećene opcije")
	}, nil)

	w := httptest.NewRecorder()
	r := zahtjevOsobe(http.MethodGet, "/prognoze", "", &models.UserPermissions{})
	h.ShowPrognoze(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("ShowPrognoze: status %d (%s)", w.Code, w.Body.String())
	}
	html := w.Body.String()
	if !strings.Contains(html, "Prikaz je zadani") || !strings.Contains(html, "ne daju pročitati") {
		t.Errorf("stranica ne javlja da je prikaz zadani zbog greške čitanja opcija")
	}
	if strings.Contains(html, "oštećene opcije") {
		t.Errorf("tehnička greška opcija procurila na stranicu")
	}
	if !strings.Contains(dnevnik.String(), "oštećene opcije") {
		t.Errorf("uzrok nije zapisan u dnevnik programa: %q", dnevnik.String())
	}

	// Excel izvoz također nosi kratku poruku o zadanom prikazu.
	wx := izvezi(h, "")
	if wx.Code != http.StatusOK || !strings.Contains(tekstZipa(t, wx.Body.Bytes()), "Prikaz je zadani") {
		t.Errorf("izvoz bez poruke o zadanom prikazu: status %d", wx.Code)
	}
}
