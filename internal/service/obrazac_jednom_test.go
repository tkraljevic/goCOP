package service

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

// Vodostaj crpne stanice stoji na njezinoj letvi, a ponovno poslano očitanje
// objekta svejedno se prepozna kao isto
func TestOcitanjeObjektaIzIstogObrasca(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx, oznaka := context.Background(), uuid.NewString()
	kad := time.Now().Add(-time.Hour).Truncate(time.Minute)
	novo := func(cm *int) *models.Reading {
		return &models.Reading{StructureID: o.csProbni.ID.String(), MeasuredAt: kad, LevelCm: cm, StructureState: models.StructureStateIdle, Note: "miruje"}
	}
	for i, zelimVec := range []bool{false, true} {
		if vec, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(21)), oznaka); err != nil || vec != zelimVec {
			t.Fatalf("slanje %d: %v %v", i+1, vec, err)
		}
	}
	naLetvi, err := o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()})
	if err != nil || len(naLetvi) != 1 {
		t.Fatalf("na letvi: %d %v", len(naLetvi), err)
	}
	// bez vodostaja, a iz istog obrasca
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(nil), oznaka); !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), ": 21 cm, ") {
		t.Errorf("drugi sadržaj: %v", err)
	}
	druga := uuid.NewString()
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(nil), druga); err != nil {
		t.Fatal(err)
	}
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(21)), druga); !errors.Is(err, ErrObrazacVecUpisan) || strings.Contains(err.Error(), " cm") {
		t.Errorf("upisano bez vodostaja: %v", err)
	}
	if vec, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(99999)), uuid.NewString()); err == nil || vec {
		t.Errorf("nemoguć vodostaj: %v %v", vec, err)
	}
	if got := opisOcitanja(nil); got != "" {
		t.Errorf("očitanje kojeg više nema: %q", got)
	}
}

// Nacrt je mjesto uzeo s prve poslane fotografije, a obrazac ga nema jer je
// otvoren prije toga. Ponovno poslan isti obrazac zato nije drugi tekst. Kad
// osoba na svježem obrascu mjesto ukloni, ukloni se.
func TestDopunaNacrtaMjestoSFotografije(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("savijena"))
	if err != nil {
		t.Fatal(err)
	}
	unos, foto := unosRampe("savijena, bez brave"), probneFotografije(t, "rampa.png")
	foto[0].opis.Lat, foto[0].opis.Lon = 45.25, 18.25
	otvoreno := p.UpdatedAt
	unos.Zatekao = &otvoreno
	for i, zelimVec := range []bool{false, true} {
		p, vec, err := o.prijave.SpremiIzObrasca(ctx, o.pero, p.ID, "", unos, foto...)
		if err != nil || vec != zelimVec || len(p.Slike) != 1 || p.Latitude == nil || *p.Latitude != 45.25 {
			t.Fatalf("slanje %d: vec %v, %v, %+v", i+1, vec, err, p)
		}
	}
	if p, _, err = o.prijave.SpremiIzObrasca(ctx, o.pero, p.ID, "", unos); err != nil || p.Latitude == nil {
		t.Fatalf("ponovno bez fotografije: %v, %+v", err, p)
	}
	unos.Zatekao = &p.UpdatedAt
	if p, _, err = o.prijave.SpremiIzObrasca(ctx, o.pero, p.ID, "", unos, foto...); err != nil || p.Latitude != nil || len(p.Slike) != 1 {
		t.Errorf("mjesto uklonjeno: %v, %+v", err, p)
	}
	if _, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "nema-je", "", unos); err == nil {
		t.Error("nacrt kojeg nema")
	}
	unos.Opis = ""
	if _, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, p.ID, "", unos, foto...); err == nil || !strings.Contains(err.Error(), "upiši opis") {
		t.Errorf("bez opisa: %v", err)
	}
}

// Promijenjen samo način očitanja nije isto očitanje: osoba bi inače mislila
// da je ispravak prošao. Bez načina i „ručno” isto je.
func TestOcitanjeIzIstogObrascaNaDrugiNacin(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx, oznaka, kad := t.Context(), uuid.NewString(), time.Now().Add(-time.Hour).Truncate(time.Minute)
	posalji := func(nacin string) (bool, error) {
		return o.rs.CreateJednom(ctx, o.adminOvl, &models.Reading{StationID: o.primjerovo.ID.String(), MeasuredAt: kad, LevelCm: cmP(21), Source: nacin}, oznaka)
	}
	for i, nacin := range []string{models.ReadingSourceManual, models.ReadingSourceManual, ""} {
		if vec, err := posalji(nacin); err != nil || vec != (i > 0) {
			t.Fatalf("slanje %d: %v %v", i+1, vec, err)
		}
	}
	if vec, err := posalji(models.ReadingSourceAutomatic); vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("drugi način: %v %v", vec, err)
	}
}

// Isti obrazac zna stići na dva računala prije nego što razmijene podatke, npr.
// kad rezervno preuzme adresu. Pražnjenje ima tri retka; poslije razmjene na
// oba računala stoji jednom, pa robe nema više nego što je bilo.
func TestZahvatIzIstogObrascaNaDvaRacunala(t *testing.T) {
	a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "rezervno")
	id := vrsteZaPodjelu(t, a, praznoINapunjeno())[1]
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPunjeno, Kolicina: 1000})
	posaljiSve(t, a, b)
	z := Zahvat{Vrsta: models.PrometPraznjenje, SkladisteID: a.sk.ID, VrstaID: id, Kolicina: 200, Osteceno: 30, Datum: pocetakDana(time.Now().In(models.Zagreb)), Oznaka: uuid.NewString()}
	for _, r := range []*racunalo{a, b} {
		if redci, vec, err := r.s.ProvediJednom(r.ctx, a.u, a.prava, z); err != nil || vec || len(redci) != 3 {
			t.Fatalf("%s: %d redaka, %v %v", r.ime, len(redci), vec, err)
		}
	}
	posaljiSve(t, a, b)
	posaljiSve(t, b, a)
	for _, r := range []*racunalo{a, b} {
		r.moraStajati(t, "poslije razmjene", a.sk, id, map[string]float64{models.OblikPrazno: 170, models.OblikPunjeno: 800})
		if _, vec, err := r.s.ProvediJednom(r.ctx, a.u, a.prava, z); err != nil || !vec {
			t.Errorf("%s, isti obrazac ponovno: %v %v", r.ime, vec, err)
		}
	}
}
