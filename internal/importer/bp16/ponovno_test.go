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
	// ponovljeni uvoz ne doda ništa; i krivom 7 je trenutak sada zauzet
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 4 || rep.IstiTrenutak != 4 {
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
	if len(rep.NewStations) != 0 || len(rep.NoviObjekti) != 0 || !slices.Equal(rep.ObrisanoIzRegistra, []string{"crpna stanica CS Sama", "letva Budapest (HU)"}) {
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
