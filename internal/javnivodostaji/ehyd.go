// eHYD objavljuje trenutačne hidrološke podatke kao službeni OGC API.
// Za Lavamünd je javno dostupan trenutačni protok. Uvoznik ga dohvaća jednom
// na sat, pa ne gomila svaku 15-minutnu vrijednost koju državni servis prima.
package javnivodostaji

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const PodrijetloEHYD = "ehyd.gv.at"

type EHYD struct {
	Client *Client
	Base   string // zamjenska adresa u testu
}

func (e EHYD) Naziv() string { return PodrijetloEHYD }

func (e EHYD) Prepoznaje(adresa string) bool {
	u, ok := adresaIzvora(adresa, "gis.lfrz.gv.at")
	return ok && strings.Contains(u.Path, "/collections/i000501:pegel_aktuell/items/")
}

func (e EHYD) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	if !e.Prepoznaje(adresa) {
		return nil, fmt.Errorf("adresa nije službeni eHYD zapis aktualne postaje")
	}
	adresa = zaDohvat(adresa, "gis.lfrz.gv.at")
	if e.Base != "" {
		adresa = e.Base
	}
	c := e.Client
	if c == nil {
		c = &Client{}
	}
	b, err := c.dohvati(ctx, adresa)
	if err != nil {
		return nil, err
	}
	return CitajEHYD(b)
}

type ehydDokument struct {
	Features []struct {
		Properties struct {
			Vrijednost json.RawMessage `json:"wert"`
			Jedinica   string          `json:"einheit"`
			Vrijeme    string          `json:"zeitpunkt"`
			Parametar  string          `json:"parameter"`
		} `json:"properties"`
	} `json:"features"`
}

func CitajEHYD(b []byte) ([]Redak, error) {
	var dokument ehydDokument
	if err := json.Unmarshal(b, &dokument); err != nil {
		return nil, fmt.Errorf("eHYD odgovor nije valjan JSON: %w", err)
	}
	if len(dokument.Features) == 0 {
		return nil, fmt.Errorf("eHYD nije vratio postaju")
	}
	p := dokument.Features[0].Properties
	kad, err := time.Parse(time.RFC3339, p.Vrijeme)
	if err != nil {
		return nil, fmt.Errorf("eHYD ima nepoznato vrijeme %q", p.Vrijeme)
	}
	vrijednost, ok := opcionalniBroj(p.Vrijednost)
	if !ok {
		return nil, nil
	}
	r := Redak{Kad: kad.UTC()}
	if err := upisiVrijednostEHYD(&r, p.Parametar, p.Jedinica, vrijednost); err != nil {
		return nil, err
	}
	return []Redak{r}, nil
}

func upisiVrijednostEHYD(r *Redak, parametar, jedinica string, v float64) error {
	p := strings.ToUpper(strings.TrimSpace(parametar))
	j := strings.ToLower(strings.TrimSpace(jedinica))
	switch {
	case p == "Q" && strings.Contains(j, "m³/s"):
		r.FlowM3s = floatPtr(v)
	case (p == "W" || p == "H") && j == "cm":
		r.LevelCm = intPtr(int(v))
	case (p == "T" || p == "TW") && strings.Contains(j, "°c"):
		r.TempC = floatPtr(v)
	default:
		return fmt.Errorf("eHYD parametar %q u jedinici %q još nije podržan", parametar, jedinica)
	}
	return nil
}
