package web

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/kisomjeri"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// TestCitanjeDoKrajaWeb provjerava da prekid čitanja redova (rows.Err) ne vraća
// djelomičan popis letava, oborina, snijega ni dana prognoze.
func TestCitanjeDoKrajaWeb(t *testing.T) {
	ctx := context.Background()

	t.Run("brojkeRadneBaze odbacuje djelomičan popis letava", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		sada := time.Now().UTC()
		kad := sada.Format(time.RFC3339)
		for _, r := range [][2]string{{"st-1", "letva-a"}, {"st-2", "letva-b"}} {
			if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?,?,?,?,?)`,
				r[0], r[1], "Postaja "+r[1], kad, kad); err != nil {
				t.Fatal(err)
			}
			if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
				VALUES (?,?,?,100,'MANUAL',?,?)`, "rd-"+r[0], r[0], sada.Add(-time.Hour), kad, kad); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE stations RENAME TO stations_pod;
			CREATE VIEW stations AS SELECT id, CASE WHEN id = 'st-2' THEN json('x') ELSE code END AS code,
				name, stationing, watercourse, watercourse_code, created_at, updated_at FROM stations_pod;`); err != nil {
			t.Fatal(err)
		}
		srv := &Server{db: baza}
		var b BrojkePodataka
		letve := map[string]bool{}
		srv.brojkeRadneBaze(ctx, &b, letve)
		if b.LetviUzivo != 0 || len(letve) != 0 {
			t.Fatalf("brojkeRadneBaze upisao LetviUzivo=%d, letve=%v pri prekidu čitanja", b.LetviUzivo, letve)
		}
	})

	t.Run("snijegIzBaze, nizKise, prognozaSati i daniTocke odbacuju prekinuto čitanje", func(t *testing.T) {
		o := novaKisaOkolina(t)
		sada := time.Date(2026, 6, 15, 12, 0, 0, 0, models.Zagreb)
		ponoc := ponocDana(sada)
		prviSat := ponoc.Unix() / 3600
		// Upiši 25 sati (od ponoci) tako da daniTocke ima dovoljno sati za dan,
		// te prošli i budući sati za snijegIzBaze, nizKise i prognozaSati.
		for i := int64(0); i <= 30; i++ {
			sat := prviSat + i
			prog := 0
			if sat > sada.Unix()/3600 {
				prog = 1
			}
			if _, err := o.obo.Exec(`INSERT INTO satne (kisomjer, sat, prognoza, oborina, snijeg, temperatura, preuzeto)
				VALUES ('izv', ?, ?, 2.0, 1.0, 15.0, 1700000000)`, sat, prog); err != nil {
				t.Fatal(err)
			}
		}
		satKvaraProslo := sada.Unix()/3600 - 1
		satKvaraBuduce := sada.Unix()/3600 + 2
		if _, err := o.obo.Exec(fmt.Sprintf(`ALTER TABLE satne RENAME TO satne_pod;
			CREATE VIEW satne AS
			SELECT kisomjer, sat, prognoza,
				CASE WHEN sat IN (%d, %d) THEN json('x') ELSE oborina END AS oborina,
				CASE WHEN sat IN (%d, %d) THEN json('x') ELSE snijeg END AS snijeg,
				temperatura
			FROM satne_pod;`, satKvaraProslo, satKvaraBuduce, satKvaraProslo, satKvaraBuduce)); err != nil {
			t.Fatal(err)
		}

		h := &KisomjerStranicaHandler{
			arhiva:   func() *repository.ArhivaRepository { return nil },
			mjerenja: func() *kisomjeri.Spremiste { return o.sp },
		}
		od := ponoc
		do := sada
		poSatu, poDanu := h.snijegIzBaze(ctx, "izv", od, do)
		if len(poSatu) != 0 || len(poDanu) != 0 {
			t.Errorf("snijegIzBaze vratio (%d, %d) pri prekidu čitanja", len(poSatu), len(poDanu))
		}
		satni, dnevni := h.nizKise(ctx, models.Kisomjer{Code: "izv", Vrsta: models.KisomjerIzvedeni}, od, do)
		if len(satni) != 0 || len(dnevni) != 0 {
			t.Errorf("nizKise vratio (%d, %d) pri prekidu čitanja", len(satni), len(dnevni))
		}
		prog := h.prognozaSati(ctx, &KisomjerStranica{prognozaCode: "izv"}, sada, 6)
		if len(prog) != 0 {
			t.Errorf("prognozaSati vratio %d stupaca pri prekidu čitanja", len(prog))
		}
		dani := daniTocke(o.sp, "izv", sada)
		if len(dani) != 0 {
			t.Errorf("daniTocke vratio %d dana pri prekidu čitanja", len(dani))
		}
		if _, err := citajSatneOborineBaze(ctx, o.obo, "izv", od, do); err == nil {
			t.Error("citajSatneOborineBaze: očekivana greška prekida čitanja")
		}
		if _, err := o.obo.Exec(`DROP VIEW satne`); err != nil {
			t.Fatal(err)
		}
		if _, err := citajSatneOborineBaze(ctx, o.obo, "izv", od, do); err == nil {
			t.Error("citajSatneOborineBaze bez tablice: očekivana greška upita")
		}
	})
}
