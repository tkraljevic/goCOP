package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/ledger"
)

// Sezona leda putuje razmjenom kao opća postavka i drugo računalo odmah
// radi s njom; kad zapis nestane, vrijedi zadana sezona.
func TestSezonaLedaStizeRazmjenom(t *testing.T) {
	t.Cleanup(func() { led.SetSezona(led.ZadanaSezona()) })
	ctx := context.Background()
	a, b := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	sezona := led.Sezona{Ukljucen: true, Od: led.MjesecDan{Mjesec: time.November, Dan: 15}, Do: led.MjesecDan{Mjesec: time.March, Dan: 15}}
	if err := NewAktiRepository(a.db, a.rec).SavePostavka(ctx, PostavkaLed, sezona.Zapis()); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b, "")
	if v, err := NewAktiRepository(b.db, b.rec).GetPostavka(ctx, PostavkaLed); err != nil || led.CitajSezonu(v) != sezona {
		t.Fatalf("sezona nije stigla: %q %v", v, err)
	}
	if got := led.SezonaURadu(); got != sezona {
		t.Errorf("drugo računalo radi sa sezonom %+v", got)
	}
	tx, err := b.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := makniPostavku(ctx, tx, ledger.Version{EntityID: PostavkaLed}); err != nil {
		t.Fatal(err)
	}
	if got := led.SezonaURadu(); got != led.ZadanaSezona() {
		t.Errorf("bez zapisa: %+v", got)
	}
}
