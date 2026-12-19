package svjeza

import (
	"slices"
	"time"

	"gocop/internal/arhiva"
)

// zadrzaniPreneseni su stari preneseni retci letve koje novi izračun više
// ne daje, a pokrivaju već izdane sate (nalaz ponovnog pregleda #1117).
// Uvezeni niz istog uređaja uspoređuje se s krivom vrijednošću preračunat
// današnjim umjerenjem letve, pa nakon promjene umjerenja, ili kad ga
// više nema, zapisi koje je oznaka proglasila krivima više nisu isti i
// vratili bi se u izdane sate. Redak ostaje do kraja izdanih sati, dok traje
// redak živog izvora od kojeg je nastao i dok je uvezeni niz u stablu.
// Letva koja još nije izdana ne čuva ništa.
func (u *Ulagac) zadrzaniPreneseni(letva string, zivi, stari, novi []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	do, izdana, err := u.izdaniDo(letva)
	if err != nil || !izdana {
		return nil, err
	}
	nizovi, err := arhiva.SatniNizoviLetve(u.Koren, letva)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, o := range stari {
		if !izgubljen(o, letva, do, novi, nizovi) {
			continue
		}
		if k, ok := doKrajaIzdanih(o, do, zivi); ok {
			out = append(out, k)
		}
	}
	return out, nil
}

// izgubljen javlja je li stari redak preneseni redak izdanih sati
// (prenesenUIzdanim) koji novi izračun ne pokriva, a niz mu je u stablu.
func izgubljen(k arhiva.KvarPrograma, letva string, do time.Time, novi []arhiva.KvarPrograma, nizovi []arhiva.NizLetve) bool {
	return prenesenUIzdanim(k, letva, do) && !pokriven(k, novi) && slices.Contains(nizovi, arhiva.NizLetve{Izvor: k.Izvor, Velicina: k.Velicina})
}

// prenesenUIzdanim javlja je li redak preneseni redak letve (dojava koja
// nije živa, s rasponom i razlogom koji program piše) koji počinje u
// izdanim satima, do do.
func prenesenUIzdanim(k arhiva.KvarPrograma, letva string, do time.Time) bool {
	return k.Letva == letva && !ziv(k.Izvor) && k.Najmanje != nil &&
		(k.Razlog == arhiva.RazlogOznaka || k.Razlog == arhiva.RazlogSusjed) && !k.Od.After(do)
}

// pokriven javlja daje li novi izračun redak istog niza koji pokriva
// početak retka k.
func pokriven(k arhiva.KvarPrograma, novi []arhiva.KvarPrograma) bool {
	return slices.ContainsFunc(novi, func(n arhiva.KvarPrograma) bool {
		return n.Izvor == k.Izvor && n.Velicina == k.Velicina && uRetku(n, k.Od)
	})
}

// uRetku javlja je li trenutak t unutar retka k.
func uRetku(k arhiva.KvarPrograma, t time.Time) bool {
	return !t.Before(k.Od) && (k.Do == nil || !t.After(*k.Do))
}

// doKrajaIzdanih je preneseni redak k skraćen na izdane sate i na redak
// živog izvora od kojeg je nastao (isti razlog i napomena, i pokriva mu
// početak); bez takvog retka, ili kad bi skraćen završio prije početka, ne
// ostaje.
func doKrajaIzdanih(k arhiva.KvarPrograma, do time.Time, zivi []arhiva.KvarPrograma) (arhiva.KvarPrograma, bool) {
	i := slices.IndexFunc(zivi, func(z arhiva.KvarPrograma) bool { return izvorRetka(z, k) })
	if i < 0 {
		return k, false
	}
	kraj := najraniji(do.Truncate(time.Minute), k.Do, zivi[i].Do)
	k.Do = &kraj
	return k.KaoUPopisu(), !kraj.Before(k.Od)
}

// izvorRetka javlja je li z redak živog izvora od kojeg je nastao preneseni
// redak k: ista letva, veličina, razlog i napomena, i pokriva mu početak.
func izvorRetka(z, k arhiva.KvarPrograma) bool {
	return z.Letva == k.Letva && z.Velicina == k.Velicina && z.Razlog == k.Razlog && z.Napomena == k.Napomena && uRetku(z, k.Od)
}

// najraniji je najraniji od t i zadanih krajeva; kraj nil ne ograničava.
func najraniji(t time.Time, krajevi ...*time.Time) time.Time {
	for _, d := range krajevi {
		if d != nil && d.Before(t) {
			t = *d
		}
	}
	return t
}
