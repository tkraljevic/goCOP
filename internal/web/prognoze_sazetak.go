package web

import (
	"context"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/xlsxw"
)

// Sažetak je prvi list izvoza: prognoza ukratko za one kojima je puni
// Excel previše — nekoliko rečenica, tablica naših postaja (sada, sutra, za
// 3 i 6 dana, kretanje, stanje obrane, napomena), usporedba s mađarskom
// prognozom i kiša po slivovima. Rečenice se slažu iz brojki, bez
// stručnih izraza.

// sazetakSkupine su postaje sažetka, po rijekama, redom niz tok.
var sazetakSkupine = []struct {
	Voda  string
	Letve []string
}{
	{"Dunav", []string{"batina", "aljmas", "vukovar", "ilok"}},
	{"Drava", []string{"botovo", "terezino-polje", "donji-miholjac", "belisce", "osijek"}},
	{"Mura", []string{"mursko-sredisce", "gorican"}},
	// Na pritokama se letve bez naše prognoze (vrh lanca, mjerni uređaj u
	// kvaru) preskaču, vidi pritoka.
	{"Vuka", []string{"borovik", "bracevci", "beketinci", "vuka", "hrastin", "tordinci"}},
	{"Karašica", []string{"kapelna", "miholjacki-porec", "belisce-karasica"}},
	{"Vučica", []string{"benicanci-prkos", "marjancaci", "jelengrad"}},
}

// pritoka: u sažetku stoje samo letve s našom prognozom; na Dunavu, Dravi
// i Muri stalne postaje stoje uvijek.
func pritoka(voda string) bool { return voda != "Dunav" && voda != "Drava" && voda != "Mura" }

// protokPrema su postaje kojima se u sažetku protok uzima sa susjedne, kad
// svoje krivulje ili niza nemaju (zapis „vukovar": „ilok" — između njih nema
// većeg pritoka). Zasad prazno: Vukovar je 1. 10. 2026. iz HIS-2000 dobio
// protoke 2001.–2025. i krivulju od −100 cm, pa ima svoj protok.
var protokPrema = map[string]string{}

// satnaSazetka je bliži termin prognoze (+6 h, +12 h) koji kartica prikazuje.
type satnaSazetka struct {
	Naslov string // „+6 h”, „+12 h”
	Cm     *float64
}

// postajaSazetka je jedna postaja s brojkama koje sažetak treba
type postajaSazetka struct {
	Kod, Ime    string
	Sada, SadaQ *float64
	// Polaziste je vodostaj od kojeg je prognoza krenula kad ga nijedno
	// očitanje iz sata izdanja ne potvrđuje (LetvaPrognoze.SadaPolazisteV);
	// inače nil.
	Polaziste  *float64
	Satni      []satnaSazetka // bliži termini (+6 h, +12 h) s kartice
	Dani       []*float64     // 1.–6. dan u 07 h
	DaniQ      []*float64     // protok za iste termine, gdje letva ima krivulju
	Naslovi    []string       // „pet 2.10."
	HU         []*float64     // mađarska prognoza za iste termine
	Min, Max   *Krajnost
	QPrema     string // ime postaje čiji se protok uzima, kad nije vlastiti
	Postaja    models.Station
	ImaPostaju bool
	Upozorenje string // zašto je prognoza postaje u ovom izdanju upitna
	// BezMjerenja je razlog kad u Sada nije mjerenje, nego broj od kojeg
	// prognoza polazi (LetvaPrognoze.SadaRazlogDugi): od njega se ne računa
	// kretanje, a Napomena kaže zašto.
	BezMjerenja string
	// PolaziOdKvara je razlog kad je u Sada mjerenje, a prognoza je krenula
	// od očitanja uređaja u kvaru: ni od Sada se tada ne računa kretanje.
	PolaziOdKvara string
	// UredjajNeSlaze je rečenica kad je u Sada ručno očitanje, a mjerni
	// uređaj se s njim ne slaže (LetvaPrognoze.SadaUredjaj).
	UredjajNeSlaze string
	// StanjeUredjaja kaže kakvo je mjerenje u Sada i zašto prognoza mjerni
	// uređaj ne uzima, npr. „ručno očitanje u 07:20, mjerni uređaj je u
	// kvaru od 20. 12. u 0 h”.
	StanjeUredjaja string
}

// napomenaBezMjerenja je „nije izmjereno: razlog” za stupac Napomena kad u
// Sada nije mjerenje (bezMjerenjaRecenica), a kad prognoza polazi od
// očitanja uređaja u kvaru, to s razlogom. Kad se zbog drugog polaznog
// broja ne zna raste li voda ili pada (smjerSporan), piše oba broja. Uz ručno očitanje s kojim se
// mjerni uređaj ne slaže dodaje i to.
func (p postajaSazetka) napomenaBezMjerenja() []string {
	var out []string
	switch {
	case p.BezMjerenja != "":
		out = append(out, bezMjerenjaRecenica(p.BezMjerenja))
	case p.PolaziOdKvara != "":
		out = append(out, "prognoza polazi od očitanja mjernog uređaja, a ne od mjerenja: "+p.PolaziOdKvara)
	case p.smjerSporan():
		out = append(out, fmt.Sprintf("prognoza polazi od %s cm, a izmjereno je %s cm", cmS(*p.Polaziste), cmS(*p.Sada)))
	}
	if p.UredjajNeSlaze != "" {
		out = append(out, p.UredjajNeSlaze)
	}
	return append(out, neprazno(p.StanjeUredjaja)...)
}

// kraj vraća zadnji dan s vrijednošću i njegov indeks
func (p postajaSazetka) kraj() (float64, int, bool) {
	for i := len(p.Dani) - 1; i >= 0; i-- {
		if p.Dani[i] != nil {
			return *p.Dani[i], i, true
		}
	}
	return 0, 0, false
}

