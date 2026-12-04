package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// DanPosla je dan (2006-01-02) zadnjeg završenog dnevnog posla ovog
// računala; prazan kad posao još nije završio nijednom.
func DanPosla(ctx context.Context, baza *sql.DB, posao string) (string, error) {
	var dan string
	err := baza.QueryRowContext(ctx, `SELECT dan FROM dan_posla WHERE posao = ?`, posao).Scan(&dan)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return dan, err
}

// UpisiDanPosla zapamti dan zadnjeg završenog dnevnog posla i kad je
// završio.
func UpisiDanPosla(ctx context.Context, baza *sql.DB, posao, dan string, kad time.Time) error {
	_, err := baza.ExecContext(ctx, `INSERT INTO dan_posla (posao, dan, kad) VALUES (?, ?, ?)
		ON CONFLICT(posao) DO UPDATE SET dan = excluded.dan, kad = excluded.kad`, posao, dan, kad.UTC())
	return err
}
