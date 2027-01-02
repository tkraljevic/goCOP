package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Nazivi entiteta teritorijalnih jedinica u knjizi verzija
const (
	EntityCounties           = "counties"
	EntityMunicipalities     = "municipalities"
	EntitySettlements        = "settlements"
	EntitySectionTerritories = "section_territories"
)

type TerritoryRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewTerritoryRepository(db *sql.DB, rec *ledger.Recorder) *TerritoryRepository {
	return &TerritoryRepository{db: db, rec: rec}
}

func getCountyTx(ctx context.Context, q rowQuerier, id int) (models.County, error) {
	var c models.County
	var code, seat, prefect, email, phone sql.NullString
	var area, pop sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, code, name, seat, prefect, area_sqkm, population, email, phone, website FROM counties WHERE id = ?`, id).
		Scan(&c.ID, &code, &c.Name, &seat, &prefect, &area, &pop, &email, &phone, &c.Website)
	if err != nil {
		return c, err
	}
	c.Code, c.Seat, c.Prefect, c.Email, c.Phone = code.String, seat.String, prefect.String, email.String, phone.String
	c.AreaSqKm, c.Population = int(area.Int64), int(pop.Int64)
	return c, nil
}

func getMunicipalityTx(ctx context.Context, q rowQuerier, id int) (models.Municipality, error) {
	var m models.Municipality
	var headTitle, headName, postal sql.NullString
	var area sql.NullFloat64
	var pop sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, county_id, name, type, head_title, head_name, postal_code, area_sqkm, population, email, phone, website FROM municipalities WHERE id = ?`, id).
		Scan(&m.ID, &m.CountyID, &m.Name, &m.Type, &headTitle, &headName, &postal, &area, &pop, &m.Email, &m.Phone, &m.Website)
	if err != nil {
		return m, err
	}
	m.HeadTitle, m.HeadName, m.PostalCode = headTitle.String, headName.String, postal.String
	m.AreaSqKm, m.Population = area.Float64, int(pop.Int64)
	return m, nil
}

func getSettlementTx(ctx context.Context, q rowQuerier, id int) (models.Settlement, error) {
	var st models.Settlement
	var postal sql.NullString
	var pop sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, municipality_id, county_id, name, postal_code, population FROM settlements WHERE id = ?`, id).
		Scan(&st.ID, &st.MunicipalityID, &st.CountyID, &st.Name, &postal, &pop)
	if err != nil {
		return st, err
	}
	st.PostalCode, st.Population = postal.String, int(pop.Int64)
	return st, nil
}

// archiveSectionTerritories briše kazalo veza dionica s jedinicom koja
// nestaje; kazalo je izvedeno iz poddionica, pa se ne arhivira zasebno
func (r *TerritoryRepository) archiveSectionTerritories(ctx context.Context, tx *sql.Tx, where string, arg any) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM section_territories WHERE "+where, arg)
	return err
}

// ListCounties vraća sve županije sortirane po redoslijedu/nazivu
func (r *TerritoryRepository) ListCounties(ctx context.Context) ([]models.County, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, code, name, seat, prefect, area_sqkm, population, email, phone, website
		FROM counties
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu županija: %w", err)
	}
	defer rows.Close()

	var list []models.County
	for rows.Next() {
		var c models.County
		var code, prefect, email, phone sql.NullString
		var area, pop sql.NullInt64

		if err := rows.Scan(&c.ID, &code, &c.Name, &c.Seat, &prefect, &area, &pop, &email, &phone, &c.Website); err != nil {
			return nil, err
		}
		c.Code = code.String
		c.Prefect = prefect.String
		c.AreaSqKm = int(area.Int64)
		c.Population = int(pop.Int64)
		c.Email = email.String
		c.Phone = phone.String

		list = append(list, c)
	}
	return list, rows.Err()
}

// GetCountyByID vraća pojedinu županiju
func (r *TerritoryRepository) GetCountyByID(ctx context.Context, id int) (*models.County, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, code, name, seat, prefect, area_sqkm, population, email, phone, website
		FROM counties
		WHERE id = ?
	`, id)

	var c models.County
	var code, prefect, email, phone sql.NullString
	var area, pop sql.NullInt64

	if err := row.Scan(&c.ID, &code, &c.Name, &c.Seat, &prefect, &area, &pop, &email, &phone, &c.Website); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	c.Code = code.String
	c.Prefect = prefect.String
	c.AreaSqKm = int(area.Int64)
	c.Population = int(pop.Int64)
	c.Email = email.String
	c.Phone = phone.String

	return &c, nil
}

