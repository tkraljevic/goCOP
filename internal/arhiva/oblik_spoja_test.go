package arhiva

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// arhivaStarogOblika je prazna arhiva sa shemom kakvu danas gradi gradnja.
func arhivaStarogOblika(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", AdresaZaPisanje(filepath.Join(t.TempDir(), "vodostaji.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(shema); err != nil {
		t.Fatal(err)
	}
	return db
}

// Arhiva kakvu danas gradi gradnja je u starom obliku i nema tablica
// šifara; nova datoteka nakon postavljanja oblika je u šiframa.
func TestOblikSpoja(t *testing.T) {
	db := arhivaStarogOblika(t)
	if o, err := OblikSpoja(db); err != nil || o != OblikStari {
		t.Fatalf("arhiva bez oznake: oblik %d, %v", o, err)
	}
	if n := broj(t, db, `SELECT count(*) FROM sqlite_master WHERE name LIKE 'spoj_%'`); n != 0 {
		t.Errorf("stara arhiva ima %d tablica šifara", n)
	}
	if _, err := db.Exec(`CREATE TABLE oblik (spoj INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if o, err := OblikSpoja(db); err != nil || o != OblikStari {
		t.Errorf("prazna oznaka: oblik %d, %v", o, err)
	}
	for range 2 { // drugi put ne smije ostati dvije oznake
		if err := PostaviOblikSifara(db); err != nil {
			t.Fatal(err)
		}
	}
	if o, err := OblikSpoja(db); err != nil || o != OblikSifre {
		t.Errorf("nova datoteka: oblik %d, %v", o, err)
	}
	if n := broj(t, db, `SELECT count(*) FROM oblik`); n != 1 {
		t.Errorf("oznaka oblika ima %d redaka", n)
	}
}

// Greška baze javi se, a ne pretvori u stari oblik.
func TestOblikSpojaGreske(t *testing.T) {
	db := arhivaStarogOblika(t)
	if _, err := db.Exec(`CREATE TABLE oblik (spoj TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO oblik VALUES ('nije broj')`); err != nil {
		t.Fatal(err)
	}
	if _, err := OblikSpoja(db); err == nil {
		t.Error("oznaka koja nije broj prošla je bez greške")
	}
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	kvar(t, db, "INSERT", "oblik", "")
	if err := PostaviOblikSifara(db); err == nil {
		t.Error("upis oznake koji je baza odbila prošao je bez greške")
	}
	db.Close()
	if _, err := OblikSpoja(db); err == nil {
		t.Error("zatvorena baza prošla je bez greške")
	}
	if err := PostaviOblikSifara(db); err == nil {
		t.Error("postavljanje na zatvorenoj bazi prošlo je bez greške")
	}
}

// Rječnik daje istu šifru za isti niz i izvor, novu upiše, a pamti ih pa
// bazu pita jednom.
func TestRjecnikSifara(t *testing.T) {
	db := arhivaStarogOblika(t)
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	r := NoviRjecnik()
	a, err := r.Niz(db, "batina", "vodostaj", "satni")
	if err != nil {
		t.Fatal(err)
	}
	b := bezGreske(t)(r.Niz(db, "batina", "vodostaj", "dnevni"))
	c := bezGreske(t)(NoviRjecnik().Niz(db, "batina", "vodostaj", "satni"))
	if a == b || a != c {
		t.Errorf("šifre nizova %d, %d, %d: isti niz mora imati istu šifru, drugi drugu", a, b, c)
	}
	i, err := r.Izvor(db, "dhmz", "trenutna")
	if err != nil {
		t.Fatal(err)
	}
	j := bezGreske(t)(NoviRjecnik().Izvor(db, "dhmz", "trenutna"))
	k := bezGreske(t)(r.Izvor(db, "dhmz", "srednjak"))
	if i != j || i == k {
		t.Errorf("šifre izvora %d, %d, %d", i, j, k)
	}
	if n := broj(t, db, `SELECT count(*) FROM spoj_nizovi`) + broj(t, db, `SELECT count(*) FROM spoj_izvori`); n != 4 {
		t.Errorf("u rječniku %d redaka, treba 4", n)
	}

	// zapamćena šifra ne pita bazu, pa radi i kad je baza zatvorena
	db.Close()
	if id, err := r.Niz(db, "batina", "vodostaj", "satni"); err != nil || id != a {
		t.Errorf("zapamćeni niz: %d, %v", id, err)
	}
	if id, err := r.Izvor(db, "dhmz", "trenutna"); err != nil || id != i {
		t.Errorf("zapamćeni izvor: %d, %v", id, err)
	}
	if _, err := r.Niz(db, "aljmas", "vodostaj", "satni"); err == nil {
		t.Error("novi niz na zatvorenoj bazi prošao je bez greške")
	}
	if _, err := r.Izvor(db, "hv", "trenutna"); err == nil {
		t.Error("novi izvor na zatvorenoj bazi prošao je bez greške")
	}
}

// Rječnik radi i u transakciji, a stara arhiva bez tablica šifara javi
// grešku umjesto da šifru izmisli.
func TestRjecnikUTransakcijiIBezTablica(t *testing.T) {
	db := arhivaStarogOblika(t)
	if _, err := NoviRjecnik().Niz(db, "batina", "vodostaj", "satni"); err == nil {
		t.Error("stara arhiva dala je šifru niza")
	}
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NoviRjecnik().Izvor(tx, "hv", "trenutna"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if n := broj(t, db, `SELECT count(*) FROM spoj_izvori`); n != 0 {
		t.Errorf("nakon poništene transakcije u rječniku %d izvora", n)
	}
}

// bezGreske vrati šifru, a grešku prijavi kao pad testa.
func bezGreske(t *testing.T) func(int64, error) int64 {
	t.Helper()
	return func(id int64, err error) int64 {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
}

// Greška baze usred postavljanja oblika šifara vraća se pozivatelju: ni
// oznaka oblika koja se ne da isprazniti ni stari spoj koji se ne da
// pročitati ne prođu tiho
func TestPostaviOblikSifaraKvarBaze(t *testing.T) {
	db := praznaArhiva(t)
	if err := PostaviOblikSifara(db); err != nil {
		t.Fatal(err)
	}
	kvar(t, db, "DELETE", "oblik", "")
	if err := PostaviOblikSifara(db); err == nil {
		t.Error("brisanje oznake koje je baza odbila prošlo je bez greške")
	}

	// privremeni pogled u transakciji zasjeni praznu tablicu spoj, a čitanje
	// iz njega padne
	db = praznaArhiva(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`CREATE TEMP VIEW spoj AS SELECT 1 AS x WHERE abs(-9223372036854775808) > 0`); err != nil {
		t.Fatal(err)
	}
	if err := PostaviOblikSifara(tx); err == nil || errors.Is(err, ErrStariSpoj) {
		t.Errorf("spoj koji se ne da pročitati: %v", err)
	}
}
