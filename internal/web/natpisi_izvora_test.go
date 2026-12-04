package web

import (
	"io/fs"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Natpisi moraju reći ono što program radi. Oborina izvedenih točaka dolazi
// iz reanalize ERA5 (ERA5-Land daje samo temperaturu i snijeg), a roba na putu
// broji se u stanju sektora i u „Gdje ima”, samo ne u skladištu.
func TestNatpisiIzvoraITijekaRobe(t *testing.T) {
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	for stranica, provjera := range map[string]struct{ ima, nema string }{
		"slivovi.html":  {"Open-Meteo (reanaliza ERA5 i prognoza)", "ERA5-Land"},
		"kisomjer.html": {"(reanaliza ERA5 za prošlost,", "ERA5-Land"},
		"zaprimi.html":  {"ne broji se ni u jednom skladištu", "ni na jednom mjestu"},
	} {
		b, err := fs.ReadFile(templatesFS, stranica)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if !strings.Contains(s, provjera.ima) {
			t.Errorf("%s nema %q", stranica, provjera.ima)
		}
		if strings.Contains(s, provjera.nema) {
			t.Errorf("%s i dalje piše %q", stranica, provjera.nema)
		}
	}
}
