package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Mrežu određuje ključ, a naziv je samo natpis. Čarobnjak na računalu koje
// je u mreži pokazuje otisak ključa mreže uz naziv i uz kod, prije potvrde,
// a postavke u kartici Mreža i uz kod uparivanja.
func TestOtisakMrezeUCarobnjakuIPostavkama(t *testing.T) {
	ured := primateljNaDaljinu(t)
	otisak := ured.NetworkInfo().Otisak()
	if !regexp.MustCompile(`^[0-9A-F]{4} [0-9A-F]{4} [0-9A-F]{4}$`).MatchString(otisak) {
		t.Fatalf("otisak mreže %q", otisak)
	}
	uzOtisak := `<span class="mono otisak-mreze">` + otisak + `</span>`

	h := &PairHandler{peers: ured, tmpl: predlozakStranice(t, "uparivanje.html")}
	h.brojiRacun = func() (int, error) { return 2, nil }
	w := httptest.NewRecorder()
	zahtjevSPorijeklom(izravno, func(r *http.Request) {
		o := ovlastUparivanja{korisnik: &models.User{Username: "sef"}}
		h.ShowWizard(w, r.WithContext(context.WithValue(r.Context(), kljucUparivanja{}, o)))
	})
	stranica := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(stranica, "član mreže <b>Hrvatske vode</b>, otisak mreže "+uzOtisak) {
		t.Errorf("uvod čarobnjaka bez otiska: %d", w.Code)
	}
	if !strings.Contains(stranica, `<p class="desc" id="otisak-prije">Otisak mreže `+uzOtisak+`. Na oba računala mora pisati isti otisak; računalo koje tek ulazi u mrežu pokaže ga nakon uparivanja.</p>`) {
		t.Error("uz kod uparivanja nema otiska mreže")
	}

	// običan član ne prima računala, pa ne obećaje da će drugo pokazati otisak
	var clan bytes.Buffer
	if err := predlozakStranice(t, "uparivanje.html").ExecuteTemplate(&clan, "uparivanje.html",
		PairPageData{InNetwork: true, Network: "Hrvatske vode", OtisakMreze: otisak}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clan.String(), `id="otisak-prije">Otisak mreže `+uzOtisak+`. Na oba računala mora pisati isti otisak.</p>`) {
		t.Error("običan član: rečenica uz otisak prije uparivanja")
	}

	// računalo izvan mreže otisak prije potvrde ne zna
	var b bytes.Buffer
	if err := predlozakStranice(t, "uparivanje.html").ExecuteTemplate(&b, "uparivanje.html", PairPageData{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), `id="otisak-prije"`) || strings.Contains(b.String(), `class="mono otisak-mreze"`) {
		t.Error("računalo izvan mreže pokazuje otisak prije uparivanja")
	}

	b.Reset()
	data := SettingsPageData{CurrentUser: adminIvic, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Network: ured.NetworkInfo()}
	if err := predlozakStranice(t, "settings.html").ExecuteTemplate(&b, "settings.html", data); err != nil {
		t.Fatal(err)
	}
	postavke := b.String()
	if !strings.Contains(postavke, `<dt>Otisak mreže</dt><dd>`+uzOtisak) {
		t.Error("kartica Mreža bez otiska mreže")
	}
	if !strings.Contains(postavke, `<p class="desc" id="pair-otisak">Otisak mreže `+uzOtisak) {
		t.Error("uparivanje u postavkama bez otiska mreže uz kod")
	}
}

// Odgovor na potvrdu koda nosi otisak mreže iz ishoda, a ostala polja ostaju
func TestPotvrdaUparivanjaNosiOtisakMreze(t *testing.T) {
	o := novaOkolinaUparivanja(t)
	o.pair.primaClanove = func() bool { return false }
	ishod := peers.PairOutcome{Paired: true, Member: true, OtisakMreze: "8A02 A260 EFDF",
		Message: `Računalo je primljeno u mrežu "Hrvatske vode" (otisak 8A02 A260 EFDF). Provjerite da drugo računalo pokazuje isti otisak. Ako se razlikuje, ne upisujte ništa na ovo računalo i javite administratoru.`}
	o.pair.potvrdi = func(context.Context, bool, bool) (peers.PairOutcome, error) { return ishod, nil }

	h := (&Server{}).klijentSloj(o.pair.Gate(http.HandlerFunc(o.pair.HandleConfirm)))
	r := izravnoSKodom(httptest.NewRequest(http.MethodPost, "/api/uparivanje/confirm", strings.NewReader(`{"approved":true}`)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("potvrda: %d %q", w.Code, w.Body.String())
	}
	want := `{"member":true,"message":"Računalo je primljeno u mrežu \"Hrvatske vode\" (otisak 8A02 A260 EFDF). Provjerite da drugo računalo pokazuje isti otisak. Ako se razlikuje, ne upisujte ništa na ovo računalo i javite administratoru.","otisak_mreze":"8A02 A260 EFDF","paired":true,"success":true}`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("odgovor potvrde:\n%s\nočekivano:\n%s", got, want)
	}

	// bez mreže polje je prazno, a odgovor ima ista polja kao i prije
	var odgovor map[string]any
	if err := json.Unmarshal(mustJSON(t, odgovorPotvrde(peers.PairOutcome{Paired: true})), &odgovor); err != nil {
		t.Fatal(err)
	}
	if odgovor["otisak_mreze"] != "" || odgovor["paired"] != true || odgovor["member"] != false || odgovor["success"] != true || len(odgovor) != 5 {
		t.Errorf("odgovor bez mreže: %v", odgovor)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
