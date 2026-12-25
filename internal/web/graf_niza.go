package web

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
)

// Graf spojenog niza, za bilo koju veličinu.
//
// buildChart je pisan za vodostaj: crta pojaseve faza obrane i računa u
// centimetrima. Protok, temperatura i nanos nemaju pragove i imaju svoje
// jedinice i decimale, pa im treba graf koji to zna — inače bi prikazivao
// brojku koja ne znači ono što uz nju piše.

// geometrija je oblik crtaće plohe: širina, visina i rubovi za oznake, sve u
// koordinatama SVG-a. Postoje dvije jer jedan graf ne može biti čitljiv i na
// zaslonu i na telefonu — isti crtež stisnut sa 1.200 na 340 slikovnih točaka
// smanji oznake na tri točke, a to nitko ne čita.
type geometrija struct {
	W, H                    float64
	Lijevo, Desno, Vrh, Dno float64
	Font                    float64 // veličina oznaka, ista koju daje CSS
	Uzak                    bool
}

var (
	// za stupac na zaslonu: omjer prema stvarnoj širini blizu je jedan naprama
	// jedan, pa oznake ostaju sitne
	sirokiGraf = geometrija{W: 1600, H: 420, Lijevo: 96, Desno: 116, Vrh: 22, Dno: 46, Font: 15}
	// za telefon: uži koordinatni sustav i viši graf, jer je i sam zaslon takav.
	// Desni rub je uzak — oznake pragova idu iznad crte, ne uz nju.
	uskiGraf = geometrija{W: 620, H: 460, Lijevo: 76, Desno: 26, Vrh: 20, Dno: 44, Font: 20, Uzak: true}
)

// TockaPrognoze je jedna prognozirana vrijednost s granicama unutar kojih se
// očekuje da ostane. Granice, a ne jedna simetrična brojka: kroz krivulju se
// raspon prenosi rubovima, a krivulja je zakrivljena, pa u drugoj veličini
// ispadne nesimetričan.
type TockaPrognoze struct {
	Kad         time.Time
	Vrijednost  float64
	Dolje, Gore float64
}

// PrognozaNiza je prognoza kakva ide na graf. Udio je koliki dio promašaja
// doista stane u raspon — izmjeren puštanjem prognoze unatrag, ne pretpostavljen.
type PrognozaNiza struct {
	Izdano time.Time
	Udio   int
	Tocke  []TockaPrognoze
	// Upitno kaže, bez imena, zašto je prognoza letve u tom izdanju upitna,
	// iz upozorenja izdavača; prazno kad je sve u redu.
	Upitno string
}

// crtajNiz gradi graf iz spojenih vrijednosti. Pragovi se crtaju samo za
// vodostaj i samo kad je letva poznata.
func crtajNiz(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja) *Chart {
	return crtajNizG(sirokiGraf, vals, velicina, station, krivulje, nil)
}

// crtajNizUzak je isti graf u obliku za telefon.
func crtajNizUzak(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja) *Chart {
	return crtajNizG(uskiGraf, vals, velicina, station, krivulje, nil)
}

// crtajNizSPrognozom je isti graf, s prognozom nastavljenom na zadnje očitanje.
func crtajNizSPrognozom(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza) *Chart {
	return crtajNizG(sirokiGraf, vals, velicina, station, krivulje, prog)
}

// crtajNizUzakSPrognozom je isto, u obliku za telefon.
func crtajNizUzakSPrognozom(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza) *Chart {
	return crtajNizG(uskiGraf, vals, velicina, station, krivulje, prog)
}

