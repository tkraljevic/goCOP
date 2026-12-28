package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// LetvaUIzdanju je jedna letva izdanja prognoze (šifra) s onim što bi za nju
// vratio Izdanje
type LetvaUIzdanju struct {
	Letva   string
	Izdanje IzdanjeLetve
}

func alatGetForecastsSummary(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "get_forecasts_summary",
		Opis: "Zovi za prognozu više letava odjednom: cijelo izdanje, jednu vodu, sektor ili područje. Za jednu " +
			"letvu podrobno get_forecast, ne get_forecast letvu po letvu. threshold_reached je prag letve koji " +
			"prognoza doseže, nije proglašena obrana; proglašenu daje get_defense_status. peak s passed: true je vrh " +
			"koji je već prošao. Kad je izdanje izdano piše u issue.issued_at.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + filtriLetava + `,` + ulazIzdanja +
			`},"additionalProperties":false}`),
		Izvedi: iz.getForecastsSummary,
	}
}

// upitPregleda je ulaz alata get_forecasts_summary
type upitPregleda struct {
	filtarLetava
	IssuedAt string `json:"issued_at"`
}

// OdgovorPregledaPrognoza je odgovor alata get_forecasts_summary. Termini
// zaslona isti su za sve letve, pa stoje jednom (Terms), a letve po vodama
// (svaka voda jednom, letve redom kao na stranici), sa sažetim vrijednostima
// (sazeto.go). Model po terminu daje samo get_forecast: u pregledu bi uz
// svaku letvu zauzeo četvrtinu odgovora.
type OdgovorPregledaPrognoza struct {
	Issue IzdanjeJa `json:"issue"`
	// Notes su napomene izdanja za letve u odgovoru, svaka jednom
	Notes           []NapomenaJa     `json:"notes,omitempty"`
	HowToRead       string           `json:"how_to_read"`
	Terms           []TerminPregleda `json:"terms"`
	Total           int              `json:"total"`
	Waters          []VodaPregleda   `json:"waters"`
	WithoutForecast []LetvaBezJa     `json:"stations_without_forecast"`
	Note            string           `json:"note,omitempty"` // napomena uz prazan popis ili izostavljene raspone
}

// TerminPregleda je termin zaslona: oznaka i sat
type TerminPregleda struct {
	Label string    `json:"label"`
	At    time.Time `json:"at"`
}

// VodaPregleda su letve jedne vode
type VodaPregleda struct {
	Water    string            `json:"water"`
	Stations []PrognozaUkratko `json:"stations"`
}

// PrognozaUkratko je jedna letva u pregledu izdanja
type PrognozaUkratko struct {
	Name          string     `json:"name"`
	ComputesIn    string     `json:"computes_in,omitempty"` // samo protok; vodostaj je zadan
	NotConnected  string     `json:"not_connected,omitempty"`
	NoForecast    string     `json:"no_forecast,omitempty"` // zašto letva u izdanju nema nijedne vrijednosti unaprijed
	NowLevelCm    *float64   `json:"now_level_cm,omitempty"`
	NowMeasuredAt *time.Time `json:"now_measured_at,omitempty"`
	ComputedNowCm *float64   `json:"computed_now_cm,omitempty"`
	NotMeasured   string     `json:"now_not_measured,omitempty"`
	ComputedNote  string     `json:"computed_now_note,omitempty"`
	DeviceNote    string     `json:"now_device_note,omitempty"`
	NowFlowM3s    *float64   `json:"now_flow_m3s,omitempty"`
	Screen        redom      `json:"screen"`
	Threshold     string     `json:"threshold_reached,omitempty"`
	Peak          string     `json:"peak,omitempty"`
	Doubtful      []string   `json:"doubtful,omitempty"`
	Variant       string     `json:"variant,omitempty"`
}

// kakoCitatiPregled kaže modelu kako čitati sažete vrijednosti
const kakoCitatiPregled = "Letve su po vodama, redom kao na stranici Prognoze. screen je vodostaj u cm u " +
	"terminima iz terms, u zagradi pojas nesigurnosti (nije najniži ni najviši vodostaj). now_level_cm je mjerenje; letva koja u satu izdanja još nije " +
	"izmjerena ima now_measured_at i computed_now_cm (izračunato, nije mjerenje); uz computed_now_note broj nije izračunat, " +
	"nego dolazi od očitanja mjernog uređaja od kojeg prognoza polazi (kad se ne slaže s ručnim, provjeriti treba oba). " +
	"Uz now_device_note je now_level_cm ručno očitanje, a mjerni uređaj iz istog sata javlja nešto što se od njega razlikuje " +
	"više od 150 cm, ili prognoza mjerni uređaj ne uzima (npr. u kvaru je), a uz to piše je li now_level_cm ručno očitanje. Letva koja u zadnja 24 h nema mjerenja, čiji kvar " +
	"mjernog uređaja prognoza uzima, kojoj vrijednosti čekaju ručno očitanje ili kojoj se mjerenja sad ne daju provjeriti, nema " +
	"now_level_cm, nego samo computed_now_cm, a now_not_measured kaže zašto. peak je vrh vala na zaslonu. no_forecast kaže zašto naše prognoze za letvu nema i, kad postoji, upućuje na tuđu u compare_forecasts. " +
	"Za model kojim je termin računat, protok, satni lanac i dnevni model jedne letve zovi get_forecast."

