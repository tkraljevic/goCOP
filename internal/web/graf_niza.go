package web

import (
	"fmt"
	"math"
	"slices"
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
	Najvise                 int // na oko koliko se točaka prorijedi dugačak niz
}

var (
	// za stupac na zaslonu: omjer prema stvarnoj širini blizu je jedan naprama
	// jedan, pa oznake ostaju sitne
	sirokiGraf = geometrija{W: 1600, H: 420, Lijevo: 96, Desno: 116, Vrh: 22, Dno: 46, Font: 15, Najvise: 700}
	// za telefon: uži koordinatni sustav i viši graf, jer je i sam zaslon takav.
	// Desni rub je uzak — oznake pragova idu iznad crte, ne uz nju.
	uskiGraf = geometrija{W: 620, H: 460, Lijevo: 76, Desno: 26, Vrh: 20, Dno: 44, Font: 20, Uzak: true, Najvise: 260}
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
	// NeProcitano: izdanje prognoze nije se dalo pročitati, pa se crta samo
	// izmjereno uz ovu kratku poruku ispod grafa.
	NeProcitano string
	// Tude su mađarska i srpska prognoza za istu letvu, za usporedbu, a
	// TudeNeProcitane kratka poruka kad se koja od njih ne da pročitati.
	Tude            []TudaPrognoza
	TudeNeProcitane string
}

// crtajNiz gradi graf iz spojenih vrijednosti. Pragovi se crtaju samo za
// vodostaj i samo kad je letva poznata.
func crtajNiz(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja) *Chart {
	return crtajNizG(sirokiGraf, vals, velicina, station, krivulje, nil, false)
}

// crtajNizUzak je isti graf u obliku za telefon.
func crtajNizUzak(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja) *Chart {
	return crtajNizG(uskiGraf, vals, velicina, station, krivulje, nil, false)
}

// crtajNizSPrognozom je isti graf, s prognozom nastavljenom na zadnje očitanje.
func crtajNizSPrognozom(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza) *Chart {
	return crtajNizG(sirokiGraf, vals, velicina, station, krivulje, prog, false)
}

// crtajNizUzakSPrognozom je isto, u obliku za telefon.
func crtajNizUzakSPrognozom(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza) *Chart {
	return crtajNizG(uskiGraf, vals, velicina, station, krivulje, prog, false)
}

// crtajNizSPrognozomPriblizeno crta graf s prognozom, uz mogućnost skrivanja
// dodanog sljedećeg praga (priblizi == true).
func crtajNizSPrognozomPriblizeno(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza, priblizi bool) *Chart {
	return crtajNizG(sirokiGraf, vals, velicina, station, krivulje, prog, priblizi)
}

// crtajNizUzakSPrognozomPriblizeno je isto, u obliku za telefon.
func crtajNizUzakSPrognozomPriblizeno(vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza, priblizi bool) *Chart {
	return crtajNizG(uskiGraf, vals, velicina, station, krivulje, prog, priblizi)
}

