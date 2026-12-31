package odziv

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Vrh nema letvu iznad sebe koju bi lanac računao, pa se njegova promjena
// prognozira izravno, posebnom regresijom za svaki sat dosega.

// polaziste je mjesto u nizovima od kojeg prognoza vrha kreće.
type polaziste struct {
	r      *racun
	letva  string
	y      []float64 // niz vrha
	mjesto int
}

// vrh vraća putanju vrha: izmjereno do sata izdanja, a dalje prognoza. Kad nje
// nema, drži se zadnja vrijednost; razlog tada kaže zašto.
func (r *racun) vrh(v Vrh) (putanja []float64, razlog string) {
	putanja = r.praznaPutanja()
	proslost, izdanje, zadnja := r.m.Proslost(), r.n-1, r.zadnja[v.Letva]
	if zadnja < 0 {
		return putanja, "vrh nema nijedno mjerenje"
	}
	for i := range putanja {
		putanja[i] = r.niz[v.Letva][min(izdanje-proslost+i, zadnja)]
	}
	prognoza, razlog := r.prognozaVrha(v)
	if razlog == "" {
		copy(putanja[proslost:], prognoza)
	}
	return putanja, razlog
}

func (r *racun) prognozaVrha(v Vrh) ([]float64, string) {
	switch {
	case r.zadnja[v.Letva] != r.n-1:
		return nil, "vrh nema vrijednost u satu izdanja"
	case v.Satni.uSatu(r.sat) == nil:
		return nil, fmt.Sprintf("model vrha nije učen za izdanje u %d h", r.sat%danSati)
	}
	return polaziste{r: r, letva: v.Letva, y: r.niz[v.Letva], mjesto: r.n - 1}.prognoza(v)
}

func (g Regresija) uSatu(sat int) *RegresijaSata {
	for i := range g.PoSatu {
		if g.PoSatu[i].SatUTC == sat%danSati {
			return &g.PoSatu[i]
		}
	}
	return nil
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
	q.r.uzVrh[v.Letva] = q.izostavljene(v, koristi)
	return o, ""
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
