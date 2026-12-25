package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Nova letva s nepoznatom oznakom sustava ne ulazi u registar, a poznata se
// sprema velikim slovima.
func TestNovaLetvaPrimaSamoPoznatSustav(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	upisi := func(naziv, sustav string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.HandleCreateStationAPI(w, jsonZahtjev(t, "/api/stations/create", map[string]string{
			"name": naziv, "section_code": "P.1.1", "zero_datum_system": sustav,
		}, sDioniceLetve()))
		return w
	}

	if w := upisi("Primjerovo donje", oznakeUNazivu); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "visinski sustav") {
		t.Errorf("nepoznata oznaka: %d %s", w.Code, w.Body.String())
	}
	if st, err := l.stationRepo.GetStationByCode(t.Context(), "primjerovo-donje"); err != nil || st != nil {
		t.Errorf("odbijena letva je u registru: %+v, %v", st, err)
	}
	if w := upisi("Primjerovo gornje", "Trst"); w.Code != http.StatusOK {
		t.Fatalf("poznata oznaka: %d %s", w.Code, w.Body.String())
	}
	st, err := l.stationRepo.GetStationByCode(t.Context(), "primjerovo-gornje")
	if err != nil || st == nil || st.ZeroDatumSystem != models.ZeroDatumSystemOld {
		t.Errorf("upisana letva: %+v, %v", st, err)
	}
}

// Letva koja već ima drugu oznaku sustava i dalje se sprema: kartica šalje
// oznaku u skrivenom polju, a historijat i položaj s karte ne diraju je.
// Oznaka ostaje kakva je bila.
func TestLetvaSDrugomOznakomSustavaSeSprema(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	zatecena := l.ucitaj(t)
	zatecena.ZeroDatumSystem = "Jadran"
	if err := l.stationRepo.UpdateStation(t.Context(), zatecena); err != nil {
		t.Fatal(err)
	}
	id := l.letva.ID.String()
	for _, polja := range []map[string]string{
		{"id": id, "name": "Primjerovo", "prep": "150", "zero_datum_system": "Jadran", "zero_datum_new_system": models.ZeroDatumSystemNew},
		{"id": id, "name": "Primjerovo", "prep": "160"},
		{"id": id, "obrazac": obrazacHistorijat},
	} {
		w := httptest.NewRecorder()
		h.HandleUpdateStationAPI(w, jsonZahtjev(t, "/api/stations/update", polja, sDioniceLetve()))
		if w.Code != http.StatusOK {
			t.Errorf("%v: %d %s", polja, w.Code, w.Body.String())
		}
	}
	if err := l.stations.PostaviPolozaj(t.Context(), sDioniceLetve(), l.letva.ID, 45.5, 18.5); err != nil {
		t.Errorf("položaj s karte: %v", err)
	}
	st := l.ucitaj(t)
	if st.ZeroDatumSystem != "Jadran" || st.ZeroDatumNewSystem != models.ZeroDatumSystemNew {
		t.Errorf("oznake su promijenjene: %q %q", st.ZeroDatumSystem, st.ZeroDatumNewSystem)
	}
	if st.Prep.Cm == nil || *st.Prep.Cm != 160 || st.Latitude == nil || *st.Latitude != 45.5 {
		t.Errorf("izmjena nije spremljena: prag %+v, širina %v", st.Prep, st.Latitude)
	}
}

// Historijat kote nule ne prima novu nepoznatu oznaku visinskog sustava, dok
// zatečena druga oznaka u historijatu i dalje prolazi pri spremanju.
func TestHistorijatOdbijaNepoznatSustav(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	id := l.letva.ID.String()

	w := httptest.NewRecorder()
	h.HandleUpdateStationAPI(w, jsonZahtjev(t, "/api/stations/update", map[string]string{
		"id": id, "obrazac": obrazacHistorijat,
		"zero_datum_history": `[{"valid_from":"2001-01-01","datum":"80,5","system":"Jadran"}]`,
	}, sDioniceLetve()))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "visinski sustav") {
		t.Errorf("novi nepoznati sustav u historijatu: %d %s", w.Code, w.Body.String())
	}

	kota := 80.5
	zatecena := l.ucitaj(t)
	zatecena.ZeroDatumHistory = []models.ZeroDatumChange{{ValidFrom: "1995-01-01", Datum: &kota, System: "Jadran"}}
	if err := l.stationRepo.UpdateStation(t.Context(), zatecena); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.HandleUpdateStationAPI(w, jsonZahtjev(t, "/api/stations/update", map[string]string{
		"id": id, "obrazac": obrazacHistorijat,
		"zero_datum_history": `[{"valid_from":"1995-01-01","datum":"80,5","system":"Jadran"},{"valid_from":"2020-01-01","datum":"80,2","system":"hvrs71"}]`,
	}, sDioniceLetve()))
	if w.Code != http.StatusOK {
		t.Fatalf("zatečeni sustav u historijatu: %d %s", w.Code, w.Body.String())
	}
	st := l.ucitaj(t)
	if len(st.ZeroDatumHistory) != 2 || st.ZeroDatumHistory[0].System != "Jadran" || st.ZeroDatumHistory[1].System != models.ZeroDatumSystemNew {
		t.Errorf("spremljeni historijat: %+v", st.ZeroDatumHistory)
	}
}
