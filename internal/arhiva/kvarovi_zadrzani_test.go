package arhiva

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Dio retka čine neprekinuti zapisi koji stoje isti kao u nizu kvara
// arhive, u rasponu retka, i koje pozivatelj želi zadržati; ispravljen
// zapis, zapis kojeg arhiva nema i zapis koji pozivatelj ne želi prekidaju
// dio. Bez niza u stablu nema dijelova, a stablo, datoteka ili arhiva koje
// se ne daju pročitati vrate grešku. Brojevi su izmišljeni.
func TestZadrzaniDijelovi(t *testing.T) {
	zg, err := time.LoadLocation("Europe/Zagreb")
	if err != nil {
		t.Fatal(err)
	}
	sat := func(h int) time.Time { return time.Date(2026, 11, 20, h, 0, 0, 0, zg) }
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "proba")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("vrijeme;vodostaj_cm\n")
	for h := range 10 {
		fmt.Fprintf(&b, "%s;%d\n", sat(h).Format("2006-01-02 15:04:05"), 500)
	}
	if err := os.WriteFile(filepath.Join(mapa, "proba_letva-hv_vodostaj_satni_2026.csv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	arh := arhivaKvara(t, map[int]any{0: 500, 1: 500, 2: 499, 4: 500, 5: 500, 6: 500, 7: 500, 8: 500, 9: 500})
	dolje, gore := 499.0, 501.0
	kraj := sat(8)
	k := KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: sat(0), Do: &kraj,
		Najmanje: &dolje, Najvise: &gore, Napomena: "stoji", Razlog: RazlogOznaka}
	dijelovi, err := ZadrzaniDijelovi(koren, arh, k, func(t int64, _ float64) bool { return t != sat(6).Unix() })
	if err != nil {
		t.Fatal(err)
	}
	// sat 2 je ispravljen, sat 3 arhiva nema, sat 6 pozivatelj ne želi, a
	// sat 9 je iza retka
	zelim := [][2]int{{0, 1}, {4, 5}, {7, 8}}
	if len(dijelovi) != len(zelim) {
		t.Fatalf("dijelovi %+v", dijelovi)
	}
	for i, d := range dijelovi {
		if !d.Od.Equal(sat(zelim[i][0])) || d.Do == nil || !d.Do.Equal(sat(zelim[i][1])) || d.Napomena != "stoji" || d.Razlog != RazlogOznaka {
			t.Errorf("dio %d: %+v", i, d)
		}
	}
	bez := k
	bez.Izvor = "geolux"
	if d, err := ZadrzaniDijelovi(koren, arh, bez, func(int64, float64) bool { return true }); err != nil || d != nil {
		t.Errorf("niz kojeg u stablu nema: %+v %v", d, err)
	}
	for ime, s := range map[string]struct {
		koren string
		arh   *sql.DB
	}{
		"nema stabla":          {filepath.Join(koren, "nema"), arh},
		"arhiva bez tablica":   {koren, arhivaKvara(t, nil)},
		"vrijednost nije broj": {koren, arhivaKvara(t, map[int]any{0: "nije broj"})},
	} {
		if d, err := ZadrzaniDijelovi(s.koren, s.arh, k, func(int64, float64) bool { return true }); err == nil || d != nil {
			t.Errorf("%s: %+v %v", ime, d, err)
		}
	}
	if err := os.WriteFile(filepath.Join(mapa, "proba_letva-hv_vodostaj_satni_2026.csv"), []byte("vrijeme;vodostaj_cm\nnije vrijeme;500\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d, err := ZadrzaniDijelovi(koren, arh, k, func(int64, float64) bool { return true }); err == nil || d != nil {
		t.Errorf("datoteka koja se ne da pročitati: %+v %v", d, err)
	}
}

// arhivaKvara je arhiva s nizom letva-hv-kvar letve proba i vrijednostima
// po satu 20. 11. 2026. u našem vremenu; nil vrijednosti: arhiva bez
// tablica.
func arhivaKvara(t *testing.T, vrijednosti map[int]any) *sql.DB {
	t.Helper()
	zg, err := time.LoadLocation("Europe/Zagreb")
	if err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "arhiva.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() }) // probna arhiva, ništa se ne gubi
	if vrijednosti == nil {
		return a
	}
	if _, err := a.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, letva TEXT, izvor TEXT, velicina TEXT, vrsta TEXT);
		CREATE TABLE ocitanja (niz INTEGER, vrijeme INTEGER, vrijednost);
		INSERT INTO nizovi VALUES (1, 'proba', 'letva-hv-kvar', 'vodostaj', 'satni'), (2, 'proba', 'letva-hv', 'vodostaj', 'satni')`); err != nil {
		t.Fatal(err)
	}
	for h, v := range vrijednosti {
		kad := time.Date(2026, 11, 20, h, 0, 0, 0, zg).Unix()
		if _, err := a.Exec(`INSERT INTO ocitanja VALUES (1, ?, ?), (2, ?, 1)`, kad, v, kad); err != nil {
			t.Fatal(err)
		}
	}
	return a
}
