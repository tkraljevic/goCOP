package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/hydro"
	"gocop/internal/models"
)

// Što nedostaje u podacima (alat check_completeness, plan 9. 12. 2026.):
// popis posla za unos po sektoru, branjenom području ili dionici. Alat
// gleda samo postoji li podatak, ne i je li točan, i ne uspoređuje s
// Privitkom 1, jer program nema njegovu zasebnu kopiju.

// Granice alata check_completeness: primjera po vrsti i veličina odgovora
const (
	primjeraPotpunosti      = 10
	najviseBajtovaPotpunost = 8 << 10
)

// Vrste nedostataka (NedostatakJa.Kind), redom kojim se vraćaju
const (
	nemaKoteNule       = "station_no_zero"
	nemaPragova        = "section_station_no_thresholds"
	nemaStacionaze     = "station_no_stationing"
	nijeNaProfilu      = "station_not_on_profile"
	nemaVodeLetve      = "station_no_watercourse"
	nemaGeometrije     = "structure_no_geometry"
	nemaVodeObjekta    = "structure_no_watercourse"
	nemaToka           = "watercourse_no_geometry"
	nemaNasipa         = "section_no_embankment"
	poddionicaBezLetve = "part_no_station"
	neporavnanPrijepis = "part_unaligned"
)

// natpisiNedostataka su vrste riječima programa
var natpisiNedostataka = map[string]string{
	nemaKoteNule:       "letva bez kote nule",
	nemaPragova:        "letva dionice bez praga redovne i izvanredne obrane",
	nemaStacionaze:     "letva bez stacionaže",
	nijeNaProfilu:      "letva s riječnim kilometrom koju uzdužni profil ne može nacrtati",
	nemaVodeLetve:      "letva nije vezana na registar voda",
	nemaGeometrije:     "objekt nije ucrtan na karti",
	nemaVodeObjekta:    "objekt bez vode",
	nemaToka:           "voda bez toka na karti",
	nemaNasipa:         "dionica nema upisan nasip",
	poddionicaBezLetve: "poddionica bez mjerodavne letve",
	neporavnanPrijepis: "poddionica kojoj se stupci Privitka nisu poravnali pri prijepisu",
}

// redNedostataka je redoslijed vrsta u odgovoru
var redNedostataka = []string{nemaKoteNule, nemaPragova, nemaStacionaze, nijeNaProfilu, nemaVodeLetve, nemaGeometrije,
	nemaVodeObjekta, nemaToka, nemaNasipa, poddionicaBezLetve, neporavnanPrijepis}

// PotpunostJa je odgovor alata check_completeness
type PotpunostJa struct {
	Scope   string         `json:"scope"`
	Checked ProvjerenoJa   `json:"checked"`
	Total   int            `json:"total"`
	Gaps    []NedostatakJa `json:"gaps"`
	Note    string         `json:"note,omitempty"`
}

// ProvjerenoJa je koliko je čega pregledano
type ProvjerenoJa struct {
	Sections     int `json:"sections"`
	Stations     int `json:"stations"`
	Structures   int `json:"structures"`
	Watercourses int `json:"watercourses"`
}

// NedostatakJa je jedna vrsta nedostatka: koliko ih je i prvi primjeri
type NedostatakJa struct {
	Kind      string      `json:"kind"`
	Label     string      `json:"label"`
	Count     int         `json:"count"`
	Truncated bool        `json:"truncated,omitempty"`
	Examples  []PrimjerJa `json:"examples"`
}

// PrimjerJa je jedan zapis kojemu nešto nedostaje, sa stranicom na kojoj
// se to upisuje
type PrimjerJa struct {
	Name    string `json:"name"`
	Code    string `json:"code,omitempty"`
	Detail  string `json:"detail,omitempty"`
	FixPage string `json:"fix_page"`
}

// upitPotpunosti je ulaz alata check_completeness: točno jedan opseg
type upitPotpunosti struct {
	Sector  string `json:"sector"`
	Area    int    `json:"area"`
	Section string `json:"section"`
}

func alatCheckCompleteness(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "check_completeness",
		Opis: "Zovi kad pitaju što nedostaje u podacima sektora, branjenog područja ili dionice: letve bez kote nule, " +
			"pragova ili stacionaže, neucrtani objekti i vode, dionice bez nasipa ili letve. Vraća popis posla za unos.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"section":{"type":"string","description":"šifra dionice, npr. B.16.2"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.checkCompleteness,
	}
}

