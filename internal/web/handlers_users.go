package web

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/service"

	"github.com/google/uuid"
)

type UsersHandler struct {
	userService   *service.UserService
	moduleService *service.ModuleService
	tmpl          *template.Template // popis
	tmplDetail    *template.Template // jedan djelatnik
	tmplForm      *template.Template // obrazac
	tmplDuty      *template.Template // zaduženje
	tmplProfile   *template.Template // vlastiti profil
	// potpisSlika javlja ima li osoba sken potpisa, za profil; nil dok se ne spoji
	potpisSlika   func(ctx context.Context, userID string) bool
	potpisniKljuc func(ctx context.Context, userID string) PodaciKljuca
	// postaRacun daje stanje računa e-pošte osobe, za profil; nil dok se ne spoji
	postaRacun func(ctx context.Context, userID string) (string, time.Time)
	// planovi daje planove dežurstava osobe, za profil; nil dok se ne spoji
	planovi func(ctx context.Context, userID string) ([]models.PlanOsobe, error)
	// drugiKorak daje drugi korak prijave izvana (zapamćena računala,
	// rezervni i privremeni kodovi); nil ili nil servis dok se ne spoji
	drugiKorak func() *service.DrugiKorak
	// cvor daje ime ovog čvora: rezervni i privremeni kodovi vrijede samo
	// na čvoru na kojem su napravljeni; nil dok se ne spoji
	cvor func() string
	// stareLozinke daje uključene račune koje još otvara stara zajednička
	// početna lozinka (stare_lozinke.go); nil dok se ne spoji
	stareLozinke func() ([]models.User, error)
	// mojePrijave daje prijave grešaka osobe, za Profil; nil dok se ne spoji
	mojePrijave func(ctx context.Context, userID string) ([]models.PrijavaGreske, error)
	// lozinkaRacuna provjerava lozinku prijavljene osobe za radnje izvana
	// nad pravom globalnog administratora i prijavom izvana (racuni_izvana.go)
	lozinkaRacuna func(uuid.UUID, string) error
	// kljuceviPomocnika daje osobne ključeve pomoćnika, za profil
	// (profil_pomocnik.go); nil dok se ne spoji
	kljuceviPomocnika func() *pomocnik.Kljucevi
}

// SetPlanovi spaja profil s planom dežurstava: osoba na profilu vidi svoje
// planove i izvješća o satima
func (h *UsersHandler) SetPlanovi(f func(ctx context.Context, userID string) ([]models.PlanOsobe, error)) {
	h.planovi = f
}

func NewUsersHandler(userService *service.UserService, tmpl *template.Template) *UsersHandler {
	return &UsersHandler{
		userService: userService,
		tmpl:        tmpl,
	}
}

type UsersPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	Users          []models.User
	Sectors        []models.Sector
	Areas          []models.Area
	SelectedSector string
	SelectedArea   int
	SelectedRole   string
	SelectedStatus string
	SearchQuery    string
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	Pager          Pager
	// StareLozinke su računi zaključani zbog stare zajedničke lozinke, samo
	// za globalnog administratora
	StareLozinke []models.User
	// Cipovi su filtri kao čipovi s izbornikom, a URLPonisti adresa bez
	// filtara kad je išta odabrano (prazna inače)
	Cipovi     []CipFiltra
	URLPonisti string
	ViewAsBanner
}

// zakljucaniRacuni su računi sa starom zajedničkom lozinkom, za globalnog
// administratora; greška čitanja ide u dnevnik, a stranica se pokaže bez njih
func (h *UsersHandler) zakljucaniRacuni(perms *models.UserPermissions) []models.User {
	if h.stareLozinke == nil || perms == nil || !perms.IsGlobalAdmin {
		return nil
	}
	racuni, err := h.stareLozinke()
	if err != nil {
		log.Printf("djelatnici: računi sa starom zajedničkom lozinkom nisu pročitani: %v", err)
		return nil
	}
	return racuni
}

