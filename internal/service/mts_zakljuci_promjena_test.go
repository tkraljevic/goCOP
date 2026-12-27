package service

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

const (
	promjenaPoruka = "Otkad je nacrt spremljen, promijenilo se knjižno stanje: "
	promjenaSavjet = ". Klikni „Uredi”, prebroji te retke i spremi, pa inventuru zaključi ponovno."
)

// Promet upisan poslije spremanja nacrta, a s danom inventure ili ranijim,
// mijenja knjižno stanje s kojim je prebrojano uspoređeno. Inventura se tada ne
// zaključuje: roba bi se bez riječi otpisala kao manjak ili upisala kao višak.
// Poruka kaže što se promijenilo, nacrt ostaje kakav je bio, a kad se retci
// prebroje i spreme, zaključenje prolazi. Promet s kasnijim danom ne smeta.
func TestMtsPrometPoslijeNacrta(t *testing.T) {
	const osnovno, prazno, napunjeno, neispravno = models.OblikOsnovni, models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno
	type kolicine = map[string]float64
	danas := pocetakDana(time.Now().In(models.Zagreb))
	dan := danas.AddDate(0, 0, -4)
	upis := func(vrsta, oblik string, k float64) Zahvat {
		z := Zahvat{Vrsta: vrsta, Oblik: oblik, Kolicina: k, Datum: dan}
		if vrsta == models.PrometIzdano {
			z.AreaID, z.SectionCode = 34, "B.34.1"
		}
		return z
	}
	naDan := func(z Zahvat, d time.Time) Zahvat { z.Datum = d; return z }
	primka := func(oblik string, k float64) Zahvat { return upis(models.PrometPrimka, oblik, k) }
	for _, sl := range []struct {
		ime        string
		odvojeno   bool // vrsta se vodi prazno i napunjeno
		prije      []Zahvat
		prebrojano kolicine
		poslije    []Zahvat
		podjela    bool     // poslije nacrta u katalogu se uključi podjela
		promjena   string   // prazno: zaključuje se odmah
		ponovno    kolicine // prebrojano u ponovno otvorenom nacrtu
		stanje     kolicine
	}{
		{ime: "bez promjene", prije: []Zahvat{primka(osnovno, 12)}, prebrojano: kolicine{osnovno: 11}, stanje: kolicine{osnovno: 11}},
		{ime: "primka", poslije: []Zahvat{primka(osnovno, 30)},
			promjena: "Probne vreće bilo 0, sada 30 kom", ponovno: kolicine{osnovno: 29}, stanje: kolicine{osnovno: 29}},
		{ime: "primka s ranijim danom", prije: []Zahvat{primka(osnovno, 1200)}, prebrojano: kolicine{osnovno: 1190}, poslije: []Zahvat{naDan(primka(osnovno, 2.5), dan.AddDate(0, 0, -9))},
			promjena: "Probne vreće bilo 1\u00a0200, sada 1\u00a0202,5 kom", ponovno: kolicine{osnovno: 1192.5}, stanje: kolicine{osnovno: 1192.5}},
		{ime: "izdavanje", prije: []Zahvat{primka(osnovno, 12)}, poslije: []Zahvat{upis(models.PrometIzdano, osnovno, 5)},
			promjena: "Probne vreće bilo 12, sada 7 kom", ponovno: kolicine{osnovno: 7}, stanje: kolicine{osnovno: 7}},
		{ime: "izdano sve", prije: []Zahvat{primka(osnovno, 12)}, poslije: []Zahvat{upis(models.PrometIzdano, osnovno, 12)},
			promjena: "Probne vreće bilo 12, sada 0 kom", ponovno: kolicine{osnovno: 0}, stanje: kolicine{}},
		{ime: "promet poslije dana inventure", prije: []Zahvat{primka(osnovno, 12)}, prebrojano: kolicine{osnovno: 10},
			poslije: []Zahvat{naDan(primka(osnovno, 30), dan.AddDate(0, 0, 1)), naDan(upis(models.PrometIzdano, osnovno, 5), danas)}, stanje: kolicine{osnovno: 35}},
		{ime: "stiglo pa otišlo, ostaje milijarditi dio", poslije: []Zahvat{primka(osnovno, 0.1), primka(osnovno, 0.2), upis(models.PrometOtpis, osnovno, 0.3)}, stanje: nil},
		{ime: "napunjeno", odvojeno: true, prije: []Zahvat{primka(prazno, 100)}, poslije: []Zahvat{upis(models.PrometPunjenje, "", 40)},
			promjena: "Probne vreće (prazno) bilo 100, sada 60 kom; Probne vreće (napunjeno) bilo 0, sada 40 kom",
			ponovno:  kolicine{prazno: 60, napunjeno: 38}, stanje: kolicine{prazno: 60, napunjeno: 38}},
		{ime: "otpisano neispravno", odvojeno: true, prije: []Zahvat{primka(prazno, 100), primka(neispravno, 8)}, poslije: []Zahvat{upis(models.PrometOtpis, neispravno, 8)},
			promjena: "Probne vreće (neispravno) bilo 8, sada 0 kom", ponovno: kolicine{neispravno: 0}, stanje: kolicine{prazno: 100}},
		{ime: "stiglo neispravno, retka nije bilo", odvojeno: true, prije: []Zahvat{primka(prazno, 12)}, prebrojano: kolicine{prazno: 11}, poslije: []Zahvat{primka(neispravno, 3)},
			stanje: kolicine{prazno: 11, neispravno: 3}},
		{ime: "samo uključena podjela", prije: []Zahvat{primka(osnovno, 12)}, prebrojano: kolicine{osnovno: 11}, podjela: true, stanje: kolicine{prazno: 11}},
		{ime: "uključena podjela i primka", prije: []Zahvat{primka(osnovno, 12)}, podjela: true, poslije: []Zahvat{primka(napunjeno, 5)},
			promjena: "Probne vreće (napunjeno) bilo 0, sada 5 kom", ponovno: kolicine{napunjeno: 5}, stanje: kolicine{prazno: 12, napunjeno: 5}},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			r := novoRacunalo(t, "ured")
			v := &models.VrstaSredstva{Grupa: models.GrupaMaterijal, Naziv: "Probne vreće", Jedinica: "kom", Aktivna: true}
			if sl.odvojeno {
				v.Oblici = praznoINapunjeno()
			}
			moraProci(t, r.s.SpremiVrstu(r.ctx, v))
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 2, Datum: dan})
			provedi := func(zahvati []Zahvat) {
				t.Helper()
				for _, z := range zahvati {
					z.VrstaID = v.ID
					r.zahvat(t, r.sk, z)
				}
			}
			provedi(sl.prije)
			nacrt := r.inventura(t, r.sk, v.ID, dan, sl.prebrojano)
			if sl.podjela {
				moraProci(t, r.podjela(t, v.ID, true))
			}
			provedi(sl.poslije)
			zapisano, err := r.s.repo.GetPopis(r.ctx, nacrt.ID)
			moraProci(t, err)
			knjiga := r.knjiga(t, r.sk, nil)

			err = r.s.ZakljuciPopis(r.ctx, r.u, r.prava, nacrt.ID)
			if sl.promjena != "" {
				if err == nil || err.Error() != promjenaPoruka+sl.promjena+promjenaSavjet {
					t.Fatalf("poruka:\n%v\nočekivano:\n%s", err, promjenaPoruka+sl.promjena+promjenaSavjet)
				}
				if poslije, err := r.s.repo.GetPopis(r.ctx, nacrt.ID); err != nil || !reflect.DeepEqual(poslije, zapisano) {
					t.Errorf("odbijeni nacrt nije ostao kakav je bio:\n%+v, %v\nbio je:\n%+v", poslije, err, zapisano)
				}
				if ima := r.knjiga(t, r.sk, nil); !reflect.DeepEqual(ima, knjiga) {
					t.Errorf("odbijeno, a knjiga se promijenila: %v, bila je %v", ima, knjiga)
				}
				err = r.prebrojiIZakljuci(t, nacrt.ID, v.ID, sl.ponovno)
			}
			moraProci(t, err)
			if sl.stanje != nil {
				r.moraStajati(t, "zaključeno", r.sk, v.ID, sl.stanje)
			}
			r.moraStajati(t, "zaključeno", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 2})
		})
	}
}

