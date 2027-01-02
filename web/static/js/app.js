// OpenStreetMapovi poslužitelji pločica odbijaju zahtjev preglednika koji ne
// kaže s koje stranice dolazi (osm.wiki/Blocked), a stranice goCOP-a imaju
// Referrer-Policy: same-origin, pa preglednik adresu prema van ne šalje.
// Pločice zato šalju samo ishodište (npr. https://cop.primjer.hr), bez putanje
// i upita; ostali zahtjevi stranice i dalje ne odaju ništa.
var UPUCIVAC_PLOCICA = 'strict-origin-when-cross-origin';

function escapeHtml(text) {
  return String(text == null ? '' : text).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}

// Natpis o podrijetlu karte (gocop.toml [karta] zasluge) je običan tekst.
// Leaflet natpis upisuje kao HTML, pa ga treba prije pretvoriti, da oznaka
// u natpisu ne postane dio stranice.
function zaslugeKarte(okvir, zadano) {
  return escapeHtml(okvir.dataset.zasluge || zadano || '');
}

function stationMapPopup(st, hideDetails) {
  var pragoviHtml = '';
  if (st.prep || st.regular || st.emergency || st.state) {
    pragoviHtml = '<div class="karta-popup-pragovi">' +
      '<div class="karta-popup-pragovi-naslov">Pragovi obrane:</div>' +
      '<div class="karta-popup-pragovi-mreza">' +
      (st.prep ? '<div><span class="karta-popup-faza p">P:</span> ' + escapeHtml(st.prep) + '</div>' : '') +
      (st.regular ? '<div><span class="karta-popup-faza r">R:</span> ' + escapeHtml(st.regular) + '</div>' : '') +
      (st.emergency ? '<div><span class="karta-popup-faza i">I:</span> ' + escapeHtml(st.emergency) + '</div>' : '') +
      (st.state ? '<div><span class="karta-popup-faza s">IS:</span> ' + escapeHtml(st.state) + '</div>' : '') +
      '</div></div>';
  }

  var reviewHtml = st.needs_review ? '<div class="karta-popup-red"><span class="karta-popup-znacka">⚠️ traži pregled</span></div>' : '';

  var latestHtml = '';
  if (st.latest_level || st.latest_flow) {
    latestHtml = '<div class="karta-popup-vodostaj">' +
      (st.latest_level ? '<div class="karta-popup-sitno">Najsvježiji vodostaj:</div>' +
      '<div class="karta-popup-vodostaj-vrijednost">' + escapeHtml(st.latest_level) + '</div>' : '') +
      (st.latest_fault ? '<div class="karta-popup-kvar" data-znak-kvara>' +
      '<svg class="icon" aria-hidden="true"><use href="/static/img/icons.svg#triangle-alert"/></svg>' +
      '<span>' + escapeHtml(st.latest_fault) + '</span></div>' : '') +
      (st.latest_flow ? '<div>Protok: <strong>' + escapeHtml(st.latest_flow) + '</strong></div>' : '') +
      (st.latest_time ? '<div class="karta-popup-sitno">' + escapeHtml(st.latest_time) + '</div>' : '') +
      '</div>';
  }

  var popupHtml = '<div class="karta-popup karta-postaja-popup">' +
    '<div class="karta-popup-naslov"><a href="' + escapeHtml(st.detail_url) + '">' + escapeHtml(st.name) + '</a></div>' +
    '<div class="karta-popup-opis">' +
    (st.watercourse ? '<strong>' + escapeHtml(st.watercourse) + '</strong>' : '') +
    (st.stationing ? ' · ' + escapeHtml(st.stationing) : '') +
    '</div>' +
    (st.country ? '<div class="karta-popup-sitno">📍 ' + escapeHtml(st.country) + '</div>' : '') +
    (Number.isFinite(st.lat) && Number.isFinite(st.lon) ? '<div class="karta-popup-sitno">Koordinate: ' + st.lat.toFixed(6) + ', ' + st.lon.toFixed(6) + '</div>' : '') +
    reviewHtml +
    latestHtml +
    pragoviHtml +
    (hideDetails ? '' : '<div class="karta-popup-radnje"><a href="' + escapeHtml(st.detail_url) + '" class="karta-popup-gumb">Prikaži detalje postaje</a></div>') +
    '</div>';
  return popupHtml;
}

// Ikona letve na kartama letvi: zadano posebna ikona (stupić s E-podjelom),
// ili ikona koju je uprava izabrala u Administraciji › Karte. Posebna ikona
// raste s veličinom točke; kod 32 px visoka je 44 px.
function stvoriLetvaIkonu() {
  if (typeof L === 'undefined') return null;
  var pk = postavkeKarte(), stil = (pk.objekti || {}).LETVA || {};
  if (stil.ikona && stil.ikona !== 'letva') {
    var stl = getComputedStyle(document.documentElement);
    return ikonaObjekta(stil, stil.boja || (stl.getPropertyValue('--primary') || '').trim() || '#173e74');
  }
  return posebnaIkonaLetve();
}

// htmlPosebneLetve: SVG letve (stupić s E-podjelom); i za pregled u
// Administraciji › Karte
function htmlPosebneLetve(sirina, visina) {
  return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 44" width="' + sirina + '" height="' + visina + '" class="letva-svg">' +
      '<path d="M3,2 L15,2 L15,36 L9,42 L3,36 Z" fill="#ffffff" stroke="#334155" stroke-width="1.2" stroke-linejoin="round"/>' +
      '<rect x="3.6" y="2.6" width="10.8" height="6.6" fill="#dc2626"/>' +
      '<path d="M5.5,4.2 H8.5 M5.5,6 H7.5 M5.5,7.8 H8.5 M5.5,4.2 V7.8" stroke="#ffffff" stroke-width="1.2" stroke-linecap="square" fill="none"/>' +
      '<rect x="9.5" y="4.2" width="1" height="3.6" fill="#ffffff"/>' +
      '<rect x="11.5" y="4.2" width="1.8" height="3.6" rx="0.5" fill="none" stroke="#ffffff" stroke-width="0.8"/>' +
      '<path d="M12.5,10.5 H9.5 M12.5,12.5 H10.5 M12.5,14.5 H9.5 M12.5,10.5 V14.5" stroke="#1e293b" stroke-width="1.2" stroke-linecap="square" fill="none"/>' +
      '<path d="M5.5,16.5 H8.5 M5.5,18.5 H7.5 M5.5,20.5 H8.5 M5.5,16.5 V20.5" stroke="#1e293b" stroke-width="1.2" stroke-linecap="square" fill="none"/>' +
      '<path d="M12.5,22.5 H9.5 M12.5,24.5 H10.5 M12.5,26.5 H9.5 M12.5,22.5 V26.5" stroke="#1e293b" stroke-width="1.2" stroke-linecap="square" fill="none"/>' +
      '<path d="M5.5,28.5 H8.5 M5.5,30.5 H7.5 M5.5,32.5 H8.5 M5.5,28.5 V32.5" stroke="#1e293b" stroke-width="1.2" stroke-linecap="square" fill="none"/>' +
      '<circle cx="9" cy="35.5" r="1.2" fill="#dc2626"/>' +
      '<polygon points="7.5,36.5 10.5,36.5 9,41" fill="#334155"/>' +
    '</svg>';
}

function posebnaIkonaLetve() {
  var k = (postavkeKarte().velicina || 32) / 32;
  return L.divIcon({
    className: 'letva-map-marker-wrap',
    html: '<div class="letva-stupic" title="Vodomjerna letva">' + htmlPosebneLetve(Math.round(18 * k), Math.round(44 * k)) + '</div>',
    iconSize: [Math.round(18 * k), Math.round(44 * k)],
    iconAnchor: [Math.round(9 * k), Math.round(42 * k)],
    popupAnchor: [0, -Math.round(40 * k)]
  });
}

// goCOP klijentska skripta — SSE sinkronizacija i responzivna interakcija

document.addEventListener("DOMContentLoaded", () => {
  initSSE();
  initSectorAreaChangers();
  initLiveSearch();
  initDosegPoUlozi();
  initProfilOkvir();
});

// Profil: lijevo popis odjeljaka, desno jedan otvoren, po sidru u adresi.
// Sidro može biti i nešto unutar odjeljka (#rezervni-kodovi, #zig): tada se
// otvori odjeljak u kojem je i stranica skoči na njega. Na mobitelu bez
// sidra stoji samo popis; „← Profil” vodi na #profil, pa opet na popis.
function initProfilOkvir() {
  const okvir = document.querySelector("[data-profil-okvir]");
  if (!okvir) return;
  const odjeljci = Array.from(okvir.querySelectorAll(".profil-odjeljak"));
  const poveznice = Array.from(okvir.querySelectorAll('.profil-odjeljci a[href^="#"]'));
  const mobitel = window.matchMedia("(max-width: 767px)");
  const prikazi = () => {
    const id = decodeURIComponent(window.location.hash.slice(1));
    const cilj = id ? document.getElementById(id) : null;
    let otvoren = cilj ? cilj.closest(".profil-odjeljak") : null;
    // uz privremenu lozinku otvara se Lozinka za goCOP (data-zadano)
    const zadano = okvir.dataset.zadano ? document.getElementById(okvir.dataset.zadano) : null;
    if (!otvoren && !mobitel.matches) otvoren = zadano || odjeljci[0];
    okvir.classList.toggle("ima-odjeljak", Boolean(otvoren));
    odjeljci.forEach((o) => { o.hidden = o !== otvoren; });
    poveznice.forEach((a) => {
      const odabran = Boolean(otvoren) && a.getAttribute("href") === "#" + otvoren.id;
      a.classList.toggle("je-odabran", odabran);
      if (odabran) a.setAttribute("aria-current", "true"); else a.removeAttribute("aria-current");
    });
    if (cilj && otvoren && cilj !== otvoren) cilj.scrollIntoView({ block: "start" });
    else if (cilj) window.scrollTo(0, 0);
  };
  window.addEventListener("hashchange", prikazi);
  mobitel.addEventListener("change", prikazi);
  prikazi();
  // poruka nakon spremanja stoji u odjeljku na koji se odnosi, ispod naslova
  const otvoren = odjeljci.find((o) => !o.hidden);
  if (otvoren && window.location.hash) {
    const naslov = otvoren.querySelector("h2");
    document.querySelectorAll("main.main-content > .alert-success, main.main-content > .alert-danger").forEach((p) => {
      if (naslov) naslov.after(p); else otvoren.prepend(p);
    });
  }
}

// Obrazac s data-zadrzi-upisano pamti upisano dok se šalje. Kad se stranica
// vrati s greškom (?error=), kad je umjesto spremanja došla stranica prijave
// jer je prijava istekla, ili kad odgovor uopće nije stigao jer nema signala,
// upisano se vrati u polja, da čovjek ne mora sve ispočetka. Lozinke se ne
// pamte, a izabrane datoteke preglednik ne da vratiti, pa uz njih piše da ih
// treba dodati ponovno. Skriveno polje pamti se samo kad je označeno s
// data-zadrzi: takvo nosi retke koje skripta stranice slaže, i na promjenu ih
// složi iznova. Polje s data-ne-vracaj ostaje kakvo je
// na stranici: primatelj kojem je akt u međuvremenu poslan ne označi se opet.
// data-stranica je adresa obrasca kad se ona na kojoj stoji ne da otvoriti.
// data-zapis kaže o kojem je zapisu riječ kad to ne kažu skrivena polja, a
// data-novi-zapis da na stranici još nema ničijeg teksta. Polje s data-usporedi
// uspoređuje se kao i tekst kad je drugdje spremljeno nešto drugo. Poslije vraćanja
// obrazac dobije događaj upisano-vraceno, da stranica složi što o tome ovisi.
const UPISANO = "upisano:";

// Svako slanje nosi u adresi svoju oznaku (slanje=…), a program je uz odgovor
// vrati kolačićem (odgovor_slanja.go). Bez tog kolačića ne zna se je li upisano
// spremljeno, pa se ne zaboravlja: „1” je primljeno, „0” odbijeno uz poruku, a
// „2” odbijeno jer je prijava istekla.
const SLANJE = "gocop_slanje_";

function novaOznakaSlanja() {
  return Array.from(window.crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, "0")).join("");
}

// oznaciSlanje stavlja oznaku u adresu na koju obrazac ide; gumb zna imati svoju adresu
function oznaciSlanje(f, gumb, oznaka) {
  const uGumbu = Boolean(gumb && gumb.getAttribute && gumb.getAttribute("formaction"));
  const nosi = uGumbu ? gumb : f, ime = uGumbu ? "formaction" : "action";
  const adresa = new URL(nosi.getAttribute(ime) || "", window.location.href);
  adresa.searchParams.set("slanje", oznaka);
  nosi.setAttribute(ime, adresa.pathname + adresa.search + adresa.hash);
}

function odgovorSlanja(oznaka) {
  const kolacic = document.cookie.split("; ").find((k) => k.startsWith(SLANJE + oznaka + "="));
  return kolacic ? kolacic.slice(kolacic.indexOf("=") + 1) : "";
}

// bezOdgovora javlja da za poslano ne znamo je li spremljeno. Odgovor se troši
// jednom: dalje o njemu govori oznaka uz upisano. Odbijeno je bez odgovora dok
// osoba ne otvori stranicu na kojoj piše zašto.
function bezOdgovora(upisano, kljuc) {
  if (!upisano || !upisano.slanje) return false;
  const odgovor = odgovorSlanja(upisano.slanje);
  if (!odgovor || odgovor === "0" && !new URLSearchParams(window.location.search).has("error")) return true;
  document.cookie = SLANJE + upisano.slanje + "=; Path=/; Max-Age=0" + (window.location.protocol === "https:" ? "; Secure" : "");
  upisano.zadnjeSlanje = upisano.slanje;
  upisano.odgovor = odgovor;
  upisano.slanje = "";
  upisano.istekla = odgovor === "2";
  spremisteUpisanog((s) => s.setItem(kljuc, JSON.stringify(upisano)));
  return false;
}

function spremisteUpisanog(radi) {
  try { return radi(window.sessionStorage); } catch (e) { return null; } // bez njega obrazac radi kao prije
}

// poljaZaPamcenje su polja obrasca s imenom pod kojim se pamte; polja istog
// imena razlikuju se po redu, a kvačice po vrijednosti
function poljaZaPamcenje(f) {
  const vidjeno = {};
  return Array.from(f.elements).filter((p) => p.name && !["password", "submit", "button", "file"].includes(p.type) &&
    (p.type !== "hidden" || p.hasAttribute("data-zadrzi"))).map((p) => {
    const kvacica = p.type === "checkbox" || p.type === "radio";
    let ime = kvacica ? "☑" + p.name + "=" + p.value : p.name;
    vidjeno[ime] = (vidjeno[ime] || 0) + 1;
    if (vidjeno[ime] > 1) ime += "#" + vidjeno[ime];
    return { p, ime, vrijednost: kvacica ? "checked" : "value" };
  });
}

// kljucUpisanog: isti obrazac služi svim zapisima iste vrste, a kojem pripada
// kažu skrivena polja kakva su pri otvaranju. Upisano u jedan zapis ne vraća se u drugi.
// Polje s data-nije-zapis mijenja se pri svakom otvaranju, pa ne kaže koji je zapis.
function kljucUpisanog(f) {
  if (f.getAttribute("data-zapis")) return UPISANO + f.getAttribute("data-zapis");
  const zapis = Array.from(f.elements).filter((p) => p.type === "hidden" && p.name && !p.hasAttribute("data-zadrzi") && !p.hasAttribute("data-nije-zapis"));
  return UPISANO + f.getAttribute("action") + " " + zapis.map((p) => p.name + "=" + p.value).join("&");
}

// saStranice je vrijednost polja kakvu je poslao program, prije ičijeg pisanja
function saStranice({ p, vrijednost }) {
  if (vrijednost === "checked") return p.defaultChecked;
  if (!p.options) return p.defaultValue;
  const izbor = Array.from(p.options).find((o) => o.defaultSelected) || p.options[0];
  return izbor ? izbor.value : "";
}

// istaVrijednost ne gleda razmake na kraju, koje spremanje makne
function istaVrijednost(a, b) {
  const bezRazmaka = (v) => (typeof v === "string" ? v.replace(/\r\n/g, "\n").trim() : Boolean(v));
  return bezRazmaka(a) === bezRazmaka(b);
}

// vidljivaUpisana su polja koja osoba vidi, a u upisanom imaju vrijednost
function vidljivaUpisana(f, upisano) {
  return poljaZaPamcenje(f).filter((x) => x.p.type !== "hidden" && x.ime in upisano.polja);
}

// istoKaoNaStranici: program na stranici već pokazuje sve što je upisano. Na
// obrascu novog zapisa to ne znači da je spremljeno: ondje stoje samo zadane
// vrijednosti, npr. stanje po knjizi u novoj inventuri.
function istoKaoNaStranici(f, upisano) {
  return !f.hasAttribute("data-novi-zapis") && !upisano.datoteka && vidljivaUpisana(f, upisano).every((x) => istaVrijednost(saStranice(x), upisano.polja[x.ime]));
}

// promijenjenoDrugdje je tekst koji je na stranici sada, a nije ni upisano ni
// ono što je ondje pisalo kad se počelo pisati: spremljen je u međuvremenu.
// Polje s data-iz-fotografije program popuni i sam, iz poslane fotografije.
function promijenjenoDrugdje(f, upisano) {
  if (f.hasAttribute("data-novi-zapis")) return "";
  const prije = upisano.prije || {};
  return vidljivaUpisana(f, upisano).filter((x) => (["text", "textarea", "email", "tel"].includes(x.p.type) || x.p.hasAttribute("data-usporedi")) && x.ime in prije &&
    !(upisano.datoteka && x.p.hasAttribute("data-iz-fotografije")) &&
    !istaVrijednost(saStranice(x), prije[x.ime]) && !istaVrijednost(saStranice(x), upisano.polja[x.ime]))
    .map((x) => (natpisPolja(x.p) ? natpisPolja(x.p) + ": " : "") + (saStranice(x).trim() || "(prazno)")).join("\n");
}

function natpisPolja(p) {
  const l = p.labels && p.labels[0];
  if (!l) return (p.getAttribute && p.getAttribute("aria-label")) || ""; // polja u tablici
  return (l.querySelector("span") || l).textContent.replace(/[*\s]+/g, " ").trim();
}

// tekstUpisanog je upisano kao običan tekst s nazivima polja, za kopiranje kad
// se obrazac više ne može otvoriti
function tekstUpisanog(f) {
  return poljaZaPamcenje(f).filter((x) => x.p.type !== "hidden" && x.p.type !== "checkbox" && (x.p.type !== "radio" || x.p.checked)).map(({ p }) => {
    if (p.type === "radio") return natpisPolja(p);
    const izbor = p.selectedOptions && p.selectedOptions[0];
    const vrijednost = (izbor && p.value ? izbor.textContent : p.value).trim();
    return vrijednost && (natpisPolja(p) ? natpisPolja(p) + ": " : "") + vrijednost;
  }).filter(Boolean).join("\n");
}

// nazivObrasca je naziv iz data-naziv, a bez njega naslov stranice, za poruke o upisanom
function nazivObrasca(f) {
  if (f.getAttribute("data-naziv")) return f.getAttribute("data-naziv");
  const naslov = document.querySelector("[data-naziv-stranice]");
  return naslov ? (naslov.getAttribute("data-naziv-stranice") || naslov.textContent).replace(/\s+/g, " ").trim() : "";
}

// nijeSpremljeno kaže koji obrazac nije spremljen, da se poruke razlikuju kad ih je više
function nijeSpremljeno(upisano) {
  const nije = upisano.slanje && !upisano.istekla || upisano.nejasno ? "možda nije" : "nije";
  return upisano.naziv ? "Obrazac „" + upisano.naziv + "”, poslan " + kadPoslano(upisano) + ", " + nije + " spremljen" : "Upisano " + nije + " spremljeno";
}

// kadPoslano je „u 10:15”, a kad je slanje od nekog ranijeg dana, uz to i dan
function kadPoslano(upisano) {
  return (upisano.dan && upisano.dan !== danasnjiDan() ? upisano.dan + " " : "") + "u " + upisano.kad;
}

function danasnjiDan() { return new Date().toLocaleDateString("hr-HR"); }

function sadasnjiSat() { return new Date().toLocaleTimeString("hr-HR", { hour: "2-digit", minute: "2-digit" }); }

function programskaPolja(f) {
  return Array.from(f.elements).filter((p) => p.dataset && p.dataset.programsko !== undefined).map((p) => p.name);
}

// Uz proba (poslana je samo proba akta) vrati u adresi vraća upisano; poslije
// pravog slanja s iste stranice ne, da akt ne ode dvaput. Uz nejasno je isto
// već bilo poslano bez odgovora: možda je spremljeno, i kad je ovo odbijeno.
function zapamtiUpisano(f, kljuc, osoba, proba, slanje) {
  const q = new URLSearchParams(window.location.search);
  q.delete("error");
  q.delete("success");
  q.delete("vrati");
  q.delete("slanje");
  const ranije = spremisteUpisanog((s) => JSON.parse(s.getItem(kljuc))) || {};
  const nejasno = ranije.osoba === osoba && Boolean(ranije.nejasno || ranije.slanje && !odgovorSlanja(ranije.slanje));
  const upisano = { osoba, proba, slanje, nejasno, dan: danasnjiDan(), prije: {}, programsko: programskaPolja(f), naziv: nazivObrasca(f), kad: sadasnjiSat(), tekst: tekstUpisanog(f), stranica: f.getAttribute("data-stranica") || window.location.pathname + (q.toString() ? "?" + q.toString() : ""), polja: {}, datoteka: 0 };
  poljaZaPamcenje(f).forEach((x) => { upisano.polja[x.ime] = x.p[x.vrijednost]; upisano.prije[x.ime] = saStranice(x); });
  Array.from(f.elements).filter((p) => p.type === "file").forEach((p) => { upisano.datoteka += p.files.length; });
  return spremisteUpisanog((s) => { s.setItem(kljuc, JSON.stringify(upisano)); return true; });
}

function vratiUpisano(f, upisano) {
  f.dataset.vraceno = "1";
  // data-potroseno je oznaka obrasca pod kojom je već upisano nešto drugo (oznaka_obrasca.go)
  const polja = poljaZaPamcenje(f).filter((x) => x.ime in upisano.polja && !x.p.hasAttribute("data-ne-vracaj") &&
    x.p.getAttribute("data-potroseno") !== upisano.polja[x.ime]);
  const promijenjena = polja.filter((x) => x.p[x.vrijednost] !== upisano.polja[x.ime]);
  f.dataset.vracaUpisano = "1";
  try {
    polja.forEach((x) => {
      x.p[x.vrijednost] = upisano.polja[x.ime];
      x.p.dispatchEvent(new Event("change", { bubbles: true }));
    });
    // promjena jednog polja zna drugo prepisati ili mu tek složiti izbor
    polja.forEach((x) => { x.p[x.vrijednost] = upisano.polja[x.ime]; });
  } finally {
    delete f.dataset.vracaUpisano;
  }
  // što je vraćeno mora se i vidjeti, i kad je odjeljak bio sklopljen
  promijenjena.forEach((x) => {
    for (let d = x.p.closest("details"); d; d = d.parentElement.closest("details")) d.open = true;
  });
  f.dispatchEvent(new CustomEvent("upisano-vraceno", { detail: upisano.polja }));
  if (Array.isArray(upisano.programsko) && upisano.programsko.length) {
    Array.from(f.elements).filter((p) => p.dataset && upisano.programsko.includes(p.name)).forEach((p) => { p.dataset.programsko = ""; });
  }
  const datoteke = Array.from(f.elements).find((p) => p.type === "file");
  if (!upisano.datoteka || !datoteke) return;
  const napomena = document.createElement("p");
  napomena.className = "alert alert-warning";
  napomena.textContent = napomenaDatoteka(upisano, jeDokument(datoteke));
  datoteke.parentElement.before(napomena);
}

// jeDokument: polje prima tablicu, PDF ili slično, a ne fotografiju
function jeDokument(p) {
  return Boolean(p.accept) && !p.accept.includes("image");
}

// napomenaDatoteka: odabranu datoteku program ne može vratiti u obrazac
function napomenaDatoteka(upisano, dokument) {
  const nejasno = upisano.slanje || upisano.nejasno;
  if (dokument) return nejasno ? "Provjeri je li datoteka spremljena. Ako nije, odaberi je ponovno." : "Datoteka nije spremljena. Odaberi je ponovno.";
  if (nejasno) return "Provjeri jesu li fotografije (" + upisano.datoteka + ") spremljene. Ako nisu, snimi ih ili dodaj ponovno.";
  return upisano.datoteka === 1 ? "Fotografija nije spremljena. Snimi je ili dodaj ponovno." : "Fotografije (" + upisano.datoteka + ") nisu spremljene. Snimi ih ili dodaj ponovno.";
}

// Na „Natrag” preglednik u svježe otvoren obrazac vrati utipkano, ali ne i
// jednokratnu oznaku s kojom je poslano (oznaka_obrasca.go), pa bi isto bilo
// novi upis. Zato poslano ostane i uz tu stranicu u povijesti kartice. Obrazac
// otvoren s izbornika nova je stranica i toga nema. Polje s data-programsko je
// ono koje je pri slanju popunio program, a ne osoba, npr. sadašnje vrijeme.
function zapamtiPoslano(f, kljuc, osoba, slanje) {
  if (!Array.from(f.elements).some((p) => p.name === "oznaka_obrasca")) return;
  const polja = {};
  poljaZaPamcenje(f).forEach((x) => { polja[x.ime] = x.p[x.vrijednost]; });
  window.history.replaceState({ ...window.history.state, poslano: { kljuc, osoba, polja, programsko: programskaPolja(f), slanje, dan: danasnjiDan(), kad: sadasnjiSat() } }, "");
}

function porukaPoslanog(poslano, odgovor) {
  if (odgovor === "0") return "Zapis nije spremljen jer je program odbio slanje " + kadPoslano(poslano) + ". Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. ";
  if (odgovor === "2") return "Zapis nije spremljen jer te program u međuvremenu odjavio. Provjeri obrazac i pokušaj ponovno, ili pritisni „Odbaci upisano”. ";
  return "Ovaj obrazac već je poslan " + kadPoslano(poslano) + ". Za novi upis pritisni „Odbaci upisano”. ";
}

// vratiPoslano u obrazac vraća točno ono što je zadnje poslano s ove stranice:
// preglednik ne vraća polja s autocomplete="off" (npr. Očitao), zna vratiti
// starije vrijeme od zadnjeg slanja, a vraćanje samo dijela polja može
// pregaziti ovisan izbor (npr. oblik u zahvatu u skladištu). Kad je poslano
// nakon povratka već mijenjano bez novog slanja, vraća se samo oznaka, da
// korisnikove izmjene ostanu. Tuđe poslano u istoj kartici se odbacuje.
function vratiPoslano(f, kljuc, osoba, upisano) {
  const poslano = (window.history.state || {}).poslano;
  if (!poslano || poslano.kljuc !== kljuc) return;
  if (poslano.osoba !== osoba) {
    const ostalo = { ...window.history.state };
    delete ostalo.poslano;
    window.history.replaceState(Object.keys(ostalo).length ? ostalo : null, "");
    return;
  }
  const polja = {};
  poljaZaPamcenje(f).filter((x) => x.ime in poslano.polja && (!poslano.mijenjano || x.ime === "oznaka_obrasca"))
    .forEach((x) => { polja[x.ime] = poslano.polja[x.ime]; });
  vratiUpisano(f, { polja, programsko: poslano.mijenjano ? [] : poslano.programsko });
  const odgovor = poslano.odgovor || (poslano.slanje && odgovorSlanja(poslano.slanje)) ||
    (upisano && upisano.osoba === osoba && upisano.zadnjeSlanje === poslano.slanje && upisano.odgovor) || "";
  if (odgovor && !poslano.odgovor) {
    poslano.odgovor = odgovor;
    window.history.replaceState({ ...window.history.state, poslano }, "");
  }
  porukaObrasca(f, porukaPoslanog(poslano, odgovor), gumbOdbaci(() => odbaciVraceno([kljuc], f.getAttribute("data-prazan"))));
  if (!f._pratiPoslano) {
    f._pratiPoslano = true;
    ["input", "change"].forEach((v) => f.addEventListener(v, () => pratiPromjenu(f, kljuc, osoba)));
  }
}

// pratiPromjenu zapamti da se poslani obrazac poslije „Natrag” mijenja, i to
// jednom javi stranici (poslano-promijenjeno): to više nije ono što je poslano.
// Čita trenutno poslano iz povijesti, da stari slušač nikad ne pregazi novo
// slanje, i šuti dok se upisano vraća ili dok slanje upravo odlazi.
function pratiPromjenu(f, kljuc, osoba) {
  if (f.dataset.saljePoslano || f.dataset.vracaUpisano) return;
  const poslano = (window.history.state || {}).poslano;
  if (!poslano || poslano.kljuc !== kljuc || poslano.osoba !== osoba || poslano.mijenjano) return;
  if (poljaZaPamcenje(f).every((x) => x.p.type === "hidden" || x.ime in poslano.polja && istaVrijednost(x.p[x.vrijednost], poslano.polja[x.ime]))) return;
  poslano.mijenjano = true;
  window.history.replaceState({ ...window.history.state, poslano }, "");
  f.dispatchEvent(new CustomEvent("poslano-promijenjeno", { detail: poslano }));
}

// porukaNaVrhu dodaje na vrh stranice poruku o upisanom
function porukaNaVrhu(...dijelovi) {
  const sadrzaj = document.querySelector("main.main-content");
  if (!sadrzaj) return null;
  const poruka = document.createElement("div");
  poruka.className = "alert alert-warning";
  poruka.append(...dijelovi);
  sadrzaj.prepend(poruka);
  return poruka;
}

// porukaObrasca je poruka na vrhu o obrascu f, i stoji jednom. Poslije „Natrag”
// preglednik vrati i pomak stranice, pa bi poruka ostala iznad zaslona: zato se
// stranica na nju pomakne, osim kad se u obrazac već piše.
function porukaObrasca(f, ...dijelovi) {
  if (f.porukaObrasca) f.porukaObrasca.remove();
  const poruka = porukaNaVrhu(...dijelovi);
  f.porukaObrasca = poruka;
  if (!poruka) return;
  const dovedi = () => window.setTimeout(() => { if (!f.contains(document.activeElement)) poruka.scrollIntoView({ block: "start" }); });
  if (document.readyState === "complete") dovedi();
  else window.addEventListener("load", dovedi, { once: true });
}

// pokaziUpisano je sklopljen prikaz upisanog, samo za čitanje i kopiranje
function pokaziUpisano(upisano) { return sklopljenTekst("Pokaži upisano", upisano.tekst || ""); }

