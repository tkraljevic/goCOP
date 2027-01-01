// DanubeHIS (ICPDR, danubehis.org) objavljuje operativne satne vodostaje
// postaja cijelog sliva, među njima i mađarskih, koje OVF šalje izravno.
// Stranica postaje bez prijave pokazuje zadnjih 25 satnih vrijednosti:
//
//	<td class="views-field views-field-time">2026-09-30 08:00</td>
//	<td class="views-field views-field-value …">-37</td>
//	<td class="views-field views-field-unit">cm</td>
//	<td class="views-field views-field-description">Current water level</td>
//
// Vrijeme je u zoni Europe/Vienna, istoj kao naša.
//
// Protok postaje (Current river discharge) je na istoj stranici uz upit
// ?symbol[Q]=Q. Čita se uz vodostaj, kad ga postaja ima; slovačke postaje
// (SHMÚ) se preko DanubeHIS-a ne daju preuzeti ni s prijavom, pa se njihovi
// satni vodostaji i protoci skupljaju ovako, sat po sat (Odluke (9. 12. 2026.)).
//
// Mađarskim letvama služi kao rezerva: vizugy.hu zna satima stati za sve
// postaje odjednom (29. i 30. 9. 2026. od 18 h, pa od 2 h), a DanubeHIS iste
// brojke ima sat-dva iza mjerenja. Podaci su sirovi (licenca CC BY-NC-SA 4.0,
// u NOTICE), isti kao na vizugy.hu.
package javnivodostaji

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
)

// PodrijetloDanubeHIS je ono što stoji uz očitanje kao izvor
const PodrijetloDanubeHIS = "danubehis.org"

// AdresaDanubeHISPostaje je stranica rezultata postaje; iza nje ide oznaka
const AdresaDanubeHISPostaje = "https://www.danubehis.org/results/"

var (
	reDanubeHISPostaja = regexp.MustCompile(`(?i)^/results/([A-Z]{2}[0-9A-Z]+_HYDRO)(?:/|$)`)
	reDanubeHISRedak   = redakDanubeHIS("cm", "Current water level")
	reDanubeHISProtok  = redakDanubeHIS("m³/s", "Current river discharge")
)

// brojDanubeHIS čita vrijednost iz tablice. Decimalni znak je točka, pa
// zarez ili razmak (običan, nelomljivi, uski) dijele tisućice: „1,234.5”.
func brojDanubeHIS(s string) (float64, error) {
	return strconv.ParseFloat(strings.NewReplacer(",", "", " ", "", "\u00a0", "", "\u202f", "", "\u2009", "").Replace(s), 64)
}

// redakDanubeHIS je redak tablice rezultata zadane jedinice i opisa: vrijeme
// u jednoj ćeliji, vrijednost u sljedećoj.
func redakDanubeHIS(jedinica, opis string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)views-field-time"\s*>\s*(\d{4}-\d{2}-\d{2} \d{2}:\d{2})\s*</td>\s*<td[^>]*views-field-value[^>]*>\s*(-?\d+(?:[, \x{00A0}\x{202F}\x{2009}]\d{3})*(?:\.\d+)?)\s*</td>\s*<td[^>]*views-field-unit"\s*>\s*` +
		regexp.QuoteMeta(jedinica) + `\s*</td>\s*<td[^>]*views-field-description"\s*>\s*` + regexp.QuoteMeta(opis))
}

// RezervaDanubeHIS su mađarske letve i njihove oznake na DanubeHIS-u. Kad
// vizugy.hu kasni, sati koji letvi nedostaju uzimaju se odande.
var RezervaDanubeHIS = map[string]string{
	"nagybajcs":     "HU442502_HYDRO",
	"komarom":       "HU442522_HYDRO",
	"esztergom":     "HU442025_HYDRO",
	"budapest":      "HU442027_HYDRO",
	"dunafoldvar":   "HU442029_HYDRO",
	"paks":          "HU442030_HYDRO",
	"baja":          "HU442031_HYDRO",
	"mohacs":        "HU442032_HYDRO",
	"letenye":       "HU446501_HYDRO",
	"dravaszabolcs": "HU446503_HYDRO",
}

// RezervaNakon je koliko zadnje očitanje s vizugy.hu smije biti staro prije
// nego se posegne za DanubeHIS-om; vizugy obično kasni sat-dva.
const RezervaNakon = 2 * time.Hour

// DanubeHIS čita stranicu postaje na danubehis.org
type DanubeHIS struct {
	Client *Client
	Base   string // prazno znači prava stranica; test podmeće svoju
	// BezProtoka: samo vodostaji. Rezerva protok čita zasebno, sa svojim
	// rokom (protokRezerve).
	BezProtoka bool
}

// Naziv je danubehis.org
func (d DanubeHIS) Naziv() string { return PodrijetloDanubeHIS }

// Prepoznaje adrese stranica postaja na DanubeHIS-u
func (d DanubeHIS) Prepoznaje(adresa string) bool { return PostajaDanubeHISIzAdrese(adresa) != "" }

