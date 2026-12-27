package web

import (
	"context"
	stdhtml "html"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Letva koja u satu izdanja još nije javila mjerenje: u „sada” ide zadnje
// mjerenje s vremenom, a izračunati broj ostaje samo uz oznaku. Izmjereno u
// satu izdanja, isto kao izračunato, staro ili nepostojeće mjerenje ne
// mijenjaju ništa osim vremena. Izmjereno u satu izdanja koje se od broja
// lanca razlikuje ide u „sada”, a broj lanca uz oznaku. Bez mjerenja u
// zadnja 24 h u „sada” ostaje broj lanca, a natpis kaže da nije izmjeren.
func TestSadaMjerenjem(t *testing.T) {
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC) // 7:00 po našem
	slucaji := []struct {
		opis                string
		mjereno             []int // vodostaj, sat prije izdanja
		prije               []time.Duration
		sada                float64
		izracunato          bool
		protok              bool
		izmjereno, natpisRc string
		bez                 string
	}{
		{"kasni sat", []int{58}, []time.Duration{time.Hour}, 58, true, false, "izmjereno u 06:00", "izračunato za 07:00: 94 cm", ""},
		{"izmjereno u satu izdanja", []int{58, 94}, []time.Duration{time.Hour, 10 * time.Minute}, 94, false, true, "", "", ""},
		{"u satu izdanja, a lanac drugo", []int{94, 58}, []time.Duration{time.Hour, 10 * time.Minute}, 58, true, false, "", "izračunato za 07:00: 94 cm", ""},
		{"u satu izdanja, dva centimetra niže", []int{94, 92}, []time.Duration{time.Hour, 10 * time.Minute}, 92, true, false, "", "izračunato za 07:00: 94 cm", ""},
		{"vrh drži zadnje mjerenje", []int{94}, []time.Duration{2 * time.Hour}, 94, false, true, "izmjereno u 05:00", "", ""},
		{"jučer navečer", []int{60}, []time.Duration{10 * time.Hour}, 60, true, false, "izmjereno 22. 9. u 21:00", "izračunato za 07:00: 94 cm", ""},
		{"starije od dana", []int{60}, []time.Duration{25 * time.Hour}, 94, false, true, "", "", BezMjerenja24h},
		{"bez očitanja", nil, nil, 94, false, true, "", "", BezMjerenja24h},
	}
	for _, s := range slucaji {
		h, upisi := rukovateljPotoka(t, bazaPrognoza(t, izdano.Unix()/3600), izdano)
		for i, cm := range s.mjereno {
			upisi(cm, izdano.Add(-s.prije[i]))
		}
		letve := []PregledLetve{{Letva: "potok-dole", Sada: map[string]float64{"vodostaj": 94, "protok": 12}}}
		h.sadaMjerenjem(context.Background(), h.postaje(context.Background()), letve, izdano, time.Time{})
		l := letve[0]
		_, imaQ := l.Sada["protok"]
		if l.Sada["vodostaj"] != s.sada || (l.Izracunato != nil) != s.izracunato || imaQ != s.protok {
			t.Errorf("%s: sada %v, izračunato %v", s.opis, l.Sada, l.Izracunato)
		}
		if g := izmjerenoKad(l, izdano); g != s.izmjereno {
			t.Errorf("%s: %q, želim %q", s.opis, g, s.izmjereno)
		}
		if g := izracunatoZa(l, izdano); g != s.natpisRc {
			t.Errorf("%s: %q, želim %q", s.opis, g, s.natpisRc)
		}
		zelim := map[bool]string{true: "nije izmjereno"}[s.bez != ""]
		if g, razlog := bezMjerenjaNatpis(l); l.BezMjerenja != s.bez || g != zelim || razlog != kratkiRazlog(s.bez) {
			t.Errorf("%s: bez mjerenja %q, natpis %q, %q", s.opis, l.BezMjerenja, g, razlog)
		}
		if s.izracunato && l.Izracunato["protok"] != 12 {
			t.Errorf("%s: izračunati protok %v", s.opis, l.Izracunato)
		}
	}
}

