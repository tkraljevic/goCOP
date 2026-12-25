package models

import "slices"

// Sudionici obrane: tko sve u obrani od poplava ima ulogu i što mu ona daje.
// Šifre uloga nose ovlasti i ne mijenjaju se; nazive organizacija smije
// zvati po svome (OrgTerms.RoleLabels), jer druga vodna organizacija
// vodočuvara ili rukovoditelja zove drukčije.

// RoleDef je jedna uloga u katalogu sudionika obrane
type RoleDef struct {
	Role  Role
	Group string    // razina ustroja ili mjesto u obrani kojem uloga pripada
	Name  string    // zadani naziv (Hrvatske vode)
	Desc  string    // što uloga smije u programu
	Scope ScopeType // prirodni doseg: što dužnost s tom ulogom mora imati
}

// Skupine sudionika, redom od vrha ustroja prema terenu
const (
	RoleGroupLevel1   = "Razina 1"
	RoleGroupLevel2   = "Razina 2"
	RoleGroupLevel3   = "Razina 3"
	RoleGroupLevel4   = "Razina 4"
	RoleGroupField    = "Teren"
	RoleGroupExternal = "Vanjski suradnici"
	RoleGroupGuest    = "Gost"
	RoleGroupProgram  = "Program"
)

// RoleCatalog su sve uloge koje program poznaje, redom kojim se nude u
// obrascima: od najviše prema terenu
var RoleCatalog = []RoleDef{
	{RoleNationalLeader, RoleGroupLevel1, "Glavni rukovoditelj (za cijelu RH)", "vodi obranu cijele organizacije; puna prava u programu", ScopeAll},
	{RoleNationalDeputy, RoleGroupLevel1, "Zamjenik Glavnog rukovoditelja (za cijelu RH)", "zamjenjuje glavnog rukovoditelja; puna prava", ScopeAll},
	{RoleMainCenterLeader, RoleGroupLevel1, "Voditelj Glavnog centra obrane od poplava", "vodi glavni centar obrane po nalogu glavnog rukovoditelja: vodi evidenciju u programu, piše izvješća i koordinira centre sektora; puna prava", ScopeAll},
	{RoleMainCenterDeputy, RoleGroupLevel1, "Zamjenik voditelja Glavnog centra obrane od poplava", "zamjenjuje voditelja glavnog centra u istom poslu; puna prava", ScopeAll},
	{RoleSectorMainDeputy, RoleGroupLevel1, "Zamjenik Glavnog rukovoditelja za sektor", "imenovanje s razine 1: prava glavnog rukovoditelja, ali u okviru svog sektora; u pravilu ista osoba kao rukovoditelj sektora", ScopeSector},
	{RoleSectorLeader, RoleGroupLevel2, "Rukovoditelj sektora", "vodi obranu sektora; upravlja sektorom i njegovim područjima", ScopeSector},
	{RoleSectorDeputy, RoleGroupLevel2, "Zamjenik rukovoditelja sektora", "zamjenjuje rukovoditelja sektora; ista prava", ScopeSector},
	{RoleSectorAreaDeputy, RoleGroupLevel2, "Zamjenik rukovoditelja sektora za branjeno područje", "imenovanje s razine 2: prava rukovoditelja sektora, ali u okviru svog branjenog područja; u pravilu ista osoba kao rukovoditelj branjenog područja", ScopeArea},
	{RoleCopLeader, RoleGroupLevel2, "Voditelj Centra obrane od poplava", "vodi centar obrane po nalogu rukovoditelja sektora: vodi evidenciju u programu, piše izvješća, koordinira područja i djelatnike; upravlja sektorom", ScopeSector},
	{RoleCopDeputy, RoleGroupLevel2, "Zamjenik voditelja Centra obrane od poplava", "zamjenjuje voditelja centra u istom poslu; ista prava", ScopeSector},
	{RoleOperator, RoleGroupLevel2, "Dežurni operater u COP-u", "privremena dužnost za vrijeme aktivne obrane: dežura u centru, prima očitanja i vodi dnevnik u dosegu zaduženja; upisuje se kao privremena, s rokom", ScopeSector},
	{RoleAreaLeader, RoleGroupLevel3, "Rukovoditelj branjenog područja", "vodi obranu jednog branjenog područja; upravlja područjem i njegovim dionicama", ScopeArea},
	{RoleAreaDeputy, RoleGroupLevel3, "Zamjenik rukovoditelja branjenog područja", "zamjenjuje rukovoditelja područja; ista prava", ScopeArea},
	{RoleContractOfficerA2, RoleGroupLevel3, "Ovlaštenik za praćenje ugovora programa usluga A2", "prati ugovor održavanja vodotoka, međudržavnih voda, retencija, bujica, kanala I. i II. reda i nasipa u području; upravlja područjem", ScopeArea},
	{RoleContractDeputyA2, RoleGroupLevel3, "Zamjenik ovlaštenika za praćenje ugovora programa usluga A2", "zamjenjuje ovlaštenika A2; ista prava", ScopeArea},
	{RoleContractOfficerA3, RoleGroupLevel3, "Ovlaštenik za praćenje ugovora programa usluga A3", "prati ugovor održavanja kanala III. i IV. reda u području; upravlja područjem", ScopeArea},
	{RoleContractDeputyA3, RoleGroupLevel3, "Zamjenik ovlaštenika za praćenje ugovora programa usluga A3", "zamjenjuje ovlaštenika A3; ista prava", ScopeArea},
	{RoleSectionLeader, RoleGroupLevel4, "Rukovoditelj dionice", "vodi obranu na svojim dionicama (razina 4: dionica); upisuje očitanja i dnevnike za njih", ScopeSection},
	{RoleSectionDeputy, RoleGroupLevel4, "Zamjenik rukovoditelja dionice", "zamjenjuje rukovoditelja dionice; ista prava na njegovim dionicama", ScopeSection},
	{RoleWaterGuard, RoleGroupField, "Vodočuvar", "obilazi svoje dionice i objekte, očitava letve i rukuje ustavama po nalogu; dužnosti po Pravilniku o uvjetima za obavljanje vodočuvarske službe; terenski pogled", ScopeSection},
	{RoleMachinist, RoleGroupField, "Strojar", "rukuje crpnom stanicom i njezinim zapornicama po nalogu rukovoditelja; terenski pogled", ScopeSection},
	{RoleFacilityOperator, RoleGroupField, "Rukovatelj", "rukuje objektom obrane; terenski pogled", ScopeSection},
	{RoleCrewLeader, RoleGroupField, "Voditelj posade objekta", "vodi posadu na objektu; terenski pogled", ScopeSection},
	{RoleWarehouseKeeper, RoleGroupField, "Skladištar", "vodi skladište sredstava za obranu svog područja: primke, izdavanje na teren, punjenje vreća, godišnji popis", ScopeArea},
	{RoleServiceLeaderForeman, RoleGroupExternal, "Voditelj usluga / Poslovođa", "vodi radove ugovornog izvođača; vidi teren i vodi vlastite dnevnike", ScopeArea},
	{RoleContractorAreaLeader, RoleGroupExternal, "Rukovoditelj obrane izvođača za branjeno područje", "vodi obranu na strani firme izvođača na svom području: kao voditelj usluga vodi dnevnike usluga svoje firme, vidi stanje obrane i prognozu sektora, čita rješenja i obavijesti područja i upisuje vodostaj na letvama područja", ScopeArea},
	{RoleContractorAreaDeputy, RoleGroupExternal, "Zamjenik rukovoditelja obrane izvođača", "zamjenjuje rukovoditelja obrane izvođača; ista prava", ScopeArea},
	{RoleGuest, RoleGroupGuest, "Gost", "račun za posjetitelja obrane (civilna zaštita, uprava, mediji): gleda teren i vodostaje, ne upisuje", ScopeAll},
	{RoleAnalyst, RoleGroupGuest, "Analitičar", "analiza prognoze za Hrvatske vode: vidi što i Gost i preuzima paket za analizu, ne upisuje", ScopeAll},
	{RoleViewer, RoleGroupProgram, "Preglednik (samo čitanje)", "gleda, ne upisuje", ScopeAll},
}

