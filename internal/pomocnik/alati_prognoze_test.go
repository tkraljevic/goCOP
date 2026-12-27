package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/snijeg"
)

// izdanoProbe je izmišljeno izdanje: 10. 3. 2026. u 7 h našeg vremena
var izdanoProbe = time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)

// laznaPrognoza vraća zadano izdanje, tuđe prognoze, kišu i snijeg (sve
// izmišljeno) i pamti s čime je pozvana
type laznaPrognoza struct {
	izd                            IzdanjeLetve
	tude                           []TudaPrognoza
	kisa                           KisaSlivova
	snijeg                         SnijegAlpa
	led                            StanjeLeda
	greska, gTude, gKise, gSnijega error
	gLeda                          error
	svih                           []LetvaUIzdanju
	letva                          string
	sat, tudeZa                    time.Time
}

func (l *laznaPrognoza) Izdanje(_ context.Context, letva string, sat time.Time) (IzdanjeLetve, error) {
	l.letva, l.sat = letva, sat
	return l.izd, l.greska
}
func (l *laznaPrognoza) IzdanjeSvih(_ context.Context, sat time.Time) ([]LetvaUIzdanju, error) {
	l.sat = sat
	return l.svih, l.greska
}
func (l *laznaPrognoza) Tude(_ context.Context, _ string, izdano time.Time) ([]TudaPrognoza, error) {
	l.tudeZa = izdano
	return l.tude, l.gTude
}
func (l *laznaPrognoza) Kisa(_ context.Context, sat time.Time) (KisaSlivova, error) {
	l.sat = sat
	return l.kisa, l.gKise
}
func (l *laznaPrognoza) Snijeg(context.Context) (SnijegAlpa, error) { return l.snijeg, l.gSnijega }
func (l *laznaPrognoza) Led(context.Context) (StanjeLeda, error)    { return l.led, l.gLeda }

// valIzdanja je izmišljen val: na zaslonu raste od 250 do vrha 310 u 60. satu
// pa pada do 6. dana; satni lanac do 96 h, dnevni model sedam dana
func valIzdanja() IzdanjeLetve {
	izd := IzdanjeLetve{Izdanje: Izdanje{Izdano: izdanoProbe, Nastalo: izdanoProbe.Add(4 * time.Minute), Izdavac: "cvor-p",
		Verzija: 2, Model: "2026-03-01T10:00:00+01:00", Nacin: "kombinacija", Zastarjelo: "staro"},
		UIzdanju: true, Racuna: "vodostaj", SadaCm: new(250.0), Zaslon: make([]SatNiza, 145), ZaslonQ: make([]SatNiza, 145),
		Satni: make([]SatNiza, 97), Upitno: []string{"Prognoza može biti manje točna od +12 h."},
		Napomene: []Napomena{{Sto: "Gornja: nema mjerenja.", Upitno: "upitno", Upozorenje: true}},
		Rezerva:  "iz rezerve", Preneseno: "preneseno", Inacice: []Inacica{{Kljuc: "p-ravnica", Inacica: 1}},
		KisaModela: "s kišom", BezPrognoze: []LetvaBezPrognoze{{Letva: "p-tiho", Ime: "Tiho", Zasto: "nema mjerenja"}}}
	for h := 1; h <= 144; h++ {
		v := 250 + float64(min(h, 60)) - float64(max(h-60, 0))/2
		izd.Zaslon[h] = SatNiza{Ima: true, Vrijednost: v + 0.4, Dolje: v - 5, Gore: v + 5, Model: "iz satnog lanca"}
		if h <= 96 {
			izd.Satni[h] = SatNiza{Ima: true, Vrijednost: v - 10, Dolje: v - 20, Gore: v, Model: "iz satnog lanca"}
		}
	}
	izd.ZaslonQ[24] = SatNiza{Ima: true, Vrijednost: 41.6}
	for d := 0; d <= 6; d++ {
		izd.Dnevni = append(izd.Dnevni, DanModela{Dan: d, Kraj: izdanoProbe.Add(time.Duration(24*d) * time.Hour),
			Vrijednost: 260 + float64(d), Dolje: 250, Gore: 280})
		if d > 0 {
			izd.Dani = append(izd.Dani, StupacDana{Naslov: "dan", Kad: izdanoProbe.Add(time.Duration(24*d) * time.Hour)})
		}
	}
	izd.Dnevni[1].Q = new(40.2)
	return izd
}

