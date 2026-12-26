package javnivodostaji

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letve i vodostaji u ovim testovima su izmišljeni.

// kvarOd je kvar od punog sata od do punog sata do prvog dana (sati smiju
// biti i preko 24).
func kvarOd(od, do int) models.RazdobljaKvara {
	return models.RazdobljaKvara{{Od: uSat(0, od), Do: uSat(0, do)}}
}

// upisiUredjaj upisuje očitanja uređaja svaki sat od sata od do sata do (bez
// njega): cm daje vrijednost uređaja, a pomak ispravak s kojim je upisana.
func (p *preuzimanjeUBazu) upisiUredjaj(t *testing.T, od, do int, cm, pomak func(h int) int) {
	t.Helper()
	var preuzeta []models.Reading
	for h := od; h < do; h++ {
		o := models.Reading{ID: uuid.New(), StationID: p.st.ID.String(), MeasuredAt: uSat(0, h), LevelCm: intPtr(cm(h) + pomak(h)),
			Source: models.ReadingSourceImport, Origin: probnoPodrijetlo}
		if pomak(h) != 0 {
			o.SirovoCm = intPtr(cm(h))
		}
		preuzeta = append(preuzeta, o)
	}
	if _, err := p.ocitanja.ImportBatch(context.Background(), preuzeta); err != nil {
		t.Fatal(err)
	}
}

func (p *preuzimanjeUBazu) upisiRucno(t *testing.T, h, cm int) {
	t.Helper()
	if err := p.ocitanja.Create(context.Background(), &models.Reading{StationID: p.st.ID.String(), MeasuredAt: uSat(0, h),
		LevelCm: intPtr(cm), Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
}

// ispravakNovih preuzima šest sati od sata krug, u kojima uređaj pokazuje
// cm, i vraća ispravak s kojim su ispravljeni.
func (p *preuzimanjeUBazu) ispravakNovih(t *testing.T, krug, cm int) int {
	t.Helper()
	redci := make([]Redak, 6)
	for i := range redci {
		redci[i] = Redak{Kad: uSat(0, krug+i), LevelCm: intPtr(cm)}
	}
	if err := p.u.ispraviPoRucnom(context.Background(), p.st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	return *redci[5].LevelCm - cm
}

func stalno(v int) func(int) int { return func(int) int { return v } }

// Uređaj je dva dana u kvaru i pokazuje 100 cm previše, a vodu od 300 cm
// motritelj za to vrijeme očita dvaput. Poslije kvara uređaj je točan. Bez
// oznake i bez prepoznatog kvara dva ručna potvrde ispravak −100, koji se
// zatim dodaje točnim vrijednostima; ovdje ga ne smije biti, ni kad je kvar
// označio operater ni kad ga je prepoznao program.
func TestRucnaUKvaruNePotvrdjujuIspravak(t *testing.T) {
	const pocetak, kraj, krug = 48, 96, 100
	uredjaj := func(h int) int {
		if h >= pocetak && h <= kraj {
			return 400
		}
		return 300
	}
	oznaci := func(t *testing.T, p *preuzimanjeUBazu) {
		t.Helper()
		do := uSat(0, kraj)
		oznaka := &models.KvarUredjaja{Letva: p.st.Code, Od: uSat(0, pocetak), Do: &do, Oznacio: "Probni Dežurni"}
		if err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "cvor-p")).Oznaci(context.Background(), oznaka, uSat(0, krug)); err != nil {
			t.Fatal(err)
		}
	}
	prepoznaj := func(_ *testing.T, p *preuzimanjeUBazu) {
		p.u.Kvarovi = func(_ context.Context, sifra string, _, _ time.Time) (models.RazdobljaKvara, error) {
			if sifra != p.st.Code {
				return nil, errors.New("kriva letva")
			}
			return kvarOd(pocetak, kraj), nil
		}
	}
	for ime, s := range map[string]struct {
		kvar func(*testing.T, *preuzimanjeUBazu)
		htio int
	}{
		"kvar se ne zna":    {func(*testing.T, *preuzimanjeUBazu) {}, -100},
		"označio operater":  {oznaci, 0},
		"prepoznao program": {prepoznaj, 0},
	} {
		t.Run(ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			p.upisiUredjaj(t, 0, krug, uredjaj, stalno(0))
			p.upisiRucno(t, 55, 300)
			p.upisiRucno(t, 79, 300)
			s.kvar(t, p)
			if got := p.ispravakNovih(t, krug, 300); got != s.htio {
				t.Errorf("ispravak poslije kvara %d, želim %d", got, s.htio)
			}
		})
	}
}

