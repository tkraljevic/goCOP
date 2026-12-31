package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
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

// Kad u izborniku nasipa postoje dva nasipa ili brane istog naziva i vrste,
// iza naziva dodaje se opis (ako ga oba imaju i različit je), inače voda ako
// je zapisana i razlikuje ih, inače šifra. Jedinstveni nazivi i poslana
// vrijednost (id i naziv) ostaju isti.
func TestRazlikovanjeIstihNasipaUIzbornikuJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	izbornik := "function uPodrucju(" + dioDatoteke(t, obrazac, "function uPodrucju(", "function embankmentChoice(")
	kod := `
const SECTION = {area_id: 1};
const AREAS = {1: "Prvo"};
const selectedAreaID = () => 1;
const EMBANKMENTS = [
  {id: "u1", code: "n-jedini", name: "Nasip Jedini", area: 1, prate: [], kind: "nasip", notes: "sjeverni", water: "Primjerica"},
  {id: "v1", code: "n-vrsta-1", name: "Nasip Vrsta", area: 1, prate: [], kind: "nasip", notes: "opis 1", water: "Primjerica"},
  {id: "v2", code: "n-vrsta-2", name: "Nasip Vrsta", area: 1, prate: [], kind: "brana", notes: "opis 2", water: "Probna"},
  {id: "o1", code: "n-opis-1", name: "Nasip Opis", area: 1, prate: [], kind: "nasip", notes: "sjeverni dio", water: "Primjerica"},
  {id: "o2", code: "n-opis-2", name: "Nasip Opis", area: 1, prate: [], kind: "nasip", notes: "južni dio", water: "Primjerica"},
  {id: "w1", code: "n-voda-1", name: "Nasip Voda", area: 1, prate: [], kind: "nasip", notes: "isti opis", water: "rijeka Primjerica"},
  {id: "w2", code: "n-voda-2", name: "Nasip Voda", area: 1, prate: [], kind: "nasip", notes: "isti opis", water: "kanal Probni"},
  {id: "j1", code: "n-jv-1", name: "Nasip JednaVoda", area: 1, prate: [], kind: "nasip", notes: "samo prvi ima opis", water: "rijeka Primjerica"},
  {id: "j2", code: "n-jv-2", name: "Nasip JednaVoda", area: 1, prate: [], kind: "nasip", notes: "", water: ""},
  {id: "s1", code: "n-sifra-1", name: "Nasip Sifra", area: 1, prate: [], kind: "nasip", notes: "", water: "rijeka Primjerica"},
  {id: "s2", code: "n-sifra-2", name: "Nasip Sifra", area: 1, prate: [], kind: "nasip", notes: "", water: "rijeka Primjerica"},
];
const document = {createElement: () => ({value: '', textContent: ''})};
const opcije = [];
const p = {
  embankment_choice: {value: '', innerHTML: '', appendChild(o) { opcije.push(o); }},
  name: {value: ''},
  structure_id: {value: 'o2'},
};
` + izbornik + `
fillEmbankmentChoices({querySelector: s => p[/=([a-z_]+)/.exec(s)[1]]});
console.log(JSON.stringify({
  opcije: opcije.slice(1, -1).map(o => [o.value, o.naziv, o.textContent]),
  odabrano: [p.embankment_choice.value, p.structure_id.value, p.name.value],
}));
`
	izlaz, err := exec.Command(node, "-e", kod).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	var got struct {
		Opcije   [][3]string `json:"opcije"`
		Odabrano [3]string   `json:"odabrano"`
	}
	if err := json.Unmarshal(izlaz, &got); err != nil {
		t.Fatalf("izlaz: %s, %v", izlaz, err)
	}
	want := [][3]string{
		{"u1", "Nasip Jedini", "Nasip Jedini · nasip"},
		{"v1", "Nasip Vrsta", "Nasip Vrsta · nasip"},
		{"v2", "Nasip Vrsta", "Nasip Vrsta · brana"},
		{"o1", "Nasip Opis", "Nasip Opis · sjeverni dio · nasip"},
		{"o2", "Nasip Opis", "Nasip Opis · južni dio · nasip"},
		{"w1", "Nasip Voda", "Nasip Voda · rijeka Primjerica · nasip"},
		{"w2", "Nasip Voda", "Nasip Voda · kanal Probni · nasip"},
		{"j1", "Nasip JednaVoda", "Nasip JednaVoda · rijeka Primjerica · nasip"},
		{"j2", "Nasip JednaVoda", "Nasip JednaVoda · nasip"},
		{"s1", "Nasip Sifra", "Nasip Sifra · n-sifra-1 · nasip"},
		{"s2", "Nasip Sifra", "Nasip Sifra · n-sifra-2 · nasip"},
	}
	if !reflect.DeepEqual(got.Opcije, want) {
		t.Errorf("opcije:\n dobio %v\n želim %v", got.Opcije, want)
	}
	if got.Odabrano != [3]string{"o2", "o2", "Nasip Opis"} {
		t.Errorf("odabrano %v, želim [o2 o2 Nasip Opis]", got.Odabrano)
	}
}

