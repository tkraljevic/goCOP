package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// JournalsHandler: građevinski dnevnici — popis po području, naslovnica,
// listovi po danu, upisi, nalozi i ispis
type JournalsHandler struct {
	journals      *service.JournalService
	users         *service.UserService
	maintenance   *service.MaintenanceService
	sections      *service.SectionService
	stations      *service.StationService
	tmplIzbor     *template.Template
	tmplCOP       *template.Template
	tmplCOPForm   *template.Template
	tmplList      *template.Template
	tmplForm      *template.Template
	tmplJournal   *template.Template
	tmplSheet     *template.Template
	tmplPrint     *template.Template
	tmplObracun   *template.Template
	tmplDezurstva *template.Template
	tmplIORS      *template.Template
	// obracun daje blagdane i koeficijente iz baze; nil znači ono što program nosi u sebi
	obracun  func() *service.ObracunService
	izvjesca func() *service.IzvjescaService
	potpis   func() *service.PotpisService
	akti     func() *service.AktService
	opcije   func(context.Context) models.Opcije
}

func (h *JournalsHandler) SetPotpis(f func() *service.PotpisService)       { h.potpis = f }
func (h *JournalsHandler) SetOpcije(f func(context.Context) models.Opcije) { h.opcije = f }

// SetAkti spaja dnevnik COP-a s aktima, radi provjere nedostajućih obavijesti
func (h *JournalsHandler) SetAkti(f func() *service.AktService) { h.akti = f }

// SetIzvjesca spaja razdjelnicu s dnevnim izvješćima, radi broja na kartici
func (h *JournalsHandler) SetIzvjesca(f func() *service.IzvjescaService) { h.izvjesca = f }

// SetObracun spaja rukovatelja s postavkama obračuna
func (h *JournalsHandler) SetObracun(f func() *service.ObracunService) { h.obracun = f }

func (h *JournalsHandler) postavkeObracuna() *service.ObracunService {
	if h.obracun == nil {
		return nil
	}
	return h.obracun()
}

func NewJournalsHandler(j *service.JournalService, users *service.UserService, m *service.MaintenanceService,
	sections *service.SectionService, stations *service.StationService,
	izbor, list, form, journal, cop, copForm, sheet, print, obracun, dezurstva, iors *template.Template) *JournalsHandler {
	return &JournalsHandler{journals: j, users: users, maintenance: m, sections: sections, stations: stations,
		tmplIzbor: izbor, tmplCOP: cop, tmplCOPForm: copForm, tmplList: list, tmplForm: form, tmplJournal: journal, tmplSheet: sheet, tmplPrint: print, tmplObracun: obracun, tmplDezurstva: dezurstva, tmplIORS: iors}
}

// JournalPageData su podaci svih stranica dnevnika; što stranica ne treba ostaje prazno
type JournalPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	Areas       []models.Area
	Area        *models.Area
	// Opseg je doseg dnevnika iz kojeg se računaju prava: sektor i njegova
	// područja za COP, jedno područje za uslugu.
	Opseg    models.Opseg
	Journals []models.Journal
	// Vrsta je dnevnik koji se gleda; prazno na razdjelnici.
	Vrsta   string
	BrojCOP int
	// BrojDezurstava je broj dežurstava u planovima koje osoba vidi, za karticu
	BrojDezurstava int
	BrojIzvjesca   int
	BrojA02        int
	BrojA03        int
	// Dani su zapisi dežurstva složeni po danima; samo u dnevniku COP-a.
	Dani []DanZapisa
	// Centri i Centar su birač na popisu dnevnika COP-a: dnevnik se vodi po
	// centru, pa se i bira po centru a ne po području.
	Centri []models.Centar
	Centar string
	// CentriZaOtvaranje su centri u kojima osoba smije otvoriti dnevnik:
	// uprava sektora i rukovoditelj područja sektora, ne svatko tko piše.
	CentriZaOtvaranje []models.Centar
	// UpisujeKraj: obrazac otvaranja nudi kraj dežurstva samo upravi
	// sektora; rukovoditelj područja dnevnik otvara, a ne zaključuje
	UpisujeKraj bool
	// PodrucjaUpisa su područja za koja osoba upisuje u dnevnik COP-a, a
	// UpisCijeliSektor da smije i za cijeli sektor (PodrucjaUpisaCOP)
	PodrucjaUpisa         []models.Area
	UpisCijeliSektor      bool
	StranicaCOP           *StranicaCOP // samo na popisu dnevnika COP-a
	Journal               *models.Journal
	Sheets                []models.JournalSheet
	SviListovi            bool // ?listovi=svi: dnevnik pokazuje sve listove, ne samo najnovije
	Sheet                 *models.JournalSheet
	Entries               []models.JournalEntry
	OpenTasks             []models.JournalEntry
	Gaps                  []int
	DuplicateNumbers      []int
	DuplicateSheetNumbers []int
	Kinds                 []string
	Locations             []models.MaintainedWater
	WorkItems             []models.WorkItem
	Sections              []models.Section
	Stations              []models.Station
	AllowedKinds          []string
	StaffRoles            []string
	MachineTypes          []string
	ConditionWords        []string
	Ratings               []int
	StaffRows             []models.Count
	MachineRows           []models.Count
	Capacity              int
	Used                  int  // izvođačevih upisa na listu
	IsFull                bool // za izvođača: nema mjesta, otvara novi list
	Today                 string
	Sada                  string // sat i minuta sad, za vrijeme novog zapisa
	// Plan dežurstava uz dnevnik COP-a i obračun sati iz njega
	Dezurstva []models.Dezurstvo
	Osobe     []models.User // koga se može staviti u plan; samo za upravu centra
	// UpravaCentra slaže plan dežurstava; CanManage (nadzor) za to nije dovoljan
	UpravaCentra          bool
	CitaCOP               bool   // smije otvoriti dnevnike COP-a i plan dežurstava; izvođač ne smije
	VidiPlan              bool   // smije vidjeti plan dežurstava ovog dnevnika COP-a (VidiPlanDezurstava)
	VidiObracun           bool   // smije vidjeti obračun sati, za karticu u zaglavlju
	KarticaCOP            string // kartica dnevnika COP-a na kojoj se stoji: zapisi, plan ili obracun
	DanaCOP               int    // kalendarski dani dnevnika COP-a, za zaglavlje
	VoditeljCOP           bool
	IzvornikCOP           service.StanjeIzvornika // nalaz provjere izvornika ovjerenog dnevnika COP-a
	MozeSebe              bool                    // smije upisati vlastito dežurstvo
	Podrucje              int                     // filtar dnevnika COP-a po području; 0 = sve
	ImaDanas              bool                    // dnevnik COP-a ima zapise za danas, za skok
	OpisiRada             []models.OpisRada
	Obracun               service.Obracun
	IORS                  service.IORS
	Razredi               []obracun.Razred
	RadnoVrijeme          obracun.RadnoVrijeme
	CanWrite              bool
	CanSupervise          bool
	NalogUObrani          bool // piše nalog u dnevnik A.02 jer na području traje obrana, a nije nadzor
	PrimaNalog            bool // izvođač u obrani upisuje primljeni nalog
	Davatelji             []service.DavateljNaloga
	CanManage             bool
	BriseDnevnik          bool // smije obrisati dnevnik usluge: uprava sektora ili globalni administrator
	IsContractor          bool
	IsEdit                bool
	PrintSheets           []PrintSheet
	From, To              string
	ListoviNisuProcitani  bool
	UpisiNisuProcitani    bool
	NedostajuceObavijesti []service.NeobjavljenAkt
	AktiNisuProcitani     bool
	PredispunZapisa       *service.NeobjavljenAkt
	OznakaObrasca         OznakaObrasca
	SuccessMessage        string
	ErrorMessage          string
	ActiveNav             string
	ViewAsBanner
}

// PrintSheet je list s upisima, za ispis
type PrintSheet struct {
	Sheet   models.JournalSheet
	Entries []models.JournalEntry
}

// ispisUpisa povezuje upis s njegovim listom kako bi predložak ispisa mogao
// provjeriti je li stanje naloga mijenjano poslije potvrde lista.
type ispisUpisa struct {
	models.JournalEntry
	Sheet models.JournalSheet
}

// Upis vraća upis uz njegov list za predložak ispisa.
func (p PrintSheet) Upis(e models.JournalEntry) ispisUpisa {
	return ispisUpisa{JournalEntry: e, Sheet: p.Sheet}
}

func (h *JournalsHandler) base(r *http.Request) (*models.User, *models.UserPermissions) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	p, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	return u, p
}

func (h *JournalsHandler) pageData(r *http.Request) JournalPageData {
	u, perms := h.base(r)
	return JournalPageData{
		CurrentUser: u, Permissions: perms, Kinds: models.JournalKindsUsluga,
		StaffRoles: models.StaffRoles, MachineTypes: models.MachineTypes, ConditionWords: models.ConditionWords,
		Ratings: models.Ratings, Today: time.Now().In(models.Zagreb).Format("2006-01-02"),
		Sada:           time.Now().In(models.Zagreb).Format("15:04"),
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "journals", ViewAsBanner: viewBanner(r), IsContractor: service.IsContractor(u),
	}
}