func crtajNizG(g geometrija, vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza) *Chart {
	if len(vals) < 2 {
		return nil
	}
	pts := make([]models.SpojenaVrijednost, len(vals))
	copy(pts, vals)
	sort.Slice(pts, func(i, j int) bool { return pts[i].Kad.Before(pts[j].Kad) })

	dec := decimalaVelicine(velicina)
	jed := models.JedinicaVelicine(velicina)

	c := &Chart{Width: int(g.W), Height: int(g.H),
		Lijevo: g.Lijevo, Desno: g.Desno, Vrh: g.Vrh, Dno: g.Dno, Uzak: g.Uzak,
		From: pts[0].Kad, To: pts[len(pts)-1].Kad}
	najn, najv := pts[0].Vrijednost, pts[0].Vrijednost
	for _, p := range pts {
		najn = math.Min(najn, p.Vrijednost)
		najv = math.Max(najv, p.Vrijednost)
	}
	// Prognoza razvlači i vrijeme i visinu: os mora obuhvatiti i ono što tek
	// dolazi, zajedno s pojasom oko njega, inače bi crta izlazila iz slike.
	if prog != nil && len(prog.Tocke) > 0 {
		for _, q := range prog.Tocke {
			najn = math.Min(najn, q.Dolje)
			najv = math.Max(najv, q.Gore)
			if q.Kad.After(c.To) {
				c.To = q.Kad
			}
		}
	}
	// pragovi ulaze u raspon samo kad su blizu, da jedan visok prag ne
	// spljošti cijeli graf
	var pragovi []struct {
		cm    int
		label string
		class string
	}
	if station != nil && (velicina == "vodostaj" || velicina == "protok") {
		// Za protok se prag prevodi krivuljom koja vrijedi u prikazanom
		// razdoblju: stupanj obrane je isti, samo iskazan u m³/s. Bez krivulje
		// se ne crta ništa — pogađati prag u protoku bilo bi izmišljanje.
		var kr *models.HQKrivulja
		if velicina == "protok" {
			kr = krivuljaZa(krivulje, pts[len(pts)/2].Kad)
			if kr == nil {
				goto bezPragova
			}
		}
		for _, t := range []struct {
			t     models.Threshold
			l, cl string
		}{
			{station.Prep, "pripremno", "prep"},
			{station.Regular, "redovna", "regular"},
			{station.Emergency, "izvanredna", "emerg"},
			{station.State, "izvanredno", "crit"},
		} {
			if !t.t.IsUsable() {
				continue
			}
			v := float64(*t.t.Cm)
			if kr != nil {
				q, ok := kr.Protok(*t.t.Cm)
				if !ok {
					continue
				}
				v = q
			}
			granica := (najv - najn) * 0.15
			if granica < 50 {
				granica = 50
			}
			if v <= najv+granica && v >= najn-granica {
				najn = math.Min(najn, v)
				najv = math.Max(najv, v)
				pragovi = append(pragovi, struct {
					cm    int
					label string
					class string
				}{int(math.Round(v)), t.l, t.cl})
			}
		}
	}
bezPragova:
	if najv == najn {
		najv += math.Max(1, math.Abs(najv)*0.05)
	}
	pad := (najv - najn) / 10
	c.Min, c.Max = int(math.Floor(najn-pad)), int(math.Ceil(najv+pad))

	g = prilagodiGeometriju(g, c, velicina, prog)
	left, right, top, bottom := g.Lijevo, g.Desno, g.Vrh, g.Dno
	plotW := g.W - left - right
	plotH := g.H - top - bottom
	_ = right
	span := c.To.Sub(c.From).Seconds()
	if span <= 0 {
		span = 1
	}
	yOf := func(v float64) float64 {
		return top + plotH - (v-float64(c.Min))/float64(c.Max-c.Min)*plotH
	}
	xOf := func(t time.Time) float64 { return left + t.Sub(c.From).Seconds()/span*plotW }

	// Rupa u nizu ne smije se povući ravnom crtom: to bi tvrdilo da podatak
	// postoji ondje gdje ga nema. Crta se prekida kad razmak nadmaši višekratnik
	// uobičajenog, pa se prazno razdoblje i vidi kao prazno.
	prag := prazninaPrag(pts)

	var crta, ploha strings.Builder
	novaDionica := true
	var pocetakX float64
	zatvori := func(krajX float64) {
		if !novaDionica {
			fmt.Fprintf(&ploha, " L%.1f %.1f L%.1f %.1f Z", krajX, top+plotH, pocetakX, top+plotH)
		}
	}
	for i, p := range pts {
		t := ChartPoint{X: xOf(p.Kad), Y: yOf(p.Vrijednost), Level: int(math.Round(p.Vrijednost)), At: p.Kad,
			Vrijednost: p.Vrijednost, Oznaka: brojHRf(p.Vrijednost, dec) + " " + jed}
		c.Points = append(c.Points, t)

		rupa := i > 0 && prag > 0 && p.Kad.Sub(pts[i-1].Kad) > prag
		if rupa {
			zatvori(c.Points[i-1].X)
			c.Praznina++
			novaDionica = true
		}
		if novaDionica {
			fmt.Fprintf(&crta, " M%.1f %.1f", t.X, t.Y)
			fmt.Fprintf(&ploha, " M%.1f %.1f", t.X, t.Y)
			pocetakX = t.X
			novaDionica = false
			continue
		}
		fmt.Fprintf(&crta, " L%.1f %.1f", t.X, t.Y)
		fmt.Fprintf(&ploha, " L%.1f %.1f", t.X, t.Y)
	}
	zatvori(c.Points[len(c.Points)-1].X)
	c.Path = strings.TrimSpace(crta.String())
	c.Area = strings.TrimSpace(ploha.String())

	if prog != nil && len(prog.Tocke) > 0 {
		nacrtajPrognozu(c, prog, xOf, yOf, left+plotW, dec, jed)
	}

	// Deset podjela umjesto pet: vodostaj time dobiva korak od 100 cm, koji se
	// i inače čita, umjesto 200.
	korak := niceStep(float64(c.Max-c.Min) / 10)
	for _, v := range podjeleOsi(float64(c.Min), float64(c.Max), korak) {
		c.YTicks = append(c.YTicks, ChartTick{Pos: yOf(v), Label: brojHRf(v, decimalaOsi(korak))})
	}
	for _, p := range pragovi {
		c.Thresholds = append(c.Thresholds, ChartLine{Y: yOf(float64(p.cm)), Label: p.label, Class: p.class})
	}
	postaviVodoravneOznake(c, g, velicina, prog, xOf)
	oznaciZadnjeMjerenje(c, velicina, dec, prog)
	oznaciPrognozu7h(c, velicina, dec, prog, xOf, yOf)

	// Točke za pokazivač uz miša. Sam SVG ih ne crta — sedamsto kružića je
	// teška slika i nečitljiva crta — nego ih čita skripta i pokazuje onu nad
	// kojom je miš. Uz datum ide i ura: na satnom nizu sam datum ne kaže koje
	// se od dvadeset četiri očitanja gleda.
	var sj strings.Builder
	sj.WriteByte('[')
	for i, p := range c.Points {
		if i > 0 {
			sj.WriteByte(',')
		}
		zapisiTocku(&sj, p.X, p.Y, p.At, p.Oznaka, false)
	}
	sj.WriteByte(']')
	c.Tocke = sj.String()

	// Opis za čitač zaslona: što je nacrtano i za koje razdoblje. Bez njega je
	// graf slika bez imena, a slijepom dežurnom ostaje samo tablica.
	c.Opis = "Graf: " + models.NazivVelicine(velicina) + ", " +
		c.From.In(models.Zagreb).Format("2.1.2006.") + " – " + c.To.In(models.Zagreb).Format("2.1.2006.")
	if c.ImaPrognozu {
		c.Opis += ", s prognozom do kraja razdoblja"
	}
	return c
}

