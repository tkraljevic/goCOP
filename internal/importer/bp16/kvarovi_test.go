package bp16

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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
			`{"id":6,"crpna_stanica":1,"datum":"2025-06-06","vrijeme":"07:00:00","vodostaj":132,"napomena":"Telemetrija"}`),
	}}
	// 1 i 4 su krivi, od 2 ostaje samo stanje; 3 je upisao čovjek, a 5 i 6
	// nisu odbačeni zbog vodostaja
	rep := dvaputUvezi(t, src, deps)
	if r := redakLetve(t, rep, "CS Vezana (unutarnja strana)"); rep.Krivo != 3 || r.Krivo != 3 || r.Novo.Broj != 3 || rep.Inserted != 4 {
		t.Errorf("%s\n%+v", rep.Summary(), r)
	}
	if !strings.Contains(rep.Summary(), "vodostaja uređaja koji su u goCOP-u označeni kao krivi 3") {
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
		if rep = dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Krivo != 2 || len(rep.Razlike) != 0 {
			t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
		}
	}
}

// Očitanje uređaja bez vodostaja ne znači da je vodostaj kriv: letva za taj
// sat može imati samo temperaturu, kišu, led ili protok. Ispravan vodostaj
// „Telemetrija” tada se upiše. Prije ga je uvoz izostavio kao kriv.
func TestUvozBP16OcitanjeBezVodostajaNijeKvar(t *testing.T) {
	_, deps := registarLetvi(t)
	broj := 2.5
	zapisi := make([]string, 0, 4)
	for i, rd := range []models.Reading{{TempC: &broj}, {RainMm: &broj}, {Led: "stoji"}, {FlowM3s: &broj}} {
		rd.StationID, rd.MeasuredAt, rd.Source, rd.Origin = letvaID("vezana-rucno"), uJutro(i+1), models.ReadingSourceImport, "PROBNI"
		vecUpisano(t, deps, rd)
		zapisi = append(zapisi, fmt.Sprintf(`{"id":%d,"crpna_stanica":1,"datum":"2025-06-0%d","vrijeme":"07:00:00","vodostaj":%d,"napomena":"Telemetrija"}`, i+1, i+1, 121+i))
	}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice":                 raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(zapisi...),
	}}
	rep := dvaputUvezi(t, src, deps)
	if r := redakLetve(t, rep, "CS Vezana (unutarnja strana)"); rep.Krivo != 0 || r.Novo.Broj != 4 || *r.Najmanje != 121 || *r.Najvise != 124 {
		t.Errorf("%s\n%+v", rep.Summary(), r)
	}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 4 || len(rep.Razlike) != 0 {
		t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
	}
}

// Vodostaj uređaja koji je netko obrisao ili ispraznio u obrascu ne vraća se
// zapisom „Telemetrija”, bez obzira na podrijetlo. Prije se vratio, jer o tome
// nema zapisa među odbačenima. Ručni vodostaj iz BP 16 upiše se i tada, a
// očitanje koje vodostaj uređaja nikad nije imalo ne smeta.
func TestUvozBP16NeVracaUklonjeneVodostaje(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	broj := 12.5
	uredjaj, rucno := models.ReadingSourceImport, models.ReadingSourceManual
	for _, p := range []struct {
		dan      int
		izvor    string
		cm       *int
		obrisi   bool   // cijelo očitanje
		isprazni string // vodostaj; očitanje ostaje, s ovim načinom
	}{
		{dan: 1, izvor: uredjaj, cm: cm(771), isprazni: uredjaj},
		{dan: 2, izvor: uredjaj, cm: cm(772), obrisi: true},
		{dan: 3, izvor: models.ReadingSourceAutomatic, cm: cm(773), isprazni: rucno},
		{dan: 4, izvor: uredjaj, cm: cm(774), isprazni: uredjaj, obrisi: true},
		{dan: 5, izvor: uredjaj, cm: cm(775), isprazni: uredjaj},
		{dan: 6, izvor: uredjaj, cm: cm(776), obrisi: true},
		{dan: 7, izvor: rucno, cm: cm(777), obrisi: true},
		{dan: 8, izvor: uredjaj, obrisi: true},
	} {
		vecUpisano(t, deps, models.Reading{StationID: letvaID("vezana-rucno"), MeasuredAt: uJutro(p.dan),
			LevelCm: p.cm, TempC: &broj, Source: p.izvor, Origin: fmt.Sprintf("PROBNI %d", p.dan)})
		rd := ocitanjaLetve(t, deps, "vezana-rucno")[0]
		if p.isprazni != "" {
			rd.LevelCm, rd.Source, rd.Note = nil, p.isprazni, "uređaj u kvaru"
			if err := deps.Readings.Update(ctx, &rd); err != nil {
				t.Fatal(err)
			}
		}
		if p.obrisi {
			if err := deps.Readings.ObrisiKao(ctx, rd.ID, "proba"); err != nil {
				t.Fatal(err)
			}
		}
	}
	zapis := func(dan int, ostalo string) string {
		return fmt.Sprintf(`{"id":%d,"crpna_stanica":1,"datum":"2025-06-0%d","vrijeme":"07:00:00","vodostaj":%d%s}`, dan, dan, 120+dan, ostalo)
	}
	const telemetrija = `,"napomena":"Telemetrija"`
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			zapis(1, telemetrija), zapis(2, telemetrija+`,"stanje_cs":"mirovanje"`), zapis(3, telemetrija), zapis(4, telemetrija),
			zapis(5, ""), zapis(6, ""), zapis(7, telemetrija), zapis(8, telemetrija)),
	}}
	// od 2 ostaje samo stanje, a 5 i 6 je u BP 16 upisao čovjek
	rep := dvaputUvezi(t, src, deps)
	if r := redakLetve(t, rep, "CS Vezana (unutarnja strana)"); rep.Krivo != 4 || r.Krivo != 4 || r.Novo.Broj != 4 || rep.Inserted != 5 {
		t.Errorf("%s\n%+v", rep.Summary(), r)
	}
	var upisani []int
	for _, rd := range ocitanjaLetve(t, deps, "vezana-rucno") {
		if rd.LevelCm != nil {
			upisani = append(upisani, *rd.LevelCm)
		}
	}
	if !slices.Equal(upisani, []int{128, 127, 126, 125}) {
		t.Errorf("na letvi su vodostaji %v", upisani)
	}
	// ponovljeni uvoz ne vraća ništa ni ne javlja to kao razliku
	if rep = dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Krivo != 3 || len(rep.Razlike) != 0 {
		t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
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
