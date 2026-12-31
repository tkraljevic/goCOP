package odziv

// Provjera datoteke parametara. Sve što račun poslije uzima zdravo za gotovo
// (dimenzije, imena, red računanja) provjerava se ovdje, da greška u izvozu
// stane na učitavanju, a ne u prognozi.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

type provjera struct {
	p     *Parametri
	mjere map[string]string // niz → mjera
	lag   int               // broj kašnjenja u najduljoj osnovici

	davateljiOd int // sat od 1970.
	tla         []tlo
}

func (p *Parametri) provjeri() (*provjera, error) {
	c := &provjera{p: p, mjere: map[string]string{}}
	for _, korak := range []func() error{c.zaglavlje, c.nizovi, c.osnovice, c.cvorovi, c.tlo, c.vrhovi, c.kise, c.popuna, c.raspon} {
		if err := korak(); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *provjera) zaglavlje() error {
	p := c.p
	switch {
	case p.Oblik != Oblik:
		return fmt.Errorf("oblik datoteke je %d, a program zna čitati oblik %d", p.Oblik, Oblik)
	case p.Inacica == "":
		return errors.New("nema imena inačice")
	case p.DosegSat < 24 || p.DosegSat%24 != 0:
		return fmt.Errorf("doseg %d h nije cijeli broj dana", p.DosegSat)
	case p.RokLetve < 1 || p.RokOstatka < 1:
		return errors.New("rok letve i rok ostatka moraju biti barem 1 h")
	case len(p.Lanac) == 0:
		return errors.New("lanac nema nijednu letvu")
	}
	return nil
}

func (c *provjera) nizovi() error {
	for _, n := range c.p.Nizovi {
		if _, ima := c.mjere[n.Ime]; ima || n.Ime == "" {
			return fmt.Errorf("niz %q nema ime ili je naveden dvaput", n.Ime)
		}
		if n.Mjera != MjeraVodostaj && n.Mjera != MjeraProtok && n.Mjera != MjeraKisa {
			return fmt.Errorf("niz %s ima nepoznatu mjeru %q", n.Ime, n.Mjera)
		}
		if n.PremostiSat < 0 || n.DrziSat < 0 || n.PremostiSat*n.DrziSat != 0 {
			return fmt.Errorf("niz %s: rupa se ili premošćuje ili drži zadnju vrijednost, a sati ne mogu biti negativni", n.Ime)
		}
		c.mjere[n.Ime] = n.Mjera
	}
	return nil
}

func (c *provjera) osnovice() error {
	for _, ime := range imena(c.p.Osnovice) {
		o := c.p.Osnovice[ime]
		if len(o) == 0 || len(o[0]) < 2 {
			return fmt.Errorf("osnovica %s je prazna", ime)
		}
		c.lag = max(c.lag, len(o[0]))
		if err := matrica(o, len(o), len(o[0])); err != nil {
			return fmt.Errorf("osnovica %s: %w", ime, err)
		}
	}
	return nil
}

func (c *provjera) cvorovi() error {
	vidjeno := map[string]bool{}
	for _, v := range c.p.Cvorovi {
		if v.Ime == "" || vidjeno[v.Ime] {
			return fmt.Errorf("čvor %q nema ime ili je naveden dvaput", v.Ime)
		}
		if v.Ime == IzvorVrh {
			return fmt.Errorf("čvor se ne smije zvati %q, jer to ime znači regresiju vrha", v.Ime)
		}
		vidjeno[v.Ime] = true
		if err := c.cvor(v); err != nil {
			return fmt.Errorf("čvor %s: %w", v.Ime, err)
		}
	}
	return nil
}

func (c *provjera) cvor(v Cvor) error {
	if !c.jeLetva(v.Letva) {
		return fmt.Errorf("letva %q nije među nizovima", v.Letva)
	}
	if err := c.ploha(v, v.Glavni); err != nil {
		return fmt.Errorf("glavni ulaz: %w", err)
	}
	if v.Dodatni != nil {
		if err := c.ploha(v, *v.Dodatni); err != nil {
			return fmt.Errorf("dodatni ulaz: %w", err)
		}
	}
	if v.Uvjetni != nil {
		if err := c.uvjetni(v); err != nil {
			return fmt.Errorf("uvjetni ulaz: %w", err)
		}
	}
	return v.Filtar.provjeri()
}

func (c *provjera) uvjetni(v Cvor) error {
	if err := c.ploha(v, v.Uvjetni.Ploha); err != nil {
		return err
	}
	w := v.Uvjetni.Tezina
	if (w.Niz == "") == (w.NajveciDan == nil) {
		return errors.New("težina treba ili niz ili dan u godini")
	}
	brojevi := []float64{v.Uvjetni.Prag, w.Jedan, w.Nula}
	if w.NajveciDan != nil {
		brojevi = append(brojevi, *w.NajveciDan)
	}
	if !konacni(brojevi) {
		return errors.New("prag ili težina imaju neispravan broj")
	}
	if w.Niz != "" && (!c.jeLetva(w.Niz) || w.Niz == v.Letva || w.Jedan == w.Nula) {
		return fmt.Errorf("težina po nizu %q nema smisla", w.Niz)
	}
	return nil
}

func (c *provjera) ploha(v Cvor, u Ploha) error {
	if _, ima := c.mjere[u.Niz]; !ima {
		return fmt.Errorf("ulaz %q nije među nizovima", u.Niz)
	}
	if u.Niz == v.Letva {
		return errors.New("letva čita samu sebe")
	}
	o, ima := c.p.Osnovice[u.Osnovica]
	if !ima {
		return fmt.Errorf("osnovica %q ne postoji", u.Osnovica)
	}
	if len(u.Razine) < 2 || !konacni(u.Razine) {
		return errors.New("trebaju barem dvije razine")
	}
	for i := 1; i < len(u.Razine); i++ {
		if u.Razine[i] <= u.Razine[i-1] {
			return fmt.Errorf("razine ne rastu (%d. mjesto)", i+1)
		}
	}
	if err := matrica(u.Koeficijenti, len(u.Razine), len(o)); err != nil {
		return fmt.Errorf("koeficijenti: %w", err)
	}
	return nil
}

func (f Filtar) provjeri() error {
	if !konacni([]float64{f.SumPomaka, f.Prigusenje, f.SumBrzog, f.SumMjerenja}) {
		return errors.New("filtar ima neispravan broj")
	}
	if f.SumPomaka <= 0 || f.SumBrzog <= 0 || f.SumMjerenja <= 0 {
		return errors.New("šumovi filtra moraju biti veći od nule")
	}
	if f.Prigusenje <= 0 || f.Prigusenje >= 1 {
		return fmt.Errorf("prigušenje filtra %g nije između 0 i 1", f.Prigusenje)
	}
	return nil
}

func (c *provjera) kise() error {
	dana := c.p.DosegSat / 24
	vidjeno := map[string]bool{}
	for _, u := range c.p.Umjeravanje {
		if c.mjere[u.Niz] != MjeraKisa {
			return fmt.Errorf("umjeravanje kiše: %q nije niz kiše", u.Niz)
		}
		if vidjeno[u.Niz] {
			return fmt.Errorf("umjeravanje kiše: %q je navedena dvaput", u.Niz)
		}
		vidjeno[u.Niz] = true
		if !brojeva(u.Stalno, dana) || !brojeva(u.Nagib, dana) {
			return fmt.Errorf("umjeravanje kiše %s treba po %d brojeva", u.Niz, dana)
		}
	}
	return nil
}

func (c *provjera) popuna() error {
	if c.p.Popuna == nil {
		return nil
	}
	if c.p.Popuna.RokSat < 1 {
		return errors.New("popuna: rok mora biti barem 1 h")
	}
	od, err := time.Parse(time.DateOnly, c.p.Popuna.DavateljiOd)
	if err != nil {
		return fmt.Errorf("popuna: dan od kojeg se čitaju druge letve nije ispravan: %w", err)
	}
	c.davateljiOd = int(od.Unix() / 3600)
	for i, l := range c.p.Popuna.Letve {
		if slices.ContainsFunc(c.p.Popuna.Letve[:i], func(x PopunaLetve) bool { return x.Letva == l.Letva }) {
			return fmt.Errorf("popuna letve %s: navedena je dvaput", l.Letva)
		}
		if err := c.popunaLetve(l); err != nil {
			return fmt.Errorf("popuna letve %s: %w", l.Letva, err)
		}
	}
	return nil
}

func (c *provjera) popunaLetve(l PopunaLetve) error {
	if !c.jeLetva(l.Letva) {
		return errors.New("letva nije među nizovima")
	}
	if len(l.Davatelji) > 0 && c.mjere[l.Razina] != MjeraVodostaj {
		return fmt.Errorf("razina %q nije niz vodostaja", l.Razina)
	}
	if len(l.PogreskaCvora) > 0 {
		if err := pogreske(l.PogreskaCvora); err != nil {
			return err
		}
	}
	for _, d := range l.Davatelji {
		if err := c.davatelj(d); err != nil {
			return err
		}
	}
	return nil
}

func (c *provjera) davatelj(d Davatelj) error {
	if c.mjere[d.Niz] != MjeraVodostaj {
		return fmt.Errorf("davatelj %q nije niz vodostaja", d.Niz)
	}
	if d.KasnjenjeSat < 0 || !konacni([]float64{d.Spori, d.Brzi}) {
		return fmt.Errorf("davatelj %s ima neispravno kašnjenje ili omjer", d.Niz)
	}
	if err := pogreske(d.Pogreska); err != nil {
		return fmt.Errorf("davatelj %s: %w", d.Niz, err)
	}
	return nil
}

// pogreske traži barem dva trajanja, jer se između njih računa pravcem.
func pogreske(p []Pogreska) error {
	if len(p) < 2 {
		return errors.New("pogreška treba barem dva trajanja")
	}
	for i, x := range p {
		if !konacni([]float64{x.Iznos}) || x.Iznos <= 0 || x.Sati < 1 || (i > 0 && x.Sati <= p[i-1].Sati) {
			return fmt.Errorf("%d. pogreška po trajanju je neispravna ili nije po redu", i+1)
		}
	}
	return nil
}

// matrica provjerava dimenzije i da je svaki broj konačan.
func matrica(m [][]float64, redaka, stupaca int) error {
	if len(m) != redaka {
		return fmt.Errorf("redaka je %d, a treba ih %d", len(m), redaka)
	}
	for i, r := range m {
		if len(r) != stupaca {
			return fmt.Errorf("u %d. retku je %d brojeva, a treba ih %d", i+1, len(r), stupaca)
		}
		if !konacni(r) {
			return fmt.Errorf("u %d. retku je neispravan broj", i+1)
		}
	}
	return nil
}

// brojeva kaže ima li x točno n brojeva i jesu li svi konačni.
func brojeva(x []float64, n int) bool { return len(x) == n && konacni(x) }

func konacni(x []float64) bool {
	return !slices.ContainsFunc(x, func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) })
}

// imena vraća ključeve po redu, da ista datoteka uvijek javi istu grešku.
func imena[V any](m map[string]V) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	slices.Sort(o)
	return o
}
