package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Materijalno-tehnička sredstva u knjizi verzija. Vrste i skladišta su
// registar i putuju svima; promet i popisi su podatak sektora, ali idu
// istim putem, da se stanje vidi i na čvoru koji ga nije upisao.
const (
	EntityMtsVrste     = "mts_vrste"
	EntityMtsSkladista = "mts_skladista"
	EntityMtsPromet    = "mts_promet"
	EntityMtsPopisi    = "mts_popisi"
)

const vrstaUpsert = `INSERT INTO mts_vrste (id, grupa, redoslijed, naziv, jedinica, oblici, aktivna, napomena, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET grupa = excluded.grupa, redoslijed = excluded.redoslijed, naziv = excluded.naziv,
		jedinica = excluded.jedinica, oblici = excluded.oblici, aktivna = excluded.aktivna, napomena = excluded.napomena,
		updated_at = excluded.updated_at`

func vrstaArgs(v *models.VrstaSredstva) ([]any, error) {
	oblici, err := json.Marshal(v.Oblici)
	if err != nil {
		return nil, err
	}
	aktivna := 0
	if v.Aktivna {
		aktivna = 1
	}
	return []any{v.ID, v.Grupa, v.Redoslijed, v.Naziv, v.Jedinica, string(oblici), aktivna, v.Napomena, v.UpdatedAt.UTC()}, nil
}

const vrstaSelect = `SELECT id, grupa, redoslijed, naziv, jedinica, oblici, aktivna, napomena, updated_at FROM mts_vrste`

func scanVrsta(row interface{ Scan(...any) error }) (models.VrstaSredstva, error) {
	var v models.VrstaSredstva
	var oblici string
	var aktivna int
	if err := row.Scan(&v.ID, &v.Grupa, &v.Redoslijed, &v.Naziv, &v.Jedinica, &oblici, &aktivna, &v.Napomena, &v.UpdatedAt); err != nil {
		return v, err
	}
	v.Aktivna = aktivna != 0
	if oblici != "" {
		_ = json.Unmarshal([]byte(oblici), &v.Oblici)
	}
	return v, nil
}

const skladisteUpsert = `INSERT INTO mts_skladista (id, sektor, area_id, naziv, adresa, structure_id, contractor_id, centralno, aktivno, napomena, created_at, updated_at, kratko_ime)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET sektor = excluded.sektor, area_id = excluded.area_id, naziv = excluded.naziv, adresa = excluded.adresa, kratko_ime = excluded.kratko_ime,
		structure_id = excluded.structure_id, contractor_id = excluded.contractor_id, centralno = excluded.centralno,
		aktivno = excluded.aktivno, napomena = excluded.napomena, created_at = excluded.created_at, updated_at = excluded.updated_at`

func skladisteArgs(s *models.Skladiste) []any {
	c, a := 0, 0
	if s.Centralno {
		c = 1
	}
	if s.Aktivno {
		a = 1
	}
	return []any{s.ID, s.Sektor, s.AreaID, s.Naziv, s.Adresa, s.StructureID, s.ContractorID, c, a, s.Napomena, s.CreatedAt.UTC(), s.UpdatedAt.UTC(), s.KratkoIme}
}

const skladisteColumns = `s.id, s.sektor, s.area_id, s.naziv, s.adresa, s.structure_id, s.contractor_id, s.centralno, s.aktivno, s.napomena,
	s.created_at, s.updated_at, COALESCE(a.name, ''), COALESCE(st.name, ''), COALESCE(c.name, ''), s.kratko_ime`
const skladisteFrom = ` FROM mts_skladista s
	LEFT JOIN areas a ON a.id = s.area_id
	LEFT JOIN structures st ON st.id = s.structure_id
	LEFT JOIN contractors c ON c.id = s.contractor_id`

func scanSkladiste(row interface{ Scan(...any) error }) (models.Skladiste, error) {
	var s models.Skladiste
	var centralno, aktivno int
	err := row.Scan(&s.ID, &s.Sektor, &s.AreaID, &s.Naziv, &s.Adresa, &s.StructureID, &s.ContractorID, &centralno, &aktivno, &s.Napomena,
		&s.CreatedAt, &s.UpdatedAt, &s.AreaName, &s.StructureName, &s.ContractorName, &s.KratkoIme)
	s.Centralno, s.Aktivno = centralno != 0, aktivno != 0
	return s, err
}

const prometUpsert = `INSERT INTO mts_promet (id, datum, vrsta_id, oblik, kolicina, vrsta, sektor, skladiste_id, area_id, section_code, structure_id, mjesto, veza_id, journal_id,
	popis_id, nalozio, preuzeo, dokument, user_id, user_name, napomena, created_at, updated_at,
	prema_skladiste_id, prema_area_id, prema_section_code, prema_structure_id, prema_mjesto)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET datum = excluded.datum, vrsta_id = excluded.vrsta_id, oblik = excluded.oblik, kolicina = excluded.kolicina,
		vrsta = excluded.vrsta, sektor = excluded.sektor, skladiste_id = excluded.skladiste_id, area_id = excluded.area_id, section_code = excluded.section_code,
		structure_id = excluded.structure_id, mjesto = excluded.mjesto, veza_id = excluded.veza_id,
		journal_id = excluded.journal_id, popis_id = excluded.popis_id, nalozio = excluded.nalozio, preuzeo = excluded.preuzeo,
		dokument = excluded.dokument, user_id = excluded.user_id, user_name = excluded.user_name, napomena = excluded.napomena,
		created_at = excluded.created_at, updated_at = excluded.updated_at,
		prema_skladiste_id = excluded.prema_skladiste_id, prema_area_id = excluded.prema_area_id, prema_section_code = excluded.prema_section_code,
		prema_structure_id = excluded.prema_structure_id, prema_mjesto = excluded.prema_mjesto`

