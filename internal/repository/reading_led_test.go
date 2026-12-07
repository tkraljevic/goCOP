package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Ledena pojava sprema se uz očitanje, i bez vodostaja, i stiže na drugi
// čvor; ispravak je prenosi, a ZadnjiLed daje zadnje opažanje po šifri letve.
func TestLedUzOcitanjeIRazmjena(t *testing.T) {
	a, b := noviCvor(t, "cop-led-a"), noviCvor(t, "cop-led-b")
	repo := NewReadingRepository(a.db, a.rec)
	kad := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	posto, cm := 25, 140
	ledohod := &models.Reading{StationID: osnovaLetva.String(), MeasuredAt: kad, LevelCm: &cm, Led: models.LedLedohod, LedPosto: &posto,
		Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
	ledostaj := &models.Reading{StationID: osnovaLetva.String(), MeasuredAt: kad.Add(24 * time.Hour), Led: models.LedLedostaj,
		Source: models.ReadingSourceManual}
	bez := &models.Reading{StationID: osnovaLetva.String(), MeasuredAt: kad.Add(30 * time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual}
	for _, rd := range []*models.Reading{ledohod, ledostaj, bez} {
		nuzno(t, repo.Create(ctxRaz, rd))
	}
	posalji(t, a, b)
	rb := NewReadingRepository(b.db, b.rec)
	g, err := rb.Get(ctxRaz, ledohod.ID)
	nuzno(t, err)
	if g.Led != models.LedLedohod || g.LedPosto == nil || *g.LedPosto != 25 {
		t.Errorf("ledohod na drugom čvoru: %q %v", g.Led, g.LedPosto)
	}
	g, err = rb.Get(ctxRaz, ledostaj.ID)
	nuzno(t, err)
	if g.Led != models.LedLedostaj || g.LevelCm != nil {
		t.Errorf("ledostaj bez vodostaja: %q %v", g.Led, g.LevelCm)
	}

	zadnji, err := rb.ZadnjiLed(ctxRaz, []string{"proba-letva", "nema-je"}, kad.Add(-time.Hour))
	nuzno(t, err)
	if len(zadnji) != 1 || zadnji["proba-letva"].ID != ledostaj.ID {
		t.Errorf("zadnji led: %+v", zadnji)
	}
	if z, err := rb.ZadnjiLed(ctxRaz, []string{"proba-letva"}, kad.Add(72*time.Hour)); err != nil || len(z) != 0 {
		t.Errorf("od kasnijeg trenutka: %+v %v", z, err)
	}
	if z, err := rb.ZadnjiLed(ctxRaz, nil, kad); err != nil || len(z) != 0 {
		t.Errorf("bez šifri: %+v %v", z, err)
	}

	// ispravak: ledostaj postaje obalni led, a led se briše s ledohoda
	ledostaj.Led = models.LedObalni
	ledohod.Led, ledohod.LedPosto = "", nil
	nuzno(t, repo.Update(ctxRaz, ledostaj))
	nuzno(t, repo.Update(ctxRaz, ledohod))
	posalji(t, a, b)
	g, err = rb.Get(ctxRaz, ledostaj.ID)
	nuzno(t, err)
	if g.Led != models.LedObalni {
		t.Errorf("ispravak na drugom čvoru: %q", g.Led)
	}
	g, err = rb.Get(ctxRaz, ledohod.ID)
	nuzno(t, err)
	if g.Led != "" || g.LedPosto != nil {
		t.Errorf("obrisan led ostao: %q %v", g.Led, g.LedPosto)
	}
	sLedom, err := rb.OcitanjaSLedom(ctxRaz, kad.Add(-time.Hour))
	nuzno(t, err)
	if len(sLedom) != 1 || sLedom[0].ID != ledostaj.ID {
		t.Errorf("očitanja s ledom poslije ispravka: %+v", sLedom)
	}
	b.db.Close()
	if _, err := rb.ZadnjiLed(ctxRaz, []string{"proba-letva"}, kad); err == nil {
		t.Error("zatvorena baza")
	}
}
