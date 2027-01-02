package bp16

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// vecUpisano upisuje očitanje mimo uvoza, kao da je već u goCOP-u
func vecUpisano(t *testing.T, deps Deps, rd models.Reading) {
	t.Helper()
	rd.ID = uuid.New()
	if n, err := deps.Readings.UveziPrekoObjekta(context.Background(), []models.Reading{rd}); err != nil || n != 1 {
		t.Fatalf("upisano %d, %v", n, err)
	}
}

// uJutro je sedam sati po našem vremenu, zadanog dana lipnja 2025.
func uJutro(dan int) time.Time { return time.Date(2025, 6, dan, 7, 0, 0, 0, models.Zagreb).UTC() }

func cm(v int) *int { return &v }

// redakLetve nalazi redak tablice po nazivu u BP16
func redakLetve(t *testing.T, rep Report, naziv string) RedakLetve {
	t.Helper()
	for _, r := range rep.PoLetvi() {
		if r.Naziv == naziv {
			return r
		}
	}
	t.Fatalf("u tablici nema %q: %+v", naziv, rep.PoLetvi())
	return RedakLetve{}
}

// dvaputUvezi izvede pregled pa uvoz i traži da oba kažu isto
func dvaputUvezi(t *testing.T, src Source, deps Deps) Report {
	t.Helper()
	pregled := deps
	pregled.DryRun = true
	suho, err := Run(context.Background(), src, pregled)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), src, deps)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := strings.ReplaceAll(suho.Summary(), "za upis", "upisano"), rep.Summary(); a != b {
		t.Errorf("pregled: %s\nuvoz:    %s", a, b)
	}
	if !slices.Equal(suho.IzvanRasponaZapisi, rep.IzvanRasponaZapisi) {
		t.Errorf("izvan raspona u pregledu %q, u uvozu %q", suho.IzvanRasponaZapisi, rep.IzvanRasponaZapisi)
	}
	if !slices.Equal(suho.RazlikeTrenutka, rep.RazlikeTrenutka) || !slices.Equal(suho.Razlike, rep.Razlike) {
		t.Errorf("razlike u pregledu %q %q, u uvozu %q %q", suho.Razlike, suho.RazlikeTrenutka, rep.Razlike, rep.RazlikeTrenutka)
	}
	return rep
}

// Očitanje koje letva za taj trenutak već ima ne upisuje se drugi put. Prije
// je vodostaj upisan i u goCOP i u BP16 na letvi stajao dvaput.
func TestUvozBP16IstiTrenutakVodomjera(t *testing.T) {
	_, deps := registarLetvi(t)
	letva := db.StableID("station", "budapest")
	if err := deps.Stations.CreateStation(context.Background(), &models.Station{ID: letva, Code: "budapest", Name: "Budapest (HU)"}); err != nil {
		t.Fatal(err)
	}
	for _, rd := range []models.Reading{
		{MeasuredAt: uJutro(1), LevelCm: cm(310), Source: models.ReadingSourceManual},
		{MeasuredAt: uJutro(2), LevelCm: cm(320), Source: models.ReadingSourceImport},
		{MeasuredAt: uJutro(3), LevelCm: cm(330), Source: models.ReadingSourceImport},
		{MeasuredAt: uJutro(5), TempC: new(float64), Source: models.ReadingSourceManual},
	} {
		rd.StationID = letva.String()
		vecUpisano(t, deps, rd)
	}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"ostali_vodostaji": raw(
			`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":311}`,
			`{"id":2,"vodomjer":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":321}`,
			`{"id":3,"vodomjer":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":330,"napomena":"Telemetrija"}`,
			`{"id":4,"vodomjer":1,"datum":"2025-06-04","vrijeme":"07:00:00","vodostaj":340}`,
			`{"id":5,"vodomjer":1,"datum":"2025-06-04","vrijeme":"07:00:00","vodostaj":341}`,
			`{"id":6,"vodomjer":1,"datum":"2025-06-05","vrijeme":"07:00:00","vodostaj":350}`,
			`{"id":7,"vodomjer":1,"datum":"2025-06-06","vrijeme":"07:00:00","vodostaj":99999}`,
			`{"id":8,"vodomjer":1,"datum":"2025-06-06","vrijeme":"07:00:00","vodostaj":360}`),
	}}
	rep := dvaputUvezi(t, src, deps)
	// 1 je već upisan rukom, 3 već ima uređaj, 5 je drugi zapis istog
	// trenutka; ručni 2 ostaje uz uređaj, a krivi 7 ne zauzima mjesto osmom
	r := redakLetve(t, rep, "Dunav - Budapest (HU)")
	if rep.Inserted != 4 || rep.IstiTrenutak != 3 || r.IstiTrenutak != 3 || r.Novo.Broj != 4 || r.Procitano != 8 {
		t.Errorf("%s\n%+v", rep.Summary(), r)
	}
	if !slices.Equal(rep.RazlikeTrenutka, []string{
		"Dunav - Budapest (HU), 1. 6. 2025. 07:00: vodostaj BP16 311, goCOP 310",
		"Dunav - Budapest (HU), 4. 6. 2025. 07:00: vodostaj BP16 341, goCOP 340",
	}) {
		t.Errorf("razlike: %q", rep.RazlikeTrenutka)
	}
	if !strings.Contains(rep.Summary(), "vodostaja za trenutak koji letva već ima 3") {
		t.Errorf("sažetak: %s", rep.Summary())
	}
	if l := ocitanjaLetve(t, deps, "budapest"); len(l) != 8 {
		t.Errorf("na letvi je %d očitanja", len(l))
	}
	// ponovljeni uvoz ne doda ništa, a krivi 7 opet navede
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 4 || rep.IstiTrenutak != 3 || len(rep.IzvanRasponaZapisi) != 1 {
		t.Errorf("ponovljeni uvoz: %s", rep.Summary())
	}
}

