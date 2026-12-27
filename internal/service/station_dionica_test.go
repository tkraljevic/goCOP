package service_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

type okolinaNoveLetve struct {
	baza        *sql.DB
	rec         *ledger.Recorder
	stationRepo *repository.StationRepository
	sectionRepo *repository.SectionRepository
	stationSvc  *service.StationService
	sectionSvc  *service.SectionService
	sse         *service.SSEBroker
	postojece   []string
}

func novaOkolinaDionice(t *testing.T) *okolinaNoveLetve {
	t.Helper()
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "nova_letva.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "ured-p")
	sse := service.NewSSEBroker()
	stationRepo := repository.NewStationRepository(baza, rec)
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sectionSvc := service.NewSectionService(sectionRepo, sse)
	stationSvc := service.NewStationService(stationRepo, sectionSvc, sse)

	var postojece []string
	for _, par := range [][2]string{
		{"primjerovo", "Primjerovo"},
		{"bistrica-gornja", "Bistrica Gornja"},
		{"kamenica", "Kamenica"},
	} {
		st := &models.Station{ID: uuid.New(), Code: par[0], Name: par[1]}
		if err := stationRepo.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		postojece = append(postojece, st.ID.String())
	}

	dionica := &models.Section{
		Code:     "P.1.1",
		AreaID:   1,
		SectorID: "P",
		Parts: []models.SectionPart{
			{Seq: 1, Description: "rijeka Primjerica, gornji tok", StationIDs: []string{postojece[0], postojece[1]}},
			{Seq: 2, Description: "rijeka Primjerica, donji tok", StationIDs: []string{postojece[2]}},
		},
	}
	if err := sectionRepo.SaveSection(ctx, dionica); err != nil {
		t.Fatal(err)
	}
	druga := &models.Section{
		Code:     "P.1.2",
		AreaID:   1,
		SectorID: "P",
		Parts:    []models.SectionPart{{Seq: 1, Description: "kanal Probni"}},
	}
	if err := sectionRepo.SaveSection(ctx, druga); err != nil {
		t.Fatal(err)
	}

	return &okolinaNoveLetve{
		baza:        baza,
		rec:         rec,
		stationRepo: stationRepo,
		sectionRepo: sectionRepo,
		stationSvc:  stationSvc,
		sectionSvc:  sectionSvc,
		sse:         sse,
		postojece:   postojece,
	}
}

func pravaRukovoditeljaDionice(dionica string) *models.UserPermissions {
	sektor := "P"
	podrucje := 1
	return models.NewUserPermissions(models.User{
		ID: uuid.New(),
		Duties: []models.Duty{{
			ID:           uuid.New(),
			Role:         models.RoleSectionLeader,
			ScopeType:    models.ScopeSection,
			SectorID:     &sektor,
			AreaID:       &podrucje,
			SectionCodes: dionica,
			IsActive:     true,
		}},
	})
}

