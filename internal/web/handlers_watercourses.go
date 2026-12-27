package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"html/template"
	"net/http"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

type WatercoursesHandler struct {
	watercourseService *service.WatercourseService
	sectionService     *service.SectionService
	stationService     *service.StationService
	maintenanceService *service.MaintenanceService
	tmpl               *template.Template // popis
	tmplDetail         *template.Template // jedna voda
	tmplForm           *template.Template // obrazac
	karta              func() KartaPostavke
}

func NewWatercoursesHandler(
	watercourseService *service.WatercourseService,
	sectionService *service.SectionService,
	tmpl *template.Template,
) *WatercoursesHandler {
	return &WatercoursesHandler{
		watercourseService: watercourseService,
		sectionService:     sectionService,
		tmpl:               tmpl,
	}
}

// SetKarta daje rukovatelju izvor pločica za kartu.
func (h *WatercoursesHandler) SetKarta(f func() KartaPostavke) {
	h.karta = f
}

type WatercoursesPageData struct {
	CurrentUser      *models.User
	Permissions      *models.UserPermissions
	Watercourses     []models.Watercourse
	Categories       []string
	SearchQuery      string
	SelectedCategory string
	OnlyUsed         bool
	Total            int
	FirstOrder       int
	Used             int
	UnlinkedSections int
	UnlinkedStations int
	SuccessMessage   string
	ErrorMessage     string
	ActiveNav        string
	Pager            Pager
	ViewAsBanner
	// CipoviUpotrebe su Sve i „S dionicom ili postajom”
	CipoviUpotrebe []CipPopisa
	// VodePoSifri služi prikazu imena umjesto šifre u stupcu „Ulijeva se u”.
	VodePoSifri map[string]models.Watercourse
}

// NazivUtoka vraća ime vode za prikaz u stupcu „Ulijeva se u”: šifru poznate
// vode prevodi u njezino ime, a nepoznatu vrijednost vraća kakva jest.
func (d WatercoursesPageData) NazivUtoka(utok string) string {
	return nazivUtoka(utok, d.VodePoSifri)
}

// vodeZaUtoke gradi indeks svih vodotoka po šifri; kad popis nije filtriran
// ponovno koristi već pročitane vode.
func (h *WatercoursesHandler) vodeZaUtoke(ctx context.Context, prikazane []models.Watercourse, d WatercoursesPageData) map[string]models.Watercourse {
	if d.SearchQuery != "" || d.SelectedCategory != "" || d.OnlyUsed {
		if sve, err := h.watercourseService.ListWatercourses(ctx, "", "", false); err == nil {
			return vodePoSifri(sve)
		}
	}
	return vodePoSifri(prikazane)
}

// ShowWatercourses prikazuje registar vodnih tijela
func (h *WatercoursesHandler) ShowWatercourses(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	data := WatercoursesPageData{
		CurrentUser:      currUser,
		Permissions:      perms,
		SearchQuery:      strings.TrimSpace(r.URL.Query().Get("q")),
		SelectedCategory: strings.TrimSpace(r.URL.Query().Get("category")),
		OnlyUsed:         r.URL.Query().Get("used") == "1",
		SuccessMessage:   r.URL.Query().Get("success"),
		ErrorMessage:     r.URL.Query().Get("error"),
		ActiveNav:        "watercourses",
		ViewAsBanner:     viewBanner(r),
	}

	waters, err := h.watercourseService.ListWatercourses(ctx, data.SearchQuery, data.SelectedCategory, data.OnlyUsed)
	if err != nil {
		data.ErrorMessage = err.Error()
	}
	for _, w := range waters {
		if w.IsFirstOrder() {
			data.FirstOrder++
		}
	}
	data.Watercourses, data.Pager = paginate(waters, r, registryPerPage)
	data.VodePoSifri = h.vodeZaUtoke(ctx, waters, data)
	if cats, err := h.watercourseService.ListCategories(ctx); err == nil {
		data.Categories = cats
	}
	if total, used, us, st, err := h.watercourseService.Counts(ctx); err == nil {
		data.Total, data.Used, data.UnlinkedSections, data.UnlinkedStations = total, used, us, st
	}
	izgledPopisaVoda(&data, r.URL.Query())

	if err := h.tmpl.ExecuteTemplate(w, "watercourses.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleListWatercoursesAPI vraća registar vodnih tijela u JSON obliku
func (h *WatercoursesHandler) HandleListWatercoursesAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	waters, err := h.watercourseService.ListWatercourses(ctx,
		strings.TrimSpace(r.URL.Query().Get("q")),
		strings.TrimSpace(r.URL.Query().Get("category")),
		r.URL.Query().Get("used") == "1",
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "watercourses": waters})
}

