package service

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Istu inventuru zaključe dva računala prije razmjene. Poslije razmjene na oba
// stoji ono što je prebrojao tko ju je zaključio kasnije, a razlika nije
// upisana dvaput.
func TestMtsIstaInventuraZakljucenaNaDvaRacunala(t *testing.T) {
	const lopata = "lopata"
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	uredi := func(t *testing.T, r *racunalo, id string, prebrojano float64) {
		t.Helper()
		p, err := r.s.Popis(r.ctx, id)
		moraProci(t, err)
		postaviPrebrojano(t, p, lopata, models.OblikOsnovni, prebrojano)
		moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))
	}
	zakljuci := func(t *testing.T, r *racunalo, id string) {
		t.Helper()
		moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, id))
		time.Sleep(2 * time.Millisecond) // sljedeći upis je kasniji
	}
	nacrt := func(t *testing.T) (a, b *racunalo, id string) {
		a, b = novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
		a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: lopata, Kolicina: 46, Datum: dan.AddDate(0, 0, -5)})
		p := a.inventura(t, a.sk, lopata, dan, map[string]float64{models.OblikOsnovni: 44})
		posaljiSve(t, a, b)
		return a, b, p.ID
	}
	provjeri := func(t *testing.T, a, b *racunalo, id string, stanje float64, uskladjenja int) {
		t.Helper()
		posaljiSve(t, a, b)
		posaljiSve(t, b, a)
		for _, r := range []*racunalo{a, b} {
			r.moraStajati(t, "poslije razmjene", a.sk, lopata, map[string]float64{models.OblikOsnovni: stanje})
			p, err := r.s.Popis(r.ctx, id)
			moraProci(t, err)
			if st := p.StavkaZa(lopata, models.OblikOsnovni); !p.Zakljucen() || st.Utvrdjeno != stanje || st.Knjizno != 46 {
				t.Errorf("%s: na inventuri %+v, a stanje je %v", r.ime, st, stanje)
			}
			if x := uskladjenjaVrste(t, r.s, id, lopata); len(x) != uskladjenja {
				t.Errorf("%s: usklađenja %+v, a treba ih %d", r.ime, x, uskladjenja)
			}
		}
	}

	for _, sl := range []struct {
		ime         string
		prvo, drugo float64
		uskladjenja int
	}{
		{"jednako prebrojano", 44, 44, 1},
		{"različito prebrojano", 44, 43, 1},
		{"kasnije bez razlike", 44, 46, 0},
		{"ranije bez razlike", 46, 44, 1},
	} {
		for _, uredPrvi := range []bool{true, false} {
			t.Run(sl.ime+map[bool]string{true: ", prvo ured", false: ", prvo teren"}[uredPrvi], func(t *testing.T) {
				a, b, id := nacrt(t)
				prvo, drugo := a, b
				if !uredPrvi {
					prvo, drugo = b, a
				}
				uredi(t, prvo, id, sl.prvo)
				zakljuci(t, prvo, id)
				uredi(t, drugo, id, sl.drugo)
				zakljuci(t, drugo, id)
				provjeri(t, a, b, id, sl.drugo, sl.uskladjenja)
			})
		}
	}

	// nacrt spremljen na drugom računalu poslije zaključenja ostaje nacrt, a
	// usklađenje je već u stanju: novo zaključenje ga zamjenjuje
	t.Run("nacrt spremljen poslije zaključenja", func(t *testing.T) {
		a, b, id := nacrt(t)
		zakljuci(t, a, id)
		uredi(t, b, id, 43)
		posaljiSve(t, a, b)
		p, err := b.s.Popis(b.ctx, id)
		moraProci(t, err)
		if st := p.StavkaZa(lopata, models.OblikOsnovni); st.Knjizno != 46 || st.KnjiznoPrije != nil {
			t.Errorf("nacrt pokazuje %+v, a bez vlastitog usklađenja po knjizi je 46", st)
		}
		zakljuci(t, b, id)
		provjeri(t, a, b, id, 43, 1)
	})

	t.Run("nacrt poslije zaključenja jednak prebrojanom", func(t *testing.T) {
		a, b, id := nacrt(t)
		zakljuci(t, a, id)
		uredi(t, b, id, 44)
		posaljiSve(t, a, b)
		zakljuci(t, b, id)
		provjeri(t, a, b, id, 44, 1)
	})

	// starije izdanje usklađenje je upisalo pod slučajnom oznakom: otključavanje
	// i ponovno zaključenje ostavljaju jedno
	t.Run("udvostručeno iz starijeg izdanja", func(t *testing.T) {
		a, b, id := nacrt(t)
		zakljuci(t, a, id)
		moraProci(t, a.s.repo.SavePromet(a.ctx, []models.Promet{{Datum: dan, VrstaID: lopata, Kolicina: -2, Vrsta: models.PrometPopis,
			Sektor: "B", SkladisteID: a.sk.ID, PopisID: id}}))
		a.moraStajati(t, "udvostručeno", a.sk, lopata, map[string]float64{models.OblikOsnovni: 42})
		moraProci(t, a.s.OtkljucajPopis(a.ctx, a.u, glavniAdmin, id))
		zakljuci(t, a, id)
		provjeri(t, a, b, id, 44, 1)
	})

	// prazan nacrt koji već ima usklađenja ne briše se, jer bi ostala bez inventure
	t.Run("prazan nacrt poslije zaključenja", func(t *testing.T) {
		a, b, id := nacrt(t)
		zakljuci(t, a, id)
		uredi(t, b, id, 0)
		posaljiSve(t, a, b)
		if _, err := b.s.ObrisiPrazanPopis(b.ctx, b.u, b.prava, id); err == nil || !strings.Contains(err.Error(), "već proknjižene") {
			t.Errorf("brisanje: %v", err)
		}
	})
}

