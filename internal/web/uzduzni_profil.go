package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Uzdužni profil: kako se voda mijenja uzduž toka, od uzvodne letve prema ušću.
//
// Crta se odstupanje od uobičajene vode svake letve, u centimetrima, a ne
// apsolutna kota. U kotama se val ne vidi: Drava pada 49 metara od Donje
// Dubrave do Osijeka, a najveća promjena u dva dana nosi tridesetak
// centimetara. Uobičajena voda je medijan dnevnih vodostaja zadnjih deset
// godina; ona je nula crteža.
//
// Na tu nulu legne jutarnja crta: stanje u 7 sati, koje stoji cijeli dan. Val
// koji je jutros u Budimpešti na njoj je brijeg iznad Budimpešte, a crte
// prognoze pokazuju kako se taj brijeg pomiče prema Batini i kako se usput
// razvlači. Jutro stoji zato da se u svako doba dana vidi koliko je koja
// letva od jutra porasla ili pala.
//
// Svaki termin (sada, +12 h, šest dana u 7 h) ima svoju crtu, ali se vidi
// samo odabrani: čipovi iznad crteža biraju koji (terminiProfila). Tako se
// crte ne slažu jedna preko druge, a val se prati klikom od dana do dana.

// LetvaProfila je jedna letva na uzdužnom profilu.
type LetvaProfila struct {
	Letva, Naziv  string
	Rkm           float64
	KotaNule      float64 // m, Trst: zajednički sustav svih zemalja, za pad vodnog lica
	SadaCm        float64 // zadnje izmjereno
	ImaSada       bool
	JutroCm       float64 // jutarnje stanje, u 7 h (dok ga nema, od 4 h)
	ImaJutro      bool
	UobicajenoCm  float64 // nula crteža: medijan vode zadnjih 30 dana
	DugiMedijanCm float64 // uobičajena voda: medijan dnevnih vodostaja zadnjih deset godina (0 = nema)
	SrednjakCm    float64 // srednji vodostaj (SV) istih deset godina (0 = nema)
	ImaUobicajeno bool
	Cm            map[int]float64    // doseg u satima → vodostaj; 0 je zadnje mjerenje, ostalo prognoza
	Granice       map[int][2]float64 // doseg → donja i gornja granica
	Pragovi       map[string]float64 // prep | regular | emerg → cm
	Razina        string             // faza obrane danas: prep | regular | emerg | crit
	Usce          bool               // nije letva nego kraj pritoke s vrijednostima letve glavnog toka: u krivulji jest, natpisa nema
	Akumulacija   bool               // razina akumulacije uz branu: kota nad morem, samo točka, u krivulju vala ne ulazi

	// Niz je vodostaj po satu prema izdanju: mjerenja zadnja dva dana i
	// prognoza. Ne crta se, ali ulazi u mjerilo, pa crtež ne skače kad se
	// odabere drugi termin.
	Niz map[int]float64

	// SadaIzmjereno i SadaIzracunato su natpisi uz „sada” letve koja u satu
	// izdanja nije izmjerena (izmjerenoKad, izracunatoZa).
	SadaIzmjereno, SadaIzracunato string
	// SadaBezMjerenja je razlog kad u „sada” nije mjerenje, nego broj od
	// kojeg prognoza polazi (PregledLetve.BezMjerenja); tada nema ni Razina.
	SadaBezMjerenja string
	// isto kao brojevi, za alat profila: nula i nil kad je letva izmjerena u
	// satu izdanja; sadaIzKvara je razlog kad broj nije račun nego očitanje
	// uređaja od kojeg prognoza polazi (PregledLetve.PolaziOdKvara)
	sadaKad     time.Time
	sadaRacun   *float64
	sadaIzKvara string
}

// ProfilCrta je jedna crta uzduž toka.
type ProfilCrta struct {
	Naziv string // samo prag obrane: „pripremno stanje”
	Class string // samo prag obrane: boja faze
	Doseg int    // samo termin: sati od izdanja, 0 je zadnje mjerenje
	Put   string
	Pojas string // granice prognoze, kao zatvorena ploha
}

// TockaUzduznog je jedna letva na crtežu, s natpisom.
type TockaUzduznog struct {
	Naziv  string
	Zemlja string // HU, RS, SK… uz tuđu letvu; ime ide bez zemlje u zagradi
	X, Y   float64
	Kota   string
	Cm     string
	Sidro  string
	Dolje  bool   // natpis u drugom redu, da se susjedi ne preklapaju
	Razina string // faza obrane danas, boja točke
}

// UzduzniProfil je gotov crtež jednog toka.
type UzduzniProfil struct {
	Ime                     string
	Oznaka                  string // za id kartice: ime bez razmaka i dijakritike
	Width, Height           int
	Lijevo, Desno, Vrh, Dno float64
	Crte                    []ProfilCrta
	Pragovi                 []ProfilCrta
	Tocke                   []TockaUzduznog
	YTicks                  []ChartTick
	XTicks                  []ChartTick
	NulaY                   float64 // uobičajena voda: vodoravna crta na nuli
	JutroPut                string  // jutarnje stanje, crta koja stoji cijeli dan
	JutroOpis               string  // „jutro 27. 9. u 7 h”, za legendu
	DugiPut                 string  // uobičajena voda (medijan deset godina) svake letve
	SrednjakPut             string  // srednji vodostaj (SV) deset godina svake letve
	NulaUSlici              bool    // crta nule (voda zadnjih 30 dana) stane u crtež
	UsceY                   float64 // visina oznake ušća (visinaUsca)
	Opis                    string
	Pad                     string // koliko voda pada od prve do zadnje letve
	Usca                    []UsceProfila
	Brane                   []BranaProfila
	Niz                     template.JS // vrijednosti letvi po terminu, za oblačić
	Odabrano                int         // doseg odabranog termina: ta crta se vidi, ostale su skrivene
	NulaKratko              string      // razdoblje nule: „zadnjih 30 dana” ili „od 20. 9.”
	strane                  straneVoda  // što stane u crtež, a što je iznad ili ispod njega
	Izostavljeno            []string    // letve koje nisu na crtežu i zašto: „Siga — mjerni uređaj stoji …”
	// Letve su letve na crtežu nizvodno, s točkama ušća, kakve ih crtež
	// čita; alati pomoćnika iz njih daju brojke profila
	Letve []LetvaProfila
}

// NulaNaziv je natpis crte nule: „voda zadnjih 30 dana”.
func (p *UzduzniProfil) NulaNaziv() string {
	if p.NulaKratko == "" {
		return fmt.Sprintf("voda zadnjih %d dana", MjesecDana)
	}
	return "voda " + p.NulaKratko
}

// straneVoda kaže gdje su prema crtežu nula, uobičajena voda i srednjak.
type straneVoda struct{ nula, dugi, sv stranaCrteza }

