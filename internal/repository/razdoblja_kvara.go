package repository

import (
	"context"
	"database/sql"
	"fmt"

	"gocop/internal/models"
)

// razdobljaKvara su razdoblja u kojima je operater označio da je mjerni
// uređaj letve u kvaru, po id-u postaje.
func razdobljaKvara(ctx context.Context, q upitnik, stationID string) (models.RazdobljaKvara, error) {
	rows, err := q.QueryContext(ctx, `SELECT k.od, k.do_ FROM kvarovi_uredjaja k JOIN stations s ON s.code = k.letva
		WHERE s.id = ? ORDER BY k.od`, stationID)
	var out models.RazdobljaKvara
	err = zaRedove(rows, err, func() error {
		var r models.RazdobljeKvara
		var do sql.NullTime
		err := rows.Scan(&r.Od, &do)
		r.Do = do.Time
		out = append(out, r)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("oznake kvara letve: %w", err)
	}
	return out, nil
}

// OznakeKvara su razdoblja u kojima je operater označio da je mjerni uređaj
// letve u kvaru: iz njih se ne izvodi ispravak po ručnom očitanju.
func (s *JavniSpremiste) OznakeKvara(ctx context.Context, stationID string) (models.RazdobljaKvara, error) {
	return razdobljaKvara(ctx, s.db, stationID)
}
