// Letvica u kutu stranice i razgovor s njom (plan „Letvica: demo
// izdanje”, crtež goCOP-m3, 25 · Pomoćnik Letvica). Lik i pokreti su u
// letvica-crtez.js i letvica-lik.js; ovdje su značka, okno razgovora i
// pitanja programu (POST /letvica/pitaj).
//
// Razgovor traje dok je kartica preglednika otvorena (sessionStorage), pa
// prelazak na drugu stranicu ne briše pitanja. Na poslužitelju se ne
// sprema. Tko Letvicu sakrije, vraća je na Profilu (localStorage).
"use strict";

(function () {
  var KLJUC_RAZGOVORA = "letvica-razgovor";
  var KLJUC_SKRIVENA = "letvica-skrivena";
  var NAJVISE_PORUKA = 40;
  var POVIJEST_ZA_MODEL = 10;

  var znacka = document.getElementById("letvica-znacka");
  var okno = document.getElementById("letvica-razgovor");
  if (!znacka || !okno || !window.LETVICA_CRTEZ) return;

  var poruke = document.getElementById("letvica-poruke");
  var obrazac = document.getElementById("letvica-obrazac");
  var upit = document.getElementById("letvica-upit");
  var posalji = obrazac.querySelector("button[type=submit]");
  var prijedlozi = document.getElementById("letvica-prijedlozi");
  var zaglavlje = document.getElementById("letvica-scena");
  var manje = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  var stanje = { otvoren: false, ceka: false, razgovor: procitajRazgovor() };
  var L = null; // lik u zaglavlju, slaže se pri prvom otvaranju

  // ---------- spremanje ----------
  function procitajRazgovor() {
    try {
      var r = JSON.parse(sessionStorage.getItem(KLJUC_RAZGOVORA) || "[]");
      return Array.isArray(r) ? r : [];
    } catch (e) {
      return [];
    }
  }
  function spremiRazgovor() {
    stanje.razgovor = stanje.razgovor.slice(-NAJVISE_PORUKA);
    try { sessionStorage.setItem(KLJUC_RAZGOVORA, JSON.stringify(stanje.razgovor)); } catch (e) { /* pun ili zabranjen */ }
  }
  function skrivena() {
    try { return localStorage.getItem(KLJUC_SKRIVENA) === "1"; } catch (e) { return false; }
  }

  // ---------- značka ----------
  znacka.querySelector("svg").insertAdjacentHTML("afterbegin", window.LETVICA_CRTEZ.ikone);
  function osvjeziZnacku() {
    znacka.querySelectorAll(".ikona").forEach(function (g) {
      g.classList.toggle("aktivna", g.dataset.ime === "mirna");
    });
    znacka.hidden = skrivena() || stanje.otvoren;
  }
  function trepniZnacku() {
    if (!manje && !document.hidden && !znacka.hidden) {
      ["lijevo", "desno"].forEach(function (s) {
        var oko = document.getElementById("letvica-ikona-mirna-oko-" + s);
        if (!oko) return;
        oko.style.transformBox = "fill-box";
        oko.style.transformOrigin = "50% 50%";
        oko.animate([{ transform: "scaleY(1)" }, { transform: "scaleY(.08)" }, { transform: "scaleY(1)" }], { duration: 170 });
      });
    }
    setTimeout(trepniZnacku, 4000 + Math.random() * 4000);
  }
  znacka.addEventListener("mouseenter", function () {
    var voda = document.getElementById("letvica-znacka-voda");
    if (!manje && voda) voda.animate([{ transform: "translateX(0)" }, { transform: "translateX(-32px)" }], { duration: 1600, iterations: 2 });
  });
  znacka.addEventListener("click", otvori);

  // ---------- poruke ----------
  // tekst modela: odlomci, natuknice, **masno** i poveznice na stranice
  // programa (staze koje počinju s /), sve kao čvorovi, bez innerHTML
  function dodajRedak(roditelj, redak) {
    var dijelovi = redak.split(/(\*\*[^*]+\*\*|(?:^|\s)\/[a-z][\w\-\/#?=&.%]*)/);
    dijelovi.forEach(function (d) {
      if (!d) return;
      var masno = /^\*\*([^*]+)\*\*$/.exec(d);
      var staza = /^(\s?)(\/[a-z][\w\-\/#?=&.%]*?)([.,;:)]?)$/.exec(d);
      if (masno) {
        var b = document.createElement("strong");
        b.textContent = masno[1];
        roditelj.appendChild(b);
      } else if (staza) {
        if (staza[1]) roditelj.appendChild(document.createTextNode(staza[1]));
        var a = document.createElement("a");
        a.href = staza[2];
        a.textContent = staza[2];
        roditelj.appendChild(a);
        if (staza[3]) roditelj.appendChild(document.createTextNode(staza[3]));
      } else {
        roditelj.appendChild(document.createTextNode(d));
      }
    });
  }
  function tekstPoruke(el, tekst) {
    var popis = null;
    tekst.split("\n").forEach(function (redak) {
      var natuknica = /^\s*(?:[-*•]|\d+[.)])\s+(.*)$/.exec(redak);
      if (natuknica) {
        if (!popis) { popis = document.createElement("ul"); el.appendChild(popis); }
        var li = document.createElement("li");
        dodajRedak(li, natuknica[1]);
        popis.appendChild(li);
        return;
      }
      popis = null;
      if (!redak.trim()) return;
      var p = document.createElement("p");
      dodajRedak(p, redak.replace(/^#+\s*/, ""));
      el.appendChild(p);
    });
  }
  function nacrtajPoruku(m) {
    var d = document.createElement("div");
    d.className = "letvica-poruka " + (m.uloga === "user" ? "ja" : "ona") + (m.greska ? " greska" : "");
    if (m.uloga === "user") d.textContent = m.tekst;
    else tekstPoruke(d, m.tekst);
    if (m.uloga === "assistant" && !m.greska) {
      var s = document.createElement("span");
      s.className = "letvica-izvor";
      var dijelovi = [];
      if (m.pogledala && m.pogledala.length) dijelovi.push("Pogledala: " + m.pogledala.join(", "));
      if (m.model) dijelovi.push("Model: " + m.model + (m.vanjski ? " (izvan mreže goCOP-a)" : ""));
      s.textContent = dijelovi.join(" · ");
      if (dijelovi.length) d.appendChild(s);
    }
    poruke.appendChild(d);
    poruke.scrollTop = poruke.scrollHeight;
    return d;
  }
  function pozdrav() {
    var d = nacrtajPoruku({ uloga: "assistant", tekst: "Bok! Ja sam Letvica. Pitaj me o vodostajima, prognozi, " +
      "dionicama ili kako se nešto radi u programu. Ništa ne upisujem, samo čitam ono što i ti smiješ vidjeti." });
    d.classList.add("pozdrav");
  }
  function nacrtajRazgovor() {
    poruke.textContent = "";
    pozdrav();
    stanje.razgovor.forEach(nacrtajPoruku);
    prijedlozi.hidden = stanje.razgovor.length > 0;
  }

  // ---------- okno ----------
  function postaviPozu(ime) { if (L) L.postavi(ime); }
  function otvori() {
    if (stanje.otvoren) return;
    stanje.otvoren = true;
    osvjeziZnacku();
    okno.hidden = false;
    if (!L && window.napraviLetvicu) {
      zaglavlje.insertAdjacentHTML("afterbegin", window.LETVICA_CRTEZ.scena);
      L = window.napraviLetvicu(zaglavlje.querySelector("#scena"));
      if (L.postaviManjePokreta) L.postaviManjePokreta(manje);
    }
    nacrtajRazgovor();
    if (!manje) okno.animate([{ opacity: 0, transform: "scale(.4)" }, { opacity: 1, transform: "scale(1)" }],
      { duration: 220, easing: "cubic-bezier(.2,.8,.3,1)" });
    postaviPozu(stanje.ceka ? "razmislja" : "pozdrav");
    if (L) setTimeout(function () { L.izroni(); }, manje ? 0 : 180);
    if (!stanje.ceka) setTimeout(function () { if (stanje.otvoren && L && L.trenutna === "pozdrav") L.postavi("mirna"); }, 3200);
    setTimeout(function () { upit.focus(); }, 250);
  }
  function zatvori() {
    if (!stanje.otvoren) return;
    var kraj = function () {
      okno.hidden = true;
      stanje.otvoren = false;
      osvjeziZnacku();
      znacka.focus();
    };
    if (L) L.zaroni();
    if (manje) { kraj(); return; }
    setTimeout(function () {
      okno.animate([{ opacity: 1, transform: "scale(1)" }, { opacity: 0, transform: "scale(.4)" }],
        { duration: 200, easing: "ease-in" }).onfinish = kraj;
    }, 520);
  }
  document.getElementById("letvica-zatvori").addEventListener("click", zatvori);
  okno.addEventListener("keydown", function (e) { if (e.key === "Escape") zatvori(); });
  document.getElementById("letvica-novi").addEventListener("click", function () {
    if (stanje.ceka) return;
    stanje.razgovor = [];
    spremiRazgovor();
    nacrtajRazgovor();
    postaviPozu("mirna");
    upit.focus();
  });
  document.getElementById("letvica-sakrij").addEventListener("click", function () {
    try { localStorage.setItem(KLJUC_SKRIVENA, "1"); } catch (e) { /* bez spremanja */ }
    zatvori();
  });
  prijedlozi.querySelectorAll("button").forEach(function (b) {
    b.addEventListener("click", function () { pitaj(b.textContent); });
  });

  // ---------- pitanje ----------
  function povijestZaModel() {
    return stanje.razgovor.filter(function (m) { return !m.greska; }).slice(-POVIJEST_ZA_MODEL)
      .map(function (m) { return { uloga: m.uloga, tekst: m.tekst }; });
  }
  function pitaj(tekst) {
    tekst = (tekst || "").trim();
    if (!tekst || stanje.ceka) return;
    var povijest = povijestZaModel();
    stanje.razgovor.push({ uloga: "user", tekst: tekst });
    spremiRazgovor();
    nacrtajPoruku({ uloga: "user", tekst: tekst });
    prijedlozi.hidden = true;
    upit.value = "";
    stanje.ceka = true;
    posalji.disabled = true;
    var ceka = nacrtajPoruku({ uloga: "assistant", tekst: "Razmišljam…", greska: false });
    ceka.classList.add("ceka");
    ceka.setAttribute("aria-busy", "true");
    postaviPozu("razmislja");
    fetch("/letvica/pitaj", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept": "application/json" },
      body: JSON.stringify({ pitanje: tekst, povijest: povijest })
    }).then(function (res) {
      return res.json().catch(function () { return { greska: "Letvica sada ne može odgovoriti." }; });
    }).then(function (o) {
      return o;
    }, function () {
      return { greska: "Veza s programom je prekinuta. Pokušajte ponovno." };
    }).then(function (o) {
      ceka.remove();
      stanje.ceka = false;
      posalji.disabled = false;
      var m = o.greska
        ? { uloga: "assistant", tekst: o.greska, greska: true }
        : { uloga: "assistant", tekst: o.tekst, pogledala: o.pogledala, model: o.model, vanjski: o.vanjski };
      stanje.razgovor.push(m);
      spremiRazgovor();
      if (stanje.otvoren) {
        nacrtajPoruku(m);
        postaviPozu(m.greska ? "ne-zna" : "mirna");
      }
    });
  }
  obrazac.addEventListener("submit", function (e) {
    e.preventDefault();
    pitaj(upit.value);
  });
  upit.addEventListener("keydown", function (e) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      pitaj(upit.value);
    }
  });

  osvjeziZnacku();
  setTimeout(trepniZnacku, 2500);
})();
