package analiza

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/prognoza"
)

// Označena kriva vrijednost ne izlazi nikamo (Odluke (19. 12. 2026.)), pa
// ni u paket. Gradnja arhive izdvaja sate u kvaru po popisima kvarova, ali
// redak upisan poslije zadnje gradnje ona još nije vidjela. Zato paket
// sam čita oba popisa i preskače svaki zapis koji pogađaju. Razdoblja kvara
// stoje u kvarovi.csv.

// kljucNiza su letva i veličina na koje se redak popisa odnosi.
type kljucNiza struct{ letva, velicina string }

// satNiza je sat (u unix satima) izostavljen iz satnog niza letve.
type satNiza struct {
	letva, velicina string
	sat             int64
}

// danNiza je UTC dan u nizu letve u kojem je iz satnog niza izostavljen bar
// jedan sat.
type danNiza struct {
	letva, velicina string
	dan             int64
}

// ucitajKvarove čita ručni popis kvarova i popis koji piše program.
func (s *slaganje) ucitajKvarove() error {
	rucni, err := rucniSNapomenom(s.u.Stablo)
	if err != nil {
		return err
	}
	programa, err := arhiva.CitajKvarovePrograma(s.u.Stablo)
	if err != nil {
		return err
	}
	s.rucni, s.programa = rucni, programa
	for _, k := range slices.Concat(rucni, programa) {
		kljuc := kljucNiza{k.Letva, k.Velicina}
		s.poNizu[kljuc] = append(s.poNizu[kljuc], k)
	}
	return nil
}

// satUKvaru javlja pogađa li koji redak popisa za letvu i veličinu zapis
// izvora u satu t s vrijednošću v.
func (s *slaganje) satUKvaru(letva, vel, izvor string, t int64, v float64) bool {
	trenutak := time.Unix(t, 0)
	return slices.ContainsFunc(s.poNizu[kljucNiza{letva, vel}], func(k arhiva.KvarPrograma) bool {
		return k.PogadaSpoj(izvor, trenutak, v)
	})
}

// oznaciSateUKvaru prođe satni niz koji popis kvarova pogađa i bilježi dane
// s izostavljenim satom, da i izvedeni dnevni srednjak tog dana otpadne.
// Satni niz letava to radi sam (satni); ovo treba nizu koji ne ide u
// satni.csv.gz, kao nizu točke.
func (s *slaganje) oznaciSateUKvaru(letva, vel string) error {
	if len(s.poNizu[kljucNiza{letva, vel}]) == 0 {
		return nil
	}
	return s.redovi(upitSatnog, func(r *sql.Rows) error {
		var t int64
		var v, toc float64
		var izvor string
		err := r.Scan(&t, &v, &izvor, &toc)
		if err == nil && s.satUKvaru(letva, vel, izvor, t, v) {
			s.izostaviSat(letva, vel, t)
		}
		return err
	}, letva, vel)
}

// izostaviSat bilježi dan zapisa izostavljenog iz satnog niza i sate kojima
// ga pravilo modela smije dati (prognoza.SatiZaOcitanje).
func (s *slaganje) izostaviSat(letva, vel string, t int64) {
	s.kvarniDani[danNiza{letva, vel, arhiva.PocetakDana(t)}] = true
	s.izostaviSate(kljucNiza{letva, vel}, prognoza.SatiZaOcitanje(t)...)
}

// izostaviSate bilježi sate izostavljene iz niza.
func (s *slaganje) izostaviSate(k kljucNiza, sati ...int64) {
	for _, h := range sati {
		s.satiKvara[satNiza{k.letva, k.velicina, h}] = true
	}
}

// sijeceNiz javlja siječe li razdoblje od–do (unix sekunde, s rubovima) koji
// redak popisa s vremenom za niz, bilo kojeg izvora. Redak koji vrijedi samo
// za raspon vrijednosti dira niz kroz zapise koje pogađa, ne kroz vrijeme.
func (s *slaganje) sijeceNiz(k kljucNiza, od, do int64) bool {
	return slices.ContainsFunc(s.poNizu[k], func(r arhiva.KvarPrograma) bool { return sijece(r, od, do) })
}

// satiUKvaru javlja je li iz niza izostavljen koji sat od–do (unix sati, s
// rubovima).
func (s *slaganje) satiUKvaru(k kljucNiza, od, do int64) bool {
	for h := od; h <= do; h++ {
		if s.satiKvara[satNiza{k.letva, k.velicina, h}] {
			return true
		}
	}
	return false
}

// Satni zapis kišomjera arhiva drži na kraju sata koji je izmjerio, a
// dnevni zbroj dana D u ponoć UTC na početku dana D (kisomjeri.Ulozi: dan
// prije kraja 24-satnog razdoblja, ili dan oba 12-satna; izvedeni zbroj iz
// satnog: PocetakDana). Dnevni zbroj, 24-satni koji završava D+1 ujutro ili
// dva 12-satna od D−1 u 18 h, model razdijeli na sate tog razdoblja
// (kisomjeri.razdijeli). Arhiva ne pamti kad je razdoblje počelo, pa kvar
// dnevnog zapisa pokriva sate od D−1 u 12 h do D+1 u 12 h UTC, koji
// pokrivaju sva razdoblja.
const (
	dnevnoKisomjeraPrije   = 12 // sati prije ponoći dana D, UTC
	dnevnoKisomjeraPoslije = 36 // sati poslije ponoći dana D, UTC
)

// upitKisomjera su satni i dnevni zapisi kiše kišomjera.
const upitKisomjera = `SELECT vrijeme, vrijednost, izvor, korak FROM spoj
	WHERE letva = ? AND velicina = 'oborina' AND korak IN ('satni', 'dnevni')`

