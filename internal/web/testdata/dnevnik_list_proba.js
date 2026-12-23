// Proba skripte lista dnevnika (web/static/js/dnevnik-list.js) u Nodeu, s
// najmanjim lažnim DOM-om: samo ono što skripta dira. Go test na kraj ove
// datoteke doda skriptu kao funkciju SKRIPTA. Ispiše JSON s brojem
// slučajeva i popisom grešaka.
"use strict";

const LIST = "/dnevnici/D1/listovi/L1";
const greske = [];
let slucajeva = 0;
let env;

function polje(name, vrijednost, o) {
  o = o || {};
  const tip = o.type || "text";
  const p = { name, type: tip, tagName: o.tagName || "INPUT", disabled: false, dataset: {} };
  if (tip === "checkbox") {
    p.checked = p.defaultChecked = !!vrijednost;
  } else {
    p.defaultValue = vrijednost;
    // jednoredno polje izbaci prijelom retka iz vrijednosti, kao preglednik
    p.value = p.tagName === "TEXTAREA" ? vrijednost : String(vrijednost).replace(/[\r\n]+/g, "");
  }
  return p;
}

function izbor(name, odabrano, broj) {
  const options = [];
  for (let i = 0; i < broj; i++) options.push({ defaultSelected: i === odabrano });
  return { name, tagName: "SELECT", type: "select-one", options, selectedIndex: odabrano, disabled: false, dataset: {} };
}

function gumb(natpis, formaction) {
  const atributi = formaction ? { formaction } : {};
  return { tagName: "BUTTON", type: "submit", name: "", natpis, disabled: false, dataset: {}, formaction,
    hasAttribute: (n) => n in atributi };
}

function element() {
  const atributi = {};
  return { className: "", textContent: "", setAttribute: (k, v) => { atributi[k] = v; }, atributi,
    remove() { if (this.roditelj) this.roditelj.djeca = this.roditelj.djeca.filter((d) => d !== this); } };
}

function obrazac(klasa, action, elementi, dodatno) {
  const f = Object.assign({ className: klasa, action, method: "post", elements: elementi, dataset: {}, djeca: [], atributi: {} }, dodatno);
  elementi.forEach((e) => { e.form = f; });
  f.querySelector = (sel) => (sel === ".lista-poruka" ? f.djeca.find((d) => d.className.includes("lista-poruka")) || null : null);
  f.querySelectorAll = (sel) => (sel === "button" ? f.elements.filter((e) => e.tagName === "BUTTON") : []);
  f.prepend = (n) => { n.roditelj = f; f.djeca.unshift(n); };
  f.removeAttribute = (n) => { delete f.atributi[n]; };
  f.replaceWith = (n) => { env.obrasci = env.obrasci.map((x) => (x === f ? n : x)); };
  f.requestSubmit = (g) => posalji(f, g);
  f.polje = (ime) => f.elements.find((e) => e.name === ime);
  f.gumb = (natpis) => f.elements.find((e) => e.natpis === natpis);
  f.poruka = () => f.djeca.find((d) => d.className.includes("lista-poruka")) || null;
  return f;
}

function obrazacUvjeta() {
  return obrazac("lista-uvjeti", LIST + "/uvjeti", [
    polje("label", ""), polje("conditions", "sunčano"), polje("temperature", "12"),
    polje("weather_edited", "0", { type: "hidden" }),
    polje("water_levels", "Rijeka - Primjerovo: 210 cm\nRijeka - Probno: 98 cm"),
    polje("vodostaji_prije", "Rijeka - Primjerovo: 210 cm\nRijeka - Probno: 98 cm", { type: "hidden" }),
    izbor("rating", 0, 4), polje("rating_note", ""),
    polje("staff_name", "STROJAR"), polje("staff_n", "2"),
    gumb("+ Još jedan redak"), gumb("Spremi uvjete"), gumb("Povuci", LIST + "/vrijeme"),
  ]);
}