// ShowUsers prikazuje listu djelatnika s njihovim funkcijama i zaduženjima
func (h *UsersHandler) ShowUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	sectorFilter := r.URL.Query().Get("sector")
	roleFilter := r.URL.Query().Get("role")
	areaFilter, _ := strconv.Atoi(r.URL.Query().Get("area"))
	statusFilter := r.URL.Query().Get("status")
	searchQuery := strings.TrimSpace(r.URL.Query().Get("q"))
	if searchQuery == "" {
		searchQuery = strings.TrimSpace(r.URL.Query().Get("search"))
	}

	users, err := h.userService.ListUsers(sectorFilter, areaFilter, roleFilter, searchQuery, statusFilter)
	if err != nil {
		http.Error(w, "Greška pri dohvatu: "+err.Error(), http.StatusInternalServerError)
		return
	}

	sectors, _ := h.userService.ListSectors()
	areas, _ := h.userService.ListAreas(sectorFilter)

	page, pager := paginate(users, r, registryPerPage)
	filtri := filtriDjelatnika{Sektor: sectorFilter, Podrucje: areaFilter, Uloga: roleFilter, Stanje: statusFilter, Trazi: searchQuery}
	data := UsersPageData{
		Cipovi: cipoviDjelatnika(filtri, sectors, areas), URLPonisti: filtri.urlPonisti(),
		CurrentUser:    currUser,
		Permissions:    perms,
		Users:          page,
		Pager:          pager,
		Sectors:        sectors,
		Areas:          areas,
		SelectedSector: sectorFilter,
		SelectedArea:   areaFilter,
		SelectedRole:   roleFilter,
		SelectedStatus: statusFilter,
		SearchQuery:    searchQuery,
		SuccessMessage: r.URL.Query().Get("success"),
		ErrorMessage:   r.URL.Query().Get("error"),
		ActiveNav:      "users",
		ViewAsBanner:   viewBanner(r),
		StareLozinke:   h.zakljucaniRacuni(perms),
	}

	if err := h.tmpl.ExecuteTemplate(w, "users.html", data); err != nil {
		http.Error(w, "Greška renderiranja: "+err.Error(), http.StatusInternalServerError)
	}
}

// smijeVidjetiImenik javlja ima li zahtjev pristup imeniku djelatnika kad je
// vidljivost modula postavljena u kontekstu (authMiddleware).
func smijeVidjetiImenik(r *http.Request) bool {
	mods, ima := r.Context().Value(contextKeyModules).(models.Visibility)
	return !ima || mods.Sees(models.ModuleUsers)
}

// zahtjevNovogRacuna čita polja obrasca novog računa u CreateUserRequest.
func zahtjevNovogRacuna(r *http.Request) service.CreateUserRequest {
	var sectorPtr *string
	if v := r.FormValue("sector_id"); v != "" {
		sectorPtr = &v
	}
	var areaPtr *int
	if v, err := strconv.Atoi(r.FormValue("area_id")); err == nil && v > 0 {
		areaPtr = &v
	}
	return service.CreateUserRequest{
		Username:      r.FormValue("username"),
		Password:      r.FormValue("password"),
		FullName:      r.FormValue("full_name"),
		Title:         r.FormValue("title"),
		IsGlobalAdmin: r.FormValue("is_global_admin") == "1" || r.FormValue("is_global_admin") == "on",
		OrgType:       models.OrgType(r.FormValue("org_type")),
		OrgName:       r.FormValue("org_name"),
		Phone:         r.FormValue("phone"),
		MobilePhone:   r.FormValue("mobile_phone"),
		ShortPhone:    r.FormValue("short_phone"),
		ShortMobile:   r.FormValue("short_mobile"),
		Email:         r.FormValue("email"),
		DutyTitle:     r.FormValue("duty_title"),
		Role:          models.Role(r.FormValue("role")),
		SectorID:      sectorPtr,
		AreaID:        areaPtr,
		SectionCodes:  r.FormValue("section_codes"),
		// okvir „adresa je provjerena” stoji samo na obrascu globalnog
		// administratora, i to ne dok gleda tuđim očima
		PotvrdaAdrese:   r.FormValue("pin_adresa_potvrdena") == "1",
		TudjimOcima:     viewBanner(r).Viewing,
		ProvjeriIstoIme: r.FormValue("druga_osoba") != "1",
	}
}

// odbijNoviRacun vraća obrazac s upozorenjem kad osoba istog imena već postoji,
// a za sve ostale greške preusmjerava na obrazac s porukom.
func (h *UsersHandler) odbijNoviRacun(w http.ResponseWriter, r *http.Request, req service.CreateUserRequest, err error) {
	var postoji service.OsobaIstogImenaError
	if errors.As(err, &postoji) && h.tmplForm != nil {
		h.vratiObrazacNovogRacuna(w, r, req, postoji.Racuni)
		return
	}
	redirectWith(w, r, "/users/new", "error", porukaRacuna(err))
}

