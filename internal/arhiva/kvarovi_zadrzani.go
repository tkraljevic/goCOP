package arhiva

import (
	"database/sql"
	"math"
)

// ZadrzaniDijelovi su dijelovi starog prenesenog retka k u kojima zapis
// niza u stablu stoji isti kao kad ga je zadnja gradnja odvojila u niz
// kvara arhive arh, a vrijedi ga zadržati (vrijedi). Promjena umjerenja ne
// mijenja zapise uvezenog niza, a ispravak kod izvora (npr. HV ispravi
// svoj niz) ih mijenja, pa ispravljen zapis, i zapis koji gradnja još nije
// vidjela, prekida dio i ne ostaje u kvaru (nalaz pregleda #1117). Bez
// niza u stablu nema ni dijelova.
func ZadrzaniDijelovi(koren string, arh *sql.DB, k KvarPrograma, vrijedi func(t int64, v float64) bool) ([]KvarPrograma, error) {
	zapisi, err := zapisiRetka(koren, k)
	if err != nil || len(zapisi) == 0 {
		return nil, err
	}
	odvojeno, err := odvojenoUArhivi(arh, k)
	if err != nil {
		return nil, err
	}
	return dijeloviRetka(k, zapisi, istiKaoOdvojeni(k, odvojeno, vrijedi)), nil
}

// DijeloviNiza su neprekinuti dijelovi satnog niza retka k u stablu čiji
// zapisi prolaze uzmi, u razdoblju retka k. Svaki je redak s napomenom i
// razlogom retka k i rasponom svojih vrijednosti, a zapis koji ne prolazi
// prekida dio. Bez niza u stablu nema ni dijelova.
func DijeloviNiza(koren string, k KvarPrograma, uzmi func(t int64, v float64) bool) ([]KvarPrograma, error) {
	zapisi, err := zapisiRetka(koren, k)
	if err != nil {
		return nil, err
	}
	return dijeloviRetka(k, zapisi, func(z zapis) bool { return uzmi(z.t, z.v) }), nil
}

// zapisiRetka su zapisi satnog niza retka k u stablu, u razdoblju retka;
// bez niza u stablu nema ih.
func zapisiRetka(koren string, k KvarPrograma) ([]zapis, error) {
	nizovi, err := popisi(koren, k.Letva)
	if err != nil {
		return nil, err
	}
	n := satniNizMape(nizovi, k.Izvor, k.Velicina)
	if n == nil {
		return nil, nil
	}
	return zapisiURazdoblju(n, k.Od, k.Do)
}

// istiKaoOdvojeni javlja za zapis stoji li isti kao u nizu kvara arhive, u
// rasponu retka k, i vrijedi li ga zadržati.
func istiKaoOdvojeni(k KvarPrograma, odvojeno map[int64]float64, vrijedi func(t int64, v float64) bool) func(zapis) bool {
	return func(z zapis) bool {
		s, ima := odvojeno[z.t]
		return ima && math.Abs(s-z.v) < 1e-9 && uRasponu(k.Najmanje, z.v, k.Najvise) && vrijedi(z.t, z.v)
	}
}

// satniNizMape je satni niz izvora i veličine iz popisa nizova letve; nil
// kad ga nema.
func satniNizMape(nizovi map[string]*niz, izvor, velicina string) *niz {
	for _, n := range nizovi {
		if n.izvor == izvor && n.velicina == velicina && n.vrsta == "satni" {
			return n
		}
	}
	return nil
}

// odvojenoUArhivi su vrijednosti niza kvara izvora retka k u arhivi, po
// vremenu zapisa, u razdoblju retka.
func odvojenoUArhivi(arh *sql.DB, k KvarPrograma) (map[int64]float64, error) {
	rows, err := arh.Query(`SELECT o.vrijeme, o.vrijednost FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor = ? AND n.velicina = ? AND n.vrsta = 'satni' AND o.vrijeme >= ? AND o.vrijeme <= ?`,
		k.Letva, Kvarni(k.Izvor), k.Velicina, k.Od.Unix(), krajUSekundama(k.Do))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var t int64
		var v float64
		if err := rows.Scan(&t, &v); err != nil {
			return nil, err
		}
		out[t] = v
	}
	return out, rows.Err()
}

// dijeloviRetka su neprekinuti nizovi zapisa koje ostaje prolazi, kao
// retci s napomenom i razlogom retka k; zapis koji ne prolazi prekida niz.
func dijeloviRetka(k KvarPrograma, zapisi []zapis, ostaje func(zapis) bool) []KvarPrograma {
	var dijelovi []odsjecak
	isti := false
	for _, z := range zapisi {
		switch {
		case !ostaje(z):
			isti = false
		case isti:
			dijelovi[len(dijelovi)-1].dodaj(z)
		default:
			dijelovi, isti = append(dijelovi, odsjecak{od: z.t, do: z.t, najmanja: z.v, najveca: z.v}), true
		}
	}
	out := make([]KvarPrograma, 0, len(dijelovi))
	for _, d := range dijelovi {
		out = append(out, d.redak(k, k.Izvor))
	}
	return out
}
