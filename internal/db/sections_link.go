package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"gocop/internal/hydro"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Dionica je jedan dokument: šifra, područje i poddionice sa svime što se na
// njima štiti. Tablice section_stations, section_structures i
// section_territories su IZVEDENI kazala iz tog dokumenta — obnavljaju se pri
// svakom upisu dionice, ovdje i pri primjeni verzije s drugog čvora, i nitko
// ih ne uređuje zasebno. Isto vrijedi za stupce description, watercourse_code,
// bank, rkm_from i rkm_to u tablici sections: prva poddionica, radi popisa.

// Execer je ono što upis treba od transakcije ili baze
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// WriteSection upisuje dionicu (novu ili izmijenjenu) s izvedenim stupcima i
// obnavlja kazala. Verziju u knjizi ne piše — to je posao pozivatelja.
func WriteSection(ctx context.Context, tx Execer, sec *models.Section) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if sec.CreatedAt == "" {
		sec.CreatedAt = now
	}
	if sec.UpdatedAt == "" { // primljena verzija nosi svoje vrijeme; vlastiti upis ga briše
		sec.UpdatedAt = now
	}
	for i := range sec.Parts {
		p := &sec.Parts[i]
		p.Seq = i + 1
		// Brojčana stacionaža objekta izvodi se iz zapisa kad je nema. Zapis
		// "rkm 1428+010" je ono što piše u Privitku, broj je ono po čemu
		// program raspoređuje objekte po nasipima; jedan klijent koji broj ne
		// pošalje inače ga zauvijek izbriše.
		for j := range p.Objects {
			o := &p.Objects[j]
			if o.Stationing == nil && o.StationingText != "" {
				if km, ok := hydro.ParseStationingKm(o.StationingText); ok {
					o.Stationing = &km
				}
			}
		}
		// naziv vode služi složenom opisu; u zapis ne ide, čita se iz registra
		if p.WatercourseCode != "" && p.WatercourseName == "" {
			_ = tx.QueryRowContext(ctx, `SELECT official_name FROM watercourses WHERE code = ?`, p.WatercourseCode).Scan(&p.WatercourseName)
		}
	}
	if !sec.DescriptionCustom {
		if d := sec.ComposeDescription(); d != "" {
			sec.Description = d
		}
	}
	first := sec.FirstPart()
	stored := make([]models.SectionPart, len(sec.Parts))
	copy(stored, sec.Parts)
	for i := range stored {
		stored[i].WatercourseName = ""
	}
	partsJSON, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if sec.Parts == nil {
		partsJSON = []byte("[]")
	}
	protected := strings.TrimSpace(strings.Join(protectedTexts(sec), "; "))
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sections (code, area_id, sector_id, description, description_custom, length_km, embankment_km,
			watercourse_code, bank, rkm_from, rkm_to, protected_area, notes, parts, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(code) DO UPDATE SET
			area_id = excluded.area_id, sector_id = excluded.sector_id, description = excluded.description,
			description_custom = excluded.description_custom, length_km = excluded.length_km, embankment_km = excluded.embankment_km,
			watercourse_code = excluded.watercourse_code, bank = excluded.bank, rkm_from = excluded.rkm_from, rkm_to = excluded.rkm_to,
			protected_area = excluded.protected_area, notes = excluded.notes, parts = excluded.parts, updated_at = excluded.updated_at`,
		sec.Code, sec.AreaID, sec.SectorID, sec.Description, boolInt(sec.DescriptionCustom), sec.LengthKm, sec.EmbankmentKm,
		first.WatercourseCode, first.Bank, first.KmFrom, first.KmTo, protected, sec.Notes, string(partsJSON), sec.CreatedAt, sec.UpdatedAt,
	); err != nil {
		return fmt.Errorf("upis dionice %s: %w", sec.Code, err)
	}
	return RebuildSectionIndexes(ctx, tx, sec)
}

func protectedTexts(sec *models.Section) []string {
	var out []string
	for _, p := range sec.Parts {
		if t := strings.TrimSpace(p.ProtectedText); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// RebuildSectionIndexes obnavlja kazala jedne dionice iz njezinih poddionica
func RebuildSectionIndexes(ctx context.Context, tx Execer, sec *models.Section) error {
	now := time.Now().UTC()
	for _, stmt := range []string{
		`DELETE FROM section_stations WHERE section_code = ?`,
		`DELETE FROM section_structures WHERE section_code = ?`,
		`DELETE FROM section_territories WHERE section_code = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, sec.Code); err != nil {
			return err
		}
	}
	if err := vezaLetve.upisi(ctx, tx, sec.Code, sec.AllStationIDs(), now); err != nil {
		return err
	}
	if err := vezaObjekta.upisi(ctx, tx, sec.Code, sec.AllStructureIDs(), now); err != nil {
		return err
	}
	return upisiTeritorije(ctx, tx, sec, now)
}

// vezaNaRegistar je kazalo dionice koje stranim ključem pokazuje na zapis
// registra: letvu ili objekt.
type vezaNaRegistar struct {
	prostor  string // prostor stabilnog identiteta veze
	registar string // tablica registra; entitet u knjizi verzija zove se isto
	upis     string
}

var (
	vezaLetve   = novaVeza("section_station", "section_stations", "station_id", "stations")
	vezaObjekta = novaVeza("section_structure", "section_structures", "structure_id", "structures")
)

