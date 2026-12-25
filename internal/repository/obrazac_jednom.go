package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Zapisi iz obrasca s jednokratnom oznakom (models.ZapisIzObrasca). Postoji li
// zapis već gleda se u istoj transakciji u kojoj se upisuje, pa ni dva
// istodobna slanja istog obrasca ne upišu dva.

// ErrObrazacUpisan: zapis iz istog obrasca već postoji, ništa nije upisano
var ErrObrazacUpisan = errors.New("ovaj obrazac je već upisan")

// SavePrometJednom upisuje retke jednog poteza, osim kad potez s istom vezom
// već postoji
func (r *MtsRepository) SavePrometJednom(ctx context.Context, veza string, redci []models.Promet) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mts_promet WHERE veza_id = ?)`, veza).Scan(&ima); err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateJednom upisuje novo očitanje kojem je oznaku dao obrazac, osim kad
// takvo već postoji. Očitanje koje je u međuvremenu obrisano ne oživljava:
// ponovno upisano dobije novu oznaku.
func (r *ReadingRepository) CreateJednom(ctx context.Context, rd *models.Reading) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	postojece, err := getReadingTx(ctx, tx, rd.ID.String())
	if err != nil {
		return err
	}
	if postojece != nil {
		return ErrObrazacUpisan
	}
	obrisano, err := zapisObrisan(ctx, tx, EntityReadings, rd.ID.String())
	if err != nil {
		return err
	}
	if obrisano {
		rd.ID = uuid.Must(uuid.NewV7())
	}
	now := time.Now().UTC()
	rd.CreatedAt, rd.UpdatedAt = now, now
	if err := r.upisiNovo(ctx, tx, rd); err != nil {
		return err
	}
	return tx.Commit()
}

// Obrisana javlja je li nacrt s tom oznakom postojao, pa je obrisan
func (r *PrijavaRepository) Obrisana(ctx context.Context, id string) (bool, error) {
	v, err := r.rec.Latest(ctx, EntityPrijave, id)
	if errors.Is(err, ledger.ErrNoVersion) {
		return false, nil
	}
	return err == nil && v.Archived, err
}
