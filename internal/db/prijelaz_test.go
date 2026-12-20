package db

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Prijelaz baze između izdanja (plan u goCOP-private,
// razvoj/nacrti/plan-prijelaz-baze.md, odjeljak 3.1). Postava nakon
// neuspjele nadogradnje vraća prethodni program na bazu koju je novi već
// dogradio, a računala u mreži nisu sva na istom izdanju. Zato baza svakog
// izdanja mora nakon InitSchema imati istu shemu kao nova baza.
//
// Shema izdanja stoji u testdata/prijelaz/<oznaka>/gocop.sql. To su samo
// naredbe kojima je to izdanje složilo novu, praznu bazu, bez ijednog
// retka. Slaže je TestShemaIzdanjaIzOznake iz oznake u gitu.

// mapaShemaIzdanja je mapa sa shemama prošlih izdanja
const mapaShemaIzdanja = "testdata/prijelaz"

// Baza svakog spremljenog izdanja nakon InitSchema ima istu shemu kao nova
// baza: iste tablice, iste stupce (vrsta, NOT NULL, zadano, ključ), iste
// strane ključeve i ista kazala. Hvata stupac upisan u CREATE TABLE, a
// zaboravljen u popisu dodanih stupaca, kazalo koje se na staroj bazi ne
// slaže i izmijenjenu definiciju koju IF NOT EXISTS ne prenese. Drugi
// InitSchema, kao pri svakom pokretanju, ne mijenja ništa.
func TestBazaIzdanjaSeDizeNaNovuShemu(t *testing.T) {
	izdanja, err := filepath.Glob(filepath.Join(mapaShemaIzdanja, "*", "gocop.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if len(izdanja) == 0 {
		t.Fatalf("u %s nema nijedne sheme izdanja", mapaShemaIzdanja)
	}
	nova := opisSheme(t, praznaBaza(t))
	for _, put := range izdanja {
		oznaka := filepath.Base(filepath.Dir(put))
		t.Run(oznaka, func(t *testing.T) {
			stara := bazaIzSheme(t, put)
			for prolaz := 1; prolaz <= 2; prolaz++ {
				if err := InitSchema(stara); err != nil {
					t.Fatalf("InitSchema na bazi izdanja %s (%d. prolaz): %v", oznaka, prolaz, err)
				}
				if razlike := razlikeSheme(opisSheme(t, stara), nova); len(razlike) > 0 {
					t.Errorf("baza izdanja %s nakon %d. prolaza InitSchema nema shemu nove baze:\n%s",
						oznaka, prolaz, strings.Join(razlike, "\n"))
				}
			}
		})
	}
}

// bazaIzSheme otvara novu bazu i složi u njoj shemu iz datoteke
func bazaIzSheme(t *testing.T, put string) *sql.DB {
	t.Helper()
	naredbe, err := os.ReadFile(put)
	if err != nil {
		t.Fatal(err)
	}
	baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(string(naredbe)); err != nil {
		t.Fatalf("shema iz %s: %v", put, err)
	}
	return baza
}

// opisSheme opisuje svaki objekt baze jednim retkom po svojstvu, kao
// ključ i vrijednost. Stupci se opisuju po imenu, ne po tekstu CREATE
// TABLE, jer ALTER TABLE ADD COLUMN stupac dopiše na kraj tablice, a u
// novoj bazi stoji gdje je upisan. Kazala, pogledi i okidači uspoređuju se
// po tekstu naredbe, bez razlike u razmacima.
func opisSheme(t *testing.T, baza *sql.DB) map[string]string {
	t.Helper()
	opis := map[string]string{}
	objekti := upitRedaka(t, baza, `SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_master
		WHERE name NOT LIKE 'sqlite_%'`)
	for _, o := range objekti {
		vrsta, ime, tablica, naredba := o[0], o[1], o[2], o[3]
		if vrsta != "table" {
			opis[vrsta+" "+ime] = "na " + tablica + ": " + strings.Join(strings.Fields(naredba), " ")
			continue
		}
		opis["table "+ime] = "postoji"
		for _, s := range upitRedaka(t, baza, `SELECT name, type, "notnull", coalesce(dflt_value, 'NULL'), pk
			FROM pragma_table_info(?)`, ime) {
			opis["table "+ime+" stupac "+s[0]] = fmt.Sprintf("vrsta %s, not null %s, zadano %s, ključ %s", s[1], s[2], s[3], s[4])
		}
		for _, k := range upitRedaka(t, baza, `SELECT "table", "from", coalesce("to", ''), on_update, on_delete
			FROM pragma_foreign_key_list(?)`, ime) {
			opis["table "+ime+" strani ključ "+k[1]+" → "+k[0]+"."+k[2]] = "update " + k[3] + ", delete " + k[4]
		}
	}
	return opis
}

// upitRedaka vraća sve retke upita kao tekst
func upitRedaka(t *testing.T, baza *sql.DB, upit string, args ...any) [][]string {
	t.Helper()
	redovi, err := baza.Query(upit, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer redovi.Close()
	stupci, err := redovi.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var sve [][]string
	for redovi.Next() {
		vrijednosti := make([]sql.NullString, len(stupci))
		odredista := make([]any, len(stupci))
		for i := range vrijednosti {
			odredista[i] = &vrijednosti[i]
		}
		if err := redovi.Scan(odredista...); err != nil {
			t.Fatal(err)
		}
		redak := make([]string, len(stupci))
		for i, v := range vrijednosti {
			redak[i] = v.String
		}
		sve = append(sve, redak)
	}
	if err := redovi.Err(); err != nil {
		t.Fatal(err)
	}
	return sve
}

// razlikeSheme nabraja razlike između dignute stare i nove baze, poredane
func razlikeSheme(stara, nova map[string]string) []string {
	var razlike []string
	for kljuc, vrijednost := range nova {
		if s, ima := stara[kljuc]; !ima {
			razlike = append(razlike, "nema: "+kljuc+" ("+vrijednost+")")
		} else if s != vrijednost {
			razlike = append(razlike, "drukčije: "+kljuc+": "+s+", u novoj bazi "+vrijednost)
		}
	}
	for kljuc, vrijednost := range stara {
		if _, ima := nova[kljuc]; !ima {
			razlike = append(razlike, "višak: "+kljuc+" ("+vrijednost+")")
		}
	}
	sort.Strings(razlike)
	return razlike
}

// Test usporedbe mora javiti svaku vrstu razlike, inače bi prolazio i kad
// stara baza nije dignuta: stupac koji nedostaje, drukčiji stupac, kazalo
// drukčijeg teksta i objekt kojeg nova baza nema.
func TestRazlikeShemeHvatajuSvakuVrstu(t *testing.T) {
	nova := praznaBaza(t)
	stara := praznaBaza(t)
	for _, q := range []string{
		`ALTER TABLE odbacena_ocitanja DROP COLUMN ocitanje`,
		`DROP INDEX idx_versions_channel`,
		`CREATE INDEX idx_versions_channel ON record_versions(channel)`,
		`CREATE TABLE visak (a TEXT)`,
	} {
		if _, err := stara.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	razlike := strings.Join(razlikeSheme(opisSheme(t, stara), opisSheme(t, nova)), "\n")
	for _, ocekivano := range []string{
		"nema: table odbacena_ocitanja stupac ocitanje",
		"drukčije: index idx_versions_channel",
		"višak: table visak",
	} {
		if !strings.Contains(razlike, ocekivano) {
			t.Errorf("razlike ne javljaju %q:\n%s", ocekivano, razlike)
		}
	}
	if r := razlikeSheme(opisSheme(t, nova), opisSheme(t, praznaBaza(t))); len(r) > 0 {
		t.Errorf("dvije nove baze se razlikuju:\n%s", strings.Join(r, "\n"))
	}
}

// ispisShemeIzdanja je test koji se upiše u radnu kopiju na oznaci izdanja
// i ispiše shemu nove baze tog izdanja. Redoslijed je redoslijed nastanka
// (rowid u sqlite_master), pa tablica stoji prije svojih kazala.
const ispisShemeIzdanja = `package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZzIspisShemeIzdanja(t *testing.T) {
	baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	redovi, err := baza.Query(` + "`" + `SELECT sql FROM sqlite_master
		WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY rowid` + "`" + `)
	if err != nil {
		t.Fatal(err)
	}
	defer redovi.Close()
	var b strings.Builder
	for redovi.Next() {
		var naredba string
		if err := redovi.Scan(&naredba); err != nil {
			t.Fatal(err)
		}
		b.WriteString(naredba + ";\n\n")
	}
	if err := redovi.Err(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("GOCOP_ISPIS_SHEME"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
`

// TestShemaIzdanjaIzOznake slaže shemu izdanja iz njegove oznake u gitu i
// upiše je u testdata/prijelaz/<oznaka>/gocop.sql. Radi samo kad je
// zadana oznaka, uz svako izdanje:
//
//	GOCOP_SHEMA_IZDANJA=v0.0.89-alfa go test ./internal/db -run TestShemaIzdanjaIzOznake
//
// Na oznaci napravi privremenu radnu kopiju, u nju upiše test
// ispisShemeIzdanja, pokrene ga i radnu kopiju makne. Prave baze ne dira.
func TestShemaIzdanjaIzOznake(t *testing.T) {
	oznaka := os.Getenv("GOCOP_SHEMA_IZDANJA")
	if oznaka == "" {
		t.Skip("shema izdanja slaže se samo uz GOCOP_SHEMA_IZDANJA=<oznaka>")
	}
	korijen := pokreni(t, "", "git", "rev-parse", "--show-toplevel")
	kopija := filepath.Join(t.TempDir(), "izdanje")
	pokreni(t, korijen, "git", "worktree", "add", "--detach", kopija, oznaka)
	t.Cleanup(func() { pokreni(t, korijen, "git", "worktree", "remove", "--force", kopija) })

	if err := os.WriteFile(filepath.Join(kopija, "internal", "db", "zz_ispis_sheme_izdanja_test.go"),
		[]byte(ispisShemeIzdanja), 0o644); err != nil {
		t.Fatal(err)
	}
	cilj, err := filepath.Abs(filepath.Join(mapaShemaIzdanja, oznaka, "gocop.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cilj), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCOP_ISPIS_SHEME", cilj)
	pokreni(t, kopija, "go", "test", "-count=1", "-run", "^TestZzIspisShemeIzdanja$", "./internal/db")
	t.Logf("shema izdanja %s upisana u %s", oznaka, cilj)
}

// pokreni pokrene naredbu u zadanoj mapi i vrati njezin izlaz bez praznine
// na kraju; greška zaustavlja test
func pokreni(t *testing.T, mapa, naredba string, args ...string) string {
	t.Helper()
	cmd := exec.Command(naredba, args...)
	cmd.Dir = mapa
	izlaz, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", naredba, strings.Join(args, " "), err, izlaz)
	}
	return strings.TrimSpace(string(izlaz))
}
