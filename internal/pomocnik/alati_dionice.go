package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

func alatListSections(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_sections",
		Opis: "Zovi kad trebaš šifru dionice ili popis dionica na vodi, sektoru ili području. Jednu dionicu " +
			"podrobno daje get_section.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"query":{"type":"string","description":"dio šifre, opisa, imena vode ili branjenog područja"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listSections,
	}
}

func alatGetSection(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "get_section",
		Opis: "Zovi za jednu dionicu: nasipe, objekte, ugrožena naselja, mjerodavne letve i zadužene djelatnike. " +
			"Stadij obrane daje get_defense_status, popis dionica list_sections.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"section":{"type":"string","description":"šifra dionice, oblik slovo sektora.područje.broj"}},` +
			`"required":["section"],"additionalProperties":false}`),
		Izvedi: iz.getSection,
	}
}

// upitDionica je ulaz alata list_sections
type upitDionica struct {
	Sector string `json:"sector"`
	Area   int    `json:"area"`
	Query  string `json:"query"`
}

// DionicaPopisa je jedna dionica u popisu
type DionicaPopisa struct {
	Code         string  `json:"code"`
	Description  string  `json:"description"`
	SectorID     string  `json:"sector_id"`
	AreaID       int     `json:"area_id"`
	AreaName     string  `json:"area_name,omitempty"`
	Water        string  `json:"water,omitempty"`
	Bank         string  `json:"bank,omitempty"`
	LengthKm     float64 `json:"length_km,omitempty"`
	EmbankmentKm float64 `json:"embankment_km,omitempty"`
	Stations     int     `json:"stations"`
	Objects      int     `json:"objects"`
	Embankments  int     `json:"embankments"`
	Page         string  `json:"page"`
	MatchedAs    string  `json:"matched_as,omitempty"` // nađena po osnovi ili približno
}

// OdgovorDionica je odgovor alata list_sections
type OdgovorDionica struct {
	Total    int             `json:"total"`
	Sections []DionicaPopisa `json:"sections"`
	Note     string          `json:"note,omitempty"` // napomena uz prazan popis
}

// listSections: dionice registra po filtrima stranice Dionice
func (iz IzvoriRegistara) listSections(_ context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitDionica
	if err := procitajUlaz("list_sections", ulaz, &u); err != nil {
		return nil, err
	}
	sektor, upit := strings.ToUpper(strings.TrimSpace(u.Sector)), strings.TrimSpace(u.Query)
	dionice, err := iz.Dionice.ListSections(sektor, u.Area, upit)
	stupanj := pogodakTocno
	if err == nil && len(dionice) == 0 && upit != "" {
		dionice, stupanj, err = iz.dioniceBezPogotka(sektor, u.Area, upit)
	}
	if err != nil {
		return nil, err
	}
	out := OdgovorDionica{Total: len(dionice), Sections: []DionicaPopisa{}}
	for _, s := range dionice {
		d := dionicaPopisa(s)
		d.MatchedAs = oznakaPogotka(stupanj)
		out.Sections = append(out.Sections, d)
	}
	out.Note = napomenaPraznog(out.Total, savjetRegistra)
	return out, nil
}

// dioniceBezPogotka traži dionice kad ih upit nije našao po imenu: prvo
// po imenu branjenog područja, zatim po osnovi riječi
func (iz IzvoriRegistara) dioniceBezPogotka(sektor string, podrucje int, upit string) ([]models.Section, int, error) {
	dionice, err := iz.dionicePoPodrucju(sektor, podrucje, upit)
	if err != nil || len(dionice) > 0 {
		return dionice, pogodakTocno, err
	}
	return iz.dionicePoOsnovi(sektor, podrucje, upit)
}

// dionicePoOsnovi traži dionice po osnovi riječi, kad je upit u padežu
// ili s krivim slovom
func (iz IzvoriRegistara) dionicePoOsnovi(sektor string, podrucje int, upit string) ([]models.Section, int, error) {
	sve, err := iz.Dionice.ListSections(sektor, podrucje, "")
	if err != nil {
		return nil, pogodakTocno, err
	}
	dionice, stupanj := najboljiPogoci(upit, sve, func(s models.Section) []imeStavke {
		return []imeStavke{{s.EffectiveDescription(), s.WatercourseName}, {ime: s.Code}, {ime: s.WatercourseName}}
	})
	return dionice, stupanj, nil
}

