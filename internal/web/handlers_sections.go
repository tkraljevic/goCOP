package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/service"
)

type SectionItemView struct {
	models.Section
	CanEdit bool `json:"can_edit"`
}

type SectionsHandler struct {
	sectionService     *service.SectionService
	userService        *service.UserService
	stationService     *service.StationService
	territoryService   *service.TerritoryService
	structureService   *service.StructureService
	watercourseService *service.WatercourseService
	episodeService     *service.EpisodeService
	// stanjeObrane je stanje obrane dionice iz ovjerenih akata (i akti
	// koji još nisu stupili na snagu)
	stanjeObrane func(ctx context.Context, sektor, dionica string) (models.StanjeObrane, []models.Akt, error)
	// naloziNaDionici su nalozi izvođačima na dionici iz dnevnika A.02
	// (JournalService.NaloziNaDionici)
	naloziNaDionici func(ctx context.Context, perms *models.UserPermissions, dionica string) ([]models.NalogIzvodjacu, error)
	tmpl            *template.Template // popis
	tmplDetail      *template.Template // jedna dionica
	tmplForm        *template.Template // obrazac
	greske          dnevnikGresaka
}

func NewSectionsHandler(
	sectionService *service.SectionService,
	userService *service.UserService,
	tmpl *template.Template,
) *SectionsHandler {
	return &SectionsHandler{
		sectionService: sectionService,
		userService:    userService,
		tmpl:           tmpl,
	}
}

type SectionsPageData struct {
	CurrentUser      *models.User
	Permissions      *models.UserPermissions
	Sections         []SectionItemView
	Sectors          []models.Sector
	Areas            []models.Area
	SelectedSector   string
	SelectedArea     int
	SearchQuery      string
	CanCreateAny     bool
	SukobiDionica    []models.SukobNoveDionice // prikazane dionice koje je prije razmjene upisalo ili mijenjalo više računala
	SukobiNecitljivi bool
	CipoviSektora    []CipPopisa
	CipoviPodrucja   []CipPopisa // samo uz izabran sektor
	IzvozURL         string      // Excel po istim filtrima
	SuccessMessage   string
	ErrorMessage     string
	ActiveNav        string
	Pager            Pager
	ViewAsBanner
}

// ShowSections prikazuje registar štićenih dionica
func (h *SectionsHandler) ShowSections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	sectorFilter := strings.TrimSpace(r.URL.Query().Get("sector"))
	searchQuery := strings.TrimSpace(r.URL.Query().Get("q"))
	areaFilter, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("area")))

	rawSections, err := h.sectionService.ListSections(sectorFilter, areaFilter, searchQuery)
	if err != nil {
		http.Error(w, "Greška pri dohvatu dionica: "+err.Error(), http.StatusInternalServerError)
		return
	}

	var sections []SectionItemView
	for _, s := range rawSections {
		sections = append(sections, SectionItemView{Section: s, CanEdit: h.sectionService.CanEditSection(perms, &s)})
	}

	sectors, _ := h.userService.ListSectors()
	areas, _ := h.userService.ListAreas(sectorFilter)

	page, pager := paginate(sections, r, registryPerPage)
	data := SectionsPageData{
		CurrentUser: currUser, Permissions: perms, Sections: page, Pager: pager,
		Sectors: sectors, Areas: areas, SelectedSector: sectorFilter, SelectedArea: areaFilter, SearchQuery: searchQuery,
		CanCreateAny: perms.MijenjaRegistarIgdje(), SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "sections", ViewAsBanner: viewBanner(r),
	}
	izgledPopisaDionica(&data, r.URL.Query())
	h.ucitajSukobeDionica(ctx, perms, rawSections, &data)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "sections.html", data); err != nil {
		http.Error(w, "Greška pri renderiranju dionica: "+err.Error(), http.StatusInternalServerError)
	}
}

// ucitajSukobeDionica za upravu provjerava je li neka od prikazanih dionica
// upisana nezavisno na više računala prije razmjene.
func (h *SectionsHandler) ucitajSukobeDionica(ctx context.Context, perms *models.UserPermissions, dionice []models.Section, data *SectionsPageData) {
	if !perms.MijenjaRegistarIgdje() {
		return
	}
	sukobi, err := h.sectionService.SukobiNovihDionica(ctx)
	if err != nil {
		h.greske.zapisi(time.Now(), "dionice_sukobi", "dionice: provjera nezavisnih upisa: %v", err)
		data.SukobiNecitljivi = true
		return
	}
	data.SukobiDionica = h.filtrirajSukobeDionica(perms, dionice, sukobi)
}

