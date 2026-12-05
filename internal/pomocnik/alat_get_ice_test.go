package pomocnik

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
)

// stanjeLedaProbe je izmišljena procjena: 10 dana do danas po −4 °C, pa
// prognoza od 8 dana po −6 °C; Batina ima upisan ledohod, Mohács je
// uzvodna postaja, a Ilok nema temperatura
func stanjeLedaProbe() StanjeLeda {
	p := led.ZadanePostavke()
	danas := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	var dani []led.Dan
	for d := -9; d <= 7; d++ {
		t := -4.0
		if d > 0 {
			t = -6
		}
		dani = append(dani, led.Dan{Datum: danas.AddDate(0, 0, d), Temp: t, Prognoza: d >= 0})
	}
	return StanjeLeda{Postavke: p,
		Stanja:   led.Izracunaj(p, map[string][]led.Dan{"batina": dani, "mohacs": dani}, danas),
		Opazanja: map[string]string{"batina": "Zadnje opažanje na letvi: ledohod, 30 % površine, 9. 12. u 7:15 (Ana Anić)."}}
}

// get_ice: postaje kao stranica Prognoze › Led, izbor jedne postaje,
// poruka kad procjene nema
func TestGetIce(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPrognoza{led: stanjeLedaProbe()}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorLeda](t, s, k, "get_ice", `{}`)
	if len(out.Stations) != 8 || out.Message != "" || out.Season != "1. 12. – 31. 3." || out.Thresholds.WatchFDD != 20 ||
		out.Thresholds.WatchDaysLead != 3 || out.Thresholds.AlarmFDD != 100 || !strings.Contains(out.Explained, "Open-Meteo") {
		t.Fatalf("odgovor: %+v", out)
	}
	moh, bat, ilok := out.Stations[0], out.Stations[2], out.Stations[5]
	// zbroj: 10 dana po 4 = 40, pa 7 dana po 6 = 82 na kraju
	if bat.Code != "batina" || !bat.HasToday || bat.Today != "2026-12-10" || *bat.FDD != 40 || bat.State != led.Razredi[2].Naziv ||
		!strings.HasPrefix(bat.Sentence, procjenaLeda) || *bat.IcePct != 45 || *bat.IceCoverPct != 3 || *bat.MaxFDD != 82 || bat.MaxFDDDay != "2026-12-17" ||
		bat.MaxState != led.Razredi[3].Naziv || !bat.Watch || bat.WatchFrom != "2026-12-10" || bat.Alarm || !bat.ColdAhead ||
		!strings.Contains(bat.Observation, "ledohod") {
		t.Errorf("Batina: %+v", bat)
	}
	if len(bat.States) != 5 || bat.States[0].FromFDD != 0 || *bat.States[0].ToFDD != 10 || bat.States[4].FromFDD != 100 ||
		bat.States[4].ToFDD != nil {
		t.Errorf("stanja: %+v", bat.States)
	}
	// šest dana unatrag, danas i sedam dana prognoze
	if len(bat.Days) != 14 || bat.Days[0].Date != "2026-12-04" || bat.Days[0].Forecast || bat.Days[13].FDD != 82 ||
		bat.Days[13].TempC != -6 || !bat.Days[13].Forecast {
		t.Errorf("dani: %+v", bat.Days)
	}
	if !moh.Upstream || moh.IcePct != nil || moh.IceCoverPct != nil || moh.Observation != "" || *moh.FDD != 40 {
		t.Errorf("Mohács: %+v", moh)
	}
	if ilok.HasToday || ilok.FDD != nil || ilok.MaxFDD != nil || ilok.State != "" || ilok.Days != nil || ilok.IcePct != nil {
		t.Errorf("Ilok bez temperatura: %+v", ilok)
	}
	// bez današnjih temperatura zbroja nema u JSON-u, a ne piše 0
	b, err := json.Marshal(ilok)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "fdd_today") || strings.Contains(string(b), "max_fdd_8_days") {
		t.Errorf("Ilok u JSON-u: %s", b)
	}
	if b, err = json.Marshal(bat); err != nil || !strings.Contains(string(b), `"fdd_today":40`) || out.ForecastDays != 8 {
		t.Errorf("Batina u JSON-u: %s, dana prognoze %d", b, out.ForecastDays)
	}

	// jedna postaja: šifra ili ime bez kvačica
	for _, ulaz := range []string{`{"station":"donji-miholjac"}`, `{"station":"donji miholjac"}`, `{"station":"ALJMAS"}`} {
		if out := pozovi[OdgovorLeda](t, s, k, "get_ice", ulaz); len(out.Stations) != 1 {
			t.Errorf("%s: %+v", ulaz, out.Stations)
		}
	}
	if _, err := s.Pozovi(t.Context(), k, "get_ice", []byte(`{"station":"Bezdan"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "Batina") || !strings.Contains(err.Error(), "Dunav i Drava") {
		t.Errorf("nepoznata postaja: %v", err)
	}
	// rijeka umjesto postaje: sve postaje te rijeke
	if out := pozovi[OdgovorLeda](t, s, k, "get_ice", `{"station":"drava"}`); len(out.Stations) != 2 ||
		out.Stations[0].River != "Drava" || out.Stations[1].River != "Drava" {
		t.Errorf("Drava: %+v", out.Stations)
	}

	// izvan sezone: poruka, bez postaja i bez greške za zadanu postaju
	lp.led = StanjeLeda{Postavke: led.ZadanePostavke(), Poruka: "Prognoza leda radi u sezoni leda, od 1. 12. do 31. 3."}
	if out := pozovi[OdgovorLeda](t, s, k, "get_ice", `{"station":"Batina"}`); out.Message == "" || out.Stations == nil ||
		len(out.Stations) != 0 {
		t.Errorf("izvan sezone: %+v", out)
	}
	greskaAlata(t, s, k, "get_ice", `"tekst"`, nil)
	lp.gLeda = errors.New("izmišljen kvar")
	greskaAlata(t, s, k, "get_ice", `{}`, nil)
}
