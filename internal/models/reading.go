package models

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Reading je jedno očitanje vodostaja na letvi. Letva pripada ili vodomjernoj
// postaji (StationID) ili objektu — crpnoj stanici, ustavi (StructureID);
// nikad oboma. Sva tri oblika iz Baranje (vodostaj na CS, uzvodni/nizvodni na
// ustavi, ostali vodomjeri) idu u isti tok: razlikuje ih samo što je popunjeno.
//
// Source govori KAKO je vrijednost dobivena (ručno očitanje, automatska
// postaja, uvoz bez poznatog načina), Origin ODAKLE zapis potječe (goCOP,
// evidencija VGI Baranja…). Uvezeno ručno očitanje ostaje RUČNO — to je
// informacija koju prognoza treba — a Origin i SourceRef čuvaju trag uvoza.
type Reading struct {
	ID          uuid.UUID `json:"id"`
	StationID   string    `json:"station_id,omitempty"`
	StructureID string    `json:"structure_id,omitempty"`
	MeasuredAt  time.Time `json:"measured_at"` // UTC; prikaz u hrvatskom vremenu

	LevelCm  *int `json:"level_cm,omitempty"`  // vodostaj; na ustavi uzvodni
	Level2Cm *int `json:"level2_cm,omitempty"` // nizvodni vodostaj na ustavi
	// SirovoCm je vodostaj kako ga je poslao mjerni uređaj, kad je preuzeto
	// očitanje ispravljeno po ručnom (IspravakTelemetrije). LevelCm je tada
	// ispravljena vrijednost; prazno znači da očitanje nije ispravljano.
	SirovoCm *int `json:"sirovo_cm,omitempty"`
	// Program stoji samo na verziji koju je upisao automatski ispravak programa.
	Program *UpisPrograma `json:"program,omitempty"`
	// Jedinica je u čemu je vodostaj upisan na akumulaciji i retenciji
	// (Jedinica*), da obrazac idući put ponudi istu; prazno na ostalim letvama
	// i u starijim očitanjima. Novo polje (prosinac 2026.): stariji program ga
	// ne zna, a pri izmjeni ga čuva (ledger.spojiNepoznata).
	Jedinica string `json:"jedinica,omitempty"`

	// Uz vodostaj se na letvi zna očitati i temperatura vode, a pri
	// hidrometrijskom mjerenju i protok. Izmjereni protok je mjerenje, za
	// razliku od procjene iz HQ krivulje koja se računa pri prikazu.
	TempC   *float64 `json:"temp_c,omitempty"`   // temperatura vode, °C
	FlowM3s *float64 `json:"flow_m3s,omitempty"` // izmjereni protok, m³/s
	// RainMm je kiša izmjerena na kišomjeru uz letvu (Borovik), u mm. Očitava
	// se ujutro i vrijedi za prethodni dan; prazno nije isto što i 0 mm.
	RainMm *float64 `json:"rain_mm,omitempty"`
	// Led je ledena pojava na letvi (Led*), a LedPosto postotak površine pod
	// plovećim ledom uz ledohod. Novo polje (prosinac 2026.): stariji program
	// ga ne zna, a pri izmjeni ga čuva (ledger.spojiNepoznata).
	Led      string `json:"led,omitempty"`
	LedPosto *int   `json:"led_posto,omitempty"`
	// Svaka veličina nosi svoju bilješku: ono što vrijedi uz vodostaj (očitan
	// maksimum, voda preko letve) nema smisla uz temperaturu ili protok.
	TempNote   string `json:"temp_note,omitempty"`   // uz temperaturu, npr. led uz obalu
	FlowMethod string `json:"flow_method,omitempty"` // kako je protok izmjeren, FlowMethod*
	FlowNote   string `json:"flow_note,omitempty"`   // uz protok, npr. mjerni profil

	// Quality kaže je li vrijednost izmjerena na ovoj letvi ili dobivena
	// računom iz druge postaje. Prazno je izmjereno: takvi su svi zapisi
	// zatečeni prije nego što se razlika počela bilježiti. Rekonstruirano
	// očitanje ne smije se čitati kao mjerenje ove letve.
	Quality     string `json:"quality,omitempty"`      // Quality*
	DerivedFrom string `json:"derived_from,omitempty"` // odakle je preračunato, npr. "postaja Bezdan"
	Method      string `json:"method,omitempty"`       // kako: formula, korekcija, razdoblje valjanosti

	Source    string `json:"source"`               // ReadingSource*
	Origin    string `json:"origin,omitempty"`     // GOCOP, DIRECTUS_BP16 …
	SourceRef string `json:"source_ref,omitempty"` // npr. directus:vodostaji_na_crpnim_stanicama:26860
	Observer  string `json:"observer,omitempty"`   // tko je očitao, kako je zapisano
	UserID    string `json:"user_id,omitempty"`    // korisnik goCOP-a koji je upisao
	// ObrisaoID je korisnik goCOP-a koji je očitanje obrisao. Stoji samo u
	// verziji brisanja (spomeniku), da Događanja uz precrtano očitanje
	// iznad praga napišu tko ga je obrisao. Novo polje (prosinac 2026.):
	// spomenik starijeg programa ga nema, pa se zna samo kad.
	ObrisaoID string `json:"obrisao_id,omitempty"`
	// PrekoObjekta je objekt (identifikator) preko čijeg je očitanja upisan
	// ovaj vodostaj letve. Vodostaj stoji samo na letvi, a objekt ga
	// prikazuje (Odluke (29. 11. 2026.), 1 i 5). Prazno: upisano na letvi.
	PrekoObjekta string `json:"preko_objekta,omitempty"`

	StructureState string `json:"structure_state,omitempty"` // stanje crpne stanice, StructureState*
	Gate           string `json:"gate,omitempty"`            // zapornica ustave, Gate*
	// GatePct je koliko je zapornica otvorena, u postocima (1–100); samo uz
	// GateOpen. Prazno: otvorenost nije upisana.
	GatePct  *int `json:"gate_pct,omitempty"`
	AgHours1 *int `json:"ag_hours_1,omitempty"` // sati rada agregata
	AgHours2 *int `json:"ag_hours_2,omitempty"`
	AgHours3 *int `json:"ag_hours_3,omitempty"`
	// AgHoursDalje su sati rada četvrtog agregata i dalje, redom; nil je
	// agregat bez upisa, a praznih na kraju nema (PostaviSateAgregata). Novo
	// polje (prosinac 2026.): stariji program ga ne zna, a pri izmjeni ga
	// čuva (ledger.spojiNepoznata).
	AgHoursDalje []*int `json:"ag_hours_dalje,omitempty"`

	Note string `json:"note,omitempty"`
	// VrstaBiljeske je tvrdnja uz očitanje s posljedicom na brojke — očitan
	// maksimum, voda preko letve, procjena. Pri ulaganju u arhivu postaje
	// bilješka uz vrijednost; bez nje bi se pri pospremanju baze izgubilo
	// upravo ono zbog čega se očitanje i pamti.
	VrstaBiljeske string `json:"vrsta_biljeske,omitempty"`
	// Izdanje je oznaka arhivskog izdanja u koje je ovo očitanje uloženo.
	// Prazno dok nije uloženo. Uloženo se više ne sinkronizira i smije se
	// zaboraviti — isto stoji u arhivi, u 48 bajta umjesto 1.360.
	Izdanje   string    `json:"izdanje,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// KotaCm je vodostaj kakav je u knjizi kad je upisan kao kota (kota_ili_cm.go), a
	// LevelCm iz njega izveden: vodostaj na letvi kad letva ima kotu nule u
	// Trstu, inače ista kota. KotaVrijedi kaže da po toj koti ide stadij, jer
	// letva kotu vodi umjesto vodostaja. Oboje je samo na površini i ne putuje.
	KotaCm      *int `json:"-"`
	KotaVrijedi bool `json:"-"`
	// Jedinica2 i Kota2Cm su jedinica i upisana kota drugog vodostaja u
	// očitanju objekta (Level2Cm). Oba vodostaja objekta stoje na svojim
	// letvama, pa se to sprema uz očitanje svoje letve.
	Jedinica2 string `json:"-"`
	Kota2Cm   *int   `json:"-"`

	// Izvedeno pri čitanju, ne putuje između čvorova
	GaugeName string       `json:"-"`
	Phase     DefensePhase `json:"-"`
	UserName  string       `json:"-"`
	// IzArhive: očitanje je obrisano iz ove baze i pročitano iz arhive
	// vodostaja; ne može se ispraviti ni obrisati
	IzArhive bool `json:"-"`
}

// Načini mjerenja protoka
const (
	FlowMethodADCP     = "ADCP"     // akustični profiler, s čamca ili s mosta
	FlowMethodKrilo    = "KRILO"    // hidrometrijsko krilo
	FlowMethodPlovak   = "PLOVAK"   // plovci, gruba metoda
	FlowMethodProcjena = "PROCJENA" // procijenjeno, nije mjereno
	FlowMethodDrugo    = "DRUGO"
	// Protok koji nitko nije mjerio nego je vodostaj provučen kroz krivulju.
	// Takav protok nosi točno onoliko obavijesti koliko i vodostaj iz kojeg
	// je nastao, pa se mora prepoznati kao izveden i kad ga preuzmemo gotovog
	// s tuđe stranice.
	FlowMethodKrivulja = "KRIVULJA"
)

// FlowMethods su načini mjerenja protoka redom kojim ih obrazac nudi. Krivulje
// nema na popisu: nju čovjek pred letvom ne bira, ona stiže uvozom.
var FlowMethods = []string{FlowMethodADCP, FlowMethodKrilo, FlowMethodPlovak, FlowMethodProcjena, FlowMethodDrugo}

// FlowMethodLabel je naziv načina mjerenja protoka za prikaz
func FlowMethodLabel(m string) string {
	switch m {
	case FlowMethodADCP:
		return "ADCP"
	case FlowMethodKrilo:
		return "hidrometrijsko krilo"
	case FlowMethodPlovak:
		return "plovci"
	case FlowMethodProcjena:
		return "procjena"
	case FlowMethodDrugo:
		return "drugo"
	case FlowMethodKrivulja:
		return "iz krivulje"
	}
	return m
}

// BiljeskaNaseKrivulje stoji uz protok koji je goCOP izračunao iz vodostaja
// svojom krivuljom, jer izvor protoka nije dao (javnivodostaji)
const BiljeskaNaseKrivulje = "izračunat iz vodostaja krivuljom iz arhive goCOP-a, izvor nije dao protok"

// OpisProtoka kaže odakle je protok očitanja, za prikaz iza broja: izmjeren
// (i čime), procijenjen ili izračunat iz krivulje. Protok iz krivulje nije
// izmjeren, pa ga tako ni ne zove; za našu krivulju kaže kratko da je goCOP-ova.
// Uz ispravljeni vodostaj kaže i to (protok_ispravka.go).
func OpisProtoka(metoda, biljeska string) string {
	switch {
	case ProtokIzNaseKrivulje(metoda, biljeska) && biljeska == BiljeskaNaseKrivulje:
		return "iz krivulje goCOP-a, izvor nije dao protok"
	case ProtokIzNaseKrivulje(metoda, biljeska):
		return "iz krivulje goCOP-a, iz ispravljenog vodostaja"
	case strings.HasSuffix(biljeska, BiljeskaNeispravljenogUredjaja):
		return "kako ga je dao izvor, uz neispravljenu vrijednost uređaja"
	}
	var opis string
	switch metoda {
	case FlowMethodKrivulja:
		opis = "iz krivulje"
	case FlowMethodProcjena:
		opis = "procjena"
	case "":
		opis = "izmjereno"
	default:
		opis = "izmjereno, " + FlowMethodLabel(metoda)
	}
	if biljeska != "" {
		opis += " (" + biljeska + ")"
	}
	return opis
}

// JeFlowMethod javlja je li način mjerenja s popisa
func JeFlowMethod(m string) bool {
	for _, x := range FlowMethods {
		if x == m {
			return true
		}
	}
	return false
}

// Načini dobivanja vrijednosti
const (
	ReadingSourceManual    = "RUČNO"
	ReadingSourceAutomatic = "AUTOMATSKI"
	ReadingSourceImport    = "UVOZ"
)

// ReadingSources su načini redom kojim ih obrazac nudi
var ReadingSources = []string{ReadingSourceManual, ReadingSourceAutomatic, ReadingSourceImport}

// Stanja crpne stanice pri očitanju
const (
	StructureStateIdle      = "MIROVANJE"
	StructureStateStarting  = "POKRETANJE"
	StructureStateStopping  = "ZAUSTAVLJANJE"
	StructureStateSiphoning = "SIFONIRANJE"
	StructureStateFault     = "KVAR"
)

var StructureStates = []string{StructureStateIdle, StructureStateStarting, StructureStateStopping, StructureStateSiphoning, StructureStateFault}

// Položaji zapornice ustave
const (
	GateOpen    = "OTVORENA"
	GateClosed  = "ZATVORENA"
	GatePartial = "DJELOMIČNO"
)

// Gates su položaji koji se biraju u obrascu. „Djelomično” se više ne bira
// (otvorena zapornica nosi postotak), ali stari zapisi ga zadržavaju.
var Gates = []string{GateClosed, GateOpen}

// Podrijetla zapisa
const (
	ReadingOriginGoCOP   = "GOCOP"
	ReadingOriginBP16    = "DIRECTUS_BP16"
	ReadingOriginArchive = "ARHIVA"
	// ReadingOriginPomocnik: skupni upis ručnih očitanja alatom za upis na
	// /mcp (record_manual_readings), u ime korisnika ključa
	ReadingOriginPomocnik = "POMOCNIK_MCP"
)

// Zagreb je vremenska zona u kojoj se očitanja upisuju i prikazuju.
// Baza čuva UTC; tzdata je ugrađen u program da i alpine kontejner zna zonu.
var Zagreb = loadZagreb()

func loadZagreb() *time.Location {
	if loc, err := time.LoadLocation("Europe/Zagreb"); err == nil {
		return loc
	}
	return time.FixedZone("CET", 3600)
}

// LocalTime je trenutak očitanja u hrvatskom vremenu
func (r Reading) LocalTime() time.Time { return r.MeasuredAt.In(Zagreb) }

// OnStructure javlja pripada li letva objektu (a ne vodomjernoj postaji)
func (r Reading) OnStructure() bool { return r.StructureID != "" }

// GaugeKey jednoznačno imenuje letvu radi grupiranja
func (r Reading) GaugeKey() string {
	if r.StructureID != "" {
		return "structure:" + r.StructureID
	}
	return "station:" + r.StationID
}

// GaugeURL vodi na povijest očitanja te letve
func (r Reading) GaugeURL() string {
	if r.StructureID != "" {
		return "/readings/structure/" + r.StructureID
	}
	return "/readings/station/" + r.StationID
}

// HasLevel javlja je li vodostaj uopće očitan (na ustavi bar jedan od dva)
func (r Reading) HasLevel() bool { return r.LevelCm != nil || r.Level2Cm != nil }

// HasTemp javlja je li uz očitanje zapisana temperatura vode
func (r Reading) HasTemp() bool { return r.TempC != nil }

// HasFlow javlja je li uz očitanje zapisan izmjereni protok
func (r Reading) HasFlow() bool { return r.FlowM3s != nil }

// HasAnyValue javlja nosi li očitanje bar jednu izmjerenu veličinu
func (r Reading) HasAnyValue() bool {
	return r.HasLevel() || r.HasTemp() || r.HasFlow() || r.RainMm != nil || r.ImaLed()
}

// IzvorOdrazaObjekta je početak SourceRef odraza: očitanja letve koje je
// program upisao iz očitanja objekta, iza njega je identifikator očitanja
// objekta (Odluke (15. 11. 2026.)).
const IzvorOdrazaObjekta = "objekt:"

// JeOdrazObjekta javlja je li očitanje letve odraz očitanja objekta; takvo
// se ispravlja i briše samo na objektu
func (r Reading) JeOdrazObjekta() bool { return strings.HasPrefix(r.SourceRef, IzvorOdrazaObjekta) }

// UpisanoPrekoObjekta javlja je li vodostaj letve upisan preko očitanja
// objekta (Odluke (29. 11. 2026.), 5)
func (r Reading) UpisanoPrekoObjekta() bool { return r.PrekoObjekta != "" }

// VezanoUzObjekt javlja je li očitanje letve upisano s objekta, kao odraz ili
// preko objekta; takvo se ispravlja i briše samo s očitanjem objekta
func (r Reading) VezanoUzObjekt() bool { return r.JeOdrazObjekta() || r.UpisanoPrekoObjekta() }

func (r Reading) SourceLabel() string { return ReadingSourceLabel(r.Source) }

func ReadingSourceLabel(source string) string {
	switch source {
	case ReadingSourceManual:
		return "ručno"
	case ReadingSourceAutomatic:
		return "automatski"
	case ReadingSourceImport:
		return "uvoz"
	}
	return source
}

// OriginLabel govori odakle zapis potječe; za goCOP je prazan jer je to zadano
func (r Reading) OriginLabel() string {
	switch r.Origin {
	case ReadingOriginBP16:
		return "evidencija VGI Baranja"
	case ReadingOriginArchive:
		return "arhiva"
	case ReadingOriginPomocnik:
		return "pomoćnik preko MCP-a"
	case ReadingOriginGoCOP, "":
		return ""
	}
	return r.Origin
}

func (r Reading) StateLabel() string { return StructureStateLabel(r.StructureState) }

func StructureStateLabel(state string) string {
	switch state {
	case StructureStateIdle:
		return "mirovanje"
	case StructureStateStarting:
		return "pokretanje"
	case StructureStateStopping:
		return "zaustavljanje"
	case StructureStateSiphoning:
		return "sifoniranje"
	case StructureStateFault:
		return "kvar"
	}
	return ""
}

// GateLabel je položaj zapornice riječima, uz otvorenu i postotak
// („otvorena 40 %”)
func (r Reading) GateLabel() string {
	if r.Gate == GateOpen && r.GatePct != nil {
		return fmt.Sprintf("otvorena %d %%", *r.GatePct)
	}
	return GateLabel(r.Gate)
}

func GateLabel(gate string) string {
	switch gate {
	case GateOpen:
		return "otvorena"
	case GateClosed:
		return "zatvorena"
	case GatePartial:
		return "djelomično otvorena"
	}
	return ""
}

// HasAgHours javlja jesu li zapisani sati rada agregata
func (r Reading) HasAgHours() bool {
	return BezPraznihAgregata(r.SatiAgregata()) != nil
}

// GaugeSummary je sažetak jedne letve za pregled vodostaja: zadnje očitanje,
// promjena prema prethodnom i faza obrane ako postaja ima pragove.
type GaugeSummary struct {
	Key         string
	Name        string
	Sub         string // voda, stacionaža ili vrsta objekta
	Voda        string // voda na kojoj je postaja, za skupine popisa; prazno za objekt
	URL         string
	NewURL      string
	StationID   string
	Sifra       string    // šifra postaje letve (Station.Code); prazno za objekt
	Umjerenje   Umjerenje // umjerenje mjernog uređaja postaje
	StructureID string
	SectorID    string
	AreaID      int
	SectorIDs   []string // postaja može biti mjerodavna za više područja
	AreaIDs     []int
	// SektoriDionica su sektori dionica na kojima letva stoji, bez sektora
	// koji je samo prate; kartica Vodostaji njih stavlja prve
	SektoriDionica []string
	Kind           string // vrsta objekta ili "POSTAJA"
	// SamoNavodnjava: crpna stanica samo navodnjava, pa joj je dovodna
	// strana vanjska (Level2Cm), a ne kanal
	SamoNavodnjava bool
	// BezPraga: letva nema nijedan upotrebljiv prag obrane u centimetrima
	BezPraga bool
	Latest   *Reading
	Previous *Reading
	Phase    DefensePhase
	Count    int
	// IzvanStadija je najnovije očitanje kad mu vodostaj ne diže stadij
	// (Reading.VodostajIzvanStadija). Letvi su tada Latest i Previous zadnja
	// dva očitanja koja ga dižu. Objekt zadrži najnovije očitanje u
	// Latest, jer nosi stanje objekta, a pouzdani vodostaj i prethodno
	// očitanje za stadij i trend stoje u VodostajZaStadij i PrethodniZaStadij.
	IzvanStadija      *Reading
	VodostajZaStadij  *Reading
	PrethodniZaStadij *Reading
	// BezVodostaja je najnovije očitanje letve kad nema vodostaja (samo
	// temperatura vode, led), a letva je u zadnjih 14 dana bila iznad
	// praga. Takav upis ne mijenja stadij: Latest i Previous su tada zadnja
	// dva očitanja koja ga dižu
	BezVodostaja *Reading
	// Kvar je kvar mjernog uređaja zadnjeg očitanja, kako ga vidi stadij
	// letve; nil bez kvara ili kad se ne gleda
	Kvar *StadijUzKvar

	// Za terenski pogled
	DoneToday      bool     // danas ju je očitao čovjek (Danas nije nil)
	DanasNepoznato bool     // današnje očitanje nije se dalo pročitati
	Danas          *Reading // zadnje današnje očitanje koje je upisao čovjek, ne uređaj ni uvoz
	Habit          int      // koliko je puta ova osoba očitala letvu u zadnjih 90 dana
	UsualMin       int      // uobičajeno vrijeme očitanja, minuta u danu (za redoslijed obilaska)
}

// UsualTime je uobičajeno vrijeme očitanja kao "07:25"
func (g GaugeSummary) UsualTime() string {
	if g.Habit == 0 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", g.UsualMin/60, g.UsualMin%60)
}

// OcitanjeVodostaja je očitanje iz kojeg idu vodostaj, vrijeme i stadij u
// retku popisa. Letvi je to Latest; objektu kad je najnovije očitanje izvan
// stadija to je VodostajZaStadij (nil kad pouzdanog očitanja nema).
func (g GaugeSummary) OcitanjeVodostaja() *Reading {
	if g.StructureID != "" && (g.IzvanStadija != nil || (g.Latest != nil && g.Latest.VodostajIzvanStadija())) {
		return g.VodostajZaStadij
	}
	return g.Latest
}

// PrethodnoVodostaja je prethodno očitanje za trend vodostaja: objektu s
// nepouzdanim najnovijim ili prethodnim očitanjem uzima PrethodniZaStadij.
func (g GaugeSummary) PrethodnoVodostaja() *Reading {
	if g.StructureID != "" && (g.IzvanStadija != nil || g.PrethodniZaStadij != nil) {
		return g.PrethodniZaStadij
	}
	return g.Previous
}

// Trend je promjena vodostaja prema prethodnom očitanju u cm; nil kad nema usporedbe
func (g GaugeSummary) Trend() *int {
	l, p := g.OcitanjeVodostaja(), g.PrethodnoVodostaja()
	if l == nil || p == nil || l.LevelCm == nil || p.LevelCm == nil || l.JeKota() != p.JeKota() {
		return nil
	}
	d := *l.LevelCm - *p.LevelCm
	return &d
}

// Age javlja koliko je zadnje očitanje staro u odnosu na sadašnji trenutak
func (g GaugeSummary) Age() time.Duration {
	if g.Latest == nil {
		return 0
	}
	return time.Since(g.Latest.MeasuredAt)
}

// ZadnjeKasniNakon: zadnje očitanje starije od toga kasni — na terenu se
// čita svako jutro
const ZadnjeKasniNakon = 36 * time.Hour

// Stale javlja da je zadnje očitanje starije od 36 sati (ZadnjeKasniNakon)
func (g GaugeSummary) Stale() bool { return g.Latest != nil && g.Age() > ZadnjeKasniNakon }

// IsMeasured govori smije li se očitanje predstaviti kao mjerenje svoje letve.
func (r Reading) IsMeasured() bool {
	return slices.Contains(PouzdaneKvalitete, r.Quality)
}

// Granice ispravka telemetrije po ručnom očitanju (Odluke (21. 11. 2026.)).
const (
	// TocnostTelemetrije je razlika prema ručnom očitanju koja se ne
	// ispravlja: unutar je točnosti izvora, pa bi ispravak glumio preciznost
	// koju niz nema.
	TocnostTelemetrije = 5
	// SlicanIspravak je koliko se dvije razlike smiju razlikovati da bi se
	// druga uzela kao potvrda prve. Jedna tipkarska greška tako ne pomiče
	// telemetriju.
	SlicanIspravak = 10
	// VelikiIspravak je ispravak od kojeg mjerni uređaj treba ispraviti na
	// terenu.
	VelikiIspravak = 10
	// NajveciIspravak je najveća razlika prema ručnom očitanju koja se još
	// ispravlja. Uređaji odlutaju i stotinjak centimetara; veća razlika nije
	// odstupanje nego kvar, pa se ne ispravlja (uređaj koji stoji na 1300 cm
	// uz ručno očitanje 160 cm dao bi ravnu crtu na 160 cm, a to nije
	// mjerenje).
	NajveciIspravak = 150
	// IspadUredjajaSati je koliko sati mjerni uređaj smije šutjeti između dva
	// preuzeta očitanja da se to još ne smatra ispadom. Poslije ispada
	// ispravak od prije ne služi kao potvrda: prvo ručno očitanje odmah
	// postavlja novi (Odluke (9. 12. 2026.)).
	IspadUredjajaSati = 6
)

// OpisIspravka kaže, uz očitanje letve s umjerenjem u, što je pokazao mjerni
// uređaj, je li to preračunato po umjerenju i za koliko je ispravljeno po
// ručnom; prazno kad vodostaj nije mijenjan.
func (r Reading) OpisIspravka(u Umjerenje) string {
	izmjene := r.izmjeneVodostaja(u)
	if len(izmjene) == 0 {
		return ""
	}
	return fmt.Sprintf("uređaj %d cm, %s", *r.SirovoCm, strings.Join(izmjene, " i "))
}

// izmjeneVodostaja su, riječima, izmjene vrijednosti uređaja do vodostaja
// očitanja: preračunavanje po umjerenju u i ispravak po ručnom.
func (r Reading) izmjeneVodostaja(u Umjerenje) []string {
	var izmjene []string
	if u.Ima() && !r.IzArhive && r.LevelCm != nil && r.SirovoCm != nil {
		izmjene = append(izmjene, "preračunato po umjerenju")
	}
	if ispravak := r.IspravakPoRucnom(u); ispravak != 0 {
		izmjene = append(izmjene, fmt.Sprintf("ispravljeno %+d cm po ručnom očitanju", ispravak))
	}
	return izmjene
}

// IspravakPoRucnom je za koliko je preuzeto očitanje ispravljeno po ručnom:
// vodostaj manje vrijednost uređaja preračunata umjerenjem letve u (Odluke
// (23. 11. 2026.)). Nula kad nije ispravljano. Očitanje iz arhive uz vodostaj
// nosi već preračunatu vrijednost, pa se ona ne preračunava još jednom.
func (r Reading) IspravakPoRucnom(u Umjerenje) int {
	if r.LevelCm == nil || r.SirovoCm == nil {
		return 0
	}
	return *r.LevelCm - r.UredjajNaLetvi(u)
}

// UredjajNaLetvi je vrijednost mjernog uređaja očitanja s vodostajem,
// preračunata umjerenjem letve u: ona se uspoređuje s ručnim očitanjem.
// Očitanje bez vrijednosti uređaja upisano je kakvo ga je izvor dao.
func (r Reading) UredjajNaLetvi(u Umjerenje) int {
	uredjaj := *r.vrijednostUredjaja()
	if r.IzArhive {
		return uredjaj
	}
	return u.Umjeri(uredjaj)
}

// UpisanoOcitanje je vodostaj koji letva već ima, onoliko koliko ispravak
// telemetrije treba znati o njemu.
type UpisanoOcitanje struct {
	ID         uuid.UUID
	Kad        time.Time
	Cm         int
	SirovoCm   *int   // vrijednost mjernog uređaja, kad je očitanje ispravljeno
	Rucno      bool   // upisao ga je čovjek (ReadingSourceManual)
	Podrijetlo string // Origin: s kojeg je izvora preuzeto
	// Zamijenjeno: preuzeto očitanje kojem je vodostaj upisao čovjek. Program
	// ga ne prepisuje, i ono nije vrijednost mjernog uređaja; zna se samo da
	// je uređaj tada javljao.
	Zamijenjeno bool
	// UKvaru: uređaj je tada bio u kvaru (RazdobljaKvara). Postavlja ga
	// račun ispravka; iz baze ne dolazi.
	UKvaru bool
	// Ponisteno: ručno očitanje koje za ispravak ne vrijedi, jer je obrisano,
	// više nije pouzdano ili je iz vremena kvara. Od njega se zna samo kad
	// je bilo: ispravak koji je postavilo treba skinuti s očitanja poslije
	// njega.
	Ponisteno bool
}

// Sirovo je vrijednost kako ju je dao izvor: prije ispravka, ako ga je bilo.
func (u UpisanoOcitanje) Sirovo() int {
	if u.SirovoCm != nil {
		return *u.SirovoCm
	}
	return u.Cm
}

// IspravljenoOcitanje je nova vrijednost već upisanog preuzetog očitanja
// nakon što se ispravak promijenio. SirovoCm nil znači da ispravka više nema.
type IspravljenoOcitanje struct {
	ID       uuid.UUID
	LevelCm  int
	SirovoCm *int
	// PomakCm je ispravak po ručnom očitanju koji sada vrijedi; nula kad ga
	// više nema. Po njemu se zna koji protok vrijedi (ProtokOcitanja.UzVodostaj).
	PomakCm int
}

// StanjeIspravka je ono što se o ispravku telemetrije zna na jednoj letvi.
type StanjeIspravka struct {
	// PomakCm je ispravak zadnjeg preuzetog očitanja; nula kad ga nema.
	PomakCm int
	// Zadnje pouzdano ručno očitanje (Reading.RucnoPouzdano) iza kojeg je
	// preuzeto barem jedno očitanje mjernog uređaja, i vrijednost uređaja uz
	// njega, preračunata umjerenjem letve (Umjerenje.Umjeri); ImaRucno je
	// netočno kad jednog od toga nema. Ručno bez preuzetog iza sebe još nije
	// ispravilo uređaj unatrag, pa se gleda prethodno (Odluke
	// (19. 12. 2026.)). Prethodno se gleda i kad je ručno iz vremena kvara
	// uređaja (Odluke (23. 12. 2026.)).
	ImaRucno bool
	RucnoKad time.Time
	RucnoCm  int
	SirovoCm int
	// RucnoUKvaru je zadnje ručno koje se ne računa jer je uređaj tada bio u
	// kvaru; nula kad takvog nema (TekstUKvaru).
	RucnoUKvaru time.Time
	// RazlikaOd je prvo od uzastopnih ručnih očitanja s razlikom većom od
	// NajveciIspravak koja završavaju neposredno prije zadnjeg ručnog ili
	// na njemu; nula kad ih nema (Cekanje).
	RazlikaOd time.Time
	// IspadOd i IspadDo su zadnji ispad mjernog uređaja (između dva preuzeta
	// očitanja više od IspadUredjajaSati sati) poslije zadnjeg ručnog
	// očitanja; nula kad ga nema.
	IspadOd, IspadDo time.Time
	// CekaOd je kraj prve duge rupe poslije zadnjeg ručnog očitanja, kad je
	// ijedna od tih rupa dokazani ispad; nula kad nije. Od tada vrijednosti
	// uređaja čekaju ručno očitanje (Cekanje).
	CekaOd time.Time
	// RucnoStaro: zadnjeg ručnog očitanja nema ili je u trenutku za koji
	// se stanje računa starije od RokCekanjaRucnogDana dana, pa vrijednosti
	// uređaja više ne čekaju ni potvrdu ispravka poslije ispada ni drugo
	// ručno očitanje (BezRucnogDulje).
	RucnoStaro bool
}

// Preuzimanje je jedno uspješno preuzimanje letve na ovom računalu: kad je
// izvor odgovorio (Kad) i trenutak najnovijeg očitanja vodostaja koje bi
// upis primio, umjerenog i ispravljenog po ručnom (Zadnje; nula kad
// nijednog). Vrijednost koju upis odbaci, izvan raspona, iznad gornje
// granice letve ili kao lažni skok, ne kaže da je uređaj radio (Odluke
// (22. 12. 2026.)).
type Preuzimanje struct {
	Kad, Zadnje time.Time
}

// Rupa je ono što ovo računalo zna o rupi u očitanjima dužoj od
// IspadUredjajaSati sati.
type Rupa int

const (
	// RupaNepoznata: računalo u rupi nije preuzimalo letvu (npr. bilo je
	// ugašeno), pa ne zna je li uređaj šutio.
	RupaNepoznata Rupa = iota
	// RupaIspad: računalo je u rupi, nakon IspadUredjajaSati sati šutnje,
	// uspješno preuzelo letvu, a izvor za to vrijeme nije dao ništa novo.
	RupaIspad
	// RupaUredjajRadio: preuzimanje u rupi dalo je novije očitanje, pa
	// uređaj nije šutio.
	RupaUredjajRadio
)

// StanjeRupe kaže što ovo računalo zna o rupi u očitanjima od a do b, po
// svojim uspješnim preuzimanjima, redom (Odluke (9. 12. 2026.)). Uređaj je
// mogao javiti još koji sat poslije a koji nije upisan, jer za taj sat već
// ima ručno očitanje. Šutnja se zato mjeri od najnovijeg što je izvor dao,
// a ispad je tek kad preuzimanje poslije toga nije dalo ništa novije. I
// prvo preuzimanje u rupi to može pokazati, npr. kad je računalo dotad bilo
// ugašeno.
func StanjeRupe(a, b time.Time, preuzimanja []Preuzimanje) Rupa {
	stanje, zadnje := RupaNepoznata, a
	for _, p := range preuzimanja {
		if !p.Kad.After(a) || p.Kad.After(b) {
			continue
		}
		if p.Zadnje.After(zadnje) {
			stanje, zadnje = RupaUredjajRadio, p.Zadnje
		}
		if p.Kad.Sub(zadnje) > IspadUredjajaSati*time.Hour {
			return RupaIspad
		}
	}
	return stanje
}

// DokazanIspad javlja je li rupa u očitanjima od a do b dokazani ispad
// mjernog uređaja (StanjeRupe). Bez dokaza rupa može biti i prekid
// preuzimanja ovog računala, pa nije ispad.
func DokazanIspad(a, b time.Time, preuzimanja []Preuzimanje) bool {
	return StanjeRupe(a, b, preuzimanja) == RupaIspad
}

// CekaRucnoNakonIspada javlja da ispravak od prije ispada mjernog uređaja
// još vrijedi, a ručnog očitanja poslije ispada nema: prvo takvo odmah
// postavlja novi ispravak (Odluke (9. 12. 2026.)).
func (s StanjeIspravka) CekaRucnoNakonIspada() bool {
	return s.PomakCm != 0 && !s.IspadDo.IsZero() && s.smijeCekati()
}

// smijeCekati javlja da vrijednosti uređaja smiju čekati ručno očitanje:
// ispravak nije prevelik, a zadnje ručno nije starije od
// RokCekanjaRucnogDana dana.
func (s StanjeIspravka) smijeCekati() bool { return !s.PrevelikIspravak() && !s.RucnoStaro }

// PreskociRucno bilježi ručno koje se ne računa jer je uređaj tada bio u
// kvaru; pamti se najnovije.
func (s *StanjeIspravka) PreskociRucno(kad time.Time) {
	if kad.After(s.RucnoUKvaru) {
		s.RucnoUKvaru = kad
	}
}

// IliDulje je od dva stanja iste letve ono po kojem vrijednosti uređaja
// čekaju dulje; ovo kad čekaju jednako ili ne čekaju.
func (s StanjeIspravka) IliDulje(drugo StanjeIspravka) StanjeIspravka {
	ovo, ono := s.Cekanje(), drugo.Cekanje()
	if ono.Ceka() && (!ovo.Ceka() || ono.Od.Before(ovo.Od)) {
		return drugo
	}
	return s
}

// TekstUKvaru je rečenica za stranicu letve i pomoćnika da se zadnje ručno
// očitanje ne računa jer je iz vremena kvara; prazno kad se računa.
func (s StanjeIspravka) TekstUKvaru() string {
	if !s.RucnoUKvaru.After(s.RucnoKad) {
		return ""
	}
	return " Ručno očitanje od " + DanSat(s.RucnoUKvaru) + " ne računa se, jer je uređaj tada bio u kvaru."
}

// TekstNakonIspada je rečenica za stranicu letve i pomoćnika o ispravku koji
// čeka ručno očitanje poslije ispada; prazno kad ne čeka.
func (s StanjeIspravka) TekstNakonIspada() string {
	if !s.CekaRucnoNakonIspada() {
		return ""
	}
	od, do := s.IspadOd.In(Zagreb), s.IspadDo.In(Zagreb)
	return fmt.Sprintf("Uređaj nije javljao od %d. %d. u %s do %d. %d. u %s, pa ispravak od prije ispada čeka potvrdu. "+
		"Prvo ručno očitanje poslije ispada odmah postavlja novi ispravak. Do tada prognoza ne uzima vrijednosti uređaja.",
		od.Day(), int(od.Month()), od.Format("15:04"), do.Day(), int(do.Month()), do.Format("15:04"))
}

// BezRucnogDulje javlja da bi vrijednosti mjernog uređaja čekale ručno
// očitanje, poslije ispada ili za potvrdu nove razlike, ali je zadnje ručno
// starije od RokCekanjaRucnogDana dana: tada ulaze u prognozu s dosadašnjim
// ispravkom, a stranica letve to kaže (Odluke (22. 12. 2026.)).
func (s StanjeIspravka) BezRucnogDulje() bool {
	if !s.RucnoStaro {
		return false
	}
	s.RucnoStaro = false
	return s.CekaRucnoNakonIspada() || s.CekaPotvrdu()
}

// TekstBezRucnog je rečenica za stranicu letve i alate kad vrijednosti
// uređaja ne čekaju ručno očitanje jer je zadnje predugo staro
// (BezRucnogDulje): na što bi čekale, ispad ili potvrdu razlike, i s kojim ih
// ispravkom prognoza uzima. Prazno inače.
func (s StanjeIspravka) TekstBezRucnog() string {
	if !s.BezRucnogDulje() {
		return ""
	}
	zato := " Zato vrijednosti uređaja ne čekaju ručno očitanje, nego ih prognoza uzima s dosadašnjim ispravkom. Treba ih provjeriti ručnim očitanjem."
	if s.PomakCm == 0 {
		zato = strings.Replace(zato, "s dosadašnjim ispravkom", "bez ispravka", 1)
	}
	s.RucnoStaro = false // na što bi vrijednosti čekale da ručno nije staro
	if !s.CekaRucnoNakonIspada() {
		return fmt.Sprintf("Ručno očitanje od %s je %d cm, a uređaj je tada pokazivao %d cm. Tu razliku nije potvrdilo drugo ručno očitanje u %d dana.",
			DanSat(s.RucnoKad), s.RucnoCm, s.SirovoCm, RokCekanjaRucnogDana) + zato
	}
	rucno := "ručnog očitanja izvan kvara nema"
	if s.RucnoUKvaru.IsZero() {
		rucno = "ručnog očitanja nema"
	}
	if !s.RucnoKad.IsZero() {
		rucno = fmt.Sprintf("zadnje ručno očitanje je od %s, starije od %d dana", DanSat(s.RucnoKad), RokCekanjaRucnogDana)
	}
	return fmt.Sprintf("Uređaj nije javljao od %s do %s, a %s.", DanSat(s.IspadOd), DanSat(s.IspadDo), rucno) + zato
}

// TrebaTeren javlja da je ispravak toliki da mjerni uređaj treba ispraviti
// na terenu.
func (s StanjeIspravka) TrebaTeren() bool { return apsCm(s.PomakCm) >= VelikiIspravak }

// OdstupanjeUredjaja kaže koliko mjerni uređaj pokazuje više ili manje od

// Natpisi kvara mjernog uređaja uz letvu, isti na stranici Očitanja i u
// alatima (NatpisKvara)
const (
	NatpisKvaraOperatera   = "Mjerni uređaj je u kvaru."
	NatpisVjerojatnogKvara = "Mjerni uređaj je vjerojatno u kvaru."
	NatpisVodeIspodDosega  = "Voda je vjerojatno ispod dosega mjernog uređaja."
)

// NatpisKvara je kratki natpis kvara: kvar koji je označio operater nije
// „vjerojatno”, a zaglavljena vrijednost na dnu mjerila je voda ispod
// dosega uređaja
func NatpisKvara(oznacen, naDnu bool) string {
	switch {
	case oznacen:
		return NatpisKvaraOperatera
	case naDnu:
		return NatpisVodeIspodDosega
	}
	return NatpisVjerojatnogKvara
}

// ručnog očitanja; pomak je ispravak, dakle ručno minus uređaj.
func OdstupanjeUredjaja(pomak int) string {
	if pomak < 0 {
		return fmt.Sprintf("Mjerni uređaj pokazuje %d cm više od ručnog očitanja.", -pomak)
	}
	return fmt.Sprintf("Mjerni uređaj pokazuje %d cm manje od ručnog očitanja.", pomak)
}

// CekaPotvrdu javlja da zadnje ručno očitanje odstupa od mjernog uređaja, a
// ispravak ga još ne prati: čeka se sljedeće ručno očitanje, dok zadnje
// nije starije od RokCekanjaRucnogDana dana.
func (s StanjeIspravka) CekaPotvrdu() bool {
	if !s.mladoRucno() || s.PrevelikaRazlika() {
		return false
	}
	return s.Odstupa() && (s.PomakCm == 0 || apsCm(s.RucnoCm-s.SirovoCm-s.PomakCm) > SlicanIspravak)
}

// Odstupa javlja da se zadnje ručno očitanje i mjerni uređaj razlikuju za
// više od točnosti izvora.
func (s StanjeIspravka) Odstupa() bool {
	return s.ImaRucno && apsCm(s.RucnoCm-s.SirovoCm) > TocnostTelemetrije
}

// NeSlazeSe javlja da ručno očitanje odstupa od mjernog uređaja, a ispravak
// ga ne prati: nova razlika bez potvrde ili razlika veća od NajveciIspravak.
func (s StanjeIspravka) NeSlazeSe() bool { return s.CekaPotvrdu() || s.PrevelikaRazlika() }

// mladoRucno javlja da uz zadnje ručno očitanje ima vrijednost uređaja i da
// nije starije od RokCekanjaRucnogDana dana.
func (s StanjeIspravka) mladoRucno() bool { return s.ImaRucno && !s.RucnoStaro }

// PrevelikaRazlika javlja da zadnje ručno očitanje odstupa od mjernog
// uređaja više od NajveciIspravak: to je kvar uređaja, pa se ne ispravlja i
// ne čeka potvrdu.
func (s StanjeIspravka) PrevelikaRazlika() bool {
	return s.ImaRucno && apsCm(s.RucnoCm-s.SirovoCm) > NajveciIspravak
}

// PrevelikIspravak javlja da je zadnje preuzeto očitanje upisano uz ispravak
// veći od NajveciIspravak, dok te granice još nije bilo: takav se više ne
// primjenjuje, a očitanja upisana uz njega treba provjeriti.
func (s StanjeIspravka) PrevelikIspravak() bool { return apsCm(s.PomakCm) > NajveciIspravak }

func apsCm(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// UpisPrograma kaže da je verziju očitanja upisao program: Kad je jednak
// updated_at te verzije (starije izdanje polje prenese, ali mu updated_at
// više ne odgovara), a Iza je oznaka zadnje odluke osobe za koju je program
// znao.
type UpisPrograma struct {
	Kad time.Time `json:"kad"`
	Iza string    `json:"iza"`
}
