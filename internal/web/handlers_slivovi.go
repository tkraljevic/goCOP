package web

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/service"
	"gocop/internal/snijeg"
)

// Registar meteoroloških postaja: izvedene točke (kvazi-kišomjeri) na kojima
// se za prognozu čitaju oborina i snijeg, po slivovima i visinskim pojasima,
// i stvarni kišomjeri koji mjere. Stranica je popis s kartom na kojoj se
// točke premještaju kao točke toka na karti vodotoka; obrazac je puna
// stranica kao i kod ostalih registara.

type SlivoviHandler struct {
	svc          func() *service.KisomjerService
	watercourses *service.WatercourseService
	stations     *service.StationService
	tmpl         func(string) *template.Template
	karta        func() KartaPostavke
	kisa         func(context.Context) kisaSlivovaPodaci // nil: kiša se na ovom čvoru ne računa
	snijeg       func() *snijeg.Izvor                    // nil: snijeg na tlu se ne prikazuje
}

// SetKisa daje stranici kišu po međuslivovima, istu kao na Naslovnoj
func (h *SlivoviHandler) SetKisa(f func(context.Context) kisaSlivovaPodaci) { h.kisa = f }

func NewSlivoviHandler(svc func() *service.KisomjerService, watercourses *service.WatercourseService,
	stations *service.StationService, tmpl func(string) *template.Template, karta func() KartaPostavke) *SlivoviHandler {
	return &SlivoviHandler{svc: svc, watercourses: watercourses, stations: stations, tmpl: tmpl, karta: karta}
}

// SkupinaKisomjera su točke jednog sliva: izvedene točke i pravi kišomjeri
type SkupinaKisomjera struct {
	Sliv            models.Sliv
	Tocke           []KarticaKisomjera // izvedene točke
	Stvarni         []KarticaKisomjera // pravi kišomjeri
	Tezina          float64            // zbroj težina aktivnih točaka; oko 1 kad je sliv pokriven
	UPrognozi       []string           // letve čija dnevna prognoza čita kišu ovog međusliva
	UPrognoziTocaka int
	Kisa            *RedakSliva  // kiša sada; nil kad se ne računa
	Snijeg          *SnijegSliva // snijeg na tlu u alpskom međuslivu; nil drugdje
}

// KarticaKisomjera je postaja na popisu s odgovorom čita li je prognoza.
type KarticaKisomjera struct {
	models.Kisomjer
	UPrognozi bool
	Razlog    string // zašto ne ulazi
}

// karticaKisomjera odlučuje ulazi li postaja u dnevnu prognozu
func karticaKisomjera(t models.Kisomjer, slivovi map[string][]string) KarticaKisomjera {
	tezina := 0.0
	if t.Tezina != nil {
		tezina = *t.Tezina
	}
	u, razlog := prognoza.UlaziUPrognozu(t.JeStvarni(), t.Aktivan, t.Sliv, tezina, slivovi)
	return KarticaKisomjera{Kisomjer: t, UPrognozi: u, Razlog: razlog}
}

type SlivoviPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	ActiveNav      string
	SuccessMessage string
	ErrorMessage   string
	ViewAsBanner

	Skupine []SkupinaKisomjera
	// Kiša po međuslivovima, jača prva; KisaGreska kad izvor ne odgovori
	Kisa       []RedakSliva
	KisaGreska string
	// KisaGrafovi su zbirne krivulje međuslivova iznad praga
	KisaGrafovi []GrafKise
	Izvedenih   int
	Stvarnih    int
	UPrognozi   int
	Ukupno      int
	Aktivnih    int
	Pojasi      []string
	Koraci      []string

	Karta       KartaPostavke
	TockeJSON   template.JS
	RijekeJSON  template.JS
	SlivoviJSON template.JS
	LetveJSON   template.JS

	// obrazac
	Tocka         models.Kisomjer
	Slivovi       []models.Sliv
	Letve         []models.Station // za izbor letve uz koju stvarni kišomjer stoji
	SlivoviGreska string           // poruka kad popis međuslivova nije pročitan
	LetveGreska   string           // poruka kad popis letava nije pročitan
	IsEdit        bool
}

