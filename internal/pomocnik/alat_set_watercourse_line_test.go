package pomocnik

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// izmišljena crta toka vode p-ravna, u stupnjevima
const crtaRavne = `{"type":"LineString","coordinates":[[18.10,45.50],[18.20,45.52],[18.30,45.55]]}`

func ulazRavne(geojson, dodatak string) string {
	return fmt.Sprintf(`{"watercourse_code":"p-ravna","geojson":%s%s}`, geojson, dodatak)
}

func TestSetWatercourseLinePrijedlogIPotvrda(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisUpisa(t, time.Now)
	admin := upisniKorisnik(korisnik("admin", true))
	sidra := `,"anchors":[{"rkm":20,"lon":18.10,"lat":45.50},{"rkm":10,"lon":18.30,"lat":45.55}]`

	p, err := pozoviAlatUpisa[PrijedlogTokaJa](t, s, admin, "set_watercourse_line", ulazRavne(crtaRavne, sidra))
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal == "" || p.Before.Points != 0 || p.After.Lines != 1 || p.After.Points != 3 || p.After.Anchors != 2 ||
		p.After.LengthKm < 10 || len(p.After.BBox) != 4 || len(p.Warnings) != 0 || len(p.After.RkmRange) != 2 {
		t.Fatalf("prijedlog %+v", p)
	}
	if w, err := o.vode.GetWatercourse(context.Background(), "p-ravna"); err != nil || w.Geometry != "" {
		t.Fatalf("prijedlog je upisao tok: %v", err)
	}
	u, err := pozoviAlatUpisa[UpisTokaJa](t, s, admin, "set_watercourse_line", fmt.Sprintf(`{"proposal":%q,"confirm":true}`, p.Proposal))
	if err != nil {
		t.Fatal(err)
	}
	if u.After.Points != 3 || !strings.Contains(u.Note, "upisan") {
		t.Errorf("upis %+v", u)
	}
	w, err := o.vode.GetWatercourse(context.Background(), "p-ravna")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.Geometry, `"tip":"rkm"`) || !strings.Contains(w.Geometry, "18.3") {
		t.Errorf("u bazi %s", w.Geometry)
	}

	// voda sad ima tok: bez replace odbija, s istim tokom nema promjene
	if _, err := pozoviAlatUpisa[PrijedlogTokaJa](t, s, admin, "set_watercourse_line", ulazRavne(crtaRavne, "")); err == nil ||
		!strings.Contains(err.Error(), "replace=true") || !strings.Contains(err.Error(), "2 sidara") {
		t.Errorf("bez replace: %v", err)
	}
	isti, err := pozoviAlatUpisa[PrijedlogTokaJa](t, s, admin, "set_watercourse_line", ulazRavne(crtaRavne, sidra+`,"replace":true`))
	if err != nil || isti.Proposal != "" || !strings.Contains(isti.Note, "Ništa se ne bi promijenilo") {
		t.Errorf("isti tok: %+v %v", isti, err)
	}

	// zamjena koja se u međuvremenu promijenila se ne upisuje
	nova, err := pozoviAlatUpisa[PrijedlogTokaJa](t, s, admin, "set_watercourse_line",
		ulazRavne(fmt.Sprintf("%q", crtaRavne), `,"replace":true`))
	if err != nil || nova.Before.Points != 3 || nova.After.Anchors != 0 {
		t.Fatalf("zamjena %+v %v", nova, err)
	}
	w.Geometry = strings.Replace(w.Geometry, "18.3", "18.31", 1)
	if err := o.vode.SetWatercourseGeometry(context.Background(), admin.Perms, "p-ravna", w.Geometry); err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviAlatUpisa[UpisTokaJa](t, s, admin, "set_watercourse_line",
		fmt.Sprintf(`{"proposal":%q,"confirm":true}`, nova.Proposal)); err == nil || !strings.Contains(err.Error(), "promijenio") {
		t.Errorf("promjena u međuvremenu: %v", err)
	}
}