function sklopljenTekst(natpis, sadrzaj) {
  const prikaz = document.createElement("details");
  const naslov = document.createElement("summary");
  naslov.textContent = natpis;
  const tekst = document.createElement("pre");
  tekst.className = "upisano-tekst";
  tekst.textContent = sadrzaj;
  prikaz.append(naslov, tekst);
  return prikaz;
}

// Poruke kad program nije potvrdio slanje: nije bilo signala ili je javio kvar.
// Upisano je možda i spremio, pa ne piše da sigurno nije.
function nijePotvrdeno(upisano) {
  return upisano.istekla && !upisano.nejasno ? "Upisano nije spremljeno jer te program u međuvremenu odjavio. " : "Upisano " + kadPoslano(upisano) + " možda nije spremljeno jer program to nije potvrdio. ";
}

function javiPromijenjeno(f, upisano) {
  const drugdje = promijenjenoDrugdje(f, upisano);
  if (drugdje) porukaNaVrhu("U međuvremenu je ovdje spremljeno nešto drugo. Pogledaj što, pa u obrazac prepiši što ti od toga treba. ", sklopljenTekst("Pokaži što je spremljeno", drugdje));
}

function javiIstoKaoNaStranici(upisano) {
  porukaNaVrhu("Program nije potvrdio slanje " + kadPoslano(upisano) + ", ali na stranici je sve što je tada upisano. Provjeri treba li još što spremiti ili predati.");
}

// javiVraceno kaže da su polja popunjena onim što je bilo upisano. Uz grešku
// to stoji u poruci o njoj, a poslije isteka prijave je zasebno. Ista poruka
// stoji jednom, i kad je vraćeno više obrazaca iste stranice (receno).
// Uz poruku je gumb odbaci, za onoga tko isti obrazac želi prazan.
function javiVraceno(f, upisano, receno, odbaci) {
  const vrsta = upisano.bezObrasca ? "bez obrasca" : upisano.istekla ? "istekla" : upisano.slanje ? "bez odgovora" : "greška";
  if (receno.has(vrsta)) return;
  receno.add(vrsta);
  const greska = document.querySelector("main.main-content > .alert-danger");
  if (vrsta === "istekla" || vrsta === "bez odgovora") {
    javiPromijenjeno(f, upisano);
    porukaObrasca(f, nijePotvrdeno(upisano) + "Vraćeno je u obrazac: provjeri ga i pokušaj ponovno. ", gumbOdbaci(odbaci));
  } else if (upisano.bezObrasca) porukaNaVrhu("Ovo ranije nije spremljeno. Vraćeno je u obrazac: provjeri ga i pokušaj ponovno. ", gumbOdbaci(odbaci));
  else if (greska) greska.append((/[.!?]\s*$/.test(greska.textContent) ? "" : ".") + " Upisano je vraćeno u obrazac. ", gumbOdbaci(odbaci));
}

// odbaciVraceno zaboravi upisano i ponovno otvori stranicu bez poruke o grešci.
// Kad upisano vraća i poslužitelj, prazan je adresa obrasca bez njega.
function odbaciVraceno(kljucevi, prazan) {
  if (!window.confirm("Odbaciti sve što je upisano u obrazac? To se ne može vratiti.")) return;
  // isto upisano zna biti zapamćeno i kao neposlano, ako je u međuvremenu poslan drugi obrazac
  spremisteUpisanog((s) => Object.keys(s).filter((k) => kljucevi.some((x) => k === x || k.startsWith(NEPOSLANO + x + "#"))).forEach((k) => s.removeItem(k)));
  window.history.replaceState(null, ""); // ista adresa inače zadrži ono iz zapamtiPoslano
  if (prazan) { window.location.replace(prazan); return; }
  const q = new URLSearchParams(window.location.search);
  ["error", "success", "vrati", "nesacuvano", "slanje"].forEach((ime) => q.delete(ime));
  window.location.replace(window.location.pathname + (q.toString() ? "?" + q.toString() : ""));
}

// javiSacuvano nudi obrazac koji nije spremljen jer je prijava istekla ili jer
// program slanje nije potvrdio; zaboravi briše upisano
function javiSacuvano(upisano, kljuc, zaboravi) {
  // na adresi obrasca, a obrasca nema: list je predan ili akt ovjeren drugdje.
  // Stranica to može i sama reći, s data-zapis obrasca u data-bez-obrasca.
  const zapis = document.querySelector("[data-bez-obrasca]");
  const zatvoren = upisano.stranica.split("#")[0] === window.location.pathname + window.location.search ||
    Boolean(zapis) && kljuc === UPISANO + zapis.getAttribute("data-bez-obrasca");
  const veza = document.createElement(zatvoren ? "span" : "a");
  if (!zatvoren) veza.href = upisano.stranica;
  veza.textContent = zatvoren ? "Obrazac se više ne može otvoriti, a upisano možeš kopirati." : "Otvori obrazac";
  const gumb = gumbOdbaci(() => { zaboravi(); poruka.remove(); });
  const zasto = upisano.istekla && !upisano.nejasno ? " jer te program u međuvremenu odjavio." : " jer program to nije potvrdio.";
  const poruka = porukaNaVrhu(nijeSpremljeno(upisano) + zasto + " Upisano je sačuvano na ovom uređaju dok ne zatvoriš karticu. ", veza, " ", gumb, pokaziUpisano(upisano));
}

// javiBezObrasca pokaže upisano kad se obrazac više ne može otvoriti, npr. jer
// je nacrt objavljen drugdje. Uz samu poruku o grešci stoji ispod nje, otvoreno,
// a poslije na svakoj stranici dok se ne odbaci, da se može prepisati u novi obrazac.
function javiBezObrasca(upisano, uzPoruku, zaboravi) {
  const prikaz = pokaziUpisano(upisano);
  prikaz.open = uzPoruku;
  const gumb = gumbOdbaci(() => { zaboravi(); poruka.remove(); });
  const poruka = porukaNaVrhu(nijeSpremljeno(upisano) + ". Kopiraj što ti treba. " + (upisano.datoteka ? "Fotografije nisu spremljene. " : ""), gumb, prikaz);
  const greska = uzPoruku && document.querySelector("main.main-content > .alert-danger");
  if (greska && poruka) greska.after(poruka);
}

function gumbOdbaci(radi) {
  const gumb = document.createElement("button");
  gumb.type = "button";
  gumb.className = "btn btn-sm btn-link upisano-odbaci";
  gumb.textContent = "Odbaci upisano";
  gumb.addEventListener("click", radi);
  return gumb;
}

// pratiProgramskiDatum osvježava datum koji je upisao program (data-zadano na
// input[type=date]) kad se poslije „Natrag” poslan obrazac mijenja za novi
// upis. Datum koji je upisala osoba ostaje. Pri slanju se datum ne mijenja, ni
// kad je obrazac otvoren preko ponoći: osoba šalje dan koji vidi, a događaj je
// možda od jučer.
function pratiProgramskiDatum(f) {
  Array.from(f.elements).filter((p) => p.type === "date" && p.dataset && p.dataset.zadano !== undefined).forEach((polje) => {
    let dirano = false, osvjezavam = false;
    const danas = () => {
      const d = new Date(Date.now() - new Date().getTimezoneOffset() * 60000);
      return d.toISOString().slice(0, 10);
    };
    const postavi = (v) => {
      polje.value = v;
      if (polje.max && polje.max < v) polje.max = v;
      osvjezavam = true;
      polje.dispatchEvent(new Event("change"));
      osvjezavam = false;
    };
    const oznaciDirano = () => { if (!osvjezavam) { dirano = true; delete polje.dataset.programsko; } };
    polje.addEventListener("input", oznaciDirano);
    polje.addEventListener("change", oznaciDirano);
    f.addEventListener("upisano-vraceno", () => { dirano = true; });
    f.addEventListener("poslano-promijenjeno", (e) => {
      if (polje.dataset.programsko === undefined || polje.value !== e.detail.polja[polje.name]) return;
      const d = danas();
      polje.dataset.zadano = d;
      postavi(d);
      dirano = false;
    });
    f.addEventListener("submit", (e) => {
      if (e.defaultPrevented || f.dataset.odzivSalje) return;
      if (!dirano && polje.value === polje.dataset.zadano) {
        polje.dataset.programsko = "";
        dirano = true;
      }
    });
  });
}

// Obrazac s data-zadrzi-upisano u kojem je osoba nešto promijenila, a poslan
// je drugi obrazac iste stranice, pamti se zasebno (NEPOSLANO), da tekst ne
// nestane kad se stranica ponovno otvori. On nije poslan: uz njega ne piše
// ništa o slanju i ne šalje se sam.
const NEPOSLANO = "neposlano:";

// kljuceviNeposlanih su obrasci stranice uz ključ pod kojim se pamte kad nisu
// poslani: ključ upisanog i redni broj među obrascima istog ključa, jer isti
// ključ imaju i dva obrasca iste adrese. Čita se jednom, pri otvaranju: slanje
// poslije mijenja adresu obrasca (oznaciSlanje), a time i ključ.
function kljuceviNeposlanih() {
  const koliko = {};
  return Array.from(document.querySelectorAll("form[data-zadrzi-upisano]")).map((g) => {
    const k = kljucUpisanog(g);
    koliko[k] = (koliko[k] || 0) + 1;
    return [g, NEPOSLANO + k + "#" + koliko[k]];
  });
}

function procitajNeposlano(k) { return spremisteUpisanog((s) => JSON.parse(s.getItem(k))); }

// zapamtiNeposlano pri slanju obrasca f zapamti što je osoba upisala u ostale
// obrasce stranice (parovi iz kljuceviNeposlanih), a netaknute i sam f zaboravi.
// Zove se prije nego što se zapamti novo slanje: obrazac u koji je vratiPoslano
// vratio već poslano, a osoba ga nije mijenjala, nije neposlan. Nije ni drugi
// primjerak obrasca f (uski i široki zaslon) u kojem još stoji vraćeno. Pismo se
// ne pamti, jer primatelje osoba bira pred samo slanje.
function zapamtiNeposlano(parovi, f, osoba) {
  const poslano = (window.history.state || {}).poslano;
  const vecPoslan = (k) => Boolean(poslano && !poslano.mijenjano && k.startsWith(NEPOSLANO + poslano.kljuc + "#"));
  const svoj = parovi.find(([g]) => g === f)[1].slice(NEPOSLANO.length).replace(/#\d+$/, "");
  const vraceno = spremisteUpisanog((s) => JSON.parse(s.getItem(svoj)));
  const primjerak = (g, k) => Boolean(vraceno) && k.startsWith(NEPOSLANO + svoj + "#") && vidljivaUpisana(g, vraceno).every((x) => istaVrijednost(x.p[x.vrijednost], vraceno.polja[x.ime]));
  parovi.forEach(([g, k]) => {
    const upisano = g === f || vecPoslan(k) || primjerak(g, k) || g.hasAttribute("data-slanje-poste") ? null : neposlanoIz(g, procitajNeposlano(k));
    spremisteUpisanog((s) => (upisano ? s.setItem(k, JSON.stringify({ osoba, ...upisano })) : s.removeItem(k)));
  });
}

// neposlanoIz su polja koja je osoba promijenila i ono što je u njima pisalo
// prije toga; null kad takvih nema. Izbor i redci istog imena čine cjelinu.
// Upisano koje još čeka prepisivanje (vratiUObrazac) ostaje iz ranijeg zapisa.
// Lozinka i datoteka se ne pamte (poljaZaPamcenje).
function neposlanoIz(f, ranije) {
  const polja = {}, prije = {}, vidljiva = poljaZaPamcenje(f).filter((x) => x.p.type !== "hidden");
  const mijenjana = new Set(vidljiva.filter((x) => !istaVrijednost(x.p[x.vrijednost], saStranice(x))).map((x) => x.p.name));
  const cekaju = ranije ? spremljenoDrugo(f, ranije) : new Set();
  vidljiva.forEach((x) => {
    if (mijenjana.has(x.p.name)) [polja[x.ime], prije[x.ime]] = [x.p[x.vrijednost], saStranice(x)];
    else if (cekaju.has(x.p.name) && x.ime in ranije.polja) [polja[x.ime], prije[x.ime]] = [ranije.polja[x.ime], ranije.prije[x.ime]];
  });
  return Object.keys(polja).length ? { polja, prije } : null;
}

// spremljenoDrugo su imena polja u kojima više ne piše ono što je pisalo kad je
// osoba počela pisati: u međuvremenu je spremljeno nešto drugo
function spremljenoDrugo(f, neposlano) {
  return new Set(vidljivaUpisana(f, neposlano).filter((x) => !istaVrijednost(saStranice(x), neposlano.prije[x.ime])).map((x) => x.p.name));
}

// vratiNeposlano vrati u obrasce stranice ono što je u njima upisano, a nije
// poslano. Ostaje dok se obrazac ne pošalje ili osoba ne otvori stranicu s
// drugim obrascima; tuđe se briše, a stranica bez obrazaca (npr. prijava) ga ne dira.
function vratiNeposlano(parovi, osoba) {
  const naStranici = new Set(parovi.map(([, k]) => k));
  parovi.forEach(([g, k]) => {
    const neposlano = procitajNeposlano(k);
    if (neposlano && neposlano.osoba === osoba) vratiUObrazac(g, neposlano, () => spremisteUpisanog((s) => s.removeItem(k)));
  });
  (spremisteUpisanog((s) => Object.keys(s).filter((k) => k.startsWith(NEPOSLANO))) || []).forEach((k) => {
    const neposlano = procitajNeposlano(k);
    if (!neposlano || osoba && neposlano.osoba !== osoba || parovi.length && !naStranici.has(k)) spremisteUpisanog((s) => s.removeItem(k));
  });
}

// vratiUObrazac vrati neposlano samo u polja u kojima piše isto što i kad je
// osoba počela pisati. Gdje je u međuvremenu spremljeno drugo, npr. novi
// vodostaj u tekstu akta, ostaje spremljeno, a upisano se pokaže na vrhu.
function vratiUObrazac(f, neposlano, zaboravi) {
  const polja = {}, ostalo = [], drugo = spremljenoDrugo(f, neposlano);
  vidljivaUpisana(f, neposlano).forEach((x) => {
    const upisano = neposlano.polja[x.ime];
    if (!drugo.has(x.p.name)) polja[x.ime] = upisano;
    else if (typeof upisano === "string" && upisano.trim() && ![saStranice(x), neposlano.prije[x.ime]].some((v) => istaVrijednost(v, upisano))) ostalo.push((natpisPolja(x.p) ? natpisPolja(x.p) + ": " : "") + upisano.trim());
  });
  if (Object.keys(polja).length) vratiUpisano(f, { polja });
  if (!ostalo.length) return;
  const poruka = porukaNaVrhu("U međuvremenu je u obrascu spremljeno nešto drugo, pa dio upisanog nije vraćen. Prepiši što ti treba. ",
    sklopljenTekst("Pokaži upisano", ostalo.join("\n")), gumbOdbaci(() => { zaboravi(); poruka.remove(); }));
}

function initZadrziUpisano() {
  const upit = new URLSearchParams(window.location.search);
  // djelomicno: akt je dijelu primatelja već poslan, pa se isti izbor ne nudi ponovno
  const greska = upit.has("error") && !upit.has("djelomicno");
  const osoba = document.body.dataset.osoba || "";
  const procitaj = (kljuc) => spremisteUpisanog((s) => JSON.parse(s.getItem(kljuc)));
  const makni = (kljuc) => spremisteUpisanog((s) => s.removeItem(kljuc));
  const receno = new Set();
  const neposlani = kljuceviNeposlanih();
  const zadrzi = {}; // vraćeno ostaje sačuvano dok se obrazac ne spremi: mobitel zna stranicu učitati ponovno
  document.querySelectorAll("form[data-zadrzi-upisano]").forEach((f) => {
    pratiProgramskiDatum(f);
    const kljuc = kljucUpisanog(f), upisano = procitaj(kljuc), ceka = bezOdgovora(upisano, kljuc);
    if (upisano && upisano.osoba === osoba && (upisano.istekla ? upisano.nejasno : ceka) && istoKaoNaStranici(f, upisano)) {
      javiIstoKaoNaStranici(upisano);
      makni(kljuc);
    } else if (upisano && (greska || upisano.proba && upit.has("vrati") || upisano.istekla || upisano.bezObrasca || ceka) && upisano.osoba === osoba) {
      vratiUpisano(f, upisano);
      // isti obrazac zna na stranici stajati dvaput, za uski i široki zaslon
      if (!zadrzi[kljuc]) javiVraceno(f, upisano, receno, () => odbaciVraceno(Object.keys(zadrzi), f.getAttribute("data-prazan")));
      zadrzi[kljuc] = true;
    } else vratiPoslano(f, kljuc, osoba, upisano);
    f.addEventListener("submit", (e) => {
      // slanje koje je stranica zaustavila ne pamti se: skrivena polja tada nose stare retke. Isto vrijedi
      // za drugi pritisak dok prvo slanje traje (odziv.js): odgovor će stići na oznaku prvoga.
      if (e.defaultPrevented || f.dataset.odzivSalje) return;
      f.dataset.saljePoslano = "1";
      zapamtiNeposlano(neposlani, f, osoba);
      const slanje = novaOznakaSlanja();
      zapamtiPoslano(f, kljuc, osoba, slanje);
      if (zapamtiUpisano(f, kljuc, osoba, Boolean(e.submitter && e.submitter.name === "proba"), slanje)) oznaciSlanje(f, e.submitter, slanje);
    });
    // Natrag zna vratiti stranicu iz predmemorije, s tekstom, ali bez ovih provjera
    window.addEventListener("pageshow", (e) => {
      delete f.dataset.saljePoslano;
      const poslano = e.persisted && procitaj(kljuc);
      if (poslano && (bezOdgovora(poslano, kljuc) || poslano.istekla)) porukaObrasca(f, nijePotvrdeno(poslano) + "Provjeri ga i pokušaj ponovno.");
      else if (e.persisted) vratiPoslano(f, kljuc, osoba, poslano);
    });
  });
  vratiNeposlano(neposlani, osoba);
  // što je ostalo pripada drugom obrascu: spremljen je, pa se zaboravlja, osim
  // onoga kojem je prijava istekla prije spremanja (prijava.js) i onoga na čije
  // slanje program nije odgovorio
  const ostalo = spremisteUpisanog((s) => Object.keys(s).filter((k) => k.startsWith(UPISANO))) || [];
  ostalo.filter((kljuc) => !zadrzi[kljuc]).forEach((kljuc) => {
    const upisano = procitaj(kljuc), ceka = bezOdgovora(upisano, kljuc);
    const uzPoruku = upit.has("nesacuvano") && !(upisano && upisano.istekla) && !ceka;
    if (!upisano || upisano.osoba !== osoba) makni(kljuc);
    else if (uzPoruku || upisano.bezObrasca) {
      upisano.bezObrasca = true;
      spremisteUpisanog((s) => s.setItem(kljuc, JSON.stringify(upisano)));
      javiBezObrasca(upisano, uzPoruku, () => makni(kljuc));
    } else if (upisano.istekla || ceka) javiSacuvano(upisano, kljuc, () => makni(kljuc));
    else makni(kljuc);
  });
}

// Na „Natrag” preglednik sam vrati ranije upisani tekst u svježe otvoren
// dnevni list, a polje napisano, po kojem se vidi je li na listu u međuvremenu
// spremljen drugi tekst, ostane novo. Tada se isprazni, pa program taj drugi
// tekst pokaže umjesto da ga prepiše. Gleda se jednom, prije prvog dodira ili
// tipke: dok se učitavaju karta i slike, osoba već može pisati, a to nije
// vraćeni tekst.
function initTekstIzPreglednika() {
  document.querySelectorAll("form.vodocuvar-obrazac").forEach((f) => {
    const napisano = Array.from(f.elements).find((p) => p.name === "napisano");
    if (!napisano || f.dataset.vraceno || f.dataset.pregledan) return;
    f.dataset.pregledan = "1";
    const polja = Array.from(f.elements).filter((p) => p.type === "text" || p.type === "textarea");
    if (polja.some((p) => p.value.trim() !== p.defaultValue.trim())) napisano.value = "";
  });
}
window.addEventListener("load", initTekstIzPreglednika);
["pointerdown", "keydown"].forEach((v) => window.addEventListener(v, initTekstIzPreglednika, { capture: true, once: true }));

// Obrazac zaduženja pokazuje samo polja dosega koja odabrana uloga traži
// (Odluke (16. 11. 2026.), Djelatnici 6): uloga sektora sektor, uloga
// područja i područje, uloga dionice i dionice, a uloga cijele organizacije
// ništa. Skrivena polja se ne šalju, pa doseg izvodi program iz uloge.
const DOSEG_POLJA = { ALL: [], SECTOR: ["sektor"], AREA: ["sektor", "podrucje"], SECTION: ["sektor", "podrucje", "dionice"] };
function initDosegPoUlozi() {
  document.querySelectorAll("form").forEach((f) => {
    const uloga = f.querySelector("select[name=role]");
    const polja = f.querySelectorAll("[data-doseg-polje]");
    if (!uloga || !polja.length) return;
    const primijeni = () => {
      const o = uloga.selectedOptions[0];
      const vidi = (o && DOSEG_POLJA[o.dataset.doseg]) || [];
      polja.forEach((p) => {
        const da = vidi.includes(p.dataset.dosegPolje);
        p.hidden = !da;
        p.querySelectorAll("input, select").forEach((e) => { e.disabled = !da; });
      });
    };
    uloga.addEventListener("change", primijeni);
    primijeni();
  });
}

// koliko stranica u pozadini još drži vezu za događaje: dovoljno da je kratak
// odlazak na drugu karticu ni odlazak sa stranice ne prekinu
const VEZA_U_POZADINI_MS = 2000;

// Događaji s poslužitelja (promjene djelatnika i zaduženja). Vezu drži samo
// kartica koja se gleda: preglednik bez https-a dopušta šest veza prema istom
// računalu, pa bi ih kartice u pozadini zauzele i sljedeća se ne bi učitala.
function initSSE() {
  let tok = null, zadnje = null, cekaZatvaranje = 0;
  const zatvori = () => {
    if (tok) tok.close();
    tok = null;
  };
  const otvori = () => {
    clearTimeout(cekaZatvaranje);
    if (tok) return;
    tok = new EventSource("/api/events");
    // prva poruka kaže koliko je promjena dosad bilo: kad ih je više nego
    // prije odlaska u pozadinu, stranica je neku propustila
    tok.addEventListener("connected", (e) => {
      const stanje = JSON.parse(e.data), prije = zadnje;
      zadnje = stanje;
      if (prije && prije.pokretanje === stanje.pokretanje && prije.broj !== stanje.broj) osvjeziAkoSmije("Podaci djelatnika u međuvremenu su promijenjeni");
      if (document.hidden) zatvori(); // stranica otvorena u pozadini
    });
    // promjene djelatnika i zaduženja osvježe stranicu, osim kad bi to
    // izbrisalo nešto: upisano u obrazac ili kodove koji se vide samo jednom
    [
      ["users_updated", "Ažurirani podaci djelatnika"],
      ["user_deleted", "Profil djelatnika obrisan"],
      ["duty_added", "Dodijeljeno novo zaduženje"],
      ["duty_revoked", "Opozvano zaduženje"],
    ].forEach(([vrsta, zadano]) => {
      tok.addEventListener(vrsta, (e) => {
        const data = JSON.parse(e.data);
        if (zadnje) zadnje.broj = data.broj;
        osvjeziAkoSmije(data.message || zadano);
      });
    });
  };
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) cekaZatvaranje = setTimeout(zatvori, VEZA_U_POZADINI_MS);
    else otvori();
  });
  otvori();
}

// Je li čovjek nešto upisao u obrazac na ovoj stranici: tada se stranica
// sama ne osvježava, jer bi upisano nestalo
let upisanoUObrazac = false;
["input", "change"].forEach((vrsta) => {
  document.addEventListener(vrsta, (e) => {
    if (e.target instanceof Element && e.target.closest("form")) upisanoUObrazac = true;
  }, true);
});

// osvjeziAkoSmije javi promjenu i osvježi stranicu nakon 1,2 s, osim kad je
// nešto upisano ili su na stranici rezervni kodovi koji se vide samo jednom
function osvjeziAkoSmije(poruka) {
  if (upisanoUObrazac || document.getElementById("rezervni-kodovi")) {
    showToast(poruka + ". Stranica se nije osvježila da ne izgubiš upisano; osvježi je kad završiš.");
    return;
  }
  showToast(poruka);
  setTimeout(() => {
    window.location.reload();
  }, 1200);
}

// Domaćin plutajućih obavijesti: element preko cijelog zaslona dok je aktivan,
// inače tijelo stranice, jer preglednik u punom zaslonu prikazuje samo njega.
function domacinObavijesti() {
  return document.fullscreenElement || document.webkitFullscreenElement || document.body;
}

// Premješta okvir plutajućih obavijesti u trenutnog domaćina kako poruke ne bi
// ostale skrivene iza elementa preko cijelog zaslona.
function smjestiToastOkvir(container) {
  const cilj = domacinObavijesti();
  if (container && cilj && container.parentNode !== cilj) {
    cilj.appendChild(container);
  }
}

// Prikaz plutajuće toast obavijesti
function showToast(msg) {
  let container = document.getElementById("toast-container");
  if (!container) {
    container = document.createElement("div");
    container.id = "toast-container";
    container.className = "toast-container";
  }
  smjestiToastOkvir(container);

  const toast = document.createElement("div");
  toast.className = "toast";
  toast.textContent = msg;
  container.appendChild(toast);

  setTimeout(() => {
    toast.remove();
  }, 4000);
}

["fullscreenchange", "webkitfullscreenchange"].forEach((vrsta) => {
  document.addEventListener(vrsta, () => {
    smjestiToastOkvir(document.getElementById("toast-container"));
  });
});

// Otvaranje i zatvaranje modala
function openModal(id) {
  const modal = document.getElementById(id);
  if (modal) {
    modal.classList.add("active");
  }
}

function closeModal(id) {
  const modal = document.getElementById(id);
  if (modal) {
    modal.classList.remove("active");
  }
}

// Otvaranje modala za uređivanje korisnika
function openEditUserModal(user) {
  const isMe = window.currentUserId === user.id;
  const canAdminUsers = window.isGlobalAdmin || (window.adminSectorsCount > 0) || (window.adminAreasCount > 0);

  document.getElementById("edit-user-id").value = user.id;

  const usernameInput = document.getElementById("edit-user-username");
  if (usernameInput) {
    usernameInput.value = user.username;
    usernameInput.readOnly = isMe && !window.isGlobalAdmin;
  }

  document.getElementById("edit-user-fullname").value = user.full_name;
  document.getElementById("edit-user-title").value = user.title || "";

  const orgTypeSelect = document.getElementById("edit-user-org-type");
  if (orgTypeSelect) {
    orgTypeSelect.value = user.org_type;
    orgTypeSelect.disabled = isMe && !canAdminUsers;
  }

  const orgNameInput = document.getElementById("edit-user-org-name");
  if (orgNameInput) {
    orgNameInput.value = user.org_name || "";
    orgNameInput.readOnly = isMe && !canAdminUsers;
  }

  document.getElementById("edit-user-phone").value = user.phone || "";
  document.getElementById("edit-user-mobile").value = user.mobile_phone || "";
  document.getElementById("edit-user-short").value = user.short_phone || "";
  document.getElementById("edit-user-email").value = user.email || "";

  const adminCheckbox = document.getElementById("edit-user-admin");
  if (adminCheckbox) {
    adminCheckbox.checked = !!user.is_global_admin;
  }

  const activeCheckbox = document.getElementById("edit-user-active");
  const activeLabel = document.getElementById("edit-user-active-label");
  if (activeCheckbox) {
    activeCheckbox.checked = !!user.is_active;
    if (activeLabel) {
      activeLabel.style.display = (isMe && !window.isGlobalAdmin) ? "none" : "flex";
    }
  }

  const deleteBtn = document.getElementById("edit-user-delete-btn");
  if (deleteBtn) {
    deleteBtn.style.display = (isMe || !canAdminUsers) ? "none" : "inline-block";
  }

  const modalTitle = document.querySelector("#modal-edit-user .modal-title");
  if (modalTitle) {
    modalTitle.textContent = isMe ? "👤 Profil" : "✏️ Uređivanje profila djelatnika";
  }

  const hintEl = document.getElementById("edit-user-hint");
  if (hintEl) {
    if (isMe) {
      hintEl.textContent = "Ovdje možeš urediti svoje kontakt podatke (mobitel, fiksni telefon, lokal, e-mail) i titulu. Službena zaduženja i funkcije dodjeljuje rukovoditelj.";
    } else {
      hintEl.textContent = "";
    }
  }

  openModal("modal-edit-user");
}

// Otvaranje uređenja vlastitog profila (sa početne ili bilo koje stranice)
function openEditMyProfile() {
  const myModal = document.getElementById("modal-my-profile");
  if (myModal) {
    myModal.style.display = "flex";
    return;
  }
  if (typeof openEditUserModal === "function" && window.currentUserObj) {
    openEditUserModal(window.currentUserObj);
  }
}

function closeMyProfileModal() {
  const myModal = document.getElementById("modal-my-profile");
  if (myModal) myModal.style.display = "none";
}

// Otvaranje modala za dodavanje nove funkcije / zaduženja dionica / ispomoći
function openAddDutyModal(userID, userName) {
  document.getElementById("duty-user-id").value = userID;
  document.getElementById("duty-user-name").textContent = userName;
  openModal("modal-add-duty");
}

// Dinamičko punjenje branjenih područja ovisno o odabranom sektoru
function initSectorAreaChangers() {
  const setupChanger = (sectorSelectId, areaSelectId) => {
    const secSelect = document.getElementById(sectorSelectId);
    if (!secSelect) return;

    secSelect.addEventListener("change", () => {
      loadAreasForSelect(sectorSelectId, areaSelectId);
    });
  };

  setupChanger("filter-sector", "filter-area");
  setupChanger("new-duty-sector", "new-duty-area");
  setupChanger("duty-sector", "duty-area");
}

function loadAreasForSelect(sectorSelectId, areaSelectId, preselectedAreaId) {
  const secSelect = document.getElementById(sectorSelectId);
  const areaSelect = document.getElementById(areaSelectId);
  if (!secSelect || !areaSelect) return;

  const sectorID = secSelect.value;
  areaSelect.innerHTML = '<option value="">-- Sva branjena područja --</option>';

  if (!sectorID) return;

  fetch(`/api/areas?sector=${sectorID}`)
    .then((res) => res.json())
    .then((areas) => {
      areas.forEach((a) => {
        const opt = document.createElement("option");
        opt.value = a.id;
        opt.textContent = `${a.id}: ${a.name} (${a.subcenter})`;
        if (preselectedAreaId && preselectedAreaId === a.id) {
          opt.selected = true;
        }
        areaSelect.appendChild(opt);
      });
    })
    .catch(() => showToast("Branjena područja nisu učitana. Provjeri vezu i promijeni sektor ponovno."));
}