// Izvoz u retku „Sada” kaže kojim letvama je ondje zadnje mjerenje, kojima
// broj od kojeg prognoza polazi i kojima prognoza polazi od uređaja.
func TestNapomenaSada(t *testing.T) {
	if s := napomenaSada([]LetvaPrognoze{{Naziv: "Donji Potok"}}); s != "" {
		t.Errorf("sve izmjereno: %q", s)
	}
	s := napomenaSada([]LetvaPrognoze{{Naziv: "Donji Potok", SadaIzmjereno: "izmjereno u 06:00", SadaIzracunato: "izračunato za 07:00: 94 cm"},
		{Naziv: "Gornji Potok", SadaIzmjereno: "izmjereno u 05:00"}})
	want := "\nU satu izdanja nisu izmjerene sve letve, pa je u retku „Sada” zadnje mjerenje. " +
		"Donji Potok: izmjereno u 06:00 (izračunato za 07:00: 94 cm); Gornji Potok: izmjereno u 05:00."
	if s != want {
		t.Errorf("%q", s)
	}
	// letva bez mjerenja: broj u „Sada” nije potvrđeno mjerenje, i kad se ne
	// da provjeriti
	s = napomenaSada([]LetvaPrognoze{{Naziv: "Donji Potok", SadaIzmjereno: "izmjereno u 06:00"},
		{Naziv: "Izmišljena Greda", SadaRazlogDugi: BezMjerenjaKvar},
		{Naziv: "Izmišljeni Gaj", SadaRazlogDugi: BezMjerenjaNeProvjereno}})
	want = "\nU satu izdanja nisu izmjerene sve letve, pa je u retku „Sada” zadnje mjerenje. Donji Potok: izmjereno u 06:00." +
		"\nU retku „Sada” je broj od kojeg prognoza polazi, a ne potvrđeno mjerenje, za letve: " +
		"Izmišljena Greda (mjerni uređaj je u kvaru); Izmišljeni Gaj (mjerenja se sad ne daju provjeriti)."
	if s != want {
		t.Errorf("bez mjerenja: %q", s)
	}
	// mjerenje iz sata izdanja, a prognoza polazi od uređaja: Sažetak to
	// kaže, pa i izvoz
	s = napomenaSada([]LetvaPrognoze{{Naziv: "Izmišljena Greda", SadaPolaziOdKvara: "mjerni uređaj je u kvaru"}})
	want = "\nPrognoza polazi od očitanja mjernog uređaja, a ne od mjerenja, za letve: Izmišljena Greda (mjerni uređaj je u kvaru)."
	if s != want {
		t.Errorf("polazi od uređaja: %q", s)
	}
}

// Kartica letve bez mjerenja ispod broja u dva retka kaže da nije izmjereno
// i zašto, a ne da je broj izračunat; izmjerena letva taj natpis nema. Svaki
// razlog ima svoj kratki natpis.
func TestKarticaSadaBezMjerenja(t *testing.T) {
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC)
	opisane := []LetvaPrognoze{{Naziv: "Izmišljena Greda", SadaCm: "215"}, {Naziv: "Izmjerena", SadaCm: "94"}}
	opisiSada(opisane, []PregledLetve{{BezMjerenja: BezMjerenjaKvar}, {}}, izdano)
	if opisane[0].SadaBezMjerenja != "nije izmjereno" || opisane[0].SadaRazlog != "mjerni uređaj u kvaru" ||
		opisane[0].SadaRazlogDugi != BezMjerenjaKvar || opisane[1].SadaBezMjerenja != "" || opisane[1].SadaRazlogDugi != "" {
		t.Fatalf("natpisi %+v, %+v", opisane[0], opisane[1])
	}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "P"}, ActiveNav: "prognoze", Izdano: "23.9.2026. u 07:00",
		Tablice: []TablicaPrognoza{{Naslov: "Potok", Letve: opisane}}}))
	if strings.Count(html, "nije izmjereno<br>mjerni uređaj u kvaru") != 1 || strings.Contains(html, "izračunato, ") {
		t.Error("kartica ne kaže da broj nije izmjeren")
	}
	if !strings.Contains(html, `title="Ovo nije mjerenje vode, nego broj od kojeg prognoza polazi: mjerni uređaj je u kvaru."`) {
		t.Error("oblačić kartice")
	}
	// kad se mjerenja ne daju provjeriti, oblačić ne tvrdi da broj nije mjerenje
	if g := bezMjerenjaOblacic(BezMjerenjaNeProvjereno); !strings.HasPrefix(g, "Nije provjereno: ") || strings.Contains(g, "nije mjerenje") {
		t.Errorf("oblačić neprovjerenog: %q", g)
	}
	if g := bezMjerenjaRecenica(BezMjerenjaNeProvjereno); g != "nije provjereno: "+BezMjerenjaNeProvjereno {
		t.Errorf("rečenica neprovjerenog: %q", g)
	}
	for razlog, natpis := range map[string][2]string{
		BezMjerenja24h:          {"nije izmjereno", "nema mjerenja 24 h"},
		BezMjerenjaCekaRucno:    {"nije izmjereno", "čeka ručno očitanje"},
		BezMjerenjaNeProvjereno: {"nije provjereno", "ne da se provjeriti"},
	} {
		if a, b := bezMjerenjaNatpis(PregledLetve{BezMjerenja: razlog}); a != natpis[0] || b != natpis[1] {
			t.Errorf("%s: %q, %q", razlog, a, b)
		}
	}
}

