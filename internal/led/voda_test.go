package led

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

// sVodom dodaje danima redom jutarnju temperaturu vode; NaN znači da je
// toga dana nema.
func sVodom(dani []Dan, voda ...float64) []Dan {
	for i, v := range voda {
		if !math.IsNaN(v) {
			dani[i].Voda = &Voda{Temp: v, Kad: dani[i].Datum.Add(7 * time.Hour), Izvor: "upis na letvi"}
		}
	}
	return dani
}

// Voda toplija od 1 °C dva jutra zaredom drži zbroj na nuli, a zbrajanje
// teče dalje: kad se voda ohladi, zbroj raste od nule, bez novog niza od
// tri hladna dana. Jedno toplo jutro ili jutro bez mjerenja ne drži.
func TestVodaDrziZbroj(t *testing.T) {
	nema := math.NaN()
	dani := sVodom(niz(dan(2026, time.January, 1), -2, -2, -2, -2, -2, -2, -2),
		0.5, 1.5, 1.4, 1.2, 0.8, nema, 0.6)
	zeli := []float64{2, 4, 0, 0, 2, 4, 6}
	for i, f := range FDD(dani) {
		if f != zeli[i] {
			t.Errorf("dan %d: zbroj %v, želim %v", i+1, f, zeli[i])
		}
	}
	if DrziVoda(dani, 1) || !DrziVoda(dani, 2) || !DrziVoda(dani, 3) || DrziVoda(dani, 4) {
		t.Error("drži tek drugo toplo jutro zaredom i pušta prvo hladno")
	}

	praznine := sVodom(niz(dan(2026, time.January, 1), -2, -2, -2, -2), 1.5, nema, 1.5, 0.9)
	if f := FDD(praznine); f[3] != 8 {
		t.Errorf("toplo jutro između praznina ne drži: %v", f)
	}
}

// Od mjerenja istoga dana uzima se izvor s prednošću, a od njegovih
// mjerenja ono najbliže 7 h; nemoguće temperature se preskaču.
func TestDnevnaVoda(t *testing.T) {
	u := func(d, h int) time.Time { return time.Date(2026, time.January, d, h, 0, 0, 0, zagreb) }
	v := DnevnaVoda([]MjerenjeVode{
		{Kad: u(5, 7), Temp: 2.0, Rang: RangHIS2000, Izvor: "HIS2000"},
		{Kad: u(5, 12), Temp: 1.0, Rang: RangUpis, Izvor: "upis na letvi"},
		{Kad: u(5, 8), Temp: 0.4, Rang: RangUpis, Izvor: "upis na letvi"},
		{Kad: u(6, 7), Temp: 45, Rang: RangTelemetrija, Izvor: "telemetrija"},
		{Kad: u(6, 9), Temp: 0.2, Rang: RangSusjed, Izvor: "Dalj, upis na letvi"},
		{Kad: u(7, 7), Temp: 6553.5, Rang: RangTelemetrija, Izvor: "telemetrija"},
	}, zagreb)
	if len(v) != 2 {
		t.Fatalf("dana s vodom %d: %+v", len(v), v)
	}
	if d := v["2026-01-05"]; d.Temp != 0.4 || d.Izvor != "upis na letvi" || !d.Kad.Equal(u(5, 8)) {
		t.Errorf("5. 1.: %+v", d)
	}
	if d := v["2026-01-06"]; d.Temp != 0.2 || d.Izvor != "Dalj, upis na letvi" {
		t.Errorf("6. 1.: neispravna telemetrija mora ustupiti susjedu: %+v", d)
	}
	for _, tc := range []struct {
		t  float64
		ok bool
	}{{-0.5, true}, {-0.6, false}, {35, true}, {35.1, false}} {
		if IspravnaVoda(tc.t) != tc.ok {
			t.Errorf("IspravnaVoda(%v)", tc.t)
		}
	}
}

// Stanje pokazuje jutrošnju vodu ili, dok je nema, jučerašnju; starija
// ne vrijedi.
func TestZadnjaVoda(t *testing.T) {
	nema := math.NaN()
	dani := sVodom(niz(dan(2026, time.January, 1), -1, -1, -1, -1), 3, nema, nema, 2)
	if zadnjaVoda(dani, 0).Temp != 3 || zadnjaVoda(dani, 1).Temp != 3 || zadnjaVoda(dani, 2) != nil || zadnjaVoda(dani, 3).Temp != 2 {
		t.Error("voda najviše od jučer")
	}
}

// Izvor dodaje vodu danima postaje; greška čitanja vode procjenu ne
// zaustavlja nego se zabilježi, a zbroj računa samo zrak.
func TestIzvorSVodom(t *testing.T) {
	sada := time.Date(2026, time.January, 18, 9, 0, 0, 0, zagreb)
	sati := map[int64]float64{}
	pocetak := dan(2025, time.December, 26)
	for i, temp := range batina2026 {
		for h := range 24 {
			sati[pocetak.AddDate(0, 0, i).Add(time.Duration(h)*time.Hour).Unix()/3600] = temp
		}
	}
	temperature := func(int64, int64) (map[string]map[int64]float64, error) {
		return map[string]map[int64]float64{"led-batina": sati}, nil
	}
	var pitano []Postaja
	iz := &Izvor{Postavke: ZadanePostavke, Lokacija: zagreb, Sada: func() time.Time { return sada }, Temperature: temperature,
		TemperatureVode: func(p []Postaja, _ time.Time) (map[string][]MjerenjeVode, error) {
			pitano = p
			return map[string][]MjerenjeVode{"batina": {
				{Kad: dan(2026, time.January, 17).Add(7 * time.Hour), Temp: 1.8, Rang: RangHIS2000, Izvor: "HIS2000"},
				{Kad: dan(2026, time.January, 18).Add(7 * time.Hour), Temp: 1.6, Rang: RangHIS2000, Izvor: "HIS2000"},
			}}, nil
		}}
	st, err := iz.Stanja()
	if err != nil {
		t.Fatal(err)
	}
	if len(pitano) != len(ZadanePostavke().Postaje) {
		t.Errorf("pitao za %d postaja", len(pitano))
	}
	b := stanjeZa(t, st, "batina")
	if b.Voda == nil || b.Voda.Temp != 1.6 || !b.DrziVoda || b.FDD != 0 {
		t.Errorf("Batina s toplom vodom: voda %+v, drži %v, zbroj %v", b.Voda, b.DrziVoda, b.FDD)
	}

	var javljeno string
	iz.TemperatureVode = func([]Postaja, time.Time) (map[string][]MjerenjeVode, error) { return nil, errors.New("arhiva") }
	iz.Javi = func(f string, v ...any) { javljeno = fmt.Sprintf(f, v...) }
	if st, err = iz.Stanja(); err != nil {
		t.Fatal(err)
	}
	if b := stanjeZa(t, st, "batina"); b.Voda != nil || math.Abs(b.FDD-34.1) > 0.05 || javljeno != "led: temperatura vode: arhiva" {
		t.Errorf("bez vode: %+v, javljeno %q", b, javljeno)
	}
}

func stanjeZa(t *testing.T, st []Stanje, kod string) Stanje {
	t.Helper()
	for _, s := range st {
		if s.Postaja.Kod == kod {
			return s
		}
	}
	t.Fatalf("nema postaje %s", kod)
	return Stanje{}
}
