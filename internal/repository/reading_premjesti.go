package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// PremjestiNaLetvu prebacuje sva očitanja s jedne letve na drugu, kad se
// pokaže da su to dva zapisa iste letve. Očitanja zadrže identitet, pa ih
// uvoz iz evidencije poslije prepozna, a svako dobije novu verziju u knjizi.
// Ništa se ne premješta ako bi neko očitanje promijenilo kanal (čvor koji
// prati samo stari kanal zadržao bi ga na staroj letvi) ili ako je odraz
// očitanja objekta (njega drži objekt, pa bi se vratio na staru letvu).
func (r *ReadingRepository) PremjestiNaLetvu(ctx context.Context, iz, u string) (int, error) {
	if iz == "" || u == "" || iz == u {
		return 0, fmt.Errorf("premještanje očitanja traži dvije različite letve")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ids, err := idOcitanjaLetve(ctx, tx, iz)
	if err != nil {
		return 0, err
	}
	sada := time.Now().UTC()
	for _, id := range ids {
		rd, err := getReadingTx(ctx, tx, id)
		if err != nil {
			return 0, err
		}
		if rd.JeOdrazObjekta() {
			return 0, fmt.Errorf("očitanje %s je odraz očitanja objekta: najprije promijeni letvu objekta", id)
		}
		stari := readingChannel(ctx, tx, rd)
		rd.StationID = u
		if novi := readingChannel(ctx, tx, rd); novi != stari {
			return 0, fmt.Errorf("očitanje %s prešlo bi iz kanala %q u %q", id, stari, novi)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE readings SET station_id = ?, updated_at = ? WHERE id = ?`, u, sada, id); err != nil {
			return 0, err
		}
		if _, err := r.zabiljeziUTx(ctx, tx, id); err != nil {
			return 0, err
		}
	}
	return len(ids), tx.Commit()
}

// idOcitanjaLetve vraća identifikatore svih očitanja letve
func idOcitanjaLetve(ctx context.Context, tx *sql.Tx, letva string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM readings WHERE station_id = ? ORDER BY measured_at, id`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
