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

// Akt, izvješće u 07:00 i list dnevnika dobiju provjeru kvara kao u
// programu: oznaka operatera iz baze vidi se u sva tri. Letva, područje i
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
	akt := service.NewAktService(repository.NewAktiRepository(baza, rec), stanice, nil, nil, ocitanja, nil, nil, "test")
	izvjesca := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), nil, stanice, ocitanja, nil, nil, nil)
	dnevnik := service.NewJournalService(dnevnici, stanice, ocitanja)
	prepoznavanje := &prepoznavanjeBez{}
	spojiProvjeruKvara(prepoznavanje, kvarovi.ZaLetvu, ocitanja, akt, izvjesca, dnevnik)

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
