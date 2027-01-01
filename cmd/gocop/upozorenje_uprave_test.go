package main

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/web"
)

// Upozorenje stoji samo kad uključenih računa ima, a stalna prava globalnog
// administratora nema nijedan. Osoba je izmišljena.
func TestUpozorenjeUprave(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "uprava.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // samo testna baza
	ctx := context.Background()
	if _, err := baza.Exec(`UPDATE users SET is_active = 0`); err != nil {
		t.Fatal(err)
	}
	if u := upozorenjeUprave(ctx, baza, nil); u != nil {
		t.Errorf("računalo bez računa: %q", u)
	}
	u := models.User{Username: "aanic", FullName: "Ana Anić", PasswordHash: "x", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := repository.NewUserRepository(baza, ledger.New(baza, "cop-proba")).CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	if u := upozorenjeUprave(ctx, baza, nil); !slices.Equal(u, []string{porukaBezUprave}) {
		t.Errorf("bez stalne uprave: %q", u)
	}
	// dok podaci s drugih računala još stižu, o pravima se ništa ne može reći
	sad := time.Now()
	jucer, davno := sad.Add(-23*time.Hour), sad.Add(-25*time.Hour)
	for _, s := range []struct {
		opis    string
		cvorovi []web.CvorRazmjene
		stoji   bool
	}{
		{"još se prima", []web.CvorRazmjene{{Zadnja: &sad}, {Zadnja: &sad, JosPrima: true}}, false},
		{"još se prima od računala koje se javilo unutar jednog dana", []web.CvorRazmjene{{Zadnja: &sad}, {Zadnja: &jucer, JosPrima: true}}, false},
		{"ugašeno računalo imalo je još", []web.CvorRazmjene{{Zadnja: &sad}, {Zadnja: &davno, JosPrima: true}}, true},
		{"računalo koje još nije razmijenilo ima što poslati", []web.CvorRazmjene{{Zadnja: &sad}, {JosPrima: true}}, true},
		{"prva razmjena nije prošla", []web.CvorRazmjene{{}, {JosPrima: true}}, false},
		{"sve je stiglo, a jedno računalo još nije razmijenilo", []web.CvorRazmjene{{}, {Zadnja: &sad}}, true},
	} {
		if u := upozorenjeUprave(ctx, baza, s.cvorovi); (u != nil) != s.stoji {
			t.Errorf("%s: %q", s.opis, u)
		}
	}
	if _, err := baza.Exec(`UPDATE users SET is_global_admin = 1 WHERE username = 'aanic'`); err != nil {
		t.Fatal(err)
	}
	if u := upozorenjeUprave(ctx, baza, nil); u != nil {
		t.Errorf("uz stalnog administratora: %q", u)
	}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	_ = baza.Close() // greška čitanja ide u dnevnik
	if u := upozorenjeUprave(ctx, baza, nil); u != nil || !strings.Contains(zapis.String(), "stalna prava globalnog administratora") {
		t.Errorf("zatvorena baza: %q, dnevnik %q", u, zapis.String())
	}
}