// RazinaUprave je razina uprave koju uloga daje nad računima i dužnostima:
// 1 uprava organizacije (globalni administrator), 2 uprava sektora, 3 uprava
// područja, 0 kad uloga ne upravlja. Razlikuje se od razine u katalogu
// (Rank) za dvije uloge: zamjenik glavnog rukovoditelja za sektor upravlja
// sektorom, a zamjenik rukovoditelja sektora za područje područjem. Voditelj
// usluga izvođača je vanjska osoba: piše, ali ne upravlja računima.
func (r Role) RazinaUprave() int {
	switch r {
	case RoleGlobalAdmin, RoleNationalLeader, RoleNationalDeputy, RoleMainCenterLeader, RoleMainCenterDeputy:
		return 1
	case RoleCopLeader, RoleCopDeputy, RoleAreaAdmin, RoleSectorMainDeputy, RoleSectorLeader, RoleSectorDeputy:
		return 2
	case RoleSectorAreaDeputy, RoleAreaLeader, RoleAreaDeputy, RoleContractOfficerA2, RoleContractOfficerA3,
		RoleContractDeputyA2, RoleContractDeputyA3:
		return 3
	}
	return 0
}

// RazinaZaUpravu je razina uloge za pravila uprave: razina uprave koju
// daje, a kad ne upravlja, razina iz kataloga
func (r Role) RazinaZaUpravu() int {
	if u := r.RazinaUprave(); u > 0 {
		return u
	}
	return r.Rank()
}

