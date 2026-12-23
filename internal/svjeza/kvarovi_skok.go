package svjeza

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gocop/internal/arhiva"
)

// napomenaSkoka stoji u popisu uz sate koje prognoza ne uzima zbog pravila
// skoka. Uvijek je ista, da se letva ne gradi samo zbog drukčijeg opisa.
const napomenaSkoka = "prognoza ne uzima vrijednost: skok, iznad gornje granice letve ili prva očitanja poslije ispada"

// retciSkokova su retci za sate koje prognoza ne uzima zbog pravila skoka.
// Uloženoj letvi zadnjih DanaKvarova dana piše se iznova, jer se odluka
// smije promijeniti: vrijednost koja je noćas čekala iduće očitanje sutra je
// potvrđena, pa se sat vrati u arhivu. Stariji retci ostaju, kao i svi retci
// letve koja noćas nije uložena ili joj se skokovi ne daju izračunati.
func (u *Ulagac) retciSkokova(sada time.Time, letve []string, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	out := slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Razlog != arhiva.RazlogSkok || !ziv(k.Izvor) })
	if u.Skokovi == nil {
		return out, nil
	}
	od := sada.AddDate(0, 0, -DanaKvarova)
	var greske error
	for _, letva := range letve {
		novi, err := u.skokoviLetve(letva, od, sada)
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("skokovi letve %s: %w", letva, err))
			continue
		}
		out = slices.DeleteFunc(out, func(k arhiva.KvarPrograma) bool { return k.Letva == letva && !k.Od.Before(od.Add(-pola)) })
		for _, k := range novi {
			out = produlji(out, k)
		}
	}
	return out, greske
}

// skokoviLetve su retci skokova jedne letve od od do sada.
func (u *Ulagac) skokoviLetve(letva string, od, sada time.Time) ([]arhiva.KvarPrograma, error) {
	sati, err := u.Skokovi(letva, od, sada)
	if err != nil {
		return nil, err
	}
	return u.retciSati(letva, od, sada, sati, func(KvarLetve) arhiva.KvarPrograma {
		return arhiva.KvarPrograma{Napomena: napomenaSkoka, Razlog: arhiva.RazlogSkok}
	})
}
