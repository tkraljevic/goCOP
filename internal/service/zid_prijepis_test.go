package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Prijepis starog dnevnika iz uveza na zidu je jedan redak uvoza; prepisani
// zapisi ne stoje u Događanjima pod danom uvoza. Zapis živog dnevnika i dalje
// stoji.
func TestZidPrijepisIzUvezaJedanRedak(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Osijek', 'COP Osijek')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	journals := repository.NewJournalRepository(baza, rec)
	ctx := context.Background()

	prvi := time.Date(2006, 3, 1, 0, 0, 0, 0, models.Zagreb)
	zadnji := time.Date(2006, 3, 31, 0, 0, 0, 0, models.Zagreb)
	stari := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a, ožujak 2006.",
		Year: 2006, Reconstruction: true, StartedAt: &prvi, EndedAt: &zadnji}
	if err := journals.SaveJournal(ctx, stari); err != nil {
		t.Fatal(err)
	}
	for i, tekst := range []string{"Dežurni od 07–15", "Ustava Draž +354 u 10:00", "Dežurstvo završio u 18:00"} {
		kad := prvi.Add(time.Duration(7+i) * time.Hour)
		if err := journals.SaveEntry(ctx, &models.JournalEntry{JournalID: stari.ID, Date: prvi, Kind: models.EntryKindNote,
			Text: tekst, HappenedAt: &kad, ReportedBy: "Pero Perić", CreatedAt: kad, UpdatedAt: kad}); err != nil {
			t.Fatal(err)
		}
	}
	// ponovno spremljen prijepis (npr. ispravljena bilješka) nije novi redak
	stari.Notes = "Prijepis iz digitaliziranog uveza."
	if err := journals.SaveJournal(ctx, stari); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().In(models.Zagreb)
	zivi := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a, proba", Year: sad.Year(), StartedAt: &sad}
	if err := journals.SaveJournal(ctx, zivi); err != nil {
		t.Fatal(err)
	}
	if err := journals.SaveEntry(ctx, &models.JournalEntry{JournalID: zivi.ID, Date: sad, Kind: models.EntryKindNote,
		Text: "Procjeđivanje na rkm 1425+100.", HappenedAt: &sad, CreatedAt: sad, UpdatedAt: sad}); err != nil {
		t.Fatal(err)
	}

	zid := NewZidService(rec, journals, nil, nil, nil, nil, nil)
	uprava := &models.UserPermissions{AdminSectors: map[string]bool{"B": true}, AllowedSectors: map[string]bool{"B": true}}
	dog, _, err := zid.Zadnji(ctx, uprava, FiltarZida{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var redci []string
	uvoz := 0
	for _, d := range dog {
		redci = append(redci, d.Naslov+": "+d.Tekst)
		if d.Link == "/dnevnici/"+stari.ID {
			if d.Naslov != "Uvezen prijepis starog dnevnika" {
				t.Errorf("redak prijepisa: %q", d.Naslov)
			}
			uvoz++
		}
	}
	sve := strings.Join(redci, "\n")
	if uvoz != 1 {
		t.Errorf("prijepis ima %d redaka na zidu, treba jedan:\n%s", uvoz, sve)
	}
	if !strings.Contains(sve, "Uvezen prijepis starog dnevnika: Dnevnik COP-a, ožujak 2006. Zapisa iz uveza: 3.") {
		t.Errorf("redak uvoza ne kaže dnevnik i broj zapisa:\n%s", sve)
	}
	for _, ne := range []string{"Ustava Draž", "Dežurstvo završio"} {
		if strings.Contains(sve, ne) {
			t.Errorf("zapis prijepisa stoji na zidu (%q):\n%s", ne, sve)
		}
	}
	for _, da := range []string{"Otvoren dnevnik COP-a: Dnevnik COP-a, proba", "Procjeđivanje na rkm 1425+100."} {
		if !strings.Contains(sve, da) {
			t.Errorf("živi dnevnik nema %q:\n%s", da, sve)
		}
	}
}
