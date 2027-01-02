package odziv

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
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
	if v.StarostSat < 0 || v.StarostSat > c.p.RokLetve || v.PremostiSat < 0 {
		return fmt.Errorf("starost zadnjeg sata mora biti od 0 do %d h, a premošćivanje ne može biti negativno", c.p.RokLetve)
	}
	if err := c.uzvodne(v); err != nil {
		return err
	}
	for _, d := range c.dijeloviVrha(v) {
		if err := d.provjeri(); err != nil {
			return fmt.Errorf("%s: %w", d.ime, err)
		}
	}
	return istiSati(v)
}

type dioVrha struct {
	ime      string
	provjeri func() error
}

func (c *provjera) dijeloviVrha(v Vrh) []dioVrha {
	dana := 0
	o := []dioVrha{}
	if v.Dnevni != nil {
		dana = c.p.DosegSat/danSati - 1
		o = append(o, dioVrha{"dnevni dio", func() error { return c.dnevni(v.Dnevni) }})
	}
	o = append(o, dioVrha{"satni dio", func() error { return c.regresija(v.Satni, dana) }})
	if w := v.VelikaVoda; w != nil {
		o = append(o, dioVrha{"velika voda", func() error {
			if !konacni([]float64{w.Od, w.Do}) || w.Do <= w.Od {
				return errors.New("granice udjela nisu po redu")
			}
			return nil
		}})
		for i, g := range w.Racuni {
			o = append(o, dioVrha{fmt.Sprintf("velika voda, %d. račun", i+1), func() error { return c.regresija(g, dana) }})
		}
	}
	return o
}

// istiSati provjerava da su svi dijelovi vrha učeni za iste sate dana, jer se
// polazni sat bira samo prema satnom.
func istiSati(v Vrh) error {
	treba := satiRegresije(v.Satni)
	if v.Dnevni != nil && !slices.Equal(treba, satiDnevnog(*v.Dnevni)) {
		return errors.New("dnevni dio nije učen za iste sate kao satni")
	}
	if v.VelikaVoda != nil && slices.ContainsFunc(v.VelikaVoda.Racuni, func(g Regresija) bool { return !slices.Equal(treba, satiRegresije(g)) }) {
		return errors.New("račun za veliku vodu nije učen za iste sate kao satni")
	}
	return nil
}

func satiRegresije(g Regresija) []int {
	o := make([]int, len(g.PoSatu))
	for i, s := range g.PoSatu {
		o[i] = s.SatUTC
	}
	return o
}

func satiDnevnog(d Dnevni) []int {
	o := make([]int, len(d.PoSatu))
	for i, s := range d.PoSatu {
		o[i] = s.SatUTC
	}
	return o
}

// uzvodne provjerava popis postaja i da se svaka značajka poziva na postaju s
// popisa, a satni dio ne na postaju s ritmom elektrane.
func (c *provjera) uzvodne(v Vrh) error {
	ritam := map[string]bool{}
	for _, u := range v.Uzvodne {
		if _, ima := ritam[u.Niz]; ima || !c.jeLetva(u.Niz) || u.Niz == v.Letva {
			return fmt.Errorf("uzvodna postaja %q nije među nizovima ili je navedena dvaput", u.Niz)
		}
		ritam[u.Niz] = u.RitamElektrane
	}
	for _, x := range v.znacajke() {
		if _, ima := ritam[x.Skupina]; !ima && x.Skupina != "" {
			return fmt.Errorf("značajka %s: postaja %q nije na popisu uzvodnih", x.Ime, x.Skupina)
		}
	}
	for _, x := range v.Satni.Znacajke {
		if ritam[x.Skupina] {
			return fmt.Errorf("značajka %s: postaja %s ima ritam elektrane, pa u satni dio smije samo kad je voda velika", x.Ime, x.Skupina)
		}
	}
	return nil
}

