// Proba gumba dok slanje traje (odziv.js) s najmanjim lažnim DOM-om i satom
// koji se pomiče ručno. SKRIPTA je kod iz odziv.js, koji dopiše test.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

let sada = 0, prekinuto = 0, satovi = [];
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
function element(oznaka, atributi = {}) {
  const razredi = new Set(), slusaci = [];
  let tekst = "", djeca = [];
  return {
    oznaka, hidden: false,
    classList: { add: (...r) => r.forEach((x) => razredi.add(x)), remove: (...r) => r.forEach((x) => razredi.delete(x)), contains: (r) => razredi.has(r) },
    getAttribute: (a) => (a in atributi ? atributi[a] : null), hasAttribute: (a) => a in atributi, setAttribute: (a, v) => { atributi[a] = v; }, removeAttribute: (a) => { delete atributi[a]; },
    appendChild: (d) => djeca.push(d), addEventListener: (v, s) => slusaci.push(s), pritisni: () => slusaci.forEach((s) => s()),
    get textContent() { return tekst; }, set textContent(v) { tekst = v; djeca = []; }, get djeca() { return djeca; },
  };
}
function obrazac(nacin, polja, atributi = {}, gumbAtributi = {}) {
  const gumb = element("button", gumbAtributi);
  const f = Object.assign(new HTMLFormElement(), element("form", Object.assign({ method: nacin, action: "/prijave" }, atributi)), { dataset: {}, elements: polja, querySelectorAll: () => [gumb], gumb });
  // salje javlja je li slanje otišlo i je li gumb poslije toga zauzet
  f.salji = (sub) => {
    const e = { target: f, submitter: sub || gumb, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    slusaci.submit.forEach((s) => s(e));
    return !e.defaultPrevented;
  };
  f.zauzet = () => gumb.classList.contains("odziv-ceka");
  return f;
}
const slusaci = {}, naStranici = [];
const window = { addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); }, stop: () => { prekinuto++; } };
const location = { href: "http://127.0.0.1/prijave/nova" };
const document = { createElement: (o) => element(o), body: { appendChild: (e) => naStranici.push(e) }, querySelectorAll: () => [] };
const poruka = () => { const p = naStranici.find((e) => e.className === "odziv-poruka"); return p && !p.hidden ? p.textContent : ""; };
const prekini = () => naStranici.find((e) => e.className === "odziv-poruka").djeca[0];
const datoteke = (broj, accept = "image/jpeg,image/png") => ({ type: "file", accept, files: new Array(broj) });

SKRIPTA();

const slika = obrazac("POST", [{ type: "text" }, datoteke(2)]);
jednako("prvo slanje ide", [slika.salji(), slika.zauzet()], [true, true]);
cekaj(16000);
jednako("poslije 15 s", poruka(), "Slanje fotografija traje dulje nego obično…");
cekaj(10 * 60000);
jednako("poslije deset minuta slanje i dalje traje", [slika.zauzet(), slika.salji(), poruka()], [true, false, "Fotografije se još šalju. Pričekaj."]);
prekini().pritisni();
jednako("prekid oslobodi gumb", [prekinuto, slika.zauzet(), poruka()], [1, false, "Slanje je prekinuto. Možeš pokušati ponovno."]);
jednako("ponovno slanje ide", slika.salji(), true);
cekaj(9000);
jednako("poruka o prekidu ne ostane uz novo slanje", poruka(), "");

const skenovi = obrazac("post", [datoteke(1), datoteke(1, ".zip")]);
skenovi.salji();
cekaj(46000);
jednako("druge datoteke", [skenovi.zauzet(), poruka()], [true, "Datoteke se još šalju. Pričekaj."]);

// bez datoteka, i kad ih obrazac samo nudi, ostaje kako je bilo
for (const f of [obrazac("POST", [datoteke(0)]), obrazac("GET", [datoteke(1)])]) {
  f.salji();
  cekaj(46000);
  jednako("bez datoteka gumb se oslobodi", [f.zauzet(), poruka()], [false, "Odgovor nije stigao. Provjeri vezu i pokušaj ponovno."]);
  cekaj(9000);
  jednako("poruka se makne", poruka(), "");
}

// Slanje pošte: poslije 45 s gumb ostaje zauzet i piše gdje provjeriti je li
// pismo otišlo; kad veza stvarno pukne (offline), gumb se oslobodi.
for (const [naziv, polja] of [["pismo bez privitka", []], ["pismo s privitkom", [datoteke(1, ".pdf")]]]) {
  const pismo = obrazac("POST", polja, { action: "/posta/novo", "data-slanje-poste": "Je li pismo otišlo provjeri u mapi Poslano u Sandučiću." });
  jednako(naziv + ": prvo slanje ide", [pismo.salji(), pismo.zauzet()], [true, true]);
  cekaj(16000);
  jednako(naziv + ": poslije 15 s", poruka(), "Slanje pisma traje dulje nego obično…");
  cekaj(10 * 60000);
  jednako(naziv + ": poslije 10 min gumb ostaje zauzet", [pismo.zauzet(), pismo.salji(), poruka(), Boolean(prekini())],
    [true, false, "Slanje pisma još traje. Je li pismo otišlo provjeri u mapi Poslano u Sandučiću.", false]);
  (slusaci.offline || []).forEach((s) => s());
  jednako(naziv + ": prekid veze oslobodi gumb", [pismo.zauzet(), poruka().includes("Veza je prekinuta"), pismo.salji()], [false, true, true]);
  (slusaci.offline || []).forEach((s) => s());
}

// Gumb s formaction i data-slanje-poste na obrascu koji sam nema tu oznaku
const adminPosta = obrazac("POST", [], { action: "/administracija/posta" });
const probaGumb = element("button", { formaction: "/administracija/posta/proba", "data-slanje-poste": "Je li probno pismo stiglo provjeri u svom Sandučiću." });
adminPosta.salji(probaGumb);
cekaj(46000);
jednako("gumb probnog pisma ostaje zauzet", [adminPosta.zauzet(), poruka()], [true, "Slanje pisma još traje. Je li probno pismo stiglo provjeri u svom Sandučiću."]);
(slusaci.offline || []).forEach((s) => s());
// Obično spremanje na istom obrascu i dalje se oslobodi poslije 45 s
adminPosta.salji();
cekaj(46000);
jednako("spremanje postavki oslobodi gumb", [adminPosta.zauzet(), poruka()], [false, "Odgovor nije stigao. Provjeri vezu i pokušaj ponovno."]);

console.log(greske.length ? greske.join("\n") : "sve u redu");
