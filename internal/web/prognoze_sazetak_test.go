package web

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

func pf(v float64) *float64 { return &v }

// Rečenica rijeke: pada/raste/stabilna, jedna točka na kraju, novi zabilježeni
// vodostaj samo kad se razlikuje i zaokružen.
func TestRecenicaRijeke(t *testing.T) {
	naslovi := []string{"pet 2.10.", "sub 3.10.", "ned 4.10.", "pon 5.10.", "uto 6.10."}
	osijek := postajaSazetka{Ime: "Osijek", Sada: pf(-193), Naslovi: naslovi,
		Dani: []*float64{pf(-196), pf(-197), pf(-199), pf(-200), pf(-200.6)}, Min: &Krajnost{Cm: -201, Godina: 2026}}
	s := recenicaRijeke("Drava", []postajaSazetka{osijek})
	if !strings.HasPrefix(s, "Drava pada: Osijek s −193 na −201 cm do 6. 10.") || strings.Contains(s, "..") {
		t.Errorf("rečenica: %q", s)
	}
	if strings.Contains(s, "novi zabilježeni") {
		t.Errorf("−200,6 zaokruženo je −201, isto kao dosadašnji minimum: %q", s)
	}
	batina := postajaSazetka{Ime: "Batina", Sada: pf(-131), SadaQ: pf(539), Naslovi: naslovi,
		Dani: []*float64{pf(-143), pf(-145), pf(-148), pf(-149), pf(-148)}, DaniQ: []*float64{nil, nil, nil, nil, pf(454)},
		Min: &Krajnost{Cm: -147, Godina: 2026}}
	s = recenicaRijeke("Dunav", []postajaSazetka{batina})
	for _, zeli := range []string{"Dunav pada", "protok s 539 na 454 m³/s", "novi zabilježeni vodostaj: Batina (−149 cm 5. 10., dosad najniže −147 cm, 2026.)"} {
		if !strings.Contains(s, zeli) {
			t.Errorf("nema %q u %q", zeli, s)
		}
	}
	if s := recenicaRijeke("Mura", []postajaSazetka{{Ime: "Goričan", Sada: pf(73), Naslovi: naslovi, Dani: []*float64{pf(72)}}}); s != "Mura je stabilna." {
		t.Errorf("mirna Mura: %q", s)
	}
}

// Natpisi dana su „pet 13. 11.” s razmakom; sažetak je od njih uzimao samo
// mjesec pa je u Excelu svugdje pisalo „11.”.
func TestDanSOblici(t *testing.T) {
	for ulaz, treba := range map[string]string{
		"pet 13. 11.": "13. 11.",
		"pet 2.10.":   "2. 10.",
		"18. 11.":     "18. 11.",
		"":            "",
	} {
		if s := danS(ulaz); s != treba {
			t.Errorf("danS(%q) = %q, treba %q", ulaz, s, treba)
		}
	}
	if d, _ := daniPregleda(time.Date(2026, 11, 12, 22, 0, 0, 0, time.UTC)); danS(d[0]) != "13. 11." || danS(d[5]) != "18. 11." {
		t.Errorf("dani pregleda %v daju %q i %q", d, danS(d[0]), danS(d[5]))
	}
}

