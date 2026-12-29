package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntityStations i EntitySectionStations su nazivi entiteta u knjizi verzija
const (
	EntityStations        = "stations"
	EntitySectionStations = "section_stations"
)

type StationRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

// NewStationRepository traži Recorder: svaki upis ostavlja verziju u knjizi,
// u istoj transakciji u kojoj mijenja površinu
func NewStationRepository(db *sql.DB, rec *ledger.Recorder) *StationRepository {
	return &StationRepository{db: db, rec: rec}
}

// getStationTx čita postaju unutar transakcije — za verziju nakon upisa
func getStationTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (models.Station, error) {
	row := q.QueryRowContext(ctx, `SELECT `+stationColumns+` FROM stations s WHERE s.id = ?`, id)
	return scanStation(row)
}

// sectionStationKey je identifikator veze u knjizi verzija
func sectionStationKey(sectionCode string, stationID uuid.UUID) string {
	return sectionCode + "|" + stationID.String()
}

const stationColumns = `
	s.id, s.code, s.name, s.watercourse, s.watercourse_code, s.watercourse_source, s.water_area, s.stationing,
	s.zero_datum, s.zero_datum_system, s.zero_datum_new, s.zero_datum_new_system,
	s.zero_datum_baltic, s.zero_datum_baltic_system, s.zero_datum_baltic_source,
	s.zero_datum_source, s.zero_datum_method, s.zero_datum_survey_date, s.zero_datum_document_date,
	s.zero_datum_history, s.ograde_niza, s.extremes, s.return_levels,
	s.prep_cm, s.prep_raw, s.regular_cm, s.regular_raw,
	s.emergency_cm, s.emergency_raw, s.state_cm, s.state_raw,
	s.record_cm, s.record_raw,
	s.notes, s.source_name, s.needs_review, s.review_note,
	s.latitude, s.longitude, s.created_at, s.updated_at, s.javni_url, s.javni_uvoz,
	s.telemetrija_site, s.telemetrija_uvoz,
	s.povijest, s.opis_vodokaza, s.datum_osnivanja, s.kota_nm,
	s.prate_sektori, s.prate_podrucja, s.umjerenje_odsjecak, s.umjerenje_nagib, s.akumulacija_retencija
`

// scanStation čita jedan redak registra postaja
func scanStation(scanner interface{ Scan(...any) error }) (models.Station, error) {
	var (
		st         models.Station
		idStr      string
		zeroDatum  sql.NullFloat64
		zeroNew    sql.NullFloat64
		zeroBaltic sql.NullFloat64
		prepCm     sql.NullInt64
		regCm      sql.NullInt64
		emgCm      sql.NullInt64
		stateCm    sql.NullInt64
		recordCm   sql.NullInt64
		lat        sql.NullFloat64
		lon        sql.NullFloat64
		needsRev   int
		history    string
		ograde     string
		extremes   string
		povratni   string
		javniUvoz  int
		telUvoz    int
		kotaNM     int
		prateSek   string
		pratePod   string
		umjOds     sql.NullFloat64
		umjNag     sql.NullFloat64
	)

	err := scanner.Scan(
		&idStr, &st.Code, &st.Name, &st.Watercourse, &st.WatercourseCode, &st.WatercourseSource, &st.WaterArea, &st.Stationing,
		&zeroDatum, &st.ZeroDatumSystem, &zeroNew, &st.ZeroDatumNewSystem,
		&zeroBaltic, &st.ZeroDatumBalticSystem, &st.ZeroDatumBalticSource,
		&st.ZeroDatumSource, &st.ZeroDatumMethod, &st.ZeroDatumSurveyDate, &st.ZeroDatumDocumentDate,
		&history, &ograde, &extremes, &povratni,
		&prepCm, &st.Prep.Raw, &regCm, &st.Regular.Raw,
		&emgCm, &st.Emergency.Raw, &stateCm, &st.State.Raw,
		&recordCm, &st.Record.Raw,
		&st.Notes, &st.SourceName, &needsRev, &st.ReviewNote,
		&lat, &lon, &st.CreatedAt, &st.UpdatedAt, &st.JavniURL, &javniUvoz,
		&st.TelemetrijaSite, &telUvoz,
		&st.Povijest, &st.OpisVodokaza, &st.DatumOsnivanja, &kotaNM,
		&prateSek, &pratePod, &umjOds, &umjNag, &st.AkumulacijaRetencija,
	)
	if err != nil {
		return st, err
	}
	st.JavniUvoz = javniUvoz != 0
	st.TelemetrijaUvoz = telUvoz != 0
	st.KotaNM = vodiKotu(kotaNM, st.Code)
	st.PrateSektori, st.PratePodrucja = sektoriIzTeksta(prateSek), podrucjaIzTeksta(pratePod)
	st.UmjerenjeOdsjecak, st.UmjerenjeNagib = nullFloatPtr(umjOds), nullFloatPtr(umjNag)

	parsedID, err := uuid.Parse(idStr)
	if err != nil {
		return st, fmt.Errorf("neispravan identifikator postaje %q: %w", idStr, err)
	}
	st.ID = parsedID
	st.NeedsReview = needsRev != 0

	st.ZeroDatum = nullFloatPtr(zeroDatum)
	st.ZeroDatumNew = nullFloatPtr(zeroNew)
	st.ZeroDatumBaltic = nullFloatPtr(zeroBaltic)
	citajDio(&st.Necitljivo, history, "povijest kote nule", &st.ZeroDatumHistory)
	citajDio(&st.Necitljivo, ograde, "ograde niza", &st.OgradeNiza)
	citajDio(&st.Necitljivo, extremes, "zabilježeni ekstremi", &st.Extremes)
	citajDio(&st.Necitljivo, povratni, "povratni vodostaji", &st.ReturnLevels)
	st.Latitude = nullFloatPtr(lat)
	st.Longitude = nullFloatPtr(lon)
	st.Prep.Cm = nullIntPtr(prepCm)
	st.Regular.Cm = nullIntPtr(regCm)
	st.Emergency.Cm = nullIntPtr(emgCm)
	st.State.Cm = nullIntPtr(stateCm)
	st.Record.Cm = nullIntPtr(recordCm)
	st.PreracunajPragove()

	return st, nil
}