// Nova stranica: obrasci lista, odgovori na pitanja i poslužitelj zadani
// slučajem. Svaki slučaj pokreće skriptu iznova.
function stranica(o) {
  o = o || {};
  const slusaci = { hvatanje: [], dizanje: [] };
  env = { pitanja: [], odgovori: (o.odgovori || []).slice(), poslano: [], zahtjevi: [], obrasci: [], stranice: o.stranice || {} };
  const uvjeti = obrazacUvjeta();
  const upis = obrazac("lista-novi-upis", LIST + "/upisi", [polje("text", "", { tagName: "TEXTAREA" }), polje("kind", "OPIS"), gumb("Upiši")]);
  const potvrdi = obrazac("lista-potvrdi", LIST + "/potvrdi", [gumb("Potvrdi list")],
    { dataset: { potvrda: "Potvrditi list 1 za izvođača?" }, atributi: { onsubmit: "return confirm(this.dataset.potvrda)" } });
  potvrdi.onsubmit = function () { return globalThis.window.confirm(this.dataset.potvrda); };
  const storno = obrazac("", "/dnevnici/D1/upisi/U1/storno", [gumb("Poništi")]);
  env.obrasci = [uvjeti, upis, potvrdi, storno];

  globalThis.location = { href: "http://proba" + LIST, pathname: LIST };
  globalThis.window = { confirm: (p) => { env.pitanja.push(p); return env.odgovori.length ? env.odgovori.shift() : false; },
    addEventListener: () => {} };
  globalThis.document = {
    currentScript: { dataset: { dnevnik: "D1" } },
    querySelector: (sel) => env.obrasci.find((f) => "form." + f.className === sel) || null,
    addEventListener: (tip, fn, hvatanje) => { if (tip === "submit") slusaci[hvatanje ? "hvatanje" : "dizanje"].push(fn); },
    createElement: element,
    importNode: (n) => n,
  };
  globalThis.FormData = function (f) {
    const polja = f.elements.filter((e) => e.name && !e.disabled).map((e) => [e.name, e.value]);
    this[Symbol.iterator] = () => polja[Symbol.iterator]();
  };
  globalThis.DOMParser = function () {
    this.parseFromString = (html) => ({ querySelector: (sel) => (sel === "form.lista-uvjeti" ? env.stranice[html] || null : null) });
  };
  globalThis.fetch = (adresa, opcije) => {
    // poslužitelj čita samo application/x-www-form-urlencoded (ParseForm)
    env.zahtjevi.push({ adresa, metoda: opcije.method, tijelo: opcije.body instanceof URLSearchParams ? opcije.body : null });
    return new Promise((ok, ne) => { env.zavrsi = (odg) => (odg ? ok(odg) : ne(new TypeError("Failed to fetch"))); });
  };
  env.slusaci = slusaci;
  SKRIPTA();
  return { uvjeti, upis, potvrdi, storno };
}

// Slanje obrasca kao u pregledniku: hvatanje na dokumentu, onsubmit
// obrasca, dizanje; bez preventDefault preglednik ode na adresu.
function posalji(f, g) {
  if (g && g.disabled) return;
  const e = { target: f, submitter: g || null, defaultPrevented: false, zaustavljen: false,
    preventDefault() { this.defaultPrevented = true; }, stopPropagation() { this.zaustavljen = true; } };
  for (const fn of env.slusaci.hvatanje) { if (!e.zaustavljen) fn(e); }
  if (!e.zaustavljen && f.onsubmit && f.onsubmit() === false) e.preventDefault();
  for (const fn of env.slusaci.dizanje) { if (!e.zaustavljen) fn(e); }
  if (!e.defaultPrevented) env.poslano.push({ adresa: (g && g.formaction) || f.action, gumb: g && g.natpis });
}

const korak = () => new Promise((r) => setTimeout(r, 0));
function odgovor(put, upit, ok) {
  return { url: "http://proba" + put + (upit ? "?" + upit : ""), ok: ok !== false, text: () => Promise.resolve("odgovor") };
}

function ocekuj(uvjet, opis) {
  if (!uvjet) greske.push(slucaj + ": " + opis + " | pitanja " + JSON.stringify(env.pitanja) + " | poslano " + JSON.stringify(env.poslano));
}
let slucaj = "";
async function proba(ime, fn) {
  slucaj = ime;
  slucajeva++;
  try { await fn(); } catch (g) { greske.push(ime + ": " + g.stack); }
}

