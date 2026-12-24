package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Novo računalo se pokrene prije nego što uđe u mrežu. Što tada samo upiše u
// knjigu ne smije nositi današnje vrijeme, jer bi u mreži pregazilo ono što
// su ljudi ondje mijenjali. Iznimka je zapis o samom računalu, koji nitko
// drugi ne piše. Vrijedi i za svako sljedeće pokretanje.
func TestPrvoPokretanjeNePiseNoveZapiseMreze(t *testing.T) {
	if testing.Short() {
		t.Skip("podiže cijeli čvor")
	}
	const racunalo = "pperic-thinkpad"
	put := filepath.Join(t.TempDir(), "gocop.db")
	jucer := time.Now().Add(-24 * time.Hour)
	for range 2 {
		_, _, ugasi := cvorURunu(t, "-db", put, "-node", racunalo)
		if kod := ugasi(); kod != 0 {
			t.Fatalf("gašenje s kodom %d", kod)
		}
	}
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	verzije, err := ledger.New(baza, racunalo).Since(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	vrsta := 0
	for _, v := range verzije {
		if v.Entity == repository.EntityMtsVrste {
			vrsta++
		}
		if kad, ok := ledger.VrijemeOznake(v.VersionID); (!ok || kad.After(jucer)) && v.EntityID != racunalo {
			t.Errorf("prvo pokretanje upisalo je %s/%s s oznakom %s: u mreži bi pregazilo tuđe izmjene", v.Entity, v.EntityID, v.VersionID)
		}
	}
	if vrsta != len(models.KatalogSredstava()) {
		t.Errorf("u knjizi je %d zadanih vrsta sredstava, očekivano %d", vrsta, len(models.KatalogSredstava()))
	}
}
