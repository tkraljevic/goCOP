package pomocnik

import (
	"context"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj izvan računa (Odluke (19. 12. 2026.)): procjena iza zadnjeg
// ručnog na Ravnici stoji u popisu očitanja s vrstom i bez stadija, a
// sažetak, zadnji vodostaj letve i zadnja očitanja idu iz pouzdanog (420).
// Brojevi su izmišljeni.
func TestProcjenaBezStadijaUPomocniku(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	if err := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test")).Create(context.Background(), &models.Reading{
		StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour), LevelCm: new(700),
		Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaProcjena}); err != nil {
		t.Fatal(err)
	}
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())

	r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica"}`)
	if len(r.Readings) == 0 || *r.Readings[0].LevelCm != 700 || r.Readings[0].Threshold != "" ||
		r.Readings[0].NoteKind != models.NazivVrsteBiljeske(models.BiljeskaProcjena) {
		t.Errorf("procjena u popisu %+v", r.Readings)
	}
	if r.Summary == nil || r.Summary.LastInPeriod.LevelCm != 420 || r.Summary.PeriodHighest.LevelCm != 420 {
		t.Errorf("sažetak %+v", r.Summary)
	}
	if l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`); l.Latest == nil || l.Latest.LevelCm == nil || *l.Latest.LevelCm != 420 {
		t.Errorf("zadnji vodostaj letve %+v", l.Latest)
	}
	z := pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{}`)
	for _, x := range z.Stations {
		if x.Code == "p-ravnica" && (*x.LevelCm != 420 || x.Threshold != pragStadija(models.PhaseRegular)) {
			t.Errorf("zadnja očitanja: Ravnica %+v", x)
		}
	}
}

// Voda preko letve u pomoćniku ima stadij i stoji kao zadnji vodostaj
// letve, a sažetak razdoblja i dalje je samo iz vodostaja u računu.
func TestVodaPrekoLetveUPomocniku(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	if err := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test")).Create(context.Background(), &models.Reading{
		StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour), LevelCm: new(700),
		Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaIznad}); err != nil {
		t.Fatal(err)
	}
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica"}`)
	if len(r.Readings) == 0 || *r.Readings[0].LevelCm != 700 || r.Readings[0].Threshold == "" || r.Summary == nil || r.Summary.LastInPeriod.LevelCm != 420 {
		t.Errorf("voda preko letve u popisu %+v, sažetak %+v", r.Readings, r.Summary)
	}
	if l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`); l.Latest == nil || l.Latest.LevelCm == nil || *l.Latest.LevelCm != 700 {
		t.Errorf("zadnji vodostaj letve %+v", l.Latest)
	}
}