// areaOf vraća područje po broju, ili prvo u kojem osoba ima ovlasti
func (h *JournalsHandler) areaOf(perms *models.UserPermissions, want int) (*models.Area, []models.Area) {
	areas, _ := h.users.ListAreas("")
	if want == 0 && perms != nil {
		for _, a := range areas {
			if perms.AdminAreas[a.ID] || perms.RadiUPodrucju(a.ID) || perms.RadiUSektoru(a.SectorID) || perms.AdminSectors[a.SectorID] {
				want = a.ID
				break
			}
		}
	}
	for i := range areas {
		if areas[i].ID == want {
			return &areas[i], areas
		}
	}
	if want == 0 && len(areas) > 0 {
		return &areas[0], areas
	}
	return nil, areas
}

// loadJournal čita dnevnik iz putanje i njegovo područje; nil kad ga nema
func (h *JournalsHandler) loadJournal(w http.ResponseWriter, r *http.Request) (*models.Journal, *models.Area, bool) {
	j, err := h.journals.GetJournal(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil, nil, false
	}
	if j == nil {
		http.NotFound(w, r)
		return nil, nil, false
	}
	_, perms := h.base(r)
	// Dnevnik COP-a vezan je na centar i područja nema — sektorski COP pokriva
	// pet područja i nijedno nije "njegovo". Samo dnevnik usluge mora imati
	// područje, jer se po njemu i vodi.
	if j.CentarSektor != "" {
		if h.copZatvoren(r) {
			http.Error(w, porukaIzvodjacuCOP, http.StatusForbidden)
			return nil, nil, false
		}
		area, _ := h.areaOf(perms, 0)
		return j, area, true
	}
	area, _ := h.areaOf(perms, j.AreaID)
	if area == nil {
		http.Error(w, "dnevnik pokazuje na nepoznato područje", http.StatusInternalServerError)
		return nil, nil, false
	}
	if !h.journals.VidiDnevnikUsluge(r.Context(), perms, models.OpsegPodrucja(*area), j) {
		http.Error(w, "Izvođač vidi samo dnevnike usluga svoje firme na svom branjenom području: one na čijoj je naslovnici kao izvođač upisana firma s njegova računa, i one u kojima je već pisao.", http.StatusForbidden)
		return nil, nil, false
	}
	return j, area, true
}

// porukaIzvodjacuCOP: izvođač ne čita dnevnik COP-a ni plan dežurstava
const porukaIzvodjacuCOP = "Dnevnik COP-a i plan dežurstava vode Hrvatske vode; izvođač ih ne otvara."

// copZatvoren javlja da osoba ne smije otvoriti dnevnik COP-a ni plan uz
// njega (JournalService.CitaDnevnikeCOP). Izvješće o vlastitim satima
// otvara i izvođač.
func (h *JournalsHandler) copZatvoren(r *http.Request) bool {
	u, perms := h.base(r)
	if h.journals.CitaDnevnikeCOP(perms) {
		return false
	}
	return u == nil || r.PathValue("user") != u.ID.String()
}

// vidljivaPodrucja ostavlja područja čije dnevnike usluga osoba smije
// čitati; odabrano područje koje ne smije zamjenjuje prvo koje smije, a nil
// je kad takvog nema
func (h *JournalsHandler) vidljivaPodrucja(perms *models.UserPermissions, area *models.Area, areas []models.Area) (*models.Area, []models.Area) {
	var out []models.Area
	for _, a := range areas {
		if h.journals.VidiUslugePodrucja(perms, models.OpsegPodrucja(a)) {
			out = append(out, a)
		}
	}
	if area != nil && h.journals.VidiUslugePodrucja(perms, models.OpsegPodrucja(*area)) {
		return area, out
	}
	if len(out) > 0 {
		return &out[0], out
	}
	return nil, out
}

// vidljiviDnevnici ostavlja dnevnike usluga područja koje osoba smije
// čitati: izvođač samo dnevnike svoje firme
func (h *JournalsHandler) vidljiviDnevnici(ctx context.Context, perms *models.UserPermissions, area models.Area, js []models.Journal) []models.Journal {
	var out []models.Journal
	for i := range js {
		if h.journals.VidiDnevnikUsluge(ctx, perms, models.OpsegPodrucja(area), &js[i]) {
			out = append(out, js[i])
		}
	}
	return out
}

// opseg je doseg dnevnika: po centru za COP, po području za uslugu. Popis
// područja treba samo sektorskom COP-u, da zna koja su mu područja.
func (h *JournalsHandler) opseg(j *models.Journal, area *models.Area) models.Opseg {
	if j == nil {
		if area == nil {
			return models.Opseg{}
		}
		return models.OpsegPodrucja(*area)
	}
	sva, _ := h.users.ListAreas("")
	return models.OpsegDnevnika(*j, area, sva)
}

func (h *JournalsHandler) fillRights(d *JournalPageData) {
	d.Opseg = h.opseg(d.Journal, d.Area)
	if d.Opseg.Prazan() {
		return
	}
	d.CanWrite = h.journals.PiseUDnevnik(d.Permissions, d.Opseg, d.Journal)
	d.CanSupervise = d.CanWrite && h.journals.CanSupervise(d.CurrentUser, d.Permissions, d.Opseg, d.Journal)
	d.CanManage = h.journals.CanManage(d.CurrentUser, d.Permissions, d.Opseg, d.Journal)
	d.BriseDnevnik = h.journals.BriseDnevnik(d.CurrentUser, d.Permissions, d.Opseg, d.Journal)
	d.AllowedKinds = h.journals.AllowedKinds(d.CurrentUser, d.Permissions, d.Opseg, d.Journal)
	// Zaglavlje dnevnika COP-a mijenja uprava centra, ne svatko tko piše ni
	// rukovoditelj područja koji ga je otvorio.
	if d.Journal != nil && d.Journal.CentarSektor != "" {
		d.CanManage = service.UpravljaDnevnikomCOP(d.Permissions, d.Journal.CentarSektor)
	}
}

// ShowJournals prikazuje dnevnike područja
// ShowJournalKinds je razdjelnica: tri vrste dnevnika koje se ne miješaju.
//
// Dežurni zapisnik COP-a i dnevnik usluge održavanja nemaju isti sadržaj ni
// istog voditelja, pa ni ne stoje na istom popisu. Prije je /dnevnici odmah
// otvarao popis jednog područja sa svim vrstama pomiješanim.
func (h *JournalsHandler) ShowJournalKinds(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	h.fillRights(&data)
	data.CitaCOP = h.journals.CitaDnevnikeCOP(data.Permissions)
	if broj, err := h.journals.BrojPoVrstama(r.Context()); err == nil {
		data.BrojCOP = broj[models.JournalKindDefense]
		data.BrojDezurstava = h.brojDezurstavaKojaVidi(r.Context(), data.Permissions)
		if h.izvjesca != nil {
			if svc := h.izvjesca(); svc != nil {
				data.BrojIzvjesca, _ = svc.Broj(r.Context())
			}
		}
		data.BrojA02, data.BrojA03 = h.brojeviUsluga(r.Context(), data.Permissions, broj)
	}
	h.render(w, h.tmplIzbor, "dnevnici_izbor.html", data)
}

// brojeviUsluga su brojevi dnevnika usluga A.02 i A.03 na razdjelnici:
// izvođaču (IzvodjacZaDnevnike) samo dnevnici koje smije čitati, svima
// ostalima svi (sviPoVrsti)
func (h *JournalsHandler) brojeviUsluga(ctx context.Context, perms *models.UserPermissions, sviPoVrsti map[string]int) (a02, a03 int) {
	if perms != nil && !perms.IsGlobalAdmin && h.journals.IzvodjacZaDnevnike(&perms.User) {
		sviPoVrsti = h.vidljiviPoVrsti(ctx, perms)
	}
	return sviPoVrsti[models.JournalKindMaintenanceA02], sviPoVrsti[models.JournalKindMaintenanceA03]
}

// vidljiviPoVrsti broji po vrsti dnevnike usluga koje osoba smije čitati,
// na područjima koja smije vidjeti; područje čiji se dnevnici ne daju
// pročitati ne broji se
func (h *JournalsHandler) vidljiviPoVrsti(ctx context.Context, perms *models.UserPermissions) map[string]int {
	out := map[string]int{}
	sva, _ := h.users.ListAreas("")
	_, vidljiva := h.vidljivaPodrucja(perms, nil, sva)
	for _, a := range vidljiva {
		js, _ := h.journals.ListJournals(ctx, a.ID)
		for _, j := range h.vidljiviDnevnici(ctx, perms, a, js) {
			out[j.Kind]++
		}
	}
	return out
}

