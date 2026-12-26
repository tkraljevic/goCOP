// Proba dvaput „Natrag” (vratiPoslano u app.js, vrijeme u reading_form.html
// i oblik u promet_form.html) s najmanjim lažnim DOM-om. SKRIPTA, VRIJEME i
// SKLADISTE dopisuje Go test iz stvarnih datoteka.
process.env.TZ = "UTC";
let sad = "2026-01-05T10:00:00Z";
const OrigDate = Date;
globalThis.Date = class extends OrigDate {
  constructor(...a) { super(...(a.length ? a : [OrigDate.parse(sad)])); }
  static now() { return OrigDate.parse(sad); }
};

const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) {
    greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli));
  }
};

class Event {
  constructor(type, opts) { this.type = type; this.bubbles = Boolean(opts && opts.bubbles); }
}
class CustomEvent extends Event {
  constructor(type, opts) { super(type, opts); this.detail = opts && opts.detail; }
}

function novaKartica() {
  const spremljeno = new Map();
  const kolacici = new Map();
  const sessionStorage = new Proxy({
    getItem: (k) => (spremljeno.has(k) ? spremljeno.get(k) : null),
    setItem: (k, v) => spremljeno.set(k, String(v)),
    removeItem: (k) => spremljeno.delete(k),
  }, { ownKeys: () => [...spremljeno.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) });
  return { spremljeno, kolacici, sessionStorage, historyState: null };
}

let kartica = novaKartica();
let window = {};
let document = {};
let prozorSlusaci = [];
globalThis.confirm = () => true;

