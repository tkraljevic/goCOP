package pomocnik

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// SkupineTudih daju letve koje se uspoređuju zajedno s tuđim prognozama:
// parove s dviju obala, letve s prenesenom prognozom i letve za koje stiže
// tuđa prognoza (compare_forecasts bez letve, proba Letvice uzivo12)
type SkupineTudih interface {
	Skupine(ctx context.Context, izdano time.Time) ([]SkupinaTudih, error)
}

// SkupinaTudih su letve jedne skupine, redom kako se pokazuju
type SkupinaTudih struct {
	Letve []LetvaSkupine
}

// LetvaSkupine je letva u skupini
type LetvaSkupine struct {
	Letva string
	// PrenesenoS su imena naših letava s kojih je naša prognoza ove letve
	// prenesena; prazno kad nije prenesena
	PrenesenoS []string
	// DrugaObala je letva s druge obale u skupini; prazno kad je nema
	DrugaObala, ImeDruge string
	// NaDrugu je koliko se dodaje vrijednosti ove letve da se dobije letva
	// s druge obale, istim računom kao popuna s druge obale
	NaDrugu RazlikaObale
}

// RazlikaObale je razlika nula dviju letava preko puta na zajedničkim satima
type RazlikaObale struct {
	Cm     int
	Sati   int
	Rasap  float64
	Od, Do time.Time
	Ima    bool // dosta zajedničkih sati; bez toga nema preračuna
}

// OdgovorSkupina je odgovor compare_forecasts bez letve
type OdgovorSkupina struct {
	Issue IzdanjeJa `json:"issue"`
	// ForeignIssues je najnovije izdanje svake tuđe prognoze; tuđa
	// vrijednost iz drugog izdanja nosi svoj issued_at
	ForeignIssues []IzdanjeTudeJa  `json:"foreign_issues,omitempty"`
	Groups        []SkupinaTudihJa `json:"groups"`
	Note          string           `json:"note,omitempty"`
}

// IzdanjeTudeJa je izdanje tuđe prognoze jedne zemlje
type IzdanjeTudeJa struct {
	Country  string    `json:"country"`
	IssuedAt time.Time `json:"issued_at"`
}

// SkupinaTudihJa je skupina: imena svih letava i usporedba na letvama s tuđom
// prognozom
type SkupinaTudihJa struct {
	Group    []string         `json:"group"`
	Compared []LetvaSkupineJa `json:"compared"`
}

// LetvaSkupineJa je tuđa prognoza prema našoj na istoj letvi, po danima
type LetvaSkupineJa struct {
	Station   string         `json:"station"`
	Code      string         `json:"code,omitempty"`
	Note      string         `json:"note,omitempty"`
	OtherBank *DrugaObalaJa  `json:"other_bank,omitempty"`
	Days      []DanSkupineJa `json:"days_at_7h"`
}

// DrugaObalaJa je razlika nula prema letvi s druge obale i preračun
type DrugaObalaJa struct {
	Station  string     `json:"station"`
	AddCm    *int       `json:"add_cm,omitempty"`
	Hours    int        `json:"common_hours"`
	SpreadCm *float64   `json:"spread_cm,omitempty"`
	From     *time.Time `json:"from,omitempty"`
	To       *time.Time `json:"to,omitempty"`
	Note     string     `json:"note"`
}

// DanSkupineJa je dan u 7 h: naša i tuđe
type DanSkupineJa struct {
	At      time.Time    `json:"at"`
	Ours    NasaDanaJa   `json:"ours"`
	Foreign []TudaDanaJa `json:"foreign"`
}

// NasaDanaJa je naša prognoza dana: vrijednost na zaslonu i pojas, bez
// vremena i modela koji su već uz dan i izdanje
type NasaDanaJa struct {
	LevelCm          *float64 `json:"level_cm,omitempty"`
	Low              *float64 `json:"band_low_cm,omitempty"`
	High             *float64 `json:"band_high_cm,omitempty"`
	ThresholdReached string   `json:"threshold_reached,omitempty"`
}

