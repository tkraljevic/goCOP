package odziv

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Vrh nema letvu iznad sebe koju bi lanac računao, pa se njegova promjena
// prognozira izravno, posebnom regresijom za svaki sat dosega.

// polaziste je mjesto u nizovima od kojeg prognoza vrha kreće: sat izdanja, a kad
// on za vrh još nije stigao, zadnji sat koji ima.
type polaziste struct {
	r      *racun
	letva  string
	y      []float64 // niz vrha, s dulje premošćenim rupama nego u ostatku lanca
	mjesto int
}

// vrh vraća putanju vrha: izmjereno, a od sata poslije zadnje vrijednosti
// prognoza. Kad nje nema, drži se zadnja vrijednost; razlog tada kaže zašto.
func (r *racun) vrh(v Vrh) (putanja []float64, razlog string) {
	putanja = r.praznaPutanja()
	prvi, zadnji := r.n-1-r.m.Proslost(), r.zadnja[v.Letva]
	if zadnji < 0 {
		return putanja, "vrh nema nijedno mjerenje"
	}
	for i := range putanja {
		putanja[i] = r.niz[v.Letva][min(prvi+i, zadnji)]
	}
	prognoza, razlog := r.prognozaVrha(v, zadnji)
	if razlog == "" {
		copy(putanja[zadnji-prvi:], prognoza)
	}
	return putanja, razlog
}

// prognozaVrha daje vrijednosti od zadnjeg sata vrha (prva) do kraja dosega.
func (r *racun) prognozaVrha(v Vrh, zadnji int) ([]float64, string) {
	starost, sat := r.n-1-zadnji, r.satNiza(zadnji)
	switch {
	case starost > v.StarostSat:
		return nil, fmt.Sprintf("zadnja vrijednost vrha stara je %d h", starost)
	case v.Satni.uSatu(sat) == nil:
		return nil, fmt.Sprintf("model vrha nije učen za prognozu od %d h", sat%danSati)
	}
	o, razlog := polaziste{r: r, letva: v.Letva, y: premosti(r.niz[v.Letva], v.PremostiSat), mjesto: zadnji}.prognoza(v)
	if razlog != "" {
		return nil, razlog
	}
	o = produlji(o, starost)
	for i := range o {
		o[i] = v.iznadDna(o[i])
	}
	return o, ""
}

func (g Regresija) uSatu(sat int) *RegresijaSata {
	for i := range g.PoSatu {
		if g.PoSatu[i].SatUTC == sat%danSati {
			return &g.PoSatu[i]
		}
	}
	return nil
}

// produlji dodaje putanji još toliko sati, s hodom koji je imala dan ranije.
func produlji(putanja []float64, sati int) []float64 {
	kraj := len(putanja) - 1
	pomak := putanja[kraj] - putanja[kraj-danSati]
	for i := range sati {
		putanja = append(putanja, putanja[kraj-danSati+1+i]+pomak)
	}
	return putanja
}

func (v Vrh) iznadDna(x float64) float64 {
	if v.Dno == nil {
		return x
	}
	return max(x, *v.Dno)
}

// prognoza vraća vrijednosti od polaznog sata (prva) do kraja dosega. Kad je
// voda velika, dio ili cijelu prognozu daje drugi satni račun.
func (q polaziste) prognoza(v Vrh) ([]float64, string) {
	dani := q.srednjaciDana(v.Dnevni)
	o, razlog := q.satni(v, v.Satni, dani)
	q.r.dodajUzVrh(v.Letva, q.bezPodataka(v))
	if razlog != "" || v.VelikaVoda == nil {
		return o, razlog
	}
	udio := v.VelikaVoda.udio(q.srednjak(Clan{Niz: q.letva, SrednjakSat: danSati}))
	if udio == 0 {
		return o, ""
	}
	var koristi Regresija // prazna dok nijedan račun nema sve podatke
	for _, g := range v.VelikaVoda.Racuni {
		if x, nema := q.satni(v, g, dani); nema == "" {
			for h := range o {
				o[h] = (1-udio)*o[h] + udio*x[h]
			}
			koristi = g
			break
		}
	}
	q.r.dodajUzVrh(v.Letva, q.izostavljene(v, koristi))
	return o, ""
}

func (r *racun) dodajUzVrh(letva, napomena string) {
	if prije := r.uzVrh[letva]; prije != "" && napomena != "" {
		napomena = prije + "; " + napomena
	}
	if napomena != "" {
		r.uzVrh[letva] = napomena
	}
}

