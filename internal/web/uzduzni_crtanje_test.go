package web

import (
	"crypto/sha256"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Testovi koji opisuju kako crtajUzduzni danas slaže crtež: koji natpis ide u
// koji red, kamo se sidri, što piše kad nula ne stane. Korisnik crtež gleda
// pažljivo, pa promjena ovdje znači promjenu slike.

// letveDrave slaže Dravu od Varaždina do ušća s akumulacijama, pragovima,
// prognozom na svim dosezima i nizom po satu. Dnevni model nema vrijednosti
// na svakoj letvi, kao ni u stvarnosti; Barcsu nedostaje i zadnji doseg
// satnog lanca.
func letveDrave() []LetvaProfila {
	mjesta := []struct {
		naziv string
		rkm   float64
		kota  float64
		uob   float64
	}{
		{"Varaždin", 288, 165.2, 180}, {"Botovo", 226.8, 121.3, 90}, {"Novo Virje", 194.2, 109.5, 120},
		{"Terezino Polje", 153.4, 101.1, 150}, {"Barcs (Mađarska)", 154.1, 100.2, 110},
		{"Donji Miholjac", 80.3, 88.7, 160}, {"Belišće", 50.2, 84.1, 140}, {"Osijek", 19.1, 79.8, 100},
	}
	var letve []LetvaProfila
	for k, m := range mjesta {
		l := LetvaProfila{Letva: fmt.Sprint("drava-", k), Naziv: m.naziv, Rkm: m.rkm, KotaNule: m.kota,
			UobicajenoCm: m.uob, ImaUobicajeno: true, DugiMedijanCm: m.uob + 12 - float64(k), SrednjakCm: m.uob + 25,
			Cm: map[int]float64{}, Granice: map[int][2]float64{}, Niz: map[int]float64{},
			Pragovi: map[string]float64{"prep": m.uob + 60, "regular": m.uob + 110, "emerg": m.uob + 180},
			Razina:  []string{"", "prep", "", "regular"}[k%4]}
		val := func(h int) float64 { return m.uob + 35*math.Sin(float64(h-12*k)/30) }
		l.JutroCm, l.ImaJutro = math.Round(val(-5)), true
		l.SadaCm, l.ImaSada = math.Round(val(0)), k != 3
		for _, d := range dosezniProfila {
			if d > SatniLanacDo && k%3 == 1 || d == SatniLanacDo && k == 4 {
				continue
			}
			l.Cm[d] = math.Round(val(d))
			if d <= SatniLanacDo {
				l.Granice[d] = [2]float64{l.Cm[d] - float64(d)/8, l.Cm[d] + float64(d)/6}
			}
		}
		for h := MjerenoOd; h <= 144; h += 3 {
			l.Niz[h] = math.Round(val(h)*10) / 10
		}
		letve = append(letve, l)
	}
	akum := func(naziv string, rkm, kota float64) LetvaProfila {
		return LetvaProfila{Letva: "akum-" + naziv, Naziv: "Razina akumulacije " + naziv, Rkm: rkm, Akumulacija: true,
			SadaCm: kota + 12, ImaSada: true, JutroCm: kota, ImaJutro: true, UobicajenoCm: kota - 8, ImaUobicajeno: true,
			Niz: map[int]float64{-12: kota - 20, 6: kota + 30, 150: kota}}
	}
	letve = append(letve, akum("Čakovec", 278.6, 16752), akum("Dubrava", 255, 14749), akum("Ormož", 300.1, 19210))
	// Jezero Dubrave jutros je visoko, a Čakovca nisko, pa obje točke stoje
	// na rubu. Dubrava ima i dugogodišnje vrijednosti daleko od vala: one ne
	// smiju ni izbaciti ni razvući crte rijeke.
	letve[9].JutroCm, letve[9].DugiMedijanCm, letve[9].SrednjakCm = 14749+260, 14749+300, 14749+320
	letve[8].JutroCm = 16752 - 240
	usce := letve[len(letve)-4] // Osijek
	usce.Letva, usce.Naziv, usce.Rkm, usce.Usce = "usce:aljmas", "ušće u Dunav · Aljmaš", 0, true
	usce.Pragovi = map[string]float64{}
	return append(letve, usce)
}

// dosezniProfila su dosezi kojima su probe crteža pisane: satni lanac do
// 96 h, pa dnevni model za peti i šesti dan. Stranica crta termine čipova
// (terminiProfila), a crtež isto za bilo koji skup dosega.
var dosezniProfila = []int{6, 12, 24, 48, 72, 96, 120, 144}

var uscaDrave = []UsceUlaz{
	{Naziv: "ušće Mure", Rkm: 236.3, Tekst: "Goričan 210 cm", Vezano: true},
	{Naziv: "ušće Bednje", Rkm: 296, Vezano: false},
	{Naziv: "ušće Karašice", Rkm: 39.8, Tekst: "Petrijevci 80 cm"},
	{Naziv: "ušće u Dunav", Rkm: 0, Tekst: "Aljmaš -47 cm", Vezano: true, Letva: "aljmas"},
}

func braneDrave() []BranaUlaz {
	return []BranaUlaz{{Naziv: "Brana HE Dubrava", Rkm: 255.05}, {Naziv: "Brana HE Varaždin", Rkm: 308.6},
		{Naziv: "Brana HE Čakovec", Rkm: 278.6}, {Naziv: "Brana Donji Miholjac", Rkm: 81}}
}

// Cijeli crtež Drave mora ostati isti do zadnje decimale. Sažetak se mijenja
// samo kad se slika namjerno mijenja; tada ga treba i ovdje promijeniti.
func TestUzduzniProfilDraveOstajeIsti(t *testing.T) {
	p := crtajUzduzni("Drava", letveDrave(), uscaDrave, braneDrave()...)
	if p == nil {
		t.Fatal("nema profila")
	}
	zapis := zapisCrteza(p)
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(zaokruziZapis(zapis)))); got != sazetakDrave {
		t.Errorf("crtež Drave se promijenio: %s\n%s", got, zapis)
	}
	for _, tk := range p.Tocke {
		if tk.Naziv == "HE Dubrava" && tk.Y != p.Vrh+RubAkumulacije || tk.Naziv == "HE Čakovec" && tk.Y != p.DnoY()-RubAkumulacije {
			t.Errorf("%s na %.1f, a crtež je od %.1f do %.1f", tk.Naziv, tk.Y, p.Vrh, p.DnoY())
		}
	}
	if p.DugiPut == "" || p.SrednjakPut == "" {
		t.Errorf("dugogodišnje vrijednosti akumulacije izbacile su crte rijeke: %q, %q", p.DugiPut, p.SrednjakPut)
	}
	// Zadnji doseg satnog lanca spaja susjede preko Barcsa, kao i ostali sati.
	for _, c := range p.Crte {
		if c.Doseg == SatniLanacDo && strings.Count(c.Put, "M") != 1 {
			t.Errorf("crta za %d h prekinuta: %s", c.Doseg, c.Put)
		}
	}
}

