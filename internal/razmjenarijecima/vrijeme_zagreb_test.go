package razmjenarijecima

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/peers"
)

// TestPlocaIObavijestiPisuVrijemePoNasemSatu provjerava da pločica razmjene i
// obavijesti o kopiji ključa uvijek pišu naše vrijeme (Europe/Zagreb), bez
// obzira na zonu sata računala.
func TestPlocaIObavijestiPisuVrijemePoNasemSatu(t *testing.T) {
	staraZona := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = staraZona })

	// 22:30 UTC ljeti = 00:30 idućeg dana po našem vremenu (CEST, +02:00)
	trenutak := time.Date(2026, 7, 15, 22, 30, 0, 0, time.UTC)

	up := Ploca([]peers.Upozorenje{
		{Vrsta: peers.UpozorenjeDugoBezRazmjene, Kad: trenutak},
		{Vrsta: peers.UpozorenjeNeOdgovara, Racunalo: "Ured Proba", Kad: trenutak, Broj: 3},
	})
	if len(up) != 2 {
		t.Fatalf("očekivana 2 upozorenja, dobiveno %d", len(up))
	}
	if !strings.Contains(up[0], "16.07. 00:30") {
		t.Errorf("UpozorenjeDugoBezRazmjene ne piše naše vrijeme: %q", up[0])
	}
	if !strings.Contains(up[1], "16.07. 00:30") {
		t.Errorf("UpozorenjeNeOdgovara ne piše naše vrijeme: %q", up[1])
	}

	red := redakKljuca(peers.ObavijestRoka{
		Racunalo: "Ured Proba",
		Dogadjaj: &peers.DogadjajKljuca{Tko: "Ana Anić", Sto: "spremila kopiju", Kad: trenutak, Odakle: "192.168.1.10"},
	})
	if !strings.Contains(red, "16.07.2026. u 00:30") {
		t.Errorf("redakKljuca ne piše naše vrijeme: %q", red)
	}
}
