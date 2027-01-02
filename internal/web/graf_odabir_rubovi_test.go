package web

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad naša prognoza završi prije sljedećih 7 h, a tuđa ima samo kasniji dan, u
// početnom satu nema nijedne točke. Crta se i tada vraća na sat koji piše ispod
// grafa, a ne na najbližu točku.
func TestPocetniSatBezTockeVracaCrtu(t *testing.T) {
	sad := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, sad)
	prog := nizPrognoze(sad.Add(-6*time.Hour), 12)
	prog.Tude = []TudaPrognoza{{Klasa: "hu", Naziv: "mađarska", Izdano: sad.Add(-2 * time.Hour),
		Tocke: []TockaPrognoze{{Kad: time.Date(2026, 12, 27, 7, 0, 0, 0, models.Zagreb), Vrijednost: 360, Dolje: 360, Gore: 360}}}}
	siroki := crtajNizSPrognozom(nizOcitanja(sad, 48), "vodostaj", nil, nil, prog)
	uski := crtajNizUzakSPrognozom(nizOcitanja(sad, 48), "vodostaj", nil, nil, prog)
	if siroki.Odabir.ImaTocku {
		t.Fatalf("proba ne vrijedi: početni sat ima točku: %+v", siroki.Odabir)
	}
	x := mjestoNaGrafu(siroki, sad)
	s := odaberiNaGrafu(t, siroki, uski, []korakOdabira{{Sto: "pointermove", X: x}, {Sto: "pointerleave"}, {Sto: "click", X: x}, {Tipka: "Escape"}})
	if s[1].Tocka[0] != "izmjerena" || s[1].X[0] == s[0].X[0] {
		t.Fatalf("proba ne vrijedi: miš nije odabrao drugi sat: %+v", s[1])
	}
	for _, i := range []int{2, 4} {
		if !reflect.DeepEqual(s[i], s[0]) {
			t.Errorf("poslije koraka %d:\n%+v\nna početku je bilo\n%+v", i, s[i], s[0])
		}
	}
}

// Dug graf ima prorijeđenu crtu, a izmjereno ispod grafa uzima se iz svih
// mjerenja: i u početnom satu i kad se do sata dođe mišem.
func TestIzmjerenoIspodGrafaIzSvihMjerenja(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	ocitanja := nizOcitanja(zadnje, 30*24)
	siroki := crtajNizSPrognozom(ocitanja, "vodostaj", nil, nil, nizPrognoze(zadnje.Add(-32*time.Hour), 24))
	uski := crtajNizUzakSPrognozom(ocitanja, "vodostaj", nil, nil, nizPrognoze(zadnje.Add(-32*time.Hour), 24))
	if len(uski.Points) >= len(ocitanja) {
		t.Fatalf("proba ne vrijedi: crta ima svih %d točaka", len(uski.Points))
	}
	for ime, c := range map[string]*Chart{"široki": siroki, "uski": uski} {
		if c.Odabir.Izmjereno != "292 cm" || !c.Odabir.ImaTocku {
			t.Errorf("%s: u satu %s izmjereno %q", ime, c.Odabir.Sat, c.Odabir.Izmjereno)
		}
	}
	var koraci []korakOdabira
	for h := 100; h < 110; h++ {
		koraci = append(koraci, korakOdabira{Sto: "pointermove", Graf: 1, X: mjestoNaGrafu(uski, zadnje.Add(-time.Duration(h)*time.Hour))})
	}
	for i, s := range odaberiNaGrafu(t, siroki, uski, koraci)[1:] {
		z := zadnje.Add(-time.Duration(100+i) * time.Hour)
		if want := daniTjednaPuno[z.Weekday()] + " " + danISatNaGrafu(z); s.Sat != want || s.Izmjereno == "" {
			t.Errorf("miš na satu %q: piše %q, izmjereno %q", want, s.Sat, s.Izmjereno)
		}
	}
}

// Uz odabir sata na stranicu idu sva mjerenja, a predugačak niz i graf bez
// odabira nose samo točke s prorijeđene crte.
func TestTockeZaPokazivacImajuGranicu(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	prog := nizPrognoze(zadnje, 48)
	for ime, k := range map[string]struct {
		sati int
		prog *PrognozaNiza
		sve  bool
	}{
		"30 dana s prognozom":  {30 * 24, prog, true},
		"dulje od granice":     {najviseZaOdabir, prog, false},
		"30 dana bez prognoze": {30 * 24, nil, false},
	} {
		c := crtajNizUzakSPrognozom(nizOcitanja(zadnje, k.sati), "vodostaj", nil, nil, k.prog)
		zeli := len(c.Points)
		if zeli > k.sati {
			t.Fatalf("%s: proba ne vrijedi, crta nije prorijeđena", ime)
		}
		if k.sve {
			zeli = k.sati + 1
		}
		if n := strings.Count(c.Tocke, "[") - 1; n != zeli {
			t.Errorf("%s: %d točaka, treba %d", ime, n, zeli)
		}
	}
}

