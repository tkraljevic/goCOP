// Package csvlevels uvozi dnevne vodostaje iz tablice kakvu Centar obrane od
// poplava vodi u Excelu: stupci su postaje, redci datumi, a u ćeliji je
// jutarnje očitanje. Takva tablica nastaje godinama i vrijedi više od bilo
// koje baze, jer u njoj već stoji izbor postaja koje centar zaista prati.
//
// Uvoz ništa ne pretpostavlja o urednosti datoteke: razdjelnik, kodiranje i
// oblik datuma prepoznaje sam, prazne ćelije preskače, a stupce koje ne zna
// vezati na registar prijavljuje umjesto da pogađa.
//
// Identitet očitanja izvodi se iz letve i trenutka, ne iz datoteke. Isti
// jutarnji vodostaj iz drugog izvora dobiva isti identitet, pa se ne
// udvostručuje; ako se vrijednosti razlikuju, uvoz to prijavi i ostavi
// zatečeni zapis na miru.
package csvlevels

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Options su postavke jednog uvoza
type Options struct {
	Path     string            // datoteka
	Hour     *int              // sat očitanja; nezadan je 7, a 0 je ponoć
	Minute   int               // minuta očitanja
	Origin   string            // odakle tablica potječe, za trag u zapisu
	Quality  string            // models.Quality*; prazno je izmjereno
	Derived  string            // odakle je preračunato, kad nije mjereno na toj letvi
	Method   string            // kako je preračunato
	Source   string            // način: UVOZ kad se ne zna je li ručno ili automatski
	DryRun   bool              // samo pokaži što bi se dogodilo
	Skip     []string          // stupci koje namjerno preskačemo (npr. protoci)
	Aliases  map[string]string // stupac → šifra letve, kad naziv nije dovoljan
	Log      func(string, ...any)
	Deps     Deps
	MaxShown int // koliko primjera razlika ispisati
}

// Deps su spremišta koja uvoz treba
type Deps struct {
	Readings   *repository.ReadingRepository
	Stations   *repository.StationRepository
	Structures *repository.StructureRepository
}

// Column je jedan stupac tablice preslikan na letvu iz registra
type Column struct {
	Header string
	Name   string // naziv letve u registru
	Key    string // GaugeKey
	Values int
	Kota   bool // letva vodi kotu u cm n. m. (akumulacija), pa ima raspon kote
}

// Report je sažetak uvoza
type Report struct {
	Rows       int
	Matched    []Column
	Unmatched  []string
	Ambiguous  []string
	Skipped2   []string // namjerno preskočeni stupci
	Inserted   int
	Skipped    int // isti dan na istoj letvi već postoji
	Conflicts  int // ... i vrijednost se razlikuje
	Differs    []Difference
	Duplicates []Duplicate
	BadDates   int
	BadValues  int
	// IzvanRaspona su čitljive ćelije izvan raspona ručnog upisa (npr.
	// tablica s apsolutnim kotama u cm na letvi koja vodi vodostaj, ili dan
	// u budućnosti); ne uvoze se, ali nisu nečitljive. Bilježe se za
	// stranicu letve (Odluke (8. 10. 2026.), pitanje 21).
	IzvanRaspona int
	From, To     time.Time
	DryRun       bool

	odbacene []models.OdbacenaVrijednost
}

// Difference je isto jutro na istoj letvi s drukčijom vrijednošću u drugom
// izvoru. Uspoređuje se dan, ne trenutak: tablica centra nosi fiksnih sedam
// sati, a očitanje s terena vrijeme kad je čovjek stvarno bio na letvi.
type Difference struct {
	Gauge  string
	Day    time.Time
	Have   int
	HaveAt time.Time
	From   string // podrijetlo zatečenog zapisa
	New    int
}

// Duplicate je isti dan u istom stupcu tablice s različitom vrijednošću.
// Uvozi se prva vrijednost, a druga se preskače, pa pregled takav dan
// nabraja da ga osoba može ispraviti prije upisa.
type Duplicate struct {
	Gauge  string
	Day    time.Time
	First  int
	Second int
}