// Kad letva jedne strane objekta za taj trenutak već ima očitanje, vodostaj
// te strane se ne upisuje, a stanje, zapornica i druga strana da. Objekt koji
// je za isti trenutak upisan u goCOP-u preskače se cijel.
func TestUvozBP16IstiTrenutakObjekta(t *testing.T) {
	_, deps := registarLetvi(t)
	deps.StvoriObjekte = true
	vecUpisano(t, deps, models.Reading{StationID: letvaID("probna-uzv"), MeasuredAt: uJutro(1), LevelCm: cm(150), Source: models.ReadingSourceManual})
	vecUpisano(t, deps, models.Reading{StationID: letvaID("vezana-rucno"), MeasuredAt: uJutro(1), LevelCm: cm(120), Source: models.ReadingSourceImport})
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"ustave":        raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":121,"napomena":"Telemetrija"}`),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj_uzvodni":155,"vodostaj_nizvodni":90,"zapornica":"z"}`),
	}}
	rep := dvaputUvezi(t, src, deps)
	if rep.Inserted != 1 || rep.IstiTrenutak != 2 || len(rep.RazlikeTrenutka) != 2 {
		t.Errorf("%s, %q", rep.Summary(), rep.RazlikeTrenutka)
	}
	if r := redakLetve(t, rep, "Ustava Probna (uzvodno)"); r.IstiTrenutak != 1 || r.Novo.Broj != 0 {
		t.Errorf("uzvodno: %+v", r)
	}
	if r := redakLetve(t, rep, "Ustava Probna (nizvodno)"); r.IstiTrenutak != 0 || r.Novo.Broj != 1 {
		t.Errorf("nizvodno: %+v", r)
	}
	if l := ocitanjaLetve(t, deps, "probna-uzv"); len(l) != 1 || *l[0].LevelCm != 150 {
		t.Errorf("uzvodna letva: %+v", l)
	}
	// vodostaj koji nije stao na zauzetu letvu ponovljenom uvozu nije razlika
	if rep := dvaputUvezi(t, src, deps); rep.Skipped != 1 || len(rep.Razlike) != 0 {
		t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
	}

	o, err := deps.Structures.GetByCode(context.Background(), "bp16-ustava-probna")
	if err != nil {
		t.Fatal(err)
	}
	vecUpisano(t, deps, models.Reading{StructureID: o.ID.String(), MeasuredAt: uJutro(2), LevelCm: cm(160), Level2Cm: cm(95), Gate: models.GateOpen, Source: models.ReadingSourceManual})
	src.zbirke["vodostaji_na_ustavama"] = raw(
		`{"id":2,"ustava":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj_uzvodni":161,"vodostaj_nizvodni":95,"zapornica":"z"}`,
		`{"id":3,"ustava":1,"datum":"2025-06-03","vrijeme":"07:00:00","zapornica":"z"}`,
		`{"id":4,"ustava":1,"datum":"2025-06-03","vrijeme":"07:00:00","zapornica":"o"}`)
	src.zbirke["vodostaji_na_crpnim_stanicama"] = nil
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 2 || rep.IstiTrenutak != 2 ||
		!slices.Equal(rep.RazlikeTrenutka, []string{"Ustava Probna (uzvodno), 2. 6. 2025. 07:00: vodostaj BP16 161, goCOP 160"}) {
		t.Errorf("objekt upisan u goCOP-u: %s, %q", rep.Summary(), rep.RazlikeTrenutka)
	}
	// drugi zapis iz BP16 za isti trenutak objekta upisuje se i kad dođe poslije
	src.zbirke["vodostaji_na_ustavama"] = raw(`{"id":5,"ustava":1,"datum":"2025-06-03","vrijeme":"07:00:00","zapornica":"do"}`)
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 1 {
		t.Errorf("drugi zapis istog trenutka: %s", rep.Summary())
	}
}

