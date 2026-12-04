package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// StanjeLeda je procjena leda kao stranica Prognoze › Led: postavke (pragovi
// i sezona), stanja postaja za danas, zadnja ledena pojava upisana uz
// očitanje letve i, kad procjene nema, zašto
type StanjeLeda struct {
	Postavke led.Postavke
	Stanja   []led.Stanje
	Poruka   string            // zašto procjene nema: isključena, izvan sezone, nema temperatura
	Opazanja map[string]string // šifra postaje → zadnje opažanje riječima
}

func alatGetIce(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "get_ice",
		Opis: "Prognoza leda na Dunavu i Dravi kao stranica Prognoze › Led: za svaku postaju zbroj hladnih dana " +
			"(FDD) danas i stanje leda, vjerojatnost leda i ledostaja u tom stanju (zime 1947.–1979.), najveći " +
			"zbroj u prognozi za 8 dana i dan kad ga doseže, motrenje i uzbuna po pragovima, srednje dnevne " +
			"temperature po danima i zadnja ledena pojava upisana uz očitanje letve. Koliko dana prognoze ide u " +
			"najveći zbroj kaže forecast_days. Postaja bez današnjih temperatura nema fdd_today ni max_fdd_8_days: " +
			"zbroj za danas nije poznat. Po izboru samo jedna postaja.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime postaje leda, npr. Batina; zadano sve postaje"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.getIce,
	}
}

// OdgovorLeda je odgovor alata get_ice
type OdgovorLeda struct {
	// Message kaže zašto procjene nema (isključena, izvan sezone, nema
	// temperatura); tada postaja nema
	Message      string         `json:"message,omitempty"`
	Season       string         `json:"season"`
	Thresholds   PragoviLedaJa  `json:"thresholds"`
	ForecastDays int            `json:"forecast_days"` // dana prognoze u najvećem zbroju (max_fdd_8_days)
	Stations     []PostajaLedJa `json:"stations"`
	Explained    string         `json:"how_to_read"`
}

// PragoviLedaJa su pragovi motrenja i uzbune
type PragoviLedaJa struct {
	WatchFDD      float64 `json:"watch_fdd"`
	WatchDaysLead int     `json:"watch_announced_days_ahead"`
	AlarmFDD      float64 `json:"ice_cover_likely_fdd"`
}

// PostajaLedJa je postaja leda
type PostajaLedJa struct {
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	River    string   `json:"river"`
	Upstream bool     `json:"upstream_only_fdd,omitempty"`
	HasToday bool     `json:"has_temperatures_today"`
	Today    string   `json:"today,omitempty"`
	FDD      *float64 `json:"fdd_today,omitempty"` // bez današnjih temperatura nepoznat, ne 0 (i MaxFDD)
	State    string   `json:"state,omitempty"`
	Sentence string   `json:"state_sentence,omitempty"`
	// postoci su udio dana s ledom i ledostajem u istom stanju; uzvodna
	// postaja ih nema
	IcePct      *int           `json:"ice_probability_pct,omitempty"`
	IceCoverPct *int           `json:"ice_cover_probability_pct,omitempty"`
	MaxFDD      *float64       `json:"max_fdd_8_days,omitempty"`
	MaxFDDDay   string         `json:"max_fdd_day,omitempty"`
	MaxState    string         `json:"max_state,omitempty"`
	Watch       bool           `json:"watch"`
	WatchFrom   string         `json:"watch_from,omitempty"`
	Alarm       bool           `json:"ice_cover_alarm"`
	ColdAhead   bool           `json:"below_zero_in_forecast"`
	States      []RazredLedaJa `json:"states,omitempty"`
	Days        []DanLedaJa    `json:"days,omitempty"`
	Observation string         `json:"last_observation,omitempty"`
}

// RazredLedaJa je stanje leda s rasponom zbroja na postaji
type RazredLedaJa struct {
	State   string   `json:"state"`
	FromFDD float64  `json:"from_fdd"`
	ToFDD   *float64 `json:"below_fdd,omitempty"`
}

// DanLedaJa je dan: srednja dnevna temperatura i zbroj
type DanLedaJa struct {
	Date     string  `json:"date"`
	TempC    float64 `json:"mean_temp_c"`
	FDD      float64 `json:"fdd"`
	State    string  `json:"state"`
	Forecast bool    `json:"forecast,omitempty"`
}

// daniLedaUnatrag je koliko prošlih dana odgovor nosi uz prognozu
const daniLedaUnatrag = 6