// PostajaDanubeHISIzAdrese vraća oznaku postaje (npr. HU442522_HYDRO)
func PostajaDanubeHISIzAdrese(adresa string) string {
	put, _ := dioIzvora(adresa, "danubehis.org")
	m := reDanubeHISPostaja.FindStringSubmatch(put)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// AdresaDanubeHIS je stranica satnih vodostaja zadane postaje
func AdresaDanubeHIS(oznaka string) string {
	return AdresaDanubeHISPostaje + strings.ToUpper(oznaka) + "/h"
}

// AdresaDanubeHISProtok je stranica satnih protoka zadane postaje
func AdresaDanubeHISProtok(oznaka string) string {
	return AdresaDanubeHISPostaje + strings.ToUpper(oznaka) + upitProtoka
}

const upitProtoka = "?symbol%5BQ%5D=Q"

// Ocitanja čita zadnje satne vodostaje postaje s adrese, najstarije prvo, i
// uz njih protok kad ga postaja ima. Iz adrese se uzima samo oznaka postaje;
// stranica se čita s danubehis.org.
func (d DanubeHIS) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	oznaka := PostajaDanubeHISIzAdrese(adresa)
	if oznaka == "" {
		return nil, fmt.Errorf("adresa nema oznaku postaje (…/results/XX…_HYDRO)")
	}
	vodostaji := AdresaDanubeHIS(oznaka)
	if d.Base != "" {
		vodostaji = d.Base + "/results/" + oznaka + "/h"
	}
	procitano := time.Now()
	b, err := d.klijent().dohvati(ctx, vodostaji)
	if err != nil {
		return nil, err
	}
	out, err := CitajDanubeHIS(string(b), procitano)
	if err != nil {
		return nil, err
	}
	if !d.BezProtoka {
		_ = d.dodajProtok(ctx, oznaka, out) // vodostaj vrijedi i bez protoka, a dnevnik je razlog već zabilježio
	}
	return out, nil
}

func (d DanubeHIS) klijent() *Client { return cmp.Or(d.Client, &Client{}) }

// dodajProtok upisuje uz vodostaje protok istog sata sa stranice protoka.
// Protok je dodatak: kad ga postaja nema ili se stranica ne javi, dnevnik to
// jednom zabilježi. Greška kaže samo da se stranica ne javlja.
func (d DanubeHIS) dodajProtok(ctx context.Context, oznaka string, redci []Redak) error {
	protoci := AdresaDanubeHISProtok(oznaka)
	if d.Base != "" {
		protoci = d.Base + "/results/" + oznaka + upitProtoka
	}
	procitano := time.Now()
	b, err := d.klijent().dohvati(ctx, protoci)
	if err != nil {
		javiBezProtoka(oznaka, fmt.Sprintf("stranica protoka se ne javlja (%v)", err))
		return err
	}
	q := CitajDanubeHISProtok(string(b), procitano)
	if len(q) == 0 {
		javiBezProtoka(oznaka, "na stranici protoka nema tablice protoka; je li se stranica promijenila?")
	}
	dodajProtokDanubeHIS(redci, q)
	return nil
}

// bezProtoka pamti postaje za koje je dnevnik već javio da protoka nema,
// da se ista poruka ne ponavlja svaki sat
var bezProtoka sync.Map

func javiBezProtoka(oznaka, razlog string) {
	if _, bilo := bezProtoka.LoadOrStore(oznaka, true); !bilo {
		log.Printf("javni vodostaji: DanubeHIS %s: vodostaj preuzet bez protoka: %s", oznaka, razlog)
	}
}

// CitajDanubeHISProtok čita protoke s tablice rezultata, po punom satu (UTC,
// unix sekunde).
func CitajDanubeHISProtok(html string, procitano ...time.Time) map[int64]float64 {
	var redci []Redak
	for _, m := range reDanubeHISProtok.FindAllStringSubmatch(html, -1) {
		kad, err := time.ParseInLocation("2006-01-02 15:04", m[1], models.Zagreb)
		if err != nil {
			continue
		}
		if q, err := brojDanubeHIS(m[2]); err == nil && q >= 0 {
			redci = append(redci, Redak{Kad: kad.UTC(), FlowM3s: floatPtr(q)})
		}
	}
	razdvojiPonovljeniSat(redci, vrijemeCitanja(procitano), true)
	out := map[int64]float64{}
	for _, r := range samoPuniSati(redci) {
		out[r.Kad.Unix()] = *r.FlowM3s
	}
	return out
}

// dodajProtokDanubeHIS upisuje protok uz vodostaj istog sata.
func dodajProtokDanubeHIS(redci []Redak, protoci map[int64]float64) {
	for i := range redci {
		if q, ok := protoci[redci[i].Kad.Unix()]; ok {
			redci[i].FlowM3s = floatPtr(q)
			redci[i].FlowMetoda = models.FlowMethodKrivulja
			redci[i].FlowBiljeska = "preračunat iz vodostaja krivuljom službe, s " + PodrijetloDanubeHIS
		}
	}
}

// CitajDanubeHIS čita tablicu rezultata; zadržava samo trenutne vodostaje.
func CitajDanubeHIS(html string, procitano ...time.Time) ([]Redak, error) {
	var out []Redak
	for _, m := range reDanubeHISRedak.FindAllStringSubmatch(html, -1) {
		kad, err := time.ParseInLocation("2006-01-02 15:04", m[1], models.Zagreb)
		if err != nil {
			continue
		}
		v, err := brojDanubeHIS(m[2])
		if err != nil {
			continue
		}
		out = append(out, Redak{Kad: kad.UTC(), LevelCm: intPtr(int(v))})
	}
	razdvojiPonovljeniSat(out, vrijemeCitanja(procitano), true)
	out = samoPuniSati(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("na stranici nema tablice vodostaja — je li se stranica promijenila?")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out, nil
}
