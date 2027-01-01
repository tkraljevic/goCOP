package web

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/razmjenarijecima"
	webassets "gocop/web"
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

// Kad se članstva u bazi ne daju pročitati, /api/sync/status i stranica Stanje
// razmjene ne pišu da računalo nije član mreže, nego da se članstvo nije dalo
// pročitati.
func TestStanjeRazmjeneKadSeClanstvaNeCitaju(t *testing.T) {
	s, baza := cvorIBazaZaWeb(t, "cop-osijek")
	if err := s.CreateNetwork(context.Background(), "Hrvatske vode"); err != nil {
		t.Fatal(err)
	}
	kljuc, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SavePeer(context.Background(), peers.Peer{NodeID: "ured-vukovar", Name: "Ured Vukovar", PublicKey: razmjena.PublicKeyString(kljuc), Addresses: []string{"ured.example:4710"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`DROP TABLE memberships`); err != nil {
		t.Fatal(err)
	}

	h := NewSyncHandler(s, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/sync/status", nil)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	w := httptest.NewRecorder()
	h.HandleStatus(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("odgovor: %d %s", w.Code, w.Body)
	}
	var odg struct {
		Alerts []string `json:"alerts"`
		Peers  []struct {
			NodeID            string `json:"node_id"`
			Member            bool   `json:"member"`
			MemberProblem     string `json:"member_problem"`
			ClanstvoNepoznato bool   `json:"clanstvo_nepoznato"`
		} `json:"peers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &odg); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(odg.Alerts, "Članstva se trenutačno ne daju pročitati, pa se ne zna koja su računala članovi mreže.") {
		t.Errorf("nedostaje upozorenje o nečitljivim članstvima: %q", odg.Alerts)
	}
	for _, a := range odg.Alerts {
		if strings.Contains(a, "nema potvrde članstva") || strings.Contains(a, "nije dopuštena") {
			t.Errorf("lažno upozorenje da računalo nije član: %q", a)
		}
	}
	if len(odg.Peers) != 1 || odg.Peers[0].Member || !odg.Peers[0].ClanstvoNepoznato || odg.Peers[0].MemberProblem != "članstvo se nije dalo pročitati" {
		t.Errorf("računalo u odgovoru: %+v", odg.Peers)
	}

	// provjeri prikaz stupca Član u skripti predloška sinkronizacija.html
	b, err := fs.ReadFile(webassets.Files, "templates/sinkronizacija.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "const esc =")
	j := strings.Index(src, "function mb(")
	if i < 0 || j <= i {
		t.Fatal("sinkronizacija.html nema očekivane funkcije za stupac Član")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	skripta := src[i:j] + `
const nepoznato = clanStupac({member: false, clanstvo_nepoznato: true, member_problem: "članstvo se nije dalo pročitati"});
if (!nepoznato.includes(">nepoznato<") || !nepoznato.includes("članstvo se nije dalo pročitati") || nepoznato.includes(">nije<")) {
  console.error("nepoznato:", nepoznato); process.exit(1);
}
const nije = clanStupac({member: false, member_problem: "nema potvrde članstva"});
if (!nije.includes(">nije<") || !nije.includes("nema potvrde članstva")) {
  console.error("nije:", nije); process.exit(1);
}
const jest = clanStupac({member: true});
if (!jest.includes(">član<")) {
  console.error("član:", jest); process.exit(1);
}
`
	put := filepath.Join(t.TempDir(), "clan_stupac_proba.js")
	if err := os.WriteFile(put, []byte(skripta), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, put).CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
