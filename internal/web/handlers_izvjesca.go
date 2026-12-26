package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

const (
	izvjescaDionicaNisuProcitana = "Izvješća dionica trenutačno se ne daju pročitati. Pokušaj ponovno."
	sektorskaNisuProcitana       = "Izvješća sektora trenutačno se ne daju pročitati. Pokušaj ponovno."
)

// IzvjescaHandler: dnevna izvješća rukovoditelja dionica — popis, obrazac,
// pregled kao dokument, predaja. Obrazac je standardni iz Privitka 4, a
// popunjava se iz onoga što program zna.
type IzvjescaHandler struct {
	sektori                  func() ([]models.Sector, error)     // za čipove sektora na popisu; nil dok se ne postavi
	zaglavlje                func(sektor string) ZaglavljeIzvoza // za izvoz; nil dok se ne postavi
	tmplSektObr, tmplSektDok *template.Template                  // sektorsko izvješće: obrazac i dokument

	svc       func() *service.IzvjescaService
	tmplPopis *template.Template
	tmplObr   *template.Template
	tmplDok   *template.Template
}

func NewIzvjescaHandler(svc func() *service.IzvjescaService, popis, obrazac, dokument *template.Template) *IzvjescaHandler {
	return &IzvjescaHandler{svc: svc, tmplPopis: popis, tmplObr: obrazac, tmplDok: dokument}
}

type IzvjescaPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Izvjesca    []models.DnevnoIzvjesce
	Izvjesce    *models.DnevnoIzvjesce
	Dionica     *models.Section
	Dionice     []models.Section // za koje osoba smije pisati
	Stadiji     []models.DefensePhase
	Tendencije  []struct{ Kod, Naziv string }
	IsEdit      bool
	SmijePisati bool
	// SmijeMijenjati: obrazac izvješća otvara tko ga smije mijenjati; ono
	// koje je bilo predano onaj tko ga je izradio, a drugi rukovoditelj ili
	// zamjenik tek kad autor više ne vodi dionicu
	SmijeMijenjati bool
	// SmijeBrisati: izvješće koje je bilo predano briše samo uprava
	SmijeBrisati bool
	Danas        string
	Dan          string // filtar popisa
	Sifra        string // filtar popisa: dionica

	// sektorska izvješća na popisu, za one koji ih slažu ili vide
	Sektorska []models.SektorskoIzvjesce
	Sektori   []string // za koje osoba slaže sektorsko izvješće

	// Popis po crtežu: kartice Dan i Svi, čipovi sektora i vrste, jedan
	// popis izvješća dionica i sektora, i izvješće sektora za dan.
	Prikaz                 string // "svi" ili "dan"
	Sektor                 string // izabrani sektor (?sektor=)
	Vrsta                  string // "", "dionice" ili "sektor"
	Redovi                 []RedakIzvjesca
	CipoviSektora          []CipPopisa
	CipoviVrste            []CipPopisa
	KarteSektora           []KartaSektora
	DanKarte               time.Time // dan za koji stoji izvješće sektora
	KarticaDan             string
	KarticaSvi             string
	DanPrije               string // poveznice strelica u prikazu Dan
	DanPoslije             string
	IzvjescaNisuProcitana  bool
	SektorskaNisuProcitana bool
	PorukaNeprocitanog     string

	SuccessMessage string
	ErrorMessage   string
	Zatekao        string
	Zatecen        *models.DnevnoIzvjesce
	// Razlike su polja u kojima se spremljeno izvješće i upisano razlikuju
	Razlike      []RazlikaPolja
	VratiUpisano bool
	Upisano      map[string]string
	Neispravno   map[string]bool
	ActiveNav    string
	ViewAsBanner
}

func (h *IzvjescaHandler) pageData(r *http.Request) IzvjescaPageData {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return IzvjescaPageData{
		CurrentUser: u, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "journals", ViewAsBanner: viewBanner(r),
		Stadiji: models.StadijiObrane, Tendencije: models.Tendencije,
		Danas: time.Now().In(models.Zagreb).Format("2006-01-02"),
	}
}

