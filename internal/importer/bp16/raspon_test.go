package bp16

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// primjerica je baza čvora i izvoz BP16 s jednom crpnom stanicom, CS
// Primjerica, za uvoz zapisa s vodostajem izvan raspona
type primjerica struct {
	database *sql.DB
	readings *repository.ReadingRepository
	deps     Deps
	dir      string
}

func novaPrimjerica(t *testing.T) *primjerica {
	t.Helper()
	db.UseRepoImenik()
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "primjerica.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'Područje 16', 'VGI')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(database, "cvor-p")
	readings := repository.NewReadingRepository(database, rec)
	p := &primjerica{database: database, readings: readings, dir: t.TempDir(), deps: Deps{
		Readings:      readings,
		Stations:      repository.NewStationRepository(database, rec),
		Structures:    repository.NewStructureRepository(database, rec),
		Knjiga:        rec,
		Log:           t.Logf,
		StvoriObjekte: true,
	}}
	if err := p.deps.Stations.CreateStation(context.Background(), &models.Station{ID: db.StableID("station", "cs-primjerica"), Code: "cs-primjerica", Name: "CS Primjerica"}); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, p.dir, "crpne_stanice", []map[string]any{{"id": 1, "naziv": "CS Primjerica", "status": "published"}})
	for _, prazna := range []string{"ustave", "vodomjerna_letva", "vodostaji_na_ustavama", "ostali_vodostaji"} {
		writeJSON(t, p.dir, prazna, []map[string]any{})
	}
	return p
}

// letva je ključ crpne stanice za stranicu letve
func (p *primjerica) letva(t *testing.T) string {
	t.Helper()
	var letva string
	if err := p.database.QueryRow(`SELECT 'structure:' || id FROM structures WHERE name = 'CS Primjerica'`).Scan(&letva); err != nil {
		t.Fatal(err)
	}
	return letva
}

// Uvoz iz BP16 prima isti raspon kao ručni upis. Tipfeler u staroj
// evidenciji (21 500 umjesto 215) ne ulazi, nego se bilježi za stranicu
// letve i ispiše. Stanje i sati iz istog zapisa ostaju. Prije je jedan
// nemoguć vodostaj odbacio cijeli zapis.
func TestUvozBP16NeUpisujeVodostajIzvanRaspona(t *testing.T) {
	p := novaPrimjerica(t)
	ctx := context.Background()
	writeJSON(t, p.dir, "vodostaji_na_crpnim_stanicama", []map[string]any{
		{"id": 10, "crpna_stanica": 1, "datum": "2026-09-04", "vrijeme": "07:00:00", "vodostaj": 215, "napomena": "Očitao Pero Perić."},
		{"id": 11, "crpna_stanica": 1, "datum": "2026-09-05", "vrijeme": "07:00:00", "vodostaj": 21500, "napomena": "Očitao Pero Perić."},
		{"id": 12, "crpna_stanica": 1, "datum": "2026-09-06", "vrijeme": "07:00:00", "vodostaj": 21600, "stanje_cs": "kvar", "ag_1": 7},
	})
	rep := dvaputUvezi(t, DirSource{Dir: p.dir}, p.deps)
	if !strings.HasPrefix(rep.Summary(), "pročitano 3, upisano 2, već postojalo 0, nije upisano zbog raspona: vrijednosti 2, cijelih zapisa 1") {
		t.Fatalf("sažetak: %s", rep.Summary())
	}
	if got := redciUpita(t, p.database, `SELECT COALESCE(level_cm, '–') || ' ' || structure_state || ' ' || COALESCE(ag_hours_1, '–') || ' ' || note
		FROM readings ORDER BY measured_at, level_cm`); !slices.Equal(got, []string{"–  – ", "215  – ", "– KVAR 7 BP16, nije upisano zbog raspona: " +
		"CS Primjerica (unutarnja strana), 6. 9. 2026. 07:00, vodostaji_na_crpnim_stanicama, zapis 12: 21600 cm"}) {
		t.Errorf("upisano %q", got)
	}
	s, err := p.readings.SazetakOdbacenih(ctx, p.letva(t))
	if err != nil || s == nil || s.Broj != 2 || s.Zadnja.Opis != "21600 cm" || s.IzvorLabel() != "evidencija VGI Baranja" {
		t.Errorf("sažetak: %+v, %v", s, err)
	}

	// zapis koji nije upisan uvoz upiše kad se u evidenciji ispravi, a
	// ispravak upisanog zapisa ispiše kao razliku
	writeJSON(t, p.dir, "vodostaji_na_crpnim_stanicama", []map[string]any{
		{"id": 11, "crpna_stanica": 1, "datum": "2026-09-05", "vrijeme": "07:00:00", "vodostaj": 216, "napomena": "Očitao Pero Perić."},
		{"id": 12, "crpna_stanica": 1, "datum": "2026-09-06", "vrijeme": "07:00:00", "vodostaj": 217, "stanje_cs": "kvar", "ag_1": 7},
	})
	rep = dvaputUvezi(t, DirSource{Dir: p.dir}, p.deps)
	if rep.Inserted != 1 || rep.Skipped != 1 || len(rep.Razlike) != 1 ||
		!strings.HasPrefix(rep.Razlike[0], "CS Primjerica, 6. 9. 2026. 07:00: vodostaj BP16 217, goCOP –; napomena BP16 –, goCOP BP16, nije upisano zbog raspona") {
		t.Errorf("ispravljeni zapisi: %s, %q", rep.Summary(), rep.Razlike)
	}
}

