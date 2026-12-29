package web

import (
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// Kota preljeva akumulacija i retencija, za napomenu ispod jutarnjih vodostaja.
// U registru je zapisana kao objekt na dijelu dionice, a pripada letvi koja je
// na istom dijelu.

// zapisPreljeva je naziv objekta s kotom: „preljev: 101,50 m n.J.m. Qmax = 2,00
// m3/s”. Decimalni znak je zarez ili točka. Uz jednu znamenku ispred njega ne
// zna se je li točka decimalna ili dijeli tisuće, pa se takav zapis ne čita.
var (
	zapisPreljeva = regexp.MustCompile(`(?i)^\s*preljev\s*:?\s*(\d{2,4}(?:[.,]\d{1,3})?)\s*m\s*n\.?\s*J\.?\s*m\b`)
	kotaNadMorem  = regexp.MustCompile(`(?i)\d\s*m\s*n\.?\s*J\.?\s*m\b`)
)

// kotaPreljeva čita kotu iz naziva objekta; ok je netočno kad je nema ili ih je
// više, pa se ne zna koja vrijedi.
func kotaPreljeva(naziv string) (kota float64, ok bool) {
	m := zapisPreljeva.FindStringSubmatch(naziv)
	if m == nil || len(kotaNadMorem.FindAllString(naziv, 2)) != 1 {
		return 0, false
	}
	kota, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
	return kota, err == nil
}

// preljevDijela je kota preljeva na dijelu dionice i letva kojoj pripada. Kad
// preljev postoji, a ne zna se koja je kota ili čija je, vraća razlog.
func preljevDijela(p models.SectionPart) (letva string, kota float64, razlog string) {
	var nazivi []string
	for _, o := range p.Objects {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(o.Name)), "preljev") {
			nazivi = append(nazivi, o.Name)
		}
	}
	if len(nazivi) == 0 {
		return "", 0, ""
	}
	if len(nazivi) > 1 {
		return "", 0, "na istom dijelu ih je više"
	}
	kota, ok := kotaPreljeva(nazivi[0])
	if !ok {
		return "", 0, fmt.Sprintf("kota se ne može pročitati iz „%s”", nazivi[0])
	}
	letve := slices.Compact(slices.Sorted(slices.Values(p.StationIDs)))
	if len(letve) != 1 {
		return "", 0, fmt.Sprintf("ne zna se kojoj letvi pripada, na dijelu ih je %d", len(letve))
	}
	return letve[0], kota, ""
}

// kotePreljeva su kote preljeva s dionica, po ID-u letve. Nejasan zapis se
// izostavlja, a razlog ide u dnevnik programa.
func kotePreljeva(dionice []models.Section) map[string]float64 {
	kote, sporne := map[string]float64{}, map[string]bool{}
	izostavi := func(dionica, razlog string) {
		log.Printf("jutarnji vodostaji: preljev na dionici %s nije naveden: %s", dionica, razlog)
	}
	for _, d := range dionice {
		for _, p := range d.Parts {
			letva, kota, razlog := preljevDijela(p)
			if razlog != "" {
				izostavi(d.Code, razlog)
			}
			if letva == "" {
				continue
			}
			if druga, ima := kote[letva]; ima && druga != kota {
				sporne[letva] = true
				izostavi(d.Code, "ista letva na drugom dijelu ima drugu kotu")
			}
			kote[letva] = kota
		}
	}
	for letva := range sporne {
		delete(kote, letva)
	}
	return kote
}

// napomenaPreljeva navodi kote preljeva letava iz tablice, a kad se zna kota
// nule u istom visinskom sustavu, i koliko je to centimetara na letvi. Uz nulu
// na razini mora to bi bila ista brojka, pa se ne piše.
func napomenaPreljeva(stupci []stupacJutra) []string {
	var out []string
	for _, s := range stupci {
		if s.Preljev == nil {
			continue
		}
		decimala := 2
		if int(math.Round(*s.Preljev*1000))%10 != 0 {
			decimala = 3
		}
		tekst := s.imeUNapomeni() + " " + brojHRf(*s.Preljev, decimala) + " m n. J. m."
		if nula, ima := kotaNuleTrst(s.Letva); ima && nula != 0 && !s.Letva.KotaNM {
			tekst += fmt.Sprintf(" (%+d cm na letvi)", int(math.Round((*s.Preljev-nula)*100)))
		}
		out = append(out, tekst)
	}
	if len(out) == 0 {
		return nil
	}
	return []string{"Preljev: " + saTockom(strings.Join(out, ", "))}
}