// novaVeza slaže upis veze dionice na zapis registra
func novaVeza(prostor, kazalo, stupac, registar string) vezaNaRegistar {
	return vezaNaRegistar{prostor: prostor, registar: registar, upis: `INSERT OR IGNORE INTO ` + kazalo +
		` (id, section_code, ` + stupac + `, created_at) VALUES (?, ?, ?, ?)`}
}

// upisi upisuje veze dionice na zapise registra s danim identitetima. Veza
// na obrisan zapis preskače se (obrisanURegistru).
func (v vezaNaRegistar) upisi(ctx context.Context, tx Execer, dionica string, ids []string, now time.Time) error {
	for _, id := range ids {
		linkID := StableID(v.prostor, dionica+"|"+id).String()
		_, err := tx.ExecContext(ctx, v.upis, linkID, dionica, id, now)
		if err != nil && !obrisanURegistru(ctx, tx, zivURegistru(v.registar), id, id) {
			return err
		}
	}
	return nil
}

// zivURegistru je uvjet da zapis registra nije obrisan: ima ga na površini,
// ili zadnja verzija u knjizi nije spomenik. Identitet zapisa ide kao
// parametar dvaput, a entitet u knjizi verzija zove se kao tablica registra.
func zivURegistru(registar string) string {
	return `(EXISTS (SELECT 1 FROM ` + registar + ` WHERE id = ?)
		OR COALESCE((SELECT archived FROM record_versions WHERE entity = '` + registar + `' AND entity_id = ?
			AND ` + ledger.UvjetVremena("created_at") + ` ORDER BY version_id DESC LIMIT 1), 0) = 0)`
}

// obrisanURegistru javlja je li veza pala jer je zapis registra obrisan
// (uvjet zivURegistru ne vrijedi) dok ga je dionica još navodila. Brisanje
// letve, objekta, naselja ili općine miče vezu iz kazala, ali ne i iz
// dionice, pa bi inače strani ključ srušio dionicu na svakom čvoru koji je
// primi nakon brisanja i pri svakom pokretanju. Zapis koji još nije stigao
// nije obrisan: upis pada na stranom ključu, a dionica ga čeka među
// nedovršenima. Kad se uvjet ne da pročitati, veza nije preskočena.
func obrisanURegistru(ctx context.Context, tx Execer, uvjet string, args ...any) bool {
	var ziv bool
	err := tx.QueryRowContext(ctx, `SELECT `+uvjet, args...).Scan(&ziv)
	return err == nil && !ziv
}

// zivTeritorij je uvjet da nijedna jedinica teritorija (županija, općina,
// naselje) nije obrisana
var zivTeritorij = zivURegistru("counties") + ` AND ` + zivURegistru("municipalities") + ` AND ` + zivURegistru("settlements")

// upisiTeritorije upisuje veze dionice na teritorij njezinih poddionica;
// veza na obrisanu jedinicu preskače se
func upisiTeritorije(ctx context.Context, tx Execer, sec *models.Section, now time.Time) error {
	for _, ter := range sec.AllTerritories() {
		linkID := StableID("section_territory", sec.Code+"|"+ter.Key()).String()
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO section_territories
			(id, section_code, county_id, municipality_id, settlement_id, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			linkID, sec.Code, ter.CountyID, ter.MunicipalityID, ter.SettlementID, now)
		if err != nil && !obrisanURegistru(ctx, tx, zivTeritorij,
			ter.CountyID, ter.CountyID, ter.MunicipalityID, ter.MunicipalityID, ter.SettlementID, ter.SettlementID) {
			return err
		}
	}
	return nil
}

// Linker veže poddionice na registre. Gradi se jednom nad bazom i primjenjuje
// na više dionica: vode po nazivu, postaje po nazivu vodomjera, teritorij iz
// naslijeđenih veza dionice, nasipi i objekti po nazivu unutar područja.
type Linker struct {
	tx          Execer
	waters      map[string][]hydro.Candidate
	stations    map[string][]string // ključ naziva → id postaje
	kmPostaje   map[string]float64  // id postaje → stacionaža u km, kad je upisana
	vodaPostaje map[string]string   // id postaje → šifra vodotoka, kad je upisana
	osnova      map[string][]string // ključ naziva bez dodatka u zagradi → id postaje
	areas       map[int]models.Area
	territory   map[string][]territoryRow // dionica → naslijeđene veze
	names       map[int]string            // id općine/naselja → naziv (za razdiobu po poddionicama)
	Added       struct{ Waters, Embankments int }
	Created     []string // identiteti objekata koje je vezanje upisalo u registar
	NoveVode    []string // šifre voda koje je vezanje upisalo (iz opisa poddionica i redaka objekata)
	Origin      string   // podrijetlo objekata koje vezanje upisuje; prazno je dokumentacija dionica

	// BezNovihVoda sprječava upis nepoznatih voda iz opisa poddionica;
	// njihovi službeni nazivi ostaju u PreskoceneVode.
	BezNovihVoda   bool
	PreskoceneVode []string
}

type territoryRow struct {
	county, municipality int
	settlement           *int
	muniName, settName   string
}

// NewLinker učitava registre potrebne za vezanje
func NewLinker(ctx context.Context, tx Execer) (*Linker, error) {
	l := &Linker{tx: tx, stations: map[string][]string{}, kmPostaje: map[string]float64{}, vodaPostaje: map[string]string{}, osnova: map[string][]string{}}
	var err error
	if l.waters, err = watercourseIndexTx(ctx, tx); err != nil {
		return nil, err
	}
	if err = ucitajPostajeVeze(ctx, tx, l); err != nil {
		return nil, err
	}
	if l.areas, err = ucitajPodrucjaVeze(ctx, tx); err != nil {
		return nil, err
	}
	if l.territory, err = ucitajTeritorijeVeze(ctx, tx); err != nil {
		return nil, err
	}
	return l, nil
}

