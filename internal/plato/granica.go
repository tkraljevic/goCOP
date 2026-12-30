package plato

import (
	"context"
	"database/sql"
	"encoding/json"

	"gocop/internal/models"
)

// Gornja granica letve za automatske izvore (models.IznadNajvisegCm iznad
// najvišeg zabilježenog vodostaja i najvišeg praga obrane iz registra,
// models.Station.GranicaAutomatskih). Vrijednost iznad nje nije
// mjerenje nego kvar mjernog uređaja: satno preuzimanje je ne upisuje, a
// prognoza je ne uzima. Letve kojima razinu vodi čovjek ili elektrana
// (Stanica.Izuzeta) nemaju granicu, kao što im se ne prepoznaje ni kvar:
// ustava i akumulacija smiju stajati i iznad svega zabilježenog.

// GornjaGranica je gornja granica letve za automatske izvore; netočno kad
// je letva izuzeta ili u registru nema ni najviši zabilježeni vodostaj koji
// je pouzdano u cm ni prag obrane u cm.
func (s Stanica) GornjaGranica() (models.GranicaLetve, bool) {
	if s.Granica == nil || s.Izuzeta() {
		return models.GranicaLetve{}, false
	}
	return *s.Granica, true
}

// GornjaGranica je gornja granica letve sa šifrom sifra
// (Stanica.GornjaGranica); kad se registar ne da pročitati, nema je.
func (p *Procjenitelj) GornjaGranica(ctx context.Context, sifra string) (models.GranicaLetve, bool) {
	st, err := p.stanica(ctx, sifra)
	if err != nil {
		return models.GranicaLetve{}, false
	}
	return st.GornjaGranica()
}

// MjereSkoka su prag skoka letve i njezina gornja granica za automatske
// izvore, nil kad je nema: ono po čemu se vidi da vodostaj nije mjerenje.
type MjereSkoka struct {
	Prag    float64
	Granica *models.GranicaLetve
}

// zapisNajviseg su stupci registra iz kojih se čita gornja granica letve:
// najviši zabilježeni uz pragove (broj i izvorni zapis), upisani najviši
// vodostaji (JSON) i četiri praga obrane. Po pragovima se vidi vodi li plan
// obrane letvu u cm ili u kotama, a najviši među njima diže granicu kad je
// iznad najvišeg zabilježenog. Kota nule služi za prag upisan kao kota
// (models.Station.PreracunajPragove).
type zapisNajviseg struct {
	rekord    sql.NullInt64
	rekordRaw sql.NullString
	krajnosti sql.NullString
	pragCm    [4]sql.NullInt64
	pragRaw   [4]sql.NullString
	nula      sql.NullFloat64
	sustav    string
}

// stupci su odredišta za čitanje retka, redom kao u upitu citajRegistar.
func (z *zapisNajviseg) stupci() []any {
	out := []any{&z.rekord, &z.rekordRaw, &z.krajnosti}
	for i := range z.pragCm {
		out = append(out, &z.pragCm[i], &z.pragRaw[i])
	}
	return append(out, &z.nula, &z.sustav)
}

// letva je letva s pragovima i najvišim zabilježenim u centimetrima na letvi;
// kotaNM kaže da letva kotu vodi uvijek, pa se ne preračunava
func (z zapisNajviseg) letva(kotaNM bool) models.Station {
	prag := func(i int) models.Threshold {
		return models.Threshold{Cm: cmIzStupca(z.pragCm[i]), Raw: z.pragRaw[i].String}
	}
	st := models.Station{KotaNM: kotaNM, ZeroDatumSystem: z.sustav,
		Prep: prag(0), Regular: prag(1), Emergency: prag(2), State: prag(3),
		Record: models.Threshold{Cm: cmIzStupca(z.rekord), Raw: z.rekordRaw.String}}
	if z.nula.Valid {
		st.ZeroDatum = &z.nula.Float64
	}
	st.PreracunajPragove()
	return st
}

// granica je gornja granica letve po registru
// (models.Station.GranicaAutomatskih); nil kad je nema.
func (z zapisNajviseg) granica(kotaNM bool) *models.GranicaLetve {
	st := z.letva(kotaNM)
	if z.krajnosti.String != "" {
		_ = json.Unmarshal([]byte(z.krajnosti.String), &st.Extremes) // neispravan zapis znači da ih nema
	}
	g, ima := st.GranicaAutomatskih()
	if !ima {
		return nil
	}
	return &g
}

// pragovi su pragovi obrane letve u cm; bez onih upisanih kao kota na letvi
// bez kote nule, jer ih uređaj koji šalje centimetre ne može doseći.
func (z zapisNajviseg) pragovi(kotaNM bool) []float64 {
	st := z.letva(kotaNM)
	var out []float64
	for _, p := range []models.Threshold{st.Prep, st.Regular, st.Emergency, st.State} {
		if p.Cm != nil && (kotaNM || !models.JeKota(*p.Cm)) {
			out = append(out, float64(*p.Cm))
		}
	}
	return out
}

// cmIzStupca je broj iz stupca registra; nil kad je stupac prazan.
func cmIzStupca(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	cm := int(v.Int64)
	return &cm
}