// ListMunicipalities dohvaća gradove i općine (uz opcionalno filtriranje po županiji, tipu i pretrazi)
func (r *TerritoryRepository) ListMunicipalities(ctx context.Context, countyID int, mType string, query string) ([]models.Municipality, error) {
	queryBuilder := `
		SELECT m.id, m.county_id, c.name, m.name, m.type, m.head_title, m.head_name, m.postal_code, m.area_sqkm, m.population,
		       m.email, m.phone, m.website
		FROM municipalities m
		JOIN counties c ON m.county_id = c.id
		WHERE 1=1
	`
	var args []interface{}

	if countyID > 0 {
		queryBuilder += " AND m.county_id = ?"
		args = append(args, countyID)
	}
	if mType != "" {
		queryBuilder += " AND m.type = ?"
		args = append(args, strings.ToUpper(mType))
	}
	if strings.TrimSpace(query) != "" {
		queryBuilder += " AND (mala_slova(m.name) LIKE ? OR mala_slova(c.name) LIKE ? OR mala_slova(m.postal_code) LIKE ? OR mala_slova(m.head_name) LIKE ?)"
		searchTerm := uzorakPretrage(strings.TrimSpace(query))
		args = append(args, searchTerm, searchTerm, searchTerm, searchTerm)
	}

	queryBuilder += " ORDER BY m.name ASC"

	rows, err := r.db.QueryContext(ctx, queryBuilder, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu općina/gradova: %w", err)
	}
	defer rows.Close()

	var list []models.Municipality
	for rows.Next() {
		var m models.Municipality
		var headTitle, headName, postalCode sql.NullString
		var area sql.NullFloat64
		var pop sql.NullInt64

		if err := rows.Scan(&m.ID, &m.CountyID, &m.CountyName, &m.Name, &m.Type, &headTitle, &headName, &postalCode, &area, &pop,
			&m.Email, &m.Phone, &m.Website); err != nil {
			return nil, err
		}
		m.HeadTitle = headTitle.String
		m.HeadName = headName.String
		m.PostalCode = postalCode.String
		m.AreaSqKm = area.Float64
		m.Population = int(pop.Int64)

		list = append(list, m)
	}
	sloziHrvatski(list, func(m models.Municipality) string { return m.Name })
	return list, rows.Err()
}

// ListSettlements dohvaća naselja za određeni grad/općinu ili županiju
func (r *TerritoryRepository) ListSettlements(ctx context.Context, municipalityID int, countyID int, query string) ([]models.Settlement, error) {
	queryBuilder := `
		SELECT id, municipality_id, county_id, name, postal_code, population
		FROM settlements
		WHERE 1=1
	`
	var args []interface{}

	if municipalityID > 0 {
		queryBuilder += " AND municipality_id = ?"
		args = append(args, municipalityID)
	}
	if countyID > 0 {
		queryBuilder += " AND county_id = ?"
		args = append(args, countyID)
	}
	if strings.TrimSpace(query) != "" {
		queryBuilder += " AND (mala_slova(name) LIKE ? OR mala_slova(postal_code) LIKE ?)"
		searchTerm := uzorakPretrage(strings.TrimSpace(query))
		args = append(args, searchTerm, searchTerm)
	}

	queryBuilder += " ORDER BY name ASC"

	rows, err := r.db.QueryContext(ctx, queryBuilder, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu naselja: %w", err)
	}
	defer rows.Close()

	var list []models.Settlement
	for rows.Next() {
		var s models.Settlement
		var postalCode sql.NullString
		var pop sql.NullInt64

		if err := rows.Scan(&s.ID, &s.MunicipalityID, &s.CountyID, &s.Name, &postalCode, &pop); err != nil {
			return nil, err
		}
		s.PostalCode = postalCode.String
		s.Population = int(pop.Int64)

		list = append(list, s)
	}
	sloziHrvatski(list, func(s models.Settlement) string { return s.Name })
	return list, rows.Err()
}

