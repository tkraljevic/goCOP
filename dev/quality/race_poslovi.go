package main

import (
	"bufio"
	"bytes"
	"encoding/json"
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
// poslovima race-ostali (svi paketi osim prognoze) i race-prognoza
// (prognoza u tri dijela usporedo). Način race pokreće oboje. Pod raceom su
// isti paketi s istim iznimkama (tudjiBezRacea) kao i prije, samo bez
// coveragea.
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

// najavaTestova je redak ispisa prije testova u mjerenju kvalitete
func najavaTestova(nacin string) string {
	if nacin == testoviCoverage {
		return "Testovi s coverageom, bez racea (race je u zasebnom poslu)…"
	}
	return "Testovi s coverageom, zatim pod raceom…"
}

func samoRace(n string) bool { return strings.HasPrefix(n, testoviRace) }

// paketPrognoze je paket koji race prolaz dijeli na više procesa
const paketPrognoze = "./internal/prognoza"

// dijeloviPrognoze su testovi prvih dijelova race prolaza prognoze, svaki u
// svom procesu, usporedo. Zadnji dio je sve ostalo: pokreće se s -skip
// istim izrazima, pa novi ili preimenovani test ne može ispasti, samo
// završi u zadnjem dijelu. Popis su najdulji testovi pod raceom na GitHubu
// (17. 12. 2026.): prvi dio 188–254 s, drugi 181–241 s, ostalih 619 testova
// 129–151 s. Ime koje više ne postoji ili je u dva dijela samo upozorava
// (provjeriPodjelu): potpunost čuva -skip zadnjeg dijela, a nakon prolaza
// pokrenuti testovi uspoređuju se s popisom paketa (provjeriPokrenute).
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
// -list) i vraća broj testova po dijelu te upozorenja: ime s popisa
// dijelova koje više ne postoji i ime u dva dijela. Upozorenja ne ruše
// provjeru, jer treći dio ionako pokreće sve što nije u prva dva.
func provjeriPodjelu(popis []string) (n []int, upozorenja []string) {
	n = make([]int, len(dijeloviPrognoze)+1)
	ima := map[string]bool{}
	for _, ime := range popis {
		ima[ime] = true
		dio := len(dijeloviPrognoze)
		for i, d := range dijeloviPrognoze {
			if slices.Contains(d, ime) {
				if dio != len(dijeloviPrognoze) {
					upozorenja = append(upozorenja, ime+" je u dva dijela prognoze (dijeloviPrognoze)")
				}
				dio = i
			}
		}
		n[dio]++
	}
	for _, d := range dijeloviPrognoze {
		for _, ime := range d {
			if !ima[ime] {
				upozorenja = append(upozorenja, ime+" iz dijeloviPrognoze ne postoji u paketu; makni ga ili upiši novo ime")
			}
		}
	}
	return n, upozorenja
}

// provjeriPokrenute uspoređuje vršne testove koje su dijelovi stvarno
// pokrenuli (go test -json) s popisom paketa: test koji nije pokrenut ruši
// provjeru, a test pokrenut u dva dijela samo upozorava
func provjeriPokrenute(popis []string, pokrenuti [][]string) (upozorenja []string, err error) {
	koliko := map[string]int{}
	for _, d := range pokrenuti {
		for _, ime := range d {
			koliko[ime]++
		}
	}
	var nedostaju []string
	for _, ime := range popis {
		switch {
		case koliko[ime] == 0:
			nedostaju = append(nedostaju, ime)
		case koliko[ime] > 1:
			upozorenja = append(upozorenja, ime+" je pokrenut u više dijelova prognoze")
		}
	}
	if len(nedostaju) > 0 {
		return upozorenja, fmt.Errorf("prognoza pod raceom: %d testova s popisa paketa nije pokrenuto: %s", len(nedostaju), strings.Join(nedostaju, ", "))
	}
	return upozorenja, nil
}

// izJSON pretvara zapis go test -json u običan ispis (za sažetak pada i
// trajanje paketa) i vraća vršne testove koji su završili (pass, fail,
// skip). Retci koji nisu JSON, npr. greške prevođenja, ostaju kako jesu.
func izJSON(zapis []byte) (ispis []byte, testovi []string) {
	var b bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(zapis))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			b.Write(sc.Bytes())
			b.WriteByte('\n')
			continue
		}
		b.WriteString(e.Output)
		if e.Test != "" && !strings.Contains(e.Test, "/") && (e.Action == "pass" || e.Action == "fail" || e.Action == "skip") {
			testovi = append(testovi, e.Test)
		}
	}
	return b.Bytes(), testovi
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
	a = append(a, "-count=1", "-timeout="+rokRacea())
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

// rokPaketaRace je rok jednog paketa pod raceom na GitHubu: najdulji paket
// (peers, web) traje oko 8 min, a dio prognoze oko 4, pa zapeli test stane
// nakon pola sata umjesto nakon dva sata
const rokPaketaRace = "30m"

func rokRacea() string {
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		return rokPaketaRace
	}
	return rokPaketaNaMacu
}

// argumentiDijela su argumenti dijela i race prolaza prognoze: -json, da se
// vidi koji su testovi stvarno pokrenuti
func argumentiDijela(i int) []string {
	return argumentiRacea(append([]string{"-json"}, odabirDijela(i)...), []string{paketPrognoze})
}

