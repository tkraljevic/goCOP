package analiza

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
)

var glavaIzvora = []string{"izvor", "tocnost", "red", "ukljucen", "kakvoca", "licenca", "postavka", "u_izvozu", "napomena"}

// izvori je tablica izvora arhive ovog računala, s kakvoćom, licencom i
// time je li postavka zadana. Preračun kojeg u tablici nema, a ušao je u
// izvoz, dodaje se na kraj.
func (s *slaganje) izvori(p *pisac) error {
	zadani := map[string]arhiva.Izvor{}
	for _, z := range arhiva.ZadaniIzvori() {
		zadani[z.Naziv] = z
	}
	upisani := map[string]bool{}
	err := s.redovi(`SELECT naziv, tocnost, red, ukljucen, napomena FROM izvori ORDER BY naziv`, func(r *sql.Rows) error {
		var i arhiva.Izvor
		if err := r.Scan(&i.Naziv, &i.Tocnost, &i.Red, &i.Ukljucen, &i.Napomena); err != nil {
			return err
		}
		p.red(i.Naziv, broj(i.Tocnost), strconv.Itoa(i.Red), logicki(i.Ukljucen), kakvoca(i.Naziv, ""), licenca(i.Naziv),
			postavka(i, zadani), logicki(s.uIzvozu[i.Naziv]), napomenaIzvora(i))
		upisani[i.Naziv] = true
		return nil
	})
	for _, n := range slices.Sorted(maps.Keys(s.uIzvozu)) {
		if !upisani[n] && arhiva.JePreracun(n) {
			p.red(n, broj(arhiva.ZadanaTocnost(n)), "", "FALSE", kakvoca(n, ""), licenca(n),
				"nije u tablici: preračun ulazi u spoj na kraju, samo gdje mjerenja nema, sa zadanom točnošću",
				"TRUE", "preračun s druge letve")
		}
	}
	return err
}

// postavka kaže odakle su točnost, red i uključenost izvora.
func postavka(i arhiva.Izvor, zadani map[string]arhiva.Izvor) string {
	z, ima := zadani[i.Naziv]
	switch {
	case !ima:
		return "nije među zadanim izvorima programa"
	case z.Tocnost == i.Tocnost && z.Red == i.Red && z.Ukljucen == i.Ukljucen:
		return "zadano u programu"
	}
	return "postavka ovog računala"
}

var glavaKvarova = []string{"letva", "izvor", "velicina", "od_utc", "do_utc", "najmanje", "najvise", "napomena", "popis"}

// kvarovi su retci ručnog popisa kvarova i popisa koji piše program, za
// letve i točke u izvozu. Bez stabla popisa nema.
func (s *slaganje) kvarovi(p *pisac) error {
	s.pisiKvarove(p, s.rucni, "rucni")
	s.pisiKvarove(p, s.programa, "program")
	return nil
}

func (s *slaganje) pisiKvarove(p *pisac, kvarovi []arhiva.KvarPrograma, popis string) {
	for _, k := range kvarovi {
		if s.uPaketu(k.Letva) {
			p.red(k.Letva, k.Izvor, k.Velicina, vrijeme(k.Od), krajKvara(k.Do), pbroj(k.Najmanje), pbroj(k.Najvise),
				jedanRed(k.Napomena), popis)
		}
	}
}

// uPaketu javlja ima li paket niz letve ili točke kiše.
func (s *slaganje) uPaketu(letva string) bool { return s.izvezena[letva] || s.ob.letve[letva] }

// krajKvara: oznaka koja još traje nema kraja.
func krajKvara(do *time.Time) string {
	if do == nil {
		return ""
	}
	return vrijeme(*do)
}

var glavaKrivulja = []string{"letva", "krivulja_id", "vrijedi_od", "vrijedi_do", "od_cm", "do_cm", "oblik",
	"p1", "p2", "p3", "p4", "izvor"}

func (s *slaganje) krivulje(p *pisac) error {
	return s.redovi(`SELECT k.letva, k.vrijedi_od, k.vrijedi_do, k.izvor, o.od_cm, o.do_cm, o.oblik, o.p1, o.p2, o.p3, o.p4
		FROM hq_krivulje k JOIN hq_odsjecci o ON o.krivulja = k.id ORDER BY k.letva, k.vrijedi_od, o.od_cm`,
		func(r *sql.Rows) error {
			var letva, od, do, izvor, oblik string
			var odCm, doCm int
			var p1, p2, p3, p4 float64
			if err := r.Scan(&letva, &od, &do, &izvor, &odCm, &doCm, &oblik, &p1, &p2, &p3, &p4); err != nil || !s.izvezena[letva] {
				return err
			}
			p.red(letva, letva+":"+od, od, do, strconv.Itoa(odCm), strconv.Itoa(doCm), cmp.Or(oblik, "polinom"),
				broj(p1), broj(p2), broj(p3), broj(p4), izvor)
			return nil
		})
}