// Letvi kojoj u „Sada” nije mjerenje (nije izmjereno) Sažetak ne računa
// kretanje, ni u stupcu ni u rečenici rijeke. Brojevi su izmišljeni.
func TestSazetakBezKretanjaOdNeizmjerenog(t *testing.T) {
	naslovi := []string{"pet 2. 10."}
	izmjerena := postajaSazetka{Ime: "Izmišljena Greda", Sada: pf(100), Naslovi: naslovi, Dani: []*float64{pf(150)}}
	bez := postajaSazetka{Ime: "Izmišljeni Brod", Sada: pf(1400), Naslovi: naslovi, Dani: []*float64{pf(130)}, BezMjerenja: BezMjerenjaKvar}
	if g := izmjerena.kretanje(); g != "↑ raste 50 cm" {
		t.Errorf("izmjerena: %q", g)
	}
	for _, s := range []struct {
		kraj  float64
		zelim string
	}{{60, "↓ pada 40 cm"}, {102, "→ stagnacija"}, {98, "→ stagnacija"}, {97, "↓ pada 3 cm"}, {103, "↑ raste 3 cm"}} {
		p := izmjerena
		p.Dani = []*float64{pf(s.kraj)}
		if g := p.kretanje(); g != s.zelim {
			t.Errorf("kraj %v: %q, želim %q", s.kraj, g, s.zelim)
		}
	}
	if g := (postajaSazetka{Sada: pf(100)}).kretanje(); g != "—" {
		t.Errorf("bez prognoze: %q", g)
	}
	if g := bez.kretanje(); g != "—" {
		t.Errorf("nije izmjereno: %q", g)
	}
	if s := recenicaRijeke("Primjerica", []postajaSazetka{bez}); s != "" {
		t.Errorf("rečenica samo od neizmjerene: %q", s)
	}
	if s := recenicaRijeke("Primjerica", []postajaSazetka{izmjerena, bez}); !strings.Contains(s, "Izmišljena Greda s 100 na 150 cm") {
		t.Errorf("rečenica: %q", s)
	}
	// izmjereni uz neizmjereni: stabilan Dunav, a protok vlastite krivulje
	s := recenicaRijeke("Dunav", []postajaSazetka{bez, {Ime: "Izmišljena Greda", Sada: pf(100), SadaQ: pf(12),
		Naslovi: naslovi, Dani: []*float64{pf(110)}, DaniQ: []*float64{pf(15)}}, {Ime: "Izmišljeni Gaj", Sada: pf(100),
		Naslovi: naslovi, Dani: []*float64{pf(90)}}})
	if !strings.HasPrefix(s, "Dunav je stabilan: Izmišljena Greda s 100 na 110 cm do 2. 10. (protok s 12 na 15 m³/s)") {
		t.Errorf("Dunav: %q", s)
	}
	if p := postajaIzLetve(LetvaPrognoze{Naziv: "Izmišljeni Brod", SadaRazlogDugi: BezMjerenjaKvar}); p.BezMjerenja != BezMjerenjaKvar {
		t.Error("postaja iz letve bez mjerenja")
	}
	if g := bez.napomenaBezMjerenja(); !slices.Equal(g, []string{"nije izmjereno: mjerni uređaj je u kvaru"}) {
		t.Errorf("napomena: %q", g)
	}
	neprovjereno := postajaSazetka{BezMjerenja: BezMjerenjaNeProvjereno}
	if g := neprovjereno.napomenaBezMjerenja(); !slices.Equal(g, []string{"nije provjereno: mjerenja se sad ne daju provjeriti"}) {
		t.Errorf("napomena neprovjerenog: %q", g)
	}
	if g := izmjerena.napomenaBezMjerenja(); g != nil {
		t.Errorf("napomena izmjerene: %q", g)
	}
	uz := "mjerni uređaj javlja 400 cm, ne slaže se s ručnim očitanjem"
	if p := postajaIzLetve(LetvaPrognoze{Naziv: "Izmišljeni Brod", SadaUredjaj: uz}); !slices.Equal(p.napomenaBezMjerenja(), []string{uz}) {
		t.Errorf("napomena uz ručno s kojim se uređaj ne slaže: %q", p.napomenaBezMjerenja())
	}
	p := postajaIzLetve(LetvaPrognoze{Naziv: "Izmišljeni Brod", SadaIzmjereno: "ručno očitanje u 07:20", SadaStanjeUredjaja: "mjerni uređaj je u kvaru od 20. 9. u 0 h"})
	if g := p.napomenaBezMjerenja(); !slices.Equal(g, []string{"ručno očitanje u 07:20, mjerni uređaj je u kvaru od 20. 9. u 0 h"}) {
		t.Errorf("napomena uz uređaj u kvaru: %q", g)
	}
	oboje := postajaSazetka{PolaziOdKvara: BezMjerenjaKvar, UredjajNeSlaze: uz}
	if g := oboje.napomenaBezMjerenja(); len(g) != 2 || g[1] != uz {
		t.Errorf("napomena uz polazak od kvara i ručno: %q", g)
	}
}

