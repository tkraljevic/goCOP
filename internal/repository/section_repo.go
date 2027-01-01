package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// EntitySections je naziv entiteta u knjizi verzija. Dionica je jedan
// dokument s poddionicama; kazala veza (postaje, objekti, teritorij) izvode
// se iz njega i ne putuju zasebno.
const EntitySections = "sections"

type SectionRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewSectionRepository(db *sql.DB, rec *ledger.Recorder) *SectionRepository {
	return &SectionRepository{db: db, rec: rec}
}

const sectionSelect = `
	SELECT s.code, s.area_id, s.sector_id, s.description, s.description_custom, s.length_km, s.embankment_km,
	       s.notes, s.parts, s.created_at, s.updated_at,
	       COALESCE(a.name, '') as area_name, COALESCE(sec.name, '') as sector_name,
	       s.watercourse_code, COALESCE(w.name, '') as watercourse_name
	FROM sections s
	LEFT JOIN areas a ON s.area_id = a.id
	LEFT JOIN sectors sec ON s.sector_id = sec.id
	LEFT JOIN watercourses w ON w.code = s.watercourse_code
`

// scanSection čita jedan redak dionice s poddionicama
func scanSection(scanner interface{ Scan(...any) error }) (models.Section, error) {
	var sec models.Section
	var partsJSON, notes sql.NullString
	var custom int
	err := scanner.Scan(
		&sec.Code, &sec.AreaID, &sec.SectorID, &sec.Description, &custom, &sec.LengthKm, &sec.EmbankmentKm,
		&notes, &partsJSON, &sec.CreatedAt, &sec.UpdatedAt,
		&sec.AreaName, &sec.SectorName, &sec.WatercourseCode, &sec.WatercourseName,
	)
	if err != nil {
		return sec, err
	}
	sec.DescriptionCustom = custom != 0
	sec.Notes = notes.String
	citajDio(&sec.Necitljivo, partsJSON.String, "poddionice", &sec.Parts)
	if sec.Parts == nil {
		sec.Parts = []models.SectionPart{}
	}
	return sec, nil
}

// getSectionTx čita dionicu unutar transakcije — za verziju nakon upisa
func getSectionTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, code string) (models.Section, error) {
	return scanSection(q.QueryRowContext(ctx, sectionSelect+` WHERE s.code = ?`, code))
}

// ListSections vraća dionice uz opcionalne filtre po sektoru, području i ključnoj riječi
func (r *SectionRepository) ListSections(sectorID string, areaID int, search string) ([]models.Section, error) {
	query := sectionSelect + ` WHERE 1=1`
	var args []any

	if sectorID != "" {
		query += " AND s.sector_id = ?"
		args = append(args, sectorID)
	}
	if areaID > 0 {
		query += " AND s.area_id = ?"
		args = append(args, areaID)
	}
	if s := strings.TrimSpace(search); s != "" {
		like := uzorakPretrage(s)
		query += ` AND (mala_slova(s.code) LIKE ? OR mala_slova(s.description) LIKE ? OR mala_slova(w.name) LIKE ? OR mala_slova(s.protected_area) LIKE ? OR mala_slova(s.parts) LIKE ? OR mala_slova(s.notes) LIKE ?)`
		args = append(args, like, like, like, like, like, like)
	}
	query += " ORDER BY s.sector_id ASC, s.area_id ASC, s.code ASC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu dionica: %w", err)
	}
	defer rows.Close()

	var sections []models.Section
	for rows.Next() {
		sec, err := scanSection(rows)
		if err != nil {
			return nil, fmt.Errorf("greška pri skeniranju dionice: %w", err)
		}
		sections = append(sections, sec)
	}
	// šifre po brojevima (B.34.2 prije B.34.10), što SQL ne zna
	sort.SliceStable(sections, func(i, j int) bool {
		a, b := sections[i], sections[j]
		if a.SectorID != b.SectorID {
			return a.SectorID < b.SectorID
		}
		if a.AreaID != b.AreaID {
			return a.AreaID < b.AreaID
		}
		return models.ManjaSifraDionice(a.Code, b.Code)
	})
	return sections, rows.Err()
}