func (h *IzvjescaHandler) render(w http.ResponseWriter, t *template.Template, name string, data IzvjescaPageData) {
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// SetSektori daje popis sektora za čipove na popisu izvješća.
func (h *IzvjescaHandler) SetSektori(f func() ([]models.Sector, error)) { h.sektori = f }

// ShowPopis prikazuje izvješća koja osoba smije vidjeti. Kartica Svi je jedan
// popis izvješća dionica i sektora, po danu, dionici, sektoru i vrsti; kartica
// Dan (?prikaz=dan) je jedan dan: izvješće sektora i izvješća dionica.
func (h *IzvjescaHandler) ShowPopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	svc := h.svc()
	if svc == nil {
		http.Error(w, "izvješća nisu dostupna", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	if dionice, err := svc.DioniceZaPisanje(data.Permissions); err == nil {
		data.Dionice = dionice
	} else {
		log.Printf("dnevna izvješća, dionice za pisanje: %v", err)
	} // bez popisa nema gumba „Novo izvješće”, popis i dalje stoji
	dan := izborPopisaIzvjesca(&data, q)
	data.Sektori = svc.SektoriZaSastavljanje(data.Permissions)
	h.ucitajPopisIzvjesca(r.Context(), svc, &data, dan)
	h.slozPopis(&data, q)
	h.render(w, h.tmplPopis, "izvjesca.html", data)
}

func (h *IzvjescaHandler) ucitajPopisIzvjesca(ctx context.Context, svc *service.IzvjescaService, data *IzvjescaPageData, dan *time.Time) {
	sva, err := svc.List(ctx, "", data.Sifra, data.Sektor, dan)
	data.IzvjescaNisuProcitana = zabiljeziNeprocitano(&data.ErrorMessage, "dnevna izvješća, dionice", izvjescaDionicaNisuProcitana, err)
	if err == nil {
		data.Izvjesca = vidljivaIzvjesca(svc, data.Permissions, sva)
	}
	sektorska, err := svc.ListSektorska(ctx, data.Sektor)
	data.SektorskaNisuProcitana = zabiljeziNeprocitano(&data.ErrorMessage, "dnevna izvješća, sektor", sektorskaNisuProcitana, err)
	if err == nil {
		data.Sektorska = vidljivaSektorska(svc, data.Permissions, sektorska)
	}
}

func vidljivaSektorska(svc *service.IzvjescaService, perms *models.UserPermissions, sva []models.SektorskoIzvjesce) []models.SektorskoIzvjesce {
	var out []models.SektorskoIzvjesce
	for _, si := range sva {
		if svc.SmijeVidjetiSektor(perms, si.Sektor) {
			out = append(out, si)
		}
	}
	return out
}

// izborPopisaIzvjesca čita iz adrese dionicu, sektor, prikaz, vrstu i dan; prikaz
// Dan bez dana je danas. Vraća dan za upit, nil za sve dane.
func izborPopisaIzvjesca(data *IzvjescaPageData, q url.Values) *time.Time {
	data.Sifra = strings.TrimSpace(q.Get("dionica"))
	data.Sektor = strings.TrimSpace(q.Get("sektor"))
	data.Prikaz = "svi"
	if q.Get("prikaz") == "dan" {
		data.Prikaz = "dan"
	}
	if v := q.Get("vrsta"); v == vrstaIzvjescaDionice || v == vrstaIzvjescaSektor {
		data.Vrsta = v
	}
	dan := q.Get("dan")
	if dan == "" && data.Prikaz == "dan" {
		dan = data.Danas
	}
	t, err := time.ParseInLocation("2006-01-02", dan, models.Zagreb)
	if err != nil {
		return nil
	}
	data.Dan = t.Format("2006-01-02")
	return &t
}

// vidljivaIzvjesca ostavlja izvješća u dosegu osobe: pravo se provjerava po
// dionici
func vidljivaIzvjesca(svc *service.IzvjescaService, perms *models.UserPermissions, sva []models.DnevnoIzvjesce) []models.DnevnoIzvjesce {
	var out []models.DnevnoIzvjesce
	for _, iz := range sva {
		sec := &models.Section{Code: iz.SectionCode, SectorID: iz.Sektor}
		if d, err := svc.Dionica(iz.SectionCode); err == nil && d != nil {
			sec = d
		}
		if svc.SmijeVidjeti(perms, sec) {
			out = append(out, iz)
		}
	}
	return out
}

// slozPopis slaže čipove, kartice, izvješće sektora za dan i zajednički
// popis iz izvješća koja je ShowPopis već filtrirao po pravima.
func (h *IzvjescaHandler) slozPopis(data *IzvjescaPageData, q url.Values) {
	danKarte := data.Dan
	if danKarte == "" {
		danKarte = data.Danas
	}
	data.DanKarte, _ = time.ParseInLocation("2006-01-02", danKarte, models.Zagreb) // oba su datumi iz obrasca ili sata
	data.KarteSektora = karteSektoraPopisa(danKarte, data)

	sektorska := sektorskaZaPopis(data)
	dionice := data.Izvjesca
	data.CipoviVrste = cipoviVrstePopisa(q, data, len(dionice), len(sektorska))
	switch data.Vrsta {
	case vrstaIzvjescaDionice:
		sektorska = nil
	case vrstaIzvjescaSektor:
		dionice = nil
	}
	data.Redovi = slozenRedoslijed(dionice, sektorska)
	data.PorukaNeprocitanog = porukaNeprocitanogPopisa(data)

	var sektori []models.Sector
	if h.sektori != nil {
		sektori, _ = h.sektori() // bez popisa sektora stoji samo čip Svi
	}
	data.CipoviSektora = cipoviSektoraPo("/izvjesca", "sektor", zadrziParametre(q, "prikaz", "dan", "dionica", "vrsta"), sektori, data.Sektor)
	data.KarticaSvi = adresaSIzborom("/izvjesca", zadrziParametre(q, "sektor"))
	uDan := zadrziParametre(q, "sektor")
	uDan.Set("prikaz", "dan")
	data.KarticaDan = adresaSIzborom("/izvjesca", uDan)
	if data.Prikaz == "dan" {
		strelicePrikazaDan(data, uDan)
	}
}

// sektorskaZaPopis su izvješća sektora za popis: za izabrani dan, i nijedno
// kad se traži dionica
func sektorskaZaPopis(data *IzvjescaPageData) []models.SektorskoIzvjesce {
	if data.Sifra != "" {
		return nil
	}
	var out []models.SektorskoIzvjesce
	for _, si := range data.Sektorska {
		if data.Dan == "" || danKljuc(si.Dan) == data.Dan {
			out = append(out, si)
		}
	}
	return out
}

// strelicePrikazaDan vode na dan prije i, dok ne prijeđe današnji, poslije.
func strelicePrikazaDan(data *IzvjescaPageData, uDan url.Values) {
	uDan.Set("dan", data.DanKarte.AddDate(0, 0, -1).Format("2006-01-02"))
	data.DanPrije = adresaSIzborom("/izvjesca", uDan)
	if sutra := data.DanKarte.AddDate(0, 0, 1).Format("2006-01-02"); sutra <= data.Danas {
		uDan.Set("dan", sutra)
		data.DanPoslije = adresaSIzborom("/izvjesca", uDan)
	}
}

// ShowNovo prikazuje obrazac za dionicu i dan, popunjen iz programa; kad
// izvješće za taj dan postoji, vodi na njega
func (h *IzvjescaHandler) ShowNovo(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	svc := h.svc()
	if dionice, err := svc.DioniceZaPisanje(data.Permissions); err == nil {
		data.Dionice = dionice
	}
	code := strings.TrimSpace(r.URL.Query().Get("dionica"))
	if code == "" {
		if len(data.Dionice) == 0 {
			redirectWith(w, r, "/izvjesca", "error", "Nemaš dionicu za koju se piše izvješće")
			return
		}
		code = data.Dionice[0].Code
	}
	sec, err := svc.Dionica(code)
	if err != nil || sec == nil {
		redirectWith(w, r, "/izvjesca", "error", "Nepoznata dionica "+code)
		return
	}
	if !svc.SmijePisati(data.Permissions, sec) {
		http.Error(w, "Dnevno izvješće dionice piše i predaje rukovoditelj dionice ili njegov zamjenik.", http.StatusForbidden)
		return
	}
	dan, buduci := danNovogIzvjesca(r.URL.Query().Get("dan"), time.Now())
	if buduci {
		redirectWith(w, r, "/izvjesca/novo?dionica="+url.QueryEscape(sec.Code), "error", "Izvješće se piše za protekli dan ili za danas, ne unaprijed.")
		return
	}
	iz, err := svc.Predlozak(r.Context(), sec, dan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if iz.ID != "" {
		http.Redirect(w, r, "/izvjesca/"+iz.ID+"/uredi", http.StatusSeeOther)
		return
	}
	data.Izvjesce, data.Dionica, data.SmijePisati = iz, sec, true
	h.render(w, h.tmplObr, "izvjesce_form.html", data)
}

// danNovogIzvjesca čita dan iz adrese novog izvješća; prazan ili neispravan
// upis znači danas, a dan poslije današnjeg vraća danas s oznakom buduci=true.
func danNovogIzvjesca(sirovo string, sada time.Time) (dan time.Time, buduci bool) {
	danas := ponocDana(sada.In(models.Zagreb))
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(sirovo), models.Zagreb)
	if err != nil {
		return danas, false
	}
	if t.After(danas) {
		return danas, true
	}
	return t, false
}

// ucitaj čita izvješće iz putanje i njegovu dionicu; nil kad ga nema ili se ne smije vidjeti
func (h *IzvjescaHandler) ucitaj(w http.ResponseWriter, r *http.Request, data *IzvjescaPageData) (*models.DnevnoIzvjesce, *models.Section, bool) {
	svc := h.svc()
	iz, err := svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil, nil, false
	}
	if iz == nil {
		http.NotFound(w, r)
		return nil, nil, false
	}
	sec, err := svc.Dionica(iz.SectionCode)
	if err != nil || sec == nil {
		sec = &models.Section{Code: iz.SectionCode, SectorID: iz.Sektor}
	}
	if !svc.SmijeVidjeti(data.Permissions, sec) {
		http.Error(w, "Izvješće vide rukovoditelji dionice, područja i sektora", http.StatusForbidden)
		return nil, nil, false
	}
	data.Izvjesce, data.Dionica, data.SmijePisati = iz, sec, svc.SmijePisati(data.Permissions, sec)
	data.SmijeBrisati = svc.SmijeBrisati(data.Permissions, sec, iz)
	data.SmijeMijenjati = svc.SmijeMijenjati(data.CurrentUser, data.Permissions, sec, iz)
	return iz, sec, true
}

// ShowIzvjesce prikazuje izvješće kao dokument
func (h *IzvjescaHandler) ShowIzvjesce(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if _, _, ok := h.ucitaj(w, r, &data); !ok {
		return
	}
	h.render(w, h.tmplDok, "izvjesce.html", data)
}

// ShowUredi prikazuje obrazac postojećeg izvješća
func (h *IzvjescaHandler) ShowUredi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if _, _, ok := h.ucitaj(w, r, &data); !ok {
		return
	}
	if !data.SmijePisati {
		http.Error(w, "Dnevno izvješće dionice piše i predaje rukovoditelj dionice ili njegov zamjenik.", http.StatusForbidden)
		return
	}
	if !data.SmijeMijenjati {
		http.Error(w, "Izvješće koje je bilo predano mijenja onaj tko ga je izradio. Drugi rukovoditelj ili zamjenik dionice može ga mijenjati tek kad on više ne vodi dionicu.", http.StatusForbidden)
		return
	}
	data.IsEdit = true
	data.Zatekao = verzijaIzvjesca(data.Izvjesce.UpdatedAt)
	h.render(w, h.tmplObr, "izvjesce_form.html", data)
}

