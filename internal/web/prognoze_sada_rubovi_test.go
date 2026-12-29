package web

import (
	"context"
	stdhtml "html"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Očitanje uređaja koje je sito izbacilo, a ne vidi u kvaru (ovdje iznad
// gornje granice letve), nema prednost pred ručnim iz istog sata ni kad je bliže punom satu
// i od ručnog se razlikuje manje od 150 cm. Brojevi su izmišljeni.
func TestPrednostUSatuBezIzbacenog(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	r.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 400}, true
	})
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	r.satno("srednja", sat.Add(-10*time.Hour), sat.Add(2*time.Hour), func(kad time.Time) int {
		if kad.Equal(sat) {
			return 480
		}
		return 390
	})
	rucno := 420
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: sat.Add(20 * time.Minute),
		LevelCm: &rucno, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
		VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	sva, p, err := r.h.ocitanjaISito(ctx, r.postaje["srednja"], sat.Add(-SadaUnatrag), sat.Add(3*time.Hour))
	if err != nil || p == nil || !p.Izbaceno(sat) || p.UKvaru(sat) || p.Rucni(sat) {
		t.Fatalf("proba: sito %v; iznad granice izbačeno %v, u kvaru %v, ručni sat %v", err, p != nil && p.Izbaceno(sat), p != nil && p.UKvaru(sat), p != nil && p.Rucni(sat))
	}
	for _, rd := range prednostUSatuSRucnim(sva, p) {
		if satOcitanjaWeb(rd.MeasuredAt) == satOcitanjaWeb(sat) && rd.Source != models.ReadingSourceManual {
			t.Errorf("u satu ručnog ostaje uređaj %+v", rd)
		}
	}
}

// Uređaj gubi prednost tek kad se od ručnog razlikuje više od 150 cm.
func TestPredalekoOdRucnog(t *testing.T) {
	for cm, zelim := range map[int]bool{250: false, 251: true, -50: false, -51: true} {
		rd := models.Reading{LevelCm: &cm, Source: models.ReadingSourceImport}
		if g := predalekoOdRucnog(rd, []int{100}); g != zelim {
			t.Errorf("uređaj %d, ručno 100: predaleko %v", cm, g)
		}
	}
	cm := 900
	if predalekoOdRucnog(models.Reading{LevelCm: &cm, Source: models.ReadingSourceManual}, []int{100}) {
		t.Error("ručno nikad nije predaleko od ručnog")
	}
}

// Oblačić uz broj od kojeg prognoza polazi kaže da broj dolazi od očitanja
// uređaja, a ne da jest to očitanje: lanac ga je mogao i pomaknuti.
func TestOblacicPolaskaOdUredjaja(t *testing.T) {
	g := izracunatoOblacic(PregledLetve{PolaziOdKvara: BezMjerenjaKvar})
	if !strings.Contains(g, "dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode") || strings.Contains(g, "to je očitanje") {
		t.Errorf("oblačić %q", g)
	}
}

// Kad se uređaj ne slaže s ručnim, krivo može biti i ručno, pa oblačić
// ne kaže da broj nije mjerenje vode.
func TestOblacicRazlikeSRucnim(t *testing.T) {
	g := izracunatoOblacic(PregledLetve{PolaziOdKvara: BezMjerenjaRazlikaRucno})
	if g != "Ovaj broj dolazi od očitanja mjernog uređaja. Od ručnog se razlikuje više od 150 cm, pa provjeri oba." {
		t.Errorf("oblačić %q", g)
	}
}

// Polazak od kvara vidi se i kad uređaj kasni više od 12 sati: lanac letvu
// u sredini ispravlja i po starijem očitanju, pa se gleda sve što se za
// „sada” čita.
func TestLanacIzKvaraKadUredjajDugoKasni(t *testing.T) {
	red := redTablice{uredjaj: "kvar izbačen poslije izdanja"}
	for _, kasni := range []time.Duration{13 * time.Hour, 20 * time.Hour} {
		t.Run(kasni.String(), func(t *testing.T) {
			s := sloziTablicu(t, red, kasni, true)
			provjeriRedTablice(t, s, "zdravo", "kvar")
		})
	}
}

