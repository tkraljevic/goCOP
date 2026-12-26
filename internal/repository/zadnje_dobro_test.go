package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Zadnje dobro očitanje je najnovije koje provjera primi, od zadanog
// trenutka. Procjena operatera i očitanje druge letve ne vrijede ni kad su
// novija. Čitanje stane na prvom dobrom. Oštećen zapis je greška, a ne „nema
// ga”. Vrijednosti su izmišljene.
func TestZadnjeZaStadijGdje(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	ctx := context.Background()
	repo, letve := NewReadingRepository(c.db, c.rec), NewStationRepository(c.db, c.rec)
	od := time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC)
	letva := func(sifra string) string {
		t.Helper()
		st := models.Station{ID: uuid.New(), Code: sifra, Name: "Letva " + sifra}
		if err := letve.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		return st.ID.String()
	}
	prva, druga := letva("prva"), letva("druga")
	upisi := func(id string, sati, cm int, vrsta string) {
		t.Helper()
		if _, err := repo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: id, MeasuredAt: od.Add(time.Duration(sati) * time.Hour),
			LevelCm: &cm, Source: models.ReadingSourceManual, VrstaBiljeske: vrsta}}); err != nil {
			t.Fatal(err)
		}
	}
	upisi(prva, -1, 290, "")
	upisi(prva, 0, 310, "")
	upisi(prva, 1, 320, "")
	upisi(prva, 2, 900, "")
	upisi(prva, 3, 330, models.BiljeskaProcjena)
	upisi(druga, 4, 340, "")

	var gledano []int
	ispod := func(cm int) func(models.Reading) bool {
		return func(o models.Reading) bool {
			gledano = append(gledano, *o.LevelCm)
			return *o.LevelCm < cm
		}
	}
	if o, err := repo.ZadnjeZaStadijGdje(ctx, prva, od, ispod(800)); err != nil || o == nil || *o.LevelCm != 320 || !o.MeasuredAt.Equal(od.Add(time.Hour)) {
		t.Errorf("zadnje dobro: %+v, %v", o, err)
	}
	if len(gledano) != 2 || gledano[0] != 900 || gledano[1] != 320 {
		t.Errorf("gledana očitanja %v, želim 900 pa 320", gledano)
	}
	if o, err := repo.ZadnjeZaStadijGdje(ctx, prva, od, ispod(300)); err != nil || o != nil {
		t.Errorf("dobro je samo prije zadanog trenutka: %+v, %v", o, err)
	}

	if _, err := c.db.Exec(`UPDATE readings SET temp_c = 'hladno' WHERE level_cm = 900`); err != nil {
		t.Fatal(err)
	}
	if o, err := repo.ZadnjeZaStadijGdje(ctx, prva, od, ispod(800)); err == nil || o != nil {
		t.Errorf("oštećen zapis: %+v, %v", o, err)
	}
	c.db.Close()
	if o, err := repo.ZadnjeZaStadijGdje(ctx, prva, od, ispod(800)); err == nil || o != nil {
		t.Errorf("zatvorena baza: %+v, %v", o, err)
	}
}
