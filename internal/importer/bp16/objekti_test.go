package bp16

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Zaključava kako uvoz očitanja iz evidencije Baranje stvara objekte i
// veže ih na letve: letva istog imena, zajednička letva crpne stanice i
// ustave, glavni dovodni kanal istoimene ustave, par uzvodno i nizvodno;
// postojećem objektu dopunjuje samo prazne veze. Uz to zapise s krivim
// datumom, serije od tisuću očitanja i greške izvora i baze.

// registarLetvi diže bazu s tri postojeća objekta i letvama po imenu
func registarLetvi(t *testing.T) (*sql.DB, Deps) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "letve.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'Područje 16', 'VGI')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	deps := depsLetvi(baza)
	ctx := context.Background()
	for sifra, ime := range map[string]string{
		"cs-probni-letva": "CS Probni",
		"probna-uzv":      "Ustava Probna (uzvodno)",
		"probna-niz":      "Ustava Probna (nizvodno)",
		"vezana-rucno":    "Vezana ručno",
		"vezana-druga":    "CS Vezana",
		"zmajevac":        "CS i ustava Zmajevac",
		"puskas-gdk":      "Ustava Puškaš (uzvodno)",
		"kopacevo-uzv":    "Ustava Kopačevo (uzvodno)",
		"kopacevo-niz":    " Ustava Kopačevo (nizvodno) ",
	} {
		if err := deps.Stations.CreateStation(ctx, &models.Station{ID: db.StableID("station", sifra), Code: sifra, Name: ime}); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range []models.Structure{
		{Code: "bp16-cs-probni", Name: "CS Probni", Kind: models.StructureKindPumpingStation},
		{Code: "bp16-ustava-probna", Name: "Ustava Probna", Kind: models.StructureKindSluice},
		// ručno postavljena letva se ne dira
		{Code: "bp16-cs-vezana", Name: "CS Vezana", Kind: models.StructureKindPumpingStation, StationID: db.StableID("station", "vezana-rucno").String()},
	} {
		o.ID, o.SectorID, o.AreaID, o.Origin = db.StableID("structure", o.Code), "B", 16, models.ReadingOriginBP16
		if err := deps.Structures.CreateStructure(ctx, &o); err != nil {
			t.Fatal(err)
		}
	}
	return baza, deps
}

// depsLetvi su spremišta uvoza nad zadanom bazom
func depsLetvi(baza *sql.DB) Deps {
	rec := ledger.New(baza, "cvor-b")
	return Deps{
		Readings:   repository.NewReadingRepository(baza, rec),
		Stations:   repository.NewStationRepository(baza, rec),
		Structures: repository.NewStructureRepository(baza, rec),
		Knjiga:     rec,
	}
}

// evidencijaLetvi su šifrarnici i očitanja za registarLetvi
func evidencijaLetvi() probniIzvor {
	return probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(
			`{"id":1,"naziv":"CS Probni","status":"published"}`,
			`{"id":2,"naziv":"CS Vezana","status":"published"}`,
			`{"id":3,"naziv":"CS Zmajevac","status":"published"}`,
			`{"id":4,"naziv":" CS Puškaš ","status":"published"}`,
			`{"id":5,"naziv":"CS Sama","status":"published"}`,
			`{"id":6,"naziv":"CS Arhivska","status":"archived"}`,
		),
		"ustave": raw(
			`{"id":1,"naziv":"Ustava Probna","status":"published"}`,
			`{"id":2,"naziv":"Ustava Kopačevo","status":"published"}`,
			`{"id":3,"naziv":"Ustava Zmajevac","status":"published"}`,
		),
		"vodomjerna_letva": raw(
			`{"id":1,"naziv":"Dunav - Tikveš"}`,
			`{"id":2,"naziv":"Dunav - Budapest (HU)"}`,
		),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":3,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120}`,
			`{"id":2,"crpna_stanica":1,"datum":"01.06.2025.","vrijeme":"07:00:00","vodostaj":121}`,
		),
		"vodostaji_na_ustavama": raw(
			`{"id":1,"ustava":2,"datum":"2025-06-01","vrijeme":"08:00:00","vodostaj_uzvodni":150,"vodostaj_nizvodni":90,"zapornica":"z"}`,
			`{"id":2,"ustava":77,"datum":"2025-06-01","vrijeme":"08:00:00","vodostaj_uzvodni":1}`,
			`{"id":3,"ustava":2,"datum":"2025-6-1","vrijeme":"08:00:00","vodostaj_uzvodni":2}`,
		),
		"ostali_vodostaji": raw(
			`{"id":1,"vodomjer":2,"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":400}`,
			`{"id":2,"vodomjer":2,"datum":"x","vrijeme":"06:00:00","vodostaj":401}`,
			`{"id":3,"vodomjer":1,"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":402}`,
		),
	}}
}