func TestNovaLetvaDodajeNaDionicuIDopustaIzmjenu(t *testing.T) {
	o := novaOkolinaDionice(t)
	ctx := context.Background()
	rukovoditelj := pravaRukovoditeljaDionice("P.1.1")

	prijeVerzija, err := o.rec.History(ctx, repository.EntitySections, "P.1.1")
	if err != nil {
		t.Fatal(err)
	}

	nova := &models.Station{Name: "Mlinovi"}
	if err := o.stationSvc.CreateStation(ctx, rukovoditelj, nova, " p.1.1 "); err != nil {
		t.Fatalf("unos nove letve na dionicu: %v", err)
	}

	if !slices.Equal(nova.SectionCodes, []string{"P.1.1"}) {
		t.Errorf("nova.SectionCodes = %v, želi [P.1.1]", nova.SectionCodes)
	}

	ucitana, err := o.stationSvc.GetStation(ctx, nova.ID)
	if err != nil || ucitana == nil {
		t.Fatalf("učitavanje nove letve: %v", err)
	}
	if !slices.Equal(ucitana.SectionCodes, []string{"P.1.1"}) {
		t.Errorf("SectionCodes u bazi = %v, želi [P.1.1]", ucitana.SectionCodes)
	}

	sec, err := o.sectionRepo.GetSectionByCode("P.1.1")
	if err != nil || sec == nil {
		t.Fatalf("čitanje dionice P.1.1: %v", err)
	}
	ocekivaniRed := append(slices.Clone(o.postojece), nova.ID.String())
	if !slices.Equal(sec.AllStationIDs(), ocekivaniRed) {
		t.Errorf("AllStationIDs = %v, želi %v", sec.AllStationIDs(), ocekivaniRed)
	}

	// Onaj tko ju je upisao mora je odmah smjeti i uređivati.
	ucitana.Notes = "Provjerena kota nule"
	if err := o.stationSvc.UpdateStation(ctx, rukovoditelj, ucitana); err != nil {
		t.Errorf("rukovoditelj dionice ne smije urediti letvu koju je upravo upisao: %v", err)
	}

	// Povijest izmjena dionice mora dobiti novu verziju, kao iz obrasca dionice.
	poslijeVerzija, err := o.rec.History(ctx, repository.EntitySections, "P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(poslijeVerzija) != len(prijeVerzija)+1 {
		t.Errorf("verzije dionice: prije %d, poslije %d", len(prijeVerzija), len(poslijeVerzija))
	}
}

func TestNovaLetvaNeOstajeNapolaKadVezaPadne(t *testing.T) {
	ctx := context.Background()
	rukovoditelj := pravaRukovoditeljaDionice("P.1.1")

	t.Run("necitljive poddionice", func(t *testing.T) {
		o := novaOkolinaDionice(t)
		if _, err := o.baza.Exec(`UPDATE sections SET parts = '{pokvareno' WHERE code = 'P.1.1'`); err != nil {
			t.Fatal(err)
		}
		nova := &models.Station{Name: "Slapnica"}
		err := o.stationSvc.CreateStation(ctx, rukovoditelj, nova, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška kad je dionica nečitljiva")
		}
		if st, gerr := o.stationRepo.GetStationByCode(ctx, "slapnica"); gerr != nil || st != nil {
			t.Errorf("letva je ostala upisana nakon kvara veze: %+v err=%v", st, gerr)
		}
		var n int
		if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ?`,
			repository.EntityStations, nova.ID.String()).Scan(&n); err != nil || n != 0 {
			t.Errorf("verzija letve ostala u knjizi nakon poništenja: n=%d err=%v", n, err)
		}
	})

	t.Run("kvar upisa dionice", func(t *testing.T) {
		o := novaOkolinaDionice(t)
		if _, err := o.baza.Exec(`
			CREATE TRIGGER zabrani_upis_dionice BEFORE UPDATE ON sections
			BEGIN SELECT RAISE(ABORT, 'dionica se ne da upisati'); END;
		`); err != nil {
			t.Fatal(err)
		}
		nova := &models.Station{Name: "Brezovica"}
		err := o.stationSvc.CreateStation(ctx, rukovoditelj, nova, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška kad upis dionice padne")
		}
		if st, gerr := o.stationRepo.GetStationByCode(ctx, "brezovica"); gerr != nil || st != nil {
			t.Errorf("letva je ostala napola nakon kvara upisa dionice: %+v err=%v", st, gerr)
		}
	})

	t.Run("dionica koje nema i tudja dionica odbijene prije upisa", func(t *testing.T) {
		o := novaOkolinaDionice(t)
		if err := o.stationSvc.CreateStation(ctx, globalAdmin(), &models.Station{Name: "Nema Dionice"}, "P.1.9"); !errors.Is(err, service.ErrSectionNotFound) {
			t.Errorf("nepostojeća dionica: %v", err)
		}
		if err := o.stationSvc.CreateStation(ctx, rukovoditelj, &models.Station{Name: "Tudja Dionica"}, "P.1.2"); !errors.Is(err, service.ErrNemaOvlasti) {
			t.Errorf("tuđa dionica: %v", err)
		}
	})
}