// getForecastsSummary: izdanje za sve letve koje prolaze filtre, redom kao na
// stranici Prognoze
func (iz IzvoriPrognoze) getForecastsSummary(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPregleda
	if err := procitajUlaz("get_forecasts_summary", ulaz, &u); err != nil {
		return nil, err
	}
	sat, err := trenutakIli(u.IssuedAt, false, time.Time{})
	if err != nil {
		return nil, err
	}
	sve, err := iz.Prognoze.IzdanjeSvih(ctx, sat)
	if err != nil {
		return nil, err
	}
	letve, err := iz.letveIzdanja(ctx)
	if err != nil {
		return nil, err
	}
	out := OdgovorPregledaPrognoza{HowToRead: kakoCitatiPregled, Terms: []TerminPregleda{}, Waters: []VodaPregleda{},
		WithoutForecast: []LetvaBezJa{}}
	sada := iz.sada()
	var napomene []Napomena
	var ukratko []PrognozaUkratko
	var vode []string
	if len(sve) > 0 {
		out.zaglavlje(sve[0].Izdanje, letve, u.filtarLetava)
	}
	for _, x := range sve {
		l, ima := letve[x.Letva]
		if !ima || !u.prolazi(l) {
			continue
		}
		p := iz.ukratko(ctx, prognozaLetve{st: &l.st, izd: x.Izdanje, sada: sada})
		ukratko, vode = append(ukratko, p), append(vode, l.st.Watercourse)
		napomene = dodajNapomene(napomene, napomeneUzLetvu(x.Izdanje))
	}
	out.Waters = poVodama(ukratko, vode)
	out.Total = len(ukratko)
	out.Notes = napomenePregleda(napomene)
	out.Note = napomenaPraznog(out.Total, savjetFiltra)
	staniURazgovor(&out)
	return out, nil
}

// staniURazgovor skida raspone kad pregled ni sažet ne stane u razgovor
func staniURazgovor(out *OdgovorPregledaPrognoza) {
	if znakova(out) > NajviseZnakovaSazetog {
		bezRaspona(out)
	}
}

// zaglavlje upisuje izdanje, termine i letve bez prognoze, iz prve letve
// izdanja (isto je za sve)
func (out *OdgovorPregledaPrognoza) zaglavlje(izd IzdanjeLetve, letve map[string]letvaUzSazetak, f filtarLetava) {
	out.Issue = izdanjeJa(izd.Izdanje)
	out.WithoutForecast = bezPrognozeFiltrirano(izd.BezPrognoze, letve, f)
	for _, h := range dosezi {
		out.Terms = append(out.Terms, TerminPregleda{Label: fmt.Sprintf("+%d h", h),
			At: izd.Izdano.Add(time.Duration(h) * time.Hour).In(models.Zagreb)})
	}
}

// poVodama slaže letve po vodi: svaka voda jednom, redom prve letve, a
// letve u njoj redom kao na stranici
func poVodama(letve []PrognozaUkratko, vode []string) []VodaPregleda {
	out := []VodaPregleda{}
	mjesto := map[string]int{}
	for i, l := range letve {
		k, ima := mjesto[vode[i]]
		if !ima {
			k = len(out)
			mjesto[vode[i]] = k
			out = append(out, VodaPregleda{Water: vode[i]})
		}
		out[k].Stations = append(out[k].Stations, l)
	}
	return out
}

// bezRaspona skida raspone kad odgovor ni sažet ne stane u razgovor; model to
// dozna iz note
func bezRaspona(out *OdgovorPregledaPrognoza) {
	for _, v := range out.Waters {
		for i := range v.Stations {
			for k, p := range v.Stations[i].Screen {
				if s, ok := p.v.(string); ok {
					v.Stations[i].Screen[k].v = strings.SplitN(s, " (", 2)[0]
				}
			}
		}
	}
	out.Note = strings.TrimSpace(out.Note + " Pojasi nesigurnosti su izostavljeni da odgovor stane; za pojas letve " +
		"pozovi get_forecast ili suzi upit (water, sector).")
}

