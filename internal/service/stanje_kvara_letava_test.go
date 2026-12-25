package service

import (
	"context"
	"errors"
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

// Stadij letve uz kvar mjernog uređaja na popisima i zidu (Odluke
// (23. 12. 2026.)). Letve i brojke su izmišljene.

// sporaMjerila odgovaraju tek nakon zadanog čekanja.
type sporaMjerila struct{ cekaj time.Duration }

func (m sporaMjerila) Stanje(ctx context.Context, _ string) (*plato.Kvar, error) {
	select {
	case <-time.After(m.cekaj):
	case <-ctx.Done():
	}
	return nil, nil
}

func (sporaMjerila) KvaroviRazdoblja(context.Context, string, time.Time, time.Time) ([]plato.Kvar, error) {
	return nil, nil
}

func (sporaMjerila) Izuzeta(context.Context, string) bool { return false }

// Uvjet 2: kad čitanje stanja uređaja potraje, popis se svejedno složi u
// roku, a letve bez stanja su slučaj C.
func TestUredjajiURoku(t *testing.T) {
	stari := RokUredjaja
	RokUredjaja = 50 * time.Millisecond
	t.Cleanup(func() { RokUredjaja = stari })
	p := NovaProvjeraKvara(sporaMjerila{cekaj: 2 * time.Second}, nil, nil)
	pocetak := time.Now()
	u := p.UredjajiRazdoblja(context.Background(), []string{"ravnica", "brdo"})
	if d := time.Since(pocetak); d > time.Second {
		t.Fatalf("čitanje je čekalo %v", d)
	}
	o := uredjaja(412, time.Now())
	for _, s := range []string{"ravnica", "brdo"} {
		if st := KvarIz(nil, false, u[s]).Za(o); st.Slucaj != KvarNeprovjeren {
			t.Errorf("%s: %+v", s, st)
		}
	}
	// stanje koje stigne na vrijeme vrijedi
	brza := NovaProvjeraKvara(sporaMjerila{}, nil, nil)
	if st := KvarIz(nil, false, brza.UredjajiRazdoblja(context.Background(), []string{"ravnica"})["ravnica"]).Za(o); st.Slucaj != BezKvara {
		t.Errorf("brzo stanje: %+v", st)
	}
}

// Zid: vrijednost uređaja pod ručnom oznakom kvara ne javlja se kao
// očitanje iznad praga, a u B i C iza stadija stoji dodatak. Ručno
// očitanje usred kvara javlja se kao i prije.
func TestZidUzKvarMjernogUredjaja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stations := repository.NewStationRepository(baza, rec)
	readings := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "ravnica", Name: "Ravnica"}
	st.Prep, st.Regular, st.Emergency, st.State = pragCm(300), pragCm(500), pragCm(650), pragCm(800)
	if err := stations.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	sat := time.Now().Truncate(time.Hour)
	for _, o := range []models.Reading{
		{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-2 * time.Hour), Source: models.ReadingSourceManual},
		{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-time.Hour), Source: models.ReadingSourceAutomatic},
	} {
		v := 520 // redovna obrana
		o.LevelCm = &v
		if err := readings.Create(ctx, &o); err != nil {
			t.Fatal(err)
		}
	}
	oznake := repository.NewKvarUredjajaRepository(baza, rec)
	mjerila := &probnaMjerila{}
	zid := NewZidService(rec, nil, repository.NewSectionRepository(baza, rec), nil, repository.NewUserRepository(baza, rec), stations, nil)
	zid.SetProvjeraKvara(NovaProvjeraKvara(mjerila, oznake.ZaLetvu, nil).UzPopise(oznake.PoLetvama, readings))
	tekstovi := func() string {
		t.Helper()
		dog, _, err := zid.Zadnji(ctx, &models.UserPermissions{IsGlobalAdmin: true}, FiltarZida{Modul: ModulOcitanja, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range dog {
			out = append(out, d.Tekst)
		}
		return strings.Join(out, " | ")
	}
	bez := tekstovi()
	if strings.Count(bez, "Redovna obrana ·") != 2 || strings.Contains(bez, "nije") {
		t.Fatalf("bez kvara: %q", bez)
	}
	mjerila.kvar = &plato.Kvar{Vrsta: plato.Zaglavljen, Od: sat.Add(-90 * time.Minute), Do: sat, Cm: 520, Traje: true}
	if b := tekstovi(); !strings.Contains(b, "obrana · nije potvrđeno") || strings.Count(b, "Redovna obrana ·") != 2 {
		t.Errorf("B: %q", b)
	}
	mjerila.kvar, mjerila.err = nil, errors.New("arhiva je zaključana")
	if c := tekstovi(); strings.Count(c, "nije provjereno") != 1 {
		t.Errorf("C: samo očitanje uređaja je neprovjereno, a ručno nije: %q", c)
	}
	mjerila.err = nil
	if err := oznake.Oznaci(ctx, &models.KvarUredjaja{Letva: "ravnica", Od: sat.Add(-90 * time.Minute), Oznacio: "Ana Anić", Razlog: "stoji"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if a := tekstovi(); strings.Count(a, "Redovna obrana") != 1 || strings.Contains(a, "nije") {
		t.Errorf("A: na zidu ostaje samo ručno očitanje: %q", a)
	}
}

// Zid čeka stanje uređaja najviše jedan zajednički rok za sve letve, a ne
// po jedan za svaku: s pet letava iznad praga i uređajima koji ne
// odgovaraju Događanja se slože u otprilike jednom roku i svaki redak ima
// „nije provjereno”.
func TestZidJedanRokZaSveLetve(t *testing.T) {
	stari := RokUredjaja
	RokUredjaja = 150 * time.Millisecond
	t.Cleanup(func() { RokUredjaja = stari })
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-rok.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stations := repository.NewStationRepository(baza, rec)
	readings := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	sat := time.Now().Truncate(time.Hour)
	for i := range 5 {
		st := &models.Station{ID: uuid.New(), Code: "ravnica-" + string(rune('a'+i)), Name: "Ravnica " + string(rune('A'+i))}
		st.Prep, st.Regular, st.Emergency, st.State = pragCm(300), pragCm(500), pragCm(650), pragCm(800)
		if err := stations.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		v := 520
		if err := readings.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-time.Hour),
			LevelCm: &v, Source: models.ReadingSourceAutomatic}); err != nil {
			t.Fatal(err)
		}
	}
	oznake := repository.NewKvarUredjajaRepository(baza, rec)
	zid := NewZidService(rec, nil, repository.NewSectionRepository(baza, rec), nil, repository.NewUserRepository(baza, rec), stations, nil)
	zid.SetProvjeraKvara(NovaProvjeraKvara(sporaMjerila{cekaj: 5 * time.Second}, oznake.ZaLetvu, nil).UzPopise(oznake.PoLetvama, readings))
	pocetak := time.Now()
	dog, _, err := zid.Zadnji(ctx, &models.UserPermissions{IsGlobalAdmin: true}, FiltarZida{Modul: ModulOcitanja, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(pocetak); d > 3*RokUredjaja {
		t.Errorf("Događanja su čekala %v, a rok je %v", d, RokUredjaja)
	}
	n := 0
	for _, d := range dog {
		if strings.Contains(d.Tekst, "Redovna obrana · nije provjereno") {
			n++
		}
	}
	if n != 5 {
		t.Errorf("%d od 5 redaka ima „nije provjereno”", n)
	}
}