// nacrtajPrognozu dodaje crtu prognoze, pojas oko nje i sjenu preko
// prognoziranog razdoblja. Pojas se crta ispod crte, da je ne prekriva.
func nacrtajPrognozu(c *Chart, prog *PrognozaNiza, xOf func(time.Time) float64,
	yOf func(float64) float64, desniRub float64, dec int, jed string) {
	tocke := append([]TockaPrognoze(nil), prog.Tocke...)
	sort.Slice(tocke, func(i, j int) bool { return tocke[i].Kad.Before(tocke[j].Kad) })

	var crta, pojas, sj strings.Builder
	sj.WriteByte('[')
	for i, q := range tocke {
		x, y := xOf(q.Kad), yOf(q.Vrijednost)
		potez := " L"
		if i == 0 {
			potez = "M"
		}
		fmt.Fprintf(&crta, "%s%.1f %.1f", potez, x, y)
		fmt.Fprintf(&pojas, "%s%.1f %.1f", potez, x, yOf(q.Gore))
		if i > 0 {
			sj.WriteByte(',')
		}
		oznaka := brojHRf(q.Vrijednost, dec) + " " + jed
		if q.Gore > q.Dolje {
			oznaka += " (" + rasponHR(q.Dolje, q.Gore, dec) + ")"
		}
		zapisiTocku(&sj, x, y, q.Kad, oznaka, true)
	}
	// Donji rub pojasa ide unatrag, pa se ploha zatvori sama.
	for i := len(tocke) - 1; i >= 0; i-- {
		fmt.Fprintf(&pojas, " L%.1f %.1f", xOf(tocke[i].Kad), yOf(tocke[i].Dolje))
	}
	sj.WriteByte(']')

	pocetak := tocke[0].Kad
	if !prog.Izdano.IsZero() {
		pocetak = prog.Izdano
	}
	c.ImaPrognozu = true
	c.PrognozaUdio = prog.Udio
	c.PrognozaPut = crta.String()
	c.PrognozaPojas = pojas.String() + " Z"
	c.PrognozaOd = xOf(pocetak)
	c.PrognozaSir = math.Max(0, desniRub-c.PrognozaOd)
	c.PrognozaTocke = sj.String()
	c.PrognozaNatpis = "Prognoza izdana " + pocetak.In(models.Zagreb).Format("2.1.2006. u 15:04") +
		". Očekuje se da vrijednost ostane unutar raspona u " +
		strconv.Itoa(prog.Udio) + " % slučajeva." + natpisUpitnog(prog.Upitno)
}

