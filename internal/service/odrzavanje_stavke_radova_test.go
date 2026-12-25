package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Testovi MaintenanceService.SaveItem: tko smije upisati stavku radova,
// obavezna polja, redni broj nove stavke i što se pri izmjeni čuva iz
// postojeće. Okolina je ista kao za popis lokacija: područja 1 i 2 sektora P.

func TestSpremiStavkuRadovaOdbijeno(t *testing.T) {
	baza, svc := novaBazaOdrzavanja(t)
	ctx := context.Background()
	tudja := &models.WorkItem{Description: "Košnja pokosa", Unit: "ha"}
	if err := svc.SaveItem(ctx, &models.UserPermissions{IsGlobalAdmin: true}, drugoPodrucje, tudja); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		ime    string
		perms  *models.UserPermissions
		stavka models.WorkItem
		greska string
	}{
		{"bez prava", nil, models.WorkItem{Description: "Košnja pokosa", Unit: "ha"}, "nemaš pravo uređivati stavke tog područja"},
		{"pravo na drugo područje", &models.UserPermissions{RegistarPodrucja: map[int]bool{2: true}}, models.WorkItem{Description: "Košnja pokosa", Unit: "ha"},
			"nemaš pravo uređivati stavke tog područja"},
		{"bez opisa", pravoOdrzavanja, models.WorkItem{Description: "  ", Unit: "ha"}, "opis stavke je obvezan"},
		{"bez jedinice", pravoOdrzavanja, models.WorkItem{Description: "Košnja pokosa", Unit: " "}, "jedinica mjere je obvezna"},
		{"izmjena stavke koje nema", pravoOdrzavanja, models.WorkItem{ID: "nema-takve", Description: "Košnja pokosa", Unit: "ha"}, "stavka nije pronađena"},
		{"izmjena stavke drugog područja", pravoOdrzavanja, models.WorkItem{ID: tudja.ID, Description: "Košnja pokosa", Unit: "ha"}, "stavka nije pronađena"},
	} {
		stavka := s.stavka
		err := svc.SaveItem(ctx, s.perms, podrucjeOdrzavanja, &stavka)
		if err == nil || err.Error() != s.greska {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
	}
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM work_items WHERE area_id = 1`).Scan(&n); err != nil || n != 0 {
		t.Errorf("odbijena spremanja ostavila su %d stavki u području 1: %v", n, err)
	}
	if stoji, err := svc.repo.GetItem(ctx, tudja.ID); err != nil || stoji == nil || stoji.AreaID != 2 {
		t.Errorf("stavka drugog područja je promijenjena: %+v, %v", stoji, err)
	}
}

// Nova stavka je ručni unos, aktivna je i staje na kraj popisa: deset iza
// najvećeg rednog broja područja, računajući i neaktivne. Prva stavka područja
// ostaje na rednom broju nula. Upisani redni broj se poštuje.
func TestSpremiStavkuRadovaNova(t *testing.T) {
	_, svc := novaBazaOdrzavanja(t)
	ctx := context.Background()
	prva := &models.WorkItem{Number: " 225 ", Description: "  Košnja pokosa nasipa ", Unit: " ha ", Origin: models.WorkItemOriginContract, Source: "ugovor", AreaID: 2}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, prva); err != nil {
		t.Fatal(err)
	}
	if prva.ID == "" || prva.AreaID != 1 || prva.Number != "225" || prva.Description != "Košnja pokosa nasipa" || prva.Unit != "ha" ||
		prva.Origin != models.WorkItemOriginManual || !prva.Active || prva.SortOrder != 0 || prva.CreatedAt.IsZero() {
		t.Errorf("prva stavka: %+v", *prva)
	}
	druga := &models.WorkItem{Description: "Malčiranje raslinja", Unit: "m2"}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, druga); err != nil {
		t.Fatal(err)
	}
	if druga.SortOrder != 10 {
		t.Errorf("druga stavka dobila je redni broj %d, očekivano 10", druga.SortOrder)
	}
	zadana := &models.WorkItem{Description: "Čišćenje propusta", Unit: "kom", SortOrder: 35}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, zadana); err != nil {
		t.Fatal(err)
	}
	if zadana.SortOrder != 35 {
		t.Errorf("upisani redni broj 35 promijenjen u %d", zadana.SortOrder)
	}
	// neaktivna stavka s najvećim rednim brojem i dalje određuje kraj popisa
	zadana.Active = false
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, zadana); err != nil {
		t.Fatal(err)
	}
	// stavka drugog područja s većim rednim brojem ne utječe
	if err := svc.SaveItem(ctx, &models.UserPermissions{IsGlobalAdmin: true}, drugoPodrucje, &models.WorkItem{Description: "Košnja pokosa", Unit: "ha", SortOrder: 500}); err != nil {
		t.Fatal(err)
	}
	treca := &models.WorkItem{Description: "Uklanjanje naplavina", Unit: "m3"}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, treca); err != nil {
		t.Fatal(err)
	}
	if treca.SortOrder != 45 {
		t.Errorf("treća stavka dobila je redni broj %d, očekivano 45", treca.SortOrder)
	}
	aktivne, err := svc.ListItems(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	var opisi []string
	for _, a := range aktivne {
		opisi = append(opisi, a.Description)
	}
	if got := strings.Join(opisi, "; "); got != "Košnja pokosa nasipa; Malčiranje raslinja; Uklanjanje naplavina" {
		t.Errorf("aktivne stavke područja 1: %s", got)
	}
}

// Izmjena čuva podrijetlo, izvor i vrijeme nastanka postojeće stavke; redni
// broj se čuva kad s obrasca dođe nula, a aktivnost se uzima s obrasca.
func TestSpremiStavkuRadovaIzmjena(t *testing.T) {
	baza, svc := novaBazaOdrzavanja(t)
	ctx := context.Background()
	nastala := time.Date(2026, 3, 5, 8, 0, 0, 0, time.UTC)
	iz := &models.WorkItem{AreaID: 1, Number: "225", Description: "Košnja pokosa nasipa", Unit: "ha", Active: true, SortOrder: 20,
		Origin: models.WorkItemOriginContract, Source: "Okvirni sporazum Primjerica 2026.", CreatedAt: nastala}
	if err := svc.repo.SaveItem(ctx, iz); err != nil {
		t.Fatal(err)
	}

	izmjena := &models.WorkItem{ID: iz.ID, Number: "225a", Description: " Košnja pokosa i krune nasipa ", Unit: "m2", Active: false,
		Origin: models.WorkItemOriginManual, Source: "s obrasca", AreaID: 2}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, izmjena); err != nil {
		t.Fatal(err)
	}
	spremljena, err := svc.repo.GetItem(ctx, iz.ID)
	if err != nil || spremljena == nil {
		t.Fatalf("stavka nije pročitana: %v", err)
	}
	if spremljena.AreaID != 1 || spremljena.Number != "225a" || spremljena.Description != "Košnja pokosa i krune nasipa" || spremljena.Unit != "m2" ||
		spremljena.Active || spremljena.SortOrder != 20 || spremljena.Origin != models.WorkItemOriginContract ||
		spremljena.Source != "Okvirni sporazum Primjerica 2026." || !spremljena.CreatedAt.Equal(nastala) {
		t.Errorf("izmijenjena stavka: %+v", *spremljena)
	}

	izmjena = &models.WorkItem{ID: iz.ID, Description: "Košnja pokosa", Unit: "ha", Active: true, SortOrder: 70}
	if err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, izmjena); err != nil {
		t.Fatal(err)
	}
	if spremljena, err = svc.repo.GetItem(ctx, iz.ID); err != nil || spremljena == nil || spremljena.SortOrder != 70 || !spremljena.Active || spremljena.Number != "" {
		t.Errorf("izmjena s novim rednim brojem: %+v, %v", spremljena, err)
	}
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM work_items`).Scan(&n); err != nil || n != 1 {
		t.Errorf("izmjene su ostavile %d stavki, očekivana 1: %v", n, err)
	}
}

func TestSpremiStavkuRadovaGreskeBaze(t *testing.T) {
	ctx := context.Background()
	for _, s := range []struct {
		ime, kvar string
		stavka    models.WorkItem
		greska    string
	}{
		{"čitanje postojeće", `ALTER TABLE work_items RENAME TO stavke_stare`, models.WorkItem{ID: "stavka-1", Description: "Košnja pokosa", Unit: "ha"}, "no such table: work_items"},
		{"čitanje popisa za redni broj", `ALTER TABLE work_items RENAME TO stavke_stare`, models.WorkItem{Description: "Košnja pokosa", Unit: "ha"}, "no such table: work_items"},
		{"upis", `CREATE TRIGGER bez_upisa BEFORE INSERT ON work_items BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`,
			models.WorkItem{Description: "Košnja pokosa", Unit: "ha", SortOrder: 10}, "upis zabranjen"},
	} {
		baza, svc := novaBazaOdrzavanja(t)
		if _, err := baza.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		stavka := s.stavka
		err := svc.SaveItem(ctx, pravoOdrzavanja, podrucjeOdrzavanja, &stavka)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
	}
}
