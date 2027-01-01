// Odziv na klik: čovjek mora odmah vidjeti da je klik primljen, inače
// pritisne opet i obrazac ode dvaput (Odluke (3. 11. 2026.)). Pritisnuti gumb
// istog trena dobije vrtuljak, a obrazac se do odgovora ne šalje ponovno.
// Traka pri vrhu javi se tek kad učitavanje potraje, da brze stranice ne
// trepere (odgoda je u style.css, .odziv-traka); kad odgovor dugo ne stiže,
// kaže to riječima. Loadera preko cijelog zaslona nema: kad na terenu padne
// veza, ne smije zarobiti stranicu.
//
// Safari i svi preglednici na iPhoneu prestanu crtati stranicu čim krene
// otvaranje sljedeće. Ondje se zato prvo nacrta traka, pa se tek onda ode
// (otidi), a traku dalje miče sam sustav, jer joj se mijenja samo transform.
// Poruke o sporom odgovoru ondje se nacrtaju unaprijed (najavi).
//
// Obrazac ili poveznica koja samo preuzima datoteku (Excel, PDF, CSV)
// ostavlja stranicu gdje jest, pa se kod njih gumb odblokira sam. Takvu
// adresu bez nastavka označava data-preuzimanje. Obrasci i poveznice koje
// skripta sama obrađuje (preventDefault) ovdje se ne diraju.
//
// Fotografije na slaboj mreži putuju i minutama, a drugi pritisak bi slanje
// prekinuo i počeo ispočetka. Obrascu s datotekama gumb se zato ne odblokira
// sam: osoba čeka ili slanje prekine gumbom u poruci.
(function () {
  var SPORO_NAKON = 15000;    // ms do poruke da traje dulje
  var ODUSTANI_NAKON = 45000; // ms do odblokiranja gumba
  var NAKRATKO = 8000;        // ms koliko kratka poruka ostaje
  var PREUZIMANJE = 3000;     // ms koliko gumb preuzimanja ostaje zauzet
  var NAJDULJE = 3600000;     // ms koliko najduže stoji poruka da slanje traje
  var NACRTAJ_DO = 120;       // ms koliko se najviše čeka da se traka nacrta
  var STAJE_PRI_ODLASKU = 'GestureEvent' in window; // Safari i iPhone
  var NASTAVAK_DATOTEKE = /\.(xlsx|pdf|csv|zip|cop|geojson|kml|gpx|txt|pem|png|jpe?g)$/i;
  var BRISANJE = /\/(delete|obrisi|brisi|brisanje|ukloni|makni|storno|ponisti|opozovi)(\/|$)/i;

  // poruka kad odgovor kasni kaže što čovjek vidi, ne što program radi
  // iznutra; brisanje i storno su obrada, ne spremanje
  var SPORO = {
    ucitavanje: 'Učitavanje traje dulje nego obično…',
    spremanje: 'Spremanje traje dulje nego obično…',
    obrada: 'Obrada traje dulje nego obično…',
    posta: 'Slanje pisma traje dulje nego obično…',
    fotografije: 'Slanje fotografija traje dulje nego obično…',
    datoteke: 'Slanje datoteka traje dulje nego obično…'
  };
  var JOS_SALJE = { fotografije: 'Fotografije se još šalju. Pričekaj.', datoteke: 'Datoteke se još šalju. Pričekaj.' };

  var traka = null, poruka = null, najave = [], satovi = [], aktivnaPosta = null;

  // domacin vraća element preko cijelog zaslona dok je aktivan, inače tijelo stranice.
  function domacin() {
    return document.fullscreenElement || document.webkitFullscreenElement || document.body;
  }

  // smjesti premješta traku ili poruku u trenutnog domaćina da ostane vidljiva i u punom zaslonu.
  function smjesti(e) {
    var d = domacin();
    if (e && d && e.parentNode !== d) d.appendChild(e);
  }

  function element(oznaka, razred) {
    var e = document.createElement(oznaka);
    e.className = razred;
    smjesti(e);
    return e;
  }

  function ocisti() {
    satovi.forEach(clearTimeout);
    satovi = [];
    aktivnaPosta = null;
    if (traka) traka.classList.remove('aktivna');
    if (poruka) poruka.hidden = true;
    najave.forEach(function (n) { n.remove(); });
    najave = [];
  }

  function javi(tekst) {
    if (!poruka) {
      poruka = element('div', 'odziv-poruka');
      poruka.setAttribute('role', 'status');
    } else {
      smjesti(poruka);
    }
    poruka.textContent = tekst;
    poruka.hidden = false;
  }

  function javiNakratko(tekst) {
    ocisti();
    javi(tekst);
    satovi.push(setTimeout(function () { poruka.hidden = true; }, NAKRATKO));
  }

  function gumbPrekida() {
    var gumb = document.createElement('button');
    gumb.type = 'button';
    gumb.className = 'odziv-prekini';
    gumb.textContent = 'Prekini slanje';
    return gumb;
  }

  // javiJosSalje nudi prekid slanja datoteka koje još traje
  function javiJosSalje(vrsta, kraj) {
    javi(JOS_SALJE[vrsta]);
    var gumb = gumbPrekida();
    gumb.addEventListener('click', function () {
      window.stop();
      kraj();
      javiNakratko('Slanje je prekinuto. Možeš pokušati ponovno.');
    });
    poruka.appendChild(gumb);
  }

  // zadnjaPoruka je ono što piše kad odgovora nema ni nakon ODUSTANI_NAKON
  function zadnjaPoruka(vrsta, postaGdje) {
    if (vrsta === 'posta') return 'Slanje pisma još traje. ' + postaGdje;
    return JOS_SALJE[vrsta] || 'Odgovor nije stigao. Provjeri vezu i pokušaj ponovno.';
  }

  // najavi unaprijed nacrta poruku koja se treba vidjeti od trenutka od do
  // trenutka kraj (ms). Gdje preglednik pri odlasku prestaje crtati, poruka
  // koja se pojavi poslije ne stigne na zaslon, a prozirnost već nacrtane
  // dalje mijenja sam sustav. Dodir kroz nju prolazi do prave poruke, koja je
  // na istom mjestu, a čitač zaslona čita samo pravu.
  function najavi(tekst, od, kraj, gumb) {
    if (!STAJE_PRI_ODLASKU || !document.body.animate) return;
    var n = element('div', 'odziv-poruka odziv-najava');
    n.setAttribute('aria-hidden', 'true');
    n.textContent = tekst;
    if (gumb) { gumb.tabIndex = -1; n.appendChild(gumb); }
    n.animate([
      { opacity: 0, offset: 0 }, { opacity: 0, offset: od / kraj }, { opacity: 1, offset: (od + 200) / kraj },
      { opacity: 1, offset: (kraj - 200) / kraj }, { opacity: 0, offset: 1 }
    ], { duration: kraj, fill: 'forwards' });
    najave.push(n);
  }

  function najaviSporo(vrsta, postaGdje) {
    var ostaje = vrsta === 'posta' || JOS_SALJE[vrsta];
    najavi(SPORO[vrsta] || SPORO.ucitavanje, SPORO_NAKON, ODUSTANI_NAKON);
    najavi(zadnjaPoruka(vrsta, postaGdje), ODUSTANI_NAKON, ostaje ? NAJDULJE : ODUSTANI_NAKON + NAKRATKO, JOS_SALJE[vrsta] ? gumbPrekida() : null);
  }

  // pocni pokazuje traku pri vrhu i, kad odgovor kasni, poruku; kraj se
  // zove kad se zna da stranica ostaje (preuzimanje, odustajanje)
  function pocni(vrsta, trajanje, kraj, postaGdje) {
    ocisti();
    if (!traka) traka = element('div', 'odziv-traka');
    else smjesti(traka);
    traka.classList.add('aktivna');
    if (trajanje) {
      satovi.push(setTimeout(function () { ocisti(); if (kraj) kraj(); }, trajanje));
      return;
    }
    najaviSporo(vrsta, postaGdje);
    if (vrsta === 'posta') aktivnaPosta = { kraj: kraj, gdje: postaGdje };
    satovi.push(setTimeout(function () {
      javi(SPORO[vrsta] || SPORO.ucitavanje);
    }, SPORO_NAKON));
    satovi.push(setTimeout(function () {
      if (vrsta === 'posta') { javi(zadnjaPoruka(vrsta, postaGdje)); return; }
      if (JOS_SALJE[vrsta]) { javiJosSalje(vrsta, kraj); return; }
      if (kraj) kraj();
      javiNakratko(zadnjaPoruka(vrsta));
    }, ODUSTANI_NAKON));
  }

  // otidi ode na drugu stranicu (kako), a gdje preglednik pri odlasku prestaje
  // crtati, pričeka dvije sličice da se traka prije toga pojavi
  function otidi(kako) {
    if (!STAJE_PRI_ODLASKU) { kako(); return; }
    var otisao = false;
    function idi() {
      if (otisao) return;
      otisao = true;
      kako();
    }
    requestAnimationFrame(function () { requestAnimationFrame(idi); });
    setTimeout(idi, NACRTAJ_DO);
  }

  // gdjePosta daje uputu gdje provjeriti je li pismo otišlo za obrazac ili
  // gumb označen s data-slanje-poste; null kad obrazac ne šalje poštu
  function gdjePosta(nacin, obrazac, pritisnut) {
    if (nacin.toLowerCase() !== 'post') return null;
    var el = (pritisnut && pritisnut.hasAttribute('data-slanje-poste')) ? pritisnut : (obrazac.hasAttribute('data-slanje-poste') ? obrazac : null);
    if (!el) return null;
    return el.getAttribute('data-slanje-poste') || 'Je li pismo otišlo provjeri u mapi Poslano.';
  }

  // vrstaSlanja: obrazac koji samo traži učitava, brisanje je obrada, a
  // ostalo spremanje
  function vrstaSlanja(nacin, adresa) {
    if (nacin.toLowerCase() !== 'post') return 'ucitavanje';
    try {
      if (BRISANJE.test(new URL(adresa, location.href).pathname)) return 'obrada';
    } catch (e) {}
    return 'spremanje';
  }

  // vrstaDatoteka: „fotografije” ili „datoteke” kad ih obrazac šalje, inače prazno
  function vrstaDatoteka(nacin, obrazac) {
    var polja = Array.prototype.filter.call(obrazac.elements, function (p) { return p.type === 'file' && !p.disabled && p.files.length > 0; });
    if (nacin.toLowerCase() !== 'post' || !polja.length) return '';
    return polja.every(function (p) { return /^image\//.test(p.accept); }) ? 'fotografije' : 'datoteke';
  }

  function preuzima(el, adresa) {
    if (el.hasAttribute('download') || el.hasAttribute('data-preuzimanje')) return true;
    try {
      return NASTAVAK_DATOTEKE.test(new URL(adresa, location.href).pathname);
    } catch (e) {
      return false;
    }
  }

  // gumbi obrasca ostaju aktivni za preglednik (onemogućen gumb ne bi
  // poslao svoje ime i vrijednost), ali izgledaju zauzeto i ne primaju klik
  function zauzmi(obrazac, pritisnut) {
    obrazac.dataset.odzivSalje = '1';
    obrazac.querySelectorAll('button[type="submit"], button:not([type]), input[type="submit"]').forEach(function (g) {
      g.setAttribute('aria-disabled', 'true');
      g.classList.add('odziv-ceka');
    });
    if (pritisnut) {
      pritisnut.classList.add('odziv-salje');
      pritisnut.setAttribute('aria-busy', 'true');
    }
  }

  function oslobodi(obrazac) {
    delete obrazac.dataset.odzivSalje;
    obrazac.querySelectorAll('.odziv-ceka, .odziv-salje').forEach(function (g) {
      g.removeAttribute('aria-disabled');
      g.removeAttribute('aria-busy');
      g.classList.remove('odziv-ceka', 'odziv-salje');
    });
  }

  // na prozoru, da skripte na stranici prve odluče hoće li obrazac otići
  window.addEventListener('submit', function (e) {
    var obrazac = e.target;
    if (!(obrazac instanceof HTMLFormElement)) return;
    if (obrazac.dataset.odzivSalje) { e.preventDefault(); return; }
    if (e.defaultPrevented) return;
    var pritisnut = e.submitter || null;
    // obrazac dijaloga samo zatvara prozor, stranica ostaje
    var nacin = (pritisnut && pritisnut.getAttribute('formmethod')) || obrazac.getAttribute('method') || '';
    if (nacin.toLowerCase() === 'dialog') return;
    var cilj = (pritisnut && pritisnut.getAttribute('formtarget')) || obrazac.getAttribute('target') || '';
    if (cilj && cilj !== '_self') return;
    var adresa = (pritisnut && pritisnut.getAttribute('formaction')) || obrazac.getAttribute('action') || location.href;
    zauzmi(obrazac, pritisnut);
    var datoteka = preuzima(obrazac, adresa) || (pritisnut && pritisnut.hasAttribute('data-preuzimanje'));
    var postaGdje = gdjePosta(nacin, obrazac, pritisnut);
    var vrsta = postaGdje !== null ? 'posta' : (vrstaDatoteka(nacin, obrazac) || vrstaSlanja(nacin, adresa));
    pocni(vrsta, datoteka ? PREUZIMANJE : 0, function () { oslobodi(obrazac); }, postaGdje);
  });

  // poveznica na drugu stranicu: samo traka, bez blokiranja
  window.addEventListener('click', function (e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var a = e.target.closest && e.target.closest('a[href]');
    if (!a) return;
    var cilj = a.getAttribute('target');
    if (cilj && cilj !== '_self') return;
    var href = a.getAttribute('href');
    if (!href || href.charAt(0) === '#' || /^(mailto|tel|javascript|blob|data):/i.test(href)) return;
    var url;
    try { url = new URL(href, location.href); } catch (err) { return; }
    if (url.origin !== location.origin) return;
    // samo druga oznaka na istoj stranici
    if (url.pathname === location.pathname && url.search === location.search && url.hash) return;
    var datoteka = preuzima(a, href);
    pocni('ucitavanje', datoteka ? PREUZIMANJE : 0);
    if (datoteka || !STAJE_PRI_ODLASKU) return;
    e.preventDefault();
    otidi(function () { location.href = url.href; });
  });

  // form.submit() iz skripte (filtar koji se šalje čim se promijeni izbor) ne
  // javlja događaj submit, pa ga se dočeka ovdje. Samo traka, bez zauzimanja
  // obrasca: izbor se smije odmah ispraviti.
  var posalji = HTMLFormElement.prototype.submit;
  HTMLFormElement.prototype.submit = function () {
    var cilj = this.getAttribute('target') || '', obrazac = this;
    if (!cilj || cilj === '_self') {
      var adresa = this.getAttribute('action') || location.href, nacin = this.getAttribute('method') || '';
      var datoteka = preuzima(this, adresa);
      pocni(vrstaSlanja(nacin, adresa), datoteka ? PREUZIMANJE : 0);
      // filtar samo otvara stranicu, pa smije pričekati traku; spremanje ne čeka
      if (!datoteka && nacin.toLowerCase() !== 'post') { otidi(function () { posalji.call(obrazac); }); return; }
    }
    posalji.call(this);
  };

  // gumb koji je upravo pritisnut, za radnje koje skripta šalje sama (fetch)
  var zadnji = null, zadnjiKad = 0;
  window.addEventListener('click', function (e) {
    var g = e.target.closest && e.target.closest('button, input[type="button"], input[type="submit"]');
    if (g) { zadnji = g; zadnjiKad = Date.now(); }
  }, true);

  // cekaj pokazuje da radnja čeka odgovor: gumb (kad ga ima) vrti i ne prima
  // klik, traka je pri vrhu, a nakon 15 s piše da traje dulje. Ne odustaje
  // sama, jer razmjena zna trajati i minutama. Vraća gotovo(), koje sve
  // vrati kako je bilo.
  function cekaj(gumb, natpis) {
    var izvorno = null, gotov = false;
    ocisti();
    if (!traka) traka = element('div', 'odziv-traka');
    else smjesti(traka);
    traka.classList.add('aktivna');
    satovi.push(setTimeout(function () { javi(SPORO.obrada); }, SPORO_NAKON));
    if (gumb) {
      gumb.classList.add('odziv-ceka', 'odziv-salje');
      gumb.setAttribute('aria-busy', 'true');
      gumb.setAttribute('aria-disabled', 'true');
      if (natpis) { izvorno = gumb.innerHTML; gumb.textContent = natpis; }
    }
    return function () {
      if (gotov) return;
      gotov = true;
      ocisti();
      if (!gumb) return;
      gumb.classList.remove('odziv-ceka', 'odziv-salje');
      gumb.removeAttribute('aria-busy');
      gumb.removeAttribute('aria-disabled');
      if (izvorno !== null) gumb.innerHTML = izvorno;
    };
  }

  // Za skripte: odziv.idi(adresa) i odziv.ponovno() otvaraju stranicu uz
  // traku; odziv.gumb(natpis) čeka na gumbu pritisnutom u zadnje dvije
  // sekunde, ili na zadanom (odziv.gumb(natpis, gumb), npr. nakon pitanja),
  // a odziv.traka() samo s trakom (sloj karte, popis).
  window.odziv = {
    idi: function (adresa) { pocni('ucitavanje'); otidi(function () { location.href = adresa; }); },
    ponovno: function () { pocni('ucitavanje'); otidi(function () { location.reload(); }); },
    gumb: function (natpis, gumb) { return cekaj(gumb || (zadnji && Date.now() - zadnjiKad < 2000 ? zadnji : null), natpis); },
    traka: function () { return cekaj(null); }
  };

  // kad veza stvarno pukne dok pismo čeka odgovor, gumb se oslobodi
  window.addEventListener('offline', function () {
    if (!aktivnaPosta) return;
    var p = aktivnaPosta;
    if (p.kraj) p.kraj();
    javiNakratko('Veza je prekinuta. ' + p.gdje + ' Zatim možeš pokušati ponovno.');
  });

  // povratak gumbom Natrag vraća stranicu iz predmemorije s gumbima kakvi su
  // ostali, pa ih treba osloboditi
  window.addEventListener('pageshow', function (e) {
    if (!e.persisted) return;
    ocisti();
    document.querySelectorAll('form[data-odziv-salje]').forEach(oslobodi);
  });

  if (document.addEventListener) {
    ['fullscreenchange', 'webkitfullscreenchange'].forEach(function (v) {
      document.addEventListener(v, function () {
        smjesti(traka);
        smjesti(poruka);
        najave.forEach(smjesti);
      });
    });
  }
})();
