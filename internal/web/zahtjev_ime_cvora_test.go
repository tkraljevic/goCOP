package web

// Zahtjev za primanje na daljinu s neispravnim imenom računala dobije 400 i
// isti tekst kao prije, kad je pravilo za ime bilo ugrađeno u razmjenu.
// Pravilo sad zadaje pokretanje (postaviRazmjenu u cmd/gocop), pa ga test
// zadaje isto tako.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/imecvora"
	"gocop/internal/models"
)

func TestZahtjevSNeispravnimImenomIstiOdgovor(t *testing.T) {
	ured := svjeziCvorZaWeb(t, "cop-osijek")
	ured.PostaviPraviloImena(imecvora.Provjeri)
	h := &SettingsHandler{peers: ured}
	zahtjev, kod, err := svjeziCvorZaWeb(t, "Velika Slova").NapraviZahtjev()
	if err != nil {
		t.Fatal(err)
	}
	const ocekivano = "ime računala u zahtjevu: ime računala smije imati mala slova bez kvačica, brojke i crticu (ne na početku ni kraju), npr. pperic-thinkpad\n"
	for ime, rukovatelj := range map[string]http.HandlerFunc{"pročitaj": h.HandleProcitajZahtjev, "primi": h.HandlePrimiZahtjev} {
		b, err := json.Marshal(map[string]any{"zahtjev": string(zahtjev), "kod": kod})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/network/x", strings.NewReader(string(b)))
		r.RemoteAddr, r.Host = "192.168.1.50:40000", adresaCvoraTesta // iz lokalne mreže lozinka računa ne treba
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
		w := httptest.NewRecorder()
		rukovatelj(w, r)
		if w.Code != http.StatusBadRequest || w.Body.String() != ocekivano {
			t.Errorf("%s: %d %q", ime, w.Code, w.Body.String())
		}
	}
}
