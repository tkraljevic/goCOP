package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntityWatercourses je naziv entiteta u knjizi verzija
const EntityWatercourses = "watercourses"

type WatercourseRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewWatercourseRepository(db *sql.DB, rec *ledger.Recorder) *WatercourseRepository {
	return &WatercourseRepository{db: db, rec: rec}
}

const (
	// dioniceVodeCTE jednom po upitu raščlanjuje poddionice svih dionica u
	// jedinstvene parove (dionica, voda), da se JSON ne čita iznova za svaku vodu.
	dioniceVodeCTE = `WITH dionice_vode AS MATERIALIZED (
		SELECT code AS section_code, watercourse_code
		FROM sections
		WHERE watercourse_code <> ''
		UNION
		SELECT s.code AS section_code, json_extract(p.value, '$.watercourse_code') AS watercourse_code
		FROM sections s, json_each(CASE WHEN json_valid(s.parts) THEN s.parts ELSE '[]' END) p
		WHERE COALESCE(json_extract(p.value, '$.watercourse_code'), '') <> ''
	)`
	// dionicaImaVoduW i dionicaImaVoduParam traže vodu po svim poddionicama
	// dionice za upite nad jednom vodom.
	dionicaImaVoduW = `(s.watercourse_code = w.code OR EXISTS (
		SELECT 1 FROM json_each(CASE WHEN json_valid(s.parts) THEN s.parts ELSE '[]' END) p
		WHERE json_extract(p.value, '$.watercourse_code') = w.code
	))`
	dionicaImaVoduParam = `(s.watercourse_code = ? OR EXISTS (
		SELECT 1 FROM json_each(CASE WHEN json_valid(s.parts) THEN s.parts ELSE '[]' END) p
		WHERE json_extract(p.value, '$.watercourse_code') = ?
	))`
)

const watercourseBaseColumns = `
	w.code, w.official_name, w.name, w.kind, w.category, w.subcategory, w.red, w.wiki_slug, w.origin,
	w.length_km, w.basin_km2, w.avg_flow_m3s, w.source, w.mouth, w.flows_into, w.notes,
	COALESCE(w.geometry, ''), w.extra_station_ids`

const watercourseColumns = watercourseBaseColumns + `,
	(SELECT COUNT(*) FROM sections s WHERE ` + dionicaImaVoduW + `),
	(SELECT COUNT(*) FROM stations st WHERE st.watercourse_code = w.code)
`

func scanWatercourse(scanner interface{ Scan(...any) error }) (models.Watercourse, error) {
	var (
		w      models.Watercourse
		length sql.NullFloat64
		basin  sql.NullFloat64
		flow   sql.NullFloat64
		extra  string
	)

	err := scanner.Scan(
		&w.Code, &w.OfficialName, &w.Name, &w.Kind, &w.Category, &w.Subcategory, &w.Red, &w.WikiSlug, &w.Origin,
		&length, &basin, &flow, &w.Source, &w.Mouth, &w.FlowsInto, &w.Notes,
		&w.Geometry, &extra,
		&w.SectionCount, &w.StationCount,
	)
	if err != nil {
		return w, err
	}

	w.LengthKm = nullFloatPtr(length)
	w.BasinKm2 = nullFloatPtr(basin)
	w.AvgFlowM3S = nullFloatPtr(flow)
	citajDio(&w.Necitljivo, extra, "dodatne letve", &w.ExtraStationIDs)

	return w, nil
}

