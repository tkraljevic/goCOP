package web

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Registar organizacije: sektori i branjena područja. Program ih ne zna sam,
// pa je ovo prvo što globalni administrator upisuje na novom čvoru; sve
// ostalo (ovlasti, dionice, zaduženja) veže se na njih.

type OrgHandler struct {
	org           *service.OrgService
	tmplList      *template.Template
	tmplSector    *template.Template
	tmplArea      *template.Template
	tmplContr     *template.Template
	tmplContrList *template.Template
	tmplTerms     *template.Template
	tmplRoles     *template.Template
	// osobeUloge su računi s aktivnom dužnošću u ulozi, za redak Priloga 2
	// (rukovoditelji obrane izvođača); bez njega se vide samo firme
	osobeUloge func(models.Role) ([]models.User, error)
}

func NewOrgHandler(org *service.OrgService, list, sector, area, contractor, contractors, terms, roles *template.Template) *OrgHandler {
	return &OrgHandler{org: org, tmplList: list, tmplSector: sector, tmplArea: area,
		tmplContr: contractor, tmplContrList: contractors, tmplTerms: terms, tmplRoles: roles}
}

// SectorView je sektor sa svojim branjenim područjima i firmama cijelog sektora
type SectorView struct {
	models.Sector
	Areas       []AreaView
	Contractors []models.Contractor
	SectorAdmin bool // obrazac firme: smije li prijavljeni korisnik označiti cijeli sektor
}

// KratkiNaziv je naziv sektora bez oznake ispred crte: „Sektor B — Dunav i donja
// Drava” na pločici je „Dunav i donja Drava”, jer slovo B stoji uz njega. Naziv
// bez takve oznake ostaje cijeli.
func (v SectorView) KratkiNaziv() string {
	glava, rep, ima := strings.Cut(v.Name, " — ")
	if !ima || rep == "" || !strings.HasSuffix(strings.TrimSpace(glava), v.ID) {
		return v.Name
	}
	return rep
}

// AreaView je područje sa svojim licenciranim firmama
type AreaView struct {
	models.Area
	Contractors []models.Contractor
	Izvodjac    IzvodjacPodrucja // redak Priloga 2: firma izvođača i njezini rukovoditelji obrane
}

type OrgPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	Level1         []SectorView // krovne jedinice (razina 1)
	Sectors        []SectorView
	Orphans        []models.Area // područja čiji sektor ne postoji
	TotalAreas     int
	Sector         models.Sector
	Area           models.Area
	SectorOptions  []models.Sector
	Terms          models.OrgTerms
	Contractors    []models.Contractor
	Contractor     models.Contractor
	EditableIDs    map[string]bool // firme koje smije uređivati/brisati prijavljeni korisnik
	SectorChecked  map[string]bool // obrazac firme: gdje radi
	AreaChecked    map[int]bool
	RoleRows       []roleRow   // sudionici obrane s nazivima organizacije
	RoleGroups     []roleGroup // isti sudionici po skupinama, za kartice
	IsEdit         bool
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner

	// IzvodjaciNepoznati: djelatnici se nisu mogli pročitati, pa se ne zna
	// tko su rukovoditelji obrane izvođača
	IzvodjaciNepoznati    bool
	PodrucjaNisuProcitana bool
}

func (h *OrgHandler) pageData(r *http.Request) OrgPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return OrgPageData{
		CurrentUser: currUser, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "organizacija", ViewAsBanner: viewBanner(r), Terms: models.Terms(), RoleRows: roleRows(), RoleGroups: roleGroups(),
	}
}