// Rank je razina s koje se uloga dodjeljuje: 1 uprava organizacije, 2 sektor,
// 3 područje, 4 dionica, 5 teren i ostali. Dužnost smije dati samo tko je na
// toj razini ili iznad nje.
func (r Role) Rank() int {
	switch r {
	case RoleGlobalAdmin:
		return 1
	case RoleAreaAdmin:
		return 2
	case RoleFieldWorker:
		return 5
	}
	for _, d := range RoleCatalog {
		if d.Role == r {
			switch d.Group {
			case RoleGroupLevel1:
				return 1
			case RoleGroupLevel2:
				return 2
			case RoleGroupLevel3:
				return 3
			case RoleGroupLevel4:
				return 4
			}
			return 5
		}
	}
	return 5
}

// CatalogIndex je mjesto uloge u katalogu. Katalog je posložen po težini —
// rukovoditelj pa zamjenik, voditelj centra pa njegov zamjenik — pa isti
// redoslijed vrijedi i za popise ljudi unutar razine. Nepoznata uloga ide na
// kraj.
func (r Role) CatalogIndex() int {
	for i, d := range RoleCatalog {
		if d.Role == r {
			return i
		}
	}
	return len(RoleCatalog)
}

// GroupLabel je naziv razine s koje uloga dolazi ("Razina 2", "Teren"), onako
// kako uloge razvrstava katalog. Rank daje isti poredak brojem; ovo je za
// ispis, da se na ekranu vidi zašto netko stoji prije nekoga.
func (r Role) GroupLabel() string {
	for _, d := range RoleCatalog {
		if d.Role == r {
			return d.Group
		}
	}
	return ""
}

// NaturalScope je doseg koji uloga sama određuje
func (r Role) NaturalScope() ScopeType {
	switch r {
	case RoleGlobalAdmin:
		return ScopeAll
	case RoleAreaAdmin:
		return ScopeSector
	case RoleFieldWorker:
		return ScopeSection
	}
	for _, d := range RoleCatalog {
		if d.Role == r {
			return d.Scope
		}
	}
	return ScopeSection
}

// ProgramUgovora je program usluga („A.02” ili „A.03”) čiji ugovor uloga
// prati: ovlaštenik za praćenje ugovora i njegov zamjenik. Ostale uloge ne
// prate ugovor i daju prazno.
func (r Role) ProgramUgovora() string {
	switch r {
	case RoleContractOfficerA2, RoleContractDeputyA2:
		return "A.02"
	case RoleContractOfficerA3, RoleContractDeputyA3:
		return "A.03"
	}
	return ""
}

// UlogeUgovora su uloge koje prate ugovor programa („A.02” ili „A.03”):
// ovlaštenik za praćenje ugovora i njegov zamjenik (ProgramUgovora). Prazan
// program daje uloge svih programa.
func UlogeUgovora(program string) []Role {
	var out []Role
	for _, d := range RoleCatalog {
		if p := d.Role.ProgramUgovora(); p != "" && (program == "" || p == program) {
			out = append(out, d.Role)
		}
	}
	return out
}