// ucitajPostajeVeze puni kazala postaja potrebna za povezivanje dionica.
func ucitajPostajeVeze(ctx context.Context, tx Execer, l *Linker) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, stationing, watercourse_code FROM stations`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, stac, voda string
		if err := rows.Scan(&id, &name, &stac, &voda); err != nil {
			return err
		}
		k := hydro.StationKey(name)
		l.stations[k] = append(l.stations[k], id)
		if km, ok := hydro.ParseStationingKm(stac); ok {
			l.kmPostaje[id] = km
		}
		if voda != "" {
			l.vodaPostaje[id] = voda
		}
		if i := strings.Index(name, "("); i > 0 {
			ko := hydro.StationKey(name[:i])
			l.osnova[ko] = append(l.osnova[ko], id)
		}
	}
	return rows.Err()
}

// ucitajPodrucjaVeze čita branjena područja po šifri.
func ucitajPodrucjaVeze(ctx context.Context, tx Execer) (map[int]models.Area, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, sector_id, name, vgi_name, subcenter FROM areas`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]models.Area{}
	for rows.Next() {
		var a models.Area
		var vgi, sub sql.NullString
		if err := rows.Scan(&a.ID, &a.SectorID, &a.Name, &vgi, &sub); err != nil {
			return nil, err
		}
		a.VgiName, a.Subcenter = vgi.String, sub.String
		out[a.ID] = a
	}
	return out, rows.Err()
}

// ucitajTeritorijeVeze čita postojeće veze dionica s općinama i naseljima.
func ucitajTeritorijeVeze(ctx context.Context, tx Execer) (map[string][]territoryRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT st.section_code, st.county_id, st.municipality_id, st.settlement_id,
		COALESCE(m.name, ''), COALESCE(s.name, '')
		FROM section_territories st LEFT JOIN municipalities m ON m.id = st.municipality_id LEFT JOIN settlements s ON s.id = st.settlement_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]territoryRow{}
	for rows.Next() {
		var code string
		var r territoryRow
		var sett sql.NullInt64
		if err := rows.Scan(&code, &r.county, &r.municipality, &sett, &r.muniName, &r.settName); err != nil {
			return nil, err
		}
		if sett.Valid {
			v := int(sett.Int64)
			r.settlement = &v
		}
		out[code] = append(out[code], r)
	}
	return out, rows.Err()
}

func watercourseIndexTx(ctx context.Context, tx Execer) (map[string][]hydro.Candidate, error) {
	rows, err := tx.QueryContext(ctx, `SELECT code, name, official_name, kind FROM watercourses`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := map[string][]hydro.Candidate{}
	for rows.Next() {
		var code, name, official, kind string
		if err := rows.Scan(&code, &name, &official, &kind); err != nil {
			return nil, err
		}
		qualifier := hydro.Qualifier(official)
		seen := map[string]bool{}
		for _, n := range []string{name, official} {
			key := hydro.WatercourseKey(n)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			dup := false
			for _, c := range index[key] {
				if c.Code == code {
					dup = true
				}
			}
			if !dup {
				index[key] = append(index[key], hydro.Candidate{Code: code, Kind: kind, Qualifier: qualifier})
			}
		}
	}
	return index, rows.Err()
}

// Link veže sve što se u dionici da vezati, bez brisanja postojećih veza:
// što je već vezano ostaje, prazno se popunjava
func (l *Linker) Link(ctx context.Context, sec *models.Section) error {
	if err := l.LinkRegistries(ctx, sec); err != nil {
		return err
	}
	for i := range sec.Parts {
		l.linkStations(&sec.Parts[i])
	}
	l.linkTerritories(sec)
	return nil
}

// LinkNewGauges veže vodomjere iz Plana na postaje za nove retke i prenosi
// postojeću vezu za retke premještene na drugu poddionicu iste vode. Kad su se
// poddionice vode promijenile, premještaj se ne da razlikovati od pomaknutog
// rednog broja, pa se vežu samo dodani retci: maknuta letva ne smije se
// vratiti. Kod nove dionice (prev == nil ili bez šifre) veže sve retke.
func (l *Linker) LinkNewGauges(sec, prev *models.Section) {
	if prev == nil || prev.Code == "" {
		for i := range sec.Parts {
			l.linkStations(&sec.Parts[i])
		}
		return
	}
	stari := vodomjeriPoPoddionici(prev.Parts)
	nestali := l.nestaleVeze(sec.Parts, prev.Parts)
	sad, prije := oznakePoddionica(sec.Parts), oznakePoddionica(prev.Parts)
	dodani := l.bezMaknutih(dodaniVodomjeri(sec.Parts, prev.Parts), prev.Parts)
	broj := map[string]int{}
	for i := range sec.Parts {
		p := &sec.Parts[i]
		kljuc, voda := kljucPoddionice(p.WatercourseCode, broj), p.WatercourseCode
		if istePoddionice(sad[voda], prije[voda]) {
			l.veziNoveIPremjestene(p, stari[kljuc], nestali)
			continue
		}
		l.linkGauges(p, bezZatecenih(noviVodomjeri(p, stari[kljuc], dodani), l.zateceniBezVeze(p, prev.Parts)))
	}
}

// zateceniBezVeze su, po nazivu, retci bez veze na letvu koje je poddionica
// p imala prije spremanja, kad joj je promijenjena voda: takav redak nije
// nov, nego je s njega letva namjerno maknuta. Poddionica se prepoznaje po
// oznaci (oznakaPoddionice), ne po rednom broju; kad istu oznaku ima više
// starih poddionica, broje se retci svih, pa se maknuta letva ne vraća.
func (l *Linker) zateceniBezVeze(p *models.SectionPart, prije []models.SectionPart) map[string]int {
	oznaka := oznakaPoddionice(*p)
	out := map[string]int{}
	for _, s := range prije {
		if s.WatercourseCode == p.WatercourseCode || oznakaPoddionice(s) != oznaka {
			continue
		}
		for _, g := range s.Gauges {
			if g.IsGauge() && l.vezaRedka(s, g) == "" {
				out[strings.TrimSpace(g.StationName)]++
			}
		}
	}
	return out
}

// bezZatecenih iz redaka za vezanje izbacuje onoliko redaka svakog naziva
// koliko ih je zatečeno bez veze (zateceniBezVeze); ostali se vežu.
func bezZatecenih(gauges []models.GaugeItem, zateceni map[string]int) []models.GaugeItem {
	var out []models.GaugeItem
	for _, g := range gauges {
		ime := strings.TrimSpace(g.StationName)
		if zateceni[ime] > 0 {
			zateceni[ime]--
			continue
		}
		out = append(out, g)
	}
	return out
}

// oznakePoddionica su po vodi, redom, oznake njezinih poddionica: obala, opis
// dijela i kilometri na metar. Po njima se vidi stoji li poddionica na istom
// mjestu na kojem je bila pri prošlom spremanju.
func oznakePoddionica(parts []models.SectionPart) map[string][]string {
	out := map[string][]string{}
	for _, p := range parts {
		out[p.WatercourseCode] = append(out[p.WatercourseCode], oznakaPoddionice(p))
	}
	return out
}

// oznakaPoddionice je obala, opis dijela i kilometri poddionice na metar.
func oznakaPoddionice(p models.SectionPart) string {
	km := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.3f", *v)
	}
	return strings.Join([]string{p.Bank, strings.TrimSpace(p.Extent), km(p.KmFrom), km(p.KmTo)}, "|")
}

