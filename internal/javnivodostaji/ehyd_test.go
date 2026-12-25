package javnivodostaji

import (
	"testing"
	"time"
)

func TestCitajEHYDProtok(t *testing.T) {
	b := []byte(`{"features":[{"properties":{"wert":14.0,"einheit":"m³/s","zeitpunkt":"2026-09-21T10:45:00+02:00","parameter":"Q"}}]}`)
	r, err := CitajEHYD(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != 1 || r[0].FlowM3s == nil || *r[0].FlowM3s != 14 || r[0].LevelCm != nil {
		t.Fatalf("redak: %+v", r)
	}
	if !r[0].Kad.Equal(time.Date(2026, 9, 21, 8, 45, 0, 0, time.UTC)) {
		t.Errorf("vrijeme: %v", r[0].Kad)
	}
}

func TestEHYDPrepoznajeSluzbeniOGC(t *testing.T) {
	a := "https://gis.lfrz.gv.at/api/geodata/i000501/ogc/features/v1/collections/i000501:pegel_aktuell/items/pegel_aktuell.213173?f=json"
	if !(EHYD{}).Prepoznaje(a) {
		t.Error("službeni OGC zapis nije prepoznat")
	}
}

// Prazna vrijednost (bez polja, null ili prazan tekst) u eHYD odgovoru mora
// se preskočiti umjesto da se upiše kao 0; prava nula ostaje 0.
func TestCitajEHYDPraznaVrijednostINula(t *testing.T) {
	for _, s := range []struct {
		ime, json string
	}{
		{"bez vrijednosti", `{"features":[{"properties":{"einheit":"m³/s","zeitpunkt":"2026-09-21T10:00:00+02:00","parameter":"Q"}}]}`},
		{"null", `{"features":[{"properties":{"wert":null,"einheit":"cm","zeitpunkt":"2026-09-21T10:00:00+02:00","parameter":"W"}}]}`},
		{"prazan tekst", `{"features":[{"properties":{"wert":"","einheit":"cm","zeitpunkt":"2026-09-21T10:00:00+02:00","parameter":"W"}}]}`},
	} {
		r, err := CitajEHYD([]byte(s.json))
		if err != nil {
			t.Errorf("%s: neočekivana greška: %v", s.ime, err)
		}
		if len(r) != 0 {
			t.Errorf("%s: redak bez vrijednosti nije preskočen: %+v", s.ime, r)
		}
	}

	// Prava nula ostaje nula
	r, err := CitajEHYD([]byte(`{"features":[{"properties":{"wert":0,"einheit":"cm","zeitpunkt":"2026-09-21T10:00:00+02:00","parameter":"W"}}]}`))
	if err != nil || len(r) != 1 || r[0].LevelCm == nil || *r[0].LevelCm != 0 {
		t.Errorf("prava nula (vodostaj): %+v %v", r, err)
	}
	r, err = CitajEHYD([]byte(`{"features":[{"properties":{"wert":0.0,"einheit":"m³/s","zeitpunkt":"2026-09-21T10:00:00+02:00","parameter":"Q"}}]}`))
	if err != nil || len(r) != 1 || r[0].FlowM3s == nil || *r[0].FlowM3s != 0 {
		t.Errorf("prava nula (protok): %+v %v", r, err)
	}
}
