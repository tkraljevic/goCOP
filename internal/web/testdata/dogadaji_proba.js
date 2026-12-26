// Proba veze za događaje (initSSE u app.js) s lažnim EventSourceom, karticom i
// satom koji se pomiče ručno. SKRIPTA je kod iz app.js, koji dopiše test.
const greske = [];
const jednako = (sto, je, zeli) => { if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli)); };

let sada = 0, satovi = [];
const setTimeout = (radi, za) => satovi.push({ radi, kad: sada + za });
const clearTimeout = (n) => { if (satovi[n - 1]) satovi[n - 1].radi = null; };
function cekaj(ms) {
  sada += ms;
  satovi.forEach((s) => { const radi = s.radi; if (radi && s.kad <= sada) { s.radi = null; radi(); } });
}

const veze = [];
class EventSource {
  constructor(adresa) { this.adresa = adresa; this.otvorena = true; this.slusaci = {}; veze.push(this); }
  addEventListener(vrsta, s) { this.slusaci[vrsta] = s; }
  close() { this.otvorena = false; }
  stigne(vrsta, podaci) { if (this.otvorena) this.slusaci[vrsta]({ data: JSON.stringify(podaci) }); }
}
const otvorenih = () => veze.filter((v) => v.otvorena).length;
const zadnja = () => veze[veze.length - 1];

let naPromjenu, poruke = [];
const osvjeziAkoSmije = (p) => poruke.push(p);
const receno = () => { const p = poruke; poruke = []; return p; };
const document = { hidden: false, addEventListener: (vrsta, s) => { if (vrsta === "visibilitychange") naPromjenu = s; } };
const kartica = (vidi) => { document.hidden = !vidi; naPromjenu(); };
const stanje = (broj, pokretanje = "a") => ({ pokretanje, broj });

SKRIPTA();
jednako("adresa", zadnja().adresa, "/api/events");
zadnja().stigne("connected", stanje(4));
jednako("kartica koja se gleda drži vezu", [otvorenih(), receno()], [1, []]);

kartica(false);
cekaj(1000);
kartica(true);
cekaj(5000);
jednako("kratak odlazak ne prekida vezu", [otvorenih(), veze.length], [1, 1]);

kartica(false);
cekaj(3000);
jednako("kartica u pozadini nema vezu", otvorenih(), 0);
kartica(true);
zadnja().stigne("connected", stanje(4));
jednako("povratak bez promjene", [otvorenih(), veze.length, receno()], [1, 2, []]);

zadnja().stigne("users_updated", { message: "Upisan je novi djelatnik", broj: 5 });
jednako("promjena dok se gleda", receno(), ["Upisan je novi djelatnik"]);
zadnja().stigne("duty_added", { broj: 6 });
jednako("promjena bez poruke", receno(), ["Dodijeljeno novo zaduženje"]);
kartica(false);
cekaj(3000);
kartica(true);
zadnja().stigne("connected", stanje(6));
jednako("već javljena promjena ne javlja se opet", receno(), []);

kartica(false);
cekaj(3000);
kartica(true);
zadnja().stigne("connected", stanje(8));
jednako("promjena iz vremena u pozadini", receno(), ["Podaci djelatnika u međuvremenu su promijenjeni"]);
zadnja().stigne("connected", stanje(0, "b"));
jednako("program ponovno pokrenut", [otvorenih(), receno()], [1, []]);

// kartica otvorena u pozadini vezu drži samo do prve poruke
document.hidden = true;
const prije = otvorenih();
SKRIPTA();
zadnja().stigne("connected", stanje(0, "b"));
jednako("otvorena u pozadini", otvorenih(), prije);
kartica(true);
zadnja().stigne("connected", stanje(1, "b"));
jednako("prvi pogled poslije promjene", [otvorenih(), receno()], [prije + 1, ["Podaci djelatnika u međuvremenu su promijenjeni"]]);

console.log(greske.length ? greske.join("\n") : "sve u redu");
