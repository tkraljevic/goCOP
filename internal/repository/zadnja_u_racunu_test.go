package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Zadnja očitanja za stadij (Odluke (19. 12. 2026.)): nepouzdano očitanje
// upisano na crpnoj stanici Bezdolje ide na letvu Trećevo, ali ni letvi ni
// objektu nije među zadnjima za stadij, a voda preko letve jest. Objektu se
// vodostaj čita s letve.
// Brojevi su izmišljeni.
func TestZadnjaZaStadijPreskaceNepouzdano(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	upisi := func(sati int, cm int, vrsta string) {
		t.Helper()
		rd := ocitanjeObjekta(o.cs, cmPreko(cm), nil)
		rd.MeasuredAt, rd.VrstaBiljeske = kadPreko.Add(time.Duration(sati)*time.Hour), vrsta
		if err := o.repo.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
	}
	upisi(-1, 90, "")
	upisi(0, 100, "")
	upisi(1, 110, models.BiljeskaIznad)
	upisi(2, 820, models.BiljeskaNepouzdano)
	for ime, rd := range map[string]models.Reading{"letva": {StationID: o.treca}, "objekt": {StructureID: o.cs}} {
		z, err := o.repo.ZadnjaZaStadij(ctx, rd)
		if err != nil || len(z) != 2 || *z[0].LevelCm != 110 || *z[1].LevelCm != 100 {
			t.Errorf("%s: zadnja u računu %+v, %v", ime, z, err)
		}
	}
	if z, err := o.repo.ZadnjaZaStadij(ctx, models.Reading{StructureID: o.ustava}); err != nil || len(z) != 0 {
		t.Errorf("objekt bez očitanja: %+v, %v", z, err)
	}

	if _, err := o.db.Exec(`INSERT INTO readings (id, structure_id, measured_at, source, created_at, updated_at)
		VALUES ('pokvareno', ?, 'nije vrijeme', 'RUČNO', '2026-01-01', '2026-01-01')`, o.bezLetve); err != nil {
		t.Fatal(err)
	}
	if _, err := o.repo.ZadnjaZaStadij(ctx, models.Reading{StructureID: o.bezLetve}); err == nil {
		t.Error("pokvaren redak objekta nije javio grešku")
	}
	o.db.Close()
	for ime, rd := range map[string]models.Reading{"letva": {StationID: o.treca}, "objekt": {StructureID: o.cs}} {
		if _, err := o.repo.ZadnjaZaStadij(ctx, rd); err == nil {
			t.Errorf("%s: zatvorena baza nije javila grešku", ime)
		}
	}
}
