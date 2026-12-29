package pomocnik

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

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
		"njega (najviše iznad prva), zatim ispod (najmanje do praga prva)."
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
	for _, p := range upotrebljiviPragovi(st.UsporediviPragovi(*razina)) {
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
// redom stadija; letvu bez vodostaja i akumulaciju pragoviSada ne dovodi
func sviPragoviLetve(st models.Station, razina *int) []PragLetveJa {
	var out []PragLetveJa
	for _, p := range upotrebljiviPragovi(st) {
		out = append(out, pragLetve(st, razina, p.faza))
	}
	return out
}

// stadij je stadij iz ulaza threshold; ok je false kad threshold nije zadan
func (u upitZadnjih) stadij() (f models.DefensePhase, ok bool, err error) {
	if u.Threshold == "" {
		return "", false, nil
	}
	if f, ok = stadijiPraga[u.Threshold]; !ok {
		return "", false, ErrNepoznatPrag
	}
	return f, true, nil
}

// Granice odgovora s threshold: bez filtra popis svih letava s usporedbom
// bio bi veći od granice rezultata na /mcp (NajviseRezultata)
const (
	najviseUPoretku     = 15
	najviseIzvanPoretka = 40
)

// IzvanPoretkaJa je letva koja nije u poretku prema pragu, s razlogom. Kad
// je uz kvar uređaja ipak na nekom pragu, uz nju stoji koji je to prag i
// otkud je, da se ne previdi.
type IzvanPoretkaJa struct {
	Code      string `json:"code,omitempty"`
	Name      string `json:"name"`
	Water     string `json:"water,omitempty"`
	Reason    string `json:"reason"`
	Threshold string `json:"threshold_reached,omitempty"`
	StadijUzKvarJa
}

// izvanPoretka je letva z izvan poretka zbog razloga; threshold_note se
// izostavlja, jer isto kaže razlog.
func izvanPoretka(z ZadnjeJa, razlog string) IzvanPoretkaJa {
	out := IzvanPoretkaJa{Code: z.Code, Name: z.Name, Water: z.Water, Reason: razlog}
	if z.Threshold != "" && z.ThresholdStatus != "" {
		out.Threshold, out.StadijUzKvarJa = z.Threshold, z.StadijUzKvarJa
		out.ThresholdNote = ""
	}
	return out
}

// Razlozi zbog kojih letva nije u poretku prema pragu
const (
	razlogCekaRucno     = "mjerni uređaj čeka ručno očitanje"
	razlogStaro         = "zadnje mjerenje prije %.0f h"
	razlogUpitnoVrijeme = "vrijeme mjerenja je upitno"
)

// premaPragu puni odgovor uz threshold. U poretku su letve s pragom tog
// stadija upisanim brojem, svježim mjerenjem i bez kvara uređaja, najviše
// najviseUPoretku najbližih pragu. Letve s kvarom ili starim mjerenjem
// idu zasebno s razlogom, a letve bez praga tog stadija samo se broje.
// Letva kojoj je zadnje očitanje ručno ostaje u poretku i uz kvar uređaja.
func (iz IzvoriOcitanja) premaPragu(ctx context.Context, out *OdgovorZadnjih, letve []letvaUzSazetak, f models.DefensePhase, sad time.Time) {
	znak := iz.znakoviUredjaja(ctx, sad)
	for _, l := range letve {
		z := iz.zadnjeUzKvar(ctx, l, sad)
		z.DeviceNote = znak(ctx, l)
		p := pragLetve(l.st, l.g.Latest.LevelCm, f)
		if p.Cm == nil {
			out.WithoutThreshold++
			continue
		}
		if razlog := iz.razlogIzvanPoretka(ctx, l.st, z); razlog != "" {
			out.OutsideOrder = append(out.OutsideOrder, izvanPoretka(z, razlog))
			continue
		}
		z.VsThreshold = &p
		out.Stations = append(out.Stations, z)
	}
	poredajPremaPragu(out.Stations)
	out.Stations, out.Omitted = prvih(out.Stations, najviseUPoretku)
	out.OutsideOrder, out.OutsideOmitted = prvih(out.OutsideOrder, najviseIzvanPoretka)
	out.Total = len(out.Stations)
	if out.Total > 0 {
		out.Order = fmt.Sprintf(napomenaPoretka, strings.Replace(pragStadija(f), "prag ", "pragu ", 1))
	}
	out.Note = napomenaPremaPragu(*out)
}

// razlogIzvanPoretka kaže zašto vodostaj letve nije za poredak: ručna oznaka
// kvara, staro ili upitno mjerenje, kvar uređaja ili vrijednosti uređaja
// koje čekaju ručno očitanje; prazno kad je za poredak. Uz ručnu oznaku je
// razlog uvijek kvar, i kad je zadnje dobro očitanje ručno ili staro, jer
// sadašnjeg vodostaja nema. Zadnje ručno očitanje je za poredak i kad je
// uređaj u kvaru, jer vodostaj nije iz uređaja. Kad se kvar ne da
// provjeriti, letva ostaje u poretku.
func (iz IzvoriOcitanja) razlogIzvanPoretka(ctx context.Context, st models.Station, z ZadnjeJa) string {
	switch {
	case z.oznacen:
		return razlogKvara(KvarJa{oznacen: true})
	case z.Stale:
		return fmt.Sprintf(razlogStaro, z.AgeHours)
	case z.TimeNote != "":
		return razlogUpitnoVrijeme
	case z.Source == IzvorRucno:
		return ""
	}
	if k := iz.kvarLetve(ctx, st.Code); k.Active {
		return razlogKvara(k)
	}
	if iz.Ocitanja.StanjeIspravka(ctx, st.ID.String(), iz.Sat()).Cekanje().Ceka() {
		return razlogCekaRucno
	}
	return ""
}

// razlogKvara je natpis kvara kao na stranici (models.NatpisKvara), malim
// slovom i bez točke, za razlog izvan poretka
func razlogKvara(k KvarJa) string {
	n := strings.TrimSuffix(models.NatpisKvara(k.oznacen, k.ProbablyBottom), ".")
	return strings.ToLower(n[:1]) + n[1:]
}

// prvih ostavlja prvih n i kaže koliko ih je izostavljeno
func prvih[T any](s []T, n int) ([]T, int) {
	if len(s) <= n {
		return s, 0
	}
	return s[:n], len(s) - n
}

// napomenaPremaPragu kaže što nije u poretku ili nije prikazano, a kad
// nema nijedne letve, isto što i prazan popis
func napomenaPremaPragu(o OdgovorZadnjih) string {
	var dijelovi []string
	if o.Total == 0 && len(o.OutsideOrder) > 0 {
		dijelovi = append(dijelovi, "Nijedna letva s tim pragom nije u poretku: sve imaju staro mjerenje, upitno "+
			"vrijeme, kvar mjernog uređaja ili čekaju ručno očitanje, pa su navedene zasebno.")
	}
	if o.Omitted > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("Još %d %s dalje od praga. Ostale se vide kad se upit suzi na vodu ili sektor.",
			o.Omitted, models.UzBrojHR(o.Omitted, "letva je", "letve su", "letava je")))
	}
	if o.OutsideOmitted > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("Izvan poretka još %d %s.", o.OutsideOmitted,
			models.UzBrojHR(o.OutsideOmitted, "letva nije prikazana", "letve nisu prikazane", "letava nije prikazano")))
	}
	if o.WithoutThreshold > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("Bez praga tog stadija upisanog brojem, pa izvan poretka: %d %s.",
			o.WithoutThreshold, models.UzBrojHR(o.WithoutThreshold, "letva", "letve", "letava")))
	}
	if len(dijelovi) == 0 && len(o.OutsideOrder) == 0 {
		return napomenaPraznog(o.Total, savjetFiltra)
	}
	return strings.Join(dijelovi, " ")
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
