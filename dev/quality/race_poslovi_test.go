package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Svaki test prognoze ide u točno jedan dio: novi test završi u zadnjem
// dijelu, a ime s popisa dijelova koje više ne postoji ruši provjeru
func TestPodjelaPrognoze(t *testing.T) {
	popis := append(slices.Concat(dijeloviPrognoze...), "TestNoviTest", "ExampleNesto")
	n, err := provjeriPodjelu(popis)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(n, []int{len(dijeloviPrognoze[0]), len(dijeloviPrognoze[1]), 2}) {
		t.Errorf("dijelovi %v", n)
	}
	if _, err := provjeriPodjelu(popis[1:]); err == nil || !strings.Contains(err.Error(), dijeloviPrognoze[0][0]) {
		t.Errorf("nestalo ime nije javljeno: %v", err)
	}
}

// Izrazi dijelova hvataju točno popisana imena, ne i testove kojima ime
// počinje isto, a zadnji dio preskače točno njih
func TestOdabirDijela(t *testing.T) {
	ime := dijeloviPrognoze[1][0]
	for i := range dijeloviPrognoze {
		a := odabirDijela(i)
		izraz := regexp.MustCompile(a[1])
		if a[0] != "-run" || !izraz.MatchString(dijeloviPrognoze[i][0]) || izraz.MatchString(dijeloviPrognoze[i][0]+"Dodatak") {
			t.Errorf("dio %d: %v", i+1, a)
		}
	}
	zadnji := odabirDijela(len(dijeloviPrognoze))
	izraz := regexp.MustCompile(zadnji[1])
	if zadnji[0] != "-skip" || !izraz.MatchString(ime) || izraz.MatchString(ime+"Dodatak") || izraz.MatchString("TestNoviTest") {
		t.Errorf("zadnji dio: %v", zadnji)
	}
	for _, a := range [][]string{odabirDijela(0), zadnji} {
		args := argumentiRacea(a, []string{paketPrognoze})
		if !slices.Contains(args, "-race") || args[len(args)-1] != paketPrognoze {
			t.Errorf("argumenti dijela: %v", args)
		}
	}
}

func TestImenaTestova(t *testing.T) {
	ispis := "TestA\nExampleB\nFuzzC\nBenchmarkD\nok  \tgocop/internal/prognoza\t0.120s\n"
	if got := imenaTestova(ispis); !slices.Equal(got, []string{"TestA", "ExampleB", "FuzzC"}) {
		t.Errorf("imena: %v", got)
	}
}

// Upozorenje „paket preko 5 min” vidi samo pakete iznad granice
func TestSporiPaketi(t *testing.T) {
	log := "ok  \tgocop/internal/web\t293.364s\nok  \tgocop/internal/prognoza\t402.257s\nFAIL\tgocop/internal/peers\t301.000s\n?   \tgocop/internal/models\t[no test files]\n"
	got := sporiPaketi([]byte(log), granicaPaketa)
	if len(got) != 2 || !strings.Contains(got[0], "gocop/internal/prognoza traje 6.7 min") || !strings.Contains(got[1], "gocop/internal/peers") {
		t.Errorf("spori paketi: %v", got)
	}
	if got := sporiPaketi([]byte(log), time.Hour); len(got) != 0 {
		t.Errorf("ispod granice: %v", got)
	}
}

// Race prolaz ide samo s testovima: ne snima baseline, ne ide uz report-only,
// reuse-tests ni mutation, a nepoznat način se odbija
func TestZastaviceTestova(t *testing.T) {
	for _, o := range []options{
		{testovi: "nesto"},
		{testovi: testoviRace, record: true},
		{testovi: testoviRacePrognoza, reuseTests: true},
		{testovi: testoviRaceOstali, reportOnly: true},
	} {
		o.root, o.out = t.TempDir(), t.TempDir()
		if _, err := normalize(o); err == nil {
			t.Errorf("%+v je prošao", o)
		}
	}
	o, err := normalize(options{root: t.TempDir(), out: t.TempDir(), testovi: testoviCoverage, record: true})
	if err != nil || o.testovi != testoviCoverage {
		t.Errorf("coverage uz snimanje baselinea: %v", err)
	}
	if o, err := normalize(options{root: t.TempDir(), out: t.TempDir()}); err != nil || o.testovi != testoviSve {
		t.Errorf("zadani način %q, %v", o.testovi, err)
	}
}

// Posao s coverageom ne kaže da je race prošao: kaže da je u zasebnom poslu,
// a provjera ga ne obara
func TestRaceUZasebnomPoslu(t *testing.T) {
	if ishodRacea(options{testovi: testoviCoverage}) != raceOdvojeno || ishodRacea(options{testovi: testoviSve}) != "PASS" {
		t.Error("ishod race po načinu")
	}
	if !raceProsao(raceOdvojeno) || raceProsao("FAIL") || raceProsao("INCOMPLETE") {
		t.Error("raceProsao")
	}
	if got := raceOpis(raceOdvojeno); !strings.Contains(got, "race posao") || !strings.Contains(got, "modernc.org/...") {
		t.Errorf("raceOpis: %q", got)
	}
}

// Race prolaz na probnom modulu javlja utrku u našem kodu, a tuđi paket
// s istom utrkom ostaje bez nadzora
func TestRaceProlazVidiNasKod(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	root, err := filepath.Abs(procitajProbniModul(t))
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := raceProlaz(options{root: root, out: out}, testoviRace); err == nil {
		t.Fatal("race prolaz nije javio utrku")
	}
	zapis, err := os.ReadFile(filepath.Join(out, "race.log"))
	if err != nil {
		t.Fatal(err)
	}
	if ispis := string(zapis); !imaRedak(ispis, "FAIL\tgocop/nas") || !imaRedak(ispis, "ok  \tgocop/kroztudji") {
		t.Errorf("race prolaz:\n%s", ispis)
	}
}
