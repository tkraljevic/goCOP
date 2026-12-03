package pomocnik

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Otisak je uputa bez vremena i svi alati: ne ovisi o korisniku ni o
// trenutku, a mijenja se s opisom bilo kojeg alata.
func TestOtisak(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{tekstModela("U redu.")}}
	r, k, _, _ := probniRazgovor(t, m)
	z := r.servis.ZaOtisak()
	if strings.Contains(z.System, "Sada je") || len(z.Tools) != 2 || z.Tools[0].Function.Name != "get_node_status" {
		t.Errorf("za otisak: %.80q, %d alata", z.System[len(z.System)-80:], len(z.Tools))
	}
	o := z.Otisak()
	if !strings.HasPrefix(o, "sha256:") || len(o) != len("sha256:")+64 || o != r.servis.ZaOtisak().Otisak() {
		t.Errorf("otisak %q", o)
	}
	z.Tools[0].Function.Description += "."
	if z.Otisak() == o {
		t.Error("drukčiji opis alata, isti otisak")
	}

	// korisniku ide samo ono što vidi i uputa s vremenom; razgovor šalje
	// upravo to
	zk, err := r.servis.ZaKorisnika(context.Background(), k, stalniSat()())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Pitaj(context.Background(), k, "Bok", nil); err != nil {
		t.Fatal(err)
	}
	if zk.System != m.upiti[0][0].Content || len(zk.Tools) != 1 || len(m.alati[0]) != 1 ||
		zk.Tools[0].Function.Name != m.alati[0][0].Function.Name {
		t.Errorf("za korisnika %+v, a poslano %+v", zk.Tools, m.alati[0])
	}
	if _, err := r.servis.ZaKorisnika(context.Background(), Korisnik{}, time.Now()); err == nil {
		t.Error("bez korisnika prošlo")
	}
}

// JSON za otisak je bez razmaka, bez HTML zamjena i bez novog retka.
func TestJSONBezRazmaka(t *testing.T) {
	b, err := JSONBezRazmaka(UputaIAlati{System: "a < b & c", Tools: []OpisAlata{{Type: "function",
		Function: FunkcijaAlat{Name: "x", Parameters: []byte("{ \"type\" : \"object\" }")}}}})
	if err != nil || string(b) != `{"system":"a < b & c","tools":[{"type":"function","function":{"name":"x","parameters":{"type":"object"}}}]}` {
		t.Errorf("%s, %v", b, err)
	}
	if _, err := JSONBezRazmaka(func() {}); err == nil {
		t.Error("funkcija kodirana")
	}
}

// Prazan otisak uz model je nepoznat, isti je isti, svaki drugi je drugi.
func TestUsporediOtisak(t *testing.T) {
	for modela, want := range map[string]StanjeOtiska{"": OtisakNepoznat, " ": OtisakNepoznat,
		"sha256:a": OtisakIsti, "sha256:b": OtisakDrugi} {
		if got := UsporediOtisak(modela, "sha256:a"); got != want {
			t.Errorf("%q: %v", modela, got)
		}
	}
}

// Otisak se upisuje uz postavke modela i čita s njima.
func TestOtisakUPostavkama(t *testing.T) {
	mapa := t.TempDir()
	if err := ZapisiPostavkeModela(mapa, PostavkeModela{Adresa: "http://127.0.0.1:8000/v1", Model: "m",
		Otisak: "sha256:abc"}); err != nil {
		t.Fatal(err)
	}
	if m := ModelCvora(mapa); m == nil || m.Otisak() != "sha256:abc" {
		t.Errorf("model %+v", m)
	}
}

// Verzija modela (adaptera) za korisnika; bez nje piše da je nema.
func TestOpisVerzije(t *testing.T) {
	if OpisVerzije(" 0.1 ") != "model (adapter) 0.1" || OpisVerzije("") != "model (adapter) bez oznake verzije" {
		t.Errorf("%q, %q", OpisVerzije(" 0.1 "), OpisVerzije(""))
	}
	mapa := t.TempDir()
	if err := ZapisiPostavkeModela(mapa, PostavkeModela{Adresa: "http://127.0.0.1:8000/v1", Model: "m",
		Verzija: " 0.2 "}); err != nil {
		t.Fatal(err)
	}
	if m := ModelCvora(mapa); m == nil || m.Verzija() != "0.2" {
		t.Errorf("model %+v", m)
	}
}

// Otisak ne ovisi o redoslijedu kojim su alati upisani u servis: model ih
// uvijek dobiva abecedno.
func TestOtisakNeOvisiORedoslijeduAlata(t *testing.T) {
	var n int
	a, b := alatModula("get_readings", models.ModuleReadings, &n), alatModula("get_node_status", models.ModuleAdmin, &n)
	otisak := func(alati ...Alat) string {
		t.Helper()
		s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: alati})
		if err != nil {
			t.Fatal(err)
		}
		return s.ZaOtisak().Otisak()
	}
	if otisak(a, b) != otisak(b, a) {
		t.Error("obrnut redoslijed alata, drugi otisak")
	}
}
