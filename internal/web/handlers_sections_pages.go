package web

import (
	"context"
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/service"
)

// Stranice registra dionica: jedna dionica sa svime što se na nju veže, i
// obrazac. Dionica je središnji zapis programa — na nju se vežu vodomjeri,
// teritorij, objekti, nasipi i ljudi — pa joj puna stranica pripada više
// nego ijednom drugom registru.

// PartView je poddionica s razriješenim vezama za prikaz
type PartView struct {
	models.SectionPart
	Stations    []models.Station
	Territories []models.SectionTerritory
	Criteria    []models.GaugeItem // zapisi iz dokumentacije koji nisu postaje
	Rows        []EmbankmentRow    // nasipi s objektima koji na njima leže, kao u Privitku
	// LetveBlokovi su pragovi, kota nule i ekstremi letvi ove poddionice,
	// povučeni s letve. Stoje ovdje jer letva pripada poddionici; ista letva na
	// dvije poddionice iscrtava se jednom, a drugi put kao kratka uputa.
	LetveBlokovi []LetvaBlok
}

// SectionPageData je stranica jedne dionice ili njezina obrasca
type SectionPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	Section     models.Section
	Parts       []PartView
	Episodes    []models.DefenseEpisode // epizode obrane na ovoj dionici, najnovija prva
	OpenEpisode *models.DefenseEpisode  // obrana koja upravo traje, ako je ima
	// Stanje obrane iz ovjerenih akata: stadij koji vrijedi i niži u
	// pozadini; najavljeni akti još nisu stupili na snagu
	StanjeObrane   models.StanjeObrane
	NajavljeniAkti []models.Akt
	// NaloziIzvodjaca su nalozi svih firmi na dionici iz dnevnika A.02, za
	// odjeljak „Radovi izvođača na dionici” (Odluke (22. 11. 2026.))
	NaloziIzvodjaca    []models.NalogIzvodjacu
	Gauge              *models.Station // letva po kojoj se dionica vodi
	LetveNecitljive    bool
	UgrozenoNecitljivo bool
	SukobNoveDionice   *models.SukobNoveDionice
	SukobNecitljiv     bool
	CanEdit            bool
	// Sazetak kaže koji dijelovi trake na vrhu nose nešto što se ne vidi niže.
	Sazetak SazetakDionice
	// Kartica su glava i desni stupac kartice dionice, složeni riječima
	Kartica KarticaDionice
	// PredlozenaSifra je prvi slobodan broj u odabranom području; upisuje se u
	// obrazac unaprijed jer se dionice unose u nizu.
	PredlozenaSifra string

	// obrazac
	Sectors         []models.Sector
	Areas           []models.Area
	IsEdit          bool
	Watercourses    []models.Watercourse
	Stations        []models.Station
	Structures      []models.Structure             // objekti svih područja koji nisu nasipi
	ObjectKinds     []struct{ Code, Label string } // vrste novog objekta iz retka dionice
	WaterKinds      []string                       // vrste nove vode iz retka dionice
	CanAddWater     bool                           // registar voda mijenja globalni administrator
	Embankments     []models.Structure             // nasipi i brane područja
	Counties        []models.County
	StationingKinds []string
	Banks           []struct{ Code, Label string }
	SectionJSON     template.JS // dionica za obrazac
	TerritoryLabels template.JS // ključ → naziv, za čipove u obrascu

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// OpisNasipa izvlači kratki prvi redak opisa nasipa ili brane, bez oznaka
// oblikovanja, za razlikovanje istoimenih u izborniku obrasca dionice.
func (d SectionPageData) OpisNasipa(notes string) string {
	return kratkiOpisNasipa(notes)
}

// VodaNasipa vraća naziv vodotoka za šifru vode nasipa ili brane; ako voda
// nije u popisu obrasca, vraća samu šifru.
func (d SectionPageData) VodaNasipa(code string) string {
	code = strings.TrimSpace(code)
	if code == "" {
		return ""
	}
	for _, w := range d.Watercourses {
		if w.Code == code && strings.TrimSpace(w.OfficialName) != "" {
			return strings.TrimSpace(w.OfficialName)
		}
	}
	return code
}