// oznaciKisomjer bilježi sate kiše kišomjera koje popis kvarova pogađa: sat
// satnog zapisa i sve sate na koje je razdijeljen dnevni zbroj.
func (s *slaganje) oznaciKisomjer(kod string) error {
	k := kljucNiza{kod, "oborina"}
	if len(s.poNizu[k]) == 0 {
		return nil
	}
	return s.redovi(upitKisomjera, func(r *sql.Rows) error {
		var t int64
		var v float64
		var izvor, korak string
		err := r.Scan(&t, &v, &izvor, &korak)
		if err == nil && s.zapisKiseUKvaru(k, izvor, t, v, korak) {
			s.izostaviSateKise(k, t, korak)
		}
		return err
	}, kod)
}

// zapisKiseUKvaru javlja dira li popis kvarova zapis kiše kišomjera: redak
// koji pogađa trenutak zapisa, a dnevni zbroj, koji je kiša cijelog
// razdoblja, i redak s vremenom koji siječe koji sat razdoblja.
func (s *slaganje) zapisKiseUKvaru(k kljucNiza, izvor string, t int64, v float64, korak string) bool {
	if s.satUKvaru(k.letva, k.velicina, izvor, t, v) {
		return true
	}
	if korak != "dnevni" {
		return false
	}
	od := satDolje(t)
	return slices.ContainsFunc(s.poNizu[k], func(r arhiva.KvarPrograma) bool {
		return r.Izvor == izvor && sijece(r, (od-dnevnoKisomjeraPrije-1)*3600+1, (od+dnevnoKisomjeraPoslije)*3600)
	})
}

// izostaviSateKise bilježi sate na koje je zapis kiše razdijeljen.
func (s *slaganje) izostaviSateKise(k kljucNiza, t int64, korak string) {
	od, do := satDolje(t), satDolje(t)
	if korak == "dnevni" {
		od, do = od-dnevnoKisomjeraPrije, od+dnevnoKisomjeraPoslije
	}
	for h := od; h <= do; h++ {
		s.izostaviSate(k, h)
	}
}

// satDolje je sat (od epohe) u kojem je sekunda t, i prije 1970.
func satDolje(t int64) int64 {
	h := t / 3600
	if t%3600 < 0 {
		h--
	}
	return h
}

// sijece javlja siječe li redak popisa s vremenom razdoblje od–do (unix
// sekunde, s rubovima). Redak bez početka vrijedi od uvijek, a bez kraja
// traje.
func sijece(r arhiva.KvarPrograma, od, do int64) bool {
	if r.Najmanje != nil || r.Najvise != nil {
		return false
	}
	return (r.Od.IsZero() || r.Od.Unix() <= do) && (r.Do == nil || r.Do.Unix() >= od)
}

// danUKvaru javlja dira li kvar dnevnu vrijednost. Vrijednost koja je zapis
// niza samog izvora otpada kao u gradnji: kad redak popisa pogađa izvor u
// trenutku zapisa (vrijednost sa samim datumom ima ponoć UTC). Srednjak
// koji je gradnja izvela iz satnog niza nosi izvor zadnjeg sata, pa otpada
// kad je iz satnog niza izostavljen ijedan sat tog dana. Zapisa nema
// (zapis.Valid je false) kad je vrijednost izvedena.
func (s *slaganje) danUKvaru(letva, vel, izvor string, dan int64, v float64, zapis sql.NullInt64) bool {
	if zapis.Valid {
		return s.satUKvaru(letva, vel, izvor, zapis.Int64, v)
	}
	return s.kvarniDani[danNiza{letva, vel, dan}]
}

// rucniSNapomenom je ručni popis kvarova s cijelom napomenom. Operater u
// napomenu smije upisati točku-zarez; gradnja čita samo prvi dio, a paket
// spaja sve od osmog stupca nadalje, kao izvoz za rad o modelu.
func rucniSNapomenom(koren string) ([]arhiva.KvarPrograma, error) {
	napomene, err := napomeneRucnih(filepath.Join(koren, "kvarovi.csv"))
	if err != nil {
		return nil, err
	}
	rucni, err := arhiva.CitajRucneKvarove(koren)
	if err != nil {
		return nil, err
	}
	return rucni, spojiNapomene(rucni, napomene)
}

// spojiNapomene upiše napomene retcima istim redom; različit broj znači da
// se popis promijenio između dvaju čitanja.
func spojiNapomene(rucni []arhiva.KvarPrograma, napomene []string) error {
	if len(napomene) != len(rucni) {
		return errors.New("kvarovi.csv se promijenio dok se čitao; složi paket ponovno")
	}
	for i := range rucni {
		rucni[i].Napomena = napomene[i]
	}
	return nil
}

// napomeneRucnih čita napomene ručnog popisa istim redom kojim gradnja čita
// retke: bez glave i bez praznih redaka. Bez popisa napomena nema.
func napomeneRucnih(put string) ([]string, error) {
	sve, err := citajCSV(put)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("kvarovi.csv: %w", err)
	}
	var out []string
	for i, r := range sve {
		if i > 0 && strings.TrimSpace(strings.Join(r, "")) != "" {
			out = append(out, napomenaRetka(r))
		}
	}
	return out, nil
}

// napomenaRetka je sve od osmog stupca nadalje, spojeno točkom-zarezom.
func napomenaRetka(r []string) string {
	if len(r) <= 7 {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(strings.Join(r[7:], ";")), ";")
}

// citajCSV čita datoteku stabla odvojenu točkom-zarezom, s retcima različite
// duljine.
func citajCSV(put string) ([][]string, error) {
	b, err := os.ReadFile(put)
	if err != nil {
		return nil, err
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma, cr.FieldsPerRecord = ';', -1
	return cr.ReadAll()
}
