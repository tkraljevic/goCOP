package plato

import (
	"context"
	"database/sql"
	"encoding/json"

	"gocop/internal/models"
)

// Gornja granica letve za automatske izvore (models.IznadNajvisegCm iznad
// najvišeg zabilježenog vodostaja iz registra). Vrijednost iznad nje nije
// mjerenje nego kvar mjernog uređaja: satno preuzimanje je ne upisuje, a
// prognoza je ne uzima. Letve kojima razinu vodi čovjek ili elektrana
// (Stanica.Izuzeta) nemaju granicu, kao što im se ne prepoznaje ni kvar:
// ustava i akumulacija smiju stajati i iznad svega zabilježenog.

// GornjaGranica je najviša vrijednost u cm koju letva prima s automatskog
// izvora; netočno kad je letva izuzeta ili u registru nema najviši
// zabilježeni vodostaj.
func (s Stanica) GornjaGranica() (float64, bool) {
	if s.Najvisi == nil || s.Izuzeta() {
		return 0, false
	}
	return float64(*s.Najvisi + models.IznadNajvisegCm), true
}

// GornjaGranica je gornja granica letve sa šifrom sifra
// (Stanica.GornjaGranica); kad se registar ne da pročitati, nema je.
func (p *Procjenitelj) GornjaGranica(ctx context.Context, sifra string) (float64, bool) {
	st, err := p.stanica(ctx, sifra)
	if err != nil {
		return 0, false
	}
	return st.GornjaGranica()
}

// najvisiIzRegistra je najviši zabilježeni vodostaj letve iz stupaca
// registra: najviši zabilježeni uz pragove i upisani najviši vodostaji
// (JSON); nil kad nijedan nije upisan brojem.
func najvisiIzRegistra(rekord sql.NullInt64, krajnosti string) *int {
	var st models.Station
	if rekord.Valid {
		cm := int(rekord.Int64)
		st.Record.Cm = &cm
	}
	if krajnosti != "" {
		_ = json.Unmarshal([]byte(krajnosti), &st.Extremes) // neispravan zapis znači da ih nema
	}
	naj, ima := st.NajvisiZabiljezeniCm()
	if !ima {
		return nil
	}
	return &naj
}