// verzijaIzvjesca je vrijeme zadnjeg upisa kakvo obrazac nosi u polju
// zatekao; prazno za izvješće koje još nije spremljeno.
func verzijaIzvjesca(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// zatekaoIzPolja čita polje zatekao: nil kad ga obrazac nema, a nulto vrijeme
// kad je prazno, pa svako spremljeno izvješće vrijedi kao novije.
func zatekaoIzPolja(r *http.Request, polje string) *time.Time {
	v, ima := r.Form[polje]
	if !ima {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, v[0])
	if err != nil {
		return &time.Time{}
	}
	return &t
}

// HandleSpremi upisuje obrazac (novo ili izmjenu)
func (h *IzvjescaHandler) HandleSpremi(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/izvjesca", "error", "Neispravan zahtjev")
		return
	}
	svc := h.svc()
	iz := izvjesceIzObrasca(r)
	if id := r.PathValue("id"); id != "" {
		iz.ID = id
	}
	sec, err := svc.Dionica(iz.SectionCode)
	if err != nil || sec == nil {
		redirectWith(w, r, "/izvjesca", "error", "Nepoznata dionica")
		return
	}
	if _, _, _, upisano, neispravno, p := povrsineIzObrasca(r); p.greska("Izvješće nije spremljeno") != nil {
		h.vratiObrazacSGreskom(w, r, sec, iz, upisano, neispravno, p.greska("Izvješće nije spremljeno").Error())
		return
	}
	h.spremiIPredaj(w, r, svc, sec, iz)
}