// redakCS je i-to očitanje crpne stanice cs, svako u svojoj minuti od 1. 5. 2025.
func redakCS(i, cs int) string {
	kad := time.Date(2025, 5, 1, 0, i, 0, 0, time.UTC)
	return fmt.Sprintf(`{"id":%d,"crpna_stanica":%d,"datum":"%s","vrijeme":"%s","vodostaj":%d}`,
		i, cs, kad.Format("2006-01-02"), kad.Format("15:04:05"), 100+i%50)
}

func letvaID(sifra string) string { return db.StableID("station", sifra).String() }

func TestUvozBP16StvaraObjekteNaLetvama(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	var zapisnik []string
	deps.Log = func(f string, a ...any) { zapisnik = append(zapisnik, fmt.Sprintf(f, a...)) }
	deps.StvoriObjekte = true

	dopunjene := []string{"bp16-cs-probni → cs-probni-letva", "bp16-ustava-probna → probna-uzv / nizvodno probna-niz"}
	novi := []string{
		"bp16-cs-zmajevac → zmajevac", "bp16-cs-puskas → puskas-gdk", "bp16-cs-sama (bez letve)",
		"bp16-ustava-kopacevo → kopacevo-uzv / nizvodno kopacevo-niz", "bp16-ustava-zmajevac → zmajevac",
	}
	provjeri := func(rep Report) {
		t.Helper()
		if rep.Fetched != 3 || rep.Inserted != 3 || rep.Skipped != 0 {
			t.Errorf("izvješće: %+v", rep)
		}
		if rep.Unmapped["ustava 77, bez naziva u BP16"] != 1 || rep.Unmapped["vodomjer „Dunav - Tikveš” (1)"] != 1 || len(rep.Unmapped) != 2 {
			t.Errorf("nepreslikano: %v", rep.Unmapped)
		}
		if !slices.Equal(rep.Necitljivi, []string{
			"vodostaji_na_crpnim_stanicama, zapis 2: datum „01.06.2025.”, vrijeme „07:00:00”",
			"vodostaji_na_ustavama, zapis 3: datum „2025-6-1”, vrijeme „08:00:00”",
			"ostali_vodostaji, zapis 2: datum „x”, vrijeme „06:00:00”",
		}) {
			t.Errorf("nečitljivo: %q", rep.Necitljivi)
		}
		if strings.Join(rep.DopunjeneVeze, "; ") != strings.Join(dopunjene, "; ") {
			t.Errorf("dopunjene veze: %q", rep.DopunjeneVeze)
		}
		if strings.Join(rep.NoviObjekti, "; ") != strings.Join(novi, "; ") {
			t.Errorf("novi objekti: %q", rep.NoviObjekti)
		}
		if len(rep.NewStations) != 1 || rep.NewStations[0] != "Budapest (HU)" {
			t.Errorf("nove postaje: %v", rep.NewStations)
		}
	}

	// pregled broji isto, a registar ostaje kakav je bio
	deps.DryRun = true
	rep, err := Run(ctx, evidencijaLetvi(), deps)
	if err != nil {
		t.Fatal(err)
	}
	provjeri(rep)
	if o, _ := deps.Structures.GetByCode(ctx, "bp16-cs-probni"); o == nil || o.StationID != "" {
		t.Errorf("pregled dopunio letvu: %+v", o)
	}
	if o, _ := deps.Structures.GetByCode(ctx, "bp16-cs-zmajevac"); o != nil {
		t.Error("pregled stvorio objekt")
	}
	if st, _ := deps.Stations.GetStationByCode(ctx, "budapest"); st != nil {
		t.Error("pregled stvorio postaju")
	}

	deps.DryRun = false
	zapisnik = nil
	rep, err = Run(ctx, evidencijaLetvi(), deps)
	if err != nil {
		t.Fatal(err)
	}
	provjeri(rep)
	z := strings.Join(zapisnik, "\n")
	for _, poruka := range []string{
		"Uvoz BP16: objekt „CS Probni“ dobiva letve (bp16-cs-probni → cs-probni-letva)",
		"Uvoz BP16: nov objekt „CS Sama“ (bp16-cs-sama (bez letve))",
		"Uvoz BP16: postaja „Dunav - Tikveš“ (tikves) ne postoji u registru — očitanja se preskaču",
		"Uvoz BP16: nova letva „Budapest (HU)“ (budapest)",
	} {
		if !strings.Contains(z, poruka) {
			t.Errorf("u zapisniku nema %q:\n%s", poruka, z)
		}
	}

	for sifra, letve := range map[string][2]string{
		"bp16-cs-probni":       {letvaID("cs-probni-letva"), ""},
		"bp16-ustava-probna":   {letvaID("probna-uzv"), letvaID("probna-niz")},
		"bp16-cs-vezana":       {letvaID("vezana-rucno"), ""},
		"bp16-cs-zmajevac":     {letvaID("zmajevac"), ""},
		"bp16-cs-puskas":       {letvaID("puskas-gdk"), ""},
		"bp16-cs-sama":         {"", ""},
		"bp16-ustava-kopacevo": {letvaID("kopacevo-uzv"), letvaID("kopacevo-niz")},
		"bp16-ustava-zmajevac": {letvaID("zmajevac"), ""},
	} {
		o, err := deps.Structures.GetByCode(ctx, sifra)
		if err != nil || o == nil || o.StationID != letve[0] || o.StationDownID != letve[1] {
			t.Errorf("%s: %+v, %v", sifra, o, err)
		}
	}
	if o, _ := deps.Structures.GetByCode(ctx, "bp16-cs-arhivska"); o != nil {
		t.Error("arhivirana crpna stanica ne stvara objekt")
	}
	kopacevo, _ := deps.Structures.GetByCode(ctx, "bp16-ustava-kopacevo")
	if kopacevo.Name != "Ustava Kopačevo" || kopacevo.Kind != models.StructureKindSluice || kopacevo.SectorID != "B" || kopacevo.AreaID != 16 || kopacevo.Origin != models.ReadingOriginBP16 {
		t.Errorf("nova ustava: %+v", kopacevo)
	}
	us, _ := deps.Readings.List(ctx, repository.ReadingFilter{StructureID: kopacevo.ID.String()})
	if len(us) != 1 || *us[0].LevelCm != 150 || *us[0].Level2Cm != 90 || us[0].Gate != models.GateClosed {
		t.Errorf("očitanje ustave: %+v", us)
	}
	budapest, _ := deps.Stations.GetStationByCode(ctx, "budapest")
	if budapest == nil || !budapest.NeedsReview || budapest.SourceName != "Dunav - Budapest (HU)" || budapest.ZeroDatumSystem != "TRST" ||
		budapest.ZeroDatumNewSystem != "HVRS71" || budapest.Watercourse != "Dunav" {
		t.Errorf("nova postaja: %+v", budapest)
	}

	// ponovni uvoz: veze su već tu, objekti i očitanja također
	rep, err = Run(ctx, evidencijaLetvi(), deps)
	if err != nil || len(rep.DopunjeneVeze) != 0 || len(rep.NoviObjekti) != 0 || len(rep.NewStations) != 0 || rep.Skipped != 3 || rep.Inserted != 0 {
		t.Errorf("ponovni uvoz: %+v, %v", rep, err)
	}
}