// GetSectionByCode dohvaća pojedinačnu dionicu sa svim detaljima
func (r *SectionRepository) GetSectionByCode(code string) (*models.Section, error) {
	sec, err := r.dionica(code)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu dionice %s: %w", code, err)
	}
	return &sec, nil
}

// dionica čita dionicu i puni joj nazive iz registara (decorate)
func (r *SectionRepository) dionica(code string) (models.Section, error) {
	sec, err := scanSection(r.db.QueryRow(sectionSelect+` WHERE s.code = ?`, code))
	if err != nil {
		return sec, err
	}
	if err := r.decorate(&sec); err != nil {
		return sec, fmt.Errorf("nazivi iz registara: %w", err)
	}
	return sec, nil
}

// decorate puni nazive iz registara uz poddionice: vode, objekte. Zapis
// kojeg u registru nema ostaje bez naziva, a druga greška baze se vraća:
// inače bi vrsta objekta ostala prazna, pa bi brana u izvozu dionica izašla
// kao nasip.
func (r *SectionRepository) decorate(sec *models.Section) error {
	var err error
	for i := range sec.Parts {
		p := &sec.Parts[i]
		if p.WatercourseCode != "" {
			err = errors.Join(err, izRegistra(r.db.QueryRow(`SELECT official_name FROM watercourses WHERE code = ?`, p.WatercourseCode), &p.WatercourseName))
		}
		for j := range p.Objects {
			if id := p.Objects[j].StructureID; id != "" {
				err = errors.Join(err, izRegistra(r.db.QueryRow(`SELECT name, kind FROM structures WHERE id = ?`, id), &p.Objects[j].StructureName, &p.Objects[j].StructureKind))
			}
			if code := p.Objects[j].WatercourseCode; code != "" {
				err = errors.Join(err, izRegistra(r.db.QueryRow(`SELECT official_name FROM watercourses WHERE code = ?`, code), &p.Objects[j].WatercourseName))
			}
		}
		for j := range p.Embankments {
			if id := p.Embankments[j].StructureID; id != "" {
				err = errors.Join(err, izRegistra(r.db.QueryRow(`SELECT kind FROM structures WHERE id = ?`, id), &p.Embankments[j].StructureKind))
			}
		}
	}
	return err
}

// izRegistra čita jedan zapis registra; zapisa kojeg nema nije greška
func izRegistra(red *sql.Row, u ...any) error {
	if err := red.Scan(u...); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// SektorPodrucja vraća sektor branjenog područja; nepostojeće područje javlja
// kao grešku
func (r *SectionRepository) SektorPodrucja(ctx context.Context, areaID int) (string, error) {
	return sektorPodrucja(ctx, r.db, areaID)
}

// sektorPodrucja čita sektor branjenog područja (SektorPodrucja)
func sektorPodrucja(ctx context.Context, db *sql.DB, areaID int) (string, error) {
	var sektor string
	err := db.QueryRowContext(ctx, `SELECT sector_id FROM areas WHERE id = ?`, areaID).Scan(&sektor)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("branjeno područje %d ne postoji", areaID)
	}
	if err != nil {
		return "", fmt.Errorf("greška pri čitanju područja %d: %w", areaID, err)
	}
	return sektor, nil
}

// SaveSection upisuje novu ili izmijenjenu dionicu s poddionicama, obnavlja
// kazala i bilježi verziju. Sektor slijedi iz područja.
func (r *SectionRepository) SaveSection(ctx context.Context, s *models.Section) error {
	_, err := r.SaveSectionUzProvjeru(ctx, s, true, nil)
	return err
}