// Broj lanca jednako daleko od očitanja iz kvara i od mjerenja ne znači da
// lanac polazi od kvara.
func TestLanacIzKvaraJednakoDaleko(t *testing.T) {
	s := sloziTablicu(t, redTablice{uredjaj: "kvar izbačen poslije izdanja"}, 0, false)
	sva, p, err := s.r.h.ocitanjaISito(context.Background(), s.r.postaje["srednja"], s.izdano.Add(-SadaUnatrag), s.izdano.Add(30*time.Minute))
	if err != nil || p == nil {
		t.Fatalf("sito: %v", err)
	}
	if x := lanacIzKvara(sva, *p, 760, 120); x != nil {
		t.Errorf("lanac 760 cm, jednako daleko od 1400 i 120, polazi od %+v", x)
	}
	if x := lanacIzKvara(sva, *p, 761, 120); x == nil {
		t.Error("lanac 761 cm, bliže 1400 nego 120, ne polazi od kvara")
	}
}

// Uređaj koji čeka drugo ručno očitanje ima i u satu ručnog razlog „čeka
// ručno očitanje”, a ne „u kvaru”, i kad je očitan prije ručnog: sito
// čekanje računa od punog sata.
func TestRazlogCekanjaUSatuRucnog(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	sat := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	r.satno("srednja", sat.Add(-10*time.Hour), sat.Add(time.Hour), mirno(140))
	rucno := 100
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: sat.Add(5 * time.Minute),
		LevelCm: &rucno, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
		VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	do := sat.Add(time.Hour + 30*time.Minute)
	c := r.h.readings.StanjeIspravka(ctx, r.postaje["srednja"].ID.String(), do).Cekanje()
	if !c.Ceka() || c.Stanje != models.CekaDrugoRucno {
		t.Fatalf("proba: čekanje %+v", c)
	}
	cm := 140
	x := models.Reading{MeasuredAt: sat, LevelCm: &cm, Source: models.ReadingSourceImport}
	if g := r.h.razlogBezMjerenja(ctx, r.postaje["srednja"], []models.Reading{x}, nil, false, do); g != BezMjerenjaCekaRucno {
		t.Errorf("razlog %q, želim %q (čekanje od %s)", g, BezMjerenjaCekaRucno, c.Od)
	}
}

// Srednjoj je mjerni uređaj prije 20 do 15 sati bio u kvaru, a zatim je
// zdrav; kasni sat. Lanac je pošao od zdravog očitanja, a stiže val, pa je
// broj lanca blizu starog kvara: uz porast i uz brzi pad. To nije polazak od
// kvara, nego „izračunato za”. Kad je zdravo stiglo tek poslije izdanja,
// lanac je mogao poći od kvara, pa natpis ostaje. Brojevi su izmišljeni.
func TestLanacNePolaziOdKvaraPrijeZdravog(t *testing.T) {
	for _, kvar := range []int{220, 20} {
		r := novaRijekaSKvarom(t)
		izdano := time.Now().UTC().Truncate(time.Hour)
		r.satno("srednja", izdano.Add(-71*time.Hour), izdano.Add(-time.Hour), func(kad time.Time) int {
			if !kad.Before(izdano.Add(-20*time.Hour)) && !kad.After(izdano.Add(-15*time.Hour)) {
				return kvar
			}
			return 120
		})
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-20*time.Hour), izdano.Add(-15*time.Hour), izdano, izdano); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		_, p, err := r.h.ocitanjaISito(ctx, r.postaje["srednja"], izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute))
		if err != nil || p == nil || !p.Izbaceno(izdano.Add(-18*time.Hour)) || p.Izbaceno(izdano.Add(-time.Hour)) {
			t.Fatalf("kvar %d: proba sita %v", kvar, err)
		}
		for _, s := range []struct {
			nastalo time.Time
			polazi  bool
		}{{time.Now().Add(time.Minute), false}, {time.Now().Add(-2 * time.Hour), true}} {
			letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": float64(kvar)}}}
			r.h.sadaMjerenjem(ctx, r.postaje, letve, izdano, s.nastalo)
			l := letve[0]
			natpis := izracunatoZa(l, izdano)
			if (l.PolaziOdKvara != "") != s.polazi || s.polazi == strings.HasPrefix(natpis, "izračunato za") {
				t.Errorf("kvar %d, zdravo stiglo prije izdanja %v: polazi od kvara %q, natpis %q", kvar, !s.polazi, l.PolaziOdKvara, natpis)
			}
		}
	}
}

