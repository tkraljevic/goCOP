package web

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// Kartica Led na rijekama na Naslovnoj (plan-prognoza-leda.md, crtež od
// 30. 11. 2026.): zbroj hladnih dana (FDD) po postajama na Dunavu i Dravi,
// stanje iz interpretacijske tablice, vjerojatnost leda i ledostaja u tom
// stanju (zime 1947.–1979.) i poruke za motrenje leda i ledostaj. Kartica
// postoji u sezoni leda kad se na ijednoj postaji zbroj počeo zbrajati ili
// će početi u prognozi. Vide je isti kao i karticu Snijeg u Alpama, i vodočuvar, jer on
// motri led.

const kLed = "led-na-rijekama"

// klaseLeda su boje razreda; razred 0 je siv, a 1 bez boje
var klaseLeda = [5]string{"snijeg-ispod", "", "kisa-zuto", "kisa-narancasto", "kisa-crveno"}

// LedNaslovne su podaci tijela kartice Led na rijekama.
type LedNaslovne struct {
	Motrenje []string // „Batina: zbroj hladnih dana je 34. Počnite motrenje leda.”
	Uzbune   []string // „Batina: prognoza do 27. 1. prelazi 100. Ledostaj je vjerojatan.”
	Skupine  []SkupinaLeda
	Vise     string // adresa Prognoze › Led; prazno kad je račun ne vidi
}

// SkupinaLeda su postaje jedne rijeke („Dunav”, „Dunav uzvodno, Mađarska”).
type SkupinaLeda struct {
	Naziv string
	Retci []RedakLeda
}

// RedakLeda je postaja na kartici.
type RedakLeda struct {
	Naziv, Klasa, Stanje string
	URL                  string // postaja na Prognoze › Led; prazno bez poveznice
	Zbroj                string // „Zbroj hladnih dana: 34, najviše 48 do 22. 1.”
	Vjerojatnost         string // „Vjerojatnost: led 45 %, ledostaj 3 %”; prazno za uzvodnu i uz zbroj 0
	Dijelovi             []DioTrakeLeda
	Crtice               []CrticaTrake
	Opis                 string // traka riječima, za čitač zaslona
}

// DioTrakeLeda je dio trake: zbroj danas ili rast u prognozi.
type DioTrakeLeda struct {
	Lijevo, Sirina float64
	Ocekivano      bool
}

// karticaLeda je kartica Led na rijekama kad ijedna postaja ima zbroj
// hladnih dana, danas ili u prognozi; bez izvora, izvan sezone ili kad se temperature ne
// daju pročitati kartice nema.
func (h *DashboardHandler) karticaLeda(vis models.Visibility) (KarticaNaslovne, bool) {
	if h.izvori.Led == nil {
		return KarticaNaslovne{}, false
	}
	stanja, err := h.izvori.Led()
	if err != nil {
		log.Printf("led: %v", err)
		return KarticaNaslovne{}, false
	}
	if !ledVazan(stanja) {
		return KarticaNaslovne{}, false
	}
	vise := "/prognoze/led"
	if m := moduleForPath(vise); m != "" && !vis.Sees(m) {
		vise = ""
	}
	return karticaLeda(stanja, vise), true
}

// ledVazan kaže drži li ijedna postaja karticu
func ledVazan(stanja []led.Stanje) bool {
	for _, s := range stanja {
		if s.Vazno() {
			return true
		}
	}
	return false
}

// karticaLeda slaže karticu iz stanja postaja; vise je adresa Prognoze ›
// Led, a prazna kad je račun ne vidi
func karticaLeda(stanja []led.Stanje, vise string) KarticaNaslovne {
	p := LedNaslovne{Vise: vise}
	for _, s := range stanja {
		naziv := nazivSkupineLeda(s.Postaja)
		if n := len(p.Skupine); n == 0 || p.Skupine[n-1].Naziv != naziv {
			p.Skupine = append(p.Skupine, SkupinaLeda{Naziv: naziv})
		}
		sk := &p.Skupine[len(p.Skupine)-1]
		r := redakLeda(s)
		if vise != "" && s.Ima {
			r.URL = vise + "?postaja=" + s.Postaja.Kod
		}
		sk.Retci = append(sk.Retci, r)
		if m := porukaMotrenja(s); m != "" {
			p.Motrenje = append(p.Motrenje, m)
		}
		if s.Uzbuna {
			p.Uzbune = append(p.Uzbune, fmt.Sprintf("%s: prognoza do %s prelazi 100. Ledostaj je vjerojatan.",
				s.Postaja.Naziv, datumLeda(s.DanNajvise)))
		}
	}
	return KarticaNaslovne{ID: kLed, Naslov: "Led na rijekama", Tijelo: "led", Podaci: p}
}