// kretanje je stupac Sažetka: koliko voda do zadnjeg dana prognoze raste ili
// pada od sadašnjeg mjerenja; „—” kad prognoze ili mjerenja nema.
func (p postajaSazetka) kretanje() string {
	d, ok := p.promjena()
	if !ok {
		return "—"
	}
	switch smjerPromjene(d) {
	case 1:
		return "↑ raste " + cmS(d) + " cm"
	case -1:
		return "↓ pada " + cmS(-d) + " cm"
	}
	return "→ stagnacija"
}

// smjerPromjene je 1 kad voda raste, −1 kad pada, a 0 kad se do zadnjeg dana
// promijeni manje od 3 cm.
func smjerPromjene(d float64) int {
	switch {
	case d >= 3:
		return 1
	case d <= -3:
		return -1
	}
	return 0
}

// smjerSporan javlja da voda od Sada do zadnjeg dana ide u drugom smjeru nego
// od broja od kojeg je prognoza krenula (Polaziste). Tada se ne zna raste li
// ili pada: od Sada bi pisalo ono što prognoza ne kaže, a od Polaziste ono
// što se ne slaže s brojevima u tablici.
func (p postajaSazetka) smjerSporan() bool {
	k, _, ok := p.kraj()
	return ok && p.Sada != nil && p.Polaziste != nil && smjerPromjene(k-*p.Sada) != smjerPromjene(k-*p.Polaziste)
}

// promjena je koliko se voda do zadnjeg dana prognoze promijeni od Sada, da
// se slaže s brojevima u tablici; ne kad prognoze ili mjerenja nema
// (BezMjerenja), kad prognoza polazi od kvara (PolaziOdKvara) ni kad smjer
// nije siguran (smjerSporan).
func (p postajaSazetka) promjena() (float64, bool) {
	k, _, ok := p.kraj()
	if !ok || p.Sada == nil || p.BezMjerenja != "" || p.PolaziOdKvara != "" || p.smjerSporan() {
		return 0, false
	}
	return k - *p.Sada, true
}

// terminiKrajnosti slaže sve prognozirane vodostaje postaje (+6 h, +12 h i
// dane u 07 h) s oznakom termina istim oblikom kao na kartici i u sažetku.
func (p postajaSazetka) terminiKrajnosti() []satnaSazetka {
	out := make([]satnaSazetka, 0, len(p.Satni)+len(p.Dani))
	out = append(out, p.Satni...)
	for i, v := range p.Dani {
		naslov := ""
		if i < len(p.Naslovi) {
			naslov = danS(p.Naslovi[i])
		}
		out = append(out, satnaSazetka{Naslov: naslov, Cm: v})
	}
	return out
}

// najniziNajvisi vraća najnižu i najvišu prognoziranu vrijednost iz bližih
// termina (+6 h, +12 h) i dana u 7 h te oznaku termina („+6 h”, „2. 10.”).
func (p postajaSazetka) najniziNajvisi() (mn, mx float64, kadMn, kadMx string, ok bool) {
	for _, t := range p.terminiKrajnosti() {
		if t.Cm == nil {
			continue
		}
		if !ok || *t.Cm < mn {
			mn, kadMn = *t.Cm, t.Naslov
		}
		if !ok || *t.Cm > mx {
			mx, kadMx = *t.Cm, t.Naslov
		}
		ok = true
	}
	return
}

func (p postajaSazetka) dan(i int) *float64 {
	if i < len(p.Dani) {
		return p.Dani[i]
	}
	return nil
}

func (p postajaSazetka) danQ(i int) *float64 {
	if i < len(p.DaniQ) {
		return p.DaniQ[i]
	}
	return nil
}

// qS piše protok po zajedničkom pravilu protoka (brojProtoka)
func qS(v float64) string { return brojProtoka(v) }

// postajeSazetka skuplja postaje sažetka iz podataka izvoza
func postajeSazetka(data PrognozePageData) map[string][]postajaSazetka {
	po := map[string]LetvaPrognoze{}
	for _, t := range data.Tablice {
		for _, x := range t.Letve {
			po[x.Kod] = x
		}
	}
	for _, x := range data.Letve {
		if _, ima := po[x.Kod]; !ima {
			po[x.Kod] = x
		}
	}
	out := map[string][]postajaSazetka{}
	for _, g := range sazetakSkupine {
		for _, kod := range g.Letve {
			x, ima := po[kod]
			if !ima || pritoka(g.Voda) && !nasaPrognoza(x) {
				continue
			}
			p := postajaIzLetve(x)
			p.Postaja, p.ImaPostaju = data.postajeM[kod]
			out[g.Voda] = append(out[g.Voda], p)
		}
	}
	protokSaSusjednih(out, po, protokPrema)
	return out
}

// protokSaSusjednih postajama bez svoje krivulje stavlja protok susjedne
// postaje (prema: kod postaje → kod susjeda), s njezinim imenom.
func protokSaSusjednih(out map[string][]postajaSazetka, po map[string]LetvaPrognoze, prema map[string]string) {
	for v, postaje := range out {
		for i := range postaje {
			x, ima := po[prema[postaje[i].Kod]]
			if !ima {
				continue
			}
			ime, _ := imeIDrzava(x.Naziv)
			p := &out[v][i]
			p.QPrema, p.SadaQ, p.DaniQ = ime, x.SadaQV, nil
			for _, d := range x.Dani {
				p.DaniQ = append(p.DaniQ, d.QV)
			}
		}
	}
}

