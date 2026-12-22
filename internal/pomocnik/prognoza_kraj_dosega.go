package pomocnik

import (
	"context"
	"fmt"
	"math"
	"time"

	"gocop/internal/models"
)

// Napomene uz prognozu bez vrha unutar dosega (proba Letvice uzivo9,
// 13. 12. 2026.: zadnji dan rasta nazvan je vrhom)
const (
	napomenaRasteDoKraja = "Vrh nije unutar prognoze: voda raste do kraja dosega (do %s). Zadnja vrijednost nije vrh."
	napomenaPadaDoKraja  = "Vala nema unutar prognoze: voda pada do kraja dosega (do %s). Zadnja vrijednost nije najniža."
)

// krajDosega kaže raste li voda ili pada do zadnjeg sata zaslona, kad
// vrha unutar dosega nema, i napomenu koja to kaže. Prvo je sadašnji
// vodostaj, a bez njega prva vrijednost niza.
func (p prognozaLetve) krajDosega() (rasteDoKraja bool, napomena *NapomenaJa) {
	n := p.izd.Zaslon
	prvi := prviSat(n)
	if prvi < 0 {
		return false, nil
	}
	vrh, zadnji := najvisiSat(n)
	pocetak := n[prvi].Vrijednost
	if p.izd.SadaCm != nil {
		pocetak = *p.izd.SadaCm
	}
	kraj := danISat(p.izd.Izdano.Add(time.Duration(zadnji) * time.Hour))
	switch {
	case n[zadnji].Vrijednost >= n[vrh].Vrijednost && n[zadnji].Vrijednost > pocetak:
		return true, &NapomenaJa{What: fmt.Sprintf(napomenaRasteDoKraja, kraj)}
	case n[vrh].Vrijednost <= pocetak && n[zadnji].Vrijednost < pocetak:
		return false, &NapomenaJa{What: fmt.Sprintf(napomenaPadaDoKraja, kraj)}
	}
	return false, nil
}

// prviSat je prvi sat niza s vrijednošću; −1 kad je nema
func prviSat(n []SatNiza) int {
	for h, v := range n {
		if v.Ima {
			return h
		}
	}
	return -1
}

// danISat je trenutak kao „19. 12. u 7 h” (naše vrijeme)
func danISat(t time.Time) string {
	t = t.In(models.Zagreb)
	return fmt.Sprintf("%d. %d. u %d h", t.Day(), int(t.Month()), t.Hour())
}

// PragoviPrognozeJa je usporedba najviše gornje granice pojasa na zaslonu
// s pragovima letve: dosegnuti prag i najbliži viši, s visinama. Nije
// proglašena obrana.
type PragoviPrognozeJa struct {
	BandHighCm     *int       `json:"highest_band_high_cm"`
	At             *time.Time `json:"at,omitempty"`
	AtNote         string     `json:"at_note,omitempty"`
	Reached        string     `json:"reached,omitempty"`
	ReachedCm      *int       `json:"reached_cm,omitempty"`
	AboveReachedCm *int       `json:"above_reached_cm,omitempty"`
	Next           string     `json:"next,omitempty"`
	NextCm         *int       `json:"next_cm,omitempty"`
	ToNextCm       *int       `json:"to_next_cm,omitempty"`
	Note           string     `json:"note,omitempty"`
}

// pragoviBezPrognoze: zaslon nema nijedne vrijednosti
const pragoviBezPrognoze = "Naša prognoza nema vrijednosti, pa se s pragovima ne uspoređuje."

// Rečenice uz sat najviše gornje granice pojasa, koji često nije ni među
// terminima zaslona ni među danima u 7 h
const (
	pragoviZadnjiSat = "To je zadnji sat prognoze. Pojas nesigurnosti s vremenom raste, pa mu je gornja granica " +
		"najviša na kraju dosega; to nije vrh vala."
	pragoviSatVrha = "To je sat vrha vala (peak)."
)

