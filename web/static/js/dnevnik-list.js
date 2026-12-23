// List dnevnika usluga: svaki gumb na stranici je zaseban obrazac, pa šalje
// samo svoja polja. Uvjeti i novi upis koji nisu spremljeni tako bi se tiho
// izgubili kad se pritisne nešto drugo.
//
// - „Spremi uvjete” uvijek šalje uvjete u pozadini: stranica se ne učitava
//   ponovno, pa novi upis ostaje kakav jest, a odbijeno spremanje ništa ne
//   briše.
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
  var NISU = "Uvjeti nisu spremljeni";
  var ISTEKLA = "Uvjeti nisu spremljeni: prijava je istekla. Prijavi se u drugoj kartici, pa ih spremi ponovno; upisano je ostalo na stranici.";
  var NE_ZNA_SE = "Ne zna se jesu li uvjeti spremljeni: veza je prekinuta. Upisano je ostalo na stranici; spremi ih ponovno.";
  var CUDNO = "Uvjeti nisu spremljeni: poslužitelj nije odgovorio kako treba. Upisano je ostalo na stranici; pokušaj ponovno.";
  var ZABRANJENO = "Uvjeti nisu spremljeni: poslužitelj nije dopustio izmjenu lista. Upisano je ostalo na stranici.";
  var BEZ_UPISA = "Upis nije poslan jer uvjeti nisu spremljeni.";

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

  function makniPoruke() {
    Array.prototype.forEach.call(document.querySelectorAll(".lista-poruka"), function (n) { n.remove(); });
  }

  // Poruka stoji odmah ispod reda s pritisnutim gumbom, da je korisnik vidi
  // i na mobitelu, gdje je vrh obrasca daleko iznad.
  function poruka(gumb, tekst, uspjeh) {
    makniPoruke();
    var n = document.createElement("div");
    n.className = "alert " + (uspjeh ? "alert-success" : "alert-danger") + " lista-poruka";
    n.setAttribute("role", uspjeh ? "status" : "alert");
    n.textContent = tekst;
    var red = (gumb.closest && gumb.closest(".lista-gumbi")) || gumb;
    red.after(n);
    if (n.scrollIntoView) n.scrollIntoView({ block: "nearest" });
  }

  // Natpis „Spremam…” na pritisnutom gumbu (odziv.js); vraća gotovo().
  function cekaj() {
    return window.odziv && window.odziv.gumb ? window.odziv.gumb("Spremam…") : function () {};
  }

  // Razlog uz 403 poslužitelj šalje kao običan tekst (http.Error).
  function razlogOdbijanja(odg) {
    var vrsta = (odg.headers && odg.headers.get && odg.headers.get("Content-Type")) || "";
    if (vrsta.indexOf("text/plain") !== 0) return Promise.resolve({ greska: ZABRANJENO });
    return odg.text().then(function (t) {
      t = String(t).trim();
      return { greska: t && t.length <= 400 ? "Uvjeti nisu spremljeni: " + t : ZABRANJENO };
    });
  }

  // Što je odgovor na spremanje uvjeta: { uspjeh, html } ili { greska }.
  // Uspjeh je samo preusmjerenje natrag na list s porukom o uspjehu.
  function procitaj(odg) {
    var adresa = new URL(odg.url, location.href);
    if (adresa.pathname === "/login") return { greska: ISTEKLA };
    if (odg.status === 403) return razlogOdbijanja(odg);
    if (!odg.ok || adresa.pathname !== location.pathname) return { greska: CUDNO };
    // poruka poslužitelja ne kaže uvijek da ništa nije spremljeno
    var greska = adresa.searchParams.get("error");
    if (greska) return { greska: greska.indexOf(NISU) === 0 ? greska : NISU + ": " + greska };
    if (!adresa.searchParams.get("success")) return { greska: CUDNO };
    return odg.text().then(function (html) {
      return { uspjeh: adresa.searchParams.get("success"), html: html };
    });
  }

  // Naslov lista i ekipa za „Novi list” nose oznaku ekipe s uvjeta, pa ih
  // se uzme iz odgovora.
  function osvjeziOkolo(stranica) {
    var naslov = stranica.querySelector("h1.page-title"), stari = document.querySelector("h1.page-title");
    if (naslov && stari) stari.replaceWith(document.importNode(naslov, true));
    var ekipa = stranica.querySelector("#novi-list-ekipa"), moja = document.querySelector("#novi-list-ekipa");
    if (ekipa && moja) {
      if (moja.value === moja.defaultValue) moja.value = ekipa.defaultValue;
      moja.defaultValue = ekipa.defaultValue;
    }
  }

  // Šalje uvjete u pozadini. Dok slanje traje, obrazac uvjeta je inert:
  // što bi se tada upisalo, odgovor bi zamijenio. Nakon uspjeha obrazac
  // uvjeta postane onaj iz odgovora (s pravim vodostaji_prije), a fokus
  // ostane na istom gumbu. Inače se uz gumb pokaže poruka i ništa se ne
  // mijenja. Vraća obećanje s true kad su uvjeti spremljeni.
  function spremiUvjete(gumb, uzUpis) {
    var f = uvjeti;
    var dodatak = uzUpis ? " " + BEZ_UPISA : "";
    makniPoruke();
    if (!f.reportValidity()) {
      if (uzUpis) poruka(gumb, "Uvjeti nisu spremljeni: jedno polje nije ispravno upisano." + dodatak, false);
      return Promise.resolve(false);
    }
    // Tijelo kao kod običnog slanja (application/x-www-form-urlencoded):
    // poslužitelj čita obrazac s ParseForm, koji multipart ne čita, pa bi
    // FormData spremio prazne uvjete. Polja se skupe prije inert.
    var tijelo = new URLSearchParams(new FormData(f));
    var redniGumb = Array.prototype.indexOf.call(f.querySelectorAll("button"), gumb);
    var gotovo = cekaj();
    zauzmi(true);
    f.inert = true;
    return fetch(f.action, { method: "POST", body: tijelo, credentials: "same-origin" })
      .then(procitaj, function () { return { greska: NE_ZNA_SE }; })
      .catch(function () { return { greska: NE_ZNA_SE }; })
      .then(function (ishod) {
        f.inert = false;
        zauzmi(false);
        gotovo();
        if (ishod.greska) {
          poruka(gumb, ishod.greska + dodatak, false);
          return false;
        }
        var stranica = new DOMParser().parseFromString(ishod.html, "text/html");
        var novi = stranica.querySelector("form.lista-uvjeti");
        if (novi) {
          novi = document.importNode(novi, true);
          f.replaceWith(novi);
          uvjeti = novi;
          if (redniGumb >= 0) gumb = novi.querySelectorAll("button")[redniGumb] || gumb;
        }
        osvjeziOkolo(stranica);
        if (!uzUpis) {
          poruka(gumb, ishod.uspjeh || SPREMLJENO, true);
          if (gumb.focus) gumb.focus();
        }
        return true;
      });
  }

  // Šalje obrazac mimo provjere: provjera je već pitala. Preglednik
  // requestSubmit odbije bez događaja (polje nije ispravno), pa se propusti
  // poništi i tada.
  var propusti = null;
  function posalji(f, gumb) {
    propusti = f;
    try {
      if (gumb && gumb.form === f) f.requestSubmit(gumb); else f.requestSubmit();
    } finally {
      propusti = null;
    }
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
    if (propusti === f) return;
    if (zauzeto) {
      zaustavi(e);
      return;
    }
    var gumb = e.submitter;
    var povuci = f === uvjeti && gumb && gumb.hasAttribute("formaction");
    if (f === uvjeti && !povuci) {
      zaustavi(e);
      spremiUvjete(gumb || f.querySelector("button"), false);
      return;
    }
    if (f === upis && mijenjan(uvjeti)) {
      if (window.confirm("Uvjeti na listu nisu spremljeni. Spremiti ih zajedno s upisom?")) {
        zaustavi(e);
        spremiUvjete(gumb || f.querySelector("button"), true).then(function (spremljeno) {
          if (spremljeno) posalji(upis, gumb);
        });
      } else if (!window.confirm(pitanje(f, true, false).replace("Nastaviti bez spremanja?", "Upisati bez njih?"))) {
        zaustavi(e);
      }
      return;
    }
    var p = f === upis ? "" : pitanje(f, mijenjan(uvjeti, povuci ? VODOSTAJI : ""), mijenjan(upis));
    if (p && !window.confirm(p)) zaustavi(e);
  }, true);

  // Obrazac koji odlazi zauzme gumbe tek nakon što su svi slušači rekli
  // svoje (prompt za razlog, pitanje), i tek iza ovog trenutka, da gumb
  // koji je poslao obrazac još uđe u poslano. Kad odgovor ne stigne,
  // odziv.js nakon 45 s s obrasca makne data-odziv-salje i oslobodi svoje
  // gumbe; tada se oslobode i ovi.
  var cuvar = null;
  function pustiCuvara() {
    if (cuvar) cuvar.disconnect();
    cuvar = null;
  }
  document.addEventListener("submit", function (e) {
    var f = e.target;
    if (e.defaultPrevented || (f !== uvjeti && f !== upis)) return;
    setTimeout(function () {
      zauzmi(true);
      if (typeof MutationObserver !== "function" || !f.hasAttribute("data-odziv-salje")) return;
      pustiCuvara();
      cuvar = new MutationObserver(function () {
        if (f.hasAttribute("data-odziv-salje")) return;
        pustiCuvara();
        if (zauzeto) zauzmi(false);
      });
      cuvar.observe(f, { attributes: true, attributeFilter: ["data-odziv-salje"] });
    }, 0);
  });
  // Natrag u pregledniku vrati stranicu iz predmemorije sa zauzetim gumbima.
  window.addEventListener("pageshow", function () {
    pustiCuvara();
    if (zauzeto) zauzmi(false);
  });
})();
