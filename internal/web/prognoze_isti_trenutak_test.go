package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// rucnoNaSrednju upisuje pouzdano ručno očitanje Srednje.
func (r *rijekaSKvarom) rucnoNaSrednju(kad time.Time, cm int) {
	r.t.Helper()
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
		LevelCm: &cm, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
		VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		r.t.Fatal(err)
	}
}

// Vodočuvar upiše 7:00, a mjerni uređaj u kvaru javlja u isti puni sat.
// Graf u Excelu, „Zadnje mjerenje” i jutro profila pokazuju ručno
// očitanje, kojim god redom su upisani. Kvar je ili pod ručnom oznakom ili
// tri sata koja program još ne prepoznaje. Brojevi su izmišljeni.
func TestRucnoIKvarUIstomTrenutku(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	sedam := dan.Add(7 * time.Hour)
	for _, kvar := range []string{"oznaka", "neprepoznat"} {
		for _, rucnoPrvo := range []bool{false, true} {
			ime := fmt.Sprintf("%s, ručno upisano prvo %v", kvar, rucnoPrvo)
			r := novaRijekaSKvarom(t)
			ctx := context.Background()
			r.satno("gornja", dan.Add(-70*time.Hour), sedam, mirno(60))
			od := sedam
			if kvar == "neprepoznat" {
				od = sedam.Add(-2 * time.Hour)
			} else if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
				VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, sedam.Add(-30*time.Minute), dan, dan); err != nil {
				t.Fatal(err)
			}
			r.satno("srednja", dan.Add(-70*time.Hour), od.Add(-time.Hour), mirno(120))
			if rucnoPrvo {
				r.rucnoNaSrednju(sedam, 125)
			}
			r.satno("srednja", od, sedam, mirno(900))
			if !rucnoPrvo {
				r.rucnoNaSrednju(sedam, 125)
			}
			st := r.postaje["srednja"]
			if m, _, _, err := r.h.mjerenoSatno(ctx, st, sedam, 3); err != nil || m[0] != 125 {
				t.Errorf("%s: graf %v u 7 h, želim 125", ime, m[0])
			}
			if z := r.h.zadnjeMjerenje(ctx, st, sedam); !strings.HasPrefix(z, "Zadnje mjerenje: 125 cm") {
				t.Errorf("%s: %q", ime, z)
			}
			if j := r.h.jutarnje(ctx, r.postaje, []string{"srednja"}, sedam.Add(30*time.Minute)); j.Cm["srednja"] != 125 {
				t.Errorf("%s: jutro %v, želim 125", ime, j.Cm["srednja"])
			}
		}
	}
}

// Jutro profila ima svoje pravilo: ručno očitanje oko 7 h ima prednost i
// kad je uređaj bliže punom satu. Izbor jednog očitanja u satu ne smije ga
// maknuti prije toga. Brojevi su izmišljeni.
func TestJutroUzimaRucnoIUzBlizeUredjaj(t *testing.T) {
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	sedam := dan.Add(7 * time.Hour)
	for _, rucno := range []time.Duration{-20 * time.Minute, 10 * time.Minute, 25 * time.Minute} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", dan.Add(-30*time.Hour), sedam, mirno(120))
		r.rucnoNaSrednju(sedam.Add(rucno), 131)
		j := r.h.jutarnje(context.Background(), r.postaje, []string{"srednja"}, sedam.Add(time.Hour))
		if j.Cm["srednja"] != 131 || !j.Kad["srednja"].Equal(sedam.Add(rucno)) {
			t.Errorf("ručno u 7 h %+v: jutro %v u %s, želim 131", rucno, j.Cm["srednja"], j.Kad["srednja"])
		}
	}
}

// Ručno je upisano u 11:10, a očitanje uređaja iz 11:00, pod oznakom kvara,
// stigne tek nakon prvog otvaranja. „Zadnje mjerenje” i tada ostaje ručno,
// i kad se uređaj od ručnog razlikuje manje od 150 cm. Brojevi su
// izmišljeni.
func TestZadnjeMjerenjeKadUredjajStignePoslije(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jedanaest := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
	r.satno("srednja", dan.Add(-70*time.Hour), jedanaest.Add(-time.Hour), mirno(120))
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, jedanaest.Add(-30*time.Minute), dan, dan); err != nil {
		t.Fatal(err)
	}
	r.rucnoNaSrednju(jedanaest.Add(10*time.Minute), 125)
	st := r.postaje["srednja"]
	izdano := jedanaest.Add(20 * time.Minute)
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 125 cm") {
		t.Fatalf("prije uređaja: %q", z)
	}
	r.upisi("srednja", jedanaest, 200, models.ReadingSourceImport)
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 125 cm") {
		t.Errorf("uređaj stigao poslije: %q", z)
	}
}

