package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	geom "gocop/internal/geometrija"
	"gocop/internal/models"
	"gocop/internal/service"
)

type TerritoriesHandler struct {
	territoryService *service.TerritoryService
	karta            func() KartaPostavke
	tmpl             *template.Template // popis
	tmplCountyForm   *template.Template
	tmplMuniForm     *template.Template
	tmplMuniDetail   *template.Template
	tmplCounty       *template.Template
	userService      *service.UserService               // sektori i branjena područja za kartu
	sectionService   *service.SectionService            // broj dionica po području
	baza             func() string                      // put do baze čvora; granice su u podmapi geometrija uz nju
	zupanijeGranice  granicePredmemorija                // samo granice županija u memoriji, bez osobnih podataka
	opcineGranice    granicePredmemorija                // samo granice gradova i općina u memoriji
	citajGranice     func(sifra string) ([]byte, error) // zamjena u testu; nil koristi geom.Ucitaj
}

type granicePredmemorija struct {
	once sync.Once
	raw  []byte
	hash [32]byte
}

func (g *granicePredmemorija) ucitaj(citac func() ([]byte, error)) ([]byte, [32]byte) {
	g.once.Do(func() {
		if raw, err := citac(); err == nil && len(raw) > 0 {
			g.raw = raw
			g.hash = sha256.Sum256(raw)
		}
	})
	return g.raw, g.hash
}

func (h *TerritoriesHandler) SetKarta(f func() KartaPostavke) { h.karta = f }

func NewTerritoriesHandler(
	territoryService *service.TerritoryService,
	tmpl *template.Template,
) *TerritoriesHandler {
	return &TerritoriesHandler{
		territoryService: territoryService,
		tmpl:             tmpl,
	}
}

type TerritoriesPageData struct {
	CurrentUser      *models.User
	Permissions      *models.UserPermissions
	Counties         []models.County
	Municipalities   []models.Municipality
	SelectedCountyID int
	SelectedType     string
	SearchQuery      string
	ActiveTab        string
	TotalCounties    int
	TotalMunis       int
	TotalCities      int // gradova u cijeloj zemlji, ne samo u filtriranom popisu
	TotalOpcine      int
	TotalSettlements int
	BrojSluzbi       map[int]int // službe po županiji, za karticu
	SuccessMessage   string
	ErrorMessage     string
	ActiveNav        string
	Pager            Pager
	ViewAsBanner
	// Karta teritorijalnih jedinica
	ViewMode              string // "list" ili "map"
	MapURL                string // poveznica za prebacivanje na kartu
	ListURL               string // poveznica za prebacivanje na popis
	Karta                 KartaPostavke
	VodniSektori          []VodniSektorIzbor // sektori s branjenim područjima, za brzi izbor na karti
	CountiesGeoJSON       template.JS        // GeoJSON granica svih 21 županija
	CountiesGeoJSONURL    string             // URL za preuzimanje granica županija
	MunisGeoJSONURL       string             // URL za preuzimanje granica gradova i općina
	SettlementsGeoJSONURL string             // URL za preuzimanje granica naselja po županiji
}

