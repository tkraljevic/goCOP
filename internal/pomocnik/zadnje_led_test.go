package pomocnik

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kad je zadnje očitanje letve samo stanje leda (ili vodostaj s ledom),
// get_latest_readings vraća opis leda u polju ice istim riječima kao
// Reading.OpisLeda. Bez leda polje ice ne dolazi, a poredak i pragovi uz
// threshold ostaju isti. Podaci su izmišljeni.
func TestGetLatestReadingsLed(t *testing.T) {
	sad := time.Date(2026, 1, 15, 9, 0, 0, 0, models.Zagreb)
	kad := sad.Add(-2 * time.Hour).UTC()
	stLed := models.Station{ID: uuid.New(), Code: "p-zima", Name: "Zimski Most", Watercourse: "Primjerica",
		Regular: models.Threshold{Cm: new(400)}}
	stOboje := models.Station{ID: uuid.New(), Code: "p-led-cm", Name: "Donji Gaz", Watercourse: "Primjerica",
		Regular: models.Threshold{Cm: new(400)}}
	stBezLeda := models.Station{ID: uuid.New(), Code: "p-cista", Name: "Gornji Gaz", Watercourse: "Primjerica",
		Regular: models.Threshold{Cm: new(400)}}

	samoLed := models.Reading{
		StationID: stLed.ID.String(), MeasuredAt: kad, Source: models.ReadingSourceManual,
		Led: models.LedLedohod, LedPosto: new(40),
	}
	vodostajSLedom := models.Reading{
		StationID: stOboje.ID.String(), MeasuredAt: kad, Source: models.ReadingSourceManual,
		LevelCm: new(350), Led: models.LedObalni,
	}
	samoVodostaj := models.Reading{
		StationID: stBezLeda.ID.String(), MeasuredAt: kad, Source: models.ReadingSourceManual,
		LevelCm: new(380),
	}

	iz := IzvoriOcitanja{
		Letve: lazneLetve{postaje: []models.Station{stLed, stOboje, stBezLeda}},
		Ocitanja: laznaOcitanja{sazeci: []models.GaugeSummary{
			{StationID: stLed.ID.String(), Name: stLed.Name, Latest: &samoLed, Phase: models.PhaseUnknown},
			{StationID: stOboje.ID.String(), Name: stOboje.Name, Latest: &vodostajSLedom, Phase: models.PhaseNormal},
			{StationID: stBezLeda.ID.String(), Name: stBezLeda.Name, Latest: &samoVodostaj, Phase: models.PhaseNormal},
		}},
		Ustroj: ustrojGreska{}, Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}, Sat: func() time.Time { return sad },
	}
	s, err := Novi(Postavke{Alati: AlatiOcitanja(iz), Moduli: iz.Moduli, Zapis: &lazniZapis{}, Sat: iz.Sat})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())

	// 1. Bez threshold: sirovi JSON provjerava polje ice i njegov izostanak bez leda.
	res, err := s.Pozovi(context.Background(), k, "get_latest_readings", json.RawMessage(`{}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var sirovo struct {
		Stations []map[string]any `json:"stations"`
	}
	if err := json.Unmarshal(b, &sirovo); err != nil {
		t.Fatal(err)
	}
	po := map[string]map[string]any{}
	for _, st := range sirovo.Stations {
		po[st["code"].(string)] = st
	}
	if got := po["p-zima"]["ice"]; got != samoLed.OpisLeda() {
		t.Errorf("samo led: ice=%v, želim %q (cijeli zapis: %v)", got, samoLed.OpisLeda(), po["p-zima"])
	}
	if _, ima := po["p-zima"]["level_cm"]; ima {
		t.Errorf("samo led ne smije imati level_cm: %v", po["p-zima"])
	}
	if got := po["p-led-cm"]["ice"]; got != vodostajSLedom.OpisLeda() {
		t.Errorf("vodostaj s ledom: ice=%v, želim %q", got, vodostajSLedom.OpisLeda())
	}
	if _, ima := po["p-cista"]["ice"]; ima {
		t.Errorf("bez leda ne smije imati polje ice: %v", po["p-cista"])
	}

	// 2. Uz threshold=regular: letva sa samo ledom nema vodostaja (ide u
	// without_threshold), a poredak i pragovi ostalih ostaju isti.
	zPrag := pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{"threshold":"regular"}`)
	if zPrag.Total != 2 || zPrag.WithoutThreshold != 1 || len(zPrag.OutsideOrder) != 0 {
		t.Fatalf("prema pragu: %+v", zPrag)
	}
	if zPrag.Stations[0].Code != "p-cista" || *zPrag.Stations[0].VsThreshold.MissingCm != 20 ||
		zPrag.Stations[1].Code != "p-led-cm" || *zPrag.Stations[1].VsThreshold.MissingCm != 50 {
		t.Errorf("poredak ili pragovi promijenjeni: %+v", zPrag.Stations)
	}

	// 3. Opis alata spominje polje ice.
	var opis string
	for _, a := range AlatiOcitanja(iz) {
		if a.Ime == "get_latest_readings" {
			opis = a.Opis
		}
	}
	if !strings.Contains(opis, "polje ice") {
		t.Errorf("opis alata get_latest_readings ne spominje polje ice: %q", opis)
	}
}

