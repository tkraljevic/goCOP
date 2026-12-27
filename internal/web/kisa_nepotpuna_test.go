package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Kad međuslivu nedostaje dan kiše u 72 h ili 48 h, nijedan prikaz ne smije
// pisati „0 mm” ni nepotpuni zbroj: na stranici, kartici i u Excelu stoji
// crtica, a uz karticu piše da kiša nije potpuna kad se ne može isključiti
// viša razina. Pravih 0 mm i dalje piše 0.
func TestNepotpunaKisaNePiseNula(t *testing.T) {
	pragovi := map[string]prognoza.PragoviKise{
		"A": {Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30},
		"B": {Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30},
		"C": {Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30},
	}
	oborine := map[string]prognoza.DnevniNiz{
		// A: nedostaje -2 (72 h nepotpuno) i 2 (48 h nepotpuno); 24 h = 55 mm diže narančasto (razina 2 < 3)
		prognoza.OborinaKljuc("A"): {-1: 10, 0: 55, 1: 12},
		// B: pravih 0 mm za sve dane (potpuno)
		prognoza.OborinaKljuc("B"): {-2: 0, -1: 0, 0: 0, 1: 0, 2: 0},
		// C: već je crveno (24 h = 90 >= 80) uz rupu u -2: viša razina ne postoji
		prognoza.OborinaKljuc("C"): {-1: 5, 0: 90, 1: 5, 2: 5},
	}
	sva := prognoza.StanjeSlivova(oborine, pragovi)
	po := map[string]prognoza.StanjeSliva{}
	for _, st := range sva {
		po[st.Sliv] = st
	}
	stA, stB, stC := po["A"], po["B"], po["C"]

	// 1. Excel sažetak (recenicaKise / opisJaceKiseSlivova)
	saz := recenicaKise([]prognoza.StanjeSliva{stA, stB, stC}, nil)
	if !strings.Contains(saz, "međusliv A, jaka kiša: u zadnja tri dana palo je barem 65 mm, a u sljedeća dva očekuje se još barem 12 mm") {
		t.Errorf("sažetak za nepotpun sliv A: %q", saz)
	}
	if !strings.Contains(saz, "Kiša nije potpuna") || !strings.Contains(saz, "A") {
		t.Errorf("sažetak bez napomene o nepotpunoj kiši: %q", saz)
	}
	if strings.Contains(saz, "palo je 0 mm") {
		t.Errorf("sažetak piše 0 mm za nepoznatu kišu: %q", saz)
	}

	// 2. Pločica kiše po slivovima (HTML predložak)
	p := kisaSlivovaPodaci{
		Slivovi: []SlivUKisi{
			{StanjeSliva: stA, Naziv: "Sliv Prvi", Klasa: "kisa-narancasto", Oznaka: "jaka kiša"},
			{StanjeSliva: stB, Naziv: "Sliv Drugi"},
			{StanjeSliva: stC, Naziv: "Sliv Treći", Klasa: "kisa-crveno", Oznaka: "izvanredna kiša"},
		},
		Upozorenja: []SlivUKisi{
			{StanjeSliva: stA, Naziv: "Sliv Prvi", Klasa: "kisa-narancasto", Oznaka: "jaka kiša"},
			{StanjeSliva: stC, Naziv: "Sliv Treći", Klasa: "kisa-crveno", Oznaka: "izvanredna kiša"},
		},
	}
	postaviOcjenuKise(&p)
	var b bytes.Buffer
	if err := kisaSlivovaTmpl.Execute(&b, p); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	if !strings.Contains(html, "72 h <strong>barem 65 mm</strong> · očekuje se 48 h <strong>barem 12 mm</strong>") {
		t.Errorf("pločica kiše ne piše „barem” za nepotpune zbrojeve:\n%s", html)
	}
	if !strings.Contains(html, "Kiša nije potpuna") || !strings.Contains(html, "Sliv Prvi") {
		t.Errorf("pločica kiše bez napomene o nepotpunoj kiši za Sliv Prvi:\n%s", html)
	}
	if strings.Contains(p.Djelomicno, "Sliv Treći") {
		t.Errorf("crveni sliv (najviša razina) ne smije biti u napomeni nepotpune ocjene: %q", p.Djelomicno)
	}

	// 3. Stranica Vrijeme / Slivovi (redakSliva)
	rA := redakSliva(p.Slivovi[0])
	if rA.Palo24 != "55 mm" || rA.Palo72 != "—" || rA.Dolazi48 != "—" {
		t.Errorf("redakSliva za nepotpun sliv A: %+v", rA)
	}
	if !strings.Contains(rA.Rijetko, "kiša nije potpuna") {
		t.Errorf("redakSliva bez napomene nepotpune kiše: %q", rA.Rijetko)
	}
	rB := redakSliva(p.Slivovi[1])
	if rB.Palo24 != "0 mm" || rB.Palo72 != "0 mm" || rB.Dolazi48 != "0 mm" {
		t.Errorf("redakSliva za pravih 0 mm: %+v", rB)
	}

	// 4. Kartica Jače oborine na Naslovnoj (karticaJacihOborina + poljeKise + kisaRetka)
	sad := time.Date(2026, 11, 10, 12, 0, 0, 0, models.Zagreb)
	k := karticaJacihOborina(p, sad)
	if !strings.Contains(k.Napomena, "Kiša nije potpuna") {
		t.Errorf("kartica Naslovne bez napomene o nepotpunoj kiši: %q", k.Napomena)
	}
	kn := k.Podaci.(KisaNaslovne)
	if kn.Lanac[0].Polja[0].Mm != "—" || kn.Lanac[0].Polja[0].Klasa != "kisa-narancasto" {
		t.Errorf("polje lanca za sliv A (nepotpun 72 h, narančasto od 24 h): %+v", kn.Lanac[0].Polja[0])
	}
	if kn.Lanac[1].Polja[0].Mm != "0" {
		t.Errorf("polje lanca za pravih 0 mm (sliv B): %+v", kn.Lanac[1].Polja[0])
	}
	if len(kn.Retci) == 0 || strings.Contains(kn.Retci[0].Ocekivano, "12 mm u 48 h") {
		t.Errorf("redak kartice piše nepotpuni zbroj kao 48 h: %+v", kn.Retci)
	}

	// Kartica bez upozorenja, samo nepotpuna kiša ispod praga
	stMiranNepotpun := prognoza.StanjeSlivova(map[string]prognoza.DnevniNiz{
		prognoza.OborinaKljuc("A"): {-1: 2, 0: 3, 1: 1, 2: 1},
	}, pragovi)
	var slivAMiran prognoza.StanjeSliva
	for _, st := range stMiranNepotpun {
		if st.Sliv == "A" {
			slivAMiran = st
		}
	}
	kMiran := karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{{StanjeSliva: slivAMiran, Naziv: "Sliv Prvi"}}}, sad)
	if kMiran.Prazno == nil || !strings.Contains(kMiran.Prazno.Tekst, "Kiša nije potpuna") {
		t.Errorf("mirna kartica s nepotpunom kišom: %+v", kMiran.Prazno)
	}
	// Kombinacija bez povijesti za usporedbu i nepotpune kiše
	if nap := (ocjenaKise{bezUsporedbe: []string{"Sliv Četvrti"}, nepotpuni: []string{"Sliv Prvi"}}).napomena(); !strings.Contains(nap, "nema povijesti za usporedbu") || !strings.Contains(nap, "Kiša nije potpuna") {
		t.Errorf("kombinirana napomena: %q", nap)
	}
}