// Kvar nije ispad: uređaj je cijelo vrijeme javljao, pa jedno ručno očitanje
// poslije kvara još ne postavlja ispravak, a drugo koje se s njim slaže da.
// Ručno prije kvara vrijedi kao potvrda.
func TestPoslijeKvaraOpetTrebajuDvaRucna(t *testing.T) {
	upisana := []models.UpisanoOcitanje{}
	for h := 0; h < 96; h++ {
		upisana = append(upisana, preuzeto(0, h, 300, 300))
	}
	// da se sati kvara ne broje, ovo bi preuzimanje bilo dokaz ispada
	uKvaruNistaNovo := []models.Preuzimanje{{Kad: uSat(0, 40), Zadnje: uSat(0, 23)}}
	racun := func(rucna ...models.UpisanoOcitanje) int {
		st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
		u := NoviUvoznik(&probnoSpremiste{vodostaji: slices.Concat(upisana, rucna), oznake: kvarOd(24, 72), preuzimanja: uKvaruNistaNovo}, nil)
		u.Zapisnik = func(string, ...any) {}
		redci := satniRedci(4, 3, 300)
		if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
			t.Fatal(err)
		}
		return *redci[2].LevelCm - 300
	}
	uKvaru := []models.UpisanoOcitanje{{Kad: uSat(0, 30), Cm: 280, Rucno: true}, {Kad: uSat(0, 54), Cm: 280, Rucno: true}}
	poslije := models.UpisanoOcitanje{Kad: uSat(0, 78), Cm: 280, Rucno: true}
	if got := racun(append(uKvaru, poslije)...); got != 0 {
		t.Errorf("jedno ručno poslije kvara: ispravak %d, želim 0", got)
	}
	if got := racun(poslije, models.UpisanoOcitanje{Kad: uSat(0, 90), Cm: 280, Rucno: true}); got != -20 {
		t.Errorf("dva ručna poslije kvara: ispravak %d, želim -20", got)
	}
	if got := racun(models.UpisanoOcitanje{Kad: uSat(0, 12), Cm: 280, Rucno: true}, poslije); got != -20 {
		t.Errorf("ručno prije i ručno poslije kvara: ispravak %d, želim -20", got)
	}
	// ručno odmah iza kvara uspoređuje se s vrijednošću uređaja iz kvara
	uz := models.UpisanoOcitanje{Kad: uSat(0, 72).Add(20 * time.Minute), Cm: 280, Rucno: true}
	if got := racun(uz, poslije); got != 0 {
		t.Errorf("ručno uz vrijednost iz kvara: ispravak %d, želim 0", got)
	}
}

// Ispravak −30 potvrđen prije kvara vrijedi i poslije njega, koliko god kvar
// trajao, iako su očitanja iz kvara upisana s krivim ispravkom −100 dok se
// za kvar još nije znalo. Poslije dva nova ručna vrijedi novi, i kad kvar
// zahvaća početak raspona.
func TestIspravakOdPrijeKvara(t *testing.T) {
	const dan = 24
	for _, s := range []struct {
		ime       string
		od, do    int // kvar, u satima
		rucna     []int
		krug      int
		htio      int
		sadasnjiU int // od kojeg sata je upisan krivi ispravak
	}{
		{"kvar u rasponu", 5 * dan, 8 * dan, []int{6 * dan, 7 * dan}, 9 * dan, -30, 7 * dan},
		{"kvar zahvaća početak raspona", 5 * dan, 8 * dan, []int{6 * dan, 7 * dan}, 17 * dan, -30, 7 * dan},
		{"kvar dulji od raspona", 5 * dan, 30 * dan, []int{6 * dan, 7 * dan, 20 * dan, 21 * dan}, 32 * dan, -30, 7 * dan},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			p.u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
				return kvarOd(s.od, s.do), nil
			}
			p.upisiUredjaj(t, 3*dan, s.krug, stalno(350), func(h int) int {
				if h > s.sadasnjiU {
					return -100
				}
				return -30
			})
			for _, h := range s.rucna {
				p.upisiRucno(t, h, 250)
			}
			if got := p.ispravakNovih(t, s.krug, 350); got != s.htio {
				t.Errorf("ispravak %d, želim %d", got, s.htio)
			}
			p.upisiRucno(t, s.krug-20, 340)
			p.upisiRucno(t, s.krug-4, 340)
			if got := p.ispravakNovih(t, s.krug, 350); got != -10 {
				t.Errorf("poslije dva nova ručna: ispravak %d, želim -10", got)
			}
		})
	}
}

