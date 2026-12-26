package web

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"gocop/internal/models"
)

// vrijednostDanas je današnje očitanje u retku obilaska i kartice „Moje
// letve”: vodostaj, a bez njega ledena pojava (letva pod ledom).
func vrijednostDanas(d *models.Reading) string {
	switch {
	case d.LevelCm != nil:
		return fmt.Sprintf("%d cm", *d.LevelCm)
	case d.ImaLed():
		return models.NazivLeda(d.Led)
	}
	return ""
}

// Obilazak su moje letve na vrhu popisa Očitanja: što je danas već upisano,
// koliko je ostalo i gumb do prve neočitane. Prenesen sa stranice Teren
// (Odluke (14. 11. 2026.)); „danas” znači samo očitanje koje je upisao čovjek.
type Obilazak struct {
	Letve       []RedakObilaska
	Ocitano     int
	Poznato     int // letve za koje se zna jesu li danas očitane
	Nepoznato   int // letve za koje se današnje očitanje nije dalo pročitati
	Postotak    int
	NastaviURL  string // prva letva redom obilaska koja danas još nije očitana
	NastaviIme  string
	Neprocitano string // poruka iznad popisa kad se dio podataka nije dao pročitati
}

// RedakObilaska je jedna moja letva u obilasku
type RedakObilaska struct {
	G         models.GaugeSummary
	Danas     string // „07:10 · Ivo Proba” kad je danas očitana
	Nepoznato bool   // ne zna se je li danas očitana (greška čitanja)
	Vrijed    string // današnji vodostaj
	Obicno    string // „obično oko 07:25”
	UpisURL   string // upis s povratkom na isti popis; prazno kad osoba ovdje ne smije upisati
}

// slozObilazak slaže obilazak iz mojih letava redom obilaska; bez mojih
// letava nema ni obilaska. „Upiši” i „Nastavi obilazak” vode samo na letve
// na koje osoba smije upisati. Letve za koje se ne zna jesu li danas
// očitane ne broje se ni kao obavljene ni kao neobavljene, ali na njih se i
// dalje može upisati.
func slozObilazak(letve []models.GaugeSummary, povratak string, sad time.Time, smije func(models.GaugeSummary) bool) *Obilazak {
	if len(letve) == 0 {
		return nil
	}
	o := &Obilazak{}
	for _, g := range letve {
		r := redakObilaska(g, povratak, sad, smije)
		dodajURedObilaska(o, g, r)
	}
	if o.Poznato > 0 {
		o.Postotak = o.Ocitano * 100 / o.Poznato
	}
	if o.Nepoznato > 0 {
		o.Neprocitano = "Za dio letava trenutačno se ne zna jesu li danas očitane. Provjeri prije upisa."
	}
	return o
}

func redakObilaska(g models.GaugeSummary, povratak string, sad time.Time, smije func(models.GaugeSummary) bool) RedakObilaska {
	r := RedakObilaska{G: g, Nepoznato: g.DanasNepoznato}
	if smije(g) {
		r.UpisURL = g.NewURL + "&back=" + url.QueryEscape(povratak)
	}
	if t := g.UsualTime(); t != "" {
		r.Obicno = "obično oko " + t
	}
	if d := g.Danas; d != nil {
		r.Danas = kadOcitano(d.MeasuredAt, sad)
		if ime := strings.TrimSpace(d.Observer); ime != "" {
			r.Danas += " · " + ime
		}
		r.Vrijed = vrijednostDanas(d)
	}
	return r
}

func dodajURedObilaska(o *Obilazak, g models.GaugeSummary, r RedakObilaska) {
	switch {
	case r.Nepoznato:
		o.Nepoznato++
	case r.Danas != "":
		o.Poznato++
		o.Ocitano++
	default:
		o.Poznato++
		if o.NastaviURL == "" && r.UpisURL != "" {
			o.NastaviURL, o.NastaviIme = r.UpisURL, g.Name
		}
	}
	o.Letve = append(o.Letve, r)
}