// Lanac polazi od ručnog, a mjerni uređaj iz istog sata javlja broj koji se
// od ručnog razlikuje više od 150 cm: uz ručno piše koliko javlja uređaj.
// Ne kad je uređaj označen ili prepoznat u kvaru: ondje već piše razlog.
// Broj lanca je kao u pravom lancu: zdrav uređaj u :20 dalje je od punog
// sata nego ručno u :10, a uređaj u kvaru u :00 nema prednost. Uređaj u
// kvaru stoji u punom satu jer je sat tada uređajev, pa ga sito sudi; kad je
// ručno bliže, sito sat vodi kao ručni i natpis stoji i uz kvar
// (TestNatpisUzRucniSat). Brojevi su izmišljeni.
func TestUredjajNeSlazeSRucnim(t *testing.T) {
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	ctx := context.Background()
	for _, s := range []struct {
		ime   string
		cm    func(time.Time) int
		kvar  bool
		pomak time.Duration // uređaj u satu
		zelim string
	}{
		{"zdrav uređaj", mirno(128), false, 20 * time.Minute, "mjerni uređaj javlja 128 cm, ne slaže se s ručnim očitanjem"},
		{"označen kvar", mirno(128), true, 0, ""},
		{"prepoznat kvar", uKvaru(izdano.Add(-16*time.Hour), izdano), false, 0, ""},
		{"slaže se", mirno(390), false, 20 * time.Minute, ""},
	} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-71*time.Hour+s.pomak), izdano.Add(s.pomak), s.cm)
		r.rucno(izdano.Add(10*time.Minute), 400)
		if s.kvar {
			if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
				VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-3*time.Hour), izdano, izdano); err != nil {
				t.Fatal(err)
			}
		}
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 400}}}
		r.h.sadaMjerenjem(ctx, r.postaje, letve, izdano, time.Time{})
		l := letve[0]
		if l.Sada["vodostaj"] != 400 || l.PolaziOdKvara != "" || l.UredjajNeSlaze != s.zelim {
			t.Errorf("%s: sada %v, uz ručno %q", s.ime, l.Sada, l.UredjajNeSlaze)
		}
		opisane := make([]LetvaPrognoze, 1)
		opisiSada(opisane, letve, izdano)
		if opisane[0].SadaUredjaj != strings.Replace(s.zelim, " cm", "\u00a0cm", 1) {
			t.Errorf("%s: na kartici %q", s.ime, opisane[0].SadaUredjaj)
		}
	}
}

// Uređaj koji program prepoznaje u kvaru nema prednost pred ručnim ni kad
// se od njega razlikuje manje od 150 cm: zapeo je 16 sati na 250, a ručno
// kaže 130. Brojevi su izmišljeni.
func TestPrednostUSatuBezUredjajaUKvaru(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, func(kad time.Time) int {
		if !kad.Before(izdano.Add(-16 * time.Hour)) {
			return 250
		}
		return 120
	})
	r.rucno(izdano.Add(20*time.Minute), 130)
	sva, p, err := r.h.ocitanjaISito(ctx, r.postaje["srednja"], izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute))
	if err != nil || p == nil || !p.UKvaru(izdano) || p.Izbaceno(izdano) || p.Rucni(izdano) {
		t.Fatalf("proba: sito %v; u kvaru %v, izbačeno %v, ručni sat %v", err, p != nil && p.UKvaru(izdano), p != nil && p.Izbaceno(izdano), p != nil && p.Rucni(izdano))
	}
	for _, rd := range prednostUSatuSRucnim(sva, p) {
		if satOcitanjaWeb(rd.MeasuredAt) == satOcitanjaWeb(izdano) && rd.Source != models.ReadingSourceManual {
			t.Errorf("u satu ručnog ostaje uređaj u kvaru %+v", rd)
		}
	}
}