// Zatečena dionica s dva istoimena nasipa u području: obrazac šalje podatke
// za razlikovanje, a otvaranje i spremanje bez izmjena ostavlja zapis istim.
func TestZatecenaDionicaSIstimNasipimaOstajeIsta(t *testing.T) {
	o := novaOkolinaDionica(t)
	const id1 = "0f0e0d0c-0b0a-4900-8800-000000000101"
	const id2 = "0f0e0d0c-0b0a-4900-8800-000000000102"
	for _, s := range []struct{ id, code, notes, water string }{
		{id1, "bp3-nasip-a", "## Sjeverni dio\ndrugi red", "rijeka-primjerica"},
		{id2, "bp3-nasip-b", "Južni dio", "rijeka-primjerica"},
	} {
		if err := o.exec(`INSERT INTO structures (id, code, name, kind, sector_id, area_id, watercourse_code, notes, origin, created_at, updated_at)
			SELECT '` + s.id + `', '` + s.code + `', 'Nasip Proba', 'NASIP', sector_id, id, '` + s.water + `', '` + s.notes + `', '', '2026-01-01', '2026-01-01' FROM areas WHERE id = 3`); err != nil {
			t.Fatal(err)
		}
	}
	dijelovi := `[{"bank":"L","watercourse_code":"rijeka-primjerica","stationing_kind":"rkm","embankments":[{"name":"Nasip Proba","structure_id":"` + id2 + `","water_from":1,"water_to":2}]}]`
	obrazac := url.Values{"code": {"E.3.8"}, "area_id": {"3"}, "sector_id": {"E"}, "description": {"Opis probne dionice"}, "parts_json": {dijelovi}}
	if l := kamoVodiObrazac(t, o.h.HandleCreateSection, nil, o.peroOvl, obrazac); !strings.Contains(l, "success=") {
		t.Fatalf("upis dionice: %s", l)
	}
	prije, err := o.h.sectionService.GetSectionWithDetails("E.3.8")
	if err != nil || prije == nil {
		t.Fatalf("čitanje prije: %v", err)
	}

	// Otvori zatečenu dionicu i provjeri da EMBANKMENTS nosi šifru, opis i vodu.
	html := o.zovi(o.h.ShowSectionForm, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.8/edit", nil), map[string]string{"code": "E.3.8"}).Body.String()
	_, redak, _ := strings.Cut(html, "const EMBANKMENTS = [")
	redak, _, _ = strings.Cut(redak, "\n")
	for _, zeli := range []string{`code:"bp3-nasip-a"`, `code:"bp3-nasip-b"`, `notes:"Sjeverni dio"`, `notes:"Južni dio"`, `water:"`} {
		if !strings.Contains(redak, zeli) {
			t.Errorf("EMBANKMENTS nema %q:\n%s", zeli, redak)
		}
	}

	// Spremi bez izmjene i usporedi zapis prije i poslije.
	if l := kamoVodiObrazac(t, o.h.HandleUpdateSection, nil, o.peroOvl, obrazac); !strings.Contains(l, "success=") {
		t.Fatalf("spremanje bez izmjene: %s", l)
	}
	poslije, err := o.h.sectionService.GetSectionWithDetails("E.3.8")
	if err != nil || poslije == nil {
		t.Fatalf("čitanje poslije: %v", err)
	}
	if poslije.Code != prije.Code || poslije.AreaID != prije.AreaID || poslije.SectorID != prije.SectorID ||
		poslije.Description != prije.Description || !reflect.DeepEqual(poslije.Parts, prije.Parts) {
		t.Errorf("zapis se promijenio nakon spremanja bez izmjene:\n prije:   %+v\n poslije: %+v", prije.Parts, poslije.Parts)
	}
}

// OpisNasipa i VodaNasipa pripremaju kratke podatke za razlikovanje istoimenih
// nasipa u izborniku obrasca dionice.
func TestOpisIVodaNasipa(t *testing.T) {
	d := SectionPageData{
		Watercourses: []models.Watercourse{
			{Code: "rijeka-primjerica", OfficialName: "rijeka Primjerica"},
		},
	}
	dugi := strings.Repeat("a", 70)
	for ulaz, want := range map[string]string{
		"":                        "",
		"  \n## \n":               "",
		"## **Sjeverni** dio\nd2": "Sjeverni dio",
		dugi:                      strings.Repeat("a", 60) + "…",
	} {
		if got := d.OpisNasipa(ulaz); got != want {
			t.Errorf("OpisNasipa(%q) = %q, želim %q", ulaz, got, want)
		}
	}
	for kod, want := range map[string]string{
		"":                  "",
		"rijeka-primjerica": "rijeka Primjerica",
		"nepoznat-kanal":    "nepoznat-kanal",
	} {
		if got := d.VodaNasipa(kod); got != want {
			t.Errorf("VodaNasipa(%q) = %q, želim %q", kod, got, want)
		}
	}
}