// popisCOP prikazuje popis dnevnika COP-a ili planova dežurstava po centru;
// izvođaču je zatvoren (copZatvoren)
func (h *JournalsHandler) popisCOP(w http.ResponseWriter, r *http.Request, data JournalPageData) {
	if h.copZatvoren(r) {
		http.Error(w, porukaIzvodjacuCOP, http.StatusForbidden)
		return
	}
	h.fillRights(&data)
	data.Centri, _ = h.journals.CentriSDnevnicima(r.Context()) // bez popisa centara stranica ostaje bez filtra
	data.Centar = r.URL.Query().Get("centar")
	data.CentriZaOtvaranje = h.centriZaOtvaranje(data.Permissions)
	js, err := h.journals.ListCOPJournals(r.Context(), data.Centar)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if data.Vrsta == models.PopisDezurstava {
		js = h.planoviKojeVidi(data.Permissions, js)
	} else {
		sektori, _ := h.users.ListSectors() // bez sektora stranica je bez čipova
		data.StranicaCOP = slozenaStranicaCOP(sektori, data.Centar, js, data.CentriZaOtvaranje, time.Now())
	}
	data.Journals = js
	h.render(w, h.tmplList, "dnevnici.html", data)
}

// StranicaCOP je stranica sektora dnevnika COP-a (crtež 5g i 5d): čipovi
// sektora, za izabrani sektor otvoreni dnevnici ili preventivna obrana, i
// raniji dnevnici u tablici.
type StranicaCOP struct {
	Cipovi []CipPopisa
	// Sektor je izabrani sektor; prazno je „Svi”.
	Sektor string
	// Aktivni su dnevnici koji drže sektor u aktivnoj obrani.
	Aktivni []RedakCOP
	// Otvara javlja smije li osoba ovdje otvoriti dnevnik: u izabranom
	// sektoru, ili u bilo kojem kad su izabrani svi.
	Otvara bool
	Raniji []RedakCOP
}

// RedakCOP je dnevnik COP-a s kalendarskim brojem dana za popis.
type RedakCOP struct {
	models.Journal
	Dana int
}

func slozenaStranicaCOP(sektori []models.Sector, izabran string, js []models.Journal, otvaranje []models.Centar, danas time.Time) *StranicaCOP {
	st := &StranicaCOP{
		Cipovi: cipoviSektoraPo("/dnevnici/popis", "centar", url.Values{"vrsta": {models.JournalKindDefense}}, sektori, izabran),
		Sektor: izabran,
	}
	for _, c := range otvaranje {
		if izabran == "" || c.Sektor == izabran {
			st.Otvara = true
		}
	}
	for _, j := range js {
		r := RedakCOP{Journal: j, Dana: j.DanaObrane(danas)}
		if j.NosiAktivnuObranu() {
			st.Aktivni = append(st.Aktivni, r)
		} else {
			st.Raniji = append(st.Raniji, r)
		}
	}
	return st
}

// brojDezurstavaKojaVidi je broj dežurstava za karticu plana na
// razdjelnici: samo u planovima koje osoba smije vidjeti (planoviKojeVidi),
// a globalnom administratoru u svima. Bez popisa ili plana broj je manji
// ili nula; kartica samo vodi na popis.
func (h *JournalsHandler) brojDezurstavaKojaVidi(ctx context.Context, perms *models.UserPermissions) int {
	if perms != nil && perms.IsGlobalAdmin {
		n, _ := h.journals.BrojDezurstava(ctx) // bez broja kartica pokazuje nulu
		return n
	}
	js, _ := h.journals.ListCOPJournals(ctx, "") // bez popisa kartica pokazuje nulu
	n := 0
	for _, j := range h.planoviKojeVidi(perms, js) {
		plan, _ := h.journals.Dezurstva(ctx, j.ID) // plan koji se ne da pročitati ne broji se
		n += len(plan)
	}
	return n
}

// planoviKojeVidi ostavlja dnevnike COP-a čiji plan dežurstava osoba smije
// vidjeti (JournalService.VidiPlanDezurstava)
func (h *JournalsHandler) planoviKojeVidi(perms *models.UserPermissions, js []models.Journal) []models.Journal {
	var out []models.Journal
	for i := range js {
		if h.journals.VidiPlanDezurstava(perms, h.opseg(&js[i], nil), &js[i]) {
			out = append(out, js[i])
		}
	}
	return out
}

func (h *JournalsHandler) ShowJournals(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.Vrsta = r.URL.Query().Get("vrsta")

	// Dnevnici COP-a ne idu preko branjenog područja: vezani su na centar i
	// područje im je prazno, pa ih popis po području nikad ne bi našao.
	// Plan dežurstava je isti popis dnevnika COP-a, samo svaka kartica vodi
	// na plan umjesto na zapisnik.
	if data.Vrsta == models.JournalKindDefense || data.Vrsta == models.PopisDezurstava {
		h.popisCOP(w, r, data)
		return
	}

	want, _ := strconv.Atoi(r.URL.Query().Get("area"))
	data.Area, data.Areas = h.areaOf(data.Permissions, want)
	// izvođač vidi samo područja u koja piše, a na njima dnevnike svoje firme
	data.Area, data.Areas = h.vidljivaPodrucja(data.Permissions, data.Area, data.Areas)
	h.fillRights(&data)
	if data.Area != nil {
		js, err := h.journals.ListJournals(r.Context(), data.Area.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Popis je po vrsti: vrste se ne miješaju jer nemaju isti sadržaj.
		if data.Vrsta != "" {
			var samo []models.Journal
			for _, j := range js {
				if j.Kind == data.Vrsta {
					samo = append(samo, j)
				}
			}
			js = samo
		}
		data.Journals = h.vidljiviDnevnici(r.Context(), data.Permissions, *data.Area, js)
	}
	h.render(w, h.tmplList, "dnevnici.html", data)
}

func (h *JournalsHandler) render(w http.ResponseWriter, t *template.Template, name string, data JournalPageData) {
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ShowJournalForm prikazuje naslovnicu za novi dnevnik ili izmjenu
func (h *JournalsHandler) ShowJournalForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if id := r.PathValue("id"); id != "" {
		j, area, ok := h.loadJournal(w, r)
		if !ok {
			return
		}
		if j.CentarSektor != "" {
			h.showCOPJournalForm(w, r, j)
			return
		}
		data.Journal, data.Area, data.IsEdit = j, area, true
	} else {
		want, _ := strconv.Atoi(r.URL.Query().Get("area"))
		data.Area, data.Areas = h.areaOf(data.Permissions, want)
		vrsta := r.URL.Query().Get("kind")
		if vrsta == models.JournalKindDefense {
			http.Redirect(w, r, "/dnevnici/novi-cop", http.StatusSeeOther)
			return
		}
		if !models.IsJournalKind(vrsta) {
			vrsta = models.JournalKindMaintenanceA02
		}
		data.Journal = &models.Journal{Kind: vrsta, Year: time.Now().In(models.Zagreb).Year(),
			Investor: "Hrvatske vode, Ulica grada Vukovara 220, 10000 Zagreb"}
		data.OznakaObrasca = novaOznakaObrasca(r)
		if data.Area != nil {
			data.Journal.AreaID = data.Area.ID
		}
	}
	h.fillRights(&data)
	if !data.CanManage {
		http.Error(w, "Naslovnicu dnevnika usluge mijenja ovlaštenik za praćenje ugovora ili uprava područja ili sektora.", http.StatusForbidden)
		return
	}
	if data.Area != nil {
		data.Sections, _ = h.sections.ListSections("", data.Area.ID, "")
	}
	data.Stations, _ = h.stations.ListStations(r.Context(), "", "", "", false)
	h.render(w, h.tmplForm, "dnevnik_form.html", data)
}

// koordinataDnevnika čita jednu koordinatu naslovnice; nil kad je polje
// prazno ili nije broj (krivi broj se odbije prije spremanja)
func koordinataDnevnika(s string) *float64 {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v, ok := parseBroj(s)
	if !ok {
		return nil
	}
	return &v
}

func journalFromForm(r *http.Request) models.Journal {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	j := models.Journal{
		ID: f("id"), Kind: f("kind"), Title: f("title"), Contract: f("contract"),
		Contractor: f("contractor"), ContractorLead: f("contractor_lead"),
		ContractorLeadAct: f("contractor_lead_act"), Supervisor: f("supervisor"), SupervisorAct: f("supervisor_act"),
		SupervisorDeputy: f("supervisor_deputy"), ChiefSupervisor: f("chief_supervisor"), Investor: f("investor"),
		Gauges: f("gauges"), Notes: f("notes"),
	}
	j.Year, _ = strconv.Atoi(f("year"))
	j.Latitude = koordinataDnevnika(f("latitude"))
	j.Longitude = koordinataDnevnika(f("longitude"))
	if t, err := time.ParseInLocation("2006-01-02", f("started_at"), models.Zagreb); err == nil {
		j.StartedAt = &t
	}
	if t, err := time.ParseInLocation("2006-01-02", f("ended_at"), models.Zagreb); err == nil {
		j.EndedAt = &t
	}
	return j
}

// putanjaNaslovnice je stranica na koju se vraća obrazac naslovnice nakon
// greške: nova naslovnica na obrazac novog, izmijenjena na svoj obrazac
func putanjaNaslovnice(r *http.Request, id string, areaID int) string {
	if r.PathValue("id") != "" {
		return "/dnevnici/" + id + "/edit"
	}
	return "/dnevnici/new?area=" + strconv.Itoa(areaID)
}

// HandleSaveJournal upisuje naslovnicu (novu ili izmijenjenu)
func (h *JournalsHandler) HandleSaveJournal(w http.ResponseWriter, r *http.Request) {
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici", "error", "Neispravan zahtjev")
		return
	}
	j := journalFromForm(r)
	if id := r.PathValue("id"); id != "" {
		j.ID = id
	}
	areaID, _ := strconv.Atoi(r.FormValue("area"))
	if j.ID != "" {
		if cur, _ := h.journals.GetJournal(r.Context(), j.ID); cur != nil {
			if cur.CentarSektor != "" {
				h.HandleSaveCOPJournal(w, r)
				return
			}
			areaID = cur.AreaID
		}
	}
	area, _ := h.areaOf(perms, areaID)
	if area == nil || areaID == 0 {
		redirectWith(w, r, "/dnevnici", "error", "Nepoznato područje")
		return
	}
	p := &provjeraBrojeva{}
	p.broj("Zemljopisna širina", r.FormValue("latitude"))
	p.broj("Zemljopisna dužina", r.FormValue("longitude"))
	if err := p.greska("Naslovnica dnevnika nije spremljena"); err != nil {
		redirectWith(w, r, putanjaNaslovnice(r, j.ID, area.ID), "error", err.Error())
		return
	}
	vec, err := h.journals.SaveJournalJednom(r.Context(), u, perms, *area, &j, oznakaIzObrasca(r))
	if err != nil {
		redirectWith(w, r, natragUzOznaku(r, putanjaNaslovnice(r, j.ID, area.ID), err), "error", err.Error())
		return
	}
	redirectWith(w, r, "/dnevnici/"+j.ID, "success", porukaNaslovnice(vec))
}

