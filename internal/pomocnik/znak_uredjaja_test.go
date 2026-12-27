package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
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
	protok, dno, oznacen := nova("x-protok"), nova("x-dno"), nova("x-oznacen")
	teren.Regular = models.Threshold{Cm: new(400)}
	postaje := []models.Station{protok, kvar, teren, ceka, mirna, ustava, dno, oznacen}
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
	naDnu := *zaglavljen
	naDnu.NaDnu = true
	operater := *zaglavljen
	operater.Oznaka = &plato.Oznaka{ID: "o1", Od: sad.Add(-30 * time.Hour), Razlog: "izmišljeni kvar"}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: postaje},
		Ocitanja: laznaOcitanja{sazeci: sazeci,
			ispravci: map[string]int{teren.ID.String(): -40, mirna.ID.String(): 3},
			cekanja:  map[string]models.CekanjeRucnog{ceka.ID.String(): {Od: sad.Add(-2 * time.Hour), Stanje: models.CekaDrugoRucno}}},
		Kvarovi: lazniKvarovi{kvar: map[string]*plato.Kvar{"x-kvar": zaglavljen, "x-ustava": zaglavljen, "x-dno": &naDnu,
			"x-oznacen": &operater}},
		Sat: func() time.Time { return sad }}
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
	if !strings.HasPrefix(znak["x-kvar"], models.NatpisVjerojatnogKvara+" ") || len(znak["x-kvar"]) <= len(models.NatpisVjerojatnogKvara)+1 {
		t.Errorf("kvar: %q", znak["x-kvar"])
	}
	// rečenica vode ispod dosega već kaže isto što natpis: jedna riječ, bez ponavljanja
	if z := znak["x-dno"]; !strings.HasPrefix(z, "Mjerenje stoji na 87 cm") || strings.Count(z, "ispod dosega mjernog uređaja") != 1 {
		t.Errorf("dno mjerila: %q", znak["x-dno"])
	}
	if z := znak["x-oznacen"]; !strings.HasPrefix(z, "Mjerni uređaj je u kvaru od ") || strings.Count(z, "u kvaru") != 1 {
		t.Errorf("kvar koji je označio operater: %q", z)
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

// Česti lažni skokovi ulaze u device_note istim riječima kao na stranici
// Očitanja, osim za ustave, crpne stanice i izuzete letve; greška čitanja
// skokova ne smije izgledati kao da je uređaj ispravan.
func TestZadnjaOcitanjaCestiSkokovi(t *testing.T) {
	sad := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	nova := func(sifra string) models.Station {
		return models.Station{ID: uuid.New(), Code: sifra, Name: "Izmišljena " + sifra, Watercourse: "Izmišljena rijeka"}
	}
	skakac, malo, ustava, izuzeta := nova("x-skokovi"), nova("x-malo"), nova("x-ustava"), nova("x-izuzeta")
	postaje := []models.Station{skakac, malo, ustava, izuzeta}
	var sazeci []models.GaugeSummary
	for _, st := range postaje {
		g := models.GaugeSummary{Key: "station:" + st.ID.String(), StationID: st.ID.String(),
			Latest: &models.Reading{MeasuredAt: sad.Add(-time.Hour), LevelCm: new(150), Source: models.ReadingSourceImport}}
		if st.Code == "x-ustava" {
			g.Kind = models.StructureKindSluice
		}
		sazeci = append(sazeci, g)
	}
	skokovi := map[string]int{
		"station:" + skakac.ID.String():  4,
		"station:" + malo.ID.String():    models.CestiSkokovi - 1,
		"station:" + ustava.ID.String():  5,
		"station:" + izuzeta.ID.String(): 5,
	}
	iz := IzvoriOcitanja{
		Letve:    lazneLetve{postaje: postaje},
		Ocitanja: laznaOcitanja{sazeci: sazeci, skokovi: skokovi},
		Kvarovi:  lazniKvarovi{izuzeta: map[string]bool{"x-izuzeta": true}},
		Sat:      func() time.Time { return sad },
	}
	rez, err := iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	znak := map[string]string{}
	for _, z := range rez.(OdgovorZadnjih).Stations {
		znak[z.Code] = z.DeviceNote
	}
	want := "Česti lažni skokovi mjernog uređaja. Broj lažnih skokova u zadnjih 7 dana: 4."
	if znak["x-skokovi"] != want {
		t.Errorf("skokovi = %q, želim %q", znak["x-skokovi"], want)
	}
	for _, sifra := range []string{"x-malo", "x-ustava", "x-izuzeta"} {
		if znak[sifra] != "" {
			t.Errorf("%s ne smije imati znak skokova: %q", sifra, znak[sifra])
		}
	}

	// Greška čitanja skokova: ne smije izgledati kao da je uređaj ispravan
	iz.Ocitanja = laznaOcitanja{sazeci: sazeci, skokoviErr: errors.New("baza zaključana")}
	rez, err = iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range rez.(OdgovorZadnjih).Stations {
		if z.Code == "x-skokovi" || z.Code == "x-malo" {
			if !strings.Contains(z.DeviceNote, "lažni skokovi") || !strings.Contains(z.DeviceNote, "nisu provjereni") {
				t.Errorf("%s uz grešku čitanja: %q", z.Code, z.DeviceNote)
			}
		} else if z.DeviceNote != "" {
			t.Errorf("%s ne smije imati napomenu skokova uz grešku: %q", z.Code, z.DeviceNote)
		}
	}

	// Opis alata get_latest_readings mora spominjati česte lažne skokove
	if opis := alatGetLatestReadings(iz).Opis; !strings.Contains(opis, "česti lažni skokovi") {
		t.Errorf("opis alata ne spominje česte lažne skokove: %q", opis)
	}
}
