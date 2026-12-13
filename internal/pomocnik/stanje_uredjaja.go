package pomocnik

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// Sažeto stanje mjernog uređaja za get_device_status (proba Letvice
// uzivo13): fault je samo zaglavljena vrijednost, pa je model uz rupu od
// 129 h rekao da kvara nema, a zatim da telemetrija ne radi. Rečenice
// složi program iz rupe koja traje, kvara i odbačenih vrijednosti.

// ZadnjeRucnoJa je zadnje ručno očitanje letve u razdoblju
type ZadnjeRucnoJa struct {
	At      time.Time `json:"at"`
	LevelCm int       `json:"level_cm"`
}

// ispadUredjaja: šutnja uređaja dulja od ovoga je ispad, isto pravilo kao
// kod ispravka po ručnom (models.IspadUredjajaSati)
const ispadUredjaja = models.IspadUredjajaSati * time.Hour

// Rečenice ispravka (IspravakOdJa.StatusText)
const (
	ispravakTeren   = "Mjerni uređaj treba provjeriti na terenu."
	ispravakPotvrda = "Razlika iz zadnjeg ručnog očitanja čeka potvrdu sljedećeg ručnog očitanja."
)

// stanjeUredjaja upisuje u odgovor sažeto stanje uređaja (device_state),
// šalje li uređaj i od kada šuti, i zadnje ručno očitanje kad je novije od
// zadnjeg para ručno/uređaj
func (out *UredjajJa) stanjeUredjaja(rucna, preuzeta []models.Reading, odbacene []models.OdbacenaVrijednost, sada time.Time) {
	out.DeviceState = []string{}
	if n := len(preuzeta); n == 0 {
		out.DeviceState = append(out.DeviceState, fmt.Sprintf("U zadnjih %d dana nema nijednog mjerenja mjernog uređaja.", out.PeriodDays))
	} else {
		zadnje := preuzeta[n-1]
		sutnja := sada.Sub(zadnje.MeasuredAt)
		switch {
		case sutnja > ispadUredjaja:
			od := zadnje.LocalTime()
			out.SilentSince = &od
			out.DeviceState = append(out.DeviceState, fmt.Sprintf("Mjerni uređaj ne šalje mjerenja od %s (%.0f h).",
				trenutakRijecima(od), math.Floor(sutnja.Hours())))
		case sutnja > rupaPreuzimanja:
			out.DeviceSending = true
			out.DeviceState = append(out.DeviceState, fmt.Sprintf("Zadnje mjerenje uređaja je od prije %.0f h.", math.Floor(sutnja.Hours())))
		default:
			out.DeviceSending = true
		}
	}
	out.DeviceState = append(out.DeviceState, recenicaKvara(out.Fault, out.DeviceSending)...)
	if r := odbaceneDana(odbacene, sada); r != "" {
		out.DeviceState = append(out.DeviceState, r)
	}
	if r := zadnjeRucno(rucna, out.ManualVsDevice); r != nil {
		out.LastManual = r
		out.DeviceState = append(out.DeviceState, fmt.Sprintf("Letva je ručno očitana %s.", trenutakRijecima(r.At)))
	}
}

// recenicaKvara je rečenica o zaglavljenoj vrijednosti
func recenicaKvara(k KvarJa, salje bool) []string {
	switch {
	case k.Active:
		return []string{"Uređaj šalje istu vrijednost, vjerojatno je zaglavio: " + k.Text}
	case !k.Checked:
		return []string{"Zaglavljenu vrijednost program ovdje ne provjerava (" + k.WhyNotChecked + ")."}
	case salje:
		return []string{"Mjerni uređaj šalje mjerenja; zaglavljena vrijednost nije otkrivena."}
	}
	return nil
}

// odbaceneDana je rečenica o vrijednostima odbačenima u zadnja 24 h; prazno
// kad ih nema
func odbaceneDana(odbacene []models.OdbacenaVrijednost, sada time.Time) string {
	po := map[string]int{}
	n := 0
	for _, o := range odbacene {
		if o.Kad.After(sada.Add(-24 * time.Hour)) {
			po[razlogOdbacivanja(o.Polje)]++
			n++
		}
	}
	if n == 0 {
		return ""
	}
	var dijelovi []string
	for _, r := range slices.Sorted(maps.Keys(po)) {
		dijelovi = append(dijelovi, fmt.Sprintf("%s %d", r, po[r]))
	}
	return fmt.Sprintf("Program je u zadnja 24 h odbacio %d %s uređaja (%s).", n,
		models.UzBrojHR(n, "vrijednost", "vrijednosti", "vrijednosti"), strings.Join(dijelovi, ", "))
}

// zadnjeRucno je zadnje ručno očitanje kad uz njega nema vrijednosti
// uređaja, pa nije u parovima; nil inače
func zadnjeRucno(rucna []models.Reading, parovi ParoviJa) *ZadnjeRucnoJa {
	if len(rucna) == 0 {
		return nil
	}
	z := rucna[len(rucna)-1]
	if len(parovi.Pairs) > 0 && !z.MeasuredAt.After(parovi.Pairs[0].At) {
		return nil
	}
	return &ZadnjeRucnoJa{At: z.LocalTime(), LevelCm: *z.LevelCm}
}

// trenutakRijecima je „8. 12. u 10 h”, a s minutama „13. 12. u 7:19”
func trenutakRijecima(t time.Time) string {
	t = t.In(models.Zagreb)
	if t.Minute() == 0 {
		return fmt.Sprintf("%d. %d. u %d h", t.Day(), int(t.Month()), t.Hour())
	}
	return fmt.Sprintf("%d. %d. u %d:%02d", t.Day(), int(t.Month()), t.Hour(), t.Minute())
}

// statusIspravka je rečenica ispravka: terenska provjera i potvrda
func statusIspravka(c *IspravakOdJa) {
	if c == nil {
		return
	}
	var r []string
	if c.NeedsFieldCheck {
		r = append(r, ispravakTeren)
	}
	if c.AwaitingConfirmation {
		r = append(r, ispravakPotvrda)
	}
	c.StatusText = strings.Join(r, " ")
}
