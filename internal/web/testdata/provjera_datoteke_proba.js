// Proba provjere veličine datoteke prije slanja (provjera-datoteke.js) u
// najmanjem lažnom DOM-u. SKRIPTA je kod iz provjera-datoteke.js koji dopiše test.
const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) {
    greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli));
  }
};

const slusaci = {};
const document = {
  addEventListener(vrsta, fn) {
    (slusaci[vrsta] = slusaci[vrsta] || []).push(fn);
  },
  createElement(tag) {
    return {
      tagName: tag.toUpperCase(),
      className: "",
      textContent: "",
      hidden: false,
      atributi: {},
      classList: {
        contains(c) { return this._el.className.split(/\s+/).includes(c); },
      },
      setAttribute(k, v) { this.atributi[k] = v; },
      getAttribute(k) { return this.atributi[k] || null; },
    };
  },
};
// povezivanje classList._el za svaki stvoreni element
const origCreate = document.createElement;
document.createElement = (tag) => {
  const el = origCreate(tag);
  el.classList._el = el;
  return el;
};

function okini(vrsta, event) {
  for (const fn of slusaci[vrsta] || []) fn(event);
}

function noviObrazac(maxBajtova) {
  const djeca = [];
  const atributi = maxBajtova ? { "data-max-datoteka": String(maxBajtova) } : {};
  const obrazac = {
    tagName: "FORM",
    djeca,
    getAttribute: (k) => (k in atributi ? atributi[k] : null),
    appendChild(el) { djeca.push(el); return el; },
    querySelector(sel) {
      if (sel === ".provjera-datoteke-poruka") {
        return djeca.find((d) => d.className && d.className.includes("provjera-datoteke-poruka")) || null;
      }
      return null;
    },
    querySelectorAll(sel) {
      if (sel === 'input[type="file"]') {
        return djeca.filter((d) => d.tagName === "INPUT" && d.type === "file");
      }
      return [];
    },
  };
  return obrazac;
}

function novoPoljeDatoteke(obrazac, klase, maxBajtova) {
  const atributi = maxBajtova ? { "data-max-datoteka": String(maxBajtova) } : {};
  const polje = {
    tagName: "INPUT",
    type: "file",
    value: "C:\\fakepath\\datoteka.bin",
    files: [],
    form: obrazac,
    className: klase || "",
    classList: { contains: (c) => (klase || "").split(/\s+/).includes(c) },
    getAttribute: (k) => (k in atributi ? atributi[k] : null),
  };
  if (obrazac) obrazac.djeca.push(polje);
  return polje;
}

SKRIPTA();

// 1. Prevelika jedna datoteka: briše odabir i pokazuje točnu granicu (4 MB)
const f1 = noviObrazac(4 * 1024 * 1024);
const p1 = novoPoljeDatoteke(f1);
p1.files = [{ name: "velika.csv", size: 4 * 1024 * 1024 + 1 }];
okini("change", { target: p1 });
jednako("prevelika briše value", p1.value, "");
const por1 = f1.querySelector(".provjera-datoteke-poruka");
jednako("poruka postoji i vidljiva", Boolean(por1 && !por1.hidden), true);
jednako("poruka ima role=alert", por1 && por1.getAttribute("role"), "alert");
jednako("tekst 4 MB", por1 && por1.textContent, "Datoteka je prevelika. Najviše je 4 MB. Odaberi manju.");

// 2. Ispravna datoteka nakon toga skriva poruku
p1.value = "C:\\fakepath\\mala.csv";
p1.files = [{ name: "mala.csv", size: 1024 }];
okini("change", { target: p1 });
jednako("ispravna zadržava value", p1.value, "C:\\fakepath\\mala.csv");
jednako("poruka skrivena", por1.hidden, true);
jednako("poruka prazna", por1.textContent, "");

// 3. Više datoteka koje su zajedno prevelike (32 kB za SVG ikonu / 512 kB za znak)
const f2 = noviObrazac(512 * 1024);
const p2 = novoPoljeDatoteke(f2);
p2.files = [{ name: "a.png", size: 300 * 1024 }, { name: "b.png", size: 300 * 1024 }];
okini("change", { target: p2 });
jednako("više prevelikih briše value", p2.value, "");
const por2 = f2.querySelector(".provjera-datoteke-poruka");
jednako("tekst za više datoteka u kB", por2 && por2.textContent, "Odabrane datoteke su zajedno prevelike. Najviše je 512 kB. Odaberi manje ili ih podijeli.");

// 4. Granica u GB (2 GiB) i zaustavljanje slanja kad su datoteke naknadno spojene (npr. DataTransfer u pošti)
const f3 = noviObrazac(2 * 1024 * 1024 * 1024);
const p3 = novoPoljeDatoteke(f3);
p3.files = [{ name: "karta.pmtiles", size: 2 * 1024 * 1024 * 1024 + 5 }];
let zaustavljeno = false;
let prekinuto = false;
okini("submit", {
  target: f3,
  preventDefault() { zaustavljeno = true; },
  stopImmediatePropagation() { prekinuto = true; },
});
jednako("submit spriječen", zaustavljeno, true);
jednako("submit propagacija zaustavljena", prekinuto, true);
const por3 = f3.querySelector(".provjera-datoteke-poruka");
jednako("tekst 2 GB", por3 && por3.textContent, "Datoteka je prevelika. Najviše je 2 GB. Odaberi manju.");

// 5. Prijava greške (.pg-slika-ulaz) se preskače jer ima vlastito okno i skriptu
const f4 = noviObrazac(2 * 1024 * 1024);
const p4 = novoPoljeDatoteke(f4, "pg-slika-ulaz", 2 * 1024 * 1024);
p4.files = [{ name: "ekran.png", size: 5 * 1024 * 1024 }];
okini("change", { target: p4 });
jednako("pg-slika-ulaz netaknuta", p4.value, "C:\\fakepath\\datoteka.bin");
jednako("pg-slika-ulaz bez dodatne poruke", f4.querySelector(".provjera-datoteke-poruka"), null);

if (greske.length) {
  console.error(greske.join("\n"));
  process.exit(1);
}
console.log("sve u redu");
