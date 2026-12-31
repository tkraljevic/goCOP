package odziv

import (
	"fmt"
	"math"
	"slices"
)

// znacajke računa sve značajke. Značajke uzvodne postaje bez podataka zamjenjuje
// dopuna; razlog nije prazan kad neke značajke ipak nema.
func (q polaziste) znacajke(z []Znacajka, dopune []Dopuna) ([]float64, string) {
	x := make([]float64, len(z))
	nema := map[string]bool{} // uzvodna postaja → nedostaje joj podatak
	for i, zn := range z {
		x[i] = q.znacajka(zn)
		if zn.Skupina != "" {
			nema[zn.Skupina] = nema[zn.Skupina] || math.IsNaN(x[i])
		} else if math.IsNaN(x[i]) {
			return nil, zn.zastoNema()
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

func (z Znacajka) zastoNema() string {
	if slices.ContainsFunc(z.Clanovi, func(c Clan) bool { return c.PomakSat < 0 }) {
		return "prognoza kiše nije potpuna"
	}
	if len(z.Clanovi) == 0 {
		return fmt.Sprintf("stanje tla (%s) nije poznato", z.Tlo.Niz)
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
	iz := make([]float64, len(dopune[i].Iz))
	for a, ime := range dopune[i].Iz {
		iz[a] = x[slices.IndexFunc(z, func(q Znacajka) bool { return q.Ime == ime })]
	}
	redak := 0
	for j, zn := range z {
		if zn.Skupina == skupina {
			x[j] = linearno(dopune[i].Koeficijenti[redak], iz)
			redak++
		}
	}
	return true
}

func (q polaziste) znacajka(z Znacajka) float64 {
	zbroj := 0.0
	for _, c := range z.Clanovi {
		v := q.srednjak(c)
		if c.Korijen {
			v = math.Sqrt(max(v, 0))
		}
		zbroj += c.Tezina * v
	}
	if z.Tlo != nil {
		tlo := 0.0
		if !q.r.prosjecnoTlo {
			tlo = q.r.punoTlo(z.Tlo.Niz, q.r.satNiza(q.mjesto)/danSati-z.Tlo.PrijeDana) - z.Tlo.Sredina
		}
		if len(z.Clanovi) == 0 {
			zbroj = 1
		}
		zbroj *= tlo
	}
	return (zbroj - z.Sredina) / z.Mjerilo
}

// srednjak je prosjek SrednjakSat sati koji završavaju PomakSat sati prije
// polaznog. Kiša se ovdje čita kako je izmjerena, bez premošćenih rupa.
func (q polaziste) srednjak(c Clan) float64 {
	r, y := q.r, q.r.niz[c.Niz]
	switch {
	case c.Niz == q.letva:
		y = q.y
	case r.m.nizovi[c.Niz].Mjera == MjeraKisa:
		y = r.mjereno[c.Niz]
	}
	zbroj := 0.0
	for i := range c.SrednjakSat {
		t := q.mjesto - c.PomakSat - i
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
