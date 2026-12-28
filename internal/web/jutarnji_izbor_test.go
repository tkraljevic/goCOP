package web

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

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
		letva("bez-vode", "", "", "rkm 7", "P.1.3"),
	}
	dionice := []models.Section{{Code: "P.1.1"}, {Code: "P.1.2"}, {Code: "P.1.3"}, {Code: "P.1.10"}}
	var red []string
	letve := podrucneLetve(postaje, dionice, nil, vodeP, false)
	for _, l := range letve {
		red = append(red, l.Letva.Code)
	}
	if !slices.Equal(red, []string{"na-maloj", "uzvodna", "nizvodna", "bez-km", "nepoznata", "bez-vode"}) {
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
	letve, nema := letveNaRijekama(letveRijeka, postaje[1:], nil)
	if len(letve) != len(postaje)-1 || letve[0].Letva.Code != "gornja-radgona" || letve[0].Voda != "Mura" || !letve[0].Stalna || !slices.Equal(nema, []string{"ilok"}) {
		t.Errorf("%d letava, prva %+v, nema %v", len(letve), letve[0], nema)
	}
}

// Mađarske letve na Muri i Dravi stoje samo u tablici tih dviju rijeka, na
// svojem mjestu niz vodu; zajednička tablica triju rijeka nema ih, jer mora stati
// na A4. Kilometri su izmišljeni.
func TestMadarskeLetveNaDravi(t *testing.T) {
	dravaMura := []string{"gornja-radgona", "mursko-sredisce", "letenye",
		"ortilos", "botovo", "novo-virje", "vizvar", "barcs", "terezino-polje", "szentborbas", "vrbovka", "moslavina", "donji-miholjac",
		"dravaszabolcs", "belisce", "osijek"}
	zajednicka := []string{"gornja-radgona", "mursko-sredisce",
		"botovo", "novo-virje", "terezino-polje", "vrbovka", "moslavina", "donji-miholjac", "belisce", "osijek",
		"bratislava", "komarno", "esztergom", "budapest", "dunafoldvar", "baja", "mohacs", "bezdan",
		"batina", "apatin", "tikves", "aljmas", "bogojevo", "dalj", "vukovar", "ilok"}
	var postaje []models.Station
	for i, sifra := range slices.Concat(dravaMura, zajednicka[10:]) {
		postaje = append(postaje, models.Station{Code: sifra, Stationing: fmt.Sprintf("rkm %d", 900-10*i)})
	}
	slices.Reverse(postaje)
	for tablica, zeli := range map[string][]string{tablicaDravaMura: dravaMura, tablicaRijeke: zajednicka, tablicaDunav: zajednicka[10:]} {
		letve, nema, err := odaberiLetve(tablica, postaje, nil)
		if got := sifreLetava(letve); err != nil || len(nema) > 0 || !slices.Equal(got, zeli) {
			t.Errorf("%s: %v (nema %v, %v), želim %v", tablica, got, nema, err, zeli)
		}
	}
	// letva područja između dviju mađarskih; „barcs” je na popisu i kad je
	// upisan na drugoj vodi, pa nije mali vodotok
	podrucne := []letvaJutra{{Letva: models.Station{Code: "p-osmica", Stationing: "rkm 825"}, Voda: "Drava", SifraVode: "rijeka-drava"},
		{Letva: models.Station{Code: "barcs"}, Voda: "Potok", SifraVode: "v-potok"}}
	letve, _, err := odaberiLetve(tablicaDravaMura, postaje, podrucne)
	if got := sifreLetava(letve); err != nil || !slices.Equal(got, slices.Insert(slices.Clone(dravaMura), 8, "p-osmica")) {
		t.Errorf("s letvom područja: %v (%v)", got, err)
	}
	for _, tok := range letveRijeka {
		for _, sifra := range tok.SamoSvoja {
			if !slices.Contains(tok.Letve, sifra) {
				t.Errorf("%s nije na popisu letava za %s", sifra, tok.Voda)
			}
		}
	}
}

