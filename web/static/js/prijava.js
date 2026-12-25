// Stranica prijave: oko uz lozinku pokazuje i skriva upisano. Bez skripte
// polje ostaje obična lozinka, a gumb nema što raditi, pa je skriven dok
// skripta ne stigne.
(function () {
  var gumb = document.querySelector('.prijava-oko');
  var polje = document.getElementById('password');
  if (!gumb || !polje) return;
  gumb.hidden = false;
  gumb.addEventListener('click', function () {
    var pokazi = polje.type === 'password';
    polje.type = pokazi ? 'text' : 'password';
    gumb.setAttribute('aria-pressed', pokazi ? 'true' : 'false');
    gumb.setAttribute('aria-label', pokazi ? 'Sakrij lozinku' : 'Pokaži lozinku');
  });
})();

// Upisano koje je program odbio s porukom, a prijava je istekla prije nego što
// je popravljeno, nije spremljeno. Skripta aplikacije (initZadrziUpisano) ga po
// ovoj oznaci poslije prijave ponudi istoj osobi. Za ostalo sama gleda što je
// program odgovorio: slanje bez odgovora možda je spremljeno prije isteka.
(function () {
  try {
    var s = window.sessionStorage;
    Object.keys(s).filter(function (k) { return k.indexOf('upisano:') === 0; }).forEach(function (k) {
      var upisano = JSON.parse(s.getItem(k));
      if (upisano.slanje) return;
      upisano.istekla = true;
      s.setItem(k, JSON.stringify(upisano));
    });
  } catch (e) { /* bez spremišta nema što ponuditi */ }
})();