func (o *Options) logf(format string, args ...any) {
	if o.Log != nil {
		o.Log(format, args...)
	}
}

// Run pročita datoteku i upiše očitanja
func Run(ctx context.Context, o Options) (Report, error) {
	rep := Report{DryRun: o.DryRun}
	sat := 7
	if o.Hour != nil {
		sat = *o.Hour
	}
	if o.Source == "" {
		o.Source = models.ReadingSourceImport
	}
	if o.MaxShown == 0 {
		o.MaxShown = 10
	}

	raw, err := os.ReadFile(o.Path)
	if err != nil {
		return rep, err
	}
	text := decode(raw)
	records, sep := readCSV(text)
	o.logf("Uvoz tablice: %s, razdjelnik %q, redaka %d", o.Path, sep, len(records))
	if len(records) < 2 {
		return rep, fmt.Errorf("%s: tablica nema ni zaglavlje ni jedan redak", o.Path)
	}

	header := records[0]
	if len(header) < 2 {
		return rep, fmt.Errorf("%s: očekivan je stupac s datumom i barem jedan stupac postaje", o.Path)
	}

	gauges, err := loadGauges(ctx, o.Deps)
	if err != nil {
		return rep, err
	}

	cols := mapColumns(header, gauges, o, &rep)
	if len(cols) == 0 {
		return rep, fmt.Errorf("%s: nijedan stupac nije prepoznat kao letva iz registra", o.Path)
	}

	var batch []models.Reading
	sada := time.Now()
	for _, row := range records[1:] { // čitač CSV-a prazne retke preskače, pa redak ima barem datum
		day, ok := parseDate(strings.TrimSpace(row[0]))
		if !ok {
			if strings.TrimSpace(row[0]) != "" {
				rep.BadDates++
			}
			continue
		}
		rep.Rows++
		at := time.Date(day.Year(), day.Month(), day.Day(), sat, o.Minute, 0, 0, models.Zagreb)
		if rep.From.IsZero() || at.Before(rep.From) {
			rep.From = at
		}
		if at.After(rep.To) {
			rep.To = at
		}
		for i, col := range cols {
			if i >= len(row) {
				continue
			}
			if rd, ok := rep.celija(col, row[i], at, day, sada, &o); ok {
				batch = append(batch, rd)
			}
		}
	}
	for _, c := range cols {
		rep.Matched = append(rep.Matched, *c)
	}
	sort.Slice(rep.Matched, func(i, j int) bool { return rep.Matched[i].Header < rep.Matched[j].Header })

	// Što od toga već stoji u bazi, i gdje se izvori razilaze. Usporedba ide
	// po danu i letvi, jer isto jutro iz dva izvora nosi različit sat.
	var stationIDs, structureIDs []string
	for _, c := range cols {
		if id := strings.TrimPrefix(c.Key, "structure:"); id != c.Key {
			structureIDs = append(structureIDs, id)
		} else {
			stationIDs = append(stationIDs, strings.TrimPrefix(c.Key, "station:"))
		}
	}
	known, err := o.Deps.Readings.ListForGauges(ctx, stationIDs, structureIDs,
		rep.From.AddDate(0, 0, -1), rep.To.AddDate(0, 0, 1))
	if err != nil {
		return rep, err
	}
	byDay := jutarnjaPoDanu(known)
	rep.nadjiDupleDane(batch, cols)

	var fresh []models.Reading
	for _, rd := range batch {
		k := rd.GaugeKey() + "|" + rd.LocalTime().Format("2006-01-02")
		have, ok := byDay[k]
		if !ok {
			fresh = append(fresh, rd)
			continue
		}
		rep.Skipped++
		rep.usporedi(have, rd, cols, o.MaxShown)
	}

	if o.DryRun {
		rep.Inserted = brojNovihOcitanja(fresh)
		return rep, nil
	}
	if err := upisiOdbacene(ctx, o, rep.odbacene); err != nil {
		return rep, err
	}
	for start := 0; start < len(fresh); start += velicinaSerije {
		end := start + velicinaSerije
		if end > len(fresh) {
			end = len(fresh)
		}
		// Serija je jedna transakcija: kad padne, poništena je cijela, pa se
		// ne broji ništa od nje, što god ImportBatch vratio.
		n, err := o.Deps.Readings.ImportBatch(ctx, fresh[start:end])
		if err != nil {
			return rep, fmt.Errorf("upisano %d od %d očitanja, serija od %d. očitanja poništena: %w",
				rep.Inserted, len(fresh), start+1, err)
		}
		rep.Inserted += n
		o.logf("Uvoz tablice: upisano %d od %d", rep.Inserted, len(fresh))
	}
	return rep, nil
}

