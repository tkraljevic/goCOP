package models

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Sector je ustrojstvena jedinica sa svojim centrom obrane. Razina 1 je
// krovna jedinica organizacije (kod Hrvatskih voda Direkcija s Glavnim
// centrom), razina 2 su sektori (VGO s COP-om). Obje se vode istom tablicom
// jer imaju isti oblik: jedinica, centar, adresa i kontakti.
type Sector struct {
	ID        string `json:"id"`         // A, B, C, D, E, F ili DIREKCIJA
	Name      string `json:"name"`       // npr. "Sektor B — Dunav i donja Drava"
	VgoName   string `json:"vgo_name"`   // npr. "VGO za Dunav i donju Dravu, Osijek"
	CenterCop string `json:"center_cop"` // npr. "COP Osijek"
	Address   string `json:"address"`
	Phone     string `json:"phone"` // telefon centra obrane
	Email     string `json:"email"`
	VgoPhone  string `json:"vgo_phone,omitempty"` // telefon odjela (VGO), ide na memorandum uz naziv odjela
	Level     int    `json:"level"`               // 1 krovna jedinica, 2 sektor (zadano)
}

// IsLevel1 javlja je li jedinica krovna (razina 1)
func (s Sector) IsLevel1() bool { return s.Level == 1 }

// Area predstavlja branjeno područje (mali sliv / VGI)
type Area struct {
	ID             int    `json:"id"`                         // 1 do 34
	SectorID       string `json:"sector_id"`                  // A do F
	Name           string `json:"name"`                       // npr. "Mali sliv Vuka", "Mali sliv Bistra"
	VgiName        string `json:"vgi_name"`                   // npr. "VGI Vuka, Osijek"
	Subcenter      string `json:"subcenter"`                  // npr. "Podcentar Osijek"
	VgiPhone       string `json:"vgi_phone,omitempty"`        // telefon ispostave, ide na dokumente vodočuvara
	ContractorName string `json:"contractor_name,omitempty"`  // ugovorna pravna osoba za obranu
	DirectToSector bool   `json:"direct_to_sector,omitempty"` // bez ispostave: pripada izravno sektoru (npr. B.34)
	// Latitude i Longitude su točka po kojoj se za područje dohvaćaju
	// vremenske prilike (Open-Meteo), npr. sjedište ispostave; nula = nema
	Latitude  float64 `json:"latitude,omitempty"`
	Longitude float64 `json:"longitude,omitempty"`
	// Adrese i veze ispostave i podcentra za zaglavlje akata koje potpisuje
	// rukovoditelj područja (npr. "Primjerna 5, 31000 Primjerovo"); prazno
	// = nije upisano, pa zaglavlje nosi samo naziv i mjesto
	VgiAddress       string `json:"vgi_address,omitempty"`
	SubcenterAddress string `json:"subcenter_address,omitempty"`
	SubcenterPhone   string `json:"subcenter_phone,omitempty"`
	SubcenterEmail   string `json:"subcenter_email,omitempty"`
}

// ImaKoordinate javlja je li za područje upisana točka za vremenske prilike
func (a Area) ImaKoordinate() bool { return a.Latitude != 0 && a.Longitude != 0 }

// SectionInfo predstavlja sažeti opis dionice
type SectionInfo struct {
	Code        string `json:"code"`        // npr. "B.15.1"
	AreaID      int    `json:"area_id"`     // 15
	SectorID    string `json:"sector_id"`   // "B"
	Watercourse string `json:"watercourse"` // npr. "Vuka"
	Description string `json:"description"` // opis dionice
}

