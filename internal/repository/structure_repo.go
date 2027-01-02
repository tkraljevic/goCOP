package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// EntityStructures i EntitySectionStructures su nazivi entiteta u knjizi verzija
const (
	EntityStructures        = "structures"
	EntitySectionStructures = "section_structures"
)

// StructureRepository čuva registar objekata; svaki upis ostavlja verziju
type StructureRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewStructureRepository(database *sql.DB, rec *ledger.Recorder) *StructureRepository {
	return &StructureRepository{db: database, rec: rec}
}

// SektorPodrucja vraća sektor branjenog područja; nepostojeće područje javlja
// kao grešku
func (r *StructureRepository) SektorPodrucja(ctx context.Context, areaID int) (string, error) {
	return sektorPodrucja(ctx, r.db, areaID)
}

const structureColumns = `id, code, name, kind, sector_id, area_id, watercourse_code, station_id,
	zero_datum, zero_datum_system, capacity_text, start_cm, start_text, stop_cm, stop_text,
	notes, origin, latitude, longitude, created_at, updated_at, station_down_id, geometry, ima_ustavu, u_sklopu_id,
	vodotok_druge_strane, reverzibilna, ima_sifon, sifon_min_cm, broj_agregata, smjer_rada,
	prate_sektori, prate_podrucja`

func scanStructure(row rowScanner) (models.Structure, error) {
	var s models.Structure
	var idStr string
	var wc, st, zds, cap, stt, spt, notes, origin, dole, geo sql.NullString
	var prateSek, pratePod string
	var zd, lat, lon sql.NullFloat64
	var startCm, stopCm, sifonMin sql.NullInt64
	err := row.Scan(&idStr, &s.Code, &s.Name, &s.Kind, &s.SectorID, &s.AreaID, &wc, &st,
		&zd, &zds, &cap, &startCm, &stt, &stopCm, &spt, &notes, &origin, &lat, &lon, &s.CreatedAt, &s.UpdatedAt, &dole, &geo, &s.ImaUstavu, &s.USklopuID, &s.VodotokDrugeStrane, &s.Reverzibilna, &s.ImaSifon, &sifonMin, &s.BrojAgregata, &s.SmjerRada,
		&prateSek, &pratePod)
	if err != nil {
		return s, err
	}
	s.ID, _ = uuid.Parse(idStr)
	s.WatercourseCode, s.StationID, s.ZeroDatumSystem = wc.String, st.String, zds.String
	s.StationDownID = dole.String
	s.Geometry = geo.String
	s.PrateSektori, s.PratePodrucja = sektoriIzTeksta(prateSek), podrucjaIzTeksta(pratePod)
	s.CapacityText, s.StartText, s.StopText, s.Notes, s.Origin = cap.String, stt.String, spt.String, notes.String, origin.String
	if zd.Valid {
		v := zd.Float64
		s.ZeroDatum = &v
	}
	if startCm.Valid {
		v := int(startCm.Int64)
		s.StartCm = &v
	}
	if sifonMin.Valid {
		v := int(sifonMin.Int64)
		s.SifonMinCm = &v
	}
	if stopCm.Valid {
		v := int(stopCm.Int64)
		s.StopCm = &v
	}
	if lat.Valid && lon.Valid {
		a, b := lat.Float64, lon.Float64
		s.Latitude, s.Longitude = &a, &b
	}
	return s, nil
}

func getStructureTx(ctx context.Context, q rowQuerier, id string) (models.Structure, error) {
	return scanStructure(q.QueryRowContext(ctx, "SELECT "+structureColumns+" FROM structures WHERE id = ?", id))
}

// ListStructures vraća objekte, po želji sužene na sektor, područje, vrstu
// ili tekst. Za sektor i područje vraća i objekte koje ono prati
// (structure_pracenje.go); samo matične daje ListMaticne.
func (r *StructureRepository) ListStructures(ctx context.Context, sectorID string, areaID int, kind, search string) ([]models.Structure, error) {
	return r.popis(ctx, filterObjekata{sektor: sectorID, podrucje: areaID, vrsta: kind, trazi: search})
}

