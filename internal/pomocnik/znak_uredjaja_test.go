package pomocnik

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Brojevi i letve u ovoj provjeri su izmišljeni.

// Popis zadnjih očitanja uz letvu kaže isto što znak na stranici
// Očitanja: kvar uređaja, ispravak na terenu i čekanje ručnog očitanja.
// Letva bez ičega od toga nema rečenicu, a vodomjer ustave nema znak
// kvara ni kad kvar postoji. Letva koja javlja samo protok ima protok.
func TestZadnjaOcitanjaZnakUredjaja(t *testing.T) {
	sad := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	nova := func(sifra string) models.Station {
		return models.Station{ID: uuid.New(), Code: sifra, Name: "Izmišljena " + sifra, Watercourse: "Izmišljena rijeka"}
	}
	kvar, teren, ceka, mirna, ustava := nova("x-kvar"), nova("x-teren"), nova("x-ceka"), nova("x-mirna"), nova("x-ustava")
	protok := nova("x-protok")
	teren.Regular = models.Threshold{Cm: new(400)}
	postaje := []models.Station{protok, kvar, teren, ceka, mirna, ustava}
	q := 218.4
	sazeci := []models.GaugeSummary{{StationID: protok.ID.String(),
		Latest: &models.Reading{MeasuredAt: sad.Add(-time.Hour), FlowM3s: &q, Source: models.ReadingSourceImport}}}
	for _, st := range postaje[1:] {
		g := models.GaugeSummary{StationID: st.ID.String(),
			Latest: &models.Reading{MeasuredAt: sad.Add(-time.Hour), LevelCm: new(120), FlowM3s: &q, Source: models.ReadingSourceImport}}
		if st.Code == "x-ustava" {
			g.Kind = models.StructureKindSluice
		}
		sazeci = append(sazeci, g)
	}
	zaglavljen := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: sad.Add(-30 * time.Hour), Do: sad.Add(-time.Hour), Cm: 87, Traje: true}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: postaje},
		Ocitanja: laznaOcitanja{sazeci: sazeci,
			ispravci: map[string]int{teren.ID.String(): -40, mirna.ID.String(): 3},
			cekanja:  map[string]models.CekanjeRucnog{ceka.ID.String(): {Od: sad.Add(-2 * time.Hour), Stanje: models.CekaDrugoRucno}}},
		Kvarovi: lazniKvarovi{kvar: map[string]*plato.Kvar{"x-kvar": zaglavljen, "x-ustava": zaglavljen}},
		Sat:     func() time.Time { return sad }}
	rez, err := iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	znak := map[string]string{}
	for _, z := range rez.(OdgovorZadnjih).Stations {
		znak[z.Code] = z.DeviceNote
		if z.Code == "x-protok" && (z.FlowM3s == nil || *z.FlowM3s != 218 || z.FlowHow == "" || z.LevelCm != nil) {
			t.Errorf("samo protok: %+v", z)
		}
		if z.Code == "x-mirna" && z.FlowM3s != nil {
			t.Errorf("uz vodostaj bez protoka: %+v", z)
		}
	}
	if !strings.HasPrefix(znak["x-kvar"], znakKvara+" ") || len(znak["x-kvar"]) <= len(znakKvara)+1 {
		t.Errorf("kvar: %q", znak["x-kvar"])
	}
	if want := znakTerena + " Mjerni uređaj pokazuje 40 cm više od ručnog očitanja."; znak["x-teren"] != want {
		t.Errorf("teren: %q", znak["x-teren"])
	}
	if !strings.HasPrefix(znak["x-ceka"], znakCekanja+" Zadnje ručno očitanje dalo je novu razliku") {
		t.Errorf("čeka: %q", znak["x-ceka"])
	}
	if znak["x-mirna"] != "" || znak["x-ustava"] != "" {
		t.Errorf("bez znaka: mirna %q, ustava %q", znak["x-mirna"], znak["x-ustava"])
	}

	// i uz prag: letva u poretku nosi znak terena
	rez, err = iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(`{"threshold":"regular"}`))
	if err != nil {
		t.Fatal(err)
	}
	if st := rez.(OdgovorZadnjih).Stations; len(st) != 1 || st[0].Code != "x-teren" || st[0].DeviceNote != znak["x-teren"] {
		t.Errorf("uz prag: %+v", st)
	}
}
