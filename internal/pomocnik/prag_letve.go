package pomocnik

import (
	"sort"

	"gocop/internal/models"
)

// PragLetveJa je zadnji vodostaj prema jednom pragu letve, izračunat u
// alatu: model razliku ne računa i ne uspoređuje sam (Odluke 5. 12. 2026.).
// Kad je prag dosegnut, AboveCm kaže za koliko je vodostaj na pragu ili
// iznad njega, a inače MissingCm koliko do praga nedostaje. Kad usporedbe
// nema, Note kaže zašto.
type PragLetveJa struct {
	Threshold string `json:"threshold"`
	Cm        *int   `json:"threshold_cm,omitempty"`
	Reached   bool   `json:"reached"`
	AboveCm   *int   `json:"above_cm,omitempty"`
	MissingCm *int   `json:"missing_cm,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Napomene uz usporedbu s jednim pragom
const (
	nemaPragaStadija = "Letva nema prag tog stadija upisan brojem, pa se s njim ne uspoređuje."
	napomenaPoretka  = "Poredano od letve najbliže %s prema najdaljoj: prvo letve na pragu ili iznad " +
		"njega (najviše iznad prva), zatim ispod (najmanje do praga prva), na kraju letve bez usporedbe."
)

// stadijiPraga su vrijednosti ulaza threshold redom stadija
var stadijiPraga = map[string]models.DefensePhase{
	"prep":      models.PhasePrep,
	"regular":   models.PhaseRegular,
	"emergency": models.PhaseEmergency,
	"state":     models.PhaseState,
}

// pragLetve uspoređuje vodostaj s pragom stadija f istim pravilom kao
// pragoviSada: prag je dosegnut kad je vodostaj na njemu ili iznad
func pragLetve(st models.Station, razina *int, f models.DefensePhase) PragLetveJa {
	out := PragLetveJa{Threshold: pragStadija(f)}
	switch {
	case st.KotaNM:
		out.Note = pragoviKota
		return out
	case razina == nil:
		out.Note = pragoviBezOcitanj
		return out
	}
	for _, p := range upotrebljiviPragovi(st) {
		if p.faza != f {
			continue
		}
		cm := *p.prag.Cm
		out.Cm = &cm
		if d := *razina - cm; d >= 0 {
			out.Reached, out.AboveCm = true, &d
		} else {
			fali := -d
			out.MissingCm = &fali
		}
		return out
	}
	out.Note = nemaPragaStadija
	return out
}

// sviPragoviLetve je vodostaj prema svakom pragu letve upisanom brojem,
// redom stadija
func sviPragoviLetve(st models.Station, razina *int) []PragLetveJa {
	if st.KotaNM || razina == nil {
		return nil
	}
	var out []PragLetveJa
	for _, p := range upotrebljiviPragovi(st) {
		out = append(out, pragLetve(st, razina, p.faza))
	}
	return out
}

// poredajPremaPragu slaže letve od najbliže pragu prema najdaljoj: letve
// na pragu ili iznad njega prve (najviše iznad prva), zatim one ispod
// (najmanje do praga prva), a letve bez usporedbe na kraj, redom kojim
// su bile
func poredajPremaPragu(letve []ZadnjeJa) {
	sort.SliceStable(letve, func(i, j int) bool {
		return kljucPraga(letve[i].VsThreshold) < kljucPraga(letve[j].VsThreshold)
	})
}

// kljucPraga je mjesto letve u poretku: manji je bliže pragu
func kljucPraga(p *PragLetveJa) int {
	switch {
	case p == nil || p.Cm == nil:
		return 1 << 30
	case p.Reached:
		return -*p.AboveCm
	}
	return *p.MissingCm
}
