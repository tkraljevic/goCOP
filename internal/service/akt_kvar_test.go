package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Akt kad je mjerni uređaj letve u kvaru (Odluke (23. 12. 2026.)): vrijednost
// uređaja pod ručnom oznakom kvara akt ne nudi, nepotvrđenu ne uzima sam, a
// ručno očitanje operatera uvijek vrijedi. Letva i brojevi su izmišljeni.

// lazanKvar je prepoznavanje kvara za test: kvar koji traje od od, ili
// greška.
type lazanKvar struct {
	od  time.Time
	err error
}

func (l lazanKvar) Stanje(context.Context, string) (*plato.Kvar, error) {
	if l.err != nil {
		return nil, l.err
	}
	if l.od.IsZero() {
		return nil, nil
	}
	return &plato.Kvar{Od: l.od, Do: time.Now()}, nil
}

func (lazanKvar) Izuzeta(context.Context, string) bool { return false }

// oznakeOd su ručne oznake kvara koje počinju u od i traju.
func oznakeOd(od time.Time) service.OznakeKvara {
	return func(context.Context, string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: "primjerovo", Od: od}}, nil
	}
}

// uredjaj upisuje vrijednost mjernog uređaja letve okoline.
func (o *okolinaAkta) uredjaj(t *testing.T, cm int, kad time.Time, izvor string) uuid.UUID {
	t.Helper()
	v := cm
	rd := &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: kad, LevelCm: &v, Source: izvor}
	if err := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test")).Create(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
	return rd.ID
}

func (o *okolinaAkta) zahtjev(id string) service.ZahtjevAkta {
	return service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Truncate(time.Minute).Add(-time.Hour), OcitanjeID: id}
}

// B: zadnje je vrijednost uređaja u kvaru koji je prepoznao program. Bez
// izbora (i iz obrasca otvorenog prije nadogradnje) akt je bez očitanja;
// izričit izbor nosi napomenu, a ručno očitanje ide bez nje.
func TestAktNeUzimaSamNepotvrdenoOcitanje(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now()
	kvarni := o.uredjaj(t, 390, sad.Add(-30*time.Minute), models.ReadingSourceAutomatic)
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(lazanKvar{od: sad.Add(-time.Hour)}, nil, nil))

	izbor, err := o.akti.IzborOcitanja(ctx, o.letva, 0)
	if err != nil || len(izbor) != 3 || izbor[0].ID != kvarni || izbor[0].Stanje.Dodatak() != "nije potvrđeno" || izbor[1].Stanje.Dodatak() != "" {
		t.Fatalf("izbor u B: %+v, %v", izbor, err)
	}
	if service.ZadanoOcitanje(izbor) != -1 {
		t.Error("nepotvrđeno zadnje ne smije biti unaprijed odabrano")
	}
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(""))
	if err != nil || a.VodostajCm != nil || a.VodostajNapomena != "" {
		t.Fatalf("prazan izbor u B uzeo je očitanje: %v %v %q", err, a.VodostajCm, a.VodostajNapomena)
	}
	if !strings.Contains(a.Osnova(), "na mjerodavnom vodomjeru Primjerovo") || strings.Contains(a.Osnova(), "390") {
		t.Errorf("akt bez očitanja: %q", a.Osnova())
	}
	a, err = o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(kvarni.String()))
	if err != nil || a.VodostajCm == nil || *a.VodostajCm != 390 ||
		a.VodostajNapomena != "Vodostaj u aktu nije potvrđen: mjerni uređaj je vjerojatno u kvaru." {
		t.Fatalf("izričito izabrano nepotvrđeno: %v %v %q", err, a.VodostajCm, a.VodostajNapomena)
	}
	a, err = o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(izbor[1].ID.String()))
	if err != nil || a.VodostajCm == nil || *a.VodostajCm != 320 || a.VodostajNapomena != "" {
		t.Fatalf("ručno očitanje usred kvara: %v %v %q", err, a.VodostajCm, a.VodostajNapomena)
	}
	cm := 395
	z := o.zahtjev("")
	z.RucniCm, z.RucnoKad = &cm, sad.Add(-10*time.Minute)
	if a, err = o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || *a.VodostajCm != 395 || a.VodostajNapomena != "" {
		t.Fatalf("dojavljeni vodostaj: %v %+v", err, a)
	}

	// ručno očitanje je novije od kvarnog: ono je zadano, kao i prije
	rucno := o.uredjaj(t, 400, sad.Add(-5*time.Minute), models.ReadingSourceManual)
	izbor, _ = o.akti.IzborOcitanja(ctx, o.letva, 0)
	if service.ZadanoOcitanje(izbor) != 0 || izbor[0].ID != rucno {
		t.Fatalf("zadnje ručno nije zadano: %+v", izbor)
	}
	if a, err = o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err != nil || a.VodostajCm == nil || *a.VodostajCm != 400 {
		t.Fatalf("zadnje ručno usred kvara: %v %+v", err, a)
	}
}

