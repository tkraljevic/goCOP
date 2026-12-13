package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"gocop/internal/models"
)

// TudaPrognoza je tuđa prognoza letve (mađarska, srpska ili austrijska):
// izdanje koje je bilo u našem izdanju i novije, stiglo poslije njega
type TudaPrognoza struct {
	Izvor, Oznaka, Naslov string
	UIzdanju, Poslije     *TudeIzdanje
}

// TudeIzdanje je jedno izdanje tuđe prognoze letve
type TudeIzdanje struct {
	Izdano time.Time
	Tocke  []TudaTocka
}

// TudaTocka je vrijednost tuđe prognoze za ciljni sat, s rasponom ±
type TudaTocka struct {
	Kad         time.Time
	Cm, PlusMin float64
}

func alatCompareForecasts(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "compare_forecasts",
		Opis: "Zovi za mađarsku, srpsku ili austrijsku prognozu letve i za usporedbu s našom. in_issue_* je tuđe " +
			"izdanje koje je bilo u našem izdanju, newer_* je stiglo poslije. *_minus_ours_cm je tuđa minus naša u tom " +
			"satu: negativno kad je tuđa prognoza niža od naše. Bez station daje skupine letava s tuđim prognozama po " +
			"danima, s preračunom s druge obale. Samo našu prognozu daje get_forecast.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + ulazLetvePrognoze + `,` +
			`"issued_at":{"type":"string","description":"sat našeg izdanja, YYYY-MM-DDTHH:MM (naše vrijeme); zadano zadnje"},` +
			`"target":{"type":"string","description":"jedan ciljni sat, isti oblik; bez njega svi sati tuđih prognoza"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.compareForecasts,
	}
}

// OdgovorUsporedbe je odgovor alata compare_forecasts
type OdgovorUsporedbe struct {
	Station LetvaKratko      `json:"station"`
	Issue   IzdanjeJa        `json:"issue"`
	InIssue bool             `json:"in_issue"`
	Sources []IzvorUsporedbe `json:"sources"`
	Rows    []RedakUsporedbe `json:"rows"`
	Note    string           `json:"note,omitempty"`
}

// IzvorUsporedbe je tuđa prognoza: koje je izdanje bilo u našem, a koje je
// stiglo poslije
type IzvorUsporedbe struct {
	Source  string     `json:"source"`
	Country string     `json:"country"`
	Title   string     `json:"title"`
	InIssue *time.Time `json:"in_issue_issued_at,omitempty"`
	Newer   *time.Time `json:"newer_issued_at,omitempty"`
}

// RedakUsporedbe je jedan ciljni sat: naša na zaslonu i tuđe
type RedakUsporedbe struct {
	At      time.Time `json:"at"`
	Hours   int       `json:"hours_from_issue"`
	Ours    TerminJa  `json:"ours"`
	Foreign []TudaJa  `json:"foreign"`
}

// TudaJa je tuđa prognoza u ciljnom satu: iz izdanja u našem i iz novijeg
type TudaJa struct {
	Country          string   `json:"country"`
	InIssueCm        *float64 `json:"in_issue_level_cm,omitempty"`
	InIssuePlusMinus *float64 `json:"in_issue_plus_minus_cm,omitempty"`
	InIssueMinusOurs *float64 `json:"in_issue_minus_ours_cm,omitempty"`
	NewerCm          *float64 `json:"newer_level_cm,omitempty"`
	NewerPlusMinus   *float64 `json:"newer_plus_minus_cm,omitempty"`
	NewerMinusOurs   *float64 `json:"newer_minus_ours_cm,omitempty"`
}

// porukaBezTudih stoji kad za letvu tuđe prognoze nema
const porukaBezTudih = "Za ovu letvu nema mađarske, srpske ni austrijske prognoze uz ovo izdanje."

// compareForecasts: naša i tuđe prognoze letve za iste ciljne sate
func (iz IzvoriPrognoze) compareForecasts(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPrognoze
	if err := procitajUlaz("compare_forecasts", ulaz, &u); err != nil {
		return nil, err
	}
	if u.Station == "" {
		return iz.skupineUsporedbe(ctx, u)
	}
	p, err := iz.izdanjeZa(ctx, "compare_forecasts", ulaz)
	if err != nil {
		return nil, err
	}
	cilj, err := trenutakIli(p.u.Target, false, time.Time{})
	if err != nil {
		return nil, err
	}
	tude, err := iz.Prognoze.Tude(ctx, p.st.Code, p.izd.Izdano)
	if err != nil {
		return nil, err
	}
	out := OdgovorUsporedbe{Station: letvaKratko(*p.st), Issue: izdanjeJa(p.izd.Izdanje), InIssue: p.izd.UIzdanju,
		Sources: izvoriUsporedbe(tude), Rows: []RedakUsporedbe{}}
	for _, kad := range satiUsporedbe(tude, cilj, p.izd.Izdano) {
		out.Rows = append(out.Rows, p.redakUsporedbe(tude, kad))
	}
	if len(tude) == 0 {
		out.Note = porukaBezTudih
	}
	return out, nil
}

// izdanja su izdanja tuđe prognoze koja postoje: u našem i novije
func (t TudaPrognoza) izdanja() []*TudeIzdanje {
	return slices.DeleteFunc([]*TudeIzdanje{t.UIzdanju, t.Poslije}, func(i *TudeIzdanje) bool { return i == nil })
}

func izvoriUsporedbe(tude []TudaPrognoza) []IzvorUsporedbe {
	out := make([]IzvorUsporedbe, 0, len(tude))
	for _, t := range tude {
		out = append(out, IzvorUsporedbe{Source: t.Izvor, Country: t.Oznaka, Title: t.Naslov,
			InIssue: t.UIzdanju.izdano(), Newer: t.Poslije.izdano()})
	}
	return out
}

// izdano je sat izdanja u našem vremenu; nil bez izdanja
func (i *TudeIzdanje) izdano() *time.Time {
	if i == nil {
		return nil
	}
	t := i.Izdano.In(models.Zagreb)
	return &t
}

// satiUsporedbe su ciljni sati poslije našeg izdanja za koje postoji tuđa
// prognoza, redom; zadani cilj je jedini sat
func satiUsporedbe(tude []TudaPrognoza, cilj, izdano time.Time) []time.Time {
	if !cilj.IsZero() {
		return []time.Time{cilj}
	}
	var sati []time.Time
	for _, t := range tude {
		for _, i := range t.izdanja() {
			sati = append(sati, i.poslije(izdano)...)
		}
	}
	slices.SortFunc(sati, time.Time.Compare)
	return slices.CompactFunc(sati, time.Time.Equal)
}

// poslije su ciljni sati izdanja iza sata našeg izdanja
func (i *TudeIzdanje) poslije(izdano time.Time) []time.Time {
	var out []time.Time
	for _, x := range i.Tocke {
		if x.Kad.After(izdano) {
			out = append(out, x.Kad)
		}
	}
	return out
}

// redakUsporedbe je ciljni sat: naša na zaslonu i svaka tuđa
func (p prognozaLetve) redakUsporedbe(tude []TudaPrognoza, kad time.Time) RedakUsporedbe {
	h := int(kad.Sub(p.izd.Izdano).Hours())
	r := RedakUsporedbe{At: kad.In(models.Zagreb), Hours: h, Ours: p.naZaslonu("naša", h), Foreign: []TudaJa{}}
	for _, t := range tude {
		x := TudaJa{Country: t.Oznaka}
		x.InIssueCm, x.InIssuePlusMinus = t.UIzdanju.u(kad)
		x.NewerCm, x.NewerPlusMinus = t.Poslije.u(kad)
		x.InIssueMinusOurs, x.NewerMinusOurs = tudaMinusNasa(x.InIssueCm, r.Ours.LevelCm), tudaMinusNasa(x.NewerCm, r.Ours.LevelCm)
		r.Foreign = append(r.Foreign, x)
	}
	return r
}

// tudaMinusNasa je tuđa minus naša, od zaokruženih brojeva kakve alat i vraća, da se
// slaže s njima; nil kad jedne nema
func tudaMinusNasa(tuda, nasa *float64) *float64 {
	if tuda == nil || nasa == nil {
		return nil
	}
	r := *tuda - *nasa
	return &r
}

// u je vrijednost i raspon izdanja za ciljni sat; nil kad je nema
func (i *TudeIzdanje) u(kad time.Time) (*float64, *float64) {
	if i == nil {
		return nil, nil
	}
	for _, x := range i.Tocke {
		if x.Kad.Equal(kad) {
			return zaokruzeno(&x.Cm), zaokruzeno(&x.PlusMin)
		}
	}
	return nil, nil
}
