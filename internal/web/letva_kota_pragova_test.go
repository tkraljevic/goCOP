package web

import (
	"encoding/json"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kvačica „Akumulacija ili retencija” i pragovi upisani kao kota: sprema se
// kota, a uz kotu nule prag je po njoj u cm na letvi, i kad se nula poslije
// ispravi. Zahtjev bez kvačice ne mijenja je.
func TestKvacicaAkumulacijeIPragoviUKoti(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	admin := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true}
	perms := &models.UserPermissions{User: *admin, IsGlobalAdmin: true}
	posalji := func(promjene url.Values) string {
		t.Helper()
		forma := url.Values{"id": {l.letva.ID.String()}, "obrazac": {obrazacKartica}, "name": {"Jezerce"}, "zero_datum_system": {"TRST"}, "extremes": {"[]"}}
		for k, v := range promjene {
			forma[k] = v
		}
		return kamoVodiObrazac(t, h.HandleUpdateStationAPI, admin, perms, forma)
	}
	uspjelo := func(korak, odg string) {
		t.Helper()
		if !strings.Contains(odg, "success=") {
			t.Fatalf("%s: %s", korak, odg)
		}
	}
	prag := func(p models.Threshold) int {
		if p.Cm == nil {
			return -1
		}
		return *p.Cm
	}

	if odg := posalji(url.Values{"prep": {"216,38"}}); !strings.Contains(odg, "Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”") {
		t.Errorf("obična letva: %s", odg)
	}
	s := url.Values{"akumulacija_obrazac": {"1"}, "akumulacija_retencija": {"1"}}
	uz := func(polja url.Values) url.Values {
		out := url.Values{}
		for _, m := range []url.Values{s, polja} {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	if odg := posalji(uz(url.Values{"prep": {"638"}})); !strings.Contains(odg, "letva nema kotu nule, pa se prag upisuje kao kota vode u m n. J. m.") {
		t.Errorf("cm bez nule: %s", odg)
	}
	uspjelo("kote bez nule", posalji(uz(url.Values{"prep": {"216,38"}, "regular": {"217,00 m n. J. m."}})))
	st := l.ucitaj(t)
	if !st.AkumulacijaRetencija || prag(st.Prep) != 21638 || prag(st.Regular) != 21700 || st.Prep.Label() != "216,38 m n. J. m." {
		t.Fatalf("bez nule: kvačica %v, pragovi %d i %d, piše %q", st.AkumulacijaRetencija, prag(st.Prep), prag(st.Regular), st.Prep.Label())
	}

	// upiše se nula, a pragovi ostanu kako stoje u polju
	uspjelo("nula", posalji(url.Values{"zero_datum": {"210,000"}, "prep": {st.Prep.ZaPolje()}, "regular": {st.Regular.ZaPolje()}}))
	st = l.ucitaj(t)
	if !st.AkumulacijaRetencija || prag(st.Prep) != 638 || prag(st.Regular) != 700 {
		t.Fatalf("s nulom: kvačica %v, pragovi %d i %d; treba 638 i 700", st.AkumulacijaRetencija, prag(st.Prep), prag(st.Regular))
	}
	uspjelo("oboje", posalji(url.Values{"zero_datum": {"210,000"}, "prep": {"+638"}, "regular": {"217,50"}, "emergency": {"820"}}))
	if st = l.ucitaj(t); prag(st.Prep) != 638 || prag(st.Regular) != 750 || prag(st.Emergency) != 820 {
		t.Errorf("cm i kota zajedno: %d, %d, %d", prag(st.Prep), prag(st.Regular), prag(st.Emergency))
	}
	polja := url.Values{"zero_datum": {"210,500"}, "prep": {st.Prep.ZaPolje()}, "regular": {st.Regular.ZaPolje()}, "emergency": {st.Emergency.ZaPolje()}}
	uspjelo("ispravljena nula", posalji(polja))
	if st = l.ucitaj(t); st.Regular.ZaPolje() != "217,50" || prag(st.Prep) != 638 || prag(st.Regular) != 700 || prag(st.Emergency) != 820 {
		t.Errorf("ispravljena nula: %d, %d (%s), %d; mijenja se samo prag upisan kao kota", prag(st.Prep), prag(st.Regular), st.Regular.ZaPolje(), prag(st.Emergency))
	}
	uspjelo("cm umjesto kote", posalji(url.Values{"zero_datum": {"210,000"}, "prep": {"+638"}, "regular": {"750"}, "emergency": {"820"}}))
	if st = l.ucitaj(t); st.Regular.ZaPolje() != "+750" {
		t.Errorf("prag upisan u cm preko kote: u polju %q", st.Regular.ZaPolje())
	}
	uspjelo("kota natrag", posalji(url.Values{"zero_datum": {"210,000"}, "prep": {"+638"}, "regular": {"217,50"}, "emergency": {"820"}}))
	for unos, zeli := range map[string]string{
		"216,3":  "mora biti viši od praga za pripremno stanje (638 cm)",
		"21750":  "Kotu upiši u metrima, npr. 217,50",
		"49,00":  "kota vode je od 50 do 400 m",
		"112,50": "a to bi bilo −9750 cm na letvi, što nije moguće",
		"oko 3":  "a prag je broj centimetara na letvi, npr. 350, ili kota vode u m n. J. m., npr. 112,50",
	} {
		if odg := posalji(url.Values{"zero_datum": {"210,000"}, "prep": {"+638"}, "regular": {unos}}); !strings.Contains(odg, zeli) {
			t.Errorf("%s: %s, a treba %q", unos, odg, zeli)
		}
	}
	uspjelo("bez kvačice", posalji(url.Values{"akumulacija_obrazac": {"1"}, "zero_datum": {"210,000"}, "prep": {"+638"}}))
	if l.ucitaj(t).AkumulacijaRetencija {
		t.Error("skinuta kvačica mora se spremiti")
	}
}

// Letva kojoj su pragovi od prije upisani u cm kote prikazuje ih u metrima, i
// spremanje nedirnutog obrasca ih ne mijenja
func TestPragoviUpisaniKaoCmKote(t *testing.T) {
	stari := models.Threshold{Cm: cm(21638), Raw: "+21638"}
	st := models.Station{Prep: stari}
	if stari.ZaPolje() != "216,38" || !st.PragUKoti() {
		t.Errorf("polje %q, prima kotu %v", stari.ZaPolje(), st.PragUKoti())
	}
	for unos, zeli := range map[string]int{"216,38": 21638, "+21638": 21638, "216,38 (Plan)": 21638, "216,40": 21640, "21640": 21640} {
		p := &provjeraBrojeva{}
		p.prag("P", unos, stari, st)
		if got := pragIzUnosa(st, stari, unos); p.greska("x") != nil || got.Cm == nil || *got.Cm != zeli {
			t.Errorf("%s: %+v, %v", unos, got, p.greska("x"))
		}
	}
	html := iscrtaj(t, "station_form.html", StationPageData{CurrentUser: &models.User{FullName: "Test"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Station: st, IsEdit: true})
	for _, dio := range []string{`value="216,38"`, "data-prima-kotu", "Pripremno stanje (P) · cm ili m n. J. m.", `name="akumulacija_retencija" value="1" >`} {
		if !strings.Contains(html, dio) {
			t.Errorf("obrazac nema %q", dio)
		}
	}
	if html := iscrtaj(t, "station_form.html", StationPageData{CurrentUser: &models.User{FullName: "Test"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Station: models.Station{}}); strings.Contains(html, "data-prima-kotu") {
		t.Error("obična letva ne prima prag kao kotu")
	}
}

// Skripta obrasca letve pušta kotu u polje praga samo na akumulaciji
func TestSkriptaPragaUKoti(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("nema node")
	}
	redci := [][]string{ // vrsta, upisano, "" ili "krivo"
		{"prag", "216,38", "krivo"}, {"pragkota", "216,38", ""}, {"pragkota", "216,38 m n. J. m.", ""}, {"pragkota", "638", ""}, {"pragkota", "638 cm", ""},
		{"pragkota", "oko 3", "krivo"}, {"pragkota", "216,38 N", "krivo"},
	}
	ulaz, err := json.Marshal(redci)
	if err != nil {
		t.Fatal(err)
	}
	kod := "const document = {addEventListener: () => {}};\n" + dioDatoteke(t, "../../web/static/js/brojevi.js", "", "function neispravnaPoljaBroja") +
		"\nconsole.log(JSON.stringify(" + string(ulaz) + ".filter(r => (porukaBroja(r[0], r[1], '') !== '') !== (r[2] !== ''))));"
	izlaz, err := exec.Command(node, "-e", kod).Output()
	if s := strings.TrimSpace(string(izlaz)); err != nil || s != "[]" {
		t.Errorf("krivo prosuđeno: %s, %v", s, err)
	}
}