// Bez stvaranja objekata očitanja objekata kojih nema se preskaču i to se
// zapiše; bez zapisnika uvoz radi isto.
func TestUvozBP16BezStvaranjaObjekata(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	deps.DryRun = true
	var zapisnik []string
	deps.Log = func(f string, a ...any) { zapisnik = append(zapisnik, fmt.Sprintf(f, a...)) }
	rep, err := Run(ctx, evidencijaLetvi(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Inserted != 1 || len(rep.NoviObjekti) != 0 || len(rep.DopunjeneVeze) != 0 || rep.Unmapped["crpna stanica „CS Zmajevac” (3)"] != 1 || rep.Unmapped["ustava „Ustava Kopačevo” (2)"] != 2 {
		t.Errorf("izvješće: %+v", rep)
	}
	if z := strings.Join(zapisnik, "\n"); !strings.Contains(z, "Uvoz BP16: crpna stanica „ CS Puškaš “ nema objekt u registru — očitanja se preskaču") ||
		!strings.Contains(z, "Uvoz BP16: ustava „Ustava Kopačevo“ nema objekt u registru") || strings.Contains(z, "CS Arhivska") {
		t.Errorf("zapisnik:\n%s", z)
	}
	deps.Log = nil
	if bez, err := Run(ctx, evidencijaLetvi(), deps); err != nil || bez.Inserted != rep.Inserted || len(bez.Unmapped) != len(rep.Unmapped) {
		t.Errorf("bez zapisnika: %+v, %v", bez, err)
	}
}

// Očitanja se upisuju u serijama od tisuću: puna serija se upiše odmah, a
// ostatak na kraju. Pala serija poništi samo sebe, ranije upisane ostaju.
func TestUvozBP16PoTisucu(t *testing.T) {
	baza, deps := registarLetvi(t)
	ctx := context.Background()
	src := evidencijaLetvi()
	var redci []string
	for i := 1; i <= 1001; i++ {
		redci = append(redci, redakCS(i, 2))
	}
	src.zbirke["vodostaji_na_crpnim_stanicama"] = raw(redci...)
	deps.DryRun = true
	rep, err := Run(ctx, src, deps)
	if err != nil || rep.Fetched != 1002 || rep.Inserted != 1002 {
		t.Errorf("pregled: %+v, %v", rep, err)
	}

	// baza odbije 1001. očitanje crpne stanice, koje je u drugoj seriji
	if _, err := baza.Exec(`CREATE TRIGGER pun_disk BEFORE INSERT ON readings WHEN NEW.source_ref = 'directus:vodostaji_na_crpnim_stanicama:1001'
		BEGIN SELECT RAISE(ABORT, 'disk pun'); END`); err != nil {
		t.Fatal(err)
	}
	deps.DryRun = false
	rep, err = Run(ctx, src, deps)
	if err == nil || !strings.Contains(err.Error(), "directus:vodostaji_na_crpnim_stanicama:1001: ") || !strings.Contains(err.Error(), "disk pun") {
		t.Errorf("greška druge serije: %v", err)
	}
	if rep.Fetched != 1002 || rep.Inserted != 1000 {
		t.Errorf("izvješće: %+v", rep)
	}
	// prva serija je u bazi, a iz druge ništa: ni očitanje vodomjera uz pogrešno
	var ukupno, prvih, vodomjera int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM readings`).Scan(&ukupno); err != nil {
		t.Fatal(err)
	}
	if err := baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE source_ref LIKE 'directus:vodostaji_na_crpnim_stanicama:%' AND CAST(substr(source_ref, 40) AS INTEGER) <= 1000`).Scan(&prvih); err != nil {
		t.Fatal(err)
	}
	if err := baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE source_ref = 'directus:ostali_vodostaji:1'`).Scan(&vodomjera); err != nil {
		t.Fatal(err)
	}
	// uz svako očitanje crpne stanice stoji i vodostaj na njezinoj letvi
	if ukupno != 2000 || prvih != 1000 || vodomjera != 0 {
		t.Errorf("u bazi %d očitanja, iz prve serije %d, vodomjera %d", ukupno, prvih, vodomjera)
	}
}

// Greška izvora ili baze prekida uvoz.
func TestUvozBP16Greske(t *testing.T) {
	ctx := context.Background()
	predlozak, deps := registarLetvi(t)
	// pregled ne piše, pa svi slučajevi izvora mogu na istu bazu
	deps.DryRun = true
	for _, zbirka := range []string{"crpne_stanice", "ustave", "vodomjerna_letva", "vodostaji_na_crpnim_stanicama", "vodostaji_na_ustavama", "ostali_vodostaji"} {
		_, err := Run(ctx, pokvareniIzvor{probniIzvor: evidencijaLetvi(), greske: map[string]error{zbirka: errors.New("Directus odgovorio 403")}}, deps)
		if err == nil || err.Error() != "Directus odgovorio 403" {
			t.Errorf("%s: %v", zbirka, err)
		}
	}
	src := evidencijaLetvi()
	src.zbirke["ustave"] = raw(`{"id":`)
	if _, err := Run(ctx, src, deps); err == nil || !strings.HasPrefix(err.Error(), "zbirka ustave, 1. zapis: ") {
		t.Errorf("nečitljiv zapis: %v", err)
	}

	// baza se ne da čitati
	if _, err := Run(ctx, evidencijaLetvi(), depsLetvi(zatvorenaBaza(t))); err == nil {
		t.Error("zatvorena baza je prošla")
	}
	for _, tablica := range []string{"stations", "readings"} {
		baza := kopijaBaze(t, predlozak)
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF; DROP TABLE ` + tablica); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(ctx, evidencijaLetvi(), depsLetvi(baza)); err == nil || !strings.Contains(err.Error(), "no such table: "+tablica) {
			t.Errorf("bez tablice %s: %v", tablica, err)
		}
	}

	// baza odbija upis: okidač glumi pun disk
	puno := evidencijaLetvi()
	var redci []string
	for i := 1; i <= 1000; i++ {
		redci = append(redci, redakCS(i, 2))
	}
	puno.zbirke["vodostaji_na_crpnim_stanicama"] = raw(redci...)
	skoroPuno := evidencijaLetvi()
	skoroPuno.zbirke["vodostaji_na_crpnim_stanicama"] = raw(redci[:999]...)
	doVodomjera := evidencijaLetvi()
	doVodomjera.zbirke["vodostaji_na_crpnim_stanicama"] = raw(redci[:998]...)
	// iza tisućitog očitanja ima još jedno, koje se više ne dohvati
	doVodomjera.zbirke["ostali_vodostaji"] = append(doVodomjera.zbirke["ostali_vodostaji"],
		raw(`{"id":4,"vodomjer":2,"datum":"2025-06-02","vrijeme":"06:00:00","vodostaj":403}`)...)
	// kota nule na letvu postojeće i novostvorene crpne stanice
	sKotom := evidencijaLetvi()
	sKotom.zbirke["crpne_stanice"] = raw(`{"id":1,"naziv":"CS Probni","status":"published","nula_letve":"79.33"}`)
	sKotomNovog := evidencijaLetvi()
	sKotomNovog.zbirke["crpne_stanice"] = raw(`{"id":1,"naziv":"CS Zmajevac","status":"published","nula_letve":"79,33"}`)
	// dohvaceno: koliko je očitanja uvoz uzeo prije greške; puna serija
	// prekida uvoz na tisućitom
	for _, s := range []struct {
		ime, okidac, poruka string
		src                 probniIzvor
		dohvaceno           int
	}{
		{"dopuna objekta", `BEFORE UPDATE ON structures`, "dopuna objekta CS Probni: ", evidencijaLetvi(), 0},
		{"kota postojećeg", `BEFORE UPDATE ON stations`, "kota nule letve CS Probni: ", sKotom, 0},
		{"kota novog", `BEFORE UPDATE ON stations`, "kota nule letve CS i ustava Zmajevac: ", sKotomNovog, 0},
		{"novi objekt", `BEFORE INSERT ON structures`, "stvaranje objekta CS Zmajevac: ", evidencijaLetvi(), 0},
		{"nova ustava", `BEFORE INSERT ON structures WHEN NEW.kind = 'USTAVA'`, "stvaranje objekta Ustava Kopačevo: ", evidencijaLetvi(), 0},
		{"nova postaja", `BEFORE INSERT ON stations`, "stvaranje postaje budapest: ", evidencijaLetvi(), 0},
		{"zadnja serija", `BEFORE INSERT ON readings`, "greška pri uvozu očitanja", evidencijaLetvi(), 3},
		{"puna serija crpnih stanica", `BEFORE INSERT ON readings`, "directus:vodostaji_na_crpnim_stanicama:1:", puno, 1000},
		{"puna serija s ustavom", `BEFORE INSERT ON readings`, "directus:vodostaji_na_crpnim_stanicama:1:", skoroPuno, 1000},
		{"puna serija s vodomjerom", `BEFORE INSERT ON readings`, "directus:vodostaji_na_crpnim_stanicama:1:", doVodomjera, 1000},
	} {
		baza := kopijaBaze(t, predlozak)
		deps := depsLetvi(baza)
		deps.StvoriObjekte = true
		if _, err := baza.Exec(`CREATE TRIGGER pun_disk ` + s.okidac + ` BEGIN SELECT RAISE(ABORT, 'disk pun'); END`); err != nil {
			t.Fatal(err)
		}
		rep, err := Run(ctx, s.src, deps)
		if err == nil || !strings.Contains(err.Error(), s.poruka) || !strings.Contains(err.Error(), "disk pun") {
			t.Errorf("%s: %v", s.ime, err)
		}
		if rep.Inserted != 0 || rep.Fetched != s.dohvaceno {
			t.Errorf("%s: dohvaćeno %d, upisano %d", s.ime, rep.Fetched, rep.Inserted)
		}
	}
}

