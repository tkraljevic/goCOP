package web

import (
	"math"
	"slices"
	"sort"
	"time"

	"gocop/internal/models"
)

const (
	visinaBroja  = 0.75 // visina znamenke prema veličini slova
	odmakOdPraga = 5    // najmanji razmak vrijednosti od crte praga
	odmakUzTocku = 2    // isti razmak za vrijednost u visini točke, gdje je mjesta manje
	odmakTocke   = 9    // razmak vrijednosti od sredine točke kad stoji uz nju
	krugTocke    = 6    // polumjer točke na grafu
	obrubBroja   = 2    // obrub brojki u boji podloge
)

// mjestoBroja je mjesto vrijednosti na slici: od x0 do x1, a y je crta na kojoj
// brojke stoje.
type mjestoBroja struct{ x0, x1, y float64 }

// okvir je ploha koju brojke pokrivaju.
func (m mjestoBroja) okvir(font float64) okvirSVG {
	return okvirSVG{m.x0, m.y - visinaBroja*font, m.x1, m.y}
}

// sIsteStranePraga javlja stoji li cijela vrijednost, uz razmak od crte, s iste
// strane svakog praga kao njezina točka: 288 iznad crte od 300 cm izgleda kao
// pripremno stanje. Vrijednost jednaka pragu pripada iznad crte.
func sIsteStranePraga(tockaY, tekstY, font, razmak float64, pragY []float64) bool {
	return !slices.ContainsFunc(pragY, func(p float64) bool {
		if tockaY <= p {
			return tekstY+razmak > p
		}
		return tekstY-visinaBroja*font-razmak < p
	})
}

// uzTocku su mjesta u visini točke, desno pa lijevo od nje, za vrijednost kojoj
// nema mjesta ni iznad ni ispod. Crta praga tik uz točku vrijednost pomakne
// taman toliko da je ne siječe. Kad je između dva praga manje mjesta nego što su
// brojke visoke, mjesta nema.
func uzTocku(c *Chart, x, y, sirina, font float64, pragY []float64) []mjestoBroja {
	visina := visinaBroja * font
	najvise, najnize := c.Vrh+visina, c.OsX1()-visinaBroja*fontDana(c.Uzak)-2 // do dnevnih oznaka
	for _, p := range pragY {
		if y <= p {
			najnize = math.Min(najnize, p-odmakUzTocku)
		} else {
			najvise = math.Max(najvise, p+odmakUzTocku+visina)
		}
	}
	if najvise > najnize {
		return nil
	}
	ty := math.Max(najvise, math.Min(najnize, y+visina/2))
	var out []mjestoBroja
	for _, x0 := range []float64{x + odmakTocke, x - odmakTocke - sirina} {
		if x0 >= c.Lijevo && x0+sirina <= float64(c.Width)-4 {
			out = append(out, mjestoBroja{x0, x0 + sirina, ty})
		}
	}
	return out
}

// najmanjeSudara bira mjesto koje crte i oznake tuđih prognoza najmanje
// pokrivaju, a od jednakih prvo.
func najmanjeSudara(c *Chart, mjesta []mjestoBroja, font float64, crte [][]parXY) mjestoBroja {
	naj, najSudara := mjesta[0], math.MaxInt
	for _, m := range mjesta {
		if n := brojSudara(okvirSVG{m.x0, m.y - font, m.x1, m.y + 2}, okviriTudih(c), crte); n < najSudara {
			naj, najSudara = m, n
		}
	}
	return naj
}

// polozajZadnjeg je mjesto vrijednosti uz zadnje izmjereno: iznad ili ispod
// točke, lijevo od crte „sada” dok ondje ima mjesta. Kad bi oba bila s krive
// strane praga, stoji u visini točke. Ta se vrijednost nikad ne izostavlja.
func polozajZadnjeg(c *Chart, zad ChartPoint, sirina, font float64, crte [][]parXY, pragY []float64) mjestoBroja {
	x0 := zad.X - 8 - sirina
	if zad.X-c.Lijevo < sirina+12 {
		x0 = zad.X + 8
	}
	var mjesta []mjestoBroja
	for _, y := range []float64{zad.Y - 10, zad.Y + font + 4} {
		y = math.Max(c.Vrh+font, math.Min(c.DnoY()-4, y))
		if sIsteStranePraga(zad.Y, y, font, odmakOdPraga, pragY) {
			mjesta = append(mjesta, mjestoBroja{x0, x0 + sirina, y})
		}
	}
	if len(mjesta) == 0 {
		mjesta = uzTocku(c, zad.X, zad.Y, sirina, font, pragY)
	}
	if len(mjesta) == 0 {
		return mjestoBroja{x0, x0 + sirina, zad.Y + visinaBroja*font/2}
	}
	return najmanjeSudara(c, mjesta, font, crte)
}

