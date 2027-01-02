package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"

	"github.com/google/uuid"
)

// Vodostaji: pregled letvi sa zadnjim očitanjem, povijest jedne letve i
// obrazac za upis. Obrazac je građen za telefon na nasipu: jedan broj,
// vrijeme je sad, sve ostalo je izborno.

type ReadingsHandler struct {
	sektorZaLetvuFn  func(context.Context, *models.Station) *models.Sector
	readingService   *service.ReadingService
	stationService   *service.StationService
	structureService *service.StructureService
	userService      *service.UserService
	tmplOverview     *template.Template
	tmplHistory      *template.Template
	tmplForm         *template.Template
	followRepo       *repository.FollowRepository
	onFollowChange   func()
	arhiva           func() *repository.ArhivaRepository
	krajnosti        func(context.Context, string) (min, max *Krajnost)
	ispravci         func() *repository.IspravakRepository
	tmplIspravci     *template.Template
	javni            func() *javnivodostaji.Uvoznik
	prognoze         func() *CitacPrognoza
	prikazPrognoze   func(ctx context.Context, letva, velicina string) *PrognozaNiza
	sitoGrafa        func() SitoOcitanja
	akti             func() *service.AktService
	kvarovi          func() KvaroviMjerila
	provjera         func() *service.ProvjeraKvara
	kisomjeri        func() *service.KisomjerService
	// ručne oznake kvara mjernog uređaja (oznaka_kvara.go)
	oznakeKvara       func() *repository.KvarUredjajaRepository
	smijeOznacitiKvar func(*models.UserPermissions, string) (bool, error)
	// stablo arhive s popisom kvarova programa (izdvojeni_sati.go)
	stablo func() string
}

// SetAkti daje rukovatelju servis akata: gumb „Proglasi / prekini” vidi samo
// tko smije sastaviti nacrt akta po letvi
func (h *ReadingsHandler) SetAkti(f func() *service.AktService) { h.akti = f }

// smijeProglasiti javlja smije li osoba sastaviti nacrt akta po letvi:
// Centar obrane od poplava njezina sektora i rukovoditelj ili zamjenik
// njezina branjenog područja (service.SmijeAktZaLetvu); bez servisa akata ne
// smije nitko
func (h *ReadingsHandler) smijeProglasiti(ctx context.Context, perms *models.UserPermissions, st *models.Station) bool {
	if h.akti == nil {
		return false
	}
	s := h.akti()
	return s != nil && s.SmijeAktZaLetvu(ctx, perms, st, models.PhasePrep)
}

// SetPrognoze daje rukovatelju čitač prognoza. Bez njega graf radi kao i dosad,
// samo bez crte koja ide dalje od zadnjeg očitanja.
func (h *ReadingsHandler) SetPrognoze(f func() *CitacPrognoza) { h.prognoze = f }

// SetPrikazPrognoze daje niz koji pokazuje i tablica prognoza (PrikazZaLetvu),
// da graf letve pokazuje isto; bez njega graf crta samo satni lanac.
func (h *ReadingsHandler) SetPrikazPrognoze(f func(ctx context.Context, letva, velicina string) *PrognozaNiza) {
	h.prikazPrognoze = f
}

func (h *ReadingsHandler) prognozaZa(ctx context.Context, st *models.Station, velicina string) *PrognozaNiza {
	if st == nil || st.Code == "" {
		return nil
	}
	if h.prikazPrognoze != nil {
		return h.prikazPrognoze(ctx, st.Code, velicina)
	}
	if h.prognoze == nil {
		return nil
	}
	c := h.prognoze()
	if c == nil {
		return nil
	}
	return c.ZaLetvu(st.Code, velicina)
}

// SetJavniUvoz daje rukovatelju uvoznika javnih vodostaja
func (h *ReadingsHandler) SetJavniUvoz(f func() *javnivodostaji.Uvoznik) { h.javni = f }

func (h *ReadingsHandler) uvoznik() *javnivodostaji.Uvoznik {
	if h.javni == nil {
		return nil
	}
	return h.javni()
}