// zaokruziZapis zaokruži decimalne brojeve u zapisu crteža na stotinku
// piksela: Apple i Intel procesori u zadnjim decimalama računaju malo
// drukčije (spajanje množenja i zbrajanja), a sažetak mora biti isti na oba.
func zaokruziZapis(s string) string {
	return reDecimalni.ReplaceAllStringFunc(s, func(b string) string {
		v, err := strconv.ParseFloat(b, 64)
		if err != nil {
			return b
		}
		return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
	})
}

var reDecimalni = regexp.MustCompile(`-?\d+\.\d+(e[-+]\d+)?`)

const sazetakDrave = "5d62fbbe27bf25a304347cc6594920380278ffe4b2565a17b64be0e286f0e226"

// letveDunava slaže Dunav od Bratislave do Bačke Palanke pri visokoj vodi, s
// pragovima blizu vala: bez ušća i akumulacije, pa pragovi ulaze u crtež.
func letveDunava() []LetvaProfila {
	mjesta := []struct {
		naziv     string
		rkm, kota float64
	}{
		{"Bratislava (Slovačka)", 1868.8, 128.3}, {"Komárom (Mađarska)", 1768.3, 104.4}, {"Esztergom (Mađarska)", 1718.6, 101.6},
		{"Budapest (Mađarska)", 1646.5, 96.3}, {"Dunaújváros (Mađarska)", 1580.6, 92.9}, {"Paks (Mađarska)", 1531.3, 85.4},
		{"Mohács (Mađarska)", 1446.9, 81.6}, {"Batina", 1424.8, 79.2}, {"Bezdan (Srbija)", 1425.5, 80.6},
		{"Aljmaš", 1380.4, 77.4}, {"Dalj", 1355.1, 76.6}, {"Vukovar", 1333.1, 75.9}, {"Sotin", 1321.6, 75.1},
		{"Mohovo", 1313.9, 74.9}, {"Ilok", 1301.2, 74.3}, {"Bačka Palanka (Srbija)", 1298.6, 73.9},
	}
	var letve []LetvaProfila
	for k, m := range mjesta {
		uob := 200 + 7*float64(k)
		val := func(h int) float64 { return uob + 260 + 60*math.Cos(float64(h-9*k)/40) }
		l := LetvaProfila{Letva: fmt.Sprint("dunav-", k), Naziv: m.naziv, Rkm: m.rkm, KotaNule: m.kota,
			UobicajenoCm: uob, ImaUobicajeno: true, DugiMedijanCm: uob + 30, SrednjakCm: uob + 45,
			Cm: map[int]float64{}, Granice: map[int][2]float64{}, Niz: map[int]float64{},
			Pragovi: map[string]float64{"prep": uob + 300, "regular": uob + 380, "emerg": uob + 700},
			Razina:  []string{"prep", "regular", "", "emerg", "crit"}[k%5]}
		l.JutroCm, l.ImaJutro = math.Round(val(-6)), true
		l.SadaCm, l.ImaSada = math.Round(val(0)), true
		for _, d := range dosezniProfila {
			if d > SatniLanacDo && k%4 == 2 {
				continue
			}
			l.Cm[d] = math.Round(val(d))
			if d <= SatniLanacDo && k != 5 {
				l.Granice[d] = [2]float64{l.Cm[d] - 5 - float64(d)/10, l.Cm[d] + 5 + float64(d)/7}
			}
		}
		for h := MjerenoOd; h <= 144; h += 2 {
			l.Niz[h] = math.Round(val(h)*10) / 10
		}
		letve = append(letve, l)
	}
	return letve
}

