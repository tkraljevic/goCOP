package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"

	"github.com/google/uuid"
)

// Kad se krajnosti ne daju provjeriti, kartica letve to kaže, i bez
// zabilježenih ekstrema i uz njih.
func TestKarticaKrajnostiNeProvjerene(t *testing.T) {
	najvisi := 640
	for _, ekstremi := range [][]models.StationExtreme{nil, {{Kind: models.ExtremeMax, LevelCm: &najvisi, OnDate: "2014"}}} {
		html := iscrtaj(t, "station_detail.html", StationPageData{
			CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
			Station:               models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo", Extremes: ekstremi},
			KrajnostiIzostavljeno: KrajnostiNeProvjerene, LetvaStranica: "kartica"})
		if !strings.Contains(html, KrajnostiNeProvjerene) {
			t.Errorf("ekstremi %v: na kartici nema rečenice da se krajnosti ne daju provjeriti", ekstremi != nil)
		}
		// bez krajnosti iz podataka nema „ovo” na što bi se rečenica odnosila
		if strings.Contains(html, "Zabilježeni ekstremi nisu upisani") {
			t.Errorf("ekstremi %v: bez krajnosti iz podataka piše da je ovo najveće što program ima", ekstremi != nil)
		}
	}
	// s krajnostima iz podataka, a bez zabilježenih ekstrema, rečenica stoji
	html := iscrtaj(t, "station_detail.html", StationPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
		Station:         models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo"},
		KrajnostiIzNiza: []models.KrajnostIzNiza{{Kind: models.ExtremeMax, LevelCm: 640, OnDate: "2014", Odakle: "arhiva"}}, LetvaStranica: "kartica"})
	if !strings.Contains(html, "Zabilježeni ekstremi nisu upisani") {
		t.Error("uz krajnosti iz podataka i bez zabilježenih ekstrema nema rečenice da ekstremi nisu upisani")
	}
}

// Povijest za get_history nosi istu rečenicu kao kartica letve kad se
// sito ne da pročitati.
func TestPovijestKrajnostiNeProvjerene(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, mirno(120))
	rs := r.h.readings
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return pokvarenoSito{} }))
	s := &Server{stationsH: &StationsHandler{readingService: rs}}
	p, err := s.PovijestPomocnika().Povijest(ctx, r.postaje["srednja"], pomocnik.UpitPovijesti{})
	if err != nil || p.Krajnosti != nil || p.KrajnostiNapomena != KrajnostiNeProvjerene {
		t.Errorf("povijest: krajnosti %+v, napomena %q, greška %v", p.Krajnosti, p.KrajnostiNapomena, err)
	}
}
