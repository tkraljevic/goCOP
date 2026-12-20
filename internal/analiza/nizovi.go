package analiza

import (
	"database/sql"
	"fmt"
	"sort"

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

type satniRedak struct {
	t       int64
	v       float64
	izvor   string
	tocnost float64
}

// satni je spojeni satni niz svake letve, uz zapise odvojene u niz kvara
// (kakvoća u_kvaru), da se vidi što je izostavljeno.
func (s *slaganje) satni(p *pisac) error {
	for _, l := range s.izvezene {
		for _, vel := range redVelicina(s.velicine[l]) {
			redci, err := s.satniRedci(l, vel)
			if err != nil {
				return fmt.Errorf("%s %s: %w", l, vel, err)
			}
			for _, r := range redci {
				p.red(l, vel, utc(r.t), broj(r.v), r.izvor, "satni", broj(r.tocnost), kakvoca(r.izvor))
				s.uIzvozu[r.izvor] = true
			}
		}
	}
	return nil
}

// satniRedci: spoj pa nizovi kvara, poredano po vremenu; u istom satu spoj
// stoji prije kvara.
func (s *slaganje) satniRedci(letva, vel string) ([]satniRedak, error) {
	var out []satniRedak
	err := s.redovi(`SELECT vrijeme, vrijednost, izvor, tocnost FROM spoj
		WHERE letva = ? AND velicina = ? AND korak = 'satni' ORDER BY vrijeme`, func(r *sql.Rows) error {
		var x satniRedak
		err := r.Scan(&x.t, &x.v, &x.izvor, &x.tocnost)
		out = append(out, x)
		return err
	}, letva, vel)
	if err != nil {
		return nil, err
	}
	err = s.redovi(`SELECT o.vrijeme, o.vrijednost, n.izvor FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = ? AND n.velicina = ? AND n.vrsta = 'satni' AND n.izvor LIKE '%-kvar' ORDER BY o.vrijeme`,
		func(r *sql.Rows) error {
			var x satniRedak
			err := r.Scan(&x.t, &x.v, &x.izvor)
			x.tocnost = s.tocnost(x.izvor)
			out = append(out, x)
			return err
		}, letva, vel)
	sort.SliceStable(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out, err
}

// tocnost izvora iz tablice izvora; izvor kojeg nema ima zadanu točnost.
func (s *slaganje) tocnost(izvor string) float64 {
	if t, ima := s.tocnosti[izvor]; ima {
		return t
	}
	return arhiva.ZadanaTocnost(izvor)
}

var glavaDnevnog = []string{"letva", "velicina", "datum", "dan_po", "vrijednost", "izvor", "vrsta", "tocnost", "kakvoca"}

// upitDnevnog: spojeni dnevni niz, s tim daje li izvor vrijednost samo s
// datumom i u kojoj zoni, i je li vrijednost dana baš zapis tog niza.
const upitDnevnog = `SELECT s.vrijeme, s.vrijednost, s.izvor, s.vrsta, s.tocnost,
		COALESCE(n.po_danu, -1), COALESCE(n.zona, ''),
		CASE WHEN n.id IS NULL THEN 0 ELSE EXISTS (SELECT 1 FROM ocitanja o WHERE o.niz = n.id
			AND o.vrijeme BETWEEN s.vrijeme AND s.vrijeme + 86399 AND o.vrijednost = s.vrijednost) END
	FROM spoj s
	LEFT JOIN nizovi n ON n.letva = s.letva AND n.velicina = s.velicina AND n.izvor = s.izvor AND n.vrsta = s.vrsta
	WHERE s.letva = ? AND s.velicina = ? AND s.korak = 'dnevni' ORDER BY s.vrijeme`

func (s *slaganje) dnevni(p *pisac) error {
	for _, l := range s.izvezene {
		for _, vel := range redVelicina(s.velicine[l]) {
			if err := s.redovi(upitDnevnog, func(r *sql.Rows) error { return s.dnevniRedak(p, r, l, vel) }, l, vel); err != nil {
				return fmt.Errorf("%s %s: %w", l, vel, err)
			}
		}
	}
	return nil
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
