// Proba pamćenja upisanog (initZadrziUpisano u app.js) s najmanjim lažnim
// DOM-om. SKRIPTA je kod iz app.js, a PRIJAVA iz prijava.js, koje dopiše test. Spremište kartice
// preživi otvaranje nove stranice, a obrazac nastaje iznova.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

const spremljeno = new Map();
let otvoreno = "", odgovor = true;
const sessionStorage = new Proxy({
  getItem: (k) => (spremljeno.has(k) ? spremljeno.get(k) : null), setItem: (k, v) => spremljeno.set(k, String(v)), removeItem: (k) => spremljeno.delete(k),
}, { ownKeys: () => [...spremljeno.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) });
class Event { constructor(vrsta) { this.type = vrsta; } }
let window = { sessionStorage }, document = { querySelector: () => null, getElementById: () => null };
const sklopljeno = () => ({ open: false, parentElement: { closest: () => null } });

function polje(name, value, vise) {
  return Object.assign({ name, value, type: "text", checked: false, files: [], slusaci: [], atributi: {},
    details: null, closest() { return this.details; },
    hasAttribute(a) { return a in this.atributi; },
    dispatchEvent() { this.slusaci.forEach((s) => s(this)); } }, vise);
}
function obrazac(action, elements, atributi) {
  const slusaci = [];
  return { elements, dataset: {}, posalji: (zaustavljeno, gumb) => slusaci.forEach((s) => s({ defaultPrevented: Boolean(zaustavljeno), submitter: gumb && { name: gumb } })), getAttribute: (a) => (a === "action" ? action : (atributi || {})[a] || null), addEventListener: (v, s) => slusaci.push(s) };
}
// naslov stranice, kao data-naziv-stranice: na nacrtu b ga nema
const naslov = (put) => (/\/b\//.test(put) ? null : { getAttribute: () => (/vodocuvar/.test(put) ? "Dnevni list" : ""), textContent: " Nacrt \n prijave " });
const BEZ_SATA = (t) => t.replace(/\d\d:\d\d/, "SAT");
// otvori izvrši skriptu na novoj stranici i vrati što je dodala na vrh
function otvori(put, osoba, obrasci) {
  const vrh = [];
  const [pathname, upit] = put.split("?");
  window = { sessionStorage, confirm: () => odgovor, location: { pathname, search: upit ? "?" + upit : "", replace: (kamo) => { otvoreno = kamo; } } };
  document = {
    body: { dataset: { osoba } }, querySelectorAll: () => obrasci, querySelector: (s) => (/naziv-stranice/.test(s) ? naslov(pathname) : /alert-danger/.test(s) ? (upit && /error/.test(upit) ? { textContent: "Zadatak nije spremljen", after() {}, append: (...e) => vrh.push(...e) } : null) : { prepend: (e) => vrh.push(e) }),
    createElement: () => ({ dijelovi: [], append(...e) { this.dijelovi.push(...e); }, addEventListener(v, r) { this.klik = r; }, remove() { this.maknuto = true; } }),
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

function proba(sto, poslije) {
  spremljeno.clear();
  const n = nacrt("a");
  otvori("/prijave/a/uredi", "pero", [n.f]);
  upisi(n);
  if (/tajna/.test([...spremljeno.values()].join())) greske.push(sto + ": lozinka je zapamćena");
  poslije();
}

function pokreni() {
  proba("greška", () => {
    const n = nacrt("a");
    let slozeno = "";
    n.p.redci.slusaci.push((p) => { slozeno = p.value; });
    n.p.redak1.slusaci.push(() => { n.p.redak2.value = "pregaženo"; });
    jednako("uz grešku piše da je vraćeno", otvori("/prijave/a/uredi?error=x", "pero", [n.f])[0], ". Upisano je vraćeno u obrazac. ");
    jednako("greška vraća upisano", stanje(n), PUNO);
    jednako("skripta retka dobije popis", slozeno, "[1,2]");
    jednako("uz fotografije", n.napomene, ["Fotografije (2) nisu spremljene. Snimi ih ili dodaj ponovno."]);
    jednako("otvoren je samo odjeljak s vraćenim poljem", [n.p.sklopljen.details.open, n.p.nedirnut.details.open], [true, false]);
    const opet = nacrt("a");
    otvori("/prijave/a/uredi?error=x", "pero", [opet.f]);
    jednako("vraća se i kad se stranica ponovno učita", stanje(opet), PUNO);
    otvori("/prijave/a", "pero", []);
    const poslije = nacrt("a");
    otvori("/prijave/a/uredi?error=y", "pero", [poslije.f]);
    jednako("poslije spremanja se ne vraća", stanje(poslije), PRAZNO);
  });
  proba("odbacivanje vraćenog", () => {
    const n = nacrt("a");
    const gumb = otvori("/prijave/a/uredi?za=1&error=x", "pero", [n.f])[1];
    jednako("natpis gumba", gumb.textContent, "Odbaci upisano");
    odgovor = false;
    gumb.klik();
    jednako("bez potvrde se ništa ne briše", [spremljeno.size, otvoreno], [1, ""]);
    odgovor = true;
    gumb.klik();
    jednako("upisano je zaboravljeno, a stranica se otvara bez greške", [spremljeno.size, otvoreno], [0, "/prijave/a/uredi?za=1"]);
    const poslan = nacrt("a"), vracen = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [poslan.f]);
    upisi(poslan);
    vracen.f.getAttribute = (a) => ({ action: "/prijave", "data-prazan": "/prijave/nova?vrsta=x" })[a] || null;
    otvori("/prijave/a/uredi?naslov=y&error=x", "pero", [vracen.f])[1].klik();
    jednako("obrazac koji vraća i poslužitelj otvara se prazan", [spremljeno.size, otvoreno], [0, "/prijave/nova?vrsta=x"]);
  });
  proba("isti obrazac dvaput na stranici", () => {
    const uzak = nacrt("a"), sirok = nacrt("a");
    otvori("/prijave/a/uredi?error=x", "pero", [uzak.f, sirok.f]);
    jednako("vraća se u oba", [stanje(uzak), stanje(sirok)], [PUNO, PUNO]);
  });
  proba("zaustavljeno slanje", () => {
    spremljeno.clear();
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    n.f.posalji(true);
    jednako("zaustavljeno slanje se ne pamti", spremljeno.size, 0);
  });
  proba("polje se ne vraća", () => {
    const n = nacrt("a");
    n.p.naslov.atributi["data-ne-vracaj"] = "";
    otvori("/prijave/a/uredi?error=x", "pero", [n.f]);
    jednako("polje s data-ne-vracaj ostaje kakvo je", [n.p.naslov.value, n.p.redak1.value], ["", "prvi"]);
  });
  proba("vrijeme spremljenog nacrta", () => {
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
  proba("dio posla je obavljen", () => {
    const n = nacrt("a");
    otvori("/prijave/a/uredi?djelomicno=1&error=x", "pero", [n.f]);
    jednako("djelomično obavljeno se ne vraća", stanje(n), PRAZNO);
  });
  proba("poslije probe akta", () => {
    const slanje = nacrt("a");
    otvori("/prijave/a/uredi?vrati=1&success=x", "pero", [slanje.f]);
    jednako("poslije pravog slanja se ne vraća", stanje(slanje), PRAZNO);
    upisi(slanje);
    slanje.f.posalji(false, "proba");
    const n = nacrt("a");
    otvori("/prijave/a/uredi?vrati=1&success=x", "pero", [n.f]);
    jednako("izbor i adrese ostaju", [n.p.naslov.value, spremljeno.size], ["Oštećena rampa", 1]);
  });
  proba("bez greške", () => {
    const n = nacrt("a");
    otvori("/prijave/a/uredi", "pero", [n.f]);
    jednako("spremljen obrazac se ne vraća", stanje(n), PRAZNO);
  });
  proba("drugi zapis", () => {
    const n = nacrt("b");
    otvori("/prijave/b/uredi?error=x", "pero", [n.f]);
    jednako("upisano ne ide u drugi zapis", stanje(n), PRAZNO);
  });
  proba("spremljeno", () => {
    jednako("poslije spremanja nema poruke", otvori("/prijave/a", "pero", []).length, 0);
    jednako("poslije spremanja je zaboravljeno", spremljeno.size, 0);
  });
  proba("istekla prijava", () => {
    PRIJAVA();
    // drugi nacrt i drugi, spremljen obrazac ne diraju ono što čeka
    otvori("/prijave/b/uredi", "pero", [nacrt("b").f]);
    const drugi = obrazac("/profile/update", [polje("telefon", "")]);
    otvori("/profile", "pero", [drugi]);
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
  proba("dnevni list", () => {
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
  proba("tekst koji je vratio preglednik", () => {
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
  proba("obrasca više nema", () => {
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
  proba("odbačeno", () => {
    PRIJAVA();
    const poruka = otvori("/", "pero", [])[0];
    poruka.dijelovi.find((d) => d.klik).klik();
    jednako("odbačeno se zaboravlja", [spremljeno.size, poruka.maknuto], [0, true]);
  });
  proba("više nespremljenih obrazaca", () => {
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
  proba("druga osoba", () => {
    PRIJAVA();
    jednako("druga osoba ne vidi ništa", otvori("/", "ana", []).length, 0);
    jednako("i upisano je obrisano", spremljeno.size, 0);
  });
  console.log(greske.length ? greske.join("\n") : "sve u redu");
}
setTimeout(pokreni);