// Potvrda brisanja korisničkog profila
function confirmDeleteUser(userID, userName) {
  const idInput = document.getElementById("delete-user-id");
  const nameSpan = document.getElementById("delete-user-name");
  if (idInput && nameSpan) {
    idInput.value = userID;
    nameSpan.textContent = userName;
    openModal("modal-delete-user");
  }
}

function triggerDeleteFromModal() {
  const userID = document.getElementById("edit-user-id").value;
  const userName = document.getElementById("edit-user-fullname").value;
  closeModal("modal-edit-user");
  confirmDeleteUser(userID, userName);
}

// Brza pretraga djelatnika na klijentskoj strani u stvarnom vremenu
function initLiveSearch() {
  const searchInput = document.getElementById("filter-search");
  if (!searchInput) return;

  const rows = document.querySelectorAll(".data-table tbody tr");
  const cards = document.querySelectorAll(".user-card");

  searchInput.addEventListener("input", () => {
    const q = searchInput.value.toLowerCase().trim();
    if (!q) {
      rows.forEach((r) => (r.style.display = ""));
      cards.forEach((c) => (c.style.display = ""));
      return;
    }

    rows.forEach((r) => {
      const text = r.textContent.toLowerCase();
      r.style.display = text.includes(q) ? "" : "none";
    });

    cards.forEach((c) => {
      const text = c.textContent.toLowerCase();
      c.style.display = text.includes(q) ? "" : "none";
    });
  });
}

// Upravljanje modalom za promjenu lozinke
function openChangePasswordModal() {
  const modal = document.getElementById("modal-change-password");
  if (modal) {
    modal.style.display = "flex";
    const curPw = document.getElementById("current_password");
    if (curPw) curPw.focus();
  }
}

function closeChangePasswordModal() {
  const modal = document.getElementById("modal-change-password");
  if (modal) modal.style.display = "none";
}

// Markdown renderer za responzivni prikaz teksta s oblikovanjem (bold, italic, liste, naslovi, odlomci)
function renderMarkdown(md) {
  if (!md) return '';
  let text = String(md).replace(/\u0000/g, '').trim();

  // Znakovi HTML-a postaju tekst, i navodnici, da adresa poveznice ne može
  // izaći iz atributa
  text = text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');

  const formatInline = (s) => s
    // Podebljani tekst (**tekst** ili __tekst__)
    .replace(/\*\*(.*?)\*\*/g, '<strong>$1</strong>')
    .replace(/(^|[^\p{L}\p{N}_])__([^_\n]+?)__(?![\p{L}\p{N}_])/gu, '$1<strong>$2</strong>')
    // Kurziv (*tekst* ili _tekst_)
    .replace(/\*([^\*\n]+)\*/g, '<em>$1</em>')
    .replace(/(^|[^\p{L}\p{N}_])_([^_\n]+)_(?![\p{L}\p{N}_])/gu, '$1<em>$2</em>')
    // Kôd (`kôd`)
    .replace(/`([^`\n]+)`/g, '<code class="md-code">$1</code>');

  // Naslovi (# do ######), iste razine kao na poslužitelju
  text = text.replace(/^(#{1,6}) (.*)$/gm, function (_, oznake, naslov) {
    return '<h' + oznake.length + '>' + naslov + '</h' + oznake.length + '>';
  });

  // Poveznice ([tekst](url)) obrađuju se prije podebljanog, kurziva i kôda
  // da podvlake i zvjezdice u adresi ne postanu oblikovanje. Dopuštene su
  // samo http, https, mailto, tel, mjesto na stranici i staza na ovom
  // poslužitelju, bez razmaka, prijeloma retka, navodnika i znakova kôda.
  const poveznice = [];
  text = text.replace(/\[([^\]]+)\]\(([^)]+)\)/g, function (cijelo, natpis, adresa) {
    if (!/^(https?:\/\/|mailto:|tel:|#|\/(?![\/\\]))[^\s<>`]*$/i.test(adresa)) return cijelo;
    if (/&quot;|&#39;/.test(adresa)) return cijelo;
    const i = poveznice.length;
    poveznice.push('<a href="' + adresa + '" target="_blank" rel="noopener" class="md-link">' + formatInline(natpis) + '</a>');
    return '\u0000L' + i + '\u0000';
  });

  text = formatInline(text);
  text = text.replace(/\u0000L(\d+)\u0000/g, function (_, i) {
    return poveznice[Number(i)];
  });

  // Višelinijsko parsiranje popisa s grafičkim oznakama (- ili *)
  const lines = text.split('\n');
  let inList = false;
  const output = [];

  for (let i = 0; i < lines.length; i++) {
    const rawLine = lines[i];
    const trimmed = rawLine.trim();

    // Provjeri je li stavka popisa: počinje s '- ' ili '* '
    const listMatch = rawLine.match(/^(\s*)[-*]\s+(.*)$/);
    if (listMatch) {
      if (!inList) {
        output.push('<ul class="md-list">');
        inList = true;
      }
      output.push(`<li>${listMatch[2]}</li>`);
    } else {
      if (inList) {
        output.push('</ul>');
        inList = false;
      }
      if (trimmed === '') {
        output.push('<div class="md-spacer"></div>');
      } else if (!trimmed.startsWith('<h')) {
        output.push(`<div class="md-p">${trimmed}</div>`);
      } else {
        output.push(trimmed);
      }
    }
  }
  if (inList) {
    output.push('</ul>');
  }

  return output.join('');
}



// Pokazivač na grafu niza: pri prelasku mišem traži najbližu točku po
// vodoravnoj osi i pokazuje njezinu vrijednost i vrijeme. Same točke nisu
// nacrtane — sedamsto kružića bilo bi teška slika i nečitljiva crta — nego
// stoje u data-tocke i skripta crta samo onu nad kojom je miš.
(function () {
  var slusaScroll = false;

  function sakrijSvePokazivace() {
    document.querySelectorAll('.graf-niza .pokazivac:not([hidden]), .graf-niza .graf-oblacic:not([hidden])').forEach(function (el) {
      el.setAttribute('hidden', '');
    });
  }

  // Najbliža točka niza, poredanog po vodoravnoj osi.
  function najbliza(niz, x) {
    var lo = 0, hi = niz.length - 1;
    while (lo < hi) {
      var sr = (lo + hi) >> 1;
      if (niz[sr][0] < x) lo = sr + 1; else hi = sr;
    }
    if (lo > 0 && Math.abs(niz[lo - 1][0] - x) < Math.abs(niz[lo][0] - x)) lo--;
    return niz[lo];
  }

  function postavi(box) {
    if (box.dataset.pokazivacPostavljen) return;
    var svg = box.querySelector('svg');
    var oblacic = box.querySelector('.graf-oblacic');
    var pokazivac = box.querySelector('.pokazivac');
    if (!svg || !oblacic || !pokazivac) return;
    box.dataset.pokazivacPostavljen = '1';

    var mjereno;
    try { mjereno = JSON.parse(box.dataset.tocke || '[]'); } catch (e) { return; }
    if (!mjereno.length) return;

    var vodilja = pokazivac.querySelector('.vodilja');
    var biljeg = pokazivac.querySelector('.biljeg');
    var vb = svg.viewBox.baseVal;

    function pomak(ev) {
      var r = svg.getBoundingClientRect();
      if (!r.width) return;
      var x = (ev.clientX - r.left) / r.width * vb.width;
      var t = najbliza(mjereno, x);
      pokazivac.removeAttribute('hidden');
      vodilja.setAttribute('x1', t[0]);
      vodilja.setAttribute('x2', t[0]);
      biljeg.setAttribute('cx', t[0]);
      biljeg.setAttribute('cy', t[1]);

      oblacic.hidden = false;
      // Ura ide pod datum: na satnom nizu sam datum ne kaže koje se od dvadeset
      // četiri očitanja gleda.
      oblacic.innerHTML = '<strong>' + t[3] + '</strong><span>' + t[2] + '</span>' +
        (t[4] ? '<span class="ura">' + t[4] + '</span>' : '');
      // oblačić prati miša, ali ne izlazi iz okvira
      var lijevo = (t[0] / vb.width) * r.width;
      var sirina = oblacic.offsetWidth || 120;
      lijevo = Math.min(Math.max(lijevo - sirina / 2, 4), r.width - sirina - 4);
      oblacic.style.left = lijevo + 'px';
      oblacic.style.top = ((t[1] / vb.height) * r.height - oblacic.offsetHeight - 10) + 'px';
    }

    function sakrij() {
      pokazivac.setAttribute('hidden', '');
      oblacic.hidden = true;
    }

    svg.addEventListener('mousemove', pomak);
    svg.addEventListener('mouseleave', sakrij);
    // Na dodiru nema odlaska miša: jedan dodir postavi pokazivač i on ostane
    // stajati dok se stranica ne osvježi. Zato se sklanja i na kraj dodira.
    svg.addEventListener('touchend', sakrij);
    svg.addEventListener('touchcancel', sakrij);
    if (!slusaScroll) {
      slusaScroll = true;
      window.addEventListener('scroll', sakrijSvePokazivace, { passive: true });
    }
    svg.addEventListener('touchmove', function (ev) {
      if (ev.touches.length) pomak(ev.touches[0]);
    }, { passive: true });
  }

  // Graf s prognozom umjesto oblačića ima redak ispod sebe: odabrani sat i
  // vrijednost svake prognoze. Miš odabire sat dok je nad grafom, a klik, dodir
  // ili povlačenje prstom ga zadrži. Tipkovnicom se do grafa dođe tipkom Tab, a
  // strelice lijevo i desno zadrže susjedni sat. Isti sat odabran još jednom ili
  // tipka Esc vraća sljedećih 7 h, kako ih je ispisao poslužitelj. Široki i uski
  // oblik pokazuju isti sat i iste crte.
  var DANI = ['nedjelja', 'ponedjeljak', 'utorak', 'srijeda', 'četvrtak', 'petak', 'subota'];

  function minute(sat) { return +sat.slice(0, 2) * 60 + +sat.slice(3); }

  function satZaRedak(sat) { return sat.slice(3) === '00' ? +sat.slice(0, 2) + ' h' : +sat.slice(0, 2) + sat.slice(2); }

  function danISat(dan, sat) {
    var d = dan.split('.');
    return DANI[new Date(+d[2], d[1] - 1, +d[0]).getDay()] + ' ' + +d[0] + '. ' + +d[1] + '. u ' + satZaRedak(sat);
  }

  // Vrijednost prognoze u odabranom satu i ono što uz nju piše sitno. Kad baš tog
  // sata nema, uzima se najbliži istog dana i piše koji je; naša ima svaki puni
  // sat, pa se od nje ne uzima ništa dalje od sata. Isto pravilo ima poslužitelj
  // (vrijednostiDana.u).
  function vrijednostU(poDanu, dan, sat, nasa) {
    var naj = null, razlika = nasa ? 60 : 24 * 60;
    ((poDanu || {})[dan] || []).forEach(function (v) {
      var d = Math.abs(minute(v[0]) - minute(sat));
      if (d < razlika) { naj = v; razlika = d; }
    });
    if (!naj) return ['nema', ''];
    if (razlika === 0) return [naj[1], naj[2]];
    return [naj[1], 'u ' + satZaRedak(naj[0]) + (naj[2] ? ', ' + naj[2] : '')];
  }

  function procitajGraf(box) {
    var svg = box.querySelector('svg');
    var ploha = (box.dataset.ploha || '0 1').split(' ').map(Number);
    return {
      svg: svg, vodilja: svg.querySelector('.odabrani-sat'), tocka: svg.querySelector('.odabrana-tocka'),
      od: ploha[0], sirina: ploha[1] - ploha[0],
      mjereno: JSON.parse(box.dataset.tocke || '[]'),
      prognoza: JSON.parse(box.dataset.prognoza || '[]').concat(JSON.parse(box.dataset.tude || '[]'))
        .sort(function (a, b) { return a[0] - b[0]; })
    };
  }

  // Dok ima izmjerenog, bira se izmjereno; prognoza samo u rupi i iza zadnjeg
  // očitanja.
  function tockaNa(g, x) {
    var m = najbliza(g.mjereno, x);
    var p = najbliza(g.prognoza, x);
    if (!m) return p;
    return p && !p[6] && Math.abs(p[0] - x) < Math.abs(m[0] - x) ? p : m;
  }

  function oznaciSat(g, x) {
    var t = tockaNa(g, x);
    g.vodilja.setAttribute('x1', t[0]);
    g.vodilja.setAttribute('x2', t[0]);
    g.tocka.setAttribute('cx', t[0]);
    g.tocka.setAttribute('cy', t[1]);
    g.tocka.classList.toggle('izmjerena', t[5] !== 1);
    // sat koji ima samo tuđa prognoza nema našu točku
    if (t[3]) g.tocka.removeAttribute('hidden'); else g.tocka.setAttribute('hidden', '');
    return t;
  }

  // Mjesto susjednog sata, lijevo (smjer -1) ili desno (1) od označenog; null na
  // kraju grafa. Sat prognoze koji ima izmjereno ne bira se, kao ni u tockaNa.
  function susjedniSat(g, smjer) {
    var sad = +g.vodilja.getAttribute('x1'), naj = null;
    g.mjereno.concat(g.prognoza.filter(function (p) { return !p[6]; })).forEach(function (t) {
      var korak = (t[0] - sad) * smjer;
      if (korak > 0 && (naj === null || korak < (naj - sad) * smjer)) naj = t[0];
    });
    return naj;
  }

  // Oznake kako ih je nacrtao poslužitelj. Vraćaju se doslovno: u početnom satu
  // ne mora biti nijedne točke, pa bi oznaciSat crtu odveo na neki drugi sat, a
  // ispod grafa bi i dalje pisao početni.
  function procitajOznake(g) {
    var tocka = {};
    ['cx', 'cy', 'hidden'].forEach(function (a) { tocka[a] = g.tocka.getAttribute(a); });
    return { x: g.vodilja.getAttribute('x1'), tocka: tocka, izmjerena: g.tocka.classList.contains('izmjerena') };
  }

  function vratiOznake(g, o) {
    g.vodilja.setAttribute('x1', o.x);
    g.vodilja.setAttribute('x2', o.x);
    Object.keys(o.tocka).forEach(function (a) {
      if (o.tocka[a] == null) g.tocka.removeAttribute(a); else g.tocka.setAttribute(a, o.tocka[a]);
    });
    g.tocka.classList.toggle('izmjerena', o.izmjerena);
  }

  function postaviOdabir(okvir) {
    var redak = okvir.querySelector('.graf-odabir');
    if (!redak || okvir.dataset.odabirPostavljen) return;
    var grafovi, vrijednosti;
    try {
      vrijednosti = JSON.parse(redak.dataset.vrijednosti || '{}');
      grafovi = Array.from(okvir.querySelectorAll('.graf-niza')).map(procitajGraf);
    } catch (e) { return; }
    okvir.dataset.odabirPostavljen = '1';

    var sat = redak.querySelector('[data-sat]');
    var izmjereno = redak.querySelector('[data-izmjereno]');
    var izmjerenoCm = izmjereno.querySelector('strong');
    var gumbi = Array.from(redak.querySelectorAll('.graf-prognoza')).map(function (g) {
      return { niz: g.dataset.niz, gumb: g, cm: g.querySelector('[data-cm]'), uz: g.querySelector('[data-uz]') };
    });

    function upisi(naslov, mjereno, prognoze) {
      sat.textContent = naslov;
      izmjerenoCm.textContent = mjereno;
      izmjereno.hidden = !mjereno;
      gumbi.forEach(function (g, i) {
        g.cm.textContent = prognoze[i][0];
        g.uz.textContent = prognoze[i][1];
      });
    }

    function pokazi(g, x) {
      var t = oznaciSat(g, x);
      var udio = (t[0] - g.od) / g.sirina;
      grafovi.forEach(function (d) { if (d !== g) oznaciSat(d, d.od + udio * d.sirina); });
      upisi(danISat(t[2], t[4]), t[5] === 1 ? '' : t[3], gumbi.map(function (b) {
        return vrijednostU(vrijednosti[b.niz], t[2], t[4], b.niz === 'nasa');
      }));
      return t[2] + t[4];
    }

    // Početno stanje pamti se kakvo je stiglo i vraća kad odabira nema.
    var pocetno = {
      sat: sat.textContent, izmjereno: izmjereno.hidden ? '' : izmjerenoCm.textContent,
      prognoze: gumbi.map(function (b) { return [b.cm.textContent, b.uz.textContent]; }),
      oznake: grafovi.map(procitajOznake)
    };
    var zadrzano = null;

    function vrati() {
      if (zadrzano) { pokazi(zadrzano.graf, zadrzano.x); return; }
      grafovi.forEach(function (g, i) { vratiOznake(g, pocetno.oznake[i]); });
      upisi(pocetno.sat, pocetno.izmjereno, pocetno.prognoze);
    }

    grafovi.forEach(function (g) {
      // dolje je mjesto na kojem prst dira graf, null dok ga ne dira; zadnji je
      // sat koji je pokazan dok je prst vukao
      var dolje = null, povuceno = false, zadnji = null;
      function odaberi(x) { return { graf: g, x: x, sat: pokazi(g, x) }; }
      function xOd(ev) {
        var r = g.svg.getBoundingClientRect();
        return r.width ? (ev.clientX - r.left) / r.width * g.svg.viewBox.baseVal.width : g.od;
      }
      g.svg.addEventListener('pointerdown', function (ev) { dolje = ev.clientX; povuceno = false; });
      g.svg.addEventListener('pointermove', function (ev) {
        if (ev.pointerType !== 'mouse' && dolje !== null && Math.abs(ev.clientX - dolje) > 8) povuceno = true;
        zadnji = odaberi(xOd(ev));
      });
      g.svg.addEventListener('pointerup', function (ev) {
        if (povuceno) zadrzano = odaberi(xOd(ev));
        dolje = null;
      });
      // Prst koji vuče i prijeđe rub zadrži zadnji sat, kao da je ondje dignut.
      // Miš koji ode s grafa ne zadrži ništa.
      g.svg.addEventListener('pointerleave', function () {
        if (povuceno && dolje !== null) zadrzano = zadnji;
        dolje = null;
        vrati();
      });
      g.svg.addEventListener('pointercancel', function () { dolje = null; vrati(); });
      g.svg.addEventListener('click', function (ev) {
        if (povuceno) return;
        var odabrano = odaberi(xOd(ev));
        zadrzano = zadrzano && zadrzano.sat === odabrano.sat ? null : odabrano;
        vrati();
      });
      g.svg.addEventListener('keydown', function (ev) {
        var smjer = { ArrowLeft: -1, ArrowRight: 1 }[ev.key];
        if (!smjer || ev.altKey || ev.ctrlKey || ev.metaKey || ev.shiftKey) return;
        ev.preventDefault();
        var x = susjedniSat(g, smjer);
        if (x !== null) zadrzano = odaberi(x);
      });
    });
    // Esc vrijedi ma gdje na stranici bio fokus, pa i poslije klika ili dodira.
    // Graf koji je zamijenjen novim (7 ili 30 dana) više ne sluša.
    document.addEventListener('keydown', function naEsc(ev) {
      if (!okvir.isConnected) document.removeEventListener('keydown', naEsc);
      else if (ev.key === 'Escape' && zadrzano) { zadrzano = null; vrati(); }
    });

    gumbi.forEach(function (b) {
      b.gumb.addEventListener('click', function () {
        var skrivena = b.gumb.getAttribute('aria-pressed') === 'true';
        b.gumb.setAttribute('aria-pressed', skrivena ? 'false' : 'true');
        okvir.classList.toggle('bez-' + b.niz, skrivena);
      });
    });
  }

  // Graf letve na stranici Prognoze: dohvaća se tek pri prvom otvaranju,
  // pamti se kad se sakrije, a 7/30 dana mijenja samo graf te kartice. Zapamćen
  // graf stariji od deset minuta pri otvaranju se dohvaća ponovno: na njemu piše
  // „sada”, a stranica zna stajati otvorena cijelo dežurstvo.
  var GRAF_VRIJEDI = 10 * 60 * 1000;

  function postaviGumbGrafa(gumb) {
    var url = gumb.dataset.grafUrl;
    var prostor = document.getElementById(gumb.getAttribute('aria-controls'));
    if (!url || !prostor) return;
    gumb.setAttribute('role', 'button');

    var stanje = 'prazno'; // prazno | ucitava | ucitano | greska
    var zahtjev = 0;
    var ucitanoU = 0;
    var pogled = '7';
    var priblizi = false;

    function oznaci(otvoren) {
      gumb.setAttribute('aria-expanded', otvoren ? 'true' : 'false');
      gumb.textContent = otvoren ? 'Sakrij graf' : 'Prikaži graf';
    }

    // oznaciIzdanje dodaje napomenu i gumb za osvježavanje stranice kad graf
    // pokazuje drugo izdanje od kartice (ili kad je izdanje obrisano).
    function oznaciIzdanje(izvadak) {
      var karticaIzdano = (gumb.dataset && gumb.dataset.izdanje || '').trim();
      if (!karticaIzdano || !izvadak || !izvadak.dataset) return;
      var grafIzdano = (izvadak.dataset.grafIzdano || '').trim();
      var bez = izvadak.dataset.grafBezPrognoze || '';
      var tekst = '';
      if (grafIzdano && grafIzdano !== karticaIzdano) {
        tekst = 'Graf pokazuje izdanje ' + grafIzdano + ', a kartica izdanje ' + karticaIzdano + '. ';
      } else if (!grafIzdano && bez === 'nema' && gumb.dataset.imaPrognozu === '1') {
        tekst = 'Na grafu nema prognoze (kartica pokazuje izdanje ' + karticaIzdano + '). ';
      }
      if (!tekst) return;
      var p = document.createElement('p');
      p.className = 'prog-graf-izdanje';
      p.setAttribute('role', 'status');
      var osvjezi = document.createElement('button');
      osvjezi.type = 'button';
      osvjezi.className = 'btn btn-link btn-sm prog-graf-osvjezi';
      osvjezi.textContent = 'Osvježi stranicu';
      osvjezi.addEventListener('click', function () {
        window.location.assign(window.location.pathname + window.location.search);
      });
      p.append(tekst, osvjezi);
      izvadak.prepend(p);
    }

    function ucitaj(noviPogled, novoPriblizi) {
      var moj = ++zahtjev;
      pogled = noviPogled || '7';
      priblizi = !!novoPriblizi;
      stanje = 'ucitava';
      prostor.hidden = false;
      prostor.innerHTML = '<p class="prog-graf-poruka" role="status">Učitavam graf…</p>';
      oznaci(true);
      var adresa = url + '?pogled=' + encodeURIComponent(pogled) + (priblizi ? '&priblizi=1' : '');
      fetch(adresa, { credentials: 'same-origin', cache: 'no-store' }).then(function (r) {
        if (!r.ok || r.redirected) throw new Error('status');
        return r.text();
      }).then(function (html) {
        if (moj !== zahtjev) return;
        if (/<html\b|<!doctype/i.test(html)) throw new Error('stranica');
        var doc = new DOMParser().parseFromString(html, 'text/html');
        var izvadak = doc.body && doc.body.querySelector('[data-graf-izvadak]');
        if (!izvadak) throw new Error('izvadak');
        var ubaceni = document.adoptNode(izvadak);
        oznaciIzdanje(ubaceni);
        prostor.replaceChildren(ubaceni);
        stanje = 'ucitano';
        ucitanoU = Date.now();
        prostor.querySelectorAll('.graf-niza').forEach(postavi);
        prostor.querySelectorAll('.graf-s-prognozom').forEach(postaviOdabir);
      }).catch(function () {
        if (moj !== zahtjev) return;
        stanje = 'greska';
        prostor.hidden = false;
        prostor.innerHTML = '<p class="prog-graf-poruka prog-graf-greska" role="alert">Graf se sada ne može učitati. Pokušaj ponovno.</p>';
        oznaci(false);
      });
    }

    function klik(ev) {
      if (ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
      ev.preventDefault();
      if (stanje === 'ucitano') {
        var otvori = prostor.hidden;
        if (otvori && Date.now() - ucitanoU > GRAF_VRIJEDI) {
          ucitaj(pogled, priblizi);
          return;
        }
        prostor.hidden = !otvori;
        oznaci(otvori);
        return;
      }
      if (stanje === 'ucitava') {
        zahtjev++;
        stanje = 'prazno';
        prostor.hidden = true;
        oznaci(false);
        return;
      }
      ucitaj(pogled, priblizi);
    }

    gumb.addEventListener('click', klik);
    gumb.addEventListener('keydown', function (ev) {
      if (ev.key === ' ') { klik(ev); }
    });
    prostor.addEventListener('click', function (ev) {
      var a = ev.target.closest('.letva-razdoblje a[data-pogled], .letva-razdoblje a[data-priblizi]');
      if (!a || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
      ev.preventDefault();
      if (a.dataset.priblizi !== undefined) {
        ucitaj(pogled, a.dataset.priblizi === '1');
        return;
      }
      var novi = a.dataset.pogled;
      if (!novi || (stanje === 'ucitano' && a.getAttribute('aria-pressed') === 'true')) return;
      ucitaj(novi, priblizi);
    });
  }

  document.addEventListener('DOMContentLoaded', function () {
    document.querySelectorAll('.graf-niza').forEach(postavi);
    document.querySelectorAll('.graf-s-prognozom').forEach(postaviOdabir);
    document.querySelectorAll('.prog-graf-gumb').forEach(postaviGumbGrafa);
  });
})();

// Pomoć je jedna stranica jer znak "?" sa svake stranice mora moći otvoriti
// točan odjeljak. Pretraga zato ne šalje ništa poslužitelju: nabraja mjesta
// (odlomke, stavke, pojmove) u kojima su sve tražene riječi, s rečenicom.
// Dijakritika se zanemaruje da
// "ocitanje" nađe "očitanje", što je važno na tipkovnicama bez hrvatskih slova.
(function () {
  'use strict';

  var stanjePomoci = {};

  function svedi(s) {
    return (s || '').toLocaleLowerCase('hr').normalize('NFD')
      .replace(/[̀-ͯ]/g, '').replace(/\s+/g, ' ').trim();
  }

  // svediSMapom svodi tekst kao svedi (bez sažimanja razmaka) i pamti za
  // svaki znak svedenog teksta njegovo mjesto u izvornom, da se pogodak
  // istakne u tekstu s kvačicama
  function svediSMapom(s) {
    var out = '', mapa = [];
    for (var i = 0; i < s.length; i++) {
      var z = s.charAt(i).toLocaleLowerCase('hr').normalize('NFD').replace(/[̀-ͯ]/g, '');
      for (var k = 0; k < z.length; k++) { out += z.charAt(k); mapa.push(i); }
    }
    return { tekst: out, mapa: mapa };
  }

  // mjestaPomoci su odlomci, stavke popisa i pojmovi svakog poglavlja, s
  // poglavljem, podnaslovom i najbližim sidrom na koje vodi pogodak
  function mjestaPomoci() {
    var mjesta = [];
    document.querySelectorAll('.detail-section[id]').forEach(function (o) {
      var h2 = o.querySelector('h2');
      var poglavlje = h2 ? h2.textContent.trim() : '';
      var podnaslov = '', h3 = '', sidro = o.id, sidroH3 = o.id;
      o.querySelectorAll('.pomoc-tekst h3, .pomoc-tekst h4, .pomoc-tekst p, .pomoc-tekst li, .pomoc-tekst dd').forEach(function (el) {
        if (el.tagName === 'H3') {
          h3 = podnaslov = el.textContent.trim();
          sidroH3 = sidro = el.id || o.id;
          return;
        }
        if (el.tagName === 'H4') {
          podnaslov = h3 ? h3 + ' — ' + el.textContent.trim() : el.textContent.trim();
          sidro = el.id || sidroH3;
          return;
        }
        if (el.querySelector('p, li')) { return; }
        var tekst = el.textContent.replace(/\s+/g, ' ').trim();
        if (!tekst) { return; }
        var s = el.closest('li[id]');
        mjesta.push({ el: el, poglavlje: poglavlje, podnaslov: podnaslov, sidro: s ? s.id : sidro, tekst: tekst, svedeno: svedi(tekst) });
      });
    });
    return mjesta;
  }

  // recenicaS je rečenica mjesta u kojoj je prva tražena riječ. Rečenica
  // završava točkom, uskličnikom ili upitnikom ispred velikog slova, pa
  // „npr. 1385 cm” i „(Dunav, Drava…)” ostaju u istoj rečenici.
  function recenicaS(tekst, rijeci) {
    var recenice = tekst.split(/(?<=[.!?])\s+(?=[A-ZČĆĐŠŽ„“])/);
    for (var i = 0; i < recenice.length; i++) {
      if (svedi(recenice[i]).indexOf(rijeci[0]) !== -1) { return recenice[i].trim(); }
    }
    return recenice[0].trim();
  }

  // istaknuto upisuje rečenicu u el, a tražene riječi podebljane
  function istaknuto(el, recenica, rijeci) {
    var m = svediSMapom(recenica), oznake = [];
    rijeci.forEach(function (r) {
      for (var i = m.tekst.indexOf(r); i !== -1; i = m.tekst.indexOf(r, i + r.length)) {
        oznake.push([m.mapa[i], m.mapa[i + r.length - 1] + 1]);
      }
    });
    oznake.sort(function (a, b) { return a[0] - b[0]; });
    var pos = 0;
    oznake.forEach(function (o) {
      if (o[0] < pos) { return; }
      el.appendChild(document.createTextNode(recenica.slice(pos, o[0])));
      var b = document.createElement('strong');
      b.textContent = recenica.slice(o[0], o[1]);
      el.appendChild(b);
      pos = o[1];
    });
    el.appendChild(document.createTextNode(recenica.slice(pos)));
  }

  var NAJVISE_POGODAKA = 30;

  function pripremiPomoc() {
    var unos = document.getElementById('pomoc-pretraga');
    if (!unos) { return; }
    var obrisi = document.getElementById('pomoc-pretraga-obrisi');
    var stanje = document.getElementById('pomoc-pretraga-stanje');
    var nema = document.getElementById('pomoc-nema-rezultata');
    var popis = document.getElementById('pomoc-rezultati');
    var mjesta = null;

    function pogodak(m, rijeci) {
      var a = document.createElement('a');
      a.className = 'pomoc-pogodak';
      a.href = '#' + m.sidro;
      var gdje = document.createElement('span');
      gdje.className = 'pomoc-pogodak-gdje';
      gdje.textContent = m.podnaslov ? m.poglavlje + ' › ' + m.podnaslov : m.poglavlje;
      var r = document.createElement('span');
      r.className = 'pomoc-pogodak-recenica';
      istaknuto(r, recenicaS(m.tekst, rijeci), rijeci);
      a.appendChild(gdje);
      a.appendChild(r);
      a.addEventListener('click', function () { stanjePomoci.cilj = m.el; unos.value = ''; filtriraj(); });
      return a;
    }

    function filtriraj() {
      var upit = svedi(unos.value);
      var rijeci = upit.split(' ').filter(Boolean);
      if (obrisi) { obrisi.hidden = !upit; }
      if (popis) { popis.textContent = ''; popis.hidden = !upit; }
      var broj = 0, poglavlja = {};
      if (rijeci.length) {
        mjesta = mjesta || mjestaPomoci();
        mjesta.forEach(function (m) {
          if (!rijeci.every(function (r) { return m.svedeno.indexOf(r) !== -1; })) { return; }
          broj++;
          poglavlja[m.poglavlje] = true;
          if (popis && broj <= NAJVISE_POGODAKA) { popis.appendChild(pogodak(m, rijeci)); }
        });
      }
      var uPoglavlja = Object.keys(poglavlja).length;
      if (popis && broj > NAJVISE_POGODAKA) {
        var jos = document.createElement('p');
        jos.className = 'pomoc-pogodak-jos';
        jos.textContent = 'I još ' + (broj - NAJVISE_POGODAKA) + ' ' + uzBroj(broj - NAJVISE_POGODAKA, 'mjesto', 'mjesta', 'mjesta') + '. Dodaj riječ da suziš pretragu.';
        popis.appendChild(jos);
      }
      if (popis && !broj) { popis.hidden = true; }
      if (nema) { nema.hidden = !upit || broj !== 0; }
      if (stanje) {
        stanje.textContent = !upit ? 'Pretražuje naslove i tekst cijele pomoći.'
          : broj ? 'Pronađeno na ' + broj + ' ' + uzBroj(broj, 'mjestu', 'mjesta', 'mjesta') + ' u ' + uPoglavlja + ' ' + uzBroj(uPoglavlja, 'poglavlju', 'poglavlja', 'poglavlja') + '.'
          : 'Nema rezultata.';
      }
      if (stanjePomoci.prikazi) { stanjePomoci.prikazi(false); }
    }

    unos.addEventListener('input', filtriraj);
    unos.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && unos.value) { unos.value = ''; filtriraj(); }
    });
    if (obrisi) {
      obrisi.addEventListener('click', function () { unos.value = ''; filtriraj(); unos.focus(); });
    }
  }

  // Propisi: polje „Naziv nove skupine” vrijedi samo uz izbor „Nova
  // skupina…”, pa je inače skriveno i ne šalje se (bez skripte poslužitelj
  // ionako uzima izabranu skupinu)
  function pripremiNovuSkupinu() {
    var izbor = document.getElementById('skupina');
    var polje = document.getElementById('nova_skupina');
    if (!izbor || !polje || !izbor.querySelector('option[value="nova"]')) { return; }
    var okvir = polje.closest('.list-polje') || polje;
    function prilagodi() {
      var nova = izbor.value === 'nova';
      okvir.style.display = nova ? '' : 'none';
      polje.disabled = !nova;
    }
    izbor.addEventListener('change', prilagodi);
    prilagodi();
  }

  // Popis podnaslova uz poglavlje: na širokom zaslonu uvijek otvoren i
  // ističe podnaslov koji se upravo čita; do 839 px izbornik koji se zatvori
  // čim se odabere podnaslov
  function pripremiPodnaslove() {
    var popisi = Array.prototype.slice.call(document.querySelectorAll('[data-pomoc-podnaslovi]'));
    if (!popisi.length) { return; }
    var usko = window.matchMedia('(max-width: 839px)');
    function prilagodi() { popisi.forEach(function (d) { d.open = !usko.matches; }); }
    prilagodi();
    usko.addEventListener('change', prilagodi);
    // Odabrana stavka koju je istaknuo poslužitelj (glava na stranici
    // propisa) mora se vidjeti i kad je popis dulji od svog okvira.
    popisi.forEach(function (d) {
      var odabrana = d.querySelector('a[aria-current="true"]:not([href^="#"])');
      var okvir = odabrana;
      while (okvir && okvir !== d.parentElement && !(okvir.scrollHeight > okvir.clientHeight && /auto|scroll/.test(getComputedStyle(okvir).overflowY))) {
        okvir = okvir.parentElement;
      }
      if (!odabrana || !okvir || okvir === d.parentElement) { return; }
      okvir.scrollTop += odabrana.getBoundingClientRect().top - okvir.getBoundingClientRect().top - okvir.clientHeight / 3;
    });
    popisi.forEach(function (d) {
      d.addEventListener('click', function (e) {
        if (usko.matches && e.target.closest('a')) { d.open = false; }
      });
    });

    var ceka = false;
    function istakni() {
      ceka = false;
      var vrh = 120;
      popisi.forEach(function (d) {
        var poveznice = Array.prototype.slice.call(d.querySelectorAll('a[href^="#"]'));
        var tren = null;
        poveznice.forEach(function (a) {
          var cilj = document.getElementById(a.getAttribute('href').slice(1));
          if (cilj && cilj.getBoundingClientRect().top <= vrh) { tren = a; }
        });
        poveznice.forEach(function (a) {
          if (a === tren) { a.setAttribute('aria-current', 'true'); } else { a.removeAttribute('aria-current'); }
        });
      });
    }
    window.addEventListener('scroll', function () {
      if (!ceka) { ceka = true; window.requestAnimationFrame(istakni); }
    }, { passive: true });
    istakni();
  }

  // Jedno poglavlje na zaslonu (Odluke (16. 11. 2026.), Pomoć 1): sidro u
  // adresi bira što se vidi. Sidro unutar poglavlja otvara to poglavlje i
  // pomakne se na mjesto; bez sidra, ili #top i #pomoc, vidi se ulaz. Dok
  // pretraga nešto traži, vide se ulaz i poglavlja s pogotkom.
  function pripremiPoglavlja() {
    var okvir = document.querySelector('[data-pomoc]');
    if (!okvir) { return; }
    var odjeljci = Array.prototype.slice.call(okvir.querySelectorAll('.detail-section[id]'));
    var unos = document.getElementById('pomoc-pretraga');

    function prikazi(pomakni) {
      var id = decodeURIComponent(location.hash.slice(1));
      var cilj = id && id !== 'top' && id !== 'pomoc' ? document.getElementById(id) : null;
      var poglavlje = cilj && cilj.closest('.detail-section');
      if (unos && unos.value.trim()) { poglavlje = null; }
      odjeljci.forEach(function (o) { o.classList.toggle('pomoc-otvoreno', o === poglavlje); });
      okvir.setAttribute('data-prikaz', unos && unos.value.trim() ? 'pretraga' : poglavlje ? 'poglavlje' : 'ulaz');
      if (!pomakni) { return; }
      var tocno = stanjePomoci.cilj;
      stanjePomoci.cilj = null;
      if (tocno && poglavlje && poglavlje.contains(tocno)) {
        tocno.scrollIntoView({ block: 'center' });
        tocno.classList.add('pomoc-istaknuto');
        window.setTimeout(function () { tocno.classList.remove('pomoc-istaknuto'); }, 2500);
      } else if (cilj && cilj !== poglavlje) { cilj.scrollIntoView(); } else { window.scrollTo(0, 0); }
    }

    stanjePomoci.prikazi = prikazi;
    window.addEventListener('hashchange', function () { prikazi(true); });
    prikazi(true);

    var naVrh = okvir.querySelector('[data-pomoc-na-vrh]');
    if (naVrh) {
      naVrh.addEventListener('click', function (e) {
        if (okvir.getAttribute('data-prikaz') === 'poglavlje') { e.preventDefault(); window.scrollTo(0, 0); }
      });
    }
  }

  // Animacija u Pomoći prikaže se jednom i stane na zadnjem kadru. Kad se
  // zatvori, slika se isprazni i vrati, pa sljedeće otvaranje kreće od početka.
  function pripremiAnimacije() {
    document.querySelectorAll('[data-pomoc-animacija]').forEach(function (d) {
      d.addEventListener('toggle', function () {
        if (d.open) { return; }
        d.querySelectorAll('img').forEach(function (slika) {
          var adresa = slika.getAttribute('src');
          slika.setAttribute('src', '');
          slika.setAttribute('src', adresa);
        });
      });
    });
  }

  function pripremi() { pripremiPomoc(); pripremiPodnaslove(); pripremiPoglavlja(); pripremiNovuSkupinu(); pripremiAnimacije(); }
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', pripremi);
  } else {
    pripremi();
  }
})();

