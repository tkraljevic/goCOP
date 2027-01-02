package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Nazivi entiteta dnevnika u knjizi verzija
const (
	EntityJournals         = "journals"
	EntityJournalSheets    = "journal_sheets"
	EntityJournalEntries   = "journal_entries"
	EntityJournalIzvornici = "journal_izvornici"
)

// JournalRepository čuva građevinske dnevnike: naslovnice, listove i upise
type JournalRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewJournalRepository(db *sql.DB, rec *ledger.Recorder) *JournalRepository {
	return &JournalRepository{db: db, rec: rec}
}

// dan pretvara datum u tekst dana; dnevnik radi po danima, ne po trenucima
func dayKey(t time.Time) string { return t.In(models.Zagreb).Format("2006-01-02") }

func parseDay(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullDay(t *time.Time) any {
	if t == nil {
		return nil
	}
	return dayKey(*t)
}

// --- dnevnik ---

const journalColumns = `id, area_id, centar_sektor, centar_podrucje, kind, title, year, contract, reconstruction, section_code, structure_id, contractor, contractor_lead,
	contractor_lead_act, supervisor, supervisor_act, supervisor_deputy, chief_supervisor, investor, started_at, ended_at,
	latitude, longitude, gauges, notes, created_by, created_at, updated_at, dezurni_id, dezurni_ime, dezurni_od,
	zakljucio_id, zakljucio, zakljuceno_at, ovjereni_zapisi`

func scanJournal(row rowScanner) (models.Journal, error) {
	var j models.Journal
	var started, ended, dezurniOd, zakljuceno sql.NullTime
	var recon int
	var area, centarPodrucje sql.NullInt64
	var centarSektor sql.NullString
	var ovjereniZapisi string
	err := row.Scan(&j.ID, &area, &centarSektor, &centarPodrucje, &j.Kind, &j.Title, &j.Year, &j.Contract, &recon, &j.SectionCode, &j.StructureID, &j.Contractor,
		&j.ContractorLead, &j.ContractorLeadAct, &j.Supervisor, &j.SupervisorAct, &j.SupervisorDeputy, &j.ChiefSupervisor,
		&j.Investor, &started, &ended, &j.Latitude, &j.Longitude, &j.Gauges, &j.Notes, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt,
		&j.DezurniID, &j.DezurniIme, &dezurniOd, &j.ZakljucioID, &j.Zakljucio, &zakljuceno, &ovjereniZapisi)
	j.Reconstruction = recon != 0
	if dezurniOd.Valid {
		t := dezurniOd.Time.In(models.Zagreb)
		j.DezurniOd = &t
	}
	j.AreaID = int(area.Int64)
	j.CentarSektor = centarSektor.String
	if centarPodrucje.Valid {
		n := int(centarPodrucje.Int64)
		j.CentarPodrucje = &n
	}
	if started.Valid {
		t := started.Time
		j.StartedAt = &t
	}
	if ended.Valid {
		t := ended.Time
		j.EndedAt = &t
	}
	if zakljuceno.Valid {
		t := zakljuceno.Time
		j.ZakljucenoAt = &t
	}
	j.OvjereniZapisi = dekodirajOvjereneZapise(ovjereniZapisi)
	return j, err
}

// kodirajOvjereneZapise pretvara neobavezni popis oznaka zapisa potpisanog
// PDF-a u JSON za tablicu journals; prazan popis ostaje "[]", a nil prazan tekst.
func kodirajOvjereneZapise(ids *[]string) string {
	if ids == nil {
		return ""
	}
	popis := *ids
	if popis == nil {
		popis = []string{}
	}
	b, _ := json.Marshal(popis) // popis tekstova uvijek se da zapisati
	return string(b)
}

// dekodirajOvjereneZapise čita popis oznaka zapisa iz tablice journals;
// prazan ili nečitljiv tekst daje nil (dnevnik bez popisa).
func dekodirajOvjereneZapise(s string) *[]string {
	if s == "" {
		return nil
	}
	var ids []string
	if json.Unmarshal([]byte(s), &ids) != nil {
		return nil
	}
	if ids == nil {
		ids = []string{}
	}
	return &ids
}

func journalArgs(j *models.Journal) []any {
	// Prazno područje se piše kao NULL, ne kao 0: stupac ima strani ključ, a
	// područja s brojem 0 nema. Dnevnik COP-a vezan je na centar i područje
	// mu ostaje prazno.
	var area, centar any
	if j.AreaID > 0 {
		area = j.AreaID
	}
	if j.CentarSektor != "" {
		centar = j.CentarSektor
	}
	return []any{j.ID, area, centar, j.CentarPodrucje, j.Kind, j.Title, j.Year, j.Contract, boolInt(j.Reconstruction), j.SectionCode, j.StructureID, j.Contractor, j.ContractorLead,
		j.ContractorLeadAct, j.Supervisor, j.SupervisorAct, j.SupervisorDeputy, j.ChiefSupervisor, j.Investor, vrijemeZaBazuP(j.StartedAt), vrijemeZaBazuP(j.EndedAt),
		j.Latitude, j.Longitude, j.Gauges, j.Notes, j.CreatedBy, j.CreatedAt.UTC(), j.UpdatedAt.UTC(), j.DezurniID, j.DezurniIme, vrijemeZaBazuP(j.DezurniOd),
		j.ZakljucioID, j.Zakljucio, nullTime(j.ZakljucenoAt), kodirajOvjereneZapise(j.OvjereniZapisi)}
}

const journalUpsert = `INSERT INTO journals (` + journalColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		area_id = excluded.area_id, centar_sektor = excluded.centar_sektor,
		dezurni_id = excluded.dezurni_id, dezurni_ime = excluded.dezurni_ime, dezurni_od = excluded.dezurni_od,
		centar_podrucje = excluded.centar_podrucje, kind = excluded.kind, title = excluded.title, year = excluded.year, contract = excluded.contract,
		reconstruction = excluded.reconstruction,
		section_code = excluded.section_code, structure_id = excluded.structure_id, contractor = excluded.contractor,
		contractor_lead = excluded.contractor_lead, contractor_lead_act = excluded.contractor_lead_act, supervisor = excluded.supervisor,
		supervisor_act = excluded.supervisor_act, supervisor_deputy = excluded.supervisor_deputy, chief_supervisor = excluded.chief_supervisor,
		investor = excluded.investor, started_at = excluded.started_at, ended_at = excluded.ended_at, latitude = excluded.latitude,
		longitude = excluded.longitude, gauges = excluded.gauges, notes = excluded.notes, updated_at = excluded.updated_at,
		zakljucio_id = excluded.zakljucio_id, zakljucio = excluded.zakljucio, zakljuceno_at = excluded.zakljuceno_at,
		ovjereni_zapisi = excluded.ovjereni_zapisi`

const journalChannelUpdate = `UPDATE journals SET channel = ? WHERE id = ?`

// ListJournals vraća dnevnike područja, najnoviji prvi; 0 = sva područja
func (r *JournalRepository) ListJournals(ctx context.Context, areaID int) ([]models.Journal, error) {
	q := `SELECT ` + journalColumns + ` FROM journals`
	var args []any
	if areaID > 0 {
		q += ` WHERE area_id = ?`
		args = append(args, areaID)
	}
	q += ` ORDER BY year DESC, kind, section_code, title`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Journal
	for rows.Next() {
		j, err := scanJournal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		r.decorateJournal(ctx, &out[i])
	}
	return out, nil
}

func (r *JournalRepository) decorateJournal(ctx context.Context, j *models.Journal) {
	var last sql.NullString
	// Dnevnik COP-a nema listova nego zapise koji teku po danima, pa se broje
	// dani dežurstva umjesto listova.
	if j.CentarSektor != "" {
		r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT date), MAX(date) FROM journal_entries WHERE journal_id = ?`,
			j.ID).Scan(&j.SheetCount, &last)
	} else {
		r.db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(date) FROM journal_sheets WHERE journal_id = ?`, j.ID).Scan(&j.SheetCount, &last)
	}
	if last.Valid {
		j.LastSheetOn = last.String
	}
	r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_entries WHERE journal_id = ? AND kind = ? AND status = ? AND voided = 0`,
		j.ID, models.EntryKindTask, models.TaskOpen).Scan(&j.OpenTasks)
	r.db.QueryRowContext(ctx, `SELECT name FROM areas WHERE id = ?`, j.AreaID).Scan(&j.AreaName)
	if j.CentarSektor != "" {
		// Centar se zove svojim imenom. "COP Osijek" kaže čiji je dnevnik,
		// "sektor B" traži da netko zna koji je to sektor.
		r.db.QueryRowContext(ctx, `SELECT center_cop FROM sectors WHERE id = ?`,
			j.CentarSektor).Scan(&j.CentarNaziv)
		if j.CentarPodrucje != nil {
			var podrucje string
			if err := r.db.QueryRowContext(ctx, `SELECT name FROM areas WHERE id = ?`,
				*j.CentarPodrucje).Scan(&podrucje); err == nil && podrucje != "" {
				j.CentarNaziv += " — " + podrucje
			}
		}
	}
}

