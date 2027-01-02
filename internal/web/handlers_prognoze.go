package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gocop/internal/hydro"
	"gocop/internal/javnivodostaji"
	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Odjeljak za prognoze. Jedna stranica za cijeli sliv, složena kako voda teče —
// uzvodne letve prije nizvodnih, a ne po abecedi. Uz svaku vrijednost stoji
// raspon unutar kojeg se očekuje da ostane, a ondje gdje prognoza ne pobjeđuje
// postojanost to i piše: prognoza koja ne zna više od "bit će kao i sad" nije
// prognoza nego trošak.

// Dosezi su vremena koja se na pregledu pokazuju. Dalje od toga prognoza i
// dalje postoji, ali se na jednom retku ne da čitati.
var DoseziPregleda = []int{6, 12, 24, 48, 72}

// BliziDosezi su satni stupci pregleda prije stupaca po danima.
var BliziDosezi = []int{6, 12}

type PrognozeHandler struct {
	kisa     func() KisaSlivovaFunc // kiša po slivovima, za sažetak izvoza; nil kad je nema
	tmpl     *template.Template
	citac    func() *CitacPrognoza
	stations *service.StationService
	users    *service.UserService    // zaglavlje i potpisnici izvoza
	readings *service.ReadingService // mjerenja unatrag, za mjerilo uzdužnog profila
	sito     func() SitoOcitanja     // očitanja koja prognoza ne uzima; nil bez provjere
	// sitoIzvoza prosije očitanja za izmjereno u izvozu izdanja i čeka da
	// se svojstva letve nauče; nil bez provjere
	sitoIzvoza func() SitoIzvoza
	// prosijana pamti zadnji odgovor sita po letvi (SitoVrijedi)
	prosijana zapamcenoSito
	// stanjeSita opisuje ručne oznake kvara i čekanje letve; nil kad ih
	// stranica ne gleda
	stanjeSita StanjeSita

	watercourses *service.WatercourseService // geometrija tokova, za ušća na profilu

	arhiva     func() *repository.ArhivaRepository // uobičajena voda letvi na profilu
	uobicajena uobicajenaVoda
	mjesecna   mjesecnaVoda
	godisnji   godisnjiVodostaji // list „Godišnje” u izvozu

	javni func() *javnivodostaji.Uvoznik // krug preuzimanja, za gumb „Generiraj”

	podaciDir func() string // mapa s datotekama provjere unatrag, za preuzimanje

	metodaTmpl   *template.Template // stranica „O prognozi”
	postavkeTmpl *template.Template // stranica „Postavke prognoze”
	modelTmpl    *template.Template // stranica „Model prognoze”
	racunTmpl    *template.Template // stranica „Slaganje računa”
	urednik      UrednikModela      // sprema nacrte računa; nil kad baze prognoza nema
	// parObale daje letvu s druge obale; nil je prognoza.DrugaObala, a
	// testovi zadaju izmišljeni par
	parObale func(string) (string, bool)
	greske   dnevnikGresaka // greške čitanja koje se ponavljaju dok kvar traje
	// slivoviRegistra daje međuslivove registra za izbor kiše u dnevnom modelu
	slivoviRegistra func(context.Context) []models.Sliv
	// kisomjeriRegistra daje kišomjere registra za izbor kiše jednog kišomjera
	kisomjeriRegistra func(context.Context) []models.Kisomjer

	pricuvno func(ctx context.Context) (prognoza.PricuvniPodaci, bool) // pričuvni Excel

	opcije         func(ctx context.Context) (models.Opcije, error) // način prikaza (satni, dnevni, kombinacija)
	izmijeniOpcije func(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error

	napomena       func(ctx context.Context) string // napomena administratora na vrhu stranice
	spremiNapomenu func(ctx context.Context, p *models.UserPermissions, tekst string) error
	// sezona leda (Postavke prognoze › Led), opća postavka cijele mreže
	sezonaLeda       func(ctx context.Context) led.Sezona
	spremiSezonuLeda func(ctx context.Context, p *models.UserPermissions, s led.Sezona) error
	nedostaju        zapamcenoNedostaju // popis podataka koji ne stižu

	// Priprema modela (namještanje lanca, promašaji, ponovno izdavanje).
	priprema     PripremaModela
	pripremaRadi func() bool
	poslovi      *poslovi.Registar
	tmplPosao    *template.Template
	// tjedna je stanje tjedne pripreme lanca; nil dok ga program ne postavi
	tjedna func() *StanjeTjedne
	// cuvaniDani daje dane označene rukom (Ranija prognoza); nil ili nil
	// repozitorij bez glavne baze
	cuvaniDani func() *repository.CuvaniDaniRepository
}

// SetUsers daje izvozu sektore i osobe za zaglavlje i potpise.
func (h *PrognozeHandler) SetUsers(u *service.UserService) { h.users = u }

// SetReadings daje profilu mjerenja unatrag, da val koji je upravo prošao stane u mjerilo crteža.
func (h *PrognozeHandler) SetReadings(r *service.ReadingService) { h.readings = r }

// SetJavniUvoz daje stranici krug preuzimanja vodostaja, da ga dežurni može
// pokrenuti gumbom; traži se pri svakom pozivu jer se uvoznik veže poslije ruta.
func (h *PrognozeHandler) SetJavniUvoz(u func() *javnivodostaji.Uvoznik) { h.javni = u }

// SetWatercourses daje profilu registar vodotoka s geometrijom, za ušća.
func (h *PrognozeHandler) SetWatercourses(w *service.WatercourseService) { h.watercourses = w }

// SetMetoda daje predložak stranice „O prognozi”.
func (h *PrognozeHandler) SetMetoda(t *template.Template) { h.metodaTmpl = t }

func NewPrognozeHandler(tmpl *template.Template, citac func() *CitacPrognoza,
	stations *service.StationService) *PrognozeHandler {
	return &PrognozeHandler{tmpl: tmpl, citac: citac, stations: stations}
}

// VrijednostPrognoze je jedna brojka na pregledu, u obje veličine. Vodostaj je
// glavni jer se u obrani čita on; protok stoji ispod, sitnije. Ondje gdje
// krivulje nema, druge veličine nema ni na pregledu.
type VrijednostPrognoze struct {
	CmV, QV  *float64 // iste vrijednosti kao broj, za izvoz
	DosegH   int
	Ima      bool
	Cm       string
	CmRaspon string
	Q        string
	QRaspon  string
	Slabija  bool // na tom dosegu postojanost je bolja
	Oznaka   OznakaModela
	// Razina je stadij obrane vrijednosti, a Moguce stadij gornje granice
	// raspona kad je viši; isto kao u danima (CelijaDana).
	Razina, Moguce string
}

// LetvaPrognoze je jedan redak pregleda.
type LetvaPrognoze struct {
	Kod, Naziv      string
	Voda            string
	Stacionaza      string
	Racuna          string // u čemu model radi; druga veličina dolazi iz krivulje
	Vrh             bool   // vrh lanca: stoji samo mjerenje, prognoze nema
	URL             string
	SadaCm          string
	SadaJed         string // jedinica uz SadaCm kad nije cm (razina akumulacije: m n. m.)
	SadaQ           string
	SadaCmV, SadaQV *float64
	Vrijednosti     []VrijednostPrognoze
	Doseg           int  // dokle prognoza ide, u satima
	Ulaz            bool // ulaz dnevne prognoze: stoji samo mjerenje
	Pregledna       bool // u model ne ulazi, stoji radi pregleda
	Ulazi           []string
	ImaTermina      bool   // ima ijednu prognozu, svoju ili tuđu
	TudiVrh         bool   // vrh koji je u tom izdanju išao po tuđoj prognozi: izdanja do 22. 10. 2026. ili izdavač na starijoj inačici
	OperaterVrh     bool   // vrh lanca kojemu budućnost daje model ispuštanja elektrane
	NasVrh          bool   // vrh lanca koji dalje ide po našem dnevnom modelu
	DnevniOpis      string // letva koju prognozira samo dnevni model: iz čega
	Dani            []CelijaDana
	Nepovezana      string // poruka kad letva nije povezana sa živom vodom, pa prognoze nema
	Rezerva         string // poruka kad se letva računa iz rezervnih ulaza
	Preneseno       string // srpska letva: odakle je prognoza prenesena i koliko odnos drži
	Unatrag         string // Nagybajcs: dalje od dosega lanca računato unatrag iz nizvodne letve
	Upozorenje      string // zašto je prognoza letve u ovom izdanju upitna
	// TudjiSektor je „sektor A” uz letvu koju odabrani sektor samo prati, da
	// se njezin stupanj ne čita kao obrana u tom sektoru (Odluke 5. 11. 2026.)
	TudjiSektor string
	Pragovi     []PragKartice
	// KrajnostiNeCitaju je rečenica umjesto MAX i MIN kad se ne daju
	// pročitati (krajnostiZaKarticu)
	KrajnostiNeCitaju string
	Prelazak          *Prelazak // prvi termin u kojem prognoza prelazi prag
	// Najniži i najviši zabilježeni vodostaj kao brojevi, za sažetak izvoza
	KrajMin, KrajMax *Krajnost
	// ZadnjeMjerenje stoji umjesto „sada” letvi iz zapisa modela koja u satu
	// izdanja nije izmjerena: računat broj ne smije izgledati kao mjerenje.
	ZadnjeMjerenje string
	// SadaIzmjereno i SadaIzracunato stoje uz „sada” letve koja u satu
	// izdanja nije izmjerena: kad je izmjereno ono što piše i koliko je za
	// sat izdanja izračunato (opisiSada). SadaPolazisteV je vodostaj od
	// kojeg je prognoza krenula kad ga nijedno očitanje iz sata izdanja ne
	// potvrđuje (PregledLetve.Polaziste).
	SadaIzmjereno, SadaIzracunato string
	SadaPolazisteV                *float64
	// SadaBezMjerenja i SadaRazlog su dva retka uz „sada” kad je ondje broj
	// lanca jer letva nema mjerenja (bezMjerenjaNatpis); SadaRazlogDugi je
	// isti razlog cijelom rečenicom, za izvoz.
	SadaBezMjerenja string
	SadaRazlog      string
	SadaRazlogDugi  string
	// SadaPolaziOdKvara je razlog kad je u „sada” mjerenje, a lanac je
	// krenuo od očitanja uređaja u kvaru (PregledLetve.PolaziOdKvara)
	SadaPolaziOdKvara string
	// SadaUredjaj je rečenica uz ručno očitanje u „sada” kad se mjerni
	// uređaj s njim ne slaže (PregledLetve.UredjajNeSlaze)
	SadaUredjaj string
	// SadaStanjeUredjaja kaže zašto prognoza vrijednosti mjernog uređaja ne
	// uzima, npr. da je u kvaru (PregledLetve.StanjeUredjaja)
	SadaStanjeUredjaja string
	// SadaOblacic i SadaIzracunatoOblacic su oblačići uz te natpise
	// (bezMjerenjaOblacic, izracunatoOblacic).
	SadaOblacic, SadaIzracunatoOblacic string
	// Odvojena: letva pripada računu iz zapisa modela. Svoje Ulazi pokazuje samo
	// na kartici, a poredak glavnih letvi po njima se ne mijenja (ulaziLanca).
	Odvojena bool
}

// ImaNasuPrognozu javlja prikazuje li kartica letve ijednu vrijednost naše
// prognoze, pa gumb grafa zna kad graf bez prognoze znači obrisano izdanje.
func (l LetvaPrognoze) ImaNasuPrognozu() bool {
	for _, v := range l.Vrijednosti {
		if v.Ima {
			return true
		}
	}
	for _, d := range l.Dani {
		if d.Cm != "" {
			return true
		}
	}
	return false
}

// ulaziLanca su ulazi po kojima se slažu letve: letva iz zapisa modela nikad ne
// pomiče glavne, iako ih čita.
func (l LetvaPrognoze) ulaziLanca() []string {
	if l.Odvojena {
		return nil
	}
	return l.Ulazi
}

// prefiksiRezerve su izbori uz satni lanac letve: dnevni model, druga obala
// i susjedi, redom kojim ih kartica piše
var prefiksiRezerve = []string{"dnevni:", "zamjena:", "rekonstrukcija:"}

// opisIzbora je redak „rezerva” na kartici letve: iz koje je inačice računa
// letva u izdanju uzeta (satni lanac, dnevni model, druga obala, susjedi) i
// kako je dobila budućnost kao vrh lanca; prazno kad je sve iz glavne.
func opisIzbora(izbor map[string]prognoza.Izbor, kod string, postaje map[string]models.Station) string {
	var out string
	dodaj := func(s string) {
		if out != "" {
			out += " "
		}
		out += s
	}
	for _, kljuc := range append([]string{""}, prefiksiRezerve...) {
		if iz, ima := izbor[kljuc+kod]; ima {
			dodaj(opisRezerve(iz.Opis, postaje))
		}
	}
	if iz, ima := izbor["vrh:"+kod]; ima {
		dodaj(iz.Opis)
	}
	return out
}

// opisPrenesenog piše za karticu odakle je srpskoj letvi prenesena prognoza:
// zapis izbora je „izvori|rasap|dana|pomak".
func opisPrenesenog(zapis string, postaje map[string]models.Station) string {
	d := strings.Split(zapis, "|")
	if len(d) != 4 {
		return "prognoza prenesena s naše"
	}
	var imena []string
	for _, kod := range strings.Split(d[0], ",") {
		ime := kod
		if st, ima := postaje[kod]; ima {
			ime, _ = imeIDrzava(st.Name)
		}
		imena = append(imena, akuzativ(ime))
	}
	rasap, _ := strconv.ParseFloat(d[1], 64)
	dana, _ := strconv.Atoi(d[2])
	pomak, _ := strconv.ParseFloat(d[3], 64)
	s := fmt.Sprintf("prognoza prenesena s naše za %s · odnos ±%s cm (%s %s)", strings.Join(imena, " i "),
		brojHRf(rasap, 0), brojHRf(float64(dana), 0), models.UzBrojHR(dana, "dan", "dana", "dana"))
	if pomak != 0 {
		s += fmt.Sprintf(" · pomak na startu %+.0f cm", pomak)
	}
	return s
}

// opisUnatrag je rečenica uz letvu kojoj je prognoza dalje od dosega lanca
// računata unatrag iz nizvodne letve (prognoza.UnatragLetve), npr. „Dalje od
// 10 h računato iz naše prognoze Komároma (voda do njega putuje 5 h); dnevni
// vodostaji dviju letava obično se razilaze do 16 cm.” (Odluke (9. 12.
// 2026.)). Prazna je kad nije.
func opisUnatrag(izbor map[string]prognoza.Izbor, kod string, postaje map[string]models.Station) string {
	iz, ima := izbor[prognoza.KljucUnatrag+kod]
	if !ima || iz.Inacica <= 0 {
		return ""
	}
	d := strings.Split(iz.Opis, "|")
	if len(d) != 6 {
		return "Dalje od lanca računato iz naše prognoze nizvodne letve."
	}
	ime := d[0]
	if st, ima := postaje[d[0]]; ima {
		ime, _ = imeIDrzava(st.Name)
	}
	tekst := fmt.Sprintf("Dalje od %s h računato iz naše prognoze %s (voda do njega putuje %s h)", d[4], genitivLetve(ime), d[5])
	rasap, err := strconv.ParseFloat(d[1], 64)
	if err != nil {
		return tekst + "."
	}
	return tekst + "; dnevni vodostaji dviju letava obično se razilaze do " + brojHRf(rasap, 0) + " cm."
}

// genitivLetve: imena na -a mijenjaju nastavak (Batina → Batine), imena na
// suglasnik ga dobivaju (Komárom → Komároma), ostala ostaju.
func genitivLetve(ime string) string {
	switch r, _ := utf8.DecodeLastRuneInString(ime); {
	case r == 'a':
		return strings.TrimSuffix(ime, "a") + "e"
	case unicode.IsLetter(r) && !strings.ContainsRune("eiouáéíóúőű", unicode.ToLower(r)):
		return ime + "a"
	}
	return ime
}

// PragKartice je pločica praga na kartici prognoze, ista kao na stranici
// letve: da se uz prognozu odmah vidi koliko je voda od kojeg stupnja obrane.
type PragKartice struct {
	Oznaka, Klasa, Vrijednost, Naslov string
}

// pragoviKartice su pragovi letve iz registra, redom P, R, I, IS i MAX, pa
// najniži izmjereni vodostaj iz arhive (MIN). MAX je iz registra, gdje je
// dokumentiran; letva bez njega (Kotoriba) dobiva najviši izmjereni iz
// arhive. Prag koji letva nema ne dobiva pločicu.
func pragoviKartice(st models.Station, min, max *Krajnost) []PragKartice {
	var out []PragKartice
	for _, p := range []struct {
		oznaka, klasa, naslov string
		prag                  models.Threshold
	}{
		{"P", "prep", "pripremno stanje", st.Prep},
		{"R", "regular", "redovna obrana", st.Regular},
		{"I", "emerg", "izvanredna obrana", st.Emergency},
		{"IS", "crit", "izvanredno stanje", st.State},
		{"MAX", "record", "najviši zabilježeni vodostaj", st.Record},
	} {
		if p.prag.IsUsable() {
			out = append(out, PragKartice{p.oznaka, p.klasa, p.prag.Label(), p.naslov})
		}
	}
	if !st.Record.IsUsable() && max != nil {
		out = append(out, PragKartice{"MAX", "record", max.Label(), max.Naslov()})
	}
	if min != nil {
		out = append(out, PragKartice{"MIN", "min", min.Label(), min.Naslov()})
	}
	return out
}

// TudaCelija je tuđa prognoza u ćeliji dana: mađarska, srpska ili austrijska.
type TudaCelija struct {
	CmV                   float64
	Oznaka, Klasa, Naslov string
	Cm, Raspon            string
	// Za je obližnja letva za koju je prognoza izdana, kad je ova
	// preračunata; u izvoz i u usporedbe takva ne ide.
	Za string
}

// tudiIzvor je služba čija se prognoza stavlja uz našu. Na graf letve ide samo
// ona koja ima naziv crte (naGrafu); ostale su samo u tablici.
type tudiIzvor struct{ izvor, oznaka, klasa, naslov, naGrafu string }

// tudiIzvori su tuđe prognoze koje se na pregledu stavljaju uz naše.
var tudiIzvori = []tudiIzvor{
	{prognoza.Podrijetlo, "HU", "hu", "Mađarska prognoza (hydroinfo.hu) za isti termin", "mađarska"},
	{prognoza.PodrijetloHidmet, "RS", klasaSrpske, "Srpska prognoza (hidmet.gov.rs) za isti termin", "srpska"},
	{prognoza.PodrijetloNOEL, "AT", "at", "Austrijska prognoza (noel.gv.at, Donja Austrija) za isti termin", ""},
}

// CelijaDana je jedan dan pregleda, za 07 h — termin u kojem prognozu daju i
// Mađari i uredska tablica. Vrijednost je iz satnog lanca ili iz dnevnog
// modela, već prema tome koji je na tom danu za tu letvu provjerom točniji;
// ispod stoji mađarska prognoza za isti termin, gdje je imaju.
type CelijaDana struct {
	CmV, QV    *float64 // iste vrijednosti kao broj, za izvoz
	Naslov     string   // dan u tjednu i datum
	Termin     string   // oznaka termina (1 … 6), kao čip profila: ?dan=
	Cm, Raspon string
	Q, QRaspon string       // protok, gdje letva ima krivulju
	Tude       []TudaCelija // tuđe prognoze za isti termin, svaka svojom bojom
	Dnevna     bool         // vrijednost daje dnevni model
	// IzSatne: dan bi davao dnevni model, ali ga u ovom izdanju nema, pa
	// stoji satna; BezDnevne: dnevne nema, a satna do dana ne seže.
	IzSatne, BezDnevne bool
	// DnevneNeprocitane: dnevne se nisu dale pročitati, pa se ne zna ima li
	// ih izdanje.
	DnevneNeprocitane bool
	// IzSusjeda: letva nema dnevni model, pa dan daju susjedi s njim
	// (prognoze_susjedi.go).
	IzSusjeda bool
	// Kombinacija: dan je satni lanac i dnevni model zajedno (ugađanje,
	// prognoza.UgadjanjeLetve).
	Kombinacija    bool
	Slabija        bool
	Razina, Moguce string
	// doseg je dokle prognoza letve ide, u satima: kaže zašto je dan prazan
	doseg int
}

// ZastoPrazno je naslov crtice dana bez vrijednosti: zašto prognoze nema.
// Objašnjenje stoji i u „Kako čitati karticu”, ali dežurni gleda crticu.
func (c CelijaDana) ZastoPrazno() string {
	doseg := ""
	if c.doseg > 0 {
		doseg = " (+" + strconv.Itoa(c.doseg) + " h)"
	}
	switch {
	case c.BezDnevne && c.DnevneNeprocitane:
		return "Dnevna prognoza trenutačno se ne da pročitati, a satna ne seže do ovog dana" + doseg
	case c.BezDnevne:
		return "Dnevne prognoze u ovom izdanju nema, a satna ne seže do ovog dana" + doseg
	case c.doseg > 0:
		return "Prognoza ove letve ne seže do ovog dana" + doseg
	}
	return "Za ovaj dan prognoze nema"
}

// OznakaModela je slovo uz vrijednost prognoze koje kaže iz čega je (Odluke
// (22. 10. 2026.)): s satni lanac, d dnevni model, ds oboje zajedno, p
// susjedi. Upozorenje je satna koja stoji jer dnevne u izdanju nema.
type OznakaModela struct {
	Tekst, Naslov string
	Upozorenje    bool
}

// Oznaka je slovo uz vrijednost dana.
func (c CelijaDana) Oznaka() OznakaModela {
	switch {
	case c.Cm == "":
		return OznakaModela{}
	case c.Kombinacija:
		return oznakaKombinacije
	case c.Dnevna:
		return oznakaDnevnog
	case c.IzSusjeda:
		return oznakaSusjeda
	case c.IzSatne && c.DnevneNeprocitane:
		return oznakaBezProcitaneDnevne
	case c.IzSatne:
		return oznakaBezDnevne
	}
	return oznakaSatnog
}

var (
	oznakaSatnog      = OznakaModela{Tekst: "s", Naslov: "iz satnog lanca"}
	oznakaDnevnog     = OznakaModela{Tekst: "d", Naslov: "iz dnevnog modela"}
	oznakaKombinacije = OznakaModela{Tekst: "ds", Naslov: "satni lanac i dnevni model zajedno"}
	oznakaSusjeda     = OznakaModela{Tekst: "p", Naslov: "iz susjednih letvi s dnevnim modelom; raspon je procijenjen iz susjeda"}
	oznakaBezDnevne   = OznakaModela{Tekst: "s", Upozorenje: true,
		Naslov: "samo satna prognoza; dnevna ovaj put nije izračunata, pa je ovaj dan manje pouzdan"}
	oznakaBezProcitaneDnevne = OznakaModela{Tekst: "s", Upozorenje: true,
		Naslov: "samo satna prognoza; dnevna se trenutačno ne da pročitati, pa je ovaj dan manje pouzdan"}
)

// Model kaže koji je model dao vrijednost dana, za skriveni redak izvoza.
func (c CelijaDana) Model() string {
	switch {
	case c.BezDnevne:
		return "nema " + c.zastoBezDnevnog()
	case c.CmV == nil:
		return ""
	case c.Dnevna:
		return "dnevni"
	case c.IzSatne:
		return "satni " + c.zastoBezDnevnog()
	case c.IzSusjeda:
		return "iz susjeda"
	case c.Kombinacija:
		return "satni i dnevni"
	}
	return "satni"
}

// zastoBezDnevnog kaže u skrivenom retku izvoza zašto dan nije iz dnevnog
// modela: nije izdan ili se nije dao pročitati.
func (c CelijaDana) zastoBezDnevnog() string {
	if c.DnevneNeprocitane {
		return "(dnevni nije pročitan)"
	}
	return "(dnevni nije izdan)"
}

// ocekujeDnevnu javlja bi li letva u izdanju imala dnevnu prognozu: cilj
// dnevnog modela ili srpska letva kojoj se dnevna prenosi s ciljeva.
func ocekujeDnevnu(letva string) bool {
	if jeDnevniCilj(letva) {
		return true
	}
	for _, p := range prognoza.PreneseneLetve {
		if p.Letva == letva {
			return !slices.ContainsFunc(p.Izvori, func(l string) bool { return !jeDnevniCilj(l) })
		}
	}
	return false
}

// nemaDnevne javlja da letva u izdanju nema dnevne, a inače bi je imala.
func nemaDnevne(letva string, dnevne []prognoza.DnevnaIzdana) bool {
	return len(dnevne) == 0 && ocekujeDnevnu(letva)
}

// zamjenaDnevne kaže kako stoji dan letve kojoj dnevne nema (bez): od dana
// od kojeg bi ga davao dnevni model stoji satna (izSatne), a dan do kojeg
// satna ne seže ostaje prazan, iako bi ga inače dala dnevna.
func zamjenaDnevne(bez, imaSatni bool, dan, odDana int) (izSatne, prazno bool) {
	return bez && imaSatni && odDana > 0 && dan >= odDana, bez && !imaSatni
}

type PrognozePageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner

	Izdano      string
	IzdaoCvor   string // čvor koji je izdao, kad je izdanje stiglo razmjenom
	IzdanoSat   int64  // sat izdanja od epohe
	Oborina     string // je li dnevni model računao s kišom, i zašto ne
	BezKise     bool
	Nema        bool
	NeProcitano bool   // baza prognoza nije se dala pročitati (za razliku od prazne)
	PonovnoURL  string // adresa gumba „Pokušaj ponovno” pri grešci čitanja
	Razlog      string
	// BezDnevnih kaže da se dnevne prognoze izdanja ne daju pročitati, pa su
	// pokazane samo satne; prazno kad su pročitane.
	BezDnevnih string
	// BezDijelova kaže koji se prateći dijelovi izdanja (tuđe prognoze,
	// podaci o rezervama i kiši) trenutačno ne daju pročitati.
	BezDijelova string
	Udio        int
	Dosezi      []int
	Letve       []LetvaPrognoze
	Profili     []*UzduzniProfil
	BezProfila  string // zašto profila nema, kad ga nema
	// Termini su čipovi iznad profila (sada, +12 h, dani); Termin je
	// odabrani, iz adrese (?dan=), istaknut na profilu i u karticama letvi.
	Termini []TerminProfila
	Termin  TerminProfila

	Bliski   []int
	Dani     []string // naslovi stupaca po danima
	ImaTudih bool
	Tablice  []TablicaPrognoza
	Izdaje   string // centar koji prognozu izdaje, npr. COP Osijek

	// Izbor je sektor pa vodotok (?sektor=B&vodotok=drava): stranica
	// pokazuje samo njegove letve i profil. Nil kad registra sektora nema.
	Izbor *IzborPrognoze

	// Upozorenja uz izdanje: otvorena, sklopljene napomene i zastarjelost
	Upozorenja, Napomene []UpozorenjeStranice
	Zastarjelo           string

	// Traka o podacima: napomena administratora i kojih podataka nema
	NapomenaPodataka string
	Nedostaju        []RedakNedostaju

	Ranije  RanijiIzvoz // izvoz ranijeg izdanja: odjeljak postavki i napomena izvoza
	Cuvanje CuvanjeDana // redak dana uz ranije izdanje i dani označeni rukom

	// Za izvoz: satni nizovi izdanja i registar letvi, iz kojih se crtaju
	// grafovi. Stranica ih ne prikazuje.
	pregled  []PregledLetve
	dnevne   map[string][]prognoza.DnevnaIzdana
	postajeM map[string]models.Station
	prikaz   map[string]nizPrikaza // niz po satu koji pokazuju i tablica i grafovi

	NacinPrikaza      string // koji model daje dane u tablici i na grafovima, opisno
	NacinNeprocitan   string // prikaz je zadani jer se spremljene opcije trenutačno ne daju pročitati
	Opcije            models.Opcije
	OpcijeNeprocitane bool                 // opće opcije se nisu dale pročitati, pa spremanje ostaje zaključano
	SmijeMijenjati    bool                 // može mijenjati način prikaza (uprava)
	SmijeNapomenu     bool                 // može upisati napomenu o podacima (globalni administrator)
	Snijeg            *KarticaSnijega      // kartica „Model snijega” postavki; nil bez baze prognoza
	Led               *KarticaLedaPostavki // kartica „Led” postavki: sezona prognoze leda

	MozeGenerirati bool // ima krug preuzimanja, pa gumb „Generiraj” ima što pokrenuti
	// SmijeGenerirati: ima krug preuzimanja, a osoba je dežurni ili
	// administrator, pa vidi gumb „Generiraj” (Odluke (30. 10. 2026.), 7)
	SmijeGenerirati bool
	MozePripremiti  bool   // globalni administrator na čvoru s arhivom: gumb „Pripremi model”
	Generira        bool   // krug upravo traje
	ZadnjiKrug      string // kad je zadnji krug prošao i što je donio
	Napredak        javnivodostaji.Napredak

	// Tjedna je blok „Tjedna priprema” uz pripremu modela; nil bez njega
	Tjedna *TjednaPripremaPrikaz
}

