package svjeza

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/trajno"
)

// Popis ručnih očitanja koja je svježa upisala u stablo (Odluke
// (19. 12. 2026.)). Stoji u korijenu stabla, a ne u bazi čvora: opisuje
// stablo, pa s preslikanim stablom ide i on. Lokalan je i ne putuje ni
// razmjenom ni paketom.

// datotekaRucnih je ime popisa u korijenu stabla.
const datotekaRucnih = "svjeza-rucna.csv"

// glavaRucnih je prvi redak popisa.
const glavaRucnih = "letva;vrijeme_utc;vodostaj_cm"

// popisRucnih su upisana ručna očitanja po letvi i trenutku (Unix sekunde).
type popisRucnih map[string]map[int64]float64

// citajPopisRucnih čita popis upisanih. Kad ga nema ili se ne da pročitati,
// popis je prazan: svježa tada samo dopunjuje i ne miče ništa, kao prvi put.
// Popis koji se ne da razumjeti preimenuje se u <ime>.ostecen, da ostane za
// pregled.
func citajPopisRucnih(koren string) popisRucnih {
	put := filepath.Join(koren, datotekaRucnih)
	b, err := os.ReadFile(put)
	if err != nil {
		return popisRucnih{}
	}
	p, err := razumiPopisRucnih(string(b))
	if err != nil {
		_ = os.Rename(put, put+".ostecen") // kad ne uspije, idući upis ionako zamijeni oštećen popis
		return popisRucnih{}
	}
	return p
}

// razumiPopisRucnih čita sadržaj popisa; svaki redak mora biti ispravan.
func razumiPopisRucnih(s string) (popisRucnih, error) {
	redci := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if redci[0] != glavaRucnih {
		return nil, fmt.Errorf("glava popisa je %q", redci[0])
	}
	p := popisRucnih{}
	for i, r := range redci[1:] {
		if err := p.dodajRedak(r); err != nil {
			return nil, fmt.Errorf("redak %d: %w", i+2, err)
		}
	}
	return p, nil
}

// dodajRedak doda u popis jedan redak „letva;vrijeme;vrijednost”.
func (p popisRucnih) dodajRedak(r string) error {
	d := strings.Split(r, ";")
	if len(d) != 3 || d[0] == "" {
		return fmt.Errorf("%q nije letva, vrijeme i vrijednost", r)
	}
	kad, err := time.Parse(time.RFC3339, d[1])
	if err != nil {
		return err
	}
	v, err := strconv.ParseFloat(d[2], 64)
	if err != nil {
		return err
	}
	p.upisi(d[0], kad.Unix(), v)
	return nil
}

// upisi zabilježi ručno očitanje letve kao upisano.
func (p popisRucnih) upisi(letva string, t int64, v float64) {
	if p[letva] == nil {
		p[letva] = map[int64]float64{}
	}
	p[letva][t] = v
}

// zapisi spremi popis u korijen stabla, cijeli i odjednom (trajno.Zapisi),
// letve i trenutke redom.
func (p popisRucnih) zapisi(koren string) error {
	var b strings.Builder
	b.WriteString(glavaRucnih + "\n")
	for _, letva := range slices.Sorted(maps.Keys(p)) {
		for _, t := range slices.Sorted(maps.Keys(p[letva])) {
			fmt.Fprintf(&b, "%s;%s;%s\n", letva, time.Unix(t, 0).UTC().Format(time.RFC3339),
				strconv.FormatFloat(p[letva][t], 'f', -1, 64))
		}
	}
	return trajno.Zapisi(filepath.Join(koren, datotekaRucnih), []byte(b.String()), 0o644)
}
