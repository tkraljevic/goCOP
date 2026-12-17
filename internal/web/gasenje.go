package web

// Gašenje weba (plan gašenja, PR 2). Ugasi zatvori slušalicu, odmah prekine
// tokove događaja i pričeka zahtjeve u tijeku do roka, da nijedan ne piše u
// bazu koju main poslije zatvara. Veze koje je preuzeo WebSocket (tunel
// razmjene, sastajalište) poslužitelj više ne prati; njih zatvaraju razmjena
// i sastajalište.

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// RokGasenja je koliko gašenje weba čeka zahtjeve u tijeku. Poslije ga
// zadaje koordinator gašenja; var, da ga test skrati.
var RokGasenja = 5 * time.Second

// gasenjeWeba drži poslužitelj koji sluša i kontekst tokova; prazna
// vrijednost je spremna za rad
type gasenjeWeba struct {
	mu     sync.Mutex
	srv    *http.Server
	ugasen bool
	tokovi context.Context // otkaže se kad gašenje počne
	otkazi context.CancelFunc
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
	return true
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

// Ugasi gasi web: slušalica se zatvori, tokovi događaja se prekinu, a
// zahtjevi u tijeku imaju do kraja ctx da završe. Što ne završi u roku,
// prekida se, a Ugasi vraća grešku roka. Start nakon toga više ne sluša.
func (s *Server) Ugasi(ctx context.Context) error {
	g := &s.gasenje
	g.mu.Lock()
	g.pripremi()
	g.ugasen = true
	srv, otkazi := g.srv, g.otkazi
	g.mu.Unlock()
	otkazi()
	if srv == nil {
		return nil
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close() // veze zahtjeva koji nisu završili u roku
		return err
	}
	return nil
}
