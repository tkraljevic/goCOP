package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Sve kombinacije vrste stacionaže objekta na dionici (upisana vrsta, vrsta u
// starom tekstu, vrsta u novom tekstu, ručni izbor vrste) u stvarnoj skripti
// section_form.html (addObject + collectParts), uključujući upis tipkovnicom
// bez izlaska iz polja i odmah slanje.
func TestObrazacDioniceVrstaStacionazeObjektaJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	zatecena := "function zatecenaVrsta(" + dioDatoteke(t, obrazac, "function zatecenaVrsta(", "function addEmbankment(")
	addObj := "function addObject(" + dioDatoteke(t, obrazac, "function addObject(", "// Veza retka objekta:")
	collect := "function collectParts(" + dioDatoteke(t, obrazac, "function collectParts(", "function areaChanged(")

	kod := `
const PO_STACIONAZI = '— po stacionaži —';
const EMBANKMENTS = [];
const STRUCTURES = [];
const WATERS = [];
const AREAS = {};
const TERR_LABELS = {};
const CAN_ADD_WATER = false;
function kmText(v) { return String(v); }
function kmOf() { return null; }
function kmObjekta() { return null; }
function porukaKm() { return ''; }
function zastoStacionaze() { return ''; }
function kmRetka() { return null; }
function provjeriKm() {}
function dodajUpisano() {}
function izTekstaPlana() { return ''; }
function retciPlana() { return []; }
function upisanoUObjekt() { return ''; }
function bezNaziva() {}
function renderChips() {}
function refreshDescription() {}
function embankmentNames() { return []; }
function fillEmbankmentSelect() {}
function fillVeza() {}
function predloziVezu() {}
function partOf(el) { return el; }
function stani(_, msg) { throw new Error(msg); }

function makeSelect(opts) {
  const options = opts.map(v => ({ value: v, textContent: v }));
  const sel = {
    value: '',
    options,
    appendChild(o) { options.push(o); },
    get selectedOptions() { return options.filter(o => o.value === sel.value); }
  };
  return sel;
}
function makeInput() { return { value: '', focus() {} }; }
function makeRow() {
  const fields = {
    stationing_text: makeInput(),
    name: makeInput(),
    veza: makeSelect(['']),
    on_embankment: makeSelect(['']),
    bank: makeSelect(['', 'L', 'D']),
    stationing_kind: makeSelect(['', 'rkm', 'pkm', 'bkm', 'kkm', 'nkm']),
    novi_vrsta: makeInput(),
    novi_naziv: makeInput(),
  };
  const extra = { hidden: true };
  return {
    dataset: {},
    querySelector(s) {
      const m = /\[data-field=([^\]]+)\]/.exec(s);
      if (m) return fields[m[1]];
      if (s === '[data-role=obj-extra]') return extra;
      return null;
    },
    _fields: fields,
    _extra: extra,
  };
}
let currentPart = null;
const document = {
  createElement() { return { value: '', textContent: '' }; },
  getElementById(id) {
    if (id === 'tpl-obj') return { content: { firstElementChild: { cloneNode: () => makeRow() } } };
    if (id === 'parts_json') return { value: '' };
    return null;
  },
  querySelectorAll(sel) {
    if (sel === '#parts .part-edit') return [currentPart];
    return [];
  }
};
const partsInput = { value: '' };
const naziviInput = { value: '' };
document.getElementById = (id) => {
  if (id === 'tpl-obj') return { content: { firstElementChild: { cloneNode: () => makeRow() } } };
  if (id === 'parts_json') return partsInput;
  if (id === 'nazivi_podrucja') return naziviInput;
  return null;
};

` + zatecena + "\n" + addObj + "\n" + collect + `

function makePart(partKind) {
  const objRows = [];
  const fields = {
    watercourse_code: { value: 'voda-primjer' },
    bank: { value: 'L' },
    stationing_kind: { value: partKind },
    extent: { value: '' },
    description: { value: '' },
    ugrozeno_plana: { value: '' },
    km_from: { value: '' },
    km_to: { value: '' },
    length_km: { value: '' },
  };
  return {
    dataset: { unaligned: '0', stations: '[]', territories: '[]' },
    querySelector(s) {
      const m = /\[data-field=([^\]]+)\]/.exec(s);
      if (m) return fields[m[1]];
      if (s === '[data-role=obj-rows]') return { appendChild(r) { objRows.push(r); } };
      return null;
    },
    querySelectorAll(s) {
      if (s === '.obj-row') return objRows;
      return [];
    },
    _objRows: objRows,
    _fields: fields,
  };
}

function pokreni(sc) {
  currentPart = makePart(sc.partKind || 'rkm');
  const pocetni = sc.novi ? null : { name: 'Propust', stationing_kind: sc.upisana, stationing_text: sc.stariTekst };
  addObject(currentPart, pocetni);
  const row = currentPart._objRows[0];
  const vidljivPriOtvaranju = !row._extra.hidden;
  const izbornikPriOtvaranju = row._fields.stationing_kind.value;
  if (sc.novi) row._fields.name.value = 'Propust';
  // Simulacija upisa tipkovnicom bez blur/change i odmah slanje (collectParts)
  if (sc.noviTekst !== undefined) row._fields.stationing_text.value = sc.noviTekst;
  if (sc.izbor !== undefined) row._fields.stationing_kind.value = sc.izbor;
  if (sc.noviPartKind !== undefined) currentPart._fields.stationing_kind.value = sc.noviPartKind;
  collectParts();
  const parts = JSON.parse(partsInput.value);
  return {
    vidljiv: vidljivPriOtvaranju,
    izbornik: izbornikPriOtvaranju,
    kind: parts[0].objects[0].stationing_kind,
    text: parts[0].objects[0].stationing_text,
  };
}

const slucajevi = [
  { ime: '1 nkm + km nepromijenjen', upisana: 'nkm', stariTekst: 'km 0+300', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'nkm', wantText: 'km 0+300' },
  { ime: '2 nkm + km promijenjen samo broj', upisana: 'nkm', stariTekst: 'km 0+300', noviTekst: 'km 0+450', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'nkm', wantText: 'km 0+450' },
  { ime: '3 nkm + km -> rkm u tekstu', upisana: 'nkm', stariTekst: 'km 0+300', noviTekst: 'rkm 0+300', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'rkm', wantText: 'rkm 0+300' },
  { ime: '4 nkm + km -> samo broj', upisana: 'nkm', stariTekst: 'km 0+300', noviTekst: '0+300', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'nkm', wantText: 'nkm 0+300' },
  { ime: '5 nkm + km + rucno pkm', upisana: 'nkm', stariTekst: 'km 0+300', izbor: 'pkm', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'pkm', wantText: 'km 0+300' },
  { ime: '6 nkm + km + rucno iz oznake', upisana: 'nkm', stariTekst: 'km 0+300', izbor: '', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'km', wantText: 'km 0+300' },
  { ime: '7 nkm + km -> rkm + rucno pkm', upisana: 'nkm', stariTekst: 'km 0+300', noviTekst: 'rkm 0+300', izbor: 'pkm', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'pkm', wantText: 'rkm 0+300' },
  { ime: '8 nkm + bez oznake nepromijenjen', upisana: 'nkm', stariTekst: '0+300', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'nkm', wantText: 'nkm 0+300' },
  { ime: '9 nkm + bez oznake -> pkm u tekstu', upisana: 'nkm', stariTekst: '0+300', noviTekst: 'pkm 0+300', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: 'pkm', wantText: 'pkm 0+300' },
  { ime: '10 nkm + bez oznake + rucno prazno', upisana: 'nkm', stariTekst: '0+300', izbor: '', wantVidljiv: true, wantIzbornik: 'nkm', wantKind: '', wantText: '0+300' },
  { ime: '11 rkm + rkm nepromijenjen', upisana: 'rkm', stariTekst: 'rkm 12+450', wantVidljiv: false, wantIzbornik: '', wantKind: 'rkm', wantText: 'rkm 12+450' },
  { ime: '12 rkm + rkm -> nkm u tekstu', upisana: 'rkm', stariTekst: 'rkm 12+450', noviTekst: 'nkm 12+450', wantVidljiv: false, wantIzbornik: '', wantKind: 'nkm', wantText: 'nkm 12+450' },
  { ime: '13 prazno + km cita iz teksta', upisana: '', stariTekst: 'km 0+300', wantVidljiv: false, wantIzbornik: '', wantKind: 'km', wantText: 'km 0+300' },
  { ime: '14 prazno + bez oznake ostaje prazno', upisana: '', stariTekst: '12+450', wantVidljiv: false, wantIzbornik: '', wantKind: '', wantText: '12+450' },
  { ime: '15 novi objekt + kkm u tekstu', novi: true, noviTekst: 'kkm 5+000', wantVidljiv: true, wantIzbornik: '', wantKind: 'kkm', wantText: 'kkm 5+000' },
  { ime: '16 novi objekt + rucno nkm', novi: true, noviTekst: '5+000', izbor: 'nkm', wantVidljiv: true, wantIzbornik: '', wantKind: 'nkm', wantText: 'nkm 5+000' },
  { ime: '17 km (izvan popisa) + rkm u tekstu cuva km', upisana: 'km', stariTekst: 'rkm 1+000', wantVidljiv: true, wantIzbornik: 'km', wantKind: 'km', wantText: 'rkm 1+000' },
];

console.log(JSON.stringify(slucajevi.map(sc => ({ ime: sc.ime, got: pokreni(sc), want: { vidljiv: sc.wantVidljiv, izbornik: sc.wantIzbornik, kind: sc.wantKind, text: sc.wantText } }))));
`
	skripta := filepath.Join(t.TempDir(), "vrsta_objekta.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	type rezultat struct {
		Vidljiv  bool   `json:"vidljiv"`
		Izbornik string `json:"izbornik"`
		Kind     string `json:"kind"`
		Text     string `json:"text"`
	}
	var ishodi []struct {
		Ime  string   `json:"ime"`
		Got  rezultat `json:"got"`
		Want rezultat `json:"want"`
	}
	if err := json.Unmarshal(izlaz, &ishodi); err != nil {
		t.Fatalf("izlaz skripte: %s, %v", izlaz, err)
	}
	for _, x := range ishodi {
		if x.Got != x.Want {
			t.Errorf("%s:\n got: %+v\nwant: %+v", x.Ime, x.Got, x.Want)
		}
	}
}
