package arhiva

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// jeGreskaStabla javlja je li u lancu greške greška stabla.
func jeGreskaStabla(err error) bool {
	var gs *GreskaStabla
	return errors.As(err, &gs)
}

// Gradnja koja stane zbog datoteke letve u stablu javlja grešku stabla, da
// je svježa arhiva ne ponavlja svaki sat. Tekst greške ostaje isti. Zauzeta
// arhiva nije greška stabla, jer prođe sama. Brojevi su izmišljeni.
func TestGreskaStablaKadDatotekaNeValja(t *testing.T) {
	cijela := func(sadrzaj string) func(*testing.T) (string, string) {
		return func(t *testing.T) (string, string) {
			koren, baza := stabloSKvarom(t, "")
			put := filepath.Join(koren, "dunav", "aljmas", "aljmas_cop_vodostaj_satni_2025.csv")
			if err := os.WriteFile(put, []byte(sadrzaj), 0o644); err != nil {
				t.Fatal(err)
			}
			return koren, baza
		}
	}
	sDatotekom := func(redci string) func(*testing.T) (string, string) {
		return cijela("vrijeme_utc;vodostaj_cm\n" + redci)
	}
	sPopisom := func(redak string) func(*testing.T) (string, string) {
		return func(t *testing.T) (string, string) { return stabloSKvarom(t, glavaKvarova+redak) }
	}
	slucajevi := []struct {
		ime, tekst string
		slozi      func(*testing.T) (string, string)
	}{
		{"popis odvaja sve retke", "odvaja sve retke", sPopisom("aljmas;letva-dhmz;vodostaj;2025-01-01;2025-12-31;;;\n")},
		{"samo zaglavlje", "nijedan čitljiv redak", sDatotekom("")},
		{"prazna datoteka", "nema ni zaglavlja", cijela("")},
		{"pokvareno zaglavlje", "redak 1", cijela("vrijeme\"utc;vodostaj_cm\n")},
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

// Popis kvarova je zajednički svim letvama. Loš redak u njemu, i kad se
// odnosi na drugu letvu, zaustavi gradnju, ali nije greška stabla: svježa
// arhiva gradnju ponovi idući krug, pa ispravak popisa pomaže isti dan.
func TestGreskaPopisaKvarovaNijeGreskaStabla(t *testing.T) {
	for ime, redak := range map[string]string{
		"redak bez granica":   "nekadruga;letva-dhmz;vodostaj;;;;;\n",
		"navodnik u napomeni": "nekadruga;letva-dhmz;vodostaj;2025-01-01;2025-01-02;;;mjerilo \"zaglavilo\"\n",
		"premalo stupaca":     "nekadruga;letva-dhmz\n",
	} {
		koren, baza := stabloSKvarom(t, glavaKvarova+redak)
		_, err := Izgradi(koren, baza, "aljmas", nil)
		if err == nil || !strings.Contains(err.Error(), "popis kvarova") || jeGreskaStabla(err) {
			t.Errorf("%s: greška %v, greška stabla %v; želim grešku popisa koja nije greška stabla", ime, err, jeGreskaStabla(err))
		}
		if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
			t.Errorf("%s: nakon ispravka popisa: %v", ime, err)
		}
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

// greskaDiska čita zadane bajtove, a zatim javi grešku diska
type greskaDiska struct{ prije *strings.Reader }

func (g greskaDiska) Read(p []byte) (int, error) {
	if g.prije.Len() > 0 {
		return g.prije.Read(p)
	}
	return 0, syscall.EIO
}

// Greška čitanja s diska (npr. mrežni disk koji je na tren otpao) nije
// greška stabla: datoteka je možda ispravna, pa letva ide opet idući krug.
func TestGreskaDiskaNijeGreskaStabla(t *testing.T) {
	for _, prije := range []string{"", "vrijeme_utc;vodostaj_cm\n", "vrijeme_utc;vodostaj_cm\n2025-03-01 05:00:00;80\n"} {
		_, _, err := citajIz(greskaDiska{strings.NewReader(prije)}, "aljmas.csv", time.UTC, "vodostaj")
		if !errors.Is(err, syscall.EIO) || jeGreskaStabla(err) {
			t.Errorf("nakon %q: %v, greška stabla %v", prije, err, jeGreskaStabla(err))
		}
	}
}