// Ispravak koji su potvrdila ručno prije i ručno poslije kvara ne nestaje
// kad raspon počne iza njih, ni kad je zadnje ručno prije raspona iz kvara.
func TestIspravakPrekoKvaraNadziviRaspon(t *testing.T) {
	const dan = 24
	p := novoPreuzimanjeUBazu(t)
	p.u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		return kvarOd(2*dan+12, 4*dan), nil
	}
	p.upisiUredjaj(t, 0, 5*dan+1, stalno(300), stalno(0))
	p.upisiUredjaj(t, 5*dan+1, 18*dan, stalno(300), stalno(-20))
	p.upisiRucno(t, 2*dan, 280) // prije kvara
	p.upisiRucno(t, 3*dan, 150) // u kvaru
	p.upisiRucno(t, 5*dan, 281) // poslije kvara
	for d := 11; d < 18; d++ {
		if got := p.ispravakNovih(t, d*dan+3, 300); got != -19 && got != -20 {
			t.Errorf("%d. dan: ispravak %d, želim onaj od prije", d, got)
		}
	}
}

// Kad ručno postavi ispravak, a kvar počne prije idućeg preuzetog očitanja,
// ispravak nose tek očitanja iz kvara: iz njih se i nasljeđuje.
func TestPrijeKvaraIzaRucnog(t *testing.T) {
	preuzeta := []models.UpisanoOcitanje{preuzeto(0, 0, 300, 300), preuzeto(0, 1, 280, 300), preuzeto(0, 2, 280, 300)}
	preuzeta[1].UKvaru, preuzeta[2].UKvaru = true, true
	if got := prijeKvara(preuzeta, nil); len(got) != 1 {
		t.Errorf("bez ručnog prije raspona: %d očitanja, želim 1", len(got))
	}
	if got := prijeKvara(preuzeta, []models.UpisanoOcitanje{rucno(0, 280)}); len(got) != 3 {
		t.Errorf("ručno uz zadnje prije kvara: %d očitanja, želim sva", len(got))
	}
	if got := prijeKvara(preuzeta[1:], nil); len(got) != 2 {
		t.Errorf("prije kvara nema ničega: %d očitanja, želim sva", len(got))
	}
}

// Kad se oznake kvara ne daju pročitati, preuzimanje letve se prekida, kao i
// kod drugih grešaka baze. Kad se ne zna je li program prepoznao kvar,
// ispravak ostaje kakav je bio, a dnevnik i stranica letve kažu zašto; već
// upisano se ne dira. Kad se kvar opet da provjeriti, poruke više nema.
func TestIspravakKadSeKvarNeZna(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	sp := &probnoSpremiste{greskaOznaka: errors.New("oznake se ne daju pročitati"),
		vodostaji: []models.UpisanoOcitanje{preuzeto(0, 0, 335, 355), rucno(0, 312), rucno(1, 313), preuzeto(1, 1, 335, 355)}}
	u := NoviUvoznik(sp, nil)
	var dnevnik []string
	u.Zapisnik = func(f string, a ...any) { dnevnik = append(dnevnik, f) }
	redci := satniRedci(1, 6, 355)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); !errors.Is(err, sp.greskaOznaka) {
		t.Errorf("greška oznaka: %v", err)
	}
	sp.greskaOznaka = nil
	u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		return nil, errors.New("susjed se ne da pročitati")
	}
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if got := *redci[5].LevelCm; got != 335 || len(sp.ispravljeno) != 0 {
		t.Errorf("vodostaj %d, usklađeno %d; želim dosadašnji ispravak i ništa usklađeno", got, len(sp.ispravljeno))
	}
	if len(dnevnik) != 1 || !strings.Contains(dnevnik[0], "nije uveden i ostaje kakav je bio") {
		t.Errorf("dnevnik: %v", dnevnik)
	}
	if !u.KvarNeprovjeren(st.ID.String()) || u.KvarNeprovjeren(uuid.NewString()) {
		t.Error("neprovjereni kvar vrijedi samo za letvu kojoj se nije dao provjeriti")
	}
	u.Kvarovi = nil
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil || u.KvarNeprovjeren(st.ID.String()) {
		t.Errorf("poslije uspjele provjere: %v, neprovjeren %v", err, u.KvarNeprovjeren(st.ID.String()))
	}
}

