package analiza

import (
	"bytes"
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
)

// Označena kriva vrijednost ne izlazi nikamo (Odluke (19. 12. 2026.)), pa
// ni u paket. Gradnja arhive izdvaja sate u kvaru po popisima kvarova, ali
// redak upisan poslije zadnje gradnje ona još nije vidjela. Zato paket
// sam čita oba popisa i preskače svaki zapis koji pogađaju. Razdoblja kvara
// stoje u kvarovi.csv.

// kljucNiza su letva i veličina na koje se redak popisa odnosi.
type kljucNiza struct{ letva, velicina string }

// danNiza je UTC dan izvora u nizu letve u kojem je izostavljen bar jedan sat;
// prazan izvor znači bilo koji izvor.
type danNiza struct {
	letva, velicina, izvor string
	dan                    int64
}

// ucitajKvarove čita ručni popis kvarova i popis koji piše program. Bez
// stabla popisa nema.
func (s *slaganje) ucitajKvarove() error {
	if s.u.Stablo == "" {
		return nil
	}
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
		return k.Pogada(izvor, trenutak, v)
	})
}

// izostaviSat bilježi sat izostavljen iz satnog niza: dan tog izvora i dan
// bilo kojeg izvora.
func (s *slaganje) izostaviSat(letva, vel, izvor string, t int64) {
	dan := pocetakDana(t)
	s.kvarniDani[danNiza{letva, vel, izvor, dan}] = true
	s.kvarniDani[danNiza{letva, vel, "", dan}] = true
}

// danUKvaru javlja dira li kvar dnevnu vrijednost izvora. Srednjak koji je
// gradnja izvela iz satnog niza nosi izvor zadnjeg sata, pa otpada kad je
// izostavljen ijedan sat tog dana; vrijednost iz niza samog izvora otpada
// kad je izostavljen sat istog izvora. Otpada i kad redak popisa pogađa
// izvor u tom danu (vrijednost dana u rasponu retka).
func (s *slaganje) danUKvaru(letva, vel, izvor string, dan int64, v float64, izNiza bool) bool {
	if s.kvarniDani[danNiza{letva, vel, izvor, dan}] || !izNiza && s.kvarniDani[danNiza{letva, vel, "", dan}] {
		return true
	}
	return slices.ContainsFunc(s.poNizu[kljucNiza{letva, vel}], func(k arhiva.KvarPrograma) bool {
		return pogadaDan(k, izvor, dan, v)
	})
}

// pogadaDan: redak pogađa izvor u prvom trenutku dana koji je u retku.
func pogadaDan(k arhiva.KvarPrograma, izvor string, dan int64, v float64) bool {
	t := time.Unix(dan, 0)
	if k.Od.After(t) {
		t = k.Od
	}
	return t.Unix() < dan+sekundiDana && k.Pogada(izvor, t, v)
}

const sekundiDana = 86400

// pocetakDana je početak UTC dana kojem trenutak pripada, i prije 1970.
func pocetakDana(t int64) int64 { return t - ((t%sekundiDana)+sekundiDana)%sekundiDana }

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
