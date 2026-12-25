package web

import (
	"io/fs"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Novi obrazac zahvata i nove prijave označava zadani datum atributom
// data-zadano kako bi ga program osvježio kad se poslije „Natrag” mijenja
// idućeg dana; ponovljeni obrazac s greškom i postojeći nacrt prijave to ne
// dobivaju, da datum koji je upisala osoba ostane nedirnut.
func TestObrazacDatumaImaZadanoSamoZaNoviZapis(t *testing.T) {
	dan := time.Date(2026, 12, 20, 0, 0, 0, 0, models.Zagreb)
	osnova := MtsPageData{
		CurrentUser:  &models.User{FullName: "Ana Anić"},
		Permissions:  &models.UserPermissions{IsGlobalAdmin: true},
		Skladiste:    &models.Skladiste{ID: "sk-1", Naziv: "Skladište Primjerovo", Sektor: "P"},
		VrstePrometa: models.VrstePrometa,
		Danas:        "2026-12-20",
		Zahvat:       service.Zahvat{Vrsta: models.PrometPrimka, Datum: dan, Oblik: models.OblikPrazno},
	}
	noviPromet := iscrtaj(t, "promet_form.html", osnova)
	if !strings.Contains(noviPromet, `id="datum" name="datum" class="form-control" value="2026-12-20" max="2026-12-20" data-zadano="2026-12-20"`) {
		t.Errorf("novi obrazac zahvata mora imati data-zadano na datumu:\n%s", izmedju(noviPromet, `id="datum"`, ">"))
	}
	osnova.VratiUpisano = true
	ponovljenPromet := iscrtaj(t, "promet_form.html", osnova)
	if strings.Contains(izmedju(ponovljenPromet, `id="datum"`, ">"), "data-zadano") {
		t.Errorf("ponovljeni obrazac zahvata s upisanim ne smije imati data-zadano:\n%s", izmedju(ponovljenPromet, `id="datum"`, ">"))
	}

	prijavaOsnova := PrijavePageData{
		CurrentUser: &models.User{FullName: "Ivo Ivić"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Vrste:       models.VrstePrijava,
		Danas:       "2026-12-20",
		Prijava:     &models.PrijavaSTerena{Vrsta: models.PrijavaObavijest, Datum: dan},
	}
	novaPrijava := iscrtaj(t, "prijava_form.html", prijavaOsnova)
	if !strings.Contains(novaPrijava, `id="datum" name="datum" value="2026-12-20" max="2026-12-20" data-zadano="2026-12-20"`) {
		t.Errorf("nova prijava mora imati data-zadano na datumu:\n%s", izmedju(novaPrijava, `id="datum"`, ">"))
	}
	prijavaOsnova.Prijava = &models.PrijavaSTerena{ID: "nacrt-1", Vrsta: models.PrijavaObavijest, Datum: dan}
	nacrtPrijava := iscrtaj(t, "prijava_form.html", prijavaOsnova)
	if strings.Contains(izmedju(nacrtPrijava, `id="datum"`, ">"), "data-zadano") {
		t.Errorf("postojeći nacrt prijave ne smije imati data-zadano:\n%s", izmedju(nacrtPrijava, `id="datum"`, ">"))
	}
}

// Kad se drugi dan gumbom „Natrag” vrati na već poslan obrazac (zahvat ili
// prijava), datum koji je upisao program osvježi se na današnji čim osoba
// krene mijenjati obrazac za novi upis; datum koji je upisala osoba ostaje. Pri
// slanju se datum ne mijenja.
func TestProgramskiDatumPoslijeNatrag(t *testing.T) {
	b, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]

	kod := `
process.env.TZ = 'UTC';
let sad = '2026-01-05T10:00:00Z';
const OrigDate = Date;
globalThis.Date = class extends OrigDate {
  constructor(...a) { super(...(a.length ? a : [OrigDate.parse(sad)])); }
  static now() { return OrigDate.parse(sad); }
};
class Event { constructor(type) { this.type = type; } }
class CustomEvent extends Event { constructor(type, opts) { super(type); this.detail = opts && opts.detail; } }
const spremljeno = new Map();
const kolacici = new Map();
const sessionStorage = new Proxy({
  getItem: (k) => (spremljeno.has(k) ? spremljeno.get(k) : null),
  setItem: (k, v) => spremljeno.set(k, String(v)),
  removeItem: (k) => spremljeno.delete(k),
}, { ownKeys: () => [...spremljeno.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) });

function polje(name, value, vise) {
  const slusaci = {};
  const p = Object.assign({
    name, value, type: 'text', checked: false, files: [], dataset: {}, atributi: {},
    closest() { return null; },
    hasAttribute(a) { return a in this.atributi; },
    getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    addEventListener(v, s) { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent(e) { (slusaci[e.type] || []).forEach((s) => s(e)); },
  }, vise);
  return Object.assign(p, { defaultValue: p.defaultValue === undefined ? p.value : p.defaultValue, defaultChecked: p.checked });
}

function obrazac(action, elements) {
  const slusaci = {}, atributi = { action };
  const javi = (v, e) => (slusaci[v] || []).forEach((s) => s(e));
  const f = {
    elements, dataset: {}, contains: () => false,
    hasAttribute: (a) => a in atributi,
    getAttribute: (a) => (a in atributi ? atributi[a] : null),
    setAttribute: (a, v) => { atributi[a] = v; },
    addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent: (e) => javi(e.type, e),
    upisi(p, v) { p.value = v; p.dispatchEvent(new Event('input')); javi('input', {}); },
    posalji() {
      javi('submit', { defaultPrevented: false, submitter: null });
      const slanje = new URL(f.getAttribute('action'), 'http://127.0.0.1').searchParams.get('slanje');
      if (slanje) kolacici.set('gocop_slanje_' + slanje, '1');
    },
  };
  return f;
}

let window = { sessionStorage }, document = {};
function otvori(put, obrasci, natrag) {
  const [pathname, upit] = put.split('?');
  const history = { state: natrag ? structuredClone(natrag) : null, replaceState(s) { this.state = structuredClone(s); } };
  window = {
    sessionStorage, history, confirm: () => true, crypto: globalThis.crypto,
    setTimeout: (s) => s(), addEventListener() {},
    location: { href: 'http://127.0.0.1' + put, protocol: 'http:', pathname, search: upit ? '?' + upit : '', replace() {} },
  };
  document = {
    readyState: 'complete', activeElement: null,
    get cookie() { return [...kolacici].map(([k, v]) => k + '=' + v).join('; '); },
    set cookie(v) { if (/Max-Age=0/.test(v)) kolacici.delete(v.split('=')[0]); },
    body: { dataset: { osoba: 'pero' } },
    querySelectorAll: () => obrasci,
    querySelector: (s) => (/naziv-stranice|alert-danger|bez-obrasca/.test(s) ? null : { prepend() {} }),
    createElement: () => ({ append() {}, addEventListener() {}, remove() {}, scrollIntoView() {} }),
    getElementById: () => null,
  };
  SKRIPTA();
}

function napraviObrazac(oznaka, dan, tekst) {
  const o = polje('oznaka_obrasca', oznaka, { type: 'hidden', atributi: { 'data-zadrzi': '' } });
  const d = polje('datum', dan, { type: 'date', max: dan, dataset: { zadano: dan } });
  const t = polje('naslov', tekst, { defaultValue: '' });
  return { o, d, t, f: obrazac('/prijave', [o, d, t]) };
}

function SKRIPTA() {
` + pamti + `
initZadrziUpisano();
}

function probajNatrag(priSlanju, naPovratku) {
  spremljeno.clear();
  kolacici.clear();
  sad = '2026-01-05T10:00:00Z';
  const prvi = napraviObrazac('o1', '2026-01-05', '');
  otvori('/prijave/nova', [prvi.f]);
  prvi.f.upisi(prvi.t, 'Rampa');
  priSlanju(prvi);
  prvi.f.posalji();
  const natrag = window.history.state;
  otvori('/prijave/1', []);

  // Drugi dan gumbom „Natrag” na već poslan obrazac
  sad = '2026-01-06T08:00:00Z';
  const drugi = napraviObrazac('o2', '2026-01-06', 'Rampa');
  let promjenaDatuma = 0;
  drugi.d.addEventListener('change', () => { promjenaDatuma++; });
  otvori('/prijave/nova', [drugi.f], natrag);
  const odmah = drugi.d.value;
  promjenaDatuma = 0;
  naPovratku(drugi);
  return odmah + ' -> ' + drugi.d.value + ' (max ' + drugi.d.max + ', change ' + promjenaDatuma + ')';
}

console.log('programski: ' + probajNatrag(() => {}, (s) => s.f.upisi(s.t, 'Nova rampa')));
console.log('upisano ranije: ' + probajNatrag((s) => s.f.upisi(s.d, '2026-01-03'), (s) => s.f.upisi(s.t, 'Nova rampa')));
console.log('upisano isti dan: ' + probajNatrag((s) => s.f.upisi(s.d, '2026-01-05'), (s) => s.f.upisi(s.t, 'Nova rampa')));
console.log('promijenjeno rukom: ' + probajNatrag(() => {}, (s) => s.f.upisi(s.d, '2026-01-02')));

// Obrazac otvoren preko ponoći šalje dan koji na njemu piše
spremljeno.clear();
kolacici.clear();
sad = '2026-01-05T23:50:00Z';
const nocni = napraviObrazac('o3', '2026-01-05', '');
otvori('/prijave/nova', [nocni.f]);
nocni.f.upisi(nocni.t, 'Noćni obilazak');
sad = '2026-01-06T00:10:00Z';
nocni.f.posalji();
console.log('preko ponoci: ' + nocni.d.value + ' (max ' + nocni.d.max + ')');
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"programski: 2026-01-05 -> 2026-01-06 (max 2026-01-06, change 1)",
		"upisano ranije: 2026-01-03 -> 2026-01-03 (max 2026-01-06, change 0)",
		"upisano isti dan: 2026-01-05 -> 2026-01-05 (max 2026-01-06, change 0)",
		"promijenjeno rukom: 2026-01-05 -> 2026-01-02 (max 2026-01-06, change 0)",
		"preko ponoci: 2026-01-05 (max 2026-01-05)",
	})
}
