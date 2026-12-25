package web

import (
	"fmt"
	"math"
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
