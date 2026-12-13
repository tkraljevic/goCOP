package peers_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"gocop/internal/ulogecvora"
)

// Uloge jednog računala stignu drugome pravom razmjenom i stoje na ploči
// (Odluke (30. 10. 2026.), 13); mijenjaju se samo na samom računalu.
func TestRazmjenaNosiUloge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := startNodeBezRegistra(t, ctx, "cop-osijek")
	b := startNodeBezRegistra(t, ctx, "laptop-baranja")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)
	for _, c := range []*node{a, b} {
		if err := ulogecvora.Prijavi(c.svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := ulogecvora.Postavi(ctx, a.svc, ulogecvora.Uloge{Izdaje: true, Preuzima: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.svc.SyncWith(ctx, a.id); err != nil {
		t.Fatalf("razmjena: %v", err)
	}
	if _, pa := statusCvora(t, ctx, b, a.id); !slices.Equal(pa.State.Uloge, []string{"izdaje", "preuzima"}) {
		t.Errorf("B o ulogama A: %q", pa.State.Uloge)
	}
	if u := b.svc.TrenutneUloge(); u != nil {
		t.Errorf("uloge A ne smiju promijeniti uloge B: %+v", u)
	}
}
