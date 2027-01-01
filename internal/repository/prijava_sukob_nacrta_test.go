package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// dohvatiNacrt čita postojeći nacrt prijave u testu ili odmah prekida test.
func dohvatiNacrt(t *testing.T, repo *PrijavaRepository, id string) *models.PrijavaSTerena {
	t.Helper()
	p, err := repo.Get(ctxRaz, id)
	nuzno(t, err)
	if p == nil {
		t.Fatalf("nacrt %s ne postoji", id)
	}
	return p
}

// nacrtProba slaže izmišljeni nacrt prijave za ispitivanje istodobnog uređivanja.
func nacrtProba(id, naslov, opis string, slike ...models.SlikaPrijave) *models.PrijavaSTerena {
	return &models.PrijavaSTerena{
		ID: id, UserID: osnovaKorisnik.String(), Ime: "Proba Probić",
		Sektor: "B", AreaID: 16, Vrsta: models.PrijavaPrijava,
		Naslov: naslov, Opis: opis,
		Datum:  time.Date(2026, 10, 14, 0, 0, 0, 0, models.Zagreb),
		Status: models.PrijavaNacrt, Slike: slike,
	}
}

// Isti nacrt prijave uređivan neovisno na dva računala prije razmjene: ishod
// razmjene ostaje kasnija verzija, a SukobNacrta u oba redoslijeda primanja
// vraća raniju inačicu s tekstom i nazivima fotografija. Spremanjem, objavom
// ili brisanjem nacrta upozorenje nestaje, i na drugom računalu nakon razmjene.
func TestSukobNacrtaPrijaveDvaRacunala(t *testing.T) {
	redoslijedi := []struct {
		naziv string
		prvi  func(*testing.T, *cvor, *cvor)
	}{
		{"a_pa_b", func(t *testing.T, a, b *cvor) { posalji(t, a, b); posalji(t, b, a) }},
		{"b_pa_a", func(t *testing.T, a, b *cvor) { posalji(t, b, a); posalji(t, a, b) }},
	}

	for _, red := range redoslijedi {
		t.Run("spremanje_"+red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured-proba"), noviCvor(t, "teren-proba")
			repoA, repoB := NewPrijavaRepository(a.db, a.rec), NewPrijavaRepository(b.db, b.rec)

			const id = "prijava-nacrt-sukob"
			nuzno(t, repoA.Save(ctxRaz, nacrtProba(id, "Početni naslov", "Početni opis")))
			posalji(t, a, b)

			// Računalo A uredi nacrt dvaput izvan mreže (zadnje na A treba biti vidljivo u sukobu).
			pA, err := repoA.Get(ctxRaz, id)
			nuzno(t, err)
			pA.Naslov, pA.Opis = "Prvi međukorak", "Prvi tekst"
			nuzno(t, repoA.Save(ctxRaz, pA))
			time.Sleep(2 * time.Millisecond)
			pA.Naslov, pA.Opis = "Naslov s ureda", "Raniji opis s ureda"
			pA.Slike = []models.SlikaPrijave{
				{ID: "sl-1", Naziv: "nasip-sjever.jpg", Sirina: 800, Visina: 600, Bajtova: 500},
				{ID: "sl-2", Naziv: "", Sirina: 800, Visina: 600, Bajtova: 400},
			}
			nuzno(t, repoA.Save(ctxRaz, pA))
			time.Sleep(2 * time.Millisecond)

			// Računalo B uredi isti nacrt izvan mreže kasnije.
			pB, err := repoB.Get(ctxRaz, id)
			nuzno(t, err)
			pB.Naslov, pB.Opis = "Naslov s terena", "Kasniji opis s terena"
			nuzno(t, repoB.Save(ctxRaz, pB))

			red.prvi(t, a, b)

			for _, c := range []*cvor{a, b} {
				repo := NewPrijavaRepository(c.db, c.rec)
				got, err := repo.Get(ctxRaz, id)
				nuzno(t, err)
				if got == nil || got.Opis != "Kasniji opis s terena" {
					t.Fatalf("%s: ishod razmjene se ne smije mijenjati: %+v", c.ime, got)
				}
				sukob, err := repo.SukobNacrta(ctxRaz, id)
				nuzno(t, err)
				if sukob == nil || len(sukob.Inacice) != 2 {
					t.Fatalf("%s: SukobNacrta = %+v", c.ime, sukob)
				}
				raniji := sukob.RanijeInacice()
				if len(raniji) != 1 || raniji[0].NodeID != "ured-proba" ||
					raniji[0].Naslov != "Naslov s ureda" || raniji[0].Opis != "Raniji opis s ureda" {
					t.Errorf("%s: ranija inačica = %+v", c.ime, raniji)
				}
				if len(raniji[0].Slike) != 2 || raniji[0].Slike[0] != "nasip-sjever.jpg" || raniji[0].Slike[1] != "bez imena" {
					t.Errorf("%s: fotografije ranije inačice = %+v", c.ime, raniji[0].Slike)
				}
			}

			// Spremanje na A uklanja upozorenje na A odmah, a nakon razmjene i na B.
			time.Sleep(2 * time.Millisecond)
			tr, err := repoA.Get(ctxRaz, id)
			nuzno(t, err)
			tr.Opis = "Spojeni opis s oba računala"
			nuzno(t, repoA.Save(ctxRaz, tr))

			if s, err := repoA.SukobNacrta(ctxRaz, id); err != nil || s != nil {
				t.Fatalf("nakon spremanja na uredu: %+v, %v", s, err)
			}
			if s, err := repoB.SukobNacrta(ctxRaz, id); err != nil || s == nil {
				t.Fatalf("prije razmjene na terenu upozorenje još treba stajati: %+v, %v", s, err)
			}
			posalji(t, a, b)
			if s, err := repoB.SukobNacrta(ctxRaz, id); err != nil || s != nil {
				t.Fatalf("nakon razmjene na terenu upozorenje mora nestati: %+v, %v", s, err)
			}
		})

		t.Run("brisanje_"+red.naziv, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured-proba"), noviCvor(t, "teren-proba")
			repoA, repoB := NewPrijavaRepository(a.db, a.rec), NewPrijavaRepository(b.db, b.rec)
			const id = "prijava-nacrt-brisanje"
			nuzno(t, repoA.Save(ctxRaz, nacrtProba(id, "Početni", "Početni")))
			posalji(t, a, b)
			pA := dohvatiNacrt(t, repoA, id)
			pA.Opis = "Ured"
			nuzno(t, repoA.Save(ctxRaz, pA))
			time.Sleep(2 * time.Millisecond)
			pB := dohvatiNacrt(t, repoB, id)
			pB.Opis = "Teren"
			nuzno(t, repoB.Save(ctxRaz, pB))
			red.prvi(t, a, b)

			time.Sleep(2 * time.Millisecond)
			nuzno(t, repoA.Delete(ctxRaz, id))
			if s, err := repoA.SukobNacrta(ctxRaz, id); err != nil || s != nil {
				t.Fatalf("nakon brisanja sukob mora nestati: %+v, %v", s, err)
			}
		})
	}
}