// Ured zna za neispravne vreće i otpiše ih inventurom, a teren poslije toga
// spremi stariji nacrt bez tog retka. Kad ga otvori, redak je ondje, pa
// zaključenje otpisano ne vrati bez pitanja.
func TestMtsNacrtPoslijeZakljucenjaImaRedakNeispravnog(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
	id := vrsteZaPodjelu(t, a, praznoINapunjeno())[1]
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100, Datum: dan.AddDate(0, 0, -5)})
	p := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikPrazno: 100})
	posaljiSve(t, a, b)
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 5, Datum: dan.AddDate(0, 0, -5)})
	na := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 0})
	moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, na.ID))
	time.Sleep(2 * time.Millisecond)
	nb, err := b.s.Popis(b.ctx, p.ID)
	moraProci(t, err)
	moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))
	posaljiSve(t, a, b)
	if err := b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID); err == nil || !strings.Contains(err.Error(), "već zaključena na drugom računalu") {
		t.Errorf("neispravne vreće nitko nije brojao: %v", err)
	}
	if nb, err = b.s.Popis(b.ctx, p.ID); err != nil || nb.StavkaZa(id, models.OblikNeispravno).Knjizno != 5 {
		t.Fatalf("nacrt nema redak za 5 neispravnih: %+v %v", nb, err)
	}
	postaviPrebrojano(t, nb, id, models.OblikNeispravno, 0)
	moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))
	moraProci(t, b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID))
	posaljiSve(t, b, a)
	for _, r := range []*racunalo{a, b} {
		r.moraStajati(t, "poslije razmjene", a.sk, id, map[string]float64{models.OblikPrazno: 100})
	}
}

// Jedno računalo vrstu već vodi prazno i napunjeno, a drugo još ne: razlika je
// i tada upisana jednom
func TestMtsIstaInventuraURazlicitimOblicima(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	for _, podijeljenPrvi := range []bool{true, false} {
		a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
		id := vrsteZaPodjelu(t, a, nil)[1]
		a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Kolicina: 46, Datum: dan.AddDate(0, 0, -5)})
		p := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikOsnovni: 44})
		posaljiSve(t, a, b)
		moraProci(t, a.podjela(t, id, true))
		redom := []*racunalo{a, b}
		if !podijeljenPrvi {
			redom = []*racunalo{b, a}
		}
		for _, r := range redom {
			moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
			time.Sleep(2 * time.Millisecond)
		}
		posaljiSve(t, a, b)
		posaljiSve(t, b, a)
		for _, r := range redom {
			r.moraStajati(t, "poslije razmjene", a.sk, id, map[string]float64{models.OblikPrazno: 44})
		}
	}
}

