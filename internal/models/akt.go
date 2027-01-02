package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Akt je rješenje ili obavijest o uspostavi ili prekidu stupnja obrane od
// poplava, kako ga COP izdaje: po mjerodavnom vodomjeru i branjenom
// području, s dionicama koje iz toga slijede. Isti obrazac kao u mapi
// rješenja sektora B: zaglavlje, pravna osnova s vodostajem, naslov, dionice,
// datum i sat, standardna rečenica, potpisnik, primatelji.
//
// Akt se prvo sastavi kao nacrt, pa ga ovjeri onaj tko ga po stupnju smije
// donijeti. Ovjeren akt se više ne mijenja: ispravak je novi akt. Hitni akti
// COP-a nemaju klasu ni urudžbeni broj, pa ga nema ni ovdje; akt nosi redni
// broj u godini po sektoru, da se u popisu i u razgovoru zna o kojem je riječ.
type Akt struct {
	// Necitljivo su dijelovi zapisa koji se nisu dali pročitati; takav se ne sprema
	Necitljivo Necitljivo `json:"-"`

	ID     string `json:"id"`
	Sektor string `json:"sektor"`
	AreaID int    `json:"area_id"`
	Broj   int    `json:"broj"` // redni broj u godini po sektoru, dodijeljen pri ovjeri; 0 na nacrtu
	Godina int    `json:"godina"`

	Radnja  string       `json:"radnja"`  // AktUspostava, AktPrekid
	Stupanj DefensePhase `json:"stupanj"` // PRIPREMNO, REDOVNA, IZVANREDNA, IZVANREDNO_STANJE

	StationID   string `json:"station_id"`
	StationName string `json:"station_name"`
	Watercourse string `json:"watercourse"` // npr. "r. Dunav"

	// Po čemu se donosi: izmjeren vodostaj s tendencijom, ili prognoza
	VodostajCm  *int      `json:"vodostaj_cm,omitempty"`
	VodostajKad time.Time `json:"vodostaj_kad,omitempty"`
	Tendencija  string    `json:"tendencija,omitempty"` // TendencijaPorast, TendencijaOpadanje, TendencijaStagnacija
	Prognoza    string    `json:"prognoza,omitempty"`   // tekst prognoze kad se donosi po njoj, umjesto vodostaja
	// VodostajNapomena je napomena nacrta uz vodostaj iz očitanja kad mjerni
	// uređaj možda nije ispravan („Vodostaj u aktu nije potvrđen: …”, „Kvar
	// mjernog uređaja nije provjeren.”). Vidi se na nacrtu i pri ovjeri, a ne
	// ulazi u tekst akta, PDF, e-poštu, kod ovjere ni potpis (Odluke
	// (23. 12. 2026.)). Prazno uz dojavljen vodostaj i kad je uređaj ispravan.
	VodostajNapomena string `json:"vodostaj_napomena,omitempty"`
	// Led: obrana od leda (Državni plan, XXII.–XXIV.). Naslov i tekst akta
	// govore o ledu umjesto o poplavi, a razdoblje obrane ima osnovu
	// „ledene pojave”. Akt o prekidu nosi razlog akta koji prekida.
	Led bool `json:"led,omitempty"`

	// Uvod i Zavrsno su tekst akta sastavljen iz špranče pri sastavljanju
	// nacrta; do ovjere se smiju ispraviti, poslije ovjere stoje kako su
	// ovjereni. Prazno (akti prije špranče) znači da se tekst sastavlja iz
	// zadane špranče pri prikazu.
	Uvod    string `json:"uvod,omitempty"`
	Zavrsno string `json:"zavrsno,omitempty"`
	// Akt o prekidu stavlja izvan snage akt o uspostavi: PrekidaAktID je
	// taj akt, a IzvanSnage rečenica kako stoji na aktu ("Stavlja se izvan
	// snage Obavijest o uspostavi … B-1/2026 od …"); do ovjere se ispravlja.
	// Kad prekid obuhvaća dionice više akata, rečenica navodi sve, a
	// PrekidaAktID je odabrani ili zadnji od njih
	PrekidaAktID string `json:"prekida_akt_id,omitempty"`
	IzvanSnage   string `json:"izvan_snage,omitempty"`
	// Poveznice su retci na dnu akta, "naziv: adresa", kao na dosadašnjim
	// aktima (Glavni provedbeni plan, Državni plan)
	Poveznice string `json:"poveznice,omitempty"`

	Dionice    []AktDionica   `json:"dionice"`
	Vrijedi    time.Time      `json:"vrijedi"` // dan i sat od kojeg stupanj vrijedi
	Napomena   string         `json:"napomena,omitempty"`
	Potpisnik  string         `json:"potpisnik"` // funkcija potpisnika kako stoji na aktu
	Primatelji []AktPrimatelj `json:"primatelji"`

	Status     string     `json:"status"` // AktNacrt, AktOvjeren
	IzradioID  string     `json:"izradio_id"`
	Izradio    string     `json:"izradio"`
	IzradenoAt time.Time  `json:"izradeno_at"`
	OvjerioID  string     `json:"ovjerio_id,omitempty"`
	Ovjerio    string     `json:"ovjerio"` // ime i prezime onoga tko je ovjerio
	OvjerenoAt *time.Time `json:"ovjereno_at,omitempty"`
	OvjeraKod  string     `json:"ovjera_kod,omitempty"` // sažetak sadržaja pri ovjeri, za provjeru ispisa
	// UZamjeni: ovjerio je zamjenik ili druga razina, ne nositelj funkcije
	// potpisnika; na aktu uz ime stoji "u.z." (u zamjeni)
	UZamjeni bool   `json:"u_zamjeni,omitempty"`
	Cvor     string `json:"cvor,omitempty"` // čvor na kojem je ovjeren
	// Potpis je Ed25519 potpis sadržaja i ovjere ključem čvora na kojem je
	// akt ovjeren (base64); KljucCvora je javni ključ tog čvora. Po njima se
	// na svakom čvoru provjerava da akt nije mijenjan nakon ovjere.
	Potpis     string `json:"potpis,omitempty"`
	KljucCvora string `json:"kljuc_cvora,omitempty"`

	// Rucno je akt potpisan vlastoručno i ovjeren žigom, pa skeniran i
	// učitan; tada je sken izvornik
	Rucno *RucniPotpis `json:"rucno,omitempty"`
	// ZamjeneSkena su zamjene skena ovjerenog akta, najstarija prva: sken
	// je bio nečitak, falila je stranica ili je snimljen krivi papir. Prvi
	// sken ostaje u Rucno i u potpisu akta; zamjena se potpisuje zasebno, a
	// stari sken ostaje u povijesti akta.
	ZamjeneSkena []ZamjenaSkena `json:"zamjene_skena,omitempty"`
	// Storno: ovjeren akt je poništen, kad je pogreška to što je akt uopće
	// izdan (ispravak ide novim aktom). Poništen akt ostaje u popisu i ispisu,
	// označen, ali ne ulazi u stanje obrane.
	Storno *StornoAkta `json:"storno,omitempty"`

	// Potvrde su izričite potvrde uz akt, npr. „Vrijedi od” izvan
	// uobičajenog raspona (Odluke (8. 10. 2026.), pitanje 17).
	// UpozorenjaPrimatelja su izvori popisa primatelja koji se pri slaganju
	// nisu dali pročitati i dionice bez upisanog teritorija; dok stoje,
	// ovjera traži izričitu potvrdu (pitanje 19). Ništa od toga ne ulazi u
	// potpisani sadržaj akta, pa ih potpis i kod ovjere ne pokrivaju, a čvor
	// sa starijim programom akt i dalje provjerava istim potpisom. Rješenje
	// sukoba oznake (pitanje 4) nije na aktu, nego zaseban zapis
	// (RjesenjeOznake).
	Potvrde              []PotvrdaAkta `json:"potvrde,omitempty"`
	UpozorenjaPrimatelja []string      `json:"upozorenja_primatelja,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SlanjeAkta je jedan pokušaj slanja ovjerenog akta jednoj adresi
type SlanjeAkta struct {
	ID          string    `json:"id"`
	AktID       string    `json:"akt_id"`
	Adresa      string    `json:"adresa"`
	Naziv       string    `json:"naziv,omitempty"` // primatelj s popisa "na znanje"
	Skupina     string    `json:"skupina,omitempty"`
	PoslaoID    string    `json:"poslao_id"`
	Poslao      string    `json:"poslao"`
	Posiljatelj string    `json:"posiljatelj"` // adresa s koje je poslano
	Kad         time.Time `json:"kad"`
	Uspjelo     bool      `json:"uspjelo"`
	Greska      string    `json:"greska,omitempty"`
	Cvor        string    `json:"cvor,omitempty"`
}

// SlanjeBezPotvrde je greška slanja za koje se ne zna je li pismo otišlo: veza
// je pukla nakon što je pismo predano, a prije potvrde poslužitelja
const SlanjeBezPotvrde = "Ne zna se je li otišlo. Prije ponovnog slanja pitaj primatelja je li ga dobio."

// BezPotvrde javlja da se ne zna je li pismo otišlo
func (s SlanjeAkta) BezPotvrde() bool { return !s.Uspjelo && s.Greska == SlanjeBezPotvrde }

// RucniPotpis je ispis potpisan vlastoručno i ovjeren žigom, vraćen kao sken
type RucniPotpis struct {
	PotpisnikID string    `json:"potpisnik_id"`
	Potpisnik   string    `json:"potpisnik"`
	Sazetak     string    `json:"sazetak"` // sha256 skena
	Ucitao      string    `json:"ucitao"`
	UcitanoAt   time.Time `json:"ucitano_at"`
}

// ZamjenaSkena je jedna zamjena skena ovjerenog akta: koji je sken
// zamijenjen kojim, tko, kada i zašto, potpisano ključem čvora na kojem je
// zamijenjen. Sažetak skena je i njegov otisak u spremištu sadržaja.
type ZamjenaSkena struct {
	StariSazetak  string    `json:"stari_sazetak"`
	StariBajtova  int       `json:"stari_bajtova,omitempty"`
	NoviSazetak   string    `json:"novi_sazetak"`
	ZamijenioID   string    `json:"zamijenio_id"`
	Zamijenio     string    `json:"zamijenio"`
	ZamijenjenoAt time.Time `json:"zamijenjeno_at"`
	Razlog        string    `json:"razlog"`
	Cvor          string    `json:"cvor,omitempty"`
	KljucCvora    string    `json:"kljuc_cvora,omitempty"`
	Potpis        string    `json:"potpis,omitempty"`
}

// SazetakSkena je sažetak skena koji je sada izvornik: zadnje zamjene, a
// bez zamjene prvog skena; prazno kad akt nema sken
func (a Akt) SazetakSkena() string {
	if n := len(a.ZamjeneSkena); n > 0 {
		return a.ZamjeneSkena[n-1].NoviSazetak
	}
	if a.Rucno == nil {
		return ""
	}
	return a.Rucno.Sazetak
}

// PorukaZamjene je ono što potpis zamjene skena pokriva: akt (s kodom
// ovjere), stari i novi sken, tko, kada i zašto
func (a Akt) PorukaZamjene(z ZamjenaSkena) []byte {
	return []byte("goCOP-zamjena-skena-v1|" + a.ID + "|" + a.OvjeraKod + "|" + z.StariSazetak + "|" + z.NoviSazetak + "|" +
		z.ZamijenioID + "|" + z.Zamijenio + "|" + z.ZamijenjenoAt.UTC().Format(time.RFC3339) + "|" + z.Razlog)
}

// ImaIzvornik javlja postoji li uz akt izvornik izvan programa: PDF iz
// sken ispisa s potpisom i žigom
func (a Akt) ImaIzvornik() bool { return a.Rucno != nil }

// AktDionica je dionica na koju se akt odnosi, s opisom kakav stoji na aktu
type AktDionica struct {
	Code string `json:"code"`
	Opis string `json:"opis"` // npr. "d.o. r. Dunav, rkm 1433+060 – 1421+770 (državna granica – Zeleni otok)"
}

// AktPrimatelj je jedan primatelj na aktu; skupina drži redoslijed kao na
// dosadašnjim aktima: Direkcija i GCOP, VGI i izvođač, službe, rukovoditelji
type AktPrimatelj struct {
	Naziv   string `json:"naziv"`
	Email   string `json:"email,omitempty"`
	Skupina string `json:"skupina,omitempty"`
}

// Radnje akta
const (
	AktUspostava = "USPOSTAVA"
	AktPrekid    = "PREKID"
)

// Stanja akta
const (
	AktNacrt   = "NACRT"
	AktOvjeren = "OVJEREN"
)

// Tendencije vodostaja su iste kao u dnevnom izvješću (TendencijaPorast,
// TendencijaOpadanje, TendencijaStagnacija, TendencijaNagliPorast).

// TendencijaLabel je tendencija kako se ispisuje u rečenici akta
func TendencijaLabel(t string) string {
	switch t {
	case TendencijaPorast:
		return "s tendencijom daljnjeg porasta"
	case TendencijaOpadanje:
		return "s tendencijom daljnjeg opadanja"
	case TendencijaStagnacija:
		return "sa stagnacijom"
	case TendencijaNagliPorast:
		return "s tendencijom daljnjeg naglog porasta"
	}
	return ""
}

// StupnjeviAkta su stupnjevi koje akt proglašava, od najnižeg
var StupnjeviAkta = []DefensePhase{PhasePrep, PhaseRegular, PhaseEmergency, PhaseState}

// JeRjesenje javlja donosi li se stupanj rješenjem; pripremno stanje ide
// obaviješću, i uspostava i prekid, kako je i na dosadašnjim aktima
func (a Akt) JeRjesenje() bool { return a.Stupanj != PhasePrep }

// VrstaNaziv je vrsta akta u rečenici: Rješenje ili Obavijest
func (a Akt) VrstaNaziv() string {
	if a.JeRjesenje() {
		return "Rješenje"
	}
	return "Obavijest"
}

// Vrsta je naziv akta: RJEŠENJE ili OBAVIJEST
func (a Akt) Vrsta() string {
	if a.JeRjesenje() {
		return "RJEŠENJE"
	}
	return "OBAVIJEST"
}

// Clanak je točka Državnog plana obrane od poplava (NN 84/10) koji uređuje
// stupanj: XXII pripremno stanje, XXIII redovita obrana, XXIV izvanredna
// obrana, XXV izvanredno stanje. Dosadašnji akti za redovnu obranu zvali su
// se na XXII, a redovitu uređuje XXIII.
func (a Akt) Clanak() string { return ZadaniClanak(a.Stupanj) }

// ZadaniClanak je točka Državnog plana za stupanj
func ZadaniClanak(p DefensePhase) string {
	switch p {
	case PhaseRegular:
		return "XXIII"
	case PhaseEmergency:
		return "XXIV"
	case PhaseState:
		return "XXV"
	}
	return "XXII"
}

// prijasnjaSpranca vraća zadani tekst kakav je bio do 25. 12. 2026.: „članka”
// umjesto „točke” i bez 2. izmjene Glavnog provedbenog plana. Vrijedi za akt
// bez spremljenog teksta, jer tekst ulazi u kod ovjere (Sazetak).
func prijasnjaSpranca(tekst string) string {
	return strings.NewReplacer("odredbi točke ", "odredbi članka ", ", s 2. izmjenom iz ožujka 2025.)", ")").Replace(tekst)
}

// TekstUvoda je prvi odlomak akta: spremljen, ili iz zadane špranče. Akt bez
// spremljenog uvoda sastavljen je prije nego što se uz vodostaj pisao datum;
// njegov se tekst ne mijenja, jer je iz njega izračunat kod ovjere.
func (a Akt) TekstUvoda() string {
	if strings.TrimSpace(a.Uvod) != "" {
		return a.Uvod
	}
	return prijasnjaSpranca(ZadanaSpranca(a.Sektor).uvod(a, a.OsnovaBezDatuma()))
}

// TekstZavrsni je rečenica o postupanju na kraju akta
func (a Akt) TekstZavrsni() string {
	if strings.TrimSpace(a.Zavrsno) != "" {
		return a.Zavrsno
	}
	return prijasnjaSpranca(ZadanaSpranca(a.Sektor).ZavrsnoZa(a))
}

// Spranca je predložak teksta akata za sektor: pravna osnova, članci
// Državnog plana po stupnju i završna rečenica. Uređuje je uprava sektora
// kad se propis promijeni; pojedini nacrt se uz to smije ispraviti do ovjere.
type Spranca struct {
	Sektor string `json:"sektor"`
	// Osnova je uvod do rečenice o vodostaju; {clanak} se zamjenjuje
	// člankom Državnog plana za stupanj akta
	Osnova    string                  `json:"osnova"`
	Clanci    map[DefensePhase]string `json:"clanci"`
	Zavrsno   string                  `json:"zavrsno"`
	Poveznice string                  `json:"poveznice"`
	// Obrana od leda: pojava leda po stupnju koja stoji umjesto rečenice o
	// vodostaju (prijedlog, nacrt se smije ispraviti), završna rečenica i
	// primatelji koji akt o ledu dobivaju uz ostale (npr. lučka
	// kapetanija). Primatelja zadano nema; upisuje ih uprava sektora.
	OkidaciLeda   map[DefensePhase]string `json:"okidaci_leda,omitempty"`
	ZavrsnoLed    string                  `json:"zavrsno_led,omitempty"`
	PrimateljiLed []AktPrimatelj          `json:"primatelji_led,omitempty"`
	// Uredio i kada, za prikaz; putuje knjigom verzija
	Uredio    string    `json:"uredio,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ZadanaSpranca je špranca prema važećim propisima (provjereno 12/2026):
// Zakon o vodama NN 66/19, 84/21, 47/23, čl. 130; Državni plan obrane od
// poplava NN 84/10; Glavni provedbeni plan kako je objavljen na voda.hr
func ZadanaSpranca(sektor string) Spranca {
	return Spranca{
		Sektor: sektor,
		Osnova: "Na temelju Zakona o vodama, članak 130. (N.N. br. 66/19, 84/21 i 47/23) te odredbi točke {clanak} " +
			"Državnog plana obrane od poplava (N.N. br. 84/10) i Glavnog provedbenog plana obrane od poplava (Hrvatske vode, ožujak 2022., s 2. izmjenom iz ožujka 2025.),",
		Clanci: map[DefensePhase]string{PhasePrep: "XXII", PhaseRegular: "XXIII", PhaseEmergency: "XXIV", PhaseState: "XXV"},
		Zavrsno: "Za vrijeme provođenja mjera obrane od poplava treba postupiti prema odredbama Državnog plana obrane od poplava " +
			"(N.N. br. 84/10) i Glavnog provedbenog plana obrane od poplava (Hrvatske vode, ožujak 2022., s 2. izmjenom iz ožujka 2025.)!",
		OkidaciLeda: map[DefensePhase]string{PhasePrep: ZadaniOkidacLeda(PhasePrep), PhaseRegular: ZadaniOkidacLeda(PhaseRegular),
			PhaseEmergency: ZadaniOkidacLeda(PhaseEmergency)},
		ZavrsnoLed: "Za vrijeme provođenja mjera obrane od leda treba postupiti prema odredbama Državnog plana obrane od poplava " +
			"(N.N. br. 84/10) i Glavnog provedbenog plana obrane od poplava (Hrvatske vode, ožujak 2022., s 2. izmjenom iz ožujka 2025.)!",
		Poveznice: "Glavni provedbeni plan obrane od poplava: https://www.voda.hr/hr/node/3509\n" +
			"Državni plan obrane od poplava: https://narodne-novine.nn.hr/clanci/sluzbeni/2010_07_84_2389.html",
	}
}

// ClanakZa je točka Državnog plana za stupanj po ovoj špranči, ili zadani
func (sp Spranca) ClanakZa(p DefensePhase) string {
	if c := strings.TrimSpace(sp.Clanci[p]); c != "" {
		return c
	}
	return ZadaniClanak(p)
}

// OkidacLeda je pojava leda za stupanj po ovoj špranči, ili zadana
func (sp Spranca) OkidacLeda(p DefensePhase) string {
	if o := strings.TrimSpace(sp.OkidaciLeda[p]); o != "" {
		return o
	}
	return ZadaniOkidacLeda(p)
}

// ZavrsnoZa je završna rečenica za akt: za obranu od leda njezina, inače
// ona o poplavi
func (sp Spranca) ZavrsnoZa(a Akt) string {
	if a.Led {
		return sp.ZavrsnoLeda()
	}
	return sp.Zavrsno
}

// ZavrsnoLeda je završna rečenica akta o obrani od leda po ovoj špranči,
// ili zadana
func (sp Spranca) ZavrsnoLeda() string {
	if z := strings.TrimSpace(sp.ZavrsnoLed); z != "" {
		return z
	}
	return ZadanaSpranca(sp.Sektor).ZavrsnoLed
}

// PrimateljiLedTekst su primatelji samo uz obranu od leda za obrazac
// špranče, jedan po retku: "naziv: adresa", ili samo naziv
func (sp Spranca) PrimateljiLedTekst() string {
	var b strings.Builder
	for _, p := range sp.PrimateljiLed {
		b.WriteString(p.Naziv)
		if p.Email != "" {
			b.WriteString(": " + p.Email)
		}
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ProcitajPrimateljeLeda čita primatelje samo uz obranu od leda iz obrasca
// špranče: jedan po retku, "naziv: adresa" (adresa nije obvezna, više ih se
// odvaja s ";"). Prazni retci se preskaču; svi idu među službe.
func ProcitajPrimateljeLeda(tekst string) []AktPrimatelj {
	var out []AktPrimatelj
	for _, l := range strings.Split(tekst, "\n") {
		naziv, email := strings.TrimSpace(l), ""
		if i := strings.LastIndex(naziv, ":"); i >= 0 && strings.Contains(naziv[i+1:], "@") {
			naziv, email = strings.TrimSpace(naziv[:i]), strings.TrimSpace(naziv[i+1:])
		}
		if naziv == "" {
			continue
		}
		out = append(out, AktPrimatelj{Naziv: naziv, Email: email, Skupina: SkupinaSluzbe})
	}
	return out
}

// Uvod sastavlja prvi odlomak akta: osnova s člankom, rečenica o vodostaju
// ili prognozi (kod obrane od leda o pojavi leda), i "donosim"
func (sp Spranca) Uvod(a Akt) string { return sp.uvod(a, a.Osnova()) }

// uvod je Uvod sa zadanom rečenicom o vodostaju
func (sp Spranca) uvod(a Akt, vezano string) string {
	osnova := strings.TrimSpace(strings.ReplaceAll(sp.Osnova, "{clanak}", sp.ClanakZa(a.Stupanj)))
	osnova = strings.TrimSuffix(osnova, ",")
	if a.Led {
		vezano = a.OsnovaLeda(sp.OkidacLeda(a.Stupanj))
	}
	return osnova + ", " + vezano + ", donosim"
}

// Predmet je ono što akt uspostavlja ili prekida, u genitivu, kako stoji u
// naslovu: "pripremnog stanja obrane od poplava", "izvanrednih mjera obrane
// od poplava". Kod obrane od leda umjesto "obrane od poplava" stoji
// "obrane od leda na r. …", kao na dosadašnjim rješenjima.
func (a Akt) Predmet() string {
	p := a.predmetPoplava()
	if !a.Led {
		return p
	}
	return strings.Replace(p, "obrane od poplava", a.obranaOdLeda(), 1)
}

// obranaOdLeda je "obrane od leda na r. Drava"; bez vode samo "obrane od leda"
func (a Akt) obranaOdLeda() string {
	if v := strings.TrimSpace(a.Watercourse); v != "" {
		return "obrane od leda na " + v
	}
	return "obrane od leda"
}

// predmetPoplava je predmet akta o obrani od poplava
func (a Akt) predmetPoplava() string {
	switch a.Stupanj {
	case PhasePrep:
		return "pripremnog stanja obrane od poplava"
	case PhaseRegular:
		if a.Radnja == AktPrekid {
			return "redovnih mjera obrane od poplava"
		}
		return "redovne obrane od poplava"
	case PhaseEmergency:
		if a.Radnja == AktPrekid {
			return "izvanrednih mjera obrane od poplava"
		}
		return "izvanredne obrane od poplava"
	case PhaseState:
		return "izvanrednog stanja obrane od poplava na zaštitnim vodnim građevinama"
	}
	return a.Stupanj.Label()
}

// RadnjaLabel je "uspostavi" ili "prekidu", kako stoji u naslovu "o uspostavi …"
func (a Akt) RadnjaLabel() string {
	if a.Radnja == AktPrekid {
		return "prekidu"
	}
	return "uspostavi"
}

// Naslov je naslov akta u jednom retku, za popis i za naziv datoteke
func (a Akt) Naslov() string {
	return a.Vrsta() + " o " + a.RadnjaLabel() + " " + a.Predmet()
}

// KratkiNaslov je naslov na stranici akta: vrsta malim slovima, a kod
// pripremnog stanja i redovne obrane bez „obrane od poplava”, na primjer
// „Obavijest o uspostavi pripremnog stanja”, „Rješenje o uspostavi redovne
// obrane” i „Rješenje o prekidu redovnih mjera”. Izvanredna obrana i
// izvanredno stanje ostaju puni, kao na papiru. Akt o obrani od leda ostaje
// pun, da se iz naslova vidi da je riječ o ledu.
func (a Akt) KratkiNaslov() string {
	predmet := a.Predmet()
	switch {
	case a.Led:
	case a.Stupanj == PhasePrep, a.Stupanj == PhaseRegular && a.Radnja == AktPrekid:
		predmet = strings.TrimSuffix(predmet, " obrane od poplava")
	case a.Stupanj == PhaseRegular:
		predmet = strings.TrimSuffix(predmet, " od poplava")
	}
	return a.VrstaNaziv() + " o " + a.RadnjaLabel() + " " + predmet
}

// Oznaka je kratka oznaka akta: sektor, redni broj i godina; nacrt je bez broja
// RecenicaZamjene je napomena novog akta koji ispravlja poništen akt: ispravak
// ide novim aktom, a u njemu piše koji akt zamjenjuje (Odluke (9. 11. 2026.))
func RecenicaZamjene(p Akt) string {
	s := "Ovim aktom zamjenjuje se akt " + p.Oznaka()
	if p.OvjerenoAt != nil {
		s += " od " + p.OvjerenoAt.In(Zagreb).Format("2. 1. 2006.")
	}
	return s + ", koji je poništen i ne vrijedi."
}

func (a Akt) Oznaka() string {
	if a.Broj == 0 {
		return "nacrt"
	}
	return fmt.Sprintf("%s-%d/%d", a.Sektor, a.Broj, a.Godina)
}

// Ovjeren javlja je li akt ovjeren
func (a Akt) Ovjeren() bool { return a.Status == AktOvjeren }

// ImePotpisa je ime kako stoji ispod crte za potpis: s "u.z." kad je
// ovjerio zamjenik
func (a Akt) ImePotpisa() string {
	if a.UZamjeni {
		return "u.z. " + a.Ovjerio
	}
	return a.Ovjerio
}

// NositeljFunkcije javlja je li osoba s tim zaduženjima nositelj funkcije
// potpisnika akta: rukovoditelj sektora za izvanrednu i izvanredno stanje,
// rukovoditelj branjenog područja za pripremno i redovnu. Svi ostali koji
// smiju ovjeriti potpisuju u zamjeni.
func (a Akt) NositeljFunkcije(duties []Duty) bool {
	for _, d := range duties {
		if !d.IsActive {
			continue
		}
		if a.Stupanj == PhaseEmergency || a.Stupanj == PhaseState {
			if d.Role == RoleSectorLeader && d.SectorID != nil && *d.SectorID == a.Sektor {
				return true
			}
			continue
		}
		if d.Role == RoleAreaLeader && d.AreaID != nil && *d.AreaID == a.AreaID {
			return true
		}
	}
	return false
}

// Osnova je rečenica o vodostaju ili prognozi po kojoj se akt donosi, bez
// uvodnog "Na temelju…" i bez završnog "donosim". Kad vodostaj nije od dana s
// kojeg akt vrijedi, uz sat piše i datum, u obliku ostalih datuma na aktu.
func (a Akt) Osnova() string {
	if a.vodostajDrugogDana() {
		return a.osnova("dana " + a.VodostajKad.In(Zagreb).Format("02.01.2006. ") + satVodostaja(a.VodostajKad))
	}
	return a.OsnovaBezDatuma()
}

// OsnovaBezDatuma je Osnova kakva se pisala dok uz vodostaj nije stajao datum
func (a Akt) OsnovaBezDatuma() string {
	if a.VodostajKad.IsZero() {
		return a.osnova("")
	}
	return a.osnova(satVodostaja(a.VodostajKad))
}

// VodostajTrenutak za zaslon kaže kad je očitan vodostaj iz akta: „u 19:00”, a kad nije
// od dana s kojeg akt vrijedi, „29. 12. 2026. u 19:00”
func (a Akt) VodostajTrenutak() string {
	switch {
	case a.VodostajKad.IsZero():
		return ""
	case a.vodostajDrugogDana():
		return a.VodostajKad.In(Zagreb).Format("2. 1. 2006. ") + satVodostaja(a.VodostajKad)
	}
	return satVodostaja(a.VodostajKad)
}

// satVodostaja je „u 19:00” u našem vremenu
func satVodostaja(t time.Time) string { return "u " + t.In(Zagreb).Format("15:04") }

// vodostajDrugogDana javlja da vodostaj iz akta nije od dana s kojeg akt
// vrijedi. To je jedini datum na papiru, pa bi se sam sat čitao kao da je
// od tog dana.
func (a Akt) vodostajDrugogDana() bool {
	if a.VodostajKad.IsZero() || a.Vrijedi.IsZero() {
		return false
	}
	return a.VodostajKad.In(Zagreb).Format(time.DateOnly) != a.Vrijedi.In(Zagreb).Format(time.DateOnly)
}

// VodostajTekst je vodostaj akta s jedinicom: „412 cm” ili, s letve bez kote
// nule, kota „112,50 m n. J. m.”; prazno bez vodostaja.
func (a Akt) VodostajTekst() string {
	if a.VodostajCm == nil {
		return ""
	}
	return VodostajIliKota(*a.VodostajCm)
}

// osnova je Osnova sa zadanim vremenom očitanja, npr. „u 19:00”
func (a Akt) osnova(kad string) string {
	voda := a.Watercourse
	if voda == "" {
		voda = "vodotoka"
	}
	if a.Prognoza != "" {
		return "a vezano na prognozu vodostaja " + voda + " na mjerodavnom vodomjeru " + a.StationName + ": " + strings.TrimSpace(a.Prognoza)
	}
	if a.VodostajCm == nil {
		return "a vezano na stanje vodostaja " + voda + " na mjerodavnom vodomjeru " + a.StationName
	}
	zabiljezeno := "zabilježen vodostaj od "
	if JeKota(*a.VodostajCm) {
		zabiljezeno = "zabilježena kota vode "
	}
	s := fmt.Sprintf("a vezano na visinu vodostaja %s na mjerodavnom vodomjeru %s, na kojem je %s%s", voda, a.StationName, zabiljezeno, a.VodostajTekst())
	if kad != "" {
		s += " " + kad + " sati"
	}
	if t := TendencijaLabel(a.Tendencija); t != "" {
		s += ", " + t
	}
	return s
}

// LedDopusten javlja smije li se stupanj proglasiti zbog leda: pripremno
// stanje, redovna i izvanredna obrana (Državni plan, XXII.–XXIV.). Za
// izvanredno stanje plan nema okidača za led.
func LedDopusten(p DefensePhase) bool {
	return p == PhasePrep || p == PhaseRegular || p == PhaseEmergency
}

// ZadaniOkidacLeda je pojava leda koja po Državnom planu daje stupanj:
// ploveći led na 25 % vodne površine (XXII.), ledostaj (XXIII.), ledeni čep
// u koritu (XXIV.); prazno za izvanredno stanje
func ZadaniOkidacLeda(p DefensePhase) string {
	switch p {
	case PhasePrep:
		return "ploveći led na 25 % vodne površine"
	case PhaseRegular:
		return "ledostaj na vodotoku"
	case PhaseEmergency:
		return "ledeni čep u koritu"
	}
	return ""
}

// OsnovaLeda je rečenica o ledu umjesto rečenice o vodostaju, bez uvodnog
// "Na temelju…" i bez završnog "donosim": "a vezano na pojavu leda na
// r. Drava: ledostaj na vodotoku"
func (a Akt) OsnovaLeda(okidac string) string {
	voda := strings.TrimSpace(a.Watercourse)
	if voda == "" {
		voda = "vodotoku"
	}
	s := "a vezano na pojavu leda na " + voda
	if okidac = strings.TrimSpace(okidac); okidac != "" {
		s += ": " + okidac
	}
	return s
}

// Sifre su šifre dionica akta, poredane
func (a Akt) Sifre() []string {
	out := make([]string, 0, len(a.Dionice))
	for _, d := range a.Dionice {
		out = append(out, d.Code)
	}
	sort.Strings(out)
	return out
}

// Sazetak je kanonski tekst iz kojeg se računa kod ovjere: sve što na aktu
// piše i što se ne smije promijeniti poslije ovjere
func (a Akt) Sazetak() string {
	var b strings.Builder
	b.WriteString(a.Sektor + "|" + fmt.Sprint(a.AreaID) + "|" + a.Radnja + "|" + string(a.Stupanj) + "|" + a.StationID + "|")
	// samo uz led, da kod i potpis akata o poplavi ostanu kakvi su bili
	if a.Led {
		b.WriteString("led|")
	}
	if a.VodostajCm != nil {
		fmt.Fprintf(&b, "%d@%s|", *a.VodostajCm, a.VodostajKad.UTC().Format(time.RFC3339))
	}
	b.WriteString(a.Tendencija + "|" + a.Prognoza + "|" + a.Vrijedi.UTC().Format(time.RFC3339) + "|" + a.Napomena + "|" + a.Potpisnik + "|")
	b.WriteString(a.TekstUvoda() + "|" + a.TekstZavrsni() + "|" + a.Poveznice + "|" + a.PrekidaAktID + "|" + a.IzvanSnage + "|")
	if a.Rucno != nil {
		b.WriteString("sken:" + a.Rucno.Sazetak + "|")
	}
	for _, d := range a.Dionice {
		b.WriteString(d.Code + "=" + d.Opis + ";")
	}
	b.WriteString("|")
	for _, p := range a.Primatelji {
		b.WriteString(p.Naziv + "<" + p.Email + ">;")
	}
	return b.String()
}

// PorukaPotpisa je ono što ključ čvora potpisuje: sav sadržaj akta, tko ga
// je ovjerio i kada
func (a Akt) PorukaPotpisa() []byte {
	kad := ""
	if a.OvjerenoAt != nil {
		kad = a.OvjerenoAt.UTC().Format(time.RFC3339)
	}
	return []byte("goCOP-akt-v1|" + a.ID + "|" + a.Oznaka() + "|" + a.Sazetak() + "|" + a.OvjerioID + "|" + a.Ovjerio + "|" + kad)
}

// StornoAkta je poništenje ovjerenog akta: tko, kada i zašto, potpisano
// ključem čvora na kojem je poništen
type StornoAkta struct {
	PonistioID  string    `json:"ponistio_id"`
	Ponistio    string    `json:"ponistio"`
	PonistenoAt time.Time `json:"ponisteno_at"`
	Razlog      string    `json:"razlog"`
	Cvor        string    `json:"cvor,omitempty"`
	KljucCvora  string    `json:"kljuc_cvora,omitempty"`
	Potpis      string    `json:"potpis,omitempty"`
}

// RazlogRecenica vraća razlog poništenja završen točkom kad već nema završni znak.
func (s StornoAkta) RazlogRecenica() string { return ZavrsenaRecenica(s.Razlog) }

// Storniran javlja je li ovjeren akt poništen
func (a Akt) Storniran() bool { return a.Storno != nil }

// PorukaStorna je ono što potpis poništenja pokriva: akt (s kodom ovjere),
// tko, kada i zašto ga je poništio
func (a Akt) PorukaStorna() []byte {
	if a.Storno == nil {
		return nil
	}
	return []byte("goCOP-storno-v1|" + a.ID + "|" + a.OvjeraKod + "|" + a.Storno.PonistioID + "|" + a.Storno.Ponistio + "|" +
		a.Storno.PonistenoAt.UTC().Format(time.RFC3339) + "|" + a.Storno.Razlog)
}

// OtisakKljuca je kratki otisak javnog ključa čvora za ispis
func (a Akt) OtisakKljuca() string {
	if a.KljucCvora == "" {
		return ""
	}
	h := sha256.Sum256([]byte(a.KljucCvora))
	x := strings.ToUpper(hex.EncodeToString(h[:6]))
	return x[:4] + " " + x[4:8] + " " + x[8:]
}

// OtisakNacrta je sažetak sadržaja nacrta koji osoba vidi na stranici akta
// (tekst, vodostaj, dionice, „Vrijedi od”, napomena, potpisnik). Ne uključuje
// vremena spremanja ni popis primatelja (koji ima svoju provjeru), pa isti
// nacrt pristigao razmjenom s drugim vremenom daje isti otisak.
func (a Akt) OtisakNacrta() string {
	var b strings.Builder
	b.WriteString(a.Sektor + "|" + fmt.Sprint(a.AreaID) + "|" + a.Radnja + "|" + string(a.Stupanj) + "|" + a.StationID + "|" + a.StationName + "|" + a.Watercourse + "|")
	if a.Led {
		b.WriteString("led|")
	}
	if a.VodostajCm != nil {
		fmt.Fprintf(&b, "%d@%s|", *a.VodostajCm, a.VodostajKad.UTC().Format(time.RFC3339))
	}
	b.WriteString(a.Tendencija + "|" + a.Prognoza + "|" + a.VodostajNapomena + "|" + a.Vrijedi.UTC().Format(time.RFC3339) + "|" + a.Napomena + "|" + a.Potpisnik + "|")
	b.WriteString(a.TekstUvoda() + "|" + a.TekstZavrsni() + "|" + a.Poveznice + "|" + a.PrekidaAktID + "|" + a.IzvanSnage + "|")
	for _, d := range a.Dionice {
		b.WriteString(d.Code + "=" + d.Opis + ";")
	}
	h := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(h[:8])
}

// KodOvjere je kratki sažetak sadržaja i ovjere, za ispis na aktu i provjeru
// da ispisani akt odgovara ovjerenome
func (a Akt) KodOvjere(ovjerioID string, kad time.Time) string {
	h := sha256.Sum256([]byte(a.Sazetak() + "|" + ovjerioID + "|" + kad.UTC().Format(time.RFC3339)))
	return strings.ToUpper(hex.EncodeToString(h[:5]))
}

// Primatelj je stalni primatelj akata u registru: kome se šalje za sektor
// ili za pojedino branjeno područje, i od kojeg stupnja. Županije, općine i
// rukovoditelji dionica ne stoje ovdje nego dolaze iz registara.
type Primatelj struct {
	ID         string       `json:"id"`
	Sektor     string       `json:"sektor"`
	AreaID     int          `json:"area_id"` // 0 = cijeli sektor
	Naziv      string       `json:"naziv"`
	Email      string       `json:"email,omitempty"`
	Skupina    string       `json:"skupina,omitempty"`    // za redoslijed na aktu: SkupinaPrimatelja*
	OdStupnja  DefensePhase `json:"od_stupnja,omitempty"` // prazno = uvijek
	Redoslijed int          `json:"redoslijed"`
	Aktivan    bool         `json:"aktivan"`
	UpdatedAt  time.Time    `json:"updated_at"`
	Archived   bool         `json:"archived,omitempty"`
}

// Podstavka javlja je li primatelj podstavka prethodnoga, kao "– Ured
// generalnog direktora" ispod "Hrvatske vode, Direkcija Zagreb": na aktu je
// uvučen i bez rednog broja
func (p AktPrimatelj) Podstavka() bool {
	return strings.HasPrefix(p.Naziv, "–") || strings.HasPrefix(p.Naziv, "-")
}

// NazivBezCrtice je naziv podstavke bez crtice na početku
func (p AktPrimatelj) NazivBezCrtice() string {
	return strings.TrimSpace(strings.TrimLeft(p.Naziv, "–- "))
}

// RedniBrojevi daje redni broj svakom primatelju koji nije podstavka; 0 za podstavke
func RedniBrojevi(ps []AktPrimatelj) []int {
	out := make([]int, len(ps))
	n := 0
	for i, p := range ps {
		if !p.Podstavka() {
			n++
			out[i] = n
		}
	}
	return out
}

// Retci su poveznice na dnu akta, rastavljene na naziv i adresu
func (a Akt) Retci() [][2]string {
	var out [][2]string
	for _, l := range strings.Split(a.Poveznice, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if i := strings.Index(l, ": "); i > 0 {
			out = append(out, [2]string{l[:i+1], strings.TrimSpace(l[i+2:])})
		} else {
			out = append(out, [2]string{l, ""})
		}
	}
	return out
}

// Skupine primatelja, redom kako stoje na aktu
const (
	SkupinaUprava     = "UPRAVA"     // Direkcija, GCOP
	SkupinaIspostava  = "ISPOSTAVA"  // VGI, ugovorna pravna osoba
	SkupinaSluzbe     = "SLUZBE"     // civilna zaštita, 112, policija, lučke kapetanije
	SkupinaSamouprava = "SAMOUPRAVA" // županije, gradovi i općine
	SkupinaOsobe      = "OSOBE"      // rukovoditelji dionica i zamjenici
	SkupinaPismohrana = "PISMOHRANA"
)

// SkupinePrimatelja su skupine redom kojim stoje na aktu
var SkupinePrimatelja = []string{SkupinaUprava, SkupinaIspostava, SkupinaSluzbe, SkupinaSamouprava, SkupinaOsobe, SkupinaPismohrana}

// SkupinaLabel je naziv skupine za prikaz
func SkupinaLabel(s string) string {
	switch s {
	case SkupinaUprava:
		return "uprava organizacije"
	case SkupinaIspostava:
		return "ispostava i izvođač"
	case SkupinaSluzbe:
		return "službe"
	case SkupinaSamouprava:
		return "županije, gradovi i općine"
	case SkupinaOsobe:
		return "rukovoditelji dionica"
	case SkupinaPismohrana:
		return "pismohrana"
	}
	return s
}

// Vrijedi javlja ide li primatelj na akt tog stupnja i područja
func (p Primatelj) Vrijedi(areaID int, stupanj DefensePhase) bool {
	if !p.Aktivan || p.Archived {
		return false
	}
	if p.AreaID != 0 && p.AreaID != areaID {
		return false
	}
	if p.OdStupnja != "" && stupanj.Severity() < p.OdStupnja.Severity() {
		return false
	}
	return true
}
