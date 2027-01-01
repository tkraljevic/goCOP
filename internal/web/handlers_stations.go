package web

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/hidroview"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/service"
)

type StationsHandler struct {
	stationService     *service.StationService
	sectionService     *service.SectionService
	watercourseService *service.WatercourseService
	episodeService     *service.EpisodeService
	readingService     *service.ReadingService
	provjera           func() *service.ProvjeraKvara
	uStablu            func(letva string) bool // drži li čvor izvorne datoteke letve
	arhiva             func() *repository.ArhivaRepository
	ispravci           func() *repository.IspravakRepository
	biljeske           func() *repository.BiljeskaRepository
	arhivaPutFn        func() string
	cvorFn             func() string
	javni              func() *javnivodostaji.Uvoznik
	hidroviewRacuni    func() *repository.HidroViewRepository
	hidroviewKljuc     func() []byte
	paketiDirFn        func() string
	ugradi             func(*arhiva.Sadrzaj) error
	potpisnik          func(ctx context.Context, izdao string, javni ed25519.PublicKey) (peers.Potpisnik, error)
	tmplPaket          *template.Template
	karta              func() KartaPostavke
	sektor             func(ctx context.Context, id string) *models.Sector
	tmpl               *template.Template // popis
	tmplDetail         *template.Template // jedna postaja
	tmplHistorijat     *template.Template // povijest jedne postaje
	tmplHistObrazac    *template.Template // obrazac povijesnih podataka
	tmplForm           *template.Template // obrazac
	valovi             *valoviPamcenje    // izračunati valovi obrane, po letvi

	// sektori i područja iz registra, za praćenje letve i jutarnje vodostaje
	ustroj   func() ([]models.Sector, []models.Area)
	jutarnji jutarnjiVeze // izvoz jutarnjih vodostaja
}

func NewStationsHandler(stationService *service.StationService, tmpl *template.Template) *StationsHandler {
	return &StationsHandler{
		valovi:         novoValoviPamcenje(),
		stationService: stationService,
		tmpl:           tmpl,
	}
}

// SetProvjeraKvara daje karti letava provjeru kvara mjernog uređaja.
func (h *StationsHandler) SetProvjeraKvara(f func() *service.ProvjeraKvara) { h.provjera = f }

// provjeraKvara vraća provjeru kvara mjernog uređaja ili nil kad nije spojena.
func (h *StationsHandler) provjeraKvara() *service.ProvjeraKvara {
	if h.provjera == nil {
		return nil
	}
	return h.provjera()
}

type StationsPageData struct {
	CurrentUser        *models.User
	Permissions        *models.UserPermissions
	Stations           []models.Station
	Watercourses       []string
	Countries          []string
	SearchQuery        string
	SelectedRiver      string
	SelectedCountry    string
	OnlyNeedsReview    bool
	TotalStations      int
	NeedsReview        int
	SectionLinks       int
	WithoutWatercourse int
	SuccessMessage     string
	ErrorMessage       string
	ActiveNav          string
	Pager              Pager
	ViewAsBanner

	ViewMode         string        // "list" ili "map"
	MapURL           string        // poveznica na kartu s istim filtrima
	ListURL          string        // poveznica na popis s istim filtrima
	Karta            KartaPostavke // izvor pločica
	AllRiversJSON    template.JS   // FeatureCollection svih rijeka s tokom i rkm točkama
	MapStationsJSON  template.JS   // filtrirane postaje s koordinatama i pragovima
	MapStationsCount int           // broj postaja s koordinatama na karti

	CipoviPregleda []CipPopisa // Sve i Čeka pregled
	KartaURL       string      // glavna Karta zumirana na letve ove stranice

	Jutarnji ObrazacJutra // izbori za Excel s jutarnjim vodostajima
}

// StationMapItem predstavlja vodomjernu postaju na karti postaja
type StationMapItem struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Watercourse string   `json:"watercourse"`
	Stationing  string   `json:"stationing"`
	Country     string   `json:"country"`
	Lat         *float64 `json:"lat"`
	Lon         *float64 `json:"lon"`
	DetailURL   string   `json:"detail_url"`
	Prep        string   `json:"prep"`
	Regular     string   `json:"regular"`
	Emergency   string   `json:"emergency"`
	State       string   `json:"state"`
	NeedsReview bool     `json:"needs_review"`
	LatestLevel string   `json:"latest_level,omitempty"` // npr. "+412 cm"
	LatestFlow  string   `json:"latest_flow,omitempty"`
	LatestTime  string   `json:"latest_time,omitempty"`  // npr. "21.09. 13:00"
	LatestFault string   `json:"latest_fault,omitempty"` // npr. "Mjerni uređaj je u kvaru."
}

// zadnjeNaKarti je zadnje operativno očitanje letve za kartu; kad mu
// vodostaj ne ide u račun (procjena, nepouzdano), zadnje koje ide.
func (h *StationsHandler) zadnjeNaKarti(ctx context.Context, id string) ([]models.Reading, error) {
	rs, err := h.readingService.List(ctx, repository.ReadingFilter{StationID: id, Limit: 1})
	if err != nil || len(rs) == 0 || !rs[0].VodostajIzvanStadija() {
		return rs, err
	}
	zadnje, err := h.readingService.ZadnjeZaStadij(ctx, rs[0])
	if zadnje == nil {
		return nil, err
	}
	return []models.Reading{*zadnje}, err
}

// stationMapItem slaže podatke jedne letve za kartu, uključujući zadnje
// očitanje i znak kvara mjernog uređaja kad ga ima.
func (h *StationsHandler) stationMapItem(ctx context.Context, st models.Station) StationMapItem {
	item, rd := h.stationMapItemSOcitanjem(ctx, st)
	items := []StationMapItem{item}
	h.oznaciKvarNaKarti(ctx, items, []models.Station{st}, []*models.Reading{rd})
	return items[0]
}

// stationMapItemSOcitanjem slaže osnovne podatke letve i njezino zadnje
// operativno očitanje za kartu, bez provjere kvara uređaja.
func (h *StationsHandler) stationMapItemSOcitanjem(ctx context.Context, st models.Station) (StationMapItem, *models.Reading) {
	idStr := st.ID.String()
	item := StationMapItem{
		ID:          idStr,
		Code:        st.Code,
		Name:        st.Name,
		Watercourse: st.Watercourse,
		Stationing:  st.Stationing,
		Country:     st.Zemlja(),
		Lat:         st.Latitude,
		Lon:         st.Longitude,
		DetailURL:   "/stations/" + idStr,
		Prep:        stationMapThreshold(st.Prep),
		Regular:     stationMapThreshold(st.Regular),
		Emergency:   stationMapThreshold(st.Emergency),
		State:       stationMapThreshold(st.State),
		NeedsReview: st.NeedsReview,
	}
	if h.readingService == nil {
		return item, nil
	}
	// Kao u pregledu očitanja: zadnje operativno očitanje, nikad historijat.
	rs, err := h.zadnjeNaKarti(ctx, idStr)
	if err != nil || len(rs) == 0 {
		return item, nil
	}
	h.dodajOcitanjeNaKartu(ctx, st, rs[0], &item)
	return item, &rs[0]
}

