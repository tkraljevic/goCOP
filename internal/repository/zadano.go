package repository

import (
	"context"
	"database/sql"
	"fmt"

	"gocop/internal/ledger"
)

// zadaniZapis je jedan zapis iz popisa koji nosi program: oznaka, sadržaj
// za knjigu i argumenti upisa u tablicu
type zadaniZapis struct {
	id      string
	sadrzaj any
	args    []any
}

// praznaTablica javlja da tablica nema nijedan redak
func praznaTablica(ctx context.Context, db *sql.DB, tablica string) (bool, error) {
	var ima bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+tablica+`)`).Scan(&ima)
	return !ima, err
}

// upisiZadano upisuje popis koji nosi program u knjigu i u tablicu, sve u
// jednoj transakciji: prekinut upis ne ostavi pola popisa, nego ga sljedeće
// pokretanje upiše cijelog. U knjizi zadano gubi od svake izmjene i svakog
// brisanja s drugih računala (Recorder.RecordZadano). Zapis koji knjiga već
// ima preskače se, pa se obrisano ne vraća ni kad je tablica ostala prazna.
func upisiZadano(ctx context.Context, db *sql.DB, rec *ledger.Recorder, entitet, upsert string, zapisi []zadaniZapis) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, z := range zapisi {
		upisan, err := rec.RecordZadano(ctx, tx, entitet, z.id, z.sadrzaj)
		if err != nil {
			return err
		}
		if !upisan {
			continue
		}
		if _, err := tx.ExecContext(ctx, upsert, z.args...); err != nil {
			return fmt.Errorf("upis zadanog zapisa %s/%s: %w", entitet, z.id, err)
		}
	}
	return tx.Commit()
}