// GetJournal vraća dnevnik
func (r *JournalRepository) GetJournal(ctx context.Context, id string) (*models.Journal, error) {
	j, err := scanJournal(r.db.QueryRowContext(ctx, `SELECT `+journalColumns+` FROM journals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.decorateJournal(ctx, &j)
	return &j, nil
}

// journalChannel je kanal dnevnika: njegovo područje i godina. Bez upisane
// godine to je godina početka, a bez početka godina upisa, po zagrebačkom
// vremenu: iz baze se vrijeme čita u UTC-u, pa bi dnevnik od 1. siječnja
// nakon izmjene prešao u kanal prethodne godine.
func journalChannel(j *models.Journal) string {
	year := j.Year
	if year == 0 && j.StartedAt != nil {
		year = j.StartedAt.In(models.Zagreb).Year()
	}
	if year == 0 {
		year = j.CreatedAt.In(models.Zagreb).Year()
	}
	return ledger.ChannelFor(ledger.ChannelJournals, j.AreaID, year)
}

// channelOfJournal čita kanal dnevnika kojem list ili upis pripada
func channelOfJournal(ctx context.Context, q rowQuerier, journalID string) string {
	var ch string
	_ = q.QueryRowContext(ctx, `SELECT channel FROM journals WHERE id = ?`, journalID).Scan(&ch)
	return ch
}

// ErrDnevnikNijePronaden javlja da dnevnika koji se mijenja nema u bazi
var ErrDnevnikNijePronaden = errors.New("dnevnik nije pronađen")

// IzmijeniDnevnik u jednoj transakciji pročita dnevnik id kakav je sad u
// bazi, preda ga izmjeni i spremi s verzijom u knjizi. Kad izmjena vrati
// grešku, ništa se ne sprema: istodobne izmjene naslovnice i dežurnog tako
// ne pregaze jedna drugu, a spremanje na temelju stare stranice ne mijenja
// skupinu polja koju osoba nije dirala.
func (r *JournalRepository) IzmijeniDnevnik(ctx context.Context, id string, izmjena func(*models.Journal) error) (*models.Journal, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	j, err := dnevnikUTx(ctx, tx, id)
	if err == nil && j == nil {
		err = ErrDnevnikNijePronaden
	}
	if err == nil {
		err = izmjena(j)
	}
	if err == nil {
		j.UpdatedAt = time.Now().UTC()
		err = r.upisiDnevnikUTx(ctx, tx, j)
	}
	if err != nil {
		return nil, err
	}
	return j, tx.Commit()
}

// upisiDnevnikUTx sprema dnevnik j u knjigu i na površinu u transakciji tx.
// Prije upisa bilježi spojeno stanje s površine kad ga zadnja verzija nema,
// a na površinu stavlja dnevnik složen iz povijesti (postaviDnevnik).
func (r *JournalRepository) upisiDnevnikUTx(ctx context.Context, tx *sql.Tx, j *models.Journal) error {
	kanal := journalChannel(j)
	if err := r.zabiljeziSpojeniDnevnik(ctx, tx, kanal, j); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityJournals, j.ID, j); err != nil {
		return err
	}
	if err := postaviDnevnik(ctx, tx, j.ID, kanal, *j); err != nil {
		return fmt.Errorf("greška pri upisu dnevnika: %w", err)
	}
	return nil
}

// SaveJournal upisuje novi dnevnik ili mijenja naslovnicu
func (r *JournalRepository) SaveJournal(ctx context.Context, j *models.Journal) error {
	now := time.Now().UTC()
	if j.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		j.ID = id.String()
	}
	if j.CreatedAt.IsZero() {
		j.CreatedAt = now
	}
	j.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiDnevnikUTx(ctx, tx, j); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveOvjeraCOP zaključuje dnevnik COP-a u jednoj transakciji: stanje
// ovjere i potpisnik na dnevniku, potpisani PDF sa SHA-256 sažetkom, te obje
// verzije u knjizi. Ili sve, ili ništa: dnevnik ne može ostati ovjeren bez
// izvornika, ni izvornik bez ovjere. Već ovjeren dnevnik se ne ovjerava
// ponovno, ni kad dva zahtjeva stignu istodobno.
func (r *JournalRepository) SaveOvjeraCOP(ctx context.Context, j *models.Journal, pdf []byte) error {
	if j == nil || j.ID == "" || j.CentarSektor == "" {
		return errors.New("ovjera zahtijeva dnevnik COP-a")
	}
	if j.ZakljucenoAt == nil || j.ZakljucioID == "" {
		return errors.New("ovjera bez potpisnika i vremena")
	}
	if len(pdf) < 8 || string(pdf[:4]) != "%PDF" {
		return errors.New("izvornik nije PDF")
	}
	now := time.Now().UTC()
	h := fmt.Sprintf("%x", sha256.Sum256(pdf))
	kanal := journalChannel(j)
	opis, err := spremiPDF(ctx, EntityJournals, j.ID, kanal, pdf, h, now)
	if err != nil {
		return err
	}
	iz := models.IzvornikDnevnika{JournalID: j.ID, Otisak: opis.Otisak, Bajtova: opis.Bajtova,
		Vrsta: opis.Vrsta, Sazetak: h, UpdatedAt: now}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE journals SET zakljucio_id = ?, zakljucio = ?, zakljuceno_at = ?, ovjereni_zapisi = ?, updated_at = ?
		WHERE id = ? AND zakljuceno_at IS NULL`, j.ZakljucioID, j.Zakljucio, j.ZakljucenoAt.UTC(), kodirajOvjereneZapise(j.OvjereniZapisi), now, j.ID)
	if err != nil {
		return fmt.Errorf("upis ovjere: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("dnevnik je već ovjeren ili ne postoji")
	}
	j.UpdatedAt = now
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityJournals, j.ID, j); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, journalIzvornikUpsert, j.ID, iz.Otisak, iz.Bajtova, iz.Vrsta, h, now); err != nil {
		return fmt.Errorf("upis izvornika: %w", err)
	}
	if _, err = r.rec.RecordIn(ctx, tx, kanal, EntityJournalIzvornici, j.ID, iz); err != nil {
		return err
	}
	return tx.Commit()
}

