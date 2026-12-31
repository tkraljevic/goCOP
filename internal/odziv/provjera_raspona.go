package odziv

import (
	"errors"
	"fmt"
	"slices"
)

func (c *provjera) raspon() error {
	p := c.p.Raspon
	if p == nil {
		return nil
	}
	if err := c.zaglavljeRaspona(p); err != nil {
		return fmt.Errorf("raspon: %w", err)
	}
	vidjeno := map[string]bool{}
	for _, l := range p.Letve {
		if vidjeno[l.Letva] {
			return fmt.Errorf("raspon letve %s naveden je dvaput", l.Letva)
		}
		vidjeno[l.Letva] = true
		if err := c.rasponLetve(l, len(p.DoseziSat)); err != nil {
			return fmt.Errorf("raspon letve %s: %w", l.Letva, err)
		}
	}
	return nil
}

func (c *provjera) zaglavljeRaspona(p *Raspon) error {
	if q := p.Percentili; !brojeva(q, 2) || q[0] <= 0 || q[0] >= q[1] || q[1] >= 1 {
		return fmt.Errorf("percentili %v nisu dva rastuća broja između 0 i 1", q)
	}
	if !rastuOdDo(p.DoseziSat, 1, c.p.DosegSat) {
		return fmt.Errorf("dosezi trebaju rasti od 1 do %d h", c.p.DosegSat)
	}
	if p.ProvjerenDoSat < 1 {
		return errors.New("treba pisati za koliko je sati šutnje raspon provjeren")
	}
	if c.lag-1+c.p.RokLetve < danSati {
		return errors.New("računa se manje od 24 h prije izdanja, a treba promjena u zadnja 24 h")
	}
	return nil
}

func rastuOdDo(x []int, prvi, zadnji int) bool {
	if len(x) < 2 || x[0] != prvi || x[len(x)-1] != zadnji {
		return false
	}
	for i := 1; i < len(x); i++ {
		if x[i] <= x[i-1] {
			return false
		}
	}
	return true
}

func (c *provjera) rasponLetve(l RasponLetve, doseza int) error {
	i := slices.IndexFunc(c.p.Lanac, func(k Karika) bool { return k.Letva == l.Letva })
	if i < 0 {
		return errors.New("letva nije u lancu")
	}
	if !konacni([]float64{l.Granica}) {
		return errors.New("granica visoke vode nije broj")
	}
	for _, k := range [][][]float64{l.Dolje, l.Gore} {
		if err := matrica(k, doseza, pokazatelja); err != nil {
			return fmt.Errorf("koeficijenti: %w", err)
		}
	}
	if !brojeva(l.Pogreska, doseza) || slices.Min(l.Pogreska) <= 0 {
		return fmt.Errorf("pogreška za svaki od %d dosega treba biti veća od nule", doseza)
	}
	return c.omjeriRezervi(c.p.Lanac[i], l.Rezerve, doseza)
}

func (c *provjera) omjeriRezervi(k Karika, rezerve []OmjerRezerve, doseza int) error {
	for i, r := range rezerve {
		if !c.jeRezerva(k, r.Cvor) || slices.ContainsFunc(rezerve[:i], func(x OmjerRezerve) bool { return x.Cvor == r.Cvor }) {
			return fmt.Errorf("%q nije rezerva te letve ili je navedena dvaput", r.Cvor)
		}
		if !brojeva(r.Omjer, doseza) || slices.Min(r.Omjer) < 1 {
			return fmt.Errorf("rezerva %s treba %d omjera, svaki barem 1", r.Cvor, doseza)
		}
	}
	return nil
}

func (c *provjera) jeRezerva(k Karika, ime string) bool {
	if ime == IzvorVrh {
		return slices.ContainsFunc(c.p.RezervniVrhovi, func(v Vrh) bool { return v.Letva == k.Letva })
	}
	return slices.Contains(k.Rezerve, ime)
}
