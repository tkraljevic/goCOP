// Novo dnevno izvješće dionice: promjena dana ili dionice otvara obrazac za
// taj dan i dionicu s odgovarajućim vodostajima. Ako je osoba u obrazac već
// nešto upisala, najprije pita; ako odustane, vrati prijašnji izbor.
(function () {
  "use strict";

  function naseDanas() {
    return new Date().toLocaleString("sv-SE", { timeZone: "Europe/Zagreb" }).slice(0, 10);
  }

  // valjanDan: potpun datum YYYY-MM-DD stvarnog kalendarskog dana, godina >= 1900.
  function valjanDan(v) {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(v)) return false;
    var dijelovi = v.split("-").map(Number);
    if (dijelovi[0] < 1900) return false;
    var d = new Date(Date.UTC(dijelovi[0], dijelovi[1] - 1, dijelovi[2]));
    return d.getUTCFullYear() === dijelovi[0] && d.getUTCMonth() === dijelovi[1] - 1 && d.getUTCDate() === dijelovi[2];
  }

  function zadanoPolja(p) {
    if (p.type === "checkbox" || p.type === "radio") return p.defaultChecked;
    if (p.options) {
      var o = Array.from(p.options).find(function (x) { return x.defaultSelected; }) || p.options[0];
      return o ? o.value : "";
    }
    return p.defaultValue;
  }

  function imaUpisanog(f) {
    if (f.hasAttribute("data-upisano")) return true;
    return Array.from(f.elements).some(function (p) {
      if (!p.name || p.name === "dan" || p.name === "dionica") return false;
      if (["hidden", "submit", "button"].includes(p.type)) return false;
      var sad = (p.type === "checkbox" || p.type === "radio") ? p.checked : p.value;
      return sad !== zadanoPolja(p);
    });
  }

  function initIzvjesceObrazac() {
    var dan = document.getElementById("dan");
    var dionica = document.getElementById("dionica");
    if (!dan || dan.readOnly || !dionica) return;
    var f = dan.form || dan.closest("form");
    if (!f) return;

    var vracenoGotovo = Boolean(f.dataset && f.dataset.vraceno === "1");
    var prethodniDan = vracenoGotovo ? (dan.value || dan.defaultValue) : (dan.defaultValue || dan.value);
    var prethodnaDionica = vracenoGotovo ? (dionica.value || zadanoPolja(dionica)) : (zadanoPolja(dionica) || dionica.value);
    var tipka = false;

    function osvjeziMax() {
      var danas = naseDanas();
      if (dan.max && dan.max < danas) dan.max = danas;
      return danas;
    }

    function vratiIzborNaStranicu() {
      if (f.dataset && f.dataset.vraceno === "1") return;
      dan.value = prethodniDan;
      dionica.value = prethodnaDionica;
    }

    function otvori(noviDan, novaDionica, poruka, vrati) {
      if (imaUpisanog(f) && !window.confirm(poruka)) {
        vrati();
        return;
      }
      odziv.idi("/izvjesca/novo?dionica=" + encodeURIComponent(novaDionica) + "&dan=" + encodeURIComponent(noviDan));
    }

    function promjenaDana() {
      if (f.dataset && f.dataset.vraceno === "1" && !vracenoGotovo) return;
      if (tipka) return;
      var novi = dan.value;
      if (!novi || novi === prethodniDan) return;
      if (dan.validity && dan.validity.badInput) return;
      if (!valjanDan(novi)) return;
      if (novi > osvjeziMax()) return;
      otvori(novi, prethodnaDionica, "Promjenom dana izgubit ćeš što je upisano u obrazac. Nastaviti?", function () {
        dan.value = prethodniDan;
      });
    }

    function promjenaDionice() {
      if (f.dataset && f.dataset.vraceno === "1" && !vracenoGotovo) return;
      var nova = dionica.value;
      if (!nova || nova === prethodnaDionica) return;
      otvori(prethodniDan, nova, "Promjenom dionice izgubit ćeš što je upisano u obrazac. Nastaviti?", function () {
        dionica.value = prethodnaDionica;
      });
    }

    dan.addEventListener("pointerdown", function () { tipka = false; osvjeziMax(); });
    dan.addEventListener("focus", osvjeziMax);
    dan.addEventListener("keydown", function (e) {
      if (e.key === "Enter") {
        tipka = false;
        if (dan.value && dan.value !== prethodniDan) {
          e.preventDefault();
          promjenaDana();
        }
        return;
      }
      if (/^\d$/.test(e.key) || e.key === "Backspace" || e.key === "Delete" || e.key === "ArrowUp" || e.key === "ArrowDown") {
        tipka = true;
      }
    });
    dan.addEventListener("change", promjenaDana);
    dan.addEventListener("blur", function () {
      if (!tipka) return;
      tipka = false;
      promjenaDana();
    });
    dionica.addEventListener("change", promjenaDionice);

    // Dan upisan tipkovnicom, pa odmah „Spremi”: vodostaji u obrascu još su od
    // prijašnjeg dana, zato se umjesto spremanja otvara obrazac za upisani dan.
    f.addEventListener("submit", function (e) {
      if (dan.value === prethodniDan) return;
      e.preventDefault();
      tipka = false;
      promjenaDana();
    });

    f.addEventListener("upisano-vraceno", function () {
      vracenoGotovo = true;
      prethodniDan = dan.value || prethodniDan;
      prethodnaDionica = dionica.value || prethodnaDionica;
    });

    window.addEventListener("pageshow", function (e) {
      osvjeziMax();
      if (e.persisted) vratiIzborNaStranicu();
    });
    vratiIzborNaStranicu();
    osvjeziMax();
    window.setInterval(osvjeziMax, 20000);
  }

  document.addEventListener("DOMContentLoaded", initIzvjesceObrazac);
})();
