package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntityDnevnaIzvjesca je naziv entiteta dnevnih izvješća u knjizi verzija
const EntityDnevnaIzvjesca = "dnevna_izvjesca"

// ShemaIzvjesca je shema izvješća dionica i sektora u knjizi verzija.
// Podignuta je Odlukama (8. 10. 2026.), pitanje 12: izmjena predanog
// izvješća vraća ga u nacrt, a izvješće sektora koje je bilo predano ne
// briše se. Program 0.0.34 to ne zna (njegova izmjena ostavlja izvješće
// predanim, a brisanje bi se razmjenom proširilo na sve čvorove), pa
// izvješće koje je zadnji zapisao noviji program ne uređuje: sprema ga,
// prenosi i prikazuje, a za izmjenu traži ažuriranje (ledger/shema.go,
// pravilo 2).
const ShemaIzvjesca = 2

func init() {
	ledger.PostaviShemu(EntityDnevnaIzvjesca, ShemaIzvjesca)
	ledger.PostaviShemu(EntitySektorskaIzvjesca, ShemaIzvjesca)
}

// Izvješće putuje kanalom svog dnevnika COP-a kad ga ima, inače zajedničkim
const izvjesceUpsert = `INSERT INTO dnevna_izvjesca (id, journal_id, section_code, dan, stadij, sadrzaj, izradio_id, izradio, izradeno_at, predano_at, created_at, updated_at, trag_predaje)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET journal_id = excluded.journal_id, section_code = excluded.section_code, dan = excluded.dan,
		stadij = excluded.stadij, sadrzaj = excluded.sadrzaj, izradio_id = excluded.izradio_id, izradio = excluded.izradio,
		izradeno_at = excluded.izradeno_at, predano_at = excluded.predano_at, created_at = excluded.created_at, updated_at = excluded.updated_at,
		trag_predaje = excluded.trag_predaje`

func izvjesceArgs(i *models.DnevnoIzvjesce) ([]any, error) {
	sadrzaj, err := json.Marshal(i.Sadrzaj)
	if err != nil {
		return nil, err
	}
	var predano any
	if i.PredanoAt != nil {
		predano = i.PredanoAt.UTC()
	}
	return []any{i.ID, i.JournalID, i.SectionCode, i.DanKey(), string(i.Stadij), string(sadrzaj), i.IzradioID, i.Izradio, i.IzradenoAt.UTC(), predano, i.CreatedAt.UTC(), i.UpdatedAt.UTC(),
		tragPredaje(i.TragPredaje)}, nil
}

const izvjesceColumns = `i.id, i.journal_id, i.section_code, i.dan, i.stadij, i.sadrzaj, i.izradio_id, i.izradio, i.izradeno_at, i.predano_at, i.created_at, i.updated_at,
	i.trag_predaje, COALESCE(s.sector_id, ''), COALESCE(a.name, '')`
const izvjesceFrom = ` FROM dnevna_izvjesca i LEFT JOIN sections s ON s.code = i.section_code LEFT JOIN areas a ON a.id = s.area_id`

func scanIzvjesce(row interface{ Scan(...any) error }) (*models.DnevnoIzvjesce, error) {
	var i models.DnevnoIzvjesce
	var dan, stadij, sadrzaj, trag string
	var predano sql.NullTime
	if err := row.Scan(&i.ID, &i.JournalID, &i.SectionCode, &dan, &stadij, &sadrzaj, &i.IzradioID, &i.Izradio, &i.IzradenoAt, &predano, &i.CreatedAt, &i.UpdatedAt,
		&trag, &i.Sektor, &i.Podrucje); err != nil {
		return nil, err
	}
	if err := citajTragPredaje(trag, &i.TragPredaje); err != nil {
		return nil, fmt.Errorf("trag predaje izvješća %s: %w", i.ID, err)
	}
	i.Dan = parseDay(dan)
	i.Stadij = models.DefensePhase(stadij)
	if sadrzaj != "" {
		if err := json.Unmarshal([]byte(sadrzaj), &i.Sadrzaj); err != nil {
			return nil, fmt.Errorf("sadržaj izvješća %s: %w", i.ID, err)
		}
	}
	i.Vodotok = i.Sadrzaj.Vodotok
	i.IzradenoAt = i.IzradenoAt.In(models.Zagreb)
	if predano.Valid {
		t := predano.Time.In(models.Zagreb)
		i.PredanoAt = &t
	}
	return &i, nil
}

