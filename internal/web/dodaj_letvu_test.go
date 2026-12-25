package web

import (
	"os/exec"
	"strings"
	"testing"
)

// izvrsiSkriptu izvrši kod u nodeu i vrati ispis bez završnog prijeloma
func izvrsiSkriptu(t *testing.T, kod string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	izlaz, err := exec.Command(node, "-e", kod).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	return strings.TrimSpace(string(izlaz))
}

func usporediRetke(t *testing.T, dobiveno string, want []string) {
	t.Helper()
	got := strings.Split(dobiveno, "\n")
	if len(got) != len(want) {
		t.Fatalf("ispis:\n%s", dobiveno)
	}
	for i := range want {
		if g := strings.TrimSpace(got[i]); g != want[i] {
			t.Errorf("%d. redak:\n%s\na treba\n%s", i+1, g, want[i])
		}
	}
}

// Letva i naselje upisani bez klika na gumb dodaju se pri spremanju dionice.
// Letva koje nema u registru, naziv koji nose dvije letve i sama izabrana
// općina zaustave spremanje.
func TestDionicaDodajeUpisanoBezKlika(t *testing.T) {
	const obrazac = "../../web/templates/section_form.html"
	kod := `
const STATIONS = [{id: 'a', code: '1', name: 'Prva', label: 'Prva · Rijeka'}, {id: 'b', code: '2', name: 'Ista', label: 'Ista · Rijeka'}, {id: 'c', code: '3', name: 'Ista', label: 'Ista · Potok'}, {id: 'f', code: '6', name: 'Ista', label: 'Ista'}];
const renderChips = () => {}, stani = (el, poruka) => { throw new Error(poruka); };
STATIONS.push({id: 'd', code: '4', name: 'Par', label: 'Par · Rijeka'}, {id: 'e', code: '5', name: 'Par', label: 'Par · Rijeka'});
function razlikujLetve(letve) {` + dioDatoteke(t, obrazac, "function razlikujLetve(letve) {", "document.getElementById('stations-list')") + `
const TERR_LABELS = {}, kljucPodrucja = t => JSON.stringify(t), istoPodrucje = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const obrazac = (letva, opcina, naselja, podrucja, nasip) => {
  const polja = {'st-input': {value: letva}, 'terr-emb': {value: nasip || ''}, county: {value: opcina && '1', selectedIndex: 0, options: [{textContent: 'Prva županija'}]},
    muni: {value: opcina, selectedIndex: 0, options: [{textContent: 'Općina Primjer'}]}};
  const kvacice = (naselja || []).map(n => ({value: n, checked: true, dataset: {name: 'Selo'}}));
  return {polja, dataset: {stations: '["a"]', territories: podrucja || '[]'},
    querySelectorAll: s => s.includes(':checked') ? kvacice.filter(k => k.checked) : kvacice,
    querySelector: s => s.includes('settlements') ? kvacice.find(k => k.checked) : polja[/data-role=([a-z-]+)/.exec(s)[1]]};
};
const proba = (el) => {
  let zasto = 'u redu';
  try { dodajUpisano(el, 1); } catch (e) { zasto = e.message; }
  console.log(el.dataset.stations + ' ' + el.dataset.territories + ' ' + el.polja['st-input'].value + '|' + zasto);
  return el;
};
const partOf = el => el;
function addTerritory(btn) {` + dioDatoteke(t, obrazac, "function addTerritory(btn) {", "// zatecenaVrsta: vrsta") + `
function dodajLetvu(el) {` + dioDatoteke(t, obrazac, "function dodajLetvu(el) {", "async function loadMunicipalities") + `
proba(obrazac('', ''));
proba(obrazac('ista · potok', ''));
proba(obrazac(' prva ', ''));
proba(obrazac('Nepoznata', ''));
proba(obrazac('ista', ''));
proba(obrazac('Ista · bez vode', ''));
proba(obrazac('Par · Rijeka', ''));
proba(obrazac('Par · Rijeka · 5', ''));
const dodano = proba(obrazac('', '7', ['9'], '', 'Nasip'));
proba(dodano);
dodano.polja['terr-emb'].value = '';
proba(dodano);
proba(obrazac('', '7', null, '[{"municipality_id":7,"settlement_id":9}]'));`
	const uvod = "Dionica nije spremljena: u poddionici 2 "
	const opcina = uvod + `izabrano je „Općina Primjer”, a nije dodano u ugroženo područje. Označi naselja, ili za cijelu općinu ili grad klikni „Dodaj naselje”. Ako ne dodaješ ništa, u polju „Grad ili općina” izaberi „—”.`
	const selo = `[{"county_id":1,"municipality_id":7,"settlement_id":9,"on_embankment":"Nasip"}]`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		`["a"] [] |u redu`,
		`["a","c"] [] |u redu`,
		`["a"] [] |u redu`,
		`["a"] [] Nepoznata|` + uvod + `upisana letva nije dodana. Letve „Nepoznata” nema u registru. Provjeri naziv i izaberi letvu iz popisa koji se pojavi dok pišeš, ili isprazni polje.`,
		`["a"] [] ista|` + uvod + `upisana letva nije dodana. U registru je više letava s nazivom „ista”. Izaberi pravu iz popisa, uz naziv piše i voda, a po potrebi i šifra.`,
		`["a","f"] [] |u redu`,
		`["a"] [] Par · Rijeka|` + uvod + `upisana letva nije dodana. U registru je više letava s nazivom „Par · Rijeka”. Izaberi pravu iz popisa, uz naziv piše i voda, a po potrebi i šifra.`,
		`["a","e"] [] |u redu`,
		`["a"] ` + selo + ` |u redu`,
		`["a"] ` + selo + ` |u redu`, // izbor je ostao, a već je dodan
		`["a"] ` + selo + ` |` + opcina,
		`["a"] [{"municipality_id":7,"settlement_id":9}] |` + opcina,
	})
	if s := dioDatoteke(t, obrazac, "function collectParts() {", "const v = f"); !strings.Contains(s, "dodajUpisano(el, i);") {
		t.Error("spremanje dionice ne dodaje upisano")
	}
	if s := dioDatoteke(t, obrazac, `data-role="st-input"`, ">"); !strings.Contains(s, "'Enter'") {
		t.Error("Enter u polju letve šalje obrazac")
	}
}

