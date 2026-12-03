package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// zapisaPoBrisanju je koliko se zapisa briše jednom naredbom.
const zapisaPoBrisanju = 500

// ObrisiVerzijeZapisa briše sve verzije zadanih zapisa jednog entiteta. Kao
// Prorijedi, ne briše najveću verziju svakog autora u svakom kanalu ni
// najveću verziju granice (najveceUGranici), pa granica razmjene ostaje i
// druga računala obrisano ne šalju natrag. Takva verzija ostaje u knjizi i
// kad je zapis s površine obrisan; da se ne vrati obnovom površine, brine
// pozivatelj (ograda u KeepVersion).
//
// Verzije koje ostaju sastave se jednom, prije brisanja: nova verzija koja
// u međuvremenu stigne veća je od njih, pa granicu drži sama.
func (r *Recorder) ObrisiVerzijeZapisa(ctx context.Context, entity string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("brisanje verzija (%s): %w", entity, err)
	}
	defer conn.Close() //nolint:errcheck // veza se vraća u bazen
	if err := sastaviCuvane(ctx, conn); err != nil {
		return 0, fmt.Errorf("brisanje verzija (%s), verzije koje ostaju: %w", entity, err)
	}
	defer conn.ExecContext(context.Background(), `DROP TABLE IF EXISTS temp.cuvane_verzije`) //nolint:errcheck // privremena tablica nestaje i sa zatvaranjem veze
	var ukupno int64
	for pocetak := 0; pocetak < len(ids); pocetak += zapisaPoBrisanju {
		dio := ids[pocetak:min(pocetak+zapisaPoBrisanju, len(ids))]
		n, err := obrisiDio(ctx, conn, entity, dio)
		ukupno += n
		if err != nil {
			return ukupno, fmt.Errorf("brisanje verzija (%s): %w", entity, err)
		}
	}
	return ukupno, nil
}

// sastaviCuvane upiše u privremenu tablicu veze verzije koje se ne brišu:
// najveću verziju svakog autora u svakom kanalu i najveću verziju granice.
func sastaviCuvane(ctx context.Context, conn *sql.Conn) error {
	granica, args := najveceUGranici()
	for _, upit := range []struct {
		sql  string
		args []any
	}{
		{`CREATE TEMP TABLE IF NOT EXISTS cuvane_verzije (version_id TEXT PRIMARY KEY)`, nil},
		{`DELETE FROM temp.cuvane_verzije`, nil},
		{`INSERT OR IGNORE INTO temp.cuvane_verzije
			SELECT MAX(version_id) FROM record_versions GROUP BY node_id, channel`, nil},
		{`INSERT OR IGNORE INTO temp.cuvane_verzije SELECT * FROM ` + granica, args},
	} {
		if _, err := conn.ExecContext(ctx, upit.sql, upit.args...); err != nil {
			return err
		}
	}
	return nil
}

// obrisiDio briše verzije jednog dijela zapisa, osim onih koje ostaju.
func obrisiDio(ctx context.Context, conn *sql.Conn, entity string, ids []string) (int64, error) {
	args := make([]any, 0, len(ids)+1)
	args = append(args, entity)
	for _, id := range ids {
		args = append(args, id)
	}
	res, err := conn.ExecContext(ctx, `DELETE FROM record_versions
		WHERE entity = ? AND entity_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)
		  AND version_id NOT IN (SELECT version_id FROM temp.cuvane_verzije)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
