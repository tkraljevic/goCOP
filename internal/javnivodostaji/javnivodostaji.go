// Paket javnivodostaji preuzima očitanja s javnih stranica vodostaja. Isto
// što operater danas zalijepi rukom, samo da program to sam napravi svaki sat
// za letve koje su za to označene.
//
// Letva pamti adresu svoje javne stranice, a čitač se bira po adresi: za
// vodostaji.voda.hr Hrvatske vode, a za mađarske i srpske letve njihove
// službe, svaka sa svojim oblikom stranice — dodaju se kao novi Izvor bez
// diranja letve.
//
// Stranice nemaju službeni API: čitaju se onako kako ih čita i sam
// preglednik, pa promjena stranice ruši i ovo — zato se svaki neuspjeh vidi
// na letvi, a ne guta tiho.
package javnivodostaji

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/models"
)

// Podrijetlo je ono što stoji uz očitanje s Hrvatskih voda kao izvor
const Podrijetlo = "vodostaji.voda.hr"

// ZadaniBase je adresa javne stranice Hrvatskih voda
const ZadaniBase = "https://vodostaji.voda.hr"

// Izvor je jedna javna stranica vodostaja: prepoznaje svoje adrese i zna
// s njih pročitati očitanja letve
type Izvor interface {
	// Naziv je ono što stoji uz očitanje kao podrijetlo, npr. vodostaji.voda.hr
	Naziv() string
	// Prepoznaje javlja je li adresa s ove stranice
	Prepoznaje(adresa string) bool
	// Ocitanja čita zadnja očitanja letve s te adrese, najstarije prvo
	Ocitanja(ctx context.Context, adresa string) ([]Redak, error)
}

// reHVPostaja vadi broj postaje iz adrese Hrvatskih voda, npr.
// https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje?sektorID=2&bpID=34&postajaID=424
var reHVPostaja = regexp.MustCompile(`(?i)postajaID=(\d+)`)

// Naziv je vodostaji.voda.hr
func (c *Client) Naziv() string { return Podrijetlo }

// Prepoznaje adrese s vodostaji.voda.hr i mvodostaji.voda.hr
func (c *Client) Prepoznaje(adresa string) bool {
	return PostajaIzAdrese(adresa) > 0
}

// PostajaIzAdrese vraća broj postaje iz adrese Hrvatskih voda; 0 kad
// adresa nije njihova ili nema broja
func PostajaIzAdrese(adresa string) int {
	u, ok := adresaNaPosluzitelju(adresa, "vodostaji.voda.hr", "mvodostaji.voda.hr")
	if !ok {
		return 0
	}
	return brojPostajeHV(u)
}

// brojPostajeHV čita postajaID iz upita ili oznake iza # adrese Hrvatskih voda
func brojPostajeHV(u *url.URL) int {
	m := reHVPostaja.FindStringSubmatch(u.RawQuery + "#" + u.Fragment)
	if m == nil {
		return 0
	}
	id, _ := strconv.Atoi(m[1])
	return id
}

// OcitanjaSAdrese čita očitanja postaje čija je adresa zadana
func (c *Client) OcitanjaSAdrese(ctx context.Context, adresa string) ([]Redak, error) {
	id := PostajaIzAdrese(adresa)
	if id <= 0 {
		return nil, fmt.Errorf("adresa nema broj postaje (postajaID=…)")
	}
	return c.Ocitanja(ctx, id)
}

// AdresaStranice je adresa stranice postaje kakvu otvara preglednik.
// Pregled po postaji postoji samo na mobilnoj stranici i traži sektor
// obrane od poplava: bez njega, ili s tuđim, poslužitelj javi grešku.
// Branjeno područje ne provjerava, pa ostaje nula.
const AdresaStranice = "https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje"

// AdresaPopisa je popis postaja jednog sektora, odakle se vidi kojem
// sektoru koja postaja pripada
const AdresaPopisa = "https://mvodostaji.voda.hr/Home/PregledVodostaja"

// Sektori su oznake sektora obrane od poplava na javnoj stranici, istim
// redom kao i kod nas: A je 1, B je 2, sve do F
var Sektori = []string{"A", "B", "C", "D", "E", "F"}

// AdresaPostaje je adresa koju obrazac letve nudi za postaju s popisa.
// Bez sektora ostaje stara adresa: preuzimanje iz nje čita broj postaje,
// ali preglednik ju ne otvara, pa se sektor traži kad god se može.
func AdresaPostaje(p Postaja) string {
	// Bez sektora stranica postaje ne radi, ali adresa ipak ide na isti
	// poslužitelj i nosi broj postaje: po njemu se očitanje uzme s popisa.
	// Stara zamjenska adresa na vodostaji.voda.hr vraćala je 404 za svaku
	// postaju, pa i za one koje inače rade — letva upisana bez sektora
	// dobivala je mrtvu adresu.
	return AdresaStranice + "?sektorID=" + strconv.Itoa(p.Sektor) +
		"&bpID=0&postajaID=" + strconv.Itoa(p.ID)
}

// krugLetvi je ono što letve jednog kruga dijele
type krugLetvi struct {
	popis   popisKruga
	rezerva rezervaKruga
}

// popisKruga je popis postaja Hrvatskih voda kakav vrijedi za očitanja jednog
// kruga. Čita se jednom; kad čitanje na početku kruga ne uspije, pokuša se još
// jednom kad ga prva letva zatreba. Više od toga ne, da krug ne čeka popis
// iznova za svaku letvu.
type popisKruga struct {
	procitan bool
	pokusaja int
	kad      time.Time // kad je zatražen; vodostaj za kasniji sat još nije konačan
	postaje  []Postaja
}

// pokusajaPopisa je koliko se najviše puta u krugu traži popis
const pokusajaPopisa = 2

// procitajPopis čita popis na početku kruga koji ima letvu s njega. Krug zna
// trajati minutama, a popis oko :49 nosi već idući puni sat: pročitan tek
// kad neka stranica zakaže, ne bi dao ništa za upis.
func (u *Uvoznik) procitajPopis(ctx context.Context, letve []models.Station, popis *popisKruga) {
	for i := range letve {
		if _, ok := brojNaPopisu(adresaPreuzimanja(&letve[i])); ok {
			u.postajeKruga(ctx, popis)
			return
		}
	}
}

// popisVrijedi je koliko vodostaj s popisa smije biti star da preuzimanje
// vrijedi kao uspješno
const popisVrijedi = 2 * time.Hour

// rokPopisa je koliko se čeka popis postaja
const rokPopisa = 8 * time.Second

// postajeKruga čita popis pri prvom pozivu u krugu, i pri drugom ako prvi put
// nije uspjelo
func (u *Uvoznik) postajeKruga(ctx context.Context, popis *popisKruga) []Postaja {
	if popis.procitan || popis.pokusaja >= pokusajaPopisa {
		return popis.postaje
	}
	popis.pokusaja++
	ctx, otkazi := context.WithTimeout(ctx, rokPopisa)
	defer otkazi()
	popis.kad = time.Now()
	postaje, err := u.Client.popis(ctx)
	if err != nil {
		u.Zapisnik("javni vodostaji: popis postaja Hrvatskih voda: %v", err)
	}
	popis.procitan, popis.postaje = err == nil, postaje
	return postaje
}

