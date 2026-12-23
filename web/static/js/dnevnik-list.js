// List dnevnika usluga: svaki gumb na stranici je zaseban obrazac, pa šalje
// samo svoja polja. Uvjeti i novi upis koji nisu spremljeni tako bi se tiho
// izgubili kad se pritisne nešto drugo.
//
// - „Spremi uvjete” i „Povuci” čuvaju započet novi upis, a „Upiši” čuva
//   nespremljene uvjete: mijenjana polja spreme se u pregledniku i vrate
//   nakon učitavanja istog lista, uz natpis da još nisu spremljena.
// - Svaki drugi obrazac lista prije slanja pita kad bi se nešto izgubilo,
//   a pita i kad se nacrt ne da spremiti.
//
// Izmjena se gleda prema onome što je poslužitelj poslao (defaultValue i
// srodni), pa natrag i naprijed u pregledniku ne prevare provjeru. Vraćaju
// se samo polja koja je korisnik mijenjao, da staro polje ne pregazi ono
// što je netko drugi u međuvremenu upisao.
(function () {
  "use strict";

  var skripta = document.currentScript;
  var list = skripta && skripta.dataset.list;
  var dnevnik = skripta && skripta.dataset.dnevnik;
  var korisnik = skripta && skripta.dataset.korisnik;
  if (!list || !dnevnik || !korisnik) return;

  var ROK_NACRTA = 10 * 60 * 1000;
  var PREFIKS = "dnevnik-list-nacrt:";
  // Polja prilika: uz njih se vraća i weather_edited, da se ručno upisane
  // prilike ne zamijene povučenima.
  var PRILIKE = { temperature: true, wind_from: true, wind_to: true, pressure: true, precipitation: true };
  var NATPIS = { uvjeti: "Uvjeti još nisu spremljeni.", upis: "Novi upis još nije spremljen." };

  function obrazac(klasa) {
    return document.querySelector("form." + klasa);
  }

  function izvorniIzbor(s) {
    for (var i = 0; i < s.options.length; i++) {
      if (s.options[i].defaultSelected) return i;
    }
    return s.options.length ? 0 : -1;
  }

  function poljeMijenjano(e) {
    if (!e.name || e.disabled || e.type === "hidden") return false;
    if (e.type === "checkbox" || e.type === "radio") return e.checked !== e.defaultChecked;
    if (e.tagName === "SELECT") return e.selectedIndex !== izvorniIzbor(e);
    if (e.tagName === "BUTTON") return false;
    return e.value !== e.defaultValue;
  }

  function mijenjan(f) {
    return !!f && Array.prototype.some.call(f.elements, poljeMijenjano);
  }

  function kljuc(ime) {
    return PREFIKS + korisnik + ":" + list + ":" + ime;
  }

  // Samo mijenjana polja, svako s rednim mjestom među poljima istog imena,
  // da se retci osoblja i strojeva ne pomaknu.
  function mijenjanaPolja(f) {
    var polja = [];
    var redom = {};
    var prilike = false;
    Array.prototype.forEach.call(f.elements, function (e) {
      if (!e.name) return;
      var i = redom[e.name] || 0;
      redom[e.name] = i + 1;
      if (!poljeMijenjano(e)) return;
      if (PRILIKE[e.name]) prilike = true;
      polja.push([e.name, i, e.type === "checkbox" || e.type === "radio" ? e.checked : e.value]);
    });
    if (prilike && f.elements.namedItem("weather_edited")) polja.push(["weather_edited", 0, "1"]);
    return polja;
  }

  // Vraća false kad se nacrt ne da spremiti (bez spremišta, puno).
  function spremiNacrt(ime, f) {
    try {
      sessionStorage.setItem(kljuc(ime), JSON.stringify({ kad: Date.now(), polja: mijenjanaPolja(f) }));
      return true;
    } catch (greska) {
      return false;
    }
  }

  // Nacrt koji nitko neće preuzeti (istekao, drugog korisnika) se briše.
  function pocistiNacrte() {
    try {
      for (var i = sessionStorage.length - 1; i >= 0; i--) {
        var k = sessionStorage.key(i);
        if (!k || k.indexOf(PREFIKS) !== 0) continue;
        var zapis = null;
        try { zapis = JSON.parse(sessionStorage.getItem(k)); } catch (greska) { zapis = null; }
        if (k.indexOf(PREFIKS + korisnik + ":") !== 0 || !zapis || Date.now() - zapis.kad > ROK_NACRTA) {
          sessionStorage.removeItem(k);
        }
      }
    } catch (greska) {
      // bez spremišta nema ni nacrta
    }
  }

  function uzmiNacrt(ime) {
    try {
      var zapis = JSON.parse(sessionStorage.getItem(kljuc(ime)) || "null");
      sessionStorage.removeItem(kljuc(ime));
      return zapis && zapis.polja ? zapis : null;
    } catch (greska) {
      return null;
    }
  }

  // Dodatni retci osoblja i strojeva dodaju se prije vraćanja, istom
  // funkcijom kao gumb „+ Još jedan redak”.
  function dodajRetke(f, polja) {
    var treba = {};
    polja.forEach(function (p) { treba[p[0]] = Math.max(treba[p[0]] || 0, p[1] + 1); });
    [["staff-rows", "staff_name", "staff_n", "uloge"], ["machine-rows", "machine_name", "machine_n", "strojevi"]].forEach(function (r) {
      var trazi = Math.max(treba[r[1]] || 0, treba[r[2]] || 0);
      while (typeof window.addCountRow === "function" && f.querySelectorAll('[name="' + r[1] + '"]').length < trazi) {
        window.addCountRow(r[0], r[1], r[2], r[3]);
      }
    });
  }

  function natpis(ime, f) {
    if (!f || f.querySelector(".lista-nacrt")) return;
    var n = document.createElement("div");
    n.className = "alert alert-warning lista-nacrt";
    n.setAttribute("role", "status");
    n.textContent = NATPIS[ime];
    var naslov = f.querySelector("h2");
    if (naslov) naslov.after(n); else f.prepend(n);
  }

  function vratiNacrt(ime, f, zapis) {
    dodajRetke(f, zapis.polja);
    var vraceno = false;
    zapis.polja.forEach(function (p) {
      var e = f.querySelectorAll('[name="' + p[0] + '"]')[p[1]];
      if (!e) return;
      if (e.type === "checkbox" || e.type === "radio") {
        e.checked = p[2] === true;
      } else {
        e.value = p[2];
      }
      if (e.tagName === "SELECT") e.dispatchEvent(new Event("change"));
      vraceno = true;
    });
    if (vraceno) natpis(ime, f);
  }

  // List je u međuvremenu potvrđen ili pun, pa obrasca za novi upis nema:
  // tekst se pokaže da se može kopirati.
  function pokaziTekstUpisa(zapis) {
    var tekst = zapis.polja.filter(function (p) { return p[0] === "text"; }).map(function (p) { return p[2]; }).join("");
    var odjeljak = document.getElementById("upisi");
    if (!tekst || !odjeljak) return;
    var okvir = document.createElement("div");
    okvir.className = "alert alert-warning lista-nacrt";
    okvir.setAttribute("role", "status");
    var p = document.createElement("p");
    p.textContent = "Novi upis nije spremljen: list je u međuvremenu potvrđen ili pun. Tekst upisa možeš kopirati:";
    var polje = document.createElement("textarea");
    polje.className = "form-control";
    polje.readOnly = true;
    polje.rows = 4;
    polje.value = tekst;
    okvir.append(p, polje);
    odjeljak.append(okvir);
  }

  function pitanje(f, uvjetiMijenjani, upisMijenjan) {
    var potvrda = f.dataset.potvrda || "";
    var sto;
    var kako;
    if (uvjetiMijenjani && upisMijenjan) {
      sto = "Uvjeti i novi upis nisu spremljeni i izgubit će se.";
      kako = "Za spremanje odustani i pritisni „Spremi uvjete”, pa „Upiši”.";
    } else if (uvjetiMijenjani) {
      sto = "Uvjeti na listu nisu spremljeni i izgubit će se.";
      kako = "Za spremanje odustani i pritisni „Spremi uvjete”.";
    } else if (upisMijenjan) {
      sto = "Novi upis nije spremljen i izgubit će se.";
      kako = "Za spremanje odustani i pritisni „Upiši”.";
    } else {
      return potvrda;
    }
    var nastavak = potvrda ? potvrda.replace(/\?$/, " bez toga?") : "Nastaviti bez toga?";
    return sto + " " + nastavak + " " + kako;
  }

  var uvjeti = obrazac("lista-uvjeti");
  var upis = obrazac("lista-novi-upis");
  pocistiNacrte();
  var nacrtUvjeta = uzmiNacrt("uvjeti");
  var nacrtUpisa = uzmiNacrt("upis");
  if (nacrtUvjeta && uvjeti) vratiNacrt("uvjeti", uvjeti, nacrtUvjeta);
  if (nacrtUpisa && upis) vratiNacrt("upis", upis, nacrtUpisa);
  if (nacrtUpisa && !upis) pokaziTekstUpisa(nacrtUpisa);
  // Natrag i naprijed vrate upisano bez nacrta: natpis i tada kaže da nije
  // spremljeno. pageshow dolazi nakon što preglednik vrati polja.
  window.addEventListener("pageshow", function () {
    if (mijenjan(uvjeti)) natpis("uvjeti", uvjeti);
    if (mijenjan(upis)) natpis("upis", upis);
  });

  // Prije slanja: drugi obrazac se sprema u nacrt, a kad to ne ide, pita se.
  function smijePoslati(f) {
    if (f === uvjeti) {
      return !mijenjan(upis) || spremiNacrt("upis", upis) || window.confirm(pitanje(f, false, true));
    }
    if (f === upis) {
      return !mijenjan(uvjeti) || spremiNacrt("uvjeti", uvjeti) || window.confirm(pitanje(f, true, false));
    }
    var p = pitanje(f, mijenjan(uvjeti), mijenjan(upis));
    return !p || window.confirm(p);
  }

  var put = "/dnevnici/" + dnevnik + "/";
  // Faza hvatanja: pitanje ide prije prompta za razlog poništenja, a uz
  // „Odustani” se prompt i ne otvori.
  document.addEventListener("submit", function (e) {
    var f = e.target;
    if (e.defaultPrevented || !f || (f.method || "").toLowerCase() !== "post") return;
    if (new URL(f.action, location.href).pathname.indexOf(put) !== 0) return;
    if (!smijePoslati(f)) {
      e.preventDefault();
      e.stopPropagation();
    }
  }, true);
})();
