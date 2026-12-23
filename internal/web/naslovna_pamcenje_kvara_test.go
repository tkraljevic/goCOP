package web

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// cekajucaMjerila: stanje uređaja stigne nakon cekaj (ili kad pozivatelj
// odustane), a dotad zadano stanje.
type cekajucaMjerila struct {
	*kvaroviZadani
	cekaj atomic.Int64 // nanosekunde
}

func (m *cekajucaMjerila) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	select {
	case <-time.After(time.Duration(m.cekaj.Load())):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return m.kvaroviZadani.Stanje(ctx, sifra)
}

// naslovnaSMjerilima je Naslovna s pregledom letava postave i zadanim
// mjerilima; Primjerska Luka je iznad praga, a uređaj joj je vjerojatno u
// kvaru (B).
func naslovnaSMjerilima(t *testing.T) (*DashboardHandler, *postavaStadija, *cekajucaMjerila) {
	t.Helper()
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Cm: 412, Traje: true}}
	m := &cekajucaMjerila{kvaroviZadani: kv}
	prov := service.NovaProvjeraKvara(m, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{
		// pregled letava je već složen kad se zahtjev prekine, usred
		// čitanja stanja uređaja
		Letve: func(ctx context.Context) ([]models.GaugeSummary, error) {
			return p.h.readingService.Overview(context.WithoutCancel(ctx))
		},
		UredjajiLetava: prov.UredjajiLetava,
		UzKvar: func(ctx context.Context, l []models.GaugeSummary, u map[string]service.UredjajLetve) []models.GaugeSummary {
			return p.h.readingService.UzKvar(ctx, prov, l, u)
		},
	})
	return h, p, m
}

// razlogLuke je razlog uz stadij Primjerske Luke na Naslovnoj; prazno bez
// kvara.
func razlogLuke(t *testing.T, h *DashboardHandler, p *postavaStadija, ctx context.Context) string {
	t.Helper()
	letve, err := h.letveUzKvar(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range letve {
		if g.StationID == p.luka.ID.String() && g.Kvar != nil {
			return g.Kvar.Razlog
		}
	}
	return ""
}

// Naslovna pamti pregled letava, pa ga prekinut zahtjev ni istek roka ne
// smiju pokvariti za 30 s: prekinut zahtjev čita stanje do kraja, a pregled
// u kojem stanje nije stiglo pamti se samo kratko. Četiri kartice koje
// pregled traže u isto vrijeme zajedno čekaju jedan rok.
func TestNaslovnaNePamtiNestiglo(t *testing.T) {
	stari, stariPamti := service.RokUredjaja, PamtiNestiglo
	t.Cleanup(func() { service.RokUredjaja, PamtiNestiglo = stari, stariPamti })
	service.RokUredjaja, PamtiNestiglo = 100*time.Millisecond, 150*time.Millisecond

	t.Run("prekinut zahtjev", func(t *testing.T) {
		h, p, m := naslovnaSMjerilima(t)
		m.cekaj.Store(int64(20 * time.Millisecond))
		prekinut, odustani := context.WithCancel(context.Background())
		odustani()
		razlogLuke(t, h, p, prekinut)
		if r := razlogLuke(t, h, p, context.Background()); r != service.RazlogVjerojatnogKvara {
			t.Errorf("nakon prekinutog zahtjeva razlog %q", r)
		}
	})
	t.Run("istek roka", func(t *testing.T) {
		h, p, m := naslovnaSMjerilima(t)
		m.cekaj.Store(int64(time.Second))
		if r := razlogLuke(t, h, p, context.Background()); r != service.RazlogProvjeraNeRadi {
			t.Fatalf("stanje nije stiglo, a razlog je %q", r)
		}
		m.cekaj.Store(0)
		time.Sleep(PamtiNestiglo + 50*time.Millisecond)
		if r := razlogLuke(t, h, p, context.Background()); r != service.RazlogVjerojatnogKvara {
			t.Errorf("nakon kratkog pamćenja razlog %q", r)
		}
	})
	t.Run("četiri kartice", func(t *testing.T) {
		h, p, m := naslovnaSMjerilima(t)
		m.cekaj.Store(int64(5 * time.Second))
		pocetak := time.Now()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { razlogLuke(t, h, p, context.Background()) })
		}
		wg.Wait()
		if d := time.Since(pocetak); d > 3*service.RokUredjaja {
			t.Errorf("četiri kartice čekale su %v, a rok je %v", d, service.RokUredjaja)
		}
	})
}
