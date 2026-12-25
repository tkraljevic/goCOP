package web

import (
	"math"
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
	if len(kratki.XTicks) < 13 || len(kratki.XTicks) > 14 {
		t.Fatalf("13 dana: očekujem 13–14 dnevnih oznaka, dobio %d", len(kratki.XTicks))
	}
	var nasaoDanas bool
	for _, tk := range kratki.XTicks {
		if tk.Sub == "" {
			t.Errorf("oznaka %q nema dan u tjednu", tk.Label)
		}
		if tk.Label == "25." && tk.Sub == "pet" && tk.Danas {
			nasaoDanas = true
		}
	}
	if !nasaoDanas {
		t.Errorf("današnji dan (25. pet) nije označen kao Danas: %+v", kratki.XTicks)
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
	for _, tk := range dugi.XTicks {
		if tk.Sub != "" || (!strings.Contains(tk.Label, ".12.") && !strings.Contains(tk.Label, ".11.")) {
			t.Errorf("36 dana: očekujem format dd.mm. bez drugog retka, dobio %+v", tk)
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
func TestLegendaCrteIOkomitaMreza(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo"}

	c := crtajNizSPrognozom(nizOcitanja(izdano, 48), "vodostaj", nil, nil, nizPrognoze(izdano, 48))
	sPrognozom := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "Ana Anić"},
		Station:     &st, GaugeName: "Primjerovo", LetvaStranica: "ocitanja",
		Pogled: "7", PogledOpis: "zadnjih 7 dana", Chart: c,
	})
	for _, zeli := range []string{`class="grid grid-v"`, `class="zadnje-crta"`, `class="graf-legenda"`, "izmjereno", "prognoza", "raspon 68 %"} {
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
	if strings.Contains(bezPrognoze, `class="graf-legenda"`) {
		t.Error("graf bez prognoze ne smije imati legendu")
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