func porukaNaslovnice(vec bool) string {
	if vec {
		return "Naslovnica dnevnika je već spremljena."
	}
	return "Naslovnica dnevnika je spremljena."
}

const (
	listoviDnevnikaNisuProcitani = "Listovi dnevnika trenutačno se ne daju pročitati. Pokušaj ponovno."
	upisiDnevnikaNisuProcitani   = "Upisi se trenutačno ne daju pročitati. Pokušaj ponovno."
)

// dodajNeprocitano bilježi grešku u zapisnik i dodaje poruku na vrh stranice,
// bez ponavljanja iste poruke. Javlja je li čitanje propalo.
func (d *JournalPageData) dodajNeprocitano(mjesto, poruka string, err error) bool {
	if err == nil {
		return false
	}
	log.Printf("%s: %v", mjesto, err)
	if !strings.Contains(d.ErrorMessage, poruka) {
		d.ErrorMessage = strings.TrimSpace(d.ErrorMessage + " " + poruka)
	}
	return true
}

func (h *JournalsHandler) ucitajListoveDnevnika(ctx context.Context, d *JournalPageData, id string) {
	var err error
	d.Sheets, err = h.journals.ListSheets(ctx, id)
	d.ListoviNisuProcitani = d.dodajNeprocitano("dnevnik, listovi", listoviDnevnikaNisuProcitani, err)
	d.OpenTasks, err = h.journals.OpenTasks(ctx, id)
	d.UpisiNisuProcitani = d.dodajNeprocitano("dnevnik, otvoreni nalozi", upisiDnevnikaNisuProcitani, err)
	h.ucitajBrojeveDnevnika(ctx, d, id, true)
}

// ucitajBrojeveDnevnika čita rupe i dvostruke redne brojeve upisa (a uz
// sListovima i dvostruke brojeve listova) te grešku čitanja bilježi na vrh
func (h *JournalsHandler) ucitajBrojeveDnevnika(ctx context.Context, d *JournalPageData, id string, sListovima bool) {
	var err error
	if sListovima {
		d.Gaps, err = h.journals.NumberGaps(ctx, id)
	} else {
		d.Gaps, err = h.journals.NumberGapsOdPrvog(ctx, id)
	}
	if d.dodajNeprocitano("dnevnik, rupe brojeva", upisiDnevnikaNisuProcitani, err) {
		d.UpisiNisuProcitani = true
	}
	d.DuplicateNumbers, err = h.journals.DuplicateEntryNumbers(ctx, id)
	if d.dodajNeprocitano("dnevnik, dvostruki brojevi upisa", upisiDnevnikaNisuProcitani, err) {
		d.UpisiNisuProcitani = true
	}
	if !sListovima {
		return
	}
	d.DuplicateSheetNumbers, err = h.journals.DuplicateSheetNumbers(ctx, id)
	if d.dodajNeprocitano("dnevnik, dvostruki brojevi listova", listoviDnevnikaNisuProcitani, err) {
		d.ListoviNisuProcitani = true
	}
}

// ShowJournal prikazuje dnevnik: naslovnicu, listove, otvorene naloge i kontrolu brojeva
func (h *JournalsHandler) ShowJournal(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area = j, area
	h.fillRights(&data)
	ctx := r.Context()
	// Dnevnik COP-a nema listova ni naloga: to je zapisnik dežurstva, a zapisi
	// teku po danima izravno uz dnevnik.
	if j.CentarSektor != "" {
		h.showDnevnikCOP(w, r, data, j, area)
		return
	}
	data.SviListovi = r.URL.Query().Get("listovi") == "svi"
	h.ucitajListoveDnevnika(ctx, &data, j.ID)
	h.render(w, h.tmplJournal, "dnevnik.html", data)
}

// zaglavljeCOP puni ono što traži zajedničko zaglavlje dnevnika COP-a
// (dnevnikZaglavlje) na karticama Zapisi, Plan dežurstava i Obračun sati:
// ista prava koja su stranice i prije čitale, samo na jednom mjestu.
func (h *JournalsHandler) zaglavljeCOP(ctx context.Context, d *JournalPageData, j *models.Journal, area *models.Area, kartica string) {
	d.KarticaCOP = kartica
	// i radnje u zaglavlju gledaju izvornik: PDF se ne nudi kad ga nema
	// ovdje. Kartica Zapisi izvornik već provjerava cijeli, za traku; ostalim
	// karticama dosta je pitati spremište, bez čitanja PDF-a.
	if kartica != "zapisi" {
		n := h.journals.IzvornikCOPNijeOvdje(ctx, j)
		d.IzvornikCOP = service.StanjeIzvornika{Ima: n, NijeOvdje: n}
	}
	d.VidiPlan = h.journals.VidiPlanDezurstava(d.Permissions, d.Opseg, j)
	d.VidiObracun = h.journals.VidiObracun(d.Permissions, j)
	d.UpravaCentra = h.journals.UpravaCentra(d.Permissions, j)
	d.MozeSebe = h.journals.MozeSebeUPlan(d.Permissions, h.opseg(j, area), j)
	d.DanaCOP = j.DanaObrane(time.Now())
}

// showDnevnikCOP prikazuje zapise dnevnika COP-a po danima, po želji samo
// za jedno područje (?podrucje=), sa zaglavljem dnevnika
func (h *JournalsHandler) showDnevnikCOP(w http.ResponseWriter, r *http.Request, data JournalPageData, j *models.Journal, area *models.Area) {
	ctx := r.Context()
	zapisi, err := h.journals.EntriesForJournal(ctx, j.ID)
	if err != nil {
		log.Printf("dnevnik COP-a, upisi: %v", err)
		http.Error(w, upisiDnevnikaNisuProcitani, http.StatusInternalServerError)
		return
	}
	if j.Reconstruction {
		service.PripisiUpisivace(zapisi)
	}
	// Dnevnik se čita i po području: ?podrucje=16 ostavlja zapise tog
	// područja i one za cijeli sektor, jer se sektorski tiču svakoga.
	data.Areas, _ = h.users.ListAreas(j.CentarSektor)
	data.PodrucjaUpisa, data.UpisCijeliSektor = podrucjaUpisa(data.Permissions, data.Opseg, data.Areas)
	h.ucitajNeobjavljeneAkteCOP(ctx, &data, j, zapisi, r.URL.Query().Get("akt"))
	if data.Podrucje, _ = strconv.Atoi(r.URL.Query().Get("podrucje")); data.Podrucje > 0 {
		var samo []models.JournalEntry
		for _, z := range zapisi {
			if !z.ZaPodrucje() || z.PodrucjeID() == data.Podrucje {
				samo = append(samo, z)
			}
		}
		zapisi = samo
	}
	data.IzvornikCOP = h.journals.ProvjeriIzvornikCOP(ctx, j)
	h.ucitajBrojeveDnevnika(ctx, &data, j.ID, false)
	h.zaglavljeCOP(ctx, &data, j, area, "zapisi")
	data.Dani = poDanima(zapisi)
	for _, d := range data.Dani {
		if d.Dan.Format("2006-01-02") == data.Today {
			data.ImaDanas = true
		}
	}
	data.VoditeljCOP = h.journals.VoditeljCOP(data.CurrentUser, j)
	data.OznakaObrasca = novaOznakaObrasca(r)
	h.render(w, h.tmplCOP, "dnevnik_cop.html", data)
}

