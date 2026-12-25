package kisomjeri

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
)

// izmišljena tablica u obliku stranice letva.voda.hr (grupiranje 0): redak
// po satu, najnoviji gore, prazan sat 23
const tablicaLetve = `<table><tr class="trZaglavljeKolone"><td>Datum i sat</td><td class="tdPostaja" colspan="2">Primjerovo</td></tr>
<tr><td class="tdDatum">15.03.2026. 06</td><td class="tdPostaja">2,70</td><td>8,60</td></tr>
<tr><td class="tdDatum">14.03.2026. 23</td><td class="tdPostaja"></td><td></td></tr>
<tr><td class="tdDatum">14.03.2026. 22</td><td class="tdPostaja">0,30</td><td>5,90</td></tr></table>`

func TestLetva(t *testing.T) {
	var forma string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		forma = r.PostForm.Encode()
		w.Write([]byte(tablicaLetve))
	}))
	defer srv.Close()
	l := &Letva{Adresa: srv.URL, HTTP: srv.Client(), Racun: func() (string, string, bool) { return "k", "l", true },
		Sada: func() time.Time { return time.Date(2026, 3, 15, 7, 0, 0, 0, Zagreb) }}
	m, err := l.Preuzmi(context.Background(), []Postaja{{Code: "dhmz-primjerovo", IzvorSifra: "917", Korak: "satni"}})
	if err != nil {
		t.Fatal(err)
	}
	if forma != "datumDo=15.03.2026&datumOd=13.03.2026&grupiranje=0&postaje=917" {
		t.Errorf("forma %q", forma)
	}
	if len(m) != 2 || m[0].Oborina != 2.7 || !m[0].Kraj.Equal(time.Date(2026, 3, 15, 6, 0, 0, 0, Zagreb)) ||
		m[1].Oborina != 0.3 || m[0].Sati != 1 || m[0].Izvor != "kisomjer-dhmz" {
		t.Errorf("mjerenja %+v", m)
	}
	if _, err := (&Letva{Adresa: srv.URL, Racun: func() (string, string, bool) { return "", "", false }}).Preuzmi(context.Background(), nil); err == nil {
		t.Error("bez računa mora javiti grešku")
	}
}

// Kad funkcija računa uopće nije zadana, preuzimanje odmah vraća grešku
// „nema računa” bez ijednog zahtjeva prema poslužitelju.
func TestLetvaBezFunkcijeRacuna(t *testing.T) {
	poziva := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		poziva++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	l := &Letva{Adresa: srv.URL, HTTP: srv.Client()}
	m, err := l.Preuzmi(context.Background(), []Postaja{{Code: "dhmz-bistra", IzvorSifra: "901", Korak: "satni"}})
	if err == nil || !strings.Contains(err.Error(), "nema računa") {
		t.Fatalf("očekivana greška bez računa, dobiveno: %v", err)
	}
	if len(m) != 0 || poziva != 0 {
		t.Errorf("vraćeno %d mjerenja uz %d poziva, očekivano 0", len(m), poziva)
	}
}

// Korak postaje (satni, 12-satni, dnevni) određuje koliko sati nosi svako
// preuzeto mjerenje.
func TestLetvaKorakPostaje(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(`<table><tr><td>15.03.2026. 06</td><td>1,50</td><td>1,50</td></tr></table>`)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	l := &Letva{
		Adresa: srv.URL,
		HTTP:   srv.Client(),
		Racun:  func() (string, string, bool) { return "k", "l", true },
		Sada:   func() time.Time { return time.Date(2026, 3, 15, 7, 0, 0, 0, Zagreb) },
	}
	postaje := []Postaja{
		{Code: "k-satni", IzvorSifra: "1", Korak: "satni"},
		{Code: "k-pola", IzvorSifra: "2", Korak: "12-satni"},
		{Code: "k-dan", IzvorSifra: "3", Korak: "dnevni"},
	}
	m, err := l.Preuzmi(context.Background(), postaje)
	if err != nil {
		t.Fatal(err)
	}
	ocekivano := map[string]int{"k-satni": 1, "k-pola": 12, "k-dan": 24}
	if len(m) != len(ocekivano) {
		t.Fatalf("dobiveno %d mjerenja, očekivano %d: %+v", len(m), len(ocekivano), m)
	}
	for _, r := range m {
		if r.Sati != ocekivano[r.Kisomjer] {
			t.Errorf("%s: Sati = %d, očekivano %d", r.Kisomjer, r.Sati, ocekivano[r.Kisomjer])
		}
	}
}

// 12-satni zbrojevi Osijeka: dan D = oznake D 06 i D 18
func TestUlozi12Satni(t *testing.T) {
	baza, err := db.OpenDB(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	s := &Spremiste{DB: baza}
	if err := s.Pripremi(); err != nil {
		t.Fatal(err)
	}
	z := func(d, h int, v float64) Mjerenje {
		return Mjerenje{Kisomjer: "dhmz-osijek", Kraj: time.Date(2026, 9, d, h, 0, 0, 0, Zagreb).UTC(), Sati: 12, Oborina: v, Izvor: "kisomjer-dhmz"}
	}
	if _, err := s.Upisi(context.Background(), []Mjerenje{z(25, 6, 1.5), z(25, 18, 2.0), z(26, 6, 0.3)}); err != nil {
		t.Fatal(err)
	}
	koren := t.TempDir()
	sada := time.Date(2026, 9, 26, 9, 0, 0, 0, Zagreb)
	if _, err := Ulozi(koren, s, []Postaja{{Code: "dhmz-osijek"}}, sada.Add(-72*time.Hour), sada); err != nil {
		t.Fatal(err)
	}
	r, err := arhiva.PostojeciRedci(koren, SlivStabla, "dhmz-osijek", "kisomjer-dhmz", "oborina", "dnevni")
	if err != nil || len(r) != 1 || r[0].Vrijednost != 3.5 || r[0].Vrijeme.Format("2006-01-02") != "2026-09-25" {
		t.Errorf("dnevni = %+v, %v", r, err)
	}
}