// postajaIzLetve prepisuje letvu izdanja u postaju sažetka: sada, bliže
// termine (+6 h, +12 h), dane s protokom i mađarsku prognozu za iste termine.
func postajaIzLetve(x LetvaPrognoze) postajaSazetka {
	ime, _ := imeIDrzava(x.Naziv)
	p := postajaSazetka{Kod: x.Kod, Ime: ime, Sada: x.SadaCmV, SadaQ: x.SadaQV, Polaziste: x.SadaPolazisteV,
		Min: x.KrajMin, Max: x.KrajMax, Upozorenje: x.Upozorenje, BezMjerenja: x.SadaRazlogDugi,
		PolaziOdKvara: x.SadaPolaziOdKvara, UredjajNeSlaze: x.SadaUredjaj}
	if x.SadaStanjeUredjaja != "" {
		p.StanjeUredjaja = strings.Join(neprazno(x.SadaIzmjereno, x.SadaStanjeUredjaja), ", ")
	}
	for _, v := range x.Vrijednosti {
		if v.CmV != nil {
			p.Satni = append(p.Satni, satnaSazetka{Naslov: fmt.Sprintf("+%d h", v.DosegH), Cm: v.CmV})
		}
	}
	for _, d := range x.Dani {
		p.Dani = append(p.Dani, d.CmV)
		p.DaniQ = append(p.DaniQ, d.QV)
		p.Naslovi = append(p.Naslovi, d.Naslov)
		p.HU = append(p.HU, tudaVrijednost(d, "HU"))
	}
	return p
}

// tudaVrijednost je tuđa prognoza dana s tom oznakom (HU, RS), ili nil.
// Preračunata s obližnje letve nije prognoza za tu letvu, pa se ne uspoređuje.
func tudaVrijednost(d CelijaDana, oznaka string) *float64 {
	var out *float64
	for _, t := range d.Tude {
		if t.Oznaka == oznaka && t.Za == "" {
			v := t.CmV
			out = &v
		}
	}
	return out
}

// stanjeObrane vraća naziv najvišeg praga koji zaokruženi vodostaj doseže
func stanjeObrane(st models.Station, v float64) (string, bool) {
	cm := math.Round(v)
	for _, p := range []struct {
		naziv string
		prag  models.Threshold
	}{
		{"izvanredno stanje", st.State},
		{"izvanredna obrana", st.Emergency},
		{"redovna obrana", st.Regular},
		{"pripremno stanje", st.Prep},
	} {
		if p.prag.IsUsable() && cm >= float64(*p.prag.Cm) {
			return p.naziv, true
		}
	}
	return "ispod pragova obrane", false
}

// cmS piše vodostaj kao cijeli broj s predznakom minus po hrvatski
func cmS(v float64) string {
	return strings.Replace(fmt.Sprintf("%d", int(math.Round(v))), "-", "−", 1)
}

// danS skraćuje „pet 13. 11." (i stari oblik „pet 2.10.") na „13. 11."
func danS(naslov string) string {
	f := strings.Fields(naslov)
	if len(f) == 0 {
		return naslov
	}
	// dan u tjednu ispred datuma se ispušta
	if r := f[0][0]; len(f) > 1 && (r < '0' || r > '9') {
		f = f[1:]
	}
	d := strings.Split(strings.TrimSuffix(strings.Join(f, ""), "."), ".")
	if len(d) == 2 {
		return d[0] + ". " + d[1] + "."
	}
	return strings.Join(f, " ")
}

// recenicaRijeke opisuje rijeku u jednoj do dvije rečenice
func recenicaRijeke(voda string, postaje []postajaSazetka) string {
	var zbroj float64
	n := 0
	var najveca *postajaSazetka
	var najvecaPromjena float64
	for i := range postaje {
		p := &postaje[i]
		pr, ok := p.promjena()
		if !ok {
			continue
		}
		zbroj += pr
		n++
		if najveca == nil || math.Abs(pr) > math.Abs(najvecaPromjena) {
			najveca, najvecaPromjena = p, pr
		}
	}
	if n == 0 {
		return ""
	}
	srednja := zbroj / float64(n)
	var b strings.Builder
	switch {
	case srednja <= -5:
		b.WriteString(voda + " pada")
	case srednja >= 5:
		b.WriteString(voda + " raste")
	default:
		if voda == "Dunav" {
			b.WriteString(voda + " je stabilan")
		} else {
			b.WriteString(voda + " je stabilna")
		}
	}
	if najveca != nil && math.Abs(najvecaPromjena) >= 5 {
		k, ik, _ := najveca.kraj()
		fmt.Fprintf(&b, ": %s s %s na %s cm do %s", najveca.Ime, cmS(*najveca.Sada), cmS(k), danS(najveca.Naslovi[ik]))
		if q := najveca.danQ(ik); q != nil && najveca.SadaQ != nil {
			if najveca.QPrema != "" {
				fmt.Fprintf(&b, " (protok prema %s s %s na %s m³/s)", genitivPostaje(najveca.QPrema), qS(*najveca.SadaQ), qS(*q))
			} else {
				fmt.Fprintf(&b, " (protok s %s na %s m³/s)", qS(*najveca.SadaQ), qS(*q))
			}
		}
	}
	if !strings.HasSuffix(b.String(), ".") {
		b.WriteString(".")
	}
	// rekordi i pragovi
	var novo, prag []string
	for _, p := range postaje {
		mn, mx, kadMn, kadMx, ok := p.najniziNajvisi()
		if !ok {
			continue
		}
		if p.Min != nil && math.Round(mn) < math.Round(p.Min.Cm) {
			novo = append(novo, fmt.Sprintf("%s (%s cm %s, dosad najniže %s cm%s)", p.Ime, cmS(mn), kadMn, cmS(p.Min.Cm), godinaS(p.Min)))
		}
		if p.Max != nil && math.Round(mx) > math.Round(p.Max.Cm) {
			novo = append(novo, fmt.Sprintf("%s (%s cm %s, dosad najviše %s cm%s)", p.Ime, cmS(mx), kadMx, cmS(p.Max.Cm), godinaS(p.Max)))
		}
		if p.ImaPostaju {
			if s, ima := stanjeObrane(p.Postaja, mx); ima {
				prag = append(prag, fmt.Sprintf("%s %s (%s cm %s)", p.Ime, s, cmS(mx), kadMx))
			}
		}
	}
	if len(novo) > 0 {
		b.WriteString(" Mogući novi zabilježeni vodostaj: " + strings.Join(novo, "; ") + ".")
	}
	if len(prag) > 0 {
		b.WriteString(" Pragovi obrane: " + strings.Join(prag, "; ") + ".")
	}
	return b.String()
}

