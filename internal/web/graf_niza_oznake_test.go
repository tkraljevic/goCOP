package web

import (
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	webassets "gocop/web"
)

// sVremenomGrafa privremeno postavlja sat za crtanje grafa radi determinističkih testova.
func sVremenomGrafa(t *testing.T, sad time.Time) {
	t.Helper()
	stari := sadZaGraf
	sadZaGraf = func() time.Time { return sad }
	t.Cleanup(func() { sadZaGraf = stari })
}

// 13 dana s prognozom daje oznaku za svaki dan u 7 h po našem vremenu s danom
// u tjednu i podebljanim današnjim danom.
func TestDnevneOznake7hZaKratkoRazdoblje(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano.Add(30*time.Minute))

	kratki := crtajNizSPrognozom(nizOcitanja(izdano, 7*24), "vodostaj", nil, nil, nizPrognoze(izdano, 6*24))
	if kratki == nil {
		t.Fatal("nema kratkog grafa")
	}
	if len(kratki.DnevneOznake) < 13 || len(kratki.DnevneOznake) > 14 {
		t.Fatalf("13 dana: očekujem 13–14 dnevnih oznaka, dobio %d", len(kratki.DnevneOznake))
	}
	var nasaoDanas bool
	for _, tk := range kratki.DnevneOznake {
		if tk.Sub == "" || tk.Anchor != "middle" {
			t.Errorf("oznaka %+v mora imati dan u tjednu i poravnanje middle", tk)
		}
		if (DnevnaOznaka{Label: tk.Label, Sub: tk.Sub, Danas: tk.Danas}) == (DnevnaOznaka{Label: "25.", Sub: "pet", Danas: true}) {
			nasaoDanas = true
		}
	}
	if !nasaoDanas {
		t.Errorf("današnji dan (25. pet) nije označen kao Danas: %+v", kratki.DnevneOznake)
	}
}

// 36 dana s prognozom daje prorijeđene oznake oblika „19.12.” bez drugog retka
// i bez preklapanja.
func TestDnevneOznakeZaDugoRazdoblje(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano.Add(30*time.Minute))

	dugi := crtajNizSPrognozom(nizOcitanja(izdano, 30*24), "vodostaj", nil, nil, nizPrognoze(izdano, 6*24))
	if dugi == nil {
		t.Fatal("nema dugog grafa")
	}
	if len(dugi.DnevneOznake) != 0 {
		t.Errorf("36 dana ne smije koristiti DnevneOznake: %+v", dugi.DnevneOznake)
	}
	for _, tk := range dugi.XTicks {
		if !strings.Contains(tk.Label, ".12.") && !strings.Contains(tk.Label, ".11.") {
			t.Errorf("36 dana: očekujem format dd.mm., dobio %+v", tk)
		}
	}
	for i := 1; i < len(dugi.XTicks); i++ {
		if dugi.XTicks[i].Pos-dugi.XTicks[i-1].Pos < 40 {
			t.Errorf("36 dana: oznake se preklapaju: %.1f i %.1f", dugi.XTicks[i-1].Pos, dugi.XTicks[i].Pos)
		}
	}
}

// Na dan pomaka sata (ožujak i listopad) 7 h ostaje točno 7 h po našem vremenu.
func TestDnevneOznake7hPomakSata(t *testing.T) {
	for _, s := range []struct {
		ime    string
		izdano time.Time
		dani   []int
	}{
		{"ožujak", time.Date(2026, 3, 29, 7, 0, 0, 0, models.Zagreb), []int{27, 28, 29, 30, 31}},
		{"listopad", time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb), []int{23, 24, 25, 26, 27}},
	} {
		t.Run(s.ime, func(t *testing.T) {
			sVremenomGrafa(t, s.izdano)
			od := time.Date(s.izdano.Year(), s.izdano.Month(), s.dani[0], 0, 0, 0, 0, models.Zagreb)
			do := time.Date(s.izdano.Year(), s.izdano.Month(), s.dani[len(s.dani)-1], 18, 0, 0, 0, models.Zagreb)
			span := do.Sub(od).Seconds()
			xOf := func(tm time.Time) float64 { return 100 + tm.Sub(od).Seconds()/span*1000 }
			ticks := dnevneOznake7h(od, do, s.izdano, xOf)
			if len(ticks) != len(s.dani) {
				t.Fatalf("očekujem %d oznaka, dobio %d", len(s.dani), len(ticks))
			}
			for i, dan := range s.dani {
				ocek := xOf(time.Date(s.izdano.Year(), s.izdano.Month(), dan, 7, 0, 0, 0, models.Zagreb))
				if math.Abs(ticks[i].Pos-ocek) > 0.01 {
					t.Errorf("dan %d: x=%.2f, a 7 h lokalno je %.2f", dan, ticks[i].Pos, ocek)
				}
			}
		})
	}
}