// jeLetva kaže je li niz vodostaj ili protok, a ne kiša.
func (c *provjera) jeLetva(ime string) bool {
	m, ima := c.mjere[ime]
	return ima && m != MjeraKisa
}

// regresija provjerava satni dio; tezina je broj dana koje privlači dnevni dio.
func (c *provjera) regresija(g Regresija, tezina int) error {
	if err := c.znacajke(g.Znacajke); err != nil {
		return err
	}
	if g.OblikDana < 0 {
		return errors.New("oblik dana ne može imati negativan broj dana")
	}
	for _, s := range g.PoSatu {
		if err := s.provjeri(g, c.p.DosegSat, tezina); err != nil {
			return fmt.Errorf("izdanje u %d h: %w", s.SatUTC, err)
		}
	}
	return satiIzdanja(satiRegresije(g))
}

func (s RegresijaSata) provjeri(g Regresija, doseg, tezina int) error {
	n, oblik := len(g.Znacajke), 0
	if g.OblikDana > 0 {
		oblik = doseg
	}
	if !brojeva(s.Sredine, n) || !brojeva(s.Odstupanja, n) || slices.ContainsFunc(s.Odstupanja, func(o float64) bool { return o <= 0 }) {
		return errors.New("sredine i odstupanja ne odgovaraju značajkama")
	}
	if err := matrica(s.Koeficijenti, doseg, n+1); err != nil {
		return fmt.Errorf("koeficijenti: %w", err)
	}
	if !brojeva(s.Oblik, oblik) {
		return fmt.Errorf("oblik dana treba %d brojeva", oblik)
	}
	if len(s.Tezine) != tezina || slices.ContainsFunc(s.Tezine, func(w float64) bool { return !(w >= 0 && w <= 1) }) {
		return fmt.Errorf("treba %d težina između 0 i 1", tezina)
	}
	return dopune(s.Dopune, g.Znacajke)
}

func (c *provjera) dnevni(d *Dnevni) error {
	if err := c.znacajke(d.Znacajke); err != nil {
		return err
	}
	if !slices.ContainsFunc(d.Znacajke, func(z Znacajka) bool { return z.Ime == d.Razina }) {
		return fmt.Errorf("značajka razine %q ne postoji", d.Razina)
	}
	dana := c.p.DosegSat / danSati
	if dana < 2 {
		return errors.New("dnevni dio privlači dane od drugoga nadalje, a doseg je samo jedan dan")
	}
	if err := d.pripremiHod(dana, c.p.DosegSat); err != nil {
		return err
	}
	for _, s := range d.PoSatu {
		if err := s.provjeri(dana, d.Znacajke); err != nil {
			return fmt.Errorf("izdanje u %d h: %w", s.SatUTC, err)
		}
	}
	return satiIzdanja(satiDnevnog(*d))
}

// pripremiHod provjerava lomove i iz njih računa hod popravka po satima.
func (d *Dnevni) pripremiHod(dana, doseg int) (err error) {
	if len(d.LomoviSat) != dana || d.LomoviSat[0] < 0 || d.LomoviSat[dana-1] > doseg || !rastu(d.LomoviSat) {
		return fmt.Errorf("lomova popravka treba biti %d, po redu i unutar dosega", dana)
	}
	d.hod, err = hodPopravka(d.LomoviSat, doseg)
	return err
}

func rastu(x []int) bool {
	for i := 1; i < len(x); i++ {
		if x[i] <= x[i-1] {
			return false
		}
	}
	return true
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
	return dopune(s.Dopune, z)
}

// tlo provjerava opise tla i pretvara dan od kojeg se zaliha vodi.
func (c *provjera) tlo() error {
	for _, t := range c.p.Tlo {
		if c.mjere[t.Niz] != MjeraKisa || slices.ContainsFunc(c.tla, func(x tlo) bool { return x.Niz == t.Niz }) {
			return fmt.Errorf("tlo: %q nije niz kiše ili je naveden dvaput", t.Niz)
		}
		od, err := t.provjeri()
		if err != nil {
			return fmt.Errorf("tlo %s: %w", t.Niz, err)
		}
		c.tla = append(c.tla, tlo{Tlo: t, od: od})
	}
	return nil
}