// Graf s prognozom prima fokus i u imenu kaže što rade tipke. Strelica zadrži
// susjedni sat, a na kraju grafa ostaje gdje je.
func TestStreliceBirajuSat(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	stranica := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo", Chart: siroki, ChartUzak: uski})
	if n := strings.Count(stranica, `Strelice lijevo i desno mijenjaju odabrani sat, a Esc vraća početni." tabindex="0">`); n != 2 {
		t.Errorf("grafova koji primaju fokus: %d, trebaju 2", n)
	}
	if _, css := citajStil(t); !strings.Contains(css, ".graf-s-prognozom .graf-niza svg:focus-visible") {
		t.Error("fokus na grafu se ne vidi")
	}
	const pocetni = "subota 26. 12. u 7 h"
	kraj := mjestoNaGrafu(uski, zadnje.Add(200*time.Hour))
	koraci := []struct {
		k    korakOdabira
		zeli string
	}{
		{korakOdabira{Tipka: "ArrowRight"}, "subota 26. 12. u 8 h"},
		{korakOdabira{Sto: "pointerleave"}, "subota 26. 12. u 8 h"},
		{korakOdabira{Tipka: "ArrowLeft", Graf: 1}, pocetni},
		{korakOdabira{Tipka: "ArrowLeft", Graf: 1}, "subota 26. 12. u 6 h"},
		{korakOdabira{Tipka: "ArrowLeft", Ctrl: true}, "subota 26. 12. u 6 h"},
		{korakOdabira{Tipka: "Enter"}, "subota 26. 12. u 6 h"},
		{korakOdabira{Tipka: "ArrowLeft", Izvan: true}, "subota 26. 12. u 6 h"},
		{korakOdabira{Tipka: "Escape"}, pocetni},
		{korakOdabira{Sto: "click", X: kraj, Graf: 1}, "srijeda 30. 12. u 3 h"},
		{korakOdabira{Tipka: "ArrowRight", Graf: 1}, "srijeda 30. 12. u 3 h"},
		{korakOdabira{Tipka: "Escape", Izvan: true}, pocetni},
	}
	var k []korakOdabira
	for _, x := range koraci {
		k = append(k, x.k)
	}
	for i, s := range odaberiNaGrafu(t, siroki, uski, k)[1:] {
		if s.Sat != koraci[i].zeli {
			t.Errorf("korak %d (%+v): %q, treba %q", i, koraci[i].k, s.Sat, koraci[i].zeli)
		}
	}
}

// Graf bez odabira sata nema što birati, pa se na njemu tipka Tab ne zadržava.
func TestGrafBezOdabiraNePrimaFokus(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	stranica := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo",
		Chart: crtajNiz(nizOcitanja(zadnje, 48), "vodostaj", nil, nil)})
	if svg := dioTeksta(stranica, "<svg viewBox=", ">"); !strings.Contains(svg, "aria-label=") || strings.Contains(svg, "tabindex") || strings.Contains(svg, "Strelice") {
		t.Errorf("graf bez prognoze: %s", svg)
	}
}

// Prst koji povlačenjem prijeđe rub grafa zadrži zadnji sat. Miš ne zadrži ni
// kad je pri tome pritisnut, a ni prst kojem je preglednik pomaknuo stranicu.
func TestPrstPrekoRubaZadrziSat(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	x := mjestoNaGrafu(uski, zadnje.Add(40*time.Hour))
	const pocetni, sljedeci = "subota 26. 12. u 7 h", "nedjelja 27. 12. u 7 h"
	for ime, k := range map[string]struct {
		prst bool
		kraj []string
		zeli string
	}{
		"prst preko ruba":    {true, []string{"pointerleave"}, sljedeci},
		"miš preko ruba":     {false, []string{"pointerleave"}, pocetni},
		"pomicanje stranice": {true, []string{"pointercancel", "pointerleave"}, pocetni},
	} {
		koraci := []korakOdabira{{Sto: "pointerdown", X: x - 50}, {Sto: "pointermove", X: x}}
		for _, sto := range k.kraj {
			koraci = append(koraci, korakOdabira{Sto: sto})
		}
		for i := range koraci {
			koraci[i].Graf, koraci[i].Prst = 1, k.prst
		}
		s := odaberiNaGrafu(t, siroki, uski, koraci)
		if s[2].Sat != sljedeci || s[len(s)-1].Sat != k.zeli {
			t.Errorf("%s: %q pa %q, treba %q pa %q", ime, s[2].Sat, s[len(s)-1].Sat, sljedeci, k.zeli)
		}
	}
}

