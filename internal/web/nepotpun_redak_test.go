package web

import (
	"os"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Redak kojem nešto nedostaje spremanjem bi nestao, pa se obrazac letve ne
// sprema i piše što nedostaje. Potpuno prazan redak smije otpasti.
func TestNepotpunRedakLetve(t *testing.T) {
	povijest := func(f stationForm) error {
		f.Obrazac = obrazacHistorijat
		return f.provjeriBrojeve(&models.Station{})
	}
	kartica := func(f stationForm) error { return f.provjeriBrojeve(&models.Station{}) }
	for _, c := range []struct {
		ime  string
		err  error
		want string // prazno: sprema se
	}{
		{"povratni bez razdoblja", povijest(stationForm{ReturnLevels: `[{"years":"100"},{"years":" ","level_cm":"795"}]`}), "Povratni vodostaji, 2. redak: nije upisano „Jednom u (god.)”. Ispravi to pa spremi ponovno."},
		{"povratni, samo donja", povijest(stationForm{ReturnLevels: `[{"years":"100","low_cm":"762"}]`}), "1. redak: upisana je samo donja granica, a treba i gornja ili nijedna."},
		{"povratni, samo gornja", povijest(stationForm{ReturnLevels: `[{"years":"100","high_cm":"813"}]`}), "1. redak: upisana je samo gornja granica, a treba i donja ili nijedna."},
		{"povratni, obje granice", povijest(stationForm{ReturnLevels: `[{"years":"100","low_cm":"762","high_cm":"813"}]`}), ""},
		{"povratni prazan", povijest(stationForm{ReturnLevels: `[{"years":"","level_cm":" "}]`}), ""},
		{"kota, samo napomena", povijest(stationForm{ZeroDatumHistory: `[{"system":"TRST","note":"premještaj"}]`}), "Promjene kote nule, 1. redak: upiši barem „Vrijedi od” ili „Kota „0” (m)”, ili ukloni redak."},
		{"kota, samo datum", povijest(stationForm{ZeroDatumHistory: `[{"valid_from":"2001-01-01","note":"premještaj"}]`}), ""},
		{"kota prazna", povijest(stationForm{ZeroDatumHistory: `[{"system":"TRST"}]`}), ""},
		{"ograda bez izvora", povijest(stationForm{OgradeNiza: `[{"tekst":"zaleđeno"}]`}), "Ograde uz nizove, 1. redak: nije upisan „Izvor”."},
		{"ograda bez teksta", povijest(stationForm{OgradeNiza: `[{"izvor":"his2000"}]`}), "1. redak: nije upisano „Što treba znati”."},
		{"ograda, samo granica", povijest(stationForm{OgradeNiza: `[{"ispod":0}]`}), "1. redak: nije upisan „Izvor”."},
		{"ograda prazna", povijest(stationForm{OgradeNiza: `[{"izvor":"","ispod":null}]`}), ""},
		{"ekstrem, samo izvor", kartica(stationForm{Extremes: `[{"kind":"MAX","source":"DHMZ"}]`}), "Zabilježeni ekstremi, 1. redak: upiši barem „Vodostaj (cm)” ili „Datum”, ili ukloni redak."},
		{"ekstrem, samo godina", kartica(stationForm{Extremes: `[{"kind":"MAX","on_date":"1965","source":"DHMZ"}]`}), ""},
		{"ekstrem prazan", kartica(stationForm{Extremes: `[{"kind":"MIN","quality":"IZMJERENO"}]`}), ""},
	} {
		switch {
		case c.want == "" && c.err != nil:
			t.Errorf("%s: ne sprema se: %v", c.ime, c.err)
		case c.want != "" && (c.err == nil || !strings.Contains(c.err.Error(), c.want)):
			t.Errorf("%s: %v, a treba %q", c.ime, c.err, c.want)
		}
	}
}

// Ista pravila drže i skripte obrazaca, da redak ne nestane prije slanja
func TestNepotpunRedakUObrascu(t *testing.T) {
	const povijest = "../../web/templates/station_history_form.html"
	kod := `const alert = p => console.log(p);
function nepotpunRedak(` + dioDatoteke(t, "../../web/static/js/brojevi.js", "function nepotpunRedak(", "\n}\n") + `
}
const redak = o => ({querySelector: s => { const f = /data-field=(\w+)/.exec(s)[1]; return {value: o[f] || '', focus() {}}; }});
const proba = (popis, pravilo, ...retci) => { let stalo = 0; const e = {preventDefault() { stalo++; }, stopImmediatePropagation() { stalo++; }};
  if (!nepotpunRedak(e, popis, retci.map(redak), pravilo) && !stalo) console.log('u redu'); };
const povratni = ` + dioDatoteke(t, povijest, "nepotpunRedak(e, 'Povratni vodostaji', retci, ", ")) return false;") + `;
const kota = ` + dioDatoteke(t, povijest, "nepotpunRedak(e, 'Promjene kote nule', retci, ", ")) return false;") + `;
const ograda = ` + dioDatoteke(t, povijest, "nepotpunRedak(e, 'Ograde uz nizove', retci, ", ")) return false;") + `;
const ekstrem = ` + dioDatoteke(t, "../../web/templates/station_form.html", "nepotpunRedak(e, 'Zabilježeni ekstremi', retci, ", ")) return false;") + `;
proba('P', povratni, {}, {years: '100'}, {years: '100', low_cm: '1', high_cm: '2'});
proba('P', povratni, {years: '100'}, {level_cm: '795'});
proba('P', povratni, {years: '100', low_cm: '1'});
proba('K', kota, {system: 'TRST'}, {datum: '80'});
proba('K', kota, {system: 'TRST', note: 'premještaj'});
proba('O', ograda, {}, {izvor: 'a', tekst: 'b'});
proba('O', ograda, {izvor: 'a'});
proba('O', ograda, {ispod: '0'});
proba('E', ekstrem, {kind: 'MAX'}, {on_date: '1965'});
proba('E', ekstrem, {kind: 'MAX', source: 'arhiva'});`
	nije := func(red, treba string) string {
		return "Izmjene nisu spremljene. " + red + ". redak: " + treba
	}
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"u redu", nije("P, 2", "nije upisano „Jednom u (god.)”. Upiši ga ili ukloni redak."), nije("P, 1", "upisana je samo donja granica. Upiši i gornju ili isprazni donju."),
		"u redu", nije("K, 1", "upiši barem „Vrijedi od” ili „Kota „0“ (m)”, ili ukloni redak."),
		"u redu", nije("O, 1", "nije upisano „Što treba znati”. Upiši ga ili ukloni redak."), nije("O, 1", "nije upisan „Izvor”. Upiši ga ili ukloni redak."),
		"u redu", nije("E, 1", "upiši barem „Vodostaj (cm)” ili „Datum”, ili ukloni redak."),
	})
}

// Kad skripta s provjerom nije stigla, obrazac ne ode: prazan popis obrisao bi
// sve što je na letvi spremljeno
func TestPopisLetveBezSkripteProvjere(t *testing.T) {
	for staza, broj := range map[string]int{"../../web/templates/station_history_form.html": 3, "../../web/templates/station_form.html": 1} {
		kod := `
let slusac, stalo = 0;
const document = {getElementById: () => ({addEventListener: (v, s) => { slusac = s; }})}, alert = p => console.log(p.split(' jer')[0]);
function priSlanju(slozi) {` + dioDatoteke(t, staza, "function priSlanju(slozi) {", "\n  function collect") + `
priSlanju(() => nepotpunRedak());
slusac({preventDefault() { stalo++; }, stopImmediatePropagation() { stalo++; }});
console.log(stalo);
priSlanju(() => true);
slusac({});`
		usporediRetke(t, izvrsiSkriptu(t, kod), []string{"Izmjene nisu spremljene", "2"})
		html, err := os.ReadFile(staza)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(html), "  priSlanju(collect"); n != broj {
			t.Errorf("%s: preko priSlanju ide %d popisa, a treba %d", staza, n, broj)
		}
	}
}