function polje(name, value, vise) {
  const slusaci = {};
  const p = Object.assign({
    name, value, type: "text", checked: false, files: [], dataset: {}, atributi: {},
    form: null, id: "", onchange: null,
    closest() { return null; },
    hasAttribute(a) { return a in this.atributi; },
    getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    addEventListener(v, s) { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent(e) {
      (slusaci[e.type] || []).forEach((s) => s(e));
      if (e.type === "change" && typeof this.onchange === "function") this.onchange();
      if (e.bubbles && this.form) this.form._javi(e.type, e);
    },
  }, vise);
  return Object.assign(p, {
    defaultValue: p.defaultValue === undefined ? p.value : p.defaultValue,
    defaultChecked: p.defaultChecked === undefined ? p.checked : p.defaultChecked,
  });
}

function obrazac(action, elements, atributi) {
  const slusaci = {};
  const javi = (v, e) => (slusaci[v] || []).forEach((s) => s(e));
  const atr = Object.assign({ action }, atributi);
  const f = {
    elements, dataset: {}, contains: () => false,
    _javi: javi,
    hasAttribute: (a) => a in atr,
    getAttribute: (a) => (a in atr ? atr[a] : null),
    setAttribute: (a, v) => { atr[a] = v; },
    addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent: (e) => javi(e.type, e),
    upisi(p, v) {
      p.value = v;
      p.dispatchEvent(new Event("input", { bubbles: true }));
    },
    promijeni(p, v) {
      p.value = v;
      p.dispatchEvent(new Event("change", { bubbles: true }));
    },
    posalji(odgovorKolacic = "1") {
      const ev = { defaultPrevented: false, submitter: null, preventDefault() { this.defaultPrevented = true; } };
      javi("submit", ev);
      if (ev.defaultPrevented) return null;
      const slanje = new URL(f.getAttribute("action"), "http://127.0.0.1").searchParams.get("slanje");
      if (odgovorKolacic && slanje) kartica.kolacici.set("gocop_slanje_" + slanje, odgovorKolacic);
      return slanje;
    },
  };
  elements.forEach((p) => { p.form = f; });
  return f;
}

function otvoriStranicu(put, osoba, obrasci, natrag, initStranice) {
  prozorSlusaci = [];
  const [pathname, upit] = put.split("?");
  const history = {
    state: natrag ? structuredClone(natrag) : null,
    replaceState(s) {
      this.state = s ? structuredClone(s) : null;
      kartica.historyState = this.state;
    },
  };
  kartica.historyState = history.state;
  const poId = {};
  obrasci.forEach((f) => f.elements.forEach((p) => { if (p.id) poId[p.id] = p; }));
  window = {
    sessionStorage: kartica.sessionStorage,
    history,
    confirm: () => true,
    crypto: globalThis.crypto,
    setTimeout: (s) => s(),
    addEventListener: (v, s) => { if (v === "pageshow") prozorSlusaci.push(s); },
    location: { href: "http://127.0.0.1" + put, protocol: "http:", pathname, search: upit ? "?" + upit : "", replace() {} },
  };
  const vrh = [];
  document = {
    readyState: "complete",
    activeElement: null,
    get cookie() { return [...kartica.kolacici].map(([k, v]) => k + "=" + v).join("; "); },
    set cookie(v) { if (/Max-Age=0/.test(v)) kartica.kolacici.delete(v.split("=")[0]); },
    body: { dataset: { osoba } },
    querySelectorAll: (sel) => {
      if (sel === "form[data-zadrzi-upisano]") return obrasci;
      return [];
    },
    querySelector: (sel) => {
      if (sel === "input[name=vrsta]:checked") {
        for (const f of obrasci) {
          const r = f.elements.find((p) => p.name === "vrsta" && p.checked);
          if (r) return r;
        }
        return null;
      }
      if (/naziv-stranice|alert-danger|bez-obrasca/.test(sel)) return null;
      return { prepend: (e) => vrh.push(e) };
    },
    createElement: () => ({ append() {}, addEventListener() {}, remove() {}, scrollIntoView() {} }),
    getElementById: (id) => poId[id] || null,
  };
  // Stvarni inline skript stranice izvršava se prije defer app.js
  if (initStranice) initStranice(poId);
  SKRIPTA();
  return { vrh, history };
}

function novoOcitanje(oznaka, razina, vrijeme, defaultVrijeme, ocitao, dodatnoOznake) {
  const p = {
    oznaka: polje("oznaka_obrasca", oznaka, { type: "hidden", atributi: Object.assign({ "data-zadrzi": "" }, dodatnoOznake) }),
    station: polje("station_id", "st-1", { type: "hidden" }),
    razina: polje("level_cm", razina, { id: "level_cm", defaultValue: "" }),
    vrijeme: polje("measured_at", vrijeme, { id: "measured_at", type: "datetime-local", defaultValue: defaultVrijeme, dataset: { zadano: defaultVrijeme } }),
    ocitao: polje("observer", ocitao, { id: "observer", defaultValue: "" }),
  };
  const f = obrazac("/readings/create", Object.values(p), { "data-zapis": "novo ocitanje st-1 " });
  return { p, f };
}

// 1. Dvaput „Natrag” na očitanju: pošalje -> Natrag -> promijeni tipkovnicom bez izlaska -> pošalje -> opet Natrag
{
  kartica = novaKartica();
  sad = "2026-01-05T10:00:00Z";
  const prvi = novoOcitanje("o1", "", "2026-01-05T10:00", "2026-01-05T10:00", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [prvi.f], null, () => VRIJEME());
  prvi.f.upisi(prvi.p.razina, "120");
  prvi.f.upisi(prvi.p.ocitao, "Ivan");
  sad = "2026-01-05T10:01:00Z";
  prvi.f.posalji("1");
  const stanje1 = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // 1. Natrag u 10:05: preglednik vrati level_cm=120, staro vrijeme 10:01, ali isprazni observer (autocomplete=off)
  sad = "2026-01-05T10:05:00Z";
  const drugi = novoOcitanje("o2", "120", "2026-01-05T10:01", "2026-01-05T10:05", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [drugi.f], stanje1, () => VRIJEME());
  jednako("1. Natrag vrati Očitao", drugi.p.ocitao.value, "Ivan");
  jednako("1. Natrag vrati poslano vrijeme", drugi.p.vrijeme.value, "2026-01-05T10:01");

  // Promjena tipkovnicom bez izlaska iz polja (samo input), pa odmah slanje u 10:06
  drugi.f.upisi(drugi.p.razina, "125");
  jednako("nakon izmjene vrijeme skoči na sada", drugi.p.vrijeme.value, "2026-01-05T10:05");
  sad = "2026-01-05T10:06:00Z";
  drugi.f.posalji("1");
  // Zakašnjeli change pri napuštanju polja na odlasku sa stranice ne smije pokvariti poslano
  drugi.p.razina.dispatchEvent(new Event("change", { bubbles: true }));
  const stanje2 = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // 2. Natrag u 10:10: preglednik u form-restore drži staro vrijeme (10:01) i prazan observer (autocomplete=off)
  sad = "2026-01-05T10:10:00Z";
  const treci = novoOcitanje("o3", "125", "2026-01-05T10:01", "2026-01-05T10:10", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [treci.f], stanje2, () => VRIJEME());
  jednako("2. Natrag vrati zadnje poslano vrijeme", treci.p.vrijeme.value, "2026-01-05T10:06");
  jednako("2. Natrag zadrži Očitao", treci.p.ocitao.value, "Ivan");
  jednako("2. Natrag vrati zadnji vodostaj", treci.p.razina.value, "125");
  // I ponovna izmjena poslije 2. Natrag opet osvježi programsko vrijeme na 10:10
  treci.f.upisi(treci.p.razina, "130");
  jednako("izmjena poslije 2. Natrag osvježi vrijeme na sada", treci.p.vrijeme.value, "2026-01-05T10:10");
}

// 2. Dvaput „Natrag” kad preglednik vrati stranicu iz bfcache (pageshow persisted)
{
  kartica = novaKartica();
  sad = "2026-01-05T10:00:00Z";
  const f = novoOcitanje("b1", "", "2026-01-05T10:00", "2026-01-05T10:00", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [f.f], null, () => VRIJEME());
  f.f.upisi(f.p.razina, "120");
  f.f.upisi(f.p.ocitao, "Ivan");
  sad = "2026-01-05T10:01:00Z";
  f.f.posalji("1");
  kartica.spremljeno.clear(); // iduća stranica potrošila odgovor

  // 1. Natrag iz bfcache u 10:05
  sad = "2026-01-05T10:05:00Z";
  prozorSlusaci.forEach((s) => s({ persisted: true }));
  f.f.upisi(f.p.razina, "125");
  jednako("bfcache 1. izmjena osvježi vrijeme", f.p.vrijeme.value, "2026-01-05T10:05");
  sad = "2026-01-05T10:06:00Z";
  f.f.posalji("1");
  f.p.razina.dispatchEvent(new Event("change", { bubbles: true }));
  kartica.spremljeno.clear();

  // 2. Natrag iz bfcache u 10:10
  sad = "2026-01-05T10:10:00Z";
  prozorSlusaci.forEach((s) => s({ persisted: true }));
  jednako("bfcache 2. Natrag čuva zadnje vrijeme", f.p.vrijeme.value, "2026-01-05T10:06");
  jednako("bfcache 2. Natrag čuva Očitao", f.p.ocitao.value, "Ivan");
  f.f.upisi(f.p.razina, "130");
  jednako("bfcache izmjena nakon 2. Natrag osvježi vrijeme", f.p.vrijeme.value, "2026-01-05T10:10");
}

// 3. Dvaput „Natrag” preko greške potrošene oznake (?potrosena=o1&error=...)
{
  kartica = novaKartica();
  sad = "2026-01-05T10:00:00Z";
  const prvi = novoOcitanje("p1", "", "2026-01-05T10:00", "2026-01-05T10:00", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [prvi.f], null, () => VRIJEME());
  prvi.f.upisi(prvi.p.razina, "120");
  prvi.f.upisi(prvi.p.ocitao, "Ivan");
  sad = "2026-01-05T10:01:00Z";
  prvi.f.posalji("1");
  const st1 = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // 1. Natrag -> promijeni -> pošalje -> server odbije staru oznaku p1
  sad = "2026-01-05T10:05:00Z";
  const drugi = novoOcitanje("p2", "120", "2026-01-05T10:01", "2026-01-05T10:05", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [drugi.f], st1, () => VRIJEME());
  drugi.f.upisi(drugi.p.razina, "125");
  sad = "2026-01-05T10:06:00Z";
  drugi.f.posalji("0");
  // Stranica s greškom potrošene oznake: vratiUpisano vrati 125, 10:06, Ivan i zadrži novu oznaku p3
  const sGreskom = novoOcitanje("p3", "", "2026-01-05T10:06", "2026-01-05T10:06", "", { "data-potroseno": "p1" });
  otvoriStranicu("/readings/new?station=st-1&potrosena=p1&error=vec", "pero", [sGreskom.f], null, () => VRIJEME());
  jednako("nakon greške potrošene oznake ostane Ivan i 10:06", [sGreskom.p.oznaka.value, sGreskom.p.razina.value, sGreskom.p.vrijeme.value, sGreskom.p.ocitao.value], ["p3", "125", "2026-01-05T10:06", "Ivan"]);
  // Osoba pošalje s nove oznake p3 u 10:07 (vrijeme ostaje 10:06 jer je vraćeno upisano)
  sad = "2026-01-05T10:07:00Z";
  sGreskom.f.posalji("1");
  const stGreska = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // Natrag na tu stranicu u 10:15 i nova izmjena: programsko vrijeme se i dalje osvježi na 10:15
  sad = "2026-01-05T10:15:00Z";
  const opet = novoOcitanje("p4", "125", "2026-01-05T10:01", "2026-01-05T10:15", "");
  otvoriStranicu("/readings/new?station=st-1&potrosena=p1&error=vec", "pero", [opet.f], stGreska, () => VRIJEME());
  jednako("Natrag nakon 2. spremanja vrati 10:06 i Ivan", [opet.p.vrijeme.value, opet.p.ocitao.value], ["2026-01-05T10:06", "Ivan"]);
  opet.f.upisi(opet.p.razina, "140");
  jednako("nova izmjena osvježi programsko vrijeme na 10:15", opet.p.vrijeme.value, "2026-01-05T10:15");
}

// 4. Zahvat u skladištu (promet_form.html): izbor „napunjeno” (PUNJENO) ne smije nestati na „Natrag” ni dvaput „Natrag”
{
  function zahvat(oznaka, vrstaChecked, oblikVal, kolicinaVal) {
    const primka = polje("vrsta", "PRIMKA", { type: "radio", checked: vrstaChecked === "PRIMKA", defaultChecked: true });
    const izdano = polje("vrsta", "IZDANO", { type: "radio", checked: vrstaChecked === "IZDANO", defaultChecked: false });
    const oblik = polje("oblik", oblikVal, {
      id: "oblik",
      options: [
        { value: "PRAZNO", defaultSelected: true },
        { value: "PUNJENO", defaultSelected: false },
        { value: "NEISPRAVNO", defaultSelected: false },
      ],
    });
    const kolicina = polje("kolicina", kolicinaVal, { id: "kolicina", defaultValue: "" });
    const ozn = polje("oznaka_obrasca", oznaka, { type: "hidden", atributi: { "data-zadrzi": "" } });
    const f = obrazac("/sredstva/skladista/sk-1/promet", [primka, izdano, oblik, kolicina, ozn]);
    const vrstaIzbor = { id: "vrsta-izbor", value: vrstaChecked };
    const povezi = () => {
      // Stvarni zadaniOblik iz promet_form.html (pokaziPolja zamijenjen praznom funkcijom)
      const fn = SKLADISTE(vrstaIzbor, oblik);
      primka.onchange = fn;
      izdano.onchange = fn;
    };
    return { p: { primka, izdano, oblik, kolicina, ozn }, f, povezi };
  }

  kartica = novaKartica();
  const z1 = zahvat("z1", "PRIMKA", "PRAZNO", "");
  otvoriStranicu("/sredstva/skladista/sk-1/promet/novo", "pero", [z1.f], null, z1.povezi);
  z1.f.promijeni(z1.p.oblik, "PUNJENO");
  z1.f.upisi(z1.p.kolicina, "500");
  z1.f.posalji("1");
  const stZ1 = structuredClone(kartica.historyState);
  otvoriStranicu("/sredstva/skladista/sk-1", "pero", [], null);

  // 1. Natrag: preglednik vratio PRIMKA (== defaultChecked) i PUNJENO (!= defaultSelected)
  const z2 = zahvat("z2", "PRIMKA", "PUNJENO", "500");
  otvoriStranicu("/sredstva/skladista/sk-1/promet/novo", "pero", [z2.f], stZ1, z2.povezi);
  jednako("zahvat 1. Natrag čuva napunjeno", z2.p.oblik.value, "PUNJENO");

  // Promijeni količinu, opet pošalji -> 2. Natrag (preglednik vratio PRAZNO iz defaulta)
  z2.f.upisi(z2.p.kolicina, "600");
  z2.f.posalji("1");
  const stZ2 = structuredClone(kartica.historyState);
  otvoriStranicu("/sredstva/skladista/sk-1", "pero", [], null);

  const z3 = zahvat("z3", "PRIMKA", "PRAZNO", "600");
  otvoriStranicu("/sredstva/skladista/sk-1/promet/novo", "pero", [z3.f], stZ2, z3.povezi);
  jednako("zahvat 2. Natrag čuva napunjeno i novu količinu", [z3.p.oblik.value, z3.p.kolicina.value], ["PUNJENO", "600"]);
}

// 5. „Natrag” bez izmjene, zatvorena kartica, druga osoba i više kartica istog obrasca
{
  // Kartica A (pero)
  const kartA = novaKartica();
  kartica = kartA;
  sad = "2026-01-05T10:00:00Z";
  const a1 = novoOcitanje("a1", "", "2026-01-05T10:00", "2026-01-05T10:00", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [a1.f], null, () => VRIJEME());
  a1.f.upisi(a1.p.razina, "120");
  a1.f.upisi(a1.p.ocitao, "Ivan");
  sad = "2026-01-05T10:01:00Z";
  a1.f.posalji("1");
  const stA = structuredClone(kartA.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // Kartica B (isti obrazac, druga kartica istog korisnika)
  const kartB = novaKartica();
  kartica = kartB;
  sad = "2026-01-05T10:03:00Z";
  const b1 = novoOcitanje("b1", "", "2026-01-05T10:03", "2026-01-05T10:03", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [b1.f], null, () => VRIJEME());
  b1.f.upisi(b1.p.razina, "250");
  b1.f.upisi(b1.p.ocitao, "Marko");
  b1.f.posalji("1");
  const stB = structuredClone(kartB.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  // Natrag bez izmjene u Kartici A
  kartica = kartA;
  sad = "2026-01-05T10:05:00Z";
  const aNatrag = novoOcitanje("a2", "120", "2026-01-05T10:05", "2026-01-05T10:05", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [aNatrag.f], stA, () => VRIJEME());
  jednako("Kartica A Natrag bez izmjene", [aNatrag.p.oznaka.value, aNatrag.p.razina.value, aNatrag.p.vrijeme.value, aNatrag.p.ocitao.value], ["a1", "120", "2026-01-05T10:01", "Ivan"]);

  // Natrag bez izmjene u Kartici B (ne smije dobiti podatke Kartice A)
  kartica = kartB;
  const bNatrag = novoOcitanje("b2", "250", "2026-01-05T10:05", "2026-01-05T10:05", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [bNatrag.f], stB, () => VRIJEME());
  jednako("Kartica B Natrag neovisna od A", [bNatrag.p.oznaka.value, bNatrag.p.razina.value, bNatrag.p.vrijeme.value, bNatrag.p.ocitao.value], ["b1", "250", "2026-01-05T10:03", "Marko"]);

  // Natrag pa zatvorena kartica -> nova kartica nema ništa
  kartica = novaKartica();
  const cNovi = novoOcitanje("c1", "", "2026-01-05T10:08", "2026-01-05T10:08", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [cNovi.f], null, () => VRIJEME());
  jednako("zatvorena kartica daje svjež obrazac", [cNovi.p.oznaka.value, cNovi.p.razina.value, cNovi.p.vrijeme.value, cNovi.p.ocitao.value], ["c1", "", "2026-01-05T10:08", ""]);

  // Druga osoba na istom računalu (ana u kartici u kojoj je bio pero): ne smije vidjeti tuđi unos
  kartica = kartA;
  const ana = novoOcitanje("ana1", "", "2026-01-05T10:09", "2026-01-05T10:09", "");
  const resAna = otvoriStranicu("/readings/new?station=st-1", "ana", [ana.f], Object.assign({ listanje: 1 }, stA), () => VRIJEME());
  jednako("druga osoba ne dobije tuđi unos", [ana.p.oznaka.value, ana.p.razina.value, ana.p.vrijeme.value, ana.p.ocitao.value], ["ana1", "", "2026-01-05T10:09", ""]);
  jednako("druga osoba nema poruku tuđeg slanja", resAna.vrh.length, 0);
  jednako("tuđe poslano je izbrisano iz povijesti, ostalo sačuvano", resAna.history.state, { listanje: 1 });
}

// 6. Ručno vrijeme putem samog change (mobilni datetime-local) i izmjena samog polja Očitao
{
  kartica = novaKartica();
  sad = "2026-01-05T10:00:00Z";
  const r1 = novoOcitanje("r1", "", "2026-01-05T10:00", "2026-01-05T10:00", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [r1.f], null, () => VRIJEME());
  r1.f.upisi(r1.p.razina, "110");
  r1.f.upisi(r1.p.ocitao, "Ivan");
  r1.f.promijeni(r1.p.vrijeme, "2026-01-05T08:30");
  r1.f.posalji("1");
  const stR1 = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  sad = "2026-01-05T10:12:00Z";
  const r2 = novoOcitanje("r2", "110", "2026-01-05T10:12", "2026-01-05T10:12", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [r2.f], stR1, () => VRIJEME());
  jednako("ručno vrijeme i Očitao vraćeni", [r2.p.vrijeme.value, r2.p.ocitao.value], ["2026-01-05T08:30", "Ivan"]);
  // Promijeni samo Očitao u Marko bez izlaska iz polja i odmah pošalje: ručno vrijeme ostaje 08:30
  r2.f.upisi(r2.p.ocitao, "Marko");
  jednako("ručno vrijeme se ne pregazi pri izmjeni", r2.p.vrijeme.value, "2026-01-05T08:30");
  r2.f.posalji("1");
  const stR2 = structuredClone(kartica.historyState);
  otvoriStranicu("/readings/station/st-1", "pero", [], null);

  sad = "2026-01-05T10:20:00Z";
  const r3 = novoOcitanje("r3", "110", "2026-01-05T10:00", "2026-01-05T10:20", "");
  otvoriStranicu("/readings/new?station=st-1", "pero", [r3.f], stR2, () => VRIJEME());
  jednako("2. Natrag vrati novo Očitao (Marko) i ručno vrijeme", [r3.p.vrijeme.value, r3.p.ocitao.value], ["2026-01-05T08:30", "Marko"]);
}

if (greske.length) {
  console.error(greske.join("\n"));
  process.exit(1);
}
console.log("sve u redu");
