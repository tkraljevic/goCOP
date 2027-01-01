package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// SukobNovogObjekta provjerava postoji li aktivan sukob za objekt st: najprije
// živi objekt pod drugom oznakom s istom šifrom (par iz ranijeg izdanja), a
// inače nezavisne prve verzije istog objekta s više računala bez novije
// izmjene. Vraća nil kad sukoba nema.
func (r *StructureRepository) SukobNovogObjekta(ctx context.Context, st *models.Structure) (*models.SukobNovogObjekta, error) {
	if st == nil || st.ID == uuid.Nil {
		return nil, nil
	}
	id := st.ID.String()
	if s, err := r.sukobParovaObjekta(ctx, id, st.Code); err != nil || s != nil {
		return s, err
	}
	return r.sukobPrvihUpisaObjekta(ctx, id, st.Code)
}

// sukobParovaObjekta vraća sukob kad u knjizi postoji živi objekt pod drugom
// oznakom s istom šifrom, ili nil kad ga nema.
func (r *StructureRepository) sukobParovaObjekta(ctx context.Context, id, code string) (*models.SukobNovogObjekta, error) {
	if strings.TrimSpace(code) == "" {
		return nil, nil
	}
	parovi, err := r.paroviObjektaPoSifri(ctx, id, code)
	if err != nil || len(parovi) == 0 {
		return nil, err
	}
	return &models.SukobNovogObjekta{StructureID: id, Code: code, RazliciteOznake: true, Upisi: parovi}, nil
}

// sukobPrvihUpisaObjekta vraća sukob kad isti objekt ima nezavisne prve
// verzije s dva ili više računala bez novije izmjene ili brisanja.
func (r *StructureRepository) sukobPrvihUpisaObjekta(ctx context.Context, id, code string) (*models.SukobNovogObjekta, error) {
	upisi, err := r.prviUpisiObjekta(ctx, id, code)
	if err != nil || len(upisi) < 2 {
		return nil, err
	}
	return &models.SukobNovogObjekta{StructureID: id, Code: code, Upisi: upisi}, nil
}

// paroviObjektaPoSifri traži žive objekte pod drugim oznakama u knjizi verzija
// čija zadnja verzija nosi istu šifru kao zadani objekt.
func (r *StructureRepository) paroviObjektaPoSifri(ctx context.Context, id, code string) ([]models.UpisObjektaNaDrugom, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT node_id, payload, created_at
		FROM (
			SELECT entity_id, node_id, payload, created_at, archived, MAX(version_id) AS max_vid
			FROM record_versions
			WHERE entity = ? AND entity_id <> ? AND `+ledger.UvjetVremena("created_at")+`
			GROUP BY entity_id
		)
		WHERE archived = 0
		  AND CASE WHEN json_valid(payload) THEN json_extract(payload, '$.code') END = ?
		ORDER BY max_vid ASC
	`, EntityStructures, id, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return procitajUpiseObjekta(rows, code, false)
}

// prviUpisiObjekta traži nezavisne prve upise iste oznake objekta s dva ili
// više računala dok poslije zadnjeg takvog upisa nema novije verzije.
func (r *StructureRepository) prviUpisiObjekta(ctx context.Context, id, code string) ([]models.UpisObjektaNaDrugom, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT node_id, payload, created_at
		FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+uvjetPrvogUpisaDionice+` AND `+ledger.UvjetVremena("created_at")+`
		  AND entity_id IN (`+upitAktivnogSukobaDionica(true)+`)
		ORDER BY version_id ASC
	`, EntityStructures, id, EntityStructures, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return procitajUpiseObjekta(rows, code, true)
}

// procitajUpiseObjekta čita zapise sukoba objekta iz rezultata upita; kad je
// poRacunalu istina, uzima najviše jedan zapis po računalu.
func procitajUpiseObjekta(rows *sql.Rows, code string, poRacunalu bool) ([]models.UpisObjektaNaDrugom, error) {
	vidjeni := map[string]bool{}
	var out []models.UpisObjektaNaDrugom
	for rows.Next() {
		var nodeID, payload string
		var kad time.Time
		if err := rows.Scan(&nodeID, &payload, &kad); err != nil {
			return nil, err
		}
		if poRacunalu && vidjeni[nodeID] {
			continue
		}
		if u, ok := upisObjektaIzSadrzaja(code, nodeID, payload, kad); ok {
			vidjeni[nodeID] = true
			out = append(out, u)
		}
	}
	return out, rows.Err()
}

// upisObjektaIzSadrzaja čita naziv i šifru objekta iz JSON-a verzije i
// odbacuje verziju čiji sadržaj ne nosi očekivanu šifru.
func upisObjektaIzSadrzaja(code, nodeID, payload string, kad time.Time) (models.UpisObjektaNaDrugom, bool) {
	var st models.Structure
	if json.Unmarshal([]byte(payload), &st) != nil {
		return models.UpisObjektaNaDrugom{}, false
	}
	if code != "" && st.Code != code {
		return models.UpisObjektaNaDrugom{}, false
	}
	return models.UpisObjektaNaDrugom{NodeID: nodeID, Name: st.Name, CreatedAt: kad}, true
}