// prebrojiIZakljuci otvara nacrt, upisuje prebrojano, sprema i zaključuje
func (r *racunalo) prebrojiIZakljuci(t *testing.T, id, vrstaID string, prebrojano map[string]float64) error {
	t.Helper()
	p, err := r.s.Popis(r.ctx, id)
	moraProci(t, err)
	for oblik, k := range prebrojano {
		postaviPrebrojano(t, p, vrstaID, oblik, k)
	}
	moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))
	return r.s.ZakljuciPopis(r.ctx, r.u, r.prava, id)
}

// Otvoreni nacrt pokazuje sadašnje knjižno stanje i pamti koje je bilo.
// Prebrojano se ne mijenja, a sam nacrt u bazi ostaje kakav je spremljen.
// Zaključena inventura pokazuje stanje s kojim je zaključena.
func TestMtsNacrtPokazujeSadasnjeKnjizno(t *testing.T) {
	r := novoRacunalo(t, "ured")
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -2)
	primi := func(vrsta string, k float64) {
		t.Helper()
		r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: vrsta, Kolicina: k, Datum: dan})
	}
	primi("lopata", 12)
	primi("agregat-rasvjeta", 2)
	nacrt := r.inventura(t, r.sk, "lopata", dan, map[string]float64{models.OblikOsnovni: 11})
	primi("lopata", 30)

	provjeri := func(kad string, procitaj func() (*models.Popis, error), knjizno float64, prije any) {
		t.Helper()
		p, err := procitaj()
		moraProci(t, err)
		for _, st := range p.Stavke {
			var bilo any
			if st.KnjiznoPrije != nil {
				bilo = *st.KnjiznoPrije
			}
			switch {
			case st.VrstaID != "lopata" && bilo != nil:
				t.Errorf("%s: promijenjen je i redak %s (%s): bilo %v", kad, st.VrstaID, st.Oblik, bilo)
			case st.VrstaID == "lopata" && (st.Utvrdjeno != 11 || st.Knjizno != knjizno || bilo != prije):
				t.Errorf("%s: prebrojano %v, knjižno %v, bilo %v; očekivano 11, %v, %v", kad, st.Utvrdjeno, st.Knjizno, bilo, knjizno, prije)
			}
		}
	}
	otvori := func() (*models.Popis, error) { return r.s.Popis(r.ctx, nacrt.ID) }
	provjeri("otvoren nacrt", otvori, 42, 12.0)
	provjeri("isti dan ponovno", func() (*models.Popis, error) { return r.s.PredlozakPopisa(r.ctx, r.sk.ID, dan) }, 42, 12.0)
	provjeri("zapis u bazi", func() (*models.Popis, error) { return r.s.repo.GetPopis(r.ctx, nacrt.ID) }, 12, nil)

	moraProci(t, r.prebrojiIZakljuci(t, nacrt.ID, "lopata", nil))
	primi("lopata", 5)
	provjeri("zaključena", otvori, 42, nil)
}

