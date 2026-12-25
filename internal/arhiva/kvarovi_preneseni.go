package arhiva

import (
	"cmp"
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

// IzvorPreracunaRucnog su preračunata ručna očitanja upisana u programu.
const IzvorPreracunaRucnog = "preracun-cop"

// RucniIzvor javlja jesu li vrijednosti izvora ručna očitanja upisana u
// programu, izravna ili preračunata. Kvar takvog izvora odnosi samo ručnu
// vrijednost, ne i dojave automatike iz istog sata.
func RucniIzvor(izvor string) bool { return izvor == izvorRucnog || izvor == IzvorPreracunaRucnog }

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

// Prijenos kaže kako se kvar živog izvora prenosi na ostale dojave letve.
type Prijenos struct {
	// Ziv javlja je li izvor živ; živ izvor ima svoje retke i ne dobiva
	// prenesene.
	Ziv func(izvor string) bool
	// UJedinicama je vodostaj izvora u jedinicama živih izvora letve, na
	// primjer uvezeni niz istog uređaja preračunat današnjim umjerenjem
	// letve; nil: vrijednost kakva jest. Zapis je isti i kad se s krivom
	// vrijednošću poklapa bez preračuna, jer se umjerenje moglo promijeniti
	// usred oznake.
	UJedinicama func(izvor string, vodostaj float64) float64
}

// jedinice je preračun vrijednosti niza n u jedinice živog izvora.
func (p Prijenos) jedinice(n *niz) func(float64) float64 {
	if p.UJedinicama == nil || n.velicina != "vodostaj" {
		return func(v float64) float64 { return v }
	}
	return func(v float64) float64 { return p.UJedinicama(n.izvor, v) }
}

// blizu je najveća razlika (cm ili m³/s) po kojoj je vrijednost drugog
// izvora ista kao kriva vrijednost živog izvora u istom satu.
const blizu = 1

// rupaZivog je najviše sati od sata bez vrijednosti živog izvora do njegove
// najbliže krive vrijednosti prije ili poslije, s kojom se drugi izvor u
// tom satu uspoređuje.
const rupaZivog = 3

// PreneseniRetci su retci kvara živih izvora letve preneseni na ostale
// dojave iste letve (Odluke (19. 12. 2026.)). S drugog izvora odlazi samo
// ista kriva vrijednost, sat po sat: zapis koji je u svom satu blizu
// vrijednosti živog izvora u istom satu (istaKriva). Svaki neprekinut niz takvih
// zapisa postane jedan redak, s rasponom njegovih vrijednosti, pa ispravan
// drugi uređaj ostaje. Kad redak živog izvora nema kraja, a i zadnji zapis
// drugog izvora je isti, ni zadnji preneseni redak nema kraja. Svaki se niz
// letve čita jednom.
func PreneseniRetci(koren, letva string, zivi []KvarPrograma, p Prijenos) ([]KvarPrograma, error) {
	nizovi, err := popisi(koren, letva)
	if err != nil {
		return nil, err
	}
	poredani := make([]*niz, 0, len(nizovi))
	for _, kljuc := range slices.Sorted(maps.Keys(nizovi)) {
		poredani = append(poredani, nizovi[kljuc])
	}
	c := noviCitac(zivi)
	var out []KvarPrograma
	for _, k := range zivi {
		retci, err := prenesi(poredani, k, p, c)
		if err != nil {
			return nil, err
		}
		out = append(out, retci...)
	}
	return out, nil
}

// prenesi su retci jednog retka živog izvora za ostale dojave letve. Kriva
// je samo vrijednost u rasponu retka: u istom satu niz smije imati i
// službenu.
func prenesi(nizovi []*niz, k KvarPrograma, p Prijenos, c *citacNizova) ([]KvarPrograma, error) {
	zivi, err := c.zapisi(satniNiz(nizovi, k.Izvor, k.Velicina), k.Od, k.Do)
	zivi = slices.DeleteFunc(zivi, func(z zapis) bool { return !uRasponu(k.Najmanje, z.v, k.Najvise) })
	if err != nil || len(zivi) == 0 {
		return nil, err
	}
	krivo := poSatu(zivi)
	var out []KvarPrograma
	for _, n := range nizovi {
		if !prenosiSe(n, k, p.Ziv) {
			continue
		}
		drugi, err := c.zapisi(n, k.Od, k.Do)
		if err != nil {
			return nil, err
		}
		for _, o := range odsjecci(drugi, krivo, p.jedinice(n), k.Do == nil) {
			out = append(out, o.redak(k, n.izvor))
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

// satZapisa je najbliži puni sat zapisa, kako prepoznavanje kvara svodi
// očitanja na sat.
func satZapisa(t int64) int64 { return (t + 1800) / 3600 }

// poSatu su vrijednosti zapisa po najbližem punom satu.
func poSatu(zapisi []zapis) map[int64]float64 {
	out := make(map[int64]float64, len(zapisi))
	for _, z := range zapisi {
		out[satZapisa(z.t)] = z.v
	}
	return out
}

// odsjecak je neprekinut niz zapisa drugog izvora s istom krivom
// vrijednošću kao živi izvor: prvi i zadnji trenutak (bezKraja: bez
// zadnjeg) i raspon vrijednosti.
type odsjecak struct {
	od, do            int64
	najmanja, najveca float64
	bezKraja          bool
}

// odsjecci dijele zapise drugog izvora na neprekinute nizove zapisa s
// istom krivom vrijednošću kao živi izvor (istaKriva), kakva jest ili u
// jedinicama živog izvora. Zapis koji nije isti prekida niz. Uz otvoren
// redak živog izvora zadnji odsječak nema kraja kad seže do zadnjeg zapisa.
func odsjecci(drugi []zapis, krivo map[int64]float64, jedinice func(float64) float64, otvoren bool) []odsjecak {
	var out []odsjecak
	isti := false
	for _, z := range drugi {
		s := satZapisa(z.t)
		if !istaKriva(krivo, s, z.v) && !istaKriva(krivo, s, jedinice(z.v)) {
			isti = false
			continue
		}
		if isti {
			out[len(out)-1].dodaj(z)
		} else {
			out = append(out, odsjecak{od: z.t, do: z.t, najmanja: z.v, najveca: z.v})
		}
		isti = true
	}
	if isti && otvoren {
		out[len(out)-1].bezKraja = true
	}
	return out
}

// istaKriva javlja je li vrijednost v u satu s ista kao kriva vrijednost
// živog izvora: blizu njegove vrijednosti u tom satu. Sat bez vrijednosti
// živog izvora ne prekida usporedbu: v je ista kad je između najbliže
// krive vrijednosti prije i poslije, ili blizu jedine od njih, najviše
// rupaZivog sati daleko. Bez ijedne nije ista.
func istaKriva(krivo map[int64]float64, s int64, v float64) bool {
	if k, ima := krivo[s]; ima {
		return math.Abs(v-k) <= blizu
	}
	prije, imaPrije := najblizaKriva(krivo, s, -1)
	poslije, imaPoslije := najblizaKriva(krivo, s, 1)
	if !imaPrije && !imaPoslije {
		return false
	}
	if !imaPrije {
		prije = poslije
	} else if !imaPoslije {
		poslije = prije
	}
	return v >= min(prije, poslije)-blizu && v <= max(prije, poslije)+blizu
}

// najblizaKriva je najbliža kriva vrijednost živog izvora od sata s u
// smjeru (−1 prije, 1 poslije), najviše rupaZivog sati daleko.
func najblizaKriva(krivo map[int64]float64, s, smjer int64) (float64, bool) {
	for d := int64(1); d <= rupaZivog; d++ {
		if k, ima := krivo[s+smjer*d]; ima {
			return k, true
		}
	}
	return 0, false
}

func (o *odsjecak) dodaj(z zapis) {
	o.do, o.najmanja, o.najveca = z.t, min(o.najmanja, z.v), max(o.najveca, z.v)
}

// redak je odsječak kao redak popisa za izvor, s napomenom i razlogom
// retka živog izvora, kakav se pročita iz datoteke u zoni tog izvora. Kraj
// se zaokruži na minutu prema gore, da zapis sa sekundama ostane u retku.
func (o odsjecak) redak(k KvarPrograma, izvor string) KvarPrograma {
	dolje, gore := o.najmanja-blizu, o.najveca+blizu
	r := KvarPrograma{Letva: k.Letva, Izvor: izvor, Velicina: k.Velicina, Od: time.Unix(o.od, 0).UTC(),
		Najmanje: &dolje, Najvise: &gore, Napomena: k.Napomena, Razlog: k.Razlog}
	if !o.bezKraja {
		do := time.Unix(o.do, 0).UTC().Add(time.Minute - time.Second).Truncate(time.Minute)
		r.Do = &do
	}
	return r.KaoUPopisu()
}

// citacNizova čita svaki niz letve jednom, za cijelo razdoblje svih redaka
// živih izvora, i iz pročitanog daje zapise jednog retka.
type citacNizova struct {
	od        time.Time
	do        *time.Time // nil: bez kraja
	procitano map[*niz][]zapis
}

// noviCitac je čitač za razdoblje od najranijeg početka do najkasnijeg
// kraja redaka; redak bez kraja ostavlja razdoblje bez kraja.
func noviCitac(retci []KvarPrograma) *citacNizova {
	c := &citacNizova{procitano: map[*niz][]zapis{}}
	for i, k := range retci {
		if i == 0 {
			c.od, c.do = k.Od, k.Do
		}
		if k.Od.Before(c.od) {
			c.od = k.Od
		}
		c.do = kasnijiKraj(c.do, k.Do)
	}
	return c
}

// kasnijiKraj je kasniji od dva kraja; bez kraja je najkasniji.
func kasnijiKraj(a, b *time.Time) *time.Time {
	if a == nil || b == nil {
		return nil
	}
	if b.After(*a) {
		return b
	}
	return a
}

// zapisi su zapisi niza od od do do (do nil: bez kraja); nil niz ih nema.
func (c *citacNizova) zapisi(n *niz, od time.Time, do *time.Time) ([]zapis, error) {
	if n == nil {
		return nil, nil
	}
	z, ima := c.procitano[n]
	if !ima {
		var err error
		if z, err = zapisiURazdoblju(n, c.od, c.do); err != nil {
			return nil, err
		}
		c.procitano[n] = z
	}
	return zapisiOdDo(z, od.Unix(), krajUSekundama(do)), nil
}

// krajUSekundama je do u sekundama; bez kraja najveći broj.
func krajUSekundama(do *time.Time) int64 {
	if do == nil {
		return math.MaxInt64
	}
	return do.Unix()
}

// zapisiURazdoblju su zapisi niza od od do do (do nil: bez kraja), iz
// datoteka godina koje to razdoblje dodiruje, poredani po vremenu: odsječci
// se slažu redom, a datoteke niza ne idu nužno redom godina.
func zapisiURazdoblju(n *niz, od time.Time, do *time.Time) ([]zapis, error) {
	var out []zapis
	for _, p := range n.datoteke {
		if !godinaURazdoblju(p, od, do) {
			continue
		}
		z, _, err := citaj(p, zonaIzvora(n.izvor), n.velicina)
		if err != nil {
			return nil, err
		}
		out = append(out, zapisiOdDo(z, od.Unix(), krajUSekundama(do))...)
	}
	slices.SortStableFunc(out, func(a, b zapis) int { return cmp.Compare(a.t, b.t) })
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

// godinaURazdoblju javlja dodiruju li godine iz imena datoteke (jedna
// godina ili raspon poput 2008-2026) razdoblje, uz godinu prije i poslije
// zbog zone izvora. Datoteka bez godine u imenu čita se.
func godinaURazdoblju(put string, od time.Time, do *time.Time) bool {
	dijelovi := strings.Split(strings.TrimSuffix(filepath.Base(put), ".csv"), "_")
	prva, zadnja, ima := godineIzImena(dijelovi[len(dijelovi)-1])
	if !ima {
		return true
	}
	return zadnja >= od.Year()-1 && (do == nil || prva <= do.Year()+1)
}

// godineIzImena su prva i zadnja godina iz zadnjeg dijela imena datoteke.
func godineIzImena(s string) (prva, zadnja int, ima bool) {
	a, b, raspon := strings.Cut(s, "-")
	prva, err := strconv.Atoi(a)
	if err != nil {
		return 0, 0, false
	}
	if !raspon {
		return prva, prva, true
	}
	zadnja, err = strconv.Atoi(b)
	return prva, zadnja, err == nil
}