// Okomita crta na zadnjem izmjerenom: „sada” kad je mlađe od 3 sata, inače
// datum i sat mjerenja („24. 12. u 6 h”), uz vrijednost pokraj točke.
func TestZadnjeMjerenjeCrtaINatpis(t *testing.T) {
	zadnje := time.Date(2026, 12, 24, 6, 0, 0, 0, models.Zagreb)
	prog := nizPrognoze(zadnje, 48)

	sVremenomGrafa(t, zadnje.Add(2*time.Hour))
	svjezi := crtajNizSPrognozom(nizOcitanja(zadnje, 48), "vodostaj", nil, nil, prog)
	if svjezi.Zadnje == nil || svjezi.Zadnje.Natpis != "sada" || svjezi.Zadnje.Vrijednost != "300" {
		t.Errorf("svježe mjerenje: %+v", svjezi.Zadnje)
	}

	sVremenomGrafa(t, zadnje.Add(4*time.Hour))
	stari := crtajNizSPrognozom(nizOcitanja(zadnje, 48), "vodostaj", nil, nil, prog)
	if stari.Zadnje == nil || stari.Zadnje.Natpis != "24. 12. u 6 h" {
		t.Errorf("starije mjerenje: %+v", stari.Zadnje)
	}

	// Bez prognoze (npr. arhiva / kišomjer) nema ni oznake zadnjeg ni legende
	bez := crtajNiz(nizOcitanja(zadnje, 48), "vodostaj", nil, nil)
	if bez.Zadnje != nil {
		t.Errorf("graf bez prognoze ne smije imati Zadnje: %+v", bez.Zadnje)
	}
}

// Legenda ispod grafa stoji samo uz prognozu i nosi postotak iz PrognozaNiza.Udio;
// crta prognoze jednako je debela kao izmjerena; okomite crte postoje na svakom grafu.
func TestRedakIspodGrafaCrteIOkomitaMreza(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo"}

	c := crtajNizSPrognozom(nizOcitanja(izdano, 48), "vodostaj", nil, nil, nizPrognoze(izdano, 48))
	sPrognozom := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "Ana Anić"},
		Station:     &st, GaugeName: "Primjerovo", LetvaStranica: "ocitanja",
		Pogled: "7", PogledOpis: "zadnjih 7 dana", Chart: c,
	})
	for _, zeli := range []string{`class="grid grid-v"`, `class="zadnje-crta"`, `class="odabrani-sat"`, `class="graf-odabir"`, `data-niz="nasa"`, "u 68\u00a0% slučajeva"} {
		if !strings.Contains(sPrognozom, zeli) {
			t.Errorf("graf s prognozom nema %q", zeli)
		}
	}

	bez := crtajNiz(nizOcitanja(izdano, 48), "vodostaj", nil, nil)
	bezPrognoze := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "Ana Anić"},
		Station:     &st, GaugeName: "Primjerovo", LetvaStranica: "ocitanja",
		Pogled: "30", PogledOpis: "zadnjih 30 dana", Chart: bez,
	})
	if !strings.Contains(bezPrognoze, `class="grid grid-v"`) {
		t.Error("graf bez prognoze mora dobiti okomite crte uz datume")
	}
	// Graf s prognozom ima redak i gumbe umjesto oblačića, a bez nje oblačić.
	if strings.Contains(bezPrognoze, "graf-odabir") || !strings.Contains(bezPrognoze, `class="graf-oblacic"`) {
		t.Error("graf bez prognoze treba imati oblačić, a ne redak s prognozama")
	}
	if strings.Contains(sPrognozom, `class="graf-oblacic"`) || strings.Contains(sPrognozom, `class="pokazivac"`) {
		t.Error("graf s prognozom i dalje ima oblačić")
	}

	css, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`\.graf-niza \.prognoza-crta\s*\{[^}]*stroke-width:\s*2\.5`).Match(css) {
		t.Error("crta prognoze nema istu debljinu (2.5) kao izmjerena na širokom grafu")
	}
	if !regexp.MustCompile(`\.graf-uski \.prognoza-crta\s*\{[^}]*stroke-width:\s*3\.5`).Match(css) {
		t.Error("crta prognoze nema istu debljinu (3.5) kao izmjerena na uskom grafu")
	}
}

