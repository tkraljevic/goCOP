package arhiva

import (
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// izvorRucnog su očitanja s letve upisana u programu. U zadanim izvorima
// stoje odmah ispred skupine dojava.
const izvorRucnog = "cop-rucno"

// Dojava javlja je li izvor iz skupine dojava automatike u zadanim izvorima:
// stoji iza očitanja s letve i ima red 20 ili veći. Ovjereni nizovi,
// očitanja s letve, preračuni, ispravci i nizovi kvara nisu dojave.
func Dojava(izvor string) bool {
	iza := false
	for _, z := range zadaniIzvori {
		if z.Naziv == izvor {
			return iza && z.Red >= 20
		}
		iza = iza || z.Naziv == izvorRucnog
	}
	return false
}

// PreneseniRetci su retci kvara živih izvora letve preneseni na ostale
// dojave iste letve (Odluke (19. 12. 2026.)). Za svaki redak živog izvora
// nastaje isti redak, s istim od i do, za svaki drugi satni niz dojave iste
// veličine koji u tim satima ima zapis. Raspon mu je od najmanje − 1 do
// najveće + 1 vrijednosti koju je živi izvor imao u tim satima: iz uvezenog
// niza istog uređaja tako odlazi samo ista kriva vrijednost, a ispravan
// drugi uređaj ostaje. Izvor za koji ziv javi da ima svoje retke ne dobiva
// prenesene.
func PreneseniRetci(koren, letva string, zivi []KvarPrograma, ziv func(string) bool) ([]KvarPrograma, error) {
	nizovi, err := popisi(koren, letva)
	if err != nil {
		return nil, err
	}
	poredani := make([]*niz, 0, len(nizovi))
	for _, kljuc := range slices.Sorted(maps.Keys(nizovi)) {
		poredani = append(poredani, nizovi[kljuc])
	}
	var out []KvarPrograma
	for _, k := range zivi {
		retci, err := prenesi(poredani, k, ziv)
		if err != nil {
			return nil, err
		}
		out = append(out, retci...)
	}
	return out, nil
}

// prenesi su retci jednog retka živog izvora za ostale dojave letve.
func prenesi(nizovi []*niz, k KvarPrograma, ziv func(string) bool) ([]KvarPrograma, error) {
	dolje, gore, ima, err := rasponNiza(satniNiz(nizovi, k.Izvor, k.Velicina), k.Od, k.Do)
	if err != nil || !ima {
		return nil, err
	}
	dolje, gore = dolje-1, gore+1
	var out []KvarPrograma
	for _, n := range nizovi {
		if !prenosiSe(n, k, ziv) {
			continue
		}
		_, _, imaZapis, err := rasponNiza(n, k.Od, k.Do)
		if err != nil {
			return nil, err
		}
		if imaZapis {
			out = append(out, KvarPrograma{Letva: k.Letva, Izvor: n.izvor, Velicina: k.Velicina, Od: k.Od, Do: k.Do,
				Najmanje: &dolje, Najvise: &gore, Napomena: k.Napomena, Razlog: k.Razlog})
		}
	}
	return out, nil
}

// prenosiSe javlja dobiva li niz redak živog izvora: satni niz dojave iste
// veličine koji nije sam živ.
func prenosiSe(n *niz, k KvarPrograma, ziv func(string) bool) bool {
	return n.vrsta == "satni" && n.velicina == k.Velicina && n.izvor != k.Izvor && !ziv(n.izvor) && Dojava(n.izvor)
}

// satniNiz je satni niz izvora i veličine; nil kad ga u stablu nema.
func satniNiz(nizovi []*niz, izvor, velicina string) *niz {
	i := slices.IndexFunc(nizovi, func(n *niz) bool { return n.izvor == izvor && n.velicina == velicina && n.vrsta == "satni" })
	if i < 0 {
		return nil
	}
	return nizovi[i]
}

// rasponNiza je najmanja i najveća vrijednost niza od od do do (do nil: bez
// kraja); ima je laž kad u tim satima nema zapisa.
func rasponNiza(n *niz, od time.Time, do *time.Time) (najmanja, najveca float64, ima bool, err error) {
	if n == nil {
		return 0, 0, false, nil
	}
	zapisi, err := zapisiURazdoblju(n, od, do)
	if err != nil || len(zapisi) == 0 {
		return 0, 0, false, err
	}
	najmanja, najveca = zapisi[0].v, zapisi[0].v
	for _, z := range zapisi[1:] {
		najmanja, najveca = min(najmanja, z.v), max(najveca, z.v)
	}
	return najmanja, najveca, true, nil
}

// zapisiURazdoblju su zapisi niza od od do do (do nil: bez kraja), iz
// datoteka godina koje to razdoblje dodiruje.
func zapisiURazdoblju(n *niz, od time.Time, do *time.Time) ([]zapis, error) {
	pocetak, kraj := od.Unix(), int64(math.MaxInt64)
	if do != nil {
		kraj = do.Unix()
	}
	var out []zapis
	for _, p := range n.datoteke {
		if !godinaURazdoblju(p, od, do) {
			continue
		}
		z, _, err := citaj(p, zonaIzvora(n.izvor), n.velicina)
		if err != nil {
			return nil, err
		}
		out = append(out, zapisiOdDo(z, pocetak, kraj)...)
	}
	return out, nil
}

// zapisiOdDo su zapisi od pocetak do kraj, u sekundama.
func zapisiOdDo(zapisi []zapis, pocetak, kraj int64) []zapis {
	var out []zapis
	for _, z := range zapisi {
		if z.t >= pocetak && z.t <= kraj {
			out = append(out, z)
		}
	}
	return out
}

// godinaURazdoblju javlja dodiruje li godina iz imena datoteke razdoblje, uz
// godinu prije i poslije zbog zone izvora. Datoteka bez godine u imenu
// čita se.
func godinaURazdoblju(put string, od time.Time, do *time.Time) bool {
	dijelovi := strings.Split(strings.TrimSuffix(filepath.Base(put), ".csv"), "_")
	g, err := strconv.Atoi(dijelovi[len(dijelovi)-1])
	if err != nil {
		return true
	}
	return g >= od.Year()-1 && (do == nil || g <= do.Year()+1)
}
