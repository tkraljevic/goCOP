package main

import (
	"context"
	"testing"
	"time"
)

// webKojiCeka glumi web čiji zahtjev ne završi: Ugasi čeka do kraja roka
type webKojiCeka struct{ rok time.Duration }

func (w *webKojiCeka) Ugasi(ctx context.Context) error {
	if d, ok := ctx.Deadline(); ok {
		w.rok = time.Until(d)
	}
	<-ctx.Done()
	return ctx.Err()
}

// ugasiWeb daje webu zadani rok i ne čeka dulje od njega
func TestUgasiWebDajeRok(t *testing.T) {
	w := &webKojiCeka{}
	pocetak := time.Now()
	ugasiWeb(w, 100*time.Millisecond)
	if w.rok <= 0 || w.rok > 100*time.Millisecond {
		t.Fatalf("web je dobio rok %s, a zadan je 100 ms", w.rok)
	}
	if d := time.Since(pocetak); d > 2*time.Second {
		t.Fatalf("gašenje weba je trajalo %s", d)
	}
}