// kratkiOpisNasipa vraća prvi neprazan redak opisa bez oznaka Markdowna,
// skraćen na najviše 60 znakova.
func kratkiOpisNasipa(notes string) string {
	for _, red := range strings.Split(notes, "\n") {
		s := strings.TrimLeft(strings.TrimSpace(red), "#-*+> ")
		s = strings.NewReplacer("*", "", "_", "", "`", "").Replace(s)
		s = strings.Join(strings.Fields(s), " ")
		if s == "" {
			continue
		}
		r := []rune(s)
		if len(r) > 60 {
			return strings.TrimSpace(string(r[:60])) + "…"
		}
		return s
	}
	return ""
}

// SetStructureService daje rukovatelju registar objekata
func (h *SectionsHandler) SetStructureService(structures *service.StructureService) {
	h.structureService = structures
}

// SetWatercourseService daje rukovatelju registar voda
func (h *SectionsHandler) SetWatercourseService(waters *service.WatercourseService) {
	h.watercourseService = waters
}

// SetPageTemplates daje rukovatelju predloške stranica i servise koje one trebaju
func (h *SectionsHandler) SetPageTemplates(detail, form *template.Template,
	stations *service.StationService, territories *service.TerritoryService) {
	h.tmplDetail = detail
	h.tmplForm = form
	h.stationService = stations
	h.territoryService = territories
}

func (h *SectionsHandler) pageData(r *http.Request) SectionPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return SectionPageData{
		CurrentUser: currUser, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "sections", ViewAsBanner: viewBanner(r),
		StationingKinds: hydro.StationingKinds, Banks: models.Banks,
	}
}