// vodiKotu javlja vodi li letva kotu u cm n. m.: ima li oznaku, ili je
// jedna od letvi akumulacija HEP-a. Njima oznaku po odluci postavlja
// program (Odluke (8. 10. 2026.), pitanje 21), pa vrijedi i kad ju je s
// površine skinula novija verzija letve s čvora koji polje ne poznaje
// (0.0.34). Izmjena takve letve na ovom čvoru oznaku ponovo upisuje u
// knjigu.
func vodiKotu(oznaka int, sifra string) bool {
	return oznaka != 0 || models.JeLetvaAkumulacijeHEP(sifra)
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	value := int(v.Int64)
	return &value
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	value := v.Float64
	return &value
}

// ListStations vraća registar postaja uz opcionalne filtre
func (r *StationRepository) ListStations(ctx context.Context, search, watercourse, country string, onlyNeedsReview bool) ([]models.Station, error) {
	query := `SELECT ` + stationColumns + ` FROM stations s WHERE 1=1`
	var args []any

	if term := strings.TrimSpace(search); term != "" {
		query += ` AND (mala_slova(s.name) LIKE ? OR mala_slova(s.code) LIKE ? OR mala_slova(s.source_name) LIKE ?)`
		like := uzorakPretrage(term)
		args = append(args, like, like, like)
	}
	if wc := strings.TrimSpace(watercourse); wc != "" {
		query += ` AND s.watercourse = ?`
		args = append(args, wc)
	}
	if onlyNeedsReview {
		query += ` AND s.needs_review = 1`
	}
	query += ` ORDER BY s.name COLLATE NOCASE`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju vodomjernih postaja: %w", err)
	}
	defer rows.Close()

	countryFilter := strings.TrimSpace(country)
	var stations []models.Station
	for rows.Next() {
		st, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		if countryFilter != "" && !strings.EqualFold(st.Zemlja(), countryFilter) {
			continue
		}
		stations = append(stations, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := r.attachSectionCodes(ctx, stations); err != nil {
		return nil, err
	}
	sloziHrvatski(stations, func(s models.Station) string { return s.Name })

	return stations, nil
}

// attachSectionCodes popunjava dionice za koje je postaja mjerodavna
func (r *StationRepository) attachSectionCodes(ctx context.Context, stations []models.Station) error {
	if len(stations) == 0 {
		return nil
	}

	byID := make(map[string]int, len(stations))
	for i, st := range stations {
		byID[st.ID.String()] = i
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT station_id, section_code
		FROM section_stations
		ORDER BY section_code
	`)
	if err != nil {
		return fmt.Errorf("greška pri dohvaćanju veza postaja i dionica: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var stationID, sectionCode string
		if err := rows.Scan(&stationID, &sectionCode); err != nil {
			return err
		}
		if idx, ok := byID[stationID]; ok {
			stations[idx].SectionCodes = append(stations[idx].SectionCodes, sectionCode)
		}
	}
	sloziSifrePostaja(stations)
	return rows.Err()
}

// sloziSifrePostaja slaže dionice svake postaje po brojevima šifre
func sloziSifrePostaja(stations []models.Station) {
	for i := range stations {
		models.SloziSifreDionica(stations[i].SectionCodes)
	}
}

// GetStationByCode vraća postaju po šifri ili nil
func (r *StationRepository) GetStationByCode(ctx context.Context, code string) (*models.Station, error) {
	st, err := scanStation(r.db.QueryRowContext(ctx, "SELECT "+stationColumns+" FROM stations s WHERE s.code = ?", code))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	codes, err := r.GetSectionCodesForStation(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	st.SectionCodes = codes
	return &st, nil
}

// GetStationByID dohvaća jednu postaju s pripadajućim dionicama
func (r *StationRepository) GetStationByID(ctx context.Context, id uuid.UUID) (*models.Station, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+stationColumns+` FROM stations s WHERE s.id = ?`, id.String())

	st, err := scanStation(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju postaje: %w", err)
	}

	codes, err := r.GetSectionCodesForStation(ctx, id)
	if err != nil {
		return nil, err
	}
	st.SectionCodes = codes

	return &st, nil
}

// GetSectionCodesForStation vraća šifre dionica za koje je postaja mjerodavna
func (r *StationRepository) GetSectionCodesForStation(ctx context.Context, stationID uuid.UUID) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT section_code FROM section_stations WHERE station_id = ? ORDER BY section_code
	`, stationID.String())
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju dionica postaje: %w", err)
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	models.SloziSifreDionica(codes)
	return codes, rows.Err()
}

// GetStationsForSection vraća mjerodavne vodomjere jedne dionice
func (r *StationRepository) GetStationsForSection(ctx context.Context, sectionCode string) ([]models.Station, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+stationColumns+`
		FROM stations s
		JOIN section_stations ss ON ss.station_id = s.id
		WHERE ss.section_code = ?
		ORDER BY s.name COLLATE NOCASE
	`, sectionCode)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju vodomjera dionice %s: %w", sectionCode, err)
	}
	defer rows.Close()

	var stations []models.Station
	for rows.Next() {
		st, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		stations = append(stations, st)
	}
	sloziHrvatski(stations, func(s models.Station) string { return s.Name })
	return stations, rows.Err()
}