// HandlePreuzmiJavno odmah preuzme očitanja letve s javne stranice, ne
// čekajući sat; isto što radi i satno preuzimanje
func (h *ReadingsHandler) HandlePreuzmiJavno(w http.ResponseWriter, r *http.Request) {
	station, ok := h.ucitajPostaju(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	back, letva := natragPreuzimanja(r, station)
	_, perms := h.base(r)
	if !h.readingService.CanRecordStation(perms, station) {
		redirectWith(w, r, back, "error", "Nemaš pravo upisivati očitanja na "+station.Name)
		return
	}
	u := h.uvoznik()
	povezana := strings.TrimSpace(station.JavniURL) != "" ||
		(station.TelemetrijaUvoz && strings.TrimSpace(station.TelemetrijaSite) != "")
	if u == nil || !povezana {
		redirectWith(w, r, back, "error", "Letva nije povezana ni s javnom stranicom ni s telemetrijom; poveži je u obrascu letve")
		return
	}
	s := u.Preuzmi(r.Context(), station)
	vrsta, poruka := ishodPreuzimanja(s)
	redirectWith(w, r, back, vrsta, letva+poruka)
}

// natragPreuzimanja je kamo se vraća ručno preuzimanje i čime počinje
// poruka: na stranicu letve, a s „Provjeri sada” na stranici Telemetrija
// onamo, s imenom letve. Drugu vrijednost polja natrag ne poštuje.
func natragPreuzimanja(r *http.Request, station *models.Station) (back, letva string) {
	if r.FormValue("natrag") == "telemetrija" {
		return "/administracija/telemetrija", station.Name + ": "
	}
	return "/readings/station/" + station.ID.String(), ""
}

// ishodPreuzimanja je vrsta poruke i poruka nakon ručnog preuzimanja. Greška
// uz upisano očitanje znači da stranica postaje nije dala ništa, a upisan je
// stari vodostaj s popisa postaja; od kada je, piše u samoj greški.
func ishodPreuzimanja(s javnivodostaji.StanjeLetve) (vrsta, poruka string) {
	switch {
	case s.Greska == "":
		return "success", porukaPreuzimanja(s)
	case s.Novih > 0:
		return "success", "Upisan je star vodostaj: " + s.Greska + "."
	}
	return "error", "Preuzimanje s javne stranice nije uspjelo: " + s.Greska
}

// porukaPreuzimanja javlja ishod preuzimanja jedne letve; odbačene
// vrijednosti izvan raspona, odbačene kao skok i one koje čekaju iduće
// očitanje spominje samo kad ih ima
func porukaPreuzimanja(s javnivodostaji.StanjeLetve) string {
	poruka := fmt.Sprintf("Preuzeto s javne stranice: %d %s, novih %d", s.Preuzeto, models.UzBrojHR(s.Preuzeto, "očitanje", "očitanja", "očitanja"), s.Novih)
	for _, d := range []struct {
		n     int
		tekst string
	}{{s.Odbaceno, "odbačeno izvan raspona"}, {s.Skokova, "odbačeno kao skok"}, {s.Ceka, "čeka iduće očitanje"}} {
		if d.n > 0 {
			poruka += fmt.Sprintf(", %s %d", d.tekst, d.n)
		}
	}
	return poruka + "."
}

// SetIspravci daje rukovatelju pohranu ispravaka arhive i predložak pregleda.
// Uzima se dohvatnik, a ne sama pohrana: poslužitelj se sastavlja prije nego
// što dobije bazu, pa bi predana vrijednost zauvijek ostala prazna.
func (h *ReadingsHandler) SetIspravci(f func() *repository.IspravakRepository, tmpl *template.Template) {
	h.ispravci, h.tmplIspravci = f, tmpl
}

// isp vraća pohranu ispravaka ako je ima
func (h *ReadingsHandler) isp() *repository.IspravakRepository {
	if h.ispravci == nil {
		return nil
	}
	return h.ispravci()
}

// SetSektorZaLetvu daje rukovatelju centar iz kojeg dokument izlazi. Gotov
// dohvatnik, a ne servisi: razrješavanje dionice u sektor ostaje ondje gdje su
// ti servisi ionako sastavljeni.
func (h *ReadingsHandler) SetSektorZaLetvu(f func(context.Context, *models.Station) *models.Sector) {
	h.sektorZaLetvuFn = f
}

// sektorZaLetvu vraća centar; bez dohvatnika dokument nastaje bez memoranduma.
func (h *ReadingsHandler) sektorZaLetvu(ctx context.Context, st *models.Station) *models.Sector {
	if h.sektorZaLetvuFn == nil {
		return nil
	}
	return h.sektorZaLetvuFn(ctx, st)
}

// SetKrajnosti daje stranici očitanja najniži i najviši izmjereni vodostaj
// letve (iz dnevne predmemorije prognoza, da se arhiva ne čita pri svakom
// otvaranju).
func (h *ReadingsHandler) SetKrajnosti(f func(context.Context, string) (min, max *Krajnost)) {
	h.krajnosti = f
}

// krajnostiOcitanja su najniži i najviši vodostaj letve za pločice: iz
// arhive, ali očitanje iz evidencije koje ga nadmaši ima prednost — novi
// rekord se vidi odmah, a ne tek kad stigne u arhivu. Letva bez arhive
// (srpske, mađarske, manje letve BP16) dobiva krajnosti iz evidencije, uz
// datum od kojeg evidencija ide.
// Kad se ne daju pročitati, umjesto njih je rečenica (krajnostiZaKarticu).
func (h *ReadingsHandler) krajnostiOcitanja(ctx context.Context, st *models.Station) (min, max *Krajnost, neCitaju string) {
	if h.krajnosti != nil {
		min, max = h.krajnosti(ctx, st.Code)
	}
	return krajnostiZaKarticu(ctx, h.readingService, *st, min, max) // arhiva se ovdje čita odmah
}

// SetArhiva daje rukovatelju hidrološku arhivu. Dohvatnik, a ne vrijednost:
// poslužitelj se sastavlja prije nego što se arhiva otvori.
func (h *ReadingsHandler) SetArhiva(f func() *repository.ArhivaRepository) {
	h.arhiva = f
}

func (h *ReadingsHandler) arh() *repository.ArhivaRepository {
	if h.arhiva == nil {
		return nil
	}
	return h.arhiva()
}

// SetFollow daje rukovatelju popis letvi čiju povijest ovaj čvor drži
func (h *ReadingsHandler) SetFollow(repo *repository.FollowRepository, onChange func()) {
	h.followRepo, h.onFollowChange = repo, onChange
}

func NewReadingsHandler(readings *service.ReadingService, stations *service.StationService,
	structures *service.StructureService, users *service.UserService, overview, history, form *template.Template) *ReadingsHandler {
	return &ReadingsHandler{readingService: readings, stationService: stations, structureService: structures,
		userService: users, tmplOverview: overview, tmplHistory: history, tmplForm: form}
}

const readingsPerPage = 30

type ReadingsOverviewData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	Gauges         []models.GaugeSummary
	Protok         map[string]ProtokLetve // procjena ili mjerenje protoka po ključu letve, samo gdje ga ima
	Mjerila        map[string]ZnakLetve   // kvar mjerila i česti skokovi po ključu letve, samo gdje ih ima
	SkokoviDana    int                    // koliko dana unatrag se broje česti skokovi
	Sectors        []models.Sector
	Areas          []models.Area
	SelectedSector string
	SelectedArea   int
	SearchQuery    string
	ShowAll        bool
	Moje           bool   // samo letve koje osoba očitava po navici
	Okno           bool   // popis uz otvorenu letvu na širokom zaslonu, bez okvira stranice
	Odabrana       string // ključ letve otvorene uz popis
	Skupine        []SkupinaLetava
	Obilazak       *Obilazak // moje letve na vrhu popisa, s napretkom današnjeg obilaska
	IzborSektora   []IzborFiltra
	IzborPodrucja  []IzborFiltra
	NazivSektora   string // natpis čipa sektora kad je odabran
	NazivPodrucja  string
	URLMoje        string // čip Moje letve: uključi ili isključi
	URLSve         string // sve letve iz registara ili samo s očitanjima
	URLOcisti      string
	URLKarte       string
	WithReadings   int
	TotalGauges    int
	TotalCount     int
	LastAt         time.Time
	Pager          Pager

	// BezProvjere je rečenica ispod popisa kad se za neke letve na njemu
	// kvar mjernog uređaja ne provjerava; prazno kad se provjerava za sve
	BezProvjere string

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

type ReadingHistoryData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	Station     *models.Station
	Umjerenje   models.Umjerenje // umjerenje mjernog uređaja postaje
	Structure   *models.Structure
	GaugeName   string
	GaugeSub    string
	NewURL      string
	Readings    []models.Reading
	Svi         []models.Reading // cijelo odabrano razdoblje, prije listanja — za izvješće
	Latest      *models.Reading
	Najniza     *Krajnost // najniži izmjereni vodostaj, uz pragove
	Najvisa     *Krajnost // najviši izmjereni, kad ga registar nema
	Count       int
	Years       []int
	Year        int
	Pogled      string // 30 | 90 | sve | godina
	PogledOpis  string
	Dana        int
	Priblizi    bool   // sklanja dodani sljedeći prag da crta ispuni graf
	URLPogled7  string // adresa gumba „7 dana”
	URLPogled30 string // adresa gumba „30 dana”
	URLPriblizi string // adresa gumba „Približi”
	Chart       *Chart
	ChartUzak   *Chart // isti graf u obliku za telefon
	SamoGraf    bool   // izvadak grafa bez naslova i školjke stranice (kartica na Prognozama)
	// GrafNapomena kaže koliko očitanja uređaja nije na grafu i zašto, a
	// GrafPoruka stoji umjesto grafa kad ga nema
	GrafNapomena, GrafPoruka string

	// KrajnostiNeCitaju je rečenica umjesto MAX i MIN kad se ne daju pročitati
	KrajnostiNeCitaju string
	// NapomenaArhive javlja da starija očitanja iz arhive trenutačno nisu dostupna
	NapomenaArhive string

	// Stadij uz kvar mjernog uređaja (kvarNaStranici); prazno bez kvara.
	// KvarOcitanja je slučaj svakog očitanja s kvarom, UKvaru očitanja
	// pod ručnom oznakom (siva značka umjesto stadija), DodatakStadija
	// „ · nije potvrđeno” ili „ · nije provjereno” iza stadija, VrhKvara
	// rečenica ispod vrha, a VrhIzDobrog kaže da je vrh zadnje dobro
	// očitanje, a ne zadnje očitanje. VrhBezDobrog: uređaj je označen u
	// kvaru, a dobrog očitanja nema, pa vrh umjesto broja piše „—”
	KvarOcitanja   map[uuid.UUID]service.StanjeOcitanja
	UKvaru         map[uuid.UUID]bool
	DodatakStadija map[uuid.UUID]string
	VrhKvara       string
	VrhIzDobrog    bool
	VrhBezDobrog   bool
	// VrhStadij je značka stadija na vrhu kad je u B iz zadnjeg dobrog
	// očitanja, a ne iz zadnjeg (vrhUB), ili siva „nije provjereno” kad se
	// za označenu letvu ne zna ima li dobrog (vrhUA); nil inače
	VrhStadij *ZnackaStadija
	// NovijiUpis je rečenica o upisu bez vodostaja (temperatura vode, led)
	// novijem od očitanja na vrhu (postaviVrh); prazno inače
	NovijiUpis string

	// Presjek korita ispod grafa: gdje se voda nalazi u koritu. Ne pod istu
	// os kao graf — korito je na Batini 1.643 cm, a graf niske vode 16 —
	// nego uz vlastitu os, a veže ih to što obje govore u centimetrima.
	Korito     *KoritoCrtez
	KoritoUzak *KoritoCrtez // isti presjek u obliku za telefon
	KoritoOpis string       // po kojem je vodostaju voda ucrtana
	// KoritoBezVode je zašto voda nije ucrtana u presjek: u prikazanom
	// razdoblju nema dobrog očitanja (koritoBezVode); prazno kad je ucrtana
	KoritoBezVode string
	// kvarLetve su kvarovi uređaja letve u razdoblju stranice
	// (kvarNaStranici), da presjek vodu uzme iz zadnjeg dobrog očitanja
	kvarLetve service.KvarLetve

	// Snimke iz kojih je presjek spojen, da se pod crtežom vidi od čega je.
	Profili   []models.ProfilKorita
	Profil    *models.ProfilKorita
	CanRecord bool
	CanEdit   bool
	// UpisUzIzvor: tuđa letva, a osoba smije upisati jedno očitanje uz izvor
	UpisUzIzvor bool
	// Ispravlja su očitanja na stranici koja osoba smije ispraviti: olovka
	// stoji samo uz njih (Odluke (8. 10. 2026.), pitanje 9)
	Ispravlja map[uuid.UUID]bool
	// BriseNaLetvi: osoba odgovara za letvu postaje pa briše i tuđa
	// očitanja; po tome uputa za ispravak u tablici spominje brisanje
	// (Odluke (8. 10. 2026.), pitanje 9)
	BriseNaLetvi bool
	// SmijeProglasiti: osoba smije sastaviti nacrt akta po letvi, pa vidi
	// gumb „Proglasi / prekini” (Odluke (8. 10. 2026.), pitanje 18)
	SmijeProglasiti bool
	// LetvaStranica govori zajedničkom izborniku gdje se stoji. Prazno kad
	// stranica nije o letvi nego o vodnoj građevini.
	LetvaStranica string
	// Unos je izbor jedinice za skupni unos, na letvi koja smije primiti kotu
	Unos     PoljeVodostaja
	Followed bool // čvor drži cijelu povijest ove letve
	// CuvanjePovijesti: osoba smije mijenjati drži li ovo računalo cijelu
	// povijest letve; to je postavka ovog računala (Odluke (30. 10. 2026.), 10)
	CuvanjePovijesti bool
	GaugeURL         string // putanja ove letve, za izvoz i uvoz
	GaugeKey         string
	Pager            Pager

	// Krivulje protoka ove letve. S njima svako očitanje uz vodostaj dobiva i
	// procjenu protoka — dežurni tako uz visinu vidi i koliko vode prolazi,
	// bez da mora otvarati arhivu.
	Krivulje []models.HQKrivulja

	// Veza s javnom stranicom: je li letva povezana i što je zadnje
	// preuzimanje napravilo na ovom čvoru
	JavniURL string
	// JavniTelemetrija javlja da se letva ne čita s javne stranice nego s
	// telemetrije, pa stranica to tako i zove.
	JavniTelemetrija bool
	JavniIzvor       string // naziv čitača za adresu, prazno kad ga nema
	// JavnaPoveznica je adresa za otvaranje javne stranice; samo uz čitač,
	// pa vodi na poslužitelj izvora
	JavnaPoveznica string
	JavniUvoz      bool
	JavniStanje    *javnivodostaji.StanjeLetve
	// Odbaceno je koliko vrijednosti ove letve nije upisano jer su izvan
	// raspona, i koja zadnja: jedino upozorenje da je mjerilo u kvaru ili
	// zapis u staroj evidenciji pogrešan (Odluke (8. 10. 2026.), pitanje
	// 21). Broje se i one koje je odbacio čvor koji preuzima, jer zapis
	// putuje razmjenom. Nil kad nijedna.
	Odbaceno *models.SazetakOdbacenih
	// UklonjenoKvar je koliko je očitanja uklonjeno kao kvar mjernog uređaja
	// i od kada do kada, da rupa u grafu ima objašnjenje (Odluke (5. 12.
	// 2026.)). Nil kad nijedno.
	UklonjenoKvar *models.SazetakKvarova
	// KvarMjerila je kvar mjerila koji traje, a CestiSkokovi odbačeni
	// skokovi zadnjeg tjedna kad ih je dosta; okviri na vrhu stranice
	// (kvar_mjerila.go). Nil kad ih nema.
	KvarMjerila *KvarLetve
	// OznakaKvara je okvir ručne oznake kvara uređaja koja traje, a
	// ObrazacKvara gumb „Označi kvar uređaja” kad je nema (oznaka_kvara.go);
	// SmijeMaknutiKvar daje okviru gumbe za zatvaranje i brisanje.
	OznakaKvara      *OznakaKvara
	ObrazacKvara     *ObrazacKvara
	SmijeMaknutiKvar bool
	// TkoUzima očitanja uređaja letve: „Prognoza” ili „Program” (tkoUzima)
	TkoUzima string
	// OznakeKvara su zadnje ručne oznake letve, i zatvorene.
	OznakeKvara []RedakOznake
	// IzdvojeniSati su retci natpisa o satima izdvojenima iz arhive zbog
	// kvara mjernog uređaja (izdvojeni_sati.go)
	IzdvojeniSati []string
	// Ispravak je okvir o ispravku telemetrije po ručnom očitanju
	Ispravak *IspravakLetve
	// OkvirUmjerenja je okvir o uređaju koji se preračunava po umjerenju
	OkvirUmjerenja *IspravakLetve
	// KvarNeprovjeren: program ne može provjeriti je li uređaj bio u kvaru,
	// pa novi ispravak po ručnom očitanju nije uveden
	KvarNeprovjeren bool
	CestiSkokovi    *CestiSkokovi

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner

	// PregledUnosa: zalijepljena ili učitana očitanja prije upisa; kartica
	// „Uvoz i izvoz” tada pokazuje pregled umjesto obrazaca
	PregledUnosa *PregledUvoza
	// PregledIspravaka: što bi datoteka s ispravcima promijenila, prije upisa
	PregledIspravaka *PregledOcitanja
}

