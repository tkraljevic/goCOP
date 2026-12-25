package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Zapis dnevnika COP-a poništava se jednom: drugi pokušaj, npr. sa stranice
// otvorene prije poništenja, kaže tko ga je i kada poništio, a razlog i ime
// uz zapis ostaju prvi
func TestPonistenZapisNePonistavaSePonovno(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	s := NewJournalService(o.dnevnici, nil, nil)
	od := pocetakDana(time.Now().In(models.Zagreb))
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a", Year: od.Year(), StartedAt: &od}
	if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	e := &models.JournalEntry{JournalID: j.ID, Date: od, Kind: models.EntryKindNote, Text: "Krivi zapis", UserName: "Ana Anić"}
	if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	ponisti := func(tko, razlog string) error {
		u := &models.User{ID: uuid.New(), FullName: tko, IsGlobalAdmin: true}
		return s.VoidEntry(ctx, u, &models.UserPermissions{IsGlobalAdmin: true, User: *u}, models.Opseg{Sektor: "P"}, j, e.ID, razlog)
	}
	if err := ponisti("Iva Ivić", "dupli unos"); err != nil {
		t.Fatal(err)
	}
	prvi, err := o.dnevnici.GetEntry(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	zeli := "zapis je već poništen (Iva Ivić, " + prvi.UpdatedAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04") + "), pa se ne može poništiti ponovno"
	if err := ponisti("Marko Markić", "krivi sat"); err == nil || err.Error() != zeli {
		t.Errorf("drugo poništenje: %v, želim %q", err, zeli)
	}
	z, err := o.dnevnici.GetEntry(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if z.VoidedBy != "Iva Ivić" || z.VoidReason != "dupli unos" || !z.UpdatedAt.Equal(prvi.UpdatedAt) {
		t.Errorf("uz zapis sada piše: %s, %s, %s", z.VoidedBy, z.VoidReason, z.UpdatedAt)
	}
	if err := vecPonisten(&models.JournalEntry{Voided: true}); err == nil || err.Error() != "zapis je već poništen, pa se ne može poništiti ponovno" {
		t.Errorf("stari zapis bez imena i vremena: %v", err)
	}
}
