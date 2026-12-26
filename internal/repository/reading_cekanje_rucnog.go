package repository

import (
	"context"
	"database/sql"
	"errors"
	"log"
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
	_, c, err := r.cekanjeLetve(ctx, sifra, sada)
	return c, err
}

// CekanjeRucnogZaPrognozu je CekanjeRucnog s početkom niza ručnih koja se s
// uređajem ne slažu (NeSlazuSeOd). Treba ga samo račun prognoze. Kad se
// ranija ručna ne daju pročitati, letva i dalje čeka, a greška se zapiše:
// uređaj koji čeka ne smije zbog toga ući u račun.
func (r *ReadingRepository) CekanjeRucnogZaPrognozu(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error) {
	id, c, err := r.cekanjeLetve(ctx, sifra, sada)
	if err != nil || !c.CekaRazliku() {
		return c, err
	}
	prvo, err := r.neSlazuSeOd(ctx, id, c.Od)
	if err != nil {
		log.Printf("ranija ručna očitanja letve %s se ne daju pročitati: %v", sifra, err)
		return c, nil
	}
	c.NeSlazuSeOd = prvo
	return c, nil
}

// cekanjeLetve je čekanje letve po šifri i njezin id; prazno kad letve nema.
func (r *ReadingRepository) cekanjeLetve(ctx context.Context, sifra string, sada time.Time) (id string, c models.CekanjeRucnog, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, sifra).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", c, nil
	}
	if err != nil {
		return "", c, err
	}
	s, err := r.StanjeIspravka(ctx, id, sada)
	return id, s.Cekanje(), err
}

// najviseRucnihPrijeCekanja je koliko se ručnih očitanja najviše čita prije
// početka čekanja: deset dana čitanja svaki sat.
const najviseRucnihPrijeCekanja = 240

// neSlazuSeOd je prvo od uzastopnih ručnih očitanja prije trenutka od koja se
// s uređajem ne slažu, a završavaju neposredno prije njega; nula kad takvih
// nema. Razlika se mjeri prema ispravku koji je vrijedio poslije ručnog, pa
// ručno koje je razliku potvrdilo prekida niz. Prekida ga i ručno bez
// vrijednosti uređaja uz sebe. Ručno iz kvara koji je označio operater
// preskače se, kao i u stanju ispravka (rucnaZaStanje, razlikaOd): ono govori
// o kvaru, a ne o odstupanju uređaja, pa sati prije kvara ostaju u računu.
func (r *ReadingRepository) neSlazuSeOd(ctx context.Context, stationID string, od time.Time) (time.Time, error) {
	var prvo time.Time
	kvar, errKvara := razdobljaKvara(ctx, r.db, stationID)
	umjerenje, errUmjerenja := r.umjerenjeLetve(ctx, stationID)
	l := letvaStanja{id: stationID, umjerenje: umjerenje}
	rucna, err := r.rucnaPrije(ctx, l, od)
	if err = errors.Join(errKvara, errUmjerenja, err); err != nil {
		return prvo, err
	}
	for _, o := range rucna {
		s := models.StanjeIspravka{RucnoCm: o.cm, PomakCm: o.pomak}
		var uredjajKad time.Time
		if s.SirovoCm, uredjajKad, s.ImaRucno, err = r.uredjajUz(ctx, l, o.kad); err != nil {
			return prvo, err
		}
		if uKvaru(kvar, o.kad) || uKvaru(kvar, uredjajKad) {
			continue
		}
		if !s.NeSlazeSe() {
			return prvo, nil
		}
		prvo = o.kad
	}
	return prvo, nil
}

// rucnoSPomakom je ručno očitanje letve i ispravak prvog preuzetog očitanja
// poslije njega. Očitanje kojem je vodostaj promijenio čovjek se preskače,
// jer ne kaže koji je ispravak vrijedio (models.UvjetZamijenjenog).
type rucnoSPomakom struct {
	rucnoZaStanje
	pomak int
}

// rucnaPrije su pouzdana ručna očitanja letve prije trenutka od, najnovije
// prvo, svako s ispravkom koji je vrijedio poslije njega.
func (r *ReadingRepository) rucnaPrije(ctx context.Context, l letvaStanja, od time.Time) ([]rucnoSPomakom, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.measured_at, o.level_cm, z.level_cm, z.sirovo_cm
		FROM readings o LEFT JOIN readings z ON z.id = (SELECT p.id FROM readings p
			WHERE p.station_id = o.station_id AND p.source = ? AND p.level_cm IS NOT NULL AND p.measured_at > o.measured_at
				AND NOT `+models.UvjetZamijenjenog("p")+`
			ORDER BY p.measured_at LIMIT 1)
		WHERE o.station_id = ? AND o.source = ? AND o.level_cm IS NOT NULL AND `+models.UvjetRucnogZaRacun("o")+`
			AND o.measured_at < ?
		ORDER BY o.measured_at DESC LIMIT ?`,
		models.ReadingSourceImport, l.id, models.ReadingSourceManual, od.UTC(), najviseRucnihPrijeCekanja)
	var out []rucnoSPomakom
	err = zaRedove(rows, err, func() error {
		var o rucnoSPomakom
		var poslije models.Reading
		err := rows.Scan(&o.kad, &o.cm, &poslije.LevelCm, &poslije.SirovoCm)
		o.pomak = poslije.IspravakPoRucnom(l.umjerenje)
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
