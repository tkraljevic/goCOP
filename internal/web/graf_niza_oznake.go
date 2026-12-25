package web

import (
	"fmt"
	"math"
	"net/url"
	"slices"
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

// prilagodiGeometriju prilagođava veličinu i rubove grafa s prognozom: široki
// oblik je 1100 × 400 (rubovi 64 / 24), uski ima lijevi rub 64, gornji rub
// prima natpis zadnjeg mjerenja, a donji rub dva retka dnevnih oznaka. Grafovi
// arhive, kišomjera i bez prognoze ostaju nepromijenjeni.
func prilagodiGeometriju(g geometrija, c *Chart, velicina string, prog *PrognozaNiza) geometrija {
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		return g
	}
	if g.Uzak {
		g.Lijevo, g.Vrh = 64, 36
	} else {
		g.W, g.H, g.Lijevo, g.Desno, g.Vrh = 1100, 400, 64, 24, 34
	}
	if c.To.Sub(c.From) <= 16*24*time.Hour {
		if g.Uzak {
			g.Dno = 60
		} else {
			g.Dno = 52
		}
	}
	c.Width, c.Height = int(g.W), int(g.H)
	c.Lijevo, c.Desno, c.Vrh, c.Dno = g.Lijevo, g.Desno, g.Vrh, g.Dno
	return g
}

// DnevnaOznaka je jedna dnevna oznaka u 7 h na vodoravnoj osi grafa s
// prognozom (prvi redak dan u mjesecu, drugi dan u tjednu). Odvojeno od
// zajedničkog ChartTick da ne mijenja tipove koje koriste drugi crteži.
type DnevnaOznaka struct {
	Pos    float64
	Label  string
	Sub    string
	Danas  bool
	Anchor string
}

// OznakaPraga je crta praga obrane s punim nazivom i smještajem natpisa na
// grafu vodostaja s prognozom. Odvojeno od zajedničkog ChartLine.
type OznakaPraga struct {
	Y      float64
	Label  string
	Class  string
	X      float64
	Dy     string
	Anchor string
}

// postaviVodoravneOznake puni oznake vodoravne osi: za graf s prognozom do 16
// dana svaki dan u 7 h s danom u tjednu (uvijek u sredini ispod svoje crte),
// inače dosadašnje prorijeđene oznake.
func postaviVodoravneOznake(c *Chart, g geometrija, velicina string, prog *PrognozaNiza, xOf func(time.Time) float64) {
	plotW := g.W - g.Lijevo - g.Desno
	if jeGrafPrognozeVodostaja(velicina, prog) && c.To.Sub(c.From) <= 16*24*time.Hour {
		c.DnevneOznake = dnevneOznake7h(c.From, c.To, sadZaGraf(), xOf)
		return
	}
	oznake := vodoravneOznake(c.From, c.To, xOf)
	c.XTicks = prorijediOznake(oznake, staneOznaka(plotW, g.Font, oznake))
	for i := range c.XTicks {
		c.XTicks[i].Anchor = poravnanjeOznake(c.XTicks[i].Pos, g.Lijevo, g.W-g.Desno)
	}
}