// Vrijednosti u 7 h uz prognozu moraju biti jednake onima s kartice letve
// (brojHRf(v, 0)), uključujući negativne vodostaje i tisućice, i ostati
// unutar slike iznad raspona.
func TestPrognoza7hVrijednostiIsteKaoNaKartici(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	ocek := []float64{-42.6, 131.4, 134.6, 1234.6}
	prog := &PrognozaNiza{Izdano: izdano, Udio: 70}
	prog.Tocke = append(prog.Tocke, TockaPrognoze{Kad: izdano, Vrijednost: 128, Dolje: 128, Gore: 128})
	for i, v := range ocek {
		t7 := time.Date(2026, 12, 26+i, 7, 0, 0, 0, models.Zagreb)
		prog.Tocke = append(prog.Tocke, TockaPrognoze{Kad: t7, Vrijednost: v, Dolje: v - 15, Gore: v + 15})
	}
	c := crtajNizSPrognozom(nizOcitanja(izdano, 7*24), "vodostaj", nil, nil, prog)
	if len(c.Prognoza7h) != len(ocek) {
		t.Fatalf("očekujem %d oznaka u 7 h, dobio %d", len(ocek), len(c.Prognoza7h))
	}
	for i, v := range ocek {
		oz := c.Prognoza7h[i]
		if zelim := brojHRf(v, 0); oz.Tekst != zelim {
			t.Errorf("dan %d: tekst %q, na kartici je %q", i, oz.Tekst, zelim)
		}
		if oz.TekstY < 10 || oz.TekstY > float64(c.Height) || oz.TekstX < 0 || oz.TekstX > float64(c.Width) {
			t.Errorf("dan %d: natpis izvan slike (%.1f, %.1f)", i, oz.TekstX, oz.TekstY)
		}
	}
}

// Kad niz nema točku točno u 7 h po našem vremenu, za taj dan se ne piše ništa.
func TestPrognozaBezTockeU7hNePiseNista(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	prog := &PrognozaNiza{
		Izdano: izdano, Udio: 70,
		Tocke: []TockaPrognoze{
			{Kad: izdano, Vrijednost: 128, Dolje: 128, Gore: 128},
			{Kad: time.Date(2026, 12, 26, 6, 0, 0, 0, models.Zagreb), Vrijednost: 130, Dolje: 120, Gore: 140},
			{Kad: time.Date(2026, 12, 26, 8, 0, 0, 0, models.Zagreb), Vrijednost: 132, Dolje: 122, Gore: 142},
			{Kad: time.Date(2026, 12, 27, 7, 30, 0, 0, models.Zagreb), Vrijednost: 140, Dolje: 130, Gore: 150},
		},
	}
	c := crtajNizSPrognozom(nizOcitanja(izdano, 7*24), "vodostaj", nil, nil, prog)
	if len(c.Prognoza7h) != 0 {
		t.Errorf("bez točke u 7 h očekujem 0 oznaka, dobio %+v", c.Prognoza7h)
	}
}

// oznakeUnutarSlike provjerava da nijedna oznaka prognoze u 7 h ne izlazi iz slike.
func oznakeUnutarSlike(t *testing.T, c *Chart) {
	t.Helper()
	for _, oz := range c.Prognoza7h {
		if oz.TekstY < 10 || oz.TekstY > float64(c.Height) || oz.TekstX < 0 || oz.TekstX > float64(c.Width) {
			t.Errorf("natpis %q izvan slike (%.1f, %.1f)", oz.Tekst, oz.TekstX, oz.TekstY)
		}
	}
}