// Trag predaje (prvo vrijeme predaje, tko je predao, tko je mijenjao nakon
// predaje) stoji u jednom stupcu kao JSON, za izvješća dionica i sektora.
func tragPredaje(t models.TragPredaje) string {
	b, _ := json.Marshal(t) // samo nizovi i vremena: Marshal ne javlja grešku
	return string(b)
}

func citajTragPredaje(s string, t *models.TragPredaje) error {
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), t)
}

type IzvjescaRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewIzvjescaRepository(db *sql.DB, rec *ledger.Recorder) *IzvjescaRepository {
	return &IzvjescaRepository{db: db, rec: rec}
}

// ErrIzvjescePromijenjeno javlja da je spremljeno izvješće u međuvremenu
// nastalo ili se promijenilo otkad je osoba otvorila obrazac.
type ErrIzvjescePromijenjeno struct {
	ID     string
	Oznaka string // kad za taj dan već postoji izvješće, npr. „izvješće dionice P.1.1 za 10.4.2026.”
	Tko    string
	Kada   time.Time
}

func (e *ErrIzvjescePromijenjeno) Error() string {
	opis := ""
	if !e.Kada.IsZero() {
		opis = " (zadnji upis: " + strings.TrimPrefix(e.Tko+", ", ", ") + e.Kada.In(models.Zagreb).Format("2.1.2006. u 15:04") + ")"
	}
	if e.Oznaka != "" {
		return "Tvoj unos nije spremljen: " + e.Oznaka + " već postoji" + opis + "."
	}
	return "Tvoj unos nije spremljen: izvješće je u međuvremenu promijenjeno" + opis + "."
}

// Save upisuje ili mijenja izvješće i bilježi verziju; kad je zadana
// ZatekaoVerziju, u istoj transakciji provjerava da se izvješće u međuvremenu
// nije promijenilo ni nastalo za taj dan.
func (r *IzvjescaRepository) Save(ctx context.Context, i *models.DnevnoIzvjesce) error {
	now := time.Now().UTC()
	novo := i.ID == ""
	if novo {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		i.ID = id.String()
	}
	if i.CreatedAt.IsZero() {
		i.CreatedAt = now
	}
	i.UpdatedAt = now
	args, err := izvjesceArgs(i)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := provjeriVerzijuDnevnogTx(ctx, tx, i, novo); err != nil {
		return err
	}
	if err := upisiIzvjesceTx(ctx, tx, r.rec, izvjesceUpsert, "upis dnevnog izvješća", i.JournalID, EntityDnevnaIzvjesca, i.ID, i, args); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	osvjeziZatekao(&i.ZatekaoVerziju, i.UpdatedAt)
	return nil
}

// upisiIzvjesceTx upisuje izvješće i njegovu verziju u istoj transakciji,
// kanalom dnevnika COP-a kad ga ima.
func upisiIzvjesceTx(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, upsertSQL, errPrefix, journalID, entity, id string, payload any, args []any) error {
	if _, err := tx.ExecContext(ctx, upsertSQL, args...); err != nil {
		return fmt.Errorf("%s: %w", errPrefix, err)
	}
	if journalID != "" {
		_, err := rec.RecordIn(ctx, tx, channelOfJournal(ctx, tx, journalID), entity, id, payload)
		return err
	}
	_, err := rec.Record(ctx, tx, entity, id, payload)
	return err
}

// osvjeziZatekao poslije upisa pamti novu verziju, da isti zapis u memoriji
// smije spremiti još jednom.
func osvjeziZatekao(zatekao **time.Time, updated time.Time) {
	if *zatekao != nil {
		t := updated
		*zatekao = &t
	}
}