// nazivSkupineLeda: „Dunav”, „Drava”, a mađarske postaje „Dunav uzvodno
// (Mađarska)”
func nazivSkupineLeda(p led.Postaja) string {
	if p.Uzvodna {
		return p.Rijeka + " uzvodno (Mađarska)"
	}
	return p.Rijeka
}

// porukaMotrenja je poruka o motrenju leda za postaju; prazno bez nje.
// Uzvodna postaja nema poruku, jer se ondje ne motri.
func porukaMotrenja(s led.Stanje) string {
	switch {
	case !s.Motrenje || s.Postaja.Uzvodna:
		return ""
	case s.DanMotrenja.Equal(s.Dan):
		return fmt.Sprintf("%s: zbroj hladnih dana je %s. Počni motrenje leda.", s.Postaja.Naziv, brojHRf(math.Round(s.FDD), 0))
	default:
		return fmt.Sprintf("%s: oko %s zbroj hladnih dana doći će do 20. Pripremi motrenje leda.", s.Postaja.Naziv, datumLeda(s.DanMotrenja))
	}
}

// redakLeda slaže redak postaje
func redakLeda(s led.Stanje) RedakLeda {
	r := RedakLeda{Naziv: s.Postaja.Naziv}
	if !s.Ima {
		r.Klasa, r.Zbroj, r.Opis = klaseLeda[0], "nema temperatura", "nema temperatura"
		return r
	}
	r.Klasa, r.Stanje = klaseLeda[s.Razred], led.Razredi[s.Razred].Naziv
	r.Zbroj = zbrojLeda(s)
	if !s.Postaja.Uzvodna && math.Round(s.FDD) > 0 {
		r.Vjerojatnost = fmt.Sprintf("Vjerojatnost: led %s, ledostaj %s", postoLeda(s.PLed), postoLeda(s.PLedostaj))
	}
	r.Dijelovi, r.Crtice = trakaLeda(s)
	r.Opis = strings.TrimSuffix(r.Stanje+"; "+r.Zbroj+"; "+r.Vjerojatnost, "; ")
	return r
}

// zbrojLeda: „Zbroj hladnih dana: 34, najviše 48 do 22. 1.”, a bez rasta
// samo „Zbroj hladnih dana: 34”
func zbrojLeda(s led.Stanje) string {
	z := "Zbroj hladnih dana: " + brojHRf(math.Round(s.FDD), 0)
	if s.Najvise > s.FDD+0.5 {
		// „najviše 48 do 22. 1.” ne lomi se: na uskom zaslonu ide cijelo u drugi redak
		z += ", najviše\u00a0" + brojHRf(math.Round(s.Najvise), 0) + "\u00a0do\u00a0" + datumLeda(s.DanNajvise)
	}
	return z
}

// postoLeda: „45 %”, s nelomljivim razmakom, da se postotak u uskoj kartici
// ne raspadne u dva retka
func postoLeda(v float64) string { return brojHRf(math.Round(v*100), 0) + "\u00a0%" }

// datumLeda: „22. 1.”, s nelomljivim razmakom iz istog razloga
func datumLeda(t time.Time) string { return t.Format("2.\u00a01.") }

// trakaLeda: traka do zbroja 100 (prag ledostaja), danas tamnije, a rast u
// prognozi svjetlije; crtice su granice razreda.
func trakaLeda(s led.Stanje) ([]DioTrakeLeda, []CrticaTrake) {
	const mjerilo = 100.0
	posto := func(v float64) float64 { return math.Round(math.Min(v/mjerilo, 1)*1000) / 10 }
	var dijelovi []DioTrakeLeda
	if s.FDD > 0 {
		dijelovi = append(dijelovi, DioTrakeLeda{Sirina: posto(s.FDD)})
	}
	if rast := posto(s.Najvise) - posto(s.FDD); rast > 0 {
		dijelovi = append(dijelovi, DioTrakeLeda{Lijevo: posto(s.FDD), Sirina: math.Round(rast*10) / 10, Ocekivano: true})
	}
	crtice := make([]CrticaTrake, 0, len(s.Postaja.Granice))
	for i, g := range s.Postaja.Granice {
		crtice = append(crtice, CrticaTrake{Lijevo: posto(g), Klasa: klaseLeda[min(i+2, 4)],
			Naslov: led.Razredi[i+1].Naziv + " od " + brojHRf(g, 0)})
	}
	return dijelovi, crtice
}