// ShowTerritories prikazuje stranicu s popisom županija, gradova, općina i naselja
func (h *TerritoriesHandler) ShowTerritories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	viewMode := r.URL.Query().Get("view")
	if viewMode != "map" {
		viewMode = "list"
	}

	// Pripremi URL-ove za prebacivanje prikaza
	qMap := r.URL.Query()
	qMap.Set("view", "map")
	mapURL := "/territories?" + qMap.Encode()

	qList := r.URL.Query()
	qList.Set("view", "list")
	listURL := "/territories?" + qList.Encode()

	countyIDStr := r.URL.Query().Get("county_id")
	selectedCountyID, _ := strconv.Atoi(countyIDStr)
	selectedType := strings.ToUpper(r.URL.Query().Get("type"))
	searchQuery := r.URL.Query().Get("q")
	activeTab := r.URL.Query().Get("tab")
	if activeTab == "" {
		if selectedCountyID > 0 || selectedType != "" || searchQuery != "" {
			activeTab = "municipalities"
		} else {
			activeTab = "counties"
		}
	}

	counties, err := h.territoryService.ListCounties(ctx)
	if err != nil {
		http.Error(w, "Greška pri dohvatu županija: "+err.Error(), http.StatusInternalServerError)
		return
	}

	municipalities, err := h.territoryService.ListMunicipalities(ctx, selectedCountyID, selectedType, searchQuery)
	if err != nil {
		http.Error(w, "Greška pri dohvatu gradova/općina: "+err.Error(), http.StatusInternalServerError)
		return
	}

	totalCounties, totalMunis, totalSettlements, _ := h.territoryService.GetTerritoryCounts(ctx)

	// Gradovi se broje u cijeloj zemlji, ne u filtriranom popisu; općine su
	// ostatak jedinica lokalne samouprave.
	gradovi, _ := h.territoryService.ListMunicipalities(ctx, 0, "GRAD", "") // bez popisa kartica pokaže nulu
	totalCities := len(gradovi)

	page, pager := paginate(municipalities, r, registryPerPage)
	data := TerritoriesPageData{
		CurrentUser:           currUser,
		Permissions:           perms,
		Counties:              counties,
		VodniSektori:          h.vodniIzbor(),
		Municipalities:        page,
		Pager:                 pager,
		SelectedCountyID:      selectedCountyID,
		SelectedType:          selectedType,
		SearchQuery:           searchQuery,
		ActiveTab:             activeTab,
		TotalCounties:         totalCounties,
		TotalMunis:            totalMunis,
		TotalCities:           totalCities,
		TotalOpcine:           max(totalMunis-totalCities, 0),
		TotalSettlements:      totalSettlements,
		SuccessMessage:        r.URL.Query().Get("success"),
		ErrorMessage:          r.URL.Query().Get("error"),
		ActiveNav:             "territories",
		ViewAsBanner:          viewBanner(r),
		ViewMode:              viewMode,
		MapURL:                mapURL,
		ListURL:               listURL,
		CountiesGeoJSONURL:    "/territories/zupanije.geojson",
		MunisGeoJSONURL:       "/territories/opcine.geojson",
		SettlementsGeoJSONURL: "/territories/naselja.geojson?county_id=",
	}

	if h.karta != nil {
		data.Karta = h.karta()
	}

	// Ako je aktivan prikaz karte, učitaj GeoJSON granica županija za trenutni prikaz
	if viewMode == "map" {
		if raw := h.countiesGeoJSON(ctx); len(raw) > 0 {
			data.CountiesGeoJSON = template.JS(raw)
		}
	}

	data.BrojSluzbi = h.territoryService.BrojSluzbi(ctx)
	var buf bytes.Buffer
	if err := h.tmpl.Execute(&buf, data); err != nil {
		log.Printf("Greška renderiranja territories: %v", err)
		http.Error(w, "Greška renderiranja: "+err.Error(), http.StatusInternalServerError)
		return
	}
	buf.WriteTo(w)
}

func (h *TerritoriesHandler) ucitajGranice(sifra string) ([]byte, error) {
	if h.citajGranice != nil {
		return h.citajGranice(sifra)
	}
	return geom.Ucitaj("", sifra)
}

// Osobni podaci (župan, čelnik, njihova e-pošta i telefon) ne stoje u
// geometriji u repozitoriju niti u predmemoriji granica: granice se čitaju
// jednom, a podaci iz registra upisuju se u poligone pri svakom otvaranju.
func (h *TerritoriesHandler) dodaciZupanija(ctx context.Context) map[string]map[string]any {
	dodaci := map[string]map[string]any{}
	if h.territoryService == nil {
		return dodaci
	}
	if cs, err := h.territoryService.ListCounties(ctx); err == nil {
		for _, c := range cs {
			dodaci[strconv.Itoa(c.ID)] = map[string]any{"prefect": c.Prefect, "email": c.Email, "phone": c.Phone}
		}
	}
	return dodaci
}

func (h *TerritoriesHandler) dodaciOpcina(ctx context.Context) map[string]map[string]any {
	dodaci := map[string]map[string]any{}
	if h.territoryService == nil {
		return dodaci
	}
	if ms, err := h.territoryService.ListMunicipalities(ctx, 0, "", ""); err == nil {
		for _, m := range ms {
			dodaci[strconv.Itoa(m.ID)] = map[string]any{"head_name": m.HeadName, "email": m.Email, "phone": m.Phone}
		}
	}
	return dodaci
}

