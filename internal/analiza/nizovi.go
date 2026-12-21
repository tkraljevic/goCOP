package analiza

import (
	"database/sql"
	"fmt"

	"gocop/internal/arhiva"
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

const upitSatnog = `SELECT vrijeme, vrijednost, izvor, tocnost FROM spoj
	WHERE letva = ? AND velicina = ? AND korak = 'satni' ORDER BY vrijeme`

// satni je spojeni satni niz svake letve, bez sati koje pogađa popis kvarova.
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
	if s.satUKvaru(letva, vel, izvor, t, v) {
		s.izostaviSat(letva, vel, t)
		return nil
	}
	p.red(letva, vel, utc(t), broj(v), izvor, "satni", broj(toc), kakvoca(izvor))
	s.uIzvozu[izvor] = true
	return nil
}

var glavaDnevnog = []string{"letva", "velicina", "datum", "dan_po", "vrijednost", "izvor", "vrsta", "tocnost", "kakvoca"}

// upitDnevnog: spojeni dnevni niz, s tim daje li izvor vrijednost samo s
// datumom i u kojoj zoni, i trenutak zapisa niza kad je vrijednost dana baš
// zapis tog niza (inače NULL).
const upitDnevnog = `SELECT s.vrijeme, s.vrijednost, s.izvor, s.vrsta, s.tocnost,
		COALESCE(n.po_danu, -1), COALESCE(n.zona, ''),
		(SELECT MIN(o.vrijeme) FROM ocitanja o WHERE o.niz = n.id
			AND o.vrijeme BETWEEN s.vrijeme AND s.vrijeme + 86399 AND o.vrijednost = s.vrijednost)
	FROM spoj s
	LEFT JOIN nizovi n ON n.letva = s.letva AND n.velicina = s.velicina AND n.izvor = s.izvor AND n.vrsta = s.vrsta
	WHERE s.letva = ? AND s.velicina = ? AND s.korak = 'dnevni' ORDER BY s.vrijeme`

func (s *slaganje) dnevni(p *pisac) error {
	return s.poVelicinama(upitDnevnog, func(r *sql.Rows, l, vel string) error { return s.dnevniRedak(p, r, l, vel) })
}

func (s *slaganje) dnevniRedak(p *pisac, r *sql.Rows, letva, vel string) error {
	d, ostaje, err := s.citajDnevni(r, letva, vel)
	if err != nil || !ostaje {
		return err
	}
	p.red(letva, vel, datum(d.t), danPo(d.zapis.Valid && d.poDanu == 1, d.zona), broj(d.v), d.izvor, d.vrsta,
		broj(d.tocnost), kakvoca(d.izvor))
	s.uIzvozu[d.izvor] = true
	return nil
}

// dnevnaVrijednost je redak dnevnog spoja (upitDnevnog) s veličinom niza.
type dnevnaVrijednost struct {
	t                            int64 // ponoć UTC dana
	v, tocnost                   float64
	velicina, izvor, vrsta, zona string
	poDanu                       int
	zapis                        sql.NullInt64
}

// citajDnevni pročita redak upita upitDnevnog; ostaje je false kad
// vrijednost pogađa popis kvarova.
func (s *slaganje) citajDnevni(r *sql.Rows, letva, vel string) (d dnevnaVrijednost, ostaje bool, err error) {
	d.velicina = vel
	if err = r.Scan(&d.t, &d.v, &d.izvor, &d.vrsta, &d.tocnost, &d.poDanu, &d.zona, &d.zapis); err != nil {
		return d, false, err
	}
	return d, !s.danUKvaru(letva, vel, d.izvor, arhiva.PocetakDana(d.t), d.v, d.zapis), nil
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
