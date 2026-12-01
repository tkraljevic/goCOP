package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gocop/internal/models"
)

// ZadnjiLed vraća zadnje očitanje s ledenom pojavom od trenutka od, po
// šifri letve (stations.code); letva bez takvog očitanja nema ključa.
// Stranica Prognoze › Led tako uz zbroj hladnih dana pokazuje i što je na
// letvi opaženo.
func (r *ReadingRepository) ZadnjiLed(ctx context.Context, kodovi []string, od time.Time) (map[string]models.Reading, error) {
	out := map[string]models.Reading{}
	for _, kod := range kodovi {
		rd, err := scanReading(r.db.QueryRowContext(ctx, `SELECT `+readingColumns+` FROM readings
			WHERE led != '' AND measured_at >= ? AND station_id = (SELECT id FROM stations WHERE code = ?)
			ORDER BY measured_at DESC LIMIT 1`, od.UTC(), kod))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[kod] = rd
	}
	return out, nil
}
