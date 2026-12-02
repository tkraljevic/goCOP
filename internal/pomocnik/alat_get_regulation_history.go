package pomocnik

import (
	"context"
	"encoding/json"

	"gocop/internal/service"
)

func alatGetRegulationHistory(iz IzvoriPropisa) Alat {
	return Alat{
		Ime: "get_regulation_history",
		Opis: "Stanja i izmjene jednog propisa kao stranica Stanja i izmjene: izvorni tekst i svaka učitana izmjena " +
			"s izdanjem NN, danom objave i stupanja na snagu i što mijenja („mijenja 13 članaka, dodaje 6”); " +
			"stanja pročišćenog teksta s datumima, koje je potvrđeno i koje je zadano; izmjene koje Narodne novine " +
			"navode, a nisu učitane; odredbe koje nisu povezane s člankom. Uz dan kaže koje je stanje tada vrijedilo.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"regulation":{"type":"string","description":"adresa, naziv ili izdanje propisa, npr. zakon-o-vodama"},` +
			`"date":{"type":"string","description":"dan za koji se traži stanje koje je tada vrijedilo, npr. 2022-03-15"}},` +
			`"required":["regulation"],"additionalProperties":false}`),
		Izvedi: iz.getRegulationHistory,
	}
}

// OdgovorPovijestiPropisa je odgovor alata get_regulation_history
type OdgovorPovijestiPropisa struct {
	Regulation  PropisUkratko     `json:"regulation"`
	Acts        []AktPropisaJa    `json:"acts"`
	States      []StanjePropisaJa `json:"states"`
	Default     string            `json:"default_state"`
	NotLoaded   []string          `json:"amendments_not_loaded,omitempty"`
	Unlinked    []NepovezanaJa    `json:"unlinked_provisions,omitempty"`
	Date        string            `json:"date,omitempty"`
	DateMessage string            `json:"date_message,omitempty"`
	OnDate      *StanjePropisaJa  `json:"state_on_date,omitempty"`
	Official    string            `json:"official_text"`
	Explained   string            `json:"how_to_read"`
}

// AktPropisaJa je izvorni tekst ili izmjena kako je objavljena u NN
type AktPropisaJa struct {
	NN            string `json:"published_in"`
	Name          string `json:"name"`
	Original      bool   `json:"original,omitempty"`
	Published     string `json:"published"`
	InForceFrom   string `json:"in_force_from,omitempty"`
	NotYetInForce bool   `json:"not_yet_in_force,omitempty"`
	What          string `json:"what,omitempty"`
	Link          string `json:"link"`
	NNLink        string `json:"nn_link,omitempty"`
}

// StanjePropisaJa je jedno stanje teksta propisa
type StanjePropisaJa struct {
	Key               string `json:"key"`
	Label             string `json:"label"`
	Original          bool   `json:"original,omitempty"`
	From              string `json:"from,omitempty"`
	To                string `json:"to,omitempty"`
	Confirmed         bool   `json:"confirmed"`
	Default           bool   `json:"default,omitempty"`
	NotYetInForce     bool   `json:"not_yet_in_force,omitempty"`
	ConfirmedArticles int    `json:"confirmed_articles,omitempty"`
	TotalArticles     int    `json:"articles_changed,omitempty"`
	Link              string `json:"link"`
}

// NepovezanaJa je izmjena s odredbama koje nisu povezane s člankom
type NepovezanaJa struct {
	NN    string `json:"nn"`
	Count int    `json:"count"`
	Link  string `json:"link"`
}

func (iz IzvoriPropisa) getRegulationHistory(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Regulation string `json:"regulation"`
		Date       string `json:"date"`
	}
	if err := procitajUlaz("get_regulation_history", ulaz, &u); err != nil {
		return nil, err
	}
	dan, err := danUpisa(u.Date)
	if err != nil {
		return nil, err
	}
	adresa, err := iz.nadjiPropis(ctx, u.Regulation)
	if err != nil {
		return nil, err
	}
	ss, err := iz.Propisi.Stanja(ctx, adresa, dan)
	if err != nil {
		return nil, err
	}
	st, err := iz.Propisi.PropisUStanju(ctx, adresa, service.IzborStanja{})
	if err != nil {
		return nil, err
	}
	p := ss.Propis
	out := OdgovorPovijestiPropisa{Regulation: propisUkratko(p.Naziv, p.Adresa, p.Izdanje(), p.NN), Date: dan, DateMessage: ss.DanPoruka, Official: napomenaSluzbeni,
		Explained: "Stanje je tekst propisa nakon izmjena navedenih u oznaci (npr. NN 66/19, 84/21). Pročišćeni tekst " +
			"čitatelji vide tek kad administrator potvrdi sve članke izmjene (confirmed); dotad stranica pokazuje " +
			"prethodno stanje s oznakama „mijenjan NN …”. default_state je stanje koje stranica i get_regulation_part " +
			"pokazuju bez izbora. amendments_not_loaded su izmjene koje navode Narodne novine, a nema ih u programu: " +
			"njihov sadržaj ne znaš."}
	out.Acts = aktiJa(ss.Akti)
	out.States, out.Default = stanjaJa(ss.Stanja)
	if ss.DanStanje != nil {
		s := stanjeJa(*ss.DanStanje)
		out.OnDate = &s
	}
	for _, nn := range st.Neucitane {
		out.NotLoaded = append(out.NotLoaded, nn.Kratko())
	}
	for _, n := range st.NepovezaneIzmjene {
		out.Unlinked = append(out.Unlinked, NepovezanaJa{NN: n.NN.Kratko(), Count: n.Broj, Link: n.Poveznica})
	}
	return out, nil
}

// aktiJa su izvorni tekst i izmjene kako su objavljeni
func aktiJa(akti []service.AktUStanjima) []AktPropisaJa {
	out := []AktPropisaJa{}
	for _, a := range akti {
		out = append(out, AktPropisaJa{NN: a.Izdanje, Name: a.Naziv, Original: a.Izvorni, Published: a.Objava,
			InForceFrom: a.Od, NotYetInForce: a.JosNe, What: a.Opis, Link: a.Poveznica, NNLink: a.PoveznicaNN})
	}
	return out
}

// stanjaJa su stanja teksta i natpis zadanog
func stanjaJa(opcije []service.OpcijaStanja) ([]StanjePropisaJa, string) {
	out, zadano := []StanjePropisaJa{}, ""
	for _, o := range opcije {
		out = append(out, stanjeJa(o))
		if o.Zadano {
			zadano = o.Natpis
		}
	}
	return out, zadano
}

func stanjeJa(o service.OpcijaStanja) StanjePropisaJa {
	return StanjePropisaJa{Key: o.Kljuc, Label: o.Natpis, Original: o.Izvorni, From: o.Od, To: o.Do, Confirmed: o.Potvrdeno,
		Default: o.Zadano, NotYetInForce: o.JosNeVrijedi, ConfirmedArticles: o.Potvrdjeno, TotalArticles: o.Ukupno,
		Link: o.Poveznica}
}
