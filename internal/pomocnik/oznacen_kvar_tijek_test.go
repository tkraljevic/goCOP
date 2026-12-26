package pomocnik

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vrijednosti uređaja pod ručnom oznakom kvara ne ulaze u sažetak, promjenu
// ni trend. Ravnica je označena u kvaru od prije 5 sati (kvarA). Brojevi su
// izmišljeni.

// ocitanjaRavnice briše očitanja Ravnice i upisuje zadana: sat prije
// sadOcitanja, izvor i vodostaj.
func (o *okolinaOcitanja) ocitanjaRavnice(t *testing.T, rds ...models.Reading) {
	t.Helper()
	if _, err := o.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, o.ravnica.ID.String()); err != nil {
		t.Fatal(err)
	}
	r := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "cvor-p"))
	for _, rd := range rds {
		rd.StationID = o.ravnica.ID.String()
		if err := r.Create(context.Background(), &rd); err != nil {
			t.Fatal(err)
		}
	}
}

func sUredjaja(satiPrije, cm int) models.Reading {
	return *dobroOcitanje(time.Duration(satiPrije)*time.Hour, cm, models.ReadingSourceImport)
}

func rukom(satiPrije, cm int) models.Reading {
	return *dobroOcitanje(time.Duration(satiPrije)*time.Hour, cm, models.ReadingSourceManual)
}

// ocitanjaIz zove get_readings za zadnja dva dana.
func ocitanjaIz(t *testing.T, iz IzvoriOcitanja) OdgovorOcitanja {
	t.Helper()
	v, err := iz.getReadings(context.Background(), Korisnik{}, json.RawMessage(`{"station":"p-ravnica","days":2}`))
	if err != nil {
		t.Fatal(err)
	}
	return v.(OdgovorOcitanja)
}

// Uređaj je pao na 20 cm, operater ga je označio u kvaru i upisao 330 cm, a
// uređaj i dalje šalje. Na popisu su sva očitanja, a zadnji, najniži,
// promjena i dani u sažetku su bez onih pod oznakom.
func TestSazetakBezOznacenogKvara(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	o.ocitanjaRavnice(t, sUredjaja(32, 300), sUredjaja(26, 305), sUredjaja(8, 310), sUredjaja(4, 20), sUredjaja(3, 20), rukom(2, 330), sUredjaja(1, 20))
	iz := o.izvori(nil)
	iz.Stadij = lazniStadij{k: kvarA}
	out := ocitanjaIz(t, iz)
	if out.Total != 7 || len(out.Readings) != 7 || *out.Readings[0].LevelCm != 20 {
		t.Errorf("popis %d od %d", len(out.Readings), out.Total)
	}
	s := out.Summary
	if s == nil || s.LastInPeriod.LevelCm != 330 || s.PeriodHighest.LevelCm != 330 || s.PeriodLowest.LevelCm != 300 {
		t.Fatalf("sažetak %+v", s)
	}
	if s.Change24hCm == nil || *s.Change24hCm != 10 || s.Trend != trendRaste {
		t.Errorf("tijek %+v", s.TijekJa)
	}
	for _, d := range s.ByDay {
		if d.LowestCm < 300 {
			t.Errorf("dan %+v", d)
		}
	}

	// sve pod oznakom: sažetka nema, a očitanja ostaju na popisu
	o.ocitanjaRavnice(t, sUredjaja(4, 20), sUredjaja(1, 20))
	if out := ocitanjaIz(t, iz); out.Summary != nil || len(out.Readings) != 2 {
		t.Errorf("sve označeno: %+v", out.Summary)
	}

	// kvar koji je program samo prepoznao (B) ostaje u sažetku
	iz.Stadij = lazniStadij{k: kvarB}
	if out := ocitanjaIz(t, iz); out.Summary == nil || out.Summary.LastInPeriod.LevelCm != 20 {
		t.Errorf("nepotvrđen kvar: %+v", out.Summary)
	}
}

// Zadnje je ručno, a uređaj je prije njega bio pod oznakom: get_station
// promjenu i trend računa iz očitanja uređaja prije oznake.
func TestTijekLetveBezOznacenogKvara(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	o.ocitanjaRavnice(t, sUredjaja(27, 340), sUredjaja(13, 342), sUredjaja(7, 345), sUredjaja(4, 20), sUredjaja(1, 20), rukom(0, 470))
	iz := o.izvori(nil)
	iz.Stadij = lazniStadij{k: kvarA}
	l := ravnicaIz(t, iz).Latest
	if l == nil || l.LevelCm != 470 || l.Change24hCm == nil || *l.Change24hCm != 5 || l.Trend != trendRaste {
		t.Fatalf("zadnje i tijek %+v", l)
	}
	iz.Stadij = nil
	if l := ravnicaIz(t, iz).Latest; l == nil || l.Trend != trendPada {
		t.Errorf("bez oznake %+v", l)
	}
}
