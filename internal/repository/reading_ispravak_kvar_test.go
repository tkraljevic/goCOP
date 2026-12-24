package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// kvarBare je kvar uređaja koji traje od sata 40 do sata 90 (izmišljeni
// brojevi). Ručna očitanja u njemu slažu se s uređajem.
type kvarBare struct {
	o   *okolinaCekanja
	sat func(int) time.Time
}

func noviKvarBare(o *okolinaCekanja) kvarBare {
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return kvarBare{o: o, sat: func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }}
}

func (k kvarBare) razdoblje() models.RazdobljeKvara {
	return models.RazdobljeKvara{Od: k.sat(40), Do: k.sat(90)}
}

// oznaci bilježi kvar kao oznaku operatera.
func (k kvarBare) oznaci(st *models.Station) {
	k.o.t.Helper()
	do := k.razdoblje().Do
	err := NewKvarUredjajaRepository(k.o.readings.db, k.o.readings.rec).Oznaci(k.o.ctx,
		&models.KvarUredjaja{Letva: st.Code, Od: k.razdoblje().Od, Do: &do, Oznacio: "Probni Dežurni"}, k.sat(100))
	if err != nil {
		k.o.t.Fatal(err)
	}
}

// prepoznaj daje čekanju kvar koji je prepoznao samo program.
func (k kvarBare) prepoznaj(st *models.Station) {
	k.o.readings.PostaviPrepoznateKvarove(func(_ context.Context, sifra string, od, do time.Time) (models.RazdobljaKvara, error) {
		if r := k.razdoblje(); sifra == st.Code && od.Before(r.Do) && do.After(r.Od) {
			return models.RazdobljaKvara{r}, nil
		}
		return nil, nil
	})
}

// redom su puni sati od do.
func (k kvarBare) redom(od, do int) (out []time.Time) {
	for h := od; h <= do; h++ {
		out = append(out, k.sat(h))
	}
	return out
}

// Čekanje koje je počelo prije kvara uređaja ne završava ručno iz kvara,
// ni kad je kvar označio operater ni kad ga je prepoznao samo program:
// ni razliku veću od 150 cm, ni čekanje poslije ispada, ni kad je ručnih u
// kvaru više nego što se čita unatrag. Bez kvara ta ručna čekanje završe.
// Jezero ima ispravak −30 i ispad od 20. do 30. sata, bara je bez ispravka.
func TestRucnoIzKvaraNeZavrsavaCekanje(t *testing.T) {
	for _, nacin := range []string{"bez kvara", "oznaka", "prepoznat"} {
		for _, rucnih := range []int{1, najviseRucnihUNizu + 6} {
			t.Run(nacin, func(t *testing.T) {
				o, kraj := novaOkolinaCekanja(t)
				defer kraj()
				k := noviKvarBare(o)
				o.preuzeto(o.jezero, -30, append(k.redom(0, 20), k.redom(30, 100)...)...)
				o.dokaz(o.jezero, k.sat(28), k.sat(20))
				o.rucno(o.jezero, k.sat(10), 270)
				o.preuzeto(o.bara, 0, k.redom(0, 100)...)
				o.rucno(o.bara, k.sat(10), 470)
				for i := range rucnih {
					o.rucno(o.jezero, k.sat(42+i).Add(10*time.Minute), 270)
					o.rucno(o.bara, k.sat(42+i).Add(10*time.Minute), 270)
				}
				want := map[string]models.CekanjeRucnog{"jezero": {Od: k.sat(30), Stanje: models.NakonIspada},
					"bara": {Od: k.sat(10), Stanje: models.RazlikaVecaOd150}}
				switch nacin {
				case "bez kvara":
					want = map[string]models.CekanjeRucnog{}
				case "oznaka":
					k.oznaci(o.jezero)
					k.oznaci(o.bara)
				case "prepoznat":
					o.readings.PostaviPrepoznateKvarove(func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
						return models.RazdobljaKvara{k.razdoblje()}, nil
					})
				}
				o.ceka(nacin, k.sat(100), want)
				if s, err := o.readings.StanjeIspravka(o.ctx, o.bara.ID.String(), k.sat(100)); err != nil ||
					s.RucnoUKvaru.IsZero() != (nacin == "bez kvara") {
					t.Errorf("ručno iz kvara u stanju: %+v (%v)", s, err)
				}
			})
		}
	}
}

