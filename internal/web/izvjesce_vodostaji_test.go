package web

import (
	"net/url"
	"os"
	"regexp"
	"testing"

	"gocop/internal/models"
)

// Uz vodostaj u izvješću stoje i oznaka „iz očitanja” i napomena o kvaru
// mjernog uređaja. Obje ostaju dok broj stoji kakav je učitan, a kad dežurni
// upiše svoj broj, nestanu obje. Napomena koju je sam napisao uz svoj broj
// ostaje, a praznina u jednom retku ne pomakne polja drugoga.
func TestVodostajiIzvjescaIzvorINapomena(t *testing.T) {
	const kvar = "mjerni uređaj je u kvaru"
	obrazac := url.Values{
		"vodostaj_postaja":             {"Gornja", "Donja", "Srednja", "", "Bočna"},
		"vodostaj_station":             {"l1", "l2", "l3", "", "l5"},
		"vodostaj_sat":                 {"07:00", "07:00", "07:00", "", "07:00"},
		"vodostaj_vrijednost":          {"+120", "+135", "+150", "", ""},
		"vodostaj_jedinica":            {"cm", "cm", "cm", "cm", "cm"},
		"vodostaj_napomena":            {kvar, kvar, "očitao mjeritelj", "", kvar},
		"vodostaj_predlozeno":          {"+120", "+130", "+140", "", ""},
		"vodostaj_predlozena_napomena": {kvar, kvar, kvar, "", kvar},
		"vodostaj_izvor":               {"očitanja", "očitanja", "očitanja", "", ""},
		"vodostaj_izvor_postaja":       {"Gornja", "Donja", "Srednja", "", ""},
		"vodostaj_izvor_sat":           {"07:00", "07:00", "07:00", "", ""},
		"vodostaj_izvor_vrijednost":    {"+120", "+130", "+140", "", ""},
		"vodostaj_izvor_jedinica":      {"cm", "cm", "cm", "", ""},
	}
	want := []models.VodostajUIzvjescu{
		{Postaja: "Gornja", StationID: "l1", Sat: "07:00", Vrijednost: "+120", Jedinica: "cm", Izvor: "očitanja", Napomena: kvar},
		{Postaja: "Donja", StationID: "l2", Sat: "07:00", Vrijednost: "+135", Jedinica: "cm"},
		{Postaja: "Srednja", StationID: "l3", Sat: "07:00", Vrijednost: "+150", Jedinica: "cm", Napomena: "očitao mjeritelj"},
		{Postaja: "Bočna", StationID: "l5", Sat: "07:00", Jedinica: "cm", Napomena: kvar},
	}
	got := vodostajiIzvjesca(obrazac)
	if len(got) != len(want) {
		t.Fatalf("redaka %d, želim %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("redak %d: %+v, želim %+v", i+1, got[i], want[i])
		}
	}
}

// Polja retka čitaju se po rednom broju, pa svako mora stajati i u učitanom i
// u praznom retku obrasca; inače bi izvor ili napomena prešli na drugu letvu.
func TestRetciVodostajaImajuIstaPolja(t *testing.T) {
	b, err := os.ReadFile("../../web/templates/izvjesce_form.html")
	if err != nil {
		t.Fatal(err)
	}
	broj := map[string]int{}
	for _, m := range regexp.MustCompile(`name="(vodostaj_[a-z_]+)"`).FindAllStringSubmatch(string(b), -1) {
		broj[m[1]]++
	}
	if len(broj) != 13 {
		t.Errorf("polja retka %d, želim 13: %v", len(broj), broj)
	}
	for ime, n := range broj {
		if n != 2 {
			t.Errorf("polje %s stoji u %d od 2 vrste redaka", ime, n)
		}
	}
}
