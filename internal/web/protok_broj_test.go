package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Brojevi i letve u ovoj provjeri su izmišljeni.

// Protok se na stranicama piše kao u alatima: mali vodotok ne pada na 0,
// srednji ima jednu decimalu, a velika rijeka cijeli broj.
func TestBrojProtoka(t *testing.T) {
	for q, zelim := range map[float64]string{0.08: "0,08", 4.3: "4,3", 9.96: "10", 1234.5: "1.235", 0: "0"} {
		if g := brojProtoka(q); g != zelim {
			t.Errorf("%v: %q, želim %q", q, g, zelim)
		}
	}
	st := &models.Station{ID: uuid.New(), Name: "Mali Potok", Code: "mali-potok"}
	for q, zelim := range map[float64]string{0.08: "0,08", 4.3: "4,3"} {
		vodostaj := 12
		html := iscrtaj(t, "reading_history.html", ReadingHistoryData{
			CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
			Station: st, GaugeName: st.Name, Latest: &models.Reading{StationID: st.ID.String(),
				MeasuredAt: time.Now(), LevelCm: &vodostaj, FlowM3s: &q}})
		if !strings.Contains(html, "<span>Protok</span><strong>"+zelim+" m³/s</strong>") {
			t.Errorf("pločica letve nema %s m³/s", zelim)
		}
	}
}

// Predložak dobiva protok iz broja ili pokazivača; bez protoka je prazno.
// Brojke su izmišljene.
func TestProtokUPredlosku(t *testing.T) {
	q := 4.3
	var nema *float64
	for _, c := range []struct {
		v    any
		zeli string
	}{{1234.5, "1.235"}, {&q, "4,3"}, {nema, ""}, {"x", ""}} {
		if got := protokUPredlosku(c.v); got != c.zeli {
			t.Errorf("%v: %q, želim %q", c.v, got, c.zeli)
		}
	}
}