// NoveVezeDionice su objekti i vodomjeri koje spremanje dionice tek veže na
// nju: nije ih bilo u njezinu dosadašnjem zapisu, a nisu ni upravo upisani u
// registar iz njezinih redaka. Vodomjer se veže i iz zapisa vodomjera, po
// nazivu, pa se popis slaže tek nakon povezivanja s registrima.
type NoveVezeDionice struct {
	Objekti []ObjektUzDionice
	// Vodomjeri s dionicama na koje su već vezani (bez ove)
	Vodomjeri []VodomjerUzDionice
}

// ObjektUzDionice je objekt koji se veže uz dionicu; Objekt je nil kad ga
// u registru nema
type ObjektUzDionice struct {
	ID     string
	Objekt *models.Structure
}

// VodomjerUzDionice je vodomjer koji se veže uz dionicu i dionice za koje je
// već mjerodavan (šifra, područje, sektor)
type VodomjerUzDionice struct {
	ID      string
	Naziv   string
	Dionice []models.Section
}

// SaveSectionUzProvjeru sprema dionicu kao SaveSection, a prije upisa
// pozove provjeri s novim vezama na objekte i vodomjere; kad ona vrati
// grešku, ništa se ne upisuje. Kad je smijeNoveVode false, nove vode iz
// opisa poddionica ne upisuju se u registar nego se vraćaju njihovi nazivi.
func (r *SectionRepository) SaveSectionUzProvjeru(ctx context.Context, s *models.Section, smijeNoveVode bool, provjeri func(NoveVezeDionice) error) ([]string, error) {
	zateceno, err := getSectionTx(ctx, r.db, s.Code)
	if err := smijeSePrepisati(zateceno.Necitljivo, err, "dionice"); err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if s.SectorID == "" {
		if err := tx.QueryRowContext(ctx, `SELECT sector_id FROM areas WHERE id = ?`, s.AreaID).Scan(&s.SectorID); err != nil {
			return nil, fmt.Errorf("branjeno područje %d ne postoji", s.AreaID)
		}
	}
	var dosad models.Section
	if cur, err := getSectionTx(ctx, tx, s.Code); err == nil {
		s.CreatedAt = cur.CreatedAt
		dosad = cur
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	// objekti po nazivu na registar; nasip ili brana koje registar nema upisuje se u njega
	linker, err := db.NewLinker(ctx, tx)
	if err != nil {
		return nil, err
	}
	linker.Origin = "RUČNI_UNOS"
	linker.BezNovihVoda = !smijeNoveVode
	if err := linker.LinkRegistries(ctx, s); err != nil {
		return nil, err
	}
	linker.LinkNewGauges(s, &dosad)
	if provjeri != nil {
		nove, err := noveVezeDionice(ctx, tx, dosad, s, linker.Created)
		if err != nil {
			return nil, err
		}
		if err := provjeri(nove); err != nil {
			return nil, err
		}
	}
	if err := r.zabiljeziNastalo(ctx, tx, linker.Created, linker.NoveVode); err != nil {
		return nil, err
	}
	s.UpdatedAt = "" // vlastiti upis nosi sadašnje vrijeme
	if err := db.WriteSection(ctx, tx, s); err != nil {
		return nil, err
	}
	saved, err := getSectionTx(ctx, tx, s.Code)
	if err != nil {
		return nil, err
	}
	if err := zabiljeziSDjecom(ctx, tx, r.rec, EntitySections, s.Code, saved); err != nil {
		return nil, err
	}
	return linker.PreskoceneVode, tx.Commit()
}

// zabiljeziNastalo zapisuje verzije objekata i voda koje je spremanje dionice
// dodalo u registar
func (r *SectionRepository) zabiljeziNastalo(ctx context.Context, tx *sql.Tx, objekti, vode []string) error {
	for _, id := range objekti {
		st, err := getStructureTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := r.rec.Record(ctx, tx, EntityStructures, id, st); err != nil {
			return err
		}
	}
	for _, code := range vode {
		w, err := getWatercourseTx(ctx, tx, code)
		if err != nil {
			return err
		}
		if _, err := r.rec.Record(ctx, tx, EntityWatercourses, code, w); err != nil {
			return err
		}
	}
	return nil
}

// noveVezeDionice slaže objekte i vodomjere koji su uz dionicu s nakon
// povezivanja, a nisu bili uz dosadašnji zapis ni upravo upisani u registar
func noveVezeDionice(ctx context.Context, tx *sql.Tx, dosad models.Section, s *models.Section, upisani []string) (NoveVezeDionice, error) {
	var nove NoveVezeDionice
	bilo := map[string]bool{}
	for _, id := range dosad.AllStructureIDs() {
		bilo[id] = true
	}
	for _, id := range upisani {
		bilo[id] = true
	}
	for _, id := range s.AllStructureIDs() {
		if bilo[id] {
			continue
		}
		o := ObjektUzDionice{ID: id}
		st, err := getStructureTx(ctx, tx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nove, err
		}
		if err == nil {
			o.Objekt = &st
		}
		nove.Objekti = append(nove.Objekti, o)
	}
	bilo = map[string]bool{}
	for _, id := range dosad.AllStationIDs() {
		bilo[id] = true
	}
	for _, id := range s.AllStationIDs() {
		if bilo[id] {
			continue
		}
		v := VodomjerUzDionice{ID: id}
		_ = tx.QueryRowContext(ctx, `SELECT name FROM stations WHERE id = ?`, id).Scan(&v.Naziv)
		rows, err := tx.QueryContext(ctx, `SELECT s.code, s.area_id, s.sector_id FROM section_stations ss
			JOIN sections s ON s.code = ss.section_code
			WHERE ss.station_id = ? AND ss.section_code <> ? ORDER BY s.code`, id, s.Code)
		if err != nil {
			return nove, err
		}
		for rows.Next() {
			var d models.Section
			if err := rows.Scan(&d.Code, &d.AreaID, &d.SectorID); err != nil {
				rows.Close()
				return nove, err
			}
			v.Dionice = append(v.Dionice, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nove, err
		}
		nove.Vodomjeri = append(nove.Vodomjeri, v)
	}
	return nove, nil
}

// ArhivirajSekciju miče dionicu s površine zajedno s njezinim kazalima (letve,
// objekti, teritorij) i epizodama obrane; u knjizi verzija ostaje arhivirana,
// pa brisanje stiže i na druge čvorove. Spomenik dobiva i svaka epizoda
// dionice koja je u knjizi živa, i ona koje na površini ovog čvora nema:
// inače bi ostala živa u knjizi, a čvor koji primi obrisanu dionicu čekao bi
// joj dionicu zauvijek. Kazala se izvode iz dionice i ne putuju zasebno, pa
// spomenik ne trebaju. Dionica koje nema nije greška.
func (r *SectionRepository) ArhivirajSekciju(ctx context.Context, code string) error {
	sec, epizode, err := r.dionicaZaBrisanje(ctx, code)
	if err != nil || sec == nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := makniDionicuSPovrsine(ctx, tx, code); err != nil {
		return err
	}
	if err := r.spomeniciDionice(ctx, tx, sec, epizode); err != nil {
		return err
	}
	return tx.Commit()
}

// dionicaZaBrisanje čita dionicu s površine i zadnje verzije njezinih
// epizoda obrane koje su u knjizi žive; dionicu koje nema vraća kao nil
func (r *SectionRepository) dionicaZaBrisanje(ctx context.Context, code string) (*models.Section, []ledger.Version, error) {
	sec, err := r.GetSectionByCode(code)
	if err != nil || sec == nil {
		return nil, nil, err
	}
	zadnje, err := r.rec.LatestOf(ctx, []string{EntityEpisodes})
	return sec, epizodeDionice(zadnje, code), err
}

// epizodeDionice su od zadnjih verzija epizoda one koje su žive i pripadaju
// dionici
func epizodeDionice(verzije []ledger.Version, code string) []ledger.Version {
	var out []ledger.Version
	for _, v := range verzije {
		var e struct {
			SectionCode string `json:"section_code"`
		}
		if !v.Archived && json.Unmarshal(v.Payload, &e) == nil && e.SectionCode == code {
			out = append(out, v)
		}
	}
	return out
}

// spomeniciDionice bilježi u knjizi brisanje epizoda i dionice. Spomenik
// epizode nosi njezinu zadnju verziju, u njezinom kanalu.
func (r *SectionRepository) spomeniciDionice(ctx context.Context, tx *sql.Tx, sec *models.Section, epizode []ledger.Version) error {
	for _, v := range epizode {
		if _, err := r.rec.ArchiveIn(ctx, tx, v.Channel, v.Entity, v.EntityID, v.Payload); err != nil {
			return err
		}
	}
	_, err := r.rec.Archive(ctx, tx, EntitySections, sec.Code, sec)
	return err
}

// makniDionicuSPovrsine briše dionicu i kazala izvedena iz nje. Epizode
// obrane dionice odnosi strani ključ (ON DELETE CASCADE).
func makniDionicuSPovrsine(ctx context.Context, tx *sql.Tx, code string) error {
	for _, q := range []string{
		`DELETE FROM section_stations WHERE section_code = ?`,
		`DELETE FROM section_structures WHERE section_code = ?`,
		`DELETE FROM section_territories WHERE section_code = ?`,
		`DELETE FROM sections WHERE code = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, code); err != nil {
			return err
		}
	}
	return nil
}

// GetSectionPersonnel pronalazi sve djelatnike vezane uz dionicu i njezino branjeno područje
func (r *SectionRepository) GetSectionPersonnel(code string, areaID int, sectorID string) ([]models.SectionOfficer, error) {
	query := `
		SELECT DISTINCT u.id, u.full_name, u.title, d.title as duty_title, d.role,
		       u.phone, u.mobile_phone, u.email, u.org_name
		FROM duties d
		JOIN users u ON d.user_id = u.id
		WHERE d.is_active = 1
		  -- istekla dužnost ne daje osobu dionice, kao ni ovlasti (GetDutiesForUser)
		  AND (d.expires_at IS NULL OR d.expires_at > CURRENT_TIMESTAMP)
		  AND (
		      -- Šifra se traži kao cijela stavka popisa, ne kao dio teksta:
		      -- "B.34.1" je inače nalazio i B.34.10 i B.34.12, pa je kartica
		      -- dionice pokazivala rukovoditelje susjednih dionica.
		      (',' || REPLACE(d.section_codes, ' ', '') || ',') LIKE ? OR
		      -- Razina 1 vrijedi za cijelu državu, ili za ovaj sektor (zamjenik
		      -- Glavnog rukovoditelja za sektor)
		      (d.role IN ('NATIONAL_LEADER', 'NATIONAL_DEPUTY', 'MAIN_CENTER_LEADER', 'MAIN_CENTER_DEPUTY', 'SECTOR_MAIN_DEPUTY')
		         AND (d.sector_id IS NULL OR d.sector_id = '' OR d.sector_id = ?)) OR
		      -- Razina 2: uprava sektora i centra
		      (d.sector_id = ? AND d.role IN ('SECTOR_LEADER', 'SECTOR_DEPUTY', 'COP_LEADER', 'COP_DEPUTY', 'AREA_ADMIN')) OR
		      -- Razina 2 za područje, razina 3 i teren područja
		      (d.area_id = ? AND d.role IN ('SECTOR_AREA_DEPUTY', 'AREA_LEADER', 'AREA_DEPUTY', 'CONTRACT_OFFICER_A2', 'CONTRACT_DEPUTY_A2',
		         'CONTRACT_OFFICER_A3', 'CONTRACT_DEPUTY_A3', 'SERVICE_LEADER_FOREMAN', 'CONTRACTOR_AREA_LEADER', 'CONTRACTOR_AREA_DEPUTY', 'WATER_GUARD', 'MACHINIST', 'FACILITY_OPERATOR', 'CREW_LEADER'))
		  )
		ORDER BY u.full_name ASC
	`
	codeLike := "%," + code + ",%"
	rows, err := r.db.Query(query, codeLike, sectorID, sectorID, areaID)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu osoblja za dionicu: %w", err)
	}
	defer rows.Close()

	var officers []models.SectionOfficer
	for rows.Next() {
		var o models.SectionOfficer
		var roleStr string
		var title, phone, mob, email, org sql.NullString
		if err := rows.Scan(&o.UserID, &o.FullName, &title, &o.DutyTitle, &roleStr, &phone, &mob, &email, &org); err != nil {
			return nil, err
		}
		o.Title, o.Phone, o.MobilePhone, o.Email, o.OrgName = title.String, phone.String, mob.String, email.String, org.String
		o.Role = roleStr
		o.RoleLabel = models.Role(roleStr).Label()
		o.RoleGroup = models.Role(roleStr).GroupLabel()
		o.Rank = models.Role(roleStr).Rank()
		officers = append(officers, o)
	}
	// Poredak ide odozgo: uprava organizacije, sektor, područje, dionica, pa
	// teren. Unutar razine ide po težini uloge, kako ih slaže katalog —
	// rukovoditelj pred zamjenikom — pa tek onda po imenu. Razinu i težinu zna
	// katalog, a ne baza, pa se popis slaže ovdje.
	hr := collate.New(language.Croatian)
	sort.SliceStable(officers, func(i, j int) bool {
		a, b := officers[i], officers[j]
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		ia, ib := models.Role(a.Role).CatalogIndex(), models.Role(b.Role).CatalogIndex()
		if ia != ib {
			return ia < ib
		}
		return hr.CompareString(a.FullName, b.FullName) < 0
	})
	return spojiDuznosti(officers), rows.Err()
}

// spojiDuznosti sažima istu osobu s više dužnosti na istoj razini u jedan
// zapis: zamjenik rukovoditelja sektora može biti i voditelj centra, a
// na kartici je jedan čovjek s jednim brojem telefona. Preko razina se ne
// sažima — na razini područja i na razini dionice odgovara na različito
// pitanje.
func spojiDuznosti(officers []models.SectionOfficer) []models.SectionOfficer {
	var out []models.SectionOfficer
	mjesto := map[string]int{}
	for _, o := range officers {
		kljuc := o.UserID + "|" + strconv.Itoa(o.Rank)
		if i, ok := mjesto[kljuc]; ok {
			if o.DutyTitle != "" && !strings.Contains(out[i].DutyTitle, o.DutyTitle) {
				out[i].DutyTitle += ", " + o.DutyTitle
			}
			continue
		}
		mjesto[kljuc] = len(out)
		out = append(out, o)
	}
	return out
}

// uvjetPrvogUpisaDionice prepoznaje živu prvu verziju dionice bez prethodnice
// s poznatim računalom; koristi se na jednom mjestu za oba upita sukoba.
const uvjetPrvogUpisaDionice = `archived = 0 AND supersedes = '' AND node_id <> ''`

// upitAktivnogSukobaDionica vraća SQL upit za šifre dionica koje imaju
// nezavisne prve upise s najmanje dva računala, a nakon zadnjeg takvog upisa
// nema nijedne novije verzije te dionice (ni izmjene ni brisanja).
func upitAktivnogSukobaDionica(jednaDionica bool) string {
	where := `WHERE entity = ?`
	order := ` ORDER BY entity_id`
	if jednaDionica {
		where = `WHERE entity = ? AND entity_id = ?`
		order = ``
	}
	return `
		SELECT entity_id
		FROM record_versions
		` + where + ` AND ` + ledger.UvjetVremena("created_at") + `
		GROUP BY entity_id
		HAVING MIN(CASE WHEN ` + uvjetPrvogUpisaDionice + ` THEN node_id END)
			<> MAX(CASE WHEN ` + uvjetPrvogUpisaDionice + ` THEN node_id END)
		   AND MAX(version_id) = MAX(CASE WHEN ` + uvjetPrvogUpisaDionice + ` THEN version_id END)` + order
}

// SukobiNovihDionica vraća aktivne sukobe dionica čija je prva verzija nastala
// nezavisno na dva ili više računala, bez novije verzije poslije zadnjeg prvog upisa.
func (r *SectionRepository) SukobiNovihDionica(ctx context.Context) ([]models.SukobNoveDionice, error) {
	rows, err := r.db.QueryContext(ctx, upitAktivnogSukobaDionica(false), EntitySections)
	if err != nil {
		return nil, err
	}
	kandidati, err := kandidatiSukobaDionica(rows)
	if err != nil {
		return nil, err
	}
	var out []models.SukobNoveDionice
	for _, code := range kandidati {
		s, err := r.SukobNoveDionice(ctx, code)
		if err != nil {
			return nil, err
		}
		if s != nil {
			out = append(out, *s)
		}
	}
	return out, nil
}

// kandidatiSukobaDionica čita šifre kandidata iz rezultata grupiranog upita.
func kandidatiSukobaDionica(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out = append(out, code)
	}
	return out, rows.Err()
}

// SukobNoveDionice vraća nezavisne prve upise dionice zadane šifre kad
// postoje s dva ili više različitih računala i poslije zadnjeg nema novije
// verzije, ili nil kad takvog sukoba nema.
func (r *SectionRepository) SukobNoveDionice(ctx context.Context, code string) (*models.SukobNoveDionice, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT node_id, payload, created_at
		FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+uvjetPrvogUpisaDionice+` AND `+ledger.UvjetVremena("created_at")+`
		  AND entity_id IN (`+upitAktivnogSukobaDionica(true)+`)
		ORDER BY version_id ASC
	`, EntitySections, code, EntitySections, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	upisi, err := procitajPrveUpiseDionice(rows, code)
	if err != nil || len(upisi) < 2 {
		return nil, err
	}
	return &models.SukobNoveDionice{Code: code, PrviUpisi: upisi}, nil
}

// procitajPrveUpiseDionice skuplja po jedan valjani prvi upis dionice za
// svako računalo, redom nastanka.
func procitajPrveUpiseDionice(rows *sql.Rows, code string) ([]models.PrviUpisDionice, error) {
	vidjeni := map[string]bool{}
	var out []models.PrviUpisDionice
	for rows.Next() {
		var nodeID, payload string
		var kad time.Time
		if err := rows.Scan(&nodeID, &payload, &kad); err != nil {
			return nil, err
		}
		if vidjeni[nodeID] {
			continue
		}
		if u, ok := prviUpisIzSadrzaja(code, nodeID, payload, kad); ok {
			vidjeni[nodeID] = true
			out = append(out, u)
		}
	}
	return out, rows.Err()
}

// prviUpisIzSadrzaja čita dionicu iz JSON-a prve verzije i odbacuje verziju
// čiji sadržaj ne nosi istu šifru.
func prviUpisIzSadrzaja(code, nodeID, payload string, kad time.Time) (models.PrviUpisDionice, bool) {
	var sec models.Section
	if json.Unmarshal([]byte(payload), &sec) != nil || sec.Code != code {
		return models.PrviUpisDionice{}, false
	}
	return models.PrviUpisDionice{
		NodeID:      nodeID,
		Description: sec.EffectiveDescription(),
		CreatedAt:   kad,
	}, true
}
