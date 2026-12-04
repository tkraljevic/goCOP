package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
)

// Ustroj su sektori i branjena područja (service.OrgService)
type Ustroj interface {
	ListSectors(ctx context.Context) ([]models.Sector, error)
	ListAreas(ctx context.Context, sectorID string) ([]models.Area, error)
}

// Trazilica pretražuje sjemenke i Pomoć i čita poglavlje Pomoći po sidru
// (Znanje)
type Trazilica interface {
	Trazi(ctx context.Context, upit string, n int) ([]Pogodak, error)
	Poglavlje(ctx context.Context, sidro string) (PoglavljePomoci, error)
}

// Izvori su servisi koje koriste osnovni alati
type Izvori struct {
	Ustroj Ustroj
	Moduli Vidljivost
	Znanje Trazilica
	Sat    func() time.Time // prazno: time.Now
}

// Koliko pogodaka search_knowledge vraća bez zadanog broja i najviše
const (
	zadanoPogodaka  = 5
	najvisePogodaka = 10
)

// OsnovniAlati su alati koje vidi svaki korisnik: search_knowledge, whoami,
// read_help i calculate
func OsnovniAlati(iz Izvori) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{
		{
			Ime: "search_knowledge",
			Opis: "Traži u sjemenkama (uputama kako čitati goCOP i raditi s njim) i u Pomoći programa. " +
				"Vraća odlomke s izvorom: ime sjemenke ili poveznicu na Pomoć. Koristi prije odgovora o tome kako " +
				"se nešto radi u programu; podatke (vodostaje, dionice, ljude) uvijek čitaj alatima, ne iz ovih odlomaka.",
			Modul: Uvijek, SamoCita: true,
			Ulaz: json.RawMessage(`{"type":"object","properties":{` +
				`"query":{"type":"string","description":"riječi koje se traže, npr. stadij obrane dionica"},` +
				`"limit":{"type":"integer","minimum":1,"maximum":10,"description":"najviše odlomaka (zadano 5)"}},` +
				`"required":["query"],"additionalProperties":false}`),
			Izvedi: iz.searchKnowledge,
		},
		{
			Ime: "whoami",
			Opis: "Tko je korisnik u čije ime radiš: ime, uloga, valjane dužnosti s dosegom, sektori i branjena " +
				"područja tih dužnosti i moduli programa koje vidi. Svaki modul nosi popis stranica koje su u njemu " +
				"(contains): Prognoze su u modulu Očitanja, Sredstva za obranu u Registrima, Događanja, rješenja i " +
				"obavijesti u Dokumentima. Stranica koja nije zaseban modul nije zato skrivena; traži je u contains. " +
				"Propise i Pomoć čita svatko tko je prijavljen, i bez modula Dokumenti. " +
				"Uz svaki modul can_write kaže smije li korisnik ondje išta upisati (u dosegu svojih dužnosti); " +
				"false znači da samo čita. Gost i Preglednik samo čitaju u svim modulima. Opis modula (contains) ne " +
				"govori o pravu upisa. Pozovi ga samo kad odgovor ovisi o korisniku (moja dionica, moje područje, " +
				"smijem li ja…). Bez lozinki, ključeva i kontakata.",
			Modul: Uvijek, SamoCita: true,
			Ulaz:   json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Izvedi: iz.whoami,
		},
		alatReadHelp(iz),
		alatCalculate(),
	}
}

// upitZnanja je ulaz alata search_knowledge
type upitZnanja struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// OdgovorZnanja je odgovor alata search_knowledge
type OdgovorZnanja struct {
	Results []Pogodak `json:"results"`
}

// searchKnowledge: upit u sjemenke i Pomoć, najviše najvisePogodaka
func (iz Izvori) searchKnowledge(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	u, err := procitajUpitZnanja(ulaz)
	if err != nil {
		return nil, err
	}
	p, err := iz.Znanje.Trazi(ctx, u.Query, u.Limit)
	if err != nil {
		return nil, err
	}
	return OdgovorZnanja{Results: append([]Pogodak{}, p...)}, nil
}

// procitajUpitZnanja čita i provjerava ulaz; broj pogodaka je od 1 do
// najvisePogodaka, zadano zadanoPogodaka
func procitajUpitZnanja(ulaz json.RawMessage) (upitZnanja, error) {
	var u upitZnanja
	if err := json.Unmarshal(ulaz, &u); err != nil {
		return u, fmt.Errorf("ulaz alata search_knowledge: %w", err)
	}
	if u.Query = strings.TrimSpace(u.Query); u.Query == "" {
		return u, errors.New("upit za search_knowledge je prazan")
	}
	if u.Limit <= 0 {
		u.Limit = zadanoPogodaka
	}
	u.Limit = min(u.Limit, najvisePogodaka)
	return u, nil
}