// U satu ručnog očitanja uređaj javlja dva broja: jedan se s ručnim slaže,
// drugi ne. Natpis o uređaju ne stoji, jer se uređaj u tom satu i slaže;
// bez onog koji se slaže stoji. Brojevi su izmišljeni.
func TestUredjajSeUSatuISlaze(t *testing.T) {
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	cm := func(v int) *int { return &v }
	rucno := models.Reading{MeasuredAt: sat.Add(10 * time.Minute), LevelCm: cm(400), Source: models.ReadingSourceManual}
	ne := models.Reading{MeasuredAt: sat, LevelCm: cm(128), Source: models.ReadingSourceImport}
	slaze := models.Reading{MeasuredAt: sat.Add(20 * time.Minute), LevelCm: cm(395), Source: models.ReadingSourceImport}
	if x := uredjajUzRucno([]models.Reading{ne, rucno, slaze}, rucno, nil); x != nil {
		t.Errorf("uz uređaj koji se slaže: %+v", x)
	}
	if x := uredjajUzRucno([]models.Reading{ne, rucno}, rucno, nil); x == nil || *x.LevelCm != 128 {
		t.Errorf("bez uređaja koji se slaže: %+v", x)
	}
	// od dva koja se ne slažu natpis kaže onaj bliži punom satu
	dalje := models.Reading{MeasuredAt: sat.Add(-25 * time.Minute), LevelCm: cm(900), Source: models.ReadingSourceImport}
	blize := models.Reading{MeasuredAt: sat.Add(20 * time.Minute), LevelCm: cm(800), Source: models.ReadingSourceImport}
	for _, red := range [][]models.Reading{{dalje, blize, rucno}, {blize, dalje, rucno}} {
		if x := uredjajUzRucno(red, rucno, nil); x == nil || *x.LevelCm != 800 {
			t.Errorf("od dva koja se ne slažu: %+v", x)
		}
	}
}

// Kartica uz ručno u „sada” ispiše redak o uređaju koji se ne slaže, a
// bez njega retka nema. Brojevi su izmišljeni.
func TestKarticaRedakOUredjaju(t *testing.T) {
	for _, uz := range []string{"mjerni uređaj javlja 128\u00a0cm, ne slaže se s ručnim očitanjem", ""} {
		x := LetvaPrognoze{Naziv: "Izmišljena Srednja", SadaCm: "400", SadaIzmjereno: "izmjereno u 10:10", SadaUredjaj: uz}
		html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
			CurrentUser: &models.User{FullName: "P"}, ActiveNav: "prognoze", Izdano: "23.9.2026. u 11:00",
			Tablice: []TablicaPrognoza{{Naslov: "Potok", Letve: []LetvaPrognoze{x}}}}))
		redak := `<div class="prog-druga prog-polazi" title="Lanac polazi od ručnog očitanja. Provjeri i ručno očitanje i mjerni uređaj.">` + uz + `</div>`
		if uz != "" && !strings.Contains(html, redak) || uz == "" && strings.Contains(html, "Lanac polazi od ručnog očitanja") {
			t.Errorf("redak %q nije kako treba", uz)
		}
	}
}

// Kartica uz ručno očitanje kaže od kada je mjerni uređaj u kvaru.
func TestKarticaRedakOKvaru(t *testing.T) {
	x := LetvaPrognoze{Naziv: "Izmišljena Srednja", SadaCm: "400", SadaIzmjereno: "ručno očitanje u 10:10",
		SadaStanjeUredjaja: "mjerni uređaj je u kvaru od 20. 9. u 0 h"}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "P"}, ActiveNav: "prognoze", Izdano: "23.9.2026. u 11:00",
		Tablice: []TablicaPrognoza{{Naslov: "Potok", Letve: []LetvaPrognoze{x}}}}))
	for _, zelim := range []string{`<div class="prog-druga">ručno očitanje u 10:10</div>`,
		`<div class="prog-druga prog-polazi">mjerni uređaj je u kvaru od 20. 9. u 0 h</div>`} {
		if !strings.Contains(html, zelim) {
			t.Errorf("na kartici nema %q", zelim)
		}
	}
}

