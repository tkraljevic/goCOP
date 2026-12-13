package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
)

// stranicaSnimki je stranica s pravim snimačem u privremenoj mapi
func stranicaSnimki(t *testing.T, obrana bool) (*potrosnjaStranica, *potrosnja.Snimac) {
	t.Helper()
	sn := potrosnja.NoviSnimac(filepath.Join(t.TempDir(), "potrosnja"), func() string { return "Laptop za probu" }, "0.0.99-alfa")
	t.Cleanup(sn.Zaustavi)
	h := &potrosnjaStranica{
		tmpl: predlozakStranice(t, "administracija_potrosnja.html"), tmplSnimka: predlozakStranice(t, "administracija_potrosnja_snimka.html"),
		imeRacunala: func() string { return "Laptop za probu" }, ulaz: ulazZaProbu, sad: time.Now,
		snimac: func() *potrosnja.Snimac { return sn }, uObrani: func(context.Context) bool { return obrana },
	}
	return h, sn
}

// zahtjevSnimki šalje zahtjev administratora iz lokalne mreže kroz ogradu stranice
func zahtjevSnimki(t *testing.T, f http.HandlerFunc, metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return zahtjevSnimkiKao(t, kaoAdmin, f, metoda, putanja, obrazac)
}

// zahtjevSnimkiKao šalje zahtjev zadanih uvjeta kroz ogradu stranice
func zahtjevSnimkiKao(t *testing.T, u uvjetiZahtjeva, f http.HandlerFunc, metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := zahtjevPostavki(metoda, putanja, obrazac, u)
	if i := strings.Index(putanja, "/snimke/"); i >= 0 {
		dijelovi := strings.Split(strings.SplitN(putanja[i+len("/snimke/"):], "?", 2)[0], "/")
		r.SetPathValue("ime", dijelovi[0])
		if len(dijelovi) > 1 {
			r.SetPathValue("datoteka", dijelovi[1])
		}
	}
	w := httptest.NewRecorder()
	ogradaPotrosnje(f).ServeHTTP(w, r)
	return w
}

// snimiIPrekini pokrene snimku, prekine je i čeka da se spremi
func snimiIPrekini(t *testing.T, h *potrosnjaStranica, sn *potrosnja.Snimac, obrazac url.Values) potrosnja.Snimka {
	t.Helper()
	w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", obrazac)
	if w.Code != http.StatusSeeOther || !sn.Stanje().Tece {
		t.Fatalf("snimka nije pokrenuta: %d %s", w.Code, w.Header().Get("Location"))
	}
	sn.Zaustavi()
	snimke, err := sn.Snimke()
	if err != nil || len(snimke) == 0 {
		t.Fatalf("%v %+v", err, snimke)
	}
	return snimke[0]
}

func TestDrugaSnimkaDobivaPoruku(t *testing.T) {
	h, sn := stranicaSnimki(t, false)
	if w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("%d", w.Code)
	}
	w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != "Snimka već traje, pričekaj da završi." {
		t.Fatalf("%v", upit)
	}
	// dok teče, brojke nose traku napretka
	b := h.brojkeSada()
	if !b.Snimka.Tece || !strings.HasPrefix(b.Snimka.Recenica, "Snimam 30 sekundi, još ") {
		t.Fatalf("%+v", b.Snimka)
	}
	// stranica u tijeku (crtež 7b): okvir s Prekini vidljiv, gumb za snimanje ugašen
	html := zahtjevSnimki(t, h.prikazi, http.MethodGet, "/administracija/potrosnja", url.Values{}).Body.String()
	if strings.Contains(html, "data-snimka hidden") || !strings.Contains(html, "data-snimi disabled>Snimka u tijeku") {
		t.Fatal("stranica ne pokazuje snimku u tijeku")
	}
	if w := zahtjevSnimki(t, h.prekini, http.MethodPost, "/administracija/potrosnja/prekini", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("prekid %d", w.Code)
	}
	sn.Zaustavi()
	if snimke, err := sn.Snimke(); err != nil || len(snimke) != 1 || !snimke[0].Prekinuta {
		t.Fatalf("%+v", snimke)
	}
}

