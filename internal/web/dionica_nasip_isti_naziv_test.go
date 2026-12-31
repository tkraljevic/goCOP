package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// Dva nasipa istog naziva: obrazac dionice ne bira sam prvi, nego sprema
// šifru odabranoga, a kad šifre nema i naziv nosi više njih, traži izbor.
func TestNasipIstogNazivaJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	izbornik := "function uPodrucju(" + dioDatoteke(t, obrazac, "function uPodrucju(", "function fillEmbankmentSelect(")
	collect := "function collectParts(" + dioDatoteke(t, obrazac, "function collectParts(", "function areaChanged(")
	kod := `
const SECTION = {area_id: 1};
const AREAS = {1: "Prvo", 2: "Drugo", 3: "Treće"};
let podrucje = 1;
const selectedAreaID = () => podrucje;
const EMBANKMENTS = [
  {id: "a1", name: "Nasip Proba", area: 1, prate: [], kind: "nasip"},
  {id: "a2", name: "Nasip Proba", area: 1, prate: [], kind: "nasip"},
  {id: "b", name: "Nasip Drugi", area: 1, prate: [], kind: "nasip"},
  {id: "b2", name: "Nasip Drugi", area: 2, prate: [], kind: "nasip"},
  {id: "c2", name: "Lijeva obala", area: 2, prate: [], kind: "nasip"},
  {id: "c3", name: "Lijeva obala", area: 3, prate: [], kind: "nasip"},
  {id: "d2", name: "Tuđi", area: 2, prate: [], kind: "nasip"},
  {id: "e2", name: "Zajednički", area: 2, prate: [1], kind: "nasip"},
];
const TERR_LABELS = {};
function kmOf() { return null; }
function provjeriKm() {}
function dodajUpisano() {}
function izTekstaPlana() { return ''; }
function retciPlana() { return []; }
function zatecenaVrsta() { return ''; }
function upisanoUNasip() { return ''; }
function bezNaziva() {}
function renderChips() {}
function refreshDescription() {}
function partOf(el) { return el; }
function stani(_, msg) { throw new Error(msg); }
const partsInput = {value: ''}, naziviInput = {value: ''};
let dio = null;
const document = {
  createElement: () => ({value: '', textContent: ''}),
  getElementById: id => id === 'parts_json' ? partsInput : id === 'nazivi_podrucja' ? naziviInput : null,
  querySelectorAll: s => s === '#parts .part-edit' ? [dio] : [],
};
function redak(id, naziv) {
  const opcije = [];
  const sel = {value: '', innerHTML: '', appendChild(o) { opcije.push(o); }, get selectedOptions() { return opcije.filter(o => o.value === sel.value); }};
  const f = {embankment_choice: sel, name: {value: naziv, hidden: false, focus() {}}, structure_id: {value: id}, ugrozeno_poddionice: {checked: false}};
  for (const k of ['water_from', 'water_to', 'emb_from', 'emb_to', 'length_km']) f[k] = {value: ''};
  const r = {querySelector: s => f[/=([a-z_]+)/.exec(s)[1]] || {value: ''}, closest: () => r, f};
  sel.closest = () => r;
  return r;
}
function poddionica(r) {
  const f = {watercourse_code: {value: 'voda-proba'}, bank: {value: 'L'}, stationing_kind: {value: 'rkm'}, extent: {value: ''}, km_from: {value: ''}, km_to: {value: ''}, length_km: {value: ''}};
  return {dataset: {unaligned: '0', stations: '[]', territories: '[]'}, querySelector: s => f[(/=([a-z_]+)/.exec(s) || [])[1]] || {value: ''},
    querySelectorAll: s => s === '.emb-row' ? [r] : []};
}
// otvori redak, napravi što osoba napravi i pošalji obrazac
function slucaj(id, naziv, osoba) {
  const r = redak(id, naziv);
  dio = poddionica(r);
  fillEmbankmentChoices(r);
  const otvoren = [r.f.embankment_choice.value, r.f.structure_id.value, r.f.name.value, r.f.name.hidden, embankmentNames(dio).join()];
  if (osoba) osoba(r);
  try {
    collectParts();
    const e = JSON.parse(partsInput.value)[0].embankments[0];
    return [otvoren, e.structure_id, e.name, ''];
  } catch (e) {
    return [otvoren, '', '', e.message];
  }
}
const odaberi = v => r => { r.f.embankment_choice.value = v; embankmentChoice(r.f.embankment_choice); };
// upis tipkovnicom bez izlaska iz polja: nema događaja change, odmah slanje
const upisi = tekst => r => { odaberi('__new__')(r); r.f.name.value = tekst; };
console.log(JSON.stringify([
  slucaj('a2', 'Nasip Proba'),
  slucaj('', '', odaberi('a2')),
  slucaj('', 'Nasip Proba'),
  slucaj('', 'Nasip Proba', odaberi('a2')),
  slucaj('', 'Nasip Drugi'),
  slucaj('', '', upisi('Nasip Proba')),
  slucaj('', '', upisi('Nasip Drugi')),
  slucaj('', '', upisi('Nasip Novi')),
  slucaj('x', 'Obrisani'),
  slucaj('', '', upisi('Lijeva obala')),
  slucaj('', 'Lijeva obala'),
  slucaj('', 'nasip proba'),
  slucaj('', '', upisi('nasip drugi')),
  slucaj('', '', upisi('Tuđi')),
  slucaj('', '', upisi('Zajednički')),
  slucaj('d2', 'Tuđi'),
  (podrucje = 0, slucaj('', 'Tuđi')),
  slucaj('', 'Tuđi', r => { podrucje = 1; fillEmbankmentChoices(r); }),
]));
` + izbornik + "\n" + collect
	skripta := filepath.Join(t.TempDir(), "nasip_istog_naziva.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	const vise = "Dionica nije spremljena: u poddionici 1 više nasipa ili brana zove se „Nasip Proba”. Odaberi pravi s popisa."
	const viseMalim = "Dionica nije spremljena: u poddionici 1 više nasipa ili brana zove se „nasip proba”. Odaberi pravi s popisa."
	prazan := []any{"", "", "", true, ""}
	dvojben := []any{"", "", "Nasip Proba", false, "Nasip Proba"}
	zeli := [][]any{
		{[]any{"a2", "a2", "Nasip Proba", true, "Nasip Proba"}, "a2", "Nasip Proba", ""},
		{prazan, "a2", "Nasip Proba", ""},
		{dvojben, "", "", vise},
		{dvojben, "a2", "Nasip Proba", ""},
		{[]any{"b", "b", "Nasip Drugi", true, "Nasip Drugi"}, "b", "Nasip Drugi", ""},
		{prazan, "", "", vise},
		{prazan, "b", "Nasip Drugi", ""},
		{prazan, "", "Nasip Novi", ""},
		{[]any{"x", "x", "Obrisani", true, "Obrisani"}, "x", "Obrisani", ""},
		// po nazivu se gledaju samo nasipi koje izbornik nudi: istoimeni u drugim
		// područjima ne smetaju novom, a poslužitelj ga upiše u područje dionice
		{prazan, "", "Lijeva obala", ""},
		{[]any{"__new__", "", "Lijeva obala", false, "Lijeva obala"}, "", "Lijeva obala", ""},
		// mala slova: poslužitelj ih ne razlikuje, pa bi uzeo prvi
		{[]any{"", "", "nasip proba", false, "nasip proba"}, "", "", viseMalim},
		{prazan, "b", "nasip drugi", ""},
		{prazan, "", "Tuđi", ""},
		{prazan, "e2", "Zajednički", ""},
		{[]any{"d2", "d2", "Tuđi", true, "Tuđi"}, "d2", "Tuđi", ""},
		// nova dionica vraćena poslije greške: područje se odabere tek poslije
		// redaka, a dotad se redak ne smije vezati na nasip drugog područja
		{[]any{"__new__", "", "Tuđi", false, "Tuđi"}, "", "Tuđi", ""},
		{[]any{"__new__", "", "Tuđi", false, "Tuđi"}, "", "Tuđi", ""},
	}
	var got [][]any
	if err := json.Unmarshal(izlaz, &got); err != nil {
		t.Fatalf("izlaz skripte: %s, %v", izlaz, err)
	}
	for i := range zeli {
		if i >= len(got) || !reflect.DeepEqual(got[i], zeli[i]) {
			var g any
			if i < len(got) {
				g = got[i]
			}
			t.Errorf("slučaj %d:\n dobio %v\n želim %v", i+1, g, zeli[i])
		}
	}
}