// celija čita ćeliju stupca i vraća očitanje za uvoz; ćeliju koja se ne
// uvozi broji u izvješću. „Led” je letva pod ledom: upisuje se ledena
// pojava bez vodostaja, a ne prazno očitanje.
func (r *Report) celija(col *Column, celija string, at, day, sada time.Time, o *Options) (models.Reading, bool) {
	if strings.EqualFold(strings.TrimSpace(celija), "led") {
		return col.ledenaPojava(at, day, sada, o)
	}
	cm, status, odbacena := col.procitaj(celija, at, sada)
	if status != levelOK {
		r.prebrojiPreskocenu(status, odbacena)
		return models.Reading{}, false
	}
	col.Values++
	return col.ocitanje(cm, at, day, o), true
}

// ledenaPojava je očitanje s ledom bez vrste i bez vodostaja; led u
// nemogućem trenutku se preskače kao prazna ćelija.
func (c *Column) ledenaPojava(at, day, sada time.Time, o *Options) (models.Reading, bool) {
	if models.VrijemeIzvanRaspona(at, sada) != nil {
		return models.Reading{}, false
	}
	c.Values++
	rd := c.ocitanje(0, at, day, o)
	rd.LevelCm, rd.Led = nil, models.LedNeodredjen
	return rd, true
}

// jutarnjaPoDanu je zatečeno jutarnje očitanje (ranije u danu) po letvi i
// danu, s vodostajem ili ledom.
func jutarnjaPoDanu(known []models.Reading) map[string]models.Reading {
	byDay := map[string]models.Reading{}
	for _, rd := range known {
		if rd.LevelCm == nil && !rd.ImaLed() {
			continue
		}
		k := rd.GaugeKey() + "|" + rd.LocalTime().Format("2006-01-02")
		if have, ok := byDay[k]; !ok || rd.MeasuredAt.Before(have.MeasuredAt) {
			byDay[k] = rd
		}
	}
	return byDay
}

// nadjiDupleDane pamti isti dan u istom stupcu s različitom vrijednošću.
func (r *Report) nadjiDupleDane(batch []models.Reading, cols map[int]*Column) {
	prvi := map[string]models.Reading{}
	for _, rd := range batch {
		if rd.LevelCm == nil {
			continue
		}
		k := rd.GaugeKey() + "|" + rd.LocalTime().Format("2006-01-02")
		stari, ima := prvi[k]
		if !ima {
			prvi[k] = rd
			continue
		}
		if *stari.LevelCm == *rd.LevelCm {
			continue
		}
		r.Duplicates = append(r.Duplicates, Duplicate{Gauge: gaugeName(cols, rd), Day: rd.LocalTime(),
			First: *stari.LevelCm, Second: *rd.LevelCm})
	}
}

// brojNovihOcitanja broji jedinstvena očitanja u nizu. Isti dan na istoj
// letvi ima isti identitet, pa ga upis upiše samo jednom.
func brojNovihOcitanja(xs []models.Reading) int {
	vidjeno := map[string]bool{}
	n := 0
	for _, rd := range xs {
		if vidjeno[rd.ID.String()] {
			continue
		}
		vidjeno[rd.ID.String()] = true
		n++
	}
	return n
}