// polozajVrijednosti7h vraća visinu vrijednosti uz točku, prvu od mogućih. Kad
// nijedna ne valja, vraća false.
func polozajVrijednosti7h(c *Chart, tockaY, vrhY, dnoY, font float64, pragY []float64) (float64, bool) {
	if visine := visineVrijednosti7h(c, tockaY, vrhY, dnoY, font, pragY); len(visine) > 0 {
		return visine[0], true
	}
	return 0, false
}

// visineVrijednosti7h su visine na kojima vrijednost uz točku smije stajati:
// iznad raspona, a kad bi se ondje našla s druge strane praga, ispod raspona ili
// tik iznad ili ispod točke, pa na dodatnim visinama.
func visineVrijednosti7h(c *Chart, tockaY, vrhY, dnoY, font float64, pragY []float64, dodatne ...float64) []float64 {
	odmak := 10.0
	if c.Uzak {
		odmak = 12
	}
	ispod := odmak + visinaBroja*font
	najvise, najnize := c.Vrh+font, c.DnoY()-6
	iznad := math.Max(najvise, math.Min(najnize, vrhY-odmak))
	var out []float64
	for _, y := range append([]float64{iznad, dnoY + ispod, tockaY - odmak, tockaY + ispod}, dodatne...) {
		if y >= najvise && y <= najnize && sIsteStranePraga(tockaY, y, font, odmakOdPraga, pragY) {
			out = append(out, y)
		}
	}
	return out
}

