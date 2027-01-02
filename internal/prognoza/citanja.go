package prognoza

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"gocop/internal/models"
)

// Čitanja za račune izvan ovog paketa. Pravila su ista kao u prognozi, pa se
// ovdje ništa ne računa drukčije, samo se daje van.

// Izmjereno su satni vodostaj i protok letve iz očitanja od zadanog trenutka,
// po satu od epohe. To je samo ono što je letva sama izmjerila, bez lažnih
// skokova i kvarova: ništa nije uzeto s druge obale ni izračunato iz susjeda.
// Protok kojeg nema računa se iz vodostaja krivuljom, kao i u prognozi.
func (o *Osvjezivac) Izmjereno(ctx context.Context, letva string, od time.Time, krivulje []models.HQKrivulja) (vodostaj, protok map[int64]float64, err error) {
	sirovo, err := o.ucitajSirovo(ctx, letva, od.UTC()) // vremena se u bazi uspoređuju kao tekst, u UTC
	if err != nil {
		return nil, nil, err
	}
	vodostaj, protok = map[int64]float64{}, map[int64]float64{}
	for sat, s := range sirovo {
		if s.cm.Valid {
			vodostaj[sat] = float64(s.cm.Int64)
		}
		if q, ima := protokUVelicini(s.cm, s.q, KrivuljaZa(krivulje, satUTC(sat))); ima {
			protok[sat] = q
		}
	}
	return vodostaj, protok, nil
}

// ProtokSata je protok u satu za koji arhiva ima vodostaj, protok ili oboje, po
// istom pravilu kao u Izmjereno. NaN znači da vrijednosti nema.
func ProtokSata(vodostaj, protok float64, krivulja *models.HQKrivulja) float64 {
	var cm sql.NullInt64
	if !math.IsNaN(vodostaj) {
		cm = sql.NullInt64{Int64: int64(math.Round(vodostaj)), Valid: true}
	}
	q, ima := protokUVelicini(cm, sql.NullFloat64{Float64: protok, Valid: !math.IsNaN(protok)}, krivulja)
	if !ima {
		return math.NaN()
	}
	return q
}

// SatniIzArhive je NizIzArhive samo za sate od zadanog nadalje.
func SatniIzArhive(ctx context.Context, arhiva *sql.DB, letva, velicina string, odSata int64) (map[int64]float64, error) {
	ocitanja, err := ocitanjaSpoja(ctx, arhiva, letva, velicina, odSata*3600-1800)
	if err != nil {
		return nil, fmt.Errorf("%w (%s, %s): %w", ErrArhiva, letva, velicina, err)
	}
	sati := SatiOcitanja(ocitanja)
	delete(sati, odSata-1)
	return sati, nil
}

func ocitanjaSpoja(ctx context.Context, arhiva *sql.DB, letva, velicina string, od int64) (map[int64]float64, error) {
	r, err := arhiva.QueryContext(ctx, `SELECT vrijeme, vrijednost FROM spoj
		WHERE letva = ? AND velicina = ? AND korak = 'satni' AND vrijeme >= ?`, letva, velicina, od)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[int64]float64{}
	for r.Next() {
		var kad int64
		var v float64
		if err := r.Scan(&kad, &v); err != nil {
			return nil, err
		}
		out[kad] = v
	}
	return out, r.Err()
}

// DaniTockeIzArhive su oborina, snijeg i temperatura točke po danima UTC, od
// dana od do dana do (isključivo).
func DaniTockeIzArhive(arhiva *sql.DB, code string, od, do int64) (map[int64]DanOborine, error) {
	return daniTockeIzArhive(arhiva, code, od, do)
}

// SrednjakSlivova je težinski srednjak dnevnih nizova točaka po međuslivu.
// poTocki ide istim redom kao tocke, a ključevi ishoda su OborinaKljuc(sliv).
func SrednjakSlivova(tocke []OborinskaTocka, poTocki []map[int64]float64) map[string]DnevniNiz {
	return srednjakSlivova(tocke, poTocki)
}

// OtisakArhive se promijeni kad se promijeni datoteka arhive. Prazan je kad
// arhiva nije u datoteci.
func OtisakArhive(arhiva *sql.DB) string {
	z := otisakArhive(arhiva)
	if z.put == "" {
		return ""
	}
	return fmt.Sprint(z)
}
