// Obrazac inventure (crtež 19b, 8a): razlika prema knjizi računa se dok se
// upisuje prebrojano, a ispod tablice piše koliko je redaka s razlikom.
// Broj se čita kao na poslužitelju: razmaci se preskaču, zarez je decimalni.
// Točka ispred tri znamenke ovdje je tisućica; „4.200” program ipak ne primi.
(function () {
  var tablica = document.querySelector('.sr-inv-obrazac[data-razlike]');
  if (!tablica) return;
  var zbroj = document.querySelector('[data-zbroj-razlika]');
  function broj(v) {
    var t = String(v || '').replace(/\s/g, '');
    if (/^[1-9]\d{0,2}(\.\d{3})+$/.test(t)) t = t.replace(/\./g, '');
    var n = parseFloat(t.replace(',', '.'));
    return isNaN(n) ? 0 : n;
  }
  function iznos(n) {
    var a = Math.abs(n), dijelovi = String(Math.round(a * 1000) / 1000).split('.');
    var cijeli = dijelovi[0].replace(/\B(?=(\d{3})+(?!\d))/g, ' ');
    return cijeli + (dijelovi[1] ? ',' + dijelovi[1] : '');
  }
  function hr(n) { return (n > 0 ? '+' : '−') + iznos(n); }
  function racunaj() {
    var manjak = 0, visak = 0;
    tablica.querySelectorAll('tr[data-red]').forEach(function (tr) {
      var r = Math.round((broj(tr.querySelector('input[name^="u:"]').value) - (parseFloat(tr.querySelector('input[name^="k:"]').value) || 0)) * 1000) / 1000;
      var c = tr.querySelector('.sr-inv-razlika');
      c.textContent = r ? hr(r) : '';
      c.classList.toggle('mts-minus', r < 0);
      c.classList.toggle('mts-plus', r > 0);
      if (r < 0) { manjak++; } else if (r > 0) { visak++; }
    });
    var n = manjak + visak;
    if (zbroj) {
      zbroj.textContent = n ? 'S razlikom: ' + n + ' ' + uzBroj(n, 'redak', 'retka', 'redaka') + ' (manjak ' + manjak + ', višak ' + visak + ').' : 'Bez razlike prema knjizi.';
    }
  }
  // oznakaVracenog kaže zašto redak treba prebrojati ponovno, kao program kad
  // sam vrati obrazac (oznakaRetka). Polja su po vrsti i obliku sredstva, a
  // redak kojeg prije nije bilo ostaje s količinom po knjizi.
  function oznakaVracenog(polja, kljuc, sada) {
    var prije = polja['k:' + kljuc];
    if (prije === undefined) {
      var vrsta = 'u:' + kljuc.split(':')[0] + ':';
      return sada || Object.keys(polja).some(function (ime) { return ime.indexOf(vrsta) === 0; }) ? 'redak je dodan, prebroji ga' : '';
    }
    return Math.abs((parseFloat(prije) || 0) - sada) > 1e-9 ? 'knjižno je bilo ' + iznos(parseFloat(prije) || 0) + ', prebroji ponovno' : '';
  }
  // upisano prije isteka prijave ili gubitka signala vraćeno je u polja (app.js)
  function vraceno(polja) {
    var oznaceno = 0;
    tablica.querySelectorAll('tr[data-red]').forEach(function (tr) {
      var u = tr.querySelector('input[name^="u:"]');
      if (u.value.trim()) tr.setAttribute('data-ima', '1'); // vraćeno se mora vidjeti
      var oznaka = oznakaVracenog(polja, u.name.slice(2), parseFloat(tr.querySelector('input[name^="k:"]').value) || 0);
      if (!oznaka) return;
      oznaceno++;
      var s = document.createElement('span');
      s.className = 'reg-card-sub';
      s.textContent = oznaka;
      tr.querySelector('.sr-inv-naziv').appendChild(s);
    });
    if (oznaceno) porukaNaVrhu('Knjižno stanje se u međuvremenu promijenilo. Redci koje treba ponovno prebrojati označeni su u tablici.');
    racunaj();
  }
  tablica.addEventListener('input', racunaj);
  tablica.closest('form').addEventListener('upisano-vraceno', function (e) { vraceno(e.detail); });
  racunaj();
})();
