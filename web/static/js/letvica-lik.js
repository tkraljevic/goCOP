// Složeno skriptom slozi-animaciju.py iz crteža Letvice (goCOP-private,
// razvoj/nacrti/letvica). Ne uređivati ručno: izmjena ide u crtež i ponovno se složi.
// Letvica: pokreti lika (SVG i Web Animations API, bez biblioteka).
"use strict";

function napraviLetvicu(scena, naPromjenu = () => {}) {
  const RAZINE = window.LETVICA_CRTEZ.razine;

  // Opis ploha: skupina u izborniku i što smije raditi.
  const POZE = {
    "mirna":             { naziv: "Mirna",             skupina: "Svakodnevno", prati: true },
    "pozdrav":           { naziv: "Pozdrav",           skupina: "Svakodnevno" },
    "razmislja":         { naziv: "Razmišlja",         skupina: "Svakodnevno" },
    "upozorava":         { naziv: "Upozorava",         skupina: "Svakodnevno", prati: true },
    "ne-zna":            { naziv: "Ne zna",            skupina: "Svakodnevno", prati: true },
    "spava":             { naziv: "Spava",             skupina: "Svakodnevno", disanje: "sporo" },
    "hladno":            { naziv: "Hladno",            skupina: "Vrijeme", prati: true },
    "zaledena":          { naziv: "Zaleđena",          skupina: "Vrijeme", disanje: "ne", trepce: false, val: "ne" },
    "vrucina":           { naziv: "Vrućina",           skupina: "Vrijeme", pljusak: 284 },
    "godisnji":          { naziv: "Godišnji odmor",    skupina: "Vrijeme" },
    "kisa":              { naziv: "Kiša",              skupina: "Vrijeme" },
    "pripremno":         { naziv: "Pripremno stanje",  skupina: "Obrana", obrana: true },
    "redovna":           { naziv: "Redovna obrana",    skupina: "Obrana", obrana: true },
    "izvanredna":        { naziv: "Izvanredna obrana", skupina: "Obrana", obrana: true },
    "izvanredno-stanje": { naziv: "Izvanredno stanje", skupina: "Obrana", obrana: true },
    "obrana-zavrsena":   { naziv: "Obrana završena",   skupina: "Obrana" },
  };


  const $ = (s) => scena.querySelector(s);
  const lik = $("#lik"), skok = $("#skok"), disanje = $("#disanje"), drhtanje = $("#drhtanje");
  const vodaZaj = $("#voda-zajednicka"), valovi = $("#valovi"), odsjaji = $("#odsjaji"), pljusakG = $("#pljusak");
  const SVG = "http://www.w3.org/2000/svg";

  let trenutna = "mirna";
  let vidljiva = false;
  let razinaSada = 248;
  let manjePokreta = matchMedia("(prefers-reduced-motion: reduce)").matches;
  let petlje = [], tajmeri = [], ambijent = [];
  let treptajTajmer = 0;

  const el = (ime, dio) => document.getElementById(`letvica-${ime}-${dio}`);
  const grupaPoze = (ime) => scena.querySelector(`.poza[data-ime="${ime}"]`);
  const vodaPoze = (ime) => scena.querySelector(`.poza-voda[data-ime="${ime}"]`);
  const uObrani = () => !!POZE[trenutna].obrana;

  // Ishodište transformacije: u postotcima vlastitog okvira ili u točkama crteža.
  function okvir(elm, ox = "50%", oy = "50%") {
    if (!elm) return null;
    elm.style.transformBox = "fill-box";
    elm.style.transformOrigin = `${ox} ${oy}`;
    return elm;
  }
  function tocka(elm, x, y) {
    elm.style.transformBox = "view-box";
    elm.style.transformOrigin = `${x}px ${y}px`;
    return elm;
  }
  function petlja(elm, kf, opt) {
    if (!elm) return null;
    const a = elm.animate(kf, opt);
    petlje.push(a);
    return a;
  }
  function kasnije(fn, ms) { tajmeri.push(setTimeout(fn, ms)); }
  function zaustaviPetlje() {
    petlje.forEach((a) => a.cancel());
    tajmeri.forEach(clearTimeout);
    petlje = []; tajmeri = [];
  }

  // ---------- treptanje ----------
  function zakaziTreptaj() {
    clearTimeout(treptajTajmer);
    treptajTajmer = setTimeout(() => { trepni(); zakaziTreptaj(); }, 3000 + Math.random() * 4000);
  }
  function trepni() {
    if (document.hidden || manjePokreta || !vidljiva || POZE[trenutna].trepce === false) return;
    const jednom = () => ["lijevo", "desno"].forEach((s) => {
      const oko = okvir(el(trenutna, "oko-" + s));
      oko && oko.animate([{ transform: "scaleY(1)" }, { transform: "scaleY(0.08)" }, { transform: "scaleY(1)" }],
                         { duration: 170, easing: "ease-in-out" });
    });
    jednom();
    if (Math.random() < 0.2) setTimeout(jednom, 240);
  }

  // ---------- pogled ----------
  let pogledZakazan = false, zadnjiPokazivac = null;
  function vratiZjenice(ime) {
    ["lijevo", "desno"].forEach((s) => {
      const z = el(ime, "zjenica-" + s);
      if (z) { z.style.transform = ""; z.nextElementSibling.style.transform = ""; }
    });
  }
  function pogledaj() {
    pogledZakazan = false;
    const p = POZE[trenutna];
    if (!zadnjiPokazivac || !p.prati || uObrani() || manjePokreta || !vidljiva) return;
    const m = scena.getScreenCTM();
    if (!m) return;
    const t = new DOMPoint(zadnjiPokazivac.x, zadnjiPokazivac.y).matrixTransform(m.inverse());
    [["lijevo", 107], ["desno", 133]].forEach(([s, cx]) => {
      const z = el(trenutna, "zjenica-" + s);
      if (!z) return;
      let dx = t.x - cx, dy = t.y - 98;
      const d = Math.hypot(dx, dy) || 1, k = Math.min(1, d / 120) * 2.6 / d;
      const tr = `translate(${(dx * k).toFixed(2)}px, ${(dy * k).toFixed(2)}px)`;
      z.style.transition = z.nextElementSibling.style.transition = "transform .12s ease-out";
      z.style.transform = z.nextElementSibling.style.transform = tr;
    });
  }
  addEventListener("pointermove", (e) => {
    zadnjiPokazivac = { x: e.clientX, y: e.clientY };
    if (!pogledZakazan) { pogledZakazan = true; requestAnimationFrame(pogledaj); }
  });

  // ---------- disanje i valovi (stanu nakon pola minute) ----------
  function pokreniAmbijent() {
    ambijent.forEach((a) => a.cancel());
    ambijent = [];
    if (manjePokreta) return;
    const p = POZE[trenutna];
    if (vidljiva && !p.obrana && p.disanje !== "ne") {
      const sporo = p.disanje === "sporo";
      tocka(disanje, 120, 262);
      ambijent.push(disanje.animate(
        [{ transform: "scale(1, 1)" }, { transform: sporo ? "scale(1.015, 0.975)" : "scale(0.992, 1.016)" }],
        { duration: sporo ? 1900 : 1250, iterations: sporo ? 16 : 24, direction: "alternate", easing: "ease-in-out" }));
    }
    if (p.val !== "ne" && RAZINE[trenutna] !== null) {
      ambijent.push(valovi.animate([{ transform: "translateX(0)" }, { transform: "translateX(-30px)" }],
                                   { duration: 2600, iterations: 12, easing: "linear" }));
      ambijent.push(odsjaji.animate([{ opacity: 1 }, { opacity: 0.35 }],
                                    { duration: 1600, iterations: 20, direction: "alternate", easing: "ease-in-out" }));
    }
  }

  // ---------- voda ----------
  function promijeniVodu(nova) {
    const r = RAZINE[nova];
    if (r === null) {
      if (!manjePokreta) vodaZaj.animate([{ opacity: getComputedStyle(vodaZaj).opacity }, { opacity: 0 }], { duration: 250 });
      vodaZaj.style.opacity = 0;
      return;
    }
    const od = razinaSada;
    razinaSada = r;
    const bilaSkrivena = vodaZaj.style.opacity === "0";
    vodaZaj.style.opacity = 1;
    vodaZaj.style.transform = `translateY(${r}px)`;
    if (manjePokreta) return;
    if (bilaSkrivena) vodaZaj.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 300 });
    if (od !== r) {
      vodaZaj.animate([{ transform: `translateY(${od}px)` }, { transform: `translateY(${r}px)` }],
                      { duration: 700 + Math.abs(r - od) * 6, easing: "cubic-bezier(.45,0,.25,1)" });
    }
  }

  // ---------- pljusak ----------
  function pljusni(y) {
    if (manjePokreta) return;
    for (let i = 0; i < 7; i++) {
      const c = document.createElementNS(SVG, "circle");
      const x = 100 + i * 6.5, smjer = (i - 3) * 5;
      c.setAttribute("cx", x); c.setAttribute("cy", y); c.setAttribute("r", 2.6 - Math.abs(i - 3) * 0.3);
      c.setAttribute("fill", "#8cc3ec"); c.setAttribute("stroke", "#3b82c4"); c.setAttribute("stroke-width", "1");
      pljusakG.appendChild(c);
      const vis = 26 + Math.random() * 16 - Math.abs(i - 3) * 4;
      c.animate([{ transform: "translate(0, 0)", opacity: 1 },
                 { transform: `translate(${smjer * 0.7}px, ${-vis}px)`, opacity: 1, offset: 0.45 },
                 { transform: `translate(${smjer * 1.4}px, 6px)`, opacity: 0 }],
                { duration: 650, easing: "cubic-bezier(.2,.7,.5,1)" }).onfinish = () => c.remove();
    }
    [0, 220].forEach((kasnjenje) => {
      const e = document.createElementNS(SVG, "ellipse");
      e.setAttribute("cx", 120); e.setAttribute("cy", y + 2); e.setAttribute("rx", 22); e.setAttribute("ry", 5);
      e.setAttribute("fill", "none"); e.setAttribute("stroke", "#8cc3ec"); e.setAttribute("stroke-width", "2");
      e.style.opacity = 0;
      pljusakG.appendChild(e);
      okvir(e);
      e.animate([{ transform: "scale(.3)", opacity: 1 }, { transform: "scale(2)", opacity: 0 }],
                { duration: 900, delay: kasnjenje, easing: "ease-out" }).onfinish = () => e.remove();
    });
  }
  const razinaPljuska = () => POZE[trenutna].pljusak || RAZINE[trenutna] || 248;

  // ---------- pokreti po plohama ----------
  const djeca = (elm) => elm ? [...elm.children] : [];
  const POKRETI = {
    "pozdrav"() {
      petlja(okvir(el("pozdrav", "ruka-mase"), "0%", "100%"),
        [{ transform: "rotate(0deg)" }, { transform: "rotate(-16deg)" }, { transform: "rotate(10deg)" }, { transform: "rotate(0deg)" }],
        { duration: 720, iterations: 3, easing: "ease-in-out" });
    },
    "razmislja"() {
      djeca(el("razmislja", "misao")).forEach((c, i) => petlja(c,
        [{ opacity: 0 }, { opacity: 0, offset: i * 0.18 }, { opacity: 1, offset: i * 0.18 + 0.12 },
         { opacity: 1, offset: 0.85 }, { opacity: 0 }],
        { duration: 2600, iterations: 3 }));
    },
    "upozorava"() {
      petlja(okvir(el("upozorava", "znak"), "50%", "100%"),
        [{ transform: "translateY(0) scale(1)" }, { transform: "translateY(-8px) scale(1.08)", offset: 0.25 },
         { transform: "translateY(0) scale(1)", offset: 0.5 }, { transform: "translateY(0) scale(1)" }],
        { duration: 900, delay: 500, iterations: 4, easing: "ease-out" });
      petlja(el("upozorava", "kap"),
        [{ transform: "translateY(0)", opacity: 1 }, { transform: "translateY(0)", opacity: 1, offset: 0.4 },
         { transform: "translateY(14px)", opacity: 0 }],
        { duration: 1500, iterations: 3, easing: "ease-in" });
    },
    "ne-zna"() {
      const sliježe = [{ transform: "translateY(0)" }, { transform: "translateY(-7px)", offset: 0.3 },
                      { transform: "translateY(-7px)", offset: 0.6 }, { transform: "translateY(0)" }];
      petlja(el("ne-zna", "ruke"), sliježe, { duration: 1200, iterations: 2, easing: "ease-in-out" });
      petlja(el("ne-zna", "obrve"), [{ transform: "translateY(0)" }, { transform: "translateY(-3px)", offset: 0.3 },
                                     { transform: "translateY(-3px)", offset: 0.6 }, { transform: "translateY(0)" }],
             { duration: 1200, iterations: 2, easing: "ease-in-out" });
    },
    "spava"() {
      djeca(el("spava", "z")).forEach((c, i) => petlja(c,
        [{ transform: "translate(-4px, 8px)", opacity: 0 }, { opacity: 1, offset: 0.3 },
         { transform: "translate(6px, -8px)", opacity: 0 }],
        { duration: 2700, delay: i * 900, iterations: 5, easing: "ease-out", fill: "backwards" }));
    },
    "hladno"() {
      const nalet = () => {
        petlja(drhtanje, [{ transform: "translateX(-1.3px)" }, { transform: "translateX(1.3px)" }],
               { duration: 60, iterations: 22, direction: "alternate" });
        petlja(el("hladno", "usta"), [{ transform: "translateY(-0.9px)" }, { transform: "translateY(0.9px)" }],
               { duration: 80, iterations: 16, direction: "alternate" });
      };
      nalet();
      [3000, 6000, 9000, 12000].forEach((t) => kasnije(nalet, t));
      petlja(el("hladno", "drhtanje"), [{ opacity: 1 }, { opacity: 0.15 }],
             { duration: 260, iterations: 30, direction: "alternate" });
      djeca(el("hladno", "pahulje")).forEach((c, i) => petlja(okvir(c),
        [{ transform: "translateY(-4px) rotate(0deg)" }, { transform: "translateY(5px) rotate(60deg)" }],
        { duration: 2400 + i * 500, iterations: 6, direction: "alternate", easing: "ease-in-out" }));
    },
    "zaledena"() {
      petlja(okvir(el("zaledena", "santa"), "50%", "100%"),
        [{ transform: "scaleY(0)", opacity: 0.2 }, { transform: "scaleY(1.04)", opacity: 1, offset: 0.8 }, { transform: "scaleY(1)" }],
        { duration: 900, easing: "cubic-bezier(.3,.8,.4,1)" });
      petlja(el("zaledena", "snijeg"),
        [{ transform: "translateY(-70px)", opacity: 0 }, { transform: "translateY(3px)", opacity: 1, offset: 0.75 }, { transform: "translateY(0)" }],
        { duration: 500, delay: 850, easing: "ease-in", fill: "backwards" });
      petlja(okvir(el("zaledena", "ledenice"), "50%", "0%"),
        [{ transform: "scaleY(0)" }, { transform: "scaleY(1)" }],
        { duration: 500, delay: 1300, easing: "ease-out", fill: "backwards" });
      djeca(el("zaledena", "pahulje")).forEach((c, i) => petlja(c,
        [{ opacity: 0 }, { opacity: 1 }], { duration: 400, delay: 1500 + i * 150, fill: "backwards" }));
    },
    "vrucina"() {
      djeca(el("vrucina", "znoj")).forEach((c, i) => petlja(c,
        [{ transform: "translateY(0)", opacity: 1 }, { transform: "translateY(0)", opacity: 1, offset: 0.45 },
         { transform: "translateY(18px)", opacity: 0 }],
        { duration: 1700, delay: i * 550, iterations: 4, easing: "ease-in" }));
      petlja(el("vrucina", "hladenje"), [{ opacity: 1, transform: "translateX(0)" }, { opacity: 0.25, transform: "translateX(3px)" }],
             { duration: 200, iterations: 30, direction: "alternate" });
      petlja(el("vrucina", "zega"), [{ transform: "translateY(0)", opacity: 0.95 }, { transform: "translateY(-5px)", opacity: 0.35 }],
             { duration: 750, iterations: 12, direction: "alternate", easing: "ease-in-out" });
      petlja(okvir(el("vrucina", "sunce")), [{ transform: "rotate(0deg) scale(1)" }, { transform: "rotate(22.5deg) scale(1.06)" }],
             { duration: 1800, iterations: 8, direction: "alternate", easing: "ease-in-out" });
    },
    "godisnji"() {
      petlja(okvir(el("godisnji", "sunce")), [{ transform: "rotate(0deg)" }, { transform: "rotate(45deg)" }],
             { duration: 6000, iterations: 4, easing: "linear" });
      petlja(okvir(el("godisnji", "sladoled"), "50%", "100%"), [{ transform: "rotate(-5deg)" }, { transform: "rotate(5deg)" }],
             { duration: 1400, iterations: 6, direction: "alternate", easing: "ease-in-out" });
    },
    "kisa"() {
      petlja(tocka(el("kisa", "kisobran"), 150, 30),
        [{ transform: "scale(0.12, 0.85)" }, { transform: "scale(1.08, 1.02)", offset: 0.7 }, { transform: "scale(1, 1)" }],
        { duration: 650, delay: 200, easing: "ease-out", fill: "backwards" });
      petlja(el("kisa", "kisa"), [{ transform: "translate(3px, -9px)", opacity: 0.4 }, { transform: "translate(-3px, 9px)", opacity: 1 }],
             { duration: 320, iterations: 40, easing: "linear" });
      djeca(el("kisa", "krugovi")).forEach((c, i) => petlja(okvir(c),
        [{ transform: "scale(.3)", opacity: 1 }, { transform: "scale(1.4)", opacity: 0 }],
        { duration: 1300, delay: i * 330, iterations: 7, easing: "ease-out", fill: "backwards" }));
    },
    "obrana-zavrsena"() {
      petlja(el("obrana-zavrsena", "uf"), [{ opacity: 0, transform: "translateX(6px)" }, { opacity: 1, transform: "translateX(0)" }],
             { duration: 500, delay: 900, easing: "ease-out", fill: "backwards" });
    },
  };

  function pokreniPokret() {
    zaustaviPetlje();
    if (manjePokreta || !vidljiva) return;
    const fn = POKRETI[trenutna];
    if (fn && !uObrani()) fn();
  }

  // ---------- smjena plohe ----------
  function postavi(ime) {
    const stara = trenutna;
    zaustaviPetlje();
    vratiZjenice(stara);
    trenutna = ime;
    const gS = grupaPoze(stara), gN = grupaPoze(ime), vS = vodaPoze(stara), vN = vodaPoze(ime);
    if (stara !== ime) {
      gN.classList.add("aktivna");
      vN.classList.add("aktivna");
      if (manjePokreta) {
        gS.classList.remove("aktivna"); vS.classList.remove("aktivna");
      } else {
        [gS, vS].forEach((g) => {
          g.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 180 }).onfinish = () => {
            if (trenutna !== stara) g.classList.remove("aktivna");
          };
        });
        [gN, vN].forEach((g) => g.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 180 }));
        const dod = okvir(el(ime, "dodaci"));
        if (dod && !POZE[ime].obrana) {
          dod.animate([{ transform: "scale(.85)", opacity: 0 }, { transform: "scale(1.04)", opacity: 1, offset: 0.7 },
                       { transform: "scale(1)", opacity: 1 }], { duration: 320, easing: "ease-out" });
        }
      }
      promijeniVodu(ime);
    }
    pokreniPokret();
    pokreniAmbijent();
    osvjezi();
  }

  // ---------- izranjanje i zaranjanje ----------
  // Pokret koji je u tijeku: novi ga prekida, da se kraj starog ne izvrši poslije.
  let skokLika = null;
  function prekiniSkok() {
    if (skokLika) { skokLika.onfinish = null; skokLika.cancel(); skokLika = null; }
  }

  function izroni() {
    if (vidljiva) return;
    prekiniSkok();
    vidljiva = true;
    lik.style.visibility = "visible";
    osvjezi();
    if (manjePokreta) { pokreniAmbijent(); return; }
    const a = skokLika = lik.animate([{ transform: "translateY(270px)" }, { transform: "translateY(-16px)", offset: 0.65 }, { transform: "translateY(0)" }],
                          { duration: 760, easing: "cubic-bezier(.2,.8,.3,1)" });
    setTimeout(() => pljusni(razinaPljuska()), 230);
    a.onfinish = () => {
      skokLika = null;
      tocka(skok, 120, 262);
      skok.animate([{ transform: "scale(1, 1)" }, { transform: "scale(1.07, 0.9)" }, { transform: "scale(0.97, 1.04)" }, { transform: "scale(1, 1)" }],
                   { duration: 420, easing: "ease-out" });
      pokreniPokret();
      pokreniAmbijent();
    };
  }

  function zaroni() {
    if (!vidljiva) return;
    prekiniSkok();
    vidljiva = false;
    zaustaviPetlje();
    ambijent.forEach((a) => a.cancel());
    vratiZjenice(trenutna);
    osvjezi();
    if (manjePokreta) { lik.style.visibility = "hidden"; return; }
    const a = skokLika = lik.animate([{ transform: "translateY(0)" }, { transform: "translateY(-20px)", offset: 0.3 }, { transform: "translateY(280px)" }],
                          { duration: 650, easing: "ease-in", fill: "forwards" });
    setTimeout(() => pljusni(razinaPljuska()), 400);
    a.onfinish = () => { skokLika = null; lik.style.visibility = "hidden"; a.cancel(); };
  }

  const osvjezi = () => naPromjenu({ trenutna, vidljiva, poza: POZE[trenutna] });

  function postaviManjePokreta(da) {
    manjePokreta = da;
    document.getAnimations().forEach((a) => a.cancel());
    zaustaviPetlje();
    if (manjePokreta) { vratiZjenice(trenutna); lik.style.visibility = vidljiva ? "visible" : "hidden"; }
    pokreniPokret();
    pokreniAmbijent();
  }

  // Kad kartica nije vidljiva, sve stane; kad se vrati, nastavi.
  let pauzirane = [];
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) {
      pauzirane = document.getAnimations().filter((a) => a.playState === "running");
      pauzirane.forEach((a) => a.pause());
    } else {
      pauzirane.forEach((a) => a.play());
      pauzirane = [];
    }
  });

  grupaPoze(trenutna).classList.add("aktivna");
  vodaPoze(trenutna).classList.add("aktivna");
  lik.style.visibility = "hidden";
  zakaziTreptaj();

  return {
    POZE, postavi, izroni, zaroni, postaviManjePokreta,
    ponovi() { if (vidljiva) { pokreniPokret(); pokreniAmbijent(); } else izroni(); },
    get trenutna() { return trenutna; },
    get vidljiva() { return vidljiva; },
    get manjePokreta() { return manjePokreta; },
  };
}
