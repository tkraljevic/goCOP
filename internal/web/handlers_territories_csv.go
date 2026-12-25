package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// Izvoz i uvoz teritorijalnih jedinica u CSV. Županije, gradovi i općine te
// naselja mijenjaju se rijetko, pa se najlakše održavaju u tablici: izvezi,
// uredi u Excelu, uvezi natrag. Redak s brojem koji već postoji se osvježi,
// redak bez broja se doda; ništa se ne briše.

// ExportCountiesCSV daje županije kao CSV
func (h *TerritoriesHandler) ExportCountiesCSV(w http.ResponseWriter, r *http.Request) {
	counties, err := h.territoryService.ListCounties(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rows := [][]string{{"Broj", "Šifra", "Naziv", "Sjedište", "Župan", "Površina km2", "Stanovnika", "E-pošta", "Telefon", "Web"}}
	for _, c := range counties {
		rows = append(rows, []string{strconv.Itoa(c.ID), csvSiguran(c.Code), csvSiguran(c.Name), csvSiguran(c.Seat), csvSiguran(c.Prefect),
			strconv.Itoa(c.AreaSqKm), strconv.Itoa(c.Population), csvSiguran(c.Email), csvText(c.Phone), csvSiguran(c.Website)})
	}
	writeCSV(w, "zupanije.csv", rows)
}

// ExportMunicipalitiesCSV daje gradove i općine kao CSV
func (h *TerritoriesHandler) ExportMunicipalitiesCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	muns, err := h.territoryService.ListMunicipalities(ctx, 0, "", "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	names := h.countyNames(r)
	rows := [][]string{{"Broj", "Županija broj", "Županija", "Naziv", "Vrsta", "Titula čelnika", "Čelnik", "Poštanski broj",
		"Površina km2", "Stanovnika", "E-pošta", "Telefon", "Web"}}
	for _, m := range muns {
		rows = append(rows, []string{strconv.Itoa(m.ID), strconv.Itoa(m.CountyID), csvSiguran(names[m.CountyID]), csvSiguran(m.Name), csvSiguran(m.Type),
			csvSiguran(m.HeadTitle), csvSiguran(m.HeadName), csvSiguran(m.PostalCode), csvFloat(m.AreaSqKm), strconv.Itoa(m.Population),
			csvSiguran(m.Email), csvText(m.Phone), csvSiguran(m.Website)})
	}
	writeCSV(w, "gradovi-i-opcine.csv", rows)
}

// ExportSettlementsCSV daje naselja kao CSV
func (h *TerritoriesHandler) ExportSettlementsCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sets, err := h.territoryService.ListSettlements(ctx, 0, 0, "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	muns, _ := h.territoryService.ListMunicipalities(ctx, 0, "", "")
	munName := map[int]string{}
	for _, m := range muns {
		munName[m.ID] = m.Name
	}
	names := h.countyNames(r)
	rows := [][]string{{"Broj", "Grad/općina broj", "Grad/općina", "Županija broj", "Županija", "Naziv", "Poštanski broj", "Stanovnika"}}
	for _, s := range sets {
		rows = append(rows, []string{strconv.Itoa(s.ID), strconv.Itoa(s.MunicipalityID), csvSiguran(munName[s.MunicipalityID]),
			strconv.Itoa(s.CountyID), csvSiguran(names[s.CountyID]), csvSiguran(s.Name), csvSiguran(s.PostalCode), strconv.Itoa(s.Population)})
	}
	writeCSV(w, "naselja.csv", rows)
}

// countyNames su nazivi županija po broju, za stupac u izvozu
func (h *TerritoriesHandler) countyNames(r *http.Request) map[int]string {
	out := map[int]string{}
	counties, err := h.territoryService.ListCounties(r.Context())
	if err != nil {
		return out
	}
	for _, c := range counties {
		out[c.ID] = c.Name
	}
	return out
}

// HandleImportTerritoriesCSV uvozi županije, gradove i općine ili naselja
func (h *TerritoriesHandler) HandleImportTerritoriesCSV(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		redirectWith(w, r, "/territories", "error", "Neispravan zahtjev ili prevelika datoteka")
		return
	}
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	file, _, err := r.FormFile("csv")
	if err != nil {
		redirectWith(w, r, "/territories", "error", "Odaberi CSV datoteku")
		return
	}
	defer file.Close()
	rows, err := readCSVRedci(file)
	if err != nil {
		redirectWith(w, r, "/territories", "error", err.Error())
		return
	}
	if len(rows) > 0 && strings.EqualFold(cell(rows[0].Polja, 0), "Broj") {
		rows = rows[1:]
	}
	ctx := r.Context()
	kind := r.FormValue("kind")
	naseljaPoID, err := h.indeksNaselja(ctx, kind)
	if err != nil {
		redirectWith(w, r, "/territories", "error", "Uvoz je zaustavljen: postojeći podaci se nisu mogli pročitati.")
		return
	}
	var added, updated int
	var errs []string
	for _, row := range rows {
		id := atoi(cell(row.Polja, 0))
		upisano, errCitanja, err := h.uveziRedakTeritorija(ctx, perms, kind, id, row.Polja, naseljaPoID)
		if errCitanja != nil {
			redirectWith(w, r, "/territories", "error", porukaZaustavljenogUvoza(row.Broj, added, updated, false))
			return
		}
		if upisano {
			if id > 0 {
				updated++
			} else {
				added++
			}
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("redak %d: %s", row.Broj, err.Error()))
		}
	}
	msg := fmt.Sprintf("Uvoz: novih %d, osvježenih %d.", added, updated)
	if len(errs) > 0 {
		if len(errs) > 5 {
			errs = append(errs[:5], fmt.Sprintf("… i još %d", len(errs)-5))
		}
		redirectWith(w, r, "/territories", "error", msg+" Preskočeno: "+strings.Join(errs, "; "))
		return
	}
	redirectWith(w, r, "/territories", "success", msg)
}