// skupNedostataka skuplja nedostatke po vrsti
type skupNedostataka map[string][]PrimjerJa

func (s skupNedostataka) dodaj(vrsta string, p PrimjerJa) { s[vrsta] = append(s[vrsta], p) }

// checkCompleteness: nedostaci u podacima jednog opsega
func (iz IzvoriRegistara) checkCompleteness(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPotpunosti
	if err := procitajUlaz("check_completeness", ulaz, &u); err != nil {
		return nil, err
	}
	if err := u.provjeri(); err != nil {
		return nil, err
	}
	dionice, opseg, err := iz.dioniceOpsega(u)
	if err != nil {
		return nil, err
	}
	letve, err := iz.letveOpsega(ctx, u, dionice)
	if err != nil {
		return nil, err
	}
	objekti, err := iz.objektiOpsega(ctx, u, dionice)
	if err != nil {
		return nil, err
	}
	vode, err := iz.vodeOpsega(ctx, dionice, letve, objekti)
	if err != nil {
		return nil, err
	}
	skup := skupNedostataka{}
	nedostaciDionica(skup, dionice, letve)
	nedostaciLetava(skup, letve)
	nedostaciObjekata(skup, objekti)
	nedostaciVoda(skup, vode)
	out := PotpunostJa{Scope: opseg, Checked: ProvjerenoJa{Sections: len(dionice), Stations: len(letve),
		Structures: len(objekti), Watercourses: len(vode)}}
	slozi(&out, skup, iz.Sat())
	return out, nil
}

// provjeri traži točno jedan opseg
func (u upitPotpunosti) provjeri() error {
	n := 0
	for _, zadan := range []bool{strings.TrimSpace(u.Sector) != "", u.Area != 0, strings.TrimSpace(u.Section) != ""} {
		if zadan {
			n++
		}
	}
	if n != 1 {
		return upita("Zadaj točno jedan opseg: sector (npr. B), area (broj branjenog područja) ili section (šifra dionice). " +
			"Pozovi ponovno s jednim od njih.")
	}
	return nil
}

// dioniceOpsega su dionice opsega i opseg riječima
func (iz IzvoriRegistara) dioniceOpsega(u upitPotpunosti) ([]models.Section, string, error) {
	if s := strings.TrimSpace(u.Section); s != "" {
		sec, err := iz.nadjiDionicu(s)
		if err != nil {
			return nil, "", err
		}
		return []models.Section{*sec}, "dionica " + sec.Code, nil
	}
	sektor := strings.ToUpper(strings.TrimSpace(u.Sector))
	dionice, err := iz.Dionice.ListSections(sektor, u.Area, "")
	if u.Area != 0 {
		return dionice, fmt.Sprintf("branjeno područje %d", u.Area), err
	}
	return dionice, "sektor " + sektor, err
}

// letveOpsega su letve dionica opsega i letve koje sektor ili područje
// prati, po ID-u
func (iz IzvoriRegistara) letveOpsega(ctx context.Context, u upitPotpunosti, dionice []models.Section) (map[string]models.Station, error) {
	postaje, err := iz.Letve.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	trazene, podrucja := map[string]bool{}, map[int]bool{}
	for _, d := range dionice {
		podrucja[d.AreaID] = true
		for _, p := range d.Parts {
			for _, id := range p.StationIDs {
				trazene[id] = true
			}
		}
	}
	out := map[string]models.Station{}
	for _, st := range postaje {
		if trazene[st.ID.String()] || pratiOpseg(st, u, podrucja) {
			out[st.ID.String()] = st
		}
	}
	return out, nil
}

// pratiOpseg: letvu prati sektor ili područje opsega (upisano praćenje);
// sektor prati i letve koje prate njegova područja. Dionica ne prati
// letve izvan svojih poddionica.
func pratiOpseg(st models.Station, u upitPotpunosti, podrucja map[int]bool) bool {
	if strings.TrimSpace(u.Section) != "" {
		return false
	}
	if sadrziTekst(st.PrateSektori, strings.TrimSpace(u.Sector)) {
		return true
	}
	for _, p := range st.PratePodrucja {
		if podrucja[p] {
			return true
		}
	}
	return false
}