// istePoddionice javlja da su poddionice jedne vode ostale iste i istim redom.
// Dvije s istom oznakom ne razlikuju se, pa ni njihov red nije pouzdan.
func istePoddionice(sad, prije []string) bool {
	vidjeno := map[string]bool{}
	for _, o := range sad {
		if vidjeno[o] {
			return false
		}
		vidjeno[o] = true
	}
	return slices.Equal(sad, prije)
}

// dodaniVodomjeri su nazivi kojih na vodi ima više redaka nego prije. Sam redni
// broj poddionice nije dovoljan: kad se jedna poddionica obriše ili umetne,
// ostale promijene broj, a njihovi su redci isti kao i prije.
func dodaniVodomjeri(sad, prije []models.SectionPart) map[vodomjerNaVodi]bool {
	brojSad, brojPrije := brojVodomjera(sad), brojVodomjera(prije)
	out := map[vodomjerNaVodi]bool{}
	for k, n := range brojSad {
		if n > brojPrije[k] {
			out[k] = true
		}
	}
	return out
}

// bezMaknutih iz dodanih naziva izbacuje one koji su na toj vodi već stajali
// bez veze na letvu koju registar ima. Kad se poddionice pomaknu, dodani se
// redak ne razlikuje od onoga s kojeg je letva maknuta, pa bi se ona vratila;
// takav redak veže osoba gumbom „Dodaj letvu”.
func (l *Linker) bezMaknutih(dodani map[vodomjerNaVodi]bool, prije []models.SectionPart) map[vodomjerNaVodi]bool {
	for _, p := range prije {
		for _, g := range p.Gauges {
			if g.IsGauge() && len(l.postajeVodomjera(g, p.WatercourseCode)) > 0 && l.vezaRedka(p, g) == "" {
				delete(dodani, vodomjerNaVodi{p.WatercourseCode, strings.TrimSpace(g.StationName)})
			}
		}
	}
	return dodani
}

// brojVodomjera je broj redaka svakog naziva vodomjera na pojedinoj vodi.
func brojVodomjera(parts []models.SectionPart) map[vodomjerNaVodi]int {
	out := map[vodomjerNaVodi]int{}
	for _, p := range parts {
		for _, g := range p.Gauges {
			out[vodomjerNaVodi{p.WatercourseCode, strings.TrimSpace(g.StationName)}]++
		}
	}
	return out
}

// noviVodomjeri su redci poddionice kojih na njoj nije bilo, a na vodi su dodani.
func noviVodomjeri(p *models.SectionPart, stari map[string]int, dodani map[vodomjerNaVodi]bool) []models.GaugeItem {
	var out []models.GaugeItem
	for _, g := range p.Gauges {
		ime := strings.TrimSpace(g.StationName)
		if stari[ime] == 0 && dodani[vodomjerNaVodi{p.WatercourseCode, ime}] {
			out = append(out, g)
		}
	}
	return out
}

// vodomjerNaVodi je naziv vodomjera iz Plana na jednoj vodi
type vodomjerNaVodi struct {
	voda, ime string
}