// ListWatercourses vraća registar vodnih tijela uz filtre.
// onlyUsed ograničava popis na vode koje imaju dionicu ili postaju.
func (r *WatercourseRepository) ListWatercourses(ctx context.Context, search, category string, onlyUsed bool) ([]models.Watercourse, error) {
	query := dioniceVodeCTE + `,
	brojevi_dionica AS (
		SELECT watercourse_code, COUNT(*) AS cnt FROM dionice_vode GROUP BY watercourse_code
	),
	brojevi_letvi AS (
		SELECT watercourse_code, COUNT(*) AS cnt FROM stations WHERE watercourse_code <> '' GROUP BY watercourse_code
	)
	SELECT ` + watercourseBaseColumns + `,
		COALESCE(bd.cnt, 0),
		COALESCE(bl.cnt, 0)
	FROM watercourses w
	LEFT JOIN brojevi_dionica bd ON bd.watercourse_code = w.code
	LEFT JOIN brojevi_letvi bl ON bl.watercourse_code = w.code
	WHERE 1=1`
	var args []any

	if term := strings.TrimSpace(search); term != "" {
		query += ` AND (mala_slova(w.name) LIKE ? OR mala_slova(w.official_name) LIKE ?)`
		like := uzorakPretrage(term)
		args = append(args, like, like)
	}
	if cat := strings.TrimSpace(category); cat != "" {
		if cat == "NIJE_I_REDA" {
			query += ` AND w.category = ''`
		} else {
			query += ` AND w.category = ?`
			args = append(args, cat)
		}
	}
	if onlyUsed {
		query += ` AND (COALESCE(bd.cnt, 0) > 0 OR COALESCE(bl.cnt, 0) > 0)`
	}
	query += ` ORDER BY w.name COLLATE NOCASE`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju vodnih tijela: %w", err)
	}
	defer rows.Close()

	var waters []models.Watercourse
	for rows.Next() {
		w, err := scanWatercourse(rows)
		if err != nil {
			return nil, err
		}
		waters = append(waters, w)
	}
	sloziHrvatski(waters, func(w models.Watercourse) string { return w.Name })
	return waters, rows.Err()
}

// GetWatercourse dohvaća jedno vodno tijelo
func (r *WatercourseRepository) GetWatercourse(ctx context.Context, code string) (*models.Watercourse, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+watercourseColumns+` FROM watercourses w WHERE w.code = ?`, code)

	w, err := scanWatercourse(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju vodnog tijela: %w", err)
	}
	return &w, nil
}

