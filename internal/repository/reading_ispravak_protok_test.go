package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Letva, krivulja, vodostaji i protoci u ovim testovima su izmišljeni.

// izmisljenaKrivulja: Q = 80·H + 20 (H u metrima) od 100 do 300 cm, vrijedi
// od 1. 1. 2026.
func izmisljenaKrivulja() []models.HQKrivulja {
	return []models.HQKrivulja{{Letva: "izmisljena", VrijediOd: "2026-01-01", Odsjecci: []models.HQOdsjecak{
		{OdCm: 100, DoCm: 300, Oblik: models.OblikPolinom, P2: 80, P3: 20}}}}
}

// probaProtoka je baza s jednom letvom i upisom preuzetih očitanja.
type probaProtoka struct {
	t        *testing.T
	readings *ReadingRepository
	letva    string
	kad      time.Time
}

func novaProbaProtoka(t *testing.T) *probaProtoka {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "protok.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	st := &models.Station{ID: uuid.New(), Code: "izmisljena", Name: "Izmišljena"}
	if err := NewStationRepository(baza, rec).CreateStation(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	return &probaProtoka{t: t, readings: NewReadingRepository(baza, rec), letva: st.ID.String(),
		kad: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}
}

// upisi upiše preuzeto očitanje s vodostajem i protokom.
func (p *probaProtoka) upisi(cm int, sirovo *int, q *float64, metoda, biljeska string) models.Reading {
	p.t.Helper()
	p.kad = p.kad.Add(time.Hour)
	rd := models.Reading{ID: uuid.New(), StationID: p.letva, MeasuredAt: p.kad, LevelCm: &cm, SirovoCm: sirovo,
		FlowM3s: q, FlowMethod: metoda, FlowNote: biljeska, Source: models.ReadingSourceImport, Origin: "izmisljeni-izvor"}
	if _, err := p.readings.ImportBatch(context.Background(), []models.Reading{rd}); err != nil {
		p.t.Fatal(err)
	}
	return rd
}

func (p *probaProtoka) ispravi(i ...models.IspravljenoOcitanje) {
	p.t.Helper()
	if err := p.readings.IspraviTelemetriju(context.Background(), i, izmisljenaKrivulja()); err != nil {
		p.t.Fatal(err)
	}
}

func (p *probaProtoka) procitaj(id uuid.UUID) *models.Reading {
	p.t.Helper()
	rd, err := p.readings.Get(context.Background(), id)
	if err != nil || rd == nil {
		p.t.Fatalf("očitanje %s: %v", id, err)
	}
	return rd
}

func pokQ(v float64) *float64 { return &v }
func pokCm(v int) *int        { return &v }

// ispisQ je protok za poruku testa.
func ispisQ(q *float64) any {
	if q == nil {
		return "bez protoka"
	}
	return *q
}

// Protok koji je goCOP izračunao krivuljom računa se ponovno iz ispravljenog
// vodostaja, u istoj verziji kao i vodostaj.
func TestIspravakRacunaProtokIzIspravljenogVodostaja(t *testing.T) {
	p := novaProbaProtoka(t)
	// uređaj 150 cm, protok iz naše krivulje 140 m³/s
	rd := p.upisi(150, nil, pokQ(140), models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje)
	p.ispravi(models.IspravljenoOcitanje{ID: rd.ID, LevelCm: 125, SirovoCm: pokCm(150), PomakCm: -25})

	r := p.procitaj(rd.ID)
	if *r.LevelCm != 125 || r.FlowM3s == nil || *r.FlowM3s != 120 {
		t.Fatalf("vodostaj %d, protok %v, želim 125 cm i 120 m³/s", *r.LevelCm, ispisQ(r.FlowM3s))
	}
	if r.FlowMethod != models.FlowMethodKrivulja || r.FlowNote != models.BiljeskaNaseKrivulje {
		t.Errorf("način %q, bilješka %q", r.FlowMethod, r.FlowNote)
	}
	var verzija int
	if err := p.readings.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`,
		EntityReadings, rd.ID.String()).Scan(&verzija); err != nil || verzija != 2 {
		t.Errorf("verzija: %d (%v), želim upis i jedan ispravak", verzija, err)
	}

	// očitanje bez protoka dobije ga kao pri preuzimanju
	bez := p.upisi(200, nil, nil, "", "")
	p.ispravi(models.IspravljenoOcitanje{ID: bez.ID, LevelCm: 175, SirovoCm: pokCm(200), PomakCm: -25})
	if r := p.procitaj(bez.ID); r.FlowM3s == nil || *r.FlowM3s != 160 || r.FlowNote != models.BiljeskaNaseKrivulje {
		t.Errorf("bez protoka: %v, %q", ispisQ(r.FlowM3s), r.FlowNote)
	}
}

// Kad je ispravljeni vodostaj izvan raspona krivulje, naš protok se briše,
// kao i pri preuzimanju.
func TestIspravakIzvanRasponaBriseNasProtok(t *testing.T) {
	p := novaProbaProtoka(t)
	rd := p.upisi(110, nil, pokQ(108), models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje)
	p.ispravi(models.IspravljenoOcitanje{ID: rd.ID, LevelCm: 85, SirovoCm: pokCm(110), PomakCm: -25})
	if r := p.procitaj(rd.ID); *r.LevelCm != 85 || r.FlowM3s != nil || r.FlowMethod != "" || r.FlowNote != "" {
		t.Errorf("vodostaj %d, protok %v, način %q, bilješka %q", *r.LevelCm, ispisQ(r.FlowM3s), r.FlowMethod, r.FlowNote)
	}
}

// Protok koji je dao izvor uz neispravljenu vrijednost uređaja zamijeni se
// našim iz ispravljenog vodostaja, a protok izvora ostaje u bilješci (Odluke
// (5. 12. 2026.)). Kad krivulja to ne može, protok izvora ostaje uz bilješku.
func TestIspravakProtokaIzvora(t *testing.T) {
	p := novaProbaProtoka(t)
	zamijeni := p.upisi(150, nil, pokQ(163.7), models.FlowMethodKrivulja, "krivulja izmišljene službe")
	ostaje := p.upisi(110, nil, pokQ(97.4), "", "")
	p.ispravi(models.IspravljenoOcitanje{ID: zamijeni.ID, LevelCm: 125, SirovoCm: pokCm(150), PomakCm: -25},
		models.IspravljenoOcitanje{ID: ostaje.ID, LevelCm: 85, SirovoCm: pokCm(110), PomakCm: -25})

	r := p.procitaj(zamijeni.ID)
	if r.FlowM3s == nil || *r.FlowM3s != 120 || !models.ProtokIzNaseKrivulje(r.FlowMethod, r.FlowNote) {
		t.Errorf("zamijenjen: protok %v, način %q, bilješka %q", ispisQ(r.FlowM3s), r.FlowMethod, r.FlowNote)
	}
	if q := models.ProtokIzvora(r.FlowM3s, r.FlowMethod, r.FlowNote); q == nil || *q != 163.7 {
		t.Errorf("protok izvora iz bilješke: %v (%q)", ispisQ(q), r.FlowNote)
	}
	r = p.procitaj(ostaje.ID)
	if r.FlowM3s == nil || *r.FlowM3s != 97.4 || r.FlowNote != models.BiljeskaNeispravljenogUredjaja {
		t.Errorf("ostaje: protok %v, bilješka %q", ispisQ(r.FlowM3s), r.FlowNote)
	}
	if got := models.OpisProtoka(r.FlowMethod, r.FlowNote); got != "kako ga je dao izvor, uz neispravljenu vrijednost uređaja" {
		t.Errorf("opis protoka koji ostaje: %q", got)
	}

	// novi ispravak: zamijenjen se računa ponovno, protok izvora ostaje u
	// bilješci; vodostaj izvan raspona vraća protok izvora uz bilješku
	p.ispravi(models.IspravljenoOcitanje{ID: zamijeni.ID, LevelCm: 100, SirovoCm: pokCm(150), PomakCm: -50})
	r = p.procitaj(zamijeni.ID)
	if q := models.ProtokIzvora(r.FlowM3s, r.FlowMethod, r.FlowNote); r.FlowM3s == nil || *r.FlowM3s != 100 || q == nil || *q != 163.7 {
		t.Errorf("drugi ispravak: protok %v, bilješka %q", ispisQ(r.FlowM3s), r.FlowNote)
	}
	p.ispravi(models.IspravljenoOcitanje{ID: zamijeni.ID, LevelCm: 75, SirovoCm: pokCm(150), PomakCm: -75})
	if r := p.procitaj(zamijeni.ID); r.FlowM3s == nil || *r.FlowM3s != 163.7 || r.FlowNote != models.BiljeskaNeispravljenogUredjaja {
		t.Errorf("izvan raspona: protok %v, bilješka %q", ispisQ(r.FlowM3s), r.FlowNote)
	}
}

// Kad ispravak prestane, vodostaj je opet vrijednost uređaja, pa vrijedi
// protok izvora: zamijenjeni se vraća, a bilješka uz onaj koji je ostao briše.
func TestIspravakPrestajeVracaProtokIzvora(t *testing.T) {
	p := novaProbaProtoka(t)
	zamijenjen := p.upisi(150, nil, pokQ(163.7), models.FlowMethodKrivulja, "krivulja izmišljene službe")
	ostao := p.upisi(110, nil, pokQ(97.4), models.FlowMethodKrivulja, "krivulja izmišljene službe")
	p.ispravi(models.IspravljenoOcitanje{ID: zamijenjen.ID, LevelCm: 125, SirovoCm: pokCm(150), PomakCm: -25},
		models.IspravljenoOcitanje{ID: ostao.ID, LevelCm: 85, SirovoCm: pokCm(110), PomakCm: -25})
	if r := p.procitaj(ostao.ID); r.FlowNote != "krivulja izmišljene službe; "+models.BiljeskaNeispravljenogUredjaja {
		t.Fatalf("bilješka uz protok koji ostaje: %q", r.FlowNote)
	}

	p.ispravi(models.IspravljenoOcitanje{ID: zamijenjen.ID, LevelCm: 150}, models.IspravljenoOcitanje{ID: ostao.ID, LevelCm: 110})
	if r := p.procitaj(zamijenjen.ID); r.FlowM3s == nil || *r.FlowM3s != 163.7 || models.ProtokIzNaseKrivulje(r.FlowMethod, r.FlowNote) {
		t.Errorf("zamijenjen nakon ispravka: protok %v, način %q, bilješka %q", ispisQ(r.FlowM3s), r.FlowMethod, r.FlowNote)
	}
	if r := p.procitaj(ostao.ID); r.FlowM3s == nil || *r.FlowM3s != 97.4 || r.FlowNote != "krivulja izmišljene službe" {
		t.Errorf("ostao nakon ispravka: protok %v, bilješka %q", ispisQ(r.FlowM3s), r.FlowNote)
	}
}
