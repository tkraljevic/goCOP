package repository

import (
	"context"
	"database/sql"

	"gocop/internal/models"
)

// Hoće li se vrsta voditi prazno i napunjeno mijenja se u katalogu, a promet
// može biti stariji od te izmjene ili doći s računala koje za nju još nije
// znalo. Zato se u stanju oblik retka uvijek čita prema tome kako se vrsta
// sada vodi. Inače bi dio zalihe ostao u obliku koji se više ne nudi: ne bi
// se dao izdati, a inventura bi ga brojala još jednom.

// oblikPrometaSQL je oblik u kojem se broji redak prometa p, po njegovoj
// vrsti v; isto pravilo kao models.VrstaSredstva.VodiKao. Redak vrste koje
// nema u katalogu ostaje kakav je zapisan.
const oblikPrometaSQL = `CASE WHEN v.id IS NULL THEN p.oblik
	WHEN v.oblici IN ('', '[]', 'null') THEN '` + models.OblikOsnovni + `'
	WHEN p.oblik = '` + models.OblikOsnovni + `' THEN '` + models.OblikPrazno + `'
	ELSE p.oblik END`

// prevediUPrazno upisuje „prazno“ u promet vrste koji nema oblika: vrsta se
// od sada vodi prazno i napunjeno, a dotad se vodila zajedno. Zaključene
// inventure ostaju kakve jesu, mijenjaju se samo redci prometa.
func (r *MtsRepository) prevediUPrazno(ctx context.Context, tx *sql.Tx, vrstaID string) error {
	redci, err := prometBezOblika(ctx, tx, vrstaID)
	if err != nil {
		return err
	}
	for i := range redci {
		redci[i].Oblik = models.OblikPrazno
	}
	return r.upisiPromet(ctx, tx, redci)
}

// prometBezOblika čita retke prometa vrste zapisane bez oblika
func prometBezOblika(ctx context.Context, tx *sql.Tx, vrstaID string) ([]models.Promet, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+prometColumns+prometFrom+` WHERE p.vrsta_id = ? AND p.oblik = ? ORDER BY p.created_at, p.id`,
		vrstaID, models.OblikOsnovni)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Promet
	for rows.Next() {
		p, err := scanPromet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