type ReadingFormData struct {
	// TraziIzvor: tuđa letva, pa je „Očitao” obavezno (tko i kako je dobio vrijednost)
	TraziIzvor  bool
	CurrentUser *models.User
	Permissions *models.UserPermissions
	Reading     *models.Reading
	Station     *models.Station
	Structure   *models.Structure
	GaugeName   string
	GaugeSub    string
	BackURL     string
	IsEdit      bool
	IsPump      bool
	IsSluice    bool
	// ImaZapornicu: očitanje nosi položaj zapornice (ustava ili crpna
	// stanica s ugrađenom ustavom)
	ImaZapornicu bool
	// ZapornicaNa je crpna stanica u čijem je sklopu ustava; zapornica se
	// upisuje u njezinu očitanju
	ZapornicaNa       *models.Structure
	ZapornicaBezUpisa bool
	// DrugaLetva: crpna stanica ima i letvu vanjske strane, pa očitanje
	// nosi oba vodostaja (unutarnja i vanjska strana)
	DrugaLetva bool
	// Agregati su polja za sate rada, onoliko koliko stanica ima crpki
	Agregati   []PoljeAgregata
	IsField    bool   // terencu je način uvijek ručno, pa ga obrazac ne pita
	LocalValue string // vrijednost za datetime-local
	// Izvorni trenutak očitanja pri izmjeni (RFC 3339, UTC): obrazac ga
	// vraća, pa nepromijenjeno vrijeme ostaje točno, sa sekundama i u
	// dvostrukom satu pomaka sata (izvorniTrenutak)
	IzvornoUTC string
	Sources    []string
	States     []string
	Gates      []string
	Latest     *models.Reading
	// Procjena protoka iz HQ krivulje za zadnje očitanje: kartica Protok tako
	// pokaže što bi krivulja rekla, da se izmjereno ima s čime usporediti.
	ProtokIzKrivulje string
	ProtokIzvan      bool
	ImaKrivulju      bool
	// Vodostaji su prvi i drugi vodostaj na letvi koja smije primiti kotu
	Vodostaji [2]PoljeVodostaja
	// Kisomjer je stvarni kišomjer uz letvu: obrazac tada nudi i kišu
	Kisomjer *models.Kisomjer
	// MozeObrisati: gumb za brisanje samo onome tko za letvu odgovara
	// (Odluke (8. 10. 2026.), pitanje 9)
	MozeObrisati bool
	// OznakaObrasca je jednokratna oznaka obrasca novog očitanja (oznaka_obrasca.go)
	OznakaObrasca OznakaObrasca

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// Chart je jednostavan linijski graf zadnjih očitanja, crtan kao SVG u predlošku
type Chart struct {
	Width, Height int
	Path          string
	Area          string
	Points        []ChartPoint
	YTicks        []ChartTick
	XTicks        []ChartTick
	Thresholds    []ChartLine
	Bands         []ChartBand
	Tocke         string // točke kao JSON, za pokazivač uz miša

	// Istaknuto razdoblje: dio grafa koji je upravo u tablici ispod njega.
	// Graf ostaje cijelo razdoblje — os koja se prerazapinje pri svakom
	// listanju teško se čita — ali se vidi gdje si u njemu.
	IstakniOd, IstakniSir float64
	Istaknuto             bool

	// Rubovi crtaće plohe u koordinatama SVG-a. Predložak ih treba za mrežu i
	// oznake, a razlikuju se između širokog i uskog grafa.
	Lijevo, Desno, Vrh, Dno float64
	Uzak                    bool   // graf za telefon: oznake pragova idu iznad crte
	Opis                    string // što graf prikazuje, za čitač zaslona

	// Prognoza: crta koja ide dalje od zadnjeg očitanja, pojas unutar kojeg se
	// očekuje da ostane, i sjena preko razdoblja koje se prognozira. Sjena je
	// ondje da se na prvi pogled vidi dokle je mjereno, a odakle nadalje
	// računato — to dvoje ne smije izgledati jednako.
	ImaPrognozu    bool
	PrognozaPut    string
	PrognozaPojas  string
	PrognozaOd     float64 // x na kojem prognoza počinje
	PrognozaSir    float64
	PrognozaTocke  string           // točke prognoze kao JSON, za pokazivač uz miša
	PrognozaUdio   int              // postotak ostanka u rasponu, za legendu
	PrognozaIzdano string           // vrijeme izdanja prognoze na grafu (Zagreb)
	PrognozaNatpis string           // što piše ispod grafa
	Odabir         *OdabirGrafa     // redak s odabranim satom i gumbima prognoza ispod grafa
	Zadnje         *ZadnjeMjerenje  // okomita crta i oznaka zadnjeg izmjerenog uz prognozu
	Prognoza7h     []OznakaPrognoze // točke i vrijednosti prognoze u 7 h iznad raspona
	DnevneOznake   []DnevnaOznaka   // dnevne oznake u 7 h (dan i dan u tjednu) na grafu s prognozom
	PragoviGrafa   []OznakaPraga    // pragovi s punim nazivom i slobodnim smještajem na grafu s prognozom
	MozePribliziti bool             // prag je dodan pravilom sljedećeg praga, pa „Približi” mijenja sliku
	Tude           []CrtaTude       // mađarska i srpska prognoza, tanko iza naše
	// TudeNeProcitane je poruka ispod grafa kad se tuđa prognoza ne da pročitati
	TudeNeProcitane string

	// Koliko je puta crta prekinuta zbog praznine u nizu, i očitanja koja
	// zbog toga stoje sama, bez crte
	Praznina  int
	Osamljene []ChartPoint
	mjereno   [][2]time.Time // početak i kraj svake dionice izmjerenog
	From, To  time.Time
	Min, Max  int
}

type ChartPoint struct {
	X, Y       float64
	Level      int
	At         time.Time
	Vrijednost float64 // izvorna vrijednost, kad cijeli broj nije dovoljan
	Oznaka     string  // vrijednost s jedinicom, za opis pri prelasku mišem
}

type ChartTick struct {
	Pos   float64
	Label string
	// Kako se natpis poravnava prema svojoj crtici. Sredina je pravilo, ali
	// prva i zadnja oznaka na vremenskoj osi tako bi izašle iz slike, pa se
	// priljube uz rub.
	Anchor string
}

// ChartBand je pojas jedne faze obrane: od njezina praga do sljedećega.
// Pojas govori koliko je vode do sljedeće mjere bolje nego sama crta.
type ChartBand struct {
	Y, H  float64
	Class string
}

type ChartLine struct {
	Y     float64
	Label string
	Class string
}

func (h *ReadingsHandler) base(r *http.Request) (*models.User, *models.UserPermissions) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	p, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	return u, p
}

// ShowOverview prikazuje sve letve sa zadnjim očitanjem
func (h *ReadingsHandler) ShowOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, perms := h.base(r)
	q := r.URL.Query()
	sectorID := strings.TrimSpace(q.Get("sector"))
	areaID, _ := strconv.Atoi(q.Get("area"))
	data := ReadingsOverviewData{
		CurrentUser: u, Permissions: perms, SelectedSector: sectorID, SelectedArea: areaID,
		SearchQuery: strings.TrimSpace(q.Get("q")), ShowAll: q.Get("all") == "1", Moje: q.Get("moje") == "1",
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"),
		ActiveNav: "readings", ViewAsBanner: viewBanner(r), SkokoviDana: models.CestiSkokoviDana,
	}
	data.Sectors, _ = h.userService.ListSectors()
	data.Areas, _ = h.userService.ListAreas(sectorID)
	if areaID > 0 && !imaPodrucje(data.Areas, areaID) {
		data.SelectedArea = 0
	}
	all, err := h.readingService.Overview(ctx)
	if err != nil {
		data.ErrorMessage = err.Error()
	}
	data.TotalGauges = len(all)
	var moje map[string]bool
	if data.Moje {
		moje = h.readingService.MojeLetve(ctx, u)
	}
	shown := filtrirajLetve(all, &data, moje)
	data.Okno, data.Odabrana = q.Get("okno") == "1", q.Get("odabrana")
	// letva kojoj je stadij iz zadnjeg dobrog očitanja ide po njemu već pri
	// dijeljenju na stranice, inače bi letva u obrani ostala na drugoj
	// stranici; za letve stranice poslije se čita samo ono što nije stiglo,
	// a oba čitanja zajedno čekaju najviše jedan rok
	ctxKvara := service.SJednimRokom(ctx)
	poKvaru := h.readingService.UzKvar(ctxKvara, h.provjeraKvara(), shown, nil)
	data.Gauges, data.Pager = paginate(poKvaru, r, poStraniciPopisa(data.Okno))
	data.Protok = map[string]ProtokLetve{}
	for _, g := range data.Gauges {
		if p := h.protokLetve(ctx, g); p.Q != "" {
			data.Protok[g.Key] = p
		}
	}
	data.Mjerila = h.znakoviMjerila(ctxKvara, data.Gauges, time.Now())
	data.Gauges = h.readingService.UzKvar(ctxKvara, h.provjeraKvara(), data.Gauges, nil)
	data.BezProvjere = h.bezProvjereKvara(ctx, data.Gauges)
	if data.Pager.Page == 1 && !data.Okno && data.SearchQuery == "" {
		data.Obilazak = slozObilazak(h.readingService.Obilazak(ctx, u, shown), adresaPopisa(q, nil), time.Now(),
			func(g models.GaugeSummary) bool { return h.smijeUpisati(r, perms, g) })
	}
	if n, _, zadnje, err := h.readingService.Stats(ctx); err == nil {
		data.TotalCount, data.LastAt = n, zadnje
	}
	h.slozPopis(&data, q, shown, time.Now())
	predlozak := "readings.html"
	if data.Okno {
		predlozak = "ocitanjaPopis"
	}
	posaljiStranicu(w, h.tmplOverview, predlozak, data, "stranica Očitanja")
}

// filtrirajLetve ostavlja letve koje prolaze filtre popisa i broji letve s
// očitanjima
func filtrirajLetve(all []models.GaugeSummary, data *ReadingsOverviewData, moje map[string]bool) []models.GaugeSummary {
	var shown []models.GaugeSummary
	needle := strings.ToLower(data.SearchQuery)
	for _, g := range all {
		if g.Count > 0 {
			data.WithReadings++
		}
		if prolaziFiltre(g, data, moje, needle) {
			shown = append(shown, g)
		}
	}
	return shown
}

func prolaziFiltre(g models.GaugeSummary, data *ReadingsOverviewData, moje map[string]bool, needle string) bool {
	if (!data.ShowAll && g.Count == 0) || (data.Moje && !moje[g.Key]) {
		return false
	}
	return uDosegu(g, data.SelectedSector, data.SelectedArea) &&
		(needle == "" || strings.Contains(strings.ToLower(g.Name+" "+g.Sub), needle))
}

// uDosegu: letva je u odabranom sektoru i području (prazno = svi)
func uDosegu(g models.GaugeSummary, sektor string, podrucje int) bool {
	return (sektor == "" || gaugeInSector(g, sektor)) && (podrucje == 0 || gaugeInArea(g, podrucje))
}

func imaPodrucje(podrucja []models.Area, id int) bool {
	for _, a := range podrucja {
		if a.ID == id {
			return true
		}
	}
	return false
}

// slozPopis priprema skupine redaka, čipove i poveznice popisa po dizajnu
func (h *ReadingsHandler) slozPopis(data *ReadingsOverviewData, q url.Values, shown []models.GaugeSummary, sad time.Time) {
	var redovi []RedakLetve
	for _, g := range data.Gauges {
		red := redakOcitanja(g, data.Protok[g.Key], data.Mjerila[g.Key], sad)
		red.Odabran = g.Key == data.Odabrana
		redovi = append(redovi, red)
	}
	data.Skupine = skupineLetava(redovi)
	data.IzborSektora = izborSektora(q, data.Sectors, data.SelectedSector)
	data.IzborPodrucja = izborPodrucja(q, data.Areas, data.SelectedArea, data.SelectedSector != "")
	data.NazivSektora, data.NazivPodrucja = naziviCipova(data.Sectors, data.Areas, data.SelectedSector, data.SelectedArea)
	data.URLMoje = adresaPopisa(q, map[string]string{"moje": prekidac(data.Moje)})
	data.URLSve = adresaPopisa(q, map[string]string{"all": prekidac(data.ShowAll)})
	data.URLOcisti = "/readings"
	data.URLKarte = adresaKarteLetava(shown)
}

// gaugeInSector: letva ili objekt je u sektoru. Objekt ima matični sektor,
// a obje vrste i popis sektora koji ih prate (Pracenje.Mjesta u pregledu).
func gaugeInSector(g models.GaugeSummary, sectorID string) bool {
	return sectorID != "" && (g.SectorID == sectorID || slices.Contains(g.SectorIDs, sectorID))
}

// gaugeInArea: letva ili objekt je u branjenom području, matičnom ili onom
// koje ga prati
func gaugeInArea(g models.GaugeSummary, areaID int) bool {
	return areaID > 0 && (g.AreaID == areaID || slices.Contains(g.AreaIDs, areaID))
}

// gauge učitava letvu iz putanje ili upita: postaju ili objekt. Grešku
// čitanja vraća pozivatelju kako se ne bi pretvorila u „letva ne postoji”.
func (h *ReadingsHandler) gauge(r *http.Request, stationID, structureID string) (*models.Station, *models.Structure, error) {
	if structureID != "" {
		id, err := uuid.Parse(structureID)
		if err != nil {
			return nil, nil, nil
		}
		st, err := h.structureService.Get(r.Context(), id)
		return nil, st, err
	}
	id, err := uuid.Parse(stationID)
	if err != nil {
		return nil, nil, nil
	}
	st, err := h.stationService.GetStation(r.Context(), id)
	return st, nil, err
}

// smijeUpisati: osoba smije upisati očitanje na letvu ili objekt s popisa,
// po istom pravilu kao gumb „Upiši očitanje” na stranici letve
func (h *ReadingsHandler) smijeUpisati(r *http.Request, perms *models.UserPermissions, g models.GaugeSummary) bool {
	station, structure, err := h.gauge(r, g.StationID, g.StructureID)
	if err != nil {
		log.Printf("provjera prava upisa za %s: %v", g.Key, err)
		return false
	}
	if structure != nil {
		return h.readingService.CanRecordStructure(perms, structure)
	}
	p := h.readingService.PravaNaLetvu(perms, station)
	return p.Upisuje || p.UzIzvor
}

func gaugeNames(station *models.Station, structure *models.Structure) (name, sub string) {
	if structure != nil {
		return structure.Name, structure.KindLabel() + " · BP " + strconv.Itoa(structure.AreaID)
	}
	if station != nil {
		sub = strings.Trim(station.Watercourse+" · "+station.Stationing, " ·")
		return station.Name, sub
	}
	return "", ""
}