// Ja je odgovor alata whoami: korisnik, dužnosti, mjesta i moduli, bez
// lozinki, ključeva i kontakata
type Ja struct {
	Username     string       `json:"username"`
	FullName     string       `json:"full_name"`
	Title        string       `json:"title,omitempty"`
	Organization string       `json:"organization,omitempty"`
	Role         string       `json:"role"`
	GlobalAdmin  bool         `json:"global_admin"`
	Duties       []DuznostJa  `json:"duties"`
	Sectors      []SektorJa   `json:"sectors"`
	Areas        []PodrucjeJa `json:"areas"`
	Modules      []ModulJa    `json:"modules"`
}

// DuznostJa je valjana dužnost korisnika s dosegom
type DuznostJa struct {
	Title    string   `json:"title"`
	Role     string   `json:"role"`
	RoleID   string   `json:"role_id"`
	Scope    string   `json:"scope"`
	SectorID string   `json:"sector_id,omitempty"`
	AreaID   int      `json:"area_id,omitempty"`
	Sections []string `json:"sections,omitempty"`
	// Covers kaže riječima što dužnost pokriva, da model ne izmisli
	// dionicu kad je dužnost na cijelom području ili sektoru
	Covers    string     `json:"covers"`
	Primary   bool       `json:"primary,omitempty"`
	Temporary bool       `json:"temporary,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// SektorJa je sektor u kojem korisnik ima dužnost
type SektorJa struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PodrucjeJa je branjeno područje u kojem korisnik ima dužnost
type PodrucjeJa struct {
	ID       int    `json:"id"`
	SectorID string `json:"sector_id"`
	Name     string `json:"name"`
}

// ModulJa je modul programa koji korisnik vidi u izborniku, s popisom
// stranica u njemu (npr. Prognoze su u Očitanjima) i pravom upisa u njemu
type ModulJa struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Contains string `json:"contains"`
	// CanWrite: smije li korisnik u modulu išta upisati (upisujeU)
	CanWrite bool `json:"can_write"`
}

// whoami: tko je korisnik, s istim modulima kao izbornik na webu
func (iz Izvori) whoami(ctx context.Context, k Korisnik, _ json.RawMessage) (any, error) {
	v, err := iz.Moduli.Visibility(ctx, k.User, k.Perms)
	if err != nil {
		return nil, err
	}
	duznosti := models.VazecaZaduzenja(k.User.Duties, iz.Sat())
	sektori, err := iz.Ustroj.ListSectors(ctx)
	if err != nil {
		return nil, err
	}
	podrucja, err := iz.Ustroj.ListAreas(ctx, "")
	if err != nil {
		return nil, err
	}
	u := k.User
	return Ja{Username: u.Username, FullName: u.FullName, Title: u.Title, Organization: u.OrgName,
		Role: u.PrimaryRole().Label(), GlobalAdmin: u.IsGlobalAdmin || k.Perms.IsGlobalAdmin,
		Duties: duznostiJa(duznosti, sektori, podrucja), Sectors: sektoriDuznosti(duznosti, sektori),
		Areas: podrucjaDuznosti(duznosti, podrucja), Modules: moduliJa(v, k.Perms)}, nil
}

// duznostiJa su dužnosti za odgovor
func duznostiJa(duznosti []models.Duty, sektori []models.Sector, podrucja []models.Area) []DuznostJa {
	out := []DuznostJa{}
	for _, d := range duznosti {
		dj := DuznostJa{Title: d.Title, Role: d.Role.Label(), RoleID: string(d.Role), Scope: string(d.Doseg()),
			Sections: d.Dionice(), Primary: d.IsPrimary, Temporary: d.IsTemporary, ExpiresAt: d.ExpiresAt}
		if d.SectorID != nil {
			dj.SectorID = *d.SectorID
		}
		if d.AreaID != nil {
			dj.AreaID = *d.AreaID
		}
		dj.Covers = obuhvatDuznosti(dj, sektori, podrucja)
		out = append(out, dj)
	}
	return out
}

// obuhvatDuznosti je doseg dužnosti riječima: dionice, ili cijelo
// područje ili sektor bez zasebne dionice (vodočuvar zadužen za cijelo
// branjeno područje nema svoju dionicu)
func obuhvatDuznosti(d DuznostJa, sektori []models.Sector, podrucja []models.Area) string {
	doseg := models.ScopeType(d.Scope)
	switch {
	case len(d.Sections) == 1:
		return "dionica " + d.Sections[0]
	case len(d.Sections) > 1:
		return "dionice " + strings.Join(d.Sections, ", ")
	case doseg == models.ScopeAll:
		return "svi sektori i branjena područja, bez zasebne dionice"
	case doseg == models.ScopeSector && d.SectorID != "":
		return "cijeli sektor " + imeSektora(d.SectorID, sektori) + ", bez zasebne dionice"
	case doseg == models.ScopeArea && d.AreaID > 0:
		return "cijelo branjeno područje " + imePodrucja(d.AreaID, podrucja) + ", bez zasebne dionice"
	case d.AreaID > 0:
		return "dionice nisu upisane; branjeno područje " + imePodrucja(d.AreaID, podrucja)
	}
	return "doseg nije upisan"
}

// imePodrucja: „16 (Mali sliv Baranja)”, ili samo broj kad ga nema u
// registru
func imePodrucja(id int, podrucja []models.Area) string {
	for _, a := range podrucja {
		if a.ID == id && a.Name != "" {
			return fmt.Sprintf("%d (%s)", id, a.Name)
		}
	}
	return strconv.Itoa(id)
}

// imeSektora: „B (Sektor B — Dunav i donja Drava)”, ili samo oznaka
func imeSektora(id string, sektori []models.Sector) string {
	for _, s := range sektori {
		if s.ID == id && s.Name != "" {
			return id + " (" + s.Name + ")"
		}
	}
	return id
}

// sektoriDuznosti su sektori dužnosti s nazivom iz registra, svaki jednom
func sektoriDuznosti(duznosti []models.Duty, sektori []models.Sector) []SektorJa {
	imena := map[string]string{}
	for _, s := range sektori {
		imena[s.ID] = s.Name
	}
	out, vidjeno := []SektorJa{}, map[string]bool{}
	for _, d := range duznosti {
		if d.SectorID == nil || *d.SectorID == "" || vidjeno[*d.SectorID] {
			continue
		}
		vidjeno[*d.SectorID] = true
		out = append(out, SektorJa{ID: *d.SectorID, Name: imena[*d.SectorID]})
	}
	return out
}

// podrucjaDuznosti su branjena područja dužnosti s nazivom iz registra,
// svako jednom
func podrucjaDuznosti(duznosti []models.Duty, podrucja []models.Area) []PodrucjeJa {
	poID := map[int]models.Area{}
	for _, a := range podrucja {
		poID[a.ID] = a
	}
	out, vidjeno := []PodrucjeJa{}, map[int]bool{}
	for _, d := range duznosti {
		if d.AreaID == nil || vidjeno[*d.AreaID] {
			continue
		}
		vidjeno[*d.AreaID] = true
		a := poID[*d.AreaID]
		out = append(out, PodrucjeJa{ID: *d.AreaID, SectorID: a.SectorID, Name: a.Name})
	}
	return out
}

// moduliJa su vidljivi moduli redom izbornika, s pravom upisa u svakom
func moduliJa(v models.Visibility, perms *models.UserPermissions) []ModulJa {
	out := []ModulJa{}
	opis := map[string]string{}
	for _, m := range models.Modules {
		opis[m.ID] = m.Desc
	}
	for _, id := range v.List() {
		out = append(out, ModulJa{ID: id, Label: models.ModuleLabel(id), Contains: opis[id], CanWrite: upisujeU(id, perms)})
	}
	return out
}

// upisujeU javlja smije li osoba u modulu išta upisati, po pravilima kojima
// program pušta upis: Administraciju mijenja samo globalni administrator,
// u Djelatnicima dužnosti i račune mijenja samo uprava, a u ostalim
// modulima upisuje tko ima ikakvo pravo upisa (npr. očitanje na tuđu letvu
// uz izvor). Gost i preglednik nemaju ga nigdje.
func upisujeU(modul string, perms *models.UserPermissions) bool {
	switch modul {
	case models.ModuleAdmin:
		return perms != nil && perms.IsGlobalAdmin
	case models.ModuleUsers:
		return perms.Upravlja()
	}
	return perms.UpisujeIgdje()
}