// Isto za Dunav pri visokoj vodi, s pragovima u slici.
func TestUzduzniProfilDunavaOstajeIsti(t *testing.T) {
	p := crtajUzduzni("Dunav", letveDunava(), []UsceUlaz{
		{Naziv: "ušće Drave", Rkm: 1382.5, Tekst: "Osijek 120 cm"}, {Naziv: "ušće Vuke", Rkm: 1333.4},
		{Naziv: "ušće Save", Rkm: 1170, Vezano: true},
	})
	if p == nil || len(p.Pragovi) == 0 {
		t.Fatal("nema profila ili pragova")
	}
	zapis := zapisCrteza(p)
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(zaokruziZapis(zapis)))); got != sazetakDunava {
		t.Errorf("crtež Dunava se promijenio: %s\n%s", got, zapis)
	}
}

const sazetakDunava = "ee4d5c9993372def66d3ddfea13836c9c4705ccb465414ef4da0fd7c41a803b9"

// Nula, uobičajena voda i srednjak koji ne stanu u crtež pišu se u kutu, svaki
// sa svoje strane. Jedna stvar „je”, više njih „su”, a čega nema ne piše se.
func TestUzduzniNapomenaIzvanCrteza(t *testing.T) {
	const mjesec, deset, sv = "voda zadnjih 30 dana (0)", "uobičajena voda (10 g.)", "srednji vodostaj"
	for _, c := range []struct {
		ime               string
		voda, uob         float64
		dugi, srednjak    float64
		nula, imaDugi, sv bool
		napomena          string
	}{
		{"sve tri iznad", 100, 400, 420, 440, false, false, false, "↑ " + mjesec + ", " + deset + " i " + sv + " su iznad crteža"},
		{"sve tri ispod", 450, 50, 60, 70, false, false, false, "↓ " + mjesec + ", " + deset + " i " + sv + " su ispod crteža"},
		{"nula u crtežu, druge dvije iznad", 100, 100, 400, 420, true, false, false, "↑ " + deset + " i " + sv + " su iznad crteža"},
		{"nula u crtežu, druge dvije ispod", 450, 450, 100, 120, true, false, false, "↓ " + deset + " i " + sv + " su ispod crteža"},
		{"nula u crtežu, svaka na svojoj strani", 300, 300, 50, 600, true, false, false, "↑ " + sv + " je iznad crteža · ↓ " + deset + " je ispod crteža"},
		{"dvije iznad, jedna ispod", 300, 600, 50, 620, false, false, false, "↑ " + mjesec + " i " + sv + " su iznad crteža · ↓ " + deset + " je ispod crteža"},
		{"samo nula ispod", 450, 50, 470, 480, false, true, true, "↓ " + mjesec + " je ispod crteža"},
		{"sve u crtežu", 100, 110, 120, 130, true, true, true, ""},
		{"letve bez dugogodišnjih vrijednosti", 450, 50, 0, 0, false, false, false, "↓ " + mjesec + " je ispod crteža"},
	} {
		t.Run(c.ime, func(t *testing.T) {
			a, b := letvaProfila("Gornja letva", 200, 120, c.voda), letvaProfila("Donja letva", 100, 80, c.voda)
			for _, l := range []*LetvaProfila{&a, &b} {
				l.UobicajenoCm, l.DugiMedijanCm, l.SrednjakCm = c.uob, c.dugi, c.srednjak
				l.Pragovi = nil
			}
			p := crtajUzduzni("Dunav", []LetvaProfila{a, b}, nil)
			if p.NulaNapomena() != c.napomena {
				t.Errorf("napomena %q, treba %q", p.NulaNapomena(), c.napomena)
			}
			if p.NulaUSlici != c.nula || (p.DugiPut != "") != c.imaDugi || (p.SrednjakPut != "") != c.sv {
				t.Errorf("nula %v, dugi %q, SV %q", p.NulaUSlici, p.DugiPut, p.SrednjakPut)
			}
			if !c.nula && p.UsceY != p.Vrh+18 {
				t.Errorf("znak ušća na %.1f, a nule nema", p.UsceY)
			}
		})
	}
}

// Nula daleko od vala ipak je u crtežu kad ga pragovi rastegnu preko nje. Tada
// se crta, a u kutu ne piše da je izvan crteža.
func TestUzduzniNulaIzmeduValaIPraga(t *testing.T) {
	a, b := letvaProfila("Gornja letva", 200, 120, 100), letvaProfila("Donja letva", 100, 80, 100)
	for _, l := range []*LetvaProfila{&a, &b} {
		l.UobicajenoCm, l.Pragovi = 220, map[string]float64{"prep": 270}
	}
	p := crtajUzduzni("Dunav", []LetvaProfila{a, b}, nil)
	if len(p.Pragovi) != 1 {
		t.Fatalf("pragova na crtežu %d, treba jedan", len(p.Pragovi))
	}
	if !p.NulaUSlici || p.NulaNapomena() != "" || p.NulaY <= p.Vrh || p.NulaY >= p.DnoY() {
		t.Errorf("nula %v na %.1f, crtež od %.1f do %.1f, napomena %q", p.NulaUSlici, p.NulaY, p.Vrh, p.DnoY(), p.NulaNapomena())
	}
}