func godinaS(k *Krajnost) string {
	if k == nil || k.Godina == 0 {
		return ""
	}
	return fmt.Sprintf(", %d.", k.Godina)
}

// usporedbaSMadjarima broji uspoređene dane jedne postaje i vraća najveću
// razliku (cm) i dan na koji pada.
func usporedbaSMadjarima(p postajaSazetka) (usporedjeno int, najv float64, gdje int) {
	gdje = -1
	for i := range p.Dani {
		if p.Dani[i] == nil || i >= len(p.HU) || p.HU[i] == nil {
			continue
		}
		usporedjeno++
		if d := math.Abs(*p.Dani[i] - *p.HU[i]); d > najv {
			najv, gdje = d, i
		}
	}
	return usporedjeno, najv, gdje
}

// madjariPrognoziraju javlja daje li mađarska služba inače prognozu za letvu.
// Vukovar, Ilok i naše pritoke nema nikad, pa se ne spominju kao da nedostaju.
func madjariPrognoziraju(kod string) bool {
	return slices.Contains(slices.Collect(maps.Values(prognoza.NaseLetve)), kod)
}

func dodajNeusporedjene(osnova string, bez []string) string {
	if len(bez) == 0 {
		return osnova
	}
	return osnova + " Bez usporedbe: " + strings.Join(bez, ", ") + "."
}

// recenicaMadjara navodi postaje na kojima se mađarska prognoza od naše
// razlikuje 10 cm ili više. Kad mađarske prognoze nema, to i kaže, a kad je
// nema samo za dio letava koje inače prognoziraju, navodi koje su to.
func recenicaMadjara(sve map[string][]postajaSazetka) string {
	var r, bez []string
	ukupno := 0
	for _, g := range sazetakSkupine {
		for _, p := range sve[g.Voda] {
			n, najv, gdje := usporedbaSMadjarima(p)
			ukupno += n
			if n == 0 && madjariPrognoziraju(p.Kod) {
				bez = append(bez, p.Ime)
			} else if najv >= 10 {
				r = append(r, fmt.Sprintf("%s (%s: naša %s, mađarska %s cm)", p.Ime, danS(p.Naslovi[gdje]),
					cmS(*p.Dani[gdje]), cmS(*p.HU[gdje])))
			}
		}
	}
	if ukupno == 0 {
		return "Mađarske prognoze za ovo izdanje nema."
	}
	if len(r) == 0 {
		return dodajNeusporedjene("Mađarska prognoza slaže se s našom (razlike manje od 10 cm).", bez)
	}
	return dodajNeusporedjene("Mađarska prognoza razlikuje se od naše 10 cm ili više: "+strings.Join(r, "; ")+".", bez)
}

// recenicaKise opisuje kišu po slivovima jednom rečenicom
func recenicaKise(stanja []prognoza.StanjeSliva, err error) string {
	if err != nil {
		log.Printf("sažetak prognoze: kiša po slivovima: %v", err)
		return "Jača kiša na slivovima se ne može ocijeniti: podaci o kiši trenutačno nisu dostupni."
	}
	if stanja == nil {
		return ""
	}
	o := ocjeniStanjaKise(stanja)
	if o.ocijenjeno == 0 {
		return o.neocijenjeno("Jača kiša na slivovima se ne može ocijeniti")
	}
	return spojiNapomenuKise(opisJaceKiseSlivova(stanja), o.napomena())
}

// mmBarem piše zaokružene milimetre zbroja. Kad nekog dana nema, ispred
// poznatog dijela stoji „barem”, a crtica kad ni on nema barem 1 mm.
func mmBarem(v float64, potpun bool) string {
	if !potpun && math.Round(v) == 0 {
		return "—"
	}
	return barem(potpun) + brojHRf(v, 0) + " mm"
}

func opisJaceKiseSlivova(stanja []prognoza.StanjeSliva) string {
	var u []string
	for _, st := range stanja {
		if st.Razina == 0 {
			continue
		}
		u = append(u, fmt.Sprintf("međusliv %s, %s: u zadnja tri dana palo je %s, a u sljedeća dva očekuje se još %s",
			st.Sliv, map[int]string{1: "pojačana kiša", 2: "jaka kiša", 3: "izvanredna kiša"}[st.Razina],
			mmBarem(st.BaremPalo72(), st.ImaPalo72), mmBarem(st.BaremDolazi48(), st.ImaDolazi48)))
	}
	if len(u) == 0 {
		return "Na slivovima nema jače kiše, ni u zadnja tri dana ni u prognozi za sljedeća dva."
	}
	return "Jača kiša na slivovima: " + strings.Join(u, "; ") + ". Prognoza vodostaja to već uzima u obzir."
}

// redakaTeksta procjenjuje u koliko se redaka tekst prelomi u širini od
// sirina Excelovih jedinica (Arial 10: oko 1,1 znak po jedinici, uz rezervu
// za prelamanje na riječi). Excel kod spojenih ćelija visinu ne prilagodi
// sam, pa se računa ovdje.
func redakaTeksta(tekst string, sirina float64) int {
	if tekst == "" {
		return 1
	}
	po := math.Max(1, sirina*1.05)
	n := 0
	for _, dio := range strings.Split(tekst, "\n") {
		n += int(math.Max(1, math.Ceil(float64(len([]rune(dio)))*1.08/po)))
	}
	return n
}

