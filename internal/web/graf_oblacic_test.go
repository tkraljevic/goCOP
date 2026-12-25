package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	webassets "gocop/web"
)

// najmanjiDOM je onoliko preglednika koliko skripta grafa treba: elementi s
// atributima i slušačima, i dokument koji joj da elemente iz popisa.
const najmanjiDOM = `
const popisi = {};
const poId = {};
function element(dijelovi) {
  const slusaci = {}, atributi = {};
  return {dataset: {}, style: {}, hidden: true, innerHTML: '', textContent: '', offsetWidth: 90, offsetHeight: 60, atributi,
    classList: {toggle() {}}, setAttribute: (k, v) => { atributi[k] = String(v); }, getAttribute: (k) => atributi[k], removeAttribute: (k) => { delete atributi[k]; },
    querySelector: (s) => (dijelovi || {})[s] || null, querySelectorAll: () => [], replaceChildren(d) { this.dijete = d; },
    addEventListener: (tip, f) => (slusaci[tip] = slusaci[tip] || []).push(f),
    javi: (tip, ev) => (slusaci[tip] || []).forEach((f) => f(ev || {}))};
}
let pokreni = [];
globalThis.window = {addEventListener() {}};
globalThis.document = {querySelectorAll: (s) => popisi[s] || [], getElementById: (id) => poId[id] || null, adoptNode: (n) => n,
  addEventListener: (tip, f) => pokreni.push(f)};
`

// izvediSkriptuGrafa izvodi u Nodeu dio app.js koji vodi graf (pokazivač i gumb
// „Prikaži graf”) i kod probe iza njega, pa pročita JSON koji proba ispiše.
// Bez Nodea test se preskače.
func izvediSkriptuGrafa(t *testing.T, ulaz any, proba string, izlaz any) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta grafa se ne izvodi")
	}
	js, err := webassets.Files.ReadFile("static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	_, graf, ok := strings.Cut(string(js), "// Pokazivač na grafu niza:")
	graf, _, kraj := strings.Cut(graf, "\n})();\n")
	if !ok || !kraj {
		t.Fatal("u app.js nema skripte grafa")
	}
	podaci, err := json.Marshal(ulaz)
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "graf.js")
	kod := najmanjiDOM + "const ulaz = " + string(podaci) + ";\n//" + graf + "\n})();\n" + proba
	if err := os.WriteFile(put, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	ispis, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, ispis)
	}
	if err := json.Unmarshal(ispis, izlaz); err != nil {
		t.Fatalf("ispis probe: %v\n%s", err, ispis)
	}
}

// probaOblacica prelazi mišem preko svakog mjesta iz ulaz.x i ispisuje što
// piše u oblačiću.
const probaOblacica = `
const svg = Object.assign(element(), {viewBox: {baseVal: {width: ulaz.sirina, height: 400}}, getBoundingClientRect: () => ({left: 0, width: ulaz.sirina})});
const oblacic = element();
const box = Object.assign(element({svg, '.graf-oblacic': oblacic, '.pokazivac': element({'.vodilja': element(), '.biljeg': element()})}),
  {dataset: {tocke: ulaz.tocke, prognoza: ulaz.prognoza}});
popisi['.graf-niza'] = [box];
pokreni.forEach((f) => f());
console.log(JSON.stringify(ulaz.x.map((x) => { svg.javi('mousemove', {clientX: x}); return oblacic.innerHTML; })));
`

// oblaciciGrafa vraća tekst oblačića za svako vrijeme iz kad.
func oblaciciGrafa(t *testing.T, c *Chart, kad []time.Time) []string {
	t.Helper()
	ulaz := struct {
		Sirina   int       `json:"sirina"`
		Tocke    string    `json:"tocke"`
		Prognoza string    `json:"prognoza"`
		X        []float64 `json:"x"`
	}{Sirina: c.Width, Tocke: c.Tocke, Prognoza: c.PrognozaTocke}
	raspon := c.To.Sub(c.From).Seconds()
	for _, k := range kad {
		ulaz.X = append(ulaz.X, c.Lijevo+k.Sub(c.From).Seconds()/raspon*(c.DesnoX()-c.Lijevo))
	}
	var out []string
	izvediSkriptuGrafa(t, ulaz, probaOblacica, &out)
	return out
}

// Prognoza je izdana prije dvanaest sati: iznad svakog sata koji ima očitanje
// oblačić pokazuje izmjereno, s prognozom u drugom retku, a poslije zadnjeg
// očitanja prognozu. Stajalo je obrnuto: na zadnjem očitanju pisala je prognoza.
func TestOblacicPokazujeIzmjerenoDokGaIma(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	izdano := zadnje.Add(-12 * time.Hour)
	var kad []time.Time
	for i := -30; i <= 30; i++ {
		kad = append(kad, zadnje.Add(time.Duration(i)*time.Hour))
	}
	for oblik, crtaj := range map[string]func([]models.SpojenaVrijednost, string, *models.Station, []models.HQKrivulja, *PrognozaNiza) *Chart{
		"široki": crtajNizSPrognozom, "uski": crtajNizUzakSPrognozom} {
		c := crtaj(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, nizPrognoze(izdano, 144))
		for i, o := range oblaciciGrafa(t, c, kad) {
			k := kad[i]
			znak, uz := strings.Contains(o, `class="znak"`), strings.Contains(o, `class="uz-ocitanje"`)
			if znak != k.After(zadnje) || uz != (!k.After(zadnje) && !k.Before(izdano)) {
				t.Errorf("%s, %s: oblačić %s", oblik, k.Format("2.1. 15:04"), o)
			}
			if !strings.Contains(o, `<span class="ura">`+k.Format("15:04")+`<`) {
				t.Errorf("%s: iznad %s piše drugi sat: %s", oblik, k.Format("2.1. 15:04"), o)
			}
		}
	}
	c := crtajNizSPrognozom(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, nizPrognoze(izdano, 144))
	zeli := `<strong>300 cm</strong><span>25.12.2026.</span><span class="ura">15:00</span><span class="uz-ocitanje">prognoza 324 cm (306 do 342)</span>`
	if o := oblaciciGrafa(t, c, []time.Time{zadnje}); o[0] != zeli {
		t.Errorf("na zadnjem očitanju:\n%s\ntreba\n%s", o[0], zeli)
	}
}

