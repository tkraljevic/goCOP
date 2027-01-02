package web

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Sadašnji vodostaj u povijesti letve traži se istim čitanjem kao u alatu
// za letvu (ReadingService.ZadnjeZaStadij), a ne samo među zadnjih 20
// očitanja. Letva i brojke su izmišljene.

// letvaSTemperaturom je letva Tihovo s ručnim vodostajem 275 cm (kad
// sVodostajem) i iza njega n očitanja uređaja samo s temperaturom vode,
// svakih deset minuta.
func letvaSTemperaturom(t *testing.T, n int, sVodostajem bool) (*Server, models.Station, time.Time) {
	t.Helper()
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "tihovo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	postaje := repository.NewStationRepository(baza, rec)
	rr := repository.NewReadingRepository(baza, rec)
	st := models.Station{ID: uuid.New(), Code: "p-tihovo", Name: "Tihovo"}
	if err := postaje.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 3, 6, 7, 0, 0, 0, models.Zagreb).UTC()
	if sVodostajem {
		if err := rr.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: new(275),
			Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	var temp []models.Reading
	for i := 1; i <= n; i++ {
		temp = append(temp, models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.Add(time.Duration(i) * 10 * time.Minute),
			TempC: new(6.5), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
	}
	if len(temp) > 0 {
		if _, err := rr.ImportBatch(ctx, temp); err != nil {
			t.Fatal(err)
		}
	}
	h := NewStationsHandler(service.NewStationService(postaje, nil, nil), nil)
	h.SetReadingService(service.NewReadingService(rr, postaje, nil, nil, nil))
	return &Server{stationsH: h}, st, kad
}

// Kandidati za zadnji vodostaj: očitanja bez vodostaja preskaču se, a
// popis staje na prvom ručnom.
func TestDoPrvogRucnogZaStadij(t *testing.T) {
	kad := time.Date(2026, 3, 6, 7, 0, 0, 0, models.Zagreb)
	ocitanja := []models.Reading{
		{LevelCm: new(281), MeasuredAt: kad, Source: models.ReadingSourceImport},
		{TempC: new(6.5), MeasuredAt: kad.Add(-10 * time.Minute), Source: models.ReadingSourceImport},
		{LevelCm: new(275), MeasuredAt: kad.Add(-20 * time.Minute), Source: models.ReadingSourceManual},
		{LevelCm: new(270), MeasuredAt: kad.Add(-30 * time.Minute), Source: models.ReadingSourceImport},
	}
	k := doPrvogRucnogZaStadij(ocitanja)
	if len(k) != 2 || *k[0].LevelCm != 281 || *k[1].LevelCm != 275 {
		t.Errorf("kandidati: %+v", k)
	}
}

// 25 očitanja samo s temperaturom iza vodostaja: vodostaj se nađe, s
// vremenom kad je izmjeren, i na putu do get_history.
func TestZadnjeOcitanjeIzaTemperatura(t *testing.T) {
	s, st, kad := letvaSTemperaturom(t, 25, true)
	v, _, err := zadnjeOcitanje(context.Background(), s.stationsH, st)
	if err != nil || v == nil || v.Cm != 275 || !v.Kad.Equal(kad) || v.Izvor != "očitanja" {
		t.Fatalf("vodostaj iza 25 očitanja temperature: %+v, %v; želim 275 cm iz %v", v, err, kad)
	}
	p, err := s.PovijestPomocnika().Povijest(context.Background(), st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada == nil || p.Sada.Cm != 275 || !p.Sada.Kad.Equal(kad) || p.SadaNapomena != "" {
		t.Errorf("povijest: sada %+v, napomena %q, %v", p.Sada, p.SadaNapomena, err)
	}
}

// Letva koja vodostaja stvarno nema: nema ni sadašnjeg vodostaja, a nema
// ni napomene o čitanju.
func TestZadnjeOcitanjeLetvaBezVodostaja(t *testing.T) {
	s, st, _ := letvaSTemperaturom(t, 25, false)
	if v, napomena, err := zadnjeOcitanje(context.Background(), s.stationsH, st); v != nil || napomena != "" || err != nil {
		t.Fatalf("letva bez vodostaja: %+v, %q, %v", v, napomena, err)
	}
	p, err := s.PovijestPomocnika().Povijest(context.Background(), st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada != nil || p.SadaNapomena != "" {
		t.Errorf("povijest: sada %+v, napomena %q, %v", p.Sada, p.SadaNapomena, err)
	}
}

// Greška čitanja ne izgleda kao da vodostaja nema: zadnjeOcitanje je
// vraća, a uz povijest stoji napomena (unread_note).
func TestZadnjeOcitanjeGreskaCitanja(t *testing.T) {
	s, st, _ := letvaSTemperaturom(t, 0, true)
	zatvorena, err := db.OpenDB(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	s.stationsH.readingService = service.NewReadingService(repository.NewReadingRepository(zatvorena, nil), nil, nil, nil, nil)
	if v, _, err := zadnjeOcitanje(context.Background(), s.stationsH, st); v != nil || err == nil {
		t.Fatalf("greška čitanja: %+v, %v; želim grešku", v, err)
	}
	p, err := s.PovijestPomocnika().Povijest(context.Background(), st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada != nil || p.SadaNapomena != napomenaNeprocitanihOcitanja {
		t.Errorf("povijest uz grešku čitanja: sada %+v, napomena %q, %v", p.Sada, p.SadaNapomena, err)
	}
}