// TudaDanaJa je tuđa prognoza dana: najnovije izdanje koje ima taj sat
type TudaDanaJa struct {
	Country       string     `json:"country"`
	IssuedAt      *time.Time `json:"issued_at,omitempty"`
	LevelCm       float64    `json:"level_cm"`
	MinusOursCm   *float64   `json:"minus_ours_cm,omitempty"`
	Says          string     `json:"says,omitempty"`
	OnOtherBankCm *float64   `json:"on_other_bank_cm,omitempty"`
	Timing        string     `json:"timing,omitempty"`
}

// Rečenice odgovora bez letve
const (
	porukaBezSkupina    = "Skupine letava s tuđim prognozama na ovom računalu nisu dostupne; zadaj letvu."
	porukaPrazneSkupine = "Uz ovo izdanje nijedna letva nema mađarsku, srpsku ni austrijsku prognozu."
	napomenaPrenesena   = "Naša prognoza ove letve prenesena je s naše letve %s, pa se tuđa uspoređuje s našom na istoj letvi i preračun ne treba."
	napomenaObala       = "Tuđa prognoza preračunata je i na letvu preko puta, %s: dodano je %+d cm. To je uobičajena razlika vodostaja tih dviju letava za %d %s u zadnjih 14 dana."
	napomenaBezObale    = "Premalo zajedničkih sati s letvom %s u zadnjih 14 dana (%d), pa se tuđa vrijednost na nju ne preračunava."
	napomenaVremenaVala = "Prognoze se ovdje najviše razlikuju u vremenu dolaska vala: dan kasnije tuđa je opet unutar našeg pojasa."
)

// imenaZemalja: oznaka tuđe prognoze → pridjev u rečenici
var imenaZemalja = map[string]string{"HU": "mađarska", "RS": "srpska", "AT": "austrijska"}

// skupineUsporedbe je compare_forecasts bez letve
func (iz IzvoriPrognoze) skupineUsporedbe(ctx context.Context, u upitPrognoze) (any, error) {
	sat, err := trenutakIli(u.IssuedAt, false, time.Time{})
	if err != nil {
		return nil, err
	}
	sve, err := iz.Prognoze.IzdanjeSvih(ctx, sat)
	if err != nil {
		return nil, err
	}
	out := OdgovorSkupina{Groups: []SkupinaTudihJa{}}
	if len(sve) > 0 {
		out.Issue = izdanjeJa(sve[0].Izdanje.Izdanje)
	}
	if iz.Skupine == nil {
		out.Note = porukaBezSkupina
		return out, nil
	}
	izdano := out.Issue.IssuedAt
	skupine, err := iz.Skupine.Skupine(ctx, izdano)
	if err != nil {
		return nil, err
	}
	groups, neprocitane, err := iz.popuniSkupine(ctx, skupine, sve, izdano)
	if err != nil {
		return nil, err
	}
	out.Groups = groups
	out.Note = napomenaSkupina(len(out.Groups), neprocitane)
	out.ForeignIssues = izdanjaTudih(out.Groups)
	return out, nil
}

// napomenaSkupina daje kratku poruku kad se dio tuđih prognoza ne da pročitati
// ili kad uz izdanje nijedna letva nema tuđu prognozu.
func napomenaSkupina(skupina int, neprocitane []string) string {
	switch {
	case len(neprocitane) > 0:
		return fmt.Sprintf("Tuđe prognoze sad se ne daju pročitati za: %s.", strings.Join(neprocitane, ", "))
	case skupina == 0:
		return porukaPrazneSkupine
	}
	return ""
}

// popuniSkupine slaže usporedbe svih skupina; grešku čitanja letve vraća,
// a letve za koje se tuđe prognoze ne daju pročitati skuplja za napomenu.
func (iz IzvoriPrognoze) popuniSkupine(ctx context.Context, skupine []SkupinaTudih, sve []LetvaUIzdanju, izdano time.Time) ([]SkupinaTudihJa, []string, error) {
	out := []SkupinaTudihJa{}
	var neprocitane []string
	var zadnja error
	for _, s := range skupine {
		g, bez, err := iz.skupinaJa(ctx, s, sve, izdano)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range bez.letve {
			neprocitane = dodajJednom(neprocitane, l) // ista letva zna biti u više skupina
		}
		zadnja = cmp.Or(bez.greska, zadnja)
		if len(g.Compared) > 0 {
			out = append(out, g)
		}
	}
	if zadnja != nil {
		log.Printf("pomoćnik: tuđe prognoze se ne daju pročitati (%s): %v", strings.Join(neprocitane, ", "), zadnja)
	}
	return out, neprocitane, nil
}

