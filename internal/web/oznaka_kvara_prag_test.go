package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Označavanje i brisanje ručne oznake kvara mjernog uređaja na stranici letve
// odmah usklađuje zapamćeni prijelaz praga epizode obrane, a greška u tom
// koraku ne poništava već spremljenu oznaku i ide u dnevnik programa.
func TestOznakaKvaraOdmahUskladjujePragObrane(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviSPamcenjem{}
	p, _, repo := postavaOznake(t, k)
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Probna', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := p.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	prag := 300
	p.donji.Prep.Cm = &prag
	if err := p.stanice.UpdateStation(ctx, p.donji); err != nil {
		t.Fatal(err)
	}
	epRepo := repository.NewEpisodeRepository(p.baza, p.rec)
	epSvc := service.NewEpisodeService(epRepo, p.ocitanja, p.stanice)
	korRepo := repository.NewUserRepository(p.baza, p.rec)
	users := service.NewUserService(korRepo, service.NewAuthService(korRepo, repository.NewSessionRepository(p.baza)), service.NewSSEBroker())
	akti := service.NewAktService(repository.NewAktiRepository(p.baza, p.rec), p.stanice,
		repository.NewSectionRepository(p.baza, p.rec), repository.NewTerritoryRepository(p.baza, p.rec),
		p.ocitanja, users, epSvc, "cvor-proba")
	akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, repo.ZaLetvu, nil))
	p.h.SetAkti(func() *service.AktService { return akti })

	sad := time.Now().UTC().Truncate(time.Hour)
	satKvara := sad.Add(-3 * time.Hour)
	cm := 350
	if err := p.ocitanja.Create(ctx, &models.Reading{
		ID: uuid.New(), StationID: p.donji.ID.String(), MeasuredAt: satKvara, LevelCm: &cm, Source: models.ReadingSourceAutomatic,
	}); err != nil {
		t.Fatal(err)
	}

	sektor := "P"
	pero := &models.User{ID: uuid.New(), Username: "pperic", FullName: "Pero Perić", IsGlobalAdmin: true,
		Duties: []models.Duty{{Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	a := &models.Akt{Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: sad.Add(-time.Hour), StationID: p.donji.ID.String(), StationName: p.donji.Name,
		Dionice: []models.AktDionica{{Code: "P.1.1"}}}
	if err := akti.Spremi(ctx, models.NewUserPermissions(*pero), a); err != nil {
		t.Fatal(err)
	}
	if _, up, err := akti.Ovjeri(ctx, &models.UserPermissions{IsGlobalAdmin: true, User: *pero}, pero, a.ID,
		service.PotvrdaOvjere{Primatelji: true, Vrijedi: true}); err != nil || len(up) != 0 {
		t.Fatalf("ovjera: %v (%v)", err, up)
	}
	e, err := epSvc.Open(ctx, "P.1.1")
	if err != nil || e == nil || e.ThresholdAt == nil || !e.ThresholdAt.Equal(satKvara) {
		t.Fatalf("prije oznake: %+v (%v)", e, err)
	}

	// označavanje kvara odmah briše zapamćeni prijelaz
	odForma := satKvara.Add(-time.Hour).In(models.Zagreb).Format(oblikSata)
	w := kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+p.donji.ID.String()+"/kvar-uredjaja",
		url.Values{"od": {odForma}, "razlog": {"uređaj stoji"}}, true)
	if v, txt := poruka(t, w); v != "success" {
		t.Fatalf("označavanje: %s %q", v, txt)
	}
	e, err = epSvc.Open(ctx, "P.1.1")
	if err != nil || e == nil || e.ThresholdAt != nil {
		t.Fatalf("nakon oznake prijelaz je ostao: %+v (%v)", e, err)
	}

	// brisanje pogrešne oznake odmah vraća prijelaz
	oz, err := repo.ZaLetvu(ctx, p.donji.Code)
	if err != nil || len(oz) != 1 {
		t.Fatalf("oznake: %+v (%v)", oz, err)
	}
	w = kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+p.donji.ID.String()+"/kvar-uredjaja/"+oz[0].ID+"/obrisi",
		url.Values{"samo": {"1"}}, true)
	if v, txt := poruka(t, w); v != "success" {
		t.Fatalf("brisanje: %s %q", v, txt)
	}
	e, err = epSvc.Open(ctx, "P.1.1")
	if err != nil || e == nil || e.ThresholdAt == nil || !e.ThresholdAt.Equal(satKvara) {
		t.Fatalf("nakon brisanja oznake prijelaz nije vraćen: %+v (%v)", e, err)
	}

	// SetAkti koji vraća nil ne puca
	p.h.SetAkti(func() *service.AktService { return nil })
	p.h.uskladiPragObrane(ctx, p.donji)

	// kvar pri čitanju epizoda zapisuje se u dnevnik programa, a oznaka je svejedno spremljena
	p.h.SetAkti(func() *service.AktService { return akti })
	dnevnik := hvatajDnevnik(t)
	if _, err := p.baza.Exec(`ALTER TABLE defense_episodes RENAME TO nema_epizoda`); err != nil {
		t.Fatal(err)
	}
	w = kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+p.donji.ID.String()+"/kvar-uredjaja",
		url.Values{"od": {odForma}, "razlog": {"drugi kvar"}}, true)
	if v, txt := poruka(t, w); v != "success" {
		t.Fatalf("oznaka mora ostati spremljena i uz grešku usklađivanja: %s %q", v, txt)
	}
	if !strings.Contains(dnevnik.String(), "prijelaz praga nije provjeren") {
		t.Errorf("upozorenje nije upisano u dnevnik programa: %q", dnevnik.String())
	}
}