// zapisiTocku ispisuje jednu točku za pokazivač: mjesto, datum, ura, vrijednost
// i je li prognozirana. Zadnje polje skripta treba da prognozu označi drukčije
// — pokazivač koji mjereno i računato pokazuje jednako obmanjuje.
func zapisiTocku(sj *strings.Builder, x, y float64, kad time.Time, oznaka string, prognoza bool) {
	pr := 0
	if prognoza {
		pr = 1
	}
	uZagrebu := kad.In(models.Zagreb)
	fmt.Fprintf(sj, `[%.1f,%.1f,%q,%q,%q,%d]`, x, y,
		uZagrebu.Format("2.1.2006."), oznaka, uZagrebu.Format("15:04"), pr)
}

// vodoravneOznake bira oznake na vremenskoj osi prema rasponu: mjeseci za
// godinu, dani za kraće razdoblje. Tri oznake na cijelu godinu ne govore ništa
// o tome kad se što dogodilo.
func vodoravneOznake(od, do time.Time, xOf func(time.Time) float64) []ChartTick {
	var out []ChartTick
	raspon := do.Sub(od)
	switch {
	case raspon > 80*24*time.Hour:
		// prvi dan svakog mjeseca
		t := time.Date(od.Year(), od.Month(), 1, 0, 0, 0, 0, od.Location())
		if t.Before(od) {
			t = t.AddDate(0, 1, 0)
		}
		korak := 1
		if raspon > 400*24*time.Hour {
			korak = 3
		}
		for i := 0; t.Before(do) || t.Equal(do); t, i = t.AddDate(0, korak, 0), i+1 {
			out = append(out, ChartTick{Pos: xOf(t), Label: mjesecKratko(t)})
		}
	case raspon > 5*24*time.Hour:
		korak := raspon / 6
		for t := od; t.Before(do) || t.Equal(do); t = t.Add(korak) {
			out = append(out, ChartTick{Pos: xOf(t), Label: t.Format("2.1.")})
		}
	default:
		korak := raspon / 5
		for t := od; t.Before(do) || t.Equal(do); t = t.Add(korak) {
			out = append(out, ChartTick{Pos: xOf(t), Label: t.Format("2.1. 15h")})
		}
	}
	return out
}

// staneOznaka računa koliko natpisa stane na vremensku os. Broj ne ovisi
// samo o širini nego i o tome što na osi piše: „ožu“ i „7.9. 05h“ nisu jednako
// široki, pa je na uskom grafu šest mjeseci u redu, a šest datuma sa satom
// prelazi jedan preko drugoga.
func staneOznaka(plotW, font float64, ticks []ChartTick) int {
	najduzi := 3
	for _, t := range ticks {
		if n := len([]rune(t.Label)); n > najduzi {
			najduzi = n
		}
	}
	// prosječno slovo je oko 0,55 veličine fonta, plus trećina razmaka među njima
	sirina := float64(najduzi) * font * 0.55 * 1.35
	if sirina <= 0 {
		return 6
	}
	return int(plotW / sirina)
}