// podjelaP je izmišljeni registar za podjelu letava: sektor P s područjima 1, 2
// i 3 te objekti. Tikveš je u registru na dunavcu, a „vrbovka” na drugoj vodi.
func podjelaP() (postaje []models.Station, dionice []models.Section, objekti []models.Structure) {
	letva := func(sifra, voda, sifraVode, km string, dionice ...string) string {
		st := models.Station{ID: uuid.New(), Code: sifra, Name: sifra, Watercourse: voda, WatercourseCode: sifraVode, Stationing: km, SectionCodes: dionice}
		postaje = append(postaje, st)
		return st.ID.String()
	}
	letva("batina", "Dunav", "rijeka-dunav", "rkm 1.400", "P.1.1")
	letva("aljmas", "Dunav", "rijeka-dunav", "rkm 1.300")
	tikves := letva("tikves", "Dunavac", "v-dunavac", "nkm 2", "P.3.1")
	letva("p-gornja", "Dunav", "rijeka-dunav", "rkm 1.350", "P.3.1")
	letva("p-bez-km", "Dunav", "", "", "P.3.2")
	letva("vrbovka", "Potok", "v-potok-1", "rkm 90", "P.3.2")
	letva("p-osmica", "Drava", "rijeka-drava", "rkm 30", "P.2.1", "P.3.2")
	letva("p-na-maloj", "Mala", "v-mala", "rkm 3", "P.2.1")
	letva("p-dva-podrucja", "Srednja", "v-srednja", "rkm 8", "P.2.1", "P.1.2")
	uzvodno := letva("p-ustava-uzvodno", "Mala", "v-mala", "rkm 9", "P.2.2")
	nizvodno := letva("p-ustava-nizvodno", "Srednja", "v-srednja", "")
	unutarnji := letva("p-cs-unutarnji", "", "", "")
	vanjski := letva("p-cs-vanjski", "Drava", "rijeka-drava", "")
	letva("p-ničija", "Mala", "v-mala", "rkm 1")
	nasip := letva("p-nasip", "Mala", "v-mala", "rkm 2")
	dionice = []models.Section{{Code: "P.1.1", AreaID: 1}, {Code: "P.1.2", AreaID: 1}, {Code: "P.2.1", AreaID: 2}, {Code: "P.2.2", AreaID: 2},
		{Code: "P.3.1", AreaID: 3}, {Code: "P.3.2", AreaID: 3}}
	objekti = []models.Structure{
		{Kind: models.StructureKindSluice, AreaID: 2, StationID: uzvodno, StationDownID: nizvodno},
		{Kind: models.StructureKindPumpingStation, AreaID: 2, StationID: unutarnji, StationDownID: tikves},
		{Kind: models.StructureKindPumpingStation, AreaID: 1, StationDownID: vanjski},
		{Kind: models.StructureKindEmbankment, AreaID: 1, StationID: nasip},
	}
	return postaje, dionice, objekti
}

func sifreLetava(letve []letvaJutra) []string {
	var out []string
	for _, l := range letve {
		out = append(out, l.Letva.Code)
	}
	return out
}

// Svaka mjerodavna letva stoji u točno jednoj od triju podjela, a letva
// objekta samo u malim vodotocima ili uz svoju rijeku.
func TestPodjelaLetava(t *testing.T) {
	postaje, dionice, objekti := podjelaP()
	mjerodavne := podrucneLetve(postaje, dionice, nil, vodeP, false)
	koliko := map[string]int{}
	for tablica, zeli := range map[string][]string{
		// „p-gornja” na svojem mjestu niz vodu, bez km na kraju; Tikveš uz Dunav
		tablicaDunav:     {"tikves", "p-gornja", "aljmas", "p-bez-km"},
		tablicaDravaMura: {"vrbovka", "p-osmica", "p-cs-vanjski"},
		tablicaMali:      {"p-dva-podrucja", "p-ustava-uzvodno", "p-ustava-nizvodno", "p-na-maloj", "p-cs-unutarnji"},
	} {
		letve, _, err := odaberiLetve(tablica, postaje, podrucneLetve(postaje, dionice, objekti[:3], vodeP, tablica == tablicaMali))
		if err != nil {
			t.Fatal(err)
		}
		got := sifreLetava(letve)
		if tablica == tablicaDunav && got[0] == "batina" {
			got = got[1:]
		}
		if !slices.Equal(got, zeli) {
			t.Errorf("%s: %v, želim %v", tablica, got, zeli)
		}
		for _, l := range letve {
			koliko[l.Letva.Code]++
			if l.Stalna != (tablica != tablicaMali && slices.Contains([]string{"batina", "tikves", "aljmas", "vrbovka"}, l.Letva.Code)) {
				t.Errorf("%s: stalna %v", l.Letva.Code, l.Stalna)
			}
		}
	}
	for _, l := range mjerodavne {
		if koliko[l.Letva.Code] != 1 {
			t.Errorf("%s stoji u %d tablica, želim u jednoj", l.Letva.Code, koliko[l.Letva.Code])
		}
	}
	if koliko["p-ničija"] != 0 || koliko["p-nasip"] != 0 {
		t.Error("ulazi letva koja nije ni na dionici ni na crpnoj stanici ni ustavi")
	}
	if letve, _, err := odaberiLetve(tablicaMjerodavne, postaje, mjerodavne); err != nil || len(letve) != 9 {
		t.Errorf("mjerodavnih letava %d, želim 9: %v (%v)", len(letve), sifreLetava(letve), err)
	}
	samoRijeke := podrucneLetve(postaje, dionice[4:5], nil, vodeP, false)
	if _, _, err := odaberiLetve(tablicaMali, postaje, samoRijeke); err == nil || err.Error() != "na odabranom području nema malih vodotoka. Odaberi „Dunav” ili „Drava i Mura”" {
		t.Errorf("područje samo s letvama na Dunavu: %v", err)
	}
}

