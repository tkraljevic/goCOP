package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"gocop/internal/models"
)

// probniObrazacKote glumi stranicu za skriptu obrasca: izbornik kojem se upiše
// vrijednost koje nema među ponuđenima ostane prazan, kao u pregledniku
const probniObrazacKote = `
const izbornik = () => {
  const options = [{value: 'TRST'}, {value: 'HVRS71'}]; let v = 'TRST';
  return { options, add: o => options.push(o), get value() { return v; },
    set value(x) { v = options.some(o => o.value === x) ? x : ''; } };
};
const redak = () => {
  const polja = {valid_from: {value: ''}, datum: {value: ''}, system: izbornik(), note: {value: ''}};
  return { querySelector: s => polja[s.match(/data-field=(\w+)/)[1]] };
};
function Option(text, value) { return {text, value}; }
const redci = [], izlaz = {value: ''};
const document = {
  getElementById: id => ({
    'tpl-zero': {content: {firstElementChild: {cloneNode: redak}}},
    'zero-rows': {appendChild: r => redci.push(r)},
    'zero_datum_history': izlaz,
  })[id],
  querySelectorAll: () => redci,
};
`

// spremiHistorijatKota otvori obrazac s upisanim promjenama kote, izvrši još
// nad retcima i vrati ono što bi se spremilo
func spremiHistorijatKota(t *testing.T, upisano []models.ZeroDatumChange, jos string) []models.ZeroDatumChange {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	kod := probniObrazacKote + "function addZeroRow(c) {" +
		dioDatoteke(t, "../../web/templates/station_history_form.html", "function addZeroRow(c) {", "(ZERO_HISTORY || [])") +
		string(jsonZaObrazac(upisano)) + ".forEach(addZeroRow);\n" + jos + "\nconst nepotpunRedak = () => false;\ncollectZeroHistory();\nconsole.log(izlaz.value);\n"
	skripta := filepath.Join(t.TempDir(), "historijat.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	return parseZeroDatumHistory(string(izlaz))
}

// Oznaka visinskog sustava uz promjenu kote ostaje kakva je upisana kad se
// historijat spremi, i kad je nema na izborniku ili nije upisana. Novi redak
// i dalje nudi Trst.
func TestHistorijatCuvaOznakuSustava(t *testing.T) {
	kota := 80.5
	upisano := []models.ZeroDatumChange{
		{ValidFrom: "1901-01-01", Datum: &kota, System: "Jadran", Note: "stari elaborat"},
		{ValidFrom: "1902-01-01", Datum: &kota, System: "mBf"},
		{ValidFrom: "1903-01-01", Datum: &kota},
		{ValidFrom: "1904-01-01", Datum: &kota, System: models.ZeroDatumSystemOld},
		{ValidFrom: "1905-01-01", Datum: &kota, System: models.ZeroDatumSystemNew},
	}
	spremljeno := spremiHistorijatKota(t, upisano, "")
	if !reflect.DeepEqual(spremljeno, upisano) {
		t.Errorf("spremljeno nije isto:\n%s\n%s", jsonZaObrazac(upisano), jsonZaObrazac(spremljeno))
	}

	// operater promijeni oznaku i doda novi redak
	spremljeno = spremiHistorijatKota(t, upisano[:1], `
redci[0].querySelector('[data-field=system]').value = 'HVRS71';
addZeroRow();
redci[1].querySelector('[data-field=valid_from]').value = '1906-01-01';`)
	if len(spremljeno) != 2 || spremljeno[0].System != models.ZeroDatumSystemNew || spremljeno[1].System != models.ZeroDatumSystemOld {
		t.Errorf("nakon promjene: %+v", spremljeno)
	}
}

// Poznata oznaka sprema se velikim slovima, kao i na kartici letve
func TestOznakaPromjeneKote(t *testing.T) {
	for ulaz, zelim := range map[string]string{" trst ": "TRST", "hvrs71": "HVRS71", "Jadran": "Jadran", "": ""} {
		if o := oznakaPromjeneKote(ulaz); o != zelim {
			t.Errorf("%q: %q, želim %q", ulaz, o, zelim)
		}
	}
}
