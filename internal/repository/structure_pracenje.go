package repository

import (
	"context"
	"fmt"
	"strings"

	"gocop/internal/models"
)

// Sektori i branjena područja koji objekt prate uz matično područje
// (Odluke (29. 11. 2026.), 3) stoje u stupcima prate_sektori i
// prate_podrucja kao kod letve (station_pracenje.go). Popis objekata za
// sektor ili područje vraća i objekte koje ono prati; uvoz i ostala mjesta
// koja traže samo matične objekte idu kroz ListMaticne.

// Uvjeti popisa s praćenjem. Popis u stupcu je bez razmaka („16,34”), pa
// se traži „,34,” u „,16,34,”. Sektor objekt prati i preko upisanog
// područja tog sektora, kao kod letve (Pracenje.SviSektori).
const (
	uvjetSektoraSPracenjem = ` AND (sector_id = ? OR instr(',' || prate_sektori || ',', ',' || ? || ',') > 0
		OR EXISTS (SELECT 1 FROM areas a WHERE a.sector_id = ?
			AND instr(',' || structures.prate_podrucja || ',', ',' || a.id || ',') > 0))`
	uvjetPodrucjaSPracenjem = ` AND (area_id = ? OR instr(',' || prate_podrucja || ',', ',' || ? || ',') > 0)`
)

// filterObjekata su uvjeti popisa objekata
type filterObjekata struct {
	sektor   string
	podrucje int
	vrsta    string
	trazi    string
	maticno  bool // samo matični sektor i područje, bez praćenja
}

// uvjetSektora: matični sektor ili, s praćenjem, i sektor koji objekt prati
func (f filterObjekata) uvjetSektora() (string, []any) {
	if f.maticno {
		return " AND sector_id = ?", []any{f.sektor}
	}
	return uvjetSektoraSPracenjem, []any{f.sektor, f.sektor, f.sektor}
}

// uvjetPodrucja: matično područje ili, s praćenjem, i područje koje objekt
// prati
func (f filterObjekata) uvjetPodrucja() (string, []any) {
	if f.maticno {
		return " AND area_id = ?", []any{f.podrucje}
	}
	return uvjetPodrucjaSPracenjem, []any{f.podrucje, f.podrucje}
}

// upit slaže upit popisa i njegove argumente
func (f filterObjekata) upit() (string, []any) {
	query := "SELECT " + structureColumns + " FROM structures WHERE 1=1"
	var args []any
	dodaj := func(uvjet string, a []any) {
		query += uvjet
		args = append(args, a...)
	}
	if f.sektor != "" {
		dodaj(f.uvjetSektora())
	}
	if f.podrucje > 0 {
		dodaj(f.uvjetPodrucja())
	}
	if f.vrsta != "" {
		dodaj(" AND kind = ?", []any{f.vrsta})
	}
	if term := strings.TrimSpace(f.trazi); term != "" {
		like := uzorakPretrage(term)
		dodaj(" AND (mala_slova(name) LIKE ? OR mala_slova(code) LIKE ? OR mala_slova(notes) LIKE ?)", []any{like, like, like})
	}
	return query + " ORDER BY area_id, kind, name COLLATE NOCASE", args
}

// ListMaticne vraća objekte kao ListStructures, ali sektor i područje
// traži samo matične: za uvoz i program održavanja, koji rade s objektima
// koje područje održava
func (r *StructureRepository) ListMaticne(ctx context.Context, sectorID string, areaID int, kind, search string) ([]models.Structure, error) {
	return r.popis(ctx, filterObjekata{sektor: sectorID, podrucje: areaID, vrsta: kind, trazi: search, maticno: true})
}

// popis čita objekte po filtru i puni im izvedena polja
func (r *StructureRepository) popis(ctx context.Context, f filterObjekata) ([]models.Structure, error) {
	query, args := f.upit()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvaćanju objekata: %w", err)
	}
	defer rows.Close()
	var out []models.Structure
	for err == nil && rows.Next() {
		var s models.Structure
		if s, err = scanStructure(rows); err == nil {
			out = append(out, s)
		}
	}
	out, err = procitano(out, rows, err)
	sloziObjekte(out)
	for i := range out {
		r.decorate(ctx, &out[i])
	}
	return out, err
}

// NepoznatoPracenje vraća prvi od zadanih sektora i područja kojeg nema u
// registru, opisan za poruku; prazno kad su svi u registru
func (r *StructureRepository) NepoznatoPracenje(ctx context.Context, sektori []string, podrucja []int) (string, error) {
	return nepoznatoPracenje(ctx, r.db, sektori, podrucja)
}