// Na trideset dana uski graf nema točku za svaki sat. Sat koji ima očitanje, a
// nema svoju točku, i dalje pokazuje najbliže izmjereno, ne prognozu; u rupi u
// očitanjima pokazuje prognozu.
func TestOblacicNaProrijedenomGrafuIURupi(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	var niz []models.SpojenaVrijednost
	for _, v := range nizOcitanja(zadnje, 720) {
		if prije := zadnje.Sub(v.Kad); prije <= 10*time.Hour || prije >= 24*time.Hour {
			niz = append(niz, v)
		}
	}
	c := crtajNizUzakSPrognozom(niz, "vodostaj", nil, nil, nizPrognoze(zadnje.Add(-48*time.Hour), 144))
	var kad []time.Time
	for i := -48; i <= 0; i++ {
		kad = append(kad, zadnje.Add(time.Duration(i)*time.Hour))
	}
	for i, o := range oblaciciGrafa(t, c, kad) {
		prije := zadnje.Sub(kad[i])
		uRupi := prije > 10*time.Hour && prije < 24*time.Hour
		if strings.Contains(o, `class="znak"`) != uRupi {
			t.Errorf("%v prije zadnjeg (u rupi: %v): %s", prije, uRupi, o)
		}
	}
}

// probaGumba otvara i sakriva graf na kartici Prognoza uz zadano vrijeme svakog
// klika (u minutama) i ispisuje koliko je puta graf dotad dohvaćen, je li vidljiv
// i koje je razdoblje zadnje traženo.
const probaGumba = `
let minuta = 0;
Date.now = () => minuta * 60000;
const adrese = [];
const prostor = Object.assign(element(), {hidden: true});
const gumb = Object.assign(element(), {dataset: {grafUrl: '/graf'}, getAttribute: () => 'graf-0-0'});
const poveznica = Object.assign(element(), {dataset: {pogled: '30'}});
poId['graf-0-0'] = prostor;
popisi['.prog-graf-gumb'] = [gumb];
globalThis.fetch = (adresa) => { adrese.push(adresa); return Promise.resolve({ok: true, text: () => Promise.resolve('<div></div>')}); };
globalThis.DOMParser = class { parseFromString() { return {body: {querySelector: () => element()}}; } };
pokreni.forEach((f) => f());
const mir = () => new Promise((r) => setTimeout(r, 0));
(async () => {
  const stanja = [];
  for (const k of ulaz) {
    minuta = k.minuta;
    const ev = {preventDefault() {}, target: {closest: () => poveznica}};
    if (k.trideset) prostor.javi('click', ev); else gumb.javi('click', ev);
    await mir();
    stanja.push(adrese.length + ' ' + (prostor.hidden ? 'skriven' : 'vidljiv') + ' ' + adrese[adrese.length - 1]);
  }
  console.log(JSON.stringify(stanja));
})();
`

// Graf na kartici Prognoza pamti se kad se sakrije, ali ponovno otvoren poslije
// deset minuta dohvaća se iznova, s istim razdobljem: na njemu piše „sada”.
func TestGrafNaPrognozamaSePonovnoUcita(t *testing.T) {
	type klik struct {
		Minuta   int  `json:"minuta"`
		Trideset bool `json:"trideset"`
	}
	var stanja []string
	izvediSkriptuGrafa(t, []klik{{Minuta: 0}, {Minuta: 1}, {Minuta: 9}, {Minuta: 10, Trideset: true}, {Minuta: 40}, {Minuta: 41}, {Minuta: 42}, {Minuta: 43}}, probaGumba, &stanja)
	zeli := []string{
		"1 vidljiv /graf?pogled=7",  // prvo otvaranje
		"1 skriven /graf?pogled=7",  //
		"1 vidljiv /graf?pogled=7",  // star devet minuta: zapamćen
		"2 vidljiv /graf?pogled=30", // izbor 30 dana
		"2 skriven /graf?pogled=30", // sakrivanje ne dohvaća ništa
		"3 vidljiv /graf?pogled=30", // star 31 minutu: iznova, i dalje 30 dana
		"3 skriven /graf?pogled=30", //
		"3 vidljiv /graf?pogled=30", // opet svjež
	}
	if !slices.Equal(stanja, zeli) {
		t.Errorf("otvaranja grafa:\n%s\ntreba\n%s", strings.Join(stanja, "\n"), strings.Join(zeli, "\n"))
	}
}
