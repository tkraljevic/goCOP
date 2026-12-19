package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gocop/internal/models"
)

// Čekanje ručnog očitanja (models.CekanjeRucnog, Odluke (19. 12. 2026.)):
// poslije dokazanog ispada mjernog uređaja, uz novu razliku koja čeka drugo
// ručno očitanje i uz razliku veću od models.NajveciIspravak vrijednosti
// uređaja ne ulaze ni u prognozu ni u arhivu dok ne stigne ručno očitanje.
// Stanje se računa iz stanja ispravka (StanjeIspravka), pa stranica letve
// pokazuje čekanje točno onoliko dugo koliko traje izdvajanje.

// CekanjeRucnog vraća čekaju li vrijednosti mjernog uređaja letve ručno
// očitanje i od kada; nula kad ne čekaju ili letve nema.
func (r *ReadingRepository) CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, sifra).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.CekanjeRucnog{}, nil
	}
	if err != nil {
		return models.CekanjeRucnog{}, err
	}
	s, err := r.StanjeIspravka(ctx, id, sada)
	return s.Cekanje(), err
}

// CekanjaRucnog su letve s uključenim preuzimanjem kojima vrijednosti
// uređaja čekaju ručno očitanje, po šifri (CekanjeRucnog). Čitaju se jednom
// za sve letve.
func (r *ReadingRepository) CekanjaRucnog(ctx context.Context, sada time.Time) (map[string]models.CekanjeRucnog, error) {
	return r.cekanjaPo(ctx, sada, func(l letvaCekanja) string { return l.sifra })
}

// CekanjaRucnogPoPostaji su ista čekanja po id-u postaje, za popis
// Očitanja.
func (r *ReadingRepository) CekanjaRucnogPoPostaji(ctx context.Context, sada time.Time) (map[string]models.CekanjeRucnog, error) {
	return r.cekanjaPo(ctx, sada, func(l letvaCekanja) string { return l.id })
}

// letvaCekanja je letva s uključenim preuzimanjem.
type letvaCekanja struct{ id, sifra string }

// cekanjaPo su čekanja letvi s uključenim preuzimanjem po ključu letve.
// Letva kojoj se stanje ne da pročitati ne zaustavlja ostale: vraća se
// čekanje ostalih, uz models.GreskeCekanja.
func (r *ReadingRepository) cekanjaPo(ctx context.Context, sada time.Time, kljuc func(letvaCekanja) string) (map[string]models.CekanjeRucnog, error) {
	var letve []letvaCekanja
	rows, err := r.db.QueryContext(ctx, `SELECT s.id, s.code FROM stations s WHERE `+uvjetPreuzimanja)
	err = zaRedove(rows, err, func() error {
		var l letvaCekanja
		err := rows.Scan(&l.id, &l.sifra)
		letve = append(letve, l)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := map[string]models.CekanjeRucnog{}
	lose := models.GreskeCekanja{}
	for _, l := range letve {
		s, err := r.StanjeIspravka(ctx, l.id, sada)
		if err != nil {
			lose[kljuc(l)] = err
		} else if c := s.Cekanje(); c.Ceka() {
			out[kljuc(l)] = c
		}
	}
	if len(lose) > 0 {
		return out, lose
	}
	return out, nil
}
