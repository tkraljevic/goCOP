package web

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Nazivi koji bi bez zaštite postali dio stranice.
const (
	opasnaLetva  = `Palanka "A" 'B' & <script>alert(1)</script> "><img src=x onerror=1>`
	opasnaSluzba = `Služba "X" & <svg onload=alert(2)>`
	opasnaKlasa  = `hu" onclick="alert(3)`
)

// bezUbacenogHTML javlja ako je koji opasni naziv na stranicu stigao kao HTML.
func bezUbacenogHTML(t *testing.T, stranica string) {
	t.Helper()
	for _, x := range []string{"<script>alert(1)", "<img src=x", "<svg onload=", `onclick="alert(3)`} {
		if strings.Contains(stranica, x) {
			t.Errorf("na stranici je %s", x)
		}
	}
}

var rePodaciGrafa = regexp.MustCompile(`data-(tocke|prognoza|tude|vrijednosti)="([^"]*)"`)

// Navodnici i znakovi < i > u nazivu letve ili službe ostaju tekst, a podaci
// koje čita skripta grafa ostaju ispravan JSON.
func TestNeobicniNaziviNaGrafu(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	prog := nizPrognoze(zadnje, 48)
	prog.Tude = []TudaPrognoza{{Klasa: opasnaKlasa, Naziv: opasnaSluzba, Za: zaLetvu(opasnaLetva + " (Srbija)"), Izdano: zadnje.Add(-2 * time.Hour),
		Tocke: []TockaPrognoze{{Kad: zadnje.Add(16 * time.Hour), Vrijednost: 333, Dolje: 333, Gore: 333}}}}
	stranica := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: opasnaLetva,
		Chart: crtajNizSPrognozom(nizOcitanja(zadnje, 24), "vodostaj", nil, nil, prog)})
	bezUbacenogHTML(t, stranica)
	podaci := rePodaciGrafa.FindAllStringSubmatch(stranica, -1)
	if len(podaci) != 4 {
		t.Fatalf("podataka za skriptu: %d, trebaju 4", len(podaci))
	}
	for _, p := range podaci {
		if s := html.UnescapeString(p[2]); !json.Valid([]byte(s)) {
			t.Errorf("data-%s nije JSON: %s", p[1], s)
		}
	}
}

// Isto vrijedi za karticu na Prognozama s preračunatom prognozom.
func TestNeobicniNaziviNaKarticiPrognoza(t *testing.T) {
	za := zaLetvu(opasnaLetva)
	stranica := iscrtaj(t, "prognoze.html", PrognozePageData{CurrentUser: &models.User{FullName: "Ana Anić"}, Izdano: "25.12.2026. u 15:00",
		Tablice: []TablicaPrognoza{{Naslov: "Primjerica", Letve: []LetvaPrognoze{{Kod: "s-donja", Naziv: opasnaLetva, ImaTermina: true,
			Dani: []CelijaDana{{Naslov: "sub 26. 12.", Cm: "320", Tude: []TudaCelija{{Oznaka: opasnaSluzba, Klasa: opasnaKlasa,
				Naslov: opasnaSluzba + ", " + preracunato(za), Cm: "333", Za: za}}}}}}}}})
	bezUbacenogHTML(t, stranica)
	if !strings.Contains(stranica, "&lt;script&gt;alert(1)") {
		t.Error("naziva letve nema na kartici")
	}
}

// Grafovi bez odabira sata: protok i temperatura imaju oblačić.
func TestOblacicNaGrafuProtokaITemperature(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	for _, velicina := range []string{"protok", "temperatura"} {
		got := oblaciciGrafa(t, crtajNiz(nizOcitanja(zadnje, 24), velicina, nil, nil), []time.Time{zadnje})
		if len(got) != 1 || !strings.Contains(got[0], "<span>25.12.2026.</span>") {
			t.Errorf("%s: %v", velicina, got)
		}
	}
}

// Graf kiše sliva crta palo i očekivano za svih pet dana.
func TestGrafKiseImaSvihPetDana(t *testing.T) {
	g := grafKise(SlivUKisi{Sliv: "primjerski", Naziv: "Primjerski sliv", Razina: 2, Klasa: "upozorenje",
		Dani: [5]float64{12, 25, 18, 9, 4}, ImaDan: [5]bool{true, true, true, true, true},
		Pragovi: prognoza.PragoviKise{Dan3: [3]float64{30, 50, 80}}}, time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb))
	if g.Palo == "" || g.Ocekivano == "" || len(g.Dani) != 5 {
		t.Errorf("graf kiše: %+v", g)
	}
}

// Na papiru nema uputa o mišu i dodiru.
func TestIspisGrafaBezUputa(t *testing.T) {
	if _, css := citajStil(t); !strings.Contains(css, "@media print { .graf-uputa { display: none; } }") {
		t.Error("upute se ispisuju")
	}
}
