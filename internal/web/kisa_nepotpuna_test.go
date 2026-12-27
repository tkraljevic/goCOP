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
	if !strings.Contains(saz, "međusliv A, jaka kiša: u zadnja tri dana palo je —, a u sljedeća dva očekuje se još —") {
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
	if !strings.Contains(html, "72 h <strong>—</strong> · očekuje se 48 h <strong>—</strong>") {
		t.Errorf("pločica kiše ne piše crticu za nepotpune zbrojeve:\n%s", html)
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
