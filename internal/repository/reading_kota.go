package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gocop/internal/models"
)

// Vodostaj upisan kao kota (models/kota_ili_cm.go, Odluke (28. 12. 2026.)). U
// knjizi stoji broj kakav je upisan, a na površini vodostaj na letvi. Zato se
// površina uvijek računa iz broja u knjizi (kota_cm), i pri upisu očitanja i
// pri svakom upisu letve: isto se dobije stigne li prvo očitanje ili letva, a
// promjena ili brisanje kote nule ništa ne preračuna dvaput.

// naPovrsinu preračuna vodostaj očitanja za letvu na kojoj stoji. Letva se
// čita samo kad je upisana kota, pa ostala očitanja ne plaćaju upit.
func naPovrsinu(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, rd *models.Reading) error {
	switch {
	case rd.StationID == "":
		rd.KotaCm, rd.KotaVrijedi = nil, false
		return nil
	case rd.KotaCm == nil && (rd.LevelCm == nil || !models.JeKota(*rd.LevelCm)):
		rd.NaPovrsinu(models.Station{}) // vodostaj u cm ne ovisi o letvi
		return nil
	}
	st, err := getStationTx(ctx, q, rd.StationID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("letva očitanja: %w", err)
	}
	rd.NaPovrsinu(st) // letva koja još nije stigla nema nulu; preračun dođe s njom
	return nil
}

// kotaUzVodostaj postavi upisanu kotu i jedinicu u UPDATE-u ispravka mjernog
// uređaja, kojem je novi vodostaj ?1 u cm: ostaju uz isti vodostaj, a
// promijenjen ih zamijeni.
const kotaUzVodostaj = `jedinica = CASE WHEN kota_cm IS NOT NULL AND level_cm IS NOT ?1 THEN '` + models.JedinicaCm + `' ELSE jedinica END,
		kota_cm = CASE WHEN level_cm IS ?1 THEN kota_cm END`

// preracunajOcitanja uskladi vodostaje upisane kao kota s kotom nule letve
// id: s nulom u Trstu to su centimetri na letvi, bez nje kota. Verzije ne
// nastaju, jer se u knjizi ništa ne mijenja. Očitanje kojem se vodostaj
// promijeni gubi oznaku izdanja, pa ga ulaganje uzme u arhivu iznova. Pravilo
// je isto kao Station.NaLetvu i Reading.NaPovrsinu.
func preracunajOcitanja(ctx context.Context, tx *sql.Tx, id string) error {
	st, err := getStationTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if st.KotaNM {
		_, err := tx.ExecContext(ctx, `UPDATE readings SET level_cm = kota_cm, kota_cm = NULL, kota_vrijedi = 0
			WHERE station_id = ? AND kota_cm IS NOT NULL`, id)
		return err
	}
	nula, ima := st.NulaTrstCm()
	if !ima {
		nula = 0 // razlika je tada sama kota, izvan raspona vodostaja
	}
	od, do := models.RasponVodostaja(false)
	naLetvi := fmt.Sprintf("CASE WHEN kota_cm - %[1]d BETWEEN %[2]d AND %[3]d THEN kota_cm - %[1]d ELSE kota_cm END", nula, od, do)
	vrijedi := boolToInt(st.VodiKotuBezNule())
	if _, err = tx.ExecContext(ctx, `UPDATE readings SET izdanje = CASE WHEN level_cm IS `+naLetvi+` THEN izdanje ELSE '' END,
			level_cm = `+naLetvi+`, kota_vrijedi = ?
		WHERE station_id = ? AND kota_cm IS NOT NULL AND (level_cm IS NOT `+naLetvi+` OR kota_vrijedi <> ?)`,
		vrijedi, id, vrijedi); err != nil {
		return fmt.Errorf("preračun kote u vodostaj: %w", err)
	}
	return nil
}

// pragNaLetvi je SQL izraz za prag iz stupca letve s: prag upisan kao kota
// umanji za kotu nule u Trstu, kao Station.NaLetvu.
func pragNaLetvi(stupac string) string {
	od, do := models.RasponVodostaja(false)
	return fmt.Sprintf(`CASE WHEN s.kota_nm = 0 AND %[1]s BETWEEN %[2]d AND %[3]d AND s.zero_datum <> 0 AND s.zero_datum_system IN ('', '%[4]s')
		AND %[1]s - ROUND(s.zero_datum * 100) BETWEEN %[5]d AND %[6]d
		THEN %[1]s - ROUND(s.zero_datum * 100) ELSE %[1]s END`,
		stupac, models.KotaNajmanjeCm, models.KotaNajviseCm, models.ZeroDatumSystemOld, od, do)
}

// ZadnjaJedinica je jedinica u kojoj je na letvi zadnji put upisan vodostaj;
// prazno kad još nije birana.
func (r *ReadingRepository) ZadnjaJedinica(ctx context.Context, stationID string) (string, error) {
	var jedinica string
	err := r.db.QueryRowContext(ctx, `SELECT jedinica FROM readings WHERE station_id = ? AND jedinica <> ''
		ORDER BY measured_at DESC, created_at DESC LIMIT 1`, stationID).Scan(&jedinica)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return jedinica, err
}