// Lanac smije krenuti od kvara kad poslije kvara nije stiglo dobro
// očitanje koje je lanac mogao uzeti. A: dobro očitanje je iz sata izdanja,
// pa lanac od njega nije krenuo. B: dobro očitanje iz ranijeg sata
// izmijenjeno je poslije nastanka izdanja. C: dobro očitanje iz ranijeg
// sata upisano je prije nastanka, a poslije nije mijenjano, pa broj lanca
// je izračunat od njega. Brojevi su izmišljeni.
func TestZdravoPrijeIzdanjaKojeLanacVidi(t *testing.T) {
	izdano := time.Now().UTC().Truncate(time.Hour)
	for _, s := range []struct {
		ime              string
		zdravo           time.Time // jedino dobro očitanje poslije kvara
		mijenjanoPoslije bool
		polazi           bool
	}{
		{"A: iz sata izdanja", izdano, false, true},
		{"B: izmijenjeno poslije nastanka", izdano.Add(-time.Hour), true, true},
		{"C: upisano prije, poslije nije mijenjano", izdano.Add(-time.Hour), false, false},
	} {
		r := novaRijekaSKvarom(t)
		kvarDo := s.zdravo.Add(-time.Hour)
		r.satno("srednja", izdano.Add(-71*time.Hour), kvarDo, func(kad time.Time) int {
			if !kad.Before(izdano.Add(-6 * time.Hour)) {
				return 150
			}
			return 120
		})
		r.upisi("srednja", s.zdravo, 120, models.ReadingSourceImport)
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-6*time.Hour), kvarDo, izdano, izdano); err != nil {
			t.Fatal(err)
		}
		nastalo := time.Now().Add(time.Minute)
		if s.mijenjanoPoslije {
			if _, err := r.baza.Exec(`UPDATE readings SET updated_at = ? WHERE measured_at = ?`, nastalo.Add(time.Minute).UTC(), s.zdravo); err != nil {
				t.Fatal(err)
			}
		}
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 150}}}
		r.h.sadaIzdanja(context.Background(), r.postaje, letve, izdanjeNastalo(t, izdano, nastalo), izdano)
		l := letve[0]
		if l.Sada["vodostaj"] != 120 || (l.PolaziOdKvara != "") != s.polazi {
			t.Errorf("%s: sada %v, polazi od kvara %q", s.ime, l.Sada, l.PolaziOdKvara)
		}
	}
}