// Obrazac otvoren dok je uređaj bio u kvaru šalje bez_ocitanja: akt ostaje
// bez očitanja i kad je kvar u međuvremenu prošao. Bez toga polja prazan
// izbor uzima zadnje, kao i prije.
func TestAktBezOcitanjaIzObrasca(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	o.uredjaj(t, 390, time.Now().Add(-30*time.Minute), models.ReadingSourceAutomatic)
	z := o.zahtjev("")
	z.BezOcitanja = true
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || a.VodostajCm != nil {
		t.Fatalf("bez očitanja: %v %+v", err, a)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err != nil || a.VodostajCm == nil || *a.VodostajCm != 390 || a.VodostajNapomena != "" {
		t.Fatalf("bez kvara prazan izbor uzima zadnje: %v %+v", err, a)
	}
}

// A: vrijednosti uređaja pod ručnom oznakom kvara nisu na popisu i ne smiju
// se izabrati; zadano je zadnje dobro (ručno) očitanje.
func TestAktNeNudiOcitanjaPodOznakomKvara(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now()
	kvarni := o.uredjaj(t, 390, sad.Add(-30*time.Minute), models.ReadingSourceAutomatic)
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, oznakeOd(sad.Add(-time.Hour)), nil))
	izbor, err := o.akti.IzborOcitanja(ctx, o.letva, 0)
	if err != nil || len(izbor) != 2 || service.ZadanoOcitanje(izbor) != 0 || *izbor[0].LevelCm != 320 {
		t.Fatalf("izbor u A: %+v, %v", izbor, err)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err != nil || *a.VodostajCm != 320 || a.VodostajNapomena != "" {
		t.Fatalf("A uzima zadnje dobro: %v %+v", err, a)
	}
	if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(kvarni.String())); err == nil {
		t.Error("vrijednost uređaja pod oznakom kvara dala se izabrati")
	}
}

// C: kvar se ne da provjeriti. Akt nastaje kao i prije, s brojem, a nacrt
// kaže da kvar nije provjeren.
func TestAktKadSeKvarNeDaProvjeriti(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	o.uredjaj(t, 390, time.Now().Add(-30*time.Minute), models.ReadingSourceAutomatic)
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(lazanKvar{err: errors.New("arhiva se ne da pročitati")}, nil, nil))
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(""))
	if err != nil || a.VodostajCm == nil || *a.VodostajCm != 390 || a.VodostajNapomena != "Kvar mjernog uređaja nije provjeren." {
		t.Fatalf("C: %v %v %q", err, a.VodostajCm, a.VodostajNapomena)
	}
}

// Rukom upisan vodostaj ne treba popis očitanja: kad se očitanja ne daju
// pročitati, akt nastaje, a tendencija se ne računa.
func TestAktRucniVodostajBezPopisaOcitanja(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	if _, err := o.baza.Exec(`ALTER TABLE readings RENAME TO readings_skrivena`); err != nil {
		t.Fatal(err)
	}
	cm := 330
	z := o.zahtjev("")
	z.RucniCm, z.RucnoKad = &cm, time.Now().Add(-10*time.Minute)
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z)
	if err != nil || a.VodostajCm == nil || *a.VodostajCm != 330 || a.Tendencija != "" {
		t.Fatalf("rukom upisan bez popisa očitanja: %v %+v", err, a)
	}
	if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err == nil {
		t.Error("bez rukom upisanog broja greška popisa očitanja i dalje se javlja")
	}
}