// opisRacea su argumenti race prolaza za potvrdu -reuse-tests: race s
// iznimkama i izrazi dijelova prognoze
func opisRacea() string {
	d := make([]string, len(dijeloviPrognoze)+1)
	for i := range d {
		d[i] = strings.Join(odabirDijela(i), " ")
	}
	return strings.Join(argumentiRacea(nil, nil), " ") + " | prognoza: " + strings.Join(d, " | ")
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
	if nacin == testoviRacePrognoza && !imaPrognozu {
		return fmt.Errorf("-testovi=%s: paketa %s nema; ako je preimenovan, promijeni paketPrognoze u dev/quality", nacin, paketPrognoze)
	}
	var poslovi []func() error
	var zapisi []string
	if nacin != testoviRacePrognoza && len(ostali) > 0 {
		z := filepath.Join(o.out, "race.log")
		zapisi = append(zapisi, z)
		poslovi = append(poslovi, func() error { return logged(o.root, z, "go", argumentiRacea(nil, ostali)...) })
	}
	var popis []string
	var dijelovi []string
	if nacin != testoviRaceOstali && imaPrognozu {
		if popis, err = pripremiPrognozu(o); err != nil {
			return err
		}
		for i := 0; i <= len(dijeloviPrognoze); i++ {
			z := filepath.Join(o.out, fmt.Sprintf("race-prognoza-%d.json", i+1))
			dijelovi = append(dijelovi, z)
			poslovi = append(poslovi, func() error { return logged(o.root, z, "go", argumentiDijela(i)...) })
		}
	}
	fmt.Printf("Testovi pod race nadzorom, bez coveragea… (zapisi: %s)\n", strings.Join(slices.Concat(zapisi, dijelovi), ", "))
	greske := make([]error, len(poslovi))
	var wg sync.WaitGroup
	for i, p := range poslovi {
		wg.Add(1)
		go func() { defer wg.Done(); greske[i] = p() }()
	}
	wg.Wait()
	pao := errors.Join(greske...) != nil
	var ispisi [][]byte
	for _, z := range zapisi {
		log, err := os.ReadFile(z)
		if err != nil {
			return err
		}
		ispisi = append(ispisi, log)
	}
	var pokrenuti [][]string
	for i, z := range dijelovi {
		zapis, err := os.ReadFile(z)
		if err != nil {
			return err
		}
		ispis, testovi := izJSON(zapis)
		// običan ispis dijela uz JSON, za čitanje zapisa bez alata
		if err := os.WriteFile(strings.TrimSuffix(z, ".json")+".log", ispis, 0o644); err != nil {
			return err
		}
		ispisi = append(ispisi, ispis)
		pokrenuti = append(pokrenuti, testovi)
		fmt.Printf("Prognoza, dio %d: pokrenuto %d testova\n", i+1, len(testovi))
	}
	for _, log := range ispisi {
		if pao {
			fmt.Print(sazetakPada(log))
		} else {
			fmt.Print(redciPaketa(log))
		}
		for _, u := range sporiPaketi(log, granicaPaketaRace) {
			upozori("Spori paket", u)
		}
	}
	if !pao && len(dijelovi) > 0 {
		upozorenja, err := provjeriPokrenute(popis, pokrenuti)
		for _, u := range upozorenja {
			upozori("Podjela prognoze", u)
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(greske...)
}

// redciPaketa su retci zapisa go test s ishodom paketa (ok, FAIL, ?)
func redciPaketa(log []byte) string {
	var b strings.Builder
	for _, r := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(r, "ok  \t") || strings.HasPrefix(r, "FAIL\t") || strings.HasPrefix(r, "?   \t") {
			b.WriteString(r + "\n")
		}
	}
	return b.String()
}

// upozori ispisuje upozorenje, a na GitHubu ga i označi u pregledu posla
func upozori(naslov, poruka string) {
	fmt.Println("Upozorenje:", poruka)
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		fmt.Printf("::warning title=%s::%s\n", naslov, poruka)
	}
}

// pripremiPrognozu prevede testnu binarku prognoze pod raceom, uzme popis
// njezinih testova i usporedi ga s podjelom na dijelove. Dijelovi poslije
// koriste istu prevedenu binarku iz predmemorije gradnje.
func pripremiPrognozu(o options) ([]string, error) {
	out, err := commandOutput(o.root, "go", argumentiRacea([]string{"-list", "."}, []string{paketPrognoze})...)
	if err != nil {
		return nil, fmt.Errorf("popis testova prognoze: %w\n%s", err, out)
	}
	popis := imenaTestova(string(out))
	n, upozorenja := provjeriPodjelu(popis)
	for _, u := range upozorenja {
		upozori("Podjela prognoze", u)
	}
	dijelovi := make([]string, len(n))
	for i, x := range n {
		dijelovi[i] = strconv.Itoa(x)
	}
	fmt.Printf("Prognoza pod raceom u %d dijela: %d = %s testova\n", len(n), len(popis), strings.Join(dijelovi, " + "))
	return popis, nil
}

// granicaPaketa je trajanje paketa s coverageom iznad kojeg provjera
// upozorava, da se rast testova vidi na vrijeme (Odluke (17. 12. 2026.)).
// Pod raceom je granica 10 min: peers i web već traju oko 8.
const (
	granicaPaketa     = 5 * time.Minute
	granicaPaketaRace = 10 * time.Minute
)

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