// usporedi bilježi razliku zatečenog i novog vodostaja istog dana; led bez
// vodostaja nije razlika.
func (r *Report) usporedi(have, rd models.Reading, cols map[int]*Column, najvise int) {
	if have.LevelCm == nil || rd.LevelCm == nil || *have.LevelCm == *rd.LevelCm {
		return
	}
	r.Conflicts++
	if len(r.Differs) < najvise {
		r.Differs = append(r.Differs, Difference{
			Gauge: gaugeName(cols, rd), Day: rd.LocalTime(), Have: *have.LevelCm,
			HaveAt: have.LocalTime(), From: have.OriginLabel(), New: *rd.LevelCm,
		})
	}
}

// procitaj čita ćeliju stupca i provjerava je zajedničkim rasponom svih
// putova upisa (models, Odluke (8. 10. 2026.), pitanje 21): vrijeme očitanja
// te vodostaj, a za letvu akumulacije kotu u cm n. m. Za ćeliju izvan
// raspona vraća i zapis za stranicu letve, s vrijednošću kako piše u tablici.
func (c *Column) procitaj(celija string, at, sada time.Time) (int, levelStatus, *models.OdbacenaVrijednost) {
	cm, status := parseLevel(celija)
	if status == levelBlank || status == levelBad {
		return 0, status, nil
	}
	odbacena := &models.OdbacenaVrijednost{Letva: c.Key, Kad: at.UTC(), Polje: models.PoljeVodostaj,
		Opis: strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(celija), "cm")) + " cm"}
	if c.Kota {
		odbacena.Polje, odbacena.Opis = models.PoljeKota, odbacena.Opis+" n. m."
	}
	if o := models.VrijemeIzvanRaspona(at, sada); o != nil {
		odbacena.Polje, odbacena.Opis = o.Polje, o.Opis
		return 0, levelIzvanRaspona, odbacena
	}
	if status == levelIzvanRaspona || !models.VodostajURasponu(float64(cm), c.Kota) {
		return 0, levelIzvanRaspona, odbacena
	}
	return cm, levelOK, nil
}

// ocitanje slaže jutarnje očitanje stupca za zadani dan
func (c *Column) ocitanje(cm int, at, day time.Time, o *Options) models.Reading {
	rd := models.Reading{
		ID:         db.StableID("reading-dnevni", c.Key+"|"+at.UTC().Format(time.RFC3339)),
		MeasuredAt: at.UTC(),
		LevelCm:    &cm,
		Source:     o.Source,
		Origin:     o.Origin,
		Quality:    o.Quality, DerivedFrom: o.Derived, Method: o.Method,
		SourceRef: "csv:" + c.Header + ":" + day.Format("2006-01-02"),
		CreatedAt: time.Now().UTC(),
	}
	rd.UpdatedAt = rd.CreatedAt
	if strings.HasPrefix(c.Key, "structure:") {
		rd.StructureID = strings.TrimPrefix(c.Key, "structure:")
	} else {
		rd.StationID = strings.TrimPrefix(c.Key, "station:")
	}
	return rd
}

// upisiOdbacene bilježi ćelije izvan raspona za stranicu letve, s
// podrijetlom tablice
func upisiOdbacene(ctx context.Context, o Options, odbacene []models.OdbacenaVrijednost) error {
	for i := range odbacene {
		odbacene[i].Izvor = o.Origin
	}
	return o.Deps.Readings.ZabiljeziOdbacene(ctx, odbacene)
}

// velicinaSerije je broj očitanja upisanih u jednoj transakciji
var velicinaSerije = 2000

