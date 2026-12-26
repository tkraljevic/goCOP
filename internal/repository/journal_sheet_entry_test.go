package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// SaveSheetWithEntry u istoj transakciji sprema list, prvi upis i obje verzije
// u knjizi: kad bilo koji korak ne uspije, ne ostaje ni list ni verzija.
func TestSaveSheetWithEntrySveIliNista(t *testing.T) {
	ctx := t.Context()
	dan := time.Date(2026, 10, 8, 0, 0, 0, 0, models.Zagreb)

	o := novaOkolinaOcitanja(t)
	repo := NewJournalRepository(o.baza, o.rec)
	j := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "Kanali", Year: 2026}
	if err := repo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}

	sh := &models.JournalSheet{JournalID: j.ID, Date: dan}
	e := &models.JournalEntry{Kind: models.EntryKindNote, Side: models.EntrySideSupervisor, Text: "Obrana od poplava: redovna"}
	if err := repo.SaveSheetWithEntry(ctx, sh, e); err != nil {
		t.Fatalf("SaveSheetWithEntry: %v", err)
	}
	if sh.Number != 1 || e.Number != 1 || e.SheetID != sh.ID {
		t.Fatalf("list #%d, upis #%d, sheet %s != %s", sh.Number, e.Number, e.SheetID, sh.ID)
	}
	listovi, err := repo.ListSheets(ctx, j.ID)
	if err != nil || len(listovi) != 1 || listovi[0].EntryCount != 1 {
		t.Fatalf("listovi: %+v %v", listovi, err)
	}

	// Kvar upisa napomene ne smije ostaviti drugi prazan list ni verziju
	var verzijaPrije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&verzijaPrije); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`CREATE TRIGGER odbij_upis BEFORE INSERT ON journal_entries BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveSheetWithEntry(ctx, &models.JournalSheet{JournalID: j.ID, Date: dan.AddDate(0, 0, 1)}, &models.JournalEntry{Kind: models.EntryKindNote, Text: "x"}); err == nil {
		t.Fatal("očekivana greška okidača za upis")
	}
	if listovi, err := repo.ListSheets(ctx, j.ID); err != nil || len(listovi) != 1 {
		t.Fatalf("ostalo je %d listova (err %v)", len(listovi), err)
	}
	var verzijaPoslije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&verzijaPoslije); err != nil {
		t.Fatal(err)
	}
	if verzijaPoslije != verzijaPrije {
		t.Errorf("verzije: prije %d, poslije %d", verzijaPrije, verzijaPoslije)
	}

	// Prekinut kontekst i kvar tablice listova vraćaju grešku
	prekinuto, prekini := context.WithCancel(ctx)
	prekini()
	if err := repo.SaveSheetWithEntry(prekinuto, &models.JournalSheet{JournalID: j.ID, Date: dan}, &models.JournalEntry{Text: "x"}); err == nil {
		t.Error("prekinut kontekst prošao bez greške")
	}
	if _, err := o.baza.Exec(`ALTER TABLE journal_sheets RENAME TO js_nema`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveSheetWithEntry(ctx, &models.JournalSheet{JournalID: j.ID, Date: dan}, &models.JournalEntry{Text: "x"}); err == nil {
		t.Error("nedostajuća tablica prošla bez greške")
	}
}
