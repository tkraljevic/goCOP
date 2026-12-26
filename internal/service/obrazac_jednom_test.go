package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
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

// Sati rada četvrtog agregata dio su onoga što osoba upisuje: isti obrazac
// poslan ponovno prepozna se kao isti, i kad je u sredini prazno mjesto, a
// promijenjen četvrti agregat javi se kao druga vrijednost
func TestSatiCetvrtogAgregataIzIstogObrasca(t *testing.T) {
	o := novaOkolinaCitanja(t)
	oznaka, kad := uuid.NewString(), time.Now().Add(-time.Hour).Truncate(time.Minute)
	posalji := func(sati ...*int) (bool, error) {
		rd := &models.Reading{StructureID: o.csProbni.ID.String(), MeasuredAt: kad, StructureState: models.StructureStateIdle}
		rd.PostaviSateAgregata(sati)
		return o.rs.CreateJednom(t.Context(), o.adminOvl, rd, oznaka)
	}
	for i, zelimVec := range []bool{false, true} {
		if vec, err := posalji(cmP(2), nil, nil, nil, cmP(6)); err != nil || vec != zelimVec {
			t.Fatalf("slanje %d: %v %v", i+1, vec, err)
		}
	}
	if vec, err := posalji(cmP(2), nil, nil, cmP(4), cmP(6)); vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("dodan četvrti agregat: %v %v", vec, err)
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
	// obrazac otvoren prije nadogradnje nema oznaku: svako slanje je novo očitanje
	oznaka = ""
	for range 2 {
		if vec, err := posalji(models.ReadingSourceManual); err != nil || vec {
			t.Errorf("bez oznake: %v %v", vec, err)
		}
	}
	if svi, err := o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()}); err != nil || len(svi) != 3 {
		t.Errorf("očitanja: %d %v", len(svi), err)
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

// Zahvat iz istog obrasca u knjigu ide jednom; promijenjen se ne upiše šutke, a
// bez oznake (obrazac otvoren prije nadogradnje) svako je slanje novi zahvat
func TestZahvatIzObrascaJednom(t *testing.T) {
	r := novoRacunalo(t, "ured")
	z := Zahvat{Vrsta: models.PrometPrimka, SkladisteID: r.sk.ID, VrstaID: "lopata", Kolicina: 40, Datum: pocetakDana(time.Now().In(models.Zagreb)), Oznaka: uuid.NewString()}
	posalji := func(z Zahvat) ([]models.Promet, bool, error) { return r.s.ProvediJednom(r.ctx, r.u, r.prava, z) }
	prvi, vec, err := posalji(z)
	if err != nil || vec || len(prvi) != 1 {
		t.Fatalf("prvo slanje: %v %v %v", prvi, vec, err)
	}
	if opet, vec, err := posalji(z); err != nil || !vec || len(opet) != 1 || opet[0].ID != prvi[0].ID {
		t.Errorf("isto ponovno: %v %v %v", opet, vec, err)
	}
	drugi := z
	drugi.Kolicina = 55
	if redci, _, err := posalji(drugi); redci != nil || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "već upisan: Primka, 40 kom.") {
		t.Errorf("druga količina iz istog obrasca: %v %v", redci, err)
	}
	r.moraStajati(t, "poslije tri slanja", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 40})
	z.Oznaka = ""
	for range 2 {
		if _, vec, err := posalji(z); err != nil || vec {
			t.Errorf("bez oznake: %v %v", vec, err)
		}
	}
	r.moraStajati(t, "dvije primke bez oznake", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 120})
}