// sPopisa vraća zadnje očitanje postaje s javnog popisa. Stranice nekih
// postaja pucaju — Sotin, Mohovo, Siga i Petreš, jedine četiri koje nisu ni u
// jednom sektoru obrane, javljaju grešku u svih šest sektora — a popis im
// vrijednost ipak nosi. Jedno očitanje na sat dovoljno je da se letva u
// prognozi ispravi prema mjerenju; niza unatrag odande nema.
func (u *Uvoznik) sPopisa(ctx context.Context, popis *popisKruga, adresa string) (Redak, bool) {
	id, ok := brojNaPopisu(adresa)
	if !ok {
		return Redak{}, false
	}
	for _, p := range u.postajeKruga(ctx, popis) {
		if p.ID != id || p.ZadnjeCm == nil {
			continue
		}
		kad, ok := vrijemeSPopisa(p.Zadnje, popis.kad)
		return Redak{Kad: kad, LevelCm: p.ZadnjeCm}, ok
	}
	return Redak{}, false
}

// brojNaPopisu je broj postaje iz adrese letve, pod kojim je i na popisu
func brojNaPopisu(adresa string) (int, bool) {
	m := reStranicaPostaje.FindStringSubmatch(adresa)
	if m == nil {
		return 0, false
	}
	id, err := strconv.Atoi(m[1])
	return id, err == nil
}