// vratiObrazacNovogRacuna ponovno prikazuje obrazac novog računa s upisanim
// poljima (bez lozinke), postojećim računima istog imena i kvačicom potvrde.
func (h *UsersHandler) vratiObrazacNovogRacuna(w http.ResponseWriter, r *http.Request, req service.CreateUserRequest, postojeci []service.PostojeciRacun) {
	data := h.pageData(r)
	data.User = &models.User{
		Username:      req.Username,
		FullName:      req.FullName,
		Title:         req.Title,
		IsGlobalAdmin: req.IsGlobalAdmin,
		OrgType:       req.OrgType,
		OrgName:       req.OrgName,
		Phone:         req.Phone,
		MobilePhone:   req.MobilePhone,
		ShortPhone:    req.ShortPhone,
		ShortMobile:   req.ShortMobile,
		Email:         req.Email,
		IsActive:      true,
	}
	data.Duty = &models.Duty{
		Title:        req.DutyTitle,
		Role:         req.Role,
		SectionCodes: req.SectionCodes,
	}
	if req.SectorID != nil {
		data.DutySector = *req.SectorID
	}
	if req.AreaID != nil {
		data.DutyArea = *req.AreaID
	}
	data.PostojeciIstogImena = postojeci
	data.PotvrdaAdreseOznacena = req.PotvrdaAdrese
	data.DomenaPIN = h.domenaPINa(r)
	data.PotvrdaAdrese = service.SmijePotvrditiAdresu(data.Permissions, uuid.Nil, data.Viewing)
	if sektori, err := h.userService.ListSectors(); err != nil {
		log.Printf("djelatnici: popis sektora nije pročitan: %v", err)
	} else {
		data.Sectors = sektori
	}
	if podrucja, err := h.userService.ListAreas(""); err != nil {
		log.Printf("djelatnici: popis područja nije pročitan: %v", err)
	} else {
		data.Areas = podrucja
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	if err := h.tmplForm.ExecuteTemplate(w, "user_form.html", data); err != nil {
		log.Printf("djelatnici: iscrtavanje vraćenog obrasca novog računa: %v", err)
	}
}

// HandleCreateUser stvara novog korisnika i početno zaduženje
func (h *UsersHandler) HandleCreateUser(w http.ResponseWriter, r *http.Request) {
	if !smijeVidjetiImenik(r) {
		http.Error(w, "Nemaš pristup imeniku djelatnika", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	req := zahtjevNovogRacuna(r)
	if h.odbijenoBezLozinke(w, r, "/users/new", trazeLozinkuNovog(req.IsGlobalAdmin, req.Role, req.PotvrdaAdrese)) {
		return
	}

	created, err := h.userService.CreateUser(perms, req)
	if err != nil {
		h.odbijNoviRacun(w, r, req, err)
		return
	}

	redirectWith(w, r, "/users/"+created.ID.String(), "success", "Djelatnik je dodan.")
}

// HandleUpdateUser ažurira profil
func (h *UsersHandler) HandleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	userID, err := uuid.Parse(r.FormValue("id"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+ID", http.StatusSeeOther)
		return
	}

	isActive := r.FormValue("is_active") == "1" || r.FormValue("is_active") == "on"
	isGlobalAdmin := r.FormValue("is_global_admin") == "1" || r.FormValue("is_global_admin") == "on"

	if h.odbijenaLozinkaObrasca(w, r, perms, userID, izmjenaIzObrasca(r, isGlobalAdmin, isActive)) {
		return
	}

	req := service.UpdateUserRequest{
		ID:            userID,
		Username:      r.FormValue("username"),
		Password:      r.FormValue("password"),
		FullName:      r.FormValue("full_name"),
		Title:         r.FormValue("title"),
		IsGlobalAdmin: isGlobalAdmin,
		OrgType:       models.OrgType(r.FormValue("org_type")),
		OrgName:       r.FormValue("org_name"),
		Phone:         r.FormValue("phone"),
		MobilePhone:   r.FormValue("mobile_phone"),
		ShortPhone:    r.FormValue("short_phone"),
		ShortMobile:   r.FormValue("short_mobile"),
		Email:         r.FormValue("email"),
		IsActive:      isActive,
		// vlastita adresa e-pošte mijenja se uz trenutnu lozinku i ne izvana
		TrenutnaLozinka: r.FormValue("trenutna_lozinka"),
		Izvana:          dolaziIzvana(r),
	}
	// Okvir „adresa je provjerena” stoji samo na obrascu globalnog
	// administratora za tuđi račun, uz oznaku obrasca: neoznačen okvir tada
	// briše potvrdu, a bez oznake (drugi obrasci) potvrda se ne dira. Tuđim
	// očima okvira nema, a poslan se odbija.
	if r.FormValue("pin_adresa_obrazac") == "1" {
		potvrdi := r.FormValue("pin_adresa_potvrdena") == "1"
		req.PotvrdaAdrese = &potvrdi
	}
	req.TudjimOcima = viewBanner(r).Viewing

	_, err = h.azurirajUzLozinku(r.Context(), perms, req)
	if err != nil {
		redirectWith(w, r, "/users/"+userID.String()+"/edit", "error", porukaRacuna(err))
		return
	}

	redirectWith(w, r, "/users/"+userID.String(), "success", "Profil je spremljen.")
}

// odbijenaLozinkaObrasca provjerava lozinke iz obrasca djelatnika. Svoju
// lozinku administrator mijenja na profilu, uz trenutnu: obrazac djelatnika
// postavlja tuđu (i time opoziva njezina zapamćena računala). Izvana pravo
// globalnog administratora, lozinka i uključenost takvog računa i nova
// potvrda adrese za PIN traže lozinku vlastitog računa. Kad vrati true,
// odgovor je napisan.
func (h *UsersHandler) odbijenaLozinkaObrasca(w http.ResponseWriter, r *http.Request, perms *models.UserPermissions, userID uuid.UUID, iz izmjenaRacuna) bool {
	natrag := "/users/" + userID.String() + "/edit"
	if perms != nil && perms.User.ID == userID && iz.lozinka != "" {
		redirectWith(w, r, natrag, "error", "Svoju lozinku mijenjaš na profilu, uz trenutnu lozinku.")
		return true
	}
	return h.odbijenoBezLozinke(w, r, natrag, h.trazeLozinkuIzmjene(perms, userID, iz))
}

// HandleUpdateProfile omogućuje prijavljenom djelatniku izmjenu vlastitog profila sa bilo koje stranice sustava
func (h *UsersHandler) HandleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if perms == nil || perms.User.ID == uuid.Nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	returnURL := odjeljakProfila(povratnaAdresaProfila(r, "/"), "kontakti")

	req := service.UpdateUserRequest{
		ID:            perms.User.ID,
		Username:      perms.User.Username,
		FullName:      r.FormValue("full_name"),
		Title:         r.FormValue("title"),
		IsGlobalAdmin: perms.User.IsGlobalAdmin,
		OrgType:       perms.User.OrgType,
		OrgName:       perms.User.OrgName,
		Phone:         r.FormValue("phone"),
		MobilePhone:   r.FormValue("mobile_phone"),
		ShortPhone:    r.FormValue("short_phone"),
		ShortMobile:   r.FormValue("short_mobile"),
		Email:         r.FormValue("email"),
		IsActive:      perms.User.IsActive,
		// na adresu e-pošte ide PIN za prijavu izvana: mijenja se uz
		// trenutnu lozinku, samo na dopuštenu domenu i ne izvana
		TrenutnaLozinka: r.FormValue("trenutna_lozinka"),
		Izvana:          dolaziIzvana(r),
	}

	updated, err := h.azurirajUzLozinku(r.Context(), perms, req)
	if err != nil {
		redirectWith(w, r, returnURL, "error", porukaDjelatnika(err))
		return
	}

	if updated != nil {
		perms.User = *updated
	}
	redirectWith(w, r, returnURL, "success", "Tvoj profil je uspješno ažuriran")
}

// azurirajUzLozinku sprema izmjenu računa; kad je upisana trenutna lozinka
// (promjena vlastite adrese e-pošte), kriva se broji kao i pri promjeni
// lozinke, da obrazac ne postane proročište za pogađanje
func (h *UsersHandler) azurirajUzLozinku(ctx context.Context, perms *models.UserPermissions, req service.UpdateUserRequest) (*models.User, error) {
	if req.TrenutnaLozinka == "" || perms == nil || perms.User.ID != req.ID {
		return h.userService.UpdateUser(perms, req)
	}
	kljucevi := kljuceviLozinkeRacuna(ctx, perms.User.ID.String())
	if err := rezervirajPonovnuLozinku(kljucevi...); err != nil {
		return nil, err
	}
	u, err := h.userService.UpdateUser(perms, req)
	// točna lozinka briše brojač samo kad je doista provjerena (adresa se
	// mijenjala); inače bi spremanje bez promjene adrese brisalo krive upise,
	// pa se vraća samo rezervirani upis
	if err != nil || !strings.EqualFold(strings.TrimSpace(req.Email), strings.TrimSpace(perms.User.Email)) {
		ishodRezervacije(err, kljucevi...)
	} else {
		ponovnaLozinka.VratiSve(kljucevi...)
	}
	return u, err
}

// HandleAddDuty dodjeljuje dodatnu funkciju, zaduženje dionica ili privremenu
// ispomoć. Izvana dužnost uprave organizacije daje se uz lozinku vlastitog
// računa.
func (h *UsersHandler) HandleAddDuty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	userID, err := uuid.Parse(r.FormValue("user_id"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+korisnik", http.StatusSeeOther)
		return
	}

	req := dutyRequestFromForm(r, userID)
	if req.Role == "" {
		// obrazac kreće bez uloge (Odluke (30. 10. 2026.), 18)
		redirectWith(w, r, "/users/"+userID.String()+"/duties/new", "error", "Zaduženje nije dodano: odaberi ulogu.")
		return
	}
	if h.odbijenoBezLozinke(w, r, "/users/"+userID.String()+"/duties/new", upravaOrganizacije(req.Role)) {
		return
	}
	// primarnu dužnost i vlastiti naziv daje samo tko uređuje cijeli račun;
	// drugome se dužnost doda kao ispomoć, i to mu se kaže
	ispomoc := (req.IsPrimary || req.Title != "") && !h.userService.SmijeUredjivatiRacun(perms, userID)

	err = h.userService.AddDuty(perms, req)
	if err != nil {
		redirectWith(w, r, "/users/"+userID.String()+"/duties/new", "error", porukaDjelatnika(err))
		return
	}

	if ispomoc {
		redirectWith(w, r, "/users/"+userID.String(), "success", "Zaduženje je dodano pod nazivom uloge i nije primarno: primarno zaduženje i vlastiti naziv daje onaj tko uređuje cijeli račun (viša razina ili globalni administrator).")
		return
	}
	redirectWith(w, r, "/users/"+userID.String(), "success", "Zaduženje je dodano.")
}

// dutyRequestFromForm čita polja obrasca zaduženja, ista za novo i za izmjenu
func dutyRequestFromForm(r *http.Request, userID uuid.UUID) service.AddDutyRequest {
	var sectorPtr *string
	if v := r.FormValue("sector_id"); v != "" {
		sectorPtr = &v
	}
	var areaPtr *int
	if v, err := strconv.Atoi(r.FormValue("area_id")); err == nil && v > 0 {
		areaPtr = &v
	}
	return service.AddDutyRequest{
		UserID:       userID,
		Title:        strings.TrimSpace(r.FormValue("title")),
		Role:         models.Role(r.FormValue("role")),
		SectorID:     sectorPtr,
		AreaID:       areaPtr,
		SectionCodes: strings.TrimSpace(r.FormValue("section_codes")),
		IsPrimary:    r.FormValue("is_primary") == "1" || r.FormValue("is_primary") == "on",
		IsTemporary:  r.FormValue("is_temporary") == "1" || r.FormValue("is_temporary") == "on",
		Reason:       strings.TrimSpace(r.FormValue("reason")),
		ExpiresAt:    rokIzObrasca(r), // „Vrijedi zaključno s”: prestaje idući dan u 0 h
		// istek s obranom ima smisla samo uz privremenu; servis ga za stalnu briše
		IsticeSObranom: r.FormValue("istece_s_obranom") == "1" || r.FormValue("istece_s_obranom") == "on",
		TudjimOcima:    viewBanner(r).Viewing,
	}
}

// HandleUpdateDuty sprema izmjenu postojećeg zaduženja. Izvana dužnost
// uprave organizacije mijenja se uz lozinku vlastitog računa.
func (h *UsersHandler) HandleUpdateDuty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	dutyID, err := uuid.Parse(r.PathValue("duty"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+ID+zaduženja", http.StatusSeeOther)
		return
	}
	userID, err := uuid.Parse(r.FormValue("user_id"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+korisnik", http.StatusSeeOther)
		return
	}
	req := dutyRequestFromForm(r, userID)
	if req.Role == "" {
		redirectWith(w, r, "/users/duties/"+dutyID.String()+"/edit", "error", "Zaduženje nije izmijenjeno: odaberi ulogu.")
		return
	}
	if h.odbijenoBezLozinke(w, r, "/users/duties/"+dutyID.String()+"/edit", h.diraDuznostUprave(dutyID, req.Role)) {
		return
	}
	if err := h.userService.UpdateDuty(perms, dutyID, req); err != nil {
		redirectWith(w, r, "/users/duties/"+dutyID.String()+"/edit", "error", porukaDjelatnika(err))
		return
	}
	redirectWith(w, r, "/users/"+userID.String(), "success", "Zaduženje je izmijenjeno.")
}

// HandleRevokeDuty opoziva funkciju ili privremenu ispomoć. Izvana dužnost
// uprave organizacije opoziva se uz lozinku vlastitog računa.
func (h *UsersHandler) HandleRevokeDuty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	dutyID, err := uuid.Parse(r.FormValue("duty_id"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+ID+zaduženja", http.StatusSeeOther)
		return
	}

	back := "/users"
	if uid := strings.TrimSpace(r.FormValue("user_id")); uid != "" {
		back = "/users/" + uid
	}
	if h.odbijenoBezLozinke(w, r, back, h.diraDuznostUprave(dutyID, "")) {
		return
	}
	err = h.userService.RevokeDuty(perms, dutyID, viewBanner(r).Viewing)
	if err != nil {
		redirectWith(w, r, back, "error", porukaDjelatnika(err))
		return
	}

	redirectWith(w, r, back, "success", "Zaduženje je opozvano; u povijesti ostaje.")
}

// HandleGetAreasAPI vraća JSON listu branjenih područja
func (h *UsersHandler) HandleGetAreasAPI(w http.ResponseWriter, r *http.Request) {
	sectorID := r.URL.Query().Get("sector")
	areas, err := h.userService.ListAreas(sectorID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(areas)
}

// HandleDeleteUser briše profil djelatnika. Izvana račun s pravom
// globalnog administratora briše se uz lozinku vlastitog računa.
func (h *UsersHandler) HandleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Metoda nije dozvoljena", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}

	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	userID, err := uuid.Parse(r.FormValue("user_id"))
	if err != nil {
		http.Redirect(w, r, "/users?error=Neispravan+ID+korisnika", http.StatusSeeOther)
		return
	}

	if h.odbijenoBezLozinke(w, r, "/users/"+userID.String(), h.diraRacunUprave(userID)) {
		return
	}
	if err := h.userService.DeleteUser(perms, userID); err != nil {
		redirectWith(w, r, "/users/"+userID.String(), "error", porukaDjelatnika(err))
		return
	}

	http.Redirect(w, r, "/users?success=Profil+djelatnika+uspješno+obrisan", http.StatusSeeOther)
}

// porukaRacuna je poruka osobi kad se račun ne spremi. Prekratka lozinka
// kaže se cijelom rečenicom, bez tehničkog uvoda „neispravni podaci
// korisnika”.
func porukaRacuna(err error) string {
	if errors.Is(err, service.ErrKratkaLozinka) {
		return service.ErrKratkaLozinka.Error()
	}
	return porukaDjelatnika(err)
}

// uvodiGresaka su tehnički uvodi grešaka servisa koje osoba ne treba čitati
// ispred razloga
var uvodiGresaka = []string{
	service.ErrUnauthorized.Error() + ": ",
	service.ErrInvalidUserData.Error() + ": ",
}

// porukaDjelatnika je greška servisa kao rečenica za osobu: bez uvoda
// „nemate ovlasti za ovu radnju:”, velikim slovom i s točkom
func porukaDjelatnika(err error) string {
	poruka := err.Error()
	for _, uvod := range uvodiGresaka {
		poruka = strings.TrimPrefix(poruka, uvod)
	}
	if poruka == "" {
		return poruka
	}
	r, n := utf8.DecodeRuneInString(poruka)
	poruka = string(unicode.ToUpper(r)) + poruka[n:]
	if !strings.HasSuffix(poruka, ".") && !strings.HasSuffix(poruka, "!") && !strings.HasSuffix(poruka, "?") {
		poruka += "."
	}
	return poruka
}