// kljucDijela prepoznaje poddionicu između dva spremanja: po vodi i po redu
// među poddionicama iste vode.
type kljucDijela struct {
	voda string
	red  int
}

func kljucPoddionice(voda string, broj map[string]int) kljucDijela {
	n := broj[voda]
	broj[voda] = n + 1
	return kljucDijela{voda: voda, red: n}
}

// vodomjeriPoPoddionici broji koliko se puta svaki naziv vodomjera pojavljuje
// na pojedinoj poddionici.
func vodomjeriPoPoddionici(parts []models.SectionPart) map[kljucDijela]map[string]int {
	out := make(map[kljucDijela]map[string]int, len(parts))
	broj := map[string]int{}
	for _, p := range parts {
		k := kljucPoddionice(p.WatercourseCode, broj)
		imena := make(map[string]int, len(p.Gauges))
		for _, g := range p.Gauges {
			if g.IsGauge() {
				imena[strings.TrimSpace(g.StationName)]++
			}
		}
		out[k] = imena
	}
	return out
}

// nestaleVeze za svaki vodomjer koji je nestao s neke poddionice bilježi
// identitet letve na koju je redak bio vezan na toj poddionici (ili prazno
// ako stara poddionica vezu nije imala).
func (l *Linker) nestaleVeze(sad, prije []models.SectionPart) map[vodomjerNaVodi][]string {
	novi := vodomjeriPoPoddionici(sad)
	out := map[vodomjerNaVodi][]string{}
	broj := map[string]int{}
	for _, p := range prije {
		k := kljucPoddionice(p.WatercourseCode, broj)
		ostalo := novi[k]
		vidjeno := map[string]int{}
		for _, g := range p.Gauges {
			if !g.IsGauge() {
				continue
			}
			ime := strings.TrimSpace(g.StationName)
			vidjeno[ime]++
			if vidjeno[ime] <= ostalo[ime] {
				continue
			}
			vk := vodomjerNaVodi{p.WatercourseCode, ime}
			out[vk] = append(out[vk], l.vezaRedka(p, g))
		}
	}
	return out
}

// vezaRedka vraća identitet letve na koju je redak g bio vezan na poddionici p,
// ili prazno ako takve veze u p.StationIDs nema.
func (l *Linker) vezaRedka(p models.SectionPart, g models.GaugeItem) string {
	ids := l.postajeVodomjera(g, p.WatercourseCode)
	if len(ids) > 0 && slices.Contains(p.StationIDs, ids[0]) {
		return ids[0]
	}
	return ""
}

// veziNoveIPremjestene za svaki vodomjer koji se pojavio na poddionici p
// preuzima vezu sa stare poddionice iste vode ako je premješten, a ako je nov
// na vodi, veže ga na registar.
func (l *Linker) veziNoveIPremjestene(p *models.SectionPart, stari map[string]int, nestali map[vodomjerNaVodi][]string) {
	vidjeno := map[string]int{}
	var novi []models.GaugeItem
	for _, g := range p.Gauges {
		if !g.IsGauge() {
			continue
		}
		ime := strings.TrimSpace(g.StationName)
		vidjeno[ime]++
		if vidjeno[ime] <= stari[ime] {
			continue
		}
		vk := vodomjerNaVodi{p.WatercourseCode, ime}
		if len(nestali[vk]) > 0 {
			dodajVezuLetve(p, nestali[vk][0])
			nestali[vk] = nestali[vk][1:]
			continue
		}
		novi = append(novi, g)
	}
	l.linkGauges(p, novi)
}

// dodajVezuLetve dodaje identitet letve poddionici ako nije prazan i još ne stoji na njoj.
func dodajVezuLetve(p *models.SectionPart, stID string) {
	if stID != "" && !slices.Contains(p.StationIDs, stID) {
		p.StationIDs = append(p.StationIDs, stID)
	}
}

func (l *Linker) origin() string {
	if l.Origin != "" {
		return l.Origin
	}
	return "DOKUMENTACIJA"
}

// LinkRegistries veže poddionice na vode i objekte. Vodomjere iz
// dokumentacije i naslijeđeni teritorij ne dira: ono što je operater u
// obrascu maknuo ne vraća se.
func (l *Linker) LinkRegistries(ctx context.Context, sec *models.Section) error {
	area, ok := l.areas[sec.AreaID]
	if !ok {
		return fmt.Errorf("dionica %s: područje %d ne postoji", sec.Code, sec.AreaID)
	}
	if sec.SectorID == "" {
		sec.SectorID = area.SectorID
	}
	areaText := area.Name + " " + area.VgiName + " " + area.Subcenter
	for i := range sec.Parts {
		p := &sec.Parts[i]
		if err := l.linkWater(ctx, p, areaText); err != nil {
			return err
		}
		if err := l.linkStructures(ctx, p, area); err != nil {
			return err
		}
	}
	return nil
}

// linkWater veže poddionicu na vodu iz opisa; vodu koje registar nema
// upisuje (osim kad je BezNovihVoda uključeno) i dodaje u NoveVode radi
// razmjene
func (l *Linker) linkWater(ctx context.Context, p *models.SectionPart, areaText string) error {
	if p.WatercourseCode != "" || p.Description == "" {
		return nil
	}
	name, kind := hydro.ParseWatercourseWithKind(p.Description)
	if strings.TrimSpace(name) == "" {
		return nil
	}
	code := hydro.ResolveWatercourse(l.waters, name, kind, areaText)
	if code == "" && len(l.waters[hydro.WatercourseKey(name)]) == 0 {
		var err error
		if code, err = l.dodajVoduIzOpisa(ctx, name, kind); err != nil {
			return err
		}
	}
	p.WatercourseCode = code
	return nil
}

