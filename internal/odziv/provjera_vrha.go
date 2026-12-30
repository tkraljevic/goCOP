package odziv

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

func (c *provjera) vrhovi() error {
	for _, v := range c.p.RezervniVrhovi {
		if !slices.ContainsFunc(c.p.Lanac, func(k Karika) bool { return k.Letva == v.Letva }) {
			return fmt.Errorf("rezervni vrh %s nije letva lanca", v.Letva)
		}
	}
	for _, popis := range [][]Vrh{c.p.Vrhovi, c.p.RezervniVrhovi} {
		vidjeno := map[string]bool{}
		for _, v := range popis {
			if vidjeno[v.Letva] {
				return fmt.Errorf("vrh %s je naveden dvaput", v.Letva)
			}
			vidjeno[v.Letva] = true
			if err := c.vrh(v); err != nil {
				return fmt.Errorf("vrh %s: %w", v.Letva, err)
			}
		}
	}
	return nil
}

func (c *provjera) vrh(v Vrh) error {
	if !c.jeLetva(v.Letva) {
		return errors.New("letva nije među nizovima")
	}
	if v.Dno != nil && !konacni([]float64{*v.Dno}) {
		return errors.New("dno je neispravan broj")
	}
	if err := c.uzvodne(v); err != nil {
		return err
	}
	if err := c.regresija(v.Satni); err != nil {
		return fmt.Errorf("satni dio: %w", err)
	}
	if v.Dnevni == nil {
		return nil
	}
	if err := c.dnevni(*v.Dnevni); err != nil {
		return fmt.Errorf("dnevni dio: %w", err)
	}
	return nil
}

// uzvodne provjerava popis postaja i da se svaka značajka poziva na postaju s
// popisa, a satni dio ne na postaju s ritmom elektrane.
func (c *provjera) uzvodne(v Vrh) error {
	ritam := map[string]bool{}
	for _, u := range v.Uzvodne {
		if _, ima := ritam[u.Niz]; ima || !c.jeLetva(u.Niz) || u.Niz == v.Letva {
			return fmt.Errorf("uzvodna postaja %q nije među nizovima ili je navedena dvaput", u.Niz)
		}
		if drzi := c.drzi(u.Niz); u.KasniSat < 0 || drzi < u.KasniSat {
			return fmt.Errorf("uzvodna postaja %s kasni %d h, a zadnju vrijednost drži %d h", u.Niz, u.KasniSat, drzi)
		}
		ritam[u.Niz] = u.RitamElektrane
	}
	if v.Dnevni != nil {
		if err := poznateSkupine(v.Dnevni.Znacajke, ritam); err != nil {
			return err
		}
	}
	return satneSkupine(v.Satni.Znacajke, ritam)
}

func satneSkupine(z []Znacajka, ritam map[string]bool) error {
	for _, x := range z {
		if ritam[x.Skupina] {
			return fmt.Errorf("značajka %s: postaja %s ima ritam elektrane, pa ne smije u satni dio", x.Ime, x.Skupina)
		}
	}
	return poznateSkupine(z, ritam)
}

func poznateSkupine(z []Znacajka, uzvodne map[string]bool) error {
	for _, x := range z {
		if _, ima := uzvodne[x.Skupina]; !ima && x.Skupina != "" {
			return fmt.Errorf("značajka %s: postaja %q nije na popisu uzvodnih", x.Ime, x.Skupina)
		}
	}
	return nil
}

func (c *provjera) drzi(ime string) int {
	return c.p.Nizovi[slices.IndexFunc(c.p.Nizovi, func(n Niz) bool { return n.Ime == ime })].DrziSat
}

// jeLetva kaže je li niz vodostaj ili protok, a ne kiša.
func (c *provjera) jeLetva(ime string) bool {
	m, ima := c.mjere[ime]
	return ima && m != MjeraKisa
}

func (c *provjera) regresija(r Regresija) error {
	if err := c.znacajke(r.Znacajke); err != nil {
		return err
	}
	sati := make([]int, len(r.PoSatu))
	n := len(r.Znacajke)
	for i, s := range r.PoSatu {
		sati[i] = s.SatUTC
		if !brojeva(s.Sredine, n) || !brojeva(s.Odstupanja, n) || slices.ContainsFunc(s.Odstupanja, func(o float64) bool { return o <= 0 }) {
			return fmt.Errorf("izdanje u %d h: sredine i odstupanja ne odgovaraju značajkama", s.SatUTC)
		}
		if err := matrica(s.Koeficijenti, c.p.DosegSat, n+1); err != nil {
			return fmt.Errorf("izdanje u %d h: koeficijenti: %w", s.SatUTC, err)
		}
		if err := dopune(s.Dopune, r.Znacajke); err != nil {
			return fmt.Errorf("izdanje u %d h: %w", s.SatUTC, err)
		}
	}
	return satiIzdanja(sati)
}

