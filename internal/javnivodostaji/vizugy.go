// Mađarske letve čita vodoprivredna stranica vizugy.hu. Stranica postaje
// nosi satne vrijednosti zadnja dva tjedna, ali ne u tablici nego u poljima
// koja crta graf:
//
//	Vizallas = new Array(28, 30, 31, …);
//	Idopont  = new Array('2026.09.06. 01:00', '2026.09.06. 02:00', …);
//	Vizhozam = new Array('832,00 m<sup>3</sup>/s', '-', …);
//
// Protok stoji uz svaki sat, poravnat s vodostajem. Nije mjeren: služba ga
// računa iz vodostaja svojom krivuljom, koju obnavlja kako se korito mijenja,
// pa odnos protoka susjednih postaja kroz godine stoji, a odnos vodostaja
// klizi (Paks prema Budimpešti 1990. +30 cm, 2025. −12 cm). Crtica znači da
// protoka nema: Dunaföldvár ga ne javlja, a Barcs ne ispod raspona krivulje.
//
// Vrijeme je mađarsko lokalno, s ljetnim pomakom kao i naše — provjereno na
// preklapanju s arhivskim nizom Budimpešte: sa satnim pomakom ljeti se 33 od
// 33 zajednička sata poklope u dlaku, bez njega tek dio.
//
// Postaja se u adresi imenuje svojom oznakom (AllomasVOA), npr. Budimpešta
// 16496059-97AB-11D4-BB62-00508BA24287.
package javnivodostaji

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
)

// Njihov poslužitelj uz svoj certifikat šalje pogrešan međucertifikat: potpisao
// ga je „e-Szigno RSA OV TLS CA 2026", a poslužitelj prilaže „e-Szigno OV TLS
// CA 2026", drugo tijelo. Preglednici to ne primijete jer pravi međucertifikat
// dovuku sami, po adresi zapisanoj u certifikatu; Go to ne radi, pa bi veza
// pala na provjeri. Zato pravi međucertifikat stoji uz program i dodaje se
// popisu pouzdanih. Provjera time ostaje na snazi, samo joj je dopunjena karika
// koju poslužitelj ne šalje.
//
//go:embed vizugy-ca.pem
var vizugyCA []byte

// vizugyKlijent je HTTP klijent s dopunjenim popisom pouzdanih tijela
var vizugyKlijent = sync.OnceValue(func() *http.Client {
	bazen, err := x509.SystemCertPool()
	if err != nil || bazen == nil {
		bazen = x509.NewCertPool()
	}
	bazen.AppendCertsFromPEM(vizugyCA)
	return javniKlijent(30*time.Second, &tls.Config{RootCAs: bazen})
})

// PodrijetloVizugy je ono što stoji uz očitanje kao izvor
const PodrijetloVizugy = "vizugy.hu"

// AdresaVizugyPostaje je stranica grafa jedne postaje; OrasIdosor je satni niz
const AdresaVizugyPostaje = "https://www.vizugy.hu/"

var (
	reVizugyPostaja = regexp.MustCompile(`(?i)AllomasVOA=([0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12})`)
	reVizugyPolje   = regexp.MustCompile(`(?s)\b%s\s*=\s*new Array\((.*?)\)`)
	// reVizugyNavodnik je jedna vrijednost u navodnicima
	reVizugyNavodnik = regexp.MustCompile(`'([^']*)'`)
)

// Vizugy čita mađarsku stranicu
type Vizugy struct {
	Client *Client // zbog HTTP klijenta
	Base   string  // prazno znači prava stranica; test podmeće svoju
}

// Naziv je vizugy.hu
func (v Vizugy) Naziv() string { return PodrijetloVizugy }

// Prepoznaje adrese mađarske stranice
func (v Vizugy) Prepoznaje(adresa string) bool { return PostajaVizugyIzAdrese(adresa) != "" }

// PostajaVizugyIzAdrese vraća oznaku postaje iz adrese; prazno kad adresa
// nije njihova ili nema oznake
func PostajaVizugyIzAdrese(adresa string) string {
	_, upit := dioIzvora(adresa, "vizugy.hu")
	m := reVizugyPostaja.FindStringSubmatch(upit)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// AdresaVizugy je adresa stranice zadane postaje
func AdresaVizugy(oznaka string) string {
	return stranicaVizugy(AdresaVizugyPostaje, oznaka)
}

// stranicaVizugy je stranica grafa postaje na zadanom poslužitelju
func stranicaVizugy(posluzitelj, oznaka string) string {
	return posluzitelj + "?mapModule=OpGrafikon&AllomasVOA=" + strings.ToUpper(oznaka) + "&mapData=OrasIdosor"
}

// posluziteljVizugy je poslužitelj iz adrese letve. Mađarska služba seli
// stranicu (13. 11. 2026. s www na paks.vizugy.hu), pa se poštuje poddomena
// upisana uz letvu, uvijek preko https.
func posluziteljVizugy(adresa string) string {
	u, ok := adresaIzvora(adresa, "vizugy.hu")
	if !ok {
		return AdresaVizugyPostaje
	}
	return "https://" + strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) + "/"
}

// Ocitanja čita satne vrijednosti postaje s adrese, najstarije prvo. Iz
// adrese se uzimaju poslužitelj (samo vizugy.hu i poddomene) i oznaka
// postaje, a put i ostatak upita sastavlja program.
func (v Vizugy) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	oznaka := PostajaVizugyIzAdrese(adresa)
	if oznaka == "" {
		return nil, fmt.Errorf("adresa nema oznaku postaje (AllomasVOA=…)")
	}
	posluzitelj := posluziteljVizugy(adresa)
	if v.Base != "" {
		posluzitelj = v.Base
	}
	procitano := time.Now()
	b, err := v.dohvati(ctx, stranicaVizugy(posluzitelj, oznaka))
	if err != nil {
		return nil, err
	}
	// Obavijest o preseljenju slijedi se jednom, samo unutar vizugy.hu, pa
	// letve rade i dok su na staroj adresi i kad se služba vrati na nju.
	if nova := preseljenaVizugy(string(b)); nova != "" && nova != posluzitelj && v.Base == "" {
		procitano = time.Now()
		if b, err = v.dohvati(ctx, stranicaVizugy(nova, oznaka)); err != nil {
			return nil, err
		}
	}
	return CitajVizugy(string(b), procitano)
}