// kisomjerNaKarti je točka kako je karta prima
type kisomjerNaKarti struct {
	Code    string   `json:"code"`
	Naziv   string   `json:"naziv"`
	Sliv    string   `json:"sliv"`
	Pojas   string   `json:"pojas"`
	Lat     float64  `json:"lat"`
	Lon     float64  `json:"lon"`
	Visina  *float64 `json:"visina,omitempty"`
	Km2     *float64 `json:"km2,omitempty"`
	Tezina  *float64 `json:"tezina,omitempty"`
	Aktivan bool     `json:"aktivan"`
	EditURL string   `json:"edit_url"`
	Vrsta   string   `json:"vrsta"`
	Izvor   string   `json:"izvor,omitempty"`
	Korak   string   `json:"korak,omitempty"`
	// UPrognozi javlja čita li dnevni model kišu točke
	UPrognozi bool `json:"u_prognozi"`
}

func (h *SlivoviHandler) pageData(r *http.Request) SlivoviPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	var kp KartaPostavke
	if h.karta != nil {
		kp = h.karta()
	}
	return SlivoviPageData{
		CurrentUser:    currUser,
		Permissions:    perms,
		ActiveNav:      "slivovi",
		SuccessMessage: r.URL.Query().Get("success"),
		ErrorMessage:   r.URL.Query().Get("error"),
		ViewAsBanner:   viewBanner(r),
		Pojasi:         models.KisomjerPojasi,
		Koraci:         models.KisomjerKoraci,
		Karta:          kp,
	}
}

