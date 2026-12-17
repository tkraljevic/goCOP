package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Načini testova (-testovi). Race i atomski coverage u istom prolazu množe
// trajanje računskih testova: na GitHubu je internal/prognoza tako trajala
// 23–39 minuta, a samo pod raceom 7–8, samo s coverageom 2–4 (proba 17. 12.
// 2026.). Zato se mjere u odvojenim prolazima. Lokalno (sve) idu jedan za
// drugim u istoj naredbi; na GitHubu coverage ide u poslu testovi, a race u
// poslovima race (svi paketi osim prognoze) i race-prognoza (prognoza u tri
// dijela usporedo). Pod raceom su isti paketi s istim iznimkama
// (tudjiBezRacea) kao i prije, samo bez coveragea.
const (
	testoviSve          = "sve"
	testoviCoverage     = "coverage"
	testoviRace         = "race"
	testoviRaceOstali   = "race-ostali"
	testoviRacePrognoza = "race-prognoza"
)

// raceOdvojeno je ishod race u izvještaju posla s coverageom: race se mjeri
// u zasebnim poslovima, a PR ide dalje tek kad prođu i oni
const raceOdvojeno = "U ZASEBNOM POSLU"

// raceProsao javlja smije li ishod race proći provjeru ovog prolaza
func raceProsao(race string) bool { return race == "PASS" || race == raceOdvojeno }

func valjaniNacinTestova(n string) bool {
	return slices.Contains([]string{testoviSve, testoviCoverage, testoviRace, testoviRaceOstali, testoviRacePrognoza}, n)
}

func samoRace(n string) bool { return strings.HasPrefix(n, testoviRace) }

// paketPrognoze je paket koji race prolaz dijeli na više procesa
const paketPrognoze = "./internal/prognoza"

// dijeloviPrognoze su testovi prvih dijelova race prolaza prognoze, svaki u
// svom procesu, usporedo. Zadnji dio je sve ostalo: pokreće se s -skip
// istim izrazima, pa novi ili preimenovani test ne može ispasti, samo
// završi u zadnjem dijelu. Popis su najdulji testovi pod raceom na GitHubu
// (17. 12. 2026.): prvi dio 188–254 s, drugi 181–241 s, ostalih 619 testova
// 129–151 s. Ime koje više ne postoji ruši provjeru (provjeriPodjelu).
var dijeloviPrognoze = [][]string{
	{"TestProbaDnevnogBlokaNaValovima", "TestOperaterUciRitamIDotok", "TestNacrtProbaIPrimjenaDnevnogBloka",
		"TestDnevniBlokGreskeCitanjaIPisanja", "TestNacrtProbaIPrimjenaSnijega"},
	{"TestProvjeriDnevni", "TestDnevniPobjedujePostojanost", "TestDnevniBlokULetviGlavnogLanca", "TestNacrtDnevnogModela",
		"TestPripremiModelCitaRedakGlavneLetve", "TestMjerenjeValovaBezValova", "TestProbaDnevnogBlokaRubovi",
		"TestOdbijenRedakGlavneLetve"},
}

// izrazTestova je izraz za -run i -skip koji hvata točno ta imena
func izrazTestova(imena []string) string {
	q := make([]string, len(imena))
	for i, ime := range imena {
		q[i] = regexp.QuoteMeta(ime)
	}
	return "^(" + strings.Join(q, "|") + ")$"
}

// odabirDijela je -run ili -skip za dio i race prolaza prognoze
func odabirDijela(i int) []string {
	if i < len(dijeloviPrognoze) {
		return []string{"-run", izrazTestova(dijeloviPrognoze[i])}
	}
	return []string{"-skip", izrazTestova(slices.Concat(dijeloviPrognoze...))}
}

// provjeriPodjelu uspoređuje dijelove s popisom testova paketa (go test
// -list): svaki test mora biti u točno jednom dijelu, a svako ime s popisa
// dijelova mora postojati. Vraća broj testova po dijelu.
func provjeriPodjelu(popis []string) ([]int, error) {
	n := make([]int, len(dijeloviPrognoze)+1)
	ima := map[string]bool{}
	var greske []string
	for _, ime := range popis {
		ima[ime] = true
		dio := len(dijeloviPrognoze)
		for i, d := range dijeloviPrognoze {
			if slices.Contains(d, ime) {
				if dio != len(dijeloviPrognoze) {
					greske = append(greske, ime+" je u dva dijela")
				}
				dio = i
			}
		}
		n[dio]++
	}
	for _, d := range dijeloviPrognoze {
		for _, ime := range d {
			if !ima[ime] {
				greske = append(greske, ime+" iz dijeloviPrognoze ne postoji u paketu; makni ga ili upiši novo ime")
			}
		}
	}
	zbroj := 0
	for _, x := range n {
		zbroj += x
	}
	if zbroj != len(popis) {
		greske = append(greske, fmt.Sprintf("dijelovi imaju %d testova, a paket %d", zbroj, len(popis)))
	}
	if len(greske) > 0 {
		return n, errors.New("podjela prognoze: " + strings.Join(greske, "; "))
	}
	return n, nil
}