// servisPrognoze je servis s alatima prognoze nad pravim letvama okoline;
// pita se sat poslije izdanja probe, pa vrh vala još dolazi
func (o *okolinaOcitanja) servisPrognoze(t *testing.T, p Prognoze) *Servis {
	t.Helper()
	sat := func() time.Time { return izdanoProbe.Add(time.Hour) }
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiPrognoze(IzvoriPrognoze{Letve: o.letve, Prognoze: p, Sat: sat})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// greskaAlata izvodi alat koji mora javiti grešku; uz zadanu (ne nil) baš tu
func greskaAlata(t *testing.T, s *Servis, k Korisnik, alat, ulaz string, zelim error) {
	t.Helper()
	_, err := s.Pozovi(context.Background(), k, alat, json.RawMessage(ulaz), "test")
	if err == nil || zelim != nil && !errors.Is(err, zelim) {
		t.Errorf("%s %s: greška %v, želim %v", alat, ulaz, err, zelim)
	}
}

// get_forecast: izdanje, vrijednost na zaslonu za 24–96 h i u stupcima dana
// (zaokružena kao na stranici, sa stadijem po pragovima letve), vrh vala,
// satni lanac i dnevni model zasebno, napomene, izbor i letve bez prognoze
func TestGetForecast(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPrognoza{izd: valIzdanja()}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"Ravnica"}`)
	if lp.letva != "p-ravnica" || !lp.sat.IsZero() || out.Station.Code != "p-ravnica" || !out.InIssue ||
		out.ComputesIn != "vodostaj" || *out.NowLevelCm != 250 || out.NowFlowM3s != nil {
		t.Errorf("letva: %+v, pozvano %q %v", out, lp.letva, lp.sat)
	}
	i := out.Issue
	if !i.IssuedAt.Equal(izdanoProbe) || i.IssuedAt.Location() != models.Zagreb || i.ComputedAt == nil || i.IssuedBy != "cvor-p" ||
		i.Version != 2 || *i.ModelAgeDays != 8 || i.DisplayMode != "kombinacija" || i.Stale != "staro" {
		t.Errorf("izdanje: %+v", i)
	}
	if len(out.Screen) != 4 || out.Screen[0].Label != "+24 h" || *out.Screen[0].LevelCm != 274 || *out.Screen[0].Low != 269 ||
		*out.Screen[0].High != 279 || *out.Screen[0].FlowM3s != 42 || out.Screen[0].ThresholdReached != "" ||
		out.Screen[0].Model != "iz satnog lanca" || out.Screen[2].ThresholdReached != "prag pripremnog stanja" ||
		!out.Screen[3].At.Equal(izdanoProbe.Add(96*time.Hour)) {
		t.Errorf("zaslon: %+v", out.Screen)
	}
	if len(out.Days) != 6 || out.Days[5].Hours != 144 || *out.Days[5].LevelCm != 268 || out.Days[0].Label != "dan" {
		t.Errorf("dani: %+v", out.Days)
	}
	if out.Peak == nil || out.Peak.Hours != 60 || *out.Peak.LevelCm != 310 || out.Peak.Label != "vrh" {
		t.Errorf("vrh: %+v", out.Peak)
	}
	if len(out.HourlyChain) != 4 || *out.HourlyChain[0].LevelCm != 264 || out.ChainReachH != 96 {
		t.Errorf("satni lanac: %+v, doseg %d", out.HourlyChain, out.ChainReachH)
	}
	if len(out.DailyModel) != 7 || *out.DailyModel[1].FlowM3s != 40 || out.DailyModel[2].FlowM3s != nil || *out.DailyModel[3].LevelCm != 263 {
		t.Errorf("dnevni model: %+v", out.DailyModel)
	}
	if len(out.Doubtful) != 1 || len(out.Notes) != 1 || !out.Notes[0].Warning || out.Variant != "iz rezerve" ||
		out.Transferred != "preneseno" || len(out.Choices) != 1 || out.Choices[0].Variant != 1 || out.RainInDailyModel != "s kišom" ||
		len(out.WithoutForecast) != 1 || out.WithoutForecast[0].Code != "p-tiho" {
		t.Errorf("napomene i izbor: %+v", out)
	}

	// pravi vrh: bez peak_beyond_reach i bez dodatne napomene; prag iz
	// najviše gornje granice pojasa (315 cm); obrana bez izvora nije pročitana
	if out.PeakBeyondReach || out.ThresholdsInForecast.BandHighCm == nil || *out.ThresholdsInForecast.BandHighCm != 315 ||
		out.DeclaredDefense.Note == "" || out.DeclaredDefense.Sections == nil {
		t.Errorf("vrh, prag i obrana: %v %+v %+v", out.PeakBeyondReach, out.ThresholdsInForecast, out.DeclaredDefense)
	}
	// voda raste do kraja: vrha nema, a polje i napomena to kažu
	raste := valIzdanja()
	for h := 1; h <= 144; h++ {
		raste.Zaslon[h] = SatNiza{Ima: true, Vrijednost: 250 + float64(h)/2, Gore: 255 + float64(h)/2}
	}
	lp.izd = raste
	dalje := pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"p-ravnica"}`)
	if dalje.Peak != nil || !dalje.PeakBeyondReach || len(dalje.Notes) != 2 ||
		dalje.Notes[1].What != "Vrh nije unutar prognoze: voda raste do kraja dosega (do 16. 3. u 7 h). Zadnja vrijednost nije vrh." {
		t.Errorf("raste do kraja: %+v %v %+v", dalje.Peak, dalje.PeakBeyondReach, dalje.Notes)
	}
	surovo, err := json.Marshal(dalje)
	if err != nil {
		t.Fatal(err)
	}
	for _, kljuc := range []string{`"peak_beyond_reach":true`, `"thresholds_in_forecast":{`, `"declared_defense":{"note":`} {
		if !strings.Contains(string(surovo), kljuc) {
			t.Errorf("u odgovoru nema %s", kljuc)
		}
	}
	lp.izd = valIzdanja()

	// zadano izdanje ide izvoru kao sat našeg vremena
	pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"p-ravnica","issued_at":"2026-03-09T07:00"}`)
	if !lp.sat.Equal(time.Date(2026, 3, 9, 6, 0, 0, 0, time.UTC)) {
		t.Errorf("traženo izdanje: %v", lp.sat)
	}

	// letve u izdanju nema: brojeva nema, ali izdanje i letve bez prognoze da
	lp.izd = IzdanjeLetve{Izdanje: Izdanje{Izdano: izdanoProbe, Model: "nepoznato"}, BezPrognoze: valIzdanja().BezPrognoze}
	out = pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"p-ravnica"}`)
	if out.InIssue || out.Screen[0].LevelCm != nil || out.Peak != nil || len(out.HourlyChain) != 0 || out.ChainReachH != 0 ||
		out.Issue.ModelAgeDays != nil || out.Issue.ComputedAt != nil || len(out.WithoutForecast) != 1 {
		t.Errorf("letva izvan izdanja: %+v", out)
	}

	for _, ulaz := range []string{`{"station":1}`, `{"station":"p-ravnica","issued_at":"jučer"}`, `{"station":"nema-je"}`} {
		greskaAlata(t, s, k, "get_forecast", ulaz, nil)
	}
	lp.greska = ErrBezIzdanja
	greskaAlata(t, s, k, "get_forecast", `{"station":"p-ravnica"}`, ErrBezIzdanja)
}

