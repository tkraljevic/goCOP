package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Napomena nacrta uz vodostaj (Odluke (23. 12. 2026.)) sprema se uz akt,
// čita se natrag i prelazi razmjenom na drugo računalo. Akt je izmišljen.
func TestNapomenaVodostajaAktaSeSprema(t *testing.T) {
	a, b := noviCvor(t, "cvor-a"), noviCvor(t, "cvor-b")
	cm := 390
	kad := time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)
	akt := models.Akt{ID: "akt-napomena", Sektor: "B", AreaID: 16, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		StationID: osnovaLetva.String(), StationName: "Proba", VodostajCm: &cm, VodostajKad: kad, Vrijedi: kad, Status: models.AktNacrt,
		IzradenoAt: kad, CreatedAt: kad, UpdatedAt: kad,
		VodostajNapomena: "Vodostaj u aktu nije potvrđen: mjerni uređaj je vjerojatno u kvaru."}
	nuzno(t, NewAktiRepository(a.db, a.rec).SaveAkt(ctxRaz, &akt))
	for _, n := range []*cvor{a, b} {
		if n == b {
			posalji(t, a, b)
		}
		g, err := NewAktiRepository(n.db, n.rec).GetAkt(ctxRaz, akt.ID)
		if err != nil || g == nil || g.VodostajNapomena != akt.VodostajNapomena {
			t.Errorf("%s: napomena %+v %v", n.ime, g, err)
		}
	}
	// izmjena bez napomene je briše
	akt.VodostajNapomena, akt.UpdatedAt = "", kad.Add(time.Minute)
	nuzno(t, NewAktiRepository(a.db, a.rec).SaveAkt(ctxRaz, &akt))
	posalji(t, a, b)
	if g, err := NewAktiRepository(b.db, b.rec).GetAkt(ctxRaz, akt.ID); err != nil || g.VodostajNapomena != "" {
		t.Errorf("napomena nije obrisana: %+v %v", g, err)
	}
}
