package arhiva

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Brojevi su izmišljeni.

// Nalaz pregleda #1117: dva popisa izdvajaju iste izdane sate kad se do
// trenutka izdavanja poklapaju zapisi koje odvajaju. Produljenje iza toga,
// redak koji počinje kasnije i redak za niz kvara ne mijenjaju izdane sate,
// a produljenje unatrag, raspon koji pogodi drugi zapis i redak bez
// početka mijenjaju.
func TestIstiIzdvojeni(t *testing.T) {
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 100, 101, 102, 103, 104, 105)
	pisiNiz(t, koren, "hv-uzivo-kvar", 90, 90)
	redak := func(izvor string, od, do int) KvarPrograma {
		d := satProbe(do)
		return KvarPrograma{Letva: "proba", Izvor: izvor, Velicina: "vodostaj", Od: satProbe(od), Do: &d, Razlog: RazlogOznaka}
	}
	a := []KvarPrograma{redak("hv-uzivo", 1, 2)}
	raspon := func(dolje, gore float64) KvarPrograma {
		r := redak("hv-uzivo", 1, 2)
		r.Najmanje, r.Najvise = &dolje, &gore
		return r
	}
	bezPocetka := redak("hv-uzivo", 0, 2)
	bezPocetka.Od = time.Time{}
	for _, c := range []struct {
		ime  string
		b    []KvarPrograma
		do   int
		isti bool
	}{
		{"isti retci", a, 4, true},
		{"produljen iza izdanih", []KvarPrograma{redak("hv-uzivo", 1, 5)}, 2, true},
		{"produljen u izdane", []KvarPrograma{redak("hv-uzivo", 1, 5)}, 4, false},
		{"počinje ranije", []KvarPrograma{redak("hv-uzivo", 0, 2)}, 4, false},
		{"raspon bez novog zapisa", []KvarPrograma{raspon(100, 200)}, 4, true},
		{"raspon pusti zapis", []KvarPrograma{raspon(101.5, 200)}, 4, false},
		{"redak iza izdanih", append([]KvarPrograma{redak("hv-uzivo", 4, 5)}, a...), 3, true},
		{"redak za niz kvara", append([]KvarPrograma{redak("hv-uzivo-kvar", 0, 1)}, a...), 4, true},
		{"redak druge veličine", append([]KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "protok", Od: satProbe(0), Razlog: RazlogOznaka}}, a...), 4, true},
		{"bez početka", []KvarPrograma{bezPocetka}, 4, false},
		{"bez redaka", nil, 4, false},
	} {
		if isti, err := IstiIzdvojeni(koren, "proba", a, c.b, satProbe(c.do)); err != nil || isti != c.isti {
			t.Errorf("%s: %t %v", c.ime, isti, err)
		}
	}
	if isti, err := IstiIzdvojeni(koren, "proba", nil, nil, satProbe(4)); err != nil || !isti {
		t.Errorf("dva prazna popisa: %t %v", isti, err)
	}
}

func TestIstiIzdvojeniGreske(t *testing.T) {
	if _, err := IstiIzdvojeni(filepath.Join(t.TempDir(), "nema"), "proba", nil, nil, satProbe(1)); err == nil {
		t.Error("stablo kojeg nema prošlo je bez greške")
	}
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 100)
	put := filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2025.csv")
	if err := os.WriteFile(put, []byte("vrijeme;vrijednost\nnije vrijeme;91\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := []KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0)}}
	if _, err := IstiIzdvojeni(koren, "proba", r, nil, satProbe(1)); err == nil {
		t.Error("nečitljiv niz prošao je bez greške")
	}
}
