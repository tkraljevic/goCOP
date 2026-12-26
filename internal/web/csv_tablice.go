package web

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// vrstaCSV je jedna od tablica registara koja ima izvoz i uvoz u CSV.
type vrstaCSV string

const (
	csvZupanije vrstaCSV = "zupanije"
	csvOpcine   vrstaCSV = "opcine"
	csvNaselja  vrstaCSV = "naselja"
	csvSektori  vrstaCSV = "sektori"
	csvPodrucja vrstaCSV = "podrucja"
	csvFirme    vrstaCSV = "firme"
)

var sveVrsteCSV = []vrstaCSV{csvZupanije, csvOpcine, csvNaselja, csvSektori, csvPodrucja, csvFirme}

func vrstaTeritorija(kind string) vrstaCSV {
	switch kind {
	case "opcine":
		return csvOpcine
	case "naselja":
		return csvNaselja
	default:
		return csvZupanije
	}
}

func vrstaOrg(kind string) vrstaCSV {
	if kind == "podrucja" {
		return csvPodrucja
	}
	return csvSektori
}

// csvZaglavlje daje redak zaglavlja koji piše izvoz i po kojem uvoz prepoznaje
// o kojoj je tablici riječ, iz jednog mjesta da se nikad ne raziđu.
func csvZaglavlje(v vrstaCSV) []string {
	t := models.Terms()
	switch v {
	case csvZupanije:
		return []string{"Broj", "Šifra", "Naziv", "Sjedište", "Župan", "Površina km2", "Stanovnika", "E-pošta", "Telefon", "Web"}
	case csvOpcine:
		return []string{"Broj", "Županija broj", "Županija", "Naziv", "Vrsta", "Titula čelnika", "Čelnik", "Poštanski broj",
			"Površina km2", "Stanovnika", "E-pošta", "Telefon", "Web"}
	case csvNaselja:
		return []string{"Broj", "Grad/općina broj", "Grad/općina", "Županija broj", "Županija", "Naziv", "Poštanski broj", "Stanovnika"}
	case csvSektori:
		return []string{"Oznaka", "Naziv", t.SectorOffice, t.Center, "Adresa", "Telefon", "E-pošta", "Razina", "Telefon odjela"}
	case csvPodrucja:
		return []string{t.Sector, t.AreaShort, "Naziv", t.AreaOffice, t.Subcenter, "Licencirane firme", "Izravno pod razinom 2", "Telefon ispostave"}
	default:
		return []string{"Naziv", "Kratki naziv", "OIB", "Adresa", "Telefon", "E-pošta", "Osoba za obranu", "Gdje radi", "Aktivan", "Napomena"}
	}
}

type opisVrsteCSV struct {
	uDatoteci string
	izabrano  string
}

var opisiVrstaCSV = map[vrstaCSV]opisVrsteCSV{
	csvZupanije: {uDatoteci: "su županije", izabrano: "izabrane su županije"},
	csvOpcine:   {uDatoteci: "su gradovi i općine", izabrano: "izabrani su gradovi i općine"},
	csvNaselja:  {uDatoteci: "su naselja", izabrano: "izabrana su naselja"},
	csvSektori:  {uDatoteci: "su sektori", izabrano: "izabrani su sektori"},
	csvPodrucja: {uDatoteci: "su branjena područja", izabrano: "izabrana su branjena područja"},
	csvFirme:    {uDatoteci: "su licencirane firme", izabrano: "izabrane su licencirane firme"},
}

func porukaKriveTablice(uDatoteci, izabrano vrstaCSV) string {
	return fmt.Sprintf("U datoteci %s, a %s. Ništa nije upisano.", opisiVrstaCSV[uDatoteci].uDatoteci, opisiVrstaCSV[izabrano].izabrano)
}