func (h *TerritoriesHandler) countiesGeoJSON(ctx context.Context) []byte {
	raw, _ := h.zupanijeGranice.ucitaj(func() ([]byte, error) { return h.ucitajGranice("zupanije") })
	if len(raw) == 0 {
		return nil
	}
	return dopuniGeoJSON(raw, h.dodaciZupanija(ctx))
}

func oznakaGeoJSON(graniceHash [32]byte, dodaci map[string]map[string]any, saGzip bool) string {
	h := sha256.New()
	h.Write(graniceHash[:])
	idovi := make([]string, 0, len(dodaci))
	for id := range dodaci {
		idovi = append(idovi, id)
	}
	sort.Strings(idovi)
	for _, id := range idovi {
		h.Write([]byte("\x00" + id + "\x00"))
		polja := dodaci[id]
		kljucevi := make([]string, 0, len(polja))
		for k := range polja {
			kljucevi = append(kljucevi, k)
		}
		sort.Strings(kljucevi)
		for _, k := range kljucevi {
			fmt.Fprintf(h, "%s=%v\x00", k, polja[k])
		}
	}
	oz := hex.EncodeToString(h.Sum(nil)[:16])
	if saGzip {
		oz += "-gz"
	}
	return `"` + oz + `"`
}

func odgovaraETag(header, etag string) bool {
	for _, dio := range strings.Split(header, ",") {
		s := strings.TrimSpace(dio)
		if s == "*" || s == etag || strings.TrimPrefix(s, "W/") == etag {
			return true
		}
	}
	return false
}

func posaljiGeoJSON(w http.ResponseWriter, r *http.Request, granice []byte, hash [32]byte, dodaci map[string]map[string]any, nedostupno string) {
	if len(granice) == 0 {
		http.Error(w, nedostupno, http.StatusNotFound)
		return
	}
	saGzip := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	etag := oznakaGeoJSON(hash, dodaci, saGzip)
	// nosi imena i kontakte iz registra: preglednik ga smije zadržati, ali svaki put pita za promjenu
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	w.Header().Set("Vary", "Accept-Encoding")
	if odgovaraETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	raw := dopuniGeoJSON(granice, dodaci)
	w.Header().Set("Content-Type", "application/geo+json; charset=utf-8")
	if saGzip {
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		if _, err := gw.Write(raw); err == nil && gw.Close() == nil {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(buf.Bytes())
			return
		}
	}
	_, _ = w.Write(raw)
}

// HandleGetCountiesGeoJSON vraća GeoJSON granica županija s podrškom za gzip i ETag
func (h *TerritoriesHandler) HandleGetCountiesGeoJSON(w http.ResponseWriter, r *http.Request) {
	granice, hash := h.zupanijeGranice.ucitaj(func() ([]byte, error) { return h.ucitajGranice("zupanije") })
	posaljiGeoJSON(w, r, granice, hash, h.dodaciZupanija(r.Context()), "Geometrija županija nije dostupna")
}

// HandleGetMunicipalitiesGeoJSON vraća GeoJSON granica gradova i općina s podrškom za gzip i ETag
func (h *TerritoriesHandler) HandleGetMunicipalitiesGeoJSON(w http.ResponseWriter, r *http.Request) {
	granice, hash := h.opcineGranice.ucitaj(func() ([]byte, error) { return h.ucitajGranice("opcine") })
	posaljiGeoJSON(w, r, granice, hash, h.dodaciOpcina(r.Context()), "Geometrija gradova i općina nije dostupna")
}

var (
	naseljaMu  sync.RWMutex
	naseljaRaw = make(map[int][]byte)
	naseljaGz  = make(map[int][]byte)
)

