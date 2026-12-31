package zamjena

// Provjera datoteke parametara. Dimenzije i imena, koje račun poslije uzima
// zdravo za gotovo, provjeravaju se ovdje.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

func pripremi(p *Parametri) (*Adapter, error) {
	a := &Adapter{p: p, nizovi: map[string]Niz{}}
	for _, korak := range []func() error{a.zaglavlje, a.trajanja, a.popisNizova, a.letve} {
		if err := korak(); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Adapter) zaglavlje() error {
	p := a.p
	switch {
	case p.Oblik != Oblik:
		return fmt.Errorf("oblik datoteke je %d, a program zna čitati oblik %d", p.Oblik, Oblik)
	case p.Inacica == "":
		return errors.New("nema imena inačice")
	case p.PremostiSat < 1:
		return errors.New("premošćivanje rupe mora biti barem 1 h")
	case !konacni(p.Prigusenje) || p.Prigusenje <= 0 || p.Prigusenje >= 1:
		return fmt.Errorf("prigušenje %g nije između 0 i 1", p.Prigusenje)
	case len(p.Letve) == 0:
		return errors.New("nema nijedne letve")
	}
	od, err := time.Parse(time.DateOnly, p.PuniOd)
	if err != nil {
		return fmt.Errorf("dan od kojeg se rupe popunjavaju nije ispravan: %w", err)
	}
	a.puniOd = int(od.Unix() / 3600)
	return nil
}

func (a *Adapter) trajanja() error {
	if len(a.p.TrajanjaSat) < 2 || a.p.TrajanjaSat[0] < 1 || !raste(a.p.TrajanjaSat) {
		return errors.New("trebaju barem dva trajanja šutnje, od najkraćeg prema najduljem")
	}
	return nil
}

func (a *Adapter) popisNizova() error {
	for _, n := range a.p.Nizovi {
		if _, ima := a.nizovi[n.Ime]; ima || n.Ime == "" {
			return fmt.Errorf("niz %q nema ime ili je naveden dvaput", n.Ime)
		}
		if n.PomakSat < 0 || n.KasniSat < 0 || n.NajnizaRazina != nil && !konacni(*n.NajnizaRazina) {
			return fmt.Errorf("niz %s ima neispravan pomak, kašnjenje ili najnižu razinu", n.Ime)
		}
		a.nizovi[n.Ime] = n
	}
	return nil
}

func (a *Adapter) letve() error {
	for i, l := range a.p.Letve {
		if slices.ContainsFunc(a.p.Letve[:i], func(x Letva) bool { return x.Letva == l.Letva }) {
			return fmt.Errorf("letva %s je navedena dvaput", l.Letva)
		}
		if err := a.letva(l); err != nil {
			return fmt.Errorf("letva %s: %w", l.Letva, err)
		}
	}
	return nil
}

func (a *Adapter) letva(l Letva) error {
	n, ima := a.nizovi[l.Letva]
	if !ima {
		return errors.New("nije među nizovima")
	}
	if n.PomakSat != 0 {
		return errors.New("niz letve koja se zamjenjuje ne smije biti pomaknut")
	}
	if len(l.Zamjene) == 0 {
		return errors.New("nema nijedne zamjene")
	}
	if err := a.pogreska(l.Zadrzano); err != nil {
		return fmt.Errorf("zadržano mjerenje: %w", err)
	}
	for _, z := range l.Zamjene {
		if err := a.zamjena(l.Letva, z); err != nil {
			return fmt.Errorf("zamjena %q: %w", z.Naziv, err)
		}
	}
	return nil
}

func (a *Adapter) pogreska(p []float64) error {
	if len(p) != len(a.p.TrajanjaSat) || !konacni(p...) || slices.Min(p) <= 0 {
		return fmt.Errorf("treba %d pogrešaka većih od nule, po jedna za svako trajanje", len(a.p.TrajanjaSat))
	}
	return nil
}

func (a *Adapter) zamjena(letva string, z Zamjena) error {
	if z.Naziv == "" || z.Naziv == Izmjereno {
		return errors.New("nema naziv ili se zove kao mjerenje")
	}
	if (z.Krivulja == nil) == (z.Pad == nil) {
		return errors.New("treba ili krivulju ili pad")
	}
	if err := a.pogreska(z.Pogreska); err != nil {
		return err
	}
	for _, d := range z.letve() {
		if _, ima := a.nizovi[d]; !ima || d == letva {
			return fmt.Errorf("ne može čitati niz %q", d)
		}
	}
	if z.Pad != nil {
		return z.Pad.provjeri()
	}
	return z.Krivulja.provjeri()
}

func (k *Krivulja) provjeri() error {
	n := len(k.Nizovi) * len(k.KasnjenjaSat)
	if n == 0 || k.KasnjenjaSat[0] < 0 || !raste(k.KasnjenjaSat) {
		return errors.New("krivulja treba barem jedan niz i kašnjenja po redu")
	}
	if len(k.Sredine) != n || len(k.Odstupanja) != n || len(k.Koeficijenti) != 1+n+len(k.Nizovi)*len(k.Koljena) {
		return errors.New("broj sredina, odstupanja ili koeficijenata krivulje ne odgovara broju nizova, kašnjenja i koljena")
	}
	if !konacni(slices.Concat(k.Koljena, k.Sredine, k.Odstupanja, k.Koeficijenti)...) || slices.Min(k.Odstupanja) <= 0 {
		return errors.New("krivulja ima neispravan broj")
	}
	return nil
}

func (p *Pad) provjeri() error {
	if !konacni(p.Razlika, p.Mnozitelj, p.EksponentProtoka, p.EksponentDubine, p.Dno, p.NajmanjaDubina, p.Promjena) {
		return errors.New("pad ima neispravan broj")
	}
	if p.Mnozitelj <= 0 || p.EksponentProtoka <= 0 || p.EksponentDubine <= 0 || p.NajmanjaDubina <= 0 || p.KasniSat < 0 {
		return errors.New("množitelj, eksponenti i najmanja dubina pada moraju biti veći od nule, a kašnjenje ne smije biti negativno")
	}
	for _, c := range slices.Concat(p.PutProtoka, p.PutRazine, p.Neosjetljivo) {
		if c.Sati < 0 || !konacni(c.Iznos) {
			return errors.New("putovanje vode ima neispravan broj")
		}
	}
	return p.provjeriIspravak()
}

func (p *Pad) provjeriIspravak() error {
	if len(p.Protoci) < 2 || len(p.Razine) < 2 || !raste(p.Protoci) || !raste(p.Razine) || !konacni(slices.Concat(p.Protoci, p.Razine)...) {
		return errors.New("ispravak treba barem po dva protoka i dvije razine, od najmanje prema najvećoj")
	}
	if len(p.Ispravak) != len(p.Protoci) {
		return fmt.Errorf("ispravak ima %d redaka, a protoka je %d", len(p.Ispravak), len(p.Protoci))
	}
	for i, r := range p.Ispravak {
		if len(r) != len(p.Razine) || !konacni(r...) {
			return fmt.Errorf("%d. redak ispravka nema točno %d ispravnih brojeva", i+1, len(p.Razine))
		}
	}
	return nil
}

func konacni(x ...float64) bool {
	return !slices.ContainsFunc(x, func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) })
}

func raste[T int | float64](x []T) bool {
	for i := 1; i < len(x); i++ {
		if !(x[i] > x[i-1]) {
			return false
		}
	}
	return true
}
