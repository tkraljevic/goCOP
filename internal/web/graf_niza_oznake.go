package web

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"gocop/internal/models"
)

// sadZaGraf vraća trenutačno vrijeme za oznake na grafu („sada” i podebljani
// današnji dan). Testovi ga mogu zamijeniti radi ponovljivosti.
var sadZaGraf = time.Now

// ZadnjeMjerenje je okomita crta, točka, natpis („sada” ili datum i sat) i
// vrijednost na zadnjem izmjerenom očitanju grafa s prognozom.
type ZadnjeMjerenje struct {
	X, Y           float64
	Natpis         string
	NatpisX        float64
	NatpisAnchor   string
	Vrijednost     string
	VrijednostX    float64
	VrijednostY    float64
	VrijednostSide string // text-anchor: "end" ili "start"
}

var daniTjednaKratko = [...]string{"ned", "pon", "uto", "sri", "čet", "pet", "sub"}

// jeGrafPrognozeVodostaja javlja vrijedi li novi pregledniji oblik grafa:
// graf vodostaja s prognozom. Grafovi arhive, kišomjera i bez prognoze ostaju
// u dosadašnjem obliku (uz okomite crte na datumima).
func jeGrafPrognozeVodostaja(velicina string, prog *PrognozaNiza) bool {
	return velicina == "vodostaj" && prog != nil && len(prog.Tocke) > 0
}

// prilagodiGeometriju povećava gornji rub za natpis iznad zadnjeg mjerenja i
// donji rub kad vodoravna os ima dva retka (dan i dan u tjednu).
func prilagodiGeometriju(g geometrija, c *Chart, velicina string, prog *PrognozaNiza) geometrija {
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		return g
	}
	if g.Uzak {
		g.Vrh = 36
	} else {
		g.Vrh = 34
	}
	if c.To.Sub(c.From) <= 16*24*time.Hour {
		if g.Uzak {
			g.Dno = 60
		} else {
			g.Dno = 52
		}
	}
	c.Vrh, c.Dno = g.Vrh, g.Dno
	return g
}

// postaviVodoravneOznake puni oznake vodoravne osi: za graf s prognozom do 16
// dana svaki dan u 7 h s danom u tjednu, inače dosadašnje prorijeđene oznake.
func postaviVodoravneOznake(c *Chart, g geometrija, velicina string, prog *PrognozaNiza, xOf func(time.Time) float64) {
	plotW := g.W - g.Lijevo - g.Desno
	if jeGrafPrognozeVodostaja(velicina, prog) && c.To.Sub(c.From) <= 16*24*time.Hour {
		c.XTicks = dnevneOznake7h(c.From, c.To, sadZaGraf(), xOf)
	} else {
		oznake := vodoravneOznake(c.From, c.To, xOf)
		c.XTicks = prorijediOznake(oznake, staneOznaka(plotW, g.Font, oznake))
	}
	for i := range c.XTicks {
		c.XTicks[i].Anchor = poravnanjeOznake(c.XTicks[i].Pos, g.Lijevo, g.W-g.Desno)
	}
}

// dnevneOznake7h daje jednu oznaku za svaki dan u 7 h po lokalnom vremenu
// (models.Zagreb), sigurno i preko proljetnog i jesenskog pomaka sata.
func dnevneOznake7h(od, do, sad time.Time, xOf func(time.Time) float64) []ChartTick {
	odZ := od.In(models.Zagreb)
	y, m, d := odZ.Date()
	dy, dm, dd := sad.In(models.Zagreb).Date()
	var out []ChartTick
	for {
		t := time.Date(y, m, d, 7, 0, 0, 0, models.Zagreb)
		if t.After(do) {
			break
		}
		if !t.Before(od) {
			ty, tm, td := t.Date()
			out = append(out, ChartTick{
				Pos:   xOf(t),
				Label: strconv.Itoa(td) + ".",
				Sub:   daniTjednaKratko[t.Weekday()],
				Danas: ty == dy && tm == dm && td == dd,
			})
		}
		d++
	}
	return out
}

// natpisZadnjeg vraća „sada” kad je zadnje mjerenje mlađe od 3 sata, a inače
// datum i sat po našem vremenu (npr. „24. 12. u 6 h”).
func natpisZadnjeg(kad, sad time.Time) string {
	razlika := sad.Sub(kad)
	if razlika < 3*time.Hour && razlika >= -time.Hour {
		return "sada"
	}
	z := kad.In(models.Zagreb)
	return fmt.Sprintf("%d. %d. u %d h", z.Day(), z.Month(), z.Hour())
}

// oznaciZadnjeMjerenje postavlja okomitu crtu, točku, natpis i vrijednost
// zadnjeg izmjerenog očitanja na grafu s prognozom.
func oznaciZadnjeMjerenje(c *Chart, velicina string, dec int, prog *PrognozaNiza) {
	if !jeGrafPrognozeVodostaja(velicina, prog) || len(c.Points) == 0 {
		return
	}
	zad := c.Points[len(c.Points)-1]
	natpis := natpisZadnjeg(zad.At, sadZaGraf())
	anchor := poravnanjeOznake(zad.X, c.Lijevo, c.DesnoX())
	vx, strana := zad.X-8, "end"
	if zad.X-c.Lijevo < 54 {
		vx, strana = zad.X+8, "start"
	}
	vy := math.Max(c.Vrh+16, math.Min(c.DnoY()-6, zad.Y-10))
	c.Zadnje = &ZadnjeMjerenje{
		X: zad.X, Y: zad.Y,
		Natpis: natpis, NatpisX: zad.X, NatpisAnchor: anchor,
		Vrijednost: brojHRf(zad.Vrijednost, dec), VrijednostX: vx, VrijednostY: vy, VrijednostSide: strana,
	}
}

