package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Prognoza koja se zaokruži na prag obrane mora nositi taj stadij na svakom
// mjestu: na kartici (satni, dnevni, niz prikaza, susjedi), u oznaci prelaska,
// u Sažetku i na grafu (uključujući .5 vrijednosti).
func TestPrognozaZaokruzenaNaPragNosiStadij(t *testing.T) {
	p300, p301, r500 := 300, 301, 500
	st300 := models.Station{
		Code:    "p-prag",
		Name:    "Pragovac",
		Prep:    models.Threshold{Cm: &p300},
		Regular: models.Threshold{Cm: &r500},
	}
	st301 := models.Station{
		Code: "p-nepar",
		Name: "Neparac",
		Prep: models.Threshold{Cm: &p301},
	}

	if got := razinaObrane(st300, 299.6); got != "prep" {
		t.Errorf("razinaObrane(299.6 uz prag 300) = %q, želim prep", got)
	}
	if got := razinaObrane(st300, 299.5); got != "prep" {
		t.Errorf("razinaObrane(299.5 uz prag 300) = %q, želim prep", got)
	}
	if got := razinaObrane(st300, 299.4); got != "" {
		t.Errorf("razinaObrane(299.4 uz prag 300) = %q, želim prazno", got)
	}
	if got := razinaObrane(st301, 300.5); got != "prep" {
		t.Errorf("razinaObrane(300.5 uz prag 301) = %q, želim prep", got)
	}

	// celijeDana: prikazani broj i stadij moraju se slagati i za vrijednost i za gornju granicu.
	izdano := time.Date(2026, 11, 2, 7, 0, 0, 0, models.Zagreb)
	_, ciljevi := daniPregleda(izdano)
	pl := PregledLetve{
		Letva: "p-prag",
		Satno: map[int64]PregledVrijednost{
			ciljevi[0]: {Vrijednost: 299.6, Dolje: 294.0, Gore: 305.0, BoljaOdPostojanosti: true},
			ciljevi[1]: {Vrijednost: 290.0, Dolje: 280.4, Gore: 299.6, BoljaOdPostojanosti: true},
		},
	}
	dani := celijeDana("p-prag", 0, pl, ciljevi, nil, nil, st300)
	if dani[0].Cm != "300" || dani[0].Razina != "prep" || dani[0].Moguce != "" {
		t.Errorf("celijeDana(299.6): Cm=%q Razina=%q Moguce=%q", dani[0].Cm, dani[0].Razina, dani[0].Moguce)
	}
	if dani[1].Cm != "290" || dani[1].Razina != "" || dani[1].Moguce != "prep" {
		t.Errorf("celijeDana(gore=299.6): Cm=%q Razina=%q Moguce=%q", dani[1].Cm, dani[1].Razina, dani[1].Moguce)
	}

	// .5 vrijednost (300.5 -> 301) mora dati isti zaokruženi broj i stadij kao Excel i pomoćnik.
	plNepar := PregledLetve{
		Letva: "p-nepar",
		Satno: map[int64]PregledVrijednost{
			ciljevi[0]: {Vrijednost: 300.5, Dolje: 295.0, Gore: 306.0, BoljaOdPostojanosti: true},
		},
	}
	daniNepar := celijeDana("p-nepar", 0, plNepar, ciljevi, nil, nil, st301)
	if daniNepar[0].Cm != "301" || daniNepar[0].Razina != "prep" {
		t.Errorf("celijeDana(300.5 uz prag 301): Cm=%q Razina=%q", daniNepar[0].Cm, daniNepar[0].Razina)
	}

	// upisiIzNiza i satniStupci (prognoze_prikaz.go).
	var cel CelijaDana
	upisiIzNiza(&cel, tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 299.6, Dolje: 294, Gore: 305}}, tockaPrikaza{}, st300)
	if cel.Cm != "300" || cel.Razina != "prep" || cel.Moguce != "" {
		t.Errorf("upisiIzNiza(299.6): Cm=%q Razina=%q Moguce=%q", cel.Cm, cel.Razina, cel.Moguce)
	}
	upisiIzNiza(&cel, tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 300.5, Dolje: 295, Gore: 306}}, tockaPrikaza{}, st301)
	if cel.Cm != "301" || cel.Razina != "prep" {
		t.Errorf("upisiIzNiza(300.5): Cm=%q Razina=%q", cel.Cm, cel.Razina)
	}
	letveSat := []LetvaPrognoze{{Kod: "p-nepar", Vrijednosti: []VrijednostPrognoze{{DosegH: 6}}}}
	nizCm := make([]tockaPrikaza, 7)
	nizCm[6] = tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 300.5, Dolje: 298.5, Gore: 302.5, BoljaOdPostojanosti: true}}
	satniStupci(letveSat, map[string]nizPrikaza{"p-nepar": {Cm: nizCm, Q: make([]tockaPrikaza, 7)}}, map[string]models.Station{"p-nepar": st301})
	if v := letveSat[0].Vrijednosti[0]; v.Cm != "301" || v.Razina != "prep" || v.Moguce != "" {
		t.Errorf("satniStupci(300.5 uz prag 301): Cm=%q Razina=%q Moguce=%q", v.Cm, v.Razina, v.Moguce)
	}

	// upisiIzSusjeda (prognoze_susjedi.go).
	var celS CelijaDana
	upisiIzSusjeda(&celS, 299.6, st300)
	if celS.Cm != "300" || celS.Razina != "prep" {
		t.Errorf("upisiIzSusjeda(299.6): Cm=%q Razina=%q", celS.Cm, celS.Razina)
	}
	upisiIzSusjeda(&celS, 300.5, st301)
	if celS.Cm != "301" || celS.Razina != "prep" {
		t.Errorf("upisiIzSusjeda(300.5): Cm=%q Razina=%q", celS.Cm, celS.Razina)
	}

	// oznakaPrelaska (prognoze_prelazak.go): +6 h na 299.6 doseže pripremno.
	sada, v6 := 280.0, 299.6
	lp := LetvaPrognoze{
		SadaCmV:     &sada,
		Vrijednosti: []VrijednostPrognoze{{DosegH: 6, Ima: true, Cm: "300", CmV: &v6}},
	}
	if p := oznakaPrelaska(lp, st300, []int{24}); p == nil || p.Razina != "prep" || p.Tekst != "↑ pripremno od +6 h" {
		t.Errorf("oznakaPrelaska(+6h=299.6): %+v", p)
	}

	// stanjeObrane (prognoze_sazetak.go).
	if s, ok := stanjeObrane(st300, 299.6); !ok || s != "pripremno stanje" {
		t.Errorf("stanjeObrane(299.6 uz prag 300) = %q %v", s, ok)
	}
	if s, ok := stanjeObrane(st300, 299.4); ok || s != "ispod pragova obrane" {
		t.Errorf("stanjeObrane(299.4 uz prag 300) = %q %v", s, ok)
	}
	if s, ok := stanjeObrane(st301, 300.5); !ok || s != "pripremno stanje" {
		t.Errorf("stanjeObrane(300.5 uz prag 301) = %q %v", s, ok)
	}

	// Graf letve (oznaciPrognozu7h i oznakaPrognozeVelicine): 300.5 -> "301".
	sVremenomGrafa(t, izdano)
	prog := &PrognozaNiza{
		Izdano: izdano, Udio: 70,
		Tocke: []TockaPrognoze{
			{Kad: izdano, Vrijednost: 280, Dolje: 280, Gore: 280},
			{Kad: izdano.Add(24 * time.Hour), Vrijednost: 300.5, Dolje: 294.5, Gore: 306.5},
		},
	}
	c := crtajNizSPrognozom(nizOcitanja(izdano, 7*24), "vodostaj", &st301, nil, prog)
	if len(c.Prognoza7h) != 1 || c.Prognoza7h[0].Tekst != "301" {
		t.Errorf("graf 7h za 300.5: %+v", c.Prognoza7h)
	}
	if oz := oznakaPrognozeVelicine("vodostaj", 0, TockaPrognoze{Vrijednost: 300.5, Dolje: 294.5, Gore: 306.5}, "cm"); oz != "301 cm (295 do 307)" {
		t.Errorf("oznakaPrognozeVelicine(300.5) = %q, želim 301 cm (295 do 307)", oz)
	}
}

