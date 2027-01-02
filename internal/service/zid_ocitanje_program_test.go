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

// Važeći spomenik brisanja očitanja ispod novijeg automatskog upisa programa
// ne smije se dati obrisati iz Događanja, kako se obrisano očitanje ne bi
// vratilo pri ponovnom pokretanju.
func TestZidNeBriseVazeciSpomenikOcitanja(t *testing.T) {
	z := noviZidPrijava(t)
	ana := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: true}}
	drugi := ledger.New(z.baza, "drugi-cvor")
	kad := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	kanal := ledger.ChannelFor(ledger.ChannelReadings, 34, 2026)
	l, n := 300, 258
	id := uuid.New()
	rd := models.Reading{ID: id, StationID: uuid.NewString(), MeasuredAt: kad, LevelCm: &l, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad, UpdatedAt: kad}
	upisi := func(r *ledger.Recorder, brisanje bool, x models.Reading) string {
		t.Helper()
		f := r.RecordIn
		if brisanje {
			f = r.ArchiveIn
		}
		v, err := f(z.ctx, z.baza, kanal, repository.EntityReadings, x.ID.String(), x)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
		return v
	}
	upisi(z.rec, false, rd)
	spomenik := upisi(z.rec, true, rd)
	pr := rd
	pr.LevelCm, pr.SirovoCm, pr.UpdatedAt = &n, &l, kad.Add(time.Hour)
	pr.Program = &models.UpisPrograma{Kad: pr.UpdatedAt}
	upisi(drugi, false, pr)
	drugo := rd
	drugo.ID = uuid.New()
	upisi(z.rec, false, drugo) // spomenik nije zadnji upis računala u kanalu
	ima := func() (k int) {
		vs, err := z.rec.Verzije(z.ctx, []string{spomenik})
		if err != nil {
			t.Fatal(err)
		}
		return len(vs)
	}
	err := z.zid.ObrisiDogadjaj(z.ctx, ana, spomenik)
	t.Logf("brisanje spomenika iz Događanja: %v; spomenik u knjizi: %d", err, ima())
	if err == nil {
		t.Errorf("brisanje važećeg spomenika moralo je biti odbijeno")
	}
	if _, err := repository.ObnoviPovrsinu(z.ctx, z.baza, z.rec); err != nil {
		t.Fatal(err)
	}
	var k int
	if err := z.baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE id = ?`, id.String()).Scan(&k); err != nil {
		t.Fatal(err)
	}
	if k != 0 {
		t.Errorf("obrisano očitanje vratilo se na površinu poslije ponovnog pokretanja")
	}
}

// Obrisano preuzeto očitanje iza kojeg stoji upis programa koji za brisanje
// nije znao mora u Događanjima ostati precrtano (i više nije važno).
func TestZidPrecrtanoObrisanoOcitanjeIzaPrograma(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-obrisano.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = baza.Close() }()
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
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", UserID: ana.User.ID.String()}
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
	zid := NewZidService(rec, nil, nil, nil, users, stations, nil)
	for _, program := range []bool{false, true} {
		rd := upisi(530, 10)
		obrisi(rd)
		if program {
			pr, n, s := *rd, 515, 530
			pr.LevelCm, pr.SirovoCm, pr.UpdatedAt = &n, &s, time.Now().UTC()
			pr.Program = &models.UpisPrograma{Kad: pr.UpdatedAt}
			if _, err := ledger.New(baza, "drugi").RecordIn(ctx, baza, "", repository.EntityReadings, rd.ID.String(), pr); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repository.ObnoviPovrsinu(ctx, baza, rec); err != nil {
			t.Fatal(err)
		}
		var k int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE id = ?`, rd.ID.String()).Scan(&k); err != nil {
			t.Fatal(err)
		}
		dog, _, err := zid.Zadnji(ctx, ana, FiltarZida{Modul: ModulOcitanja, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("program iznad brisanja %v: na površini %d, redaka %d, precrtano %v, važno %v", program, k, len(dog), dog[0].Ponisteno != nil, dog[0].Vazno)
		if dog[0].Ponisteno == nil {
			t.Errorf("obrisano očitanje u Događanjima stoji kao da vrijedi")
		}
	}
}
