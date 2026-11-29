package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// bazaZaPremjestanje ima tri letve: Gornji i Donji Primjerak bez dionice
// (isti, prazan kanal) i Primjerovo, mjerodavno za dionicu u području 1.
func bazaZaPremjestanje(t *testing.T) (*sql.DB, *ReadingRepository) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "premjesti.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('gornji', 'GORNJI', 'Gornji Primjerak', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('donji', 'DONJI', 'Donji Primjerak', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('primjerovo', 'PRIM', 'Primjerovo', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.WriteSection(ctx, baza, &models.Section{Code: "P.1.1", AreaID: 1, SectorID: "P"}); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('veza', 'P.1.1', 'primjerovo', ?)`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	return baza, NewReadingRepository(baza, ledger.New(baza, "cvor-probni"))
}

func upisiOcitanje(t *testing.T, repo *ReadingRepository, letva string, cm int, izvor string) *models.Reading {
	t.Helper()
	rd := &models.Reading{ID: uuid.New(), StationID: letva, MeasuredAt: time.Date(2024, time.March, 1, 8, cm%60, 0, 0, models.Zagreb),
		LevelCm: &cm, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Pero Perić", SourceRef: izvor}
	if err := repo.Create(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
	return rd
}

// Očitanja s Gornjeg Primjerka prelaze na Donji pod istim identitetom, a
// zadnja verzija svakog u knjizi nosi novu letvu, pa je dobiju i drugi
// čvorovi.
func TestPremjestiNaLetvu(t *testing.T) {
	baza, repo := bazaZaPremjestanje(t)
	ctx := context.Background()
	prvo := upisiOcitanje(t, repo, "gornji", 101, "")
	drugo := upisiOcitanje(t, repo, "gornji", 102, "")
	ostaje := upisiOcitanje(t, repo, "primjerovo", 103, "")

	n, err := repo.PremjestiNaLetvu(ctx, "gornji", "donji")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("premješteno %d očitanja, a treba 2", n)
	}
	for _, rd := range []*models.Reading{prvo, drugo} {
		got, err := repo.Get(ctx, rd.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.StationID != "donji" || *got.LevelCm != *rd.LevelCm {
			t.Errorf("očitanje %s: letva %q, vodostaj %d", rd.ID, got.StationID, *got.LevelCm)
		}
		var payload string
		if err := baza.QueryRowContext(ctx, `SELECT payload FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC LIMIT 1`,
			EntityReadings, rd.ID.String()).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var u models.Reading
		if err := json.Unmarshal([]byte(payload), &u); err != nil {
			t.Fatal(err)
		}
		if u.StationID != "donji" {
			t.Errorf("zadnja verzija očitanja %s nosi letvu %q", rd.ID, u.StationID)
		}
	}
	if got, _ := repo.Get(ctx, ostaje.ID); got.StationID != "primjerovo" {
		t.Errorf("očitanje druge letve premješteno je na %q", got.StationID)
	}
	if n, err := repo.PremjestiNaLetvu(ctx, "gornji", "donji"); err != nil || n != 0 {
		t.Errorf("letva bez očitanja: %d, %v", n, err)
	}
}

// Kad bi očitanje promijenilo kanal ili je odraz objekta, ne premješta se
// ništa, ni očitanja koja bi se dala premjestiti.
func TestPremjestiNaLetvuOdbija(t *testing.T) {
	_, repo := bazaZaPremjestanje(t)
	ctx := context.Background()
	obicno := upisiOcitanje(t, repo, "gornji", 101, "")
	odraz := upisiOcitanje(t, repo, "donji", 102, models.IzvorOdrazaObjekta+"objekt-1")

	for _, c := range []struct{ ime, iz, u, poruka string }{
		{"ista letva", "gornji", "gornji", "dvije različite"},
		{"bez letve", "", "donji", "dvije različite"},
		{"drugi kanal", "gornji", "primjerovo", "kanala"},
		{"odraz objekta", "donji", "gornji", "odraz"},
	} {
		t.Run(c.ime, func(t *testing.T) {
			if _, err := repo.PremjestiNaLetvu(ctx, c.iz, c.u); err == nil || !strings.Contains(err.Error(), c.poruka) {
				t.Fatalf("greška %v, a treba sadržavati %q", err, c.poruka)
			}
		})
	}
	for rd, letva := range map[*models.Reading]string{obicno: "gornji", odraz: "donji"} {
		if got, _ := repo.Get(ctx, rd.ID); got.StationID != letva {
			t.Errorf("očitanje %s je na %q, a treba ostati na %q", rd.ID, got.StationID, letva)
		}
	}
}

// Zatvorena baza: greška se vraća, ništa se ne upisuje.
func TestPremjestiNaLetvuZatvorenaBaza(t *testing.T) {
	baza, repo := bazaZaPremjestanje(t)
	baza.Close()
	if _, err := repo.PremjestiNaLetvu(context.Background(), "gornji", "donji"); err == nil {
		t.Fatal("zatvorena baza treba vratiti grešku")
	}
}

// Svaka greška baze usred premještanja poništi sve: ni jedno očitanje ne
// promijeni letvu.
func TestPremjestiNaLetvuGreskaBaze(t *testing.T) {
	for _, c := range []struct{ ime, upit string }{
		{"nema tablice", `DROP TABLE readings`},
		{"očitanje bez oznake", `INSERT INTO readings (id, station_id, measured_at, created_at, updated_at) VALUES (NULL, 'gornji', '2024-03-01T07:00:00Z', '2024-03-01T07:00:00Z', '2024-03-01T07:00:00Z')`},
		{"nečitljivo vrijeme", `INSERT INTO readings (id, station_id, measured_at, created_at, updated_at) VALUES ('krivo', 'gornji', 'nije vrijeme', 'nije vrijeme', 'nije vrijeme')`},
		{"izmjena odbijena", `CREATE TRIGGER bez_izmjene BEFORE UPDATE OF station_id ON readings BEGIN SELECT RAISE(ABORT, 'izmjena odbijena'); END`},
		{"knjiga odbija", `CREATE TRIGGER bez_knjige BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'knjiga odbija'); END`},
	} {
		t.Run(c.ime, func(t *testing.T) {
			baza, repo := bazaZaPremjestanje(t)
			rd := upisiOcitanje(t, repo, "gornji", 101, "")
			if _, err := baza.Exec(c.upit); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.PremjestiNaLetvu(context.Background(), "gornji", "donji"); err == nil {
				t.Fatal("greška baze treba vratiti grešku")
			}
			var letva string
			if err := baza.QueryRow(`SELECT station_id FROM readings WHERE id = ?`, rd.ID.String()).Scan(&letva); err == nil && letva != "gornji" {
				t.Errorf("očitanje je ipak premješteno na %q", letva)
			}
		})
	}
}