func (h *IzvjescaHandler) spremiIPredaj(w http.ResponseWriter, r *http.Request, svc *service.IzvjescaService, sec *models.Section, iz *models.DnevnoIzvjesce) {
	d := h.pageData(r)
	if err := svc.Spremi(r.Context(), d.CurrentUser, d.Permissions, sec, iz); err != nil {
		if h.vratiNespremljeno(w, r, svc, sec, iz, err) {
			return
		}
		back := "/izvjesca/novo?dionica=" + iz.SectionCode + "&dan=" + iz.Dan.Format("2006-01-02")
		if iz.ID != "" {
			back = "/izvjesca/" + iz.ID + "/uredi"
		}
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	if r.FormValue("predaj") == "1" {
		if err := svc.Predaj(r.Context(), d.CurrentUser, d.Permissions, sec, iz.ID); err != nil {
			redirectWith(w, r, "/izvjesca/"+iz.ID+"/uredi", "error", "Spremljeno kao nacrt; "+err.Error())
			return
		}
		redirectWith(w, r, "/izvjesca/"+iz.ID, "success", porukaSpremanjaIzvjesca(iz, true))
		return
	}
	redirectWith(w, r, "/izvjesca/"+iz.ID, "success", porukaSpremanjaIzvjesca(iz, false))
}

// porukaSpremanjaIzvjesca kaže što je spremanje napravilo. Izmjena
// izvješća koje je već bilo predano vraća ga u nacrt, pa se predaje ponovno;
// predano izvješće spremljeno bez promjene ostaje predano.
func porukaSpremanjaIzvjesca(iz *models.DnevnoIzvjesce, predano bool) string {
	switch {
	case iz.Predano():
		return "Izvješće nije mijenjano i ostaje predano u podcentar."
	case predano && iz.BiloPredano():
		return "Izvješće je ponovno predano."
	case predano:
		return "Izvješće je predano."
	case iz.BiloPredano():
		return "Izmjena je spremljena; izvješće je sada nacrt i treba ga ponovo predati u podcentar."
	}
	return "Izvješće je spremljeno kao nacrt."
}

// SetZaglavlje daje rukovatelju ono što na izvozu stoji o organizaciji
func (h *IzvjescaHandler) SetZaglavlje(f func(sektor string) ZaglavljeIzvoza) { h.zaglavlje = f }

// IzvoziIzvjesce piše izvješće kao .xlsx u obliku propisanog obrasca
func (h *IzvjescaHandler) IzvoziIzvjesce(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	iz, sec, ok := h.ucitaj(w, r, &data)
	if !ok {
		return
	}
	z := ZaglavljeIzvoza{Organizacija: models.Terms().OrgName, Datum: time.Now().In(models.Zagreb)}
	if h.zaglavlje != nil {
		z = h.zaglavlje(sec.SectorID)
	}
	posaljiXLSX(w, "dnevno-izvjesce-"+strings.ReplaceAll(sec.Code, ".", "-")+"-"+iz.Dan.Format("2006-01-02")+".xlsx", KnjigaIzvjesca(iz, sec, z))
}

// HandlePredaj označava izvješće predanim
func (h *IzvjescaHandler) HandlePredaj(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	iz, sec, ok := h.ucitaj(w, r, &data)
	if !ok {
		return
	}
	if err := h.svc().Predaj(r.Context(), data.CurrentUser, data.Permissions, sec, iz.ID); err != nil {
		redirectWith(w, r, "/izvjesca/"+iz.ID, "error", err.Error())
		return
	}
	predano, _ := h.svc().Get(r.Context(), iz.ID)
	redirectWith(w, r, "/izvjesca/"+iz.ID, "success", porukaPredajeIzvjesca(predano))
}

// porukaPredajeIzvjesca kaže je li izvješće predano prvi put ili ponovno,
// nakon izmjene; nil je predano kao i prije
func porukaPredajeIzvjesca(iz *models.DnevnoIzvjesce) string {
	if iz != nil && iz.PonovnoPredano() {
		return "Izvješće je ponovno predano."
	}
	return "Izvješće je predano."
}

// HandleObrisi arhivira izvješće
func (h *IzvjescaHandler) HandleObrisi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	iz, sec, ok := h.ucitaj(w, r, &data)
	if !ok {
		return
	}
	if err := h.svc().Obrisi(r.Context(), data.CurrentUser, data.Permissions, sec, iz.ID); err != nil {
		redirectWith(w, r, "/izvjesca/"+iz.ID, "error", err.Error())
		return
	}
	redirectWith(w, r, "/izvjesca", "success", "Izvješće je obrisano; u povijesti izmjena ostaje arhivirano.")
}

