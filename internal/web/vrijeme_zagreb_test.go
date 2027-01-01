package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gocop/internal/peers"
	"gocop/internal/service"
)

// TestUparivanjeIPINPisuVrijemePoNasemSatu provjerava da stranica uparivanja
// i drugi korak prijave PIN-om uvijek pišu naše vrijeme (Europe/Zagreb), bez
// obzira na zonu sata računala i UTC u podacima.
func TestUparivanjeIPINPisuVrijemePoNasemSatu(t *testing.T) {
	staraZona := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = staraZona })

	// 22:30 UTC usred ljeta = 00:30 idućeg dana po našem vremenu (CEST, +02:00)
	trenutak := time.Date(2026, 7, 15, 22, 30, 0, 0, time.UTC)

	t.Run("uparivanje.html piše zadnju razmjenu po našem satu", func(t *testing.T) {
		var b bytes.Buffer
		err := predlozakStranice(t, "uparivanje.html").ExecuteTemplate(&b, "uparivanje.html", PairPageData{
			InNetwork: true,
			Peers:     []peers.Peer{{NodeID: "ured-a", Name: "Ured A", LastSync: &trenutak}},
		})
		if err != nil {
			t.Fatal(err)
		}
		html := b.String()
		if !strings.Contains(html, "zadnja razmjena 16.07.2026 00:30") {
			t.Fatalf("uparivanje.html ne piše naše vrijeme (očekivano 16.07.2026 00:30):\n%s", html)
		}
	})

	t.Run("podaciPIN piše istek po našem satu i kad je sat računala u UTC", func(t *testing.T) {
		h := &AuthHandler{}
		p := h.podaciPIN(&service.StanjePrijave{PINPoslan: true, Istjece: trenutak})
		if p.IstjeceTekst != "00:30" {
			t.Fatalf("IstjeceTekst = %q, očekivano 00:30", p.IstjeceTekst)
		}
	})
}