// Crpnoj stanici iz evidencije se dopune prazan kapacitet i okvirni
// vodostaji pogona, a njezina letva dobije kotu nule (Trst) kad je nema;
// upisano u programu se ne dira
func TestUvozBP16DopunjujePogonCrpneStanice(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	deps.StvoriObjekte = true
	izvor := evidencijaLetvi()
	izvor.zbirke["crpne_stanice"] = raw(
		`{"id":1,"naziv":"CS Probni","status":"published","kapacitet":"2.5 + 2x1.75","rad":"165","zaustavljanje":"70 (100)","nula_letve":"79.33"}`,
		`{"id":2,"naziv":"CS Vezana","status":"published","kapacitet":"2x2.5","rad":"od -20 do 200","zaustavljanje":"-20","nula_letve":"nije broj"}`,
		`{"id":5,"naziv":"CS Sama","status":"published","nula_letve":"80.00"}`,
	)
	vezana, err := deps.Structures.GetByCode(ctx, "bp16-cs-vezana")
	if err != nil || vezana == nil {
		t.Fatal(err)
	}
	vezana.CapacityText = "1,5"
	if err := deps.Structures.UpdateStructure(ctx, vezana); err != nil {
		t.Fatal(err)
	}
	// bez upisa izvještaj kaže što bi se dopunilo, a ništa se ne mijenja
	suho := deps
	suho.DryRun = true
	rep, err := Run(ctx, izvor, suho)
	if err != nil || len(rep.DopunjeniPogoni) != 2 || len(rep.DopunjeneKote) != 1 {
		t.Fatalf("bez upisa: %v, %v, %v", rep.DopunjeniPogoni, rep.DopunjeneKote, err)
	}
	if p, err := deps.Structures.GetByCode(ctx, "bp16-cs-probni"); err != nil || p == nil || p.CapacityText != "" || p.StationID != "" {
		t.Errorf("bez upisa objekt je promijenjen: %+v", p)
	}
	if l, err := deps.Stations.GetStationByCode(ctx, "cs-probni-letva"); err != nil || l == nil || l.ZeroDatum != nil {
		t.Errorf("bez upisa letva je dobila kotu: %+v", l)
	}
	rep, err = Run(ctx, izvor, deps)
	if err != nil {
		t.Fatal(err)
	}
	probni, err := deps.Structures.GetByCode(ctx, "bp16-cs-probni")
	if err != nil || probni == nil || probni.CapacityText != "2,5 + 2x1,75" || len(probni.Crpke()) != 3 ||
		probni.StartCm == nil || *probni.StartCm != 165 || probni.StopText != "70 (100)" || probni.StopCm == nil || *probni.StopCm != 70 {
		t.Errorf("dopunjena CS Probni: %+v, %v", probni, err)
	}
	if v, err := deps.Structures.GetByCode(ctx, "bp16-cs-vezana"); err != nil || v == nil || v.CapacityText != "1,5" || v.StartText != "od -20 do 200" || v.StartCm != nil {
		t.Errorf("CS Vezana: upisani kapacitet se mijenja ili tekst pogona nije sačuvan: %+v", v)
	}
	letva, err := deps.Stations.GetStationByCode(ctx, "cs-probni-letva")
	if err != nil || letva == nil || letva.ZeroDatum == nil || *letva.ZeroDatum != 79.33 || letva.ZeroDatumSystem != "TRST" {
		t.Errorf("kota nule letve CS Probni: %+v, %v", letva, err)
	}
	if l, err := deps.Stations.GetStationByCode(ctx, "vezana-rucno"); err != nil || l == nil || l.ZeroDatum != nil {
		t.Errorf("nečitljiva kota je upisana: %+v", l)
	}
	if len(rep.DopunjeniPogoni) != 2 || len(rep.DopunjeneKote) != 1 || !strings.Contains(rep.Summary(), "dopunjenim pogonom 2") || !strings.Contains(rep.Summary(), "kotom nule 1") {
		t.Errorf("izvještaj: %v, %v, %s", rep.DopunjeniPogoni, rep.DopunjeneKote, rep.Summary())
	}
	// drugi uvoz ne mijenja ništa, a kota koju letva već ima ostaje
	rep, err = Run(ctx, izvor, deps)
	if err != nil || len(rep.DopunjeniPogoni) != 0 || len(rep.DopunjeneKote) != 0 {
		t.Errorf("ponovljeni uvoz: %v, %v, %v", rep.DopunjeniPogoni, rep.DopunjeneKote, err)
	}
}