// mapColumns preslikava stupce na letve; prvi stupac je datum. Drugi stupac
// na već zauzetu letvu dao bi isto očitanje s možda drukčijom vrijednošću,
// pa se javlja kao dvoznačan i ne uvozi; vrijedi prvi stupac.
func mapColumns(header []string, gauges *gaugeIndex, o Options, rep *Report) map[int]*Column {
	cols := map[int]*Column{}
	zauzeto := map[string]string{} // letva → stupac koji ju je prvi zauzeo
	for i := 1; i < len(header); i++ {
		name := strings.TrimSpace(header[i])
		if name == "" {
			continue
		}
		if skipped(o.Skip, name) {
			rep.Skipped2 = append(rep.Skipped2, name)
			continue
		}
		found, ambiguous := gauges.match(name)
		if found == nil {
			if code := alias(o.Aliases, name); code != "" {
				found = gauges.byCode[code]
				ambiguous = false
				if found == nil {
					rep.Unmatched = append(rep.Unmatched, name+" (šifra "+code+" nije u registru)")
					continue
				}
			}
		}
		switch {
		case ambiguous:
			rep.Ambiguous = append(rep.Ambiguous, name)
		case found == nil:
			rep.Unmatched = append(rep.Unmatched, name)
		case zauzeto[found.key] != "":
			rep.Ambiguous = append(rep.Ambiguous, name+" (ista letva kao stupac "+zauzeto[found.key]+")")
		default:
			zauzeto[found.key] = name
			cols[i] = &Column{Header: name, Name: found.name, Key: found.key, Kota: found.kota}
		}
	}
	return cols
}

// skipped javlja je li stupac na popisu onih koje namjerno ne uvozimo.
// Tablica centra uz vodostaje nosi i srednje dnevne protoke u kubnim
// metrima u sekundi; oni nisu centimetri i ne smiju završiti kao vodostaj.
func skipped(list []string, header string) bool {
	k := normalize(header)
	for _, s := range list {
		if normalize(s) == k {
			return true
		}
	}
	return false
}

func gaugeName(cols map[int]*Column, rd models.Reading) string {
	key := rd.GaugeKey()
	for _, c := range cols {
		if c.Key == key {
			return c.Name
		}
	}
	return key
}

// --- letve iz registra ---

type gauge struct {
	name      string
	key       string
	stationID string // kod objekta: vodomjer koji mu pripada
	kota      bool   // letva vodi kotu u cm n. m. (akumulacija)
}

type gaugeIndex struct {
	byName map[string][]gauge
	byCode map[string]*gauge
}

// columnAliases su kratice kojima tablica Centra obrane od poplava imenuje
// stupce. Nazivi su tamo skraćeni do neprepoznatljivosti ("dMiholjac"), pa
// se vežu popisom umjesto pogađanjem.
var columnAliases = map[string]string{
	"gradgona":   "gornja-radgona",
	"msredisce":  "mursko-sredisce",
	"nvirje":     "novo-virje",
	"tpolje":     "terezino-polje",
	"dmiholjac":  "donji-miholjac",
	"lavamund g": "lavamund",
	"ter polje":  "terezino-polje",
	"n virje":    "novo-virje",
	"d miholjac": "donji-miholjac",
	"m sredisce": "mursko-sredisce",
	"g radgona":  "gornja-radgona",
}

// alias traži šifru letve za stupac: prvo u popisu koji je zadao operater,
// pa u ugrađenom popisu kratica
func alias(zadane map[string]string, header string) string {
	k := normalize(header)
	for h, code := range zadane {
		if normalize(h) == k {
			return code
		}
	}
	return columnAliases[k]
}

func loadGauges(ctx context.Context, d Deps) (*gaugeIndex, error) {
	idx := &gaugeIndex{byName: map[string][]gauge{}, byCode: map[string]*gauge{}}
	stations, err := d.Stations.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	for _, st := range stations {
		g := gauge{name: st.Name, key: "station:" + st.ID.String(), kota: st.KotaNM}
		idx.byCode[st.Code] = &gauge{name: st.Name, key: g.key, kota: g.kota}
		idx.add(st.Name, g)
		idx.add(st.Code, g)
		if st.Watercourse != "" {
			idx.add(st.Watercourse+" "+st.Name, g)
			idx.add(st.Watercourse+" - "+st.Name, g)
		}
	}
	structures, err := d.Structures.ListStructures(ctx, "", 0, "", "")
	if err != nil {
		return nil, err
	}
	for _, s := range structures {
		g := gauge{name: s.Name, key: "structure:" + s.ID.String(), stationID: s.StationID}
		if _, ima := idx.byCode[s.Code]; !ima {
			idx.byCode[s.Code] = &gauge{name: s.Name, key: g.key}
		}
		idx.add(s.Name, g)
		idx.add(s.Code, g)
	}
	return idx, nil
}

