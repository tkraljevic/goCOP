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

// lazanKvar je prepoznavanje kvara za test: kvar koji je prepoznao
// program od od do sat poslije sada, ili greška. Kao u programu, kvar
// počinje i završava punim satom.
type lazanKvar struct {
	od  time.Time
	err error
}

func (l lazanKvar) KvaroviRazdoblja(context.Context, string, time.Time, time.Time) ([]plato.Kvar, error) {
	if l.err != nil || l.od.IsZero() {
		return nil, l.err
	}
	return []plato.Kvar{{Od: l.od.Truncate(time.Hour), Do: time.Now().Add(time.Hour).Truncate(time.Hour)}}, nil
}

func (l lazanKvar) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	kv, err := l.KvaroviRazdoblja(ctx, sifra, time.Time{}, time.Time{})
	if len(kv) == 0 {
		return nil, err
	}
	return &kv[0], err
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
	if err != nil || len(izbor.Ocitanja) != 3 || izbor.Ocitanja[0].ID != kvarni || izbor.Ocitanja[0].Stanje.Dodatak() != "nije potvrđeno" || izbor.Ocitanja[1].Stanje.Dodatak() != "" {
		t.Fatalf("izbor u B: %+v, %v", izbor, err)
	}
	if izbor.Zadano != -1 || izbor.BezZadanog.Slucaj != service.KvarNepotvrden {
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
	a, err = o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(izbor.Ocitanja[1].ID.String()))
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
	izbor, err = o.akti.IzborOcitanja(ctx, o.letva, 0)
	if err != nil || izbor.Zadano != 0 || izbor.Ocitanja[0].ID != rucno {
		t.Fatalf("zadnje ručno nije zadano: %+v, %v", izbor, err)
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
	if err != nil || len(izbor.Ocitanja) != 2 || *izbor.Ocitanja[0].LevelCm != 320 {
		t.Fatalf("izbor u A: %+v, %v", izbor, err)
	}
	// zadnje dobro očitanje zadano je samo kad je od dana akta (test u
	// prva dva sata dana ima očitanje od jučer)
	danas := izbor.Ocitanja[0].MeasuredAt.In(models.Zagreb).Format("2006-01-02") == sad.In(models.Zagreb).Format("2006-01-02")
	switch {
	case danas && izbor.Zadano != 0, !danas && (izbor.Zadano != -1 || izbor.BezZadanog.Slucaj != service.KvarOznacen):
		t.Fatalf("zadano u A: %+v", izbor)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err != nil || danas != (a.VodostajCm != nil) || a.VodostajNapomena != "" {
		t.Fatalf("A uzima zadnje dobro od danas: %v %+v", err, a)
	}
	if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(kvarni.String())); err == nil ||
		!strings.Contains(err.Error(), "mjerni uređaj je u međuvremenu označen kao pokvaren") {
		t.Errorf("vrijednost uređaja pod oznakom kvara: %v", err)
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

// Napomena uz vodostaj ostaje uz nacrt kroz spremanje, čitanje i izmjenu
// teksta, u B i u C. Uz dojavljeni vodostaj je nema.
func TestNapomenaVodostajaOstajeUzNacrt(t *testing.T) {
	ctx := context.Background()
	for _, s := range []struct {
		ime      string
		kvar     lazanKvar
		napomena string
	}{
		{"B", lazanKvar{od: time.Now().Add(-time.Hour)}, "Vodostaj u aktu nije potvrđen: mjerni uređaj je vjerojatno u kvaru."},
		{"C", lazanKvar{err: errors.New("arhiva se ne da pročitati")}, "Kvar mjernog uređaja nije provjeren."},
	} {
		o := novaOkolinaAkta(t)
		kvarni := o.uredjaj(t, 390, time.Now().Add(-30*time.Minute), models.ReadingSourceAutomatic)
		o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(s.kvar, nil, nil))
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(kvarni.String()))
		if err != nil || a.VodostajNapomena != s.napomena {
			t.Fatalf("%s: priprema %v %q", s.ime, err, a.VodostajNapomena)
		}
		if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
			t.Fatalf("%s: spremanje %v", s.ime, err)
		}
		if g, err := o.akti.Get(ctx, a.ID); err != nil || g.VodostajNapomena != s.napomena {
			t.Errorf("%s: nakon spremanja %v %+v", s.ime, err, g)
		}
		if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, a.Uvod+" Dopuna.", a.IzvanSnage, a.Zavrsno, a.Napomena); err != nil {
			t.Fatalf("%s: izmjena teksta %v", s.ime, err)
		}
		if g, err := o.akti.Get(ctx, a.ID); err != nil || g.VodostajNapomena != s.napomena {
			t.Errorf("%s: nakon izmjene teksta %v %+v", s.ime, err, g)
		}
		cm := 395
		z := o.zahtjev("")
		z.RucniCm, z.RucnoKad = &cm, time.Now().Add(-10*time.Minute)
		if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || a.VodostajNapomena != "" {
			t.Errorf("%s: dojavljeni vodostaj %v %q", s.ime, err, a.VodostajNapomena)
		}
	}
}