// ShowOrganization prikazuje sektore s branjenim područjima
func (h *OrgHandler) ShowOrganization(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	sectors, err := h.org.ListSectors(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	areas, err := h.org.ListAreas(ctx, "")
	data.PodrucjaNisuProcitana = zabiljeziNeprocitano(&data.ErrorMessage, "organizacija, područja", orgPodrucjaNisuProcitana, err)
	data.TotalAreas = len(areas)
	idx, _ := h.org.ContractorIndex(ctx)
	bySector := map[string][]AreaView{}
	known := map[string]bool{}
	for _, s := range sectors {
		known[s.ID] = true
	}
	for _, a := range areas {
		if known[a.SectorID] {
			bySector[a.SectorID] = append(bySector[a.SectorID], AreaView{Area: a, Contractors: append(append([]models.Contractor{}, idx.BySector[a.SectorID]...), idx.ByArea[a.ID]...)})
		} else {
			data.Orphans = append(data.Orphans, a)
		}
	}
	for _, s := range sectors {
		v := SectorView{Sector: s, Areas: bySector[s.ID], Contractors: idx.BySector[s.ID]}
		if s.IsLevel1() {
			data.Level1 = append(data.Level1, v)
		} else {
			data.Sectors = append(data.Sectors, v)
		}
	}
	h.dodajIzvodjace(&data, idx)
	if err := h.tmplList.ExecuteTemplate(w, "organizacija.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *OrgHandler) requireAdmin(w http.ResponseWriter, data OrgPageData) bool {
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		http.Error(w, "Organizaciju uređuje globalni administrator", http.StatusForbidden)
		return false
	}
	return true
}

// ShowSectorForm prikazuje obrazac za novi sektor ili izmjenu postojećeg
func (h *OrgHandler) ShowSectorForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !h.requireAdmin(w, data) {
		return
	}
	if r.URL.Query().Get("razina") == "1" {
		data.Sector.Level = 1
	}
	if id := r.PathValue("id"); id != "" {
		s, err := h.org.GetSector(r.Context(), id)
		if err != nil || s == nil {
			http.NotFound(w, r)
			return
		}
		data.Sector, data.IsEdit = *s, true
	}
	if err := h.tmplSector.ExecuteTemplate(w, "sector_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ShowAreaForm prikazuje obrazac za novo branjeno područje ili izmjenu postojećeg
func (h *OrgHandler) ShowAreaForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !h.requireAdmin(w, data) {
		return
	}
	data.SectorOptions, _ = h.org.ListSectors(r.Context())
	if raw := r.PathValue("id"); raw != "" {
		id, _ := strconv.Atoi(raw)
		a, err := h.org.GetArea(r.Context(), id)
		if err != nil || a == nil {
			http.NotFound(w, r)
			return
		}
		data.Area, data.IsEdit = *a, true
	} else {
		data.Area.SectorID = strings.ToUpper(r.URL.Query().Get("sector"))
	}
	if err := h.tmplArea.ExecuteTemplate(w, "area_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// writeCSV šalje tablicu kao CSV za Excel: UTF-8 s oznakom BOM i točka-zarez,
// kako ga hrvatski Excel otvara izravno u stupce
func writeCSV(w http.ResponseWriter, name string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
	cw.WriteAll(rows)
}

// csvText piše niz znamenki koji nije broj — OIB, matični broj i slično.
// Excel takvu ćeliju inače pročita kao broj i pojede vodeću nulu, pa OIB
// "01020304058" postane 1020304058, a duge nizove prikaže i u obliku
// 1,23457E+10. Zapis ="..." Excel prikazuje kao tekst i vrijednost ostaje
// čitava. Primjenjuje se samo na same znamenke: sve drugo Excel ionako ne
// dira, a ="..." je za ostale čitače CSV-a nepotreban teret. Ako firme jednom
// dobiju uvoz, ovaj omot treba skinuti pri čitanju.
func csvText(s string) string {
	if s == "" {
		return ""
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return s
		}
	}
	return `="` + s + `"`
}

// ExportSectorsCSV daje tablicu sektora kao CSV
func (h *OrgHandler) ExportSectorsCSV(w http.ResponseWriter, r *http.Request) {
	sectors, err := h.org.ListSectors(r.Context())
	if err != nil {
		posaljiGreskuIzvoza(w, "organizacija", "Popis sektora sada se ne da izvesti", err)
		return
	}
	rows := [][]string{csvZaglavlje(csvSektori)}
	for _, s := range sectors {
		rows = append(rows, []string{csvSiguran(s.ID), csvSiguran(s.Name), csvSiguran(s.VgoName), csvSiguran(s.CenterCop), csvSiguran(s.Address), csvText(s.Phone), csvSiguran(s.Email), strconv.Itoa(s.Level), csvText(s.VgoPhone)})
	}
	writeCSV(w, "sektori.csv", rows)
}

// ExportAreasCSV daje tablicu branjenih područja kao CSV
func (h *OrgHandler) ExportAreasCSV(w http.ResponseWriter, r *http.Request) {
	areas, err := h.org.ListAreas(r.Context(), "")
	if err != nil {
		posaljiGreskuIzvoza(w, "organizacija", "Popis branjenih područja sada se ne da izvesti", err)
		return
	}
	idx, _ := h.org.ContractorIndex(r.Context())
	rows := [][]string{csvZaglavlje(csvPodrucja)}
	for _, a := range areas {
		direct := ""
		if a.DirectToSector {
			direct = "da"
		}
		var names []string
		for _, c := range append(idx.BySector[a.SectorID], idx.ByArea[a.ID]...) {
			names = append(names, c.Name)
		}
		rows = append(rows, []string{csvSiguran(a.SectorID), strconv.Itoa(a.ID), csvSiguran(a.Name), csvSiguran(a.VgiName), csvSiguran(a.Subcenter), csvSiguran(strings.Join(names, ", ")), direct, csvText(a.VgiPhone)})
	}
	writeCSV(w, "branjena-podrucja.csv", rows)
}

// csvRedak je jedan neprazni redak CSV-a s brojem retka kako ga prikazuje Excel
// (broji od 1, uključuje zaglavlje i prazne retke, a polje s prijelomom retka
// ostaje u istom retku).
type csvRedak struct {
	Broj  int
	Polja []string
}

// readCSV čita CSV kakav daje izvoz ili Excel: s oznakom BOM ili bez nje,
// s točka-zarezom ili zarezom. Prvi redak je zaglavlje kad ne izgleda kao podatak.
func readCSV(file io.Reader) ([][]string, error) {
	redci, err := readCSVRedci(file)
	if err != nil {
		return nil, err
	}
	out := make([][]string, len(redci))
	for i, r := range redci {
		out[i] = r.Polja
	}
	return out, nil
}

// readCSVRedci čita neprazne retke CSV-a zajedno s njihovim brojem retka iz Excela.
func readCSVRedci(file io.Reader) ([]csvRedak, error) {
	data, err := procitajDatoteku(file, 4<<20)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	first, _, _ := strings.Cut(string(data), "\n")
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = ','
	if strings.Count(first, ";") >= strings.Count(first, ",") {
		cr.Comma = ';'
	}
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true
	return procitajSveRetkeCSV(cr)
}

func procitajSveRetkeCSV(cr *csv.Reader) ([]csvRedak, error) {
	var out []csvRedak
	prevEndLine, excelRedak := 0, 0
	for {
		r, err := cr.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("CSV se ne može pročitati: %w", err)
		}
		startLine, _ := cr.FieldPos(0)
		praznih := max(startLine-(prevEndLine+1), 0)
		excelRedak += 1 + praznih
		prevEndLine = startLine + prijelomaURetku(r)
		if !ocistiRedakCSV(r) {
			out = append(out, csvRedak{Broj: excelRedak, Polja: r})
		}
	}
}

func prijelomaURetku(r []string) int {
	n := 0
	for _, f := range r {
		n += strings.Count(f, "\n")
	}
	return n
}

func ocistiRedakCSV(r []string) bool {
	prazan := true
	for i := range r {
		r[i] = strings.TrimSpace(r[i])
		if r[i] != "" {
			prazan = false
		}
	}
	return prazan
}

func cell(row []string, i int) string { return polje(row, i, "") }

// polje vraća ćeliju u stupcu i kad stupac postoji u retku; kad retku taj
// stupac nedostaje, čuva staru vrijednost da je kraća tablica ne obriše.
// Navodnik koji je izvoz stavio ispred teksta (csvSiguran) ne ide u podatke.
func polje(row []string, i int, staro string) string {
	if i < len(row) {
		bez, _ := csvBezZastite(row[i])
		return bez
	}
	return staro
}

// poljeTekst vraća ćeliju u stupcu i bez Excelovog omota ="…" kad stupac
// postoji u retku; kad retku taj stupac nedostaje, čuva staru vrijednost.
func poljeTekst(row []string, i int, staro string) string {
	if i < len(row) {
		return csvPlainText(row[i])
	}
	return staro
}

func poljeInt(row []string, i int, staro int) int {
	if i < len(row) {
		return atoi(row[i])
	}
	return staro
}

func poljeFloat(row []string, i int, staro float64) float64 {
	if i < len(row) {
		return atof(row[i])
	}
	return staro
}

// podrucjeIzCSV slaže branjeno područje iz retka CSV-a. Postojeće područje
// osvježava samo stupcima koji u retku postoje, pa točka za vremenske prilike,
// ugovorna pravna osoba i nedostajući zadnji stupci ostaju kakvi jesu.
func podrucjeIzCSV(row []string, postojece *models.Area) *models.Area {
	a := &models.Area{}
	if postojece != nil {
		k := *postojece
		a = &k
	}
	a.ID = atoi(cell(row, 1)) // broj koji nije broj daje 0, a SaveArea takav redak odbije s porukom
	a.SectorID = polje(row, 0, a.SectorID)
	a.Name = polje(row, 2, a.Name)
	a.VgiName = polje(row, 3, a.VgiName)
	a.Subcenter = polje(row, 4, a.Subcenter)
	if 6 < len(row) {
		direct := strings.ToLower(row[6])
		a.DirectToSector = direct == "da" || direct == "1" || direct == "x"
	}
	a.VgiPhone = poljeTekst(row, 7, a.VgiPhone)
	return a
}

// sektorIzCSV slaže sektor iz retka CSV-a; nedostajući zadnji stupci čuvaju
// već upisane podatke postojećeg sektora.
func sektorIzCSV(row []string, postojeci *models.Sector) *models.Sector {
	s := &models.Sector{}
	if postojeci != nil {
		k := *postojeci
		s = &k
	}
	s.ID = polje(row, 0, s.ID)
	s.Name = polje(row, 1, s.Name)
	s.VgoName = polje(row, 2, s.VgoName)
	s.CenterCop = polje(row, 3, s.CenterCop)
	s.Address = polje(row, 4, s.Address)
	s.Phone = poljeTekst(row, 5, s.Phone)
	s.Email = polje(row, 6, s.Email)
	s.Level = poljeInt(row, 7, s.Level)
	s.VgoPhone = poljeTekst(row, 8, s.VgoPhone)
	return s
}

// HandleImportCSV uvozi sektore ili područja iz CSV-a istog oblika kao izvoz.
// Postojeći se osvježe, novi se dodaju; redci s greškom se preskaču i navedu.
func (h *OrgHandler) HandleImportCSV(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		redirectWith(w, r, "/administracija/nazivi", "error", "Neispravan zahtjev ili prevelika datoteka")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	file, _, err := r.FormFile("csv")
	if err != nil {
		redirectWith(w, r, "/organizacija", "error", "Odaberi CSV datoteku")
		return
	}
	defer file.Close()
	rows, err := readCSVRedci(file)
	if err != nil {
		redirectWith(w, r, "/organizacija", "error", err.Error())
		return
	}
	vrsta := vrstaOrg(r.FormValue("kind"))
	rows, krivo := pripremiRedkeCSV(rows, vrsta)
	if krivo != "" {
		redirectWith(w, r, "/organizacija", "error", krivo)
		return
	}
	ctx := r.Context()
	var brojaci brojaciUvoza
	var errs []string
	for _, row := range rows {
		ishod, errCitanja, err := h.uveziRedakOrg(ctx, perms, string(vrsta), row.Polja)
		if errCitanja != nil {
			redirectWith(w, r, "/organizacija", "error", porukaZaustavljenogUvoza(row.Broj, brojaci.dodano, brojaci.osvjezeno, true))
			return
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("redak %d: %s", row.Broj, err.Error()))
			continue
		}
		brojaci.zabiljezi(ishod)
	}
	msg := brojaci.poruka("Uvoz")
	if len(errs) > 0 {
		redirectWith(w, r, "/organizacija", "error", msg+" Preskočeno: "+strings.Join(errs, "; "))
		return
	}
	redirectWith(w, r, "/organizacija", "success", msg)
}