// Na uskom grafu s 30 dana nema mjesta za svih šest vrijednosti: ostaju najviše
// dvije (najviša i zadnja), a kad je najviša ujedno zadnja ili joj je preblizu,
// ostaje samo najviša; nijedna ne izlazi iz slike.
func TestPrognoza7hUskiGraf30DanaNajviseDvije(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)

	// Rastuća prognoza: najviša je ujedno i zadnja -> ostaje samo jedna
	cRast := crtajNizUzakSPrognozom(nizOcitanja(izdano, 30*24), "vodostaj", nil, nil, nizPrognoze(izdano, 6*24))
	if len(cRast.Prognoza7h) != 1 {
		t.Errorf("uski 30 dana (najviša == zadnja): očekujem 1 oznaku, dobio %d (%+v)", len(cRast.Prognoza7h), cRast.Prognoza7h)
	}
	oznakeUnutarSlike(t, cRast)

	// Vrh na prvom danu, pad do šestog: najviša i zadnja (najviše 2)
	progVal := &PrognozaNiza{Izdano: izdano, Udio: 70}
	progVal.Tocke = append(progVal.Tocke, TockaPrognoze{Kad: izdano, Vrijednost: 200, Dolje: 200, Gore: 200})
	for i, v := range []float64{380, 340, 310, 280, 250, 220} {
		t7 := time.Date(2026, 12, 26+i, 7, 0, 0, 0, models.Zagreb)
		progVal.Tocke = append(progVal.Tocke, TockaPrognoze{Kad: t7, Vrijednost: v, Dolje: v - 15, Gore: v + 15})
	}
	cVal := crtajNizUzakSPrognozom(nizOcitanja(izdano, 30*24), "vodostaj", nil, nil, progVal)
	if len(cVal.Prognoza7h) < 1 || len(cVal.Prognoza7h) > 2 {
		t.Fatalf("uski 30 dana (val): očekujem 1–2 oznake, dobio %d", len(cVal.Prognoza7h))
	}
	if cVal.Prognoza7h[0].Tekst != "380" {
		t.Errorf("prva oznaka mora biti najviša (380), dobio %q", cVal.Prognoza7h[0].Tekst)
	}
	oznakeUnutarSlike(t, cVal)
}

// stSPragovima vraća izmišljenu letvu s pragovima P, R, I, IS (nil = neupisano).
func stSPragovima(p, r, i, s *int) *models.Station {
	return &models.Station{
		ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo",
		Prep: models.Threshold{Cm: p}, Regular: models.Threshold{Cm: r},
		Emergency: models.Threshold{Cm: i}, State: models.Threshold{Cm: s},
	}
}

func nizSVisinom(izdano time.Time, v float64) ([]models.SpojenaVrijednost, *PrognozaNiza) {
	oc := []models.SpojenaVrijednost{
		{Kad: izdano.Add(-24 * time.Hour), Vrijednost: v - 40},
		{Kad: izdano.Add(-12 * time.Hour), Vrijednost: v - 20},
		{Kad: izdano, Vrijednost: v - 10},
	}
	pr := &PrognozaNiza{
		Izdano: izdano, Udio: 70,
		Tocke: []TockaPrognoze{
			{Kad: izdano, Vrijednost: v - 10, Dolje: v - 10, Gore: v - 10},
			{Kad: izdano.Add(24 * time.Hour), Vrijednost: v, Dolje: v - 20, Gore: v + 45},
		},
	}
	return oc, pr
}

// Sljedeći prag iznad najviše vrijednosti crte (ne gornjeg ruba raspona):
// ispod svih, između dva, točno na pragu, iznad svih, bez pragova i s
// neupotrebljivim pragom.
func TestSljedeciPragSviSlucajevi(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := stSPragovima(cmPtr(430), cmPtr(600), cmPtr(750), cmPtr(900))

	for _, sc := range []struct {
		ime   string
		st    *models.Station
		v     float64
		zeli  string
		pribl bool
	}{
		{"ispod svih", st, 230, "pripremno stanje 430 cm", true},
		{"raspon prelazi prag ali crta ne", st, 400, "pripremno stanje 430 cm", false}, // 430 je blizu 445 -> postojeće pravilo
		{"između dva", st, 450, "redovna obrana 600 cm", true},
		{"točno na pragu", st, 430, "redovna obrana 600 cm", true},
		{"iznad svih", st, 960, "", false},
		{"bez pragova", stSPragovima(nil, nil, nil, nil), 230, "", false},
		{"neupotrebljiv prvi prag", &models.Station{
			ID: uuid.New(), Code: "p", Name: "P",
			Prep:    models.Threshold{Raw: "po procjeni"},
			Regular: models.Threshold{Cm: cmPtr(480)},
		}, 230, "redovna obrana 480 cm", true},
	} {
		t.Run(sc.ime, func(t *testing.T) {
			oc, pr := nizSVisinom(izdano, sc.v)
			c := crtajNizSPrognozomPriblizeno(oc, "vodostaj", sc.st, nil, pr, false)
			if c.MozePribliziti != sc.pribl {
				t.Errorf("MozePribliziti = %v, želim %v (pragovi: %+v)", c.MozePribliziti, sc.pribl, c.PragoviGrafa)
			}
			if sc.zeli != "" {
				var nasao bool
				for _, th := range c.PragoviGrafa {
					if th.Label == sc.zeli {
						nasao = true
					}
				}
				if !nasao {
					t.Errorf("nema praga %q u %+v", sc.zeli, c.PragoviGrafa)
				}
			}
		})
	}
}