// StationScopes vraća sektore i branjena područja kojima je postaja mjerodavna.
func (r *StationRepository) StationScopes(ctx context.Context) (map[string][]string, map[string][]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT ss.station_id, s.sector_id, s.area_id
		FROM section_stations ss JOIN sections s ON s.code = ss.section_code`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	sectors, areas := map[string][]string{}, map[string][]int{}
	for rows.Next() {
		var stationID, sectorID string
		var areaID int
		if err := rows.Scan(&stationID, &sectorID, &areaID); err != nil {
			return nil, nil, err
		}
		sectors[stationID] = append(sectors[stationID], sectorID)
		areas[stationID] = append(areas[stationID], areaID)
	}
	return sectors, areas, rows.Err()
}

// CreateStation upisuje novu vodomjernu postaju u registar. Postaja bez
// zadane oznake dobiva stalnu oznaku iz šifre (db.OznakaNoveLetve), istu na
// svakom računalu. S nasumičnom oznakom pokretanje programa prekodiralo bi je
// na stalnu, a verzije potpisane pod nasumičnom ostale bi pod njom.
func (r *StationRepository) CreateStation(ctx context.Context, st *models.Station) error {
	return r.CreateStationOnSection(ctx, st, "")
}

// CreateStationOnSection upisuje novu vodomjernu postaju u registar i, kad je
// zadana šifra dionice, u istoj je transakciji dodaje dionici i bilježi novu
// verziju dionice u knjizi. Ako dodavanje dionici ne uspije, poništava se i
// upis postaje.
func (r *StationRepository) CreateStationOnSection(ctx context.Context, st *models.Station, sectionCode string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := r.upisiRedakLetveTx(ctx, tx, st); err != nil {
		return err
	}
	if err := r.zabiljeziLetvuTx(ctx, tx, st.ID.String(), true, st.KotaNM); err != nil {
		return err
	}
	if err := r.dodajLetvuNaDionicuTx(ctx, tx, sectionCode, st); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if sectionCode != "" {
		st.SectionCodes = []string{sectionCode}
	}
	return nil
}

// upisiRedakLetveTx upisuje redak nove letve u tablicu stations unutar tekuće
// transakcije.
func (r *StationRepository) upisiRedakLetveTx(ctx context.Context, tx *sql.Tx, st *models.Station) error {
	var err error
	if st.ID == uuid.Nil {
		if st.ID, err = db.OznakaNoveLetve(ctx, tx, st.Code); err != nil {
			return err
		}
	}

	now := time.Now().UTC()
	st.CreatedAt, st.UpdatedAt = now, now

	_, err = tx.ExecContext(ctx, `
		INSERT INTO stations (
			id, code, name, watercourse, watercourse_code, watercourse_source, water_area, stationing,
			zero_datum, zero_datum_system, zero_datum_new, zero_datum_new_system,
			zero_datum_source, zero_datum_method, zero_datum_survey_date, zero_datum_document_date,
			zero_datum_baltic, zero_datum_baltic_system, zero_datum_baltic_source,
			zero_datum_history, ograde_niza, extremes, return_levels,
			prep_cm, prep_raw, regular_cm, regular_raw,
			emergency_cm, emergency_raw, state_cm, state_raw,
			record_cm, record_raw,
			notes, source_name, needs_review, review_note,
			latitude, longitude, created_at, updated_at, javni_url, javni_uvoz,
			telemetrija_site, telemetrija_uvoz,
			povijest, opis_vodokaza, datum_osnivanja, kota_nm, prate_sektori, prate_podrucja,
			umjerenje_odsjecak, umjerenje_nagib, akumulacija_retencija
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		st.ID.String(), st.Code, st.Name, st.Watercourse, st.WatercourseCode, st.WatercourseSource, st.WaterArea, st.Stationing,
		st.ZeroDatum, defaultSystem(st.ZeroDatumSystem, models.ZeroDatumSystemOld),
		st.ZeroDatumNew, defaultSystem(st.ZeroDatumNewSystem, models.ZeroDatumSystemNew),
		st.ZeroDatumSource, st.ZeroDatumMethod, st.ZeroDatumSurveyDate, st.ZeroDatumDocumentDate,
		st.ZeroDatumBaltic, st.ZeroDatumBalticSystem, st.ZeroDatumBalticSource,
		zeroDatumHistoryJSON(st), ogradeNizaJSON(st), extremesJSON(st), returnLevelsJSON(st),
		st.Prep.UKnjizi(), st.Prep.Raw, st.Regular.UKnjizi(), st.Regular.Raw,
		st.Emergency.UKnjizi(), st.Emergency.Raw, st.State.UKnjizi(), st.State.Raw,
		st.Record.UKnjizi(), st.Record.Raw,
		st.Notes, st.SourceName, boolToInt(st.NeedsReview), st.ReviewNote,
		st.Latitude, st.Longitude, st.CreatedAt, st.UpdatedAt, st.JavniURL, boolToInt(st.JavniUvoz),
		st.TelemetrijaSite, boolToInt(st.TelemetrijaUvoz),
		st.Povijest, st.OpisVodokaza, st.DatumOsnivanja, boolToInt(st.KotaNM),
		sektoriUTekst(st.PrateSektori), podrucjaUTekst(st.PratePodrucja),
		st.UmjerenjeOdsjecak, st.UmjerenjeNagib, boolToInt(st.AkumulacijaRetencija),
	)
	if err != nil {
		return greskaUnosaLetve(st.Name, err)
	}
	return preracunajOcitanja(ctx, tx, st.ID.String())
}

