package repository

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Svi nazivi i brojevi u ovim provjerama su izmišljeni.

// bazaZaPostojeca otvara probnu bazu s dvije letve (Primjerovo i Druga) na
// istom kanalu, spremištem javnih očitanja i repozitorijem očitanja.
func bazaZaPostojeca(t *testing.T) (*JavniSpremiste, *ReadingRepository, *ledger.Recorder, *models.Station, *models.Station) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "postojeca.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "cvor-prvi")
	stations := NewStationRepository(baza, rec)
	readings := NewReadingRepository(baza, rec)
	ctx := context.Background()
	st1 := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", JavniURL: "https://primjer.test/1", JavniUvoz: true}
	st2 := &models.Station{ID: uuid.New(), Code: "druga", Name: "Druga", JavniURL: "https://primjer.test/2", JavniUvoz: true}
	for _, st := range []*models.Station{st1, st2} {
		if err := stations.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	return NewJavniSpremiste(baza, readings), readings, rec, st1, st2
}

// Obrisano preuzeto očitanje ostaje prepoznato u Postojeca (lokalno brisanje
// i brisanje primljeno razmjenom s drugog računala), pa ga satno preuzimanje
// ne vraća. Drugi sat istog izvora i dalje ulazi, ručni upis za isti sat
// uvijek prolazi, a obrisano ručno očitanje ne blokira preuzimanje.
func TestPostojecaPamtiObrisanoPreuzeto(t *testing.T) {
	sp, readings, _, st, _ := bazaZaPostojeca(t)
	ctx := context.Background()
	sat1 := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	sat2 := sat1.Add(time.Hour)
	sat3 := sat1.Add(2 * time.Hour)
	satRucni := sat1.Add(3 * time.Hour)
	cm1, cm2, cm3, cmR := 310, 315, 320, 305

	rd1 := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat1, LevelCm: &cm1,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	rd2 := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat2, LevelCm: &cm2,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	if _, err := sp.Upisi(ctx, []models.Reading{rd1, rd2}); err != nil {
		t.Fatal(err)
	}
	// lokalno brisanje prvog preuzetog očitanja
	if err := readings.Delete(ctx, rd1.ID); err != nil {
		t.Fatal(err)
	}
	// brisanje drugog preuzetog očitanja s drugog računala (kroz knjigu i primjenu)
	drugi := ledger.New(sp.db, "cvor-drugi")
	if _, err := drugi.Archive(ctx, sp.db, EntityReadings, rd2.ID.String(), rd2); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.db.ExecContext(ctx, `DELETE FROM readings WHERE id = ?`, rd2.ID.String()); err != nil {
		t.Fatal(err)
	}
	// obrisano ručno očitanje ne smije blokirati preuzimanje za taj sat
	rucnoBrisano := &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: satRucni, LevelCm: &cmR,
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić"}
	if err := readings.Create(ctx, rucnoBrisano); err != nil {
		t.Fatal(err)
	}
	if err := readings.Delete(ctx, rucnoBrisano.ID); err != nil {
		t.Fatal(err)
	}

	ima, err := sp.Postojeca(ctx, st.ID.String(), sat1.Add(-time.Minute), satRucni.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !ima[sat1.Unix()] {
		t.Error("lokalno obrisano preuzeto očitanje nije u Postojeca")
	}
	if !ima[sat2.Unix()] {
		t.Error("razmjenom obrisano preuzeto očitanje nije u Postojeca")
	}
	if ima[sat3.Unix()] {
		t.Error("drugi sat ne smije biti blokiran")
	}
	if ima[satRucni.Unix()] {
		t.Error("obrisano ručno očitanje ne smije blokirati preuzimanje")
	}
	// ručni upis za isti sat kao obrisano preuzeto uvijek se smije spremiti
	rucnoIsti := &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat1, LevelCm: &cm3,
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić"}
	if err := readings.Create(ctx, rucnoIsti); err != nil {
		t.Fatalf("ručni upis za obrisani sat nije uspio: %v", err)
	}
}

// Premještanje na drugu letvu i automatsko brisanje starih očitanja (bez
// spomenika brisanja) NISU brisanje krive vrijednosti, pa ne blokiraju sat.
// Nadglasani spomenik (očitanje je poslije ponovno upisano pa zaboravljeno)
// također ne blokira sat.
func TestPostojecaPremjestanjeIZaboravNeBlokiraju(t *testing.T) {
	sp, readings, _, st1, st2 := bazaZaPostojeca(t)
	ctx := context.Background()
	satPremj := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	satZaborav := satPremj.Add(time.Hour)
	satNadglasan := satPremj.Add(2 * time.Hour)
	cm := 250

	rdPremj := models.Reading{ID: uuid.New(), StationID: st1.ID.String(), MeasuredAt: satPremj, LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	rdZab := models.Reading{ID: uuid.New(), StationID: st1.ID.String(), MeasuredAt: satZaborav, LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	rdNad := models.Reading{ID: uuid.New(), StationID: st1.ID.String(), MeasuredAt: satNadglasan, LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	if _, err := sp.Upisi(ctx, []models.Reading{rdPremj, rdZab, rdNad}); err != nil {
		t.Fatal(err)
	}

	// premještanje svih na drugu letvu: st1 ne dobiva spomenik brisanja
	if _, err := readings.PremjestiNaLetvu(ctx, st1.ID.String(), st2.ID.String()); err != nil {
		t.Fatal(err)
	}
	ima1, err := sp.Postojeca(ctx, st1.ID.String(), satPremj.Add(-time.Minute), satNadglasan.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if ima1[satPremj.Unix()] {
		t.Error("premješteno očitanje ne smije blokirati staru letvu")
	}

	// automatsko brisanje starih (briše iz readings bez archived=1 spomenika)
	if _, err := sp.db.ExecContext(ctx, `DELETE FROM readings WHERE id = ?`, rdZab.ID.String()); err != nil {
		t.Fatal(err)
	}
	// nadglasani spomenik: drugi čvor obrisao, pa ovaj ponovno upisao, pa zaboravio
	drugi := ledger.New(sp.db, "cvor-drugi")
	rdNad.StationID = st2.ID.String()
	if _, err := drugi.Archive(ctx, sp.db, EntityReadings, rdNad.ID.String(), rdNad); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := readings.rec.Record(ctx, sp.db, EntityReadings, rdNad.ID.String(), rdNad); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.db.ExecContext(ctx, `DELETE FROM readings WHERE id = ?`, rdNad.ID.String()); err != nil {
		t.Fatal(err)
	}

	ima2, err := sp.Postojeca(ctx, st2.ID.String(), satPremj.Add(-time.Minute), satNadglasan.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !ima2[satPremj.Unix()] {
		t.Error("živo premješteno očitanje na novoj letvi mora biti u Postojeca")
	}
	if ima2[satZaborav.Unix()] {
		t.Error("zaboravljeno staro očitanje bez spomenika ne smije blokirati")
	}
	if ima2[satNadglasan.Unix()] {
		t.Error("nadglasani spomenik brisanja ne smije blokirati")
	}
}

// Upit obrisanih preuzetih očitanja ide po kazalima (bez punog skeniranja
// tablica readings ni record_versions). Spomenik bez čitljivog vremena ne
// zaustavlja preuzimanje, a greška čitanja baze se javlja.
func TestPostojecaKazaloIGreske(t *testing.T) {
	sp, readings, _, st, _ := bazaZaPostojeca(t)
	ctx := context.Background()
	sat := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cm := 280
	rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat, LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "izvor.test"}
	if _, err := sp.Upisi(ctx, []models.Reading{rd}); err != nil {
		t.Fatal(err)
	}
	if err := readings.Delete(ctx, rd.ID); err != nil {
		t.Fatal(err)
	}

	// provjera plana upita (explain query plan) za oba upita u Postojeca
	for ime, upit := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"readings": {
			sql:  `SELECT measured_at FROM readings WHERE station_id = ? AND measured_at BETWEEN ? AND ?`,
			args: []any{st.ID.String(), sat.Add(-time.Hour).UTC(), sat.Add(time.Hour).UTC()},
			want: "idx_readings_station_time",
		},
		"obrisana": {
			sql:  upitObrisanihPreuzetih,
			args: []any{ledger.NajmanjaOznaka(sat), st.ID.String(), models.ReadingSourceImport},
			want: "idx_versions_arhivirane",
		},
	} {
		rows, err := sp.db.QueryContext(ctx, `EXPLAIN QUERY PLAN `+upit.sql, upit.args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		spojeno := strings.Join(plan, "\n")
		t.Logf("EXPLAIN QUERY PLAN (%s):\n%s", ime, spojeno)
		if strings.Contains(spojeno, "SCAN ") || !strings.Contains(spojeno, upit.want) {
			t.Errorf("%s: upit ne ide po kazalu %s:\n%s", ime, upit.want, spojeno)
		}
	}

	// brisanje starije od razdoblja ne čita se
	ima, err := sp.Postojeca(ctx, st.ID.String(), time.Now().AddDate(0, 0, 2), time.Now().AddDate(0, 0, 3))
	if err != nil || len(ima) != 0 {
		t.Errorf("razdoblje poslije brisanja: %v, %v", ima, err)
	}

	// spomenik s nečitljivim vremenom ne pokriva nijedan sat i ne smeta
	if _, err := sp.db.ExecContext(ctx, `UPDATE record_versions SET payload = json_set(payload, '$.measured_at', 'nije-datum') WHERE archived = 1`); err != nil {
		t.Fatal(err)
	}
	if ima, err := sp.Postojeca(ctx, st.ID.String(), sat.Add(-time.Hour), sat.Add(time.Hour)); err != nil || len(ima) != 0 {
		t.Errorf("spomenik s nečitljivim vremenom: %v, %v", ima, err)
	}

	// ni spomenik bez vremena
	if _, err := sp.db.ExecContext(ctx, `UPDATE record_versions SET payload = json_remove(payload, '$.measured_at') WHERE archived = 1`); err != nil {
		t.Fatal(err)
	}
	if ima, err := sp.Postojeca(ctx, st.ID.String(), sat.Add(-time.Hour), sat.Add(time.Hour)); err != nil || len(ima) != 0 {
		t.Errorf("spomenik bez vremena: %v, %v", ima, err)
	}

	// nevaljan datum u readings javlja grešku
	if _, err := sp.db.ExecContext(ctx, `INSERT INTO readings (id, station_id, measured_at, source, created_at, updated_at)
		VALUES ('los-datum', ?, '2026-12-02 12:00:00-los', 'IMPORT', datetime('now'), datetime('now'))`, st.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Postojeca(ctx, st.ID.String(), sat.Add(-time.Hour), sat.Add(time.Hour)); err == nil {
		t.Error("nevaljan datum u readings prošao je bez greške")
	}
	if _, err := sp.db.ExecContext(ctx, `DELETE FROM readings WHERE id = 'los-datum'`); err != nil {
		t.Fatal(err)
	}

	// bez tablice record_versions dodajObrisanaPreuzeta javlja grešku
	if _, err := sp.db.ExecContext(ctx, `DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Postojeca(ctx, st.ID.String(), sat.Add(-time.Hour), sat.Add(time.Hour)); err == nil {
		t.Error("nedostajuća tablica record_versions prošla je bez greške")
	}

	// zatvorena baza javlja grešku
	sp.db.Close()
	if _, err := sp.Postojeca(ctx, st.ID.String(), sat.Add(-time.Hour), sat.Add(time.Hour)); err == nil {
		t.Error("zatvorena baza prošla je bez greške")
	}
}