// ulogeIzvodjaca su uloge na strani firme izvođača: voditelj usluga /
// poslovođa te rukovoditelj obrane izvođača i zamjenik. Firma ih plaća, a
// ne Hrvatske vode, pa ne vide dnevnik COP-a ni dežurstva, ne ulaze u plan
// dežurstava ni u obračun sati, a u dnevnicima usluga vide samo svoju firmu.
var ulogeIzvodjaca = []Role{RoleServiceLeaderForeman, RoleContractorAreaLeader, RoleContractorAreaDeputy}

// UlogeIzvodjaca su uloge na strani firme izvođača (Izvodjac)
func UlogeIzvodjaca() []Role { return slices.Clone(ulogeIzvodjaca) }

// Izvodjac javlja je li uloga na strani firme izvođača (ulogeIzvodjaca)
func (r Role) Izvodjac() bool { return slices.Contains(ulogeIzvodjaca, r) }

// ObranaIzvodjaca javlja je li uloga rukovoditelj obrane izvođača za
// branjeno područje ili njegov zamjenik (Odluke (22. 11. 2026.)). Uz prava
// voditelja usluga vide stanje obrane i prognozu sektora, a pišu samo na
// svom području: dužnost im ne daje rad u cijelom sektoru
// (NewUserPermissions). Dužnost dobiva samo račun pravne osobe čija je
// firma aktivna i vezana na to područje.
func (r Role) ObranaIzvodjaca() bool {
	return r == RoleContractorAreaLeader || r == RoleContractorAreaDeputy
}

// ulogeBezUpisa samo gledaju: preglednik, gost i analitičar
var ulogeBezUpisa = []Role{RoleViewer, RoleGuest, RoleAnalyst}

// Writes javlja daje li uloga pravo upisa; preglednik, gost i analitičar
// samo gledaju, a nepoznata uloga (npr. stigla razmjenom s novijeg čvora) ne
// daje ništa
func (r Role) Writes() bool { return !slices.Contains(ulogeBezUpisa, r) && r.Poznata() }

// MijenjaRegistre javlja mijenja li uloga registre (dionice, objekte, letve
// i popis održavanja) u svom dosegu: uprava i rukovoditelji, pa i
// rukovoditelj dionice i zamjenik. Ostali registre samo gledaju, i kad u
// istom dosegu upisuju očitanja, dnevnike ili skladište (Odluke
// (25. 12. 2026.)).
func (r Role) MijenjaRegistre() bool { return r.RazinaUprave() > 0 || r.vodiDionice() }

// Poznata javlja zna li ovaj program ulogu: je li u katalogu ili je jedna od
// posebnih (globalni administrator, uprava sektora iz ranijih izdanja,
// terenski radnik)
func (r Role) Poznata() bool {
	switch r {
	case RoleGlobalAdmin, RoleAreaAdmin, RoleFieldWorker:
		return true
	}
	return r.CatalogIndex() < len(RoleCatalog)
}

// RoleGroups su skupine kataloga redom pojavljivanja
func RoleGroups() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range RoleCatalog {
		if !seen[d.Group] {
			seen[d.Group] = true
			out = append(out, d.Group)
		}
	}
	return out
}

// DefaultLabel je zadani naziv uloge, bez obzira na postavke organizacije
func (r Role) DefaultLabel() string {
	switch r {
	case RoleGlobalAdmin:
		return "Globalni administrator"
	case RoleAreaAdmin:
		return "Voditelj / Zamjenik COP-a"
	case RoleFieldWorker:
		return RoleWaterGuard.DefaultLabel()
	}
	for _, d := range RoleCatalog {
		if d.Role == r {
			return d.Name
		}
	}
	return string(r)
}

// Label je naziv uloge kako je zove organizacija; bez vlastitog naziva zadani
func (r Role) Label() string {
	key := r
	if r == RoleFieldWorker {
		key = RoleWaterGuard
	}
	if l := Terms().RoleLabels[string(key)]; l != "" {
		return l
	}
	return r.DefaultLabel()
}