// Javno očitanje koje goCOP čuva samo u arhivi ne vraća se zapisom iste
// telemetrije iz BP16; ručno očitanje istog trenutka se upisuje.
func TestUvozBP16TelemetrijaIzArhive(t *testing.T) {
	baza, deps := registarLetvi(t)
	ctx := context.Background()
	if _, err := baza.Exec(`INSERT INTO zaboravljena_javna (station_id, origin, od, do_) VALUES (?, 'JAVNI', ?, ?)`,
		letvaID("vezana-rucno"), uJutro(1).AddDate(0, 0, -5), uJutro(1).AddDate(0, 0, 5)); err != nil {
		t.Fatal(err)
	}
	if err := repository.UcitajZaboravljeno(ctx, baza); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(ctx, baza); err != nil {
			t.Error(err)
		}
	})
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":121,"napomena":"Telemetrija"}`,
			`{"id":2,"crpna_stanica":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":122}`,
			`{"id":3,"crpna_stanica":1,"datum":"2025-06-20","vrijeme":"07:00:00","vodostaj":123,"napomena":"Telemetrija"}`),
	}}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 2 || rep.IstiTrenutak != 1 || len(rep.RazlikeTrenutka) != 0 {
		t.Errorf("%s, %q", rep.Summary(), rep.RazlikeTrenutka)
	}
}

// Očitanje obrisano u goCOP-u ponovljeni uvoz ne vraća, a ispravak u staroj
// evidenciji ili u goCOP-u ispiše i ništa ne prepiše.
func TestPonovniUvozOcitanjaCuvaRadUGoCOPu(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"ustave":           raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj_uzvodni":150,"zapornica":"z"}`),
		"ostali_vodostaji": raw(
			`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":310}`,
			`{"id":2,"vodomjer":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":320}`),
	}}
	deps.BezLetve = true
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 3 {
		t.Fatalf("prvi uvoz: %s", rep.Summary())
	}
	if err := deps.Readings.Delete(ctx, db.StableID("reading-bp16-vodomjer", "1")); err != nil {
		t.Fatal(err)
	}
	src.zbirke["vodostaji_na_ustavama"] = raw(
		`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj_uzvodni":150,"zapornica":"o","napomena":"brtva"}`)
	src.zbirke["ostali_vodostaji"] = raw(
		`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":310}`,
		`{"id":2,"vodomjer":1,"datum":"2025-06-02","vrijeme":"08:00:00","vodostaj":325}`)
	rep := dvaputUvezi(t, src, deps)
	if rep.Inserted != 0 || rep.Skipped != 2 || rep.Obrisano != 1 || redakLetve(t, rep, "Dunav - Budapest (HU)").Obrisano != 1 {
		t.Errorf("ponovljeni uvoz: %s", rep.Summary())
	}
	if !slices.Equal(rep.Razlike, []string{
		"Ustava Probna, 1. 6. 2025. 07:00: zapornica BP16 otvorena, goCOP zatvorena; napomena BP16 brtva, goCOP –",
		"Dunav - Budapest (HU), 2. 6. 2025. 08:00: vrijeme BP16 2. 6. 2025. 08:00, goCOP 2. 6. 2025. 07:00; vodostaj BP16 325, goCOP 320",
	}) {
		t.Errorf("razlike: %s", strings.Join(rep.Razlike, "\n"))
	}
	if !strings.Contains(rep.Summary(), "obrisano u goCOP-u 1, uvezeno prije, a razlikuje se od BP16 2") {
		t.Errorf("sažetak: %s", rep.Summary())
	}
	if l := ocitanjaLetve(t, deps, "budapest"); len(l) != 1 || *l[0].LevelCm != 320 {
		t.Errorf("na letvi: %+v", l)
	}
}

