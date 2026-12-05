package arhiva

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// U novoj datoteci prazna stara tablica spoj postaje pogled, a stara shema
// koju gradnja izvrši pri svakom pokretanju pogled ne dira.
func TestPogledSpojaUmjestoPrazneTablice(t *testing.T) {
	db := arhivaStarogOblika(t)
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{shema, shema} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := dopuniShemu(db); err != nil {
		t.Fatal(err)
	}
	if err := PostaviOblikSifara(db); err != nil { // drugi put ništa ne mijenja
		t.Fatal(err)
	}
	if n := broj(t, db, `SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'spoj'`); n != 1 {
		t.Fatal("spoj nije pogled nakon stare sheme")
	}
	upisiSatniNiz(t, db, "osijek", "cop", "vodostaj", time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC), ponovi(200, 24)...)
	if _, err := Spoji(db, "osijek"); err != nil {
		t.Fatal(err)
	}
	if n := broj(t, db, `SELECT count(*) FROM spoj WHERE letva = 'osijek' AND velicina = 'vodostaj' AND korak = 'satni'`); n == 0 {
		t.Error("pogled ne pokazuje složeni spoj")
	}
}

// Arhivi kojoj stari spoj drži vrijednosti oblik šifara se ne postavlja i
// ništa se ne mijenja.
func TestOblikSifaraOdbijaStariSpojSVrijednostima(t *testing.T) {
	db := praznaArhiva(t)
	upisiSatniNiz(t, db, "osijek", "cop", "vodostaj", time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC), ponovi(200, 24)...)
	if _, err := Spoji(db, "osijek"); err != nil {
		t.Fatal(err)
	}
	prije := broj(t, db, `SELECT count(*) FROM spoj`)
	if err := PostaviOblikSifara(db); !errors.Is(err, ErrStariSpoj) {
		t.Fatalf("stari spoj s vrijednostima: %v", err)
	}
	if o, err := OblikSpoja(db); err != nil || o != OblikStari {
		t.Errorf("oblik nakon odbijanja: %d, %v", o, err)
	}
	if n := broj(t, db, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'spoj'`); n != 1 || broj(t, db, `SELECT count(*) FROM spoj`) != prije {
		t.Error("odbijanje je promijenilo stari spoj")
	}
}

// Upiti čitača kroz pogled idu po ključu rječnika nizova i po ključu
// spoj_s; nijedan ne čita cijeli spoj_s. To je razlika između 0,01 s i 5 s
// na arhivi od 124 milijuna vrijednosti.
func TestPlanUpitaKrozPogled(t *testing.T) {
	db := arhivaUSiframa(t)
	for _, letva := range []string{"osijek", "batina"} {
		upisiSatniNiz(t, db, letva, "cop", "vodostaj", time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC), ponovi(200, 48)...)
		if _, err := Spoji(db, letva); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`SELECT vrijeme, vrijednost FROM spoj WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'satni'`,
		`SELECT velicina, korak, count(*) FROM spoj WHERE letva = ? GROUP BY velicina, korak`,
		`SELECT vrijednost, vrijeme FROM spoj WHERE letva = ? AND velicina = 'vodostaj' AND izvor NOT LIKE 'preracun-%' ORDER BY vrijednost DESC LIMIT 1`,
		`SELECT izvor, vrsta, count(*) FROM spoj WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'satni' GROUP BY izvor, vrsta`,
	} {
		plan := planUpita(t, db, q, "osijek")
		if !slices.ContainsFunc(plan, func(r string) bool { return strings.Contains(r, "spoj_nizovi") && strings.HasPrefix(r, "SEARCH") }) ||
			slices.ContainsFunc(plan, func(r string) bool { return strings.HasPrefix(r, "SCAN") }) {
			t.Errorf("upit čita cijelu tablicu:\n%s\n%s", q, strings.Join(plan, "\n"))
		}
	}
}

// planUpita je opis koraka iz EXPLAIN QUERY PLAN.
func planUpita(t *testing.T, db *sql.DB, q string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(`EXPLAIN QUERY PLAN `+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, roditelj, nista int
		var opis string
		if err := rows.Scan(&id, &roditelj, &nista, &opis); err != nil {
			t.Fatal(err)
		}
		out = append(out, opis)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