// provjeriVerzijuDnevnogTx odbija upis kad je izvješće u međuvremenu nastalo
// ili se promijenilo. Izvješće koje je netko obrisao smije se spremiti.
func provjeriVerzijuDnevnogTx(ctx context.Context, tx *sql.Tx, i *models.DnevnoIzvjesce, novo bool) error {
	if i.ZatekaoVerziju == nil {
		return nil
	}
	if novo {
		cur, err := scanIzvjesce(tx.QueryRowContext(ctx, `SELECT `+izvjesceColumns+izvjesceFrom+` WHERE i.section_code = ? AND i.dan = ?`, i.SectionCode, dayKey(i.Dan)))
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		return &ErrIzvjescePromijenjeno{
			ID: cur.ID, Oznaka: fmt.Sprintf("izvješće dionice %s za %s", i.SectionCode, i.Dan.Format("2.1.2006.")),
			Tko: cur.ZadnjiSpremio(cur.PredanoAt, cur.Izradio), Kada: cur.UpdatedAt,
		}
	}
	// Pravo pisanja uzima prvi upis transakcije, kao u SaveAktIstuVerziju.
	if _, err := tx.ExecContext(ctx, `UPDATE dnevna_izvjesca SET updated_at = updated_at WHERE id = ?`, i.ID); err != nil {
		return err
	}
	cur, err := scanIzvjesce(tx.QueryRowContext(ctx, `SELECT `+izvjesceColumns+izvjesceFrom+` WHERE i.id = ?`, i.ID))
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if !cur.UpdatedAt.Equal(*i.ZatekaoVerziju) {
		return &ErrIzvjescePromijenjeno{ID: cur.ID, Tko: cur.ZadnjiSpremio(cur.PredanoAt, cur.Izradio), Kada: cur.UpdatedAt}
	}
	return nil
}

// Get vraća izvješće; nil kad ga nema
func (r *IzvjescaRepository) Get(ctx context.Context, id string) (*models.DnevnoIzvjesce, error) {
	i, err := scanIzvjesce(r.db.QueryRowContext(ctx, `SELECT `+izvjesceColumns+izvjesceFrom+` WHERE i.id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return i, err
}

// ZaDan vraća izvješće dionice za dan; nil kad ga nema
func (r *IzvjescaRepository) ZaDan(ctx context.Context, sectionCode string, dan time.Time) (*models.DnevnoIzvjesce, error) {
	i, err := scanIzvjesce(r.db.QueryRowContext(ctx, `SELECT `+izvjesceColumns+izvjesceFrom+` WHERE i.section_code = ? AND i.dan = ?`, sectionCode, dayKey(dan)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return i, err
}

// List vraća izvješća, najnoviji dan prvi; filtri su po dnevniku, dionici
// ili danu, prazno znači sve
func (r *IzvjescaRepository) List(ctx context.Context, journalID, sectionCode, sektor string, dan *time.Time) ([]models.DnevnoIzvjesce, error) {
	q := `SELECT ` + izvjesceColumns + izvjesceFrom + ` WHERE 1=1`
	var args []any
	if journalID != "" {
		q += ` AND i.journal_id = ?`
		args = append(args, journalID)
	}
	if sectionCode != "" {
		q += ` AND i.section_code = ?`
		args = append(args, sectionCode)
	}
	if sektor != "" {
		q += ` AND s.sector_id = ?`
		args = append(args, sektor)
	}
	if dan != nil {
		q += ` AND i.dan = ?`
		args = append(args, dayKey(*dan))
	}
	q += ` ORDER BY i.dan DESC, i.section_code`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.DnevnoIzvjesce
	for rows.Next() {
		i, err := scanIzvjesce(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// Broj broji sva izvješća, za razdjelnicu
func (r *IzvjescaRepository) Broj(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM dnevna_izvjesca`).Scan(&n)
	return n, err
}

// Arhiviraj miče izvješće s površine; u knjizi ostaje arhivirano
func (r *IzvjescaRepository) Arhiviraj(ctx context.Context, i *models.DnevnoIzvjesce) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM dnevna_izvjesca WHERE id = ?`, i.ID); err != nil {
		return err
	}
	if i.JournalID != "" {
		_, err = r.rec.ArchiveIn(ctx, tx, channelOfJournal(ctx, tx, i.JournalID), EntityDnevnaIzvjesca, i.ID, i)
	} else {
		_, err = r.rec.Archive(ctx, tx, EntityDnevnaIzvjesca, i.ID, i)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