// GaugeItem je mjerodavni vodomjer kako stoji u dokumentaciji: naziv i pragovi
// kao tekst. Iz njega punjenje izvodi postaju u registru; sam tekst ostaje uz
// poddionicu kao izvorni zapis i kao kriterij koji nije vodomjer (kota na
// mostu, pravilnik retencije).
type GaugeItem struct {
	StationName string `json:"station_name"` // npr. "Vukovar , rkm 1.333,45 (76,19)"
	PrepCm      string `json:"prep_cm"`      // Pripremno stanje (P) npr. "+530"
	RegularCm   string `json:"regular_cm"`   // Redovna obrana (R) npr. "+580"
	EmergCm     string `json:"emerg_cm"`     // Izvanredna obrana (I) npr. "+630"
	CriticalCm  string `json:"critical_cm"`  // Izvanredno stanje (IS) npr. "+680"
	RecordCm    string `json:"record_cm"`    // Najviši ikad (M) npr. "+769 (26.06.1965.)"
	Notes       string `json:"notes"`        // Napomena
	FromText    bool   `json:"-"`            // pročitan iz proznog retka, ne iz tablice (samo pri prijepisu)
}

// Section je štićena dionica: šifra i područje, a sve ostalo živi u
// poddionicama. Dionica s jednim vodotokom ima jednu poddionicu; ista je
// građa za sve, pa nema ravnih polja koja bi ponavljala poddionicu.
//
// Stupci description, watercourse_code, bank, rkm_from i rkm_to u tablici su
// izvedeni iz prve poddionice radi popisa i pretrage; pišu se pri svakom
// upisu i nitko ih ne uređuje zasebno.
type Section struct {
	// Necitljivo su dijelovi zapisa koji se nisu dali pročitati; takav se ne sprema
	Necitljivo Necitljivo `json:"-"`

	Code     string `json:"code"`      // npr. "B.15.1" (primarni ključ)
	AreaID   int    `json:"area_id"`   // npr. 15
	SectorID string `json:"sector_id"` // izveden iz područja

	// Opis se slaže iz poddionica; kad ga netko prepiše rukom, ostaje njegov
	Description       string `json:"description"`
	DescriptionCustom bool   `json:"description_custom"`

	LengthKm     *float64 `json:"length_km,omitempty"`     // ukupna duljina dionice
	EmbankmentKm *float64 `json:"embankment_km,omitempty"` // ukupno nasipa

	Parts []SectionPart `json:"parts"`
	Notes string        `json:"notes"`

	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`

	// Izvedeno pri čitanju
	WatercourseCode string           `json:"watercourse_code,omitempty"` // voda prve poddionice
	WatercourseName string           `json:"watercourse_name,omitempty"`
	AreaName        string           `json:"area_name,omitempty"`
	SectorName      string           `json:"sector_name,omitempty"`
	Personnel       []SectionOfficer `json:"personnel,omitempty"`
}

// PrviUpisDionice je jedan od nezavisnih prvih upisa ili prvih izmjena iste
// šifre dionice s različitih računala prije razmjene.
type PrviUpisDionice struct {
	NodeID      string
	Description string
	CreatedAt   time.Time
}

// SukobNoveDionice opisuje dionicu čija je prva verzija u knjizi nastala
// nezavisno na dva ili više računala prije razmjene (nov upis ili prva
// izmjena dionice iz početnih podataka).
type SukobNoveDionice struct {
	Code      string
	PrviUpisi []PrviUpisDionice
}

// RanijiUpisi vraća ranije nezavisne upise iste šifre preko kojih je ostao
// noviji upis.
func (s SukobNoveDionice) RanijiUpisi() []PrviUpisDionice {
	if len(s.PrviUpisi) <= 1 {
		return nil
	}
	return s.PrviUpisi[:len(s.PrviUpisi)-1]
}

// UpisObjektaNaDrugom opisuje nezavisni upis objekta s istom šifrom na
// računalu prije razmjene (pod istom ili drugom oznakom objekta).
type UpisObjektaNaDrugom struct {
	NodeID    string
	Name      string
	CreatedAt time.Time
}

// SukobNovogObjekta opisuje objekt koji je prije razmjene upisan na dva ili
// više računala: bilo pod istom oznakom (nezavisne prve verzije istog objekta,
// RazliciteOznake == false), bilo pod različitim oznakama s istom šifrom iz
// ranijeg izdanja (RazliciteOznake == true).
type SukobNovogObjekta struct {
	StructureID     string
	Code            string
	RazliciteOznake bool
	Upisi           []UpisObjektaNaDrugom
}

// RanijiUpisi vraća ranije nezavisne prve upise iste oznake objekta preko
// kojih je ostao noviji upis.
func (s SukobNovogObjekta) RanijiUpisi() []UpisObjektaNaDrugom {
	if len(s.Upisi) <= 1 {
		return nil
	}
	return s.Upisi[:len(s.Upisi)-1]
}

// SectionPart je poddionica: jedna voda s jednim obuhvatom, i sve što se na
// tom obuhvatu štiti — ugroženo područje, mjerodavni vodomjeri, objekti i
// nasipi. Ista voda u dva retka Privitka (lijevi pa desni nasip) jedna je
// poddionica s dva nasipa.
type SectionPart struct {
	Seq             int      `json:"seq"`                        // redni broj u dionici, od 1
	WatercourseCode string   `json:"watercourse_code,omitempty"` // voda iz registra
	WatercourseName string   `json:"watercourse_name,omitempty"` // izvedeno pri čitanju
	StationingKind  string   `json:"stationing_kind,omitempty"`  // rkm, pkm, bkm, kkm
	KmFrom          *float64 `json:"km_from,omitempty"`
	KmTo            *float64 `json:"km_to,omitempty"`
	Bank            string   `json:"bank,omitempty"` // L, D, LD
	Extent          string   `json:"extent,omitempty"`
	LengthKm        *float64 `json:"length_km,omitempty"`

	// Izvorni tekst iz dokumentacije, kad poddionica iz nje potječe
	Description   string `json:"description,omitempty"`
	ProtectedText string `json:"protected_text,omitempty"`
	Unaligned     bool   `json:"unaligned,omitempty"` // stupci Privitka nisu se poravnali pri prijepisu

	Territories []PartTerritory  `json:"territories,omitempty"`
	StationIDs  []string         `json:"station_ids,omitempty"`
	Gauges      []GaugeItem      `json:"gauges,omitempty"` // izvorni zapis vodomjera i kriterija
	Objects     []PartObject     `json:"objects,omitempty"`
	Embankments []PartEmbankment `json:"embankments,omitempty"`
}

// PartTerritory je ugroženo naselje, općina ili grad poddionice
type PartTerritory struct {
	CountyID       int  `json:"county_id"`
	MunicipalityID int  `json:"municipality_id"`
	SettlementID   *int `json:"settlement_id,omitempty"`

	// OnEmbankment je nasip uz koji Privitak navodi ovo naselje. Prazno je kad
	// dionica nema nasipa ili kad podjela nije poznata — tada naselje pripada
	// cijeloj poddionici, kako je i bilo prije podjele.
	OnEmbankment string `json:"on_embankment,omitempty"`
}

// PartObject je objekt na poddionici: naš objekt iz registra (crpna stanica,
// ustava, sifon, čep ili propust kroz nasip) vezan je preko StructureID;
// mostovi i cestovni propusti tuđi su i ostaju samo redak s nazivom.
//
// Redak koji imenuje vodu — „ušće p. Karašice”, „ušće Šarkanjskog Dun.” —
// vezan je na registar voda preko WatercourseCode. Objekt iz registra smije
// pripadati drugom području: CS Budžak vodi Mali sliv Baranja, a stoji i na
// dionici B.34.1.
type PartObject struct {
	StructureID     string   `json:"structure_id,omitempty"`
	WatercourseCode string   `json:"watercourse_code,omitempty"`
	Bank            string   `json:"bank,omitempty"`
	StationingKind  string   `json:"stationing_kind,omitempty"` // rkm, pkm, bkm, kkm, nkm
	Stationing      *float64 `json:"stationing,omitempty"`      // km
	StationingText  string   `json:"stationing_text,omitempty"` // kako je zapisano: "rkm 1+825"
	Name            string   `json:"name"`
	OnEmbankment    string   `json:"on_embankment,omitempty"` // naziv nasipa po kojem je stacioniran

	// NewRecord je zapis koji obrazac traži da se upiše u registar pri
	// spremanju dionice; nakon upisa redak nosi vezu, a ovo se briše.
	NewRecord *NewRegistryRecord `json:"new_record,omitempty"`

	// Izvedeno pri čitanju
	StructureName   string `json:"-"`
	StructureKind   string `json:"-"`
	WatercourseName string `json:"-"`
}

// NewRegistryRecord je novi objekt ili nova voda upisana iz retka dionice
type NewRegistryRecord struct {
	Registry string `json:"registry"` // RegistryStructure ili RegistryWatercourse
	Kind     string `json:"kind"`     // vrsta objekta (CRPNA_STANICA…) ili vode (potok…)
	Name     string `json:"name"`     // naziv u registru, bez vrste kod vode
}

// Registri u koje redak dionice smije upisati novi zapis
const (
	RegistryStructure   = "objekt"
	RegistryWatercourse = "voda"
)

// PartEmbankment je nasip ili brana na poddionici: građevina je u registru
// objekata, a ovdje stoji njezin odsjek na ovom obuhvatu
type PartEmbankment struct {
	StructureID string   `json:"structure_id,omitempty"`
	Name        string   `json:"name"` // naziv iz dokumentacije, i kad je vezan
	WaterKind   string   `json:"water_kind,omitempty"`
	WaterFrom   *float64 `json:"water_from,omitempty"` // uz vodu
	WaterTo     *float64 `json:"water_to,omitempty"`
	EmbFrom     *float64 `json:"emb_from,omitempty"` // po nasipu
	EmbTo       *float64 `json:"emb_to,omitempty"`
	LengthKm    *float64 `json:"length_km,omitempty"`
	Data        string   `json:"data,omitempty"` // izvorni zapis

	// ProtectedText je ugroženo područje kako ga Privitak navodi uz ovaj
	// nasip; poddionica nastala spajanjem više redaka nosi zbroj svih.
	ProtectedText string `json:"protected_text,omitempty"`

	// UgrozenoPoddionice: uz ovaj nasip vrijede i naselja upisana za cijelu
	// poddionicu, bez nasipa. Tako se ista naselja ne upisuju uz svaki nasip
	// posebno (B.34.14, poddionica 2). Zadano je isključeno: nasip tada
	// pokazuje samo svoja naselja. Stariji program (0.0.45 i niže) pri
	// vlastitom spremanju dionice polje ne čuva, pa se kvačice uključuju kad
	// su svi čvorovi nadograđeni; naselja se pritom ne gube.
	UgrozenoPoddionice bool `json:"ugrozeno_poddionice,omitempty"`

	// Izvedeno pri čitanju
	StructureKind string `json:"-"`
}

// Oznake obale za obrazac
var Banks = []struct{ Code, Label string }{{"L", "lijeva obala"}, {"D", "desna obala"}, {"LD", "obje obale"}}

// FirstPart vraća prvu poddionicu, ili praznu kad ih nema
func (s Section) FirstPart() SectionPart {
	if len(s.Parts) > 0 {
		return s.Parts[0]
	}
	return SectionPart{}
}

// Bank je obala prve poddionice, za popise
func (s Section) Bank() string { return s.FirstPart().Bank }

// RkmFrom i RkmTo su raspon prve poddionice, za popise
func (s Section) RkmFrom() *float64 { return s.FirstPart().KmFrom }
func (s Section) RkmTo() *float64   { return s.FirstPart().KmTo }

// Length je ukupna duljina: upisana, ili zbroj poddionica
func (s Section) Length() float64 {
	if s.LengthKm != nil {
		return *s.LengthKm
	}
	sum := 0.0
	for _, p := range s.Parts {
		sum += p.Length()
	}
	return sum
}

// EmbankmentLength je ukupno nasipa: upisano, ili zbroj odsjeka
func (s Section) EmbankmentLength() float64 {
	if s.EmbankmentKm != nil {
		return *s.EmbankmentKm
	}
	sum := 0.0
	for _, p := range s.Parts {
		for _, e := range p.Embankments {
			if e.LengthKm != nil {
				sum += *e.LengthKm
			}
		}
	}
	return sum
}

// ComposeDescription slaže opis iz poddionica, kako ga i Privitak piše:
// voda, obala; obuhvat; stacionaža; (duljina). Više poddionica odvaja se točkom.
func (s Section) ComposeDescription() string {
	var parts []string
	for _, p := range s.Parts {
		parts = append(parts, p.Compose())
	}
	out := strings.Join(parts, " · ")
	if len(s.Parts) > 1 && s.Length() > 0 {
		out += fmt.Sprintf(" (%s km ukupno)", fmtKm(s.Length()))
	}
	return out
}

// EffectiveDescription je opis kakav se prikazuje: ručni kad postoji, inače
// složeni. Složeni se pri upisu sprema s nazivima voda, pa ima prednost pred
// slaganjem iz poddionica koje nazive još nisu dobile.
func (s Section) EffectiveDescription() string {
	if strings.TrimSpace(s.Description) != "" {
		return s.Description
	}
	return s.ComposeDescription()
}

// SkratiOpisDionice vraća opis dionice bez stacionaže i duljine, samo vodu,
// obalu i obuhvat, kako ih historijat letve pokazuje uz šifru (Odluke
// (13. 10. 2026.)). Opis se ne rastavlja po poljima, jer može biti upisan
// rukom ili preuzet iz Privitka, a obuhvat u Privitku zna imati i
// točku-zarez. Zato se skida samo ono što ComposeDescription dopisuje na kraj
// svake poddionice i na kraj cijelog opisa.
func SkratiOpisDionice(opis string) string {
	opis = ukupnaDuljina.ReplaceAllString(strings.TrimSpace(opis), "")
	var kratke []string
	for _, p := range strings.Split(opis, " · ") {
		if k := bezStacionaze(p); k != "" {
			kratke = append(kratke, k)
		}
	}
	return strings.Join(kratke, " · ")
}

// bezStacionaze skida s kraja poddionice dijelove koji su u cijelosti
// stacionaža ili duljina, npr. "rkm 0+000 - 36+900" i "(36,900 km)".
// Stacionaža usred obuhvata ostaje, jer je dio opisa mjesta.
func bezStacionaze(poddionica string) string {
	dijelovi := strings.Split(poddionica, ";")
	n := len(dijelovi)
	for n > 0 && stacionazaIliDuljina.MatchString(strings.TrimSpace(dijelovi[n-1])) {
		n--
	}
	return strings.TrimSpace(strings.Join(dijelovi[:n], ";"))
}

// Oznake koje opis dionice nosi na kraju. Zapisi iz Privitka imaju i
// crticu – umjesto -, razmak u zagradi ili stacionažu rastavljenu
// točkom-zarezom ("rkm 29+300; 72+900"), pa ih izrazi primaju.
var (
	ukupnaDuljina        = regexp.MustCompile(`\s*\(\s*\d+(?:,\d+)?\s*km ukupno\)$`)
	stacionazaIliDuljina = regexp.MustCompile(`^(?:\p{L}*\s*\d+\+\d{3}(?:\s*[-–]\s*(?:\d+\+\d{3})?)?|\(\s*\d+(?:,\d+)?\s*km\))$`)
)

// AllStationIDs su vodomjeri svih poddionica, bez ponavljanja
func (s Section) AllStationIDs() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range s.Parts {
		for _, id := range p.StationIDs {
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// AllStructureIDs su objekti i nasipi iz registra na svim poddionicama
func (s Section) AllStructureIDs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, p := range s.Parts {
		for _, o := range p.Objects {
			add(o.StructureID)
		}
		for _, e := range p.Embankments {
			add(e.StructureID)
		}
	}
	return out
}

// AllTerritories su ugrožena područja svih poddionica, bez ponavljanja
func (s Section) AllTerritories() []PartTerritory {
	var out []PartTerritory
	seen := map[string]bool{}
	for _, p := range s.Parts {
		for _, t := range p.Territories {
			k := t.Key()
			if !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// Key jednoznačno označava teritorij
func (t PartTerritory) Key() string {
	if t.SettlementID != nil {
		return fmt.Sprintf("%d/%d/%d", t.CountyID, t.MunicipalityID, *t.SettlementID)
	}
	return fmt.Sprintf("%d/%d", t.CountyID, t.MunicipalityID)
}

// ProtectedSummary spaja ugroženo područje svih poddionica, za popise
func (s Section) ProtectedSummary() string {
	var out []string
	seen := map[string]bool{}
	for _, p := range s.Parts {
		if t := strings.TrimSpace(p.ProtectedText); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return strings.Join(out, "; ")
}

// ObjectCount, EmbankmentCount i GaugeCount broje kroz sve poddionice
func (s Section) ObjectCount() int {
	n := 0
	for _, p := range s.Parts {
		n += len(p.Objects)
	}
	return n
}

func (s Section) EmbankmentCount() int {
	n := 0
	for _, p := range s.Parts {
		n += len(p.Embankments)
	}
	return n
}

func (s Section) GaugeCount() int { return len(s.AllStationIDs()) }

// Unaligned javlja ima li dionica poddionicu s neporavnanim stupcima
func (s Section) Unaligned() bool {
	for _, p := range s.Parts {
		if p.Unaligned {
			return true
		}
	}
	return false
}

// Length je duljina poddionice: upisana, ili iz raspona
func (p SectionPart) Length() float64 {
	if p.LengthKm != nil {
		return *p.LengthKm
	}
	if p.KmFrom != nil && p.KmTo != nil {
		d := *p.KmTo - *p.KmFrom
		if d < 0 {
			d = -d
		}
		return d
	}
	return 0
}

// Compose slaže opis poddionice kako ga Privitak piše
func (p SectionPart) Compose() string {
	var segs []string
	head := p.WatercourseName
	if head == "" {
		head = p.WatercourseCode
	}
	if b := BankShort(p.Bank); b != "" {
		head += ", " + b
	}
	if head != "" {
		segs = append(segs, head)
	}
	if p.Extent != "" {
		segs = append(segs, p.Extent)
	}
	if p.KmFrom != nil && p.KmTo != nil {
		segs = append(segs, fmt.Sprintf("%s %s - %s", p.StationingKind, fmtStationing(*p.KmFrom), fmtStationing(*p.KmTo)))
	}
	if l := p.Length(); l > 0 {
		segs = append(segs, fmt.Sprintf("(%s km)", fmtKm(l)))
	}
	if len(segs) == 0 {
		return p.Description
	}
	return strings.Join(segs, "; ")
}

// BankShort vraća obalu kako je Privitak krati
func BankShort(bank string) string {
	switch bank {
	case "L":
		return "l.o."
	case "D":
		return "d.o."
	case "LD":
		return "l.o. i d.o."
	}
	return ""
}

// RangeLabel vraća raspon stacionaže poddionice za prikaz: "pkm 0+000 – 32+490"
func (p SectionPart) RangeLabel() string {
	if p.KmFrom == nil || p.KmTo == nil {
		return ""
	}
	return strings.TrimSpace(p.StationingKind + " " + fmtStationing(*p.KmFrom) + " – " + fmtStationing(*p.KmTo))
}

// fmtStationing piše kilometre kao "12+450"
func fmtStationing(km float64) string {
	whole := int(km)
	m := int((km-float64(whole))*1000 + 0.5)
	if m >= 1000 {
		whole++
		m -= 1000
	}
	return fmt.Sprintf("%d+%03d", whole, m)
}

// FormatKm piše kilometre s tri decimale i zarezom, kako ih dokumentacija piše
func FormatKm(km float64) string { return fmtKm(km) }

// FormatStationing piše kilometre kao "12+450"
func FormatStationing(km float64) string { return fmtStationing(km) }

// fmtKm piše kilometre s tri decimale i zarezom, kako ih dokumentacija piše
func fmtKm(km float64) string {
	return strings.Replace(fmt.Sprintf("%.3f", km), ".", ",", 1)
}

// SVrstomStacionaze vraća poddionicu u kojoj objekt i nasip bez svoje vrste
// stacionaže imaju vrstu poddionice, a stacionaža objekta zapisana bez vrste
// („12+450”) dobiva je ispred. Tako se prikazuju i spajaju s nasipom kao da
// je vrsta upisana; spremljeni zapis ostaje kakav jest.
func (p SectionPart) SVrstomStacionaze() SectionPart {
	p.Objects = slices.Clone(p.Objects)
	for i := range p.Objects {
		o := &p.Objects[i]
		if o.StationingKind == "" {
			o.StationingKind = vrstaIzZapisa(o.StationingText)
		}
		if o.StationingKind == "" {
			o.StationingKind = p.StationingKind
		}
		if t := o.StationingText; t != "" && o.StationingKind != "" && !reSlovo.MatchString(t) {
			o.StationingText = o.StationingKind + " " + t
		}
	}
	p.Embankments = slices.Clone(p.Embankments)
	for i := range p.Embankments {
		if p.Embankments[i].WaterKind == "" {
			p.Embankments[i].WaterKind = p.StationingKind
		}
	}
	return p
}

// vrstaIzZapisa: „rkm” iz „rkm 1428+010”, prazno za „1428+010”; isto
// pravilo kao u obrascu dionice
func vrstaIzZapisa(t string) string {
	if m := reVrstaIzZapisa.FindStringSubmatch(t); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

var (
	reVrstaIzZapisa = regexp.MustCompile(`(?i)^([a-z]+)\s`)
	reSlovo         = regexp.MustCompile(`^[a-z]`)
)

// Stationing vraća stacionažu objekta za prikaz
func (o PartObject) StationingLabel() string {
	if o.StationingText != "" {
		return o.StationingText
	}
	if o.Stationing != nil {
		return strings.TrimSpace(o.StationingKind + " " + fmtStationing(*o.Stationing))
	}
	return ""
}

// Range vraća odsjek nasipa za prikaz
func (e PartEmbankment) Range() string {
	var segs []string
	if e.WaterFrom != nil && e.WaterTo != nil {
		segs = append(segs, fmt.Sprintf("%s %s - %s", e.WaterKind, fmtStationing(*e.WaterFrom), fmtStationing(*e.WaterTo)))
	}
	if e.EmbFrom != nil && e.EmbTo != nil {
		segs = append(segs, fmt.Sprintf("nkm %s - %s", fmtStationing(*e.EmbFrom), fmtStationing(*e.EmbTo)))
	}
	if e.LengthKm != nil {
		segs = append(segs, fmt.Sprintf("(%s km)", fmtKm(*e.LengthKm)))
	}
	if len(segs) == 0 {
		return e.Data
	}
	return strings.Join(segs, "; ")
}

// IsGauge javlja je li zapis mjerilo vodostaja (letva, kota na mostu ili
// brani), a ne uputa: pravilnik retencije, "prema prognozi", pravilo
// upravljanja. Upute vrijede za ljude na dionici, ali se iz njih ne stvara
// vodomjerna postaja; što je mjerilo, a nema ni stacionažu ni prag, odbacuje
// punjenje registra postaja.
func (g GaugeItem) IsGauge() bool {
	name := strings.TrimSpace(g.StationName)
	if name == "" {
		return false
	}
	for _, p := range []string{"R:", "P =", "P=", "Prema ", "V na brani", "Po pravilniku", "upravljanje"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// SectionOfficer predstavlja djelatnika zaduženog za dionicu ili pripadajuće branjeno područje
// OfficerGroup je skupina zaduženih iste razine ovlasti. Kartica ih dijeli jer
// se na njoj traži jedno ime — najčešće rukovoditelj dionice — a ne čita se
// popis od dvadesetak ljudi redom.
type OfficerGroup struct {
	Label   string
	Rank    int
	Members []SectionOfficer
}

// PersonnelByLevel dijeli zadužene po razini, redom kojim su već složeni
// (odozgo prema dionici, pa teren). Naslov skupine uz razinu nosi i ono što ta
// razina znači, nazivima koje organizacija koristi.
func (s Section) PersonnelByLevel() []OfficerGroup {
	t := Terms()
	znacenje := map[int]string{
		1: t.Get("org"),
		2: t.Lower("sektor"),
		3: t.Lower("podrucje"),
		4: "dionica",
	}
	var out []OfficerGroup
	for _, o := range s.Personnel {
		if n := len(out); n > 0 && out[n-1].Rank == o.Rank {
			out[n-1].Members = append(out[n-1].Members, o)
			continue
		}
		label := o.RoleGroup
		if z := znacenje[o.Rank]; z != "" && label != "" {
			label += " — " + z
		}
		out = append(out, OfficerGroup{Label: label, Rank: o.Rank, Members: []SectionOfficer{o}})
	}
	return out
}

type SectionOfficer struct {
	UserID      string `json:"user_id"`
	FullName    string `json:"full_name"`
	Title       string `json:"title"`
	DutyTitle   string `json:"duty_title"`
	Role        string `json:"role"`
	RoleLabel   string `json:"role_label"`
	RoleGroup   string `json:"role_group"` // "Razina 2", "Teren" — po katalogu uloga
	Rank        int    `json:"rank"`       // 1 uprava … 5 teren i ostali; određuje poredak
	Phone       string `json:"phone"`
	MobilePhone string `json:"mobile_phone"`
	Email       string `json:"email"`
	OrgName     string `json:"org_name"`
}

// OsStacionaze kaže mjeri li se stacionaža uz vodu ili uz nasip.
//
// Na istoj dionici stoje obje: crpna stanica ima rkm uz rijeku i kkm uz kanal,
// a nasip svoj nkm. Kad su svi brojevi iste boje, oko ih čita kao jedan niz i
// traži zašto 1419+900 stoji do 1+650. Voda je plava, nasip zelen.
func OsStacionaze(oznaka string) string {
	o := strings.ToLower(strings.TrimSpace(oznaka))
	if i := strings.IndexAny(o, " \t"); i > 0 {
		o = o[:i]
	}
	switch o {
	case "rkm", "pkm", "bkm", "kkm":
		return "voda"
	case "nkm", "km":
		return "nasip"
	}
	return ""
}

// RangeDijelovi razlaže odsjek nasipa na komade, da svaki dobije boju svoje
// osi. Range ih spaja u jedan niz znakova, što je dobro za ispis ali ne i za
// prikaz u kojem se rkm i nkm razlikuju bojom.
//
// Duljina ispada: nije stacionaža, nema os, a u zaglavlju kartice ionako stoji
// zasebno — u nizu bi se ispisala dvaput.
func (e PartEmbankment) RangeDijelovi() []string {
	r := e.Range()
	if r == "" {
		return nil
	}
	var out []string
	for _, d := range strings.Split(r, ";") {
		d = strings.TrimSpace(d)
		if d == "" || strings.HasPrefix(d, "(") {
			continue
		}
		out = append(out, d)
	}
	return out
}
