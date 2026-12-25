package models

import (
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Role definira ulogu/razinu ovlasti korisnika za određeno zaduženje
type Role string

const (
	RoleGlobalAdmin          Role = "GLOBAL_ADMIN"           // Cjelokupno upravljanje sustavom i svim korisnicima
	RoleNationalLeader       Role = "NATIONAL_LEADER"        // Glavni rukovoditelj obrane od poplava (za cijelu RH)
	RoleNationalDeputy       Role = "NATIONAL_DEPUTY"        // Zamjenik Glavnog rukovoditelja (za cijelu RH)
	RoleMainCenterLeader     Role = "MAIN_CENTER_LEADER"     // Voditelj Glavnog centra obrane od poplava
	RoleMainCenterDeputy     Role = "MAIN_CENTER_DEPUTY"     // Zamjenik voditelja Glavnog centra obrane od poplava
	RoleSectorMainDeputy     Role = "SECTOR_MAIN_DEPUTY"     // Zamjenik Glavnog rukovoditelja za sektor
	RoleSectorLeader         Role = "SECTOR_LEADER"          // Rukovoditelj sektora
	RoleSectorDeputy         Role = "SECTOR_DEPUTY"          // Zamjenik rukovoditelja sektora
	RoleSectorAreaDeputy     Role = "SECTOR_AREA_DEPUTY"     // Zamjenik rukovoditelja sektora za branjeno područje
	RoleCopLeader            Role = "COP_LEADER"             // Voditelj Centra obrane od poplava
	RoleCopDeputy            Role = "COP_DEPUTY"             // Zamjenik voditelja Centra obrane od poplava
	RoleAreaAdmin            Role = "AREA_ADMIN"             // Voditelji COP-a i zamjenici (legacy alias)
	RoleAreaLeader           Role = "AREA_LEADER"            // Rukovoditelj branjenog područja
	RoleAreaDeputy           Role = "AREA_DEPUTY"            // Zamjenik rukovoditelja branjenog područja
	RoleSectionLeader        Role = "SECTION_LEADER"         // Rukovoditelj dionice
	RoleSectionDeputy        Role = "SECTION_DEPUTY"         // Zamjenik rukovoditelja dionice
	RoleContractOfficerA2    Role = "CONTRACT_OFFICER_A2"    // Ovlaštenik za praćenje ugovora programa usluga A2
	RoleContractOfficerA3    Role = "CONTRACT_OFFICER_A3"    // Ovlaštenik za praćenje ugovora programa usluga A3
	RoleContractDeputyA2     Role = "CONTRACT_DEPUTY_A2"     // Zamjenik ovlaštenika za praćenje ugovora A2
	RoleContractDeputyA3     Role = "CONTRACT_DEPUTY_A3"     // Zamjenik ovlaštenika za praćenje ugovora A3
	RoleServiceLeaderForeman Role = "SERVICE_LEADER_FOREMAN" // Voditelj usluga / Poslovođa (licencirane firme)
	RoleContractorAreaLeader Role = "CONTRACTOR_AREA_LEADER" // Rukovoditelj obrane izvođača za branjeno područje
	RoleContractorAreaDeputy Role = "CONTRACTOR_AREA_DEPUTY" // Zamjenik rukovoditelja obrane izvođača
	RoleOperator             Role = "OPERATOR"               // Dežurni operater u COP-u
	RoleWaterGuard           Role = "WATER_GUARD"            // Vodočuvar
	RoleMachinist            Role = "MACHINIST"              // Strojar
	RoleFacilityOperator     Role = "FACILITY_OPERATOR"      // Rukovatelj
	RoleCrewLeader           Role = "CREW_LEADER"            // Voditelj posade objekta
	RoleWarehouseKeeper      Role = "WAREHOUSE_KEEPER"       // Skladištar sredstava za obranu
	RoleFieldWorker          Role = "FIELD_WORKER"           // Terenski radnik (legacy alias)
	RoleGuest                Role = "GUEST"                  // Gost: račun za posjetitelja obrane, samo gleda
	RoleAnalyst              Role = "ANALYST"                // Analitičar: analiza prognoze za Hrvatske vode, gleda kao Gost
	RoleViewer               Role = "VIEWER"                 // Preglednik (samo čitanje)
)

// ScopeType definira prostorni doseg zaduženja
type ScopeType string

const (
	ScopeAll     ScopeType = "ALL"     // Cijela Republika Hrvatska
	ScopeSector  ScopeType = "SECTOR"  // Sektor (npr. Sektor B)
	ScopeArea    ScopeType = "AREA"    // Branjeno područje (npr. Područje 15)
	ScopeSection ScopeType = "SECTION" // Specifične dionice (jedna ili više)
)

// OrgType definira tip organizacije korisnika
type OrgType string

const (
	OrgHrvatskeVode OrgType = "HRVATSKE_VODE"
	OrgPravnaOsoba  OrgType = "PRAVNA_OSOBA"
	OrgVanjski      OrgType = "VANJSKI"
)

// Label je vrsta organizacije za prikaz; matična organizacija nosi naziv iz
// postavki razine 1
func (o OrgType) Label() string {
	switch o {
	case OrgHrvatskeVode:
		return Terms().OrgName
	case OrgPravnaOsoba:
		return "Ugovorni izvođač (pravna osoba)"
	case OrgVanjski:
		return "Vanjska služba (CZ / MUP / 112)"
	default:
		return string(o)
	}
}

// Duty predstavlja konkretnu funkciju ili zaduženje osobe.
// Jedna osoba može imati više funkcija istovremeno (npr. voditelj COP-a, rukovoditelj sektora i zadužen za dionice).
type Duty struct {
	ID           uuid.UUID  `json:"id"`
	UserID       uuid.UUID  `json:"user_id"`
	Title        string     `json:"title"`      // Naziv dužnosti (npr. "Voditelj COP Osijek", "Rukovoditelj dionica A.19.1 - A.19.4")
	Role         Role       `json:"role"`       // Uloga u operativnom smislu
	ScopeType    ScopeType  `json:"scope_type"` // SECTOR, AREA, SECTION, ALL
	SectorID     *string    `json:"sector_id,omitempty"`
	AreaID       *int       `json:"area_id,omitempty"`
	SectionCodes string     `json:"section_codes,omitempty"` // Više dionica odvojenih zarezom, npr. "A.19.1, A.19.2, A.19.3"
	IsPrimary    bool       `json:"is_primary"`              // Primarna funkcija za prikaz uz ime
	IsTemporary  bool       `json:"is_temporary"`            // Je li privremena ispomoć ili stalna dužnost
	Reason       string     `json:"reason,omitempty"`        // Razlog (kod ispomoći)
	AssignedBy   *uuid.UUID `json:"assigned_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	// ExpiresAt je stvarni istek, kako ga provjerava svaki dio programa (i
	// čvor starije inačice): stalna dužnost ga nema, a privremenoj je
	// najraniji od Rok, kraja obrane (IsticeSObranom) i isteka dužnosti iz
	// koje je dodijeljena (OvisiO)
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	IsActive  bool       `json:"is_active"`
	// Rok je zadani prestanak privremene dužnosti: obrazac „Vrijedi zaključno
	// s” 14. 10. daje 15. 10. u 0 h po hrvatskom vremenu (PrestanakNakonDana)
	Rok *time.Time `json:"rok,omitempty"`
	// IsticeSObranom: privremeno imenovanje vrijedi dok na njegovim dionicama,
	// odnosno u branjenom području, traje redovna ili izvanredna obrana ili
	// izvanredno stanje (models.PrestanakRedovneObrane)
	IsticeSObranom bool `json:"istece_s_obranom,omitempty"`
	// OvisiO je dužnost privremene uprave iz koje je ova dodijeljena: ističe
	// zajedno s njom
	OvisiO *uuid.UUID `json:"ovisi_o,omitempty"`
}

// ZadaniRok je prestanak zadan pri dodjeli („Vrijedi zaključno s”): stvarni
// istek može biti raniji (kraj obrane, istek dužnosti iz koje je
// dodijeljena), a zapisi iz vremena prije zadanog roka imaju ga samo u isteku
func (d Duty) ZadaniRok() *time.Time {
	if d.Rok != nil || d.IsticeSObranom || d.OvisiO != nil {
		return d.Rok
	}
	return d.ExpiresAt
}

// PrijasnjeZaduzenje je opozvano ili isteklo zaduženje kako ostaje u povijesti
// profila; OpozvanoAt je prazno kad je zaduženje samo isteklo
type PrijasnjeZaduzenje struct {
	Duty
	OpozvanoAt *time.Time
}

// Isteklo javlja je li zaduženje prestalo istekom roka, a ne opozivom
func (z PrijasnjeZaduzenje) Isteklo() bool { return z.IsActive && z.ExpiresAt != nil }

// User predstavlja matični korisnički račun djelatnika ili vanjskog suradnika
type User struct {
	ID                 uuid.UUID  `json:"id"`
	Username           string     `json:"username"`
	PasswordHash       string     `json:"-"`
	FullName           string     `json:"full_name"`
	Title              string     `json:"title"` // dipl.ing.građ., mag.ing.aedif...
	IsGlobalAdmin      bool       `json:"is_global_admin"`
	MustChangePassword bool       `json:"must_change_password"`
	OrgType            OrgType    `json:"org_type"`
	OrgName            string     `json:"org_name"`     // npr. "VGO Osijek, Splavarska 2a", "Bistra d.o.o."
	Phone              string     `json:"phone"`        // Telefon u uredu, s pozivnim brojem (npr. N/A)
	MobilePhone        string     `json:"mobile_phone"` // Broj mobitela (npr. 099-000-0000)
	ShortPhone         string     `json:"short_phone"`  // Lokal: skraćeni broj uredskog telefona u mreži (npr. N/A)
	ShortMobile        string     `json:"short_mobile"` // Skraćeni broj mobitela u zatvorenoj mreži (npr. 1234)
	Email              string     `json:"email"`
	IsActive           bool       `json:"is_active"`               // Smije li se osoba prijaviti — odluka administratora, a ne trag korištenja
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"` // Zadnja prijava, bilježi se s točnošću na dan
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`

	// Adresa e-pošte koju je globalni administrator potvrdio, pa PIN za
	// prijavu izvana smije ići na nju i izvan dopuštene domene (npr.
	// djelatnik tvrtke izvođača), te tko ju je i kada potvrdio. Potvrda
	// vrijedi samo dok je jednaka adresi računa (PotvrdaAdreseVrijedi):
	// promjena adrese bez nove potvrde sama je poništi.
	PINAdresaPotvrdena    string     `json:"pin_adresa_potvrdena,omitempty"`
	PINAdresuPotvrdio     string     `json:"pin_adresa_potvrdio,omitempty"` // ime administratora
	PINAdresaPotvrdenaKad *time.Time `json:"pin_adresa_potvrdena_kad,omitempty"`

	// Odlazak iz službe i dan odlaska (models.RazlogOdlaska); prazno dok
	// osoba radi. Ponovno uključen račun ih briše.
	Odlazak    RazlogOdlaska `json:"odlazak,omitempty"`
	OdlazakDan *time.Time    `json:"odlazak_dan,omitempty"`

	// Sve aktivne funkcije i zaduženja osobe (i stalna i privremena ispomoć)
	Duties []Duty `json:"duties,omitempty"`
}

// PotvrdaAdreseVrijedi javlja vrijedi li potvrda administratora za
// trenutnu adresu: potvrđena adresa jednaka je adresi računa, bez obzira na
// velika slova i razmake. Prazna adresa potvrde nema.
func (u *User) PotvrdaAdreseVrijedi() bool {
	a := strings.TrimSpace(u.Email)
	return a != "" && strings.EqualFold(a, strings.TrimSpace(u.PINAdresaPotvrdena))
}

// AccountState je stanje računa za prikaz. Zastavica is_active govori samo
// smije li se osoba prijaviti; ona ne razlikuje djelatnika koji program
// koristi od onoga koji svoj račun još nije ni preuzeo, a upravo ta razlika
// zanima administratora prije sezone obrane.
type AccountState string

const (
	AccountActive   AccountState = "ACTIVE"   // Osoba je preuzela račun i prijavljivala se
	AccountPending  AccountState = "PENDING"  // Račun postoji, osoba se još nije prijavila
	AccountDisabled AccountState = "DISABLED" // Administrator je isključio prijavu
)

// AccountState izvodi stanje računa. Mjerilo je zabilježena prijava, a ne
// zadana lozinka: račun kojim se nitko nije prijavio nije aktivan ni onda kad
// mu je lozinka već postavljena, jer ni takav nitko ne čita.
func (u *User) AccountState() AccountState {
	if !u.IsActive {
		return AccountDisabled
	}
	if u.LastLoginAt == nil {
		return AccountPending
	}
	return AccountActive
}

// Label je naziv stanja u sučelju
func (s AccountState) Label() string {
	switch s {
	case AccountDisabled:
		return "Isključen"
	case AccountPending:
		return "Nije se prijavio"
	default:
		return "Aktivan"
	}
}

// BadgeClass je CSS razred značke za stanje
func (s AccountState) BadgeClass() string {
	switch s {
	case AccountDisabled:
		return "badge-inactive"
	case AccountPending:
		return "badge-pending"
	default:
		return "badge-active"
	}
}

// vrijedi javlja je li dužnost aktivna i neistekla u trenutku sad
func (d Duty) vrijedi(sad time.Time) bool {
	return d.IsActive && (d.ExpiresAt == nil || !d.ExpiresAt.Before(sad))
}

// PrimaryDuty vraća primarnu funkciju korisnika: aktivnu, neisteklu
// primarnu, a kad je nema, prvu aktivnu i neisteklu
func (u *User) PrimaryDuty() *Duty {
	sad := time.Now()
	var prva *Duty
	for i := range u.Duties {
		d := &u.Duties[i]
		if !d.vrijedi(sad) {
			continue
		}
		if d.IsPrimary {
			return d
		}
		if prva == nil {
			prva = d
		}
	}
	return prva
}

// IsField javlja je li uloga terenska: ti ljudi očitavaju letve i vode
// dnevnik, pa im program nakon prijave otvara terenski pogled
func (r Role) IsField() bool {
	switch r {
	case RoleWaterGuard, RoleMachinist, RoleFacilityOperator, RoleCrewLeader, RoleFieldWorker:
		return true
	}
	return false
}

// IsFieldUser javlja radi li korisnik na terenu (bilo koja aktivna terenska dužnost)
func (u *User) IsFieldUser() bool {
	if u == nil || u.IsGlobalAdmin {
		return false
	}
	for _, d := range u.Duties {
		if d.IsActive && d.Role.IsField() {
			return true
		}
	}
	return false
}

// VidiVodocuvarskiDnevnik javlja smije li korisnik uopće u vodočuvarske
// dnevnike: vodočuvar u svoj, rukovoditelji, ovlaštenici, uprava i dežurni
// operater u tuđe, sve s aktivnom i neisteklom dužnošću. Strojari,
// rukovatelji, terenski radnici i skladištari nemaju što ondje tražiti; oni
// će imati svoje dnevnike. Ne vide ih ni gost, preglednik, nepoznata uloga
// ni voditelj usluga / poslovođa izvođača (Odluke (8. 10. 2026.), pitanje 1).
func (u *User) VidiVodocuvarskiDnevnik() bool {
	if u == nil {
		return false
	}
	if u.IsGlobalAdmin {
		return true
	}
	sad := time.Now()
	for _, d := range u.Duties {
		if d.CitaVodocuvarskiDnevnik(sad) {
			return true
		}
	}
	return false
}

// CitaVodocuvarskiDnevnik javlja otvara li ova dužnost vodočuvarske dnevnike
// u trenutku sad: aktivna je, neistekla, a uloga čita dnevnik. Pravo nad
// pojedinim listom gleda se po dužnosti, jer valjana dužnost na drugom
// području ne smije otvoriti dnevnik onoga na kojem je osoba gost ili joj
// je dužnost istekla.
func (d Duty) CitaVodocuvarskiDnevnik(sad time.Time) bool {
	return d.vrijedi(sad) && d.Role.citaVodocuvarskiDnevnik()
}

// citaVodocuvarskiDnevnik: vodočuvar (svoju knjigu) i svaka uloga koja
// nešto smije u tuđoj knjizi (OvlastKnjige)
func (r Role) citaVodocuvarskiDnevnik() bool {
	return r == RoleWaterGuard || r.OvlastKnjige() != KnjigaNe
}

// OvlastKnjige je ono što uloga smije u tuđoj knjizi vodočuvara (dnevni
// listovi i objavljene prijave s terena), u dosegu dužnosti. Ovjera lista i
// rješavanje prijave nisu ovdje: njih drži rukovoditelj branjenog područja i
// uprava iznad njega.
type OvlastKnjige int

// Ovlasti u tuđoj knjizi vodočuvara (Odluke (8. 10. 2026.), pitanje 1)
const (
	// KnjigaNe: ne čita (gost, preglednik, terenske uloge, skladištar,
	// voditelj usluga / poslovođa izvođača, nepoznata uloga)
	KnjigaNe OvlastKnjige = iota
	// KnjigaBiljeska: čita listove i prijave i upisuje bilješku, ali ne
	// parafira i ne zadaje zadatke (dežurni operater u COP-u)
	KnjigaBiljeska
	// KnjigaDionica: čita listove; prijave, parafa i bilješka samo uz vezu s
	// njegovom dionicom, a zadatak uz to samo dok na njoj traje obrana
	// (rukovoditelj dionice i zamjenik)
	KnjigaDionica
	// KnjigaSve: čita, parafira, upisuje bilješku i zadaje zadatke (uprava
	// razina 1 do 3, s ovlaštenicima za praćenje ugovora i zamjenicima)
	KnjigaSve
)

// OvlastKnjige je ovlast uloge u tuđoj knjizi vodočuvara
func (r Role) OvlastKnjige() OvlastKnjige {
	switch r {
	case RoleOperator:
		return KnjigaBiljeska
	case RoleSectionLeader, RoleSectionDeputy:
		return KnjigaDionica
	}
	if r.RazinaUprave() > 0 {
		return KnjigaSve
	}
	return KnjigaNe
}

// Dionice su šifre dionica upisane na dužnost, bez praznih
func (d Duty) Dionice() []string {
	var out []string
	for _, k := range strings.Split(d.SectionCodes, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// pokrivaDionicu javlja pokriva li dužnost dionicu: dužnost bez upisanih
// dionica pokriva cijeli svoj doseg, a s dionicama samo upisane
func (d Duty) pokrivaDionicu(dionica string) bool {
	return len(d.Dionice()) == 0 || d.navodiDionicu(dionica)
}

// navodiDionicu javlja je li dionica među upisanima na dužnost, bez obzira
// na velika slova
func (d Duty) navodiDionicu(dionica string) bool {
	for _, k := range d.Dionice() {
		if strings.EqualFold(k, dionica) {
			return true
		}
	}
	return false
}

// CuvaDionicu javlja čuva li vodočuvar po ovom zaduženju dionicu na
// branjenom području: zaduženje vodočuvara na tom području navodi dionicu,
// ili ne navodi nijednu pa pokriva cijelo područje. Vrijeme se ovdje ne
// gleda; koja zaduženja vrijede za koji dan daje ZaduzenjaUDanu.
func (d Duty) CuvaDionicu(areaID int, dionica string) bool {
	return d.cuvaPodrucje(areaID) && d.pokrivaDionicu(dionica)
}

// cuvaPodrucje javlja je li ovo zaduženje vodočuvara na branjenom području
func (d Duty) cuvaPodrucje(areaID int) bool {
	return d.Role == RoleWaterGuard && d.naPodrucju(areaID)
}

// VerzijaZaduzenja je zaduženje kako je stajalo od trenutka Od do sljedeće
// verzije istog zaduženja (knjiga verzija): izmjena u mjestu, opoziv ili
// produljenje daju novu verziju
type VerzijaZaduzenja struct {
	Duty
	Od time.Time
}

// SloziPovijestZaduzenja slaže povijest zaduženja osobe za ZaduzenjaUDanu.
// Za svako zaduženje (stanje na površini, i opozvano i isteklo) idu njegove
// ranije verzije iz knjige, redom nastanka, a kao zadnja stanje s površine,
// od trenutka zadnje verzije u knjizi. Zaduženje bez verzija u knjizi stoji
// u stanju s površine od svog nastanka. Zaduženje stoji od nastanka i kad
// mu prva verzija u knjizi dolazi poslije (odNastanka).
func SloziPovijestZaduzenja(zaduzenja []Duty, knjiga []VerzijaZaduzenja) []VerzijaZaduzenja {
	var out []VerzijaZaduzenja
	for _, d := range zaduzenja {
		ranije, od := verzijeZaduzenja(knjiga, d.ID), d.CreatedAt
		if n := len(ranije); n > 0 {
			ranije, od = ranije[:n-1], ranije[n-1].Od
		}
		out = append(out, odNastanka(append(ranije, VerzijaZaduzenja{Duty: d, Od: od}), d.CreatedAt)...)
	}
	return out
}

// odNastanka produljuje povijest jednog zaduženja unatrag do njegova
// nastanka. Zaduženje upisano mimo knjige verzija (imenik pri prvom
// pokretanju, starija baza) dobiva prvu verziju tek pri prvoj izmjeni,
// opozivu ili produljenju, a i verzija upisana uz nastanak nosi trenutak
// malo kasniji. Do prve verzije zaduženje je stajalo u njezinu obliku i
// aktivno, jer zaduženje nastaje aktivno, a tek opoziv ostavlja verziju:
// prva verzija koja je opoziv dobiva ispred sebe aktivnu.
func odNastanka(povijest []VerzijaZaduzenja, nastanak time.Time) []VerzijaZaduzenja {
	prva := povijest[0]
	if !nastanak.Before(prva.Od) {
		return povijest
	}
	if prva.IsActive {
		povijest[0].Od = nastanak
		return povijest
	}
	prva.IsActive, prva.Od = true, nastanak
	return append([]VerzijaZaduzenja{prva}, povijest...)
}

// verzijeZaduzenja su verzije iz knjige jednog zaduženja, redom kojim dolaze
func verzijeZaduzenja(knjiga []VerzijaZaduzenja, id uuid.UUID) []VerzijaZaduzenja {
	var out []VerzijaZaduzenja
	for _, v := range knjiga {
		if v.ID == id {
			out = append(out, v)
		}
	}
	return out
}

// ZaduzenjaUDanu su zaduženja koja su vrijedila u nekom trenutku dana dan
// po hrvatskom vremenu, svako u obliku u kojem je tada stajalo, iz povijesti
// koju slaže SloziPovijestZaduzenja. Zapis toga dana (dnevni list, prijava
// s terena) tako ostaje vezan uz zaduženje kakvo je tada bilo: i kad
// zaduženje poslije istekne, bude opozvano ili izmijenjeno, a zaduženje
// nastalo poslije ga ne dobiva. Zaduženje izmijenjeno toga dana daje obje
// verzije.
func ZaduzenjaUDanu(povijest []VerzijaZaduzenja, dan time.Time) []Duty {
	pocetak := pocetakDana(dan)
	kraj := pocetak.AddDate(0, 0, 1)
	var out []Duty
	for i, v := range povijest {
		do := kraj
		if i+1 < len(povijest) && povijest[i+1].ID == v.ID && povijest[i+1].Od.Before(kraj) {
			do = povijest[i+1].Od
		}
		if v.vrijediIzmedu(pocetak, do) {
			out = append(out, v.Duty)
		}
	}
	return out
}

// ZaduzenjaZaZapis su zaduženja uz koja je vezan zapis (dnevni list,
// prijava s terena) dana dan: ZaduzenjaUDanu. Zapis s dana prije nego što
// je osoba u programu dobila ikoje zaduženje (list ili prijava preneseni iz
// ranije evidencije, npr. uvozom iz BP16) vezan je uz zaduženja s kojima je
// u program ušla: ona koja su vrijedila na dan nastanka njezina prvog
// zaduženja. Zapis iz vremena između dvaju zaduženja nije vezan ni uz jedno.
func ZaduzenjaZaZapis(povijest []VerzijaZaduzenja, dan time.Time) []Duty {
	if prvi, ima := pocetakPovijesti(povijest); ima && pocetakDana(dan).Before(pocetakDana(prvi)) {
		dan = prvi
	}
	return ZaduzenjaUDanu(povijest, dan)
}

// pocetakPovijesti je najraniji trenutak od kojeg stoji ikoja verzija u
// povijesti zaduženja; bez povijesti ga nema
func pocetakPovijesti(povijest []VerzijaZaduzenja) (time.Time, bool) {
	if len(povijest) == 0 {
		return time.Time{}, false
	}
	prvi := povijest[0].Od
	for _, v := range povijest[1:] {
		if v.Od.Before(prvi) {
			prvi = v.Od
		}
	}
	return prvi, true
}

// vrijediIzmedu javlja vrijedi li verzija zaduženja u nekom trenutku od od
// do do (bez do): tada stoji (od Od), aktivna je i neistekla. Prva verzija
// stoji od nastanka zaduženja, pa zaduženje ne vrijedi prije nastanka.
func (v VerzijaZaduzenja) vrijediIzmedu(od, do time.Time) bool {
	if v.Od.After(od) {
		od = v.Od
	}
	return v.IsActive && od.Before(do) && (v.ExpiresAt == nil || v.ExpiresAt.After(od))
}

// VazecaZaduzenja su zaduženja koja vrijede u trenutku sad: aktivna i
// neistekla
func VazecaZaduzenja(zaduzenja []Duty, sad time.Time) []Duty {
	var out []Duty
	for _, d := range zaduzenja {
		if d.vrijedi(sad) {
			out = append(out, d)
		}
	}
	return out
}

// pocetakDana je ponoć dana t po hrvatskom vremenu
func pocetakDana(t time.Time) time.Time {
	g, m, d := t.In(Zagreb).Date()
	return time.Date(g, m, d, 0, 0, 0, 0, Zagreb)
}

// naPodrucju javlja je li dužnost upisana na to branjeno područje
func (d Duty) naPodrucju(areaID int) bool {
	return d.AreaID != nil && *d.AreaID == areaID
}

// PrimaryRole je uloga koja se pokazuje uz ime: primarna dužnost, jer je
// administracija programa zastavica na računu, a ne mjesto u obrani. Tko
// nema dužnosti, a administrira, pokazuje se kao administrator.
func (u *User) PrimaryRole() Role {
	if pd := u.PrimaryDuty(); pd != nil {
		return pd.Role
	}
	if u.IsGlobalAdmin {
		return RoleGlobalAdmin
	}
	return RoleViewer
}

// Session predstavlja korisničku sesiju. Sesije su lokalne: ne sinkroniziraju
// se, jer prijava na jednom računalu nije prijava na drugom.
type Session struct {
	ID     uuid.UUID `json:"id"`
	UserID uuid.UUID `json:"user_id"`
	// ViewingAs je djelatnik čijim očima administrator trenutno gleda program.
	// Stoji na sesiji, a ne u kolačiću, da ga preglednik ne može podmetnuti.
	ViewingAs *uuid.UUID `json:"viewing_as,omitempty"`
	IPAddress string     `json:"ip_address"`
	UserAgent string     `json:"user_agent"`
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	// LozinkaOtisak je otisak sažetka lozinke kad je sesija otvorena
	// (repository.OtisakLozinke); sesija vrijedi dok se slaže s lozinkom računa
	LozinkaOtisak string `json:"-"`
}

// UserPermissions sadrži zbirne ovlasti izvedene iz svih funkcija korisnika.
//
// Pravo pisanja ide po dosegu dužnosti: dužnost sektora piše u sektoru,
// dužnost područja u području, dužnost dionica na tim dionicama. Dužnost
// područja ili dionice nosi i sektor (normalizeScope ga upiše iz područja),
// ali on joj ne daje pisanje po sektoru; zato SektoriDuznosti i
// PodrucjaDuznosti stoje odvojeno, za prikaz i zadani izbor, a sektor još
// samo za upis očitanja na letvu koju prati (RadiUSektoru).
type UserPermissions struct {
	User            User
	IsGlobalAdmin   bool
	AdminSectors    map[string]bool // Sektori u kojima je korisnik administrator
	AdminAreas      map[int]bool    // Područja u kojima je korisnik administrator
	AllowedSectors  map[string]bool // Sektori s pravom pisanja (dužnost s dosegom sektora)
	AllowedAreas    map[int]bool    // Branjena područja s pravom pisanja (dužnost područja, ili terenska bez dionica)
	AllowedSections map[string]bool // Pojedinačne dionice s pravom pisanja
	// RegistarSektori, RegistarPodrucja i RegistarDionice su isti dosezi, ali
	// samo iz dužnosti koje mijenjaju registre (Role.MijenjaRegistre).
	// Skladištar i dežurni operater pišu u svom dosegu, a registre gledaju.
	RegistarSektori  map[string]bool
	RegistarPodrucja map[int]bool
	RegistarDionice  map[string]bool
	// SektoriDuznosti i PodrucjaDuznosti su sektori i područja svih dužnosti
	// s pravom upisa, bez obzira na doseg: koji sektor ili područje otvoriti,
	// što pokazati. Pravo pisanja po dosegu ne daju; sektor daje samo upis
	// očitanja na letvu koju prati (RadiUSektoru).
	SektoriDuznosti  map[string]bool
	PodrucjaDuznosti map[int]bool
	// PodrucjaDionica su područja u kojima osoba ima dužnost na dionicama
	// (rukovoditelj dionice, vodočuvar dionica). Dnevnik se vodi po
	// području, a ne po dionici, pa tamo piše u dnevnike i upisuje na
	// objekte koji nisu ni uz jednu dionicu; uz objekte drugog područja
	// koji stoje na njezinim dionicama ne piše (RadiNaDionicamaU).
	PodrucjaDionica map[int]bool
}

// Dezurni javlja ima li osoba sada valjanu dužnost dežurnog operatera u
// COP-u. Dežurni smije rukom pokrenuti izračun prognoze (Odluke
// (30. 10. 2026.), 7).
func (p *UserPermissions) Dezurni() bool {
	return p.imaVazecuDuznost(func(d Duty) bool { return d.Role == RoleOperator })
}

// UpravaSektora javlja ima li osoba sada valjanu dužnost uprave sektora:
// rukovoditelj sektora i zamjenik, voditelj centra obrane i zamjenik, i
// druge uloge koje upravljaju sektorom (RazinaUprave 2)
func (p *UserPermissions) UpravaSektora() bool {
	return p.imaVazecuDuznost(func(d Duty) bool {
		return d.Role.RazinaUprave() == 2 && d.SectorID != nil && *d.SectorID != ""
	})
}

// DrzavnaUprava javlja ima li osoba sada valjanu dužnost uprave cijele
// organizacije: glavni rukovoditelj, voditelj Glavnog centra i njihovi
// zamjenici (RazinaUprave 1)
func (p *UserPermissions) DrzavnaUprava() bool {
	return p.imaVazecuDuznost(func(d Duty) bool { return d.Role.RazinaUprave() == 1 })
}

// imaVazecuDuznost: osoba sada ima aktivnu, neisteklu dužnost koja
// zadovoljava uvjet
func (p *UserPermissions) imaVazecuDuznost(uvjet func(Duty) bool) bool {
	if p == nil {
		return false
	}
	for _, d := range VazecaZaduzenja(p.User.Duties, time.Now()) {
		if uvjet(d) {
			return true
		}
	}
	return false
}

// SmijeGeneriratiPrognozu: dežurni operater, uprava sektora (s voditeljem
// centra) i globalni administrator (Odluke (30. 10. 2026.), 7 i 17)
func (p *UserPermissions) SmijeGeneriratiPrognozu() bool {
	return p != nil && (p.IsGlobalAdmin || p.Dezurni() || p.UpravaSektora())
}

// RadiNaDionicamaU javlja ima li osoba dužnost na dionicama u području
func (p *UserPermissions) RadiNaDionicamaU(areaID int) bool {
	return p != nil && areaID > 0 && p.PodrucjaDionica[areaID]
}

// RadiNaDionici javlja ima li osoba valjanu dužnost s pravom upisa na
// dionici: dužnost dosega dionice (rukovoditelj dionice, vodočuvar, strojar…)
// na njezinu području koja dionicu navodi, ili ne navodi nijednu pa pokriva
// cijelo područje. Po tome se zna tko odgovara za letvu te dionice
// (Odluke (8. 10. 2026.), pitanje 9).
func (p *UserPermissions) RadiNaDionici(areaID int, dionica string) bool {
	if p == nil || areaID <= 0 || dionica == "" {
		return false
	}
	for _, d := range VazecaZaduzenja(p.User.Duties, time.Now()) {
		if d.Role.Writes() && d.Doseg() == ScopeSection && d.naPodrucju(areaID) && d.pokrivaDionicu(dionica) {
			return true
		}
	}
	return false
}

// VodiDionicu javlja je li osoba sada rukovoditelj dionice ili zamjenik
// rukovoditelja dionice na toj dionici: dužnost na njezinu području koja
// dionicu navodi ili ne navodi nijednu. Samo oni pišu i predaju dnevno
// izvješće dionice (Odluke (30. 10. 2026.), 3).
func (p *UserPermissions) VodiDionicu(areaID int, dionica string) bool {
	if areaID <= 0 || dionica == "" {
		return false
	}
	return p.imaVazecuDuznost(func(d Duty) bool {
		return d.Role.vodiDionice() && d.naPodrucju(areaID) && d.pokrivaDionicu(dionica)
	})
}

// VodiDionice javlja je li osoba sada rukovoditelj ili zamjenik
// rukovoditelja ijedne dionice; dužnost bez upisanog područja ne vodi
// nijednu (VodiDionicu)
func (p *UserPermissions) VodiDionice() bool {
	return p.imaVazecuDuznost(func(d Duty) bool { return d.Role.vodiDionice() && d.AreaID != nil && *d.AreaID > 0 })
}

// vodiDionice: rukovoditelj dionice i zamjenik
func (r Role) vodiDionice() bool {
	return r == RoleSectionLeader || r == RoleSectionDeputy
}

// RadiUSektoru javlja ima li osoba u sektoru ijednu dužnost s pravom upisa,
// bilo kojeg dosega. Služi za prikaz i izbor, a daje i pravo upisa očitanja
// na letvu koju sektor prati (Odluke (8. 10. 2026.), pitanje 8); ostalo
// pisanje ide po dosegu dužnosti, ne po njoj.
func (p *UserPermissions) RadiUSektoru(sektor string) bool {
	return p != nil && sektor != "" && (p.AllowedSectors[sektor] || p.SektoriDuznosti[sektor])
}

// RadiUPodrucju javlja ima li osoba u području ijednu dužnost s pravom
// upisa, bilo kojeg dosega; za prikaz i izbor, ne za pravo pisanja
func (p *UserPermissions) RadiUPodrucju(areaID int) bool {
	return p != nil && areaID > 0 && (p.AllowedAreas[areaID] || p.PodrucjaDuznosti[areaID])
}

// SektoriRada su sektori u kojima osoba radi (RadiUSektoru), poredani
func (p *UserPermissions) SektoriRada() []string {
	if p == nil {
		return nil
	}
	skup := map[string]bool{}
	for s := range p.AllowedSectors {
		skup[s] = true
	}
	for s := range p.SektoriDuznosti {
		skup[s] = true
	}
	out := make([]string, 0, len(skup))
	for s := range skup {
		if s != "" {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// VodiSkladista javlja je li osoba skladištar za to branjeno područje (ili
// za cijeli sektor, kad je dužnost bez područja). Skladištar upisuje promet
// i popis, ali ne upravlja ničim drugim — pa mu doseg ne daje upravu.
func (p *UserPermissions) VodiSkladista(sektor string, areaID int) bool {
	if p == nil {
		return false
	}
	for _, d := range p.User.Duties {
		if !d.IsActive || d.Role != RoleWarehouseKeeper {
			continue
		}
		if d.ExpiresAt != nil && d.ExpiresAt.Before(time.Now()) {
			continue
		}
		if d.AreaID != nil && *d.AreaID > 0 {
			if *d.AreaID == areaID {
				return true
			}
			continue
		}
		if d.SectorID != nil && *d.SectorID == sektor {
			return true
		}
	}
	return false
}

// NewUserPermissions izračunava ukupne ovlasti korisnika iz svih njegovih funkcija
func NewUserPermissions(u User) *UserPermissions {
	p := &UserPermissions{
		User:             u,
		IsGlobalAdmin:    u.IsGlobalAdmin,
		AdminSectors:     make(map[string]bool),
		AdminAreas:       make(map[int]bool),
		AllowedSectors:   make(map[string]bool),
		AllowedAreas:     make(map[int]bool),
		AllowedSections:  make(map[string]bool),
		RegistarSektori:  make(map[string]bool),
		RegistarPodrucja: make(map[int]bool),
		RegistarDionice:  make(map[string]bool),
		SektoriDuznosti:  make(map[string]bool),
		PodrucjaDuznosti: make(map[int]bool),
		PodrucjaDionica:  make(map[int]bool),
	}

	for _, d := range u.Duties {
		if !d.IsActive {
			continue
		}
		if d.ExpiresAt != nil && d.ExpiresAt.Before(time.Now()) {
			continue
		}

		p.upisiUpravu(d)

		// Prava upisa prema dosegu; doseg sam po sebi ne daje upravu, a
		// gost i preglednik ne pišu ni u svom dosegu
		if !d.Role.Writes() {
			continue
		}
		podrucje := d.AreaID != nil && *d.AreaID > 0
		if radiUSektoruDuznosti(d) {
			p.SektoriDuznosti[*d.SectorID] = true
		}
		if podrucje {
			p.PodrucjaDuznosti[*d.AreaID] = true
		}
		if podrucje && len(d.Dionice()) > 0 {
			p.PodrucjaDionica[*d.AreaID] = true
		}
		upisiDoseg(d, p.AllowedSectors, p.AllowedAreas, p.AllowedSections)
		if d.Role.MijenjaRegistre() {
			upisiDoseg(d, p.RegistarSektori, p.RegistarPodrucja, p.RegistarDionice)
		}
	}

	return p
}

// upisiDoseg upiše u mape gdje dužnost vrijedi: njezine dionice, a prema
// dosegu i cijeli sektor ili područje
func upisiDoseg(d Duty, sektori map[string]bool, podrucja map[int]bool, dionice map[string]bool) {
	// dionice dužnosti su uvijek u njezinu području (normalizeScope)
	for _, code := range d.Dionice() {
		dionice[code] = true
	}
	if sektor := d.cijeliSektor(); sektor != "" {
		sektori[sektor] = true
	}
	if podrucje := d.cijeloPodrucje(); podrucje > 0 {
		podrucja[podrucje] = true
	}
}

// cijeliSektor je sektor u kojem dužnost vrijedi cijelom širinom, ili prazno.
// Dužnost područja ili dionice nosi i sektor, ali vrijedi samo u svom dosegu:
// rukovoditelj dionice B.16.1 ne piše po cijelom sektoru B.
func (d Duty) cijeliSektor() string {
	doseg := d.Doseg()
	if d.SectorID == nil || doseg != ScopeSector && doseg != ScopeAll {
		return ""
	}
	return *d.SectorID
}

// cijeloPodrucje je područje u kojem dužnost vrijedi cijelom širinom, ili 0.
// Terenska dužnost bez dionica pokriva cijelo područje.
func (d Duty) cijeloPodrucje() int {
	if d.AreaID == nil {
		return 0
	}
	switch d.Doseg() {
	case ScopeSector, ScopeAll, ScopeArea:
		return *d.AreaID
	case ScopeSection:
		if len(d.Dionice()) == 0 {
			return *d.AreaID
		}
	}
	return 0
}

// radiUSektoruDuznosti javlja daje li dužnost rad u sektoru koji nosi
// (SektoriDuznosti): svaka dužnost s upisanim sektorom, osim rukovoditelja
// obrane izvođača i zamjenika. Oni rade na svom branjenom području:
// očitanja upisuju na njegovim letvama, a rješenja i obavijesti vide za
// njega (Odluke (22. 11. 2026.), pitanja 3 i 6).
func radiUSektoruDuznosti(d Duty) bool {
	return d.SectorID != nil && *d.SectorID != "" && !d.Role.ObranaIzvodjaca()
}

// upisiUpravu upisuje upravu koju dužnost daje: organizacije, sektora
// (razina 2) i područja (razina 3). Uprava praznog sektora ili područja 0
// nije uprava ničega.
func (p *UserPermissions) upisiUpravu(d Duty) {
	switch d.Role.RazinaUprave() {
	case 1:
		p.IsGlobalAdmin = true
	case 2:
		if d.SectorID != nil && *d.SectorID != "" {
			p.AdminSectors[*d.SectorID] = true
		}
	case 3:
		if d.AreaID != nil && *d.AreaID > 0 {
			p.AdminAreas[*d.AreaID] = true
		}
	}
}

// Doseg je prostorni doseg dužnosti: upisani, a kad ga nema, onaj koji
// određuje uloga
func (d Duty) Doseg() ScopeType {
	if d.ScopeType != "" {
		return d.ScopeType
	}
	return d.Role.NaturalScope()
}

// HasWriteAccess provjerava ima li korisnik pravo unosa za zadani sektor,
// područje ili dionicu; bez ovlasti (nil) nema ga
func (p *UserPermissions) HasWriteAccess(sectorID string, areaID int, sectionCode string) bool {
	if p == nil {
		return false
	}
	if p.IsGlobalAdmin {
		return true
	}
	if sectorID != "" && p.AllowedSectors[sectorID] {
		return true
	}
	if areaID > 0 && p.AllowedAreas[areaID] {
		return true
	}
	if sectionCode != "" && p.AllowedSections[sectionCode] {
		return true
	}
	return false
}

// UpisujeIgdje javlja smije li osoba igdje išta upisati: globalni
// administrator, uprava sektora ili područja i svaka dužnost s pravom upisa.
// Gost i preglednik ne upisuju nigdje; bez ovlasti (nil) nema upisa.
func (p *UserPermissions) UpisujeIgdje() bool {
	if p == nil {
		return false
	}
	return p.Upravlja() || len(p.AllowedSectors)+len(p.AllowedAreas)+len(p.AllowedSections) > 0
}

// Upravlja javlja upravlja li osoba igdje ljudima: globalni administrator,
// uprava sektora ili uprava područja. Samo oni dodjeljuju i mijenjaju
// dužnosti i račune djelatnika.
func (p *UserPermissions) Upravlja() bool {
	return p != nil && (p.IsGlobalAdmin || len(p.AdminSectors)+len(p.AdminAreas) > 0)
}

// CanAdminister provjerava može li korisnik administrirati zadanu prostornu
// jedinicu; bez ovlasti (nil) ne može
func (p *UserPermissions) CanAdminister(sectorID string, areaID int) bool {
	if p == nil {
		return false
	}
	if p.IsGlobalAdmin {
		return true
	}
	if sectorID != "" && p.AdminSectors[sectorID] {
		return true
	}
	if areaID > 0 && p.AdminAreas[areaID] {
		return true
	}
	return false
}

// MijenjaRegistar javlja smije li osoba mijenjati registre zadanog sektora
// ili područja: njegova uprava i rukovoditelji (Role.MijenjaRegistre); bez
// ovlasti (nil) ne smije
func (p *UserPermissions) MijenjaRegistar(sektor string, podrucje int) bool {
	return p.CanAdminister(sektor, podrucje) || p != nil && (p.RegistarSektori[sektor] || p.RegistarPodrucja[podrucje])
}

// MijenjaRegistarDionice javlja je li osoba rukovoditelj ili uprava s
// dužnošću baš na toj dionici, pa mijenja njezine podatke, letve i objekte
func (p *UserPermissions) MijenjaRegistarDionice(dionica string) bool {
	return p != nil && p.RegistarDionice[dionica]
}

// MijenjaRegistarIgdje javlja smije li osoba u ijednom sektoru ili području
// dodati nov zapis u registar; dužnost na dionicama za to nije dovoljna
func (p *UserPermissions) MijenjaRegistarIgdje() bool {
	return p != nil && (p.Upravlja() || len(p.RegistarSektori)+len(p.RegistarPodrucja) > 0)
}
