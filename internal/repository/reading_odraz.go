package repository

import (
	"context"
	"database/sql"
	"strconv"

	"gocop/internal/db"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Odraz (Odluke (15. 11. 2026.)) je otpao Odlukama (29. 11. 2026.), 1: novo
// očitanje objekta vodostaj piše samo na letve (reading_preko_objekta.go).
// Ovdje ostaje samo ono što drži odraze upisane od 15. do 29. 11. 2026. u
// skladu s objektom dok ih prijenos ne prebaci: na objektu je cijelo
// očitanje, a na letvi kopija vodostaja (SourceRef „objekt:…”), koja se
// ispravlja i briše samo s objektom.

// idOdraza je stalni identifikator odraza: isti za isto očitanje objekta i
// istu stranu, pa se odraz pri izmjeni prepiše, a ne udvostruči.
func idOdraza(ocitanjeObjekta string, strana int) uuid.UUID {
	return db.StableID("reading", "objekt|"+ocitanjeObjekta+"|"+strconv.Itoa(strana))
}

// odraziStaro drži odraze staroga očitanja objekta u skladu s objektom;
// očitanje bez odraza ga ni ne dobiva
func (r *ReadingRepository) odraziStaro(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	ima, err := imaOdraz(ctx, tx, rd.ID.String())
	if err != nil || !ima {
		return err
	}
	return r.odrazi(ctx, tx, rd)
}

// imaOdraz javlja ima li očitanje objekta bar jedan odraz na letvi
func imaOdraz(ctx context.Context, tx *sql.Tx, ocitanjeObjekta string) (bool, error) {
	for strana := 1; strana <= 2; strana++ {
		o, err := getReadingTx(ctx, tx, idOdraza(ocitanjeObjekta, strana).String())
		if err != nil || o != nil {
			return o != nil, err
		}
	}
	return false, nil
}

// odrazi mijenja ili briše odraze očitanja objekta na njegovim letvama, u
// transakciji izmjene samog očitanja
func (r *ReadingRepository) odrazi(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	if rd.StructureID == "" {
		return nil
	}
	var gore, dolje string
	err := tx.QueryRowContext(ctx, `SELECT station_id, station_down_id FROM structures WHERE id = ?`, rd.StructureID).Scan(&gore, &dolje)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	for i, s := range []struct {
		letva string
		cm    *int
	}{{gore, rd.LevelCm}, {dolje, rd.Level2Cm}} {
		if err := r.odraziStranu(ctx, tx, rd, idOdraza(rd.ID.String(), i+1), s.letva, s.cm); err != nil {
			return err
		}
	}
	return nil
}

// odraziStranu drži jedan odraz u skladu s očitanjem objekta: bez letve ili
// bez vrijednosti odraza nema, a odraz na letvi koja više nije letva objekta
// briše se i upisuje na novu.
func (r *ReadingRepository) odraziStranu(ctx context.Context, tx *sql.Tx, rd *models.Reading, id uuid.UUID, letva string, cm *int) error {
	if err := r.makniStariOdraz(ctx, tx, id, letva, cm); err != nil {
		return err
	}
	if letva == "" || cm == nil {
		return nil
	}
	o := vodostajNaLetvi(rd, id, letva, cm)
	o.SourceRef = models.IzvorOdrazaObjekta + rd.ID.String()
	return r.upisiNaLetvu(ctx, tx, &o)
}

// makniStariOdraz briše postojeći odraz kad ga više ne treba ili kad je na
// drugoj letvi
func (r *ReadingRepository) makniStariOdraz(ctx context.Context, tx *sql.Tx, id uuid.UUID, letva string, cm *int) error {
	postoji, err := getReadingTx(ctx, tx, id.String())
	if err != nil || postoji == nil {
		return err
	}
	if letva != "" && cm != nil && postoji.StationID == letva {
		return nil
	}
	return r.obrisiUTx(ctx, tx, postoji)
}

// obrisiOdraze briše odraze očitanja objekta koje se briše
func (r *ReadingRepository) obrisiOdraze(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	return r.obrisiVezana(ctx, tx, idOdraza(rd.ID.String(), 1), idOdraza(rd.ID.String(), 2))
}
