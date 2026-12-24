package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

func TestProvjeraBrojeva(t *testing.T) {
	bez, uputa := models.Threshold{}, models.Threshold{Raw: "uputa iz pravilnika"}
	stari := models.Threshold{Cm: cm(320), Raw: "+320 (23.06.2010.)"}
	for _, s := range []struct {
		vrsta, upisano string
		spremljeno     models.Threshold
		krivo          string
	}{
		{"broj", "", bez, ""}, {"broj", " 45,55 ", bez, ""}, {"broj", "1.234,5", bez, ""}, {"broj", "−3,5", bez, ""},
		{"broj", "45,55 N", bez, "a to nije broj"}, {"broj", "1O2", bez, "a to nije broj"}, {"broj", "NaN", bez, "a to nije broj"}, {"broj", "inf", bez, "a to nije broj"}, {"broj", "1,2,3", bez, "a to nije broj"},
		{"cijeli", "", bez, ""}, {"cijeli", "0", bez, ""}, {"cijeli", "4155", bez, ""}, {"cijeli", "1.234", bez, ""}, {"cijeli", "1.234.567", bez, ""}, {"cijeli", "4155,00", bez, ""},
		{"cijeli", "12,5", bez, "a treba cijeli broj"}, {"cijeli", "oko 300", bez, "a treba cijeli broj"},
		{"cm", "", bez, ""}, {"cm", "+775", bez, ""}, {"cm", "775 cm", bez, ""}, {"cm", "7,75 m", bez, "a treba cijeli broj centimetara"},
		{"prag", "", stari, ""}, {"prag", "350", bez, ""}, {"prag", "+350", bez, ""}, {"prag", "350 cm", bez, ""}, {"prag", "350CM", stari, ""}, {"prag", "-20", bez, ""},
		{"prag", "uputa iz pravilnika", uputa, ""}, {"prag", "320 (1.1.2000.)", stari, ""},
		{"prag", "druga uputa", uputa, "a prag je cijeli broj centimetara"}, {"prag", "35o", bez, "a prag je cijeli broj centimetara"}, {"prag", "206,30", bez, "a prag je cijeli broj centimetara"},
		{"prag", "206,30 m n. m.", bez, "a to su metri nad morem"}, {"prag", "206,30 mnm", bez, "a to su metri nad morem"}, {"prag", "206.30m", stari, "a to su metri nad morem"},
	} {
		p := &provjeraBrojeva{}
		switch s.vrsta {
		case "broj":
			p.broj("Polje", s.upisano)
		case "cijeli":
			p.cijeli("Polje", s.upisano)
		case "cm":
			p.centimetri("Polje", s.upisano)
		case "prag":
			p.prag("Polje", s.upisano, s.spremljeno)
		}
		if err := p.greska("Letva nije spremljena"); (err != nil) != (s.krivo != "") || err != nil && !strings.Contains(err.Error(), "u polju „Polje” piše „"+strings.TrimSpace(s.upisano)+"”, "+s.krivo) {
			t.Errorf("%s %q: %v, želim %q", s.vrsta, s.upisano, err, s.krivo)
		}
	}
	p := &provjeraBrojeva{}
	p.broj("Prvo", "x")
	p.broj("Drugo", "y")
	if got := p.greska("Voda nije spremljena").Error(); got != "Voda nije spremljena: u polju „Prvo” piše „x”, a to nije broj; u polju „Drugo” piše „y”, a to nije broj. Ispravi ta polja i spremi ponovno." {
		t.Errorf("dva polja: %s", got)
	}
}

// kamoVodiObrazac šalje obrazac rukovatelju i vraća kamo vodi odgovor
func kamoVodiObrazac(t *testing.T, h http.HandlerFunc, u *models.User, perms *models.UserPermissions, forma url.Values) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(forma.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h(w, r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms)))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("odgovor %d: %s", w.Code, w.Body.String())
	}
	return mustUnescape(w.Header().Get("Location"))
}

