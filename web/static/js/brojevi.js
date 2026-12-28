// Polje s data-broj prima samo broj. Dok u njemu piše nešto drugo, obrazac se
// ne šalje, poruka stoji uz to polje, a sve upisano ostaje na stranici. Istu
// provjeru radi i program pri spremanju (brojevi_obrasca.go).
//
// data-broj: "broj" (34,5), "koordinata" (45,55), "cijeli" (1200), "godine",
// "km" (tekst s kilometrom, npr. rkm 12+500), "cm" (350 ili 350 cm) i "prag", koji je cm, ali uz spremljeni broj smije
// nositi opis. "pragkota" je prag na akumulaciji i retenciji, koji smije biti i
// kota vode.
var PORUKE_BROJA = {
  broj: 'Upiši samo broj, bez slova i mjerne jedinice, npr. 34,5.',
  koordinata: 'Upiši samo broj stupnjeva, npr. 45,555, bez slova i znaka °.',
  cijeli: 'Upiši cijeli broj, npr. 1200.',
  godine: 'Upiši cijeli broj godina, npr. 100.',
  cm: 'Upiši samo broj centimetara, npr. 350.',
  prag: 'Prag je broj centimetara na letvi, npr. 350. Kota u metrima nad morem ne ulazi u stadij obrane.',
  pragkota: 'Upiši prag u centimetrima na letvi, npr. 350, ili kao kotu vode u m n. J. m., npr. 112,50.'
};

// brojIzPolja čita broj istim pravilom kao parseBroj u programu: zadnja
// točka ili zarez odvaja decimale, a ispred njih smiju stajati samo skupine
// od tri znamenke. null kad zapis nije broj.
function brojIzPolja(tekst) {
  var m = /^([-+]?)([\d.,]+)$/.exec(tekst.replace(/\s/g, '').replace('−', '-'));
  if (!m) return null;
  var i = Math.max(m[2].lastIndexOf('.'), m[2].lastIndexOf(','));
  var cijeli = i < 0 ? m[2] : m[2].slice(0, i), decimale = i < 0 ? '' : m[2].slice(i + 1);
  if (/[.,]/.test(cijeli)) {
    if (!/^\d{1,3}([.,]\d{3})+$/.test(cijeli)) return null;
    cijeli = cijeli.replace(/[.,]/g, '');
  }
  if (cijeli + decimale === '') return null;
  return Number((m[1] === '-' ? '-' : '') + (cijeli || '0') + '.' + (decimale || '0'));
}

// nejasanKm nalazi u tekstu kilometar kao „rkm 12.500”, koji može biti 12,5 ili
// 12500 km, i vraća oba zapisa; null kad je jasan (hydro.DvosmislenKm)
function nejasanKm(tekst) {
  var m = /((?:r|p|k)?km)\s*(\d[\d.,+]*)/i.exec(tekst || '');
  var z = m && /^([1-9]\d{0,2})\.(\d{3})$/.exec(m[2].replace(/[.,]+$/, ''));
  return z ? [m[1] + ' ' + (z[1] + ',' + z[2]).replace(/,?0+$/, ''), m[1] + ' ' + z[1] + z[2]] : null;
}

function porukaKm(tekst) {
  var d = nejasanKm(tekst);
  return d ? 'Ne zna se je li to „' + d[0] + '” ili „' + d[1] + '”. Upiši kilometar na jedan od ta dva načina.' : '';
}

function jeCijeli(tekst) {
  return /^\d{1,3}([.,]\d{3})+$/.test(tekst.replace(/\s/g, '')) || Number.isInteger(brojIzPolja(tekst));
}

// porukaBroja je poruka za upisano, prazna kad je u redu. zadano je što je u
// polju pisalo pri otvaranju: to se ne dira ni kad nije broj.
function porukaBroja(vrsta, upisano, zadano) {
  var v = upisano.trim(), z = (zadano || '').trim();
  if (!v || v === z) return '';
  if (vrsta === 'km') return porukaKm(v);
  if (vrsta === 'pragkota' && brojIzPolja(v.replace(/\s*m(\s*\.?\s*n.*)?$/i, '')) !== null) return '';
  if (/^prag/.test(vrsta) && /^[-+]?\d+([.,]\d+)?$/.test(z)) {
    var broj = z.replace(/^\+/, ''), bez = v.replace(/^\+/, '');
    if (bez.indexOf(broj + ' ') === 0 || bez.indexOf(broj + '(') === 0) return '';
  }
  var valja;
  if (vrsta === 'cm' || /^prag/.test(vrsta)) valja = /^[-+−]?[\d\s]*\d\s*(cm)?$/i.test(v);
  else if (vrsta === 'godine') valja = /^\d+$/.test(v);
  else if (vrsta === 'cijeli') valja = jeCijeli(v);
  else valja = brojIzPolja(v) !== null;
  return valja ? '' : PORUKE_BROJA[vrsta];
}