(async () => {
  await proba("Spremi uvjete uz započet upis ide u pozadini", async () => {
    const novi = obrazacUvjeta();
    const s = stranica({ stranice: { odgovor: novi } });
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    s.uvjeti.polje("label").value = "košnja";
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    ocekuj(env.poslano.length === 0, "stranica se ne smije učitati ponovno");
    ocekuj(env.zahtjevi.length === 1 && env.zahtjevi[0].adresa === LIST + "/uvjeti" && env.zahtjevi[0].metoda === "POST", "uvjeti idu na svoju adresu");
    ocekuj(env.zahtjevi[0].tijelo && env.zahtjevi[0].tijelo.get("label") === "košnja" && env.zahtjevi[0].tijelo.get("staff_n") === "2",
      "uvjeti idu kao obično slanje obrasca, sa svim poljima");
    ocekuj(s.upis.gumb("Upiši").disabled && s.uvjeti.gumb("Spremi uvjete").disabled, "gumbi su zauzeti dok slanje traje");
    posalji(s.upis, s.upis.gumb("Upiši"));
    posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
    ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 1, "dok slanje traje ništa drugo ne odlazi");
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await korak(); await korak(); await korak();
    ocekuj(document.querySelector("form.lista-uvjeti") === novi, "obrazac uvjeta zamijenjen je onim iz odgovora");
    ocekuj(novi.poruka() && novi.poruka().textContent === "Uvjeti na listu su spremljeni.", "piše da su uvjeti spremljeni");
    ocekuj(s.upis.polje("text").value === "Bager je stigao u 9 h.", "novi upis ostaje netaknut");
    ocekuj(!s.upis.gumb("Upiši").disabled, "gumbi su opet slobodni");
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/upisi", "nakon spremanja Upiši ide bez pitanja");
  });

  for (const [ime, odg, tekst] of [
    ["odbijeno spremanje", () => odgovor(LIST, "error=Obrazlo%C5%BEenje+je+obvezno+kad+su+uvjeti+nemogu%C4%87i."), "Obrazloženje je obvezno kad su uvjeti nemogući."],
    ["istekla prijava", () => odgovor("/login", ""), "prijava je istekla"],
    ["prekid veze", () => null, "veza s poslužiteljem je prekinuta"],
    ["neočekivan odgovor", () => odgovor(LIST, "", false), "poslužitelj nije odgovorio kako treba"],
  ]) {
    await proba("Spremanje u pozadini: " + ime, async () => {
      const s = stranica();
      s.upis.polje("text").value = "Bager je stigao u 9 h.";
      s.uvjeti.polje("rating").selectedIndex = 3;
      posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
      env.zavrsi(odg());
      await korak(); await korak(); await korak();
      ocekuj(document.querySelector("form.lista-uvjeti") === s.uvjeti, "obrazac uvjeta ostaje");
      ocekuj(s.uvjeti.poruka() && s.uvjeti.poruka().textContent.includes(tekst) && s.uvjeti.poruka().className.includes("alert-danger"),
        "poruka o neuspjehu: " + (s.uvjeti.poruka() && s.uvjeti.poruka().textContent));
      ocekuj(s.uvjeti.polje("rating").selectedIndex === 3 && s.upis.polje("text").value === "Bager je stigao u 9 h.", "ništa se ne gubi");
      ocekuj(env.poslano.length === 0 && !s.uvjeti.gumb("Spremi uvjete").disabled, "stranica ostaje, gumbi slobodni");
    });
  }

  await proba("Spremi uvjete bez započetog upisa šalje obrazac kao i prije", async () => {
    const s = stranica();
    s.uvjeti.polje("label").value = "košnja";
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    ocekuj(env.zahtjevi.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/uvjeti", "obično slanje");
    await korak();
    ocekuj(s.uvjeti.gumb("Spremi uvjete").disabled && s.upis.gumb("Upiši").disabled, "gumbi su zauzeti dok stranica odlazi");
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    ocekuj(env.poslano.length === 1, "dvostruki klik ne šalje drugi put");
  });

  await proba("Upiši uz nespremljene uvjete: spremi zajedno", async () => {
    const s = stranica({ odgovori: [true], stranice: { odgovor: obrazacUvjeta() } });
    s.uvjeti.polje("staff_n").value = "3";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu nisu spremljeni. Spremiti ih zajedno s upisom?", "pitanje");
    ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 1, "prvo idu uvjeti");
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await korak(); await korak(); await korak();
    ocekuj(env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/upisi" && env.poslano[0].gumb === "Upiši", "zatim upis, istim gumbom");
    ocekuj(env.pitanja.length === 1, "pita se jednom");
  });

  await proba("Upiši uz nespremljene uvjete: uvjeti ne prođu", async () => {
    const s = stranica({ odgovori: [true] });
    s.uvjeti.polje("staff_n").value = "3";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    env.zavrsi(odgovor(LIST, "error=Broj+mora+biti+cijeli."));
    await korak(); await korak(); await korak();
    ocekuj(env.poslano.length === 0, "upis se ne šalje");
    ocekuj(s.uvjeti.poruka() && s.uvjeti.poruka().textContent === "Broj mora biti cijeli.", "poruka poslužitelja");
    ocekuj(s.uvjeti.polje("staff_n").value === "3" && s.upis.polje("text").value === "Bager je stigao u 9 h.", "sve ostaje na stranici");
  });

  await proba("Upiši uz nespremljene uvjete: bez njih", async () => {
    const s = stranica({ odgovori: [false, true] });
    s.uvjeti.polje("conditions").value = "kiša";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja[1] === "Uvjeti na listu nisu spremljeni i izgubit će se. Upisati bez njih?", "drugo pitanje: " + env.pitanja[1]);
    ocekuj(env.zahtjevi.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/upisi", "upis odlazi bez uvjeta");
  });

  await proba("Upiši uz nespremljene uvjete: odustani", async () => {
    const s = stranica({ odgovori: [false, false] });
    s.uvjeti.polje("conditions").value = "kiša";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.zahtjevi.length === 0 && env.poslano.length === 0 && env.pitanja.length === 2, "ništa ne odlazi");
  });

  await proba("Povuci: Vodostaji se ne broje, ostali uvjeti i upis da", async () => {
    let s = stranica();
    s.uvjeti.polje("water_levels").value = "Rijeka - Primjerovo: 215 cm";
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.pitanja.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/vrijeme", "samo Vodostaji: bez pitanja");
    s = stranica({ odgovori: [false] });
    s.uvjeti.polje("rating_note").value = "blato";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu i novi upis nisu spremljeni i izgubit će se. Nastaviti bez spremanja?", "pitanje: " + env.pitanja[0]);
    ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 0, "uz Odustani ništa ne odlazi");
  });

  await proba("Potvrdi list pita jednom", async () => {
    let s = stranica({ odgovori: [true] });
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
    ocekuj(env.pitanja.length === 1 && env.pitanja[0] === "Novi upis nije spremljen i izgubit će se. Potvrditi list 1 za izvođača bez spremanja?", "jedno pitanje");
    ocekuj(env.poslano.length === 1 && !("onsubmit" in s.potvrdi.atributi), "list odlazi, onsubmit maknut");
    s = stranica({ odgovori: [false] });
    posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
    ocekuj(env.pitanja.length === 1 && env.pitanja[0] === "Potvrditi list 1 za izvođača?" && env.poslano.length === 0, "bez izmjena samo potvrda");
  });

  await proba("Prijelom retka u Vodostajima nije izmjena", async () => {
    const s = stranica({ odgovori: [true] });
    posalji(s.storno, s.storno.gumb("Poništi"));
    ocekuj(env.pitanja.length === 0 && env.poslano.length === 1, "bez pitanja");
  });

  await proba("Drugi obrazac: pita za oboje", async () => {
    const s = stranica({ odgovori: [false] });
    s.uvjeti.polje("temperature").value = "14";
    s.upis.polje("kind").value = "NALOG";
    posalji(s.storno, s.storno.gumb("Poništi"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu i novi upis nisu spremljeni i izgubit će se. Nastaviti bez spremanja?" && env.poslano.length === 0, "pitanje i Odustani");
  });

  console.log(JSON.stringify({ slucajeva, greske }));
})();
