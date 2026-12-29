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
	p.red(letva, vel, utc(t), broj(v), izvor, "satni", broj(toc), kakvoca(izvor, "satni"))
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
		broj(d.tocnost), kakvoca(d.izvor, d.vrsta))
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
// vrijednost pogađa popis kvarova. Vrijednost koju je gradnja izvela iz
// satnog niza, a popis joj pogađa sat, računa se iznova iz ostalih sati
// (danBezKvara).
func (s *slaganje) citajDnevni(r *sql.Rows, letva, vel string) (d dnevnaVrijednost, ostaje bool, err error) {
	d.velicina = vel
	if err = r.Scan(&d.t, &d.v, &d.izvor, &d.vrsta, &d.tocnost, &d.poDanu, &d.zona, &d.zapis); err != nil {
		return d, false, err
	}
	dan := arhiva.PocetakDana(d.t)
	if !s.danUKvaru(letva, vel, d.izvor, dan, d.v, d.zapis) {
		return d, true, nil
	}
	if d.zapis.Valid {
		return d, false, nil
	}
	return s.danBezKvara(d, letva, dan)
}

// upitSatnogDana je satni niz jednog dana, kao upitSatnog.
const upitSatnogDana = `SELECT vrijeme, vrijednost, izvor, tocnost FROM spoj
	WHERE letva = ? AND velicina = ? AND korak = 'satni' AND vrijeme BETWEEN ? AND ? ORDER BY vrijeme`

// danBezKvara izvodi vrijednost dana iz sati koje popis kvarova ne pogađa,
// kao gradnja (arhiva.SrednjakDana): srednjak iz barem 20 sati, a zbroj
// oborine i snijega samo iz svih 24. Izvor je izvor zadnjeg sata, a točnost
// najlošija među satima. Dan koji to ne ispuni ne ostaje.
func (s *slaganje) danBezKvara(d dnevnaVrijednost, letva string, dan int64) (dnevnaVrijednost, bool, error) {
	var zbroj, najgora float64
	n, izvor := 0, ""
	err := s.redovi(upitSatnogDana, func(r *sql.Rows) error {
		var t int64
		var v, toc float64
		var iz string
		err := r.Scan(&t, &v, &iz, &toc)
		if err == nil && !s.satUKvaru(letva, d.velicina, iz, t, v) {
			zbroj, najgora, n, izvor = zbroj+v, max(najgora, toc), n+1, iz
		}
		return err
	}, letva, d.velicina, dan, dan+86399)
	v, ima := arhiva.SrednjakDana(zbroj, n, d.velicina)
	d.v, d.izvor, d.tocnost = v, izvor, najgora
	return d, ima && err == nil, err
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
