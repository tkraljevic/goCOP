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
  const p = { name, type: tip, tagName: o.tagName || "INPUT", disabled: false, dataset: {}, validity: { valid: true },
    labels: o.natpis ? [{ textContent: o.natpis }] : [], closest: (sel) => (sel === ".lista-redak" ? o.redak || null : null) };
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
  const g = { tagName: "BUTTON", type: "submit", name: "", natpis, disabled: false, dataset: {}, formaction,
    hasAttribute: (n) => n in atributi, closest: () => null,
    focus(op) { env.fokus = g; env.fokusOp = op; } };
  // poruka ide iza pritisnutog gumba; pamti se uz koji gumb stoji
  g.after = (n) => { n.roditelj = g.form; n.uz = g; g.form.djeca.push(n); };
  return g;
}

function element() {
  const atributi = {};
  return { className: "", textContent: "", setAttribute: (k, v) => { atributi[k] = v; }, atributi,
    scrollIntoView(op) { env.pomaci.push(op); },
    remove() { if (this.roditelj) this.roditelj.djeca = this.roditelj.djeca.filter((d) => d !== this); } };
}

function obrazac(klasa, action, elementi, dodatno) {
  const f = Object.assign({ className: klasa, action, method: "post", elements: elementi, dataset: {}, djeca: [], atributi: {},
    valjan: true, provjera: 0, inertPovijest: [] }, dodatno);
  let inert = false;
  Object.defineProperty(f, "inert", { get: () => inert, set: (v) => { inert = !!v; f.inertPovijest.push(inert); } });
  elementi.forEach((e) => { e.form = f; });
  const gumbi = () => f.elements.filter((e) => e.tagName === "BUTTON");
  f.querySelector = (sel) => (sel === ".lista-poruka" ? f.djeca.find((d) => d.className.includes("lista-poruka")) || null
    : sel === "button" ? gumbi()[0] || null : null);
  f.querySelectorAll = (sel) => (sel === "button" ? gumbi() : []);
  f.prepend = (n) => { n.roditelj = f; f.djeca.unshift(n); };
  f.hasAttribute = (n) => n in f.atributi;
  f.removeAttribute = (n) => { delete f.atributi[n]; env.promjene.forEach((m) => m(f, n)); };
  f.replaceWith = (n) => { env.obrasci = env.obrasci.map((x) => (x === f ? n : x)); };
  f.reportValidity = () => { f.provjera++; return f.valjan; };
  // kao preglednik: requestSubmit dok traje submit istog obrasca ne radi
  // ništa, a neispravan obrazac ne javi događaj
  f.requestSubmit = (g) => { if (!f.saljeSe && f.valjan) posalji(f, g); };
  f.polje = (ime) => f.elements.find((e) => e.name === ime);
  f.gumb = (natpis) => f.elements.find((e) => e.natpis === natpis);
  f.poruka = () => f.djeca.find((d) => d.className.includes("lista-poruka")) || null;
  return f;
}

function obrazacUvjeta(oznaka) {
  // redak osoblja: broj zna naziv uz koji stoji
  const redak = { querySelector: (sel) => (sel === "[name=staff_name]" ? f.polje("staff_name") : null) };
  const f = obrazac("lista-uvjeti", LIST + "/uvjeti", [
    polje("label", oznaka || ""), polje("conditions", "sunčano"), polje("temperature", "12"),
    polje("weather_edited", "0", { type: "hidden" }),
    polje("water_levels", "Rijeka - Primjerovo: 210 cm\nRijeka - Probno: 98 cm"),
    polje("vodostaji_prije", "Rijeka - Primjerovo: 210 cm\nRijeka - Probno: 98 cm", { type: "hidden" }),
    izbor("rating", 0, 4), polje("rating_note", ""),
    polje("staff_name", "STROJAR", { redak }), polje("staff_n", "2", { type: "number", natpis: "Broj", redak }),
    gumb("+ Još jedan redak"), gumb("Spremi uvjete"), gumb("Povuci", LIST + "/vrijeme"),
  ]);
  return f;
}

// Stranica iz odgovora: obrazac uvjeta, naslov lista i ekipa za „Novi list”
function odgovorStranica(oznaka) {
  return { uvjeti: obrazacUvjeta(oznaka), naslov: { textContent: "List 1 · 9. 10. 2026." + (oznaka ? " · " + oznaka : "") },
    ekipa: { defaultValue: oznaka || "", value: oznaka || "" } };
}

