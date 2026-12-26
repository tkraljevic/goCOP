package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/service"
)

// trendLuke su očitanja Primjerske Luke: ručno 430 cm prije 26 sati, uređaj
// pod oznakom kvara 20 cm od prije 25 sati do prije sat, i ručno sada.
func (p *posluziteljStadija) trendLuke(t *testing.T, sada int) {
	t.Helper()
	ctx := context.Background()
	if _, err := p.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, p.luka.ID.String()); err != nil {
		t.Fatal(err)
	}
	sat := p.sad.Truncate(time.Hour) // i oznaka se računa od punog sata, da test ne ovisi o minuti
	if _, err := p.baza.Exec(`UPDATE kvarovi_uredjaja SET od = ? WHERE letva = ?`, sat.Add(-25*time.Hour-30*time.Minute).UTC(), p.luka.Code); err != nil {
		t.Fatal(err)
	}
	var rds []models.Reading
	dodaj := func(prije time.Duration, cm int, izvor string) {
		rds = append(rds, models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: sat.Add(-prije), LevelCm: &cm, Source: izvor})
	}
	dodaj(26*time.Hour, 430, models.ReadingSourceManual)
	for h := 25; h > 0; h-- {
		dodaj(time.Duration(h)*time.Hour, 20, models.ReadingSourceImport)
	}
	dodaj(0, sada, models.ReadingSourceManual)
	if _, err := p.readingRepo.ImportBatch(ctx, rds); err != nil {
		t.Fatal(err)
	}
}

// Uređaj je pod oznakom kvara, a operater dalje očitava rukom. Voda pada s
// 430 na 410 cm, pa Naslovna, popis Očitanja i pomoćnik pokazuju pad od
// 20 cm, a ne rast od 390 cm prema krivoj vrijednosti uređaja.
func TestTrendRucnogPreskaceOznacenUredjaj(t *testing.T) {
	p := noviPosluziteljStadija(t)
	p.trendLuke(t, 410)
	ctx := context.Background()
	iz := p.s.izvoriNaslovne()
	letve, err := iz.Letve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	letve = iz.UzKvar(ctx, letve, nil)
	r := redakLuke(karticaVodostaja(letve, func(g models.GaugeSummary) *int { return iz.Prije(ctx, g) }, time.Now()), p.luka)
	if r == nil || r.Vrijednost != "410 cm" || !strings.HasSuffix(r.Sporedno, "-20 cm u 24 h") || r.Ikona != "trending-down" {
		t.Errorf("naslovna %+v", r)
	}
	for _, g := range letve {
		if g.StationID == p.luka.ID.String() && smjerTrenda(g) != "dolje" {
			t.Errorf("popis: %s, prethodno %+v", smjerTrenda(g), g.Previous)
		}
	}
	alati := pomocnik.IzvoriOcitanja{Letve: p.s.stationService, Ocitanja: p.s.readingService, Moduli: sviModuli{}, Stadij: p.s.stadijKvara,
		UzKvar: func(ctx context.Context, l []models.GaugeSummary) []models.GaugeSummary {
			return iz.UzKvar(ctx, l, nil)
		}}
	var zadnja pomocnik.OdgovorZadnjih
	zoviAlat(t, alati, "get_latest_readings", `{}`, &zadnja)
	for _, z := range zadnja.Stations {
		if z.Code == p.luka.Code && (z.ChangeCm == nil || *z.ChangeCm != -20) {
			t.Errorf("get_latest_readings %+v", z)
		}
	}

	// kad se oznake ne daju pročitati, promjena u 24 h se ne zna
	p.s.stadijKvara = service.NovaProvjeraKvara(nil, func(context.Context, string) ([]models.KvarUredjaja, error) { return nil, context.DeadlineExceeded }, nil)
	for _, g := range letve {
		if g.StationID == p.luka.ID.String() && p.s.vodostajPrijeDan(ctx, g) != nil {
			t.Error("promjena u 24 h uz oznake koje se ne daju pročitati")
		}
	}
}
