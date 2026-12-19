package repository

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Čekanje potvrde (izmišljeni brojevi): preuzeta očitanja svaki sat uz
// ispravak −30, pa 12 sati ništa. Uz dokaz da je izvor šutio letva čeka
// potvrdu od prvog očitanja poslije ispada; bez dokaza ne čeka. Letva bez
// ispravka i letva koje nema ne čekaju. Ručno poslije ispada čekanje
// završi.
func TestCekaPotvrdu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ceka.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	readings := NewReadingRepository(baza, rec)
	sp := NewJavniSpremiste(baza, readings)
	ctx := context.Background()
	url := "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID="
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: url + "1", JavniUvoz: true}
	bara := &models.Station{ID: uuid.New(), Code: "bara", Name: "Bara", JavniURL: url + "2", JavniUvoz: true}
	for _, st := range []*models.Station{jezero, bara} {
		if err := NewStationRepository(baza, rec).CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	var preuzeta []models.Reading
	for h := -30; h <= 0; h++ {
		if h > -20 && h < -8 {
			continue
		}
		for _, st := range []*models.Station{jezero, bara} {
			r := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat(h), LevelCm: p(270),
				Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}
			if st == jezero {
				r.SirovoCm = p(300)
			}
			preuzeta = append(preuzeta, r)
		}
	}
	if _, err := sp.Upisi(ctx, preuzeta); err != nil {
		t.Fatal(err)
	}
	ceka := func(opis string, want map[string]time.Time) {
		t.Helper()
		if g, err := readings.CekanjaPotvrde(ctx, sada); err != nil || !maps.EqualFunc(g, want, time.Time.Equal) {
			t.Errorf("%s: čekanja %v (%v), želim %v", opis, g, err, want)
		}
		od, err := readings.CekaPotvrdu(ctx, "jezero", sada)
		if err != nil || !od.Equal(want["jezero"]) {
			t.Errorf("%s: jezero čeka od %v (%v), želim %v", opis, od, err, want["jezero"])
		}
	}
	ceka("bez dokaza", map[string]time.Time{})
	for _, st := range []*models.Station{jezero, bara} {
		if err := sp.ZabiljeziPreuzimanje(ctx, st.ID.String(), models.Preuzimanje{Kad: sat(-12), Zadnje: sat(-20)}); err != nil {
			t.Fatal(err)
		}
	}
	ceka("uz dokaz", map[string]time.Time{"jezero": sat(-8)})
	if od, err := readings.CekaPotvrdu(ctx, "nema-je", sada); err != nil || !od.IsZero() {
		t.Errorf("letva koje nema: %v (%v)", od, err)
	}
	if err := readings.Create(ctx, &models.Reading{StationID: jezero.ID.String(), MeasuredAt: sat(-5), LevelCm: p(275),
		Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	ceka("ručno poslije ispada", map[string]time.Time{})

	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if _, err := readings.CekaPotvrdu(prekinut, "jezero", sada); err == nil {
		t.Error("prekinuto čitanje letve nije javilo grešku")
	}
	if _, err := readings.CekanjaPotvrde(prekinut, sada); err == nil {
		t.Error("prekinuto čitanje letvi nije javilo grešku")
	}
	if _, err := baza.Exec(`DROP TABLE preuzimanja_letve`); err != nil {
		t.Fatal(err)
	}
	if _, err := readings.CekanjaPotvrde(ctx, sada); err == nil {
		t.Error("stanje bez tablice preuzimanja nije javilo grešku")
	}
}