// Nova stranica: obrasci lista, odgovori na pitanja i poslužitelj zadani
// slučajem. Svaki slučaj pokreće skriptu iznova.
function stranica(o) {
  o = o || {};
  const slusaci = { hvatanje: [], dizanje: [], prozor: {} };
  env = { pitanja: [], odgovori: (o.odgovori || []).slice(), poslano: [], zahtjevi: [], obrasci: [], stranice: o.stranice || {},
    promjene: [], cekanja: [], razlozi: 0, pomaci: [], rokovi: [] };
  const uvjeti = obrazacUvjeta();
  const upis = obrazac("lista-novi-upis", LIST + "/upisi", [polje("text", "", { tagName: "TEXTAREA" }), polje("kind", "OPIS"), gumb("Upiši")]);
  const potvrdi = obrazac("lista-potvrdi", LIST + "/potvrdi", [gumb("Potvrdi list")],
    { dataset: { potvrda: "Potvrditi list 1 za izvođača?" }, atributi: { onsubmit: "return confirm(this.dataset.potvrda)" } });
  potvrdi.onsubmit = function () { return globalThis.window.confirm(this.dataset.potvrda); };
  const storno = obrazac("", "/dnevnici/D1/upisi/U1/storno", [gumb("Poništi")]);
  env.obrasci = [uvjeti, upis, potvrdi, storno];
  env.naslov = { textContent: "List 1 · 9. 10. 2026.", replaceWith(n) { env.naslov = n; } };
  env.ekipa = { defaultValue: "", value: "" };

  globalThis.location = { href: "http://proba" + LIST, pathname: LIST };
  globalThis.window = { confirm: (p) => { env.pitanja.push(p); return env.odgovori.length ? env.odgovori.shift() : false; },
    addEventListener: (tip, fn) => { (slusaci.prozor[tip] = slusaci.prozor[tip] || []).push(fn); },
    odziv: { gumb: (natpis, g) => { const c = { natpis, gumb: g, gotovo: false }; env.cekanja.push(c); return () => { c.gotovo = true; }; } } };
  // rok spremanja skripta postavi sama; slučaj ga istekne kad hoće (istekni)
  globalThis.setTimeout = (fn, ms) => {
    if (ms < 1000) return pravi.setTimeout(fn, ms);
    const t = { fn, ms, obrisan: false };
    env.rokovi.push(t);
    return t;
  };
  globalThis.clearTimeout = (t) => { if (t && typeof t === "object" && "obrisan" in t) t.obrisan = true; else pravi.clearTimeout(t); };
  globalThis.document = {
    currentScript: { dataset: { dnevnik: "D1" } },
    querySelector: (sel) => (sel === "h1.page-title" ? env.naslov : sel === "#novi-list-ekipa" ? env.ekipa
      : env.obrasci.find((f) => "form." + f.className === sel) || null),
    querySelectorAll: (sel) => (sel === ".lista-poruka" ? env.obrasci.flatMap((f) => f.djeca.filter((d) => d.className.includes("lista-poruka"))) : []),
    addEventListener: (tip, fn, hvatanje) => { if (tip === "submit") slusaci[hvatanje ? "hvatanje" : "dizanje"].push(fn); },
    createElement: element,
    importNode: (n) => n,
    body: { ime: "body" },
    activeElement: null,
  };
  // prompt za razlog poništenja, kao na stranici: slušač na dokumentu,
  // prijavljen prije skripte lista
  slusaci.dizanje.push((e) => { if (e.target === storno && !e.defaultPrevented) env.razlozi++; });
  globalThis.MutationObserver = function (fn) {
    const m = (f, ime) => { if (this.prati === f && this.imena.includes(ime)) fn([]); };
    this.observe = (f, op) => { this.prati = f; this.imena = op.attributeFilter; env.promjene.push(m); };
    this.disconnect = () => { env.promjene = env.promjene.filter((x) => x !== m); };
  };
  globalThis.FormData = function (f) {
    const polja = f.elements.filter((e) => e.name && !e.disabled).map((e) => [e.name, e.value]);
    this[Symbol.iterator] = () => polja[Symbol.iterator]();
  };
  globalThis.DOMParser = function () {
    this.parseFromString = (html) => {
      const st = env.stranice[html] || {};
      return { querySelector: (sel) => (sel === "form.lista-uvjeti" ? st.uvjeti || null : sel === "h1.page-title" ? st.naslov || null
        : sel === "#novi-list-ekipa" ? st.ekipa || null : null) };
    };
  };
  globalThis.fetch = (adresa, opcije) => {
    // poslužitelj čita samo application/x-www-form-urlencoded (ParseForm)
    env.zahtjevi.push({ adresa, metoda: opcije.method, tijelo: opcije.body instanceof URLSearchParams ? opcije.body : null, signal: opcije.signal });
    return new Promise((ok, ne) => {
      env.zavrsi = (odg) => (odg ? ok(odg) : ne(new TypeError("Failed to fetch")));
      if (opcije.signal) opcije.signal.addEventListener("abort", () => ne(new DOMException("prekinuto", "AbortError")));
    });
  };
  env.slusaci = slusaci;
  SKRIPTA();
  return { uvjeti, upis, potvrdi, storno };
}