// objektiOpsega su objekti sektora ili područja; za dionicu samo oni
// upisani na nju
func (iz IzvoriRegistara) objektiOpsega(ctx context.Context, u upitPotpunosti, dionice []models.Section) ([]models.Structure, error) {
	if strings.TrimSpace(u.Section) == "" {
		return iz.Objekti.List(ctx, strings.ToUpper(strings.TrimSpace(u.Sector)), u.Area, "", "")
	}
	d := dionice[0]
	objekti, err := iz.Objekti.List(ctx, d.SectorID, d.AreaID, "", "")
	return slices.DeleteFunc(objekti, func(o models.Structure) bool { return !slices.Contains(o.SectionCodes, d.Code) }), err
}

// vodeOpsega su vode iz registra na kojima su dionice, letve i objekti
// opsega
func (iz IzvoriRegistara) vodeOpsega(ctx context.Context, dionice []models.Section, letve map[string]models.Station,
	objekti []models.Structure) ([]models.Watercourse, error) {
	sifre := map[string]bool{}
	for _, d := range dionice {
		for _, p := range d.Parts {
			sifre[p.WatercourseCode] = true
		}
	}
	for _, st := range letve {
		sifre[st.WatercourseCode] = true
	}
	for _, o := range objekti {
		sifre[o.WatercourseCode] = true
	}
	sve, err := iz.Vode.ListWatercourses(ctx, "", "", false)
	return slices.DeleteFunc(sve, func(w models.Watercourse) bool { return w.Code == "" || !sifre[w.Code] }), err
}

// nedostaciDionica: dionica bez nasipa, poddionica bez letve i neporavnan
// prijepis; uz to letve dionica bez pragova. Nasip upisan samo nazivom se
// ne traži: spremanje dionice ga samo veže na registar ili upiše u njega
// (db.Linker.linkStructures).
func nedostaciDionica(skup skupNedostataka, dionice []models.Section, letve map[string]models.Station) {
	for _, d := range dionice {
		stranica := "/sections/" + d.Code + "/edit"
		if d.EmbankmentCount() == 0 {
			skup.dodaj(nemaNasipa, PrimjerJa{Name: d.Description, Code: d.Code, FixPage: stranica})
		}
		for _, p := range d.Parts {
			nedostaciPoddionice(skup, d, p, stranica)
			for _, id := range p.StationIDs {
				if st, ok := letve[id]; ok && bezPraga(st.Regular) && bezPraga(st.Emergency) {
					skup.dodaj(nemaPragova, primjerLetve(st, "mjerodavna za dionicu "+d.Code))
				}
			}
		}
	}
}

// nedostaciPoddionice: poddionica bez letve i neporavnan prijepis
func nedostaciPoddionice(skup skupNedostataka, d models.Section, p models.SectionPart, stranica string) {
	ime := fmt.Sprintf("%s, poddionica %d", d.Code, p.Seq)
	if len(p.StationIDs) == 0 {
		detalj := ""
		if len(p.Gauges) > 0 {
			detalj = "vodomjer je upisan samo tekstom iz dokumentacije"
		}
		skup.dodaj(poddionicaBezLetve, PrimjerJa{Name: ime, Code: d.Code, Detail: detalj, FixPage: stranica})
	}
	if p.Unaligned {
		skup.dodaj(neporavnanPrijepis, PrimjerJa{Name: ime, Code: d.Code, FixPage: stranica})
	}
}

// bezPraga: prag nije upisan ni brojem ni tekstom
func bezPraga(t models.Threshold) bool { return t.Cm == nil && strings.TrimSpace(t.Raw) == "" }

// nedostaciLetava: što letvi nedostaje, redom imena
func nedostaciLetava(skup skupNedostataka, letve map[string]models.Station) {
	popis := make([]models.Station, 0, len(letve))
	for _, st := range letve {
		popis = append(popis, st)
	}
	slices.SortFunc(popis, func(a, b models.Station) int { return strings.Compare(a.Name, b.Name) })
	for _, st := range popis {
		for _, vrsta := range nedostaciLetve(st) {
			skup.dodaj(vrsta, primjerLetve(st, detaljiLetve[vrsta]))
		}
	}
}

// detaljiLetve su objašnjenja uz primjer letve
var detaljiLetve = map[string]string{
	nijeNaProfilu: "kota nule nije upisana u Trstu ni u baltičkom sustavu mBf",
}