// Jedna jedina točka, tuđe ili naše prognoze, može se odabrati.
func TestOdabirKadPrognozaImaJednuTocku(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	tuda := nizPrognoze(zadnje, 48)
	tuda.Tude = []TudaPrognoza{{Klasa: "hu", Naziv: "mađarska", Izdano: zadnje.Add(-2 * time.Hour),
		Tocke: []TockaPrognoze{{Kad: zadnje.Add(16 * time.Hour), Vrijednost: 340, Dolje: 340, Gore: 340}}}}
	nasa := &PrognozaNiza{Izdano: zadnje.Add(-48 * time.Hour), Udio: 70, Tocke: []TockaPrognoze{
		{Kad: zadnje.Add(-48 * time.Hour), Vrijednost: 200, Dolje: 190, Gore: 210}, // prije početka grafa
		{Kad: zadnje.Add(time.Hour), Vrijednost: 310, Dolje: 300, Gore: 320}}}
	for ime, k := range map[string]struct {
		prog *PrognozaNiza
		kad  time.Time
		i    int
		zeli string
	}{
		"tuđa": {tuda, zadnje.Add(16 * time.Hour), 1, "340 cm"},
		"naša": {nasa, zadnje.Add(time.Hour), 0, "310 cm"},
	} {
		siroki := crtajNizSPrognozom(nizOcitanja(zadnje, 24), "vodostaj", nil, nil, k.prog)
		uski := crtajNizUzakSPrognozom(nizOcitanja(zadnje, 24), "vodostaj", nil, nil, k.prog)
		s := odaberiNaGrafu(t, siroki, uski, []korakOdabira{{Sto: "click", X: mjestoNaGrafu(siroki, k.kad)}})[1]
		if got := s.Prognoze[k.i][0]; got != k.zeli {
			t.Errorf("%s: piše %q, treba %q", ime, got, k.zeli)
		}
	}
}

// Na grafu koji gumb „Prikaži graf” dohvati naknadno odabir radi isto.
func TestOdabirNaNaknadnoUcitanomGrafu(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	const proba = slozenOdabir + `
const prostor = Object.assign(element(), {querySelectorAll: (s) => s === '.graf-s-prognozom' ? [okvir] : []});
const gumb = Object.assign(element(), {dataset: {grafUrl: '/graf'}, getAttribute: () => 'graf-0-0'});
poId['graf-0-0'] = prostor;
popisi['.prog-graf-gumb'] = [gumb];
globalThis.fetch = () => Promise.resolve({ok: true, text: () => Promise.resolve('')});
globalThis.DOMParser = class { parseFromString() { return {body: {querySelector: () => element()}}; } };
pokreni.forEach((f) => f());
gumb.javi('click', {preventDefault() {}});
setTimeout(izvediKorake, 0);
`
	nas := 0
	var s []stanjeOdabira
	izvediSkriptuGrafa(t, ulazOdabira(siroki, uski, []korakOdabira{{Sto: "click", X: mjestoNaGrafu(siroki, zadnje.Add(2*time.Hour))}, {Gumb: &nas}}), proba, &s)
	if s[1].Sat != "petak 25. 12. u 17 h" || s[2].Klase != "bez-nasa" {
		t.Errorf("naknadno učitani graf: %+v", s)
	}
}

// Graf koji više nije na stranici ne sluša tipke.
func TestZamijenjeniGrafNeSlusaTipke(t *testing.T) {
	_, siroki, uski := grafOdabira(t)
	const proba = slozenOdabir + `
popisi['.graf-s-prognozom'] = [okvir];
pokreni.forEach((f) => f());
const broj = () => { naTipku.forEach((f) => f({key: 'a'})); return naTipku.length; };
const naStranici = broj();
okvir.isConnected = false;
console.log(JSON.stringify([naStranici, broj()]));
`
	var n []int
	izvediSkriptuGrafa(t, ulazOdabira(siroki, uski, nil), proba, &n)
	if !reflect.DeepEqual(n, []int{1, 0}) {
		t.Errorf("slušača prije i poslije zamjene: %v", n)
	}
}