// dodajLetvuNaDionicuTx dodaje letvu među mjerodavne letve dionice istim putem
// kojim to radi obrazac dionice: ažurira poddionice, obnavlja kazala i bilježi
// novu verziju dionice u knjizi.
func (r *StationRepository) dodajLetvuNaDionicuTx(ctx context.Context, tx *sql.Tx, sectionCode string, st *models.Station) error {
	if sectionCode == "" {
		return nil
	}
	sec, err := citajDionicuZaDodavanje(ctx, tx, sectionCode)
	if err != nil {
		return err
	}
	if err := dodajLetvuUPoddionicu(ctx, tx, &sec, st); err != nil {
		return err
	}
	sec.UpdatedAt = ""
	if err := db.WriteSection(ctx, tx, &sec); err != nil {
		return err
	}
	saved, err := getSectionTx(ctx, tx, sec.Code)
	if err != nil {
		return err
	}
	return zabiljeziSDjecom(ctx, tx, r.rec, EntitySections, sec.Code, saved)
}

func citajDionicuZaDodavanje(ctx context.Context, tx *sql.Tx, sectionCode string) (models.Section, error) {
	sec, err := getSectionTx(ctx, tx, sectionCode)
	if errors.Is(err, sql.ErrNoRows) {
		return sec, fmt.Errorf("dionica %s ne postoji", sectionCode)
	}
	if err := smijeSePrepisati(sec.Necitljivo, err, "dionice"); err != nil {
		return sec, err
	}
	return sec, nil
}

