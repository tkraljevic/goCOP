package web

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

func TestRazdobljeJutra(t *testing.T) {
	sada := time.Date(2026, 3, 10, 0, 30, 0, 0, models.Zagreb)
	for _, x := range []struct {
		polje, od, do, naziv, oznaka string
		dana                         int
		godina                       bool
	}{
		{"godina", "2026-01-01", "2026-03-10", "2026.", "2026", 69, true},
		{"30", "2026-02-09", "2026-03-10", "Zadnjih 30 dana", "30-dana-do-2026-03-10", 30, false},
		{"2025", "2025-01-01", "2025-12-31", "2025.", "2025", 365, true},
		{"2024", "2024-01-01", "2024-12-31", "2024.", "2024", 366, true},
		{"2026-03", "2026-03-01", "2026-03-10", "Ožujak 2026.", "2026-03", 10, false},
		{"2025-10", "2025-10-01", "2025-10-31", "Listopad 2025.", "2025-10", 31, false},
	} {
		r, err := razdobljeIz(x.polje, sada)
		if err != nil || len(r.Dani) != x.dana {
			t.Fatalf("%s: %d dana, %v", x.polje, len(r.Dani), err)
		}
		prvi, zadnji := r.Dani[0], r.Dani[len(r.Dani)-1]
		if prvi.Format("2006-01-02") != x.od || zadnji.Format("2006-01-02") != x.do || r.Naziv != x.naziv || r.Oznaka != x.oznaka || r.Godina != x.godina {
			t.Errorf("%s: %+v", x.polje, r)
		}
		if h, _, _ := zadnji.Clock(); h != 0 {
			t.Errorf("%s: zadnji dan nije ponoć: %s", x.polje, zadnji)
		}
	}
	for _, polje := range []string{"", "2026-04", "2026", "2027", "sutra"} {
		if _, err := razdobljeIz(polje, sada); err == nil {
			t.Errorf("%q: primljeno, a nije razdoblje koje se može složiti", polje)
		}
	}
}

// Na Novu godinu „godina do danas” ima jedan dan, a stara se bira cijela.
// U UTC-u je tada još 31. prosinca.
func TestRazdobljeNaNovuGodinu(t *testing.T) {
	sada := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	for _, x := range []struct {
		polje, od, do, ukupno string
		dana                  int
	}{
		{"godina", "2027-01-01", "2027-01-01", "Do danas", 1},
		{"2026", "2026-01-01", "2026-12-31", "Cijela godina", 365},
	} {
		r, err := razdobljeIz(x.polje, sada)
		if err != nil || len(r.Dani) != x.dana {
			t.Fatalf("%s: %d dana, %v", x.polje, len(r.Dani), err)
		}
		if od, do := r.Dani[0].Format("2006-01-02"), r.Dani[x.dana-1].Format("2006-01-02"); od != x.od || do != x.do || !r.Godina || r.Ukupno != x.ukupno {
			t.Errorf("%s: %s do %s, %q", x.polje, od, do, r.Ukupno)
		}
	}
	o := obrazacJutra(nil, nil, nil, sada)
	if o.Godina != 2027 || o.Prosla != (OpcijaJutra{"2026", "Cijela 2026."}) || len(o.Mjeseci) != 13 ||
		o.Mjeseci[0].Naziv != "Siječanj 2027." || o.Mjeseci[12].Vrijednost != "2026-01" {
		t.Errorf("obrazac na Novu godinu: %+v", o)
	}
}

func TestPodrucjeIz(t *testing.T) {
	sektori := []models.Sector{{ID: "P", Name: "Sektor P"}}
	podrucja := []models.Area{{ID: 7, SectorID: "P", Name: "Mali sliv"}}
	if p, ok := podrucjeIz("7", sektori, podrucja); !ok || p.Sektor != "P" || p.Podrucje != 7 || p.Naziv != "BP 7 Mali sliv" || p.Oznaka != "bp-7" {
		t.Errorf("područje %+v", p)
	}
	if p, ok := podrucjeIz("P", sektori, podrucja); !ok || p.Sektor != "P" || p.Podrucje != 0 || p.Oznaka != "sektor-p" {
		t.Errorf("sektor %+v", p)
	}
	for _, polje := range []string{"", "8", "X"} {
		if _, ok := podrucjeIz(polje, sektori, podrucja); ok {
			t.Errorf("%q primljeno", polje)
		}
	}
}