// neprocitaneTude su letve skupine čije se tuđe prognoze nisu dale pročitati
// i zadnja greška, za jedan redak u dnevniku po pozivu alata.
type neprocitaneTude struct {
	letve  []string
	greska error
}

// skupinaJa je skupina s usporedbom na letvama koje imaju tuđu prognozu
// (Compared je prazan kad je nema nijedna), uz letve čije se tuđe prognoze
// nisu dale pročitati.
func (iz IzvoriPrognoze) skupinaJa(ctx context.Context, s SkupinaTudih, sve []LetvaUIzdanju, izdano time.Time) (SkupinaTudihJa, neprocitaneTude, error) {
	g := SkupinaTudihJa{Group: []string{}, Compared: []LetvaSkupineJa{}}
	var bez neprocitaneTude
	for _, l := range s.Letve {
		st, err := iz.Letve.GetStationByCode(ctx, l.Letva)
		if err != nil {
			return SkupinaTudihJa{}, neprocitaneTude{}, err
		}
		if st == nil {
			continue
		}
		g.Group = append(g.Group, st.Name)
		tude, err := iz.Prognoze.Tude(ctx, l.Letva, izdano)
		if err != nil {
			bez.letve, bez.greska = append(bez.letve, zadaniTekst(st.Name, l.Letva)), err
			continue
		}
		if len(tude) == 0 {
			continue
		}
		p := prognozaLetve{st: st, izd: izdanjeLetveIz(sve, l.Letva)}
		g.Compared = append(g.Compared, p.letvaSkupine(l, tude))
	}
	return g, bez, nil
}

// izdanjeLetveIz je letva iz svih letava izdanja; prazno kad je u izdanju nema
func izdanjeLetveIz(sve []LetvaUIzdanju, letva string) IzdanjeLetve {
	if i := slices.IndexFunc(sve, func(l LetvaUIzdanju) bool { return l.Letva == letva }); i >= 0 {
		return sve[i].Izdanje
	}
	if len(sve) > 0 {
		return IzdanjeLetve{Izdanje: sve[0].Izdanje.Izdanje, Dani: sve[0].Izdanje.Dani}
	}
	return IzdanjeLetve{}
}

// letvaSkupine je usporedba jedne letve po danima u 7 h
func (p prognozaLetve) letvaSkupine(l LetvaSkupine, tude []TudaPrognoza) LetvaSkupineJa {
	out := LetvaSkupineJa{Station: p.st.Name, Code: p.st.Code, Days: []DanSkupineJa{}}
	if len(l.PrenesenoS) > 0 {
		// naša je prognoza na istoj letvi, pa preračun preko puta ne treba
		out.Note = fmt.Sprintf(napomenaPrenesena, strings.Join(l.PrenesenoS, " i "))
		l.DrugaObala = ""
	}
	if l.DrugaObala != "" {
		out.OtherBank = drugaObalaJa(l)
	}
	for _, d := range p.izd.Dani {
		h := int(d.Kad.Sub(p.izd.Izdano).Hours())
		nasa := p.naZaslonu("naša", h)
		dan := DanSkupineJa{At: d.Kad.In(models.Zagreb), Ours: NasaDanaJa{LevelCm: nasa.LevelCm, Low: nasa.Low, High: nasa.High,
			ThresholdReached: nasa.ThresholdReached}, Foreign: []TudaDanaJa{}}
		for _, t := range tude {
			if x, ok := tudaDana(t, d.Kad, nasa.LevelCm, l); ok {
				dan.Foreign = append(dan.Foreign, x)
			}
		}
		if len(dan.Foreign) > 0 {
			out.Days = append(out.Days, dan)
		}
	}
	vrijemeVala(out.Days)
	return out
}

// drugaObalaJa je razlika nula prema letvi s druge obale, s rečenicom
func drugaObalaJa(l LetvaSkupine) *DrugaObalaJa {
	r := l.NaDrugu
	o := &DrugaObalaJa{Station: l.ImeDruge, Hours: r.Sati}
	if !r.Ima {
		o.Note = fmt.Sprintf(napomenaBezObale, l.ImeDruge, r.Sati)
		return o
	}
	cm, rasap := r.Cm, math.Round(r.Rasap*10)/10
	od, do := r.Od.In(models.Zagreb), r.Do.In(models.Zagreb)
	o.AddCm, o.SpreadCm, o.From, o.To = &cm, &rasap, &od, &do
	o.Note = fmt.Sprintf(napomenaObala, l.ImeDruge, cm, r.Sati,
		models.UzBrojHR(r.Sati, "zajednički sat", "zajednička sata", "zajedničkih sati"))
	return o
}

