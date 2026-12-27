package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letva koja javlja samo protok (bez vodostaja) u get_station vraća zadnji
// protok s vremenom i načinom dobivanja, istim nazivima polja kao
// get_latest_readings, bez level_cm. Procijenjen ili krivuljom dobiven
// protok ne smije izgledati kao izmjeren. Letve i brojevi su izmišljeni.
func TestGetStationSamoProtok(t *testing.T) {
	k := izmisljeni("aanic", vodocuvar())
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	// 1. Izmjeren protok (ADCP), uz novije očitanje samo s temperaturom koje
	// nema protok pa ga alat mora preskočiti, te usporedba sa srednjim protokom.
	t.Run("izmjeren protok i srednji protok", func(t *testing.T) {
		o := novaOkolinaOcitanja(t)
		ctx := context.Background()
		if err := o.ocitanja.Create(ctx, admin, &models.Reading{
			StationID: o.tiho.ID.String(), MeasuredAt: sadOcitanja.Add(-2 * time.Hour),
			FlowM3s: new(218.4), FlowMethod: models.FlowMethodADCP, Source: models.ReadingSourceManual,
		}); err != nil {
			t.Fatal(err)
		}
		if err := o.ocitanja.Create(ctx, admin, &models.Reading{
			StationID: o.tiho.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour),
			TempC: new(11.2), Source: models.ReadingSourceManual,
		}); err != nil {
			t.Fatal(err)
		}
		kr := &krajnostiSaSrednjim{srednji: izmisljeniSrednji()}
		s := o.servisSKrajnostima(t, kr)
		raw, err := pozoviJSON(t, s, k, "get_station", `{"station":"p-tiho"}`)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		latest, ok := doc["latest"].(map[string]any)
		if !ok {
			t.Fatalf("očekujem latest za letvu samo s protokom, dobio: %s", raw)
		}
		if _, imaCm := latest["level_cm"]; imaCm {
			t.Errorf("letva bez vodostaja ne smije imati level_cm: %v", latest)
		}
		if latest["flow_m3s"] != float64(218) || latest["flow_how"] != "izmjereno, ADCP" ||
			latest["age_hours"] != float64(2) || latest["stale"] != false || latest["source"] != IzvorRucno {
			t.Errorf("neočekivan latest: %v", latest)
		}
		if at, _ := latest["at"].(string); at == "" {
			t.Errorf("nedostaje vrijeme at u latest: %v", latest)
		}
		if mf, _ := doc["mean_flow"].(map[string]any); mf == nil || !strings.Contains(mf["text"].(string), "218 m³/s") {
			t.Errorf("srednji protok mora usporediti sa sadašnjim protokom: %v", mf)
		}
	})

	// 2. Procijenjen, krivuljom dobiven i rekonstruiran protok nikad ne smiju
	// izgledati kao izmjereni.
	for _, sl := range []struct {
		ime   string
		rd    models.Reading
		zelim string
		mjer  bool
	}{
		{"procjena metodom", models.Reading{FlowM3s: new(45.2), FlowMethod: models.FlowMethodProcjena, Source: models.ReadingSourceManual}, "procjena", false},
		{"iz krivulje", models.Reading{FlowM3s: new(45.2), FlowMethod: models.FlowMethodKrivulja, FlowNote: "krivulja službe", Source: models.ReadingSourceImport}, "iz krivulje (krivulja službe)", false},
		{"procjena vrstom bilješke", models.Reading{FlowM3s: new(45.2), VrstaBiljeske: models.BiljeskaProcjena, Source: models.ReadingSourceManual}, "procjena", false},
		{"rekonstruiran kvalitetom", models.Reading{FlowM3s: new(45.2), Quality: models.QualityReconstructed, Source: models.ReadingSourceImport}, models.QualityLabel(models.QualityReconstructed), false},
		{"prazna metoda i pouzdana kvaliteta", models.Reading{FlowM3s: new(45.2), Source: models.ReadingSourceManual}, "izmjereno", true},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			rd := sl.rd
			rd.StationID = o.tiho.ID.String()
			rd.MeasuredAt = sadOcitanja.Add(-time.Hour)
			if err := o.ocitanja.Create(context.Background(), admin, &rd); err != nil {
				t.Fatal(err)
			}
			s := o.servis(t, nil)
			l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-tiho"}`)
			if l.Latest == nil || l.Latest.FlowM3s == nil || *l.Latest.FlowM3s != 45 || l.Latest.FlowHow != sl.zelim {
				t.Fatalf("%s: latest=%+v, želim flow_how=%q", sl.ime, l.Latest, sl.zelim)
			}
			if !sl.mjer && strings.Contains(strings.ToLower(l.Latest.FlowHow), "izmjer") {
				t.Errorf("%s ne smije izgledati kao izmjeren: %q", sl.ime, l.Latest.FlowHow)
			}
		})
	}

	// 3. Greška čitanja očitanja kad vodostaja nema vraća grešku alata.
	t.Run("greska citanja protoka", func(t *testing.T) {
		o := novaOkolinaOcitanja(t)
		iz := o.izvori(nil)
		errBaza := errors.New("izmišljena greška čitanja")
		iz.Ocitanja = ocitanjaGreskaProtoka{Ocitanja: iz.Ocitanja, err: errBaza}
		if err := iz.sadaIKrajnosti(context.Background(), *o.tiho, &LetvaJa{}); !errors.Is(err, errBaza) {
			t.Errorf("očekujem grešku čitanja protoka, dobio: %v", err)
		}
	})

	// 4. Opis alata get_station i uputa u sjemenkama govore o letvi samo s protokom.
	t.Run("opis alata i uputa", func(t *testing.T) {
		alat := alatGetStation(IzvoriOcitanja{})
		if !strings.Contains(alat.Opis, "flow_m3s") || !strings.Contains(alat.Opis, "flow_how") {
			t.Errorf("opis get_station mora spomenuti protok bez vodostaja: %s", alat.Opis)
		}
		uputa, err := ugradjene.ReadFile("sjemenke/letve-i-ocitanja.md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(uputa), "za letvu\n  koja javlja samo protok") && !strings.Contains(string(uputa), "get_station") {
			t.Errorf("uputa mora opisati get_station za letvu samo s protokom")
		}
		if !strings.Contains(string(uputa), "u `latest` alata `get_station`") {
			t.Errorf("uputa letve-i-ocitanja.md mora navesti da i get_station vraća flow_m3s i flow_how")
		}
	})
}

// ocitanjaGreskaProtoka za List vraća zadanu grešku, a ostalo prosljeđuje.
type ocitanjaGreskaProtoka struct {
	Ocitanja
	err error
}

func (o ocitanjaGreskaProtoka) List(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
	return nil, o.err
}