// Stara evidencija zna sate samo za tri agregata. Četvrti upisan rukom u
// goCOP-u ponovljeni uvoz ne briše i ne javlja kao razliku, a promijenjene
// sate trećeg javi.
func TestPonovniUvozCuvaSateCetvrtogAgregata(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	zapis := `{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","stanje_cs":"mirovanje","ag_1":4,"ag_3":6}`
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice":                 raw(`{"id":1,"naziv":"CS Probni","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(zapis),
	}}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 1 {
		t.Fatalf("prvi uvoz: %s", rep.Summary())
	}
	id := db.StableID("reading-bp16-cs", "1")
	rd, err := deps.Readings.Get(ctx, id)
	if err != nil || rd == nil || rd.OpisSatiAgregata() != "4/—/6" {
		t.Fatalf("uvezeno: %+v, %v", rd, err)
	}
	rd.PostaviSateAgregata(append(rd.SatiAgregata(), cm(9)))
	if err := deps.Readings.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 1 || len(rep.Razlike) != 0 {
		t.Errorf("ponovljeni uvoz: %s, %q", rep.Summary(), rep.Razlike)
	}
	src.zbirke["vodostaji_na_crpnim_stanicama"] = raw(strings.Replace(zapis, `"ag_3":6`, `"ag_3":5`, 1))
	if rep := dvaputUvezi(t, src, deps); !slices.Equal(rep.Razlike, []string{"CS Probni, 1. 6. 2025. 07:00: sati 3. agregata BP16 5, goCOP 6"}) {
		t.Errorf("razlike: %q", rep.Razlike)
	}
	if rd, err = deps.Readings.Get(ctx, id); err != nil || rd.OpisSatiAgregata() != "4/—/6/9" {
		t.Errorf("poslije ponovljenog uvoza: %+v, %v", rd, err)
	}
}