// dodajLetvuUPoddionicu dodaje letvu na kraj letava jedne poddionice
// (poddionicaZaLetvu); postojeće letve ostaju istim redom. Čuva i zatečene
// veze iz kazala section_stations ako ih zapis dionice još nije imao u
// poddionicama.
func dodajLetvuUPoddionicu(ctx context.Context, tx *sql.Tx, sec *models.Section, st *models.Station) error {
	if len(sec.Parts) == 0 {
		sec.Parts = []models.SectionPart{{
			Seq:             1,
			Description:     sec.Description,
			WatercourseCode: sec.WatercourseCode,
		}}
	}
	if err := sacuvajVezeKazala(ctx, tx, sec); err != nil {
		return err
	}
	if slices.Contains(sec.AllStationIDs(), st.ID.String()) {
		return nil
	}
	cilj := poddionicaZaLetvu(sec.Parts, st.WatercourseCode)
	sec.Parts[cilj].StationIDs = append(sec.Parts[cilj].StationIDs, st.ID.String())
	return nil
}

// poddionicaZaLetvu je poddionica kojoj se dodaje nova letva: dionica zna
// imati više voda, svaku sa svojim letvama, pa letva ide uz svoju vodu. Kad
// vode letve na dionici nema ili nije odabrana, gleda se cijela dionica.
func poddionicaZaLetvu(parts []models.SectionPart, voda string) int {
	uzVodu := func(p models.SectionPart) bool { return voda != "" && p.WatercourseCode == voda }
	if i := zadnjaSLetvom(parts, uzVodu); i >= 0 {
		return i
	}
	return max(zadnjaSLetvom(parts, func(models.SectionPart) bool { return true }), 0)
}

// zadnjaSLetvom je zadnja poddionica iz izbora koja već ima letvu, a kad je
// nijedna nema, prva iz izbora; −1 kad je izbor prazan
func zadnjaSLetvom(parts []models.SectionPart, izbor func(models.SectionPart) bool) int {
	prva, sLetvom := -1, -1
	for i, p := range parts {
		if !izbor(p) {
			continue
		}
		if prva < 0 {
			prva = i
		}
		if len(p.StationIDs) > 0 {
			sLetvom = i
		}
	}
	if sLetvom >= 0 {
		return sLetvom
	}
	return prva
}

func sacuvajVezeKazala(ctx context.Context, tx *sql.Tx, sec *models.Section) error {
	rows, err := tx.QueryContext(ctx, `SELECT station_id FROM section_stations WHERE section_code = ? ORDER BY rowid`, sec.Code)
	if err != nil {
		return fmt.Errorf("čitanje mjerodavnih letava dionice %s: %w", sec.Code, err)
	}
	defer rows.Close()

	imaju := map[string]bool{}
	for _, id := range sec.AllStationIDs() {
		imaju[id] = true
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if !imaju[id] {
			imaju[id] = true
			sec.Parts[0].StationIDs = append(sec.Parts[0].StationIDs, id)
		}
	}
	return rows.Err()
}

