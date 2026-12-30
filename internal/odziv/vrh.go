package odziv

import (
	"fmt"
	"math"
	"slices"
)

// Vrh nema letvu iznad sebe koju bi lanac računao, pa se njegova promjena od
// sata izdanja prognozira izravno, posebnom regresijom za svaki sat dosega.

// vrh vraća putanju vrha: izmjereno, a poslije zadnje vrijednosti regresija.
// Kad regresije nema, drži se zadnja vrijednost; razlog tada kaže zašto.
func (r *racun) vrh(v Vrh) (putanja []float64, razlog string) {
	putanja = r.praznaPutanja()
	proslost, izdanje := r.m.Proslost(), r.n-1
	zadnji := r.zadnja[v.Letva]
	if zadnji < 0 {
		return putanja, "vrh nema nijedno mjerenje"
	}
	for i := range putanja {
		putanja[i] = r.niz[v.Letva][min(izdanje-proslost+i, zadnji)]
	}
	promjena, razlog := r.regresija(v)
	for h, d := range promjena {
		p := putanja[proslost] + d
		if v.Dno != nil {
			p = max(p, *v.Dno)
		}
		putanja[proslost+1+h] = p
	}
	return putanja, razlog
}

// regresija daje promjenu od sata izdanja za svaki sat dosega, ili razlog zašto
// je nema.
func (r *racun) regresija(v Vrh) ([]float64, string) {
	if r.zadnja[v.Letva] != r.n-1 {
		return nil, "vrh nema vrijednost u satu izdanja"
	}
	i := slices.IndexFunc(v.Satni.PoSatu, func(s RegresijaSata) bool { return s.SatUTC == r.sat%24 })
	if i < 0 {
		return nil, fmt.Sprintf("model vrha nije učen za izdanje u %d h UTC", r.sat%24)
	}
	s := v.Satni.PoSatu[i]
	x, razlog := r.znacajke(v.Satni.Znacajke, s.Dopune)
	if razlog != "" {
		return nil, razlog
	}
	o := make([]float64, len(s.Koeficijenti))
	for h, k := range s.Koeficijenti {
		o[h] = k[0]
		for j, z := range x {
			o[h] += k[j+1] * (z - s.Sredine[j]) / s.Odstupanja[j]
		}
	}
	return o, ""
}

// znacajke računa sve značajke. Značajke uzvodne postaje bez podataka zamjenjuje
// dopuna; razlog nije prazan kad neke značajke ipak nema.
func (r *racun) znacajke(z []Znacajka, dopune []Dopuna) ([]float64, string) {
	x := make([]float64, len(z))
	nema := map[string]bool{} // uzvodna postaja → nedostaje joj podatak
	for i, zn := range z {
		x[i] = r.znacajka(zn)
		if zn.Skupina != "" {
			nema[zn.Skupina] = nema[zn.Skupina] || math.IsNaN(x[i])
		} else if math.IsNaN(x[i]) {
			return nil, r.zastoNema(zn)
		}
	}
	sve := imena(nema)
	postoje := slices.DeleteFunc(slices.Clone(sve), func(s string) bool { return nema[s] })
	for _, s := range sve {
		if nema[s] && !dopuni(x, z, dopune, s, postoje) {
			return nil, fmt.Sprintf("uzvodna postaja %s nema podatke u satu izdanja", s)
		}
	}
	return x, ""
}

func (r *racun) zastoNema(z Znacajka) string {
	if slices.ContainsFunc(z.Clanovi, func(c Clan) bool { return c.PomakSat < 0 }) {
		return "prognoza kiše nije potpuna"
	}
	return fmt.Sprintf("niz %s ima rupu u zadnjim danima", z.Clanovi[0].Niz)
}

// dopuni upisuje u x značajke skupine izračunate iz onih koje postoje.
func dopuni(x []float64, z []Znacajka, dopune []Dopuna, skupina string, postoje []string) bool {
	i := slices.IndexFunc(dopune, func(d Dopuna) bool {
		ima := slices.Clone(d.Postoje)
		slices.Sort(ima)
		return d.Skupina == skupina && slices.Equal(ima, postoje)
	})
	if i < 0 {
		return false
	}
	redak := 0
	for j, zn := range z {
		if zn.Skupina != skupina {
			continue
		}
		k := dopune[i].Koeficijenti[redak]
		x[j] = k[0]
		for a, ime := range dopune[i].Iz {
			x[j] += k[a+1] * x[slices.IndexFunc(z, func(q Znacajka) bool { return q.Ime == ime })]
		}
		redak++
	}
	return true
}

func (r *racun) znacajka(z Znacajka) float64 {
	zbroj := 0.0
	for _, c := range z.Clanovi {
		v := r.srednjak(c)
		if c.Korijen {
			v = math.Sqrt(v)
		}
		zbroj += c.Tezina * v
	}
	return (zbroj - z.Sredina) / z.Mjerilo
}

// srednjak je prosjek SrednjakSat sati koji završavaju PomakSat sati prije
// izdanja. Kiša se ovdje čita kako je izmjerena, bez premošćenih rupa.
func (r *racun) srednjak(c Clan) float64 {
	kisa := r.m.nizovi[c.Niz].Mjera == MjeraKisa
	y := r.niz[c.Niz]
	if kisa {
		y = r.mjereno[c.Niz]
	}
	zbroj := 0.0
	for i := range c.SrednjakSat {
		t := r.n - 1 - c.PomakSat - i
		switch {
		case t < 0:
			return math.NaN()
		case t >= r.n: // samo kiša, provjereno pri učitavanju
			zbroj += r.kisaPoslije(c.Niz, y, t-r.n+1)
		default:
			zbroj += y[t]
		}
	}
	return zbroj / float64(c.SrednjakSat)
}