// vratiObrazacSGreskom vraća obrazac izvješća s upisanim vrijednostima i
// porukom što treba ispraviti, bez spremanja.
func (h *IzvjescaHandler) vratiObrazacSGreskom(w http.ResponseWriter, r *http.Request, sec *models.Section, iz *models.DnevnoIzvjesce, upisano map[string]string, neispravno map[string]bool, poruka string) {
	data := h.pageData(r)
	svc := h.svc()
	if !svc.SmijePisati(data.Permissions, sec) {
		http.Error(w, "Dnevno izvješće dionice piše i predaje rukovoditelj dionice ili njegov zamjenik.", http.StatusForbidden)
		return
	}
	if iz.ID != "" {
		h.prenesiPredaju(r, svc, sec, iz)
		data.IsEdit = true
	}
	if dionice, err := svc.DioniceZaPisanje(data.Permissions); err == nil {
		data.Dionice = dionice
	}
	data.Izvjesce, data.Dionica, data.SmijePisati = iz, sec, true
	data.Zatekao = r.FormValue("zatekao")
	data.VratiUpisano, data.Upisano, data.Neispravno, data.ErrorMessage = true, upisano, neispravno, poruka
	h.render(w, h.tmplObr, "izvjesce_form.html", data)
}

const porukaPredanogIzvjesca = "Tvoj unos nije spremljen: izvješće je već predano, a mijenja ga onaj tko ga je izradio. Unos je još u obrascu, pa ga prepiši i javi toj osobi što treba dopuniti."

