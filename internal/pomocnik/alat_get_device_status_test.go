package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// okolinaUredjaja je okolina očitanja s izmišljenom letvom Dolina, po uzoru
// na ispad mjernog uređaja (brojevi izmišljeni): do prije 40 h uređaj šalje
// 250, a ispravak po ručnom je −12; deset sati ne šalje ništa; od prije 30 h
// šalje 245, a novo ručno postavlja ispravak −7. Uz to tri odbačene
// vrijednosti: izvan raspona, skok i kvar.
func okolinaUredjaja(t *testing.T) (*okolinaOcitanja, *models.Station) {
	t.Helper()
	o := novaOkolinaOcitanja(t)
	knjiga := ledger.New(o.baza, "cvor-p")
	postaje := repository.NewStationRepository(o.baza, knjiga)
	citanja := repository.NewReadingRepository(o.baza, knjiga)
	dolina := o.letva(t, postaje, models.Station{Code: "p-dolina", Name: "Dolina", Watercourse: "Ravna",
		TelemetrijaSite: "000888", TelemetrijaUvoz: true}, "P.91.1")
	ctx := context.Background()
	upisi := func(sati int, razina int, sirovo *int, izvor string) {
		t.Helper()
		rd := models.Reading{StationID: dolina.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Duration(sati) * time.Hour),
			LevelCm: new(razina), SirovoCm: sirovo, Source: izvor, Origin: "primjer.test"}
		if izvor == models.ReadingSourceManual {
			rd.Origin = ""
		}
		if err := citanja.Create(ctx, &rd); err != nil {
			t.Fatal(err)
		}
	}
	for h := 72; h >= 40; h-- {
		upisi(h, 238, new(250), models.ReadingSourceImport)
	}
	for h := 30; h >= 1; h-- {
		upisi(h, 238, new(245), models.ReadingSourceImport)
	}
	upisi(50, 238, nil, models.ReadingSourceManual)
	upisi(20, 238, nil, models.ReadingSourceManual)
	kljuc := models.Reading{StationID: dolina.ID.String()}.GaugeKey()
	kad := func(sati int) time.Time { return sadOcitanja.Add(-time.Duration(sati) * time.Hour) }
	if err := citanja.ZabiljeziOdbacene(ctx, []models.OdbacenaVrijednost{
		{Letva: kljuc, Kad: kad(45), Polje: models.PoljeVodostaj, Opis: "−999 cm", Izvor: "primjer.test"},
		models.OdbacenSkok(models.Reading{StationID: dolina.ID.String(), MeasuredAt: kad(60), LevelCm: new(400), Origin: "primjer.test"}),
		{Letva: kljuc, Kad: kad(10), Polje: models.PoljeKvar, Opis: "kvar mjernog uređaja, 12 cm", Izvor: "primjer.test"},
	}); err != nil {
		t.Fatal(err)
	}
	return o, dolina
}

