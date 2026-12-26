// Dnevnik COP-a: stariji dani su sklopljeni (<details>). Kad adresa vodi na
// zapis ili dan (#zapis-12, #dan-2026-10-26, npr. s Naslovne ili nakon
// ispravka u prijepisu), otvaraju se svi sklopljeni blokovi oko njega, pa se
// stiže na sam zapis, ne na zatvoren dan. Dan novog zapisa piše u sažetku
// „dan: …”.
(function () {
  "use strict";

  function otvori() {
    var id = decodeURIComponent(location.hash.slice(1));
    if (!id) return;
    var cilj = document.getElementById(id);
    if (!cilj) return;
    var sklopljen = false;
    for (var el = cilj.parentElement; el; el = el.parentElement) {
      if (el.tagName === "DETAILS" && !el.open) {
        el.open = true;
        sklopljen = true;
      }
    }
    if (sklopljen) cilj.scrollIntoView();
  }

  // naseVrijeme je današnji dan i sat u Hrvatskoj, kako ih pišu polja obrasca.
  function naseVrijeme() {
    var d = new Date().toLocaleString("sv-SE", { timeZone: "Europe/Zagreb" });
    return { dan: d.slice(0, 10), sat: d.slice(11, 16) };
  }

  // Dnevnik je otvoren cijelu smjenu, i preko ponoći. Dok zapis nije započet, a
  // dan i sat nitko nije mijenjao, iza ponoći prelaze na novi dan. Započet
  // zapis ostaje na danu na kojem je započet, ali uz njega više ne piše „danas”.
  function danUnosa() {
    var polje = document.getElementById("z-date");
    var sat = document.getElementById("z-time");
    var tekst = document.getElementById("z-text");
    var natpis = document.querySelector(".unos-dan-vrijednost");
    if (!polje || !sat || !tekst || !natpis) return;
    function osvjezi() {
      var sada = naseVrijeme();
      var netaknuto = !tekst.value.trim() && polje.value === polje.defaultValue && sat.value === sat.defaultValue;
      if (netaknuto && polje.value < sada.dan) {
        polje.value = polje.defaultValue = sada.dan;
        sat.value = sat.defaultValue = sada.sat;
      }
      var d = polje.value.split("-");
      natpis.textContent = !polje.value || polje.value === sada.dan ? "danas" : (+d[2]) + ". " + (+d[1]) + ". " + d[0] + ".";
    }
    polje.addEventListener("change", osvjezi);
    tekst.addEventListener("focus", osvjezi);
    window.setInterval(osvjezi, 20000);
    osvjezi();
  }

  function gumbiAkata() {
    if (!document.querySelectorAll) return;
    var gumbi = document.querySelectorAll(".cop-akt-gumb");
    var ponudjeno = "";
    for (var i = 0; i < gumbi.length; i++) {
      var g = gumbi[i];
      if (!g || !g.dataset || !g.dataset.aktTekst || !g.addEventListener) continue;
      g.addEventListener("click", function (ev) {
        var tekst = document.getElementById("z-text");
        if (!tekst) return;
        ev.preventDefault();
        var d = this.dataset;
        // započet zapis ne nestaje bez pitanja; ponuđen tekst drugog akta smije
        if (tekst.value.trim() && tekst.value !== ponudjeno &&
          !window.confirm("U polju zapisa već nešto piše. Zamijeniti to obaviješću o aktu?")) return;
        ponudjeno = tekst.value = d.aktTekst || "";
        var vrsta = document.getElementById("z-kind");
        if (vrsta && d.aktVrsta) vrsta.value = d.aktVrsta;
        var podr = document.getElementById("z-podrucje");
        if (podr && d.aktPodrucje) podr.value = d.aktPodrucje;
        var javio = document.getElementById("z-reported");
        if (javio) javio.value = d.aktJavio || "";
        var sat = document.getElementById("z-time");
        if (sat && d.aktSat) sat.value = d.aktSat;
        var dan = document.getElementById("z-date");
        if (dan && d.aktDan) {
          dan.value = d.aktDan;
          if (dan.dispatchEvent) dan.dispatchEvent(new Event("change"));
          var det = dan.closest && dan.closest("details");
          if (det && d.aktDan !== naseVrijeme().dan) det.open = true;
        }
        var obrazac = document.getElementById("novi-zapis");
        if (obrazac && obrazac.scrollIntoView) obrazac.scrollIntoView();
        if (tekst.focus) tekst.focus();
      });
    }
  }

  window.addEventListener("hashchange", otvori);
  document.addEventListener("DOMContentLoaded", function () {
    otvori();
    danUnosa();
    gumbiAkata();
  });
})();
