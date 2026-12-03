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
// zabilježeni vodostaj koji je pouzdano u cm.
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

// zapisNajviseg su stupci registra iz kojih se čita najviši zabilježeni
// vodostaj letve: najviši zabilježeni uz pragove (broj i izvorni zapis),
// upisani najviši vodostaji (JSON) i četiri praga obrane, po kojima se vidi
// vodi li plan obrane letvu u cm ili u kotama.
type zapisNajviseg struct {
	rekord    sql.NullInt64
	rekordRaw sql.NullString
	krajnosti sql.NullString
	pragCm    [4]sql.NullInt64
	pragRaw   [4]sql.NullString
}

// stupci su odredišta za čitanje retka, redom kao u upitu citajRegistar.
func (z *zapisNajviseg) stupci() []any {
	out := []any{&z.rekord, &z.rekordRaw, &z.krajnosti}
	for i := range z.pragCm {
		out = append(out, &z.pragCm[i], &z.pragRaw[i])
	}
	return out
}

// najvisi je najviši zabilježeni vodostaj letve u cm po kojem letva dobiva
// granicu (models.Station.GranicaAutomatskihCm); nil kad ga nema, kad nije
// pouzdano vodostaj u cm ili kad granica ne bi bila iznad pragova obrane.
func (z zapisNajviseg) najvisi() *int {
	prag := func(i int) models.Threshold {
		return models.Threshold{Cm: cmIzStupca(z.pragCm[i]), Raw: z.pragRaw[i].String}
	}
	st := models.Station{Prep: prag(0), Regular: prag(1), Emergency: prag(2), State: prag(3),
		Record: models.Threshold{Cm: cmIzStupca(z.rekord), Raw: z.rekordRaw.String}}
	if z.krajnosti.String != "" {
		_ = json.Unmarshal([]byte(z.krajnosti.String), &st.Extremes) // neispravan zapis znači da ih nema
	}
	granica, ima := st.GranicaAutomatskihCm()
	if !ima {
		return nil
	}
	naj := granica - models.IznadNajvisegCm
	return &naj
}

// cmIzStupca je broj iz stupca registra; nil kad je stupac prazan.
func cmIzStupca(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	cm := int(v.Int64)
	return &cm
}