// decorate puni izvedena polja: dionice, naziv vodomjera, naziv područja
func (r *StructureRepository) decorate(ctx context.Context, s *models.Structure) {
	rows, err := r.db.QueryContext(ctx, `SELECT section_code FROM section_structures WHERE structure_id = ? ORDER BY section_code`, s.ID.String())
	if err == nil {
		for rows.Next() {
			var code string
			if rows.Scan(&code) == nil {
				s.SectionCodes = append(s.SectionCodes, code)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			s.SectionCodes = nil
		} else {
			models.SloziSifreDionica(s.SectionCodes)
		}
	}
	if s.StationID != "" {
		_ = r.db.QueryRowContext(ctx, `SELECT name FROM stations WHERE id = ?`, s.StationID).Scan(&s.StationName)
	}
	if s.StationDownID != "" {
		_ = r.db.QueryRowContext(ctx, `SELECT name FROM stations WHERE id = ?`, s.StationDownID).Scan(&s.StationDownName)
	}
	_ = r.db.QueryRowContext(ctx, `SELECT name FROM areas WHERE id = ?`, s.AreaID).Scan(&s.AreaName)
}

// GetStructure vraća jedan objekt ili nil
func (r *StructureRepository) GetStructure(ctx context.Context, id uuid.UUID) (*models.Structure, error) {
	s, err := getStructureTx(ctx, r.db, id.String())
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.decorate(ctx, &s)
	return &s, nil
}

// DioniceObjekta su šifre dionica objekta s branjenog područja areaID,
// zadanog identifikatorom iz registra ili nazivom (bez obzira na razmake
// oko njega i velika slova); prazan identifikator i prazan naziv ne
// zadaju nijedan objekt. Samo čita.
func (r *StructureRepository) DioniceObjekta(ctx context.Context, areaID int, id, naziv string) ([]string, error) {
	id, naziv = strings.TrimSpace(id), strings.TrimSpace(naziv)
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT ss.section_code FROM section_structures ss
		JOIN structures s ON s.id = ss.structure_id
		WHERE s.area_id = ? AND ((? <> '' AND s.id = ?) OR (? <> '' AND trim(s.name) = ? COLLATE NOCASE))
		ORDER BY ss.section_code`, areaID, id, id, naziv, naziv)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// GetByCode vraća objekt po šifri ili nil
func (r *StructureRepository) GetByCode(ctx context.Context, code string) (*models.Structure, error) {
	s, err := scanStructure(r.db.QueryRowContext(ctx, "SELECT "+structureColumns+" FROM structures WHERE code = ?", code))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.decorate(ctx, &s)
	return &s, nil
}

// CreateStructure upisuje objekt i njegovu verziju. Objekt sa šifrom bez
// zadane oznake dobiva stalnu oznaku iz šifre (db.OznakaNovogObjekta), istu na
// svakom računalu.
func (r *StructureRepository) CreateStructure(ctx context.Context, s *models.Structure) error {
	now := time.Now().UTC()
	s.CreatedAt, s.UpdatedAt = now, now

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if s.ID == uuid.Nil {
		id, err := db.OznakaNovogObjekta(ctx, tx, s.Code)
		if err != nil {
			return err
		}
		s.ID = id
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO structures (`+structureColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID.String(), s.Code, s.Name, s.Kind, s.SectorID, s.AreaID, s.WatercourseCode, s.StationID,
		s.ZeroDatum, s.ZeroDatumSystem, s.CapacityText, s.StartCm, s.StartText, s.StopCm, s.StopText,
		s.Notes, s.Origin, s.Latitude, s.Longitude, s.CreatedAt, s.UpdatedAt, s.StationDownID, s.Geometry, s.ImaUstavu, s.USklopuID, s.VodotokDrugeStrane, s.Reverzibilna, s.ImaSifon, s.SifonMinCm, s.BrojAgregata, s.SmjerRada,
		sektoriUTekst(s.PrateSektori), podrucjaUTekst(s.PratePodrucja)); err != nil {
		return fmt.Errorf("greška pri upisu objekta: %w", err)
	}
	saved, err := getStructureTx(ctx, tx, s.ID.String())
	if err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityStructures, s.ID.String(), saved); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateStructure mijenja podatke objekta; veze na dionice i geometrija se ne
