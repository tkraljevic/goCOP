package web

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// slozenOdabir slaže ono što skripta nađe na stranici (oba oblika grafa i redak
// ispod njih s početnim stanjem iz Chart.Odabir). izvediKorake redom izvodi korake: miš na x,
// odlazak, klik, povlačenje prstom, tipka i dodir na gumb. Tipka stiže grafu pa
// dokumentu, kao u pregledniku kad je fokus na grafu, a samo dokumentu kad nije.
// Poslije svakog koraka bilježi što piše u retku i gdje stoje oznake.
const slozenOdabir = `
const sKlasama = (e) => { const k = new Set(); e.klase = k; e.classList = {toggle: (n, ima) => ima ? k.add(n) : k.delete(n), contains: (n) => k.has(n)}; return e; };
const svgovi = ulaz.grafovi.map((g) => {
  const vodilja = element(), tocka = sKlasama(element());
  vodilja.setAttribute('x1', g.x);
  tocka.setAttribute('cx', g.x);
  tocka.setAttribute('cy', g.y);
  if (!g.imaTocku) tocka.setAttribute('hidden', '');
  tocka.classList.toggle('izmjerena', !!ulaz.izmjereno);
  const svg = Object.assign(element({'.odabrani-sat': vodilja, '.odabrana-tocka': tocka}),
    {viewBox: {baseVal: {width: g.sirina, height: 400}}, getBoundingClientRect: () => ({left: 0, width: g.sirina}), vodilja, tocka});
  svg.box = Object.assign(element({svg}), {dataset: {tocke: g.tocke, prognoza: g.prognoza, tude: g.tude, ploha: g.ploha}});
  return svg;
});
const sat = element(), cm = element(), izmjereno = element({strong: cm});
sat.textContent = ulaz.sat; cm.textContent = ulaz.izmjereno; izmjereno.hidden = !ulaz.izmjereno;
const gumbi = ulaz.prognoze.map((p) => {
  const c = element(), uz = element();
  c.textContent = p.Vrijednost; uz.textContent = p.Uz;
  const g = Object.assign(element({'[data-cm]': c, '[data-uz]': uz}), {dataset: {niz: p.Klasa}, c, uz});
  g.setAttribute('aria-pressed', 'true');
  return g;
});
const redak = Object.assign(element({'[data-sat]': sat, '[data-izmjereno]': izmjereno}), {dataset: {vrijednosti: ulaz.vrijednosti}, querySelectorAll: () => gumbi});
const okvir = sKlasama(Object.assign(element({'.graf-odabir': redak}), {isConnected: true, querySelectorAll: () => svgovi.map((s) => s.box)}));
const izvediKorake = () => console.log(JSON.stringify([null].concat(ulaz.koraci).map((k) => {
  if (k) {
    const s = svgovi[k.graf || 0], ev = {clientX: k.x, pointerType: k.prst ? 'touch' : 'mouse', key: k.tipka, ctrlKey: !!k.ctrl, preventDefault() {}};
    if (k.tipka) {
      if (!k.izvan) s.javi('keydown', ev);
      naTipku.forEach((f) => f(ev));
    } else if (k.gumb !== undefined) gumbi[k.gumb].javi('click');
    else s.javi(k.sto, ev);
  }
  return {sat: sat.textContent, izmjereno: izmjereno.hidden ? '' : cm.textContent, prognoze: gumbi.map((g) => [g.c.textContent, g.uz.textContent]),
    x: svgovi.map((s) => +s.vodilja.getAttribute('x1')), tocka: svgovi.map((s) => s.tocka.getAttribute('hidden') === undefined ? (s.tocka.klase.has('izmjerena') ? 'izmjerena' : 'nasa') : ''),
    pritisnuti: gumbi.map((g) => g.getAttribute('aria-pressed') === 'true'), klase: [...okvir.klase].join(' ')};
})));
`

// probaOdabira izvodi korake na grafu koji je na stranici od početka.
const probaOdabira = slozenOdabir + `
popisi['.graf-s-prognozom'] = [okvir];
pokreni.forEach((f) => f());
izvediKorake();
`

