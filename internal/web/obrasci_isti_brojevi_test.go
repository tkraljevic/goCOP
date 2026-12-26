package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Obrazac vode, objekta, dionice, dnevnika, općine i očitanja otvoren pa spremljen
// bez izmjene vraća iste brojeve: duljina 12,345 km ne smije postati 12,3, ni mali
// protok 0.
func TestObrasciRegistraVracajuIsteBrojeve(t *testing.T) {
	b := func(v float64) *float64 { return &v }
	osoba, admin := &models.User{FullName: "Ivo Ivić"}, &models.UserPermissions{IsGlobalAdmin: true}
	voda := models.Watercourse{Code: "potok-proba", Name: "Proba", OfficialName: "potok Proba", LengthKm: b(12.345), BasinKm2: b(1596.47), AvgFlowM3S: b(0.0625)}
	objekt := &models.Structure{ID: uuid.New(), Code: "ustava-proba", Name: "Ustava Proba", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1, ZeroDatum: b(81.2505), Latitude: b(45.5512345), Longitude: b(18.6912345)}
	dionica := models.Section{Code: "P.1.1", AreaID: 1, SectorID: "P", LengthKm: b(9.1234), EmbankmentKm: b(8.0625)}
	dnevnik := &models.Journal{ID: "d1", Kind: models.JournalKindMaintenanceA02, Title: "Proba", Latitude: b(45.5512345), Longitude: b(18.6912345)}
	ocitanje := &models.Reading{ID: uuid.New(), MeasuredAt: time.Now(), FlowM3s: b(0.034), TempC: b(12.35), RainMm: b(12.46)}
	opcina := models.Municipality{ID: 302, CountyID: 14, Name: "Primjerovo", Type: "OPCINA", AreaSqKm: 61.74}

	for _, c := range []struct {
		predlozak, akcija string
		stranica          any
		procitaj          func(r *http.Request) ([]*float64, error)
		zeli              []*float64
	}{
		{"watercourse_form.html", "/api/watercourses/update", WatercoursePageData{CurrentUser: osoba, Permissions: admin, Water: voda, IsEdit: true},
			func(r *http.Request) ([]*float64, error) {
				f, err := decodeWatercourseForm(r)
				v := f.toWatercourse()
				return []*float64{v.LengthKm, v.BasinKm2, v.AvgFlowM3S}, err
			}, []*float64{voda.LengthKm, voda.BasinKm2, voda.AvgFlowM3S}},
		{"structure_form.html", "/structures/update", StructurePageData{CurrentUser: osoba, Permissions: admin, Structure: objekt, IsEdit: true, Kinds: models.StructureKinds},
			func(r *http.Request) ([]*float64, error) {
				o := structureFromForm(r)
				return []*float64{o.ZeroDatum, o.Latitude, o.Longitude}, nil
			}, []*float64{objekt.ZeroDatum, objekt.Latitude, objekt.Longitude}},
		{"section_form.html", "/sections/update", SectionPageData{CurrentUser: osoba, Permissions: admin, Section: dionica, IsEdit: true},
			func(r *http.Request) ([]*float64, error) {
				d, err := sectionFromForm(r)
				if err != nil {
					return nil, err
				}
				return []*float64{d.LengthKm, d.EmbankmentKm}, nil
			}, []*float64{dionica.LengthKm, dionica.EmbankmentKm}},
		{"dnevnik_form.html", "/dnevnici/d1", JournalPageData{CurrentUser: osoba, Permissions: admin, Journal: dnevnik, IsEdit: true},
			func(r *http.Request) ([]*float64, error) {
				j := journalFromForm(r)
				return []*float64{j.Latitude, j.Longitude}, nil
			}, []*float64{dnevnik.Latitude, dnevnik.Longitude}},
		{"municipality_form.html", "/territories/municipality/update", TerritoryPageData{CurrentUser: osoba, Permissions: admin, Municipality: opcina, IsEdit: true},
			func(r *http.Request) ([]*float64, error) { return []*float64{b(atof(r.FormValue("area_sqkm")))}, nil }, []*float64{&opcina.AreaSqKm}},
		{"reading_form.html", "/readings/update", ReadingFormData{CurrentUser: osoba, Permissions: admin, Reading: ocitanje, Station: &models.Station{Name: "Primjerovo"}, GaugeName: "Primjerovo", IsEdit: true},
			func(r *http.Request) ([]*float64, error) {
				return []*float64{parseOptionalFloat(r.FormValue("flow_m3s")), parseOptionalFloat(r.FormValue("temp_c")), parseOptionalFloat(r.FormValue("oborina_mm"))}, nil
			}, []*float64{ocitanje.FlowM3s, ocitanje.TempC, ocitanje.RainMm}},
	} {
		polja := poljaObrasca(t, iscrtaj(t, c.predlozak, c.stranica), c.akcija)
		r := httptest.NewRequest(http.MethodPost, c.akcija, strings.NewReader(polja.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		dobio, err := c.procitaj(r)
		if err != nil {
			t.Errorf("%s: %v", c.predlozak, err)
			continue
		}
		for i, zeli := range c.zeli {
			if dobio[i] == nil || *dobio[i] != *zeli {
				t.Errorf("%s: upisano %s, vraćeno %q", c.predlozak, unosD(zeli, -1), unosD(dobio[i], -1))
			}
		}
	}
}
