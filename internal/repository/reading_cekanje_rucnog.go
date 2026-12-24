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
	c := s.Cekanje()
	if err == nil && c.CekaRazliku() {
		c.NeSlazuSeOd, err = r.neSlazuSeOd(ctx, id, c.Od)
	}
	return c, err
}

// najviseRucnihPrijeCekanja je koliko se ručnih očitanja najviše čita prije
// početka čekanja: deset dana čitanja svaki sat.
const najviseRucnihPrijeCekanja = 240

// neSlazuSeOd je prvo od uzastopnih ručnih očitanja prije trenutka od koja se
// s uređajem ne slažu, a završavaju neposredno prije njega; nula kad takvih
// nema. Razlika se mjeri prema ispravku koji je vrijedio poslije ručnog, pa
// ručno koje je razliku potvrdilo prekida niz. Prekida ga i ručno bez
// vrijednosti uređaja uz sebe.
func (r *ReadingRepository) neSlazuSeOd(ctx context.Context, stationID string, od time.Time) (time.Time, error) {
	var prvo time.Time
	rucna, err := r.rucnaPrije(ctx, stationID, od)
	for _, o := range rucna {
		s := models.StanjeIspravka{RucnoCm: o.cm, PomakCm: o.pomak}
		if s.SirovoCm, _, s.ImaRucno, err = r.uredjajUz(ctx, stationID, o.kad); err != nil || !s.NeSlazeSe() {
			return prvo, err
		}
		prvo = o.kad
	}
	return prvo, err
}

// rucnoSPomakom je ručno očitanje letve i ispravak prvog preuzetog očitanja
// poslije njega.
type rucnoSPomakom struct {
	rucnoZaStanje
	pomak int
}

// rucnaPrije su pouzdana ručna očitanja letve prije trenutka od, najnovije
// prvo, svako s ispravkom koji je vrijedio poslije njega.
func (r *ReadingRepository) rucnaPrije(ctx context.Context, stationID string, od time.Time) ([]rucnoSPomakom, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.measured_at, o.level_cm, COALESCE((SELECT z.level_cm - COALESCE(z.sirovo_cm, z.level_cm) FROM readings z
			WHERE z.station_id = o.station_id AND z.source = ? AND z.level_cm IS NOT NULL AND z.measured_at > o.measured_at
			ORDER BY z.measured_at LIMIT 1), 0)
		FROM readings o WHERE o.station_id = ? AND o.source = ? AND o.level_cm IS NOT NULL AND `+models.UvjetRucnogZaRacun("o")+`
			AND o.measured_at < ?
		ORDER BY o.measured_at DESC LIMIT ?`,
		models.ReadingSourceImport, stationID, models.ReadingSourceManual, od.UTC(), najviseRucnihPrijeCekanja)
	var out []rucnoSPomakom
	err = zaRedove(rows, err, func() error {
		var o rucnoSPomakom
		err := rows.Scan(&o.kad, &o.cm, &o.pomak)
		out = append(out, o)
		return err
	})
	return out, err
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