// Kad referenca na jednoj letvi strši iznad crteža, a na drugoj ispod, piše
// strana na kojoj strši više.
func TestStranaReferencePoLetvama(t *testing.T) {
	r := rasponCrteza{-50, 50}
	for _, c := range []struct {
		odmaci []float64
		strana stranaCrteza
	}{
		{nil, uCrtezu}, {[]float64{-50, 50}, uCrtezu}, {[]float64{0, 51}, iznadCrteza}, {[]float64{-51, 0}, ispodCrteza},
		{[]float64{-60, 90}, iznadCrteza}, {[]float64{-90, 60}, ispodCrteza},
	} {
		if s := r.strana(referenca{letve: c.odmaci}); s != c.strana {
			t.Errorf("%v: strana %d, treba %d", c.odmaci, s, c.strana)
		}
	}
}

// Točka ušća nosi vrijednosti druge rijeke. Natpis kaže gdje je voda na
// letvama; ušće se gleda tek kad na svakoj letvi stane, jer se crta ni tada
// ne povlači.
func TestUzduzniStranaPremaLetvamaNeUscu(t *testing.T) {
	for _, c := range []struct {
		ime             string
		naLetvi, naUscu float64 // srednji vodostaj, cm od nule
		napomena        string
		crta            bool
	}{
		{"letve ispod, ušće više iznad", -140, 200, "↓ srednji vodostaj je ispod crteža", false},
		{"letve iznad, ušće više ispod", 140, -200, "↑ srednji vodostaj je iznad crteža", false},
		{"strši samo ušće", 10, 200, "↑ srednji vodostaj je iznad crteža", false},
		{"stane svuda", 10, -10, "", true},
	} {
		t.Run(c.ime, func(t *testing.T) {
			letve := []LetvaProfila{letvaProfila("Gornja letva", 200, 120, 300), letvaProfila("Donja letva", 100, 80, 300), letvaProfila("ušće", 0, 77, 300)}
			letve[2].Usce = true
			for i := range letve {
				letve[i].Pragovi, letve[i].SrednjakCm = nil, 300+c.naLetvi
			}
			letve[2].SrednjakCm = 300 + c.naUscu
			p := crtajUzduzni("Drava", letve, nil)
			if p.NulaNapomena() != c.napomena || (p.SrednjakPut != "") != c.crta {
				t.Errorf("napomena %q, treba %q; crta %q", p.NulaNapomena(), c.napomena, p.SrednjakPut)
			}
		})
	}
}

// Nula koja upadne tek u rub crteža crta se uz sam vrh ili dno. Natpis tada
// ne smije leći na natpise letvi, a oznaka ušća ostaje odmaknuta od ruba.
func TestUzduzniNulaUzSamRub(t *testing.T) {
	for _, c := range []struct {
		ime        string
		nula, prag float64
		usce       func(p *UzduzniProfil) float64
		natpis     string // odmak natpisa od crte nule
	}{
		{"uz vrh", 258, 246, func(p *UzduzniProfil) float64 { return p.Vrh + 18 }, `dy="14"`},
		{"uz dno", 2, 14, func(p *UzduzniProfil) float64 { return p.DnoY() - 18 }, `dy="-5"`},
		{"dalje od ruba", 100, 246, func(p *UzduzniProfil) float64 { return p.NulaY }, `dy="-5"`},
	} {
		t.Run(c.ime, func(t *testing.T) {
			a, b := letvaProfila("Gornja letva", 200, 120, 100), letvaProfila("Donja letva", 100, 80, 100)
			for _, l := range []*LetvaProfila{&a, &b} {
				l.UobicajenoCm, l.Pragovi = c.nula, map[string]float64{"prep": c.prag}
			}
			p := crtajUzduzni("Drava", []LetvaProfila{a, b}, nil)
			if !p.NulaUSlici || p.NulaY < p.Vrh || p.NulaY > p.DnoY() || p.UsceY != c.usce(p) {
				t.Errorf("nula %v na %.1f, ušće na %.1f, crtež od %.1f do %.1f", p.NulaUSlici, p.NulaY, p.UsceY, p.Vrh, p.DnoY())
			}
			if natpis := fmt.Sprintf(`y="%.1f" %s text-anchor="end">voda zadnjih 30 dana (medijan)`, p.NulaY, c.natpis); !strings.Contains(svgProfila(t, p), natpis) {
				t.Errorf("na crtežu nema natpisa %s", natpis)
			}
		})
	}
}

