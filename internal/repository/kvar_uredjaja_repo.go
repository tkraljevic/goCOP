package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntityKvaroviUredjaja su ručne oznake kvara mjernog uređaja
// (models.KvarUredjaja), u zajedničkom kanalu
const EntityKvaroviUredjaja = "kvarovi_uredjaja"

const kvarUredjajaUpsert = `INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, oznacio_id,
		zatvorio, zatvorio_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET letva = excluded.letva, od = excluded.od, do_ = excluded.do_,
		razlog = excluded.razlog, oznacio = excluded.oznacio, oznacio_id = excluded.oznacio_id,
		zatvorio = excluded.zatvorio, zatvorio_id = excluded.zatvorio_id, updated_at = excluded.updated_at`

func kvarUredjajaArgs(k *models.KvarUredjaja) []any {
	var do any
	if k.Do != nil {
		do = k.Do.UTC()
	}
	return []any{k.ID, k.Letva, k.Od.UTC(), do, k.Razlog, k.Oznacio, k.OznacioID,
		k.Zatvorio, k.ZatvorioID, k.CreatedAt.UTC(), k.UpdatedAt.UTC()}
}

// KvarUredjajaRepository upisuje i čita ručne oznake kvara mjernog uređaja
type KvarUredjajaRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

// NewKvarUredjajaRepository vraća repozitorij oznaka kvara nad bazom i knjigom
func NewKvarUredjajaRepository(db *sql.DB, rec *ledger.Recorder) *KvarUredjajaRepository {
	return &KvarUredjajaRepository{db: db, rec: rec}
}

// Oznaci upisuje novu oznaku kvara s verzijom u knjizi. Oznaka s krajem
// (Do) nastaje zatvorena, za kvar koji je već prošao. Letva čiji je uređaj
// već označen kao pokvaren ne dobiva drugu otvorenu oznaku.
func (r *KvarUredjajaRepository) Oznaci(ctx context.Context, k *models.KvarUredjaja, sada time.Time) error {
	if err := k.Provjeri(sada); err != nil {
		return err
	}
	if k.ID == "" {
		k.ID = uuid.Must(uuid.NewV7()).String()
	}
	k.CreatedAt, k.UpdatedAt = sada.UTC(), sada.UTC()
	return r.uTransakciji(ctx, func(tx *sql.Tx) error {
		if err := smijeOtvoriti(ctx, tx, k); err != nil {
			return err
		}
		return r.upisi(ctx, tx, k)
	})
}