// dodajVoduIzOpisa upisuje novu vodu iz opisa poddionice u registar i
// NoveVode; kad je BezNovihVoda uključeno, bilježi naziv u PreskoceneVode
// bez upisa u tablicu
func (l *Linker) dodajVoduIzOpisa(ctx context.Context, name, kind string) (string, error) {
	official := strings.TrimSpace(kind + " " + name)
	if l.BezNovihVoda {
		if !slices.Contains(l.PreskoceneVode, official) {
			l.PreskoceneVode = append(l.PreskoceneVode, official)
		}
		return "", nil
	}
	code := hydro.WatercourseCode(official)
	res, err := l.tx.ExecContext(ctx, `INSERT INTO watercourses (code, official_name, name, kind, category, subcategory, wiki_slug, origin)
		VALUES (?, ?, ?, ?, '', '', '', ?) ON CONFLICT(code) DO NOTHING`, code, official, name, kind, models.WatercourseOriginDocumentation)
	if err != nil {
		return "", fmt.Errorf("voda %q iz dokumentacije: %w", official, err)
	}
	l.waters[hydro.WatercourseKey(name)] = []hydro.Candidate{{Code: code, Kind: kind}}
	if k, err := res.RowsAffected(); err == nil && k > 0 {
		l.NoveVode = append(l.NoveVode, code)
		l.Added.Waters++
	}
	return code, nil
}

// linkStations veže sve vodomjere poddionice na postaje po nazivu
func (l *Linker) linkStations(p *models.SectionPart) {
	l.linkGauges(p, p.Gauges)
}

// linkGauges veže zadane vodomjere poddionice na postaje po nazivu
func (l *Linker) linkGauges(p *models.SectionPart, gauges []models.GaugeItem) {
	have := map[string]bool{}
	for _, id := range p.StationIDs {
		have[id] = true
	}
	for _, g := range gauges {
		if !g.IsGauge() {
			continue
		}
		for _, id := range l.postajeVodomjera(g, p.WatercourseCode) {
			if !have[id] {
				have[id] = true
				p.StationIDs = append(p.StationIDs, id)
			}
			break
		}
	}
}

// postajeVodomjera su letve registra na koje upućuje redak vodomjera iz Plana
func (l *Linker) postajeVodomjera(g models.GaugeItem, voda string) []string {
	name, stac := hydro.ParseStationName(g.StationName)
	name = ImeIzProtoka(name)
	key := hydro.StationKey(name)
	if key == "" {
		key = hydro.StationKey(g.StationName)
	}
	ids := l.stations[key]
	if len(ids) == 0 {
		if base, _, ok := strings.Cut(key, "-"); ok {
			ids = l.stations[strings.TrimSpace(base)]
		}
	}
	if len(ids) == 0 {
		// "Ustava Kopačevo" u planu, a u registru dvije letve s dodatkom:
		// (uzvodno) na Kanalu Kopačevo i (nizvodno) na Kopačkom ritu
		ids = l.osnova[key]
	}
	if len(ids) > 1 {
		ids = l.poStacionazi(ids, stac, voda)
	}
	return ids
}

// reProtokElektrane čita vodomjer koji plan sektora A navodi kao protok
// elektrane: „ukupni protok na HE Dubrava” je protok kroz elektranu, letva
// „HE Dubrava”, a „protok na brani HE Dubrava” preljev u staro korito, letva
// „Brana HE Dubrava”.
var reProtokElektrane = regexp.MustCompile(`(?i)^\s*(?:ukupni\s+)?protok\s+na\s+(brani\s+)?(he\s+.+?)\s*$`)

// ImeIzProtoka svodi takav zapis na naziv letve u registru; ostalo ostaje.
func ImeIzProtoka(name string) string {
	m := reProtokElektrane.FindStringSubmatch(name)
	if m == nil {
		return name
	}
	if strings.TrimSpace(m[1]) != "" {
		return "Brana " + m[2]
	}
	return m[2]
}

// poStacionazi bira među istoimenim postajama onu čija je stacionaža ona iz
// plana. Istog imena ima više letvi — Čačinci na Vojlovici (km 13,50) i na
// Krajni (km 9,240), CS Dvor na dovodnom kanalu i na ušću u Vuku — a plan ih
// razlikuje samo stacionažom. Kad se ona ne da pročitati ili ne pogodi
// nijednu, ne veže se ništa: bolje prazna veza nego tuđa letva uz dionicu.
//
// Kad ni stacionaža ne razluči — dvije strane iste ustave imaju istu —
// odlučuje voda poddionice: letva na toj vodi.
func (l *Linker) poStacionazi(ids []string, stac, voda string) []string {
	if km, ok := hydro.ParseStationingKm(stac); ok {
		var out []string
		for _, id := range ids {
			if k, ima := l.kmPostaje[id]; ima && math.Abs(k-km) < 0.01 {
				out = append(out, id)
			}
		}
		if len(out) == 1 {
			return out
		}
		if len(out) > 1 {
			ids = out
		}
	}
	if voda == "" {
		return nil
	}
	var out []string
	for _, id := range ids {
		if l.vodaPostaje[id] == voda {
			out = append(out, id)
		}
	}
	if len(out) != 1 {
		return nil
	}
	return out
}

