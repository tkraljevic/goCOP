package pomocnik

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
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

	// kvar koji je program prepoznao (B) također se izostavlja iz sažetka
	iz.Stadij = lazniStadij{k: kvarB}
	if out := ocitanjaIz(t, iz); out.Summary != nil || out.FaultExcluded != 2 || len(out.Readings) != 2 {
		t.Errorf("nepotvrđen kvar: %+v", out)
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
	if l == nil || l.LevelCm == nil || *l.LevelCm != 470 || l.Change24hCm == nil || *l.Change24hCm != 5 || l.Trend != trendRaste {
		t.Fatalf("zadnje i tijek %+v", l)
	}
	iz.Stadij = nil
	if l := ravnicaIz(t, iz).Latest; l == nil || l.Trend != trendPada {
		t.Errorf("bez oznake %+v", l)
	}
}

// Najviši, najniži, zadnji i dnevni vodostaji u sažetku razdoblja izostavljaju
// i sate prepoznatog kvara i čekanja ručnog očitanja (B), dok ručna očitanja
// ulaze uvijek. U odgovoru piše koliko ih je izostavljeno; kad su sve
// vrijednosti iz kvara, ne piše da očitanja nema, a bez kvara odgovor ostaje
// isti do slova.
func TestSazetakBezSatiKvara(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	o.ocitanjaRavnice(t,
		sUredjaja(32, 300),
		sUredjaja(26, 305),
		sUredjaja(8, 310),
		sUredjaja(4, 900), // sat prepoznatog kvara (B) — najviši lažni skok
		sUredjaja(3, 10),  // sat prepoznatog kvara (B) — najniži lažni pad
		rukom(2, 325),     // ručno usred kvara ulazi uvijek
	)
	iz := o.izvori(nil)
	iz.Stadij = lazniStadij{k: kvarB}
	out := ocitanjaIz(t, iz)
	if out.Summary == nil || out.Summary.PeriodHighest.LevelCm != 325 || out.Summary.PeriodLowest.LevelCm != 300 || out.Summary.LastInPeriod.LevelCm != 325 {
		t.Fatalf("sažetak uz prepoznat kvar: %+v", out.Summary)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if n, _ := m["fault_excluded"].(float64); int(n) != 2 {
		t.Errorf("fault_excluded = %v, očekivano 2 (JSON: %s)", m["fault_excluded"], b)
	}
	if !containsAll(out.Note, "2 očitanja", "kvaru") {
		t.Errorf("napomena uz izostavljena očitanja: %q", out.Note)
	}

	// Sve vrijednosti iz kvara (B): nema sažetka, ali ne piše da očitanja nema
	o.ocitanjaRavnice(t, sUredjaja(4, 900), sUredjaja(1, 10))
	out = ocitanjaIz(t, iz)
	if out.Summary != nil || len(out.Readings) != 2 {
		t.Fatalf("sve u kvaru: summary=%+v readings=%d", out.Summary, len(out.Readings))
	}
	if !containsAll(out.Note, "2", "kvaru") || containsAny(out.Note, "Nema očitanja", "nema očitanja") {
		t.Errorf("napomena kad su sve vrijednosti iz kvara: %q", out.Note)
	}

	// Čekanje ručnog očitanja (B) također se izostavlja iz sažetka
	kvarCeka := service.NovaProvjeraKvara(nil, nil, cekanjeZaTest{od: sadOcitanja.Add(-5 * time.Hour)}).Trenutno(context.Background(), &models.Station{Code: "p-ravnica"}, sadOcitanja.Add(-5*time.Hour))
	iz.Stadij = lazniStadij{k: kvarCeka}
	o.ocitanjaRavnice(t, sUredjaja(8, 310), sUredjaja(2, 950), rukom(1, 320))
	out = ocitanjaIz(t, iz)
	if out.Summary == nil || out.Summary.PeriodHighest.LevelCm != 320 || !containsAll(out.Note, "1 očitanje", "kvaru") {
		t.Errorf("čekanje ručnog: summary=%+v note=%q", out.Summary, out.Note)
	}

	// Kvar neprovjeren (C): napomena kaže da kvar nije provjeren
	iz.Stadij = lazniStadij{k: kvarC}
	out = ocitanjaIz(t, iz)
	if !containsAll(out.Note, "nije provjeren") {
		t.Errorf("neprovjeren kvar mora javiti u napomeni: %q", out.Note)
	}

	// Razdoblje bez kvara: odgovor ostaje isti do slova (bez fault_excluded i bez dodatne napomene)
	o.ocitanjaRavnice(t, sUredjaja(8, 310), sUredjaja(2, 320))
	iz.Stadij = lazniStadij{k: service.KvarIz(nil, false, service.UredjajLetve{})}
	bCisto, err := json.Marshal(ocitanjaIz(t, iz))
	if err != nil {
		t.Fatal(err)
	}
	wantCisto := `{"station":{"id":"` + o.ravnica.ID.String() + `","code":"p-ravnica","name":"Ravnica","water":"Ravna"},` +
		`"from":"2026-03-08T09:00:00+01:00","to":"2026-03-10T09:00:00+01:00","total":2,"truncated":false,` +
		`"summary":{"last_in_period":{"level_cm":320,"at":"2026-03-10T07:00:00+01:00"},` +
		`"period_highest":{"level_cm":320,"at":"2026-03-10T07:00:00+01:00"},` +
		`"period_lowest":{"level_cm":310,"at":"2026-03-10T01:00:00+01:00"},` +
		`"change_24h_unknown":"nema očitanja istog izvora od 20 do 28 sati prije zadnjeg",` +
		`"trend":"raste","trend_basis":"+10 cm u 6 h (od 10. 3. u 01:00, preuzeta očitanja)",` +
		`"by_day":[{"date":"2026-03-10","first_cm":310,"last_cm":320,"lowest_cm":310,"highest_cm":320}]},` +
		`"readings":[{"at":"2026-03-10T07:00:00+01:00","level_cm":320,"source":"telemetrija","origin":"hdv.voda.hr","quality":"izmjereno","threshold_reached":"prag pripremnog stanja"},` +
		`{"at":"2026-03-10T01:00:00+01:00","level_cm":310,"source":"telemetrija","origin":"hdv.voda.hr","quality":"izmjereno","threshold_reached":"prag pripremnog stanja"}]}`
	if string(bCisto) != wantCisto {
		t.Errorf("razdoblje bez kvara se promijenilo:\ndobiveno: %s\nočekivano: %s", bCisto, wantCisto)
	}
}

type cekanjeZaTest struct{ od time.Time }

func (c cekanjeZaTest) CekanjeRucnog(context.Context, string, time.Time) (models.CekanjeRucnog, error) {
	return models.CekanjeRucnog{Od: c.od, Stanje: models.CekaDrugoRucno}, nil
}

func containsAll(s string, dijelovi ...string) bool {
	for _, d := range dijelovi {
		if !containsAny(s, d) {
			return false
		}
	}
	return true
}

func containsAny(s string, dijelovi ...string) bool {
	for _, d := range dijelovi {
		for i := 0; i+len(d) <= len(s); i++ {
			if s[i:i+len(d)] == d {
				return true
			}
		}
	}
	return false
}