// Vrha nema kad voda raste do kraja dosega, kad nije iznad sadašnje i kad
// niza nema; razini akumulacije pragovi ne pripadaju
func TestVrhIStadijPrognoze(t *testing.T) {
	st := &models.Station{Prep: models.Threshold{Cm: new(300)}}
	niz := func(v ...float64) []SatNiza {
		out := make([]SatNiza, len(v)+1)
		for i, x := range v {
			out[i+1] = SatNiza{Ima: true, Vrijednost: x}
		}
		return out
	}
	for ime, izd := range map[string]IzdanjeLetve{
		"raste do kraja":  {Zaslon: niz(1, 2, 3)},
		"ravno na kraju":  {Zaslon: niz(1, 3, 3)},
		"ispod sadašnjeg": {Zaslon: niz(1, 2, 1), SadaCm: new(5.0)},
		"bez niza":        {},
	} {
		if v := (prognozaLetve{st: st, izd: izd}).vrh(); v != nil {
			t.Errorf("%s: vrh %+v", ime, v)
		}
	}
	if v := (prognozaLetve{st: st, izd: IzdanjeLetve{Zaslon: niz(1, 4, 2)}}).vrh(); v == nil || v.Hours != 2 || v.Passed {
		t.Errorf("vrh bez sadašnjeg: %+v", v)
	}
	// vrh iz staroga izdanja ostaje, ali kaže da je prošao
	izdano := time.Date(2026, 3, 10, 7, 0, 0, 0, models.Zagreb)
	staro := IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: niz(1, 4, 2)}
	if v := (prognozaLetve{st: st, izd: staro, sada: izdano.Add(3 * time.Hour)}).vrh(); v == nil || !v.Passed || v.Label != "vrh je prošao" {
		t.Errorf("prošli vrh: %+v", v)
	}
	if v := (prognozaLetve{st: st, izd: staro, sada: izdano.Add(time.Hour)}).vrh(); v == nil || v.Passed || v.Label != "vrh" {
		t.Errorf("vrh koji tek dolazi: %+v", v)
	}
	// satni lanac do 3. sata seže do 10 h; bez lanca nema ni kraja
	staro.Satni = niz(1, 2, 3)
	if k := krajLanca(staro); k == nil || !k.Equal(izdano.Add(3*time.Hour)) {
		t.Errorf("kraj lanca: %v", k)
	}
	if krajLanca(IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}}) != nil {
		t.Error("kraj lanca bez lanca")
	}
	if pragPrognoze(st, 300.9) != "prag pripremnog stanja" || pragPrognoze(st, 299.5) != "prag pripremnog stanja" || pragPrognoze(st, 299.4) != "" {
		t.Error("prag letve")
	}
	st.KotaNM = true
	if pragPrognoze(st, 900) != "" {
		t.Error("prag uz razinu akumulacije")
	}
}