// poravnanjeOznake drži natpis unutar slike: uz rubove se priljubi, inače
// stoji po sredini svoje crtice.
func poravnanjeOznake(pos, od, do float64) string {
	switch {
	case pos-od < 34:
		return "start"
	case do-pos < 34:
		return "end"
	}
	return "middle"
}

// prorijediOznake ostavlja najviše onoliko oznaka koliko ih na osi ima mjesta.
// Uski graf ima prostora za šest, široki za sedamnaest; natisnute jedna na
// drugu ne bi se čitale ni na jednom.
func prorijediOznake(ticks []ChartTick, najvise int) []ChartTick {
	if najvise < 2 || len(ticks) <= najvise {
		return ticks
	}
	korak := (len(ticks) + najvise - 1) / najvise
	out := make([]ChartTick, 0, len(ticks)/korak+1)
	for i := 0; i < len(ticks); i += korak {
		out = append(out, ticks[i])
	}
	return out
}

// mjesecKratko je mjesec u tri slova; siječanj nosi i godinu, jer graf zna
// prijeći granicu godine.
func mjesecKratko(t time.Time) string {
	kratice := []string{"sij", "velj", "ožu", "tra", "svi", "lip", "srp", "kol", "ruj", "lis", "stu", "pro"}
	m := kratice[int(t.Month())-1]
	if t.Month() == time.January {
		return m + " " + t.Format("06")
	}
	return m
}

// krivuljaZa vraća HQ krivulju koja vrijedi u zadanom trenutku. Korito se
// mijenja pa se krivulja povremeno iznova postavlja; prag u protoku ovisi o
// tome koja je tada vrijedila.
func krivuljaZa(krivulje []models.HQKrivulja, kad time.Time) *models.HQKrivulja {
	d := kad.Format("2006-01-02")
	for i := range krivulje {
		k := &krivulje[i]
		if k.VrijediOd <= d && (k.VrijediDo == "" || d <= k.VrijediDo) {
			return k
		}
	}
	return nil
}

// decimalaVelicine je koliko decimala veličina traži da bi značila ono što piše.
func decimalaVelicine(v string) int {
	switch v {
	case "temperatura", "koncentracija", "oborina", "snijeg", "temperatura-zraka":
		return 1
	}
	return 0
}

// podjeleOsi vraća višekratnike koraka od najmanje do najveće vrijednosti osi.
// Broje se cijelim brojem: math.Ceil za broj između -1 i 0 daje negativnu
// nulu, a zbrajanje koraka ostatak, pa bi na osi umjesto 0 pisalo „-0”.
func podjeleOsi(od, do, korak float64) []float64 {
	var podjele []float64
	for n := int(math.Ceil(od / korak)); float64(n)*korak <= do; n++ {
		podjele = append(podjele, float64(n)*korak)
	}
	return podjele
}

// decimalaOsi bira decimale oznaka na osi prema koraku: korak od 0,5 bez
// decimale bio bi niz istih brojeva.
func decimalaOsi(korak float64) int {
	if korak >= 1 {
		return 0
	}
	return 1
}

// prorijediNiz svodi dugačak niz na oko ciljBroj točaka, uzimajući iz svakog
// razdoblja najnižu i najvišu vrijednost. Vrh vala tako ostaje; uzimanje svake
// n-te izgubilo bi ga.
func prorijediNiz(vals []models.SpojenaVrijednost, ciljBroj int) []models.SpojenaVrijednost {
	if ciljBroj < 4 || len(vals) <= ciljBroj {
		return vals
	}
	red := make([]models.SpojenaVrijednost, len(vals))
	copy(red, vals)
	sort.Slice(red, func(i, j int) bool { return red[i].Kad.Before(red[j].Kad) })

	kosara := len(red) * 2 / ciljBroj
	if kosara < 2 {
		return red
	}
	out := make([]models.SpojenaVrijednost, 0, ciljBroj+2)
	for i := 0; i < len(red); i += kosara {
		kraj := i + kosara
		if kraj > len(red) {
			kraj = len(red)
		}
		naj, nis := i, i
		for j := i; j < kraj; j++ {
			if red[j].Vrijednost > red[naj].Vrijednost {
				naj = j
			}
			if red[j].Vrijednost < red[nis].Vrijednost {
				nis = j
			}
		}
		if naj == nis {
			out = append(out, red[naj])
			continue
		}
		a, b := naj, nis
		if nis < naj {
			a, b = nis, naj
		}
		out = append(out, red[a], red[b])
	}
	return out
}