// U listu Sažetka letva kojoj u „Sada” nije mjerenje u Napomeni kaže
// zašto. Imena i brojevi su izmišljeni.
func TestListSazetkaNapomenaBezMjerenja(t *testing.T) {
	stare := sazetakSkupine
	t.Cleanup(func() { sazetakSkupine = stare })
	sazetakSkupine = []struct {
		Voda  string
		Letve []string
	}{{"Dunav", []string{"x-gornja", "x-srednja", "x-donja"}}}
	v := func(x float64) *float64 { return &x }
	data := PrognozePageData{Izdano: "24.9.2026. u 07:00", Tablice: []TablicaPrognoza{{Naslov: "Pritoke", Letve: []LetvaPrognoze{
		{Kod: "x-srednja", Naziv: "Izmišljena Srednja", Voda: "Vuka", SadaCmV: v(100), SadaPolaziOdKvara: BezMjerenjaKvar,
			DnevniOpis: "dnevni model: kiša", Dani: []CelijaDana{{CmV: v(140), Naslov: "pet 25.9."}}},
		{Kod: "x-gornja", Naziv: "Izmišljena Gornja", Voda: "Vuka", SadaCmV: v(1400), SadaRazlogDugi: BezMjerenjaKvar,
			DnevniOpis: "dnevni model: kiša", Dani: []CelijaDana{{CmV: v(104), Naslov: "pet 25.9."}}},
		{Kod: "x-donja", Naziv: "Izmišljena Donja", Voda: "Vuka", SadaCmV: v(100),
			DnevniOpis: "dnevni model: kiša", Dani: []CelijaDana{{CmV: v(104), Naslov: "pet 25.9."}}},
	}}}}
	k := &xlsxw.Knjiga{}
	(&PrognozeHandler{}).listSazetka(context.Background(), k, ZaglavljeIzvoza{Datum: time.Date(2026, 9, 24, 7, 0, 0, 0, time.UTC)}, data)
	txt := tekstKnjige(t, k)
	if strings.Count(txt, "nije izmjereno: mjerni uređaj je u kvaru") != 1 {
		t.Errorf("napomena letve bez mjerenja nije u Sažetku")
	}
	if strings.Count(txt, "prognoza polazi od očitanja mjernog uređaja, a ne od mjerenja: mjerni uređaj je u kvaru") != 1 {
		t.Errorf("napomena letve kojoj prognoza polazi od kvara nije u Sažetku")
	}
	if strings.Contains(txt, "raste 40") || !strings.Contains(txt, "raste 4 cm") {
		t.Errorf("kretanje letve kojoj prognoza polazi od kvara računa se od mjerenja")
	}
}

