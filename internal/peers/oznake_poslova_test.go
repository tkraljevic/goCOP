package peers_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"gocop/internal/peers"
)

// biljeznikPoslova pamti imena poslova koja je razmjena predala omotu
type biljeznikPoslova struct {
	mu    sync.Mutex
	imena []string
}

func (b *biljeznikPoslova) omot(ctx context.Context, ime string, f func(context.Context)) {
	b.mu.Lock()
	b.imena = append(b.imena, ime)
	b.mu.Unlock()
	f(ctx)
}

func (b *biljeznikPoslova) ima(ime string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.imena, ime)
}

// Dolazna razmjena ide pod oznakom primanja, pa se u snimci potrošnje vidi
// kao razmjena, a ne kao posao koji je slučajno otvorio vezu.
func TestDolaznaRazmjenaIdePodOznakomPosla(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)

	var poslovi biljeznikPoslova
	a.svc.PostaviOmotPosla(poslovi.omot)
	if _, _, err := b.svc.SyncWith(ctx, a.id); err != nil {
		t.Fatalf("razmjena: %v", err)
	}
	for i := 0; i < 100 && !poslovi.ima(peers.PosaoPrimanje); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !poslovi.ima(peers.PosaoPrimanje) {
		t.Fatalf("dolazna razmjena nije prošla kroz omot: %v", poslovi.imena)
	}
}

// Bez omota razmjena radi kao i prije.
func TestRazmjenaBezOmotaPosla(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)
	a.svc.PostaviOmotPosla(nil)
	if _, _, err := b.svc.SyncWith(ctx, a.id); err != nil {
		t.Fatalf("razmjena bez omota: %v", err)
	}
}
