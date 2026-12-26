package javnivodostaji

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Operater je upisao vodostaj za isti sat za koji je uređaj poslao zadnje
// očitanje prije dvodnevne šutnje. Uređajevo za taj sat nije upisano, ali
// ga je izvor cijelo vrijeme prikazivao kao zadnje. To je ispad: ispravak od
// prije njega čeka ručno očitanje. Letva i brojevi su izmišljeni.
func TestIspadIzaRucnogUZadnjemSatu(t *testing.T) {
	ctx := context.Background()
	zadnji := time.Now().UTC().Truncate(time.Hour).Add(-51 * time.Hour)
	u := func(h int) time.Time { return zadnji.Add(time.Duration(h) * time.Hour) }
	p := novoPreuzimanjeUBazu(t)
	var rucna []models.Reading
	for _, h := range []int{-2, 0} {
		rucna = append(rucna, models.Reading{ID: uuid.New(), StationID: p.st.ID.String(), MeasuredAt: u(h), LevelCm: intPtr(315), Source: models.ReadingSourceManual})
	}
	if _, err := p.ocitanja.ImportBatch(ctx, rucna); err != nil {
		t.Fatal(err)
	}
	preuzmi := func(sati ...int) {
		t.Helper()
		var redci []Redak
		for _, h := range sati {
			redci = append(redci, Redak{Kad: u(h), LevelCm: intPtr(300)})
		}
		p.u.Izvori = []Izvor{probniIzvor{naziv: Podrijetlo, redci: redci}}
		if s := p.u.Preuzmi(ctx, p.st); s.Greska != "" {
			t.Fatal(s.Greska)
		}
	}
	preuzmi(-3, -2, -1, 0)
	if n := p.broj(t, `SELECT COUNT(*) FROM readings WHERE source = ? AND measured_at >= ?`, models.ReadingSourceImport, u(0)); n != 0 {
		t.Fatalf("uz ručno je upisan i uređaj: %d", n)
	}
	for h := 1; h < 49; h++ {
		if err := p.u.Spremiste.ZabiljeziPreuzimanje(ctx, p.st.ID.String(), models.Preuzimanje{Kad: u(h).Add(5 * time.Minute), Zadnje: u(0)}); err != nil {
			t.Fatal(err)
		}
	}
	preuzmi(49, 50)
	s, err := p.ocitanja.StanjeIspravka(ctx, p.st.ID.String(), u(51))
	if err != nil || s.PomakCm != 15 || !s.IspadDo.Equal(u(49)) || !s.CekaRucnoNakonIspada() {
		t.Errorf("ispad nije prepoznat: %+v, %v", s, err)
	}
}