// Na osi visine uz nulu piše „0”, i kad os počinje malo ispod nje.
func TestOznakeVisineKrozNulu(t *testing.T) {
	y := func(cm float64) float64 { return -cm }
	for _, c := range []struct {
		od, do float64
		zapis  string
	}{
		{-15, 85, "0 20 40 60 80"}, {-85, 15, "-80 -60 -40 -20 0"}, {-45, 55, "-40 -20 0 20 40"}, {0, 100, "0 20 40 60 80 100"},
	} {
		var natpisi []string
		for _, o := range oznakeVisine(c.od, c.do, y) {
			natpisi = append(natpisi, o.Label)
			if v, err := strconv.ParseFloat(o.Label, 64); err != nil || o.Pos != -v {
				t.Errorf("os od %.0f do %.0f: natpis %q stoji na %v", c.od, c.do, o.Label, o.Pos)
			}
		}
		if got := strings.Join(natpisi, " "); got != c.zapis {
			t.Errorf("os od %.0f do %.0f: %q, treba %q", c.od, c.do, got, c.zapis)
		}
	}
}

// Isto vrijedi i za korak s decimalom, kakav ima graf temperature: zbrajanje
// desetinki ne pogodi nulu točno.
func TestPodjeleOsiPogodeNulu(t *testing.T) {
	for _, c := range []struct{ od, do, korak float64 }{{-1, 1, 0.1}, {-1, 1, 0.2}, {-3, 2, 0.5}, {-1, 9, 2}, {-7, 3, 1}} {
		nula := false
		podjele := podjeleOsi(c.od, c.do, c.korak)
		for _, v := range podjele {
			natpis := brojHRf(v, decimalaOsi(c.korak))
			if strings.Trim(natpis, "-0,") == "" {
				nula = nula || v == 0 && !strings.HasPrefix(natpis, "-")
			}
		}
		if zadnja := podjele[len(podjele)-1]; !nula || zadnja > c.do || zadnja+c.korak <= c.do {
			t.Errorf("os od %v do %v po %v: %v", c.od, c.do, c.korak, podjele)
		}
	}
}

// Graf očitanja koristi iste podjele: temperatura oko nule na osi ima „0,0”,
// a nigdje „-0,0”.
func TestGrafOcitanjaKrozNulu(t *testing.T) {
	var niz []models.SpojenaVrijednost
	for i, v := range []float64{-0.4, 0.1, 0.4} {
		niz = append(niz, models.SpojenaVrijednost{Kad: time.Date(2026, 1, 10+i, 7, 0, 0, 0, models.Zagreb), Vrijednost: v})
	}
	var natpisi []string
	for _, o := range crtajNiz(niz, "temperatura", nil, nil).YTicks {
		natpisi = append(natpisi, o.Label)
	}
	if !slices.Contains(natpisi, "0,0") || slices.Contains(natpisi, "-0,0") {
		t.Errorf("na osi piše %q", natpisi)
	}
}

// Kad su letve tako guste da natpis ne stane ni u jedan red, ide u red u
// kojem je susjed dalje; tako se redovi i dalje izmjenjuju.
func TestUzduzniGusteLetveNaizmjence(t *testing.T) {
	var gusto []LetvaProfila
	for k := 0; k < 30; k++ {
		gusto = append(gusto, letvaProfila(fmt.Sprint("l", k), float64(300-k), 90, 50))
	}
	p := crtajUzduzni("Dunav", gusto, nil)
	if len(p.Tocke) != 30 || len(p.XTicks) != 30 {
		t.Fatalf("%d točaka, %d oznaka kilometra", len(p.Tocke), len(p.XTicks))
	}
	for k, tk := range p.Tocke {
		sidro := "middle"
		switch k {
		case 0:
			sidro = "start"
		case 29:
			sidro = "end"
		}
		if tk.Dolje != (k%2 == 1) || tk.Sidro != sidro || p.XTicks[k].Anchor != sidro {
			t.Errorf("letva %d: dolje=%v, sidro %q", k, tk.Dolje, tk.Sidro)
		}
	}
}

// Ušća preblizu jedno drugome dijele se u dva reda kao i letve, a ono uz rub
// crteža sidri se prema unutra.
func TestUzduzniUscaUDrugomRedu(t *testing.T) {
	letve := []LetvaProfila{letvaProfila("a", 200, 120, 50), letvaProfila("b", 100, 80, 50)}
	p := crtajUzduzni("Drava", letve, []UsceUlaz{
		{Naziv: "treće", Rkm: 148}, {Naziv: "prvo", Rkm: 150}, {Naziv: "drugo", Rkm: 149},
	})
	if len(p.Usca) != 3 {
		t.Fatalf("ušća %+v", p.Usca)
	}
	for i, u := range []struct {
		naziv string
		dolje bool
	}{{"prvo", false}, {"drugo", true}, {"treće", false}} {
		if g := p.Usca[i]; g.Naziv != u.naziv || g.Dolje != u.dolje || g.Sidro != "middle" {
			t.Errorf("ušće %d: %+v", i, g)
		}
	}
	p = crtajUzduzni("Drava", letve, []UsceUlaz{{Naziv: "dolje", Rkm: 100.1}, {Naziv: "gore", Rkm: 199.9}})
	if p.Usca[0].Naziv != "gore" || p.Usca[0].Sidro != "start" || p.Usca[1].Sidro != "end" {
		t.Errorf("ušća uz rub: %+v", p.Usca)
	}
}