// korakOdabira je jedan korak probe: sto je događaj na grafu (graf 0 je široki,
// 1 uski) na mjestu x; inače tipka (izvan: dok fokus nije na grafu) ili redni
// broj gumba.
type korakOdabira struct {
	Sto   string  `json:"sto,omitempty"`
	X     float64 `json:"x"`
	Graf  int     `json:"graf"`
	Prst  bool    `json:"prst"`
	Tipka string  `json:"tipka,omitempty"`
	Ctrl  bool    `json:"ctrl"`
	Izvan bool    `json:"izvan"`
	Gumb  *int    `json:"gumb,omitempty"`
}

// stanjeOdabira je ono što se vidi poslije koraka.
type stanjeOdabira struct {
	Sat, Izmjereno string
	Prognoze       [][2]string
	X              []float64
	Tocka          []string
	Pritisnuti     []bool
	Klase          string
}

// odaberiNaGrafu izvodi korake nad širokim i uskim oblikom istog grafa i vraća
// stanje prije prvog koraka i poslije svakog.
func odaberiNaGrafu(t *testing.T, siroki, uski *Chart, koraci []korakOdabira) []stanjeOdabira {
	t.Helper()
	var out []stanjeOdabira
	izvediSkriptuGrafa(t, ulazOdabira(siroki, uski, koraci), probaOdabira, &out)
	return out
}

// ulazOdabira je ono što proba zna o grafu: što je poslužitelj nacrtao i ispisao.
func ulazOdabira(siroki, uski *Chart, koraci []korakOdabira) any {
	type graf struct {
		Sirina   int     `json:"sirina"`
		X        float64 `json:"x"`
		Y        float64 `json:"y"`
		ImaTocku bool    `json:"imaTocku"`
		Tocke    string  `json:"tocke"`
		Prognoza string  `json:"prognoza"`
		Tude     string  `json:"tude"`
		Ploha    string  `json:"ploha"`
	}
	ulaz := struct {
		Grafovi     []graf            `json:"grafovi"`
		Sat         string            `json:"sat"`
		Izmjereno   string            `json:"izmjereno"`
		Prognoze    []PrognozaOdabira `json:"prognoze"`
		Vrijednosti string            `json:"vrijednosti"`
		Koraci      []korakOdabira    `json:"koraci"`
	}{Sat: siroki.Odabir.Sat, Izmjereno: siroki.Odabir.Izmjereno, Prognoze: siroki.Odabir.Prognoze,
		Vrijednosti: siroki.Odabir.Vrijednosti, Koraci: koraci}
	for _, c := range []*Chart{siroki, uski} {
		ulaz.Grafovi = append(ulaz.Grafovi, graf{c.Width, math.Round(c.Odabir.X*10) / 10, math.Round(c.Odabir.Y*10) / 10, c.Odabir.ImaTocku, c.Tocke, c.PrognozaTocke, c.Odabir.SamoTude,
			fmt.Sprintf("%.1f %.1f", c.LijevoX(), c.DesnoX())})
	}
	return ulaz
}

// grafOdabira je izmišljena letva sa sedam dana očitanja do 15 h i prognozom od
// 3 h istog dana, uz mađarsku i srpsku u 7 h.
func grafOdabira(t *testing.T) (zadnje time.Time, siroki, uski *Chart) {
	t.Helper()
	zadnje = time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	prog := saTudima(nizPrognoze(zadnje.Add(-12*time.Hour), 120), -12, 20)
	return zadnje, crtajNizSPrognozom(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, prog),
		crtajNizUzakSPrognozom(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, prog)
}

// Kad ništa nije odabrano, redak pokazuje sljedećih 7 h: našu s rasponom, a
// tuđe bez njega. Skripta za isti sat izračuna isto što je ispisao poslužitelj.
func TestRedakPocinjeSaSljedecih7h(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	o := siroki.Odabir
	zeli := []PrognozaOdabira{
		{"nasa", "naša", "izdana 25. 12. u 3 h", "356 cm", "314 do 398 cm"},
		{"hu", "mađarska", "izdana 24. 12. u 7 h", "344 cm", ""},
		{"rs", "srpska", "izdana 24. 12.", "376 cm", ""},
	}
	if o.Sat != "subota 26. 12. u 7 h" || o.Izmjereno != "" || !o.ImaTocku || !reflect.DeepEqual(o.Prognoze, zeli) {
		t.Fatalf("početni redak: %+v", o)
	}
	sedam := mjestoNaGrafu(siroki, zadnje.Add(16*time.Hour))
	stanja := odaberiNaGrafu(t, siroki, uski, []korakOdabira{{Sto: "pointermove", X: sedam}})
	if a, b := stanja[0], stanja[1]; a.Sat != b.Sat || !reflect.DeepEqual(a.Prognoze, b.Prognoze) || b.Sat != o.Sat || b.Izmjereno != "" {
		t.Errorf("skripta za isti sat piše drugo:\n%+v\n%+v", a, b)
	}
}