func TestSetWatercourseLineOdbijenice(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisUpisa(t, time.Now)
	admin := upisniKorisnik(korisnik("admin", true))
	for _, c := range []struct {
		ime, ulaz, poruka string
		k                 Korisnik
	}{
		{"nije admin", ulazRavne(crtaRavne, ""), "globalni administrator", upisniKorisnik(korisnik("ana", false, preglednikSektora()))},
		{"bez vode", `{"geojson":` + crtaRavne + `}`, "watercourse_code", admin},
		{"nepoznata voda", `{"watercourse_code":"p-nema","geojson":` + crtaRavne + `}`, "nema u registru", admin},
		{"bez geojsona", `{"watercourse_code":"p-ravna"}`, "Nedostaje geojson", admin},
		{"metri", ulazRavne(`{"type":"LineString","coordinates":[[650000,5040000],[651000,5041000]]}`, ""), "WGS84", admin},
		{"zamijenjeno", ulazRavne(`{"type":"LineString","coordinates":[[45.5,18.1],[45.6,18.2]]}`, ""), "zamijenjeno", admin},
		{"jedna točka", ulazRavne(`{"type":"LineString","coordinates":[[18.1,45.5]]}`, ""), "dvije točke", admin},
		{"sidro daleko", ulazRavne(crtaRavne, `,"anchors":[{"rkm":5,"lon":18.2,"lat":45.7}]`), "km od crte", admin},
		{"točka rkm daleko", ulazRavne(`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},"geometry":`+
			crtaRavne+`},{"type":"Feature","properties":{"tip":"rkm","rkm":7},"geometry":{"type":"Point","coordinates":[18.2,45.7]}}]}`, ""),
			"rkm 7", admin},
		{"loš tekst", ulazRavne(`"{nije"`, ""), "GeoJSON", admin},
	} {
		if _, err := pozoviAlatUpisa[PrijedlogTokaJa](t, s, c.k, "set_watercourse_line", c.ulaz); err == nil ||
			!strings.Contains(err.Error(), c.poruka) {
			t.Errorf("%s: %v", c.ime, err)
		}
	}
	if _, err := pozoviAlatUpisa[UpisTokaJa](t, s, admin, "set_watercourse_line", `{"proposal":"p-nema","confirm":true}`); err == nil {
		t.Error("nepostojeći prijedlog")
	}
}