// dodajOcitanjeNaKartu upisuje vodostaj, protok i vrijeme zadnjeg očitanja
// u stavku karte letve.
func (h *StationsHandler) dodajOcitanjeNaKartu(ctx context.Context, st models.Station, rd models.Reading, item *StationMapItem) {
	if rd.LevelCm != nil {
		item.LatestLevel = models.VodostajSPredznakom(*rd.LevelCm, rd.JeKota())
	}
	if rd.FlowM3s != nil {
		item.LatestFlow = protokNaKarti(rd)
	} else if rd.LevelCm != nil && st.Code != "" {
		item.LatestFlow = h.protokIzArhiveNaKarti(ctx, st.Code, rd)
	}
	if item.LatestLevel != "" || item.LatestFlow != "" {
		item.LatestTime = rd.LocalTime().Format("02.01. 15:04")
	}
}

// protokIzArhiveNaKarti računa protok iz HQ krivulje arhive kad očitanje
// nema vlastiti protok.
func (h *StationsHandler) protokIzArhiveNaKarti(ctx context.Context, sifra string, rd models.Reading) string {
	a := h.arh()
	if a == nil {
		return ""
	}
	krivulje, err := a.Krivulje(ctx, sifra)
	if err != nil {
		return ""
	}
	q, izvan := protokIzKrivulje(krivulje, rd.LocalTime(), rd.LevelCm)
	if q == "" {
		return ""
	}
	if izvan {
		return q + " m³/s (izračunato) — " + UpozorenjeIzvanKrivulje
	}
	return q + " m³/s (izračunato)"
}

// stavkeKarte slaže stavke svih letava s koordinatama za kartu i jednim
// skupnim čitanjem upisuje znak kvara mjernog uređaja uz zadnje očitanje.
func (h *StationsHandler) stavkeKarte(ctx context.Context, stations []models.Station) []StationMapItem {
	var items []StationMapItem
	var saKoord []models.Station
	var rds []*models.Reading
	for _, st := range stations {
		if !st.ImaKoordinate() {
			continue
		}
		item, rd := h.stationMapItemSOcitanjem(ctx, st)
		items = append(items, item)
		saKoord = append(saKoord, st)
		rds = append(rds, rd)
	}
	h.oznaciKvarNaKarti(ctx, items, saKoord, rds)
	return items
}

// oznaciKvarNaKarti upisuje razlog kvara mjernog uređaja uz zadnji vodostaj
// na karti; ručna očitanja ostaju bez znaka i kad je uređaj u kvaru.
func (h *StationsHandler) oznaciKvarNaKarti(ctx context.Context, items []StationMapItem, stations []models.Station, rds []*models.Reading) {
	p := h.provjeraKvara()
	if p == nil {
		return
	}
	var zaProvjeru []service.ProvjeraOcitanja
	var indeksi []int
	for i, rd := range rds {
		if rd == nil || (items[i].LatestLevel == "" && items[i].LatestFlow == "") {
			continue
		}
		zaProvjeru = append(zaProvjeru, service.ProvjeraOcitanja{
			Sifra: stations[i].Code, Umjerenje: stations[i].Umjerenje(), Ocitanje: *rd,
		})
		indeksi = append(indeksi, i)
	}
	for j, s := range p.StanjaOcitanja(ctx, zaProvjeru) {
		if s.Slucaj != service.BezKvara {
			items[indeksi[j]].LatestFault = velikoSlovo(s.Razlog) + "."
		}
	}
}

// protokNaKarti piše protok očitanja u oblačiću letve, kratko: uz neizmjeren
// kaže odakle je, a bez poznatog načina samo da je približan.
func protokNaKarti(rd models.Reading) string {
	s := brojProtoka(*rd.FlowM3s) + " m³/s"
	if protokJeIzmjeren(rd) {
		return s
	}
	if odakle, ima := kratkiOpisProtoka[rd.FlowMethod]; ima {
		return s + " (" + odakle + ")"
	}
	return "≈ " + s
}

func stationMapThreshold(t models.Threshold) string {
	label := t.Label()
	if t.Cm == nil && (label == "—" || label == "–" || label == "-") {
		return ""
	}
	return label
}

// ShowStations prikazuje registar vodomjernih postaja
func (h *StationsHandler) ShowStations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	search := strings.TrimSpace(r.URL.Query().Get("q"))
	river := strings.TrimSpace(r.URL.Query().Get("watercourse"))
	country := strings.TrimSpace(r.URL.Query().Get("country"))
	if country == "" {
		country = strings.TrimSpace(r.URL.Query().Get("zemlja"))
	}
	onlyReview := r.URL.Query().Get("review") == "1"

	viewMode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("view")))
	if viewMode != "map" {
		viewMode = "list"
	}

	qMap := r.URL.Query()
	qMap.Set("view", "map")
	qMap.Del("stranica") // prebacivanje na kartu gleda cijeli obuhvat
	mapURL := "/stations?" + qMap.Encode()

	qList := r.URL.Query()
	qList.Set("view", "list")
	listURL := "/stations?" + qList.Encode()

	data := StationsPageData{
		CurrentUser:     currUser,
		Permissions:     perms,
		SearchQuery:     search,
		SelectedRiver:   river,
		SelectedCountry: country,
		OnlyNeedsReview: onlyReview,
		SuccessMessage:  r.URL.Query().Get("success"),
		ErrorMessage:    r.URL.Query().Get("error"),
		ActiveNav:       "stations",
		ViewAsBanner:    viewBanner(r),
		ViewMode:        viewMode,
		MapURL:          mapURL,
		ListURL:         listURL,
	}

	if h.karta != nil {
		data.Karta = h.karta()
	}

	stations, err := h.stationService.ListStations(ctx, search, river, country, onlyReview)
	if err != nil {
		data.ErrorMessage = err.Error()
	}
	for _, st := range stations {
		if !st.HasWatercourse() {
			data.WithoutWatercourse++
		}
	}

	// Geometrije svih vodotoka za prikaz riječne mreže na karti
	if h.watercourseService != nil {
		codesSeen := make(map[string]bool)
		var codesToFetch []string

		waters, _ := h.watercourseService.ListWatercourses(ctx, "", "", false)
		for _, w := range waters {
			if !codesSeen[w.Code] {
				codesSeen[w.Code] = true
				codesToFetch = append(codesToFetch, w.Code)
			}
		}
		// Uvijek provjeri i rijeke s ugrađenom geometrijom (Dunav, Drava, Mura)
		for _, code := range []string{"rijeka-dunav", "rijeka-drava", "rijeka-mura"} {
			if !codesSeen[code] {
				codesSeen[code] = true
				codesToFetch = append(codesToFetch, code)
			}
		}

		var allFeatures []json.RawMessage
		for _, code := range codesToFetch {
			geom, err := h.watercourseService.GetWatercourseGeometry(ctx, code)
			if err != nil || len(geom) == 0 {
				continue
			}
			var fc struct {
				Type     string            `json:"type"`
				Features []json.RawMessage `json:"features"`
			}
			if err := json.Unmarshal(geom, &fc); err == nil && len(fc.Features) > 0 {
				allFeatures = append(allFeatures, fc.Features...)
			}
		}
		if len(allFeatures) > 0 {
			combined := struct {
				Type     string            `json:"type"`
				Features []json.RawMessage `json:"features"`
			}{
				Type:     "FeatureCollection",
				Features: allFeatures,
			}
			if b, err := json.Marshal(combined); err == nil {
				data.AllRiversJSON = template.JS(b)
			}
		}
	}

	// Postaje koje ulaze u kartu (sve filtrirane postaje s koordinatama, neovisno o paginaciji)
	if viewMode == "map" {
		mapStations := h.stavkeKarte(ctx, stations)
		if len(mapStations) > 0 {
			if b, err := json.Marshal(mapStations); err == nil {
				data.MapStationsJSON = template.JS(b)
			}
		}
		data.MapStationsCount = len(mapStations)
	}

	data.Stations, data.Pager = paginate(stations, r, registryPerPage)

	if rivers, err := h.stationService.ListWatercourses(ctx); err == nil {
		data.Watercourses = rivers
	}
	if countries, err := h.stationService.ListCountries(ctx); err == nil {
		data.Countries = countries
	}
	if total, review, links, err := h.stationService.Counts(ctx); err == nil {
		data.TotalStations, data.NeedsReview, data.SectionLinks = total, review, links
	}
	izgledPopisaLetava(&data, r.URL.Query())
	sektori, podrucja := h.sektoriIPodrucja()
	data.Jutarnji = obrazacJutra(perms, sektori, podrucja, time.Now())
	data.Jutarnji.Otvoren = r.URL.Query().Get("jutarnji") == "1" && data.Pager.Page == 1
	if err := h.tmpl.ExecuteTemplate(w, "stations.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// sectionStations dohvaća mjerodavne vodomjere dionice i retke dokumentacije
// koji nisu postaje nego kriteriji obrane
func (h *StationsHandler) sectionStations(ctx context.Context, code string) ([]models.Station, []models.GaugeItem, error) {
	stations, err := h.stationService.GetSectionStations(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	criteria, err := h.stationService.GetSectionGaugeCriteria(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	return stations, criteria, nil
}

// HandleListStationsAPI vraća registar postaja u JSON obliku, za odabir
// vodomjera koji se dodaje na dionicu
func (h *StationsHandler) HandleListStationsAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	search := strings.TrimSpace(r.URL.Query().Get("q"))
	river := strings.TrimSpace(r.URL.Query().Get("watercourse"))
	country := strings.TrimSpace(r.URL.Query().Get("country"))
	if country == "" {
		country = strings.TrimSpace(r.URL.Query().Get("zemlja"))
	}

	stations, err := h.stationService.ListStations(ctx, search, river, country, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "stations": stations})
}

// HandleGetSectionStationsAPI vraća mjerodavne vodomjere dionice
func (h *StationsHandler) HandleGetSectionStationsAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	code := r.PathValue("code")
	if code == "" {
		http.Error(w, "Šifra dionice je obavezna", http.StatusBadRequest)
		return
	}

	stations, criteria, err := h.sectionStations(ctx, code)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeStationsJSON(w, code, stations, criteria)
}

