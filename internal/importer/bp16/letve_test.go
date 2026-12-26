package bp16

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// ocitanjaLetve su očitanja letve zadane šifre, od najnovijeg
func ocitanjaLetve(t *testing.T, deps Deps, sifra string) []models.Reading {
	t.Helper()
	out, err := deps.Readings.List(context.Background(), repository.ReadingFilter{StationID: letvaID(sifra)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Vodostaj crpne stanice i ustave ide na njihove letve, a na objektu ostaju
// zapornica, stanje i sati. Prije ga je uvoz ostavio na objektu, pa ga ni
// graf ni prognoza letve nisu vidjeli.
func TestUvozBP16VodostajObjektaIdeNaLetve(t *testing.T) {
	baza, deps := registarLetvi(t)
	ctx := context.Background()
	src := evidencijaLetvi()
	src.zbirke["vodostaji_na_crpnim_stanicama"] = raw(
		`{"id":1,"crpna_stanica":2,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120,"stanje_cs":"mirovanje","ag_1":7}`)
	src.zbirke["vodostaji_na_ustavama"] = raw(
		`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"08:00:00","vodostaj_uzvodni":150,"vodostaj_nizvodni":90,"zapornica":"z"}`)
	deps.StvoriObjekte = true
	pregled := deps
	pregled.DryRun = true
	suho, err := Run(ctx, src, pregled)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(ctx, src, deps)
	if err != nil || rep.Inserted != 3 || rep.Inserted != suho.Inserted || len(rep.BezLetve) != 0 {
		t.Fatalf("pregled %+v, uvoz %+v, %v", suho, rep, err)
	}
	for sifra, cm := range map[string]int{"vezana-rucno": 120, "probna-uzv": 150, "probna-niz": 90} {
		l := ocitanjaLetve(t, deps, sifra)
		if len(l) != 1 || l[0].LevelCm == nil || *l[0].LevelCm != cm || !l[0].UpisanoPrekoObjekta() || l[0].Origin != models.ReadingOriginBP16 {
			t.Errorf("letva %s: %+v", sifra, l)
		}
	}
	var naObjektu, stanje int
	if err := baza.QueryRow(`SELECT COUNT(*) FILTER (WHERE level_cm IS NOT NULL OR level2_cm IS NOT NULL),
		COUNT(*) FILTER (WHERE structure_state != '' AND ag_hours_1 = 7 OR gate != '') FROM readings WHERE structure_id != ''`).Scan(&naObjektu, &stanje); err != nil {
		t.Fatal(err)
	}
	if naObjektu != 0 || stanje != 2 {
		t.Errorf("na objektima %d vodostaja, %d očitanja sa stanjem", naObjektu, stanje)
	}
	// ponovljeni uvoz ne udvostruči ni objekt ni letvu
	if rep, err := Run(ctx, src, deps); err != nil || rep.Inserted != 0 || rep.Skipped != 3 {
		t.Errorf("ponovljeni uvoz: %+v, %v", rep, err)
	}
	if l := ocitanjaLetve(t, deps, "probna-uzv"); len(l) != 1 {
		t.Errorf("poslije ponovljenog uvoza na letvi je %d očitanja", len(l))
	}
}

// Objekt bez letve na toj strani: vodostaj se ne upisuje, nego ispiše.
// Zapis koji ima i stanje ili zapornicu upiše se bez vodostaja, a zapis
// koji nema ništa drugo se preskoči.
func TestUvozBP16VodostajBezLetveSeIspise(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Probni","status":"published"}`),
		"ustave":        raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120,"stanje_cs":"mirovanje"}`,
			`{"id":2,"crpna_stanica":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":121,"napomena":"Očitao Pero Perić."}`,
			`{"id":3,"crpna_stanica":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":122,"ag_1":4}`),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"08:00:00","vodostaj_uzvodni":150,"vodostaj_nizvodni":90,"zapornica":"z"}`),
	}}
	deps.BezLetve = true
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := Run(ctx, src, deps)
		if err != nil || rep.Fetched != 4 || rep.Inserted != 3 || rep.Prazno != 1 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		var bez []string
		for _, r := range rep.PoLetvi() {
			if r.Letva != "NEMA LETVE, ne upisuje se" || r.Novo.Broj != 0 {
				t.Errorf("suho %v: %+v", suho, r)
			}
			bez = append(bez, fmt.Sprintf("%s: %d", r.Naziv, r.Procitano))
		}
		if !slices.Equal(bez, []string{"CS Probni (unutarnja strana): 3", "Ustava Probna (nizvodno): 1", "Ustava Probna (uzvodno): 1"}) {
			t.Errorf("suho %v: %q", suho, bez)
		}
		if !strings.Contains(rep.Summary(), "vodostaja bez letve u goCOP-u 5, praznih zapisa preskočeno 1") {
			t.Errorf("sažetak: %s", rep.Summary())
		}
	}
	o, err := deps.Structures.GetByCode(ctx, "bp16-cs-probni")
	if err != nil || o == nil {
		t.Fatal(err)
	}
	rds, err := deps.Readings.List(ctx, repository.ReadingFilter{StructureID: o.ID.String()})
	if err != nil || len(rds) != 2 || rds[0].HasLevel() || rds[1].HasLevel() || rds[1].StructureState != models.StructureStateIdle {
		t.Errorf("očitanja crpne stanice bez letve: %+v, %v", rds, err)
	}
	if got := nazivStrane(*o, true); got != "CS Probni (vanjska strana)" {
		t.Errorf("druga strana crpne stanice: %q", got)
	}
}

// Upis staje dok neki vodostaj objekta nema letvu, i to prije prve promjene:
// ni nova letva se ne upiše. Prije je zapornica upisana bez vodostaja, a kad
// je letva poslije povezana, vodostaj se više nije mogao dodati.
func TestUvozBP16StajeBezLetve(t *testing.T) {
	baza, deps := registarLetvi(t)
	ctx := context.Background()
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"ustave":           raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"08:00:00","vodostaj_uzvodni":150,"vodostaj_nizvodni":90,"zapornica":"z"}`,
			`{"id":2,"ustava":1,"datum":"2025-06-02","vrijeme":"08:00:00","vodostaj_uzvodni":151,"zapornica":"z"}`),
		"ostali_vodostaji": raw(`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":310}`),
	}}
	verzija := brojVerzija(t, baza)
	_, err := Run(ctx, src, deps)
	if err == nil || !strings.HasPrefix(err.Error(), "vodostaja bez letve u goCOP-u: 3 (Ustava Probna (nizvodno): 1, Ustava Probna (uzvodno): 2). Poveži objekt s letvom") ||
		!strings.HasSuffix(err.Error(), "dodaj zastavicu -bp16-bez-letve") {
		t.Fatalf("upis bez letve: %v", err)
	}
	if n := brojVerzija(t, baza); n != verzija {
		t.Errorf("prije zastoja je upisano %d verzija", n-verzija)
	}

	// letva je povezana s objema stranama, pa upis prođe
	o, err := deps.Structures.GetByCode(ctx, "bp16-ustava-probna")
	if err != nil || o == nil {
		t.Fatal(err)
	}
	o.StationID, o.StationDownID = letvaID("probna-uzv"), letvaID("vezana-rucno")
	if err := deps.Structures.UpdateStructure(ctx, o); err != nil {
		t.Fatal(err)
	}
	if rep, err := Run(ctx, src, deps); err != nil || rep.Inserted != 3 || len(rep.BezLetve) != 0 {
		t.Fatalf("poslije povezivanja: %s, %v", rep.Summary(), err)
	}
	if l := ocitanjaLetve(t, deps, "probna-uzv"); len(l) != 2 {
		t.Errorf("na letvi je %d očitanja", len(l))
	}
}