// GetSectionTerritories dohvaća sva povezana naselja/općine za dionicu
func (r *TerritoryRepository) GetSectionTerritories(ctx context.Context, sectionCode string) ([]models.SectionTerritory, error) {
	query := `
		SELECT st.id, st.section_code, st.county_id, st.municipality_id, st.settlement_id,
		       c.name AS county_name,
		       m.name AS municipality_name, m.type AS municipality_type,
		       COALESCE(s.name, '') AS settlement_name,
		       st.created_at
		FROM section_territories st
		JOIN counties c ON st.county_id = c.id
		JOIN municipalities m ON st.municipality_id = m.id
		LEFT JOIN settlements s ON st.settlement_id = s.id
		WHERE st.section_code = ?
		ORDER BY c.name ASC, m.name ASC, s.name ASC
	`
	rows, err := r.db.QueryContext(ctx, query, sectionCode)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu teritorija za dionicu %s: %w", sectionCode, err)
	}
	defer rows.Close()

	var list []models.SectionTerritory
	for rows.Next() {
		var item models.SectionTerritory
		var settID sql.NullInt64

		if err := rows.Scan(
			&item.ID, &item.SectionCode, &item.CountyID, &item.MunicipalityID, &settID,
			&item.CountyName, &item.MunicipalityName, &item.MunicipalityType, &item.SettlementName,
			&item.CreatedAt,
		); err != nil {
			return nil, err
		}
		if settID.Valid {
			val := int(settID.Int64)
			item.SettlementID = &val
		}
		list = append(list, item)
	}
	sloziTeritorijeDionice(list)
	return list, rows.Err()
}

// GetTerritoryCounts vraća ukupan broj županija, gradova/općina i naselja
func (r *TerritoryRepository) GetTerritoryCounts(ctx context.Context) (int, int, int, error) {
	var counties, munis, settlements int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM counties").Scan(&counties); err != nil {
		return 0, 0, 0, err
	}
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM municipalities").Scan(&munis); err != nil {
		return 0, 0, 0, err
	}
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM settlements").Scan(&settlements); err != nil {
		return 0, 0, 0, err
	}
	return counties, munis, settlements, nil
}

const (
	// Raspon izvedenih brojeva novih županija, općina i naselja: odvojen od
	// postojećih malih brojeva i stane u 32-bitni predznačeni cijeli broj.
	minBrojTeritorija     = 100_000_000
	rasponBrojaTeritorija = uint64(math.MaxInt32 - minBrojTeritorija + 1)
)

var provjeraPovrsineTeritorija = map[string]string{
	EntityCounties:       `SELECT EXISTS (SELECT 1 FROM counties WHERE id = ?)`,
	EntityMunicipalities: `SELECT EXISTS (SELECT 1 FROM municipalities WHERE id = ?)`,
	EntitySettlements:    `SELECT EXISTS (SELECT 1 FROM settlements WHERE id = ?)`,
}

type zapisTeritorija struct {
	Name           string `json:"name"`
	CountyID       int    `json:"county_id"`
	MunicipalityID int    `json:"municipality_id"`
}

// brojTeritorija računa deterministički broj nove teritorijalne jedinice iz
// vrste, broja roditelja, normaliziranog naziva i rednog pokušaja.
func brojTeritorija(entitet string, roditelj int, naziv string, pokusaj int) int {
	kljuc := entitet + "\x00" + strconv.Itoa(roditelj) + "\x00" + normalizirajIme(naziv)
	if pokusaj > 0 {
		kljuc += "\x00" + strconv.Itoa(pokusaj)
	}
	h := sha256.Sum256([]byte(kljuc))
	return minBrojTeritorija + int(binary.BigEndian.Uint64(h[:8])%rasponBrojaTeritorija)
}

// odaberiBrojTeritorija u tekućoj transakciji bira prvi slobodan izvedeni
// broj za novu županiju, općinu ili naselje.
func odaberiBrojTeritorija(ctx context.Context, tx *sql.Tx, entitet string, roditelj int, naziv string) (int, error) {
	cilj := normalizirajIme(naziv)
	for pokusaj := 0; ; pokusaj++ {
		id := brojTeritorija(entitet, roditelj, naziv, pokusaj)
		zauzet, err := brojTeritorijaZauzet(ctx, tx, entitet, id, roditelj, cilj)
		if err != nil {
			return 0, err
		}
		if !zauzet {
			return id, nil
		}
	}
}

// brojTeritorijaZauzet javlja je li broj id već upisan na površini ili ga u
// povijesti izmjena drži druga teritorijalna jedinica.
func brojTeritorijaZauzet(ctx context.Context, tx *sql.Tx, entitet string, id, roditelj int, cilj string) (bool, error) {
	var ima bool
	if err := tx.QueryRowContext(ctx, provjeraPovrsineTeritorija[entitet], id).Scan(&ima); err != nil || ima {
		return ima, err
	}
	return brojZauzetUPovijesti(ctx, tx, entitet, id, roditelj, cilj)
}

