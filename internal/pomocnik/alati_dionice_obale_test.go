package pomocnik

import (
	"errors"
	"testing"

	"gocop/internal/models"
)

// Obala dionice skuplja se iz poddionica; oznaka može biti i mala slova
func TestObaleDionice(t *testing.T) {
	for _, s := range []struct {
		obale []string
		zelim string
	}{
		{[]string{"L", "d"}, "obje obale"}, {[]string{"LD"}, "obje obale"}, {[]string{"l"}, "lijeva obala"},
		{[]string{"D", "D"}, "desna obala"}, {[]string{""}, ""}, {nil, ""},
	} {
		var d models.Section
		for _, o := range s.obale {
			d.Parts = append(d.Parts, models.SectionPart{Bank: o})
		}
		if got := obaleDionice(d); got != s.zelim {
			t.Errorf("%v: %q, želim %q", s.obale, got, s.zelim)
		}
	}
}

// Traženje po osnovi riječi i po području vraća grešku popisa dionica
func TestDionicePoOsnoviGreska(t *testing.T) {
	iz := izvoriIz(lazniRegistri{popisDio: errIzmisljena}, lazneVidljivosti{}, ustrojGreska{})
	if _, _, err := iz.dionicePoOsnovi("P", 0, "Brdskoj"); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška %v", err)
	}
	if _, err := iz.dionicePoPodrucju("P", 0, "Ravnica"); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška po području %v", err)
	}
}
