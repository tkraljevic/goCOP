// Izbor stanja propisa (crtež 15g, 2b): obrazac se šalje sam kad se promijeni
// stanje, dan ili prikaz promjena; bez skripte je ondje gumb „Prikaži”.
// Izabrano stanje i dan isključuju jedno drugo: novi izbor stanja briše dan.
(function () {
  'use strict';
  var f = document.querySelector('.propis-stanje-izbor');
  if (!f) return;
  var dan = f.querySelector('input[name="dan"]');
  f.querySelectorAll('[data-salji]').forEach(function (el) {
    el.addEventListener('change', function () {
      if (el.name === 'stanje' && dan) dan.value = '';
      if (el.name === 'dan' && dan.value === '') dan.disabled = true;
      if (dan && dan.value === '') dan.disabled = true;
      var pokazi = f.querySelector('input[name="pokazi"]');
      if (pokazi && !pokazi.checked) {
        // „od” bez kvačice ne znači ništa, ali kaže da je kvačica isključena
        f.querySelectorAll('input[name="od"]').forEach(function (r) { r.disabled = !r.checked; });
      }
      f.submit();
    });
  });
})();