// letveIzdanja su letve registra po šifri, sa sektorima i područjima preko
// dionica (kao filtar stranice Očitanja)
func (iz IzvoriPrognoze) letveIzdanja(ctx context.Context) (map[string]letvaUzSazetak, error) {
	sve, err := iz.Letve.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	sektori, podrucja, err := iz.Letve.StationScopes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]letvaUzSazetak, len(sve))
	for _, st := range sve {
		id := st.ID.String()
		out[st.Code] = letvaUzSazetak{st: st, g: models.GaugeSummary{SectorIDs: sektori[id], AreaIDs: podrucja[id]}}
	}
	return out, nil
}

// bezPrognozeFiltrirano su letve bez prognoze koje prolaze filtre; letva
// koje nema u registru ostaje samo kad filtra nema
func bezPrognozeFiltrirano(n []LetvaBezPrognoze, letve map[string]letvaUzSazetak, f filtarLetava) []LetvaBezJa {
	bez := f == (filtarLetava{})
	var zadrzi []LetvaBezPrognoze
	for _, x := range n {
		if l, ima := letve[x.Letva]; ima && f.prolazi(l) || !ima && bez {
			zadrzi = append(zadrzi, x)
		}
	}
	return bezPrognozeJa(zadrzi)
}

// ukratko je redak letve u pregledu; letva bez naše prognoze uz tuđu
// upućuje na compare_forecasts
func (iz IzvoriPrognoze) ukratko(ctx context.Context, p prognozaLetve) PrognozaUkratko {
	out := prognozaUkratko(p)
	if out.NoForecast != "" && iz.imaTudu(ctx, p.st.Code, p.izd.Izdano) {
		out.NoForecast = p.izd.razlogBezPrognoze(true)
	}
	return out
}

// prognozaUkratko je letva izdanja kako stoji u retku tablice
func prognozaUkratko(p prognozaLetve) PrognozaUkratko {
	izd := p.izd
	out := PrognozaUkratko{Name: p.st.Name, NotConnected: izd.Nepovezana,
		NowLevelCm: zaokruzeno(izd.SadaCm), NowMeasuredAt: uNasem(izd.SadaKad), ComputedNowCm: zaokruzeno(izd.SadaRacun),
		NotMeasured: izd.nijeIzmjereno(), ComputedNote: izd.racunIzKvara(), DeviceNote: izd.napomenaUredjaja(), NowFlowM3s: zaokruzenProtok(izd.SadaQ), Screen: redom{}, Doubtful: izd.Upitno, Variant: izd.Rezerva}
	if izd.Racuna == "protok" {
		out.ComputesIn = izd.Racuna
	}
	zaslon := p.zaslon()
	oznake, pragovi := make([]string, len(zaslon)), make([]string, len(zaslon))
	for i, t := range zaslon {
		oznake[i], pragovi[i] = t.Label, t.ThresholdReached
		if t.LevelCm != nil {
			out.Screen = append(out.Screen, parRedom{t.Label, vrijednostSRasponom(*t.LevelCm, t.Low, t.High)})
		}
	}
	out.Threshold = spojiOznake(oznake, pragovi)
	if !izd.imaPrognozu() {
		out.Doubtful = nil
		if izd.Nepovezana == "" {
			out.NoForecast = izd.razlogBezPrognoze(false)
		}
	}
	if v := p.vrh(); v != nil && v.LevelCm != nil {
		out.Peak = vrijednostSRasponom(*v.LevelCm, v.Low, v.High) + " cm, " + kadRijecima(v.At, p.sada)
		if v.Passed {
			out.Peak = "prošao: " + out.Peak
		}
	}
	return out
}

// napomenePregleda: napomene za odgovor, bez polja kad ih nema
func napomenePregleda(n []Napomena) []NapomenaJa {
	if len(n) == 0 {
		return nil
	}
	return napomeneJa(n)
}

// dodajNapomene dodaje napomene koje još nisu na popisu: ista napomena
// izdanja stoji uz svaku letvu na koju se odnosi, a u pregledu ide jednom.
// Upitno ostaje ako ga nosi barem jedna letva.
func dodajNapomene(popis, nove []Napomena) []Napomena {
	for _, n := range nove {
		i := slices.IndexFunc(popis, func(x Napomena) bool { return x.Sto == n.Sto })
		if i < 0 {
			popis = append(popis, n)
		} else if popis[i].Upitno == "" {
			popis[i].Upitno = n.Upitno
		}
	}
	return popis
}

// napomeneUzLetvu su napomene letve u pregledu; letva bez naše prognoze ne
// nosi upitno, a napomena kojoj bez njega ništa ne ostaje otpada
func napomeneUzLetvu(izd IzdanjeLetve) []Napomena {
	if !izd.UIzdanju || izd.imaPrognozu() {
		return izd.Napomene
	}
	var out []Napomena
	for _, n := range izd.Napomene {
		if n.Sto != "" {
			n.Upitno = ""
			out = append(out, n)
		}
	}
	return out
}