// dionicePoPodrucju su dionice čije ime branjenog područja sadrži upit
// („Karašica” nalazi dionice područja Mali sliv Karašica-Vučica). Traži se
// samo kad upit nije našao nijednu dionicu po njezinu imenu.
func (iz IzvoriRegistara) dionicePoPodrucju(sektor string, podrucje int, upit string) ([]models.Section, error) {
	sve, err := iz.Dionice.ListSections(sektor, podrucje, "")
	if err != nil {
		return nil, err
	}
	var nadjene []models.Section
	trazi := strings.ToLower(upit)
	for _, s := range sve {
		if s.AreaName != "" && strings.Contains(strings.ToLower(s.AreaName), trazi) {
			nadjene = append(nadjene, s)
		}
	}
	return nadjene, nil
}

// obaleDionice su obale svih poddionica riječima, da model obalu ne
// dopisuje sam iz opisa
func obaleDionice(s models.Section) string {
	var l, d bool
	for _, p := range s.Parts {
		b := strings.ToUpper(p.Bank)
		l, d = l || strings.Contains(b, "L"), d || strings.Contains(b, "D")
	}
	switch {
	case l && d:
		return "obje obale"
	case l:
		return "lijeva obala"
	case d:
		return "desna obala"
	}
	return ""
}

func dionicaPopisa(s models.Section) DionicaPopisa {
	return DionicaPopisa{Code: s.Code, Description: s.EffectiveDescription(), SectorID: s.SectorID, AreaID: s.AreaID,
		AreaName: s.AreaName, Water: s.WatercourseName, Bank: obaleDionice(s), LengthKm: s.Length(), EmbankmentKm: s.EmbankmentLength(),
		Stations: s.GaugeCount(), Objects: s.ObjectCount(), Embankments: s.EmbankmentCount(), Page: "/sections/" + s.Code}
}

// DionicaJa je odgovor alata get_section
type DionicaJa struct {
	DionicaPopisa
	SectorName  string         `json:"sector_name,omitempty"`
	Notes       string         `json:"notes,omitempty"`
	Parts       []PoddionicaJa `json:"parts"`
	Territory   []string       `json:"territory"`
	Responsible []ZaduzeniJa   `json:"responsible"`
}

// PoddionicaJa je poddionica: jedna voda s jednim obuhvatom
type PoddionicaJa struct {
	Seq          int               `json:"seq"`
	Water        string            `json:"water,omitempty"`
	Range        string            `json:"range,omitempty"`
	Bank         string            `json:"bank,omitempty"`
	Extent       string            `json:"extent,omitempty"`
	LengthKm     float64           `json:"length_km,omitempty"`
	Protected    string            `json:"protected_area,omitempty"`
	Territory    []string          `json:"territory"`
	Stations     []LetvaDioniceJa  `json:"stations"`
	StationsNote string            `json:"stations_note,omitempty"`
	Criteria     []KriterijJa      `json:"documentation_gauges"`
	Objects      []ObjektDioniceJa `json:"objects"`
	Embankments  []NasipJa         `json:"embankments"`
}

// LetvaDioniceJa je mjerodavna letva poddionice s pragovima obrane
type LetvaDioniceJa struct {
	ID         string   `json:"id"`
	Code       string   `json:"code,omitempty"`
	Name       string   `json:"name"`
	Water      string   `json:"water,omitempty"`
	Thresholds []PragJa `json:"thresholds"`
}

