// Proba premještanja poruka (showToast u app.js i traka/poruka u odziv.js)
// između tijela stranice i elementa preko cijelog zaslona. SKRIPTA_TOAST je
// dio iz app.js, a SKRIPTA_ODZIV cijeli odziv.js, koje dopiše Go test.
const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) {
    greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli));
  }
};

let sada = 0, satovi = [];
globalThis.setTimeout = (radi, za) => satovi.push({ radi, kad: sada + za });
globalThis.clearTimeout = (n) => { if (satovi[n - 1]) satovi[n - 1].radi = null; };
function cekaj(ms) {
  for (const kraj = sada + ms; ;) {
    const iduci = satovi.filter((s) => s.radi && s.kad <= kraj).sort((a, b) => a.kad - b.kad)[0];
    if (!iduci) { sada = kraj; return; }
    const radi = iduci.radi;
    sada = iduci.kad;
    iduci.radi = null;
    radi();
  }
}

class HTMLFormElement {}
HTMLFormElement.prototype.submit = () => {};

function cvor(ime) {
  const razredi = new Set();
  const atributi = {};
  const el = {
    ime,
    id: "",
    className: "",
    hidden: false,
    textContent: "",
    parentNode: null,
    djeca: [],
    classList: {
      add: (...r) => r.forEach((x) => razredi.add(x)),
      remove: (...r) => r.forEach((x) => razredi.delete(x)),
      contains: (r) => razredi.has(r),
    },
    getAttribute: (a) => (a in atributi ? atributi[a] : null),
    hasAttribute: (a) => a in atributi,
    setAttribute: (a, v) => { atributi[a] = v; },
    removeAttribute: (a) => { delete atributi[a]; },
    appendChild(d) {
      if (d.parentNode) {
        const i = d.parentNode.djeca.indexOf(d);
        if (i >= 0) d.parentNode.djeca.splice(i, 1);
      }
      d.parentNode = el;
      el.djeca.push(d);
      return d;
    },
    remove() {
      if (!el.parentNode) return;
      const i = el.parentNode.djeca.indexOf(el);
      if (i >= 0) el.parentNode.djeca.splice(i, 1);
      el.parentNode = null;
    },
  };
  return el;
}

const slusaciDok = {};
const body = cvor("body");
const okvirKarte = cvor("karta-stranica");
const platnoLetve = cvor("karta-platno");

// Simulira postojeći #toast-container iz base.html u tijelu stranice.
let postojeciToast = cvor("div");
postojeciToast.id = "toast-container";
postojeciToast.className = "toast-container";
body.appendChild(postojeciToast);

const document = {
  body,
  fullscreenElement: null,
  webkitFullscreenElement: null,
  createElement: (tag) => cvor(tag),
  getElementById(id) {
    function trazi(k) {
      if (k.id === id) return k;
      for (const d of k.djeca) {
        const n = trazi(d);
        if (n) return n;
      }
      return null;
    }
    return trazi(body) || trazi(okvirKarte) || trazi(platnoLetve);
  },
  querySelectorAll: () => [],
  addEventListener(v, s) {
    (slusaciDok[v] = slusaciDok[v] || []).push(s);
  },
};

function javiPuniZaslon(vrsta) {
  (slusaciDok[vrsta] || []).forEach((s) => s());
}

const window = { addEventListener: () => {} };
const location = { href: "http://127.0.0.1/karta" };

SKRIPTA_TOAST();
SKRIPTA_ODZIV();

// 1. Izvan punog zaslona toast ostaje u tijelu stranice.
showToast("Izvan punog zaslona");
jednako("izvan punog zaslona toast je u body", postojeciToast.parentNode.ime, "body");
jednako("tekst toasta izvan punog zaslona", postojeciToast.djeca[0].textContent, "Izvan punog zaslona");

// 2. Ulazak Karte u puni zaslon (requestFullscreen) premješta #toast-container u okvir Karte.
document.fullscreenElement = okvirKarte;
javiPuniZaslon("fullscreenchange");
jednako("ulazak u puni zaslon seli postojeći toast-container u okvir", postojeciToast.parentNode.ime, "karta-stranica");

showToast("Spremljeno: Nasip Proba.");
jednako("novi toast u punom zaslonu je u okviru Karte", postojeciToast.parentNode.ime, "karta-stranica");
jednako("poruka spremanja je dodana", postojeciToast.djeca[postojeciToast.djeca.length - 1].textContent, "Spremljeno: Nasip Proba.");

// 3. Izlazak iz punog zaslona vraća #toast-container u body.
document.fullscreenElement = null;
javiPuniZaslon("fullscreenchange");
jednako("izlazak iz punog zaslona vraća toast-container u body", postojeciToast.parentNode.ime, "body");

// 4. Webkit puni zaslon na drugoj karti (.karta-platno) i kad #toast-container još ne postoji.
postojeciToast.remove();
document.webkitFullscreenElement = platnoLetve;
showToast("Kopirano: 120 m.");
const stvoreniToast = document.getElementById("toast-container");
jednako("novostvoreni toast-container u webkit punom zaslonu je u platnu", stvoreniToast && stvoreniToast.parentNode.ime, "karta-platno");
document.webkitFullscreenElement = null;
javiPuniZaslon("webkitfullscreenchange");
jednako("izlazak iz webkit punog zaslona vraća toast-container u body", stvoreniToast && stvoreniToast.parentNode.ime, "body");

// 5. Odziv (traka učitavanja i poruka kad traje dulje) u punom zaslonu i izvan njega.
const gotovoIzvan = window.odziv.traka();
cekaj(16000);
const traka = body.djeca.find((d) => d.className === "odziv-traka");
const poruka = body.djeca.find((d) => d.className === "odziv-poruka");
jednako("izvan punog zaslona traka i poruka su u body", [Boolean(traka), Boolean(poruka)], [true, true]);

// Ulazak u puni zaslon dok odziv već postoji seli i traku i poruku u okvir Karte.
document.fullscreenElement = okvirKarte;
javiPuniZaslon("fullscreenchange");
jednako("ulazak u puni zaslon seli traku u okvir", traka.parentNode.ime, "karta-stranica");
jednako("ulazak u puni zaslon seli poruku u okvir", poruka.parentNode.ime, "karta-stranica");
gotovoIzvan();

// Novi poziv odziva dok je puni zaslon aktivan ostavlja traku i poruku u okviru Karte.
const gotovoUPunom = window.odziv.gumb("Spremam…");
cekaj(16000);
jednako("novi odziv u punom zaslonu drži traku u okviru", traka.parentNode.ime, "karta-stranica");
jednako("novi odziv u punom zaslonu drži poruku u okviru", poruka.parentNode.ime, "karta-stranica");
gotovoUPunom();

// Izlazak iz punog zaslona vraća traku i poruku u body.
document.fullscreenElement = null;
javiPuniZaslon("fullscreenchange");
jednako("izlazak vraća traku u body", traka.parentNode.ime, "body");
jednako("izlazak vraća poruku u body", poruka.parentNode.ime, "body");

console.log(greske.length ? greske.join("\n") : "sve u redu");