// HandleCreateStationAPI unosi novu vodomjernu postaju u registar
func (h *StationsHandler) HandleCreateStationAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	if currUser == nil {
		http.Error(w, "Neautorizirani pristup", http.StatusUnauthorized)
		return
	}

	form, err := decodeStationForm(r)
	if err != nil {
		odgovorNeispravnogObrasca(w, r, err, "/stations/new")
		return
	}

	// Pravo se provjerava prije poziva javnog popisa: tko ne smije unijeti
	// postaju, ne pokreće ni upit prema drugom sustavu.
	if err := h.stationService.ProvjeriUnos(perms, form.SectionCode); err != nil {
		odbijIzmjenuPostaje(w, r, "/stations/new", err)
		return
	}
	if err := form.provjeriBrojeve(nil); err != nil {
		odbijUnos(w, r, "/stations/new", err)
		return
	}
	station := form.toStation()
	if err := h.pripremiNovuLetvu(ctx, &station, form); err != nil {
		odbijNovuLetvu(w, r, err)
		return
	}
	upozorenjeRacuna := h.namjestiTelemetriju(ctx, &station, form)
	if err := h.unesiLetvu(ctx, perms, &station, form.SectionCode); err != nil {
		odbijNovuLetvu(w, r, err)
		return
	}
	odgovorSpremiLetvu(w, r, "/stations/"+station.ID.String(), porukaNoveLetve(station), upozorenjeRacuna, station)
}

// porukaNoveLetve kaže da je letva upisana i na koju je dionicu dodana
func porukaNoveLetve(st models.Station) string {
	if len(st.SectionCodes) == 0 {
		return "Letva je upisana u registar."
	}
	return "Letva je upisana u registar i dodana na dionicu " + st.SectionCodes[0] + "."
}

// pripremiNovuLetvu veže vodotok iz registra i provjerava postoji li već letva
// s tom šifrom, prije nego što obrazac pita telemetriju.
func (h *StationsHandler) pripremiNovuLetvu(ctx context.Context, st *models.Station, form stationForm) error {
	if err := h.vodotokIzRegistra(ctx, st, form.WatercourseCode); err != nil {
		return err
	}
	return h.stationService.ProvjeriNovuSifru(ctx, st)
}

// odbijNovuLetvu vraća na obrazac nove letve s porukom; kad letva s tom šifrom
// već postoji, uz poruku dodaje poveznicu na nju ako je osoba smije vidjeti.
func odbijNovuLetvu(w http.ResponseWriter, r *http.Request, err error) {
	var postoji *service.GreskaPostajaPostoji
	if !errors.As(err, &postoji) {
		odbijUnos(w, r, "/stations/new", err)
		return
	}
	if wantsPage(r) {
		redirectDuplaLetva(w, r, postoji)
		return
	}
	http.Error(w, postoji.Error(), http.StatusConflict)
}

func redirectDuplaLetva(w http.ResponseWriter, r *http.Request, postoji *service.GreskaPostajaPostoji) {
	q := url.Values{"error": {postoji.Error()}}
	if postoji.Postaja != nil && smijeVidjetiLetvu(r) {
		q.Set("postojeca", postoji.Postaja.ID.String())
	}
	http.Redirect(w, r, "/stations/new?"+q.Encode(), http.StatusSeeOther)
}

func smijeVidjetiLetvu(r *http.Request) bool {
	vis, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	return vis.Sees(models.ModuleRegisters)
}

// HandleUpdateStationAPI mijenja podatke postaje u registru
func (h *StationsHandler) HandleUpdateStationAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	if currUser == nil {
		http.Error(w, "Neautorizirani pristup", http.StatusUnauthorized)
		return
	}

	form, err := decodeStationForm(r)
	if err != nil {
		odgovorNeispravnogObrasca(w, r, err, "/stations")
		return
	}

	stationID, err := uuid.Parse(strings.TrimSpace(form.ID))
	if err != nil {
		odgovorNeispravnogObrasca(w, r, errors.New("Neispravan identifikator letve"), "/stations")
		return
	}

	// Postojeći zapis je polazište: obrazac prenosi samo svoja polja, pa ono
	// što uređuje drugi obrazac ostaje netaknuto.
	postojeca, err := h.stationService.GetStation(ctx, stationID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if postojeca == nil {
		http.Error(w, "Letva ne postoji", http.StatusNotFound)
		return
	}
	// Pravo se provjerava prije javnog popisa i telemetrije: tko ne smije
	// mijenjati postaju, ne pokreće ni prijavu na drugi sustav.
	if err := h.stationService.ProvjeriIzmjenu(perms, postojeca); err != nil {
		odbijIzmjenuPostaje(w, r, form.obrazacPostaje(stationID), err)
		return
	}
	if err := form.provjeriBrojeve(postojeca); err != nil {
		odbijUnos(w, r, form.obrazacPostaje(stationID), err)
		return
	}
	station := *postojeca
	form.primijeni(&station)
	station.ID = stationID
	h.dopuniJavnuAdresu(ctx, &station)

	// Sklopka za telemetriju: pri uključenju treba i šifra postaje na tom
	// sustavu, pa se ona potraži po nazivu letve.
	upozorenjeRacuna := ""
	if form.mijenjaTelemetriju() {
		upozorenjeRacuna = h.namjestiTelemetriju(ctx, &station, form)
	}
	if err := h.spremiLetvu(ctx, perms, &station, postojeca); err != nil {
		odbijUnos(w, r, form.obrazacPostaje(stationID), err)
		return
	}

	natrag := "/stations/" + stationID.String()
	if form.Obrazac == obrazacHistorijat {
		natrag += "/historijat"
	}
	odgovorSpremiLetvu(w, r, natrag, "Izmjene su spremljene.", upozorenjeRacuna, station)
}