// Sadašnje stanje upisuje se samo recima kojima se promijenilo za više od
// milijarditog dijela. Vrsta koje u katalogu nema ostaje kakva jest, a izvorni
// se redci ne diraju.
func TestUzSadasnjeKnjizno(t *testing.T) {
	vrste := map[string]models.VrstaSredstva{"v": {ID: "v", Naziv: "Probne vreće", Jedinica: "kom", Oblici: praznoINapunjeno()}, "l": {ID: "l", Naziv: "Lopata", Jedinica: "kom"}}
	redci := func() []models.PopisnaStavka {
		return []models.PopisnaStavka{
			{VrstaID: "v", Oblik: models.OblikPrazno, Utvrdjeno: 9, Knjizno: 10},
			{VrstaID: "v", Oblik: models.OblikPunjeno, Knjizno: 0.3},
			{VrstaID: "l", Knjizno: 5},
			{VrstaID: "nema", Utvrdjeno: 4, Knjizno: 4},
		}
	}
	stavke := redci()
	knjizno := map[string]float64{"v|" + models.OblikPrazno: -10, "v|" + models.OblikPunjeno: 0.1 + 0.2, "l|": 5 + 2e-9, "nema|": 7}
	deset, pet, cetiri := 10.0, 5.0, 4.0
	ocekivano := redci()
	ocekivano[0].Knjizno, ocekivano[0].KnjiznoPrije = -10, &deset
	ocekivano[2].Knjizno, ocekivano[2].KnjiznoPrije = 5+2e-9, &pet
	ocekivano[3].Knjizno, ocekivano[3].KnjiznoPrije = 7, &cetiri // obrisana iz kataloga, a roba je u knjizi
	if ima := uzSadasnjeKnjizno(stavke, knjizno); !reflect.DeepEqual(ima, ocekivano) {
		t.Errorf("%+v, očekivano %+v", ima, ocekivano)
	}
	if !reflect.DeepEqual(stavke, redci()) {
		t.Errorf("izvorni redci su promijenjeni: %+v", stavke)
	}
	if p := strings.Join(promjeneKnjiznog(stavke, vrste, knjizno), "; "); p != "Probne vreće (prazno) bilo 10, sada -10 kom; Lopata bilo 5, sada 5 kom; sredstvo obrisano iz kataloga (nema) bilo 4, sada 7 " {
		t.Errorf("promjene: %q", p)
	}
}