// watercourseForm su podaci obrasca za unos i izmjenu vodnog tijela
type watercourseForm struct {
	Code         string `json:"code"`
	OfficialName string `json:"official_name"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Category     string `json:"category"`
	Subcategory  string `json:"subcategory"`
	Red          string `json:"red"`
	WikiSlug     string `json:"wiki_slug"`
	LengthKm     string `json:"length_km"`
	BasinKm2     string `json:"basin_km2"`
	AvgFlowM3S   string `json:"avg_flow_m3s"`
	Source       string `json:"source"`
	Mouth        string `json:"mouth"`
	FlowsInto    string `json:"flows_into"`
	Notes        string `json:"notes"`

	// Letve iz obrasca: dodatne s drugih voda (JSON popis identiteta) i letve
	// bez vode koje se vežu na ovu. Nil znači da obrazac letve ne šalje, pa
	// postojeće ostaju.
	ExtraStations *string `json:"extra_station_ids,omitempty"`
	LinkStations  *string `json:"link_station_ids,omitempty"`
	// NapomenaToka je tekst uz crtu toka na karti; nil znači da ga obrazac ne šalje
	NapomenaToka *string `json:"napomena_toka,omitempty"`

	nijeUcitana bool // popis je stigao prazan (errStranicaNijeUcitana)
}

func (f watercourseForm) toWatercourse() models.Watercourse {
	return models.Watercourse{
		Code:         strings.TrimSpace(f.Code),
		OfficialName: strings.TrimSpace(f.OfficialName),
		Name:         strings.TrimSpace(f.Name),
		Kind:         strings.TrimSpace(f.Kind),
		Category:     strings.TrimSpace(f.Category),
		Subcategory:  strings.TrimSpace(f.Subcategory),
		Red:          strings.TrimSpace(f.Red),
		WikiSlug:     models.WikiNaslov(f.WikiSlug),
		LengthKm:     parseOptionalFloat(f.LengthKm),
		BasinKm2:     parseOptionalFloat(f.BasinKm2),
		AvgFlowM3S:   parseOptionalFloat(f.AvgFlowM3S),
		Source:       strings.TrimSpace(f.Source),
		Mouth:        strings.TrimSpace(f.Mouth),
		FlowsInto:    strings.TrimSpace(f.FlowsInto),
		Notes:        strings.TrimSpace(f.Notes),
	}
}

// provjeriBrojeve javlja koja su polja vode popunjena, a nisu broj. usce je
// spremljeni opis ušća, prazan za novu vodu.
func (f watercourseForm) provjeriBrojeve(usce string) error {
	if f.nijeUcitana {
		return errStranicaNijeUcitana
	}
	p := &provjeraBrojeva{}
	p.broj("Duljina (km)", f.LengthKm)
	p.broj("Površina sliva (km²)", f.BasinKm2)
	p.broj("Prosječni protok (m³/s)", f.AvgFlowM3S)
	p.stacionaza("Ušće", f.Mouth, usce)
	return p.greska("Voda nije spremljena")
}

func decodeWatercourseForm(r *http.Request) (watercourseForm, error) {
	var form watercourseForm

	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
			return form, errBadJSON(err)
		}
		return form, nil
	}

	if err := r.ParseForm(); err != nil {
		return form, err
	}
	form.nijeUcitana = prazanPopis(r.Form, "extra_station_ids", "link_station_ids")
	form.Code = r.FormValue("code")
	form.OfficialName = r.FormValue("official_name")
	form.Name = r.FormValue("name")
	form.Kind = r.FormValue("kind")
	form.Red, form.Category = models.RazdvojiIzborReda(r.FormValue("red"))
	form.Subcategory = r.FormValue("subcategory")
	form.WikiSlug = r.FormValue("wiki_slug")
	form.LengthKm = r.FormValue("length_km")
	form.BasinKm2 = r.FormValue("basin_km2")
	form.AvgFlowM3S = r.FormValue("avg_flow_m3s")
	form.Source = r.FormValue("source")
	form.Mouth = r.FormValue("mouth")
	form.FlowsInto = r.FormValue("flows_into")
	form.Notes = r.FormValue("notes")
	if _, ok := r.Form["extra_station_ids"]; ok {
		v := r.FormValue("extra_station_ids")
		form.ExtraStations = &v
	}
	if _, ok := r.Form["napomena_toka"]; ok {
		v := strings.Join(strings.Fields(r.FormValue("napomena_toka")), " ")
		form.NapomenaToka = &v
	}
	if _, ok := r.Form["link_station_ids"]; ok {
		v := r.FormValue("link_station_ids")
		form.LinkStations = &v
	}
	return form, nil
}

// HandleCreateWatercourseAPI upisuje novo vodno tijelo u registar
func (h *WatercoursesHandler) HandleCreateWatercourseAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	form, err := decodeWatercourseForm(r)
	if err != nil {
		odgovorNeispravnogObrasca(w, r, err, "/watercourses/new")
		return
	}

	water := form.toWatercourse()
	err = form.provjeriBrojeve("")
	if err == nil {
		err = h.watercourseService.CreateWatercourse(ctx, perms, &water)
	}
	if err != nil {
		if wantsPage(r) {
			redirectWith(w, r, "/watercourses/new", "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if wantsPage(r) {
		redirectWith(w, r, "/watercourses/"+water.Code, "success", "Vodno tijelo je upisano u registar.")
		return
	}
	writeJSON(w, map[string]any{"success": true, "watercourse": water})
}

// HandleUpdateWatercourseAPI mijenja podatke vodnog tijela
func (h *WatercoursesHandler) HandleUpdateWatercourseAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	form, err := decodeWatercourseForm(r)
	if err != nil {
		odgovorNeispravnogObrasca(w, r, err, "/watercourses")
		return
	}
	code := strings.TrimSpace(form.Code)
	if code == "" {
		odgovorNeispravnogObrasca(w, r, errors.New("Šifra vodnog tijela je obavezna"), "/watercourses")
		return
	}

	water, zaVezati, err := h.pripremiIzmjenuVode(ctx, form, code)
	if err != nil {
		odbijUnos(w, r, "/watercourses/"+code+"/edit", err)
		return
	}
	if err := h.watercourseService.UpdateWatercourse(ctx, perms, &water); err != nil {
		odbijUnos(w, r, "/watercourses/"+water.Code+"/edit", err)
		return
	}
	if err := h.vezeLetve(ctx, perms, water, zaVezati); err != nil {
		// voda je spremljena, pa se ne vraća na obrazac nego na njezinu karticu
		odbijUnos(w, r, "/watercourses/"+water.Code, err)
		return
	}

	if wantsPage(r) {
		redirectWith(w, r, "/watercourses/"+water.Code, "success", "Izmjene su spremljene.")
		return
	}
	writeJSON(w, map[string]any{"success": true, "watercourse": water})
}

// pripremiIzmjenuVode čita postojeću vodu, provjerava brojeve obrasca i čuva
// polja koja obrazac ne šalje (tok, dodatne letve, podrijetlo i izvedeni red).
// Kad se postojeća voda ne da pročitati ili ne postoji, ništa se ne sprema.
func (h *WatercoursesHandler) pripremiIzmjenuVode(ctx context.Context, form watercourseForm, code string) (models.Watercourse, []string, error) {
	existing, err := h.watercourseService.GetWatercourse(ctx, code)
	if err != nil {
		return models.Watercourse{}, nil, fmt.Errorf("postojeći podaci vode nisu se dali pročitati; pokušaj ponovno: %w", err)
	}
	usce := ""
	if existing != nil {
		usce = existing.Mouth
	}
	if err := form.provjeriBrojeve(usce); err != nil {
		return models.Watercourse{}, nil, err
	}
	if existing == nil {
		return models.Watercourse{}, nil, fmt.Errorf("vodno tijelo nije pronađeno")
	}
	water := form.toWatercourse()
	water.Origin = existing.Origin
	water.Geometry = existing.Geometry
	water.ExtraStationIDs = existing.ExtraStationIDs
	water.Red = redIzObrasca(*existing, water)
	zaVezati, err := form.dopuniVodu(&water)
	return water, zaVezati, err
}

// dopuniVodu upisuje u vodu dodatne letve i napomenu toka kad ih obrazac
// šalje, i vraća letve koje poslije spremanja treba vezati na nju
func (f watercourseForm) dopuniVodu(water *models.Watercourse) ([]string, error) {
	if f.ExtraStations != nil {
		ids, err := popisLetvi(*f.ExtraStations)
		if err != nil {
			return nil, err
		}
		water.ExtraStationIDs = ids
	}
	if f.NapomenaToka != nil && napomenaTokaUredljiva(*water) && *f.NapomenaToka != service.NapomenaToka(water.Geometry) {
		g, err := service.SNapomenomToka(water.Geometry, *f.NapomenaToka)
		if err != nil {
			return nil, err
		}
		water.Geometry = g
	}
	if f.LinkStations == nil {
		return nil, nil
	}
	return popisLetvi(*f.LinkStations)
}

// redIzObrasca je red koji se sprema iz obrasca. Zapis bez upisanog reda
// obrascu pokazuje red izveden iz kategorije ili skupine (RedZaObrazac). Kad
// se taj red vrati nepromijenjen, ostaje neupisan: inače bi samo spremanje
// drugog polja promijenilo kategoriju na stranici vode („kanal I. reda”
// postane „voda I. reda”).
func redIzObrasca(prije, poslano models.Watercourse) string {
	if prije.Red == "" && poslano.Category == prije.Category && poslano.Red == prije.RedZaObrazac() {
		return ""
	}
	return poslano.Red
}

// popisLetvi čita JSON popis identiteta letvi iz obrasca
func popisLetvi(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("popis letvi nije ispravan")
	}
	var out []string
	vidjeno := map[string]bool{}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return nil, fmt.Errorf("letva %q ne postoji", id)
		}
		if !vidjeno[id] {
			vidjeno[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// vezeLetve veže letve bez vode na ovu vodu, koja je već spremljena. Letva
// koja se ne da vezati ne zaustavlja ostale, a poruka kaže koje nisu vezane.
func (h *WatercoursesHandler) vezeLetve(ctx context.Context, perms *models.UserPermissions, water models.Watercourse, ids []string) error {
	if h.stationService == nil {
		return nil
	}
	var nisu []string
	for _, id := range ids {
		if err := h.vezeLetvu(ctx, perms, water, id); err != nil {
			nisu = append(nisu, err.Error())
		}
	}
	if len(nisu) == 0 {
		return nil
	}
	poruka := "Izmjene vode su spremljene, ali "
	if vezano := len(ids) - len(nisu); vezano > 0 {
		poruka = fmt.Sprintf("Izmjene vode su spremljene i na nju %s %d %s, ali ", models.UzBrojHR(vezano, "je vezana", "su vezane", "je vezano"), vezano, models.UzBrojHR(vezano, "letva", "letve", "letava"))
	}
	koje := "ove letve nisu vezane: "
	if len(nisu) == 1 {
		koje = "ova letva nije vezana: "
	}
	return errors.New(poruka + koje + strings.Join(nisu, "; ") + ".")
}

// vezeLetvu veže jednu letvu — potvrda operatera. Letva koja već ima drugu
// vodu ovdje se ne premješta; ona ide među dodatne letve.
func (h *WatercoursesHandler) vezeLetvu(ctx context.Context, perms *models.UserPermissions, water models.Watercourse, id string) error {
	s, err := h.stationService.GetStation(ctx, uuid.MustParse(id))
	if err != nil || s == nil {
		return errors.New("jedna izabrana letva (program je ne može pročitati ili je više nema u registru)")
	}
	if s.WatercourseCode == water.Code {
		return nil
	}
	if s.WatercourseCode != "" {
		return fmt.Errorf("%s (već stoji na drugoj vodi; u izmjeni vode dodaj je ponovno)", s.Name)
	}
	s.Watercourse, s.WatercourseCode = water.Name, water.Code
	if err := h.stationService.UpdateStation(ctx, perms, s); err != nil {
		return fmt.Errorf("%s – %w. Ispravi podatke te letve, pa je u izmjeni vode dodaj ponovno", s.Name, err)
	}
	return nil
}

type watercourseGeometryForm struct {
	Code    string `json:"code"`
	GeoJSON string `json:"geojson"`
	// SamoCrte šalje alat karte: od toka se uzimaju samo crte, a točke uz
	// tok (stacionaža) ostaju iz spremljenog zapisa
	SamoCrte bool `json:"samo_crte"`
}

// HandleUpdateWatercourseGeometryAPI sprema ažurirani GeoJSON toka rijeke
func (h *WatercoursesHandler) HandleUpdateWatercourseGeometryAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	// geometrija se upisuje samo JSON-om iz skripte stranice: običan obrazac
	// može poslati i tuđa stranica, a geometrija se prikazuje na karti
	var req watercourseGeometryForm
	if !jsonTijelo(r) {
		http.Error(w, "Geometrija se šalje kao JSON (Content-Type: application/json)", http.StatusUnsupportedMediaType)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Neispravan JSON format", http.StatusBadRequest)
		return
	}

	req.Code = strings.TrimSpace(req.Code)
	if req.Code == "" {
		http.Error(w, "Šifra vodnog tijela je obavezna", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.GeoJSON) == "" {
		http.Error(w, "GeoJSON geometrija je obavezna", http.StatusBadRequest)
		return
	}

	// Provjera ispravnosti JSON formata
	var js json.RawMessage
	if err := json.Unmarshal([]byte(req.GeoJSON), &js); err != nil {
		http.Error(w, "Neispravan GeoJSON sadržaj", http.StatusBadRequest)
		return
	}

	spremi := h.watercourseService.SetWatercourseGeometry
	if req.SamoCrte {
		spremi = h.watercourseService.SetWatercourseLines
	}
	if err := spremi(ctx, perms, req.Code, req.GeoJSON); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	writeJSON(w, map[string]any{"success": true, "message": "Geometrija toka vodotoka je uspješno spremljena."})
}

// HandleDeleteWatercourseAPI briše vodno tijelo koje nije u upotrebi
func (h *WatercoursesHandler) HandleDeleteWatercourseAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	form, err := decodeWatercourseForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	code := strings.TrimSpace(form.Code)
	if err := h.watercourseService.DeleteWatercourse(ctx, perms, code); err != nil {
		if wantsPage(r) {
			redirectWith(w, r, "/watercourses/"+code, "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if wantsPage(r) {
		redirectWith(w, r, "/watercourses", "success", "Vodno tijelo je obrisano iz registra; zapis ostaje u povijesti.")
		return
	}
	writeJSON(w, map[string]any{"success": true})
}

// HandleAssignStationWatercourseAPI pridružuje vodno tijelo vodomjernoj postaji
func (h *WatercoursesHandler) HandleAssignStationWatercourseAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	var req struct {
		StationID       string `json:"station_id"`
		WatercourseCode string `json:"watercourse_code"`
	}

	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, errBadJSON(err).Error(), http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req.StationID = r.FormValue("station_id")
		req.WatercourseCode = r.FormValue("watercourse_code")
	}

	if strings.TrimSpace(req.StationID) == "" {
		http.Error(w, "Identifikator letve je obavezan", http.StatusBadRequest)
		return
	}

	if err := h.watercourseService.SetStationWatercourse(ctx, perms,
		strings.TrimSpace(req.StationID), strings.TrimSpace(req.WatercourseCode)); err != nil {
		odbijIzmjenuPostaje(w, r, "/stations/"+strings.TrimSpace(req.StationID), err)
		return
	}

	if wantsPage(r) {
		redirectWith(w, r, "/stations/"+strings.TrimSpace(req.StationID), "success", "Vodotok letve je spremljen.")
		return
	}
	writeJSON(w, map[string]any{"success": true})
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(payload)
}