// porukaZaustavljenogUvoza slaže poruku kad čitanje postojećih zapisa pukne
// usred tablice: navodi broj retka, do tada upisane retke i uputu za dalje.
// sigurnoPonoviti vrijedi samo za tablice u kojima svaki redak ima svoju
// oznaku (sektori i područja), pa ponovni uvoz ne može udvostručiti redak.
func porukaZaustavljenogUvoza(redak, added, updated int, sigurnoPonoviti bool) string {
	osnova := fmt.Sprintf(
		"Uvoz je zaustavljen kod retka %d jer se postojeći podaci sada ne daju pročitati. Do tada je novih %d, osvježenih %d.",
		redak, added, updated,
	)
	if added+updated == 0 {
		return osnova + " Pokušaj ponovno."
	}
	if sigurnoPonoviti {
		return osnova + " Pokušaj ponovno; već upisani redci neće se udvostručiti."
	}
	if added > 0 {
		return osnova + " Prije ponovnog uvoza ukloni iz tablice već dodane retke bez broja da se ne udvostruče."
	}
	return osnova + " Pokušaj ponovno."
}

func (h *OrgHandler) uveziRedakOrg(ctx context.Context, perms *models.UserPermissions, kind string, row []string) (ishod ishodRetka, errCitanja, errSpremanja error) {
	if kind == "podrucja" {
		return h.uveziRedakPodrucja(ctx, perms, row)
	}
	return h.uveziRedakSektora(ctx, perms, row)
}