// vodeP su Velika, u nju teče Srednja, a u Srednju Mala. Jarak ne kaže kamo
// teče, a dvije vode istog imena ne smiju se zamijeniti.
var vodeP = []models.Watercourse{
	{Code: "v-velika", Name: "Velika"},
	{Code: "v-jarak", Name: "Jarak"},
	{Code: "v-srednja", Name: "Srednja", FlowsInto: "v-velika"},
	{Code: "v-mala", Name: "Mala", FlowsInto: "Srednja"},
	{Code: "v-potok-1", Name: "Potok", FlowsInto: "Velika"},
	{Code: "v-potok-2", Name: "Potok"},
	{Code: "v-krug-1", Name: "Krug", FlowsInto: "v-krug-2"},
	{Code: "v-krug-2", Name: "Obrat", FlowsInto: "v-krug-1"},
}

func TestRedNizVodu(t *testing.T) {
	red := redNizVodu(vodeP)
	if len(red) != len(vodeP) {
		t.Fatalf("red ima %d voda, želim %d: %v", len(red), len(vodeP), red)
	}
	for _, par := range [][2]string{{"v-mala", "v-srednja"}, {"v-srednja", "v-velika"}, {"v-potok-1", "v-velika"}, {"v-jarak", "v-mala"}} {
		if red[par[0]] >= red[par[1]] {
			t.Errorf("%s mora biti prije %s: %v", par[0], par[1], red)
		}
	}
	if u := sifraUtoka("Potok", vodeP); u != "" {
		t.Errorf("ime koje imaju dvije vode dalo je %s", u)
	}
}

func TestMjerodavneLetve(t *testing.T) {
	letva := func(sifra, voda, sifraVode, km string, dionice ...string) models.Station {
		return models.Station{Code: sifra, Name: sifra, Watercourse: voda, WatercourseCode: sifraVode, Stationing: km, SectionCodes: dionice}
	}
	postaje := []models.Station{
		letva("nizvodna", "Velika", "v-velika", "rkm 10,5", "P.1.2", "P.1.10", "P.2.1"),
		letva("bez-km", "Velika", "v-velika", "", "P.1.1"),
		letva("uzvodna", "Velika", "v-velika", "rkm 1.020,3", "P.1.1"),
		letva("na-maloj", "Mala", "v-mala", "rkm 3", "P.1.3"),
		letva("nepoznata", "Bez registra", "", "rkm 5", "P.1.3"),
		letva("drugdje", "Velika", "v-velika", "rkm 50", "P.2.1"),
		letva("bez-dionice", "Velika", "v-velika", "rkm 60"),
	}
	dionice := []models.Section{{Code: "P.1.1"}, {Code: "P.1.2"}, {Code: "P.1.3"}, {Code: "P.1.10"}}
	var red []string
	letve := mjerodavneLetve(postaje, dionice, vodeP)
	for _, l := range letve {
		red = append(red, l.Letva.Code)
	}
	if !slices.Equal(red, []string{"na-maloj", "uzvodna", "nizvodna", "bez-km", "nepoznata"}) {
		t.Fatalf("red letava %v", red)
	}
	if !slices.Equal(letve[2].Dionice, []string{"P.1.2", "P.1.10"}) {
		t.Errorf("dionice %v; samo one iz odabranog područja, redom", letve[2].Dionice)
	}
}

