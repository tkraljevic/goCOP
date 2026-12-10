package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Nova letva može odmah dobiti vodotok iz registra, u istom upisu: veže se
// na registar i dobiva naziv vode iz njega. Nepoznata šifra ne upisuje
// letvu, a bez odabira ostaje naziv koji je rukovatelj upisao.
func TestNovaLetvaSVodotokomIzRegistra(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	h.watercourseService = l.waters
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	unos := func(polja map[string]string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		polja["section_code"] = "P.1.1"
		h.HandleCreateStationAPI(w, jsonZahtjev(t, "/api/stations/create", polja, admin))
		return w
	}
	nadji := func(naziv string) *models.Station {
		t.Helper()
		letve, err := l.stationRepo.ListStations(context.Background(), "", "", "", false)
		if err != nil {
			t.Fatal(err)
		}
		for i := range letve {
			if letve[i].Name == naziv {
				return &letve[i]
			}
		}
		return nil
	}

	if w := unos(map[string]string{"name": "Gornja", "watercourse": "krivo ime", "watercourse_code": "rijeka-primjerica"}); w.Code != http.StatusOK {
		t.Fatalf("unos s vodotokom iz registra: %d %s", w.Code, w.Body.String())
	}
	if st := nadji("Gornja"); st == nil || st.WatercourseCode != "rijeka-primjerica" || st.Watercourse != "Primjerica" ||
		st.WatercourseSource != models.WatercourseFromOperator {
		t.Errorf("letva nije vezana na registar: %+v", st)
	}

	w := unos(map[string]string{"name": "Srednja", "watercourse_code": "nema-je"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "nema u registru") {
		t.Errorf("unos s nepoznatim vodotokom: %d %s", w.Code, w.Body.String())
	}
	if st := nadji("Srednja"); st != nil {
		t.Errorf("letva s nepoznatim vodotokom je upisana: %+v", st)
	}

	if w := unos(map[string]string{"name": "Donja", "watercourse": "Potok Izvan"}); w.Code != http.StatusOK {
		t.Fatalf("unos bez registra: %d %s", w.Code, w.Body.String())
	}
	if st := nadji("Donja"); st == nil || st.WatercourseCode != "" || st.Watercourse != "Potok Izvan" {
		t.Errorf("upisani naziv vode nije ostao: %+v", st)
	}

	h.watercourseService = nil
	if w := unos(map[string]string{"name": "Bez registra", "watercourse_code": "rijeka-primjerica"}); w.Code != http.StatusBadRequest {
		t.Errorf("unos s vodotokom kad registar nije dostupan: %d %s", w.Code, w.Body.String())
	}
}

// Obrazac nove letve nudi vodotok iz registra u glavnom obrascu, uz prazan
// izbor za vodu koje nema u registru; obrazac izmjene ga i dalje šalje
// zasebnim obrascem.
func TestObrazacNoveLetveNudiRegistar(t *testing.T) {
	html := iscrtaj(t, "station_form.html", StationPageData{
		CurrentUser:   &models.User{FullName: "P"},
		Permissions:   &models.UserPermissions{IsGlobalAdmin: true},
		CanEdit:       true,
		WaterRegistry: []models.Watercourse{{Code: "rijeka-primjerica", OfficialName: "rijeka Primjerica"}},
	})
	glavni := izmedju(html, `id="station-form"`, "</form>")
	for _, want := range []string{
		`<select id="watercourse_code" name="watercourse_code"`,
		`— nije u registru —`,
		`value="rijeka-primjerica"`,
		"Ako vode nema u registru, upiši samo naziv iznad.",
	} {
		if !strings.Contains(glavni, want) {
			t.Errorf("glavni obrazac nove letve nema %q", want)
		}
	}
	if strings.Contains(html, `id="vodotok-obrazac"`) {
		t.Error("nova letva ima zaseban obrazac vodotoka")
	}
}
