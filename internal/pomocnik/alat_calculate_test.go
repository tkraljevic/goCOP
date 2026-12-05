package pomocnik

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func racunaj(t *testing.T, ulaz string) (OdgovorRacuna, error) {
	t.Helper()
	r, err := calculate(context.Background(), Korisnik{}, json.RawMessage(ulaz))
	if err != nil {
		return OdgovorRacuna{}, err
	}
	return r.(OdgovorRacuna), nil
}

func TestCalculateIzraz(t *testing.T) {
	for izraz, want := range map[string]float64{
		"312 - 276":         36,
		"312 − 276":         36,
		"(312 - 276) / 2":   18,
		"2 + 3 * 4":         14,
		"(2 + 3) * 4":       20,
		"-5 + 2":            -3,
		"+5 - 2":            3,
		"5 - 5":             0,
		",5 + 1":            1.5,
		"- (2 - 7)":         5,
		"3,5 * 2":           7,
		"3.5 × 2":           7,
		"1.234,5 + 0,5":     1235,
		"1.234.567 + 1":     1234568,
		"10 ÷ 4":            2.5,
		"10 : 4":            2.5,
		"0,1 + 0,2":         0.3,
		"300 * 15 %":        45,
		"300 + 15 %":        345,
		"300 - 10 %":        270,
		"15 %":              0.15,
		"(100 + 20) * 50 %": 60,
		"1 / 3":             0.3333333333,
	} {
		r, err := racunaj(t, jsonTekst(t, map[string]string{"expression": izraz}))
		if err != nil || r.Result != want {
			t.Errorf("%s = %v, %v; želi %v", izraz, r.Result, err, want)
		}
	}
}

func TestCalculateRacunUOdgovoru(t *testing.T) {
	r, err := racunaj(t, `{"expression":"1234,5 * 2"}`)
	if err != nil || r.Calculation != "1234,5 * 2 = 2.469" || r.Unit != "" {
		t.Errorf("%+v, %v", r, err)
	}
	r, err = racunaj(t, `{"expression":"0 - 1 / 4"}`)
	if err != nil || r.Calculation != "0 - 1 / 4 = -0,25" {
		t.Errorf("negativan: %q", r.Calculation)
	}
}

func TestCalculatePretvorba(t *testing.T) {
	for _, s := range []struct {
		value    float64
		iz, u    string
		want     float64
		jedinica string
	}{
		{5, "m3/s", "l/s", 5000, "l/s"},
		{250, "l/s", "m³/s", 0.25, "m³/s"},
		{3, "ha", "m2", 30000, "m²"},
		{150, "ha", "km2", 1.5, "km²"},
		{2500000, "m3", "hm3", 2.5, "hm³"},
		{1, "m3", "l", 1000, "l"},
		{36, "km/h", "m/s", 10, "m/s"},
		{2, "dan", "h", 48, "h"},
		{312, "cm", "m", 3.12, "m"},
		{1.5, "km", "mm", 1500000, "mm"},
	} {
		r, err := racunaj(t, jsonTekst(t, map[string]any{"value": s.value, "from": s.iz, "to": s.u}))
		if err != nil || r.Result != s.want || r.Unit != s.jedinica {
			t.Errorf("%v %s → %s: %+v, %v", s.value, s.iz, s.u, r, err)
		}
	}
	r, err := racunaj(t, `{"value":5,"from":"m3/s","to":"l/s"}`)
	if err != nil || r.Calculation != "5 m³/s = 5.000 l/s" {
		t.Errorf("račun pretvorbe: %q", r.Calculation)
	}
}

// Izraz se nikad ne izvršava: sve što nije broj, račun ili zagrada odbija
// se s porukom koja kaže što ne valja.
func TestCalculateGreske(t *testing.T) {
	for ulaz, dio := range map[string]string{
		`{}`:                                                  "Zadaj expression",
		`{"expression":"  "}`:                                 "Zadaj expression",
		`{"expression":"1/0"}`:                                "dijeljenje nulom",
		`{"expression":"(1+2"}`:                               "zagrada nije zatvorena",
		`{"expression":"1+2)"}`:                               "nije broj ni računska radnja",
		`{"expression":"1 +"}`:                                "nedovršen",
		`{"expression":"2 3"}`:                                "Ispravi ga i pozovi ponovno",
		`{"expression":"os.Exit(1)"}`:                         "nije dopušten",
		`{"expression":"sqrt(4)"}`:                            "nije dopušten",
		`{"expression":"1,2,3"}`:                              "više decimalnih zareza",
		`{"expression":"1..2"}`:                               "„1..2” nije broj.",
		`{"expression":"1","value":2}`:                        "ne oboje",
		`{"value":2,"from":"m"}`:                              "trebaju value, from i to",
		`{"value":2,"from":"m3/s","to":"km"}`:                 "nisu ista vrsta",
		`{"value":2,"from":"furlong","to":"m"}`:               "Pozovi ponovno s jednom od njih",
		`{"value":2,"from":"m","to":"lakat"}`:                 "Pozovi ponovno s jednom od njih",
		`{"expression":1}`:                                    "Parametar expression mora biti tekst, a ne broj",
		`{"expression":"` + strings.Repeat("1+", 101) + `1"}`: "dulji od",
		`{"expression":"` + strings.Repeat("(", 21) + "1" + strings.Repeat(")", 21) + `"}`: "zagrada jedna u drugoj",
	} {
		if _, err := racunaj(t, ulaz); err == nil || !strings.Contains(err.Error(), dio) {
			t.Errorf("%s: %v; želi %q", ulaz, err, dio)
		}
	}
}

func TestZaokruzi(t *testing.T) {
	for v, want := range map[float64]float64{
		0: 0, 0.1 + 0.2: 0.3, 1e-320: 1e-320, 123456789.987654321: 123456790, -2.0 / 3: -0.6666666667,
	} {
		if got := zaokruzi(v); got != want {
			t.Errorf("zaokruzi(%v) = %v; želi %v", v, got, want)
		}
	}
	if !math.IsInf(zaokruzi(math.Inf(1)), 1) || !math.IsNaN(zaokruzi(math.NaN())) {
		t.Error("beskonačno i NaN moraju ostati")
	}
}

func TestHrBroj(t *testing.T) {
	for v, want := range map[float64]string{
		0: "0", 36: "36", -36: "-36", 1234567.5: "1.234.567,5", 0.25: "0,25", -0.0000001: "0", 100: "100",
	} {
		if got := hrBroj(v); got != want {
			t.Errorf("hrBroj(%v) = %q; želi %q", v, got, want)
		}
	}
}

func jsonTekst(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