// zabiljeziLetvuTx čita letvu iz baze u tekućoj transakciji i upisuje je u
// knjigu verzija, pa povijest nosi ono što je baza stvarno spremila. Pri prvom
// upisu (zadrziKotu) čuva se stvarno upisana oznaka kota_nm, bez čitačke
// zamjene iz vodiKotu za letve akumulacija.
func (r *StationRepository) zabiljeziLetvuTx(ctx context.Context, tx *sql.Tx, id string, zadrziKotu, kotaNM bool) error {
	saved, err := getStationTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if zadrziKotu {
		saved.KotaNM = kotaNM
	}
	_, err = r.rec.Record(ctx, tx, EntityStations, id, saved.ZaKnjigu())
	return err
}

// UpdateStation mijenja podatke postaje
func (r *StationRepository) UpdateStation(ctx context.Context, st *models.Station) error {
	dosad, err := getStationTx(ctx, r.db, st.ID.String())
	if err := smijeSePrepisati(dosad.Necitljivo, err, "letve"); err != nil {
		return err
	}
	return r.izmijeniLetvu(ctx, st)
}

// izmijeniLetvu upisuje izmjenu letve i njezinu verziju u jednoj transakciji
func (r *StationRepository) izmijeniLetvu(ctx context.Context, st *models.Station) error {
	st.UpdatedAt = time.Now().UTC()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		-- Šifra vodotoka: upisana vrijednost se poštuje; kad je nema, veza se
		-- čuva dok je vodotok isti, a briše kad se vodotok promijeni, jer se
		-- tada više ne zna na što je pokazivala.
		UPDATE stations SET
			code = ?, name = ?, watercourse = ?, watercourse_source = ?,
			watercourse_code = CASE WHEN ? <> '' THEN ? WHEN watercourse = ? THEN watercourse_code ELSE '' END,
			water_area = ?, stationing = ?,
			zero_datum = ?, zero_datum_system = ?, zero_datum_new = ?, zero_datum_new_system = ?,
			zero_datum_baltic = ?, zero_datum_baltic_system = ?, zero_datum_baltic_source = ?,
			zero_datum_source = ?, zero_datum_method = ?, zero_datum_survey_date = ?, zero_datum_document_date = ?,
			zero_datum_history = ?, ograde_niza = ?, extremes = ?, return_levels = ?,
			prep_cm = ?, prep_raw = ?, regular_cm = ?, regular_raw = ?,
			emergency_cm = ?, emergency_raw = ?, state_cm = ?, state_raw = ?,
			record_cm = ?, record_raw = ?,
			notes = ?, source_name = ?, needs_review = ?, review_note = ?,
			latitude = ?, longitude = ?, updated_at = ?, javni_url = ?, javni_uvoz = ?,
			telemetrija_site = ?, telemetrija_uvoz = ?,
			povijest = ?, opis_vodokaza = ?, datum_osnivanja = ?, kota_nm = ?,
			prate_sektori = ?, prate_podrucja = ?,
			umjerenje_odsjecak = ?, umjerenje_nagib = ?, akumulacija_retencija = ?
		WHERE id = ?
	`,
		st.Code, st.Name, st.Watercourse, st.WatercourseSource,
		st.WatercourseCode, st.WatercourseCode, st.Watercourse, st.WaterArea, st.Stationing,
		st.ZeroDatum, defaultSystem(st.ZeroDatumSystem, models.ZeroDatumSystemOld),
		st.ZeroDatumNew, defaultSystem(st.ZeroDatumNewSystem, models.ZeroDatumSystemNew),
		st.ZeroDatumBaltic, st.ZeroDatumBalticSystem, st.ZeroDatumBalticSource,
		st.ZeroDatumSource, st.ZeroDatumMethod, st.ZeroDatumSurveyDate, st.ZeroDatumDocumentDate,
		zeroDatumHistoryJSON(st), ogradeNizaJSON(st), extremesJSON(st), returnLevelsJSON(st),
		st.Prep.UKnjizi(), st.Prep.Raw, st.Regular.UKnjizi(), st.Regular.Raw,
		st.Emergency.UKnjizi(), st.Emergency.Raw, st.State.UKnjizi(), st.State.Raw,
		st.Record.UKnjizi(), st.Record.Raw,
		st.Notes, st.SourceName, boolToInt(st.NeedsReview), st.ReviewNote,
		st.Latitude, st.Longitude, st.UpdatedAt, st.JavniURL, boolToInt(st.JavniUvoz),
		st.TelemetrijaSite, boolToInt(st.TelemetrijaUvoz),
		st.Povijest, st.OpisVodokaza, st.DatumOsnivanja, boolToInt(st.KotaNM),
		sektoriUTekst(st.PrateSektori), podrucjaUTekst(st.PratePodrucja),
		st.UmjerenjeOdsjecak, st.UmjerenjeNagib, boolToInt(st.AkumulacijaRetencija), st.ID.String(),
	)
	if err != nil {
		return fmt.Errorf("greška pri izmjeni vodomjerne postaje %q: %w", st.Name, err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("vodomjerna postaja nije pronađena")
	}

	// Verzija nosi stanje kakvo je stvarno na površini (uključivo sačuvanu vezu)
	if err := r.zabiljeziLetvuTx(ctx, tx, st.ID.String(), false, false); err != nil {
		return err
	}
	if err := preracunajOcitanja(ctx, tx, st.ID.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// BrojOcitanja govori koliko je očitanja upisano na ovoj letvi. Očitanja nemaju
// vezu na postaju s kaskadnim brisanjem, pa brisanjem letve ne nestaju nego
// ostaju bez nje — brojka služi da se to prije brisanja i kaže.
func (r *StationRepository) BrojOcitanja(ctx context.Context, id uuid.UUID) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM readings WHERE station_id = ?`, id.String()).Scan(&n); err != nil {
		return 0, fmt.Errorf("greška pri brojanju očitanja letve: %w", err)
	}
	return n, nil
}

