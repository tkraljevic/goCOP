package repository

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// iznadGodina upiše verziju zapisa s kasnijom oznakom od svih i s vremenom
// nastanka koje se ne da pročitati. Razmjena je ne šalje, pa nije zadnja.
func iznadGodina(t *testing.T, baza *sql.DB, entitet, id string, brisanje bool, sadrzaj string) {
	t.Helper()
	_, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at, channel)
		VALUES (?, ?, ?, 'laptop-b', ?, ?, ?, '')`, oznakaU(time.Now().Add(time.Hour), 1), entitet, id, brisanje, sadrzaj, godina10000)
	nuzno(t, err)
}

// Prijava koja je u zadnjoj verziji već cijela ne upisuje se ponovno zato što
// iza te verzije stoji jedna s nemogućim vremenom.
func TestSpojenaPrijavaUzNemoguceVrijeme(t *testing.T) {
	c := racunalaSPrijavom(t, "a")[0]
	upisiKlasu(t, c, "k-1")
	iznadGodina(t, c.db, EntityPrijave, probnaPrijava, false, `{"id":"`+probnaPrijava+`"}`)
	prije := svihVerzija(t, c)
	tx, err := c.db.Begin()
	nuzno(t, err)
	nuzno(t, NewPrijavaRepository(c.db, c.rec).zabiljeziSpojenu(ctxRaz, tx, prijavaNa(t, c)))
	nuzno(t, tx.Commit())
	if n := svihVerzija(t, c); n != prije {
		t.Errorf("verzija %d, prije %d", n, prije)
	}
}

// Trag ispravka čita što je čovjek upisao iz zadnje verzije koja se da poslati.
func TestTragIspravkaUzNemoguceVrijeme(t *testing.T) {
	c := noviCvor(t, "ured")
	_, err := c.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, zabiljezeno) VALUES ('trag', 'station:proba-letva', ?, ?, ?)`,
		vrijemePunila, models.PoljeIspravakVodostaja, vrijemePunila)
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, EntityOdbacena, "trag", map[string]any{"id": "trag", "upisano": map[string]any{}})
	nuzno(t, err)
	iznadGodina(t, c.db, EntityOdbacena, "trag", false, `{"id":"trag"}`)
	tx, err := c.db.Begin()
	nuzno(t, err)
	defer tx.Rollback()
	o, err := procitajTrag(ctxRaz, tx, "trag")
	nuzno(t, err)
	if o.Upisano == nil {
		t.Error("upisano je uzeto iz verzije s nemogućim vremenom")
	}
}

// Ručno očitanje nije napušteno zbog brisanja ili drugog vremena koje piše
// samo u verziji s nemogućim vremenom nastanka.
func TestNapustenaRucnaUzNemoguceVrijeme(t *testing.T) {
	c := noviCvor(t, "ured")
	id := uuid.NewString()
	_, err := c.db.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at) VALUES (?, 'letva-1', ?, 312, ?, ?, ?)`,
		id, vrijemePunila, models.ReadingSourceManual, vrijemePunila, vrijemePunila)
	nuzno(t, err)
	napustenih := func(od time.Time) int {
		return brojRedaka(t, c.db, `SELECT count(*) FROM (`+upitNapustenihRucnih+`)`, "letva-1", models.ReadingSourceManual, od)
	}
	kasnije := vrijemePunila.Add(time.Hour)
	iznadGodina(t, c.db, EntityReadings, id, true, `{"station_id":"letva-1","source":"`+models.ReadingSourceManual+`","measured_at":"`+kasnije.Format(time.RFC3339)+`"}`)
	_, err = c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, channel) VALUES (?, ?, ?, 'ured', ?, ?, '')`,
		oznakaU(time.Now().Add(-time.Hour), 2), EntityReadings, id,
		`{"station_id":"letva-1","source":"`+models.ReadingSourceManual+`","measured_at":"`+vrijemePunila.Format(time.RFC3339)+`"}`, vrijemePunila)
	nuzno(t, err)
	if n := napustenih(kasnije); n != 0 {
		t.Errorf("nepromijenjeno očitanje: %d napuštenih", n)
	}
	_, err = c.db.Exec(`UPDATE readings SET updated_at = ? WHERE id = ?`, kasnije, id)
	nuzno(t, err)
	if n := napustenih(kasnije); n != 1 {
		t.Errorf("izmijenjeno očitanje: %d vremena, a ispravna verzija ima jedno", n)
	}
}

// Vodostaj koji je netko uklonio ostaje uklonjen i kad iza te verzije stoji
// jedna s nemogućim vremenom.
func TestUklonjenVodostajUzNemoguceVrijeme(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	rd := models.Reading{ID: uuid.New(), StationID: o.gornja, MeasuredAt: kadPreko, LevelCm: cmPreko(140), Source: models.ReadingSourceImport, Origin: "PROBNI"}
	_, err := o.repo.ImportBatch(ctxRaz, []models.Reading{rd})
	nuzno(t, err)
	nuzno(t, o.repo.Delete(ctxRaz, rd.ID))
	iznadGodina(t, o.db, EntityReadings, rd.ID.String(), false, `{"station_id":"`+o.gornja+`","level_cm":141,"source":"`+models.ReadingSourceImport+`"}`)
	if dani := uklonjeniDani(t, o, o.gornja); len(dani) != 1 {
		t.Errorf("uklonjeni vodostaji: %v", dani)
	}
}