// diraju, pa spremanje obrasca ne briše ucrtani nasip. Kad se promijeni naziv
// objekta, novi naziv u istoj transakciji prenosi se u dionice koje ga drže
// kao nasip.
func (r *StructureRepository) UpdateStructure(ctx context.Context, s *models.Structure) error {
	s.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	prije, err := getStructureTx(ctx, tx, s.ID.String())
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE structures SET code = ?, name = ?, kind = ?, sector_id = ?, area_id = ?,
		watercourse_code = ?, station_id = ?, zero_datum = ?, zero_datum_system = ?, capacity_text = ?,
		start_cm = ?, start_text = ?, stop_cm = ?, stop_text = ?, notes = ?, origin = ?, latitude = ?, longitude = ?,
		updated_at = ?, station_down_id = ?, ima_ustavu = ?, u_sklopu_id = ?,
		vodotok_druge_strane = ?, reverzibilna = ?, ima_sifon = ?, sifon_min_cm = ?, broj_agregata = ?, smjer_rada = ?,
		prate_sektori = ?, prate_podrucja = ? WHERE id = ?`,
		s.Code, s.Name, s.Kind, s.SectorID, s.AreaID, s.WatercourseCode, s.StationID, s.ZeroDatum, s.ZeroDatumSystem,
		s.CapacityText, s.StartCm, s.StartText, s.StopCm, s.StopText, s.Notes, s.Origin, s.Latitude, s.Longitude,
		s.UpdatedAt, s.StationDownID, s.ImaUstavu, s.USklopuID, s.VodotokDrugeStrane, s.Reverzibilna, s.ImaSifon, s.SifonMinCm, s.BrojAgregata, s.SmjerRada,
		sektoriUTekst(s.PrateSektori), podrucjaUTekst(s.PratePodrucja), s.ID.String()); err != nil {
		return fmt.Errorf("greška pri izmjeni objekta: %w", err)
	}
	saved, err := getStructureTx(ctx, tx, s.ID.String())
	if err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityStructures, s.ID.String(), saved); err != nil {
		return err
	}
	if err := r.prenesiNazivNasipaUDionice(ctx, tx, saved.ID.String(), prije.Name, saved.Name); err != nil {
		return err
	}
	return tx.Commit()
}

// SetStructureGeometry upisuje GeoJSON objekta (prazno briše crtu) i bilježi
// novu verziju u knjizi
func (r *StructureRepository) SetStructureGeometry(ctx context.Context, id uuid.UUID, geojson string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE structures SET geometry = ?, updated_at = ? WHERE id = ?`,
		geojson, time.Now().UTC(), id.String()); err != nil {
		return fmt.Errorf("greška pri upisu geometrije objekta: %w", err)
	}
	// nepostojeći objekt: čitanje vrati sql.ErrNoRows i ništa se ne bilježi
	saved, err := getStructureTx(ctx, tx, id.String())
	if err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityStructures, id.String(), saved); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteStructure skida objekt s površine; u knjizi ostaje arhiviran
func (r *StructureRepository) DeleteStructure(ctx context.Context, id uuid.UUID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getStructureTx(ctx, tx, id.String())
	if err != nil {
		return err
	}
	// kazalo veza s dionicama je izvedeno; poddionice koje su na objekt
	// pokazivale zadržavaju naziv, a veza nestaje
	if _, err := tx.ExecContext(ctx, `DELETE FROM section_structures WHERE structure_id = ?`, id.String()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM structures WHERE id = ?`, id.String()); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityStructures, id.String(), current); err != nil {
		return err
	}
	return tx.Commit()
}

type sectionStructureLink struct {
	ID          string    `json:"id"`
	SectionCode string    `json:"section_code"`
	StructureID string    `json:"structure_id"`
	CreatedAt   time.Time `json:"created_at"`
}