func prometArgs(p *models.Promet) []any {
	return []any{p.ID, dayKey(p.Datum), p.VrstaID, p.Oblik, p.Kolicina, p.Vrsta, p.Sektor, p.SkladisteID, p.AreaID, p.SectionCode, p.StructureID, p.Mjesto, p.VezaID, p.JournalID,
		p.PopisID, p.Nalozio, p.Preuzeo, p.Dokument, p.UserID, p.UserName, p.Napomena, p.CreatedAt.UTC(), p.UpdatedAt.UTC(),
		p.PremaSkladisteID, p.PremaAreaID, p.PremaSectionCode, p.PremaStructureID, p.PremaMjesto}
}

const prometColumns = `p.id, p.datum, p.vrsta_id, p.oblik, p.kolicina, p.vrsta, p.sektor, p.skladiste_id, p.area_id, p.section_code, p.structure_id, p.mjesto, p.veza_id, p.journal_id,
	p.popis_id, p.nalozio, p.preuzeo, p.dokument, p.user_id, p.user_name, p.napomena, p.created_at, p.updated_at,
	p.prema_skladiste_id, p.prema_area_id, p.prema_section_code, p.prema_structure_id, p.prema_mjesto,
	COALESCE(v.naziv, ''), COALESCE(v.jedinica, ''), COALESCE(s.naziv, ''), COALESCE(a.name, ''), COALESCE(st.name, ''),
	COALESCE(ps.naziv, ''), COALESCE(pa.name, '')`
const prometFrom = ` FROM mts_promet p LEFT JOIN mts_vrste v ON v.id = p.vrsta_id LEFT JOIN mts_skladista s ON s.id = p.skladiste_id
	LEFT JOIN areas a ON a.id = p.area_id LEFT JOIN structures st ON st.id = p.structure_id
	LEFT JOIN mts_skladista ps ON ps.id = p.prema_skladiste_id LEFT JOIN areas pa ON pa.id = p.prema_area_id`

// scanPromet čita redak prometColumns; dodatno su stupci iza njih, kad ih upit ima
func scanPromet(row interface{ Scan(...any) error }, dodatno ...any) (models.Promet, error) {
	var p models.Promet
	var datum string
	err := row.Scan(append([]any{&p.ID, &datum, &p.VrstaID, &p.Oblik, &p.Kolicina, &p.Vrsta, &p.Sektor, &p.SkladisteID, &p.AreaID, &p.SectionCode, &p.StructureID, &p.Mjesto, &p.VezaID, &p.JournalID,
		&p.PopisID, &p.Nalozio, &p.Preuzeo, &p.Dokument, &p.UserID, &p.UserName, &p.Napomena, &p.CreatedAt, &p.UpdatedAt,
		&p.PremaSkladisteID, &p.PremaAreaID, &p.PremaSectionCode, &p.PremaStructureID, &p.PremaMjesto,
		&p.VrstaNaziv, &p.Jedinica, &p.SkladisteNaziv, &p.AreaName, &p.StructureName,
		&p.PremaSkladisteNaziv, &p.PremaAreaName}, dodatno...)...)
	p.Datum = parseDay(datum)
	return p, err
}

const popisUpsert = `INSERT INTO mts_popisi (id, skladiste_id, sektor, dan, godina, stavke, izradio_id, izradio, izradeno_at, zakljuceno_at, napomena, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET skladiste_id = excluded.skladiste_id, sektor = excluded.sektor, dan = excluded.dan, godina = excluded.godina,
		stavke = excluded.stavke, izradio_id = excluded.izradio_id, izradio = excluded.izradio, izradeno_at = excluded.izradeno_at,
		zakljuceno_at = excluded.zakljuceno_at, napomena = excluded.napomena, created_at = excluded.created_at, updated_at = excluded.updated_at`

func popisArgs(p *models.Popis) ([]any, error) {
	stavke, err := json.Marshal(p.Stavke)
	if err != nil {
		return nil, err
	}
	var zakljuceno any
	if p.ZakljucenoAt != nil {
		zakljuceno = p.ZakljucenoAt.UTC()
	}
	return []any{p.ID, p.SkladisteID, p.Sektor, p.DanKey(), p.Godina, string(stavke), p.IzradioID, p.Izradio, p.IzradenoAt.UTC(),
		zakljuceno, p.Napomena, p.CreatedAt.UTC(), p.UpdatedAt.UTC()}, nil
}

const popisColumns = `p.id, p.skladiste_id, p.sektor, p.dan, p.godina, p.stavke, p.izradio_id, p.izradio, p.izradeno_at, p.zakljuceno_at,
	p.napomena, p.created_at, p.updated_at, COALESCE(s.naziv, ''), COALESCE(s.area_id, 0)`
const popisFrom = ` FROM mts_popisi p LEFT JOIN mts_skladista s ON s.id = p.skladiste_id`

func scanPopis(row interface{ Scan(...any) error }) (*models.Popis, error) {
	var p models.Popis
	var dan, stavke string
	var zakljuceno sql.NullTime
	if err := row.Scan(&p.ID, &p.SkladisteID, &p.Sektor, &dan, &p.Godina, &stavke, &p.IzradioID, &p.Izradio, &p.IzradenoAt, &zakljuceno,
		&p.Napomena, &p.CreatedAt, &p.UpdatedAt, &p.SkladisteNaziv, &p.AreaID); err != nil {
		return nil, err
	}
	p.Dan = parseDay(dan)
	if stavke != "" {
		if err := json.Unmarshal([]byte(stavke), &p.Stavke); err != nil {
			return nil, fmt.Errorf("stavke popisa %s: %w", p.ID, err)
		}
	}
	p.IzradenoAt = p.IzradenoAt.In(models.Zagreb)
	if zakljuceno.Valid {
		t := zakljuceno.Time.In(models.Zagreb)
		p.ZakljucenoAt = &t
	}
	return &p, nil
}

// MtsRepository vodi sredstva: katalog, skladišta, promet i popise
type MtsRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewMtsRepository(db *sql.DB, rec *ledger.Recorder) *MtsRepository {
	return &MtsRepository{db: db, rec: rec}
}

// ---- vrste sredstava

// ListVrste vraća katalog redom popisa; sve ili samo aktivne
func (r *MtsRepository) ListVrste(ctx context.Context, sveUkljucivoUgasene bool) ([]models.VrstaSredstva, error) {
	return listVrste(ctx, r.db, sveUkljucivoUgasene)
}