// „Približi” uklanja samo prag dodan po pravilu sljedećeg praga; prag koji je
// blizu vode ostaje, a gumb se vidi samo kad mijenja sliku.
func TestPribliziMakneSamoDodaniPrag(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := stSPragovima(cmPtr(430), cmPtr(600), nil, nil)
	oc, pr := nizSVisinom(izdano, 450)

	puni := crtajNizSPrognozomPriblizeno(oc, "vodostaj", st, nil, pr, false)
	blizu := crtajNizSPrognozomPriblizeno(oc, "vodostaj", st, nil, pr, true)
	if len(puni.PragoviGrafa) != 2 || len(blizu.PragoviGrafa) != 1 || blizu.PragoviGrafa[0].Label != "pripremno stanje 430 cm" {
		t.Errorf("pragovi puni=%+v, blizu=%+v", puni.PragoviGrafa, blizu.PragoviGrafa)
	}
	if !puni.MozePribliziti || !blizu.MozePribliziti {
		t.Errorf("MozePribliziti mora biti true u oba stanja: puni=%v blizu=%v", puni.MozePribliziti, blizu.MozePribliziti)
	}
	if blizu.Max >= puni.Max {
		t.Errorf("približeni graf nije smanjio raspon: blizu.Max=%d puni.Max=%d", blizu.Max, puni.Max)
	}
}

// Razdoblje i „Približi” čuvaju se zajedno u adresi, kao i ostali parametri na
// stranici letve (npr. page=2), a gumba nema kad ništa ne mijenja.
func TestPribliziIRazdobljeUAdresi(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	// Postavimo visok prag (900 cm) daleko iznad vode (~200–350 cm) da pravilo 1 doda prag
	o.st.Prep = models.Threshold{Cm: cmPtr(900)}
	o.st.Regular = models.Threshold{}
	if err := o.stanice.UpdateStation(t.Context(), o.st); err != nil {
		t.Fatal(err)
	}

	// Stranica letve čuva page=2 uz pogled i priblizi
	ws := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"?page=2&pogled=7&priblizi=1", nil))
	if ws.Code != http.StatusOK {
		t.Fatalf("stranica letve: %d", ws.Code)
	}
	hs := ws.Body.String()
	for _, zeli := range []string{`page=2`, `pogled=30&amp;priblizi=1`, `data-priblizi="0" aria-pressed="true"`, "Približi"} {
		if !strings.Contains(hs, zeli) {
			t.Errorf("stranica letve nema %q", zeli)
		}
	}

	// Izvadak grafa za Prognoze
	wg := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf?pogled=7&priblizi=1", nil))
	if wg.Code != http.StatusOK {
		t.Fatalf("graf: %d", wg.Code)
	}
	hg := wg.Body.String()
	for _, zeli := range []string{`href="/readings/station/` + id + `?pogled=30&amp;priblizi=1"`,
		`href="/readings/station/` + id + `?pogled=7" data-priblizi="0" aria-pressed="true"`} {
		if !strings.Contains(hg, zeli) {
			t.Errorf("izvadak grafa nema %q", zeli)
		}
	}

	// Bez pragova gumba „Približi” nema
	o.st.Prep = models.Threshold{}
	if err := o.stanice.UpdateStation(t.Context(), o.st); err != nil {
		t.Fatal(err)
	}
	wBez := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil))
	if strings.Contains(wBez.Body.String(), "Približi") {
		t.Error("bez dodanog praga gumb Približi ne smije biti prikazan")
	}
}

