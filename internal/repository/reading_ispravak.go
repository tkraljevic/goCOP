package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gocop/internal/models"
)

// Stanje ispravka telemetrije po ručnom očitanju, za stranicu letve i popis.
// Računa se na svakom čvoru iz očitanja koja ima: ispravak je onaj kojim je
// ispravljeno zadnje preuzeto očitanje (level_cm − sirovo_cm).

// IspravciTelemetrije vraća, po postaji, ispravak zadnjeg preuzetog očitanja
// za letve s uključenim preuzimanjem; letve bez ispravka nisu u mapi.
func (r *ReadingRepository) IspravciTelemetrije(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id, (SELECT z.level_cm - COALESCE(z.sirovo_cm, z.level_cm) FROM readings z
			WHERE z.station_id = s.id AND z.source = ? AND z.level_cm IS NOT NULL
			ORDER BY z.measured_at DESC LIMIT 1)
		FROM stations s WHERE `+uvjetPreuzimanja, models.ReadingSourceImport)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var pomak sql.NullInt64
		if err := rows.Scan(&id, &pomak); err != nil {
			return nil, err
		}
		if pomak.Int64 != 0 {
			out[id] = int(pomak.Int64)
		}
	}
	return out, rows.Err()
}

// StanjeIspravka vraća stanje ispravka jedne letve: ispravak zadnjeg
// preuzetog očitanja i zadnje pouzdano ručno očitanje iz zadnjih deset dana uz
// vrijednost mjernog uređaja najbližu njemu (unutar sat i pol).
func (r *ReadingRepository) StanjeIspravka(ctx context.Context, stationID string, sada time.Time) (models.StanjeIspravka, error) {
	var s models.StanjeIspravka
	var pomak sql.NullInt64
	err := r.db.QueryRowContext(ctx, `SELECT level_cm - COALESCE(sirovo_cm, level_cm) FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL ORDER BY measured_at DESC LIMIT 1`,
		stationID, models.ReadingSourceImport).Scan(&pomak)
	if err != nil && err != sql.ErrNoRows {
		return s, err
	}
	s.PomakCm = int(pomak.Int64)
	pocetak, err := r.zadnjeRucno(ctx, stationID, sada, &s)
	if err == nil && s.PomakCm != 0 {
		s.IspadOd, s.IspadDo, err = r.ispadPoslije(ctx, stationID, pocetak)
	}
	return s, err
}

// zadnjeRucno upisuje u stanje zadnje pouzdano ručno očitanje (models.UvjetRucnogZaRacun)
// iz zadnjih deset dana i vrijednost uređaja uz njega. Vraća od kada se traži
// ispad: od tog ručnog ili od vrijednosti uređaja uz njega, kad je kasnija, a
// bez ručnog od početka deset dana.
func (r *ReadingRepository) zadnjeRucno(ctx context.Context, stationID string, sada time.Time, s *models.StanjeIspravka) (time.Time, error) {
	pocetak := sada.AddDate(0, 0, -10)
	err := r.db.QueryRowContext(ctx, `SELECT measured_at, level_cm FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at >= ? AND `+models.UvjetRucnogZaRacun("")+`
		ORDER BY measured_at DESC LIMIT 1`, stationID, models.ReadingSourceManual, pocetak.UTC()).Scan(&s.RucnoKad, &s.RucnoCm)
	if err == sql.ErrNoRows {
		return pocetak, nil
	}
	var uredjajKad time.Time
	if err == nil {
		s.SirovoCm, uredjajKad, s.ImaRucno, err = r.uredjajUz(ctx, stationID, s.RucnoKad)
	}
	// ispad se traži iza vrijednosti uređaja s kojom se ručno uspoređuje:
	// kad se uređaj javio tek iza ručnog, ručno je već postavilo ispravak
	if uredjajKad.After(s.RucnoKad) {
		return uredjajKad, err
	}
	return s.RucnoKad, err
}

// ispadPoslije je zadnji ispad mjernog uređaja kojem je kraj poslije trenutka
// od: razmak između dva preuzeta očitanja dulji od
// models.IspadUredjajaSati sati za koji ovo računalo ima dokaz da je izvor
// šutio. Broji se i ispad koji je počeo prije trenutka od. Nula kad ispada
// nema.
func (r *ReadingRepository) ispadPoslije(ctx context.Context, stationID string, od time.Time) (pocetak, kraj time.Time, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT measured_at FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at >= COALESCE((SELECT MAX(measured_at) FROM readings
			WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at <= ?), ?)
		ORDER BY measured_at`, stationID, models.ReadingSourceImport, stationID, models.ReadingSourceImport, od.UTC(), od.UTC())
	if err != nil {
		return pocetak, kraj, err
	}
	defer rows.Close()
	var vremena []time.Time
	for err == nil && rows.Next() {
		var t time.Time
		err = rows.Scan(&t)
		vremena = append(vremena, t)
	}
	vremena, err = procitano(vremena, rows, err)
	// preuzimanja se čuvaju tri tjedna, pa se čitaju sva
	preuzimanja, errP := preuzimanjaLetve(ctx, r.db, stationID, time.Time{})
	pocetak, kraj = zadnjiIspad(vremena, od, preuzimanja)
	return pocetak, kraj, errors.Join(err, errP)
}

// zadnjiIspad je zadnji razmak dulji od models.IspadUredjajaSati sati među
// vremenima (redom) koji završava poslije trenutka od, a za koji ovo računalo
// ima dokaz da je uređaj šutio (models.DokazanIspad).
func zadnjiIspad(vremena []time.Time, od time.Time, preuzimanja []models.Preuzimanje) (pocetak, kraj time.Time) {
	for i := 1; i < len(vremena); i++ {
		if vremena[i].After(od) && vremena[i].Sub(vremena[i-1]) > models.IspadUredjajaSati*time.Hour &&
			models.DokazanIspad(vremena[i-1], vremena[i], preuzimanja) {
			pocetak, kraj = vremena[i-1], vremena[i]
		}
	}
	return pocetak, kraj
}

// uredjajUz je vrijednost mjernog uređaja najbliža zadanom trenutku, unutar
// sat i pol, i kad ju je uređaj javio; ok je netočno kad takve nema.
func (r *ReadingRepository) uredjajUz(ctx context.Context, stationID string, kad time.Time) (int, time.Time, bool, error) {
	const blizu = 90 * time.Minute
	rows, err := r.db.QueryContext(ctx, `SELECT measured_at, COALESCE(sirovo_cm, level_cm) FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at BETWEEN ? AND ?`,
		stationID, models.ReadingSourceImport, kad.Add(-blizu).UTC(), kad.Add(blizu).UTC())
	if err != nil {
		return 0, time.Time{}, false, err
	}
	defer rows.Close()
	najblize, vrijednost, ima := blizu+1, 0, false
	var kada time.Time
	for rows.Next() {
		var t time.Time
		var cm int
		if err := rows.Scan(&t, &cm); err != nil {
			return 0, time.Time{}, false, err
		}
		if d := t.Sub(kad).Abs(); d < najblize {
			najblize, vrijednost, kada, ima = d, cm, t.UTC(), true
		}
	}
	return vrijednost, kada, ima, rows.Err()
}