// imenaTestova su testovi iz ispisa go test -list: imena koja go test
// pokreće (Test, Example, Fuzz), bez benchmarka i bez zadnjeg retka „ok”
func imenaTestova(ispis string) []string {
	var out []string
	for _, r := range strings.Split(ispis, "\n") {
		r = strings.TrimSpace(r)
		if r == "" || strings.ContainsAny(r, " \t") || strings.HasPrefix(r, "Benchmark") {
			continue
		}
		out = append(out, r)
	}
	return out
}

// argumentiRacea su argumenti race prolaza: race s iznimkama tuđih paketa,
// bez coveragea
func argumentiRacea(dodatno []string, paketi []string) []string {
	a := append([]string{"test", "-race"}, raceIznimke()...)
	a = append(a, "-count=1", "-timeout="+rokTestova())
	a = append(a, dodatno...)
	return append(a, paketi...)
}

// podijeliPakete odvaja prognozu od ostalih paketa
func podijeliPakete(paketi []string) (ostali []string, prognoza bool) {
	for _, p := range paketi {
		if p == paketPrognoze {
			prognoza = true
		} else {
			ostali = append(ostali, p)
		}
	}
	return ostali, prognoza
}

// raceProlaz pokreće testove pod raceom: ostale pakete jednom naredbom, a
// prognozu u dijelovima usporedo s njom (nacin race), ili samo jedno od
// toga (race-ostali, race-prognoza). Zapisi su race-*.log u izlazu.
func raceProlaz(o options, nacin string) error {
	paketi, err := goPaketi(o.root)
	if err != nil {
		return err
	}
	ostali, imaPrognozu := podijeliPakete(paketi)
	var poslovi []func() error
	var zapisi []string
	if nacin != testoviRacePrognoza && len(ostali) > 0 {
		z := filepath.Join(o.out, "race.log")
		zapisi = append(zapisi, z)
		poslovi = append(poslovi, func() error { return logged(o.root, z, "go", argumentiRacea(nil, ostali)...) })
	}
	if nacin != testoviRaceOstali && imaPrognozu {
		if err := pripremiPrognozu(o); err != nil {
			return err
		}
		for i := 0; i <= len(dijeloviPrognoze); i++ {
			z := filepath.Join(o.out, fmt.Sprintf("race-prognoza-%d.log", i+1))
			zapisi = append(zapisi, z)
			poslovi = append(poslovi, func() error {
				return logged(o.root, z, "go", argumentiRacea(odabirDijela(i), []string{paketPrognoze})...)
			})
		}
	}
	fmt.Printf("Testovi pod race nadzorom, bez coveragea… (zapisi: %s)\n", strings.Join(zapisi, ", "))
	greske := make([]error, len(poslovi))
	var wg sync.WaitGroup
	for i, p := range poslovi {
		wg.Add(1)
		go func() { defer wg.Done(); greske[i] = p() }()
	}
	wg.Wait()
	for _, z := range zapisi {
		log, err := os.ReadFile(z)
		if err != nil {
			return err
		}
		// bez -v zapis je redak po paketu s trajanjem
		if errors.Join(greske...) != nil {
			fmt.Print(sazetakPada(log))
		} else {
			fmt.Print(string(log))
		}
		for _, u := range sporiPaketi(log, granicaPaketa) {
			fmt.Println("Upozorenje:", u)
			if os.Getenv("GITHUB_ACTIONS") == "true" {
				fmt.Printf("::warning title=Spori paket::%s\n", u)
			}
		}
	}
	return errors.Join(greske...)
}

// pripremiPrognozu prevede testnu binarku prognoze pod raceom, uzme popis
// njezinih testova i provjeri podjelu na dijelove. Dijelovi poslije koriste
// istu prevedenu binarku iz predmemorije gradnje.
func pripremiPrognozu(o options) error {
	out, err := commandOutput(o.root, "go", argumentiRacea([]string{"-list", "."}, []string{paketPrognoze})...)
	if err != nil {
		return fmt.Errorf("popis testova prognoze: %w\n%s", err, out)
	}
	popis := imenaTestova(string(out))
	n, err := provjeriPodjelu(popis)
	if err != nil {
		return err
	}
	dijelovi := make([]string, len(n))
	for i, x := range n {
		dijelovi[i] = strconv.Itoa(x)
	}
	fmt.Printf("Prognoza pod raceom u %d dijela: %d = %s testova\n", len(n), len(popis), strings.Join(dijelovi, " + "))
	return nil
}

// granicaPaketa je trajanje paketa iznad kojeg provjera upozorava, da se rast
// testova vidi na vrijeme (Odluke (17. 12. 2026.))
const granicaPaketa = 5 * time.Minute

// sporiPaketi su paketi iz zapisa go test (bez -v) koji su trajali dulje od
// granice
func sporiPaketi(log []byte, granica time.Duration) []string {
	var out []string
	for _, r := range strings.Split(string(log), "\n") {
		polja := strings.Fields(r)
		if len(polja) < 3 || (polja[0] != "ok" && polja[0] != "FAIL") || !strings.HasSuffix(polja[2], "s") {
			continue
		}
		s, err := strconv.ParseFloat(strings.TrimSuffix(polja[2], "s"), 64)
		if err != nil || time.Duration(s*float64(time.Second)) <= granica {
			continue
		}
		out = append(out, fmt.Sprintf("%s traje %.1f min, više od %.0f min", polja[1], s/60, granica.Minutes()))
	}
	return out
}