func TestSazmiDionice(t *testing.T) {
	for _, x := range []struct{ iz, u []string }{
		{nil, nil},
		{[]string{"P.1.4"}, []string{"P.1.4"}},
		{[]string{"P.1.1", "P.1.2", "P.1.3", "P.1.5", "P.2.6"}, []string{"P.1.1–3", "P.1.5", "P.2.6"}},
		{[]string{"P.1.9", "P.1.10"}, []string{"P.1.9–10"}},
		{[]string{"P.1.a", "P.1.b", "bez"}, []string{"P.1.a", "P.1.b", "bez"}},
	} {
		if got := sazmiDionice(x.iz); !slices.Equal(got, x.u) {
			t.Errorf("%v → %v, želim %v", x.iz, got, x.u)
		}
	}
}

// Popis je u kodu, pa ista letva u njemu ne smije stajati dvaput; letva koje
// nema u registru javlja se umjesto da tiho nestane.
func TestLetveNaRijekama(t *testing.T) {
	var postaje []models.Station
	vidjena := map[string]bool{}
	for _, tok := range letveRijeka {
		for _, sifra := range tok.Letve {
			if vidjena[sifra] {
				t.Errorf("%s je na popisu dvaput", sifra)
			}
			vidjena[sifra] = true
			postaje = append(postaje, models.Station{Code: sifra})
		}
	}
	slices.Reverse(postaje)
	letve, nema := letveNaRijekama(postaje[1:])
	if len(letve) != len(postaje)-1 || letve[0].Letva.Code != "gornja-radgona" || letve[0].Voda != "Mura" || !slices.Equal(nema, []string{"ilok"}) {
		t.Errorf("%d letava, prva %+v, nema %v", len(letve), letve[0], nema)
	}
}

func TestObrazacJutra(t *testing.T) {
	sada := time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb)
	sektori := []models.Sector{{ID: "P", Name: "Sektor P"}, {ID: "R", Name: "Sektor R"}, {ID: "Z", Name: "Bez područja"}}
	podrucja := []models.Area{{ID: 1, SectorID: "P", Name: "Prvo"}, {ID: 2, SectorID: "P", Name: "Drugo"}, {ID: 3, SectorID: "R", Name: "Treće"}}
	duznost := func(sektor string, podrucje int, doseg models.ScopeType, primarna bool) models.Duty {
		d := models.Duty{ScopeType: doseg, IsActive: true, IsPrimary: primarna, SectorID: &sektor}
		if podrucje > 0 {
			d.AreaID = &podrucje
		}
		return d
	}
	for ime, x := range map[string]struct {
		duznosti []models.Duty
		zeli     string
	}{
		"bez dužnosti":           {nil, ""},
		"branjeno područje":      {[]models.Duty{duznost("P", 2, models.ScopeArea, true)}, "2"},
		"sektor":                 {[]models.Duty{duznost("R", 0, models.ScopeSector, true)}, "R"},
		"primarna ispred ostale": {[]models.Duty{duznost("P", 1, models.ScopeArea, false), duznost("R", 3, models.ScopeArea, true)}, "3"},
		"sektor bez područja":    {[]models.Duty{duznost("Z", 0, models.ScopeSector, true)}, ""},
		"bez sektora":            {[]models.Duty{{IsActive: true}}, ""},
	} {
		perms := &models.UserPermissions{User: models.User{Duties: x.duznosti}}
		o := obrazacJutra(perms, sektori, podrucja, sada)
		if o.Odabrano != x.zeli {
			t.Errorf("%s: odabrano %q, želim %q", ime, o.Odabrano, x.zeli)
		}
		if len(o.Podrucja) != 2 || len(o.Podrucja[0].Izbori) != 3 || o.Podrucja[0].Izbori[0].Vrijednost != "P" {
			t.Errorf("%s: područja %+v", ime, o.Podrucja)
		}
	}
	o := obrazacJutra(nil, sektori, podrucja, sada)
	if o.Odabrano != "" || o.Godina != 2026 || o.Prosla != (OpcijaJutra{"2025", "Cijela 2025."}) || len(o.Mjeseci) != 15 || o.Mjeseci[0].Naziv != "Ožujak 2026." || o.Mjeseci[14].Vrijednost != "2025-01" {
		t.Errorf("obrazac bez prava %+v", o)
	}
}