// Dulji natpis ušća (sa satom mjerenja) uz rub crteža sidri se prema unutra
// da ne izađe izvan slike, a dva dulja susjedna natpisa idu u različite redove.
func TestUzduzniDuljiNatpisUsca(t *testing.T) {
	letve := []LetvaProfila{letvaProfila("Gornje", 200, 120, 50), letvaProfila("Donje", 100, 80, 50)}
	dugi := "Donji Potočić 120 cm, izmjereno 9. 6. u 23:00"
	p := crtajUzduzni("Bistra", letve, []UsceUlaz{
		{Naziv: "ušće Brzaje", Rkm: 195, Tekst: dugi},
		{Naziv: "ušće Mlaka", Rkm: 155, Tekst: dugi},
		{Naziv: "ušće Jarka", Rkm: 142, Tekst: dugi},
		{Naziv: "ušće Bistrice", Rkm: 105, Tekst: dugi},
	})
	if len(p.Usca) != 4 {
		t.Fatalf("ušća %+v", p.Usca)
	}
	if p.Usca[0].Sidro != "start" {
		t.Errorf("lijevi dulji natpis na x=%.1f ima sidro %q, očekivano start", p.Usca[0].X, p.Usca[0].Sidro)
	}
	if p.Usca[3].Sidro != "end" {
		t.Errorf("desni dulji natpis na x=%.1f ima sidro %q, očekivano end", p.Usca[3].X, p.Usca[3].Sidro)
	}
	if p.Usca[1].Dolje == p.Usca[2].Dolje {
		t.Errorf("dva dulja susjedna natpisa na x=%.1f i x=%.1f u istom su redu (dolje=%v)", p.Usca[1].X, p.Usca[2].X, p.Usca[1].Dolje)
	}
}

// Brane uz rub crteža sidre se prema unutra; brana preblizu prethodnoj ide u
// drugi red samo kad je ondje mjesta.
func TestUzduzniBraneNaRubovimaIUDrugomRedu(t *testing.T) {
	letve := []LetvaProfila{letvaProfila("a", 200, 120, 50), letvaProfila("b", 100, 80, 50)}
	p := crtajUzduzni("Drava", letve, nil,
		BranaUlaz{Naziv: "donja", Rkm: 100}, BranaUlaz{Naziv: "gornja", Rkm: 200},
		BranaUlaz{Naziv: "druga", Rkm: 199}, BranaUlaz{Naziv: "treća", Rkm: 198})
	ocekivano := []BranaProfila{
		{Naziv: "gornja", Sidro: "start"}, {Naziv: "druga", Sidro: "start", Dolje: true},
		{Naziv: "treća", Sidro: "start"}, {Naziv: "donja", Sidro: "end"},
	}
	if len(p.Brane) != len(ocekivano) {
		t.Fatalf("brane %+v", p.Brane)
	}
	for i, o := range ocekivano {
		if g := p.Brane[i]; g.Naziv != o.Naziv || g.Sidro != o.Sidro || g.Dolje != o.Dolje {
			t.Errorf("brana %d: %+v, očekivano %+v", i, g, o)
		}
	}
	if p.Brane[0].X != p.Lijevo || p.Brane[3].X != p.DesnoX() {
		t.Errorf("krajnje brane na %.1f i %.1f", p.Brane[0].X, p.Brane[3].X)
	}
}

// Dvije letve na istom kilometru stoje na sredini crteža, jedna na drugoj.
func TestUzduzniLetveNaIstomKilometru(t *testing.T) {
	p := crtajUzduzni("Drava", []LetvaProfila{
		letvaProfila("a", 100, 120, 50), letvaProfila("b", 100, 119, 60),
	}, nil)
	sredina := p.Lijevo + (float64(p.Width)-p.Lijevo-p.Desno)/2
	if len(p.Tocke) != 2 || p.Tocke[0].X != sredina || p.Tocke[1].X != sredina ||
		p.Tocke[0].Sidro != "start" || p.Tocke[1].Sidro != "end" {
		t.Errorf("točke %+v", p.Tocke)
	}
	if p.Pad != "Drava, a → b: vodno lice jutros pada 0,9 m na 0 km" {
		t.Errorf("pad: %q", p.Pad)
	}
}

// Bez barem dviju pravih letvi s jutrom i nulom profila nema: ni ušće ni
// akumulacija ne broje se kao letva.
func TestUzduzniProfilBezDvijuPravihLetvi(t *testing.T) {
	bezJutra := letvaProfila("b", 100, 80, 50)
	bezJutra.ImaJutro = false
	bezNule := letvaProfila("b", 100, 80, 50)
	bezNule.ImaUobicajeno = false
	usce := letvaProfila("u", 0, 77, 50)
	usce.Usce = true
	akum := letvaProfila("ak", 150, 0, 14000)
	akum.Akumulacija = true
	bezKm := letvaProfila("b", 0, 80, 50)
	for naziv, letve := range map[string][]LetvaProfila{
		"bez letvi":   nil,
		"jedna":       {letvaProfila("a", 200, 120, 50)},
		"bez jutra":   {letvaProfila("a", 200, 120, 50), bezJutra},
		"bez nule":    {letvaProfila("a", 200, 120, 50), bezNule},
		"ušće":        {letvaProfila("a", 200, 120, 50), usce},
		"akumulacija": {letvaProfila("a", 200, 120, 50), akum},
		"bez km":      {letvaProfila("a", 200, 120, 50), bezKm},
	} {
		if p := crtajUzduzni("Drava", letve, nil); p != nil {
			t.Errorf("%s: nacrtan profil s %d točaka", naziv, len(p.Tocke))
		}
	}
}

