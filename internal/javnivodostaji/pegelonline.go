// PEGELONLINE daje službeni REST API s vodostajima u 15-minutnom koraku.
// goCOP uzima stvarno objavljena očitanja na punom satu, jednako kao pri
// gradnji historijskog niza; četvrtine se ne prosječe.
package javnivodostaji

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	PodrijetloPegelOnline = "pegelonline.wsv.de"
	PegelOnlineBase       = "https://www.pegelonline.wsv.de/webservices/rest-api/v2"
)

var rePegelOnline = regexp.MustCompile(`(?i)/stations/([0-9a-f-]{36})/W/measurements\.json$`)

type PegelOnline struct {
	Client *Client
	Base   string // zamjenska adresa u testu

	// zamjenske adrese protoka u testu: niz Q PEGELONLINE-a i zapis eHYD-a
	BaseProtoka, BaseEHYD string
}

func (p PegelOnline) Naziv() string { return PodrijetloPegelOnline }

func (p PegelOnline) Prepoznaje(adresa string) bool { return PostajaPegelOnlineIzAdrese(adresa) != "" }

func AdresaPegelOnline(uuid string) string {
	return PegelOnlineBase + "/stations/" + strings.TrimSpace(uuid) + "/W/measurements.json?start=P2D"
}

func PostajaPegelOnlineIzAdrese(adresa string) string {
	u, ok := adresaIzvora(adresa, "pegelonline.wsv.de")
	if !ok {
		return ""
	}
	m := rePegelOnline.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

func (p PegelOnline) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	uuid := PostajaPegelOnlineIzAdrese(adresa)
	if uuid == "" {
		return nil, fmt.Errorf("PEGELONLINE adresa nema UUID postaje")
	}
	adresa = zaDohvat(adresa, "pegelonline.wsv.de")
	if p.Base != "" {
		adresa = p.Base
	}
	c := p.Client
	if c == nil {
		c = &Client{}
	}
	b, err := c.dohvati(ctx, adresa)
	if err != nil {
		return nil, err
	}
	redci, err := CitajPegelOnline(b)
	if err != nil {
		return nil, err
	}
	return p.protokPegelOnline(ctx, c, uuid, redci), nil
}

type pegelOnlineMjerenje struct {
	Timestamp string          `json:"timestamp"`
	Value     json.RawMessage `json:"value"`
}

func opcionalniBroj(raw json.RawMessage) (float64, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, false
	}
	var v float64
	if err := json.Unmarshal([]byte(s), &v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func puniSat(timestamp string) (time.Time, bool) {
	kad, err := time.Parse(time.RFC3339, timestamp)
	if err != nil || kad.Minute() != 0 || kad.Second() != 0 || kad.Nanosecond() != 0 {
		return time.Time{}, false
	}
	return kad.UTC(), true
}

func CitajPegelOnline(b []byte) ([]Redak, error) {
	var mjerenja []pegelOnlineMjerenje
	if err := json.Unmarshal(b, &mjerenja); err != nil {
		return nil, fmt.Errorf("PEGELONLINE odgovor nije valjan JSON: %w", err)
	}
	poVremenu := make(map[int64]Redak)
	for _, m := range mjerenja {
		kad, ok := puniSat(m.Timestamp)
		if !ok {
			continue
		}
		v, ok := opcionalniBroj(m.Value)
		if !ok {
			continue
		}
		poVremenu[kad.Unix()] = Redak{Kad: kad, LevelCm: intPtr(int(math.Round(v)))}
	}
	if len(poVremenu) == 0 {
		return nil, fmt.Errorf("PEGELONLINE nije vratio nijedno valjano očitanje na punom satu")
	}
	out := make([]Redak, 0, len(poVremenu))
	for _, r := range poVremenu {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out, nil
}
