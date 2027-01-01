package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/web"
)

// prepoznavanjeBez je prepoznavanje kvara koje ništa ne nađe; broji pitanja.
type prepoznavanjeBez struct{ pitanja int }

func (p *prepoznavanjeBez) KvaroviRazdoblja(context.Context, string, time.Time, time.Time) ([]plato.Kvar, error) {
	p.pitanja++
	return nil, nil
}

func (p *prepoznavanjeBez) Stanje(context.Context, string) (*plato.Kvar, error) {
	p.pitanja++
	return nil, nil
}

func (p *prepoznavanjeBez) Izuzeta(context.Context, string) bool { return false }

// posluziteljBezUsluga je web.Server bez ijedne usluge, samo da primi
// provjeru kvara.
func posluziteljBezUsluga(t *testing.T) *web.Server {
	t.Helper()
	s, err := web.NewServer("", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, web.SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Akt, izvješće u 07:00, list dnevnika, zasloni i zid dobiju provjeru
// kvara kao u programu: oznaka operatera iz baze vidi se u svima. Letva, područje i
// brojevi su izmišljeni.
func TestProvjeraKvaraSpojenaNaDokumente(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	letva := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	sad := time.Now()
	cm := 412
	if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: sad.Add(-time.Hour),
		LevelCm: &cm, Source: models.ReadingSourceAutomatic}); err != nil {
		t.Fatal(err)
	}
	kvarovi := repository.NewKvarUredjajaRepository(baza, rec)
	if err := kvarovi.Oznaci(ctx, &models.KvarUredjaja{Letva: letva.Code, Od: sad.Add(-48 * time.Hour), Razlog: "uređaj stoji",
		Oznacio: "Ana Anić", OznacioID: "osoba-1"}, sad); err != nil {
		t.Fatal(err)
	}

	dnevnici := repository.NewJournalRepository(baza, rec)
	epizode := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), ocitanja, stanice)
	akt := service.NewAktService(repository.NewAktiRepository(baza, rec), stanice, nil, nil, ocitanja, nil, epizode, "test")
	izvjesca := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), nil, stanice, ocitanja, nil, nil, nil)
	dnevnik := service.NewJournalService(dnevnici, stanice, ocitanja)
	prepoznavanje := &prepoznavanjeBez{}
	server := posluziteljBezUsluga(t)
	zid := service.NewZidService(rec, nil, repository.NewSectionRepository(baza, rec), nil, repository.NewUserRepository(baza, rec), stanice, nil)
	p := spojiProvjeruKvara(prepoznavanje, kvarovi, ocitanja,
		primateljiKvara{akt: akt, izvjesca: izvjesca, dnevnik: dnevnik, server: server, zid: zid})
	if server.ProvjeraKvara() != p {
		t.Error("zasloni nisu dobili provjeru kvara")
	}
	// zid: vrijednost uređaja pod oznakom ne javlja se kao očitanje iznad praga
	letva.Prep = models.Threshold{Cm: func(v int) *int { return &v }(300)}
	if err := stanice.UpdateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	dog, _, err := zid.Zadnji(ctx, &models.UserPermissions{IsGlobalAdmin: true}, service.FiltarZida{Modul: service.ModulOcitanja, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dog {
		if d.Naslov == "Očitanje iznad praga" {
			t.Errorf("zid nije dobio provjeru kvara: %q", d.Tekst)
		}
	}

	// epizode: vrijednost uređaja pod oznakom kvara ne određuje prijelaz praga
	ep := models.DefenseEpisode{ID: uuid.New(), SectionCode: "P.1.1", StationID: letva.ID.String(), StartedAt: sad.Add(-2 * time.Hour), Phase: models.PhasePrep, Origin: models.EpisodeFromOperator}
	if err := epizode.UskladiIzAkata(ctx, "P.1.1", []models.DefenseEpisode{ep}, []uuid.UUID{ep.ID}); err != nil {
		t.Fatal(err)
	}
	if otvorena, err := epizode.Open(ctx, "P.1.1"); err != nil || otvorena == nil || otvorena.ThresholdAt != nil {
		t.Errorf("epizode nisu dobile provjeru kvara: %+v (%v)", otvorena, err)
	}

	izbor, err := akt.IzborOcitanja(ctx, letva, 200)
	if err != nil || len(izbor.Ocitanja) != 0 || izbor.BezZadanog.Slucaj != service.KvarOznacen {
		t.Errorf("akt: %+v %v", izbor, err)
	}
	sec := &models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1, Parts: []models.SectionPart{{StationIDs: []string{letva.ID.String()}}}}
	iz, err := izvjesca.Predlozak(ctx, sec, sad)
	if err != nil || len(iz.Sadrzaj.Vodostaji) != 1 || iz.Sadrzaj.Vodostaji[0].Napomena != service.RazlogKvaraOperatera {
		t.Errorf("izvješće: %+v %v", iz, err)
	}
	j := &models.Journal{AreaID: 1, Kind: "COP", Title: "Dnevnik", Year: sad.Year(), Gauges: letva.Code}
	if err := dnevnici.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	list, err := dnevnik.NewSheet(ctx, nil, &models.UserPermissions{IsGlobalAdmin: true}, models.Opseg{Sektor: "P", Podrucje: 1}, j, sad, "")
	if err != nil || !strings.Contains(list.WaterLevels, "Primjerovo: — (mjerni uređaj je u kvaru)") {
		t.Errorf("list: %+v %v", list, err)
	}
	if prepoznavanje.pitanja == 0 {
		t.Error("prepoznavanje kvara nije spojeno")
	}
}
