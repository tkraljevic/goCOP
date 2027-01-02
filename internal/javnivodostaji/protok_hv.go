// Protok s javne stranice Hrvatskih voda. Vodostaj i protok ondje stoje na
// dvije različite stranice: vodostaj na onoj koju čita Ocitanja, a protok na
// mobilnoj, pod „Pregled protoka postaje". Nema ga svaka letva — objavljuje
// se ondje gdje postoji krivulja koju služba održava.
//
// Zato se protok dohvaća zasebno i pridružuje vodostaju po trenutku: letva
// koja ga nema i dalje radi kao i dosad, a letva koja ga ima dobiva ga uz
// vodostaj, bez ijednog dodatnog upisa u kartici.
package javnivodostaji

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
)

// AdresaProtokaPostaje je stranica protoka jedne postaje
const AdresaProtokaPostaje = "https://mvodostaji.voda.hr/Home/PregledProtokaPostaje"

// separatorTisucicaHV je razmak ili točka između tisućica u tablici Hrvatskih
// voda (npr. „1 001,20” ili „1.001,20”).
const separatorTisucicaHV = `(?:` + razmakTisucica + `|\.)`

// reProtokRedak prepoznaje redak tablice protoka: datum s dvoznamenkastom
// godinom, sat i vrijednost sa zarezom, po želji s razmakom ili točkom između
// tisućica. Skupina ispred razdjelnika ima do tri znamenke i ne počinje nulom,
// da se „0.125” ne pročita kao 125. Trend se ne čita, izvodi se iz vrijednosti.
var reProtokRedak = regexp.MustCompile(
	`(\d{2})\.(\d{2})\.(\d{2})\.?\s+(\d{1,2}):(\d{2})\s+(-?(?:[1-9]\d{0,2}(?:` + separatorTisucicaHV + `\d{3})+|\d+)(?:,\d+)?)`)

// AdresaProtoka je adresa stranice protoka za zadanu postaju
func AdresaProtoka(p Postaja) string {
	sektor := p.Sektor
	if sektor <= 0 {
		sektor = 1
	}
	return AdresaProtokaPostaje + "?sektorID=" + strconv.Itoa(sektor) +
		"&bpID=0&postajaID=" + strconv.Itoa(p.ID)
}

// Protoci čita protok postaje s javne stranice, najstarije prvo. Letva koja
// protok ne objavljuje vraća prazno bez greške — to nije kvar nego stanje.
func (c *Client) Protoci(ctx context.Context, p Postaja) ([]Redak, error) {
	adresa := AdresaProtoka(p)
	if c.Base != "" {
		adresa = c.Base + "/Home/PregledProtokaPostaje?sektorID=" +
			strconv.Itoa(max(p.Sektor, 1)) + "&bpID=0&postajaID=" + strconv.Itoa(p.ID)
	}
	procitano := time.Now()
	b, err := c.dohvati(ctx, adresa)
	if err != nil {
		return nil, err
	}
	return CitajProtokHV(string(b), procitano)
}

// CitajProtokHV razlaže tablicu protoka. Vrijeme je lokalno, kao i na letvi.
func CitajProtokHV(html string, procitano ...time.Time) ([]Redak, error) {
	if strings.Contains(html, "an error occurred") {
		return nil, fmt.Errorf("stranica je javila grešku umjesto podataka")
	}
	// Oznake se prvo maknu, ali granice ćelija ostaju odvojene novim retkom
	// da se broj ne bi spojio sa sljedećim stupcem.
	tekst := tekstTabliceHV(html)

	var out []Redak
	for _, m := range reProtokRedak.FindAllStringSubmatch(tekst, -1) {
		d, _ := strconv.Atoi(m[1])
		mj, _ := strconv.Atoi(m[2])
		g, _ := strconv.Atoi(m[3])
		h, _ := strconv.Atoi(m[4])
		min, _ := strconv.Atoi(m[5])
		s := strings.ReplaceAll(reSepTisucicaHV.ReplaceAllString(m[6], ""), ",", ".")
		q, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		kad := time.Date(2000+g, time.Month(mj), d, h, min, 0, 0, models.Zagreb)
		out = append(out, Redak{Kad: kad.UTC(), FlowM3s: floatPtr(q)})
	}
	razdvojiPonovljeniSat(out, vrijemeCitanja(procitano), true)
	return out, nil
}

// tekstTabliceHV uklanja HTML oznake čuvajući granice ćelija novim retkom,
// kako se broj u ćeliji ne bi spojio sa sljedećim stupcem.
func tekstTabliceHV(html string) string {
	dijelovi := reCelijeHV.Split(html, -1)
	retci := make([]string, 0, len(dijelovi))
	for _, d := range dijelovi {
		cisto := strings.Join(strings.Fields(reOznakeHV.ReplaceAllString(d, " ")), " ")
		if cisto != "" {
			retci = append(retci, cisto)
		}
	}
	return strings.Join(retci, "\n")
}

var (
	reOznakeHV      = regexp.MustCompile(`<[^>]+>`)
	reCelijeHV      = regexp.MustCompile(`(?i)</?(?:td|th|tr)\b[^>]*>`)
	reSepTisucicaHV = regexp.MustCompile(separatorTisucicaHV)
)

// reSektorAdrese čita sektor obrane iz adrese postaje
var reSektorAdrese = regexp.MustCompile(`(?i)sektorID=(\d+)`)

// SektorIzAdrese vraća sektor iz adrese javne stranice; 0 kad ga nema
func SektorIzAdrese(adresa string) int {
	m := reSektorAdrese.FindStringSubmatch(adresa)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// dopuniProtokom pridružuje protok s javne stranice Hrvatskih voda
// vodostajima po trenutku
func dopuniProtokom(vodostaji, protoci []Redak) []Redak {
	return dopuniProtokomIz(vodostaji, protoci, "preračunat iz vodostaja krivuljom službe, s javne stranice")
}

// dopuniProtokomIz pridružuje protok vodostajima po trenutku. Trenutak koji
// vodostaj nema ne dodaje se: protok bez vodostaja nije očitanje letve nego
// pola podatka. Biljeska kaže odakle je protok.
func dopuniProtokomIz(vodostaji, protoci []Redak, biljeska string) []Redak {
	if len(protoci) == 0 {
		return vodostaji
	}
	po := make(map[int64]float64, len(protoci))
	for _, p := range protoci {
		if p.FlowM3s != nil {
			po[p.Kad.Unix()] = *p.FlowM3s
		}
	}
	for i := range vodostaji {
		if q, ima := po[vodostaji[i].Kad.Unix()]; ima {
			vodostaji[i].FlowM3s = floatPtr(q)
			// Ondje se protok ne mjeri nego računa: isti vodostaj daje isti
			// protok, uvijek. Bez te oznake bi se poslije čitao kao mjerenje
			// jednako vrijedno onome s elektrane ili s krila.
			vodostaji[i].FlowMetoda = models.FlowMethodKrivulja
			vodostaji[i].FlowBiljeska = biljeska
		}
	}
	return vodostaji
}