const journalIzvornikUpsert = `INSERT INTO journal_izvornici (journal_id, otisak, bajtova, vrsta, sazetak, updated_at) VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT(journal_id) DO UPDATE SET otisak = excluded.otisak, bajtova = excluded.bajtova, vrsta = excluded.vrsta,
		sazetak = excluded.sazetak, updated_at = excluded.updated_at`

// IzvornikDnevnika čita potpisani PDF sa sažetkom kakav je upisan; nil kad ga nema
func (r *JournalRepository) IzvornikDnevnika(ctx context.Context, journalID string) (*models.IzvornikDnevnika, error) {
	iz := models.IzvornikDnevnika{JournalID: journalID}
	err := r.db.QueryRowContext(ctx, `SELECT otisak, bajtova, vrsta, sazetak, updated_at FROM journal_izvornici WHERE journal_id=?`, journalID).
		Scan(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, &iz.Sazetak, &iz.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if iz.PDF, err = pdfIzvornikaDnevnika(ctx, iz.Otisak); err != nil {
		return nil, fmt.Errorf("PDF izvornika dnevnika %s: %w", journalID, err)
	}
	return &iz, nil
}

// pdfIzvornikaDnevnika čita PDF izvornika iz spremišta. Kad ga ovo računalo
// nema, vraća prazno bez greške: PDF nije ovdje. Svaka druga greška (baza
// spremišta, čitanje datoteke) javlja se, jer prazno bi značilo da PDF nije
// ovdje i da ga ovo računalo traži, a to tada nije istina.
func pdfIzvornikaDnevnika(ctx context.Context, otisak string) ([]byte, error) {
	if otisak == "" {
		return nil, nil
	}
	if spremiste == nil {
		return nil, errBezSpremista
	}
	b, _, err := spremiste.Citaj(ctx, otisak)
	if errors.Is(err, sadrzaj.ErrNema) {
		return nil, nil
	}
	return b, err
}

// IzvornikDnevnikaNijeOvdje javlja, bez čitanja PDF-a, da dnevnik ima zapis
// izvornika, a spremište nema njegov PDF. Bez zapisa izvornika javlja false.
// Spremište koje se ne da pitati (Spremiste.Ima) javlja se kao PDF koji nije
// ovdje; točan razlog daje IzvornikDnevnika.
func (r *JournalRepository) IzvornikDnevnikaNijeOvdje(ctx context.Context, journalID string) (bool, error) {
	var otisak string
	err := r.db.QueryRowContext(ctx, `SELECT otisak FROM journal_izvornici WHERE journal_id=?`, journalID).Scan(&otisak)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && otisak == "") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if spremiste == nil {
		return false, errBezSpremista
	}
	return !spremiste.Ima(ctx, otisak), nil
}

