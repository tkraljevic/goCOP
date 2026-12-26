package web

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/service"
	webassets "gocop/web"
)

// Preglednik bez https-a dopušta šest veza prema istom računalu. Svaka
// otvorena kartica držala je jednu, pa se sedma nije učitala.
func TestVezuZaDogadajeDrziSamoKarticaKojaSeGleda(t *testing.T) {
	b, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	_, js, ima := strings.Cut(string(b), "const VEZA_U_POZADINI_MS")
	js, _, kraj := strings.Cut(js, "\n// Je li čovjek nešto upisao")
	if !ima || !kraj {
		t.Fatal("u app.js nema initSSE")
	}
	for _, vrsta := range service.OsvjezavaStranicu {
		if !strings.Contains(js, `["`+vrsta+`", "`) {
			t.Errorf("stranica ne sluša %s, a program ga broji", vrsta)
		}
	}
	if n := strings.Count(js, `      ["`); n != len(service.OsvjezavaStranicu) {
		t.Errorf("stranica sluša %d vrsta, a program ih broji %d", n, len(service.OsvjezavaStranicu))
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	proba, err := os.ReadFile("testdata/dogadaji_proba.js")
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "proba.js")
	if err := os.WriteFile(put, []byte(string(proba)+"\nfunction SKRIPTA() {\nconst VEZA_U_POZADINI_MS"+js+"\ninitSSE();\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}

// Prva poruka toka nosi broj dosadašnjih promjena, a promjena novi broj.
// Događaji koji stranicu ne osvježavaju ne broje se.
func TestTokKazeKolikoJeBiloPromjena(t *testing.T) {
	broker := service.NewSSEBroker()
	broker.Broadcast("users_updated", "Upisan je novi djelatnik", nil)
	broker.Broadcast("section_updated", "Ažurirana dionica", nil)
	broker.Broadcast("duty_added", "Dodijeljeno novo zaduženje", nil)

	ctx, prekini := context.WithCancel(context.Background())
	prekini()
	w := httptest.NewRecorder()
	NewSSEHandler(broker).ServeSSE(w, httptest.NewRequest(http.MethodGet, "/api/events", nil).WithContext(ctx))
	var prva service.StanjeDogadaja
	red, ima := strings.CutPrefix(strings.TrimSpace(w.Body.String()), "event: connected\ndata: ")
	if err := json.Unmarshal([]byte(red), &prva); !ima || err != nil || prva.Broj != 2 || prva.Pokretanje == "" {
		t.Errorf("prva poruka: %q", w.Body.String())
	}

	kanal := broker.Subscribe()
	defer broker.Unsubscribe(kanal)
	broker.Broadcast("user_deleted", "Obrisan je profil djelatnika", nil)
	if p := <-kanal; !strings.Contains(p, `"broj":3`) {
		t.Errorf("promjena: %q", p)
	}
}