// U obrani prvi pritisak ne snima nego pita (crtež 7a); snima se s potvrdom
func TestUObraniSnimaTekSPotvrdom(t *testing.T) {
	h, sn := stranicaSnimki(t, true)
	w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/administracija/potrosnja?potvrda=obrana#snimka" || sn.Stanje().Tece {
		t.Fatalf("bez potvrde: %d %s, teče %v", w.Code, w.Header().Get("Location"), sn.Stanje().Tece)
	}
	// stranica s pitanjem
	w = zahtjevSnimki(t, h.prikazi, http.MethodGet, "/administracija/potrosnja?potvrda=obrana", nil)
	if !strings.Contains(w.Body.String(), "Traje obrana od poplava. Snimka usporava program") || !strings.Contains(w.Body.String(), "Snimi ipak") {
		t.Fatal("stranica ne pita prije snimanja u obrani")
	}
	snimka := snimiIPrekini(t, h, sn, url.Values{"potvrda": {"da"}})
	if !snimka.Obrana {
		t.Fatalf("opis ne kaže da je snimano u obrani: %+v", snimka)
	}
}

func TestSnimanjeBezSnimaca(t *testing.T) {
	h, _ := stranicaSnimki(t, false)
	h.snimac = func() *potrosnja.Snimac { return nil }
	w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaBezSnimanja {
		t.Fatalf("%v", upit)
	}
	if b := h.brojkeSada(); b.Snimka.Tece {
		t.Fatal("bez snimača nema snimke")
	}
	if p := h.prikazSnimki(httptest.NewRequest(http.MethodGet, "/", nil)); p.Ukljuceno {
		t.Fatal("bez snimača nema kartice snimki")
	}
}

func TestSnimkaPreuzimanjeSacuvajIBrisanje(t *testing.T) {
	h, sn := stranicaSnimki(t, false)
	snimka := snimiIPrekini(t, h, sn, url.Values{})
	put := "/administracija/potrosnja/snimke/" + snimka.Ime

	// stranica snimke
	w := zahtjevSnimki(t, h.snimka, http.MethodGet, put, nil)
	html := w.Body.String()
	for _, dio := range []string{"Snimka " + datumSnimkeHR(snimka.Pocetak), "obična snimka", "prekinuta", ">Sačuvaj</button>",
		put + "/cpu.pb.gz", put + "/heap.pb.gz", "go tool pprof -http=:8080 cpu-" + snimka.Ime + ".pb.gz", "Obriši snimku"} {
		if !strings.Contains(html, dio) {
			t.Errorf("stranica snimke nema %q", dio)
		}
	}

	// preuzimanje
	w = zahtjevSnimki(t, h.preuzmi, http.MethodGet, put+"/cpu.pb.gz", nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Disposition") != `attachment; filename="cpu-`+snimka.Ime+`.pb.gz"` || w.Body.Len() == 0 {
		t.Fatalf("preuzimanje: %d %q", w.Code, w.Header().Get("Content-Disposition"))
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(sn.Mapa()), "gocop.db"), []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, los := range []string{put + "/opis.json", put + "/../gocop.db", "/administracija/potrosnja/snimke/../cpu.pb.gz",
		"/administracija/potrosnja/snimke/2026-01-01-000000/cpu.pb.gz"} {
		if w := zahtjevSnimki(t, h.preuzmi, http.MethodGet, los, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", los, w.Code)
		}
	}

	// sačuvaj i vrati
	w = zahtjevSnimki(t, h.sacuvaj, http.MethodPost, put+"/sacuvaj", url.Values{"sacuvana": {"da"}})
	if _, upit := preusmjerenje(t, w); upit.Get("success") != "Snimka je sačuvana: ne briše se sama." {
		t.Fatalf("%v", upit)
	}
	if s, err := sn.Snimka(snimka.Ime); err != nil || !s.Sacuvana {
		t.Fatal("nije sačuvana")
	}
	if html := zahtjevSnimki(t, h.snimka, http.MethodGet, put, nil).Body.String(); !strings.Contains(html, ">Vrati u obične</button>") {
		t.Fatal("sačuvana snimka nema „Vrati u obične”")
	}
	stranica := zahtjevSnimki(t, h.prikazi, http.MethodGet, "/administracija/potrosnja", nil).Body.String()
	for _, dio := range []string{"Zadnje snimke", "Sačuvane snimke", `href="` + put + `"`, "1 snimka · ", "Od toga 1 sačuvana, "} {
		if !strings.Contains(stranica, dio) {
			t.Errorf("stranica nema %q", dio)
		}
	}
	zahtjevSnimki(t, h.sacuvaj, http.MethodPost, put+"/sacuvaj", url.Values{"sacuvana": {"ne"}})
	if s, err := sn.Snimka(snimka.Ime); err != nil || s.Sacuvana {
		t.Fatal("nije vraćena u obične")
	}

	// brisanje
	w = zahtjevSnimki(t, h.obrisi, http.MethodPost, put+"/obrisi", url.Values{})
	if _, upit := preusmjerenje(t, w); !strings.HasSuffix(upit.Get("success"), " je obrisana.") {
		t.Fatalf("%v", upit)
	}
	w = zahtjevSnimki(t, h.snimka, http.MethodGet, put, nil)
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaNemaSnimke {
		t.Fatalf("obrisana snimka: %v", upit)
	}
	w = zahtjevSnimki(t, h.obrisi, http.MethodPost, put+"/obrisi", url.Values{})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaNemaSnimke {
		t.Fatalf("drugo brisanje: %v", upit)
	}
}

