package peers

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// Zaključava, bajt po bajt, dvije odbijenice koje čvor šalje žicom s
// razlogom u Envelope.Reason: upis je zauzet (zavrsiZauzet) i razmjena
// preko Tailscalea je isključena (odbijTailscale). Čvor 0.0.38 prepoznaje
// ih samo po tekstu razloga (kodoviStarijih), pa tekst ne smije ovisiti o
// tome gdje je napisan. Omotnica se hvata na drugoj strani veze i uspoređuje
// s literalom prepisanim iz ispisa koda prije N05, kao u
// TestOznakeFormataStalne. U vektorima razgovora ovih odbijenica nema.
func TestRazloziOdbijanjaNaZiciStalni(t *testing.T) {
	for _, x := range []struct {
		ime   string
		odbij func(s *Service, c *razmjena.Conn)
		treba string
	}{
		{"upis zauzet", func(s *Service, c *razmjena.Conn) { s.zavrsiZauzet(c, false, errUpisZauzet) },
			`{"kind":"odbijeno","reason":"čvor upravo upisuje ono što je primio od drugih; poslano stiže sljedećom razmjenom","kod":262}`},
		{"bez Tailscalea", func(s *Service, c *razmjena.Conn) {
			s.PostaviTailscale(false)
			c.Put = razmjena.PutTailscale
			if !s.odbijTailscale(c, nil) {
				t.Error("razmjena preko Tailscalea nije odbijena")
			}
		}, `{"kind":"odbijeno","reason":"na ovom računalu razmjena preko Tailscalea je isključena ([sync] tailscale = false)","kod":263}`},
	} {
		if g := odbijenicaSDrugeStrane(t, x.odbij); g != x.treba {
			t.Errorf("%s, odbijenica na žici:\n  %s\ntreba\n  %s", x.ime, g, x.treba)
		}
	}
}

// odbijenicaSDrugeStrane: čvor primi razgovor i odbije ga s odbij, a druga
// strana pošalje kraj i vrati omotnicu koju je primila, kako je stigla
func odbijenicaSDrugeStrane(t *testing.T, odbij func(*Service, *razmjena.Conn)) string {
	t.Helper()
	b := rubniCvor(t, "ured-vukovar")
	a := rubniCvor(t, "tudji-laptop")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, otkazi := context.WithTimeout(ctxRub, 10*time.Second)
	defer otkazi()
	gotovo := make(chan struct{})
	// greška posluživanja je samo kraj konteksta na kraju testa
	stala := make(chan error, 1)
	go func() {
		stala <- razmjena.ServeExchangeOn(ctx, b.node.key, Protocol, nil, ln, func(ed25519.PublicKey, []byte) bool { return true },
			func(c *razmjena.Conn) {
				defer close(gotovo)
				odbij(b, c)
			})
	}()
	conn, err := razmjena.DialExchange(ctx, a.node.key, Protocol, nil, ln.Addr().String(), b.javni())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	kraj, err := razmjena.NewEnvelope(kindDone, doneMsg{})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Send(kraj); err != nil {
		t.Fatal(err)
	}
	e, err := conn.Receive()
	if err != nil {
		t.Fatal(err)
	}
	<-gotovo
	// Encoder i Marshal pišu omotnicu isto, a RawMessage čuva payload, pa
	// su ovo bajtovi retka sa žice bez \n
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