func normZaglavlje(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func odgovaraStupcuZaglavlja(celija, ocekivano string, v vrstaCSV, i int) bool {
	c := normZaglavlje(celija)
	if c == normZaglavlje(ocekivano) {
		return true
	}
	if v == csvPodrucja && i == 0 {
		return c == "sektor" || c == "sector"
	}
	if v == csvPodrucja && i == 1 {
		return c == "bp"
	}
	return false
}

func prepoznajZaglavlje(row []string) (vrstaCSV, bool) {
	if len(row) < 2 {
		return "", false
	}
	for _, v := range sveVrsteCSV {
		zag := csvZaglavlje(v)
		if odgovaraStupcuZaglavlja(row[0], zag[0], v, 0) && odgovaraStupcuZaglavlja(row[1], zag[1], v, 1) {
			return v, true
		}
	}
	return "", false
}

// pripremiRedkeCSV provjerava odgovara li CSV datoteka izabranoj tablici i
// skida redak zaglavlja kad postoji. Kad zaglavlje pripada drugoj tablici ili
// datoteka bez zaglavlja očito nije izabrane vrste, vraća poruku greške i
// ništa se ne upisuje.
func pripremiRedkeCSV(rows []csvRedak, izabrano vrstaCSV) ([]csvRedak, string) {
	if len(rows) == 0 {
		return rows, ""
	}
	if vrsta, ok := prepoznajZaglavlje(rows[0].Polja); ok {
		if vrsta != izabrano {
			return nil, porukaKriveTablice(vrsta, izabrano)
		}
		return rows[1:], ""
	}
	if tablice := tablicePoPrvomStupcu(rows[0].Polja); len(tablice) > 0 {
		if len(tablice) > 1 || tablice[0] != izabrano {
			return nil, porukaNejasnoZaglavlje
		}
		return rows[1:], ""
	}
	if poruka := provjeriRedkeBezZaglavlja(rows, izabrano); poruka != "" {
		return nil, poruka
	}
	return rows, ""
}

const porukaNejasnoZaglavlje = "Zaglavlje datoteke ne odgovara izabranoj tablici. Prepiši ga iz izvezene tablice pa pokušaj ponovno. Ništa nije upisano."

// tablicePoPrvomStupcu daje tablice kojima zaglavlje počinje istim stupcem
// kao redak row. Služi kad je drugi stupac zaglavlja preimenovan: takav redak
// nije podatak, pa se ne smije upisati.
func tablicePoPrvomStupcu(row []string) []vrstaCSV {
	var out []vrstaCSV
	for _, v := range sveVrsteCSV {
		if odgovaraStupcuZaglavlja(cell(row, 0), csvZaglavlje(v)[0], v, 0) {
			out = append(out, v)
		}
	}
	return out
}

func provjeriRedkeBezZaglavlja(rows []csvRedak, izabrano vrstaCSV) string {
	najvise := len(csvZaglavlje(izabrano))
	teritorij := izabrano == csvZupanije || izabrano == csvOpcine || izabrano == csvNaselja
	for _, r := range rows {
		if len(r.Polja) > najvise {
			return fmt.Sprintf("Datoteka bez zaglavlja ima %d stupaca u retku %d, a izabrana tablica ima najviše %d. Ništa nije upisano.",
				len(r.Polja), r.Broj, najvise)
		}
		if teritorij && !jeBrojIliPrazno(cell(r.Polja, 0)) {
			return fmt.Sprintf("Datoteka bez zaglavlja u retku %d nema broj u prvom stupcu (%q). Ništa nije upisano.",
				r.Broj, cell(r.Polja, 0))
		}
	}
	return ""
}

func jeBrojIliPrazno(s string) bool {
	if s == "" {
		return true
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0
}

type ishodRetka int

const (
	ishodPreskocen ishodRetka = iota
	ishodDodan
	ishodOsvjezen
	ishodNepromijenjen
)

type brojaciUvoza struct {
	dodano         int
	osvjezeno      int
	nepromijenjeno int
}

func (b *brojaciUvoza) zabiljezi(ishod ishodRetka) {
	switch ishod {
	case ishodDodan:
		b.dodano++
	case ishodOsvjezen:
		b.osvjezeno++
	case ishodNepromijenjen:
		b.nepromijenjeno++
	}
}

func (b brojaciUvoza) poruka(prefiks string) string {
	if b.nepromijenjeno > 0 {
		return fmt.Sprintf("%s: novih %d, osvježenih %d, nepromijenjenih %d.", prefiks, b.dodano, b.osvjezeno, b.nepromijenjeno)
	}
	return fmt.Sprintf("%s: novih %d, osvježenih %d.", prefiks, b.dodano, b.osvjezeno)
}

func jeGlobalAdmin(perms *models.UserPermissions) bool {
	return perms != nil && perms.IsGlobalAdmin
}

func zupanijaIsta(c, postojeca *models.County) bool {
	if postojeca == nil {
		return false
	}
	site, ok := models.NormalizeWebsite(c.Website)
	if !ok {
		return false
	}
	k := *c
	k.Website = site
	return k == *postojeca
}

func opcinaIsta(m, postojeca *models.Municipality) bool {
	if postojeca == nil {
		return false
	}
	site, ok := models.NormalizeWebsite(m.Website)
	if !ok {
		return false
	}
	tip := strings.ToUpper(strings.TrimSpace(m.Type))
	if tip != "GRAD" && tip != "OPCINA" {
		tip = "OPCINA"
	}
	k := *m
	k.Type = tip
	k.Website = site
	k.CountyName = postojeca.CountyName
	return k == *postojeca
}

func sektorIsti(s, postojeci *models.Sector) bool {
	if postojeci == nil {
		return false
	}
	k := *s
	k.ID = strings.ToUpper(strings.TrimSpace(k.ID))
	k.Name = strings.TrimSpace(k.Name)
	k.VgoName = strings.TrimSpace(k.VgoName)
	k.CenterCop = strings.TrimSpace(k.CenterCop)
	if k.Level != 1 {
		k.Level = 2
	}
	return k == *postojeci
}

func podrucjeIsto(a, postojece *models.Area) bool {
	if postojece == nil {
		return false
	}
	k := *a
	k.SectorID = strings.ToUpper(strings.TrimSpace(k.SectorID))
	k.Name, k.VgiName = strings.TrimSpace(k.Name), strings.TrimSpace(k.VgiName)
	k.Subcenter, k.ContractorName = strings.TrimSpace(k.Subcenter), strings.TrimSpace(k.ContractorName)
	k.VgiAddress, k.SubcenterAddress = strings.TrimSpace(k.VgiAddress), strings.TrimSpace(k.SubcenterAddress)
	k.SubcenterPhone, k.SubcenterEmail = strings.TrimSpace(k.SubcenterPhone), strings.TrimSpace(k.SubcenterEmail)
	if k.ContractorName == "" {
		k.ContractorName = postojece.ContractorName
	}
	return k == *postojece
}

type poljaFirme struct {
	name, shortName, oib, address, phone, email, contact, notes string
	active                                                      bool
}

func firmaPolja(c *models.Contractor) poljaFirme {
	return poljaFirme{
		name:      strings.TrimSpace(c.Name),
		shortName: strings.TrimSpace(c.ShortName),
		oib:       strings.TrimSpace(c.OIB),
		address:   strings.TrimSpace(c.Address),
		phone:     strings.TrimSpace(c.Phone),
		email:     strings.TrimSpace(c.Email),
		contact:   strings.TrimSpace(c.Contact),
		notes:     strings.TrimSpace(c.Notes),
		active:    c.Active,
	}
}

func kljucMjestaRada(a models.ContractorAssignment) string {
	if a.AreaID > 0 {
		return "a:" + strconv.Itoa(a.AreaID)
	}
	return "s:" + strings.ToUpper(strings.TrimSpace(a.SectorID))
}

func skupMjestaRada(lista []models.ContractorAssignment) map[string]bool {
	out := make(map[string]bool, len(lista))
	for _, a := range lista {
		out[kljucMjestaRada(a)] = true
	}
	return out
}

func svojaMjestaFirme(perms *models.UserPermissions, lista []models.ContractorAssignment) []models.ContractorAssignment {
	var svoja []models.ContractorAssignment
	for _, a := range lista {
		if perms.CanAdminister(a.SectorID, a.AreaID) {
			svoja = append(svoja, a)
		}
	}
	return svoja
}

func firmaIsta(perms *models.UserPermissions, c, postojeca *models.Contractor, where []models.ContractorAssignment) bool {
	if postojeca == nil || perms == nil || firmaPolja(c) != firmaPolja(postojeca) {
		return false
	}
	if perms.IsGlobalAdmin {
		return maps.Equal(skupMjestaRada(postojeca.Assignments), skupMjestaRada(where))
	}
	svoja := svojaMjestaFirme(perms, postojeca.Assignments)
	return len(svoja) > 0 && maps.Equal(skupMjestaRada(svoja), skupMjestaRada(where))
}