// Iznad svakog sata piše isto što bi napisao poslužitelj: dok ima izmjerenog,
// izmjerena vrijednost, a tuđe prognoze vrijednost istog dana u 7 h ili „nema”.
func TestRedakZaSvakiSat(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	prog := saTudima(nizPrognoze(zadnje.Add(-12*time.Hour), 120), -12, 20)
	nizovi := map[string]vrijednostiDana{"nasa": vrijednostiPoDanu(prog.Tocke), "hu": vrijednostiPoDanu(prog.Tude[0].Tocke), "rs": vrijednostiPoDanu(prog.Tude[1].Tocke)}
	for i, c := range []*Chart{siroki, uski} {
		var koraci []korakOdabira
		var sati []time.Time
		for s := -30; s <= 100; s++ {
			sati = append(sati, zadnje.Add(time.Duration(s)*time.Hour))
			koraci = append(koraci, korakOdabira{Sto: "pointermove", X: mjestoNaGrafu(c, sati[len(sati)-1]), Graf: i})
		}
		for j, st := range odaberiNaGrafu(t, siroki, uski, koraci)[1:] {
			z := sati[j].In(models.Zagreb)
			if want := daniTjednaPuno[z.Weekday()] + " " + danISatNaGrafu(z); st.Sat != want {
				t.Fatalf("graf %d: piše %q, treba %q", i, st.Sat, want)
			}
			izmjereno := ""
			if !z.After(zadnje) {
				izmjereno = fmt.Sprintf("%.0f cm", 300-zadnje.Sub(z).Hours())
			}
			if st.Izmjereno != izmjereno {
				t.Errorf("graf %d, %s: izmjereno %q, treba %q", i, st.Sat, st.Izmjereno, izmjereno)
			}
			for k, klasa := range []string{"nasa", "hu", "rs"} {
				v, uz := nizovi[klasa].u(z.Format(danUKljucu), z.Format(satUKljucu), klasa)
				if st.Prognoze[k] != [2]string{v, uz} {
					t.Errorf("graf %d, %s, %s: %q, a poslužitelj piše %q", i, st.Sat, klasa, st.Prognoze[k], [2]string{v, uz})
				}
			}
		}
	}
}

