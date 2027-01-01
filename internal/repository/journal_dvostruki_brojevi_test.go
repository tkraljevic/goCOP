package repository

import (
	"context"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// DuplicateEntryNumbers i DuplicateSheetNumbers vraćaju ponovljene redne
// brojeve (broj > 0) uzlazno, dok NumberGaps i dalje vraća rupe u nizu.
func TestDvostrukiBrojeviUpisaIListova(t *testing.T) {
	p := noviDnevniciProbe(t)
	ctx := context.Background()
	dan := time.Date(2026, time.October, 5, 0, 0, 0, 0, models.Zagreb)

	// listovi s brojevima 1, 1, 2 (list1 i list2 su već u p.odrzavanje)
	j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: p.odrzavanje.AreaID, Title: "Dnevnik za provjeru", Year: 2026}
	if err := p.repo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 1, 2, 4, 4} {
		if err := p.repo.SaveSheet(ctx, &models.JournalSheet{JournalID: j.ID, Number: n, Date: dan}); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{1, 2, 2, 4, 5, 5, 5} {
		if err := p.repo.SaveEntry(ctx, &models.JournalEntry{JournalID: j.ID, Number: n, Date: dan, Kind: models.EntryKindNote, Text: "upis"}); err != nil {
			t.Fatal(err)
		}
	}

	rupe, err := p.repo.NumberGaps(ctx, j.ID)
	if err != nil || !slices.Equal(rupe, []int{3}) {
		t.Errorf("NumberGaps: %v %v, želi [3]", rupe, err)
	}
	dupUpisi, err := p.repo.DuplicateEntryNumbers(ctx, j.ID)
	if err != nil || !slices.Equal(dupUpisi, []int{2, 5}) {
		t.Errorf("DuplicateEntryNumbers: %v %v, želi [2 5]", dupUpisi, err)
	}
	dupListovi, err := p.repo.DuplicateSheetNumbers(ctx, j.ID)
	if err != nil || !slices.Equal(dupListovi, []int{1, 4}) {
		t.Errorf("DuplicateSheetNumbers: %v %v, želi [1 4]", dupListovi, err)
	}

	// greška čitanja na zatvorenoj bazi
	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.repo.DuplicateEntryNumbers(ctx, j.ID); err == nil {
		t.Error("DuplicateEntryNumbers na zatvorenoj bazi bez greške")
	}
	if _, err := p.repo.DuplicateSheetNumbers(ctx, j.ID); err == nil {
		t.Error("DuplicateSheetNumbers na zatvorenoj bazi bez greške")
	}
}