// NulaNapomena kaže što ne stane u crtež i gdje je: „↑ srednji vodostaj je
// iznad crteža · ↓ uobičajena voda (10 g.) je ispod crteža”. Kad sve stane,
// napomene nema. Nulu zove kao i legenda; razdoblje joj se upiše tek nakon
// crtanja (NulaProfila.opisi).
func (p *UzduzniProfil) NulaNapomena() string {
	nazivi := map[stranaCrteza][]string{}
	for _, v := range []struct {
		strana stranaCrteza
		naziv  string
	}{{p.strane.nula, p.NulaNaziv() + " (0)"}, {p.strane.dugi, "uobičajena voda (10 g.)"}, {p.strane.sv, "srednji vodostaj"}} {
		nazivi[v.strana] = append(nazivi[v.strana], v.naziv)
	}
	var dijelovi []string
	for _, d := range []struct {
		strana     stranaCrteza
		znak, gdje string
	}{{iznadCrteza, "↑", "iznad"}, {ispodCrteza, "↓", "ispod"}} {
		n := nazivi[d.strana]
		if len(n) == 0 {
			continue
		}
		glagol := "je"
		if len(n) > 1 {
			glagol = "su"
		}
		dijelovi = append(dijelovi, d.znak+" "+spojiIli(n)+" "+glagol+" "+d.gdje+" crteža")
	}
	return strings.Join(dijelovi, " · ")
}

// NulaNatpisDolje: natpis nule ide ispod crte kad bi iznad nje legao na
// natpise letvi, koji stoje uz vrh crteža.
func (p *UzduzniProfil) NulaNatpisDolje() bool { return p.NulaY < p.Vrh+21 }

// visinaUsca je visina oznake ušća: na nuli, a kad nule nema, pri vrhu. Od
// ruba crteža je odmaknuta, da gore ne legne na natpise letvi, a dolje da se
// crta do natpisa ušća vidi.
func (p *UzduzniProfil) visinaUsca() float64 {
	const odmak = 18
	if !p.NulaUSlici {
		return p.Vrh + odmak
	}
	return math.Max(p.Vrh+odmak, math.Min(p.DnoY()-odmak, p.NulaY))
}

func (p *UzduzniProfil) LijevoX() float64 { return p.Lijevo }
func (p *UzduzniProfil) DesnoX() float64  { return float64(p.Width) - p.Desno }
func (p *UzduzniProfil) DnoY() float64    { return float64(p.Height) - p.Dno }
func (p *UzduzniProfil) OsY() float64     { return p.Lijevo - 8 }
func (p *UzduzniProfil) OsX() float64     { return float64(p.Height) - 8 }

// Naslov je naslov profila u glavi kartice i u retku na mobitelu:
// „Uzdužni profil Drave”, „Uzdužni profil Dunava”.
func (p *UzduzniProfil) Naslov() string {
	if g, ok := genitivVodotoka(p.Ime); ok {
		return "Uzdužni profil " + g
	}
	return "Uzdužni profil · " + p.Ime
}

// genitivVodotoka mijenja ime toka riječ po riječ: na -a u -e (Drava →
// Drave, Brodska rijeka → Brodske rijeke), a na suglasnik dodaje -a (Dunav →
// Dunava); veznik „i” ostaje. Ime koje se tako ne da promijeniti (na -o, -e
// …) vraća se s ok=false, pa naslov ostaje u nominativu.
func genitivVodotoka(ime string) (string, bool) {
	rijeci := strings.Fields(ime)
	if len(rijeci) == 0 {
		return "", false
	}
	for i, r := range rijeci {
		zadnje := []rune(r)[len([]rune(r))-1]
		switch {
		case r == "i":
		case zadnje == 'a':
			rijeci[i] = strings.TrimSuffix(r, "a") + "e"
		case strings.ContainsRune("eiouEIOU", zadnje) || !unicode.IsLetter(zadnje):
			return "", false
		default:
			rijeci[i] = r + "a"
		}
	}
	return strings.Join(rijeci, " "), true
}

// ImaCrtu kaže je li za termin s tim dosegom na profilu nacrtana crta.
// Termin bez nje (dnevni model ne seže do svih letvi, ili ima samo jednu)
// legenda tako i opiše, umjesto da obeća plavu crtu koje nema.
func (p *UzduzniProfil) ImaCrtu(doseg int) bool {
	for _, c := range p.Crte {
		if c.Doseg == doseg {
			return true
		}
	}
	return false
}

var pragoviProfila = []struct{ kljuc, naziv, class string }{
	{"prep", "pripremno stanje", "prep"},
	{"regular", "redovna obrana", "regular"},
	{"emerg", "izvanredna obrana", "emerg"},
}

// NajmanjiRaspon drži mjerilo poštenim na mirnoj vodi: bez njega bi dva
// centimetra šuma ispunila plohu i izgledala kao val.
const NajmanjiRaspon = 20.0

// KolikoDalekoPrag kaže koliko daleko prag smije biti da ga se još crta,
// mjereno u širinama vala. Pri maloj vodi pripremna obrana je tri metra iznad,
// pa bi jedna njezina crta spljoštila cijeli crtež; kad voda naraste, sama uđe
// u sliku — i to je trenutak kad je i treba vidjeti.
const KolikoDalekoPrag = 2.0

// MjerenoOd je koliko sati unatrag se čitaju mjerenja za mjerilo crteža: dva
// dana, da val koji je upravo prošao stane u isti crtež.
const MjerenoOd = -48

// KolikoDalekoNula kaže koliko daleko nula, dugogodišnji medijan i srednjak
// smiju biti da se još crtaju, u širinama vala. Dalje od toga spljoštili bi val.
const KolikoDalekoNula = 0.5

// NulaUvijekDo je udaljenost uobičajene vode (cm) do koje se nula crta uvijek,
// i kad je val sitan: tridesetak centimetara nije daleko.
const NulaUvijekDo = 50.0

// razmakNatpisa je najmanji razmak dviju letvi (u točkama crteža) pri kojem
// im imena još stanu jedno uz drugo u istom redu.
const razmakNatpisa = 124.0

// RubAkumulacije je koliko točka akumulacije koja ne stane u mjerilo stoji
// unutar ruba crteža, da ne legne na natpis letve iznad njega.
const RubAkumulacije = 10.0

// SatniLanacDo je zadnji doseg satnog lanca; dalje je dnevni model, koji
// nema vrijednosti na svakoj letvi.
const SatniLanacDo = 96

// UdioJednakogRazmaka je koliki dio širine crteža letve dijele jednako; ostatak
// ide razmjerno kilometrima. Tako i gusto posađene letve dobiju mjesta za
// natpis, a duga dionica ostaje nešto šira od kratke.
const UdioJednakogRazmaka = 0.7

// osRazmaka slaže vodoravnu os: između dvaju susjednih čvorova (letvi) svaki
// razmak dobije jednak dio i dio razmjeran kilometrima; između čvorova
// kilometar se preslikava ravnomjerno, a izvan njih nastavlja zadnjim
// razmakom. Čvorovi mogu doći bilo kojim redom.
func osRazmaka(cvorovi []float64, lijevo, sirina float64) func(float64) float64 {
	k := append([]float64(nil), cvorovi...)
	sort.Sort(sort.Reverse(sort.Float64Slice(k)))
	var u []float64
	for _, v := range k {
		if len(u) == 0 || u[len(u)-1]-v > 1e-6 {
			u = append(u, v)
		}
	}
	if len(u) < 2 {
		return func(float64) float64 { return lijevo + sirina/2 }
	}
	n := len(u) - 1
	ukupno := u[0] - u[n]
	x := make([]float64, len(u))
	x[0] = lijevo
	for i := 0; i < n; i++ {
		w := sirina * UdioJednakogRazmaka / float64(n)
		w += sirina * (1 - UdioJednakogRazmaka) * (u[i] - u[i+1]) / ukupno
		x[i+1] = x[i] + w
	}
	return func(rkm float64) float64 {
		i := 0
		for i < n-1 && rkm < u[i+1] {
			i++
		}
		return x[i] + (u[i]-rkm)/(u[i]-u[i+1])*(x[i+1]-x[i])
	}
}

