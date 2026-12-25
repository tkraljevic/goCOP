package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Rečenice obrasca zahvata (crtež 19a, 3): stanje u skladištu po oblicima,
// što stoji na mjestu i upozorenje uz dan prije zaključene inventure.
func TestReceniceZahvata(t *testing.T) {
	bez := func(s string) string { return strings.ReplaceAll(s, " ", " ") }
	vrece := models.VrstaSredstva{ID: "vrece", Naziv: "Vreće 50x80 cm", Jedinica: "kom", Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}
	lopata := models.VrstaSredstva{ID: "lopata", Naziv: "Lopata", Jedinica: "kom"}
	stanje := []models.StanjeVrste{
		{Vrsta: vrece, PoOblicima: map[string]float64{models.OblikPrazno: 263550, models.OblikPunjeno: 1400}},
		{Vrsta: lopata, PoOblicima: map[string]float64{models.OblikOsnovni: 12}},
		{Vrsta: models.VrstaSredstva{ID: "prazna"}, PoOblicima: map[string]float64{}},
	}
	r := stanjaZaRecenicu(stanje)
	if bez(r["vrece"]) != "263 550 praznih i 1 400 napunjenih" || r["lopata"] != "12 kom" || len(r) != 2 {
		t.Errorf("stanje u skladištu: %q", r)
	}
	if spojiRijecima([]string{"a", "b", "c"}) != "a, b i c" || spojiRijecima(nil) != "" {
		t.Error("spajanje riječima")
	}

	teren := []models.Stanje{
		{AreaID: 16, SectionCode: "B.16.5", VrstaID: "vrece", Oblik: models.OblikPunjeno, Kolicina: 800},
		{AreaID: 16, SectionCode: "B.16.5", VrstaID: "agregat", Kolicina: 1},
		{AreaID: 16, Mjesto: "kod ustave", VrstaID: "lopata", Kolicina: 4},
	}
	stoji := stojiNaMjestima(teren, []models.VrstaSredstva{vrece, lopata})
	if bez(stoji[teren[0].Teren().Kljuc()]) != "Vreće 50x80 cm 800 napunjenih, agregat 1" || stoji[teren[2].Teren().Kljuc()] != "Lopata 4 kom" {
		t.Errorf("na mjestu: %q", stoji)
	}

	dan := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
	zakljuceno := dan.Add(48 * time.Hour)
	popisi := []models.Popis{{Dan: dan.AddDate(-1, 0, 0), ZakljucenoAt: &zakljuceno}, {Dan: dan, ZakljucenoAt: &zakljuceno}, {Dan: dan.AddDate(0, 1, 0)}}
	if got := zadnjaZakljucena(popisi); !got.Equal(dan) {
		t.Errorf("zadnja zaključena: %v", got)
	}
	if u := upozorenjeInventure(dan.Add(15*time.Hour), dan); !strings.Contains(u, "31. 12. 2025.") {
		t.Errorf("isti dan kao inventura: %q", u)
	}
	if upozorenjeInventure(dan.AddDate(0, 0, 1), dan) != "" || upozorenjeInventure(dan, time.Time{}) != "" {
		t.Error("upozorenje poslije inventure ili bez nje")
	}
}

func TestReceniceZahvataNeispravno(t *testing.T) {
	bez := func(s string) string { return strings.ReplaceAll(s, " ", " ") }
	vrece := models.VrstaSredstva{ID: "probne-vrece", Naziv: "Probne vreće", Jedinica: "kom", Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}
	lopata := models.VrstaSredstva{ID: "probna-lopata", Naziv: "Probna lopata", Jedinica: "kom"}
	pumpa := models.VrstaSredstva{ID: "probna-pumpa", Naziv: "Probna pumpa", Jedinica: "kom"}
	samoNeispVrece := models.VrstaSredstva{ID: "probne-vrece-2", Naziv: "Probne vreće 2", Jedinica: "kom", Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}
	bezNeisp := models.VrstaSredstva{ID: "probne-vrece-3", Naziv: "Probne vreće 3", Jedinica: "kom", Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}

	stanje := []models.StanjeVrste{
		{Vrsta: vrece, PoOblicima: map[string]float64{models.OblikPrazno: 100, models.OblikPunjeno: 40, models.OblikNeispravno: 5}},
		{Vrsta: samoNeispVrece, PoOblicima: map[string]float64{models.OblikNeispravno: 7}},
		{Vrsta: lopata, PoOblicima: map[string]float64{models.OblikOsnovni: 12, models.OblikNeispravno: 3}},
		{Vrsta: pumpa, PoOblicima: map[string]float64{models.OblikNeispravno: 2}},
		{Vrsta: bezNeisp, PoOblicima: map[string]float64{models.OblikPrazno: 50, models.OblikNeispravno: 0}},
	}
	r := stanjaZaRecenicu(stanje)
	for id, want := range map[string]string{
		"probne-vrece":   "100 praznih, 40 napunjenih i 5 neispravnih",
		"probne-vrece-2": "7 neispravnih",
		"probna-lopata":  "12 kom i 3 neispravnih",
		"probna-pumpa":   "2 neispravnih",
		"probne-vrece-3": "50 praznih",
	} {
		if got := bez(r[id]); got != want {
			t.Errorf("%s: dobiveno %q, očekivano %q", id, got, want)
		}
	}
}

