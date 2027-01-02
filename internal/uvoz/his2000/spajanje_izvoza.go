package his2000

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Izvozi iste veličine i gustoće čine jedan niz: HIS daje godinu po godinu, a
// ista godina zna stići dvaput. Kad se dva izvoza u istom trenutku razlikuju,
// ime datoteke ne kaže koji vrijedi: „kopija (1)” zna biti i starija i novija.
// Zato odlučuje sadržaj, a kad ni iz njega nije jasno, niz se ne upisuje.

// izvozNiza je jedan izvoz s vrijednostima po trenutku.
type izvozNiza struct {
	*Sadrzaj
	po     map[time.Time]string
	od, do time.Time
}

func noviIzvozNiza(s *Sadrzaj) *izvozNiza {
	x := &izvozNiza{Sadrzaj: s, po: make(map[time.Time]string, len(s.Niz)), od: s.Niz[0].Kad, do: s.Niz[0].Kad}
	for _, v := range s.Niz {
		if _, ima := x.po[v.Kad]; !ima {
			x.po[v.Kad] = v.V
		}
		if v.Kad.Before(x.od) {
			x.od = v.Kad
		}
		if v.Kad.After(x.do) {
			x.do = v.Kad
		}
	}
	return x
}

// pokriva javlja ima li izvoz sve trenutke drugoga.
func (x *izvozNiza) pokriva(y *izvozNiza) bool {
	for kad := range y.po {
		if _, ima := x.po[kad]; !ima {
			return false
		}
	}
	return true
}

// spor su dva izvoza istog niza s različitim vrijednostima u istom trenutku.
type spor struct {
	a, b    *izvozNiza
	razlike []time.Time
}

// nadiSpor uspoređuje dva izvoza; bez razlika vraća laž.
func nadiSpor(a, b *izvozNiza) (spor, bool) {
	s := spor{a: a, b: b}
	if a.do.Before(b.od) || b.do.Before(a.od) {
		return s, false
	}
	for kad, v := range a.po {
		if w, ima := b.po[kad]; ima && !istiBroj(v, w) {
			s.razlike = append(s.razlike, kad)
		}
	}
	slices.SortFunc(s.razlike, time.Time.Compare)
	return s, len(s.razlike) > 0
}

// potpuniji vraća izvoz koji ima sve što i drugi, i onaj koji ispada. Kad
// nijedan ne pokriva drugoga, ili oba imaju iste trenutke, nema odgovora.
func (s spor) potpuniji() (ostaje, ispada *izvozNiza) {
	aIma, bIma := s.a.pokriva(s.b), s.b.pokriva(s.a)
	switch {
	case aIma && !bIma:
		return s.a, s.b
	case bIma && !aIma:
		return s.b, s.a
	}
	return nil, nil
}

// opis kaže od kojeg se izvoza x razlikuje i gdje.
func (s spor) opis(x *izvozNiza) string {
	drugi := s.b
	if x == s.b {
		drugi = s.a
	}
	kad := s.razlike[0]
	return fmt.Sprintf("razlikuje se od %s u %d vrijednosti, prvi put %s (%s prema %s)",
		drugi.Ime, len(s.razlike), opisTrenutka(kad, x.Niz[0].Dan), x.po[kad], drugi.po[kad])
}

func opisTrenutka(kad time.Time, dan bool) string {
	if dan {
		return kad.Format("2. 1. 2006.")
	}
	return kad.Format("2. 1. 2006. u 15:04")
}

// drugaPostaja javlja kaže li zaglavlje da je y izvoz druge postaje. HIS-2000
// piše samo naziv, a letva.voda.hr broj i drukčije složen naziv, pa se izvozi iz
// ta dva izvora po zaglavlju ne mogu usporediti. Ne može ni onaj bez naziva.
func (x *izvozNiza) drugaPostaja(y *izvozNiza) bool {
	a, b := x.Postaja, y.Postaja
	if a.Naziv == "" || b.Naziv == "" || (a.Sifra == "") != (b.Sifra == "") {
		return false
	}
	if a.Sifra != "" {
		return a.Sifra != b.Sifra
	}
	return !strings.EqualFold(jednoRazmaknuto(a.Naziv), jednoRazmaknuto(b.Naziv))
}