// KriterijJa je vodomjer ili kriterij iz dokumentacije dionice, kako je
// zapisan (pragovi kao tekst)
type KriterijJa struct {
	Name      string `json:"name"`
	Prep      string `json:"prep,omitempty"`
	Regular   string `json:"regular,omitempty"`
	Emergency string `json:"emergency,omitempty"`
	State     string `json:"state,omitempty"`
	Record    string `json:"record,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

// ObjektDioniceJa je objekt na poddionici; StructureID samo kad je u
// registru (mostovi i tuđi propusti nisu)
type ObjektDioniceJa struct {
	StructureID  string `json:"structure_id,omitempty"`
	Name         string `json:"name"`
	Kind         string `json:"kind,omitempty"`
	Stationing   string `json:"stationing,omitempty"`
	Bank         string `json:"bank,omitempty"`
	OnEmbankment string `json:"on_embankment,omitempty"`
}

// NasipJa je nasip ili brana na poddionici; Territory su naselja koja
// Privitak navodi uz taj nasip
type NasipJa struct {
	StructureID string   `json:"structure_id,omitempty"`
	Name        string   `json:"name"`
	LengthKm    *float64 `json:"length_km,omitempty"`
	Protected   string   `json:"protected_area,omitempty"`
	Territory   []string `json:"territory,omitempty"`
}

// ZaduzeniJa je djelatnik zadužen na dionici ili njezinu području, bez
// kontakata
type ZaduzeniJa struct {
	FullName string `json:"full_name"`
	Title    string `json:"title,omitempty"`
	Duty     string `json:"duty,omitempty"`
	Role     string `json:"role"`
	Level    string `json:"level,omitempty"`
	Org      string `json:"organization,omitempty"`
}

// ErrNemaDionice: dionica nije u registru
var ErrNemaDionice error = &GreskaUpita{Poruka: "Te dionice nema. Nađi je alatom list_sections (query: dio naziva ili šifre), pa pozovi ponovno s njezinom šifrom."}

// getSection: dionica sa svime što se na nju veže, kao njezina stranica
func (iz IzvoriRegistara) getSection(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Section string `json:"section"`
	}
	if err := procitajUlaz("get_section", ulaz, &u); err != nil {
		return nil, err
	}
	sec, err := iz.nadjiDionicu(u.Section)
	if err != nil {
		return nil, err
	}
	naselja := iz.teritorijDionice(ctx, sec.Code)
	out := DionicaJa{DionicaPopisa: dionicaPopisa(*sec), SectorName: sec.SectorName, Notes: sec.Notes,
		Parts: []PoddionicaJa{}, Territory: []string{}, Responsible: zaduzeni(sec.Personnel)}
	for _, p := range sec.Parts {
		out.Parts = append(out.Parts, iz.poddionica(ctx, p, naselja))
	}
	for _, t := range sec.AllTerritories() {
		if n, ok := naselja[t.Key()]; ok {
			out.Territory = append(out.Territory, n)
		}
	}
	return out, nil
}

// nadjiDionicu čita dionicu po šifri, bez obzira na velika slova
func (iz IzvoriRegistara) nadjiDionicu(sifra string) (*models.Section, error) {
	sifra = strings.ToUpper(strings.TrimSpace(sifra))
	if sifra == "" {
		return nil, upita("Nedostaje obavezni parametar section (šifra dionice). Pozovi ponovno s njim.")
	}
	sec, err := iz.Dionice.GetSectionWithDetails(sifra)
	if errors.Is(err, service.ErrSectionNotFound) || (err == nil && sec == nil) {
		return nil, upitaZbog(ErrNemaDionice, "Dionice „%s” nema. Nađi je alatom list_sections (query: dio naziva ili "+
			"šifre), pa pozovi ponovno s njezinom šifrom.", sifra)
	}
	return sec, err
}

// teritorijDionice su nazivi ugroženih naselja i općina po ključu
// poddionice; bez registra teritorija dionica je bez naziva
func (iz IzvoriRegistara) teritorijDionice(ctx context.Context, sifra string) map[string]string {
	out := map[string]string{}
	t, err := iz.Teritorij.GetSectionTerritories(ctx, sifra)
	if err != nil {
		log.Printf("pomoćnik: teritorij dionice %s: %v", sifra, err)
		return out
	}
	for _, x := range t {
		k := models.PartTerritory{CountyID: x.CountyID, MunicipalityID: x.MunicipalityID, SettlementID: x.SettlementID}.Key()
		out[k] = models.TerritoryLabel(x.SettlementName, x.MunicipalityType, x.MunicipalityName, x.CountyName)
	}
	return out
}

// poddionica s letvama iz registra, objektima, nasipima i naseljima
func (iz IzvoriRegistara) poddionica(ctx context.Context, p models.SectionPart, naselja map[string]string) PoddionicaJa {
	letve, napomenaLetava := iz.letveDionice(ctx, p.StationIDs)
	out := PoddionicaJa{Seq: p.Seq, Water: zadaniTekst(p.WatercourseName, p.WatercourseCode), Range: p.RangeLabel(),
		Bank: p.Bank, Extent: p.Extent, LengthKm: p.Length(), Protected: p.ProtectedText, Territory: []string{},
		Stations: letve, StationsNote: napomenaLetava, Criteria: kriteriji(p.Gauges),
		Objects: objektiPoddionice(p.Objects), Embankments: nasipiPoddionice(p.Embankments)}
	out.Territory = naseljaPoNasipu(p, naselja, out.Embankments)
	return out
}

// naseljaPoNasipu razvrstava ugrožena naselja poddionice kao kartica
// dionice: uz nasip idu ona koja Privitak navodi uz njega, a na poddionici
// ostaju upisana za cijelu poddionicu i ona čijeg nasipa više nema. Nasip
// koji nosi i ugroženo područje cijele poddionice dobiva i naselja bez
// nasipa. Na svakom mjestu naselje stoji jednom; vraća naselja poddionice.
func naseljaPoNasipu(p models.SectionPart, naselja map[string]string, nasipi []NasipJa) []string {
	poNazivu := nasipiPoNazivu(p.Embankments, len(nasipi))
	poddionica, bezOznake := []string{}, []string{}
	for _, t := range p.Territories {
		n, ok := naselja[t.Key()]
		if !ok {
			continue
		}
		if i, ima := poNazivu[kljucNasipa(t.OnEmbankment)]; ima {
			nasipi[i].Territory = dodajJednom(nasipi[i].Territory, n)
			continue
		}
		poddionica = dodajJednom(poddionica, n)
		if kljucNasipa(t.OnEmbankment) == "" {
			bezOznake = dodajJednom(bezOznake, n)
		}
	}
	dodajUgrozenimNasipima(p.Embankments, nasipi, bezOznake)
	return poddionica
}

// nasipiPoNazivu: ključ naziva nasipa → prvi nasip s tim nazivom
func nasipiPoNazivu(nasipi []models.PartEmbankment, n int) map[string]int {
	out := map[string]int{}
	for i, e := range nasipi {
		k := kljucNasipa(e.Name)
		if _, ima := out[k]; k != "" && i < n && !ima {
			out[k] = i
		}
	}
	return out
}

// dodajUgrozenimNasipima: naselja bez oznake nasipa idu i uz nasipe koji
// štite cijelu poddionicu
func dodajUgrozenimNasipima(e []models.PartEmbankment, nasipi []NasipJa, naselja []string) {
	for i := range e {
		if !e[i].UgrozenoPoddionice || i >= len(nasipi) {
			continue
		}
		for _, n := range naselja {
			nasipi[i].Territory = dodajJednom(nasipi[i].Territory, n)
		}
	}
}

// kljucNasipa: naziv nasipa bez razlike u velikim slovima, crticama i
// razmacima, kako ga uspoređuje kartica dionice
func kljucNasipa(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.NewReplacer("-", " ", "–", " ").Replace(s))), " ")
}

func dodajJednom(popis []string, n string) []string {
	if slices.Contains(popis, n) {
		return popis
	}
	return append(popis, n)
}

// letveDionice su mjerodavne letve iz registra s pragovima; letva koje
// više nema se preskače, a greška čitanja ide u dnevnik i kratku napomenu.
func (iz IzvoriRegistara) letveDionice(ctx context.Context, ids []string) ([]LetvaDioniceJa, string) {
	out := []LetvaDioniceJa{}
	neprocitano := 0
	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			continue
		}
		st, err := iz.Letve.GetStation(ctx, id)
		if err != nil {
			log.Printf("pomoćnik: letva dionice %s se ne da pročitati: %v", s, err)
			neprocitano++
			continue
		}
		if st != nil {
			out = append(out, LetvaDioniceJa{ID: s, Code: st.Code, Name: st.Name, Water: st.Watercourse, Thresholds: pragoviLetve(*st)})
		}
	}
	return out, napomenaNeprocitanihLetava(neprocitano)
}

// napomenaNeprocitanihLetava kratko javlja da se jedna ili više mjerodavnih
// letava poddionice sad ne daju pročitati.
func napomenaNeprocitanihLetava(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Jedna mjerodavna letva se sad ne da pročitati."
	}
	return fmt.Sprintf("Ne daju se pročitati mjerodavne letve (%d).", n)
}

func kriteriji(g []models.GaugeItem) []KriterijJa {
	out := []KriterijJa{}
	for _, x := range g {
		out = append(out, KriterijJa{Name: x.StationName, Prep: x.PrepCm, Regular: x.RegularCm, Emergency: x.EmergCm,
			State: x.CriticalCm, Record: x.RecordCm, Notes: x.Notes})
	}
	return out
}

func objektiPoddionice(o []models.PartObject) []ObjektDioniceJa {
	out := []ObjektDioniceJa{}
	for _, x := range o {
		vrsta := ""
		if x.StructureKind != "" {
			vrsta = models.StructureKindLabel(x.StructureKind)
		}
		out = append(out, ObjektDioniceJa{StructureID: x.StructureID, Name: zadaniTekst(x.StructureName, x.Name), Kind: vrsta,
			Stationing: x.StationingText, Bank: x.Bank, OnEmbankment: x.OnEmbankment})
	}
	return out
}

func nasipiPoddionice(e []models.PartEmbankment) []NasipJa {
	out := []NasipJa{}
	for _, x := range e {
		out = append(out, NasipJa{StructureID: x.StructureID, Name: x.Name, LengthKm: x.LengthKm, Protected: x.ProtectedText})
	}
	return out
}

// zaduzeni su djelatnici dionice redom razina, bez telefona i e-pošte
func zaduzeni(osoblje []models.SectionOfficer) []ZaduzeniJa {
	out := []ZaduzeniJa{}
	for _, o := range osoblje {
		out = append(out, ZaduzeniJa{FullName: o.FullName, Title: o.Title, Duty: o.DutyTitle, Role: o.RoleLabel,
			Level: o.RoleGroup, Org: o.OrgName})
	}
	return out
}
