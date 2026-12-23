package prognoza

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// arhivaSRazinom je datoteka arhive u kojoj letva „donji-brod” ima satni
// vodostaj 250 cm u trenutku kad, a poslije njega nema ništa.
func arhivaSRazinom(t *testing.T, kad time.Time) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Exec(`INSERT INTO spoj VALUES ('donji-brod', 'vodostaj', 'satni', ?, 700), ('donji-brod', 'vodostaj', 'satni', ?, 250.4),
		('donji-brod', 'protok', 'satni', ?, 90), ('gornji-brod', 'vodostaj', 'satni', ?, 800)`,
		kad.Unix()-3600, kad.Unix(), kad.Unix()+3600, kad.Unix()+3600); err != nil {
		t.Fatal(err)
	}
	return put
}

// Skok se mjeri od zadnje dobre razine i kad je starija od uvoda. Uređaj je
// šutio danima, a zatim je javio krivih 390 pa vrijednosti iznad granice (390
// je skok), ili dobrih 255 pa trajno 480 (255 nije skok). Kad te razine u bazi
// više nema, dolazi iz arhive. Bez nje se odluka ne može donijeti drukčije
// nego od prvog očitanja.
func TestSitoSkokoviDavnaRazina(t *testing.T) {
	ctx := context.Background()
	put := arhivaSRazinom(t, satDB(-100))
	for _, s := range []struct {
		ime         string
		cm          []int // od 0 h dalje
		uBazi, uArh bool  // gdje je razina od prije stotinjak sati
		zelim       []int // sati skokova, početak i kraj
	}{
		{"krivo, razina u bazi", []int{390, 1400, 1400, 250, 250}, true, false, []int{0, 2}},
		{"krivo, razina u arhivi", []int{390, 1400, 1400, 250, 250}, false, true, []int{0, 2}},
		{"krivo, bez razine", []int{390, 1400, 1400, 250, 250}, false, false, []int{1, 2}},
		{"dobro, razina u bazi", []int{255, 480, 480, 480}, true, false, nil},
		{"dobro, razina u arhivi", []int{255, 480, 480, 480}, false, true, nil},
		{"dobro, bez razine", []int{255, 480, 480, 480}, false, false, []int{0, 0}},
	} {
		db := praznaOcitanjaRacuna(t)
		upisi := func(h, cm int) { dodajOcitanje(t, db, "donji-brod", satDB(h).UTC(), cm, nil) }
		if s.uBazi {
			upisi(-101, 250)
			upisi(-100, 250)
		}
		for h, cm := range s.cm {
			upisi(h, cm)
		}
		if _, err := db.Exec(`UPDATE readings SET source = ?`, models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
		sito := NovoSito(db, nil, nil).SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
			return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
		})
		if s.uArh {
			sito.SArhivom(arhivaSamoZaCitanje(t, put), put)
		}
		skokovi, err := sito.Skokovi(ctx, "donji-brod", satDB(0), satDB(23))
		var got []int
		for _, x := range skokovi {
			got = append(got, x.Od.In(models.Zagreb).Hour(), x.Do.In(models.Zagreb).Hour())
		}
		if err != nil || !slices.Equal(got, s.zelim) {
			t.Errorf("%s: %v (%v), želim %v", s.ime, got, err, s.zelim)
		}
	}
}

// Arhiva koje nema ili ranijeg vodostaja nema ne mijenja odluku, a ona koja
// se ne da pročitati javlja grešku.
func TestSitoRazinaIzArhiveRubovi(t *testing.T) {
	ctx := context.Background()
	db := praznaOcitanjaRacuna(t)
	dodajOcitanje(t, db, "donji-brod", satDB(0).UTC(), 390, nil)
	dodajOcitanje(t, db, "donji-brod", satDB(1).UTC(), 395, nil)
	if _, err := db.Exec(`UPDATE readings SET source = ?`, models.ReadingSourceImport); err != nil {
		t.Fatal(err)
	}
	put := arhivaSRazinom(t, satDB(5))
	arhiva := arhivaSamoZaCitanje(t, put)
	if skokovi, err := NovoSito(db, nil, nil).SArhivom(arhiva, put).Skokovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil || skokovi != nil {
		t.Errorf("razina poslije očitanja: %v %v", skokovi, err)
	}
	nema := filepath.Join(t.TempDir(), "nema.db")
	if _, err := NovoSito(db, nil, nil).SArhivom(arhivaSamoZaCitanje(t, nema), nema).Skokovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil {
		t.Errorf("bez datoteke arhive: %v", err)
	}
	if _, err := NovoSito(db, nil, nil).SArhivom(zatvorenaArhiva(t), put).Skokovi(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("arhiva se ne da pročitati: bez greške")
	}
}
