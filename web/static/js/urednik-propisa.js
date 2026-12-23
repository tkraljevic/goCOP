// Uređivač teksta propisa (crtež 15g, ekran 7; Odluke 25. 11. 2026.).
// Polje bez skripte je tekst redak po redak: „(1) …”, „  1. …”, „    a) …”,
// „– …”, a redak bez oznake je rečenica. Skripta od tih redaka slaže
// uređivač s alatnom trakom kao u e-pošti: svaki redak je blok svoje vrste
// (stavak, točka, podtočka, podstavak, tekst), a brojeve vodi uređivač i ne
// tipkaju se. Broj s dodanim slovom („4.a”, „(2a)”) ostaje kakav jest i ne
// pomiče brojanje. Pri slanju se blokovi opet pišu u retke istog oblika.
(function () {
  'use strict';
  var urednik = document.getElementById('urednik-propisa');
  var polje = urednik && urednik.querySelector('.urednik-propisa-polje');
  var tekst = document.getElementById('tekst-clanka');
  if (!urednik || !polje || !tekst || !('contentEditable' in polje)) return;

  var SLOVA = 'abcdefghijklmnoprstuvz';
  var RAZINA = { stavak: 0, tekst: 0, tablica: 0, tocka: 1, podtocka: 2 };

  // procitaj prepoznaje redak polja: vrstu, oznaku, stil broja i razinu
  function procitaj(redak) {
    var uvlaka = redak.length - redak.replace(/^[ \t]+/, '').length;
    var r = redak.trim();
    var m;
    if (r === '[tablica]') return { vrsta: 'tablica', tekst: r };
    if (uvlaka < 2 && (m = r.match(/^\((\d+[a-zčćđšž]?)\)\s*(.*)$/))) return { vrsta: 'stavak', oznaka: '(' + m[1] + ')', tekst: m[2] };
    if ((m = r.match(/^(\d+\.\d+\.)\s*(.*)$/))) return { vrsta: 'podtocka', stil: 'podbroj', oznaka: m[1], tekst: m[2] };
    if ((m = r.match(/^(\d+\.(?:[a-zčćđšž]\.?)?)\s+(.*)$/))) return { vrsta: uvlaka >= 4 ? 'podtocka' : 'tocka', stil: 'broj', oznaka: m[1], tekst: m[2] };
    if ((m = r.match(/^(\d+[a-zčćđšž]?\))\s*(.*)$/))) return { vrsta: uvlaka >= 4 ? 'podtocka' : 'tocka', stil: 'zagrada', oznaka: m[1], tekst: m[2] };
    if ((m = r.match(/^([a-zčćđšž]\))\s*(.*)$/))) return { vrsta: uvlaka === 2 ? 'tocka' : 'podtocka', stil: 'slovo', oznaka: m[1], tekst: m[2] };
    if ((m = r.match(/^[–—-]\s*(.*)$/))) return { vrsta: 'podstavak', tekst: m[1], razina: Math.max(1, Math.floor(uvlaka / 2)) };
    if (uvlaka >= 2) return { vrsta: 'podstavak', tekst: r, razina: Math.floor(uvlaka / 2) };
    return { vrsta: 'tekst', tekst: r };
  }

  function blok(p) {
    var d = document.createElement('div');
    d.className = 'pu-redak';
    d.dataset.vrsta = p.vrsta;
    if (p.stil) d.dataset.stil = p.stil;
    if (p.oznaka && vlastita(p.oznaka)) d.dataset.vlastita = p.oznaka;
    if (p.vrsta === 'tablica') {
      d.contentEditable = 'false';
      d.textContent = 'Tablica iz teksta (ne mijenja se)';
    } else {
      d.textContent = p.tekst || '';
      if (!d.textContent) d.appendChild(document.createElement('br'));
    }
    return d;
  }

  // vlastita je oznaka s dodanim slovom („4.a”, „(2a)”, „3.a)”): ne broji je uređivač
  function vlastita(o) { return /\d[a-zčćđšž]/.test(o.replace(/[.\s]/g, '')); }

  function bloki() { return Array.prototype.filter.call(polje.children, function (n) { return n.classList && n.classList.contains('pu-redak'); }); }

  // urediDjecu: svaki redak polja mora biti blok (Enter u nekim preglednicima
  // daje <br> ili goli tekst)
  function urediDjecu() {
    Array.prototype.slice.call(polje.childNodes).forEach(function (n) {
      if (n.nodeType === 1 && n.classList.contains('pu-redak')) return;
      if (n.nodeType === 3 && !n.textContent.trim()) { n.remove(); return; }
      if (n.nodeType === 1 && n.tagName === 'BR') { n.remove(); return; }
      var d = blok({ vrsta: 'tekst', tekst: n.textContent });
      polje.replaceChild(d, n);
    });
    var vidjene = {};
    bloki().forEach(function (b) {
      // Enter preslika blok s atributima: vlastitu oznaku zadržava samo prvi
      var v = b.dataset.vlastita;
      if (v) { if (vidjene[v]) delete b.dataset.vlastita; vidjene[v] = true; }
      if (!b.dataset.vrsta) b.dataset.vrsta = 'tekst';
    });
  }

  // numeriraj daje svakom bloku broj (data-broj, crta ga CSS) i razinu
  function numeriraj() {
    var s = 0, t = 0, pt = 0, razina = 0, stilT = 'broj', stilP = 'podbroj';
    bloki().forEach(function (b) {
      var v = b.dataset.vrsta, broj = '';
      if (v === 'stavak') {
        if (b.dataset.vlastita) broj = b.dataset.vlastita; else broj = '(' + (++s) + ')';
        t = 0; pt = 0; razina = 0;
      } else if (v === 'tocka') {
        stilT = b.dataset.stil || stilT; b.dataset.stil = stilT;
        if (b.dataset.vlastita) broj = b.dataset.vlastita;
        else { t++; broj = stilT === 'zagrada' ? t + ')' : stilT === 'slovo' ? SLOVA.charAt((t - 1) % SLOVA.length) + ')' : t + '.'; }
        pt = 0; razina = 1;
      } else if (v === 'podtocka') {
        stilP = b.dataset.stil || stilP; b.dataset.stil = stilP;
        if (b.dataset.vlastita) broj = b.dataset.vlastita;
        else { pt++; broj = stilP === 'slovo' ? SLOVA.charAt((pt - 1) % SLOVA.length) + ')' : stilP === 'zagrada' ? pt + ')' : Math.max(t, 1) + '.' + pt + '.'; }
        razina = 2;
      } else if (v === 'podstavak') {
        broj = '–';
        b.dataset.razina = String(Math.min(razina + 1, 3));
      } else if (v === 'tekst') {
        razina = 0;
      }
      if (v !== 'podstavak') b.dataset.razina = String(RAZINA[v] || 0);
      if (broj) b.dataset.broj = broj; else delete b.dataset.broj;
    });
  }

  function uRetke() {
    return bloki().map(function (b) {
      var v = b.dataset.vrsta;
      if (v === 'tablica') return '[tablica]';
      var t = b.textContent.replace(/\s+/g, ' ').trim();
      if (!t) return '';
      var uvlaka = new Array(Number(b.dataset.razina || 0) + 1).join('  ');
      return uvlaka + (b.dataset.broj ? b.dataset.broj + ' ' : '') + t;
    }).filter(function (r) { return r !== ''; }).join('\n');
  }

  // bezRazmaka: retci bez praznih i bez suvišnih razmaka, uz uvlaku na početku
  function bezRazmaka(t) {
    return t.replace(/\r\n?/g, '\n').split('\n').map(function (r) {
      var uvlaka = r.length - r.replace(/^ +/, '').length;
      return new Array(uvlaka + 1).join(' ') + r.replace(/\s+/g, ' ').trim();
    }).filter(function (r) { return r.trim(); }).join('\n');
  }

  function blokUzPokazivac() {
    var sel = window.getSelection();
    var n = sel && sel.anchorNode;
    while (n && n !== polje && !(n.classList && n.classList.contains('pu-redak'))) n = n.parentNode;
    return n && n !== polje ? n : null;
  }

  // složi uređivač iz polja
  tekst.value.split('\n').forEach(function (r) { if (r.trim()) polje.appendChild(blok(procitaj(r))); });
  if (!polje.children.length) polje.appendChild(blok({ vrsta: 'stavak' }));
  urediDjecu();
  numeriraj();
  // Uređivač sam broji točke i zna samo dvije razine. Kad tekst složen u
  // njemu ne bi bio isti kao u polju (nabrajanje na više razina, brojevi
  // koji ne idu redom, ista oznaka sa slovom u dva stavka), ne uključuje
  // se: ostaje obično polje, koje tekst šalje kakav jest, a rečenica iznad
  // polja kaže zašto. Provjera ide istim koracima kao slanje.
  if (bezRazmaka(uRetke()) !== bezRazmaka(tekst.value)) {
    polje.textContent = '';
    document.querySelectorAll('.urednik-uputa-nabrajanje').forEach(function (p) { p.hidden = false; });
    return;
  }
  try { document.execCommand('defaultParagraphSeparator', false, 'div'); } catch (e) { /* stariji preglednik */ }
  urednik.hidden = false;
  tekst.hidden = true;
  document.querySelectorAll('.urednik-uputa').forEach(function (p) { p.hidden = false; });
  document.querySelectorAll('.urednik-uputa-bez').forEach(function (p) { p.hidden = true; });

  polje.addEventListener('input', function () { urediDjecu(); numeriraj(); });

  // lijepljenje uvijek bez oblikovanja; više redaka postaju blokovi
  polje.addEventListener('paste', function (e) {
    var t = (e.clipboardData || window.clipboardData).getData('text/plain');
    if (!t) return;
    e.preventDefault();
    var retci = t.replace(/\r\n?/g, '\n').split('\n').filter(function (r) { return r.trim(); });
    if (retci.length <= 1) { document.execCommand('insertText', false, t.replace(/\s*\n\s*/g, ' ')); return; }
    var iza = blokUzPokazivac();
    retci.forEach(function (r) {
      var b = blok(procitaj(r));
      if (iza && iza.parentNode === polje) polje.insertBefore(b, iza.nextSibling); else polje.appendChild(b);
      iza = b;
    });
    urediDjecu(); numeriraj();
  });

  urednik.querySelectorAll('.urednik-alat button').forEach(function (g) {
    g.addEventListener('mousedown', function (e) { e.preventDefault(); });
    g.addEventListener('click', function () {
      if (g.dataset.cmd) { document.execCommand(g.dataset.cmd, false, null); urediDjecu(); numeriraj(); polje.focus(); return; }
      if (g.hasAttribute('data-navodnici')) {
        var oznaceno = String(window.getSelection() || '');
        document.execCommand('insertText', false, '»' + oznaceno + '«');
        polje.focus();
        return;
      }
      var b = blokUzPokazivac();
      if (!b) { b = blok({ vrsta: g.dataset.vrsta }); polje.appendChild(b); }
      if (b.dataset.vrsta === 'tablica') return;
      b.dataset.vrsta = g.dataset.vrsta;
      delete b.dataset.vlastita;
      delete b.dataset.stil;
      numeriraj();
      polje.focus();
    });
  });

  // alatna traka pokazuje vrstu bloka u kojem je pokazivač
  document.addEventListener('selectionchange', function () {
    var b = blokUzPokazivac();
    urednik.querySelectorAll('.urednik-alat button[data-vrsta]').forEach(function (g) {
      g.setAttribute('aria-pressed', b && b.dataset.vrsta === g.dataset.vrsta ? 'true' : 'false');
    });
  });

  polje.closest('form').addEventListener('submit', function () {
    urediDjecu();
    numeriraj();
    tekst.value = uRetke();
  });
})();
