// Provjera veličine odabrane datoteke prije slanja obrasca. Granicu (u
// bajtovima) predložak piše u data-max-datoteka iz pravilaRuta na poslužitelju,
// pa broj stoji na jednom mjestu. Ako je datoteka prevelika, poruka se pokaže
// odmah pokraj obrasca bez slanja poslužitelju.
(function () {
  'use strict';

  var GIB = 1073741824;
  var MIB = 1048576;
  var KIB = 1024;

  function opisVelicine(n) {
    if (n >= GIB) {
      if (n % GIB === 0) return (n / GIB) + ' GB';
      return (n / GIB).toFixed(1).replace('.', ',') + ' GB';
    }
    if (n >= MIB) return Math.floor(n / MIB) + ' MB';
    return Math.max(1, Math.floor(n / KIB)) + ' kB';
  }

  function granica(el) {
    var v = el && el.getAttribute ? el.getAttribute('data-max-datoteka') : '';
    if (!v && el && el.form && el.form.getAttribute) v = el.form.getAttribute('data-max-datoteka');
    var n = Number(v);
    return n > 0 && isFinite(n) ? n : 0;
  }

  function zbrojDatoteka(datoteke) {
    var ukupno = 0;
    if (!datoteke) return 0;
    for (var i = 0; i < datoteke.length; i++) {
      ukupno += Number(datoteke[i] && datoteke[i].size) || 0;
    }
    return ukupno;
  }

  function porukaPreveliko(brojDatoteka, max) {
    var mjera = opisVelicine(max);
    if (brojDatoteka > 1) {
      return 'Odabrane datoteke su zajedno prevelike. Najviše je ' + mjera + '. Odaberi manje ili ih podijeli.';
    }
    return 'Datoteka je prevelika. Najviše je ' + mjera + '. Odaberi manju.';
  }

  function nadjiPoruku(obrazac, ulaz) {
    if (obrazac && obrazac.querySelector) {
      var vec = obrazac.querySelector('.provjera-datoteke-poruka');
      if (vec) return vec;
    }
    if (ulaz && ulaz.nextElementSibling && ulaz.nextElementSibling.classList && ulaz.nextElementSibling.classList.contains('provjera-datoteke-poruka')) {
      return ulaz.nextElementSibling;
    }
    return null;
  }

  function javi(obrazac, ulaz, tekst) {
    var okvir = nadjiPoruku(obrazac, ulaz);
    if (!tekst) {
      if (okvir) {
        okvir.textContent = '';
        okvir.hidden = true;
      }
      return;
    }
    if (!okvir) {
      okvir = document.createElement('div');
      okvir.className = 'alert alert-danger provjera-datoteke-poruka';
      okvir.setAttribute('role', 'alert');
      if (obrazac && obrazac.appendChild) obrazac.appendChild(okvir);
      else if (ulaz && ulaz.parentNode) ulaz.parentNode.insertBefore(okvir, ulaz.nextSibling);
    }
    okvir.textContent = tekst;
    okvir.hidden = false;
  }

  document.addEventListener('change', function (e) {
    var ulaz = e.target;
    if (!ulaz || ulaz.tagName !== 'INPUT' || ulaz.type !== 'file') return;
    // Prijava greške ima svoje okno i poruku (prijava-greske.js), s istim atributom.
    if (ulaz.classList && ulaz.classList.contains('pg-slika-ulaz')) return;
    var max = granica(ulaz);
    if (!max) return;
    var datoteke = ulaz.files;
    if (!datoteke || !datoteke.length) {
      javi(ulaz.form, ulaz, '');
      return;
    }
    if (zbrojDatoteka(datoteke) > max) {
      var broj = datoteke.length;
      ulaz.value = '';
      javi(ulaz.form, ulaz, porukaPreveliko(broj, max));
      return;
    }
    javi(ulaz.form, ulaz, '');
  }, true);

  document.addEventListener('submit', function (e) {
    var obrazac = e.target;
    if (!obrazac || obrazac.tagName !== 'FORM') return;
    var max = granica(obrazac);
    if (!max || !obrazac.querySelectorAll) return;
    var polja = obrazac.querySelectorAll('input[type="file"]');
    var ukupno = 0;
    var broj = 0;
    var prvo = null;
    for (var i = 0; i < polja.length; i++) {
      var p = polja[i];
      if (p.classList && p.classList.contains('pg-slika-ulaz')) continue;
      if (!prvo) prvo = p;
      var d = p.files;
      if (!d || !d.length) continue;
      broj += d.length;
      ukupno += zbrojDatoteka(d);
    }
    if (ukupno > max) {
      e.preventDefault();
      if (e.stopImmediatePropagation) e.stopImmediatePropagation();
      javi(obrazac, prvo, porukaPreveliko(broj, max));
    }
  }, true);
})();