// dnevneOznake7h daje jednu oznaku za svaki dan u 7 h po lokalnom vremenu
// (models.Zagreb), sigurno i preko proljetnog i jesenskog pomaka sata.
func dnevneOznake7h(od, do, sad time.Time, xOf func(time.Time) float64) []DnevnaOznaka {
	odZ := od.In(models.Zagreb)
	y, m, d := odZ.Date()
	dy, dm, dd := sad.In(models.Zagreb).Date()
	var out []DnevnaOznaka
	for {
		t := time.Date(y, m, d, 7, 0, 0, 0, models.Zagreb)
		if t.After(do) {
			break
		}
		if !t.Before(od) {
			ty, tm, td := t.Date()
			out = append(out, DnevnaOznaka{
				Pos:    xOf(t),
				Label:  strconv.Itoa(td) + ".",
				Sub:    daniTjednaKratko[t.Weekday()],
				Danas:  ty == dy && tm == dm && td == dd,
				Anchor: "middle",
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
// zadnjeg izmjerenog očitanja na grafu s prognozom, birajući položaj vrijednosti
// (gore ili dolje) koji ne siječe crtu vodostaja.
func oznaciZadnjeMjerenje(c *Chart, velicina string, dec int, prog *PrognozaNiza, pragY []float64,
	xOf func(time.Time) float64, yOf func(float64) float64) {
	if !jeGrafPrognozeVodostaja(velicina, prog) || len(c.Points) == 0 {
		return
	}
	zad := c.Points[len(c.Points)-1]
	natpis := natpisZadnjeg(zad.At, sadZaGraf())
	anchor := poravnanjeOznake(zad.X, c.Lijevo, c.DesnoX())
	vrijednost := brojHRf(zad.Vrijednost, dec)
	font := 15.0
	if c.Uzak {
		font = 19.0
	}
	tocke := tockeCrte(c, prog, xOf, yOf)
	vx, vy, strana := najboljiPolozajZadnjeg(c, zad, vrijednost, font, tocke, pragY)
	c.Zadnje = &ZadnjeMjerenje{
		X: zad.X, Y: zad.Y,
		Natpis: natpis, NatpisX: zad.X, NatpisAnchor: anchor,
		Vrijednost: vrijednost, VrijednostX: vx, VrijednostY: vy, VrijednostSide: strana,
	}
}

func najboljiPolozajZadnjeg(c *Chart, zad ChartPoint, tekst string, font float64, tocke []parXY,
	pragY []float64) (float64, float64, string) {
	w := sirinaBroja(tekst, font)
	vx, strana, x0, x1 := zad.X-8, "end", zad.X-8-w, zad.X-8
	if zad.X-c.Lijevo < w+12 {
		vx, strana, x0, x1 = zad.X+8, "start", zad.X+8, zad.X+8+w
	}
	gore, dolje := zad.Y-10, zad.Y+font+4
	kazna := func(y float64) int {
		ok := okvirSVG{x0, y - font, x1, y + 2}
		n := brojSudara(ok, nil, tocke)
		if ok.y0 < c.Vrh || ok.y1 > c.DnoY() {
			n += 100
		}
		if pragIzmedju(zad.Y, y, font, pragY) {
			n += 50
		}
		return n
	}
	vy := gore
	if kazna(dolje) < kazna(gore) {
		vy = dolje
	}
	vy = math.Max(c.Vrh+font, math.Min(c.DnoY()-4, vy))
	return vx, vy, strana
}

// visinePragova su visine crta pragova na slici
func visinePragova(pragovi []pragNiza, yOf func(float64) float64) []float64 {
	out := make([]float64, 0, len(pragovi))
	for _, p := range pragovi {
		out = append(out, yOf(float64(p.cm)))
	}
	return out
}

// pragIzmedju javlja da je crta nekog praga između točke i njezine vrijednosti,
// preko vrijednosti ili tik uz nju. Takva vrijednost izgleda kao da je s druge strane praga: 288
// iznad crte od 300 cm kao da je pripremno stanje. Vrijednost jednaka pragu
// pripada iznad crte.
func pragIzmedju(tockaY, tekstY, font float64, pragY []float64) bool {
	return slices.ContainsFunc(pragY, func(p float64) bool {
		if tekstY <= tockaY {
			return p < tockaY && p > tekstY-visinaBroja*font-odmakOdPraga
		}
		return p >= tockaY && p < tekstY+odmakOdPraga
	})
}

const (
	visinaBroja  = 0.75 // visina znamenke prema veličini slova
	odmakOdPraga = 5    // najmanji razmak vrijednosti od crte praga
)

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

// OznakaPrognoze je točka na crti prognoze u 7 h i vrijednost uz nju.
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
	return float64(len([]rune(tekst))) * font * 0.6
}

// preklapajuSeOznake javlja jesu li dvije oznake vodoravno preblizu.
func preklapajuSeOznake(a, b OznakaPrognoze, font float64) bool {
	potrebno := (sirinaBroja(a.Tekst, font)+sirinaBroja(b.Tekst, font))/2 + 3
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

// polozajVrijednosti7h vraća visinu vrijednosti uz točku: iznad raspona, a kad bi se
// ondje našla s druge strane praga, ispod raspona ili uz samu točku. Kad nijedno
// mjesto ne valja, ostaje iznad raspona.
func polozajVrijednosti7h(c *Chart, tockaY, vrhY, dnoY, font float64, pragY []float64) float64 {
	odmak := 10.0
	if c.Uzak {
		odmak = 12
	}
	ispod := odmak + visinaBroja*font
	najvise, najnize := c.Vrh+font, c.DnoY()-6
	iznad := math.Max(najvise, math.Min(najnize, vrhY-odmak))
	if !pragIzmedju(tockaY, iznad, font, pragY) {
		return iznad
	}
	for _, y := range []float64{dnoY + ispod, tockaY - odmak, tockaY + ispod} {
		if y >= najvise && y <= najnize && !pragIzmedju(tockaY, y, font, pragY) {
			return y
		}
	}
	return iznad
}

// oznaciPrognozu7h traži točke prognoze točno u 7 h po našem vremenu (iza
// zadnjeg mjerenja), zaokružuje ih istom funkcijom kao kartica letve (brojHRf)
// i postavlja natpis s iste strane praga kao točku, unutar slike i bez preklapanja.
func oznaciPrognozu7h(c *Chart, velicina string, dec int, prog *PrognozaNiza, pragY []float64,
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
		y := yOf(q.Vrijednost)
		ty := polozajVrijednosti7h(c, y, yOf(math.Max(q.Vrijednost, q.Gore)), yOf(math.Min(q.Vrijednost, q.Dolje)), font, pragY)
		sve = append(sve, OznakaPrognoze{
			X: x, Y: y, Vrijednost: q.Vrijednost,
			Tekst: tekst, TekstX: tx, TekstY: ty,
		})
	}
	c.Prognoza7h = odaberiOznakePrognoze(sve, font)
}

// pragNiza je prag obrane pripremljen za crtanje na grafu.
type pragNiza struct {
	cm      int
	label   string
	punoIme string
	class   string
}

type stavkaPraga struct {
	t                 models.Threshold
	kratko, puno, cls string
}

func stavkePragova(st *models.Station) []stavkaPraga {
	return []stavkaPraga{
		{st.Prep, "pripremno", "pripremno stanje", "prep"},
		{st.Regular, "redovna", "redovna obrana", "regular"},
		{st.Emergency, "izvanredna", "izvanredna obrana", "emerg"},
		{st.State, "izvanredno", "izvanredno stanje", "crit"},
	}
}

// najvisaCrta vraća najvišu vrijednost izmjerene ili prognozirane crte (ne
// gornjeg ruba raspona).
func najvisaCrta(pts []models.SpojenaVrijednost, prog *PrognozaNiza) float64 {
	najv := pts[0].Vrijednost
	for _, p := range pts {
		najv = math.Max(najv, p.Vrijednost)
	}
	if prog != nil {
		for _, q := range prog.Tocke {
			najv = math.Max(najv, q.Vrijednost)
		}
	}
	return najv
}

// sljedeciPrag nalazi najniži upotrebljiv prag strogo iznad najviše vrijednosti
// crte. Ako je taj prag već uključen po dosadašnjem pravilu blizine, ne dodaje
// ništa novo (ne preskače na još viši prag).
func sljedeciPrag(st *models.Station, najvCrte float64, ima map[string]bool) (pragNiza, bool) {
	var nadjen pragNiza
	var ok bool
	for _, s := range stavkePragova(st) {
		if !s.t.IsUsable() {
			continue
		}
		v := float64(*s.t.Cm)
		if v > najvCrte && (!ok || *s.t.Cm < nadjen.cm) {
			nadjen = pragNiza{cm: *s.t.Cm, label: s.kratko, punoIme: s.puno, class: s.cls}
			ok = true
		}
	}
	if !ok || ima[nadjen.class] {
		return pragNiza{}, false
	}
	return nadjen, true
}

// odaberiPragove bira pragove koji ulaze na graf. Za graf vodostaja s prognozom
// uvijek dodaje i prvi prag iznad najviše vrijednosti crte, osim kad je uključen
// „Približi”.
func odaberiPragove(st *models.Station, velicina string, krivulje []models.HQKrivulja,
	pts []models.SpojenaVrijednost, prog *PrognozaNiza, priblizi bool,
	najn, najv float64) ([]pragNiza, float64, float64, bool) {
	if st == nil || (velicina != "vodostaj" && velicina != "protok") {
		return nil, najn, najv, false
	}
	var kr *models.HQKrivulja
	if velicina == "protok" {
		kr = krivuljaZa(krivulje, pts[len(pts)/2].Kad)
		if kr == nil {
			return nil, najn, najv, false
		}
	}
	pragovi, ima, najn, najv := bliskiPragovi(st, kr, najn, najv)
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		return pragovi, najn, najv, false
	}
	dodani, ok := sljedeciPrag(st, najvisaCrta(pts, prog), ima)
	if !ok {
		return pragovi, najn, najv, false
	}
	if !priblizi {
		pragovi = append(pragovi, dodani)
		najv = math.Max(najv, float64(dodani.cm))
	}
	return pragovi, najn, najv, true
}

// bliskiPragovi su pragovi koje voda dotiče ili im je blizu (postojeće pravilo).
func bliskiPragovi(st *models.Station, kr *models.HQKrivulja, najn, najv float64) ([]pragNiza, map[string]bool, float64, float64) {
	var out []pragNiza
	ima := map[string]bool{}
	for _, s := range stavkePragova(st) {
		v, ok := vrijednostPraga(s.t, kr)
		if !ok {
			continue
		}
		granica := math.Max(50, (najv-najn)*0.15)
		if v <= najv+granica && v >= najn-granica {
			najn, najv = math.Min(najn, v), math.Max(najv, v)
			out = append(out, pragNiza{cm: int(math.Round(v)), label: s.kratko, punoIme: s.puno, class: s.cls})
			ima[s.cls] = true
		}
	}
	return out, ima, najn, najv
}

func vrijednostPraga(t models.Threshold, kr *models.HQKrivulja) (float64, bool) {
	if !t.IsUsable() {
		return 0, false
	}
	if kr != nil {
		return kr.Protok(*t.Cm)
	}
	return float64(*t.Cm), true
}

// graniceOsi računa donju i gornju granicu okomite osi i korak podjela. Za graf
// vodostaja s prognozom os počinje na okrugloj podjeli ispod najniže vrijednosti
// (i za negativne vodostaje); za ostale grafove ostaje dosadašnji izračun.
func graniceOsi(najn, najv float64, grafPrognoze bool) (int, int, float64) {
	if najv == najn {
		najv += math.Max(1, math.Abs(najv)*0.05)
	}
	if !grafPrognoze {
		pad := (najv - najn) / 10
		minV, maxV := int(math.Floor(najn-pad)), int(math.Ceil(najv+pad))
		return minV, maxV, niceStep(float64(maxV-minV) / 10)
	}
	korak := niceStep((najv - najn) / 6)
	dno := math.Floor((najn-1e-9)/korak) * korak
	pad := math.Max((najv-dno)/10, korak*0.25)
	return int(math.Round(dno)), int(math.Ceil(najv + pad)), korak
}

type okvirSVG struct{ x0, y0, x1, y1 float64 }

func preklapaOkvir(a, b okvirSVG) bool {
	return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1
}

// smjestiPragove gradi crte pragova: za graf vodostaja s prognozom puni
// PragoviGrafa (puni naziv, cm i smještaj bez preklapanja), a za ostale
// grafove ostavlja dosadašnji Chart.Thresholds.
func smjestiPragove(c *Chart, pragovi []pragNiza, velicina string, prog *PrognozaNiza,
	xOf func(time.Time) float64, yOf func(float64) float64) {
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		for _, p := range pragovi {
			c.Thresholds = append(c.Thresholds, ChartLine{Y: yOf(float64(p.cm)), Label: p.label, Class: p.class})
		}
		return
	}
	font := 15.0
	if c.Uzak {
		font = 19.0
	}
	zauzeto := zauzetiOkviri(c, font)
	tocke := tockeCrte(c, prog, xOf, yOf)
	for _, p := range pragovi {
		y := yOf(float64(p.cm))
		natpis := p.punoIme + " " + brojHR(p.cm) + " cm"
		linija, okvir := najboljiPolozajPraga(c, y, natpis, p.class, font, zauzeto, tocke)
		c.PragoviGrafa = append(c.PragoviGrafa, linija)
		zauzeto = append(zauzeto, okvir)
	}
}

func zauzetiOkviri(c *Chart, font float64) []okvirSVG {
	var out []okvirSVG
	if c.Zadnje != nil {
		w := sirinaBroja(c.Zadnje.Vrijednost, font)
		x0, x1 := c.Zadnje.VrijednostX-w, c.Zadnje.VrijednostX
		if c.Zadnje.VrijednostSide == "start" {
			x0, x1 = c.Zadnje.VrijednostX, c.Zadnje.VrijednostX+w
		}
		out = append(out, okvirSVG{x0, c.Zadnje.VrijednostY - font, x1, c.Zadnje.VrijednostY + 4})
	}
	f7 := fontOznakePrognoze(c.Uzak)
	for _, oz := range c.Prognoza7h {
		pola := sirinaBroja(oz.Tekst, f7) / 2
		out = append(out, okvirSVG{oz.TekstX - pola, oz.TekstY - f7, oz.TekstX + pola, oz.TekstY + 4})
	}
	return out
}

type parXY struct{ x, y float64 }

func tockeCrte(c *Chart, prog *PrognozaNiza, xOf func(time.Time) float64, yOf func(float64) float64) []parXY {
	out := make([]parXY, 0, len(c.Points)+len(prog.Tocke))
	for _, p := range c.Points {
		out = append(out, parXY{p.X, p.Y})
	}
	for _, q := range prog.Tocke {
		out = append(out, parXY{xOf(q.Kad), yOf(q.Vrijednost)})
	}
	return out
}

func sijeceOkvir(a, b parXY, ok okvirSVG) bool {
	if a.x > b.x {
		a, b = b, a
	}
	if b.x < ok.x0 || a.x > ok.x1 {
		return false
	}
	y0, y1 := a.y, b.y
	if dx := b.x - a.x; dx > 0 {
		t0 := math.Max(0, (ok.x0-a.x)/dx)
		t1 := math.Min(1, (ok.x1-a.x)/dx)
		y0, y1 = a.y+t0*(b.y-a.y), a.y+t1*(b.y-a.y)
	}
	return math.Min(y0, y1) <= ok.y1+4 && math.Max(y0, y1) >= ok.y0-4
}

func brojSudara(ok okvirSVG, zauzeto []okvirSVG, tocke []parXY) int {
	n := 0
	for _, z := range zauzeto {
		if preklapaOkvir(ok, z) {
			n += 10
		}
	}
	for i := 1; i < len(tocke); i++ {
		if sijeceOkvir(tocke[i-1], tocke[i], ok) {
			n++
		}
	}
	return n
}

func najboljiPolozajPraga(c *Chart, y float64, natpis, klasa string, font float64,
	zauzeto []okvirSVG, tocke []parXY) (OznakaPraga, okvirSVG) {
	w := float64(len([]rune(natpis)))*font*0.5 + 4
	lijevo, desno := c.Lijevo+8, c.DesnoX()-8
	kandidati := []struct {
		x      float64
		dy     string
		anchor string
		ok     okvirSVG
	}{
		{lijevo, "1.15em", "start", okvirSVG{lijevo, y + 2, lijevo + w, y + font + 6}},
		{lijevo, "-6", "start", okvirSVG{lijevo, y - font - 6, lijevo + w, y - 2}},
		{desno, "1.15em", "end", okvirSVG{desno - w, y + 2, desno, y + font + 6}},
		{desno, "-6", "end", okvirSVG{desno - w, y - font - 6, desno, y - 2}},
	}
	naj := kandidati[0]
	najKazna := math.MaxInt
	for _, k := range kandidati {
		kazna := brojSudara(k.ok, zauzeto, tocke)
		if k.ok.y0 < c.Vrh || k.ok.y1 > c.DnoY() {
			kazna += 100
		}
		if kazna < najKazna {
			naj, najKazna = k, kazna
		}
	}
	return OznakaPraga{Y: y, Label: natpis, Class: klasa, X: naj.x, Dy: naj.dy, Anchor: naj.anchor}, naj.ok
}

// postaviAdreseGrafa slaže adrese čipova 7 dana, 30 dana i Približi čuvajući
// ostale parametre iz upita. Poruka o prošlom spremanju ne prenosi se nikad, a
// stranica tablice samo dok je razdoblje isto.
func postaviAdreseGrafa(data *ReadingHistoryData, q url.Values, pogled string, priblizi bool) {
	data.Priblizi = priblizi
	slozi := func(p string, pr bool) string {
		v := url.Values{}
		for k, vals := range q {
			v[k] = append([]string(nil), vals...)
		}
		v.Set("pogled", p)
		v.Del("success")
		v.Del("error")
		if p != pogled {
			v.Del("page")
		}
		if pr {
			v.Set("priblizi", "1")
		} else {
			v.Del("priblizi")
		}
		return "?" + v.Encode()
	}
	data.URLPogled7 = slozi("7", priblizi)
	data.URLPogled30 = slozi("30", priblizi)
	data.URLPriblizi = slozi(pogled, !priblizi)
}
