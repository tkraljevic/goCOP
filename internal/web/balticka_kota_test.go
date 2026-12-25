package web

import (
	"gocop/internal/models"
	"strings"
	"testing"
)

func TestBaltickaKotaObrazacIHistorijat(t *testing.T) {
	f := stationForm{ZeroDatum: "86,055", ZeroDatumBaltic: "85,380", ZeroDatumBalticSystem: "mBf", ZeroDatumBalticSource: "vizugy.hu"}
	s := models.Station{}
	f.primijeni(&s)
	if s.ZeroDatumBaltic == nil || *s.ZeroDatumBaltic != 85.380 || s.ZeroDatum == nil || *s.ZeroDatum != 86.055 {
		t.Fatal("obrazac miješa sustave")
	}
	(stationForm{Obrazac: obrazacHistorijat}).primijeni(&s)
	if s.ZeroDatumBaltic == nil || *s.ZeroDatumBaltic != 85.380 {
		t.Fatal("historijat briše baltičku kotu")
	}
	html := iscrtaj(t, "station_form.html", StationPageData{CurrentUser: &models.User{FullName: "Test"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Station: s, IsEdit: true})
	for _, value := range []string{`name="zero_datum_baltic"`, `value="85,380"`, `value="mBf"`, `value="vizugy.hu"`} {
		if !strings.Contains(html, value) {
			t.Errorf("nedostaje %s", value)
		}
	}
}

// Na obrascu letve natpis uz kotu nule mora prikazati stvarni visinski sustav
// letve kad nije Trst (a za prazan ili TRST i dalje „Trst”).
func TestObrazacLetvePrikazujeStvarniVisinskiSustav(t *testing.T) {
	crtaj := func(st models.Station) string {
		t.Helper()
		return iscrtaj(t, "station_form.html", StationPageData{
			CurrentUser: &models.User{FullName: "Pero Perić"},
			Permissions: &models.UserPermissions{IsGlobalAdmin: true},
			Station:     st,
			IsEdit:      true,
		})
	}

	// Zadani i TRST -> „Trst” i „HVRS71”
	for _, sys := range []string{"", models.ZeroDatumSystemOld} {
		html := crtaj(models.Station{Name: "Proba", ZeroDatumSystem: sys})
		if !strings.Contains(html, `for="zero_datum">Kota „0“ — Trst (m)</label>`) {
			t.Errorf("sustav %q mora pisati Trst", sys)
		}
		if !strings.Contains(html, `for="zero_datum_new">Kota „0“ — HVRS71 (m)</label>`) {
			t.Errorf("sustav %q mora pisati HVRS71", sys)
		}
	}

	// Druga oznaka sustava -> prikazuje se stvarna oznaka letve
	html := crtaj(models.Station{Name: "Proba", ZeroDatumSystem: "Jadran", ZeroDatumNewSystem: "EVRF"})
	if !strings.Contains(html, `for="zero_datum">Kota „0“ — Jadran (m)</label>`) ||
		strings.Contains(html, `for="zero_datum">Kota „0“ — Trst (m)</label>`) {
		t.Error("natpis uz staru kotu ne prikazuje stvarni sustav Jadran")
	}
	if !strings.Contains(html, `for="zero_datum_new">Kota „0“ — EVRF (m)</label>`) {
		t.Error("natpis uz novu kotu ne prikazuje stvarni sustav EVRF")
	}
}
