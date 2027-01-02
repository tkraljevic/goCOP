package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// Redak ispod grafa vodostaja s prognozom: odabrani sat i gumb za svaku
// prognozu s vrijednošću u tom satu. Zamjenjuje legendu i oblačić. Poslužitelj
// ispiše sljedećih 7 h, pa redak vrijedi i na papiru, a skripta (postaviOdabir u
// app.js) ga mijenja kad se na grafu odabere drugi sat.

// klasaNase je oznaka naše prognoze u retku ispod grafa; tuđe imaju svoju.
const klasaNase = "nasa"

// klasaSrpske je oznaka prognoze srpske službe.
const klasaSrpske = "rs"

// bezVrijednosti piše uz prognozu koja za odabrani dan nema vrijednosti.
const bezVrijednosti = "nema"

// OdabirGrafa je odabrani sat grafa i ono što u njemu piše.
type OdabirGrafa struct {
	X, Y      float64
	ImaTocku  bool   // u tom satu na grafu stoji točka
	Izmjereno string // izmjereni vodostaj odabranog sata; prazno kad ga nema
	Sat       string // „utorak 5. 1. u 7 h”
	Prognoze  []PrognozaOdabira
	// Vrijednosti su sve vrijednosti prognoza kao JSON, za skriptu, a SamoTude
	// točke u satima koje ima samo tuđa prognoza, da se i oni mogu odabrati.
	Vrijednosti, SamoTude string
	ZaUsporedbu           string // rečenica o tuđim prognozama; prazna bez njih
}

// PrognozaOdabira je gumb jedne prognoze: naziv, kad je izdana (a preračunatoj i
// za koju letvu), vrijednost u
// odabranom satu i, sitno uz nju, raspon ili sat na koji se vrijednost odnosi.
type PrognozaOdabira struct {
	Klasa, Naziv, Izdana, Vrijednost, Uz string
}

// vrijednostSata je jedna vrijednost prognoze: sat („07:00”), vrijednost s
// jedinicom i raspon.
type vrijednostSata [3]string

// vrijednostiDana su vrijednosti jedne prognoze po danu („5.1.2027.”), redom po
// satu, kako ih čita i skripta.
type vrijednostiDana map[string][]vrijednostSata

const (
	danUKljucu = "2.1.2006."
	satUKljucu = "15:04"
)

var daniTjednaPuno = [...]string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"}

// danISatNaGrafu piše dan i sat kratko, npr. „5. 1. u 7 h” ili „5. 1. u 6:50”.
func danISatNaGrafu(t time.Time) string {
	z := t.In(models.Zagreb)
	return fmt.Sprintf("%d. %d. u %s", z.Day(), z.Month(), satIzZapisa(z.Format(satUKljucu)))
}

// postaviOdabir puni redak ispod grafa za sljedećih 7 h. Izmjereno traži u cijelom
// nizu mjerenja pts, a ne među točkama crte, jer je ona na dugom grafu prorijeđena.
func postaviOdabir(c *Chart, velicina string, prog *PrognozaNiza, pts []models.SpojenaVrijednost,
	xOf func(time.Time) float64, yOf func(float64) float64) {
	if !jeGrafPrognozeVodostaja(velicina, prog) {
		return
	}
	kad := zadaniSat(c, prog, sadZaGraf())
	z := kad.In(models.Zagreb)
	o := &OdabirGrafa{X: xOf(kad), Sat: daniTjednaPuno[z.Weekday()] + " " + danISatNaGrafu(kad), SamoTude: tockeSamoTudih(c, prog, xOf, yOf)}
	if p, ima := izmjerenoU(pts, kad); ima {
		o.Y, o.ImaTocku = yOf(p.Vrijednost), true
		o.Izmjereno = oznakaVelicine(velicina, decimalaVelicine(velicina), p.Vrijednost, models.JedinicaVelicine(velicina))
	} else if q, ima := prognozaU(prog.Tocke, kad); ima {
		o.Y, o.ImaTocku = yOf(q.Vrijednost), true
	}
	izdano := prog.Izdano
	if izdano.IsZero() {
		izdano = prog.Tocke[0].Kad
	}
	sve := map[string]vrijednostiDana{}
	dodaj := func(klasa, naziv, za string, izdano time.Time, tocke []TockaPrognoze) {
		sve[klasa] = vrijednostiPoDanu(tocke)
		v, uz := sve[klasa].u(z.Format(danUKljucu), z.Format(satUKljucu), klasa)
		o.Prognoze = append(o.Prognoze, PrognozaOdabira{klasa, naziv, kadIzdana(klasa, za, izdano), v, uz})
	}
	dodaj(klasaNase, "naša", "", izdano, prog.Tocke)
	var tude []string
	for _, t := range prog.Tude {
		dodaj(t.Klasa, t.Naziv, t.Za, t.Izdano, t.Tocke)
		tude = append(tude, t.Naziv)
	}
	o.ZaUsporedbu = zaUsporedbu(tude)
	if b, err := json.Marshal(sve); err == nil {
		o.Vrijednosti = string(b)
	}
	c.Odabir = o
}

// kadIzdana je redak ispod naziva prognoze na gumbu: „izdana 1. 1. u 7 h”, a kad
// je preračunata, ispred toga i za koju je letvu izdana. Tada na uskom zaslonu ide
// u više redaka, pa se datum i sat ne lome. Srpska služba sat izdavanja ne objavljuje
// (12 h je dogovoreni sat u bazi), pa uz nju stoji samo dan.
func kadIzdana(klasa, za string, izdano time.Time) string {
	kad := "izdana " + danISatNaGrafu(izdano)
	if klasa == klasaSrpske {
		z := izdano.In(models.Zagreb)
		kad = fmt.Sprintf("izdana %d. %d.", z.Day(), z.Month())
	}
	if za == "" {
		return kad
	}
	return preracunato(za) + " · " + strings.ReplaceAll(kad, " ", "\u00a0")
}