func (h *OrgHandler) uveziRedakPodrucja(ctx context.Context, perms *models.UserPermissions, row []string) (ishodRetka, error, error) {
	id := atoi(cell(row, 1))
	existing, err := h.org.GetArea(ctx, id)
	if err != nil {
		return ishodPreskocen, err, nil
	}
	a := podrucjeIzCSV(row, existing)
	if jeGlobalAdmin(perms) && podrucjeIsto(a, existing) {
		return ishodNepromijenjen, nil, nil
	}
	if err := h.org.SaveArea(ctx, perms, a, existing == nil); err != nil {
		return ishodPreskocen, nil, err
	}
	if existing == nil {
		return ishodDodan, nil, nil
	}
	return ishodOsvjezen, nil, nil
}

func (h *OrgHandler) uveziRedakSektora(ctx context.Context, perms *models.UserPermissions, row []string) (ishodRetka, error, error) {
	existing, err := h.org.GetSector(ctx, strings.ToUpper(cell(row, 0)))
	if err != nil {
		return ishodPreskocen, err, nil
	}
	s := sektorIzCSV(row, existing)
	if jeGlobalAdmin(perms) && sektorIsti(s, existing) {
		return ishodNepromijenjen, nil, nil
	}
	if err := h.org.SaveSector(ctx, perms, s, existing == nil); err != nil {
		return ishodPreskocen, nil, err
	}
	if existing == nil {
		return ishodDodan, nil, nil
	}
	return ishodOsvjezen, nil, nil
}

