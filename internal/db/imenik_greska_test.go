package db

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestCitajImenikGreskaCitanja provjerava da nečitljiva datoteka imenika
// zaustavlja prvo punjenje prazne baze, dok nepostojeća datoteka i dalje
// prolazi, a već napunjena baza se pokreće i kad imenika nema ili je nečitljiv.
func TestCitajImenikGreskaCitanja(t *testing.T) {
	stari := ImenikPath
	t.Cleanup(func() { ImenikPath = stari })

	t.Run("nečitljiv imenik u praznoj bazi vraća grešku", func(t *testing.T) {
		put := filepath.Join(t.TempDir(), "imenik.json")
		if err := os.Mkdir(put, 0o755); err != nil {
			t.Fatal(err)
		}
		ImenikPath = put
		baza := novaTestBaza(t)
		_, err := seedUsers(baza)
		if err == nil {
			t.Fatal("seedUsers je uspio iako se imenik ne može pročitati")
		}
		if !strings.Contains(err.Error(), "imenik.json") {
			t.Fatalf("greška ne navodi stazu imenika: %v", err)
		}
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("u bazi je upisano %d računa unatoč grešci čitanja imenika", n)
		}
	})

	t.Run("nepostojeći imenik u praznoj bazi vraća prazan popis", func(t *testing.T) {
		ImenikPath = filepath.Join(t.TempDir(), "nema-imenika.json")
		users, err := citajImenik()
		if err != nil {
			t.Fatalf("citajImenik za nepostojeću datoteku vratio grešku: %v", err)
		}
		if len(users) != 0 {
			t.Fatalf("očekivan prazan popis, dobiveno %d", len(users))
		}
		// Prazan valjan JSON i neispravan JSON
		dobar := filepath.Join(t.TempDir(), "imenik.json")
		if err := os.WriteFile(dobar, []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		ImenikPath = dobar
		if u, err := citajImenik(); err != nil || len(u) != 0 {
			t.Fatalf("citajImenik praznog niza: u=%d, err=%v", len(u), err)
		}
		if err := os.WriteFile(dobar, []byte("{neispravno"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := citajImenik(); err == nil {
			t.Fatal("citajImenik za neispravan JSON nije vratio grešku")
		}
	})

	t.Run("već napunjena baza pokreće se i kad je imenik nečitljiv ili ga nema", func(t *testing.T) {
		baza := novaTestBaza(t)
		const kad = "2026-06-01T00:00:00Z"
		if _, err := baza.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, is_active, created_at, updated_at)
			VALUES ('u-1', 'probni1', 'x', 'Probni Korisnik', 'HRVATSKE_VODE', 1, ?, ?)`, kad, kad); err != nil {
			t.Fatal(err)
		}
		// Nečitljiv imenik na već napunjenoj bazi
		put := filepath.Join(t.TempDir(), "imenik.json")
		if err := os.Mkdir(put, 0o755); err != nil {
			t.Fatal(err)
		}
		ImenikPath = put
		if _, err := seedUsers(baza); err != nil {
			t.Fatalf("seedUsers na napunjenoj bazi uz nečitljiv imenik: %v", err)
		}
		// Nepostojeći imenik na već napunjenoj bazi
		ImenikPath = filepath.Join(t.TempDir(), "nema.json")
		if _, err := seedUsers(baza); err != nil {
			t.Fatalf("seedUsers na napunjenoj bazi bez imenika: %v", err)
		}
	})
}

// TestCitajImenikBezPravaCitanja provjerava grešku dozvole (chmod 000) na praznoj bazi.
func TestCitajImenikBezPravaCitanja(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("provjera prava čitanja ne vrijedi na Windowsu ni pod rootom")
	}
	stari := ImenikPath
	t.Cleanup(func() { ImenikPath = stari })

	put := filepath.Join(t.TempDir(), "imenik.json")
	if err := os.WriteFile(put, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(put, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(put, 0o600) // vraćanje prava prije brisanja privremene mape
	})

	ImenikPath = put
	baza := novaTestBaza(t)
	if _, err := seedUsers(baza); err == nil {
		t.Fatal("seedUsers je uspio iako datoteka imenika nema pravo čitanja")
	}
}