// Isti broj piše na kartici, u natpisu izračunatog, na oznaci ušća i u
// oblačiću uzdužnog profila, i ispod nule i kad je decimala blizu polovice.
func TestIstiBrojNaKarticiIUOblacicu(t *testing.T) {
	izdano := time.Date(2026, 9, 27, 7, 0, 0, 0, models.Zagreb)
	for v, zelim := range map[float64]string{49.46: "49", 300.5: "301", -300.5: "-301", -12.5: "-13", -0.4: "0"} {
		if g := cmPrognoze(v); g != zelim {
			t.Errorf("kartica za %v: %q, želim %q", v, g, zelim)
		}
		if g := uVelicini(map[string]float64{"vodostaj": v}, "vodostaj"); g != zelim {
			t.Errorf("„sada” za %v: %q, želim %q", v, g, zelim)
		}
		if g := natpisNaUscu("Izmišljena", v, ""); g != "Izmišljena "+zelim+" cm" {
			t.Errorf("ušće za %v: %q", v, g)
		}
		if g := izracunatoZa(PregledLetve{Izracunato: map[string]float64{"vodostaj": v}}, izdano); g != "izračunato za 07:00: "+zelim+" cm" {
			t.Errorf("izračunato za %v: %q", v, g)
		}
		l := LetvaProfila{Letva: "x", Naziv: "Izmišljena", JutroCm: v, SadaCm: v, ImaSada: true, Cm: map[int]float64{24: v}}
		var n nizProfila
		js := nizZaOblacic([]LetvaProfila{l}, []ProfilCrta{{Doseg: 24}}, func(r float64) float64 { return r })
		if err := json.Unmarshal([]byte(js), &n); err != nil {
			t.Fatal(err)
		}
		// cijeli broj skripta više ne može zaokružiti na drugu stranu
		for ime, x := range map[string]float64{"prognoza": *n.V[0][0], "sada": *n.Sada[0], "jutro": n.Jutro[0]} {
			if g := brojHRf(x, -1); g != zelim {
				t.Errorf("oblačić, %s za %v: %q, želim %q", ime, v, g, zelim)
			}
		}
	}
}