type objektVeze struct{ id, name, kind string }

// objektiPodrucjaVeze čita postojeće objekte jednog branjenog područja za vezanje.
func objektiPodrucjaVeze(ctx context.Context, tx Execer, areaID int) ([]objektVeze, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, kind FROM structures WHERE area_id = ?`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []objektVeze
	for rows.Next() {
		var s objektVeze
		if err := rows.Scan(&s.id, &s.name, &s.kind); err != nil {
			return nil, err
		}
		all = append(all, s)
	}
	return all, rows.Err()
}

// linkStructures veže nasipe i brane na registar objekata (upisuje ih kad ih
// nema) i naše objekte po nazivu; mostovi i propusti ostaju samo redak
func (l *Linker) linkStructures(ctx context.Context, p *models.SectionPart, area models.Area) error {
	all, err := objektiPodrucjaVeze(ctx, l.tx, area.ID)
	if err != nil {
		return err
	}

	for i := range p.Embankments {
		e := &p.Embankments[i]
		if e.StructureID != "" || strings.TrimSpace(e.Name) == "" {
			continue
		}
		kind := models.StructureKindEmbankment
		if strings.Contains(strings.ToLower(e.Name), "brana") {
			kind = models.StructureKindDam
		}
		want := normalizeName(e.Name)
		for _, s := range all {
			if (s.kind == models.StructureKindEmbankment || s.kind == models.StructureKindDam) && normalizeName(s.name) == want {
				e.StructureID = s.id
				break
			}
		}
		if e.StructureID != "" {
			continue
		}
		code := fmt.Sprintf("bp%d-%s", area.ID, hydro.Slug(e.Name))
		id := StableID("structure", code).String()
		var n int
		if err := l.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM structures WHERE code = ?`, code).Scan(&n); err != nil {
			return err
		}
		if n > 0 { // ista šifra, drukčiji naziv — dodaje se razlikovni nastavak
			code = fmt.Sprintf("%s-%d", code, len(all)+1)
			id = StableID("structure", code).String()
		}
		now := time.Now().UTC()
		if _, err := l.tx.ExecContext(ctx, `INSERT INTO structures (id, code, name, kind, sector_id, area_id, watercourse_code, station_id,
			zero_datum, zero_datum_system, capacity_text, start_cm, start_text, stop_cm, stop_text, notes, origin, latitude, longitude, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, '', NULL, '', '', NULL, '', NULL, '', '', ?, NULL, NULL, ?, ?)`,
			id, code, strings.TrimSpace(e.Name), kind, area.SectorID, area.ID, p.WatercourseCode, l.origin(), now, now); err != nil {
			return fmt.Errorf("nasip %q: %w", e.Name, err)
		}
		all = append(all, objektVeze{id, e.Name, kind})
		e.StructureID = id
		l.Added.Embankments++
		l.Created = append(l.Created, id)
	}

	for i := range p.Objects {
		o := &p.Objects[i]
		if o.NewRecord != nil {
			if err := l.upisiNoviZapis(ctx, o, p, area); err != nil {
				return err
			}
			if o.NewRecord == nil && o.StructureID != "" {
				all = append(all, objektVeze{o.StructureID, o.Name, ""})
			}
		}
		if o.StructureID != "" || o.WatercourseCode != "" {
			continue
		}
		got := normalizeName(o.Name)
		for _, s := range all {
			if s.kind == models.StructureKindEmbankment || s.kind == models.StructureKindDam {
				continue
			}
			sn := normalizeName(s.name)
			if sn != "" && (strings.Contains(got, sn) || strings.Contains(got, "cs i ustava "+structureBaseName(s.name))) {
				o.StructureID = s.id
				break
			}
		}
	}
	return nil
}

