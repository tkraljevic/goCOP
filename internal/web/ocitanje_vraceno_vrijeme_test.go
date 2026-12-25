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
  const javi = (sto, detail) => (slusaci[sto] || []).forEach((s) => s({ preventDefault() {}, detail }));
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

// Poslije „Natrag” obrazac nosi vrijeme prethodnog očitanja. Drugi vodostaj
// upisan u njega novo je očitanje, pa ne smije dobiti to staro vrijeme. Vrijeme
// koje je osoba sama upisala ostaje, i kad je samo koju minutu unatrag.
func TestNovoOcitanjePoslijeNatragImaNovoVrijeme(t *testing.T) {
	kod := skriptaVremenaOcitanja(t) + `
const upisi = (s, vrijeme) => { s.polje.value = vrijeme; s.javi('polje input'); };
const natrag = (pri, promijeni) => {
  sat = 3;
  const prva = otvori('2026-01-05T07:00');
  pri(prva);
  const poslano = prva.posalji(), stranica = otvori('2026-01-05T07:19');
  stranica.polje.value = poslano;
  if ('programsko' in prva.polje.dataset) stranica.polje.dataset.programsko = '';
  stranica.javi('obrazac upisano-vraceno');
  sat = 20;
  promijeni(stranica);
  stranica.javi('obrazac poslano-promijenjeno', { polja: { measured_at: poslano } });
  sat = 21;
  return stranica.posalji();
};
const nista = () => {};
console.log('novi vodostaj ' + natrag(nista, nista));
console.log('upisano unatrag ' + natrag((s) => upisi(s, '2026-01-05T06:30'), nista));
console.log('upisano tri minute unatrag ' + natrag((s) => upisi(s, '2026-01-05T07:00'), nista));
console.log('vrijeme promijenjeno rukom ' + natrag(nista, (s) => upisi(s, '2026-01-05T07:10')));`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"novi vodostaj 2026-01-05T07:21",
		"upisano unatrag 2026-01-05T06:30",
		"upisano tri minute unatrag 2026-01-05T07:00",
		"vrijeme promijenjeno rukom 2026-01-05T07:10",
	})
}