// ShowHistory prikazuje očitanja jedne letve
// ShowHistory je operativna stranica letve: graf kretanja i svježa očitanja.
func (h *ReadingsHandler) ShowHistory(w http.ResponseWriter, r *http.Request) {
	data, station, ok := h.podaciOcitanja(w, r)
	if !ok {
		return
	}
	data.Odbaceno, _ = h.readingService.SazetakOdbacenih(r.Context(), data.GaugeKey)
	data.UklonjenoKvar, _ = h.readingService.SazetakKvarova(r.Context(), data.GaugeKey) // bez sažetka stranica samo ne kaže koliko je uklonjeno
	data.Ispravlja = h.ispravljiva(data.Permissions, station, data.CanRecord, data.Readings)
	data.BriseNaLetvi = h.briseNaLetvi(data.Permissions, station)
	data.SmijeProglasiti = h.smijeProglasiti(r.Context(), data.Permissions, station)
	h.upozorenjaMjerila(r.Context(), &data, station)
	bezPonavljanjaOkvira(&data)
	if station != nil {
		data.LetvaStranica = "ocitanja"
		// Razina akumulacije je kota nad morem, a elektrana istjecanje: najniži
		// vodostaj letve im ne pripada.
		if !jeAkumulacija(*station) && !strings.HasPrefix(station.Code, "he-") {
			data.Najniza, data.Najvisa, data.KrajnostiNeCitaju = h.krajnostiOcitanja(r.Context(), station)
		}
	}
	posaljiStranicu(w, h.tmplHistory, "reading_history.html", data, "stranica letve")
}

// ShowUvozIzvoz je kartica letve Uvoz i izvoz: izvoz u Excel i CSV, vraćanje
// ispravaka iz tablice i skupni unos, odvojeno od pregleda očitanja
func (h *ReadingsHandler) ShowUvozIzvoz(w http.ResponseWriter, r *http.Request) {
	data, station, ok := h.podaciOcitanja(w, r)
	if !ok {
		return
	}
	data.BriseNaLetvi = h.briseNaLetvi(data.Permissions, station)
	data.LetvaStranica = "uvoz"
	if station != nil && station.UpisujeKotu() {
		data.Unos = poljeVodostaja("jedinica", station, nil, "", h.readingService.ZadnjaJedinica(r.Context(), station.ID.String()))
	}
	posaljiStranicu(w, h.tmplHistory, "reading_history.html", data, "stranica letve")
}

// ShowGraf vraća samo graf vodostaja i prognoze jedne letve, bez školjke
// stranice, za kartice na stranici Prognoze. Zadano je 7 dana (prognoza ide
// šest dana), 30 na zahtjev, a sve ostale vrijednosti daju 7.
func (h *ReadingsHandler) ShowGraf(w http.ResponseWriter, r *http.Request) {
	station, ok := h.ucitajPostaju(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	dana := 7
	if r.URL.Query().Get("pogled") == "30" {
		dana = 30
	}
	granica := time.Now().AddDate(0, 0, -dana)
	all, napomenaArhive, err := h.ocitanjaZaPrikaz(r.Context(), repository.ReadingFilter{StationID: station.ID.String(), From: granica.Add(-OkoSita)})
	if err != nil {
		http.Error(w, porukaStraniceNeIde, http.StatusInternalServerError)
		return
	}
	shown := ocitanjaPoslije(all, granica)
	priblizi := r.URL.Query().Get("priblizi") == "1"
	w.Header().Set("Cache-Control", "private, no-store")
	data := ReadingHistoryData{
		Pogled:         strconv.Itoa(dana),
		PogledOpis:     fmt.Sprintf("zadnjih %d dana", dana),
		Dana:           dana,
		GaugeURL:       vezaLetve(station, nil),
		SamoGraf:       true,
		NapomenaArhive: napomenaArhive,
	}
	h.postaviGraf(r.Context(), &data, all, shown, station, station, priblizi)
	postaviAdreseGrafa(&data, nil, data.Pogled, priblizi)
	posaljiStranicu(w, h.tmplHistory, "letvaGraf", data, "graf letve")
}

const porukaArhivaNedostupna = "Starija očitanja čuva arhiva vodostaja koja trenutačno nije otvorena, pa su prikazana samo očitanja iz baze."

// ocitanjaZaPrikaz čita očitanja za stranicu ili graf: kad starija očitanja
// drži zatvorena arhiva, vraća ono iz baze i napomenu, bez rušenja.
func (h *ReadingsHandler) ocitanjaZaPrikaz(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, string, error) {
	all, err := h.readingService.List(ctx, f)
	if errors.Is(err, repository.ErrArhivaZaboravljenih) {
		return all, porukaArhivaNedostupna, nil
	}
	return all, "", err
}

// ocitanjaPoslije vraća očitanja novija od zadane granice vremena.
func ocitanjaPoslije(all []models.Reading, granica time.Time) []models.Reading {
	shown := make([]models.Reading, 0, len(all))
	for _, rd := range all {
		if rd.MeasuredAt.After(granica) {
			shown = append(shown, rd)
		}
	}
	return shown
}

// grafoviVodostaja gradi široki i uski graf vodostaja i prognoze za odabrana
// očitanja. Zovu ga i stranica letve i izvadak na stranici Prognoze, pa pravilo
// o tome što ulazi na crtu stoji na jednom mjestu.
func (h *ReadingsHandler) grafoviVodostaja(ctx context.Context, shown []models.Reading,
	station, thresholdStation *models.Station, priblizi bool) (siroki, uski *Chart) {
	velicina := "vodostaj"
	if zadnjeJeKota(shown) {
		velicina = velicinaKota
	}
	var zaGraf []models.SpojenaVrijednost
	for _, rd := range shown {
		// vodostaj izvan računa (procjena, nepouzdano) nije na crti, a ni kota
		// na istoj crti s centimetrima na letvi
		if !rd.VodostajZaGraf() || rd.JeKota() != (velicina == velicinaKota) {
			continue
		}
		zaGraf = append(zaGraf, models.SpojenaVrijednost{
			Kad: rd.MeasuredAt, Vrijednost: float64(*rd.LevelCm),
			Izvor: rd.Origin, Vrsta: "trenutna",
		})
	}
	prog := h.prognozaZa(ctx, station, "vodostaj")
	if velicina == velicinaKota {
		prog = nil // prognoza je u cm na letvi
	}
	return crtajNizSPrognozomPriblizeno(zaGraf, velicina, thresholdStation, nil, prog, priblizi),
		crtajNizUzakSPrognozomPriblizeno(zaGraf, velicina, thresholdStation, nil, prog, priblizi)
}

// zadnjeJeKota javlja je li najnoviji vodostaj za graf kota vode.
func zadnjeJeKota(shown []models.Reading) bool {
	var zadnje models.Reading
	for _, rd := range shown {
		if rd.VodostajZaGraf() && rd.MeasuredAt.After(zadnje.MeasuredAt) {
			zadnje = rd
		}
	}
	return zadnje.JeKota()
}

// podaciOcitanja prikuplja sve što stranica očitanja prikazuje. Odvojeno od
// iscrtavanja, jer isto treba i izvješću — inače bi dokument i stranica mogli
// pokazivati različito razdoblje.
func (h *ReadingsHandler) podaciOcitanja(w http.ResponseWriter, r *http.Request) (ReadingHistoryData, *models.Station, bool) {
	ctx := r.Context()
	u, perms := h.base(r)
	var station *models.Station
	var structure *models.Structure
	var ok bool
	if strings.HasPrefix(r.URL.Path, "/readings/structure/") {
		station, structure, ok = h.ucitajLetvu(w, r, "", r.PathValue("id"))
	} else {
		station, structure, ok = h.ucitajLetvu(w, r, r.PathValue("id"), "")
	}
	if !ok {
		return ReadingHistoryData{}, nil, false
	}
	data := ReadingHistoryData{
		CurrentUser: u, Permissions: perms, Station: station, Structure: structure,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "readings", ViewAsBanner: viewBanner(r),
	}
	data.GaugeName, data.GaugeSub = gaugeNames(station, structure)
	if structure != nil {
		data.GaugeKey = "structure:" + structure.ID.String()
	} else {
		data.GaugeKey = "station:" + station.ID.String()
	}
	data.GaugeURL = vezaLetve(station, structure)
	if h.followRepo != nil {
		if keys, err := h.followRepo.Keys(ctx); err == nil {
			data.Followed = keys[data.GaugeKey]
		}
	}
	data.CuvanjePovijesti = porukaZabrane(r, zaPovijest) == ""
	f := repository.ReadingFilter{}
	if structure != nil {
		f.StructureID = structure.ID.String()
		data.NewURL = "/readings/new?structure=" + f.StructureID
		data.CanRecord = h.readingService.CanRecordStructure(perms, structure)
	} else {
		f.StationID = station.ID.String()
		data.NewURL = "/readings/new?station=" + f.StationID
		p := h.readingService.PravaNaLetvu(perms, station)
		data.CanRecord, data.UpisUzIzvor = p.Upisuje, p.UzIzvor
	}
	data.CanEdit = data.CanRecord
	all, napomenaArhive, err := h.ocitanjaZaPrikaz(ctx, f)
	data.NapomenaArhive = napomenaArhive
	if err != nil {
		log.Printf("očitanja %s: %v", data.GaugeKey, err)
		data.ErrorMessage = "Očitanja se trenutačno ne daju pročitati. Pokušaj ponovno."
	}
	data.Count = len(all)

	// Pragovi vodomjera: postaja svoje, objekt od pridruženog vodomjera
	thresholdStation := station
	if structure != nil && structure.StationID != "" {
		if id, err := uuid.Parse(structure.StationID); err == nil {
			thresholdStation, _ = h.stationService.GetStation(ctx, id)
		}
	}
	postaviFaze(all, func(cm *int) models.DefensePhase { return h.readingService.PhaseFor(thresholdStation, cm) })
	// Zadnje očitanje se uzima tek kad su faze izračunate, inače zaglavlje
	// stranice ne zna je li koja faza obrane na snazi
	data.postaviVrh(all, structure != nil)
	h.kvarNaStranici(ctx, &data, station, all)

	years := map[int]bool{}
	for _, rd := range all {
		years[rd.LocalTime().Year()] = true
	}
	for y := range years {
		data.Years = append(data.Years, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(data.Years)))

	// Pogled bira i graf i popis, da govore o istom razdoblju. Zadano je
	// zadnjih trideset dana — koliko traje mjesec, i koliko dežurni obično
	// gleda unatrag.
	data.Pogled = r.URL.Query().Get("pogled")
	if data.Pogled == "" {
		data.Pogled = "30"
	}
	if g, err := strconv.Atoi(data.Pogled); err == nil && g > 1900 && !years[g] {
		data.Pogled = "30" // godina bez ijednog očitanja
	}
	shown := all
	switch data.Pogled {
	case "sve":
		data.PogledOpis = "sve"
	default:
		if n, err := strconv.Atoi(data.Pogled); err == nil && n > 1900 {
			data.Year = n
			data.PogledOpis = fmt.Sprintf("%d.", n)
			shown = shown[:0:0]
			for _, rd := range all {
				if rd.LocalTime().Year() == n {
					shown = append(shown, rd)
				}
			}
		} else {
			dana := 30
			if n, err := strconv.Atoi(data.Pogled); err == nil && n > 0 && n <= 3650 {
				dana = n
			}
			data.Dana = dana
			data.PogledOpis = fmt.Sprintf("zadnjih %d dana", dana)
			shown = ocitanjaPoslije(all, time.Now().AddDate(0, 0, -dana))
		}
	}
	data.Count = len(shown)

	// Graf i popis crtaju isto razdoblje: graf koji pokazuje drugo od tablice
	// ispod njega laže o tome što se gleda.
	priblizi := r.URL.Query().Get("priblizi") == "1"
	h.postaviGraf(ctx, &data, all, shown, station, thresholdStation, priblizi)
	postaviAdreseGrafa(&data, r.URL.Query(), data.Pogled, priblizi)
	data.Svi = shown // izvješće uzima cijelo razdoblje, ne samo prikazanu stranicu
	data.Readings, data.Pager = paginate(shown, r, readingsPerPage)
	// na grafu se istakne ono što je upravo u tablici
	if n := len(data.Readings); n > 0 && data.Pager.Multi() {
		istakni(data.Chart, data.Readings[n-1].MeasuredAt, data.Readings[0].MeasuredAt)
		istakni(data.ChartUzak, data.Readings[n-1].MeasuredAt, data.Readings[0].MeasuredAt)
	}

	if station != nil {
		if a := h.arh(); a != nil && station.Code != "" {
			data.Krivulje, _ = a.Krivulje(ctx, station.Code)
			h.koritoUzGraf(ctx, &data, station, shown)
		}
		data.JavniURL, data.JavniUvoz = station.JavniURL, station.JavniUvoz
		adresa := station.JavniURL
		if station.TelemetrijaUvoz && strings.TrimSpace(station.TelemetrijaSite) != "" {
			adresa = javnivodostaji.AdresaHidroView(strings.TrimSpace(station.TelemetrijaSite))
			data.JavniURL, data.JavniUvoz, data.JavniTelemetrija = adresa, true, true
		}
		if u := h.uvoznik(); u != nil && adresa != "" {
			if iz := u.IzvorZa(adresa); iz != nil {
				data.JavniIzvor, data.JavnaPoveznica = iz.Naziv(), javnivodostaji.Poveznica(adresa)
			}
			if s, ok := u.Stanje(station.ID.String()); ok {
				data.JavniStanje = &s
			}
		}
	}

	return data, station, true
}

// koritoUzGraf priprema presjek korita ispod grafa: voda po zadnjem dobrom
// očitanju razdoblja (zadnjeDobroZaKorito), pojas kroz koji je u tom
// razdoblju išla, i stupnjevi obrane ucrtani na korito. Gledaju se samo
// očitanja koja smiju dići stadij (models.Reading.VodostajZaStadij), pa
// procjena ne crta vodu. Tek s pragovima na crtežu vidi se ono zbog čega se i
// gleda — koliko korita ostaje iznad zadnjeg stupnja obrane.
func (h *ReadingsHandler) koritoUzGraf(ctx context.Context, data *ReadingHistoryData,
	station *models.Station, prikazano []models.Reading) {
	a := h.arh()
	if a == nil {
		return
	}
	profili, err := a.Profili(ctx, station.Code)
	if err != nil || len(profili) == 0 {
		return
	}
	var prvi *models.Reading // najnovije koje smije dići stadij
	najn, najv := 0, 0
	for i := range prikazano {
		rd := &prikazano[i]
		if !rd.VodostajZaStadij() {
			continue
		}
		if prvi == nil {
			prvi, najn, najv = rd, *rd.LevelCm, *rd.LevelCm
		}
		najn = min(najn, *rd.LevelCm)
		najv = max(najv, *rd.LevelCm)
	}
	if prvi == nil || prvi.JeKota() {
		return // presjek je u cm na letvi, a kota se bez kote nule ne da ucrtati
	}
	pragoviLetve := station.UsporediviPragovi(*prvi.LevelCm)
	station = &pragoviLetve
	var pragovi []PragKorita
	for _, t := range []struct {
		t         models.Threshold
		naziv, cl string
	}{
		{station.Prep, "pripremno", "prep"},
		{station.Regular, "redovna", "regular"},
		{station.Emergency, "izvanredna", "emerg"},
		{station.State, "izvanredno stanje", "crit"},
	} {
		if t.t.IsUsable() {
			pragovi = append(pragovi, PragKorita{Cm: *t.t.Cm, Label: t.naziv, Class: t.cl})
		}
	}
	// Isti presjek kao na kartici letve: spojen iz svih snimaka, novija ima
	// prednost svugdje gdje seže, starija popunjava ostatak. Prije se ovdje
	// birala jedna snimka — najnovija koja pokriva vodu razdoblja — pa je
	// presjek bio niži nego što korito jest: Batinina snimka iz 2020. lijevu
	// obalu presijeca na +166 cm, a spojena seže do +966.
	profil := models.SpojiProfile(profili)
	data.Profili = profili
	data.Profil = &profil
	zadnji := zadnjeDobroZaKorito(prikazano, data.kvarLetve)
	vodostaj := vodostajKorita(profil, zadnji)
	data.Korito = crtajKoritoP(profil, vodostaj, sirokoKorito.sKoritom(pragovi, najn, najv).uSustavu(*data.Station))
	data.KoritoUzak = crtajKoritoP(profil, vodostaj, uskoKorito.sKoritom(pragovi, najn, najv).uSustavu(*data.Station))
	if zadnji == nil {
		data.koritoBezVode(prikazano)
		return
	}
	data.vodaUKoritu(zadnji)
}

// vodaUKoritu dopisuje presjeku protok na slici i opis ispod nje, po
// zadnjem dobrom očitanju zadnji. Kad se kvar uređaja ne da provjeriti
// (slučaj C), uz opis to piše, isto kao u tablici.
func (data *ReadingHistoryData) vodaUKoritu(zadnji *models.Reading) {
	// Protok na samoj slici: kako ga očitanje nosi (izmjeren ili izveden iz
	// krivulje na izvoru), inače iz naše krivulje
	natpis := ""
	if zadnji.FlowM3s != nil {
		natpis = "Q " + brojProtoka(*zadnji.FlowM3s) + " m³/s " + kratkoPodrijetlo(zadnji.FlowMethod)
	} else if q, izvan := protokIzKrivulje(data.Krivulje, zadnji.LocalTime(), zadnji.LevelCm); q != "" {
		natpis = "Q ≈ " + q + " m³/s iz krivulje"
		if izvan {
			natpis = "Q ≈ " + q + " m³/s " + UpozorenjeIzvanKrivulje
		}
	}
	for _, k := range []*KoritoCrtez{data.Korito, data.KoritoUzak} {
		if k != nil {
			k.postaviProtok(natpis)
		}
	}
	data.KoritoOpis = fmt.Sprintf("%s, %s", zadnji.VodostajTekst(),
		zadnji.LocalTime().Format("2.1.2006. 15:04"))
	if s := data.KvarOcitanja[zadnji.ID]; s.Slucaj == service.KvarNeprovjeren {
		data.KoritoOpis += " · " + s.Razlog
	}
}

// zadnjeDobroZaKorito je najnovije prikazano očitanje čiji vodostaj diže
// stadij, a nije ni A ni B (service.KvarLetve.Dobro): isto pravilo kojim vrh
// stranice bira zadnje dobro (zadnjeDobroNaStranici), samo bez
// service.ProzorDobrog, jer presjek crta vodu prikazanog razdoblja, i kad je
// to godina od prije. Ručno očitanje je dobro i usred kvara. nil kad ga nema.
func zadnjeDobroZaKorito(prikazano []models.Reading, k service.KvarLetve) *models.Reading {
	for i := range prikazano {
		if prikazano[i].VodostajZaStadij() && k.Dobro(prikazano[i]) {
			return &prikazano[i]
		}
	}
	return nil
}

// vodostajKorita je vodostaj po kojem se presjek crta: zadnje dobro
// očitanje, a bez njega dno korita, da raspon crteža ostane isti, a voda se
// potom makne (koritoBezVode).
func vodostajKorita(p models.ProfilKorita, zadnji *models.Reading) int {
	if zadnji != nil {
		return *zadnji.LevelCm
	}
	return int(math.Ceil((p.Dno() - p.KotaNule) * 100))
}

// koritoBezVode miče vodu s presjeka kad u prikazanom razdoblju nema dobrog
// očitanja, a ispod presjeka piše zašto: razlog najnovijeg očitanja koje
// nije uzeto, i da kvar nije provjeren kad se ne da provjeriti, jer se tada
// ne zna ima li dobrog (isto kao vrh stranice, vrhUA).
func (data *ReadingHistoryData) koritoBezVode(prikazano []models.Reading) {
	for _, k := range []*KoritoCrtez{data.Korito, data.KoritoUzak} {
		if k != nil {
			k.ImaVode, k.Voda, k.VodaNatpis, k.SirinaVodeM, k.OdrezanSnimak = false, "", "", 0, false
		}
	}
	razlog := service.RazlogKvaraOperatera
	for i := range prikazano {
		if s, ima := data.KvarOcitanja[prikazano[i].ID]; ima && prikazano[i].VodostajZaStadij() {
			razlog = s.Razlog
			break
		}
	}
	data.KoritoBezVode = razlog + ", a dobrog očitanja u prikazanom razdoblju nema"
	if data.kvarLetve.Neprovjeren() {
		data.KoritoBezVode += " · " + service.RazlogProvjeraNeRadi
	}
}

// buildChart crta zadnjih 120 očitanja (ili cijelu godinu) s vodostajem
func niceStep(raw float64) float64 {
	if raw <= 0 {
		return 1
	}
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 5, 10} {
		if raw <= m*mag {
			return m * mag
		}
	}
	return 10 * mag
}