// provjeri vraća dan od kojeg se zaliha vodi, od 1. 1. 1970.
func (t Tlo) provjeri() (int, error) {
	od, err := time.Parse(time.DateOnly, t.Od)
	switch {
	case err != nil:
		return 0, fmt.Errorf("dan od kojeg se računa nije ispravan: %w", err)
	case od.Unix() < 0 || od.After(time.Now()):
		return 0, fmt.Errorf("dan od kojeg se računa (%s) mora biti od 1970-01-01 do danas", t.Od)
	case !konacni([]float64{t.Kapacitet, t.Zaliha}) || t.Zaliha < 0 || t.Kapacitet <= 0 || t.Zaliha > t.Kapacitet:
		return 0, errors.New("zaliha mora biti od nule do kapaciteta")
	case !brojeva(t.Isparavanje, 366) || slices.Min(t.Isparavanje) < 0:
		return 0, errors.New("isparavanje treba 366 brojeva, a nijedan ne može biti negativan")
	}
	return int(od.Unix() / 3600 / danSati), nil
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
		if err := c.znacajka(x); err != nil {
			return fmt.Errorf("značajka %s: %w", x.Ime, err)
		}
	}
	return nil
}

func (c *provjera) znacajka(x Znacajka) error {
	if len(x.Clanovi) == 0 && x.Tlo == nil || !konacni([]float64{x.Sredina, x.Mjerilo}) || x.Mjerilo <= 0 {
		return errors.New("nema članova ili joj mjerilo nije veće od nule")
	}
	if x.Tlo != nil {
		if err := c.stanjeTla(*x.Tlo); err != nil {
			return err
		}
	}
	for _, k := range x.Clanovi {
		if err := c.clan(k); err != nil {
			return err
		}
	}
	return nil
}

func (c *provjera) stanjeTla(t TloZnacajke) error {
	if !slices.ContainsFunc(c.tla, func(o tlo) bool { return o.Niz == t.Niz }) {
		return fmt.Errorf("tlo %q nije opisano", t.Niz)
	}
	if t.PrijeDana < 0 || !konacni([]float64{t.Sredina}) {
		return errors.New("stanje tla ima neispravan broj")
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
	vidjeno := map[string]bool{}
	for _, d := range popis {
		slucaj, err := d.slucaj(broj)
		if err != nil {
			return err
		}
		if vidjeno[slucaj] {
			return fmt.Errorf("%s navedena je dvaput", slucaj)
		}
		vidjeno[slucaj] = true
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

// slucaj opisuje kad dopuna vrijedi, bez obzira na red kojim su postaje navedene.
func (d Dopuna) slucaj(skupine map[string]int) (string, error) {
	if d.Skupina == "" || skupine[d.Skupina] == 0 || slices.Contains(d.Postoje, d.Skupina) {
		return "", fmt.Errorf("dopuna za skupinu %q nema smisla", d.Skupina)
	}
	postoje := slices.Sorted(slices.Values(d.Postoje))
	for i, s := range postoje {
		if s == "" || skupine[s] == 0 || (i > 0 && s == postoje[i-1]) {
			return "", fmt.Errorf("dopuna za %s: postaja %q nije na popisu ili je navedena dvaput", d.Skupina, s)
		}
	}
	return fmt.Sprintf("dopuna za %s kad postoje %v", d.Skupina, postoje), nil
}

func (d Dopuna) poznaje(ime string, z []Znacajka) bool {
	return slices.ContainsFunc(z, func(x Znacajka) bool {
		return x.Ime == ime && (x.Skupina == "" || slices.Contains(d.Postoje, x.Skupina))
	})
}
