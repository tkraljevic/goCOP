package pomocnik

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// gustaOcitanja vraća za svaku letvu tjedan desetminutnih očitanja s
// protokom i bilješkom, najnovije prvo, kao letva s telemetrijom u obrani.
// Brojevi su izmišljeni.
type gustaOcitanja struct{ Ocitanja }

func (g gustaOcitanja) List(_ context.Context, f repository.ReadingFilter) ([]models.Reading, error) {
	var out []models.Reading
	for kad := f.To.Truncate(10 * time.Minute); !kad.Before(f.From); kad = kad.Add(-10 * time.Minute) {
		out = append(out, models.Reading{StationID: f.StationID, MeasuredAt: kad, LevelCm: new(400 + len(out)%50),
			FlowM3s: new(123.4), FlowMethod: models.FlowMethodKrivulja, Source: models.ReadingSourceImport,
			Origin: "hdv.voda.hr", Note: "izmišljena bilješka uz očitanje"})
	}
	return out, nil
}

// Uredan upit za letvu s desetminutnim očitanjima ne pada na općoj granici:
// get_readings vrati najnovija očitanja koja stanu, truncated i rečenicu
// koliko je izostavljeno i kako do ostalih.
func TestGetReadingsStaneUGranicu(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	iz := o.izvori(nil)
	iz.Ocitanja = gustaOcitanja{iz.Ocitanja}
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiOcitanja(iz)})
	if err != nil {
		t.Fatal(err)
	}
	m := NoviMCP(s, nil, "")
	k := izmisljeni("aanic", vodocuvar())
	for _, ulaz := range []string{`{"station":"p-ravnica"}`, `{"station":"p-ravnica","limit":2000}`} {
		r := m.pozovi(context.Background(), k, "get_readings", json.RawMessage(ulaz))
		odgovor := tekst(t, r)
		if r.IsError || len(odgovor) > najviseBajtovaOcitanja {
			t.Fatalf("%s: greška %v, %d bajtova: %.200s", ulaz, r.IsError, len(odgovor), odgovor)
		}
		var out OdgovorOcitanja
		if err := json.Unmarshal([]byte(odgovor), &out); err != nil {
			t.Fatal(err)
		}
		izostavljeno := out.Total - len(out.Readings)
		if out.Total != 1009 || !out.Truncated || izostavljeno <= 0 || !out.Readings[0].At.Equal(sadOcitanja) {
			t.Errorf("%s: ukupno %d, prikazano %d, skraćeno %v, prvo %v", ulaz, out.Total, len(out.Readings), out.Truncated, out.Readings[0].At)
		}
		zadnje := out.Readings[len(out.Readings)-1].At.Add(-time.Minute).In(models.Zagreb).Format("2006-01-02T15:04")
		for _, zeli := range []string{"Izostavljeno je " + strconv.Itoa(izostavljeno) + " starijih od 1009 očitanja", "to=" + zadnje, "from/to"} {
			if !strings.Contains(out.Note, zeli) {
				t.Errorf("%s: napomena %q nema %q", ulaz, out.Note, zeli)
			}
		}
	}
}

// Odgovor koji stane ostaje cijeli i bez napomene; popis skraćen granicom
// limit dobije istu rečenicu; očitanje koje se ne da zapisati u JSON je
// greška, a ne prazan odgovor.
func TestSkratiNaVelicinu(t *testing.T) {
	kad := time.Date(2026, 3, 10, 8, 0, 0, 0, models.Zagreb)
	out := OdgovorOcitanja{Total: 2, To: kad, Readings: []OcitanjeJa{{At: kad}, {At: kad.Add(-time.Hour)}}}
	if err := skratiNaVelicinu(&out, najviseBajtovaOcitanja); err != nil || out.Truncated || len(out.Readings) != 2 || out.Note != "" {
		t.Errorf("cijeli odgovor: %+v %v", out, err)
	}
	out.Total = 5
	if err := skratiNaVelicinu(&out, najviseBajtovaOcitanja); err != nil || !out.Truncated ||
		!strings.Contains(out.Note, "Izostavljeno je 3 starijih od 5 očitanja; za njih pozovi ponovno s to=2026-03-10T06:59") {
		t.Errorf("skraćen granicom limit: %+v %v", out, err)
	}
	if err := skratiNaVelicinu(&out, 10); err != nil || len(out.Readings) != 0 || !strings.Contains(out.Note, "to=2026-03-10T08:00") {
		t.Errorf("ni jedno ne stane: %+v %v", out, err)
	}
	out = OdgovorOcitanja{Total: 1, Readings: []OcitanjeJa{{At: kad, FlowM3s: new(math.NaN())}}}
	if err := skratiNaVelicinu(&out, najviseBajtovaOcitanja); err == nil {
		t.Error("NaN u protoku bez greške")
	}
	if savjetSuzenja("get_readings") == savjetSuzenja("get_history") || !strings.Contains(savjetSuzenja("get_readings"), "limit") {
		t.Error("savjet za get_readings ne spominje limit")
	}
}