// ShowForm prikazuje obrazac za novo očitanje ili uređivanje postojećeg
func (h *ReadingsHandler) ShowForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, perms := h.base(r)
	data := ReadingFormData{
		CurrentUser: u, Permissions: perms, Sources: models.ReadingSources, OznakaObrasca: novaOznakaObrasca(r),
		States: models.StructureStates, Gates: models.Gates,
		ErrorMessage: r.URL.Query().Get("error"), ActiveNav: "readings", ViewAsBanner: viewBanner(r),
	}
	now := time.Now().In(models.Zagreb)
	rd := &models.Reading{MeasuredAt: now, Source: models.ReadingSourceManual}
	if idStr := r.PathValue("id"); idStr != "" {
		existing, ok := h.ucitajOcitanje(w, r, idStr)
		if !ok {
			return
		}
		if !h.readingService.CanEdit(ctx, perms, existing) {
			http.Error(w, "Nemaš pravo mijenjati ovo očitanje", http.StatusForbidden)
			return
		}
		rd = existing
		data.IsEdit = true
		data.MozeObrisati = h.readingService.CanDelete(ctx, perms, existing)
	} else {
		rd = noviIzUpita(r, rd, data.ErrorMessage != "")
	}
	var ok bool
	data.Station, data.Structure, ok = h.ucitajLetvu(w, r, rd.StationID, rd.StructureID)
	if !ok {
		return
	}
	if !data.IsEdit && !h.pravoNaNovoUObrascu(perms, &data) {
		http.Error(w, "Nemaš pravo upisivati očitanja na ovu letvu", http.StatusForbidden)
		return
	}
	data.Reading = rd
	data.GaugeName, data.GaugeSub = gaugeNames(data.Station, data.Structure)
	data.BackURL = rd.GaugeURL()
	data.BackURL = povratnaPutanja(r.URL.Query().Get("back"), data.BackURL)
	if data.Structure != nil {
		data.postaviVrstuObjekta()
		data.ImaZapornicu, data.ZapornicaNa = h.structureService.ZapornicaObjekta(ctx, data.Structure)
		data.ZapornicaBezUpisa = h.zapornicaBezUpisa(perms, data.ZapornicaNa)
		if latest, err := h.readingService.List(ctx, repository.ReadingFilter{StructureID: data.Structure.ID.String(), Limit: 1}); err == nil && len(latest) > 0 {
			data.Latest = &latest[0]
		}
	} else if latest, err := h.readingService.List(ctx, repository.ReadingFilter{StationID: data.Station.ID.String(), Limit: 1}); err == nil && len(latest) > 0 {
		data.Latest = &latest[0]
	}
	data.Vodostaji = h.poljaVodostajaObrasca(r, &data)
	data.IsField = u != nil && u.IsFieldUser()
	data.Kisomjer = h.kisomjerLetve(ctx, data.Station)
	data.LocalValue = rd.MeasuredAt.In(models.Zagreb).Format("2006-01-02T15:04")
	data.IzvornoUTC = rd.MeasuredAt.UTC().Format(time.RFC3339Nano)
	if a := h.arh(); a != nil && data.Station != nil && data.Station.Code != "" {
		if krivulje, _ := a.Krivulje(ctx, data.Station.Code); len(krivulje) > 0 {
			data.ImaKrivulju = true
			if data.Latest != nil {
				data.ProtokIzKrivulje, data.ProtokIzvan = protokIzKrivulje(krivulje, data.Latest.LocalTime(), data.Latest.LevelCm)
			}
		}
	}

	posaljiStranicu(w, h.tmplForm, "reading_form.html", data, "obrazac očitanja")
}

func parseOptionalInt(s string) (*int, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	f, ok := parseBroj(s)
	if !ok {
		return nil, fmt.Errorf("„%s“ nije broj", strings.TrimSpace(s))
	}
	v := int(math.Round(f))
	return &v, nil
}