// Kad stara evidencija za isti trenutak ima dva zapisa, a uvezeni je u
// goCOP-u obrisan, ponovljeni uvoz ne upiše ni drugi. Prije je njime obrisana
// vrijednost opet došla na letvu.
func TestUvozBP16ObrisaniTrenutakOstajePrazan(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	stanica := []string{
		`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":777,"stanje_cs":"mirovanje"}`,
		`{"id":2,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":777}`,
		`{"id":3,"crpna_stanica":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":120}`}
	vodomjer := []string{
		`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":888,"napomena":"Telemetrija"}`,
		`{"id":2,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":888,"napomena":"Telemetrija"}`}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice":                 raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodomjerna_letva":              raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"vodostaji_na_crpnim_stanicama": raw(stanica...),
		"ostali_vodostaji":              raw(vodomjer...),
	}}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 3 || rep.IstiTrenutak != 2 {
		t.Fatalf("prvi uvoz: %s", rep.Summary())
	}
	// 777 je obrisan na letvi, očitanje stanice ostaje; 888 je obrisan sam
	for _, sifra := range []string{"vezana-rucno", "budapest"} {
		for _, rd := range ocitanjaLetve(t, deps, sifra) {
			if *rd.LevelCm == 120 {
				continue
			}
			if err := deps.Readings.Delete(ctx, rd.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	// drugi zapis ide i prije prvoga, a čovjekov uz obrisani s uređaja ostaje
	slices.Reverse(stanica)
	slices.Reverse(vodomjer)
	vodomjer = append(vodomjer, `{"id":3,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":310}`)
	src.zbirke["vodostaji_na_crpnim_stanicama"], src.zbirke["ostali_vodostaji"] = raw(stanica...), raw(vodomjer...)
	rep := dvaputUvezi(t, src, deps)
	if rep.Inserted != 1 || rep.Obrisano != 3 || rep.IstiTrenutak != 0 || redakLetve(t, rep, "CS Vezana (unutarnja strana)").Obrisano != 1 {
		t.Errorf("ponovljeni uvoz: %s", rep.Summary())
	}
	if !slices.Equal(rep.ObrisaniTrenuci, []string{"CS Vezana (unutarnja strana), 1. 6. 2025. 07:00: BP16 777", "Dunav - Budapest (HU), 1. 6. 2025. 07:00: BP16 888"}) ||
		!strings.Contains(rep.Ispis(), "je obrisano, ne upisuje se ni drugo: CS Vezana (unutarnja strana), 1. 6. 2025. 07:00: BP16 777\n") {
		t.Errorf("obrisani trenuci: %q\n%s", rep.ObrisaniTrenuci, rep.Ispis())
	}
	for sifra, zelim := range map[string]int{"vezana-rucno": 120, "budapest": 310} {
		if l := ocitanjaLetve(t, deps, sifra); len(l) != 1 || *l[0].LevelCm != zelim {
			t.Errorf("%s: %+v", sifra, l)
		}
	}
}

// Letvu i objekt koje je netko u goCOP-u obrisao uvoz ne stvara opet
func TestUvozBP16NeVracaObrisanuLetvuIObjekt(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	deps.StvoriObjekte = true
	src := evidencijaLetvi()
	if rep := dvaputUvezi(t, src, deps); len(rep.NewStations) != 1 || len(rep.NoviObjekti) != 5 {
		t.Fatalf("prvi uvoz: %s", rep.Summary())
	}
	if err := deps.Stations.DeleteStation(ctx, db.StableID("station", "budapest")); err != nil {
		t.Fatal(err)
	}
	if err := deps.Structures.DeleteStructure(ctx, db.StableID("structure", "bp16-cs-sama")); err != nil {
		t.Fatal(err)
	}
	rep := dvaputUvezi(t, src, deps)
	if len(rep.NewStations) != 0 || len(rep.NoviObjekti) != 0 || !slices.Equal(rep.ObrisanoIzRegistra, []string{"letva Budapest (HU)", "crpna stanica CS Sama"}) {
		t.Errorf("poslije brisanja: %s, %q", rep.Summary(), rep.ObrisanoIzRegistra)
	}
	if !strings.Contains(rep.Ispis(), "Obrisano u goCOP-u, ne vraća se: letva Budapest (HU)\n") {
		t.Errorf("ispis:\n%s", rep.Ispis())
	}
}

// laznaKnjiga javlja grešku za zadani entitet
type laznaKnjiga struct{ entitet string }

func (k laznaKnjiga) Latest(_ context.Context, entitet, _ string) (*ledger.Version, error) {
	if entitet == k.entitet {
		return nil, errors.New("disk")
	}
	return nil, ledger.ErrNoVersion
}

// Uvoz staje kad se ne može pročitati je li zapis obrisan ili što letva već
// ima; nastaviti bi značilo upisati naslijepo.
func TestUvozBP16GreskaCitanjaPostojeceg(t *testing.T) {
	for _, entitet := range []string{repository.EntityStations, repository.EntityStructures, repository.EntityReadings} {
		_, deps := registarLetvi(t)
		deps.StvoriObjekte, deps.Knjiga = true, laznaKnjiga{entitet}
		if rep, err := Run(context.Background(), evidencijaLetvi(), deps); err == nil || err.Error() != "čitanje knjige verzija: disk" || rep.Inserted != 0 {
			t.Errorf("%s: %+v, %v", entitet, rep, err)
		}
	}

	baza, deps := registarLetvi(t)
	u := &uvozOcitanja{ctx: context.Background(), deps: deps, rep: &Report{poLetvi: map[kljucLetve]*RedakLetve{}}}
	u.objekti = map[string]models.Structure{"o": {StationID: letvaID("probna-uzv")}}
	objekt := models.Reading{ID: uuid.New(), StructureID: "o", MeasuredAt: uJutro(1), LevelCm: cm(1), Source: models.ReadingSourceManual}
	udjeli := u.udjeli(&objekt)
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	greske := map[string]error{}
	_, greske["objekt"] = u.slobodanObjekt(&objekt, udjeli)
	_, greske["strana"] = u.makniZauzet(&objekt, udjeli[0])
	greske["usporedba"] = u.usporedi(objekt, udjeli)
	greske["mjesto"] = u.zanemariBezMjesta(&objekt, &models.Reading{}, udjeli)
	for ime, err := range greske {
		if err == nil {
			t.Errorf("%s: greška čitanja je prešućena", ime)
		}
	}
}

// List koji je vodočuvar u goCOP-u sam predao uvoz ne dira. Prije je na
// potpisan list dodao zadatak, pa se list razišao s potpisanim izvornikom.
func TestUvozObilazakaNeDiraPredanList(t *testing.T) {
	ctx := context.Background()
	repo := dnevnikObilazaka(t)
	dan := time.Date(2025, 5, 10, 0, 0, 0, 0, models.Zagreb)
	predano := dan.Add(15 * time.Hour)
	predan := &models.VodocuvarskiList{UserID: "g-ana", Ime: "Ana Anić", Sektor: "B", AreaID: 16, Datum: dan, PredanoAt: &predano, Broj: 1}
	if err := repo.Save(ctx, predan); err != nil {
		t.Fatal(err)
	}
	deps := depsJednogObilaska(t, repo)
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunObilasci(ctx, jedanObilazak(), deps)
		if err != nil || rep.Upisano != 0 || rep.NaPredanomListu != 1 || rep.Slika != 0 || rep.Nepoznati["Ana Anić, list od 10. 5. 2025. već je predan u goCOP-u"] != 1 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		if !strings.Contains(rep.Summary(), ", na danima kojima je list već predan 1") {
			t.Errorf("sažetak: %s", rep.Summary())
		}
	}
	l, err := repo.Get(ctx, predan.ID)
	if err != nil || len(l.Zadaci) != 0 || len(l.Prilozi) != 0 {
		t.Errorf("predan list: %+v, %v", l, err)
	}
}

// Obilazak prenesen na list u pisanju, koji je vodočuvar zatim predao, ne
// dobiva fotografije poslije potpisa.
func TestDopunaObilaskaNeDiraPredanList(t *testing.T) {
	ctx := context.Background()
	repo := dnevnikObilazaka(t)
	dan := time.Date(2025, 5, 10, 0, 0, 0, 0, models.Zagreb)
	if err := repo.Save(ctx, &models.VodocuvarskiList{UserID: "g-ana", Ime: "Ana Anić", Sektor: "B", AreaID: 16, Datum: dan}); err != nil {
		t.Fatal(err)
	}
	deps := depsJednogObilaska(t, repo)
	slika := deps.Datoteka
	deps.Datoteka = nil
	if rep, err := RunObilasci(ctx, jedanObilazak(), deps); err != nil || rep.Upisano != 1 || rep.Listova != 0 {
		t.Fatalf("na list u pisanju: %+v, %v", rep, err)
	}
	l, err := repo.ZaDan(ctx, "g-ana", dan)
	if err != nil {
		t.Fatal(err)
	}
	predano := dan.Add(15 * time.Hour)
	l.PredanoAt = &predano
	if err := repo.Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	var zapis []string
	deps.Datoteka, deps.Log = slika, func(f string, a ...any) { zapis = append(zapis, fmt.Sprintf(f, a...)) }
	rep, err := RunObilasci(ctx, jedanObilazak(), deps)
	if err != nil || rep.Postoje != 1 || len(rep.Dopune) != 0 || len(zapis) != 1 || !strings.Contains(zapis[0], "u međuvremenu je predan") {
		t.Errorf("poslije predaje: %+v, %q, %v", rep, zapis, err)
	}
}

// Obilazak s dana kojem je list u goCOP-u obrisan ne vraća list, a promjena
// teksta u staroj evidenciji se ispiše i ne prepisuje.
func TestPonovniUvozObilazakaCuvaRadUGoCOPu(t *testing.T) {
	ctx := context.Background()
	repo := dnevnikObilazaka(t)
	deps := depsJednogObilaska(t, repo)
	knjiga := &knjigaBrisanja{}
	deps.Knjiga = knjiga
	if rep, err := RunObilasci(ctx, jedanObilazak(), deps); err != nil || rep.Upisano != 1 || len(rep.Razlike) != 0 {
		t.Fatalf("prvi uvoz: %+v, %v", rep, err)
	}
	if rep, err := RunObilasci(ctx, jedanObilazak(), deps); err != nil || rep.Postoje != 1 || len(rep.Razlike) != 0 {
		t.Fatalf("ponovljeni uvoz: %+v, %v", rep, err)
	}
	src := jedanObilazak()
	src.zbirke["evidencije_obilaska"] = raw(
		`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak kanala","napomena":"čisto","foto_1":"f1"}`,
		`{"id_obilasci":2,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-11","opis_aktivnosti":"Obilazak nasipa"}`)
	dan := time.Date(2025, 5, 11, 0, 0, 0, 0, models.Zagreb)
	knjiga.obrisan = repository.EntityVodocuvarski + "|" + models.IDListaVodocuvara("g-ana", dan)
	rep, err := RunObilasci(ctx, src, deps)
	if err != nil || rep.Upisano != 0 || rep.Obrisano != 1 || rep.Nepoznati["Ana Anić, list od 11. 5. 2025. obrisan je u goCOP-u"] != 1 {
		t.Errorf("obrisan list: %+v, %v", rep, err)
	}
	if !slices.Equal(rep.Razlike, []string{"obilazak 1, Ana Anić, 2025-05-10: zadatak, odgovor"}) || !strings.Contains(rep.Ispis(), "u goCOP-u ostaje kako jest: obilazak 1") {
		t.Errorf("razlike: %q", rep.Razlike)
	}
	if z, err := repo.GetZadatak(ctx, oznakaZadatka(1)); err != nil || z.Tekst != "Obilazak nasipa" {
		t.Errorf("zadatak: %+v, %v", z, err)
	}
	deps.Knjiga = laznaKnjiga{repository.EntityVodocuvarski}
	if _, err := RunObilasci(ctx, src, deps); err == nil || !strings.Contains(err.Error(), "obilazak 2: čitanje knjige verzija: disk") {
		t.Errorf("greška knjige: %v", err)
	}
}

// knjigaBrisanja zna samo za jedan obrisan zapis, „entitet|oznaka”
type knjigaBrisanja struct{ obrisan string }

func (k *knjigaBrisanja) Latest(_ context.Context, entitet, oznaka string) (*ledger.Version, error) {
	return &ledger.Version{Archived: k.obrisan == entitet+"|"+oznaka}, nil
}

// Nacrt prijave obrisan u goCOP-u ponovljeni uvoz ne vraća, a razlike ispiše.
func TestPonovniUvozPrijavaCuvaRadUGoCOPu(t *testing.T) {
	ctx := context.Background()
	baza, repo := bazaPrijava(t)
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"users": raw(`{"id":"u-1","first_name":"Marko","last_name":"Markić"}`),
		"obavijesti_sa_terena": raw(
			`{"id":1,"status":"skica","date_created":"2024-07-02T08:00:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Nacrt"}`,
			`{"id":2,"status":"skica","date_created":"2024-07-03T08:00:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Odron","opis":"obala"}`),
	}}
	deps := PrijaveDeps{Prijave: repo, Knjiga: ledger.New(baza, "cvor-b"), Korisnici: map[string]KorisnikUvoza{"Marko Markić": {ID: "g-1", Ime: "Marko Markić"}},
		Podrucja: map[string]int{"KARAŠICA SEKTOR": 16}, Sektor: "B"}
	if rep, err := RunPrijave(ctx, src, deps); err != nil || rep.Upisano != 2 {
		t.Fatalf("prvi uvoz: %+v, %v", rep, err)
	}
	if err := repo.Delete(ctx, oznakaPrijave("bp16:obavijesti_sa_terena:1")); err != nil {
		t.Fatal(err)
	}
	src.zbirke["obavijesti_sa_terena"][1] = json.RawMessage(
		`{"id":2,"status":"objavljeno","date_created":"2024-07-03T08:00:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Odron","opis":"obala i nasip"}`)
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunPrijave(ctx, src, deps)
		if err != nil || rep.Upisano != 0 || rep.Postoje != 1 || rep.Obrisano != 1 || !slices.Equal(rep.Razlike, []string{"obavijest 2, Marko Markić, 3. 7. 2024.: stanje, opis"}) {
			t.Errorf("suho %v: %+v, %v", suho, rep, err)
		}
		if !strings.HasSuffix(rep.Summary(), ", obrisano u goCOP-u 1, uvezeno prije, a razlikuje se od BP16 1") {
			t.Errorf("sažetak: %s", rep.Summary())
		}
	}
	deps.Knjiga = laznaKnjiga{repository.EntityPrijave}
	if _, err := RunPrijave(ctx, src, deps); err == nil || err.Error() != "obavijest 1: čitanje knjige verzija: disk" {
		t.Errorf("greška knjige: %v", err)
	}
}

