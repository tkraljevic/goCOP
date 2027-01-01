package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// VodocuvarskiList je jedan dnevni list vodočuvarskog dnevnika, po uzoru
// na papirnatu knjigu: datum, radno vrijeme, vremenske prilike, naredbe
// rukovoditelja, opis rada, posebna zapažanja (uz vodostaje očitane taj
// dan), potpis vodočuvara i potvrda rukovoditelja VGI-ja. Knjiga je po
// vodočuvaru; listovi nose redni broj po godini, kao stranice u knjizi.
type VodocuvarskiList struct {
	// Necitljivo su dijelovi zapisa koji se nisu dali pročitati; takav se ne sprema
	Necitljivo Necitljivo `json:"-"`

	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Ime       string    `json:"ime"` // vodočuvar, kako se zvao kad je list nastao
	Sektor    string    `json:"sektor"`
	AreaID    int       `json:"area_id"`
	Datum     time.Time `json:"datum"` // dan lista, u hrvatskom vremenu
	Broj      int       `json:"broj"`  // redni broj lista u godini, po vodočuvaru
	Od        string    `json:"od"`    // početak rada, "08:00"
	Do        string    `json:"do"`    // svršetak rada, "16:00"
	Prilike   string    `json:"prilike"`
	Naredbe   string    `json:"naredbe"`
	Opis      string    `json:"opis"`
	Zapazanja string    `json:"zapazanja"`
	Ocitanja  string    `json:"ocitanja"` // vodostaji koje je vodočuvar taj dan očitao, upisani pri predaji
	// Zadaci su zadaci rukovoditelja koji su taj dan stajali na listu, sa
	// stanjem kako ih je vodočuvar označio; neobavljeni prelaze na sljedeći list
	Zadaci []ZadatakNaListu `json:"zadaci,omitempty"`
	// Upisi su bilješke rukovoditelja, ovlaštenika i dežurnog operatera
	// upisane izravno u dnevnik, neovisno o zadacima: naredba, napomena,
	// nalaz obilaska; bilješka dežurnog operatera nije naredba
	// (UpisRukovoditelja.Biljeska)
	Upisi []UpisRukovoditelja `json:"upisi,omitempty"`
	// Prijave su prijave i obavijesti s terena koje je vodočuvar objavio taj
	// dan; upis na listu je dokaz, dokument stoji uz prijavu
	Prijave []PrijavaNaListu `json:"prijave,omitempty"`

	// Prilozi su fotografije uz zadatke i upise; bajtovi žive u spremištu
	// sadržaja po otisku, list nosi samo opis
	Prilozi []PrilogLista `json:"prilozi,omitempty"`

	// Parafe su potpisi ostalih rukovoditelja vezanih uz područje (ovlaštenik za
	// praćenje ugovora, zamjenici, rukovoditelji dionica, uprava sektora)
	Parafe []Parafa `json:"parafe,omitempty"`

	// Rekonstrukcija javlja da list nije vođen u goCOP-u nego je prenesen iz
	// ranije evidencije: nosi samo ono što je ta evidencija imala, nema
	// potpisa vodočuvara ni ovjere i ne ulazi u tekuću numeraciju knjige
	Rekonstrukcija bool   `json:"rekonstrukcija,omitempty"`
	Izvor          string `json:"izvor,omitempty"` // oznaka zapisa u ranijoj evidenciji

	// NapisanoAt je trenutak kad je vodočuvar zadnji put spremio ono što sam
	// upisuje (obrazac lista): radno vrijeme, prilike, opis, zapažanja i
	// stanje zadataka. Upis rukovoditelja, akta ili prijave ga prenosi kakav
	// jest, pa nacrt koji je nastao bez vodočuvarova upisa (npr. „Upiši” na
	// čvoru koji njegov list još nema) ne prepisuje njegov tekst pri razmjeni.
	NapisanoAt *time.Time `json:"napisano_at,omitempty"`
	// ZatekaoNapisano je NapisanoAt koji je vodočuvar zatekao kad je otvorio
	// obrazac, a nula kad na listu još nije pisao. Kad na listu poslije toga
	// nastane drukčiji tekst, spremanje ga ne prepiše. Nil se ne provjerava.
	ZatekaoNapisano *time.Time `json:"-"`
	// ProcitanoNapisano je NapisanoAt koji je list imao kad je pročitan iz
	// baze (nula kad ga nije bilo). Po njemu spremanje objave prijave,
	// bilješke ili akta vidi da se vodočuvarov tekst promijenio od čitanja i
	// kad sat računala koje ga je upisalo kasni.
	ProcitanoNapisano *time.Time `json:"-"`
	PredanoAt         *time.Time `json:"predano_at,omitempty"` // potpis vodočuvara
	PotvrdioID        string     `json:"potvrdio_id,omitempty"`
	Potvrdio          string     `json:"potvrdio,omitempty"`
	PotvrdenoAt       *time.Time `json:"potvrdeno_at,omitempty"` // potpis rukovoditelja VGI
	Cvor              string     `json:"cvor,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// IDListaVodocuvara je unutarnja oznaka novog dnevnog lista, izvedena iz
// osobe i dana (UUID v5): svaki čvor koji prvi put spremi list iste osobe
// za isti dan daje mu istu oznaku, pa razmjena vidi jedan list u dvije
// verzije, a ne dva lista (Odluke (8. 10. 2026.), pitanje 7). Oznaka se ne
// smije mijenjati, jer je moraju jednako izvesti svi čvorovi.
func IDListaVodocuvara(userID string, dan time.Time) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("gocop:vodocuvarski_list:"+userID+"|"+dan.In(Zagreb).Format("2006-01-02"))).String()
}

// IDDvostrukogLista je oznaka drugog predanog lista iste oznake: kad je
// isti list predan na dva čvora bez veze, oba potpisa ostaju (Odluke
// (8. 10. 2026.), pitanje 7). List prvog potpisa zadržava oznaku lista, a
// list svakog kasnijeg stoji pod oznakom izvedenom iz oznake lista i
// trenutka potpisa (UUID v5), jednakom na svim čvorovima. Oznaka se ne
// smije mijenjati.
func IDDvostrukogLista(listID string, predano time.Time) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("gocop:vodocuvarski_list:dvostruki:"+listID+"|"+predano.UTC().Format(time.RFC3339Nano))).String()
}

// PrilogLista je fotografija ili datoteka priložena listu, uz zadatak ili
// upis. Sadrzaj je otisak u spremištu sadržaja, po kojem se bajtovi čitaju
// i dohvaćaju s drugog čvora.
type PrilogLista struct {
	ID        string `json:"id"`
	Naziv     string `json:"naziv,omitempty"`
	Vrsta     string `json:"vrsta"`
	Bajtova   int    `json:"bajtova"`
	Sirina    int    `json:"sirina,omitempty"`
	Visina    int    `json:"visina,omitempty"`
	Sadrzaj   string `json:"sadrzaj"`
	ZadatakID string `json:"zadatak_id,omitempty"`
	// što je fotoaparat zapisao uz sliku, i otisak izvorne datoteke
	Snimljeno      *time.Time `json:"snimljeno,omitempty"`
	Lat            float64    `json:"lat,omitempty"`
	Lon            float64    `json:"lon,omitempty"`
	Uredjaj        string     `json:"uredjaj,omitempty"`
	IzvornoBajtova int        `json:"izvorno_bajtova,omitempty"`
	Otisak         string     `json:"otisak,omitempty"`
}

// Podaci su redak o tome što je fotoaparat zapisao uz prilog
func (p PrilogLista) Podaci() string {
	return PodaciFotoaparata(p.Snimljeno, p.Lat, p.Lon, p.Uredjaj)
}

// Izvornik opisuje zaprimljenu datoteku i njezin otisak
func (p PrilogLista) Izvornik() string {
	return IzvornikFotografije(p.Naziv, p.Otisak, p.IzvornoBajtova)
}

// PriloziZadatka vraća priloge koji stoje uz zadani zadatak
func (l VodocuvarskiList) PriloziZadatka(zadatakID string) []PrilogLista {
	var out []PrilogLista
	for _, p := range l.Prilozi {
		if p.ZadatakID == zadatakID {
			out = append(out, p)
		}
	}
	return out
}

// Predan javlja je li vodočuvar list potpisao (predao)
func (l VodocuvarskiList) Predan() bool { return l.PredanoAt != nil }

// Potvrden javlja je li rukovoditelj list potvrdio
func (l VodocuvarskiList) Potvrden() bool { return l.PotvrdenoAt != nil }

// Sati računa trajanje rada iz početka i svršetka, na pola sata
func (l VodocuvarskiList) Sati() float64 {
	od, err1 := time.Parse("15:04", strings.TrimSpace(l.Od))
	do, err2 := time.Parse("15:04", strings.TrimSpace(l.Do))
	if err1 != nil || err2 != nil {
		return 0
	}
	h := do.Sub(od).Hours()
	if h < 0 {
		h += 24
	}
	return math.Round(h*2) / 2
}

// SatiTekst je "8,0" kako se piše na listu
func (l VodocuvarskiList) SatiTekst() string {
	return strings.ReplaceAll(fmt.Sprintf("%.1f", l.Sati()), ".", ",")
}

// SatiKratko su sati za zaslon, bez suvišne decimale: "8" ili "7,5". Papir i
// dalje piše SatiTekst.
func (l VodocuvarskiList) SatiKratko() string {
	return strings.ReplaceAll(strconv.FormatFloat(l.Sati(), 'f', -1, 64), ".", ",")
}

// DatumKratko je dan lista za zaslon, bez godine: "26. 10."
func (l VodocuvarskiList) DatumKratko() string {
	return l.Datum.In(Zagreb).Format("2. 1.")
}

// DanUTjednu je hrvatski naziv dana, kao na papiru
func (l VodocuvarskiList) DanUTjednu() string {
	return []string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"}[l.Datum.In(Zagreb).Weekday()]
}

// MjesecGenitiv je "svibnja", kao u "11. svibnja"
func (l VodocuvarskiList) MjesecGenitiv() string {
	return []string{"", "siječnja", "veljače", "ožujka", "travnja", "svibnja", "lipnja", "srpnja", "kolovoza", "rujna", "listopada", "studenoga", "prosinca"}[l.Datum.In(Zagreb).Month()]
}

// Stanje je riječ koju korisnik vidi uz list: u pisanju, čeka ovjeru, ovjeren ili
// ovjereno prijenosom. Samo se prikazuje: ne sprema se u bazu i nije u PDF-u lista.
func (l VodocuvarskiList) Stanje() string {
	switch {
	case l.Rekonstrukcija:
		return "ovjereno prijenosom"
	case l.Potvrden():
		return "ovjeren"
	case l.Predan():
		return "čeka ovjeru"
	}
	return "u pisanju"
}

// NacrtBezBroja javlja da je list spremljen, a još nema redni broj: nacrt
// za dan koji tada nije počeo. Broj dobiva prvim spremanjem ili predajom
// kad njegov dan počne; prenesen list nema broja i nije nacrt.
func (l VodocuvarskiList) NacrtBezBroja() bool {
	return l.ID != "" && l.Broj == 0 && !l.Rekonstrukcija
}

// ImaBezOdgovora javlja stoji li na listu zadatak bez upisanog odgovora
func (l VodocuvarskiList) ImaBezOdgovora() bool {
	return slices.ContainsFunc(l.Zadaci, func(z ZadatakNaListu) bool { return z.Status == ZadatakBezOdgovora })
}

// prilikeIzArhive stoji na kraju vremenskih prilika koje je uvoz naknadno uzeo
// iz arhive vremena
const prilikeIzArhive = " · Open-Meteo, naknadno"

// PrilikeBezIzvora su vremenske prilike za stranicu; odakle su, kaže PrilikeNaknadno
func (l VodocuvarskiList) PrilikeBezIzvora() string {
	return strings.TrimSuffix(l.Prilike, prilikeIzArhive)
}

// PrilikeNaknadno javlja da vremenske prilike nitko nije upisao na dan lista,
// nego su naknadno uzete iz arhive vremena
func (l VodocuvarskiList) PrilikeNaknadno() bool {
	return strings.HasSuffix(l.Prilike, prilikeIzArhive)
}

// Zakljucen javlja da vodočuvar list više ne piše: predan je, ili je prenesen iz
// ranije evidencije. Prenesen list nitko neće potpisati ni ovjeriti — nije
// nastao u programu — pa ga sustav zatvara takvog kakav je došao i ne drži
// ga u poslu koji nekoga čeka.
func (l VodocuvarskiList) Zakljucen() bool { return l.Predan() || l.Rekonstrukcija }

// Parafa je potpis jednog rukovoditelja na listu
type Parafa struct {
	UserID   string    `json:"user_id"`
	Ime      string    `json:"ime"`
	Funkcija string    `json:"funkcija,omitempty"`
	Kad      time.Time `json:"kad"`
}

// Parafirao javlja je li osoba već parafirala list
func (l VodocuvarskiList) Parafirao(userID string) bool {
	for _, p := range l.Parafe {
		if p.UserID == userID {
			return true
		}
	}
	return false
}

// Zadatak je zadatak koji rukovoditelj zada vodočuvaru; stoji na dnevnom
// listu pod naredbama dok ga vodočuvar ne obavi ili ne odbaci s razlogom
type Zadatak struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"` // vodočuvar
	Sektor      string     `json:"sektor"`
	AreaID      int        `json:"area_id"`
	Tekst       string     `json:"tekst"`
	ZadaoID     string     `json:"zadao_id"`
	Zadao       string     `json:"zadao"`
	ZadanoAt    time.Time  `json:"zadano_at"`
	Za          time.Time  `json:"za,omitempty"`        // dan za koji je zadatak planiran; nula = od dana zadavanja
	Status      string     `json:"status"`              // ZadatakOtvoren, ZadatakObavljen, ZadatakOdbacen
	Obavljeno   string     `json:"obavljeno,omitempty"` // što je napravljeno, ili zašto nije
	ObavljenoAt *time.Time `json:"obavljeno_at,omitempty"`
	ListID      string     `json:"list_id,omitempty"` // list na kojem je zaključen
	Izvor       string     `json:"izvor,omitempty"`   // oznaka zapisa u ranijoj evidenciji
	// Obilazak: kad je zadatak obilazak terena, ovo je što je od njega ostalo
	Od         string  `json:"od,omitempty"` // početak, "07:00"
	Do         string  `json:"do,omitempty"`
	Udaljenost float64 `json:"udaljenost,omitempty"` // prijeđeni kilometri
	// Obuhvat je ono što je u ranijoj evidenciji rukom ucrtano na karti uz
	// obilazak: najčešće crta povučena po dionici, ponegdje samo točka ili
	// poligon. Nije GPS trag i ne poklapa se s upisanim kilometrima.
	Obuhvat   string    `json:"obuhvat,omitempty"`
	Cvor      string    `json:"cvor,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Stanja zadatka
const (
	ZadatakOtvoren  = "OTVOREN"
	ZadatakObavljen = "OBAVLJEN"
	ZadatakOdbacen  = "ODBACEN" // nije obavljen i ne prenosi se dalje, uz razlog
	// ZadatakBezOdgovora je zadatak iz ranije evidencije kojemu odgovor nije
	// upisan. Nije isto što i neobavljen: ne zna se je li obavljen, zna se
	// samo da upisa nema.
	ZadatakBezOdgovora = "BEZ_ODGOVORA"
)

// RazlogBezOdgovora kaže zašto zadatak iz ranije evidencije nema odgovora; bez
// njega bi prazan zadatak izgledao kao neobavljen posao. Na stranici lista stoji
// jednom, a ne uz svaki zadatak.
const RazlogBezOdgovora = "Upisi o izvršenju vodili su se u ranijoj evidenciji, ali ta aplikacija nije bila službena, pa ih dio vodočuvara nije upisivao. Iz izostanka upisa ne slijedi da posao nije obavljen."

// ObjasnjenjeBezOdgovora uvoz upisuje u zadatak bez odgovora, a PDF lista ga
// ispisuje uz zadatak. Tekst se ne mijenja jer se po njemu u spremljenim
// zadacima razlikuje od pravog odgovora (Odgovor).
const ObjasnjenjeBezOdgovora = "Odgovor nije upisan. " + RazlogBezOdgovora

// starijeObjasnjenjeBezOdgovora je isto objašnjenje iz prvog uvoza obilazaka
const starijeObjasnjenjeBezOdgovora = "Odgovor ne postoji: zadatak je zadan u ranijoj aplikaciji koja nije bila službena, pa se upisi o izvršenju nisu vodili."

// odgovorZaPrikaz je ono što je vodočuvar upisao, bez objašnjenja koje je uvoz
// upisao zadatku bez odgovora
func odgovorZaPrikaz(status, obavljeno string) string {
	if status == ZadatakBezOdgovora && (obavljeno == ObjasnjenjeBezOdgovora || obavljeno == starijeObjasnjenjeBezOdgovora) {
		return ""
	}
	return obavljeno
}

// Odgovor je tekst koji stoji uz zadatak na stranici
func (z Zadatak) Odgovor() string { return odgovorZaPrikaz(z.Status, z.Obavljeno) }

// Otvoren javlja je li zadatak još na listu
func (z Zadatak) Otvoren() bool { return z.Status == "" || z.Status == ZadatakOtvoren }

// StanjeRijecju piše stanje zadatka istim riječima kao na stranici lista
func (z Zadatak) StanjeRijecju() string {
	switch {
	case z.Otvoren():
		return "otvoren"
	case z.Status == ZadatakObavljen:
		return "obavljen"
	case z.Status == ZadatakBezOdgovora:
		return "bez upisanog odgovora"
	}
	return "nije obavljen"
}

// ZadatakNaListu je stanje zadatka kako je stajalo na jednom listu
type ZadatakNaListu struct {
	ID        string    `json:"id"`
	Tekst     string    `json:"tekst"`
	Zadao     string    `json:"zadao"`
	ZadanoAt  time.Time `json:"zadano_at"`
	Status    string    `json:"status"`
	Obavljeno string    `json:"obavljeno,omitempty"`
	// Od, Do i Udaljenost stoje uz obilazak; ImaObuhvat javlja da je uz
	// zadatak na karti ucrtano gdje se išlo
	Od         string  `json:"od,omitempty"`
	Do         string  `json:"do,omitempty"`
	Udaljenost float64 `json:"udaljenost,omitempty"`
	ImaObuhvat bool    `json:"ima_obuhvat,omitempty"`
}

// NapomenaPrenesenogLista stoji na listu koji nije vođen u goCOP-u nego je
// prenesen iz ranije evidencije
const NapomenaPrenesenogLista = "Preneseno iz ranije evidencije (VGI Baranja, app.bp16.xyz). List nije vođen u goCOP-u: sadrži zadatke obilaska i ono što je stara evidencija uz njih imala, bez radnog vremena, vodostaja, potpisa vodočuvara i ovjere rukovoditelja."

// UzObilazak sažima vrijeme i kilometre obilaska u jedan navod za list
func (z ZadatakNaListu) UzObilazak() string {
	var d []string
	if z.Od != "" || z.Do != "" {
		d = append(d, strings.TrimSpace(z.Od+"–"+z.Do))
	}
	if z.Udaljenost > 0 {
		d = append(d, fmt.Sprintf("%g km", z.Udaljenost))
	}
	if z.ImaObuhvat {
		d = append(d, "obuhvat ucrtan na karti")
	}
	return strings.Join(d, ", ")
}

// Odgovor je tekst koji stoji uz zadatak na stranici lista
func (z ZadatakNaListu) Odgovor() string { return odgovorZaPrikaz(z.Status, z.Obavljeno) }

// Oznaka kako se zadatak piše na listu: obavljen, nije, prenosi se
func (z ZadatakNaListu) Oznaka() string {
	switch z.Status {
	case ZadatakObavljen:
		return "obavljeno"
	case ZadatakOdbacen:
		return "nije obavljeno"
	case ZadatakBezOdgovora:
		return "bez upisanog odgovora"
	}
	return "nije obavljeno, prenosi se na sljedeći list"
}

// Stavke dijeli tekst na retke i briše vodeće crtice i brojeve, da se
// upisi mogu ispisati numerirano
func Stavke(tekst string) []string {
	var out []string
	for _, red := range strings.Split(tekst, "\n") {
		red = strings.TrimSpace(red)
		red = strings.TrimLeft(red, "-–•* ")
		if i := strings.Index(red, ". "); i > 0 && i <= 3 && strings.Trim(red[:i], "0123456789") == "" {
			red = strings.TrimSpace(red[i+2:])
		}
		if red != "" {
			out = append(out, red)
		}
	}
	return out
}

// OpisStavke, ZapazanjaStavke i NaredbeStavke su upisi kao numerirane stavke
func (l VodocuvarskiList) OpisStavke() []string      { return Stavke(l.Opis) }
func (l VodocuvarskiList) ZapazanjaStavke() []string { return Stavke(l.Zapazanja) }
func (l VodocuvarskiList) NaredbeStavke() []string   { return Stavke(l.Naredbe) }

// Dan je dan od kojeg zadatak stoji na listu: planirani, inače dan zadavanja
func (z Zadatak) Dan() time.Time {
	if !z.Za.IsZero() {
		return z.Za
	}
	d := z.ZadanoAt.In(Zagreb)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, Zagreb)
}

// NajdaljePlaniranje je koliko dana unaprijed se zadatak smije zadati
const NajdaljePlaniranje = 30

// UpisRukovoditelja je bilješka koju je u list upisao rukovoditelj ili ovlaštenik
type UpisRukovoditelja struct {
	UserID   string    `json:"user_id"`
	Ime      string    `json:"ime"`
	Funkcija string    `json:"funkcija,omitempty"`
	Kad      time.Time `json:"kad"`
	Tekst    string    `json:"tekst"`
	// Biljeska: upisao ju je netko tko list nije smio parafirati ni ovjeriti
	// (dežurni operater, koji ni zadatke ne zadaje), pa nije naredba
	// rukovoditelja i ne stoji pod naredbama nego pod posebnim zapažanjima
	// (Odluke (8. 10. 2026.), pitanje 1). Čvor sa starijom inačicom polje
	// ne zna: takav upis pokazuje pod naredbama, a kad sam izmijeni list,
	// polje se gubi.
	Biljeska bool `json:"biljeska,omitempty"`
	// Oznaka je stalna oznaka upisa iz obrasca (ZapisIzObrasca), pa isto
	// poslano dvaput (ni na dva čvora) ne dodaje istu bilješku dvaput
	Oznaka string `json:"oznaka,omitempty"`
}

// UpisiNaredbe su upisi u list koji stoje pod naredbama rukovoditelja
func (l VodocuvarskiList) UpisiNaredbe() []UpisRukovoditelja { return l.upisiVrste(false) }

// UpisiBiljeske su upisi u list koji nisu naredbe (UpisRukovoditelja.Biljeska)
// i stoje pod posebnim zapažanjima
func (l VodocuvarskiList) UpisiBiljeske() []UpisRukovoditelja { return l.upisiVrste(true) }

// upisiVrste su upisi u list koji jesu ili nisu bilješke, redom upisa
func (l VodocuvarskiList) upisiVrste(biljeske bool) []UpisRukovoditelja {
	var out []UpisRukovoditelja
	for _, u := range l.Upisi {
		if u.Biljeska == biljeske {
			out = append(out, u)
		}
	}
	return out
}

// sazetakLista je sadržaj lista koji potpisi pokrivaju: tekst i zadaci
func (l VodocuvarskiList) sazetakLista() string {
	var b strings.Builder
	b.WriteString(l.ID + "|" + l.UserID + "|" + l.Datum.UTC().Format("2006-01-02") + "|" + fmt.Sprint(l.Broj) + "|" + l.Od + "|" + l.Do + "|" + l.Prilike + "|" + l.Naredbe + "|" + l.Opis + "|" + l.Zapazanja + "|" + l.Ocitanja)
	for _, z := range l.Zadaci {
		b.WriteString("|z:" + z.ID + ":" + z.Status + ":" + z.Obavljeno)
	}
	for _, u := range l.Upisi {
		b.WriteString("|u:" + u.UserID + ":" + u.Tekst)
	}
	for _, p := range l.Prijave {
		b.WriteString("|p:" + p.ID)
	}
	return b.String()
}

func kodLista(sazetak, tko string, kad *time.Time) string {
	if kad == nil {
		return ""
	}
	h := sha256.Sum256([]byte(sazetak + "|" + tko + "|" + kad.UTC().Format(time.RFC3339)))
	return strings.ToUpper(hex.EncodeToString(h[:5]))
}

// KodPredaje je kratki sažetak sadržaja i potpisa vodočuvara, za ispis na listu
func (l VodocuvarskiList) KodPredaje() string {
	return kodLista(l.sazetakLista(), l.UserID, l.PredanoAt)
}

// KodOvjere je kratki sažetak sadržaja i ovjere rukovoditelja, za ispis na listu
func (l VodocuvarskiList) KodOvjere() string {
	return kodLista(l.sazetakLista(), l.PotvrdioID, l.PotvrdenoAt)
}

// OtisciLista su skenirani potpisi za ispis lista: po korisniku, jer u knjizi
// potpisuju vodočuvar i više rukovoditelja
type OtisciLista map[string]*PotpisSlika