// ShowContractors je registar licenciranih firmi kao vlastita stranica pod Registrima
func (h *OrgHandler) ShowContractors(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	data.ActiveNav = "firme"
	data.Contractors, _ = h.org.ListContractors(ctx)
	sectors, _ := h.org.ListSectors(ctx)
	for _, s := range sectors {
		data.Sectors = append(data.Sectors, SectorView{Sector: s})
	}
	data.EditableIDs = map[string]bool{}
	if data.Permissions != nil {
		for _, c := range data.Contractors {
			if data.Permissions.IsGlobalAdmin {
				data.EditableIDs[c.ID] = true
				continue
			}
			for _, a := range c.Assignments {
				if data.Permissions.CanAdminister(a.SectorID, a.AreaID) {
					data.EditableIDs[c.ID] = true
					break
				}
			}
		}
	}
	if err := h.tmplContrList.ExecuteTemplate(w, "firme.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// requireContractorAccess dopušta otvaranje obrasca firme globalnom
// administratoru te ovlašteniku za praćenje ugovora i drugim administratorima
// sektora/područja; koje točno firme i mjesta rada smiju spremiti provjerava
// tek OrgService.SaveContractor prema svom dosegu.
func (h *OrgHandler) requireContractorAccess(w http.ResponseWriter, data OrgPageData) bool {
	p := data.Permissions
	if p != nil && (p.IsGlobalAdmin || len(p.AdminSectors) > 0 || len(p.AdminAreas) > 0) {
		return true
	}
	http.Error(w, "Licencirane firme uređuje globalni administrator ili ovlaštenik za praćenje ugovora za svoje branjeno područje", http.StatusForbidden)
	return false
}

// ExportContractorsCSV daje registar licenciranih firmi kao CSV
func (h *OrgHandler) ExportContractorsCSV(w http.ResponseWriter, r *http.Request) {
	list, err := h.org.ListContractors(r.Context())
	if err != nil {
		posaljiGreskuIzvoza(w, "firme", "Popis licenciranih firmi sada se ne da izvesti", err)
		return
	}
	rows := [][]string{csvZaglavlje(csvFirme)}
	for _, c := range list {
		var where []string
		for _, a := range c.Assignments {
			where = append(where, a.Where())
		}
		active := "da"
		if !c.Active {
			active = "ne"
		}
		rows = append(rows, []string{csvSiguran(c.Name), csvSiguran(c.ShortName), csvText(c.OIB), csvSiguran(c.Address), csvText(c.Phone), csvSiguran(c.Email), csvSiguran(c.Contact), csvSiguran(strings.Join(where, ", ")), active, csvSiguran(c.Notes)})
	}
	writeCSV(w, "licencirane-firme.csv", rows)
}

// HandleImportContractorsCSV uvozi licencirane firme iz CSV-a istog oblika
// kao izvoz. Firma se prepoznaje po OIB-u, a bez njega po nazivu; postojeća se
// osvježi, nova se doda. Stupac "Gdje radi" nosi mjesta rada onako kako ih
// izvoz piše ("BP 34, Sektor B"); OIB stiže i u omotu ="…" koji izvoz stavlja
// zbog Excela.
func (h *OrgHandler) HandleImportContractorsCSV(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		redirectWith(w, r, "/administracija/uvozi", "error", "Neispravan zahtjev ili prevelika datoteka")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	file, _, err := r.FormFile("csv")
	if err != nil {
		redirectWith(w, r, "/administracija/uvozi", "error", "Odaberi CSV datoteku")
		return
	}
	defer file.Close()
	rows, err := readCSVRedci(file)
	if err != nil {
		redirectWith(w, r, "/administracija/uvozi", "error", err.Error())
		return
	}
	rows, krivo := pripremiRedkeCSV(rows, csvFirme)
	if krivo != "" {
		redirectWith(w, r, "/administracija/uvozi", "error", krivo)
		return
	}
	ctx := r.Context()
	poOIB, poNazivu, err := h.indeksFirmi(ctx)
	if err != nil {
		redirectWith(w, r, "/administracija/uvozi", "error", "Uvoz je zaustavljen: postojeće firme se nisu mogle pročitati.")
		return
	}

	var brojaci brojaciUvoza
	var errs []string
	for _, row := range rows {
		naziv := cell(row.Polja, 0)
		if naziv == "" {
			continue
		}
		ishod, ime, err := h.uveziRedakFirme(ctx, perms, row.Polja, poOIB, poNazivu)
		if err != nil {
			errs = append(errs, fmt.Sprintf("redak %d (%s): %s", row.Broj, ime, err.Error()))
			continue
		}
		brojaci.zabiljezi(ishod)
	}
	msg := brojaci.poruka("Firme")
	if len(errs) > 0 {
		if len(errs) > 5 {
			errs = append(errs[:5], fmt.Sprintf("… i još %d", len(errs)-5))
		}
		redirectWith(w, r, "/administracija/uvozi", "error", msg+" Preskočeno: "+strings.Join(errs, "; "))
		return
	}
	redirectWith(w, r, "/administracija/uvozi", "success", msg)
}

func (h *OrgHandler) uveziRedakFirme(ctx context.Context, perms *models.UserPermissions, row []string, poOIB, poNazivu map[string]models.Contractor) (ishodRetka, string, error) {
	postojeca := pronadjiFirmu(cell(row, 0), csvPlainText(cell(row, 2)), poOIB, poNazivu)
	c := firmaIzCSV(row, postojeca)
	where, err := mjestaZaUvoz(perms, cell(row, 7), postojeca)
	if err != nil {
		return ishodPreskocen, c.Name, err
	}
	if firmaIsta(perms, c, postojeca, where) {
		return ishodNepromijenjen, c.Name, nil
	}
	if err := h.org.SaveContractor(ctx, perms, c, where); err != nil {
		return ishodPreskocen, c.Name, err
	}
	if postojeca == nil {
		return ishodDodan, c.Name, nil
	}
	return ishodOsvjezen, c.Name, nil
}

func (h *OrgHandler) indeksFirmi(ctx context.Context) (poOIB, poNazivu map[string]models.Contractor, err error) {
	postojece, err := h.org.ListContractors(ctx)
	if err != nil {
		return nil, nil, err
	}
	poOIB, poNazivu = map[string]models.Contractor{}, map[string]models.Contractor{}
	for _, c := range postojece {
		if c.OIB != "" {
			poOIB[c.OIB] = c
		}
		poNazivu[strings.ToLower(strings.TrimSpace(c.Name))] = c
	}
	return poOIB, poNazivu, nil
}

func pronadjiFirmu(naziv, oib string, poOIB, poNazivu map[string]models.Contractor) *models.Contractor {
	if oib != "" {
		if p, ok := poOIB[oib]; ok {
			return &p
		}
	}
	if p, ok := poNazivu[strings.ToLower(naziv)]; ok {
		return &p
	}
	return nil
}

// firmaIzCSV slaže firmu iz retka CSV-a; nedostajući zadnji stupci čuvaju
// već upisane podatke postojeće firme.
func firmaIzCSV(row []string, postojeca *models.Contractor) *models.Contractor {
	c := &models.Contractor{Active: true}
	if postojeca != nil {
		k := *postojeca
		c = &k
	}
	c.Name = polje(row, 0, c.Name)
	c.ShortName = polje(row, 1, c.ShortName)
	if 2 < len(row) {
		c.OIB = csvPlainText(row[2])
	}
	c.Address = polje(row, 3, c.Address)
	c.Phone = poljeTekst(row, 4, c.Phone)
	c.Email = polje(row, 5, c.Email)
	c.Contact = polje(row, 6, c.Contact)
	if 8 < len(row) {
		c.Active = !strings.EqualFold(row[8], "ne")
	}
	c.Notes = polje(row, 9, c.Notes)
	return c
}

// mjestaZaUvoz čita stupac „Gdje radi”; prazan stupac kod postojeće firme
// ostavlja postojeća mjesta rada, a neprepoznat zapis javlja grešku. Od
// postojećih vraća samo ona koja osoba vodi: tuđa bi spremanje odbilo, a samo
// ih ostavlja firmi.
func mjestaZaUvoz(perms *models.UserPermissions, raw string, postojeca *models.Contractor) ([]models.ContractorAssignment, error) {
	if strings.TrimSpace(raw) == "" {
		if postojeca == nil {
			return nil, nil
		}
		var svoja []models.ContractorAssignment
		for _, a := range postojeca.Assignments {
			if perms.CanAdminister(a.SectorID, a.AreaID) {
				svoja = append(svoja, a)
			}
		}
		return svoja, nil
	}
	where, nepoznato := procitajMjestaRada(raw)
	if len(nepoznato) > 0 {
		return nil, fmt.Errorf("nepoznato mjesto rada: %s", strings.Join(nepoznato, ", "))
	}
	return where, nil
}

// parseWhere čita mjesta rada iz stupca "Gdje radi" u obliku kakav piše izvoz:
// "BP 34, Sektor B". Prepoznaje nazive razina kako ih organizacija zove i
// njihove skraćenice; neprepoznate dijelove preskače.
func parseWhere(s string) []models.ContractorAssignment {
	out, _ := procitajMjestaRada(s)
	return out
}

// procitajMjestaRada čita mjesta rada i posebno vraća dijelove koje ne prepoznaje.
func procitajMjestaRada(s string) ([]models.ContractorAssignment, []string) {
	t := models.Terms()
	areaPrefixes := []string{strings.ToLower(t.AreaShort), strings.ToLower(t.Area), "bp", "područje", "podrucje"}
	sectorPrefixes := []string{strings.ToLower(t.Sector), "sektor"}
	var out []models.ContractorAssignment
	var nepoznato []string
	for _, dio := range strings.Split(s, ",") {
		izvor := strings.TrimSpace(dio)
		if izvor == "" {
			continue
		}
		l := strings.ToLower(izvor)
		if id, ok := cutAreaPrefix(l, areaPrefixes); ok {
			out = append(out, models.ContractorAssignment{AreaID: id})
			continue
		}
		if rest, ok := cutAnyPrefix(l, sectorPrefixes); ok && rest != "" {
			out = append(out, models.ContractorAssignment{SectorID: strings.ToUpper(rest)})
			continue
		}
		nepoznato = append(nepoznato, izvor)
	}
	return out, nepoznato
}

// cutAreaPrefix skida oznaku područja ispred broja, s razmakom ili bez njega
// (npr. "BP 1", "BP1", "Područje 1", "Branjeno područje 1").
func cutAreaPrefix(s string, prefixes []string) (int, bool) {
	for _, p := range prefixes {
		if p == "" {
			continue
		}
		rest, ok := strings.CutPrefix(s, p)
		if !ok || rest == "" {
			continue
		}
		if rest[0] != ' ' && (rest[0] < '0' || rest[0] > '9') {
			continue
		}
		if id, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && id > 0 {
			return id, true
		}
	}
	return 0, false
}

func cutAnyPrefix(s string, prefixes []string) (string, bool) {
	for _, p := range prefixes {
		if rest, ok := strings.CutPrefix(s, p+" "); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

// ShowContractorForm prikazuje obrazac za novu ili postojeću firmu
func (h *OrgHandler) ShowContractorForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	data.ActiveNav = "firme"
	if !h.requireContractorAccess(w, data) {
		return
	}
	data.SectorChecked, data.AreaChecked = map[string]bool{}, map[int]bool{}
	if id := r.PathValue("id"); id != "" {
		c, err := h.org.GetContractor(ctx, id)
		if err != nil || c == nil {
			http.NotFound(w, r)
			return
		}
		if !data.Permissions.IsGlobalAdmin {
			ownsOne := len(c.Assignments) == 0
			for _, a := range c.Assignments {
				if data.Permissions.CanAdminister(a.SectorID, a.AreaID) {
					ownsOne = true
					break
				}
			}
			if !ownsOne {
				http.Error(w, "Ovu firmu smije uređivati samo tko vodi barem jedno od njenih mjesta rada", http.StatusForbidden)
				return
			}
		}
		data.Contractor, data.IsEdit = *c, true
		for _, a := range c.Assignments {
			if a.AreaID > 0 {
				data.AreaChecked[a.AreaID] = true
			} else {
				data.SectorChecked[a.SectorID] = true
			}
		}
	}
	sectors, _ := h.org.ListSectors(ctx)
	areas, _ := h.org.ListAreas(ctx, "")
	canAll := data.Permissions.IsGlobalAdmin
	for _, s := range sectors {
		sectorAdmin := canAll || data.Permissions.AdminSectors[s.ID]
		v := SectorView{Sector: s, SectorAdmin: sectorAdmin}
		for _, a := range areas {
			if a.SectorID == s.ID && (sectorAdmin || data.Permissions.AdminAreas[a.ID]) {
				v.Areas = append(v.Areas, AreaView{Area: a})
			}
		}
		if sectorAdmin || len(v.Areas) > 0 {
			data.Sectors = append(data.Sectors, v)
		}
	}
	if err := h.tmplContr.ExecuteTemplate(w, "contractor_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleSaveContractor upisuje firmu i gdje radi
func (h *OrgHandler) HandleSaveContractor(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	c := &models.Contractor{ID: f("id"), Name: f("name"), ShortName: f("short_name"), OIB: f("oib"), Address: f("address"),
		Phone: f("phone"), Email: f("email"), Contact: f("contact"), Notes: f("notes"), Active: r.FormValue("active") == "1"}
	var where []models.ContractorAssignment
	for _, s := range r.Form["sector"] {
		where = append(where, models.ContractorAssignment{SectorID: s})
	}
	for _, a := range r.Form["area"] {
		if id, err := strconv.Atoi(a); err == nil && id > 0 {
			where = append(where, models.ContractorAssignment{AreaID: id})
		}
	}
	back := "/firme/new"
	if c.ID != "" {
		back = "/firme/" + c.ID + "/edit"
	}
	if err := h.org.SaveContractor(r.Context(), perms, c, where); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, "/firme", "success", "Firma "+c.Name+" je spremljena.")
}

// HandleDeleteContractor briše firmu
func (h *OrgHandler) HandleDeleteContractor(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if err := h.org.DeleteContractor(r.Context(), perms, r.FormValue("id")); err != nil {
		redirectWith(w, r, "/firme", "error", err.Error())
		return
	}
	redirectWith(w, r, "/firme", "success", "Firma je obrisana.")
}

// roleRow je jedna uloga na stranici organizacije: zadani naziv, naziv
// organizacije i što uloga smije
type roleRow struct {
	Role, Group, Name, Custom, Label, Desc string
	Doseg                                  string // prirodni doseg uloge, za čip u tablici
}

// dosegUloge je prirodni doseg uloge kratko, za čip na Sudionicima obrane
func dosegUloge(s models.ScopeType) string {
	switch s {
	case models.ScopeAll:
		return "cijela organizacija"
	case models.ScopeSector:
		return "sektor"
	case models.ScopeArea:
		return "područje"
	case models.ScopeSection:
		return "dionica"
	}
	return ""
}

func roleRows() []roleRow {
	t := models.Terms()
	out := make([]roleRow, 0, len(models.RoleCatalog))
	for _, d := range models.RoleCatalog {
		out = append(out, roleRow{Role: string(d.Role), Group: d.Group, Name: d.Name,
			Custom: t.RoleLabels[string(d.Role)], Label: d.Role.Label(), Desc: d.Desc, Doseg: dosegUloge(d.Scope)})
	}
	return out
}

// roleGroup su uloge jedne skupine (razine)
type roleGroup struct {
	Group string
	Rows  []roleRow
}

func roleGroups() []roleGroup {
	var out []roleGroup
	for _, r := range roleRows() {
		if len(out) == 0 || out[len(out)-1].Group != r.Group {
			out = append(out, roleGroup{Group: r.Group})
		}
		out[len(out)-1].Rows = append(out[len(out)-1].Rows, r)
	}
	return out
}

// readLogo čita učitani znak i prepoznaje mu vrstu; prima SVG, PNG, JPEG i WebP
// do models.LogoMaxBytes
func readLogo(file io.Reader, name string) (mime string, data []byte, err error) {
	data, err = io.ReadAll(io.LimitReader(file, models.LogoMaxBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("čitanje znaka: %w", err)
	}
	if len(data) > models.LogoMaxBytes {
		return "", nil, fmt.Errorf("znak smije imati najviše %d KB", models.LogoMaxBytes/1024)
	}
	if len(data) == 0 {
		return "", nil, errors.New("datoteka znaka je prazna")
	}
	head := strings.ToLower(string(data[:min(len(data), 512)]))
	switch {
	case strings.Contains(head, "<svg") || (strings.HasSuffix(strings.ToLower(name), ".svg") && strings.Contains(head, "<?xml")):
		if strings.Contains(strings.ToLower(string(data)), "<script") {
			return "", nil, errors.New("SVG znak ne smije sadržavati skripte")
		}
		return "image/svg+xml", data, nil
	}
	switch ct := http.DetectContentType(data); ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return ct, data, nil
	}
	return "", nil, errors.New("znak mora biti slika: SVG, PNG, JPEG ili WebP")
}

// ServeLogo daje znak organizacije; bez vlastitog znaka vraća ugrađeni. Ne
// traži prijavu, jer ga pokazuje i stranica prijave.
func ServeLogo(w http.ResponseWriter, r *http.Request) {
	t := models.Terms()
	if !t.HasLogo() {
		http.Redirect(w, r, "/static/img/hv-mark.svg", http.StatusFound)
		return
	}
	zastitiDatoteku(w)
	w.Header().Set("Content-Type", vrstaZnaka(t.LogoMime))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "logo", t.UpdatedAt, bytes.NewReader(t.Logo))
}

// LogoURL je adresa znaka za predloške; mijenja se s verzijom, da preglednik
// ne drži stari znak u međuspremniku
func LogoURL() string {
	t := models.Terms()
	if !t.HasLogo() {
		return "/static/img/hv-mark.svg"
	}
	return fmt.Sprintf("/logo?v=%d", t.UpdatedAt.Unix())
}

// ShowTerms je stranica Općenito › Nazivi u administraciji
func (h *OrgHandler) ShowTerms(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.ActiveNav = "admin"
	if !h.requireAdmin(w, data) {
		return
	}
	if err := h.tmplTerms.ExecuteTemplate(w, "nazivi.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ShowRoleNames je stranica Općenito › Sudionici obrane u administraciji
func (h *OrgHandler) ShowRoleNames(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.ActiveNav = "admin"
	if !h.requireAdmin(w, data) {
		return
	}
	if err := h.tmplRoles.ExecuteTemplate(w, "sudionici.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleSaveRoleNames mijenja nazive sudionika obrane; ostale nazive ne dira
func (h *OrgHandler) HandleSaveRoleNames(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/administracija/sudionici", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	t, err := h.org.Terms(r.Context())
	if err != nil {
		redirectWith(w, r, "/administracija/sudionici", "error", err.Error())
		return
	}
	t.RoleLabels = map[string]string{}
	for _, d := range models.RoleCatalog {
		t.RoleLabels[string(d.Role)] = strings.TrimSpace(r.FormValue("role_" + string(d.Role)))
	}
	if err := h.org.SaveTerms(r.Context(), perms, t); err != nil {
		redirectWith(w, r, "/administracija/sudionici", "error", err.Error())
		return
	}
	redirectWith(w, r, "/administracija/sudionici", "success", "Nazivi sudionika obrane su spremljeni i vrijede na svim računalima mreže.")
}

// HandleSaveTerms mijenja nazive razina ustroja (za organizacije koje ih zovu drukčije)
func (h *OrgHandler) HandleSaveTerms(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		redirectWith(w, r, "/administracija/nazivi", "error", "Neispravan zahtjev ili prevelika datoteka")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	current, err := h.org.Terms(r.Context())
	if err != nil {
		redirectWith(w, r, "/administracija/nazivi", "error", err.Error())
		return
	}
	t := models.OrgTerms{
		LogoMime: current.LogoMime, Logo: current.Logo, LoginInfo: r.FormValue("login_info"), RoleLabels: current.RoleLabels,
		OrgName: f("org_name"), OrgLegalForm: f("org_legal_form"), OrgRegistryNo: f("org_registry_no"), OrgTaxID: f("org_tax_id"),
		Level1Unit: f("level1_unit"), Level1Center: f("level1_center"), Level1CenterShort: f("level1_center_short"),
		Sector: f("sector"), Sectors: f("sectors"), SectorOffice: f("sector_office"), SectorOfficeShort: f("sector_office_short"),
		Center: f("center"), CenterShort: f("center_short"),
		Area: f("area"), Areas: f("areas"), AreaShort: f("area_short"), AreaOffice: f("area_office"), AreaOfficeShort: f("area_office_short"),
		Subcenter: f("subcenter"),
		Pomoc:     models.KontaktPomoci{Ime: f("pomoc_ime"), Telefon: f("pomoc_telefon"), Eposta: f("pomoc_eposta")},
	}
	if r.FormValue("logo_remove") == "1" {
		t.LogoMime, t.Logo = "", nil
	}
	if file, hdr, err := r.FormFile("logo"); err == nil {
		defer file.Close()
		mime, data, err := readLogo(file, hdr.Filename)
		if err != nil {
			redirectWith(w, r, "/administracija/nazivi", "error", err.Error())
			return
		}
		t.LogoMime, t.Logo = mime, data
	}
	if err := h.org.SaveTerms(r.Context(), perms, t); err != nil {
		redirectWith(w, r, "/administracija/nazivi", "error", err.Error())
		return
	}
	redirectWith(w, r, "/administracija/nazivi", "success", "Nazivi su spremljeni i vrijede na svim računalima mreže.")
}

func sectorFromForm(r *http.Request) *models.Sector {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	level, _ := strconv.Atoi(f("level"))
	return &models.Sector{ID: f("id"), Name: f("name"), VgoName: f("vgo_name"), CenterCop: f("center_cop"),
		Address: f("address"), Phone: f("phone"), Email: f("email"), Level: level, VgoPhone: f("vgo_phone")}
}

// provjeriTockuPodrucja javlja koja koordinata za vremenske prilike nije broj
func provjeriTockuPodrucja(r *http.Request) error {
	p := &provjeraBrojeva{}
	p.broj("Zemljopisna širina", r.FormValue("latitude"))
	p.broj("Zemljopisna dužina", r.FormValue("longitude"))
	return p.greska("Branjeno područje nije spremljeno")
}

func areaFromForm(r *http.Request) *models.Area {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	id, _ := strconv.Atoi(f("id"))
	lat, lon := atof(f("latitude")), atof(f("longitude"))
	return &models.Area{ID: id, SectorID: f("sector_id"), Name: f("name"), VgiName: f("vgi_name"), VgiPhone: f("vgi_phone"),
		Subcenter: f("subcenter"), DirectToSector: r.FormValue("direct_to_sector") == "1", Latitude: lat, Longitude: lon,
		VgiAddress: f("vgi_address"), SubcenterAddress: f("subcenter_address"), SubcenterPhone: f("subcenter_phone"), SubcenterEmail: f("subcenter_email")}
}

// HandleSaveSector upisuje sektor iz obrasca (nov ili izmijenjen)
func (h *OrgHandler) HandleSaveSector(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	sec := sectorFromForm(r)
	isNew := r.FormValue("is_new") == "1"
	if err := h.org.SaveSector(r.Context(), perms, sec, isNew); err != nil {
		back := "/organizacija/sektori/new"
		if !isNew {
			back = "/organizacija/sektori/" + sec.ID + "/edit"
		}
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, "/organizacija", "success", "Sektor "+sec.ID+" je upisan.")
}

// HandleDeleteSector briše sektor na koji se ništa ne veže
func (h *OrgHandler) HandleDeleteSector(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if err := h.org.DeleteSector(r.Context(), perms, r.FormValue("id")); err != nil {
		redirectWith(w, r, "/organizacija", "error", err.Error())
		return
	}
	redirectWith(w, r, "/organizacija", "success", "Sektor je obrisan.")
}

// HandleSaveArea upisuje branjeno područje iz obrasca (novo ili izmijenjeno)
func (h *OrgHandler) HandleSaveArea(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	a := areaFromForm(r)
	isNew := r.FormValue("is_new") == "1"
	err := provjeriTockuPodrucja(r)
	if err == nil {
		err = h.org.SaveArea(r.Context(), perms, a, isNew)
	}
	if err != nil {
		back := "/organizacija/podrucja/new?sector=" + a.SectorID
		if !isNew {
			back = "/organizacija/podrucja/" + strconv.Itoa(a.ID) + "/edit"
		}
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, "/organizacija", "success", "Branjeno područje "+strconv.Itoa(a.ID)+" je upisano.")
}

// HandleDeleteArea briše branjeno područje na koje se ništa ne veže
func (h *OrgHandler) HandleDeleteArea(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/organizacija", "error", "Neispravan zahtjev")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := h.org.DeleteArea(r.Context(), perms, id); err != nil {
		redirectWith(w, r, "/organizacija", "error", err.Error())
		return
	}
	redirectWith(w, r, "/organizacija", "success", "Branjeno područje je obrisano.")
}
