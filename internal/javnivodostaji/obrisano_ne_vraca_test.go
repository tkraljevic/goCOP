package javnivodostaji

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Obrisano preuzeto očitanje ne vraća se u idućem satu preuzimanja dok ga
// izvor nudi; novi sat istog izvora ulazi kao i dosad, a ručni upis za
// obrisani sat uvijek prolazi. Letva i vodostaji su izmišljeni.
func TestObrisanoPreuzetoNeVracaSeUIducemSatu(t *testing.T) {
	ctx := context.Background()
	sat1 := time.Date(2026, 12, 2, 8, 0, 0, 0, models.Zagreb)
	sat2 := sat1.Add(time.Hour)
	sat3 := sat1.Add(2 * time.Hour)

	p := letvaSIzvorom(t, []Redak{
		{Kad: sat1, LevelCm: intPtr(210)},
		{Kad: sat2, LevelCm: intPtr(215)},
	})
	if s := p.u.Preuzmi(ctx, p.st); s.Greska != "" || s.Novih != 2 {
		t.Fatalf("prvo preuzimanje: %+v", s)
	}
	id1 := Ocitanje(p.st, Redak{Kad: sat1}, Podrijetlo).ID
	if err := p.ocitanja.Delete(ctx, id1); err != nil {
		t.Fatal(err)
	}

	// idući sat izvor i dalje nudi obrisani sat1 uz novi sat3
	p.u.Izvori = []Izvor{probniIzvor{naziv: Podrijetlo, redci: []Redak{
		{Kad: sat1, LevelCm: intPtr(210)},
		{Kad: sat2, LevelCm: intPtr(215)},
		{Kad: sat3, LevelCm: intPtr(220)},
	}}}
	if s := p.u.Preuzmi(ctx, p.st); s.Greska != "" || s.Novih != 1 {
		t.Fatalf("drugo preuzimanje: %+v; želim samo sat3 (Novih=1)", s)
	}
	if n := p.broj(t, `SELECT COUNT(*) FROM readings WHERE measured_at = ?`, sat1.UTC()); n != 0 {
		t.Errorf("obrisani sat1 vratio se u bazu (%d)", n)
	}
	if n := p.broj(t, `SELECT COUNT(*) FROM readings WHERE measured_at = ?`, sat3.UTC()); n != 1 {
		t.Errorf("novi sat3 nije upisan (%d)", n)
	}

	// ručni upis za obrisani sat1 uvijek se smije spremiti
	if err := p.ocitanja.Create(ctx, &models.Reading{
		StationID: p.st.ID.String(), MeasuredAt: sat1.UTC(), LevelCm: intPtr(208),
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić",
	}); err != nil {
		t.Fatalf("ručni upis za obrisani sat nije uspio: %v", err)
	}
}