// Sažetak u najviši i najniži vodostaj uključuje i +6 h i +12 h, s istim
// zaokruživanjem i oznakom sata (+6 h, +12 h) kao na kartici: provjerava
// vrh na +6 h (i kad dana nema), vrh na danu, +6 h bez vrijednosti, letvu
// samo s dnevnom prognozom te ranije izdanje.
func TestSazetakBliziTerminiIStadij(t *testing.T) {
	p301, p300, r500 := 301, 300, 500
	stNepar := models.Station{Code: "x-samo-sat", Name: "Izmišljeni Sat", Prep: models.Threshold{Cm: &p301}}
	stVrh := models.Station{Code: "x-vrh6", Name: "Izmišljeni Vrh", Prep: models.Threshold{Cm: &p300}, Regular: models.Threshold{Cm: &r500}}
	stDan := models.Station{Code: "x-dan", Name: "Izmišljeni Dan", Prep: models.Threshold{Cm: &p300}}
	stDnevna := models.Station{Code: "x-dnevna", Name: "Izmišljena Dnevna", Prep: models.Threshold{Cm: &p300}}

	// 1. Vrh na +6 h (300.5 uz prag 301, bez dana) kroz satniStupci -> postajaIzLetve
	letve := []LetvaPrognoze{{Kod: "x-samo-sat", Naziv: "Izmišljeni Sat", Racuna: "satni",
		Vrijednosti: []VrijednostPrognoze{{DosegH: 6}, {DosegH: 12}}}}
	nizCm := make([]tockaPrikaza, 13)
	nizCm[6] = tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 300.5, BoljaOdPostojanosti: true}}
	satniStupci(letve, map[string]nizPrikaza{"x-samo-sat": {Cm: nizCm, Q: make([]tockaPrikaza, 13)}}, map[string]models.Station{"x-samo-sat": stNepar})
	if v := letve[0].Vrijednosti[0]; v.Cm != "301" || v.Razina != "prep" {
		t.Fatalf("satniStupci za 300.5 uz prag 301: %+v", v)
	}

	// 2. Usporedba slučajeva u cijelom listu Sažetak (uključujući ranije izdanje)
	stare := sazetakSkupine
	t.Cleanup(func() { sazetakSkupine = stare })
	sazetakSkupine = []struct {
		Voda  string
		Letve []string
	}{{"Dunav", []string{"x-samo-sat", "x-vrh6", "x-dan", "x-dnevna"}}}

	data := PrognozePageData{
		Izdano: "24.9.2026. u 07:00",
		Ranije: RanijiIzvoz{Napomena: "Ranije izdanje: 24. 9. 2026. u 07:00."},
		Tablice: []TablicaPrognoza{{Naslov: "Dunav", Letve: []LetvaPrognoze{
			letve[0],
			// Vrh na +6 h (520 cm >= redovna 500, iznad rekorda 510), a najniži na +12 h (−50 < min −40)
			{Kod: "x-vrh6", Naziv: "Izmišljeni Vrh", Racuna: "satni", SadaCmV: pf(400),
				KrajMin: &Krajnost{Cm: -40, Godina: 2022}, KrajMax: &Krajnost{Cm: 510, Godina: 2013},
				Vrijednosti: []VrijednostPrognoze{
					{DosegH: 6, Ima: true, CmV: pf(520)},
					{DosegH: 12, Ima: true, CmV: pf(-50)},
				},
				Dani: []CelijaDana{{CmV: pf(250), Naslov: "pet 25. 9."}, {CmV: pf(240), Naslov: "sub 26. 9."}}},
			// +6 h bez vodostaja (samo protok), vrh na danu (sub 26. 9. = 320 >= pripremno 300)
			{Kod: "x-dan", Naziv: "Izmišljeni Dan", Racuna: "satni", SadaCmV: pf(200),
				Vrijednosti: []VrijednostPrognoze{
					{DosegH: 6, Ima: true, QV: pf(120)},
					{DosegH: 12, Ima: true, CmV: pf(260)},
				},
				Dani: []CelijaDana{{CmV: pf(280), Naslov: "pet 25. 9."}, {CmV: pf(320), Naslov: "sub 26. 9."}, {Naslov: "ned 27. 9."}}},
			// Letva samo s dnevnom prognozom (bez Vrijednosti)
			{Kod: "x-dnevna", Naziv: "Izmišljena Dnevna", DnevniOpis: "dnevni model: kiša", SadaCmV: pf(290),
				Dani: []CelijaDana{{CmV: pf(310), Naslov: "pet 25. 9."}}},
		}}},
		postajeM: map[string]models.Station{
			"x-samo-sat": stNepar, "x-vrh6": stVrh, "x-dan": stDan, "x-dnevna": stDnevna,
		},
	}

	k := &xlsxw.Knjiga{}
	(&PrognozeHandler{}).listSazetka(context.Background(), k, ZaglavljeIzvoza{Datum: time.Date(2026, 9, 24, 7, 0, 0, 0, time.UTC)}, data)
	txt := tekstKnjige(t, k)

	for _, want := range []string{
		"Ranije izdanje: 24. 9. 2026. u 07:00.",
		"Izmišljeni Sat pripremno stanje (301 cm +6 h)",
		"Izmišljeni Vrh redovna obrana (520 cm +6 h)",
		"Izmišljeni Dan pripremno stanje (320 cm 26. 9.)",
		"Izmišljena Dnevna pripremno stanje (310 cm 25. 9.)",
		"Izmišljeni Vrh (−50 cm +12 h, dosad najniže −40 cm, 2022.)",
		"Izmišljeni Vrh (520 cm +6 h, dosad najviše 510 cm, 2013.)",
		"najniži zabilježeni vodostaj: −50 cm +12 h (dosad −40 cm, 2022.)",
		"iznad najvišeg zabilježenog (510 cm, 2013.)",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("Sažetak nema %q\n---\n%s", want, txt)
		}
	}
	// Redak letve samo sa +6 h u tablici mora imati stadij (ne „—”)
	iSat := strings.Index(txt, ">Izmišljeni Sat<")
	iVrh := strings.Index(txt, ">Izmišljeni Vrh<")
	if iSat < 0 || iVrh <= iSat || !strings.Contains(txt[iSat:iVrh], ">pripremno stanje<") {
		t.Errorf("tablica za letvu samo s +6 h nema stadij pripremno stanje")
	}
	if strings.Contains(txt, "cm cm") || strings.Contains(txt, "+6 h cm") {
		t.Errorf("pogrešna jedinica u Sažetku: %s", txt)
	}
}

