package web

import (
	"context"
	"html/template"
	"net/http"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/service"
)

// Administracija je ulazna stranica za posao koji radi samo administrator:
// ustroj obrane (sektori i branjena područja), ovlasti i vidljivost modula,
// čvor i mreža, te uvozi podataka. Sve to postoji i na svojim stranicama;
// ovdje stoji na jednom mjestu, da administrator ne traži po izborniku.

type AdminHandler struct {
	org        *service.OrgService
	users      *service.UserService
	peers      *peers.Service
	tmplAdmin  *template.Template
	tmplImport *template.Template
	// drugiKorak daje drugi korak prijave izvana, za upozorenje kad PIN
	// izvana nema tko slati; nil dok se ne spoji
	drugiKorak func() *service.DrugiKorak
	izvori     izvoriStanja // opcije, telemetrija i e-pošta za raspored i Prve korake
	// prijaveNove daje broj novih prijava grešaka, za karticu; nil dok se ne spoji
	prijaveNove func(ctx context.Context) int
	// vidljivost broji prilagođene uloge i iznimke računa; nil dok se ne spoji
	vidljivost func(ctx context.Context) (prilagodjenih, iznimki int, err error)
}

// SetDrugiKorak spaja ulaznu stranicu s drugim korakom prijave izvana
func (h *AdminHandler) SetDrugiKorak(f func() *service.DrugiKorak) { h.drugiKorak = f }

func NewAdminHandler(org *service.OrgService, users *service.UserService, peersSvc *peers.Service, admin, imports *template.Template) *AdminHandler {
	return &AdminHandler{org: org, users: users, peers: peersSvc, tmplAdmin: admin, tmplImport: imports}
}

// AdminPageData je ulazna stranica administracije sa stanjem ustroja
type AdminPageData struct {
	CSV         []CSVRegister // registri s CSV izvozom i uvozom, za stranicu Uvozi
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Sectors   int
	Areas     int
	Users     int
	Locked    int // računi koji čekaju promjenu lozinke
	Inactive  int
	NoContact bool // administrator nema kontakt, pa ga stranica prijave ne pokazuje
	// PINBezPosiljatelja: PIN izvana je uključen, a ovaj čvor nema
	// ispravnog računa za slanje PIN-a, pa se izvana ulazi samo kodovima
	PINBezPosiljatelja bool
	// PINUkljucen: sklopka PIN-a za prijavu izvana (kartica Prijava izvana);
	// PINProcitan je laž kad drugi korak nije spojen
	PINUkljucen, PINProcitan bool

	SyncOnline, SyncTotal, SyncAlerts int // sažetak razmjene za karticu Stanje razmjene
	PrijaveNove                       int // nove prijave grešaka, za karticu

	Djelatnika int // računi bez zastavice globalnog administratora

	// Brojevi na karticama Sudionici, Vidljivost modula i Nazivi (Odluke
	// (18. 11. 2026.)); upisuje ih dodajBrojeve samo za kartice koje se vide
	Uloga, VlastitihNaziva           int
	NaziviProcitani                  bool
	NazivOrganizacije                string
	NaziviSpremljeni                 time.Time
	VidljivostProcitana              bool
	PrilagodjenihUloga, IznimkiRacun int

	// Raspored (administracija_raspored.go): ključ kartice ili skupine → vidi
	// li je ovaj korisnik, i gdje vrijedi ono što se na kartici mijenja
	Vidi    map[string]bool
	Skupina map[string]bool
	Doseg   map[string]DosegKartice
	// PrviKoraci: samo administratoru, dok ustroj nije gotov
	PrviKoraci []KorakUstroja
	// TestnihUkljuceno: koliko je prekidača na stranici Opcije uključeno,
	// a TestneUkljucene njihova imena (traka na vrhu)
	TestnihUkljuceno int
	TestneUkljucene  []string
	// Napredak: traka napretka Prvih koraka
	Napredak NapredakKoraka
	// MrezaNijeOsnovana: razlog neuspjelog osnivanja mreže pri prvom
	// postavljanju, dok računalo još nije u mreži
	MrezaNijeOsnovana string

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

func (h *AdminHandler) pageData(r *http.Request) AdminPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return AdminPageData{
		CurrentUser: currUser, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "admin", ViewAsBanner: viewBanner(r),
	}
}