// HandleOpenSheet otvara novi list za dan i vodi na njega
func (h *JournalsHandler) HandleOpenSheet(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", "Neispravan zahtjev")
		return
	}
	day, err := time.ParseInLocation("2006-01-02", r.FormValue("date"), models.Zagreb)
	if err != nil {
		day = time.Now().In(models.Zagreb).Truncate(24 * time.Hour)
	}
	sh, err := h.journals.NewSheet(r.Context(), u, perms, h.opseg(j, area), j, day, r.FormValue("label"))
	if err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", err.Error())
		return
	}
	http.Redirect(w, r, "/dnevnici/"+j.ID+"/listovi/"+sh.ID, http.StatusSeeOther)
}

func (h *JournalsHandler) loadSheet(w http.ResponseWriter, r *http.Request, j *models.Journal) *models.JournalSheet {
	sh, err := h.journals.GetSheet(r.Context(), r.PathValue("sheet"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil
	}
	if sh == nil || sh.JournalID != j.ID {
		http.NotFound(w, r)
		return nil
	}
	return sh
}

// ShowSheet prikazuje list: uvjete, osoblje i strojeve, upise i obrazac za novi upis
func (h *JournalsHandler) ShowSheet(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	sh := h.loadSheet(w, r, j)
	if sh == nil {
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area, data.Sheet = j, area, sh
	h.fillRights(&data)
	ctx := r.Context()
	var err error
	data.Entries, err = h.journals.EntriesForSheet(ctx, sh.ID)
	data.UpisiNisuProcitani = data.dodajNeprocitano("list dnevnika, upisi", upisiDnevnikaNisuProcitani, err)
	data.StaffRows, data.MachineRows = models.ParseCounts(sh.Staff), models.ParseCounts(sh.Machines)
	data.Capacity = service.SheetCapacity
	data.Used = service.ContractorEntries(data.Entries)
	data.IsFull = data.Used >= service.SheetCapacity && data.IsContractor
	if !listCOPaSamoZaCitanje(&data) {
		h.izboriLista(ctx, &data, j, area)
	}
	h.render(w, h.tmplSheet, "dnevnik_list.html", data)
}

// listCOPaSamoZaCitanje: dnevnik COP-a nema listova, pa list koji već stoji
// uz njega ostaje samo za čitanje, bez obrazaca za uvjete, upis i potvrdu.
// Javlja je li list takav.
func listCOPaSamoZaCitanje(d *JournalPageData) bool {
	if d.Journal == nil || d.Journal.CentarSektor == "" {
		return false
	}
	d.CanWrite, d.CanSupervise, d.AllowedKinds = false, false, nil
	return true
}

// izboriLista puni izbore obrasca za upis na list: dionice ili lokacije
// održavanja područja i stavke rada. U dnevniku A.02 dok na području traje
// obrana nalog pišu i rukovoditelji dionica i uprava, uz dionicu područja.
func (h *JournalsHandler) izboriLista(ctx context.Context, data *JournalPageData, j *models.Journal, area *models.Area) {
	if j.IsDefense() {
		data.Sections, _ = h.sections.ListSections("", area.ID, "")
	} else {
		all, _ := h.maintenance.ListWaters(ctx, area.ID)
		for _, mw := range all {
			if mw.ProgramOf() == j.Program() {
				data.Locations = append(data.Locations, mw)
			}
		}
		if data.CanWrite {
			h.izboriObrane(ctx, data, j)
		}
	}
	data.WorkItems, _ = h.maintenance.ListItems(ctx, area.ID, false)
}

// izboriObrane puni izbore lista dnevnika A.02 u obrani: vrste upisa s
// nalogom, dionice i, za izvođača, davatelje primljenog naloga
func (h *JournalsHandler) izboriObrane(ctx context.Context, data *JournalPageData, j *models.Journal) {
	data.AllowedKinds = h.journals.VrsteUpisa(ctx, data.CurrentUser, data.Permissions, data.Opseg, j)
	data.Sections = h.journals.DioniceZaNalog(ctx, data.CurrentUser, data.Opseg, j)
	saNalogom := slices.Contains(data.AllowedKinds, models.EntryKindTask)
	data.NalogUObrani = saNalogom && !data.CanSupervise && !data.IsContractor
	data.PrimaNalog = saNalogom && data.IsContractor
	if data.PrimaNalog {
		data.Davatelji = h.journals.DavateljiUObrani(data.Opseg.Sektor)
	}
}

// OdgovaraNa javlja je li osoba izabrani davatelj primljenog naloga koji
// čeka njezin odgovor
func (d JournalPageData) OdgovaraNa(e models.JournalEntry) bool {
	return d.CurrentUser != nil && e.CekaOdgovor() && e.DavateljID == d.CurrentUser.ID.String()
}

func sheetPath(j *models.Journal, sh *models.JournalSheet) string {
	return "/dnevnici/" + j.ID + "/listovi/" + sh.ID
}

func floatField(r *http.Request, key string) *float64 {
	v, ok := parseBroj(r.FormValue(key))
	if !ok {
		return nil
	}
	return &v
}

// provjeriPrilike javlja koja su brojčana polja prilika na listu popunjena, a
// nisu broj.
func provjeriPrilike(r *http.Request) error {
	p := &provjeraBrojeva{}
	p.broj("Temperatura", r.FormValue("temperature"))
	p.broj("Vjetar od", r.FormValue("wind_from"))
	p.broj("Vjetar do", r.FormValue("wind_to"))
	p.broj("Tlak", r.FormValue("pressure"))
	p.broj("Oborine", r.FormValue("precipitation"))
	return p.greska("Uvjeti nisu spremljeni")
}

// uvjetiIzObrasca čita uvjete, osoblje i strojeve s obrasca i za svako polje
// bilježi je li ga osoba dirala u odnosu na skriveno polje *_prije.
func uvjetiIzObrasca(r *http.Request, sh *models.JournalSheet) (service.ObrazacUvjeta, error) {
	if err := provjeriPrilike(r); err != nil {
		return service.ObrazacUvjeta{}, err
	}
	ob := service.ObrazacUvjeta{List: models.JournalSheet{ID: sh.ID}}
	ob.List.Label, ob.Prije.Label, ob.Dirano.Label, ob.ImaPrije.Label = tekstObrasca(r, "label", "label_prije")
	ob.List.Conditions, ob.Prije.Conditions, ob.Dirano.Conditions, ob.ImaPrije.Conditions = tekstObrasca(r, "conditions", "conditions_prije")
	prilikeIzObrasca(r, sh, &ob)
	vodostajiIzObrasca(r, sh.WaterLevels, &ob)
	ob.List.Rating, ob.Prije.Rating, ob.Dirano.Rating, ob.ImaPrije.Rating = ocjenaObrasca(r)
	ob.List.RatingNote, ob.Prije.RatingNote, ob.Dirano.RatingNote, ob.ImaPrije.RatingNote = tekstObrasca(r, "rating_note", "rating_note_prije")
	if r.FormValue("weather_edited") == "1" {
		ob.List.WeatherSource = "RUČNO"
	}
	var err error
	ob.List.Staff, ob.Prije.Staff, ob.Dirano.Staff, ob.ImaPrije.Staff, err = stavkeObrasca(r, "staff_name", "staff_n", "staff_prije", "broj osoba")
	if err != nil {
		return service.ObrazacUvjeta{}, err
	}
	ob.List.Machines, ob.Prije.Machines, ob.Dirano.Machines, ob.ImaPrije.Machines, err = stavkeObrasca(r, "machine_name", "machine_n", "machines_prije", "broj komada")
	if err != nil {
		return service.ObrazacUvjeta{}, err
	}
	return ob, nil
}

// HandleSheetConditions sprema uvjete, osoblje i strojeve
func (h *JournalsHandler) HandleSheetConditions(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	sh := h.loadSheet(w, r, j)
	if sh == nil {
		return
	}
	_, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", "Neispravan zahtjev")
		return
	}
	ob, err := uvjetiIzObrasca(r, sh)
	if err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", err.Error())
		return
	}
	_, sukobi, err := h.journals.SpremiUvjeteLista(r.Context(), perms, h.opseg(j, area), j, ob)
	if err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", err.Error())
		return
	}
	redirectWith(w, r, sheetPath(j, sh), "success", porukaSpremanjaUvjeta(sukobi))
}