// Jedan nemoguć vodostaj ne odbacuje ostatak zapisa: drugi vodostaj ustave,
// zapornica, stanje i napomena se upišu. Zapis kojem ne ostane ništa ne
// upisuje se. Svaki je naveden poimence, a ponovljeni uvoz ne dodaje ništa.
func TestUvozBP16NemogucVodostajNeOdbacujeZapis(t *testing.T) {
	_, deps := registarLetvi(t)
	deps.StvoriObjekte = true
	for sifra, dan := range map[string]int{"probna-niz": 4, "probna-uzv": 5} {
		vecUpisano(t, deps, models.Reading{StationID: letvaID(sifra), MeasuredAt: uJutro(dan), LevelCm: cm(141), Source: models.ReadingSourceManual})
	}
	src := evidencijaLetvi()
	src.zbirke["vodostaji_na_crpnim_stanicama"] = raw(
		`{"id":1,"crpna_stanica":2,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":99999,"napomena":"Telemetrija"}`)
	src.zbirke["vodostaji_na_ustavama"] = raw(
		`{"id":1,"ustava":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj_uzvodni":-9999,"vodostaj_nizvodni":131,"zapornica":"o"}`,
		`{"id":2,"ustava":1,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj_uzvodni":132,"vodostaj_nizvodni":99999}`,
		`{"id":3,"ustava":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj_uzvodni":-9999,"vodostaj_nizvodni":88888}`,
		// drugi vodostaj ne ide jer ga letva već ima
		`{"id":4,"ustava":1,"datum":"2025-06-04","vrijeme":"07:00:00","vodostaj_uzvodni":-9999,"vodostaj_nizvodni":134}`,
		// letva nemogućeg vodostaja za taj trenutak već ima očitanje
		`{"id":5,"ustava":1,"datum":"2025-06-05","vrijeme":"07:00:00","vodostaj_uzvodni":-9999,"vodostaj_nizvodni":135}`)
	src.zbirke["ostali_vodostaji"] = raw(
		`{"id":1,"vodomjer":2,"datum":"2125-06-01","vrijeme":"07:00:00","vodostaj":310,"napomena":"proba"}`,
		`{"id":2,"vodomjer":2,"datum":"2025-06-02","vrijeme":"07:00:00","vodostaj":4000,"napomena":"letva pod ledom"}`,
		`{"id":3,"vodomjer":2,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":4001,"napomena":"Telemetrija"}`)
	rep := dvaputUvezi(t, src, deps)
	if !strings.HasPrefix(rep.Summary(), "pročitano 9, upisano 4, već postojalo 0, vodostaja za trenutak koji letva već ima 1, "+
		"nije upisano zbog raspona: vrijednosti 10, cijelih zapisa 4") {
		t.Fatalf("sažetak: %s", rep.Summary())
	}
	const cs, ustave, ostali = "vodostaji_na_crpnim_stanicama", "vodostaji_na_ustavama", "ostali_vodostaji"
	imena := []string{
		"CS Vezana (unutarnja strana), 1. 6. 2025. 07:00, " + cs + ", zapis 1: 99999 cm. Zapis se ne upisuje",
		"Ustava Probna (uzvodno), 1. 6. 2025. 07:00, " + ustave + ", zapis 1: -9999 cm",
		"Ustava Probna (nizvodno), 2. 6. 2025. 07:00, " + ustave + ", zapis 2: 99999 cm",
		"Ustava Probna (uzvodno), 3. 6. 2025. 07:00, " + ustave + ", zapis 3: -9999 cm; " +
			"Ustava Probna (nizvodno), 3. 6. 2025. 07:00, " + ustave + ", zapis 3: 88888 cm. Zapis se ne upisuje",
		"Ustava Probna (uzvodno), 4. 6. 2025. 07:00, " + ustave + ", zapis 4: -9999 cm",
		"Ustava Probna (uzvodno), 5. 6. 2025. 07:00, " + ustave + ", zapis 5: -9999 cm",
		"Dunav - Budapest (HU), 1. 6. 2125. 07:00, " + ostali + ", zapis 1: nemoguće vrijeme. Zapis se ne upisuje",
		"Dunav - Budapest (HU), 2. 6. 2025. 07:00, " + ostali + ", zapis 2: 4000 cm",
		"Dunav - Budapest (HU), 3. 6. 2025. 07:00, " + ostali + ", zapis 3: 4001 cm. Zapis se ne upisuje",
	}
	if !slices.Equal(rep.IzvanRasponaZapisi, imena) {
		t.Errorf("izvan raspona:\n%s", strings.Join(rep.IzvanRasponaZapisi, "\n"))
	}
	for _, ime := range imena {
		if !imaRedak(rep.Ispis(), "Nije upisano zbog raspona: "+ime) {
			t.Errorf("u ispisu nema %q", ime)
		}
	}
	for sifra, ocekivano := range map[string]string{
		"vezana-rucno": "", "probna-uzv": "5. 6. 141, 2. 6. 132", "probna-niz": "5. 6. 135, 4. 6. 141, 1. 6. 131", "budapest": "2. 6. –"} {
		var ima []string
		for _, rd := range ocitanjaLetve(t, deps, sifra) {
			ima = append(ima, rd.MeasuredAt.In(models.Zagreb).Format("2. 1. ")+iliCrtica(tekstBroja(rd.LevelCm)))
		}
		if got := strings.Join(ima, ", "); got != ocekivano {
			t.Errorf("letva %s: %s, očekivano %s", sifra, got, ocekivano)
		}
	}
	if r := redakLetve(t, rep, "Ustava Probna (uzvodno)"); r.Procitano != 5 || r.Novo.Broj != 1 || *r.Najmanje != 132 {
		t.Errorf("redak tablice: %+v", r)
	}
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 4 || len(rep.Razlike) != 0 || len(rep.IzvanRasponaZapisi) != 5 {
		t.Errorf("ponovljeni uvoz: %s, %q, %q", rep.Summary(), rep.Razlike, rep.IzvanRasponaZapisi)
	}

	// neupisan zapis uređaja upiše se kad se u evidenciji ispravi: naš
	// zapis o odbačenom ne znači da je kriv i ispravljeni vodostaj
	src.zbirke["ostali_vodostaji"] = raw(`{"id":3,"vodomjer":2,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":401,"napomena":"Telemetrija"}`)
	if rep := dvaputUvezi(t, src, deps); rep.Inserted != 1 || rep.Krivo != 0 {
		t.Errorf("ispravljeni zapis uređaja: %s", rep.Summary())
	}
}

// Kad se zapis o odbačenoj vrijednosti ne može upisati, uvoz staje prije
// upisa očitanja: poslije ga više ne bi dopunio.
func TestUvozBP16OdbacenoSeNeMozeZapisati(t *testing.T) {
	baza, deps := registarLetvi(t)
	if _, err := baza.Exec(`CREATE TRIGGER smeta BEFORE INSERT ON odbacena_ocitanja BEGIN SELECT RAISE(ABORT, 'proba'); END`); err != nil {
		t.Fatal(err)
	}
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice": raw(`{"id":1,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(
			`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":-9999,"stanje_cs":"kvar"}`),
	}}
	if rep, err := Run(context.Background(), src, deps); err == nil || rep.Inserted != 0 {
		t.Errorf("uvoz bez zapisa o odbačenom: %s, %v", rep.Summary(), err)
	}
	if n := redciUpita(t, baza, `SELECT COUNT(*) FROM readings`); n[0] != "0" {
		t.Errorf("upisano %s očitanja", n[0])
	}
}
