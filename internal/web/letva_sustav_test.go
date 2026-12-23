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