// vrijemeIzObrasca je vrijeme očitanja iz obrasca: prazno je sada za novo
// očitanje, a izmjena bez vremena se odbija, da ispravak ne premjesti
// očitanje na trenutak ispravka
func vrijemeIzObrasca(r *http.Request, izmjena bool) (time.Time, error) {
	at := minutaPolja(r.FormValue("measured_at"))
	switch {
	case at == "" && izmjena:
		return time.Time{}, fmt.Errorf("upiši datum i vrijeme očitanja")
	case at == "":
		return time.Now().UTC(), nil
	}
	t, err := vrijemeIzPolja(at)
	if err != nil {
		return time.Time{}, fmt.Errorf("vrijeme očitanja nije čitljivo")
	}
	return izvorniTrenutak(r, at, t.UTC()), nil
}

// izvorniTrenutak: kad izmjena ostavi datum i vrijeme kakvi su bili,
// vrijedi izvorni trenutak očitanja, a ne onaj pročitan iz polja, koje nosi
// samo minute i u dvostrukom satu pomaka sata ne zna koji je od dva sata
func izvorniTrenutak(r *http.Request, polje string, procitano time.Time) time.Time {
	izvorno, err := time.Parse(time.RFC3339Nano, r.FormValue("measured_at_utc"))
	if err != nil || izvorno.In(models.Zagreb).Format("2006-01-02T15:04") != polje {
		return procitano
	}
	return izvorno.UTC()
}

// novoOcitanjeIzObrasca čita obrazac novog očitanja. Identifikator novom
// očitanju daje program, pa se poslani iz obrasca izbaci prije čitanja.
// poljaUpisa su polja obrasca očitanja koja se nakon neuspjelog upisa vraćaju
// u obrazac (adresom preusmjeravanja), da se upisano ne izgubi
var poljaUpisa = append(poljaSati(), "level_cm", "jedinica", "level2_cm", "jedinica2", "oborina_mm", "temp_c", "temp_note", "flow_m3s",
	"flow_method", "flow_note", "gate", "gate_pct", "structure_state",
	"vrsta_biljeske", "note", "measured_at", "source", "observer", "led", "led_posto")

// upisanoUObrascu je dio adrese s onim što je u obrazac bilo upisano
// noviIzUpita postavi letvu ili objekt iz upita. Upis koji nije prošao
// vraća se s porukom i s onim što je bilo upisano, da ga vodočuvar ne mora
// tipkati ponovno.
func noviIzUpita(r *http.Request, rd *models.Reading, greska bool) *models.Reading {
	q := r.URL.Query()
	rd.StationID, rd.StructureID = q.Get("station"), q.Get("structure")
	if !greska || !q.Has("measured_at") {
		return rd
	}
	upisano, err := novoOcitanjeIzObrasca(r)
	if err != nil {
		return rd
	}
	upisano.StationID, upisano.StructureID = rd.StationID, rd.StructureID
	return upisano
}