// visinaRedaka je visina retka u točkama za toliko redaka teksta
func visinaRedaka(n int) float64 { return float64(n)*13 + 3 }

// listSazetka piše prvi list izvoza
func (h *PrognozeHandler) listSazetka(ctx context.Context, k *xlsxw.Knjiga, z ZaglavljeIzvoza, data PrognozePageData) {
	T, N := xlsxw.T, xlsxw.N
	sve := postajeSazetka(data)
	if len(sve) == 0 {
		return
	}
	// postaja, četiri termina po vodostaj i protok, kretanje, stanje, napomena
	const stupaca = 12
	l := k.NoviList("Sažetak")
	l.Vodoravno = true
	l.Sirine = []float64{18, 7, 8, 7, 8, 7, 8, 7, 8, 13, 18, 40}
	zaglavljeLista(l, z, "PROGNOZA VODOSTAJA — KRATKI PREGLED",
		"izdano "+data.Izdano+" · vodostaj u cm i protok u m³/s, za 07 h", stupaca)

	odlomak := func(tekst string, stil int) {
		if tekst == "" {
			return
		}
		r := l.Redak()
		red := make([]xlsxw.Celija, stupaca)
		red[0] = T(tekst, stil)
		l.Dodaj(red...)
		l.Spoji(0, r, stupaca-1, r)
		var sirina float64
		for _, s := range l.Sirine {
			sirina += s
		}
		l.Visina(r, visinaRedaka(redakaTeksta(tekst, sirina)))
	}
	naslov := func(tekst string) {
		l.Dodaj()
		r := l.Redak()
		red := make([]xlsxw.Celija, stupaca)
		red[0] = T(tekst, xlsxw.Podnaslov)
		l.Dodaj(red...)
		l.Spoji(0, r, stupaca-1, r)
	}

	// Ukratko
	var kisa []prognoza.StanjeSliva
	var kisaErr error
	if h.kisa != nil {
		if f := h.kisa(); f != nil {
			c, otkazi := context.WithTimeout(ctx, 10*time.Second)
			kisa, _, kisaErr = f(c)
			otkazi()
		}
	}
	naslov("Ukratko")
	odlomak(data.Ranije.Napomena, xlsxw.Tekst)
	odlomak(upozorenjaSazetka(data), xlsxw.Tekst)
	for _, g := range sazetakSkupine {
		odlomak(recenicaRijeke(g.Voda, sve[g.Voda]), xlsxw.Tekst)
	}
	odlomak(recenicaKise(kisa, kisaErr), xlsxw.Tekst)
	odlomak(recenicaMadjara(sve), xlsxw.Tekst)

	// Tablica naših postaja
	naslov("Naše letve")
	// Zadnji stupac je zadnji dan koji tablica ima: dnevni model daje
	// srednjak 24 sata, pa šesti dan u 07 h po zamisli ostaje prazan.
	var sutra, tri, zadnjiDan string
	zadnji := 0
	for _, g := range sazetakSkupine {
		for _, p := range sve[g.Voda] {
			for i, v := range p.Dani {
				if v != nil && i > zadnji {
					zadnji = i
				}
			}
			if sutra == "" && len(p.Naslovi) > 2 {
				sutra, tri = danS(p.Naslovi[0]), danS(p.Naslovi[2])
			}
		}
	}
	for _, g := range sazetakSkupine {
		for _, p := range sve[g.Voda] {
			if zadnjiDan == "" && zadnji < len(p.Naslovi) {
				zadnjiDan = danS(p.Naslovi[zadnji])
			}
		}
	}
	naslovPrvog := oznakaDanaSazetka(data.IzdanoSat, 0) + " " + sutra
	naslovTreceg := oznakaDanaSazetka(data.IzdanoSat, 2) + " " + tri
	naslovZadnjeg := oznakaDanaSazetka(data.IzdanoSat, zadnji) + " " + zadnjiDan
	// zaglavlje u dva retka: termin preko dvaju stupaca, ispod cm i m³/s
	r0 := l.Redak()
	l.Dodaj(T("Letva", xlsxw.Zaglavlje), T("Sada", xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje),
		T(naslovPrvog, xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje), T(naslovTreceg, xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje),
		T(naslovZadnjeg, xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje), T("Kretanje vodostaja", xlsxw.Zaglavlje),
		T("Stanje obrane", xlsxw.Zaglavlje), T("Napomena", xlsxw.Zaglavlje))
	l.Dodaj(T("", xlsxw.Zaglavlje), T("cm", xlsxw.Zaglavlje), T("m³/s", xlsxw.Zaglavlje), T("cm", xlsxw.Zaglavlje), T("m³/s", xlsxw.Zaglavlje),
		T("cm", xlsxw.Zaglavlje), T("m³/s", xlsxw.Zaglavlje), T("cm", xlsxw.Zaglavlje), T("m³/s", xlsxw.Zaglavlje),
		T("", xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje))
	for _, c := range []int{1, 3, 5, 7} {
		l.Spoji(c, r0, c+1, r0)
	}
	for _, c := range []int{0, 9, 10, 11} {
		l.Spoji(c, r0, c, r0+1)
	}
	l.Visina(r0, 30)
	vrijednost := func(v *float64, stil int) xlsxw.Celija {
		if v == nil {
			return T("—", xlsxw.TablicaSredina)
		}
		return N(math.Round(*v), stil)
	}
	protok := func(v *float64, prema string) xlsxw.Celija {
		stil := xlsxw.TablicaSivo
		if prema != "" {
			stil = xlsxw.TablicaKurziv // procjena sa susjedne postaje
		}
		return brojProtokaCelija(v, stil)
	}
	var premaNapomena []string
	for _, g := range sazetakSkupine {
		postaje := sve[g.Voda]
		if len(postaje) == 0 {
			continue
		}
		r := l.Redak()
		red := make([]xlsxw.Celija, stupaca)
		red[0] = T(strings.ToUpper(g.Voda), xlsxw.SazetakNaslov)
		for i := 1; i < stupaca; i++ {
			red[i] = T("", xlsxw.SazetakNaslov)
		}
		l.Dodaj(red...)
		l.Spoji(0, r, stupaca-1, r)
		for _, p := range postaje {
			kretanje := p.kretanje()
			stanje, stilStanja := "—", xlsxw.TablicaTekst
			mn, mx, kadMn, _, ok := p.najniziNajvisi()
			if ok && p.ImaPostaju {
				var dosize bool
				stanje, dosize = stanjeObrane(p.Postaja, mx)
				if dosize {
					stilStanja = xlsxw.RekordVisok
				}
			}
			var napomena []string
			stilNapomene := xlsxw.TablicaTekst
			if ok && p.Min != nil && math.Round(mn) < math.Round(p.Min.Cm) {
				napomena = append(napomena, fmt.Sprintf("najniži zabilježeni vodostaj: %s cm %s (dosad %s cm%s)",
					cmS(mn), kadMn, cmS(p.Min.Cm), godinaS(p.Min)))
				stilNapomene = xlsxw.TekstNizak
			} else if ok && p.Min != nil && mn-p.Min.Cm < 10 {
				napomena = append(napomena, fmt.Sprintf("blizu najnižeg zabilježenog (%s cm%s)", cmS(p.Min.Cm), godinaS(p.Min)))
			}
			if ok && p.Max != nil && math.Round(mx) > math.Round(p.Max.Cm) {
				napomena = append(napomena, fmt.Sprintf("iznad najvišeg zabilježenog (%s cm%s)", cmS(p.Max.Cm), godinaS(p.Max)))
				stilNapomene = xlsxw.TekstVisok
			}
			if p.QPrema != "" {
				premaNapomena = append(premaNapomena, fmt.Sprintf("%s: protok (kurziv) je protok %s — mjerenih protoka %s nema od 2019., a između njih nema većeg pritoka",
					p.Ime, genitivPostaje(p.QPrema), genitivPostaje(p.Ime)))
			}
			napomena = append(napomena, neprazno(p.Upozorenje)...)
			napomena = append(napomena, p.napomenaBezMjerenja()...)
			tekstNapomene := strings.Join(napomena, "; ")
			redaka := 1
			for _, c := range []struct {
				tekst  string
				sirina float64
			}{{p.Ime, l.Sirine[0]}, {kretanje, l.Sirine[9]}, {stanje, l.Sirine[10]}, {tekstNapomene, l.Sirine[11]}} {
				redaka = max(redaka, redakaTeksta(c.tekst, c.sirina))
			}
			if redaka > 1 {
				l.Visina(l.Redak(), visinaRedaka(redaka))
			}
			l.Dodaj(T(p.Ime, xlsxw.TablicaPod),
				vrijednost(p.Sada, xlsxw.TablicaSredina), protok(p.SadaQ, p.QPrema),
				vrijednost(p.dan(0), xlsxw.TablicaSredina), protok(p.danQ(0), p.QPrema),
				vrijednost(p.dan(2), xlsxw.TablicaSredina), protok(p.danQ(2), p.QPrema),
				vrijednost(p.dan(zadnji), xlsxw.TablicaSredina), protok(p.danQ(zadnji), p.QPrema),
				T(kretanje, xlsxw.TablicaSredina), T(stanje, stilStanja), T(tekstNapomene, stilNapomene))
		}
	}

	for _, t := range premaNapomena {
		odlomak(t+".", xlsxw.Napomena)
	}

	// Usporedba s mađarskom prognozom na našim postajama, pa sa srpskom na
	// srpskim letvama (naša je ondje prenesena s naših letvi).
	var hu []usporedbaPostaje
	for _, g := range sazetakSkupine {
		for _, p := range sve[g.Voda] {
			hu = append(hu, usporedbaPostaje{Ime: p.Ime, Nasa: p.Dani, Tuda: p.HU, Naslovi: p.Naslovi})
		}
	}
	dodajUsporedbu(l, naslov, odlomak, "HU", "Usporedba s mađarskom prognozom (hydroinfo.hu)",
		"HU je mađarska prognoza (hydroinfo.hu) za isti termin. Razlika je naša minus mađarska, u cm; od 10 cm naviše istaknuta je bojom. Mađarska izlazi jednom dnevno, pa zna biti starija od naše.",
		hu, zadnji, data.IzdanoSat)
	rs := append(h.srpskaNaNase(ctx, data, sve["Dunav"]), srpskeZaUsporedbu(data)...)
	dodajUsporedbu(l, naslov, odlomak, "RS", "Usporedba sa srpskom prognozom (hidmet.gov.rs)",
		"RS je srpska prognoza (hidmet.gov.rs) za isti termin. Srpska služba naše letve ne prognozira, pa je za njih "+
			"preračunata sa susjednih srpskih letvi, pravcem iz dnevnih vodostaja zadnjih deset godina i današnjim odstupanjem "+
			"(kao u pričuvnom Excelu). Ispod su srpske letve s našom prognozom prenesenom s naših letvi. "+
			"Razlika je naša minus srpska, u cm; od 10 cm naviše istaknuta je bojom. Srpska izlazi jednom dnevno i seže kraće od naše.",
		rs, zadnjiTude(rs, zadnji), data.IzdanoSat)

	l.Dodaj()
	odlomak("Raspon, satne vrijednosti, grafovi, godišnji vodostaji i opis metode su na sljedećim listovima. "+
		"Najniži i najviši zabilježeni vodostaj su dnevni srednjaci iz arhive i evidencije očitanja. "+
		"Protok (sivo) je procjena iz krivulje protoka; gdje krivulje nema, stupac je prazan.", xlsxw.Napomena)
}

