package arhiva

import (
	"slices"
	"time"
)

// Očitanje koje prognoza ne uzima (RazlogSkok) može imati i vodostaj
// ispravljen po ručnom očitanju, a tada je odbijen upravo taj. Redak popisa
// kvarova u službenom nizu pogađa samo vrijednost uređaja, pa kad služba za
// isti sat da svoju, ona ostaje u izvornom nizu. Odbijeni ispravljeni
// vodostaj došao bi u spoj ispred nje. Zato u arhivu ne ulazi ni kao niz:
// računalo koje letvu primi paketom spaja je iz nizova, bez popisa kvarova,
// a krajnosti letve čitaju se izravno iz njih. U stablu ostaje.

// odbijeniIspravci ispravljenim nizovima doda retke skoka njihova izvornog
// niza iz popisa kvarova programa.
func odbijeniIspravci(koren string, nizovi map[string]*niz) error {
	popis, err := CitajKvarovePrograma(koren)
	for _, k := range popis {
		if n := nizovi[kljucNiza(k.Letva, Ispravljeni(k.Izvor), k.Velicina, "satni")]; n != nil && k.Razlog == RazlogSkok {
			n.odbijeni = append(n.odbijeni, k)
		}
	}
	return err
}

// bezOdbijenih su zapisi niza bez odbijenih ispravljenih vodostaja, po istom
// pravilu po kojem ih pogađa i popis kvarova (PogadaSpoj).
func bezOdbijenih(n *niz, z []zapis) []zapis {
	ostaju := slices.DeleteFunc(slices.Clone(z), func(x zapis) bool {
		return slices.ContainsFunc(n.odbijeni, func(k KvarPrograma) bool { return k.PogadaSpoj(n.izvor, time.Unix(x.t, 0), x.v) })
	})
	n.odbijeno += len(z) - len(ostaju)
	return ostaju
}