// vodostajiObrasca je tekst polja Vodostaji s obrasca lista i je li ga
// osoba dirala: razlikuje li se, bez razmaka, od teksta koji je obrazac
// prikazao (vodostaji_prije). Obrazac otvoren prije nadogradnje to polje
// nema, pa se tekst uspoređuje s onim na listu (naListu); razlika znači
// ručno. Zahtjev bez polja Vodostaji ga nije dirao.
func vodostajiObrasca(r *http.Request, naListu string) (string, bool) {
	upisano, ima := r.Form["water_levels"]
	if !ima || len(upisano) == 0 {
		return naListu, false
	}
	prikazano := naListu
	if prije, ima := r.Form["vodostaji_prije"]; ima && len(prije) > 0 {
		prikazano = prije[0]
	}
	tekst := strings.TrimSpace(upisano[0])
	return tekst, !service.IstiTekstObrasca(tekst, prikazano)
}

// najviseURetku je najveći broj osoba ili komada u jednom retku lista. U
// obrani se na komade upisuje i oprema, npr. deset i više tisuća vreća.
const najviseURetku = 999999

// losBroj je redak osoblja ili strojeva s brojem koji nije cijeli, manji je
// od nule ili je veći od najviseURetku (prevelik)
type losBroj struct {
	naziv, broj string
	prevelik    bool
}

func (e losBroj) Error() string { return "neispravan broj uz " + e.naziv + ": " + e.broj }

// porukaBroja je poruka uz neispravan broj u retku osoblja ili strojeva
func porukaBroja(sto string, err error) string {
	var lb losBroj
	if !errors.As(err, &lb) {
		return "Uvjeti nisu spremljeni: " + err.Error()
	}
	if lb.prevelik {
		return fmt.Sprintf("Uvjeti nisu spremljeni: %s uz „%s” može biti najviše %s, a upisano je „%s”. Ispravi broj i spremi ponovno.", sto, lb.naziv, brojHR(najviseURetku), lb.broj)
	}
	return fmt.Sprintf("Uvjeti nisu spremljeni: %s uz „%s” mora biti cijeli broj, 0 ili veći, a upisano je „%s”. Ispravi broj i spremi ponovno.", sto, lb.naziv, lb.broj)
}

// brojRetka je broj osoba ili komada u retku naziva name; prazan broj je
// 0, a broj koji nije cijeli, manji je od nule ili veći od najviseURetku
// je greška (losBroj).
func brojRetka(name, upisano string) (int, error) {
	broj := strings.TrimSpace(upisano)
	if broj == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(broj)
	switch {
	case n > najviseURetku && (err == nil || errors.Is(err, strconv.ErrRange)): // golem broj Atoi javi kao ErrRange
		return 0, losBroj{naziv: name, broj: broj, prevelik: true}
	case err != nil || n < 0:
		return 0, losBroj{naziv: name, broj: broj}
	}
	return n, nil
}

// countRows čita retke "naziv, broj" iz obrasca; prazni nazivi, prazan
// broj i nule se preskaču, isti naziv dvaput se zbraja. Broj koji nije
// cijeli, manji je od nule ili veći od najviseURetku je greška (losBroj), a
// ne prazan redak:
// inače bi se redak tiho izbrisao.
func countRows(r *http.Request, nameKey, nKey string) ([]models.Count, error) {
	names, ns := r.Form[nameKey], r.Form[nKey]
	var out []models.Count
	idx := map[string]int{}
	for i, name := range names {
		name = strings.Join(strings.Fields(name), " ")
		if name == "" || i >= len(ns) {
			continue
		}
		n, err := brojRetka(name, ns[i])
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		key := strings.ToUpper(name)
		if j, ok := idx[key]; ok {
			if out[j].N += n; out[j].N > najviseURetku {
				return nil, losBroj{naziv: out[j].Name, broj: strconv.Itoa(out[j].N), prevelik: true}
			}
			continue
		}
		idx[key] = len(out)
		out = append(out, models.Count{Name: name, N: n})
	}
	return out, nil
}

// HandleSheetWeather ponovno povlači vremenske prilike i vodostaje. Gumb je
// u obrascu uvjeta: vodostaje koje je osoba upisala ili ispraznila najprije
// zasebno spremi kao ručne, pa tek onda povlači. To su dva koraka, da
// upisan broj ostane i kad Open-Meteo ne radi.
func (h *JournalsHandler) HandleSheetWeather(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	sh := h.loadSheet(w, r, j)
	if sh == nil {
		return
	}
	_, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", "Neispravan zahtjev")
		return
	}
	upisano, dirani := vodostajiObrasca(r, sh.WaterLevels)
	if dirani {
		if err := h.journals.UpisiVodostaje(r.Context(), perms, h.opseg(j, area), j, sh, upisano); err != nil {
			redirectWith(w, r, sheetPath(j, sh), "error", err.Error())
			return
		}
	}
	vodostaji, err := h.journals.RefreshWeather(r.Context(), perms, h.opseg(j, area), j, sh)
	if err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", porukaNeuspjelogPovlacenja(err, dirani, upisano))
		return
	}
	redirectWith(w, r, sheetPath(j, sh), "success", porukaOsvjezenja(vodostaji, strings.TrimSpace(sh.WaterLevels) == ""))
}

// porukaNeuspjelogPovlacenja kaže da povlačenje nije uspjelo i što je s
// vodostajima koje je osoba prije toga upisala ili ispraznila
func porukaNeuspjelogPovlacenja(err error, dirani bool, upisano string) string {
	switch {
	case dirani && upisano == "":
		return "Polje Vodostaji sad je prazno. Vremenske prilike i nova očitanja nisu povučeni: " + err.Error()
	case dirani:
		return "Vodostaji su spremljeni, ali vremenske prilike nisu povučene: " + err.Error()
	}
	return "Vremenske prilike i nova očitanja nisu povučeni: " + err.Error()
}

// porukaOsvjezenja kaže što je povlačenje prilika promijenilo: vodostaji su
// osvježeni samo kad je za letve s naslovnice nađeno očitanje. Šifre s
// naslovnice kojih nema u registru navodi uvijek, i kad su druge letve
// osvježene. Kad je polje Vodostaji nakon povlačenja prazno, to i kaže.
func porukaOsvjezenja(v service.Vodostaji, prazno bool) string {
	if prazno && v.Stanje != service.VodostajiOsvjezeni && v.Stanje != service.VodostajiRucni {
		return prazanNakonOsvjezenja(v.Stanje) + bezRegistraRijecima(v.BezRegistra)
	}
	var p string
	switch v.Stanje {
	case service.VodostajiOsvjezeni:
		p = "Vremenske prilike i vodostaji su osvježeni."
	case service.VodostajiNeCitaju:
		p = "Vremenske prilike su osvježene. Vodostaji se sad ne daju pročitati, pa nisu mijenjani. Pokušaj ponovno malo kasnije."
	case service.VodostajiBezLetve:
		p = "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer na naslovnici nema letve."
	case service.VodostajiBezRegistra:
		p = "Vremenske prilike su osvježene. Vodostaji nisu mijenjani."
	case service.VodostajiRucni:
		p = "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer su možda upisani rukom. Za nova očitanja isprazni polje Vodostaji i opet pritisni „Povuci vrijeme i vodostaje”."
	default:
		p = "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer za letve s naslovnice nema očitanja."
	}
	return p + bezRegistraRijecima(v.BezRegistra)
}

// prazanNakonOsvjezenja je poruka kad je polje Vodostaji nakon povlačenja
// prazno: „nisu mijenjani” bi tada zvučalo kao da je broj ostao
func prazanNakonOsvjezenja(s service.VodostajiNaListu) string {
	switch s {
	case service.VodostajiNeCitaju:
		return "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer se vodostaji sad ne daju pročitati. Pokušaj ponovno malo kasnije."
	case service.VodostajiBezLetve:
		return "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer na naslovnici nema letve."
	case service.VodostajiBezRegistra:
		return "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno."
	}
	return "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer za letve s naslovnice nema očitanja."
}

// bezRegistraRijecima je rečenica o šiframa s naslovnice kojih nema u
// registru, s razmakom ispred; prazno kad ih nema.
func bezRegistraRijecima(sifre []string) string {
	switch len(sifre) {
	case 0:
		return ""
	case 1:
		return " Letve sa šifrom " + sifre[0] + " nema u registru. Provjeri naslovnicu."
	}
	zadnja := len(sifre) - 1
	return " Letava sa šiframa " + strings.Join(sifre[:zadnja], ", ") + " i " + sifre[zadnja] + " nema u registru. Provjeri naslovnicu."
}

