package web

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// bazaPrognozaIzmišljena stvara bazu s jednim izdanjem dviju izmišljenih letvi.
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

// hvatajDnevnik preusmjerava log.Printf u spremnik dok test traje.
func hvatajDnevnik(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(stari) })
	return &buf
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

// Kad se ne daju pročitati samo dnevne prognoze, stranica i izvoz to javljaju
// umjesto da prikažu izdanje kao da u njemu dnevnih prognoza nema.
func TestPrognozeGreskaCitanjaDnevnih(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE dnevne`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "")
	if !data.Nema {
		t.Fatalf("kad se dnevne ne daju pročitati stranica ne smije glumiti da ih nema; letvi=%d", len(data.Letve))
	}
	if !strings.Contains(data.Razlog, "ne daju pročitati") || !strings.Contains(data.Razlog, "Pokušaj ponovno") {
		t.Errorf("poruka za nečitljive dnevne: %q", data.Razlog)
	}
	if strings.Contains(data.Razlog, "no such table") {
		t.Errorf("tekst baze procurio korisniku: %q", data.Razlog)
	}
	if !strings.Contains(dnevnik.String(), "no such table") {
		t.Errorf("uzrok nije zapisan u dnevnik programa: %q", dnevnik.String())
	}

	w := izvezi(h, "")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("izvoz s nečitljivim dnevnima: status %d, želim 500 (%s)", w.Code, w.Body.String())
	}
}

// Kad se upozorenja izdanja ne daju pročitati, stranica to jasno kaže i
// zapisuje grešku u dnevnik, umjesto da tvrdi da ih stariji program ne šalje.
func TestPrognozeGreskaCitanjaUpozorenja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE izdanja`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	dnevnik := hvatajDnevnik(t)
	data := PrognozePageData{IzdaoCvor: "cvor-udaljeni"}
	upozorenjaStranice(&data, c, satOdEpohe(izdano), satOdEpohe(izdano), nil)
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

// PrvoIzdanje, IzdanjeDo, bezRanijeg i ranijiIzvoz razlikuju praznu bazu,
// starije izdanje i grešku čitanja pojedinih tablica.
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

	// Greška čitanja upozorenja i dnevnih u nadjiRanije te ranijiIzvoz.
	for _, tablica := range []string{"izdanja", "dnevne"} {
		put := bazaPrognozaIzmisljena(t, izdano)
		db, err := prognoza.Otvori(put)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`DROP TABLE ` + tablica); err != nil {
			t.Fatal(err)
		}
		db.Close()
		c, err := OtvoriPrognoze(put)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if _, ok, err := nadjiRanije(c, trazeno); ok || err == nil {
			t.Errorf("nadjiRanije bez tablice %s: ok=%v err=%v", tablica, ok, err)
		}
		if tablica == "dnevne" {
			// nizoviIzdanja bilježi grešku čitanja dnevnih i ne pada.
			h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
			_, letve, err := c.Pregled()
			if err != nil {
				t.Fatal(err)
			}
			n := h.nizoviIzdanja(context.Background(), c, trazeno, letve, nil)
			if len(n.nizovi) == 0 {
				t.Error("nizoviIzdanja bez tablice dnevne ostao bez satnog niza")
			}
		}
		if tablica == "izdanja" {
			// ranijiIzvoz kad nadjiRanije javi grešku upisuje poruku greške.
			// Postavimo tablicu izdanja samo nakon PocetciZapisa? Ako je izdanja
			// pala, PocetciZapisa vraća false; zato provjeravamo s tablicom dnevne
			// na ranijiIzvoz samo ako PocetciZapisa radi, a ovdje provjerimo direktno
			// na zatvorenoj bazi u zahtjevRanijeg (već gore) i na bazi s izdanja
			// pokvarenim JSON-om!
			putJson := bazaPrognozaIzmisljena(t, izdano)
			dbj, err := prognoza.Otvori(putJson)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := prognoza.SpremiZapisIzdanja(dbj, prognoza.ZapisIzdanja{Izdano: izdano, Cvor: "cvor-a", Nastalo: trazeno}); err != nil {
				t.Fatal(err)
			}
			if _, err := dbj.Exec(`UPDATE izdanja SET upozorenja = '{los-json' WHERE izdano = ?`, izdano); err != nil {
				t.Fatal(err)
			}
			dbj.Close()
			cj, err := OtvoriPrognoze(putJson)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cj.Close() })
			hj := NewPrognozeHandler(nil, func() *CitacPrognoza { return cj }, nil)
			r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke?dan=2026-11-04&sat=9", nil)
			iz := hj.ranijiIzvoz(r)
			if !strings.Contains(iz.Poruka, "ne da pročitati") {
				t.Errorf("ranijiIzvoz s pokvarenim upozorenjima: %q", iz.Poruka)
			}
		}
	}
}

// Pomoćnik na zatvorenoj bazi za zadani sat vraća grešku čitanja, a pri grešci
// čitanja upozorenja bilježi je u dnevnik i dalje vraća prognozu.
func TestPomocnikPrognozeGreskeCitanja(t *testing.T) {
	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	put := bazaPrognozaIzmisljena(t, izdano)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	s := &Server{prognoze: c, prognozeH: NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)}
	if _, _, err := s.PrognozePomocnika().citac(satOdEpohe(izdano)); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Errorf("citac za zadani sat na zatvorenoj bazi: %v", err)
	}

	putU := bazaPrognozaIzmisljena(t, izdano)
	dbu, err := prognoza.Otvori(putU)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbu.Exec(`DROP TABLE izdanja`); err != nil {
		t.Fatal(err)
	}
	dbu.Close()
	cu, err := OtvoriPrognoze(putU)
	if err != nil {
		t.Fatal(err)
	}
	defer cu.Close()
	dnevnik := hvatajDnevnik(t)
	su := &Server{prognoze: cu, prognozeH: NewPrognozeHandler(nil, func() *CitacPrognoza { return cu }, nil)}
	if _, err := su.PrognozePomocnika().osnovaIzdanja(context.Background(), time.Time{}); err != nil {
		t.Errorf("osnovaIzdanja bez tablice izdanja ne smije pasti: %v", err)
	}
	if !strings.Contains(dnevnik.String(), "upozorenja se ne daju pročitati") {
		t.Errorf("greška upozorenja pomoćnika nije u dnevniku: %q", dnevnik.String())
	}
}
