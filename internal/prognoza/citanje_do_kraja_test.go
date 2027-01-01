package prognoza

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// TestCitanjeDoKrajaPrognoza provjerava da prekid čitanja redova (rows.Err)
// zaustavlja upis izdanja, učitavanje operatera, krivulja i dnevnih iz arhive.
func TestCitanjeDoKrajaPrognoza(t *testing.T) {
	t.Run("SpremiZapisIzdanja staje prije upisa kad pukne čitanje tude", func(t *testing.T) {
		db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`INSERT INTO tude (letva, izvor, izdano, ciljni, vrijednost, raspon)
			VALUES ('vodograd', 'izvor-a', 1700000000, 1700003600, 100, 5),
			       ('vodograd', 'izvor-b', 1700000000, 1700003600, 110, 5)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`ALTER TABLE tude RENAME TO tude_pod;
			CREATE VIEW tude AS
			SELECT letva, CASE WHEN izvor = 'izvor-b' THEN json('x') ELSE izvor END AS izvor,
				izdano, ciljni, vrijednost, raspon FROM tude_pod;`); err != nil {
			t.Fatal(err)
		}
		if _, err := SpremiZapisIzdanja(db, ZapisIzdanja{Izdano: 1700000000, Verzija: 1}); err == nil {
			t.Fatal("SpremiZapisIzdanja je uspio iako je čitanje tude puklo na pola")
		}
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM izdanja`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("upisano %d izdanja unatoč prekidu čitanja tude", n)
		}
	})

	t.Run("UcitajOperatere javlja prekid čitanja tablice operateri", func(t *testing.T) {
		db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`INSERT INTO operateri (letva, ulazi, prag, namjesteno)
			VALUES ('letva-a', 'u1', 100, '2026-01-01'), ('letva-b', 'u2', 200, '2026-01-01')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`ALTER TABLE operateri RENAME TO operateri_pod;
			CREATE VIEW operateri AS
			SELECT letva, CASE WHEN letva = 'letva-b' THEN json('x') ELSE ulazi END AS ulazi,
				prag, namjesteno FROM operateri_pod;`); err != nil {
			t.Fatal(err)
		}
		if _, err := UcitajOperatere(db); err == nil {
			t.Fatal("UcitajOperatere je uspio iako je čitanje operateri puklo na pola")
		}
	})

	t.Run("KrivuljeIzArhive javlja prekid čitanja odsječaka", func(t *testing.T) {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := arhiva.PripremiPraznu(db); err != nil {
			t.Fatal(err)
		}
		res, err := db.Exec(`INSERT INTO hq_krivulje (letva, vrijedi_od, vrijedi_do, izvor, napomena)
			VALUES ('vodograd', '2020-01-01', '', 'his', '')`)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO hq_odsjecci (krivulja, od_cm, do_cm, oblik, p1, p2, p3, p4)
			VALUES (?, 0, 100, 'pot', 1, 2, 0, 0), (?, 100, 200, 'lin', 1, 2, 0, 0)`, id, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`ALTER TABLE hq_odsjecci RENAME TO hq_odsjecci_pod;
			CREATE VIEW hq_odsjecci AS
			SELECT krivulja, od_cm, do_cm, CASE WHEN od_cm = 100 THEN json('x') ELSE oblik END AS oblik,
				p1, p2, p3, p4 FROM hq_odsjecci_pod;`); err != nil {
			t.Fatal(err)
		}
		if _, err := KrivuljeIzArhive(context.Background(), db, "vodograd"); err == nil {
			t.Fatal("KrivuljeIzArhive je uspio iako je čitanje hq_odsjecci puklo na pola")
		}
	})

	t.Run("dnevneIzArhive odbacuje nepotpun popis pri prekidu čitanja", func(t *testing.T) {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := arhiva.PripremiPraznu(db); err != nil {
			t.Fatal(err)
		}
		sada := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
		t1 := sada.AddDate(0, 0, -2).Unix()
		t2 := sada.AddDate(0, 0, -1).Unix()
		if _, err := db.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
			VALUES ('vodograd', 'vodostaj', 'dnevni', ?, 100, 'cop', 'srednjak', 1),
			       ('vodograd', 'vodostaj', 'dnevni', ?, 110, 'cop', 'srednjak', 1)`, t1, t2); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(fmt.Sprintf(`ALTER TABLE spoj RENAME TO spoj_pod;
			CREATE VIEW spoj AS
			SELECT letva, velicina, korak, vrijeme,
				CASE WHEN vrijeme = %d THEN json('x') ELSE vrijednost END AS vrijednost,
				izvor, vrsta, tocnost FROM spoj_pod;`, t2)); err != nil {
			t.Fatal(err)
		}
		got := dnevneIzArhive(context.Background(), db, "vodograd", sada)
		if len(got) != 0 {
			t.Fatalf("dnevneIzArhive vratio %d dana pri prekidu čitanja, očekivano 0", len(got))
		}
	})

	t.Run("greške upita u pomoćnim čitačima", func(t *testing.T) {
		db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		tx.Rollback()
		if _, err := zadnjeTudeDo(tx, 1700000000); err == nil {
			t.Error("zadnjeTudeDo na završenoj transakciji: očekivana greška")
		}
		db.Close()
		if _, err := ucitajZaglavljaOperatera(db); err == nil {
			t.Error("ucitajZaglavljaOperatera na zatvorenoj bazi: očekivana greška")
		}
		if _, err := odsjecciKrivuljeArhive(context.Background(), db, 1); err == nil {
			t.Error("odsjecciKrivuljeArhive na zatvorenoj bazi: očekivana greška")
		}
	})
}