// ErrPostajaNePostoji: postaje nema u registru, npr. jer ju je netko u
// međuvremenu obrisao
var ErrPostajaNePostoji = errors.New("Postaja nije obrisana jer je više nema u registru. Vjerojatno ju je netko već obrisao.")

// ErrPostajaVecPostoji: u registru već postoji letva s tom šifrom
var ErrPostajaVecPostoji = errors.New("letva s tom šifrom već je upisana u registar")

// greskaUnosaLetve pretvara sudar jedinstvene šifre u ErrPostajaVecPostoji,
// da ni istodobni upis iste letve ne pokaže poruku baze na engleskom.
func greskaUnosaLetve(naziv string, err error) error {
	if jeSudarJedinstvenosti(err) {
		return ErrPostajaVecPostoji
	}
	return fmt.Errorf("greška pri unosu vodomjerne postaje %q: %w", naziv, err)
}

func jeSudarJedinstvenosti(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// DeleteStation uklanja postaju s površine i sve njezine veze s dionicama.
// U knjizi verzija ostaje arhivirana i može se vratiti. Postaja koje nema
// ne ostavlja spomenik: do 13. 10. 2026. upisivao se spomenik prazne
// postaje i putovao razmjenom na druge čvorove.
func (r *StationRepository) DeleteStation(ctx context.Context, id uuid.UUID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getStationTx(ctx, tx, id.String())
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPostajaNePostoji
	}
	if err != nil {
		return err
	}
	links, err := vezeLetveTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := makniLetvuTx(ctx, tx, id); err != nil {
		return err
	}
	if err := r.arhivirajLetvuTx(ctx, tx, current, links); err != nil {
		return err
	}
	return tx.Commit()
}

// vezeLetveTx vraća šifre dionica za koje je letva mjerodavna, unutar
// transakcije brisanja
func vezeLetveTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT section_code FROM section_stations WHERE station_id = ?`, id.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		links = append(links, code)
	}
	return links, rows.Err()
}

// makniLetvuTx miče letvu i njezine veze s dionicama s površine
func makniLetvuTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM section_stations WHERE station_id = ?`, id.String()); err != nil {
		return fmt.Errorf("greška pri uklanjanju veza postaje: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM stations WHERE id = ?`, id.String()); err != nil {
		return fmt.Errorf("greška pri brisanju vodomjerne postaje: %w", err)
	}
	return nil
}

