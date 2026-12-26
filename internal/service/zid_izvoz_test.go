package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// pripremiBazuZida stvara izmišljenu bazu s zadanim brojem očitanja ispod praga
// (novija) i zadanim brojem epizoda obrane (starija).
func pripremiBazuZida(t *testing.T, brojEpizoda, brojOcitanja int) (*ZidService, *models.UserPermissions, time.Time) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-izvoz.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjer', 'COP Primjer')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Područje Primjer', 'VGI Primjer', 'Primjergrad')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'Rijeka Primjerka', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	stID := uuid.New()
	now := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, prep_cm, regular_cm, emergency_cm, state_cm, created_at, updated_at)
		VALUES (?, 'primjer-letva', 'Letva Primjer', 400, 500, 600, 700, ?, ?)`, stID.String(), now, now); err != nil {
		t.Fatal(err)
	}

	pocetak := time.Date(2026, 10, 10, 9, 0, 0, 0, models.Zagreb)
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, ?, ?, 'cvor-proba', '', 0, ?, ?, 1, 'P')`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= brojEpizoda; i++ {
		epID := uuid.New()
		tEp := pocetak.Add(time.Duration(i) * time.Hour)
		epPayload, err := json.Marshal(models.DefenseEpisode{
			ID:          epID,
			SectionCode: "P.1.1",
			Phase:       models.PhaseRegular,
			StartedAt:   tEp,
		})
		if err != nil {
			t.Fatal(err)
		}
		verID := fmt.Sprintf("01990000-0000-7000-8000-%012d", i)
		if _, err := stmt.Exec(verID, repository.EntityEpisodes, epID.String(), string(epPayload), tEp.UTC()); err != nil {
			t.Fatal(err)
		}
	}

	cm := 120
	bazaOc := pocetak.Add(time.Duration(brojEpizoda+1) * time.Hour)
	for i := 1; i <= brojOcitanja; i++ {
		tOc := bazaOc.Add(time.Duration(i) * time.Minute)
		rID := fmt.Sprintf("00000000-0000-7000-8000-%012d", i)
		verID := fmt.Sprintf("01990001-0000-7000-8000-%012d", i)
		rPayload := fmt.Sprintf(`{"id":%q,"station_id":%q,"level_cm":%d,"measured_at":%q,"source":"manual"}`,
			rID, stID.String(), cm, tOc.UTC().Format(time.RFC3339))
		if _, err := stmt.Exec(verID, repository.EntityReadings, rID, rPayload, tOc.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	rec := ledger.New(baza, "cvor-proba")
	zid := NewZidService(
		rec,
		repository.NewJournalRepository(baza, rec),
		repository.NewSectionRepository(baza, rec),
		repository.NewMtsRepository(baza, rec),
		repository.NewUserRepository(baza, rec),
		repository.NewStationRepository(baza, rec),
		repository.NewEpisodeRepository(baza, rec),
	)
	perms := &models.UserPermissions{IsGlobalAdmin: true}
	return zid, perms, pocetak
}

// Stranica, Izvezi, granice redaka i vremena, te prekid zahtjeva (ctx).
func TestZidIzvozIStranica(t *testing.T) {
	zid, perms, _ := pripremiBazuZida(t, 4, 4200)
	ctx := context.Background()

	// 1. Stranica: prvih 4000 verzija su očitanja ispod praga -> 0 pogodaka,
	//    ali ima Dalje i PregledanoDo; nastavak pronalazi sve 4 epizode i dolazi do kraja.
	st1, err := zid.Stranica(ctx, perms, FiltarZida{Sektor: "P"})
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.Dogadjaji) != 0 || st1.Dalje == "" || st1.PregledanoDo.IsZero() {
		t.Fatalf("prva stranica: dog=%d dalje=%q do=%v", len(st1.Dogadjaji), st1.Dalje, st1.PregledanoDo)
	}
	st2, err := zid.Stranica(ctx, perms, FiltarZida{Sektor: "P", Prije: st1.Dalje})
	if err != nil {
		t.Fatal(err)
	}
	if len(st2.Dogadjaji) != 4 || st2.Dalje != "" || !st2.PregledanoDo.IsZero() {
		t.Fatalf("druga stranica: dog=%d dalje=%q do=%v", len(st2.Dogadjaji), st2.Dalje, st2.PregledanoDo)
	}

	// 2. Izvezi bez ograničenja redaka: čita iza 4200 očitanja i nalazi sve 4 epizode
	var nadjeno []Dogadjaj
	ishod, err := zid.Izvezi(ctx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{}, func(d Dogadjaj) error {
		nadjeno = append(nadjeno, d)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ishod.Redaka != 4 || ishod.Skraceno || len(nadjeno) != 4 {
		t.Errorf("potpun izvoz: ishod=%+v nadjeno=%d", ishod, len(nadjeno))
	}

	// 3. Točno 4 epizode uz granicu 4: nije skraćeno
	ishodTocno, err := zid.Izvezi(ctx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{NajviseRedaka: 4}, func(Dogadjaj) error { return nil })
	if err != nil || ishodTocno.Redaka != 4 || ishodTocno.Skraceno {
		t.Errorf("granica jednaka broju pogodaka: ishod=%+v err=%v", ishodTocno, err)
	}

	// 4. Granica redaka manja od broja pogodaka (2 < 4): skraćeno, OdDatuma = 2. izvezeni
	var dva []Dogadjaj
	ishodSkr, err := zid.Izvezi(ctx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{NajviseRedaka: 2}, func(d Dogadjaj) error {
		dva = append(dva, d)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ishodSkr.Redaka != 2 || !ishodSkr.Skraceno || !ishodSkr.OdDatuma.Equal(dva[1].Kad) {
		t.Errorf("skraćen po retcima: ishod=%+v dva=%d", ishodSkr, len(dva))
	}

	// 5. Granica vremena (1 ns): staje skraćeno bez greške
	ishodRok, err := zid.Izvezi(ctx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{Rok: time.Nanosecond}, func(Dogadjaj) error { return nil })
	if err != nil || !ishodRok.Skraceno {
		t.Errorf("skraćen po vremenu: ishod=%+v err=%v", ishodRok, err)
	}

	// 6. Prekid zahtjeva (ctx) zaustavlja i Stranica i Izvezi
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	if _, err := zid.Stranica(otkazan, perms, FiltarZida{Sektor: "P"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Stranica na otkazan ctx: %v", err)
	}
	if _, err := zid.Izvezi(otkazan, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{}, func(Dogadjaj) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("Izvezi na otkazan ctx: %v", err)
	}

	// 7. Prekid tijekom čitanja (u obradi) i greška obrade
	midCtx, midOtkazi := context.WithCancel(ctx)
	poziva := 0
	if _, err := zid.Izvezi(midCtx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{}, func(Dogadjaj) error {
		poziva++
		midOtkazi()
		return nil
	}); !errors.Is(err, context.Canceled) || poziva != 1 {
		t.Errorf("prekid usred izvoza: poziva=%d err=%v", poziva, err)
	}
	kvar := errors.New("prekid pisanja")
	if _, err := zid.Izvezi(ctx, perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{}, func(Dogadjaj) error {
		return kvar
	}); !errors.Is(err, kvar) {
		t.Errorf("greška obrade: %v", err)
	}

	// 8. Brza provjera očitanja iznad praga za pred-čitanje brisanja
	c := &opisivac{s: zid, ctx: ctx, postaje: map[string]*models.Station{}}
	if c.ocitanjeIznadPragaBrzo(ledger.Version{Payload: json.RawMessage(`{}`)}) {
		t.Error("prazno očitanje prošlo brzu provjeru")
	}
	cmNepoznato := 600
	plNepoznato, err := json.Marshal(models.Reading{ID: uuid.New(), StationID: uuid.NewString(), LevelCm: &cmNepoznato, MeasuredAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if c.ocitanjeIznadPragaBrzo(ledger.Version{Payload: plNepoznato}) {
		t.Error("nepoznata letva prošla brzu provjeru")
	}
}

// Mjerenje trajanja izvoza na bazi s 50 000 izmišljenih upisa ispod praga i
// starijim zapisima obrane.
func TestZidIzvozPedesetTisuca(t *testing.T) {
	zid, perms, _ := pripremiBazuZida(t, 3, 50000)
	pocetak := time.Now()
	ishod, err := zid.Izvezi(context.Background(), perms, FiltarZida{Sektor: "P"}, GraniceIzvoza{}, func(Dogadjaj) error { return nil })
	trajanje := time.Since(pocetak)
	if err != nil {
		t.Fatal(err)
	}
	if ishod.Redaka != 3 || ishod.Skraceno {
		t.Fatalf("izvoz 50 000 upisa: ishod=%+v (trajanje %v)", ishod, trajanje)
	}
	t.Logf("izvoz 50 003 upisa (50 000 očitanja ispod praga + 3 obrane): %v", trajanje)
}