// Usklađenje iste inventure stigne s drugog računala, zatim se upiše otpis s
// ranijim danom pa knjiga bez usklađenja pokazuje nulu. Nacrt mora ponuditi taj
// redak da se može prebrojati i zaključiti, a zaliha poslije zaključenja mora
// biti točno prebrojena količina (ni manje ni dvostruko). Spremanje bez
// brojanja ne smije promijeniti zalihu, a kad su sve prebrojano nule, robu s
// drugog računala prvo treba otpisati.
func TestMtsNacrtPoslijeUskladjenjaIOtpisaSRanijimDanom(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)

	for _, sl := range []struct {
		ime        string
		sDrugom    bool
		prebrojano float64
	}{
		{"prebrojana količina veća od nule", true, 4},
		{"prebrojana nula uz drugu robu", true, 0},
		{"prebrojana nula bez druge robe", false, 0},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
			id := vrsteZaPodjelu(t, a, praznoINapunjeno())[1]
			if sl.sDrugom {
				a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100, Datum: dan.AddDate(0, 0, -5)})
			}
			p := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikPrazno: map[bool]float64{true: 100, false: 0}[sl.sDrugom]})
			posaljiSve(t, a, b)

			// A zaprima 5 neispravnih, prebroji 8 (usklađenje +3) i zaključi inventuru
			a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 5, Datum: dan.AddDate(0, 0, -5)})
			na := a.inventura(t, a.sk, id, dan, map[string]float64{
				models.OblikPrazno:     map[bool]float64{true: 100, false: 0}[sl.sDrugom],
				models.OblikNeispravno: 8,
			})
			moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, na.ID))
			time.Sleep(2 * time.Millisecond)

			// B sprema stariji nacrt (bez retka neispravnih) poslije zaključenja na A
			nb, err := b.s.Popis(b.ctx, p.ID)
			moraProci(t, err)
			moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))

			// Usklađenje (+3) i primka (5) stižu s A na B -> zaliha 8
			posaljiSve(t, a, b)
			// Otpis 5 s ranijim danom: knjiga na dan inventure bez usklađenja sada je 0
			b.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 5, Datum: dan.AddDate(0, 0, -3)})

			// Prvo zaključenje bez prebrojanog retka mora stati s porukom
			poruka := "već zaključena na drugom računalu"
			if !sl.sDrugom {
				poruka = "na drugom računalu po njoj već prebrojano"
			}
			if err := b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID); err == nil || !strings.Contains(err.Error(), poruka) {
				t.Fatalf("očekivana zabrana bez retka usklađenja, dobiveno: %v", err)
			}

			// Otvaranje nacrta (i popis nacrta) mora ponuditi redak za neispravno iako mu je knjižno stanje 0
			nb, err = b.s.Popis(b.ctx, p.ID)
			moraProci(t, err)
			st := nb.StavkaZa(id, models.OblikNeispravno)
			if st.VrstaID == "" || st.Knjizno != 0 || !st.Dodano {
				t.Fatalf("nacrt ne nudi redak za upisano usklađenje (knjižno 0): %+v", nb.Stavke)
			}
			if st.Utvrdjeno != 3 {
				t.Errorf("neprebrojan redak nudi %v, a na zalihi su 3", st.Utvrdjeno)
			}
			popisi, err := b.s.Popisi(b.ctx, a.sk.Sektor, a.sk.ID, dan.Year())
			moraProci(t, err)
			if len(popisi) != 1 || popisi[0].StavkaZa(id, models.OblikNeispravno).VrstaID == "" {
				t.Errorf("Popisi (dopuniPopise) ne nudi redak usklađenja: %+v", popisi)
			}

			// Prebroji dodani redak, spremi i zaključi
			postaviPrebrojano(t, nb, id, models.OblikNeispravno, sl.prebrojano)
			moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))
			if !sl.sDrugom {
				if err := b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID); err == nil || !strings.Contains(err.Error(), "već prebrojano: Probne vreće (neispravno) 3 kom") {
					t.Fatalf("nule bi izbrisale robu prebrojanu na drugom računalu: %v", err)
				}
				b.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 3, Datum: dan})
			}
			moraProci(t, b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID))

			posaljiSve(t, b, a)
			ocekivano := map[string]float64{}
			if sl.sDrugom {
				ocekivano[models.OblikPrazno] = 100
			}
			if sl.prebrojano > 0 {
				ocekivano[models.OblikNeispravno] = sl.prebrojano
			}
			for _, r := range []*racunalo{a, b} {
				r.moraStajati(t, "poslije zaključenja", a.sk, id, ocekivano)
			}
		})
	}
}