// listVrste je ListVrste iz baze ili iz transakcije
func listVrste(ctx context.Context, u upitnik, sveUkljucivoUgasene bool) ([]models.VrstaSredstva, error) {
	q := vrstaSelect
	if !sveUkljucivoUgasene {
		q += ` WHERE aktivna = 1`
	}
	rows, err := u.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VrstaSredstva
	for rows.Next() {
		v, err := scanVrsta(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	models.SortirajVrste(out)
	return out, nil
}

// GetVrsta čita jednu vrstu; nil kad je nema
func (r *MtsRepository) GetVrsta(ctx context.Context, id string) (*models.VrstaSredstva, error) {
	v, err := scanVrsta(r.db.QueryRowContext(ctx, vrstaSelect+` WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// SaveVrsta upisuje vrstu i bilježi verziju. Promet vrste pritom ostaje kakav
// je zapisan i kad se promijeni vodi li se prazno i napunjeno (oblikPrometaSQL).
func (r *MtsRepository) SaveVrsta(ctx context.Context, v *models.VrstaSredstva) error {
	v.UpdatedAt = time.Now().UTC()
	args, err := vrstaArgs(v)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, vrstaUpsert, args...); err != nil {
		return fmt.Errorf("upis vrste sredstva: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityMtsVrste, v.ID, v); err != nil {
		return err
	}
	return tx.Commit()
}

// OsigurajKatalog puni prazan katalog propisanim popisom sredstava. Radi se
// pri prvom pokretanju svakog računala, prije nego što uđe u mrežu. U mreži
// zato vrijedi ono što je ondje promijenjeno, ugašeno ili obrisano, a zadano
// samo dok ga nitko nije mijenjao (upisiZadano).
func (r *MtsRepository) OsigurajKatalog(ctx context.Context) error {
	prazan, err := praznaTablica(ctx, r.db, EntityMtsVrste)
	if err != nil {
		return err
	}
	if prazan {
		return r.upisiKatalog(ctx)
	}
	if err := r.osigurajOblike(ctx); err != nil {
		return err
	}
	if err := r.osigurajPodrucjaTerena(ctx); err != nil {
		return err
	}
	return r.osigurajPotrebeIzInventura(ctx)
}

// upisiKatalog upisuje propisani popis sredstava kao zadani
func (r *MtsRepository) upisiKatalog(ctx context.Context) error {
	sada := time.Now().UTC()
	var zapisi []zadaniZapis
	for _, v := range models.KatalogSredstava() {
		v.UpdatedAt = sada
		args, err := vrstaArgs(&v)
		if err != nil {
			return err
		}
		zapisi = append(zapisi, zadaniZapis{id: v.ID, sadrzaj: v, args: args})
	}
	return upisiZadano(ctx, r.db, r.rec, EntityMtsVrste, vrstaUpsert, zapisi)
}

// obliciUvedeni je dan od kojeg propisani popis nosi oblike box barijera
var obliciUvedeni = time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)

// trebaOblike javlja da je vrsta bez oblika zato što je upisana prije njih.
// Vrsta upisana poslije toga dana ostaje kakva je: u katalogu joj je
// isključeno da se vodi prazno i napunjeno.
func trebaOblike(v *models.VrstaSredstva) bool {
	return v != nil && len(v.Oblici) == 0 && v.UpdatedAt.Before(obliciUvedeni)
}

// osigurajOblike dopunjuje oblike vrstama koje su ih u propisanom popisu
// dobile poslije prvog sijanja (box barijere). Postojeći promet se ne mijenja,
// a u stanju se od tada čita kao prazno.
func (r *MtsRepository) osigurajOblike(ctx context.Context) error {
	for _, k := range models.KatalogSredstava() {
		if len(k.Oblici) == 0 {
			continue
		}
		v, err := r.GetVrsta(ctx, k.ID)
		if err != nil || !trebaOblike(v) {
			continue
		}
		v.Oblici = k.Oblici
		if err := r.SaveVrsta(ctx, v); err != nil {
			return err
		}
	}
	return nil
}

// ---- skladišta

// ListSkladista vraća skladišta sektora (prazan sektor: sva), po području pa nazivu
func (r *MtsRepository) ListSkladista(ctx context.Context, sektor string, areaID int, iUgasena bool) ([]models.Skladiste, error) {
	q := `SELECT ` + skladisteColumns + skladisteFrom + ` WHERE 1=1`
	var args []any
	if sektor != "" {
		q += ` AND s.sektor = ?`
		args = append(args, sektor)
	}
	if areaID > 0 {
		q += ` AND s.area_id = ?`
		args = append(args, areaID)
	}
	if !iUgasena {
		q += ` AND s.aktivno = 1`
	}
	q += ` ORDER BY s.sektor, s.area_id, s.centralno DESC, s.naziv COLLATE NOCASE`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Skladiste
	for rows.Next() {
		s, err := scanSkladiste(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	sloziSkladista(out)
	return out, rows.Err()
}

// GetSkladiste čita jedno skladište; nil kad ga nema
func (r *MtsRepository) GetSkladiste(ctx context.Context, id string) (*models.Skladiste, error) {
	s, err := scanSkladiste(r.db.QueryRowContext(ctx, `SELECT `+skladisteColumns+skladisteFrom+` WHERE s.id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveSkladiste upisuje skladište i bilježi verziju
func (r *MtsRepository) SaveSkladiste(ctx context.Context, s *models.Skladiste) error {
	now := time.Now().UTC()
	if s.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		s.ID = id.String()
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, skladisteUpsert, skladisteArgs(s)...); err != nil {
		return fmt.Errorf("upis skladišta: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityMtsSkladista, s.ID, s); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- promet

// SavePromet upisuje retke prometa u jednom zahvatu i bilježi svaki
func (r *MtsRepository) SavePromet(ctx context.Context, redci []models.Promet) error {
	if len(redci) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	return tx.Commit()
}

// NaPutuManje javlja da dolazak pošiljke nije upisan jer je od nje na putu
// ostalo manje nego se upisuje: netko ju je u međuvremenu zaprimio ili
// otpisao manjak. Tko i Kad su iz zadnjeg upisanog dolaska, a Otpis kaže je
// li to bio manjak pri prijevozu; Kad je prazan kad dolaska nema.
type NaPutuManje struct {
	Ostalo float64
	Tko    string
	Kad    time.Time
	Otpis  bool
}

func (e *NaPutuManje) Error() string {
	return fmt.Sprintf("od pošiljke je na putu ostalo %g, manje nego se upisuje", e.Ostalo)
}

// posiljkaPotezaSQL zbraja poslano na put i dosad zaprimljeno u potezu,
// istim pravilom kao ListPosiljke (zaprimljenoSQL)
const posiljkaPotezaSQL = `SELECT
	COALESCE(SUM(CASE WHEN kolicina < 0 AND (prema_skladiste_id <> '' OR prema_area_id > 0) THEN -kolicina END), 0),
	COALESCE(SUM(CASE WHEN kolicina > 0 THEN kolicina END), 0)
	FROM mts_promet WHERE veza_id = ?`

// zadnjiDolazakSQL čita tko je i kad zadnji upisao dolazak u potezu i je li
// uz njega otpisan manjak (otpis ima isto vrijeme upisa)
const zadnjiDolazakSQL = `SELECT z.user_name, z.created_at, EXISTS (SELECT 1 FROM mts_promet o
		WHERE o.veza_id = z.veza_id AND o.kolicina < 0 AND o.vrsta = ? AND o.created_at = z.created_at)
	FROM mts_promet z WHERE z.veza_id = ? AND z.kolicina > 0 ORDER BY z.created_at DESC LIMIT 1`

// SaveDolazak upisuje dolazak pošiljke na odredište (zaprimanje ili manjak
// pri prijevozu) kao SavePromet, ali u istoj transakciji prvo zbroji koliko
// je pošiljke već zaprimljeno. Kad bi s ovim redcima zaprimljeno prešlo
// poslano, ne upiše ništa i vrati *NaPutuManje: dva preklopljena zahtjeva
// pročitaju istu pošiljku, a upisati smije samo prvi. Svi redci su iz iste
// pošiljke (isti VezaID).
func (r *MtsRepository) SaveDolazak(ctx context.Context, redci []models.Promet) error {
	if len(redci) == 0 {
		return nil
	}
	veza := redci[0].VezaID
	var stize float64
	for _, p := range redci {
		if veza == "" || p.VezaID != veza {
			return errors.New("dolazak se upisuje samo za jednu pošiljku")
		}
		stize += max(p.Kolicina, 0)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var poslano, zaprimljeno float64
	if err := tx.QueryRowContext(ctx, posiljkaPotezaSQL, veza).Scan(&poslano, &zaprimljeno); err != nil {
		return err
	}
	if zaprimljeno+stize > poslano+1e-9 {
		return zadnjiDolazak(ctx, tx, veza, poslano-zaprimljeno)
	}
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	return tx.Commit()
}

// zadnjiDolazak slaže grešku NaPutuManje: koliko je pošiljke ostalo na putu
// i tko je zadnji upisao njezin dolazak
func zadnjiDolazak(ctx context.Context, tx *sql.Tx, veza string, ostalo float64) error {
	e := &NaPutuManje{Ostalo: max(ostalo, 0)}
	if e.Ostalo < 1e-9 {
		e.Ostalo = 0
	}
	err := tx.QueryRowContext(ctx, zadnjiDolazakSQL, models.PrometOtpis, veza).Scan(&e.Tko, &e.Kad, &e.Otpis)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return e
}

// upisiPromet upisuje retke prometa u transakciju i bilježi svaki
func (r *MtsRepository) upisiPromet(ctx context.Context, tx *sql.Tx, redci []models.Promet) error {
	now := time.Now().UTC()
	for i := range redci {
		p := &redci[i]
		if p.ID == "" {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			p.ID = id.String()
		}
		if p.CreatedAt.IsZero() {
			p.CreatedAt = now
		}
		p.UpdatedAt = now
		if _, err := tx.ExecContext(ctx, prometUpsert, prometArgs(p)...); err != nil {
			return fmt.Errorf("upis prometa: %w", err)
		}
		if _, err := r.rec.Record(ctx, tx, EntityMtsPromet, p.ID, p); err != nil {
			return err
		}
	}
	return nil
}

// izvorPotezaSQL traži izlaz poteza po indeksu veze, bez spajanja tablica
// (prvo slanje na put, ako ga potez ima, a ne otpis manjka istog poteza)
const izvorPotezaSQL = `SELECT sektor, skladiste_id, prema_skladiste_id <> '' OR prema_area_id > 0 AS na_put FROM mts_promet
	WHERE veza_id = ? AND kolicina < 0 ORDER BY na_put DESC LIMIT 1`

// IzvorPoteza vraća sektor i skladište retka koji u potezu skida (izlaz
// prijenosa) i je li to slanje na put; prazno kad potez nema izlaza ili ga
// ovaj čvor nema. Zid događanja ga zove za svaki ulaz poteza koji pročita.
func (r *MtsRepository) IzvorPoteza(ctx context.Context, veza string) (sektor, skladisteID string, naPut bool, err error) {
	err = r.db.QueryRowContext(ctx, izvorPotezaSQL, veza).Scan(&sektor, &skladisteID, &naPut)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return sektor, skladisteID, naPut, err
}

// FiltarPosiljki sužava robu na putu; prazna polja ne sužavaju
type FiltarPosiljki struct {
	VezaID           string     // jedna pošiljka
	SkladisteID      string     // poslano iz skladišta
	PremaSkladisteID string     // stiže u skladište
	PremaAreaID      int        // stiže na teren u branjeno područje
	Sektor           string     // poslao ili prima sektor
	NaDan            *time.Time // stanje na putu na zadani dan (u našem vremenu)
}

// zaprimljenoSQL zbraja retke s plusom istog poteza: zaprimanja i manjak pri prijevozu
const zaprimljenoSQL = `COALESCE((SELECT SUM(z.kolicina) FROM mts_promet z WHERE z.veza_id = p.veza_id AND z.veza_id <> '' AND z.kolicina > 0), 0)`

// zaprimljenoDoDanaSQL zbraja zaprimanja i manjak upisane zaključno sa zadanim danom
const zaprimljenoDoDanaSQL = `COALESCE((SELECT SUM(z.kolicina) FROM mts_promet z WHERE z.veza_id = p.veza_id AND z.veza_id <> '' AND z.kolicina > 0 AND z.datum <= ?), 0)`

// naOdredistuSQL je zaprimljeno bez otpisanog manjka: koliko je pošiljka
// donijela u stanje odredišta. Kad manjak otpišu dva računala, zaprimljenoSQL
// je veći od poslanog, a u stanju je sve u redu.
const naOdredistuSQL = `COALESCE((SELECT SUM(z.kolicina) FROM mts_promet z WHERE z.veza_id = p.veza_id AND z.veza_id <> ''
	AND (z.kolicina > 0 OR z.vrsta = '` + models.PrometOtpis + `')), 0)`

// ListPosiljke vraća robu na putu: slanja kojima nije sve zaprimljeno, najstarija prva.
// Uz NaDan vraća robu poslanu najkasnije tog dana koja je zaprimljena poslije ili još ne.
func (r *MtsRepository) ListPosiljke(ctx context.Context, f FiltarPosiljki) ([]models.Posiljka, error) {
	if f.NaDan != nil {
		dan := dayKey(*f.NaDan)
		return r.posiljke(ctx, f, zaprimljenoDoDanaSQL, `p.datum <= ? AND -p.kolicina - `+zaprimljenoDoDanaSQL+` > 1e-9`, dan, dan, dan)
	}
	return r.posiljke(ctx, f, zaprimljenoSQL, `-p.kolicina - `+zaprimljenoSQL+` > 1e-9`)
}

// ListViskovi vraća pošiljke kojima je na odredištu zaprimljeno više nego što
// je poslano: istu su pošiljku prije razmjene zaprimila dva računala. Na putu
// ih više nema, pa ih ListPosiljke ne vraća. Ostaju na popisu i poslije
// ispravka stanja: otpis i inventura ne kažu na koju se pošiljku odnose.
func (r *MtsRepository) ListViskovi(ctx context.Context, f FiltarPosiljki) ([]models.Posiljka, error) {
	return r.posiljke(ctx, f, naOdredistuSQL, naOdredistuSQL+` + p.kolicina > 1e-9`)
}

// posiljkeUvjeti dodaje uvjete filtra iza osnovnog WHERE izraza
func posiljkeUvjeti(f FiltarPosiljki, args []any) (string, []any) {
	var q string
	for _, u := range []struct {
		sql        string
		vrijednost any
		ima        bool
	}{
		{` AND p.veza_id = ?`, f.VezaID, f.VezaID != ""},
		{` AND p.skladiste_id = ?`, f.SkladisteID, f.SkladisteID != ""},
		{` AND p.prema_skladiste_id = ?`, f.PremaSkladisteID, f.PremaSkladisteID != ""},
		{` AND p.prema_area_id = ?`, f.PremaAreaID, f.PremaAreaID > 0},
	} {
		if u.ima {
			q += u.sql
			args = append(args, u.vrijednost)
		}
	}
	if f.Sektor != "" {
		q += ` AND (p.sektor = ? OR ps.sektor = ?)`
		args = append(args, f.Sektor, f.Sektor)
	}
	return q, args
}

// posiljke čita slanja na put koja ispunjavaju uvjet, uz zaprimljeno po zadanom izrazu
func (r *MtsRepository) posiljke(ctx context.Context, f FiltarPosiljki, zaprimljeno, uvjet string, pocetniArgs ...any) ([]models.Posiljka, error) {
	q := `SELECT ` + prometColumns + `, ` + zaprimljeno + `, COALESCE(ps.sektor, p.sektor), ` + oblikPrometaSQL + prometFrom +
		` WHERE p.kolicina < 0 AND (p.prema_skladiste_id <> '' OR p.prema_area_id > 0) AND ` + uvjet
	dodatno, args := posiljkeUvjeti(f, pocetniArgs)
	q += dodatno + ` ORDER BY p.datum, p.created_at`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Posiljka
	for rows.Next() {
		var po models.Posiljka
		var oblik string
		var err error
		if po.Slanje, err = scanPromet(rows, &po.Zaprimljeno, &po.PremaSektor, &oblik); err != nil {
			return nil, err
		}
		po.ZapisanOblik, po.Slanje.Oblik = po.Slanje.Oblik, oblik
		out = append(out, po)
	}
	return out, rows.Err()
}

// FiltarPrometa sužava knjigu prometa; prazna polja ne sužavaju
type FiltarPrometa struct {
	SkladisteID string
	Sektor      string
	VrstaID     string
	JournalID   string
	VezaID      string
	Zahvat      string   // vrsta prometa (Promet*)
	Veze        []string // redci ovih poteza
	Od, Do      *time.Time
	Limit       int
	// Zahvata ograničava knjigu na toliko najnovijih zahvata; redci jednog
	// upisa (odakle i kamo, punjenje) idu zajedno, pa se par ne raspolovi
	Zahvata int
}

// kljucZahvataSQL povezuje retke jednog upisa: isti potez, isto vrijeme
// upisa. Zaprimanje robe na putu je zaseban upis istog poteza.
const kljucZahvataSQL = `CASE WHEN p.veza_id = '' THEN p.id ELSE p.veza_id || '|' || p.created_at END`

// uvjetiPrometa su uvjeti filtra iza WHERE 1=1, s argumentima
func uvjetiPrometa(f FiltarPrometa) (string, []any) {
	var q string
	var args []any
	for _, u := range []struct {
		sql string
		v   string
	}{
		{` AND p.skladiste_id = ?`, f.SkladisteID},
		{` AND p.sektor = ?`, f.Sektor},
		{` AND p.vrsta_id = ?`, f.VrstaID},
		{` AND p.journal_id = ?`, f.JournalID},
		{` AND p.veza_id = ?`, f.VezaID},
		{` AND p.vrsta = ?`, f.Zahvat},
	} {
		if u.v != "" {
			q += u.sql
			args = append(args, u.v)
		}
	}
	if len(f.Veze) > 0 {
		q += ` AND p.veza_id IN (?` + strings.Repeat(`, ?`, len(f.Veze)-1) + `)`
		for _, v := range f.Veze {
			args = append(args, v)
		}
	}
	if f.Od != nil {
		q += ` AND p.datum >= ?`
		args = append(args, dayKey(*f.Od))
	}
	if f.Do != nil {
		q += ` AND p.datum <= ?`
		args = append(args, dayKey(*f.Do))
	}
	return q, args
}

// ListPromet vraća knjigu prometa, najnoviji prvi; u istom upisu prvo
// odakle (minus), pa kamo
func (r *MtsRepository) ListPromet(ctx context.Context, f FiltarPrometa) ([]models.Promet, error) {
	uvjeti, args := uvjetiPrometa(f)
	q := `SELECT ` + prometColumns + prometFrom + ` WHERE 1=1` + uvjeti
	if f.Zahvata > 0 {
		q += ` AND ` + kljucZahvataSQL + ` IN (SELECT ` + kljucZahvataSQL + ` FROM mts_promet p WHERE 1=1` + uvjeti +
			fmt.Sprintf(` GROUP BY 1 ORDER BY MAX(p.datum) DESC, MAX(p.created_at) DESC LIMIT %d)`, f.Zahvata)
		args = append(args, args...)
	}
	q += ` ORDER BY p.datum DESC, p.created_at DESC, p.veza_id, p.kolicina`
	if f.Limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, f.Limit)
	}
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Promet
	for rows.Next() {
		p, err := scanPromet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// BrojZahvata broji zahvate u knjizi po filtru; redci jednog upisa su
// jedan zahvat
func (r *MtsRepository) BrojZahvata(ctx context.Context, f FiltarPrometa) (int, error) {
	uvjeti, args := uvjetiPrometa(f)
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT `+kljucZahvataSQL+`) FROM mts_promet p WHERE 1=1`+uvjeti, args...).Scan(&n)
	return n, err
}

// Stanje zbraja promet po skladištima: koliko čega i u kojem obliku stoji.
// Oblik je onaj u kojem se vrsta sada vodi, i ovdje i na terenu i na putu.
// Prazno skladište i prazan sektor znače sva skladišta. Datum sužava zbroj
// na stanje toga dana, kako ga knjiga pokazuje.
func (r *MtsRepository) Stanje(ctx context.Context, skladisteID, sektor string, naDan *time.Time) ([]models.Stanje, error) {
	return stanjeSkladista(ctx, r.db, skladisteID, sektor, naDan, "")
}

// StanjeZaPopis je stanje skladišta na dan inventure bez usklađenja koja je
// ona sama upisala. Ima ih i nacrt kad je inventura zaključena na jednom
// računalu, a na drugom poslije toga spremljena kao nacrt. Razlika se uvijek
// računa od stanja bez njih, jer ih novo zaključenje zamjenjuje.
func (r *MtsRepository) StanjeZaPopis(ctx context.Context, p *models.Popis) ([]models.Stanje, error) {
	return stanjeSkladista(ctx, r.db, p.SkladisteID, "", &p.Dan, p.ID)
}

// stanjeSkladista je Stanje iz baze ili iz transakcije, bez usklađenja
// inventure bezPopisa kad je zadana
func stanjeSkladista(ctx context.Context, u upitnik, skladisteID, sektor string, naDan *time.Time, bezPopisa string) ([]models.Stanje, error) {
	q := `SELECT p.skladiste_id, p.vrsta_id, ` + oblikPrometaSQL + `, SUM(p.kolicina)` + prometFrom + ` WHERE p.skladiste_id <> ''`
	var args []any
	if skladisteID != "" {
		q += ` AND p.skladiste_id = ?`
		args = append(args, skladisteID)
	}
	if sektor != "" {
		q += ` AND s.sektor = ?`
		args = append(args, sektor)
	}
	if naDan != nil {
		q += ` AND p.datum <= ?`
		args = append(args, dayKey(*naDan))
	}
	if bezPopisa != "" {
		q += ` AND NOT (p.popis_id = ? AND p.vrsta = ?)`
		args = append(args, bezPopisa, models.PrometPopis)
	}
	q += ` GROUP BY p.skladiste_id, p.vrsta_id, ` + oblikPrometaSQL
	rows, err := u.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Stanje
	for rows.Next() {
		var s models.Stanje
		if err := rows.Scan(&s.SkladisteID, &s.VrstaID, &s.Oblik, &s.Kolicina); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StanjeNaTerenu zbraja što je izdano a nije vraćeno ni ugrađeno, po
// dionicama; obrana i sektor sužavaju, prazno znači sve
func (r *MtsRepository) StanjeNaTerenu(ctx context.Context, journalID, sektor string) ([]models.Stanje, error) {
	q := `SELECT p.area_id, p.section_code, p.structure_id, p.mjesto, COALESCE(a.name, ''), COALESCE(st.name, ''), p.vrsta_id, ` + oblikPrometaSQL + `, SUM(p.kolicina)` +
		prometFrom + ` WHERE p.skladiste_id = ''`
	var args []any
	if journalID != "" {
		q += ` AND p.journal_id = ?`
		args = append(args, journalID)
	}
	if sektor != "" {
		q += ` AND p.sektor = ?`
		args = append(args, sektor)
	}
	q += ` GROUP BY p.area_id, p.section_code, p.structure_id, p.mjesto, p.vrsta_id, ` + oblikPrometaSQL + ` ORDER BY p.area_id, p.section_code, p.structure_id, p.mjesto`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Stanje
	for rows.Next() {
		var s models.Stanje
		if err := rows.Scan(&s.AreaID, &s.SectionCode, &s.StructureID, &s.Mjesto, &s.AreaName, &s.StructureName, &s.VrstaID, &s.Oblik, &s.Kolicina); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StanjeNaTerenuPoObranama je stanje na terenu razdijeljeno po obranama:
// isto mjesto, vrsta i oblik imaju po redak za svaku obranu uz koju je roba
// izdana, s obranom u JournalID; prazna obrana je roba izdana bez obrane.
// Sektor sužava, prazno znači sve.
func (r *MtsRepository) StanjeNaTerenuPoObranama(ctx context.Context, sektor string) ([]models.Stanje, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.area_id, p.section_code, p.structure_id, p.mjesto, p.vrsta_id, `+oblikPrometaSQL+`, p.journal_id, SUM(p.kolicina)
		FROM mts_promet p LEFT JOIN mts_vrste v ON v.id = p.vrsta_id WHERE p.skladiste_id = '' AND (? = '' OR p.sektor = ?)
		GROUP BY p.area_id, p.section_code, p.structure_id, p.mjesto, p.vrsta_id, `+oblikPrometaSQL+`, p.journal_id`, sektor, sektor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Stanje
	for rows.Next() {
		var s models.Stanje
		if err := rows.Scan(&s.AreaID, &s.SectionCode, &s.StructureID, &s.Mjesto, &s.VrstaID, &s.Oblik, &s.JournalID, &s.Kolicina); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// osigurajPodrucjaTerena dopisuje branjeno područje retcima na terenu koji
// ga nemaju, a imaju dionicu — iz doba kad je mjesto bilo samo dionica
func (r *MtsRepository) osigurajPodrucjaTerena(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `SELECT p.id, s.area_id FROM mts_promet p JOIN sections s ON s.code = p.section_code
		WHERE p.skladiste_id = '' AND p.area_id = 0 AND p.section_code <> ''`)
	if err != nil {
		return err
	}
	type par struct {
		id   string
		area int
	}
	var parovi []par
	for rows.Next() {
		var x par
		if err := rows.Scan(&x.id, &x.area); err != nil {
			rows.Close()
			return err
		}
		parovi = append(parovi, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range parovi {
		p, err := scanPromet(r.db.QueryRowContext(ctx, `SELECT `+prometColumns+prometFrom+` WHERE p.id = ?`, x.id))
		if err != nil {
			return err
		}
		p.AreaID = x.area
		if err := r.SavePromet(ctx, []models.Promet{p}); err != nil {
			return err
		}
	}
	return nil
}

// ---- godišnji popis

// SavePopis upisuje popis i bilježi verziju
func (r *MtsRepository) SavePopis(ctx context.Context, p *models.Popis) error {
	now := time.Now().UTC()
	if p.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		p.ID = id.String()
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiPopis(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiPopis upisuje popis na površinu i bilježi verziju, u zadanoj
// transakciji; popis već ima identitet
func (r *MtsRepository) upisiPopis(ctx context.Context, tx *sql.Tx, p *models.Popis) error {
	p.UpdatedAt = time.Now().UTC()
	args, err := popisArgs(p)
	if err != nil {
		return fmt.Errorf("popis %s: %w", p.ID, err)
	}
	if _, err := tx.ExecContext(ctx, popisUpsert, args...); err != nil {
		return fmt.Errorf("upis popisa: %w", err)
	}
	_, err = r.rec.Record(ctx, tx, EntityMtsPopisi, p.ID, p)
	return err
}

// GetPopis čita popis; nil kad ga nema
func (r *MtsRepository) GetPopis(ctx context.Context, id string) (*models.Popis, error) {
	p, err := scanPopis(r.db.QueryRowContext(ctx, `SELECT `+popisColumns+popisFrom+` WHERE p.id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// PopisZaDan čita popis skladišta na dan; nil kad ga nema
func (r *MtsRepository) PopisZaDan(ctx context.Context, skladisteID string, dan time.Time) (*models.Popis, error) {
	p, err := scanPopis(r.db.QueryRowContext(ctx, `SELECT `+popisColumns+popisFrom+` WHERE p.skladiste_id = ? AND p.dan = ?`, skladisteID, dayKey(dan)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// ListPopisi vraća popise, najnoviji dan prvi; filtri su sektor, skladište i godina
func (r *MtsRepository) ListPopisi(ctx context.Context, sektor, skladisteID string, godina int) ([]models.Popis, error) {
	q := `SELECT ` + popisColumns + popisFrom + ` WHERE 1=1`
	var args []any
	if sektor != "" {
		q += ` AND p.sektor = ?`
		args = append(args, sektor)
	}
	if skladisteID != "" {
		q += ` AND p.skladiste_id = ?`
		args = append(args, skladisteID)
	}
	if godina > 0 {
		q += ` AND p.godina = ?`
		args = append(args, godina)
	}
	q += ` ORDER BY p.dan DESC, p.skladiste_id`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Popis
	for rows.Next() {
		p, err := scanPopis(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// BrojSkladista broji skladišta, za razdjelnicu
func (r *MtsRepository) BrojSkladista(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM mts_skladista WHERE aktivno = 1`).Scan(&n)
	return n, err
}

// UpotrebaVrste javlja koliko redaka prometa i koliko popisa s upisanom
// količinom pokazuje na vrstu — što se od toga našlo, vrsta se ne briše
func (r *MtsRepository) UpotrebaVrste(ctx context.Context, vrstaID string) (prometa, popisa int, err error) {
	if err = r.db.QueryRowContext(ctx, `SELECT count(*) FROM mts_promet WHERE vrsta_id = ?`, vrstaID).Scan(&prometa); err != nil {
		return 0, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT stavke FROM mts_popisi WHERE stavke LIKE ?`, `%"vrsta_id":"`+vrstaID+`"%`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return 0, 0, err
		}
		var stavke []models.PopisnaStavka
		if json.Unmarshal([]byte(s), &stavke) != nil {
			continue
		}
		for _, st := range stavke {
			if st.VrstaID == vrstaID && (st.Utvrdjeno != 0 || st.Potrebno != 0 || st.Knjizno != 0) {
				popisa++
				break
			}
		}
	}
	return prometa, popisa, rows.Err()
}

// ArhivirajVrstu miče vrstu iz kataloga; u knjizi verzija ostaje arhivirana
func (r *MtsRepository) ArhivirajVrstu(ctx context.Context, v *models.VrstaSredstva) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM mts_vrste WHERE id = ?`, v.ID); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityMtsVrste, v.ID, v); err != nil {
		return err
	}
	return tx.Commit()
}

// ArhivirajPromet miče retke prometa s površine; u knjizi verzija ostaju
// arhivirani. Za uvoz koji zamjenjuje probne upise, ne za svakodnevni rad —
// promet se inače ne briše nego ispravlja novim retkom.
func (r *MtsRepository) ArhivirajPromet(ctx context.Context, redci []models.Promet) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.arhivirajRetke(ctx, tx, redci); err != nil {
		return err
	}
	return tx.Commit()
}

// arhivirajRetke miče retke prometa s površine i bilježi spomenik svakome,
// u zadanoj transakciji
func (r *MtsRepository) arhivirajRetke(ctx context.Context, tx *sql.Tx, redci []models.Promet) error {
	for i := range redci {
		if _, err := tx.ExecContext(ctx, `DELETE FROM mts_promet WHERE id = ?`, redci[i].ID); err != nil {
			return fmt.Errorf("brisanje retka prometa %s: %w", redci[i].ID, err)
		}
		if _, err := r.rec.Archive(ctx, tx, EntityMtsPromet, redci[i].ID, &redci[i]); err != nil {
			return err
		}
	}
	return nil
}

// ArhivirajPopis miče popis s površine; u knjizi verzija ostaje arhiviran.
// Za nacrt koji nikad nije trebao nastati; zaključeni popis se ne miče,
// jer su njegova usklađenja već u prometu.
func (r *MtsRepository) ArhivirajPopis(ctx context.Context, p *models.Popis) error {
	if p.Zakljucen() {
		return fmt.Errorf("zaključeni popis se ne miče")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM mts_popisi WHERE id = ?`, p.ID); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityMtsPopisi, p.ID, p); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- potrebe za nabavom

// EntityMtsPotrebe je naziv entiteta potreba u knjizi verzija
const EntityMtsPotrebe = "mts_potrebe"

const potrebaUpsert = `INSERT INTO mts_potrebe (id, skladiste_id, godina, vrsta_id, kolicina, napomena, user_name, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET skladiste_id = excluded.skladiste_id, godina = excluded.godina, vrsta_id = excluded.vrsta_id,
		kolicina = excluded.kolicina, napomena = excluded.napomena, user_name = excluded.user_name, updated_at = excluded.updated_at`

func potrebaArgs(p *models.Potreba) []any {
	return []any{p.ID, p.SkladisteID, p.Godina, p.VrstaID, p.Kolicina, p.Napomena, p.UserName, p.UpdatedAt.UTC()}
}

// Potrebe vraća potrebe po filtru: sektor (preko skladišta), skladište, godina; prazno ne sužava
func (r *MtsRepository) Potrebe(ctx context.Context, sektor, skladisteID string, godina int) ([]models.Potreba, error) {
	q := `SELECT p.id, p.skladiste_id, p.godina, p.vrsta_id, p.kolicina, p.napomena, p.user_name, p.updated_at
		FROM mts_potrebe p LEFT JOIN mts_skladista s ON s.id = p.skladiste_id WHERE 1=1`
	var args []any
	if sektor != "" {
		q += ` AND s.sektor = ?`
		args = append(args, sektor)
	}
	if skladisteID != "" {
		q += ` AND p.skladiste_id = ?`
		args = append(args, skladisteID)
	}
	if godina > 0 {
		q += ` AND p.godina = ?`
		args = append(args, godina)
	}
	rows, err := r.db.QueryContext(ctx, q+` ORDER BY p.godina DESC, p.skladiste_id, p.vrsta_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Potreba
	for rows.Next() {
		var p models.Potreba
		if err := rows.Scan(&p.ID, &p.SkladisteID, &p.Godina, &p.VrstaID, &p.Kolicina, &p.Napomena, &p.UserName, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePotrebe upisuje potrebe i bilježi svaku
func (r *MtsRepository) SavePotrebe(ctx context.Context, potrebe []models.Potreba) error {
	if len(potrebe) == 0 {
		return nil
	}
	now := time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range potrebe {
		p := &potrebe[i]
		p.ID = models.PotrebaID(p.SkladisteID, p.Godina, p.VrstaID)
		p.UpdatedAt = now
		if _, err := tx.ExecContext(ctx, potrebaUpsert, potrebaArgs(p)...); err != nil {
			return fmt.Errorf("upis potrebe: %w", err)
		}
		if _, err := r.rec.Record(ctx, tx, EntityMtsPotrebe, p.ID, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// osigurajPotrebeIzInventura prenosi potrebe koje su ranije stajale u
// stavkama inventure u zasebnu evidenciju, jednom: skladištu koje za tu
// godinu još nema nijednu potrebu
func (r *MtsRepository) osigurajPotrebeIzInventura(ctx context.Context) error {
	popisi, err := r.ListPopisi(ctx, "", "", 0)
	if err != nil {
		return err
	}
	for _, p := range popisi {
		godina := models.GodinaPotreba(p.Dan)
		var potrebe []models.Potreba
		zbroj := map[string]float64{}
		for _, st := range p.Stavke {
			if st.Potrebno != 0 {
				zbroj[st.VrstaID] += st.Potrebno
			}
		}
		if len(zbroj) == 0 {
			continue
		}
		if vec, err := r.Potrebe(ctx, "", p.SkladisteID, godina); err != nil {
			return err
		} else if len(vec) > 0 {
			continue
		}
		for vrsta, k := range zbroj {
			potrebe = append(potrebe, models.Potreba{SkladisteID: p.SkladisteID, Godina: godina, VrstaID: vrsta, Kolicina: k,
				Napomena: "iz inventure na dan " + p.Dan.Format("02.01.2006."), UserName: p.Izradio})
		}
		if err := r.SavePotrebe(ctx, potrebe); err != nil {
			return err
		}
	}
	return nil
}
