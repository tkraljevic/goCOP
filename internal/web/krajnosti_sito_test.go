package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/service"
)

// brojiSito broji koliko je puta krajnost pitala sito.
type brojiSito struct {
	s      SitoOcitanja
	pitano int
}

func (b *brojiSito) Prosij(ctx context.Context, letva string, od, do time.Time) (prognoza.Prosijano, error) {
	b.pitano++
	return b.s.Prosij(ctx, letva, od, do)
}

// Srednjoj je mjerni uređaj 12 sati javljao 1400 cm umjesto 120, a jednom
// vrijednost ispod općeg raspona. Najviši i najniži iz očitanja to ne
// uzimaju, kao ni prognoza, i kažu koliko je očitanja izostavljeno. Svi
// kandidati iz istih dana prolaze kroz sito jednim pitanjem. Brojevi su
// izmišljeni.
func TestKrajnostiBezKvaraMjerila(t *testing.T) {
	r := novaRijekaSKvarom(t)
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	od := kraj.Add(-47 * time.Hour)
	r.satno("srednja", od, kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	r.satno("gornja", od, kraj, mirno(60))
	r.upisi("srednja", kraj.Add(-30*time.Minute), models.VodostajNajmanjeCm-1, models.ReadingSourceImport)
	ctx := context.Background()
	id := r.postaje["srednja"].ID.String()

	rs := r.h.readings
	if k, n, _, _ := rs.KrajnostiBezKvara(ctx, id); n != 1 || len(k) != 2 || k[0].LevelCm != 1400 {
		t.Fatalf("bez sita: %+v, izostavljeno %d", k, n)
	}

	b := &brojiSito{s: r.sito}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	k, n, _, najmanje := rs.KrajnostiBezKvara(ctx, id)
	if len(k) != 2 || k[0].Kind != models.ExtremeMax || k[0].LevelCm != 120 || k[1].LevelCm != 120 {
		t.Errorf("sa sitom: %+v", k)
	}
	if n != 13 || najmanje {
		t.Errorf("izostavljeno %d, želim 13 (12 sati kvara i jedno izvan raspona)", n)
	}
	if b.pitano > 2 {
		t.Errorf("sito pitano %d puta za kandidate iz istih dana", b.pitano)
	}
	// Rečenica o izostavljenima stoji samo kad krajnosti iz očitanja stoje
	// na kartici; uz krajnosti iz arhive ne mijenja ništa.
	sh := &StationsHandler{readingService: rs}
	if _, izost := sh.krajnostiLetve(ctx, r.postaje["srednja"], nil); izost == "" {
		t.Error("bez arhive kartica ne kaže koliko je izostavljeno")
	}
	arhiva := []models.SazetakVelicine{{Velicina: "vodostaj", Max: 2000, MaxNa: "1965-06-20", Min: -500, MinNa: "2003-08-30"}}
	if k, izost := sh.krajnostiLetve(ctx, r.postaje["srednja"], arhiva); izost != "" || len(k) != 2 {
		t.Errorf("uz krajnosti iz arhive: %+v, %q", k, izost)
	}
	if k, n, _, _ := rs.KrajnostiBezKvara(ctx, r.postaje["gornja"].ID.String()); len(k) != 2 || k[0].LevelCm != 60 || n != 0 {
		t.Errorf("mirna letva: %+v, izostavljeno %d", k, n)
	}
	// Kartice Prognoze traže krajnosti za sve letve odjednom, pa ne pitaju
	// sito: izostavljaju samo vrijednost izvan općeg raspona.
	if k := rs.Krajnosti(ctx, id); len(k) != 2 || k[0].LevelCm != 1400 || k[1].LevelCm != 120 {
		t.Errorf("bez sita za kartice: %+v", k)
	}

	// Ručno upisano očitanje sito ne dira.
	r.upisi("srednja", kraj.Add(-20*time.Minute), 1500, models.ReadingSourceManual)
	if k, _, _, _ := rs.KrajnostiBezKvara(ctx, id); len(k) == 0 || k[0].LevelCm != 1500 {
		t.Errorf("ručno upisano: %+v", k)
	}
}

// Bez sita (čvor bez provjere kvara) provjera krajnosti ne izbacuje ništa.
func TestSitoKrajnostiBezSita(t *testing.T) {
	var f service.SitoKrajnosti = sitoKrajnosti(func() SitoOcitanja { return nil })
	if f(context.Background(), "letva")(time.Now()) {
		t.Error("bez sita izbačeno")
	}
}

// Kad se sito ne da pročitati, ne zna se je li kandidat kvar, pa se ne
// prikazuje: očitanje iz kvara (1400 cm) ne smije stajati kao najviši
// vodostaj letve.
func TestSitoKrajnostiKadSeSitoNeDaProcitati(t *testing.T) {
	r := novaRijekaSKvarom(t)
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	rs := r.h.readings
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return pokvarenoSito{} }))
	k, _, _, _ := rs.KrajnostiBezKvara(context.Background(), r.postaje["srednja"].ID.String())
	for _, k := range k {
		if k.LevelCm == 1400 {
			t.Errorf("uz pokvareno sito krajnost je očitanje iz kvara: %+v", k)
		}
	}
}