// Obično redoslijedno uređivanje na dva računala ne daje sukob, sažimanje
// početne verzije ne briše aktivni sukob, objava uklanja sukob, a tri
// računala pokazuju obje ranije inačice.
func TestSukobNacrtaRuboviSazimanjeIObjava(t *testing.T) {
	sNedovrsenima(t)
	ctx := context.Background()

	t.Run("redoslijedno uređivanje bez sukoba", func(t *testing.T) {
		a, b := noviCvor(t, "ured-proba"), noviCvor(t, "teren-proba")
		repoA, repoB := NewPrijavaRepository(a.db, a.rec), NewPrijavaRepository(b.db, b.rec)
		const id = "prijava-redom"
		nuzno(t, repoA.Save(ctx, nacrtProba(id, "Prvi", "Opis 1")))
		posalji(t, a, b)
		pB := dohvatiNacrt(t, repoB, id)
		pB.Opis = "Opis 2"
		nuzno(t, repoB.Save(ctx, pB))
		posalji(t, b, a)
		pA := dohvatiNacrt(t, repoA, id)
		pA.Opis = "Opis 3"
		nuzno(t, repoA.Save(ctx, pA))
		posalji(t, a, b)
		if s, err := repoA.SukobNacrta(ctx, id); err != nil || s != nil {
			t.Errorf("redoslijedno uređivanje na A: %+v, %v", s, err)
		}
		if s, err := repoB.SukobNacrta(ctx, id); err != nil || s != nil {
			t.Errorf("redoslijedno uređivanje na B: %+v, %v", s, err)
		}
	})

	t.Run("bez prethodne verzije nakon sažimanja i s tri računala", func(t *testing.T) {
		a, b, c := noviCvor(t, "ured-proba"), noviCvor(t, "teren-proba"), noviCvor(t, "laptop-proba")
		repoA, repoB, repoC := NewPrijavaRepository(a.db, a.rec), NewPrijavaRepository(b.db, b.rec), NewPrijavaRepository(c.db, c.rec)
		const id = "prijava-tri-cvora"
		nuzno(t, repoA.Save(ctx, nacrtProba(id, "Početni", "Početni")))
		posalji(t, a, b)
		posalji(t, a, c)

		var pocetnaID string
		nuzno(t, a.db.QueryRow(`SELECT version_id FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityPrijave, id).Scan(&pocetnaID))

		pA := dohvatiNacrt(t, repoA, id)
		pA.Opis = "Opis A"
		nuzno(t, repoA.Save(ctx, pA))
		time.Sleep(2 * time.Millisecond)
		pB := dohvatiNacrt(t, repoB, id)
		pB.Opis = "Opis B"
		nuzno(t, repoB.Save(ctx, pB))
		time.Sleep(2 * time.Millisecond)
		pC := dohvatiNacrt(t, repoC, id)
		pC.Opis = "Opis C"
		nuzno(t, repoC.Save(ctx, pC))

		posalji(t, b, a)
		posalji(t, c, a)

		// Obriši početnu verziju iz knjige (kao da ju je starije sažimanje uklonilo).
		_, err := a.db.Exec(`DELETE FROM record_versions WHERE version_id = ?`, pocetnaID)
		nuzno(t, err)

		sukob, err := repoA.SukobNacrta(ctx, id)
		nuzno(t, err)
		if sukob == nil || len(sukob.Inacice) != 3 {
			t.Fatalf("tri računala bez početne verzije: %+v", sukob)
		}
		if got := sukob.RanijeInacice(); len(got) != 2 || got[0].NodeID != "ured-proba" || got[1].NodeID != "teren-proba" {
			t.Errorf("ranije inačice za tri računala: %+v", got)
		}
	})

	t.Run("objavljena prijava i neispravne verzije bez lažnog sukoba", func(t *testing.T) {
		c := noviCvor(t, "ured-proba")
		repo := NewPrijavaRepository(c.db, c.rec)

		// Objavljena verzija u povijesti gasi sukob i kad kasni nacrt stigne naknadno.
		for _, q := range []string{
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000101', 'prijave', 'p-obj', 'ured', '', 1, '{}', '2026-10-01T07:59:00Z')`,
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000102', 'prijave', 'p-obj', 'ured', '', 0, '{"id":"p-obj","naslov":"Objavljena","opis":"Tekst","status":"OBJAVLJENA","objavljeno_at":"2026-10-01T08:00:00Z"}', '2026-10-01T08:00:00Z')`,
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000103', 'prijave', 'p-obj', 'teren', '', 0, '{"id":"p-obj","naslov":"Kasni nacrt","opis":"Tekst","status":"NACRT"}', '2026-10-01T08:05:00Z')`,
		} {
			_, err := c.db.Exec(q)
			nuzno(t, err)
		}
		if s, err := repo.SukobNacrta(ctx, "p-obj"); err != nil || s != nil {
			t.Errorf("objavljena prijava ne smije imati sukob nacrta: %+v, %v", s, err)
		}

		// Neispravan sadržaj, pogrešan ID i prazno računalo ne daju lažni sukob.
		for _, q := range []string{
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000201', 'prijave', 'p-los', '', '', 0, '{"id":"p-los","naslov":"Bez cvora","opis":"X","status":"NACRT"}', '2026-10-01T08:00:00Z')`,
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000202', 'prijave', 'p-los', 'ured', '', 0, '{"id":"druga-id","naslov":"Drugi","opis":"Y","status":"NACRT"}', '2026-10-01T08:01:00Z')`,
			`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
			 VALUES ('01900000-0000-7000-8000-000000000203', 'prijave', 'p-los', 'teren', '', 0, '{"id":"p-los","naslov":"Dobar","opis":"Z","status":"NACRT"}', '2026-10-01T08:02:00Z')`,
		} {
			_, err := c.db.Exec(q)
			nuzno(t, err)
		}
		if s, err := repo.SukobNacrta(ctx, "p-los"); err != nil || s != nil {
			t.Errorf("neispravna ranija verzija ne smije dati sukob: %+v, %v", s, err)
		}

		// Nepostojeći nacrt (< 2 verzije).
		if s, err := repo.SukobNacrta(ctx, "nema-ga"); err != nil || s != nil {
			t.Errorf("nepostojeći nacrt: %+v, %v", s, err)
		}
	})
}

// Plan upita nad 50.000 redaka u record_versions mora koristiti indeks
// idx_versions_entity bez privremenog sortiranja, a kvar baze mora vratiti grešku.
func TestSukobNacrtaPlanIGreskaBaze(t *testing.T) {
	ctx := context.Background()
	c := noviCvor(t, "ured-proba")
	repo := NewPrijavaRepository(c.db, c.rec)

	tx, err := c.db.BeginTx(ctx, nil)
	nuzno(t, err)
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES (?, 'readings', 'r-1', 'ured-proba', '', 0, '{}', '2026-10-01T00:00:00Z')`)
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
		SELECT version_id, node_id, supersedes, archived, payload, created_at
		FROM record_versions
		WHERE entity = ? AND entity_id = ?
		ORDER BY version_id ASC`, EntityPrijave, "p-plan")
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
		t.Fatalf("plan upita na 50.000 redaka nije optimalan:\n%s", tekst)
	}

	poc := time.Now()
	if s, err := repo.SukobNacrta(ctx, "p-plan"); err != nil || s != nil {
		t.Fatalf("upit na 50.000 redaka: %+v, %v", s, err)
	}
	if trajanje := time.Since(poc); trajanje > 500*time.Millisecond {
		t.Errorf("upit na 50.000 redaka trajao je predugo: %v", trajanje)
	}

	if _, err := c.db.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SukobNacrta(ctx, "p-plan"); err == nil {
		t.Error("SukobNacrta bez tablice record_versions nije vratio grešku")
	}
}
