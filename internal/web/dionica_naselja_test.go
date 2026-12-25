package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Promjena općine ili županije prije klika na „Dodaj naselje” ne smije
// izgubiti označena naselja: dodaju se u dionicu prije nego se popis
// zamijeni, i to samo označena, bez duplikata. Skripta se izvodi u nodeu s
// izmišljenim podacima i izmišljenim poslužiteljem.
func TestDionicaCuvaOznacenaNaseljaPriPromjeniOpcijeIliZupanije(t *testing.T) {
	const obrazac = "../../web/templates/section_form.html"
	kod := `
const TERR_LABELS = {};
const kljucPodrucja = t => t.settlement_id ? t.county_id + '/' + t.municipality_id + '/' + t.settlement_id : t.county_id + '/' + t.municipality_id;
const istoPodrucje = (a, b) => kljucPodrucja(a) === kljucPodrucja(b) && (a.on_embankment || '').toLowerCase() === (b.on_embankment || '').toLowerCase();
const renderChips = () => {};
const showToast = m => { throw new Error('toast: ' + m); };
const escNaziv = s => String(s);
const partOf = btn => btn.closest ? btn.closest('.part-edit') : btn;
const izabranaOpcina = el => el.querySelector('[data-role=muni]').value + '|' + el.querySelector('[data-role=terr-emb]').value;
const document = { createElement: tag => tag === 'label' ? { style: {}, innerHTML: '' } : { value: '', textContent: '' } };
const opcija = (value, textContent) => ({ value, textContent });
const podaci = {
  '/api/counties/1/municipalities': { municipalities: [{id: 7, name: 'Primjer', type: 'Općina'}, {id: 8, name: 'Drugi', type: ''}] },
  '/api/counties/2/municipalities': { municipalities: [{id: 12, name: 'Novi', type: 'Grad'}] },
  '/api/municipalities/7/settlements': { settlements: [{id: 9, name: 'Selo'}, {id: 10, name: 'Drugo'}, {id: 13, name: 'Novo'}] },
  '/api/municipalities/8/settlements': { settlements: [{id: 11, name: 'Treće'}] },
  '/api/municipalities/12/settlements': { settlements: [{id: 14, name: 'Četvrto'}] },
};
const fetch = async url => {
  const tijelo = podaci[url];
  return tijelo ? {ok: true, json: async () => tijelo} : {ok: false, status: 404};
};
function noviEl() {
  const boxInputs = [];
  const box = {
    hidden: false, dataset: {},
    get innerHTML() { return ''; },
    set innerHTML(v) { if (v === '') boxInputs.length = 0; },
    appendChild(l) {
      const m = /value="(\d+)" data-name="([^"]*)"/.exec(l.innerHTML);
      boxInputs.push({value: m[1], checked: false, dataset: {name: m[2]}});
    },
    querySelector(s) { return s === 'input:checked' ? boxInputs.find(i => i.checked) : null; }
  };
  const muni = {
    value: '', disabled: true, selectedIndex: 0, dataset: {}, options: [],
    set innerHTML(v) { this.options = [opcija('', '—')]; this.value = ''; this.selectedIndex = 0; },
    get innerHTML() { return ''; },
    appendChild(o) { this.options.push(o); }
  };
  const county = { value: '1', selectedIndex: 1, options: [opcija('', '—'), opcija('1', 'Prva županija'), opcija('2', 'Druga županija')] };
  const terrAdd = { disabled: true };
  const terrEmb = { value: '' };
  const el = {
    dataset: { territories: '[]' },
    querySelector(s) {
      return {'[data-role=county]': county, '[data-role=muni]': muni, '[data-role=settlements]': box,
        '[data-role=terr-add]': terrAdd, '[data-role=terr-emb]': terrEmb}[s] || null;
    },
    querySelectorAll(s) {
      if (s === '[data-role=settlements] input:checked') return boxInputs.filter(i => i.checked);
      if (s === '[data-role=settlements] input') return [...boxInputs];
      return [];
    },
    boxInputs, county, muni, box
  };
  county.closest = () => el;
  muni.closest = () => el;
  return el;
}
function addTerritory(btn) {` + dioDatoteke(t, obrazac, "function addTerritory(btn) {", "// zatecenaVrsta: vrsta") + `
function dodajUpisanaNaselja(el, box) {` + dioDatoteke(t, obrazac, "function dodajUpisanaNaselja(el, box) {", "async function loadMunicipalities(sel) {") + `
async function loadMunicipalities(sel) {` + dioDatoteke(t, obrazac, "async function loadMunicipalities(sel) {", "box.hidden = list.length === 0;") + `
box.hidden = list.length === 0;
}
async function main() {
  const el = noviEl();
  await loadMunicipalities(el.county);
  el.muni.value = '7'; el.muni.selectedIndex = 1;
  await loadSettlements(el.muni);
  el.boxInputs[0].checked = true;
  el.boxInputs[1].checked = false;
  el.muni.value = '8'; el.muni.selectedIndex = 2;
  await loadSettlements(el.muni);
  console.log(el.dataset.territories + ' ' + JSON.stringify(TERR_LABELS));
  el.boxInputs[0].checked = true;
  el.county.value = '2'; el.county.selectedIndex = 2;
  await loadMunicipalities(el.county);
  console.log(el.dataset.territories + ' ' + JSON.stringify(TERR_LABELS));
  el.county.value = '1'; el.county.selectedIndex = 1;
  await loadMunicipalities(el.county);
  el.muni.value = '7'; el.muni.selectedIndex = 1;
  await loadSettlements(el.muni);
  el.boxInputs[0].checked = true;
  el.boxInputs[2].checked = true;
  el.county.value = '2'; el.county.selectedIndex = 2;
  await loadMunicipalities(el.county);
  console.log(el.dataset.territories);
  el.muni.value = '12'; el.muni.selectedIndex = 1;
  await loadSettlements(el.muni);
  el.boxInputs[0].checked = true;
  el.muni.value = ''; el.muni.selectedIndex = 0;
  await loadSettlements(el.muni);
  console.log(el.dataset.territories);
}
main().catch(e => { console.error(e); process.exit(1); });`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		`[{"county_id":1,"municipality_id":7,"settlement_id":9}] {"1/7/9":"Selo (Primjer, Prva)"}`,
		`[{"county_id":1,"municipality_id":7,"settlement_id":9},{"county_id":1,"municipality_id":8,"settlement_id":11}] {"1/7/9":"Selo (Primjer, Prva)","1/8/11":"Treće (Drugi, Prva)"}`,
		`[{"county_id":1,"municipality_id":7,"settlement_id":9},{"county_id":1,"municipality_id":8,"settlement_id":11},{"county_id":1,"municipality_id":7,"settlement_id":13}]`,
		`[{"county_id":1,"municipality_id":7,"settlement_id":9},{"county_id":1,"municipality_id":8,"settlement_id":11},{"county_id":1,"municipality_id":7,"settlement_id":13},{"county_id":2,"municipality_id":12,"settlement_id":14}]`,
	})
}