func jednoRazmaknuto(s string) string { return strings.Join(strings.Fields(s), " ") }

// razloziDvijuPostaja kaže za svaku datoteku niza koje su postaje pomiješane, a
// prazno je kad ih zaglavlja ne razlikuju. Dvije postaje nisu jedan niz ni kad
// se njihove godine lijepo nastavljaju.
func razloziDvijuPostaja(izvozi []*izvozNiza) []string {
	var out []string
	pomijesane := false
	for _, x := range izvozi {
		j := slices.IndexFunc(izvozi, x.drugaPostaja)
		if j < 0 {
			out = append(out, fmt.Sprintf("%s — ne upisuje se, jer su izvozi istog niza (%s) s dvije postaje", x.Ime, x.Vrsta.opis()))
			continue
		}
		pomijesane = true
		out = append(out, fmt.Sprintf("%s — postaja je „%s”, a u %s je postaja „%s”. Niz (%s) se ne upisuje; pošalji svaku postaju zasebno",
			x.Ime, x.Postaja.Naziv, izvozi[j].Ime, izvozi[j].Postaja.Naziv, x.Vrsta.opis()))
	}
	if !pomijesane {
		return nil
	}
	return out
}

// spojiIzvoze spaja izvoze iste veličine i gustoće u jedan niz po vremenu.
// Datoteke koje se ne upisuju vraća s razlogom.
func (p *Posao) spojiIzvoze(nizovi []*Sadrzaj) (spojeni []*Sadrzaj, preskoceno []string, err error) {
	for _, izvozi := range poVrsti(nizovi) {
		s, razlozi, err := p.spojiVrstu(izvozi)
		if err != nil {
			return nil, preskoceno, err
		}
		preskoceno = append(preskoceno, razlozi...)
		if s != nil {
			spojeni = append(spojeni, s)
		}
	}
	return spojeni, preskoceno, nil
}

// poVrsti slaže izvoze po veličini i gustoći, redom kojim se prvi put jave.
func poVrsti(nizovi []*Sadrzaj) [][]*izvozNiza {
	var redom [][]*izvozNiza
	mjesto := map[Vrsta]int{}
	for _, s := range nizovi {
		j, ima := mjesto[s.Vrsta]
		if !ima {
			j = len(redom)
			mjesto[s.Vrsta] = j
			redom = append(redom, nil)
		}
		redom[j] = append(redom[j], noviIzvozNiza(s))
	}
	return redom
}

// spojiVrstu spaja izvoze jednog niza iste postaje. Kad se razlikuju, ispada izvoz koji
// drugi cijeli pokriva. Bez „prepiši” to vrijedi samo kad se ono što ostaje
// slaže sa zatečenim nizom; inače se ne upisuje ništa.
func (p *Posao) spojiVrstu(izvozi []*izvozNiza) (*Sadrzaj, []string, error) {
	if razlozi := razloziDvijuPostaja(izvozi); razlozi != nil {
		return nil, razlozi, nil
	}
	sporovi := nadiSporove(izvozi)
	if len(sporovi) == 0 {
		return spojiSlozne(izvozi), nil, nil
	}
	ostaju, ispali, rijeseno := rijesiSporove(izvozi, sporovi)
	if !rijeseno {
		return nil, razloziZastoja(izvozi, sporovi), nil
	}
	spoj := spojiSlozne(ostaju)
	if !p.Zamijeni {
		slaze, err := p.slazeSeSaZatecenim(spoj)
		if err != nil {
			return nil, nil, err
		}
		if !slaze {
			return nil, razloziZastoja(izvozi, sporovi), nil
		}
	}
	return spoj, ispali, nil
}

func nadiSporove(izvozi []*izvozNiza) []spor {
	var out []spor
	for i, a := range izvozi {
		for _, b := range izvozi[i+1:] {
			if s, ima := nadiSpor(a, b); ima {
				out = append(out, s)
			}
		}
	}
	return out
}