// Na mirnoj vodi visina crteža drži najmanji raspon oko vala, uz rub od
// desetine: nula stoji točno na sredini plohe.
func TestUzduzniMirnaVodaDrziNajmanjiRaspon(t *testing.T) {
	a, b := letvaProfila("a", 200, 120, 50), letvaProfila("b", 100, 80, 50)
	a.Cm, a.Granice, b.Cm, b.Granice = nil, nil, nil, nil
	p := crtajUzduzni("Drava", []LetvaProfila{a, b}, nil)
	if sredina := p.Vrh + (float64(p.Height)-p.Vrh-p.Dno)/2; p.NulaY != sredina || len(p.Crte) != 0 {
		t.Errorf("nula na %.2f, očekivano %.2f; crta %d", p.NulaY, sredina, len(p.Crte))
	}
}

// Krajnja prava letva traži se od ruba prema sredini; bez ijedne prave
// letve ostaje prva.
func TestUzduzniPravaLetva(t *testing.T) {
	usce := LetvaProfila{Naziv: "ušće", Usce: true}
	akum := LetvaProfila{Naziv: "akumulacija", Akumulacija: true}
	letve := []LetvaProfila{akum, {Naziv: "gornja"}, {Naziv: "donja"}, usce}
	if g, d := pravaLetva(letve, 0), pravaLetva(letve, len(letve)-1); g.Naziv != "gornja" || d.Naziv != "donja" {
		t.Errorf("krajnje prave letve %q i %q", g.Naziv, d.Naziv)
	}
	if l := pravaLetva([]LetvaProfila{akum}, 0); l.Naziv != "akumulacija" {
		t.Errorf("bez prave letve vraćena %q", l.Naziv)
	}
}