// ShowSlivovi prikazuje registar: kartu i popis po slivovima
func (h *SlivoviHandler) ShowSlivovi(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	svc := h.svc()
	if svc == nil {
		http.Error(w, "Registar kišomjera nije uključen", http.StatusServiceUnavailable)
		return
	}

	kisa := kisaUsporedno(ctx, h.kisa)
	tocke, err := svc.ListKisomjeri(ctx)
	if err != nil {
		data.ErrorMessage = err.Error()
	}
	slivovi, _ := svc.ListSlivovi(ctx)
	data.Slivovi = slivovi

	// skupine po slivu; točke bez poznatog sliva idu na kraj. Pravi
	// kišomjeri stoje u svom međuslivu uz izvedene točke, ali ne ulaze u
	// zbroj težina — ne predstavljaju dio sliva nego svoje mjesto.
	uPrognozi := prognoza.SlivoviUPrognozi()
	imena := h.imenaLetvi(r)
	var redom []*SkupinaKisomjera
	poOznaci := map[string]*SkupinaKisomjera{}
	for _, m := range slivovi {
		s := &SkupinaKisomjera{Sliv: m}
		for _, l := range uPrognozi[m.Oznaka] {
			if ime := imena[l]; ime != "" {
				l = ime
			}
			s.UPrognozi = append(s.UPrognozi, l)
		}
		poOznaci[m.Oznaka] = s
		redom = append(redom, s)
	}
	ostale := &SkupinaKisomjera{Sliv: models.Sliv{Naziv: "Bez međusliva"}}
	for _, t := range tocke {
		data.Ukupno++
		if t.Aktivan {
			data.Aktivnih++
		}
		k := karticaKisomjera(t, uPrognozi)
		s, ima := poOznaci[t.Sliv]
		if !ima {
			s = ostale
		}
		if k.UPrognozi {
			data.UPrognozi++
			s.UPrognoziTocaka++
		}
		if t.JeStvarni() {
			data.Stvarnih++
			s.Stvarni = append(s.Stvarni, k)
			continue
		}
		data.Izvedenih++
		s.Tocke = append(s.Tocke, k)
		if ima && t.Aktivan && t.Tezina != nil {
			s.Tezina += *t.Tezina
		}
	}
	kp := <-kisa
	data.Kisa, data.KisaGreska = kisaPoMedjuslivovima(kp, poOznaci)
	data.KisaGrafovi = grafoviKise(kp, time.Now())
	h.dodajSnijeg(poOznaci, time.Now())
	for _, s := range redom {
		data.Skupine = append(data.Skupine, *s)
	}
	if len(ostale.Tocke)+len(ostale.Stvarni) > 0 {
		data.Skupine = append(data.Skupine, *ostale)
	}

	var naKarti []kisomjerNaKarti
	for _, t := range tocke {
		if !t.ImaKoordinate() {
			continue
		}
		naKarti = append(naKarti, kisomjerNaKarti{Code: t.Code, Naziv: t.Naziv, Sliv: t.Sliv, Pojas: t.Pojas,
			Lat: t.Latitude, Lon: t.Longitude, Visina: t.Visina, Km2: t.Km2, Tezina: t.Tezina, Aktivan: t.Aktivan,
			EditURL: "/slivovi/kisomjer/" + t.Code + "/edit", Vrsta: vrstaZaKartu(t), Izvor: t.Izvor, Korak: t.Korak,
			UPrognozi: karticaKisomjera(t, uPrognozi).UPrognozi})
	}
	if b, err := json.Marshal(naKarti); err == nil {
		data.TockeJSON = template.JS(b)
	}
	data.RijekeJSON = h.rijekeJSON(r)
	data.SlivoviJSON = slivoviJSON(slivovi)
	data.LetveJSON = h.letveJSON(r)

	if err := h.tmpl("slivovi.html").ExecuteTemplate(w, "slivovi.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// imenaLetvi vraća nazive letvi po šifri, za popis letvi u prognozi
func (h *SlivoviHandler) imenaLetvi(r *http.Request) map[string]string {
	out := map[string]string{}
	if h.stations == nil {
		return out
	}
	if postaje, err := h.stations.ListStations(r.Context(), "", "", "", false); err == nil {
		for _, s := range postaje {
			out[s.Code] = s.Name
		}
	}
	return out
}

// sveLetve je popis letvi za izbor u obrascu kišomjera; bez popisa izbor
// ostaje prazan.
func (h *SlivoviHandler) sveLetve(r *http.Request) []models.Station {
	letve, err := h.sveLetveIliGreska(r)
	if err != nil {
		return nil
	}
	return letve
}

func (h *SlivoviHandler) sveLetveIliGreska(r *http.Request) ([]models.Station, error) {
	if h.stations == nil {
		return nil, nil
	}
	return h.stations.ListStations(r.Context(), "", "", "", false)
}

// vrstaZaKartu: zapis bez vrste je izvedena točka
func vrstaZaKartu(t models.Kisomjer) string {
	if t.JeStvarni() {
		return models.KisomjerStvarni
	}
	return models.KisomjerIzvedeni
}

// letveJSON slaže vodomjerne postaje s koordinatama za kartu
func (h *SlivoviHandler) letveJSON(r *http.Request) template.JS {
	if h.stations == nil {
		return ""
	}
	postaje, err := h.stations.ListStations(r.Context(), "", "", "", false)
	if err != nil {
		return ""
	}
	var stavke []WatercourseStationMapItem
	for _, s := range postaje {
		if !s.ImaKoordinate() {
			continue
		}
		id := s.ID.String()
		stavke = append(stavke, WatercourseStationMapItem{ID: id, Name: s.Name, Stationing: s.Stationing,
			Country: s.Zemlja(), Lat: s.Latitude, Lon: s.Longitude, DetailURL: "/stations/" + id})
	}
	if len(stavke) == 0 {
		return ""
	}
	b, err := json.Marshal(stavke)
	if err != nil {
		return ""
	}
	return template.JS(b)
}

// rijekeJSON slaže tokove svih vodotoka koji imaju geometriju u jednu zbirku
func (h *SlivoviHandler) rijekeJSON(r *http.Request) template.JS {
	if h.watercourses == nil {
		return ""
	}
	vode, err := h.watercourses.ListWatercourses(r.Context(), "", "", false)
	if err != nil {
		return ""
	}
	var features []json.RawMessage
	for _, v := range vode {
		if !v.HasGeometry() {
			continue
		}
		var fc struct {
			Features []json.RawMessage `json:"features"`
		}
		if json.Unmarshal([]byte(v.Geometry), &fc) == nil {
			features = append(features, fc.Features...)
		}
	}
	if len(features) == 0 {
		return ""
	}
	b, err := json.Marshal(struct {
		Type     string            `json:"type"`
		Features []json.RawMessage `json:"features"`
	}{"FeatureCollection", features})
	if err != nil {
		return ""
	}
	return template.JS(b)
}

// slivoviJSON slaže poligone slivova u zbirku značajki s oznakom i nazivom
func slivoviJSON(ms []models.Sliv) template.JS {
	type feature struct {
		Type       string          `json:"type"`
		Properties map[string]any  `json:"properties"`
		Geometry   json.RawMessage `json:"geometry"`
	}
	var features []feature
	for _, m := range ms {
		if !m.HasGeometry() {
			continue
		}
		var g json.RawMessage
		if json.Unmarshal([]byte(m.Geometry), &g) != nil {
			continue
		}
		// prihvati i cijelu značajku i golu geometriju
		var f struct {
			Type     string          `json:"type"`
			Geometry json.RawMessage `json:"geometry"`
		}
		if json.Unmarshal(g, &f) == nil && f.Type == "Feature" && len(f.Geometry) > 0 {
			g = f.Geometry
		}
		props := map[string]any{"oznaka": m.Oznaka, "naziv": m.Naziv}
		if m.Km2 != nil {
			props["km2"] = *m.Km2
		}
		features = append(features, feature{"Feature", props, g})
	}
	if len(features) == 0 {
		return ""
	}
	b, err := json.Marshal(struct {
		Type     string    `json:"type"`
		Features []feature `json:"features"`
	}{"FeatureCollection", features})
	if err != nil {
		return ""
	}
	return template.JS(b)
}

// ShowKisomjerForm prikazuje obrazac za novu točku ili izmjenu postojeće
func (h *SlivoviHandler) ShowKisomjerForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		http.Error(w, "Registar kišomjera uređuje globalni administrator", http.StatusForbidden)
		return
	}
	svc := h.svc()
	if svc == nil {
		http.Error(w, "Registar kišomjera nije uključen", http.StatusServiceUnavailable)
		return
	}
	data.Tocka.Aktivan = true
	if code := r.PathValue("code"); code != "" {
		t, err := svc.GetKisomjer(r.Context(), code)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if t == nil {
			http.NotFound(w, r)
			return
		}
		data.Tocka = *t
		data.IsEdit = true
	} else {
		if m := r.URL.Query().Get("sliv"); m != "" {
			data.Tocka.Sliv = m
		}
		if r.URL.Query().Get("vrsta") == models.KisomjerStvarni {
			data.Tocka.Vrsta = models.KisomjerStvarni
		}
	}
	h.popuniIzboreObrasca(r, svc, &data)
	if err := h.tmpl("kisomjer_form.html").ExecuteTemplate(w, "kisomjer_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// popuniIzboreObrasca puni padajuće izbore međuslivova i letava i čuva već
// upisane vrijednosti kad se popis ne da pročitati.
func (h *SlivoviHandler) popuniIzboreObrasca(r *http.Request, svc *service.KisomjerService, data *SlivoviPageData) {
	slivovi, err := svc.ListSlivovi(r.Context())
	if err != nil {
		data.SlivoviGreska = porukaGreskePopisa("međuslivova", data.Tocka.Sliv != "")
	}
	data.Slivovi = zadrziSliv(slivovi, data.Tocka.Sliv)

	letve, err := h.sveLetveIliGreska(r)
	if err != nil {
		data.LetveGreska = porukaGreskePopisa("letava", data.Tocka.Letva != "")
	}
	data.Letve = zadrziLetvu(letve, data.Tocka.Letva)
}

func porukaGreskePopisa(sto string, imaUpisano bool) string {
	if imaUpisano {
		return "Popis " + sto + " sada se ne može pročitati; već upisana vrijednost ostaje u izboru."
	}
	return "Popis " + sto + " sada se ne može pročitati."
}

func zadrziSliv(slivovi []models.Sliv, oznaka string) []models.Sliv {
	if oznaka == "" {
		return slivovi
	}
	for _, s := range slivovi {
		if s.Oznaka == oznaka {
			return slivovi
		}
	}
	return append(slivovi, models.Sliv{Oznaka: oznaka})
}

func zadrziLetvu(letve []models.Station, sifra string) []models.Station {
	if sifra == "" {
		return letve
	}
	for _, l := range letve {
		if l.Code == sifra {
			return letve
		}
	}
	return append(letve, models.Station{Code: sifra, Name: sifra})
}

// kisomjerIzZahtjeva čita točku iz JSON tijela ili običnog obrasca
func kisomjerIzZahtjeva(r *http.Request) (*models.Kisomjer, error) {
	var k models.Kisomjer
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&k); err != nil {
			return nil, fmt.Errorf("neispravan JSON")
		}
		return &k, nil
	}
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	k.Code = r.FormValue("code")
	k.Naziv = r.FormValue("naziv")
	k.Sliv = r.FormValue("sliv")
	k.Pojas = r.FormValue("pojas")
	k.Napomena = r.FormValue("napomena")
	k.Vrsta = r.FormValue("vrsta")
	k.Izvor = r.FormValue("izvor")
	k.IzvorSifra = r.FormValue("izvor_sifra")
	k.Korak = r.FormValue("korak")
	k.Letva = r.FormValue("letva")
	k.Aktivan = r.FormValue("aktivan") != "" && r.FormValue("aktivan") != "0"
	broj := func(ime string) (float64, bool, error) {
		v := strings.TrimSpace(strings.ReplaceAll(r.FormValue(ime), ",", "."))
		if v == "" {
			return 0, false, nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, false, fmt.Errorf("polje %s nije broj", ime)
		}
		return f, true, nil
	}
	var err error
	if k.Latitude, _, err = broj("lat"); err != nil {
		return nil, err
	}
	if k.Longitude, _, err = broj("lon"); err != nil {
		return nil, err
	}
	for ime, cilj := range map[string]**float64{"visina": &k.Visina, "srednja_visina": &k.SrednjaVisina, "km2": &k.Km2, "tezina": &k.Tezina} {
		v, ima, err := broj(ime)
		if err != nil {
			return nil, err
		}
		if ima {
			f := v
			*cilj = &f
		}
	}
	return &k, nil
}

