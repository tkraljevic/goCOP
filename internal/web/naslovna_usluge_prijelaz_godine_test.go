package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func TestNaslovnaUslugePrijelazGodine(t *testing.T) {
	sad := time.Date(2027, 1, 2, 10, 0, 0, 0, models.Zagreb)
	kraj2026 := time.Date(2026, 12, 31, 0, 0, 0, 0, models.Zagreb)
	dan2026 := time.Date(2026, 12, 30, 0, 0, 0, 0, models.Zagreb)
	potv2026 := time.Date(2026, 12, 31, 15, 0, 0, 0, models.Zagreb)
	potv2027 := time.Date(2027, 1, 1, 15, 0, 0, 0, models.Zagreb)
	rokProsao := time.Date(2026, 12, 31, 0, 0, 0, 0, models.Zagreb)
	rokBuduci := time.Date(2027, 1, 5, 0, 0, 0, 0, models.Zagreb)

	j2027 := models.Journal{ID: "dn-2027", Kind: models.JournalKindMaintenanceA02, AreaID: 16, Year: 2027,
		Contractor: "Vodogradnja Proba d.o.o.", Contract: "Ugovor 2027"}
	j2026 := models.Journal{ID: "dn-2026", Kind: models.JournalKindMaintenanceA02, AreaID: 16, Year: 2026,
		Contractor: "Vodogradnja Proba d.o.o.", Contract: "Ugovor 2026", EndedAt: &kraj2026}
	j2025 := models.Journal{ID: "dn-2025", Kind: models.JournalKindMaintenanceA02, AreaID: 16, Year: 2025,
		Contractor: "Vodogradnja Proba d.o.o.", Contract: "Ugovor 2025"}

	listoviPo := map[string][]models.JournalSheet{
		"dn-2027": {
			{ID: "l-2027-danas", JournalID: "dn-2027", Date: sad, Staff: "RADNIK:4", Machines: "BAGER:1"},
			{ID: "l-2027-ceka", JournalID: "dn-2027", Date: time.Date(2027, 1, 1, 0, 0, 0, 0, models.Zagreb), ContractorConfirmedAt: &potv2027},
		},
		"dn-2026": {
			{ID: "l-2026-ceka", JournalID: "dn-2026", Date: kraj2026, ContractorConfirmedAt: &potv2026, Staff: "RADNIK:9"},
		},
	}
	upisiPo := map[string][]models.JournalEntry{
		"dn-2027": {
			{ID: "e-2027", JournalID: "dn-2027", SheetID: "l-2027-danas", Number: 1, Kind: models.EntryKindTask, Status: models.TaskOpen,
				Text: "pregledaj nasip", Date: sad, DueDate: &rokBuduci, UserName: "Ana Proba"},
		},
		"dn-2026": {
			{ID: "e-2026", JournalID: "dn-2026", SheetID: "l-2026-ceka", Number: 5, Kind: models.EntryKindTask, Status: models.TaskOpen,
				Text: "očisti propust", Date: dan2026, DueDate: &rokProsao, UserName: "Ana Proba"},
		},
	}

	ovl := dozvoleUsluge(models.RoleContractOfficerA2)
	vod := dozvoleUsluge(models.RoleServiceLeaderForeman)
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	t.Run("otvoren 2027 i zaključen 2026, 2025 se ne čita", func(t *testing.T) {
		var citani []string
		h := &DashboardHandler{}
		h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga: func(context.Context, int) ([]models.Journal, error) {
				return []models.Journal{j2027, j2026, j2025}, nil
			},
			ListoviDnevnika: func(_ context.Context, id string) ([]models.JournalSheet, error) {
				citani = append(citani, id)
				return listoviPo[id], nil
			},
			Zapisi: func(_ context.Context, id string) ([]models.JournalEntry, error) {
				citani = append(citani, id)
				return upisiPo[id], nil
			},
		})

		// Čeka tebe: skuplja listove i naloge iz 2026. i 2027., poveznica u 2026., stara godina piše 2026.
		kZ := h.karticaUsluga(req, ovl, kZaRijesiti, sad)
		if kZ.Prazno != nil || len(kZ.Redovi) != 2 {
			t.Fatalf("za riješiti: %+v", kZ)
		}
		if kZ.Redovi[0].Glavno != "2 dnevna lista čekaju potvrdu nadzora" ||
			kZ.Redovi[0].URL != "/dnevnici/dn-2026/listovi/l-2026-ceka" ||
			!strings.Contains(kZ.Redovi[0].Sporedno, "31. 12. 2026.") {
			t.Errorf("listovi koji čekaju: %+v", kZ.Redovi[0])
		}
		if !strings.Contains(kZ.Redovi[1].Glavno, "očisti propust") ||
			kZ.Redovi[1].URL != "/dnevnici/dn-2026/listovi/l-2026-ceka" ||
			!strings.Contains(kZ.Redovi[1].Sporedno, "31. 12. 2026.") {
			t.Errorf("nalog preko roka: %+v", kZ.Redovi[1])
		}

		// Nalozi ovlaštenika i izvođača: oba naloga, svaki vodi u svoj dnevnik, stari nosi 2026.
		for _, tc := range []struct {
			id    string
			perms *models.UserPermissions
		}{{kNalozi, ovl}, {kNaloziOvl, vod}} {
			kN := h.karticaUsluga(req, tc.perms, tc.id, sad)
			if kN.Broj != 2 || len(kN.Redovi) != 2 {
				t.Fatalf("%s: očekivano 2 naloga, dobiveno %+v", tc.id, kN)
			}
			if kN.Redovi[0].URL != "/dnevnici/dn-2026/listovi/l-2026-ceka" || !strings.Contains(kN.Redovi[0].Sporedno, "30. 12. 2026.") {
				t.Errorf("%s stari nalog: %+v", tc.id, kN.Redovi[0])
			}
			if kN.Redovi[1].URL != "/dnevnici/dn-2027/listovi/l-2027-danas" || strings.Contains(kN.Redovi[1].Sporedno, "2027.") {
				t.Errorf("%s novi nalog: %+v", tc.id, kN.Redovi[1])
			}
		}

		// Kartice o današnjem danu ostaju na 2027.
		kU := h.karticaUsluga(req, ovl, kUgovor, sad)
		if kU.URL != "/dnevnici/dn-2027" || !strings.Contains(kU.Redovi[2].Sporedno, "RADNIK: 4") {
			t.Errorf("ugovor mora ostati na 2027.: %+v", kU)
		}
		kL := h.karticaUsluga(req, vod, kLjudiNaTerenu, sad)
		if len(kL.Redovi) == 0 || kL.Redovi[0].Sporedno != "RADNIK: 4" {
			t.Errorf("ljudi na terenu moraju ostati na 2027.: %+v", kL)
		}
		kD := h.karticaUsluga(req, vod, kDnevnikRadova, sad)
		if len(kD.Gumbi) == 0 || !strings.Contains(kD.Gumbi[0].URL, "/dnevnici/dn-2027/") {
			t.Errorf("dnevnik radova mora ostati na 2027.: %+v", kD)
		}

		// Dnevnik iz 2025. ne smije se čitati
		for _, id := range citani {
			if id == "dn-2025" {
				t.Error("pročitan je prestar dnevnik iz 2025.")
			}
		}
	})

	t.Run("samo zaključen 2026 bez otvorenog 2027", func(t *testing.T) {
		h := &DashboardHandler{}
		h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga:  func(context.Context, int) ([]models.Journal, error) { return []models.Journal{j2026}, nil },
			ListoviDnevnika: func(_ context.Context, id string) ([]models.JournalSheet, error) { return listoviPo[id], nil },
			Zapisi:          func(_ context.Context, id string) ([]models.JournalEntry, error) { return upisiPo[id], nil },
		})

		kZ := h.karticaUsluga(req, ovl, kZaRijesiti, sad)
		if kZ.Prazno != nil || len(kZ.Redovi) != 2 {
			t.Fatalf("za riješiti bez novog dnevnika: %+v", kZ)
		}
		kN := h.karticaUsluga(req, ovl, kNalozi, sad)
		if kN.Broj != 1 || len(kN.Redovi) != 1 || kN.Redovi[0].URL != "/dnevnici/dn-2026/listovi/l-2026-ceka" {
			t.Fatalf("nalozi bez novog dnevnika: %+v", kN)
		}
		kV := h.karticaUsluga(req, vod, kNaloziOvl, sad)
		if kV.Broj != 1 || len(kV.Redovi) != 1 {
			t.Fatalf("nalozi izvođača bez novog dnevnika: %+v", kV)
		}
		// Kartice o današnjem danu kažu da današnji dnevnik nije otvoren
		if kU := h.karticaUsluga(req, ovl, kUgovor, sad); kU.Prazno == nil {
			t.Errorf("ugovor bez otvorenog dnevnika: %+v", kU)
		}
		if kD := h.karticaUsluga(req, vod, kDnevnikRadova, sad); kD.Prazno == nil {
			t.Errorf("dnevnik radova bez otvorenog dnevnika: %+v", kD)
		}
		if kL := h.karticaUsluga(req, vod, kLjudiNaTerenu, sad); kL.Prazno == nil {
			t.Errorf("ljudi na terenu bez otvorenog dnevnika: %+v", kL)
		}

		// Kad zaključeni dnevnik više nema neriješenih stavki i novi nije otvoren, kartice kažu da dnevnik nije otvoren
		hPrazno := &DashboardHandler{}
		hPrazno.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga:  func(context.Context, int) ([]models.Journal, error) { return []models.Journal{j2026}, nil },
			ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
			Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, nil },
		})
		if k := hPrazno.karticaUsluga(req, ovl, kZaRijesiti, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoCeka {
			t.Errorf("za riješiti bez stavki u zaključenom: %+v", k)
		}
		if k := hPrazno.karticaUsluga(req, ovl, kNalozi, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoCeka {
			t.Errorf("nalozi bez stavki u zaključenom: %+v", k)
		}
	})

	t.Run("poredak više prekoračenih i izvedenih naloga kroz dvije godine", func(t *testing.T) {
		izv1, izv2 := sad.Add(-2*time.Hour), sad.Add(-time.Hour)
		rok1, rok2 := time.Date(2026, 12, 30, 0, 0, 0, 0, models.Zagreb), time.Date(2027, 1, 1, 0, 0, 0, 0, models.Zagreb)
		h := &DashboardHandler{}
		h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga:  func(context.Context, int) ([]models.Journal, error) { return []models.Journal{j2027, j2026}, nil },
			ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
			Zapisi: func(_ context.Context, id string) ([]models.JournalEntry, error) {
				if id == "dn-2026" {
					return []models.JournalEntry{
						{SheetID: "l-26", Number: 1, Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "stari preko roka", Date: dan2026, DueDate: &rok1},
						{SheetID: "l-26", Number: 2, Kind: models.EntryKindTask, Status: models.TaskDone, Text: "izveden stariji", UpdatedAt: izv1},
					}, nil
				}
				return []models.JournalEntry{
					{SheetID: "l-27", Number: 1, Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "novi preko roka", Date: rok2, DueDate: &rok2},
					{SheetID: "l-27", Number: 2, Kind: models.EntryKindTask, Status: models.TaskDone, Text: "izveden noviji", UpdatedAt: izv2},
					{SheetID: "l-27", Number: 3, Kind: models.EntryKindTask, Status: models.TaskDone, Text: "izveden isti dnevnik", UpdatedAt: izv1},
				}, nil
			},
		})
		kZ := h.karticaUsluga(req, ovl, kZaRijesiti, sad)
		if len(kZ.Redovi) != 2 || !strings.Contains(kZ.Redovi[0].Glavno, "stari preko roka") || !strings.Contains(kZ.Redovi[1].Glavno, "novi preko roka") {
			t.Errorf("poredak prekoračenih: %+v", kZ.Redovi)
		}
		kN := h.karticaUsluga(req, ovl, kNalozi, sad)
		if len(kN.Redovi) != 5 || kN.Redovi[0].Glavno != "izveden noviji" {
			t.Errorf("poredak izvedenih i otvorenih: %+v", kN.Redovi)
		}
	})

	t.Run("jedan dnevnik se ne da pročitati", func(t *testing.T) {
		h := &DashboardHandler{}
		h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga: func(context.Context, int) ([]models.Journal, error) { return []models.Journal{j2027, j2026}, nil },
			ListoviDnevnika: func(_ context.Context, id string) ([]models.JournalSheet, error) {
				if id == "dn-2026" {
					return nil, errors.New("kvar čitanja listova")
				}
				return listoviPo[id], nil
			},
			Zapisi: func(_ context.Context, id string) ([]models.JournalEntry, error) {
				if id == "dn-2026" {
					return nil, errors.New("kvar čitanja upisa")
				}
				return upisiPo[id], nil
			},
		})
		kZ := h.karticaUsluga(req, ovl, kZaRijesiti, sad)
		if len(kZ.Redovi) != 1 || !strings.Contains(kZ.Napomena, "Popis nije cijeli") {
			t.Errorf("za riješiti djelomičan: redovi=%d napomena=%q", len(kZ.Redovi), kZ.Napomena)
		}
		kN := h.karticaUsluga(req, ovl, kNalozi, sad)
		if len(kN.Redovi) != 1 || !strings.Contains(kN.Napomena, "Popis nije cijeli") {
			t.Errorf("nalozi djelomičan: redovi=%d napomena=%q", len(kN.Redovi), kN.Napomena)
		}
		// Kad nijedan dnevnik nema naloga, a čitanje je palo, ne piše „Nema otvorenih naloga.”
		h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga:  func(context.Context, int) ([]models.Journal, error) { return []models.Journal{j2026}, nil },
			ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
			Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, errors.New("baza zauzeta") },
		})
		kN2 := h.karticaUsluga(req, ovl, kNalozi, sad)
		if kN2.Prazno == nil || kN2.Prazno.Vrsta != PraznoNedostupno || !strings.Contains(kN2.Prazno.Tekst, "Popis nije cijeli") {
			t.Errorf("nalozi kvar bez redaka: %+v", kN2.Prazno)
		}
	})

	t.Run("izvor Naslovne vraća i zaključene žive dnevnike", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "naslovna-usluge.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP');
			INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'P', 'BP 16', 'VGI')`); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
		zak := j2026
		zak.ID = ""
		prijepis := models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 16, Year: 2026, Reconstruction: true}
		if err := repo.SaveJournal(ctx, &zak); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveJournal(ctx, &prijepis); err != nil {
			t.Fatal(err)
		}
		s := &Server{journalService: service.NewJournalService(repo, nil, nil)}
		got, err := s.dnevniciUslugaNaslovne(ctx, 16)
		if err != nil || len(got) != 1 || got[0].ID != zak.ID {
			t.Fatalf("dnevniciUslugaNaslovne: %+v %v", got, err)
		}
	})
}