// Dnevnik i lokacija obrisani u goCOP-u ne vraćaju se, a upis koji je u
// evidenciji ispravljen ispiše se i ostaje kakav jest.
func TestPonovniUvozDnevnikaNeVracaObrisano(t *testing.T) {
	ctx := context.Background()
	_, deps := bazaDnevnika(t)
	src := izvorRadova()
	prvi, err := RunJournals(ctx, src, deps)
	if err != nil || prvi.Journals != 3 || len(prvi.NewLocations) == 0 {
		t.Fatalf("prvi uvoz: %+v, %v", prvi, err)
	}
	j, err := deps.Journals.GetJournal(ctx, dnevnik2025())
	if err != nil || j == nil {
		t.Fatal(err)
	}
	if _, err := deps.Journals.ArhivirajDnevnik(ctx, j); err != nil {
		t.Fatal(err)
	}
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunJournals(ctx, src, deps)
		if err != nil || rep.Journals != 0 || rep.PostojiDnevnika != 2 || rep.Entries != 0 || !slices.Equal(rep.Obrisano, []string{"dnevnik " + j.Title}) {
			t.Errorf("suho %v: %+v, %v", suho, rep, err)
		}
		if !strings.Contains(rep.Summary(), ", obrisano u goCOP-u 1; već postoji") || !strings.Contains(rep.Ispis(), "Obrisano u goCOP-u, ne vraća se: dnevnik "+j.Title+"\n") {
			t.Errorf("izvješće:\n%s", rep.Ispis())
		}
	}
	if j, err := deps.Journals.GetJournal(ctx, dnevnik2025()); err != nil || j != nil {
		t.Errorf("obrisan dnevnik: %+v, %v", j, err)
	}

	_, deps = bazaDnevnika(t)
	src = radovi("1-5")
	src.zbirke["vode"] = raw(`{"id":1,"voda":"Kanal Obrisani"}`)
	src.zbirke["a02_stavke"] = raw(`{"id_stavke":1,"voda":1}`)
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2025-01-05","naziv_vode":1,"upis":"košnja"}`)
	if rep, err := RunJournals(ctx, src, deps); err != nil || len(rep.NewLocations) != 1 {
		t.Fatalf("uvoz lokacije: %+v, %v", rep, err)
	}
	if err := deps.Maintenance.DeleteWater(ctx, repository.MaintainedWaterID(16, "Kanal Obrisani")); err != nil {
		t.Fatal(err)
	}
	src.zbirke["a02_evidencija_radova"] = raw(
		`{"id":1,"datum":"2025-01-05","naziv_vode":1,"upis":"košnja i čišćenje"}`, `{"id":2,"datum":"2025-01-06","naziv_vode":1,"upis":"košnja"}`)
	rep, err := RunJournals(ctx, src, deps)
	if err != nil || rep.Entries != 1 || rep.Unmatched != 1 || len(rep.NewLocations) != 0 || !slices.Equal(rep.Obrisano, []string{"lokacija Kanal Obrisani"}) {
		t.Errorf("obrisana lokacija: %+v, %v", rep, err)
	}
	if len(rep.Razlike) != 1 || !strings.HasSuffix(rep.Razlike[0], "(u BP16 zapis 1 od 2025-01-05): tekst") {
		t.Errorf("razlike: %q", rep.Razlike)
	}
	for _, entitet := range []string{repository.EntityJournals, repository.EntityMaintainedWaters} {
		_, deps := bazaDnevnika(t)
		deps.Knjiga = laznaKnjiga{entitet}
		if _, err := RunJournals(ctx, src, deps); err == nil || err.Error() != "čitanje knjige verzija: disk" {
			t.Errorf("%s: %v", entitet, err)
		}
	}
}

