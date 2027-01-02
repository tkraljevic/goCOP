package odziv

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Model su provjereni parametri pripremljeni za račun.
type Model struct {
	p       *Parametri
	nizovi  map[string]Niz
	cvorovi map[string]*cvor
	red     []Karika // letve redom kojim se računaju
	treba   []string // nizovi koje račun čita

	tla []tlo
	lag int // koliko sati unatrag ploha čita ulaz
}

type cvor struct {
	Cvor
	plohe []ulazCvora
}

type ulazCvora struct {
	ploha *ploha
	uvjet *UvjetniUlaz // nil kad se ulaz uzima kakav jest
}

func pripremi(p *Parametri) (*Model, error) {
	c, err := p.provjeri()
	if err != nil {
		return nil, fmt.Errorf("parametri modela: %w", err)
	}
	m := &Model{p: p, nizovi: map[string]Niz{}, cvorovi: map[string]*cvor{}, tla: c.tla, lag: c.lag - 1}
	for _, n := range p.Nizovi {
		m.nizovi[n.Ime] = n
	}
	for _, v := range p.Cvorovi {
		m.cvorovi[v.Ime] = noviCvor(v, p.Osnovice)
	}
	if m.red, err = m.poredaj(); err != nil {
		return nil, fmt.Errorf("parametri modela: %w", err)
	}
	m.treba = m.nizoviRacuna()
	return m, nil
}

func noviCvor(v Cvor, osnovice map[string][][]float64) *cvor {
	x := &cvor{Cvor: v, plohe: []ulazCvora{{ploha: novaPloha(v.Glavni, osnovice)}}}
	if v.Dodatni != nil {
		x.plohe = append(x.plohe, ulazCvora{ploha: novaPloha(*v.Dodatni, osnovice)})
	}
	if v.Uvjetni != nil {
		x.plohe = append(x.plohe, ulazCvora{ploha: novaPloha(v.Uvjetni.Ploha, osnovice), uvjet: v.Uvjetni})
	}
	return x
}

// Inacica je ime inačice modela iz datoteke parametara.
func (m *Model) Inacica() string { return m.p.Inacica }

// UcenoDo je zadnji dan podataka u učenju (godina-mjesec-dan).
func (m *Model) UcenoDo() string { return m.p.UcenoDo }

// Doseg je broj sati prognoze.
func (m *Model) Doseg() int { return m.p.DosegSat }

// Proslost je broj sati prije izdanja koje putanja sadrži: koliko ploha čita
// unatrag, i toliko više koliko zadnje mjerenje letve smije biti staro.
func (m *Model) Proslost() int { return m.lag + m.p.RokLetve }

// Letve su letve lanca redom kojim se računaju.
func (m *Model) Letve() []string {
	o := make([]string, len(m.red))
	for i, k := range m.red {
		o[i] = k.Letva
	}
	return o
}

// NizUlaza je ime niza i mjera u kojoj ga račun čita.
type NizUlaza struct{ Ime, Mjera string }

// Nizovi su svi nizovi iz datoteke parametara.
func (m *Model) Nizovi() []NizUlaza {
	o := make([]NizUlaza, len(m.p.Nizovi))
	for i, n := range m.p.Nizovi {
		o[i] = NizUlaza{Ime: n.Ime, Mjera: n.Mjera}
	}
	return o
}

// PovijestOd je sat od kojeg nizovi najkasnije moraju početi da se zna stanje
// tla; netočno kad model tlo ne čita.
func (m *Model) PovijestOd() (sat int, ima bool) {
	for _, t := range m.tla {
		if s := t.od * danSati; !ima || s < sat {
			sat, ima = s, true
		}
	}
	return sat, ima
}

// nizoviRacuna su svi nizovi koje čitaju čvorovi, regresije vrhova i popuna.
func (m *Model) nizoviRacuna() []string {
	treba := map[string]bool{}
	for _, k := range m.red {
		treba[k.Letva] = true
		for _, u := range m.ulaziKarike(k) {
			treba[u] = true
		}
	}
	for _, v := range slices.Concat(m.p.Vrhovi, m.p.RezervniVrhovi) {
		treba[v.Letva] = true
		for _, z := range v.znacajke() {
			for _, c := range z.Clanovi {
				treba[c.Niz] = true
			}
		}
	}
	for _, t := range m.tla {
		treba[t.Niz] = true
	}
	for ime := range maps.Clone(treba) {
		if razina := m.popunaLetve(ime).Razina; razina != "" {
			treba[razina] = true
		}
	}
	return imena(treba)
}

