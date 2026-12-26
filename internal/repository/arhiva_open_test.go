package repository

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// OpenArhiva vraća (nil, nil) samo kad datoteke nema. Oštećena, prazna bez
// tablice nizovi, zauzeta, nečitljiva ili mapa na mjestu arhive moraju
// vratiti grešku, a datoteka na disku ne smije biti obrisana ni preimenovana.
func TestOpenArhivaRazlikujeNepostojecuOdOstecene(t *testing.T) {
	// 1. Pročitano i nema (datoteke stvarno nema) -> nil, nil
	nema := filepath.Join(t.TempDir(), "nema.db")
	if r, err := OpenArhiva(nema); err != nil || r != nil {
		t.Fatalf("nepostojeća arhiva: r=%v, err=%v", r, err)
	}

	// 1b. Prazna datoteka je kao da je nema: prva ugradnja paketa je popuni
	prazna := filepath.Join(t.TempDir(), "prazna.db")
	if err := os.WriteFile(prazna, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err := OpenArhiva(prazna); err != nil || r != nil {
		t.Fatalf("prazna datoteka: r=%v, err=%v", r, err)
	}

	// 2. Pročitano i ima (ispravna arhiva)
	ispravna := filepath.Join(t.TempDir(), "ispravna.db")
	db, err := sql.Open("sqlite", ispravna)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	r, err := OpenArhiva(ispravna)
	if err != nil || r == nil {
		t.Fatalf("ispravna arhiva: r=%v, err=%v", r, err)
	}
	_ = r.Close()

	// 3a. Oštećena datoteka (nije SQLite) -> greška, datoteka ostaje netaknuta
	ostecena := filepath.Join(t.TempDir(), "ostecena.db")
	sadrzaj := []byte("ovo nije sqlite baza")
	if err := os.WriteFile(ostecena, sadrzaj, 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err := OpenArhiva(ostecena); err == nil || r != nil {
		t.Errorf("oštećena arhiva mora vratiti grešku: r=%v, err=%v", r, err)
	}
	if poslije, err := os.ReadFile(ostecena); err != nil || string(poslije) != string(sadrzaj) {
		t.Errorf("oštećena datoteka je promijenjena ili obrisana: %q, %v", poslije, err)
	}

	// 3b. Prazna SQLite datoteka bez tablice nizovi -> greška, datoteka ostaje
	bezNizova := filepath.Join(t.TempDir(), "bez-nizova.db")
	db2, err := sql.Open("sqlite", bezNizova)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Exec(`CREATE TABLE nesto (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	_ = db2.Close()
	if r, err := OpenArhiva(bezNizova); err == nil || r != nil {
		t.Errorf("baza bez tablice nizovi mora vratiti grešku: r=%v, err=%v", r, err)
	}
	if _, err := os.Stat(bezNizova); err != nil {
		t.Errorf("datoteka bez nizova je nestala: %v", err)
	}

	// 3c. Mapa umjesto datoteke -> greška
	if r, err := OpenArhiva(t.TempDir()); err == nil || r != nil {
		t.Errorf("mapa umjesto arhive mora vratiti grešku: r=%v, err=%v", r, err)
	}

	// 3d. Put čiji je roditelj obična datoteka (ENOTDIR, ne ErrNotExist) -> greška
	if r, err := OpenArhiva(filepath.Join(ostecena, "vodostaji.db")); err == nil || r != nil {
		t.Errorf("nevaljan put arhive mora vratiti grešku: r=%v, err=%v", r, err)
	}

	// 3e. Nečitljiva datoteka (bez prava čitanja) -> db.Ping vraća grešku
	necitljiva := filepath.Join(t.TempDir(), "necitljiva.db")
	if err := os.WriteFile(necitljiva, sadrzaj, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(necitljiva, 0o600); err != nil {
			t.Log(err)
		}
	})
	if r, err := OpenArhiva(necitljiva); err == nil || r != nil {
		t.Errorf("nečitljiva datoteka mora vratiti grešku: r=%v, err=%v", r, err)
	}

	// 3f. Zauzeta (zaključana) arhiva -> greška nakon isteka čekanja
	zauzeta := filepath.Join(t.TempDir(), "zauzeta.db")
	dbLock, err := sql.Open("sqlite", zauzeta)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbLock.Close() })
	if _, err := dbLock.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dbLock.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := dbLock.Exec(`ROLLBACK`); err != nil {
			t.Log(err)
		}
	})
	if r, err := OpenArhiva(zauzeta); err == nil || r != nil {
		t.Errorf("zauzeta arhiva mora vratiti grešku: r=%v, err=%v", r, err)
	}
}

// StanjeLetve razlikuje: letva ima nizove, letva nema nizova i arhiva se ne
// da pročitati (zatvorena baza vraća grešku, ne nil bez greške).
func TestStanjeLetveKvarCitanja(t *testing.T) {
	r := punaArhiva(t)
	ctx := t.Context()
	if s, err := r.StanjeLetve(ctx, "batina"); err != nil || s == nil || s.Nizova == 0 {
		t.Fatalf("postojeća letva: %+v, %v", s, err)
	}
	if s, err := r.StanjeLetve(ctx, "nema-je"); err != nil || s != nil {
		t.Fatalf("letva bez nizova: %+v, %v", s, err)
	}
	_ = r.Close()
	if s, err := r.StanjeLetve(ctx, "batina"); err == nil || s != nil {
		t.Errorf("zatvorena arhiva mora vratiti grešku: %+v, %v", s, err)
	}
}
