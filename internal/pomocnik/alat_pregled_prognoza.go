package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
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
		Opis: "Pregled izdanja prognoze za sve letve odjednom, kao tablica stranice Prognoze: tko je i kad izdao, " +
			"za svaku letvu sada i vrijednost na zaslonu za 24, 48, 72 i 96 h (raspon, model, stadij), vrh vala, " +
			"što je upitno i iz koje je inačice računata, te letve bez prognoze. Napomene i upozorenja izdanja su " +
			"jednom na vrhu (notes). Po izboru samo jedna voda, sektor ili branjeno područje; kad se pita za jednu " +
			"rijeku, zadaj vodu. Za jutarnji pregled; pojedinosti jedne letve (satni lanac, dnevni model) daje " +
			"get_forecast. Zadano zadnje izdanje.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + filtriLetava + `,` +
			`"issued_at":{"type":"string","description":"sat izdanja, npr. 2026-03-10T07:00 (naše vrijeme); ` +
			`zadano zadnje izdanje, a sat bez izdanja daje najbliže ranije"}},"additionalProperties":false}`),
		Izvedi: iz.getForecastsSummary,
	}
}

// upitPregleda je ulaz alata get_forecasts_summary
type upitPregleda struct {
	filtarLetava
	IssuedAt string `json:"issued_at"`
}

// OdgovorPregledaPrognoza je odgovor alata get_forecasts_summary
type OdgovorPregledaPrognoza struct {
	Issue IzdanjeJa `json:"issue"`
	// Notes su napomene izdanja za letve u odgovoru, svaka jednom
	Notes           []NapomenaJa      `json:"notes,omitempty"`
	Total           int               `json:"total"`
	Stations        []PrognozaUkratko `json:"stations"`
	WithoutForecast []LetvaBezJa      `json:"stations_without_forecast"`
	Note            string            `json:"note,omitempty"` // napomena uz prazan popis
}

// PrognozaUkratko je jedna letva u pregledu izdanja
type PrognozaUkratko struct {
	Station      LetvaKratko `json:"station"`
	ComputesIn   string      `json:"computes_in,omitempty"`
	NotConnected string      `json:"not_connected,omitempty"`
	NowLevelCm   *float64    `json:"now_level_cm,omitempty"`
	NowFlowM3s   *float64    `json:"now_flow_m3s,omitempty"`
	Screen       []TerminJa  `json:"screen"`
	Peak         *TerminJa   `json:"peak,omitempty"`
	Doubtful     []string    `json:"doubtful,omitempty"`
	Variant      string      `json:"variant,omitempty"`
}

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
	out := OdgovorPregledaPrognoza{Stations: []PrognozaUkratko{}, WithoutForecast: []LetvaBezJa{}}
	var napomene []Napomena
	for i, x := range sve {
		if i == 0 {
			out.Issue = izdanjeJa(x.Izdanje.Izdanje)
			out.WithoutForecast = bezPrognozeFiltrirano(x.Izdanje.BezPrognoze, letve, u.filtarLetava)
		}
		l, ima := letve[x.Letva]
		if !ima || !u.prolazi(l) {
			continue
		}
		out.Stations = append(out.Stations, prognozaUkratko(prognozaLetve{st: &l.st, izd: x.Izdanje}))
		napomene = dodajNapomene(napomene, x.Izdanje.Napomene)
	}
	out.Total = len(out.Stations)
	out.Notes = napomenePregleda(napomene)
	out.Note = napomenaPraznog(out.Total, savjetFiltra)
	return out, nil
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

// prognozaUkratko je letva izdanja kako stoji u retku tablice
func prognozaUkratko(p prognozaLetve) PrognozaUkratko {
	izd := p.izd
	return PrognozaUkratko{Station: letvaKratko(*p.st), ComputesIn: izd.Racuna, NotConnected: izd.Nepovezana,
		NowLevelCm: zaokruzeno(izd.SadaCm), NowFlowM3s: zaokruzeno(izd.SadaQ), Screen: p.zaslon(), Peak: p.vrh(),
		Doubtful: izd.Upitno, Variant: izd.Rezerva}
}

// napomenePregleda: napomene za odgovor, bez polja kad ih nema
func napomenePregleda(n []Napomena) []NapomenaJa {
	if len(n) == 0 {
		return nil
	}
	return napomeneJa(n)
}

// dodajNapomene dodaje napomene koje još nisu na popisu: ista napomena
// izdanja stoji uz svaku letvu na koju se odnosi, a u pregledu ide jednom
func dodajNapomene(popis, nove []Napomena) []Napomena {
	for _, n := range nove {
		if !slices.ContainsFunc(popis, func(x Napomena) bool { return x.Sto == n.Sto }) {
			popis = append(popis, n)
		}
	}
	return popis
}