// Ručno iz kvara koji je prepoznao samo program dalo je novu razliku: ona i
// dalje čeka, dok kvar ne označi operater ili ne stigne novo ručno. Kad
// razlika čeka i bez tog ručnog, čeka se od ranije.
func TestPrepoznatKvarCekanjeSamoProduljuje(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	k := noviKvarBare(o)
	k.prepoznaj(o.bara)
	o.preuzeto(o.bara, 0, k.redom(0, 100)...)
	o.rucno(o.bara, k.sat(50), 300)
	o.ceka("razlika iz prepoznatog kvara", k.sat(100), map[string]models.CekanjeRucnog{"bara": {Od: k.sat(50), Stanje: models.CekaDrugoRucno}})
	o.rucno(o.bara, k.sat(30), 290)
	ranija := map[string]models.CekanjeRucnog{"bara": {Od: k.sat(30), Stanje: models.CekaDrugoRucno}}
	o.ceka("razlika prije prepoznatog kvara", k.sat(100), ranija)
	k.oznaci(o.bara)
	o.ceka("kvar je i označen", k.sat(100), ranija)
	o.rucno(o.bara, k.sat(95), 271)
	o.ceka("novo ručno poslije kvara", k.sat(100), map[string]models.CekanjeRucnog{})
}

// Uz označeni kvar i kvar koji je prepoznao samo program preskaču se ručna
// iz oba. Niz ručnih s razlikom većom od 150 cm ne prekida ni ručno odmah
// iza kvara, uz koje je najbliža vrijednost uređaja iz kvara: slaže se s
// pokvarenim uređajem, pa ne kaže ništa.
func TestCekanjeUzOznakuIPrepoznatKvar(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	k := noviKvarBare(o)
	k.prepoznaj(o.bara)
	do := k.sat(20)
	if err := NewKvarUredjajaRepository(o.readings.db, o.readings.rec).Oznaci(o.ctx,
		&models.KvarUredjaja{Letva: "bara", Od: k.sat(10), Do: &do, Oznacio: "Probni Dežurni"}, k.sat(100)); err != nil {
		t.Fatal(err)
	}
	o.preuzeto(o.bara, 0, k.redom(0, 100)...)
	o.rucno(o.bara, k.sat(5), 470)
	o.rucno(o.bara, k.sat(15), 270)
	o.rucno(o.bara, k.sat(50), 270)
	want := map[string]models.CekanjeRucnog{"bara": {Od: k.sat(5), Stanje: models.RazlikaVecaOd150}}
	o.ceka("ručna iz oba kvara", k.sat(100), want)
	o.rucno(o.bara, k.sat(90).Add(20*time.Minute), 270)
	o.ceka("ručno odmah iza prepoznatog kvara", k.sat(100), want)
	o.rucno(o.bara, k.sat(95), 470)
	o.ceka("nova velika razlika poslije kvara", k.sat(100), want)
	if _, err := o.readings.db.Exec(`UPDATE readings SET sirovo_cm = 300.5 WHERE station_id = ? AND measured_at = ? AND source = ?`,
		o.bara.ID.String(), k.sat(5), models.ReadingSourceImport); err != nil {
		t.Fatal(err)
	}
	if _, err := o.readings.CekanjeRucnog(o.ctx, "bara", k.sat(100)); err == nil {
		t.Error("vrijednost uređaja uz starije ručno ne da se pročitati, a greške nema")
	}
}

