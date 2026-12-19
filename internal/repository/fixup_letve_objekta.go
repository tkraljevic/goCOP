package repository

import (
	"context"
	"database/sql"
	"strings"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// prijepisLetavaObjekta je jednokratni prijepis za 0.0.92 (Odluke
// (19. 12. 2026.)). Očitanje letve upisano preko očitanja objekta prije
// 0.0.92 nije dobilo vrstu bilješke, kvalitetu ni napomenu objekta, pa je
// procjena ili sumnjiv vodostaj s objekta na letvi ulazio u račun kao
// izmjeren. Prijepis ih upisuje istim putem kao izmjena objekta
// (upisiNaLetvu), s verzijom u knjizi, i samo za očitanja objekta s
// nepouzdanom vrstom ili kvalitetom. Dira samo očitanja objekta čija je
// zadnja verzija nastala na ovom računalu: ostala računala prijepis dobiju
// razmjenom, pa svaka letva dobije jednu verziju. Očitanje objekta koje je
// zadnje mijenjalo računalo koje više ne radi zato ostaje kakvo jest, dok ga
// netko ne izmijeni.
var prijepisLetavaObjekta = fixup{name: "letve-objekta-vrsta-kvaliteta", run: prepisiLetveObjekata}

// prepisiLetveObjekata vraća koliko je očitanja letava prepisano
func prepisiLetveObjekata(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder) (int, error) {
	ids, err := ocitanjaObjekataZaPrijepis(ctx, tx, rec.Cvor())
	if err != nil {
		return 0, err
	}
	r := &ReadingRepository{rec: rec}
	prepisano := 0
	for _, id := range ids {
		n, err := r.prepisiLetveObjekta(ctx, tx, id)
		prepisano += n
		if err != nil {
			return prepisano, err
		}
	}
	return prepisano, nil
}

// ocitanjaObjekataZaPrijepis su očitanja objekta s vrstom bilješke ili
// kvalitetom izvan popisa pouzdanih kojima je zadnja verzija s računala cvor
func ocitanjaObjekataZaPrijepis(ctx context.Context, tx *sql.Tx, cvor string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id FROM readings r
		WHERE COALESCE(r.structure_id, '') <> ''
			AND (r.vrsta_biljeske NOT IN (`+popisSQL(models.PouzdaneVrsteRucnog)+`)
				OR r.quality NOT IN (`+popisSQL(models.PouzdaneKvalitete)+`))
			AND (SELECT v.node_id FROM record_versions v WHERE v.entity = ? AND v.entity_id = r.id
				ORDER BY v.version_id DESC LIMIT 1) = ?
		ORDER BY r.id`, EntityReadings, cvor)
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

// popisSQL je popis stalnih vrijednosti za IN (…)
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}

// prepisiLetveObjekta upisuje očitanjima letava upisanima preko očitanja
// objekta id vrstu, kvalitetu i napomenu kakve bi dobila izmjenom objekta;
// vraća koliko ih se promijenilo
func (r *ReadingRepository) prepisiLetveObjekta(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	objekt, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, strana := range []int{prvaStrana, drugaStrana} {
		prepisano, err := r.prepisiLetvu(ctx, tx, objekt, strana)
		if err != nil {
			return n, err
		}
		if prepisano {
			n++
		}
	}
	return n, nil
}

// prepisiLetvu prepisuje očitanje letve jedne strane očitanja objekta; javlja
// je li se promijenilo. Strana bez očitanja letve nema što prepisati.
func (r *ReadingRepository) prepisiLetvu(ctx context.Context, tx *sql.Tx, objekt *models.Reading, strana int) (bool, error) {
	naLetvi, err := getReadingTx(ctx, tx, idPrekoObjekta(objekt.ID, strana).String())
	if err != nil || naLetvi == nil {
		return false, err
	}
	o := vodostajNaLetvi(objekt, naLetvi.ID, naLetvi.StationID, naLetvi.LevelCm)
	if o.VrstaBiljeske == naLetvi.VrstaBiljeske && o.Quality == naLetvi.Quality && o.Note == naLetvi.Note {
		return false, nil
	}
	o.PrekoObjekta = objekt.StructureID
	return true, r.upisiNaLetvu(ctx, tx, &o)
}
