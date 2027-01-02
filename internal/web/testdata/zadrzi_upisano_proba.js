// Proba pamćenja upisanog (initZadrziUpisano u app.js) s najmanjim lažnim
// DOM-om. SKRIPTA je kod iz app.js, a PRIJAVA iz prijava.js, koje dopiše test. Spremište kartice
// preživi otvaranje nove stranice, a obrazac nastaje iznova.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

const spremljeno = new Map();
let otvoreno = "", odgovor = true, prozor = [], puno = false;
// kolacici su odgovori programa na slanje, a program je ono što odgovara:
// „1” primljeno, „0” odbijeno uz poruku, „2” istekla prijava, prazno kad odgovor ne stigne
const kolacici = new Map();
let pise = false; // osoba je već u polju obrasca
let vraceno = []; // događaji koje je obrazac dobio poslije vraćanja
let bezObrasca = null; // naslov dokumenta čiji se obrazac više ne otvara
let program = "1";
const oznaka = (adresa) => new URL(adresa, "http://127.0.0.1").searchParams.get("slanje");
const sessionStorage = new Proxy({
  getItem: (k) => (spremljeno.has(k) ? spremljeno.get(k) : null), setItem: (k, v) => { if (puno) throw new Error("puno"); spremljeno.set(k, String(v)); }, removeItem: (k) => spremljeno.delete(k),
}, { ownKeys: () => [...spremljeno.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) });
class Event { constructor(vrsta) { this.type = vrsta; } }
let window = { sessionStorage }, document = { querySelector: () => null, getElementById: () => null };
const sklopljeno = () => ({ open: false, parentElement: { closest: () => null } });

