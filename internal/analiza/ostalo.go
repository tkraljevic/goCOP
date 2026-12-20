package analiza

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/csv"
	"fmt"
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
		p.red(i.Naziv, broj(i.Tocnost), strconv.Itoa(i.Red), logicki(i.Ukljucen), kakvoca(i.Naziv), licenca(i.Naziv),
			postavka(i, zadani), logicki(s.uIzvozu[i.Naziv]), jedanRed(i.Napomena))
		upisani[i.Naziv] = true
		return nil
	})
	for _, n := range slices.Sorted(maps.Keys(s.uIzvozu)) {
		if !upisani[n] && arhiva.JePreracun(n) {
			p.red(n, broj(arhiva.ZadanaTocnost(n)), "", "FALSE", kakvoca(n), licenca(n),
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
// letve u izvozu. Bez stabla popisa nema.
func (s *slaganje) kvarovi(p *pisac) error {
	if s.u.Stablo == "" {
		return nil
	}
	rucni, err := arhiva.CitajRucneKvarove(s.u.Stablo)
	if err != nil {
		return err
	}
	programa, err := arhiva.CitajKvarovePrograma(s.u.Stablo)
	if err != nil {
		return err
	}
	s.pisiKvarove(p, rucni, "rucni")
	s.pisiKvarove(p, programa, "program")
	return nil
}

func (s *slaganje) pisiKvarove(p *pisac, kvarovi []arhiva.KvarPrograma, popis string) {
	for _, k := range kvarovi {
		if s.izvezena[k.Letva] {
			p.red(k.Letva, k.Izvor, k.Velicina, vrijeme(k.Od), krajKvara(k.Do), pbroj(k.Najmanje), pbroj(k.Najvise),
				jedanRed(k.Napomena), popis)
		}
	}
}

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
			p.red(letva, dan, strconv.Itoa(pomak), izvor, jedanRed(napomena))
			return nil
		})
}

var glavaVodomjerenja = []string{"letva", "datum", "vodostaj_cm", "protok_m3s", "metoda", "srednja_brzina_ms"}

// vodomjerenja su izmjereni protoci iz stabla (mapa hq svake letve), s
// decimalnom točkom umjesto zareza.
func (s *slaganje) vodomjerenja(p *pisac) error {
	if s.u.Stablo == "" {
		return nil
	}
	slivovi, err := arhiva.Letve(s.u.Stablo)
	if err != nil {
		return err
	}
	for _, l := range s.izvezene {
		datoteke, _ := filepath.Glob(filepath.Join(s.u.Stablo, slivovi[l], l, "hq", l+"_vodomjerenja_*.csv")) // uzorak je ispravan za svaku šifru letve
		for _, d := range datoteke {
			if err := pisiVodomjerenja(p, l, d); err != nil {
				return fmt.Errorf("%s: %w", filepath.Base(d), err)
			}
		}
	}
	return nil
}

func pisiVodomjerenja(p *pisac, letva, put string) error {
	b, err := os.ReadFile(put)
	if err != nil {
		return err
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma, cr.FieldsPerRecord = ';', -1
	sve, err := cr.ReadAll()
	if err != nil || len(sve) == 0 {
		return err
	}
	stupci := map[string]int{}
	for j, ime := range sve[0] {
		stupci[strings.TrimSpace(strings.TrimPrefix(ime, "\ufeff"))] = j
	}
	for _, r := range sve[1:] {
		uzmi := func(ime string) string { return polje(r, stupci, ime) }
		p.red(letva, uzmi("datum"), tocka(uzmi("vodostaj_cm")), tocka(uzmi("protok_m3s")), uzmi("metoda"),
			tocka(uzmi("srednja_brzina_ms")))
	}
	return nil
}

func polje(r []string, stupci map[string]int, ime string) string {
	j, ima := stupci[ime]
	if !ima || j >= len(r) {
		return ""
	}
	return strings.TrimSpace(r[j])
}

func tocka(s string) string { return strings.ReplaceAll(s, ",", ".") }