func crtajNizG(g geometrija, vals []models.SpojenaVrijednost, velicina string, station *models.Station,
	krivulje []models.HQKrivulja, prog *PrognozaNiza, priblizi bool) *Chart {
	if len(vals) == 0 {
		return nil
	}
	pts := poredanNiz(vals)
	var neprocitano string
	prog, neprocitano = razdvojiPrognozu(prog, pts[0].Kad)

	dec := decimalaVelicine(velicina)
	jed := models.JedinicaVelicine(velicina)

	c := &Chart{Width: int(g.W), Height: int(g.H),
		Lijevo: g.Lijevo, Desno: g.Desno, Vrh: g.Vrh, Dno: g.Dno, Uzak: g.Uzak}
	var najn, najv float64
	c.From, c.To, najn, najv = rasponGrafa(pts, prog)
	var pragovi []pragNiza
	pragovi, najn, najv, c.MozePribliziti = odaberiPragove(station, velicina, krivulje, pts, prog, priblizi, najn, najv)
	var minY, maxY, korak float64
	minY, maxY, korak = graniceOsiVelicine(najn, najv, velicina, prog)
	c.Min, c.Max = int(math.Floor(minY)), int(math.Ceil(maxY))

	g = prilagodiGeometriju(g, c, velicina, prog)
	left, right, top, bottom := g.Lijevo, g.Desno, g.Vrh, g.Dno
	plotW := g.W - left - right
	plotH := g.H - top - bottom
	_ = right
	span := c.To.Sub(c.From).Seconds()
	yOf := func(v float64) float64 {
		return top + plotH - (v-minY)/(maxY-minY)*plotH
	}
	xOf := func(t time.Time) float64 { return left + t.Sub(c.From).Seconds()/span*plotW }

	tocka := func(p models.SpojenaVrijednost) ChartPoint {
		return ChartPoint{X: xOf(p.Kad), Y: yOf(p.Vrijednost), Level: int(math.Round(p.Vrijednost)), At: p.Kad,
			Vrijednost: p.Vrijednost, Oznaka: oznakaVelicine(velicina, dec, p.Vrijednost, jed)}
	}
	nacrtajDionice(c, prorijediDionice(dioniceNiza(pts), g.Najvise), tocka)

	nacrtajIliNapisiPrognozu(c, prog, neprocitano, xOf, yOf, left+plotW, velicina, dec, jed)
	nacrtajTude(c, prog, xOf, yOf)

	for _, v := range podjeleOsi(minY, maxY, korak) {
		c.YTicks = append(c.YTicks, ChartTick{Pos: yOf(v), Label: oznakaOsi(velicina, v, korak)})
	}
	postaviVodoravneOznake(c, g, velicina, prog, xOf)
	pragY := visinePragova(pragovi, yOf)
	oznaciZadnjeMjerenje(c, velicina, dec, prog, pragY, xOf, yOf)
	oznaciPrognozu7h(c, velicina, prog, pragY, xOf, yOf)
	smjestiPragove(c, pragovi, velicina, prog, xOf, yOf)
	postaviOdabir(c, velicina, prog, pts, xOf, yOf)

	// Točke za pokazivač uz miša. Sam SVG ih ne crta — sedamsto kružića je
	// teška slika i nečitljiva crta — nego ih čita skripta i pokazuje onu nad
	// kojom je miš. Uz datum ide i ura: na satnom nizu sam datum ne kaže koje
	// se od dvadeset četiri očitanja gleda.
	c.Tocke = zapisTocaka(tockeZaPokazivac(c, pts, tocka))

	// Opis za čitač zaslona: što je nacrtano i za koje razdoblje. Bez njega je
	// graf slika bez imena, a slijepom dežurnom ostaje samo tablica.
	c.Opis = "Graf: " + models.NazivVelicine(velicina) + ", " +
		c.From.In(models.Zagreb).Format("2.1.2006.") + " – " + c.To.In(models.Zagreb).Format("2.1.2006.")
	if c.ImaPrognozu {
		c.Opis += ", s prognozom do kraja razdoblja"
	}
	return c
}

// najviseZaOdabir je koliko mjerenja najviše ide na stranicu za odabir sata.
// Satnih 30 dana stane cijelo, i s ručnim očitanjima. Na duljem grafu na isto
// mjesto ionako padne više sati, a stranica bi narasla na megabajte.
const najviseZaOdabir = 1500

// tockeZaPokazivac su mjerenja koja se na grafu mogu pokazati. Uz odabir sata to
// su sva, i ona koja je prorjeđivanje izbacilo s crte, inače bi za njih pisalo da
// nisu izmjerena. Ostali grafovi i predugačak niz uzimaju točke s crte.
func tockeZaPokazivac(c *Chart, pts []models.SpojenaVrijednost, tocka func(models.SpojenaVrijednost) ChartPoint) []ChartPoint {
	if c.Odabir == nil || len(pts) > najviseZaOdabir {
		return c.Points
	}
	out := make([]ChartPoint, len(pts))
	for i, p := range pts {
		out[i] = tocka(p)
	}
	return out
}

// zapisTocaka su izmjerene točke kao JSON.
func zapisTocaka(tocke []ChartPoint) string {
	var sj strings.Builder
	sj.WriteByte('[')
	for i, p := range tocke {
		if i > 0 {
			sj.WriteByte(',')
		}
		zapisiTocku(&sj, p.X, p.Y, p.At, p.Oznaka, false, true)
	}
	sj.WriteByte(']')
	return sj.String()
}

