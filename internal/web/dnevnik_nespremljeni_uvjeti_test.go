package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Svaki gumb na listu je zaseban obrazac. Stranica zato učita skriptu koja
// uvjete sprema u pozadini i pita prije nego što drugi obrazac odbaci
// nespremljeno. „Potvrdi list” pita i bez skripte; skripta to pitanje
// makne i spoji ga s upozorenjem, da se ne pita dvaput.
func TestListUcitavaSkriptuZaNespremljeno(t *testing.T) {
	p := novaListProba(t)
	w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stranica lista: %d", w.Code)
	}
	b := w.Body.String()
	skripta := regexp.MustCompile(`<script src="[^"]*js/dnevnik-list\.js[^"]*"[^>]*>`).FindString(b)
	if !strings.Contains(skripta, `data-dnevnik="`+p.j.ID+`"`) {
		t.Errorf("stranica lista ne učitava dnevnik-list.js s dnevnikom: %q", skripta)
	}
	potvrdi := regexp.MustCompile(`<form[^>]*class="lista-potvrdi"[^>]*>`).FindString(b)
	if !strings.Contains(potvrdi, `data-potvrda="Potvrditi list 1 za izvođača?"`) || !strings.Contains(potvrdi, `onsubmit="return confirm(this.dataset.potvrda)"`) {
		t.Errorf("potvrda lista mora pitati i bez skripte: %s", potvrdi)
	}
	for _, klasa := range []string{"lista-uvjeti", "lista-novi-upis"} {
		if !regexp.MustCompile(`<form[^>]*class="[^"]*\b` + klasa + `\b`).MatchString(b) {
			t.Errorf("stranica nema obrazac %s koji skripta traži", klasa)
		}
	}
}

// Ponašanje skripte lista u Nodeu, s najmanjim lažnim DOM-om
// (testdata/dnevnik_list_proba.js): spremanje uvjeta u pozadini i njegovi
// neuspjesi, „Upiši” uz nespremljene uvjete, pitanja ostalih gumba,
// prijelom retka, zauzeti gumbi, rok odgovora i fokus. Bez Nodea test se
// lokalno preskače, a u CI-u pada, kao trebaRscript.
func TestSkriptaListaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatal("u CI-u nema Nodea, a proba skripte lista ga treba")
		}
		t.Skip("node nije dostupan; skripta lista se ne izvodi")
	}
	skripta, err := fs.ReadFile(webassets.Files, "static/js/dnevnik-list.js")
	if err != nil {
		t.Fatal(err)
	}
	proba, err := os.ReadFile("testdata/dnevnik_list_proba.js")
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "list.js")
	kod := string(proba) + "\nfunction SKRIPTA() {\n" + string(skripta) + "\n}\n"
	if err := os.WriteFile(put, []byte(kod), 0o644); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	var ishod struct {
		Slucajeva int      `json:"slucajeva"`
		Greske    []string `json:"greske"`
	}
	if err := json.Unmarshal(izlaz, &ishod); err != nil {
		t.Fatalf("izlaz probe: %v\n%s", err, izlaz)
	}
	if ishod.Slucajeva < 30 {
		t.Errorf("proba je prošla samo %d slučajeva", ishod.Slucajeva)
	}
	for _, g := range ishod.Greske {
		t.Error(g)
	}
}
