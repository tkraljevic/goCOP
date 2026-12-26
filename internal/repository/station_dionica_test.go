package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

func novaBazaDionice(t *testing.T, cvor string) (*sql.DB, *ledger.Recorder, *StationRepository, *SectionRepository) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), cvor+".db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, cvor)
	return baza, rec, NewStationRepository(baza, rec), NewSectionRepository(baza, rec)
}

func TestCreateStationOnSectionRazmjenaIRedoslijed(t *testing.T) {
	ctx := context.Background()
	_, recA, stA, secA := novaBazaDionice(t, "ured-p")
	bazaB, recB, stB, secB := novaBazaDionice(t, "teren-p")

	l1 := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo"}
	l2 := &models.Station{ID: uuid.New(), Code: "bistrica", Name: "Bistrica"}
	for _, l := range []*models.Station{l1, l2} {
		if err := stA.CreateStation(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	dionica := &models.Section{
		Code:     "P.1.1",
		AreaID:   1,
		SectorID: "P",
		Parts: []models.SectionPart{
			{Seq: 1, Description: "gornji tok", StationIDs: []string{l1.ID.String()}},
			{Seq: 2, Description: "donji tok", StationIDs: []string{l2.ID.String()}},
		},
	}
	if err := secA.SaveSection(ctx, dionica); err != nil {
		t.Fatal(err)
	}

	nova := &models.Station{Code: "mlinovi", Name: "Mlinovi"}
	if err := stA.CreateStationOnSection(ctx, nova, "P.1.1"); err != nil {
		t.Fatalf("CreateStationOnSection: %v", err)
	}
	if !slices.Equal(nova.SectionCodes, []string{"P.1.1"}) {
		t.Fatalf("nova.SectionCodes = %v", nova.SectionCodes)
	}

	// Prenesi sve verzije s čvora A na čvor B (kao u stvarnoj razmjeni)
	verzije, err := recA.Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recB.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := ApplyVersions(ctx, bazaB, recB, verzije); err != nil {
		t.Fatalf("ApplyVersions na čvoru B: %v", err)
	}

	ocekivano := []string{l1.ID.String(), l2.ID.String(), nova.ID.String()}
	for ime, secRepo := range map[string]*SectionRepository{"A": secA, "B": secB} {
		sec, err := secRepo.GetSectionByCode("P.1.1")
		if err != nil || sec == nil {
			t.Fatalf("čvor %s: GetSectionByCode: %v", ime, err)
		}
		if !slices.Equal(sec.AllStationIDs(), ocekivano) {
			t.Errorf("čvor %s: AllStationIDs = %v, želi %v", ime, sec.AllStationIDs(), ocekivano)
		}
	}
	naB, err := stB.GetStationByID(ctx, nova.ID)
	if err != nil || naB == nil {
		t.Fatalf("letva nije stigla na čvor B: %v", err)
	}
	if !slices.Equal(naB.SectionCodes, []string{"P.1.1"}) {
		t.Errorf("SectionCodes na čvoru B = %v, želi [P.1.1]", naB.SectionCodes)
	}
}

func TestCreateStationOnSectionPraznePoddioniceIKazalo(t *testing.T) {
	ctx := context.Background()
	baza, _, stRepo, secRepo := novaBazaDionice(t, "ured-p")

	stara := &models.Station{ID: uuid.New(), Code: "stara-letva", Name: "Stara letva"}
	if err := stRepo.CreateStation(ctx, stara); err != nil {
		t.Fatal(err)
	}
	// Dionica bez poddionica, ali s postojećom vezom u section_stations
	if _, err := baza.Exec(`
		INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at)
		VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`
		INSERT INTO section_stations (id, section_code, station_id, created_at)
		VALUES ('veza-stara', 'P.1.1', ?, ?)
	`, stara.ID.String(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	nova := &models.Station{Code: "nova-letva", Name: "Nova letva"}
	if err := stRepo.CreateStationOnSection(ctx, nova, "P.1.1"); err != nil {
		t.Fatalf("CreateStationOnSection: %v", err)
	}
	sec, err := secRepo.GetSectionByCode("P.1.1")
	if err != nil || sec == nil {
		t.Fatalf("GetSectionByCode: %v", err)
	}
	want := []string{stara.ID.String(), nova.ID.String()}
	if !slices.Equal(sec.AllStationIDs(), want) {
		t.Errorf("AllStationIDs = %v, želi %v", sec.AllStationIDs(), want)
	}

	// Dionica bez ikakvih letava -> dodaje u prvu poddionicu
	prazna := &models.Section{
		Code:     "P.1.2",
		AreaID:   1,
		SectorID: "P",
		Parts:    []models.SectionPart{{Seq: 1, Description: "kanal Probni"}},
	}
	if err := secRepo.SaveSection(ctx, prazna); err != nil {
		t.Fatal(err)
	}
	prva := &models.Station{Code: "prva-kanala", Name: "Prva kanala"}
	if err := stRepo.CreateStationOnSection(ctx, prva, "P.1.2"); err != nil {
		t.Fatalf("dodavanje prve letve: %v", err)
	}
	sec2, err := secRepo.GetSectionByCode("P.1.2")
	if err != nil || !slices.Equal(sec2.AllStationIDs(), []string{prva.ID.String()}) {
		t.Errorf("P.1.2 AllStationIDs = %v, err=%v", sec2.AllStationIDs(), err)
	}

	// Letva čiji je ID već naveden u poddionici (npr. ponovno stvorena sa stalnom
	// oznakom) ne duplicira se u station_ids.
	stalniID := db.StableID("station", "povratna-letva")
	sec2.Parts[0].StationIDs = append(sec2.Parts[0].StationIDs, stalniID.String())
	if _, err := baza.Exec(`UPDATE sections SET parts = ? WHERE code = 'P.1.2'`,
		`[{"seq":1,"description":"kanal Probni","station_ids":["`+prva.ID.String()+`","`+stalniID.String()+`"]}]`); err != nil {
		t.Fatal(err)
	}
	povratna := &models.Station{ID: stalniID, Code: "povratna-letva", Name: "Povratna letva"}
	if err := stRepo.CreateStationOnSection(ctx, povratna, "P.1.2"); err != nil {
		t.Fatalf("povratna letva: %v", err)
	}
	sec2, err = secRepo.GetSectionByCode("P.1.2")
	if err != nil || !slices.Equal(sec2.AllStationIDs(), []string{prva.ID.String(), stalniID.String()}) {
		t.Errorf("duplicirana letva: %v err=%v", sec2.AllStationIDs(), err)
	}
}

func TestCreateStationOnSectionPonistenjeKodKvarova(t *testing.T) {
	ctx := context.Background()

	provjeriNemaLetve := func(t *testing.T, stRepo *StationRepository, sifra string) {
		t.Helper()
		st, err := stRepo.GetStationByCode(ctx, sifra)
		if err != nil || st != nil {
			t.Errorf("letva %s ostala u bazi nakon greške: %+v err=%v", sifra, st, err)
		}
	}

	t.Run("dionica ne postoji", func(t *testing.T) {
		_, _, stRepo, _ := novaBazaDionice(t, "ured-p")
		err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "nema-d", Name: "Nema dionice"}, "P.1.9")
		if err == nil {
			t.Fatal("očekivana greška za nepostojeću dionicu")
		}
		provjeriNemaLetve(t, stRepo, "nema-d")
	})

	t.Run("necitljive poddionice", func(t *testing.T) {
		baza, _, stRepo, _ := novaBazaDionice(t, "ured-p")
		if _, err := baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, parts, created_at, updated_at)
			VALUES ('P.1.1', 1, 'P', 'opis', '{lose', '2026-01-01', '2026-01-01')`); err != nil {
			t.Fatal(err)
		}
		err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "necit-d", Name: "Nečitljiva"}, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška za nečitljivu dionicu")
		}
		provjeriNemaLetve(t, stRepo, "necit-d")
	})

	t.Run("kvar citanja kazala section_stations", func(t *testing.T) {
		baza, _, stRepo, secRepo := novaBazaDionice(t, "ured-p")
		if err := secRepo.SaveSection(ctx, &models.Section{
			Code: "P.1.1", AreaID: 1, SectorID: "P",
			Parts: []models.SectionPart{{Seq: 1, Description: "rijeka"}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`DROP TABLE section_stations`); err != nil {
			t.Fatal(err)
		}
		err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "bez-kazala", Name: "Bez kazala"}, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška bez tablice section_stations")
		}
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM stations WHERE code = 'bez-kazala'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("letva ostala nakon kvara čitanja kazala: n=%d err=%v", n, err)
		}
	})

	t.Run("kvar upisa dionice", func(t *testing.T) {
		baza, _, stRepo, secRepo := novaBazaDionice(t, "ured-p")
		if err := secRepo.SaveSection(ctx, &models.Section{
			Code: "P.1.1", AreaID: 1, SectorID: "P",
			Parts: []models.SectionPart{{Seq: 1, Description: "rijeka"}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`CREATE TRIGGER kvar_dionice BEFORE UPDATE ON sections
			BEGIN SELECT RAISE(ABORT, 'upis dionice zabranjen'); END;`); err != nil {
			t.Fatal(err)
		}
		err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "kvar-upisa", Name: "Kvar upisa"}, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška kod kvara upisa dionice")
		}
		provjeriNemaLetve(t, stRepo, "kvar-upisa")
	})

	t.Run("kvar knjige verzija dionice", func(t *testing.T) {
		baza, _, stRepo, secRepo := novaBazaDionice(t, "ured-p")
		if err := secRepo.SaveSection(ctx, &models.Section{
			Code: "P.1.1", AreaID: 1, SectorID: "P",
			Parts: []models.SectionPart{{Seq: 1, Description: "rijeka"}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`CREATE TRIGGER kvar_knjige_dionice BEFORE INSERT ON record_versions
			WHEN NEW.entity = 'sections'
			BEGIN SELECT RAISE(ABORT, 'knjiga dionice puna'); END;`); err != nil {
			t.Fatal(err)
		}
		err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "kvar-knjige", Name: "Kvar knjige"}, "P.1.1")
		if err == nil {
			t.Fatal("očekivana greška kod kvara knjige verzija dionice")
		}
		provjeriNemaLetve(t, stRepo, "kvar-knjige")
	})

	// Kvarovi koje baza javi tek usred posla: letva ne smije ostati upisana
	// bez veze s dionicom.
	for ime, kvar := range map[string]string{
		"veza bez letve u kazalu": `DROP TABLE section_stations;
			CREATE TABLE section_stations (id TEXT, section_code TEXT, station_id TEXT, created_at DATETIME);
			INSERT INTO section_stations (section_code) VALUES ('P.1.1')`,
		"povijest izmjena letve se ne da upisati": `CREATE TRIGGER kvar_knjige_letve BEFORE INSERT ON record_versions
			WHEN NEW.entity = 'stations' BEGIN SELECT RAISE(ABORT, 'nema mjesta'); END`,
		"dionica nestane poslije upisa": `CREATE TRIGGER kvar_poslije_upisa AFTER INSERT ON section_stations
			BEGIN DELETE FROM sections WHERE code = NEW.section_code; END`,
		"kvar pri potvrdi": `CREATE TABLE kvar_potvrde (letva TEXT REFERENCES stations(id) DEFERRABLE INITIALLY DEFERRED);
			CREATE TRIGGER kvar_potvrde_letve AFTER INSERT ON stations
			BEGIN INSERT INTO kvar_potvrde VALUES ('nema-je'); END`,
	} {
		t.Run(ime, func(t *testing.T) {
			baza, _, stRepo, secRepo := novaBazaDionice(t, "ured-p")
			if err := secRepo.SaveSection(ctx, &models.Section{
				Code: "P.1.1", AreaID: 1, SectorID: "P",
				Parts: []models.SectionPart{{Seq: 1, Description: "rijeka"}},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := baza.Exec(kvar); err != nil {
				t.Fatal(err)
			}
			if err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "kvar-usred", Name: "Kvar usred"}, "P.1.1"); err == nil {
				t.Fatal("upis je prošao uz kvar baze")
			}
			var n int
			if err := baza.QueryRow(`SELECT COUNT(*) FROM stations WHERE code = 'kvar-usred'`).Scan(&n); err != nil || n != 0 {
				t.Errorf("letva je ostala upisana: %d %v", n, err)
			}
		})
	}

	t.Run("zatvorena baza", func(t *testing.T) {
		baza, _, stRepo, _ := novaBazaDionice(t, "ured-p")
		baza.Close()
		if err := stRepo.CreateStationOnSection(ctx, &models.Station{Code: "zatvorena", Name: "Zatvorena"}, "P.1.1"); err == nil {
			t.Fatal("očekivana greška na zatvorenoj bazi")
		}
	})
}