// arhivirajLetvuTx bilježi spomenik svake veze letve i same letve, u istoj
// transakciji u kojoj su maknute s površine
func (r *StationRepository) arhivirajLetvuTx(ctx context.Context, tx *sql.Tx, st models.Station, links []string) error {
	for _, code := range links {
		if _, err := r.rec.Archive(ctx, tx, EntitySectionStations, sectionStationKey(code, st.ID),
			map[string]string{"section_code": code, "station_id": st.ID.String()}); err != nil {
			return err
		}
	}
	_, err := r.rec.Archive(ctx, tx, EntityStations, st.ID.String(), st.ZaKnjigu())
	return err
}

// CountStations vraća ukupan broj postaja, broj označenih za pregled i broj veza s dionicama
func (r *StationRepository) CountStations(ctx context.Context) (total, needsReview, links int, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM stations),
			(SELECT COUNT(*) FROM stations WHERE needs_review = 1),
			(SELECT COUNT(*) FROM section_stations)
	`).Scan(&total, &needsReview, &links)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("greška pri brojanju vodomjernih postaja: %w", err)
	}
	return total, needsReview, links, nil
}

// ListWatercourses vraća vodotoke zastupljene u registru, radi filtra
func (r *StationRepository) ListWatercourses(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT watercourse FROM stations
		WHERE TRIM(watercourse) <> ''
		ORDER BY watercourse COLLATE NOCASE
	`)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju vodotoka: %w", err)
	}
	defer rows.Close()

	var list []string
	for rows.Next() {
		var wc string
		if err := rows.Scan(&wc); err != nil {
			return nil, err
		}
		list = append(list, wc)
	}
	sloziHrvatski(list, func(s string) string { return s })
	return list, rows.Err()
}

// ListCountries vraća države zastupljene u registru postaja, radi filtra
func (r *StationRepository) ListCountries(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(name, ''), COALESCE(source_name, ''), COALESCE(javni_url, '')
		FROM stations
	`)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju država postaja: %w", err)
	}
	defer rows.Close()

	seen := make(map[string]bool)
	for rows.Next() {
		var name, sourceName, javniURL string
		if err := rows.Scan(&name, &sourceName, &javniURL); err != nil {
			return nil, err
		}
		st := models.Station{Name: name, SourceName: sourceName, JavniURL: javniURL}
		z := st.Zemlja()
		if z != "" {
			seen[z] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var others []string
	hasHR := false
	for c := range seen {
		if c == "Hrvatska" {
			hasHR = true
		} else {
			others = append(others, c)
		}
	}
	sloziHrvatski(others, func(s string) string { return s })

	var list []string
	if hasHR {
		list = append(list, "Hrvatska")
	}
	list = append(list, others...)
	return list, nil
}

// defaultSystem osigurava da oznaka visinskog sustava nikad ne ostane prazna,
// jer kota bez naznake sustava nije upotrebljiva
func defaultSystem(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// zeroDatumHistoryJSON pakira povijest kote nule u stupac; prazna povijest je
// "[]", da stupac nikad nije NULL i da čitanje ne mora nagađati.
func zeroDatumHistoryJSON(st *models.Station) string {
	if len(st.ZeroDatumHistory) == 0 {
		return "[]"
	}
	b, err := json.Marshal(st.ZeroDatumHistory)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// ogradeNizaJSON pakira vlastite ograde uz nizove; prazno je "[]".
func ogradeNizaJSON(st *models.Station) string {
	if len(st.OgradeNiza) == 0 {
		return "[]"
	}
	b, err := json.Marshal(st.OgradeNiza)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// returnLevelsJSON pakira povratne vodostaje u stupac; prazno je "[]".
func returnLevelsJSON(st *models.Station) string {
	if len(st.ReturnLevels) == 0 {
		return "[]"
	}
	b, err := json.Marshal(st.ReturnLevels)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// extremesJSON pakira zabilježene ekstreme u stupac; prazno je "[]".
func extremesJSON(st *models.Station) string {
	if len(st.Extremes) == 0 {
		return "[]"
	}
	b, err := json.Marshal(st.Extremes)
	if err != nil {
		return "[]"
	}
	return string(b)
}
