package prognoza

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Zaključava da dnevne vrijednosti iz operativnih očitanja (prenesene
// prognoze i pričuvni izračun) idu kroz isto sito kao satni lanac: sati
// kvara mjernog uređaja i lažni skok ne ulaze u srednjak dana, a ono što je
// sito izbacilo ne ide u napomene izdanja.
func TestDnevneIzEvidencijeKrozSito(t *testing.T) {
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	dan := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	db := praznaOcitanjaRacuna(t)
	upisi := func(kad time.Time, cm int) {
		t.Helper()
		if _, err := db.Exec(`INSERT OR IGNORE INTO stations VALUES ('v', 'vodograd')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('v', ?, ?, ?)`,
			kad, cm, models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
	}
	for h := range 24 {
		cm := 100
		if h >= 10 && h <= 13 {
			cm = 103 // uređaj u kvaru
		}
		upisi(dan.Add(time.Duration(h)*time.Hour), cm)
		skok := 100
		if h == 5 {
			skok = 600 // lažni skok
		}
		upisi(dan.AddDate(0, 0, 1).Add(time.Duration(h)*time.Hour), skok)
	}
	upisi(dan.AddDate(0, 0, 2).Add(3*time.Hour), 100) // jedan sat ne daje srednjak
	kvar := plato.Kvar{Od: dan.Add(10 * time.Hour), Do: dan.Add(13 * time.Hour), Susjed: &plato.Pomak{}}
	o := &Osvjezivac{Ocitanja: db, Kvarovi: &kvaroviZadani{kvarovi: []plato.Kvar{kvar}}}
	ctx := sBiljeznikomSkokova(sBiljeznikomKvarova(context.Background()))

	got := o.dnevneIzEvidencije(ctx, "vodograd", sada)
	if v, ima := got["2026-12-10"]; !ima || v != 100 {
		t.Errorf("dan s kvarom: %v (ima %v), očekivano 100 bez sati kvara", v, ima)
	}
	if v, ima := got["2026-12-11"]; !ima || v != 100 {
		t.Errorf("dan sa skokom: %v (ima %v), očekivano 100 bez skoka", v, ima)
	}
	if v, ima := got["2026-12-12"]; ima {
		t.Errorf("dan s jednim satom dobio je srednjak %v", v)
	}
	if k := kvaroviIzdanja(ctx); len(k) != 0 {
		t.Errorf("kvarovi iz dnevnih vrijednosti ušli su u napomene izdanja: %+v", k)
	}
	if s := skokoviIzdanja(ctx); len(s) != 0 {
		t.Errorf("skokovi iz dnevnih vrijednosti ušli su u napomene izdanja: %+v", s)
	}
	if v, _ := (bezBiljezenja{context.WithValue(ctx, kljucIznova{}, true)}).Value(kljucIznova{}).(bool); !v {
		t.Error("kontekst bez bilježenja izgubio je ostale vrijednosti")
	}
	if got := (&Osvjezivac{}).dnevneIzEvidencije(ctx, "vodograd", sada); got != nil {
		t.Errorf("bez evidencije: %v", got)
	}
}