// razdvojiPrognozu izdvaja poruku nepročitanog izdanja iz prognoze prije
// crtanja grafa, kako bi mjerenja ostala bez crte prognoze.
func razdvojiPrognozu(prog *PrognozaNiza, od time.Time) (*PrognozaNiza, string) {
	if prog != nil && prog.NeProcitano != "" {
		return nil, prog.NeProcitano
	}
	return prognozaOd(prog, od), ""
}

// nacrtajIliNapisiPrognozu crta prognozu kad postoji ili ispod grafa mjerenja
// upisuje poruku da se prognoza trenutačno ne da pročitati.
func nacrtajIliNapisiPrognozu(c *Chart, prog *PrognozaNiza, neprocitano string,
	xOf func(time.Time) float64, yOf func(float64) float64, desniRub float64, velicina string, dec int, jed string) {
	if prog != nil {
		nacrtajPrognozu(c, prog, xOf, yOf, desniRub, velicina, dec, jed)
		return
	}
	if neprocitano != "" {
		c.PrognozaNatpis = neprocitano
	}
}

// prognozaOd je prognoza bez točaka prije od, kad graf počinje: crta starog
// izdanja inače bi izašla lijevo iz slike, preko oznaka okomite osi. Bez ijedne
// preostale točke nema prognoze.
func prognozaOd(prog *PrognozaNiza, od time.Time) *PrognozaNiza {
	if prog == nil {
		return nil
	}
	p := *prog
	p.Tocke = slices.DeleteFunc(slices.Clone(prog.Tocke), func(q TockaPrognoze) bool { return q.Kad.Before(od) })
	if len(p.Tocke) == 0 {
		return nil
	}
	p.Tude = tudeOd(prog.Tude, od)
	return &p
}

// rasponGrafa su razdoblje i najniža i najviša vrijednost na grafu. Prognoza
// razvlači i vrijeme i visinu: os mora obuhvatiti i ono što tek dolazi, zajedno
// s pojasom oko njega i tuđim prognozama, inače bi crta izlazila iz slike. Jedno
// očitanje samo nema razdoblja, pa stoji u sredini jednog dana.
func rasponGrafa(pts []models.SpojenaVrijednost, prog *PrognozaNiza) (od, do time.Time, najn, najv float64) {
	od, do = pts[0].Kad, pts[len(pts)-1].Kad
	najn, najv = pts[0].Vrijednost, pts[0].Vrijednost
	for _, p := range pts {
		najn, najv = math.Min(najn, p.Vrijednost), math.Max(najv, p.Vrijednost)
	}
	for _, q := range prog.sveTocke() {
		najn, najv = math.Min(najn, q.Dolje), math.Max(najv, q.Gore)
		if q.Kad.After(do) {
			do = q.Kad
		}
	}
	if !do.After(od) {
		od, do = od.Add(-12*time.Hour), do.Add(12*time.Hour)
	}
	return od, do, najn, najv
}

// nacrtajPrognozu dodaje crtu prognoze, pojas oko nje i sjenu preko
// prognoziranog razdoblja. Pojas se crta ispod crte, da je ne prekriva.
func nacrtajPrognozu(c *Chart, prog *PrognozaNiza, xOf func(time.Time) float64,
	yOf func(float64) float64, desniRub float64, velicina string, dec int, jed string) {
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
		oznaka := oznakaPrognozeVelicine(velicina, dec, q, jed)
		zapisiTocku(&sj, x, y, q.Kad, oznaka, true, c.imaIzmjereno(q.Kad))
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
	c.PrognozaOd = math.Max(c.Lijevo, xOf(pocetak)) // izdanje može biti starije od grafa
	c.PrognozaSir = math.Max(0, desniRub-c.PrognozaOd)
	c.PrognozaTocke = sj.String()
	c.PrognozaIzdano = pocetak.In(models.Zagreb).Format("2.1.2006. u 15:04")
	c.PrognozaNatpis = "Prognoza izdana " + c.PrognozaIzdano +
		". Očekuje se da vrijednost ostane unutar raspona u " +
		strconv.Itoa(prog.Udio) + "\u00a0% slučajeva." + natpisUpitnog(prog.Upitno)
}