// brojZauzetUPovijesti provjerava pripada li broj id u knjizi verzija
// drugoj jedinici (uključujući obrisane); prazan ili nečitljiv zapis bez
// starijeg naziva smatra zauzetim.
func brojZauzetUPovijesti(ctx context.Context, tx *sql.Tx, entitet string, id, roditelj int, cilj string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT payload FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id DESC`, entitet, strconv.Itoa(id))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	imaRedak := false
	for rows.Next() {
		imaRedak = true
		var sadrzaj string
		if err := rows.Scan(&sadrzaj); err != nil {
			return false, err
		}
		z, ok := citajZapisTeritorija(sadrzaj)
		if !ok {
			continue
		}
		return !istiIdentitetTeritorija(entitet, z, roditelj, cilj), nil
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return imaRedak, nil
}

// citajZapisTeritorija čita naziv i roditelja teritorijalne jedinice iz
// sadržaja verzije u knjizi; vraća false kad sadržaj nema naziv.
func citajZapisTeritorija(sadrzaj string) (zapisTeritorija, bool) {
	var z zapisTeritorija
	if json.Unmarshal([]byte(sadrzaj), &z) != nil || normalizirajIme(z.Name) == "" {
		return zapisTeritorija{}, false
	}
	return z, true
}

// istiIdentitetTeritorija javlja opisuje li zapis iz povijesti istu
// teritorijalnu jedinicu po normaliziranom nazivu i broju roditelja.
func istiIdentitetTeritorija(entitet string, z zapisTeritorija, roditelj int, cilj string) bool {
	if normalizirajIme(z.Name) != cilj {
		return false
	}
	switch entitet {
	case EntityMunicipalities:
		return z.CountyID == roditelj
	case EntitySettlements:
		return z.MunicipalityID == roditelj
	default:
		return true
	}
}

// CreateCounty dodaje novu županiju
func (r *TerritoryRepository) CreateCounty(ctx context.Context, c *models.County) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	id, err := odaberiBrojTeritorija(ctx, tx, EntityCounties, 0, c.Name)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju županije: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO counties (id, code, name, seat, prefect, area_sqkm, population, email, phone, website)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, c.Code, c.Name, c.Seat, c.Prefect, c.AreaSqKm, c.Population, c.Email, c.Phone, c.Website)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju županije: %w", err)
	}
	c.ID = id
	if err := zabiljeziSDjecom(ctx, tx, r.rec, EntityCounties, strconv.Itoa(c.ID), c); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateCounty ažurira postojeću županiju
func (r *TerritoryRepository) UpdateCounty(ctx context.Context, c *models.County) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE counties
		SET code = ?, name = ?, seat = ?, prefect = ?, area_sqkm = ?, population = ?, email = ?, phone = ?, website = ?
		WHERE id = ?
	`, c.Code, c.Name, c.Seat, c.Prefect, c.AreaSqKm, c.Population, c.Email, c.Phone, c.Website, c.ID); err != nil {
		return fmt.Errorf("greška pri ažuriranju županije: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityCounties, strconv.Itoa(c.ID), c); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteCounty uklanja županiju s površine; u knjizi ostaje arhivirana
func (r *TerritoryRepository) DeleteCounty(ctx context.Context, id int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getCountyTx(ctx, tx, id)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM counties WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityCounties, strconv.Itoa(id), current); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateMunicipality dodaje novi grad ili općinu
func (r *TerritoryRepository) CreateMunicipality(ctx context.Context, m *models.Municipality) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	id, err := odaberiBrojTeritorija(ctx, tx, EntityMunicipalities, m.CountyID, m.Name)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju grada/općine: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO municipalities (id, county_id, name, type, head_title, head_name, postal_code, area_sqkm, population, email, phone, website)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, m.CountyID, m.Name, m.Type, m.HeadTitle, m.HeadName, m.PostalCode, m.AreaSqKm, m.Population, m.Email, m.Phone, m.Website)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju grada/općine: %w", err)
	}
	m.ID = id
	if err := zabiljeziSDjecom(ctx, tx, r.rec, EntityMunicipalities, strconv.Itoa(m.ID), m); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateMunicipality ažurira grad ili općinu. Kad se općini promijeni županija,
