package prognoza

// Postavke modela snijega po međuslivu. Svako polje je jedan stupac tablice
// „Po međuslivu” na kartici Model snijega. Novo polje dodaje se samo u
// PoljaSliva i kao pokazivač u PostavkeSliva; provjera, usporedba, primjena
// na točku, obrazac i opis idu kroz popis.

import (
	"fmt"
	"math"
)

// PostavkeSliva su postavke jednog međusliva; nil je zajednička vrijednost.
type PostavkeSliva struct {
	Prag      *float64 `json:"prag,omitempty"`
	Topljenje *float64 `json:"topljenje,omitempty"`
	Gradijent *float64 `json:"gradijent,omitempty"`
}

// PoljeSliva je jedno polje postavki međusliva.
type PoljeSliva struct {
	// Kljuc je ime polja u obrascu (Kljuc_<međusliv>).
	Kljuc string
	// Naziv je naslov stupca, Opis riječ u rečenici o postavkama, a Jedinica
	// ide iza broja.
	Naziv, Opis, Jedinica string
	// Granice i korak polja za broj.
	Najmanje, Najvise, Korak float64
	// NulaJePrazno: 0 se ne pamti, jer znači isto što i prazno polje.
	NulaJePrazno bool
	// mjesto je polje u PostavkeSliva, a zajednicka vrijednost kad ga
	// međusliv nema.
	mjesto     func(*PostavkeSliva) **float64
	zajednicka func(PostavkeSnijega) float64
	// primijeni stavlja vrijednost međusliva u postavke točke t.
	primijeni func(p *PostavkeSnijega, v float64, t OborinskaTocka)
}

// PoljaSliva su polja po međuslivu, redom stupaca i redom primjene na točku:
// gradijent pomiče prag međusliva, pa ide iza njega.
var PoljaSliva = []PoljeSliva{
	{Kljuc: "prag", Naziv: "Temperatura topljenja", Opis: "temperatura topljenja", Jedinica: "°C",
		Najmanje: NajnizaTemperatura, Najvise: NajvisaTemperatura, Korak: 0.1,
		mjesto:     func(s *PostavkeSliva) **float64 { return &s.Prag },
		zajednicka: func(p PostavkeSnijega) float64 { return p.Prag },
		primijeni:  func(p *PostavkeSnijega, v float64, _ OborinskaTocka) { p.Prag = v }},
	{Kljuc: "topljenje", Naziv: "Brzina topljenja", Opis: "brzina topljenja", Jedinica: "mm vode po °C na dan",
		Najmanje: NajmanjeTopljenje, Najvise: NajviseTopljenje, Korak: 0.1,
		mjesto:     func(s *PostavkeSliva) **float64 { return &s.Topljenje },
		zajednicka: func(p PostavkeSnijega) float64 { return p.Topljenje },
		primijeni:  func(p *PostavkeSnijega, v float64, _ OborinskaTocka) { p.Topljenje = v }},
	// Gradijent je za koliko °C zrak hladi na 100 m. Temperatura točke
	// vrijedi za visinu same točke, a dio sliva koji ona predstavlja obično je
	// viši; prag se pomakne kao da je temperatura svedena na srednju visinu
	// tog dijela. Točka bez obje visine ide bez pomaka.
	{Kljuc: "gradijent", Naziv: "Gradijent temperature", Opis: "gradijent temperature", Jedinica: "°C na 100 m",
		Najmanje: 0, Najvise: NajveciGradijent, Korak: 0.01, NulaJePrazno: true,
		mjesto:     func(s *PostavkeSliva) **float64 { return &s.Gradijent },
		zajednicka: func(PostavkeSnijega) float64 { return 0 },
		primijeni: func(p *PostavkeSnijega, g float64, t OborinskaTocka) {
			if g > 0 && t.Visina > 0 && t.SrednjaVisina > 0 {
				p.Prag += g / 100 * (t.SrednjaVisina - t.Visina)
			}
		}},
}

// Uzmi je vrijednost polja u postavkama međusliva; false kad je prazno.
func (f PoljeSliva) Uzmi(s PostavkeSliva) (float64, bool) {
	v := *f.mjesto(&s)
	if v == nil {
		return 0, false
	}
	return *v, true
}

// Postavi upisuje vrijednost polja; ne pamti 0 polja kojem je 0 isto što i
// prazno.
func (f PoljeSliva) Postavi(s *PostavkeSliva, v float64) {
	if f.NulaJePrazno && v == 0 {
		*f.mjesto(s) = nil
		return
	}
	*f.mjesto(s) = &v
}

// Zajednicka je vrijednost polja za međusliv koji ga nema.
func (f PoljeSliva) Zajednicka(p PostavkeSnijega) float64 { return f.zajednicka(p) }

// ZaSliv je vrijednost polja s kojom međusliv računa.
func (f PoljeSliva) ZaSliv(p PostavkeSnijega, sliv string) float64 {
	if v, ima := f.Uzmi(p.PoSlivu[sliv]); ima {
		return v
	}
	return f.zajednicka(p)
}

// Prazne kažu da međusliv nema nijedno polje.
func (s PostavkeSliva) Prazne() bool {
	for _, f := range PoljaSliva {
		if _, ima := f.Uzmi(s); ima {
			return false
		}
	}
	return true
}

// provjeriPoSlivu javlja je li svako polje svakog međusliva u granicama.
func provjeriPoSlivu(poSlivu map[string]PostavkeSliva) error {
	for sliv, s := range poSlivu {
		if sliv == "" {
			return fmt.Errorf("postavke po međuslivu moraju imati oznaku međusliva")
		}
		for _, f := range PoljaSliva {
			if err := f.provjeri(s, sliv); err != nil {
				return err
			}
		}
	}
	return nil
}

// provjeri javlja je li polje međusliva sliv u granicama; prazno je uvijek.
func (f PoljeSliva) provjeri(s PostavkeSliva, sliv string) error {
	v, ima := f.Uzmi(s)
	if ima && (math.IsNaN(v) || v < f.Najmanje || v > f.Najvise) {
		return fmt.Errorf("%s za %s mora biti od %s do %s %s", f.Opis, sliv, brojSnijega(f.Najmanje), brojSnijega(f.Najvise), f.Jedinica)
	}
	return nil
}

// jednakoPoSlivu kaže računa li svaki međusliv iz p s istim vrijednostima u
// o; za obje strane treba pozvati dvaput.
func jednakoPoSlivu(p, o PostavkeSnijega) bool {
	for sliv := range p.PoSlivu {
		for _, f := range PoljaSliva {
			if f.ZaSliv(p, sliv) != f.ZaSliv(o, sliv) {
				return false
			}
		}
	}
	return true
}
