package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Na računalu bez računa za telemetriju sklopka je zaključana i preglednik je
// ne šalje. Spremanje letve ondje ne smije ugasiti čitanje s telemetrije: to
// bi razmjenom stiglo i računalu koje letvu čita.
func TestLetvaBezRacunaTelemetrijeCuvaTelemetriju(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	korisnik := &models.User{ID: uuid.New(), FullName: "Ana Anić"}
	spremi := func(dodatno url.Values) models.Station {
		t.Helper()
		v := url.Values{"id": {l.letva.ID.String()}, "obrazac": {"kartica"}, "name": {"Primjerovo"}, "notes": {"nova napomena"}}
		for k, x := range dodatno {
			v[k] = x
		}
		r := httptest.NewRequest(http.MethodPost, "/api/stations/update", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.HandleUpdateStationAPI(w, zahtjevSKorisnikom(r, korisnik, admin))
		if loc := mustUnescape(w.Header().Get("Location")); w.Code != http.StatusSeeOther || !strings.Contains(loc, "success=") {
			t.Fatalf("spremanje letve: %d %s", w.Code, loc)
		}
		st, err := l.stations.GetStation(t.Context(), l.letva.ID)
		if err != nil || st == nil || st.Notes != "nova napomena" {
			t.Fatalf("letva poslije spremanja: %+v, %v", st, err)
		}
		return *st
	}

	sPoveznicom := url.Values{"telemetrija_uvoz": {"1"}, "telemetrija_site": {"https://hdv.voda.hr/#/site/AbCdEf0123456789/latest"}}
	if st := spremi(sPoveznicom); !st.TelemetrijaUvoz || st.TelemetrijaSite != "AbCdEf0123456789" {
		t.Fatalf("telemetrija nije uključena: %v %q", st.TelemetrijaUvoz, st.TelemetrijaSite)
	}
	if st := spremi(nil); !st.TelemetrijaUvoz || st.TelemetrijaSite != "AbCdEf0123456789" {
		t.Errorf("zaključana sklopka ugasila je telemetriju: %v %q", st.TelemetrijaUvoz, st.TelemetrijaSite)
	}
	// Gdje je sklopka ponuđena, uz nju ide i polje poveznice: neoznačena gasi.
	if st := spremi(url.Values{"telemetrija_site": {"https://hdv.voda.hr/#/site/AbCdEf0123456789/latest"}}); st.TelemetrijaUvoz || st.TelemetrijaSite != "AbCdEf0123456789" {
		t.Errorf("ugašena sklopka: %v %q", st.TelemetrijaUvoz, st.TelemetrijaSite)
	}
}