// pragoviPrognoze uspoređuje najvišu gornju granicu pojasa na zaslonu s
// pragovima letve, istim pravilom kao vs_thresholds u get_station
func (p prognozaLetve) pragoviPrognoze() PragoviPrognozeJa {
	sat, gore := -1, 0.0
	for h, v := range p.izd.Zaslon {
		if g := max(v.Gore, v.Vrijednost); v.Ima && (sat < 0 || g > gore) {
			sat, gore = h, g
		}
	}
	if sat < 0 {
		return PragoviPrognozeJa{Note: pragoviBezPrognoze}
	}
	cm := int(math.Round(gore))
	at := p.izd.Izdano.Add(time.Duration(sat) * time.Hour).In(models.Zagreb)
	s := pragoviSada(*p.st, &cm)
	return PragoviPrognozeJa{BandHighCm: &cm, At: &at, AtNote: p.biljeskaSata(sat), Reached: s.Reached, ReachedCm: s.ReachedCm,
		AboveReachedCm: s.AboveReachedCm, Next: s.Next, NextCm: s.NextCm, ToNextCm: s.ToNextCm, Note: s.Note}
}

// biljeskaSata je rečenica uz sat najviše gornje granice pojasa: zadnji sat
// prognoze ili sat vrha vala, samo kad vrh postoji (vrh). Voda koja pada od
// sada i val niži od sadašnjeg vodostaja vrha nemaju.
func (p prognozaLetve) biljeskaSata(sat int) string {
	if _, zadnji := najvisiSat(p.izd.Zaslon); sat == zadnji {
		return pragoviZadnjiSat
	}
	if v := p.vrh(); v != nil && v.Hours == sat {
		return pragoviSatVrha
	}
	return ""
}

// ProglasenaObranaJa je proglašeni stadij obrane na dionicama letve sada,
// uz prognozu, da model stadij ne zaključuje iz prognoze
type ProglasenaObranaJa struct {
	Note     string          `json:"note"`
	Sections []ObranaLetveJa `json:"sections"`
}

// ObranaLetveJa je proglašeni stadij jedne dionice
type ObranaLetveJa struct {
	Code  string `json:"code"`
	Phase string `json:"phase"`
}

// Rečenice uz proglašenu obranu
const (
	obranaProglasena  = "proglašeno sada, nije prognoza"
	obranaBezDionica  = "Letva nije ni na jednoj dionici, pa uz nju nema proglašene obrane."
	obranaNijeProcita = "stanje obrane nije pročitano"
)

// proglasenaObrana je stadij proglašen sada na dionicama letve; kad se ne
// da pročitati, rečenica to kaže, a popis je prazan
func (iz IzvoriPrognoze) proglasenaObrana(ctx context.Context, k Korisnik, st models.Station) ProglasenaObranaJa {
	if len(st.SectionCodes) == 0 {
		return ProglasenaObranaJa{Note: obranaBezDionica, Sections: []ObranaLetveJa{}}
	}
	nije := ProglasenaObranaJa{Note: obranaNijeProcita, Sections: []ObranaLetveJa{}}
	if iz.Obrana == nil {
		return nije
	}
	sad := time.Now
	if iz.Obrana.Sat != nil {
		sad = iz.Obrana.Sat
	}
	c, err := iz.Obrana.citacObrane(ctx, k, sad())
	if err != nil {
		return nije
	}
	out := ProglasenaObranaJa{Note: obranaProglasena, Sections: []ObranaLetveJa{}}
	for _, sifra := range st.SectionCodes {
		s, err := iz.Obrana.nadjiDionicu(sifra)
		if err != nil {
			return nije
		}
		stanje, err := c.stanje(ctx, *s)
		if err != nil {
			return nije
		}
		out.Sections = append(out.Sections, ObranaLetveJa{Code: stanje.Code, Phase: stanje.Phase})
	}
	return out
}