// Klik, dodir i povlačenje prstom zadrže sat kad miš ode s grafa, na oba oblika.
// Isti sat odabran još jednom i tipka Esc vraćaju sljedećih 7 h.
func TestOdabraniSatOstajeIVracaSe(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	prosli, buduci := zadnje.Add(-20*time.Hour), zadnje.Add(40*time.Hour)
	const pocetni, sProslim, sBuducim = "subota 26. 12. u 7 h", "četvrtak 24. 12. u 19 h", "nedjelja 27. 12. u 7 h"
	xS, xU := mjestoNaGrafu(siroki, prosli), mjestoNaGrafu(uski, buduci)
	koraci := []struct {
		k    korakOdabira
		zeli string
	}{
		{korakOdabira{Sto: "pointermove", X: xS}, sProslim},
		{korakOdabira{Sto: "pointerleave"}, pocetni},
		{korakOdabira{Sto: "click", X: xS}, sProslim},
		{korakOdabira{Sto: "pointerleave"}, sProslim},
		{korakOdabira{Sto: "click", X: xS}, pocetni},
		{korakOdabira{Sto: "pointerdown", X: xU - 60, Graf: 1, Prst: true}, pocetni},
		{korakOdabira{Sto: "pointermove", X: xU, Graf: 1, Prst: true}, sBuducim},
		{korakOdabira{Sto: "pointerup", X: xU, Graf: 1, Prst: true}, sBuducim},
		{korakOdabira{Sto: "pointerleave", Graf: 1, Prst: true}, sBuducim},
		{korakOdabira{Tipka: "Escape"}, pocetni},
		{korakOdabira{Sto: "click", X: xS}, sProslim},
		{korakOdabira{Tipka: "Escape", Izvan: true}, pocetni},
	}
	var k []korakOdabira
	for _, x := range koraci {
		k = append(k, x.k)
	}
	stanja := odaberiNaGrafu(t, siroki, uski, k)
	for i, x := range koraci {
		if got := stanja[i+1].Sat; got != x.zeli {
			t.Errorf("korak %d (%+v): %q, treba %q", i, x.k, got, x.zeli)
		}
	}
	if s := stanja[1]; s.Izmjereno != "280 cm" || s.Tocka[0] != "izmjerena" || s.Tocka[1] != "izmjerena" || s.X[1] == stanja[0].X[1] {
		t.Errorf("prošli sat: %+v", s)
	}
	if s := stanja[len(stanja)-1]; !reflect.DeepEqual(s.X, stanja[0].X) || s.Tocka[0] != "nasa" {
		t.Errorf("Esc ne vraća oznake: %+v, bilo je %+v", s, stanja[0])
	}
}

// Dodir na naziv skriva crtu na oba oblika, a drugi je vraća.
func TestGumbSkrivaIVracaCrtu(t *testing.T) {
	_, siroki, uski := grafOdabira(t)
	nas, srpski := 0, 2
	st := odaberiNaGrafu(t, siroki, uski, []korakOdabira{{Gumb: &srpski}, {Gumb: &nas}, {Gumb: &srpski}})
	for i, zeli := range []struct {
		klase string
		nasa  bool
		rs    bool
	}{{"", true, true}, {"bez-rs", true, false}, {"bez-rs bez-nasa", false, false}, {"bez-nasa", false, true}} {
		if s := st[i]; s.Klase != zeli.klase || s.Pritisnuti[0] != zeli.nasa || s.Pritisnuti[2] != zeli.rs || !s.Pritisnuti[1] {
			t.Errorf("poslije %d dodira: %+v", i, s)
		}
	}
	_, css := citajStil(t)
	for _, x := range []string{".bez-nasa .prognoza-crta", ".bez-nasa .prognoza-pojas", ".bez-hu .tuda-hu", ".bez-rs .tuda-rs"} {
		if !strings.Contains(css, x) {
			t.Errorf("stil ne skriva %s", x)
		}
	}
}

// Redak na stranici: gumb za svaku prognozu s nazivom, izdanjem i vrijednošću;
// letva bez tuđih prognoza nema ni njihov gumb ni rečenicu o njima.
func TestRedakNaStranici(t *testing.T) {
	zadnje, siroki, uski := grafOdabira(t)
	stranica := func(c, u *Chart) string {
		html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo", Chart: c, ChartUzak: u})
		return strings.Join(strings.Fields(html), " ")
	}
	html := stranica(siroki, uski)
	for _, want := range []string{`<span data-sat>subota 26. 12. u 7 h</span>`, `data-niz="nasa" aria-pressed="true"`, `data-niz="hu" aria-pressed="true"`, `data-niz="rs" aria-pressed="true"`,
		`<span>mađarska</span><small>izdana 24. 12. u 7 h</small>`, `<strong data-cm>356 cm</strong><small data-uz>314 do 398 cm</small>`,
		"Dodir na naziv skriva crtu.", "Mađarska i srpska prognoza služe za usporedbu i ne ulaze u našu."} {
		if !strings.Contains(html, want) {
			t.Errorf("na stranici nema %q", want)
		}
	}
	if n := strings.Count(html, `class="graf-odabir"`); n != 1 {
		t.Errorf("redaka ispod grafa: %d", n)
	}
	bez := nizPrognoze(zadnje, 72)
	html = stranica(crtajNizSPrognozom(nizOcitanja(zadnje, 48), "vodostaj", nil, nil, bez), nil)
	if !strings.Contains(html, "Dodir na naziv skriva crtu.</span></p>") || strings.Count(html, `class="graf-prognoza"`) != 1 || strings.Contains(html, "za usporedbu") {
		t.Error("letva bez tuđih prognoza ima njihov gumb ili rečenicu")
	}
	if got := zaUsporedbu([]string{"srpska"}); got != "Srpska prognoza služi za usporedbu i ne ulazi u našu." {
		t.Errorf("rečenica za jednu službu: %q", got)
	}
}

