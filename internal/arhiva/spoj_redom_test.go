package arhiva

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Pet gradnji istog ulaza daje spoj isti bajt po bajt, u starom obliku i u
// šiframa, i kad sate jednog dana daju dva izvora: sati se zbrajaju
// poredani po vremenu, izvor dana je izvor zadnjeg sata, a spoj se upisuje
// istim redom, pa i šifre nizova i izvora ispadnu iste.
func TestSpojIstiBajtPoBajt(t *testing.T) {
	for _, oblik := range []struct {
		ime  string
		nova func(*testing.T) *sql.DB
	}{{"stari oblik", praznaArhiva}, {"šifre", arhivaUSiframa}} {
		var prvi string
		for i := range 5 {
			db := oblik.nova(t)
			upisiDvaIzvoraPoDanu(t, db, "letva-a", 30)
			if _, err := Spoji(db, "letva-a"); err != nil {
				t.Fatal(err)
			}
			s := ispisSpoja(t, db)
			if i == 0 {
				prvi = s
				continue
			}
			if s != prvi {
				t.Fatalf("%s: %d. gradnja daje drugi spoj nego prva", oblik.ime, i+1)
			}
		}
		if !strings.Contains(prvi, `"vituki"`) || !strings.Contains(prvi, `"srednjak"`) {
			t.Errorf("%s: u spoju nema dnevnog srednjaka iz zadnjeg sata:\n%.600s", oblik.ime, prvi)
		}
	}
}

// upisiDvaIzvoraPoDanu upiše izmišljeni satni vodostaj kojem prvih dvanaest
// sati svakog dana daje jedan izvor, a ostale drugi. Vrijednosti imaju
// decimale koje se ne zbrajaju točno, pa red zbrajanja mijenja zadnje
// znamenke srednjaka.
func upisiDvaIzvoraPoDanu(t *testing.T, db *sql.DB, letva string, dana int) {
	t.Helper()
	od := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	for i, izvor := range []string{"his2000", "vituki"} {
		res, err := db.Exec(`INSERT INTO nizovi (zona, sliv, letva, izvor, velicina, vrsta, zapisa)
			VALUES ('UTC','drava',?,?,'vodostaj','satni',?)`, letva, izvor, dana*12)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		for d := range dana {
			for h := i * 12; h < i*12+12; h++ {
				kad := od.AddDate(0, 0, d).Add(time.Duration(h) * time.Hour)
				v := 150 + float64(h)/3 + float64(d)/7
				if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,?,?)`, id, kad.Unix(), v); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// ispisSpoja je sve što spoj arhive drži, sa šiframa, redak po redak, s
// vrijednostima do zadnje znamenke.
func ispisSpoja(t *testing.T, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	for _, upit := range []string{
		`SELECT * FROM spoj ORDER BY letva, velicina, korak, vrijeme`,
		`SELECT * FROM spoj_nizovi ORDER BY id`,
		`SELECT * FROM spoj_izvori ORDER BY id`,
		`SELECT * FROM spoj_s ORDER BY niz, vrijeme`,
	} {
		if strings.Contains(upit, "spoj_") && broj(t, db, `SELECT count(*) FROM sqlite_master WHERE name = 'spoj_s'`) == 0 {
			continue
		}
		rows, err := db.Query(upit)
		if err != nil {
			t.Fatal(err)
		}
		stupci, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			red := make([]any, len(stupci))
			adrese := make([]any, len(stupci))
			for i := range red {
				adrese[i] = &red[i]
			}
			if err := rows.Scan(adrese...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%#v\n", red)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}
