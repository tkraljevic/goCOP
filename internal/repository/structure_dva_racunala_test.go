package repository

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Isti objekt sa šifrom upisan na dva računala prije razmjene dobiva istu
// stalnu oznaku, pa se razmjenom spaja bez zapisa koji čeka primjenu, a
// očitanja s oba računala vide se uz isti objekt. Objekt bez šifre i dalje
// dobiva novu nasumičnu oznaku, a obrisan objekt ponovno upisan s istom
// šifrom radi uredno.
func TestIstiObjektNaDvaRacunala(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	objA, objB := NewStructureRepository(a.db, a.rec), NewStructureRepository(b.db, b.rec)
	ocB := NewReadingRepository(b.db, b.rec)

	sA := models.Structure{Code: "bp16-cs-kamen", Name: "CS Kamen", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	nuzno(t, objA.CreateStructure(ctxRaz, &sA))
	time.Sleep(2 * time.Millisecond)
	sB := models.Structure{Code: "bp16-cs-kamen", Name: "CS Kamen (teren)", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	nuzno(t, objB.CreateStructure(ctxRaz, &sB))

	ocekivaniID := db.StableID("structure", "bp16-cs-kamen")
	if sA.ID != ocekivaniID || sB.ID != ocekivaniID {
		t.Fatalf("stalna oznaka iz šifre: A=%s, B=%s, očekivano %s", sA.ID, sB.ID, ocekivaniID)
	}

	cm := 240
	nuzno(t, ocB.Create(ctxRaz, &models.Reading{
		ID: uuid.New(), StructureID: sB.ID.String(), MeasuredAt: time.Now().UTC().Truncate(time.Minute),
		LevelCm: &cm, Source: models.ReadingSourceManual,
	}))

	razmijeni(t, a, b)
	razmijeni(t, b, a)

	for _, c := range []*cvor{a, b} {
		if nedovrsen(EntityStructures+"/"+sA.ID.String()) || nedovrsen(EntityStructures+"/"+sB.ID.String()) {
			t.Errorf("%s: objekt je ostao među nedovršenima nakon razmjene", c.ime)
		}
		got, err := NewStructureRepository(c.db, c.rec).GetByCode(ctxRaz, "bp16-cs-kamen")
		nuzno(t, err)
		if got == nil || got.ID != ocekivaniID || got.Name != "CS Kamen (teren)" {
			t.Fatalf("%s: objekt na površini: %+v", c.ime, got)
		}
		ocitanja, err := NewReadingRepository(c.db, c.rec).List(ctxRaz, ReadingFilter{StructureID: got.ID.String()})
		nuzno(t, err)
		if len(ocitanja) != 1 || *ocitanja[0].LevelCm != cm {
			t.Errorf("%s: očitanja uz objekt: %+v", c.ime, ocitanja)
		}
	}

	// brisanje i ponovni upis s istom šifrom radi i razmjenjuje se bez zastoja
	nuzno(t, objA.DeleteStructure(ctxRaz, ocekivaniID))
	ponovo := models.Structure{Code: "bp16-cs-kamen", Name: "CS Kamen obnovljena", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	nuzno(t, objA.CreateStructure(ctxRaz, &ponovo))
	if ponovo.ID != ocekivaniID {
		t.Errorf("ponovo upisani objekt: ID %s, očekivano %s", ponovo.ID, ocekivaniID)
	}
	razmijeni(t, a, b)
	gotB, err := objB.GetByCode(ctxRaz, "bp16-cs-kamen")
	nuzno(t, err)
	if gotB == nil || gotB.ID != ocekivaniID || gotB.Name != "CS Kamen obnovljena" {
		t.Fatalf("B nakon brisanja i ponovnog upisa: %+v", gotB)
	}

	// objekt bez šifre dobiva nasumičnu oznaku
	bez := models.Structure{Code: "", Name: "Bez šifre", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	nuzno(t, objA.CreateStructure(ctxRaz, &bez))
	if bez.ID == uuid.Nil || bez.ID == db.StableID("structure", "") {
		t.Errorf("objekt bez šifre dobio je neočekivan ID: %s", bez.ID)
	}
}

// Isti objekt upisan pod istom oznakom na dva računala prije razmjene javlja
// sukob u oba redoslijeda razmjene, a upozorenje nestaje čim se objekt spremi
// ili obriše.
func TestSukobNovogObjektaIstaOznaka(t *testing.T) {
	redoslijedi := []struct {
		naziv string
		sync  func(*testing.T, *cvor, *cvor)
	}{
		{"a_pa_b", func(t *testing.T, a, b *cvor) { razmijeni(t, a, b); razmijeni(t, b, a) }},
		{"b_pa_a", func(t *testing.T, a, b *cvor) { razmijeni(t, b, a); razmijeni(t, a, b) }},
	}
	for _, red := range redoslijedi {
		t.Run(red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
			objA, objB := NewStructureRepository(a.db, a.rec), NewStructureRepository(b.db, b.rec)

			sA := models.Structure{Code: "bp16-ustava-bistrica", Name: "Ustava Bistrica (ured)", Kind: models.StructureKindSluice, SectorID: "B", AreaID: 16}
			nuzno(t, objA.CreateStructure(ctxRaz, &sA))
			time.Sleep(2 * time.Millisecond)
			sB := models.Structure{Code: "bp16-ustava-bistrica", Name: "Ustava Bistrica (teren)", Kind: models.StructureKindSluice, SectorID: "B", AreaID: 16}
			nuzno(t, objB.CreateStructure(ctxRaz, &sB))
			red.sync(t, a, b)

			for _, c := range []*cvor{a, b} {
				r := NewStructureRepository(c.db, c.rec)
				got, err := r.GetByCode(ctxRaz, "bp16-ustava-bistrica")
				nuzno(t, err)
				sukob, err := r.SukobNovogObjekta(ctxRaz, got)
				nuzno(t, err)
				if sukob == nil || sukob.RazliciteOznake || len(sukob.Upisi) != 2 || sukob.Upisi[0].NodeID != "ured" || sukob.Upisi[1].NodeID != "teren" {
					t.Fatalf("%s: sukob = %+v", c.ime, sukob)
				}
			}

			// spremanje na A gasi upozorenje na A, a nakon razmjene i na B
			sA.Name = "Ustava Bistrica usklađena"
			nuzno(t, objA.UpdateStructure(ctxRaz, &sA))
			if sukob, err := objA.SukobNovogObjekta(ctxRaz, &sA); err != nil || sukob != nil {
				t.Fatalf("A nakon spremanja: %+v (%v)", sukob, err)
			}
			razmijeni(t, a, b)
			if sukob, err := objB.SukobNovogObjekta(ctxRaz, &sB); err != nil || sukob != nil {
				t.Fatalf("B nakon razmjene spremanja: %+v (%v)", sukob, err)
			}
		})
	}
}

// Postojeći par objekata iste šifre nastao s različitim nasumičnim oznakama
// ne mijenja oznake ni ne spaja se sam, nego javlja upozorenje na stranici
// objekta koje nestaje čim se suvišni zapis obriše i razmijeni.
func TestSukobParovaObjektaRazliciteOznake(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	objA, objB := NewStructureRepository(a.db, a.rec), NewStructureRepository(b.db, b.rec)

	idA, idB := uuid.New(), uuid.New()
	sA := models.Structure{ID: idA, Code: "bp16-cs-stara", Name: "CS Stara (ured)", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	sB := models.Structure{ID: idB, Code: "bp16-cs-stara", Name: "CS Stara (teren)", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}
	nuzno(t, objA.CreateStructure(ctxRaz, &sA))
	time.Sleep(2 * time.Millisecond)
	nuzno(t, objB.CreateStructure(ctxRaz, &sB))

	// razmjena donese verziju drugog objekta u knjigu; površina zadrži svoj ID (ne spaja se sama)
	verA, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	verB, err := b.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	if _, err := a.rec.Apply(ctxRaz, verB); err != nil {
		t.Fatal(err)
	}
	if _, err := b.rec.Apply(ctxRaz, verA); err != nil {
		t.Fatal(err)
	}

	sukobA, err := objA.SukobNovogObjekta(ctxRaz, &sA)
	nuzno(t, err)
	if sukobA == nil || !sukobA.RazliciteOznake || len(sukobA.Upisi) != 1 || sukobA.Upisi[0].NodeID != "teren" || sukobA.Upisi[0].Name != "CS Stara (teren)" {
		t.Fatalf("sukob na A: %+v", sukobA)
	}
	sukobB, err := objB.SukobNovogObjekta(ctxRaz, &sB)
	nuzno(t, err)
	if sukobB == nil || !sukobB.RazliciteOznake || len(sukobB.Upisi) != 1 || sukobB.Upisi[0].NodeID != "ured" {
		t.Fatalf("sukob na B: %+v", sukobB)
	}

	// plan upita na bazi s mnogo redaka očitanja u knjizi koristi kazalo idx_versions_entity
	tx, err := a.db.Begin()
	nuzno(t, err)
	for i := 0; i < 3000; i++ {
		if _, err := tx.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
			VALUES (?, 'readings', ?, 'ured', '{}', '2026-10-01 00:00:00')`,
			fmt.Sprintf("01a00000-0000-7000-8000-%012d", i+10), fmt.Sprintf("r-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	nuzno(t, tx.Commit())
	planRows, err := a.db.QueryContext(ctxRaz, `EXPLAIN QUERY PLAN
		SELECT node_id, payload, created_at
		FROM (
			SELECT entity_id, node_id, payload, created_at, archived, MAX(version_id) AS max_vid
			FROM record_versions
			WHERE entity = ? AND entity_id <> ? AND `+ledger.UvjetVremena("created_at")+`
			GROUP BY entity_id
		)
		WHERE archived = 0
		  AND CASE WHEN json_valid(payload) THEN json_extract(payload, '$.code') END = ?
		ORDER BY max_vid ASC`, EntityStructures, idA.String(), sA.Code)
	nuzno(t, err)
	var plan []string
	for planRows.Next() {
		var i1, i2, i3 int
		var detail string
		nuzno(t, planRows.Scan(&i1, &i2, &i3, &detail))
		plan = append(plan, detail)
	}
	nuzno(t, planRows.Close())
	if !strings.Contains(strings.Join(plan, "\n"), "idx_versions_entity") {
		t.Errorf("upit parova objekata ne koristi idx_versions_entity:\n%s", strings.Join(plan, "\n"))
	}

	// brisanje suvišnog zapisa na B gasi upozorenje na A nakon razmjene
	nuzno(t, objB.DeleteStructure(ctxRaz, idB))
	verB2, err := b.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	if _, err := a.rec.Apply(ctxRaz, verB2); err != nil {
		t.Fatal(err)
	}
	if sukob, err := objA.SukobNovogObjekta(ctxRaz, &sA); err != nil || sukob != nil {
		t.Fatalf("nakon brisanja suvišnog zapisa upozorenje je ostalo: %+v (%v)", sukob, err)
	}

	// rubni slučajevi i greške čitanja
	if s, err := objA.SukobNovogObjekta(ctxRaz, nil); err != nil || s != nil {
		t.Errorf("nil objekt: %+v (%v)", s, err)
	}
	if s, err := objA.SukobNovogObjekta(ctxRaz, &models.Structure{}); err != nil || s != nil {
		t.Errorf("prazan ID: %+v (%v)", s, err)
	}
	if s, err := objA.SukobNovogObjekta(ctxRaz, &models.Structure{ID: uuid.New(), Code: ""}); err != nil || s != nil {
		t.Errorf("prazna šifra: %+v (%v)", s, err)
	}
	if _, ok := upisObjektaIzSadrzaja("bp16-cs-stara", "ured", "{neispravan", time.Now()); ok {
		t.Error("neispravan JSON ne smije proći")
	}
	if _, ok := upisObjektaIzSadrzaja("bp16-cs-stara", "ured", `{"code":"druga"}`, time.Now()); ok {
		t.Error("tuđa šifra ne smije proći")
	}
	// dvije prve verzije s istog čvora u prviUpisiObjekta sažimaju se na jednu po čvoru
	istiID := uuid.New()
	_, err = a.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at) VALUES
		('01a00000-0000-7000-9000-000000000001', 'structures', ?, 'ured', '{"code":"bp16-isti","name":"Prvi"}', '2026-10-01 08:00:00'),
		('01a00000-0000-7000-9000-000000000002', 'structures', ?, 'ured', '{"code":"bp16-isti","name":"Drugi"}', '2026-10-01 08:01:00'),
		('01a00000-0000-7000-9000-000000000003', 'structures', ?, 'teren', '{"code":"bp16-isti","name":"Teren"}', '2026-10-01 08:02:00')`,
		istiID.String(), istiID.String(), istiID.String())
	nuzno(t, err)
	sukobIsti, err := objA.SukobNovogObjekta(ctxRaz, &models.Structure{ID: istiID, Code: "bp16-isti"})
	nuzno(t, err)
	if sukobIsti == nil || len(sukobIsti.Upisi) != 2 {
		t.Fatalf("sažimanje po čvoru: %+v", sukobIsti)
	}

	// greška baze pri čitanju record_versions i pri CreateStructure (dupla šifra i zatvorena baza)
	if err := objA.CreateStructure(ctxRaz, &models.Structure{ID: uuid.New(), Code: sA.Code, Name: "Dupla šifra", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}); err == nil {
		t.Error("očekivana greška za duplu šifru u CreateStructure")
	}
	if _, err := a.db.Exec(`ALTER TABLE record_versions RENAME TO nema_knjige`); err != nil {
		t.Fatal(err)
	}
	if _, err := objA.SukobNovogObjekta(ctxRaz, &sA); err == nil {
		t.Error("očekivana greška bez record_versions (parovi)")
	}
	if _, err := objA.SukobNovogObjekta(ctxRaz, &models.Structure{ID: idA, Code: ""}); err == nil {
		t.Error("očekivana greška bez record_versions (prvi upisi)")
	}
	if err := objA.CreateStructure(ctxRaz, &models.Structure{Code: "bp16-cs-kvar", Name: "Kvar", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}); err == nil {
		t.Error("očekivana greška pri CreateStructure bez record_versions")
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := objA.CreateStructure(ctxRaz, &models.Structure{Code: "bp16-cs-zatvorena", Name: "Zatvorena", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 16}); err == nil {
		t.Error("očekivana greška pri CreateStructure na zatvorenoj bazi")
	}
}