// smijeOtvoriti javlja ErrKvarVecOznacen kad bi oznaka k bila druga
// otvorena oznaka letve. Zatvorena oznaka uvijek smije.
func smijeOtvoriti(ctx context.Context, tx *sql.Tx, k *models.KvarUredjaja) error {
	if !k.Aktivan() {
		return nil
	}
	var vec int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM kvarovi_uredjaja WHERE letva = ? AND do_ IS NULL`, k.Letva).Scan(&vec); err != nil {
		return fmt.Errorf("oznaka kvara: %w", err)
	}
	if vec > 0 {
		return models.ErrKvarVecOznacen
	}
	return nil
}

// Zatvori upisuje da je uređaj opet proradio u trenutku kad. Kraj dobivaju
// oznaka i sve druge otvorene oznake iste letve, svaka kao nova verzija, u
// jednoj transakciji: dvije otvorene oznake iste letve nastanu kad je dva
// računala označe dok nisu povezana. Zatvorena oznaka ostaje zatvorena.
// Vraća koliko je oznaka zatvoreno; 0 kad oznake nema ili je već zatvorena.
func (r *KvarUredjajaRepository) Zatvori(ctx context.Context, id, tko, tkoID string, kad time.Time) (int, error) {
	k, err := r.Kvar(ctx, id)
	if err != nil || k == nil || !k.Aktivan() {
		return 0, err
	}
	if kad.Before(k.Od) {
		return 0, models.ErrKrajKvara
	}
	var n int
	err = r.uTransakciji(ctx, func(tx *sql.Tx) (e error) {
		n, e = r.zatvoriOtvorene(ctx, tx, k.Letva, tko, tkoID, kad)
		return e
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// zatvoriOtvorene daje kraj kad svim otvorenim oznakama letve i vraća
// koliko ih je; oznaka s drugog računala koja je počela poslije toga
// završava na svom početku.
func (r *KvarUredjajaRepository) zatvoriOtvorene(ctx context.Context, tx *sql.Tx, letva, tko, tkoID string, kad time.Time) (int, error) {
	otvorene, err := oznakeIz(ctx, tx, ` WHERE letva = ? AND do_ IS NULL`, letva)
	if err != nil {
		return 0, err
	}
	for i := range otvorene {
		o := &otvorene[i]
		kraj := kad
		if kraj.Before(o.Od) {
			kraj = o.Od
		}
		o.Do = &kraj
		o.Zatvorio, o.ZatvorioID, o.UpdatedAt = tko, tkoID, kad.UTC()
		if err := r.upisi(ctx, tx, o); err != nil {
			return 0, err
		}
	}
	return len(otvorene), nil
}

// uTransakciji radi posao u jednoj transakciji i potvrđuje je; greška
// posla vraća sve.
func (r *KvarUredjajaRepository) uTransakciji(ctx context.Context, posao func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	if err := posao(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upisi sprema oznaku na površinu i verziju u knjigu.
func (r *KvarUredjajaRepository) upisi(ctx context.Context, tx *sql.Tx, k *models.KvarUredjaja) error {
	if _, err := tx.ExecContext(ctx, kvarUredjajaUpsert, kvarUredjajaArgs(k)...); err != nil {
		return fmt.Errorf("oznaka kvara: %w", err)
	}
	_, err := r.rec.Record(ctx, tx, EntityKvaroviUredjaja, k.ID, k)
	return err
}

// Obrisi miče pogrešnu oznaku i ostavlja spomenik u knjizi. Uz otvorenu
// oznaku miču se i sve druge otvorene oznake iste letve, u istoj
// transakciji: uređaj nije bio u kvaru. Vraća koliko je oznaka obrisano;
// oznaka koje nema ne radi ništa.
func (r *KvarUredjajaRepository) Obrisi(ctx context.Context, id string) (int, error) {
	k, err := r.Kvar(ctx, id)
	if err != nil || k == nil {
		return 0, err
	}
	pogresne := []models.KvarUredjaja{*k}
	err = r.uTransakciji(ctx, func(tx *sql.Tx) error {
		if k.Aktivan() {
			if pogresne, err = oznakeIz(ctx, tx, ` WHERE letva = ? AND do_ IS NULL`, k.Letva); err != nil {
				return err
			}
		}
		return r.obrisiSve(ctx, tx, pogresne)
	})
	if err != nil {
		return 0, err
	}
	return len(pogresne), nil
}

// ObrisiSamo miče samo ovu oznaku, i kad je letva ima još otvorenih (gumb
// u popisu oznaka); spomenik ostaje u knjizi. Vraća obrisanu oznaku; oznaka
// koje nema ne radi ništa i vraća nil.
func (r *KvarUredjajaRepository) ObrisiSamo(ctx context.Context, id string) (*models.KvarUredjaja, error) {
	k, err := r.Kvar(ctx, id)
	if err != nil || k == nil {
		return nil, err
	}
	if err := r.uTransakciji(ctx, func(tx *sql.Tx) error { return r.obrisiSve(ctx, tx, []models.KvarUredjaja{*k}) }); err != nil {
		return nil, err
	}
	return k, nil
}

// obrisiSve miče oznake s površine i svakoj ostavlja spomenik u knjizi.
func (r *KvarUredjajaRepository) obrisiSve(ctx context.Context, tx *sql.Tx, oznake []models.KvarUredjaja) error {
	for i := range oznake {
		o := &oznake[i]
		if _, err := tx.ExecContext(ctx, `DELETE FROM kvarovi_uredjaja WHERE id = ?`, o.ID); err != nil {
			return fmt.Errorf("oznaka kvara: %w", err)
		}
		if _, err := r.rec.Archive(ctx, tx, EntityKvaroviUredjaja, o.ID, o); err != nil {
			return err
		}
	}
	return nil
}

const kvarUredjajaStupci = `SELECT id, letva, od, do_, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id,
	created_at, updated_at FROM kvarovi_uredjaja`

func skenirajKvarUredjaja(s interface{ Scan(...any) error }) (models.KvarUredjaja, error) {
	var k models.KvarUredjaja
	var do sql.NullTime
	err := s.Scan(&k.ID, &k.Letva, &k.Od, &do, &k.Razlog, &k.Oznacio, &k.OznacioID, &k.Zatvorio, &k.ZatvorioID,
		&k.CreatedAt, &k.UpdatedAt)
	if do.Valid {
		k.Do = &do.Time
	}
	return k, err
}

// Kvar čita jednu oznaku; nil kad je nema
func (r *KvarUredjajaRepository) Kvar(ctx context.Context, id string) (*models.KvarUredjaja, error) {
	k, err := skenirajKvarUredjaja(r.db.QueryRowContext(ctx, kvarUredjajaStupci+` WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("oznaka kvara: %w", err)
	}
	return &k, nil
}

// ZaLetvu su oznake kvara letve, najnovija prva
func (r *KvarUredjajaRepository) ZaLetvu(ctx context.Context, letva string) ([]models.KvarUredjaja, error) {
	return oznakeIz(ctx, r.db, ` WHERE letva = ? ORDER BY od DESC`, letva)
}

// PoLetvama su sve oznake kvara po šifri letve, najnovija prva. Oznaka se
// rukom upisuje rijetko, pa ih je malo i čitaju se jednim upitom.
func (r *KvarUredjajaRepository) PoLetvama(ctx context.Context) (map[string][]models.KvarUredjaja, error) {
	sve, err := oznakeIz(ctx, r.db, ` ORDER BY od DESC`)
	if err != nil {
		return nil, err
	}
	out := map[string][]models.KvarUredjaja{}
	for _, k := range sve {
		out[k.Letva] = append(out[k.Letva], k)
	}
	return out, nil
}

// upitnik je baza ili transakcija.
type upitnik interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// oznakeIz su oznake kvara koje odgovaraju uvjetu upita.
func oznakeIz(ctx context.Context, q upitnik, uvjet string, args ...any) ([]models.KvarUredjaja, error) {
	rows, err := q.QueryContext(ctx, kvarUredjajaStupci+uvjet, args...)
	if err != nil {
		return nil, fmt.Errorf("oznake kvara: %w", err)
	}
	defer rows.Close()
	var out []models.KvarUredjaja
	for rows.Next() {
		k, err := skenirajKvarUredjaja(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// primijeniKvarUredjaja stavlja primljenu oznaku kvara na površinu
func primijeniKvarUredjaja(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var k models.KvarUredjaja
	if err := json.Unmarshal(v.Payload, &k); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, kvarUredjajaUpsert, kvarUredjajaArgs(&k)...)
	return err
}