// Os počinje na okrugloj podjeli ispod najniže vrijednosti, uključujući
// vodostaje ispod nule; arhiva i protok ostaju nepromijenjeni.
func TestOsOkruglaIspodNuleIArhivaOstajeIsta(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	oc, pr := nizSVisinom(izdano, -25) // vrijednosti od -65 do +20
	c := crtajNizSPrognozom(oc, "vodostaj", nil, nil, pr)
	if c.Min >= -65 || len(c.YTicks) == 0 || c.YTicks[0].Label != brojHR(c.Min) {
		t.Errorf("negativni vodostaj: Min=%d, prva podjela=%+v", c.Min, c.YTicks)
	}

	// Arhiva (bez prognoze): visok prag se ne dodaje po pravilu 1
	st := stSPragovima(cmPtr(900), nil, nil, nil)
	arh := crtajNiz(oc, "vodostaj", st, nil)
	if len(arh.Thresholds) != 0 || arh.MozePribliziti {
		t.Errorf("arhiva ne smije dobiti dodani prag: %+v", arh.Thresholds)
	}

	// Pomoć u odlomku ocitanja-graf spominje gumb Približi
	if !strings.Contains(pomocHTML(t), "<em>Približi</em>") {
		t.Error("Pomoć nema rečenicu o gumbu Približi")
	}
}

// Kad je voda na lijevoj strani tik ispod crte praga, natpis praga pomiče se
// iznad crte ili na desni kraj da ne preklapa crtu vodostaja.
func TestNatpisPragaNePreklapaCrtu(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := stSPragovima(cmPtr(300), cmPtr(500), nil, nil)
	oc := []models.SpojenaVrijednost{
		{Kad: izdano.Add(-72 * time.Hour), Vrijednost: 288},
		{Kad: izdano.Add(-48 * time.Hour), Vrijednost: 290},
		{Kad: izdano.Add(-24 * time.Hour), Vrijednost: 285},
		{Kad: izdano, Vrijednost: 250},
	}
	pr := &PrognozaNiza{
		Izdano: izdano, Udio: 70,
		Tocke: []TockaPrognoze{
			{Kad: izdano, Vrijednost: 250, Dolje: 250, Gore: 250},
			{Kad: izdano.Add(48 * time.Hour), Vrijednost: 180, Dolje: 160, Gore: 200},
		},
	}
	c := crtajNizSPrognozom(oc, "vodostaj", st, nil, pr)
	if len(c.PragoviGrafa) == 0 {
		t.Fatal("očekujem prag na grafu")
	}
	th := c.PragoviGrafa[0]
	if th.Anchor == "start" && th.Dy == "1.15em" {
		t.Errorf("natpis praga %q ostao je lijevo ispod crte preko vodostaja: %+v", th.Label, th)
	}
}

// Mobitel, 7 dana unatrag i 6 dana prognoze s troznamenkastim vrijednostima:
// na uskom grafu s lijevim rubom 64 stanu svih šest vrijednosti.
func TestPrognoza7hUskiGraf7DanaSvihSest(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	prog := &PrognozaNiza{Izdano: izdano, Udio: 70}
	prog.Tocke = append(prog.Tocke, TockaPrognoze{Kad: izdano, Vrijednost: 128, Dolje: 128, Gore: 128})
	for i, v := range []float64{131, 134, 131, 153, 208, 234} {
		t7 := time.Date(2026, 12, 26+i, 7, 0, 0, 0, models.Zagreb)
		prog.Tocke = append(prog.Tocke, TockaPrognoze{Kad: t7, Vrijednost: v, Dolje: v - 20, Gore: v + 25})
	}
	c := crtajNizUzakSPrognozom(nizOcitanja(izdano, 7*24), "vodostaj", nil, nil, prog)
	if c.Lijevo != 64 {
		t.Errorf("uski graf s prognozom: Lijevo = %.0f, želim 64", c.Lijevo)
	}
	if len(c.Prognoza7h) != 6 {
		t.Errorf("uski graf 7 dana: očekujem svih 6 vrijednosti, dobio %d (%+v)", len(c.Prognoza7h), c.Prognoza7h)
	}
	oznakeUnutarSlike(t, c)
}