func TestDionicaOpcineNatpisIzPosluzitelja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "opcine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO counties (id, code, name, seat) VALUES (41, 'PR', 'Primjerska županija', 'Primjerovo')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (411, 41, 'Donje Polje', 'OPCINA')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (412, 41, 'Gornji Gradac', 'GRAD')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), nil)
	h := NewTerritoriesHandler(ter, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/counties/41/municipalities", nil)
	r.SetPathValue("countyID", "41")
	w := httptest.NewRecorder()
	h.HandleGetMunicipalitiesAPI(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	odgovor := w.Body.String()

	const obrazac = "../../web/templates/section_form.html"
	kod := `
const TERR_LABELS = {};
const kljucPodrucja = t => t.settlement_id ? t.county_id + '/' + t.municipality_id + '/' + t.settlement_id : t.county_id + '/' + t.municipality_id;
const istoPodrucje = (a, b) => kljucPodrucja(a) === kljucPodrucja(b) && (a.on_embankment || '').toLowerCase() === (b.on_embankment || '').toLowerCase();
const renderChips = () => {};
const showToast = m => { throw new Error('toast: ' + m); };
const escNaziv = s => String(s);
const partOf = btn => btn.closest ? btn.closest('.part-edit') : btn;
const izabranaOpcina = el => el.querySelector('[data-role=muni]').value + '|' + el.querySelector('[data-role=terr-emb]').value;
const document = { createElement: tag => tag === 'label' ? { style: {}, innerHTML: '' } : { value: '', textContent: '', dataset: {} } };
const opcija = (value, textContent) => ({ value, textContent, dataset: {} });
const podaci = {
  '/api/counties/41/municipalities': ` + odgovor + `,
  '/api/municipalities/411/settlements': [{id: 901, name: 'Malo Selo'}],
  '/api/municipalities/412/settlements': [{id: 902, name: 'Novi Kvart'}],
};
const fetch = async url => {
  const tijelo = podaci[url];
  return tijelo ? {ok: true, json: async () => tijelo} : {ok: false, status: 404};
};
function noviEl() {
  const boxInputs = [];
  const box = {
    hidden: false, dataset: {},
    get innerHTML() { return ''; },
    set innerHTML(v) { if (v === '') boxInputs.length = 0; },
    appendChild(l) {
      const m = /value="(\d+)" data-name="([^"]*)"/.exec(l.innerHTML);
      boxInputs.push({value: m[1], checked: false, dataset: {name: m[2]}});
    },
    querySelector(s) { return s === 'input:checked' ? boxInputs.find(i => i.checked) : null; }
  };
  const muni = {
    value: '', disabled: true, selectedIndex: 0, dataset: {}, options: [],
    set innerHTML(v) { this.options = [opcija('', '—')]; this.value = ''; this.selectedIndex = 0; },
    get innerHTML() { return ''; },
    appendChild(o) { this.options.push(o); }
  };
  const county = { value: '41', selectedIndex: 1, options: [opcija('', '—'), opcija('41', 'Primjerska županija')] };
  const terrAdd = { disabled: true };
  const terrEmb = { value: '' };
  const el = {
    dataset: { territories: '[]' },
    querySelector(s) {
      return {'[data-role=county]': county, '[data-role=muni]': muni, '[data-role=settlements]': box,
        '[data-role=terr-add]': terrAdd, '[data-role=terr-emb]': terrEmb}[s] || null;
    },
    querySelectorAll(s) {
      if (s === '[data-role=settlements] input:checked') return boxInputs.filter(i => i.checked);
      if (s === '[data-role=settlements] input') return [...boxInputs];
      return [];
    },
    boxInputs, county, muni, box
  };
  county.closest = () => el;
  muni.closest = () => el;
  return el;
}
function addTerritory(btn) {` + dioDatoteke(t, obrazac, "function addTerritory(btn) {", "// zatecenaVrsta: vrsta") + `
function dodajUpisanaNaselja(el, box) {` + dioDatoteke(t, obrazac, "function dodajUpisanaNaselja(el, box) {", "async function loadMunicipalities(sel) {") + `
async function loadMunicipalities(sel) {` + dioDatoteke(t, obrazac, "async function loadMunicipalities(sel) {", "box.hidden = list.length === 0;") + `
box.hidden = list.length === 0;
}
async function main() {
  const el = noviEl();
  await loadMunicipalities(el.county);
  console.log(el.muni.options.slice(1).map(o => o.textContent).join(' | '));
  el.muni.value = '411'; el.muni.selectedIndex = 1;
  await loadSettlements(el.muni);
  addTerritory(el);
  el.boxInputs[0].checked = true;
  addTerritory(el);
  el.muni.value = '412'; el.muni.selectedIndex = 2;
  await loadSettlements(el.muni);
  el.boxInputs[0].checked = true;
  addTerritory(el);
  console.log(JSON.stringify(TERR_LABELS));
  console.log(el.dataset.territories);
}
main().catch(e => { console.error(e); process.exit(1); });`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		`Općina Donje Polje | Grad Gornji Gradac`,
		`{"41/411":"Općina Donje Polje (Primjerska)","41/411/901":"Malo Selo (Donje Polje, Primjerska)","41/412/902":"Novi Kvart (Gornji Gradac, Primjerska)"}`,
		`[{"county_id":41,"municipality_id":411},{"county_id":41,"municipality_id":411,"settlement_id":901},{"county_id":41,"municipality_id":412,"settlement_id":902}]`,
	})
}