// jutraPrognoze su točke prognoze točno u 7 h po našem vremenu, iza zadnjeg
// mjerenja, poredane po vremenu.
func jutraPrognoze(c *Chart, prog *PrognozaNiza) []TockaPrognoze {
	var out []TockaPrognoze
	for _, q := range prog.Tocke {
		if n := len(c.Points); n > 0 && !q.Kad.After(c.Points[n-1].At) {
			continue
		}
		if z := q.Kad.In(models.Zagreb); z.Hour() == 7 && z.Minute() == 0 && z.Second() == 0 {
			out = append(out, q)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out
}

// oznaciPrognozu7h uz točke prognoze u 7 h stavlja vrijednost, zaokruženu istom
// funkcijom kao na kartici letve (cmPrognoze), s iste strane praga kao točka, unutar
// slike i bez preklapanja. „sada” ima prednost: vrijednost koja bi se s njim
// preklopila izostaje, a s njom i njezina točka.
func oznaciPrognozu7h(c *Chart, velicina string, prog *PrognozaNiza, pragY []float64,
	xOf func(time.Time) float64, yOf func(float64) float64) {
	if !jeGrafPrognozeVodostaja(velicina, prog) || c.Zadnje == nil {
		return
	}
	font := fontOznakePrognoze(c.Uzak)
	zauzeto, crte := okviriZadnjeg(c), crteGrafa(c, prog, xOf, yOf)
	var sve []OznakaPrognoze
	for _, q := range jutraPrognoze(c, prog) {
		o := OznakaPrognoze{X: xOf(q.Kad), Y: yOf(q.Vrijednost), Vrijednost: q.Vrijednost, Tekst: cmPrognoze(q.Vrijednost)}
		vrh, dno := yOf(math.Max(q.Vrijednost, q.Gore)), yOf(math.Min(q.Vrijednost, q.Dolje))
		y, ima := polozajVrijednosti7h(c, o.Y, vrh, dno, font, pragY)
		pola := sirinaBroja(o.Tekst, font) / 2
		o.TekstX, o.TekstY, o.uz = math.Max(c.Lijevo+pola, math.Min(float64(c.Width)-4-pola, o.X)), y, !ima
		if ima && len(c.Tude) > 0 {
			o.TekstY = odmakniOdTudih(c, o, visineVrijednosti7h(c, o.Y, vrh, dno, font, pragY, visineUzTude(c, o, font)...), font, crte)
		}
		if ima && preklapaIjedan(o.mjesto(font).okvir(font), zauzeto) {
			continue
		}
		sve = append(sve, o)
	}
	sve = smjestiUzTocku(c, sve, font, pragY, zauzeto, crte)
	c.Prognoza7h = odaberiOznakePrognoze(sve, font)
}

// smjestiUzTocku vrijednostima kojima nema mjesta ni iznad ni ispod (uz) traži
// slobodno mjesto lijevo ili desno od točke. Lijevo ne smije preko crte „sada”,
// jer bi se prognoza za sutra čitala kao današnji vodostaj. Vrijednost bez
// slobodnog mjesta izostaje.
func smjestiUzTocku(c *Chart, sve []OznakaPrognoze, font float64, pragY []float64, zauzeto []okvirSVG, crte [][]parXY) []OznakaPrognoze {
	for _, o := range sve {
		zauzeto = append(zauzeto, okvirTocke(o.X, o.Y))
		if !o.uz {
			zauzeto = append(zauzeto, o.mjesto(font).okvir(font))
		}
	}
	var out []OznakaPrognoze
	for _, o := range sve {
		if o.uz {
			slobodna := slices.DeleteFunc(uzTocku(c, o.X, o.Y, sirinaBroja(o.Tekst, font), font, pragY),
				func(m mjestoBroja) bool {
					return m.x0 < c.Zadnje.X+obrubBroja || preklapaIjedan(m.okvir(font), zauzeto)
				})
			if len(slobodna) == 0 {
				continue
			}
			m := najmanjeSudara(c, slobodna, font, crte)
			o.TekstX, o.TekstY = (m.x0+m.x1)/2, m.y
			zauzeto = append(zauzeto, m.okvir(font))
		}
		out = append(out, o)
	}
	return out
}

// mjesto je mjesto vrijednosti, kojoj je TekstX u sredini.
func (o OznakaPrognoze) mjesto(font float64) mjestoBroja {
	pola := sirinaBroja(o.Tekst, font) / 2
	return mjestoBroja{o.TekstX - pola, o.TekstX + pola, o.TekstY}
}

// okvirTocke je ploha koju pokriva točka na grafu.
func okvirTocke(x, y float64) okvirSVG {
	return okvirSVG{x - krugTocke, y - krugTocke, x + krugTocke, y + krugTocke}
}

// okviriZadnjeg su točka i vrijednost zadnjeg izmjerenog, s obrubom brojki.
func okviriZadnjeg(c *Chart) []okvirSVG {
	z := c.Zadnje
	v := z.mjesto(c.Uzak).okvir(fontZadnjeg(c.Uzak))
	return []okvirSVG{okvirTocke(z.X, z.Y), {v.x0 - obrubBroja, v.y0 - obrubBroja, v.x1 + obrubBroja, v.y1 + obrubBroja}}
}

// mjesto je mjesto vrijednosti uz zadnje izmjereno, kojoj je VrijednostX na rubu
// okrenutom točki.
func (z *ZadnjeMjerenje) mjesto(uzak bool) mjestoBroja {
	w := sirinaBroja(z.Vrijednost, fontZadnjeg(uzak))
	if z.VrijednostSide == "start" {
		return mjestoBroja{z.VrijednostX, z.VrijednostX + w, z.VrijednostY}
	}
	return mjestoBroja{z.VrijednostX - w, z.VrijednostX, z.VrijednostY}
}

// fontZadnjeg je veličina slova vrijednosti uz zadnje izmjereno, ista kao u CSS-u.
func fontZadnjeg(uzak bool) float64 {
	if uzak {
		return 19
	}
	return 15
}

// fontDana je veličina slova dana na vodoravnoj osi, ista kao u CSS-u.
func fontDana(uzak bool) float64 {
	if uzak {
		return 17
	}
	return 15
}

func preklapaIjedan(o okvirSVG, zauzeto []okvirSVG) bool {
	return slices.ContainsFunc(zauzeto, func(z okvirSVG) bool { return preklapaOkvir(o, z) })
}