// Dug popis razlika se skrati, a izvješće kaže koliko ih još ima
func TestPrvihRazlika(t *testing.T) {
	var sve []string
	for i := range 103 {
		sve = append(sve, fmt.Sprint(i))
	}
	if got := prvih(sve); len(got) != 101 || got[100] != "i još 3" || sve[100] != "100" {
		t.Errorf("%d stavki, zadnja %q", len(got), got[len(got)-1])
	}
	if got := prvih(sve[:100]); len(got) != 100 {
		t.Errorf("%d stavki", len(got))
	}
}

// obrisanoUKnjizi prepoznaje obrisano očitanje i kad iznad spomenika u knjizi
// stoji noviji automatski ispravak programa (koristi ledger.Recorder.Vazeca).
func TestObrisanoUKnjiziOcitanjeIzaPrograma(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(t.TempDir() + "/bp16-prog.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = baza.Close() }()
	rec := ledger.New(baza, "ured")
	drugi := ledger.New(baza, "teren")
	kad := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	l, m := 300, 258
	id := uuid.New()
	rd := models.Reading{ID: id, StationID: uuid.NewString(), MeasuredAt: kad, LevelCm: &l, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad, UpdatedAt: kad}
	if _, err := rec.Record(ctx, baza, repository.EntityReadings, id.String(), rd); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := rec.Archive(ctx, baza, repository.EntityReadings, id.String(), rd); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	pr := rd
	pr.LevelCm, pr.SirovoCm, pr.UpdatedAt = &m, &l, kad.Add(time.Hour)
	pr.Program = &models.UpisPrograma{Kad: pr.UpdatedAt}
	if _, err := drugi.Record(ctx, baza, repository.EntityReadings, id.String(), pr); err != nil {
		t.Fatal(err)
	}
	obrisano, err := obrisanoUKnjizi(ctx, rec, repository.EntityReadings, id.String())
	if err != nil || !obrisano {
		t.Errorf("obrisanoUKnjizi iza programa: obrisano=%v err=%v", obrisano, err)
	}
}