const porukaObrisanogIzvjesca = "Tvoj unos nije spremljen jer je izvješće u međuvremenu obrisano. Unos je u obrascu: ako ga spremiš, nastaje novo izvješće."

// vratiNespremljeno vraća obrazac s upisanim kad je izvješće dok je obrazac
// bio otvoren promijenjeno, predano ili obrisano. Za ostale greške vraća false.
func (h *IzvjescaHandler) vratiNespremljeno(w http.ResponseWriter, r *http.Request, svc *service.IzvjescaService, sec *models.Section, iz *models.DnevnoIzvjesce, err error) bool {
	var sukob *repository.ErrIzvjescePromijenjeno
	poruka := ""
	switch {
	case errors.As(err, &sukob):
		h.vratiSukobIzvjesca(w, r, svc, sec, iz, sukob)
		return true
	case errors.Is(err, service.ErrPredanoMijenjaAutor):
		poruka = porukaPredanogIzvjesca
	case errors.Is(err, service.ErrIzvjesceObrisano):
		iz.ID = ""
		r.Form.Set("zatekao", "")
		poruka = porukaObrisanogIzvjesca
	default:
		return false
	}
	_, _, _, upisano, neispravno, _ := povrsineIzObrasca(r)
	h.vratiObrazacSGreskom(w, r, sec, iz, upisano, neispravno, poruka)
	return true
}

// vratiSukobIzvjesca vraća obrazac s upisanim vrijednostima i spremljenim
// izvješćem iznad obrasca kako bi osoba mogla usporediti i spremiti bez
// prepisivanja rukom.
func (h *IzvjescaHandler) vratiSukobIzvjesca(w http.ResponseWriter, r *http.Request, svc *service.IzvjescaService, sec *models.Section, iz *models.DnevnoIzvjesce, sukob *repository.ErrIzvjescePromijenjeno) {
	data := h.pageData(r)
	zatecen, err := svc.Get(r.Context(), sukob.ID)
	if err != nil || zatecen == nil {
		redirectWith(w, r, "/izvjesca", "error", sukob.Error())
		return
	}
	iz.ID = zatecen.ID
	iz.PredanoAt, iz.PrvoPredanoAt = zatecen.PredanoAt, zatecen.PrvoPredanoAt
	_, _, _, upisano, _, _ := povrsineIzObrasca(r)
	data.Izvjesce, data.Dionica, data.SmijePisati, data.IsEdit = iz, sec, true, true
	data.Zatecen, data.Zatekao = zatecen, verzijaIzvjesca(zatecen.UpdatedAt)
	data.Razlike = razlikePolja(poljaDnevnogIzvjesca, zatecen, iz)
	data.VratiUpisano, data.Upisano, data.ErrorMessage = true, upisano, sukob.Error()
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.render(w, h.tmplObr, "izvjesce_form.html", data)
}