// Nova letva iz šifrarnika vodomjera nastaje prije povezivanja ustava, pa u
// bazi bez te letve ustava odmah dobiva nizvodnu vezu i uvoz prolazi bez
// zaustavljanja (i u pregledu bez upisa i kod stvarnog upisa)
func TestUvozBP16NovaLetvaPrijePovezivanjaUstave(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	deps.StvoriObjekte = true

	izvor := probniIzvor{zbirke: map[string][]json.RawMessage{
		"ustave":           raw(`{"id":1,"naziv":"Ustava Zmajevac","status":"published"}`),
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Zmajevac"}`),
		"vodostaji_na_ustavama": raw(
			`{"id":10,"ustava":1,"datum":"2025-07-04","vrijeme":"07:00:00","vodostaj_uzvodni":215,"vodostaj_nizvodni":148,"zapornica":"z"}`,
		),
	}}

	// bez -upisi: pregled ne javlja nedostajuću letvu i ne mijenja bazu
	suho := deps
	suho.DryRun = true
	rep, err := Run(ctx, izvor, suho)
	if err != nil {
		t.Fatalf("pregled bez upisa pao: %v (bez letve: %v)", err, rep.BezLetve)
	}
	if len(rep.BezLetve) != 0 || rep.Inserted != 1 {
		t.Errorf("pregled bez upisa: umetnuto=%d, bez letve=%v", rep.Inserted, rep.BezLetve)
	}
	if st, err := deps.Stations.GetStationByCode(ctx, "dunav-zmajevac"); err != nil || st != nil {
		t.Errorf("pregled bez upisa stvorio letvu: %+v %v", st, err)
	}
	if u, err := deps.Structures.GetByCode(ctx, "bp16-ustava-zmajevac"); err != nil || u != nil {
		t.Errorf("pregled bez upisa stvorio ustavu: %+v %v", u, err)
	}

	// stvarni upis: ustava je vezana na novu nizvodnu letvu i oba vodostaja su upisana
	rep, err = Run(ctx, izvor, deps)
	if err != nil {
		t.Fatalf("uvoz pao: %v (bez letve: %v)", err, rep.BezLetve)
	}
	if len(rep.BezLetve) != 0 || rep.Inserted != 1 {
		t.Errorf("uvoz: umetnuto=%d, bez letve=%v", rep.Inserted, rep.BezLetve)
	}
	ustava, err := deps.Structures.GetByCode(ctx, "bp16-ustava-zmajevac")
	if err != nil || ustava == nil {
		t.Fatalf("ustava nije stvorena: %+v %v", ustava, err)
	}
	if ustava.StationID != letvaID("zmajevac") || ustava.StationDownID != letvaID("dunav-zmajevac") {
		t.Errorf("veze ustave: uzvodno=%q, nizvodno=%q (očekivano %q, %q)",
			ustava.StationID, ustava.StationDownID, letvaID("zmajevac"), letvaID("dunav-zmajevac"))
	}
	ocitanja, err := deps.Readings.List(ctx, repository.ReadingFilter{StationID: letvaID("dunav-zmajevac")})
	if err != nil || len(ocitanja) != 1 || ocitanja[0].LevelCm == nil || *ocitanja[0].LevelCm != 148 {
		t.Errorf("nizvodna očitanja ustave: %+v %v", ocitanja, err)
	}
}
