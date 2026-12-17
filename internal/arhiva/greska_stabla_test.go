package arhiva

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// jeGreskaStabla javlja je li u lancu greške greška stabla.
func jeGreskaStabla(err error) bool {
	var gs *GreskaStabla
	return errors.As(err, &gs)
}

// Gradnja koja stane zbog datoteke u stablu ili zbog popisa kvarova javlja
// grešku stabla, da je svježa arhiva ne ponavlja svaki sat. Tekst greške
// ostaje isti. Zauzeta arhiva nije greška stabla, jer prođe sama. Brojevi su
// izmišljeni.
func TestGreskaStablaKadDatotekaNeValja(t *testing.T) {
	sDatotekom := func(sadrzaj string) func(*testing.T) (string, string) {
		return func(t *testing.T) (string, string) {
			koren, baza := stabloSKvarom(t, "")
			put := filepath.Join(koren, "dunav", "aljmas", "aljmas_cop_vodostaj_satni_2025.csv")
			if err := os.WriteFile(put, []byte("vrijeme_utc;vodostaj_cm\n"+sadrzaj), 0o644); err != nil {
				t.Fatal(err)
			}
			return koren, baza
		}
	}
	sPopisom := func(redak string) func(*testing.T) (string, string) {
		return func(t *testing.T) (string, string) { return stabloSKvarom(t, glavaKvarova+redak) }
	}
	slucajevi := []struct {
		ime, tekst string
		slozi      func(*testing.T) (string, string)
	}{
		{"popis odvaja sve retke", "odvaja sve retke", sPopisom("aljmas;letva-dhmz;vodostaj;2025-01-01;2025-12-31;;;\n")},
		{"nečitljiv popis kvarova", "popis kvarova, redak 2", sPopisom("aljmas;letva-dhmz;vodostaj;;;;;\n")},
		{"prazna datoteka", "nijedan čitljiv redak", sDatotekom("")},
		{"nečitljivo vrijeme", "vrijeme", sDatotekom("jučer;80\n")},
		{"nečitljiva vrijednost", "vrijednost", sDatotekom("2025-03-01 05:00:00;puno\n")},
		{"pokvaren redak", "redak 2", sDatotekom("2025-03-01 05:00:00;\"80\n")},
	}
	for _, sl := range slucajevi {
		t.Run(sl.ime, func(t *testing.T) {
			koren, baza := sl.slozi(t)
			_, err := Izgradi(koren, baza, "aljmas", nil)
			if !jeGreskaStabla(err) || !strings.Contains(err.Error(), sl.tekst) {
				t.Errorf("greška %v: greška stabla %v, želim da jest i da spominje %q", err, jeGreskaStabla(err), sl.tekst)
			}
		})
	}

	koren, baza := stabloSKvarom(t, "")
	brava, err := Uzmi(baza, "ugradnja paketa", "kucni-server")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Izgradi(koren, baza, "aljmas", nil)
	var zauzeto *Zauzeto
	if !errors.As(err, &zauzeto) || jeGreskaStabla(err) {
		t.Errorf("zauzeta arhiva: %v, greška stabla %v", err, jeGreskaStabla(err))
	}
	brava.Pusti()
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Errorf("ispravno stablo: %v", err)
	}
}

// Greška stabla omata izvornu grešku i ne izmišlja grešku kad je nema.
func TestGreskaStablaOmata(t *testing.T) {
	izvorna := errors.New("redak 3: vrijeme")
	if err := greskaStabla(izvorna); !errors.Is(err, izvorna) || err.Error() != izvorna.Error() {
		t.Errorf("omotano: %v", err)
	}
	if greskaStabla(nil) != nil {
		t.Error("bez greške nastala je greška stabla")
	}
}