// Uređaj je dva dana u kvaru pod oznakom, a vodočuvar letvu očitava svakih
// 12 sati. Na grafu u Excelu ručna očitanja spaja crta, kao na letvi bez
// uređaja, a rupa ostaje između zadnjeg zdravog očitanja uređaja i prvog
// ručnog. Brojevi su izmišljeni.
func TestGrafSpajaRucnaZaVrijemeKvara(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	r := novaRijekaSKvarom(t)
	pocetak := izdano.Add(-54 * time.Hour)
	r.satno("gornja", dan.Add(-90*time.Hour), izdano, mirno(60))
	r.satno("srednja", dan.Add(-90*time.Hour), izdano, func(kad time.Time) int {
		if kad.Before(pocetak) {
			return 120
		}
		return 900
	})
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, pocetak, dan, dan); err != nil {
		t.Fatal(err)
	}
	for h := 0; h <= 48; h += 12 {
		r.rucnoNaSrednju(pocetak.Add(time.Duration(h+3)*time.Hour+5*time.Minute), 130+h)
	}
	izdanoH := izdano.Unix() / 3600
	data := PrognozePageData{IzdanoSat: izdanoH,
		Tablice:  []TablicaPrognoza{{Letve: []LetvaPrognoze{{Kod: "srednja", Naziv: "Letva srednja", Racuna: "vodostaj"}}}},
		postajeM: r.postaje,
		prikaz:   map[string]nizPrikaza{"srednja": prikazLetve(0, PregledLetve{Letva: "srednja"}, nil, nil, izdanoH)},
	}
	g := r.h.nizoviGrafova(context.Background(), data)
	if len(g) != 1 {
		t.Fatalf("grafova %d", len(g))
	}
	v, i := g[0].izmjereno, GrafUnatragSati
	prvo := i - 54 + 3
	for sat := prvo; sat <= prvo+48; sat++ {
		if zelim := 130 + float64(sat-prvo); !(math.Abs(v[sat]-zelim) <= 0.01) {
			t.Errorf("sat %d: %v, želim %v (crta između ručnih)", sat-i, v[sat], zelim)
		}
	}
	for sat := i - 54; sat < prvo; sat++ {
		if !math.IsNaN(v[sat]) {
			t.Errorf("sat %d: %v, želim rupu između uređaja i prvog ručnog", sat-i, v[sat])
		}
	}
}

// Srednjoj mjerni uređaj zadnjih 14 sati javlja 1400 cm, a Gornja šuti, pa
// kvar ne potvrđuje nijedna susjedna letva i lanac ga uzima. Vodočuvar je u
// istom satu očitao 1300 cm, dalje od punog sata od uređaja. „Zadnje
// mjerenje” je ručno: uređaj u kvaru nema prednost ni kad se od ručnog
// razlikuje manje od 150 cm. Brojevi su izmišljeni.
func TestZadnjeMjerenjeRucnoUzKvarKojiLanacUzima(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	r.rucnoNaSrednju(izdano.Add(-50*time.Minute), 1300)
	st := r.postaje["srednja"]
	sva, p, err := r.h.ocitanjaISito(context.Background(), st, izdano.Add(-3*time.Hour), izdano)
	if err != nil || p == nil || !p.UKvaru(izdano.Add(-time.Hour)) || p.Izbaceno(izdano.Add(-time.Hour)) || len(sva) == 0 {
		t.Fatalf("proba: uređaj u 8 h nije u kvaru koji lanac uzima (%v)", err)
	}
	if z := r.h.zadnjeMjerenje(context.Background(), st, izdano.Add(-30*time.Minute)); !strings.HasPrefix(z, "Zadnje mjerenje: 1300 cm") {
		t.Errorf("%q", z)
	}
}