func (h *TerritoriesHandler) indeksNaselja(ctx context.Context, kind string) (map[int]models.Settlement, error) {
	if kind != "naselja" {
		return nil, nil
	}
	sva, err := h.territoryService.ListSettlements(ctx, 0, 0, "")
	if err != nil {
		return nil, err
	}
	out := make(map[int]models.Settlement, len(sva))
	for _, s := range sva {
		out[s.ID] = s
	}
	return out, nil
}

func (h *TerritoriesHandler) uveziRedakTeritorija(ctx context.Context, perms *models.UserPermissions, kind string, id int, row []string, naseljaPoID map[int]models.Settlement) (upisano bool, errCitanja, errPoruka error) {
	switch kind {
	case "opcine":
		return h.uveziRedakOpcine(ctx, perms, id, row)
	case "naselja":
		return h.uveziRedakNaselja(ctx, perms, id, row, naseljaPoID)
	default:
		return h.uveziRedakZupanije(ctx, perms, id, row)
	}
}

func (h *TerritoriesHandler) uveziRedakZupanije(ctx context.Context, perms *models.UserPermissions, id int, row []string) (bool, error, error) {
	var postojeca *models.County
	if id > 0 {
		var err error
		postojeca, err = h.territoryService.GetCountyByID(ctx, id)
		if err != nil {
			return false, err, nil
		}
	}
	c := zupanijaIzCSV(row, id, postojeca)
	var err error
	if id > 0 {
		err = h.territoryService.UpdateCounty(ctx, perms, c)
	} else {
		err = h.territoryService.CreateCounty(ctx, perms, c)
	}
	return err == nil, nil, err
}

func (h *TerritoriesHandler) uveziRedakOpcine(ctx context.Context, perms *models.UserPermissions, id int, row []string) (bool, error, error) {
	var postojeca *models.Municipality
	if id > 0 {
		var err error
		postojeca, err = h.territoryService.GetMunicipalityByID(ctx, id)
		if err != nil {
			return false, err, nil
		}
	}
	m := opcinaIzCSV(row, id, postojeca)
	var err error
	if id > 0 {
		err = h.territoryService.UpdateMunicipality(ctx, perms, m)
	} else {
		err = h.territoryService.CreateMunicipality(ctx, perms, m)
	}
	return err == nil, nil, err
}

