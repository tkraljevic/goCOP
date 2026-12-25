package main

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
)

// Popis obrisanih javnih očitanja koji se ne da pročitati ne zaustavi
// pokretanje, nego ide u dnevnik.
func TestUcitajObrisanaOcitanja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obrisana.db"))
	if err != nil {
		t.Fatal(err)
	}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	ucitajObrisanaOcitanja(context.Background(), baza)
	if zapis.Len() != 0 {
		t.Errorf("ispravna baza: %s", zapis.String())
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	ucitajObrisanaOcitanja(context.Background(), baza)
	if !strings.Contains(zapis.String(), "obrisana javna očitanja nisu pročitana") {
		t.Errorf("zatvorena baza: %q", zapis.String())
	}
}