// Natpis objekta uz njegovu crtu, da se naziv nasipa vidi bez prelaska
// mišem. Tekst je ravan, pa stoji samo uz komad crte koji je dovoljno ravan i
// dug za cijeli tekst, i to onaj koji se vidi, najbliži sredini karte. Kad
// takvog komada nema (odzumirano se zavoji zbiju), natpisa nema. Kratki dijelovi objekta
// (ispod četvrtine najduljeg) ostaju bez natpisa, da se ne gomilaju.
// odzumirano naziv daje samo oblačić pri prelasku mišem
var NATPIS_OD_POVECANJA = 14;

function natpisiUzCrte(karta, objekt, naziv, boja) {
  if (!naziv) return;
  var crte = [];
  objekt.eachLayer(function (l) {
    if (!(l instanceof L.Polyline) || l instanceof L.Polygon) return;
    var dijelovi = l.getLatLngs();
    if (dijelovi.length && !Array.isArray(dijelovi[0])) dijelovi = [dijelovi];
    dijelovi.forEach(function (d) { var c = crtaUMetrima(d); if (c) crte.push(c); });
  });
  var najdulja = crte.reduce(function (m, c) { return Math.max(m, c.duljina); }, 0);
  crte = crte.filter(function (c) { return c.duljina >= najdulja / 4; });
  var sirinaTeksta = naziv.length * 7 + 16; // px, otprilike za 0,78rem podebljano
  var natpisi = L.layerGroup().addTo(karta);
  function osvjezi() {
    natpisi.clearLayers();
    if (karta.getZoom() < NATPIS_OD_POVECANJA) return;
    // metri Mercatora u piksele na ovom povećanju
    var w = sirinaTeksta / (256 * Math.pow(2, karta.getZoom()) / (2 * Math.PI * 6378137));
    var vidljivo = karta.getBounds(), sredina = L.CRS.EPSG3857.project(karta.getCenter());
    crte.forEach(function (c) {
      var mjesto = ravanKomad(c, w, vidljivo, sredina);
      if (!mjesto) return;
      var span = document.createElement('span');
      span.textContent = naziv;
      span.style.color = boja;
      span.style.transform = 'rotate(' + mjesto.kut.toFixed(1) + 'deg) translate(-50%, -150%)';
      natpisi.addLayer(L.marker(mjesto.tocka, {
        icon: L.divIcon({ className: 'natpis-crte', html: span.outerHTML, iconSize: [0, 0] }),
        interactive: false, keyboard: false, pmIgnore: true
      }));
    });
  }
  karta.on('moveend', osvjezi);
  karta.whenReady(osvjezi);
}

// crtaUMetrima: točke crte u Mercatoru (metri) i duljina; Mercator čuva
// kutove, pa je smjer na zaslonu isti na svakom povećanju
function crtaUMetrima(tocke) {
  var crs = L.CRS.EPSG3857, p = tocke.map(function (t) { return crs.project(L.latLng(t)); });
  var duljina = 0;
  for (var i = 1; i < p.length; i++) duljina += p[i].distanceTo(p[i - 1]);
  return p.length < 2 || duljina === 0 ? null : { p: p, duljina: duljina };
}

function tockaNaDuljini(c, s) {
  var p = c.p;
  for (var j = 1; j < p.length; j++) {
    var d = p[j].distanceTo(p[j - 1]);
    if (s <= d || j === p.length - 1) {
      var t = d ? Math.min(Math.max(s / d, 0), 1) : 0;
      return L.point(p[j - 1].x + (p[j].x - p[j - 1].x) * t, p[j - 1].y + (p[j].y - p[j - 1].y) * t);
    }
    s -= d;
  }
}

// ravanKomad: sredina i smjer komada crte duljine w (metri) koji je gotovo
// ravan (tetiva barem 92 % puta) i vidi se na karti; od takvih onaj najbliži
// sredini karte. Komadi se probaju u koracima od pola teksta, najviše 200.
function ravanKomad(c, w, vidljivo, sredina) {
  if (c.duljina < w * 1.1) return null;
  var korak = Math.max(w / 2, c.duljina / 200), najbolji = null, najblize = Infinity;
  for (var s = w / 2; s <= c.duljina - w / 2; s += korak) {
    var t = tockaNaDuljini(c, s), ll = L.CRS.EPSG3857.unproject(t);
    if (!vidljivo.contains(ll) || t.distanceTo(sredina) >= najblize) continue;
    var a = tockaNaDuljini(c, s - w / 2), b = tockaNaDuljini(c, s + w / 2);
    if (a.distanceTo(b) < 0.92 * w) continue;
    // projekcija raste prema sjeveru, zaslon prema jugu: zato −dy
    var kut = Math.atan2(-(b.y - a.y), b.x - a.x) * 180 / Math.PI;
    if (kut > 90) kut -= 180; else if (kut < -90) kut += 180;
    najbolji = { tocka: ll, kut: kut };
    najblize = t.distanceTo(sredina);
  }
  return najbolji;
}

// Postavke karata iz Administracije › Karte (base.html, #postavke-karte):
// izgled objekata po vrsti i podloge uz običnu kartu. Bez njih (stranica bez
// prijave) karta ima samo običnu podlogu i boje teme.
var postavkeKarteStranice = null;
function postavkeKarte() {
  if (postavkeKarteStranice) return postavkeKarteStranice;
  var p = null;
  try { p = JSON.parse((document.getElementById('postavke-karte') || {}).textContent || 'null'); } catch (e) { p = null; }
  postavkeKarteStranice = p || { objekti: {}, podloge: [], ikone: '' };
  return postavkeKarteStranice;
}

// Podloge za izbor na karti: obična karta pa podloge iz postavki. Ključ se
// upisuje u adresu na mjestu {kljuc}. Snimke se u tamnoj temi ne izvrću.
function podlogeKarte(osnovni) {
  var podloge = { 'Karta': osnovni };
  function snimka(da) {
    return function () { if (this._map) this._map.getContainer().classList.toggle('karta-snimka', da); };
  }
  osnovni.on('add', snimka(false));
  var vk = vektorskaPodloga(osnovni);
  if (vk) podloge['Karta bez interneta'] = vk;
  (postavkeKarte().podloge || []).forEach(function (p) {
    var adresa = String(p.url || '').split('{kljuc}').join(encodeURIComponent(p.kljuc || ''));
    var opcije = {
      maxZoom: osnovni.options.maxZoom || 19, maxNativeZoom: p.najvise_z || 19,
      attribution: escapeHtml(p.zasluge || '')
    };
    var sloj = p.vrsta === 'wms'
      ? L.tileLayer.wms(adresa, L.extend(opcije, { layers: p.slojevi, format: 'image/jpeg', version: '1.3.0', tileSize: 512 }))
      : L.tileLayer(adresa, opcije);
    sloj.on('add', snimka(true));
    podloge[p.naziv] = sloj;
  });
  return podloge;
}

// Karta bez interneta: vektorska karta s diska čvora (Administracija ›
// Karte), crtana u pregledniku (protomaps-leaflet), svijetla ili tamna po
// temi stranice, pa se u tamnoj temi ne izvrće kao slika
function vektorskaPodloga(osnovni) {
  var vk = postavkeKarte().vektorska;
  if (!vk || !vk.url || typeof protomapsL === 'undefined') return null;
  var o = vk.obuhvat || [];
  var tamna = document.documentElement.getAttribute('data-theme') === 'dark';
  var sloj = protomapsL.leafletLayer({
    url: vk.url, flavor: tamna ? 'dark' : 'light', lang: 'hr',
    maxDataZoom: vk.najvise_z || 15, maxZoom: osnovni.options.maxZoom || 19,
    bounds: o.length === 4 ? L.latLngBounds([o[1], o[0]], [o[3], o[2]]) : undefined,
    attribution: escapeHtml(vk.zasluge || '')
  });
  sloj.on('add', function () { if (this._map) this._map.getContainer().classList.add('karta-snimka'); });
  return sloj;
}

function zasticenePodloge(podloge) {
  var out = {};
  Object.keys(podloge).forEach(function (naziv) {
    out[escapeHtml(naziv)] = podloge[naziv];
  });
  return out;
}

function dodajPodloge(karta, osnovni) {
  if (!karta || !osnovni || typeof L === 'undefined') return;
  var podloge = podlogeKarte(osnovni);
  if (Object.keys(podloge).length < 2) return;
  plocaSlojevaKarte(karta).dodaj(L.control.layers(zasticenePodloge(podloge), null, { collapsed: false }));
}

// Gumb Slojevi dolje desno, isti na svim kartama osim Karte (ona ima svoju
// veliku ploču). Otvara malu ploču lijevo od stupca kontrola s podlogom, a
// na karti teritorija i sa slojevima. Leafletov popis slojeva živi u ploči,
// pa njegovi događaji i dalje rade.
var LAYERS_IKONA = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2 2 7l10 5 10-5-10-5z"/><path d="m2 17 10 5 10-5"/><path d="m2 12 10 5 10-5"/></svg>';

function plocaSlojevaKarte(karta) {
  if (karta._plocaSlojeva) return karta._plocaSlojeva;
  var gumb = null, ploca = null, tijelo = null;
  function otvori(da) {
    ploca.hidden = !da;
    gumb.setAttribute('aria-expanded', da ? 'true' : 'false');
    if (da) ploca.style.maxHeight = Math.max(160, karta.getSize().y - 24) + 'px';
  }
  var kontrola = L.control({ position: 'bottomright' });
  kontrola.onAdd = function () {
    var okvir = L.DomUtil.create('div', 'gocop-karta-podloge');
    gumb = L.DomUtil.create('button', 'gocop-karta-kontrola gocop-karta-slojevi', okvir);
    gumb.type = 'button';
    gumb.innerHTML = LAYERS_IKONA;
    gumb.title = 'Slojevi';
    gumb.setAttribute('aria-label', 'Slojevi');
    gumb.setAttribute('aria-expanded', 'false');
    ploca = L.DomUtil.create('div', 'gocop-karta-ploca', okvir);
    ploca.hidden = true;
    ploca.setAttribute('role', 'dialog');
    ploca.setAttribute('aria-label', 'Slojevi');
    var glava = L.DomUtil.create('div', 'gocop-karta-ploca-glava', ploca);
    L.DomUtil.create('strong', '', glava).textContent = 'Slojevi';
    var zatvori = L.DomUtil.create('button', 'gocop-karta-ploca-zatvori', glava);
    zatvori.type = 'button';
    zatvori.setAttribute('aria-label', 'Zatvori slojeve');
    zatvori.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg>';
    L.DomUtil.create('div', 'gocop-karta-ploca-naslov', ploca).textContent = 'Podloga';
    tijelo = L.DomUtil.create('div', 'gocop-karta-ploca-tijelo', ploca);
    L.DomEvent.on(gumb, 'click', L.DomEvent.stop).on(gumb, 'click', function () { otvori(ploca.hidden); });
    L.DomEvent.on(zatvori, 'click', L.DomEvent.stop).on(zatvori, 'click', function () { otvori(false); gumb.focus(); });
    L.DomEvent.on(ploca, 'keydown', function (e) {
      if (e.key === 'Escape') { otvori(false); gumb.focus(); }
    });
    L.DomEvent.disableClickPropagation(okvir);
    L.DomEvent.disableScrollPropagation(okvir);
    return okvir;
  };
  kontrola.addTo(karta);
  karta.on('click', function () { if (!ploca.hidden) otvori(false); });
  karta._plocaSlojeva = {
    dodaj: function (popis) {
      popis.addTo(karta);
      tijelo.appendChild(popis.getContainer());
      return popis;
    }
  };
  return karta._plocaSlojeva;
}

// Točka objekta: ikona iz icons.svg ili iz vlastitih ikona (ime v-…), kao
// letva na karti letvi. Zadano je ikona u boji vrste s bijelim obrubom; uz
// „s krugom” bijela ikona na krugu u boji vrste, a uz ikonu „krug” mali
// krug bez ikone.
function tockaObjekta(ll, stil, boja) {
  if (!stil.ikona || stil.ikona === 'krug') {
    return L.circleMarker(ll, { radius: 6, color: '#fff', weight: 2, fillColor: boja, fillOpacity: 1 });
  }
  return L.marker(ll, { icon: stil.ikona === 'letva' ? posebnaIkonaLetve() : ikonaObjekta(stil, boja) });
}

// ikonaObjekta: Leafletova ikona točke (bez kruga ili s krugom, po postavkama)
function ikonaObjekta(stil, boja) {
  var pk = postavkeKarte();
  var ikone = String(stil.ikona || '').indexOf('v-') === 0 ? pk.vlastite : pk.ikone;
  var use = '<use href="' + escapeHtml(ikone) + '#' + escapeHtml(stil.ikona) + '"/>';
  var px = pk.velicina || 32;
  if (!stil.ikona || stil.ikona === 'krug' || !ikone) {
    return L.divIcon({ className: '', iconSize: [12, 12], iconAnchor: [6, 6], popupAnchor: [0, -6],
      html: '<div class="tocka-objekta" style="width:12px;height:12px;background:' + escapeHtml(boja) + '"></div>' });
  }
  if (!pk.s_krugom) {
    return L.divIcon({
      className: '', iconSize: [px, px], iconAnchor: [px / 2, px / 2], popupAnchor: [0, -px / 2],
      html: '<div class="tocka-bez" style="color:' + escapeHtml(boja) + '"><svg viewBox="0 0 24 24" aria-hidden="true"><g class="obrub">' +
        use + '</g><g class="crta">' + use + '</g></svg></div>'
    });
  }
  var krug = Math.round(px * 0.8);
  return L.divIcon({
    className: '', iconSize: [krug, krug], iconAnchor: [krug / 2, krug / 2], popupAnchor: [0, -krug / 2],
    html: '<div class="tocka-objekta" style="width:' + krug + 'px;height:' + krug + 'px;background:' + escapeHtml(boja) +
      '"><svg class="icon" aria-hidden="true">' + use + '</svg></div>'
  });
}

// Zajedničke kontrole svih Leaflet karata. Položaj služi samo za orijentaciju
// i ne sprema se; obrasci koji preuzimaju GPS u svoja polja imaju zaseban gumb.
function dodajKontroleKarte(karta, platno, opcije) {
  if (!karta || !platno || typeof L === 'undefined') return;
  opcije = opcije || {};
  var fsTarget = opcije.fullscreenTarget || platno;

  var kontrola = L.control({ position: 'topright' });
  // strelice, zum i Slojevi su jedan stupac dolje desno (redom ih slaže
  // CSS), mjerilo i zasluge dolje lijevo; gore desno ostaju puni zaslon i
  // položaj
  var smjerovi = L.control({ position: 'bottomright' });
  var puni = null;
  var lokacija = null;
  var cssPuniZaslon = false;
  var slojPolozaja = null;
  var traziPolozaj = false;

  function ikonaPuni(izlaz) {
    return izlaz
      ? '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5"/></svg>'
      : '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9 4H4v5M15 4h5v5M9 20H4v-5M15 20h5v-5"/></svg>';
  }

  function elementPunogZaslona() {
    return document.fullscreenElement || document.webkitFullscreenElement || null;
  }

  function uPunomZaslonu() {
    var fsEl = elementPunogZaslona();
    return fsEl === fsTarget || fsEl === platno || cssPuniZaslon;
  }

  function osvjeziPuniZaslon() {
    var aktivan = uPunomZaslonu();
    if (puni) {
      puni.innerHTML = ikonaPuni(aktivan);
      puni.title = aktivan ? 'Izađi iz punog zaslona' : 'Prikaži kartu preko cijelog zaslona';
      puni.setAttribute('aria-label', puni.title);
      puni.setAttribute('aria-pressed', aktivan ? 'true' : 'false');
    }
    karta.invalidateSize();
    window.setTimeout(function () { karta.invalidateSize(); }, 120);
  }

  function ukljuciCSSPuniZaslon() {
    cssPuniZaslon = true;
    fsTarget.classList.add('karta-puni-zaslon');
    document.body.classList.add('karta-puni-zaslon-otvoren');
    osvjeziPuniZaslon();
  }

  function iskljuciCSSPuniZaslon() {
    cssPuniZaslon = false;
    fsTarget.classList.remove('karta-puni-zaslon');
    document.body.classList.remove('karta-puni-zaslon-otvoren');
    osvjeziPuniZaslon();
  }

  function promijeniPuniZaslon() {
    if (cssPuniZaslon) {
      iskljuciCSSPuniZaslon();
      return;
    }
    if (elementPunogZaslona() === fsTarget || elementPunogZaslona() === platno) {
      var izlaz = document.exitFullscreen || document.webkitExitFullscreen;
      if (izlaz) izlaz.call(document);
      return;
    }
    var zahtjev = fsTarget.requestFullscreen || fsTarget.webkitRequestFullscreen;
    if (!zahtjev) {
      ukljuciCSSPuniZaslon();
      return;
    }
    try {
      var rezultat = zahtjev.call(fsTarget);
      if (rezultat && typeof rezultat.catch === 'function') {
        rezultat.catch(ukljuciCSSPuniZaslon);
      }
    } catch (e) {
      ukljuciCSSPuniZaslon();
    }
  }

  function porukaPolozaja(greska) {
    if (!greska) return 'Položaj nije dostupan.';
    if (greska.code === 1) return 'Pristup položaju nije dopušten. Omogući lokaciju u postavkama preglednika.';
    if (greska.code === 3) return 'Traženje položaja je isteklo. Pokušaj ponovno.';
    return 'Položaj trenutačno nije dostupan.';
  }

  function pronadiPolozaj() {
    if (traziPolozaj) return;
    if (!navigator.geolocation) {
      alert('Ovaj uređaj ili preglednik ne daje položaj.');
      return;
    }
    traziPolozaj = true;
    lokacija.classList.add('trazi-lokaciju');
    lokacija.title = 'Tražim položaj…';
    navigator.geolocation.getCurrentPosition(function (poz) {
      var latlng = [poz.coords.latitude, poz.coords.longitude];
      if (slojPolozaja) karta.removeLayer(slojPolozaja);
      var tocnost = Math.max(0, poz.coords.accuracy || 0);
      slojPolozaja = L.layerGroup([
        L.circle(latlng, {
          radius: tocnost,
          color: '#2563eb',
          weight: 1,
          opacity: 0.65,
          fillColor: '#60a5fa',
          fillOpacity: 0.12,
          interactive: false
        }),
        L.circleMarker(latlng, {
          radius: 7,
          color: '#ffffff',
          weight: 3,
          fillColor: '#2563eb',
          fillOpacity: 1
        }).bindPopup('<strong>Tvoj položaj</strong>' + (tocnost ? '<br>Točnost približno ' + Math.round(tocnost) + ' m' : ''))
      ]).addTo(karta);
      karta.setView(latlng, Math.max(karta.getZoom(), 15));
      traziPolozaj = false;
      lokacija.classList.remove('trazi-lokaciju');
      lokacija.title = 'Prikaži moj položaj';
    }, function (greska) {
      traziPolozaj = false;
      lokacija.classList.remove('trazi-lokaciju');
      lokacija.title = 'Prikaži moj položaj';
      alert(porukaPolozaja(greska));
    }, { enableHighAccuracy: true, timeout: 10000, maximumAge: 30000 });
  }

  kontrola.onAdd = function () {
    var okvir = L.DomUtil.create('div', 'leaflet-bar gocop-karta-kontrole');
    puni = L.DomUtil.create('button', 'gocop-karta-kontrola', okvir);
    puni.type = 'button';
    puni.innerHTML = ikonaPuni(false);
    puni.title = 'Prikaži kartu preko cijelog zaslona';
    puni.setAttribute('aria-label', puni.title);
    puni.setAttribute('aria-pressed', 'false');
    L.DomEvent.on(puni, 'click', L.DomEvent.stop).on(puni, 'click', promijeniPuniZaslon);

    if (opcije.lokacija !== false) {
      lokacija = L.DomUtil.create('button', 'gocop-karta-kontrola gocop-karta-lokacija', okvir);
      lokacija.type = 'button';
      lokacija.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M5.64 5.64l2.12 2.12M16.24 16.24l2.12 2.12M18.36 5.64l-2.12 2.12M7.76 16.24l-2.12 2.12"/></svg>';
      lokacija.title = 'Prikaži moj položaj';
      lokacija.setAttribute('aria-label', lokacija.title);
      L.DomEvent.on(lokacija, 'click', L.DomEvent.stop).on(lokacija, 'click', pronadiPolozaj);
    }
    // ravnalo na svim kartama (ravnalo-karte.js), ispis samo gdje ga karta nudi
    if (window.ravnaloKarte && opcije.ravnalo !== false) window.ravnaloKarte.gumb(karta, okvir);
    if (typeof opcije.ispis === 'function') {
      var ispis = L.DomUtil.create('button', 'gocop-karta-kontrola gocop-karta-ispis', okvir);
      ispis.type = 'button';
      ispis.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9V3h12v6"/><path d="M6 18H4v-8h16v8h-2"/><path d="M6 14h12v7H6Z"/></svg>';
      ispis.title = 'Ispis karte na papir ili u PDF';
      ispis.setAttribute('aria-label', 'Ispis karte');
      L.DomEvent.on(ispis, 'click', L.DomEvent.stop).on(ispis, 'click', function () { opcije.ispis(ispis); });
    }
    L.DomEvent.disableClickPropagation(okvir);
    L.DomEvent.disableScrollPropagation(okvir);
    return okvir;
  };
  kontrola.addTo(karta);

  smjerovi.onAdd = function () {
    var okvir = L.DomUtil.create('div', 'leaflet-bar gocop-karta-smjerovi');
    function dodajSmjer(klasa, naslov, x, y, putanja) {
      var gumb = L.DomUtil.create('button', 'gocop-karta-smjer ' + klasa, okvir);
      gumb.type = 'button';
      gumb.title = naslov;
      gumb.setAttribute('aria-label', naslov);
      gumb.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="' + putanja + '"/></svg>';
      L.DomEvent.on(gumb, 'click', L.DomEvent.stop).on(gumb, 'click', function () {
        var velicina = karta.getSize();
        karta.panBy([
          x * Math.max(90, Math.round(velicina.x * 0.3)),
          y * Math.max(90, Math.round(velicina.y * 0.3))
        ], { animate: true, duration: 0.25 });
      });
    }
    dodajSmjer('smjer-gore', 'Pomakni kartu gore', 0, -1, 'M6 15l6-6 6 6');
    dodajSmjer('smjer-lijevo', 'Pomakni kartu lijevo', -1, 0, 'M15 6l-6 6 6 6');
    dodajSmjer('smjer-desno', 'Pomakni kartu desno', 1, 0, 'M9 6l6 6-6 6');
    dodajSmjer('smjer-dolje', 'Pomakni kartu dolje', 0, 1, 'M6 9l6 6 6-6');
    L.DomEvent.disableClickPropagation(okvir);
    L.DomEvent.disableScrollPropagation(okvir);
    return okvir;
  };
  smjerovi.addTo(karta);
  if (karta.zoomControl) karta.zoomControl.setPosition('bottomright');
  if (karta.attributionControl) karta.attributionControl.setPosition('bottomleft');
  L.control.scale({ position: 'bottomleft', imperial: false }).addTo(karta);

  // na niskoj karti u stranici nema mjesta za sve: bez strelica ispod
  // 400 px, a ispod 300 px i bez položaja i ravnala; puni zaslon vraća sve
  function premaVisini() {
    var visina = karta.getSize().y;
    platno.classList.toggle('karta-niska', visina < 400);
    platno.classList.toggle('karta-vrlo-niska', visina < 300);
  }
  premaVisini();
  karta.on('resize', premaVisini);

  document.addEventListener('fullscreenchange', osvjeziPuniZaslon);
  document.addEventListener('webkitfullscreenchange', osvjeziPuniZaslon);
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && cssPuniZaslon) iskljuciCSSPuniZaslon();
  });
}