// Letva s krivo utipkanim brojem se ne sprema, a ono što je bilo upisano
// ostaje. Prag „350 cm” prima se kao 350, a kota nad morem se odbija.
func TestLetvaSKrivimBrojemSeNeSprema(t *testing.T) {
	l := novaLetvaSPravima(t)
	st := *l.letva
	kota := 81.25
	st.ZeroDatum, st.Prep = &kota, models.Threshold{Cm: cm(300), Raw: "+300"}
	st.Regular = models.Threshold{Raw: "uputa iz pravilnika"}
	st.ReturnLevels = []models.StationReturnLevel{{Years: 100, LevelCm: cm(700)}}
	if err := l.stationRepo.UpdateStation(t.Context(), &st); err != nil {
		t.Fatal(err)
	}
	h := NewStationsHandler(l.stations, nil)
	admin := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true}
	perms := &models.UserPermissions{User: *admin, IsGlobalAdmin: true}
	posalji := func(promjene url.Values) string {
		forma := url.Values{"id": {st.ID.String()}, "obrazac": {obrazacKartica}, "name": {st.Name}, "zero_datum": {"81,250"}, "prep": {"+300"}, "regular": {"uputa iz pravilnika"}, "extremes": {"[]"}}
		for k, v := range promjene {
			forma[k] = v
		}
		return kamoVodiObrazac(t, h.HandleUpdateStationAPI, admin, perms, forma)
	}
	uredi := "/stations/" + st.ID.String() + "/edit?error=Letva nije spremljena: u polju „"
	for _, s := range []struct {
		polja url.Values
		zeli  string
	}{
		{url.Values{"zero_datum": {"81,25O"}}, uredi + "Kota „0”, Trst” piše „81,25O”, a to nije broj. Ispravi to polje i spremi ponovno."},
		{url.Values{"latitude": {"45,55 N"}}, uredi + "Geografska širina” piše „45,55 N”"},
		{url.Values{"umjerenje_nagib": {"0,85x"}}, uredi + "Umjerenje, nagib” piše"},
		{url.Values{"umjerenje_odsjecak": {"x"}}, uredi + "Umjerenje, odsječak” piše"},
		{url.Values{"prep": {"206,30 m n. m."}}, uredi + "Pripremno stanje (P)” piše „206,30 m n. m.”, a to su metri nad morem."},
		{url.Values{"extremes": {`[{"level_cm":"700"},{"level_cm":"7oo"}]`}}, uredi + "Zabilježeni ekstremi, 2. redak, Vodostaj” piše „7oo”"},
		{url.Values{"extremes": {`[{`}}, "/stations/" + st.ID.String() + "/edit?error=Letva nije spremljena jer popis „Zabilježeni ekstremi” nije stigao cijeli. Ništa nije promijenjeno."},
		{url.Values{"obrazac": {obrazacHistorijat}, "return_levels": {`[{"years":"sto","level_cm":"700","low_cm":"x","high_cm":""}]`}, "zero_datum_history": {`[{"datum":"8o"}]`}},
			"/historijat/uredi?error=Historijat letve nije spremljen: u polju „Povratni vodostaji, 1. redak, Jednom u (god.)” piše „sto”, a treba cijeli broj godina, npr. 100; u polju „Povratni vodostaji, 1. redak, Donja” piše „x”, a treba cijeli broj centimetara, npr. 350; u polju „Promjene kote nule, 1. redak, Kota „0”” piše „8o”"},
	} {
		if got := posalji(s.polja); !strings.Contains(got, s.zeli) {
			t.Errorf("%v:\n%s\nželim:\n%s", s.polja, got, s.zeli)
		}
		sada := l.ucitaj(t)
		if sada.ZeroDatum == nil || *sada.ZeroDatum != kota || sada.Prep.Cm == nil || *sada.Prep.Cm != 300 || len(sada.ReturnLevels) != 1 {
			t.Fatalf("%v: stara vrijednost je promijenjena: %+v", s.polja, sada)
		}
	}
	if got := posalji(url.Values{"prep": {"350 cm"}}); !strings.Contains(got, "?success=") {
		t.Fatalf("prag s cm: %s", got)
	}
	if p := l.ucitaj(t); p.Prep.Cm == nil || *p.Prep.Cm != 350 || p.Prep.Raw != "350" || p.Regular.Raw != "uputa iz pravilnika" {
		t.Errorf("prag s cm: %+v, uputa %+v", p.Prep, p.Regular)
	}
	// nova letva: isto pravilo, ništa nije upisano
	if got := kamoVodiObrazac(t, h.HandleCreateStationAPI, admin, perms, url.Values{"name": {"Nova Primjerica"}, "regular": {"4oo"}}); !strings.Contains(got, "/stations/new?error=Letva nije spremljena: u polju „Redovna obrana (R)” piše „4oo”") {
		t.Errorf("nova letva: %s", got)
	}
}