// sazetakSrednje slaže postaju Sažetka za letvu srednja: prognoza izdana u
// satu izdano krenula je od racun, a zadnji dan je na zadnji.
func sazetakSrednje(t *testing.T, r *rijekaSKvarom, izdano time.Time, racun, zadnji float64) (postajaSazetka, LetvaPrognoze) {
	t.Helper()
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": racun}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	sada := letve[0].Sada["vodostaj"]
	opisane := []LetvaPrognoze{{
		Kod: "srednja", Naziv: "Izmišljena Srednja", Voda: "Drava",
		SadaCm: cmPrognoze(sada), SadaCmV: &sada,
		Dani: []CelijaDana{{CmV: &zadnji, Naslov: "pet 16. 10."}},
	}}
	opisiSada(opisane, letve, izdano)
	return postajaIzLetve(opisane[0]), opisane[0]
}

// Očitanje iz sata izdanja poslije je ispravljeno sa 150 na 120 cm, a zadnji
// dan je na 140: po tablici voda raste, po prognozi pada. Tada piše crtica i
// razlog, i u cijelom listu Sažetak.
func TestSazetakKretanjePoslijeIspravka(t *testing.T) {
	izdano := time.Date(2026, 10, 14, 5, 0, 0, 0, time.UTC) // 07:00 po našem
	r := novaRijekaSKvarom(t)
	r.upisi("srednja", izdano, 120, models.ReadingSourceImport)
	p, opisana := sazetakSrednje(t, r, izdano, 150, 140)
	if p.Sada == nil || *p.Sada != 120 || opisana.SadaIzracunato != "izračunato za 07:00: 150 cm" {
		t.Fatalf("priprema: sada=%v izracunato=%q", p.Sada, opisana.SadaIzracunato)
	}
	if g := p.kretanje(); g != "—" {
		t.Errorf("kretanje = %q, želim —", g)
	}
	if rec := recenicaRijeke("Drava", []postajaSazetka{p}); rec != "" {
		t.Errorf("rečenica rijeke = %q, želim praznu", rec)
	}

	stare := sazetakSkupine
	t.Cleanup(func() { sazetakSkupine = stare })
	sazetakSkupine = []struct {
		Voda  string
		Letve []string
	}{{"Drava", []string{"srednja"}}}
	data := PrognozePageData{
		Izdano:  "14.10.2026. u 07:00",
		Tablice: []TablicaPrognoza{{Naslov: "Drava", Letve: []LetvaPrognoze{opisana}}},
	}
	k := &xlsxw.Knjiga{}
	(&PrognozeHandler{}).listSazetka(context.Background(), k, ZaglavljeIzvoza{Datum: izdano}, data)
	txt := tekstKnjige(t, k)
	if !strings.Contains(txt, "prognoza polazi od 150 cm, a izmjereno je 120 cm") {
		t.Errorf("u Napomeni nema razloga:\n%s", txt)
	}
	if strings.Contains(txt, "↓ pada") || strings.Contains(txt, "↑ raste") {
		t.Errorf("Sažetak piše smjer koji se ne zna:\n%s", txt)
	}

	// isti smjer s oba broja: kretanje je od broja u tablici, bez napomene
	oba, _ := sazetakSrednje(t, r, izdano, 150, 170)
	if g := oba.kretanje(); g != "↑ raste 50 cm" || len(oba.napomenaBezMjerenja()) != 0 {
		t.Errorf("isti smjer: %q, napomena %q", g, oba.napomenaBezMjerenja())
	}
	// uz polazak od kvara ostaje njegov razlog
	p.PolaziOdKvara = BezMjerenjaKvar
	if n := p.napomenaBezMjerenja(); p.kretanje() != "—" || len(n) != 1 || !strings.Contains(n[0], BezMjerenjaKvar) {
		t.Errorf("uz polazak od kvara: %q, napomena %q", p.kretanje(), n)
	}
}