// Mjerni uređaj Srednje tri sata javlja 1400 cm, što program još ne
// prepoznaje kao kvar, a vodočuvar je deset minuta prije punog sata
// zadnjeg od njih očitao 125 cm. „Sada” je ručno očitanje: uređaj se od
// njega razlikuje više od 150 cm, pa u tom satu nema prednost. Brojevi su
// izmišljeni.
func TestSadaRucnoUzNeprepoznatKvar(t *testing.T) {
	u, _ := probaMedjuletve(t)
	u.nacin = models.PrognozaKombinacija
	izdano := time.Unix(u.izdanoH*3600, 0).UTC()
	r := novaRijekaSKvarom(t)
	u.postaje = r.postaje
	r.satno("gornja", izdano.Add(-47*time.Hour), izdano, mirno(60))
	r.satno("srednja", izdano.Add(-47*time.Hour), izdano.Add(-4*time.Hour), mirno(120))
	r.satno("srednja", izdano.Add(-3*time.Hour), izdano.Add(-time.Hour), mirno(1400))
	r.rucnoNaSrednju(izdano.Add(-70*time.Minute), 125)
	r.h.sadaMjerenjem(context.Background(), r.postaje, u.pregled, izdano, time.Time{})
	if l := u.pregled[1]; l.Sada["vodostaj"] != 125 || !l.SadaKad.Equal(izdano.Add(-70*time.Minute)) {
		t.Errorf("sada %v u %s, želim ručnih 125 cm", l.Sada, l.SadaKad)
	}
}

// Vodočuvar upiše 6:00 prije uređaja, a uređaj je pod oznakom kvara na 900
// i oko 7 h nema dobrog očitanja. Sito sat 6 uzima kao ručni i o uređaju
// iz tog sata ne kaže ništa, pa bi uređaj ostao u mjerenjima. Jutro
// profila mora biti ručno, i kad uređaj stigne tek poslije zapamćenog suda
// sita. Brojevi su izmišljeni.
func TestJutroBezUredjajaIzSataRucnog(t *testing.T) {
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	sest := dan.Add(6 * time.Hour)
	for _, poslije := range []bool{false, true} {
		r := novaRijekaSKvarom(t)
		ctx := context.Background()
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, sest.Add(-30*time.Minute), dan, dan); err != nil {
			t.Fatal(err)
		}
		r.satno("srednja", dan.Add(-30*time.Hour), sest.Add(-time.Hour), mirno(120))
		r.rucnoNaSrednju(sest, 125)
		sada := dan.Add(8*time.Hour + 30*time.Minute)
		if poslije {
			// prvo otvaranje zapamti sud sita bez uređaja iz 6:00
			_ = r.h.jutarnje(ctx, r.postaje, []string{"srednja"}, sada)
			r.satno("srednja", sest, sest, mirno(900))
		} else {
			r.satno("srednja", sest, sest.Add(2*time.Hour), mirno(900))
		}
		if j := r.h.jutarnje(ctx, r.postaje, []string{"srednja"}, sada); j.Cm["srednja"] != 125 {
			t.Errorf("uređaj stigao poslije suda %v: jutro %v, želim 125", poslije, j.Cm["srednja"])
		}
	}
}

// Uređaj je predaleko tek kad se ne slaže ni s jednim ručnim iz sata: jedno
// krivo ručno ne smije prevagnuti nad uređajem koji se slaže s drugim
// ručnim. Bez ručnih nije predaleko. Brojevi su izmišljeni.
func TestPredalekoOdSvihRucnih(t *testing.T) {
	cm := 128
	rd := models.Reading{LevelCm: &cm, Source: models.ReadingSourceImport}
	for _, s := range []struct {
		rucni []int
		zelim bool
	}{{nil, false}, {[]int{}, false}, {[]int{1300, 130}, false}, {[]int{130, 1300}, false}, {[]int{1300, 1290}, true}} {
		if g := predalekoOdRucnog(rd, s.rucni); g != s.zelim {
			t.Errorf("uređaj 128, ručna %v: predaleko %v", s.rucni, g)
		}
	}
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	ocitanje := func(min, cm int, izvor string) models.Reading {
		return models.Reading{MeasuredAt: sat.Add(time.Duration(min) * time.Minute), LevelCm: &cm, Source: izvor}
	}
	minute := []int{5, 15, 25}
	for krivo := range minute {
		for dobro := range minute {
			if dobro == krivo {
				continue
			}
			sva := []models.Reading{ocitanje(0, 128, models.ReadingSourceImport),
				ocitanje(minute[krivo], 1300, models.ReadingSourceManual), ocitanje(minute[dobro], 130, models.ReadingSourceManual)}
			uzeto := prednostUSatuSRucnim(sva, nil)
			if len(uzeto) != 1 || *uzeto[0].LevelCm != 128 {
				t.Errorf("krivo ručno u 11:%02d, dobro u 11:%02d: uzeto %+v", minute[krivo], minute[dobro], uzeto)
			}
		}
	}
}

