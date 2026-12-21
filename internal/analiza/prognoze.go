package analiza

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gocop/internal/prognoza"
)

// pocetakIzdanih je prvi dan zapisanih živih izdanja satnog lanca, kao u
// izvozu za rad o modelu.
var pocetakIzdanih = time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC)

// datotekePrognoza su datoteke iz snimke baze prognoza.
func datotekePrognoza(s *slaganje) []datoteka {
	return []datoteka{
		{"izdane.csv.gz", glavaIzdanih, s.izdane},
		{"dnevne_izdane.csv", glavaDnevnihIzdanih, s.dnevneIzdane},
		{"kisa_izdanja.csv", glavaKiseIzdanja, s.kisaIzdanja},
		{"promasaji.csv", glavaPromasaja, s.promasaji},
		{"model_lanac.csv", glavaModelaLanca, s.modelLanca},
	}
}

// izmjereno je satni niz letve na puni sat, kako ga čita model, bez
// očitanja koja pogađa popis kvarova. Zadnji je zadnji sat niza: poslije
// njega nema izmjerenog, pa ni premošćivanja.
type izmjereno struct {
	kljuc  kljucNiza
	sati   map[int64]float64
	niz    prognoza.Niz
	zadnji int64
}

// izmjereniNiz čita satni niz iz snimke arhive. Prognoze idu redom letava,
// pa se pamti samo zadnji niz.
func (s *slaganje) izmjereniNiz(letva, vel string) (*izmjereno, error) {
	k := kljucNiza{letva, vel}
	if s.mj != nil && s.mj.kljuc == k {
		return s.mj, nil
	}
	ocitanja := map[int64]float64{}
	err := s.redovi(upitSatnog, func(r *sql.Rows) error {
		var t int64
		var v, toc float64
		var izvor string
		err := r.Scan(&t, &v, &izvor, &toc)
		if err == nil && !s.satUKvaru(letva, vel, izvor, t, v) {
			ocitanja[t] = v
		}
		return err
	}, letva, vel)
	if err != nil {
		return nil, fmt.Errorf("izmjereno %s %s: %w", letva, vel, err)
	}
	m := &izmjereno{kljuc: k, sati: prognoza.SatiOcitanja(ocitanja)}
	m.niz = prognoza.NoviNiz(m.sati)
	if n := len(m.niz.Sati); n > 0 {
		m.zadnji = m.niz.Sati[n-1]
	}
	s.mj = m
	return m, nil
}

// srednjak24h je srednjak 24 sata koji završavaju u satu cilj, s
// premošćenim rupama, kad ih ima barem 18. Prozor koji siječe kraj niza
// ostaje prazan: srednjak samo dijela dana bio bi pristran.
func (m *izmjereno) srednjak24h(cilj int64) string {
	var zbroj float64
	k := 0
	for t := cilj - 23; t <= cilj; t++ {
		if v, ima := m.niz.U(t); ima {
			zbroj += v
			k++
		}
	}
	if k < 18 || cilj > m.zadnji {
		return ""
	}
	return broj(zbroj / float64(k))
}

func (s *slaganje) redoviPrognoza(upit string, fn func(*sql.Rows) error, args ...any) error {
	return s.redoviIz(s.pq, upit, fn, args...)
}

var glavaIzdanih = []string{"izdano_utc", "letva", "velicina", "ciljni_utc", "doseg_h", "prognoza", "dolje", "gore",
	"model", "izmjereno", "iz_krivulje", "izvan", "inacica", "prenesena"}

// upitIzdanih: izdane satne prognoze satnog lanca, uz vrijeme namještanja
// lanca iz zadnje verzije izdanja i inačicu računa letve.
const upitIzdanih = `WITH z AS (SELECT izdano, model FROM izdanja i
		WHERE verzija = (SELECT max(verzija) FROM izdanja j WHERE j.izdano = i.izdano))
	SELECT d.letva, d.velicina, d.izdano, d.ciljni, d.vrijednost, d.dolje, d.gore, COALESCE(z.model, ''),
		COALESCE(d.racunata, 0), COALESCE(d.izvan, 0), COALESCE(b.inacica, 0)
	FROM izdane d
	LEFT JOIN z ON z.izdano = d.izdano
	LEFT JOIN izbor b ON b.izdano = d.izdano AND b.letva = d.letva
	WHERE d.model = ? AND d.izdano >= ? AND d.ciljni > d.izdano
	ORDER BY d.letva, d.velicina, d.izdano, d.ciljni`

func (s *slaganje) izdane(p *pisac) error {
	prenesena := map[string]bool{}
	for _, l := range prognoza.PreneseneLetve {
		prenesena[l.Letva] = true
	}
	return s.redoviPrognoza(upitIzdanih, func(r *sql.Rows) error { return s.izdana(p, r, prenesena) },
		prognoza.ModelLanac, pocetakIzdanih.Unix()/3600)
}

func (s *slaganje) izdana(p *pisac, r *sql.Rows, prenesena map[string]bool) error {
	var l, vel, model string
	var izd, cilj int64
	var v float64
	var dolje, gore sql.NullFloat64
	var rac, izvan, inac int
	if err := r.Scan(&l, &vel, &izd, &cilj, &v, &dolje, &gore, &model, &rac, &izvan, &inac); err != nil {
		return err
	}
	m, err := s.izmjereniNiz(l, vel)
	if err != nil {
		return err
	}
	izm := ""
	if x, ima := m.sati[cilj]; ima {
		izm = broj(x)
	}
	p.red(utc(izd*3600), l, vel, utc(cilj*3600), strconv.FormatInt(cilj-izd, 10), broj(v), nbroj(dolje), nbroj(gore),
		rfcUUTC(model), izm, logicki(rac != 0), logicki(izvan != 0), strconv.Itoa(inac), logicki(prenesena[l]))
	return nil
}