// filtrirajSukobeDionica ostavlja samo prikazane dionice za čije područje
// osoba ima pravo upravljanja registrom.
func (h *SectionsHandler) filtrirajSukobeDionica(perms *models.UserPermissions, dionice []models.Section, sukobi []models.SukobNoveDionice) []models.SukobNoveDionice {
	if len(sukobi) == 0 {
		return nil
	}
	uSukobu := make(map[string]models.SukobNoveDionice, len(sukobi))
	for _, s := range sukobi {
		uSukobu[s.Code] = s
	}
	var out []models.SukobNoveDionice
	for _, d := range dionice {
		if s, ok := uSukobu[d.Code]; ok && h.sectionService.CanCreateSectionInArea(perms, d.SectorID, d.AreaID) {
			out = append(out, s)
		}
	}
	return out
}

// HandleGetSectionAPI vraća detaljne podatke pojedinačne dionice s osobljem kao JSON
func (h *SectionsHandler) HandleGetSectionAPI(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		code = strings.TrimSpace(r.URL.Query().Get("code"))
	}
	sec, err := h.sectionService.GetSectionWithDetails(code)
	if err != nil || sec == nil {
		http.Error(w, `{"error":"Dionica nije pronađena"}`, http.StatusNotFound)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	resp := struct {
		*models.Section
		CanEdit bool `json:"can_edit"`
	}{Section: sec, CanEdit: h.sectionService.CanEditSection(perms, sec)}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// sectionFromForm čita dionicu iz obrasca: zaglavlje iz polja, poddionice iz
// JSON-a koji obrazac slaže iz svojih redaka
func sectionFromForm(r *http.Request) (*models.Section, error) {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	sec := &models.Section{
		Code: strings.ToUpper(f("code")), Notes: f("notes"),
		Description: f("description"), DescriptionCustom: r.FormValue("description_custom") == "1",
		LengthKm: parseOptionalFloat(f("length_km")), EmbankmentKm: parseOptionalFloat(f("embankment_km")),
	}
	sec.AreaID, _ = strconv.Atoi(f("area_id"))
	sec.SectorID = strings.ToUpper(f("sector_id"))
	if raw := f("parts_json"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &sec.Parts); err != nil {
			return nil, err
		}
	}
	for i := range sec.Parts {
		p := &sec.Parts[i]
		p.Seq = i + 1
		p.Bank = strings.ToUpper(strings.TrimSpace(p.Bank))
		p.Extent = strings.TrimSpace(p.Extent)
		p.WatercourseCode = strings.TrimSpace(p.WatercourseCode)
		// Prazan redak nema što nositi. Popunjen redak bez naziva ostaje, pa ga
		// spremanje odbije uz objašnjenje, umjesto da nestane.
		objs := p.Objects[:0]
		for _, o := range p.Objects {
			o.Name = strings.TrimSpace(o.Name)
			if o.Name != "" || !prazanObjekt(o) {
				objs = append(objs, o)
			}
		}
		p.Objects = objs
		embs := p.Embankments[:0]
		for _, e := range p.Embankments {
			e.Name = strings.TrimSpace(e.Name)
			if e.Name != "" || !prazanNasip(e) {
				embs = append(embs, e)
			}
		}
		p.Embankments = embs
	}
	return sec, nil
}

// provjeriBrojeveDionice javlja koje duljine dionice nisu broj i koje
// stacionaže objekata nisu jasne. Zapisi koji na dionici već stoje se ne diraju.
func (h *SectionsHandler) provjeriBrojeveDionice(r *http.Request, sec *models.Section) error {
	p := &provjeraBrojeva{}
	p.broj("Ukupna duljina (km)", r.FormValue("length_km"))
	p.broj("Ukupno nasipa (km)", r.FormValue("embankment_km"))
	var zateceno map[string]bool
	for i, dio := range sec.Parts {
		for _, o := range dio.Objects {
			if _, _, nejasno := hydro.DvosmislenKm(o.StationingText); !nejasno {
				continue
			}
			if zateceno == nil {
				zateceno = h.stacionazeObjekata(sec.Code)
			}
			if !zateceno[bezOznakeKm(o.StationingText)] {
				p.stacionaza(fmt.Sprintf("Stacionaža, %d. poddionica, %s", i+1, o.Name), o.StationingText, "")
			}
		}
	}
	return p.greska("Dionica nije spremljena")
}

var reOznakaKm = regexp.MustCompile(`(?i)^\s*[rpkbn]?km\s*`)