// znacajke su značajke svih dijelova vrha.
func (v Vrh) znacajke() []Znacajka {
	o := slices.Clone(v.Satni.Znacajke)
	if v.Dnevni != nil {
		o = append(o, v.Dnevni.Znacajke...)
	}
	if v.VelikaVoda != nil {
		for _, g := range v.VelikaVoda.Racuni {
			o = append(o, g.Znacajke...)
		}
	}
	return o
}

// ulaziKarike su ulazi glavnog i svih rezervnih čvorova letve.
func (m *Model) ulaziKarike(k Karika) []string {
	var o []string
	for _, ime := range append([]string{k.Cvor}, k.Rezerve...) {
		o = append(o, m.cvorovi[ime].ulazi()...)
	}
	return o
}

// poredaj slaže letve tako da svaka dođe poslije svih koje čita, glavnim ili
// rezervnim čvorom. Red u datoteci nije bitan; krug se javlja kao greška.
func (m *Model) poredaj() ([]Karika, error) {
	ceka, err := m.ovisnosti()
	if err != nil {
		return nil, err
	}
	var red []Karika
	gotovo := map[string]bool{}
	for len(red) < len(m.p.Lanac) {
		prije := len(red)
		for _, k := range m.p.Lanac {
			spremna := !slices.ContainsFunc(ceka[k.Letva], func(u string) bool { return !gotovo[u] })
			if !gotovo[k.Letva] && spremna {
				red, gotovo[k.Letva] = append(red, k), true
			}
		}
		if len(red) == prije {
			return nil, fmt.Errorf("u lancu je krug: %s", strings.Join(preostale(m.p.Lanac, gotovo), ", "))
		}
	}
	return red, nil
}

func preostale(lanac []Karika, gotovo map[string]bool) []string {
	var o []string
	for _, k := range lanac {
		if !gotovo[k.Letva] {
			o = append(o, k.Letva)
		}
	}
	return o
}

// ovisnosti vraća za svaku letvu lanca druge letve lanca koje mora čekati.
func (m *Model) ovisnosti() (map[string][]string, error) {
	uLancu := map[string]bool{}
	for _, k := range m.p.Lanac {
		if uLancu[k.Letva] {
			return nil, fmt.Errorf("letva %s je u lancu dvaput", k.Letva)
		}
		uLancu[k.Letva] = true
	}
	for _, v := range m.p.Vrhovi {
		if uLancu[v.Letva] {
			return nil, fmt.Errorf("letva %s je i vrh i karika lanca", v.Letva)
		}
	}
	o := map[string][]string{}
	for _, k := range m.p.Lanac {
		ceka, err := m.cekaLetve(k, uLancu)
		if err != nil {
			return nil, err
		}
		o[k.Letva] = ceka
	}
	return o, nil
}

func (m *Model) cekaLetve(k Karika, uLancu map[string]bool) ([]string, error) {
	var o []string
	for _, ime := range append([]string{k.Cvor}, k.Rezerve...) {
		ulazi, err := m.ulazi(k.Letva, ime)
		if err != nil {
			return nil, err
		}
		for _, u := range ulazi {
			if uLancu[u] {
				o = append(o, u)
			} else if !m.izvanLanca(u) {
				return nil, fmt.Errorf("čvor %s čita %s, a za nju nema ni vrha ni čvora", ime, u)
			}
		}
	}
	return o, nil
}

// izvanLanca kaže dolazi li putanja ulaza od vrha ili od prognoze kiše.
func (m *Model) izvanLanca(ime string) bool {
	return m.nizovi[ime].Mjera == MjeraKisa || slices.ContainsFunc(m.p.Vrhovi, func(v Vrh) bool { return v.Letva == ime })
}

func (m *Model) ulazi(letva, ime string) ([]string, error) {
	v := m.cvorovi[ime]
	if v == nil {
		return nil, fmt.Errorf("letva %s traži čvor %q koji ne postoji", letva, ime)
	}
	if v.Letva != letva {
		return nil, fmt.Errorf("čvor %s računa letvu %s, a u lancu stoji uz %s", ime, v.Letva, letva)
	}
	return v.ulazi(), nil
}

func (v *cvor) ulazi() []string {
	var o []string
	for _, u := range v.plohe {
		o = append(o, u.ploha.niz)
		if u.uvjet != nil && u.uvjet.Tezina.Niz != "" {
			o = append(o, u.uvjet.Tezina.Niz)
		}
	}
	return o
}
