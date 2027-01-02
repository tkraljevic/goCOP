package web

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

// Mađarska i srpska prognoza na grafu letve: tanke crte iza naše, samo za
// usporedbu. Točke su one iz tablice na Prognozama i stoje samo u satima koje je
// služba izdala; između njih program ništa ne računa.

// TudaPrognoza je prognoza druge službe za istu letvu. Raspona nema, pa su
// granice svake točke jednake vrijednosti.
type TudaPrognoza struct {
	Klasa  string // "hu" ili "rs"
	Naziv  string // "mađarska", "srpska"
	Izdano time.Time
	Tocke  []TockaPrognoze
}

// izvoriGrafa su službe čija prognoza ide na graf letve.
func izvoriGrafa() []tudiIzvor {
	return slices.DeleteFunc(slices.Clone(tudiIzvori), func(t tudiIzvor) bool { return t.naGrafu == "" })
}

// tudeNaGrafu su tuđe prognoze letve uz izdanje i poruka kad se koja ne da
// pročitati. Čita ih isti put kao za tablicu (citajTude).
func (h *PrognozeHandler) tudeNaGrafu(c *CitacPrognoza, izdano time.Time, letva string) ([]TudaPrognoza, string) {
	izvori := izvoriGrafa()
	tude, necitljivi := h.citajTude(c, izdano, izvori)
	var out []TudaPrognoza
	for _, iz := range izvori {
		if t, ima := tudaLetve(iz, tude[iz.izvor][letva]); ima {
			out = append(out, t)
		}
	}
	return out, porukaNeprocitanihTudih(necitljivi)
}

// tudaLetve slaže prognozu jedne službe po vremenu; bez vrijednosti nema je.
func tudaLetve(iz tudiIzvor, poSatu map[int64]TudaVrijednost) (TudaPrognoza, bool) {
	t := TudaPrognoza{Klasa: iz.klasa, Naziv: iz.naGrafu}
	for _, sat := range slices.Sorted(maps.Keys(poSatu)) {
		v := poSatu[sat]
		t.Izdano = satOdEpohe(v.Izdano)
		t.Tocke = append(t.Tocke, TockaPrognoze{Kad: satOdEpohe(sat), Vrijednost: v.Cm, Dolje: v.Cm, Gore: v.Cm})
	}
	return t, len(t.Tocke) > 0
}

// porukaNeprocitanihTudih je rečenica ispod grafa kad se tuđa prognoza ne da
// pročitati; prazna kad su sve pročitane.
func porukaNeprocitanihTudih(necitljivi []tudiIzvor) string {
	switch len(necitljivi) {
	case 0:
		return ""
	case 1:
		return velikoSlovo(necitljivi[0].naGrafu) + " prognoza trenutačno se ne da pročitati."
	}
	return "Mađarska i srpska prognoza trenutačno se ne daju pročitati."
}

// sveTocke su točke naše prognoze i svih tuđih.
func (p *PrognozaNiza) sveTocke() []TockaPrognoze {
	if p == nil {
		return nil
	}
	out := slices.Clone(p.Tocke)
	for _, t := range p.Tude {
		out = append(out, t.Tocke...)
	}
	return out
}