// bezOznakeKm je zapis stacionaže bez vrste ispred broja: obrazac zapisu bez
// nje dopiše vrstu objekta, pa bi se inače netaknut zapis činio novim
func bezOznakeKm(s string) string {
	return strings.TrimSpace(reOznakaKm.ReplaceAllString(s, ""))
}

// stacionazeObjekata su zapisi stacionaže koji na spremljenoj dionici već stoje
func (h *SectionsHandler) stacionazeObjekata(code string) map[string]bool {
	out := map[string]bool{}
	sec, err := h.sectionService.GetSectionWithDetails(code)
	if err != nil || sec == nil {
		return out // nova dionica; grešku čitanja javi spremanje
	}
	for _, dio := range sec.Parts {
		for _, o := range dio.Objects {
			out[bezOznakeKm(o.StationingText)] = true
		}
	}
	return out
}

// prazanObjekt kaže da u retku objekta bez naziva nema ničega drugog
func prazanObjekt(o models.PartObject) bool {
	return o.StructureID == "" && o.WatercourseCode == "" && o.NewRecord == nil && o.OnEmbankment == "" &&
		o.Stationing == nil && strings.TrimSpace(o.StationingText) == ""
}

// prazanNasip kaže da u retku nasipa bez naziva nema ničega drugog
func prazanNasip(e models.PartEmbankment) bool {
	return e.StructureID == "" && !e.UgrozenoPoddionice && strings.TrimSpace(e.Data+e.ProtectedText) == "" &&
		!slices.ContainsFunc([]*float64{e.WaterFrom, e.WaterTo, e.EmbFrom, e.EmbTo, e.LengthKm}, func(km *float64) bool { return km != nil })
}

// porukaPreskocenihVoda dopunjuje poruku spremanja kad opis poddionice
// navodi vodu koje nema u registru, a osoba je ne smije dodati
func porukaPreskocenihVoda(osnova string, vode []string) string {
	if len(vode) == 0 {
		return osnova
	}
	if len(vode) == 1 {
		return osnova + " Voda " + vode[0] + " nije u registru i nije dodana, jer nove vode upisuje globalni administrator."
	}
	return osnova + " Vode " + strings.Join(vode, ", ") + " nisu u registru i nisu dodane, jer nove vode upisuje globalni administrator."
}

// HandleCreateSection kreira novu dionicu
func (h *SectionsHandler) HandleCreateSection(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sections/new", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	sec, err := sectionFromForm(r)
	if err != nil {
		redirectWith(w, r, "/sections/new", "error", "Poddionice nisu čitljive: "+err.Error())
		return
	}
	if err := h.provjeriBrojeveDionice(r, sec); err != nil {
		redirectWith(w, r, "/sections/new?area="+strconv.Itoa(sec.AreaID), "error", err.Error())
		return
	}
	preskocene, err := h.sectionService.SaveSection(r.Context(), perms, sec, true)
	if err != nil {
		redirectWith(w, r, "/sections/new?area="+strconv.Itoa(sec.AreaID), "error", err.Error())
		return
	}
	// Dionice se unose u nizu — sektor B ima 65 u pet područja — pa se poslije
	// upisa nudi povratak na prazan obrazac istog područja, s predloženom
	// sljedećom šifrom. Bez toga je svaka dionica dva klika i jedan izbor
	// područja dalje nego što treba.
	if r.FormValue("dalje") != "" {
		redirectWith(w, r, "/sections/new?area="+strconv.Itoa(sec.AreaID), "success",
			porukaPreskocenihVoda("Dionica "+sec.Code+" je upisana. Na redu je sljedeća.", preskocene))
		return
	}
	redirectWith(w, r, "/sections/"+sec.Code, "success", porukaPreskocenihVoda("Dionica "+sec.Code+" je upisana.", preskocene))
}

// HandleUpdateSection ažurira postojeću dionicu
func (h *SectionsHandler) HandleUpdateSection(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sections", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	sec, err := sectionFromForm(r)
	if err != nil {
		redirectWith(w, r, "/sections", "error", "Poddionice nisu čitljive: "+err.Error())
		return
	}
	if err := h.provjeriBrojeveDionice(r, sec); err != nil {
		redirectWith(w, r, "/sections/"+sec.Code+"/edit", "error", err.Error())
		return
	}
	preskocene, err := h.sectionService.SaveSection(r.Context(), perms, sec, false)
	if err != nil {
		redirectWith(w, r, "/sections/"+sec.Code+"/edit", "error", err.Error())
		return
	}
	redirectWith(w, r, "/sections/"+sec.Code, "success", porukaPreskocenihVoda("Izmjene su spremljene.", preskocene))
}