var glavaDnevnihIzdanih = []string{"izdano_utc", "letva", "dan", "ciljni_utc", "prognoza", "dolje", "gore", "model",
	"izmjereno_24h", "protok", "protok_dolje", "protok_gore"}

const upitDnevnihIzdanih = `SELECT letva, izdano, dan, ciljni, vrijednost, dolje, gore, COALESCE(model, ''),
		protok, protok_dolje, protok_gore
	FROM dnevne ORDER BY letva, izdano, dan`

func (s *slaganje) dnevneIzdane(p *pisac) error {
	return s.redoviPrognoza(upitDnevnihIzdanih, func(r *sql.Rows) error { return s.dnevnaIzdana(p, r) })
}

func (s *slaganje) dnevnaIzdana(p *pisac, r *sql.Rows) error {
	var l, model string
	var izd, cilj int64
	var dan int
	var v float64
	var dolje, gore, q, qd, qg sql.NullFloat64
	if err := r.Scan(&l, &izd, &dan, &cilj, &v, &dolje, &gore, &model, &q, &qd, &qg); err != nil {
		return err
	}
	m, err := s.izmjereniNiz(l, "vodostaj")
	if err != nil {
		return err
	}
	p.red(utc(izd*3600), l, strconv.Itoa(dan), utc(cilj*3600), broj(v), nbroj(dolje), nbroj(gore), model,
		m.srednjak24h(cilj), nbroj(q), nbroj(qd), nbroj(qg))
	return nil
}

var glavaKiseIzdanja = []string{"izdano_utc", "sliv", "dan", "mm"}

// upitKiseIzdanja: kiša koju je izdanje koristilo, iz zadnje verzije izdanja.
const upitKiseIzdanja = `SELECT k.izdano, k.sliv, k.dan, k.mm FROM kisa_izdanja k
	JOIN (SELECT izdano, max(verzija) v FROM izdanja GROUP BY izdano) m ON m.izdano = k.izdano AND m.v = k.verzija
	ORDER BY k.izdano, k.sliv, k.dan`

func (s *slaganje) kisaIzdanja(p *pisac) error {
	return s.redoviPrognoza(upitKiseIzdanja, func(r *sql.Rows) error {
		var izd int64
		var sliv string
		var dan int
		var mm sql.NullFloat64
		err := r.Scan(&izd, &sliv, &dan, &mm)
		p.red(utc(izd*3600), strings.TrimPrefix(sliv, prognoza.OborinaKljuc("")), strconv.Itoa(dan), nbroj(mm))
		return err
	})
}

var glavaPromasaja = []string{"letva", "velicina", "doseg_h", "pomak", "rasap", "postojanost", "slucaja", "mjereno"}

// upitPromasaja: ishod provjere unatrag po letvi i dosegu.
const upitPromasaja = `SELECT letva, velicina, doseg_h, pomak, rasap, postojanost, slucaja, COALESCE(mjereno, '')
	FROM promasaji ORDER BY letva, velicina, doseg_h`

func (s *slaganje) promasaji(p *pisac) error {
	return s.redoviPrognoza(upitPromasaja, func(r *sql.Rows) error {
		var l, vel, mjereno string
		var doseg, slucaja int
		var pomak, rasap, postojanost sql.NullFloat64
		err := r.Scan(&l, &vel, &doseg, &pomak, &rasap, &postojanost, &slucaja, &mjereno)
		p.red(l, vel, strconv.Itoa(doseg), nbroj(pomak), nbroj(rasap), nbroj(postojanost), strconv.Itoa(slucaja), mjereno)
		return err
	})
}

var glavaModelaLanca = []string{"letva", "inacica", "pojas_od", "pojas_do", "uzvodna", "pomak_h", "sirina_h", "nagib",
	"odsjecak", "rasap", "velicina", "redni", "uz_velicina", "r", "sati", "nepovezan", "namjesteno_utc"}

// upitModelaLanca: naučeni satni lanac, pojas po pojas s ulazima.
const upitModelaLanca = `SELECT p.letva, p.inacica, p.pojas_od, p.pojas_do, u.uzvodna, u.pomak_h, u.sirina_h, u.nagib,
		p.odsjecak, p.rasap, p.velicina, u.redni, u.uz_velicina, p.r, p.sati, p.nepovezan, p.namjesteno
	FROM pojasi p JOIN ulazi u USING (letva, velicina, inacica, pojas_od)
	ORDER BY p.letva, p.velicina, p.inacica, p.pojas_od, u.redni`

func (s *slaganje) modelLanca(p *pisac) error {
	return s.redoviPrognoza(upitModelaLanca, func(r *sql.Rows) error {
		var l, uzvodna, vel, uzVel, namjesteno string
		var inacica, redni, sati, nepovezan int
		var od, do, pomak, sirina, nagib, odsjecak, rasap, rr sql.NullFloat64
		err := r.Scan(&l, &inacica, &od, &do, &uzvodna, &pomak, &sirina, &nagib, &odsjecak, &rasap, &vel, &redni, &uzVel,
			&rr, &sati, &nepovezan, &namjesteno)
		p.red(l, strconv.Itoa(inacica), nbroj(od), nbroj(do), uzvodna, nbroj(pomak), nbroj(sirina), nbroj(nagib),
			nbroj(odsjecak), nbroj(rasap), vel, strconv.Itoa(redni), uzVel, nbroj(rr), strconv.Itoa(sati),
			logicki(nepovezan != 0), rfcUUTC(namjesteno))
		return err
	})
}