function polje(name, value, vise) {
  const p = Object.assign({ name, value, type: "text", checked: false, files: [], slusaci: [], atributi: {},
    details: null, closest() { return this.details; },
    hasAttribute(a) { return a in this.atributi; }, getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    dispatchEvent() { this.slusaci.forEach((s) => s(this)); } }, vise);
  return Object.assign(p, { defaultValue: p.defaultValue === undefined ? p.value : p.defaultValue, defaultChecked: p.checked });
}
const sAtributima = (e, atributi) => Object.assign(e, { getAttribute: (a) => (a in atributi ? atributi[a] : null), setAttribute: (a, v) => { atributi[a] = v; } });
function obrazac(action, elements, atributi) {
  const slusaci = {}, javi = (v, e) => (slusaci[v] || []).forEach((s) => s(e));
  const f = sAtributima({ elements, dataset: {}, contains: () => pise, hasAttribute: (a) => a in (atributi || {}), dispatchEvent: (e) => vraceno.push([e.type, Object.keys(e.detail).length]), addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); } }, { ...atributi, action });
  f.upisi = (p, v) => { p.value = v; javi("input", {}); };
  f.posalji = (zaustavljeno, gumb) => {
    javi("submit", { defaultPrevented: Boolean(zaustavljeno), submitter: typeof gumb === "string" ? sAtributima({ name: gumb }, {}) : gumb });
    const slanje = oznaka((gumb && gumb.getAttribute && gumb.getAttribute("formaction")) || f.getAttribute("action"));
    if (program && slanje) kolacici.set("gocop_slanje_" + slanje, program);
    return slanje;
  };
  return f;
}
// naslov stranice, kao data-naziv-stranice: na nacrtu b ga nema
const naslov = (put) => (/\/b\//.test(put) ? null : { getAttribute: () => (/vodocuvar/.test(put) ? "Dnevni list" : ""), textContent: " Nacrt \n prijave " });
const BEZ_SATA = (t) => t.replace(/\d\d:\d\d/, "SAT");
// otvori izvrši skriptu na novoj stranici i vrati što je dodala na vrh; natrag je
// ono što je uz stranicu ostalo u povijesti kartice kad se na nju vraća
function otvori(put, osoba, obrasci, natrag) {
  const vrh = [];
  prozor = [];
  const [pathname, upit] = put.split("?");
  const history = { state: natrag || null, replaceState(s) { this.state = structuredClone(s); } };
  window = { sessionStorage, history, confirm: () => odgovor, crypto: globalThis.crypto, setTimeout: (s) => s(), addEventListener: (v, s) => prozor.push(s), location: { href: "http://127.0.0.1" + put, protocol: "http:", pathname, search: upit ? "?" + upit : "", replace: (kamo) => { otvoreno = kamo; } } };
  document = {
    readyState: "complete", activeElement: null,
    get cookie() { return ["gocop_drugo=1", ...[...kolacici].map(([k, v]) => k + "=" + v)].join("; "); },
    set cookie(v) { if (/Max-Age=0/.test(v)) kolacici.delete(v.split("=")[0]); },
    body: { dataset: { osoba } }, querySelectorAll: () => obrasci, querySelector: (s) => (/bez-obrasca/.test(s) ? bezObrasca : /naziv-stranice/.test(s) ? naslov(pathname) : /alert-danger/.test(s) ? (upit && /error/.test(upit) ? { textContent: "Zadatak nije spremljen", after() {}, append: (...e) => vrh.push(...e) } : null) : { prepend: (e) => vrh.push(e) }),
    createElement: () => ({ dijelovi: [], append(...e) { this.dijelovi.push(...e); }, addEventListener(v, r) { this.klik = r; }, remove() { this.maknuto = true; }, scrollIntoView() { this.dovedeno = true; } }),
    getElementById: () => null,
  };
  SKRIPTA();
  return vrh;
}
const nacrt = (id) => {
  const napomene = [];
  const p = {
    id: polje("id", id, { type: "hidden" }), naslov: polje("naslov", ""), lozinka: polje("lozinka", "", { type: "password" }),
    obavijest: polje("vrsta", "OBAVIJEST", { type: "radio", checked: true }), prijava: polje("vrsta", "PRIJAVA", { type: "radio" }),
    redak1: polje("redak", ""), redak2: polje("redak", ""), sklopljen: polje("dionica", "", { details: sklopljeno() }), nedirnut: polje("vaznost", "", { details: sklopljeno() }),
    redci: polje("redci", "[]", { type: "hidden", atributi: { "data-zadrzi": "" } }),
    sat: polje("sat", "stari", { type: "hidden" }),
    slike: polje("slike", "", { type: "file", parentElement: { before: (e) => napomene.push(e.textContent) } }),
  };
  return { p, napomene, f: obrazac("/prijave", Object.values(p)) };
};
const upisi = (n) => {
  n.p.naslov.value = "Oštećena rampa"; n.p.lozinka.value = "tajna"; n.p.prijava.checked = true; n.p.obavijest.checked = false;
  n.p.redak1.value = "prvi"; n.p.redak2.value = "drugi"; n.p.sklopljen.value = "P.1.1"; n.p.redci.value = "[1,2]"; n.p.sat.value = "novi"; n.p.slike.files = [1, 2];
  n.f.posalji();
};
const stanje = (n) => [n.p.naslov.value, n.p.lozinka.value, n.p.prijava.checked, n.p.obavijest.checked, n.p.redak1.value, n.p.redak2.value, n.p.redci.value, n.p.sat.value];
const PUNO = ["Oštećena rampa", "", true, false, "prvi", "drugi", "[1,2]", "stari"];
const PRAZNO = ["", "", false, true, "", "", "[]", "stari"];

function proba(sto, odgovara, poslije) {
  spremljeno.clear();
  kolacici.clear();
  program = odgovara;
  const n = nacrt("a");
  otvori("/prijave/a/uredi", "pero", [n.f]);
  upisi(n);
  if (/tajna/.test([...spremljeno.values()].join())) greske.push(sto + ": lozinka je zapamćena");
  poslije();
}

function pokreni() {
  proba("greška", "0", () => {
    const n = nacrt("a");
    let slozeno = "";
    n.p.redci.slusaci.push((p) => { slozeno = p.value; });
    n.p.redak1.slusaci.push(() => { n.p.redak2.value = "pregaženo"; });
    jednako("uz grešku piše da je vraćeno", otvori("/prijave/a/uredi?error=x", "pero", [n.f])[0], ". Upisano je vraćeno u obrazac. ");
    jednako("greška vraća upisano", stanje(n), PUNO);
    jednako("skripta retka dobije popis", slozeno, "[1,2]");
    jednako("uz fotografije", n.napomene, ["Fotografije (2) nisu spremljene. Snimi ih ili dodaj ponovno."]);
    const tablica = nacrt("a");
    tablica.p.slike.accept = ".csv,.xlsx,text/csv";
    otvori("/prijave/a/uredi?error=x", "pero", [tablica.f]);
    jednako("uz tablicu ne piše o fotografiji", tablica.napomene, ["Datoteka nije spremljena. Odaberi je ponovno."]);
    const slika = nacrt("a");
    slika.p.slike.accept = "image/jpeg,image/png";
    otvori("/prijave/a/uredi?error=x", "pero", [slika.f]);
    jednako("polje samo za slike", slika.napomene, n.napomene);
    jednako("otvoren je samo odjeljak s vraćenim poljem", [n.p.sklopljen.details.open, n.p.nedirnut.details.open], [true, false]);
    const opet = nacrt("a");
    otvori("/prijave/a/uredi?error=x", "pero", [opet.f]);
    jednako("vraća se i kad se stranica ponovno učita", stanje(opet), PUNO);
    otvori("/prijave/a", "pero", []);
    const poslije = nacrt("a");
    otvori("/prijave/a/uredi?error=y", "pero", [poslije.f]);
    jednako("poslije spremanja se ne vraća", stanje(poslije), PRAZNO);
  });
  proba("odbacivanje vraćenog", "0", () => {
    const n = nacrt("a");
    const gumb = otvori("/prijave/a/uredi?za=1&error=x", "pero", [n.f])[1];
    jednako("natpis gumba", gumb.textContent, "Odbaci upisano");
    odgovor = false;
    gumb.klik();
    jednako("bez potvrde se ništa ne briše", [spremljeno.size, otvoreno], [1, ""]);
    odgovor = true;
    window.history.state = { poslano: {} };
    gumb.klik();
    jednako("upisano je zaboravljeno, a stranica se otvara bez greške", [spremljeno.size, otvoreno, window.history.state], [0, "/prijave/a/uredi?za=1", null]);
    const poslan = nacrt("a"), vracen = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [poslan.f]);
    upisi(poslan);
    vracen.f.getAttribute = (a) => ({ action: "/prijave", "data-prazan": "/prijave/nova?vrsta=x" })[a] || null;
    otvori("/prijave/a/uredi?naslov=y&error=x", "pero", [vracen.f])[1].klik();
    jednako("obrazac koji vraća i poslužitelj otvara se prazan", [spremljeno.size, otvoreno], [0, "/prijave/nova?vrsta=x"]);
  });
  proba("isti obrazac dvaput na stranici", "0", () => {
    const uzak = nacrt("a"), sirok = nacrt("a");
    otvori("/prijave/a/uredi?error=x", "pero", [uzak.f, sirok.f]);
    jednako("vraća se u oba", [stanje(uzak), stanje(sirok)], [PUNO, PUNO]);
  });
  proba("zaustavljeno slanje", "1", () => {
    spremljeno.clear();
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    n.f.posalji(true);
    jednako("zaustavljeno slanje se ne pamti", spremljeno.size, 0);
  });
  proba("polje se ne vraća", "0", () => {
    const n = nacrt("a");
    n.p.naslov.atributi["data-ne-vracaj"] = "";
    otvori("/prijave/a/uredi?error=x", "pero", [n.f]);
    jednako("polje s data-ne-vracaj ostaje kakvo je", [n.p.naslov.value, n.p.redak1.value], ["", "prvi"]);
  });
  proba("vrijeme spremljenog nacrta", "0", () => {
    // stranica kaže što je sada spremljeno, pa vrijedi njezino vrijeme, i kad
    // iduće spremanje odbije nešto drugo
    const uzNacrt = (napisano, atributi) => {
      const p = { id: polje("id", "n", { type: "hidden" }), napisano: polje("napisano", napisano, { type: "hidden", atributi: { "data-zadrzi": "", ...atributi } }), naslov: polje("naslov", "sa stranice", { defaultValue: "sa stranice" }) };
      return { p, f: obrazac("/prijave", Object.values(p)) };
    };
    const stoji = (n) => [n.p.napisano.value, n.p.naslov.value];
    const prvi = uzNacrt("prvo");
    otvori("/prijave/n/uredi", "pero", [prvi.f]);
    prvi.p.naslov.value = "upisano";
    prvi.f.posalji();
    const drugi = uzNacrt("drugo", { "data-ne-vracaj": "" });
    otvori("/prijave/n/uredi?izmijenjen=1&error=x", "pero", [drugi.f]);
    jednako("uz spremljeno ostaje novo vrijeme", stoji(drugi), ["drugo", "upisano"]);
    drugi.f.posalji();
    const treci = uzNacrt("treće");
    otvori("/prijave/n/uredi?error=x", "pero", [treci.f]);
    jednako("uz drugu grešku ostaje vrijeme s kojim je pisano", stoji(treci), ["drugo", "upisano"]);
    spremljeno.delete([...spremljeno.keys()].find((k) => /upisano/.test(spremljeno.get(k))));
  });
  proba("dio posla je obavljen", "0", () => {
    const n = nacrt("a");
    otvori("/prijave/a/uredi?djelomicno=1&error=x", "pero", [n.f]);
    jednako("djelomično obavljeno se ne vraća", stanje(n), PRAZNO);
  });
  proba("poslije probe akta", "1", () => {
    const slanje = nacrt("a");
    otvori("/prijave/a/uredi?vrati=1&success=x", "pero", [slanje.f]);
    jednako("poslije pravog slanja se ne vraća", stanje(slanje), PRAZNO);
    upisi(slanje);
    slanje.f.posalji(false, "proba");
    const n = nacrt("a");
    otvori("/prijave/a/uredi?vrati=1&success=x", "pero", [n.f]);
    jednako("izbor i adrese ostaju", [n.p.naslov.value, spremljeno.size], ["Oštećena rampa", 1]);
  });
  proba("bez greške", "1", () => {
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    jednako("spremljen obrazac se ne vraća", stanje(n), PRAZNO);
  });
  proba("drugi zapis", "0", () => {
    const n = nacrt("b");
    otvori("/prijave/b/uredi?error=x", "pero", [n.f]);
    jednako("upisano ne ide u drugi zapis", stanje(n), PRAZNO);
  });
  proba("spremljeno", "1", () => {
    jednako("poslije spremanja nema poruke", otvori("/prijave/a", "pero", []).length, 0);
    jednako("poslije spremanja je zaboravljeno", spremljeno.size, 0);
  });
  proba("istekla prijava", "2", () => {
    PRIJAVA();
    // drugi nacrt i drugi, spremljen obrazac ne diraju ono što čeka
    otvori("/prijave/b/uredi", "pero", [nacrt("b").f]);
    const drugi = obrazac("/profile/update", [polje("telefon", "")]);
    otvori("/profile", "pero", [drugi]);
    program = "1";
    drugi.posalji();
    const vrh = otvori("/", "pero", []);
    jednako("jedna poveznica na obrazac", vrh.map((e) => e.dijelovi.filter((d) => d.href).map((d) => d.href)), [["/prijave/a/uredi"]]);
    const n = nacrt("a");
    jednako("poruka na obrascu", otvori("/prijave/a/uredi", "pero", [n.f])[0].dijelovi[0].trim(), "Upisano nije spremljeno jer te program u međuvremenu odjavio. Vraćeno je u obrazac: provjeri ga i pokušaj ponovno.");
    jednako("vraćeno poslije prijave", stanje(n), PUNO);
    n.f.posalji();
    otvori("/prijave/a", "pero", []);
    jednako("poslije spremanja ništa više ne čeka", spremljeno.size, 0);
  });
  proba("bez odgovora, pa istekla prijava", "", () => {
    PRIJAVA();
    jednako("za slanje bez odgovora ne tvrdi se da nije spremljeno", otvori("/", "pero", []).map((e) => BEZ_SATA(e.dijelovi[0]).split(". ")[0]), ["Obrazac „Nacrt prijave”, poslan u SAT, možda nije spremljen jer program to nije potvrdio"]);
    program = "2";
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    n.p.slike.files = [1];
    n.f.posalji();
    const opet = nacrt("a");
    PRIJAVA();
    otvori("/prijave/a/uredi", "pero", [opet.f]);
    jednako("ranije slanje istoga možda je spremljeno, i fotografije", [opet.napomene, kolacici.size], [["Provjeri jesu li fotografije (1) spremljene. Ako nisu, snimi ih ili dodaj ponovno."], 0]);
    jednako("tako piše i na drugim stranicama", otvori("/", "pero", []).map((e) => BEZ_SATA(e.dijelovi[0]).split(". ")[0]), ["Obrazac „Nacrt prijave”, poslan u SAT, možda nije spremljen jer program to nije potvrdio"]);
    const spremljen = nacrt("a");
    Object.entries({ naslov: "Oštećena rampa", redak1: "prvi", redak2: "drugi", sklopljen: "P.1.1" }).forEach(([k, v]) => { spremljen.p[k].defaultValue = v; });
    spremljen.p.prijava.defaultChecked = true;
    spremljen.p.obavijest.defaultChecked = false;
    const [kljuc] = spremljeno.keys();
    spremljeno.set(kljuc, JSON.stringify({ ...JSON.parse(spremljeno.get(kljuc)), datoteka: 0 }));
    jednako("a kad je na stranici sve upisano, ne vraća se", [otvori("/prijave/a/uredi", "pero", [spremljen.f]).map((e) => /na stranici je sve/.test(e.dijelovi[0])), spremljeno.size], [[true], 0]);
  });
  proba("istekla prijava odbila slanje, a ranijeg nema", "2", () => {
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    jednako("sigurno nije spremljeno", n.napomene, ["Fotografije (2) nisu spremljene. Snimi ih ili dodaj ponovno."]);
  });
  proba("odbijeno uz poruku, pa istekla prijava", "0", () => {
    otvori("/prijave/a/uredi?error=x", "pero", [nacrt("a").f]);
    PRIJAVA();
    jednako("odbijeno se ponudi i poslije prijave", otvori("/", "pero", []).map((e) => BEZ_SATA(e.dijelovi[0]).split(". ")[0]), ["Obrazac „Nacrt prijave”, poslan u SAT, nije spremljen jer te program u međuvremenu odjavio"]);
  });
  proba("nema signala", "", () => {
    const n = nacrt("a");
    const vrh = otvori("/prijave/a/uredi", "pero", [n.f]);
    jednako("vrati se u obrazac i kad u adresi nema greške", stanje(n), PUNO);
    jednako("piše da možda nije spremljeno", vrh.map((e) => BEZ_SATA(e.dijelovi[0])), ["Upisano u SAT možda nije spremljeno jer program to nije potvrdio. Vraćeno je u obrazac: provjeri ga i pokušaj ponovno. "]);
    jednako("za fotografije piše da ih treba provjeriti", n.napomene, ["Provjeri jesu li fotografije (2) spremljene. Ako nisu, snimi ih ili dodaj ponovno."]);
    const naslovna = otvori("/", "pero", []);
    jednako("na drugoj stranici je poveznica na obrazac", [BEZ_SATA(naslovna[0].dijelovi[0]), naslovna[0].dijelovi[1].href],
      ["Obrazac „Nacrt prijave”, poslan u SAT, možda nije spremljen jer program to nije potvrdio. Upisano je sačuvano na ovom uređaju dok ne zatvoriš karticu. ", "/prijave/a/uredi"]);
    const opet = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [opet.f]);
    jednako("ostaje dok se ne spremi", stanje(opet), PUNO);
    program = "1";
    opet.f.posalji();
    jednako("poslije spremanja nema poruke, ni upisanog, ni odgovora", [otvori("/prijave/a", "pero", []).length, spremljeno.size, kolacici.size], [0, 0, 0]);
  });
  proba("slanje od ranijeg dana", "", () => {
    const [kljuc] = spremljeno.keys(), upisano = JSON.parse(spremljeno.get(kljuc));
    spremljeno.set(kljuc, JSON.stringify({ ...upisano, dan: "3. 1. 2026." }));
    jednako("uz vrijeme piše i dan", BEZ_SATA(otvori("/prijave/a/uredi", "pero", [nacrt("a").f])[0].dijelovi[0]).slice(0, 31), "Upisano 3. 1. 2026. u SAT možda");
  });
  proba("greška koju osoba nije vidjela", "0", () => {
    const n = nacrt("a");
    jednako("upisano je i dalje u obrascu", [otvori("/prijave/a/uredi", "pero", [n.f]).length, stanje(n)], [1, PUNO]);
    otvori("/prijave/a/uredi?error=x", "pero", [nacrt("a").f]);
    jednako("kad je vidi, odgovor je potrošen", kolacici.size, 0);
  });
  proba("spremljeno, a odgovor nije stigao", "", () => {
    const list = (napisano, opis) => {
      const p = { napisano: polje("napisano", napisano, { type: "hidden", atributi: { "data-zadrzi": "" } }), opis: polje("opis", opis, { type: "textarea", labels: [{ textContent: "Opis *", querySelector: () => null }] }) };
      return { p, f: obrazac("/vodocuvar/spremi", Object.values(p)) };
    };
    const posalji = () => {
      spremljeno.clear();
      const l = list("jučer", "staro");
      otvori("/vodocuvar/x", "pero", [l.f]);
      l.p.opis.value = "obilazak nasipa \r\n";
      l.f.posalji();
    };
    posalji();
    const isti = list("sada", "obilazak nasipa");
    const vrh = otvori("/vodocuvar/x", "pero", [isti.f]);
    jednako("isto kao na stranici se ne vraća, da ostane novo vrijeme", [isti.p.napisano.value, isti.p.opis.value, spremljeno.size, BEZ_SATA(vrh[0].dijelovi[0])],
      ["sada", "obilazak nasipa", 0, "Program nije potvrdio slanje u SAT, ali na stranici je sve što je tada upisano. Provjeri treba li još što spremiti ili predati."]);
    posalji();
    const noviji = list("sada", "dopunio kolega");
    const poruke = otvori("/vodocuvar/x", "pero", [noviji.f]).map((e) => e.dijelovi);
    jednako("uz noviji tekst vrijedi vrijeme s kojim je pisano", [noviji.p.napisano.value, noviji.p.opis.value], ["jučer", "obilazak nasipa \r\n"]);
    jednako("noviji tekst se pokaže", [poruke.length, poruke[0][1].dijelovi[1].textContent, /možda nije spremljeno/.test(poruke[1][0])], [2, "Opis: dopunio kolega", true]);
    noviji.f = obrazac("/vodocuvar/spremi", Object.values(noviji.p), { "data-novi-zapis": "" });
    jednako("na obrascu bez ičijeg teksta nema se što pokazati", otvori("/vodocuvar/x", "pero", [noviji.f]).length, 1);
    PRIJAVA();
    jednako("noviji tekst se pokaže i poslije isteka prijave", otvori("/vodocuvar/x", "pero", [list("sada", "dopunio kolega").f]).length, 2);
    posalji();
    jednako("bez novijeg teksta je samo jedna poruka", otvori("/vodocuvar/x", "pero", [list("jučer", "staro").f]).length, 1);
  });
  proba("mjesto iz poslane fotografije", "", () => {
    const poruke = (datoteka) => {
      spremljeno.clear();
      const prijava = (sirina) => {
        const p = { opis: polje("opis", ""), lat: polje("lat", sirina, { atributi: { "data-iz-fotografije": "" } }), slika: polje("slike", "", { type: "file", files: datoteka ? [1] : [], parentElement: { before() {} } }) };
        return { p, f: obrazac("/prijave", Object.values(p)) };
      };
      const n = prijava("");
      otvori("/prijave/c/uredi", "pero", [n.f]);
      n.p.opis.value = "rampa";
      n.f.posalji();
      return otvori("/prijave/c/uredi", "pero", [prijava("45,1").f]).length;
    };
    jednako("koordinate iz vlastite fotografije nisu tuđi upis, a bez nje jesu", [poruke(true), poruke(false)], [1, 2]);
  });
  proba("zapis zadan na obrascu", "", () => {
    spremljeno.clear();
    const inventura = (action, knjizno) => {
      const p = { k: polje("k:v:PRAZNO", knjizno, { type: "hidden", atributi: { "data-zadrzi": "", "data-ne-vracaj": "" } }), u: polje("u:v:PRAZNO", knjizno, { getAttribute: () => "Prebrojano: vreće, prazno" }) };
      return { p, f: obrazac(action, Object.values(p), { "data-zapis": "inventura s 2026-01-05", "data-stranica": "/popis?uredi=1", "data-novi-zapis": "" }) };
    };
    const nova = inventura("/popisi", "4200"), nacrt = inventura("/popisi/x", "4100");
    otvori("/popis", "pero", [nova.f]);
    nova.p.u.value = "4150";
    nova.f.posalji();
    jednako("u tekstu piše o kojem je sredstvu riječ", otvori("/", "pero", [])[0].dijelovi[4].dijelovi[1].textContent, "Prebrojano: vreće, prazno: 4150");
    vraceno = [];
    otvori("/popisi/x/uredi", "pero", [nacrt.f]);
    jednako("vraća se i u nacrt nastao u međuvremenu, a knjižno ostaje sadašnje", [nacrt.p.u.value, nacrt.p.k.value], ["4150", "4100"]);
    jednako("stranica dobije što je vraćeno", vraceno, [["upisano-vraceno", 2]]);
    const ponuda = () => otvori("/popisi/x/uredi", "pero", [])[0].dijelovi;
    jednako("nacrt se nudi za otvaranje", ponuda()[1].href, "/popis?uredi=1");
    bezObrasca = { getAttribute: () => "inventura s 2026-01-05" };
    jednako("zaključena se više ne otvara", [ponuda()[1].href, ponuda()[1].textContent], [undefined, "Obrazac se više ne može otvoriti, a upisano možeš kopirati."]);
    bezObrasca = { getAttribute: () => "inventura s 2026-01-04" };
    jednako("a zaključena drugoga dana ne smeta", ponuda()[1].href, "/popis?uredi=1");
    bezObrasca = null;
  });
  proba("nova inventura kojoj se stanje slaže s knjigom", "", () => {
    spremljeno.clear();
    const inventura = (atributi) => obrazac("/popisi", [polje("u:v:PRAZNO", "4200")], { "data-zapis": "inventura s 2026-01-05", ...atributi });
    const nova = { "data-novi-zapis": "" }, prva = inventura(nova);
    otvori("/popis", "pero", [prva]);
    prva.posalji();
    const vrh = otvori("/popis", "pero", [inventura(nova)]);
    jednako("bez odgovora programa nije rečeno da je spremljena", [/možda nije spremljen/.test(vrh[0].dijelovi[0]), spremljeno.size], [true, 1]);
    jednako("a uz spremljen nacrt s istim brojevima jest", [/na stranici je sve/.test(otvori("/popisi/x/uredi", "pero", [inventura({})])[0].dijelovi[0]), spremljeno.size], [true, 0]);
  });
  proba("izmjena očitanja s drugim vremenom", "", () => {
    const vrijeme = { type: "datetime-local", atributi: { "data-usporedi": "" }, labels: [{ textContent: "Vrijeme očitanja", querySelector: () => null }] };
    const ocitanje = (utc, kad, cm) => {
      const p = { utc: polje("measured_at_utc", utc, { type: "hidden" }), kad: polje("measured_at", kad, vrijeme), cm: polje("level_cm", cm) };
      return { p, f: obrazac("/readings/update", Object.values(p), { "data-zapis": "ocitanje a" }) };
    };
    const uredi = "/readings/edit/a", posalji = () => {
      spremljeno.clear();
      const prije = ocitanje("09:00", "2026-01-05T10:00", "120");
      otvori(uredi, "pero", [prije.f]);
      prije.p.kad.value = "2026-01-05T07:00";
      prije.f.posalji();
    };
    posalji();
    const poruke = (n) => otvori(uredi, "pero", [n.f]).map((e) => BEZ_SATA(e.dijelovi[0]).split(". ")[0]);
    jednako("spremljeno se prepozna i s novim vremenom", poruke(ocitanje("06:00", "2026-01-05T07:00", "120")), ["Program nije potvrdio slanje u SAT, ali na stranici je sve što je tada upisano"]);
    posalji();
    const nije = ocitanje("09:00", "2026-01-05T10:00", "120");
    jednako("što nije stiglo vrati se u obrazac", [poruke(nije).length, nije.p.kad.value, nije.p.utc.value], [1, "2026-01-05T07:00", "09:00"]);
    posalji();
    const drugdje = otvori(uredi, "pero", [ocitanje("08:00", "2026-01-05T09:00", "120").f]);
    jednako("vrijeme koje je u međuvremenu ispravio netko drugi pokaže se", [drugdje.length, drugdje[0].dijelovi[1].dijelovi[1].textContent], [2, "Vrijeme očitanja: 2026-01-05T09:00"]);
  });
  proba("dva otvorena obrasca", "", () => {
    const b = nacrt("b");
    otvori("/prijave/b/uredi", "pero", [b.f]);
    program = "1";
    upisi(b);
    const vrh = otvori("/prijave/b", "pero", []);
    jednako("spremljen je zaboravljen, a drugi čeka", vrh.map((e) => e.dijelovi[1].href), ["/prijave/a/uredi"]);
    jednako("ostao je samo onaj bez odgovora", spremljeno.size, 1);
  });
  proba("jednokratna oznaka obrasca", "", () => {
    const novi = (oznaka, potroseno) => {
      const p = { o: polje("oznaka_obrasca", oznaka, { type: "hidden", atributi: { "data-zadrzi": "", ...(potroseno && { "data-potroseno": potroseno }) } }), naslov: polje("naslov", "") };
      return { p, f: obrazac("/prijave", Object.values(p)) };
    };
    spremljeno.clear();
    const prvi = novi("A"), drugi = novi("B"), treci = novi("C", "A"), cetvrti = novi("D", "A");
    otvori("/prijave/nova", "pero", [prvi.f]);
    prvi.p.naslov.value = "Rampa";
    prvi.f.posalji();
    otvori("/prijave/nova", "pero", [drugi.f]);
    jednako("vraćeno upisano nosi oznaku s kojom je poslano", [drugi.p.naslov.value, drugi.p.o.value], ["Rampa", "A"]);
    otvori("/prijave/nova?error=ne&potrosena=A", "pero", [treci.f]);
    jednako("potrošena se ne vraća", [treci.p.naslov.value, treci.p.o.value], ["Rampa", "C"]);
    treci.f.posalji();
    otvori("/prijave/nova?error=ne&potrosena=A", "pero", [cetvrti.f]);
    jednako("a nova se vraća i kad se ista stranica otvori ponovno", [cetvrti.p.naslov.value, cetvrti.p.o.value], ["Rampa", "C"]);
  });
  proba("odgovor stigao, a prijava poslije istekla", "1", () => {
    PRIJAVA();
    jednako("spremljeno se ne nudi", [otvori("/", "pero", []).length, spremljeno.size], [0, 0]);
  });
  proba("oznaka slanja", "", () => {
    const gumb = sAtributima({ name: "radnja" }, { formaction: "/prijave/a/radnja?iz=popisa" }), n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    const prva = n.f.posalji(false, gumb), adresa = gumb.getAttribute("formaction");
    jednako("ide u adresu gumba", [/^[0-9a-f]{24}$/.test(prva), adresa], [true, "/prijave/a/radnja?iz=popisa&slanje=" + prva]);
    const druga = n.f.posalji();
    n.f.dataset.odzivSalje = "1";
    jednako("svako slanje ima svoju, a pritisak dok slanje traje nije novo", [druga === prva, n.f.posalji() === druga], [false, true]);
    puno = true;
    const bez = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [bez.f]);
    jednako("bez spremišta obrazac ide kao prije", bez.f.posalji(), null);
    puno = false;
  });
  proba("Natrag iz predmemorije", "", () => {
    const n = nacrt("a");
    const vrh = otvori("/prijave/a/uredi", "pero", [n.f]);
    vrh.length = 0;
    prozor.forEach((s) => s({ persisted: false }));
    jednako("obično otvaranje ne ponavlja poruku", vrh.length, 0);
    prozor.forEach((s) => s({ persisted: true }));
    jednako("piše da možda nije spremljeno", vrh.map((e) => BEZ_SATA(e.dijelovi[0])), ["Upisano u SAT možda nije spremljeno jer program to nije potvrdio. Provjeri ga i pokušaj ponovno."]);
    program = "2";
    spremljeno.clear(); // bez ranijeg slanja na koje odgovor nije stigao
    n.f.posalji();
    vrh.length = 0;
    prozor.forEach((s) => s({ persisted: true }));
    jednako("a kad je prijava istekla, da nije", vrh.map((e) => e.dijelovi[0]), ["Upisano nije spremljeno jer te program u međuvremenu odjavio. Provjeri ga i pokušaj ponovno."]);
  });
  proba("Natrag poslije spremljenog", "1", () => {
    const ocitanje = (oznaka, razina, vrijeme, atributi) => {
      const p = { oznaka: polje("oznaka_obrasca", oznaka, { type: "hidden", atributi: { "data-zadrzi": "", ...atributi } }), razina: polje("level_cm", razina, { defaultValue: "" }), vrijeme: polje("measured_at", vrijeme, { dataset: {} }) };
      return { p, f: obrazac("/readings/create", Object.values(p)) };
    };
    const stoji = (n) => [n.p.oznaka.value, n.p.razina.value, n.p.vrijeme.value];
    const novo = "/readings/new?station=1", prvo = ocitanje("prva", "", "10:00");
    otvori(novo, "pero", [prvo.f]);
    prvo.p.razina.value = "120";
    prvo.f.posalji();
    const natrag = window.history.state;
    otvori("/readings", "pero", []);
    const naPovratku = (osoba, uz, ...polja) => { const n = ocitanje(...polja); vraceno = []; otvori(novo, osoba, [n.f], uz); return n; };
    jednako("uz vraćeni tekst ide i oznaka s kojom je poslan", stoji(naPovratku("pero", natrag, "druga", "120", "10:05")), ["prva", "120", "10:00"]);
    jednako("stranica zna da je vraćeno", vraceno.map((v) => v[0]), ["upisano-vraceno"]);
    const programsko = (n) => "programsko" in n.p.vrijeme.dataset;
    prvo.p.vrijeme.dataset.programsko = "";
    prvo.f.posalji();
    const uzProgramsko = window.history.state;
    jednako("zna se je li vrijeme upisao program ili osoba", [programsko(naPovratku("pero", uzProgramsko, "druga", "120", "10:05")), programsko(naPovratku("pero", natrag, "druga", "120", "10:05"))], [true, false]);
    jednako("zastarjelo iz preglednika dobije zadnje poslano", stoji(naPovratku("pero", natrag, "druga", "125", "10:05")), ["prva", "120", "10:00"]);
    jednako("obrazac s izbornika je nov", stoji(naPovratku("pero", null, "druga", "", "10:05")), ["druga", "", "10:05"]);
    jednako("druga osoba ima svoj", stoji(naPovratku("ana", natrag, "druga", "", "10:05")), ["druga", "", "10:05"]);
    jednako("potrošena oznaka ostaje potrošena", stoji(naPovratku("pero", natrag, "druga", "120", "10:05", { "data-potroseno": "prva" }))[0], "druga");
    const poruka = (n, uz) => otvori(novo, "pero", [n.f], uz);
    const cist = poruka(ocitanje("druga", "120", "10:05"), natrag);
    jednako("piše da je već poslano, s gumbom za prazan obrazac", [cist.length, BEZ_SATA(cist[0].dijelovi[0]), cist[0].dijelovi[1].textContent], [1, "Ovaj obrazac već je poslan u SAT. Za novi upis pritisni „Odbaci upisano”. ", "Odbaci upisano"]);
    jednako("poruka se dovede pred oči, jer preglednik vrati i pomak stranice", cist[0].dovedeno, true);
    pise = true;
    jednako("a ne dok osoba već piše u obrazac", poruka(ocitanje("druga", "120", "10:05"), natrag)[0].dovedeno, undefined);
    pise = false;
    cist[0].dijelovi[1].klik();
    jednako("odbačeno otvori prazan", [otvoreno, window.history.state], [novo, null]);
    const mijenjan = naPovratku("pero", natrag, "druga", "120", "10:05");
    mijenjan.f.upisi(mijenjan.p.razina, "120 ");
    jednako("isto upisano nije promjena", vraceno.map((v) => v[0]), ["upisano-vraceno"]);
    mijenjan.f.upisi(mijenjan.p.razina, "125");
    mijenjan.f.upisi(mijenjan.p.razina, "126");
    jednako("promjena se javi jednom", vraceno.map((v) => v[0]), ["upisano-vraceno", "poslano-promijenjeno"]);
    jednako("prepravljeno bez novog slanja ostaje", stoji(naPovratku("pero", window.history.state, "treca", "126", "10:09")), ["prva", "126", "10:09"]);
    jednako("ispražnjeno ostaje prazno, a oznaka se vrati", stoji(naPovratku("pero", window.history.state, "treca", "", "10:09")), ["prva", "", "10:09"]);
    const prozorski = ocitanje("druga", "", "10:05"), vrh = otvori(novo, "pero", [prozorski.f]);
    prozorski.p.razina.value = "130";
    prozorski.f.posalji();
    spremljeno.clear(); // iduća je stranica odgovor potrošila
    prozor.forEach((s) => s({ persisted: true }));
    prozor.forEach((s) => s({ persisted: true }));
    jednako("isto i kad preglednik vrati cijelu stranicu, s jednom porukom", vrh.map((e) => [/već je poslan/.test(e.dijelovi[0]), Boolean(e.maknuto)]), [[true, true], [true, false]]);
    const drugi = nacrt("a");
    otvori(novo, "pero", [drugi.f], natrag);
    jednako("u drugi obrazac se ne vraća", stanje(drugi), PRAZNO);
    otvori("/prijave/a/uredi", "pero", [drugi.f], { listanje: 1 });
    upisi(drugi);
    jednako("obrazac bez oznake ne dira povijest", window.history.state, { listanje: 1 });
  });
  proba("Natrag poslije odbijenog", "0", () => {
    const ocitanje = (oznaka, razina) => {
      const p = { oznaka: polje("oznaka_obrasca", oznaka, { type: "hidden", atributi: { "data-zadrzi": "" } }), razina: polje("level_cm", razina, { defaultValue: "" }) };
      return { p, f: obrazac("/readings/create", Object.values(p)) };
    };
    const novo = "/readings/new?station=1";
    // 1. Odbijeno uz ?error=x (kolačić potrošen), pa „Natrag” na obrazac
    spremljeno.clear();
    kolacici.clear();
    const prvo = ocitanje("prva", "");
    otvori(novo, "pero", [prvo.f]);
    prvo.p.razina.value = "120";
    prvo.f.posalji();
    const natragOdbijeno = window.history.state;
    otvori(novo + "&error=x", "pero", [ocitanje("druga", "").f]);
    const vrh = otvori(novo, "pero", [ocitanje("treca", "120").f], natragOdbijeno);
    jednako("odbijeno poslije greške kaže da zapis nije spremljen", vrh.map((e) => BEZ_SATA(e.dijelovi[0])),
      ["Zapis nije spremljen jer je program odbio slanje u SAT. Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. "]);
    const opet = otvori(novo, "pero", [ocitanje("cetvrta", "120").f], window.history.state);
    jednako("i pri ponovnom povratku pamti odbijanje", opet.map((e) => BEZ_SATA(e.dijelovi[0])),
      ["Zapis nije spremljen jer je program odbio slanje u SAT. Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. "]);

    // 2. Kolačić 0 još stoji bez sessionStorage zapisa
    spremljeno.clear();
    kolacici.clear();
    const drugo = ocitanje("druga", "");
    otvori(novo, "pero", [drugo.f]);
    drugo.p.razina.value = "130";
    drugo.f.posalji();
    const natragKolacic0 = window.history.state;
    spremljeno.clear();
    const vrh0 = otvori(novo, "pero", [ocitanje("peta", "130").f], natragKolacic0);
    jednako("uz kolačić 0 kaže da zapis nije spremljen", vrh0.map((e) => BEZ_SATA(e.dijelovi[0])),
      ["Zapis nije spremljen jer je program odbio slanje u SAT. Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. "]);

    // 3. Kolačić 2 (prijava istekla) bez sessionStorage zapisa
    spremljeno.clear();
    kolacici.clear();
    program = "2";
    const trece = ocitanje("treca", "");
    otvori(novo, "pero", [trece.f]);
    trece.p.razina.value = "140";
    trece.f.posalji();
    const natragKolacic2 = window.history.state;
    spremljeno.clear();
    const vrh2 = otvori(novo, "pero", [ocitanje("sesta", "140").f], natragKolacic2);
    jednako("uz kolačić 2 kaže da zapis nije spremljen zbog odjave", vrh2.map((e) => e.dijelovi[0]),
      ["Zapis nije spremljen jer te program u međuvremenu odjavio. Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. "]);

    // 4. Nepoznat odgovor (nema kolačića ni zabilježenog odbijanja): poruka ostaje kakva je
    spremljeno.clear();
    kolacici.clear();
    program = "";
    const cetvrto = ocitanje("cetvrta", "");
    otvori(novo, "pero", [cetvrto.f]);
    cetvrto.p.razina.value = "150";
    cetvrto.f.posalji();
    const natragNepoznato = window.history.state;
    spremljeno.clear();
    const vrhNep = otvori(novo, "pero", [ocitanje("sedma", "150").f], natragNepoznato);
    jednako("kad odgovor nije poznat, poruka ostaje kakva je", vrhNep.map((e) => BEZ_SATA(e.dijelovi[0])),
      ["Ovaj obrazac već je poslan u SAT. Za novi upis pritisni „Odbaci upisano”. "]);
  });
  proba("dnevni list", "", () => {
    const natpis = (t) => ({ labels: [{ textContent: t, querySelector: () => null }] });
    const list = (otvoreno) => {
      const opis = polje("opis", "", natpis("Opis radnih\n aktivnosti *"));
      const stanje = polje("status", "OBAVLJEN", { type: "radio", checked: true, ...natpis(" obavljeno") });
      return { opis, f: obrazac("/vodocuvar/spremi", [polje("datum", "2026-01-05", { type: "hidden" }), polje("otvoreno", otvoreno, { type: "hidden", atributi: { "data-nije-zapis": "" } }), opis, stanje, polje("status", "OTVOREN", { type: "radio", ...natpis("prenosi se") }), polje("lozinka", "tajna", { type: "password" }), polje("do", "15:30")], { "data-stranica": "/vodocuvar/dan?datum=2026-01-05" }) };
    };
    spremljeno.clear();
    const prvi = list("jutro");
    otvori("/vodocuvar/spremi", "pero", [prvi.f]);
    prvi.opis.value = "obilazak nasipa";
    prvi.f.posalji();
    PRIJAVA();
    const poruka = otvori("/", "pero", [])[0].dijelovi;
    jednako("upisano se može pročitati i kopirati", poruka[poruka.length - 1].dijelovi.map((d) => d.textContent), ["Pokaži upisano", "Opis radnih aktivnosti: obilazak nasipa\nobavljeno\n15:30"]);
    jednako("poveznica vodi na list, a ne na adresu spremanja", poruka.filter((d) => d.href).map((d) => d.href), ["/vodocuvar/dan?datum=2026-01-05"]);
    jednako("na stranici bez obrasca nema poveznice", otvori("/vodocuvar/dan?datum=2026-01-05", "pero", [])[0].dijelovi.filter((d) => d.href || /ne može otvoriti/.test(d.textContent)).map((d) => d.href || "kopiraj"), ["kopiraj"]);
    const opet = list("podne");
    otvori("/vodocuvar/dan?datum=2026-01-05", "pero", [opet.f]);
    jednako("vraća se i u kasnije otvoren obrazac", opet.opis.value, "obilazak nasipa");
  });
  proba("tekst koji je vratio preglednik", "", () => {
    const list = (upisano) => {
      const opis = polje("opis", upisano, { type: "textarea", defaultValue: "noviji tekst" });
      const napisano = polje("napisano", "novo", { type: "hidden", defaultValue: "novo", atributi: { "data-zadrzi": "" } });
      return { opis, napisano, f: obrazac("/vodocuvar/spremi", [napisano, opis]) };
    };
    const natrag = list("stari tekst"), svjez = list("noviji tekst");
    otvori("/vodocuvar/x", "pero", [natrag.f]);
    otvori("/vodocuvar/x", "pero", [svjez.f]);
    jednako("uz stari tekst polje se isprazni", [natrag.napisano.value, svjez.napisano.value], ["", "novo"]);
    const razmak = list("noviji tekst \n"), rano = list("noviji tekst");
    otvori("/vodocuvar/x", "pero", [razmak.f]);
    jednako("razmak koji spremanje makne nije drugi tekst", razmak.napisano.value, "novo");
    otvori("/vodocuvar/x", "pero", [rano.f]); // prvi dodir
    rano.opis.value = "noviji tekst, dopunjen";
    otvori("/vodocuvar/x", "pero", [rano.f]); // stranica se učitala do kraja
    jednako("pisano prije kraja učitavanja nije vraćeni tekst", rano.napisano.value, "novo");
    const pisan = list("noviji tekst");
    otvori("/vodocuvar/x", "pero", [pisan.f]);
    pisan.opis.value = "stari tekst";
    pisan.f.posalji();
    PRIJAVA();
    const vracen = list("noviji tekst");
    otvori("/vodocuvar/x", "pero", [vracen.f]);
    jednako("tekst vraćen poslije isteka nosi svoje", [vracen.opis.value, vracen.napisano.value], ["stari tekst", "novo"]);
  });
  proba("obrasca više nema", "0", () => {
    const prikaz = (e) => e.dijelovi.find((d) => d.dijelovi && d.dijelovi.length);
    const tekst = (vrh) => vrh.map((e) => prikaz(e).dijelovi[1].textContent);
    const popis = "/prijave?nesacuvano=1&error=x";
    const vrh = otvori(popis, "pero", []);
    jednako("ispod poruke stoji upisano", [tekst(vrh)[0].split("\n")[0], BEZ_SATA(vrh[0].dijelovi[0]), prikaz(vrh[0]).open], ["Oštećena rampa", "Obrazac „Nacrt prijave”, poslan u SAT, nije spremljen. Kopiraj što ti treba. Fotografije nisu spremljene. ", true]);
    jednako("i kad se stranica ponovno učita", otvori(popis, "pero", []).length, 1);
    const nova = nacrt("");
    const uzNovu = otvori("/prijave/nova", "pero", [nova.f]);
    jednako("ostaje uz novu prijavu, sklopljeno, a u nju se ne upiše", [uzNovu.length, prikaz(uzNovu[0]).open, stanje(nova)], [1, false, PRAZNO]);
    const opet = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [opet.f]);
    jednako("kad se obrazac opet otvori, vrati se", stanje(opet), PUNO);
    otvori("/prijave", "pero", [])[0].dijelovi.find((d) => d.klik).klik();
    jednako("odbačeno se zaboravlja", spremljeno.size, 0);
    upisi(opet);
    jednako("drugoj osobi ne", otvori(popis, "ana", []).length, 0);
  });
  proba("odbačeno", "", () => {
    PRIJAVA();
    const poruka = otvori("/", "pero", [])[0];
    poruka.dijelovi.find((d) => d.klik).klik();
    jednako("odbačeno se zaboravlja", [spremljeno.size, poruka.maknuto], [0, true]);
  });
  proba("više nespremljenih obrazaca", "2", () => {
    const list = obrazac("/vodocuvar/spremi", [polje("opis", "obilazak")], { "data-naziv": "Dnevni list za 24. 12. 2026." }), b = nacrt("b");
    PRIJAVA(); // nacrt a je već poslan
    otvori("/vodocuvar/dan", "pero", [list]);
    list.posalji();
    PRIJAVA();
    otvori("/prijave/b/uredi", "pero", [b.f]);
    upisi(b);
    PRIJAVA();
    const poruke = otvori("/", "pero", []).map((e) => BEZ_SATA(e.dijelovi[0]).split(" jer te program")[0]).sort();
    jednako("svaka kaže koji je obrazac", poruke, ["Obrazac „Dnevni list za 24. 12. 2026.”, poslan u SAT, nije spremljen", "Obrazac „Nacrt prijave”, poslan u SAT, nije spremljen", "Upisano nije spremljeno"]);
    const vraceno = otvori("/prijave/oba", "pero", [nacrt("a").f, nacrt("b").f]).filter((e) => /Vraćeno je u obrazac/.test(e.dijelovi[0]));
    jednako("ista poruka stoji jednom", vraceno.length, 1);
  });
  proba("druga osoba", "", () => {
    PRIJAVA();
    jednako("druga osoba ne vidi ništa", otvori("/", "ana", []).length, 0);
    jednako("i upisano je obrisano", spremljeno.size, 0);
  });
  proba("drugi obrazac na stranici", "", () => {
    const zadatak = () => {
      const p = { tekst: polje("tekst", ""), lozinka: polje("lozinka", "", { type: "password" }), slika: polje("slika", "", { type: "file", parentElement: { before() {} } }) };
      return { p, f: obrazac("/vodocuvar/zadatak", Object.values(p)) };
    };
    const stranica = "/prijave/a/uredi";
    const posalji = (odgovara, uredi) => {
      spremljeno.clear();
      kolacici.clear();
      program = odgovara;
      const n = nacrt("a"), z = zadatak(), z2 = zadatak();
      otvori(stranica, "pero", [n.f, z.f, z2.f]);
      // upis tipkovnicom bez izlaska iz polja, pa odmah slanje prvoga
      z.p.tekst.value = "obiđi nasip";
      z.p.lozinka.value = "tajna2";
      z.p.slika.files = [1];
      if (uredi) uredi(z, z2);
      upisi(n);
    };
    const ponovno = (put, osoba, natrag) => {
      const n = nacrt("a"), z = zadatak(), z2 = zadatak();
      return { n, z, z2, vrh: otvori(put || stranica, osoba || "pero", [n.f, z.f, z2.f], natrag) };
    };
    const kljucevi = (pocetak) => [...spremljeno.keys()].filter((k) => k.startsWith(pocetak)).length;
    posalji("0");
    jednako("lozinka drugog obrasca se ne pamti", /tajna2/.test([...spremljeno.values()].join()), false);
    let s = ponovno(stranica + "?error=x");
    jednako("uz grešku vrati se i drugi obrazac", [stanje(s.n), s.z.p.tekst.value, s.z.p.lozinka.value, s.z2.p.tekst.value], [PUNO, "obiđi nasip", "", ""]);
    jednako("za drugi ne piše ništa o slanju", [s.vrh.length, s.vrh.some((e) => /potvrdio|odjavio/.test(typeof e === "string" ? e : (e.dijelovi || []).join(" ")))], [2, false]);
    jednako("drugi nije poslan", kljucevi("upisano:/vodocuvar/zadatak"), 0);
    posalji("1");
    s = ponovno();
    jednako("uz uspjelo slanje drugi ostaje, bez poruke", [stanje(s.n), s.z.p.tekst.value, s.vrh.length], [PRAZNO, "obiđi nasip", 0]);
    jednako("ostaje i kad se stranica učita ponovno", ponovno().z.p.tekst.value, "obiđi nasip");
    jednako("i na Natrag", ponovno(stranica, "pero", window.history.state).z.p.tekst.value, "obiđi nasip");
    s = ponovno();
    program = "1";
    s.z.f.posalji();
    jednako("kad se pošalje i drugi, više se ne vraća kao neposlan", [ponovno().z.p.tekst.value, kljucevi("neposlano:")], ["", 0]);
    posalji("1");
    otvori("/", "pero", []);
    jednako("stranica bez obrazaca ga ne dira", ponovno().z.p.tekst.value, "obiđi nasip");
    otvori("/prijave/b/uredi", "pero", [nacrt("b").f]);
    jednako("odlazak na drugi obrazac ga zaboravi", [ponovno().z.p.tekst.value, kljucevi("neposlano:")], ["", 0]);
    posalji("1");
    jednako("druga osoba ga ne vidi, a brisan je", [ponovno(stranica, "ana").z.p.tekst.value, kljucevi("neposlano:")], ["", 0]);
    posalji("2");
    PRIJAVA();
    s = ponovno();
    jednako("poslije isteka prijave vrate se oba, a poruka je samo za poslani", [stanje(s.n), s.z.p.tekst.value, s.vrh.length, /odjavio/.test(s.vrh[0].dijelovi[0])], [PUNO, "obiđi nasip", 1, true]);
    posalji("0", (z, z2) => { z.p.tekst.value = ""; z2.p.tekst.value = "drugi zadatak"; });
    s = ponovno(stranica + "?error=x");
    jednako("dva obrasca iste adrese imaju svaki svoje", [s.z.p.tekst.value, s.z2.p.tekst.value], ["", "drugi zadatak"]);
    posalji("1", (z) => { z.p.tekst.value = ""; });
    jednako("netaknut obrazac se ne pamti", kljucevi("neposlano:"), 0);
    spremljeno.clear();
    program = "0";
    const uzak = nacrt("a"), sirok = nacrt("a"), z = zadatak();
    otvori(stranica, "pero", [uzak.f, sirok.f, z.f]);
    z.p.tekst.value = "obiđi nasip";
    upisi(uzak);
    const uzak2 = nacrt("a"), sirok2 = nacrt("a"), z3 = zadatak();
    otvori(stranica + "?error=x", "pero", [uzak2.f, sirok2.f, z3.f]);
    jednako("isti obrazac dvaput: poslani se vrati u oba, a drugi obrazac u sebe", [stanje(uzak2), stanje(sirok2), z3.p.tekst.value], [PUNO, PUNO, "obiđi nasip"]);
    spremljeno.clear();
    program = "1";
    const ocitanje = () => {
      const p = { oznaka: polje("oznaka_obrasca", "x", { type: "hidden", atributi: { "data-zadrzi": "" } }), razina: polje("level_cm", "", { defaultValue: "" }) };
      return { p, f: obrazac("/readings/create", Object.values(p)) };
    };
    const o = ocitanje();
    otvori("/readings/new", "pero", [o.f]);
    o.p.razina.value = "120";
    o.f.posalji();
    const o2 = ocitanje(), n2 = nacrt("a");
    otvori("/readings/new", "pero", [o2.f, n2.f], window.history.state);
    upisi(n2);
    jednako("već poslano što je vraćeno na Natrag nije neposlano", [o2.p.razina.value, kljucevi("neposlano:")], ["120", 0]);
  });
  proba("drugi obrazac kad je u međuvremenu spremljeno drugo", "", () => {
    // tekst nacrta i njegov vodostaj mijenjaju se u dva obrasca iste stranice
    const nacrtAkta = (uvod, napomena) => {
      const t = { uvod: polje("uvod", uvod, { type: "textarea", labels: [{ textContent: "Uvod", querySelector: () => null }] }), napomena: polje("napomena", napomena, { type: "textarea" }), brisi: polje("brisi", "1", { type: "checkbox" }) };
      const v = { razina: polje("vodostaj", "") }, m = { primatelj: polje("primatelj", "1", { type: "checkbox" }) };
      return { t, v, m, tekst: obrazac("/akti/1/tekst", Object.values(t)), vodostaj: obrazac("/akti/1/vodostaj", Object.values(v)), pismo: obrazac("/akti/1/posalji", Object.values(m), { "data-slanje-poste": "x" }) };
    };
    const otvoriAkt = (uvod, napomena) => { const a = nacrtAkta(uvod, napomena); a.vrh = otvori("/akti/1", "pero", [a.pismo, a.vodostaj, a.tekst]); return a; };
    const zamijeni = (uredi) => {
      spremljeno.clear();
      kolacici.clear();
      program = "1";
      const a = otvoriAkt("vodostaj 1", "stara");
      uredi(a);
      a.v.razina.value = "2";
      a.vodostaj.posalji();
    };
    zamijeni((a) => { a.t.napomena.value = "moja"; });
    let a = otvoriAkt("vodostaj 2", "stara");
    jednako("polje koje osoba nije mijenjala ostaje kakvo je spremljeno", [a.t.uvod.value, a.t.napomena.value, a.vrh.length], ["vodostaj 2", "moja", 0]);
    zamijeni((a) => { a.t.uvod.value = "vodostaj 1, moj uvod"; a.t.napomena.value = "moja"; });
    a = otvoriAkt("vodostaj 2", "stara");
    jednako("upisano ne ide preko onoga što je u međuvremenu spremljeno", [a.t.uvod.value, a.t.napomena.value], ["vodostaj 2", "moja"]);
    jednako("nego se pokaže za prepisivanje", [a.vrh.length, a.vrh[0] && a.vrh[0].dijelovi[0], a.vrh[0] && a.vrh[0].dijelovi[1].dijelovi[1].textContent],
      [1, "U međuvremenu je u obrascu spremljeno nešto drugo, pa dio upisanog nije vraćen. Prepiši što ti treba. ", "Uvod: vodostaj 1, moj uvod"]);
    jednako("ostaje i kad se stranica učita ponovno", otvoriAkt("vodostaj 2", "stara").vrh.length, 1);
    a = otvoriAkt("vodostaj 2", "stara");
    a.v.razina.value = "3";
    a.vodostaj.posalji();
    a = otvoriAkt("vodostaj 3", "stara");
    jednako("i kad se prvi obrazac pošalje još jednom", [a.t.uvod.value, a.t.napomena.value, a.vrh.length, a.vrh[0] && a.vrh[0].dijelovi[1].dijelovi[1].textContent], ["vodostaj 3", "moja", 1, "Uvod: vodostaj 1, moj uvod"]);
    a = otvoriAkt("vodostaj 2", "stara");
    if (a.vrh[0]) a.vrh[0].dijelovi[2].klik();
    a = otvoriAkt("vodostaj 2", "stara");
    jednako("dok se ne odbaci", [a.vrh.length, a.t.napomena.value], [0, "stara"]);
    zamijeni((a) => { a.t.uvod.value = "vodostaj 2"; });
    a = otvoriAkt("vodostaj 2", "stara");
    jednako("kad je spremljeno isto što je i upisano, ne piše ništa", [a.t.uvod.value, a.vrh.length], ["vodostaj 2", 0]);
    const izbor = (da, ne) => {
      const p = [["DA", da], ["NE", ne], ["JOS", false]].map(([v, checked]) => polje("status", v, { type: "radio", checked }));
      return { p, f: obrazac("/vodocuvar/spremi", p) };
    };
    const saIzborom = (r) => { const n = nacrt("a"); otvori("/vodocuvar/1", "pero", [r.f, n.f]); return n; };
    let r = izbor(false, true);
    const n = saIzborom(r);
    r.p[1].checked = false;
    r.p[2].checked = true;
    upisi(n);
    r = izbor(false, true);
    saIzborom(r);
    jednako("neposlan izbor se vrati", r.p.map((p) => p.checked), [false, false, true]);
    r = izbor(true, false);
    saIzborom(r);
    jednako("ali ne preko izbora koji je u međuvremenu spremljen", r.p.map((p) => p.checked), [true, false, false]);
    r = izbor(false, false);
    const n2 = saIzborom(r);
    r.p[2].checked = true;
    upisi(n2);
    r = izbor(true, false);
    saIzborom(r);
    jednako("ni kad prije ništa nije bilo izabrano", r.p.map((p) => p.checked), [true, false, false]);
    zamijeni((a) => { a.m.primatelj.checked = true; });
    jednako("odabrani primatelji pisma se ne pamte", [otvoriAkt("vodostaj 2", "stara").m.primatelj.checked, [...spremljeno.keys()].filter((k) => k.startsWith("neposlano:")).length], [false, 0]);
  });
  proba("drugi obrazac: redoslijed slanja", "", () => {
    const jedan = (action, zadano) => {
      const p = { oznaka: polje("oznaka_obrasca", "x", { type: "hidden", atributi: { "data-zadrzi": "" } }), tekst: polje("tekst", zadano || "", { type: "textarea" }) };
      return { p, f: obrazac(action, Object.values(p)) };
    };
    const stranica = (adrese, put, natrag) => { const o = adrese.map((a) => jedan(a)); o.vrh = otvori(put || "/akti/1", "pero", o.map((x) => x.f), natrag); return o; };
    const cisto = (odgovara) => { spremljeno.clear(); kolacici.clear(); program = odgovara; };
    const neposlano = () => [...spremljeno.keys()].filter((k) => k.startsWith("neposlano:")).length;
    const par = ["/a", "/b"], isti = ["/b", "/b"];
    cisto("1");
    let [a, b] = stranica(par);
    b.p.tekst.value = "obiđi nasip";
    a.p.tekst.value = "prvi";
    a.f.posalji();
    [a, b] = stranica(par);
    jednako("neposlano je vraćeno", b.p.tekst.value, "obiđi nasip");
    b.f.posalji();
    [a, b] = stranica(par);
    jednako("poslano se poslije ne vraća kao neposlano", [b.p.tekst.value, neposlano()], ["", 0]);
    cisto("1");
    [a, b] = stranica(par);
    b.p.tekst.value = "obiđi nasip";
    a.f.posalji();
    [a, b] = stranica(par);
    program = "0";
    b.p.tekst.value = "obiđi nasip i ustavu";
    b.f.posalji();
    [a, b] = stranica(par, "/akti/1?error=x");
    jednako("uz grešku se vrati zadnje poslano, ne starije", b.p.tekst.value, "obiđi nasip i ustavu");
    cisto("1");
    [a, b] = stranica(isti);
    a.p.tekst.value = "prvi";
    b.p.tekst.value = "drugi zadatak";
    a.f.posalji();
    [a, b] = stranica(isti);
    jednako("uz dva ista obrasca tekst se vrati u svoj", [a.p.tekst.value, b.p.tekst.value], ["", "drugi zadatak"]);
    cisto("0");
    [a, b] = stranica(isti);
    a.p.tekst.value = "krivi dan";
    a.f.posalji();
    [a, b] = stranica(isti, "/akti/1?error=x");
    jednako("isti obrazac na uskom i širokom zaslonu: odbijeno je u oba", [a.p.tekst.value, b.p.tekst.value], ["krivi dan", "krivi dan"]);
    program = "1";
    a.p.tekst.value = "pravi dan";
    a.f.posalji();
    [a, b] = stranica(isti);
    jednako("a poslije spremanja nije ni u jednom", [a.p.tekst.value, b.p.tekst.value, neposlano()], ["", "", 0]);
    cisto("1");
    [a, b] = stranica(par);
    a.p.tekst.value = "prvi";
    a.f.posalji();
    [a, b] = stranica(par, "/akti/1", window.history.state);
    jednako("Natrag vrati poslano", a.p.tekst.value, "prvi");
    b.p.tekst.value = "drugi";
    b.f.posalji();
    [a, b] = stranica(par);
    jednako("već poslano se ne pamti kao neposlano ni kad se pošalje drugi", [a.p.tekst.value, neposlano()], ["", 0]);
    cisto("");
    [a, b] = stranica(par);
    b.p.tekst.value = "pogrešno";
    b.f.posalji();
    [a, b] = stranica(par);
    program = "1";
    a.p.tekst.value = "prvi";
    a.f.posalji();
    let s = stranica(par);
    odgovor = true;
    s.vrh.flatMap((e) => e.dijelovi || []).find((e) => e && e.textContent === "Odbaci upisano").klik();
    jednako("odbačeno se ne vraća", [stranica(par)[1].p.tekst.value, neposlano()], ["", 0]);
  });
  console.log(greske.length ? greske.join("\n") : "sve u redu");
}
setTimeout(pokreni);
