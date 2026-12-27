package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pokretanje programa razlikuje tri stanja arhive: ispravna arhiva se otvara,
// nepostojeća bilježi „nije pronađena”, a oštećena ide u dnevnik s razlogom
// bez poruke da je nema i bez brisanja datoteke; program se svejedno pokreće.
func TestOtvoriArhivuNaPokretanju(t *testing.T) {
	zapis := func() (*[]string, func(string, ...any)) {
		var retci []string
		return &retci, func(f string, a ...any) { retci = append(retci, fmt.Sprintf(f, a...)) }
	}

	// 1. Nepostojeća arhiva -> „nije pronađena”
	retci, logf := zapis()
	if a := otvoriArhivuNaPokretanju(filepath.Join(t.TempDir(), "nema.db"), logf); a != nil {
		t.Fatalf("očekivano nil, dobiveno %v", a)
	}
	if len(*retci) != 1 || !strings.Contains((*retci)[0], "nije pronađena") {
		t.Errorf("nepostojeća arhiva dnevnik: %v", *retci)
	}

	// 2. Oštećena arhiva -> razlog u dnevniku, NE „nije pronađena”, datoteka ostaje
	ostecena := filepath.Join(t.TempDir(), "ostecena.db")
	if err := os.WriteFile(ostecena, []byte("nevaljana arhiva"), 0o600); err != nil {
		t.Fatal(err)
	}
	retci, logf = zapis()
	if a := otvoriArhivuNaPokretanju(ostecena, logf); a != nil {
		t.Fatalf("oštećena arhiva mora vratiti nil, dobiveno %v", a)
	}
	if len(*retci) != 1 || strings.Contains((*retci)[0], "nije pronađena") || !strings.Contains((*retci)[0], "ne da se otvoriti") {
		t.Errorf("oštećena arhiva dnevnik: %v", *retci)
	}
	if _, err := os.Stat(ostecena); err != nil {
		t.Errorf("oštećena arhiva ne smije biti obrisana: %v", err)
	}

	// 3. Ispravna arhiva -> otvorena
	ispravna := filepath.Join(t.TempDir(), "ispravna.db")
	db, err := sql.Open("sqlite", ispravna)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	retci, logf = zapis()
	a := otvoriArhivuNaPokretanju(ispravna, logf)
	if a == nil {
		t.Fatalf("ispravna arhiva nije otvorena: %v", *retci)
	}
	_ = a.Close()
	if len(*retci) != 1 || !strings.Contains((*retci)[0], "Arhiva vodostaja: "+ispravna) {
		t.Errorf("ispravna arhiva dnevnik: %v", *retci)
	}
}
