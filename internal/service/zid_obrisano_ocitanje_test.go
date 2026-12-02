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
	"gocop/internal/repository"
)

// Očitanje iznad praga koje je poslije obrisano ostaje na zidu precrtano, a
// uz njega piše kad je obrisano i tko ga je obrisao (Odluke (14. 10.
// 2026.)). Dosad je redak ostajao kao da očitanje vrijedi. Očitanje obrisano
// pa vraćeno nije precrtano, a obrisano očitanje ispod praga ni nije na
// zidu. Izmišljena letva Primjerovo i osobe Ana Anić i Ivo Ivić.
func TestObrisanoOcitanjeNaZiduPrecrtano(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-obrisano.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	ctx := context.Background()
	users := repository.NewUserRepository(baza, rec)
	osoba := func(ime string) *models.UserPermissions {
		u := &models.User{ID: uuid.New(), Username: strings.ToLower(strings.Fields(ime)[0]), FullName: ime, IsActive: true}
		if err := users.CreateUser(u, nil); err != nil {
			t.Fatal(err)
		}
		return &models.UserPermissions{User: *u, IsGlobalAdmin: true}
	}
	ana, ivo := osoba("Ana Anić"), osoba("Ivo Ivić")
	stations := repository.NewStationRepository(baza, rec)
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo"}
	st.Prep, st.Regular, st.Emergency, st.State = pragCm(300), pragCm(500), pragCm(650), pragCm(800)
	if err := stations.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	readings := repository.NewReadingRepository(baza, rec)
	ocitanja := NewReadingService(readings, stations, nil, nil, nil)
	kad := time.Now().Add(-3 * time.Hour)
	upisi := func(cm int, sat int) *models.Reading {
		t.Helper()
		rd := &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.Add(time.Duration(sat) * time.Minute), LevelCm: &cm,
			Source: models.ReadingSourceManual, UserID: ana.User.ID.String()}
		if err := readings.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		return rd
	}
	obrisi := func(rd *models.Reading) {
		t.Helper()
		if _, err := ocitanja.Delete(ctx, ivo, rd.ID); err != nil {
			t.Fatal(err)
		}
	}
	upisi(520, 0) // vrijedi
	obrisano := upisi(530, 10)
	vraceno := upisi(540, 20)
	nisko := upisi(100, 30)
	obrisi(obrisano)
	obrisi(vraceno)
	obrisi(nisko)
	vraceno.ObrisaoID = ""
	if err := readings.Create(ctx, vraceno); err != nil {
		t.Fatal(err)
	}

	zid := NewZidService(rec, nil, nil, nil, users, stations, nil)
	dog, _, err := zid.Zadnji(ctx, ana, FiltarZida{Modul: ModulOcitanja, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	po := map[string]Dogadjaj{}
	for _, d := range dog {
		po[strings.Fields(d.Tekst)[1]] = d
	}
	if len(dog) != 3 {
		t.Fatalf("na zidu %d redaka, očekivana 3 (bez očitanja ispod praga i bez retka brisanja): %+v", len(dog), dog)
	}
	for _, cm := range []string{"+520", "+540"} {
		if d := po[cm]; d.Ponisteno != nil {
			t.Errorf("%s cm: precrtano %+v, a očitanje vrijedi", cm, *d.Ponisteno)
		}
	}
	d := po["+530"]
	if d.Ponisteno == nil {
		t.Fatalf("obrisano očitanje nije precrtano: %+v", d)
	}
	if d.Tko != "Ana Anić" || d.Ponisteno.Tko != "Ivo Ivić" || d.Ponisteno.Sto != "Očitanje obrisano" {
		t.Errorf("redak %q, brisanje %+v; očekivano upisala Ana Anić, obrisao Ivo Ivić", d.Tko, *d.Ponisteno)
	}
	if time.Since(d.Ponisteno.Kad) > time.Minute || !d.Ponisteno.Kad.After(d.Kad) {
		t.Errorf("vrijeme brisanja %v, upisano %v", d.Ponisteno.Kad, d.Kad)
	}
	kadB := d.Ponisteno.Kad.In(models.Zagreb)
	if want := "Očitanje obrisano " + kadB.Format("2. 1.") + " u " + kadB.Format("15:04") + " · Ivo Ivić"; d.Ponisteno.Redak() != want {
		t.Errorf("redak brisanja %q, očekivano %q", d.Ponisteno.Redak(), want)
	}
	if want := kadB.Format("02.01.2006. 15:04") + " · Ivo Ivić"; d.Ponisteno.Izvoz() != want {
		t.Errorf("izvoz brisanja %q, očekivano %q", d.Ponisteno.Izvoz(), want)
	}
}

// Spomenik koji ne nosi tko je brisao (stariji program, brisanje bez
// osobe) daje samo kad; opis bez ucitajBrisanjaOcitanja čita knjigu sam, a
// obrisano očitanje u izvanrednoj obrani više nije istaknuto
func TestObrisanoOcitanjeBezOsobe(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-obrisano-bez-osobe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	p := probaOpisa{rec: ledger.New(baza, "test")}
	ctx := context.Background()
	rd := models.Reading{ID: uuid.New(), StationID: idUzvodne.String(), LevelCm: pint(700), MeasuredAt: kadVerzijeZida}
	nova, err := p.rec.Record(ctx, baza, repository.EntityReadings, rd.ID.String(), rd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.rec.Archive(ctx, baza, repository.EntityReadings, rd.ID.String(), rd); err != nil {
		t.Fatal(err)
	}
	verzije, err := p.rec.Verzije(ctx, []string{nova})
	if err != nil || len(verzije) != 1 {
		t.Fatal(err, verzije)
	}
	d, ok := p.opisivac().opisi(verzije[0])
	if !ok || d.Ponisteno == nil {
		t.Fatalf("obrisano očitanje: %v %+v", ok, d)
	}
	if d.Vazno || d.Ponisteno.Tko != "" || !strings.HasPrefix(d.Ponisteno.Redak(), "Očitanje obrisano ") || strings.Contains(d.Ponisteno.Redak(), "·") {
		t.Errorf("važno %v, brisanje %+v, redak %q", d.Vazno, *d.Ponisteno, d.Ponisteno.Redak())
	}
}
