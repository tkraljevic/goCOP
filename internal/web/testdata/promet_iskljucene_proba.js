// Proba skripte iz web/templates/promet_form.html: prebacivanje vrste zahvata
// na Otpis dodaje isključene vrste u izbornik sredstava, a prebacivanje na
// Primku ili Izdavanje ih uklanja i briše odabir ako je bila odabrana isključena.
const fs = require("fs");
const path = require("path");

const html = fs.readFileSync(path.join(__dirname, "..", "..", "..", "web", "templates", "promet_form.html"), "utf8");
const m = html.match(/<script>([\s\S]*?)<\/script>/);
if (!m) {
  console.error("Nema <script> bloka u promet_form.html");
  process.exit(1);
}
const skripta = m[1];

function makeOption(attrs, text) {
  const opt = {
    tagName: "OPTION",
    attrs: { ...attrs },
    textContent: text,
    value: attrs.value || "",
    parent: null,
    getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
    cloneNode() { return makeOption(this.attrs, this.textContent); },
    remove() {
      if (this.parent) {
        const i = this.parent.children.indexOf(this);
        if (i >= 0) this.parent.children.splice(i, 1);
        this.parent = null;
      }
    },
  };
  return opt;
}

function makeGroup(grupa) {
  return {
    tagName: "OPTGROUP",
    grupa,
    children: [],
    appendChild(o) { o.parent = this; this.children.push(o); return o; },
  };
}

let trenutnaVrsta = "PRIMKA";
const grupaAlat = makeGroup("ALAT");
const optPrazno = makeOption({ value: "" }, "— odaberi —");
const optLopata = makeOption({ value: "lopata", "data-jed": "kom", "data-oblici": "", "data-stanje": "10 kom" }, "1. Lopata (kom)");
grupaAlat.appendChild(optLopata);

const selectSredstvo = {
  children: [optPrazno, grupaAlat],
  _value: "",
  get options() {
    const out = [];
    for (const c of this.children) {
      if (c.tagName === "OPTGROUP") out.push(...c.children);
      else out.push(c);
    }
    return out;
  },
  get value() { return this._value; },
  set value(v) { this._value = v; },
  get selectedIndex() {
    const idx = this.options.findIndex((o) => o.value === this._value);
    return idx >= 0 ? idx : 0;
  },
  querySelectorAll(sel) {
    if (sel === 'option[data-iskljucena="1"]') {
      return this.options.filter((o) => o.getAttribute("data-iskljucena") === "1");
    }
    return [];
  },
  querySelector(sel) {
    const gm = sel.match(/^optgroup\[data-grupa="([^"]+)"\]$/);
    if (gm) return this.children.find((c) => c.tagName === "OPTGROUP" && c.grupa === gm[1]) || null;
    return null;
  },
  appendChild(o) { o.parent = this; this.children.push(o); return o; },
};

const tplOption = makeOption({
  value: "stara-pumpa",
  "data-jed": "kom",
  "data-oblici": "",
  "data-stanje": "5 kom",
  "data-iskljucena": "1",
  "data-grupa": "ALAT",
}, "90. Stara pumpa (kom) (isključena)");

const tpl = {
  content: {
    querySelectorAll(sel) { return sel === "option" ? [tplOption] : []; },
  },
};

const dummySpan = { textContent: "" };
const dummyBox = () => ({ style: {}, hidden: true, value: "", textContent: "", querySelectorAll: () => [], querySelector: () => dummySpan, getAttribute: () => "" });
const elementi = {
  sredstvo: selectSredstvo,
  "vrste-za-otpis": tpl,
  jed: dummyBox(),
  oblik: dummyBox(),
  "vrsta-izbor": dummyBox(),
  "p-oblik": dummyBox(),
  "p-osteceno": dummyBox(),
  "p-teren": dummyBox(),
  "p-postojece": dummyBox(),
  "p-na-skladiste": dummyBox(),
  "p-stoji": dummyBox(),
  "l-podrucje": dummyBox(),
  "l-preuzeo": dummyBox(),
  datum: dummyBox(),
  "p-inventura": null,
};

global.document = {
  getElementById(id) { return id in elementi ? elementi[id] : dummyBox(); },
  querySelector(sel) {
    if (sel === "input[name=vrsta]:checked") return { value: trenutnaVrsta };
    return null;
  },
};

const fn = new Function(skripta + "\nreturn { pokaziPolja, zadaniOblik };");
const api = fn();

const greske = [];
const provjeri = (opis, uvjet) => { if (!uvjet) greske.push(opis); };

// 1. Početno stanje je PRIMKA: isključena vrsta ne smije biti u izborniku
provjeri("PRIMKA ne smije imati isključenu", selectSredstvo.options.every((o) => o.value !== "stara-pumpa"));

// 2. Prebacivanje na OTPIS: isključena vrsta se pojavljuje s oznakom „(isključena)”
trenutnaVrsta = "OTPIS";
api.zadaniOblik();
const nadjena = selectSredstvo.options.find((o) => o.value === "stara-pumpa");
provjeri("OTPIS mora ponuditi isključenu", !!nadjena && nadjena.textContent.includes("(isključena)"));

// 3. Odabir isključene u OTPIS-u prikazuje njezino stanje
selectSredstvo.value = "stara-pumpa";
api.pokaziPolja();
provjeri("stanje odabrane isključene", dummySpan.textContent.includes("5 kom"));

// 4. Prebacivanje s OTPIS-a na IZDANO: isključena nestaje i odabir se čisti
trenutnaVrsta = "IZDANO";
api.zadaniOblik();
provjeri("IZDANO miče isključenu", selectSredstvo.options.every((o) => o.value !== "stara-pumpa"));
provjeri("IZDANO briše odabir isključene", selectSredstvo.value === "");

// 5. Ponovno na OTPIS: ponovno se dodaje bez duplikata
trenutnaVrsta = "OTPIS";
api.zadaniOblik();
api.pokaziPolja();
provjeri("OTPIS opet ima isključenu točno jednom", selectSredstvo.options.filter((o) => o.value === "stara-pumpa").length === 1);

if (greske.length) {
  console.error("Neuspjelo:\n- " + greske.join("\n- "));
  process.exit(1);
}
