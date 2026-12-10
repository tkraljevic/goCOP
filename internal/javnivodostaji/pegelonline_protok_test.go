package javnivodostaji

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Brojevi su izmišljeni.

const (
	putPegelOnline = "www.pegelonline.wsv.de/webservices/rest-api/v2/stations/"
	putEHYD        = "gis.lfrz.gv.at/api/geodata/i000501/ogc/features/v1/collections/i000501:pegel_aktuell/items/"
	vodostajiProbe = `[{"timestamp":"2026-10-30T06:00:00+01:00","value":300},{"timestamp":"2026-10-30T07:00:00+01:00","value":310}]`
)

// Njemačka letva: protok iz niza Q iste postaje, samo s punog sata, uz
// vodostaj istog sata.
func TestPegelOnlineProtokIzNizaQ(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	protoci := `[{"timestamp":"2026-10-30T06:00:00+01:00","value":1000.5},{"timestamp":"2026-10-30T06:15:00+01:00","value":1999},{"timestamp":"2026-10-30T07:00:00+01:00","value":1010},{"timestamp":"2026-10-30T08:00:00+01:00","value":1020}]`
	c, p := klijentIz(stranice(map[string]string{
		putPegelOnline + id + "/W/measurements.json": vodostajiProbe,
		putPegelOnline + id + "/Q/measurements.json": protoci,
	}))
	r, err := PegelOnline{Client: c}.Ocitanja(context.Background(), AdresaPegelOnline(id))
	if err != nil || len(r) != 2 {
		t.Fatalf("redci: %+v %v", r, err)
	}
	if r[0].FlowM3s == nil || *r[0].FlowM3s != 1000.5 || r[1].FlowM3s == nil || *r[1].FlowM3s != 1010 {
		t.Fatalf("protok: %+v", r)
	}
	if r[0].FlowMetoda != models.FlowMethodKrivulja || r[0].FlowBiljeska != biljeskaPegelOnline {
		t.Errorf("oznaka protoka: %q %q", r[0].FlowMetoda, r[0].FlowBiljeska)
	}
	if z := p.zahtjevi(); len(z) != 2 || z[1] != "GET "+AdresaProtokaPegelOnline(id) {
		t.Errorf("zahtjevi %v", z)
	}
}

// Postaja bez niza Q (404) i neispravan niz ostavljaju vodostaj bez protoka.
func TestPegelOnlineBezProtoka(t *testing.T) {
	const id = "11111111-2222-4333-8444-666666666666"
	for ime, stranicaQ := range map[string]*string{"404": nil, "kriv JSON": ptr(`{`)} {
		m := map[string]string{putPegelOnline + id + "/W/measurements.json": vodostajiProbe}
		if stranicaQ != nil {
			m[putPegelOnline+id+"/Q/measurements.json"] = *stranicaQ
		}
		c, _ := klijentIz(stranice(m))
		r, err := PegelOnline{Client: c}.Ocitanja(context.Background(), AdresaPegelOnline(id))
		if err != nil || len(r) != 2 || r[0].FlowM3s != nil || r[1].FlowM3s != nil || r[0].FlowBiljeska != "" {
			t.Errorf("%s: %+v %v", ime, r, err)
		}
	}
}

// Austrijska letva: protok iz eHYD-a, samo kad je zadnja vrijednost s punog
// sata koji vodostaj ima; četvrt sata, sat bez vodostaja i kvar eHYD-a ne
// daju ništa, a PEGELONLINE se za Q ne pita.
func TestPegelOnlineProtokIzEHYD(t *testing.T) {
	const id = "35846b8b-e589-4654-9eb5-a650048f8468"
	hzb := hzbZaPegelOnline[id]
	ehyd := func(kad string) string {
		return `{"type":"FeatureCollection","features":[{"properties":{"hzbnr":` + hzb +
			`,"parameter":"Q","einheit":"m³/s","wert":1234.5,"zeitpunkt":"` + kad + `"}}]}`
	}
	slucajevi := []struct {
		ime      string
		stranica *string
		protok   []*float64
	}{
		{"puni sat", ptr(ehyd("2026-10-30T07:00:00+01:00")), []*float64{nil, floatPtr(1234.5)}},
		{"četvrt sata", ptr(ehyd("2026-10-30T07:15:00+01:00")), []*float64{nil, nil}},
		{"sat bez vodostaja", ptr(ehyd("2026-10-30T08:00:00+01:00")), []*float64{nil, nil}},
		{"eHYD ne odgovara", nil, []*float64{nil, nil}},
	}
	for _, s := range slucajevi {
		m := map[string]string{putPegelOnline + id + "/W/measurements.json": vodostajiProbe}
		if s.stranica != nil {
			m[putEHYD+hzb] = *s.stranica
		}
		c, p := klijentIz(stranice(m))
		r, err := PegelOnline{Client: c}.Ocitanja(context.Background(), AdresaPegelOnline(id))
		if err != nil || len(r) != 2 {
			t.Fatalf("%s: %+v %v", s.ime, r, err)
		}
		for i, ocekivano := range s.protok {
			switch {
			case ocekivano == nil && r[i].FlowM3s != nil:
				t.Errorf("%s: sat %d ima protok %v", s.ime, i, *r[i].FlowM3s)
			case ocekivano != nil && (r[i].FlowM3s == nil || *r[i].FlowM3s != *ocekivano || r[i].FlowBiljeska != biljeskaEHYD):
				t.Errorf("%s: sat %d: %+v", s.ime, i, r[i])
			}
		}
		if z := p.zahtjevi(); len(z) != 2 || z[1] != "GET "+AdresaEHYD(hzb) {
			t.Errorf("%s: zahtjevi %v", s.ime, z)
		}
	}
}

// Negativan protok i vrijednost izvan punog sata ne ulaze.
func TestCitajProtokPegelOnline(t *testing.T) {
	r := CitajProtokPegelOnline([]byte(`[{"timestamp":"2026-10-30T06:00:00+01:00","value":-1},{"timestamp":"2026-10-30T06:00:30+01:00","value":5},{"timestamp":"x","value":5},{"timestamp":"2026-10-30T07:00:00Z","value":7}]`))
	if len(r) != 1 || *r[0].FlowM3s != 7 {
		t.Errorf("redci %+v", r)
	}
}

func ptr(s string) *string { return &s }