// Nacrt otvoren i spremljen bez brojanja ne mijenja ono što je drugo računalo
// po istoj inventuri prebrojalo.
func TestMtsNacrtSpremljenBezBrojanjaNeMijenjaZalihu(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
	id := vrsteZaPodjelu(t, a, praznoINapunjeno())[1]
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100, Datum: dan.AddDate(0, 0, -5)})
	p := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikPrazno: 100})
	posaljiSve(t, a, b)
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 5, Datum: dan.AddDate(0, 0, -5)})
	na := a.inventura(t, a.sk, id, dan, map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 8})
	moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, na.ID))
	time.Sleep(2 * time.Millisecond)
	nb, err := b.s.Popis(b.ctx, p.ID)
	moraProci(t, err)
	moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))
	posaljiSve(t, a, b)
	b.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 5, Datum: dan.AddDate(0, 0, -3)})
	nb, err = b.s.Popis(b.ctx, p.ID)
	moraProci(t, err)
	moraProci(t, b.s.SpremiPopis(b.ctx, b.u, b.prava, nb))
	moraProci(t, b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID))
	posaljiSve(t, b, a)
	for _, r := range []*racunalo{a, b} {
		r.moraStajati(t, "poslije zaključenja", a.sk, id, map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 3})
	}
}

// Greške čitanja kataloga, knjižnog stanja i usklađenja pri dopuni nacrta
// (osvjeziNacrt, dopuniPopise, osvjeziStavkePopisa) ne smiju se prešutjeti.
func TestMtsOsvjeziNacrtIDopuniPopiseGreske(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	a := novoRacunalo(t, "ured")
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 10, Datum: dan.AddDate(0, 0, -2)})
	p := a.inventura(t, a.sk, "lopata", dan, map[string]float64{models.OblikOsnovni: 8})
	moraProci(t, a.s.repo.SavePromet(a.ctx, []models.Promet{{Datum: dan, VrstaID: "lopata", Kolicina: -2,
		Vrsta: models.PrometPopis, Sektor: a.sk.Sektor, SkladisteID: a.sk.ID, PopisID: p.ID}}))

	// Nečitljiv redak usklađenja -> StanjeZaPopis prolazi, UskladjenjaPopisa pada
	if _, err := a.baza.Exec(`UPDATE mts_promet SET created_at = 'nije vrijeme' WHERE popis_id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.osvjeziNacrt(a.ctx, p); err == nil {
		t.Error("osvjeziNacrt mora vratiti grešku kad UskladjenjaPopisa padne")
	}
	if _, err := a.s.dopuniPopise(a.ctx, []models.Popis{*p}); err == nil {
		t.Error("dopuniPopise mora vratiti grešku kad UskladjenjaPopisa padne")
	}

	// Bez tablice mts_promet -> ListVrste prolazi, StanjeZaPopis pada
	if _, err := a.baza.Exec(`DROP TABLE mts_promet`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.dopuniPopise(a.ctx, []models.Popis{*p}); err == nil {
		t.Error("dopuniPopise mora vratiti grešku kad StanjeZaPopis padne")
	}

	// Zatvorena baza -> ListVrste pada
	a.baza.Close()
	if _, err := a.s.dopuniPopise(a.ctx, []models.Popis{*p}); err == nil {
		t.Error("dopuniPopise mora vratiti grešku kad ListVrste padne")
	}
}