// istakni označava na grafu razdoblje koje je upravo prikazano u tablici.
// Graf se ne prerazapinje: ostaje cijelo razdoblje, a istaknuti dio pokazuje
// gdje se u njemu nalazi ono što se čita.
func istakni(c *Chart, od, do time.Time) {
	if c == nil || od.IsZero() || do.IsZero() || !do.After(od) {
		return
	}
	left := c.Lijevo
	plotW := c.DesnoX() - left
	span := c.To.Sub(c.From).Seconds()
	if span <= 0 {
		return
	}
	x := func(t time.Time) float64 {
		u := t.Sub(c.From).Seconds() / span
		if u < 0 {
			u = 0
		}
		if u > 1 {
			u = 1
		}
		return left + u*plotW
	}
	x0, x1 := x(od), x(do)
	if x1-x0 < 2 {
		x1 = x0 + 2 // razdoblje kraće od dva piksela ipak mora biti vidljivo
	}
	c.IstakniOd, c.IstakniSir = x0, x1-x0
	c.Istaknuto = true
}

// prazninaPrag je razmak nakon kojega se crta prekida. Uzima se iz samog niza:
// srednji razmak pomnožen s pet. Niz koji je gust svaki sat prekida se nakon
// nekoliko sati, a dnevni tek nakon tjedan dana — pa isto pravilo radi i na
// satnom nizu i na godišnjem, bez ijedne unaprijed upisane brojke.
//
// Vraća nulu kad niz nema dovoljno točaka da se razmak uopće procijeni.
func prazninaPrag(pts []models.SpojenaVrijednost) time.Duration {
	if len(pts) < 4 {
		return 0
	}
	razmaci := make([]time.Duration, 0, len(pts)-1)
	for i := 1; i < len(pts); i++ {
		if d := pts[i].Kad.Sub(pts[i-1].Kad); d > 0 {
			razmaci = append(razmaci, d)
		}
	}
	if len(razmaci) < 3 {
		return 0
	}
	sort.Slice(razmaci, func(i, j int) bool { return razmaci[i] < razmaci[j] })
	srednji := razmaci[len(razmaci)/2]
	if srednji <= 0 {
		return 0
	}
	return srednji * 5
}

// Rubne koordinate grafa. Predložak ih traži na više mjesta — mreža, oznake,
// pokazivač — a razlikuju se između širokog i uskog grafa, pa ih računa graf
// sam umjesto da se u HTML-u ponavljaju brojke.
func (c *Chart) LijevoX() float64 { return c.Lijevo }
func (c *Chart) DesnoX() float64  { return float64(c.Width) - c.Desno }
func (c *Chart) OsY() float64     { return c.Lijevo - 8 } // oznake okomite osi, poravnate desno
func (c *Chart) DnoY() float64    { return float64(c.Height) - c.Dno }
func (c *Chart) OsX() float64     { return float64(c.Height) - 14 } // oznake vodoravne osi
func (c *Chart) VisinaPlohe() float64 {
	return float64(c.Height) - c.Vrh - c.Dno
}

// PragX i PragDy postavljaju natpis praga. Na širokom grafu stoji desno od
// crte, u rubu koji je za to i ostavljen; na uskom tog ruba nema, pa natpis
// ide iznad crte, uz lijevi rub.
func (c *Chart) PragX() float64 {
	if c.Uzak {
		return c.Lijevo + 6
	}
	return float64(c.Width) - c.Desno + 6
}

func (c *Chart) PragDy() string {
	if c.Uzak {
		return "-5"
	}
	return "0.35em"
}