// spojiIli spaja nazive: „a”, „a i b”, „a, b i c”.
func spojiIli(n []string) string {
	if len(n) <= 1 {
		return strings.Join(n, "")
	}
	return strings.Join(n[:len(n)-1], ", ") + " i " + n[len(n)-1]
}

// kratkoIme skida zemlju iz zagrade: „Komárom (Mađarska)” → „Komárom”, „HU”.
func kratkoIme(naziv string) (string, string) {
	i := strings.LastIndex(naziv, " (")
	if i < 0 || !strings.HasSuffix(naziv, ")") {
		return naziv, ""
	}
	zemlja := naziv[i+2 : len(naziv)-1]
	oznaka, ima := oznakeZemalja[zemlja]
	if !ima {
		return naziv, ""
	}
	return naziv[:i], oznaka
}

var oznakeZemalja = map[string]string{
	"Mađarska": "HU", "Srbija": "RS", "Slovačka": "SK", "Slovenija": "SI", "Austrija": "AT",
	"Bosna i Hercegovina": "BA",
}

// BranaUlaz je brana na toku koji se crta: okomita crta na svojem
// kilometru, da se vidi gdje val prolazi kroz akumulaciju i elektranu.
type BranaUlaz struct {
	Naziv string
	Rkm   float64
}

// BranaProfila je brana na crtežu.
type BranaProfila struct {
	Naziv string
	X     float64
	Sidro string
	Dolje bool // natpis u drugom redu, da se susjedne brane ne preklapaju
}

// crtajUzduzni slaže profil jednog toka. Letve bez kote nule ili bez
// stacionaže ispadaju: bez njih se ne zna ni gdje su ni koliko visoko.
func crtajUzduzni(ime string, letve []LetvaProfila, usca []UsceUlaz, brane ...BranaUlaz) *UzduzniProfil {
	korisne, pravih := korisneLetve(letve)
	if pravih < 2 {
		return nil
	}
	korisne = akumulacijeMeduLetvama(korisne)

	p := &UzduzniProfil{Ime: ime, Oznaka: oznakaImena(ime), Width: 1600, Height: 560,
		Lijevo: 86, Desno: 96, Vrh: 64, Dno: 76, Letve: korisne}
	nula, dugi, sv := referenceProfila(korisne)
	r, uSlici := visinaCrteza(korisne, nula, dugi, sv)
	rub := (r.najDo - r.najOd) / 10
	r = rasponCrteza{r.najOd - rub, r.najDo + rub}
	najOd, najDo := r.najOd, r.najDo

	plotW := float64(p.Width) - p.Lijevo - p.Desno
	plotH := float64(p.Height) - p.Vrh - p.Dno
	prva, zadnja := pravaLetva(korisne, 0), pravaLetva(korisne, len(korisne)-1)
	uscaUSlici, odRkm, doRkm := odaberiUsca(usca, prva.Rkm, zadnja.Rkm)
	xOf := osRazmaka(cvoroviOsi(korisne, uscaUSlici, prva.Rkm, zadnja.Rkm), p.Lijevo, plotW)
	yOf := func(cm float64) float64 { return p.Vrh + (najDo-cm)/(najDo-najOd)*plotH }
	p.strane = straneVoda{r.strana(nula), r.strana(dugi), r.strana(sv)}
	p.NulaUSlici = p.strane.nula == uCrtezu
	p.NulaY = yOf(0)
	p.UsceY = p.visinaUsca()
	referentneCrte(p, korisne, xOf, yOf)
	p.Crte = crteDosega(korisne, xOf, yOf)
	p.Pragovi = crtePragova(korisne, uSlici, xOf, yOf)

	natpisiLetvi(p, korisne, xOf, yOf)
	p.Usca = natpisiUsca(p, uscaUSlici, xOf)
	p.Brane = natpisiBrana(p, brane, korisne, odRkm, doRkm, xOf)

	p.YTicks = oznakeVisine(najOd, najDo, yOf)
	opisiProfila(p, ime, prva, zadnja)
	p.Niz = nizZaOblacic(korisne, p.Crte, xOf)
	return p
}

// korisneLetve odbacuje letve bez kote, stacionaže, jutra ili nule i broji
// prave letve (bez točaka ušća i akumulacija): tek dvije čine profil.
func korisneLetve(letve []LetvaProfila) ([]LetvaProfila, int) {
	var korisne []LetvaProfila
	var pravih int
	for _, l := range letve {
		if (l.KotaNule != 0 || l.Akumulacija) && (l.Rkm != 0 || l.Usce) && l.ImaJutro && l.ImaUobicajeno {
			korisne = append(korisne, l)
			if !l.Usce && !l.Akumulacija {
				pravih++
			}
		}
	}
	return korisne, pravih
}

// akumulacijeMeduLetvama slaže letve nizvodno i izbacuje akumulaciju izvan
// raspona pravih letvi: ona iznad prve letve ne pripada crtežu.
func akumulacijeMeduLetvama(korisne []LetvaProfila) []LetvaProfila {
	// Nizvodno ide udesno, a rkm nizvodno pada.
	sort.Slice(korisne, func(i, j int) bool { return korisne[i].Rkm > korisne[j].Rkm })
	var prvaRkm, zadnjaRkm float64
	for i := range korisne {
		if !korisne[i].Usce && !korisne[i].Akumulacija {
			if prvaRkm == 0 {
				prvaRkm = korisne[i].Rkm
			}
			zadnjaRkm = korisne[i].Rkm
		}
	}
	var ost []LetvaProfila
	for _, l := range korisne {
		if l.Akumulacija && (l.Rkm > prvaRkm || l.Rkm < zadnjaRkm) {
			continue
		}
		ost = append(ost, l)
	}
	return ost
}

// rasponCrteza je raspon odstupanja (cm) koji mora stati u visinu crteža.
type rasponCrteza struct{ najOd, najDo float64 }

// uzmi širi raspon da u njega stanu sve zadane vrijednosti.
func (r *rasponCrteza) uzmi(cm ...float64) {
	for _, v := range cm {
		r.najOd, r.najDo = math.Min(r.najOd, v), math.Max(r.najDo, v)
	}
}

// referenca je voda s kojom se val uspoređuje: nula, uobičajena voda ili
// srednjak. Crta se kad stane u visinu crteža, inače u kutu piše gdje je.
// Brojevi su cm iznad ili ispod nule.
type referenca struct {
	letve []float64 // po letvi koja je ima
	usce  []float64 // u točki ušća, koja nosi vrijednosti druge rijeke
}

