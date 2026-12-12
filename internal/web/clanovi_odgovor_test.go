package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
)

// poljaClana su sva polja člana u odgovoru /api/network/members, ista kao
// prije nego što je razlog (problem) počeo pisati goCOP
var poljaClana = []string{"network", "deviceId", "deviceKey", "issuedBy", "issuedAt", "expiresAt", "signature", "primatelj",
	"valid", "problem", "is_self", "ovlast_za_primanje", "ovlast_drugom_kljucu", "rok", "bez_clanstva"}

// poljaOvlasti su polja ovlasti za primanje uz člana
var poljaOvlasti = []string{"network", "deviceId", "deviceKey", "issuedBy", "issuedAt", "expiresAt", "signature", "valid", "problem"}

// Odgovor /api/network/members ima ista polja kao prije. Razlog zašto
// članstvo ili ovlast ne vrijedi (problem) piše goCOP, a podaci iz kojih
// ga piše ne idu u odgovor. Poredak ključeva smije biti drukčiji, imena i
// sadržaj ne.
func TestPopisClanovaNosiIstaPolja(t *testing.T) {
	ured := primateljNaDaljinu(t)
	w := httptest.NewRecorder()
	(&SettingsHandler{peers: ured}).HandleMembers(w, httptest.NewRequest(http.MethodGet, "/api/network/members", nil))
	var odgovor struct {
		Success bool                         `json:"success"`
		Network map[string]any               `json:"network"`
		Members []map[string]json.RawMessage `json:"members"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &odgovor); err != nil || !odgovor.Success || odgovor.Network == nil || len(odgovor.Members) != 1 {
		t.Fatalf("odgovor %d: %s (%v)", w.Code, w.Body, err)
	}
	samaPolja(t, "važeći član", odgovor.Members[0], poljaClana)
	if _, ima := odgovor.Members[0]["problem"]; ima || string(odgovor.Members[0]["valid"]) != "true" {
		t.Errorf("važeće članstvo: %s", w.Body)
	}

	// član čije članstvo i ovlast ne vrijede, kroz isto pisanje i JSON
	do := time.Date(2026, 11, 1, 12, 0, 0, 0, models.Zagreb)
	clanovi := []peers.Member{{
		Nevazenje:        peers.Nevazenje{ZastoNevazi: peers.NevaziIsteklo, Do: do},
		OvlastZaPrimanje: &peers.Primatelj{Nevazenje: peers.Nevazenje{ZastoNevazi: peers.NevaziOvlastIstekla, Do: do}},
	}}
	razmjenarijecima.Clanovi(clanovi)
	b, err := json.Marshal(clanovi[0])
	if err != nil {
		t.Fatal(err)
	}
	var clan map[string]json.RawMessage
	var ovlast map[string]json.RawMessage
	if err := json.Unmarshal(b, &clan); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(clan["ovlast_za_primanje"], &ovlast); err != nil {
		t.Fatal(err)
	}
	samaPolja(t, "nevažeći član", clan, poljaClana)
	samaPolja(t, "istekla ovlast", ovlast, poljaOvlasti)
	if string(clan["problem"]) != `"članstvo je isteklo 1. 11. 2026. i pričuva je prošla; računalo treba ponovno primiti u mrežu"` ||
		string(ovlast["problem"]) != `"ovlast je istekla 1. 11. 2026."` {
		t.Errorf("razlozi: %s", b)
	}
}

// samaPolja javlja polje koje nije na popisu
func samaPolja(t *testing.T, sto string, m map[string]json.RawMessage, popis []string) {
	t.Helper()
	for k := range m {
		if !slices.Contains(popis, k) {
			t.Errorf("%s: polje %q nije u odgovoru prije", sto, k)
		}
	}
}
