package pomocnik

import (
	"context"
	"strings"
	"testing"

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

	// korisniku ide samo ono što vidi i ista uputa, bez sata; razgovor
	// šalje upravo to
	zk, err := r.servis.ZaKorisnika(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Pitaj(context.Background(), k, "Bok", nil); err != nil {
		t.Fatal(err)
	}
	if zk.System != m.upiti[0][0].Content || zk.System != z.System || len(zk.Tools) != 1 || len(m.alati[0]) != 1 ||
		zk.Tools[0].Function.Name != m.alati[0][0].Function.Name {
		t.Errorf("za korisnika %+v, a poslano %+v", zk.Tools, m.alati[0])
	}
	if _, err := r.servis.ZaKorisnika(context.Background(), Korisnik{}); err == nil {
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

// Letvica ne dobiva alat za upis ni alat samo za /mcp, ni kad korisnik
// ima ključ s upisom; ni otisak ih ne broji
func TestLetvicaBezUpisaISamoMCP(t *testing.T) {
	var n int
	citanje := alatModula("get_readings", models.ModuleReadings, &n)
	upis := alatModula("update_station", models.ModuleReadings, &n)
	upis.SamoCita, upis.Upis, upis.Ucinak = false, true, UpisMijenja
	samoMCP := alatModula("get_geometry", models.ModuleReadings, &n)
	samoMCP.SamoMCP = true
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}, Zapis: &lazniZapis{},
		Alati: []Alat{citanje, upis, samoMCP}})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	k.Upis = true
	imena := func(u UputaIAlati) []string {
		var out []string
		for _, a := range u.Tools {
			out = append(out, a.Function.Name)
		}
		return out
	}
	zk, err := s.ZaKorisnika(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	if got := imena(zk); len(got) != 1 || got[0] != "get_readings" {
		t.Errorf("Letvica za korisnika dobiva %v", got)
	}
	if got := imena(s.ZaOtisak()); len(got) != 1 || got[0] != "get_readings" {
		t.Errorf("otisak broji %v", got)
	}
	if mcp, err := s.Alati(context.Background(), k); err != nil || len(mcp) != 3 {
		t.Errorf("na /mcp s upisom treba vidjeti sva tri alata: %d, %v", len(mcp), err)
	}
}
