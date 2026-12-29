package pomocnik

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Brojevi u ovoj provjeri su izmišljeni.

// Letva bez mjerenja u satu izdanja nema now_level_cm: broj prognoze stoji
// samo kao computed_now_cm, a now_not_measured kaže zašto, i u get_forecast
// i u pregledu.
func TestSadaBezMjerenja(t *testing.T) {
	izd := valIzdanja()
	izd.SadaCm, izd.SadaRacun, izd.BezMjerenja = nil, new(215.4), "u zadnja 24 h nema mjerenja"
	zelim := "Sadašnji vodostaj nije potvrđen mjerenjem: u zadnja 24 h nema mjerenja. " +
		"Broj uz njega je onaj od kojeg prognoza polazi, a ne mjerenje vode."
	o := novaOkolinaOcitanja(t)
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.NowLevelCm != nil || out.ComputedNowCm == nil || *out.ComputedNowCm != 215 || out.NowNotMeasured != zelim ||
		out.NowFlowM3s != nil {
		t.Errorf("get_forecast: sada %v, izračunato %v, %q", out.NowLevelCm, out.ComputedNowCm, out.NowNotMeasured)
	}
	u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd})
	if u.NowLevelCm != nil || u.ComputedNowCm == nil || u.NotMeasured != zelim {
		t.Errorf("pregled: %+v", u)
	}
	// izmjerena letva rečenicu nema
	if u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: valIzdanja()}); u.NotMeasured != "" {
		t.Errorf("izmjerena: %q", u.NotMeasured)
	}
}

// Kad prognoza polazi od očitanja uređaja iz kvara, now_level_cm je zadnje
// dobro mjerenje, a computed_now_note kaže da broj prognoze nije izračun.
func TestRacunIzKvara(t *testing.T) {
	izd := valIzdanja()
	kad := izd.Izdano.Add(-14 * time.Hour)
	izd.SadaCm, izd.SadaKad, izd.SadaRacun, izd.RacunIzKvara = new(120.0), &kad, new(1400.0), "mjerni uređaj je u kvaru"
	zelim := "Ovaj broj nije izračunat iz letvi uzvodno, nego dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode. Prognoza polazi od njega: " +
		"mjerni uređaj je u kvaru."
	o := novaOkolinaOcitanja(t)
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.NowLevelCm == nil || *out.NowLevelCm != 120 || out.ComputedNowNote != zelim || out.NowNotMeasured != "" {
		t.Errorf("get_forecast: sada %v, %q", out.NowLevelCm, out.ComputedNowNote)
	}
	if u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd}); u.ComputedNote != zelim {
		t.Errorf("pregled: %q", u.ComputedNote)
	}
	// bez broja prognoze nema ni rečenice
	izd.SadaRacun = nil
	if u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd}); u.ComputedNote != "" {
		t.Errorf("bez broja prognoze: %q", u.ComputedNote)
	}
}

// Kad se uređaj ne slaže s ručnim, krivo može biti i ručno: rečenica ne
// kaže da broj nije mjerenje vode, nego da treba provjeriti oba. Uz ručno
// očitanje u now_level_cm now_device_note kaže koliko javlja uređaj.
func TestRazlikaUredjajaIRucnog(t *testing.T) {
	izd := valIzdanja()
	izd.SadaCm, izd.SadaRacun, izd.RacunIzKvara = new(130.0), new(400.0), RazlogRazlikaRucno
	zelim := "Ovaj broj dolazi od očitanja mjernog uređaja. Od ručnog se razlikuje više od 150 cm, pa provjeri oba. " +
		"Prognoza polazi od njega."
	u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd})
	if u.ComputedNote != zelim || strings.Contains(u.ComputedNote, "nije mjerenje vode") {
		t.Errorf("pregled: %q", u.ComputedNote)
	}
	izd = valIzdanja()
	izd.UredjajNeSlaze = "mjerni uređaj javlja 400 cm, ne slaže se s ručnim očitanjem"
	o := novaOkolinaOcitanja(t)
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.NowDeviceNote != izd.UredjajNeSlaze {
		t.Errorf("get_forecast: %q", out.NowDeviceNote)
	}
	if u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd}); u.DeviceNote != izd.UredjajNeSlaze {
		t.Errorf("pregled: %q", u.DeviceNote)
	}
}

// Uz uređaj koji prognoza ne uzima now_device_note kaže zašto i je li broj u
// now_level_cm ručno očitanje.
func TestNapomenaUredjajaUKvaru(t *testing.T) {
	const kvar = "mjerni uređaj je u kvaru od 20. 9. u 0 h"
	for _, s := range []struct {
		izd   IzdanjeLetve
		zelim string
	}{
		{IzdanjeLetve{}, ""},
		{IzdanjeLetve{StanjeUredjaja: kvar, SadaRucno: true}, kvar + ", prognoza ga ne uzima, a now_level_cm je ručno očitanje"},
		{IzdanjeLetve{StanjeUredjaja: kvar}, kvar + ", prognoza ga ne uzima, a now_level_cm je zadnje dobro mjerenje"},
		{IzdanjeLetve{StanjeUredjaja: kvar, SadaRucno: true, UredjajNeSlaze: "uređaj javlja drugo"},
			"uređaj javlja drugo; " + kvar + ", prognoza ga ne uzima, a now_level_cm je ručno očitanje"},
	} {
		if g := s.izd.napomenaUredjaja(); g != s.zelim {
			t.Errorf("%q, želim %q", g, s.zelim)
		}
	}
}