// odgovorLetveJSON je JSON odgovor nakon upisa ili izmjene letve
type odgovorLetveJSON struct {
	Success bool           `json:"success"`
	Station models.Station `json:"station"`
	Warning string         `json:"warning,omitempty"`
}

// odgovorSpremiLetvu vraća odgovor nakon upisa ili izmjene letve; upozorenje
// telemetrije prikazuje se uz poruku da je letva spremljena.
func odgovorSpremiLetvu(w http.ResponseWriter, r *http.Request, natrag, poruka, upozorenje string, station models.Station) {
	if wantsPage(r) {
		if upozorenje != "" {
			redirectWith(w, r, natrag, "error", poruka+" "+upozorenje)
			return
		}
		redirectWith(w, r, natrag, "success", poruka)
		return
	}
	writeJSON(w, odgovorLetveJSON{Success: true, Station: station, Warning: upozorenje})
}

// obrazacPostaje je adresa obrasca s kojeg je izmjena poslana
func (f stationForm) obrazacPostaje(id uuid.UUID) string {
	if f.Obrazac == obrazacHistorijat {
		return "/stations/" + id.String() + "/historijat/uredi"
	}
	return "/stations/" + id.String() + "/edit"
}

// odbijIzmjenuPostaje javlja zašto izmjena nije prošla: stranicu vraća na
// obrazac s porukom, a API-ju odgovara s 403 kad korisnik nema pravo, a
// inače s 400 (npr. dionica koje nema)
func odbijIzmjenuPostaje(w http.ResponseWriter, r *http.Request, natrag string, err error) {
	if wantsPage(r) {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	kod := http.StatusBadRequest
	if errors.Is(err, service.ErrNemaOvlasti) {
		kod = http.StatusForbidden
	}
	http.Error(w, err.Error(), kod)
}

// HandleDeleteStationAPI briše postaju iz registra
func (h *StationsHandler) HandleDeleteStationAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	if currUser == nil {
		http.Error(w, "Neautorizirani pristup", http.StatusUnauthorized)
		return
	}

	stationIDs, err := parseStationIDs(r)
	if err != nil || len(stationIDs) != 1 {
		http.Error(w, "Neispravan identifikator letve", http.StatusBadRequest)
		return
	}

	if err := h.stationService.DeleteStation(ctx, perms, stationIDs[0]); err != nil {
		brisanjeNijeUspjelo(w, r, stationIDs[0], err)
		return
	}

	if wantsPage(r) {
		redirectWith(w, r, "/stations", "success", "Letva je obrisana iz registra; zapis ostaje u povijesti.")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"success": true})
}

// brisanjeNijeUspjelo kaže zašto postaja nije obrisana. Kad postaje više
// nema, npr. nakon drugog klika ili iz druge otvorene kartice, poruka ide na
// popis postaja, jer kartice obrisane postaje više nema.
func brisanjeNijeUspjelo(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error) {
	natrag, status := "/stations/"+id.String(), http.StatusForbidden
	switch {
	case errors.Is(err, repository.ErrPostajaNePostoji):
		natrag, status = "/stations", http.StatusNotFound
	case errors.Is(err, service.ErrBrojOcitanjaNepoznat):
		status = http.StatusInternalServerError
	}
	if wantsPage(r) {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	http.Error(w, err.Error(), status)
}

func writeStationsJSON(w http.ResponseWriter, sectionCode string, stations []models.Station, criteria []models.GaugeItem) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"success":      true,
		"section_code": sectionCode,
		"stations":     stations,
		"criteria":     criteria,
	})
}

