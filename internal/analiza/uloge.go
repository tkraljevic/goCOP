package analiza

import (
	"maps"
	"slices"
	"strings"

	"gocop/internal/prognoza"
)

// ulogeSaZapisima su uloge letava iz programa dopunjene letvama koje model
// računa iz zapisa modela (model_letve): dnevnim modelom iz zapisa, kao
// letve Vuke, ili odvojenim računom iz zapisa. Letvi glavnog lanca zapis samo
// kaže kako se namješta, pa joj uloga ostaje iz programa. Zapis koji se ne da
// pročitati model ne računa, pa ne daje ni ulogu. Uloge koje je program dao
// ne mijenjaju se.
func ulogeSaZapisima(uloge map[string]prognoza.UlogaLetve, zapisi map[string]prognoza.ZapisLetve) map[string]prognoza.UlogaLetve {
	out := maps.Clone(uloge)
	if out == nil {
		out = map[string]prognoza.UlogaLetve{}
	}
	for _, l := range slices.Sorted(maps.Keys(zapisi)) {
		z := zapisi[l]
		switch {
		case z.Metoda == prognoza.MetodaDnevni:
			dodajUlogu(out, "dnevni-cilj", l)
			if d, err := z.DnevniBlok(); err == nil {
				dodajUlogu(out, "dnevni-ulaz", d.Ulazi...)
			}
		case z.Metoda == prognoza.MetodaLanac && !prognoza.GlavnaLetva(l):
			odvojeniIzZapisa(out, z)
		}
	}
	return out
}

// odvojeniIzZapisa upiše odvojeni račun iz zapisa: zapis vrijedi umjesto
// računa iz programa, pa letva dobiva njegove ulaze, a veličinu iz zapisa kad
// je program ne zna.
func odvojeniIzZapisa(uloge map[string]prognoza.UlogaLetve, z prognoza.ZapisLetve) {
	dodajUlogu(uloge, "odvojeni-cilj", z.Letva)
	dodajUlogu(uloge, "odvojeni-ulaz", z.Racun.Ulazi...)
	u := uloge[z.Letva]
	u.Ulazi = slices.Clone(z.Racun.Ulazi)
	if u.Velicina == "" {
		u.Velicina = z.Velicina
	}
	uloge[z.Letva] = u
}

// dodajUlogu upiše ulogu letvama kao program (UlogeLetava): mađarska
// prognoza nije letva, prazno mjesto se preskače, a iza dvotočke je veličina.
// Popis uloga dobiva novi niz, pa uloge iz programa ostaju kakve jesu.
func dodajUlogu(uloge map[string]prognoza.UlogaLetve, uloga string, letve ...string) {
	for _, l := range letve {
		if l == "" || strings.HasPrefix(l, prognoza.Madjarska) {
			continue
		}
		sifra, _, _ := strings.Cut(l, ":")
		sifra = strings.TrimSpace(sifra)
		u := uloge[sifra]
		if !slices.Contains(u.Uloge, uloga) {
			u.Uloge = append(slices.Clip(u.Uloge), uloga)
			uloge[sifra] = u
		}
	}
}