// Registri: krivo utipkan broj zaustavi spremanje prije nego što se išta
// upiše. Servisa u ovoj probi nema, pa bi se svaki pokušaj upisa vidio.
func TestRegistriSKrivimBrojemSeNeSpremaju(t *testing.T) {
	id := uuid.NewString()
	voda, objekt, dionica, org, kraj := &WatercoursesHandler{}, &StructuresHandler{}, &SectionsHandler{}, &OrgHandler{}, &TerritoriesHandler{}
	for ime, s := range map[string]struct {
		h     http.HandlerFunc
		forma url.Values
		zeli  string
	}{
		"nova voda":       {voda.HandleCreateWatercourseAPI, url.Values{"length_km": {"133 km"}}, "/watercourses/new?error=Voda nije spremljena: u polju „Duljina (km)” piše „133 km”"},
		"voda":            {voda.HandleUpdateWatercourseAPI, url.Values{"code": {"potok-proba"}, "basin_km2": {"x"}, "avg_flow_m3s": {"y"}}, "/watercourses/potok-proba/edit?error=Voda nije spremljena: u polju „Površina sliva (km²)” piše „x”, a to nije broj; u polju „Prosječni protok"},
		"novi objekt":     {objekt.HandleCreate, url.Values{"latitude": {"45,6 N"}}, "/structures/new?error=Objekt nije spremljen: u polju „Zemljopisna širina”"},
		"sifon":           {objekt.HandleCreate, url.Values{"ima_sifon": {"1"}, "sifon_min_cm": {"oko 250"}}, "Najniži vodostaj vanjske strane za sifon”"},
		"objekt":          {objekt.HandleUpdate, url.Values{"id": {id}, "zero_datum": {"82,06m"}}, id + "/edit?error=Objekt nije spremljen: u polju „Kota „0” letve”"},
		"nova dionica":    {dionica.HandleCreateSection, url.Values{"area_id": {"1"}, "length_km": {"l2,5"}}, "/sections/new?area=1&error=Dionica nije spremljena: u polju „Ukupna duljina (km)” piše „l2,5”"},
		"dionica":         {dionica.HandleUpdateSection, url.Values{"code": {"P.1.1"}, "embankment_km": {"dva"}}, "/sections/P.1.1/edit?error=Dionica nije spremljena: u polju „Ukupno nasipa (km)”"},
		"područje":        {org.HandleSaveArea, url.Values{"id": {"1"}, "longitude": {"18,6 E"}}, "/organizacija/podrucja/1/edit?error=Branjeno područje nije spremljeno: u polju „Zemljopisna dužina”"},
		"nova županija":   {kraj.HandleCreateCounty, url.Values{"area_sqkm": {"4155,3"}}, "/territories/counties/new?error=Županija nije spremljena: u polju „Površina (km²)” piše „4155,3”, a treba cijeli broj"},
		"županija":        {kraj.HandleUpdateCounty, url.Values{"id": {"2"}, "population": {"oko 300"}}, "/territories/counties/2/edit?error=Županija nije spremljena: u polju „Stanovnika”"},
		"nova općina":     {kraj.HandleCreateMunicipality, url.Values{"county_id": {"2"}, "area_sqkm": {"x"}}, "/territories/municipalities/new?county_id=2&error=Grad ili općina nije spremljena: u polju „Površina (km²)”"},
		"općina":          {kraj.HandleUpdateMunicipality, url.Values{"id": {"3"}, "population": {"1,5"}}, "/territories/municipalities/3/edit?error=Grad ili općina nije spremljena: u polju „Stanovnika”"},
		"novo naselje":    {kraj.HandleCreateSettlementAPI, url.Values{"municipality_id": {"3"}, "population": {"sto"}}, "/territories/municipalities/3?error=Naselje nije spremljeno: u polju „Stanovnika”"},
		"izmjena naselja": {kraj.HandleUpdateSettlementAPI, url.Values{"municipality_id": {"3"}, "population": {"sto"}}, "error=Naselje nije spremljeno: u polju „Stanovnika”"},
	} {
		t.Run(ime, func(t *testing.T) {
			if got := kamoVodiObrazac(t, s.h, nil, nil, s.forma); !strings.Contains(got, s.zeli) {
				t.Errorf("%s\nželim: %s", got, s.zeli)
			}
		})
	}
}

