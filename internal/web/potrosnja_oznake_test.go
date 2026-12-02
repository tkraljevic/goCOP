package web

import (
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"testing"

	"gocop/internal/potrosnja"
)

// Web zahtjev u snimci potrošnje nosi uzorak rute, ne stvarnu adresu: u
// adresi su brojevi letava i dokumenata, a snimka se može poslati drugome.
func TestWebZahtjevNosiUzorakRute(t *testing.T) {
	s := &Server{mux: http.NewServeMux()}
	var posao, ruta string
	s.mux.HandleFunc("GET /stations/{id}", func(w http.ResponseWriter, r *http.Request) {
		posao, _ = pprof.Label(r.Context(), potrosnja.KljucPosla)
		ruta, _ = pprof.Label(r.Context(), potrosnja.KljucRute)
	})
	s.mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		ruta, _ = pprof.Label(r.Context(), potrosnja.KljucRute)
	})
	h := s.rokovi(s.mux)

	prije, _ := potrosnja.Posao(potrosnja.PosaoWeb)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/stations/42?od=2026-12-01", nil))
	if posao != potrosnja.PosaoWeb || ruta != "GET /stations/{id}" {
		t.Fatalf("posao %q, ruta %q", posao, ruta)
	}
	poslije, _ := potrosnja.Posao(potrosnja.PosaoWeb)
	if poslije.Pokretanja != prije.Pokretanja+1 {
		t.Fatalf("web zahtjev nije zabilježen: prije %d, poslije %d", prije.Pokretanja, poslije.Pokretanja)
	}

	// tok događaja traje satima: oznaka da, trajanje ne
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/events", nil))
	if ruta != "GET /api/events" {
		t.Fatalf("tok događaja ima rutu %q", ruta)
	}
	if s, _ := potrosnja.Posao(potrosnja.PosaoWeb); s.Pokretanja != poslije.Pokretanja {
		t.Fatalf("tok događaja je ušao u trajanje weba: %+v", s)
	}
}

func TestNepoznataRutaNemaAdreseUOznaci(t *testing.T) {
	if got := oznakaRute(""); got != "bez rute" {
		t.Fatalf("oznaka %q", got)
	}
}