func (h *SlivoviHandler) odgovori(w http.ResponseWriter, r *http.Request, err error, uspjeh, natrag string) {
	if err != nil {
		if wantsPage(r) {
			redirectWith(w, r, natrag, "error", err.Error())
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if wantsPage(r) {
		redirectWith(w, r, "/slivovi", "success", uspjeh)
		return
	}
	writeJSON(w, map[string]any{"success": true, "message": uspjeh})
}

// HandleCreate upisuje novu točku
func (h *SlivoviHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	k, err := kisomjerIzZahtjeva(r)
	if err == nil {
		err = h.svc().CreateKisomjer(r.Context(), perms, k)
	}
	h.odgovori(w, r, err, "Kišomjer je upisan.", "/slivovi/kisomjer/new")
}

// HandleUpdate mijenja točku
func (h *SlivoviHandler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	k, err := kisomjerIzZahtjeva(r)
	natrag := "/slivovi"
	if err == nil {
		natrag = "/slivovi/kisomjer/" + k.Code + "/edit"
		err = h.svc().UpdateKisomjer(r.Context(), perms, k)
	}
	h.odgovori(w, r, err, "Kišomjer je izmijenjen.", natrag)
}

// HandleDelete briše točku
func (h *SlivoviHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	var code string
	if jsonTijelo(r) {
		var req struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		code = req.Code
	} else {
		code = r.FormValue("code")
	}
	err := h.svc().DeleteKisomjer(r.Context(), perms, code)
	h.odgovori(w, r, err, "Kišomjer je obrisan.", "/slivovi")
}

// HandlePolozaji sprema položaje točaka premještenih na karti
func (h *SlivoviHandler) HandlePolozaji(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	var req struct {
		Tocke []service.Polozaj `json:"tocke"`
	}
	if !jsonTijelo(r) {
		http.Error(w, "Položaji se šalju kao JSON (Content-Type: application/json)", http.StatusUnsupportedMediaType)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Neispravan JSON", http.StatusBadRequest)
		return
	}
	n, err := h.svc().PomakniKisomjere(r.Context(), perms, req.Tocke)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true, "premjesteno": n,
		"message": fmt.Sprintf("Spremljeno: %d %s.", n, models.UzBrojHR(n, "premještena točka", "premještene točke", "premještenih točaka"))})
}

