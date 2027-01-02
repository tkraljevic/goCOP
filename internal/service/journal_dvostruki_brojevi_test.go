package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// DuplicateEntryNumbers i DuplicateSheetNumbers vraćaju ponovljene brojeve
// upisa i listova, a PripremiOvjeruCOP ne priječi ovjeru dnevnika s istim
// brojevima niti mijenja redne brojeve.
func TestDvostrukiBrojeviDnevnikaServis(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	s := NewJournalService(o.dnevnici, nil, nil)
	dan := time.Date(2026, time.October, 5, 0, 0, 0, 0, models.Zagreb)
	kraj := dan.AddDate(0, 0, 1)

	cop := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a", Year: 2026, StartedAt: &dan, EndedAt: &kraj}
	if err := o.dnevnici.SaveJournal(ctx, cop); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 2, 2, 4} {
		if err := o.dnevnici.SaveEntry(ctx, &models.JournalEntry{JournalID: cop.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Dojava"}); err != nil {
			t.Fatal(err)
		}
	}
	dup, err := s.DuplicateEntryNumbers(ctx, cop.ID)
	if err != nil || !slices.Equal(dup, []int{2}) {
		t.Fatalf("DuplicateEntryNumbers: %v %v, želi [2]", dup, err)
	}
	rupe, err := s.NumberGapsOdPrvog(ctx, cop.ID)
	if err != nil || !slices.Equal(rupe, []int{3}) {
		t.Fatalf("NumberGapsOdPrvog: %v %v, želi [3]", rupe, err)
	}

	usluga := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik usluge", Year: 2026}
	if err := o.dnevnici.SaveJournal(ctx, usluga); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 1} {
		if err := o.dnevnici.SaveSheet(ctx, &models.JournalSheet{JournalID: usluga.ID, Number: n, Date: dan}); err != nil {
			t.Fatal(err)
		}
	}
	dupList, err := s.DuplicateSheetNumbers(ctx, usluga.ID)
	if err != nil || !slices.Equal(dupList, []int{1}) {
		t.Fatalf("DuplicateSheetNumbers: %v %v, želi [1]", dupList, err)
	}

	// PripremiOvjeruCOP prolazi i uz dvostruke brojeve zapisa
	sektor := "P"
	voditelj := &models.User{ID: uuid.New(), FullName: "Vinko Vodić", IsActive: true,
		Duties: []models.Duty{{Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	if err := s.PripremiOvjeruCOP(voditelj, models.NewUserPermissions(*voditelj), cop, kraj.Add(time.Hour)); err != nil {
		t.Fatalf("PripremiOvjeruCOP odbio dnevnik s dvostrukim brojem: %v", err)
	}
}