// Prepoznavanje se traži samo kad može promijeniti stanje, i to najprije
// samo oko zadnjeg ručnog. Greška prepoznavanja se vraća.
func TestPrepoznatiZaStanje(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	k := noviKvarBare(o)
	var trazeno []time.Time
	var kvar models.RazdobljaKvara
	var greske []error
	o.readings.PostaviPrepoznateKvarove(func(_ context.Context, sifra string, od, do time.Time) (models.RazdobljaKvara, error) {
		if sifra != "bara" || !do.Equal(k.sat(100)) {
			t.Errorf("traži se %s do %v", sifra, do)
		}
		trazeno = append(trazeno, od)
		if n := len(trazeno); n <= len(greske) {
			return kvar, greske[n-1]
		}
		return kvar, nil
	})
	kvarCitanja := errors.New("očitanja se ne daju pročitati")
	najranije := k.sat(100).AddDate(0, 0, -models.DrziPreuzimanjaDana)
	provjeri := func(opis string, ocekujem error, want ...time.Time) {
		t.Helper()
		trazeno = nil
		if _, err := o.readings.StanjeIspravka(o.ctx, o.bara.ID.String(), k.sat(100)); !errors.Is(err, ocekujem) {
			t.Errorf("%s: greška %v, želim %v", opis, err, ocekujem)
		}
		if len(trazeno) != len(want) {
			t.Fatalf("%s: traženo od %v, želim %v", opis, trazeno, want)
		}
		for i := range want {
			if !trazeno[i].Equal(want[i]) {
				t.Errorf("%s: traženo od %v, želim %v", opis, trazeno, want)
			}
		}
	}
	o.preuzeto(o.bara, 0, k.redom(0, 100)...)
	provjeri("bez ručnog", nil)
	o.rucno(o.bara, k.sat(50), 270)
	okoRucnog := k.sat(50).Add(-uvodKvara)
	provjeri("ručno izvan kvara", nil, okoRucnog)
	kvar = models.RazdobljaKvara{k.razdoblje()}
	provjeri("ručno u kvaru", nil, okoRucnog, najranije)
	greske = []error{kvarCitanja}
	provjeri("greška oko ručnog", kvarCitanja, okoRucnog)
	greske = []error{nil, kvarCitanja}
	provjeri("greška u cijelom razdoblju", kvarCitanja, okoRucnog, najranije)
	greske = nil
	o.rucno(o.bara, k.sat(95), 300)
	provjeri("razlika čeka", nil, najranije)
	// što čeka i bez prepoznatih kvarova, čeka i kad se oni ne daju pročitati
	greske = []error{kvarCitanja}
	provjeri("greška dok razlika čeka", nil, najranije)
	if c, err := o.readings.CekanjeRucnog(o.ctx, "bara", k.sat(100)); err != nil || !c.Od.Equal(k.sat(95)) {
		t.Errorf("greška dok razlika čeka: %+v (%v)", c, err)
	}
	greske = nil

	// ručno starije od očitanja koja baza sigurno ima se ne provjerava
	trazeno = nil
	staro := letvaStanja{id: o.bara.ID.String(), sada: k.sat(50).AddDate(0, 0, models.DrziPreuzimanjaDana+1)}
	if _, err := o.readings.prepoznatiZaStanje(o.ctx, staro, models.StanjeIspravka{RucnoKad: k.sat(50)}); err != nil || trazeno != nil {
		t.Errorf("staro ručno: traženo %v (%v)", trazeno, err)
	}
	// oko ručnog starijeg od uvodKvara čita se samo do uvodKvara iza njega
	o.readings.PostaviPrepoznateKvarove(func(_ context.Context, _ string, od, do time.Time) (models.RazdobljaKvara, error) {
		trazeno = append(trazeno, od, do)
		return nil, nil
	})
	staro.sada = k.sat(50).Add(2 * uvodKvara)
	if _, err := o.readings.prepoznatiZaStanje(o.ctx, staro, models.StanjeIspravka{RucnoKad: k.sat(50)}); err != nil ||
		!slices.Equal(trazeno, []time.Time{k.sat(50).Add(-uvodKvara), k.sat(50).Add(uvodKvara)}) {
		t.Errorf("ručno staro dvadeset dana: traženo %v (%v)", trazeno, err)
	}
	trazeno = []time.Time{k.sat(0)}
	drugi := o.readings.SPrepoznatimKvarovima(nil)
	if _, err := drugi.StanjeIspravka(o.ctx, o.bara.ID.String(), k.sat(100)); err != nil || len(trazeno) != 1 {
		t.Errorf("bez prepoznavanja: traženo %v (%v)", trazeno, err)
	}
	if _, err := o.readings.prepoznatiZaStanje(o.ctx, letvaStanja{id: "nema-je", sada: k.sat(100)}, models.StanjeIspravka{RucnoKad: k.sat(50)}); err == nil {
		t.Error("letva bez šifre nije javila grešku")
	}
}

// Greška pri čitanju ručnih očitanja ili vrijednosti uređaja uz njih se
// vraća, a ne postaje „ne čeka”.
func TestStanjeIspravkaGreskeCitanja(t *testing.T) {
	for sto, kvari := range map[string]string{
		"vrijednost uređaja uz ručno": `UPDATE readings SET sirovo_cm = 300.5 WHERE station_id = ? AND measured_at = ? AND source <> ?`,
		"ručno očitanje":              `UPDATE readings SET level_cm = 300.5 WHERE station_id = ? AND measured_at = ? AND source = ?`,
	} {
		t.Run(sto, func(t *testing.T) {
			o, kraj := novaOkolinaCekanja(t)
			defer kraj()
			k := noviKvarBare(o)
			o.preuzeto(o.bara, 0, k.redom(0, 100)...)
			o.rucno(o.bara, k.sat(50), 300)
			id := o.bara.ID.String()
			if _, err := o.readings.db.Exec(kvari, id, k.sat(50), models.ReadingSourceManual); err != nil {
				t.Fatal(err)
			}
			if _, err := o.readings.StanjeIspravka(o.ctx, id, k.sat(100)); err == nil {
				t.Error("ne da se pročitati, a greške nema")
			}
			prekinut, prekini := context.WithCancel(o.ctx)
			prekini()
			if _, err := o.readings.rucnaZaStanje(prekinut, letvaStanja{id: id}, &models.StanjeIspravka{}); err == nil {
				t.Error("prekinuto čitanje ručnih nije javilo grešku")
			}
		})
	}
}