// Kad su na kraju ili na početku dva ušća odnosno akumulacije, ili u popisu
// nema nijedne prave letve, traženje krajnje prave letve ide u jednom smjeru
// i završi.
func TestUzduzniPravaLetvaDvaUscaNaKraju(t *testing.T) {
	usce1 := LetvaProfila{Naziv: "ušće sjever", Usce: true}
	usce2 := LetvaProfila{Naziv: "ušće jug", Usce: true}
	akum := LetvaProfila{Naziv: "jezero", Akumulacija: true}
	gornja := LetvaProfila{Naziv: "Gornji Most"}
	donja := LetvaProfila{Naziv: "Donja Luka"}

	provjeri := func(opis string, letve []LetvaProfila, pocetak int, ocekivano string) {
		t.Helper()
		gotovo := make(chan LetvaProfila, 1)
		go func() {
			gotovo <- pravaLetva(letve, pocetak)
		}()
		select {
		case l := <-gotovo:
			if l.Naziv != ocekivano {
				t.Errorf("%s: dobiveno %q, očekivano %q", opis, l.Naziv, ocekivano)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: pravaLetva nije završila u roku", opis)
		}
	}

	dvaDesno := []LetvaProfila{gornja, donja, usce1, usce2}
	provjeri("dva ušća desno (lijevi kraj)", dvaDesno, 0, "Gornji Most")
	provjeri("dva ušća desno (desni kraj)", dvaDesno, len(dvaDesno)-1, "Donja Luka")

	dvaLijevo := []LetvaProfila{akum, usce1, gornja, donja}
	provjeri("akumulacija i ušće lijevo (lijevi kraj)", dvaLijevo, 0, "Gornji Most")
	provjeri("akumulacija i ušće lijevo (desni kraj)", dvaLijevo, len(dvaLijevo)-1, "Donja Luka")

	bezPravih := []LetvaProfila{akum, usce1, usce2}
	provjeri("bez prave letve (lijevi kraj)", bezPravih, 0, "jezero")
	provjeri("bez prave letve (desni kraj)", bezPravih, len(bezPravih)-1, "jezero")
}

// Mirna voda trideset centimetara iznad uobičajene: nula nije u valu, ali je
// bliže od NulaUvijekDo, pa ulazi u visinu crteža i stoji u plohi.
func TestUzduzniNulaBlizuMirneVode(t *testing.T) {
	a, b := letvaProfila("a", 200, 120, 80), letvaProfila("b", 100, 80, 80)
	a.UobicajenoCm, b.UobicajenoCm = 50, 50
	a.Cm, a.Granice, b.Cm, b.Granice = nil, nil, nil, nil
	p := crtajUzduzni("Drava", []LetvaProfila{a, b}, nil)
	// Val 30 cm dobije najmanji raspon 20–40, nula ga produži do 0, a rub
	// od desetine daje −4 do 44.
	nula := p.Vrh + 44.0/48*(float64(p.Height)-p.Vrh-p.Dno)
	if !p.NulaUSlici || math.Abs(p.NulaY-nula) > 1e-9 || p.NulaY < p.Vrh || p.NulaY > p.DnoY() {
		t.Errorf("nula u slici %v, na %.2f, očekivano %.2f (ploha %.1f–%.1f)", p.NulaUSlici, p.NulaY, nula, p.Vrh, p.DnoY())
	}
}

// Kad je val širok, dopust nule raste s njim: pola širine vala od dva metra
// je metar, pa nula 80 cm ispod vala još ulazi u crtež.
func TestUzduzniNulaUzSirokiVal(t *testing.T) {
	a, b := letvaProfila("a", 200, 120, 180), letvaProfila("b", 100, 80, 180)
	for _, l := range []*LetvaProfila{&a, &b} {
		l.UobicajenoCm, l.Cm, l.Granice = 100, map[int]float64{24: 380}, nil
	}
	p := crtajUzduzni("Drava", []LetvaProfila{a, b}, nil)
	if !p.NulaUSlici || p.NulaY < p.Vrh || p.NulaY > p.DnoY() {
		t.Errorf("nula u slici %v, na %.1f (ploha %.1f–%.1f)", p.NulaUSlici, p.NulaY, p.Vrh, p.DnoY())
	}
}

// Pragovi idu redom od najnižeg: kad pripremna ne stane, ne crta se ni
// redovna, iako bi ona stala uz val.
func TestUzduzniPragoviRedomOdNajnizeg(t *testing.T) {
	a, b := letvaProfila("a", 200, 120, 300), letvaProfila("b", 100, 80, 300)
	for _, l := range []*LetvaProfila{&a, &b} {
		l.UobicajenoCm, l.Cm, l.Granice = 100, nil, nil
		l.Pragovi = map[string]float64{"prep": 100, "regular": 310, "emerg": 500}
	}
	if p := crtajUzduzni("Dunav", []LetvaProfila{a, b}, nil); len(p.Pragovi) != 0 {
		t.Errorf("pragovi %+v", p.Pragovi)
	}
}

// Vezano ušće malo ispod zadnje letve produži crtež do sebe, pa u nj uđe i
// brana između letve i ušća; ušće malo dalje od dopusta ne ulazi.
func TestUzduzniUsceProduziCrtezZaBranu(t *testing.T) {
	letve := []LetvaProfila{letvaProfila("a", 200, 120, 50), letvaProfila("b", 100, 80, 50)}
	// Dopust je 15 % od 100 km: do 85. i od 215. kilometra.
	p := crtajUzduzni("Drava", letve, []UsceUlaz{
		{Naziv: "donje ušće", Rkm: 86, Vezano: true}, {Naziv: "gornje ušće", Rkm: 213, Vezano: true},
	}, BranaUlaz{Naziv: "donja brana", Rkm: 95}, BranaUlaz{Naziv: "gornja brana", Rkm: 207},
		BranaUlaz{Naziv: "ispod ušća", Rkm: 85.5}, BranaUlaz{Naziv: "iznad ušća", Rkm: 214})
	if len(p.Usca) != 2 || len(p.Brane) != 2 || p.Brane[0].Naziv != "gornja brana" || p.Brane[1].Naziv != "donja brana" {
		t.Errorf("ušća %+v, brane %+v", p.Usca, p.Brane)
	}
	p = crtajUzduzni("Drava", letve, []UsceUlaz{{Naziv: "daleko", Rkm: 84, Vezano: true}},
		BranaUlaz{Naziv: "brana", Rkm: 95})
	if len(p.Usca) != 0 || len(p.Brane) != 0 {
		t.Errorf("ušća %+v, brane %+v", p.Usca, p.Brane)
	}
}

// zapisCrteza je crtež bez letvi iz kojih je nacrtan: one su ulaz (za
// alate pomoćnika), a sažetak čuva samu sliku, isti kao prije tog polja
func zapisCrteza(p *UzduzniProfil) string {
	c := *p
	c.Letve = nil
	return strings.Replace(fmt.Sprintf("%+v", c), " Letve:[]}", "}", 1)
}

// Kad se natpis ne može izbjeći preklopiti, rub reda ostaje na dužem natpisu,
// pa sljedeći ne padne preko njega.
func TestSmjestiRasponPamtiDuziNatpis(t *testing.T) {
	r := noviRedovi()
	for _, n := range []struct {
		lijevo, desno float64
		dolje         bool
	}{{0, 300, false}, {0, 280, true}, {10, 100, true}, {120, 200, true}, {293, 350, true}} {
		if dolje := r.smjestiRaspon(n.lijevo, n.desno); dolje != n.dolje {
			t.Errorf("natpis %v–%v: drugi red %v, očekivano %v", n.lijevo, n.desno, dolje, n.dolje)
		}
	}
	if r.gore != 300 || r.dolje != 350 {
		t.Errorf("rubovi redova: %v i %v", r.gore, r.dolje)
	}
}