// OsX1 i OsX2 su visine prvog (dan) i drugog retka (dan u tjednu) na donjoj osi.
func (c *Chart) OsX1() float64 {
	if c.Uzak {
		return c.DnoY() + 22
	}
	return c.DnoY() + 18
}

func (c *Chart) OsX2() float64 {
	if c.Uzak {
		return c.DnoY() + 42
	}
	return c.DnoY() + 34
}

// ZadnjeNatpisY je visina natpisa iznad okomite crte zadnjeg mjerenja.
func (c *Chart) ZadnjeNatpisY() float64 { return c.Vrh - 8 }

// OznakaPrognoze je točka na crti prognoze u 7 h i vrijednost iznad raspona.
type OznakaPrognoze struct {
	X, Y       float64
	Vrijednost float64
	Tekst      string
	TekstX     float64
	TekstY     float64
}

// fontOznakePrognoze vraća veličinu slova vrijednosti u 7 h, istu kao u CSS-u.
func fontOznakePrognoze(uzak bool) float64 {
	if uzak {
		return 18
	}
	return 15
}

// sirinaBroja procjenjuje vodoravnu širinu brojčane oznake u SVG jedinicama.
func sirinaBroja(tekst string, font float64) float64 {
	return float64(len([]rune(tekst)))*font*0.62 + 8
}

// preklapajuSeOznake javlja jesu li dvije oznake vodoravno preblizu.
func preklapajuSeOznake(a, b OznakaPrognoze, font float64) bool {
	potrebno := (sirinaBroja(a.Tekst, font)+sirinaBroja(b.Tekst, font))/2 + 4
	return math.Abs(a.TekstX-b.TekstX) < potrebno
}

// sveOznakeStanu javlja mogu li sve oznake stajati bez preklapanja.
func sveOznakeStanu(oz []OznakaPrognoze, font float64) bool {
	for i := 1; i < len(oz); i++ {
		if preklapajuSeOznake(oz[i-1], oz[i], font) {
			return false
		}
	}
	return true
}

// odaberiOznakePrognoze zadržava sve oznake kad stanu; inače ostaju najviša i
// zadnja, a ako su iste ili se preklapaju, samo najviša.
func odaberiOznakePrognoze(sve []OznakaPrognoze, font float64) []OznakaPrognoze {
	if len(sve) <= 1 || sveOznakeStanu(sve, font) {
		return sve
	}
	naj := 0
	for i := 1; i < len(sve); i++ {
		if sve[i].Vrijednost > sve[naj].Vrijednost {
			naj = i
		}
	}
	zad := len(sve) - 1
	if naj == zad || preklapajuSeOznake(sve[naj], sve[zad], font) {
		return []OznakaPrognoze{sve[naj]}
	}
	return []OznakaPrognoze{sve[naj], sve[zad]}
}

// oznaciPrognozu7h traži točke prognoze točno u 7 h po našem vremenu (iza
// zadnjeg mjerenja), zaokružuje ih istom funkcijom kao kartica letve (brojHRf)
// i postavlja natpis iznad raspona, unutar slike i bez preklapanja.
func oznaciPrognozu7h(c *Chart, velicina string, dec int, prog *PrognozaNiza,
	xOf func(time.Time) float64, yOf func(float64) float64) {
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		return
	}
	var granica time.Time
	if len(c.Points) > 0 {
		granica = c.Points[len(c.Points)-1].At
	}
	tocke := append([]TockaPrognoze(nil), prog.Tocke...)
	sort.Slice(tocke, func(i, j int) bool { return tocke[i].Kad.Before(tocke[j].Kad) })

	font := fontOznakePrognoze(c.Uzak)
	odmak := 10.0
	if c.Uzak {
		odmak = 12
	}
	var sve []OznakaPrognoze
	for _, q := range tocke {
		if !granica.IsZero() && !q.Kad.After(granica) {
			continue
		}
		z := q.Kad.In(models.Zagreb)
		if z.Hour() != 7 || z.Minute() != 0 || z.Second() != 0 {
			continue
		}
		tekst := brojHRf(q.Vrijednost, dec)
		pola := sirinaBroja(tekst, font) / 2
		x := xOf(q.Kad)
		tx := math.Max(c.Lijevo+pola, math.Min(float64(c.Width)-4-pola, x))
		vrh := math.Max(q.Vrijednost, q.Gore)
		ty := math.Max(c.Vrh+font, math.Min(c.DnoY()-6, yOf(vrh)-odmak))
		sve = append(sve, OznakaPrognoze{
			X: x, Y: yOf(q.Vrijednost), Vrijednost: q.Vrijednost,
			Tekst: tekst, TekstX: tx, TekstY: ty,
		})
	}
	c.Prognoza7h = odaberiOznakePrognoze(sve, font)
}