// HandleGetSettlementsGeoJSON vraća GeoJSON granica naselja za traženu županiju uz gzip kompresiju
func (h *TerritoriesHandler) HandleGetSettlementsGeoJSON(w http.ResponseWriter, r *http.Request) {
	countyIDStr := r.URL.Query().Get("county_id")
	countyID, err := strconv.Atoi(countyIDStr)
	if err != nil || countyID < 1 || countyID > 21 {
		http.Error(w, "Neispravan ID županije (očekuje se 1-21)", http.StatusBadRequest)
		return
	}

	naseljaMu.RLock()
	raw, okRaw := naseljaRaw[countyID]
	gz, _ := naseljaGz[countyID]
	naseljaMu.RUnlock()

	if !okRaw {
		paths := []string{
			filepath.Join(h.mapaGeometrije(), "naselja", fmt.Sprintf("zupanija_%d.geojson", countyID)),
			fmt.Sprintf("data/geometrija/naselja/zupanija_%d.geojson", countyID),
			fmt.Sprintf("../../data/geometrija/naselja/zupanija_%d.geojson", countyID),
			fmt.Sprintf("internal/geometrija/naselja/zupanija_%d.geojson", countyID),
			fmt.Sprintf("../geometrija/naselja/zupanija_%d.geojson", countyID),
		}
		var data []byte
		for _, p := range paths {
			if b, readErr := os.ReadFile(p); readErr == nil && len(b) > 0 {
				data = b
				break
			}
		}
		if len(data) == 0 {
			http.Error(w, fmt.Sprintf("Geometrija naselja za županiju %d nije pronađena", countyID), http.StatusNotFound)
			return
		}

		raw = data
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		if _, writeErr := gw.Write(data); writeErr == nil {
			if closeErr := gw.Close(); closeErr == nil {
				gz = buf.Bytes()
			}
		}

		naseljaMu.Lock()
		naseljaRaw[countyID] = raw
		naseljaGz[countyID] = gz
		naseljaMu.Unlock()
	}

	w.Header().Set("Content-Type", "application/geo+json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(gz)
		return
	}
	w.Write(raw)
}