// ExtraStationsJSON je zapis popisa dodatnih letvi u stupcu; prazan popis je
// prazan tekst, kakav stoji i u vodama bez njih
func ExtraStationsJSON(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// getWatercourseTx čita vodno tijelo unutar transakcije, za zapis u knjigu
// verzija kad ga je upisalo vezanje dionice
func getWatercourseTx(ctx context.Context, q rowQuerier, code string) (models.Watercourse, error) {
	return scanWatercourse(q.QueryRowContext(ctx, `SELECT `+watercourseColumns+` FROM watercourses w WHERE w.code = ?`, code))
}

// ListCategories vraća kategorije zastupljene u registru
func (r *WatercourseRepository) ListCategories(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT category FROM watercourses WHERE category <> '' ORDER BY category
	`)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju kategorija voda: %w", err)
	}
	defer rows.Close()

	var list []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// CountWatercourses vraća ukupan broj voda, broj onih u upotrebi te broj
// dionica i postaja koje još nisu vezane na registar
func (r *WatercourseRepository) CountWatercourses(ctx context.Context) (total, used, unlinkedSections, unlinkedStations int, err error) {
	err = r.db.QueryRowContext(ctx, dioniceVodeCTE+`
		SELECT
			(SELECT COUNT(*) FROM watercourses),
			(SELECT COUNT(*) FROM watercourses w WHERE
				w.code IN (SELECT watercourse_code FROM dionice_vode)
				OR w.code IN (SELECT watercourse_code FROM stations WHERE watercourse_code <> '')),
			(SELECT COUNT(*) FROM sections s WHERE s.code NOT IN (SELECT section_code FROM dionice_vode)),
			(SELECT COUNT(*) FROM stations WHERE watercourse_code = '')
	`).Scan(&total, &used, &unlinkedSections, &unlinkedStations)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("greška pri brojanju vodnih tijela: %w", err)
	}
	return total, used, unlinkedSections, unlinkedStations, nil
}

// CreateWatercourse upisuje novo vodno tijelo u registar
func (r *WatercourseRepository) CreateWatercourse(ctx context.Context, w *models.Watercourse) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO watercourses (
			code, official_name, name, kind, category, subcategory, red, wiki_slug, origin,
			length_km, basin_km2, avg_flow_m3s, source, mouth, flows_into, notes, geometry, extra_station_ids
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		w.Code, w.OfficialName, w.Name, w.Kind, w.Category, w.Subcategory, w.Red, w.WikiSlug, w.Origin,
		w.LengthKm, w.BasinKm2, w.AvgFlowM3S, w.Source, w.Mouth, w.FlowsInto, w.Notes, w.Geometry, ExtraStationsJSON(w.ExtraStationIDs),
	)
	if err != nil {
		return fmt.Errorf("greška pri unosu vodnog tijela %q: %w", w.OfficialName, err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityWatercourses, w.Code, w); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateWatercourse mijenja podatke vodnog tijela. Šifra se ne mijenja jer na
// nju pokazuju dionice i postaje.
func (r *WatercourseRepository) UpdateWatercourse(ctx context.Context, w *models.Watercourse) error {
	dosad, err := getWatercourseTx(ctx, r.db, w.Code)
	if err := smijeSePrepisati(dosad.Necitljivo, err, "vode"); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE watercourses SET
			official_name = ?, name = ?, kind = ?, category = ?, subcategory = ?, red = ?, wiki_slug = ?,
			length_km = ?, basin_km2 = ?, avg_flow_m3s = ?, source = ?, mouth = ?, flows_into = ?, notes = ?, geometry = ?,
			extra_station_ids = ?
		WHERE code = ?
	`,
		w.OfficialName, w.Name, w.Kind, w.Category, w.Subcategory, w.Red, w.WikiSlug,
		w.LengthKm, w.BasinKm2, w.AvgFlowM3S, w.Source, w.Mouth, w.FlowsInto, w.Notes, w.Geometry,
		ExtraStationsJSON(w.ExtraStationIDs), w.Code,
	)
	if err != nil {
		return fmt.Errorf("greška pri izmjeni vodnog tijela %q: %w", w.OfficialName, err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("vodno tijelo nije pronađeno")
	}
	if _, err := r.rec.Record(ctx, tx, EntityWatercourses, w.Code, w); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteWatercourse uklanja vodno tijelo s površine; u knjizi ostaje arhivirano
func (r *WatercourseRepository) DeleteWatercourse(ctx context.Context, code string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := scanWatercourse(tx.QueryRowContext(ctx,
		`SELECT `+watercourseColumns+` FROM watercourses w WHERE w.code = ?`, code))
	if err != nil && err != sql.ErrNoRows {
		return err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM watercourses WHERE code = ?`, code); err != nil {
		return fmt.Errorf("greška pri brisanju vodnog tijela: %w", err)
	}
	if _, err := r.rec.Archive(ctx, tx, EntityWatercourses, code, current); err != nil {
		return err
	}
	return tx.Commit()
}

// CountUsage vraća broj dionica i postaja vezanih na vodno tijelo
func (r *WatercourseRepository) CountUsage(ctx context.Context, code string) (sections, stations int, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM sections s WHERE `+dionicaImaVoduParam+`),
			(SELECT COUNT(*) FROM stations WHERE watercourse_code = ?)
	`, code, code, code).Scan(&sections, &stations)
	if err != nil {
		return 0, 0, fmt.Errorf("greška pri provjeri upotrebe vodnog tijela: %w", err)
	}
	return sections, stations, nil
}

// SetStationWatercourse pridružuje vodno tijelo postaji i upisuje naziv vode
// te naznaku da je vodotok potvrđen ručno
func (r *WatercourseRepository) SetStationWatercourse(ctx context.Context, stationID, watercourseCode, waterName, sourceLabel string) error {
	dosad, err := getStationTx(ctx, r.db, stationID)
	if err := smijeSePrepisati(dosad.Necitljivo, err, "letve"); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		UPDATE stations SET watercourse_code = ?, watercourse = ?, watercourse_source = ?, updated_at = ?
		WHERE id = ?
	`, watercourseCode, waterName, sourceLabel, time.Now().UTC(), stationID)
	if err != nil {
		return fmt.Errorf("greška pri pridruživanju vodotoka postaji: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("vodomjerna postaja nije pronađena")
	}

	saved, err := getStationTx(ctx, tx, stationID)
	if err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityStations, stationID, saved.ZaKnjigu()); err != nil {
		return err
	}
	return tx.Commit()
}

// ListSectionsForWatercourse vraća šifre dionica na vodnom tijelu
func (r *WatercourseRepository) ListSectionsForWatercourse(ctx context.Context, code string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT s.code FROM sections s WHERE `+dionicaImaVoduParam+` ORDER BY s.code`,
		code, code)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju dionica vodnog tijela: %w", err)
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		codes = append(codes, c)
	}
	models.SloziSifreDionica(codes)
	return codes, rows.Err()
}