// TablicaPrognoza je jedna voda na pregledu, letve od uzvodne prema nizvodnoj.
type TablicaPrognoza struct {
	Naslov string
	Letve  []LetvaPrognoze
}

func (h *PrognozeHandler) ShowPrognoze(w http.ResponseWriter, r *http.Request) {
	data := h.podaciZahtjeva(r)
	suziStranicu(&data)
	h.trakaPodataka(r.Context(), &data)
	h.iscrtaj(w, data)
}

// podaciZahtjeva čita spremljeni način prikaza i slaže podatke pregleda;
// kad se opcije prikaza ne daju pročitati, koristi zadani i dodaje kratku
// poruku.
func (h *PrognozeHandler) podaciZahtjeva(r *http.Request) PrognozePageData {
	o, neprocitano := h.naciniSGreskom(r.Context())
	data := h.podaci(r, o.PrognozaPrikaz)
	if neprocitano {
		data.NacinNeprocitan = "Prikaz je zadani jer se spremljene opcije trenutačno ne daju pročitati."
	}
	return data
}

// ShowPostavke je stranica „Postavke prognoze”: generiranje i priprema modela,
// odvojeni od pregleda da ga ne produljuju, i izvoz ranije prognoze.
func (h *PrognozeHandler) ShowPostavke(w http.ResponseWriter, r *http.Request) {
	if h.postavkeTmpl == nil {
		http.NotFound(w, r)
		return
	}
	data := h.zaglavlje(r)
	data.Ranije = h.ranijiIzvoz(r)
	data.Cuvanje = h.cuvanjeDana(r, data.Ranije, data.Permissions)
	data.SmijeNapomenu = h.napomena != nil && data.Permissions != nil && data.Permissions.IsGlobalAdmin
	if !data.imaPostavke() {
		http.Redirect(w, r, "/prognoze", http.StatusSeeOther)
		return
	}
	data.Izdano, _ = h.zadnjeIzdanje()
	data.Tjedna = tjedniPrikaz(data.MozePripremiti, h.tjedna)
	h.ucitajOpcijePostavki(r.Context(), &data)
	data.Snijeg = h.karticaSnijega(r)
	data.Led = h.karticaLedaPostavki(r, data.Permissions)
	if data.SmijeNapomenu {
		data.NapomenaPodataka = h.napomena(r.Context())
	}
	if err := h.postavkeTmpl.ExecuteTemplate(w, "prognoze_postavke.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// imaPostavke javlja ima li osoba na Postavkama prognoze išta za raditi ili
// pročitati; inače se vodi na Prognoze.
func (d PrognozePageData) imaPostavke() bool {
	return d.MozeGenerirati || d.MozePripremiti || d.Ranije.Od != "" || d.Ranije.NeProcitano || d.SmijeNapomenu
}

// SetOpcije daje čitanje (s greškom) i izmjenu općih opcija, u kojima je i
// način prikaza prognoze. Izmjena mijenja samo polja ove stranice, a ostale
// opcije (Administracija › Opcije) ostavlja kakve jesu.
func (h *PrognozeHandler) SetOpcije(citaj func(ctx context.Context) (models.Opcije, error),
	izmijeni func(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error) {
	h.opcije, h.izmijeniOpcije = citaj, izmijeni
}

// citajOpcije čita opće opcije s greškom čitanja; bez izvora vraća zadane bez greške.
func (h *PrognozeHandler) citajOpcije(ctx context.Context) (models.Opcije, error) {
	if h.opcije == nil {
		return models.Opcije{}, nil
	}
	return h.opcije(ctx)
}

// ucitajOpcijePostavki čita opće opcije za Postavke prognoze; kad se ne daju
// pročitati, bilježi grešku u dnevnik i zaključava spremanje zadanog.
func (h *PrognozeHandler) ucitajOpcijePostavki(ctx context.Context, data *PrognozePageData) {
	o, err := h.citajOpcije(ctx)
	if err != nil {
		log.Printf("Postavke prognoze: opcije nisu pročitane: %v", err)
		data.OpcijeNeprocitane = true
		return // obrazac pokazuje zadano, ne napola pročitan zapis
	}
	data.Opcije = o
	data.SmijeMijenjati = h.izmijeniOpcije != nil && data.Permissions != nil && data.Permissions.IsGlobalAdmin
}

// naciniSGreskom vraća način prikaza i javlja kad se spremljene opcije
// trenutačno ne daju pročitati; pri grešci bilježi uzrok u dnevnik i vraća
// zadani način prikaza.
func (h *PrognozeHandler) naciniSGreskom(ctx context.Context) (models.Opcije, bool) {
	o, err := h.citajOpcije(ctx)
	if err != nil {
		h.greske.zapisi(time.Now(), "opcije", "prognoze: opcije prikaza nisu pročitane: %v", err)
		return models.Opcije{}, true
	}
	return o, false
}

// nacini vraća način prikaza za graf, tablicu i Excel; pri grešci čitanja
// bilježi uzrok u dnevnik i vraća zadani način prikaza.
func (h *PrognozeHandler) nacini(ctx context.Context) models.Opcije {
	o, _ := h.naciniSGreskom(ctx)
	return o
}

// zadnjaMjerenjaOdvojenih upisuje zadnje mjerenje s vremenom letvama iz zapisa
// modela koje u satu izdanja nisu izmjerene. Zadnje mjerenje je prosijano
// kao „sada”. Kad poslije njega postoji očitanje uređaja koje je sito
// izbacilo ili vidi u kvaru, uz njega piše zašto kasnije vrijednosti nisu
// uzete (opisUzKvar), a kad mjerenja nema, stoji samo taj razlog.
func (h *PrognozeHandler) zadnjaMjerenjaOdvojenih(ctx context.Context, opisane []LetvaPrognoze, letve []PregledLetve, postaje map[string]models.Station, izdano time.Time, u []prognoza.Upozorenje) {
	if h.readings == nil {
		return
	}
	for i := range opisane {
		st, ima := postaje[letve[i].Letva]
		if !ima || !letve[i].Odvojena || len(letve[i].Sada) > 0 {
			continue
		}
		opis, razlog := h.zadnjeMjerenjeIKvar(ctx, st, izdano)
		opisane[i].ZadnjeMjerenje = opisUzKvar(opis, razlog, imaIzbacenih(u, st.Code))
	}
}

// ZadnjeNeProvjereno stoji umjesto zadnjeg mjerenja kad se očitanja ili
// sito ne daju pročitati: kartica tada ne ostane prazna.
const ZadnjeNeProvjereno = "Zadnje mjerenje sad se ne da provjeriti."

// opisUzKvar dopuni opis zadnjeg mjerenja kad poslije njega ima vrijednosti
// mjernog uređaja koje nisu uzete, razlikujući čekanje ručnog očitanja, kvar
// i neprovjeren kvar istim riječima kao kartica letve s prognozom.
func opisUzKvar(opis, razlog string, napomena bool) string {
	if razlog == "" {
		return opis
	}
	if opis == "" {
		if razlog == BezMjerenjaNeProvjereno {
			return velikoSlovo(razlog) + "."
		}
		return velikoSlovo(razlog) + ", mjerenja nema."
	}
	switch razlog {
	case BezMjerenjaCekaRucno:
		return opis + ". Kasnije " + BezMjerenjaCekaRucno + "."
	case BezMjerenjaNeProvjereno:
		return opis + ". Kasnije vrijednosti mjernog uređaja sad se ne daju provjeriti."
	}
	if napomena {
		return opis + ". Kasnije vrijednosti mjernog uređaja nisu uzete, vidi napomene."
	}
	return opis + ". Kasnije vrijednosti mjernog uređaja nisu uzete."
}

// imaIzbacenih javlja ima li izdanje napomenu da je račun letvi izbacio
// neko očitanje.
func imaIzbacenih(u []prognoza.Upozorenje, letva string) bool {
	return slices.ContainsFunc(u, func(x prognoza.Upozorenje) bool {
		return x.Letva == letva && (x.Vrsta == prognoza.VrstaSkok || x.Vrsta == prognoza.VrstaKvarMjerila)
	})
}

// zadnjeMjerenje opisuje zadnje mjerenje letve do izdanja, npr. „Zadnje
// mjerenje: 120 cm, 6. 11. u 9 h”; prazno kad ga u zadnja dva tjedna nema.
func (h *PrognozeHandler) zadnjeMjerenje(ctx context.Context, st models.Station, izdano time.Time) string {
	opis, _ := h.zadnjeMjerenjeIKvar(ctx, st, izdano)
	return opis
}

// zadnjeMjerenjeIKvar je opis zadnjeg mjerenja (zadnjeMjerenje) i razlog
// (BezMjerenja*) kad poslije njega, ili bez njega, postoji očitanje uređaja
// koje sito izbacuje ili vidi u kvaru. Kao za „sada”, takvo očitanje nije
// mjerenje, a u satu s ručnim očitanjem bira se jedno, kao u lancu. Kad se
// sito ne da pročitati, opis to kaže (ZadnjeNeProvjereno).
func (h *PrognozeHandler) zadnjeMjerenjeIKvar(ctx context.Context, st models.Station, izdano time.Time) (opis, razlog string) {
	sva, p, err := h.ocitanjaISito(ctx, st, izdano.Add(-prognoza.Unatrag), izdano)
	if err != nil {
		return ZadnjeNeProvjereno, ""
	}
	zadnje := zadnjeSVodostajem(prosijano(prednostUSatuSRucnim(sva, p), p, izbacenoIliUKvaru))
	if kasnije := zadnjeIzbacenoPoslije(sva, p, zadnje); kasnije != nil {
		razlog = h.razlogIzbacenog(ctx, st, *kasnije, *p, izdano)
	}
	if zadnje == nil {
		return "", razlog
	}
	return fmt.Sprintf("Zadnje mjerenje: %s, %s", zadnje.VodostajTekst(), satUpozorenja(zadnje.MeasuredAt)), razlog
}

// zadnjeIzbacenoPoslije nalazi najkasnije automatsko očitanje s vodostajem
// koje je sito izbacilo ili vidi u kvaru, a novije je od zadnjeg prihvaćenog.
func zadnjeIzbacenoPoslije(sva []models.Reading, p *prognoza.Prosijano, zadnje *models.Reading) *models.Reading {
	if p == nil {
		return nil
	}
	var naj *models.Reading
	for i := range sva {
		rd := &sva[i]
		if jeIzbacenoUredjaja(*rd, *p) && novijeOd(rd.MeasuredAt, zadnje) && novijeOd(rd.MeasuredAt, naj) {
			naj = rd
		}
	}
	return naj
}

// jeIzbacenoUredjaja javlja je li rd automatsko očitanje s vodostajem koje
// sito izbacuje ili vidi u kvaru.
func jeIzbacenoUredjaja(rd models.Reading, p prognoza.Prosijano) bool {
	return rd.Source != models.ReadingSourceManual && rd.LevelCm != nil && izbacenoIliUKvaru(p, rd.MeasuredAt)
}

// novijeOd javlja je li t kasnije od očitanja ref (uvijek true kad je ref nil).
func novijeOd(t time.Time, ref *models.Reading) bool {
	return ref == nil || t.After(ref.MeasuredAt)
}

// razlogIzbacenog kaže zašto očitanje uređaja nije uzeto: čekanje ručnog
// očitanja, prepoznat kvar, ručna oznaka kvara ili neprovjeren kvar.
func (h *PrognozeHandler) razlogIzbacenog(ctx context.Context, st models.Station, x models.Reading, p prognoza.Prosijano, izdano time.Time) string {
	if !p.Izbaceno(x.MeasuredAt) {
		return BezMjerenjaKvar
	}
	c, err := h.readings.CekanjeRucnog(ctx, st.Code, izdano)
	if err != nil {
		h.greske.zapisi(time.Now(), "čekanje ručnog", "prognoze, zadnje mjerenje %s: čekanje ručnog se ne da pročitati: %v", st.Code, err)
		return BezMjerenjaNeProvjereno
	}
	if c.Ceka() && satOcitanjaWeb(x.MeasuredAt) >= satOcitanjaWeb(c.Od) {
		return BezMjerenjaCekaRucno
	}
	return BezMjerenjaKvar
}

// odDanaZa je od kojeg dana (1 = prvi) vrijednost daje dnevni model, po
// načinu prikaza i vodostaju letve sada; 0 znači nikad dok satni lanac seže.
func odDanaZa(letva, nacin string, l PregledLetve) int {
	switch nacin {
	case models.PrognozaSatni:
		return 0
	case models.PrognozaDnevni:
		if _, ima := prognoza.DnevnaOdDanaLetve(letva); ima || jeDnevniCilj(letva) {
			return 1
		}
		return 0
	}
	if prognoza.Ugadja(letva) {
		return 1 // dnevni model ulazi od 1. dana, zajedno sa satnim lancem
	}
	sada, ima := l.Sada["vodostaj"]
	vrh, imaVrh := satniVrh(l)
	return prognoza.DnevnaOdDanaZa(letva, sada, ima, vrh, imaVrh)
}

// satniVrh je najviši vodostaj satnog lanca u izdanju; lanac seže do 96 sati.
func satniVrh(l PregledLetve) (float64, bool) {
	vrh, ima := 0.0, false
	for _, v := range l.Satno {
		if !ima || v.Vrijednost > vrh {
			vrh, ima = v.Vrijednost, true
		}
	}
	return vrh, ima
}

// jeDnevniCilj javlja ima li letva dnevni model.
func jeDnevniCilj(letva string) bool {
	for _, c := range prognoza.CiljeviDnevnog() {
		if c.Letva == letva {
			return true
		}
	}
	return false
}

// valjanNacinPrognoze svodi vrijednost iz obrasca na jedan od poznatih načina prikaza.
func valjanNacinPrognoze(s string) string {
	if s == models.PrognozaSatni || s == models.PrognozaDnevni {
		return s
	}
	return models.PrognozaKombinacija
}

// SpremiPostavke sprema način prikaza prognoze (graf, tablica, Excel).
func (h *PrognozeHandler) SpremiPostavke(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if h.izmijeniOpcije == nil || perms == nil || !perms.IsGlobalAdmin {
		redirectWith(w, r, "/prognoze/postavke", "error", "Način prikaza mijenja globalni administrator.")
		return
	}
	err := h.izmijeniOpcije(r.Context(), perms, func(o *models.Opcije) {
		o.PrognozaPrikaz = valjanNacinPrognoze(r.FormValue("prognoza_prikaz"))
		o.PrognozaBezSusjeda = r.FormValue("prognoza_susjedi") != "1" // „samo satni lanac” šalje prazno
	})
	if err != nil {
		redirectWith(w, r, "/prognoze/postavke", "error", porukaNespremljenogPrikaza(err)) // poruka je na vrhu stranice, pa bez sidra
		return
	}
	redirectWith(w, r, "/prognoze/postavke#prikaz", "success", "Način prikaza prognoze je spremljen.")
}

// porukaNespremljenogPrikaza kaže zašto način prikaza nije spremljen, bez
// teksta baze: on ide u dnevnik programa.
func porukaNespremljenogPrikaza(err error) string {
	if errors.Is(err, service.ErrOpcijeNeprocitane) { // razlog je već u dnevniku
		return "Način prikaza nije spremljen jer se postavke trenutačno ne daju pročitati. Pokušaj ponovno malo kasnije."
	}
	log.Printf("Postavke prognoze: način prikaza nije spremljen: %v", err)
	return "Način prikaza nije spremljen. Pokušaj ponovno."
}

// SetPostavke daje predložak stranice „Postavke prognoze”.
func (h *PrognozeHandler) SetPostavke(t *template.Template) { h.postavkeTmpl = t }

// zaglavlje slaže ono što i pregled i postavke trebaju: korisnika, poruke i
// može li se generirati i pripremati model.
func (h *PrognozeHandler) zaglavlje(r *http.Request) PrognozePageData {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	data := PrognozePageData{
		CurrentUser: u, Permissions: perms,
		ActiveNav: "prognoze", ViewAsBanner: viewBanner(r),
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		Dosezi: DoseziPregleda, Udio: int(math.Round(prognoza.UdioURasponu * 100)),
	}
	if h.mozePripremiti() && perms != nil && perms.IsGlobalAdmin {
		data.MozePripremiti = true
	}
	if u := h.uvoznik(); u != nil {
		data.MozeGenerirati, data.Generira = true, u.UTijeku()
		data.SmijeGenerirati = perms.SmijeGeneriratiPrognozu()
		data.Napredak = u.Napredak()
		if k, ima := u.ZadnjiKrug(); ima {
			data.ZadnjiKrug = fmt.Sprintf("%s: %d %s, %d %s, %s",
				k.Kad.In(models.Zagreb).Format("2.1. u 15:04"), k.Letvi, models.UzBrojHR(k.Letvi, "letva", "letve", "letvi"),
				k.Novih, models.UzBrojHR(k.Novih, "novo očitanje", "nova očitanja", "novih očitanja"), trajanjeKruga(k.Trajanje))
		}
	}
	return data
}

// Poruke kad se prognoza ili samo njezin dnevni dio ne da pročitati.
const (
	porukaNeprocitanePrognoze = "Prognoza se trenutačno ne da pročitati. Pokušaj ponovno."
	porukaNeprocitanihDnevnih = "Dnevne prognoze trenutačno se ne daju pročitati, pa su pokazane samo satne. " +
		"Dani do kojih satna ne seže ostaju prazni."
)

// ucitajIzdanjeZaPrikaz čita satnu i dnevnu prognozu za stranicu i izvoz;
// razlikuje praznu bazu od greške čitanja i upisuje razlog u data. Kad se ne
// daju pročitati samo dnevne, satne se svejedno pokazuju, uz upozorenje: u
// obrani od poplava bolje su samo satne nego nikakva prognoza.
func (h *PrognozeHandler) ucitajIzdanjeZaPrikaz(c *CitacPrognoza, r *http.Request, data *PrognozePageData) (time.Time, []PregledLetve, map[string][]prognoza.DnevnaIzdana, bool) {
	if c == nil {
		data.Nema, data.Razlog = true, "Baza prognoza nije otvorena."
		return time.Time{}, nil, nil, false
	}
	izdano, letve, err := c.Pregled()
	if err != nil {
		h.greske.zapisi(time.Now(), "izdanje", "prognoze: čitanje izdanja: %v", err)
		data.Nema, data.NeProcitano, data.Razlog = true, true, porukaNeprocitanePrognoze
		data.PonovnoURL = r.URL.RequestURI()
		return time.Time{}, nil, nil, false
	}
	if len(letve) == 0 {
		data.Nema, data.Razlog = true, "Nijedna prognoza još nije izdana."
		return time.Time{}, nil, nil, false
	}
	dnevne, err := c.DnevnoZa(izdano)
	if err != nil {
		h.greske.zapisi(time.Now(), "dnevne", "prognoze: čitanje dnevnih prognoza: %v", err)
		data.BezDnevnih, data.PonovnoURL = porukaNeprocitanihDnevnih, r.URL.RequestURI()
	}
	return izdano, letve, dnevne, true
}

// oznaciNeprocitaneDnevne kaže svakom danu da se dnevne nisu dale pročitati,
// da uz njega ne piše kako ih u izdanju nema.
func oznaciNeprocitaneDnevne(data *PrognozePageData) {
	if data.BezDnevnih == "" {
		return
	}
	for i := range data.Letve {
		for k := range data.Letve[i].Dani {
			data.Letve[i].Dani[k].DnevneNeprocitane = true
		}
	}
}

// ucitajIzborZaPrikaz čita izbor rezervi i kiše izdanja; pri grešci čitanja
// bilježi uzrok u dnevnik i dodaje kratku poruku na stranicu.
func (h *PrognozeHandler) ucitajIzborZaPrikaz(c *CitacPrognoza, izdano time.Time, r *http.Request, data *PrognozePageData) map[string]prognoza.Izbor {
	izbor, err := c.Izbor(izdano)
	if err != nil {
		h.greske.zapisi(time.Now(), "izbor", "prognoze: čitanje rezervi i kiše: %v", err)
		dodajNeprocitaniDio(data, r, "podaci o rezervama i kiši")
		return nil
	}
	return izbor
}

// tudeIzdanja su tuđe prognoze uz jedno naše izdanje: izvor → letva → ciljni
// sat → vrijednost.
type tudeIzdanja map[string]map[string]map[int64]TudaVrijednost

// citajTude čita tuđe prognoze uz izdanje iz zadanih izvora, a našim letvama za
// koje ih služba ne izdaje dodaje one preračunate s obližnje letve
// (dodajPreracunate), samo zadanoj letvi ili svima kad je prazna. Isti put
// koriste tablica i graf letve, pa za isti sat pokazuju isti broj. Uzrok greške
// bilježi u dnevnik i vraća izvore koji se nisu dali pročitati.
func (h *PrognozeHandler) citajTude(ctx context.Context, c *CitacPrognoza, izdano time.Time, izvori []tudiIzvor,
	postaje map[string]models.Station, letva string) (tudeIzdanja, []tudiIzvor) {
	tude := tudeIzdanja{}
	var necitljivi []tudiIzvor
	for _, t := range izvori {
		m, err := c.Tude(t.izvor, izdano)
		if err == nil {
			err = h.dodajPreracunate(ctx, c, izdano, t.izvor, m, postaje, letva)
		}
		if err != nil {
			h.greske.zapisi(time.Now(), "tuđe prognoze", "prognoze: čitanje tuđih prognoza (%s): %v", t.oznaka, err)
			necitljivi = append(necitljivi, t)
		}
		tude[t.izvor] = m
	}
	return tude, necitljivi
}

// ucitajTudeZaPrikaz čita tuđe prognoze za sve izvore; pri grešci čitanja
// dodaje kratku poruku na stranicu bez skrivanja ostalih prognoza.
func (h *PrognozeHandler) ucitajTudeZaPrikaz(c *CitacPrognoza, izdano time.Time, r *http.Request, data *PrognozePageData,
	postaje map[string]models.Station) tudeIzdanja {
	tude, necitljivi := h.citajTude(r.Context(), c, izdano, tudiIzvori, postaje, "")
	if len(necitljivi) > 0 {
		dodajNeprocitaniDio(data, r, "tuđe prognoze")
	}
	return tude
}

// dodajNeprocitaniDio upisuje dio izdanja koji se trenutačno ne da pročitati
// u poruku na vrhu stranice i postavlja poveznicu za novi pokušaj.
func dodajNeprocitaniDio(data *PrognozePageData, r *http.Request, dio string) {
	if data.BezDijelova == "" {
		data.BezDijelova = "Trenutačno se ne daju pročitati: " + dio + "."
	} else {
		data.BezDijelova = strings.TrimSuffix(data.BezDijelova, ".") + ", " + dio + "."
	}
	data.PonovnoURL = r.URL.RequestURI()
}

// podaci slaže sve što pregled prognoza pokazuje; isto služi i izvozu.
// nacin bira model po danu (models.Prognoza…), isti za tablicu i grafove.
func (h *PrognozeHandler) podaci(r *http.Request, nacin string) PrognozePageData {
	data := h.zaglavlje(r)
	data.NacinPrikaza = models.NatpisNacinaPrognoze(nacin)
	c := h.citacZahtjeva(r)
	izdano, letve, dnevne, ok := h.ucitajIzdanjeZaPrikaz(c, r, &data)
	if !ok {
		return data
	}
	data.Izdano = izdano.In(models.Zagreb).Format("2.1.2006. u 15:04")
	data.IzdanoSat = izdano.Unix() / 3600
	data.IzdaoCvor = c.Izdavac()
	postaje := h.postaje(r.Context())
	h.sadaIzdanja(r.Context(), postaje, letve, c, izdano)
	data.Letve = h.opisiLetve(postaje, letve)
	opisiSada(data.Letve, letve, izdano)
	upozorenja, upozZapisano, upozErr := c.Upozorenja(izdano)
	h.zadnjaMjerenjaOdvojenih(r.Context(), data.Letve, letve, postaje, izdano, upozorenja)
	izbor := h.ucitajIzborZaPrikaz(c, izdano, r, &data)
	if iz, ima := izbor["oborina"]; ima {
		data.Oborina, data.BezKise = iz.Opis, iz.Inacica == 2
	}
	for i := range data.Letve {
		oznaciIzborom(&data.Letve[i], izbor, postaje)
	}
	data.Bliski = BliziDosezi
	tude := h.ucitajTudeZaPrikaz(c, izdano, r, &data, postaje)
	var ciljevi []int64
	data.Dani, ciljevi = daniPregleda(izdano)
	data.Termini = terminiProfila(data.Dani, ciljevi, data.IzdanoSat)
	data.Termin = odabraniTermin(data.Termini, r.URL.Query().Get("dan"))
	for i := range data.Letve {
		kod := data.Letve[i].Kod
		poIzvoru := map[string]map[int64]TudaVrijednost{}
		for izvor, sve := range tude {
			poIzvoru[izvor] = sve[kod]
		}
		data.Letve[i].Dani = celijeDana(kod, odDanaZa(kod, nacin, letve[i]), letve[i], ciljevi, dnevne[kod], poIzvoru, postaje[kod])
		for k := range data.Letve[i].Dani {
			d := &data.Letve[i].Dani[k]
			d.Naslov, d.Termin = data.Dani[k], oznakaDana(k)
			if len(d.Tude) > 0 {
				data.ImaTudih = true
			}
			if d.Cm != "" || len(d.Tude) > 0 {
				data.Letve[i].ImaTermina = true
			}
		}
		for _, v := range data.Letve[i].Vrijednosti {
			if v.Ima {
				data.Letve[i].ImaTermina = true
			}
		}
	}
	susjedi, srednjaci := h.susjediIzdanja(r.Context(), postaje, izdano)
	if susjedi {
		dopuniIzSusjeda(tablicaSusjeda{letve: data.Letve, pregled: letve, dnevne: dnevne, postaje: postaje, ciljevi: ciljevi},
			srednjaci, nacin == models.PrognozaSatni)
	}
	data.prikaz = prikazIzdanja(ulazPrikaza{pregled: letve, dnevne: dnevne, postaje: postaje, ciljevi: ciljevi,
		izdanoH: data.IzdanoSat, nacin: nacin, susjedi: susjedi, srednjak: srednjaci, krivulje: h.krivuljeSusjeda(r.Context())})
	celijeIzNiza(data.Letve, data.prikaz, ciljevi, data.IzdanoSat, postaje)
	satniStupci(data.Letve, data.prikaz, postaje)
	oznaciNeprocitaneDnevne(&data)
	oznaciPrelaske(data.Letve, postaje, ciljevi, data.IzdanoSat)
	primijeniUpozorenjaStranice(&data, upozorenja, upozZapisano, upozErr, izdano, sadZahtjeva(r), postaje)
	data.Tablice = poVodama(data.Letve, postaje)
	data.Izdaje = h.centar(data.CurrentUser)
	data.pregled, data.dnevne, data.postajeM = letve, dnevne, postaje
	data.Izbor = h.izborPrognoze(r, letveRedom(data.Tablice), postaje)
	var samo map[string]bool // letve izbora; nil crta sve vode
	if data.Izbor != nil {
		samo = skupKodova(data.Izbor.kodovi)
	}
	data.Profili = h.profiliIzdanja(r.Context(), postaje, letve, data.prikaz, izdano, sadZahtjeva(r), samo)
	for _, p := range data.Profili {
		p.Odabrano = data.Termin.Doseg
	}
	if len(data.Profili) == 0 {
		data.BezProfila = "Uzdužnog profila nema: treba barem dvije letve sa stacionažom, " +
			"kotom nule, jutarnjim očitanjem i nizom u arhivi."
	}
	return data
}

func (h *PrognozeHandler) uvoznik() *javnivodostaji.Uvoznik {
	if h.javni == nil {
		return nil
	}
	return h.javni()
}

func trajanjeKruga(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

// Generiraj pokreće cijeli krug rukom, kao što ga poslužitelj pokreće svaki
// sat: preuzme vodostaje svih povezanih letvi, tuđe prognoze, pa izračuna i
// zapiše našu — i kad je za taj sat već izdana. Krug ide u pozadini, jer traje i po minutu; stranica se sama
// osvježi kad prođe. Dok jedan krug traje, drugi se ne pokreće.
func (h *PrognozeHandler) Generiraj(w http.ResponseWriter, r *http.Request) {
	u := h.uvoznik()
	if u == nil {
		redirectWith(w, r, "/prognoze/postavke#generiraj", "error", "Preuzimanje vodostaja nije uključeno na ovom računalu.")
		return
	}
	if u.UTijeku() {
		redirectWith(w, r, "/prognoze/postavke#generiraj", "success", "Krug preuzimanja već traje.")
		return
	}
	go potrosnja.Radi(context.Background(), potrosnja.SatniKrugRucno, func(ctx context.Context) {
		ctx, otkazi := context.WithTimeout(prognoza.SIznova(ctx), 15*time.Minute)
		defer otkazi()
		u.PreuzmiSve(ctx)
	})
	redirectWith(w, r, "/prognoze/postavke#generiraj", "success", "Pokrenuto: preuzimanje vodostaja svih letvi, tuđih prognoza i izračun naše.")
}

// NapredakJSON daje stanje kruga koji traje, za traku napretka na stranici.
func (h *PrognozeHandler) NapredakJSON(w http.ResponseWriter, r *http.Request) {
	u := h.uvoznik()
	if u == nil {
		http.Error(w, "nema kruga preuzimanja", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(u.Napredak())
}

func (h *PrognozeHandler) iscrtaj(w http.ResponseWriter, data PrognozePageData) {
	if err := h.tmpl.ExecuteTemplate(w, "prognoze.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// opisiLetve dodaje ono što u bazi prognoza ne stoji: kako se letva zove, na
// kojoj je vodi i gdje joj je stranica.
func (h *PrognozeHandler) postaje(ctx context.Context) map[string]models.Station {
	popis := map[string]models.Station{}
	if h.stations == nil {
		return popis
	}
	if sve, err := h.stations.ListStations(ctx, "", "", "", false); err == nil {
		for _, st := range sve {
			popis[st.Code] = st
		}
	}
	return popis
}

// oznakeKartice su oznake kartice letve iz pregleda izdanja: što se računa,
// vrh, ulaz, pregledna i iz čega računa dnevni model. Izbor izdanja ih
// poslije mijenja (oznaciIzborom).
func oznakeKartice(l PregledLetve, dnevni string) LetvaPrognoze {
	ulaz := l.Racuna == "" && !l.UlazLanca && jeDnevniUlaz(l.Letva)
	pregledna := l.Racuna == "" && !l.UlazLanca && !ulaz && jePregledna(l.Letva)
	return LetvaPrognoze{Kod: l.Letva, Racuna: l.Racuna, Vrh: l.Racuna == "" && !ulaz && !pregledna,
		Ulaz: ulaz, Pregledna: pregledna, DnevniOpis: dnevni}
}

// dnevniOpis kaže iz čega dnevni model računa letvu; prazno kad je ne računa
func dnevniOpis(letva string, popis map[string]models.Station, zapisi map[string]prognoza.ZapisLetve) string {
	return cmp.Or(opisDnevnogCilja(letva, popis), opisDnevnogZapisa(zapisi[letva], popis))
}

// oznaciIzborom dopunjuje karticu izborom izdanja: rezerva, prenesena
// prognoza, račun unatrag i vrh koji dalje ide po modelu
func oznaciIzborom(red *LetvaPrognoze, izbor map[string]prognoza.Izbor, postaje map[string]models.Station) {
	kod := red.Kod
	red.Rezerva = opisIzbora(izbor, kod, postaje)
	if iz, ima := izbor["preneseno:"+kod]; ima {
		red.Preneseno = opisPrenesenog(iz.Opis, postaje)
		red.Pregledna = false // ima našu prognozu, nije više samo za pregled
	}
	red.Unatrag = opisUnatrag(izbor, kod, postaje)
	if iz, ima := izbor["vrh:"+kod]; ima {
		switch iz.Inacica {
		case 2:
			// tuđa prognoza ispred računa (izdanje do 22. 10. 2026.):
			// letva je ovaj put vrh
			red.TudiVrh, red.NasVrh, red.Racuna = true, false, ""
		case 3:
			red.OperaterVrh, red.NasVrh, red.TudiVrh = true, false, false
		default:
			red.NasVrh, red.TudiVrh = true, false
		}
	}
}

func (h *PrognozeHandler) opisiLetve(popis map[string]models.Station, letve []PregledLetve) []LetvaPrognoze {
	out := make([]LetvaPrognoze, 0, len(letve))
	kodovi := make([]string, 0, len(letve))
	for _, l := range letve {
		// Kartica elektrane (HE Varaždin, HE Dubrava) nosi istjecanje, a
		// razina akumulacije kotu nad morem: vodostaj letve im ne pripada.
		if st, ima := popis[l.Letva]; ima && !jeAkumulacija(st) && !strings.HasPrefix(l.Letva, "he-") {
			kodovi = append(kodovi, l.Letva)
		}
	}
	krajnosti, cekaju := h.krajnosti(append(kodovi, izvoriKrajnosti(kodovi)...))
	// Prenosi se samo letvi za koju je arhiva pročitana i nema vlastiti niz.
	dopuniPrenesenim(krajnosti, slices.DeleteFunc(slices.Clone(kodovi), func(kod string) bool { return cekaju[kod] }), popis)
	zapisi := h.zapisiModela()
	for _, l := range letve {
		sadaCm, imaSadaCm := l.Sada["vodostaj"]
		sadaQ, imaSadaQ := l.Sada["protok"]
		red := oznakeKartice(l, dnevniOpis(l.Letva, popis, zapisi))
		red.Naziv, red.Doseg = l.Letva, l.Doseg
		red.SadaCm, red.SadaQ, red.SadaJed = uVelicini(l.Sada, "vodostaj"), uVelicini(l.Sada, "protok"), jedinicaSada(l.Letva)
		red.Ulazi, red.Odvojena = l.Ulazi, l.Odvojena
		red.SadaCmV, red.SadaQV = ptr(sadaCm, imaSadaCm), ptr(sadaQ, imaSadaQ)
		if l.Nepovezana {
			red.Nepovezana = porukaNepovezane(l, popis)
		}
		if st, ima := popis[l.Letva]; ima {
			red.Naziv, red.Voda, red.Stacionaza = st.Name, st.Watercourse, st.Stationing
			red.URL = "/readings/station/" + st.ID.String()
			if !jeAkumulacija(st) { // razina akumulacije je kota nad morem, pragovi letve joj ne pripadaju
				var mn, mx *Krajnost
				// Dok se arhiva računa, evidencija nije cijela povijest letve:
				// kao MIN i MAX pokazala bi samo ono što je ona zapamtila.
				if !strings.HasPrefix(l.Letva, "he-") && !cekaju[l.Letva] {
					k := krajnosti[l.Letva]
					mn, mx, red.KrajnostiNeCitaju = krajnostiZaKarticu(context.Background(), h.readings, st, k[0], k[1])
				}
				red.Pragovi = pragoviKartice(st, mn, mx)
				// Za sažetak samo kad je arhiva već pročitana: sama evidencija
				// počinje 2026. i najniže bi u njoj bilo samo ovogodišnje.
				if k := krajnosti[l.Letva]; k[0] != nil || k[1] != nil {
					red.KrajMin, red.KrajMax = mn, mx
				}
			}
		}
		for _, d := range BliziDosezi {
			cm, imaCm := l.Po["vodostaj"][d]
			q, imaQ := l.Po["protok"][d]
			v := VrijednostPrognoze{DosegH: d, Ima: imaCm || imaQ}
			if imaCm {
				v.Cm, v.CmRaspon = cmPrognoze(cm.Vrijednost), granice(cm)
				v.CmV = ptr(cm.Vrijednost, true)
				v.Slabija = !cm.BoljaOdPostojanosti
			}
			if imaQ {
				v.Q, v.QRaspon = brojProtoka(q.Vrijednost), rasponProtoka(q.Vrijednost, q.Dolje, q.Gore)
				v.QV = ptr(q.Vrijednost, true)
				if !imaCm {
					v.Slabija = !q.BoljaOdPostojanosti
				}
			}
			red.Vrijednosti = append(red.Vrijednosti, v)
		}
		if red.SadaJed != "" && imaSadaCm {
			red.SadaCm = brojHRf(sadaCm/100, 2) // kota akumulacije u metrima
		}
		out = append(out, red)
	}
	return out
}

// porukaNepovezane je poruka kartice letve koja u satu izdanja nije bila
// spojena sa živom vodom, pa prognoze nema.
func porukaNepovezane(l PregledLetve, popis map[string]models.Station) string {
	ulaz := ""
	if len(l.Ulazi) > 0 {
		ulaz = l.Ulazi[0]
		if st, ima := popis[ulaz]; ima {
			ulaz, _ = imeIDrzava(st.Name)
		}
	}
	naziv := l.Letva
	if st, ima := popis[l.Letva]; ima {
		naziv = st.Name
	}
	return fmt.Sprintf("%s sad nije spojen sa živom vodom (%s ispod %s cm), pa prognoze nema.",
		naziv, ulaz, brojHRf(l.PragPovezanosti, 0))
}

// granice ispisuje raspon uz prognozu.
func granice(v PregledVrijednost) string {
	return rasponUz(v.Vrijednost, v.Dolje, v.Gore)
}

// cmPrognoze piše prognozirani vodostaj u cijelim centimetrima istim
// zaokruživanjem (math.Round) po kojem se računaju stadij, Excel i alati pomoćnika.
func cmPrognoze(v float64) string { return brojHRf(math.Round(v), 0) }

// rasponUz piše raspon kao ±, kao i mađarska prognoza, kad je simetričan;
// kad nije — a nije ondje gdje je vrijednost prošla kroz krivulju protoka, pa
// je Botovu u centimetrima raspon ispod vrijednosti kraći nego iznad — piše
// obje granice, jer bi ± ondje lagao.
func rasponUz(v, dolje, gore float64) string {
	if gore <= dolje {
		return ""
	}
	d, g := math.Round(v)-math.Round(dolje), math.Round(gore)-math.Round(v)
	if math.Abs(d-g) <= 1 {
		return "±" + brojHRf(math.Max(d, g), 0)
	}
	return rasponHR(math.Round(dolje), math.Round(gore), 0)
}

// uVelicini piše sadašnju vrijednost.
func uVelicini(sada map[string]float64, velicina string) string {
	v, ima := sada[velicina]
	if !ima {
		return ""
	}
	if velicina == "protok" {
		return brojProtoka(v)
	}
	return cmPrognoze(v) // kad letva nije izmjerena, „sada” je izračunato, pa ima i decimale
}

// PregledVrijednost je jedna prognozirana vrijednost na pregledu.
type PregledVrijednost struct {
	Vrijednost          float64
	Dolje, Gore         float64
	BoljaOdPostojanosti bool
}

// PregledLetve je prognoza jedne letve, po veličini pa po dosegu. Racuna kaže
// u kojoj veličini model doista radi; druga dolazi iz krivulje.
type PregledLetve struct {
	Letva     string
	Racuna    string
	Sada      map[string]float64
	Doseg     int
	Po        map[string]map[int]PregledVrijednost
	Satno     map[int64]PregledVrijednost // vodostaj po ciljnom satu, za dane na pregledu
	SatnoQ    map[int64]PregledVrijednost // protok po ciljnom satu
	UlazLanca bool                        // letva ulazi u neki pojas satnog lanca
	Ulazi     []string                    // letve iz kojih se ova računa
	// Odvojena: letva se računa iz zapisa modela ili joj je samo on ulaz, a ne
	// pripada glavnom lancu.
	Odvojena bool
	// Nepovezana kaže da u satu izdanja letva nije slijedila glavni ulaz
	// (nepovezan pojas), pa prognoze nema; PragPovezanosti je vrijednost
	// glavnog ulaza od koje veza drži.
	Nepovezana      bool
	PragPovezanosti float64
	// SadaKad je kad je izmjeren vodostaj u Sada; nula kad se ne zna.
	// Izracunato je vrijednost izdanja u satu izdanja kad letva tada nije
	// izmjerena: lanac ju je izračunao iz uzvodnih letvi, a u Sada je tada
	// zadnje mjerenje (sadaMjerenjem).
	SadaKad    time.Time
	Izracunato map[string]float64
	// Polaziste je vodostaj od kojeg je prognoza krenula kad je letva u satu
	// izdanja izmjerena, ali nijedno dobro očitanje iz tog sata nije taj broj
	// (zapisiPolaziste); inače nil.
	Polaziste *float64
	// BezMjerenja kaže zašto je u Sada broj lanca, a ne mjerenje: letva u
	// zadnja 24 h nema mjerenja ili je zadnje iz kvara mjernog uređaja
	// (sadaMjerenjem). Prazno kad je u Sada mjerenje ili se nije gledalo.
	BezMjerenja string
	// PolaziOdKvara je razlog kad je u Sada mjerenje, a lanac je krenuo od
	// očitanja uređaja koje je u kvaru, čeka ručno očitanje ili se ne slaže
	// s ručnim (polazakOdKvara). Izracunato je tada broj lanca, a ne račun
	// iz uzvodnih letvi.
	PolaziOdKvara string
	// UredjajNeSlaze je rečenica kad je u Sada ručno očitanje, a mjerni
	// uređaj iz istog sata javlja broj koji se od njega razlikuje više od
	// models.NajveciIspravak (uredjajUzRucno).
	UredjajNeSlaze string
	// SadaRucno: u Sada je ručno očitanje.
	SadaRucno bool
	// StanjeUredjaja je rečenica kad je u Sada mjerenje, a vrijednosti
	// mjernog uređaja prognoza ne uzima (stanjeUredjaja).
	StanjeUredjaja string
}

// Pregled čita najnovije izdanje: za svaku letvu vrijednost u satu izdavanja i
// na svakom dosegu, uz podatak pobjeđuje li ondje postojanost.
func (c *CitacPrognoza) Pregled() (time.Time, []PregledLetve, error) {
	if c == nil || c.db == nil {
		return time.Time{}, nil, nil
	}
	izdano, ima, err := c.izdanje()
	if err != nil || !ima {
		return time.Time{}, nil, err
	}
	sve, err := prognoza.Izdanje(c.db, izdano)
	if err != nil {
		return time.Time{}, nil, err
	}
	promasaji, err := prognoza.Promasaji(c.db)
	if err != nil {
		return time.Time{}, nil, err
	}
	pojasi, err := prognoza.SviPojasi(c.db)
	if err != nil {
		return time.Time{}, nil, err
	}
	// Letve iz zapisa modela vide samo svoj račun: u poredak i u „ulaz lanca”
	// ne ulaze, pa kartice glavnih letvi ostaju iste.
	odvojeni := prognoza.OdvojeniZaPrikaz(c.db)
	for iz, m := range odvojeni.Promasaji {
		if _, ima := promasaji[iz]; !ima {
			promasaji[iz] = m
		}
	}

	ulazLanca := map[string]bool{}
	for _, ps := range pojasi {
		for _, p := range ps {
			for _, u := range p.Ulazi {
				ulazLanca[u.Letva] = true
			}
		}
	}
	redom := prognoza.Redom(pojasi)
	mjesto := map[string]int{}
	for i, l := range redom {
		mjesto[l] = i
	}
	out := make([]PregledLetve, 0, len(sve))
	for letva, niz := range sve {
		if len(niz) == 0 {
			continue
		}
		p := PregledLetve{Letva: letva, UlazLanca: ulazLanca[letva], Sada: map[string]float64{},
			Po: map[string]map[int]PregledVrijednost{}, Satno: map[int64]PregledVrijednost{},
			SatnoQ: map[int64]PregledVrijednost{}}
		racun := pojasi[letva]
		if len(racun) == 0 {
			racun = odvojeni.Pojasi[letva]
			p.Odvojena = len(racun) > 0 || odvojeni.Vrhovi[letva]
		}
		p.upisiRacun(racun, niz, izdano)
		for _, i := range niz {
			d := int(i.Ciljni - izdano)
			if d > p.Doseg {
				p.Doseg = d
			}
			if d == 0 {
				p.Sada[i.Velicina] = i.Vrijednost
			}
			// Je li prognoza bolja od postojanosti mjereno je u veličini u
			// kojoj model radi; krivulja to ne mijenja, samo preslikava.
			bolja := true
			if pr, ima := promasaji[prognoza.Izvor{Letva: letva, Velicina: p.Racuna}][d]; ima {
				bolja = pr.BoljaOdPostojanosti()
			}
			if d > 0 {
				v := PregledVrijednost{Vrijednost: i.Vrijednost,
					Dolje: i.Dolje, Gore: i.Gore, BoljaOdPostojanosti: bolja}
				if i.Velicina == "vodostaj" {
					p.Satno[i.Ciljni] = v
				} else {
					p.SatnoQ[i.Ciljni] = v
				}
			}
			if !uDosezima(d) {
				continue
			}
			if p.Po[i.Velicina] == nil {
				p.Po[i.Velicina] = map[int]PregledVrijednost{}
			}
			p.Po[i.Velicina][d] = PregledVrijednost{Vrijednost: i.Vrijednost,
				Dolje: i.Dolje, Gore: i.Gore, BoljaOdPostojanosti: bolja}
		}
		out = append(out, p)
	}
	// Popis se čita kao lanac, kako voda teče. Letva koja u lancu ne stoji
	// ide na kraj, da red ostane razumljiv i kad se pojavi nešto novo.
	red := func(l string) int {
		if i, ima := mjesto[l]; ima {
			return i
		}
		return len(redom)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := red(out[i].Letva), red(out[j].Letva); a != b {
			return a < b
		}
		return out[i].Letva < out[j].Letva
	})
	return time.Unix(izdano*3600, 0).UTC(), out, nil
}

// upisiRacun upisuje veličinu i ulaze računa letve i je li u satu izdanja bila
// povezana sa živom vodom.
func (p *PregledLetve) upisiRacun(racun []prognoza.Pojas, niz []prognoza.Izdana, izdano int64) {
	if len(racun) == 0 {
		return
	}
	p.Racuna = racun[0].Velicina
	for _, u := range racun[0].Ulazi {
		p.Ulazi = append(p.Ulazi, u.Letva)
	}
	// Letva s nepovezanim pojasima koja ima samo sat izdanja, a ništa
	// unaprijed: nije bila povezana sa živom vodom.
	imaUnaprijed := slices.ContainsFunc(niz, func(i prognoza.Izdana) bool { return i.Ciljni > izdano })
	p.upisiPovezanost(racun, imaUnaprijed)
}

func (p *PregledLetve) upisiPovezanost(racun []prognoza.Pojas, imaUnaprijed bool) {
	for _, pj := range racun {
		if pj.Nepovezan && !imaUnaprijed {
			p.Nepovezana = true
		}
		if !pj.Nepovezan && (p.PragPovezanosti == 0 || pj.Od < p.PragPovezanosti) {
			p.PragPovezanosti = pj.Od
		}
	}
	if !p.Nepovezana {
		p.PragPovezanosti = 0
	}
}

func uDosezima(d int) bool {
	for _, x := range DoseziPregleda {
		if x == d {
			return true
		}
	}
	return false
}

// profiliIzdanja su uzdužni profili izdanja kako ih crta stranica Prognoze:
// jutro prema trenutku sada (uz ranije izdanje sat izdanja), nula,
// uobičajena voda i mjerenja unatrag. Isto čitaju i alati pomoćnika
// (PrognozePomocnika.Profil), pa se ne mogu razići sa stranicom.
func (h *PrognozeHandler) profiliIzdanja(ctx context.Context, postaje map[string]models.Station, letve []PregledLetve,
	prikaz map[string]nizPrikaza, izdano, sada time.Time, samo map[string]bool) []*UzduzniProfil {
	naProfilu := letveProfila(postaje, letve)
	jutro := h.jutarnje(ctx, postaje, naProfilu, sada)
	return uzduzniProfili(postaje, letve, prikaz, izdano,
		h.mjerenoUnatrag(ctx, postaje, letve, izdano), h.usca(ctx, postaje, samoGlavne(letve), izdano),
		h.uobicajeno(ctx, postaje, naProfilu), h.mjesecno(ctx, postaje, naProfilu, jutro.Dan), jutro, samo)
}

// uzduzniProfili slaže profil za svaki tok na kojem ima dovoljno letvi.
// Rijeke se ne miješaju: Drava i Dunav imaju svoje kote i svoj nagib, a jedan
// crtež kroz obje pokazivao bi skok na ušću koji nije val nego spoj dvaju
// tokova.
//
// Svaka letva nosi vrijednost u svakom terminu čipova (sada, +12 h, dani u
// 7 h, iz niza koji pokazuje i tablica), a uz to i niz po satu za mjerilo:
// mjerenja unatrag i prognozu naprijed.
func uzduzniProfili(postaje map[string]models.Station, letve []PregledLetve,
	prikaz map[string]nizPrikaza, izdano time.Time,
	mjereno map[string]map[int]float64, usca map[string][]UsceUlaz,
	uobicajeno map[string]Sredina, mjesec NulaProfila, jutro Jutro, samo map[string]bool) []*UzduzniProfil {
	dani, ciljevi := daniPregleda(izdano)
	termini := terminiProfila(dani, ciljevi, izdano.Unix()/3600)
	poVodi := map[string][]LetvaProfila{}
	var redom []string
	for _, l := range bezOdvojenihUzGlavne(postaje, letve) {
		st, ima := postaje[l.Letva]
		if !ima {
			continue
		}
		vodaProfila, trst, imaKotu := profilVode(st)
		if !imaKotu || IzvanProfila[l.Letva] {
			continue
		}
		rkm, ok := rijecniKm(st.Stationing)
		if !ok || iznadPocetka(postaje, st.Watercourse, rkm) {
			continue
		}
		lp := LetvaProfila{
			Letva: l.Letva, Naziv: st.Name, Rkm: rkm, KotaNule: trst, Akumulacija: jeAkumulacija(st),
			Cm: map[int]float64{}, Granice: map[int][2]float64{},
			Pragovi: map[string]float64{}, Niz: map[int]float64{},
		}
		lp.UobicajenoCm, lp.ImaUobicajeno = mjesec.Cm[l.Letva]
		if s, ima := uobicajeno[l.Letva]; ima {
			lp.DugiMedijanCm, lp.SrednjakCm = s.Medijan, s.Srednjak
		}
		lp.JutroCm, lp.ImaJutro = jutro.Cm[l.Letva]
		if v, ima := l.Sada["vodostaj"]; ima {
			lp.SadaCm, lp.ImaSada = v, true
			// broj koji nije izmjeren ne ide u crtu „sada” ni u fazu obrane
			if lp.SadaBezMjerenja = l.BezMjerenja; lp.SadaBezMjerenja == "" {
				lp.Cm[0] = v // termin „sada”: zadnje mjerenje
				lp.Razina = razinaObrane(st, v)
			}
			lp.SadaIzmjereno, lp.SadaIzracunato = izmjerenoKad(l, izdano), izracunatoZa(l, izdano)
			if lp.SadaIzmjereno != "" {
				r, ima := l.Izracunato["vodostaj"]
				lp.sadaKad, lp.sadaRacun, lp.sadaIzKvara = l.SadaKad, ptr(r, ima), l.PolaziOdKvara
			}
		}
		for h, v := range mjereno[l.Letva] {
			lp.Niz[h] = v
		}
		niz := prikaz[l.Letva].Cm
		for h := 1; h < len(niz); h++ {
			if niz[h].Ima {
				lp.Niz[h] = niz[h].Vrijednost
			}
		}
		for _, t := range termini {
			if d := t.Doseg; d > 0 && d < len(niz) && niz[d].Ima {
				lp.Cm[d] = niz[d].Vrijednost
				lp.Granice[d] = [2]float64{niz[d].Dolje, niz[d].Gore}
			}
		}
		for kljuc, prag := range map[string]models.Threshold{
			"prep": st.Prep, "regular": st.Regular, "emerg": st.Emergency} {
			if prag.IsUsable() {
				lp.Pragovi[kljuc] = float64(*prag.Cm)
			}
		}
		voda := vodaProfila
		if _, bilo := poVodi[voda]; !bilo {
			redom = append(redom, voda)
		}
		poVodi[voda] = append(poVodi[voda], lp)
	}
	// Kraj pritoke dobije vrijednosti najbliže letve glavnog toka: vodostaj
	// Drave na ušću diktira Dunav, pa se krivulja Drave provuče do ušća s
	// promjenom Aljmaša. To nije letva — natpisa i oznake nema, ali crta i
	// raspon odabranog termina idu do ušća.
	svaka := map[string]LetvaProfila{}
	for _, ls := range poVodi {
		for _, l := range ls {
			svaka[l.Letva] = l
		}
	}
	for voda, us := range usca {
		for _, u := range us {
			src, ima := svaka[u.Letva]
			if !ima || u.Letva == "" || !src.ImaJutro || !src.ImaUobicajeno {
				continue
			}
			kopija := src
			kopija.Letva, kopija.Naziv, kopija.Rkm, kopija.Usce = "usce:"+src.Letva, u.Naziv+" · "+src.Naziv, u.Rkm, true
			kopija.Pragovi = map[string]float64{} // pragovi druge rijeke ovdje ne vrijede
			poVodi[voda] = append(poVodi[voda], kopija)
		}
	}
	// Brane iz registra: postaje „Brana …” (preljev brane) s riječnim
	// kilometrom, po toku. Elektrana stoji uz njih, ali nju ne crtamo.
	brane := map[string][]BranaUlaz{}
	for _, st := range postaje {
		if !strings.HasPrefix(st.Code, "brana-") {
			continue
		}
		if rkm, ok := rijecniKm(st.Stationing); ok && st.Watercourse != "" {
			brane[st.Watercourse] = append(brane[st.Watercourse], BranaUlaz{Naziv: st.Name, Rkm: rkm})
		}
	}
	var out []*UzduzniProfil
	for _, voda := range redom {
		if p := crtajUzduzni(voda, samoIzbora(poVodi[voda], samo), usca[voda], brane[voda]...); p != nil {
			p.JutroOpis = opisJutra(jutro.Dan)
			mjesec.opisi(p, voda)
			out = append(out, p)
		}
	}
	return out
}

// bezOdvojenihUzGlavne miče s profila letve iz zapisa modela na vodi koja ima
// glavne letve. Mjerilo i crta vala čitaju svaku letvu na profilu, pa bi nova letva
// promijenila crtež rijeke koji dežurni čita. Voda samo s novim letvama ima svoj.
func bezOdvojenihUzGlavne(postaje map[string]models.Station, letve []PregledLetve) []PregledLetve {
	imaGlavnih := map[string]bool{}
	for _, l := range letve {
		if vp, _, ok := profilVode(postaje[l.Letva]); ok && !l.Odvojena {
			imaGlavnih[vp] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(letve), func(l PregledLetve) bool {
		vp, _, ok := profilVode(postaje[l.Letva])
		return ok && l.Odvojena && imaGlavnih[vp]
	})
}

// samoGlavne su letve bez onih iz zapisa modela.
func samoGlavne(letve []PregledLetve) []PregledLetve {
	return slices.DeleteFunc(slices.Clone(letve), func(l PregledLetve) bool { return l.Odvojena })
}

// samoIzbora ostavlja na profilu letve izbora i kraj pritoke na ušću; bez
// izbora (nil) ostaje sve. Ušća se slažu iz svih letvi, pa Drava i kad je
// odabrana sama ide do ušća s vodostajem Aljmaša.
func samoIzbora(letve []LetvaProfila, samo map[string]bool) []LetvaProfila {
	if samo == nil {
		return letve
	}
	var out []LetvaProfila
	for _, l := range letve {
		if l.Usce || samo[l.Letva] {
			out = append(out, l)
		}
	}
	return out
}

// letvaToka je letva na uzdužnom profilu s podatcima za oznaku ušća.
type letvaToka struct {
	sifra, naziv, vodaSifra string
	rkm, sada               float64
	napomena                string // razlog bez mjerenja ili sat starijeg mjerenja
}

// ciljUtoka provjerava ulijeva li se pritoka w u tok ime i vraća točnu vodu u
// koju se ulijeva: šifra uvijek vodi na točno tu vodu, dok upisano ime zadržava
// dosadašnji glavni tok.
func ciljUtoka(w models.Watercourse, ime string, glavni models.Watercourse,
	poSifri map[string]models.Watercourse, letve []letvaToka) (models.Watercourse, bool) {
	if w.Name == ime || nazivUtoka(w.FlowsInto, poSifri) != ime {
		return models.Watercourse{}, false
	}
	if u, ima := poSifri[w.FlowsInto]; ima {
		if !tokImaSifru(letve, u.Code) {
			return models.Watercourse{}, false
		}
		return u, true
	}
	return glavni, true
}

// tokImaSifru javlja pripadaju li letve toka vodi zadane šifre; kad nijedna
// letva nema upisanu šifru vode, ne odbija nijednu.
func tokImaSifru(letve []letvaToka, sifra string) bool {
	imaSifru := false
	for _, l := range letve {
		if l.vodaSifra == sifra {
			return true
		}
		if l.vodaSifra != "" {
			imaSifru = true
		}
	}
	return !imaSifru
}

// usca nalazi ušća za svaki tok koji ima letve na pregledu: pritoke koje se
// u njega ulijevaju, s kilometrom ušća iz geometrije ili iz opisa ušća u
// registru. Na tok ide oznaka s vodostajem zadnje letve pritoke, a na pritoku
// oznaka na njezinu kraju s vodostajem najbliže letve toka — tako Osijek i
// Aljmaš stoje jedan uz drugoga ondje gdje se Drava i Dunav sastaju. Uz
// broj letve koja nema mjerenja stoji „nije izmjereno” (bezMjerenjaNatpis),
// a uz mjerenje iz ranijeg sata sat mjerenja (izmjerenoKad).
func (h *PrognozeHandler) usca(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, izdano time.Time) map[string][]UsceUlaz {
	if h.watercourses == nil {
		return nil
	}
	sve, err := h.watercourses.ListWatercourses(ctx, "", "", false)
	if err != nil {
		return nil
	}
	poImenu := map[string]models.Watercourse{}
	for _, w := range sve {
		poImenu[w.Name] = w
	}
	poSifri := vodePoSifri(sve)
	poToku := map[string][]letvaToka{}
	for _, l := range letve {
		st, ima := postaje[l.Letva]
		if !ima {
			continue
		}
		rkm, ok := rijecniKm(st.Stationing)
		if !ok {
			continue
		}
		sada, ima := l.Sada["vodostaj"]
		if !ima {
			continue
		}
		poToku[st.Watercourse] = append(poToku[st.Watercourse], letvaToka{l.Letva, st.Name, st.WatercourseCode, rkm, sada, napomenaUsca(l, izdano)})
	}
	geometrije := map[string]*geoTok{}
	geometrija := func(code string) (geoTok, bool) {
		if g, bilo := geometrije[code]; bilo {
			return *g, g.linija != nil
		}
		g := geoTok{}
		if b, err := h.watercourses.GetWatercourseGeometry(ctx, code); err == nil {
			g, _ = citajGeoTok(b)
		}
		geometrije[code] = &g
		return g, g.linija != nil
	}
	kilometar := func(pritoka, glavni models.Watercourse) (float64, bool) {
		if gp, ok := geometrija(pritoka.Code); ok {
			if gg, ok := geometrija(glavni.Code); ok {
				if rkm, ok := usceNaToku(gp, gg); ok {
					return rkm, true
				}
			}
		}
		return kilometarIzOpisa(pritoka.Mouth)
	}
	vodostaj := func(l letvaToka) string { return natpisNaUscu(l.naziv, l.sada, l.napomena) }
	out := map[string][]UsceUlaz{}
	for ime := range poToku {
		glavni, ima := poImenu[ime]
		if !ima {
			continue
		}
		for _, w := range sve {
			cilj, ok := ciljUtoka(w, ime, glavni, poSifri, poToku[ime])
			if !ok {
				continue
			}
			rkm, ok := kilometar(w, cilj)
			if !ok {
				continue
			}
			u := UsceUlaz{Naziv: "ušće " + genitiv(w.Name), Rkm: rkm}
			if pl := poToku[w.Name]; len(pl) > 0 {
				u.Vezano = true
				zadnja := pl[0]
				for _, l := range pl[1:] {
					if l.rkm < zadnja.rkm {
						zadnja = l
					}
				}
				u.Tekst = vodostaj(zadnja)
			}
			out[ime] = append(out[ime], u)
			if _, ima := poToku[w.Name]; ima {
				gl := poToku[ime]
				najbliza := gl[0]
				for _, l := range gl[1:] {
					if math.Abs(l.rkm-rkm) < math.Abs(najbliza.rkm-rkm) {
						najbliza = l
					}
				}
				out[w.Name] = append(out[w.Name], UsceUlaz{Naziv: "ušće u " + akuzativ(ime), Rkm: 0,
					Tekst: vodostaj(najbliza), Vezano: true, Letva: najbliza.sifra})
			}
		}
	}
	return out
}

// napomenaUsca vraća dodatak uz vodostaj na ušću: razlog kad broj nije
// mjerenje, inače sat mjerenja kad nije iz sata izdanja.
func napomenaUsca(l PregledLetve, izdano time.Time) string {
	if bez, _ := bezMjerenjaNatpis(l); bez != "" {
		return bez
	}
	return izmjerenoKad(l, izdano)
}

// natpisNaUscu je vodostaj letve na oznaci ušća: „Ime 120 cm”, a kad broj
// nije mjerenje ili je mjerenje iz ranijeg sata, uz njega stoji napomena.
// Država ide u oblačić letve, pa „Letenye (Mađarska)” ostaje „Letenye”.
func natpisNaUscu(naziv string, sada float64, napomena string) string {
	ime, _ := imeIDrzava(naziv)
	if napomena != "" {
		return ime + " " + cmPrognoze(sada) + " cm, " + napomena
	}
	return ime + " " + cmPrognoze(sada) + " cm"
}

// opisDnevnogCilja kaže iz čega dnevni model računa letvu koja nema satni
// lanac: „dnevni model: Letenye, Mursko Središće i kiša”. Imena stoje u
// nominativu, jer se ne sklanjaju sama od sebe. Prazno za letve koje nisu
// cilj dnevnog modela.
func opisDnevnogCilja(letva string, popis map[string]models.Station) string {
	for _, c := range prognoza.CiljeviDnevnog() {
		if c.Letva != letva {
			continue
		}
		var dijelovi []string
		for _, u := range c.Ulazi {
			ime := u
			if st, ima := popis[u]; ima {
				ime = st.Name
			}
			dijelovi = append(dijelovi, ime)
		}
		if len(dijelovi) == 0 {
			dijelovi = append(dijelovi, "vlastita razina")
		}
		if len(c.Slivovi) > 0 {
			dijelovi = append(dijelovi, "kiša")
		}
		if len(dijelovi) == 1 {
			return "dnevni model: " + dijelovi[0]
		}
		return "dnevni model: " + strings.Join(dijelovi[:len(dijelovi)-1], ", ") + " i " + dijelovi[len(dijelovi)-1]
	}
	return ""
}

// opisRezerve prepisuje šifre letvi iz opisa izbora u nazive: „rezerva:
// bezdan + belisce umjesto batina + belisce” → „Bezdan (Srbija) + Belišće
// umjesto Batina + Belišće”.
func opisRezerve(opis string, postaje map[string]models.Station) string {
	imena := func(tekst string) string {
		rijeci := strings.Fields(tekst)
		for i, r := range rijeci {
			if st, ima := postaje[r]; ima {
				rijeci[i] = st.Name
			}
		}
		return strings.Join(rijeci, " ")
	}
	switch {
	case strings.HasPrefix(opis, "dnevni model: "):
		return "Dnevna prognoza iz rezerve: " + imena(strings.TrimPrefix(opis, "dnevni model: ")) + "."
	case strings.HasPrefix(opis, "zamjena: "):
		return velikoSlovo(imena(strings.TrimPrefix(opis, "zamjena: "))) + "."
	case strings.HasPrefix(opis, "rekonstrukcija: "):
		return "Procijenjeno iz susjednih letvi: " + imena(strings.TrimPrefix(opis, "rekonstrukcija: ")) + "."
	}
	if t, ima := (pisacUpozorenja{postaje: postaje}).putRacuna(opis); ima {
		if strings.HasPrefix(opis, uvodRezerve) {
			t += ". Raspon je procjena, nije provjeren unatrag"
		}
		return velikoSlovo(t) + "."
	}
	return "Računa se iz rezerve: " + imena(strings.TrimPrefix(opis, uvodRezerve)) + ". Raspon je procjena, nije provjeren unatrag."
}

// PocetakProfila je letva od koje kreće uzdužni profil vode; letve uzvodno
// od nje stoje u tablici, ali ne na profilu. Profil Dunava kreće od Komároma
// (Odluke (22. 10. 2026.)): od njega naniže kiša ulazi u satni lanac
// (prognoza.UgadjanjeCvorova), pa mađarske letve rastu zajedno s Batinom.
// Wildungsmauer prognozu dobiva iz dnevnog modela, a Nagybajcs je dalje od 10 h
// računat unatrag iz Komároma (prognoza.UnatragLetve).
var PocetakProfila = map[string]string{"Dunav": "komarom"}

// iznadPocetka javlja leži li letva na kilometru rkm uzvodno od letve od koje
// profil te vode kreće.
func iznadPocetka(postaje map[string]models.Station, voda string, rkm float64) bool {
	pocetak, ima := postaje[PocetakProfila[voda]]
	if !ima {
		return false
	}
	p, ok := rijecniKm(pocetak.Stationing)
	return ok && rkm > p
}

// IzvanProfila su letve koje se prognoziraju i stoje na pregledu, ali se na
// uzdužni profil ne crtaju. Dunaszekcső je 13 km iznad Mohácsa i 19 ispod
// Baje, pa natpisi nemaju kamo. Ostale su tuđe letve preko puta naših ili
// stisnute među njima: Bezdan uz Batinu, Bačka Palanka uz Ilok, Barcs uz
// Terezino Polje, Drávaszabolcs uz Donji Miholjac, Letenye uz Goričan, Apatin
// između Sige i Petreša, Bogojevo između Aljmaša i Dalja, a od Komárna i
// Komároma ostaje Komárom. Ista voda dvaput samo bi zbila crtež. Bratislava
// je iznad vrha našeg lanca: bez ijedne prognoze, samo s jutrom koje je blizu
// uobičajene vode, razvukla bi mjerilo i spljoštila sve ostalo. Prognoza
// letve ostaje; samo crtež ide bez nje.
var IzvanProfila = map[string]bool{
	// vrh lanca Mure bez prognoze: na profilu bi stajalo samo mjerenje
	"gornja-radgona": true,
	"dunaszekcso":    true,
	"bezdan":         true,
	"apatin":         true,
	"bogojevo":       true,
	"backa-palanka":  true,
	"barcs":          true,
	"dravaszabolcs":  true,
	"letenye":        true,
	"komarno":        true,
	"bratislava":     true,
}

// profilVode kaže na koji profil letva ide i s kotom nule u Trstu. Svi
// crtamo u Trstu: to je sustav koji dijele Hrvatska i Srbija, a mađarske kote
// preračunavaju se iz baltičkog, pa pad vodnog lica od Nagybajcsa do Iloka ide
// jednim računom. Kota vodnog lica uz letvu se ne piše: svatko je računa po
// svojem sustavu ili gleda u tablice.
func profilVode(st models.Station) (voda string, trst float64, ok bool) {
	trst, ok = st.KotaNuleTrst()
	if !ok {
		return "", 0, false
	}
	voda = st.Watercourse
	if voda == "" {
		voda = "ostalo"
	}
	return voda, trst, true
}

// letveProfila su letve pregleda koje idu na uzdužni profil.
func letveProfila(postaje map[string]models.Station, letve []PregledLetve) []string {
	var out []string
	for _, l := range letve {
		st, ima := postaje[l.Letva]
		if !ima || IzvanProfila[l.Letva] {
			continue
		}
		if _, _, ok := profilVode(st); !ok {
			continue
		}
		if _, ok := rijecniKm(st.Stationing); ok {
			out = append(out, l.Letva)
		}
	}
	return out
}

// jedinicaSada je „m n. m.” za razinu akumulacije, prazno (cm) za letve.
func jedinicaSada(letva string) string {
	if strings.HasPrefix(letva, "gvb-") {
		return "m n. m."
	}
	return ""
}

// InundacijaDunava su letve na nebranjenoj strani Dunava, na dunavcima koji
// se pune kako Dunav raste, redom kako voda teče: Šarkanjski (Ustava Draž
// nizvodno), Zmajevački (Ustava Zmajevac nizvodno), Kormanjski (Zlatna Greda
// vanjski), Vemeljski (Tikveš vanjski, karika lanca iz Batine i Osijeka) i
// Sakadaš (Ustava Kopačevo nizvodno; „Sakadaš” iz evidencije VGI Baranja ista
// je letva). Svaki objekt ima i unutarnju letvu na branjenoj strani (lateralni
// kanal, GDK crpne stanice, Kanal Kopačevo) — one ovamo ne spadaju. Na
// pregledu i na slici lanca pokazuju se zajedno i ovim redom, jer riječnog
// kilometra nemaju.
var InundacijaDunava = []string{"ustava-draz-nizvodno", "dunav-zmajevac",
	"zlatna-greda", "tikves", "ustava-kopacevo-nizvodno"}

// SkupinaInundacije je naslov pod kojim se te letve pokazuju.
const SkupinaInundacije = "Inundacija Dunava"

// redInundacije je mjesto letve u inundaciji, −1 kad nije u njoj.
func redInundacije(kod string) int {
	for i, k := range InundacijaDunava {
		if k == kod {
			return i
		}
	}
	return -1
}

// skupinaPrikaza je voda pod kojom se letva pokazuje: registarska, osim za
// inundaciju Dunava.
func skupinaPrikaza(kod, voda string) string {
	if redInundacije(kod) >= 0 {
		return SkupinaInundacije
	}
	return voda
}

// jeAkumulacija: models.Station.JeAkumulacija, isto pravilo kao u
// popisu nedostataka pomoćnika
func jeAkumulacija(st models.Station) bool { return st.JeAkumulacija() }

// rijecniKm: hydro.RijecniKm, isto pravilo kao u popisu nedostataka
// pomoćnika
func rijecniKm(stacionaza string) (float64, bool) { return hydro.RijecniKm(stacionaza) }

// mjerenoUnatrag čita vodostaje zadnjih dva dana za letve na profilu, po
// satu prema izdanju. Služe samo mjerilu crteža, da val koji je upravo prošao
// stane u sliku. Kad očitanja nisu na puni sat, uzima se najbliže punom satu.
// Očitanja koja prognoza ne uzima kao mjerenje (mjerenja) ne ulaze: kvar
// mjernog uređaja nije val i ne smije razvući mjerilo.
func (h *PrognozeHandler) mjerenoUnatrag(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, izdano time.Time) map[string]map[int]float64 {
	if h.readings == nil {
		return nil
	}
	out := map[string]map[int]float64{}
	od := izdano.Add(time.Duration(MjerenoOd) * time.Hour).Add(-30 * time.Minute)
	for _, l := range letve {
		st, ima := postaje[l.Letva]
		if !ima {
			continue
		}
		if _, _, naProfilu := profilVode(st); !naProfilu || IzvanProfila[l.Letva] {
			continue
		}
		rs, err := h.mjerenja(ctx, st, od, izdano)
		if err != nil {
			continue
		}
		poSatu := map[int]float64{}
		odmak := map[int]time.Duration{}
		for _, rd := range rs {
			if rd.LevelCm == nil {
				continue
			}
			razmak := rd.MeasuredAt.Sub(izdano)
			sat := int(math.Round(razmak.Hours()))
			if sat >= 0 || sat < MjerenoOd {
				continue
			}
			o := (razmak - time.Duration(sat)*time.Hour).Abs()
			if prije, bio := odmak[sat]; !bio || o < prije {
				poSatu[sat], odmak[sat] = float64(*rd.LevelCm), o
			}
		}
		if len(poSatu) > 0 {
			out[l.Letva] = poSatu
		}
	}
	return out
}

// razinaObrane je najviša faza obrane čiji je prag dosegnut zaokruženim vodostajem.
func razinaObrane(st models.Station, cm float64) string {
	v := math.Round(cm)
	razina := ""
	for _, p := range []struct {
		ime  string
		prag models.Threshold
	}{{"prep", st.Prep}, {"regular", st.Regular}, {"emerg", st.Emergency}, {"crit", st.State}} {
		if p.prag.IsUsable() && v >= float64(*p.prag.Cm) {
			razina = p.ime
		}
	}
	return razina
}

// razinaIMoguca je stadij obrane vrijednosti i stadij gornje granice raspona,
// koji ostaje prazan kad je isti. Polja kartice bojaju se po njima.
func razinaIMoguca(st models.Station, cm, gore float64) (razina, moguce string) {
	razina = razinaObrane(st, cm)
	if g := razinaObrane(st, gore); g != razina {
		moguce = g
	}
	return razina, moguce
}

var daniUTjednu = []string{"ned", "pon", "uto", "sri", "čet", "pet", "sub"}

// daniPregleda su termini stupaca po danima: prvih šest 07 h poslije izdanja.
func daniPregleda(izdano time.Time) ([]string, []int64) {
	lok := izdano.In(models.Zagreb)
	jutro := time.Date(lok.Year(), lok.Month(), lok.Day(), 7, 0, 0, 0, models.Zagreb)
	if !jutro.After(lok) {
		jutro = jutro.AddDate(0, 0, 1)
	}
	var naslovi []string
	var sati []int64
	for k := 0; k < prognoza.DnevniDosezi; k++ {
		d := jutro.AddDate(0, 0, k)
		naslovi = append(naslovi, fmt.Sprintf("%s %d. %d.", daniUTjednu[d.Weekday()], d.Day(), int(d.Month())))
		sati = append(sati, d.UTC().Unix()/3600)
	}
	return naslovi, sati
}

func jeDnevniUlaz(letva string) bool {
	for _, u := range prognoza.DnevniUlazi() {
		if u == letva {
			return true
		}
	}
	return false
}

// celijeDana slaže dane jedne letve: za svaki termin vrijednost iz modela koji
// je ondje točniji, raspon, mađarsku prognozu i fazu obrane.
func celijeDana(letva string, odDana int, l PregledLetve, ciljevi []int64, dnevne []prognoza.DnevnaIzdana,
	tude map[string]map[int64]TudaVrijednost, st models.Station) []CelijaDana {
	out := make([]CelijaDana, len(ciljevi))
	bez := nemaDnevne(letva, dnevne)
	for k, t := range ciljevi {
		c := &out[k]
		var v, dolje, gore float64
		ima := false
		satni, imaSatni := l.Satno[t]
		dnevni, imaDnevni := dnevniU(dnevne, t)
		var q PregledVrijednost
		imaQ := false
		switch izvorStupca(k, odDana, imaSatni, imaDnevni) {
		case izDnevnog:
			v, dolje, gore, ima, c.Dnevna = dnevni.Vrijednost, dnevni.Dolje, dnevni.Gore, true, true
			q, imaQ = dnevniQU(dnevne, t)
		case izSatnog:
			v, dolje, gore, ima = satni.Vrijednost, satni.Dolje, satni.Gore, true
			c.Slabija = !satni.BoljaOdPostojanosti
			q, imaQ = l.SatnoQ[t]
		}
		c.IzSatne, c.BezDnevne = zamjenaDnevne(bez, imaSatni, k+1, odDana)
		c.doseg = l.Doseg
		if imaQ {
			c.Q = brojProtoka(q.Vrijednost)
			c.QV = ptr(q.Vrijednost, true)
			c.QRaspon = rasponProtoka(q.Vrijednost, q.Dolje, q.Gore)
		}
		if ima {
			c.Cm = cmPrognoze(v)
			c.CmV = ptr(v, true)
			c.Raspon = rasponUz(v, dolje, gore)
			c.Razina, c.Moguce = razinaIMoguca(st, v, gore)
		}
		for _, iz := range tudiIzvori {
			v, ima := tude[iz.izvor][t]
			if !ima {
				continue
			}
			tc := TudaCelija{Oznaka: iz.oznaka, Klasa: iz.klasa, Naslov: iz.naslov, Cm: cmPrognoze(v.Cm), CmV: v.Cm, Za: v.Za}
			if v.Za != "" {
				tc.Naslov += ", " + preracunato(v.Za)
			}
			if v.PlusMin > 0 {
				tc.Raspon = "±" + brojHRf(v.PlusMin, 0)
			}
			c.Tude = append(c.Tude, tc)
		}
	}
	return out
}

// dnevniU procjenjuje dnevnu prognozu u zadanom satu. Dnevna vrijednost je
// srednjak 24 sata, pa se pripisuje njihovoj sredini, a između dviju sredina
// ide pravocrtno. Od sredine zadnjeg dana do njegova kraja drži se zadnji dan:
// bez toga izdanje između 7 i 19 h ne bi imalo šesti dan u 7 h.
func dnevniU(dnevne []prognoza.DnevnaIzdana, t int64) (PregledVrijednost, bool) {
	for i := 0; i+1 < len(dnevne); i++ {
		a, b := dnevne[i], dnevne[i+1]
		ca, cb := a.Ciljni-12, b.Ciljni-12
		if t < ca || t > cb || cb == ca {
			continue
		}
		u := float64(t-ca) / float64(cb-ca)
		ip := func(x, y float64) float64 { return x + u*(y-x) }
		return PregledVrijednost{Vrijednost: ip(a.Vrijednost, b.Vrijednost),
			Dolje: ip(a.Dolje, b.Dolje), Gore: ip(a.Gore, b.Gore), BoljaOdPostojanosti: true}, true
	}
	if z, ima := zadnjiDan(dnevne, t); ima {
		return PregledVrijednost{Vrijednost: z.Vrijednost, Dolje: z.Dolje, Gore: z.Gore, BoljaOdPostojanosti: true}, true
	}
	return PregledVrijednost{}, false
}

// zadnjiDan je zadnji dan dnevne prognoze kad je t u drugoj polovici toga dana.
func zadnjiDan(dnevne []prognoza.DnevnaIzdana, t int64) (prognoza.DnevnaIzdana, bool) {
	if len(dnevne) < 2 {
		return prognoza.DnevnaIzdana{}, false
	}
	z := dnevne[len(dnevne)-1]
	return z, t > z.Ciljni-12 && t <= z.Ciljni
}

func jePregledna(letva string) bool {
	for _, l := range prognoza.PregledneLetve {
		if l == letva {
			return true
		}
	}
	return false
}

// poVodama dijeli pregled u tablice po vodi — Dunav, Drava s Murom, pa
// pritoke — i u svakoj slaže letve od uzvodne prema nizvodnoj. Letve u lancu
// već dolaze redom toka. Vrh lanca stavlja se neposredno ispred prve letve
// kojoj je ulaz; letva koja je samo za pregled ili ulaz dnevnog modela umeće
// se po riječnom kilometru ispred prve nizvodnije na istoj vodi, a bez
// kilometra na početak. Pritoke idu voda po voda.
func poVodama(letve []LetvaPrognoze, postaje map[string]models.Station) []TablicaPrognoza {
	skupina := func(voda string) int {
		switch voda {
		case "Dunav":
			return 0
		case SkupinaInundacije:
			return 1
		case "Drava", "Mura":
			return 2
		}
		return 3
	}
	naslovi := []string{"Dunav", SkupinaInundacije, "Drava i Mura", "Pritoke"}
	var lanac, vrhovi, izvan [4][]LetvaPrognoze
	for _, l := range letve {
		g := skupina(skupinaPrikaza(l.Kod, l.Voda))
		switch {
		case l.Pregledna || l.Ulaz:
			izvan[g] = append(izvan[g], l)
		case l.Racuna == "":
			vrhovi[g] = append(vrhovi[g], l)
		default:
			lanac[g] = append(lanac[g], l)
		}
	}
	umetni := func(redovi []LetvaPrognoze, i int, x LetvaPrognoze) []LetvaPrognoze {
		return append(redovi[:i], append([]LetvaPrognoze{x}, redovi[i:]...)...)
	}
	rkm := func(l LetvaPrognoze) (float64, bool) {
		return hydro.ParseStationingKm(postaje[l.Kod].Stationing)
	}
	// Više vrhova istog cilja ide redom ulaza u lancu: glavni tok prvi,
	// pritoka iza njega — HE Dubrava, pa Mura, pa Botovo.
	redUlaza := func(kod string) int {
		for _, r := range letve {
			for i, u := range r.ulaziLanca() {
				if u == kod {
					return i
				}
			}
		}
		return 0
	}
	var out []TablicaPrognoza
	for g := range naslovi {
		redovi := lanac[g]
		sort.SliceStable(vrhovi[g], func(i, j int) bool { return redUlaza(vrhovi[g][i].Kod) < redUlaza(vrhovi[g][j].Kod) })
		for _, v := range vrhovi[g] {
			// Vrh koji nije ulaz nijednoj prikazanoj letvi (letva s dnevnim
			// modelom iz zapisa) slaže se po kilometru, kao letve za pregled.
			if i := mjestoVrha(redovi, v); i < len(redovi) {
				redovi = umetni(redovi, i, v)
			} else {
				izvan[g] = append(izvan[g], v)
			}
		}
		for _, x := range izvan[g] {
			km, imaKm := rkm(x)
			mjesto := 0
			if imaKm {
				mjesto = len(redovi)
				for i, r := range redovi {
					if r.Voda != x.Voda || r.Odvojena {
						continue
					}
					if k, ok := rkm(r); ok && k < km {
						mjesto = i
						break
					}
				}
			}
			redovi = umetni(redovi, mjesto, x)
		}
		if g == 0 {
			redovi = poToku(redovi, "Dunav", rkm)
		}
		if g == 2 {
			redovi = poToku(redovi, "Drava", rkm)
		}
		if g == 1 {
			// Inundacija: redom dunavaca kako voda teče, ne po kilometru kojeg nema.
			sort.SliceStable(redovi, func(i, j int) bool { return redInundacije(redovi[i].Kod) < redInundacije(redovi[j].Kod) })
		}
		if g == 3 {
			// Pritoke voda po voda, a unutar vode redom kojim su već složene.
			sort.SliceStable(redovi, func(i, j int) bool { return redovi[i].Voda < redovi[j].Voda })
		}
		if len(redovi) > 0 {
			out = append(out, TablicaPrognoza{Naslov: naslovi[g], Letve: redovi})
		}
	}
	return out
}

// mjestoVrha je prva letva kojoj je vrh ulaz. Glavni vrh gleda samo glavne letve,
// a vrh novog računa samo letve iz zapisa modela.
func mjestoVrha(redovi []LetvaPrognoze, v LetvaPrognoze) int {
	i := slices.IndexFunc(redovi, func(r LetvaPrognoze) bool { return r.Odvojena == v.Odvojena && slices.Contains(r.Ulazi, v.Kod) })
	if i < 0 {
		return len(redovi)
	}
	return i
}

// poToku slaže letve od uzvodne prema nizvodnoj. Glavna rijeka ide po
// kilometru; letve pritoke (Mura) po svom kilometru, neposredno ispred prve
// letve glavne rijeke koju pritoka kroz lanac hrani (Goričan → Botovo), jer
// tamo njezina voda ulazi. Redom lanca Mura bi stajala ispred Varaždina, a
// Varaždin na kraju. Letva bez kilometra ide na početak, pritoka koja nikoga
// na glavnoj rijeci ne hrani na kraj.
func poToku(redovi []LetvaPrognoze, glavna string, rkm func(LetvaPrognoze) (float64, bool)) []LetvaPrognoze {
	po := map[string]LetvaPrognoze{}
	hrani := map[string][]string{} // ulaz → letve koje iz njega računaju
	for _, r := range redovi {
		po[r.Kod] = r
		for _, u := range r.ulaziLanca() {
			hrani[u] = append(hrani[u], r.Kod)
		}
	}
	// naGlavnoj je kilometar najuzvodnije letve glavne rijeke do koje voda
	// letve stiže kroz lanac.
	var naGlavnoj func(kod string, vidjeno map[string]bool) (float64, bool)
	naGlavnoj = func(kod string, vidjeno map[string]bool) (float64, bool) {
		if vidjeno[kod] {
			return 0, false
		}
		vidjeno[kod] = true
		najvisi, ima := math.Inf(-1), false
		for _, n := range hrani[kod] {
			x, u := po[n]
			if !u {
				continue
			}
			km, ok := naGlavnoj(n, vidjeno)
			if x.Voda == glavna {
				km, ok = rkm(x)
			}
			if ok && km > najvisi {
				najvisi, ima = km, true
			}
		}
		return najvisi, ima
	}
	// Ušće pritoke nađe bilo koja njezina letva koja kroz lanac hrani glavnu
	// rijeku; ostale letve iste pritoke (Mursko Središće samo na pregledu)
	// stanu uz nju.
	usca := map[string]float64{}
	for _, r := range redovi {
		if r.Voda == glavna {
			continue
		}
		if km, ima := naGlavnoj(r.Kod, map[string]bool{}); ima {
			if prije, bilo := usca[r.Voda]; !bilo || km > prije {
				usca[r.Voda] = km
			}
		}
	}
	type kljuc struct{ glavni, vlastiti float64 }
	kljucevi := map[string]kljuc{}
	for _, r := range redovi {
		km, ok := rkm(r)
		switch {
		case !ok:
			kljucevi[r.Kod] = kljuc{math.Inf(1), 0}
		case r.Voda == glavna:
			// Ulaz nikad ne stoji iza letve koju hrani: HE Dubrava je u
			// registru na 225,05 km, a ulaz je Botovu na 226,83.
			if hrani, ima := naGlavnoj(r.Kod, map[string]bool{}); ima && hrani >= km {
				km = hrani + 2e-6
			}
			kljucevi[r.Kod] = kljuc{km, 0}
		default:
			usce, ima := usca[r.Voda]
			if !ima {
				usce = math.Inf(-1)
			}
			kljucevi[r.Kod] = kljuc{usce + 1e-6, km} // tik iznad letve u koju ulazi
		}
	}
	out := append([]LetvaPrognoze(nil), redovi...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := kljucevi[out[i].Kod], kljucevi[out[j].Kod]
		if a.glavni != b.glavni {
			return a.glavni > b.glavni
		}
		return a.vlastiti > b.vlastiti
	})
	return out
}

// dnevniQU je protok dnevne prognoze u zadanom satu, pravocrtno između
// sredina dvaju dana; samo gdje oba dana imaju protok iz krivulje.
func dnevniQU(dnevne []prognoza.DnevnaIzdana, t int64) (PregledVrijednost, bool) {
	for i := 0; i+1 < len(dnevne); i++ {
		a, b := dnevne[i], dnevne[i+1]
		ca, cb := a.Ciljni-12, b.Ciljni-12
		if t < ca || t > cb || cb == ca {
			continue
		}
		if !a.ImaQ || !b.ImaQ {
			return PregledVrijednost{}, false
		}
		u := float64(t-ca) / float64(cb-ca)
		ip := func(x, y float64) float64 { return x + u*(y-x) }
		return PregledVrijednost{Vrijednost: ip(a.Q, b.Q), Dolje: ip(a.QDolje, b.QDolje),
			Gore: ip(a.QGore, b.QGore)}, true
	}
	if z, ima := zadnjiDan(dnevne, t); ima && z.ImaQ {
		return PregledVrijednost{Vrijednost: z.Q, Dolje: z.QDolje, Gore: z.QGore}, true
	}
	return PregledVrijednost{}, false
}

func ptr(v float64, ima bool) *float64 {
	if !ima {
		return nil
	}
	return &v
}