// Ručno očitanje uz koje uređaj nije ništa javio ne pada ni u koji kvar, a
// greška čitanja odbačenih sati prekida preuzimanje.
func TestRucnoBezVrijednostiUredjaja(t *testing.T) {
	if od, ima := kvarUz(rucno(0, 312), kvarOd(24, 48), nil, nil, bezUmjerenja); ima {
		t.Errorf("ručno bez vrijednosti uređaja je u kvaru od %v", od)
	}
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	sp := &probnoSpremiste{greskaSati: errors.New("odbačeni sati se ne daju pročitati")}
	if err := NoviUvoznik(sp, nil).ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(1, 6, 355)); !errors.Is(err, sp.greskaSati) {
		t.Errorf("greška odbačenih sati: %v", err)
	}
}

// Letva bez ručnog očitanja i bez ispravka ne traži kvarove, a greška pri
// čitanju starijih očitanja ispred kvara prekida preuzimanje.
func TestKvaroviSamoKadIhTreba(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{{Kad: uSat(0, 1), Cm: 355, Podrijetlo: probnoPodrijetlo}}}
	u := NoviUvoznik(sp, nil)
	pitano := 0
	u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		pitano++
		sp.greskaVodostaja = errors.New("starija očitanja se ne daju pročitati")
		return models.RazdobljaKvara{{Od: uSat(-30, 0)}}, nil
	}
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(1, 6, 355)); err != nil || pitano != 0 {
		t.Errorf("letva bez ispravka: pitano %d (%v)", pitano, err)
	}
	sp.vodostaji = append(sp.vodostaji, rucno(0, 312))
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(1, 6, 355)); !errors.Is(err, sp.greskaVodostaja) || err == nil || pitano != 1 {
		t.Errorf("greška starijih očitanja: %v, pitano %d", err, pitano)
	}
	// i kad je raniji početak imao već kvar koji je označio operater
	sp.greskaVodostaja, sp.oznake = nil, models.RazdobljaKvara{{Od: uSat(-30, 0)}}
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(1, 6, 355)); !errors.Is(err, sp.greskaVodostaja) || err == nil {
		t.Errorf("greška starijih očitanja uz oznaku: %v", err)
	}
}

// Od dva plana, uz prepoznate kvarove i bez njih, ostaju samo sati koje bi
// drugo računalo i samo uskladilo, i to na isti ispravak.
func TestIstoKao(t *testing.T) {
	plan := planIspravka{{iznova: uSat(0, 10)}, {od: uSat(0, 20), pomak: -42}}
	upisana := []models.UpisanoOcitanje{preuzeto(0, 5, 355, 355), preuzeto(0, 15, 355, 355), preuzeto(0, 25, 355, 355)}
	for ime, s := range map[string]struct {
		drugi planIspravka
		sati  []int
	}{
		"isti":                          {plan, []int{15, 25}},
		"drukčiji od ručnog u 20 sati":  {planIspravka{{iznova: uSat(0, 10)}, {od: uSat(0, 20), pomak: -100}}, []int{15}},
		"nesiguran od ručnog u 20 sati": {planIspravka{{iznova: uSat(0, 10)}, {od: uSat(0, 20), pomak: -42, nesigurno: true}}, []int{15}},
		"kreće tek od ručnog u 20 sati": {planIspravka{{iznova: uSat(0, 20)}, {od: uSat(0, 20), pomak: -42}}, []int{25}},
		"bez ručnih":                    {planIspravka{{pomak: -42}}, nil},
	} {
		var sati []int
		for _, o := range plan.istoKao(s.drugi, upisana) {
			sati = append(sati, int(o.Kad.Sub(uSat(0, 0)).Hours()))
		}
		if !slices.Equal(sati, s.sati) {
			t.Errorf("%s: sati %v, želim %v", ime, sati, s.sati)
		}
	}
}