func TestTrakaSnimanja(t *testing.T) {
	if b := snimkaUTijeku(nil, time.Now()); b.Tece {
		t.Fatal("bez snimača")
	}
	for _, x := range []struct {
		n    int
		want string
	}{{1, "1 sekundu"}, {3, "3 sekunde"}, {30, "30 sekundi"}} {
		if got := sekundiHR(time.Duration(x.n) * time.Second); got != x.want {
			t.Errorf("%q, želim %q", got, x.want)
		}
	}
	if got := datumSnimkeHR(time.Date(2026, 12, 2, 14, 45, 0, 0, models.Zagreb)); got != "2. 12. 2026. u 14:45" {
		t.Fatal(got)
	}
	opis := opisSnimkeHR(potrosnja.Snimka{Procesor: 9900 * time.Millisecond, Trajanje: 12 * time.Second, Prekinuta: true, Obrana: true})
	if opis != "Program je u tom vremenu potrošio 9,9 s procesorskog vremena. Snimka je prekinuta nakon 12 s. Za vrijeme snimke trajala je obrana od poplava." {
		t.Fatal(opis)
	}
}

// Kad disk ne da, poruka kaže što se nije dogodilo, bez teksta greške
func TestSnimkaKadDiskNeDa(t *testing.T) {
	// snimka se ne pokreće kad je na mjestu mape snimki datoteka
	h, sn := stranicaSnimki(t, false)
	if err := os.WriteFile(sn.Mapa(), []byte("nije mapa"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := zahtjevSnimki(t, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaNijePokrenuta {
		t.Fatalf("%v", upit)
	}

	h, sn = stranicaSnimki(t, false)
	snimka := snimiIPrekini(t, h, sn, url.Values{})
	put := "/administracija/potrosnja/snimke/" + snimka.Ime
	opis := filepath.Join(sn.Mapa(), "opis-"+snimka.Ime+".json")
	if err := os.Chmod(opis, 0o400); err != nil {
		t.Fatal(err)
	}
	w = zahtjevSnimki(t, h.sacuvaj, http.MethodPost, put+"/sacuvaj", url.Values{"sacuvana": {"da"}})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaNijePromijenjena {
		t.Errorf("čuvanje: %v", upit)
	}
	if err := os.Chmod(opis, 0o600); err != nil {
		t.Fatal(err)
	}
	// mapa s datotekom na mjestu snimke memorije ne da se maknuti
	memorija := filepath.Join(sn.Mapa(), "heap-"+snimka.Ime+".pb.gz")
	if err := os.Remove(memorija); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(memorija, "unutra"), 0o700); err != nil {
		t.Fatal(err)
	}
	w = zahtjevSnimki(t, h.obrisi, http.MethodPost, put+"/obrisi", url.Values{})
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaNijeObrisana {
		t.Errorf("brisanje: %v", upit)
	}
}

func TestPrekidIStranicaBezSnimke(t *testing.T) {
	h, _ := stranicaSnimki(t, false)
	w := zahtjevSnimki(t, h.prekini, http.MethodPost, "/administracija/potrosnja/prekini", url.Values{})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/administracija/potrosnja#snimka" {
		t.Fatalf("prekid bez snimke: %d %s", w.Code, w.Header().Get("Location"))
	}
	h.snimac = bezSnimaca
	w = zahtjevSnimki(t, h.snimka, http.MethodGet, "/administracija/potrosnja/snimke/2026-12-02-144500", nil)
	if _, upit := preusmjerenje(t, w); upit.Get("error") != porukaBezSnimanja {
		t.Fatalf("%v", upit)
	}
}

// Kad vrijeme snimke istekne, a snimka se još sprema, traka to kaže; stranica
// snimke javi grešku kad se ne može ispisati
func TestSpremanjeIStranicaSnimkeKadVezaPadne(t *testing.T) {
	h, sn := stranicaSnimki(t, false)
	snimka := snimiIPrekini(t, h, sn, url.Values{})
	if _, err := sn.Pocni(false); err != nil {
		t.Fatal(err)
	}
	if b := snimkaUTijeku(sn, time.Now().Add(time.Minute)); !b.Tece || b.Recenica != "Spremam snimku." || b.Postotak != 100 {
		t.Fatalf("%+v", b)
	}
	sn.Zaustavi()
	r := zahtjevPostavki(http.MethodGet, "/administracija/potrosnja/snimke/"+snimka.Ime, nil, kaoAdmin)
	r.SetPathValue("ime", snimka.Ime)
	w := &pisacKojiPada{zaglavlja: http.Header{}}
	h.snimka(w, r)
	if w.kod != http.StatusInternalServerError {
		t.Fatalf("%d", w.kod)
	}
}

// Globalni administrator svojim očima kroz tunel otvara stranicu, gleda
// brojke, snima i preuzima snimku (Odluke (13. 12. 2026.))
func TestPotrosnjaIzvanaZaAdministratora(t *testing.T) {
	h, sn := stranicaSnimki(t, false)
	tunel := kaoAdmin
	tunel.adresa, tunel.tunel = adresaTunela, true

	if w := zahtjevSnimkiKao(t, tunel, h.prikazi, http.MethodGet, "/administracija/potrosnja", nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "Laptop za probu") {
		t.Fatalf("prikaz kroz tunel: %d", w.Code)
	}
	if w := zahtjevSnimkiKao(t, tunel, h.brojke, http.MethodGet, "/administracija/potrosnja/brojke", nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"procesor":"6 %"`) {
		t.Fatalf("brojke kroz tunel: %d %s", w.Code, w.Body.String())
	}
	if w := zahtjevSnimkiKao(t, tunel, h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{}); w.Code != http.StatusSeeOther ||
		!sn.Stanje().Tece {
		t.Fatalf("snimi kroz tunel: %d, snimka teče %v", w.Code, sn.Stanje().Tece)
	}
	if w := zahtjevSnimkiKao(t, tunel, h.prekini, http.MethodPost, "/administracija/potrosnja/prekini", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("prekini kroz tunel: %d", w.Code)
	}
	sn.Zaustavi() // čeka da se prekinuta snimka spremi
	snimke, err := sn.Snimke()
	if err != nil || len(snimke) != 1 {
		t.Fatalf("snimki: %d %v", len(snimke), err)
	}
	put := "/administracija/potrosnja/snimke/" + snimke[0].Ime + "/cpu.pb.gz"
	if w := zahtjevSnimkiKao(t, tunel, h.preuzmi, http.MethodGet, put, nil); w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Fatalf("preuzimanje kroz tunel: %d", w.Code)
	}
}

// Izvana tuđim očima i bez prava administratora stranica i dalje ne radi:
// ni prikaz, ni brojke, ni snimanje, ni preuzimanje
func TestPotrosnjaIzvanaOdbijena(t *testing.T) {
	h, sn := stranicaSnimki(t, false)
	snimka := snimiIPrekini(t, h, sn, url.Values{})
	put := "/administracija/potrosnja/snimke/" + snimka.Ime + "/cpu.pb.gz"
	for _, x := range uvjetiPotrosnje() {
		if x.poruka == "" || !x.u.tunel {
			continue
		}
		for _, ruta := range []struct {
			f               http.HandlerFunc
			metoda, putanja string
			obrazac         url.Values
		}{
			{h.prikazi, http.MethodGet, "/administracija/potrosnja", nil},
			{h.brojke, http.MethodGet, "/administracija/potrosnja/brojke", nil},
			{h.snimi, http.MethodPost, "/administracija/potrosnja/snimi", url.Values{}},
			{h.preuzmi, http.MethodGet, put, nil},
		} {
			w := zahtjevSnimkiKao(t, x.u, ruta.f, ruta.metoda, ruta.putanja, ruta.obrazac)
			if w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != x.poruka {
				t.Errorf("%s, %s: %d %q", x.opis, ruta.putanja, w.Code, w.Body.String())
			}
		}
	}
	if sn.Stanje().Tece {
		t.Error("odbijeni zahtjev je pokrenuo snimku")
	}
}