// Inventura otključana u nacrt zaključuje se bez novog pregleda dok se knjižno
// stanje ne promijeni
func TestMtsOtkljucanaBezPromjeneZakljucujeSe(t *testing.T) {
	r := novoRacunalo(t, "ured")
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -2)
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 12.1, Datum: dan})
	p := r.inventura(t, r.sk, "lopata", dan, map[string]float64{models.OblikOsnovni: 11.4})
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	moraProci(t, r.s.OtkljucajPopis(r.ctx, r.u, glavniAdmin, p.ID))
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	r.moraStajati(t, "ponovno zaključena", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 11.4})
}

// Dok se vrsta vodi zajedno, neispravno je ubrojeno u jedini redak. Kad se
// podjela zatim uključi, neispravno dobije svoj redak, pa bi se zaključenjem
// brojalo dvaput. Redak za prazno tada treba ponovno prebrojati.
func TestMtsPodjelaPoslijeNacrtaUzNeispravno(t *testing.T) {
	r := novoRacunalo(t, "ured")
	dan := pocetakDana(time.Now().In(models.Zagreb))
	id := vrsteZaPodjelu(t, r, praznoINapunjeno())[1]
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100, Datum: dan})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 10, Datum: dan})
	katalog := func(oblici []string) { // izmjena s drugog računala, bez provjere zalihe
		t.Helper()
		v, err := r.s.Vrsta(r.ctx, id)
		moraProci(t, err)
		v.Oblici = oblici
		moraProci(t, r.s.repo.SaveVrsta(r.ctx, v))
	}
	katalog(nil)
	nacrt := r.inventura(t, r.sk, id, dan, map[string]float64{models.OblikOsnovni: 110})
	katalog(praznoINapunjeno())
	err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, nacrt.ID)
	if err == nil || err.Error() != promjenaPoruka+"Probne vreće (prazno) bilo 110, sada 100 kom"+promjenaSavjet {
		t.Errorf("podjela uključena poslije nacrta: %v", err)
	}
	moraProci(t, r.prebrojiIZakljuci(t, nacrt.ID, id, map[string]float64{models.OblikPrazno: 100}))
	r.moraStajati(t, "zaključeno", r.sk, id, map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 10})
}

func TestPopisiRacunajuRazlikeNacrtaPoSadasnjemKnjiznom(t *testing.T) {
	const osnovno = models.OblikOsnovni
	danas := pocetakDana(time.Now().In(models.Zagreb))
	danZatvorene := danas.AddDate(0, 0, -10)
	danNacrta := danas.AddDate(0, 0, -4)

	r := novoRacunalo(t, "ured")
	v := &models.VrstaSredstva{Grupa: models.GrupaMaterijal, Naziv: "Probne cijevi", Jedinica: "kom", Aktivna: true}
	moraProci(t, r.s.SpremiVrstu(r.ctx, v))
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: v.ID, Oblik: osnovno, Kolicina: 10, Datum: danZatvorene})

	zatvorena := r.inventura(t, r.sk, v.ID, danZatvorene, map[string]float64{osnovno: 10})
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, zatvorena.ID))

	nacrt := r.inventura(t, r.sk, v.ID, danNacrta, map[string]float64{osnovno: 10})

	// Poslije spremanja nacrta upisuje se primka s danom nacrta i jedna s ranijim danom (prije zaključene).
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: v.ID, Oblik: osnovno, Kolicina: 5, Datum: danNacrta})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: v.ID, Oblik: osnovno, Kolicina: 2, Datum: danZatvorene})

	otvoreni, err := r.s.Popis(r.ctx, nacrt.ID)
	moraProci(t, err)
	popisi, err := r.s.Popisi(r.ctx, "", r.sk.ID, 0)
	moraProci(t, err)
	if len(popisi) != 2 {
		t.Fatalf("očekivane 2 inventure, dobiveno %d", len(popisi))
	}
	var izPopisaNacrt, izPopisaZatvorena *models.Popis
	for i := range popisi {
		switch popisi[i].ID {
		case nacrt.ID:
			izPopisaNacrt = &popisi[i]
		case zatvorena.ID:
			izPopisaZatvorena = &popisi[i]
		}
	}
	if izPopisaNacrt == nil || izPopisaZatvorena == nil {
		t.Fatalf("nedostaju inventure u popisu: %+v", popisi)
	}
	if izPopisaNacrt.Razlika() != otvoreni.Razlika() || izPopisaNacrt.Razlika() != 1 {
		t.Errorf("nacrt u popisu ima %d razlika, otvoreni nacrt %d, očekivano 1", izPopisaNacrt.Razlika(), otvoreni.Razlika())
	}
	if izPopisaZatvorena.Razlika() != 0 {
		t.Errorf("zaključena inventura promijenila broj razlika na %d, očekivano 0", izPopisaZatvorena.Razlika())
	}
}
