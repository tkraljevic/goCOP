package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Dvije dionice iste šifre upisane nezavisno na dva računala prije razmjene:
// ishod razmjene se ne mijenja (ostaje novija), a knjiga verzija prepoznaje
// oba prva upisa. Obično uređivanje poslije razmjene ne prijavljuje sukob.
func TestSukobDvijeNezavisneDioniceIsteSifre(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	secA := NewSectionRepository(a.db, a.rec)
	secB := NewSectionRepository(b.db, b.rec)

	dA := models.Section{
		Code: "B.16.9", SectorID: "B", AreaID: 16,
		Description: "Starija dionica Sjever", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Starija dionica Sjever"}},
	}
	nuzno(t, secA.SaveSection(ctxRaz, &dA))
	time.Sleep(2 * time.Millisecond)
	dB := models.Section{
		Code: "B.16.9", SectorID: "B", AreaID: 16,
		Description: "Novija dionica Jug", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Novija dionica Jug"}},
	}
	nuzno(t, secB.SaveSection(ctxRaz, &dB))

	// Uredna dionica: nastala na uredu, razmijenjena, pa uređena na terenu (supersedes != '')
	uredna := models.Section{
		Code: "B.16.10", SectorID: "B", AreaID: 16,
		Description: "Uredna dionica", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Uredna dionica"}},
	}
	nuzno(t, secA.SaveSection(ctxRaz, &uredna))

	razmijeni(t, a, b)
	razmijeni(t, b, a)

	// Teren uređuje već razmijenjenu B.16.10 -> ima supersedes, pa nije sukob
	uredna.Description = "Uredna dionica izmjena"
	nuzno(t, secB.SaveSection(ctxRaz, &uredna))
	razmijeni(t, b, a)

	for _, c := range []*cvor{a, b} {
		repo := NewSectionRepository(c.db, c.rec)
		got, err := repo.GetSectionByCode("B.16.9")
		nuzno(t, err)
		if got == nil || got.Description != "Novija dionica Jug" {
			t.Fatalf("%s: ishod razmjene ne smije se mijenjati, na površini %+v", c.ime, got)
		}
		kodovi, err := repo.SukobiNovihDionica(ctxRaz)
		nuzno(t, err)
		if len(kodovi) != 1 || kodovi[0] != "B.16.9" {
			t.Fatalf("%s: SukobiNovihDionica = %v, očekivano [B.16.9]", c.ime, kodovi)
		}
		sukob, err := repo.SukobNoveDionice(ctxRaz, "B.16.9")
		nuzno(t, err)
		if sukob == nil || len(sukob.PrviUpisi) != 2 {
			t.Fatalf("%s: SukobNoveDionice = %+v", c.ime, sukob)
		}
		if sukob.PrviUpisi[0].NodeID != "ured" || sukob.PrviUpisi[0].Description != "Starija dionica Sjever" {
			t.Errorf("%s: prvi upis = %+v", c.ime, sukob.PrviUpisi[0])
		}
		if sukob.PrviUpisi[1].NodeID != "teren" || sukob.PrviUpisi[1].Description != "Novija dionica Jug" {
			t.Errorf("%s: drugi upis = %+v", c.ime, sukob.PrviUpisi[1])
		}
		nema, err := repo.SukobNoveDionice(ctxRaz, "B.16.10")
		nuzno(t, err)
		if nema != nil {
			t.Errorf("%s: uređena dionica ne smije imati sukob: %+v", c.ime, nema)
		}
	}
}

// Rubni slučajevi, greške baze i plan upita na knjizi s 50.000 verzija.
func TestSukobNovihDionicaRuboviPlanIGreske(t *testing.T) {
	ctx := context.Background()
	c := noviCvor(t, "ured")
	repo := NewSectionRepository(c.db, c.rec)

	// Verzija s pogrešnom šifrom u JSON-u i ponovljeni prvi upis istog računala ne daju lažni sukob
	for _, q := range []string{
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000010', 'sections', 'B.16.11', 'ured', '', 0, '{"code":"B.16.11","description":"Prvi"}', '2026-10-01T08:00:00Z')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000011', 'sections', 'B.16.11', 'ured', '', 0, '{"code":"B.16.11","description":"Isti cvor"}', '2026-10-01T08:01:00Z')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000012', 'sections', 'B.16.11', 'teren', '', 0, '{"code":"B.16.99","description":"Druga sifra"}', '2026-10-01T08:02:00Z')`,
	} {
		if _, err := c.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if kodovi, err := repo.SukobiNovihDionica(ctx); err != nil || len(kodovi) != 0 {
		t.Fatalf("pogrešna šifra u sadržaju ne smije dati sukob: %v, %v", kodovi, err)
	}

	// Napuni knjigu s 50.000 verzija očitanja i provjeri EXPLAIN QUERY PLAN + brzinu
	tx, err := c.db.BeginTx(ctx, nil)
	nuzno(t, err)
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES (?, 'readings', 'r-1', 'ured', '', 0, '{}', '2026-10-01T00:00:00Z')`)
	nuzno(t, err)
	for i := range 50_000 {
		if _, err := stmt.ExecContext(ctx, fmt.Sprintf("01910000-0000-7000-8000-%012d", i)); err != nil {
			t.Fatal(err)
		}
	}
	nuzno(t, stmt.Close())
	nuzno(t, tx.Commit())

	var plan strings.Builder
	rows, err := c.db.QueryContext(ctx, `EXPLAIN QUERY PLAN
		SELECT entity_id FROM record_versions
		WHERE entity = 'sections' AND archived = 0 AND supersedes = '' AND node_id <> ''
		GROUP BY entity_id HAVING MIN(node_id) <> MAX(node_id) ORDER BY entity_id`)
	nuzno(t, err)
	for rows.Next() {
		var id, parent, notused int
		var detail string
		nuzno(t, rows.Scan(&id, &parent, &notused, &detail))
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	rows.Close()
	if !strings.Contains(plan.String(), "idx_versions_entity") || strings.Contains(plan.String(), "TEMP B-TREE") {
		t.Fatalf("plan upita na 50.000 redaka nije optimalan:\n%s", plan.String())
	}

	poc := time.Now()
	if kodovi, err := repo.SukobiNovihDionica(ctx); err != nil || len(kodovi) != 0 {
		t.Fatalf("na 50.000 redaka: %v, %v", kodovi, err)
	}
	if trajanje := time.Since(poc); trajanje > 500*time.Millisecond {
		t.Errorf("upit na 50.000 redaka trajao je predugo: %v", trajanje)
	}

	// Kvar baze vraća grešku u obje metode
	if _, err := c.db.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SukobiNovihDionica(ctx); err == nil {
		t.Error("SukobiNovihDionica bez record_versions nije vratio grešku")
	}
	if _, err := repo.SukobNoveDionice(ctx, "B.16.9"); err == nil {
		t.Error("SukobNoveDionice bez record_versions nije vratio grešku")
	}
}