// compare_forecasts: naša na zaslonu uz tuđe za iste ciljne sate, s
// izdanjem koje je bilo u našem i novijim; zadan cilj je jedini redak
func TestCompareForecasts(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	sat := func(h int) time.Time { return izdanoProbe.Add(time.Duration(h) * time.Hour) }
	lp := &laznaPrognoza{izd: valIzdanja(), tude: []TudaPrognoza{
		{Izvor: "hydroinfo.hu", Oznaka: "HU", Naslov: "Mađarska",
			UIzdanju: &TudeIzdanje{Izdano: sat(-5), Tocke: []TudaTocka{{Kad: sat(-6), Cm: 1}, {Kad: sat(25), Cm: 300.4, PlusMin: 9.6},
				{Kad: sat(49), Cm: 310}}},
			Poslije: &TudeIzdanje{Izdano: sat(2), Tocke: []TudaTocka{{Kad: sat(25), Cm: 305}}}},
		{Izvor: "hidmet.gov.rs", Oznaka: "RS", Naslov: "Srpska", Poslije: &TudeIzdanje{Izdano: sat(3), Tocke: []TudaTocka{{Kad: sat(25), Cm: 290}}}},
	}}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorUsporedbe](t, s, k, "compare_forecasts", `{"station":"p-ravnica"}`)
	if !lp.tudeZa.Equal(izdanoProbe) || len(out.Rows) != 2 || out.Rows[0].Hours != 25 || out.Rows[1].Hours != 49 || out.Note != "" {
		t.Fatalf("redci: %+v", out.Rows)
	}
	r := out.Rows[0]
	hu, rs := r.Foreign[0], r.Foreign[1]
	if *r.Ours.LevelCm != 275 || *hu.InIssueCm != 300 || *hu.InIssuePlusMinus != 10 || *hu.NewerCm != 305 ||
		rs.InIssueCm != nil || *rs.NewerCm != 290 || out.Rows[1].Foreign[0].NewerCm != nil {
		t.Errorf("25. sat: %+v, HU %+v, RS %+v", r, hu, rs)
	}
	if len(out.Sources) != 2 || !out.Sources[0].InIssue.Equal(sat(-5)) || !out.Sources[0].Newer.Equal(sat(2)) ||
		out.Sources[1].InIssue != nil || out.Sources[0].Country != "HU" {
		t.Errorf("izvori: %+v", out.Sources)
	}
	out = pozovi[OdgovorUsporedbe](t, s, k, "compare_forecasts", `{"station":"p-ravnica","target":"2026-03-11T08:00"}`)
	if len(out.Rows) != 1 || out.Rows[0].Hours != 25 {
		t.Errorf("zadan cilj: %+v", out.Rows)
	}

	lp.tude = nil
	if out := pozovi[OdgovorUsporedbe](t, s, k, "compare_forecasts", `{"station":"p-ravnica"}`); out.Note != porukaBezTudih ||
		len(out.Rows) != 0 || len(out.Sources) != 0 {
		t.Errorf("bez tuđih: %+v", out)
	}
	for _, ulaz := range []string{`{"station":"nema-je"}`, `{"station":"p-ravnica","target":"sutra"}`} {
		greskaAlata(t, s, k, "compare_forecasts", ulaz, nil)
	}
	lp.gTude = errors.New("izmišljen kvar")
	greskaAlata(t, s, k, "compare_forecasts", `{"station":"p-ravnica"}`, nil)
}