// HandleGetCountiesAPI vraća JSON listu svih županija
func (h *TerritoriesHandler) HandleGetCountiesAPI(w http.ResponseWriter, r *http.Request) {
	counties, err := h.territoryService.ListCounties(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(counties)
}

type opcinaAPI struct {
	models.Municipality
	TypeLabel string `json:"type_label,omitempty"`
}

func opcineZaAPI(munis []models.Municipality) []opcinaAPI {
	out := make([]opcinaAPI, len(munis))
	for i, m := range munis {
		out[i] = opcinaAPI{Municipality: m, TypeLabel: models.MunicipalityTypeLabel(m.Type)}
	}
	return out
}

// HandleGetMunicipalitiesAPI vraća JSON listu gradova/općina za određenu županiju
func (h *TerritoriesHandler) HandleGetMunicipalitiesAPI(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("countyID")
	countyID, _ := strconv.Atoi(idStr)

	mType := r.URL.Query().Get("type")
	query := r.URL.Query().Get("q")

	munis, err := h.territoryService.ListMunicipalities(r.Context(), countyID, mType, query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, opcineZaAPI(munis))
}

// HandleGetSettlementsAPI vraća JSON listu naselja za određenu općinu ili grad
func (h *TerritoriesHandler) HandleGetSettlementsAPI(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("municipalityID")
	muniID, _ := strconv.Atoi(idStr)
	query := r.URL.Query().Get("q")

	settlements, err := h.territoryService.ListSettlements(r.Context(), muniID, 0, query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(settlements)
}

// HandleRazrijesiUgrozenoAPI uparuje zapis ugroženog područja iz dokumentacije
// s registrom, da se ne prepisuje rukom. Vraća i ono što nije upario, jer
// prešućeno naselje je gore od prijavljenog.
func (h *TerritoriesHandler) HandleRazrijesiUgrozenoAPI(w http.ResponseWriter, r *http.Request) {
	prijedlog, err := h.territoryService.RazrijesiUgrozeno(r.Context(), r.URL.Query().Get("tekst"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(prijedlog)
}

// HandleGetSectionTerritoriesAPI vraća sva ugrožena područja pridružena dionici
func (h *TerritoriesHandler) HandleGetSectionTerritoriesAPI(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code == "" {
		http.Error(w, "Šifra dionice je obavezna", http.StatusBadRequest)
		return
	}

	territories, err := h.territoryService.GetSectionTerritories(r.Context(), code)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	protectedArea := service.GenerateProtectedAreaText(territories)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":        true,
		"territories":    territories,
		"protected_area": protectedArea,
	})
}

// provjeriStanovnistvo javlja koja brojka županije, općine ili naselja nije
// broj. Površina županije je cijeli broj, a naselje je nema.
func provjeriStanovnistvo(r *http.Request, sto string, cijelaPovrsina bool) error {
	p := &provjeraBrojeva{}
	if cijelaPovrsina {
		p.cijeli("Površina (km²)", r.FormValue("area_sqkm"))
	} else {
		p.broj("Površina (km²)", r.FormValue("area_sqkm"))
	}
	p.cijeli("Stanovnika", r.FormValue("population"))
	return p.greska(sto)
}

// HandleCreateCounty stvara novu županiju
func (h *TerritoriesHandler) HandleCreateCounty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=counties&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	area := atoi(r.FormValue("area_sqkm"))
	pop := atoi(r.FormValue("population"))

	c := &models.County{
		Code:       strings.TrimSpace(r.FormValue("code")),
		Name:       strings.TrimSpace(r.FormValue("name")),
		Seat:       strings.TrimSpace(r.FormValue("seat")),
		Prefect:    strings.TrimSpace(r.FormValue("prefect")),
		AreaSqKm:   area,
		Population: pop,
		Email:      strings.TrimSpace(r.FormValue("email")),
		Phone:      strings.TrimSpace(r.FormValue("phone")),
		Website:    strings.TrimSpace(r.FormValue("website")),
	}

	err := provjeriStanovnistvo(r, "Županija nije spremljena", true)
	if err == nil {
		err = h.territoryService.CreateCounty(r.Context(), perms, c)
	}
	if err != nil {
		redirectWith(w, r, "/territories/counties/new", "error", err.Error())
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/territories?tab=counties&success=Uspješno+dodana+županija+%s", strings.ReplaceAll(c.Name, " ", "+")), http.StatusSeeOther)
}

// HandleUpdateCounty ažurira postojeću županiju
func (h *TerritoriesHandler) HandleUpdateCounty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=counties&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id, _ := strconv.Atoi(r.FormValue("id"))
	area := atoi(r.FormValue("area_sqkm"))
	pop := atoi(r.FormValue("population"))

	c := &models.County{
		ID:         id,
		Code:       strings.TrimSpace(r.FormValue("code")),
		Name:       strings.TrimSpace(r.FormValue("name")),
		Seat:       strings.TrimSpace(r.FormValue("seat")),
		Prefect:    strings.TrimSpace(r.FormValue("prefect")),
		AreaSqKm:   area,
		Population: pop,
		Email:      strings.TrimSpace(r.FormValue("email")),
		Phone:      strings.TrimSpace(r.FormValue("phone")),
		Website:    strings.TrimSpace(r.FormValue("website")),
	}

	err := provjeriStanovnistvo(r, "Županija nije spremljena", true)
	if err == nil {
		err = h.territoryService.UpdateCounty(r.Context(), perms, c)
	}
	if err != nil {
		redirectWith(w, r, fmt.Sprintf("/territories/counties/%d/edit", c.ID), "error", err.Error())
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/territories?tab=counties&success=Uspješno+ažurirana+županija+%s", strings.ReplaceAll(c.Name, " ", "+")), http.StatusSeeOther)
}

// HandleDeleteCounty briše županiju
func (h *TerritoriesHandler) HandleDeleteCounty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=counties&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id, _ := strconv.Atoi(r.FormValue("id"))

	if err := h.territoryService.DeleteCounty(r.Context(), perms, id); err != nil {
		http.Redirect(w, r, fmt.Sprintf("/territories?tab=counties&error=%s", strings.ReplaceAll(err.Error(), " ", "+")), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/territories?tab=counties&success=Županija+uspješno+obrisana", http.StatusSeeOther)
}

// HandleCreateMunicipality dodaje novi grad ili općinu
func (h *TerritoriesHandler) HandleCreateMunicipality(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=municipalities&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	countyID, _ := strconv.Atoi(r.FormValue("county_id"))
	area := atof(r.FormValue("area_sqkm"))
	pop := atoi(r.FormValue("population"))

	m := &models.Municipality{
		CountyID:   countyID,
		Name:       strings.TrimSpace(r.FormValue("name")),
		Type:       strings.ToUpper(strings.TrimSpace(r.FormValue("type"))),
		HeadTitle:  strings.TrimSpace(r.FormValue("head_title")),
		HeadName:   strings.TrimSpace(r.FormValue("head_name")),
		PostalCode: strings.TrimSpace(r.FormValue("postal_code")),
		AreaSqKm:   area,
		Population: pop,
		Email:      strings.TrimSpace(r.FormValue("email")),
		Phone:      strings.TrimSpace(r.FormValue("phone")),
		Website:    strings.TrimSpace(r.FormValue("website")),
	}

	err := provjeriStanovnistvo(r, "Grad ili općina nije spremljena", false)
	if err == nil {
		err = h.territoryService.CreateMunicipality(r.Context(), perms, m)
	}
	if err != nil {
		redirectWith(w, r, fmt.Sprintf("/territories/municipalities/new?county_id=%d", countyID), "error", err.Error())
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/territories?tab=municipalities&county_id=%d&success=Uspješno+dodan+%s", countyID, strings.ReplaceAll(m.Name, " ", "+")), http.StatusSeeOther)
}

// HandleUpdateMunicipality ažurira/preimenuje grad ili općinu
func (h *TerritoriesHandler) HandleUpdateMunicipality(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=municipalities&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id, _ := strconv.Atoi(r.FormValue("id"))
	countyID, _ := strconv.Atoi(r.FormValue("county_id"))
	area := atof(r.FormValue("area_sqkm"))
	pop := atoi(r.FormValue("population"))

	m := &models.Municipality{
		ID:         id,
		CountyID:   countyID,
		Name:       strings.TrimSpace(r.FormValue("name")),
		Type:       strings.ToUpper(strings.TrimSpace(r.FormValue("type"))),
		HeadTitle:  strings.TrimSpace(r.FormValue("head_title")),
		HeadName:   strings.TrimSpace(r.FormValue("head_name")),
		PostalCode: strings.TrimSpace(r.FormValue("postal_code")),
		AreaSqKm:   area,
		Population: pop,
		Email:      strings.TrimSpace(r.FormValue("email")),
		Phone:      strings.TrimSpace(r.FormValue("phone")),
		Website:    strings.TrimSpace(r.FormValue("website")),
	}

	err := provjeriStanovnistvo(r, "Grad ili općina nije spremljena", false)
	if err == nil {
		err = h.territoryService.UpdateMunicipality(r.Context(), perms, m)
	}
	if err != nil {
		redirectWith(w, r, fmt.Sprintf("/territories/municipalities/%d/edit", m.ID), "error", err.Error())
		return
	}
	redirectWith(w, r, fmt.Sprintf("/territories/municipalities/%d", m.ID), "success", "Izmjene su spremljene.")
}

// HandleDeleteMunicipality briše grad ili općinu
func (h *TerritoriesHandler) HandleDeleteMunicipality(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/territories?tab=municipalities&error=Neispravan+zahtjev", http.StatusSeeOther)
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id, _ := strconv.Atoi(r.FormValue("id"))
	countyID, _ := strconv.Atoi(r.FormValue("county_id"))

	if err := h.territoryService.DeleteMunicipality(r.Context(), perms, id); err != nil {
		http.Redirect(w, r, fmt.Sprintf("/territories?tab=municipalities&county_id=%d&error=%s", countyID, strings.ReplaceAll(err.Error(), " ", "+")), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/territories?tab=municipalities&county_id=%d&success=Uspješno+obrisano", countyID), http.StatusSeeOther)
}

// HandleCreateSettlementAPI stvara novo naselje (AJAX)
func (h *TerritoriesHandler) HandleCreateSettlementAPI(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)

	var req struct {
		MunicipalityID int    `json:"municipality_id"`
		CountyID       int    `json:"county_id"`
		Name           string `json:"name"`
		PostalCode     string `json:"postal_code"`
		Population     int    `json:"population"`
	}
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Neispravan JSON", http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Neispravan unos", http.StatusBadRequest)
			return
		}
		req.MunicipalityID, _ = strconv.Atoi(r.FormValue("municipality_id"))
		req.CountyID, _ = strconv.Atoi(r.FormValue("county_id"))
		req.Name = r.FormValue("name")
		req.PostalCode = r.FormValue("postal_code")
		req.Population = atoi(r.FormValue("population"))
	}

	s := &models.Settlement{
		MunicipalityID: req.MunicipalityID,
		CountyID:       req.CountyID,
		Name:           strings.TrimSpace(req.Name),
		PostalCode:     strings.TrimSpace(req.PostalCode),
		Population:     req.Population,
	}

	back := fmt.Sprintf("/territories/municipalities/%d", s.MunicipalityID)
	err := provjeriStanovnistvo(r, "Naselje nije spremljeno", false)
	if err == nil {
		err = h.territoryService.CreateSettlement(r.Context(), perms, s)
	}
	if err != nil {
		if wantsPage(r) {
			redirectWith(w, r, back, "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if wantsPage(r) {
		redirectWith(w, r, back, "success", "Naselje "+s.Name+" je dodano.")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":    true,
		"settlement": s,
	})
}

// HandleUpdateSettlementAPI preimenuje/ažurira naselje (AJAX)
func (h *TerritoriesHandler) HandleUpdateSettlementAPI(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)

	var req struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		PostalCode string `json:"postal_code"`
		Population int    `json:"population"`
	}
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Neispravan JSON", http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Neispravan unos", http.StatusBadRequest)
			return
		}
		req.ID, _ = strconv.Atoi(r.FormValue("id"))
		req.Name = r.FormValue("name")
		req.PostalCode = r.FormValue("postal_code")
		req.Population = atoi(r.FormValue("population"))
	}

	s := &models.Settlement{
		ID:         req.ID,
		Name:       strings.TrimSpace(req.Name),
		PostalCode: strings.TrimSpace(req.PostalCode),
		Population: req.Population,
	}

	err := provjeriStanovnistvo(r, "Naselje nije spremljeno", false)
	if err == nil {
		err = h.territoryService.UpdateSettlement(r.Context(), perms, s)
	}
	if err != nil {
		if wantsPage(r) {
			redirectWith(w, r, backToMunicipality(r), "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if wantsPage(r) {
		redirectWith(w, r, backToMunicipality(r), "success", "Naselje je spremljeno.")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
	})
}

