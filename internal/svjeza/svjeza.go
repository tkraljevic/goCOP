// Paket svjeza ulaže svježe podatke u arhivsko stablo: računalo koje preuzima
// izvore svaki dan nakon ponoći uloži završene dane. Vodostaje, protoke i
// temperaturu vode letvi iz živih izvora uloži čvor koji preuzima vodostaje,
// a kišu, snijeg i temperaturu zraka oborinskih točaka (Open-Meteo) čvor
// koji izdaje prognozu, jer ih on preuzima.
//
// Ulaže se u stablo s datotekama (arhiva.Dopuni), kao i ostalo: iz stabla se
// letva gradi i izdaje paketom. Paket letve ide najviše jednom tjedno, a
// odmah kad je promjena velika (VelikaPromjena). Što je uloženo i kad je
// izdano pamti se u bazi čvora (tablica svjeza_arhiva), pa ponovno
// pokretanje ništa ne udvostručuje, a dani dok je računalo bilo ugašeno
// ulože se kad se upali.
package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/led"
	"gocop/internal/mletva"
	"gocop/internal/models"
)

// IzvorOpenMeteo je arhivski izvor analize Open-Meteo za oborinske točke.
const IzvorOpenMeteo = "openmeteo"

// IzvoriUzivo su živi izvori vodostaja i arhivski izvor pod kojim se
// njihova očitanja ulažu. Gdje arhiva isti niz istog izvora već drži
// (vizugy.hu kao vituki, DanubeHIS, PEGELONLINE), ulaže se u njega; ostali
// imaju svoj izvor iza operativnih (arhiva, zadani izvori). HydroView nije
// pod geolux: ondje bi kao isti red i točnost abecedom pretekao geolux-seba
// i letva-hv iz uvezenih datoteka.
var IzvoriUzivo = map[string]string{
	javnivodostaji.Podrijetlo:            "hv-uzivo",
	javnivodostaji.PodrijetloHidroView:   "geolux-uzivo",
	mletva.Podrijetlo:                    "mletva-uzivo",
	javnivodostaji.PodrijetloVizugy:      "vituki",
	javnivodostaji.PodrijetloDanubeHIS:   "danubehis",
	javnivodostaji.PodrijetloPegelOnline: "pegelonline",
	javnivodostaji.PodrijetloHidmet:      "rhmz-uzivo",
	javnivodostaji.PodrijetloARSO:        "arso-uzivo",
	javnivodostaji.PodrijetloEHYD:        "ehyd-uzivo",
	javnivodostaji.PodrijetloGKD:         "gkd-uzivo",
	javnivodostaji.PodrijetloSHMU:        "shmu-uzivo",
	javnivodostaji.PodrijetloNOEL:        "noel-uzivo",
}

// Pravila izdavanja: paket letve najviše jednom u IzdajSvakih, a odmah kad
// je promjena velika.
const (
	IzdajSvakih = 7 * 24 * time.Hour
	// DanPromjena je promjena dnevnog srednjaka vodostaja od dana do dana
	// (cm) iznad koje je promjena velika.
	DanPromjena = 30.0
	// NoviVrh je koliko novi najviši vodostaj mora nadmašiti najviši u
	// prethodnih 30 dana (cm) da bi promjena bila velika.
	NoviVrh = 10.0
	// JakaKisa je dnevna kiša točke (mm) od koje je promjena velika.
	JakaKisa = 30.0
	// preklop je koliko se dana prije zadnjeg uloženog ulaže ponovno: izvor
	// zna zakasniti, a analiza Open-Meteo za prošle sate se popravlja.
	preklop = 2
	// prethodnihDana je razdoblje s kojim se uspoređuje novi vrh.
	prethodnihDana = 30
	// prepisIspravka je koliko se dana unatrag svaki put iznova upisuje
	// ispravljeni vodostaj: ručno očitanje mijenja ispravak do deset dana
	// unatrag (javnivodostaji, rasponIspravka), a dan više pokriva kasni upis.
	prepisIspravka = 11
)

// Vrste zapisa u tablici svjeza_arhiva.
const (
	VrstaLetva = "letva"
	VrstaTocka = "tocka"
)