func (c *provjera) dnevni(d Dnevni) error {
	if err := c.znacajke(d.Znacajke); err != nil {
		return err
	}
	dana := c.p.DosegSat / 24
	if d.SrednjakSat < 1 {
		return errors.New("srednjak mora biti barem 1 h")
	}
	if !slices.ContainsFunc(d.Znacajke, func(z Znacajka) bool { return z.Ime == d.ZnacajkaGranice }) {
		return fmt.Errorf("značajka granice %q ne postoji", d.ZnacajkaGranice)
	}
	if len(d.LomoviSat) != dana || !slices.IsSorted(d.LomoviSat) || d.LomoviSat[0] < 0 || d.LomoviSat[dana-1] > c.p.DosegSat {
		return fmt.Errorf("lomova popravka treba biti %d, po redu i unutar dosega", dana)
	}
	sati := make([]int, len(d.PoSatu))
	for i, s := range d.PoSatu {
		sati[i] = s.SatUTC
		if err := s.provjeri(dana, d.Znacajke); err != nil {
			return fmt.Errorf("izdanje u %d h: %w", s.SatUTC, err)
		}
	}
	return satiIzdanja(sati)
}

func (s DnevniSata) provjeri(dana int, z []Znacajka) error {
	if !konacni([]float64{s.Granica}) {
		return errors.New("granica je neispravan broj")
	}
	if err := matrica(s.Ispod, dana, len(z)+1); err != nil {
		return fmt.Errorf("koeficijenti ispod granice: %w", err)
	}
	if err := matrica(s.Iznad, dana, len(z)+1); err != nil {
		return fmt.Errorf("koeficijenti iznad granice: %w", err)
	}
	if len(s.Tezine) != dana || slices.ContainsFunc(s.Tezine, func(w float64) bool { return !(w >= 0 && w <= 1) }) {
		return fmt.Errorf("treba %d težina između 0 i 1", dana)
	}
	return dopune(s.Dopune, z)
}

func satiIzdanja(sati []int) error {
	if len(sati) == 0 {
		return errors.New("nema koeficijenata ni za jedan sat izdanja")
	}
	for i, s := range sati {
		if s < 0 || s > 23 || slices.Contains(sati[:i], s) {
			return fmt.Errorf("sat izdanja %d je neispravan ili naveden dvaput", s)
		}
	}
	return nil
}

func (c *provjera) znacajke(z []Znacajka) error {
	vidjeno := map[string]bool{}
	for _, x := range z {
		if x.Ime == "" || vidjeno[x.Ime] {
			return fmt.Errorf("značajka %q nema ime ili je navedena dvaput", x.Ime)
		}
		vidjeno[x.Ime] = true
		if len(x.Clanovi) == 0 || !konacni([]float64{x.Sredina, x.Mjerilo}) || x.Mjerilo <= 0 {
			return fmt.Errorf("značajka %s nema članova ili joj mjerilo nije veće od nule", x.Ime)
		}
		for _, k := range x.Clanovi {
			if err := c.clan(k); err != nil {
				return fmt.Errorf("značajka %s: %w", x.Ime, err)
			}
		}
	}
	return nil
}

func (c *provjera) clan(k Clan) error {
	mjera, ima := c.mjere[k.Niz]
	switch {
	case !ima:
		return fmt.Errorf("niz %q ne postoji", k.Niz)
	case k.SrednjakSat < 1:
		return fmt.Errorf("srednjak niza %s mora biti barem 1 h", k.Niz)
	case k.PomakSat < 0 && mjera != MjeraKisa:
		return fmt.Errorf("niz %s čita vrijednost poslije izdanja, a to smije samo kiša", k.Niz)
	case -k.PomakSat > c.p.DosegSat:
		return fmt.Errorf("niz %s čita kišu izvan dosega", k.Niz)
	case math.IsNaN(k.Tezina) || math.IsInf(k.Tezina, 0):
		return fmt.Errorf("težina niza %s je neispravna", k.Niz)
	}
	return nil
}

// dopune provjerava da dopuna računa sve značajke svoje skupine, i to samo iz
// značajki koje su u tom slučaju poznate.
func dopune(popis []Dopuna, z []Znacajka) error {
	broj := map[string]int{}
	for _, x := range z {
		broj[x.Skupina]++
	}
	for _, d := range popis {
		if d.Skupina == "" || broj[d.Skupina] == 0 || slices.Contains(d.Postoje, d.Skupina) {
			return fmt.Errorf("dopuna za skupinu %q nema smisla", d.Skupina)
		}
		for _, ime := range d.Iz {
			if !d.poznaje(ime, z) {
				return fmt.Errorf("dopuna za %s čita značajku %q koje tada nema", d.Skupina, ime)
			}
		}
		if err := matrica(d.Koeficijenti, broj[d.Skupina], len(d.Iz)+1); err != nil {
			return fmt.Errorf("dopuna za %s: %w", d.Skupina, err)
		}
	}
	return nil
}

func (d Dopuna) poznaje(ime string, z []Znacajka) bool {
	return slices.ContainsFunc(z, func(x Znacajka) bool {
		return x.Ime == ime && (x.Skupina == "" || slices.Contains(d.Postoje, x.Skupina))
	})
}
