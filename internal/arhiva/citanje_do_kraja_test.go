package arhiva

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestCitanjeDoKraja provjerava da prekid čitanja redova (rows.Err) zaustavi
// spajanje prije prepisivanja tablice spoj i učitavanje dijelova paketa.
func TestCitanjeDoKraja(t *testing.T) {
	t.Run("spojiJedan ne prepisuje spoj kad pukne čitanje nizova", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		if _, err := r.db.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
			VALUES ('vodograd', 'vodostaj', 'satni', 1700000000, 123, 'cop', 'trenutna', 1)`); err != nil {
			t.Fatal(err)
		}
		kvar := upitSKvarom{
			r.db,
			"SELECT id, izvor, vrsta FROM nizovi",
			"SELECT 1, 'cop', 'satni' UNION ALL SELECT 2, json('x'), 'satni'",
		}
		if _, err := spojiJedan(kvar, "vodograd", "vodostaj", []string{"cop"}, nil); err == nil {
			t.Fatal("spojiJedan je uspio iako je čitanje nizova puklo na pola")
		}
		if n := broj(t, r.db, `SELECT count(*) FROM spoj WHERE letva = 'vodograd'`); n != 1 {
			t.Fatalf("postojeći spoj je promijenjen (%d redaka umjesto 1)", n)
		}
	})

	t.Run("ucitajNizove javlja prekid očitanja", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		upisiNiz(t, r.db, "vodograd", "cop", "vodostaj", "satni", satni(0, 1)...)
		kvar := upitSKvarom{
			r.db,
			"SELECT vrijeme, vrijednost FROM ocitanja",
			"SELECT 1700000000, 100.0 UNION ALL SELECT 1700003600, json('x')",
		}
		if _, _, _, err := ucitajNizove(kvar, "vodograd"); err == nil {
			t.Fatal("ucitajNizove nije javilo prekid čitanja očitanja")
		}
	})

	t.Run("ucitajKrivulje javlja prekid krivulja i odsječaka", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		res, err := r.db.Exec(`INSERT INTO hq_krivulje (letva, vrijedi_od, vrijedi_do, izvor, napomena)
			VALUES ('vodograd', '2020-01-01', '', 'his', '')`)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.db.Exec(`INSERT INTO hq_odsjecci (krivulja, od_cm, do_cm, oblik, p1, p2, p3, p4)
			VALUES (?, 0, 500, 'pot', 1, 2, 0, 0)`, id); err != nil {
			t.Fatal(err)
		}
		kvarK := upitSKvarom{
			r.db,
			"FROM hq_krivulje",
			"SELECT 1, '2020-01-01', '', 'his', '' UNION ALL SELECT 2, json('x'), '', 'his', ''",
		}
		if _, err := ucitajKrivulje(kvarK, "vodograd"); err == nil {
			t.Fatal("ucitajKrivulje nije javilo prekid čitanja krivulja")
		}
		kvarO := upitSKvarom{
			r.db,
			"FROM hq_odsjecci",
			"SELECT 0.0, 500.0, 'pot', 1.0, 2.0, 0.0, 0.0 UNION ALL SELECT 500.0, 600.0, json('x'), 1.0, 2.0, 0.0, 0.0",
		}
		if _, err := ucitajKrivulje(kvarO, "vodograd"); err == nil {
			t.Fatal("ucitajKrivulje nije javilo prekid čitanja odsječaka")
		}
	})

	t.Run("ucitajProfile javlja prekid profila i točaka", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		res, err := r.db.Exec(`INSERT INTO profili (letva, datum, vodostaj, kota_nule, pomak_m, crtaj)
			VALUES ('vodograd', '2020-01-01', 100, 80, 0, 1)`)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.db.Exec(`INSERT INTO profil_tocke (profil, stacionaza, visina) VALUES (?, 0, 80)`, id); err != nil {
			t.Fatal(err)
		}
		kvarP := upitSKvarom{
			r.db,
			"FROM profili",
			"SELECT 1, '2020-01-01', 100.0, 80.0, 0.0, 1 UNION ALL SELECT 2, json('x'), 100.0, 80.0, 0.0, 1",
		}
		if _, err := ucitajProfile(kvarP, "vodograd"); err == nil {
			t.Fatal("ucitajProfile nije javilo prekid čitanja profila")
		}
		kvarT := upitSKvarom{
			r.db,
			"FROM profil_tocke",
			"SELECT 0.0, 80.0 UNION ALL SELECT 10.0, json('x')",
		}
		if _, err := ucitajProfile(kvarT, "vodograd"); err == nil {
			t.Fatal("ucitajProfile nije javilo prekid čitanja točaka")
		}
	})

	t.Run("ucitajPromjene javlja prekid promjena kote", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		kvar := upitSKvarom{
			r.db,
			"FROM promjene_kote",
			"SELECT '2020-01-01', 5.0, 'his', '' UNION ALL SELECT json('x'), 5.0, 'his', ''",
		}
		if _, err := ucitajPromjene(kvar, "vodograd"); err == nil {
			t.Fatal("ucitajPromjene nije javilo prekid čitanja")
		}
	})

	t.Run("putBaze vraća stazu datoteke i prazno za memoriju", func(t *testing.T) {
		put := filepath.Join(t.TempDir(), "arhiva.db")
		db, err := sql.Open("sqlite", put)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if got := putBaze(db); filepath.Clean(got) != filepath.Clean(put) {
			stvarni, err := filepath.EvalSymlinks(put)
			if err != nil || got != stvarni {
				t.Fatalf("putBaze(datoteka) = %q, očekivano %q", got, stvarni)
			}
		}
		mem, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer mem.Close()
		if got := putBaze(mem); got != "" {
			t.Fatalf("putBaze(:memory:) = %q, očekivano prazno", got)
		}
	})

	t.Run("greške upita i čitanja redova u pomoćnim čitačima", func(t *testing.T) {
		r := novoRacunalo(t, "a")
		if _, err := nizoviZaSpoj(upitSKvarom{r.db, "FROM nizovi", nemaTablice}, "vodograd", "vodostaj"); err == nil {
			t.Error("nizoviZaSpoj: očekivana greška upita")
		}
		if _, err := nizoviZaSpoj(upitSKvarom{r.db, "FROM nizovi", "SELECT NULL, NULL, NULL"}, "vodograd", "vodostaj"); err == nil {
			t.Error("nizoviZaSpoj: očekivana greška skeniranja")
		}
		if _, _, err := ucitajOcitanjaNiza(upitSKvarom{r.db, "FROM ocitanja", nemaTablice}, 1); err == nil {
			t.Error("ucitajOcitanjaNiza: očekivana greška upita")
		}
		if _, _, err := ucitajOcitanjaNiza(upitSKvarom{r.db, "FROM ocitanja", "SELECT NULL, NULL"}, 1); err == nil {
			t.Error("ucitajOcitanjaNiza: očekivana greška skeniranja")
		}
		if _, err := ucitajOdsjeckeKrivulje(upitSKvarom{r.db, "FROM hq_odsjecci", nemaTablice}, 1); err == nil {
			t.Error("ucitajOdsjeckeKrivulje: očekivana greška upita")
		}
		if _, err := ucitajOdsjeckeKrivulje(upitSKvarom{r.db, "FROM hq_odsjecci", "SELECT NULL, NULL, NULL, NULL, NULL, NULL, NULL"}, 1); err == nil {
			t.Error("ucitajOdsjeckeKrivulje: očekivana greška skeniranja")
		}
		if _, err := ucitajTockeProfila(upitSKvarom{r.db, "FROM profil_tocke", nemaTablice}, 1); err == nil {
			t.Error("ucitajTockeProfila: očekivana greška upita")
		}
		if _, err := ucitajTockeProfila(upitSKvarom{r.db, "FROM profil_tocke", "SELECT NULL, NULL"}, 1); err == nil {
			t.Error("ucitajTockeProfila: očekivana greška skeniranja")
		}
		if _, _, _, err := ucitajNizove(upitSKvarom{r.db, "FROM nizovi",
			"SELECT 1,'','','','','',0,'','',0,'','','','' UNION ALL SELECT 2,json('x'),'','','','',0,'','',0,'','','',''"}, "vodograd"); err == nil {
			t.Error("ucitajNizove: očekivana greška na pola popisa nizova")
		}
		if _, err := ucitajKrivulje(upitSKvarom{r.db, "FROM hq_krivulje", "SELECT NULL, NULL, NULL, NULL, NULL"}, "vodograd"); err == nil {
			t.Error("ucitajKrivulje: očekivana greška skeniranja")
		}
	})
}