// dodaj pamti odmak reference na letvi ili ušću; 0 znači da je ondje nema.
func (ref *referenca) dodaj(l LetvaProfila, cm float64) {
	switch {
	case cm == 0:
	case l.Usce:
		ref.usce = append(ref.usce, cm-l.UobicajenoCm)
	default:
		ref.letve = append(ref.letve, cm-l.UobicajenoCm)
	}
}

// referenceProfila slaže nulu (voda zadnjih 30 dana), dugogodišnji medijan i
// srednjak. Akumulacija ih nema na crtežu.
func referenceProfila(korisne []LetvaProfila) (nula, dugi, sv referenca) {
	nula.letve = []float64{0}
	for _, l := range korisne {
		if l.Akumulacija {
			continue
		}
		dugi.dodaj(l, l.DugiMedijanCm)
		sv.dodaj(l, l.SrednjakCm)
	}
	return nula, dugi, sv
}

// stranaCrteza kaže gdje je referenca prema crtežu.
type stranaCrteza int

const (
	uCrtezu stranaCrteza = iota
	iznadCrteza
	ispodCrteza
)

// strana kaže stane li referenca u raspon, a kad ne stane, je li iznad ili
// ispod njega. Sude letve; ušće nije letva, pa se gleda tek kad na svakoj
// letvi stane: ni tada se ne crta, jer bi crta ondje izašla iz crteža.
func (r rasponCrteza) strana(ref referenca) stranaCrteza {
	if s := r.stranaOdmaka(ref.letve); s != uCrtezu {
		return s
	}
	return r.stranaOdmaka(ref.usce)
}

// stranaOdmaka: strši li jedan odmak gore, a drugi dolje, vrijedi strana na
// kojoj strši više.
func (r rasponCrteza) stranaOdmaka(odmaci []float64) stranaCrteza {
	gore, dolje := 0.0, 0.0
	for _, o := range odmaci {
		gore, dolje = math.Max(gore, o-r.najDo), math.Max(dolje, r.najOd-o)
	}
	switch {
	case gore == 0 && dolje == 0:
		return uCrtezu
	case gore >= dolje:
		return iznadCrteza
	}
	return ispodCrteza
}

// visinaCrteza odlučuje što ulazi u visinu crteža: val, a uz njega pragovi i
// reference, ali samo oni koji su mu blizu.
func visinaCrteza(korisne []LetvaProfila, reference ...referenca) (r rasponCrteza, uSlici []int) {
	r = rasponVala(korisne)
	if r.najDo-r.najOd < NajmanjiRaspon {
		sredina := (r.najOd + r.najDo) / 2
		r.najOd, r.najDo = sredina-NajmanjiRaspon/2, sredina+NajmanjiRaspon/2
	}
	// Prag ulazi u sliku tek kad je blizu. Mjeri se prema samom valu, a ne
	// prema rasponu koji raste kako pragovi ulaze — inače svaki primljeni prag
	// propusti sljedeći, pa pri srednjoj vodi uđu sva tri i crtež se opet
	// spljošti.
	valOd, valDo := r.najOd, r.najDo
	sirina := valDo - valOd
	uSlici = pragoviUSlici(korisne, &r, valOd, valDo, sirina)
	// Nula (voda zadnjih 30 dana), dugogodišnji medijan i srednjak ulaze u
	// sliku samo kad je voda blizu njih. Kad je Dunav dva metra ispod
	// uobičajenog, ta bi crta uzela pola crteža, a val od dvadeset centimetara
	// bio bi sitan; gore piše gdje je ona.
	dopustNule := math.Max(KolikoDalekoNula*sirina, NulaUvijekDo)
	blizu := rasponCrteza{valOd - dopustNule, valDo + dopustNule}
	for _, ref := range reference {
		if blizu.strana(ref) == uCrtezu {
			r.uzmi(ref.letve...)
			r.uzmi(ref.usce...)
		}
	}
	return r, uSlici
}

// rasponVala skuplja jutro, termine, granice i niz po satu svake letve.
func rasponVala(korisne []LetvaProfila) rasponCrteza {
	r := rasponCrteza{math.Inf(1), math.Inf(-1)}
	for _, l := range korisne {
		// Razina akumulacije ne ravna mjerilo: elektrana je u danu diže i
		// spušta metar i više, pa bi rijeka stala u tanku traku. Kad ne stane,
		// točka joj stoji na rubu crteža.
		if l.Akumulacija {
			continue
		}
		r.uzmi(l.JutroCm - l.UobicajenoCm)
		uzmiTermine(&r, l)
		for _, g := range l.Granice {
			r.uzmi(g[0] - l.UobicajenoCm)
			r.uzmi(g[1] - l.UobicajenoCm)
		}
		// I niz po satu mora stati u sliku: val koji je prošao prije dva
		// dana dio je iste priče, a mjerilo ostaje isto za svaki termin.
		for _, v := range l.Niz {
			r.uzmi(v - l.UobicajenoCm)
		}
	}
	return r
}

// uzmiTermine širi raspon crteža vrijednostima termina letve, bez polaznog
// broja u „sada” (doseg 0) kad letva nema dobro mjerenje.
func uzmiTermine(r *rasponCrteza, l LetvaProfila) {
	for d, v := range l.Cm {
		if d == 0 && l.SadaBezMjerenja != "" {
			continue
		}
		r.uzmi(v - l.UobicajenoCm)
	}
}

// pragoviUSlici vraća pragove koji su dovoljno blizu vala i stavlja ih u
// raspon. Ide redom od najnižeg: kad pripremna ne stane, ne stanu ni ostali.
func pragoviUSlici(korisne []LetvaProfila, r *rasponCrteza, valOd, valDo, sirina float64) []int {
	var uSlici []int
	for i, pr := range pragoviProfila {
		odmaci, sve := odmaciPraga(korisne, pr.kljuc)
		if !sve || len(odmaci) == 0 {
			continue
		}
		staje := true
		for _, o := range odmaci {
			if o < valOd-KolikoDalekoPrag*sirina || o > valDo+KolikoDalekoPrag*sirina {
				staje = false
				break
			}
		}
		if !staje {
			break
		}
		for _, o := range odmaci {
			r.uzmi(o)
		}
		uSlici = append(uSlici, i)
	}
	return uSlici
}

// pravaLetva traži krajnju pravu letvu od i-te prema sredini, bez točke ušća
// i akumulacije.
func pravaLetva(korisne []LetvaProfila, i int) LetvaProfila {
	korak := 1 - 2*boolInt(i == len(korisne)-1)
	for ; i >= 0 && i < len(korisne); i += korak {
		if !korisne[i].Usce && !korisne[i].Akumulacija {
			return korisne[i]
		}
	}
	return korisne[0]
}

// odaberiUsca vraća ušća koja ulaze u crtež i raspon kilometara koji tada
// crtež pokriva. Ušće među letvama uvijek je u slici. Ušće malo izvan krajnjih
// letvi uđe u sliku i produži crtež do sebe samo kad s druge strane ima letvi
// na pregledu — inače bi Plitvica i Bednja iznad Botova samo gomilale
// natpise. Daleko ušće ne pripada ovom crtežu.
func odaberiUsca(usca []UsceUlaz, odRkm, doRkm float64) ([]UsceUlaz, float64, float64) {
	dopust := (odRkm - doRkm) * KolikoIzvanZaUsce
	var uscaUSlici []UsceUlaz
	for _, u := range usca {
		izvan := u.Rkm > odRkm || u.Rkm < doRkm
		if u.Rkm > odRkm+dopust || u.Rkm < doRkm-dopust || (izvan && !u.Vezano) {
			continue
		}
		odRkm, doRkm = math.Max(odRkm, u.Rkm), math.Min(doRkm, u.Rkm)
		uscaUSlici = append(uscaUSlici, u)
	}
	return uscaUSlici, odRkm, doRkm
}