// usporedbaPostaje je jedna postaja u tablici usporedbe s tuđom prognozom:
// naša i tuđa vrijednost po danu, s naslovom dana.
type usporedbaPostaje struct {
	Ime        string
	Nasa, Tuda []*float64
	Naslovi    []string
}

func (p usporedbaPostaje) u(v []*float64, i int) *float64 {
	if i < len(v) {
		return v[i]
	}
	return nil
}

// srpskeZaUsporedbu su srpske letve izdanja s našom prenesenom i srpskom
// prognozom, redom kao u tablicama.
func srpskeZaUsporedbu(data PrognozePageData) []usporedbaPostaje {
	var out []usporedbaPostaje
	for _, t := range data.Tablice {
		for _, x := range t.Letve {
			ime, drzava := imeIDrzava(x.Naziv)
			if drzava != "RS" {
				continue
			}
			p := usporedbaPostaje{Ime: ime}
			for _, d := range x.Dani {
				p.Nasa, p.Tuda, p.Naslovi = append(p.Nasa, d.CmV), append(p.Tuda, tudaVrijednost(d, "RS")), append(p.Naslovi, d.Naslov)
			}
			out = append(out, p)
		}
	}
	return out
}

// srpskaNaNase je srpska prognoza preračunata na naše postaje Dunava, iz
// pričuvnog izračuna (veze i srpske prognoze po danu).
func (h *PrognozeHandler) srpskaNaNase(ctx context.Context, data PrognozePageData, nase []postajaSazetka) []usporedbaPostaje {
	if h.pricuvno == nil {
		return nil
	}
	p, ok := h.pricuvno(ctx)
	if !ok {
		return nil
	}
	_, ciljevi := daniPregleda(time.Unix(data.IzdanoSat*3600, 0))
	return preracunSrpske(p, ciljevi, nase)
}