// Stanje crpne stanice kojeg goCOP nema na popisu ide u napomenu, kao i
// nepoznata zapornica, a pregled i uvoz ga nabroje. Prije je nestalo bez
// poruke. Očitanje uređaja uz to ostaje očitanje uređaja.
func TestNepoznatoStanjeIdeUNapomenu(t *testing.T) {
	_, deps := registarLetvi(t)
	deps.BezLetve = true
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Probni","status":"published"}`),
		"ustave":        raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120,"stanje_cs":"crpljenje","napomena":"Magla"}`,
			`{"id":2,"crpna_stanica":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":121,"stanje_cs":"crpljenje","napomena":"Telemetrija"}`),
		"vodostaji_na_ustavama": raw(`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"08:00:00","zapornica":"pola"}`),
	}}
	rep := dvaputUvezi(t, src, deps)
	redci := "goCOP nema na popisu, upisuje se u napomenu očitanja: stanje: crpljenje: 2\n" +
		"goCOP nema na popisu, upisuje se u napomenu očitanja: zapornica: pola: 1\n"
	if rep.Inserted != 3 || !strings.Contains(rep.Ispis(), redci) {
		t.Errorf("izvješće:\n%s", rep.Ispis())
	}
	o, err := deps.Structures.GetByCode(context.Background(), "bp16-cs-probni")
	if err != nil || o == nil {
		t.Fatal(err)
	}
	rds, err := deps.Readings.List(context.Background(), repository.ReadingFilter{StructureID: o.ID.String()})
	if err != nil || len(rds) != 2 {
		t.Fatalf("očitanja: %+v, %v", rds, err)
	}
	if rds[0].Note != "Telemetrija; stanje: crpljenje" || rds[0].Source != models.ReadingSourceAutomatic || rds[1].Note != "Magla; stanje: crpljenje" {
		t.Errorf("napomene: %q (%s), %q", rds[0].Note, rds[0].Source, rds[1].Note)
	}
}