// cvoroviOsi su kilometri koji dijele vodoravnu os: letve i akumulacije, te
// ušća izvan krajnjih letvi. Razmak letvi nije u mjerilu: naša dionica ima
// letvu svakih desetak kilometara, mađarska svakih sedamdeset, pa bi u mjerilu
// devet naših letvi dobilo petinu širine, a natpisi bi se preklapali.
func cvoroviOsi(korisne []LetvaProfila, usca []UsceUlaz, prvaRkm, zadnjaRkm float64) []float64 {
	cvorovi := []float64{}
	for _, l := range korisne {
		if !l.Usce {
			cvorovi = append(cvorovi, l.Rkm)
		}
	}
	for _, u := range usca {
		if u.Rkm > prvaRkm || u.Rkm < zadnjaRkm {
			cvorovi = append(cvorovi, u.Rkm)
		}
	}
	return cvorovi
}

// referentneCrte povlači jutarnju crtu te dugogodišnji medijan i srednjak kad
// su u slici. Dugogodišnji medijan i srednjak razine akumulacije nisu voda
// rijeke: u crte ne ulaze.
func referentneCrte(p *UzduzniProfil, korisne []LetvaProfila, xOf, yOf func(float64) float64) {
	p.JutroPut = crtaOdstupanja(korisne, xOf, yOf,
		func(l LetvaProfila) (float64, bool) { return l.JutroCm - l.UobicajenoCm, true })
	if p.strane.dugi == uCrtezu {
		p.DugiPut = crtaOdstupanja(korisne, xOf, yOf, func(l LetvaProfila) (float64, bool) {
			return l.DugiMedijanCm - l.UobicajenoCm, l.DugiMedijanCm != 0
		})
	}
	if p.strane.sv == uCrtezu {
		p.SrednjakPut = crtaOdstupanja(korisne, xOf, yOf, func(l LetvaProfila) (float64, bool) {
			return l.SrednjakCm - l.UobicajenoCm, l.SrednjakCm != 0
		})
	}
}

// dosezniLetvi su svi dosezi za koje neka letva ima vrijednost, redom.
func dosezniLetvi(korisne []LetvaProfila) []int {
	vidjen := map[int]bool{}
	var dosezi []int
	for _, l := range korisne {
		for d := range l.Cm {
			if !vidjen[d] && !l.Akumulacija {
				vidjen[d] = true
				dosezi = append(dosezi, d)
			}
		}
	}
	sort.Ints(dosezi)
	return dosezi
}

// crteDosega povlači crtu za svaki doseg koji ima barem dvije letve, i oko
// nje pojas granica (voda u njemu ostaje u 70 % slučajeva). Crta „sada”
// prekida se na letvi bez dobrog mjerenja, a peti i šesti dan daje dnevni
// model samo na dijelu letvi, pa se i pojas tada lomi na dijelove kao i crta.
func crteDosega(korisne []LetvaProfila, xOf, yOf func(float64) float64) []ProfilCrta {
	var crte []ProfilCrta
	for _, d := range dosezniLetvi(korisne) {
		c := ProfilCrta{Doseg: d}
		vrijednost := vrijednostDosega(d)
		if prekidaCrtaDosega(d) {
			// Crta „sada” prekida se gdje nema dobrog mjerenja, a dnevni
			// model ima vrijednosti samo na dijelu letvi: crta se prekida
			// gdje ih nema, inače bi ravan potez izgledao kao val kojega nema.
			c.Put = crtaUDijelovima(korisne, xOf, yOf, vrijednost)
		} else {
			c.Put = crtaOdstupanja(korisne, xOf, yOf, vrijednost)
		}
		if c.Put == "" {
			continue
		}
		switch {
		case d > SatniLanacDo:
			c.Pojas = plohaGranicaUDijelovima(korisne, d, xOf, yOf)
		case d > 0:
			c.Pojas = plohaGranica(korisne, d, xOf, yOf)
		}
		crte = append(crte, c)
	}
	return crte
}

// vrijednostDosega daje odstupanje letve od nule u dosegu d; u „sada”
// (doseg 0) izostavlja letvu bez dobrog mjerenja.
func vrijednostDosega(d int) func(LetvaProfila) (float64, bool) {
	return func(l LetvaProfila) (float64, bool) {
		if d == 0 && l.SadaBezMjerenja != "" {
			return 0, false
		}
		v, ima := l.Cm[d]
		return v - l.UobicajenoCm, ima
	}
}

// prekidaCrtaDosega javlja prekida li se crta dosega d na letvi bez podatka:
// u „sada” (0) i na dnevnim dosezima iza satnog lanca.
func prekidaCrtaDosega(d int) bool { return d == 0 || d > SatniLanacDo }

// crtePragova povlači crte pragova obrane koji su ušli u sliku.
func crtePragova(korisne []LetvaProfila, uSlici []int, xOf, yOf func(float64) float64) []ProfilCrta {
	var pragovi []ProfilCrta
	for _, i := range uSlici {
		pr := pragoviProfila[i]
		put := crtaOdstupanja(korisne, xOf, yOf, func(l LetvaProfila) (float64, bool) {
			v, ima := l.Pragovi[pr.kljuc]
			return v - l.UobicajenoCm, ima
		})
		if put != "" {
			pragovi = append(pragovi, ProfilCrta{Naziv: pr.naziv, Class: pr.class, Put: put})
		}
	}
	return pragovi
}

// redoviNatpisa pamti gdje je zadnji natpis u prvom i u drugom redu, da se
// imena susjeda ne preklapaju.
type redoviNatpisa struct{ gore, dolje float64 }

func noviRedovi() *redoviNatpisa {
	return &redoviNatpisa{gore: math.Inf(-1), dolje: math.Inf(-1)}
}

// smjesti stavlja natpis u prvi red dok stane; inače u drugi; kad ne stane ni
// u jedan, u onaj u kojem je susjed dalje (Sotin, Mohovo, Ilok na dvadeset
// kilometara). Vraća je li natpis u drugom redu.
func (r *redoviNatpisa) smjesti(x float64) bool {
	dolje := false
	switch {
	case x-r.gore >= razmakNatpisa:
	case x-r.dolje >= razmakNatpisa:
		dolje = true
	default:
		dolje = x-r.dolje > x-r.gore
	}
	r.zapamti(x, dolje)
	return dolje
}

// zapamti bilježi zadnji natpis u redu.
func (r *redoviNatpisa) zapamti(x float64, dolje bool) {
	if dolje {
		r.dolje = x
	} else {
		r.gore = x
	}
}