// Tendencija akta ne računa s vrijednostima uređaja koji je vjerojatno u
// kvaru: zaglavljeni uređaj pokazuje 390, a zadnje dobro očitanje je 320.
// I uz dojavljeni vodostaj i uz izabrano ručno očitanje poslije kvara
// tendencija je prema 320, pa je porast, a ne opadanje.
func TestTendencijaAktaBezVrijednostiUredjajaUKvaru(t *testing.T) {
	ctx := context.Background()
	sad := time.Now()
	o := novaOkolinaAkta(t)
	o.uredjaj(t, 390, sad.Add(-50*time.Minute), models.ReadingSourceAutomatic)
	o.uredjaj(t, 390, sad.Add(-40*time.Minute), models.ReadingSourceAutomatic)
	rucno := o.uredjaj(t, 330, sad.Add(-20*time.Minute), models.ReadingSourceManual)
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(lazanKvar{od: sad.Add(-time.Hour)}, nil, nil))

	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(rucno.String()))
	if err != nil || *a.VodostajCm != 330 || a.Tendencija != models.TendencijaPorast {
		t.Errorf("ručno očitanje poslije kvara: %v %+v", err, a)
	}
	cm := 335
	z := o.zahtjev("")
	z.RucniCm, z.RucnoKad = &cm, sad.Add(-30*time.Minute)
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || a.Tendencija != models.TendencijaPorast {
		t.Errorf("dojavljeni vodostaj: %v %+v", err, a)
	}
}

// Vodočuvar dvaput rukom upiše vodostaj, a uređaj cijelo vrijeme javlja
// 120 cm, pa vrijednosti uređaja čekaju ručno očitanje (stanje iz baze).
// Zadnje je ručno očitanje i akt ga uzima bez izbora i bez napomene, jer
// se ručni upis ne ograđuje.
func TestAktUzimaRucnoDokUredjajCekaRucno(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	if _, err := o.baza.Exec(`UPDATE stations SET javni_uvoz = 1, javni_url = 'https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1' WHERE id = ?`, o.letva.ID.String()); err != nil {
		t.Fatal(err)
	}
	ocitanja := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test"))
	sat := time.Now().Truncate(time.Hour)
	for h := -6; h <= -1; h++ {
		v := 120
		if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: sat.Add(time.Duration(h) * time.Hour),
			LevelCm: &v, Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}); err != nil {
			t.Fatal(err)
		}
	}
	o.uredjaj(t, 390, sat.Add(-3*time.Hour+10*time.Minute), models.ReadingSourceManual)
	zadnje := o.uredjaj(t, 398, sat.Add(-time.Hour+10*time.Minute), models.ReadingSourceManual)
	if c, err := ocitanja.CekanjeRucnog(ctx, o.letva.Code, time.Now()); err != nil || !c.Ceka() {
		t.Fatalf("uređaj ne čeka ručno očitanje (%+v, %v); test ne bi ništa dokazao", c, err)
	}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, nil, ocitanja))
	izbor, err := o.akti.IzborOcitanja(ctx, o.letva, 0)
	if err != nil || len(izbor.Ocitanja) == 0 || izbor.Ocitanja[0].ID != zadnje || izbor.Zadano != 0 || izbor.BezZadanog.Slucaj != service.BezKvara {
		t.Fatalf("izbor: zadano %d, bez zadanog %+v, %v", izbor.Zadano, izbor.BezZadanog, err)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err != nil || a.VodostajCm == nil || *a.VodostajCm != 398 || a.VodostajNapomena != "" {
		t.Fatalf("akt: %v %+v", err, a)
	}
}

// Duga oznaka kvara: pod njom je više od 200 vrijednosti uređaja, više nego
// što stane na jednu stranicu izbora. Akt mora potražiti dalje unatrag i
// ponuditi dva dobra (ručna) očitanja prije oznake, a ne reći da letva nema
// očitanja.
func TestAktNalaziDobraOcitanjaIzaDugeOznake(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now()
	pocetak := sad.Add(-110 * time.Minute)
	for i := range 250 {
		o.uredjaj(t, 390, pocetak.Add(time.Duration(i)*20*time.Second), models.ReadingSourceAutomatic)
	}
	// oznaka počinje punim satom, kao u programu
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, oznakeOd(pocetak.Truncate(time.Hour)), nil))
	izbor, err := o.akti.IzborOcitanja(ctx, o.letva, 0)
	if err != nil || len(izbor.Ocitanja) != 2 || *izbor.Ocitanja[0].LevelCm != 320 || *izbor.Ocitanja[1].LevelCm != 310 {
		t.Fatalf("izbor iza duge oznake: %d očitanja %+v, %v", len(izbor.Ocitanja), izbor.Ocitanja, err)
	}
}

