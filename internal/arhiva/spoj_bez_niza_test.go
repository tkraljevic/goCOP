package arhiva

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// oblici su oba oblika spoja: stari s tekstom i novi u šiframa.
var oblici = []struct {
	ime   string
	sifre bool
}{{"stari oblik", false}, {"šifre", true}}

// novaArhiva napravi praznu datoteku arhive na putu, u šiframa kad je
// sifre istina.
func novaArhiva(t *testing.T, put string, sifre bool) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", AdresaZaPisanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	if sifre {
		if err := PostaviOblikSifara(db); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// spojVelicine su retci spoja jedne veličine letve.
func spojVelicine(t *testing.T, db *sql.DB, letva, velicina string) []string {
	t.Helper()
	var out []string
	for _, r := range spojKaoTekst(t, db) {
		if strings.HasPrefix(r, letva+velicina) {
			out = append(out, r)
		}
	}
	return out
}

// Kad se makne jedini niz neke veličine, iz spoja nestane i ta veličina, u
// starom obliku i u šiframa. Spoj ostalih veličina letve ostane isti.
// Brojevi su izmišljeni.
func TestMicanjeJedinogNizaVeliciniBriseSpoj(t *testing.T) {
	for _, o := range oblici {
		t.Run(o.ime, func(t *testing.T) {
			koren := t.TempDir()
			baza := filepath.Join(t.TempDir(), "arhiva.db")
			db := novaArhiva(t, baza, o.sifre)
			kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
			if _, err := Upisi(koren, "dunav", "vodograd", "letva-hv", "vodostaj", "satni",
				[]Redak{{Vrijeme: kad, Vrijednost: 123}, {Vrijeme: kad.Add(time.Hour), Vrijednost: 124}}); err != nil {
				t.Fatal(err)
			}
			temperatura, err := Upisi(koren, "dunav", "vodograd", "letva-hv", "temperatura", "satni",
				[]Redak{{Vrijeme: kad, Vrijednost: 8.5}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
				t.Fatal(err)
			}
			if oblik, err := OblikSpoja(db); err != nil || (oblik == OblikSifre) != o.sifre {
				t.Fatalf("oblik spoja %d %v", oblik, err)
			}
			vodostaj := spojVelicine(t, db, "vodograd", "vodostaj")
			if len(vodostaj) == 0 || len(spojVelicine(t, db, "vodograd", "temperatura")) == 0 {
				t.Fatalf("spoj prije micanja:\n%s", strings.Join(spojKaoTekst(t, db), "\n"))
			}

			if err := os.Remove(temperatura); err != nil {
				t.Fatal(err)
			}
			if _, err := MakniNiz(db, baza, koren, "vodograd", "letva-hv", "temperatura", "satni"); err != nil {
				t.Fatal(err)
			}
			if ostalo := spojVelicine(t, db, "vodograd", "temperatura"); len(ostalo) != 0 {
				t.Errorf("spoj veličine bez niza je ostao: %v", ostalo)
			}
			if poslije := spojVelicine(t, db, "vodograd", "vodostaj"); !slices.Equal(poslije, vodostaj) {
				t.Errorf("spoj vodostaja promijenjen:\nprije  %v\nposlije %v", vodostaj, poslije)
			}
		})
	}
}

// Spoj letve koja nema nijedan niz briše se i pri spajanju cijele arhive i
// pri spajanju letve u zatečenoj transakciji (ugradnja paketa), a spoj
// letve s nizom ostaje.
func TestSpojBezNizaPriSvakomSpajanju(t *testing.T) {
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC).Unix()
	for _, o := range oblici {
		for _, nacin := range []struct {
			ime   string
			spoji func(*sql.DB) error
		}{
			{"cijela arhiva", func(db *sql.DB) error { _, err := Spoji(db, ""); return err }},
			{"letva u transakciji", func(db *sql.DB) error {
				return uTransakciji(db, func(tx Izvrsitelj) error { _, err := SpojiU(tx, "bez-nizova"); return err })
			}},
		} {
			db := novaArhiva(t, filepath.Join(t.TempDir(), "a.db"), o.sifre)
			p, err := noviPisacSpoja(db)
			if err != nil {
				t.Fatal(err)
			}
			for _, letva := range []string{"bez-nizova", "s-nizom"} {
				if err := p.upisi(letva, "vodostaj", "satni", kad, spojena{v: 100, izvor: "cop", vrsta: "trenutna", tocnost: 3}); err != nil {
					t.Fatal(err)
				}
			}
			res, err := db.Exec(`INSERT INTO nizovi (zona, sliv, letva, izvor, velicina, vrsta, zapisa)
				VALUES ('UTC', 'drava', 's-nizom', 'cop', 'vodostaj', 'satni', 1)`)
			if err != nil {
				t.Fatal(err)
			}
			id, err := res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, 100)`, id, kad); err != nil {
				t.Fatal(err)
			}
			if err := nacin.spoji(db); err != nil {
				t.Fatalf("%s, %s: %v", o.ime, nacin.ime, err)
			}
			if n := broj(t, db, `SELECT count(*) FROM spoj WHERE letva = 'bez-nizova'`); n != 0 {
				t.Errorf("%s, %s: spoj letve bez nizova ostao je (%d)", o.ime, nacin.ime, n)
			}
			if n := broj(t, db, `SELECT count(*) FROM spoj WHERE letva = 's-nizom'`); n == 0 {
				t.Errorf("%s, %s: spoj letve s nizom je nestao", o.ime, nacin.ime)
			}
		}
	}
}

// Kvar pri traženju ili brisanju spoja bez niza javi se greškom spajanja.
func TestSpojBezNizaKvar(t *testing.T) {
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC).Unix()
	pripremi := func(sifre bool) *sql.DB {
		db := novaArhiva(t, filepath.Join(t.TempDir(), "a.db"), sifre)
		p, err := noviPisacSpoja(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.upisi("bez-nizova", "vodostaj", "satni", kad, spojena{v: 1, izvor: "cop", vrsta: "trenutna"}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	for _, c := range []struct {
		opis  string
		sifre bool
		kvar  string
	}{
		{"stari spoj odbije brisanje", false, `CREATE TRIGGER k BEFORE DELETE ON spoj BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"nema starog spoja", false, `DROP TABLE spoj`},
		{"nema vrijednosti spoja u šiframa", true, `DROP VIEW spoj; DROP TABLE spoj_s`},
		{"oznaka oblika nije broj", true, `UPDATE oblik SET spoj = 'x'`},
		{"letva u rječniku nizova je prazna", true, `CREATE TABLE n2 (id INTEGER PRIMARY KEY, letva TEXT, velicina TEXT);
			INSERT INTO n2 SELECT id, NULL, velicina FROM spoj_nizovi; DROP VIEW spoj; DROP TABLE spoj_nizovi;
			ALTER TABLE n2 RENAME TO spoj_nizovi`},
	} {
		db := pripremi(c.sifre)
		if _, err := db.Exec(c.kvar); err != nil {
			t.Fatalf("%s: %v", c.opis, err)
		}
		if _, err := Spoji(db, ""); err == nil {
			t.Errorf("%s: spajanje je prošlo bez greške", c.opis)
		}
	}

	// Nad zatvorenom arhivom oblik spoja se ne da pročitati, pa ni pisač
	// za novi spoj ne nastaje.
	db := pripremi(false)
	db.Close()
	if _, err := pisacNakonBrisanja(db, "bez-nizova", "vodostaj"); err == nil {
		t.Error("pisač je nastao nad zatvorenom arhivom")
	}
}