func upisanoUObrascu(r *http.Request) string {
	v := url.Values{}
	for _, k := range poljaUpisa {
		if s := r.PostFormValue(k); s != "" {
			v.Set(k, s)
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "&" + v.Encode()
}

func novoOcitanjeIzObrasca(r *http.Request) (*models.Reading, error) {
	_ = r.FormValue("id") // pročita obrazac, da bi se polje dalo izbaciti
	r.Form.Del("id")
	r.PostForm.Del("id")
	return readingFromForm(r)
}

// otvorenostIzObrasca je koliko je zapornica otvorena; čita se samo uz
// otvorenu zapornicu, inače polje (skriveno u obrascu) ne vrijedi
func otvorenostIzObrasca(r *http.Request, gate string) (*int, error) {
	if gate != models.GateOpen {
		return nil, nil
	}
	pct, err := parseOptionalInt(r.FormValue("gate_pct"))
	if err != nil {
		return nil, fmt.Errorf("otvorenost zapornice: %w", err)
	}
	return pct, nil
}

func readingFromForm(r *http.Request) (*models.Reading, error) {
	rd := &models.Reading{
		StationID:      strings.TrimSpace(r.FormValue("station_id")),
		StructureID:    strings.TrimSpace(r.FormValue("structure_id")),
		Source:         strings.TrimSpace(r.FormValue("source")),
		StructureState: strings.TrimSpace(r.FormValue("structure_state")),
		Gate:           strings.TrimSpace(r.FormValue("gate")),
		Observer:       strings.TrimSpace(r.FormValue("observer")),
		Note:           strings.TrimSpace(r.FormValue("note")),
		VrstaBiljeske:  vrstaBiljeskeIz(r.FormValue("vrsta_biljeske")),
	}
	if idStr := r.FormValue("id"); idStr != "" {
		id, err := uuid.Parse(idStr)
		if err != nil {
			return nil, fmt.Errorf("neispravan identifikator očitanja")
		}
		rd.ID = id
	}
	var err error
	if rd.MeasuredAt, err = vrijemeIzObrasca(r, rd.ID != uuid.Nil); err != nil {
		return nil, err
	}
	if rd.LevelCm, err = parseOptionalInt(r.FormValue("level_cm")); err != nil {
		return nil, fmt.Errorf("vodostaj: %w", err)
	}
	if rd.Level2Cm, err = parseOptionalInt(r.FormValue("level2_cm")); err != nil {
		return nil, fmt.Errorf("nizvodni vodostaj: %w", err)
	}
	if rd.GatePct, err = otvorenostIzObrasca(r, rd.Gate); err != nil {
		return nil, err
	}
	if err := satiIzObrasca(r, rd); err != nil {
		return nil, err
	}
	if err := decimaleIzObrasca(r, rd); err != nil {
		return nil, err
	}
	if err := ledIzObrasca(r, rd); err != nil {
		return nil, err
	}
	rd.TempNote = strings.TrimSpace(r.FormValue("temp_note"))
	rd.FlowNote = strings.TrimSpace(r.FormValue("flow_note"))
	if m := strings.ToUpper(strings.TrimSpace(r.FormValue("flow_method"))); models.JeFlowMethod(m) {
		rd.FlowMethod = m
	}
	return rd, nil
}

// ledIzObrasca čita ledenu pojavu; postotak površine vrijedi samo uz
// ledohod, pa se uz drugu pojavu ne čita (ostao bi od ranijeg izbora).
func ledIzObrasca(r *http.Request, rd *models.Reading) error {
	rd.Led = strings.TrimSpace(r.FormValue("led"))
	if rd.Led != models.LedLedohod {
		return nil
	}
	var err error
	if rd.LedPosto, err = parseOptionalInt(r.FormValue("led_posto")); err != nil {
		return fmt.Errorf("ploveći led: %w", err)
	}
	return nil
}

// decimaleIzObrasca čita temperaturu, protok i kišu s kišomjera uz letvu
func decimaleIzObrasca(r *http.Request, rd *models.Reading) error {
	var err error
	if rd.TempC, err = decimalaIzObrasca(r.FormValue("temp_c")); err != nil {
		return fmt.Errorf("temperatura: %w", err)
	}
	if rd.FlowM3s, err = decimalaIzObrasca(r.FormValue("flow_m3s")); err != nil {
		return fmt.Errorf("protok: %w", err)
	}
	if rd.RainMm, err = decimalaIzObrasca(r.FormValue("oborina_mm")); err != nil {
		return fmt.Errorf("oborina: %w", err)
	}
	return nil
}

// decimalaIzObrasca čita decimalni broj iz obrasca; prazno je nema, a
// decimalni zarez vrijedi koliko i točka. Neispravan tekst je greška, ne
// tiho prazno: krivo utipkana temperatura ne smije nestati.
func decimalaIzObrasca(s string) (*float64, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	f, ok := parseBroj(s)
	if !ok {
		return nil, fmt.Errorf("„%s“ nije broj", strings.TrimSpace(s))
	}
	return &f, nil
}

// protokIzKrivulje je procjena protoka po HQ krivulji koja je vrijedila u
// trenutku očitanja, ispisana po pravilu protoka (brojProtoka); prazno kad
// krivulje nema ili vodostaj pada dalje od dopuštenog produljenja njezinih
// odsječaka. Izvan
// javlja da je procjena produljenje krivulje preko umjerenog raspona.
func protokIzKrivulje(krivulje []models.HQKrivulja, kad time.Time, cm *int) (q string, izvan bool) {
	if cm == nil {
		return "", false
	}
	k := krivuljaZa(krivulje, kad)
	if k == nil {
		return "", false
	}
	v, izvan, ok := k.ProtokProsiren(*cm)
	if !ok {
		return "", false
	}
	return brojProtoka(v), izvan
}

// UpozorenjeIzvanKrivulje je natpis uz procjenu koja je produljenje krivulje
const UpozorenjeIzvanKrivulje = "izvan raspona krivulje"

// ProtokLetve je procjena ili mjerenje protoka za pregled letvi
type ProtokLetve struct {
	Q        string
	Izmjeren bool
	Izvan    bool
}

// protokLetve nalazi krivulje letve u arhivi i vraća procjenu protoka za
// zadnje očitanje, za pregled svih letvi
func (h *ReadingsHandler) protokLetve(ctx context.Context, g models.GaugeSummary) ProtokLetve {
	if g.Latest == nil || g.StationID == "" {
		return ProtokLetve{}
	}
	if g.Latest.FlowM3s != nil {
		return ProtokLetve{Q: brojProtoka(*g.Latest.FlowM3s), Izmjeren: protokJeIzmjeren(*g.Latest)}
	}
	a := h.arh()
	if a == nil || g.Latest.LevelCm == nil {
		return ProtokLetve{}
	}
	id, err := uuid.Parse(g.StationID)
	if err != nil {
		return ProtokLetve{}
	}
	st, err := h.stationService.GetStation(ctx, id)
	if err != nil || st == nil || st.Code == "" {
		return ProtokLetve{}
	}
	krivulje, _ := a.Krivulje(ctx, st.Code)
	q, izvan := protokIzKrivulje(krivulje, g.Latest.LocalTime(), g.Latest.LevelCm)
	return ProtokLetve{Q: q, Izvan: izvan}
}

func (h *ReadingsHandler) zapornicaBezUpisa(perms *models.UserPermissions, cs *models.Structure) bool {
	return cs != nil && !h.readingService.CanRecordStructure(perms, cs)
}

// pravoNaNovoUObrascu javlja smije li osoba otvoriti obrazac novog
// očitanja; na tuđu letvu postaje obrazac traži izvor (TraziIzvor)
func (h *ReadingsHandler) pravoNaNovoUObrascu(perms *models.UserPermissions, data *ReadingFormData) bool {
	if data.Structure != nil {
		return h.readingService.CanRecordStructure(perms, data.Structure)
	}
	p := h.readingService.PravaNaLetvu(perms, data.Station)
	data.TraziIzvor = !p.Upisuje && p.UzIzvor
	return p.MozeUpisati()
}

// HandleCreate upisuje novo očitanje; isti obrazac poslan dvaput upiše se jednom
func (h *ReadingsHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	_, perms := h.base(r)
	rd, err := novoOcitanjeIzObrasca(r)
	// tko ne smije upisivati, odgovor dobije od servisa, a ne pravila unosa
	if err == nil && h.smijeUpisati(r, perms, models.GaugeSummary{StationID: rd.StationID, StructureID: rd.StructureID}) {
		err = h.vodostajiIzObrasca(r, rd, nil)
	}
	if err != nil {
		redirectWith(w, r, natragNaNovoOcitanje(r, err), "error", err.Error())
		return
	}
	vec, err := h.readingService.CreateJednom(r.Context(), perms, rd, oznakaIzObrasca(r))
	if err != nil {
		redirectWith(w, r, natragNaNovoOcitanje(r, err), "error", porukaGreskeOcitanja("upis", err, true))
		return
	}
	poruka := h.porukaUpisaOcitanja(r, rd, vec)
	redirectWith(w, r, povratnaPutanja(r.FormValue("back"), rd.GaugeURL()), "success", poruka)
}

// porukaUpisaOcitanja je poruka o uspjehu nakon upisa novog očitanja; kad za
// istu letvu i minutu već postoji ručno očitanje drukčijeg vodostaja, dodaje
// upozorenje, a ime pokazuje samo osobi koja vidi stranicu letve.
func (h *ReadingsHandler) porukaUpisaOcitanja(r *http.Request, rd *models.Reading, vec bool) string {
	if vec {
		return "Očitanje je već upisano."
	}
	drugo := h.readingService.DrugoRucnoUIstojMinuti(r.Context(), rd)
	return tekstUpisaOcitanja(drugo, vidiStranicuLetve(r))
}

func vidiStranicuLetve(r *http.Request) bool {
	vis, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	return vis.Sees(models.ModuleReadings)
}

func tekstUpisaOcitanja(drugo *models.Reading, vidiIme bool) string {
	if drugo == nil || drugo.LevelCm == nil {
		return "Očitanje je upisano."
	}
	detalj := drugo.VodostajTekst()
	if ime := strings.TrimSpace(drugo.Observer); vidiIme && ime != "" {
		detalj += ", " + ime
	}
	return fmt.Sprintf("Očitanje je upisano. Za to vrijeme već postoji ručno očitanje (%s). Krivo ispravi na stranici letve.", detalj)
}

// natragNaNovoOcitanje je obrazac novog očitanja s onim što je bilo upisano,
// kad upis nije prošao
func natragNaNovoOcitanje(r *http.Request, razlog error) string {
	letva := url.Values{"station": {strings.TrimSpace(r.FormValue("station_id"))}, "structure": {strings.TrimSpace(r.FormValue("structure_id"))}, "back": {r.FormValue("back")}}
	return natragUzOznaku(r, "/readings/new?"+letva.Encode()+upisanoUObrascu(r), razlog)
}

func (h *ReadingsHandler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	_, perms := h.base(r)
	rd, err := readingFromForm(r)
	if err != nil {
		redirectWith(w, r, "/readings/edit/"+r.FormValue("id"), "error", err.Error())
		return
	}
	if rd.ID == uuid.Nil {
		http.Error(w, "Nedostaje identifikator očitanja", http.StatusBadRequest)
		return
	}
	if err := h.dopuniIzmjenu(r, perms, rd); err != nil {
		redirectWith(w, r, natragNaIspravak(r, rd), "error", porukaGreskeOcitanja("izmjena", err, false))
		return
	}
	if err := h.readingService.Update(r.Context(), perms, rd); err != nil {
		redirectWith(w, r, natragNaIspravak(r, rd), "error", porukaGreskeOcitanja("izmjena", err, false))
		return
	}
	redirectWith(w, r, rd.GaugeURL(), "success", "Očitanje je izmijenjeno.")
}

func (h *ReadingsHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	_, perms := h.base(r)
	id, err := uuid.Parse(r.FormValue("id"))
	if err != nil {
		http.Error(w, "Neispravan identifikator očitanja", http.StatusBadRequest)
		return
	}
	deleted, err := h.readingService.Delete(r.Context(), perms, id)
	if err != nil {
		redirectWith(w, r, "/readings", "error", porukaGreskeOcitanja("brisanje", err, false))
		return
	}
	redirectWith(w, r, deleted.GaugeURL(), "success", "Očitanje je obrisano; zapis ostaje u povijesti.")
}

// porukaGreskeOcitanja pretvara tehničke greške baze (osobito SQLITE_BUSY) u
// jasnu poruku na hrvatskom, dok tehnički opis ide samo u dnevnik programa.
// Naše vlastite poruke (prava, rasponi, sukobi) ostaju nepromijenjene.
func porukaGreskeOcitanja(radnja string, err error, uObrascu bool) string {
	if service.JeZauzetaBaza(err) {
		log.Printf("očitanje (%s): baza zauzeta: %v", radnja, err)
		if uObrascu {
			return "Baza je trenutačno zauzeta. Pokušaj ponovno za nekoliko sekundi, upisano je ostalo u obrascu."
		}
		return "Baza je trenutačno zauzeta. Pokušaj ponovno za nekoliko sekundi."
	}
	if service.JeTehnickaGreskaBaze(err) {
		log.Printf("očitanje (%s): %v", radnja, err)
		if uObrascu {
			return "Očitanje trenutačno nije spremljeno. Pokušaj ponovno, upisano je ostalo u obrascu."
		}
		return "Očitanje trenutačno nije spremljeno. Pokušaj ponovno."
	}
	return err.Error()
}

// HandleFollow uključuje ili isključuje čuvanje cijele povijesti jedne letve
// na ovom čvoru. Odluka je lokalna: druga računala ostaju kakva jesu.
func (h *ReadingsHandler) HandleFollow(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if perms == nil || !perms.IsGlobalAdmin {
		http.Error(w, "Što računalo drži na disku određuje administrator", http.StatusForbidden)
		return
	}
	if h.followRepo == nil {
		http.Error(w, "Praćenje letava nije dostupno", http.StatusInternalServerError)
		return
	}
	key := strings.TrimSpace(r.FormValue("gauge_key"))
	name := strings.TrimSpace(r.FormValue("name"))
	back := povratnaPutanja(r.FormValue("back"), "/readings")
	var err error
	var msg string
	if r.FormValue("follow") == "1" {
		err, msg = h.followRepo.Add(r.Context(), key, name), "Ovo računalo od sada čuva cijelu povijest letve "+name+"."
	} else {
		err, msg = h.followRepo.Remove(r.Context(), key), "Ovo računalo više ne dovlači stariju povijest letve "+name+"; već preuzeta očitanja ostaju."
	}
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	if h.onFollowChange != nil {
		h.onFollowChange()
	}
	redirectWith(w, r, back, "success", msg)
}

// prorijedi svodi dugačak niz na oko ciljBroj točaka za crtanje, ali tako da
// vrhovi ostanu. Godina satnih vodostaja ima 8.760 točaka; nacrtati ih sve
// znači tešku sliku, a uzeti svaku n-tu znači izgubiti vrh vala — a vrh je
// jedino zbog čega se graf i gleda.
//
// Zato se niz dijeli na razdoblja i iz svakog se uzima najniža i najviša
// vrijednost, u vremenskom redu. Crta time postaje omotnica: pokazuje raspon
// kroz koji je voda išla, bez izmišljanja i bez zaglađivanja vrhova.
func prorijedi(pts []models.Reading, ciljBroj int) []models.Reading {
	if ciljBroj < 4 || len(pts) <= ciljBroj {
		return pts
	}
	poredak := make([]models.Reading, len(pts))
	copy(poredak, pts)
	sort.Slice(poredak, func(i, j int) bool { return poredak[i].MeasuredAt.Before(poredak[j].MeasuredAt) })

	kosara := len(poredak) * 2 / ciljBroj // dvije točke po košari
	if kosara < 2 {
		return poredak
	}
	out := make([]models.Reading, 0, ciljBroj+2)
	for i := 0; i < len(poredak); i += kosara {
		kraj := i + kosara
		if kraj > len(poredak) {
			kraj = len(poredak)
		}
		naj, nis := i, i
		for j := i; j < kraj; j++ {
			if poredak[j].LevelCm == nil {
				continue
			}
			if poredak[naj].LevelCm == nil || *poredak[j].LevelCm > *poredak[naj].LevelCm {
				naj = j
			}
			if poredak[nis].LevelCm == nil || *poredak[j].LevelCm < *poredak[nis].LevelCm {
				nis = j
			}
		}
		if naj == nis {
			out = append(out, poredak[naj])
			continue
		}
		prvi, drugi := naj, nis
		if nis < naj {
			prvi, drugi = nis, naj
		}
		out = append(out, poredak[prvi], poredak[drugi])
	}
	return out
}

// primijeniIspravke stavlja ispravke preko arhivskih vrijednosti. Izvorna
// vrijednost ostaje uz njih: ispravak se mora moći vidjeti i povući, inače je
// to prepisivanje, a ne ispravljanje.
func primijeniIspravke(vals []models.SpojenaVrijednost, ispravci map[int64]models.ArhivaIspravak) {
	if len(ispravci) == 0 {
		return
	}
	for i := range vals {
		is, ima := ispravci[vals[i].Kad.Unix()]
		if !ima {
			continue
		}
		vals[i].Izvorno = vals[i].Vrijednost
		vals[i].Vrijednost = is.Vrijednost
		vals[i].Ispravljeno = true
		vals[i].Razlog = is.Razlog
	}
}

// zadrziVrstu kaže da izmjena ostavlja zapisanu vrstu bilješke: obrazac je
// nije mijenjao (ostaje i vrsta koja je s drugog računala stigla dok je
// obrazac bio otvoren) ili je to vrsta iz novijeg programa koju ovaj ne zna
func zadrziVrstu(r *http.Request) bool {
	v := strings.TrimSpace(r.FormValue("vrsta_biljeske"))
	if v != "" && vrstaBiljeskeIz(v) == "" {
		return true
	}
	return r.Form.Has("vrsta_biljeske_prije") && v == r.FormValue("vrsta_biljeske_prije")
}

// vrstaBiljeskeIz prima samo ono što je na zatvorenom popisu. Vrsta ima
// posljedicu na brojke, pa se ne smije primiti što god stigne iz obrasca.
func vrstaBiljeskeIz(v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	if models.JeVrstaBiljeske(v) {
		return v
	}
	return ""
}

// primijeniBiljeske stavlja uz vrijednost ono što je čovjek o njoj rekao.
// Ne dira ni vrijednost ni oznaku ispravka — bilješka svjedoči, ne mijenja.
func primijeniBiljeske(vals []models.SpojenaVrijednost, biljeske map[int64]models.ArhivaBiljeska) {
	if len(biljeske) == 0 {
		return
	}
	for i := range vals {
		b, ima := biljeske[vals[i].Kad.Unix()]
		if !ima {
			continue
		}
		vals[i].Biljeska = b.Tekst
		vals[i].BiljeskaTko = b.Tko
		vals[i].BiljeskaVrsta = b.Vrsta
		vals[i].BiljeskaPouzdana = b.Pouzdana()
	}
}

// HandleZalijepiPregled čita zalijepljena očitanja i pokazuje što bi se
// upisalo. Ništa se ne upisuje dok čovjek ne potvrdi.
func (h *ReadingsHandler) HandleZalijepiPregled(w http.ResponseWriter, r *http.Request) {
	station, ok := h.ucitajPostaju(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	// skupni unos se vraća u karticu Uvoz i izvoz, gdje je i obrazac
	back := "/readings/station/" + station.ID.String() + "/uvoz-izvoz"
	_, perms := h.base(r)
	if !h.readingService.CanRecordStation(perms, station) {
		redirectWith(w, r, back, "error", "Nemaš pravo upisivati očitanja na "+station.Name)
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		_ = r.ParseForm()
	}
	tekst := r.FormValue("tekst")
	if f, _, err := r.FormFile("datoteka"); err == nil {
		defer f.Close()
		b, err := procitajDatoteku(f, 16<<20)
		if err != nil {
			redirectWith(w, r, back, "error", err.Error())
			return
		}
		if len(b) > 0 {
			// .xlsx počinje kao zip; sve ostalo se čita kao tekst
			if len(b) > 2 && b[0] == 'P' && b[1] == 'K' {
				redci, err := procitajXLSX(b)
				if err != nil {
					redirectWith(w, r, back, "error", err.Error())
					return
				}
				t, _, err := xlsxUOcitanja(redci)
				if err != nil {
					redirectWith(w, r, back, "error", err.Error())
					return
				}
				tekst = t
			} else if bytes.HasPrefix(b, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
				redirectWith(w, r, back, "error",
					"Ovo je stari Excel oblik (.xls). Spremi datoteku kao .xlsx pa je ponovno pošalji.")
				return
			} else {
				tekst = strings.TrimPrefix(string(b), "\ufeff")
			}
		}
	}
	if strings.TrimSpace(tekst) == "" {
		redirectWith(w, r, back, "error", "Zalijepi očitanja ili odaberi datoteku")
		return
	}
	redci, satni, err := citajZalijepljeno(tekst)
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}

	data := PregledUvoza{Station: station, GaugeName: station.Name, Satni: satni, Redci: redci}
	if station.UpisujeKotu() {
		data.Jedinica = jedinicaUnosa(*station, r.FormValue("jedinica"))
		procitajJedinicuUnosa(redci, *station, data.Jedinica, time.Now())
	} else {
		oznaciIzvanRasponaUnosa(redci, station.KotaNM, time.Now())
	}
	data.Od, data.Do, data.Greske = rasponRedaka(redci)
	postojece, err := h.postojecaOcitanjaZaPregled(r.Context(), station, data.Od, data.Do)
	if err != nil {
		redirectWith(w, r, back, "error", porukaPostojecih(err))
		return
	}
	data.Novih, data.Istih, data.Razlicitih = usporedi(data.Redci, postojece)
	h.pokaziPregledUnosa(w, r, &data)
}

// porukaPostojecaOcitanja kaže osobi da pregled skupnog unosa ne može
// usporediti zalijepljene retke s postojećima
const porukaPostojecaOcitanja = "Postojeća očitanja trenutačno se ne daju pročitati. Pokušaj ponovno."

// porukaUnosBezArhive: dio upisanih dana drži arhiva, pa program ne zna što je
// za njih već upisano; noviji dani se i dalje daju upisati.
const porukaUnosBezArhive = "Očitanja za dio ovih dana čuva arhiva vodostaja, a ona sad nije otvorena, pa se ne vidi što je već upisano. Ostavi samo novije dane ili pokušaj ponovno kasnije."

func porukaPostojecih(err error) string {
	if errors.Is(err, repository.ErrArhivaZaboravljenih) {
		return porukaUnosBezArhive
	}
	return porukaPostojecaOcitanja
}

// rasponRedaka je prvi i zadnji trenutak ispravnih redaka i broj neispravnih;
// bez ijednog ispravnog oba su trenutka nula.
func rasponRedaka(redci []ZalijepljenoOcitanje) (od, do time.Time, greske int) {
	for _, x := range redci {
		if x.Greska != "" {
			greske++
			continue
		}
		if od.IsZero() || x.Kad.Before(od) {
			od = x.Kad
		}
		if x.Kad.After(do) {
			do = x.Kad
		}
	}
	return od, do, greske
}

// postojecaOcitanjaZaPregled čita spremljena očitanja letve od prvog do
// zadnjeg upisanog trenutka, za usporedbu u pregledu skupnog unosa. Stariji
// dani se ne čitaju, pa ni zatvorena arhiva ne smeta unosu novih očitanja.
// Grešku bilježi u dnevnik programa.
func (h *ReadingsHandler) postojecaOcitanjaZaPregled(ctx context.Context, station *models.Station, od, do time.Time) (map[int64]models.SpojenaVrijednost, error) {
	if od.IsZero() {
		return nil, nil
	}
	sve, err := h.readingService.List(ctx, repository.ReadingFilter{StationID: station.ID.String(), From: od, To: do})
	if err != nil {
		log.Printf("skupni unos, postojeća očitanja letve %s: %v", station.Code, err)
		return nil, err
	}
	postojece := make(map[int64]models.SpojenaVrijednost, len(sve))
	for _, rd := range sve {
		if rd.LevelCm != nil {
			postojece[rd.MeasuredAt.UTC().Unix()] = models.SpojenaVrijednost{Vrijednost: float64(*rd.LevelCm)}
		}
	}
	return postojece, nil
}

// pokaziPregledUnosa iscrtava pregled u kartici letve „Uvoz i izvoz”, na
// mjestu obrazaca, s popisom letava i karticama letve (goCOP-m3, 12)
func (h *ReadingsHandler) pokaziPregledUnosa(w http.ResponseWriter, r *http.Request, p *PregledUvoza) {
	data, _, ok := h.podaciOcitanja(w, r)
	if !ok {
		return
	}
	data.LetvaStranica, data.PregledUnosa = "uvoz", p
	posaljiStranicu(w, h.tmplHistory, "reading_history.html", data, "stranica letve")
}

// potvrdjenaOcitanja su očitanja iz potvrđenog pregleda skupnog unosa. Redak
// čije se vrijeme ili vodostaj ne da pročitati izostavlja se.
func potvrdjenaOcitanja(forma url.Values, station *models.Station, podrijetlo string, user *models.User) []models.Reading {
	jedinica := ""
	if station.UpisujeKotu() {
		jedinica = jedinicaUnosa(*station, forma.Get("jedinica"))
	}
	var ocitanja []models.Reading
	for i, kad := range forma["kad"] {
		t, err := time.Parse(time.RFC3339, kad)
		if err != nil {
			continue
		}
		v, ok := parseBroj(nth(forma["vrijednost"], i))
		if !ok {
			continue
		}
		cm := int(v)
		ref := podrijetlo + ":" + t.UTC().Format(time.RFC3339)
		ocitanja = append(ocitanja, models.Reading{
			ID:         db.StableID("reading", station.ID.String()+"|"+ref),
			StationID:  station.ID.String(),
			MeasuredAt: t.UTC(),
			LevelCm:    &cm,
			Jedinica:   jedinica,
			Source:     models.ReadingSourceImport,
			Origin:     podrijetlo,
			SourceRef:  ref,
			UserID:     user.ID.String(),
		})
	}
	return ocitanja
}

// HandleZalijepiPotvrda upisuje očitanja koja je čovjek vidio i potvrdio.
func (h *ReadingsHandler) HandleZalijepiPotvrda(w http.ResponseWriter, r *http.Request) {
	station, ok := h.ucitajPostaju(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	// skupni unos se vraća u karticu Uvoz i izvoz, gdje je i obrazac
	back := "/readings/station/" + station.ID.String() + "/uvoz-izvoz"
	_, perms := h.base(r)
	user, _ := r.Context().Value(contextKeyUser).(*models.User)
	if err := r.ParseForm(); err != nil || user == nil {
		redirectWith(w, r, back, "error", "Neispravan zahtjev")
		return
	}
	podrijetlo := strings.TrimSpace(r.FormValue("podrijetlo"))
	if podrijetlo == "" {
		podrijetlo = "letva.voda.hr — zalijepljeno"
	}
	ocitanja := potvrdjenaOcitanja(r.Form, station, podrijetlo, user)
	if len(ocitanja) == 0 {
		redirectWith(w, r, back, "error", "Nijedno očitanje nije potvrđeno")
		return
	}
	n, err := h.readingService.UveziZalijepljena(r.Context(), perms, station, ocitanja)
	if err != nil {
		redirectWith(w, r, back, "error", porukaGreskeOcitanja("skupni unos", err, false))
		return
	}
	poruka := fmt.Sprintf("Upisano %d od %d očitanja.", n, len(ocitanja))
	if n < len(ocitanja) {
		poruka += " Ostala su već bila upisana."
	}
	redirectWith(w, r, back, "success", poruka)
}

// ispravljiva su očitanja koja osoba smije ispraviti, po identifikatoru. Na
// letvi postaje po pravu ispravka (autor dok upisuje na letvu, pa još 72 h;
// tuđe tko odgovara za letvu), na objektu kao dosad: sva, kad osoba
// upisuje na objekt.
func (h *ReadingsHandler) ispravljiva(perms *models.UserPermissions, station *models.Station,
	upisujeNaObjekt bool, ocitanja []models.Reading) map[uuid.UUID]bool {
	out := make(map[uuid.UUID]bool, len(ocitanja))
	if station == nil {
		for _, rd := range ocitanja {
			out[rd.ID] = upisujeNaObjekt
		}
		return out
	}
	prava, sad := h.readingService.PravaNaLetvu(perms, station), time.Now()
	for i := range ocitanja {
		// vodostaj upisan s objekta ispravlja se na objektu
		out[ocitanja[i].ID] = !ocitanja[i].VezanoUzObjekt() && !ocitanja[i].IzArhive && prava.MozeIspraviti(&ocitanja[i], sad)
	}
	return out
}

// briseNaLetvi javlja odgovara li osoba za letvu postaje, pa briše i tuđa
// očitanja; na vodnoj građevini ispravak u tablici se ne nudi
func (h *ReadingsHandler) briseNaLetvi(perms *models.UserPermissions, station *models.Station) bool {
	return station != nil && h.readingService.PravaNaLetvu(perms, station).MozeObrisati()
}

// postaviVrstuObjekta: crpna stanica, ustava, i ima li stanica letvu vanjske
// strane (pa očitanje nosi oba vodostaja)
func (d *ReadingFormData) postaviVrstuObjekta() {
	d.IsPump = d.Structure.IsPumpingStation()
	d.IsSluice = d.Structure.Kind == models.StructureKindSluice
	d.DrugaLetva = d.IsPump && d.Structure.StationDownID != ""
	d.States = d.Structure.StanjaObjekta(d.Reading.StructureState)
	d.Agregati = agregatiObrasca(d.Structure, *d.Reading)
}

// PoljeAgregata je polje za sate rada jednog agregata u obrascu očitanja
type PoljeAgregata struct {
	Broj int
	Sati *int
}

var kratkiOpisProtoka = map[string]string{
	models.FlowMethodKrivulja: "iz krivulje",
	models.FlowMethodProcjena: "procjena",
}

// kratkoPodrijetlo je odakle je protok očitanja, kratko za natpis na slici
// korita: protok iz krivulje i procjena nisu izmjereni
func kratkoPodrijetlo(metoda string) string {
	if s, ok := kratkiOpisProtoka[metoda]; ok {
		return s
	}
	return "izmjereno"
}

// postaviFaze upisuje očitanjima stadij po pragovima letve (faza). Očitanje
// čiji vodostaj ne ide u račun (procjena, nepouzdano) nema stadij: vidi se uz
// sivu značku vrste, ali program s njim ne računa.
func postaviFaze(ocitanja []models.Reading, faza func(*int) models.DefensePhase) {
	for i := range ocitanja {
		ocitanja[i].Phase = models.PhaseUnknown
		if !ocitanja[i].VodostajIzvanStadija() {
			ocitanja[i].Phase = faza(ocitanja[i].LevelCm)
		}
	}
}

// zadnjeZaZaglavlje je najnovije očitanje čiji vodostaj diže stadij, za
// veliku vrijednost i stadij na vrhu stranice letve; nil kad ga nema.
func zadnjeZaZaglavlje(ocitanja []models.Reading) *models.Reading {
	for _, rd := range ocitanja {
		if !rd.VodostajIzvanStadija() {
			return &rd
		}
	}
	return nil
}

// postaviVrh upisuje očitanje za vrh stranice (zadnjeZaVrh). Kad najnovije
// očitanje letve nema vodostaja (samo temperatura vode ili led), a letva je
// u zadnjih 14 dana bila iznad praga, na vrhu ostaje zadnji vodostaj sa
// stadijem, a o novijem upisu piše rečenica (NovijiUpis), kao u popisu
// Očitanja.
func (data *ReadingHistoryData) postaviVrh(ocitanja []models.Reading, objekt bool) {
	data.Latest = zadnjeZaVrh(ocitanja, objekt)
	if objekt || data.Latest == nil || data.Latest.LevelCm != nil {
		return
	}
	if v := ranijiVodostaj(ocitanja, data.Latest.MeasuredAt); v != nil {
		data.NovijiUpis = velikoSlovo(novijiUpis(data.Latest, time.Now())) + "."
		data.Latest = v
	}
}

// ranijiVodostaj je zadnje očitanje čiji vodostaj diže stadij, kad je letva
// u service.ProzorDobrog prije kad bila iznad praga; inače nil. Isto pravilo
// kao u pregledu letava (service.ReadingService.Overview).
func ranijiVodostaj(ocitanja []models.Reading, kad time.Time) *models.Reading {
	var zadnje *models.Reading
	for _, o := range ocitanja {
		if kad.Sub(o.MeasuredAt) > service.ProzorDobrog {
			break
		}
		if o.LevelCm == nil || o.VodostajIzvanStadija() {
			continue
		}
		if zadnje == nil {
			zadnje = &o
		}
		if o.Phase.InForce() {
			return zadnje
		}
	}
	return nil
}

// zadnjeZaVrh je očitanje za vrh stranice. Letvi je to zadnje čiji vodostaj
// diže stadij (zadnjeZaZaglavlje). Objektu najnovije očitanje nosi stanje i
// zapornicu, pa ostaje na vrhu, a vodostaj i stadij su iz zadnjeg koje diže
// stadij, kao u pregledu Očitanja.
func zadnjeZaVrh(ocitanja []models.Reading, objekt bool) *models.Reading {
	pouzdano := zadnjeZaZaglavlje(ocitanja)
	if !objekt || len(ocitanja) == 0 {
		return pouzdano
	}
	vrh := ocitanja[0]
	vrh.LevelCm, vrh.Level2Cm, vrh.Phase, vrh.VrstaBiljeske = nil, nil, models.PhaseUnknown, ""
	if pouzdano != nil {
		vrh.LevelCm, vrh.Level2Cm, vrh.Phase, vrh.VrstaBiljeske = pouzdano.LevelCm, pouzdano.Level2Cm, pouzdano.Phase, pouzdano.VrstaBiljeske
	}
	return &vrh
}