// Otpis svega poslan u isti čas više puta: jedan se upiše, a ostali ne dobiju
// poruku da robe nema, nego da je već upisano. Kad robe stvarno nema, dobiju je.
func TestOtpisIzObrascaIstodobno(t *testing.T) {
	r := novoRacunalo(t, "ured")
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 40})
	z := Zahvat{Vrsta: models.PrometOtpis, SkladisteID: r.sk.ID, VrstaID: "lopata", Kolicina: 40, Datum: pocetakDana(time.Now().In(models.Zagreb)), Oznaka: uuid.NewString()}
	if n := uIstiCas(t, func() (bool, error) { _, vec, err := r.s.ProvediJednom(r.ctx, r.u, r.prava, z); return vec, err }); n != 1 {
		t.Errorf("otpis upisan %d puta", n)
	}
	r.moraStajati(t, "poslije otpisa", r.sk, "lopata", map[string]float64{})
	z.Oznaka = uuid.NewString()
	if redci, vec, err := r.s.ProvediJednom(r.ctx, r.u, r.prava, z); redci != nil || vec || err == nil || !strings.Contains(err.Error(), "stoji 0 kom") {
		t.Errorf("otpis bez zalihe: %v %v %v", redci, vec, err)
	}
	r.baza.Close()
	if _, vec, err := r.s.ProvediJednom(r.ctx, r.u, r.prava, z); err == nil || vec || errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("baza ne odgovara: %v %v", vec, err)
	}
}

// uIstiCas šalje isto osam puta u isti čas i vrati koliko ih nije bilo „već upisano”
func uIstiCas(t *testing.T, posalji func() (vec bool, err error)) (upisano int) {
	t.Helper()
	var novih atomic.Int32
	var svi sync.WaitGroup
	for range 8 {
		svi.Go(func() {
			vec, err := posalji()
			if err != nil {
				t.Errorf("istodobno slanje: %v", err)
			} else if !vec {
				novih.Add(1)
			}
		})
	}
	svi.Wait()
	return int(novih.Load())
}

// Nova prijava iz istog obrasca sprema se jednom i dopuni samo novim
// fotografijama. Drugi tekst iz istog obrasca se ne spremi šutke.
func TestNovaPrijavaIzIstogObrasca(t *testing.T) {
	ctx, o, oznaka := t.Context(), novaOkolinaPrijava(t), uuid.NewString()
	unos, foto := unosRampe("savijena"), probneFotografije(t, "rampa.png")
	foto[0].opis.Lat, foto[0].opis.Lon = 45.25, 18.25
	druga := foto[0]
	druga.opis.Otisak = "druga-fotografija"
	var id string
	for i, sl := range []struct {
		slike []NovaFotografija
		vec   bool
		ukup  int
	}{{foto, false, 1}, {foto, true, 1}, {nil, true, 1}, {[]NovaFotografija{foto[0], druga}, false, 2}, {[]NovaFotografija{druga}, true, 2}} {
		p, vec, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos, sl.slike...)
		if err != nil || vec != sl.vec || len(p.Slike) != sl.ukup || i > 0 && p.ID != id {
			t.Fatalf("slanje %d: vec %v, %v, %+v", i+1, vec, err, p)
		}
		id = p.ID
	}
	if p, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unosRampe("odrezana")); p != nil || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "„Oštećena rampa”") {
		t.Errorf("drugi opis iz istog obrasca: %v %v", p, err)
	}
	for ime, x := range map[string]struct {
		tko    *models.User
		oznaka string
		opis   string
	}{"bez opisa ponovno": {o.pero, oznaka, ""}, "bez opisa prvi put": {o.pero, uuid.NewString(), ""}, "osoba bez dužnosti": {&models.User{ID: uuid.New()}, uuid.NewString(), "savijena"}} {
		if p, _, err := o.prijave.SpremiIzObrasca(ctx, x.tko, "", x.oznaka, unosRampe(x.opis)); p != nil || err == nil || errors.Is(err, ErrObrazacVecUpisan) {
			t.Errorf("%s: %v %v", ime, p, err)
		}
	}
	for range 2 {
		if p, vec, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", "", unos); err != nil || vec || p.ID == id {
			t.Errorf("bez oznake: %v %v", vec, err)
		}
	}
	if n := o.nacrta(t); n != 3 {
		t.Errorf("nacrta: %d", n)
	}
}

