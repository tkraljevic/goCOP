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

	// NumberGapsOdPrvog ne javlja lažne rupe za dnevnik koji nastavlja brojeve,
	// zapise bez broja (0) ni poništene zapise, ali javlja rupu unutar niza
	nastavak := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Nastavak COP", Year: 2026}
	if err := p.repo.SaveJournal(ctx, nastavak); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`INSERT INTO journal_entries (id, journal_id, number, date, kind, text, created_at, updated_at) VALUES ('bez-broja', ?, 0, '2026-10-05', 'DOJAVA', 'bez broja', '2026-10-05T08:00:00Z', '2026-10-05T08:00:00Z')`, nastavak.ID); err != nil {
		t.Fatal(err)
	}
	if g, err := p.repo.NumberGapsOdPrvog(ctx, nastavak.ID); err != nil || len(g) != 0 {
		t.Errorf("NumberGapsOdPrvog samo bez broja: %v %v", g, err)
	}
	for _, n := range []int{50, 51, 52} {
		if err := p.repo.SaveEntry(ctx, &models.JournalEntry{JournalID: nastavak.ID, Number: n, Date: dan, Kind: models.EntryKindNote, Text: "zapis", Voided: n == 51}); err != nil {
			t.Fatal(err)
		}
	}
	if g, err := p.repo.NumberGapsOdPrvog(ctx, nastavak.ID); err != nil || len(g) != 0 {
		t.Errorf("NumberGapsOdPrvog nastavak bez rupa: %v %v", g, err)
	}
	if err := p.repo.SaveEntry(ctx, &models.JournalEntry{JournalID: nastavak.ID, Number: 54, Date: dan, Kind: models.EntryKindNote, Text: "nakon rupe"}); err != nil {
		t.Fatal(err)
	}
	if g, err := p.repo.NumberGapsOdPrvog(ctx, nastavak.ID); err != nil || !slices.Equal(g, []int{53}) {
		t.Errorf("NumberGapsOdPrvog nastavak s rupom 53: %v %v, želi [53]", g, err)
	}

	// greška čitanja na zatvorenoj bazi
	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.repo.NumberGapsOdPrvog(ctx, nastavak.ID); err == nil {
		t.Error("NumberGapsOdPrvog na zatvorenoj bazi bez greške")
	}
	if _, err := p.repo.DuplicateEntryNumbers(ctx, j.ID); err == nil {
		t.Error("DuplicateEntryNumbers na zatvorenoj bazi bez greške")
	}
	if _, err := p.repo.DuplicateSheetNumbers(ctx, j.ID); err == nil {
		t.Error("DuplicateSheetNumbers na zatvorenoj bazi bez greške")
	}
}