// Vrijednost zadnjeg mjerenja bira položaj koji ne siječe crtu: kad voda raste
// stoji gore lijevo, a kad pada spušta se dolje lijevo.
func TestZadnjeMjerenjeRastIPad(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	prog := &PrognozaNiza{
		Izdano: izdano, Udio: 70,
		Tocke: []TockaPrognoze{
			{Kad: izdano, Vrijednost: 200, Dolje: 200, Gore: 200},
			{Kad: izdano.Add(48 * time.Hour), Vrijednost: 190, Dolje: 170, Gore: 210},
		},
	}

	// Rast: vrijednosti prije zadnjeg su niže -> natpis ide iznad točke (manji Y)
	var rast []models.SpojenaVrijednost
	for i := 72; i >= 0; i -= 6 {
		rast = append(rast, models.SpojenaVrijednost{Kad: izdano.Add(-time.Duration(i) * time.Hour), Vrijednost: 200 - float64(i)*1.5})
	}
	cRast := crtajNizSPrognozom(rast, "vodostaj", nil, nil, prog)
	if cRast.Zadnje == nil || cRast.Zadnje.VrijednostY >= cRast.Zadnje.Y {
		t.Errorf("rast vode: vrijednost mora biti iznad točke, dobio %+v", cRast.Zadnje)
	}

	// Pad: vrijednosti prije zadnjeg su više -> natpis ide ispod točke (veći Y)
	var pad []models.SpojenaVrijednost
	for i := 72; i >= 0; i -= 6 {
		pad = append(pad, models.SpojenaVrijednost{Kad: izdano.Add(-time.Duration(i) * time.Hour), Vrijednost: 200 + float64(i)*1.5})
	}
	cPad := crtajNizSPrognozom(pad, "vodostaj", nil, nil, prog)
	if cPad.Zadnje == nil || cPad.Zadnje.VrijednostY <= cPad.Zadnje.Y {
		t.Errorf("pad vode: vrijednost mora biti ispod točke da ne siječe crtu, dobio %+v", cPad.Zadnje)
	}
}

// Široki graf s prognozom ima 1100 × 400 i rubove 64 / 24, dok arhiva ostaje
// 1600 × 420 s rubovima 96 / 116; tekstovi na grafu imaju obrub u boji podloge.
func TestSirokiGrafPrognozeDimenzijeIObrub(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	oc := nizOcitanja(izdano, 7*24)

	s := crtajNizSPrognozom(oc, "vodostaj", nil, nil, nizPrognoze(izdano, 6*24))
	if got := [4]int{s.Width, s.Height, int(s.Lijevo), int(s.Desno)}; got != [4]int{1100, 400, 64, 24} {
		t.Errorf("široki s prognozom: %v, želim [1100 400 64 24]", got)
	}
	arh := crtajNiz(oc, "vodostaj", nil, nil)
	if got := [4]int{arh.Width, arh.Height, int(arh.Lijevo), int(arh.Desno)}; got != [4]int{1600, 420, 96, 116} {
		t.Errorf("arhiva se promijenila: %v", got)
	}
	css, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), "paint-order: stroke") {
		t.Error("u style.css nedostaje paint-order: stroke za čitljivost natpisa na grafu")
	}
}

// Na stranici letve i u kartici prognoze široki/uski oblik grafa (i presjeka
// korita) bira se po širini spremnika (do 800 px uski, najviše 640 px širok),
// dok pravilo po širini zaslona ostaje za ostale stranice i starije preglednike.
func TestGrafSpremnikPoSiriniPloce(t *testing.T) {
	cssBytes, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	for _, zeli := range []string{
		"@media (max-width: 700px)",
		"@supports (container-type: inline-size)",
		"container-type: inline-size",
		".letva-ploca",
		".prog-graf-prostor",
		"@container (max-width: 800px)",
		"@container (min-width: 801px)",
		"max-width: 640px",
	} {
		if !strings.Contains(css, zeli) {
			t.Errorf("u style.css nedostaje %q za odabir oblika po širini ploče", zeli)
		}
	}
}

