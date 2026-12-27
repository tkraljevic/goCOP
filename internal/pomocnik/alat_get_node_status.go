package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"math"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
)

// Razmjena je stanje razmjene ovog računala (peers.Service)
type Razmjena interface {
	Status(ctx context.Context, lan bool) (*peers.Status, error)
}

// IzvoriRacunala su izvori alata get_node_status
type IzvoriRacunala struct {
	Razmjena Razmjena
	// ZadnjeIzdanje je sat zadnjeg izdanja prognoze u bazi prognoza; false
	// kad baze ili izdanja nema, a greška kad se baza ne da pročitati
	ZadnjeIzdanje func() (time.Time, bool, error)
	// Dnevnik je staza dnevnika čvora (gocop.log uz bazu); prazno: nema ga
	Dnevnik string
	Sat     func() time.Time // prazno: time.Now
}

// Napomene uz stanje računala
const (
	bezRazmjene       = "Nijedna razmjena s drugim računalom još nije uspjela."
	bezIzdanja        = "Na ovom računalu nema izdanja prognoze."
	izdanjeNecitljivo = "Zadnje izdanje prognoze trenutačno se ne da pročitati, pa se ne zna kad je izdano."
	samoAdminRacunala = "Stanje ostalih računala u mreži i dnevnik vidi samo globalni administrator."
)

// AlatiRacunala je alat get_node_status: inačica programa, razmjena s
// drugim računalima, zadnje izdanje prognoze i, za administratora, dnevnik
func AlatiRacunala(iz IzvoriRacunala) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	if iz.ZadnjeIzdanje == nil {
		iz.ZadnjeIzdanje = func() (time.Time, bool, error) { return time.Time{}, false, nil }
	}
	return []Alat{{
		Ime: "get_node_status",
		Opis: "Zovi za pitanje radi li ovo računalo kako treba: inačica programa, zadnja uspješna razmjena s drugim " +
			"računalima i koliko zapisa još nije stiglo do njih. Globalni administrator dobiva i stanje svakog " +
			"računala u mreži te greške i upozorenja iz dnevnika za zadnja 24 sata. Kad je izdana prognoza ne " +
			"pitaj ovdje: to je u issue.issued_at alata get_forecasts_summary i get_forecast.",
		Modul: Uvijek, SamoCita: true,
		Ulaz:   json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Izvedi: iz.getNodeStatus,
	}}
}

// StanjeRacunalaJa je odgovor alata get_node_status
type StanjeRacunalaJa struct {
	Computer         string            `json:"computer"`
	Version          string            `json:"version"`
	Build            string            `json:"build,omitempty"`
	LastExchangeAt   *time.Time        `json:"last_exchange_at,omitempty"`
	ExchangeNote     string            `json:"exchange_note,omitempty"`
	ComputersOnline  int               `json:"computers_online"`
	ComputersTotal   int               `json:"computers_total"`
	PendingRecords   int               `json:"pending_records"`
	LastForecastAt   *time.Time        `json:"last_forecast_at,omitempty"`
	ForecastAgeHours *float64          `json:"forecast_age_hours,omitempty"`
	ForecastNote     string            `json:"forecast_note,omitempty"`
	Network          []RacunaloMrezeJa `json:"network,omitempty"`
	Alerts           []string          `json:"alerts,omitempty"`
	Log              *DnevnikJa        `json:"log,omitempty"`
	Note             string            `json:"note,omitempty"`
}

// RacunaloMrezeJa je drugo računalo u mreži, kako ga vidi ovo
type RacunaloMrezeJa struct {
	Name             string     `json:"name"`
	Reachability     string     `json:"reachability"`
	LastExchangeAt   *time.Time `json:"last_exchange_at,omitempty"`
	PendingRecords   int        `json:"pending_records"`
	FailsInRow       int        `json:"fails_in_row,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
	Version          string     `json:"version,omitempty"`
	DifferentVersion bool       `json:"different_version,omitempty"`
	MemberProblem    string     `json:"member_problem,omitempty"`
}

func (iz IzvoriRacunala) getNodeStatus(ctx context.Context, k Korisnik, _ json.RawMessage) (any, error) {
	st, err := iz.Razmjena.Status(ctx, false)
	if err != nil {
		return nil, err
	}
	razmjenarijecima.Popuni(st)
	sad := iz.Sat()
	out := StanjeRacunalaJa{Computer: st.NodeName, Version: st.Program, Build: st.Gradnja, LastExchangeAt: uNaseVrijeme(st.LastOK),
		ComputersOnline: st.Online, ComputersTotal: st.Total}
	if st.LastOK == nil {
		out.ExchangeNote = bezRazmjene
	}
	for _, p := range st.Peers {
		out.PendingRecords = max(out.PendingRecords, p.Backlog)
	}
	iz.dodajIzdanje(&out, sad)
	if !k.Perms.IsGlobalAdmin {
		out.Note = samoAdminRacunala
		return out, nil
	}
	out.Network, out.Alerts = racunalaMreze(st.Peers), upozorenjaBezAdresa(st.Alerts)
	out.Log = citajDnevnik(iz.Dnevnik, sad)
	return out, nil
}

// dodajIzdanje upisuje zadnje izdanje prognoze i koliko je sati staro
func (iz IzvoriRacunala) dodajIzdanje(out *StanjeRacunalaJa, sad time.Time) {
	izdano, ok, err := iz.ZadnjeIzdanje()
	if err != nil {
		log.Printf("pomoćnik: zadnje izdanje prognoze se ne da pročitati: %v", err)
		out.ForecastNote = izdanjeNecitljivo
		return
	}
	if !ok {
		out.ForecastNote = bezIzdanja
		return
	}
	sati := math.Round(sad.Sub(izdano).Hours()*10) / 10
	out.LastForecastAt, out.ForecastAgeHours = uNaseVrijeme(&izdano), &sati
}

// upozorenjaBezAdresa su upozorenja razmjene bez adresa računala
func upozorenjaBezAdresa(upozorenja []string) []string {
	var out []string
	for _, u := range upozorenja {
		out = append(out, bezAdresa(u))
	}
	return out
}

// racunalaMreze su druga računala riječima, s greškom bez tajni i adresa
func racunalaMreze(peerovi []peers.PeerStatus) []RacunaloMrezeJa {
	out := []RacunaloMrezeJa{}
	for _, p := range peerovi {
		out = append(out, RacunaloMrezeJa{Name: cmp.Or(p.Name, p.NodeID), Reachability: dostupnostRijecju(p.Reachability),
			LastExchangeAt: uNaseVrijeme(p.State.LastOK), PendingRecords: p.Backlog, FailsInRow: p.State.Fails,
			LastError: bezAdresa(models.OcistiRedak(p.State.LastError)), Version: p.Program, DifferentVersion: p.RazlicitProgram,
			MemberProblem: p.MemberProblem})
	}
	return out
}

// dostupnostRijecju: online, offline i never riječima
func dostupnostRijecju(d string) string {
	switch d {
	case "online":
		return "na mreži"
	case "offline":
		return "nije na mreži"
	}
	return "još se nije javilo"
}

// uNaseVrijeme je vrijeme u našoj zoni; prazno ostaje prazno
func uNaseVrijeme(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.In(models.Zagreb)
	return &u
}