func TestKnjigaSkladistaNeispravno(t *testing.T) {
	sk := &models.Skladiste{ID: "sk-proba", Naziv: "Probno skladište", Sektor: "P", AreaID: 1, AreaName: "Probno područje"}
	dan := time.Date(2026, 9, 15, 0, 0, 0, 0, models.Zagreb)
	vrece := models.VrstaSredstva{ID: "probne-vrece", Grupa: models.GrupaMaterijal, Redoslijed: 1, Naziv: "Probne vreće", Jedinica: "kom", Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}
	pumpa := models.VrstaSredstva{ID: "probna-pumpa", Grupa: models.GrupaOprema, Redoslijed: 1, Naziv: "Probna pumpa", Jedinica: "kom"}

	// Kad neispravnog nema, tablica ostaje na 8 stupaca bez stupca za neispravno.
	bezStanje := []models.StanjeVrste{
		{Vrsta: vrece, Ukupno: 140, PoOblicima: map[string]float64{models.OblikPrazno: 100, models.OblikPunjeno: 40}},
	}
	kBez := KnjigaSkladista(sk, dan, bezStanje, nil, nil, ZaglavljeIzvoza{Organizacija: "Probna ustanova"})
	var glavaBez []string
	for _, red := range kBez.Listovi[0].Redci {
		if len(red) > 0 && red[0].Tekst == "R. br." {
			for _, c := range red {
				glavaBez = append(glavaBez, c.Tekst)
			}
			break
		}
	}
	if len(glavaBez) != 8 {
		t.Fatalf("bez neispravnog očekivano 8 stupaca, dobiveno %d: %v", len(glavaBez), glavaBez)
	}
	for _, h := range glavaBez {
		if strings.Contains(h, "neispravno") {
			t.Errorf("bez neispravnog ne smije biti stupca za neispravno: %v", glavaBez)
		}
	}

	// Kad neispravnog ima, dodaje se stupac „od toga neispravno” za vrste s oblicima i bez njih.
	sNeisp := []models.StanjeVrste{
		{Vrsta: vrece, Ukupno: 105, PoOblicima: map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 5}},
		{Vrsta: pumpa, Ukupno: 12, PoOblicima: map[string]float64{models.OblikOsnovni: 10, models.OblikNeispravno: 2}},
	}
	kSa := KnjigaSkladista(sk, dan, sNeisp, nil, nil, ZaglavljeIzvoza{Organizacija: "Probna ustanova"})
	stupacNeisp := -1
	var nasaoVrece, nasaoPumpu bool
	for _, red := range kSa.Listovi[0].Redci {
		if len(red) > 0 && red[0].Tekst == "R. br." {
			if len(red) != 9 {
				t.Fatalf("s neispravnim očekivano 9 stupaca, dobiveno %d", len(red))
			}
			for i, c := range red {
				if strings.Contains(c.Tekst, "neispravno") {
					stupacNeisp = i
				}
			}
		}
		if len(red) > 6 && red[1].Tekst == "Probne vreće" {
			nasaoVrece = true
			if red[6].Broj != 5 {
				t.Errorf("Probne vreće neispravno = %v, očekivano 5", red[6])
			}
		}
		if len(red) > 6 && red[1].Tekst == "Probna pumpa" {
			nasaoPumpu = true
			if red[6].Broj != 2 {
				t.Errorf("Probna pumpa neispravno = %v, očekivano 2", red[6])
			}
		}
	}
	if stupacNeisp != 6 || !nasaoVrece || !nasaoPumpu {
		t.Errorf("stupac=%d vrece=%v pumpa=%v", stupacNeisp, nasaoVrece, nasaoPumpu)
	}
}