// Prijava koja je u međuvremenu objavljena više se ne dopunjuje, ni novom
// fotografijom, a isto poslano ponovno i dalje vodi na nju
func TestObjavljenaPrijavaIzIstogObrasca(t *testing.T) {
	ctx, o, oznaka := t.Context(), novaOkolinaPrijava(t), uuid.NewString()
	unos, foto := unosRampe("savijena"), probneFotografije(t, "rampa.png")
	p, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos, foto...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`UPDATE prijave SET status = ? WHERE id = ?`, models.PrijavaObjavljena, p.ID); err != nil {
		t.Fatal(err)
	}
	nova := foto[0]
	nova.opis.Otisak = "druga-fotografija"
	if _, vec, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos, foto...); err != nil || !vec {
		t.Errorf("isto poslije objave: %v %v", vec, err)
	}
	if _, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos, nova); !errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("nova fotografija poslije objave: %v", err)
	}
}

// Obrisan nacrt isti obrazac ne vrati, nego spremi nov, i njega jednom, i kad
// slanja stignu u isti čas
func TestPrijavaIzObrascaPoslijeBrisanja(t *testing.T) {
	ctx, o, oznaka := t.Context(), novaOkolinaPrijava(t), uuid.NewString()
	unos, foto := unosRampe("savijena"), probneFotografije(t, "rampa.png")
	posalji := func() (bool, error) {
		_, vec, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos, foto...)
		return vec, err
	}
	for krug := range 2 {
		if n := uIstiCas(t, posalji); n != 1 || o.nacrta(t) != 1 {
			t.Fatalf("krug %d: spremljeno %d puta, nacrta %d", krug+1, n, o.nacrta(t))
		}
		p, _, err := o.prijave.SpremiIzObrasca(ctx, o.pero, "", oznaka, unos)
		if err != nil || len(p.Slike) != 1 {
			t.Fatalf("krug %d: %v, %+v", krug+1, err, p)
		}
		if err := o.repo.Delete(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, kvar := range []string{`ALTER TABLE prijave RENAME TO a`, `ALTER TABLE record_versions RENAME TO b`} {
		if _, err := o.baza.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		if vec, err := posalji(); err == nil || vec || errors.Is(err, ErrObrazacVecUpisan) {
			t.Errorf("%s: %v %v", kvar, vec, err)
		}
	}
}

func (o *okolinaPrijava) nacrta(t *testing.T) (n int) {
	t.Helper()
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM prijave`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Zadatak iz istog obrasca upiše se jednom i kad stigne u isti čas; drugi
// tekst, drugi dan ili drugi vodočuvar pod istom oznakom se odbija.
func TestZadatakIzIstogObrasca(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := t.Context()
	users := repository.NewUserRepository(o.baza, ledger.New(o.baza, "test"))
	o.vs.users = NewUserService(users, nil, nil)
	pero := &models.User{Username: "pperic", FullName: "Pero Perić", IsActive: true}
	d := vdDuznost(models.RoleWaterGuard, 1, true)
	if err := users.CreateUser(pero, &d); err != nil {
		t.Fatal(err)
	}
	ruk := vdPperic(vdDuznost(models.RoleAreaLeader, 1, true))
	perms := models.NewUserPermissions(*ruk)
	oznaka := uuid.NewString()
	dan := time.Now().In(models.Zagreb).AddDate(0, 0, 2)

	if n := uIstiCas(t, func() (bool, error) {
		_, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), "obići ustavu", dan, oznaka)
		return vec, err
	}); n != 1 {
		t.Fatalf("u isti čas upisano %d puta", n)
	}
	// Drugi tekst ili drugi dan pod istom oznakom -> ErrObrazacVecUpisan
	for _, s := range []struct {
		tekst string
		za    time.Time
	}{
		{"drugi tekst", dan},
		{"obići ustavu", time.Time{}},
		{"obići ustavu", dan.AddDate(0, 0, 1)},
	} {
		if _, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), s.tekst, s.za, oznaka); vec || !errors.Is(err, ErrObrazacVecUpisan) {
			t.Errorf("%q %v: vec=%v err=%v", s.tekst, s.za, vec, err)
		}
	}
	// Bez oznake ili s neispravnim unosom
	if _, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), "bez oznake", time.Time{}, ""); err != nil || vec {
		t.Errorf("bez oznake: %v %v", vec, err)
	}
	if _, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), "", time.Time{}, uuid.NewString()); err == nil || vec {
		t.Errorf("prazan tekst: %v %v", vec, err)
	}
	// Nula za i istiDan s obje nule
	oznakaNula := uuid.NewString()
	if _, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), "odmah", time.Time{}, oznakaNula); err != nil || vec {
		t.Fatalf("prvo s nulom: %v %v", vec, err)
	}
	if _, vec, err := o.vs.ZadajZadatakJednom(ctx, perms, ruk, pero.ID.String(), "odmah", time.Time{}, oznakaNula); err != nil || !vec {
		t.Errorf("drugo s nulom: %v %v", vec, err)
	}
	if opisZadatka(nil) != "" {
		t.Error("opisZadatka(nil) mora biti prazan")
	}

	// Kad zadatak pod oznakom nije u bazi vraća ErrObrazacVecUpisan, a greška čitanja baze se vraća izravno
	if got, vec, err := o.vs.vecZadanZadatak(ctx, &models.Zadatak{ID: uuid.NewString(), Tekst: "nema ga"}); got != nil || vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("nepostojeći zadatak: got=%v vec=%v err=%v", got, vec, err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_zadaci RENAME TO vodocuvarski_zadaci_nema`); err != nil {
		t.Fatal(err)
	}
	if got, vec, err := o.vs.vecZadanZadatak(ctx, &models.Zadatak{ID: uuid.NewString()}); got != nil || vec || err == nil || errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("greška čitanja zadatka iz baze: got=%v vec=%v err=%v", got, vec, err)
	}
}

