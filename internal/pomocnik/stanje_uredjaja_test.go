package pomocnik

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Sažeto stanje izmišljene letve: uređaj šuti dulje od ispada, kratko
// kasni ili šalje; zaglavljena vrijednost; odbačeno u zadnja 24 h; ručno
// očitanje novije od zadnjeg para. sadOcitanja je 10. 3. u 9 h po našem.
func TestStanjeUredjaja(t *testing.T) {
	sat := func(h float64) time.Time { return sadOcitanja.Add(time.Duration(h * float64(time.Hour))) }
	rd := func(h float64, cm int) models.Reading { return models.Reading{MeasuredAt: sat(h), LevelCm: new(cm)} }
	provjeren := KvarJa{Checked: true}

	// šuti 129 h: od 4. 3. u 12 h
	out := UredjajJa{PeriodDays: 30, Fault: provjeren}
	out.stanjeUredjaja(nil, []models.Reading{rd(-140, 200), rd(-129, 200)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if out.DeviceSending || out.SilentSince == nil || len(out.DeviceState) != 1 ||
		out.DeviceState[0] != "Mjerni uređaj ne šalje mjerenja od 5. 3. u 0 h (129 h)." {
		t.Errorf("šuti: %+v", out)
	}

	// zadnje prije 3,5 h, ručno očitano 40 min kasnije, bez para
	out = UredjajJa{PeriodDays: 30, Fault: provjeren}
	out.stanjeUredjaja([]models.Reading{rd(-50, 190), rd(-1.5, 205)}, []models.Reading{rd(-3.5, 200)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if !out.DeviceSending || out.SilentSince != nil || out.LastManual == nil || out.LastManual.LevelCm != 205 ||
		!slices.Equal(out.DeviceState, []string{"Zadnje mjerenje uređaja je od prije 3 h.",
			"Mjerni uređaj šalje mjerenja; zaglavljena vrijednost nije otkrivena.",
			"Letva je ručno očitana 10. 3. u 7:30."}) {
		t.Errorf("kratka rupa: %q", out.DeviceState)
	}

	// šalje, ali zaglavljeno; odbačeno u zadnja 24 h (staro ne broji); ručno je u paru
	od := sat(-20).In(models.Zagreb)
	out = UredjajJa{PeriodDays: 30, Fault: KvarJa{Checked: true, Active: true, Since: &od, Text: "Uređaj od 9. 3. stoji na 12 cm."},
		ManualVsDevice: ParoviJa{Pairs: []ParJa{{At: sat(-2).In(models.Zagreb)}}}}
	odb := []models.OdbacenaVrijednost{{Kad: sat(-2), Polje: models.PoljeKvar}, {Kad: sat(-3), Polje: models.PoljeKvar},
		{Kad: sat(-4), Polje: models.PoljeSkok}, {Kad: sat(-30), Polje: models.PoljeVrijeme}}
	out.stanjeUredjaja([]models.Reading{rd(-2, 150)}, []models.Reading{rd(-0.5, 12)}, odb, models.CekanjeRucnog{}, sadOcitanja)
	if out.LastManual != nil || !slices.Equal(out.DeviceState, []string{
		"Uređaj šalje istu vrijednost, vjerojatno je zaglavio: Uređaj od 9. 3. stoji na 12 cm.",
		"Program je u zadnja 24 h odbacio 3 vrijednosti uređaja (kvar mjernog uređaja 2, lažni skok 1)."}) {
		t.Errorf("zaglavljen: %q", out.DeviceState)
	}

	// bez mjerenja uređaja: o provjeri zaglavljene vrijednosti nema rečenice
	out = UredjajJa{PeriodDays: 7, Fault: KvarJa{WhyNotChecked: "letva nema šifru"}}
	out.stanjeUredjaja(nil, nil, []models.OdbacenaVrijednost{{Kad: sat(-1)}}, models.CekanjeRucnog{}, sadOcitanja)
	if out.DeviceSending || !slices.Equal(out.DeviceState, []string{"U zadnjih 7 dana nema nijednog mjerenja mjernog uređaja.",
		"Program je u zadnja 24 h odbacio 1 vrijednost uređaja (izvan raspona 1)."}) {
		t.Errorf("bez uređaja: %q", out.DeviceState)
	}

	// C: letva koja se očitava samo ručno
	out = UredjajJa{PeriodDays: 30, Fault: provjeren}
	out.stanjeUredjaja([]models.Reading{rd(-26, 180), rd(-2, 182)}, nil, nil, models.CekanjeRucnog{}, sadOcitanja)
	if out.LastManual == nil || !slices.Equal(out.DeviceState, []string{"Letva u zadnjih 30 dana ima samo ručna očitanja.",
		"Letva je ručno očitana 10. 3. u 7 h."}) {
		t.Errorf("samo ručna: %q", out.DeviceState)
	}

	// B: izuzeta iz provjere kvara, a šalje
	out = UredjajJa{PeriodDays: 30, Fault: KvarJa{WhyNotChecked: "letva je izuzeta iz provjere kvara"}}
	out.stanjeUredjaja(nil, []models.Reading{rd(-0.5, 300)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if !slices.Equal(out.DeviceState, []string{
		"Mjerni uređaj šalje mjerenja; zaglavljenu vrijednost program ovdje ne provjerava (letva je izuzeta iz provjere kvara)."}) {
		t.Errorf("izuzeta: %q", out.DeviceState)
	}
}

// A: uređaj koji je zaglavio pa prestao slati ima kvar u prošlom vremenu;
// odskočio uređaj ne „šalje istu vrijednost”
func TestStanjeUredjajaKvarIPrestanak(t *testing.T) {
	sat := func(h float64) time.Time { return sadOcitanja.Add(time.Duration(h * float64(time.Hour))) }
	rd := func(h float64, cm int) models.Reading { return models.Reading{MeasuredAt: sat(h), LevelCm: new(cm)} }
	zaglavljen := KvarJa{Checked: true, Active: true, Text: "Mjerenje stoji na 87 cm od 4. 3. u 9 h, već 13 h.", cm: 87}
	odskocio := KvarJa{Checked: true, Active: true, Text: "Mjerenje je skočilo na oko 912 cm.", odskocio: true, cm: 912}

	out := UredjajJa{PeriodDays: 30, Fault: zaglavljen}
	out.stanjeUredjaja(nil, []models.Reading{rd(-163, 87), rd(-150, 87)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if !slices.Equal(out.DeviceState, []string{"Mjerni uređaj ne šalje mjerenja od 4. 3. u 3 h (150 h).",
		"Prije nego je prestao slati, uređaj je stalno javljao istu vrijednost (87 cm)."}) {
		t.Errorf("zaglavio pa prestao: %q", out.DeviceState)
	}
	out = UredjajJa{PeriodDays: 30, Fault: odskocio}
	out.stanjeUredjaja(nil, []models.Reading{rd(-10, 912)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if !slices.Equal(out.DeviceState, []string{"Mjerni uređaj ne šalje mjerenja od 9. 3. u 23 h (10 h).",
		"Prije nego je prestao slati, uređaj je javljao vrijednosti daleko od prave razine (oko 912 cm)."}) {
		t.Errorf("odskočio pa prestao: %q", out.DeviceState)
	}
	out = UredjajJa{PeriodDays: 30, Fault: odskocio}
	out.stanjeUredjaja(nil, []models.Reading{rd(-0.5, 912)}, nil, models.CekanjeRucnog{}, sadOcitanja)
	if !slices.Equal(out.DeviceState, []string{"Uređaj šalje vrijednosti daleko od prave razine: Mjerenje je skočilo na oko 912 cm."}) {
		t.Errorf("odskočio: %q", out.DeviceState)
	}
	// kvar koji je označio operater: samo rečenica oznake, i kad uređaj šuti
	oznacen := KvarJa{Checked: true, Active: true, Text: "Mjerni uređaj je u kvaru od 9. 3. u 8 h (označio operater).", oznacen: true}
	for _, h := range []float64{-0.5, -10} {
		out = UredjajJa{PeriodDays: 30, Fault: oznacen}
		out.stanjeUredjaja(nil, []models.Reading{rd(h, 100)}, nil, models.CekanjeRucnog{}, sadOcitanja)
		if s := out.DeviceState[len(out.DeviceState)-1]; s != "Mjerni uređaj je u kvaru od 9. 3. u 8 h (označio operater). Ni prognoza ni stadij obrane ne uzimaju njegova očitanja." {
			t.Errorf("označen (%v h): %q", h, out.DeviceState)
		}
	}
}

// Ispravak kaže riječima treba li uređaj provjeriti na terenu i čeka li
// razlika potvrdu
func TestStatusIspravka(t *testing.T) {
	statusIspravka(nil)
	c := &IspravakOdJa{IspravakJa: IspravakJa{NeedsFieldCheck: true, AwaitingConfirmation: true}}
	statusIspravka(c)
	if c.StatusText != ispravakTeren+" "+ispravakPotvrda || !strings.Contains(c.StatusText, "treba provjeriti na terenu") {
		t.Errorf("status %q", c.StatusText)
	}
	c = &IspravakOdJa{}
	if statusIspravka(c); c.StatusText != "" {
		t.Errorf("bez statusa %q", c.StatusText)
	}
}