func (h *TerritoriesHandler) uveziRedakNaselja(ctx context.Context, perms *models.UserPermissions, id int, row []string, naseljaPoID map[int]models.Settlement) (bool, error, error) {
	var postojece *models.Settlement
	if s, ok := naseljaPoID[id]; ok {
		postojece = &s
	}
	s := naseljeIzCSV(row, id, postojece)
	if err := h.dopuniZupanijuNaselja(ctx, s); err != nil {
		return false, err, nil
	}
	if id <= 0 {
		err := h.territoryService.CreateSettlement(ctx, perms, s)
		return err == nil, nil, err
	}
	drugaOpcina := naseljeTraziDruguOpcinu(s, postojece)
	if drugaOpcina && naseljeIsto(s, postojece) {
		return false, nil, errors.New("općina naselja ne mijenja se uvozom")
	}
	if err := h.territoryService.UpdateSettlement(ctx, perms, s); err != nil {
		return false, nil, err
	}
	if drugaOpcina {
		return true, nil, errors.New("općina naselja ne mijenja se uvozom")
	}
	return true, nil, nil
}

func naseljeTraziDruguOpcinu(s, postojece *models.Settlement) bool {
	if postojece == nil {
		return false
	}
	return (s.MunicipalityID > 0 && s.MunicipalityID != postojece.MunicipalityID) ||
		(s.CountyID > 0 && s.CountyID != postojece.CountyID)
}

func naseljeIsto(s, postojece *models.Settlement) bool {
	return strings.TrimSpace(s.Name) == strings.TrimSpace(postojece.Name) &&
		strings.TrimSpace(s.PostalCode) == strings.TrimSpace(postojece.PostalCode) &&
		s.Population == postojece.Population
}

func zupanijaIzCSV(row []string, id int, postojeca *models.County) *models.County {
	c := &models.County{ID: id}
	if postojeca != nil {
		k := *postojeca
		c = &k
	}
	c.Code = polje(row, 1, c.Code)
	c.Name = polje(row, 2, c.Name)
	c.Seat = polje(row, 3, c.Seat)
	c.Prefect = polje(row, 4, c.Prefect)
	c.AreaSqKm = poljeInt(row, 5, c.AreaSqKm)
	c.Population = poljeInt(row, 6, c.Population)
	c.Email = polje(row, 7, c.Email)
	c.Phone = poljeTekst(row, 8, c.Phone)
	c.Website = polje(row, 9, c.Website)
	return c
}

func opcinaIzCSV(row []string, id int, postojeca *models.Municipality) *models.Municipality {
	m := &models.Municipality{ID: id}
	if postojeca != nil {
		k := *postojeca
		m = &k
	}
	m.CountyID = poljeInt(row, 1, m.CountyID)
	m.Name = polje(row, 3, m.Name)
	m.Type = polje(row, 4, m.Type)
	m.HeadTitle = polje(row, 5, m.HeadTitle)
	m.HeadName = polje(row, 6, m.HeadName)
	m.PostalCode = polje(row, 7, m.PostalCode)
	m.AreaSqKm = poljeFloat(row, 8, m.AreaSqKm)
	m.Population = poljeInt(row, 9, m.Population)
	m.Email = polje(row, 10, m.Email)
	m.Phone = poljeTekst(row, 11, m.Phone)
	m.Website = polje(row, 12, m.Website)
	return m
}

func naseljeIzCSV(row []string, id int, postojece *models.Settlement) *models.Settlement {
	s := &models.Settlement{ID: id}
	if postojece != nil {
		k := *postojece
		s = &k
	}
	s.MunicipalityID = poljeInt(row, 1, s.MunicipalityID)
	s.CountyID = poljeInt(row, 3, s.CountyID)
	s.Name = polje(row, 5, s.Name)
	s.PostalCode = polje(row, 6, s.PostalCode)
	s.Population = poljeInt(row, 7, s.Population)
	return s
}

func (h *TerritoriesHandler) dopuniZupanijuNaselja(ctx context.Context, s *models.Settlement) error {
	if s.CountyID != 0 || s.MunicipalityID <= 0 {
		return nil
	}
	m, err := h.territoryService.GetMunicipalityByID(ctx, s.MunicipalityID)
	if err != nil {
		return err
	}
	if m != nil {
		s.CountyID = m.CountyID
	}
	return nil
}
