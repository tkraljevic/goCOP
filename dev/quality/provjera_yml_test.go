package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// poslovi dijeli workflow na poslove: ime posla (redak s dva razmaka i
// dvotočkom ispod jobs:) i njegov tekst
func poslovi(t *testing.T, yml string) map[string]string {
	t.Helper()
	_, iza, ok := strings.Cut(yml, "\njobs:\n")
	if !ok {
		t.Fatal("workflow nema jobs:")
	}
	out := map[string]string{}
	ime := ""
	posao := regexp.MustCompile(`^  ([a-z][a-z0-9-]*):\s*$`)
	for _, r := range strings.Split(iza, "\n") {
		if m := posao.FindStringSubmatch(r); m != nil {
			ime = m[1]
			continue
		}
		if ime != "" {
			out[ime] += r + "\n"
		}
	}
	return out
}

// Race je na GitHubu u zasebnim poslovima, pa brisanje stavke matrice ili
// ovisnosti zbirnog posla ne bi javilo ništa do tjednog punog racea. Test
// zato čita provjera.yml: matrica race ima točno race-ostali i
// race-prognoza i pokreće make quality-race s tim dijelom, posao testovi
// mjeri samo coverage, a gotovo ovisi o testovi i race i pada kad
// ijedan nije prošao.
func TestProvjeraImaRaceIGotovo(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "provjera.yml"))
	if err != nil {
		t.Fatal(err)
	}
	p := poslovi(t, string(b))
	race, gotovo, testovi := p["race"], p["gotovo"], p["testovi"]
	if want := "dio: [" + testoviRaceOstali + ", " + testoviRacePrognoza + "]"; !strings.Contains(race, want) {
		t.Errorf("matrica posla race nije %q:\n%s", want, race)
	}
	if !strings.Contains(race, "make quality-race RACE_DIO=${{ matrix.dio }}") {
		t.Errorf("posao race ne pokreće make quality-race s dijelom iz matrice:\n%s", race)
	}
	if !strings.Contains(testovi, "QUALITY_TESTOVI=coverage") {
		t.Errorf("posao testovi ne mjeri coverage bez racea:\n%s", testovi)
	}
	for _, dio := range []string{"needs: [testovi, race]", "if: always()", "needs.*.result", `!= "success"`, "exit 1"} {
		if !strings.Contains(gotovo, dio) {
			t.Errorf("posao gotovo nema %q:\n%s", dio, gotovo)
		}
	}
}