func (r *JournalRepository) JournalIzvornik(ctx context.Context, journalID string) ([]byte, error) {
	var otisak string
	err := r.db.QueryRowContext(ctx, `SELECT otisak FROM journal_izvornici WHERE journal_id=?`, journalID).Scan(&otisak)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ucitajSadrzaj(ctx, otisak), nil
}

// --- list ---

const sheetColumns = `id, journal_id, number, date, label, conditions, temperature, wind_from, wind_to, pressure, precipitation,
	weather_source, water_levels, rating, rating_note, staff, machines, contractor_confirmed_by, contractor_confirmed_at,
	supervisor_confirmed_by, supervisor_confirmed_at, created_by, created_at, updated_at, vodostaji_programa`

func scanSheet(row rowScanner) (models.JournalSheet, error) {
	var s models.JournalSheet
	var date string
	var cAt, sAt sql.NullTime
	err := row.Scan(&s.ID, &s.JournalID, &s.Number, &date, &s.Label, &s.Conditions, &s.Temperature, &s.WindFrom, &s.WindTo, &s.Pressure,
		&s.Precipitation, &s.WeatherSource, &s.WaterLevels, &s.Rating, &s.RatingNote, &s.Staff, &s.Machines,
		&s.ContractorConfirmedBy, &cAt, &s.SupervisorConfirmedBy, &sAt, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt, &s.VodostajiPrograma)
	s.Date = parseDay(date)
	if cAt.Valid {
		t := cAt.Time
		s.ContractorConfirmedAt = &t
	}
	if sAt.Valid {
		t := sAt.Time
		s.SupervisorConfirmedAt = &t
	}
	return s, err
}

func sheetArgs(s *models.JournalSheet) []any {
	return []any{s.ID, s.JournalID, s.Number, dayKey(s.Date), s.Label, s.Conditions, s.Temperature, s.WindFrom, s.WindTo, s.Pressure,
		s.Precipitation, s.WeatherSource, s.WaterLevels, s.Rating, s.RatingNote, s.Staff, s.Machines,
		s.ContractorConfirmedBy, nullTime(s.ContractorConfirmedAt), s.SupervisorConfirmedBy, nullTime(s.SupervisorConfirmedAt), s.CreatedBy, s.CreatedAt.UTC(), s.UpdatedAt.UTC(),
		s.VodostajiPrograma}
}

const sheetUpsert = `INSERT INTO journal_sheets (` + sheetColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		number = excluded.number, date = excluded.date, label = excluded.label, conditions = excluded.conditions, temperature = excluded.temperature,
		wind_from = excluded.wind_from, wind_to = excluded.wind_to, pressure = excluded.pressure, precipitation = excluded.precipitation,
		weather_source = excluded.weather_source, water_levels = excluded.water_levels, rating = excluded.rating,
		rating_note = excluded.rating_note, staff = excluded.staff, machines = excluded.machines,
		contractor_confirmed_by = excluded.contractor_confirmed_by, contractor_confirmed_at = excluded.contractor_confirmed_at,
		supervisor_confirmed_by = excluded.supervisor_confirmed_by, supervisor_confirmed_at = excluded.supervisor_confirmed_at,
		updated_at = excluded.updated_at, vodostaji_programa = excluded.vodostaji_programa`

// ListSheets vraća listove dnevnika, najnoviji prvi
func (r *JournalRepository) ListSheets(ctx context.Context, journalID string) ([]models.JournalSheet, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+sheetColumns+` FROM journal_sheets WHERE journal_id = ? ORDER BY date DESC, number DESC`, journalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.JournalSheet
	for rows.Next() {
		s, err := scanSheet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_entries WHERE sheet_id = ?`, out[i].ID).Scan(&out[i].EntryCount)
	}
	return out, nil
}