// Led upisan poslije vodostaja ne nestane kad vodostaj, vrijeme i prag idu iz
// starijeg očitanja: jer najnoviji upis vodostaja nema, jer mu vodostaj ne
// diže stadij ili jer je uređaj označen kao pokvaren. Uz led tada stoji
// njegovo vrijeme, a kad je led iz istog očitanja kao vodostaj, vremena nema.
func TestZadnjiLedUzStarijiVodostaj(t *testing.T) {
	sad := time.Date(2026, 1, 15, 9, 0, 0, 0, models.Zagreb)
	vodostaj := models.Reading{MeasuredAt: sad.Add(-20 * time.Hour), Source: models.ReadingSourceManual, LevelCm: new(430), Led: models.LedObalni}
	uredjaj := models.Reading{MeasuredAt: sad.Add(-time.Hour), Source: models.ReadingSourceAutomatic, LevelCm: new(90)}
	led := models.Reading{MeasuredAt: sad.Add(-2 * time.Hour), Source: models.ReadingSourceManual, Led: models.LedLedohod, LedPosto: new(40)}
	procjena := led
	procjena.LevelCm, procjena.VrstaBiljeske = new(445), models.BiljeskaProcjena
	oznacen := &models.StadijUzKvar{Oznacen: true, Dobro: &vodostaj, Faza: models.PhaseRegular}
	for ime, x := range map[string]struct {
		g   models.GaugeSummary
		ice string
		kad *models.Reading
	}{
		"zadnji upis bez vodostaja":     {models.GaugeSummary{Latest: &vodostaj, BezVodostaja: &led}, led.OpisLeda(), &led},
		"zadnji vodostaj je procjena":   {models.GaugeSummary{Latest: &vodostaj, IzvanStadija: &procjena}, led.OpisLeda(), &led},
		"uređaj u kvaru, led poslije":   {models.GaugeSummary{Latest: &led, Kvar: oznacen}, led.OpisLeda(), &led},
		"uređaj u kvaru, led uz dobro":  {models.GaugeSummary{Latest: &uredjaj, Kvar: oznacen}, vodostaj.OpisLeda(), nil},
		"vodostaj i led istog očitanja": {models.GaugeSummary{Latest: &vodostaj}, vodostaj.OpisLeda(), nil},
	} {
		z := IzvoriOcitanja{}.zadnjeUzKvar(context.Background(), letvaUzSazetak{g: x.g}, sad)
		if z.Ice != x.ice || (z.IceAt != nil) != (x.kad != nil) || z.IceAt != nil && !z.IceAt.Equal(x.kad.MeasuredAt) {
			t.Errorf("%s: ice=%q, ice_at=%v", ime, z.Ice, z.IceAt)
		}
		if z.LevelCm == nil || *z.LevelCm != 430 || !z.At.Equal(vodostaj.MeasuredAt) {
			t.Errorf("%s: vodostaj %v u %v", ime, z.LevelCm, z.At)
		}
	}
}