// Prazno polje s nepotpune stranice, vraćeno poslije odbijenog spremanja, ne
// isprazni popis; prazan popis „[]” isprazni
func TestPraznoPoljeNeBriseLetveVode(t *testing.T) {
	kod := `
const VLASTITE = [], prikaziLetve = () => {}, slusaci = {};
let dodatne = ['a'], zaVezati = ['b'];
const document = {getElementById: id => ({addEventListener: (v, s) => { slusaci[id] = s; }})};
document.getElementById('extra_station_ids').addEventListener(` + dioDatoteke(t, "../../web/templates/watercourse_form.html", "document.getElementById('extra_station_ids').addEventListener(", "\nprikaziLetve();") + `
for (const value of ['', '["c"]', '[]']) {
  Object.values(slusaci).forEach(s => s({target: {value}}));
  console.log(JSON.stringify(dodatne) + ' ' + JSON.stringify(zaVezati));
}`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{`["a"] ["b"]`, `["c"] ["c"]`, `[] []`})
	for _, o := range []string{"station_form", "station_history_form"} {
		if s := dioDatoteke(t, "../../web/templates/"+o+".html", "initZadrziUpisano)", "JSON.parse("); !strings.Contains(s, "if (!e.target.value) return;") {
			t.Errorf("%s: prazno polje briše retke", o)
		}
	}
}

// Isto na obrascu vode: letva iz polja ide na popis i bez klika na „Dodaj”
func TestVodaDodajeLetvuBezKlika(t *testing.T) {
	kod := `
const OVA_VODA = 'rijeka', VLASTITE = ['v'], prikaziLetve = () => {};
const SVE_LETVE = [{id: 'a', naziv: 'Bez vode', oznaka: 'Bez vode', voda: ''}, {id: 'b', naziv: 'Druga', oznaka: 'Druga · Potok', voda: 'potok'}, {id: 'v', naziv: 'Svoja', oznaka: 'Svoja · Rijeka', voda: 'rijeka'}];
let dodatne = [], zaVezati = [], poruka = '';
const polja = {'letva-unos': {value: '', focus() {}}, extra_station_ids: {}, link_station_ids: {}};
const document = {getElementById: id => polja[id]}, alert = p => { poruka = p; };
function letvaIzPolja() {` + dioDatoteke(t, "../../web/templates/watercourse_form.html", "function letvaIzPolja() {", "document.getElementById('letva-unos').addEventListener('keydown'") + `
for (const v of ['bez vode', 'Druga · Potok', 'Svoja', '', 'Nepoznata']) {
  polja['letva-unos'].value = v; poruka = '';
  console.log(spremiLetve() + ' ' + polja.link_station_ids.value + ' ' + polja.extra_station_ids.value + ' ' + poruka);
}`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		`true ["a"] []`, `true ["a"] ["b"]`, `true ["a"] ["b"]`, `true ["a"] ["b"]`,
		`false ["a"] ["b"] Voda nije spremljena: upisana letva nije dodana. Letve „Nepoznata” nema u registru. Provjeri naziv i izaberi letvu iz popisa koji se pojavi dok pišeš, ili isprazni polje.`,
	})
}