func (h *IzvjescaHandler) prenesiPredaju(r *http.Request, svc *service.IzvjescaService, sec *models.Section, iz *models.DnevnoIzvjesce) {
	staro, err := svc.Get(r.Context(), iz.ID)
	if err == nil && staro != nil && staro.IzDionice(sec.Code) {
		iz.PredanoAt, iz.PrvoPredanoAt = staro.PredanoAt, staro.PrvoPredanoAt
	}
}

// bezHa skida oznaku jedinice „ha” s kraja upisa površine („12 ha” → „12”).
func bezHa(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && strings.EqualFold(s[len(s)-2:], "ha") {
		return strings.TrimSpace(s[:len(s)-2])
	}
	return s
}

// povrsinaHa čita polje površine u hektarima: prazno je 0, „12 ha” je 12,
// dvosmislen zapis poput „1.500” traži pojašnjenje kao kod sredstava, a
// neispravan ili negativan upis javlja grešku s nazivom polja.
func povrsinaHa(p *provjeraBrojeva, polje, kljuc, sirovo string, upisano map[string]string, neispravno map[string]bool) float64 {
	sirovo = strings.TrimSpace(sirovo)
	upisano[kljuc] = sirovo
	if sirovo == "" {
		return 0
	}
	b, sporno, ok := procitajKolicinu(bezHa(sirovo), "ha")
	switch {
	case !ok:
		p.dodaj(polje, sirovo, "a to nije broj")
	case sporno != "":
		p.krivo = append(p.krivo, fmt.Sprintf("u polju „%s” %s", polje, sporno))
	case b < 0:
		p.dodaj(polje, sirovo, "a površina ne može biti manja od nule")
	default:
		return b
	}
	neispravno[kljuc] = true
	return 0
}

// povrsineIzObrasca čita i provjerava tri polja površina u hektarima.
func povrsineIzObrasca(r *http.Request) (sumske, polj, ostale float64, upisano map[string]string, neispravno map[string]bool, p *provjeraBrojeva) {
	p = &provjeraBrojeva{}
	upisano, neispravno = map[string]string{}, map[string]bool{}
	sumske = povrsinaHa(p, "šumske površine (ha)", "popl_sumske", r.FormValue("popl_sumske"), upisano, neispravno)
	polj = povrsinaHa(p, "poljoprivredne (ha)", "popl_poljoprivredne", r.FormValue("popl_poljoprivredne"), upisano, neispravno)
	ostale = povrsinaHa(p, "ostale površine (ha)", "popl_ostale", r.FormValue("popl_ostale"), upisano, neispravno)
	return sumske, polj, ostale, upisano, neispravno, p
}

// vodostajiIzvjesca čita retke vodostaja; redak bez letve i bez vrijednosti
// ne ide u izvješće, a jedinica je centimetar kad je nema.
func vodostajiIzvjesca(f url.Values) []models.VodostajUIzvjescu {
	var out []models.VodostajUIzvjescu
	for i := range f["vodostaj_postaja"] {
		polje := func(ime string) string {
			if vrijednosti := f["vodostaj_"+ime]; i < len(vrijednosti) {
				return strings.TrimSpace(vrijednosti[i])
			}
			return ""
		}
		v := models.VodostajUIzvjescu{Postaja: polje("postaja"), Sat: polje("sat"), Vrijednost: polje("vrijednost"),
			Jedinica: cmp.Or(polje("jedinica"), "cm"), StationID: polje("station"), Napomena: polje("napomena")}
		if v.Postaja == "" && v.Vrijednost == "" {
			continue
		}
		if tudjaNapomenaKvara(f, i, v) {
			v.Napomena = ""
		}
		v.Izvor = izvorVodostaja(f, i, v)
		out = append(out, v)
	}
	return out
}