// bezPodataka je napomena kad uzvodna postaja nema podatke, pa je u računu
// zamjenjuje procjena iz ostalih.
func (q polaziste) bezPodataka(v Vrh) string {
	znacajke := v.Satni.Znacajke
	if v.Dnevni != nil {
		znacajke = slices.Concat(znacajke, v.Dnevni.Znacajke)
	}
	nema := map[string]bool{}
	for _, z := range znacajke {
		if z.Skupina != "" && math.IsNaN(q.znacajka(z)) {
			nema[z.Skupina] = true
		}
	}
	if len(nema) == 0 {
		return ""
	}
	return fmt.Sprintf("vrh %s računa se bez podataka uzvodnih postaja: %s", v.Letva, strings.Join(imena(nema), ", "))
}

// izostavljene je napomena kad neka elektrana mjeri, a drugi račun je ne čita,
// jer za skup elektrana koje sada mjere nije učen.
func (q polaziste) izostavljene(v Vrh, koristi Regresija) string {
	var o []string
	for _, u := range v.Uzvodne {
		if u.RitamElektrane && len(koristi.skupina(u.Niz)) == 0 && q.mjeri(u.Niz, v.VelikaVoda.Racuni) {
			o = append(o, u.Niz)
		}
	}
	if o == nil {
		return ""
	}
	return fmt.Sprintf("velika voda na vrhu %s računa se bez %s, jer model nije učen samo za elektrane koje sada mjere", v.Letva, strings.Join(o, ", "))
}

func (q polaziste) mjeri(niz string, racuni []Regresija) bool {
	for _, g := range racuni {
		if z := g.skupina(niz); len(z) > 0 {
			return !slices.ContainsFunc(z, func(x Znacajka) bool { return math.IsNaN(q.znacajka(x)) })
		}
	}
	return false
}

func (g Regresija) skupina(niz string) []Znacajka {
	var o []Znacajka
	for _, z := range g.Znacajke {
		if z.Skupina == niz {
			o = append(o, z)
		}
	}
	return o
}

// udio je koliko prognoze daje drugi račun, od 0 do 1.
func (w VelikaVoda) udio(srednjak float64) float64 {
	return nulaAkoNema(min(max((srednjak-w.Od)/(w.Do-w.Od), 0), 1))
}

// satni računa jedan satni dio i privlači ga srednjacima dana, ako ih ima.
func (q polaziste) satni(v Vrh, g Regresija, dani []float64) ([]float64, string) {
	s := g.uSatu(q.r.satNiza(q.mjesto))
	x, razlog := q.znacajke(g.Znacajke, s.Dopune)
	if razlog != "" {
		return nil, razlog
	}
	for j := range x {
		x[j] = (x[j] - s.Sredine[j]) / s.Odstupanja[j]
	}
	o := make([]float64, 1+len(s.Koeficijenti))
	o[0] = q.y[q.mjesto]
	for h, k := range s.Koeficijenti {
		o[1+h] = o[0] + linearno(k, x)
	}
	if g.OblikDana > 0 {
		hod := q.oblikDana(g.OblikDana)
		for h, k := range s.Oblik {
			o[1+h] += k * hod[h%danSati]
		}
	}
	if dani != nil {
		v.Dnevni.privuci(o[1:], dani, s.Tezine)
	}
	for h := range o[1:] {
		o[1+h] = v.iznadDna(o[1+h])
	}
	return o, ""
}

// linearno je stalni član i zbroj koeficijenata puta značajke.
func linearno(k, x []float64) float64 {
	z := k[0]
	for j, v := range x {
		z += k[j+1] * v
	}
	return z
}

// oblikDana vraća zadnji dnevni hod vrha po satima poslije polaznog: srednjak
// istog sata u zadnjih toliko dana, manje isti srednjak za polazni sat. Gdje je
// više od pola vrijednosti rupa, hoda nema.
func (q polaziste) oblikDana(dana int) [danSati]float64 {
	var o [danSati]float64
	for h := range o {
		o[h] = q.srednjakSata(danSati-1-h, dana)
	}
	polazni := o[danSati-1]
	for h := range o {
		o[h] = nulaAkoNema(o[h] - polazni)
	}
	return o
}

func (q polaziste) srednjakSata(prije, dana int) float64 {
	zbroj, broj := 0.0, 0
	for d := range dana {
		if t := q.mjesto - prije - d*danSati; t >= 0 && !math.IsNaN(q.y[t]) {
			zbroj += q.y[t]
			broj++
		}
	}
	if 2*broj < dana {
		return math.NaN()
	}
	return zbroj / float64(broj)
}
