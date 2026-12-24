package ledger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// Popravak mijenja samo vrijeme nastanka, i to samo zadanim entitetima i
// samo kad je izvan godina od 1. do 9999.: živoj verziji i brisanju. Novo je
// vrijeme iz oznake. Vlastitoj mijenja i vrijeme primanja, pa je naknadni
// potpis prepozna; potpisanoj skida potpis i javi je. Verzija koja je pod
// imenom ovog računala stigla izvana ne potpiše se ni kad joj je vrijeme
// primanja jednako onome iz oznake, a ni ona koja vremena primanja nema.
func TestPopraviNastanak(t *testing.T) {
	uzNemoguca(t, func(t *testing.T, nemoguce time.Time) {
		ctx, db := context.Background(), openTestDB(t)
		rec := New(db, "cop-osijek")
		prije := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Millisecond)
		upisi := func(n int, entitet, autor, potpis string, spomenik bool, nastala time.Time, primljena any) string {
			id := oznakaU(prije.Add(time.Duration(n)*time.Second), fmt.Sprintf("%012d", n))
			if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at, primljeno, potpis, kljuc_autora)
				VALUES (?, ?, ?, ?, ?, '{"a":1}', ?, ?, ?, ?)`, id, entitet, fmt.Sprint("z", n), autor, spomenik, nastala, primljena, potpis, potpis); err != nil {
				t.Fatal(err)
			}
			return id
		}
		vlastita := upisi(1, "users", "cop-osijek", "", false, nemoguce, nemoguce)
		tudja := upisi(2, "users", "laptop-a", "", false, nemoguce, prije)
		brisanje := upisi(3, "duties", "laptop-a", "", true, nemoguce, prije)
		potpisana := upisi(4, "duties", "laptop-a", "UA==", false, nemoguce, prije)
		ispravna := upisi(5, "users", "laptop-a", "UA==", false, prije, prije)
		druga := upisi(6, "stations", "laptop-a", "", false, nemoguce, prije)
		// pod imenom ovog računala stigla izvana, i to baš u trenutku iz oznake
		stigla := upisi(7, "users", "cop-osijek", "", false, nemoguce, prije.Add(7*time.Second))
		tudjaJednaka := upisi(8, "users", "laptop-a", "", false, nemoguce, nemoguce)
		bezPrimanja := upisi(9, "duties", "cop-osijek", "", false, nemoguce, nil)
		tekst := func(id, stupac string) (v string) {
			if err := db.QueryRow(`SELECT COALESCE(CAST(`+stupac+` AS TEXT), '') FROM record_versions WHERE version_id = ?`, id).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		ostalo := `entity || entity_id || node_id || supersedes || archived || payload || schema_version || channel`
		sve := []string{vlastita, tudja, brisanje, potpisana, ispravna, druga, stigla, tudjaJednaka, bezPrimanja}
		bilo, primljeno := map[string]string{}, map[string]string{}
		for _, id := range sve {
			bilo[id], primljeno[id] = tekst(id, ostalo), tekst(id, "primljeno")
		}
		nedirnuto := tekst(ispravna, "created_at") + tekst(ispravna, "potpis") + tekst(druga, "created_at")

		if n, bez, err := rec.PopraviNastanak(ctx); n != 0 || bez != nil || err != nil {
			t.Errorf("bez entiteta: %d %v %v", n, bez, err)
		}
		var dnevnik bytes.Buffer
		log.SetOutput(&dnevnik)
		n, bez, err := rec.PopraviNastanak(ctx, "users", "duties")
		log.SetOutput(os.Stderr)
		if zapis := dnevnik.String(); strings.Count(zapis, "ostaje bez potpisa") != 2 || !strings.Contains(zapis, stigla) || !strings.Contains(zapis, bezPrimanja) {
			t.Errorf("dnevnik: %s", zapis)
		}
		if err != nil || n != 7 || !slices.Equal(bez, []string{potpisana}) {
			t.Fatalf("popravljeno %d, bez potpisa %v (%v)", n, bez, err)
		}
		for i, id := range sve[:4] {
			v := redakStarih(t, rec, id)
			if !v.CreatedAt.Equal(prije.Add(time.Duration(i+1)*time.Second)) || v.Potpis != "" || v.KljucAutora != "" {
				t.Errorf("verzija %d: nastala %v, potpis %q", i+1, v.CreatedAt, v.Potpis)
			}
			if kasnije := tekst(id, "primljeno"); (kasnije == tekst(id, "created_at")) != (id == vlastita) || id != vlastita && kasnije != primljeno[id] {
				t.Errorf("verzija %d: primljena %s", i+1, kasnije)
			}
		}
		for _, id := range sve {
			if tekst(id, ostalo) != bilo[id] {
				t.Errorf("verzija %s promijenjena: %s", id, tekst(id, ostalo))
			}
		}
		if tekst(ispravna, "created_at")+tekst(ispravna, "potpis")+tekst(druga, "created_at") != nedirnuto {
			t.Error("promijenjena je ispravna verzija ili verzija drugog entiteta")
		}
		if tekst(stigla, "primljeno") == tekst(stigla, "created_at") || tekst(tudjaJednaka, "primljeno") != primljeno[tudjaJednaka] {
			t.Errorf("vrijeme primanja: stigla %s, tuđa %s", tekst(stigla, "primljeno"), tekst(tudjaJednaka, "primljeno"))
		}
		if n, bez, err := rec.PopraviNastanak(ctx, "users", "duties"); n != 0 || bez != nil || err != nil {
			t.Errorf("drugi put: %d %v %v", n, bez, err)
		}

		// vlastita se nakon popravka potpiše, potpisom koji vrijedi i nad
		// istom verzijom popravljenom na drugom računalu
		_, kljuc, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		rec.PostaviPotpisnika(func(v Version) (string, string, error) {
			return razmjena.PotpisiVerziju(kljuc, protokolStarih, podaciStarih(v))
		})
		if n, err := rec.PotpisiVlastiteStare(ctx, []string{"users", "duties"}, func(Version) {}); n != 1 || err != nil {
			t.Fatalf("potpisano %d (%v)", n, err)
		}
		for _, id := range []string{stigla, bezPrimanja} {
			if redakStarih(t, rec, id).Potpis != "" {
				t.Errorf("potpisana je verzija %s, za koju se ne zna je li napisana ovdje", id)
			}
		}
		v := redakStarih(t, rec, vlastita)
		drugdje := v
		drugdje.CreatedAt = nemoguce
		if err := razmjena.ProvjeriPotpisVerzije(protokolStarih, podaciStarih(SNastankomIzOznake(drugdje)), v.Potpis, v.KljucAutora); err != nil {
			t.Errorf("potpis ne vrijedi nad istom verzijom drugog računala: %v", err)
		}
	})
}

// Vrijeme iz oznake ne ovisi o satu računala, pa ni oznaka ispred sata ne
// daje svakom računalu drugo vrijeme
func TestNastanakIzOznake(t *testing.T) {
	buduca := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Millisecond)
	for id, zelim := range map[string]time.Time{
		oznakaU(buduca, "000000000001"):        buduca,
		"nije-oznaka":                          time.Unix(0, 0).UTC(),
		"ffffffff-ffff-7fff-bfff-ffffffffffff": time.Unix(0, 0).UTC(), // godina 10889.
	} {
		if ima := NastanakIzOznake(id); !ima.Equal(zelim) {
			t.Errorf("%s: %v, a treba %v", id, ima, zelim)
		}
	}
}

// Greška baze ne ostavi knjigu napola popravljenu
func TestPopraviNastanakGreske(t *testing.T) {
	ctx := context.Background()
	for opis, kvar := range map[string]string{
		"upis": `CREATE TRIGGER kvar BEFORE UPDATE ON record_versions WHEN old.entity_id = 'z2' AND new.created_at <> old.created_at BEGIN SELECT RAISE(ABORT, 'kvar'); END`,
		"primanje": `CREATE TRIGGER kvar BEFORE UPDATE OF primljeno ON record_versions WHEN old.entity_id = 'z2' AND new.created_at = old.created_at
			BEGIN SELECT RAISE(ABORT, 'kvar'); END`,
		"čitanje": `ALTER TABLE record_versions RENAME COLUMN potpis TO x`,
	} {
		db := openTestDB(t)
		rec := New(db, "a")
		for i, z := range []string{"z1", "z2"} {
			id := oznakaU(time.Now(), fmt.Sprintf("%012d", i))
			if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, primljeno) VALUES (?, 'users', ?, 'a', '{}', ?, ?)`,
				id, z, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), NastanakIzOznake(id)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		if n, _, err := rec.PopraviNastanak(ctx, "users"); err == nil || n != 0 {
			t.Errorf("%s: %d, %v", opis, n, err)
		}
		var ostalo int
		if err := db.QueryRow(`SELECT count(*) FROM record_versions WHERE ` + izvanGodina).Scan(&ostalo); err != nil || ostalo != 2 {
			t.Errorf("%s: nepopravljenih %d (%v)", opis, ostalo, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := rec.PopraviNastanak(ctx, "users"); err == nil {
			t.Error("zatvorena baza bez greške")
		}
	}
}