// HandleSliv upisuje ili mijenja sliv (oznaka, naziv, površina, poligon)
func (h *SlivoviHandler) HandleSliv(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	var m models.Sliv
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			http.Error(w, "Neispravan JSON", http.StatusBadRequest)
			return
		}
	} else {
		m.Oznaka, m.Naziv = r.FormValue("oznaka"), r.FormValue("naziv")
		m.Geometry, m.Napomena = r.FormValue("geometry"), r.FormValue("napomena")
		if v := strings.TrimSpace(strings.ReplaceAll(r.FormValue("km2"), ",", ".")); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				m.Km2 = &f
			}
		}
	}
	if strings.TrimSpace(m.Geometry) != "" {
		var js json.RawMessage
		if json.Unmarshal([]byte(m.Geometry), &js) != nil {
			http.Error(w, "Neispravan GeoJSON sliva", http.StatusBadRequest)
			return
		}
	}
	err := h.svc().UpsertSliv(r.Context(), perms, &m)
	h.odgovori(w, r, err, "Sliv je upisan.", "/slivovi")
}

// HandleDeleteSliv briše sliv
func (h *SlivoviHandler) HandleDeleteSliv(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	err := h.svc().DeleteSliv(r.Context(), perms, r.FormValue("oznaka"))
	h.odgovori(w, r, err, "Sliv je obrisan.", "/slivovi")
}