// Isto pravilo u pregledniku: obrazac se ne pošalje, a spremljen zapis i opis
// uz isti broj praga prolaze
func TestSkriptaBrojevaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	redci := [][]string{ // vrsta, upisano, zadano, "" ili "krivo"
		{"broj", "", "", ""}, {"broj", "45,55", "", ""}, {"broj", "1 234,5", "", ""}, {"broj", "−3", "", ""}, {"broj", "45,55 N", "", "krivo"}, {"broj", "1O", "10", "krivo"}, {"broj", ",", "", "krivo"}, {"broj", "45,,55", "", "krivo"}, {"broj", "45.5.5", "", "krivo"}, {"broj", "1.234,5", "", ""}, {"broj", ",5", "", ""}, {"koordinata", "45,55 N", "", "krivo"},
		{"godine", "100", "", ""}, {"godine", "1.000", "", "krivo"},
		{"cijeli", "1.234", "", ""}, {"cijeli", "oko 5", "", "krivo"}, {"cijeli", "12,5", "", "krivo"}, {"cijeli", "4155,00", "", ""}, {"cijeli", "1.234.567", "", ""},
		{"cm", "+775 cm", "", ""}, {"cm", "7,75", "", "krivo"},
		{"prag", "350 cm", "", ""}, {"prag", "206,30 m n. m.", "", "krivo"}, {"prag", "uputa iz Plana", "uputa iz Plana", ""}, {"prag", "druga uputa", "uputa iz Plana", "krivo"}, {"prag", "320 (1.1.2000.)", "+320", ""}, {"prag", "3205 (1.1.2000.)", "+320", "krivo"},
	}
	ulaz, err := json.Marshal(redci)
	if err != nil {
		t.Fatal(err)
	}
	// kilometri poddionice idu istim putem, ali s vlastitim zapisom
	km := "function nijeKm(" + dioDatoteke(t, "../../web/templates/section_form.html", "function nijeKm(", "function provjeriKm(") +
		`;console.log(JSON.stringify(['', '12+450', 'rkm 1424+850', '12,45', '0 + 235', '-1+500'].filter(nijeKm).concat(['12abc', 'dvanaest', '12+', 'l2+450', '1.424,85', '1.424+850', '12,4,5'].filter(x => !nijeKm(x)))));`
	if izlaz, err := exec.Command(node, "-e", km).Output(); err != nil || strings.TrimSpace(string(izlaz)) != "[]" {
		t.Errorf("kilometri krivo prosuđeni: %s %v", izlaz, err)
	}
	kod := "const document = {addEventListener: () => {}};\n" + dioDatoteke(t, "../../web/static/js/brojevi.js", "", "function neispravnaPoljaBroja") +
		"\nconsole.log(JSON.stringify(" + string(ulaz) + ".filter(r => (porukaBroja(r[0], r[1], r[2]) !== '') !== (r[3] !== ''))));"
	izlaz, err := exec.Command(node, "-e", kod).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	// skripta i program čitaju isti broj
	for _, v := range []string{"1.234,5", "−50", "1 200", "1.200", ",5", "+3", "45,,55", "12,5,7", "x"} {
		izlaz, err := exec.Command(node, "-e", strings.Split(kod, "\nconsole.log(")[0]+"\nconsole.log(JSON.stringify(brojIzPolja(process.argv[1])));", v).Output()
		if err != nil {
			t.Fatal(err)
		}
		zeli := "null"
		if f, ok := parseBroj(v); ok {
			zeli = strconv.FormatFloat(f, 'f', -1, 64)
		}
		if s := strings.TrimSpace(string(izlaz)); s != zeli {
			t.Errorf("%q: skripta %s, program %s", v, s, zeli)
		}
	}
	if s := strings.TrimSpace(string(izlaz)); s != "[]" {
		t.Errorf("krivo prosuđeno: %s", s)
	}
}
