package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"gocop/internal/models"
	"gocop/internal/razmjenarijecima"
)

// Upozorenja ploče razmjena daje kao podatak, a rečenice u odgovoru
// /api/sync/status (alerts) upisuje goCOP. Računalo izvan mreže ima jedno.
func TestStanjeRazmjeneNosiRecenicePloce(t *testing.T) {
	s, _ := cvorIBazaZaWeb(t, "cop-osijek")
	st, err := s.Status(context.Background(), false)
	if err != nil || len(st.Upozorenja) == 0 || st.Alerts != nil {
		t.Fatalf("stanje iz razmjene: %+v %v", st, err)
	}
	ocekivano := razmjenarijecima.Ploca(st.Upozorenja)
	if !slices.Equal(ocekivano, []string{"Ovaj čvor nije ni u jednoj mreži: nema razmjene ni s kim. Upari ga s uredom ili osnuj mrežu."}) {
		t.Errorf("rečenice ploče: %q", ocekivano)
	}

	h := NewSyncHandler(s, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/sync/status", nil)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	w := httptest.NewRecorder()
	h.HandleStatus(w, r)
	var odg struct {
		Alerts []string `json:"alerts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &odg); err != nil || w.Code != http.StatusOK {
		t.Fatalf("odgovor: %d %s", w.Code, w.Body)
	}
	if !slices.Equal(odg.Alerts, ocekivano) {
		t.Errorf("alerts u odgovoru:\n%q\nočekivano:\n%q", odg.Alerts, ocekivano)
	}
}
