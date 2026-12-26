package service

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
)

// jednoStoji su mjerila od kojih samo jedno ne odgovara do isteka roka.
type jednoStoji struct {
	sporaMjerila
	stoji string
}

func (m jednoStoji) Stanje(ctx context.Context, letva string) (*plato.Kvar, error) {
	if letva == m.stoji {
		return sporaMjerila{cekaj: 5 * time.Second}.Stanje(ctx, letva)
	}
	return nil, nil
}

// Izvoz Događanja u Excel čita stanje uređaja svih letava komada knjige
// odjednom, i svaki komad ima svoj rok. Uz letvu čiji uređaj ne odgovara piše
// „nije provjereno”, a ne i uz ostale: ni uz one iz istog komada, ni uz one iz
// starijeg, do kojeg izvoz stigne kad je prvi rok davno prošao. Letve i
// vodostaji su izmišljeni.
func TestIzvozZidaUzSporUredjaj(t *testing.T) {
	kratkiRokUredjaja(t, 100*time.Millisecond)
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-izvoz-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stations := repository.NewStationRepository(baza, rec)
	readings := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	letva := func(ime string) *models.Station {
		st := &models.Station{ID: uuid.New(), Code: strings.ToLower(ime), Name: ime}
		st.Prep, st.Regular, st.Emergency, st.State = pragCm(300), pragCm(500), pragCm(650), pragCm(800)
		if err := stations.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	sat := time.Now().Truncate(time.Hour)
	upisi := func(st *models.Station, cm int, kad time.Time) {
		if err := readings.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &cm, Source: models.ReadingSourceAutomatic}); err != nil {
			t.Fatal(err)
		}
	}
	starija, brza, spora := letva("Starija"), letva("Brza"), letva("Spora")
	upisi(starija, 520, sat.Add(-6*time.Hour))
	for i := range velicinaKomada {
		upisi(brza, 120, sat.Add(-5*time.Hour+time.Duration(i)*time.Minute))
	}
	upisi(brza, 520, sat.Add(-time.Hour))
	upisi(spora, 520, sat.Add(-time.Hour))

	oznake := repository.NewKvarUredjajaRepository(baza, rec)
	zid := NewZidService(rec, nil, repository.NewSectionRepository(baza, rec), nil, repository.NewUserRepository(baza, rec), stations, nil)
	zid.SetProvjeraKvara(NovaProvjeraKvara(jednoStoji{stoji: spora.Code}, oznake.ZaLetvu, nil).UzPopise(oznake.PoLetvama, readings))
	tekst := map[string]string{}
	if _, err := zid.Izvezi(ctx, &models.UserPermissions{IsGlobalAdmin: true}, FiltarZida{Modul: ModulOcitanja}, GraniceIzvoza{}, func(d Dogadjaj) error {
		ime, _, _ := strings.Cut(d.Tekst, ":")
		tekst[ime] = d.Tekst
		time.Sleep(RokUredjaja) // pisanje retka traje dulje od roka za uređaje
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for ime, neprovjereno := range map[string]bool{"Spora": true, "Brza": false, "Starija": false} {
		if s := tekst[ime]; !strings.Contains(s, "Redovna obrana") || strings.Contains(s, "nije provjereno") != neprovjereno {
			t.Errorf("%s: %q", ime, s)
		}
	}
}