// izdanjeNastalo je čitač prognoza sa zapisom da je izdanje izdano
// napravljeno u trenutku nastalo.
func izdanjeNastalo(t *testing.T, izdano, nastalo time.Time) *CitacPrognoza {
	t.Helper()
	baza, err := prognoza.Otvori(filepath.Join(t.TempDir(), "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // privremena baza testa
	if _, err := baza.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, ?)`, izdano.Unix()/3600, nastalo.Unix()); err != nil {
		t.Fatal(err)
	}
	return &CitacPrognoza{db: baza}
}

// Kad je ručno bliže punom satu, sito sat vodi kao ručni i o uređaju ne
// sudi, pa natpis o uređaju stoji i uz označen kvar. Rečenica je i tada
// točna: uređaj javlja broj koji se s ručnim ne slaže. Brojevi su
// izmišljeni.
func TestNatpisUzRucniSat(t *testing.T) {
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour+20*time.Minute), izdano.Add(20*time.Minute), mirno(128))
	r.rucno(izdano.Add(10*time.Minute), 400)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-3*time.Hour), izdano, izdano); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 400}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 400 || l.UredjajNeSlaze != "mjerni uređaj javlja 128 cm, ne slaže se s ručnim očitanjem" {
		t.Errorf("sada %v, uz ručno %q", l.Sada, l.UredjajNeSlaze)
	}
}

// Šiljak mjernog uređaja u satu ručnog očitanja sito izbaci, a uređaj nije
// u kvaru: uz takvo očitanje natpis o uređaju ne stoji, jer to očitanje ni
// lanac ni sito ne uzimaju. Brojevi su izmišljeni.
func TestNatpisBezIzbacenogUredjaja(t *testing.T) {
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano.Add(2*time.Hour), func(kad time.Time) int {
		if kad.Equal(izdano) {
			return 1400
		}
		return 400
	})
	r.rucno(izdano.Add(10*time.Minute), 400)
	_, p, err := r.h.ocitanjaISito(context.Background(), r.postaje["srednja"], izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute))
	if err != nil || !p.Izbaceno(izdano) || p.UKvaru(izdano) {
		t.Fatalf("proba: šiljak izbačen %v, u kvaru %v, %v", p.Izbaceno(izdano), p.UKvaru(izdano), err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 400}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 400 || l.UredjajNeSlaze != "" {
		t.Errorf("sada %v, uz ručno %q", l.Sada, l.UredjajNeSlaze)
	}
}

// Uređaj koji se oporavio u satu izdanja (najviše pola sata od sata izdanja)
// ne smije izgledati kao da prognoza polazi od ranijeg kvara kad se polazni
// broj prognoze na zaokruženi centimetar slaže s dobrim očitanjem iz tog
// sata. Kvar koji još traje i dalje daje „polazi od kvara”.
func TestOporavakUSatuIzdanja(t *testing.T) {
	ctx := context.Background()
	izdano := time.Date(2026, 10, 14, 10, 0, 0, 0, time.UTC)
	kvarOd, kvarDo := izdano.Add(-6*time.Hour), izdano.Add(-time.Hour)

	postavi := func(otvorenKvar bool, dodaj func(r *rijekaSKvarom), racun float64) PregledLetve {
		t.Helper()
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-71*time.Hour), kvarDo, func(kad time.Time) int {
			if !kad.Before(kvarOd) {
				return 150
			}
			return 120
		})
		var kraj *time.Time
		if !otvorenKvar {
			kraj = &kvarDo
		}
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, kvarOd, kraj, izdano, izdano); err != nil {
			t.Fatal(err)
		}
		dodaj(r)
		nastalo := time.Now().Add(time.Minute)
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": racun}}}
		r.h.sadaIzdanja(ctx, r.postaje, letve, izdanjeNastalo(t, izdano, nastalo), izdano)
		return letve[0]
	}

	t.Run("dobro očitanje pola sata prije", func(t *testing.T) {
		l := postavi(false, func(r *rijekaSKvarom) {
			r.upisi("srednja", izdano.Add(-30*time.Minute), 150, models.ReadingSourceImport)
			r.upisi("srednja", izdano.Add(20*time.Minute), 120, models.ReadingSourceImport)
		}, 150.3)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != "" {
			t.Errorf("sada=%v polazi=%q, želim bez polaska od kvara", l.Sada, l.PolaziOdKvara)
		}
	})

	t.Run("dobro očitanje u punom satu uz desetminutna", func(t *testing.T) {
		l := postavi(false, func(r *rijekaSKvarom) {
			r.upisi("srednja", izdano, 150, models.ReadingSourceImport)
			r.upisi("srednja", izdano.Add(10*time.Minute), 135, models.ReadingSourceImport)
			r.upisi("srednja", izdano.Add(20*time.Minute), 120, models.ReadingSourceImport)
		}, 150)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != "" {
			t.Errorf("sada=%v polazi=%q, želim bez polaska od kvara", l.Sada, l.PolaziOdKvara)
		}
	})

	t.Run("dobro očitanje pola sata poslije", func(t *testing.T) {
		l := postavi(false, func(r *rijekaSKvarom) {
			// U istom trenutku +30 min automatsko (120) ima prednost pred ručnim (150)
			r.upisi("srednja", izdano.Add(30*time.Minute), 120, models.ReadingSourceImport)
			r.rucno(izdano.Add(30*time.Minute), 150)
		}, 150)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != "" {
			t.Errorf("sada=%v polazi=%q, želim bez polaska od kvara", l.Sada, l.PolaziOdKvara)
		}
	})

	t.Run("kvar koji još traje", func(t *testing.T) {
		l := postavi(true, func(r *rijekaSKvarom) {
			r.upisi("srednja", izdano, 150, models.ReadingSourceImport)
			r.rucno(izdano.Add(5*time.Minute), 120)
		}, 150)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != BezMjerenjaKvar {
			t.Errorf("sada=%v polazi=%q, želim %q", l.Sada, l.PolaziOdKvara, BezMjerenjaKvar)
		}
	})

	t.Run("ručno očitanje u satu izdanja", func(t *testing.T) {
		l := postavi(false, func(r *rijekaSKvarom) {
			r.rucno(izdano, 150)
			r.upisi("srednja", izdano.Add(30*time.Minute), 120, models.ReadingSourceImport)
		}, 150)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != "" {
			t.Errorf("sada=%v polazi=%q, želim bez polaska od kvara", l.Sada, l.PolaziOdKvara)
		}
	})

	t.Run("uređaj u kvaru u satu s ručnim ne vrijedi kao dobro očitanje", func(t *testing.T) {
		l := postavi(true, func(r *rijekaSKvarom) {
			// Ručno bliže punom satu pa sito sat vodi kao ručni; uređaj u +10 min nije dobar
			r.rucno(izdano, 120)
			r.upisi("srednja", izdano.Add(10*time.Minute), 150, models.ReadingSourceImport)
		}, 150)
		if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != BezMjerenjaKvar {
			t.Errorf("sada=%v polazi=%q, želim %q", l.Sada, l.PolaziOdKvara, BezMjerenjaKvar)
		}
	})
}
