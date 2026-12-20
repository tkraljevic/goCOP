package arhiva

import (
	"maps"
	"slices"
	"time"
)

// IstiIzdvojeni javlja izdvajaju li dva popisa programa za letvu iste
// zapise do trenutka do, onako kako ih gradnja odvaja u nizove -kvar
// (Pogada). Svježa arhiva po tome zna je li se promijenilo ono što je već
// izdano paketom (nalaz pregleda #1117): retci koji se razlikuju tek iza do
// izdvajaju iste izdane sate. Čitaju se samo nizovi i razdoblja koje retci
// dodiruju, svaki niz jednom.
func IstiIzdvojeni(koren, letva string, a, b []KvarPrograma, do time.Time) (bool, error) {
	nizovi, err := popisi(koren, letva)
	if err != nil {
		return false, err
	}
	for _, kljuc := range slices.Sorted(maps.Keys(nizovi)) {
		n := nizovi[kljuc]
		ra, rb := retciNiza(a, n, do), retciNiza(b, n, do)
		if len(ra)+len(rb) == 0 {
			continue
		}
		zapisi, err := zapisiURazdoblju(n, najranijiPocetak(append(slices.Clone(ra), rb...)), &do)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(zapisi, func(z zapis) bool { return izdvaja(ra, n.izvor, z) != izdvaja(rb, n.izvor, z) }) {
			return false, nil
		}
	}
	return true, nil
}

// retciNiza su retci koji se odnose na niz (isti izvor i veličina, kao u
// gradnji) i počinju najkasnije u do. Niz kvara se ne dijeli dalje.
func retciNiza(retci []KvarPrograma, n *niz, do time.Time) []KvarPrograma {
	if jeKvar(n.izvor) {
		return nil
	}
	var out []KvarPrograma
	for _, k := range retci {
		if k.Izvor == n.izvor && k.Velicina == n.velicina && !k.Od.After(do) {
			out = append(out, k)
		}
	}
	return out
}

// izdvaja javlja odvaja li koji od redaka zapis niza izvora.
func izdvaja(retci []KvarPrograma, izvor string, z zapis) bool {
	t := time.Unix(z.t, 0)
	return slices.ContainsFunc(retci, func(k KvarPrograma) bool { return k.Pogada(izvor, t, z.v) })
}

// najranijiPocetak je najraniji početak redaka; redak bez početka daje
// nulu, pa se čita cijeli niz.
func najranijiPocetak(retci []KvarPrograma) time.Time {
	od := retci[0].Od
	for _, k := range retci[1:] {
		if k.Od.Before(od) {
			od = k.Od
		}
	}
	return od
}