// Bilješka rukovoditelja iz istog obrasca upiše se jednom i kad stigne u isti
// čas; drugi tekst pod istom oznakom se odbija.
func TestUpisNaListIzIstogObrasca(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := t.Context()
	users := repository.NewUserRepository(o.baza, ledger.New(o.baza, "test"))
	o.vs.users = NewUserService(users, nil, nil)
	pero := &models.User{Username: "pperic", FullName: "Pero Perić", IsActive: true}
	d := vdDuznost(models.RoleWaterGuard, 1, true)
	if err := users.CreateUser(pero, &d); err != nil {
		t.Fatal(err)
	}
	ruk := vdPperic(vdDuznost(models.RoleAreaLeader, 1, true))
	perms := models.NewUserPermissions(*ruk)
	oznaka := uuid.NewString()
	dan := o.vs.sada()

	if n := uIstiCas(t, func() (bool, error) {
		_, vec, err := o.vs.UpisiNaListJednom(ctx, perms, ruk, pero.ID.String(), dan, "", "nalaz obilaska", oznaka)
		return vec, err
	}); n != 1 {
		t.Fatalf("u isti čas upisano %d puta", n)
	}
	if _, vec, err := o.vs.UpisiNaListJednom(ctx, perms, ruk, pero.ID.String(), dan, "", "druga bilješka", oznaka); vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("drugi tekst: vec=%v err=%v", vec, err)
	}
	if _, vec, err := o.vs.UpisiNaListJednom(ctx, perms, ruk, pero.ID.String(), dan, "", "bez oznake", ""); err != nil || vec {
		t.Errorf("bez oznake: %v %v", vec, err)
	}
	if _, vec, err := o.vs.UpisiNaListJednom(ctx, perms, ruk, pero.ID.String(), dan, "", "", uuid.NewString()); err == nil || vec {
		t.Errorf("prazan tekst: %v %v", vec, err)
	}
	if nadjiUpis(nil, "x") != nil || nadjiUpis(&models.VodocuvarskiList{}, "x") != nil || opisUpisa(nil) != "" {
		t.Error("pomoćne funkcije za nepostojeći upis")
	}
}