// rijesiSporove miče izvoze koje drugi pokriva, s razlogom za svaki. Kad bi i
// nakon toga ostala dva koja se razlikuju, spor nije riješen.
func rijesiSporove(izvozi []*izvozNiza, sporovi []spor) (ostaju []*izvozNiza, ispali []string, rijeseno bool) {
	razlog := razloziIspadanja(sporovi)
	if slices.ContainsFunc(sporovi, func(s spor) bool { return razlog[s.a] == "" && razlog[s.b] == "" }) {
		return nil, nil, false
	}
	for _, x := range izvozi {
		if r := razlog[x]; r != "" {
			ispali = append(ispali, r)
			continue
		}
		ostaju = append(ostaju, x)
	}
	return ostaju, ispali, true
}

// razloziIspadanja su izvozi kojima drugi izvoz pokriva sve trenutke, i zašto
// ispadaju.
func razloziIspadanja(sporovi []spor) map[*izvozNiza]string {
	razlog := map[*izvozNiza]string{}
	for _, s := range sporovi {
		if ostaje, ispada := s.potpuniji(); ispada != nil {
			razlog[ispada] = fmt.Sprintf("%s — %s; uzima se %s, jer ima sve što i %s", ispada.Ime, s.opis(ispada), ostaje.Ime, ispada.Ime)
		}
	}
	return razlog
}

// slazeSeSaZatecenim javlja ima li letva već taj niz i jesu li mu sve
// zajedničke vrijednosti iste. Zatečeni niz bez zajedničkog trenutka ne
// potvrđuje ništa.
func (p *Posao) slazeSeSaZatecenim(s *Sadrzaj) (bool, error) {
	imena, err := zateceni(p.Cilj, p.Letva, p.Izvor, s.Vrsta)
	if err != nil {
		return false, nil // mape letve još nema, pa nema ni niza
	}
	imaZajednickih := false
	for _, ime := range imena {
		stari, err := ucitaj(filepath.Join(p.Cilj, ime))
		if err != nil {
			return false, fmt.Errorf("%s: %w", ime, err)
		}
		sukoba, samoStari, nepostojeci := Usporedi(stari, s.Niz)
		if sukoba > 0 {
			return false, nil
		}
		if len(stari) > samoStari+nepostojeci {
			imaZajednickih = true
		}
	}
	return imaZajednickih, nil
}

// razloziZastoja kaže za svaku datoteku niza zašto se ne upisuje.
func razloziZastoja(izvozi []*izvozNiza, sporovi []spor) []string {
	out := make([]string, 0, len(izvozi))
	for _, x := range izvozi {
		var gdje []string
		for _, s := range sporovi {
			if s.a == x || s.b == x {
				gdje = append(gdje, s.opis(x))
			}
		}
		if len(gdje) == 0 {
			out = append(out, fmt.Sprintf("%s — ne upisuje se, jer se drugi izvozi istog niza (%s) razlikuju", x.Ime, x.Vrsta.opis()))
			continue
		}
		out = append(out, fmt.Sprintf("%s — %s. Niz (%s) se ne upisuje; pošalji te datoteke zasebno",
			x.Ime, strings.Join(gdje, ", a "), x.Vrsta.opis()))
	}
	return out
}

// opis je niz kako se zove u poruci: „vodostaj, satni”.
func (v Vrsta) opis() string { return v.Velicina + ", " + v.Gustoca }

// spojiSlozne slaže izvoze koji se ne razlikuju u jedan niz po vremenu. Jedan
// izvoz ostaje kakav je stigao.
func spojiSlozne(izvozi []*izvozNiza) *Sadrzaj {
	if len(izvozi) == 1 {
		return izvozi[0].Sadrzaj
	}
	prvi := izvozi[0]
	out := &Sadrzaj{Vrsta: prvi.Vrsta}
	po := map[time.Time]string{}
	for _, x := range izvozi {
		out.Preskoceno += x.Preskoceno
		for kad, v := range x.po {
			if _, ima := po[kad]; !ima {
				po[kad] = v
			}
		}
	}
	for kad, v := range po {
		out.Niz = append(out.Niz, Vrijednost{Kad: kad, V: v, Dan: prvi.Niz[0].Dan})
	}
	slices.SortFunc(out.Niz, func(a, b Vrijednost) int { return a.Kad.Compare(b.Kad) })
	return out
}
