package analiza

import (
	"database/sql"
	"fmt"
)

// redVelicina su veličine letve redom kojim idu u izvoz: najprije ona koju
// model čita. Razina akumulacije ima samo kotu.
func redVelicina(velicinaModela string) []string {
	switch velicinaModela {
	case "kota":
		return []string{"kota"}
	case "protok":
		return []string{"protok", "vodostaj"}
	}
	return []string{"vodostaj", "protok"}
}

var glavaSatnog = []string{"letva", "velicina", "vrijeme_utc", "vrijednost", "izvor", "vrsta", "tocnost", "kakvoca"}

// bezKvara je uvjet upita: zapis koji je popis kvarova izdvojio (izvor -kvar)
// ne ide u paket ni kad bi se našao u spoju (Odluke (19. 12. 2026.): oznaka
// do kraja). Razdoblja kvara stoje u kvarovi.csv.
const bezKvara = ` AND s.izvor NOT LIKE '%-kvar'`

const upitSatnog = `SELECT s.vrijeme, s.vrijednost, s.izvor, s.tocnost FROM spoj s
	WHERE s.letva = ? AND s.velicina = ? AND s.korak = 'satni'` + bezKvara + ` ORDER BY s.vrijeme`

// satni je spojeni satni niz svake letve, bez sati u kvaru.
func (s *slaganje) satni(p *pisac) error {
	return s.poVelicinama(upitSatnog, func(r *sql.Rows, l, vel string) error { return s.satniRedak(p, r, l, vel) })
}

// poVelicinama čita upit za svaku izvezenu letvu i njezine veličine, redom
// kojim idu u izvoz, i svaki redak predaje funkciji retka.
func (s *slaganje) poVelicinama(upit string, redak func(r *sql.Rows, letva, vel string) error) error {
	for _, l := range s.izvezene {
		for _, vel := range redVelicina(s.velicine[l]) {
			if err := s.redovi(upit, func(r *sql.Rows) error { return redak(r, l, vel) }, l, vel); err != nil {
				return fmt.Errorf("%s %s: %w", l, vel, err)
			}
		}
	}
	return nil
}

func (s *slaganje) satniRedak(p *pisac, r *sql.Rows, letva, vel string) error {
	var t int64
	var v, toc float64
	var izvor string
	if err := r.Scan(&t, &v, &izvor, &toc); err != nil {
		return err
	}
	p.red(letva, vel, utc(t), broj(v), izvor, "satni", broj(toc), kakvoca(izvor))
	s.uIzvozu[izvor] = true
	return nil
}

var glavaDnevnog = []string{"letva", "velicina", "datum", "dan_po", "vrijednost", "izvor", "vrsta", "tocnost", "kakvoca"}

// upitDnevnog: spojeni dnevni niz bez dana u kvaru, s tim daje li izvor vrijednost samo s
// datumom i u kojoj zoni, i je li vrijednost dana baš zapis tog niza.
const upitDnevnog = `SELECT s.vrijeme, s.vrijednost, s.izvor, s.vrsta, s.tocnost,
		COALESCE(n.po_danu, -1), COALESCE(n.zona, ''),
		CASE WHEN n.id IS NULL THEN 0 ELSE EXISTS (SELECT 1 FROM ocitanja o WHERE o.niz = n.id
			AND o.vrijeme BETWEEN s.vrijeme AND s.vrijeme + 86399 AND o.vrijednost = s.vrijednost) END
	FROM spoj s
	LEFT JOIN nizovi n ON n.letva = s.letva AND n.velicina = s.velicina AND n.izvor = s.izvor AND n.vrsta = s.vrsta
	WHERE s.letva = ? AND s.velicina = ? AND s.korak = 'dnevni'` + bezKvara + ` ORDER BY s.vrijeme`

func (s *slaganje) dnevni(p *pisac) error {
	return s.poVelicinama(upitDnevnog, func(r *sql.Rows, l, vel string) error { return s.dnevniRedak(p, r, l, vel) })
}

func (s *slaganje) dnevniRedak(p *pisac, r *sql.Rows, letva, vel string) error {
	var t int64
	var v, toc float64
	var izvor, vrsta, zona string
	var poDanu, izNiza int
	if err := r.Scan(&t, &v, &izvor, &vrsta, &toc, &poDanu, &zona, &izNiza); err != nil {
		return err
	}
	p.red(letva, vel, datum(t), danPo(izNiza == 1 && poDanu == 1, zona), broj(v), izvor, vrsta, broj(toc), kakvoca(izvor))
	s.uIzvozu[izvor] = true
	return nil
}

// danPo kaže kojem danu pripada dnevna vrijednost: danu izvora kad je izvor
// daje samo s datumom (izvor u UTC-u ili po lokalnom vremenu), inače UTC danu.
func danPo(izvorovDan bool, zona string) string {
	switch {
	case !izvorovDan:
		return "utc"
	case zona == "UTC":
		return "izvor"
	}
	return "lokalni"
}