// Na profilu letva bez mjerenja u terminu sada nema level_cm ni
// threshold_reached: broj od kojeg prognoza polazi ide kao computed_cm, a
// not_measured kaže zašto. U terminu prognoze i izmjerena letva ostaju kakve
// jesu.
func TestProfilSadaBezMjerenja(t *testing.T) {
	l := LetvaUzduznog{NulaCm: 100, DugiMedijanCm: 90, Razina: "prep", BezMjerenja: "mjerni uređaj je u kvaru",
		Termini: map[int]VrijednostTermina{0: {Cm: 1400, Dolje: 1400, Gore: 1400}, 24: {Cm: 130, Dolje: 120, Gore: 140}}}
	sada := letvaProfilaJa(l, 0)
	if sada.LevelCm != nil || sada.VsZeroCm != nil || sada.VsMedian10yCm != nil || sada.Threshold != "" ||
		sada.ComputedCm == nil || *sada.ComputedCm != 1400 || !strings.HasPrefix(sada.NotMeasured, "Sadašnji vodostaj nije potvrđen mjerenjem: mjerni uređaj je u kvaru.") {
		t.Errorf("sada: %+v", sada)
	}
	if za24 := letvaProfilaJa(l, 24); za24.LevelCm == nil || *za24.LevelCm != 130 || za24.NotMeasured != "" {
		t.Errorf("+24 h: %+v", za24)
	}
	l.BezMjerenja = ""
	if sada := letvaProfilaJa(l, 0); sada.LevelCm == nil || *sada.LevelCm != 1400 || sada.Threshold == "" || sada.NotMeasured != "" {
		t.Errorf("izmjereno: %+v", sada)
	}
}

// Na profilu, kad prognoza letve polazi od očitanja iz kvara, uz
// computed_cm stoji computed_now_note, istog imena i teksta kao u
// get_forecast; bez razloga ga nema. Opis alata to spominje.
func TestProfilRacunIzKvara(t *testing.T) {
	kad := time.Date(2026, 10, 12, 2, 0, 0, 0, time.UTC)
	l := LetvaUzduznog{NulaCm: 100, SadaKad: &kad, SadaRacunCm: new(1400.0), RacunIzKvara: "mjerni uređaj je u kvaru",
		Termini: map[int]VrijednostTermina{0: {Cm: 120, Dolje: 120, Gore: 120}, 24: {Cm: 130, Dolje: 120, Gore: 140}}}
	zelim := "Ovaj broj nije izračunat iz letvi uzvodno, nego dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode. Prognoza polazi od njega: " +
		"mjerni uređaj je u kvaru."
	if sada := letvaProfilaJa(l, 0); sada.ComputedCm == nil || *sada.ComputedCm != 1400 || sada.ComputedNowNote != zelim ||
		sada.LevelCm == nil || *sada.LevelCm != 120 {
		t.Errorf("sada: %+v", sada)
	}
	if za24 := letvaProfilaJa(l, 24); za24.ComputedNowNote != "" || za24.ComputedCm != nil {
		t.Errorf("+24 h: %+v", za24)
	}
	l.RacunIzKvara = RazlogRazlikaRucno
	if sada := letvaProfilaJa(l, 0); sada.ComputedNowNote != RecenicaRazlikaRucno+" Prognoza polazi od njega." {
		t.Errorf("razlika s ručnim: %q", sada.ComputedNowNote)
	}
	l.RacunIzKvara = ""
	if sada := letvaProfilaJa(l, 0); sada.ComputedNowNote != "" || sada.ComputedCm == nil {
		t.Errorf("izračunato iz uzvodnih: %+v", sada)
	}
	for _, a := range AlatiPovijesti(IzvoriPovijesti{}) {
		if a.Ime == "get_longitudinal_profile" && !strings.Contains(a.Opis, "computed_now_note") {
			t.Errorf("opis alata ne spominje computed_now_note: %s", a.Opis)
		}
	}
}

// Polja „sada” koja sjemenka prognoze spominje (now_…, computed_now_…)
// postoje u odgovoru get_forecast, pod istim imenom.
func TestSjemenkaPrognozeImenaPoljaSada(t *testing.T) {
	b, err := ugradjene.ReadFile("sjemenke/prognoza.md")
	if err != nil {
		t.Fatal(err)
	}
	polja := map[string]bool{}
	tip := reflect.TypeFor[OdgovorPrognoze]()
	for i := range tip.NumField() {
		polja[strings.Split(tip.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	spomenuta := regexp.MustCompile("`((?:computed_)?now_[a-z0-9_]+)`").FindAllStringSubmatch(string(b), -1)
	if len(spomenuta) < 4 {
		t.Fatalf("sjemenka spominje samo %d polja sada", len(spomenuta))
	}
	for _, m := range spomenuta {
		if !polja[m[1]] {
			t.Errorf("sjemenka spominje %s, a get_forecast to polje nema", m[1])
		}
	}
}