// nedostaciLetve su vrste nedostataka jedne letve. Razina akumulacije i
// letva koja vodi kotu nad morem (KotaNM) kotu nule namjerno nemaju. Stacionaža bez riječnog kilometra (npr. „nkm” kanala)
// namjerno ne ide na uzdužni profil, pa se ne javlja. Za profil vrijedi isto
// pravilo kao na stranici prognoze (models.Station.KotaNuleTrst i
// hydro.RijecniKm); letva bez ijedne kote javlja se samo kao letva bez kote.
func nedostaciLetve(st models.Station) []string {
	var out []string
	imaKotu := st.ZeroDatum != nil || st.ZeroDatumNew != nil || st.ZeroDatumBaltic != nil
	if !imaKotu && trebaKotuNule(st) {
		out = append(out, nemaKoteNule)
	}
	if strings.TrimSpace(st.Stationing) == "" {
		out = append(out, nemaStacionaze)
	}
	if _, rkm := hydro.RijecniKm(st.Stationing); rkm && imaKotu {
		if _, ok := st.KotaNuleTrst(); !ok {
			out = append(out, nijeNaProfilu)
		}
	}
	if st.WatercourseCode == "" {
		out = append(out, nemaVodeLetve)
	}
	return out
}

// trebaKotuNule: razina akumulacije i letva koja vodi kotu nad morem kotu
// nule nemaju
func trebaKotuNule(st models.Station) bool { return !st.JeAkumulacija() && !st.KotaNM }

func primjerLetve(st models.Station, detalj string) PrimjerJa {
	return PrimjerJa{Name: st.Name, Code: st.Code, Detail: detalj, FixPage: "/stations/" + st.ID.String() + "/edit"}
}

// nedostaciObjekata: objekt bez crte i točke i objekt bez vode
func nedostaciObjekata(skup skupNedostataka, objekti []models.Structure) {
	for _, o := range objekti {
		p := PrimjerJa{Name: o.Name, Code: o.Code, Detail: o.KindLabel(), FixPage: "/structures/" + o.ID.String() + "/edit"}
		if !o.HasGeometry() && (o.Latitude == nil || o.Longitude == nil) {
			skup.dodaj(nemaGeometrije, p)
		}
		if o.WatercourseCode == "" {
			skup.dodaj(nemaVodeObjekta, p)
		}
	}
}

// nedostaciVoda: voda bez toka na karti
func nedostaciVoda(skup skupNedostataka, vode []models.Watercourse) {
	for _, w := range vode {
		if !w.HasGeometry() {
			skup.dodaj(nemaToka, PrimjerJa{Name: w.Name, Code: w.Code, FixPage: "/watercourses/" + w.Code + "/edit"})
		}
	}
}

// slozi stavlja vrste redom, s najviše primjeraPotpunosti primjera po
// vrsti, i manje kad odgovor ne bi stao u najviseBajtovaPotpunost
func slozi(out *PotpunostJa, skup skupNedostataka, sad time.Time) {
	po := staneNajvise(primjeraPotpunosti, najviseBajtovaPotpunost, func(n int) int {
		o := *out
		popuni(&o, skup, n)
		b, _ := json.Marshal(o) // PotpunostJa se uvijek da zapisati
		return len(uzDane(b, sad))
	})
	popuni(out, skup, po)
}

// popuni slaže vrste s najviše n primjera i napomenu
func popuni(out *PotpunostJa, skup skupNedostataka, n int) {
	out.Gaps, out.Total = []NedostatakJa{}, 0
	for _, vrsta := range redNedostataka {
		svi := skup[vrsta]
		primjeri := svi[:min(n, len(svi))]
		if primjeri == nil {
			primjeri = []PrimjerJa{}
		}
		out.Gaps = append(out.Gaps, NedostatakJa{Kind: vrsta, Label: natpisiNedostataka[vrsta], Count: len(svi),
			Truncated: len(primjeri) < len(svi), Examples: primjeri})
		out.Total += len(svi)
	}
	out.Note = napomenaPotpunosti(*out)
}

// napomenaPotpunosti: što alat ne gleda, i kad ništa ne nedostaje
func napomenaPotpunosti(out PotpunostJa) string {
	n := "Alat gleda samo je li podatak upisan, ne i je li točan, i ne uspoređuje s Privitkom 1."
	if out.Checked.Sections == 0 {
		return "U ovom opsegu nema dionica. Provjeri oznaku sektora ili broj područja alatom list_areas. " + n
	}
	if out.Total == 0 {
		return "Ništa od provjerenog ne nedostaje. " + n
	}
	return n
}
