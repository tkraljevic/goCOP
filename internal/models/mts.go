package models

import (
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Materijalno-tehnička sredstva za obranu od poplava: što stoji po
// skladištima, kako se tijekom obrane troši i gdje ode, i koliko ga je na
// dan godišnjeg popisa. Popis sredstava po skladištima jednom godišnje ide
// Glavnom centru, sa stanjem na 31. prosinca i dodatnim potrebama za
// nabavom — isti obrazac za sve sektore.
//
// Količine se ne upisuju kao broj koji netko prepravlja, nego se izvode iz
// prometa: svaki ulaz i izlaz je redak, a stanje je njihov zbroj. Tako se
// zna ne samo koliko ima, nego i kad je i po čemu se promijenilo — a
// godišnji popis je usklađenje, ne brisanje povijesti.

// Skupine sredstava, kako ih popis dijeli
const (
	GrupaOprema    = "OPREMA"
	GrupaAlat      = "ALAT"
	GrupaMaterijal = "MATERIJAL"
	GrupaPribor    = "PRIBOR"
)

// GrupeSredstava su skupine redom kojim stoje u popisu, s rimskom oznakom
var GrupeSredstava = []struct{ ID, Rimski, Naziv string }{
	{GrupaOprema, "I", "Oprema"},
	{GrupaAlat, "II", "Alat"},
	{GrupaMaterijal, "III", "Materijal"},
	{GrupaPribor, "IV", "Pribor i osobna zaštitna sredstva"},
}

// GrupaNaziv je naziv skupine za prikaz
func GrupaNaziv(id string) string {
	for _, g := range GrupeSredstava {
		if g.ID == id {
			return g.Naziv
		}
	}
	return id
}

// GrupaRimski je oznaka skupine u popisu: I, II, III, IV
func GrupaRimski(id string) string {
	for _, g := range GrupeSredstava {
		if g.ID == id {
			return g.Rimski
		}
	}
	return ""
}

// Oblik u kojem sredstvo stoji. Vreća je ista stvar prazna i napunjena, ali
// se ne broji zajedno: prazne čekaju u skladištu, pune idu na nasip. Isto
// vrijedi za sredstvo koje je neispravno — u skladištu je, ali se na njega
// ne računa.
const (
	OblikOsnovni     = ""            // sredstvo bez oblika; jedan redak
	OblikPrazno      = "PRAZNO"      // vreća prazna, spremna za punjenje
	OblikPunjeno     = "PUNJENO"     // vreća napunjena
	OblikPostavljeno = "POSTAVLJENO" // barijera postavljena, nije u skladištu slobodna
	OblikNeispravno  = "NEISPRAVNO"  // u skladištu, ali se ne može upotrijebiti
)

// OblikNaziv je naziv oblika za prikaz
func OblikNaziv(o string) string {
	switch o {
	case OblikPrazno:
		return "prazno"
	case OblikPunjeno:
		return "napunjeno"
	case OblikPostavljeno:
		return "postavljeno"
	case OblikNeispravno:
		return "neispravno"
	}
	return "osnovno"
}

// VrstaSredstva je jedan redak popisa: što je, u čemu se mjeri i u kojim
// oblicima stoji. Popis je propisan i isti za sve sektore, pa se vrste ne
// izmišljaju po centru; organizacija ipak smije dodati svoju i ugasiti onu
// koju više ne vodi.
type VrstaSredstva struct {
	ID         string    `json:"id"`         // "vrece-50x80"
	Grupa      string    `json:"grupa"`      // Grupa*
	Redoslijed int       `json:"redoslijed"` // mjesto u skupini, od 1
	Naziv      string    `json:"naziv"`
	Jedinica   string    `json:"jedinica"`         // kom, kg, m³, m², m', par
	Oblici     []string  `json:"oblici,omitempty"` // prazno = sredstvo bez oblika
	Aktivna    bool      `json:"aktivna"`
	Napomena   string    `json:"napomena,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// SviOblici su oblici u kojima se vrsta vodi; sredstvo bez oblika ima jedan
// prazan, da se stanje uvijek broji na isti način
func (v VrstaSredstva) SviOblici() []string {
	if len(v.Oblici) == 0 {
		return []string{OblikOsnovni}
	}
	return v.Oblici
}

// ImaOblike javlja vodi li se vrsta u više oblika
func (v VrstaSredstva) ImaOblike() bool { return len(v.Oblici) > 0 }

// VodiKao kaže u kojem se obliku vrsta broji kad je zapisana u zadanom.
// Zapis može biti stariji od izmjene kataloga ili doći s računala koje za nju
// još nije znalo. Dok se vrsta vodi prazno i napunjeno, zapis bez oblika je
// prazno; dok se vodi zajedno, oblik se ne gleda. Isto pravilo za promet
// provodi baza (oblikPrometaSQL).
func (v VrstaSredstva) VodiKao(oblik string) string {
	if !v.ImaOblike() {
		return OblikOsnovni
	}
	if oblik == OblikOsnovni {
		return OblikPrazno
	}
	return oblik
}

// OblikZapisa kaže koji se oblik pokazuje uz promet u knjizi, Događanjima i
// Excelu prometa: onaj koji je upisan, i kad se vrsta danas vodi drukčije.
// Samo zapis bez oblika čita se po katalogu (VodiKao). Potvrda ni to ne čini,
// nego pokazuje što je zapisano.
func (v VrstaSredstva) OblikZapisa(oblik string) string {
	if oblik != OblikOsnovni {
		return oblik
	}
	return v.VodiKao(oblik)
}

// Skladiste je mjesto na kojem sredstva stoje. Vezuje se na branjeno
// područje, a kad stoji u tuđem krugu ili u našem objektu, i na firmu
// odnosno objekt iz registra — pa se adresa i kontakt ne prepisuju.
type Skladiste struct {
	ID           string `json:"id"`
	Sektor       string `json:"sektor"`
	AreaID       int    `json:"area_id"`
	Naziv        string `json:"naziv"`
	KratkoIme    string `json:"kratko_ime,omitempty"` // za uske stupce: „D. Miholjac”; prazno je puni naziv
	Adresa       string `json:"adresa,omitempty"`
	StructureID  string `json:"structure_id,omitempty"`  // objekt iz registra (crpna stanica)
	ContractorID string `json:"contractor_id,omitempty"` // firma u čijem krugu stoji
	Centralno    bool   `json:"centralno"`               // središnje skladište sektora
	Aktivno      bool   `json:"aktivno"`
	Napomena     string `json:"napomena,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	AreaName       string `json:"-"`
	StructureName  string `json:"-"`
	ContractorName string `json:"-"`
}

// Kratko je ime skladišta za uske stupce (potrebe sektora): kratko ime
// kad je upisano, inače puni naziv
func (s Skladiste) Kratko() string {
	if s.KratkoIme != "" {
		return s.KratkoIme
	}
	return s.Naziv
}

// PunNaziv je naziv skladišta s branjenim područjem, kako stoji u popisu
func (s Skladiste) PunNaziv() string {
	if s.AreaName == "" {
		return s.Naziv
	}
	return "BP " + itoa(s.AreaID) + " – " + s.AreaName + " · " + s.Naziv
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Vrste prometa. Promet je uvijek redak s količinom sa znakom: u mjesto
// pozitivno, iz mjesta negativno. Stanje mjesta je zbroj njegovih redaka,
// pa se nikad ne pita je li netko zaboravio prepraviti broj.
const (
	PrometPocetno    = "POCETNO"    // stanje zatečeno pri uvođenju u program
	PrometPrimka     = "PRIMKA"     // nabavljeno, primljeno u skladište
	PrometIzdano     = "IZDANO"     // izdano iz skladišta na teren
	PrometPovrat     = "POVRAT"     // vraćeno s terena u skladište
	PrometUtrosak    = "UTROSAK"    // ugrađeno ili potrošeno na terenu
	PrometPrijenos   = "PRIJENOS"   // premješteno među skladištima
	PrometPunjenje   = "PUNJENJE"   // vreće napunjene: prazne u punjene
	PrometPraznjenje = "PRAZNJENJE" // vreće ispražnjene: napunjene u prazne, oštećene u otpis
	PrometPopis      = "POPIS"      // usklađenje po godišnjem popisu
	PrometOtpis      = "OTPIS"      // rashodovano, uništeno
)

// VrstePrometa redom kojim se nude, s nazivom i time troši li se stanje
var VrstePrometa = []struct {
	ID, Naziv, Opis string
}{
	{PrometPrimka, "Primka", "nabavljeno ili primljeno u skladište"},
	{PrometIzdano, "Izdano na teren", "iz skladišta na dionicu, tijekom obrane"},
	{PrometPovrat, "Povrat s terena", "vraćeno u skladište, neutrošeno"},
	{PrometUtrosak, "Utrošak na terenu", "ugrađeno u nasip ili potrošeno"},
	{PrometPrijenos, "Prijenos", "premješteno u drugo skladište"},
	{PrometPunjenje, "Punjenje", "prazno postaje napunjeno, u skladištu ili na dionici (jumbo vreće i box barijere pune se na terenu)"},
	{PrometPraznjenje, "Pražnjenje", "napunjeno postaje prazno, u skladištu ili na dionici; oštećeno ide u otpis (zbrinjavanje)"},
	{PrometOtpis, "Otpis", "rashodovano ili uništeno"},
	{PrometPopis, "Usklađenje po inventuri", "razlika utvrđena inventurom"},
	{PrometPocetno, "Početno stanje", "zatečeno pri uvođenju u program"},
}

// PrometNaziv je naziv vrste prometa za prikaz
func PrometNaziv(id string) string {
	for _, v := range VrstePrometa {
		if v.ID == id {
			return v.Naziv
		}
	}
	return id
}

// Promet je jedan redak knjige: koliko je čega ušlo ili izašlo s jednog
// mjesta. Mjesto je skladište ili teren — sredstvo izdano na dionicu nije
// nestalo, stoji na nasipu dok se ne ugradi ili vrati.
type Promet struct {
	ID    string    `json:"id"`
	Datum time.Time `json:"datum"`

	VrstaID  string  `json:"vrsta_id"`
	Oblik    string  `json:"oblik"`
	Kolicina float64 `json:"kolicina"` // + u mjesto, − iz mjesta

	Vrsta  string `json:"vrsta"`  // Promet*
	Sektor string `json:"sektor"` // sektor skladišta; teren nosi sektor skladišta koje je izdalo

	// Mjesto: skladište, ili teren. Teren se opisuje kao u dnevniku COP-a:
	// branjeno područje obvezno, a po volji dionica, objekt ili nasip iz
	// registra i slobodan opis („kuća iza groblja, Kopačevo“) — jer se ne
	// brani uvijek dionica, a nasip zna ležati preko dviju.
	SkladisteID string `json:"skladiste_id,omitempty"`
	AreaID      int    `json:"area_id,omitempty"`
	SectionCode string `json:"section_code,omitempty"`
	StructureID string `json:"structure_id,omitempty"`
	Mjesto      string `json:"mjesto,omitempty"`

	// Odredište poteza koji ide na put (Odluke 16. 11. 2026., Na putu): redak
	// slanja nosi kamo roba ide, a redak s plusom na odredištu nastaje tek
	// zaprimanjem, s istim VezaID. Bez odredišta potez je upisan odjednom:
	// stari prijenosi, izdavanja i povrati smatraju se zaprimljenima.
	PremaSkladisteID string `json:"prema_skladiste_id,omitempty"`
	PremaAreaID      int    `json:"prema_area_id,omitempty"`
	PremaSectionCode string `json:"prema_section_code,omitempty"`
	PremaStructureID string `json:"prema_structure_id,omitempty"`
	PremaMjesto      string `json:"prema_mjesto,omitempty"`

	VezaID    string `json:"veza_id,omitempty"`    // redci jednog poteza: prijenos, punjenje, izdavanje
	JournalID string `json:"journal_id,omitempty"` // obrana uz koju promet stoji
	PopisID   string `json:"popis_id,omitempty"`   // godišnji popis koji je usklađenje napravio

	// Trag dokumenta: tko je naložio, tko je robu preuzeo ili dopremio i po
	// kojem papiru. Skladištar koji je upisao stoji u UserName — to su tri
	// različite osobe i kad se poslije pita tko je što uzeo, sve tri trebaju.
	Nalozio  string `json:"nalozio,omitempty"`  // tko je dao nalog
	Preuzeo  string `json:"preuzeo,omitempty"`  // tko je preuzeo (izdavanje) ili dopremio (primka)
	Dokument string `json:"dokument,omitempty"` // broj otpremnice, računa ili naloga

	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
	Napomena string `json:"napomena,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	VrstaNaziv     string `json:"-"`
	Jedinica       string `json:"-"`
	SkladisteNaziv string `json:"-"`
	AreaName       string `json:"-"`
	StructureName  string `json:"-"`
	// odredište slanja na put, za prikaz
	PremaSkladisteNaziv string `json:"-"`
	PremaAreaName       string `json:"-"`
}

// IdeNaPut javlja je li redak slanje koje čeka zaprimanje na odredištu
func (p Promet) IdeNaPut() bool {
	return p.Kolicina < 0 && (p.PremaSkladisteID != "" || p.PremaAreaID > 0)
}

// PremaTerenu je mjesto na terenu kamo slanje ide; prazno kad ide u skladište
func (p Promet) PremaTerenu() MjestoTerena {
	return MjestoTerena{AreaID: p.PremaAreaID, SectionCode: p.PremaSectionCode, StructureID: p.PremaStructureID, Mjesto: p.PremaMjesto}
}

// PremaNaziv je ime odredišta slanja: skladište ili mjesto na terenu
func (p Promet) PremaNaziv() string {
	if p.PremaSkladisteID != "" {
		if p.PremaSkladisteNaziv != "" {
			return p.PremaSkladisteNaziv
		}
		return "skladište"
	}
	return "teren · " + nazivTerena(p.PremaAreaID, p.PremaAreaName, p.PremaSectionCode, "", p.PremaMjesto)
}

// IDUskladjenja je oznaka usklađenja koje inventura upisuje za jednu vrstu i
// oblik (UUID v5), jednaka na svim računalima. Kad istu inventuru zaključe dva
// računala prije razmjene, oba upišu isti redak, pa vrijedi kasniji, a ne
// zbroj. Prazno i bez oblika imaju istu oznaku, jer jedno računalo vrstu može
// već voditi prazno i napunjeno, a drugo još ne. Oznaka se ne smije mijenjati.
func IDUskladjenja(popisID, vrstaID, oblik string) string {
	if oblik == OblikPrazno {
		oblik = OblikOsnovni
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("gocop:mts_promet:uskladjenje:"+popisID+"|"+vrstaID+"|"+oblik)).String()
}

// Posiljka je roba na putu: redak slanja i koliko je od njega zaprimljeno
// ili otpisano kao manjak pri prijevozu
type Posiljka struct {
	Slanje       Promet // oblik je onaj u kojem se vrsta sada vodi, kao u stanju
	ZapisanOblik string // oblik kako je upisan pri slanju; s njim se upisuje i dolazak
	Zaprimljeno  float64
	PremaSektor  string // sektor odredišnog skladišta; za teren sektor skladišta koje je poslalo
}

// NaPutu je količina koja još nije stigla
func (p Posiljka) NaPutu() float64 { return -p.Slanje.Kolicina - p.Zaprimljeno }

// Visak je količina zaprimljena preko poslanog
func (p Posiljka) Visak() float64 { return -p.NaPutu() }

// MjestoTerena je mjesto na terenu kako ga promet nosi; isti skup polja
// znači isto mjesto, pa se po njemu zbraja što je gdje
type MjestoTerena struct {
	AreaID      int
	SectionCode string
	StructureID string
	Mjesto      string
}

// Kljuc je oznaka mjesta za zbrajanje i obrasce
func (m MjestoTerena) Kljuc() string {
	return itoa(m.AreaID) + "|" + m.SectionCode + "|" + m.StructureID + "|" + m.Mjesto
}

// Prazno javlja da mjesto nije opisano ničim
func (m MjestoTerena) Prazno() bool {
	return m.AreaID == 0 && m.SectionCode == "" && m.StructureID == "" && m.Mjesto == ""
}

// nazivTerena slaže opis mjesta za prikaz iz onoga što je upisano
func nazivTerena(areaID int, areaName, section, structureName, mjesto string) string {
	var d []string
	if areaID > 0 {
		if areaName != "" {
			d = append(d, "BP "+itoa(areaID)+" "+areaName)
		} else {
			d = append(d, "BP "+itoa(areaID))
		}
	}
	if section != "" {
		d = append(d, section)
	}
	if structureName != "" {
		d = append(d, structureName)
	}
	if mjesto != "" {
		d = append(d, mjesto)
	}
	if len(d) == 0 {
		return "teren, nije razvrstano"
	}
	return strings.Join(d, " · ")
}

// StranaOznaka je naziv polja „preuzeo“ za tu vrstu prometa: kod primke je
// to onaj tko je robu dopremio, kod izdavanja onaj tko ju je odnio
func StranaOznaka(vrsta string) string {
	switch vrsta {
	case PrometPrimka:
		return "Dopremio"
	case PrometIzdano, PrometPrijenos:
		return "Preuzeo"
	case PrometPovrat:
		return "Vratio"
	case PrometUtrosak:
		return "Ugradio"
	case PrometOtpis:
		return "Rashodovao"
	}
	return "Osoba"
}

// NaTerenu javlja stoji li redak na terenu, a ne u skladištu
func (p Promet) NaTerenu() bool { return p.SkladisteID == "" }

// MjestoNaziv je mjesto retka za prikaz
func (p Promet) MjestoNaziv() string {
	if p.SkladisteID != "" {
		if p.SkladisteNaziv != "" {
			return p.SkladisteNaziv
		}
		return "skladište"
	}
	return "teren · " + nazivTerena(p.AreaID, p.AreaName, p.SectionCode, p.StructureName, p.Mjesto)
}

// Teren vraća mjesto retka na terenu
func (p Promet) Teren() MjestoTerena {
	return MjestoTerena{AreaID: p.AreaID, SectionCode: p.SectionCode, StructureID: p.StructureID, Mjesto: p.Mjesto}
}

// Stanje je količina jedne vrste u jednom obliku na jednom mjestu
type Stanje struct {
	SkladisteID string  `json:"skladiste_id,omitempty"`
	AreaID      int     `json:"area_id,omitempty"`
	SectionCode string  `json:"section_code,omitempty"`
	StructureID string  `json:"structure_id,omitempty"`
	Mjesto      string  `json:"mjesto,omitempty"`
	VrstaID     string  `json:"vrsta_id"`
	Oblik       string  `json:"oblik"`
	Kolicina    float64 `json:"kolicina"`

	// Izvedeno pri čitanju
	AreaName      string `json:"-"`
	StructureName string `json:"-"`

	// Samo na terenu: skladište koje je zadnje izdalo tu vrstu na to mjesto i
	// prvi dan kad je stigla (crtež 19a, 6 · Na terenu)
	IzdaloID    string    `json:"-"`
	IzdaloNaziv string    `json:"-"`
	Od          time.Time `json:"-"`

	// Samo na terenu: obrana uz koju ondje stoji sva roba retka; prazno kad
	// je roba bez obrane ili više obrana
	JournalID string `json:"-"`
}

// NaslovMjesta je mjesto na terenu bez slobodnog opisa, za naslov kartice
func (s Stanje) NaslovMjesta() string {
	if s.AreaID == 0 && s.SectionCode == "" && s.StructureName == "" {
		return "teren, nije razvrstano"
	}
	return nazivTerena(s.AreaID, s.AreaName, s.SectionCode, s.StructureName, "")
}

// Teren vraća mjesto stanja na terenu
func (s Stanje) Teren() MjestoTerena {
	return MjestoTerena{AreaID: s.AreaID, SectionCode: s.SectionCode, StructureID: s.StructureID, Mjesto: s.Mjesto}
}

// MjestoNaziv je mjesto na terenu za prikaz
func (s Stanje) MjestoNaziv() string {
	return nazivTerena(s.AreaID, s.AreaName, s.SectionCode, s.StructureName, s.Mjesto)
}

// StanjeVrste su količine jedne vrste po oblicima, sa zbrojem
type StanjeVrste struct {
	Vrsta      VrstaSredstva      `json:"vrsta"`
	PoOblicima map[string]float64 `json:"po_oblicima"`
	Ukupno     float64            `json:"ukupno"`
	NaPutu     float64            `json:"na_putu,omitempty"`   // dio zbroja koji je na putu prema sektoru
	Potrebno   float64            `json:"potrebno,omitempty"`  // dodatne potrebe za nabavom, iz zadnjeg popisa
	Skladista  int                `json:"skladista,omitempty"` // u koliko skladišta vrste ima (pregled sektora)
}

// Ima javlja vodi li se išta od te vrste
func (s StanjeVrste) Ima() bool { return s.Ukupno != 0 || s.Potrebno != 0 }

// Oblik vraća količinu u traženom obliku
func (s StanjeVrste) Oblik(o string) float64 { return s.PoOblicima[o] }

// Popis je godišnja inventura jednog skladišta: što je prebrojano na dan,
// koliko je knjiga pokazivala i koliko još treba nabaviti. Zaključenjem se
// razlika proknjiži kao promet, pa knjiga i police kažu isto.
type Popis struct {
	ID          string    `json:"id"`
	SkladisteID string    `json:"skladiste_id"`
	Sektor      string    `json:"sektor"`
	Dan         time.Time `json:"dan"` // stanje na dan, obično 31.12.
	Godina      int       `json:"godina"`

	Stavke []PopisnaStavka `json:"stavke"`

	IzradioID    string     `json:"izradio_id"`
	Izradio      string     `json:"izradio"`
	IzradenoAt   time.Time  `json:"izradeno_at"`
	ZakljucenoAt *time.Time `json:"zakljuceno_at,omitempty"`
	Napomena     string     `json:"napomena,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	SkladisteNaziv string `json:"-"`
	AreaID         int    `json:"-"`
}

// PopisnaStavka je jedan redak popisa
type PopisnaStavka struct {
	VrstaID   string  `json:"vrsta_id"`
	Oblik     string  `json:"oblik"`
	Utvrdjeno float64 `json:"utvrdjeno"`          // prebrojano na polici
	Knjizno   float64 `json:"knjizno"`            // što je knjiga pokazivala pri zaključenju
	Potrebno  float64 `json:"potrebno,omitempty"` // dodatne potrebe za nabavom u godini
	Napomena  string  `json:"napomena,omitempty"`

	// Izvedeno pri čitanju
	VrstaNaziv string `json:"-"`
	Jedinica   string `json:"-"`
	Grupa      string `json:"-"`
	RedniBroj  int    `json:"-"` // redni broj vrste u katalogu, za stupac „R. br.”
	// Dodano: retka u spremljenom nacrtu nema, nego ga je program dodao pri
	// otvaranju s količinom po knjizi, pa ga tek treba prebrojati
	Dodano bool `json:"-"`
	// KnjiznoPrije je knjižno stanje koje je nacrt pokazivao kad je spremljen,
	// a poslije se promijenilo, pa redak treba ponovno prebrojati. Kad promjene
	// nema, prazno je.
	KnjiznoPrije *float64 `json:"-"`
}

// Razlika je koliko popis odstupa od knjige: pozitivno višak, negativno manjak
func (s PopisnaStavka) Razlika() float64 { return s.Utvrdjeno - s.Knjizno }

// UKnjizi javlja ima li retka u knjizi. Redak kojem se knjižno stanje
// promijenilo broji se i kad je sada nula, da ne ostane skriven.
func (s PopisnaStavka) UKnjizi() bool { return s.Knjizno != 0 || s.KnjiznoPrije != nil }

// Zakljucen javlja je li inventura zaključena i proknjižen
func (p Popis) Zakljucen() bool { return p.ZakljucenoAt != nil }

// DanKey je dan popisa u obliku 2006-01-02
func (p Popis) DanKey() string { return p.Dan.In(Zagreb).Format("2006-01-02") }

// Razlika je koliko redaka popisa odstupa od knjige
func (p Popis) Razlika() int {
	n := 0
	for _, s := range p.Stavke {
		if s.Razlika() != 0 {
			n++
		}
	}
	return n
}

func (s PopisnaStavka) imaUpis() bool {
	return !s.Dodano && (s.Utvrdjeno != 0 || s.Potrebno != 0)
}

// Prazan javlja da na popisu nema nijedne upisane količine ni potrebe
func (p Popis) Prazan() bool {
	for _, s := range p.Stavke {
		if s.imaUpis() {
			return false
		}
	}
	return true
}

// StavkaZa vraća redak popisa za vrstu i oblik
func (p Popis) StavkaZa(vrstaID, oblik string) PopisnaStavka {
	for _, s := range p.Stavke {
		if s.VrstaID == vrstaID && s.Oblik == oblik {
			return s
		}
	}
	return PopisnaStavka{VrstaID: vrstaID, Oblik: oblik}
}

// SortirajVrste slaže vrste redom popisa: skupina, pa redni broj
func SortirajVrste(v []VrstaSredstva) {
	poredak := map[string]int{}
	for i, g := range GrupeSredstava {
		poredak[g.ID] = i
	}
	sort.SliceStable(v, func(a, b int) bool {
		ga, gb := poredak[v[a].Grupa], poredak[v[b].Grupa]
		if ga != gb {
			return ga < gb
		}
		if v[a].Redoslijed != v[b].Redoslijed {
			return v[a].Redoslijed < v[b].Redoslijed
		}
		return strings.ToLower(v[a].Naziv) < strings.ToLower(v[b].Naziv)
	})
}

// PostojiGrupa javlja je li skupina poznata
func PostojiGrupa(id string) bool {
	for _, g := range GrupeSredstava {
		if g.ID == id {
			return true
		}
	}
	return false
}

// OznakaSredstva slaže oznaku iz naziva: "Vreće 50x80 cm" → "vrece-50x80-cm"
func OznakaSredstva(naziv string) string {
	zamjene := strings.NewReplacer("č", "c", "ć", "c", "š", "s", "đ", "d", "ž", "z",
		"Č", "c", "Ć", "c", "Š", "s", "Đ", "d", "Ž", "z")
	var b strings.Builder
	crtica := false
	for _, r := range zamjene.Replace(strings.ToLower(strings.TrimSpace(naziv))) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			crtica = false
		default:
			if !crtica && b.Len() > 0 {
				b.WriteByte('-')
				crtica = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// Potreba je što u skladištu treba nabaviti u godini: plan nabave, odvojen
// od inventure. Upisuje se kad se vidi da nešto nedostaje — poslije obrane,
// kad se nešto potroši ili pokvari — a ne tek na godišnjem popisu. U
// tablicu za Glavni centar ide uz stanje na dan kao „dodatne potrebe za
// nabavom u godini“.
type Potreba struct {
	ID          string    `json:"id"` // skladište/godina/vrsta
	SkladisteID string    `json:"skladiste_id"`
	Godina      int       `json:"godina"`
	VrstaID     string    `json:"vrsta_id"`
	Kolicina    float64   `json:"kolicina"`
	Napomena    string    `json:"napomena,omitempty"`
	UserName    string    `json:"user_name,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// PotrebaID slaže ključ potrebe
func PotrebaID(skladisteID string, godina int, vrstaID string) string {
	return skladisteID + "/" + itoa(godina) + "/" + vrstaID
}

// GodinaPotreba je godina nabave za stanje na dan: stanje na 31. prosinca
// nosi potrebe za iduću godinu, kako tablica za Glavni centar i traži;
// stanje usred godine nosi potrebe za tu godinu
func GodinaPotreba(dan time.Time) int {
	if dan.Month() == time.December && dan.Day() == 31 {
		return dan.Year() + 1
	}
	return dan.Year()
}