// Karta položaja letve. Pločice dolaze s mreže, sve ostalo je lokalno — pa
// program bez interneta i dalje radi, samo bez podloge. Kad se pločice jednom
// preuzmu za područje obrane, u postavkama se upiše lokalna putanja i karta
// radi svugdje.
(function () {
  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-letve').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var lat = parseFloat(okvir.dataset.lat), lon = parseFloat(okvir.dataset.lon);
      if (!platno || isNaN(lat) || isNaN(lon) || !okvir.dataset.plocice) return;

      var najvise = parseInt(okvir.dataset.najviseZ, 10) || 17;
      var karta = L.map(platno, { scrollWheelZoom: true }).setView([lat, lon], 14);
      dodajKontroleKarte(karta, platno);
      var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA,
        maxZoom: najvise,
        attribution: zaslugeKarte(okvir)
      });

      // Ako pločice ne stignu, karta ostaje prazna — bolje je to reći nego
      // pustiti čovjeka da gleda sive kvadrate i misli da je letva nestala.
      var promasaja = 0;
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      dodajPodloge(karta, sloj);

      var podaci = okvir.querySelector('.karta-letva-podaci');
      var popup = podaci ? stationMapPopup(JSON.parse(podaci.textContent), true) : escapeHtml(okvir.dataset.naziv || '');
      L.marker([lat, lon], { icon: stvoriLetvaIkonu() }).addTo(karta).bindPopup(popup);
    });
  });
})();

// Karta objekta: crta nasipa (ili točka objekta) i stacionaža nasipa (km).
// Učitavanje GeoJSON-a ide na /api/structures/geometry; program ga provjeri
// (WGS84, dužina–širina, kod nasipa crta) i odbije s objašnjenjem.
(function () {
  document.addEventListener('DOMContentLoaded', function () {
    document.querySelectorAll('.karta-objekta-datoteka').forEach(function (input) {
      input.addEventListener('change', function () {
        var f = input.files && input.files[0];
        if (!f) return;
        // KML i GeoJSON čita datoteka-karte.js; program crtu zatim provjeri
        window.datotekaKarte.procitaj(f).then(function (gj) {
          if (input.dataset.ima && !confirm('Zamijeniti ucrtani objekt onim iz datoteke „' + f.name + '”? Prethodni ostaje u povijesti zapisa.')) return;
          // velik GeoJSON se šalje i provjerava dulje: traka pokazuje da radi
          var gotovo = window.odziv.traka();
          return fetch('/api/structures/geometry', {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id: input.dataset.id, geojson: JSON.stringify(gj) })
          }).then(function (res) {
            if (!res.ok) return res.text().then(function (t) { gotovo(); alert('Objekt nije ucrtan: ' + t.trim()); });
            location.hash = 'karta';
            window.odziv.ponovno();
          }, function (e) { gotovo(); throw new Error('Objekt nije ucrtan: nema veze s programom.'); });
        }).catch(function (e) { alert(e.message); }).finally(function () { input.value = ''; });
      });
    });

    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-objekta').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var geoEl = okvir.querySelector('.karta-geometrija-podaci');
      if (!platno || !geoEl || !okvir.dataset.plocice) return;
      var geo;
      try { geo = JSON.parse(geoEl.textContent); } catch (e) { return; }

      var najvise = parseInt(okvir.dataset.najviseZ, 10) || 17;
      var karta = L.map(platno, { scrollWheelZoom: true });
      dodajKontroleKarte(karta, platno);
      var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA,
        maxZoom: najvise, attribution: zaslugeKarte(okvir) });
      var promasaja = 0;
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      dodajPodloge(karta, sloj);

      var stil = getComputedStyle(document.documentElement);
      // boja, debljina i ikona vrste iz Administracije › Karte; bez boje
      // vrste crta se glavnom bojom teme
      var izgled = (postavkeKarte().objekti || {})[okvir.dataset.vrsta] || {};
      var bojaCrte = izgled.boja || (stil.getPropertyValue('--primary') || '').trim() || '#173e74';
      var objekt = L.geoJSON(geo, {
        style: function () { return { color: bojaCrte, weight: izgled.debljina || 5, opacity: 0.9 }; },
        pointToLayer: function (f, ll) {
          var p = f.properties || {};
          if (p.km !== undefined && p.km !== null && p.km !== '') {
            return L.circleMarker(ll, { radius: 4, color: bojaCrte, weight: 2, fillColor: '#fff', fillOpacity: 1 });
          }
          // Leaflet oblačić upisuje kao HTML, a naziv i km upisuje korisnik
          return tockaObjekta(ll, izgled, bojaCrte).bindTooltip(escapeHtml(okvir.dataset.naziv || ''), { direction: 'top', offset: [0, -12] });
        },
        onEachFeature: function (f, l) {
          var p = f.properties || {};
          if (p.km !== undefined && p.km !== null && p.km !== '') {
            l.bindTooltip(escapeHtml('km ' + String(p.km)), { direction: 'top', offset: [0, -4] });
          } else if (f.geometry && /LineString/.test(f.geometry.type)) {
            l.bindTooltip(escapeHtml(okvir.dataset.naziv || ''), { sticky: true });
          }
        }
      }).addTo(karta);
      natpisiUzCrte(karta, objekt, okvir.dataset.naziv || '', bojaCrte);
      var granice = objekt.getBounds();
      var lat = parseFloat(okvir.dataset.lat), lon = parseFloat(okvir.dataset.lon);
      if (granice.isValid()) karta.fitBounds(granice, { padding: [24, 24], maxZoom: 16 });
      else if (!isNaN(lat) && !isNaN(lon)) karta.setView([lat, lon], 15);
      else karta.setView([45.55, 18.7], 9);
    });
  });
})();

// Karta vodotoka: prikazuje poliliniju toka rijeke, stacionaže (rkm) i vodomjerne postaje.
// Tok se crta i ispravlja na Karti (karta-uredjivanje.js); ovdje se samo
// prikazuje i učitava iz datoteke.
(function () {
  function jeCrta(feat) {
    return !!feat.geometry && (feat.geometry.type === 'LineString' || feat.geometry.type === 'MultiLineString');
  }

  // znacajkeToka vraća popis značajki: zbirka, jedna značajka ili gola crta
  function znacajkeToka(geo) {
    if (geo.type === 'FeatureCollection') return geo.features || [];
    if (geo.type === 'Feature') return [geo];
    return [{ type: 'Feature', properties: {}, geometry: geo }];
  }

  // izgled crte toka; isti ima i crta nova nacrtana alatom karte
  var STIL_TOKA = { color: '#0284c7', weight: 4, opacity: 0.85, className: 'rijeka-linija' };

  // sloj toka: crte koje alat karte uređuje
  function slojToka(okvir, crte) {
    return L.geoJSON(crte, {
      style: function () { return STIL_TOKA; },
      onEachFeature: function (feat, layer) {
        if (!feat.properties) return;
        var naziv = feat.properties.naziv || feat.properties.name || okvir.dataset.naziv || 'Vodotok';
        layer.bindPopup('<strong>' + escapeHtml(naziv) + '</strong>' +
          (feat.properties.stacionaza_napomena ? '<br>' + escapeHtml(feat.properties.stacionaza_napomena) : ''));
      }
    });
  }

  // sloj oznaka: stacionaža (rkm) i ostale točke uz tok, ne uređuju se
  // točke stacionaže i, kod jezera, akumulacija i retencija, površina vode
  function slojOznaka(ostalo) {
    return L.geoJSON(ostalo, {
      pmIgnore: true,
      style: function () { return { color: '#0284c7', weight: 2, fillColor: '#0284c7', fillOpacity: 0.25 }; },
      pointToLayer: function (feat, latlng) {
        if (feat.properties && feat.properties.tip === 'rkm') {
          var marker = L.circleMarker(latlng, {
            radius: 3.5,
            fillColor: '#ffffff',
            color: '#0369a1',
            weight: 1.5,
            opacity: 0.9,
            fillOpacity: 0.9,
            pmIgnore: true
          });
          var oznaka = feat.properties.oznaka || ('rkm ' + feat.properties.rkm);
          marker.bindTooltip(escapeHtml(oznaka), {
            permanent: false,
            direction: 'top',
            className: 'rkm-tooltip'
          });
          return marker;
        }
        return L.marker(latlng, { pmIgnore: true });
      }
    });
  }

  function dodajPostaje(karta, stationsData) {
    var tocke = [];
    stationsData.forEach(function (st) {
      if (typeof st.lat !== 'number' || typeof st.lon !== 'number') return;
      var stMarker = L.marker([st.lat, st.lon], { icon: stvoriLetvaIkonu(), pmIgnore: true });
      var popupHtml = '<div class="karta-popup">' +
        '<div class="karta-popup-naslov"><a href="' + escapeHtml(st.detail_url) + '">' + escapeHtml(st.name) + '</a></div>' +
        (st.stationing ? '<div class="karta-popup-opis">' + escapeHtml(st.stationing) + '</div>' : '') +
        (st.country ? '<div class="karta-popup-sitno">' + escapeHtml(st.country) + '</div>' : '') +
        '<div class="karta-popup-radnje"><a href="' + escapeHtml(st.detail_url) + '" class="karta-popup-gumb">Prikaži postaju</a></div>' +
        '</div>';
      stMarker.bindPopup(popupHtml);
      stMarker.addTo(karta);
      tocke.push([st.lat, st.lon]);
    });
    return tocke;
  }

  // obuhvat: ucrtani tok; dok toka nema, postaje vode, a bez njih istok Hrvatske
  function namjestiObuhvat(karta, tok, oznake, postaje) {
    var bounds = tok.getBounds();
    if (oznake.getBounds().isValid()) bounds.extend(oznake.getBounds());
    if (bounds.isValid()) {
      karta.fitBounds(bounds, { padding: [25, 25] });
    } else if (postaje.length > 0) {
      karta.fitBounds(L.latLngBounds(postaje), { padding: [25, 25], maxZoom: 12 });
    } else {
      karta.setView([45.5, 18.0], 8);
    }
  }

  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-vodotoka').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var geoEl = okvir.querySelector('.karta-geometrija-podaci');
      if (!platno || !geoEl || !okvir.dataset.plocice) return;

      var geoData = null;
      try {
        geoData = JSON.parse(geoEl.textContent);
      } catch (e) {
        return;
      }
      if (!geoData) return;

      var stationsData = [];
      var stationsEl = okvir.querySelector('.karta-postaje-podaci');
      if (stationsEl) {
        try {
          stationsData = JSON.parse(stationsEl.textContent) || [];
        } catch (e) {}
      }

      var najvise = parseInt(okvir.dataset.najviseZ, 10) || 17;
      var karta = L.map(platno, { scrollWheelZoom: true });
      dodajKontroleKarte(karta, platno);
      var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA,
        maxZoom: najvise,
        attribution: zaslugeKarte(okvir)
      });

      var promasaja = 0;
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      dodajPodloge(karta, sloj);

      var znacajke = znacajkeToka(geoData);
      var crte = znacajke.filter(jeCrta);
      var ostalo = znacajke.filter(function (f) { return !jeCrta(f); });
      var tok = slojToka(okvir, crte).addTo(karta);
      var oznake = slojOznaka(ostalo).addTo(karta);
      var postaje = dodajPostaje(karta, stationsData);
      namjestiObuhvat(karta, tok, oznake, postaje);
    });
  });
})();

// Karta svih vodomjernih postaja i vodotoka (Faza 2)
(function () {
  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;

    document.querySelectorAll('.karta-sve-postaje').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      if (!platno || !okvir.dataset.plocice) return;

      var geoEl = okvir.querySelector('.karta-geometrija-podaci');
      var stationsEl = okvir.querySelector('.karta-postaje-podaci');

      var geoData = null;
      if (geoEl) {
        try {
          geoData = JSON.parse(geoEl.textContent);
        } catch (e) {}
      }

      var stationsData = [];
      if (stationsEl) {
        try {
          stationsData = JSON.parse(stationsEl.textContent) || [];
        } catch (e) {}
      }

      var najvise = parseInt(okvir.dataset.najviseZ, 10) || 17;
      var karta = L.map(platno, { scrollWheelZoom: true });
      dodajKontroleKarte(karta, platno);
      var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA,
        maxZoom: najvise,
        attribution: zaslugeKarte(okvir)
      });

      var promasaja = 0;
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      dodajPodloge(karta, sloj);

      var allBounds = L.latLngBounds();

      // Crtanje riječnih tokova i stacionaža (rkm)
      if (geoData) {
        var rijekeSloj = L.geoJSON(geoData, {
          style: function (feat) {
            if (feat.geometry.type === 'LineString' || feat.geometry.type === 'MultiLineString') {
              return {
                color: '#0284c7',
                weight: 4,
                opacity: 0.85,
                className: 'rijeka-linija'
              };
            }
          },
          pointToLayer: function (feat, latlng) {
            if (feat.properties && feat.properties.tip === 'rkm') {
              var marker = L.circleMarker(latlng, {
                radius: 3,
                fillColor: '#ffffff',
                color: '#0369a1',
                weight: 1.5,
                opacity: 0.9,
                fillOpacity: 0.9
              });
              var oznaka = feat.properties.oznaka || ('rkm ' + feat.properties.rkm);
              marker.bindTooltip(escapeHtml(oznaka), {
                permanent: false,
                direction: 'top',
                className: 'rkm-tooltip'
              });
              return marker;
            }
            return L.marker(latlng);
          },
          onEachFeature: function (feat, layer) {
            if (feat.properties && (feat.geometry.type === 'LineString' || feat.geometry.type === 'MultiLineString')) {
                var naziv = feat.properties.naziv || feat.properties.name || 'Vodotok';
              layer.bindPopup('<strong>' + escapeHtml(naziv) + '</strong>' +
                (feat.properties.stacionaza_napomena ? '<br>' + escapeHtml(feat.properties.stacionaza_napomena) : ''));
            }
          }
        }).addTo(karta);

        var rBounds = rijekeSloj.getBounds();
        if (rBounds.isValid()) {
          allBounds.extend(rBounds);
        }
      }

      // Crtanje vodomjernih postaja s pragovima obrane
      var markerGroup = L.featureGroup();
      stationsData.forEach(function (st) {
        if (typeof st.lat !== 'number' || typeof st.lon !== 'number') return;
        var stMarker = L.marker([st.lat, st.lon], { icon: stvoriLetvaIkonu() });

        var popupHtml = stationMapPopup(st);

        stMarker.bindPopup(popupHtml);
        markerGroup.addLayer(stMarker);
        allBounds.extend([st.lat, st.lon]);
      });
      markerGroup.addTo(karta);

      // Centriranje i zumiranje prema svim postajama i rijekama
      if (allBounds.isValid()) {
        karta.fitBounds(allBounds, { padding: [35, 35] });
      } else {
        karta.setView([45.5, 18.2], 8);
      }

    });
  });
})();

// Karta-birač: klik na kartu označi mjesto prijave s terena i upiše
// koordinate u obrazac; „Moj položaj” uzme GPS s telefona. Bez pločica
// karta je prazna, ali se koordinate i dalje mogu upisati ručno.
(function () {
  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-izbor').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var lat = parseFloat(okvir.dataset.lat), lon = parseFloat(okvir.dataset.lon);
      var uLat = document.getElementById('lat'), uLon = document.getElementById('lon');
      if (!platno || !uLat || !uLon) return;
      if (isNaN(lat) || isNaN(lon)) { lat = 45.55; lon = 18.7; }
      var karta = L.map(platno).setView([lat, lon], okvir.dataset.oznaceno ? 15 : 11);
      dodajKontroleKarte(karta, platno, { lokacija: false });
      if (okvir.dataset.plocice) {
        var promasaja = 0;
        var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA, maxZoom: parseInt(okvir.dataset.najviseZ, 10) || 17, attribution: zaslugeKarte(okvir) });
        sloj.on('tileerror', function () {
          if (++promasaja < 3) return;
          var poruka = okvir.querySelector('.karta-bez-mreze');
          if (poruka) poruka.hidden = false;
        });
        sloj.addTo(karta);
        dodajPodloge(karta, sloj);
      }
      var tocka = null;
      function postavi(la, lo, zumiraj) {
        if (tocka) tocka.setLatLng([la, lo]); else tocka = L.marker([la, lo], { draggable: true }).addTo(karta).on('dragend', function (e) { var p = e.target.getLatLng(); postavi(p.lat, p.lng, false); });
        uLat.value = la.toFixed(6); uLon.value = lo.toFixed(6);
        if (zumiraj) karta.setView([la, lo], Math.max(karta.getZoom(), 15));
      }
      if (okvir.dataset.oznaceno) postavi(lat, lon, false);
      karta.on('click', function (e) { postavi(e.latlng.lat, e.latlng.lng, false); });
      function izPolja() {
        var la = parseFloat(uLat.value.replace(',', '.')), lo = parseFloat(uLon.value.replace(',', '.'));
        if (!isNaN(la) && !isNaN(lo)) postavi(la, lo, true);
        else if (tocka && !uLat.value.trim() && !uLon.value.trim()) { karta.removeLayer(tocka); tocka = null; }
      }
      uLat.addEventListener('change', izPolja); uLon.addEventListener('change', izPolja);
      var gps = document.getElementById('gps');
      if (gps) gps.addEventListener('click', function () {
        if (!navigator.geolocation) { alert('Uređaj ne daje položaj.'); return; }
        navigator.geolocation.getCurrentPosition(function (poz) { postavi(poz.coords.latitude, poz.coords.longitude, true); }, function () { alert('Položaj nije dostupan; označi mjesto na karti.'); }, { enableHighAccuracy: true, timeout: 10000 });
      });
      var ocisti = document.getElementById('ocisti-tocku');
      if (ocisti) ocisti.addEventListener('click', function () { if (tocka) { karta.removeLayer(tocka); tocka = null; } uLat.value = ''; uLon.value = ''; });
    });
  });
})();

// Tablice na uskom zaslonu. Vodoravno listanje unutar stranice znači da se
// pola tablice nikad ne vidi — prst ne zna koji klizač hvata, a dežurni ne
// zna da desno još nešto piše. Zato se tablica koja ne stane razlaže u
// kartice: svaki redak postaje blok, a naslov stupca ide uz vrijednost.
//
// Koje su to tablice ne pogađa se po broju stupaca nego mjeri: usporedi se
// širina tablice sa širinom okvira. Tablica od tri kratka stupca ostaje
// tablica i na telefonu, jer ondje je ona čitljivija.
(function () {
  var PRAG = 700;          // ispod ove širine prozora se uopće razmatra
  var NAJUZI_STUPAC = 110; // uži stupac lomi svaku vrijednost u nekoliko redaka

  // Naslov stupca uz svaku vrijednost. Uzima se iz zaglavlja, pa se ne mora
  // ponavljati u svakom predlošku — tablica ih ima trideset i četiri.
  function oznaci(tab) {
    if (tab.dataset.stupciOznaceni) return;
    var glave = [].map.call(tab.querySelectorAll('thead th'), function (th) {
      return th.textContent.trim().replace(/\s+/g, ' ');
    });
    if (!glave.length) return;
    [].forEach.call(tab.querySelectorAll('tbody tr'), function (tr) {
      [].forEach.call(tr.children, function (td, i) {
        if (td.hasAttribute('data-stupac') || td.colSpan > 1) return;
        if (glave[i]) td.setAttribute('data-stupac', glave[i]);
      });
    });
    tab.dataset.stupciOznaceni = '1';
  }

  function slozi() {
    [].forEach.call(document.querySelectorAll('.table-responsive'), function (okvir) {
      var tab = okvir.querySelector('table');
      if (!tab) return;
      // Mjeri se bez slaganja, inače tablica uvijek stane.
      okvir.classList.remove('tablica-kartice');
      // Prelijevanje nije jedini način da tablica postane nečitljiva: pet
      // stupaca u 375 točaka "stane" tako da svaku ćeliju slomi u visoki
      // uski stupac. Zato se gleda i koliko prostora ostaje po stupcu.
      var stupaca = tab.querySelectorAll('thead th').length || 1;
      // skrivena tablica ima širinu nula; nju se ne dira
      if (!okvir.clientWidth) return;
      var neStane = tab.scrollWidth > okvir.clientWidth + 1 ||
        okvir.clientWidth / stupaca < NAJUZI_STUPAC;
      if (neStane && window.innerWidth <= PRAG) {
        oznaci(tab);
        okvir.classList.add('tablica-kartice');
      }
    });
  }

  document.addEventListener('DOMContentLoaded', slozi);
  // Listanje mijenja tablice bez novog učitavanja stranice, pa se slaganje
  // mora ponoviti nad onim što je upravo umetnuto.
  document.addEventListener('gocop:sadrzaj', slozi);
  var cekaj;
  window.addEventListener('resize', function () {
    clearTimeout(cekaj);
    cekaj = setTimeout(slozi, 150);
  });
})();

// Listanje bez ponovnog učitavanja stranice. Klik na listač dohvati istu
// stranicu i zamijeni samo popis; ostatak — graf, presjek korita, karta —
// ostaje netaknut, a pogled ne odskače na vrh.
//
// Nadogradnja, ne uvjet: poveznice listača su obične poveznice i bez skripte
// rade kao i dosad. Zato ovdje nema ni HTMX-a ni sličnog: sve što treba stane
// u tridesetak redaka, a program mora raditi i offline i bez skripte.
(function () {
  var uTijeku = null;

  function zamijeni(okvir, url) {
    var kljuc = okvir.getAttribute('data-listanje');
    if (uTijeku) uTijeku.abort();
    uTijeku = typeof AbortController !== 'undefined' ? new AbortController() : null;
    okvir.setAttribute('aria-busy', 'true');
    var gotovo = window.odziv.traka();

    fetch(url, {
      credentials: 'same-origin',
      headers: { 'X-Listanje': kljuc },
      signal: uTijeku ? uTijeku.signal : undefined
    })
      .then(function (o) {
        if (!o.ok) throw new Error(o.status);
        return o.text();
      })
      .then(function (tekst) {
        var doc = new DOMParser().parseFromString(tekst, 'text/html');
        var novi = doc.querySelector('[data-listanje="' + kljuc + '"]');
        if (!novi) throw new Error('nema popisa u odgovoru');
        okvir.innerHTML = novi.innerHTML;
        okvir.removeAttribute('aria-busy');
        gotovo();
        try { history.pushState({ listanje: kljuc }, '', url); } catch (e) { /* file:// */ }
        document.dispatchEvent(new CustomEvent('gocop:sadrzaj', { detail: { okvir: okvir } }));
        // Ako je popis iznad vidljivog dijela — dogodi se kad zadnja stranica
        // ima manje redaka — vrati ga u pogled. Inače se ne dira ništa.
        if (okvir.getBoundingClientRect().top < 0) {
          okvir.scrollIntoView({ block: 'start' });
        }
      })
      .catch(function (e) {
        if (e && e.name === 'AbortError') return;
        window.odziv.idi(url); // pa neka radi kao i bez skripte
      });
  }

  document.addEventListener('click', function (e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var a = e.target.closest && e.target.closest('.pager a[href]');
    if (!a) return;
    var okvir = a.closest('[data-listanje]');
    if (!okvir || !window.fetch || !window.DOMParser) return;
    e.preventDefault();
    zamijeni(okvir, a.getAttribute('href'));
  });

  // Natrag i naprijed moraju vratiti stranicu koja je bila. Popis se dohvaća
  // iznova jer se u međuvremenu mogao promijeniti.
  window.addEventListener('popstate', function () { window.odziv.ponovno(); });
})();


// Brisanje letve. Jedan „jeste li sigurni" ovdje nije dovoljan: letva nosi
// pragove, kotu nule, ekstreme i veze na dionice, a očitanja upisana na njoj
// NEMAJU vezu s kaskadnim brisanjem — ostaju u bazi bez letve i više se ne mogu
// otvoriti. Zato se posljedice nabroje, pa se traži da se naziv upiše rukom.
(function () {
  document.addEventListener('submit', function (e) {
    var f = e.target;
    if (!f.hasAttribute || !f.hasAttribute('data-brisanje-letve')) return;

    var naziv = f.getAttribute('data-naziv') || '';
    var rawOcitanja = f.getAttribute('data-ocitanja');
    if (rawOcitanja === null || !/^\d+$/.test(rawOcitanja.trim())) {
      e.preventDefault();
      window.alert('Očitanja letve trenutačno se ne daju prebrojiti. Pokušaj ponovno.');
      return;
    }
    var ocitanja = parseInt(rawOcitanja.trim(), 10);
    var dionica = parseInt(f.getAttribute('data-dionice') || '0', 10);

    var posljedice = ['Brisanjem letve „' + naziv + '" nestaju:',
      '  · pragovi obrane i kota nule',
      '  · zabilježene krajnosti i povratni vodostaji'];
    if (dionica > 0) {
      posljedice.push('  · veza s ' + dionica + ' ' + uzBroj(dionica, 'dionicom', 'dionice', 'dionica') +
        ' — ondje letva više neće biti mjerodavna');
    }
    if (ocitanja > 0) {
      posljedice.push('');
      posljedice.push(ocitanja + ' ' + uzBroj(ocitanja, 'očitanje upisano', 'očitanja upisana', 'očitanja upisanih') + ' na ovoj letvi NEĆE se obrisati,');
      posljedice.push(uzBroj(ocitanja, 'ali ostaje', 'ali ostaju', 'ali ostaju') + ' bez letve i više se neće moći otvoriti.');
    }
    posljedice.push('');
    posljedice.push('Zapis ostaje u povijesti verzija i može se vratiti.');
    if (f.hasAttribute('data-necitljivo')) {
      posljedice.push('Dio koji se ne da pročitati neće ostati ni u povijesti izmjena.');
    }

    if (!window.confirm(posljedice.join('\n'))) {
      e.preventDefault();
      return;
    }
    var upisano = window.prompt('Za potvrdu upiši naziv letve točno ovako:\n\n' + naziv);
    if (upisano === null) { e.preventDefault(); return; }
    if (upisano.trim() !== naziv) {
      e.preventDefault();
      window.alert('Naziv se ne poklapa — letva nije obrisana.');
    }
  });
})();

// Odabir retka u nizu iz arhive: kartica iznad pokazuje odabranu vrijednost,
// a ne samo posljednju. Dežurni tako vidi vodostaj, protok iz krivulje i kotu
// vode za bilo koji dan, bez računanja u glavi.
//
// Bez skripte se ne gubi ništa: kartica ostaje na posljednjoj vrijednosti, a
// sve vrijednosti i dalje stoje u tablici.
(function () {
  function polje(kartica, ime) {
    return kartica.querySelector('[data-polje="' + ime + '"]');
  }

  // Dijelovi kartice slažu se kao elementi s tekstom: oznaka visinskog
  // sustava i ostalo iz retka ulaze kao tekst, nikad kao HTML.
  function dio(oznaka, tekst, razred) {
    var el = document.createElement(oznaka);
    el.textContent = tekst;
    if (razred) { el.className = razred; }
    return el;
  }

  function dodaj(roditelj, dijelovi) {
    dijelovi.forEach(function (d) {
      roditelj.appendChild(typeof d === 'string' ? document.createTextNode(d) : d);
    });
  }

  function pisi(kartica, izvor) {
    var v = polje(kartica, 'vodostaj');
    if (v) { v.textContent = izvor.getAttribute('data-vodostaj') + ' cm'; }

    var kad = polje(kartica, 'kad');
    if (kad) { kad.textContent = izvor.getAttribute('data-kad') || ''; }

    var t = polje(kartica, 'tocnost');
    if (t) {
      t.textContent = izvor.getAttribute('data-tocnost') || '';
      t.hidden = !t.textContent;
      t.className = 'badge ' + (izvor.getAttribute('data-tocno') ? 'badge-area-admin' : 'badge-unknown');
    }

    var i = polje(kartica, 'izvor');
    if (i) { i.textContent = izvor.getAttribute('data-izvor') || ''; }

    var q = polje(kartica, 'protok');
    if (q) {
      var protok = izvor.getAttribute('data-protok');
      q.hidden = !protok;
      if (protok) {
        q.textContent = '';
        dodaj(q, ['protok ', dio('strong', protok + ' m³/s'), ' ', dio('span', 'iz krivulje', 'reg-card-sub')]);
        if (izvor.getAttribute('data-protok-izvan')) {
          dodaj(q, [' ', dio('span', 'izvan raspona krivulje', 'izvan-krivulje')]);
        }
      }
    }

    var k = polje(kartica, 'kote');
    if (k) {
      var kote = (izvor.getAttribute('data-kote') || '').split('|').filter(Boolean);
      k.textContent = '';
      kote.forEach(function (red, n) {
        var kota = red.split(' m ');
        var s = document.createElement('span');
        dodaj(s, ['kota vode ', dio('strong', kota[0] + ' m'), ' ', dio('span', kota[1] || '', 'reg-card-sub')]);
        dodaj(k, n ? [' ', s] : [s]);
      });
    }
  }

  function odaberi(redak) {
    var kartica = document.getElementById('stanje');
    if (!kartica || !redak) { return; }
    var bio = document.querySelector('.niz-redak.odabran');
    if (bio) { bio.classList.remove('odabran'); }
    if (bio === redak) {
      // ponovni klik vraća posljednju vrijednost
      pisi(kartica, kartica);
      kartica.classList.remove('odabrano');
      return;
    }
    redak.classList.add('odabran');
    pisi(kartica, redak);
    kartica.classList.add('odabrano');
  }

  document.addEventListener('click', function (e) {
    var redak = e.target.closest ? e.target.closest('.niz-redak') : null;
    if (redak) { odaberi(redak); }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Enter' && e.key !== ' ') { return; }
    var redak = e.target.closest ? e.target.closest('.niz-redak') : null;
    if (redak) { e.preventDefault(); odaberi(redak); }
  });
})();

