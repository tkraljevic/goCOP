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
	if k, n, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || n != 1 || len(k) != 2 || k[0].LevelCm != 1400 {
		t.Fatalf("bez sita: %+v, izostavljeno %d", k, n)
	}

	b := &brojiSito{s: r.sito}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	k, n, _, najmanje, err := rs.KrajnostiBezKvara(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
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
	if k, n, _, _, err := rs.KrajnostiBezKvara(ctx, r.postaje["gornja"].ID.String()); err != nil || len(k) != 2 || k[0].LevelCm != 60 || n != 0 {
		t.Errorf("mirna letva: %+v, izostavljeno %d", k, n)
	}
	// Kartice Prognoze traže krajnosti za sve letve odjednom, pa ne pitaju
	// sito: izostavljaju samo vrijednost izvan općeg raspona.
	if k := rs.Krajnosti(ctx, id); len(k) != 2 || k[0].LevelCm != 1400 || k[1].LevelCm != 120 {
		t.Errorf("bez sita za kartice: %+v", k)
	}

	// Ručno upisano očitanje sito ne dira.
	r.upisi("srednja", kraj.Add(-20*time.Minute), 1500, models.ReadingSourceManual)
	if k, _, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || len(k) == 0 || k[0].LevelCm != 1500 {
		t.Errorf("ručno upisano: %+v", k)
	}
}

// Bez sita (čvor bez provjere kvara) provjera krajnosti ne izbacuje ništa.
func TestSitoKrajnostiBezSita(t *testing.T) {
	var f service.SitoKrajnosti = sitoKrajnosti(func() SitoOcitanja { return nil })
	if iz, err := f(context.Background(), "letva")(time.Now()); iz || err != nil {
		t.Errorf("bez sita izbačeno %v, greška %v", iz, err)
	}
}

// Kad se sito ne da pročitati, ne zna se je li kandidat kvar: stranica
// letve tada ne pokazuje krajnosti, ni uz zdravu letvu, nego rečenicu da se
// ne daju provjeriti, a ne broj izostavljenih. Očitanje iz kvara (1400 cm)
// ne stoji kao najviši vodostaj, a sito se nakon prve greške više ne pita.
func TestSitoKrajnostiKadSeSitoNeDaProcitati(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	r.satno("gornja", kraj.Add(-47*time.Hour), kraj, mirno(60))
	rs := r.h.readings
	b := &brojiSito{s: pokvarenoSito{}}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	sh := &StationsHandler{readingService: rs}
	arhiva := []models.SazetakVelicine{{Velicina: "vodostaj", Max: 2000, MaxNa: "1965-06-20", Min: -500, MinNa: "2003-08-30"}}
	for _, letva := range []string{"srednja", "gornja"} {
		b.pitano = 0
		k, _, _, _, err := rs.KrajnostiBezKvara(ctx, r.postaje[letva].ID.String())
		if k != nil || err == nil || b.pitano != 1 {
			t.Errorf("%s: krajnosti %+v, greška %v, sito pitano %d puta", letva, k, err, b.pitano)
		}
		for _, sazetak := range [][]models.SazetakVelicine{nil, arhiva} {
			if k, izost := sh.krajnostiLetve(ctx, r.postaje[letva], sazetak); k != nil || izost != KrajnostiNeProvjerene {
				t.Errorf("%s, arhiva %v: kartica %+v, %q", letva, sazetak != nil, k, izost)
			}
		}
	}
}