// preracunSrpske računa srpsku prognozu za naše postaje prvim putom
// pričuvnog izračuna kojemu su svi ulazi srpske letve (Batina iz Bezdana,
// Ilok iz Bačke Palanke...). Put preko mađarske prognoze se ne uzima, jer bi
// to bila mađarska, a ne srpska prognoza.
func preracunSrpske(p prognoza.PricuvniPodaci, ciljevi []int64, nase []postajaSazetka) []usporedbaPostaje {
	srpska := map[string]bool{}
	for _, u := range prognoza.PricuvniUlazi {
		if u.Izvor == prognoza.PodrijetloHidmet {
			srpska[u.Letva] = true
		}
	}
	danPricuvnog := map[int64]int{}
	for d, t := range p.Dani {
		danPricuvnog[t.Unix()/3600] = d
	}
	var out []usporedbaPostaje
	for _, ps := range nase {
		i := slices.IndexFunc(p.Veze[ps.Kod], func(v prognoza.PricuvnaVeza) bool {
			return v.Koef != nil && len(v.Izvori) > 0 && !slices.ContainsFunc(v.Izvori, func(l string) bool { return !srpska[l] })
		})
		if i < 0 {
			continue
		}
		v := p.Veze[ps.Kod][i]
		u := usporedbaPostaje{Ime: ps.Ime, Nasa: ps.Dani, Naslovi: ps.Naslovi}
		for _, c := range ciljevi {
			var rs *float64
			if d, ima := danPricuvnog[c]; ima {
				rs = vrijednostVeze(v, p.Ulazi, d)
			}
			u.Tuda = append(u.Tuda, rs)
		}
		out = append(out, u)
	}
	return out
}

// vrijednostVeze je vrijednost puta na dan d, s današnjim pomakom; nil kad
// neki ulaz tog dana nema vrijednost.
func vrijednostVeze(v prognoza.PricuvnaVeza, ulazi map[string][prognoza.PricuvniDana + 1]*float64, d int) *float64 {
	y := v.Koef[0] + v.Pomak
	for j, l := range v.Izvori {
		x := ulazi[l][d]
		if x == nil {
			return nil
		}
		y += v.Koef[j+1] * *x
	}
	y = math.Round(y) + 0 // + 0 pretvara −0 u 0, da Excel ne piše „-0”
	return &y
}

// zadnjiTude je zadnji dan (najviše zadnji) za koji ijedna postaja ima i
// našu i tuđu prognozu: srpska seže četiri dana, naša šest.
func zadnjiTude(postaje []usporedbaPostaje, zadnji int) int {
	z := -1
	for _, p := range postaje {
		for i := 0; i <= zadnji; i++ {
			if p.u(p.Nasa, i) != nil && p.u(p.Tuda, i) != nil && i > z {
				z = i
			}
		}
	}
	return z
}

// daniUsporedbe vraća indekse dana za tablicu usporedbe bez ponavljanja:
// 3. i zadnji dan kad zadnji seže dalje, samo 3. dan kad je zadnji 2, a
// ništa kad tuđa prognoza ne seže do 3. dana.
func daniUsporedbe(zadnji int) []int {
	if zadnji < 2 {
		return nil
	}
	if zadnji == 2 {
		return []int{2}
	}
	return []int{2, zadnji}
}

// imaTuduUDanima javlja ima li postaja barem jednu tuđu vrijednost u zadanim
// danima usporedbe.
func imaTuduUDanima(p usporedbaPostaje, dani []int) bool {
	for _, i := range dani {
		if p.u(p.Tuda, i) != nil {
			return true
		}
	}
	return false
}