func (i *gaugeIndex) add(name string, g gauge) {
	k := normalize(name)
	if k == "" {
		return
	}
	for _, have := range i.byName[k] {
		if have.key == g.key {
			return
		}
	}
	i.byName[k] = append(i.byName[k], g)
}

// match traži letvu po nazivu stupca. Tablica centra piše naziv na svoj
// način — "Dunav - Batina", "Batina (DHMZ)", "P. Karašica - Popovac" — pa se
// pokušava cijeli naziv, pa dio iza crte, pa dio ispred zagrade.
func (i *gaugeIndex) match(header string) (*gauge, bool) {
	for _, kandidat := range variants(header) {
		hits := i.byName[kandidat]
		switch len(hits) {
		case 1:
			return &hits[0], false
		case 0:
			continue
		}
		// Objekt i njegov vodomjer često nose isto ime ("CS Draž"). To je
		// ista letva na terenu, a očitanja stoje uz objekt, pa se bira on —
		// inače bi isto jutro završilo na dvije letve i nikad se ne bi
		// prepoznalo kao isti podatak.
		if g := preferStructure(hits); g != nil {
			return g, false
		}
		return nil, true
	}
	return nil, false
}

// variants su oblici naziva kojima se pokušava pogoditi letva
func variants(header string) []string {
	out := []string{normalize(header)}
	raw := strings.TrimSpace(header)
	if i := strings.Index(raw, "("); i > 0 {
		out = append(out, normalize(raw[:i]))
	}
	for _, sep := range []string{" - ", " – ", "-", "–", "/"} {
		if i := strings.LastIndex(raw, sep); i > 0 && i+len(sep) < len(raw) {
			out = append(out, normalize(raw[i+len(sep):]))
			break
		}
	}
	var uniq []string
	seen := map[string]bool{}
	for _, v := range out {
		if v != "" && !seen[v] {
			seen[v] = true
			uniq = append(uniq, v)
		}
	}
	return uniq
}

// preferStructure bira objekt kad su kandidati objekt i njegov vlastiti vodomjer
func preferStructure(hits []gauge) *gauge {
	var structure *gauge
	stations := map[string]bool{}
	for idx := range hits {
		if strings.HasPrefix(hits[idx].key, "structure:") {
			if structure != nil {
				return nil // dva objekta istog imena: neka odluči čovjek
			}
			structure = &hits[idx]
		} else {
			stations[strings.TrimPrefix(hits[idx].key, "station:")] = true
		}
	}
	if structure == nil || structure.stationID == "" || len(hits) != len(stations)+1 {
		return nil
	}
	if stations[structure.stationID] {
		return structure
	}
	return nil
}

var diacritics = strings.NewReplacer(
	"č", "c", "ć", "c", "ž", "z", "š", "s", "đ", "d", "dž", "dz",
	"Č", "c", "Ć", "c", "Ž", "z", "Š", "s", "Đ", "d",
)

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = diacritics.Replace(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r == ' ', r == '-', r == '.', r == '(', r == ')', r == '/':
			return ' '
		}
		return -1
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// --- čitanje datoteke ---

// decode vraća tekst kao UTF-8; tablice iz Excela na Windowsima obično su
// zapisane u windows-1250
func decode(raw []byte) string {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(raw) {
		return string(raw)
	}
	var sb strings.Builder
	for _, b := range raw {
		if b < 0x80 {
			sb.WriteByte(b)
			continue
		}
		sb.WriteRune(cp1250[b-0x80])
	}
	return sb.String()
}

