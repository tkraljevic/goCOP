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

// SudSkoka kaže ne uzima li prognoza vodostaj koji je izvor javio za
// trenutak kad (prognoza.SudSkoka).
type SudSkoka interface {
	Odbacuje(kad time.Time, cm float64) bool
}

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

// skokoviLetve su retci skokova jedne letve od od do sada, za svako
// očitanje koje prognoza ne bi uzela: njegov niz vodostaja i protok uz njega.
// Drugi izvori istog sata ostaju, svaki prema svojoj vrijednosti. Redak
// pokriva pola sata prije i poslije punog sata, kao i uz kvar.
func (u *Ulagac) skokoviLetve(letva string, od, sada time.Time) ([]arhiva.KvarPrograma, error) {
	sud, err := u.Skokovi(letva, od, sada)
	if err != nil {
		return nil, err
	}
	ocitanja, err := u.ocitanja(letva, od.Add(-pola), sada)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, o := range ocitanjaSata(ocitanja) {
		sat := o.punSat()
		if sat.Before(od) || !sud.Odbacuje(o.kad, o.upisaniVodostaj()) {
			continue
		}
		do := sat.Add(pola - time.Minute)
		r := arhiva.KvarPrograma{Letva: letva, Izvor: o.izvor, Velicina: "vodostaj", Od: sat.Add(-pola), Do: &do,
			Napomena: napomenaSkoka, Razlog: arhiva.RazlogSkok}.KaoUPopisu()
		out = append(out, r)
		if o.protok != nil {
			r.Velicina = "protok"
			out = append(out, r)
		}
	}
	return out, nil
}

// punSat je puni sat kojem očitanje pripada; ono u pola sata ide idućem.
func (o ocitanje) punSat() time.Time { return o.kad.Add(pola).Truncate(time.Hour) }

// upisaniVodostaj je vodostaj kakav stoji u bazi i kakav uzima prognoza:
// ispravljen po ručnom očitanju, a bez ispravka onaj s uređaja.
func (o ocitanje) upisaniVodostaj() float64 {
	if o.ispravljeno != nil {
		return *o.ispravljeno
	}
	return *o.vodostaj
}

// ocitanjaSata su očitanja s vodostajem po kojima se sudi o satu: kad izvor
// ima očitanje u puni sat, samo ono, jer se samo ono i ulaže (zaUlaganje).
func ocitanjaSata(ocitanja []ocitanje) []ocitanje {
	type satIzvora struct {
		izvor string
		sat   int64
	}
	puni := map[satIzvora]bool{}
	for _, o := range ocitanja {
		if punSat(o.kad) {
			puni[satIzvora{o.izvor, o.kad.Unix()}] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(ocitanja), func(o ocitanje) bool {
		return o.vodostaj == nil || (!punSat(o.kad) && puni[satIzvora{o.izvor, o.punSat().Unix()}])
	})
}