// Letva s dionicama u dva područja stoji jednom, u području prve dionice, a
// letva objekta u njegovu matičnom.
func TestPodrucjeLetve(t *testing.T) {
	postaje, dionice, objekti := podjelaP()
	letve := podrucneLetve(postaje, dionice, objekti[:3], vodeP, true)
	podrucja := map[string][]int{}
	for _, l := range letve {
		podrucja[l.Letva.Code] = append(podrucja[l.Letva.Code], l.Podrucje)
	}
	for sifra, zeli := range map[string]int{"p-dva-podrucja": 1, "p-osmica": 2, "p-ustava-nizvodno": 2, "p-cs-unutarnji": 2, "tikves": 3} {
		if !slices.Equal(podrucja[sifra], []int{zeli}) {
			t.Errorf("%s: područja %v, želim %d", sifra, podrucja[sifra], zeli)
		}
	}
	if d := letve[slices.Index(sifreLetava(letve), "p-dva-podrucja")].Dionice; !slices.Equal(d, []string{"P.1.2", "P.2.1"}) {
		t.Errorf("dionice %v, želim iz oba područja", d)
	}
}

// Letve s dvije strane iste ustave stoje jedna do druge, i na različitim
// vodama, na mjestu uzvodne; svaka zadržava svoju vodu.
func TestUpariObjekte(t *testing.T) {
	letva := func(sifra, voda string, podrucje int) letvaJutra {
		return letvaJutra{Letva: models.Station{ID: uuid.New(), Code: sifra}, Voda: voda, Podrucje: podrucje}
	}
	letve := []letvaJutra{letva("a", "Mala", 1), letva("b-uzvodno", "Mala", 1), letva("c", "Mala", 1), letva("b-nizvodno", "Velika", 2), letva("batina", "Dunav", 2)}
	id := func(i int) string { return letve[i].Letva.ID.String() }
	objekti := []models.Structure{{StationID: id(1), StationDownID: id(3)}, {StationID: id(2), StationDownID: id(4)},
		{StationID: id(1)}, {StationDownID: id(3)}, {StationID: id(0), StationDownID: id(0)}, {StationID: id(0), StationDownID: id(3)}}
	got := upariObjekte(letve, objekti)
	if s := sifreLetava(got); !slices.Equal(s, []string{"a", "b-uzvodno", "b-nizvodno", "c", "batina"}) {
		t.Fatalf("red letava %v", s)
	}
	if got[1].Par == "" || got[1].Par != got[2].Par || got[0].Par+got[3].Par+got[4].Par != "" {
		t.Errorf("parovi: %q %q %q %q %q", got[0].Par, got[1].Par, got[2].Par, got[3].Par, got[4].Par)
	}
	if got[2].Voda != "Velika" || got[2].Podrucje != 1 {
		t.Errorf("nizvodna letva: voda %s, područje %d", got[2].Voda, got[2].Podrucje)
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