// Traka napretka za dugi posao.
//
// Poslužitelj posao vrti u pozadini i javlja kako stoji na /poslovi/{id}.
// Stranica koja ga je pokrenula ispiše <div class="posao" data-posao="ID">
// i ovo je popuni: traka, čime se posao bavi, i dnevnik koji raste.
//
// Kad posao završi, ide se na odredište koje je posao sam odredio. Ako ga
// nema, ostaje se ovdje i vidi se ispis.
(function () {
  'use strict';

  var RAZMAK = 1000;

  function nacrtaj(okvir, s) {
    var traka = okvir.querySelector('.posao-traka-crta');
    var sto = okvir.querySelector('.posao-sto');
    var brojka = okvir.querySelector('.posao-brojka');
    var dnevnik = okvir.querySelector('.posao-dnevnik');

    if (traka) {
      if (s.postotak < 0) {
        okvir.classList.add('posao-neodredeno');
        traka.style.width = '100%';
      } else {
        okvir.classList.remove('posao-neodredeno');
        traka.style.width = s.postotak + '%';
      }
    }
    if (sto) { sto.textContent = s.sto || ''; }
    if (brojka) {
      var t = '';
      if (s.ukupno > 0) { t = s.gotovo + ' / ' + s.ukupno; }
      else if (s.postotak >= 0) { t = s.postotak + ' %'; }
      if (s.sekundi > 2) { t += (t ? ' · ' : '') + s.sekundi + ' s'; }
      brojka.textContent = t;
    }
    if (dnevnik && s.redci && s.redci.length) {
      var bio = dnevnik.scrollTop + dnevnik.clientHeight >= dnevnik.scrollHeight - 4;
      dnevnik.textContent = s.redci.join('\n');
      if (bio) { dnevnik.scrollTop = dnevnik.scrollHeight; }
    }
  }

  function zavrsi(okvir, s) {
    okvir.classList.remove('posao-neodredeno');
    okvir.classList.add(s.stanje === 'pao' ? 'posao-pao' : 'posao-gotov');
    var sto = okvir.querySelector('.posao-sto');
    if (sto) { sto.textContent = s.stanje === 'pao' ? (s.greska || 'posao je pao') : (s.sazetak || 'gotovo'); }
    if (!s.odrediste) { return; }
    if (s.stanje !== 'pao') {
      window.location.href = s.odrediste;
      return;
    }
    // I pali posao vodi na odredište: ondje greška stoji kao poruka, uz
    // gumb kojim se pokušava ponovno. Kratka stanka da se vidi crvena traka.
    setTimeout(function () { window.location.href = s.odrediste; }, 1500);
  }

  function prati(okvir) {
    var id = okvir.getAttribute('data-posao');
    if (!id || okvir.dataset.pracen === '1') { return; }
    okvir.dataset.pracen = '1';

    // Posao radi i kad se stranica zatvori; ovo je samo prozor u njega.
    var promasaja = 0;
    (function pitaj() {
      fetch('/poslovi/' + encodeURIComponent(id), { headers: { 'Accept': 'application/json' } })
        .then(function (o) {
          if (o.status === 404) { return { stanje: 'nepoznat' }; }
          if (!o.ok) { throw new Error(o.status); }
          return o.json();
        })
        .then(function (s) {
          if (s.stanje === 'nepoznat') {
            // Posao je istekao ili je poslužitelj u međuvremenu pokrenut
            // iznova; osvježavanje stranice pokaže zatečeno stanje.
            okvir.classList.add('posao-pao');
            var sto = okvir.querySelector('.posao-sto');
            if (sto) { sto.textContent = 'posao se više ne prati — osvježi stranicu da vidiš kako je prošlo'; }
            return;
          }
          promasaja = 0;
          nacrtaj(okvir, s);
          if (s.stanje === 'traje') { setTimeout(pitaj, RAZMAK); return; }
          zavrsi(okvir, s);
        })
        .catch(function () {
          // Kratak prekid mreže ne znači da je posao pao; odustaje se tek
          // nakon nekoliko promašaja zaredom.
          promasaja++;
          if (promasaja < 10) { setTimeout(pitaj, RAZMAK * 2); return; }
          var sto = okvir.querySelector('.posao-sto');
          if (sto) { sto.textContent = 'veza s poslužiteljem je prekinuta — osvježi stranicu'; }
        });
    })();
  }

  function pokreni() {
    var okviri = document.querySelectorAll('[data-posao]');
    for (var i = 0; i < okviri.length; i++) { prati(okviri[i]); }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', pokreni);
  } else {
    pokreni();
  }
})();

// Vrata arhive: okvir o zatečenom nizu se puni čim se zna koji je niz.
//
// Naziv datoteke rijetko kaže kojoj letvi pripada, pa čovjek letvu, izvor i
// vrstu upisuje rukom. Poslužitelj dotad ne zna što taj niz već ima u stablu,
// a to je baš ono što treba vidjeti prije upisa. Ovo ga pita čim se polje
// promijeni, bez ponovnog učitavanja stranice — inače bi se gubilo ono što je
// upravo utipkano.
(function () {
  'use strict';

  var POLJA = ['letva', 'sliv', 'izvor', 'velicina', 'vrsta'];

  function pripremi() {
    var forma = document.querySelector('form[action="/administracija/uvoz-niza/upisi"]');
    var okvir = document.getElementById('zatecen-okvir');
    if (!forma || !okvir) { return; }

    var uTijeku = null;
    function pitaj() {
      var letva = forma.elements['letva'];
      if (!letva || !letva.value.trim()) { okvir.innerHTML = ''; return; }
      if (uTijeku) { uTijeku.abort(); }
      var prekid = new AbortController();
      uTijeku = prekid;
      fetch('/administracija/uvoz-niza/zatecen', {
        method: 'POST',
        body: new FormData(forma),
        signal: prekid.signal
      })
        .then(function (o) { if (!o.ok) throw new Error(o.status); return o.text(); })
        .then(function (html) { okvir.innerHTML = html; uTijeku = null; })
        .catch(function (e) {
          // prekinut novim upitom: okvir puni taj upit
          if (e && e.name === 'AbortError') return;
          okvir.innerHTML = '<p class="reading-meta">Nije provjereno što arhiva već ima za ovaj niz. Provjeri vezu i promijeni polje ponovno.</p>';
        });
    }

    POLJA.forEach(function (ime) {
      var polje = forma.elements[ime];
      if (polje) { polje.addEventListener('change', pitaj); }
    });

    // Zamjena koja odnosi vrijednosti kojih u datoteci nema traži potvrdu.
    // Osvježi pregled ništa ne upisuje, pa se uz njega ne pita.
    forma.addEventListener('submit', function (e) {
      if (e.submitter && e.submitter.getAttribute('formaction')) { return; }
      var zamjena = forma.querySelector('input[name="nacin"][value="zamijeni"]:checked');
      var upozorenje = okvir.querySelector('[data-potvrda-zamjene]');
      if (zamjena && upozorenje && !window.confirm(upozorenje.getAttribute('data-potvrda-zamjene'))) {
        e.preventDefault();
      }
    });
    // Prvi put odmah, za slučaj da naziv datoteke već sve kazuje.
    if (!okvir.innerHTML.trim()) { pitaj(); }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', pripremi);
  } else {
    pripremi();
  }
})();

// Karta slivova: poligoni slivova, tokovi rijeka, vodomjerne postaje i
// kvazi-kišomjeri po visinskim pojasima. U načinu premještanja točke se vuku, a spremaju se odjednom.
(function () {
  var bojePojasa = [
    [/^ravnica/, '#2e7d32'],
    [/^pobrđe/, '#9e9d24'],
    [/^1000/, '#ef6c00'],
    [/^>1500/, '#6a1b9a']
  ];
  function bojaPojasa(pojas) {
    for (var i = 0; i < bojePojasa.length; i++) if (bojePojasa[i][0].test(pojas || '')) return bojePojasa[i][1];
    return '#455a64';
  }

  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-slivovi').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var tockeEl = okvir.querySelector('.karta-tocke-podaci');
      if (!platno || !tockeEl || !okvir.dataset.plocice) return;
      var tocke = [];
      try { tocke = JSON.parse(tockeEl.textContent) || []; } catch (e) { return; }
      function jsonIz(sel) {
        var el = okvir.querySelector(sel);
        if (!el) return null;
        try { return JSON.parse(el.textContent); } catch (e) { return null; }
      }
      var rijeke = jsonIz('.karta-geometrija-podaci');
      var slivovi = jsonIz('.karta-slivovi-podaci');
      var postaje = jsonIz('.karta-postaje-podaci') || [];

      var karta = L.map(platno, { scrollWheelZoom: true });
      dodajKontroleKarte(karta, platno);
      var promasaja = 0;
      var sloj = L.tileLayer(okvir.dataset.plocice, { referrerPolicy: UPUCIVAC_PLOCICA, maxZoom: parseInt(okvir.dataset.najviseZ, 10) || 17, attribution: zaslugeKarte(okvir) });
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      dodajPodloge(karta, sloj);
      var obuhvat = L.latLngBounds();

      // slivovi: prozirne plohe, svaka svoje boje
      var slojSlivova = null;
      if (slivovi) {
        // međuslivovi su plavi (boja iz tokena --karta-sliv, preko razreda), a oznaka A–O
        // stoji stalno na sredini poligona (goCOP-m3, 17e · Registri, 6d)
        var oznakeSlivova = L.layerGroup();
        slojSlivova = L.geoJSON(slivovi, {
          style: function () {
            return { weight: 1.5, opacity: 0.8, fillOpacity: 0.08, className: 'kis-sliv' };
          },
          onEachFeature: function (feat, layer) {
            var p = feat.properties || {};
            if (p.oznaka && layer.getBounds && layer.getBounds().isValid()) {
              oznakeSlivova.addLayer(L.marker(layer.getBounds().getCenter(), {
                interactive: false, keyboard: false,
                icon: L.divIcon({ className: 'kis-sliv-oznaka-omotac', html: '<span class="kis-sliv-oznaka">' + escapeHtml(p.oznaka) + '</span>', iconSize: [22, 22], iconAnchor: [11, 11] })
              }));
            }
            var tekst = '<strong>' + escapeHtml((p.oznaka ? p.oznaka + ' · ' : '') + (p.naziv || 'Međusliv')) + '</strong>' +
              (p.km2 ? '<br><small>' + Math.round(p.km2).toLocaleString('hr-HR') + ' km²</small>' : '');
            layer.bindTooltip(tekst, { sticky: true });
          }
        }).addTo(karta);
        oznakeSlivova.addTo(karta);
        if (slojSlivova.getBounds().isValid()) obuhvat.extend(slojSlivova.getBounds());
        var preklopnik = okvir.parentElement.querySelector('.karta-slivovi-preklopnik');
        if (preklopnik) preklopnik.addEventListener('change', function () {
          if (preklopnik.checked) { slojSlivova.addTo(karta); oznakeSlivova.addTo(karta); }
          else { karta.removeLayer(slojSlivova); karta.removeLayer(oznakeSlivova); }
        });
      }

      // tokovi rijeka, bez oznaka rkm da karta ostane čitka
      if (rijeke) {
        L.geoJSON(rijeke, {
          filter: function (feat) { return feat.geometry && (feat.geometry.type === 'LineString' || feat.geometry.type === 'MultiLineString'); },
          style: function () { return { color: '#0284c7', weight: 3, opacity: 0.85 }; },
          onEachFeature: function (feat, layer) {
            var naziv = (feat.properties && (feat.properties.naziv || feat.properties.name)) || 'Vodotok';
            layer.bindTooltip(escapeHtml(naziv), { sticky: true });
          }
        }).addTo(karta);
      }

      // vodomjerne postaje: mali kvadrati, da se razlikuju od kišomjera
      var slojPostaja = L.layerGroup().addTo(karta);
      postaje.forEach(function (st) {
        if (typeof st.lat !== 'number' || typeof st.lon !== 'number') return;
        var m = L.marker([st.lat, st.lon], { icon: L.divIcon({ className: 'kis-letva-omotac', html: '<div class="kis-letva"></div>', iconSize: [12, 12], iconAnchor: [6, 6] }) });
        m.bindTooltip(escapeHtml(st.name), { direction: 'top', offset: [0, -6] });
        m.bindPopup('<div class="karta-popup"><div class="karta-popup-naslov"><a href="' + escapeHtml(st.detail_url) + '">' + escapeHtml(st.name) + '</a></div>' +
          (st.stationing ? '<div class="karta-popup-opis">' + escapeHtml(st.stationing) + '</div>' : '') +
          (st.country ? '<div class="karta-popup-sitno">' + escapeHtml(st.country) + '</div>' : '') + '</div>');
        slojPostaja.addLayer(m);
      });
      var preklopnikPostaja = okvir.parentElement.querySelector('.karta-postaje-preklopnik');
      if (preklopnikPostaja) preklopnikPostaja.addEventListener('change', function () {
        if (preklopnikPostaja.checked) slojPostaja.addTo(karta); else karta.removeLayer(slojPostaja);
      });

      // kišomjeri: obojeni krugovi, u načinu premještanja se vuku
      var markeri = {};
      var izvorni = {};
      var uPremjestanju = false;
      tocke.forEach(function (t) {
        var stvarni = t.vrsta === 'stvarni';
        // stvarni kišomjer je puna točka (boja iz tokena), izvedena prazna s rubom boje pojasa
        var boja = stvarni ? 'var(--karta-kisomjer)' : (t.aktivan ? bojaPojasa(t.pojas) : 'var(--karta-neaktivno)');
        var ikona = L.divIcon({
          className: 'kis-tocka-omotac',
          html: '<div class="kis-tocka' + (stvarni ? ' kis-stvarni' : '') + (t.aktivan ? '' : ' kis-tocka-neaktivna') + '" style="--c:' + boja + '"></div>',
          iconSize: [18, 18], iconAnchor: [9, 9]
        });
        var m = L.marker([t.lat, t.lon], { icon: ikona, draggable: false, zIndexOffset: 1000 });
        var opis = '<div class="karta-popup"><div class="karta-popup-naslov"><a href="/slivovi/kisomjer/' + encodeURIComponent(t.code) + '">' + escapeHtml(t.naziv) + '</a></div>' +
          '<div class="karta-popup-opis">' + escapeHtml((t.sliv ? 'međusliv ' + t.sliv + ' · ' : '') +
            (stvarni ? 'pravi kišomjer' + (t.izvor ? ' · ' + t.izvor : '') + (t.korak ? ' · ' + t.korak : '') : 'izvedena točka' + (t.pojas ? ' · ' + t.pojas : ''))) + '</div>' +
          '<div class="karta-popup-prognoza' + (t.u_prognozi ? ' da' : '') + '">' + (t.u_prognozi ? '✓ u prognozi' : 'ne ulazi u prognozu') + '</div>' +
          '<div class="karta-popup-sitno">' +
            (typeof t.visina === 'number' ? Math.round(t.visina) + ' m n. m.' : '') +
            (typeof t.km2 === 'number' ? ' · ' + Math.round(t.km2).toLocaleString('hr-HR') + ' km²' : '') +
            (typeof t.tezina === 'number' ? ' · težina ' + t.tezina.toFixed(3) : '') +
            (t.aktivan ? '' : ' · neaktivna') +
          '</div>' +
          '<div class="kis-koord karta-popup-sitno">' + t.lat.toFixed(4) + ', ' + t.lon.toFixed(4) + '</div>' +
          (t.edit_url ? '<div class="karta-popup-radnje"><a href="' + escapeHtml(t.edit_url) + '" class="karta-popup-gumb">Uredi točku</a></div>' : '') +
          '</div>';
        m.bindPopup(opis);
        m.bindTooltip(escapeHtml(t.naziv), { direction: 'top', offset: [0, -8] });
        m.on('dragend', function () {
          var p = m.getLatLng();
          if (editorStatus) editorStatus.textContent = t.naziv + ' → ' + p.lat.toFixed(4) + ', ' + p.lng.toFixed(4) + ' (' + brojPremjestenih() + ' premješteno)';
        });
        m.addTo(karta);
        markeri[t.code] = m;
        izvorni[t.code] = L.latLng(t.lat, t.lon);
        obuhvat.extend([t.lat, t.lon]);
      });

      if (obuhvat.isValid()) karta.fitBounds(obuhvat, { padding: [25, 25] }); else karta.setView([46.2, 16.5], 7);

      // premještanje: isti gumbi kao kod toka rijeke
      var sekcija = okvir.closest('.detail-section') || okvir.parentElement;
      var btnUredi = sekcija.querySelector('.karta-uredi-btn');
      var btnSpremi = sekcija.querySelector('.karta-spremi-btn');
      var btnPonisti = sekcija.querySelector('.karta-ponisti-btn');
      var btnOdustani = sekcija.querySelector('.karta-odustani-btn');
      var editorTraka = sekcija.querySelector('.karta-editor-traka');
      var editorStatus = sekcija.querySelector('.karta-editor-status');
      if (!btnUredi) return;

      function premjestene() {
        var out = [];
        Object.keys(markeri).forEach(function (code) {
          var p = markeri[code].getLatLng(), i = izvorni[code];
          if (Math.abs(p.lat - i.lat) > 1e-7 || Math.abs(p.lng - i.lng) > 1e-7) out.push({ code: code, lat: Math.round(p.lat * 1e6) / 1e6, lon: Math.round(p.lng * 1e6) / 1e6 });
        });
        return out;
      }
      function brojPremjestenih() { return premjestene().length; }
      function vratiSve() { Object.keys(markeri).forEach(function (code) { markeri[code].setLatLng(izvorni[code]); }); }
      function pokreni() {
        uPremjestanju = true;
        okvir.classList.add('u-uredjivanju');
        Object.keys(markeri).forEach(function (code) { markeri[code].dragging.enable(); markeri[code].closePopup(); });
        btnUredi.style.display = 'none';
        if (btnSpremi) btnSpremi.style.display = '';
        if (btnPonisti) btnPonisti.style.display = '';
        if (btnOdustani) btnOdustani.style.display = '';
        if (editorTraka) editorTraka.style.display = 'flex';
        if (editorStatus) editorStatus.textContent = 'Točaka na karti: ' + Object.keys(markeri).length;
      }
      function zaustavi() {
        uPremjestanju = false;
        okvir.classList.remove('u-uredjivanju');
        Object.keys(markeri).forEach(function (code) { markeri[code].dragging.disable(); });
        btnUredi.style.display = '';
        if (btnSpremi) btnSpremi.style.display = 'none';
        if (btnPonisti) btnPonisti.style.display = 'none';
        if (btnOdustani) btnOdustani.style.display = 'none';
        if (editorTraka) editorTraka.style.display = 'none';
      }
      btnUredi.addEventListener('click', pokreni);
      if (btnOdustani) btnOdustani.addEventListener('click', function () { vratiSve(); zaustavi(); });
      if (btnPonisti) btnPonisti.addEventListener('click', function () {
        vratiSve();
        if (editorStatus) editorStatus.textContent = 'Sve točke vraćene na spremljene položaje.';
      });
      if (btnSpremi) btnSpremi.addEventListener('click', function () {
        var promjene = premjestene();
        if (!promjene.length) { zaustavi(); return; }
        btnSpremi.disabled = true;
        btnSpremi.textContent = 'Spremanje…';
        fetch('/api/slivovi/kisomjer/polozaji', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ tocke: promjene })
        }).then(function (res) {
          return res.text().then(function (txt) {
            if (!res.ok) throw new Error(txt || ('HTTP ' + res.status));
            try { return JSON.parse(txt); } catch (e) { return {}; }
          });
        }).then(function (data) {
          promjene.forEach(function (p) { izvorni[p.code] = L.latLng(p.lat, p.lon); });
          zaustavi();
          if (editorStatus) editorStatus.textContent = data.message || 'Spremljeno.';
          alert(data.message || 'Položaji su spremljeni.');
        }).catch(function (err) {
          alert('Greška pri spremanju položaja: ' + err.message);
        }).finally(function () {
          btnSpremi.disabled = false;
          btnSpremi.textContent = 'Spremi položaje';
        });
      });
    });
  });
})();