// kvarRazdoblja je kvar koji je program prepoznao, a vidi ga samo tko čita
// razdoblje u kojem je bio, kao u programu (plato.Procjenitelj).
type kvarRazdoblja struct {
	lazanKvar
	kvar   plato.Kvar
	citano *int
}

func (k kvarRazdoblja) KvaroviRazdoblja(_ context.Context, _ string, od, do time.Time) ([]plato.Kvar, error) {
	*k.citano++
	if k.kvar.Do.Before(od.Add(-plato.ProzorStanja)) || k.kvar.Od.After(do) {
		return nil, nil
	}
	return []plato.Kvar{k.kvar}, nil
}

// Očitanje prije duge oznake kvara koje je bilo u kvaru koji je prepoznao
// program nije potvrđeno, iako stiže tek s nastavkom popisa unatrag. Stanje
// kvara se za stranicu koja je cijela pod oznakom ne čita ponovno.
func TestAktIzaDugeOznakeZnaIPrepoznatiKvar(t *testing.T) {
	o := novaOkolinaAkta(t)
	sat := time.Now().Truncate(time.Hour)
	const dan = 24 * time.Hour
	for h := 1; h <= 13; h++ { // uz dva ručna točno tri stranice po 5
		o.uredjaj(t, 850, sat.Add(-2*dan-time.Duration(h)*time.Hour), models.ReadingSourceAutomatic)
	}
	uKvaru := o.uredjaj(t, 790, sat.Add(-21*dan), models.ReadingSourceAutomatic)
	dobro := o.uredjaj(t, 300, sat.Add(-22*dan), models.ReadingSourceAutomatic)
	citano := 0
	mjerila := kvarRazdoblja{kvar: plato.Kvar{Od: sat.Add(-21*dan - 2*time.Hour), Do: sat.Add(-21*dan + 2*time.Hour)}, citano: &citano}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(mjerila, oznakeOd(sat.Add(-20*dan)), nil))
	izbor, err := o.akti.IzborOcitanja(context.Background(), o.letva, 5)
	if err != nil || len(izbor.Ocitanja) != 4 || izbor.Ocitanja[2].ID != uKvaru || izbor.Ocitanja[3].ID != dobro {
		t.Fatalf("izbor: %+v, %v", izbor.Ocitanja, err)
	}
	if s := izbor.Ocitanja[2].Stanje; s.Slucaj != service.KvarNepotvrden {
		t.Errorf("očitanje iz prepoznatog kvara: %+v, želim nepotvrđeno", s)
	}
	if s := izbor.Ocitanja[3].Stanje; s.Slucaj != service.BezKvara {
		t.Errorf("dobro očitanje prije kvara: %+v", s)
	}
	if citano != 2 {
		t.Errorf("stanje kvara čitano %d puta, želim za prvu stranicu i za onu s očitanjima izvan oznake", citano)
	}
}

// Kad se očitanja prije oznake kvara ne daju pročitati, akt se ne sastavlja
// kao da letva dobrih očitanja nema, nego javi grešku. Dojavljen vodostaj i
// tada ulazi u akt.
func TestAktKadSeStarijaOcitanjaNeDajuProcitati(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now()
	o.uredjaj(t, 390, sad.Add(-30*time.Minute), models.ReadingSourceAutomatic)
	oznake := func(ctx context.Context, letva string) ([]models.KvarUredjaja, error) {
		// popis je pročitan, a prije nastavka unatrag baza prestane raditi
		if _, err := o.baza.Exec(`ALTER TABLE readings RENAME TO nema_readings`); err != nil {
			t.Error(err)
		}
		return oznakeOd(sad.Add(-time.Hour))(ctx, letva)
	}
	vrati := func() {
		t.Helper()
		if _, err := o.baza.Exec(`ALTER TABLE nema_readings RENAME TO readings`); err != nil {
			t.Fatal(err)
		}
	}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, oznake, nil))
	if izbor, err := o.akti.IzborOcitanja(ctx, o.letva, 0); err == nil || izbor.Zadano != -1 {
		t.Errorf("izbor bez starijih očitanja: %+v, %v", izbor, err)
	}
	vrati()
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev("")); err == nil {
		t.Errorf("akt bez starijih očitanja: %+v", a)
	}
	vrati()
	cm := 395
	z := o.zahtjev("")
	z.RucniCm, z.RucnoKad = &cm, sad.Add(-10*time.Minute)
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || a.VodostajCm == nil || *a.VodostajCm != 395 {
		t.Errorf("dojavljen vodostaj: %+v, %v", a, err)
	}
}