// HandleListAPI vraća točke i slivove u JSON obliku, za preuzimanje oborina
func (h *SlivoviHandler) HandleListAPI(w http.ResponseWriter, r *http.Request) {
	svc := h.svc()
	if svc == nil {
		http.Error(w, "Registar kišomjera nije uključen", http.StatusServiceUnavailable)
		return
	}
	tocke, err := svc.ListKisomjeri(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	ms, _ := svc.ListSlivovi(r.Context())
	if r.URL.Query().Get("geometrija") == "" {
		for i := range ms {
			ms[i].Geometry = ""
		}
	}
	writeJSON(w, map[string]any{"success": true, "kisomjeri": tocke, "slivovi": ms})
}

// kisaPoMedjuslivovima slaže tablicu kiše: jača kiša prva, pa ono gdje je
// palo i dolazi više. Svaki međusliv dobije i svoj redak u zaglavlju.
func kisaPoMedjuslivovima(k *kisaSlivovaPodaci, skupine map[string]*SkupinaKisomjera) ([]RedakSliva, string) {
	if k == nil {
		return nil, ""
	}
	slivovi := slices.Clone(k.Slivovi)
	slices.SortStableFunc(slivovi, func(a, b SlivUKisi) int {
		return cmp.Or(cmp.Compare(b.Razina, a.Razina), cmp.Compare(b.Palo24+b.BaremDolazi48(), a.Palo24+a.BaremDolazi48()))
	})
	var out []RedakSliva
	for _, s := range slivovi {
		r := redakSliva(s)
		out = append(out, r)
		if sk := skupine[s.Sliv]; sk != nil {
			sk.Kisa = &r
		}
	}
	if len(out) == 0 && k.Greska != "" {
		return nil, k.Greska
	}
	return out, ""
}