// Karta teritorijalnih jedinica: prikazuje granice županija Republike Hrvatske
(function () {
  document.addEventListener('DOMContentLoaded', function () {
    if (typeof L === 'undefined') return;
    document.querySelectorAll('.karta-teritorij').forEach(function (okvir) {
      var platno = okvir.querySelector('.karta-platno');
      var geoEl = okvir.querySelector('.karta-zupanije-podaci');
      if (!platno || !geoEl) return;

      var geoData = null;
      try {
        geoData = JSON.parse(geoEl.textContent);
      } catch (e) {
        return;
      }
      if (!geoData) return;

      var najvise = parseInt(okvir.dataset.najviseZ, 10) || 17;
      var karta = L.map(platno);
      var fsSekcija = okvir.closest('.karta-teritorij-sekcija') || okvir;
      dodajKontroleKarte(karta, platno, { fullscreenTarget: fsSekcija });
      var plociceUrl = okvir.dataset.plocice || 'https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png';
      var sloj = L.tileLayer(plociceUrl, { referrerPolicy: UPUCIVAC_PLOCICA,
        maxZoom: najvise,
        attribution: zaslugeKarte(okvir, '© OpenStreetMap suradnici')
      });

      var promasaja = 0;
      sloj.on('tileerror', function () {
        if (++promasaja < 3) return;
        var poruka = okvir.querySelector('.karta-bez-mreze');
        if (poruka) poruka.hidden = false;
        okvir.classList.add('karta-prazna');
      });
      sloj.addTo(karta);
      var podloge = podlogeKarte(sloj);

      // 1. Z-Index panes: Županije ispod (390), Gradovi i Općine iznad (450)
      if (!karta.getPane('zupanijePane')) {
        var zp = karta.createPane('zupanijePane');
        zp.style.zIndex = 390;
      }
      if (!karta.getPane('gradoviPane')) {
        var gp = karta.createPane('gradoviPane');
        gp.style.zIndex = 450;
      }
      if (!karta.getPane('opcinePane')) {
        var op = karta.createPane('opcinePane');
        op.style.zIndex = 450;
      }
      if (!karta.getPane('naseljaPane')) {
        var np = karta.createPane('naseljaPane');
        np.style.zIndex = 500;
      }

      // Boje za županije
      var paleta = [
        '#2563eb', '#0891b2', '#059669', '#d97706', '#dc2626',
        '#7c3aed', '#4f46e5', '#0284c7', '#16a34a', '#ea580c',
        '#9333ea', '#c026d3', '#e11d48', '#0d9488', '#65a30d',
        '#ca8a04', '#b91c1c', '#6d28d9', '#1d4ed8', '#047857', '#3b82f6'
      ];

      function bojaZupanije(id) {
        if (!id) return paleta[0];
        return paleta[(id - 1) % paleta.length];
      }

      var zupanijeLayers = {}; // county_id -> { layer, props, name }
      var muniLayers = {};     // muni_id -> { id, name, type, isGrad, countyId, layer, active }
      var munisByCounty = {};  // county_id -> [ muniItem, ... ]

      var zupanijeSloj = L.geoJSON(geoData, {
        pane: 'zupanijePane',
        style: function (feat) {
          var boja = bojaZupanije(feat.properties.id);
          return {
            color: boja,
            weight: 2.2,
            opacity: 0.9,
            fillColor: boja,
            fillOpacity: 0.10,
            className: 'zupanija-poligon'
          };
        },
        onEachFeature: function (feat, layer) {
          var p = feat.properties || {};
          var naziv = p.name || 'Županija';
          var sjediste = p.seat || '';
          var zupan = p.prefect || '';
          var stanovnistvo = p.population ? Number(p.population).toLocaleString('hr-HR') : '';
          var povrsina = p.area_sqkm ? Number(p.area_sqkm).toLocaleString('hr-HR') + ' km²' : '';
          var gradovi = p.num_cities || 0;
          var opcine = p.num_opcine || 0;
          var id = p.id || 0;

          zupanijeLayers[id] = { layer: layer, props: p, name: naziv, id: id };

          // Klik na županiju odabire tu županiju u izborniku i sortira njene gradove i općine
          layer.on('click', function () {
            odaberiZupaniju(id, false);
          });

          layer.bindTooltip('<strong>' + escapeHtml(naziv) + '</strong>' +
            (sjediste ? '<br><small>Sjedište: ' + escapeHtml(sjediste) + '</small>' : ''), {
            sticky: true,
            className: 'zupanija-tooltip'
          });

          layer.on('mouseover', function () {
            this.setStyle({
              weight: 3.5,
              fillOpacity: 0.25
            });
          });
          layer.on('mouseout', function () {
            zupanijeSloj.resetStyle(this);
          });

          var popupHtml = '<div class="karta-popup sirok karta-zupanija-popup sloj-zupanije">' +
            '<div class="karta-popup-naslov s-crtom"><span>' +
            escapeHtml(naziv) +
            (p.code ? ' <span class="karta-popup-sitno">(' + escapeHtml(p.code) + ')</span>' : '') +
            '</span></div>' +
            (sjediste ? '<div class="karta-popup-red"><strong>Sjedište:</strong> ' + escapeHtml(sjediste) + '</div>' : '') +
            (zupan ? '<div class="karta-popup-red"><strong>Župan:</strong> ' + escapeHtml(zupan) + '</div>' : '') +
            (stanovnistvo ? '<div class="karta-popup-red"><strong>Stanovništvo:</strong> ' + escapeHtml(stanovnistvo) + '</div>' : '') +
            (povrsina ? '<div class="karta-popup-red"><strong>Površina:</strong> ' + escapeHtml(povrsina) + '</div>' : '') +
            '<div class="karta-popup-red karta-popup-opis">' +
            'Gradova: <strong>' + gradovi + '</strong> · Općina: <strong>' + opcine + '</strong>' +
            '</div>' +
            '<div class="karta-popup-radnje">' +
            '<button type="button" class="karta-popup-gumb btn-otvori-jedinice-zupanije" data-cid="' + id + '">Upravljaj gradovima i općinama (' + (gradovi + opcine) + ')</button>' +
            '<div class="karta-popup-radnje-red">' +
            (id ? '<a href="/territories?tab=municipalities&county_id=' + id + '" class="karta-popup-gumb sporedni">Tablica</a>' : '') +
            (id ? '<a href="/territories/counties/' + id + '" class="karta-popup-gumb sporedni">Detalji</a>' : '') +
            '</div>' +
            '</div>' +
            '</div>';

          layer.bindPopup(popupHtml);
        }
      }).addTo(karta);

      var bounds = zupanijeSloj.getBounds();
      if (bounds.isValid()) {
        karta.fitBounds(bounds, { padding: [20, 20] });
      } else {
        karta.setView([44.5, 16.5], 7);
      }

      // Slojevi za gradove i općine
      var gradoviSloj = null;
      var opcineSloj = null;
      var layerControl = null;

      var chkZup = document.getElementById('sloj-chk-zupanije');
      var chkGrad = document.getElementById('sloj-chk-gradovi');
      var chkOpc = document.getElementById('sloj-chk-opcine');
      var chkNaselja = document.getElementById('sloj-chk-naselja');
      var loadingEl = document.getElementById('karta-ucitavanje-opcina');

      // Sektori i branjena područja (podloga Hrvatskih voda). Učitavaju se
      // tek pri prvom paljenju; crtaju se samo granicama, bez ispune, da ne
      // zaklone klikove na općine i naselja ispod. Oznaka s brojem područja
      // otvara njegove podatke i vodi na dionice.
      (function () {
        var chkSek = document.getElementById('sloj-chk-sektori');
        var chkBp = document.getElementById('sloj-chk-bp');
        if (!chkSek && !chkBp) return;
        if (!karta.getPane('vodePane')) {
          karta.createPane('vodePane');
          karta.getPane('vodePane').style.zIndex = 560;
        }
        var BOJE = { A: '#0e7490', B: '#1d4ed8', C: '#7c3aed', D: '#b45309', E: '#15803d', F: '#be123c' };
        var boja = function (s) { return BOJE[s] || '#334155'; };
        var slojevi = {};
        function podaci(p, sektor) {
          var h = '<div class="karta-popup">';
          if (sektor) {
            h += '<strong>Sektor ' + escapeHtml(p.sektor) + '</strong>' + (p.ime ? '<br>' + escapeHtml(p.ime) : '') +
              '<br><small>' + escapeHtml(p.vgo || '') + (p.sjediste ? ', ' + escapeHtml(p.sjediste) : '') + '</small>' +
              (p.cop ? '<br><small>' + escapeHtml(p.cop) + '</small>' : '');
          } else {
            h += '<strong>Branjeno područje ' + escapeHtml(String(p.bp)) + '</strong> · Sektor ' + escapeHtml(p.sektor) +
              '<br>' + escapeHtml(p.ime || p.naziv || '') +
              (p.ime && p.naziv ? '<br><small class="karta-popup-sitno">' + escapeHtml(p.naziv) + '</small>' : '') +
              (p.vgi ? '<br><small>' + escapeHtml(p.vgi) + (p.podcentar ? ' · ' + escapeHtml(p.podcentar) : '') + '</small>' : '');
          }
          if (p.url && p.dionica) h += '<br><a href="' + escapeHtml(p.url) + '">' + p.dionica + ' ' + uzBroj(p.dionica, 'dionica', 'dionice', 'dionica') + ' →</a>';
          return h + '</div>';
        }
        // Granica i oznaka svakog sektora i područja, da se pale i gase
        // pojedinačno (bočna ploča) i da ih brzi izbor nađe.
        var granice = { sektori: {}, bp: {} };
        var oznake = { sektori: {}, bp: {} };
        // Vidljivost po području: što nije zapisano, uzima zadano za sloj.
        // Zadano je „sve”, osim kad se ugašen sloj pali jednim područjem —
        // tada se pali samo ono.
        var vidljivo = { sektori: {}, bp: {} };
        var zadano = { sektori: true, bp: true };
        function vid(k, o) { return Object.prototype.hasOwnProperty.call(vidljivo[k], o) ? vidljivo[k][o] : zadano[k]; }
        // sve postavlja cijeli sloj na „sve upaljeno”.
        function sve(k) { vidljivo[k] = {}; zadano[k] = true; }
        // samoOvo pali jedno područje; kad sloj nije na karti, ostala gasi.
        function samoOvo(k, o) {
          if (!naKarti(k)) { vidljivo[k] = {}; zadano[k] = false; }
          vidljivo[k][o] = true;
        }
        var geoSloj = {};
        var istaknuta = null;
        function nacrtaj(d, sektor) {
          var grupa = L.layerGroup();
          var kljuc = sektor ? 'sektori' : 'bp';
          geoSloj[kljuc] = L.geoJSON(d, {
            pane: 'vodePane',
            style: function (f) {
              var c = boja(f.properties.sektor);
              return sektor ? { color: c, weight: 4, opacity: 0.85, fill: false }
                : { color: c, weight: 1.6, opacity: 0.95, dashArray: '5 4', fill: false };
            },
            onEachFeature: function (f, l) {
              l.bindTooltip(sektor ? 'Sektor ' + escapeHtml(f.properties.sektor)
                : 'BP ' + escapeHtml(String(f.properties.bp)) + ' — ' + escapeHtml(f.properties.ime || f.properties.naziv || ''), { sticky: true });
              l.bindPopup(podaci(f.properties, sektor));
              granice[kljuc][sektor ? f.properties.sektor : String(f.properties.bp)] = l;
            }
          }).addTo(grupa);
          (d.features || []).forEach(function (f) {
            var p = f.properties || {}, t = p.tocka;
            if (!t) return;
            var tekst = sektor ? p.sektor : String(p.bp);
            var c = boja(p.sektor);
            var m = L.marker([t[1], t[0]], {
              pane: 'vodePane',
              icon: L.divIcon({
                className: 'vode-oznaka',
                html: '<span class="vode-natpis' + (sektor ? ' sektor' : '') + '" style="--c:' + c + '">' + escapeHtml(tekst) + '</span>',
                iconSize: null
              })
            });
            m.bindPopup(podaci(p, sektor));
            m.addTo(grupa);
            oznake[kljuc][tekst] = m;
          });
          slojevi[kljuc] = grupa;
          primijeniVidljivost(kljuc);
          return grupa;
        }
        // primijeniVidljivost skida s karte granice i oznake ugašene rukom.
        function primijeniVidljivost(kljuc) {
          var g = geoSloj[kljuc], grupa = slojevi[kljuc];
          if (!g || !grupa) return;
          Object.keys(granice[kljuc]).forEach(function (o) {
            var l = granice[kljuc][o], m = oznake[kljuc][o];
            if (vid(kljuc, o)) {
              if (!g.hasLayer(l)) g.addLayer(l);
              if (m && !grupa.hasLayer(m)) grupa.addLayer(m);
            } else {
              if (g.hasLayer(l)) g.removeLayer(l);
              if (m && grupa.hasLayer(m)) grupa.removeLayer(m);
            }
          });
        }
        var URL_SLOJA = { sektori: '/territories/sektori.geojson', bp: '/territories/branjena-podrucja.geojson' };
        var ucitavanje = {};
        // ucitaj dohvaća sloj jednom; svaki idući poziv dobiva isti.
        function ucitaj(kljuc) {
          if (slojevi[kljuc]) return Promise.resolve(slojevi[kljuc]);
          if (!ucitavanje[kljuc]) {
            var gotovo = window.odziv.traka();
            ucitavanje[kljuc] = fetch(URL_SLOJA[kljuc])
              .then(function (r) { return r.ok ? r.json() : r.text().then(function (t) { throw new Error(t); }); })
              .then(function (d) { gotovo(); return nacrtaj(d, kljuc === 'sektori'); })
              .catch(function (e) { gotovo(); delete ucitavanje[kljuc]; throw e; });
          }
          return ucitavanje[kljuc];
        }
        function kvacica(kljuc) { return kljuc === 'sektori' ? chkSek : chkBp; }
        function naKarti(kljuc) { return !!(slojevi[kljuc] && karta.hasLayer(slojevi[kljuc])); }
        // upali pali sloj i kvačicu uz njega.
        function upali(kljuc) {
          var chk = kvacica(kljuc);
          if (chk) chk.checked = true;
          return ucitaj(kljuc).then(function (g) { g.addTo(karta); osvjeziPlocu(); return g; });
        }
        function javiGresku(e) { alert('Sloj nije učitan: ' + (e && e.message ? e.message : e)); }
        function prekidac(chk, kljuc) {
          if (!chk) return;
          chk.addEventListener('change', function () {
            if (!chk.checked) {
              if (slojevi[kljuc]) karta.removeLayer(slojevi[kljuc]);
              osvjeziPlocu();
              return;
            }
            sve(kljuc);
            ucitaj(kljuc).then(function (g) { primijeniVidljivost(kljuc); if (chk.checked) g.addTo(karta); osvjeziPlocu(); })
              .catch(function (e) { chk.checked = false; javiGresku(e); });
          });
        }
        prekidac(chkSek, 'sektori');
        prekidac(chkBp, 'bp');

        function ugasiIsticanje() {
          if (istaknuta) {
            geoSloj[istaknuta.kljuc].resetStyle(istaknuta.sloj);
            istaknuta = null;
          }
        }
        // prikazi upali sloj i jedno područje u njemu, približi ga i istakne.
        function prikazi(kljuc, oznaka, istakni, sektorBp) {
          samoOvo(kljuc, oznaka);
          // Uz branjeno područje i granica njegova sektora, radi snalaženja.
          var sektori = Promise.resolve();
          if (kljuc === 'bp' && istakni && sektorBp) {
            samoOvo('sektori', sektorBp);
            sektori = upali('sektori').then(function () { primijeniVidljivost('sektori'); });
          }
          return sektori.then(function () { return upali(kljuc); }).then(function () {
            primijeniVidljivost(kljuc);
            osvjeziPlocu();
            var l = granice[kljuc][oznaka];
            if (!l) { alert('Na karti nema granice za ' + (kljuc === 'bp' ? 'branjeno područje ' : 'sektor ') + oznaka + '.'); return; }
            try { karta.fitBounds(l.getBounds(), { padding: [30, 30] }); } catch (err) {}
            if (!istakni) return;
            ugasiIsticanje();
            l.setStyle({ weight: kljuc === 'sektori' ? 7 : 4, dashArray: null, fill: true, fillColor: l.options.color, fillOpacity: 0.12 });
            l.bringToFront();
            istaknuta = { kljuc: kljuc, sloj: l };
            l.openPopup(l.getBounds().getCenter());
          });
        }

        // Bočna ploča: kartica „Sektori i BP” s kvačicom za svako područje.
        var plocaVodne = document.getElementById('ploca-vodne');
        var plocaUpravne = document.getElementById('ploca-upravne');
        var kartice = document.querySelectorAll('.ploca-kartica');
        var spremljenNaslov = null;
        function osvjeziPlocu() {
          if (!plocaVodne) return;
          plocaVodne.querySelectorAll('.vodna-stavka').forEach(function (st) {
            var k = st.dataset.kljuc, o = st.dataset.oznaka;
            var upaljeno = naKarti(k) && vid(k, o);
            st.querySelector('.chk-vodna').checked = upaljeno;
            st.classList.toggle('iskljucena', !upaljeno);
          });
        }
        function otvoriKarticu(koja) {
          if (!plocaVodne || !plocaUpravne) return;
          var vodne = koja === 'vodne';
          kartice.forEach(function (b) { b.classList.toggle('aktivna', b.dataset.kartica === koja); });
          plocaVodne.hidden = !vodne;
          plocaUpravne.hidden = vodne;
          var naslov = document.getElementById('ploca-naslov'), podnaslov = document.getElementById('ploca-podnaslov');
          if (vodne) {
            if (!spremljenNaslov && naslov && podnaslov) spremljenNaslov = [naslov.textContent, podnaslov.textContent];
            if (naslov) naslov.textContent = 'Sektori i branjena područja';
            var sektora = plocaVodne.querySelectorAll('.vodna-sektor').length, bp = plocaVodne.querySelectorAll('.vodna-bp').length;
            if (podnaslov) podnaslov.textContent = sektora + ' ' + uzBroj(sektora, 'sektor', 'sektora', 'sektora') + ' · ' +
              bp + ' ' + uzBroj(bp, 'branjeno područje', 'branjena područja', 'branjenih područja') + ' · Hrvatske vode, Direkcija';
            osvjeziPlocu();
          } else if (spremljenNaslov) {
            if (naslov) naslov.textContent = spremljenNaslov[0];
            if (podnaslov) podnaslov.textContent = spremljenNaslov[1];
            spremljenNaslov = null;
          }
        }
        kartice.forEach(function (b) {
          b.addEventListener('click', function () { otvoriKarticu(b.dataset.kartica); });
        });
        if (plocaVodne) {
          plocaVodne.querySelectorAll('.vodna-stavka').forEach(function (st) {
            var k = st.dataset.kljuc, o = st.dataset.oznaka;
            st.querySelector('.chk-vodna').addEventListener('change', function () {
              if (this.checked) {
                samoOvo(k, o);
                upali(k).then(function () { primijeniVidljivost(k); osvjeziPlocu(); }).catch(javiGresku);
                return;
              }
              vidljivo[k][o] = false;
              if (istaknuta && istaknuta.sloj === granice[k][o]) ugasiIsticanje();
              primijeniVidljivost(k);
              osvjeziPlocu();
            });
            st.querySelector('.btn-zumi-vodna').addEventListener('click', function () {
              prikazi(k, o, true, st.dataset.sektor).catch(javiGresku);
            });
          });
          var trazi = document.getElementById('ploca-trazilica-vodne');
          if (trazi) {
            trazi.addEventListener('input', function () {
              var q = this.value.trim().toLowerCase();
              var ima = 0;
              plocaVodne.querySelectorAll('.vodna-stavka').forEach(function (st) {
                var pogodak = !q || (st.dataset.trazi || '').toLowerCase().indexOf(q) !== -1;
                st.hidden = !pogodak;
                if (pogodak) ima++;
              });
              var prazno = plocaVodne.querySelector('.vodne-prazno');
              if (prazno) prazno.hidden = ima > 0;
            });
          }
          // Upali sve / Ugasi sve / Samo sektori / Samo područja
          plocaVodne.querySelectorAll('.vodne-akcija').forEach(function (b) {
            b.addEventListener('click', function () {
              var a = b.dataset.akcija;
              var hoceSek = a === 'sve' || a === 'sektori';
              var hoceBp = a === 'sve' || a === 'bp';
              ugasiIsticanje();
              ['sektori', 'bp'].forEach(function (k) {
                var hoce = k === 'sektori' ? hoceSek : hoceBp;
                sve(k);
                if (hoce) {
                  upali(k).then(function () { primijeniVidljivost(k); osvjeziPlocu(); }).catch(javiGresku);
                } else {
                  var chk = kvacica(k);
                  if (chk) chk.checked = false;
                  if (slojevi[k]) karta.removeLayer(slojevi[k]);
                }
              });
              osvjeziPlocu();
            });
          });
        }

        // Brzi izbor iznad karte: otvori ploču na kartici vodnih područja i
        // prikaži odabrano.
        var izborSek = document.getElementById('karta-brzi-izbor-sektora');
        if (izborSek) {
          izborSek.addEventListener('change', function () {
            var v = this.value;
            ugasiIsticanje();
            if (!v) return;
            if (typeof otvoriPlocu === 'function') otvoriPlocu();
            otvoriKarticu('vodne');
            if (v === 'sve') {
              sve('sektori');
              upali('sektori').then(function () {
                primijeniVidljivost('sektori');
                osvjeziPlocu();
                try { karta.fitBounds(geoSloj.sektori.getBounds(), { padding: [20, 20] }); } catch (err) {}
              }).catch(javiGresku);
              return;
            }
            var kljuc = v.indexOf('s:') === 0 ? 'sektori' : 'bp';
            var oznaka = v.slice(v.indexOf(':') + 1);
            var red = plocaVodne && plocaVodne.querySelector('.vodna-stavka[data-kljuc="' + kljuc + '"][data-oznaka="' + oznaka + '"]');
            prikazi(kljuc, oznaka, true, red ? red.dataset.sektor : '').then(function () {
              var st = plocaVodne && plocaVodne.querySelector('.vodna-stavka[data-kljuc="' + kljuc + '"][data-oznaka="' + oznaka + '"]');
              if (st) st.scrollIntoView({ block: 'nearest' });
            }).catch(javiGresku);
          });
        }
      })();

      // Sloj naselja (najgornji sloj u naseljaPane zIndex 500)
      var naseljaUrlBase = okvir.dataset.naseljaUrl || '/territories/naselja.geojson?county_id=';
      var naseljaSloj = L.layerGroup();
      var naseljaCache = {};
      var naseljaLoading = {};
      var naseljaLayers = {};
      var naseljaByCounty = {};
      var trenutnaZupanijaZaNaselja = null;

      function kreirajNaseljaLayer(geoData, cNum) {
        if (!naseljaByCounty[cNum]) naseljaByCounty[cNum] = [];
        var feats = geoData.features || (geoData.type === 'FeatureCollection' ? geoData.features : [geoData]);

        feats.forEach(function (feat) {
          var p = feat.properties || {};
          var naziv = p.name || 'Naselje';
          var muniNaziv = p.municipality_name || '';
          var zupNaziv = p.county_name || '';
          var pop = p.population ? Number(p.population).toLocaleString('hr-HR') : '';
          var pcode = p.postal_code || '';
          var mid = p.municipality_id;
          var sid = String(p.id || p.code || (mid ? mid + '_' + naziv : naziv));

          var layer = L.geoJSON(feat, {
            pane: 'naseljaPane',
            style: function () {
              return {
                color: '#e11d48',
                weight: 1.1,
                opacity: 0.95,
                fillColor: '#f43f5e',
                fillOpacity: 0.14,
                className: 'naselje-poligon'
              };
            }
          });

          layer.bindTooltip('<strong>' + escapeHtml(naziv) + '</strong>' +
            (muniNaziv ? '<br><small>' + escapeHtml(muniNaziv) + (zupNaziv ? ' (' + escapeHtml(zupNaziv) + ')' : '') + '</small>' : ''), {
            sticky: true,
            className: 'naselje-tooltip'
          });

          layer.on('mouseover', function () {
            this.setStyle({
              weight: 2.8,
              fillOpacity: 0.40,
              color: '#be123c'
            });
          });
          layer.on('mouseout', function () {
            this.setStyle({
              weight: 1.1,
              fillOpacity: 0.14,
              color: '#e11d48'
            });
          });

          var popHtml = '<div class="karta-popup sirok karta-naselje-popup sloj-naselja">' +
            '<div class="karta-popup-naslov s-crtom"><span>' +
            escapeHtml(naziv) +
            '</span></div>' +
            (muniNaziv ? '<div class="karta-popup-red"><strong>Grad/Općina:</strong> ' + escapeHtml(muniNaziv) + '</div>' : '') +
            (zupNaziv ? '<div class="karta-popup-red karta-popup-sitno"><strong>Županija:</strong> ' + escapeHtml(zupNaziv) + '</div>' : '') +
            (pop ? '<div class="karta-popup-red"><strong>Stanovništvo:</strong> ' + escapeHtml(pop) + '</div>' : '') +
            (pcode ? '<div class="karta-popup-red karta-popup-sitno"><strong>Poštanski broj:</strong> ' + escapeHtml(pcode) + '</div>' : '') +
            '<div class="karta-popup-radnje">' +
            '<button type="button" class="karta-popup-gumb opasan btn-ugasi-naselje-popup" data-id="' + escapeHtml(sid) + '">' +
            '<span>Ugasi ovo naselje s karte</span>' +
            '</button>' +
            (mid ? '<a href="/territories/municipalities/' + mid + '" class="karta-popup-gumb">Prikaži ' + escapeHtml(muniNaziv) + '</a>' : '') +
            '</div>' +
            '</div>';

          layer.bindPopup(popHtml);

          var nItem = {
            id: sid,
            rawId: p.id,
            code: p.code || '',
            name: naziv,
            muniId: mid,
            muniName: muniNaziv,
            muniType: p.municipality_type || '',
            countyId: cNum,
            countyName: zupNaziv,
            population: p.population || 0,
            postalCode: pcode,
            layer: layer,
            active: true
          };
          naseljaLayers[sid] = nItem;
          naseljaByCounty[cNum].push(nItem);
        });
      }

      function sinkronizirajVidljivostNaselja() {
        naseljaSloj.clearLayers();
        var selVal = plocaIzborZup ? plocaIzborZup.value : '';
        if (!selVal || selVal === 'sve' || !chkNaselja || !chkNaselja.checked) {
          return;
        }
        var cNum = parseInt(selVal, 10);
        var allN = naseljaByCounty[cNum] || [];
        var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;

        allN.forEach(function (nItem) {
          // Ako je u izborniku odabran pojedini grad ili općina, prikazujemo SAMO njegova naselja
          if (odabranaOpcinaId > 0 && nItem.muniId !== odabranaOpcinaId) {
            return;
          }
          if (nItem.active) {
            naseljaSloj.addLayer(nItem.layer);
          }
        });
      }

      function sinkronizirajVidljivostJedinica() {
        var selVal = plocaIzborZup ? plocaIzborZup.value : '';
        var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;
        var cNum = (selVal && selVal !== 'sve') ? parseInt(selVal, 10) : 0;

        Object.values(muniLayers).forEach(function (item) {
          var belongsToCounty = !cNum || item.countyId === cNum;
          var matchesMuniFilter = !odabranaOpcinaId || item.id === odabranaOpcinaId;
          var shouldShow = belongsToCounty && matchesMuniFilter && item.active;

          var masterUkljucen = item.isGrad ? (chkGrad ? chkGrad.checked : true) : (chkOpc ? chkOpc.checked : true);

          if (shouldShow && masterUkljucen) {
            if (!karta.hasLayer(item.layer)) karta.addLayer(item.layer);
          } else {
            if (karta.hasLayer(item.layer)) karta.removeLayer(item.layer);
          }
        });
      }

      function postaviVidljivostNaselja(sid, vidljivo) {
        var item = naseljaLayers[sid];
        if (!item) return;
        item.active = vidljivo;
        sinkronizirajVidljivostNaselja();

        if (plocaLista) {
          var row = plocaLista.querySelector('.karta-jedinice-stavka[data-naselje-id="' + sid + '"]');
          if (row) {
            if (vidljivo) row.classList.remove('iskljucena');
            else row.classList.add('iskljucena');
            var chk = row.querySelector('.chk-naselje-jedinica');
            if (chk) chk.checked = vidljivo;
          }
        }
      }

      function zumiNaNaselje(sid) {
        var item = naseljaLayers[sid];
        if (!item || !item.layer) return;
        if (chkNaselja && !chkNaselja.checked) {
          chkNaselja.checked = true;
          if (!karta.hasLayer(naseljaSloj)) karta.addLayer(naseljaSloj);
          if (plocaChkNaselja) plocaChkNaselja.checked = true;
        }
        item.active = true;
        sinkronizirajVidljivostNaselja();

        if (plocaLista) {
          var row = plocaLista.querySelector('.karta-jedinice-stavka[data-naselje-id="' + sid + '"]');
          if (row) {
            row.classList.remove('iskljucena');
            var chk = row.querySelector('.chk-naselje-jedinica');
            if (chk) chk.checked = true;
          }
        }

        try {
          var b = item.layer.getBounds();
          karta.fitBounds(b, { maxZoom: 14, padding: [40, 40] });
          item.layer.openPopup();
          item.layer.setStyle({ weight: 3.5, fillOpacity: 0.5, color: '#be123c' });
          setTimeout(function () {
            if (item.layer && karta.hasLayer(naseljaSloj) && naseljaSloj.hasLayer(item.layer)) {
              item.layer.setStyle({ weight: 1.1, fillOpacity: 0.14, color: '#e11d48' });
            }
          }, 1600);
        } catch (e) {}
      }

      function prikaziNaseljaZaZupaniju(cid) {
        naseljaSloj.clearLayers();
        if (!cid || cid === 'sve') {
          trenutnaZupanijaZaNaselja = null;
          return Promise.resolve();
        }
        var cNum = parseInt(cid, 10);
        trenutnaZupanijaZaNaselja = cNum;

        if (naseljaCache[cNum]) {
          sinkronizirajVidljivostNaselja();
          return Promise.resolve(true);
        }
        if (naseljaLoading[cNum]) return naseljaLoading[cNum];

        var gotovo = window.odziv.traka();
        naseljaLoading[cNum] = fetch(naseljaUrlBase + cNum)
          .then(function (res) {
            if (!res.ok) throw new Error('HTTP ' + res.status);
            return res.json();
          })
          .then(function (geoJson) {
            kreirajNaseljaLayer(geoJson, cNum);
            naseljaCache[cNum] = true;
            if (trenutnaZupanijaZaNaselja === cNum) {
              sinkronizirajVidljivostNaselja();
            }
            var aktivnaZup = plocaIzborZup ? plocaIzborZup.value : '';
            if (aktivnaZup && parseInt(aktivnaZup, 10) === cNum) {
              renderirajListuJedinica(aktivnaZup);
            }
            return true;
          })
          .catch(function () {
            showToast('Naselja nisu učitana. Provjeri vezu i pokušaj ponovno.');
          })
          .finally(function () {
            gotovo();
            delete naseljaLoading[cNum];
          });

        return naseljaLoading[cNum];
      }

      // Elementi bočne ploče za upravljanje pojedinim jedinicama
      var brziIzborZup = document.getElementById('karta-brzi-izbor-zupanije');
      var gumbTogglePloce = document.getElementById('gumb-toggle-ploce-jedinica');
      var plocaIzbornik = document.getElementById('karta-jedinice-izbornik');
      var gumbZatvoriPlocu = document.getElementById('gumb-zatvori-plocu');
      var plocaIzborZup = document.getElementById('ploca-select-zupanija');
      var plocaOpcinaOmot = document.getElementById('ploca-opcina-omot');
      var plocaSelectOpcina = document.getElementById('ploca-select-opcina');
      var plocaTrazilica = document.getElementById('ploca-trazilica-jedinica');
      var plocaNaslov = document.getElementById('ploca-naslov');
      var plocaPodnaslov = document.getElementById('ploca-podnaslov');
      var plocaAkcijeTraka = document.getElementById('ploca-akcije-traka');
      var plocaChkZupOmot = document.getElementById('ploca-chk-zupanija-granica-omot');
      var plocaChkZup = document.getElementById('ploca-chk-zupanija-granica');
      var plocaChkNaseljaOmot = document.getElementById('ploca-chk-naselja-omot');
      var plocaChkNaselja = document.getElementById('ploca-chk-naselja');
      var plocaLista = document.getElementById('ploca-lista-jedinica');
      var plocaUpaliSve = document.getElementById('ploca-gumb-upali-sve');
      var plocaUgasiSve = document.getElementById('ploca-gumb-ugasi-sve');
      var plocaSamoGradovi = document.getElementById('ploca-gumb-samo-gradovi');
      var plocaSamoOpcine = document.getElementById('ploca-gumb-samo-opcine');
      var plocaSamoNaselja = document.getElementById('ploca-gumb-samo-naselja');
      var plocaZumiZupaniju = document.getElementById('ploca-gumb-zumi-zupaniju');

      function otvoriPlocu() {
        if (!plocaIzbornik) return;
        plocaIzbornik.style.display = 'flex';
        setTimeout(function () {
          karta.invalidateSize();
        }, 100);
      }

      function zatvoriPlocu() {
        if (!plocaIzbornik) return;
        plocaIzbornik.style.display = 'none';
        setTimeout(function () {
          karta.invalidateSize();
        }, 100);
      }

      if (gumbTogglePloce) {
        gumbTogglePloce.addEventListener('click', function () {
          if (!plocaIzbornik) return;
          if (plocaIzbornik.style.display === 'none' || !plocaIzbornik.style.display) {
            otvoriPlocu();
            if (brziIzborZup && !brziIzborZup.value) {
              brziIzborZup.value = 'sve';
              odaberiZupaniju('sve', false);
            }
          } else {
            zatvoriPlocu();
          }
        });
      }

      if (gumbZatvoriPlocu) {
        gumbZatvoriPlocu.addEventListener('click', zatvoriPlocu);
      }

      function azurirajKontroluSlojeva() {
        if (layerControl) {
          karta.removeControl(layerControl);
        }
        var slojevi = {
          '<span class="sloj-naziv sloj-zupanije">Županije (21)</span>': zupanijeSloj
        };
        if (gradoviSloj) {
          slojevi['<span class="sloj-naziv sloj-gradovi">Gradovi (128)</span>'] = gradoviSloj;
        }
        if (opcineSloj) {
          slojevi['<span class="sloj-naziv sloj-opcine">Općine (428)</span>'] = opcineSloj;
        }
        if (naseljaSloj) {
          slojevi['<span class="sloj-naziv sloj-naselja">Naselja (6.759)</span>'] = naseljaSloj;
        }
        layerControl = plocaSlojevaKarte(karta).dodaj(L.control.layers(zasticenePodloge(podloge), slojevi, { collapsed: false }));
      }

      azurirajKontroluSlojeva();

      // Master switch za županije
      if (chkZup) {
        chkZup.addEventListener('change', function () {
          var ukljuci = this.checked;
          Object.values(zupanijeLayers).forEach(function (c) {
            if (ukljuci) {
              if (!karta.hasLayer(c.layer)) karta.addLayer(c.layer);
            } else {
              if (karta.hasLayer(c.layer)) karta.removeLayer(c.layer);
            }
          });
          if (plocaChkZup) plocaChkZup.checked = ukljuci;
        });
      }

      // Master switch za gradove
      if (chkGrad) {
        chkGrad.addEventListener('change', function () {
          var ukljuci = this.checked;
          Object.values(muniLayers).forEach(function (item) {
            if (item.isGrad) {
              if (ukljuci && item.active) {
                if (!karta.hasLayer(item.layer)) karta.addLayer(item.layer);
              } else {
                if (karta.hasLayer(item.layer)) karta.removeLayer(item.layer);
              }
            }
          });
        });
      }

      // Master switch za općine
      if (chkOpc) {
        chkOpc.addEventListener('change', function () {
          var ukljuci = this.checked;
          Object.values(muniLayers).forEach(function (item) {
            if (!item.isGrad) {
              if (ukljuci && item.active) {
                if (!karta.hasLayer(item.layer)) karta.addLayer(item.layer);
              } else {
                if (karta.hasLayer(item.layer)) karta.removeLayer(item.layer);
              }
            }
          });
        });
      }

      // Master switch za naselja
      if (chkNaselja) {
        chkNaselja.addEventListener('change', function () {
          var ukljuci = this.checked;
          if (plocaChkNaselja) plocaChkNaselja.checked = ukljuci;
          if (ukljuci) {
            if (!karta.hasLayer(naseljaSloj)) karta.addLayer(naseljaSloj);
            var aktivnaZup = plocaIzborZup ? plocaIzborZup.value : (brziIzborZup ? brziIzborZup.value : '');
            if (aktivnaZup && aktivnaZup !== 'sve') {
              prikaziNaseljaZaZupaniju(aktivnaZup);
            }
          } else {
            if (karta.hasLayer(naseljaSloj)) karta.removeLayer(naseljaSloj);
          }
        });
      }

      if (plocaChkNaselja) {
        plocaChkNaselja.addEventListener('change', function () {
          if (chkNaselja) {
            chkNaselja.checked = this.checked;
            chkNaselja.dispatchEvent(new Event('change'));
          }
        });
      }

      karta.on('overlayadd', function (e) {
        if (e.layer === zupanijeSloj && chkZup) chkZup.checked = true;
        if (e.layer === gradoviSloj && chkGrad) chkGrad.checked = true;
        if (e.layer === opcineSloj && chkOpc) chkOpc.checked = true;
        if (e.layer === naseljaSloj && chkNaselja) {
          chkNaselja.checked = true;
          if (plocaChkNaselja) plocaChkNaselja.checked = true;
          var aktivna = plocaIzborZup ? plocaIzborZup.value : '';
          if (aktivna && aktivna !== 'sve') prikaziNaseljaZaZupaniju(aktivna);
        }
      });
      karta.on('overlayremove', function (e) {
        if (e.layer === zupanijeSloj && chkZup) chkZup.checked = false;
        if (e.layer === gradoviSloj && chkGrad) chkGrad.checked = false;
        if (e.layer === opcineSloj && chkOpc) chkOpc.checked = false;
        if (e.layer === naseljaSloj && chkNaselja) {
          chkNaselja.checked = false;
          if (plocaChkNaselja) plocaChkNaselja.checked = false;
        }
      });

      // Postavljanje vidljivosti pojedine jedinice (grada ili općine)
      function postaviVidljivostJedinice(mid, vidljiva) {
        var item = muniLayers[mid];
        if (!item) return;
        item.active = vidljiva;
        sinkronizirajVidljivostJedinica();

        // Sinkroniziraj redak u popisu ako postoji
        if (plocaLista) {
          var row = plocaLista.querySelector('.karta-jedinice-stavka[data-id="' + mid + '"]');
          if (row) {
            if (vidljiva) {
              row.classList.remove('iskljucena');
            } else {
              row.classList.add('iskljucena');
            }
            var chk = row.querySelector('.chk-muni-jedinica');
            if (chk) chk.checked = vidljiva;
          }
        }
      }

      function zumiNaJedinicu(mid) {
        var item = muniLayers[mid];
        if (!item || !item.layer) return;
        if (!item.active) {
          postaviVidljivostJedinice(mid, true);
        }
        try {
          var b = item.layer.getBounds();
          karta.fitBounds(b, { maxZoom: 13, padding: [40, 40] });
          item.layer.openPopup();
          item.layer.setStyle({ weight: 4.5, fillOpacity: 0.5 });
          setTimeout(function () {
            var parentLayer = item.isGrad ? gradoviSloj : opcineSloj;
            if (parentLayer && karta.hasLayer(item.layer)) {
              parentLayer.resetStyle(item.layer);
            }
          }, 1600);
        } catch (e) {}
      }

      function azurirajSelectOpcina(cNum) {
        if (!plocaSelectOpcina) return;
        if (!cNum || cNum === 'sve') {
          plocaSelectOpcina.innerHTML = '<option value="">-- Svi gradovi i općine --</option>';
          plocaSelectOpcina.value = '';
          return;
        }
        var curVal = plocaSelectOpcina.value;
        var mList = (munisByCounty[cNum] || []).slice().sort(function (a, b) {
          return a.name.localeCompare(b.name, 'hr', { sensitivity: 'base' });
        });
        var optHtml = '<option value="">-- Svi gradovi i općine (' + mList.length + ') --</option>';
        mList.forEach(function (m) {
          optHtml += '<option value="' + m.id + '">' + (m.isGrad ? 'Grad ' : 'Općina ') + escapeHtml(m.name) + '</option>';
        });
        plocaSelectOpcina.innerHTML = optHtml;
        if (curVal && mList.some(function (m) { return String(m.id) === curVal; })) {
          plocaSelectOpcina.value = curVal;
        } else {
          plocaSelectOpcina.value = '';
        }
      }

      function trenutneJediniceUPloci() {
        var selVal = plocaIzborZup ? plocaIzborZup.value : '';
        var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;
        if (odabranaOpcinaId > 0) {
          var singleItem = muniLayers[odabranaOpcinaId];
          return singleItem ? [singleItem] : [];
        }
        if (selVal === 'sve') {
          return Object.values(muniLayers);
        } else if (selVal) {
          var cNum = parseInt(selVal, 10);
          return munisByCounty[cNum] || [];
        }
        return [];
      }

      function trenutnaNaseljaUPloci() {
        var selVal = plocaIzborZup ? plocaIzborZup.value : '';
        if (!selVal || selVal === 'sve') return [];
        var cNum = parseInt(selVal, 10);
        var allN = naseljaByCounty[cNum] || [];
        var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;
        if (odabranaOpcinaId > 0) {
          return allN.filter(function (n) { return n.muniId === odabranaOpcinaId; });
        }
        return allN;
      }

      // Renderira HTML pojedine stavke u popisu
      function renderirajStavku(item) {
        var isChecked = item.active ? 'checked' : '';
        var iskljKlasa = item.active ? '' : ' iskljucena';
        var slojJedinice = item.isGrad ? 'sloj-gradovi' : 'sloj-opcine';
        var tipKratki = item.isGrad ? 'G' : 'O';

        return '<div class="karta-jedinice-stavka' + iskljKlasa + '" data-id="' + item.id + '">' +
          '<label class="' + slojJedinice + '">' +
          '<input type="checkbox" class="chk-muni-jedinica sloj-prekidac" data-id="' + item.id + '" ' + isChecked + '>' +
          '<span class="sloj-oznaka">' + tipKratki + '</span>' +
          '<span class="muni-naziv" title="' + escapeHtml(item.name) + '">' + escapeHtml(item.name) + '</span>' +
          '</label>' +
          '<button type="button" class="btn-zumi" data-id="' + item.id + '" title="Približi na karti">🔍</button>' +
          '</div>';
      }

      function renderirajNaseljeStavku(item) {
        var isChecked = item.active ? 'checked' : '';
        var iskljKlasa = item.active ? '' : ' iskljucena';
        return '<div class="karta-jedinice-stavka' + iskljKlasa + '" data-naselje-id="' + escapeHtml(item.id) + '">' +
          '<label class="sloj-naselja">' +
          '<input type="checkbox" class="chk-naselje-jedinica sloj-prekidac" data-id="' + escapeHtml(item.id) + '" ' + isChecked + '>' +
          '<span class="sloj-oznaka">N</span>' +
          '<span class="naselje-naziv" title="' + escapeHtml(item.name + (item.muniName ? ' (' + item.muniName + ')' : '')) + '">' +
          escapeHtml(item.name) +
          (item.muniName ? ' <small class="karta-jedinice-opcina">(' + escapeHtml(item.muniName) + ')</small>' : '') +
          '</span>' +
          '</label>' +
          '<button type="button" class="btn-zumi-naselje" data-id="' + escapeHtml(item.id) + '" title="Približi naselje na karti">🔍</button>' +
          '</div>';
      }

      // Odabir županije i sortiranje gradova, općina i naselja
      function odaberiZupaniju(cid, zoomTo) {
        var selVal = (cid && cid !== 'sve') ? String(cid) : (cid === 'sve' ? 'sve' : '');
        if (brziIzborZup) brziIzborZup.value = selVal;
        if (plocaIzborZup) plocaIzborZup.value = selVal;

        if (!selVal) {
          if (plocaAkcijeTraka) plocaAkcijeTraka.style.display = 'none';
          if (plocaOpcinaOmot) plocaOpcinaOmot.style.display = 'none';
          if (plocaNaslov) plocaNaslov.textContent = 'Pojedinačne jedinice';
          if (plocaPodnaslov) plocaPodnaslov.textContent = 'Odaberi županiju za popis gradova, općina i naselja';
          if (plocaLista) plocaLista.innerHTML = '<div class="karta-jedinice-prazno">Odaberi županiju u izborniku iznad ili klikni na nju na karti za upravljanje pojedinim gradovima, općinama i naseljima.</div>';
          prikaziNaseljaZaZupaniju(null);
          return;
        }

        otvoriPlocu();
        // Izbor županije vraća ploču na upravne jedinice.
        var karticaUpravne = document.querySelector('.ploca-kartica[data-kartica="upravne"]');
        if (karticaUpravne && !karticaUpravne.classList.contains('aktivna')) karticaUpravne.click();

        if (selVal !== 'sve') {
          var cNum = parseInt(selVal, 10);
          var cInfo = zupanijeLayers[cNum];
          var cName = cInfo ? cInfo.name : ('Županija ' + cNum);
          if (plocaNaslov) plocaNaslov.textContent = cName;
          if (plocaAkcijeTraka) plocaAkcijeTraka.style.display = 'flex';
          if (plocaChkZupOmot) plocaChkZupOmot.style.display = 'inline-flex';
          if (plocaChkNaseljaOmot) plocaChkNaseljaOmot.style.display = 'inline-flex';
          if (plocaOpcinaOmot) plocaOpcinaOmot.style.display = 'block';
          if (plocaChkZup && cInfo) {
            plocaChkZup.checked = karta.hasLayer(cInfo.layer);
          }
          if (plocaChkNaselja && chkNaselja) {
            plocaChkNaselja.checked = chkNaselja.checked;
          }

          azurirajSelectOpcina(cNum);
          sinkronizirajVidljivostJedinica();

          if (zoomTo && cInfo && cInfo.layer) {
            try {
              karta.fitBounds(cInfo.layer.getBounds(), { padding: [30, 30] });
            } catch (err) {}
          }
          prikaziNaseljaZaZupaniju(selVal);
        } else {
          if (plocaNaslov) plocaNaslov.textContent = 'Sve županije';
          if (plocaAkcijeTraka) plocaAkcijeTraka.style.display = 'flex';
          if (plocaChkZupOmot) plocaChkZupOmot.style.display = 'none';
          if (plocaChkNaseljaOmot) plocaChkNaseljaOmot.style.display = 'none';
          if (plocaOpcinaOmot) plocaOpcinaOmot.style.display = 'none';
          azurirajSelectOpcina(null);
          sinkronizirajVidljivostJedinica();
          prikaziNaseljaZaZupaniju(null);
        }

        renderirajListuJedinica(selVal);
      }

      function renderirajListuJedinica(selVal) {
        if (!plocaLista) return;
        var filterTerm = (plocaTrazilica ? plocaTrazilica.value : '').trim().toLowerCase();
        var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;

        var items = [];
        if (selVal === 'sve') {
          items = Object.values(muniLayers);
        } else if (selVal) {
          var cNum = parseInt(selVal, 10);
          items = (munisByCounty[cNum] || []);
        }

        var gradovi = [];
        var opcine = [];
        var naselja = [];

        items.forEach(function (item) {
          if (odabranaOpcinaId > 0 && item.id !== odabranaOpcinaId) {
            return;
          }
          if (filterTerm && item.name.toLowerCase().indexOf(filterTerm) === -1) {
            return;
          }
          if (item.isGrad) {
            gradovi.push(item);
          } else {
            opcine.push(item);
          }
        });

        // Naselja za odabranu županiju
        if (selVal && selVal !== 'sve') {
          var cNum = parseInt(selVal, 10);
          var rawNaselja = naseljaByCounty[cNum] || [];
          rawNaselja.forEach(function (n) {
            if (odabranaOpcinaId > 0 && n.muniId !== odabranaOpcinaId) {
              return;
            }
            if (filterTerm) {
              var matchesName = n.name.toLowerCase().indexOf(filterTerm) !== -1;
              var matchesMuni = n.muniName && n.muniName.toLowerCase().indexOf(filterTerm) !== -1;
              if (!matchesName && !matchesMuni) return;
            }
            naselja.push(n);
          });
        }

        // Abecedno sortiranje prema hrvatskim dijakriticima
        gradovi.sort(function (a, b) {
          return a.name.localeCompare(b.name, 'hr', { sensitivity: 'base' });
        });
        opcine.sort(function (a, b) {
          return a.name.localeCompare(b.name, 'hr', { sensitivity: 'base' });
        });
        naselja.sort(function (a, b) {
          return a.name.localeCompare(b.name, 'hr', { sensitivity: 'base' });
        });

        if (plocaPodnaslov) {
          var podnaslovTekst = gradovi.length + ' ' + uzBroj(gradovi.length, 'grad', 'grada', 'gradova') + ' · ' +
            opcine.length + ' ' + uzBroj(opcine.length, 'općina', 'općine', 'općina');
          if (selVal && selVal !== 'sve') {
            podnaslovTekst += ' · ' + naselja.length + ' ' + uzBroj(naselja.length, 'naselje', 'naselja', 'naselja');
          }
          plocaPodnaslov.textContent = podnaslovTekst;
        }

        var html = '';

        if (gradovi.length > 0) {
          html += '<div class="karta-grupa-zaglavlje karta-grupa-gradovi">' +
            '<span>Gradovi (' + gradovi.length + ')</span>' +
            '</div>';
          gradovi.forEach(function (g) {
            html += renderirajStavku(g);
          });
        }

        if (opcine.length > 0) {
          html += '<div class="karta-grupa-zaglavlje karta-grupa-opcine">' +
            '<span>Općine (' + opcine.length + ')</span>' +
            '</div>';
          opcine.forEach(function (o) {
            html += renderirajStavku(o);
          });
        }

        if (naselja.length > 0) {
          html += '<div class="karta-grupa-zaglavlje karta-grupa-naselja">' +
            '<span>Naselja (' + naselja.length + ')</span>' +
            '</div>';
          naselja.forEach(function (n) {
            html += renderirajNaseljeStavku(n);
          });
        } else if (selVal && selVal !== 'sve' && (!naseljaByCounty[cNum] || naseljaByCounty[cNum].length === 0)) {
          html += '<div class="karta-jedinice-ucitavanje">' +
            'Učitavanje naselja županije u tijeku...' +
            '</div>';
        }

        if (gradovi.length === 0 && opcine.length === 0 && naselja.length === 0) {
          html = '<div class="karta-jedinice-prazno">Nema jedinica koje odgovaraju pretrazi.</div>';
        }

        plocaLista.innerHTML = html;

        // Povezivanje događaja za gradove i općine
        plocaLista.querySelectorAll('.chk-muni-jedinica').forEach(function (chk) {
          chk.addEventListener('change', function () {
            var mid = parseInt(this.dataset.id, 10);
            postaviVidljivostJedinice(mid, this.checked);
          });
        });

        plocaLista.querySelectorAll('.btn-zumi').forEach(function (btn) {
          btn.addEventListener('click', function (e) {
            e.stopPropagation();
            var mid = parseInt(this.dataset.id, 10);
            zumiNaJedinicu(mid);
          });
        });

        plocaLista.querySelectorAll('.karta-jedinice-stavka[data-id]').forEach(function (el) {
          var mid = parseInt(el.dataset.id, 10);
          var item = muniLayers[mid];
          if (!item) return;
          el.addEventListener('mouseenter', function () {
            if (item.active && karta.hasLayer(item.layer)) {
              item.layer.setStyle({ weight: 3.5, fillOpacity: 0.45 });
            }
          });
          el.addEventListener('mouseleave', function () {
            if (item.active && karta.hasLayer(item.layer)) {
              var parentLayer = item.isGrad ? gradoviSloj : opcineSloj;
              if (parentLayer) parentLayer.resetStyle(item.layer);
            }
          });
        });

        // Povezivanje događaja za naselja
        plocaLista.querySelectorAll('.chk-naselje-jedinica').forEach(function (chk) {
          chk.addEventListener('change', function () {
            var sid = this.dataset.id;
            postaviVidljivostNaselja(sid, this.checked);
          });
        });

        plocaLista.querySelectorAll('.btn-zumi-naselje').forEach(function (btn) {
          btn.addEventListener('click', function (e) {
            e.stopPropagation();
            var sid = this.dataset.id;
            zumiNaNaselje(sid);
          });
        });

        plocaLista.querySelectorAll('.karta-jedinice-stavka[data-naselje-id]').forEach(function (el) {
          var sid = el.dataset.naseljeId;
          var item = naseljaLayers[sid];
          if (!item) return;
          el.addEventListener('mouseenter', function () {
            if (item.active && karta.hasLayer(naseljaSloj) && naseljaSloj.hasLayer(item.layer)) {
              item.layer.setStyle({ weight: 2.8, fillOpacity: 0.45, color: '#be123c' });
            }
          });
          el.addEventListener('mouseleave', function () {
            if (item.active && karta.hasLayer(naseljaSloj) && naseljaSloj.hasLayer(item.layer)) {
              item.layer.setStyle({ weight: 1.1, fillOpacity: 0.14, color: '#e11d48' });
            }
          });
        });
      }

      // Event listeneri za biranje županije i općine
      if (brziIzborZup) {
        brziIzborZup.addEventListener('change', function () {
          odaberiZupaniju(this.value, true);
        });
      }
      if (plocaIzborZup) {
        plocaIzborZup.addEventListener('change', function () {
          odaberiZupaniju(this.value, true);
        });
      }
      if (plocaSelectOpcina) {
        plocaSelectOpcina.addEventListener('change', function () {
          var mid = parseInt(this.value, 10);
          if (mid && muniLayers[mid]) {
            zumiNaJedinicu(mid);
          }
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaTrazilica) {
        plocaTrazilica.addEventListener('input', function () {
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }

      // Brze akcije
      if (plocaUpaliSve) {
        plocaUpaliSve.addEventListener('click', function () {
          trenutneJediniceUPloci().forEach(function (item) {
            item.active = true;
          });
          trenutnaNaseljaUPloci().forEach(function (nItem) {
            nItem.active = true;
          });
          if (chkNaselja && !chkNaselja.checked) {
            chkNaselja.checked = true;
            if (!karta.hasLayer(naseljaSloj)) karta.addLayer(naseljaSloj);
          }
          if (plocaChkNaselja) plocaChkNaselja.checked = true;
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaUgasiSve) {
        plocaUgasiSve.addEventListener('click', function () {
          trenutneJediniceUPloci().forEach(function (item) {
            item.active = false;
          });
          trenutnaNaseljaUPloci().forEach(function (nItem) {
            nItem.active = false;
          });
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaSamoGradovi) {
        plocaSamoGradovi.addEventListener('click', function () {
          trenutneJediniceUPloci().forEach(function (item) {
            item.active = item.isGrad;
          });
          trenutnaNaseljaUPloci().forEach(function (nItem) {
            nItem.active = false;
          });
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaSamoOpcine) {
        plocaSamoOpcine.addEventListener('click', function () {
          trenutneJediniceUPloci().forEach(function (item) {
            item.active = !item.isGrad;
          });
          trenutnaNaseljaUPloci().forEach(function (nItem) {
            nItem.active = false;
          });
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaSamoNaselja) {
        plocaSamoNaselja.addEventListener('click', function () {
          if (chkNaselja && !chkNaselja.checked) {
            chkNaselja.checked = true;
            if (!karta.hasLayer(naseljaSloj)) karta.addLayer(naseljaSloj);
          }
          if (plocaChkNaselja) plocaChkNaselja.checked = true;
          trenutneJediniceUPloci().forEach(function (item) {
            item.active = false;
          });
          trenutnaNaseljaUPloci().forEach(function (nItem) {
            nItem.active = true;
          });
          sinkronizirajVidljivostJedinica();
          sinkronizirajVidljivostNaselja();
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (selVal) renderirajListuJedinica(selVal);
        });
      }
      if (plocaZumiZupaniju) {
        plocaZumiZupaniju.addEventListener('click', function () {
          var odabranaOpcinaId = plocaSelectOpcina && plocaSelectOpcina.value ? parseInt(plocaSelectOpcina.value, 10) : 0;
          if (odabranaOpcinaId > 0 && muniLayers[odabranaOpcinaId]) {
            zumiNaJedinicu(odabranaOpcinaId);
            return;
          }
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (!selVal || selVal === 'sve') {
            var b = zupanijeSloj.getBounds();
            if (b.isValid()) karta.fitBounds(b, { padding: [20, 20] });
          } else {
            var cNum = parseInt(selVal, 10);
            var cInfo = zupanijeLayers[cNum];
            if (cInfo && cInfo.layer) {
              karta.fitBounds(cInfo.layer.getBounds(), { padding: [30, 30] });
            }
          }
        });
      }
      if (plocaChkZup) {
        plocaChkZup.addEventListener('change', function () {
          var selVal = plocaIzborZup ? plocaIzborZup.value : '';
          if (!selVal || selVal === 'sve') return;
          var cNum = parseInt(selVal, 10);
          var cInfo = zupanijeLayers[cNum];
          if (!cInfo) return;
          if (this.checked) {
            if (!karta.hasLayer(cInfo.layer)) karta.addLayer(cInfo.layer);
          } else {
            if (karta.hasLayer(cInfo.layer)) karta.removeLayer(cInfo.layer);
          }
        });
      }

      // Delegirani klik na gumbe u popupima
      karta.on('popupopen', function (e) {
        var el = e.popup.getElement();
        if (!el) return;
        var btnUgasi = el.querySelector('.btn-ugasi-jedinicu-popup');
        if (btnUgasi) {
          btnUgasi.addEventListener('click', function () {
            var mid = parseInt(this.dataset.id, 10);
            postaviVidljivostJedinice(mid, false);
            karta.closePopup();
          });
        }
        var btnUgasiNaselje = el.querySelector('.btn-ugasi-naselje-popup');
        if (btnUgasiNaselje) {
          btnUgasiNaselje.addEventListener('click', function () {
            var sid = this.dataset.id;
            postaviVidljivostNaselja(sid, false);
            karta.closePopup();
          });
        }
        var btnOtvoriZup = el.querySelector('.btn-otvori-jedinice-zupanije');
        if (btnOtvoriZup) {
          btnOtvoriZup.addEventListener('click', function () {
            var cid = parseInt(this.dataset.cid, 10);
            karta.closePopup();
            odaberiZupaniju(cid, false);
          });
        }
      });

      // Učitaj GeoJSON gradova i općina
      var opcineUrl = okvir.dataset.opcineUrl || '/territories/opcine.geojson';
      fetch(opcineUrl)
        .then(function (resp) {
          if (!resp.ok) throw new Error('HTTP ' + resp.status);
          return resp.json();
        })
        .then(function (muniData) {
          if (!muniData || !muniData.features) return;

          var gradoviFeatures = [];
          var opcineFeatures = [];

          muniData.features.forEach(function (f) {
            if (f.properties && f.properties.type === 'GRAD') {
              gradoviFeatures.push(f);
            } else {
              opcineFeatures.push(f);
            }
          });

          // Pomoćna funkcija za povezivanje događaja i popupa na gradove/općine
          function postaviMuniLayer(layer, p, isGrad) {
            var naziv = p.name || (isGrad ? 'Grad' : 'Općina');
            var tipNaziv = isGrad ? 'Grad' : 'Općina';
            var zupanija = p.county_name || '';
            var celnik = p.head_name || '';
            var titula = p.head_title || (isGrad ? 'Gradonačelnik' : 'Općinski načelnik');
            var stanovnistvo = p.population ? Number(p.population).toLocaleString('hr-HR') : '';
            var povrsina = p.area_sqkm ? Number(p.area_sqkm).toLocaleString('hr-HR') + ' km²' : '';
            var pcode = p.postal_code || '';
            var id = p.id || 0;
            var cid = p.county_id || 0;
            var email = p.email || '';
            var telefon = p.phone || '';
            var website = p.website || '';

            var slojJedinice = isGrad ? 'sloj-gradovi' : 'sloj-opcine';

            // Registriraj u index
            var muniItem = {
              id: id,
              name: naziv,
              type: isGrad ? 'GRAD' : 'OPCINA',
              isGrad: isGrad,
              countyId: cid,
              countyName: zupanija,
              postalCode: pcode,
              population: p.population || 0,
              layer: layer,
              active: true
            };
            muniLayers[id] = muniItem;
            if (!munisByCounty[cid]) munisByCounty[cid] = [];
            munisByCounty[cid].push(muniItem);

            layer.bindTooltip('<strong>' + escapeHtml(tipNaziv + ' ' + naziv) + '</strong>' +
              (zupanija ? '<br><small>' + escapeHtml(zupanija) + '</small>' : ''), {
              sticky: true,
              className: 'muni-tooltip'
            });

            layer.on('mouseover', function () {
              this.setStyle({
                weight: 3.2,
                fillOpacity: isGrad ? 0.35 : 0.30,
                color: isGrad ? '#4f46e5' : '#047857'
              });
            });
            layer.on('mouseout', function () {
              var parentLayer = isGrad ? gradoviSloj : opcineSloj;
              if (parentLayer) parentLayer.resetStyle(this);
            });

            var kontaktHtml = '';
            if (telefon) {
              kontaktHtml += '<div><strong>Tel:</strong> ' + escapeHtml(telefon) + '</div>';
            }
            if (email) {
              kontaktHtml += '<div><strong>Email:</strong> <a href="mailto:' + escapeHtml(email) + '">' + escapeHtml(email) + '</a></div>';
            }
            if (website) {
              kontaktHtml += '<div><strong>Web:</strong> <a href="' + escapeHtml(website) + '" target="_blank" rel="noopener">' + escapeHtml(website.replace(/^https?:\/\//, '')) + '</a></div>';
            }

            var popupHtml = '<div class="karta-popup sirok karta-muni-popup ' + slojJedinice + '">' +
              '<div class="karta-popup-naslov s-crtom">' +
              '<span>' + escapeHtml(tipNaziv + ' ' + naziv) + '</span>' +
              '<span class="karta-popup-znacka">' + tipNaziv + '</span>' +
              '</div>' +
              (zupanija ? '<div class="karta-popup-red karta-popup-opis"><strong>Županija:</strong> ' + escapeHtml(zupanija) + '</div>' : '') +
              (celnik ? '<div class="karta-popup-red"><strong>' + escapeHtml(titula) + ':</strong> ' + escapeHtml(celnik) + '</div>' : '') +
              (stanovnistvo ? '<div class="karta-popup-red"><strong>Stanovništvo:</strong> ' + escapeHtml(stanovnistvo) + '</div>' : '') +
              (povrsina ? '<div class="karta-popup-red"><strong>Površina:</strong> ' + escapeHtml(povrsina) + '</div>' : '') +
              (pcode ? '<div class="karta-popup-red"><strong>Poštanski broj:</strong> ' + escapeHtml(pcode) + '</div>' : '') +
              (kontaktHtml ? '<div class="karta-popup-kontakt">' + kontaktHtml + '</div>' : '') +
              '<div class="karta-popup-radnje">' +
              '<button type="button" class="karta-popup-gumb opasan btn-ugasi-jedinicu-popup" data-id="' + id + '">' +
              '<span>Ugasi ovaj ' + (isGrad ? 'grad' : 'općinu') + ' s karte</span>' +
              '</button>' +
              '<div class="karta-popup-radnje-red">' +
              (id ? '<a href="/territories/municipalities/' + id + '" class="karta-popup-gumb">Detalji ' + (isGrad ? 'grada' : 'općine') + '</a>' : '') +
              (cid ? '<a href="/territories?tab=municipalities&county_id=' + cid + '" class="karta-popup-gumb sporedni">Tablica</a>' : '') +
              '</div>' +
              '</div>' +
              '</div>';

            layer.bindPopup(popupHtml);
          }

          // 1. Sloj gradova u gradoviPane (zIndex 450)
          gradoviSloj = L.geoJSON(gradoviFeatures, {
            pane: 'gradoviPane',
            style: function () {
              return {
                color: '#7c3aed',
                weight: 1.8,
                opacity: 0.95,
                fillColor: '#8b5cf6',
                fillOpacity: 0.16,
                className: 'grad-poligon'
              };
            },
            onEachFeature: function (feat, layer) {
              postaviMuniLayer(layer, feat.properties || {}, true);
            }
          });

          // 2. Sloj općina u opcinePane (zIndex 450)
          opcineSloj = L.geoJSON(opcineFeatures, {
            pane: 'opcinePane',
            style: function () {
              return {
                color: '#059669',
                weight: 1.3,
                opacity: 0.9,
                fillColor: '#10b981',
                fillOpacity: 0.12,
                className: 'opcina-poligon'
              };
            },
            onEachFeature: function (feat, layer) {
              postaviMuniLayer(layer, feat.properties || {}, false);
            }
          });

          if (chkGrad && chkGrad.checked) {
            gradoviSloj.addTo(karta);
          }
          if (chkOpc && chkOpc.checked) {
            opcineSloj.addTo(karta);
          }

          azurirajKontroluSlojeva();

          // Ako je županija već odabrana u URL-u ili filteru, osvježi prikaz u ploči
          var inicijalnaZup = brziIzborZup ? brziIzborZup.value : '';
          if (inicijalnaZup) {
            odaberiZupaniju(inicijalnaZup, false);
          }

          var urlParams = new URLSearchParams(window.location.search);
          if (urlParams.get('naselja') === '1' && chkNaselja) {
            chkNaselja.checked = true;
            chkNaselja.dispatchEvent(new Event('change'));
          }

          if (loadingEl) {
            loadingEl.style.display = 'none';
          }
        })
        .catch(function () {
          if (loadingEl) {
            loadingEl.innerHTML = '<span class="karta-popup-tekst-greske">Greška učitavanja gradova i općina</span>';
          }
        });
    });
  });
})();


// Naslovna: ploča "Vrijeme i vode" učitava se naknadno. Gumb "Moja lokacija"
// postoji samo kad preglednik smije dati lokaciju (https ili localhost).
(function () {
  function ucitaj(okvir, upit) {
    fetch(okvir.dataset.url + (upit || ''), { credentials: 'same-origin' })
      .then(function (r) { return r.ok ? r.text() : Promise.reject(r.status); })
      .then(function (html) {
        okvir.innerHTML = html;
        slaziBilten(okvir);
        var gumb = okvir.querySelector('.vrijeme-lokacija');
        if (!gumb || !window.isSecureContext || !navigator.geolocation) return;
        gumb.hidden = false;
        gumb.addEventListener('click', function () {
          gumb.disabled = true;
          navigator.geolocation.getCurrentPosition(function (p) {
            ucitaj(okvir, '?lat=' + p.coords.latitude.toFixed(4) + '&lon=' + p.coords.longitude.toFixed(4));
          }, function () { gumb.disabled = false; gumb.textContent = 'Lokacija nije dopuštena'; }, { timeout: 10000 });
        });
      })
      .catch(function () {
        okvir.innerHTML = '<div class="vrijeme-ploca-cekanje">Vrijeme i vode trenutno nisu dostupni.</div>';
      });
  }
  // Bilten kao zid fotografija: kartice rijeka idu u stupce, svaka u onaj
  // koji je trenutno najniži, pa kratke rijeke popune prostor ispod dugih.
  // Mreža ima retke od 4 px, a kartica zauzme onoliko redaka kolika je.
  function slaziBilten(okvir) {
    var tijelo = okvir.querySelector('.vrijeme-kartica-bilten .vrijeme-kartica-tijelo');
    if (!tijelo) return;
    tijelo.classList.add('vrijeme-zid');
    var red = 4, razmak = 12;
    function slozi() {
      tijelo.querySelectorAll(':scope > *').forEach(function (k) {
        k.style.gridRowEnd = 'auto';
        var visina = k.getBoundingClientRect().height;
        k.style.gridRowEnd = 'span ' + Math.ceil((visina + razmak) / red);
      });
    }
    // Dugi opis (Drava) skraćen je na nekoliko redaka, da kartice budu
    // slične veličine; tko želi cijeli, proširi karticu.
    tijelo.querySelectorAll('.vrijeme-rijeka-tijelo').forEach(function (t) {
      if (t.scrollHeight <= t.clientHeight + 2) return;
      var gumb = document.createElement('button');
      gumb.type = 'button';
      gumb.className = 'vrijeme-rijeka-vise';
      gumb.textContent = 'opširnije';
      gumb.setAttribute('aria-expanded', 'false');
      gumb.addEventListener('click', function () {
        var otvoreno = t.classList.toggle('otvoreno');
        gumb.textContent = otvoreno ? 'sažetije' : 'opširnije';
        gumb.setAttribute('aria-expanded', otvoreno ? 'true' : 'false');
        slozi();
      });
      t.after(gumb);
    });
    slozi();
    var cekaj;
    window.addEventListener('resize', function () { clearTimeout(cekaj); cekaj = setTimeout(slozi, 150); });
  }
  document.addEventListener('DOMContentLoaded', function () {
    var okvir = document.getElementById('vrijeme-podrucja');
    if (okvir && okvir.dataset.url) ucitaj(okvir, '');
  });
})();

// Postotak otvorenosti zapornice vidi se samo kad je zapornica otvorena
// Postotak plovećeg leda pita se samo uz ledohod
document.addEventListener('change', function (e) {
  if (!e.target || e.target.id !== 'led') return;
  var polje = document.querySelector('[data-led-postotak]');
  if (polje) polje.hidden = e.target.value !== 'ledohod';
});

document.addEventListener('change', function (e) {
  if (!e.target || e.target.id !== 'gate') return;
  var polje = document.querySelector('[data-zapornica-postotak]');
  if (polje) polje.hidden = e.target.value !== 'OTVORENA';
});

// Gumb ± uz polje vodostaja i temperature mijenja predznak: brojčana i
// decimalna tipkovnica na mobitelu (iPhone) nemaju znak minus
document.addEventListener('click', function (e) {
  var gumb = e.target.closest && e.target.closest('[data-predznak-za]');
  if (!gumb) return;
  var polje = document.getElementById(gumb.getAttribute('data-predznak-za'));
  if (!polje) return;
  var v = polje.value.trim();
  polje.value = v.charAt(0) === '-' ? v.slice(1) : '-' + v.replace(/^\+/, '');
  polje.dispatchEvent(new Event('input', { bubbles: true }));
  polje.focus();
});

// Polja datuma i vremena primaju samo cijele minute. Safari pri upisu u
// prazno polje uzme trenutno vrijeme sa sekundama i zadrži ih skrivene kad
// osoba promijeni sat i minute, pa obrazac odbije s „Nevažeća vrijednost”.
// Sekunde se zato brišu pri svakoj promjeni i prije slanja obrasca (klik na
// gumb dolazi prije provjere polja).
(function () {
  'use strict';
  function bezSekundi(polje) {
    if (polje && polje.type === 'datetime-local' && polje.value.length > 16) {
      polje.value = polje.value.slice(0, 16);
    }
  }
  ['input', 'change'].forEach(function (vrsta) {
    document.addEventListener(vrsta, function (ev) { bezSekundi(ev.target); }, true);
  });
  document.addEventListener('click', function (ev) {
    var gumb = ev.target.closest && ev.target.closest('button, input[type=submit]');
    if (!gumb || !gumb.form) return;
    gumb.form.querySelectorAll('input[type=datetime-local]').forEach(bezSekundi);
  }, true);
})();

// Upisano se vraća tek kad su se karta i ostale skripte stranice pokrenule:
// karta na početku upiše spremljenu točku, a polja prate tek od tada.
document.addEventListener("DOMContentLoaded", () => {
  initZadrziUpisano();
});