// servisUredjaja je servis s alatima očitanja, odbačenima i zadanim kvarovima
func (o *okolinaOcitanja) servisUredjaja(t *testing.T, k Kvarovi, odb Odbacene) *Servis {
	t.Helper()
	iz := o.izvori(k)
	iz.Odbacene = odb
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiOcitanja(iz),
		Sat: func() time.Time { return sadOcitanja }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Ispad pa novi ispravak: alat kaže sadašnji ispravak i od kada vrijedi,
// razliku ručno − uređaj prije i poslije, rupu koja je završila novim
// ispravkom i odbačene vrijednosti po razlogu.
func TestGetDeviceStatusIspadPaNoviIspravak(t *testing.T) {
	o, _ := okolinaUredjaja(t)
	s := o.servisUredjaja(t, lazniKvarovi{}, o.ocitanja)
	u := pozovi[UredjajJa](t, s, izmisljeni("aanic", vodocuvar()), "get_device_status", `{"station":"p-dolina"}`)

	if u.Station != "Dolina" || u.PeriodDays != daniUredjaja || u.Note != "" {
		t.Errorf("letva %+v", u)
	}
	c := u.Correction
	if c == nil || c.OffsetCm != -7 || c.SinceAt == nil || !c.SinceAt.Equal(sadOcitanja.Add(-30*time.Hour)) ||
		c.SinceBeforePeriod || c.AwaitingConfirmation || c.TooBig || c.DeviceCm == nil || *c.DeviceCm != 245 {
		t.Errorf("ispravak %+v", c)
	}
	p := u.ManualVsDevice
	if p.Total != 2 || len(p.Pairs) != 2 || p.Pairs[0].ManualMinusDeviceCm != -7 || p.Pairs[1].ManualMinusDeviceCm != -12 ||
		p.Pairs[1].DeviceCm != 250 || p.Pairs[0].At.Location() != models.Zagreb {
		t.Errorf("ručno − uređaj %+v", p)
	}
	g := u.Gaps
	if g.Total != 1 || len(g.Gaps) != 1 || g.Gaps[0].Hours != 10 || g.Gaps[0].EndedWith != krajNoviIspravak || g.Gaps[0].Ongoing {
		t.Errorf("rupe %+v", g)
	}
	r := u.Rejected
	if r.Total != 3 || r.ByReason[razlogRaspon] != 1 || r.ByReason[razlogSkok] != 1 || r.ByReason[razlogKvar] != 1 ||
		len(r.Latest) != 3 || r.Latest[0].Reason != razlogKvar || r.Latest[0].Value != "kvar mjernog uređaja, 12 cm" {
		t.Errorf("odbačene %+v", r)
	}
	if !u.Fault.Checked || u.Fault.Active {
		t.Errorf("kvar %+v", u.Fault)
	}
	if !u.DeviceSending || u.LastManual != nil || len(u.DeviceState) != 2 ||
		u.DeviceState[0] != "Mjerni uređaj šalje mjerenja; zaglavljena vrijednost nije otkrivena." {
		t.Errorf("stanje uređaja %q", u.DeviceState)
	}

	// u JSON-u vremena nose dan riječima, a razlika ima predznak u imenu
	rez, err := s.JSONRezultata(u)
	if err != nil || !strings.Contains(string(rez), `"manual_minus_device_cm":-7`) || !strings.Contains(string(rez), `"since_day":"jučer"`) {
		t.Errorf("JSON %s %v", rez, err)
	}

	// jedan dan: samo zadnji dan, ispravak je počeo prije razdoblja
	u = pozovi[UredjajJa](t, s, izmisljeni("aanic", vodocuvar()), "get_device_status", `{"station":"p-dolina","days":1}`)
	if u.Correction == nil || !u.Correction.SinceBeforePeriod || u.Gaps.Total != 0 || u.ManualVsDevice.Total != 1 || u.Rejected.Total != 1 {
		t.Errorf("jedan dan %+v", u)
	}
}

// Letva bez preuzetih očitanja ima napomenu i prazne popise; bez izvora
// odbačenih popis odbačenih je prazan.
func TestGetDeviceStatusBezUredjaja(t *testing.T) {
	o, _ := okolinaUredjaja(t)
	s := o.servisUredjaja(t, nil, nil)
	u := pozovi[UredjajJa](t, s, izmisljeni("aanic", vodocuvar()), "get_device_status", `{"station":"p-tiho"}`)
	if u.Note == "" || u.Correction != nil || u.Gaps.Total != 0 || u.Gaps.Gaps == nil || u.ManualVsDevice.Pairs == nil ||
		u.Rejected.Latest == nil || u.Fault.WhyNotChecked == "" {
		t.Errorf("bez uređaja %+v", u)
	}
	u = pozovi[UredjajJa](t, s, izmisljeni("aanic", vodocuvar()), "get_device_status", `{"station":"p-dolina"}`)
	if u.Rejected.Total != 0 {
		t.Errorf("bez izvora odbačenih %+v", u.Rejected)
	}
}

// lazneOdbacene javljaju zadanu grešku
type lazneOdbacene struct{ err error }

func (l lazneOdbacene) OdbaceneOd(context.Context, string, time.Time) ([]models.OdbacenaVrijednost, error) {
	return nil, l.err
}

// Krivi dani i nepoznata letva su greška upita; greška očitanja ili
// odbačenih je greška računala.
func TestGetDeviceStatusGreske(t *testing.T) {
	o, dolina := okolinaUredjaja(t)
	k := izmisljeni("aanic", vodocuvar())
	s := o.servisUredjaja(t, nil, lazneOdbacene{err: errors.New("baza")})
	for _, ulaz := range []string{`{"station":"p-dolina","days":91}`, `{"station":"p-dolina","days":-1}`, `{"station":"nema-je"}`, `{}`} {
		_, err := s.Pozovi(context.Background(), k, "get_device_status", json.RawMessage(ulaz), "test")
		var g *GreskaUpita
		if !errors.As(err, &g) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	if _, err := s.Pozovi(context.Background(), k, "get_device_status", json.RawMessage(`{"station":"p-dolina"}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "ne ponavljaj") {
		t.Errorf("greška odbačenih: %v", err)
	}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: []models.Station{*dolina}}, Ocitanja: laznaOcitanja{popis: errors.New("baza")},
		Sat: func() time.Time { return sadOcitanja }}
	if _, err := iz.getDeviceStatus(context.Background(), k, json.RawMessage(`{"station":"`+dolina.ID.String()+`"}`)); err == nil {
		t.Error("greška očitanja mora se javiti")
	}
}

// Rupa koja traje do sada, rupa nakon koje je došao kvar (kvar koji traje
// ili odbačeno kao kvar) i popisi duži od granice.
func TestRupeIPopisiUredjaja(t *testing.T) {
	sat := func(h int) time.Time { return sadOcitanja.Add(time.Duration(h) * time.Hour) }
	rd := func(h, razina, sirovo int) models.Reading {
		return models.Reading{ID: uuid.New(), MeasuredAt: sat(h), LevelCm: new(razina), SirovoCm: new(sirovo)}
	}
	preuzeta := []models.Reading{rd(-20, 100, 100), rd(-15, 100, 100), rd(-10, 100, 100)}
	od := sat(-15).In(models.Zagreb)
	kvar := KvarJa{Checked: true, Active: true, Since: &od}
	r := rupePreuzimanja(preuzeta, models.Umjerenje{}, nil, kvar, sadOcitanja)
	if r.Total != 3 || !r.Gaps[0].Ongoing || r.Gaps[0].ToAt != nil || r.Gaps[0].Hours != 10 ||
		r.Gaps[1].EndedWith != "" || r.Gaps[2].EndedWith != krajKvar {
		t.Errorf("rupe %+v", r)
	}
	odb := []models.OdbacenaVrijednost{{Kad: sat(-10).Add(30 * time.Minute), Polje: models.PoljeKvar}}
	if r := rupePreuzimanja(preuzeta, models.Umjerenje{}, odb, KvarJa{}, sat(-10)); r.Total != 2 || r.Gaps[0].EndedWith != krajKvar {
		t.Errorf("kvar nakon rupe %+v", r)
	}

	var mnogo []models.Reading
	var rucna []models.Reading
	var odbacene []models.OdbacenaVrijednost
	for i := range 25 {
		mnogo = append(mnogo, rd(-3*(25-i), 100, 100))
		rucna = append(rucna, models.Reading{MeasuredAt: sat(-3 * (25 - i)), LevelCm: new(100)})
		odbacene = append(odbacene, models.OdbacenaVrijednost{Kad: sat(-i), Polje: models.PoljeVrijeme, Opis: "unaprijed"})
	}
	if r := rupePreuzimanja(mnogo, models.Umjerenje{}, nil, KvarJa{}, sadOcitanja); r.Total != 25 || len(r.Gaps) != stavkiUredjaja || !r.Truncated {
		t.Errorf("mnogo rupa %d %d %v", r.Total, len(r.Gaps), r.Truncated)
	}
	if p := paroviRucnoUredjaj(rucna, mnogo, models.Umjerenje{}); p.Total != 25 || len(p.Pairs) != stavkiUredjaja || !p.Truncated {
		t.Errorf("mnogo parova %d %d %v", p.Total, len(p.Pairs), p.Truncated)
	}
	if o := odbaceneJa(odbacene); o.Total != 25 || len(o.Latest) != stavkiUredjaja || !o.Truncated || o.ByReason[razlogVrijeme] != 25 {
		t.Errorf("mnogo odbačenih %+v", o)
	}
}

// Ispravak bez preuzetih očitanja nema trenutak početka; prevelika razlika
// je kvar koji se ne ispravlja; ispravak koji nema zadnje očitanje nema ni
// početka.
func TestIspravakOd(t *testing.T) {
	s := models.StanjeIspravka{PomakCm: -7, ImaRucno: true, RucnoCm: 100, SirovoCm: 300, RucnoKad: sadOcitanja}
	if c := ispravakOd(s, nil, models.Umjerenje{}); c == nil || c.SinceAt != nil || !c.TooBig {
		t.Errorf("bez preuzetih %+v", c)
	}
	drugi := []models.Reading{{MeasuredAt: sadOcitanja, LevelCm: new(100), SirovoCm: new(103)}}
	if c := ispravakOd(models.StanjeIspravka{PomakCm: -7}, drugi, models.Umjerenje{}); c == nil || c.SinceAt != nil {
		t.Errorf("drugi ispravak %+v", c)
	}
	if c := ispravakOd(models.StanjeIspravka{}, drugi, models.Umjerenje{}); c != nil {
		t.Errorf("bez ispravka %+v", c)
	}
}

// Procjena, nepouzdano i sumnjivo ručno očitanje ne postavljaju ispravak, pa ne stoje
// ni u parovima ručno/uređaj ni kao zadnje ručno: alat se slaže sam sa
// sobom. Ispravak ostaje −7 iz zadnjeg pouzdanog ručnog.
func TestGetDeviceStatusBezNepouzdanogRucnog(t *testing.T) {
	o, dolina := okolinaUredjaja(t)
	citanja := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "cvor-p"))
	sat := func(h int) time.Time { return sadOcitanja.Add(time.Duration(h) * time.Hour) }
	for _, rd := range []models.Reading{{MeasuredAt: sat(-5), VrstaBiljeske: models.BiljeskaNepouzdano},
		{MeasuredAt: sat(-4), Quality: models.QualityUncertain}, {MeasuredAt: sat(-3), VrstaBiljeske: models.BiljeskaProcjena}} {
		rd.StationID, rd.LevelCm, rd.Source = dolina.ID.String(), new(261), models.ReadingSourceManual
		if err := citanja.Create(context.Background(), &rd); err != nil {
			t.Fatal(err)
		}
	}
	u := pozovi[UredjajJa](t, o.servisUredjaja(t, lazniKvarovi{}, o.ocitanja), izmisljeni("aanic", vodocuvar()), "get_device_status", `{"station":"p-dolina"}`)
	if c := u.Correction; c == nil || c.OffsetCm != -7 {
		t.Errorf("ispravak %+v", c)
	}
	if p := u.ManualVsDevice; p.Total != 2 || p.Pairs[0].ManualCm != 238 {
		t.Errorf("parovi s nepouzdanim ručnim: %+v", p)
	}

	// bez uređaja zadnje ručno je zadnje pouzdano, ne novija procjena
	out := &UredjajJa{PeriodDays: daniUredjaja}
	out.stanjeUredjaja([]models.Reading{{MeasuredAt: sat(-5), LevelCm: new(181)},
		{MeasuredAt: sat(-2), LevelCm: new(185), VrstaBiljeske: models.BiljeskaProcjena}}, nil, nil, models.CekanjeRucnog{}, sadOcitanja)
	if out.LastManual == nil || out.LastManual.LevelCm != 181 {
		t.Errorf("zadnje ručno %+v", out.LastManual)
	}
}

// Uz umjerenje letve stanje uređaja uspoređuje ručno očitanje s vrijednošću
// preračunatom na letvu, a preračunavanje nije ispravak (izmišljeni brojevi).
func TestStanjeUredjajaUzUmjerenje(t *testing.T) {
	u := models.Station{UmjerenjeOdsjecak: new(40.0), UmjerenjeNagib: new(0.5)}.Umjerenje()
	sat := func(h int) time.Time { return sadOcitanja.Add(time.Duration(h) * time.Hour) }
	rd := func(h, letva, uredjaj int) models.Reading {
		return models.Reading{MeasuredAt: sat(h), LevelCm: &letva, SirovoCm: &uredjaj, Source: models.ReadingSourceImport}
	}
	preuzeta := []models.Reading{rd(-40, 200, 140), rd(-20, 260, 170), rd(-1, 300, 190)}
	rucna := []models.Reading{{MeasuredAt: sat(-20), LevelCm: new(263), Source: models.ReadingSourceManual}}
	if p := paroviRucnoUredjaj(rucna, preuzeta, u); p.Total != 1 || p.Pairs[0].DeviceCm != 260 || p.Pairs[0].ManualMinusDeviceCm != 3 {
		t.Errorf("ručno − uređaj %+v", p)
	}
	if r := rupePreuzimanja(preuzeta, u, nil, KvarJa{}, sadOcitanja); r.Total != 2 || r.Gaps[0].EndedWith != "" || r.Gaps[1].EndedWith != "" {
		t.Errorf("rupe bez novog ispravka %+v", r)
	}
	if cm, ima := uredjajBlizu(preuzeta, u, sat(-1)); !ima || cm != 300 {
		t.Errorf("uređaj uz dojavu %d, %v", cm, ima)
	}
	ispravljena := []models.Reading{rd(-3, 252, 170), rd(-2, 262, 175), rd(-1, 292, 190)}
	if c := ispravakOd(models.StanjeIspravka{PomakCm: -8}, ispravljena, u); c == nil || c.SinceAt == nil || !c.SinceAt.Equal(sat(-3)) {
		t.Errorf("ispravak uz umjerenje %+v", c)
	}
}