// Prognoza koja ne seže do sljedećih 7 h počinje svojim zadnjim satom; ako je i
// on prošao, uz njega piše izmjereno.
func TestRedakKadPrognozaNeSeze(t *testing.T) {
	sad := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, sad)
	c := crtajNizSPrognozom(nizOcitanja(sad, 48), "vodostaj", nil, nil, nizPrognoze(sad.Add(-6*time.Hour), 12))
	if o := c.Odabir; o.Sat != "petak 25. 12. u 21 h" || o.Prognoze[0].Vrijednost != "324 cm" || o.Izmjereno != "" {
		t.Errorf("zadnji sat prognoze: %+v", o)
	}
	c = crtajNizSPrognozom(nizOcitanja(sad, 48), "vodostaj", nil, nil, nizPrognoze(sad.Add(-30*time.Hour), 24))
	if o := c.Odabir; o.Sat != "petak 25. 12. u 9 h" || o.Izmjereno != "294 cm" || !o.ImaTocku {
		t.Errorf("prognoza koja je prošla: %+v", o)
	}
}

// Sat koji ima samo tuđa prognoza može se odabrati: naša tada piše „nema”, a na
// grafu stoji samo okomita crta.
func TestOdabirSataKojiImaSamoTudaPrognoza(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	prog := nizPrognoze(izdano, 48)
	dalje := time.Date(2026, 12, 29, 7, 0, 0, 0, models.Zagreb)
	prog.Tude = []TudaPrognoza{{Klasa: "hu", Naziv: "mađarska", Izdano: izdano, Tocke: []TockaPrognoze{{Kad: dalje, Vrijednost: 410, Dolje: 410, Gore: 410}}}}
	c := crtajNizSPrognozom(nizOcitanja(izdano, 48), "vodostaj", nil, nil, prog)
	u := crtajNizUzakSPrognozom(nizOcitanja(izdano, 48), "vodostaj", nil, nil, prog)
	if dalje.After(c.To) {
		t.Fatalf("os ne seže do tuđe vrijednosti: %v", c.To)
	}
	s := odaberiNaGrafu(t, c, u, []korakOdabira{{Sto: "pointermove", X: mjestoNaGrafu(c, dalje)}})[1]
	if s.Sat != "utorak 29. 12. u 7 h" || s.Izmjereno != "" || s.Tocka[0] != "" ||
		!reflect.DeepEqual(s.Prognoze, [][2]string{{"nema", ""}, {"410 cm", ""}}) {
		t.Errorf("sat samo tuđe prognoze: %+v", s)
	}
}

// Vrijednost se ne računa između sati: uzima se najbliža istog dana, uz sat na
// koji se odnosi.
func TestVrijednostPrognozeUOdabranomSatu(t *testing.T) {
	v := vrijednostiDana{"5.1.2027.": {{"06:50", "118 cm", "110 do 126 cm"}, {"19:00", "121 cm", ""}}}
	for _, x := range []struct{ dan, sat, klasa, vrijednost, uz string }{
		{"5.1.2027.", "06:50", "hu", "118 cm", "110 do 126 cm"},
		{"5.1.2027.", "07:00", "nasa", "118 cm", "u 6:50, 110 do 126 cm"},
		{"5.1.2027.", "15:00", "hu", "121 cm", "u 19 h"},
		{"5.1.2027.", "15:00", "nasa", "nema", ""},
		{"6.1.2027.", "07:00", "hu", "nema", ""},
	} {
		if a, b := v.u(x.dan, x.sat, x.klasa); a != x.vrijednost || b != x.uz {
			t.Errorf("%s %s %s: %q %q", x.dan, x.sat, x.klasa, a, b)
		}
	}
	if got := minuteDana("nije sat"); got != 0 {
		t.Errorf("neispravan sat: %d", got)
	}
}
