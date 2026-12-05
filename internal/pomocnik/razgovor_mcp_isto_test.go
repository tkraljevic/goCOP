package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Letvica i /mcp za isti poziv daju modelu isti tekst: rezultat s
// current_time, current_day i danom uz vrijeme, a greška s current_time u
// zadnjem retku. Letvica uz grešku piše „Greška: ”, kao sakupljač, a dugi
// rezultat reže na granicu razgovora. AI TRENING skuplja primjere preko
// /mcp, pa model u programu mora čitati isto što je čitao u učenju.
func TestLetvicaIMCPIstiRezultat(t *testing.T) {
	sad := time.Date(2026, 3, 10, 7, 30, 0, 0, time.UTC)
	sat := func() time.Time { return sad }
	dugi := strings.Repeat("ž", najviseZnakovaRezultata+500)
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}, Zapis: &lazniZapis{},
		Sat: sat, Alati: []Alat{
			{Ime: "get_readings", Opis: "probni alat", Modul: models.ModuleReadings, SamoCita: true, Ulaz: []byte(`{"type":"object"}`),
				Izvedi: func(_ context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
					var u struct{ Station string }
					_ = json.Unmarshal(ulaz, &u) // bez ispravnog ulaza station je prazan, a to je slučaj „nedostaje parametar”
					switch u.Station {
					case "":
						return nil, errors.New("nedostaje parametar station")
					case "dugi":
						return map[string]string{"tekst": dugi}, nil
					}
					return map[string]any{"station": u.Station, "level_cm": 312, "at": sad.Add(-time.Hour)}, nil
				}},
			alatModula("get_node_status", models.ModuleAdmin, new(int)),
		}})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	m := NoviMCP(s, nil, "0.0.0-test")
	tijek := &tijekRazgovora{r: NoviRazgovor(s, &lazniModel{}, sat), k: k, vidjeno: map[string]bool{}}
	ctx := context.Background()

	for _, c := range []struct{ opis, ime, ulaz string }{
		{"uspjeh s vremenom", "get_readings", `{"station":"Probna"}`},
		{"nedostaje parametar", "get_readings", `{}`},
		{"alat izvan modula", "get_node_status", `{}`},
		{"nepoznat alat", "get_nepostojeci", `{}`},
		{"dugi rezultat", "get_readings", `{"station":"dugi"}`},
	} {
		r := m.pozovi(ctx, k, c.ime, json.RawMessage(c.ulaz))
		naMCP := tekst(t, r)
		if r.IsError {
			naMCP = "Greška: " + naMCP
		}
		if c.opis == "dugi rezultat" {
			naMCP = skratiRezultat(naMCP, najviseZnakovaRezultata)
		}
		tijek.procitano = 0
		if got := tijek.izvedi(ctx, poziv("1", c.ime, c.ulaz)); got != naMCP {
			t.Errorf("%s:\nLetvica %.300q\n/mcp    %.300q", c.opis, got, naMCP)
		}
	}
	// provjera da usporedba nešto znači: oba nose sadašnji trenutak
	if got := tijek.izvedi(ctx, poziv("1", "get_readings", `{"station":"Probna"}`)); !strings.Contains(got, `"current_time":"2026-03-10T08:30:00+01:00"`) ||
		!strings.Contains(got, `"current_day"`) || !strings.Contains(got, `"day"`) {
		t.Errorf("rezultat bez sadašnjeg trenutka i dana: %s", got)
	}
	if got := tijek.izvedi(ctx, poziv("1", "get_readings", `{}`)); !strings.HasSuffix(got, "\ncurrent_time: 2026-03-10T08:30:00+01:00") {
		t.Errorf("greška bez current_time: %q", got)
	}
}
