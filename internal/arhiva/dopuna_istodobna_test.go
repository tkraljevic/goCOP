package arhiva

import (
	"sync"
	"testing"
	"time"
)

// Više dopuna istog niza u isto vrijeme (svježa arhiva i uvoz datoteke) ne
// briše jedna drugoj što je dodala. Letva i brojke su izmišljene.
func TestIstodobneDopuneIstogNiza(t *testing.T) {
	koren := t.TempDir()
	const dopuna = 8
	greske := make([]error, dopuna)
	var wg sync.WaitGroup
	for i := range dopuna {
		wg.Go(func() {
			_, greske[i] = Dopuni(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni",
				[]Redak{{Vrijeme: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(i)}})
		})
	}
	wg.Wait()
	for i, err := range greske {
		if err != nil {
			t.Errorf("dopuna %d: %v", i, err)
		}
	}
	r, err := PostojeciRedci(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni")
	if err != nil || len(r) != dopuna {
		t.Errorf("u nizu je %d vrijednosti, očekivano %d: %v", len(r), dopuna, err)
	}
}
