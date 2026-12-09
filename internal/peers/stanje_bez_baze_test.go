package peers

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// Kad baza više nije dostupna (računalo se gasi dok razmjena završava),
// stanje razmjene se ne spremi: program se ne sruši, nego ispiše da stanje
// za taj čvor nije spremljeno, i kod uspjeha i kod pukle razmjene.
func TestStanjeRazmjeneBezBaze(t *testing.T) {
	s := servisZaTest(t)
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	ispis := uhvatiIspis(t, func() {
		s.recordSyncState(context.Background(), "laptop", syncOutcome{program: "0.0.24-alfa"})
		s.recordSyncState(context.Background(), "server", syncOutcome{err: errors.New("veza prekinuta")})
	})
	for _, cvor := range []string{"laptop", "server"} {
		if !strings.Contains(ispis, "stanje za "+cvor+" nije spremljeno") {
			t.Errorf("za %s nema poruke o nespremljenom stanju; ispis %q", cvor, ispis)
		}
	}
}

// uhvatiIspis vrati što je f ispisao na standardni izlaz
func uhvatiIspis(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stari := os.Stdout
	os.Stdout = w
	procitano := make(chan string)
	go func() {
		b, err := io.ReadAll(r)
		if err != nil {
			b = append(b, "\n(čitanje ispisa: "+err.Error()+")"...)
		}
		procitano <- string(b)
	}()
	defer func() { os.Stdout = stari }()
	f()
	w.Close()
	return <-procitano
}