// HandleConfirmSheet potvrđuje list za stranu koja potvrđuje
func (h *JournalsHandler) HandleConfirmSheet(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	sh := h.loadSheet(w, r, j)
	if sh == nil {
		return
	}
	u, perms := h.base(r)
	if err := h.journals.ConfirmSheet(r.Context(), u, perms, h.opseg(j, area), j, sh.ID); err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", err.Error())
		return
	}
	redirectWith(w, r, sheetPath(j, sh), "success", "List je potvrđen.")
}

// HandleAddEntry upisuje na list
func (h *JournalsHandler) HandleAddEntry(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	sh := h.loadSheet(w, r, j)
	if sh == nil {
		return
	}
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", "Neispravan zahtjev")
		return
	}
	e := models.JournalEntry{
		Kind: r.FormValue("kind"), MaintainedWaterID: r.FormValue("location"), SectionCode: strings.TrimSpace(r.FormValue("section_code")),
		Place: strings.TrimSpace(r.FormValue("place")), WorkItemID: r.FormValue("work_item"), Text: r.FormValue("text"),
		ParentID: r.FormValue("parent_id"), Hours: floatField(r, "hours"),
	}
	if t, err := time.ParseInLocation("2006-01-02", r.FormValue("due_date"), models.Zagreb); err == nil {
		e.DueDate = &t
	}
	// primljeni nalog: tko ga je dao i kada
	e.DavateljID, e.Davatelj = r.FormValue("davatelj_id"), r.FormValue("davatelj")
	if t, err := vrijemeIzPolja(r.FormValue("kada")); err == nil {
		e.HappenedAt = &t
	}
	target, err := h.journals.AddEntry(r.Context(), u, perms, h.opseg(j, area), j, sh, &e)
	if err != nil {
		redirectWith(w, r, sheetPath(j, sh), "error", err.Error())
		return
	}
	redirectWith(w, r, sheetPath(j, target)+"#upisi", "success", fmt.Sprintf("Upis br. %d je dodan.", e.Number))
}

// HandleVoidEntry stornira upis
func (h *JournalsHandler) HandleVoidEntry(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", "Neispravan zahtjev")
		return
	}
	back := "/dnevnici/" + j.ID
	if e, _ := h.journals.GetJournal(r.Context(), j.ID); e != nil && r.FormValue("sheet") != "" {
		back += "/listovi/" + r.FormValue("sheet")
	}
	if err := h.journals.VoidEntry(r.Context(), u, perms, h.opseg(j, area), j, r.PathValue("entry"), r.FormValue("reason")); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	if j.CentarSektor != "" {
		redirectWith(w, r, back+"#novi-zapis", "success", "Zapis je poništen; ostaje u dnevniku s razlogom.")
		return
	}
	redirectWith(w, r, back+"#upisi", "success", "Upis je poništen; ostaje na listu s razlogom.")
}

// HandleTaskStatus mijenja stanje naloga
func (h *JournalsHandler) HandleTaskStatus(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", "Neispravan zahtjev")
		return
	}
	back := "/dnevnici/" + j.ID
	if r.FormValue("sheet") != "" {
		back += "/listovi/" + r.FormValue("sheet")
	}
	if err := h.journals.SetTaskStatus(r.Context(), u, perms, h.opseg(j, area), j, r.PathValue("entry"), r.FormValue("status")); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back+"#upisi", "success", "Stanje naloga je promijenjeno.")
}

// HandleOdgovorNaNalog upisuje odgovor davatelja na primljeni nalog
func (h *JournalsHandler) HandleOdgovorNaNalog(w http.ResponseWriter, r *http.Request) {
	j, _, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, _ := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", "Neispravan zahtjev")
		return
	}
	back := "/dnevnici/" + j.ID
	if r.FormValue("sheet") != "" {
		back += "/listovi/" + r.FormValue("sheet")
	}
	if err := h.journals.OdgovoriNaNalog(r.Context(), u, j, r.PathValue("entry"), r.FormValue("odgovor"), r.FormValue("napomena")); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back+"#upisi", "success", "Odgovor na nalog je upisan.")
}

// listoviZaIspis čita listove i njihove upise u zadanom razdoblju; kad čitanje
// ne uspije, javlja što se nije dalo pročitati kako ispis ne bi izašao nepotpun
func (h *JournalsHandler) listoviZaIspis(ctx context.Context, journalID, from, to string) ([]PrintSheet, string, error) {
	sheets, err := h.journals.ListSheets(ctx, journalID)
	if err != nil {
		return nil, listoviDnevnikaNisuProcitani, err
	}
	var out []PrintSheet
	for i := len(sheets) - 1; i >= 0; i-- { // od najstarijeg
		sh := sheets[i]
		if !listURazdoblju(sh.DateKey(), from, to) {
			continue
		}
		entries, err := h.journals.EntriesForSheet(ctx, sh.ID)
		if err != nil {
			return nil, upisiDnevnikaNisuProcitani, err
		}
		out = append(out, PrintSheet{Sheet: sh, Entries: entries})
	}
	return out, "", nil
}

func listURazdoblju(key, from, to string) bool {
	return (from == "" || key >= from) && (to == "" || key <= to)
}

// ShowPrint prikazuje listove za ispis u obliku obrasca, u zadanom razdoblju
func (h *JournalsHandler) ShowPrint(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area = j, area
	data.From, data.To = r.URL.Query().Get("od"), r.URL.Query().Get("do")
	sheets, poruka, err := h.listoviZaIspis(r.Context(), j.ID, data.From, data.To)
	if err != nil {
		log.Printf("ispis dnevnika: %v", err)
		http.Error(w, poruka, http.StatusInternalServerError)
		return
	}
	data.PrintSheets = sheets
	h.render(w, h.tmplPrint, "dnevnik_ispis.html", data)
}

// DanZapisa su zapisi jednog dana dežurstva.
type DanZapisa struct {
	Dan    time.Time
	Zapisi []models.JournalEntry
}

// poDanima slaže zapisnik po danima, redom kojim je i pisan.
//
// Dnevnik COP-a nema listova: dežurstvo teče danima i zapis se veže izravno na
// dnevnik. Dan je jedina podjela koju zapisnik ima, i ona dolazi iz samog
// zapisa, ne iz nekog omota oko njega.
func poDanima(zapisi []models.JournalEntry) []DanZapisa {
	var out []DanZapisa
	for _, z := range zapisi {
		dan := z.Date
		if n := len(out); n > 0 && out[n-1].Dan.Equal(dan) {
			out[n-1].Zapisi = append(out[n-1].Zapisi, z)
			continue
		}
		out = append(out, DanZapisa{Dan: dan, Zapisi: []models.JournalEntry{z}})
	}
	return out
}

// centriZaOtvaranje su centri u kojima osoba smije otvoriti dnevnik COP-a.
func (h *JournalsHandler) centriZaOtvaranje(perms *models.UserPermissions) []models.Centar {
	sektori, _ := h.users.ListSectors()
	return h.journals.CentriZaOtvaranje(perms, sektori)
}

// ShowCOPJournalForm prikazuje obrazac za novi dnevnik COP-a: centar i
// početak dežurstva. Izvođača i nadzora nema — to je zapisnik centra.
func (h *JournalsHandler) ShowCOPJournalForm(w http.ResponseWriter, r *http.Request) {
	h.showCOPJournalForm(w, r, nil)
}

func (h *JournalsHandler) showCOPJournalForm(w http.ResponseWriter, r *http.Request, j *models.Journal) {
	data := h.pageData(r)
	data.CentriZaOtvaranje = h.centriZaOtvaranje(data.Permissions)
	if j != nil {
		if !service.UpravljaDnevnikomCOP(data.Permissions, j.CentarSektor) {
			http.Error(w, "Zaglavlje dnevnika COP-a mijenja voditelj ili zamjenik centra", http.StatusForbidden)
			return
		}
		data.Journal, data.IsEdit = j, true
	} else {
		if len(data.CentriZaOtvaranje) == 0 {
			http.Error(w, "Dnevnik COP-a otvara voditelj ili zamjenik centra", http.StatusForbidden)
			return
		}
		danas := time.Now().In(models.Zagreb)
		pocetak := time.Date(danas.Year(), danas.Month(), danas.Day(), 0, 0, 0, 0, models.Zagreb)
		data.Journal = &models.Journal{Kind: models.JournalKindDefense, Year: danas.Year(), StartedAt: &pocetak,
			CentarSektor: r.URL.Query().Get("centar")}
		data.UpisujeKraj = slices.ContainsFunc(data.CentriZaOtvaranje, func(c models.Centar) bool {
			return service.UpravljaDnevnikomCOP(data.Permissions, c.Sektor)
		})
		if data.Journal.CentarSektor == "" && len(data.CentriZaOtvaranje) == 1 {
			data.Journal.CentarSektor = data.CentriZaOtvaranje[0].Sektor
		}
	}
	h.render(w, h.tmplCOPForm, "dnevnik_cop_form.html", data)
}