// get_rain: kiša izdanja zbrojena na palu (7 dana) i prognoziranu (6 dana)
// po danima, i kartica Jače oborine s pragovima i porastom letava
func TestGetRain(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	dani := map[int]float64{}
	for d := -6; d <= 6; d++ {
		dani[d] = 1.04
	}
	lp := &laznaPrognoza{kisa: KisaSlivova{Izdano: izdanoProbe, Racun: "s kišom", Izdanja: []KisaIzdanjaSliva{{Sliv: "P1",
		Naziv: "Ravna", Dani: dani}}, PorastIzdano: izdanoProbe,
		Kartica: []KisaKartice{{Sliv: "P1", Naziv: "Ravna", Ima: true, ImaPalo72: true, ImaDolazi48: true, Palo24: 12.34, Palo72: 30, Dolazi48: 20, Poslije48: new(3.06),
			Razina: 2, Oznaka: "jaka kiša", Zasto: "palo", Ucestalost: PocetakUcestalosti + "jednom godišnje", Prag24: [3]float64{10, 20, 30.04},
			Prag72: [3]float64{25, 40, 60}, Godina: 30, Porast: []PorastSliva{{Letva: "p-ravnica", Naziv: "Ravnica", Ima: true,
				Cm: 41.6, Dan: 2, Kad: izdanoProbe.Add(48 * time.Hour)}, {Letva: "p-brdo", Naziv: "Brdo", Ima: true, Cm: 3, Dan: 1},
				{Letva: "p-tiho", Naziv: "Tiho"}}},
			{Sliv: "P2"}}}}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorKise](t, s, k, "get_rain", `{}`)
	b := out.Issue.Basins[0]
	if !lp.sat.IsZero() || out.Issue == nil || out.Issue.DailyModelRain != "s kišom" || b.Fell7dMm != 7.3 || b.Next6dMm != 6.2 ||
		out.Issue.DaysFell != 7 || out.Issue.DaysAhead != 6 || b.DaysFell != 0 || len(b.MmByDay) != 13 || b.MmByDay[0].kljuc != "4. 3." || b.MmByDay[0].v != 1.0 ||
		b.MmByDay[12].kljuc != "16. 3." || !strings.Contains(out.Issue.ByDayMeans, "07:00") {
		t.Errorf("kiša izdanja: %+v", out.Issue)
	}
	c := out.Card
	p1, p2 := c.Basins[0], c.Basins[1]
	if c.AboveUsual != 1 || c.RiseIssuedAt == nil || c.ThresholdNote == "" || p1.Fell24hMm != 12.3 || p1.Fell72hMm == nil || *p1.Fell72hMm != 30 ||
		p1.Next48hMm == nil || *p1.Next48hMm != 20 || *p1.After48hMm != 3.1 ||
		p1.Thresholds24 != "10 / 20 / 30" || p1.Thresholds72 != "25 / 40 / 60" || c.Years != 30 || p1.Years != 0 || p1.Level != 2 ||
		p2.Thresholds24 != "" || p2.Fell72hMm != nil || p2.Next48hMm != nil || p2.After48hMm != nil || !p2.NoData || p1.NoData {
		t.Errorf("kartica: %+v", c)
	}
	if p1.LevelColor != "narančasto (jaka kiša)" || p1.HowRare != "jednom godišnje" || p2.LevelColor != "bez upozorenja" {
		t.Errorf("razina riječima: %q %q, %q", p1.LevelColor, p1.HowRare, p2.LevelColor)
	}
	if len(c.Rise) != 3 || *c.Rise[0].RiseCm != 42 || c.Rise[0].Day != "prekosutra 12. 3. u 07:00" || c.Rise[1].Day != "" ||
		c.Rise[0].NoForecast || !c.Rise[2].NoForecast || c.Rise[2].RiseCm != nil || !slices.Equal(p1.Below, []string{"Ravnica", "Brdo", "Tiho"}) {
		t.Errorf("porast: %+v, nizvodno %v", c.Rise, p1.Below)
	}

	// Nepotpuna kiša: polja bez potpunog zbroja izostaju u JSON-u uz napomenu,
	// dok pravih 0 mm ostaje broj 0.
	lpNepotpun := &laznaPrognoza{kisa: KisaSlivova{Kartica: []KisaKartice{
		{Sliv: "P1", Naziv: "Nepotpuna", Ima: true, Palo24: 12, Razina: 1, Nepotpuna: true},
		{Sliv: "P2", Naziv: "Suha", Ima: true, ImaPalo72: true, ImaDolazi48: true, Palo24: 0, Palo72: 0, Dolazi48: 0},
	}}}
	sNep := o.servisPrognoze(t, lpNepotpun)
	odgNep, err := sNep.Pozovi(context.Background(), k, "get_rain", json.RawMessage(`{}`), "test")
	if err != nil {
		t.Fatalf("get_rain nepotpuna: %v", err)
	}
	rawNep, err := json.Marshal(odgNep)
	if err != nil {
		t.Fatal(err)
	}
	var dek struct {
		Card struct {
			Basins []map[string]any `json:"basins"`
		} `json:"card"`
	}
	if err := json.Unmarshal(rawNep, &dek); err != nil || len(dek.Card.Basins) != 2 {
		t.Fatalf("get_rain nepotpuna: err=%v raw=%s", err, rawNep)
	}
	b0, b1 := dek.Card.Basins[0], dek.Card.Basins[1]
	if _, ima := b0["fell_72h_mm"]; ima {
		t.Errorf("nepotpun 72 h ne smije pisati fell_72h_mm: %s", rawNep)
	}
	if _, ima := b0["next_48h_mm"]; ima {
		t.Errorf("nepotpun 48 h ne smije pisati next_48h_mm: %s", rawNep)
	}
	if _, ima := b0["incomplete_note"]; !ima {
		t.Errorf("nepotpuna kiša mora imati incomplete_note: %s", rawNep)
	}
	if v, ima := b1["fell_72h_mm"]; !ima || v != float64(0) {
		t.Errorf("pravih 0 mm (72 h): %v (%v) u %s", v, ima, rawNep)
	}
	if v, ima := b1["next_48h_mm"]; !ima || v != float64(0) {
		t.Errorf("pravih 0 mm (48 h): %v (%v) u %s", v, ima, rawNep)
	}
	if _, ima := b1["incomplete_note"]; ima {
		t.Errorf("potpuna kiša ne smije imati incomplete_note: %s", rawNep)
	}

	// jedan međusliv, oznakom ili imenom; nepoznati javlja koji postoje
	for _, ulaz := range []string{`{"basin":"p1"}`, `{"basin":"ravna"}`} {
		out = pozovi[OdgovorKise](t, s, k, "get_rain", ulaz)
		if len(out.Issue.Basins) != 1 || len(out.Card.Basins) != 1 || out.Card.Basins[0].Basin != "P1" || len(out.Card.Rise) != 3 {
			t.Errorf("%s: %+v", ulaz, out)
		}
	}
	if _, err := s.Pozovi(context.Background(), k, "get_rain", json.RawMessage(`{"basin":"Z9"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "Međusliva „Z9” nema. Međuslivovi su: P1") || strings.Contains(err.Error(), "greške na ovom računalu") {
		t.Errorf("nepoznat međusliv: %v", err)
	}

	// ime rijeke daje sve njene međuslivove; nepoznat međusliv uz kvar
	// kartice je i dalje popis, ne greška računala (proba 13. 12.: Drava)
	lp.kisa = KisaSlivova{Izdano: izdanoProbe, Greska: "kartica nije osvježena", Izdanja: []KisaIzdanjaSliva{
		{Sliv: "A", Naziv: "Gornja", Dani: dani}, {Sliv: "B", Naziv: "Pritoka", Dani: dani}, {Sliv: "H", Naziv: "Velika", Dani: dani}}}
	for ulaz, treba := range map[string][]string{`{"basin":" Drava "}`: {"A", "B"}, `{"basin":"mura"}`: {"B"}, `{"basin":"DUNAV"}`: {"H"}} {
		out = pozovi[OdgovorKise](t, s, k, "get_rain", ulaz)
		var oznake []string
		for _, b := range out.Issue.Basins {
			oznake = append(oznake, b.Basin)
		}
		if !slices.Equal(oznake, treba) || out.Card.Error != "kartica nije osvježena" {
			t.Errorf("%s: %v, treba %v (%q)", ulaz, oznake, treba, out.Card.Error)
		}
	}
	if _, err := s.Pozovi(context.Background(), k, "get_rain", json.RawMessage(`{"basin":"Sava"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "Međusliva „Sava” nema. Međuslivovi su: A Gornja, B Pritoka, H Velika. Za cijelu rijeku zadaj Drava") ||
		strings.Contains(err.Error(), "greške na ovom računalu") {
		t.Errorf("nepoznat međusliv uz kvar kartice: %v", err)
	}

	lp.kisa = KisaSlivova{Greska: "nema kiše"}
	out = pozovi[OdgovorKise](t, s, k, "get_rain", `{"issued_at":"2026-03-09"}`)
	if out.Issue != nil || out.Card.Error != "nema kiše" || out.Card.RiseIssuedAt != nil || len(out.Card.Basins) != 0 ||
		!lp.sat.Equal(time.Date(2026, 3, 8, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("bez izdanja: %+v, sat %v", out, lp.sat)
	}
	// kiša se nije dala pročitati: kvar računala, ne „nema podataka”
	if _, err := s.Pozovi(context.Background(), k, "get_rain", json.RawMessage(`{"basin":"P1"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "greške na ovom računalu") || strings.Contains(err.Error(), "nema prognoze kiše") {
		t.Errorf("međusliv uz kvar kiše: %v", err)
	}
	// kiše još nema, bez kvara: „nema podataka”, bez praznog popisa
	lp.kisa = KisaSlivova{}
	if _, err := s.Pozovi(context.Background(), k, "get_rain", json.RawMessage(`{"basin":"P1"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "još nema prognoze kiše") || strings.Contains(err.Error(), "Međuslivovi su") ||
		strings.Contains(err.Error(), "greške na ovom računalu") {
		t.Errorf("međusliv bez prognoze: %v", err)
	}
	lp.kisa = KisaSlivova{Greska: "nema kiše"}
	for _, ulaz := range []string{`"tekst"`, `{"issued_at":"jučer"}`} {
		greskaAlata(t, s, k, "get_rain", ulaz, nil)
	}
	lp.gKise = ErrBezIzdanja
	greskaAlata(t, s, k, "get_rain", `{}`, nil)
}

// level_color za sve četiri razine kiše, s oznakom kartice osim bez
// upozorenja; razina izvan 0–3 ostaje prazna
func TestBojaRazine(t *testing.T) {
	for r, boja := range map[int]string{0: "bez upozorenja", 1: "žuto (pojačana)", 2: "narančasto (pojačana)",
		3: "crveno (pojačana)", 4: "", -1: ""} {
		if got := bojaRazine(r, "pojačana"); got != boja {
			t.Errorf("razina %d: %q, treba %q", r, got, boja)
		}
	}
}

// same_season_note: 80 % riječima, i krajevi bez „0 %” i „100 %”
func TestBiljeskaDoba(t *testing.T) {
	for posto, tekst := range map[float64]string{
		80:  "više snijega nego u 80 % dana istog doba ranijih godina",
		100: "više snijega nego u svim danima istog doba ranijih godina",
		0:   "nijedan dan istog doba ranijih godina nije imao manje snijega",
	} {
		if got := biljeskaDoba(posto); got != tekst {
			t.Errorf("%v %%: %q", posto, got)
		}
	}
}

// get_snow: slivovi po rijeci kao na kartici, s pragovima zima, udjelom
// istog doba i uzbunom s razlogom
func TestGetSnow(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	dan := izdanoProbe.Unix()/86400 - 1
	lp := &laznaPrognoza{snijeg: SnijegAlpa{NaNaslovnoj: true, Kasni: "kasni",
		Uzbuna:       &UzbunaSnijega{Naslov: "Kiša i topljenje na puno snijega!", Tekst: "tekst", Savjet: "savjet"},
		UzbunaRijeke: map[string]string{"Dunav": "idućih 5 dana stiže"},
		Slivovi: []snijeg.StanjeSliva{
			{Sliv: snijeg.Alpski[0], Ima: true, Dan: dan, Mm: 120.4, Razina: 1, Ukljucen: true, Trend: "raste",
				Pragovi: snijeg.Pragovi{100.2, 150, 200}, ImaPragove: true, ZaDoba: 0.934, UzorakZaDoba: 400},
			{Sliv: snijeg.Alpski[1]},
			{Sliv: snijeg.Alpski[2], Ima: true, Dan: dan, Mm: 300, PunoZaDoba: true,
				Alarm: &snijeg.AlarmRijeke{Rijeka: "Dunav", Mm: 81.2, Topljenje: 53.4, Godina: 2}}}}}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorSnijega](t, s, k, "get_snow", `{}`)
	if !out.OnHomePage || out.Late != "kasni" || out.Alarm == nil || out.Alarm.Advice != "savjet" || len(out.Rivers) != 2 {
		t.Fatalf("snijeg: %+v", out)
	}
	drava, dunav := out.Rivers[0], out.Rivers[1]
	a, b, kk := drava.Basins[0], drava.Basins[1], dunav.Basins[0]
	if drava.River != "Drava" || drava.Alarm != nil || len(drava.Basins) != 2 || a.OnceInWinters != 3 ||
		a.Thresholds.Winters3 != 100 || *a.SeasonPct != 93 || a.SeasonSample != 400 || *a.SnowWaterMm != 120 ||
		a.Date != "2026-03-09" || !a.HoldsCard || a.Trend != "raste" {
		t.Errorf("Drava: %+v, A %+v", drava, a)
	}
	if a.SeasonNote != "više snijega nego u 93 % dana istog doba ranijih godina" || kk.SeasonNote != "" ||
		!strings.Contains(out.Explained, "jednom u 3, 5 i 10 zima") {
		t.Errorf("bilješka doba %q, %q; kako čitati %q", a.SeasonNote, kk.SeasonNote, out.Explained)
	}
	if b.HasData || b.SnowWaterMm != nil || b.Thresholds != nil || b.Date != "" || b.Area == "" {
		t.Errorf("sliv bez podataka: %+v", b)
	}
	if dunav.Alarm == nil || dunav.Alarm.Next5dMm != 81 || dunav.Alarm.MeltMm != 53 || dunav.Alarm.ReturnYears != 2 ||
		dunav.Alarm.Text != "idućih 5 dana stiže" || !kk.Unusual || !kk.HoldsCard || kk.SeasonPct != nil || kk.OnceInWinters != 0 {
		t.Errorf("Dunav: %+v, %+v", dunav, kk)
	}

	// Upozorenje koje se nije dalo provjeriti stoji uz sliv s razlogom.
	razlog := "Upozorenje na topljenje nije provjereno. Podaci se trenutačno ne daju pročitati."
	lp.snijeg = SnijegAlpa{Slivovi: []snijeg.StanjeSliva{{Sliv: snijeg.Alpski[0], Ima: true, Dan: dan, Mm: 300, PunoZaDoba: true, AlarmNeprovjeren: razlog}}}
	if out := pozovi[OdgovorSnijega](t, s, k, "get_snow", `{}`); a.NotChecked != "" || out.Rivers[0].Basins[0].NotChecked != razlog {
		t.Errorf("neprovjereno upozorenje: %q, %+v", a.NotChecked, out.Rivers)
	}

	lp.snijeg = SnijegAlpa{}
	if out := pozovi[OdgovorSnijega](t, s, k, "get_snow", `{}`); out.Alarm != nil || len(out.Rivers) != 0 {
		t.Errorf("bez snijega: %+v", out)
	}
	greskaAlata(t, s, k, "get_snow", `"tekst"`, nil)
	lp.gSnijega = errors.New("izmišljen kvar")
	greskaAlata(t, s, k, "get_snow", `{}`, nil)
}

func TestNemaIzdanja(t *testing.T) {
	if !errors.Is(ErrNemaIzdanja, ErrBezIzdanja) || errors.Is(ErrBezIzdanja, ErrNemaIzdanja) ||
		!strings.Contains(ErrNemaIzdanja.Error(), "Ne ponavljaj poziv") {
		t.Fatal(ErrNemaIzdanja)
	}
}

// get_forecasts_summary: sve letve izdanja jednim pozivom, s filtrima kao
// get_latest_readings; letve koje registar ne zna se preskaču
func TestGetForecastsSummary(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	val := valIzdanja()
	bez := val
	bez.SadaCm, bez.Upitno, bez.Rezerva = new(120.0), nil, ""
	// ista napomena izdanja stoji uz obje letve, a u pregledu ide jednom
	bez.Napomene = append([]Napomena{{Sto: "Budimpešta: izdanje kasni."}}, val.Napomene...)
	lp := &laznaPrognoza{svih: []LetvaUIzdanju{{"p-ravnica", val}, {"p-brdo", bez}, {"q-daleko", bez}, {"x-nepoznata", bez}}}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())

	out := pozovi[OdgovorPregledaPrognoza](t, s, k, "get_forecasts_summary", `{}`)
	sve := letvePregleda(out)
	if !lp.sat.IsZero() || out.Total != 3 || len(sve) != 3 || !out.Issue.IssuedAt.Equal(izdanoProbe) ||
		out.Issue.IssuedBy != "cvor-p" || len(out.WithoutForecast) != 1 || out.WithoutForecast[0].Code != "p-tiho" {
		t.Fatalf("sve: %+v", out)
	}
	if len(out.Notes) != 2 || out.Notes[0].What != "Gornja: nema mjerenja." || !out.Notes[0].Warning ||
		out.Notes[1].What != "Budimpešta: izdanje kasni." {
		t.Errorf("napomene: %+v", out.Notes)
	}
	// Ravnica, Brdo i Daleko: Ravna dolazi jednom, s Ravnicom i Dalekom
	if len(out.Waters) != 2 || out.Waters[0].Water != "Ravna" || len(out.Waters[0].Stations) != 2 ||
		out.Waters[1].Water != "Brdska" || len(out.Terms) != 4 || out.Terms[0].Label != "+24 h" {
		t.Errorf("vode i termini: %+v %+v", out.Waters, out.Terms)
	}
	r := sve[0]
	if r.Name != "Ravnica" || *r.NowLevelCm != 250 || len(r.Screen) != 4 || r.Screen[0] != (parRedom{"+24 h", "274 (269–279)"}) ||
		r.Peak != "310 (305–315) cm, prekosutra 12. 3. u 19:00" || len(r.Doubtful) != 1 || r.Variant != "iz rezerve" ||
		r.ComputesIn != "" || r.NowMeasuredAt != nil {
		t.Errorf("Ravnica: %+v", r)
	}
	if b := sve[2]; b.Name != "Brdo" || *b.NowLevelCm != 120 || b.Doubtful != nil || b.Variant != "" {
		t.Errorf("Brdo: %+v", b)
	}

	for ulaz, hoce := range map[string][]string{
		`{"area":91}`:       {"Ravnica"},
		`{"area":92}`:       {"Brdo", "Daleko"},
		`{"water":"ravna"}`: {"Ravnica", "Daleko"},
		`{"sector":"Z"}`:    {},
	} {
		out := pozovi[OdgovorPregledaPrognoza](t, s, k, "get_forecasts_summary", ulaz)
		var imena []string
		for _, x := range letvePregleda(out) {
			imena = append(imena, x.Name)
		}
		if strings.Join(imena, ",") != strings.Join(hoce, ",") || out.Total != len(hoce) {
			t.Errorf("%s: %v", ulaz, imena)
		}
		if tiho := len(out.WithoutForecast) == 1; tiho != (ulaz == `{"area":91}`) {
			t.Errorf("%s: bez prognoze %+v", ulaz, out.WithoutForecast)
		}
		if n := map[string]int{`{"area":91}`: 1, `{"area":92}`: 2, `{"water":"ravna"}`: 2}[ulaz]; len(out.Notes) != n {
			t.Errorf("%s: napomene %+v", ulaz, out.Notes)
		}
	}

	pozovi[OdgovorPregledaPrognoza](t, s, k, "get_forecasts_summary", `{"issued_at":"2026-03-10T07:00"}`)
	if !lp.sat.Equal(izdanoProbe) {
		t.Errorf("sat izdanja: %v", lp.sat)
	}
	lp.greska = ErrNemaIzdanja
	greskaAlata(t, s, k, "get_forecasts_summary", `{}`, ErrBezIzdanja)
}

// letvePregleda su letve pregleda redom, bez podjele po vodama
func letvePregleda(out OdgovorPregledaPrognoza) []PrognozaUkratko {
	var sve []PrognozaUkratko
	for _, v := range out.Waters {
		sve = append(sve, v.Stations...)
	}
	return sve
}

// Pregled izdanja vraća grešku registra letava
func TestLetveIzdanjaGreske(t *testing.T) {
	kvar := errors.New("kvar registra")
	for _, l := range []lazneLetve{{popis: kvar}, {dosezi: kvar}} {
		if _, err := (IzvoriPrognoze{Letve: l}).letveIzdanja(context.Background()); !errors.Is(err, kvar) {
			t.Errorf("%+v: %v", l, err)
		}
	}
}

// Imena polja kažu što je broj: pojas nesigurnosti nije najniži ni najviši
// vodostaj, stupci dana su vrijednost u 7 h, dan dnevnog modela je broj dana
// od izdanja, a prag nije proglašena obrana.
func TestImenaPoljaPrognoze(t *testing.T) {
	v, d, g := 412.0, 398.0, 426.0
	b, err := json.Marshal(OdgovorPrognoze{Days: []TerminJa{{Label: "dan", LevelCm: &v, Low: &d, High: &g, ThresholdReached: "prag redovne obrane"}},
		DailyModel: []DanJa{{Day: 1, LevelCm: &v, Low: &d, High: &g}}, ChainEndsAt: new(time.Date(2026, 3, 13, 7, 0, 0, 0, models.Zagreb))})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, ima := range []string{`"days_at_7h":`, `"day_from_issue":1`, `"hourly_chain_ends_at":"2026-03-13T07:00:00+01:00"`, `"band_low_cm":398`, `"band_high_cm":426`, `"threshold_reached":"prag redovne obrane"`} {
		if !strings.Contains(s, ima) {
			t.Errorf("nema %s u %s", ima, s)
		}
	}
	for _, nema := range []string{`"days":`, `"day":`, `"low_cm"`, `"high_cm"`, `"phase"`} {
		if strings.Contains(s, nema) {
			t.Errorf("staro ime %s u %s", nema, s)
		}
	}
	tuda, nasa := 405.0, 412.0
	if r := tudaMinusNasa(&tuda, &nasa); r == nil || *r != -7 {
		t.Errorf("tuđa niža od naše: %v", r)
	}
	if tudaMinusNasa(nil, &nasa) != nil {
		t.Error("bez tuđe nema razlike")
	}
}
