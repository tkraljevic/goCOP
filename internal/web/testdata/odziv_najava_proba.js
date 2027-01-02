// Proba poruka o sporom odgovoru gdje preglednik pri odlasku prestaje crtati
// (odziv.js): nacrtaju se odmah, a pokaže ih animacija prozirnosti. SKRIPTA je
// kod iz odziv.js, koji dopiše test; STAJE kaže da preglednik prestaje crtati.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

globalThis.setTimeout = () => 1;
globalThis.clearTimeout = () => {};
globalThis.requestAnimationFrame = () => {};
const naStranici = [];
function element() {
  const atributi = {}, razredi = new Set();
  const e = {
    djeca: [], textContent: "", atributi,
    classList: { add: (...r) => r.forEach((x) => razredi.add(x)), remove: (...r) => r.forEach((x) => razredi.delete(x)), contains: (r) => razredi.has(r) },
    setAttribute: (a, v) => { atributi[a] = v; }, removeAttribute: () => {}, addEventListener: () => {},
    appendChild: (d) => e.djeca.push(d), remove: () => { naStranici.splice(naStranici.indexOf(e), 1); },
    animate: (kadrovi, postavke) => { e.kadrovi = kadrovi; e.postavke = postavke; },
  };
  return e;
}
class HTMLFormElement {}
HTMLFormElement.prototype.submit = () => {};
const slusaci = {};
const window = { addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); } };
if (STAJE) window.GestureEvent = class {};
const location = { origin: "http://127.0.0.1", href: "http://127.0.0.1/" };
const document = { createElement: element, body: { appendChild: (e) => naStranici.push(e), animate: () => {} }, querySelectorAll: () => [] };
function salji(polja, atributi = {}) {
  const sve = Object.assign({ method: "POST", action: "/spremi" }, atributi);
  const f = Object.assign(new HTMLFormElement(), { dataset: {}, elements: polja, querySelectorAll: () => [], getAttribute: (a) => (a in sve ? sve[a] : null), hasAttribute: (a) => a in sve });
  slusaci.submit.forEach((s) => s({ target: f, submitter: null, defaultPrevented: false, preventDefault() {} }));
}
// vidi se vraća od kada do kada (s) se poruka vidi, po kadrovima animacije
const vidiSe = (n) => n.kadrovi.filter((k) => k.opacity === 1).map((k) => Math.round(k.offset * n.postavke.duration / 1000));
const najave = () => naStranici.filter((e) => /odziv-najava/.test(e.className)).map((n) => [n.textContent, vidiSe(n), n.djeca.map((d) => d.textContent), n.atributi["aria-hidden"]]);

SKRIPTA();

salji([]);
jednako("spremanje", najave(), STAJE ? [
  ["Spremanje traje dulje nego obično…", [15, 45], [], "true"],
  ["Odgovor nije stigao. Provjeri vezu i pokušaj ponovno.", [45, 53], [], "true"],
] : []);

// novo slanje makne stare; uz fotografije stoji i gumb za prekid
salji([{ type: "file", accept: "image/jpeg", files: [1] }]);
jednako("fotografije", najave(), STAJE ? [
  ["Slanje fotografija traje dulje nego obično…", [15, 45], [], "true"],
  ["Fotografije se još šalju. Pričekaj.", [45, 3600], ["Prekini slanje"], "true"],
] : []);

salji([], { "data-slanje-poste": "Pogledaj mapu Poslano." });
jednako("pismo", najave().map((n) => n[0]), STAJE ? ["Slanje pisma traje dulje nego obično…", "Slanje pisma još traje. Pogledaj mapu Poslano."] : []);

// preuzimanje ostavlja stranicu, pa se ne najavljuje ništa
salji([], { "data-preuzimanje": "" });
jednako("preuzimanje", najave(), []);

console.log(greske.length ? greske.join("\n") : "sve u redu");
