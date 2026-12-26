package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Sati u kojima je letvi odbačen vodostaj (izvan raspona, skok, iznad
// granice letve) čitaju se za ispravak po ručnom očitanju: iz vrijednosti
// uređaja u takvom satu ispravak se ne izvodi. Odbačena temperatura se ne
// broji, a ni zapisi druge letve i izvan razdoblja. Vrijednosti su
// izmišljene.
func TestOdbaceniSatiLetve(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	ctx := context.Background()
	repo := NewReadingRepository(c.db, c.rec)
	jezero, druga := novaLetva(t, c, "jezero-probno", false), novaLetva(t, c, "druga-probna", false)
	kad := time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return kad.Add(time.Duration(h) * time.Hour) }
	letva := models.Reading{StationID: jezero.ID.String()}.GaugeKey()
	odb := []models.OdbacenaVrijednost{
		models.OdbacenoIznadGranice(uvezeno(jezero, sat(0), 1338), models.GranicaLetve{Cm: 800}),
		models.OdbacenSkok(uvezeno(jezero, sat(1), 520)),
		{Letva: letva, Kad: sat(2), Polje: models.PoljeVodostaj, Opis: "5000 cm", Izvor: "hdv.voda.hr"},
		{Letva: letva, Kad: sat(3), Polje: models.PoljeTemperatura, Opis: "90 °C", Izvor: "hdv.voda.hr"},
		models.OdbacenoIznadGranice(uvezeno(jezero, sat(40), 1340), models.GranicaLetve{Cm: 800}),
		models.OdbacenoIznadGranice(uvezeno(druga, sat(4), 1340), models.GranicaLetve{Cm: 800}),
		models.TragIzmjene(uvezeno(jezero, sat(5), 520), cmProbe(500)),
	}
	if err := repo.ZabiljeziOdbacene(ctx, odb); err != nil {
		t.Fatal(err)
	}
	// ispravak iz petog sata je vraćen, pa vodostaj više nije odbačen
	if _, err := c.db.Exec(`UPDATE odbacena_ocitanja SET vraceno = 1 WHERE polje = ?`, models.PoljeIspravakVodostaja); err != nil {
		t.Fatal(err)
	}
	sp := NewJavniSpremiste(c.db, repo)
	sati, err := sp.OdbaceniSati(ctx, jezero.ID.String(), sat(-1), sat(24))
	if err != nil || len(sati) != 3 || !sati[sat(0).Unix()] || !sati[sat(1).Unix()] || !sati[sat(2).Unix()] {
		t.Errorf("odbačeni sati %v, %v", sati, err)
	}
	c.db.Close()
	if _, err := sp.OdbaceniSati(ctx, jezero.ID.String(), sat(-1), sat(24)); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
}

// Vrijednost odbačena jer je bila iznad granice letve više se ne broji kad
// isti izvor za isti sat poslije da vodostaj koji je upisan (najviši
// zabilježeni je u registru povišen, ili je izvor vrijednost ispravio).
// Zapis za drugi sat i zapis s drugog izvora ostaju.
func TestOdbacenoIznadGraniceNeBrojiSeKadSeVodostajUpise(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	ctx := context.Background()
	repo := NewReadingRepository(c.db, c.rec)
	jezero := novaLetva(t, c, "jezero-probno", false)
	kad := time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC)
	upisan, ostaje, sDrugog := uvezeno(jezero, kad, 830), uvezeno(jezero, kad.Add(time.Hour), 1340), uvezeno(jezero, kad.Add(2*time.Hour), 1341)
	sDrugog.Origin = "drugi izvor"
	if err := repo.ZabiljeziOdbacene(ctx, []models.OdbacenaVrijednost{models.OdbacenoIznadGranice(upisan, models.GranicaLetve{Cm: 800}),
		models.OdbacenoIznadGranice(ostaje, models.GranicaLetve{Cm: 800}), models.OdbacenoIznadGranice(sDrugog, models.GranicaLetve{Cm: 800})}); err != nil {
		t.Fatal(err)
	}
	istiSat := uvezeno(jezero, sDrugog.MeasuredAt, 640)
	if n, err := repo.ImportBatch(ctx, []models.Reading{upisan, istiSat}); err != nil || n != 2 {
		t.Fatalf("upis: %d, %v", n, err)
	}
	s, err := repo.SazetakOdbacenih(ctx, models.Reading{StationID: jezero.ID.String()}.GaugeKey())
	if err != nil || s == nil || s.Broj != 2 || s.Skokova != 0 {
		t.Errorf("sažetak %+v, %v", s, err)
	}
}