// Desetminutna očitanja: „sada” je zadnje do pola sata iza izdanja, a
// prognoza je krenula od punog sata. Kretanje i rečenica idu od „sada”.
func TestSazetakKretanjeDesetminutna(t *testing.T) {
	izdano := time.Date(2026, 10, 14, 5, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		min    int
		sada   int
		zadnji float64
		zelim  string
	}{
		{20, 156, 153, "↓ pada 3 cm"},
		{20, 144, 147, "↑ raste 3 cm"},
		{10, 151, 140, "↓ pada 11 cm"},
		{20, 156, 157, "→ stagnacija"},
	} {
		r := novaRijekaSKvarom(t)
		r.upisi("srednja", izdano, 150, models.ReadingSourceImport)
		r.upisi("srednja", izdano.Add(time.Duration(x.min)*time.Minute), x.sada, models.ReadingSourceImport)
		p, _ := sazetakSrednje(t, r, izdano, 150, x.zadnji)
		if p.Sada == nil || *p.Sada != float64(x.sada) {
			t.Fatalf("priprema: sada=%v, želim %d", p.Sada, x.sada)
		}
		if g := p.kretanje(); g != x.zelim || len(p.napomenaBezMjerenja()) != 0 {
			t.Errorf("sada %d, zadnji dan %v: %q (napomena %q), želim %q", x.sada, x.zadnji, g, p.napomenaBezMjerenja(), x.zelim)
		}
		if x.zadnji == 140 {
			if rec := recenicaRijeke("Drava", []postajaSazetka{p}); !strings.Contains(rec, "s 151 na 140 cm") {
				t.Errorf("rečenica rijeke = %q", rec)
			}
		}
	}
}

// Uz mjerenje iz ranijeg sata polazište se ne zapisuje: kretanje ide od
// mjerenja u „sada”, a izračunati broj stoji uz njega na kartici.
func TestSazetakKretanjeRanijeMjerenje(t *testing.T) {
	izdano := time.Date(2026, 10, 14, 5, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.upisi("srednja", izdano.Add(-3*time.Hour), 120, models.ReadingSourceImport)
	p, opisana := sazetakSrednje(t, r, izdano, 150, 140)
	if opisana.SadaIzmjereno == "" || p.Polaziste != nil {
		t.Fatalf("izmjereno=%q polazište=%v", opisana.SadaIzmjereno, p.Polaziste)
	}
	if g := p.kretanje(); g != "↑ raste 20 cm" {
		t.Errorf("kretanje = %q, želim ↑ raste 20 cm", g)
	}
}