// opisLeda kaže kako čitati brojke, da model ne izmišlja značenje
const opisLeda = "FDD je zbroj srednjih dnevnih temperatura zraka ispod 0 °C bez predznaka, od prvog dana niza " +
	"od tri dana ispod nule; vraća se na nulu nakon dva dana s +2 °C ili jednog s +4 °C. Postoci su udio dana " +
	"s ledom i ledostajem u istom stanju u zimama 1947.–1979., ne pokrivenost rijeke ledom. Obrana od leda " +
	"proglašava se po onome što se opazi na rijeci, ne po zbroju. Temperature: Open-Meteo."

// getIce: procjena leda po postajama
func (iz IzvoriPrognoze) getIce(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPrognoze
	if err := procitajUlaz("get_ice", ulaz, &u); err != nil {
		return nil, err
	}
	s, err := iz.Prognoze.Led(ctx)
	if err != nil {
		return nil, err
	}
	p := s.Postavke
	out := OdgovorLeda{Message: s.Poruka, Explained: opisLeda, ForecastDays: led.DanaPrognoze,
		Season:     fmt.Sprintf("%d. %d. – %d. %d.", p.SezonaOd.Dan, p.SezonaOd.Mjesec, p.SezonaDo.Dan, p.SezonaDo.Mjesec),
		Thresholds: PragoviLedaJa{WatchFDD: p.PragMotrenja, WatchDaysLead: p.DanaMotrenja, AlarmFDD: p.PragUzbune},
		Stations:   []PostajaLedJa{}}
	stanja, err := odabranaStanjaLeda(s.Stanja, u.Station)
	if err != nil {
		return nil, err
	}
	for _, st := range stanja {
		out.Stations = append(out.Stations, postajaLedJa(st, s.Opazanja[st.Postaja.Kod]))
	}
	return out, nil
}

// odabranaStanjaLeda su sva stanja, ili samo postaja zadana šifrom ili
// imenom (bez kvačica i velikih slova)
func odabranaStanjaLeda(stanja []led.Stanje, postaja string) ([]led.Stanje, error) {
	if strings.TrimSpace(postaja) == "" {
		return stanja, nil
	}
	k := kljucImena(postaja)
	var imena []string
	for _, s := range stanja {
		if s.Postaja.Kod == strings.TrimSpace(postaja) || kljucImena(s.Postaja.Naziv) == k {
			return []led.Stanje{s}, nil
		}
		imena = append(imena, s.Postaja.Naziv)
	}
	if len(stanja) == 0 {
		return nil, nil
	}
	return nil, upita("Postaje leda „%s” nema. Postaje su: %s. Pozovi ponovno s jednom od njih ili bez station.", postaja, strings.Join(imena, ", "))
}

// postajaLedJa slaže postaju za odgovor
func postajaLedJa(s led.Stanje, opazanje string) PostajaLedJa {
	po := s.Postaja
	out := PostajaLedJa{Code: po.Kod, Name: po.Naziv, River: po.Rijeka, Upstream: po.Uzvodna, HasToday: s.Ima,
		Observation: opazanje}
	if !s.Ima {
		return out
	}
	out.Today, out.FDD = datumLedaJa(s.Dan), new(desetinka(s.FDD))
	out.State, out.Sentence = led.Razredi[s.Razred].Naziv, po.Recenica(s.Razred)
	if !po.Uzvodna {
		out.IcePct, out.IceCoverPct = new(postotak(s.PLed)), new(postotak(s.PLedostaj))
	}
	out.MaxFDD, out.MaxFDDDay, out.MaxState = new(desetinka(s.Najvise)), datumLedaJa(s.DanNajvise), led.Razredi[po.Razred(s.Najvise)].Naziv
	out.Watch, out.Alarm, out.ColdAhead = s.Motrenje, s.Uzbuna, s.Hladno
	if s.Motrenje {
		out.WatchFrom = datumLedaJa(s.DanMotrenja)
	}
	out.States = razrediLedaJa(po)
	for _, t := range s.Put {
		if t.Datum.Before(s.Dan.AddDate(0, 0, -daniLedaUnatrag)) {
			continue
		}
		out.Days = append(out.Days, DanLedaJa{Date: datumLedaJa(t.Datum), TempC: desetinka(t.Temp), FDD: desetinka(t.FDD),
			State: led.Razredi[po.Razred(t.FDD)].Naziv, Forecast: t.Prognoza})
	}
	return out
}

// razrediLedaJa su stanja postaje s rasponima zbroja
func razrediLedaJa(po led.Postaja) []RazredLedaJa {
	out := make([]RazredLedaJa, len(led.Razredi))
	for i, r := range led.Razredi {
		out[i].State = r.Naziv
		if i > 0 {
			out[i].FromFDD = po.Granice[i-1]
		}
		if i < len(po.Granice) {
			out[i].ToFDD = new(po.Granice[i])
		}
	}
	return out
}

func datumLedaJa(t time.Time) string { return t.Format("2006-01-02") }

func postotak(v float64) int { return int(math.Round(v * 100)) }