// Zapis u kojem nema ni vodostaja ni napomene ni stanja preskoči se, i na
// letvi i na objektu; ručni upis takvo očitanje odbija. Prije je na letvi
// ostalo prazno ručno očitanje.
func TestPrazanZapisSePreskace(t *testing.T) {
	_, deps := registarLetvi(t)
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"ustave":           raw(`{"id":1,"naziv":"Ustava Probna","status":"published"}`),
		"ostali_vodostaji": raw(
			`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":null,"napomena":null}`,
			`{"id":2,"vodomjer":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":null,"napomena":"Telemetrija"}`,
			`{"id":3,"vodomjer":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":null,"napomena":"Letva pod ledom"}`),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj_uzvodni":null,"vodostaj_nizvodni":null,"zapornica":null}`),
	}}
	rep := dvaputUvezi(t, src, deps)
	if rep.Inserted != 1 || rep.Prazno != 3 || !strings.Contains(rep.Summary(), ", praznih zapisa preskočeno 3") {
		t.Errorf("izvješće: %s", rep.Summary())
	}
	if l := ocitanjaLetve(t, deps, "budapest"); len(l) != 1 || l[0].Note != "Letva pod ledom" {
		t.Errorf("na letvi: %+v", l)
	}
}

// Uvoz zaustavljen dok povezuje letve stane i vrati razlog, a ne nastavi kao
// da letve u registru nema.
func TestUvozBP16ZaustavljenPriPovezivanjuLetvi(t *testing.T) {
	baza, deps := registarLetvi(t)
	ctx, prekini := context.WithCancel(context.Background())
	src := evidencijaLetvi()
	src.zbirke["vodomjerna_letva"] = raw(`{"id":1,"naziv":"Nepoznata letva"}`, `{"id":2,"naziv":"Dunav - Zlatna Greda"}`)
	deps.Log = func(poruka string, _ ...any) {
		if strings.Contains(poruka, "nije preslikan na postaju") {
			prekini()
		}
	}
	rep, err := Run(ctx, src, deps)
	if !errors.Is(err, context.Canceled) || rep.Inserted != 0 || len(rep.NewStations) != 0 {
		t.Errorf("uvoz %+v, %v", rep, err)
	}
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM stations WHERE code = 'zlatna-greda'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("letvi je stvoreno %d, %v", n, err)
	}
}