// Slanje obrasca kao u pregledniku: hvatanje na dokumentu, onsubmit
// obrasca, dizanje na dokumentu, pa odziv.js na prozoru (zauzme obrazac
// atributom data-odziv-salje); bez preventDefault preglednik ode na adresu,
// s gumbom samo ako tada nije onemogućen.
function posalji(f, g) {
  if (g && g.disabled) return;
  const e = { target: f, submitter: g || null, defaultPrevented: false, zaustavljen: false,
    preventDefault() { this.defaultPrevented = true; }, stopPropagation() { this.zaustavljen = true; } };
  f.saljeSe = true;
  try {
    for (const fn of env.slusaci.hvatanje) { if (!e.zaustavljen) fn(e); }
    if (!e.zaustavljen && f.onsubmit && f.onsubmit() === false) e.preventDefault();
    for (const fn of env.slusaci.dizanje) { if (!e.zaustavljen) fn(e); }
    if (!e.zaustavljen && !e.defaultPrevented) f.atributi["data-odziv-salje"] = "1";
  } finally {
    f.saljeSe = false;
  }
  if (!e.defaultPrevented) env.poslano.push({ adresa: (g && g.formaction) || f.action, gumb: g && g.natpis, gumbUsao: !g || !g.disabled });
}

// odziv.js nakon 45 s bez odgovora oslobodi obrazac
function odzivOdustane(f) { f.removeAttribute("data-odziv-salje"); }
function prozor(tip) { (env.slusaci.prozor[tip] || []).forEach((fn) => fn({ persisted: true })); }