// parseStationIDs čita identifikatore postaja iz JSON tijela ili obrasca
func parseStationIDs(r *http.Request) ([]uuid.UUID, error) {
	var raw []string

	if jsonTijelo(r) {
		var req struct {
			StationID  string   `json:"station_id"`
			StationIDs []string `json:"station_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, errBadJSON(err)
		}
		raw = req.StationIDs
		if req.StationID != "" {
			raw = append(raw, req.StationID)
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		raw = r.Form["station_ids"]
		if single := r.FormValue("station_id"); single != "" {
			raw = append(raw, single)
		}
	}

	var ids []uuid.UUID
	for _, value := range raw {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parsed, err := uuid.Parse(value)
		if err != nil {
			return nil, errBadStationID(value)
		}
		ids = append(ids, parsed)
	}

	return ids, nil
}

// stationForm su podaci obrasca za unos i izmjenu postaje
type stationForm struct {
	ID                    string `json:"id"`
	SectionCode           string `json:"section_code"`
	Code                  string `json:"code"`
	Name                  string `json:"name"`
	Watercourse           string `json:"watercourse"`
	WatercourseCode       string `json:"watercourse_code"` // vodotok iz registra; samo za novu letvu
	WaterArea             string `json:"water_area"`
	Stationing            string `json:"stationing"`
	ZeroDatum             string `json:"zero_datum"`
	ZeroDatumSystem       string `json:"zero_datum_system"`
	ZeroDatumNew          string `json:"zero_datum_new"`
	ZeroDatumNewSystem    string `json:"zero_datum_new_system"`
	ZeroDatumBaltic       string `json:"zero_datum_baltic"`
	ZeroDatumBalticSystem string `json:"zero_datum_baltic_system"`
	ZeroDatumBalticSource string `json:"zero_datum_baltic_source"`
	ZeroDatumHistory      string `json:"zero_datum_history"` // JSON popis promjena kote, iz obrasca
	OgradeNiza            string `json:"ograde_niza"`        // JSON popis vlastitih ograda uz nizove
	Extremes              string `json:"extremes"`           // JSON popis ekstrema, iz obrasca
	ReturnLevels          string `json:"return_levels"`      // JSON popis povratnih vodostaja, iz obrasca
	Obrazac               string `json:"obrazac"`            // koji je obrazac poslan: kartica ili historijat
	Prep                  string `json:"prep"`
	Regular               string `json:"regular"`
	Emergency             string `json:"emergency"`
	State                 string `json:"state"`
	Record                string `json:"record"`
	Notes                 string `json:"notes"`
	Povijest              string `json:"povijest"`
	OpisVodokaza          string `json:"opis_vodokaza"`
	DatumOsnivanja        string `json:"datum_osnivanja"`

	// Položaj letve i podrijetlo kote nule. Dotad se upisivalo popravkom u
	// kodu, dakle nije se moglo ni vidjeti ni promijeniti iz programa.
	Latitude              string `json:"latitude"`
	Longitude             string `json:"longitude"`
	ZeroDatumSource       string `json:"zero_datum_source"`
	ZeroDatumMethod       string `json:"zero_datum_method"`
	ZeroDatumSurveyDate   string `json:"zero_datum_survey_date"`
	ZeroDatumDocumentDate string `json:"zero_datum_document_date"`
	SourceName            string `json:"source_name"`
	NeedsReview           string `json:"needs_review"`
	ReviewNote            string `json:"review_note"`
	JavniURL              string `json:"javni_url"`
	TelemetrijaUvoz       string `json:"telemetrija_uvoz"`
	// TelemetrijaSite je poveznica ili šifra postaje na telemetriji; nil kad
	// je zahtjev ne nosi, pa veza ostaje kakva je.
	TelemetrijaSite *string `json:"telemetrija_site"`
	JavniUvoz       string  `json:"javni_uvoz"`
	// AkumulacijaRetencija je nil kad zahtjev kvačicu ne nosi; obrazac uz nju
	// šalje akumulacija_obrazac, jer se neoznačena kvačica ne šalje
	AkumulacijaRetencija *bool `json:"akumulacija_retencija"`

	// Sektori i branjena područja koji letvu prate (Odluke (8. 10. 2026.),
	// pitanje 8). Nil znači da ih zahtjev ne nosi — JSON klijent koji polja
	// ne pošalje, obrazac historijata — pa ostaju kakvi jesu.
	PrateSektori  *[]string `json:"prate_sektori"`
	PratePodrucja *[]int    `json:"prate_podrucja"`

	// Umjerenje mjernog uređaja: uređaj = odsječak + nagib · letva (Odluke
	// (23. 11. 2026.)). Nil znači da ga zahtjev ne nosi, pa ostaje kakvo je.
	UmjerenjeOdsjecak *string `json:"umjerenje_odsjecak"`
	UmjerenjeNagib    *string `json:"umjerenje_nagib"`

	nijeUcitana bool // popis je stigao prazan (errStranicaNijeUcitana)
}

func decodeStationForm(r *http.Request) (stationForm, error) {
	var form stationForm

	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
			return form, errBadJSON(err)
		}
		return form, nil
	}

	if err := r.ParseForm(); err != nil {
		return form, err
	}

	form.ID = r.FormValue("id")
	form.SectionCode = r.FormValue("section_code")
	form.Code = r.FormValue("code")
	form.Name = r.FormValue("name")
	form.Watercourse = r.FormValue("watercourse")
	form.WatercourseCode = r.FormValue("watercourse_code")
	form.WaterArea = r.FormValue("water_area")
	form.Stationing = r.FormValue("stationing")
	form.ZeroDatum = r.FormValue("zero_datum")
	form.ZeroDatumSystem = r.FormValue("zero_datum_system")
	form.ZeroDatumNew = r.FormValue("zero_datum_new")
	form.ZeroDatumNewSystem = r.FormValue("zero_datum_new_system")
	form.ZeroDatumBaltic = r.FormValue("zero_datum_baltic")
	form.ZeroDatumBalticSystem = r.FormValue("zero_datum_baltic_system")
	form.ZeroDatumBalticSource = r.FormValue("zero_datum_baltic_source")
	form.ZeroDatumHistory = r.FormValue("zero_datum_history")
	form.OgradeNiza = r.FormValue("ograde_niza")
	form.Extremes = r.FormValue("extremes")
	form.ReturnLevels = r.FormValue("return_levels")
	form.Obrazac = r.FormValue("obrazac")
	form.Prep = r.FormValue("prep")
	form.Regular = r.FormValue("regular")
	form.Emergency = r.FormValue("emergency")
	form.State = r.FormValue("state")
	form.Record = r.FormValue("record")
	form.Notes = r.FormValue("notes")
	form.Povijest = r.FormValue("povijest")
	form.OpisVodokaza = r.FormValue("opis_vodokaza")
	form.DatumOsnivanja = r.FormValue("datum_osnivanja")
	form.Latitude = r.FormValue("latitude")
	form.Longitude = r.FormValue("longitude")
	form.ZeroDatumSource = r.FormValue("zero_datum_source")
	form.ZeroDatumMethod = r.FormValue("zero_datum_method")
	form.ZeroDatumSurveyDate = r.FormValue("zero_datum_survey_date")
	form.ZeroDatumDocumentDate = r.FormValue("zero_datum_document_date")
	form.SourceName = r.FormValue("source_name")
	form.NeedsReview = r.FormValue("needs_review")
	form.ReviewNote = r.FormValue("review_note")
	form.JavniURL = r.FormValue("javni_url")
	form.nijeUcitana = prazanPopis(r.Form, "extremes", "return_levels", "zero_datum_history", "ograde_niza")
	form.JavniUvoz = r.FormValue("javni_uvoz")
	form.TelemetrijaUvoz = r.FormValue("telemetrija_uvoz")
	if _, ima := r.Form["telemetrija_site"]; ima {
		v := r.FormValue("telemetrija_site")
		form.TelemetrijaSite = &v
	}
	form.PrateSektori, form.PratePodrucja = pracenjeIzObrasca(r.Form)
	if r.Form.Has("akumulacija_obrazac") {
		oznacena := r.FormValue("akumulacija_retencija") == "1"
		form.AkumulacijaRetencija = &oznacena
	}
	form.UmjerenjeOdsjecak, form.UmjerenjeNagib = poljeObrasca(r.Form, "umjerenje_odsjecak"), poljeObrasca(r.Form, "umjerenje_nagib")

	return form, nil
}

// poljeObrasca je vrijednost polja koje obrazac nosi; nil kad ga ne nosi.
func poljeObrasca(forma url.Values, ime string) *string {
	if !forma.Has(ime) {
		return nil
	}
	v := forma.Get(ime)
	return &v
}

// pracenjeIzObrasca čita sektore i područja koji letvu prate iz obrasca
// kartice: kvačice prate_sektor i prate_podrucje, uz oznaku prate_obrazac
// da obrazac ta polja nosi, pa i kad nijedna kvačica nije označena. Bez
// oznake (drugi obrazac) vraća nil, nil.
func pracenjeIzObrasca(forma url.Values) (*[]string, *[]int) {
	if !forma.Has("prate_obrazac") {
		return nil, nil
	}
	sektori := append([]string{}, forma["prate_sektor"]...)
	podrucja := []int{}
	for _, v := range forma["prate_podrucje"] {
		if a, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			podrucja = append(podrucja, a)
		}
	}
	return &sektori, &podrucja
}

// primijeniPracenje prenosi sektore i područja koji letvu prate, kad ih
// zahtjev nosi
func (f stationForm) primijeniPracenje(st *models.Station) {
	if f.PrateSektori != nil {
		st.PrateSektori = *f.PrateSektori
	}
	if f.PratePodrucja != nil {
		st.PratePodrucja = *f.PratePodrucja
	}
}

// Obrasci postaje. Kartica uređuje ono što na njoj piše — naziv, položaj,
// pragove, kotu nule; historijat ono što je zabilježeno — ekstreme, povratne
// vodostaje, promjene kote nule. Svaki obrazac prenosi SAMO svoja polja: kad
// bi svaki gradio cijelu postaju, spremanje kartice tiho bi obrisalo ekstreme,
// jer ih u njezinu obrascu nema pa bi stigli prazni.
const (
	obrazacKartica    = "kartica"
	obrazacHistorijat = "historijat"
)

// primijeni prenosi polja obrasca na postojeću postaju, ostalo ostavlja kakvo
// jest.
func (f stationForm) primijeni(st *models.Station) {
	if f.Obrazac == obrazacHistorijat {
		f.primijeniHistorijat(st)
		return
	}
	f.primijeniKarticu(st)
}

func (f stationForm) primijeniHistorijat(st *models.Station) {
	st.ReturnLevels = parseReturnLevels(f.ReturnLevels)
	st.ZeroDatumHistory = parseZeroDatumHistory(f.ZeroDatumHistory)
	st.OgradeNiza = parseOgradeNiza(f.OgradeNiza)
}

func (f stationForm) primijeniKarticu(st *models.Station) {
	// Šifra se ne prenosi: ona je identitet letve i obrazac je ne mijenja
	st.Name = strings.TrimSpace(f.Name)
	st.Watercourse = strings.TrimSpace(f.Watercourse)
	st.WaterArea = strings.TrimSpace(f.WaterArea)
	st.Stationing = strings.TrimSpace(f.Stationing)
	st.Latitude = zadrziBroj(st.Latitude, f.Latitude, 6)
	st.Longitude = zadrziBroj(st.Longitude, f.Longitude, 6)
	f.primijeniNulu(st)
	za := *st
	st.Prep = pragIzUnosa(za, st.Prep, f.Prep)
	st.Regular = pragIzUnosa(za, st.Regular, f.Regular)
	st.Emergency = pragIzUnosa(za, st.Emergency, f.Emergency)
	st.State = pragIzUnosa(za, st.State, f.State)
	st.Record = zadrziPrag(st.Record, f.Record)
	*st = st.ZaKnjigu() // pragovi po koti nule iz obrasca, a ne po prijašnjoj
	st.PreracunajPragove()
	st.Extremes = parseExtremes(f.Extremes)
	st.ZeroDatumBaltic = zadrziBroj(st.ZeroDatumBaltic, f.ZeroDatumBaltic, 3)
	st.ZeroDatumBalticSystem = strings.TrimSpace(f.ZeroDatumBalticSystem)
	st.ZeroDatumBalticSource = strings.TrimSpace(f.ZeroDatumBalticSource)
	st.ZeroDatumSource = strings.TrimSpace(f.ZeroDatumSource)
	st.ZeroDatumMethod = strings.TrimSpace(f.ZeroDatumMethod)
	st.ZeroDatumSurveyDate = strings.TrimSpace(f.ZeroDatumSurveyDate)
	st.ZeroDatumDocumentDate = strings.TrimSpace(f.ZeroDatumDocumentDate)
	st.Notes = strings.TrimSpace(f.Notes)
	st.Povijest = strings.TrimSpace(f.Povijest)
	st.OpisVodokaza = strings.TrimSpace(f.OpisVodokaza)
	st.DatumOsnivanja = strings.TrimSpace(f.DatumOsnivanja)
	st.SourceName = strings.TrimSpace(f.SourceName)
	st.NeedsReview = f.NeedsReview == "1" || f.NeedsReview == "on" || f.NeedsReview == "true"
	st.ReviewNote = strings.TrimSpace(f.ReviewNote)
	f.primijeniPracenje(st)
	f.primijeniUmjerenje(st)
}

// primijeniNulu prenosi ono o čemu ovisi smije li se na letvi upisati kota:
// kvačicu „Akumulacija ili retencija”, kotu nule i izvor očitanja. Kvačica
// ostaje kakva jest kad je zahtjev ne nosi.
func (f stationForm) primijeniNulu(st *models.Station) {
	st.ZeroDatum = zadrziBroj(st.ZeroDatum, f.ZeroDatum, 3)
	st.ZeroDatumSystem = strings.TrimSpace(f.ZeroDatumSystem)
	st.ZeroDatumNew = zadrziBroj(st.ZeroDatumNew, f.ZeroDatumNew, 3)
	st.ZeroDatumNewSystem = strings.TrimSpace(f.ZeroDatumNewSystem)
	st.JavniURL, st.JavniUvoz = f.javnaVeza()
	if f.AkumulacijaRetencija != nil {
		st.AkumulacijaRetencija = *f.AkumulacijaRetencija
	}
}

// primijeniUmjerenje prenosi umjerenje mjernog uređaja, kad ga zahtjev nosi.
// Nagib se drži na četiri decimale: razlika u trećoj decimali na nekoliko
// metara vodostaja je skoro centimetar.
func (f stationForm) primijeniUmjerenje(st *models.Station) {
	if f.UmjerenjeOdsjecak != nil {
		st.UmjerenjeOdsjecak = zadrziBroj(st.UmjerenjeOdsjecak, *f.UmjerenjeOdsjecak, 1)
	}
	if f.UmjerenjeNagib != nil {
		st.UmjerenjeNagib = zadrziBroj(st.UmjerenjeNagib, *f.UmjerenjeNagib, 4)
	}
}

// mijenjaTelemetriju kaže je li obrazac uopće ponudio sklopku telemetrije. Na
// računalu bez upisanog računa ona je zaključana pa je preglednik ne šalje, a
// polja poveznice nema: letva tada zadrži što joj je upisano.
func (f stationForm) mijenjaTelemetriju() bool {
	return f.Obrazac != obrazacHistorijat && (f.TelemetrijaUvoz != "" || f.TelemetrijaSite != nil)
}

// namjestiTelemetriju uključuje ili gasi čitanje s telemetrije. Račun stoji
// na čvoru, u Administraciji, pa ga letva ne nosi; ono što letva mora imati
// je šifra svoje postaje na tom sustavu, a ona se pri uključenju potraži po
// nazivu letve. Kad se ne nađe, sklopka ostaje ugašena i to se javi — bolje
// nego da letva svaki sat javlja da postaje nema.
func (h *StationsHandler) namjestiTelemetriju(ctx context.Context, st *models.Station, f stationForm) string {
	zeli := f.TelemetrijaUvoz == "1" || f.TelemetrijaUvoz == "on" || f.TelemetrijaUvoz == "true"
	if f.TelemetrijaSite != nil {
		site, ok := siteIzUnosa(*f.TelemetrijaSite)
		if !ok {
			st.TelemetrijaUvoz = false
			return "Čitanje s telemetrije nije uključeno: poveznica letve nije prepoznata. " +
				"Zalijepi adresu letve kako je otvara preglednik, npr. https://hdv.voda.hr/#/site/…/latest."
		}
		st.TelemetrijaSite = site
	}
	if !zeli {
		st.TelemetrijaUvoz = false
		return ""
	}
	if strings.TrimSpace(st.TelemetrijaSite) != "" {
		st.TelemetrijaUvoz = true
		return ""
	}
	korisnik, lozinka, ok := h.vjerodajniceTelemetrije(ctx, st.Code)
	if !ok {
		st.TelemetrijaUvoz = false
		return "Čitanje s telemetrije nije uključeno: račun nije upisan u Administraciji."
	}
	trazi, otkazi := context.WithTimeout(ctx, 45*time.Second)
	defer otkazi()
	k := &hidroview.Klijent{}
	if err := k.Prijava(trazi, korisnik, lozinka); err != nil {
		st.TelemetrijaUvoz = false
		return "Čitanje s telemetrije nije uključeno, prijava nije prošla: " + err.Error()
	}
	postaje, err := k.Postaje(trazi)
	if err != nil {
		st.TelemetrijaUvoz = false
		return "Čitanje s telemetrije nije uključeno: " + err.Error()
	}
	nasao, istih := odaberiPostajuTelemetrije(postaje, *st)
	if istih > 1 {
		st.TelemetrijaUvoz = false
		return "Čitanje s telemetrije nije uključeno: na tom sustavu ima " + strconv.Itoa(istih) +
			" letava pod nazivom " + st.Name + ". Zalijepi poveznicu prave letve u polje Letva na telemetriji."
	}
	if nasao == nil {
		st.TelemetrijaUvoz = false
		return "Čitanje s telemetrije nije uključeno: letva pod nazivom " + st.Name +
			" ne postoji na tom sustavu ili je ovaj račun ne vidi."
	}
	st.TelemetrijaSite, st.TelemetrijaUvoz = nasao.SiteID, true
	return ""
}

// vjerodajniceTelemetrije vraća račun kojim se ova letva smije čitati:
// njezin, a kad ga nema — račun čvora.
func (h *StationsHandler) vjerodajniceTelemetrije(ctx context.Context, letva string) (string, string, bool) {
	if h.hidroviewRacuni == nil || h.hidroviewKljuc == nil {
		return "", "", false
	}
	repo := h.hidroviewRacuni()
	if repo == nil {
		return "", "", false
	}
	r, err := repo.Racun(ctx, letva)
	if err != nil || r == nil {
		return "", "", false
	}
	kljuc := h.hidroviewKljuc()
	if len(kljuc) == 0 {
		return "", "", false
	}
	lozinka, err := posta.Otkljucaj(kljuc, r.Lozinka)
	if err != nil {
		return "", "", false
	}
	return r.Korisnik, lozinka, true
}

// javnaVeza čita vezu s javnom stranicom: adresu i je li preuzimanje
// uključeno. Preuzimanje bez adrese nema smisla, pa se tada gasi. Goli
// broj je stara navika s Hrvatskih voda, pa se pretvori u njihovu adresu.
func (f stationForm) javnaVeza() (string, bool) {
	adresa := strings.TrimSpace(f.JavniURL)
	if id, err := strconv.Atoi(adresa); err == nil && id > 0 {
		adresa = javnivodostaji.AdresaPostaje(javnivodostaji.Postaja{ID: id})
	}
	uvoz := f.JavniUvoz == "1" || f.JavniUvoz == "on" || f.JavniUvoz == "true"
	return adresa, uvoz && adresa != ""
}

// unesiLetvu dopuni i provjeri adresu javne stranice, pa upiše novu letvu
func (h *StationsHandler) unesiLetvu(ctx context.Context, perms *models.UserPermissions, st *models.Station, dionica string) error {
	h.dopuniJavnuAdresu(ctx, st)
	if err := provjeriJavnuAdresu(*st, nil); err != nil {
		return err
	}
	return h.stationService.CreateStation(ctx, perms, st, dionica)
}

// vodotokIzRegistra veže novu letvu na vodotok iz registra: šifra, naziv
// vode iz registra i izvor „potvrda operatera”, kao ručni odabir na
// uređivanju (SetStationWatercourse), ali u istom upisu letve. Bez odabira
// ostaje upisani naziv.
func (h *StationsHandler) vodotokIzRegistra(ctx context.Context, st *models.Station, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil
	}
	if h.watercourseService == nil {
		return fmt.Errorf("registar vodotoka nije dostupan, pa letva nije upisana; upiši samo naziv vode")
	}
	water, err := h.watercourseService.GetWatercourse(ctx, code)
	if err != nil {
		return err
	}
	if water == nil {
		return fmt.Errorf("vodotoka %q nema u registru, pa letva nije upisana; odaberi vodotok s popisa", code)
	}
	st.WatercourseCode, st.Watercourse, st.WatercourseSource = water.Code, water.Name, models.WatercourseFromOperator
	return nil
}

// spremiLetvu provjeri adresu javne stranice, pa spremi izmjenu letve
func (h *StationsHandler) spremiLetvu(ctx context.Context, perms *models.UserPermissions, st, stara *models.Station) error {
	if err := provjeriJavnuAdresu(*st, stara); err != nil {
		return err
	}
	return h.stationService.UpdateStation(ctx, perms, st)
}

// provjeriJavnuAdresu ne pušta uključiti preuzimanje s adrese koju nijedan
// čitač javnih stranica ne zna. Letva kojoj se adresa i preuzimanje nisu
// mijenjali sprema se kao i dosad, kao i letva koja se čita s telemetrije:
// njoj se javna adresa ni ne čita.
func provjeriJavnuAdresu(nova models.Station, stara *models.Station) error {
	if !nova.JavniUvoz || javnivodostaji.PrepoznataAdresa(nova.JavniURL) {
		return nil
	}
	if nova.TelemetrijaUvoz && strings.TrimSpace(nova.TelemetrijaSite) != "" {
		return nil
	}
	if stara != nil && stara.JavniUvoz && stara.JavniURL == nova.JavniURL {
		return nil
	}
	return fmt.Errorf("preuzimanje nije uključeno: tu adresu ne zna pročitati nijedna poznata stranica vodostaja; " +
		"upiši adresu stranice letve kako je otvara preglednik")
}

// dopuniJavnuAdresu dopisuje sektor u adresu javne postaje kad ga nema:
// upisan goli broj daje adresu koju preuzimanje razumije, ali koju
// preglednik ne otvara, a sektor se sazna s javnog popisa
func (h *StationsHandler) dopuniJavnuAdresu(ctx context.Context, st *models.Station) {
	id := javnivodostaji.PostajaIzAdrese(st.JavniURL)
	if id <= 0 || strings.Contains(strings.ToLower(st.JavniURL), "sektorid=") {
		return
	}
	u := h.javni
	if u == nil {
		return
	}
	uvoznik := u()
	if uvoznik == nil || uvoznik.Client == nil {
		return
	}
	ctx, prekid := context.WithTimeout(ctx, 15*time.Second)
	defer prekid()
	sektor, err := uvoznik.Client.NadjiSektor(ctx, id)
	if err != nil || sektor <= 0 {
		return
	}
	st.JavniURL = javnivodostaji.AdresaPostaje(javnivodostaji.Postaja{ID: id, Sektor: sektor})
}

func (f stationForm) toStation() models.Station {
	var st models.Station
	st.Code = strings.TrimSpace(f.Code)
	f.primijeniKarticu(&st)
	f.primijeniHistorijat(&st)
	return st
}

// parseThresholdInput prihvaća prag u centimetrima („350”, „350 cm”), a svaki
// drugi zapis (kota, uputa iz pravilnika) zadržava kao tekst izvan
// automatskog izračuna. Novi takav prag odbija provjeriBrojeve.
func parseThresholdInput(value string) models.Threshold {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return models.Threshold{}
	}

	if cm := centimetriIzUnosa(trimmed); cm != nil {
		raw := trimmed
		if strings.HasSuffix(strings.ToLower(raw), "cm") {
			raw = strings.TrimSpace(raw[:len(raw)-2])
		}
		return models.Threshold{Cm: cm, Raw: raw}
	}

	return models.Threshold{Raw: trimmed}
}

// pragIzUnosa čita prag obrane letve st. Na letvi koja smije primiti kotu
// prag upisan u m n. J. m. sprema se kao kota u cm, i kad letva ima kotu nule.
func pragIzUnosa(st models.Station, stari models.Threshold, unos string) models.Threshold {
	if v, uMetrima, ok := brojPraga(unos); ok && uMetrima && st.PragUKoti() {
		if cm, err := st.PragIzUnosa(v, uMetrima); err == nil {
			unos = strconv.Itoa(cm)
		}
	}
	return zadrziPrag(stari, unos)
}

// zadrziPrag čita prag iz obrasca, a da ne izgubi ono što obrazac ne prikazuje.
// Polje pokazuje samo broj, a uz njega u zapisu može stajati i opis (datum,
// izvor). Spremanje šalje sva polja, pa bi isti broj inače pregazio opis. Upis
// koji počinje istim brojem mijenja samo opis, a broj ostaje. Nedirnuto polje
// ostavlja prag kakav jest.
func zadrziPrag(stari models.Threshold, unos string) models.Threshold {
	if strings.TrimSpace(unos) == stari.ZaPolje() {
		return stari
	}
	novi := parseThresholdInput(unos)
	if stari.Cm == nil {
		return novi
	}
	if novi.Cm != nil {
		if *novi.Cm == *stari.UKnjizi() {
			return stari
		}
		return novi
	}
	if pocinjePragom(novi.Raw, stari) {
		stari.Raw = novi.Raw
		return stari
	}
	return novi
}

// pocinjePragom javlja počinje li tekst brojem praga iza kojeg slijedi opis
func pocinjePragom(tekst string, prag models.Threshold) bool {
	ostatak, ima := strings.CutPrefix(strings.TrimPrefix(tekst, "+"), strings.TrimPrefix(prag.ZaPolje(), "+"))
	return ima && (strings.HasPrefix(ostatak, " ") || strings.HasPrefix(ostatak, "("))
}

// zadrziBroj čita broj iz obrasca. Polje ga pokazuje zaokruženog, pa nedirnuto
// polje ostavlja broj s punom točnošću.
func zadrziBroj(stari *float64, unos string, decimala int) *float64 {
	if stari != nil && strings.TrimSpace(unos) == unosD(stari, decimala) {
		return stari
	}
	return parseOptionalFloat(unos)
}

func parseOptionalFloat(value string) *float64 {
	parsed, ok := parseBroj(value)
	if !ok {
		return nil
	}
	return &parsed
}

func errBadJSON(err error) error {
	return fmt.Errorf("neispravan JSON: %w", err)
}

func errBadStationID(value string) error {
	return fmt.Errorf("neispravan identifikator letve: %s", value)
}

// parseZeroDatumHistory čita promjene kote nule iz obrasca. Redak bez kote i
// bez datuma je prazan i preskače se; ostatak se slaže po datumu od najstarije,
// da ZeroDatumAt može čitati redom.
// parseOgradeNiza čita vlastite ograde iz obrasca. Ograda bez teksta ne
// postoji — prazan redak je pogreška u unosu, ne podatak.
func parseOgradeNiza(raw string) []models.OgradaNiza {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var in []models.OgradaNiza
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return nil
	}
	var out []models.OgradaNiza
	for _, o := range in {
		o.Izvor = strings.TrimSpace(o.Izvor)
		o.Velicina = strings.TrimSpace(o.Velicina)
		o.Od, o.Do = strings.TrimSpace(o.Od), strings.TrimSpace(o.Do)
		o.Tekst = strings.TrimSpace(o.Tekst)
		if o.Izvor == "" || o.Tekst == "" {
			continue
		}
		out = append(out, o)
	}
	return out
}

// oznakaPromjeneKote sprema poznatu oznaku visinskog sustava velikim slovima,
// a drugu kakva je upisana: inače bi se spremanjem historijata promijenila, a
// da je nitko nije dirao.
func oznakaPromjeneKote(oznaka string) string {
	oznaka = strings.TrimSpace(oznaka)
	switch velika := strings.ToUpper(oznaka); velika {
	case models.ZeroDatumSystemOld, models.ZeroDatumSystemNew:
		return velika
	}
	return oznaka
}

// redakPromjeneKote je redak popisa „Promjene kote nule” kako ga obrazac pošalje
type redakPromjeneKote struct {
	ValidFrom string `json:"valid_from"`
	Datum     string `json:"datum"`
	System    string `json:"system"`
	Note      string `json:"note"`
}

func parseZeroDatumHistory(raw string) []models.ZeroDatumChange {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var in []redakPromjeneKote
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return nil
	}
	var out []models.ZeroDatumChange
	for _, r := range in {
		c := models.ZeroDatumChange{ValidFrom: strings.TrimSpace(r.ValidFrom), Datum: parseOptionalFloat(r.Datum),
			System: oznakaPromjeneKote(r.System), Note: strings.TrimSpace(r.Note)}
		if c.Datum == nil && c.ValidFrom == "" {
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ValidFrom < out[j].ValidFrom })
	return out
}

// redakPovratnog je redak popisa „Povratni vodostaji” kako ga obrazac pošalje
type redakPovratnog struct {
	Years      string `json:"years"`
	LevelCm    string `json:"level_cm"`
	LowCm      string `json:"low_cm"`
	HighCm     string `json:"high_cm"`
	Method     string `json:"method"`
	Series     string `json:"series"`
	Source     string `json:"source"`
	Note       string `json:"note"`
	ComputedOn string `json:"computed_on"`
}

// parseReturnLevels čita povratne vodostaje iz obrasca. Redak bez povratnog
// razdoblja je prazan i preskače se — vodostaj bez broja godina ne znači ništa.
// Granice pouzdanosti se uzimaju samo u paru: jedna sama tvrdila bi interval
// koji nije izračunat.
func parseReturnLevels(raw string) []models.StationReturnLevel {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var in []redakPovratnog
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return nil
	}
	var out []models.StationReturnLevel
	for _, r := range in {
		god, err := strconv.Atoi(strings.TrimSpace(r.Years))
		if err != nil || god <= 0 {
			continue
		}
		p := models.StationReturnLevel{Years: god, LevelCm: centimetriIzUnosa(r.LevelCm),
			LowCm: centimetriIzUnosa(r.LowCm), HighCm: centimetriIzUnosa(r.HighCm),
			Method: strings.TrimSpace(r.Method), Series: strings.TrimSpace(r.Series),
			Source: strings.TrimSpace(r.Source), Note: strings.TrimSpace(r.Note),
			ComputedOn: strings.TrimSpace(r.ComputedOn)}
		if p.LowCm == nil || p.HighCm == nil {
			p.LowCm, p.HighCm = nil, nil
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Years < out[j].Years })
	return out
}

// redakEkstrema je redak popisa „Zabilježeni ekstremi” kako ga obrazac pošalje
type redakEkstrema struct {
	Kind    string `json:"kind"`
	LevelCm string `json:"level_cm"`
	OnDate  string `json:"on_date"`
	Quality string `json:"quality"`
	Source  string `json:"source"`
	Method  string `json:"method"`
	Note    string `json:"note"`
}

// parseExtremes čita zabilježene ekstreme iz obrasca. Redak bez vodostaja i
// bez datuma je prazan i preskače se.
func parseExtremes(raw string) []models.StationExtreme {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var in []redakEkstrema
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return nil
	}
	var out []models.StationExtreme
	for _, r := range in {
		e := models.StationExtreme{Kind: strings.ToUpper(strings.TrimSpace(r.Kind)),
			OnDate: strings.TrimSpace(r.OnDate), Quality: strings.ToUpper(strings.TrimSpace(r.Quality)),
			Source: strings.TrimSpace(r.Source), Method: strings.TrimSpace(r.Method),
			Note: strings.TrimSpace(r.Note)}
		e.LevelCm = centimetriIzUnosa(r.LevelCm)
		if e.Kind != models.ExtremeMin {
			e.Kind = models.ExtremeMax
		}
		if e.LevelCm == nil && e.OnDate == "" {
			continue
		}
		out = append(out, e)
	}
	return out
}
