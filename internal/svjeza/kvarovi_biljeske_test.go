package svjeza

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Kad se očitanja, bilješke arhive ili stablo ne daju pročitati, ostaju
// stari retci bilješki, a ostali stari retci ne ulaze dvaput. Brojevi su
// izmišljeni.
func TestRetciBiljeskiKadSeNeDaProcitati(t *testing.T) {
	kad := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	stari := []arhiva.KvarPrograma{
		redakBiljeske("proba", IzvorRucnog, kad, napomenaOcitanja+models.BiljeskaProcjena),
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: kad, Razlog: arhiva.RazlogOznaka},
	}
	ocitanja := []string{
		`CREATE TABLE stations (id TEXT, code TEXT)`,
		`INSERT INTO stations VALUES ('s1', 'proba')`,
		`CREATE TABLE readings (station_id TEXT, source TEXT, measured_at TEXT, level_cm INTEGER,
			quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '')`,
	}
	biljeske := `CREATE TABLE arhiva_biljeske (letva TEXT, velicina TEXT, korak TEXT, vrijeme DATETIME, vrsta TEXT)`
	nepouzdana := `INSERT INTO arhiva_biljeske VALUES ('proba', 'vodostaj', 'satni', '2026-11-24 06:00:00', 'PROCJENA')`
	datoteka := filepath.Join(t.TempDir(), "nije-mapa")
	if err := os.WriteFile(datoteka, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for ime, s := range map[string]struct {
		upiti []string
		koren string
	}{
		"očitanja bez stupaca":   {upiti: []string{`CREATE TABLE readings (station_id TEXT)`}, koren: t.TempDir()},
		"vrijeme očitanja":       {upiti: append(ocitanja, `INSERT INTO readings (station_id, source, measured_at, level_cm, quality) VALUES ('s1', 'RUČNO', 'nije vrijeme', 120, 'SUMNJIVO')`), koren: t.TempDir()},
		"bez bilježaka arhive":   {upiti: ocitanja, koren: t.TempDir()},
		"vrijeme bilješke":       {upiti: append(ocitanja, biljeske, `INSERT INTO arhiva_biljeske VALUES ('proba', 'vodostaj', 'satni', 'nije vrijeme', 'PROCJENA')`), koren: t.TempDir()},
		"stablo se ne da čitati": {upiti: append(ocitanja, biljeske, nepouzdana), koren: datoteka},
	} {
		t.Run(ime, func(t *testing.T) {
			u := &Ulagac{Baza: praznaBaza(t, s.upiti...), Koren: s.koren}
			retci, err := u.retciBiljeski(zg(2026, 12, 1, 1), stari)
			if err == nil || len(retci) != 1 || retci[0].Razlog != arhiva.RazlogBiljeska {
				t.Errorf("retci %+v, greška %v; želim stari redak bilješke i grešku", retci, err)
			}
		})
	}
}

// Razlog u napomeni retka kaže zašto vodostaj ručnog očitanja ne ulazi.
func TestZastoNeUlazi(t *testing.T) {
	for _, s := range []struct{ kvaliteta, vrsta, zelim string }{
		{models.QualityReconstructed, models.BiljeskaProcjena, "rekonstruirano"},
		{models.QualityUncertain, "", "sumnjivo"},
		{models.QualityMeasured, models.BiljeskaIznad, models.NazivVrsteBiljeske(models.BiljeskaIznad)},
		{models.QualityMeasured, "", "broj nije moguć vodostaj"},
		{models.QualityMeasured, models.BiljeskaVrh, "broj nije moguć vodostaj"},
		{"NOVA", "", "nova"}, // kvaliteta koju zna tek noviji program
		{models.QualityMeasured, "NOVA", models.NazivVrsteBiljeske("NOVA")},
	} {
		if g := zastoNeUlazi(s.kvaliteta, s.vrsta); g != s.zelim {
			t.Errorf("%q %q: %q, želim %q", s.kvaliteta, s.vrsta, g, s.zelim)
		}
	}
}

// Retke bilješki program piše sam (retciBiljeski), pa stari redak bilješke
// nije redak bez razloga. Na druge dojave letve ih ne prenosi, pa nije ni
// preneseni redak: inače bi uz retke bilješki u popis ušao dvaput. Isto
// vrijedi za redak preračuna. Brojevi su izmišljeni.
func TestRetciBiljeskiNisuBezRazlogaNiPreneseni(t *testing.T) {
	kad := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	dolje, gore := 299.0, 301.0
	for _, izvor := range []string{IzvorRucnog, izvorPreracuna} {
		k := redakBiljeske("proba", izvor, kad, napomenaOcitanja+models.BiljeskaProcjena)
		k.Najmanje, k.Najvise = &dolje, &gore
		if ostali, err := retciBezRazloga([]arhiva.KvarPrograma{k}); len(ostali) != 0 || err != nil {
			t.Errorf("%s: redak bez razloga %+v (%v)", izvor, ostali, err)
		}
		if g := stariPreneseni([]arhiva.KvarPrograma{k}, "proba"); len(g) != 0 || prenesenRedak(k, "proba") {
			t.Errorf("%s: redak bilješke kao preneseni redak: %+v", izvor, g)
		}
	}
}
