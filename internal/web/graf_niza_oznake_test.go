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
