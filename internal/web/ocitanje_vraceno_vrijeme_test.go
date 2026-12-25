package web

import "testing"

// skriptaVremenaOcitanja je dio obrasca očitanja koji pri slanju osvježi
// nedirnuto vrijeme, s najmanjim lažnim obrascem. Sat se pomiče ručno.
func skriptaVremenaOcitanja(t *testing.T) string {
	t.Helper()
	return `
process.env.TZ = 'UTC';
let sat = 0, pitanja = 0;
Date.now = () => Date.parse('2026-01-05T07:' + String(sat).padStart(2, '0') + ':10Z');
const confirm = () => { pitanja++; return true; };
function otvori(vrijeme) {
  const slusaci = {}, slusaj = (na) => (v, s) => { (slusaci[na + v] = slusaci[na + v] || []).push(s); };
  const javi = (sto) => (slusaci[sto] || []).forEach((s) => s({ preventDefault() {} }));
  const form = { addEventListener: slusaj('obrazac ') };
  const polje = { form, value: vrijeme, dataset: { zadano: vrijeme }, addEventListener: slusaj('polje '), focus() {} };
  const document = { getElementById: () => polje };
  (function () {` + dioDatoteke(t, "../../web/templates/reading_form.html", "(function () {\n    const polje = document.getElementById('measured_at');", "const OPISI") + `
  return { polje, javi, posalji() { javi('obrazac submit'); return polje.value; } };
}
`
}

// Očitanje vraćeno u obrazac u istoj minuti u kojoj je poslano ima isto
// vrijeme kao i svjež obrazac. Ponovno poslano u idućoj minuti ipak je isto
// očitanje, pa vrijeme ostaje.
func TestVracenoOcitanjeCuvaVrijeme(t *testing.T) {
	kod := skriptaVremenaOcitanja(t) + `
sat = 3;
const nedirnuto = otvori('2026-01-05T07:00');
console.log('nedirnuto ' + nedirnuto.posalji());
sat = 4;
console.log('ponovno poslano ' + nedirnuto.posalji());
const vraceno = otvori('2026-01-05T07:03');
vraceno.javi('obrazac upisano-vraceno');
console.log('vraćeno ' + vraceno.posalji());
sat = 40;
const staro = otvori('2026-01-05T07:03');
staro.javi('obrazac upisano-vraceno');
console.log('vraćeno poslije pola sata ' + staro.posalji() + ', pitanja ' + pitanja);`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"nedirnuto 2026-01-05T07:03",
		"ponovno poslano 2026-01-05T07:03",
		"vraćeno 2026-01-05T07:03",
		"vraćeno poslije pola sata 2026-01-05T07:03, pitanja 1",
	})
}