// Kad se opis oznaka ne da pročitati, odgovor sita se ne pamti ni kad se
// opis u istom zahtjevu traži drugi put.
func TestStanjeSitaGreskaUZahtjevu(t *testing.T) {
	citanja := 0
	h := &PrognozeHandler{stanjeSita: func(context.Context, string) (string, error) {
		citanja++
		return "", errors.New("oznake se ne daju pročitati")
	}}
	ctx := uzStanjeSita(context.Background())
	for i := range 2 {
		if _, pamti := h.stanjeZaSito(ctx, "srednja"); pamti {
			t.Errorf("%d. put u zahtjevu: odgovor sita bi se pamtio", i+1)
		}
	}
	if citanja != 1 {
		t.Errorf("opis čitan %d puta u jednom zahtjevu, želim jednom", citanja)
	}
}

// Uređaj pod oznakom kvara javlja 200, a ručno 125: razlika je manja od
// 150 cm, pa je drži samo oznaka. Ručno ima prednost i kad je uređaj
// bliže punom satu i kad su u istom trenutku, u „sada”, na grafu i u
// „Zadnje mjerenje”, i kad ručno stigne poslije zapamćenog suda sita koji
// je sat vodio kao uređaj. Brojevi su izmišljeni.
func TestOznacenKvarBliziOdNajvecegIspravka(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jedanaest := dan.Add(11 * time.Hour)
	for _, rucno := range []time.Duration{10 * time.Minute, 0, 20 * time.Minute} {
		r := novaRijekaSKvarom(t)
		ctx := context.Background()
		r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, jedanaest.Add(-30*time.Minute), dan, dan); err != nil {
			t.Fatal(err)
		}
		r.satno("srednja", dan.Add(-70*time.Hour), jedanaest, func(kad time.Time) int {
			if kad.Before(jedanaest) {
				return 120
			}
			return 200
		})
		st := r.postaje["srednja"]
		if rucno == 20*time.Minute {
			// sud sita bez ručnog ostaje zapamćen: ručno je u satu koji je već gledan
			if _, _, err := r.h.ocitanjaISito(ctx, st, jedanaest.Add(-SadaUnatrag), jedanaest.Add(30*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		r.rucnoNaSrednju(jedanaest.Add(rucno), 125)
		sva, p, err := r.h.ocitanjaISito(ctx, st, jedanaest.Add(-SadaUnatrag), jedanaest.Add(30*time.Minute))
		if err != nil || p == nil || !p.Izbaceno(jedanaest) {
			t.Fatalf("ručno u 11:%02.0f: proba sita %v", rucno.Minutes(), err)
		}
		for _, rd := range prednostUSatuSRucnim(sva, p) {
			if satOcitanjaWeb(rd.MeasuredAt) == satOcitanjaWeb(jedanaest) && rd.Source != models.ReadingSourceManual {
				t.Errorf("ručno u 11:%02.0f: u satu ostaje uređaj pod oznakom", rucno.Minutes())
			}
		}
		if m, _, _, err := r.h.mjerenoSatno(ctx, st, jedanaest, 3); err != nil || m[0] != 125 {
			t.Errorf("ručno u 11:%02.0f: graf %v u 11 h, želim 125", rucno.Minutes(), m[0])
		}
		if z := r.h.zadnjeMjerenje(ctx, st, jedanaest.Add(20*time.Minute)); !strings.HasPrefix(z, "Zadnje mjerenje: 125 cm") {
			t.Errorf("ručno u 11:%02.0f: %q", rucno.Minutes(), z)
		}
	}
}

// Uređaj bez kvara koji se od ručnog razlikuje točno 150 cm još se slaže s
// njim i, bliže punom satu, zadržava prednost; 151 cm više nije. Brojevi
// su izmišljeni.
func TestPrednostNaGraniciNajvecegIspravka(t *testing.T) {
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	for uredjaj, zelim := range map[int]string{275: models.ReadingSourceImport, 276: models.ReadingSourceManual} {
		u, rucno := uredjaj, 125
		sva := []models.Reading{{MeasuredAt: sat, LevelCm: &u, Source: models.ReadingSourceImport},
			{MeasuredAt: sat.Add(10 * time.Minute), LevelCm: &rucno, Source: models.ReadingSourceManual}}
		if g := prednostUSatuSRucnim(sva, nil); len(g) != 1 || g[0].Source != zelim {
			t.Errorf("uređaj %d, ručno 125: uzeto %+v, želim %s", uredjaj, g, zelim)
		}
	}
}

// Zdrav uređaj i ručno u istom trenutku: „sada” i graf u Excelu uzimaju
// isto očitanje, ono prije upisano, kojim god redom su upisani. Brojevi su
// izmišljeni.
func TestIstiTrenutakSadaIGrafJednako(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jedanaest := dan.Add(11 * time.Hour)
	for _, rucnoPrvo := range []bool{false, true} {
		r := novaRijekaSKvarom(t)
		ctx := context.Background()
		r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
		r.satno("srednja", dan.Add(-70*time.Hour), jedanaest.Add(-time.Hour), mirno(120))
		if rucnoPrvo {
			r.rucnoNaSrednju(jedanaest, 131)
			time.Sleep(2 * time.Millisecond)
		}
		r.upisi("srednja", jedanaest, 120, models.ReadingSourceImport)
		if !rucnoPrvo {
			time.Sleep(2 * time.Millisecond)
			r.rucnoNaSrednju(jedanaest, 131)
		}
		zelim := 120.0
		if rucnoPrvo {
			zelim = 131
		}
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": zelim}}}
		r.h.sadaMjerenjem(ctx, r.postaje, letve, jedanaest, time.Time{})
		m, _, _, err := r.h.mjerenoSatno(ctx, r.postaje["srednja"], jedanaest, 3)
		if err != nil {
			t.Fatal(err)
		}
		if letve[0].Sada["vodostaj"] != zelim || m[0] != zelim {
			t.Errorf("ručno upisano prvo %v: sada %v, graf %v, želim %v", rucnoPrvo, letve[0].Sada["vodostaj"], m[0], zelim)
		}
	}
}

// Uređaj iznad gornje granice letve sito izbacuje, ali ne vidi u kvaru. U
// satu s ručnim graf u Excelu i „Zadnje mjerenje” uzimaju ručno i kad je
// uređaj bliže punom satu i od ručnog se razlikuje manje od 150 cm.
// Brojevi su izmišljeni.
func TestGrafBezIzbacenogUSatuRucnog(t *testing.T) {
	izmisljeniSusjedi(t)
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	r.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 400}, true
	})
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	r.satno("gornja", sat.Add(-70*time.Hour), sat, mirno(60))
	r.satno("srednja", sat.Add(-70*time.Hour), sat, func(kad time.Time) int {
		if kad.Equal(sat) {
			return 480
		}
		return 390
	})
	r.rucnoNaSrednju(sat.Add(20*time.Minute), 420)
	st := r.postaje["srednja"]
	_, p, err := r.h.ocitanjaISito(ctx, st, sat.Add(-SadaUnatrag), sat.Add(30*time.Minute))
	if err != nil || p == nil || !p.Izbaceno(sat) || p.UKvaru(sat) || p.Rucni(sat) {
		t.Fatalf("proba sita: %v", err)
	}
	if m, _, _, err := r.h.mjerenoSatno(ctx, st, sat, 3); err != nil || m[0] != 420 {
		t.Errorf("graf %v u 11 h, želim ručno 420", m[0])
	}
	if z := r.h.zadnjeMjerenje(ctx, st, sat.Add(30*time.Minute)); !strings.HasPrefix(z, "Zadnje mjerenje: 420 cm") {
		t.Errorf("%q, želim ručno 420", z)
	}
}