// GetSheet vraća list po identitetu
func (r *JournalRepository) GetSheet(ctx context.Context, id string) (*models.JournalSheet, error) {
	s, err := scanSheet(r.db.QueryRowContext(ctx, `SELECT `+sheetColumns+` FROM journal_sheets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveSheet upisuje list; novi dobiva sljedeći redni broj u dnevniku
func (r *JournalRepository) SaveSheet(ctx context.Context, s *models.JournalSheet) error {
	now := time.Now().UTC()
	if s.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		s.ID = id.String()
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Number == 0 {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM journal_sheets WHERE journal_id = ?`, s.JournalID).Scan(&s.Number); err != nil {
			return err
		}
	}
	if err := r.upisiListUTx(ctx, tx, s); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveSheetWithEntry u jednoj transakciji otvara novi list i na njega upisuje
// prvi upis, s obje verzije u knjizi: uspiju oba ili nijedan, pa neuspjeli
// upis ne ostavlja prazan list u dnevniku ni u knjizi verzija.
func (r *JournalRepository) SaveSheetWithEntry(ctx context.Context, s *models.JournalSheet, e *models.JournalEntry) error {
	now := time.Now().UTC()
	pripremiNoviList(s, now)
	pripremiNoviUpis(e, s, now)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.dodijeliBrojIUpisiList(ctx, tx, s); err != nil {
		return err
	}
	if err := r.upisiUpisUTx(ctx, tx, e); err != nil {
		return err
	}
	return tx.Commit()
}

func pripremiNoviList(s *models.JournalSheet, now time.Time) {
	if s.ID == "" {
		s.ID = uuid.Must(uuid.NewV7()).String()
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
}

func pripremiNoviUpis(e *models.JournalEntry, s *models.JournalSheet, now time.Time) {
	if e.ID == "" {
		e.ID = uuid.Must(uuid.NewV7()).String()
	}
	e.JournalID, e.SheetID, e.Date = s.JournalID, s.ID, s.Date
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
}

func (r *JournalRepository) dodijeliBrojIUpisiList(ctx context.Context, tx *sql.Tx, s *models.JournalSheet) error {
	if s.Number == 0 {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM journal_sheets WHERE journal_id = ?`, s.JournalID).Scan(&s.Number); err != nil {
			return err
		}
	}
	return r.upisiListUTx(ctx, tx, s)
}

// ErrListNijePronaden javlja da lista koji se mijenja nema u bazi
var ErrListNijePronaden = errors.New("list nije pronađen")

// IzmijeniList u jednoj transakciji pročita list id kakav je sad u bazi,
// preda ga izmjeni i spremi s verzijom u knjizi. Kad izmjena vrati grešku,
// ništa se ne sprema. Tako se ne gubi ono što je netko drugi u međuvremenu
// upisao (potvrda, osoblje, strojevi): spremanje cijele ranije pročitane
// kopije to bi prepisalo. Vraća spremljeni list.
func (r *JournalRepository) IzmijeniList(ctx context.Context, id string, izmjena func(*models.JournalSheet) error) (*models.JournalSheet, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	s, err := listUTx(ctx, tx, id)
	if err == nil {
		err = izmjena(s)
	}
	if err == nil {
		err = r.upisiListUTx(ctx, tx, s)
	}
	if err != nil {
		return nil, err
	}
	return s, tx.Commit()
}

// listUTx čita list id unutar transakcije tx
func listUTx(ctx context.Context, tx *sql.Tx, id string) (*models.JournalSheet, error) {
	s, err := scanSheet(tx.QueryRowContext(ctx, `SELECT `+sheetColumns+` FROM journal_sheets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrListNijePronaden
	}
	return &s, err
}

// upisiListUTx sprema list s u knjigu i na površinu, u transakciji tx. Na
// površinu ide list složen iz svih verzija (postaviListDnevnika), isti koji
// će nakon razmjene pokazati i druga računala.
func (r *JournalRepository) upisiListUTx(ctx context.Context, tx *sql.Tx, s *models.JournalSheet) error {
	s.UpdatedAt = time.Now().UTC()
	kanal := channelOfJournal(ctx, tx, s.JournalID)
	if err := r.zabiljeziVodostaje(ctx, tx, kanal, s); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityJournalSheets, s.ID, s); err != nil {
		return err
	}
	if err := postaviListDnevnika(ctx, tx, s.ID, *s); err != nil {
		return fmt.Errorf("greška pri upisu lista: %w", err)
	}
	return nil
}

// --- upis ---

const entryColumns = `e.id, e.journal_id, e.sheet_id, e.number, e.date, e.kind, e.side, e.maintained_water_id, e.section_code, e.place,
	e.work_item_id, e.text, e.hours, e.due_date, e.status, e.parent_id, e.voided, e.void_reason, e.voided_by,
	e.user_id, e.user_name, e.happened_at, e.reported_by, e.podrucje, e.uloga_davatelja,
	e.davatelj_id, e.davatelj, e.odgovor, e.odgovor_napomena, e.odgovor_at, e.created_at, e.updated_at,
	COALESCE(w.official_name, st.name, mw.name, ''), COALESCE(wi.description, ''), COALESCE(wi.number, '')`

const entryFrom = ` FROM journal_entries e
	LEFT JOIN maintained_waters mw ON mw.id = e.maintained_water_id AND e.maintained_water_id <> ''
	LEFT JOIN watercourses w ON w.code = mw.watercourse_code AND mw.watercourse_code <> ''
	LEFT JOIN structures st ON st.id = mw.structure_id AND mw.structure_id <> ''
	LEFT JOIN work_items wi ON wi.id = e.work_item_id AND e.work_item_id <> ''`

func scanEntry(row rowScanner) (models.JournalEntry, error) {
	var e models.JournalEntry
	var date string
	var due sql.NullString
	var dogodilo sql.NullTime
	var podrucje sql.NullInt64
	var odgovorAt sql.NullTime
	var voided int
	err := row.Scan(&e.ID, &e.JournalID, &e.SheetID, &e.Number, &date, &e.Kind, &e.Side, &e.MaintainedWaterID, &e.SectionCode, &e.Place,
		&e.WorkItemID, &e.Text, &e.Hours, &due, &e.Status, &e.ParentID, &voided, &e.VoidReason, &e.VoidedBy,
		&e.UserID, &e.UserName, &dogodilo, &e.ReportedBy, &podrucje, &e.UlogaDavatelja,
		&e.DavateljID, &e.Davatelj, &e.Odgovor, &e.OdgovorNapomena, &odgovorAt, &e.CreatedAt, &e.UpdatedAt,
		&e.LocationName, &e.WorkItemText, &e.WorkItemNo)
	e.Date = parseDay(date)
	if podrucje.Valid && podrucje.Int64 > 0 {
		n := int(podrucje.Int64)
		e.Podrucje = &n
	}
	if dogodilo.Valid {
		t := dogodilo.Time
		e.HappenedAt = &t
	}
	if odgovorAt.Valid {
		t := odgovorAt.Time
		e.OdgovorAt = &t
	}
	e.Voided = voided != 0
	if due.Valid && due.String != "" {
		t := parseDay(due.String)
		e.DueDate = &t
	}
	return e, err
}

const entryUpsert = `INSERT INTO journal_entries (id, journal_id, sheet_id, number, date, kind, side, maintained_water_id, section_code, place,
		work_item_id, text, hours, due_date, status, parent_id, voided, void_reason, voided_by, user_id, user_name,
		happened_at, reported_by, podrucje, uloga_davatelja, davatelj_id, davatelj, odgovor, odgovor_napomena, odgovor_at,
		created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		sheet_id = excluded.sheet_id, number = excluded.number, date = excluded.date, kind = excluded.kind, side = excluded.side,
		maintained_water_id = excluded.maintained_water_id, section_code = excluded.section_code, place = excluded.place,
		work_item_id = excluded.work_item_id, text = excluded.text, hours = excluded.hours, due_date = excluded.due_date,
		status = excluded.status, parent_id = excluded.parent_id, voided = excluded.voided, void_reason = excluded.void_reason,
		voided_by = excluded.voided_by, user_name = excluded.user_name,
		happened_at = excluded.happened_at, reported_by = excluded.reported_by, podrucje = excluded.podrucje,
		uloga_davatelja = excluded.uloga_davatelja, davatelj_id = excluded.davatelj_id, davatelj = excluded.davatelj,
		odgovor = excluded.odgovor, odgovor_napomena = excluded.odgovor_napomena, odgovor_at = excluded.odgovor_at,
		updated_at = excluded.updated_at`

func entryArgs(e *models.JournalEntry) []any {
	return []any{e.ID, e.JournalID, e.SheetID, e.Number, dayKey(e.Date), e.Kind, e.Side, e.MaintainedWaterID, e.SectionCode, e.Place,
		e.WorkItemID, e.Text, e.Hours, nullDay(e.DueDate), e.Status, e.ParentID, boolInt(e.Voided), e.VoidReason, e.VoidedBy,
		e.UserID, e.UserName, vrijemeZaBazuP(e.HappenedAt), e.ReportedBy, podrucjeArg(e), e.UlogaDavatelja,
		e.DavateljID, e.Davatelj, e.Odgovor, e.OdgovorNapomena, vrijemeZaBazuP(e.OdgovorAt), e.CreatedAt.UTC(), e.UpdatedAt.UTC()}
}

// podrucjeArg: NULL za cijeli sektor
func podrucjeArg(e *models.JournalEntry) any {
	if e.ZaPodrucje() {
		return *e.Podrucje
	}
	return nil
}

func (r *JournalRepository) queryEntries(ctx context.Context, where string, args ...any) ([]models.JournalEntry, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+entryColumns+entryFrom+` WHERE `+where+` ORDER BY e.date, e.number, e.created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.JournalEntry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EntriesForSheet vraća upise jednog lista
func (r *JournalRepository) EntriesForSheet(ctx context.Context, sheetID string) ([]models.JournalEntry, error) {
	return r.queryEntries(ctx, `e.sheet_id = ?`, sheetID)
}

// OpenTasks vraća otvorene naloge dnevnika
func (r *JournalRepository) OpenTasks(ctx context.Context, journalID string) ([]models.JournalEntry, error) {
	return r.queryEntries(ctx, `e.journal_id = ? AND e.kind = ? AND e.status = ? AND e.voided = 0`, journalID, models.EntryKindTask, models.TaskOpen)
}

// NaloziDavatelja vraća naloge iz dnevnika A.02 koje je osoba dala
// izvođačima: primljene naloge u kojima je izabrana kao davatelj, dok su
// otvoreni ili čekaju njezin odgovor, i otvorene naloge koje je sama upisala
func (r *JournalRepository) NaloziDavatelja(ctx context.Context, userID string) ([]models.JournalEntry, error) {
	return r.queryEntries(ctx, `e.kind = ? AND e.voided = 0 AND e.journal_id IN (SELECT id FROM journals WHERE kind = ?)
		AND ((e.davatelj_id = ? AND (e.status = ? OR e.odgovor = '')) OR (e.user_id = ? AND e.side = ? AND e.status = ?))`,
		models.EntryKindTask, models.JournalKindMaintenanceA02, userID, models.TaskOpen, userID, models.EntrySideSupervisor, models.TaskOpen)
}

// NaloziNaDionici vraća naloge svih firmi na dionici iz dnevnika A.02:
// otvorene i one s lista od dana od nadalje
func (r *JournalRepository) NaloziNaDionici(ctx context.Context, dionica string, od time.Time) ([]models.JournalEntry, error) {
	return r.queryEntries(ctx, `e.kind = ? AND e.voided = 0 AND e.section_code = ? AND e.journal_id IN (SELECT id FROM journals WHERE kind = ?)
		AND (e.status = ? OR e.date >= ?)`, models.EntryKindTask, dionica, models.JournalKindMaintenanceA02, models.TaskOpen, dayKey(od))
}

// GetEntry vraća upis
func (r *JournalRepository) GetEntry(ctx context.Context, id string) (*models.JournalEntry, error) {
	e, err := scanEntry(r.db.QueryRowContext(ctx, `SELECT `+entryColumns+entryFrom+` WHERE e.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// ErrUpisNijePronaden javlja da upisa koji se mijenja nema u bazi
var ErrUpisNijePronaden = errors.New("upis nije pronađen")

// IzmijeniUpis u jednoj transakciji pročita upis id, njegov dnevnik i
// (kad ga ima) njegov list kakvi su sad u bazi, preda ih izmjeni i spremi
// upis s verzijom u knjizi. Kad izmjena vrati grešku, ništa se ne sprema:
// provjere ovjere dnevnika i potvrde lista idu zajedno sa spremanjem, a
// istodobne izmjene različitih polja istog upisa ne pregaze jedna drugu.
func (r *JournalRepository) IzmijeniUpis(ctx context.Context, id string, izmjena func(*models.JournalEntry, *models.JournalSheet, *models.Journal) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, sh, j, err := upisOkolinaUTx(ctx, tx, id)
	if err == nil {
		err = izmjena(e, sh, j)
	}
	if err == nil {
		e.UpdatedAt = time.Now().UTC()
		err = r.upisiUpisUTx(ctx, tx, e)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// upisOkolinaUTx čita upis id, njegov dnevnik i (kad ga ima) njegov list u
// transakciji tx
func upisOkolinaUTx(ctx context.Context, tx *sql.Tx, id string) (*models.JournalEntry, *models.JournalSheet, *models.Journal, error) {
	e, err := upisUTx(ctx, tx, id)
	if err != nil {
		return nil, nil, nil, err
	}
	j, err := dnevnikUTx(ctx, tx, e.JournalID)
	if err != nil || e.SheetID == "" {
		return e, nil, j, err
	}
	sh, err := listUTx(ctx, tx, e.SheetID)
	if errors.Is(err, ErrListNijePronaden) {
		return e, nil, j, nil
	}
	return e, sh, j, err
}

// dnevnikUTx čita dnevnik id unutar transakcije tx; nil bez greške kad ga nema
func dnevnikUTx(ctx context.Context, tx *sql.Tx, id string) (*models.Journal, error) {
	j, err := scanJournal(tx.QueryRowContext(ctx, `SELECT `+journalColumns+` FROM journals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}

// upisUTx čita upis id unutar transakcije tx
func upisUTx(ctx context.Context, tx *sql.Tx, id string) (*models.JournalEntry, error) {
	e, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+entryFrom+` WHERE e.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUpisNijePronaden
	}
	return &e, err
}

// SaveEntry upisuje upis; novi dobiva sljedeći redni broj u dnevniku. Upisi se
// ne brišu — storniranje je izmjena s razlogom.
func (r *JournalRepository) SaveEntry(ctx context.Context, e *models.JournalEntry) error {
	return r.SaveEntryNaListu(ctx, e, nil)
}

// SaveEntryNaListu upisuje upis kao SaveEntry, a prije toga, u istoj
// transakciji, preda list upisa kakav je sad u bazi provjeri. Kad provjera
// vrati grešku, upis se ne sprema; tako upis ne prođe na list koji je
// netko potvrdio trenutak prije. Bez provjere je isto što i SaveEntry.
func (r *JournalRepository) SaveEntryNaListu(ctx context.Context, e *models.JournalEntry, provjera func(*models.JournalSheet) error) error {
	now := time.Now().UTC()
	if e.ID == "" {
		e.ID = uuid.Must(uuid.NewV7()).String()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if provjera != nil {
		err = provjeriListUTx(ctx, tx, e.SheetID, provjera)
	}
	if err == nil {
		err = r.upisiUpisUTx(ctx, tx, e)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// provjeriListUTx preda list id kakav je u transakciji tx provjeri
func provjeriListUTx(ctx context.Context, tx *sql.Tx, id string, provjera func(*models.JournalSheet) error) error {
	sh, err := listUTx(ctx, tx, id)
	if err != nil {
		return err
	}
	return provjera(sh)
}

// upisiUpisUTx daje upisu e broj kad ga nema, pa ga sprema u knjigu i na
// površinu, u transakciji tx. Na površinu ide upis složen iz svih živih
// verzija (postaviUpisDnevnika), isti koji će nakon razmjene pokazati i druga
// računala.
func (r *JournalRepository) upisiUpisUTx(ctx context.Context, tx *sql.Tx, e *models.JournalEntry) error {
	if e.Number == 0 {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM journal_entries WHERE journal_id = ?`, e.JournalID).Scan(&e.Number); err != nil {
			return err
		}
	}
	kanal := channelOfJournal(ctx, tx, e.JournalID)
	if err := r.zabiljeziSpojeniUpis(ctx, tx, kanal, e); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityJournalEntries, e.ID, e); err != nil {
		return err
	}
	if err := postaviUpisDnevnika(ctx, tx, e.ID, *e); err != nil {
		return fmt.Errorf("greška pri upisu u dnevnik: %w", err)
	}
	return nil
}

// PisaoUDnevnik javlja je li osoba u dnevniku otvorila list ili upisala
// zapis (i storniran upis je njezin). Samo čita.
func (r *JournalRepository) PisaoUDnevnik(ctx context.Context, journalID, userID string) (bool, error) {
	var pisao bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM journal_sheets WHERE journal_id = ? AND created_by = ?)
		OR EXISTS (SELECT 1 FROM journal_entries WHERE journal_id = ? AND user_id = ?)`, journalID, userID, journalID, userID).Scan(&pisao)
	return pisao, err
}

// NumberGaps vraća redne brojeve koji u dnevniku nedostaju od 1 do zadnjeg
// upisa — kontrola da nijedan upis nije nestao
func (r *JournalRepository) NumberGaps(ctx context.Context, journalID string) ([]int, error) {
	return r.rupeBrojeva(ctx, journalID, false)
}

// NumberGapsOdPrvog vraća redne brojeve koji nedostaju između prvog
// pozitivnog i zadnjeg rednog broja u dnevniku (za dnevnik COP-a koji može
// nastaviti brojeve iz ranijeg sveska ili uveza)
func (r *JournalRepository) NumberGapsOdPrvog(ctx context.Context, journalID string) ([]int, error) {
	return r.rupeBrojeva(ctx, journalID, true)
}

// rupeBrojeva čita pozitivne redne brojeve upisa u dnevniku i vraća brojeve
// koji nedostaju; kad je odPrvog true, niz počinje od prvog pronađenog broja
func (r *JournalRepository) rupeBrojeva(ctx context.Context, journalID string, odPrvog bool) ([]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT number FROM journal_entries WHERE journal_id = ? AND number > 0 ORDER BY number`, journalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var gaps []int
	expect := 1
	prvi := odPrvog
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		if prvi {
			expect, prvi = n, false
		}
		for expect < n {
			gaps = append(gaps, expect)
			expect++
		}
		if n >= expect {
			expect = n + 1
		}
	}
	return gaps, rows.Err()
}

// DuplicateEntryNumbers vraća redne brojeve upisa koji se u dnevniku
// ponavljaju (dva ili više upisa s istim brojem > 0), uzlazno
func (r *JournalRepository) DuplicateEntryNumbers(ctx context.Context, journalID string) ([]int, error) {
	return r.ponovljeniBrojevi(ctx, `SELECT number FROM journal_entries WHERE journal_id = ? AND number > 0 GROUP BY number HAVING COUNT(*) > 1 ORDER BY number`, journalID)
}

// DuplicateSheetNumbers vraća redne brojeve listova koji se u dnevniku
// ponavljaju (dva ili više listova s istim brojem > 0), uzlazno
func (r *JournalRepository) DuplicateSheetNumbers(ctx context.Context, journalID string) ([]int, error) {
	return r.ponovljeniBrojevi(ctx, `SELECT number FROM journal_sheets WHERE journal_id = ? AND number > 0 GROUP BY number HAVING COUNT(*) > 1 ORDER BY number`, journalID)
}

// ponovljeniBrojevi izvršava upit ponovljenih rednih brojeva jednog dnevnika
func (r *JournalRepository) ponovljeniBrojevi(ctx context.Context, upit, journalID string) ([]int, error) {
	rows, err := r.db.QueryContext(ctx, upit, journalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// BrojPoVrstama broji dnevnike po vrsti, za razdjelnicu na /dnevnici.
//
// Dnevnici se razlikuju po tome tko ih vodi i čemu služe: dežurni zapisnik
// COP-a nije isto što i dnevnik usluge održavanja, pa ni ne stoje na istom
// popisu. Brojka uz karticu kaže ima li se ondje što otvoriti.
func (r *JournalRepository) BrojPoVrstama(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT kind, count(*) FROM journals GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// EntriesForJournal vraća sve zapise dnevnika, redom kojim su pisani.
//
// Dnevnik COP-a nema listova: dežurstvo teče danima i zapis se veže izravno na
// dnevnik, pa se čita po dnevniku a ne po listu.
func (r *JournalRepository) EntriesForJournal(ctx context.Context, journalID string) ([]models.JournalEntry, error) {
	return r.queryEntries(ctx, `e.journal_id = ?`, journalID)
}

// ListCOPJournals vraća dnevnike centara obrane.
//
// Ne ide preko branjenog područja: dnevnik COP-a vezan je na centar i područje
// mu je prazno, pa ga popis po području nikad ne bi našao. Prazan sektor znači
// sve centre koje osoba smije vidjeti.
// CentriSDnevnicima vraća sektore koji imaju barem jedan dnevnik COP-a, s
// imenom centra — za birač na popisu.
func (r *JournalRepository) CentriSDnevnicima(ctx context.Context) ([]models.Centar, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.center_cop, count(*)
		FROM journals j JOIN sectors s ON s.id = j.centar_sektor
		WHERE j.centar_sektor IS NOT NULL AND j.centar_sektor <> ''
		GROUP BY s.id ORDER BY s.center_cop`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Centar
	for rows.Next() {
		var c models.Centar
		if err := rows.Scan(&c.Sektor, &c.Naziv, &c.Dnevnika); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *JournalRepository) ListCOPJournals(ctx context.Context, sektor string) ([]models.Journal, error) {
	q := `SELECT ` + journalColumns + ` FROM journals WHERE centar_sektor IS NOT NULL AND centar_sektor <> ''`
	var args []any
	if sektor != "" {
		q += ` AND centar_sektor = ?`
		args = append(args, sektor)
	}
	q += ` ORDER BY started_at DESC, year DESC, title`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Journal
	for rows.Next() {
		j, err := scanJournal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		r.decorateJournal(ctx, &out[i])
	}
	return out, nil
}

// ArhivirajDnevnik miče dnevnik s površine sa svime što nosi — listovima,
// zapisima i dežurstvima — i svako od toga bilježi u knjizi kao arhivirano,
// pa i drugi čvorovi znaju da ga više nema. Ništa se ne gubi iz knjige.
// Spomenik dobiva svaki zapis dnevnika koji je u knjizi živ, i onaj kojeg na
// površini ovog čvora nema (npr. upis koji ovdje nije prošao primjenu):
// inače bi ostao živ u knjizi, a čvor koji primi obrisan dnevnik pokušavao
// bi ga upisati pri svakoj razmjeni. Spomenik nosi zadnju verziju zapisa, u
// njezinom kanalu. Vraća koliko je zapisa i dežurstava otišlo s površine.
func (r *JournalRepository) ArhivirajDnevnik(ctx context.Context, j *models.Journal) (int, error) {
	zivi, err := r.rec.LatestOf(ctx, djecaDnevnika)
	if err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	channel := channelOfJournal(ctx, tx, j.ID)
	otislo, err := skiniDjecuDnevnika(ctx, tx, j.ID)
	if err != nil {
		return 0, err
	}
	for _, v := range zapisiDnevnika(zivi, j.ID) {
		if _, err := r.rec.ArchiveIn(ctx, tx, v.Channel, v.Entity, v.EntityID, v.Payload); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM journals WHERE id = ?`, j.ID); err != nil {
		return 0, err
	}
	if _, err := r.rec.ArchiveIn(ctx, tx, channel, EntityJournals, j.ID, j); err != nil {
		return 0, err
	}
	return otislo, tx.Commit()
}

// djecaDnevnika su zapisi koji pripadaju dnevniku i odlaze s njim
var djecaDnevnika = []string{EntityJournalEntries, EntityJournalSheets, EntityDezurstva}

// skiniDjecuDnevnika miče s površine listove, upise i dežurstva dnevnika i
// vraća koliko je upisa i dežurstava otišlo
func skiniDjecuDnevnika(ctx context.Context, tx *sql.Tx, journalID string) (int, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM journal_sheets WHERE journal_id = ?`, journalID); err != nil {
		return 0, err
	}
	otislo := 0
	for _, tablica := range []string{"journal_entries", "dezurstva"} {
		res, err := tx.ExecContext(ctx, `DELETE FROM `+tablica+` WHERE journal_id = ?`, journalID)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		otislo += int(n)
	}
	return otislo, nil
}

// zapisiDnevnika su od zadnjih verzija upisa, listova i dežurstava one koje
// su žive i pripadaju dnevniku
func zapisiDnevnika(verzije []ledger.Version, journalID string) []ledger.Version {
	var out []ledger.Version
	for _, v := range verzije {
		var z struct {
			JournalID string `json:"journal_id"`
		}
		if !v.Archived && json.Unmarshal(v.Payload, &z) == nil && z.JournalID == journalID {
			out = append(out, v)
		}
	}
	return out
}