// u istoj transakciji mijenja županiju njezinim naseljima (koja već nisu u
// novoj županiji) i njihovim vezama s dionicama te svaku promjenu zapisuje u
// knjigu verzija.
func (r *TerritoryRepository) UpdateMunicipality(ctx context.Context, m *models.Municipality) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := r.azurirajOpcinuTx(ctx, tx, m); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *TerritoryRepository) azurirajOpcinuTx(ctx context.Context, tx *sql.Tx, m *models.Municipality) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE municipalities
		SET county_id = ?, name = ?, type = ?, head_title = ?, head_name = ?, postal_code = ?, area_sqkm = ?, population = ?,
			email = ?, phone = ?, website = ?
		WHERE id = ?
	`, m.CountyID, m.Name, m.Type, m.HeadTitle, m.HeadName, m.PostalCode, m.AreaSqKm, m.Population, m.Email, m.Phone, m.Website, m.ID); err != nil {
		return fmt.Errorf("greška pri ažuriranju grada/općine: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityMunicipalities, strconv.Itoa(m.ID), m); err != nil {
		return err
	}
	if err := r.premjestiNaseljaOpcine(ctx, tx, m.ID, m.CountyID); err != nil {
		return err
	}
	return r.premjestiVezeDionicaOpcine(ctx, tx, m.ID, m.CountyID)
}

func (r *TerritoryRepository) premjestiNaseljaOpcine(ctx context.Context, tx *sql.Tx, muniID, countyID int) error {
	naselja, err := naseljaOpcineIzvanZupanije(ctx, tx, muniID, countyID)
	if err != nil {
		return err
	}
	for _, st := range naselja {
		st.CountyID = countyID
		if _, err := tx.ExecContext(ctx, `UPDATE settlements SET county_id = ? WHERE id = ?`, countyID, st.ID); err != nil {
			return err
		}
		if _, err := r.rec.Record(ctx, tx, EntitySettlements, strconv.Itoa(st.ID), st); err != nil {
			return err
		}
	}
	return nil
}

func naseljaOpcineIzvanZupanije(ctx context.Context, tx *sql.Tx, muniID, countyID int) ([]models.Settlement, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, municipality_id, county_id, name, postal_code, population
		FROM settlements
		WHERE municipality_id = ? AND county_id != ?
		ORDER BY id ASC
	`, muniID, countyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Settlement
	for rows.Next() {
		var st models.Settlement
		var postal sql.NullString
		var pop sql.NullInt64
		if err := rows.Scan(&st.ID, &st.MunicipalityID, &st.CountyID, &st.Name, &postal, &pop); err != nil {
			return nil, err
		}
		st.PostalCode, st.Population = postal.String, int(pop.Int64)
		out = append(out, st)
	}
	return out, rows.Err()
}