// cp1250 je gornja polovica windows-1250
var cp1250 = [128]rune{
	'€', '�', '‚', '�', '„', '…', '†', '‡', '�', '‰', 'Š', '‹', 'Ś', 'Ť', 'Ž', 'Ź',
	'�', '‘', '’', '“', '”', '•', '–', '—', '�', '™', 'š', '›', 'ś', 'ť', 'ž', 'ź',
	' ', 'ˇ', '˘', 'Ł', '¤', 'Ą', '¦', '§', '¨', '©', 'Ş', '«', '¬', '­', '®', 'Ż',
	'°', '±', '˛', 'ł', '´', 'µ', '¶', '·', '¸', 'ą', 'ş', '»', 'Ľ', '˝', 'ľ', 'ż',
	'Ŕ', 'Á', 'Â', 'Ă', 'Ä', 'Ĺ', 'Ć', 'Ç', 'Č', 'É', 'Ę', 'Ë', 'Ě', 'Í', 'Î', 'Ď',
	'Đ', 'Ń', 'Ň', 'Ó', 'Ô', 'Ő', 'Ö', '×', 'Ř', 'Ů', 'Ú', 'Ű', 'Ü', 'Ý', 'Ţ', 'ß',
	'ŕ', 'á', 'â', 'ă', 'ä', 'ĺ', 'ć', 'ç', 'č', 'é', 'ę', 'ë', 'ě', 'í', 'î', 'ď',
	'đ', 'ń', 'ň', 'ó', 'ô', 'ő', 'ö', '÷', 'ř', 'ů', 'ú', 'ű', 'ü', 'ý', 'ţ', '˙',
}

// readCSV čita tablicu s razdjelnikom kakav zatekne
func readCSV(text string) ([][]string, string) {
	sep := detectSeparator(text)
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	// Navodnik bez para ostaje dio ćelije, a nedovršen zadnji redak se pročita.
	rows, _ := r.ReadAll() // uz LazyQuotes i slobodan broj stupaca čitanje teksta ne pada
	return rows, string(sep)
}

func detectSeparator(text string) rune {
	line := text
	if i := strings.IndexAny(text, "\r\n"); i > 0 {
		line = text[:i]
	}
	best, bestN := ';', strings.Count(line, ";")
	for _, c := range []struct {
		r rune
		n int
	}{{',', strings.Count(line, ",")}, {'\t', strings.Count(line, "\t")}} {
		if c.n > bestN {
			best, bestN = c.r, c.n
		}
	}
	return best
}

// parseDate čita datum u oblicima kakve Excel izvozi, uključujući redni broj dana
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2.1.2006.", "02.01.2006.", "2.1.2006", "02.01.2006",
		"2006-01-02", "02/01/2006", "2.1.06", "02.01.06",
		"2006-01-02 15:04:05", "02.01.2006 15:04",
	} {
		if t, err := time.ParseInLocation(layout, s, models.Zagreb); err == nil {
			return t, true
		}
	}
	// Excel zna izvesti datum kao broj dana od 30.12.1899.
	if n, err := strconv.Atoi(s); err == nil && n > 20000 && n < 80000 {
		return time.Date(1899, 12, 30, 0, 0, 0, 0, models.Zagreb).AddDate(0, 0, n), true
	}
	return time.Time{}, false
}

type levelStatus int

const (
	levelOK           levelStatus = iota
	levelBlank                    // prazna ćelija ili oznaka da tog jutra nije očitano
	levelBad                      // nešto piše, ali se ne da pročitati
	levelIzvanRaspona             // čitljiv broj izvan raspona ručnog upisa
)

// prebrojiPreskocenu broji ćeliju koja se ne uvozi; prazna nije greška.
// Ćelija izvan raspona pamti se da se zabilježi za stranicu letve.
func (r *Report) prebrojiPreskocenu(status levelStatus, odbacena *models.OdbacenaVrijednost) {
	switch status {
	case levelBad:
		r.BadValues++
	case levelIzvanRaspona:
		r.IzvanRaspona++
		r.odbacene = append(r.odbacene, *odbacena)
	}
}

