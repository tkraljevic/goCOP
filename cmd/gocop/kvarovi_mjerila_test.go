package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Kvar mjerila na čvoru bez baze i arhive: veze se otvore, priprema samo
// zabilježi grešku, a stanje se ne da izračunati, ali program ne pada.
func TestKvaroviMjerilaBezBaze(t *testing.T) {
	dir := t.TempDir()
	p := kvaroviMjerila(filepath.Join(dir, "nema.db"), filepath.Join(dir, "nema-arhive.db"), nil)
	pripremiKvarove(context.Background(), p)
	if p.Izuzeta(context.Background(), "donji-brod") {
		t.Error("bez registra letva nije izuzeta")
	}
}

// Ispravak po ručnom očitanju ne smije zaključiti da kvara nema kad se
// arhiva ne da pročitati. Računalo koje arhivu nema radi kao i dosad.
func TestSitoIspravkaUzNecitljivuArhivu(t *testing.T) {
	put, _ := putDonjegBroda(t)
	arhiva := filepath.Join(t.TempDir(), "vodostaji.db")
	daj := func() error {
		_, err := kvaroviZaIspravak(sitoIspravka(put, nil, kvaroviMjerila(put, arhiva, nil)))(context.Background(), "donji-brod", satBroda(0), satBroda(6))
		return err
	}
	if err := daj(); err != nil {
		t.Errorf("arhive nema: %v", err)
	}
	if err := os.WriteFile(arhiva, []byte("ovo nije baza, nego dovoljno dug tekst da je sqlite odbije"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := daj(); err == nil {
		t.Error("arhiva se ne da pročitati, a greške nema")
	}
}
