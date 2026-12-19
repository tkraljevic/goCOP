package repository

import (
	"context"
	"database/sql"
	"testing"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// staroSOdrazom upisuje očitanje objekta kakvo je program pisao od 15. do
// 29. 11. 2026.: vodostaji na objektu i odrazi na njegovim letvama
func staroSOdrazom(t *testing.T, o *okolinaPreko, gore, dolje *int) *models.Reading {
	t.Helper()
	ctx := context.Background()
	staro := ocitanjeObjekta(o.ustava, gore, dolje)
	staro.ID = uuid.New()
	if _, err := o.repo.ImportBatch(ctx, []models.Reading{*staro}); err != nil {
		t.Fatal(err)
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := o.repo.odrazi(ctx, tx, staro); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return staro
}

// Odraz staroga očitanja prati objekt dok ga prijenos ne prebaci: izmjena
// na objektu ga mijenja, briše kad vodostaja nema i premješta na novu letvu
// objekta, a brisanje objekta briše i njega (Odluke (15. 11. 2026.))
func TestOdrazStarogaOcitanjaPratiObjekt(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	staro := staroSOdrazom(t, o, cmPreko(120), cmPreko(80))
	odraz := func(strana int) *models.Reading { return o.naPovrsini(t, idOdraza(staro.ID.String(), strana)) }
	if o1, o2 := odraz(1), odraz(2); o1 == nil || o1.StationID != o.gornja || *o1.LevelCm != 120 || !o1.JeOdrazObjekta() ||
		o2 == nil || o2.StationID != o.donja || *o2.LevelCm != 80 {
		t.Fatalf("odrazi: %+v %+v", o1, o2)
	}
	if _, err := o.db.Exec(`UPDATE structures SET station_id = ? WHERE id = ?`, o.treca, o.ustava); err != nil {
		t.Fatal(err)
	}
	staro.LevelCm, staro.Level2Cm = cmPreko(118), nil
	if err := o.repo.Update(ctx, staro); err != nil {
		t.Fatal(err)
	}
	if o1, o2 := odraz(1), odraz(2); o1 == nil || o1.StationID != o.treca || *o1.LevelCm != 118 || o2 != nil {
		t.Errorf("nakon izmjene: %+v %+v", o1, o2)
	}
	if err := o.repo.Delete(ctx, staro.ID); err != nil {
		t.Fatal(err)
	}
	if odraz(1) != nil || odraz(2) != nil {
		t.Error("brisanje na objektu nije obrisalo odraze")
	}
}

// Odraz upisan od 15. do 29. 11. 2026. nije nosio vrstu, napomenu ni
// kvalitetu. Kad se objekt ponovno spremi, odraz ih dobije kao i letva novog
// očitanja: procjena i sumnjivo s napomenom.
func TestOdrazDobivaVrstuIKvalitetuPriIzmjeni(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	staro := staroSOdrazom(t, o, cmPreko(120), cmPreko(80))
	if _, err := o.db.Exec(`UPDATE readings SET vrsta_biljeske = ?, note = ?, quality = ? WHERE id = ?`,
		models.BiljeskaProcjena, "letva pod ledom", models.QualityUncertain, staro.ID.String()); err != nil {
		t.Fatal(err)
	}
	staro.VrstaBiljeske, staro.Note, staro.Quality = models.BiljeskaProcjena, "letva pod ledom", models.QualityUncertain
	if err := o.repo.Update(ctx, staro); err != nil {
		t.Fatal(err)
	}
	for strana := 1; strana <= 2; strana++ {
		l := o.naPovrsini(t, idOdraza(staro.ID.String(), strana))
		if l == nil || l.VrstaBiljeske != models.BiljeskaProcjena || l.Note != "letva pod ledom" || l.Quality != models.QualityUncertain {
			t.Errorf("odraz %d nakon izmjene objekta: %+v", strana, l)
		}
	}
}

// Greška baze u odrazu vraća se, pa se cijela izmjena na objektu poništi
func TestOdrazGreskeBaze(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	staro := staroSOdrazom(t, o, cmPreko(120), nil)
	u := func(priprema string, radnja func(*sql.Tx) error) {
		t.Helper()
		tx, err := o.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(priprema); err != nil {
			t.Fatal(err)
		}
		if radnja(tx) == nil {
			t.Errorf("bez greške uz: %s", priprema)
		}
	}
	odrazi := func(tx *sql.Tx) error { return o.repo.odrazi(ctx, tx, staro) }
	obrisi := func(tx *sql.Tx) error { return o.repo.obrisiOdraze(ctx, tx, staro) }
	u(`ALTER TABLE structures RENAME TO s2`, odrazi)
	u(`ALTER TABLE readings RENAME TO r2`, odrazi)
	u(`ALTER TABLE readings RENAME TO r2`, obrisi)
	u(`CREATE TEMP TRIGGER ne_brisi BEFORE DELETE ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`, obrisi)
	u(`CREATE TEMP TRIGGER ne_mijenjaj BEFORE UPDATE ON readings WHEN NEW.source_ref LIKE 'objekt:%' BEGIN SELECT RAISE(ABORT, 'ne'); END`,
		func(tx *sql.Tx) error { return o.repo.izmijeni(ctx, tx, staro, staro) })
}