// parseLevel čita vodostaj u centimetrima. Prazna ćelija i crtica nisu nula
// nego izostanak očitanja, i to nije greška u tablici.
func parseLevel(s string) (int, levelStatus) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(s, "cm")), " ")
	switch strings.ToLower(s) {
	case "", "-", "--", "/", "x", "n/a", ".", "nema", "led", "suho":
		return 0, levelBlank
	}
	// Hrvatski izvoz piše decimalni zarez i točku za tisućice, ali DHMZ-ovi
	// standardizirani CSV-ovi koriste decimalnu točku (npr. 169.0). Jedina
	// točka s jednom ili dvije znamenke iza nje zato je decimalna; zapis 1.234
	// ostaje tisuću dvjesto trideset četiri centimetra.
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	} else if strings.Count(s, ".") == 1 {
		parts := strings.SplitN(s, ".", 2)
		if len(parts[1]) == 3 {
			s = parts[0] + parts[1]
		}
	} else {
		s = strings.ReplaceAll(s, ".", "")
	}
	s = strings.ReplaceAll(s, " ", "")
	if !decimalniBroj(s) {
		return 0, levelBad
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, levelBad
	}
	// Predug niz znamenki ParseFloat prihvati kao 1e20, a takav broj
	// pretvoren u cijeli ovisi o platformi. Granice su iste kao kod ručnog
	// upisa (models): što obrazac odbije, ne ulazi ni uvozom. Ovdje otpada
	// broj koji nije ni vodostaj ni kota akumulacije; koji od ta dva raspona
	// vrijedi, ovisi o letvi stupca (Column.procitaj).
	cm := math.Round(f)
	if !models.VodostajURasponu(cm, false) && !models.VodostajURasponu(cm, true) {
		return 0, levelIzvanRaspona
	}
	return int(cm), levelOK
}

// decimalniBroj pušta samo znamenke, točku i predznak na početku.
// ParseFloat bi prihvatio i NaN, Inf, eksponent (1e3) i heksadecimalni
// zapis, a NaN pretvoren u cijeli broj ovisi o platformi.
func decimalniBroj(s string) bool {
	s = strings.TrimLeft(s, "+-")
	return s != "" && strings.Trim(s, "0123456789.") == ""
}

// Summary je izvješće za dnevnik
func (r Report) Summary() string {
	var sb strings.Builder
	if r.DryRun {
		sb.WriteString("PROBNI PROLAZ (ništa nije upisano) — ")
	}
	fmt.Fprintf(&sb, "redaka %d, letvi %d, novih očitanja %d, već zapisano %d (od toga %d s drukčijom vrijednošću)",
		r.Rows, len(r.Matched), r.Inserted, r.Skipped, r.Conflicts)
	if !r.From.IsZero() {
		fmt.Fprintf(&sb, ", razdoblje %s – %s", r.From.Format("02.01.2006."), r.To.Format("02.01.2006."))
	}
	if r.BadDates > 0 {
		fmt.Fprintf(&sb, ", nečitljivih datuma %d", r.BadDates)
	}
	if r.BadValues > 0 {
		fmt.Fprintf(&sb, ", nečitljivih vrijednosti %d", r.BadValues)
	}
	if r.IzvanRaspona > 0 {
		fmt.Fprintf(&sb, ", izvan raspona: %d (vodostaj %s..%d cm, kota akumulacije %d..%d cm n. m., vrijeme do 1 h unaprijed)",
			r.IzvanRaspona, strings.Replace(strconv.Itoa(models.VodostajNajmanjeCm), "-", "−", 1), models.VodostajNajviseCm,
			models.KotaNajmanjeCm, models.KotaNajviseCm)
	}
	sb.WriteString(r.dupliDani())
	return sb.String()
}

// dupliDani ispisuje dane koji su u tablici dvaput s različitom vrijednošću,
// najviše deset, a za ostale koliko ih je još.
func (r Report) dupliDani() string {
	if len(r.Duplicates) == 0 {
		return ""
	}
	n := len(r.Duplicates)
	if n > 10 {
		n = 10
	}
	var sb strings.Builder
	sb.WriteString(", dan dvaput s različitom vrijednošću: ")
	for i, d := range r.Duplicates[:n] {
		if i > 0 {
			sb.WriteString("; ")
		}
		fmt.Fprintf(&sb, "%s %s (%d cm i %d cm)", d.Gauge, d.Day.Format("02.01.2006."), d.First, d.Second)
	}
	if len(r.Duplicates) > 10 {
		fmt.Fprintf(&sb, " i još %d", len(r.Duplicates)-10)
	}
	return sb.String()
}