// Kad poznati dani već prelaze prag unatoč danu koji nedostaje (sutra 60 mm
// bez prekosutra, ili danas i prekjučer bez jučer), razina se diže, a
// kartica, Naslovna, Vrijeme, Sažetak i pomoćnik ne pišu broj kojeg nema ni
// prazan razlog te i dalje navode da kiša nije potpuna.
func TestNepotpunaKisaPodignutaRazina(t *testing.T) {
	pragovi := map[string]prognoza.PragoviKise{
		"A": {Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30},
		"B": {Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30},
	}
	oborine := map[string]prognoza.DnevniNiz{
		// A: sutra 60 mm, prekosutra nedostaje -> narančasto (razina 2)
		prognoza.OborinaKljuc("A"): {-2: 0, -1: 0, 0: 5, 1: 60},
		// B: jučer nedostaje, prekjučer 35 + danas 25 = 60 -> narančasto (razina 2)
		prognoza.OborinaKljuc("B"): {-2: 35, 0: 25, 1: 0, 2: 0},
	}
	po := map[string]prognoza.StanjeSliva{}
	for _, st := range prognoza.StanjeSlivova(oborine, pragovi) {
		po[st.Sliv] = st
	}
	stA, stB := po["A"], po["B"]
	if stA.Razina != 2 || stB.Razina != 2 {
		t.Fatalf("očekivana razina 2 za oba sliva: A=%+v B=%+v", stA, stB)
	}

	sA := SlivUKisi{StanjeSliva: stA, Naziv: "Sliv Prvi", Klasa: "kisa-narancasto", Oznaka: "jaka kiša"}
	sB := SlivUKisi{StanjeSliva: stB, Naziv: "Sliv Drugi", Klasa: "kisa-narancasto", Oznaka: "jaka kiša"}
	p := kisaSlivovaPodaci{Slivovi: []SlivUKisi{sA, sB}, Upozorenja: []SlivUKisi{sA, sB}}
	postaviOcjenuKise(&p)

	// 1. Pločica kiše (HTML)
	var b bytes.Buffer
	if err := kisaSlivovaTmpl.Execute(&b, p); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	if !strings.Contains(html, "palo i očekuje se u 72 sata") || !strings.Contains(html, "očekuje se 48 h <strong>barem 60 mm</strong>") {
		t.Errorf("pločica za sutra 60 mm bez prekosutra:\n%s", html)
	}
	if !strings.Contains(html, "palo u zadnja 72 sata") || !strings.Contains(html, "72 h <strong>barem 60 mm</strong>") {
		t.Errorf("pločica za bez jučer:\n%s", html)
	}
	if !strings.Contains(html, "Kiša nije potpuna") {
		t.Errorf("pločica bez napomene nepotpune kiše:\n%s", html)
	}

	// 2. Kartica Naslovne i opisKise
	sad := time.Date(2026, 11, 10, 12, 0, 0, 0, models.Zagreb)
	k := karticaJacihOborina(p, sad)
	kn := k.Podaci.(KisaNaslovne)
	if !strings.Contains(k.Napomena, "Kiša nije potpuna") {
		t.Errorf("kartica bez napomene nepotpune kiše: %q", k.Napomena)
	}
	poljeA := kn.Lanac[0].Polja[0]
	if poljeA.Klasa != "kisa-narancasto" || poljeA.Ocekivano != "" || !strings.Contains(poljeA.Naslov, "nije potpuna") {
		t.Errorf("polje lanca za sliv A (nepotpuno 48 h): %+v", poljeA)
	}
	poljeB := kn.Lanac[1].Polja[0]
	if poljeB.Klasa != "kisa-narancasto" || poljeB.Mm != "—" {
		t.Errorf("polje lanca za sliv B (nepotpuno 72 h): %+v", poljeB)
	}
	if len(kn.Retci) != 2 || kn.Retci[0].Rijetko == "" || !strings.Contains(kn.Retci[0].Ocekivano, "očekivano u 48 h: —") ||
		kn.Retci[1].Rijetko == "" || !strings.Contains(kn.Retci[1].Palo, "palo u 72 h: —") {
		t.Errorf("retci kartice: %+v", kn.Retci)
	}
	if opA := opisKise(sA); !strings.Contains(opA, "u 3 dana s prognozom") || !strings.Contains(opA, "još barem 60 mm u 2 dana") {
		t.Errorf("opisKise A: %q", opA)
	}
	if opB := opisKise(sB); !strings.HasPrefix(opB, "barem 60 mm u 3 dana (25 mm u zadnja 24 h)") {
		t.Errorf("opisKise B: %q", opB)
	}

	// 3. Stranica Vrijeme / Slivovi
	rA, rB := redakSliva(sA), redakSliva(sB)
	if rA.Dolazi48 != "—" || !strings.Contains(rA.Rijetko, "palo i očekivano u 72 h") || !strings.Contains(rA.Rijetko, "kiša nije potpuna") {
		t.Errorf("Vrijeme redak A: %+v", rA)
	}
	if rB.Palo72 != "—" || !strings.Contains(rB.Rijetko, "palo u 72 h") || !strings.Contains(rB.Rijetko, "kiša nije potpuna") {
		t.Errorf("Vrijeme redak B: %+v", rB)
	}

	// 4. Sažetak u Excelu
	saz := recenicaKise([]prognoza.StanjeSliva{stA, stB}, nil)
	if !strings.Contains(saz, "međusliv A, jaka kiša: u zadnja tri dana palo je 5 mm, a u sljedeća dva očekuje se još barem 60 mm") ||
		!strings.Contains(saz, "međusliv B, jaka kiša: u zadnja tri dana palo je barem 60 mm, a u sljedeća dva očekuje se još 0 mm") ||
		!strings.Contains(saz, "Kiša nije potpuna") {
		t.Errorf("sažetak: %q", saz)
	}

	for _, v := range []float64{0, 0.3} {
		if got := mmBarem(v, false); got != "—" {
			t.Errorf("nepotpun zbroj s poznatih %v mm: %q", v, got)
		}
	}
	malo := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "D", Ima: true, Palo24: 20, Dani: [5]float64{0, 0.3, 20, 0.3, 0}, ImaDan: [5]bool{false, true, true, true, false}}}
	if got := opisKise(malo); got != "20 mm u zadnja 24 h" {
		t.Errorf("poznato je manje od 1 mm: %q", got)
	}
	// Redoslijed tablice gleda i kišu koja se zna: 60 mm sutra ide prije 5 mm
	manji := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "C", Ima: true, Razina: 2, ImaPalo72: true, ImaDolazi48: true, Palo24: 5, Dolazi48: 5}}
	if red, _ := kisaPoMedjuslivovima(&kisaSlivovaPodaci{Slivovi: []SlivUKisi{manji, sA}}, nil); len(red) != 2 || red[0].Oznaka != "A" {
		t.Errorf("međusliv s nepotpunom kišom nije prvi: %+v", red)
	}

	// 5. Pomoćnik (slivKartice)
	pkA, pkB := slivKartice(sA), slivKartice(sB)
	if pkA.Razina != 2 || pkA.Zasto == "" || pkA.ImaDolazi48 || !pkA.Nepotpuna {
		t.Errorf("pomoćnik sliv A: %+v", pkA)
	}
	if pkB.Razina != 2 || pkB.Zasto == "" || pkB.ImaPalo72 || !pkB.Nepotpuna {
		t.Errorf("pomoćnik sliv B: %+v", pkB)
	}
}