// smjestiRaspon stavlja natpis zadane širine u prvi red dok se ne preklapa s
// prethodnim, inače u drugi red ili u onaj s više mjesta; vraća je li u drugom.
func (r *redoviNatpisa) smjestiRaspon(lijevo, desno float64) bool {
	const razmak = 12.0
	dolje := false
	switch {
	case lijevo-r.gore >= razmak:
	case lijevo-r.dolje >= razmak:
		dolje = true
	default:
		dolje = lijevo-r.dolje > lijevo-r.gore
	}
	if dolje {
		desno = max(desno, r.dolje)
	} else {
		desno = max(desno, r.gore)
	}
	r.zapamti(desno, dolje)
	return dolje
}

// natpisiLetvi slaže točke letvi s natpisima i oznake kilometara. Letve koje
// stoje preblizu (Sotin, Mohovo, Ilok) dobiju drugi red, da se imena ne
// preklapaju.
func natpisiLetvi(p *UzduzniProfil, korisne []LetvaProfila, xOf, yOf func(float64) float64) {
	redovi := noviRedovi()
	for i, l := range korisne {
		if l.Usce {
			continue
		}
		sidro := sidroLetve(korisne, i)
		x := xOf(l.Rkm)
		dolje := redovi.smjesti(x)
		p.Tocke = append(p.Tocke, tockaLetve(p, l, x, yOf, sidro, dolje))
		if !l.Akumulacija {
			p.XTicks = append(p.XTicks, ChartTick{Pos: x, Label: brojHRf(l.Rkm, 1), Anchor: sidro})
		}
	}
}

// sidroLetve sidri prvu letvu na početak, zadnju (ili onu iza koje je samo
// točka ušća) na kraj, a ostale na sredinu.
func sidroLetve(korisne []LetvaProfila, i int) string {
	sidro := "middle"
	if i == 0 {
		sidro = "start"
	} else if i == len(korisne)-1 || korisne[i+1].Usce {
		sidro = "end"
	}
	return sidro
}

// tockaLetve je točka letve na jutarnjoj crti, unutar crteža.
func tockaLetve(p *UzduzniProfil, l LetvaProfila, x float64, yOf func(float64) float64, sidro string, dolje bool) TockaUzduznog {
	ime, zemlja := kratkoIme(l.Naziv)
	t := TockaUzduznog{
		Naziv: ime, Zemlja: zemlja, X: x, Y: math.Max(p.Vrh, math.Min(p.DnoY(), yOf(l.JutroCm-l.UobicajenoCm))),
		Sidro: sidro, Dolje: dolje, Razina: l.Razina,
		Cm: brojHRf(l.JutroCm, 0),
	}
	if l.Akumulacija {
		// Razina akumulacije stoji na brani: jedan natpis „HE Čakovec”
		// za oboje, s kotom jezera (bez nule letve: samo metri).
		t.Naziv = "HE " + strings.TrimPrefix(ime, "Razina akumulacije ")
		t.Cm, t.Kota = "", brojHRf(l.JutroCm/100, 2)
		t.Y = math.Max(p.Vrh+RubAkumulacije, math.Min(p.DnoY()-RubAkumulacije, t.Y))
	}
	return t
}

// sidroURubu sidri natpis ušća ili brane uz rub crteža prema unutra.
func sidroURubu(p *UzduzniProfil, x float64) string {
	sidro := "middle"
	if x-p.Lijevo < 60 {
		sidro = "start"
	} else if float64(p.Width)-p.Desno-x < 60 {
		sidro = "end"
	}
	return sidro
}

// sirinaNatpisaUsca procjenjuje širinu natpisa ušća u točkama crteža, da dulji
// natpis sa satom mjerenja ne prijeđe rub ni susjedno ušće.
func sirinaNatpisaUsca(u UsceUlaz) float64 {
	tekst := u.Naziv
	if u.Tekst != "" {
		tekst += " · " + u.Tekst
	}
	return float64(utf8.RuneCountInString(tekst)) * 6.5
}

// sidroUsca sidri natpis ušća prema unutra kad bi centriran prešao rub
// crteža ili stoji uz rub plohe.
func sidroUsca(p *UzduzniProfil, x, sirina float64) string {
	if s := sidroURubu(p, x); s != "middle" {
		return s
	}
	pola := sirina / 2
	if x-pola < 4 {
		return "start"
	}
	if x+pola > float64(p.Width)-4 {
		return "end"
	}
	return "middle"
}

// rasponNatpisaUsca vraća lijevi i desni rub natpisa ušća u točkama crteža.
func rasponNatpisaUsca(x, sirina float64, sidro string) (float64, float64) {
	switch sidro {
	case "start":
		return x, x + sirina
	case "end":
		return x - sirina, x
	default:
		return x - sirina/2, x + sirina/2
	}
}

// natpisiUsca slaže oznake ušća redom toka, u dva reda kao i letve.
func natpisiUsca(p *UzduzniProfil, usca []UsceUlaz, xOf func(float64) float64) []UsceProfila {
	sort.Slice(usca, func(i, j int) bool { return usca[i].Rkm > usca[j].Rkm })
	redovi := noviRedovi()
	var out []UsceProfila
	for _, u := range usca {
		x := xOf(u.Rkm)
		sirina := sirinaNatpisaUsca(u)
		sidro := sidroUsca(p, x, sirina)
		lijevo, desno := rasponNatpisaUsca(x, sirina, sidro)
		dolje := redovi.smjestiRaspon(lijevo, desno)
		out = append(out, UsceProfila{Naziv: u.Naziv, Tekst: u.Tekst, X: x, Sidro: sidro, Dolje: dolje})
	}
	return out
}

// natpisiBrana slaže brane redom toka. Brana ulazi u sliku samo među letvama:
// brana iznad prve letve ne pripada crtežu, jer voda iznad nje nije na njemu.
// Brana na kojoj je i razina akumulacije ne dobiva svoj natpis: nosi ga
// akumulacija („HE Čakovec”), a crtkana crta brane ostaje.
func natpisiBrana(p *UzduzniProfil, brane []BranaUlaz, korisne []LetvaProfila, odRkm, doRkm float64,
	xOf func(float64) float64) []BranaProfila {
	sort.Slice(brane, func(i, j int) bool { return brane[i].Rkm > brane[j].Rkm })
	redovi := noviRedovi()
	var out []BranaProfila
	for _, b := range brane {
		if b.Rkm > odRkm || b.Rkm < doRkm {
			continue
		}
		x := xOf(b.Rkm)
		if branaUzAkumulaciju(korisne, b.Rkm) {
			out = append(out, BranaProfila{X: x})
			continue
		}
		sidro := sidroURubu(p, x)
		dolje := x-redovi.gore < razmakNatpisa && x-redovi.dolje >= razmakNatpisa
		redovi.zapamti(x, dolje)
		out = append(out, BranaProfila{Naziv: b.Naziv, X: x, Sidro: sidro, Dolje: dolje})
	}
	return out
}

// branaUzAkumulaciju kaže stoji li na brani i razina akumulacije.
func branaUzAkumulaciju(korisne []LetvaProfila, rkm float64) bool {
	for _, l := range korisne {
		if l.Akumulacija && math.Abs(l.Rkm-rkm) < 0.5 {
			return true
		}
	}
	return false
}

