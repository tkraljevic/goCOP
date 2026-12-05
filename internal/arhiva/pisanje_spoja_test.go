package arhiva

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// arhivaUSiframa je prazna arhiva u novom obliku spoja.
func arhivaUSiframa(t *testing.T) *sql.DB {
	t.Helper()
	db := praznaArhiva(t)
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// spojKaoTekst je cijeli spoj arhive, u kojem god obliku bio, kao poredani
// retci teksta.
func spojKaoTekst(t *testing.T, db *sql.DB) []string {
	t.Helper()
	oblik, err := OblikSpoja(db)
	if err != nil {
		t.Fatal(err)
	}
	upit := `SELECT letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost FROM spoj`
	if oblik == OblikSifre {
		upit = `SELECT n.letva, n.velicina, n.korak, s.vrijeme, s.vrijednost, i.izvor, i.vrsta, s.tocnost
			FROM spoj_s s JOIN spoj_nizovi n ON n.id = s.niz JOIN spoj_izvori i ON i.id = s.izvor`
	}
	rows, err := db.Query(upit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var letva, velicina, korak, izvor, vrsta string
		var kad int64
		var v, tocnost float64
		if err := rows.Scan(&letva, &velicina, &korak, &kad, &v, &izvor, &vrsta, &tocnost); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(letva, velicina, korak, kad, v, izvor, vrsta, tocnost))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// Ista letva složena u starom obliku i u šiframa daje iste vrijednosti, s
// istim izvorom i točnošću; ponovna gradnja zamijeni spoj, ne doda mu.
func TestGradnjaSpojaUObaOblika(t *testing.T) {
	od := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	stara, nova := praznaArhiva(t), arhivaUSiframa(t)
	for _, db := range []*sql.DB{stara, nova} {
		upisiSatniNiz(t, db, "osijek", "cop", "vodostaj", od, append(ponovi(200, 12), ponovi(230, 14)...)...)
		upisiSatniNiz(t, db, "osijek", "cop", "oborina", od, ponovi(0.5, 24)...)
		for range 2 {
			if _, err := Spoji(db, "osijek"); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, n := spojKaoTekst(t, stara), spojKaoTekst(t, nova)
	if len(s) == 0 || !slices.Equal(s, n) {
		t.Fatalf("spoj u starom obliku (%d) i u šiframa (%d) se razlikuju", len(s), len(n))
	}
	if k := broj(t, nova, `SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'spoj'`); k != 1 {
		t.Error("u arhivi u šiframa spoj nije pogled")
	}
	if a, b := broj(t, nova, `SELECT count(*) FROM spoj`), broj(t, nova, `SELECT count(*) FROM spoj_s`); a != b {
		t.Errorf("pogled pokazuje %d vrijednosti, a u šiframa ih je %d", a, b)
	}
	if a, b := uSpoju(stara, OblikStari, "osijek", "cop", "vodostaj"), uSpoju(nova, OblikSifre, "osijek", "cop", "vodostaj"); a == 0 || a != b {
		t.Errorf("broj u spoju za ispis: stari %d, šifre %d", a, b)
	}
}

// Ugradnja paketa u arhivu u šiframa složi isti spoj kao u staru, a
// ponovljena ugradnja zamijeni stari spoj letve.
func TestUgradnjaPaketaUSifre(t *testing.T) {
	izvor := napraviArhivu(t, filepath.Join(t.TempDir(), "izvor.db"))
	upisiSatniNiz(t, izvor, "primjer", "his2000", "vodostaj", time.Unix(1000000000, 0), -118, -117, -119, 0, 775)
	var paket bytes.Buffer
	if _, err := Izvezi(izvor, "primjer", 1, "cvor-a", &paket); err != nil {
		t.Fatal(err)
	}
	s, err := Procitaj(bytes.NewReader(paket.Bytes()), int64(paket.Len()))
	if err != nil {
		t.Fatal(err)
	}
	put := func(ime string) string { return filepath.Join(t.TempDir(), ime) }
	staraPut, novaPut := put("stara.db"), put("nova.db")
	stara, nova := napraviArhivu(t, staraPut), napraviArhivu(t, novaPut)
	if err := PostaviOblikSifara(nova); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Ugradi(stara, staraPut, s); err != nil {
			t.Fatal(err)
		}
		if err := Ugradi(nova, novaPut, s); err != nil {
			t.Fatal(err)
		}
	}
	a, b := spojKaoTekst(t, stara), spojKaoTekst(t, nova)
	if len(a) == 0 || !slices.Equal(a, b) {
		t.Errorf("ugradnja: stari oblik %d, šifre %d redaka, a moraju biti isti", len(a), len(b))
	}

	// bez rječnika ugradnja u šifre stane prije nego što išta promijeni
	if _, err := nova.Exec(`DROP TABLE spoj_nizovi`); err != nil {
		t.Fatal(err)
	}
	if err := Ugradi(nova, novaPut, s); err == nil {
		t.Error("ugradnja bez rječnika prošla je bez greške")
	}
	if n := broj(t, nova, `SELECT count(*) FROM spoj_s`); n != len(b) {
		t.Errorf("nakon neuspjele ugradnje u spoju %d redaka, bilo ih je %d", n, len(b))
	}
}

// Greške pri pisanju spoja javljaju se: oblik se ne da pročitati, rječnik
// ili spoj odbiju upis, brisanje padne.
func TestPisanjeSpojaGreske(t *testing.T) {
	od := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	spoji := func(db *sql.DB) error {
		_, err := Spoji(db, "osijek")
		return err
	}
	pripremi := func(stari bool) *sql.DB {
		db := praznaArhiva(t)
		if !stari {
			if err := PostaviOblikSifara(db); err != nil {
				t.Fatal(err)
			}
		}
		upisiSatniNiz(t, db, "osijek", "cop", "vodostaj", od, ponovi(200, 24)...)
		return db
	}
	for _, c := range []struct {
		opis  string
		stari bool
		kvar  string
	}{
		{"spoj_s odbije upis", false, `CREATE TRIGGER k BEFORE INSERT ON spoj_s BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"nema rječnika izvora", false, `DROP TABLE spoj_izvori`},
		{"rječnik nizova odbije upis", false, `CREATE TRIGGER k BEFORE INSERT ON spoj_nizovi BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"nema rječnika nizova", false, `DROP TABLE spoj_nizovi`},
		{"oznaka oblika nije broj", false, `UPDATE oblik SET spoj = 'x'`},
		{"stari spoj odbije brisanje", true, `CREATE TRIGGER k BEFORE DELETE ON spoj BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"stari spoj odbije upis", true, `CREATE TRIGGER k BEFORE INSERT ON spoj BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
	} {
		db := pripremi(c.stari)
		if c.stari {
			if err := spoji(db); err != nil { // da brisanje ima što obrisati
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(c.kvar); err != nil {
			t.Fatalf("%s: %v", c.opis, err)
		}
		if err := spoji(db); err == nil {
			t.Errorf("%s: gradnja spoja prošla je bez greške", c.opis)
		}
	}
	db := pripremi(false)
	if _, err := db.Exec(`UPDATE oblik SET spoj = 'x'`); err != nil {
		t.Fatal(err)
	}
	if _, err := nadiSirotane(db, nil, "", nil); err != nil {
		t.Errorf("nečitljiv oblik srušio je popis sirotana: %v", err)
	}
	// pokvaren redak popisa nizova javi se, ne preskoči
	if _, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa, osvjezeno)
		VALUES ('drava', 'osijek', 'stari', 'vodostaj', 'satni', 'nije broj', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := nadiSirotane(db, nil, "", nil); err == nil {
		t.Error("pokvaren redak popisa nizova prošao je bez greške")
	}
	sirotani := []Sirotan{{Letva: "osijek", Izvor: "cop", Velicina: "vodostaj", USpoju: 7}}
	brojiUSpoju(db, sirotani)
	if sirotani[0].USpoju != 7 {
		t.Errorf("uz nečitljiv oblik brojka je promijenjena u %d", sirotani[0].USpoju)
	}
	db.Close()
	if n := uSpoju(db, OblikSifre, "osijek", "cop", "vodostaj"); n != 0 {
		t.Errorf("zatvorena baza: u spoju %d", n)
	}
}