// dodajUsporedbu piše tablicu naše i tuđe prognoze za 3. dan i (kad seže
// dulje) dan zadnji, s razlikom; postaja bez ijedne tuđe vrijednosti u tim
// danima se preskače, a bez ijedne postaje tablice nema.
func dodajUsporedbu(l *xlsxw.List, naslov func(string), odlomak func(string, int), oznaka, natpis, napomena string,
	postaje []usporedbaPostaje, zadnji int, izdanoSat int64) {
	dani := daniUsporedbe(zadnji)
	if len(dani) == 0 {
		return
	}
	var redovi [][]xlsxw.Celija
	naslovDana := map[int]string{}
	for _, p := range postaje {
		if !imaTuduUDanima(p, dani) {
			continue
		}
		redovi = append(redovi, redakUsporedbe(p, dani, naslovDana))
	}
	if len(redovi) == 0 {
		return
	}
	naslov(natpis)
	zaglavljeUsporedbe(l, oznaka, dani, naslovDana, izdanoSat)
	for _, red := range redovi {
		l.Dodaj(red...)
	}
	odlomak(napomena, xlsxw.Napomena)
}

// redakUsporedbe je redak postaje: naša, tuđa i razlika za zadane dane;
// usput pamti naslove tih dana za zaglavlje.
func redakUsporedbe(p usporedbaPostaje, dani []int, naslovDana map[int]string) []xlsxw.Celija {
	T, N := xlsxw.T, xlsxw.N
	vrijednost := func(v *float64) xlsxw.Celija {
		if v == nil {
			return T("—", xlsxw.TablicaSredina)
		}
		return N(math.Round(*v), xlsxw.TablicaSredina)
	}
	red := []xlsxw.Celija{T(p.Ime, xlsxw.TablicaPod)}
	for _, i := range dani {
		if naslovDana[i] == "" && i < len(p.Naslovi) {
			naslovDana[i] = danS(p.Naslovi[i])
		}
		nasa, tuda := p.u(p.Nasa, i), p.u(p.Tuda, i)
		red = append(red, vrijednost(nasa), vrijednost(tuda))
		if nasa == nil || tuda == nil {
			red = append(red, T("—", xlsxw.TablicaSredina))
			continue
		}
		// pravi broj s predznakom iz formata ćelije, ne tekst:
		// Excel tekst koji izgleda kao broj označi upozorenjem
		d := math.Round(*nasa) - math.Round(*tuda)
		stil := xlsxw.Razlika
		if math.Abs(d) >= 10 {
			stil = xlsxw.RazlikaIstakni
		}
		red = append(red, N(d, stil))
	}
	return red
}

// kalendarskihDana je broj kalendarskih dana od dana izdanja do dana stupca
// u našem vremenu (models.Zagreb), bez greške na dan pomaka sata.
func kalendarskihDana(izdano, stupac time.Time) int {
	a := izdano.In(models.Zagreb)
	b := stupac.In(models.Zagreb)
	dA := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	dB := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(dB.Sub(dA) / (24 * time.Hour))
}

// nazivRelativnogDana vraća „Danas”, „Sutra”, „Prekosutra” ili „Za N dana”.
func nazivRelativnogDana(n int) string {
	switch n {
	case 0:
		return "Danas"
	case 1:
		return "Sutra"
	case 2:
		return "Prekosutra"
	default:
		return fmt.Sprintf("Za %d %s", n, models.UzBrojHR(n, "dan", "dana", "dana"))
	}
}

// nazivStupcaDana računa naziv stupca prognoze iz dana izdanja i datuma stupca
// u našem vremenu (models.Zagreb).
func nazivStupcaDana(izdano, stupac time.Time) string {
	return nazivRelativnogDana(kalendarskihDana(izdano, stupac))
}

// oznakaDanaSazetka vraća naziv stupca za indeks i izdanja u satu izdanoSat;
// kad izdanoSat nije zadan (0), pretpostavlja izdanje od 7 h naviše (i+1 dan).
func oznakaDanaSazetka(izdanoSat int64, i int) string {
	if izdanoSat == 0 {
		return nazivRelativnogDana(i + 1)
	}
	izdano := time.Unix(izdanoSat*3600, 0)
	_, ciljevi := daniPregleda(izdano)
	if i < 0 || i >= len(ciljevi) {
		return nazivRelativnogDana(i + 1)
	}
	return nazivStupcaDana(izdano, time.Unix(ciljevi[i]*3600, 0))
}

// zaglavljeUsporedbe: termin preko triju stupaca, ispod naša · tuđa · razlika
func zaglavljeUsporedbe(l *xlsxw.List, oznaka string, dani []int, naslovDana map[int]string, izdanoSat int64) {
	T := xlsxw.T
	r0 := l.Redak()
	red1 := []xlsxw.Celija{T("Letva", xlsxw.Zaglavlje)}
	red2 := []xlsxw.Celija{T("", xlsxw.Zaglavlje)}
	for _, d := range dani {
		red1 = append(red1, T(oznakaDanaSazetka(izdanoSat, d)+" ("+naslovDana[d]+")", xlsxw.Zaglavlje),
			T("", xlsxw.Zaglavlje), T("", xlsxw.Zaglavlje))
		red2 = append(red2, T("naša", xlsxw.Zaglavlje), T(oznaka, xlsxw.Zaglavlje), T("razlika", xlsxw.Zaglavlje))
	}
	l.Dodaj(red1...)
	l.Dodaj(red2...)
	l.Spoji(0, r0, 0, r0+1)
	for k := range dani {
		c := 1 + k*3
		l.Spoji(c, r0, c+2, r0)
	}
	l.Visina(r0, 18)
	l.Visina(r0+1, 18)
}

// genitivPostaje daje genitiv imena postaje za rečenice sažetka
func genitivPostaje(ime string) string {
	switch ime {
	case "Ilok":
		return "Iloka"
	case "Vukovar":
		return "Vukovara"
	}
	return ime
}