// Kad se stanje čekanja ručnog očitanja ne da pročitati iz baze, kartica ne
// smije tvrditi da je mjerni uređaj u kvaru, nego da se mjerenja sad ne daju
// provjeriti; greška ide u dnevnik programa, a razlog polaska ostaje isti.
func TestRazlogBezMjerenjaGreskaStanjaIspravka(t *testing.T) {
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	st := r.postaje["srednja"]
	cm := 140
	rd := models.Reading{StationID: st.ID.String(), MeasuredAt: izdano, LevelCm: &cm, Source: models.ReadingSourceImport}
	if err := r.baza.Close(); err != nil {
		t.Fatal(err)
	}
	dnevnik := hvatajDnevnik(t)
	if got := r.h.razlogBezMjerenja(context.Background(), st, []models.Reading{rd}, false, izdano); got != BezMjerenjaNeProvjereno {
		t.Errorf("razlogBezMjerenja pri greški baze: %q, očekivano %q", got, BezMjerenjaNeProvjereno)
	}
	if !strings.Contains(dnevnik.String(), "stanje ispravka") {
		t.Errorf("greška stanja ispravka nije u dnevniku: %q", dnevnik.String())
	}
	if got := r.h.razlogPolaska(context.Background(), st, rd, prognoza.Prosijano{}, izdano); got != BezMjerenjaNeProvjereno {
		t.Errorf("razlogPolaska pri greški baze: %q, očekivano %q", got, BezMjerenjaNeProvjereno)
	}
}

// Ručna procjena ne ulazi ni u račun ni u „zadnje mjerenje”, ali kad u
// zadnja 24 h postoji samo procjena, kartica kaže da je upisana samo
// procjena umjesto da 24 h nema mjerenja. Uz starije mjerenje uzima se
// starije mjerenje, uz kvar uređaja piše kvar, a bez ičega nema mjerenja 24 h.
func TestSadaMjerenjemProcjena(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	upisiProcjenu := func(r *rijekaSKvarom, kad time.Time, cm int) {
		t.Helper()
		if err := r.ocitanja.Create(context.Background(), &models.Reading{
			StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
			LevelCm: &cm, Source: models.ReadingSourceManual,
			VrstaBiljeske: models.BiljeskaProcjena,
		}); err != nil {
			t.Fatal(err)
		}
	}
	provjeri := func(r *rijekaSKvarom) PregledLetve {
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 95}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
		return letve[0]
	}

	// 1. Samo procjena
	rSamo := novaRijekaSKvarom(t)
	upisiProcjenu(rSamo, izdano.Add(-time.Hour), 250)
	l := provjeri(rSamo)
	const ocekivanRazlog = "upisana je samo procjena, prognoza je ne uzima"
	if l.Sada["vodostaj"] != 95 || !l.SadaKad.IsZero() || l.BezMjerenja != ocekivanRazlog {
		t.Errorf("samo procjena: sada=%v kad=%v bez=%q", l.Sada, l.SadaKad, l.BezMjerenja)
	}
	if naslov, kratki := bezMjerenjaNatpis(l); naslov != "nije izmjereno" || kratki != "samo procjena" {
		t.Errorf("natpis za procjenu: %q, %q", naslov, kratki)
	}
	if z := rSamo.h.zadnjeMjerenje(context.Background(), rSamo.postaje["srednja"], izdano); z != "" {
		t.Errorf("procjena je ušla u zadnje mjerenje: %q", z)
	}

	// 2. Procjena i starije mjerenje u istom razdoblju
	rStarije := novaRijekaSKvarom(t)
	starijeKad := izdano.Add(-5 * time.Hour)
	rStarije.upisi("srednja", starijeKad, 110, models.ReadingSourceImport)
	upisiProcjenu(rStarije, izdano.Add(-time.Hour), 250)
	l = provjeri(rStarije)
	if l.Sada["vodostaj"] != 110 || !l.SadaKad.Equal(starijeKad) || l.BezMjerenja != "" {
		t.Errorf("procjena uz starije mjerenje: sada=%v kad=%v bez=%q", l.Sada, l.SadaKad, l.BezMjerenja)
	}

	// 3. Procjena i uređaj u kvaru
	rKvar := novaRijekaSKvarom(t)
	rKvar.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 500}, true
	})
	rKvar.satno("srednja", izdano.Add(-6*time.Hour), izdano, mirno(900))
	upisiProcjenu(rKvar, izdano.Add(-time.Hour), 250)
	l = provjeri(rKvar)
	if l.Sada["vodostaj"] != 95 || l.BezMjerenja != BezMjerenjaKvar {
		t.Errorf("procjena uz uređaj u kvaru: sada=%v bez=%q", l.Sada, l.BezMjerenja)
	}

	// 4. Ništa
	rNista := novaRijekaSKvarom(t)
	l = provjeri(rNista)
	if l.Sada["vodostaj"] != 95 || l.BezMjerenja != BezMjerenja24h {
		t.Errorf("ništa: sada=%v bez=%q", l.Sada, l.BezMjerenja)
	}
}