// tudaDana je tuđa prognoza u satu kad: iz novijeg izdanja, a bez njega iz
// onoga koje je bilo u našem; false kad je nema
func tudaDana(t TudaPrognoza, kad time.Time, nasa *float64, l LetvaSkupine) (TudaDanaJa, bool) {
	for _, i := range []*TudeIzdanje{t.Poslije, t.UIzdanju} {
		cm, _ := i.u(kad)
		if cm == nil {
			continue
		}
		x := TudaDanaJa{Country: t.Oznaka, IssuedAt: i.izdano(), LevelCm: *cm, MinusOursCm: tudaMinusNasa(cm, nasa)}
		x.Says = recenicaRazlike(t.Oznaka, x.MinusOursCm)
		if l.DrugaObala != "" && l.NaDrugu.Ima {
			v := *cm + float64(l.NaDrugu.Cm)
			x.OnOtherBankCm = &v
		}
		return x, true
	}
	return TudaDanaJa{}, false
}

// recenicaRazlike kaže koja je prognoza viša i za koliko
func recenicaRazlike(oznaka string, razlika *float64) string {
	if razlika == nil {
		return ""
	}
	ime := imenaZemalja[oznaka]
	if ime == "" {
		ime = "tuđa"
	}
	switch d := *razlika; {
	case d > 0:
		return fmt.Sprintf("%s je za %.0f cm viša od naše", ime, d)
	case d < 0:
		return fmt.Sprintf("%s je za %.0f cm niža od naše", ime, -d)
	}
	return ime + " je jednaka našoj"
}

// vrijemeVala dodaje rečenicu o vremenu dolaska vala danu na kojem je tuđa
// izvan našeg pojasa, a idući dan opet unutar njega
func vrijemeVala(dani []DanSkupineJa) {
	for i := 0; i+1 < len(dani); i++ {
		for j := range dani[i].Foreign {
			x := &dani[i].Foreign[j]
			sutra := slices.IndexFunc(dani[i+1].Foreign, func(y TudaDanaJa) bool { return y.Country == x.Country })
			if sutra >= 0 && !uPojasu(x.LevelCm, dani[i].Ours) && uPojasu(dani[i+1].Foreign[sutra].LevelCm, dani[i+1].Ours) {
				x.Timing = napomenaVremenaVala
			}
		}
	}
}

// izdanjaTudih je najnovije izdanje svake zemlje; tuđoj vrijednosti iz tog
// izdanja briše issued_at, pa ga nose samo vrijednosti iz drugog
func izdanjaTudih(skupine []SkupinaTudihJa) []IzdanjeTudeJa {
	najnovije := map[string]time.Time{}
	sve := func(f func(*TudaDanaJa)) {
		for _, g := range skupine {
			for _, l := range g.Compared {
				for _, d := range l.Days {
					for i := range d.Foreign {
						f(&d.Foreign[i])
					}
				}
			}
		}
	}
	sve(func(x *TudaDanaJa) {
		if x.IssuedAt != nil && x.IssuedAt.After(najnovije[x.Country]) {
			najnovije[x.Country] = *x.IssuedAt
		}
	})
	sve(func(x *TudaDanaJa) {
		if x.IssuedAt != nil && x.IssuedAt.Equal(najnovije[x.Country]) {
			x.IssuedAt = nil
		}
	})
	var out []IzdanjeTudeJa
	for _, z := range slices.Sorted(maps.Keys(najnovije)) {
		out = append(out, IzdanjeTudeJa{Country: z, IssuedAt: najnovije[z].In(models.Zagreb)})
	}
	return out
}

// uPojasu javlja je li vrijednost unutar pojasa nesigurnosti naše prognoze
func uPojasu(cm float64, nasa NasaDanaJa) bool {
	return nasa.Low != nil && nasa.High != nil && cm >= *nasa.Low && cm <= *nasa.High
}
