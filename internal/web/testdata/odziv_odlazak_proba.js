// Proba trake pri otvaranju stranice (odziv.js). SKRIPTA je kod iz odziv.js,
// koji dopiše test; STAJE kaže da preglednik pri odlasku prestaje crtati.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

let satovi = [], slicice = [], otisao = [], poslano = [];
globalThis.setTimeout = (radi, za) => satovi.push({ radi, za });
globalThis.clearTimeout = (n) => { if (satovi[n - 1]) satovi[n - 1].radi = null; };
globalThis.requestAnimationFrame = (radi) => slicice.push(radi);
const slicica = () => { const sad = slicice; slicice = []; sad.forEach((r) => r()); };
const istekne = (ms) => { const sad = satovi.filter((s) => s.radi && s.za <= ms); sad.forEach((s) => { const r = s.radi; s.radi = null; r(); }); };

class HTMLFormElement {
  constructor(atributi) { this.atributi = atributi; }
  getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; }
  hasAttribute(a) { return a in this.atributi; }
}
HTMLFormElement.prototype.submit = function () { poslano.push(this.atributi.action); };
const element = (oznaka) => {
  const razredi = new Set();
  return { oznaka, classList: { add: (r) => razredi.add(r), remove: (r) => razredi.delete(r), contains: (r) => razredi.has(r) }, setAttribute: () => {}, appendChild: () => {} };
};
const slusaci = {}, naStranici = [];
const window = { addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); } };
if (STAJE) window.GestureEvent = class {};
const location = { origin: "http://127.0.0.1", pathname: "/", search: "", reload: () => otisao.push("ponovno"), get href() { return "http://127.0.0.1/"; }, set href(a) { otisao.push(a); } };
const document = { createElement: (o) => element(o), body: { appendChild: (e) => naStranici.push(e) }, querySelectorAll: () => [] };
const traka = () => { const t = naStranici.find((e) => e.className === "odziv-traka"); return Boolean(t && t.classList.contains("aktivna")); };
function klik(atributi, dogadjaj = {}) {
  const a = { getAttribute: (x) => (x in atributi ? atributi[x] : null), hasAttribute: (x) => x in atributi };
  const e = Object.assign({ target: { closest: (s) => (s === "a[href]" ? a : null) }, button: 0, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } }, dogadjaj);
  slusaci.click.forEach((s) => s(e));
  return e.defaultPrevented;
}
const ocisti = () => { satovi = []; slicice = []; otisao = []; poslano = []; };

SKRIPTA();

// poveznica: traka je uključena odmah, a gdje treba, odlazak čeka dvije sličice
jednako("poveznica", [klik({ href: "/prognoze" }), traka(), otisao], [STAJE, true, []]);
slicica();
jednako("poslije prve sličice", otisao, []);
slicica();
jednako("poslije druge sličice", otisao, STAJE ? ["http://127.0.0.1/prognoze"] : []);
istekne(120);
jednako("odlazi se samo jednom", otisao.length, STAJE ? 1 : 0);

// stranica koja se ne crta (kartica u pozadini) ipak ode
ocisti();
klik({ href: "/karta" });
istekne(120);
jednako("bez sličica ode nakon kratkog čekanja", otisao, STAJE ? ["http://127.0.0.1/karta"] : []);

// što ne otvara stranicu ovdje, ostaje pregledniku
for (const [naziv, atributi, dogadjaj] of [
  ["preuzimanje", { href: "/izvoz.xlsx" }], ["označeno preuzimanje", { href: "/izvoz", "data-preuzimanje": "" }],
  ["nova kartica", { href: "/karta", target: "_blank" }], ["uz tipku", { href: "/karta" }, { metaKey: true }],
  ["druga stranica", { href: "https://primjer.hr/" }], ["oznaka na stranici", { href: "#dno" }],
]) {
  ocisti();
  jednako(naziv, klik(atributi, dogadjaj), false);
}

// skripte i filtri otvaraju stranicu istim putem, a spremanje ne čeka
ocisti();
window.odziv.idi("/akti");
window.odziv.ponovno();
new HTMLFormElement({ action: "/stations" }).submit();
new HTMLFormElement({ action: "/spremi", method: "POST" }).submit();
jednako("prije crtanja", [otisao, poslano], STAJE ? [[], ["/spremi"]] : [["/akti", "ponovno"], ["/stations", "/spremi"]]);
slicica();
slicica();
jednako("poslije crtanja", [otisao, poslano], [["/akti", "ponovno"], STAJE ? ["/spremi", "/stations"] : ["/stations", "/spremi"]]);

console.log(greske.length ? greske.join("\n") : "sve u redu");