// reVrijemePopisa čita "23.09.2026. 12:00 h" kako popis piše vrijeme.
var reVrijemePopisa = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4})\.?\s+(\d{1,2}):(\d{2})`)

// vrijemeSPopisa čita vrijeme s popisa postaja u UTC; u jesenskom satu koji
// dolazi dvaput bira raniji (ljetni) dok kasniji (zimski) još nije došao.
func vrijemeSPopisa(s string, procitano time.Time) (time.Time, bool) {
	m := reVrijemePopisa.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	d, _ := strconv.Atoi(m[1])
	mj, _ := strconv.Atoi(m[2])
	g, _ := strconv.Atoi(m[3])
	h, _ := strconv.Atoi(m[4])
	min, _ := strconv.Atoi(m[5])
	r := []Redak{{Kad: time.Date(g, time.Month(mj), d, h, min, 0, 0, models.Zagreb).UTC()}}
	razdvojiPonovljeniSat(r, procitano, true)
	return r[0].Kad, true
}

// reStranicaPostaje vadi brojeve postaja s popisa jednog sektora
var reStranicaPostaje = regexp.MustCompile(`postajaID=(\d+)`)

// SektoriPostaja vraća u kojem je sektoru koja postaja. Popis se čita
// jednom po sektoru i pamti: mijenja se onoliko rijetko koliko i sami
// sektori obrane od poplava.
func (c *Client) SektoriPostaja(ctx context.Context) (map[int]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sektori != nil && time.Since(c.sektoriOd) < 24*time.Hour {
		return c.sektori, nil
	}
	nadjeno := map[int]int{}
	for sektor := 1; sektor <= len(Sektori); sektor++ {
		b, err := c.dohvati(ctx, AdresaPopisa+"?sektorID="+strconv.Itoa(sektor)+"&bpID=0")
		if err != nil {
			return nil, err
		}
		for _, m := range reStranicaPostaje.FindAllStringSubmatch(string(b), -1) {
			id, _ := strconv.Atoi(m[1])
			if id > 0 {
				nadjeno[id] = sektor
			}
		}
	}
	if len(nadjeno) == 0 {
		return nil, fmt.Errorf("popis postaja po sektorima je prazan — je li se stranica promijenila?")
	}
	c.sektori, c.sektoriOd = nadjeno, time.Now()
	return nadjeno, nil
}

// NadjiSektor javlja u kojem je sektoru zadana postaja
func (c *Client) NadjiSektor(ctx context.Context, postajaID int) (int, error) {
	po, err := c.SektoriPostaja(ctx)
	if err != nil {
		return 0, err
	}
	if s := po[postajaID]; s > 0 {
		return s, nil
	}
	return 0, fmt.Errorf("postaje %d nema na javnom popisu po sektorima", postajaID)
}

// dohvati čita stranicu onako kako bi ju pročitao i preglednik
func (c *Client) dohvati(ctx context.Context, adresa string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adresa, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "goCOP (preuzimanje javnih vodostaja)")
	resp, err := c.klijent().Do(req)
	if err != nil {
		return nil, objasniTLS(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", adresa, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// objasniTLS dopisuje uz grešku provjere certifikata tko ga je potpisao.
// Bez toga poruka glasi samo „signed by unknown authority“ i ne razlikuje
// dva posve različita slučaja: da tuđa stranica šalje manjkav lanac, i da
// promet netko usput presreće — službena mreža s pregledom prometa svaki
// certifikat zamijeni svojim. Ime potpisnika odmah kaže koji je.
func objasniTLS(err error) error {
	var nepoznat x509.UnknownAuthorityError
	if !errors.As(err, &nepoznat) || nepoznat.Cert == nil {
		return err
	}
	potpisnik := strings.TrimSpace(nepoznat.Cert.Issuer.CommonName)
	if potpisnik == "" {
		potpisnik = nepoznat.Cert.Issuer.String()
	}
	return fmt.Errorf("%w — certifikat je potpisao %q, a ovom računalu taj potpisnik nije poznat"+
		" (ili mreža presreće promet, ili računalu nedostaje korijenski certifikat)", err, potpisnik)
}

var reNaslovStranice = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// naslovStranice je tekst iz <title> u jednom retku; prazno kad ga nema.
func naslovStranice(tijelo string) string {
	m := reNaslovStranice.FindStringSubmatch(tijelo)
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
}

// stranicaUmjestoDatoteke prepoznaje web-stranicu koja je stigla umjesto
// datoteke. Tako poslužitelj s kodom 200 javlja da je izvor ugašen ili u
// održavanju (noel.gv.at 21. 10. 2026.), pa poruka ne smije pitati je li se
// oblik datoteke promijenio. Vraća stranicu opisanu za poruku.
func stranicaUmjestoDatoteke(tijelo string) (string, bool) {
	pocetak := strings.ToLower(strings.TrimLeft(tijelo[:min(len(tijelo), 256)], "\ufeff \t\r\n"))
	if !strings.HasPrefix(pocetak, "<!doctype html") && !strings.HasPrefix(pocetak, "<html") {
		return "", false
	}
	if naslov := naslovStranice(tijelo); naslov != "" {
		return "web-stranicu „" + naslov + "”", true
	}
	return "web-stranicu bez naslova", true
}

// Postaja je jedna postaja s javnog popisa
type Postaja struct {
	ID       int    `json:"PostajaID"`
	Sektor   int    `json:"-"` // sektor obrane od poplava, za adresu stranice
	Sifra    string `json:"Sifra"`
	Naziv    string `json:"Naziv"`
	ZadnjeCm *int   `json:"ZadnjeOcitanjeVrijednost"`
	Zadnje   string `json:"ZadnjeOcitanje"`
}

// Redak je jedno satno očitanje s javne stranice, vrijeme u UTC
type Redak struct {
	Kad     time.Time
	LevelCm *int
	// SirovoCm je vrijednost mjernog uređaja kad je LevelCm ispravljen po
	// ručnom očitanju (ispravak.go); izvor ga ne puni.
	SirovoCm *int
	// Ispravak je za koliko je LevelCm ispravljen po ručnom očitanju, bez
	// umjerenja uređaja; po njemu se protoku izvora zna vrijedi li
	// (protokUzIspravak). Ne upisuje se.
	Ispravak int
	TempC    *float64
	FlowM3s  *float64
	// Kako je protok nastao kod onoga tko ga objavljuje. Izvor koji to zna
	// neka to i kaže: preuzet protok inače poslije izgleda kao mjeren.
	FlowMetoda   string
	FlowBiljeska string
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

// Client čita javnu stranicu
type Client struct {
	HTTP *http.Client
	Base string

	mu        sync.Mutex
	sektori   map[int]int // broj postaje → sektor obrane od poplava
	sektoriOd time.Time
}

func (c *Client) klijent() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return zadaniKlijent()
}

func (c *Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return ZadaniBase
}

// post šalje prazan POST kakav šalje i sama stranica; poslužitelj traži
// Content-Length i bez njega odbija zahtjev
func (c *Client) post(ctx context.Context, put string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+put, strings.NewReader(""))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Length", "0")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("User-Agent", "goCOP (preuzimanje javnih vodostaja)")
	resp, err := c.klijent().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", put, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// popis čita javni popis postaja sa zadnjim vodostajima, bez sektora
func (c *Client) popis(ctx context.Context) ([]Postaja, error) {
	b, err := c.post(ctx, "/Mapa/DohvatiPostajeZaMapu")
	if err != nil {
		return nil, err
	}
	var out []Postaja
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("popis postaja nije JSON: %w", err)
	}
	return out, nil
}

// postajeSaSektorima čita javni popis i pokušava dopuniti sektore; potpun je
// true kad je popis sektora uspješno pročitan.
func (c *Client) postajeSaSektorima(ctx context.Context) (postaje []Postaja, potpun bool, err error) {
	out, err := c.popis(ctx)
	if err != nil {
		return nil, false, err
	}
	// sektor treba samo adresi stranice; kad se popis ne pročita, adresa
	// ostaje stara i preuzimanje i dalje radi
	if po, serr := c.SektoriPostaja(ctx); serr == nil {
		for i := range out {
			out[i].Sektor = po[out[i].ID]
		}
		potpun = true
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Naziv < out[j].Naziv })
	return out, potpun, nil
}

// Postaje vraća javni popis postaja sa sektorima, poredan po nazivu
func (c *Client) Postaje(ctx context.Context) ([]Postaja, error) {
	out, _, err := c.postajeSaSektorima(ctx)
	return out, err
}

// Ocitanja vraća satna očitanja postaje za zadnja dva-tri dana, najstarije prvo
func (c *Client) Ocitanja(ctx context.Context, postajaID int) ([]Redak, error) {
	procitano := time.Now()
	b, err := c.post(ctx, "/Home/PregledPodatakaPostaje?id="+strconv.Itoa(postajaID)+"&prikazVodostaja=true&natrag=true")
	if err != nil {
		return nil, err
	}
	return CitajTablicu(string(b), procitano)
}

// reRedak prepoznaje redak tablice: datum, vrijeme i vodostaj u tri ćelije.
// Trend se ne čita: izvodi se iz vrijednosti.
var reRedak = regexp.MustCompile(`<td>\s*(\d{1,2})\.(\d{1,2})\.(\d{4})\.\s*</td>\s*<td>\s*(\d{1,2}):(\d{2})\s*h\s*</td>\s*<td>\s*(-?\d+)\s*cm\s*</td>`)

// errPraznaTablica: stranica postaje radi, ali na njoj nema nijednog očitanja
var errPraznaTablica = errors.New("tablica je prazna")

// CitajTablicu čita HTML tablicu očitanja. Vrijeme na stranici je lokalno,
// kao i na letvi, pa se pretvara u UTC jednako kao zalijepljeni ispis.
func CitajTablicu(html string, procitano ...time.Time) ([]Redak, error) {
	if strings.Contains(html, "an error occurred") {
		return nil, fmt.Errorf("stranica je javila grešku umjesto podataka")
	}
	var out []Redak
	for _, m := range reRedak.FindAllStringSubmatch(html, -1) {
		d, _ := strconv.Atoi(m[1])
		mj, _ := strconv.Atoi(m[2])
		g, _ := strconv.Atoi(m[3])
		h, _ := strconv.Atoi(m[4])
		min, _ := strconv.Atoi(m[5])
		cm, _ := strconv.Atoi(m[6])
		kad := time.Date(g, time.Month(mj), d, h, min, 0, 0, models.Zagreb)
		out = append(out, Redak{Kad: kad.UTC(), LevelCm: intPtr(cm)})
	}
	if len(out) == 0 {
		if strings.Contains(html, "VODOSTAJ") {
			return nil, errPraznaTablica
		}
		return nil, fmt.Errorf("na stranici nema tablice očitanja — je li se stranica promijenila?")
	}
	razdvojiPonovljeniSat(out, vrijemeCitanja(procitano), true)
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out, nil
}

// Ocitanje pretvara redak u očitanje kakvo ide u operativni zapis; isti
// identitet za isti trenutak, pa ponovljeno preuzimanje ništa ne udvostručuje
func Ocitanje(station *models.Station, r Redak, podrijetlo string) models.Reading {
	ref := podrijetlo + ":" + r.Kad.UTC().Format(time.RFC3339)
	return models.Reading{
		ID:         db.StableID("reading", station.ID.String()+"|"+ref),
		StationID:  station.ID.String(),
		MeasuredAt: r.Kad.UTC(),
		LevelCm:    r.LevelCm,
		SirovoCm:   r.SirovoCm,
		TempC:      r.TempC,
		FlowM3s:    r.FlowM3s,
		FlowMethod: r.FlowMetoda,
		FlowNote:   r.FlowBiljeska,
		Source:     models.ReadingSourceImport,
		Origin:     podrijetlo,
		SourceRef:  ref,
		Observer:   podrijetlo,
	}
}

// Spremiste je ono što uvoznik treba od baze: letve za preuzimanje, što na
// njima već ima i upis novoga. Sučelje, da se uvoznik testira bez baze.
type Spremiste interface {
	// LetveZaPreuzimanje su postaje s javnim ID-om i uključenim preuzimanjem
	LetveZaPreuzimanje(ctx context.Context) ([]models.Station, error)
	// Postojeca vraća trenutke (UTC, unix) na koje letva već ima očitanje
	Postojeca(ctx context.Context, stationID string, od, do time.Time) (map[int64]bool, error)
	// Upisi upisuje nova očitanja; vraća koliko ih je stvarno upisano
	Upisi(ctx context.Context, ocitanja []models.Reading) (int, error)
	// Razine vraća vodostaje (cm) koje letva već ima, po trenutku (UTC,
	// unix): od njih se mjeri skok nove vrijednosti (bezSkokova)
	Razine(ctx context.Context, stationID string, od, do time.Time) (map[int64]int, error)
	// ZabiljeziOdbacene bilježi vrijednosti odbačene kao lažni skok, za
	// stranicu letve
	ZabiljeziOdbacene(ctx context.Context, odbacene []models.OdbacenaVrijednost) error
	// Vodostaji vraća vodostaje koje letva ima u razdoblju, zadnji preuzeti
	// prije njega i zadnje ručno iz deset dana prije njega s prvim preuzetim
	// prije i poslije njega: iz njih se računa ispravak po ručnom očitanju.
	// Ručna koja za ispravak više ne vrijede vraća kao poništena
	// (UpisanoOcitanje.Ponisteno), da se skine i ispravak koji su dala, a uz
	// preuzeto kaže je li mu vodostaj upisao čovjek (Zamijenjeno)
	Vodostaji(ctx context.Context, stationID string, od, do time.Time) ([]models.UpisanoOcitanje, error)
	// OdbaceniSati vraća trenutke (UTC, unix) u razdoblju za koje je letvi
	// odbačen vodostaj (izvan raspona, skok, iznad granice letve, uklonjen
	// kao kvar ili zamijenjen ispravnim): iz takvog retka izvora ispravak
	// po ručnom očitanju se ne izvodi
	OdbaceniSati(ctx context.Context, stationID string, od, do time.Time) (map[int64]bool, error)
	// OznakeKvara su razdoblja u kojima je operater označio da je mjerni
	// uređaj letve u kvaru
	OznakeKvara(ctx context.Context, stationID string) (models.RazdobljaKvara, error)
	// Ispravi mijenja vodostaj već upisanih preuzetih očitanja kad se ispravak
	// promijeni, a protok uz njega krivuljama letve (nil kad ih nema)
	Ispravi(ctx context.Context, ispravci []models.IspravljenoOcitanje, krivulje []models.HQKrivulja) error
	// VratiUpisano vraća vodostaj koji je upisao čovjek na preuzeta očitanja
	// letve kojima ga je program poslije prepisao, i javlja koliko ih je bilo
	VratiUpisano(ctx context.Context, stationID string) (int, error)
	// ZabiljeziPreuzimanje bilježi uspješno preuzimanje letve na ovom
	// računalu, a Preuzimanja ih vraća: po njima se zna je li rupa u
	// očitanjima ispad mjernog uređaja (models.DokazanIspad). Lokalno.
	ZabiljeziPreuzimanje(ctx context.Context, stationID string, p models.Preuzimanje) error
	Preuzimanja(ctx context.Context, stationID string, od time.Time) ([]models.Preuzimanje, error)
}

// StanjeLetve je što se zadnje dogodilo s preuzimanjem jedne letve
type StanjeLetve struct {
	Kad        time.Time // kad je zadnje pokušano
	Novih      int       // koliko je upisano zadnji put
	Preuzeto   int       // koliko je redaka stranica dala
	Greska     string    // prazno kad je prošlo
	ZadnjeKad  time.Time // najnovije očitanje sa stranice
	UkupnoNovo int       // od pokretanja programa
	// Odbaceno je koliko vrijednosti zadnjeg preuzimanja nije upisano jer su
	// izvan raspona (Odluke (8. 10. 2026.), pitanje 21) ili iznad gornje
	// granice letve (bezSkokova). Ukupan broj po letvi putuje razmjenom i
	// vidi se na stranici letve.
	Odbaceno int
	// Skokova je koliko vrijednosti zadnjeg preuzimanja nije upisano jer su
	// lažni skok (Odluke (25. 10. 2026.), bezSkokova); broje se i na
	// stranici letve, s odbačenima izvan raspona.
	Skokova int
	// Ceka je koliko vrijednosti je odskočilo, a nije upisano dok ih iduće
	// očitanje ne potvrdi ili odbaci.
	Ceka int
}

// Uvoznik svaki sat preuzme označene letve. Stanje po letvi drži u
// memoriji: to je dnevnik rada ovog čvora, ne podatak koji putuje.
type Uvoznik struct {
	Client    *Client // Hrvatske vode; i popis postaja za obrazac
	Izvori    []Izvor // čitači po adresi; Client je uvijek među njima
	Spremiste Spremiste
	Zapisnik  func(format string, args ...any)

	// Minuta je minuta svakog sata u kojoj počinje krug (Pokreni).
	Minuta int
	// Biljeg je datoteka u kojoj se pamti kad su letve zadnji put
	// preuzete, da ponovno pokretanje zna je li krug ovog sata već prošao.
	// Prazno: ne pamti se, pa krug pri pokretanju ide odmah.
	Biljeg string

	// NakonPreuzimanja se zove kad prođe jedan krug. Prognoza se time obnavlja
	// čim stignu novi vodostaji, a ne po vlastitom satu — inače bi pola
	// vremena stajala na starim brojkama a izgledala kao da je današnja.
	NakonPreuzimanja func(context.Context)

	// Nedovrseno javlja da za zadani pun sat još nije gotovo ono što radi
	// NakonPreuzimanja (na čvoru koji izdaje prognozu: izdanje tog sata).
	// Tada krug pri pokretanju ide odmah, i kad su letve u tom satu već
	// preuzete. Nil znači da je gotovo.
	Nedovrseno func(sat time.Time) bool

	// Preuzima javlja preuzima li ovaj čvor vodostaje s izvora; nil znači da.
	// Vodostaje za mrežu dovoljno je da preuzima jedan čvor.
	Preuzima func() bool

	// Prag je prag lažnog skoka letve po šifri, u cm u satu (skok.Pragovi);
	// nil znači skok.ZadaniPrag za svaku letvu.
	Prag func(sifra string) float64

	// Granica je gornja granica letve po šifri
	// (plato.Procjenitelj.GornjaGranica): vrijednost s izvora iznad nje ne
	// upisuje se. Netočno kad je letva nema; nil znači da je nema nijedna.
	Granica func(ctx context.Context, sifra string) (models.GranicaLetve, bool)

	// Kvarovi daje kvarove mjernog uređaja letve po šifri koje je program
	// prepoznao, a potvrdila susjedna letva (prognoza.Sito.PotvrdjeniKvarovi).
	// Uz ručne oznake (Spremiste.OznakeKvara) iz tih se sati ne izvodi
	// ispravak po ručnom očitanju; nil znači da vrijede samo ručne oznake.
	Kvarovi func(ctx context.Context, sifra string, od, do time.Time) (models.RazdobljaKvara, error)

	// ImaArhivu javlja ima li ovo računalo arhivu vodostaja iz koje može
	// provjeriti kvar mjernog uređaja; nil znači da se ne ograničava.
	// Računalo bez arhive svježa očitanja i dalje upisuje, ali već upisane
	// sate ne prepravlja, da ne prepiše točan ispravak računala koje kvar vidi.
	ImaArhivu func() bool

	// Krivulje daje naše krivulje protoka letve iz arhive. Kad izvor da
	// vodostaj bez protoka, protok se izračuna njima (protokIzKrivulje); nil
	// znači da se ne računa.
	Krivulje KrivuljeLetve

	mu             sync.Mutex
	popisMu        sync.Mutex             // da dva istodobna poziva Postaje ne zovu stranicu dvaput
	popisPao       time.Time              // kad se popis zadnji put nije dao pročitati
	stanja         map[string]StanjeLetve // po ID-u postaje
	postaje        []Postaja              // javni popis, predmemoriran (potpun ili privremeno bez sektora)
	potpunePostaje []Postaja              // zadnji potpun popis (sa sektorima), kad postoji
	popisPotpun    bool                   // je li zadnje osvježavanje imalo sektore
	// cekaju su očitanja koja su odskočila i čekaju iduće, i kad je koje
	// prvi put stiglo, po ID-u postaje (bezSkokova). Samo u memoriji: nakon
	// ponovnog pokretanja izvor ih obično opet vrati, pa se odluči iznova.
	cekaju map[string]cekanjeLetve
	// neprovjereni su letve, po ID-u postaje, s KvarNeprovjeren
	neprovjereni sync.Map

	// spori broji, po izvoru, koliko je letvi zaredom u ovom krugu isteklo
	// čekanje (sporIzvor); briše se na početku kruga
	spori map[string]int

	krug       sync.Mutex // drži se dok traje jedan krug preuzimanja; drugi krug u to vrijeme ne počinje
	zadnjiKrug Krug
	napredak   Napredak
	popisOd    time.Time
}

// NoviUvoznik sastavlja uvoznika s javnom stranicom i svim čitačima
func NoviUvoznik(s Spremiste, zapisnik func(string, ...any)) *Uvoznik {
	if zapisnik == nil {
		zapisnik = func(string, ...any) {}
	}
	c := &Client{}
	return &Uvoznik{
		Client:    c,
		Izvori:    sviIzvori(c),
		Spremiste: s,
		Zapisnik:  zapisnik,
		stanja:    map[string]StanjeLetve{},
		cekaju:    map[string]cekanjeLetve{},
	}
}

// sviIzvori su čitači svih javnih stranica, redom kojim se adresa prepoznaje
func sviIzvori(c *Client) []Izvor {
	return []Izvor{hvIzvor{c}, Hidmet{Client: c}, Vizugy{Client: c}, SHMU{Client: c}, ARSO{Client: c},
		PegelOnline{Client: c}, GKD{Client: c}, EHYD{Client: c}, NOEL{Client: c}, DanubeHIS{Client: c}, &HidroView{}, &MLetva{}}
}

// PrepoznataAdresa javlja zna li neki čitač pročitati letvu s te adrese.
// Obrazac letve po tome ne pušta uključiti preuzimanje s nepoznate adrese.
func PrepoznataAdresa(adresa string) bool {
	return (&Uvoznik{Izvori: sviIzvori(&Client{})}).IzvorZa(adresa) != nil
}

// Poveznica je adresa javne stranice koju stranica letve nudi za otvaranje.
// Daje se samo za adresu koju neki čitač prepoznaje, pa vodi na poslužitelj
// tog izvora, i slaže se iznova iz dijelova adrese. Prazno kad je čitač ne zna.
func Poveznica(adresa string) string {
	if !PrepoznataAdresa(adresa) {
		return ""
	}
	u, ok := rastaviAdresu(adresa)
	if !ok {
		return ""
	}
	v := url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Hostname()), Path: u.Path, RawPath: u.RawPath,
		RawQuery: u.RawQuery, Fragment: u.Fragment, RawFragment: u.RawFragment}
	return v.String()
}

// hvIzvor je Hrvatske vode kao Izvor, preko Clienta koji uvoznik drži;
// zato se i zamjena Clienta u testu vidi kroz njega
type hvIzvor struct{ c *Client }

func (h hvIzvor) Naziv() string                 { return Podrijetlo }
func (h hvIzvor) Prepoznaje(adresa string) bool { return PostajaIzAdrese(adresa) > 0 }
func (h hvIzvor) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	redci, err := h.c.OcitanjaSAdrese(ctx, adresa)
	if err != nil {
		return nil, err
	}
	// Protok stoji na drugoj stranici i nema ga svaka letva. Kad ga nema, ili
	// kad se ta stranica ne javi, vodostaj se svejedno vraća — protok je
	// dodatak, a ne uvjet.
	p := Postaja{ID: PostajaIzAdrese(adresa), Sektor: SektorIzAdrese(adresa)}
	if p.ID > 0 {
		if protoci, err := h.c.Protoci(ctx, p); err == nil {
			redci = dopuniProtokom(redci, protoci)
		}
	}
	return redci, nil
}

// IzvorZa bira čitač po adresi; nil kad nijedan ne prepoznaje adresu
func (u *Uvoznik) IzvorZa(adresa string) Izvor {
	for _, iz := range u.Izvori {
		if iz.Prepoznaje(adresa) {
			return iz
		}
	}
	return nil
}

// PostaviHidroViewRacun kaže uvozniku odakle uzeti vjerodajnice za letve
// koje su na Geolux HydroViewu. Bez toga takve letve javljaju da račun nije
// upisan, a ostale rade kao i dosad.
func (u *Uvoznik) PostaviHidroViewRacun(f Vjerodajnice) {
	for _, iz := range u.Izvori {
		if h, ok := iz.(*HidroView); ok {
			h.Racun = f
		}
	}
}

// PostaviMLetvaRacun kaže uvozniku odakle uzeti račun za mletva.voda.hr.
// Bez toga letve odande javljaju da račun nije upisan, a ostale rade.
func (u *Uvoznik) PostaviMLetvaRacun(f RacunSustava) {
	for _, iz := range u.Izvori {
		if m, ok := iz.(*MLetva); ok {
			m.Racun = f
		}
	}
}

// Stanje vraća zadnje stanje preuzimanja letve, ako je preuzimana
func (u *Uvoznik) Stanje(stationID string) (StanjeLetve, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	s, ok := u.stanja[stationID]
	return s, ok
}

const (
	trajanjePopisa           = 24 * time.Hour
	trajanjeNepotpunogPopisa = 5 * time.Minute
)

func (u *Uvoznik) rokZapamcenogPopisa() time.Duration {
	if u.popisPotpun {
		return trajanjePopisa
	}
	return trajanjeNepotpunogPopisa
}

func (u *Uvoznik) zapamceniPopis() ([]Postaja, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.postaje != nil && time.Since(u.popisOd) < u.rokZapamcenogPopisa() {
		return u.postaje, true
	}
	return nil, false
}

func (u *Uvoznik) spremiPopis(p []Postaja, potpun bool, err error) []Postaja {
	u.mu.Lock()
	defer u.mu.Unlock()
	if err == nil && potpun {
		u.potpunePostaje = p
		u.postaje, u.popisPotpun, u.popisOd = p, true, time.Now()
		return p
	}
	if u.potpunePostaje != nil {
		u.postaje, u.popisPotpun, u.popisOd = u.potpunePostaje, false, time.Now()
		return u.potpunePostaje
	}
	if err != nil {
		u.popisPao = time.Now()
		return nil
	}
	u.postaje, u.popisPotpun, u.popisOd = p, false, time.Now()
	return p
}

// paoOd javlja je li čitanje popisa palo dok je ovaj zahtjev čekao na red: tada
// ne čeka još jednom puni rok na stranicu koja ne odgovara.
func (u *Uvoznik) paoOd(pocetak time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.popisPao.After(pocetak)
}

// Postaje vraća javni popis za obrazac letve, predmemoriran jedan dan kad ima
// sektore, a nekoliko minuta kad se sektori nisu dali pročitati. Kad postoji
// raniji potpun popis, vraća njega umjesto nepotpunog; bez popisa je prazno,
// da obrazac radi i bez interneta. Vodostaji s njega su zato stari do dana;
// očitanja se uzimaju iz popisa kruga (sPopisa).
func (u *Uvoznik) Postaje(ctx context.Context) []Postaja {
	if p, ok := u.zapamceniPopis(); ok {
		return p
	}
	pocetak := time.Now()
	u.popisMu.Lock()
	defer u.popisMu.Unlock()
	if p, ok := u.zapamceniPopis(); ok || u.paoOd(pocetak) {
		return p
	}
	ctx, cancel := context.WithTimeout(ctx, rokPopisa)
	defer cancel()
	p, potpun, err := u.Client.postajeSaSektorima(ctx)
	return u.spremiPopis(p, potpun, err)
}

// Krug je ishod jednog prolaza kroz sve letve.
type Krug struct {
	Kad      time.Time // kad je krug završio
	Letvi    int
	Novih    int
	Trajanje time.Duration
}

// Napredak je stanje kruga koji traje, za traku napretka: letve nose 90 %
// posla, tuđe prognoze i naš izračun ostatak. Redci su ispis koraka, redom,
// da dežurni vidi što je krug donio i gdje je zapelo.
type Napredak struct {
	UTijeku  bool     `json:"uTijeku"`
	Faza     string   `json:"faza"`
	Gotovo   int      `json:"gotovo"`
	Ukupno   int      `json:"ukupno"`
	Novih    int      `json:"novih"`
	Postotak int      `json:"postotak"`
	Redci    []string `json:"redci"`
	Trajanje string   `json:"trajanje"`
	pocetak  time.Time
}

// najviseRedaka ispisa čuva se u napretku; stariji otpadaju.
const najviseRedaka = 200

// Napredak vraća presliku stanja kruga.
func (u *Uvoznik) Napredak() Napredak {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := u.napredak
	n.Redci = append([]string(nil), n.Redci...)
	if n.UTijeku && !n.pocetak.IsZero() {
		n.Trajanje = time.Since(n.pocetak).Round(time.Second).String()
	}
	return n
}

// Korak javlja fazu kruga koja ne ide po letvama — tuđe prognoze, izračun,
// zapis — i koliko je posla time gotovo. Zove ga NakonPreuzimanja.
func (u *Uvoznik) Korak(faza string, postotak int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.napredak.Faza = faza
	if postotak > u.napredak.Postotak {
		u.napredak.Postotak = postotak
	}
	u.dodajRedak(faza)
}

// Redak dopisuje jedan redak u ispis kruga, npr. ishod tuđe prognoze.
func (u *Uvoznik) Redak(format string, args ...any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.dodajRedak(fmt.Sprintf(format, args...))
}

func (u *Uvoznik) dodajRedak(r string) {
	u.napredak.Redci = append(u.napredak.Redci, r)
	if len(u.napredak.Redci) > najviseRedaka {
		u.napredak.Redci = u.napredak.Redci[len(u.napredak.Redci)-najviseRedaka:]
	}
}

// PreuzmiSve preuzme sve označene letve jednom, pa pozove NakonPreuzimanja;
// vraća koliko je novih upisano. Dva kruga ne idu odjednom: kad jedan već
// traje — satni ili pokrenut rukom — drugi se ne pokreće i vraća nulu.
func (u *Uvoznik) PreuzmiSve(ctx context.Context) int {
	if !u.krug.TryLock() {
		return 0
	}
	defer u.krug.Unlock()
	return u.preuzmiSve(ctx)
}

// preuzmiSve je jedan krug; zove se uz zaključan u.krug
func (u *Uvoznik) preuzmiSve(ctx context.Context) int {
	pocetak := time.Now()
	u.mu.Lock()
	u.napredak = Napredak{UTijeku: true, Faza: "popis letvi", pocetak: pocetak}
	u.spori = map[string]int{}
	u.mu.Unlock()
	letve, err := u.Spremiste.LetveZaPreuzimanje(ctx)
	if err != nil {
		u.Zapisnik("javni vodostaji: popis letvi: %v", err)
		u.zavrsiKrug(pocetak, 0, 0, "popis letvi nije uspio: "+err.Error())
		return 0
	}
	letve = u.redomRezerve(ctx, u.letveKruga(letve))
	ukupno, sve := u.preuzmiLetve(ctx, letve)
	if sve {
		u.zapamtiPreuzimanje(pocetak)
	}
	if len(letve) > 0 {
		u.Zapisnik("javni vodostaji: %s", opisPreuzetih(len(letve), ukupno))
	}
	u.Korak("vodostaji preuzeti: "+opisPreuzetih(len(letve), ukupno), 90)
	if u.NakonPreuzimanja != nil && ctx.Err() == nil {
		u.NakonPreuzimanja(ctx)
	}
	u.zavrsiKrug(pocetak, len(letve), ukupno, "gotovo")
	return ukupno
}

// letveKruga su letve koje ovaj krug preuzima: nijedna kad vodostaje s
// izvora preuzima drugi čvor
func (u *Uvoznik) letveKruga(letve []models.Station) []models.Station {
	if u.Preuzima != nil && !u.Preuzima() {
		// Vodostaje preuzima drugi čvor i stižu razmjenom; krug ide dalje
		// zbog prognoze, ako je ovaj čvor izdaje.
		u.Redak("vodostaje s izvora preuzima drugo računalo; stižu razmjenom")
		return nil
	}
	return letve
}

// preuzmiLetve preuzme letve kruga redom, puni traku napretka i ispis, i
// vraća koliko je novih očitanja upisano i je li došla na red svaka letva
func (u *Uvoznik) preuzmiLetve(ctx context.Context, letve []models.Station) (int, bool) {
	u.mu.Lock()
	u.napredak.Ukupno, u.napredak.Faza = len(letve), "preuzimanje vodostaja"
	u.mu.Unlock()
	// Letve dobivaju dvije trećine roka kruga: kad neki izvor ne odgovara,
	// ostatak mora ostati za tuđe prognoze, oborinu i izračun.
	zaLetve, otkazi := ctx, context.CancelFunc(func() {})
	if rok, ima := ctx.Deadline(); ima {
		zaLetve, otkazi = context.WithDeadline(ctx, time.Now().Add(time.Until(rok)*2/3))
	}
	defer otkazi()
	ukupno, krug := 0, &krugLetvi{}
	u.procitajPopis(zaLetve, letve, &krug.popis)
	for i := range letve {
		s := u.preuzmi(zaLetve, &letve[i], krug)
		ukupno += s.Novih
		u.mu.Lock()
		u.napredak.Gotovo, u.napredak.Novih = i+1, ukupno
		u.napredak.Postotak = 90 * (i + 1) / len(letve)
		u.dodajRedak(redakLetve(letve[i].Name, s))
		u.mu.Unlock()
		if zaLetve.Err() != nil {
			u.Redak("preuzimanje letvi prekinuto: istekao rok, ostatak kruga ide dalje")
			return ukupno, false
		}
	}
	return ukupno, true
}

func (u *Uvoznik) zavrsiKrug(pocetak time.Time, letvi, novih int, zavrsni string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.zadnjiKrug = Krug{Kad: time.Now(), Letvi: letvi, Novih: novih, Trajanje: time.Since(pocetak)}
	u.napredak.UTijeku, u.napredak.Postotak, u.napredak.Faza = false, 100, zavrsni
	u.napredak.Trajanje = u.zadnjiKrug.Trajanje.Round(time.Second).String()
	u.dodajRedak(zavrsni + " · " + u.napredak.Trajanje)
}

// UTijeku javlja traje li upravo krug preuzimanja.
func (u *Uvoznik) UTijeku() bool {
	if u.krug.TryLock() {
		u.krug.Unlock()
		return false
	}
	return true
}

// ZadnjiKrug vraća ishod zadnjeg dovršenog kruga; ok je netočno dok nijedan
// nije prošao.
func (u *Uvoznik) ZadnjiKrug() (Krug, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.zadnjiKrug, !u.zadnjiKrug.Kad.IsZero()
}

// Preuzmi preuzme jednu letvu i upiše što još nema. Očitanje na trenutak
// koji letva već ima, iz bilo kojeg izvora, ne dira se: ono što je čovjek
// upisao ili zalijepio ostaje.
func (u *Uvoznik) Preuzmi(ctx context.Context, st *models.Station) StanjeLetve {
	return u.preuzmi(ctx, st, &krugLetvi{})
}

// preuzmi je Preuzmi uz ono što letve jednog kruga dijele
func (u *Uvoznik) preuzmi(ctx context.Context, st *models.Station, krug *krugLetvi) StanjeLetve {
	s := StanjeLetve{Kad: time.Now()}
	prije, _ := u.Stanje(st.ID.String())
	s.UkupnoNovo = prije.UkupnoNovo
	defer func() {
		u.mu.Lock()
		u.stanja[st.ID.String()] = s
		u.mu.Unlock()
	}()
	adresa := adresaPreuzimanja(st)
	if adresa == "" {
		s.Greska = "letva nema adresu javne stranice"
		return s
	}
	izvor := u.IzvorZa(adresa)
	if izvor == nil {
		s.Greska = "nijedan čitač ne prepoznaje adresu " + adresa
		return s
	}
	d, err := u.dohvatiLetvu(ctx, st, izvor, adresa, krug)
	if err != nil {
		s.Greska = err.Error()
		u.Zapisnik("javni vodostaji: %s: %v", st.Name, err)
		return s
	}
	redci, rezerva := d.redci, d.rezerva
	if len(redci) == 0 && len(rezerva) == 0 {
		u.zabiljeziPreuzimanje(ctx, st, s.Kad)
		s.Greska = "izvor trenutačno nema valjano očitanje"
		return s
	}
	// preuzimanje se bilježi iza ispravka, kad su retci umjereni i
	// ispravljeni kako ih vidi upis, a kad se upisuje, tek iza upisa: do
	// tada se ne zna što je skok
	err = u.ispraviPoRucnom(ctx, st, izvor.Naziv(), redci)
	procitano := cmp.Or(d.procitano, s.Kad)
	poruka, uspjelo := d.ocjenaPopisa(procitano)
	if poruka != "" {
		s.Greska = poruka
		u.Zapisnik("javni vodostaji: %s: %s", st.Name, poruka)
	}
	zabiljezi := func(nijePrimljeno map[int64]bool) {
		if uspjelo {
			u.zabiljeziPreuzimanje(ctx, st, s.Kad, bezTrenutaka(redci, nijePrimljeno), bezTrenutaka(rezerva, nijePrimljeno))
		}
	}
	if err != nil {
		zabiljezi(nil)
		s.Greska = err.Error()
		u.Zapisnik("javni vodostaji: %s: ispravak po ručnom očitanju: %v", st.Name, err)
		return s
	}
	u.protokIzKrivulje(ctx, st, redci, rezerva)
	s.Preuzeto = len(redci) + len(rezerva)
	svi := retciZaUpis(redci, izvor.Naziv(), rezerva, procitano)
	if len(svi) == 0 {
		zabiljezi(nil)
		return s
	}
	od, do := razdobljeRedaka(svi)
	s.ZadnjeKad = do
	zabiljezi(u.upisiNovo(ctx, st, svi, od, do, &s))
	return s
}

// adresaPreuzimanja je adresa s koje se letva čita. Letva prebačena na
// telemetriju čita se odande, bez obzira ima li i javnu stranicu: sklopku je
// netko namjerno prebacio.
func adresaPreuzimanja(st *models.Station) string {
	if site := strings.TrimSpace(st.TelemetrijaSite); st.TelemetrijaUvoz && site != "" {
		return AdresaHidroView(site)
	}
	return strings.TrimSpace(st.JavniURL)
}

// razdobljeRedaka su trenuci najstarijeg i najnovijeg retka; redaka mora biti
func razdobljeRedaka(svi []izRedak) (od, do time.Time) {
	od, do = svi[0].r.Kad, svi[0].r.Kad
	for _, x := range svi {
		if x.r.Kad.Before(od) {
			od = x.r.Kad
		}
		if x.r.Kad.After(do) {
			do = x.r.Kad
		}
	}
	return od, do
}

// dohvaceno je što je preuzimanje dobilo za jednu letvu
type dohvaceno struct {
	redci   []Redak // s izvora letve, ili jedan s popisa postaja
	rezerva []Redak // s DanubeHIS-a
	sPopisa bool    // redci su s popisa postaja
	prazna  bool    // uz sPopisa: stranica postaje radi, ali nema očitanja
	// procitano je uz sPopisa vrijeme čitanja popisa. Čita se na početku
	// kruga, pa letva zna doći na red tek poslije punog sata čiji je
	// vodostaj popis nosio prije nego što je bio konačan.
	procitano time.Time
}

// ocjenaPopisa kaže što je s vodostajem s popisa postaja: poruku za letvu
// (prazno kad je vodostaj svjež) i broji li se preuzimanje kao uspješno. Kad
// stranica postaje ne radi, popis koji stoji ili nosi idući sat ne kaže radi
// li uređaj. Kad stranica radi, a prazna je, izvor je odgovorio. Mjeri se
// prema vremenu kad je popis pročitan.
func (d dohvaceno) ocjenaPopisa(procitano time.Time) (poruka string, uspjelo bool) {
	if !d.sPopisa {
		return "", true
	}
	kad := d.redci[0].Kad
	switch {
	case kad.After(procitano):
		return porukaBuducegPopisa(d.prazna, kad), false
	case procitano.Sub(kad) > popisVrijedi:
		return porukaStarogPopisa(d.prazna, kad), d.prazna
	}
	return "", true
}

// dohvatiLetvu čita letvu s njezina izvora, a kad on zakaže ili kasni, iz
// rezerve: s popisa postaja Hrvatskih voda ili s DanubeHIS-a (dohvatiVizugy).
func (u *Uvoznik) dohvatiLetvu(ctx context.Context, st *models.Station, izvor Izvor, adresa string, krug *krugLetvi) (dohvaceno, error) {
	if izvor.Naziv() == PodrijetloVizugy {
		return u.dohvatiVizugy(ctx, st, izvor, adresa, &krug.rezerva)
	}
	redci, _, err := u.ocitanjaIzvora(ctx, rokIzvora, izvor, adresa)
	if err != nil || len(redci) == 0 {
		// Kad stranica postaje pukne, vrijednost se uzme s popisa. Ondje je
		// samo zadnje očitanje, ali bolje jedno na sat nego nijedno — i ne
		// stoji greška u dnevniku za nešto što je zapravo riješeno.
		if r, ok := u.sPopisa(ctx, &krug.popis, adresa); ok {
			return dohvaceno{redci: []Redak{r}, sPopisa: true, prazna: err == nil || errors.Is(err, errPraznaTablica),
				procitano: krug.popis.kad}, nil
		}
	}
	return dohvaceno{redci: redci}, err
}

// dopuniRezervom: mađarskoj letvi kojoj vizugy.hu kasni ili ne odgovara sati
// iza zadnjeg njegova očitanja koje bi se upisalo uzimaju se s DanubeHIS-a.
func (u *Uvoznik) dopuniRezervom(ctx context.Context, st *models.Station, d dohvaceno, err error, krug *rezervaKruga) (dohvaceno, error) {
	var zadnje time.Time
	if err == nil {
		zadnje = zadnjeUpisivo(st, d.redci, PodrijetloVizugy, time.Now())
	}
	d.rezerva = u.rezervaDanubeHIS(ctx, st, zadnje, krug)
	if len(d.rezerva) > 0 && (err != nil || len(d.redci) == 0) {
		u.Zapisnik("javni vodostaji: %s: vizugy.hu ne odgovara (%v), sati s DanubeHIS-a", st.Name, err)
		err = nil
	}
	return d, err
}

// zabiljeziPreuzimanje bilježi da je izvor odgovorio i koje je najnovije
// očitanje vodostaja dao. Vrijednost koju upis odbaci ne broji se: uređaj
// koji šalje samo takve šuti kao u ispadu (Odluke (22. 12. 2026.)). Retci
// moraju biti onakvi kakve ih vidi upis, umjereni i ispravljeni po ručnom
// (ispraviPoRucnom), i bez onih koje je upis odbacio kao skok ili još čekaju
// iduće očitanje (upisiNovo). Kad se preuzimanje ne da zabilježiti,
// preuzimanje ide dalje, a rupa poslije se ne broji kao ispad uređaja.
func (u *Uvoznik) zabiljeziPreuzimanje(ctx context.Context, st *models.Station, kad time.Time, redci ...[]Redak) {
	p := models.Preuzimanje{Kad: kad, Zadnje: zadnjiUpisiv(st, u.granicaZa(ctx, st.Code).Najvise(), kad, redci...)}
	if err := u.Spremiste.ZabiljeziPreuzimanje(ctx, st.ID.String(), p); err != nil {
		u.Zapisnik("javni vodostaji: %s: preuzimanje se ne da zabilježiti: %v", st.Name, err)
	}
}

// bezTrenutaka su retci bez onih u zadanim trenucima (UTC, unix).
func bezTrenutaka(redci []Redak, trenuci map[int64]bool) []Redak {
	return slices.DeleteFunc(slices.Clone(redci), func(r Redak) bool { return trenuci[r.Kad.Unix()] })
}

// zadnjiUpisiv je trenutak najnovijeg retka čiji bi vodostaj upis primio:
// u rasponu, ne iznad gornje granice letve i ne u budućnosti. Nula kad
// takvog nema.
func zadnjiUpisiv(st *models.Station, granica float64, sada time.Time, redci ...[]Redak) time.Time {
	var zadnje time.Time
	for _, rr := range redci {
		for _, r := range rr {
			if r.Kad.After(zadnje) && upisivVodostaj(st, r, granica, sada) {
				zadnje = r.Kad
			}
		}
	}
	return zadnje
}

// upisivVodostaj javlja bi li upis primio vodostaj retka
func upisivVodostaj(st *models.Station, r Redak, granica float64, sada time.Time) bool {
	return r.LevelCm != nil && models.VodostajURasponu(float64(*r.LevelCm), st.KotaNM) &&
		float64(*r.LevelCm) <= granica && models.VrijemeIzvanRaspona(r.Kad, sada) == nil
}

// upisiNovo upiše od redaka izvora ono što letva još nema, bez vrijednosti
// izvan raspona (upis ih odbaci i zabilježi), bez lažnih skokova i bez
// vrijednosti iznad gornje granice letve (bezSkokova), i to zapiše u stanje
// letve. Vraća trenutke (UTC, unix) čiji vodostaj nije primljen, jer je
// odbačen ili čeka iduće očitanje; uz grešku se to ne zna, pa ih nema.
func (u *Uvoznik) upisiNovo(ctx context.Context, st *models.Station, svi []izRedak, od, do time.Time, s *StanjeLetve) map[int64]bool {
	postojeca, err := u.Spremiste.Postojeca(ctx, st.ID.String(), od.Add(-time.Minute), do.Add(time.Minute))
	if err != nil {
		s.Greska = err.Error()
		return nil
	}
	stigla, odbaceno := novaOcitanja(st, svi, postojeca, time.Now())
	s.Odbaceno = odbaceno
	nova, err := u.bezSkokova(ctx, st, stigla, time.Now(), s)
	if err != nil {
		s.Greska = err.Error()
		u.Zapisnik("javni vodostaji: %s: skokovi: %v", st.Name, err)
		return nil
	}
	nijePrimljeno := trenuciBez(stigla, nova)
	if len(nova) == 0 {
		return nijePrimljeno
	}
	n, err := u.Spremiste.Upisi(ctx, nova)
	if err != nil {
		s.Greska = err.Error()
		u.Zapisnik("javni vodostaji: %s: upis: %v", st.Name, err)
		return nijePrimljeno
	}
	s.Novih = n
	s.UkupnoNovo += n
	return nijePrimljeno
}

// trenuciBez su trenuci (UTC, unix) očitanja kojih nema među primljenima.
func trenuciBez(stigla, primljena []models.Reading) map[int64]bool {
	out := make(map[int64]bool, len(stigla))
	for _, rd := range stigla {
		out[rd.MeasuredAt.Unix()] = true
	}
	for _, rd := range primljena {
		delete(out, rd.MeasuredAt.Unix())
	}
	return out
}

// izRedak je redak s izvora uz naziv izvora s kojeg je stigao
type izRedak struct {
	r     Redak
	izvor string
}

// retciZaUpis su retci izvora i rezerve, svaki uz svoje podrijetlo, bez
// onih s vremenom iza trenutka kad su pročitani. Takav redak nije konačan: Hrvatske vode oko :49
// objave vrijednost idućeg punog sata, pa je poslije isprave (18. 10. 2026.
// osam od 75 postaja, za 1–3 cm). Upisan sat se više ne mijenja, zato ga
// uzme idući krug.
func retciZaUpis(redci []Redak, izvor string, rezerva []Redak, procitano time.Time) []izRedak {
	var svi []izRedak
	dodaj := func(rr []Redak, podrijetlo string) {
		for _, r := range rr {
			if !r.Kad.After(procitano) {
				svi = append(svi, izRedak{r, podrijetlo})
			}
		}
	}
	dodaj(redci, izvor)
	dodaj(rezerva, PodrijetloDanubeHIS)
	return svi
}

// novaOcitanja slaže očitanja za trenutke koje letva još nema i broji
// vrijednosti izvan raspona. Njih upis ne prima (Odluke (8. 10. 2026.),
// pitanje 21): očitanja idu u Upisi cijela, a ondje ih zajednička provjera
// raspona očisti i odbačeno zabilježi za stranicu letve. Očitanje koje bi
// provjera odbacila cijelo (vodostaj izvan raspona, i s protokom koji je
// izvor iz njega izračunao) ne zauzima sat, pa ga može popuniti redak
// rezerve; isto očitanje (isti izvor i sat) šalje se jednom.
func novaOcitanja(st *models.Station, svi []izRedak, postojeca map[int64]bool, sada time.Time) ([]models.Reading, int) {
	var nova []models.Reading
	odbaceno := 0
	poslano := map[uuid.UUID]bool{}
	for _, x := range svi {
		rd := Ocitanje(st, x.r, x.izvor)
		if postojeca[x.r.Kad.Unix()] || poslano[rd.ID] {
			continue
		}
		poslano[rd.ID] = true
		cisto := rd
		izvan, upisati := models.OcistiOcitanje(&cisto, st.KotaNM, sada)
		odbaceno += len(izvan)
		postojeca[x.r.Kad.Unix()] = upisati
		nova = append(nova, rd)
	}
	return nova, odbaceno
}

// zadnjeUpisivo vraća trenutak zadnjeg retka izvora koji bi zajednička
// provjera raspona propustila; nula kad takvog nema. Iza njega počinje
// prozor rezerve: sat čiju je vrijednost provjera odbacila ostaje prazan,
// pa ga rezerva smije popuniti (Odluke (8. 10. 2026.), pitanje 21).
func zadnjeUpisivo(st *models.Station, redci []Redak, izvor string, sada time.Time) time.Time {
	for i := len(redci) - 1; i >= 0; i-- {
		rd := Ocitanje(st, redci[i], izvor)
		if _, upisati := models.OcistiOcitanje(&rd, st.KotaNM, sada); upisati {
			return redci[i].Kad
		}
	}
	return time.Time{}
}

// isteklo javlja je li upit pao zato što odgovor nije stigao na vrijeme, a
// ne zato što ga izvor odbio ili vratio nešto krivo.
func isteklo(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout exceeded")
}
