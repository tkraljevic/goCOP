package pomocnik

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Očitanje iznad praga koje je poslije obrisano (npr. kvar mjernog uređaja
// utvrđen provjerom) list_events vraća s deleted: što, kad i tko, kao
// precrtan redak na stranici Događanja. Očitanje koje vrijedi ostaje kao i
// prije, bez deleted. Tko vidi Događanja, isti je kao i dosad. Izmišljena
// letva Ravnica i osobe Marko Markić i Ivo Ivić.
func TestListEventsObrisanoOcitanje(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	ctx := context.Background()
	ljudi := repositoryKorisnika(o)
	osoba := func(korisnicko, ime string) *models.User {
		t.Helper()
		u := &models.User{ID: uuid.New(), Username: korisnicko, FullName: ime, IsActive: true}
		if err := ljudi.CreateUser(u, nil); err != nil {
			t.Fatal(err)
		}
		return u
	}
	marko, ivo := osoba("mmarkic", "Marko Markić"), osoba("iivic", "Ivo Ivić")
	citanja := repository.NewReadingRepository(o.baza, o.knjiga)
	upisi := func(cm int) *models.Reading {
		t.Helper()
		r := &models.Reading{ID: uuid.New(), StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour),
			LevelCm: new(cm), Source: models.ReadingSourceManual, UserID: marko.ID.String()}
		if err := citanja.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	upisi(350) // pripremno stanje, vrijedi
	kvar := upisi(430)
	prije := time.Now()
	if _, err := o.ocitanja.Delete(ctx, &models.UserPermissions{User: *ivo, IsGlobalAdmin: true}, kvar.ID); err != nil {
		t.Fatal(err)
	}

	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())
	odg := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{"module":"ocitanja"}`)
	po := map[string]DogadjajJa{}
	for _, d := range odg.Events {
		if d.Title == "Očitanje iznad praga" {
			po[strings.Fields(d.Text)[1]] = d
		}
		if d.Deleted != nil && !strings.Contains(d.Text, "+430") {
			t.Errorf("redak koji vrijedi ima deleted: %+v, %+v", d, *d.Deleted)
		}
	}
	if d, ima := po["+350"]; !ima || d.Who != "Marko Markić" {
		t.Errorf("očitanje koje vrijedi: %v %+v", ima, d)
	}
	d := po["+430"]
	if d.Deleted == nil {
		t.Fatalf("obrisano očitanje bez deleted: %+v", d)
	}
	if d.Who != "Marko Markić" || d.Important || d.Deleted.What != "Očitanje obrisano" || d.Deleted.Who != "Ivo Ivić" {
		t.Errorf("obrisano očitanje: %+v, brisanje %+v", d, *d.Deleted)
	}
	if d.Deleted.At.Before(prije.Add(-time.Second)) || time.Since(d.Deleted.At) > time.Minute || d.Deleted.At.Location() != models.Zagreb {
		t.Errorf("vrijeme brisanja %v", d.Deleted.At)
	}
	js, err := pozoviJSON(t, s, k, "list_events", `{"module":"ocitanja"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(js, `"deleted":{"what":"Očitanje obrisano","at":`) != 1 || !strings.Contains(js, `"who":"Ivo Ivić"}`) {
		t.Errorf("odgovor %s", js)
	}

	// prava kao i dosad: rukovoditelj drugog sektora ne vidi retke sektora P,
	// a vodočuvar ne vidi Događanja
	drugi := korisnik("drugi", false, models.Duty{ID: uuid.New(), Title: "Rukovoditelj područja 99", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: tekstPtr("Q"), AreaID: brojPtr(99), IsActive: true, IsPrimary: true})
	if odg := pozovi[OdgovorDogadjanja](t, s, drugi, "list_events", `{"module":"ocitanja"}`); odg.Total != 0 {
		t.Errorf("drugi sektor vidi očitanja: %+v", odg.Events)
	}
	if _, err := s.Pozovi(ctx, korisnik("vodocuvar", false, vodocuvar()), "list_events", nil, "proba"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("vodočuvar pozvao list_events: %v", err)
	}
}

func TestPonistenjeJa(t *testing.T) {
	if ponistenjeJa(nil) != nil {
		t.Error("zapis koji vrijedi ima brisanje")
	}
}