func (r *TerritoryRepository) premjestiVezeDionicaOpcine(ctx context.Context, tx *sql.Tx, muniID, countyID int) error {
	codes, err := idsOf(ctx, tx, `
		SELECT DISTINCT section_code FROM section_territories
		WHERE municipality_id = ? AND county_id != ?
		ORDER BY section_code ASC
	`, muniID, countyID)
	if err != nil {
		return err
	}
	for _, code := range codes {
		if err := r.premjestiDionicuOpcine(ctx, tx, code, muniID, countyID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE section_territories SET county_id = ? WHERE municipality_id = ? AND county_id != ?`, countyID, muniID, countyID)
	return err
}

func (r *TerritoryRepository) premjestiDionicuOpcine(ctx context.Context, tx *sql.Tx, code string, muniID, countyID int) error {
	sec, err := getSectionTx(ctx, tx, code)
	if err != nil {
		return err
	}
	if !promijeniZupanijuUDionici(&sec, muniID, countyID) {
		return nil
	}
	sec.UpdatedAt = ""
	if err := db.WriteSection(ctx, tx, &sec); err != nil {
		return err
	}
	_, err = r.rec.Record(ctx, tx, EntitySections, sec.Code, sec)
	return err
}

func promijeniZupanijuUDionici(sec *models.Section, muniID, countyID int) bool {
	var promijenjeno bool
	for i := range sec.Parts {
		for j := range sec.Parts[i].Territories {
			t := &sec.Parts[i].Territories[j]
			if t.MunicipalityID == muniID && t.CountyID != countyID {
				t.CountyID = countyID
				promijenjeno = true
			}
		}
	}
	return promijenjeno
}

// DeleteMunicipality uklanja grad ili općinu, njena naselja i veze s dionicama;
// sve ostaje arhivirano u knjizi
func (r *TerritoryRepository) DeleteMunicipality(ctx context.Context, id int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getMunicipalityTx(ctx, tx, id)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err := r.archiveSectionTerritories(ctx, tx, "municipality_id = ?", id); err != nil {
		return err
	}
	if err := r.spomeniciNaselja(ctx, tx, id); err != nil {
		return err
	}

	_, _ = tx.ExecContext(ctx, "DELETE FROM section_territories WHERE municipality_id = ?", id)
	_, _ = tx.ExecContext(ctx, "DELETE FROM settlements WHERE municipality_id = ?", id)
	if _, err := tx.ExecContext(ctx, "DELETE FROM municipalities WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityMunicipalities, strconv.Itoa(id), current); err != nil {
		return err
	}
	return tx.Commit()
}

// spomeniciNaselja bilježi brisanje svih naselja općine: onih na površini, s
// retkom s površine, i onih koja su u knjizi živa, a na površini ih nema, s
// njihovom zadnjom verzijom
func (r *TerritoryRepository) spomeniciNaselja(ctx context.Context, tx *sql.Tx, opcina int) error {
	settlementIDs, err := idsOf(ctx, tx, "SELECT id FROM settlements WHERE municipality_id = ?", opcina)
	for _, sid := range settlementIDs {
		var st models.Settlement
		n, _ := strconv.Atoi(sid)
		if err == nil {
			st, err = getSettlementTx(ctx, tx, n)
		}
		if err == nil {
			_, err = r.rec.Archive(ctx, tx, EntitySettlements, sid, st)
		}
	}
	if err != nil {
		return err
	}
	return arhivirajSamoUKnjizi(ctx, tx, r.rec, vezaNaseljaOpcine, strconv.Itoa(opcina))
}

// CreateSettlement dodaje novo naselje
func (r *TerritoryRepository) CreateSettlement(ctx context.Context, s *models.Settlement) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	id, err := odaberiBrojTeritorija(ctx, tx, EntitySettlements, s.MunicipalityID, s.Name)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju naselja: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id, s.MunicipalityID, s.CountyID, s.Name, s.PostalCode, s.Population)
	if err != nil {
		return fmt.Errorf("greška pri dodavanju naselja: %w", err)
	}
	s.ID = id
	if _, err := r.rec.Record(ctx, tx, EntitySettlements, strconv.Itoa(s.ID), s); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateSettlement ažurira / preimenuje naselje
func (r *TerritoryRepository) UpdateSettlement(ctx context.Context, s *models.Settlement) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE settlements
		SET name = ?, postal_code = ?, population = ?
		WHERE id = ?
	`, s.Name, s.PostalCode, s.Population, s.ID); err != nil {
		return fmt.Errorf("greška pri ažuriranju naselja: %w", err)
	}
	saved, err := getSettlementTx(ctx, tx, s.ID)
	if err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntitySettlements, strconv.Itoa(s.ID), saved); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSettlement uklanja naselje i njegove veze s dionicama; ostaju arhivirani
func (r *TerritoryRepository) DeleteSettlement(ctx context.Context, id int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getSettlementTx(ctx, tx, id)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err := r.archiveSectionTerritories(ctx, tx, "settlement_id = ?", id); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, "DELETE FROM section_territories WHERE settlement_id = ?", id)
	if _, err := tx.ExecContext(ctx, "DELETE FROM settlements WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntitySettlements, strconv.Itoa(id), current); err != nil {
		return err
	}
	return tx.Commit()
}

// GetSectionsAffectedByTerritory vraća šifre svih dionica povezanih sa zadanom županijom, općinom ili naseljem
func (r *TerritoryRepository) GetSectionsAffectedByTerritory(ctx context.Context, countyID int, muniID int, settlementID int) ([]string, error) {
	query := `SELECT DISTINCT section_code FROM section_territories WHERE 1=1`
	var args []interface{}
	if settlementID > 0 {
		query += " AND settlement_id = ?"
		args = append(args, settlementID)
	} else if muniID > 0 {
		query += " AND municipality_id = ?"
		args = append(args, muniID)
	} else if countyID > 0 {
		query += " AND county_id = ?"
		args = append(args, countyID)
	} else {
		return nil, nil
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err == nil {
			codes = append(codes, c)
		}
	}
	return codes, rows.Err()
}
