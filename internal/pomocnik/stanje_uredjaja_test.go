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
	out.stanjeUredjaja(nil, []models.Reading{rd(-140, 200), rd(-129, 200)}, nil, sadOcitanja)
	if out.DeviceSending || out.SilentSince == nil || len(out.DeviceState) != 1 ||
		out.DeviceState[0] != "Mjerni uređaj ne šalje mjerenja od 5. 3. u 0 h (129 h)." {
		t.Errorf("šuti: %+v", out)
	}

	// zadnje prije 3,5 h, ručno očitano 40 min kasnije, bez para
	out = UredjajJa{PeriodDays: 30, Fault: provjeren}
	out.stanjeUredjaja([]models.Reading{rd(-50, 190), rd(-1.5, 205)}, []models.Reading{rd(-3.5, 200)}, nil, sadOcitanja)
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
	out.stanjeUredjaja([]models.Reading{rd(-2, 150)}, []models.Reading{rd(-0.5, 12)}, odb, sadOcitanja)
	if out.LastManual != nil || !slices.Equal(out.DeviceState, []string{
		"Uređaj šalje istu vrijednost, vjerojatno je zaglavio: Uređaj od 9. 3. stoji na 12 cm.",
		"Program je u zadnja 24 h odbacio 3 vrijednosti uređaja (kvar mjernog uređaja 2, lažni skok 1)."}) {
		t.Errorf("zaglavljen: %q", out.DeviceState)
	}

	// bez mjerenja uređaja i bez provjere kvara
	out = UredjajJa{PeriodDays: 7, Fault: KvarJa{WhyNotChecked: "letva nema šifru"}}
	out.stanjeUredjaja(nil, nil, []models.OdbacenaVrijednost{{Kad: sat(-1)}}, sadOcitanja)
	if out.DeviceSending || !slices.Equal(out.DeviceState, []string{"U zadnjih 7 dana nema nijednog mjerenja mjernog uređaja.",
		"Zaglavljenu vrijednost program ovdje ne provjerava (letva nema šifru).",
		"Program je u zadnja 24 h odbacio 1 vrijednost uređaja (izvan raspona 1)."}) {
		t.Errorf("bez uređaja: %q", out.DeviceState)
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