// HandleSaveCOPJournal otvara dnevnik COP-a ili mu sprema zaglavlje.
func (h *JournalsHandler) HandleSaveCOPJournal(w http.ResponseWriter, r *http.Request) {
	u, perms := h.base(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/dnevnici/popis?vrsta=OBRANA", "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	j := models.Journal{ID: r.PathValue("id"), CentarSektor: f("centar"), Title: f("title"), Notes: f("notes")}
	if t, err := time.ParseInLocation("2006-01-02", f("started_at"), models.Zagreb); err == nil {
		j.StartedAt = &t
	}
	if t, err := time.ParseInLocation("2006-01-02", f("ended_at"), models.Zagreb); err == nil {
		j.EndedAt = &t
	}
	back := "/dnevnici/novi-cop"
	if j.ID != "" {
		back = "/dnevnici/" + j.ID + "/edit"
	}
	if err := h.journals.SpremiCOPDnevnik(r.Context(), u, perms, &j); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	poruka := "Dnevnik COP-a je otvoren."
	if r.PathValue("id") != "" {
		poruka = "Zaglavlje dnevnika je spremljeno."
	}
	redirectWith(w, r, "/dnevnici/"+j.ID, "success", poruka)
}

// HandleAddCOPEntry upisuje zapis u zapisnik dežurstva. Dan i vrijeme dolaze
// odvojeno: dan je obvezan, vrijeme se upisuje kad se zna kad se dogodilo.
func (h *JournalsHandler) HandleAddCOPEntry(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID + "#novi-zapis"
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, back, "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	e := models.JournalEntry{Kind: f("kind"), ReportedBy: f("reported_by"), Text: r.FormValue("text")}
	if n, err := strconv.Atoi(f("podrucje")); err == nil && n > 0 {
		e.Podrucje = &n
	}
	dan, err := danZapisaCOP(f("date"), time.Now())
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	e.Date = dan
	if kad, err := time.ParseInLocation("2006-01-02 15:04", f("date")+" "+f("time"), models.Zagreb); err == nil {
		e.HappenedAt = &kad
	}
	vec, err := h.journals.DodajZapisCOPJednom(r.Context(), u, perms, h.opseg(j, area), j, &e, oznakaIzObrasca(r))
	if err != nil {
		redirectWith(w, r, natragUzOznaku(r, back, err), "error", err.Error())
		return
	}
	// Natrag na sam zapis: on je iznad trake za unos i nakratko zasvijetli.
	redirectWith(w, r, "/dnevnici/"+j.ID+"#zapis-"+strconv.Itoa(e.Number), "success", porukaZapisaCOP(e.Number, vec))
}

func porukaZapisaCOP(broj int, vec bool) string {
	if vec {
		return fmt.Sprintf("Zapis br. %d je već upisan.", broj)
	}
	return fmt.Sprintf("Zapis br. %d je upisan.", broj)
}

// danZapisaCOP čita dan zapisa dnevnika COP-a u našem vremenu (models.Zagreb)
// i odbija dan poslije današnjega. Danas i raniji dani (uključivo obrazac
// otvoren prije ponoći i poslan poslije ponoći) prolaze.
func danZapisaCOP(sirovo string, sada time.Time) (time.Time, error) {
	dan, err := time.ParseInLocation("2006-01-02", sirovo, models.Zagreb)
	if err != nil {
		return time.Time{}, errors.New("Upiši dan zapisa")
	}
	if dan.After(ponocDana(sada)) {
		return time.Time{}, errors.New("Zapis dnevnika COP-a ne može biti za budući dan.")
	}
	return dan, nil
}

// HandleIspraviPrijepis ispravlja krivo pročitan zapis prijepisa na mjestu;
// vraća na taj zapis, ne na kraj dnevnika
func (h *JournalsHandler) HandleIspraviPrijepis(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, back, "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	ispravak := models.JournalEntry{Kind: f("kind"), ReportedBy: f("reported_by"), Text: r.FormValue("text")}
	if n, err := strconv.Atoi(f("podrucje")); err == nil && n > 0 {
		ispravak.Podrucje = &n
	}
	// Dan ostaje dan zapisa; mijenja se samo sat u tom danu.
	e, _ := h.journals.GetEntry(r.Context(), r.PathValue("entry")) // bez upisa nema sidra ni sata; grešku javlja IspraviPrijepis
	if e != nil && e.JournalID == j.ID {
		back += "#zapis-" + strconv.Itoa(e.Number)
		if kad, err := time.ParseInLocation("2006-01-02 15:04", e.Date.In(models.Zagreb).Format("2006-01-02")+" "+f("time"), models.Zagreb); err == nil {
			ispravak.HappenedAt = &kad
		}
	}
	if err := h.journals.IspraviPrijepis(r.Context(), u, perms, h.opseg(j, area), j, r.PathValue("entry"), ispravak); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back, "success", "Zapis je ispravljen; prijašnje čitanje ostaje u povijesti izmjena.")
}

// HandleObrisiDnevnik arhivira dnevnik sa svime što nosi i vraća na popis
// njegove vrste
func (h *JournalsHandler) HandleObrisiDnevnik(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	n, err := h.journals.ObrisiDnevnik(r.Context(), u, perms, h.opseg(j, area), j)
	if err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", err.Error())
		return
	}
	popis := "/dnevnici/popis?vrsta=" + j.Kind
	if j.AreaID > 0 {
		popis += "&area=" + strconv.Itoa(j.AreaID)
	}
	redirectWith(w, r, popis, "success", fmt.Sprintf("Dnevnik „%s“ je obrisan, s %d %s; u povijesti izmjena ostaje arhiviran.", j.DisplayTitle(), n, models.UzBrojHR(n, "zapisom", "zapisa", "zapisa")))
}

// NajviseListova je koliko najnovijih listova dnevnik usluge pokazuje dok se
// ne otvori „Više” (Odluke (7. 11. 2026.)): isto na svakom zaslonu, jer
// poslužitelj ne zna veličinu zaslona.
const NajviseListova = 4

// ListoviZaPrikaz su listovi u tablici: najnoviji, ili svi uz ?listovi=svi.
// ListSheets ih daje od najnovijeg.
func (d JournalPageData) ListoviZaPrikaz() []models.JournalSheet {
	if d.SviListovi || len(d.Sheets) <= NajviseListova {
		return d.Sheets
	}
	return d.Sheets[:NajviseListova]
}

// ListovaJos je koliko listova „Više: još N” otvara
func (d JournalPageData) ListovaJos() int {
	return len(d.Sheets) - len(d.ListoviZaPrikaz())
}

// podrucjaUpisa su područja sektora za koja osoba upisuje u dnevnik COP-a i
// smije li upisati za cijeli sektor (service.PodrucjaUpisaCOP)
func podrucjaUpisa(perms *models.UserPermissions, o models.Opseg, sva []models.Area) ([]models.Area, bool) {
	svoja, sve := service.PodrucjaUpisaCOP(perms, o)
	if sve {
		return sva, true
	}
	var out []models.Area
	for _, a := range sva {
		if slices.Contains(svoja, a.ID) {
			out = append(out, a)
		}
	}
	return out, false
}

// SmijeUpisatiPodrucje javlja smije li osoba u dnevnik COP-a upisati zapis
// za zadano branjeno područje.
func (d JournalPageData) SmijeUpisatiPodrucje(areaID int) bool {
	if !d.CanWrite || len(d.AllowedKinds) == 0 || d.Journal == nil || d.Journal.Ovjeren() {
		return false
	}
	if d.UpisCijeliSektor {
		return true
	}
	return slices.ContainsFunc(d.PodrucjaUpisa, func(a models.Area) bool { return a.ID == areaID })
}

func (h *JournalsHandler) ucitajNeobjavljeneAkteCOP(ctx context.Context, data *JournalPageData, j *models.Journal, zapisi []models.JournalEntry, aktID string) {
	if h.akti == nil {
		return
	}
	aktiSvc := h.akti()
	if aktiSvc == nil {
		return
	}
	citaj := func(c context.Context, sektor string) ([]models.Akt, error) {
		return aktiSvc.List(c, nil, repository.FiltarAkata{Sektor: sektor, Status: models.AktOvjeren})
	}
	nedostaju, err := h.journals.NeobjavljeniAktiCOP(ctx, j, zapisi, citaj, time.Now())
	if err != nil {
		log.Printf("dnevnik COP-a, obavijesti akata: %v", err)
		data.AktiNisuProcitani = true
		return
	}
	data.NedostajuceObavijesti = nedostaju
	data.PredispunZapisa = odabraniNeobjavljenAkt(data, aktID)
}

func odabraniNeobjavljenAkt(data *JournalPageData, aktID string) *service.NeobjavljenAkt {
	if aktID == "" {
		return nil
	}
	for i := range data.NedostajuceObavijesti {
		a := &data.NedostajuceObavijesti[i]
		if a.AktID == aktID && data.SmijeUpisatiPodrucje(a.AreaID) {
			return a
		}
	}
	return nil
}