// tudeOd su tuđe prognoze bez točaka prije od, kad graf počinje.
func tudeOd(tude []TudaPrognoza, od time.Time) []TudaPrognoza {
	var out []TudaPrognoza
	for _, t := range tude {
		t.Tocke = slices.DeleteFunc(slices.Clone(t.Tocke), func(q TockaPrognoze) bool { return q.Kad.Before(od) })
		if len(t.Tocke) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// CrtaTude je tuđa prognoza nacrtana na grafu: crta i oznaka na svakom satu koji
// je služba izdala. Mađarska ima kružiće, a srpska rombove, da se razlikuju i
// bez boje.
type CrtaTude struct {
	Klasa, Put string
	Oznake     []OznakaTude
}

// OznakaTude je oznaka jedne vrijednosti: kružić polumjera R ili, kad je Romb
// popunjen, romb.
type OznakaTude struct {
	X, Y, R float64
	Romb    string
}

// tocke su točke crte, za izbjegavanje natpisa.
func (c CrtaTude) tocke() []parXY {
	out := make([]parXY, 0, len(c.Oznake))
	for _, o := range c.Oznake {
		out = append(out, parXY{o.X, o.Y})
	}
	return out
}

// nacrtajTude dodaje crte tuđih prognoza uz našu.
func nacrtajTude(c *Chart, prog *PrognozaNiza, xOf func(time.Time) float64, yOf func(float64) float64) {
	if prog == nil {
		return
	}
	c.TudeNeProcitane = prog.TudeNeProcitane
	r := 4.5
	if c.Uzak {
		r = 5.5
	}
	for _, t := range prog.Tude {
		crta := CrtaTude{Klasa: t.Klasa}
		var put strings.Builder
		for i, q := range t.Tocke {
			o := OznakaTude{X: xOf(q.Kad), Y: yOf(q.Vrijednost), R: r}
			potez := " L"
			if i == 0 {
				potez = "M"
			}
			fmt.Fprintf(&put, "%s%.1f %.1f", potez, o.X, o.Y)
			if t.Klasa == "rs" {
				o.Romb = romb(o.X, o.Y, r*1.3)
			}
			crta.Oznake = append(crta.Oznake, o)
		}
		crta.Put = put.String()
		c.Tude = append(c.Tude, crta)
	}
}

// romb je obris romba sa sredinom u (x, y) i vrhovima na udaljenosti r.
func romb(x, y, r float64) string {
	return fmt.Sprintf("M%.1f %.1f L%.1f %.1f L%.1f %.1f L%.1f %.1f Z", x, y-r, x+r, y, x, y+r, x-r, y)
}

// okviriTudih su plohe koje pokrivaju oznake tuđih prognoza.
func okviriTudih(c *Chart) []okvirSVG {
	var out []okvirSVG
	for _, t := range c.Tude {
		for _, o := range t.Oznake {
			out = append(out, okvirTocke(o.X, o.Y))
		}
	}
	return out
}

// tudeUzTocku su visine oznaka tuđih prognoza u istom satu, dakle ispod ili
// iznad broja uz našu točku.
func tudeUzTocku(c *Chart, o OznakaPrognoze, font float64) []float64 {
	var out []float64
	for _, t := range c.Tude {
		for _, z := range t.Oznake {
			if math.Abs(z.X-o.X) < krugTocke+sirinaBroja(o.Tekst, font)/2 {
				out = append(out, z.Y)
			}
		}
	}
	return out
}

// visineUzTude su visine tik iznad i ispod tuđih oznaka u istom satu, za broj
// kojem oznake zauzmu mjesto uz našu točku.
func visineUzTude(c *Chart, o OznakaPrognoze, font float64) []float64 {
	var out []float64
	for _, y := range tudeUzTocku(c, o, font) {
		out = append(out, y-krugTocke-4, y+krugTocke+4+visinaBroja*font)
	}
	return out
}

// odmakniOdTudih od visina na kojima broj u 7 h smije stajati bira onu koju
// tuđe crte i oznake najmanje pokrivaju, a od jednakih prvu. Broj iza tuđe
// oznake izgleda kao njezin, pa se takvo mjesto uzima tek kad boljeg nema.
func odmakniOdTudih(c *Chart, o OznakaPrognoze, visine []float64, font float64, crte [][]parXY) float64 {
	oznake, tude := okviriTudih(c), tudeUzTocku(c, o, font)
	naj, najKazna := visine[0], math.MaxInt
	for _, y := range visine {
		o.TekstY = y
		kazna := brojSudara(o.mjesto(font).okvir(font), oznake, crte)
		for _, t := range tude {
			if math.Min(o.Y, y) < t && t < math.Max(o.Y, y) {
				kazna += 5
			}
		}
		if kazna < najKazna {
			naj, najKazna = y, kazna
		}
	}
	return naj
}