// ShowSection prikazuje jednu dionicu sa svime što se na nju veže
func (h *SectionsHandler) ShowSection(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !h.napuniDionicu(r, &data) {
		http.NotFound(w, r)
		return
	}
	h.ucitajSukobDionice(r.Context(), &data)
	if err := h.tmplDetail.ExecuteTemplate(w, "section_detail.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ucitajSukobDionice za upravu provjerava je li dionica upisana nezavisno na
// više računala prije razmjene.
func (h *SectionsHandler) ucitajSukobDionice(ctx context.Context, data *SectionPageData) {
	if !h.sectionService.CanCreateSectionInArea(data.Permissions, data.Section.SectorID, data.Section.AreaID) {
		return
	}
	sukob, err := h.sectionService.SukobNoveDionice(ctx, data.Section.Code)
	if err != nil {
		h.greske.zapisi(time.Now(), "dionica_sukob", "dionica %s: provjera nezavisnih upisa: %v", data.Section.Code, err)
		data.SukobNecitljiv = true
		return
	}
	data.SukobNoveDionice = sukob
}

// napuniDionicu skuplja dionicu sa svime što se na nju veže — isto za
// stranicu i za izvoz; false kad dionice nema
func (h *SectionsHandler) napuniDionicu(r *http.Request, data *SectionPageData) bool {
	ctx := r.Context()
	sec, err := h.sectionService.GetSectionWithDetails(strings.TrimSpace(r.PathValue("code")))
	if err != nil || sec == nil {
		return false
	}
	data.Section = *sec
	data.CanEdit = h.sectionService.CanEditSection(data.Permissions, sec)

	// registri koje poddionice spominju, dohvaćeni jednom
	var stationByID map[string]models.Station
	var terrByKey map[string]models.SectionTerritory
	stationByID, data.LetveNecitljive = h.letveDionice(ctx, sec.Code)
	terrByKey, data.UgrozenoNecitljivo = h.ugrozenoDionice(ctx, sec.Code)
	for _, p := range sec.Parts {
		v := PartView{SectionPart: p, Rows: embankmentRows(p)}
		for _, id := range p.StationIDs {
			if s, ok := stationByID[id]; ok {
				v.Stations = append(v.Stations, s)
			}
		}
		// naselja uz svoj nasip; naselja bez nasipa uz nasipe s kvačicom i
		// u retku „Bez nasipa”, kako kaže rasporediUgrozeno
		v.Rows, v.Territories = rasporediUgrozeno(v.Rows, p, terrByKey)
		for _, g := range p.Gauges {
			if !g.IsGauge() || !coveredBy(v.Stations, g) {
				v.Criteria = append(v.Criteria, g)
			}
		}
		data.Parts = append(data.Parts, v)
	}

	if h.episodeService != nil {
		data.Episodes, _ = h.episodeService.List(ctx, sec.Code)
		imena := map[string]string{}
		for i := range data.Episodes {
			e := &data.Episodes[i]
			e.DeclaredByName = h.imeDjelatnika(imena, e.DeclaredBy)
			e.EndedByName = h.imeDjelatnika(imena, e.EndedBy)
			if e.IsOpen() && data.OpenEpisode == nil {
				kopija := *e
				data.OpenEpisode = &kopija
			}
		}
	}
	data.StanjeObrane, data.NajavljeniAkti = h.obranaIzAkata(ctx, sec)
	data.NaloziIzvodjaca = h.naloziIzvodjaca(ctx, data.Permissions, sec.Code)
	// Obrana se proglašava uz letvu, ondje gdje se vodostaj i čita. Stranica
	// dionice pokazuje obranu koja traje i upućuje na letvu, ali je ne
	// proglašava — jedan te isti stupanj vrijedi za sve dionice koje se po toj
	// letvi vode, pa mu je mjesto ondje, a ne na svakoj dionici posebno.
	napuniLetveBlokove(data.Parts)
	data.Sazetak = sazetakDionice(data.Section, data.Parts)
	data.Kartica = karticaDionice(data.Section, data.Parts, terrByKey)
	for _, p := range data.Parts {
		if len(p.Stations) > 0 {
			st := p.Stations[0]
			data.Gauge = &st
			break
		}
	}
	return true
}

func (h *SectionsHandler) letveDionice(ctx context.Context, code string) (map[string]models.Station, bool) {
	stationByID := map[string]models.Station{}
	if h.stationService == nil {
		return stationByID, false
	}
	st, err := h.stationService.GetSectionStations(ctx, code)
	if err != nil {
		log.Printf("dionica %s: letve nisu pročitane: %v", code, err)
		return stationByID, true
	}
	for _, s := range st {
		stationByID[s.ID.String()] = s
	}
	return stationByID, false
}

func (h *SectionsHandler) ugrozenoDionice(ctx context.Context, code string) (map[string]models.SectionTerritory, bool) {
	terrByKey := map[string]models.SectionTerritory{}
	if h.territoryService == nil {
		return terrByKey, false
	}
	terr, err := h.territoryService.GetSectionTerritories(ctx, code)
	if err != nil {
		log.Printf("dionica %s: ugroženo područje nije pročitano: %v", code, err)
		return terrByKey, true
	}
	for _, t := range terr {
		terrByKey[models.PartTerritory{CountyID: t.CountyID, MunicipalityID: t.MunicipalityID, SettlementID: t.SettlementID}.Key()] = t
	}
	return terrByKey, false
}

func (h *SectionsHandler) zaglavljeDionice(data SectionPageData) ZaglavljeIzvoza {
	t := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: t.OrgName, Sektor: data.Section.SectorID, Datum: time.Now().In(models.Zagreb)}
	if t.HasLogo() && t.LogoMime == "image/png" {
		z.LogoPNG = t.Logo
	}
	if sektori, err := h.userService.ListSectors(); err == nil {
		for _, sk := range sektori {
			if sk.ID == data.Section.SectorID {
				z.Odjel, z.Centar = sk.VgoName, sk.CenterCop
				z.Mjesto = strings.TrimSpace(strings.TrimPrefix(sk.CenterCop, t.CenterShort))
			}
		}
	}
	if data.Section.AreaName != "" {
		z.Centar = strings.TrimSpace(z.Centar + " · BP " + strconv.Itoa(data.Section.AreaID) + " " + data.Section.AreaName)
	}
	return z
}

// IzvoziDionicu piše karticu dionice kao .xlsx: sve što je na stranici,
// složeno za ispis na A4
func (h *SectionsHandler) IzvoziDionicu(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !h.napuniDionicu(r, &data) {
		http.NotFound(w, r)
		return
	}
	if data.LetveNecitljive || data.UgrozenoNecitljivo {
		http.Error(w, "Podaci o letvama ili ugroženom području dionice sada se ne daju pročitati, pa izvoz nije izrađen. Pokušaj ponovno za koji trenutak.", http.StatusServiceUnavailable)
		return
	}
	z := h.zaglavljeDionice(data)
	posaljiXLSX(w, "dionica-"+strings.ReplaceAll(data.Section.Code, ".", "-")+".xlsx", KnjigaDionice(data, z))
}

// imeDjelatnika razrješava identifikator u ime, pamteći već potražene da se
// isti čovjek ne dohvaća za svaku epizodu iznova.
func (h *SectionsHandler) imeDjelatnika(cache map[string]string, id string) string {
	if id == "" || h.userService == nil {
		return ""
	}
	if ime, ok := cache[id]; ok {
		return ime
	}
	ime := ""
	if uid, err := uuid.Parse(id); err == nil {
		if u, err := h.userService.GetUserByID(uid); err == nil && u != nil {
			ime = u.FullName
		}
	}
	cache[id] = ime
	return ime
}

// coveredBy javlja je li vodomjer iz dokumentacije već prikazan kao postaja
func coveredBy(stations []models.Station, g models.GaugeItem) bool {
	name, _ := hydro.ParseStationName(g.StationName)
	key := hydro.StationKey(name)
	if key == "" {
		key = hydro.StationKey(g.StationName)
	}
	for _, s := range stations {
		if hydro.StationKey(s.Name) == key || strings.EqualFold(strings.TrimSpace(s.SourceName), strings.TrimSpace(g.StationName)) {
			return true
		}
	}
	return false
}

// ShowSectionForm prikazuje obrazac za novu dionicu ili izmjenu postojeće
// LetvaBlok nosi ono što zajednički predlošci trebaju o jednoj letvi. Imena
// polja su ista kao na kartici letve, pa isti predložak radi s oboje.
type LetvaBlok struct {
	Station     models.Station
	PragoviKote []PragKota

	// Ovo dvoje dolazi iz arhive i na kartici dionice stoji prazno: pragovi se
	// računaju iz same postaje, a krajnosti iz niza traže arhivsku bazu i
	// sažetak po letvi. Polja postoje da zajednički predložak radi s oboje —
	// prazno znači da se taj dio ne iscrtava, a potpuna slika je na kartici
	// letve, kamo i vodi poveznica u zaglavlju.
	KrajnostiIzNiza       []models.KrajnostIzNiza
	KrajnostiIzostavljeno string
	VisiVrh               *models.VisiVrh

	// Ponovljena znači da je ista letva već iscrtana uz raniju poddionicu, pa
	// se ovdje pokazuje samo uputa.
	Ponovljena bool

	// Sazeto sklapa zabilježene ekstreme. Na kartici dionice su referenca koja
	// se gleda rijetko; na kartici letve su predmet i stoje otvoreni.
	Sazeto bool
}

// napuniLetveBlokove slaže prikaz letvi po poddionicama.
//
// Letva pripada poddionici, pa blok stoji ondje — inače se na dionici s više
// voda ne vidi koja letva vlada kojom. Ista letva na dvije poddionice iscrtava
// se jednom u cijelosti; drugi put samo kao uputa, da se iste brojke ne
// ponavljaju.
//
// Pragovi se računaju iz same postaje i ne traže arhivu. Protok uz prag traži
// krivulju, a krajnosti iz niza arhivu — oboje stoji na kartici letve, kamo i
// vodi poveznica u zaglavlju bloka.
func napuniLetveBlokove(parts []PartView) {
	vidjene := map[string]bool{}
	for i := range parts {
		for _, st := range parts[i].Stations {
			id := st.ID.String()
			b := LetvaBlok{Station: st, PragoviKote: pragoviUKotama(st), Sazeto: true}
			if vidjene[id] {
				b.Ponovljena = true
			}
			vidjene[id] = true
			parts[i].LetveBlokovi = append(parts[i].LetveBlokovi, b)
		}
	}
}

// mustAreas vraća područja; prazan popis nije razlog da obrazac ne radi.
func mustAreas(h *SectionsHandler) []models.Area {
	a, _ := h.userService.ListAreas("")
	return a
}

// predloziSifru upisuje u obrazac nove dionice sljedeću šifru područja, a
// kad se dionice ne daju pročitati poruku umjesto prijedloga
func (h *SectionsHandler) predloziSifru(data *SectionPageData, sektor string, podrucje int) {
	sifra, err := h.sectionService.SljedecaSifra(sektor, podrucje)
	if err != nil {
		data.ErrorMessage = "Šifra sljedeće dionice ne može se predložiti: " + err.Error()
		return
	}
	data.PredlozenaSifra = sifra
}

// dopuniNasipima dodaje u nasipe one koji su na dionici (naDionici), a nisu iz
// njezina područja: bez njih bi ih obrazac pokazao kao nove
func dopuniNasipima(nasipi, svi []models.Structure, naDionici []string) []models.Structure {
	for _, s := range svi {
		jeNasip := s.Kind == models.StructureKindEmbankment || s.Kind == models.StructureKindDam
		vec := slices.ContainsFunc(nasipi, func(n models.Structure) bool { return n.ID == s.ID })
		if jeNasip && !vec && slices.Contains(naDionici, s.ID.String()) {
			nasipi = append(nasipi, s)
		}
	}
	return nasipi
}

func (h *SectionsHandler) ShowSectionForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)

	if code := strings.TrimSpace(r.PathValue("code")); code != "" {
		sec, err := h.sectionService.GetSectionWithDetails(code)
		if err != nil || sec == nil {
			http.NotFound(w, r)
			return
		}
		if !h.sectionService.CanEditSection(data.Permissions, sec) {
			http.Error(w, "Nemaš pravo uređivati ovu dionicu", http.StatusForbidden)
			return
		}
		data.Section = *sec
		data.IsEdit = true
	} else {
		if !data.Permissions.MijenjaRegistarIgdje() {
			http.Error(w, "Nemaš pravo dodavati dionice", http.StatusForbidden)
			return
		}
		data.Section = models.Section{Parts: []models.SectionPart{{Seq: 1}}}
		if a, _ := strconv.Atoi(r.URL.Query().Get("area")); a > 0 {
			data.Section.AreaID = a
		}
		data.Sectors, _ = h.userService.ListSectors()
		if data.Section.AreaID > 0 {
			for _, a := range mustAreas(h) {
				if a.ID == data.Section.AreaID {
					data.Section.SectorID = a.SectorID
					h.predloziSifru(&data, a.SectorID, a.ID)
					break
				}
			}
		}
	}
	data.Areas, _ = h.userService.ListAreas("")

	if h.watercourseService != nil {
		data.Watercourses, _ = h.watercourseService.ListWatercourses(ctx, "", "", false)
	}
	if h.stationService != nil {
		data.Stations, _ = h.stationService.ListStations(ctx, "", "", "", false)
	}
	if h.structureService != nil && (data.Section.AreaID > 0 || !data.IsEdit) {
		// Kod nove dionice područje se često odabere tek u otvorenom obrascu.
		// Zato joj unaprijed dajemo objekte svih područja, a preglednik nakon
		// odabira prikaže samo pripadajuće. U uređivanju je područje već stalno.
		areaID := data.Section.AreaID
		if !data.IsEdit {
			areaID = 0
		}
		if all, err := h.structureService.List(ctx, "", areaID, "", ""); err == nil {
			for _, s := range all {
				if s.Kind == models.StructureKindEmbankment || s.Kind == models.StructureKindDam {
					data.Embankments = append(data.Embankments, s)
				}
			}
		}
		// Objekti se nude iz svih područja: CS Budžak vodi Mali sliv Baranja,
		// a stoji i na dionici B.34.1. Obrazac ih slaže tako da su objekti
		// područja dionice prvi.
		if all, err := h.structureService.List(ctx, "", 0, "", ""); err == nil {
			for _, s := range all {
				if s.Kind != models.StructureKindEmbankment && s.Kind != models.StructureKindDam {
					data.Structures = append(data.Structures, s)
				}
			}
			data.Embankments = dopuniNasipima(data.Embankments, all, data.Section.AllStructureIDs())
		}
	}
	for _, k := range models.StructureKinds {
		if k != models.StructureKindEmbankment && k != models.StructureKindDam {
			data.ObjectKinds = append(data.ObjectKinds, struct{ Code, Label string }{k, models.StructureKindLabel(k)})
		}
	}
	data.WaterKinds = watercourseKinds
	data.CanAddWater = data.Permissions != nil && data.Permissions.IsGlobalAdmin
	if h.territoryService != nil {
		data.Counties, _ = h.territoryService.ListCounties(ctx)
		labels := map[string]string{}
		if data.IsEdit {
			if terr, err := h.territoryService.GetSectionTerritories(ctx, data.Section.Code); err == nil {
				for _, t := range terr {
					key := models.PartTerritory{CountyID: t.CountyID, MunicipalityID: t.MunicipalityID, SettlementID: t.SettlementID}.Key()
					labels[key] = models.TerritoryLabel(t.SettlementName, t.MunicipalityType, t.MunicipalityName, t.CountyName)
				}
			}
		}
		if b, err := json.Marshal(labels); err == nil {
			data.TerritoryLabels = template.JS(b)
		}
	}
	if b, err := json.Marshal(data.Section); err == nil {
		data.SectionJSON = template.JS(b)
	}

	if err := h.tmplForm.ExecuteTemplate(w, "section_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// naloziIzvodjaca su nalozi izvođačima na dionici; bez izvora ili uz
// grešku čitanja nijedan (odjeljka tada nema)
func (h *SectionsHandler) naloziIzvodjaca(ctx context.Context, perms *models.UserPermissions, dionica string) []models.NalogIzvodjacu {
	if h.naloziNaDionici == nil {
		return nil
	}
	nalozi, err := h.naloziNaDionici(ctx, perms, dionica)
	if err != nil {
		log.Printf("nalozi izvođačima na dionici %s: %v", dionica, err)
		return nil
	}
	return nalozi
}

// obranaIzAkata je stanje obrane dionice iz ovjerenih akata; bez servisa
// akata ili kad se akti ne daju pročitati, prazno (kartica tada pokazuje
// obranu iz epizode)
func (h *SectionsHandler) obranaIzAkata(ctx context.Context, sec *models.Section) (models.StanjeObrane, []models.Akt) {
	if h.stanjeObrane == nil {
		return models.StanjeObrane{}, nil
	}
	stanje, najavljeni, err := h.stanjeObrane(ctx, sec.SectorID, sec.Code)
	if err != nil {
		log.Printf("stanje obrane %s iz akata: %v", sec.Code, err)
		return models.StanjeObrane{}, nil
	}
	return stanje, najavljeni
}
