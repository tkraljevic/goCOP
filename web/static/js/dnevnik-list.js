// List dnevnika usluga: svaki gumb na stranici je zaseban obrazac, pa šalje
// samo svoja polja. Uvjeti i novi upis koji nisu spremljeni tako bi se tiho
// izgubili kad se pritisne nešto drugo.
//
// - „Spremi uvjete” dok je započet novi upis šalje uvjete u pozadini:
//   stranica se ne učitava ponovno, pa novi upis ostaje kakav jest.
// - „Upiši” dok uvjeti nisu spremljeni pita treba li ih spremiti zajedno s
//   upisom; uvjeti se tada spreme u pozadini, a upis se šalje tek kad oni
//   prođu.
// - Svaki drugi obrazac lista pita prije nego što nešto odbaci.
//
// Izmjena se gleda prema onome što je poslužitelj poslao (defaultValue i
// srodni), pa natrag i naprijed u pregledniku ne prevare provjeru. Bez
// skripte „Potvrdi list” pita svojim onsubmit.
(function () {
  "use strict";

  var skripta = document.currentScript;
  var dnevnik = skripta && skripta.dataset.dnevnik;
  if (!dnevnik) return;

  // „Povuci vrijeme i vodostaje” šalje i polje Vodostaji, pa se ono tada
  // ne gubi.
  var VODOSTAJI = "water_levels";
  var SPREMLJENO = "Uvjeti na listu su spremljeni.";
  var ISTEKLA = "Uvjeti nisu spremljeni: prijava je istekla. Prijavi se u drugoj kartici, pa ih spremi ponovno; upisano je ostalo na stranici.";
  var PREKID = "Uvjeti nisu spremljeni: veza s poslužiteljem je prekinuta. Upisano je ostalo na stranici; pokušaj ponovno.";
  var CUDNO = "Uvjeti nisu spremljeni: poslužitelj nije odgovorio kako treba. Upisano je ostalo na stranici; pokušaj ponovno.";

  var uvjeti = document.querySelector("form.lista-uvjeti");
  var upis = document.querySelector("form.lista-novi-upis");
  var potvrdi = document.querySelector("form.lista-potvrdi");
  // Skripta pita sama, zajedno s upozorenjem, pa onsubmit ne smije pitati
  // drugi put.
  if (potvrdi) {
    potvrdi.onsubmit = null;
    potvrdi.removeAttribute("onsubmit");
  }

  function izvorniIzbor(s) {
    for (var i = 0; i < s.options.length; i++) {
      if (s.options[i].defaultSelected) return i;
    }
    return s.options.length ? 0 : -1;
  }

  // Jednoredno polje izbaci prijelom retka iz vrijednosti, a defaultValue
  // ga zadrži; textarea prijelom \r\n pretvori u \n.
  function bezPrijeloma(e, v) {
    return e.tagName === "TEXTAREA" ? String(v).replace(/\r\n?/g, "\n") : String(v).replace(/[\r\n]+/g, "");
  }

  function poljeMijenjano(e) {
    if (!e.name || e.disabled || e.type === "hidden" || e.tagName === "BUTTON") return false;
    if (e.type === "checkbox" || e.type === "radio") return e.checked !== e.defaultChecked;
    if (e.tagName === "SELECT") return e.selectedIndex !== izvorniIzbor(e);
    return bezPrijeloma(e, e.value) !== bezPrijeloma(e, e.defaultValue);
  }

  function mijenjan(f, osim) {
    return !!f && Array.prototype.some.call(f.elements, function (e) {
      return e.name !== osim && poljeMijenjano(e);
    });
  }

  // Dok slanje traje, gumbi uvjeta i novog upisa su zauzeti, pa dvostruki
  // klik i spor odgovor ne pošalju isto dvaput.
  var zauzeto = false;
  function zauzmi(da) {
    zauzeto = da;
    [uvjeti, upis].forEach(function (f) {
      if (!f) return;
      Array.prototype.forEach.call(f.querySelectorAll("button"), function (b) {
        if (da) {
          b.dataset.biloZauzeto = b.disabled ? "1" : "";
          b.disabled = true;
        } else if ("biloZauzeto" in b.dataset) {
          b.disabled = b.dataset.biloZauzeto === "1";
          delete b.dataset.biloZauzeto;
        }
      });
    });
  }

  function poruka(f, tekst, uspjeh) {
    var stara = f.querySelector(".lista-poruka");
    if (stara) stara.remove();
    var n = document.createElement("div");
    n.className = "alert " + (uspjeh ? "alert-success" : "alert-danger") + " lista-poruka";
    n.setAttribute("role", uspjeh ? "status" : "alert");
    n.textContent = tekst;
    var naslov = f.querySelector("h2");
    if (naslov) naslov.after(n); else f.prepend(n);
  }

  // Šalje uvjete u pozadini. Uspjeh je samo preusmjerenje natrag na list
  // s porukom o uspjehu: tada obrazac uvjeta postane onaj iz odgovora (s
  // pravim vodostaji_prije). Inače se pokaže poruka i ništa se ne mijenja.
  // Vraća obećanje s true kad su uvjeti spremljeni.
  function spremiUvjete() {
    var f = uvjeti;
    zauzmi(true);
    // Tijelo kao kod običnog slanja (application/x-www-form-urlencoded):
    // poslužitelj čita obrazac s ParseForm, koji multipart ne čita, pa bi
    // FormData spremio prazne uvjete.
    return fetch(f.action, { method: "POST", body: new URLSearchParams(new FormData(f)), credentials: "same-origin" })
      .then(function (odg) {
        var adresa = new URL(odg.url, location.href);
        if (adresa.pathname === "/login") return { greska: ISTEKLA };
        if (!odg.ok || adresa.pathname !== location.pathname) return { greska: CUDNO };
        if (adresa.searchParams.get("error")) return { greska: adresa.searchParams.get("error") };
        if (!adresa.searchParams.get("success")) return { greska: CUDNO };
        return odg.text().then(function (html) {
          return { uspjeh: adresa.searchParams.get("success"), html: html };
        });
      }, function () {
        return { greska: PREKID };
      })
      .then(function (ishod) {
        zauzmi(false);
        if (ishod.greska) {
          poruka(f, ishod.greska, false);
          return false;
        }
        var novi = new DOMParser().parseFromString(ishod.html, "text/html").querySelector("form.lista-uvjeti");
        if (novi) {
          novi = document.importNode(novi, true);
          f.replaceWith(novi);
          uvjeti = novi;
        }
        poruka(uvjeti, ishod.uspjeh || SPREMLJENO, true);
        return true;
      });
  }

  // Šalje obrazac mimo provjere: provjera je već pitala.
  var propusti = null;
  function posalji(f, gumb) {
    propusti = f;
    if (gumb && gumb.form === f) f.requestSubmit(gumb); else f.requestSubmit();
  }

  function pitanje(f, uvjetiMijenjani, upisMijenjan) {
    var potvrda = f.dataset.potvrda || "";
    var sto;
    if (uvjetiMijenjani && upisMijenjan) {
      sto = "Uvjeti na listu i novi upis nisu spremljeni i izgubit će se.";
    } else if (uvjetiMijenjani) {
      sto = "Uvjeti na listu nisu spremljeni i izgubit će se.";
    } else if (upisMijenjan) {
      sto = "Novi upis nije spremljen i izgubit će se.";
    } else {
      return potvrda;
    }
    return sto + " " + (potvrda ? potvrda.replace(/\?$/, " bez spremanja?") : "Nastaviti bez spremanja?");
  }

  function zaustavi(e) {
    e.preventDefault();
    e.stopPropagation();
  }

  var put = "/dnevnici/" + dnevnik + "/";
  function obrazacLista(f) {
    return !!f && (f.method || "").toLowerCase() === "post" && new URL(f.action, location.href).pathname.indexOf(put) === 0;
  }

  // Faza hvatanja: pitanje ide prije prompta za razlog poništenja, a uz
  // „Odustani” se prompt i ne otvori.
  document.addEventListener("submit", function (e) {
    var f = e.target;
    if (e.defaultPrevented || !obrazacLista(f)) return;
    if (propusti === f) {
      propusti = null;
      return;
    }
    if (zauzeto) {
      zaustavi(e);
      return;
    }
    var gumb = e.submitter;
    var povuci = f === uvjeti && gumb && gumb.hasAttribute("formaction");
    if (f === uvjeti && !povuci) {
      if (mijenjan(upis)) {
        zaustavi(e);
        spremiUvjete();
      }
      return;
    }
    if (f === upis && mijenjan(uvjeti)) {
      zaustavi(e);
      if (window.confirm("Uvjeti na listu nisu spremljeni. Spremiti ih zajedno s upisom?")) {
        spremiUvjete().then(function (spremljeno) {
          if (spremljeno) posalji(upis, gumb);
        });
      } else if (window.confirm(pitanje(f, true, false).replace("Nastaviti bez spremanja?", "Upisati bez njih?"))) {
        posalji(upis, gumb);
      }
      return;
    }
    var p = f === upis ? "" : pitanje(f, mijenjan(uvjeti, povuci ? VODOSTAJI : ""), mijenjan(upis));
    if (p && !window.confirm(p)) zaustavi(e);
  }, true);

  // Obrazac koji odlazi zauzme gumbe tek nakon što su svi slušači rekli
  // svoje (prompt za razlog, pitanje), i tek iza ovog trenutka, da gumb
  // koji je poslao obrazac još uđe u poslano.
  document.addEventListener("submit", function (e) {
    if (!e.defaultPrevented && (e.target === uvjeti || e.target === upis)) {
      setTimeout(function () { zauzmi(true); }, 0);
    }
  });
  // Natrag u pregledniku vrati stranicu iz predmemorije sa zauzetim gumbima.
  window.addEventListener("pageshow", function () {
    if (zauzeto) zauzmi(false);
  });
})();