const pravi = { setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout };
const korak = () => new Promise((r) => pravi.setTimeout(r, 0));
// istekne rok koji je skripta postavila, a nije ga obrisala
function istekni() { env.rokovi.filter((t) => !t.obrisan).forEach((t) => { t.obrisan = true; t.fn(); }); }
function odgovor(put, upit, ok, o) {
  o = o || {};
  return { url: "http://proba" + put + (upit ? "?" + upit : ""), ok: ok !== false, status: o.status || (ok === false ? 500 : 200),
    headers: { get: (k) => (k === "Content-Type" ? o.vrsta || "text/html; charset=utf-8" : null) },
    text: o.text || (() => Promise.resolve("odgovor")) };
}
const gotovo = async () => { for (let i = 0; i < 6; i++) await korak(); };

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
  for (const sUpisom of [true, false]) {
    await proba("Spremi uvjete ide u pozadini" + (sUpisom ? ", uz započet upis" : ", i bez upisa"), async () => {
      const st = odgovorStranica("košnja");
      // uz zauzetu stranicu potvrda lista se ne smije ni pitati: da se
      // pita, „U redu” bi list poslao
      const s = stranica({ odgovori: [true], stranice: { odgovor: st } });
      if (sUpisom) s.upis.polje("text").value = "Bager je stigao u 9 h.";
      s.uvjeti.polje("label").value = "košnja";
      posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
      ocekuj(env.poslano.length === 0, "stranica se ne smije učitati ponovno");
      ocekuj(env.zahtjevi.length === 1 && env.zahtjevi[0].adresa === LIST + "/uvjeti" && env.zahtjevi[0].metoda === "POST", "uvjeti idu na svoju adresu");
      ocekuj(env.zahtjevi[0].tijelo && env.zahtjevi[0].tijelo.get("label") === "košnja" && env.zahtjevi[0].tijelo.get("staff_n") === "2",
        "uvjeti idu kao obično slanje obrasca, sa svim poljima");
      ocekuj(s.uvjeti.inert === true, "obrazac uvjeta je inert dok slanje traje");
      ocekuj(s.upis.gumb("Upiši").disabled && s.uvjeti.gumb("Spremi uvjete").disabled, "gumbi su zauzeti dok slanje traje");
      ocekuj(env.cekanja.length === 1 && env.cekanja[0].natpis === "Spremam…" && !env.cekanja[0].gotovo, "gumb pokazuje Spremam…");
      posalji(s.upis, s.upis.gumb("Upiši"));
      posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
      ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 1 && env.pitanja.length === 0, "dok slanje traje ništa drugo ne odlazi");
      env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
      await gotovo();
      ocekuj(document.querySelector("form.lista-uvjeti") === st.uvjeti, "obrazac uvjeta zamijenjen je onim iz odgovora");
      const p = st.uvjeti.poruka();
      ocekuj(p && p.textContent === "Uvjeti na listu su spremljeni." && p.uz === st.uvjeti.gumb("Spremi uvjete"), "poruka o uspjehu stoji uz gumb");
      ocekuj(env.fokus === st.uvjeti.gumb("Spremi uvjete") && env.fokusOp && env.fokusOp.preventScroll === true, "fokus se vrati na gumb Spremi uvjete, bez pomaka");
      ocekuj(env.pomaci.length === 1 && env.pomaci[0].block === "center", "poruka je pomaknuta na sredinu, iznad donje trake: " + JSON.stringify(env.pomaci));
      ocekuj(env.rokovi.length === 1 && env.rokovi[0].ms === 45000 && env.rokovi[0].obrisan, "rok od 45 s obrisan je nakon odgovora");
      ocekuj(env.cekanja[0].gotovo && s.uvjeti.inert === false, "Spremam… i inert su vraćeni");
      ocekuj(env.naslov === st.naslov && env.ekipa.value === "košnja" && env.ekipa.defaultValue === "košnja", "naslov lista i ekipa za Novi list su osvježeni");
      ocekuj(s.upis.polje("text").value === (sUpisom ? "Bager je stigao u 9 h." : ""), "novi upis ostaje netaknut");
      ocekuj(!s.upis.gumb("Upiši").disabled, "gumbi su opet slobodni");
      st.uvjeti.polje("conditions").value = "kiša";
      posalji(st.uvjeti, st.uvjeti.gumb("Spremi uvjete"));
      ocekuj(document.querySelectorAll(".lista-poruka").length === 0, "novo spremanje makne staru poruku");
    });
  }

  await proba("Ekipa za Novi list koju je netko već mijenjao ostaje", async () => {
    const st = odgovorStranica("bager");
    const s = stranica({ stranice: { odgovor: st } });
    env.ekipa.value = "druga ekipa";
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await gotovo();
    ocekuj(env.ekipa.value === "druga ekipa" && env.ekipa.defaultValue === "bager", "upisano u Novi list ostaje");
  });

  const ZNA_SE = "Ne zna se jesu li uvjeti spremljeni: veza je prekinuta. Upisano je ostalo na stranici; spremi ih ponovno.";
  for (const [ime, odg, tekst] of [
    ["odbijeno spremanje", () => odgovor(LIST, "error=obrazlo%C5%BEenje+je+obvezno+kad+su+uvjeti+nemogu%C4%87i"), "Uvjeti nisu spremljeni: obrazloženje je obvezno kad su uvjeti nemogući"],
    ["odbijeno spremanje s porukom o spremanju", () => odgovor(LIST, "error=Uvjeti+nisu+spremljeni%3A+broj+osoba+nije+cijeli."), "Uvjeti nisu spremljeni: broj osoba nije cijeli."],
    ["istekla prijava", () => odgovor("/login", ""), "prijava je istekla"],
    ["prekid veze", () => null, ZNA_SE],
    ["prekid usred odgovora", () => odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni.", true, { text: () => Promise.reject(new TypeError("network error")) }), ZNA_SE],
    ["neočekivan odgovor", () => odgovor(LIST, "", false), "poslužitelj nije odgovorio kako treba"],
    ["odgovor bez success", () => odgovor(LIST, ""), "poslužitelj nije odgovorio kako treba"],
    ["preusmjerenje na drugu stranicu", () => odgovor("/dnevnici/D1", "success=Spremljeno."), "poslužitelj nije odgovorio kako treba"],
    ["spremljeno, a stranica vrati 502", () => odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni.", false, { status: 502 }),
      "Ne zna se jesu li uvjeti spremljeni: poslužitelj nije odgovorio kako treba."],
    ["403 s razlogom", () => odgovor(LIST + "/uvjeti", "", false, { status: 403, vrsta: "text/plain; charset=utf-8",
      text: () => Promise.resolve("  Izvođač vidi samo dnevnike usluga svoje firme.\n") }), "Uvjeti nisu spremljeni: Izvođač vidi samo dnevnike usluga svoje firme."],
    ["403 bez razloga", () => odgovor(LIST + "/uvjeti", "", false, { status: 403 }), "poslužitelj nije dopustio izmjenu lista"],
  ]) {
    await proba("Spremanje u pozadini: " + ime, async () => {
      const s = stranica();
      s.upis.polje("text").value = "Bager je stigao u 9 h.";
      s.uvjeti.polje("rating").selectedIndex = 3;
      posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
      env.zavrsi(odg());
      await gotovo();
      const p = s.uvjeti.poruka();
      ocekuj(document.querySelector("form.lista-uvjeti") === s.uvjeti, "obrazac uvjeta ostaje");
      ocekuj(p && p.textContent.includes(tekst) && !p.textContent.includes(": Uvjeti nisu") && p.className.includes("alert-danger") && p.uz === s.uvjeti.gumb("Spremi uvjete"),
        "poruka o neuspjehu uz gumb: " + (p && p.textContent));
      ocekuj(s.uvjeti.polje("rating").selectedIndex === 3 && s.upis.polje("text").value === "Bager je stigao u 9 h.", "ništa se ne gubi");
      ocekuj(env.poslano.length === 0 && !s.uvjeti.gumb("Spremi uvjete").disabled && !s.upis.gumb("Upiši").disabled, "stranica ostaje, gumbi slobodni");
      ocekuj(s.uvjeti.inert === false && env.cekanja[0].gotovo, "stranica je otključana");
      ocekuj(env.pomaci.length === 1 && env.pomaci[0].block === "center", "poruka je pomaknuta na sredinu: " + JSON.stringify(env.pomaci));
      ocekuj(env.rokovi.every((t) => t.obrisan), "rok je obrisan");
    });
  }

  await proba("Spremanje bez odgovora: nakon roka stranica se otključa", async () => {
    const st = odgovorStranica("košnja");
    const s = stranica({ odgovori: [true], stranice: { odgovor: st } });
    s.uvjeti.polje("conditions").value = "kiša";
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    ocekuj(env.zahtjevi[0].signal && !env.zahtjevi[0].signal.aborted, "zahtjev ima signal za prekid");
    istekni();
    await gotovo();
    const p = s.uvjeti.poruka();
    ocekuj(p && p.textContent === "Ne zna se jesu li uvjeti spremljeni: poslužitelj nije odgovorio na vrijeme. Upisano je ostalo na stranici; spremi ih ponovno.",
      "poruka nakon roka: " + (p && p.textContent));
    ocekuj(env.zahtjevi[0].signal.aborted, "zahtjev je prekinut");
    ocekuj(s.uvjeti.inert === false && env.cekanja[0].gotovo && !s.upis.gumb("Upiši").disabled && !s.uvjeti.gumb("Spremi uvjete").disabled,
      "stranica je otključana");
    ocekuj(s.uvjeti.polje("conditions").value === "kiša", "upisano ostaje");
    posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
    ocekuj(env.pitanja.length === 1 && env.poslano.length === 1, "Potvrdi list opet radi");
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await gotovo();
    ocekuj(document.querySelector("form.lista-uvjeti") === s.uvjeti && s.uvjeti.poruka() === p, "kasni odgovor ne mijenja ništa");
  });

  await proba("Uspjeh ne uzima fokus onome tko je počeo pisati", async () => {
    const st = odgovorStranica("košnja");
    const s = stranica({ stranice: { odgovor: st } });
    posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
    document.activeElement = s.upis.polje("text");
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await gotovo();
    ocekuj(env.fokus === undefined, "fokus ostaje u upisu");
    ocekuj(env.pomaci.length === 0, "stranica se ne pomiče");
    ocekuj(st.uvjeti.poruka() && st.uvjeti.poruka().className.includes("alert-success"), "poruka o uspjehu ipak stoji uz gumb");
  });

  await proba("Ponovljeni neuspjeh ne gomila poruke", async () => {
    const s = stranica();
    for (let i = 0; i < 2; i++) {
      posalji(s.uvjeti, s.uvjeti.gumb("Spremi uvjete"));
      env.zavrsi(null);
      await gotovo();
    }
    ocekuj(document.querySelectorAll(".lista-poruka").length === 1, "stoji samo jedna poruka");
  });

  await proba("Promjena samo u izborniku Uvjeti sveukupno je izmjena", async () => {
    const s = stranica({ odgovori: [false] });
    s.uvjeti.polje("rating").selectedIndex = 2;
    posalji(s.potvrdi, s.potvrdi.gumb("Potvrdi list"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu nisu spremljeni i izgubit će se. Potvrditi list 1 za izvođača bez spremanja?" && env.poslano.length === 0,
      "pitanje: " + env.pitanja[0]);
  });

  await proba("Upiši uz nespremljene uvjete: spremi zajedno", async () => {
    const s = stranica({ odgovori: [true], stranice: { odgovor: odgovorStranica() } });
    s.uvjeti.polje("staff_n").value = "3";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu nisu spremljeni. Spremiti ih zajedno s upisom?", "pitanje");
    ocekuj(s.uvjeti.provjera === 1, "polja uvjeta provjerena su prije slanja");
    ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 1, "prvo idu uvjeti");
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await gotovo();
    ocekuj(env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/upisi" && env.poslano[0].gumb === "Upiši" && env.poslano[0].gumbUsao,
      "zatim upis, istim gumbom");
    ocekuj(env.pitanja.length === 1, "pita se jednom");
    ocekuj(env.cekanja[0].gotovo, "Spremam… je vraćen prije slanja upisa");
    ocekuj(env.cekanja[0].gumb === s.upis.gumb("Upiši"), "Spremam… piše na gumbu Upiši i kad se na pitanje odgovori kasnije");
  });

  await proba("Upiši uz nespremljene uvjete: polje uvjeta nije ispravno", async () => {
    const s = stranica({ odgovori: [true] });
    s.uvjeti.polje("staff_n").value = "1.5";
    s.uvjeti.polje("staff_n").validity = { valid: false };
    s.uvjeti.valjan = false;
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    await gotovo();
    ocekuj(s.uvjeti.provjera === 1 && env.zahtjevi.length === 0 && env.poslano.length === 0, "ništa ne odlazi");
    const p = s.upis.poruka();
    ocekuj(p && p.uz === s.upis.gumb("Upiši") && p.textContent === "Uvjeti nisu spremljeni: broj osoba uz „STROJAR” nije ispravno upisan. Upis nije poslan jer uvjeti nisu spremljeni.",
      "poruka uz Upiši s nazivom polja: " + (p && p.textContent));
    ocekuj(s.uvjeti.polje("staff_n").value === "1.5" && !s.upis.gumb("Upiši").disabled, "sve ostaje, gumbi slobodni");
  });

  await proba("Upiši uz nespremljene uvjete: uvjeti ne prođu", async () => {
    const s = stranica({ odgovori: [true] });
    s.uvjeti.polje("staff_n").value = "3";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    env.zavrsi(odgovor(LIST, "error=broj+mora+biti+cijeli."));
    await gotovo();
    ocekuj(env.poslano.length === 0, "upis se ne šalje");
    const p = s.upis.poruka();
    ocekuj(p && p.uz === s.upis.gumb("Upiši") && p.textContent === "Uvjeti nisu spremljeni: broj mora biti cijeli. Upis nije poslan jer uvjeti nisu spremljeni.",
      "poruka poslužitelja uz Upiši: " + (p && p.textContent));
    ocekuj(s.uvjeti.polje("staff_n").value === "3" && s.upis.polje("text").value === "Bager je stigao u 9 h.", "sve ostaje na stranici");
  });

  await proba("Upiši uz nespremljene uvjete: bez njih", async () => {
    const s = stranica({ odgovori: [false, true, false, false] });
    s.uvjeti.polje("conditions").value = "kiša";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja[1] === "Uvjeti na listu nisu spremljeni i izgubit će se. Upisati bez njih?", "drugo pitanje: " + env.pitanja[1]);
    ocekuj(env.zahtjevi.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/upisi" && env.poslano[0].gumbUsao, "upis odlazi bez uvjeta");
    // stranica nije otišla (npr. natrag): idući klik opet pita
    prozor("pageshow");
    s.upis.atributi = {};
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja.length === 4 && env.poslano.length === 1, "idući Upiši opet pita i uz Odustani ne šalje");
  });

  await proba("Upiši uz nespremljene uvjete: odustani", async () => {
    const s = stranica({ odgovori: [false, false] });
    s.uvjeti.polje("conditions").value = "kiša";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.zahtjevi.length === 0 && env.poslano.length === 0 && env.pitanja.length === 2, "ništa ne odlazi");
  });

  await proba("Upis koji preglednik ne pusti ne ostavlja propusnicu", async () => {
    const s = stranica({ odgovori: [true, false, false], stranice: { odgovor: odgovorStranica() } });
    s.uvjeti.polje("conditions").value = "kiša";
    s.upis.valjan = false;
    posalji(s.upis, s.upis.gumb("Upiši"));
    env.zavrsi(odgovor(LIST, "success=Uvjeti+na+listu+su+spremljeni."));
    await gotovo();
    ocekuj(env.poslano.length === 0, "neispravan upis ne odlazi");
    s.upis.valjan = true;
    const novi = document.querySelector("form.lista-uvjeti");
    novi.polje("conditions").value = "magla";
    posalji(s.upis, s.upis.gumb("Upiši"));
    ocekuj(env.pitanja.length === 3 && env.poslano.length === 0, "idući Upiši opet pita");
  });

  await proba("Povuci: Vodostaji se ne broje, ostali uvjeti i upis da", async () => {
    let s = stranica();
    s.uvjeti.polje("water_levels").value = "Rijeka - Primjerovo: 215 cm";
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.pitanja.length === 0 && env.poslano.length === 1 && env.poslano[0].adresa === LIST + "/vrijeme" && env.poslano[0].gumbUsao, "samo Vodostaji: bez pitanja");
    s = stranica({ odgovori: [false] });
    s.uvjeti.polje("rating_note").value = "blato";
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu i novi upis nisu spremljeni i izgubit će se. Nastaviti bez spremanja?", "pitanje: " + env.pitanja[0]);
    ocekuj(env.poslano.length === 0 && env.zahtjevi.length === 0, "uz Odustani ništa ne odlazi");
  });

  await proba("Obično slanje: gumbi zauzeti dok stranica odlazi, slobodni kad odziv odustane", async () => {
    const s = stranica();
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.poslano.length === 1 && env.poslano[0].gumbUsao, "gumb je ušao u poslano");
    await korak();
    ocekuj(s.uvjeti.gumb("Spremi uvjete").disabled && s.upis.gumb("Upiši").disabled, "gumbi su zauzeti dok stranica odlazi");
    posalji(s.uvjeti, s.uvjeti.gumb("Povuci"));
    ocekuj(env.poslano.length === 1, "dvostruki klik ne šalje drugi put");
    odzivOdustane(s.uvjeti);
    ocekuj(!s.uvjeti.gumb("Spremi uvjete").disabled && !s.upis.gumb("Upiši").disabled, "kad odziv.js oslobodi svoje gumbe, slobodni su i ovi");
  });

  await proba("Natrag u pregledniku oslobađa gumbe", async () => {
    const s = stranica();
    s.upis.polje("text").value = "Bager je stigao u 9 h.";
    posalji(s.upis, s.upis.gumb("Upiši"));
    await korak();
    ocekuj(s.upis.gumb("Upiši").disabled, "zauzeto dok stranica odlazi");
    prozor("pageshow");
    ocekuj(!s.upis.gumb("Upiši").disabled && !s.uvjeti.gumb("Spremi uvjete").disabled, "pageshow oslobađa gumbe");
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

  await proba("Drugi obrazac: pita za oboje, prije prompta za razlog", async () => {
    const s = stranica({ odgovori: [false] });
    s.uvjeti.polje("temperature").value = "14";
    s.upis.polje("kind").value = "NALOG";
    posalji(s.storno, s.storno.gumb("Poništi"));
    ocekuj(env.pitanja[0] === "Uvjeti na listu i novi upis nisu spremljeni i izgubit će se. Nastaviti bez spremanja?" && env.poslano.length === 0, "pitanje i Odustani");
    ocekuj(env.razlozi === 0, "uz Odustani se prompt za razlog ne otvori");
  });

  console.log(JSON.stringify({ slucajeva, greske }));
})();
