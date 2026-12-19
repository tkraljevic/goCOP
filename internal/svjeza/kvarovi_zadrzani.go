package svjeza

import (
	"slices"
	"time"

	"gocop/internal/arhiva"
)

// zadrzaniPreneseni su dijelovi starih prenesenih redaka letve koje novi
// izračun više ne daje (nalaz pregleda #1117). Uvezeni niz istog uređaja
// uspoređuje se s krivom vrijednošću preračunatom današnjim umjerenjem
// letve, pa nakon promjene umjerenja, ili kad ga više nema, zapisi koje je
// oznaka proglasila krivima više nisu isti i vratili bi se u arhivu. Zato
// stari redak ostaje za zapise koji stoje isti kao kad ih je zadnja
// gradnja odvojila u niz kvara (arhiva.ZadrzaniDijelovi), dok ih pokriva
// redak živog izvora istog razloga, a novi izračun ih ne pokriva. Zapis
// koji je izvor ispravio izlazi iz kvara. Bez arhive nema ni odvojenih
// zapisa, pa ni zadržanih redaka.
func (u *Ulagac) zadrzaniPreneseni(letva string, zivi, stari, novi []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	if u.Arhiva == nil {
		return nil, nil
	}
	pokriveno := slices.Clone(novi)
	var out []arhiva.KvarPrograma
	for _, o := range stari {
		if !prenesenRedak(o, letva) {
			continue
		}
		dijelovi, err := arhiva.ZadrzaniDijelovi(u.Koren, u.Arhiva, o, func(t int64, v float64) bool {
			kad := time.Unix(t, 0)
			return uOznaci(o, zivi, kad) && !slices.ContainsFunc(pokriveno, func(n arhiva.KvarPrograma) bool {
				return n.Velicina == o.Velicina && n.Pogada(o.Izvor, kad, v)
			})
		})
		if err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
		pokriveno = append(pokriveno, dijelovi...)
	}
	return out, nil
}

// prenesenRedak javlja je li redak preneseni redak letve: dojava koja nije
// živa, s rasponom i razlogom koji program piše.
func prenesenRedak(k arhiva.KvarPrograma, letva string) bool {
	return k.Letva == letva && !ziv(k.Izvor) && k.Najmanje != nil &&
		(k.Razlog == arhiva.RazlogOznaka || k.Razlog == arhiva.RazlogSusjed)
}

// uOznaci javlja pokriva li trenutak kad redak živog izvora od kojeg je
// preneseni redak k mogao nastati: ista letva, veličina i razlog. Napomena
// i početak oznake smiju se promijeniti; sati koje oznaka više ne pokriva
// izlaze iz kvara.
func uOznaci(k arhiva.KvarPrograma, zivi []arhiva.KvarPrograma, kad time.Time) bool {
	return slices.ContainsFunc(zivi, func(z arhiva.KvarPrograma) bool {
		return z.Letva == k.Letva && z.Velicina == k.Velicina && z.Razlog == k.Razlog && uRetku(z, kad)
	})
}

// uRetku javlja je li trenutak t unutar retka k.
func uRetku(k arhiva.KvarPrograma, t time.Time) bool {
	return !t.Before(k.Od) && (k.Do == nil || !t.After(*k.Do))
}