// Pripremi stvara tablice svježe arhive u bazi čvora: po letvi ili točki
// dokle je uloženo, kad je zadnji put izdan paket, čeka li uloženo paket i
// je li promjena velika, te sažetak zadnjeg ulaganja i izdavanja.
// Lokalno: ne ide u knjigu ni u razmjenu.
func Pripremi(baza *sql.DB) error {
	_, err := baza.Exec(`CREATE TABLE IF NOT EXISTS svjeza_arhiva (
		kljuc TEXT PRIMARY KEY,
		vrsta TEXT NOT NULL,
		do INTEGER NOT NULL,
		ulozeno INTEGER NOT NULL,
		izdano INTEGER NOT NULL DEFAULT 0,
		ceka INTEGER NOT NULL DEFAULT 0,
		velika INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE IF NOT EXISTS svjeza_starije (
		kljuc TEXT PRIMARY KEY,
		ulozeno INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS svjeza_arhiva_krug (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		ulozeno INTEGER NOT NULL DEFAULT 0,
		letvi INTEGER NOT NULL DEFAULT 0,
		tocaka INTEGER NOT NULL DEFAULT 0,
		izdano INTEGER NOT NULL DEFAULT 0,
		paketa INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

// NajviseNovihMapa je koliko novih mapa u stablu jedno ulaganje najviše
// napravi. Prvo ulaganje u novu mapu uzme sva očitanja iz baze, a svaku
// novu letvu treba izgraditi i izdati paketom, pa ostale čekaju iduće
// ulaganje.
const NajviseNovihMapa = 10

// Ulagac ulaže svježe podatke ovog čvora u stablo.
type Ulagac struct {
	Baza    *sql.DB // baza čvora: očitanja, letve, vodotoci i evidencija ulaganja
	Oborine *sql.DB // baza oborina (satne); nil bez oborina
	Koren   string  // stablo izvornih datoteka arhive
	// Arhiva je arhiva ovog računala, samo za čitanje: po njoj se zna ima li
	// letva ili točka povijest i drži li arhiva već niz koji u stablu nema
	// datoteku. nil bez arhive.
	Arhiva *sql.DB
	// UMrezi javlja ima li mreža paket arhive letve ili točke, i kad ovdje
	// nije ugrađen. nil bez razmjene.
	UMrezi func(kljuc string) (bool, error)
	// Kvarovi daje kvarove mjernog uređaja letve od od do do koje je
	// potvrdila susjedna letva, istim prepoznavanjem kojim ih lanac
	// prognoze ne uzima. nil bez prepoznavanja: popis kvarova programa tada
	// drži samo ručne oznake i već upisane kvarove.
	Kvarovi func(letva string, od, do time.Time) ([]KvarLetve, error)
	// Skokovi daje sud o tome koje vodostaje letve od od do do prognoza ne
	// uzima zbog pravila skoka (prognoza.Sito.Skokovi). nil bez prognoze:
	// upisani retci tada ostaju.
	Skokovi func(letva string, od, do time.Time) (SudSkoka, error)
	// CekanjaRucnog su letve kojima vrijednosti uređaja čekaju ručno
	// očitanje, po šifri (models.CekanjeRucnog). nil kad ništa ne čeka.
	CekanjaRucnog func(sada time.Time) (map[string]models.CekanjeRucnog, error)
}

// Ishod je što je jedno ulaganje napravilo.
type Ishod struct {
	Letve  []string // letve u koje je nešto uloženo
	Tocke  []string // točke u koje je nešto uloženo
	Velike []string // letve i točke s velikom promjenom
	// NoveMape su letve i točke kojima je ovo ulaganje napravilo mapu u
	// stablu, najviše NajviseNovihMapa; letve su prve, a točaka je na kraju
	// NoveMapeTocaka. CekajuMapu su one koje mapu nemaju, a čekaju iduće
	// ulaganje jer je novih mapa već dosta.
	NoveMape           []string
	NoveMapeTocaka     int
	NoveMapeSPovijescu []string // nove mape otvorene uz postojeći lokalni niz u arhivi
	CekajuMapu         []string
	// BezMape su letve i točke bez mape u stablu kojima se mapa ne pravi,
	// jer već imaju primljen paket u arhivi ovog računala ili paket u mreži:
	// gradnja iz nove mape potisnula bi tu povijest. Ne ulažu se. Letve su
	// prve, a točaka je na kraju BezMapeTocaka.
	BezMape       []string
	BezMapeTocaka int
	// Zateceni su nizovi („letva izvor/veličina”) koji nisu uloženi jer u
	// stablu nemaju datoteku, a arhiva ih već drži.
	Zateceni []string
	// Preskocene su letve i točke koje nisu uložene zbog greške, s
	// razlogom. Uloži ih iduće ulaganje, od zadnjeg dana koji im je uložen.
	Preskocene []Preskok
	// Kvarovi su letve kojima se promijenio popis kvarova programa: grade
	// se iste noći i kad im ništa nije uloženo, a veliku promjenu dobiju
	// samo kad se promijene već izdani sati, osim letve koja još nije
	// izdana: ona je dobije uz svaku promjenu popisa.
	Kvarovi []string
	// Neprovjereni su službeni nizovi („letva izvor/veličina (sati)”) u
	// kojima je ostala vrijednost iz stabla, a ne zna se je li ju dalo živo
	// očitanje, jer u knjizi više nema svih njegovih verzija.
	Neprovjereni []string
	// RucneBezMape su letve koje imaju samo ručna očitanja, a u stablu
	// nemaju mapu. Svježa im mapu ne pravi, pa se ne ulažu.
	RucneBezMape []string
	// skokovi su retci skokova uloženih letvi za popis kvarova programa,
	// izračunati prije upisa u stablo (izracunajSkokove).
	skokovi map[string][]arhiva.KvarPrograma
}

// Preskok je letva ili točka koja nije uložena i zašto.
type Preskok struct {
	Kljuc  string // letva ili točka
	Greska error
}

// najviseUPoruci je koliko preskočenih poruka nabraja; ostale broji
const najviseUPoruci = 3

// PreskoceneUkratko su preskočene letve i točke s razlogom u jednom retku:
// prve tri, pa koliko ih je još.
func (iz Ishod) PreskoceneUkratko() string {
	return ukratko(len(iz.Preskocene), func(i int) string {
		p := iz.Preskocene[i]
		return p.Kljuc + " (" + strings.ReplaceAll(p.Greska.Error(), "\n", "; ") + ")"
	})
}

// BezMapeUkratko su letve i točke bez mape u stablu u jednom retku: koliko
// je kojih, prve tri šifre, pa koliko ih je još.
func (iz Ishod) BezMapeUkratko() string {
	return fmt.Sprintf("%d letvi i %d točaka nema mapu u stablu, a nova se ne pravi jer su im podaci stigli s drugog računala, pa se ne ulažu: %s",
		len(iz.BezMape)-iz.BezMapeTocaka, iz.BezMapeTocaka, ukratko(len(iz.BezMape), func(i int) string { return iz.BezMape[i] }))
}

// NoveMapeUkratko su nove mape u stablu u jednom retku: koliko je letvi i
// koliko točaka, prve tri šifre, i koliko ih još čeka.
func (iz Ishod) NoveMapeUkratko() string {
	s := fmt.Sprintf("napravljena je mapa u stablu za %d letvi i %d točaka: %s",
		len(iz.NoveMape)-iz.NoveMapeTocaka, iz.NoveMapeTocaka, ukratko(len(iz.NoveMape), func(i int) string { return iz.NoveMape[i] }))
	if len(iz.CekajuMapu) > 0 {
		s += fmt.Sprintf("; još %d čeka iduće ulaganje, jer jedno ulaganje pravi najviše %d novih mapa", len(iz.CekajuMapu), NajviseNovihMapa)
	}
	if len(iz.NoveMapeSPovijescu) > 0 {
		s += fmt.Sprintf("; upozorenje: u arhivi već imaju lokalni niz: %s", ukratko(len(iz.NoveMapeSPovijescu), func(i int) string { return iz.NoveMapeSPovijescu[i] }))
	}
	return s
}

// RucneBezMapeUkratko su letve sa samo ručnim očitanjima bez mape u
// stablu, u jednom retku: koliko ih je, prve tri, pa koliko ih je još.
func (iz Ishod) RucneBezMapeUkratko() string {
	return fmt.Sprintf("%d letvi ima samo ručna očitanja, a mapu u stablu nemaju, pa im se ručna ne ulažu: %s",
		len(iz.RucneBezMape), ukratko(len(iz.RucneBezMape), func(i int) string { return iz.RucneBezMape[i] }))
}

// ZateceniUkratko su nizovi koji nisu uloženi jer ih arhiva već drži, u
// jednom retku: koliko ih je, prva tri, pa koliko ih je još.
func (iz Ishod) ZateceniUkratko() string {
	return fmt.Sprintf("%d nizova nije uloženo, jer u stablu nemaju datoteku, a arhiva ih već drži, pa bi ih gradnja svela na nove dane: %s",
		len(iz.Zateceni), ukratko(len(iz.Zateceni), func(i int) string { return iz.Zateceni[i] }))
}

// NeprovjereniUkratko su službeni nizovi s vrijednostima za koje se ne zna
// odakle su, u jednom retku: koliko ih je, prva tri, pa koliko ih je još.
func (iz Ishod) NeprovjereniUkratko() string {
	return fmt.Sprintf("u %d službenih nizova ostala je vrijednost koju je arhiva već imala, jer se ne zna je li ju dalo živo očitanje, a baza sad ima drugu: %s",
		len(iz.Neprovjereni), ukratko(len(iz.Neprovjereni), func(i int) string { return iz.Neprovjereni[i] }))
}

// ukratko spaja prvih najviseUPoruci od n stavki u jedan redak, pa dopiše
// koliko ih je još.
func ukratko(n int, stavka func(int) string) string {
	dijelovi := make([]string, 0, najviseUPoruci+1)
	for i := range min(n, najviseUPoruci) {
		dijelovi = append(dijelovi, stavka(i))
	}
	if n > najviseUPoruci {
		dijelovi = append(dijelovi, fmt.Sprintf("i još %d", n-najviseUPoruci))
	}
	return strings.Join(dijelovi, ", ")
}

// Ulozi uloži završene dane do ponoći dana sada (po zagrebačkom vremenu):
// vodostaje letvi kad je letve istina, a točke kad je tocke istina. Letva ili
// točka s greškom se preskoči (Ishod.Preskocene), a ostale se ulože.
func (u *Ulagac) Ulozi(sada time.Time, letve, tocke bool) (Ishod, error) {
	var iz Ishod
	if err := Pripremi(u.Baza); err != nil {
		return iz, err
	}
	l := sada.In(models.Zagreb)
	kraj := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, models.Zagreb)
	stablo, err := arhiva.LetveStabla(u.Koren)
	if err != nil {
		return iz, err
	}
	var ostaci error
	if letve {
		if err := u.uloziLetve(stablo, kraj, sada, &iz, &ostaci); err != nil {
			return iz, errors.Join(ostaci, err)
		}
	}
	if tocke && u.Oborine != nil {
		if err := u.uloziTocke(stablo, kraj, sada, &iz, &ostaci); err != nil {
			return iz, errors.Join(ostaci, err)
		}
	}
	if len(iz.Letve)+len(iz.Tocke) > 0 {
		_, err = u.Baza.Exec(`INSERT INTO svjeza_arhiva_krug (id, ulozeno, letvi, tocaka) VALUES (1, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET ulozeno = excluded.ulozeno, letvi = excluded.letvi, tocaka = excluded.tocaka`,
			sada.Unix(), len(iz.Letve), len(iz.Tocke))
	}
	return iz, errors.Join(ostaci, err)
}

// zapis je ono što se o letvi ili točki pamti.
type zapis struct {
	do, izdano, ulozeno int64
	ima                 bool
}

func (u *Ulagac) zapis(kljuc string) (zapis, error) {
	var z zapis
	err := u.Baza.QueryRow(`SELECT do, izdano, ulozeno FROM svjeza_arhiva WHERE kljuc = ?`, kljuc).Scan(&z.do, &z.izdano, &z.ulozeno)
	if err == sql.ErrNoRows {
		return z, nil
	}
	z.ima = err == nil
	return z, err
}

// pocetak je prvi trenutak koji se ulaže: prvi put sve što baza ima, a
// inače preklop dana prije zadnjeg uloženog.
func (z zapis) pocetak() time.Time {
	if !z.ima {
		return time.Unix(0, 0).UTC()
	}
	return time.Unix(z.do, 0).In(models.Zagreb).AddDate(0, 0, -preklop)
}

// zapamti upiše dokle je uloženo i da uloženo čeka paket.
func (u *Ulagac) zapamti(kljuc, vrsta string, kraj, sada time.Time, velika bool) error {
	v := 0
	if velika {
		v = 1
	}
	_, err := u.Baza.Exec(`INSERT INTO svjeza_arhiva (kljuc, vrsta, do, ulozeno, ceka, velika) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(kljuc) DO UPDATE SET vrsta = excluded.vrsta, do = excluded.do, ulozeno = excluded.ulozeno,
			ceka = 1, velika = max(svjeza_arhiva.velika, excluded.velika)`,
		kljuc, vrsta, kraj.Unix(), sada.Unix(), v)
	return err
}

// niz je jedan niz za ulaganje: letva, izvor i veličina.
type niz struct{ letva, izvor, velicina string }

// ocitanje je jedno preuzeto očitanje letve.
type ocitanje struct {
	id           string // oznaka zapisa u bazi
	letva, izvor string
	kad          time.Time
	vodostaj     *float64
	protok       *float64
	temperatura  *float64
	// ispravljeno je vodostaj ispravljen po ručnom očitanju, samo kad se
	// razlikuje od onoga što je rekao izvor.
	ispravljeno *float64
}

// vrijednost je ono što je očitanje dalo za veličinu; nil kad je nema.
func (o ocitanje) vrijednost(velicina string) *float64 {
	switch velicina {
	case "vodostaj":
		return o.vodostaj
	case "protok":
		return o.protok
	case "ispravljeno":
		return o.ispravljeno
	}
	return o.temperatura
}

// uloziLetve uloži očitanja živih izvora svake letve, abecedom; letva bez
// mape u stablu dobije novu (slivZa). Letva s greškom, na primjer s nizom u
// stablu koji se ne da pročitati, ide u iz.Preskocene, a ulaganje nastavi
// sa sljedećom: jedna letva ne smije danima ostaviti bez arhive letve iza
// sebe i oborinske točke.
func (u *Ulagac) uloziLetve(stablo map[string]string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	letve, err := stupac(u.Baza, `SELECT DISTINCT s.code FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.source = ? AND r.origin IN (`+mjesta(len(IzvoriUzivo))+`) ORDER BY s.code`,
		append([]any{models.ReadingSourceImport}, podrijetla()...)...)
	if err != nil {
		return err
	}
	for _, letva := range letve {
		if err := u.uloziLetvu(letva, stablo[letva], kraj, sada, iz, ostaci); err != nil {
			iz.Preskocene = append(iz.Preskocene, Preskok{Kljuc: letva, Greska: err})
		}
	}
	u.uloziSamoRucne(stablo, letve, obradjene(iz), kraj, sada, iz, ostaci)
	if err := u.popisiKvarove(sada, iz.Letve, iz, ostaci); err != nil {
		*ostaci = errors.Join(*ostaci, fmt.Errorf("popis kvarova programa: %w", err))
	}
	return nil
}

// uloziLetvu uloži očitanja jedne letve iz njezina opsega (opsegLetve) do
// kraja. Letva kojoj se skokovi ne daju izračunati ne ulaže se
// (izracunajSkokove), a letva bez mape u stablu dobije novu (slivZa).
func (u *Ulagac) uloziLetvu(letva, sliv string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	z, err := u.zapis(letva)
	if err != nil {
		return err
	}
	o, starije, err := u.opsegLetve(sliv, letva, z)
	if err != nil {
		return err
	}
	ocitanja, err := u.ocitanja(letva, minVrijeme(o.od.AddDate(0, 0, -prethodnihDana), o.pocetak()), kraj)
	if err != nil {
		return err
	}
	ulaze := o.uzmi(ocitanja)
	if err := u.izracunajSkokove(letva, ulaze, sada, iz); err != nil {
		return err
	}
	nizovi := poNizovima(ulaze)
	sliv, nova, err := u.slivZa(letva, sliv, false, nizovi, iz)
	if err != nil || sliv == "" {
		return err
	}
	maknuto, err := u.upisiLetvu(sliv, letva, nizovi, ocitanja, o, kraj, iz, ostaci)
	if err != nil {
		return err
	}
	if err := u.zabiljeziLetvu(iz, letva, velikaLetve(z, ocitanja, maknuto), kraj, sada, starije); err != nil {
		return err
	}
	iz.zapamtiNovu(letva, nova, false)
	return nil
}

// upisiLetvu upiše nizove letve u stablo, pa prepiše i njezine ispravljene
// nizove i ručna očitanja (uloziRucna). Niz koji arhiva već drži, a u
// stablu nema datoteku, preskoči (bezZatecenih), a uvezene službene
// vrijednosti ostavi (cuvajSluzbene). Javlja je li iz stabla maknuto koje
// ručno očitanje.
func (u *Ulagac) upisiLetvu(sliv, letva string, nizovi map[niz][]arhiva.Redak, ocitanja []ocitanje, o opseg, kraj time.Time, iz *Ishod, ostaci *error) (bool, error) {
	nizovi, err := u.bezZatecenih(sliv, nizovi, iz)
	if err != nil {
		return false, err
	}
	if err := u.cuvajSluzbene(sliv, letva, nizovi, ocitanja, kraj, iz); err != nil {
		return false, err
	}
	if err := u.dopuni(sliv, nizovi, ostaci); err != nil {
		return false, err
	}
	if err := u.prepisiIspravljene(sliv, letva, ocitanja, o, kraj, iz, ostaci); err != nil {
		return false, err
	}
	_, maknuto, err := u.uloziRucna(sliv, letva, kraj, iz, ostaci)
	return maknuto, err
}

// zapamtiNovu doda letvu ili točku na popis novih mapa, kad je mapa nova.
func (iz *Ishod) zapamtiNovu(kljuc string, nova, tocka bool) {
	if !nova {
		return
	}
	iz.NoveMape = append(iz.NoveMape, kljuc)
	if tocka {
		iz.NoveMapeTocaka++
	}
}

// velikaLetve javlja je li uloženo u letvu velika promjena: promijenili su
// se već uloženi dani (VelikaPromjena) ili je iz stabla maknuto ručno
// očitanje.
func velikaLetve(z zapis, ocitanja []ocitanje, maknutoRucno bool) bool {
	return maknutoRucno || VelikaPromjena(vodostajiPoDanu(ocitanja), z.prviNovi())
}

// zabiljeziLetvu zapamti uloženo u letvu, a uz jednokratno ulaganje starijih
// očitanja i da je obavljeno.
func (u *Ulagac) zabiljeziLetvu(iz *Ishod, letva string, velika bool, kraj, sada time.Time, starije bool) error {
	if err := u.zabiljezi(iz, letva, VrstaLetva, kraj, sada, velika); err != nil || !starije {
		return err
	}
	_, err := u.Baza.Exec(`INSERT OR IGNORE INTO svjeza_starije (kljuc, ulozeno) VALUES (?, ?)`, letva, sada.Unix())
	return err
}

// opsegLetve je ono što se ulaže u letvu (odKada), a kad neki njezin niz u
// stablu zaostaje, sve od kraja njegove datoteke (odZaostalih).
func (u *Ulagac) opsegLetve(sliv, letva string, z zapis) (o opseg, starije bool, err error) {
	if o, starije, err = u.odKada(letva, z); err == nil {
		o.od, err = u.odZaostalih(sliv, letva, o.od)
	}
	return o, starije, err
}

// odKada je ono što se ulaže u letvu: sve od zadnjeg uloženog dana s
// preklopom i ranija očitanja promijenjena poslije zadnjeg ulaganja
// (opsegUlozene). Letva koja je već uložena
// jednom uloži cijelu svoju povijest iz baze (starije je istina): arhiva je
// živa očitanja počela primati tek u rujnu 2026., a starija se iz baze
// brišu samo kad ih arhiva drži (plan optimizacije diska, korak 4).
func (u *Ulagac) odKada(letva string, z zapis) (o opseg, starije bool, err error) {
	if !z.ima {
		return opseg{od: z.pocetak()}, true, nil // prvo ulaganje ionako uzima sve
	}
	var n int
	if err := u.Baza.QueryRow(`SELECT count(*) FROM svjeza_starije WHERE kljuc = ?`, letva).Scan(&n); err != nil {
		return o, false, err
	}
	if n > 0 {
		o, err = u.opsegUlozene(letva, z)
		return o, false, err
	}
	return opseg{od: time.Unix(0, 0).UTC()}, true, nil
}

// dopuni upiše nizove u stablo, redom izvora i veličine.
func (u *Ulagac) dopuni(sliv string, nizovi map[niz][]arhiva.Redak, ostaci *error) error {
	for _, n := range poredani(nizovi) {
		_, err := arhiva.Dopuni(u.Koren, sliv, n.letva, n.izvor, n.velicina, "satni", nizovi[n])
		if err = arhiva.SkupiOstatak(err, ostaci); err != nil {
			return fmt.Errorf("%s/%s: %w", n.izvor, n.velicina, err)
		}
	}
	return nil
}

// zabiljezi zapamti uloženo i doda ga u ishod.
func (u *Ulagac) zabiljezi(iz *Ishod, kljuc, vrsta string, kraj, sada time.Time, velika bool) error {
	if err := u.zapamti(kljuc, vrsta, kraj, sada, velika); err != nil {
		return err
	}
	if vrsta == VrstaLetva {
		iz.Letve = append(iz.Letve, kljuc)
	} else {
		iz.Tocke = append(iz.Tocke, kljuc)
	}
	if velika {
		iz.Velike = append(iz.Velike, kljuc)
	}
	return nil
}

// prviNovi je prvi dan (od 1970., po zagrebačkom vremenu) koji dosad nije
// bio uložen; nula prvi put.
func (z zapis) prviNovi() int64 {
	if !z.ima {
		return 0
	}
	return danUZagrebu(time.Unix(z.do, 0))
}

// stupac čita prvi stupac upita kao popis.
func stupac(db *sql.DB, upit string, args ...any) ([]string, error) {
	r, err := db.Query(upit, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []string
	for r.Next() {
		var s string
		if err := r.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, r.Err()
}

// stupciOcitanja su stupci očitanja koje svježa arhiva stavlja u arhivu.
// Svi moraju biti u repository.StupciArhive: izmjena tih stupaca briše
// oznaku izdanja, pa se očitanje ne preskače.
const stupciOcitanja = "r.measured_at, r.origin, r.level_cm, r.sirovo_cm, r.flow_m3s, r.flow_method, r.flow_note, r.temp_c"

// ocitanja čita očitanja letve iz živih izvora od–do (do isključivo). Ne
// uzima već uloženo (ručnim ulaganjem, pod izvorom cop), ni ono čija
// kvaliteta nije izmjerena (models.PouzdaneKvalitete): sumnjivo,
// rekonstruirano. Svako očitanje s vrijednošću uređaja preračunava
// umjerenjem koje je za letvu vrijedilo u trenutku mjerenja.
func (u *Ulagac) ocitanja(letva string, od, do time.Time) ([]ocitanje, error) {
	redci, err := u.citajOcitanja(letva, od, do)
	if err != nil {
		return nil, err
	}
	umj, err := u.umjerenjaRedaka(redci)
	if err != nil {
		return nil, err
	}
	out := make([]ocitanje, len(redci))
	for i, o := range redci {
		out[i] = o.ocitanje(letva, umj[o.letvaID].za(o.kad))
	}
	return out, nil
}

// citajOcitanja dohvaća retke očitanja jedne letve iz baze prije čitanja
// povijesti umjerenja, da upit nad bazom ne ostane otvoren.
func (u *Ulagac) citajOcitanja(letva string, od, do time.Time) ([]redakOcitanja, error) {
	upit := `SELECT r.id, s.id, ` + stupciOcitanja + `,
			s.umjerenje_odsjecak, s.umjerenje_nagib
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.izdanje = '' AND r.quality IN (` + mjesta(len(models.PouzdaneKvalitete)) + `)
			AND r.measured_at >= ? AND r.measured_at < ? AND r.origin IN (` + mjesta(len(IzvoriUzivo)) + `)
		ORDER BY r.measured_at`
	args := []any{letva, models.ReadingSourceImport}
	for _, k := range models.PouzdaneKvalitete {
		args = append(args, k)
	}
	args = append(append(args, od.UTC(), do.UTC()), podrijetla()...)
	var out []redakOcitanja
	err := zaRetke(u.Baza, upit, args, func(r *sql.Rows) error {
		var o redakOcitanja
		if err := r.Scan(&o.id, &o.letvaID, &o.kad, &o.podrijetlo, &o.razina, &o.sirovo, &o.protok, &o.metoda, &o.biljeska, &o.temp,
			&o.odsjecak, &o.nagib); err != nil {
			return err
		}
		out = append(out, o)
		return nil
	})
	return out, err
}

// redakOcitanja je redak upita očitanja.
type redakOcitanja struct {
	kad                          time.Time
	id, letvaID                  string
	podrijetlo, metoda, biljeska string
	razina, sirovo               sql.NullInt64
	protok, temp                 sql.NullFloat64
	odsjecak, nagib              sql.NullFloat64 // sadašnje umjerenje mjernog uređaja letve
}

// sadasnjeUmjerenje vraća sadašnje umjerenje letve pročitano iz tablice stations.
func (r redakOcitanja) sadasnjeUmjerenje() models.Umjerenje {
	return models.Station{UmjerenjeOdsjecak: nullBroj(r.odsjecak), UmjerenjeNagib: nullBroj(r.nagib)}.Umjerenje()
}

// ocitanje je redak kako se ulaže. Vodostaj je onaj s mjernog uređaja
// preračunat umjerenjem letve umj (Station.Umjeri, isto kao pri preuzimanju),
// a prije ispravka po ručnom očitanju: arhiva drži što je izvor rekao, a
// ručno očitanje ima svoj izvor ispred dojava. SirovoCm je vrijednost
// uređaja prije umjerenja i ispravka; bez njega očitanje nije ni umjereno
// ni ispravljeno, pa vrijedi upisani vodostaj. Očitanje kojem je vodostaj
// ispražnjen nema ga ni kad je vrijednost uređaja uz njega ostala: maknuo ga
// je čovjek jer nije dobar. Protok koji je goCOP
// izračunao našom krivuljom nije podatak izvora, pa se ne ulaže; uz
// ispravljeni vodostaj ulaže se protok koji je izvor dao uz vrijednost
// uređaja (models.ProtokIzvora).
func (r redakOcitanja) ocitanje(letva string, umj models.Umjerenje) ocitanje {
	o := ocitanje{id: r.id, letva: letva, izvor: IzvoriUzivo[r.podrijetlo], kad: r.kad}
	switch {
	case !r.razina.Valid:
	case r.sirovo.Valid:
		o.vodostaj = broj(float64(umj.Umjeri(int(r.sirovo.Int64))))
		if float64(r.razina.Int64) != *o.vodostaj {
			o.ispravljeno = broj(float64(r.razina.Int64))
		}
	default:
		o.vodostaj = broj(float64(r.razina.Int64))
	}
	o.protok = models.ProtokIzvora(nullBroj(r.protok), r.metoda, r.biljeska)
	if r.temp.Valid {
		o.temperatura = broj(r.temp.Float64)
	}
	return o
}

// nullBroj je broj iz baze ili nil kad ga nema.
func nullBroj(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

func broj(v float64) *float64 { return &v }

// poNizovima slaže očitanja u nizove po izvoru i veličini.
func poNizovima(ocitanja []ocitanje) map[niz][]arhiva.Redak {
	out := map[niz][]arhiva.Redak{}
	for _, o := range ocitanja {
		dodajOcitanje(out, o)
	}
	return out
}

// zaUlaganje su očitanja koja se ulažu: puni sati, kao i u operativi; izvor
// koji među njima puni sat nema nijednom ulaže se kakav jest.
func zaUlaganje(ocitanja []ocitanje) []ocitanje {
	punih := map[string]bool{}
	for _, o := range ocitanja {
		if punSat(o.kad) {
			punih[o.izvor] = true
		}
	}
	var out []ocitanje
	for _, o := range ocitanja {
		if !punih[o.izvor] || punSat(o.kad) {
			out = append(out, o)
		}
	}
	return out
}

// ispravljeniIzvora su ispravljeni vodostaji jednog izvora letve i trenuci
// svih njegovih očitanja iz baze, i onih bez ispravka.
type ispravljeniIzvora struct {
	redci []arhiva.Redak
	uBazi map[int64]bool
}

// ispravljeni slaže ispravljene vodostaje po izvoru. Svaki izvor letve ima
// svoj popis, i prazan, da prepis makne sate kojima je ispravak u
// međuvremenu ukinut.
func ispravljeni(ocitanja []ocitanje) map[string]ispravljeniIzvora {
	out := map[string]ispravljeniIzvora{}
	for _, o := range ocitanja {
		i, ima := out[o.izvor]
		if !ima {
			i.uBazi = map[int64]bool{}
		}
		i.uBazi[o.kad.Unix()] = true
		if o.ispravljeno != nil && arhiva.MogucaVrijednost("vodostaj", *o.ispravljeno) {
			i.redci = append(i.redci, arhiva.Redak{Vrijeme: o.kad.UTC(), Vrijednost: *o.ispravljeno})
		}
		out[o.izvor] = i
	}
	return out
}

// mijenja javlja prepisuje li se ispravljeni vodostaj trenutka t: u zadnjim
// danima, od novije do kraja, svaki, a prije njih samo onaj kojem je
// očitanje još u bazi. Stara javna očitanja baza zaboravi kad ih arhiva drži
// (ZaboraviJavna), pa ispravljeni vodostaj takvog sata stoji još samo u
// stablu.
func (i ispravljeniIzvora) mijenja(novije, kraj time.Time) func(time.Time) bool {
	return func(t time.Time) bool {
		return i.uBazi[t.Unix()] || (!t.Before(novije) && t.Before(kraj))
	}
}

// prepisiIspravljene iznova upiše ispravljene vodostaje letve iz opsega o
// do kraja, a barem zadnjih prepisIspravka dana, po izvoru
// (arhiva.PrepisiSate). Koji se sati pritom mijenjaju, kaže mijenja.
func (u *Ulagac) prepisiIspravljene(sliv, letva string, ocitanja []ocitanje, o opseg, kraj time.Time, iz *Ishod, ostaci *error) error {
	novije := kraj.AddDate(0, 0, -prepisIspravka)
	o.od = minVrijeme(o.od, novije)
	po := ispravljeni(o.uzmi(ocitanja))
	izvori := make([]string, 0, len(po))
	for izvor := range po {
		izvori = append(izvori, izvor)
	}
	sort.Strings(izvori)
	for _, izvor := range izvori {
		ide, err := u.prepisujeSe(sliv, niz{letva, arhiva.Ispravljeni(izvor), "vodostaj"}, po[izvor].redci, iz)
		if err != nil {
			return fmt.Errorf("%s: %w", letva, err)
		}
		if !ide {
			continue
		}
		err = arhiva.PrepisiSate(u.Koren, sliv, letva, arhiva.Ispravljeni(izvor), "vodostaj", "satni",
			po[izvor].mijenja(novije, kraj), po[izvor].redci)
		if err = arhiva.SkupiOstatak(err, ostaci); err != nil {
			return fmt.Errorf("%s: %w", letva, err)
		}
	}
	return nil
}

// prepisujeSe javlja smije li se niz (ispravljeni ili ručni) prepisati.
// Arhiva se pita samo kad niz ima što upisati (redci): bez toga prepis samo
// miče ukinute vrijednosti iz datoteke koja već postoji, a bez datoteke ne
// upiše ništa. Tako računalo kojem se arhiva ne da otvoriti ne preskoči
// letvu, a dnevnik ne javlja zatečen niz koji se nije ni ulagao.
func (u *Ulagac) prepisujeSe(sliv string, n niz, redci []arhiva.Redak, iz *Ishod) (bool, error) {
	if len(redci) == 0 {
		return true, nil
	}
	zatecen, err := u.zatecen(sliv, n, iz)
	return !zatecen, err
}

// dodajOcitanje doda vrijednosti očitanja u nizove njegovih veličina;
// vrijednost koju gradnja ne bi primila preskoči.
func dodajOcitanje(out map[niz][]arhiva.Redak, o ocitanje) {
	for _, velicina := range []string{"vodostaj", "protok", "temperatura"} {
		if v := o.vrijednost(velicina); v != nil && arhiva.MogucaVrijednost(velicina, *v) {
			k := niz{o.letva, o.izvor, velicina}
			out[k] = append(out[k], arhiva.Redak{Vrijeme: o.kad.UTC(), Vrijednost: *v})
		}
	}
}

func punSat(t time.Time) bool { return t.Minute() == 0 && t.Second() == 0 }

// poredani su nizovi redom izvora i veličine, da ulaganje ide uvijek istim
// redom.
func poredani[V any](m map[niz]V) []niz {
	out := make([]niz, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].izvor != out[j].izvor {
			return out[i].izvor < out[j].izvor
		}
		return out[i].velicina < out[j].velicina
	})
	return out
}

// vodostajiPoDanu je dnevni srednjak vodostaja letve (svi izvori zajedno),
// po danu od 1970. po zagrebačkom vremenu, iz ispravljenih vrijednosti gdje
// ih ima, kao u spojenom nizu.
func vodostajiPoDanu(ocitanja []ocitanje) map[int64]float64 {
	zbroj, n := map[int64]float64{}, map[int64]int{}
	for _, o := range ocitanja {
		if o.vodostaj == nil {
			continue
		}
		v := o.vodostaj
		if o.ispravljeno != nil {
			v = o.ispravljeno
		}
		d := danUZagrebu(o.kad)
		zbroj[d] += *v
		n[d]++
	}
	out := map[int64]float64{}
	for d, z := range zbroj {
		out[d] = z / float64(n[d])
	}
	return out
}

// danUZagrebu je dan od 1970. kojem trenutak pripada po zagrebačkom
// vremenu.
func danUZagrebu(t time.Time) int64 {
	l := t.In(models.Zagreb)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
}

// VelikaPromjena javlja je li u novim danima (od dana od dalje) vodostaj
// letve dovoljno promijenjen da paket ide odmah, a ne tek za tjedan: dnevni
// srednjak se od prethodnog dana razlikuje za više od DanPromjena cm, ili je
// novi najviši dnevni srednjak za više od NoviVrh cm iznad najvišeg u
// prethodnih 30 dana. Prvo ulaganje (od 0) nije velika promjena: paket
// ionako ide odmah. dani su dnevni srednjaci po danu od 1970.
func VelikaPromjena(dani map[int64]float64, od int64) bool {
	if od == 0 {
		return false
	}
	redom := make([]int64, 0, len(dani))
	for d := range dani {
		redom = append(redom, d)
	}
	sort.Slice(redom, func(i, j int) bool { return redom[i] < redom[j] })
	stariVrh, imaStari := math.Inf(-1), false
	noviVrh := math.Inf(-1)
	for i, d := range redom {
		if d < od {
			if d >= od-prethodnihDana {
				stariVrh, imaStari = math.Max(stariVrh, dani[d]), true
			}
			continue
		}
		noviVrh = math.Max(noviVrh, dani[d])
		if i > 0 && redom[i-1] == d-1 && math.Abs(dani[d]-dani[redom[i-1]]) > DanPromjena {
			return true
		}
	}
	return imaStari && noviVrh > stariVrh+NoviVrh
}

// sat Open-Meteo za ulaganje.
type satTocke struct {
	sat                          int64
	oborina, snijeg, temperatura sql.NullFloat64
}

// uloziTocke uloži prošle sate Open-Meteo svake točke, abecedom, iza letvi:
// oborinu, snijeg i temperaturu zraka, kao satne nizove izvora openmeteo
// (iza ERA5). Točka bez mape u stablu dobije novu (slivZa). Točka s greškom
// ide u iz.Preskocene, a ulaganje nastavi sa sljedećom, kao i kod letvi.
// Točke temperature za led („led-batina”) stoje u istoj tablici, ali u
// stablo ne idu: led ih čita izravno iz baze oborina, pa se ne ulažu i ne
// dobivaju mapu.
func (u *Ulagac) uloziTocke(stablo map[string]string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	tocke, err := stupac(u.Oborine, `SELECT DISTINCT kisomjer FROM satne WHERE prognoza = 0 ORDER BY kisomjer`)
	if err != nil {
		return err
	}
	for _, t := range tocke {
		if strings.HasPrefix(t, led.PrefiksTocke) {
			continue
		}
		if err := u.uloziTocku(t, stablo[t], kraj, sada, iz, ostaci); err != nil {
			iz.Preskocene = append(iz.Preskocene, Preskok{Kljuc: t, Greska: err})
		}
	}
	return nil
}

// uloziTocku uloži sate jedne točke od zadnjeg uloženog dana (s preklopom)
// do kraja. Točka bez mape u stablu dobije novu mapu (slivZa). Dan s puno
// kiše je velika promjena.
func (u *Ulagac) uloziTocku(t, sliv string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	z, err := u.zapis(t)
	if err != nil {
		return err
	}
	sati, err := u.sati(t, z.pocetak(), kraj)
	if err != nil {
		return err
	}
	nizovi, kisa := nizoviTocke(t, sati)
	sliv, nova, err := u.slivZa(t, sliv, true, nizovi, iz)
	if err != nil || sliv == "" {
		return err
	}
	if nizovi, err = u.bezZatecenih(sliv, nizovi, iz); err != nil {
		return err
	}
	if err := u.dopuni(sliv, nizovi, ostaci); err != nil {
		return err
	}
	if err := u.zabiljezi(iz, t, VrstaTocka, kraj, sada, z.ima && jakaKisa(kisa, z.prviNovi())); err != nil {
		return err
	}
	iz.zapamtiNovu(t, nova, true)
	return nil
}

// nizoviTocke slaže sate točke u nizove po veličini i zbraja kišu po danu.
func nizoviTocke(t string, sati []satTocke) (map[niz][]arhiva.Redak, map[int64]float64) {
	nizovi := map[niz][]arhiva.Redak{}
	kisa := map[int64]float64{}
	for _, s := range sati {
		kad := time.Unix(s.sat*3600, 0).UTC()
		dodajSat(nizovi, niz{t, IzvorOpenMeteo, "oborina"}, kad, s.oborina)
		dodajSat(nizovi, niz{t, IzvorOpenMeteo, "snijeg"}, kad, s.snijeg)
		dodajSat(nizovi, niz{t, IzvorOpenMeteo, "temperatura-zraka"}, kad, s.temperatura)
		// sat nosi kišu prethodnog sata
		kisa[danUZagrebu(kad.Add(-time.Minute))] += s.oborina.Float64
	}
	return nizovi, kisa
}

// dodajSat doda vrijednost sata u niz kad je ima i gradnja bi je primila.
func dodajSat(nizovi map[niz][]arhiva.Redak, k niz, kad time.Time, v sql.NullFloat64) {
	if v.Valid && arhiva.MogucaVrijednost(k.velicina, v.Float64) {
		nizovi[k] = append(nizovi[k], arhiva.Redak{Vrijeme: kad, Vrijednost: math.Round(v.Float64*100) / 100})
	}
}

// jakaKisa javlja je li ijednog novog dana (od dana od) palo barem JakaKisa.
func jakaKisa(kisa map[int64]float64, od int64) bool {
	for d, mm := range kisa {
		if d >= od && mm >= JakaKisa {
			return true
		}
	}
	return false
}

// sati su prošli sati točke od–do (do isključivo); sat iz prognoze se ne
// ulaže.
func (u *Ulagac) sati(tocka string, od, do time.Time) ([]satTocke, error) {
	r, err := u.Oborine.Query(`SELECT sat, oborina, snijeg, temperatura FROM satne
		WHERE kisomjer = ? AND prognoza = 0 AND sat > ? AND sat <= ? ORDER BY sat`,
		tocka, od.Unix()/3600, do.Unix()/3600)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []satTocke
	for r.Next() {
		var s satTocke
		if err := r.Scan(&s.sat, &s.oborina, &s.snijeg, &s.temperatura); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, r.Err()
}

// NaRedu su letve i točke kojima uloženo čeka paket, a paket smije ići:
// velika promjena, nikad izdano ili je od zadnjeg paketa prošao tjedan.
func NaRedu(baza *sql.DB, sada time.Time) ([]string, error) {
	if err := Pripremi(baza); err != nil {
		return nil, err
	}
	return stupac(baza, `SELECT kljuc FROM svjeza_arhiva
		WHERE ceka = 1 AND (velika = 1 OR izdano = 0 OR izdano <= ?) ORDER BY vrsta, kljuc`,
		sada.Add(-IzdajSvakih).Unix())
}

// Izdano zapamti da su letve izgrađene i izdane u trenutku sada, i koliko je
// novih paketa nastalo.
func Izdano(baza *sql.DB, letve []string, paketa int, sada time.Time) error {
	if len(letve) == 0 {
		return nil
	}
	tx, err := baza.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, l := range letve {
		if _, err := tx.Exec(`UPDATE svjeza_arhiva SET izdano = ?, ceka = 0, velika = 0 WHERE kljuc = ?`, sada.Unix(), l); err != nil {
			return err
		}
	}
	if paketa > 0 {
		if _, err := tx.Exec(`INSERT INTO svjeza_arhiva_krug (id, izdano, paketa) VALUES (1, ?, ?)
			ON CONFLICT(id) DO UPDATE SET izdano = excluded.izdano, paketa = excluded.paketa`, sada.Unix(), paketa); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// BezPaketa zapamti da letve nemaju u arhivi ništa za paket (nalaz pregleda
// #1113): više ne čekaju, a velika promjena i vrijeme zadnjeg paketa ostaju,
// pa novo ulaganje odmah ide paketom. Letva zapisana kao izdana čekala bi
// tjedan, a drugo bi računalo dotad držalo obrisanu vrijednost.
func BezPaketa(baza *sql.DB, letve []string) error {
	for _, l := range letve {
		if _, err := baza.Exec(`UPDATE svjeza_arhiva SET ceka = 0 WHERE kljuc = ?`, l); err != nil {
			return err
		}
	}
	return nil
}

// Stanje je sažetak zadnjeg ulaganja i izdavanja ovog čvora.
type Stanje struct {
	Ulozeno       time.Time // zadnje ulaganje; nula kad ga nije bilo
	Letvi, Tocaka int
	Izdano        time.Time // zadnje izdavanje paketa; nula kad ga nije bilo
	Paketa        int
}

// ProcitajStanje čita sažetak; bez tablice je prazan.
func ProcitajStanje(baza *sql.DB) (Stanje, error) {
	var s Stanje
	var ulozeno, izdano int64
	err := baza.QueryRow(`SELECT ulozeno, letvi, tocaka, izdano, paketa FROM svjeza_arhiva_krug WHERE id = 1`).
		Scan(&ulozeno, &s.Letvi, &s.Tocaka, &izdano, &s.Paketa)
	if err == sql.ErrNoRows || (err != nil && strings.Contains(err.Error(), "no such table")) {
		return s, nil
	}
	if ulozeno > 0 {
		s.Ulozeno = time.Unix(ulozeno, 0)
	}
	if izdano > 0 {
		s.Izdano = time.Unix(izdano, 0)
	}
	return s, err
}

func mjesta(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// podrijetla su živi izvori redom, kao argumenti upita.
func podrijetla() []any {
	imena := make([]string, 0, len(IzvoriUzivo))
	for p := range IzvoriUzivo {
		imena = append(imena, p)
	}
	sort.Strings(imena)
	out := make([]any, len(imena))
	for i, p := range imena {
		out[i] = p
	}
	return out
}