func TestSetWatercourseLineSidra(t *testing.T) {
	tok, err := sazetakToka([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":` + crtaRavne + `}]}`))
	if err != nil {
		t.Fatal(err)
	}
	// rkm uz crtu ne pada jednako: upozorenje, ne odbijanje
	u, err := provjeriSidra(tok, []SidroJa{{30, 18.10, 45.50}, {10, 18.20, 45.52}, {20, 18.30, 45.55}})
	if err != nil || len(u) != 1 || !strings.Contains(u[0], "ne slijede") {
		t.Errorf("neuredna sidra: %v %v", u, err)
	}
	if u, err := provjeriSidra(tok, []SidroJa{{30, 18.10, 45.50}, {30, 18.30, 45.55}}); err != nil || len(u) != 1 {
		t.Errorf("isti rkm: %v %v", u, err)
	}
	if _, err := provjeriSidra(SazetakTokaJa{Polygons: 1}, []SidroJa{{1, 18.1, 45.5}}); err == nil {
		t.Error("sidra uz samu površinu")
	}
	if _, _, err := najblizaCrta([][]tocka2{{{18.1, 45.5}}}, tocka2{18.1, 45.5}); err == nil {
		t.Error("crta s jednom točkom")
	}
	if pov, err := sazetakToka([]byte(`{"features":[{"geometry":{"type":"Polygon","coordinates":[]}}]}`)); err != nil || pov.Polygons != 1 {
		t.Errorf("površina %+v %v", pov, err)
	}
	if _, err := sazetakToka([]byte(`{`)); err == nil {
		t.Error("loš GeoJSON")
	}
	if tr := (&UpisTokaJa{Code: "p-ravna", After: SazetakTokaJa{Points: 3, LengthKm: 16.4, Anchors: 2}}).Trag(); tr !=
		"set_watercourse_line p-ravna: 0 → 3 točaka, 16,4 km, sidra 0 → 2" {
		t.Errorf("trag %q", tr)
	}
	if (*UpisTokaJa)(nil).Trag() != "" {
		t.Error("prazan trag")
	}
}

// lažniTok je servis vode s greškama po izboru
type lažniTok struct {
	w                          *models.Watercourse
	ima                        bool
	errVode, errToka, errUpisa error
}

func (l lažniTok) GetWatercourse(context.Context, string) (*models.Watercourse, error) {
	return l.w, l.errVode
}
func (l lažniTok) HasGeometry(context.Context, string) bool { return l.ima }
func (l lažniTok) GetWatercourseGeometry(context.Context, string) ([]byte, error) {
	return []byte(l.w.Geometry), l.errToka
}
func (l lažniTok) SetWatercourseGeometry(context.Context, *models.UserPermissions, string, string) error {
	return l.errUpisa
}

func TestSetWatercourseLineGreske(t *testing.T) {
	admin := upisniKorisnik(korisnik("admin", true))
	ctx := context.Background()
	pukne := errors.New("baza ne odgovara")
	alat := func(tok lažniTok, pr *Prijedlozi) Alat {
		return alatSetWatercourseLine(IzvoriUpisa{Tok: tok, Prijedlozi: pr})
	}
	ravna := &models.Watercourse{Code: "p-ravna", Name: "Ravna", Kind: "rijeka"}
	pr := NoviPrijedlozi(nil)
	for _, c := range []struct {
		ime, ulaz, poruka string
		tok               lažniTok
	}{
		{"loš ulaz", `{"watercourse_code":1}`, "nije ispravan", lažniTok{w: ravna}},
		{"potvrda bez prijedloga", `{"confirm":true}`, "proposal", lažniTok{w: ravna}},
		{"voda ne čita", ulazRavne(crtaRavne, ""), "baza", lažniTok{errVode: pukne}},
		{"tok ne čita", ulazRavne(crtaRavne, ""), "baza", lažniTok{w: ravna, ima: true, errToka: pukne}},
		{"jezero kao crta", ulazRavne(crtaRavne, ""), "", lažniTok{w: &models.Watercourse{Code: "p-ravna", Kind: "jezero"}}},
		{"previše sidara", ulazRavne(crtaRavne, `,"anchors":[`+strings.Repeat(`{"rkm":1,"lon":18.1,"lat":45.5},`, najviseSidara)+
			`{"rkm":1,"lon":18.1,"lat":45.5}]`), "Najviše", lažniTok{w: ravna}},
	} {
		_, err := alat(c.tok, pr).Izvedi(ctx, admin, []byte(c.ulaz))
		if c.poruka == "" {
			if err != nil {
				t.Errorf("%s: %v", c.ime, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.poruka) {
			t.Errorf("%s: %v", c.ime, err)
		}
	}

	// upis koji servis odbije, i prijedlog koji nije prijedlog toka
	p, err := alat(lažniTok{w: ravna}, pr).Izvedi(ctx, admin, []byte(ulazRavne(crtaRavne, "")))
	if err != nil {
		t.Fatal(err)
	}
	potvrda := fmt.Sprintf(`{"proposal":%q,"confirm":true}`, p.(*PrijedlogTokaJa).Proposal)
	if _, err := alat(lažniTok{w: ravna, errUpisa: pukne}, pr).Izvedi(ctx, admin, []byte(potvrda)); err == nil ||
		!strings.Contains(err.Error(), "nije upisan") {
		t.Errorf("servis odbija: %v", err)
	}
	tuđi, _ := pr.Spremi(admin, "set_watercourse_line", "nešto drugo")
	if _, err := alat(lažniTok{w: ravna}, pr).Izvedi(ctx, admin, []byte(fmt.Sprintf(`{"proposal":%q,"confirm":true}`, tuđi))); err == nil ||
		!strings.Contains(err.Error(), "nije prijedlog toka") {
		t.Errorf("tuđi prijedlog: %v", err)
	}
	p, err = alat(lažniTok{w: ravna}, pr).Izvedi(ctx, admin, []byte(ulazRavne(crtaRavne, "")))
	if err != nil {
		t.Fatal(err)
	}
	potvrda = fmt.Sprintf(`{"proposal":%q,"confirm":true}`, p.(*PrijedlogTokaJa).Proposal)
	if _, err := alat(lažniTok{errVode: pukne}, pr).Izvedi(ctx, admin, []byte(potvrda)); err == nil {
		t.Error("voda se ne čita pri potvrdi")
	}
}

// Tok od dvije crte: sidra se slažu po crti na kojoj stoje
func TestSetWatercourseLineViseCrta(t *testing.T) {
	tok, err := sazetakToka([]byte(`{"features":[{"geometry":{"type":"MultiLineString","coordinates":` +
		`[[[18.10,45.50],[18.20,45.52]],[[18.40,45.60],[18.50,45.62]]]}},` +
		`{"geometry":{"type":"Point","coordinates":[18.1,45.5]},"properties":{"tip":"rkm","rkm":"nije broj"}}]}`))
	if err != nil || tok.Lines != 2 || tok.Points != 4 || tok.Anchors != 1 || tok.RkmRange != nil {
		t.Fatalf("dvije crte %+v %v", tok, err)
	}
	u, err := provjeriSidra(tok, []SidroJa{{5, 18.50, 45.62}, {1, 18.10, 45.50}, {6, 18.40, 45.60}, {2, 18.20, 45.52}})
	if err != nil || len(u) != 0 {
		t.Errorf("sidra na dvije crte: %v %v", u, err)
	}
	if _, err := provjeriSidra(SazetakTokaJa{Lines: 1, izvor: [][]tocka2{{{18.1, 45.5}}}}, []SidroJa{{1, 18.1, 45.5}}); err == nil {
		t.Error("crta bez dvije točke")
	}
	if _, err := sazetakToka([]byte(`{"features":[{"geometry":{"type":"LineString","coordinates":"x"}}]}`)); err == nil {
		t.Error("loše koordinate")
	}
	if _, err := sSidrima("{", []SidroJa{{1, 18.1, 45.5}}); err == nil {
		t.Error("loša zbirka")
	}
	if g, err := tekstGeoJSONa([]byte(`"{\"type\":\"LineString\"}"`)); err != nil || !strings.HasPrefix(g, `{"type"`) {
		t.Errorf("geojson kao tekst: %q %v", g, err)
	}
}