// zapisiTocku ispisuje jednu točku za pokazivač: mjesto, datum, vrijednost, ura,
// je li prognozirana i ima li u to vrijeme izmjerenog. Pokazivač koji mjereno i
// računato pokazuje jednako obmanjuje, a dok ima izmjerenog, ono ide prvo.
func zapisiTocku(sj *strings.Builder, x, y float64, kad time.Time, oznaka string, prognoza, izmjereno bool) {
	broj := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	uZagrebu := kad.In(models.Zagreb)
	fmt.Fprintf(sj, `[%.1f,%.1f,%q,%q,%q,%d,%d]`, x, y,
		uZagrebu.Format("2.1.2006."), oznaka, uZagrebu.Format("15:04"), broj(prognoza), broj(izmjereno))
}

// vodoravneOznake bira oznake na vremenskoj osi prema rasponu, po našem vremenu:
// mjeseci za godinu, dani za kraće razdoblje. Tri oznake na cijelu godinu ne
// govore ništa o tome kad se što dogodilo.
func vodoravneOznake(od, do time.Time, xOf func(time.Time) float64) []ChartTick {
	od, do = od.In(models.Zagreb), do.In(models.Zagreb)
	raspon := do.Sub(od)
	switch {
	case raspon > 80*24*time.Hour:
		return mjesecneOznake(od, do, xOf)
	case raspon > 5*24*time.Hour:
		return jednolikeOznake(od, do, raspon/6, "2.1.", xOf)
	}
	return jednolikeOznake(od, do, raspon/5, "2.1. 15h", xOf)
}

// mjesecneOznake stavljaju oznaku na prvi dan svakog mjeseca, a na razdoblju
// duljem od 400 dana svakog trećeg.
func mjesecneOznake(od, do time.Time, xOf func(time.Time) float64) []ChartTick {
	korak := 1
	if do.Sub(od) > 400*24*time.Hour {
		korak = 3
	}
	t := time.Date(od.Year(), od.Month(), 1, 0, 0, 0, 0, od.Location())
	// Dnevna vrijednost iz arhive stoji u ponoć po UTC-u, kod nas u 1 ili 2 h, pa
	// godina od 1. siječnja počinje malo iza ponoći i dalje je siječanj.
	if od.Sub(t) > 2*time.Hour {
		t = t.AddDate(0, 1, 0)
	}
	var out []ChartTick
	for ; !t.After(do); t = t.AddDate(0, korak, 0) {
		out = append(out, ChartTick{Pos: math.Max(xOf(od), xOf(t)), Label: mjesecKratko(t)})
	}
	return out
}

// jednolikeOznake stavljaju oznaku na početak razdoblja i dalje na svaki korak.
func jednolikeOznake(od, do time.Time, korak time.Duration, oblik string, xOf func(time.Time) float64) []ChartTick {
	var out []ChartTick
	for t := od; !t.After(do); t = t.Add(korak) {
		out = append(out, ChartTick{Pos: xOf(t), Label: t.Format(oblik)})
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

// velicinaKota je kota vode na letvi bez kote nule. Vrijednosti su u cm, kao i
// pragovi, a na grafu pišu u metrima.
const velicinaKota = "kota"

// oznakaOsi je broj uz podjelu okomite osi.
func oznakaOsi(velicina string, v, korak float64) string {
	if velicina == velicinaKota {
		return brojHRf(v/100, 2)
	}
	return brojHRf(v, decimalaOsi(korak))
}

// decimalaVelicine je koliko decimala veličina traži da bi značila ono što piše.
func decimalaVelicine(v string) int {
	switch v {
	case "protok":
		return 2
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
	for n := int(math.Ceil(od/korak - 1e-9)); float64(n)*korak <= do+1e-9; n++ {
		podjele = append(podjele, float64(n)*korak)
	}
	return podjele
}

// decimalaOsi bira decimale oznaka na osi prema koraku: veliki korak (>= 1)
// nema decimale, korak od 0,1 do 1 nosi jednu, a manji dvije.
func decimalaOsi(korak float64) int {
	switch {
	case korak >= 1:
		return 0
	case korak >= 0.1:
		return 1
	}
	return 2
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