// imaKontaktPomoci javlja zna li stranica prijave kome uputiti osobu kojoj
// treba pomoć: kontakt iz Naziva ili administrator iz registra
func (h *AdminHandler) imaKontaktPomoci() bool {
	_, _, _, ok := h.users.GlobalAdminContact()
	return ok || models.Terms().Pomoc.Upisan()
}

// porukaNeosnovaneMreze vraća razlog zašto mreža nije osnovana pri prvom
// postavljanju; pokazuje se samo globalnom administratoru dok računalo još
// nije u mreži
func (h *AdminHandler) porukaNeosnovaneMreze(r *http.Request, perms *models.UserPermissions) string {
	if perms == nil || !perms.IsGlobalAdmin {
		return ""
	}
	if h.peers != nil && h.peers.NetworkInfo() != nil {
		return ""
	}
	return razlogNeosnovaneMreze(r.URL.Query().Get("mreza_greska"))
}

// ShowAdmin prikazuje ulaznu stranicu administracije
func (h *AdminHandler) ShowAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	g := h.dodajUstroj(ctx, &data)
	data.NoContact = !h.imaKontaktPomoci()
	data.MrezaNijeOsnovana = h.porukaNeosnovaneMreze(r, data.Permissions)
	if h.drugiKorak != nil {
		dk := h.drugiKorak()
		data.PINBezPosiljatelja = dk.BezPosiljatelja(ctx)
		data.PINUkljucen, data.PINProcitan = dk.Ukljuceno(ctx), true
	}
	st, err := h.peers.Status(ctx, false)
	if err == nil {
		razmjenarijecima.Popuni(st)
		data.SyncOnline, data.SyncTotal, data.SyncAlerts = st.Online, st.Total, len(st.Alerts)
	}
	g.razmjena = err
	h.dodajRaspored(ctx, &data, g)
	h.dodajBrojeve(ctx, &data)
	if h.prijaveNove != nil && data.Vidi["prijave"] {
		data.PrijaveNove = h.prijaveNove(ctx)
	}

	if err := h.tmplAdmin.ExecuteTemplate(w, "administracija.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// dodajBrojeve upisuje brojeve na kartice Sudionici, Vidljivost modula i
// Nazivi, samo za kartice koje korisnik vidi. Što se ne da pročitati, ostaje
// bez broja.
func (h *AdminHandler) dodajBrojeve(ctx context.Context, data *AdminPageData) {
	if data.Vidi["sudionici"] || data.Vidi["nazivi"] {
		if t, err := h.org.Terms(ctx); err == nil {
			data.NaziviProcitani = true
			data.Uloga = len(models.RoleCatalog)
			for _, d := range models.RoleCatalog {
				if strings.TrimSpace(t.RoleLabels[string(d.Role)]) != "" {
					data.VlastitihNaziva++
				}
			}
			data.NazivOrganizacije, data.NaziviSpremljeni = t.OrgName, t.UpdatedAt
		}
	}
	if data.Vidi["moduli"] && h.vidljivost != nil {
		if p, i, err := h.vidljivost(ctx); err == nil {
			data.VidljivostProcitana, data.PrilagodjenihUloga, data.IznimkiRacun = true, p, i
		}
	}
}

// SpremljenoNazivi je datum zadnjeg spremanja Naziva, hrvatski
func (d AdminPageData) SpremljenoNazivi() string {
	return d.NaziviSpremljeni.In(models.Zagreb).Format("2. 1. 2006.")
}

// SetVidljivost spaja karticu Vidljivost modula s brojem prilagođenih uloga
// i iznimaka računa
func (h *AdminHandler) SetVidljivost(f func(context.Context) (prilagodjenih, iznimki int, err error)) {
	h.vidljivost = f
}

// dodajUstroj broji sektore, područja i račune; vraća koja se čitanja
// nisu dala, da Prvi koraci ne pokažu nepročitano kao nenapravljeno
func (h *AdminHandler) dodajUstroj(ctx context.Context, data *AdminPageData) (g greskeUstroja) {
	sectors, err := h.org.ListSectors(ctx)
	g.sektori = err
	for _, s := range sectors {
		if !s.IsLevel1() { // krovna jedinica (Direkcija) nije sektor
			data.Sectors++
		}
	}
	if areas, err := h.org.ListAreas(ctx, ""); err == nil { // broj područja je samo natpis na kartici
		data.Areas = len(areas)
	}
	users, err := h.users.ListUsers("", 0, "", "", "")
	if err != nil {
		g.racuni = err
		return g
	}
	data.Users = len(users)
	for _, u := range users {
		if u.MustChangePassword {
			data.Locked++
		}
		if !u.IsActive {
			data.Inactive++
		}
		if !u.IsGlobalAdmin {
			data.Djelatnika++
		}
	}
	return g
}

// dodajRaspored slaže Prve korake (samo administratoru) i raspored kartica
func (h *AdminHandler) dodajRaspored(ctx context.Context, data *AdminPageData, g greskeUstroja) {
	moduli, _ := ctx.Value(contextKeyModules).(models.Visibility)
	p := pravaKartice{perms: data.Permissions, moduli: moduli}
	if p.admin() {
		if k := prviKoraci(h.stanjeUstroja(ctx, data, g)); !ustrojGotov(k) {
			data.PrviKoraci, data.Napredak = k, napredakKoraka(k)
		}
		if h.izvori.opcije != nil {
			data.TestneUkljucene = ukljuceneTestne(h.izvori.opcije(ctx))
			data.TestnihUkljuceno = len(data.TestneUkljucene)
		}
	}
	data.Vidi, data.Skupina, data.Doseg = rasporedKartica(p, data.PrviKoraci != nil)
}

// ShowImports prikazuje što se i odakle uvozi u ovaj čvor
// CSVRegister je jedan registar koji ide u CSV i natrag. Popis stoji na jednom
// mjestu da se izvoz i uvoz ne traže po registrima; oblik datoteke je isti u
// oba smjera.
type CSVRegister struct {
	Name   string
	Note   string
	Export string
	Import string // prazno kad uvoza (još) nema
	Kind   string // vrijednost polja "kind" za uvoze koji jednim putem primaju više registara
}

// csvRegisters su registri s CSV izvozom; uvoz postoji za sve osim gdje piše.
func csvRegisters() []CSVRegister {
	t := models.Terms()
	return []CSVRegister{
		{Name: "Županije", Export: "/territories/zupanije.csv", Import: "/territories/uvoz"},
		{Name: "Gradovi i općine", Export: "/territories/gradovi-i-opcine.csv", Import: "/territories/uvoz", Kind: "opcine"},
		{Name: "Naselja", Export: "/territories/naselja.csv", Import: "/territories/uvoz", Kind: "naselja"},
		{Name: t.Sectors, Export: "/organizacija/sektori.csv", Import: "/organizacija/uvoz"},
		{Name: t.Areas, Export: "/organizacija/podrucja.csv", Import: "/organizacija/uvoz", Kind: "podrucja"},
		{Name: "Licencirane firme", Note: "firma se prepoznaje po OIB-u, bez njega po nazivu", Export: "/firme.csv", Import: "/firme/uvoz"},
	}
}

func (h *AdminHandler) ShowImports(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.CSV = csvRegisters()
	if err := h.tmplImport.ExecuteTemplate(w, "uvozi.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