// dohvati čita stranicu klijentom koji zna za njihov međucertifikat
func (v Vizugy) dohvati(ctx context.Context, adresa string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adresa, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "goCOP (preuzimanje javnih vodostaja)")
	resp, err := v.klijent().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", adresa, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// klijent je klijent s njihovim međucertifikatom; test podmeće svoj
func (v Vizugy) klijent() *http.Client {
	if v.Client != nil && v.Client.HTTP != nil {
		return v.Client.HTTP
	}
	return vizugyKlijent()
}

// CitajVizugy čita satne vrijednosti iz polja koja stranica crta.
func CitajVizugy(html string, procitano ...time.Time) ([]Redak, error) {
	vrijednosti := poljeNiza(html, "Vizallas")
	vremena := poljeNiza(html, "Idopont")
	protoci := poljeNavodnika(html, "Vizhozam")
	if len(vrijednosti) == 0 || len(vremena) == 0 {
		return nil, bezPoljaVizugy(html)
	}
	n := len(vrijednosti)
	if len(vremena) < n {
		n = len(vremena)
	}
	// Na kraju polja stoje nule za sate koje postaja još nije javila. Nula je
	// inače moguć vodostaj, pa se odbacuje samo taj završni niz nula.
	for n > 0 && strings.TrimSpace(vrijednosti[n-1]) == "0" {
		n--
	}
	var out []Redak
	for i := 0; i < n; i++ {
		v := strings.TrimSpace(vrijednosti[i])
		if v == "" {
			continue
		}
		cm, err := strconv.Atoi(v)
		if err != nil {
			continue
		}
		kad, err := vrijemeVizugy(vremena[i])
		if err != nil {
			continue
		}
		r := Redak{Kad: kad, LevelCm: intPtr(cm)}
		if i < len(protoci) {
			if q, ok := protokVizugy(protoci[i]); ok {
				r.FlowM3s = floatPtr(q)
				r.FlowMetoda = models.FlowMethodKrivulja
				r.FlowBiljeska = "preračunat iz vodostaja krivuljom mađarske službe, s vizugy.hu"
			}
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("polja su prazna — postaja možda ne javlja vodostaj")
	}
	razdvojiPonovljeniSat(out, vrijemeCitanja(procitano), false)
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out, nil
}

// vrijemeVizugy čita trenutak oblika '2026.09.06. 01:00'. Mađarska drži isto
// vrijeme kao i mi, pa se čita u našoj zoni i sprema kao UTC.
func vrijemeVizugy(s string) (time.Time, error) {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "'\""))
	t, err := time.ParseInLocation("2006.01.02. 15:04", s, models.Zagreb)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// poljeNavodnika vadi polje čije su vrijednosti u navodnicima. Protok ima
// decimalni zarez ('832,00 m<sup>3</sup>/s'), pa se ne dijeli po zarezima.
func poljeNavodnika(html, ime string) []string {
	re := regexp.MustCompile(fmt.Sprintf(reVizugyPolje.String(), regexp.QuoteMeta(ime)))
	m := re.FindStringSubmatch(html)
	if m == nil {
		return nil
	}
	var out []string
	for _, n := range reVizugyNavodnik.FindAllStringSubmatch(m[1], -1) {
		out = append(out, n[1])
	}
	return out
}

// protokVizugy čita '832,00 m<sup>3</sup>/s' i '1 001,20 m<sup>3</sup>/s';
// crtica i prazno nisu protok
func protokVizugy(s string) (float64, bool) {
	q, ok := brojSDecimalnimZarezom(s)
	if !ok || q < 0 {
		return 0, false
	}
	return q, true
}

// poljeNiza vadi sadržaj jednog polja i dijeli ga po zarezima
func poljeNiza(html, ime string) []string {
	re := regexp.MustCompile(fmt.Sprintf(reVizugyPolje.String(), regexp.QuoteMeta(ime)))
	m := re.FindStringSubmatch(html)
	if m == nil {
		return nil
	}
	return strings.Split(m[1], ",")
}

// bezPoljaVizugy: greška kad stranica nema polja s vodostajima
func bezPoljaVizugy(html string) error {
	if nova := preseljenaVizugy(html); nova != "" {
		return fmt.Errorf("mađarska stranica preselila se na %s, a ni ondje nema vodostaja", nova)
	}
	return fmt.Errorf("na stranici nema polja s vodostajima — je li se stranica promijenila?")
}

// reVizugySeli je preusmjeravanje stranice na novu adresu
var reVizugySeli = regexp.MustCompile(`(?i)<meta[^>]+http-equiv="refresh"[^>]+url=([^"'\s>]+)`)

// preseljenaVizugy: kad je stranica samo obavijest o preseljenju na drugi
// poslužitelj vizugy.hu, taj poslužitelj („https://paks.vizugy.hu/”);
// inače, i za preseljenje izvan vizugy.hu, prazno
func preseljenaVizugy(html string) string {
	m := reVizugySeli.FindStringSubmatch(html)
	if m == nil {
		return ""
	}
	if _, ok := adresaIzvora(m[1], "vizugy.hu"); !ok {
		return ""
	}
	return posluziteljVizugy(m[1])
}
