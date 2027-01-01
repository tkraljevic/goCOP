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
		if len(kodovi) != 1 || kodovi[0].Code != "B.16.9" || len(kodovi[0].PrviUpisi) != 2 {
			t.Fatalf("%s: SukobiNovihDionica = %+v, očekivano [B.16.9]", c.ime, kodovi)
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

// Upozorenje postoji odmah poslije razmjene u oba redoslijeda primanja,
// nestaje čim se dionica spremi ili obriše, a na drugom računalu nestaje kad
// ta izmjena stigne razmjenom. Jednako vrijedi i za dionicu iz početnih
// podataka (bez verzije u knjizi do prve izmjene).
func TestSukobDioniceNestajeNakonSpremanjaIBrisanja(t *testing.T) {
	redoslijedi := []struct {
		naziv string
		prvi  func(*testing.T, *cvor, *cvor)
	}{
		{"a_pa_b", func(t *testing.T, a, b *cvor) { razmijeni(t, a, b); razmijeni(t, b, a) }},
		{"b_pa_a", func(t *testing.T, a, b *cvor) { razmijeni(t, b, a); razmijeni(t, a, b) }},
	}

	for _, red := range redoslijedi {
		t.Run("nova_spremanje_"+red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
			secA, secB := NewSectionRepository(a.db, a.rec), NewSectionRepository(b.db, b.rec)

			dA := models.Section{
				Code: "B.16.9", SectorID: "B", AreaID: 16,
				Description: "Starija Sjever", DescriptionCustom: true,
				Parts: []models.SectionPart{{Seq: 1, Description: "Starija Sjever"}},
			}
			nuzno(t, secA.SaveSection(ctxRaz, &dA))
			time.Sleep(2 * time.Millisecond)
			dB := models.Section{
				Code: "B.16.9", SectorID: "B", AreaID: 16,
				Description: "Novija Jug", DescriptionCustom: true,
				Parts: []models.SectionPart{{Seq: 1, Description: "Novija Jug"}},
			}
			nuzno(t, secB.SaveSection(ctxRaz, &dB))

			red.prvi(t, a, b)
			provjeriSukobDionice(t, a, "B.16.9", true)
			provjeriSukobDionice(t, b, "B.16.9", true)

			// Uprava na uredu provjeri i spremi dionicu -> upozorenje odmah nestaje na uredu
			time.Sleep(2 * time.Millisecond)
			trenutna, err := secA.GetSectionByCode("B.16.9")
			nuzno(t, err)
			nuzno(t, secA.SaveSection(ctxRaz, trenutna))
			provjeriSukobDionice(t, a, "B.16.9", false)
			provjeriSukobDionice(t, b, "B.16.9", true)

			// Kad izmjena stigne na teren, upozorenje nestaje i tamo
			razmijeni(t, a, b)
			provjeriSukobDionice(t, b, "B.16.9", false)
		})

		t.Run("nova_brisanje_"+red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
			secA, secB := NewSectionRepository(a.db, a.rec), NewSectionRepository(b.db, b.rec)

			dA := models.Section{
				Code: "B.16.9", SectorID: "B", AreaID: 16,
				Description: "Starija Sjever", DescriptionCustom: true,
				Parts: []models.SectionPart{{Seq: 1, Description: "Starija Sjever"}},
			}
			nuzno(t, secA.SaveSection(ctxRaz, &dA))
			time.Sleep(2 * time.Millisecond)
			dB := models.Section{
				Code: "B.16.9", SectorID: "B", AreaID: 16,
				Description: "Novija Jug", DescriptionCustom: true,
				Parts: []models.SectionPart{{Seq: 1, Description: "Novija Jug"}},
			}
			nuzno(t, secB.SaveSection(ctxRaz, &dB))

			red.prvi(t, a, b)
			provjeriSukobDionice(t, a, "B.16.9", true)
			provjeriSukobDionice(t, b, "B.16.9", true)

			// Brisanje na uredu odmah uklanja upozorenje na uredu, a nakon razmjene i na terenu
			time.Sleep(2 * time.Millisecond)
			nuzno(t, secA.ArhivirajSekciju(ctxRaz, "B.16.9"))
			provjeriSukobDionice(t, a, "B.16.9", false)
			provjeriSukobDionice(t, b, "B.16.9", true)

			razmijeni(t, a, b)
			provjeriSukobDionice(t, b, "B.16.9", false)
		})

		t.Run("pocetni_podaci_izmjena_"+red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
			secA, secB := NewSectionRepository(a.db, a.rec), NewSectionRepository(b.db, b.rec)

			// osnovaDionica je na oba čvora bez verzije u knjizi (kao dionica iz početnih podataka)
			var brA int
			nuzno(t, a.db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = 'sections' AND entity_id = ?`, osnovaDionica).Scan(&brA))
			if brA != 0 {
				t.Fatalf("osnovaDionica ne smije imati verziju prije prve izmjene (%d)", brA)
			}

			sA, err := secA.GetSectionByCode(osnovaDionica)
			nuzno(t, err)
			sA.Description = "Izmjena ureda"
			sA.DescriptionCustom = true
			nuzno(t, secA.SaveSection(ctxRaz, sA))
			time.Sleep(2 * time.Millisecond)

			sB, err := secB.GetSectionByCode(osnovaDionica)
			nuzno(t, err)
			sB.Description = "Izmjena terena"
			sB.DescriptionCustom = true
			nuzno(t, secB.SaveSection(ctxRaz, sB))

			red.prvi(t, a, b)
			provjeriSukobDionice(t, a, osnovaDionica, true)
			provjeriSukobDionice(t, b, osnovaDionica, true)

			// Provjera i spremanje na terenu uklanja upozorenje na oba čvora nakon razmjene
			time.Sleep(2 * time.Millisecond)
			sB2, err := secB.GetSectionByCode(osnovaDionica)
			nuzno(t, err)
			nuzno(t, secB.SaveSection(ctxRaz, sB2))
			provjeriSukobDionice(t, b, osnovaDionica, false)
			provjeriSukobDionice(t, a, osnovaDionica, true)

			razmijeni(t, b, a)
			provjeriSukobDionice(t, a, osnovaDionica, false)
		})
	}
}

func provjeriSukobDionice(t *testing.T, c *cvor, code string, ocekuje bool) {
	t.Helper()
	repo := NewSectionRepository(c.db, c.rec)
	popis, err := repo.SukobiNovihDionica(ctxRaz)
	nuzno(t, err)
	naPopisu := false
	for _, x := range popis {
		if x.Code == code {
			naPopisu = true
		}
	}
	if naPopisu != ocekuje {
		t.Errorf("%s: SukobiNovihDionica(%s) naPopisu=%v, očekivano %v (popis=%+v)", c.ime, code, naPopisu, ocekuje, popis)
	}
	jedan, err := repo.SukobNoveDionice(ctxRaz, code)
	nuzno(t, err)
	if (jedan != nil) != ocekuje {
		t.Errorf("%s: SukobNoveDionice(%s) = %+v, očekivano aktivan=%v", c.ime, code, jedan, ocekuje)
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

	// Provjeri EXPLAIN QUERY PLAN za oba upita na 50.000 redaka
	upiti := []struct {
		ime  string
		sql  string
		args []any
	}{
		{"popis", upitAktivnogSukobaDionica(false), []any{EntitySections}},
		{"jedna", `SELECT node_id, payload, created_at FROM record_versions
			WHERE entity = ? AND entity_id = ? AND ` + uvjetPrvogUpisaDionice + `
			  AND entity_id IN (` + upitAktivnogSukobaDionica(true) + `)
			ORDER BY version_id ASC`, []any{EntitySections, "B.16.9", EntitySections, "B.16.9"}},
	}
	for _, u := range upiti {
		var plan strings.Builder
		rows, err := c.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+u.sql, u.args...)
		nuzno(t, err)
		for rows.Next() {
			var id, parent, notused int
			var detail string
			nuzno(t, rows.Scan(&id, &parent, &notused, &detail))
			plan.WriteString(detail)
			plan.WriteByte('\n')
		}
		rows.Close()
		tekst := plan.String()
		if !strings.Contains(tekst, "idx_versions_entity") || strings.Contains(tekst, "TEMP B-TREE") || strings.Contains(tekst, "SCAN record_versions") {
			t.Fatalf("plan upita %s na 50.000 redaka nije optimalan:\n%s", u.ime, tekst)
		}
	}

	poc := time.Now()
	if kodovi, err := repo.SukobiNovihDionica(ctx); err != nil || len(kodovi) != 0 {
		t.Fatalf("na 50.000 redaka: %+v, %v", kodovi, err)
	}
	if s, err := repo.SukobNoveDionice(ctx, "B.16.9"); err != nil || s != nil {
		t.Fatalf("jedna na 50.000 redaka: %+v, %v", s, err)
	}
	if trajanje := time.Since(poc); trajanje > 500*time.Millisecond {
		t.Errorf("upiti na 50.000 redaka trajali su predugo: %v", trajanje)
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