// zadaniSat je sljedećih 7 h po našem vremenu, a kad prognoza dotle ne seže,
// njezin zadnji sat.
func zadaniSat(c *Chart, prog *PrognozaNiza, sad time.Time) time.Time {
	z := sad.In(models.Zagreb)
	t := time.Date(z.Year(), z.Month(), z.Day(), 7, 0, 0, 0, models.Zagreb)
	if !t.After(sad) {
		t = time.Date(z.Year(), z.Month(), z.Day()+1, 7, 0, 0, 0, models.Zagreb)
	}
	if !t.After(c.To) {
		return t
	}
	zadnji := prog.Tocke[0].Kad
	for _, q := range prog.Tocke {
		if q.Kad.After(zadnji) {
			zadnji = q.Kad
		}
	}
	return zadnji
}

// izmjerenoU je mjerenje u zadanom trenutku.
func izmjerenoU(pts []models.SpojenaVrijednost, kad time.Time) (models.SpojenaVrijednost, bool) {
	for _, p := range pts {
		if p.Kad.Equal(kad) {
			return p, true
		}
	}
	return models.SpojenaVrijednost{}, false
}

// prognozaU je vrijednost prognoze u zadanom trenutku.
func prognozaU(tocke []TockaPrognoze, kad time.Time) (TockaPrognoze, bool) {
	for _, q := range tocke {
		if q.Kad.Equal(kad) {
			return q, true
		}
	}
	return TockaPrognoze{}, false
}

// vrijednostiPoDanu slaže vrijednosti prognoze po danu, zaokružene kao u tablici.
func vrijednostiPoDanu(tocke []TockaPrognoze) vrijednostiDana {
	out := vrijednostiDana{}
	for _, q := range tocke {
		z := q.Kad.In(models.Zagreb)
		v := vrijednostSata{z.Format(satUKljucu), cmPrognoze(q.Vrijednost) + " cm"}
		if q.Gore > q.Dolje {
			v[2] = cmPrognoze(q.Dolje) + " do " + cmPrognoze(q.Gore) + " cm"
		}
		dan := z.Format(danUKljucu)
		out[dan] = append(out[dan], v)
	}
	return out
}

// u je vrijednost prognoze za zadani dan i sat i ono što uz nju piše sitno. Kad
// baš tog sata nema, uzima se najbliži istog dana i piše koji je: tuđa ima
// najčešće samo 7 h, a naša svaki puni sat, pa je kod nje najviše sat razlike.
// Ništa se ne računa između. Isto pravilo ima skripta (vrijednostU u app.js).
func (v vrijednostiDana) u(dan, sat, klasa string) (vrijednost, uz string) {
	naj, razlika := vrijednostSata{}, 24*60
	if klasa == klasaNase {
		razlika = 60
	}
	trazeno := minuteDana(sat)
	for _, x := range v[dan] {
		ima := minuteDana(x[0])
		if d := max(ima-trazeno, trazeno-ima); d < razlika {
			naj, razlika = x, d
		}
	}
	switch {
	case naj[1] == "":
		return bezVrijednosti, ""
	case razlika == 0:
		return naj[1], naj[2]
	}
	return naj[1], strings.Join(neprazno("u "+satIzZapisa(naj[0]), naj[2]), ", ")
}

// minuteDana su minute od ponoći za sat zapisan kao „07:00”.
func minuteDana(sat string) int {
	t, err := time.Parse(satUKljucu, sat)
	if err != nil {
		return 0
	}
	return t.Hour()*60 + t.Minute()
}

// satIzZapisa piše „07:00” kao „7 h”, a „06:50” kao „6:50”.
func satIzZapisa(sat string) string {
	if puni, ima := strings.CutSuffix(sat, ":00"); ima {
		sat = puni + " h"
	}
	if len(sat) > 1 && sat[0] == '0' {
		return sat[1:]
	}
	return sat
}

// tockeSamoTudih su kao JSON točke u satima koje ima samo tuđa prognoza: naša
// tamo ne seže, a nije ni izmjereno.
func tockeSamoTudih(c *Chart, prog *PrognozaNiza, xOf func(time.Time) float64, yOf func(float64) float64) string {
	var sj strings.Builder
	vidjeno := map[int64]bool{}
	for _, q := range prog.Tocke {
		vidjeno[q.Kad.Unix()] = true
	}
	for _, t := range prog.Tude {
		for _, q := range t.Tocke {
			if vidjeno[q.Kad.Unix()] || c.imaIzmjereno(q.Kad) {
				continue
			}
			vidjeno[q.Kad.Unix()] = true
			if sj.Len() > 0 {
				sj.WriteByte(',')
			}
			zapisiTocku(&sj, xOf(q.Kad), yOf(q.Vrijednost), q.Kad, "", true, false)
		}
	}
	return "[" + sj.String() + "]"
}

// zaUsporedbu je rečenica da tuđe prognoze ne ulaze u našu.
func zaUsporedbu(nazivi []string) string {
	switch len(nazivi) {
	case 0:
		return ""
	case 1:
		return velikoSlovo(nazivi[0]) + " prognoza služi za usporedbu i ne ulazi u našu."
	}
	return velikoSlovo(strings.Join(nazivi, " i ")) + " prognoza služe za usporedbu i ne ulaze u našu."
}