// oznakeVisine stavlja oznake centimetara na okomitu os, okruglim korakom.
func oznakeVisine(najOd, najDo float64, yOf func(float64) float64) []ChartTick {
	var oznake []ChartTick
	for _, v := range podjeleOsi(najOd, najDo, niceStep((najDo-najOd)/5)) {
		oznake = append(oznake, ChartTick{Pos: yOf(v), Label: brojHRf(v, 0)})
	}
	return oznake
}

// opisiProfila piše pad vodnog lica i opis crteža od prve do zadnje prave letve.
func opisiProfila(p *UzduzniProfil, ime string, prva, zadnja LetvaProfila) {
	pad := (prva.KotaNule + prva.JutroCm/100) - (zadnja.KotaNule + zadnja.JutroCm/100)
	p.Pad = fmt.Sprintf("%s, %s → %s: vodno lice jutros %s", ime, prva.Naziv, zadnja.Naziv,
		padVodnogLica(pad, prva.Rkm-zadnja.Rkm))
	p.Opis = "Uzdužni profil " + ime + ": vodostaj od " + prva.Naziv + " do " + zadnja.Naziv +
		", u centimetrima iznad ili ispod vode zadnjih 30 dana, jutros i u prognozi"
}

// padVodnogLica: „pada 0,9 m na 12 km”, „raste 0,3 m na 12 km” ili „miruje”
// kad je razlika manja od 5 cm i zaokružena ispada 0,0 m. Broj je uvijek
// bez predznaka, pa ni „-0,0” ni „pada -0,3 m” ne mogu se pojaviti.
func padVodnogLica(padM, km float64) string {
	zaokruzeno := math.Round(padM*10) / 10
	switch {
	case zaokruzeno > 0:
		return "pada " + brojHRf(zaokruzeno, 1) + " m na " + brojHRf(km, 0) + " km"
	case zaokruzeno < 0:
		return "raste " + brojHRf(-zaokruzeno, 1) + " m na " + brojHRf(km, 0) + " km"
	}
	return "miruje"
}

// nizProfila je ono što oblačić treba: za svaku letvu vrijednost u svakom
// terminu, jutro, nula, uobičajena voda i srednji vodostaj, da se uz letvu
// može napisati koliko je od jutra poraslo ili palo.
type nizProfila struct {
	Sati  []int        `json:"sati"` // dosezi termina, isti kao data-doseg crta
	Letve []string     `json:"letve"`
	X     []float64    `json:"x"`
	Sada  []*float64   `json:"sada"`  // po letvi: zadnje izmjereno, cm
	Jutro []float64    `json:"jutro"` // po letvi: jutarnje stanje, cm
	Uob   []float64    `json:"uob"`   // po letvi: nula, medijan vode zadnjih 30 dana, cm
	Dugi  []float64    `json:"dugi"`  // po letvi: uobičajena voda deset godina (medijan), cm
	SV    []float64    `json:"sv"`    // po letvi: srednji vodostaj, cm
	Akum  []bool       `json:"akum"`  // po letvi: razina akumulacije, kota nad morem u cm
	V     [][]*float64 `json:"v"`     // po letvi, po terminu: vodostaj u cm; null gdje nema

	// Po letvi: kad je izmjereno „sada” i koliko je za sat izdanja
	// izračunato, kad letva tada nije izmjerena. Bez ijedne takve letve
	// nizova nema, pa je oblačić kao prije.
	SadaKad []string `json:"sada_kad,omitempty"`
	Racun   []string `json:"racun,omitempty"`
	// Bez je po letvi razlog kad „sada” nije izmjereno; bez ijedne takve
	// letve niza nema.
	Bez []string `json:"bez,omitempty"`
}

// natpisBez je natpis oblačića za letvu bez mjerenja (bezMjerenjaRecenica);
// prazno kad je u „sada” mjerenje.
func natpisBez(razlog string) string {
	if razlog == "" {
		return ""
	}
	return bezMjerenjaRecenica(razlog)
}

// barJedan je niz natpisa po letvi, ili nil kad su svi prazni
func barJedan(natpisi []string) []string {
	if !slices.ContainsFunc(natpisi, func(s string) bool { return s != "" }) {
		return nil
	}
	return natpisi
}

// nizZaOblacic slaže podatke oblačića uzdužnog profila. Vodostaji idu već
// zaokruženi u cijele centimetre kao na kartici letve (cmPrognoze): skripta
// polovicu ispod nule zaokružuje na drugu stranu, pa bi za istu prognozu
// oblačić i kartica pokazali različit broj.
func nizZaOblacic(korisne []LetvaProfila, crte []ProfilCrta, xOf func(float64) float64) template.JS {
	var n nizProfila
	for _, c := range crte {
		n.Sati = append(n.Sati, c.Doseg)
	}
	for _, l := range korisne {
		if l.Usce {
			continue // točka ušća nije letva: natpisa nema, pa ni oblačića
		}
		n.Letve = append(n.Letve, l.Naziv)
		n.Akum = append(n.Akum, l.Akumulacija)
		n.X = append(n.X, math.Round(xOf(l.Rkm)*10)/10)
		n.Jutro = append(n.Jutro, math.Round(l.JutroCm))
		n.Uob = append(n.Uob, math.Round(l.UobicajenoCm))
		n.Dugi = append(n.Dugi, math.Round(l.DugiMedijanCm))
		n.SV = append(n.SV, math.Round(l.SrednjakCm))
		var sada *float64
		if l.ImaSada {
			v := math.Round(l.SadaCm)
			sada = &v
		}
		n.Sada = append(n.Sada, sada)
		n.SadaKad = append(n.SadaKad, l.SadaIzmjereno)
		n.Racun = append(n.Racun, l.SadaIzracunato)
		n.Bez = append(n.Bez, natpisBez(l.SadaBezMjerenja))
		red := make([]*float64, len(n.Sati))
		for i, d := range n.Sati {
			if v, ima := l.Cm[d]; ima {
				v = math.Round(v)
				red[i] = &v
			}
		}
		n.V = append(n.V, red)
	}
	if !slices.ContainsFunc(n.SadaKad, func(s string) bool { return s != "" }) {
		n.SadaKad, n.Racun = nil, nil
	}
	n.Bez = barJedan(n.Bez)
	b, err := json.Marshal(n)
	if err != nil {
		return "null"
	}
	return template.JS(b)
}

// opisJutra piše dan jutarnjeg stanja za legendu: „jutro 27. 9. u 7 h”.
func opisJutra(dan time.Time) string {
	if dan.IsZero() {
		return "jutro u 7 h"
	}
	return fmt.Sprintf("jutro %d. %d. u %d h", dan.Day(), int(dan.Month()), JutroSat)
}

// oznakaImena pravi id kartice iz imena toka: "Drava i Mura" → "drava-i-mura".
func oznakaImena(ime string) string {
	zamjene := strings.NewReplacer("č", "c", "ć", "c", "š", "s", "đ", "d", "ž", "z",
		"Č", "c", "Ć", "c", "Š", "s", "Đ", "d", "Ž", "z", " ", "-")
	return strings.ToLower(zamjene.Replace(ime))
}

