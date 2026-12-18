package web

// Gašenje weba (plan gašenja, PR 2). Ugasi zatvori slušalicu i prazne veze,
// odmah prekine tokove događaja i pričeka zahtjeve u tijeku do roka. Kad rok
// istekne, veze se zatvore, a Ugasi još kratko čeka da rukovatelji izađu.
// Rukovatelj koji ne prati kontekst zahtjeva može i tada nastaviti raditi;
// Ugasi to javi. Veze koje je preuzeo WebSocket (tunel razmjene,
// sastajalište) poslužitelj više ne prati; njih zatvaraju razmjena i
// sastajalište.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// RokGasenja je koliko gašenje weba čeka zahtjeve u tijeku. Poslije ga
// zadaje koordinator gašenja; var, da ga test skrati.
var RokGasenja = 5 * time.Second

// CekanjeRukovatelja je koliko Ugasi nakon isteka roka i zatvaranja veza još
// čeka da rukovatelji zahtjeva izađu; var, da ga test skrati
var CekanjeRukovatelja = 2 * time.Second

// gasenjeWeba drži poslužitelj koji sluša, kontekst tokova, nove veze bez
// zahtjeva i broj zahtjeva u tijeku; prazna vrijednost je spremna za rad
type gasenjeWeba struct {
	mu      sync.Mutex
	srv     *http.Server
	ugasen  bool
	tokovi  context.Context // otkaže se kad gašenje počne
	otkazi  context.CancelFunc
	nove    map[net.Conn]struct{} // veze koje još nisu poslale zahtjev
	uTijeku atomic.Int64          // rukovatelji zahtjeva koji još rade, bez tunela
}

// pripremi napravi kontekst tokova; zove se pod g.mu
func (g *gasenjeWeba) pripremi() {
	if g.tokovi == nil {
		g.tokovi, g.otkazi = context.WithCancel(context.Background())
	}
}

// prijavi pamti poslužitelj koji upravo kreće; false kad se web već gasi
func (g *gasenjeWeba) prijavi(srv *http.Server) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ugasen {
		return false
	}
	g.srv = srv
	srv.ConnState = g.stanjeVeze
	return true
}

// stanjeVeze pamti veze koje još nisu poslale zahtjev. Gašenje ih zatvara
// odmah: net/http takvu vezu smatra mirnom tek kad je starija od oko 5 s,
// pa bi prazna veza preglednika (preconnect) držala gašenje do kraja roka.
func (g *gasenjeWeba) stanjeVeze(c net.Conn, st http.ConnState) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if st != http.StateNew {
		delete(g.nove, c)
		return
	}
	if g.ugasen {
		_ = c.Close() // web se gasi; veza nije poslala ništa
		return
	}
	if g.nove == nil {
		g.nove = map[net.Conn]struct{}{}
	}
	g.nove[c] = struct{}{}
}

// zahtjev broji rukovatelja u tijeku; vraćena funkcija ga odbroji
func (g *gasenjeWeba) zahtjev() func() {
	g.uTijeku.Add(1)
	return func() { g.uTijeku.Add(-1) }
}

// zaTok je kontekst toka događaja koji se prekine i kad gašenje počne
func (g *gasenjeWeba) zaTok(ctx context.Context) (context.Context, context.CancelFunc) {
	g.mu.Lock()
	g.pripremi()
	tokovi := g.tokovi
	g.mu.Unlock()
	ctx, otkazi := context.WithCancel(ctx)
	stani := context.AfterFunc(tokovi, otkazi)
	return ctx, func() {
		stani()
		otkazi()
	}
}

// NedovrseniZahtjevi je ishod gašenja kad zahtjevi nisu završili u roku
type NedovrseniZahtjevi struct {
	Zatvoreno int   // zahtjeva u tijeku kad je rok istekao; veze su im zatvorene
	JosRadi   int   // rukovatelja koji ni nakon CekanjeRukovatelja nisu izašli
	Rok       error // greška roka
}

func (n *NedovrseniZahtjevi) Error() string {
	if n.JosRadi == 0 {
		return fmt.Sprintf("zahtjeva u tijeku: %d; veze su im zatvorene i svi su zatim stali", n.Zatvoreno)
	}
	return fmt.Sprintf("zahtjeva u tijeku: %d; veze su im zatvorene, a %d ih i dalje radi i može pisati u bazu", n.Zatvoreno, n.JosRadi)
}

func (n *NedovrseniZahtjevi) Unwrap() error { return n.Rok }

// Ugasi gasi web: slušalica i prazne veze se zatvore, tokovi događaja se
// prekinu, a zahtjevi u tijeku imaju do kraja ctx da završe. Kad ne
// završe, veze im se zatvore, Ugasi još najviše CekanjeRukovatelja čeka da
// rukovatelji izađu i vraća *NedovrseniZahtjevi. Start nakon toga više ne
// sluša.
func (s *Server) Ugasi(ctx context.Context) error {
	g := &s.gasenje
	g.mu.Lock()
	g.pripremi()
	g.ugasen = true
	srv, otkazi := g.srv, g.otkazi
	for c := range g.nove {
		_ = c.Close() // veza nije poslala zahtjev
	}
	g.nove = nil
	g.mu.Unlock()
	otkazi()
	if srv == nil {
		return nil
	}
	err := srv.Shutdown(ctx)
	if err == nil {
		return nil
	}
	zatvoreno := int(g.uTijeku.Load())
	_ = srv.Close() // veze zahtjeva koji nisu završili u roku
	if zatvoreno == 0 {
		if ctx.Err() != nil {
			return nil // nijedan zahtjev nije bio u tijeku
		}
		return err
	}
	return &NedovrseniZahtjevi{Zatvoreno: zatvoreno, JosRadi: g.cekajRukovatelje(CekanjeRukovatelja), Rok: err}
}

// cekajRukovatelje čeka najviše koliko da svi rukovatelji izađu; vraća
// koliko ih još radi
func (g *gasenjeWeba) cekajRukovatelje(koliko time.Duration) int {
	do := time.Now().Add(koliko)
	for {
		n := int(g.uTijeku.Load())
		if n <= 0 || !time.Now().Before(do) {
			return max(n, 0)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
