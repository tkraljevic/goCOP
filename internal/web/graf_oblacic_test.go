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
    classList: {toggle() {}, contains: () => false}, setAttribute: (k, v) => { atributi[k] = String(v); }, getAttribute: (k) => atributi[k], removeAttribute: (k) => { delete atributi[k]; },
    querySelector: (s) => (dijelovi || {})[s] || null, querySelectorAll: () => [], replaceChildren(d) { this.dijete = d; },
    addEventListener: (tip, f) => (slusaci[tip] = slusaci[tip] || []).push(f),
    javi: (tip, ev) => (slusaci[tip] || []).forEach((f) => f(ev || {}))};
}
let pokreni = [], naTipku = [];
globalThis.window = {addEventListener() {}};
globalThis.document = {querySelectorAll: (s) => popisi[s] || [], getElementById: (id) => poId[id] || null, adoptNode: (n) => n,
  addEventListener: (tip, f) => (tip === 'keydown' ? naTipku : pokreni).push(f),
  removeEventListener: (tip, f) => { naTipku = naTipku.filter((g) => g !== f); }};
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
  {dataset: {tocke: ulaz.tocke}});
popisi['.graf-niza'] = [box];
pokreni.forEach((f) => f());
console.log(JSON.stringify(ulaz.x.map((x) => { svg.javi('mousemove', {clientX: x}); return oblacic.innerHTML; })));
`

// oblaciciGrafa vraća tekst oblačića za svako vrijeme iz kad.
func oblaciciGrafa(t *testing.T, c *Chart, kad []time.Time) []string {
	t.Helper()
	ulaz := struct {
		Sirina int       `json:"sirina"`
		Tocke  string    `json:"tocke"`
		X      []float64 `json:"x"`
	}{Sirina: c.Width, Tocke: c.Tocke}
	for _, k := range kad {
		ulaz.X = append(ulaz.X, mjestoNaGrafu(c, k))
	}
	var out []string
	izvediSkriptuGrafa(t, ulaz, probaOblacica, &out)
	return out
}

// mjestoNaGrafu je vodoravno mjesto trenutka na slici grafa.
func mjestoNaGrafu(c *Chart, kad time.Time) float64 {
	return c.Lijevo + kad.Sub(c.From).Seconds()/c.To.Sub(c.From).Seconds()*(c.DesnoX()-c.Lijevo)
}

// Graf bez prognoze i dalje u oblačiću pokazuje vrijednost, dan i sat.
func TestOblacicNaGrafuBezPrognoze(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	c := crtajNiz(nizOcitanja(zadnje, 48), "vodostaj", nil, nil)
	got := oblaciciGrafa(t, c, []time.Time{zadnje.Add(-3 * time.Hour), zadnje})
	zeli := []string{`<strong>297 cm</strong><span>25.12.2026.</span><span class="ura">12:00</span>`,
		`<strong>300 cm</strong><span>25.12.2026.</span><span class="ura">15:00</span>`}
	if !slices.Equal(got, zeli) {
		t.Errorf("oblačići:\n%s\ntreba\n%s", strings.Join(got, "\n"), strings.Join(zeli, "\n"))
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