// Poruka o prošlom spremanju ne ide u poveznice iznad grafa, a stranica tablice
// ostaje samo uz isto razdoblje: druga stranica 7 dana nije druga stranica 30 dana.
func TestAdreseGrafaBezPorukeIStareStranice(t *testing.T) {
	var d ReadingHistoryData
	q := url.Values{"pogled": {"7"}, "page": {"2"}, "success": {"Spremljeno"}, "error": {"Nije"}, "sektor": {"B"}}
	postaviAdreseGrafa(&d, q, "7", false)
	for sto, x := range map[string][2]string{
		"7 dana":   {d.URLPogled7, "?page=2&pogled=7&sektor=B"},
		"30 dana":  {d.URLPogled30, "?pogled=30&sektor=B"},
		"Približi": {d.URLPriblizi, "?page=2&pogled=7&priblizi=1&sektor=B"},
	} {
		if x[0] != x[1] {
			t.Errorf("%s: %q, treba %q", sto, x[0], x[1])
		}
	}
	if q.Get("success") == "" {
		t.Error("upit stranice se ne smije mijenjati")
	}
}

// Vrijednost stoji s iste strane praga kao njezina točka: 288 iznad crte od 300 cm
// izgledalo bi kao pripremno stanje, iako je voda ispod njega.
func TestVrijednostOstajeSIsteStranePraga(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 14, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	prog := &PrognozaNiza{Izdano: izdano, Udio: 70}
	for i := 0; i <= 6*24; i++ { // pada od 340 do 240, preko praga
		v := 340 - float64(i)*100/(6*24)
		prog.Tocke = append(prog.Tocke, TockaPrognoze{Kad: izdano.Add(time.Duration(i) * time.Hour),
			Vrijednost: v, Dolje: v - 5 - float64(i)/4, Gore: v + 5 + float64(i)/4})
	}
	for ime, sada := range map[string]float64{"voda iznad praga": 340, "voda tik ispod praga": 298} {
		oc := nizOcitanja(izdano, 7*24) // raste do 300
		for i := range oc {
			oc[i].Vrijednost += sada - 300
		}
		for oblik, crtaj := range map[string]func([]models.SpojenaVrijednost, string, *models.Station, []models.HQKrivulja, *PrognozaNiza) *Chart{
			"široki": crtajNizSPrognozom, "uski": crtajNizUzakSPrognozom} {
			c := crtaj(oc, "vodostaj", stSPragovima(cmPtr(300), cmPtr(500), nil, nil), nil, prog)
			if len(c.Prognoza7h) != 6 || len(c.PragoviGrafa) == 0 || c.Zadnje == nil {
				t.Fatalf("%s, %s: vrijednosti %d, pragova %d", ime, oblik, len(c.Prognoza7h), len(c.PragoviGrafa))
			}
			font := fontOznakePrognoze(c.Uzak)
			provjeri := func(tekst string, tockaY, tekstY float64) {
				for _, p := range c.PragoviGrafa {
					if (tockaY <= p.Y) != (tekstY <= p.Y) || tekstY > p.Y && tekstY-visinaBroja*font < p.Y {
						t.Errorf("%s, %s: %s (y %.0f) nije s iste strane praga %s (y %.0f) kao točka (y %.0f)",
							ime, oblik, tekst, tekstY, p.Label, p.Y, tockaY)
					}
				}
			}
			for _, o := range c.Prognoza7h {
				provjeri(o.Tekst, o.Y, o.TekstY)
			}
			provjeri(c.Zadnje.Vrijednost, c.Zadnje.Y, c.Zadnje.VrijednostY)
		}
	}
}

// Između dva praga blizu jedan drugome broju nema mjesta ni iznad ni ispod točke
func TestPolozajVrijednostiKadNemaMjesta(t *testing.T) {
	c := &Chart{Height: 400, Vrh: 34, Dno: 52}
	if y, ima := polozajVrijednosti7h(c, 200, 195, 205, 15, []float64{198, 202}); ima {
		t.Errorf("između pragova na 198 i 202 broj je stao na %.0f", y)
	}
	if y, ima := polozajVrijednosti7h(c, 200, 150, 340, 15, []float64{160}); !ima || y != 190 {
		t.Errorf("raspon do dna slike: %.0f, treba 190 (tik iznad točke)", y)
	}
	if y, ima := polozajVrijednosti7h(c, 200, 150, 250, 15, []float64{200}); !ima || y != 140 {
		t.Errorf("vrijednost jednaka pragu: %.0f, treba 140 (iznad crte)", y)
	}
}