// odmaciPraga vraća koliko je prag udaljen od uobičajene vode na svakoj letvi, i
// ima li ga svaka. Prag koji nedostaje makar jednoj letvi ne crta se uopće:
// crta s rupom tvrdila bi da ondje praga nema, a on samo nije upisan.
func odmaciPraga(letve []LetvaProfila, kljuc string) ([]float64, bool) {
	out := make([]float64, 0, len(letve))
	for _, l := range letve {
		v, ima := l.Pragovi[kljuc]
		if !ima {
			return nil, false
		}
		out = append(out, v-l.UobicajenoCm)
	}
	return out, true
}

// crtaOdstupanja povlači glatku crtu kroz letve; letva bez vrijednosti se
// preskače, a susjedi se spoje — dežurni gleda kako val putuje, a rupa u
// jednom dosegu (dnevni model samo na dijelu letvi) ne smije prekinuti val.
func crtaOdstupanja(letve []LetvaProfila, xOf, yOf func(float64) float64,
	vrijednost func(LetvaProfila) (float64, bool)) string {
	var tocke [][2]float64
	pravih := 0
	for _, l := range letve {
		if l.Akumulacija {
			continue // razina akumulacije je bazen uz branu, ne rijeka: u krivulju vala ne ulazi
		}
		if v, ima := vrijednost(l); ima {
			tocke = append(tocke, [2]float64{xOf(l.Rkm), yOf(v)})
			if !l.Usce {
				pravih++
			}
		}
	}
	// Točka ušća smije krivulju samo produžiti, ne i sama tvoriti: kad
	// vrijednost ima jedna letva, potez od nje do ušća ne bi bio val nego
	// razapeta crta između dvije rijeke.
	if pravih < 2 {
		return ""
	}
	return krivulja(tocke)
}

// crtaUDijelovima povlači crtu samo kroz neprekinute nizove letvi s
// vrijednošću; prava letva bez vrijednosti prekida crtu. Usamljena letva
// dobije kružić, da se njezina vrijednost ipak vidi. Ušće i akumulacija crtu
// ne prekidaju.
func crtaUDijelovima(letve []LetvaProfila, xOf, yOf func(float64) float64,
	vrijednost func(LetvaProfila) (float64, bool)) string {
	var dijelovi []string
	var tocke [][2]float64
	var prava [2]float64
	pravih := 0
	zatvori := func() {
		switch {
		case pravih >= 2:
			dijelovi = append(dijelovi, krivulja(tocke))
		case pravih == 1:
			dijelovi = append(dijelovi, fmt.Sprintf("M%.1f %.1f m-3.5 0 a3.5 3.5 0 1 0 7 0 a3.5 3.5 0 1 0 -7 0", prava[0], prava[1]))
		}
		tocke, pravih = nil, 0
	}
	for _, l := range letve {
		if l.Akumulacija {
			continue
		}
		v, ima := vrijednost(l)
		if !ima {
			if !l.Usce && !l.Akumulacija {
				zatvori()
			}
			continue
		}
		t := [2]float64{xOf(l.Rkm), yOf(v)}
		tocke = append(tocke, t)
		if !l.Usce && !l.Akumulacija {
			prava = t
			pravih++
		}
	}
	zatvori()
	return strings.Join(dijelovi, " ")
}

// plohaGranicaUDijelovima je plohaGranica za dnevni model: pojas se prekida
// na letvi bez granica, kao i crta (crtaUDijelovima); dio s jednom letvom
// pojasa nema.
func plohaGranicaUDijelovima(letve []LetvaProfila, doseg int, xOf, yOf func(float64) float64) string {
	var dijelovi []string
	var dio []LetvaProfila
	zatvori := func() {
		if p := plohaGranica(dio, doseg, xOf, yOf); p != "" {
			dijelovi = append(dijelovi, p)
		}
		dio = nil
	}
	for _, l := range letve {
		if l.Akumulacija {
			continue
		}
		if _, ima := l.Granice[doseg]; ima {
			dio = append(dio, l)
		} else if !l.Usce {
			zatvori()
		}
	}
	zatvori()
	return strings.Join(dijelovi, " ")
}

// plohaGranica gradi pojas između donje i gornje granice prognoze: gornjim
// rubom naprijed, donjim natrag, oba glatka kao i crta. Letva bez granica se
// preskače, kao i u crti.
func plohaGranica(letve []LetvaProfila, doseg int, xOf, yOf func(float64) float64) string {
	var gornji, donji [][2]float64
	pravih := 0
	for _, l := range letve {
		g, ima := l.Granice[doseg]
		if !ima || l.Akumulacija {
			continue
		}
		gornji = append(gornji, [2]float64{xOf(l.Rkm), yOf(g[1] - l.UobicajenoCm)})
		donji = append(donji, [2]float64{xOf(l.Rkm), yOf(g[0] - l.UobicajenoCm)})
		if !l.Usce {
			pravih++
		}
	}
	if pravih < 2 {
		return ""
	}
	for i, j := 0, len(donji)-1; i < j; i, j = i+1, j-1 {
		donji[i], donji[j] = donji[j], donji[i]
	}
	return krivulja(gornji) + " L" + strings.TrimPrefix(krivulja(donji), "M") + " Z"
}

// krivulja provlači glatku krivulju kroz zadane točke: centripetalni
// Catmull–Rom pretvoren u kubične Bézierove lukove. Centripetalna inačica ne
// pravi petlje ni izbočine između udaljenih točaka, a letve stoje neravnomjerno
// — Sotin, Mohovo i Ilok na dvadeset kilometara, Aljmaš i Batina na četrdeset
// pet. Crta i dalje prolazi točno kroz svaku letvu; između njih samo kaže da se
// voda ne lomi.
func krivulja(t [][2]float64) string {
	if len(t) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "M%.1f %.1f", t[0][0], t[0][1])
	if len(t) == 1 {
		return b.String()
	}
	if len(t) == 2 {
		fmt.Fprintf(&b, " L%.1f %.1f", t[1][0], t[1][1])
		return b.String()
	}
	udalj := func(a, c [2]float64) float64 {
		return math.Sqrt(math.Hypot(c[0]-a[0], c[1]-a[1])) // α = 0,5: korijen udaljenosti
	}
	for i := 0; i+1 < len(t); i++ {
		p1, p2 := t[i], t[i+1]
		p0, p3 := p1, p2
		if i > 0 {
			p0 = t[i-1]
		}
		if i+2 < len(t) {
			p3 = t[i+2]
		}
		d1, d2, d3 := udalj(p0, p1), udalj(p1, p2), udalj(p2, p3)
		var b1, b2 [2]float64
		for k := 0; k < 2; k++ {
			if d1 < 1e-9 {
				b1[k] = p1[k]
			} else {
				b1[k] = (p2[k]*d1*d1 - p0[k]*d2*d2 + p1[k]*(2*d1*d1+3*d1*d2+d2*d2)) / (3 * d1 * (d1 + d2))
			}
			if d3 < 1e-9 {
				b2[k] = p2[k]
			} else {
				b2[k] = (p1[k]*d3*d3 - p3[k]*d2*d2 + p2[k]*(2*d3*d3+3*d3*d2+d2*d2)) / (3 * d3 * (d3 + d2))
			}
		}
		fmt.Fprintf(&b, " C%.1f %.1f %.1f %.1f %.1f %.1f", b1[0], b1[1], b2[0], b2[1], p2[0], p2[1])
	}
	return b.String()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
