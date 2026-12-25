package repository

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Preuzimanje uz vodostaje letve dobiva i trenutke ručnih očitanja koja za
// ispravak više ne vrijede, samo iz razdoblja i samo svoje letve, i to kad
// je letva uopće ispravljana. Letve i brojevi su izmišljeni.
func TestVodostajiPonistenaRucna(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ponistena.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "cvor-a")
	stations, readings, ctx := NewStationRepository(baza, rec), NewReadingRepository(baza, rec), context.Background()
	sp := NewJavniSpremiste(baza, readings)
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero"}
	druga := &models.Station{ID: uuid.New(), Code: "druga", Name: "Druga"}
	for _, st := range []*models.Station{jezero, druga} {
		if err := stations.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	sada := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	rucno := func(st *models.Station, h int, kakvoca string) uuid.UUID {
		rd := &models.Reading{StationID: st.ID.String(), MeasuredAt: sat(h), LevelCm: p(312), Source: models.ReadingSourceManual, Quality: kakvoca}
		if err := readings.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		return rd.ID
	}
	for _, id := range []uuid.UUID{rucno(jezero, -30, ""), rucno(jezero, -8, ""), rucno(druga, -7, "")} {
		if err := readings.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	rucno(jezero, -5, models.QualityUncertain)
	zadnje := rucno(jezero, -3, "")
	ponistena := func() []time.Time {
		t.Helper()
		v, err := sp.Vodostaji(ctx, jezero.ID.String(), sat(-10), sat(0))
		if err != nil {
			t.Fatal(err)
		}
		var out []time.Time
		for _, o := range v {
			if o.Ponisteno {
				out = append(out, o.Kad)
			}
		}
		return out
	}
	if v := ponistena(); len(v) != 0 {
		t.Errorf("letva bez ispravka: %v", v)
	}
	if _, err := sp.Upisi(ctx, []models.Reading{{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-4), LevelCm: p(312), SirovoCm: p(355),
		Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	if v := ponistena(); len(v) != 2 || !v[0].Equal(sat(-5)) || !v[1].Equal(sat(-8)) {
		t.Errorf("poništena ručna: %v, želim nepouzdano pa obrisano", v)
	}

	// ručnom iz trećeg sata ispravljeno je vrijeme dvaput: stara vremena ne
	// vrijede, a novo da; vraćeno na prvo, ne vrijede ostala
	premjesti := func(id uuid.UUID, h int) {
		t.Helper()
		rd, err := readings.Get(ctx, id)
		if err != nil || rd == nil {
			t.Fatalf("ručno: %v", err)
		}
		rd.MeasuredAt = sat(h)
		if err := readings.Update(ctx, rd); err != nil {
			t.Fatal(err)
		}
	}
	premjesti(zadnje, -2)
	premjesti(zadnje, -1)
	if v := ponistena(); !slices.EqualFunc(v, []time.Time{sat(-5), sat(-8), sat(-3), sat(-2)}, time.Time.Equal) {
		t.Errorf("ispravljeno vrijeme: %v", v)
	}
	premjesti(zadnje, -3)
	if v := ponistena(); !slices.EqualFunc(v, []time.Time{sat(-5), sat(-8), sat(-2), sat(-1)}, time.Time.Equal) {
		t.Errorf("vrijeme vraćeno na prvo: %v", v)
	}
	// obrisano poslije ispravka vremena: ne vrijedi nijedno
	if err := readings.Delete(ctx, zadnje); err != nil {
		t.Fatal(err)
	}
	if v := ponistena(); !slices.EqualFunc(v, []time.Time{sat(-5), sat(-8), sat(-3), sat(-2), sat(-1)}, time.Time.Equal) {
		t.Errorf("obrisano poslije ispravka vremena: %v", v)
	}

	// greške: vrijeme koje se ne da pročitati i baza bez tablice
	greska := func(sto, upit string) {
		t.Helper()
		if _, err := baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
		if _, err := sp.Vodostaji(ctx, jezero.ID.String(), sat(-10), sat(0)); err == nil {
			t.Errorf("%s: bez greške", sto)
		}
	}
	greska("krivo vrijeme", `UPDATE record_versions SET payload = json_set(payload, '$.measured_at', 'jučer') WHERE entity = 'readings' AND archived = 1`)
	greska("bez vremena", `UPDATE record_versions SET payload = json_remove(payload, '$.measured_at') WHERE entity = 'readings' AND archived = 1`)
	greska("bez knjige", `ALTER TABLE record_versions RENAME COLUMN payload TO sadrzaj`)
	greska("bez stupca", `ALTER TABLE readings RENAME COLUMN created_at TO nastalo`)
}