// Vodostaj na akumulaciji i retenciji (predložak poljeVodostaja) upisuje se u
// cm na letvi ili kao kota vode. drugaJedinica je redak ispod polja: isti
// vodostaj u drugoj jedinici, a kad broj ne odgovara odabranoj, što napraviti.
// Upisano se nikad ne mijenja, a provjerava ga program (models.RazinaIzUnosa).
// nula je kota nule letve u cm, NaN kad je nema.
function drugaJedinica(tekst, jedinica, nula) {
  var v = brojIzPolja(tekst);
  if (v === null) return '';
  var kota = Math.round(v * 100), jeKota = kota >= 5000 && kota <= 40000;
  var metri = function (cm) { return (cm / 100).toFixed(2).replace('.', ',') + ' m n. J. m.'; };
  if (jedinica === 'm') {
    if (!jeKota) return 'Kota je od 50 do 400 m.';
    if (!/[.,]/.test(tekst)) return 'Kotu upiši s decimalama, npr. ' + metri(kota).replace(' m n. J. m.', '') + '.';
    return isNaN(nula) ? '' : '= ' + String(kota - nula).replace('-', '−') + ' cm na letvi';
  }
  if (!Number.isInteger(v)) return jeKota ? 'Ovo izgleda kao kota. Odaberi m n. J. m.' : 'Centimetri se upisuju bez decimala.';
  if (v >= 5000 && v <= 40000) return 'Ovo izgleda kao kota. Odaberi m n. J. m. i upiši ' + metri(v).replace(' m n. J. m.', '') + '.';
  return isNaN(nula) ? '' : '= ' + metri(nula + v);
}

function napisiDruguJedinicu(polje) {
  var redak = document.getElementById(polje.id + '-druga');
  var odabrana = polje.form && polje.form.elements[polje.dataset.jedinica];
  if (redak && odabrana) redak.textContent = drugaJedinica(polje.value, odabrana.value, parseInt(polje.dataset.nula, 10));
}

function napisiDrugeJedinice(e) {
  var obrazac = e.target.form || e.target;
  if (!obrazac.querySelectorAll) return;
  obrazac.querySelectorAll('[data-jedinica]').forEach(napisiDruguJedinicu);
}
document.addEventListener('input', napisiDrugeJedinice);
document.addEventListener('change', napisiDrugeJedinice);
document.addEventListener('upisano-vraceno', napisiDrugeJedinice, true);
document.addEventListener('DOMContentLoaded', function () {
  document.querySelectorAll('[data-jedinica]').forEach(napisiDruguJedinicu);
});

function neispravnaPoljaBroja(obrazac) {
  return Array.prototype.filter.call(obrazac.elements, function (p) {
    // skriveno polje čovjek ne vidi i ne može ispraviti; provjeri ga program
    if (!p.dataset || !p.dataset.broj || p.disabled || p.closest('[hidden]')) return false;
    var vrsta = p.dataset.broj, kvacica = obrazac.elements.akumulacija_retencija;
    if (vrsta === 'prag' && (p.hasAttribute('data-prima-kotu') || kvacica && kvacica.checked)) vrsta = 'pragkota';
    var poruka = porukaBroja(vrsta, p.value, p.defaultValue);
    p.setCustomValidity(poruka);
    return poruka !== '';
  });
}

document.addEventListener('submit', function (e) {
  var krivo = neispravnaPoljaBroja(e.target);
  if (!krivo.length) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  for (var d = krivo[0].closest('details'); d; d = d.parentElement.closest('details')) d.open = true;
  krivo[0].reportValidity();
}, true);

// Poruka nestane čim se polje ispravlja, a prije svakog slanja provjera ide
// ispočetka: polje se može ispraviti i bez tipkanja, npr. klikom na kartu.
document.addEventListener('input', function (e) {
  if (e.target.dataset && e.target.dataset.broj) e.target.setCustomValidity('');
}, true);
document.addEventListener('click', function (e) {
  var gumb = e.target.closest && e.target.closest('button, input[type=submit]');
  if (!gumb || !gumb.form) return;
  Array.prototype.forEach.call(gumb.form.elements, function (p) {
    if (p.dataset && p.dataset.broj) p.setCustomValidity('');
  });
}, true);

// nepotpunRedak zaustavlja slanje kad u popisu ima redak kojem nešto
// nedostaje: spremanjem bi nestao. nedostaje dobiva čitač polja u retku i vraća
// polje na koje treba stati i rečenicu za korisnika, a null kad je redak u redu.
function nepotpunRedak(e, popis, retci, nedostaje) {
  for (var i = 0; i < retci.length; i++) {
    var polje = function (ime) { return retci[i].querySelector('[data-field=' + ime + ']'); };
    var nalaz = nedostaje(function (ime) { return polje(ime).value.trim(); });
    if (!nalaz) continue;
    e.preventDefault();
    e.stopImmediatePropagation();
    alert('Izmjene nisu spremljene. ' + popis + ', ' + (i + 1) + '. redak: ' + nalaz[1]);
    polje(nalaz[0]).focus();
    return true;
  }
  return false;
}