// Dionica s više voda ima mjerodavne letve uz svaku vodu, pa nova letva ide
// uz svoju, a ne uz zadnju poddionicu.
func TestNovaLetvaIdeUzSvojuVodu(t *testing.T) {
	dio := func(voda string, letve ...string) models.SectionPart {
		return models.SectionPart{WatercourseCode: voda, StationIDs: letve}
	}
	for ime, c := range map[string]struct {
		dijelovi []models.SectionPart
		voda     string
		zelim    int
	}{
		"prva od dviju voda":          {[]models.SectionPart{dio("rijeka-a", "1"), dio("kanal-b", "2")}, "rijeka-a", 0},
		"njezina voda još bez letve":  {[]models.SectionPart{dio("rijeka-a", "1"), dio("kanal-b"), dio("kanal-c", "3")}, "kanal-b", 1},
		"ista voda na dva dijela":     {[]models.SectionPart{dio("rijeka-a", "1"), dio("rijeka-a", "2"), dio("rijeka-a")}, "rijeka-a", 1},
		"vode letve na dionici nema":  {[]models.SectionPart{dio("rijeka-a", "1"), dio("kanal-b", "2"), dio("kanal-c")}, "potok-d", 1},
		"voda nije odabrana":          {[]models.SectionPart{dio("rijeka-a", "1"), dio("kanal-b")}, "", 0},
		"dionica bez ijedne letve":    {[]models.SectionPart{dio("rijeka-a"), dio("kanal-b")}, "", 0},
		"bez dijelova nema ni izbora": {nil, "rijeka-a", 0},
	} {
		t.Run(ime, func(t *testing.T) {
			if got := poddionicaZaLetvu(c.dijelovi, c.voda); got != c.zelim {
				t.Errorf("poddionica %d, želim %d", got, c.zelim)
			}
		})
	}
}
