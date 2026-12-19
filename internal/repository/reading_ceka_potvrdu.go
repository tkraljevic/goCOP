package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Čekanje potvrde ručnim očitanjem (Odluke (19. 12. 2026.)): poslije
// dokazanog ispada mjernog uređaja ispravak od prije ispada vrijedi dok ne
// stigne ručno očitanje, uz oznaku „čeka potvrdu”
// (models.StanjeIspravka.CekaRucnoNakonIspada). Vrijednosti uređaja od
// kraja ispada do tog ručnog ne ulaze ni u prognozu ni u arhivu. Bez dokaza
// ispada ništa ne čeka, pa sve ostaje kao prije.

// CekaPotvrdu je prvo očitanje mjernog uređaja letve poslije ispada, dok
// ispravak od prije ispada čeka potvrdu ručnim očitanjem; nula kad ne čeka
// ili letve nema.
func (r *ReadingRepository) CekaPotvrdu(ctx context.Context, sifra string, sada time.Time) (time.Time, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, sifra).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return r.cekaPotvrdu(ctx, id, sada)
}

// cekaPotvrdu je CekaPotvrdu za letvu zadanu ID-om.
func (r *ReadingRepository) cekaPotvrdu(ctx context.Context, id string, sada time.Time) (time.Time, error) {
	s, err := r.StanjeIspravka(ctx, id, sada)
	if err != nil || !s.CekaRucnoNakonIspada() {
		return time.Time{}, err
	}
	return s.IspadDo, nil
}

// CekanjaPotvrde su letve s uključenim preuzimanjem kojima ispravak čeka
// potvrdu ručnim očitanjem, po šifri, s prvim očitanjem uređaja poslije
// ispada (CekaPotvrdu).
func (r *ReadingRepository) CekanjaPotvrde(ctx context.Context, sada time.Time) (map[string]time.Time, error) {
	type letva struct{ id, sifra string }
	var letve []letva
	rows, err := r.db.QueryContext(ctx, `SELECT s.id, s.code FROM stations s WHERE `+uvjetPreuzimanja)
	err = zaRedove(rows, err, func() error {
		var l letva
		err := rows.Scan(&l.id, &l.sifra)
		letve = append(letve, l)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, l := range letve {
		od, err := r.cekaPotvrdu(ctx, l.id, sada)
		if err != nil {
			return nil, err
		}
		if !od.IsZero() {
			out[l.sifra] = od
		}
	}
	return out, nil
}