var glavaPromjenaKote = []string{"letva", "datum", "pomak_cm", "izvor", "napomena"}

func (s *slaganje) promjeneKote(p *pisac) error {
	return s.redovi(`SELECT letva, datum, pomak_cm, izvor, napomena FROM promjene_kote ORDER BY letva, datum`,
		func(r *sql.Rows) error {
			var letva, dan, izvor, napomena string
			var pomak int
			if err := r.Scan(&letva, &dan, &pomak, &izvor, &napomena); err != nil || !s.izvezena[letva] {
				return err
			}
			p.red(letva, dan, strconv.Itoa(pomak), izvor, napomena)
			return nil
		})
}

var glavaVodomjerenja = []string{"letva", "datum", "vodostaj_cm", "protok_m3s", "metoda", "srednja_brzina_ms"}

// vodomjerenja su izmjereni protoci iz stabla (mapa hq letve u svakom slivu
// u kojem letva ima mapu), s decimalnom točkom umjesto zareza.
func (s *slaganje) vodomjerenja(p *pisac) error {
	slivovi, err := os.ReadDir(s.u.Stablo)
	if err != nil {
		return err
	}
	for _, l := range s.izvezene {
		for _, sliv := range slivovi {
			if !sliv.IsDir() {
				continue
			}
			if err := vodomjerenjaLetve(p, filepath.Join(s.u.Stablo, sliv.Name(), l, "hq"), l); err != nil {
				return err
			}
		}
	}
	return nil
}

// vodomjerenjaLetve piše datoteke vodomjerenja iz mape hq. Mape nema kad
// letva u tom slivu nema podataka.
func vodomjerenjaLetve(p *pisac, mapa, letva string) error {
	ulazi, err := os.ReadDir(mapa)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for _, u := range ulazi {
		ime := u.Name()
		if !strings.HasPrefix(ime, letva+"_vodomjerenja_") || !strings.HasSuffix(ime, ".csv") {
			continue
		}
		if err := pisiVodomjerenja(p, letva, filepath.Join(mapa, ime)); err != nil {
			return fmt.Errorf("%s: %w", ime, err)
		}
	}
	return nil
}

func pisiVodomjerenja(p *pisac, letva, put string) error {
	sve, err := citajCSV(put)
	if err != nil || len(sve) == 0 {
		return err
	}
	stupci, err := stupciVodomjerenja(sve[0])
	if err != nil {
		return err
	}
	for i, r := range sve[1:] {
		red, err := redVodomjerenja(letva, r, stupci)
		if err != nil {
			return fmt.Errorf("redak %d: %w", i+2, err)
		}
		p.red(red...)
	}
	return nil
}

// poljaVodomjerenja su stupci datoteke vodomjerenja redom kojim idu u paket;
// brojčani su vodostaj, protok i brzina.
var (
	poljaVodomjerenja = []string{"datum", "vodostaj_cm", "protok_m3s", "metoda", "srednja_brzina_ms"}
	brojcanoPolje     = []bool{false, true, true, false, true}
)

// stupciVodomjerenja je mjesto svakog stupca u zaglavlju; stupac kojeg nema
// je greška.
func stupciVodomjerenja(glava []string) ([]int, error) {
	mjesta := map[string]int{}
	for j, ime := range glava {
		mjesta[strings.TrimSpace(strings.TrimPrefix(ime, "\ufeff"))] = j
	}
	out := make([]int, len(poljaVodomjerenja))
	for i, ime := range poljaVodomjerenja {
		j, ima := mjesta[ime]
		if !ima {
			return nil, fmt.Errorf("nema stupca %s", ime)
		}
		out[i] = j
	}
	return out, nil
}

// redVodomjerenja je redak paketa; kratak redak ima prazna polja, a broj koji
// nije broj je greška.
func redVodomjerenja(letva string, r []string, stupci []int) ([]string, error) {
	out := []string{letva}
	for i, j := range stupci {
		v := ""
		if j < len(r) {
			v = strings.TrimSpace(r[j])
		}
		if brojcanoPolje[i] {
			var err error
			if v, err = tocka(v); err != nil {
				return nil, fmt.Errorf("%s: %w", poljaVodomjerenja[i], err)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// tocka je broj iz hrvatskog zapisa s decimalnom točkom; prazno ostaje
// prazno.
func tocka(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	v := decimalnaTocka(s)
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		return "", fmt.Errorf("%q nije broj", s)
	}
	return v, nil
}