// Polja +6 h i +12 h na kartici nose boju stadija kao i dani: puna kad je
// prognoza dosegla prag, iscrtkana kad ga doseže tek gornja granica raspona.
func TestBliziDoseziNoseBojuStadija(t *testing.T) {
	prag := 300
	st := models.Station{Code: "p-prag", Prep: models.Threshold{Cm: &prag}}
	niz := make([]tockaPrikaza, SatiPrikaza+1)
	niz[6] = tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 296, Dolje: 292, Gore: 300, BoljaOdPostojanosti: true}}
	niz[12] = tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 304, Dolje: 298, Gore: 310, BoljaOdPostojanosti: true}}
	niz[24] = tockaPrikaza{Ima: true, PregledVrijednost: PregledVrijednost{Vrijednost: 280, Dolje: 270, Gore: 290, BoljaOdPostojanosti: true}}
	letve := []LetvaPrognoze{{Kod: "p-prag", Naziv: "Pragovac", ImaTermina: true,
		Vrijednosti: []VrijednostPrognoze{{DosegH: 6}, {DosegH: 12}, {DosegH: 24}}}}
	satniStupci(letve, map[string]nizPrikaza{"p-prag": {Cm: niz, Q: make([]tockaPrikaza, SatiPrikaza+1)}}, map[string]models.Station{"p-prag": st})
	html := iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "Ana Anić"}, ActiveNav: "prognoze",
		Tablice: []TablicaPrognoza{{Naslov: "Primjerica", Letve: letve}},
	})
	for termin, klasa := range map[string]string{
		"6h":  `class="prog-termin dan-moguce-prep"`,
		"12h": `class="prog-termin dan-prep"`,
		"24h": `class="prog-termin"`,
	} {
		i := strings.Index(html, `data-termin="`+termin+`"`)
		if i < 0 {
			t.Fatalf("nema polja %s", termin)
		}
		polje := html[strings.LastIndex(html[:i], "<div"):i]
		if !strings.Contains(polje, klasa) {
			t.Errorf("polje +%s: %s, želim %s", termin, strings.TrimSpace(polje), klasa)
		}
	}
}