// upisiNoviZapis upisuje u registar objekt ili vodu koju je redak dionice
// zatražio i veže redak na njih. Voda istog službenog naziva koja već postoji
// ne upisuje se drugi put — redak se veže na nju.
func (l *Linker) upisiNoviZapis(ctx context.Context, o *models.PartObject, p *models.SectionPart, area models.Area) error {
	n := o.NewRecord
	naziv := strings.Join(strings.Fields(n.Name), " ")
	if naziv == "" {
		return fmt.Errorf("novi zapis uz objekt %q nema naziva", o.Name)
	}
	switch n.Registry {
	case models.RegistryStructure:
		if !slices.Contains(models.StructureKinds, n.Kind) || n.Kind == models.StructureKindEmbankment || n.Kind == models.StructureKindDam {
			return fmt.Errorf("objekt %q: nepoznata vrsta %q", naziv, n.Kind)
		}
		code := fmt.Sprintf("bp%d-%s", area.ID, hydro.Slug(naziv))
		var postoji int
		if err := l.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM structures WHERE code = ?`, code).Scan(&postoji); err != nil {
			return err
		}
		if postoji > 0 {
			return fmt.Errorf("objekt %q već postoji u registru — odaberi ga s popisa", naziv)
		}
		id := StableID("structure", code).String()
		now := time.Now().UTC()
		if _, err := l.tx.ExecContext(ctx, `INSERT INTO structures (id, code, name, kind, sector_id, area_id, watercourse_code, station_id,
			zero_datum, zero_datum_system, capacity_text, start_cm, start_text, stop_cm, stop_text, notes, origin, latitude, longitude, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, '', NULL, '', '', NULL, '', NULL, '', '', ?, NULL, NULL, ?, ?)`,
			id, code, naziv, n.Kind, area.SectorID, area.ID, p.WatercourseCode, l.origin(), now, now); err != nil {
			return fmt.Errorf("objekt %q: %w", naziv, err)
		}
		o.StructureID = id
		l.Created = append(l.Created, id)
	case models.RegistryWatercourse:
		naziv = strings.Trim(naziv, " .,-–—")
		official := strings.TrimSpace(n.Kind + " " + naziv)
		code := hydro.WatercourseCode(official)
		res, err := l.tx.ExecContext(ctx, `INSERT INTO watercourses (code, official_name, name, kind, category, subcategory, wiki_slug, origin)
			VALUES (?, ?, ?, ?, '', '', '', ?) ON CONFLICT(code) DO NOTHING`, code, official, naziv, n.Kind, models.WatercourseOriginManual)
		if err != nil {
			return fmt.Errorf("voda %q: %w", official, err)
		}
		if k, _ := res.RowsAffected(); k > 0 {
			l.waters[hydro.WatercourseKey(naziv)] = append(l.waters[hydro.WatercourseKey(naziv)], hydro.Candidate{Code: code, Kind: n.Kind})
			l.NoveVode = append(l.NoveVode, code)
			l.Added.Waters++
		}
		o.WatercourseCode = code
	default:
		return fmt.Errorf("objekt %q: nepoznat registar %q", o.Name, n.Registry)
	}
	o.NewRecord = nil
	return nil
}

// linkTerritories razdjeljuje naslijeđene veze dionice po poddionicama: jedna
// poddionica dobiva sve; više njih dobiva ono što im ugroženo područje spominje
func (l *Linker) linkTerritories(sec *models.Section) {
	rows := l.territory[sec.Code]
	if len(rows) == 0 || len(sec.Parts) == 0 {
		return
	}
	have := map[int]map[string]bool{}
	for i, p := range sec.Parts {
		have[i] = map[string]bool{}
		for _, t := range p.Territories {
			have[i][t.Key()] = true
		}
	}
	add := func(i int, r territoryRow) {
		t := models.PartTerritory{CountyID: r.county, MunicipalityID: r.municipality, SettlementID: r.settlement}
		if !have[i][t.Key()] {
			have[i][t.Key()] = true
			sec.Parts[i].Territories = append(sec.Parts[i].Territories, t)
		}
	}
	for _, r := range rows {
		if len(sec.Parts) == 1 {
			add(0, r)
			continue
		}
		matched := false
		for i, p := range sec.Parts {
			text := normalizeName(p.ProtectedText)
			if text == "" {
				continue
			}
			if r.settName != "" && strings.Contains(text, normalizeName(r.settName)) ||
				r.settName == "" && r.muniName != "" && strings.Contains(text, normalizeName(r.muniName)) {
				add(i, r)
				matched = true
			}
		}
		if !matched {
			add(0, r)
		}
	}
}

// LinkAllSections veže sve dionice u bazi i obnavlja kazala; poziva se pri
// punjenju, nakon što su vode, postaje, teritorij i objekti upisani
func LinkAllSections(ctx context.Context, database *sql.DB) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	linker, err := NewLinker(ctx, tx)
	if err != nil {
		return err
	}
	secs, err := dioniceIzBaze(ctx, tx)
	if err != nil {
		return err
	}
	for i := range secs {
		before, _ := json.Marshal(secs[i].Parts)
		if err := linker.Link(ctx, &secs[i]); err != nil {
			return err
		}
		after, _ := json.Marshal(secs[i].Parts)
		if string(before) != string(after) {
			if err := WriteSection(ctx, tx, &secs[i]); err != nil {
				return err
			}
		} else if err := RebuildSectionIndexes(ctx, tx, &secs[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// obnoviKazalaDionica obnavlja kazala svih dionica iz onoga što u njima piše,
// bez novih veza. Kazalo zna zaostati: dionica primljena dok je letva bila
// obrisana nema je u kazalu ni kad se letva poslije vrati. Dionici koja se ne
// da pročitati kazala ostaju kakva jesu.
func obnoviKazalaDionica(ctx context.Context, database *sql.DB) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	secs, err := dioniceIzBaze(ctx, tx)
	if err != nil {
		return err
	}
	for i := range secs {
		if secs[i].Parts == nil {
			continue
		}
		if err := RebuildSectionIndexes(ctx, tx, &secs[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dioniceIzBaze čita sve dionice s površine. Dionica bez poddionica, ili s
// poddionicama koje se ne daju pročitati, nema Parts.
func dioniceIzBaze(ctx context.Context, tx Execer) ([]models.Section, error) {
	rows, err := tx.QueryContext(ctx, `SELECT code, area_id, sector_id, description, description_custom, length_km, embankment_km,
		COALESCE(notes, ''), COALESCE(parts, ''), created_at, updated_at FROM sections`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var secs []models.Section
	for rows.Next() {
		var s models.Section
		var custom int
		var parts string
		if err := rows.Scan(&s.Code, &s.AreaID, &s.SectorID, &s.Description, &custom, &s.LengthKm, &s.EmbankmentKm, &s.Notes, &parts, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.DescriptionCustom = custom != 0
		if json.Unmarshal([]byte(parts), &s.Parts) != nil {
			s.Parts = nil
		}
		secs = append(secs, s)
	}
	return secs, rows.Err()
}