// HandleDeleteSettlementAPI briše naselje (AJAX)
func (h *TerritoriesHandler) HandleDeleteSettlementAPI(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)

	var req struct {
		ID int `json:"id"`
	}
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Neispravan JSON", http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Neispravan unos", http.StatusBadRequest)
			return
		}
		req.ID, _ = strconv.Atoi(r.FormValue("id"))
	}

	if err := h.territoryService.DeleteSettlement(r.Context(), perms, req.ID); err != nil {
		if wantsPage(r) {
			redirectWith(w, r, backToMunicipality(r), "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if wantsPage(r) {
		redirectWith(w, r, backToMunicipality(r), "success", "Naselje je obrisano.")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
	})
}

// backToMunicipality vraća na stranicu grada ili općine iz koje je obrazac
// poslan; bez toga podatka natrag na popis
func backToMunicipality(r *http.Request) string {
	if id, _ := strconv.Atoi(r.FormValue("municipality_id")); id > 0 {
		// naselja se uređuju u obrascu grada ili općine
		return fmt.Sprintf("/territories/municipalities/%d/edit#naselja", id)
	}
	if p := sigurnaPovratnaAdresa(r, ""); strings.HasPrefix(p, "/territories/municipalities/") {
		return p
	}
	return "/territories?tab=municipalities"
}

// dopuniGeoJSON upisuje u svojstva svakog poligona dodatke po svojstvu "id";
// geometrija prolazi netaknuta. Kad dodataka nema ili se zbirka ne da
// pročitati, vraća izvornik.
func dopuniGeoJSON(raw []byte, dodaci map[string]map[string]any) []byte {
	if len(dodaci) == 0 {
		return raw
	}
	var zbirka map[string]json.RawMessage
	if json.Unmarshal(raw, &zbirka) != nil {
		return raw
	}
	var znacajke []struct {
		Type       string          `json:"type"`
		Properties map[string]any  `json:"properties"`
		Geometry   json.RawMessage `json:"geometry"`
	}
	if json.Unmarshal(zbirka["features"], &znacajke) != nil {
		return raw
	}
	for i := range znacajke {
		p := znacajke[i].Properties
		if p == nil {
			continue
		}
		for k, v := range dodaci[fmt.Sprint(p["id"])] {
			if str, ok := v.(string); ok && str == "" {
				continue
			}
			p[k] = v
		}
	}
	f, err := json.Marshal(znacajke)
	if err != nil {
		return raw
	}
	zbirka["features"] = f
	out, err := json.Marshal(zbirka)
	if err != nil {
		return raw
	}
	return out
}
