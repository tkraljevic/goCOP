package bp16

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj uređaja koji je u goCOP-u označen kao kriv ne vraća se zapisom
// „Telemetrija”. Prije se vratio: očitanja uklonjenog kao kvar na letvi više
// nema, a ispražnjeno nije zauzimalo trenutak.
func TestUvozBP16NeVracaKriveVodostaje(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	letva, protok := letvaID("vezana-rucno"), 12.5
	for _, rd := range []models.Reading{
		{MeasuredAt: uJutro(1), LevelCm: cm(777)},
		{MeasuredAt: uJutro(2), LevelCm: cm(778), FlowM3s: &protok}, // ostaje, bez vodostaja
		{MeasuredAt: uJutro(3), LevelCm: cm(779)},
		{MeasuredAt: uJutro(7), FlowM3s: &protok}, // ispražnjeno, a zapisa o tome nema
	} {
		rd.StationID, rd.Source, rd.Origin = letva, models.ReadingSourceImport, "PROBNI"
		vecUpisano(t, deps, rd)
	}
	kvar := repository.PraviloKvara{Letva: "vezana-rucno", Od: uJutro(1), Do: uJutro(3)}
	if _, err := deps.Readings.UkloniKvarove(ctx, []repository.PraviloKvara{kvar}, []string{"PROBNI"}, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	trag := func(dan int, polje string) models.OdbacenaVrijednost {
		return models.OdbacenaVrijednost{Letva: "station:" + letva, Kad: uJutro(dan), Polje: polje, Izvor: "PROBNI", Opis: "proba"}
	}
	if err := deps.Readings.ZabiljeziOdbacene(ctx, []models.OdbacenaVrijednost{
		trag(4, models.PoljeSkok), trag(5, models.PoljeVrijeme), trag(6, models.PoljeTemperatura)}); err != nil {
		t.Fatal(err)
	}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":777,"napomena":"Telemetrija"}`,
			`{"id":2,"crpna_stanica":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":778,"stanje_cs":"mirovanje","napomena":"Telemetrija"}`,
			`{"id":3,"crpna_stanica":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":130}`,
			`{"id":4,"crpna_stanica":1,"datum":"2025-06-04","vrijeme":"07:00:00","vodostaj":780,"napomena":"Telemetrija"}`,
			`{"id":5,"crpna_stanica":1,"datum":"2025-06-05","vrijeme":"07:00:00","vodostaj":131,"napomena":"Telemetrija"}`,
			`{"id":6,"crpna_stanica":1,"datum":"2025-06-06","vrijeme":"07:00:00","vodostaj":132,"napomena":"Telemetrija"}`,
			`{"id":7,"crpna_stanica":1,"datum":"2025-06-07","vrijeme":"07:00:00","vodostaj":781,"napomena":"Telemetrija"}`),
	}}
	// 1, 4 i 7 su krivi, od 2 ostaje samo stanje; 3 je upisao čovjek, a 5 i 6
	// nisu odbačeni zbog vodostaja
	rep := dvaputUvezi(t, src, deps)
	if r := redakLetve(t, rep, "CS Vezana (unutarnja strana)"); rep.Krivo != 4 || r.Krivo != 4 || r.Novo.Broj != 3 || rep.Inserted != 4 {
		t.Errorf("%s\n%+v", rep.Summary(), r)
	}
	if !strings.Contains(rep.Summary(), "vodostaja uređaja koji su u goCOP-u označeni kao krivi 4") {
		t.Errorf("sažetak: %s", rep.Summary())
	}
	for i := 0; i < 2; i++ {
		var upisani []int
		for _, rd := range ocitanjaLetve(t, deps, "vezana-rucno") {
			if rd.LevelCm != nil {
				upisani = append(upisani, *rd.LevelCm)
			}
		}
		if len(upisani) != 3 || upisani[0] != 132 || upisani[1] != 131 || upisani[2] != 130 {
			t.Errorf("na letvi su vodostaji %v", upisani)
		}
		// ponovljeni uvoz ne vraća ništa ni ne javlja to kao razliku
		if rep = dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Krivo != 3 || len(rep.Razlike) != 0 {
			t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
		}
	}
}

// Kad se zapisi o odbačenim vodostajima ne mogu pročitati, uvoz staje.
func TestUvozBP16KriviVodostajiSeNeMoguProcitati(t *testing.T) {
	baza, deps := registarLetvi(t)
	if _, err := baza.Exec(`DROP TABLE odbacena_ocitanja`); err != nil {
		t.Fatal(err)
	}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":121,"napomena":"Telemetrija"}`),
	}}
	if rep, err := Run(context.Background(), src, deps); err == nil || rep.Inserted != 0 {
		t.Errorf("uvoz bez zapisa o odbačenom: %s, %v", rep.Summary(), err)
	}
}
