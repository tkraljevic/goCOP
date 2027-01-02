package svjeza

import (
	"database/sql"
	"encoding/json"
	"log"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// promjenaUmjerenja pamti umjerenje letve i trenutak od kojeg vrijedi.
type promjenaUmjerenja struct {
	od time.Time
	u  models.Umjerenje
}

// povijestUmjerenja čuva redoslijed umjerenja jedne letve kroz vrijeme.
// Bez zabilježene povijesti ili kad zadnja verzija ne odgovara tablici
// stations vrijedi sadašnje umjerenje (zadano), kao prije ove izmjene.
type povijestUmjerenja struct {
	zadano   models.Umjerenje
	promjene []promjenaUmjerenja
}

// za vraća umjerenje letve koje je vrijedilo u trenutku mjerenja kad.
func (p povijestUmjerenja) za(kad time.Time) models.Umjerenje {
	u := p.zadano
	for _, c := range p.promjene {
		if kad.Before(c.od) {
			break
		}
		u = c.u
	}
	return u
}

// umjerenjaRedaka učitava povijest umjerenja samo za letve čija očitanja
// nose sirovu vrijednost uređaja, jednom po letvi, nakon zatvaranja upita.
func (u *Ulagac) umjerenjaRedaka(redci []redakOcitanja) (map[string]povijestUmjerenja, error) {
	out := map[string]povijestUmjerenja{}
	for _, r := range redci {
		if !r.sirovo.Valid {
			continue
		}
		if _, ima := out[r.letvaID]; ima {
			continue
		}
		p, err := u.umjerenjeLetve(r.letvaID, r.sadasnjeUmjerenje())
		if err != nil {
			return nil, err
		}
		out[r.letvaID] = p
	}
	return out, nil
}

// umjerenjeLetve čita povijest umjerenja letve iz knjige verzija po indeksu
// idx_versions_entity (entity, entity_id, version_id).
func (u *Ulagac) umjerenjeLetve(stationID string, sadasnje models.Umjerenje) (povijestUmjerenja, error) {
	if stationID == "" {
		return povijestUmjerenja{zadano: sadasnje}, nil
	}
	var tijek []promjenaUmjerenja
	err := zaRetke(u.Baza, `SELECT version_id, payload, created_at
		FROM record_versions
		WHERE entity = 'stations' AND entity_id = ? AND archived = 0 AND `+ledger.UvjetVremena("created_at")+`
		ORDER BY version_id ASC`, []any{stationID}, func(r *sql.Rows) error {
		return ucitajPromjenuUmjerenja(r, stationID, &tijek)
	})
	if err != nil {
		return povijestUmjerenja{}, err
	}
	return sloziPovijestUmjerenja(tijek, sadasnje), nil
}

// ucitajPromjenuUmjerenja čita jednu verziju letve iz knjige i dodaje njezino
// umjerenje u tijek; nečitljiv JSON preskače uz zapis u dnevnik programa.
func ucitajPromjenuUmjerenja(r *sql.Rows, stationID string, tijek *[]promjenaUmjerenja) error {
	var versionID, payload string
	var createdAt time.Time
	if err := r.Scan(&versionID, &payload, &createdAt); err != nil {
		return err
	}
	var st struct {
		Odsjecak *float64 `json:"umjerenje_odsjecak"`
		Nagib    *float64 `json:"umjerenje_nagib"`
	}
	if err := json.Unmarshal([]byte(payload), &st); err != nil {
		log.Printf("svjeza: nečitljiva verzija letve %s (%s): %v", stationID, versionID, err)
		return nil
	}
	umj := models.Station{UmjerenjeOdsjecak: st.Odsjecak, UmjerenjeNagib: st.Nagib}.Umjerenje()
	*tijek = append(*tijek, promjenaUmjerenja{od: vrijemeVerzije(versionID, createdAt), u: umj})
	return nil
}

// vrijemeVerzije uzima vrijeme nastanka iz UUIDv7 oznake verzije, a kad
// oznaka nije takva, pada na created_at.
func vrijemeVerzije(versionID string, createdAt time.Time) time.Time {
	if t, ok := ledger.VrijemeOznake(versionID); ok {
		return t
	}
	return createdAt.UTC()
}

// sloziPovijestUmjerenja sažima verzije letve na trenutke kad se umjerenje
// stvarno promijenilo; bez povijesti ili kad zadnja verzija ne odgovara
// tablici stations ostaje sadašnje umjerenje.
func sloziPovijestUmjerenja(tijek []promjenaUmjerenja, sadasnje models.Umjerenje) povijestUmjerenja {
	if len(tijek) == 0 || tijek[len(tijek)-1].u != sadasnje {
		return povijestUmjerenja{zadano: sadasnje}
	}
	var promjene []promjenaUmjerenja
	prethodno := tijek[0].u
	for _, c := range tijek[1:] {
		if c.u == prethodno {
			continue
		}
		promjene = append(promjene, c)
		prethodno = c.u
	}
	return povijestUmjerenja{zadano: tijek[0].u, promjene: promjene}
}
