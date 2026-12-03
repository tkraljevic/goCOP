package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntityCuvaniDani su dani čija izdanja prognoze ostaju sva i nakon 90 dana
// (models.CuvaniDan), u zajedničkom kanalu
const EntityCuvaniDani = "cuvani_dani"

const cuvaniDanUpsert = `INSERT INTO cuvani_dani (dan, razlog, oznacio, oznacio_id, oznaceno) VALUES (?, ?, ?, ?, ?)
	ON CONFLICT(dan) DO UPDATE SET razlog = excluded.razlog, oznacio = excluded.oznacio,
		oznacio_id = excluded.oznacio_id, oznaceno = excluded.oznaceno`

func cuvaniDanArgs(d *models.CuvaniDan) []any {
	return []any{d.Dan, d.Razlog, d.Oznacio, d.OznacioID, d.Oznaceno.UTC()}
}

// CuvaniDaniRepository upisuje i čita dane označene rukom
type CuvaniDaniRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

// NewCuvaniDaniRepository vraća repozitorij čuvanih dana nad bazom i knjigom
func NewCuvaniDaniRepository(db *sql.DB, rec *ledger.Recorder) *CuvaniDaniRepository {
	return &CuvaniDaniRepository{db: db, rec: rec}
}

// Oznaci upisuje dan s verzijom u knjizi; ponovna oznaka istog dana
// mijenja razlog i tko je označio
func (r *CuvaniDaniRepository) Oznaci(ctx context.Context, d *models.CuvaniDan) error {
	if err := d.Provjeri(); err != nil {
		return err
	}
	if d.Oznaceno.IsZero() {
		d.Oznaceno = time.Now().UTC()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	if _, err := tx.ExecContext(ctx, cuvaniDanUpsert, cuvaniDanArgs(d)...); err != nil {
		return fmt.Errorf("oznaka dana: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityCuvaniDani, d.Dan, d); err != nil {
		return err
	}
	return tx.Commit()
}

// Makni miče oznaku dana i ostavlja spomenik u knjizi; dan bez oznake ne
// radi ništa
func (r *CuvaniDaniRepository) Makni(ctx context.Context, dan string) error {
	d, err := r.Dan(ctx, dan)
	if err != nil || d == nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	if _, err := tx.ExecContext(ctx, `DELETE FROM cuvani_dani WHERE dan = ?`, dan); err != nil {
		return fmt.Errorf("oznaka dana: %w", err)
	}
	if _, err := r.rec.Archive(ctx, tx, EntityCuvaniDani, dan, d); err != nil {
		return err
	}
	return tx.Commit()
}

const cuvaniDanStupci = `SELECT dan, razlog, oznacio, oznacio_id, oznaceno FROM cuvani_dani`

func skenirajCuvaniDan(s interface{ Scan(...any) error }) (models.CuvaniDan, error) {
	var d models.CuvaniDan
	err := s.Scan(&d.Dan, &d.Razlog, &d.Oznacio, &d.OznacioID, &d.Oznaceno)
	return d, err
}

// Dan čita oznaku jednog dana; nil kad dan nije označen
func (r *CuvaniDaniRepository) Dan(ctx context.Context, dan string) (*models.CuvaniDan, error) {
	d, err := skenirajCuvaniDan(r.db.QueryRowContext(ctx, cuvaniDanStupci+` WHERE dan = ?`, dan))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("oznaka dana: %w", err)
	}
	return &d, nil
}

// Popis su svi označeni dani, najnoviji dan prvi
func (r *CuvaniDaniRepository) Popis(ctx context.Context) ([]models.CuvaniDan, error) {
	rows, err := r.db.QueryContext(ctx, cuvaniDanStupci+` ORDER BY dan DESC`)
	if err != nil {
		return nil, fmt.Errorf("označeni dani: %w", err)
	}
	defer rows.Close()
	var out []models.CuvaniDan
	for rows.Next() {
		d, err := skenirajCuvaniDan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