// tudjaNapomenaKvara javlja da je uz redak i ostala napomena o kvaru koju je
// predložio program, a broj je dežurni sam upisao: ta napomena ne ide uz
// njegov broj. Napomenu koju je sam napisao ne dira.
func tudjaNapomenaKvara(f url.Values, i int, v models.VodostajUIzvjescu) bool {
	predlozeno, napomene := f["vodostaj_predlozeno"], f["vodostaj_predlozena_napomena"]
	if i >= len(predlozeno) || i >= len(napomene) {
		return false
	}
	return v.Napomena == napomene[i] && service.NapomenaKvara(v.Napomena) && v.Vrijednost != predlozeno[i]
}

// izvjesceIzObrasca čita obrazac iz zahtjeva; polja su nazvana po odjeljcima
func izvjesceIzObrasca(r *http.Request) *models.DnevnoIzvjesce {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	broj := func(k string) int {
		n, _ := strconv.Atoi(strings.ReplaceAll(f(k), ",", ".")) // prazno polje je 0
		return n
	}
	iz := &models.DnevnoIzvjesce{SectionCode: f("dionica"), Stadij: models.DefensePhase(f("stadij")), ZatekaoVerziju: zatekaoIzPolja(r, "zatekao")}
	if t, err := time.ParseInLocation("2006-01-02", f("dan"), models.Zagreb); err == nil {
		iz.Dan = t
	}
	s := &iz.Sadrzaj
	s.Vodotok, s.Tendencija = f("vodotok"), f("tendencija")
	s.Vodostaji = vodostajiIzvjesca(r.Form)
	s.Pregled, s.Radnje, s.Objekti = r.FormValue("pregled"), r.FormValue("radnje"), r.FormValue("objekti")
	s.Vrece, s.Materijal, s.Nasipi, s.Crpke = f("vrece"), f("materijal"), f("nasipi"), f("crpke")
	s.Pravne = models.SudioniciPravne{Ljudi: broj("pravne_ljudi"), Kamioni: broj("pravne_kamioni"), Bageri: broj("pravne_bageri"), KombStrojevi: broj("pravne_komb"),
		Utovarivaci: broj("pravne_utovarivaci"), Buldozeri: broj("pravne_buldozeri"), Traktori: broj("pravne_traktori"), Brodovi: broj("pravne_brodovi"), Camci: broj("pravne_camci"), Ostalo: f("pravne_ostalo")}
	s.Ostali = models.SudioniciOstali{Policija: broj("ostali_policija"), Vatrogasci: broj("ostali_vatrogasci"), Vojska: broj("ostali_vojska"), HGSS: broj("ostali_hgss"),
		CivilnaZastita: broj("ostali_cz"), CrveniKriz: broj("ostali_ck"), Drugi: f("ostali_drugi")}
	sumske, polj, ostale, _, _, _ := povrsineIzObrasca(r)
	s.Poplavljeno = models.Poplavljeno{
		Naselja: f("popl_naselja"), Ljudi: broj("popl_ljudi"), Stambeni: broj("popl_stambeni"), Industrijski: broj("popl_industrijski"), Farme: broj("popl_farme"),
		Infrastruktura: f("popl_infrastruktura"), SumskeHa: sumske, PoljoprivredneHa: polj, OstaleHa: ostale,
	}
	s.Evakuacija = models.Evakuacija{Naselja: f("evak_naselja"), Ljudi: broj("evak_ljudi"), Kucanstava: broj("evak_kucanstava"), Zivotinje: f("evak_zivotinje")}
	return iz
}

func poljeRetka(form url.Values, kljuc string, i int) string {
	redovi := form[kljuc]
	if i >= len(redovi) {
		return ""
	}
	return strings.TrimSpace(redovi[i])
}

// izvorVodostaja čuva oznaku „iz očitanja” dok letva, sat, vrijednost i
// jedinica ostaju kakvi su učitani; ručna izmjena uklanja oznaku.
func izvorVodostaja(form url.Values, i int, v models.VodostajUIzvjescu) string {
	izvor := poljeRetka(form, "vodostaj_izvor", i)
	if izvor == "" || v.Vrijednost == "" {
		return ""
	}
	parovi := [][2]string{
		{v.Postaja, poljeRetka(form, "vodostaj_izvor_postaja", i)},
		{v.Sat, poljeRetka(form, "vodostaj_izvor_sat", i)},
		{v.Vrijednost, poljeRetka(form, "vodostaj_izvor_vrijednost", i)},
		{v.Jedinica, poljeRetka(form, "vodostaj_izvor_jedinica", i)},
	}
	for _, p := range parovi {
		if p[0] != p[1] {
			return ""
		}
	}
	return izvor
}
