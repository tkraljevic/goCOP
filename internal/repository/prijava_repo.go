package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// EntityPrijave su prijave i obavijesti s terena u knjizi verzija
const EntityPrijave = "prijave"

// EntityPrijaveIzvornici su potpisani PDF-ovi prijava; nose slike, pa putuju
// umjesto izvornih fotografija
const EntityPrijaveIzvornici = "prijave_izvornici"

const prijavaColumns = `id, user_id, ime, sektor, area_id, broj, godina, vrsta, naslov, opis, datum, status, podaci, objavljeno_at, created_at, updated_at`

const prijavaUpsert = `INSERT INTO prijave (` + prijavaColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET user_id = excluded.user_id, ime = excluded.ime, sektor = excluded.sektor, area_id = excluded.area_id,
	broj = excluded.broj, godina = excluded.godina, vrsta = excluded.vrsta, naslov = excluded.naslov, opis = excluded.opis, datum = excluded.datum,
	status = excluded.status, podaci = excluded.podaci, objavljeno_at = excluded.objavljeno_at, updated_at = excluded.updated_at`

const prijavaIzvornikUpsert = `INSERT INTO prijave_izvornici (prijava_id, otisak, bajtova, vrsta, sazetak, updated_at) VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT(prijava_id) DO UPDATE SET otisak = excluded.otisak, bajtova = excluded.bajtova, vrsta = excluded.vrsta,
		sazetak = excluded.sazetak, updated_at = excluded.updated_at`

// prijavaArhivirana je stanje kojim je starije izdanje pisalo riješenu
// prijavu. Zapis s takvog računala u knjizi ostaje kakav je stigao, pa ga
// čitanje i filtar po stanju razumiju kao riješenu (scanPrijava, List).
const prijavaArhivirana = "ARHIVIRANA"

// podaciPrijave su polja koja se ne pretražuju, spremljena kao JSON
type podaciPrijave struct {
	VodotokCode    string                `json:"vodotok_code,omitempty"`
	Vodotok        string                `json:"vodotok,omitempty"`
	DionicaCode    string                `json:"dionica_code,omitempty"`
	ObjektID       string                `json:"objekt_id,omitempty"`
	Objekt         string                `json:"objekt,omitempty"`
	Latitude       *float64              `json:"latitude,omitempty"`
	Longitude      *float64              `json:"longitude,omitempty"`
	Stacionaza     string                `json:"stacionaza,omitempty"`
	Element        string                `json:"element,omitempty"`
	Vaznost        string                `json:"vaznost,omitempty"`
	Klasa          string                `json:"klasa,omitempty"`
	Urbroj         string                `json:"urbroj,omitempty"`
	PrimljenoAt    *time.Time            `json:"primljeno_at,omitempty"`
	Rekonstrukcija bool                  `json:"rekonstrukcija,omitempty"`
	Izvor          string                `json:"izvor,omitempty"`
	Sken           string                `json:"sken,omitempty"`
	Slike          []models.SlikaPrijave `json:"slike,omitempty"`
	ListID         string                `json:"list_id,omitempty"`
	ListBroj       int                   `json:"list_broj,omitempty"`
	RijesioID      string                `json:"rijesio_id,omitempty"`
	Rijesio        string                `json:"rijesio,omitempty"`
	RijesenoAt     *time.Time            `json:"rijeseno_at,omitempty"`
	Cvor           string                `json:"cvor,omitempty"`
}

func prijavaArgs(p *models.PrijavaSTerena) []any {
	pod, _ := json.Marshal(podaciPrijave{VodotokCode: p.VodotokCode, Vodotok: p.Vodotok, DionicaCode: p.DionicaCode, ObjektID: p.ObjektID, Objekt: p.Objekt,
		Latitude: p.Latitude, Longitude: p.Longitude, Stacionaza: p.Stacionaza, Element: p.Element, Vaznost: p.Vaznost,
		Klasa: p.Klasa, Urbroj: p.Urbroj, PrimljenoAt: p.PrimljenoAt, Rekonstrukcija: p.Rekonstrukcija, Izvor: p.Izvor, Sken: p.Sken, Slike: p.Slike, ListID: p.ListID, ListBroj: p.ListBroj,
		RijesioID: p.RijesioID, Rijesio: p.Rijesio, RijesenoAt: p.RijesenoAt, Cvor: p.Cvor})
	var objavljeno any
	if p.ObjavljenoAt != nil {
		objavljeno = p.ObjavljenoAt.UTC()
	}
	return []any{p.ID, p.UserID, p.Ime, p.Sektor, p.AreaID, p.Broj, p.Godina, p.Vrsta, p.Naslov, p.Opis, p.Datum.In(models.Zagreb).Format("2006-01-02"),
		p.Status, string(pod), objavljeno, p.CreatedAt.UTC(), p.UpdatedAt.UTC()}
}

func scanPrijava(row rowScanner) (*models.PrijavaSTerena, error) {
	var p models.PrijavaSTerena
	var datum, pod string
	var objavljeno sql.NullTime
	if err := row.Scan(&p.ID, &p.UserID, &p.Ime, &p.Sektor, &p.AreaID, &p.Broj, &p.Godina, &p.Vrsta, &p.Naslov, &p.Opis, &datum, &p.Status, &pod, &objavljeno, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Datum, _ = time.ParseInLocation("2006-01-02", datum, models.Zagreb)
	if objavljeno.Valid {
		t := objavljeno.Time
		p.ObjavljenoAt = &t
	}
	var x podaciPrijave
	citajDio(&p.Necitljivo, pod, "mjesto, fotografije i urudžba", &x)
	p.VodotokCode, p.Vodotok, p.DionicaCode, p.ObjektID, p.Objekt = x.VodotokCode, x.Vodotok, x.DionicaCode, x.ObjektID, x.Objekt
	p.Latitude, p.Longitude, p.Stacionaza, p.Slike = x.Latitude, x.Longitude, x.Stacionaza, x.Slike
	p.Element, p.Vaznost, p.Klasa, p.Urbroj, p.PrimljenoAt = x.Element, x.Vaznost, x.Klasa, x.Urbroj, x.PrimljenoAt
	p.Rekonstrukcija, p.Izvor, p.Sken = x.Rekonstrukcija, x.Izvor, x.Sken
	p.ListID, p.ListBroj, p.RijesioID, p.Rijesio, p.RijesenoAt, p.Cvor = x.ListID, x.ListBroj, x.RijesioID, x.Rijesio, x.RijesenoAt, x.Cvor
	if p.Status == prijavaArhivirana {
		p.Status = models.PrijavaRijesena
	}
	return &p, nil
}

// PrijavaRepository čuva prijave s terena, njihove slike i izvornike
type PrijavaRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

// prijavaChannel je kanal prijave: vrsta, područje i godina događaja, kao
// kod dnevnika; čvor prima prijave samo za područja i godine koje prati
func prijavaChannel(p *models.PrijavaSTerena) string {
	g := p.Godina
	if g == 0 {
		g = p.Datum.In(models.Zagreb).Year()
	}
	return ledger.ChannelFor(ledger.ChannelPrijave, p.AreaID, g)
}

// NewPrijavaRepository otvara repozitorij prijava
func NewPrijavaRepository(db *sql.DB, rec *ledger.Recorder) *PrijavaRepository {
	return &PrijavaRepository{db: db, rec: rec}
}

// smijeSeSpremiti odbija upis prijave kojoj se dio u bazi ne da pročitati
func (r *PrijavaRepository) smijeSeSpremiti(ctx context.Context, id string) error {
	p, err := scanPrijava(r.db.QueryRowContext(ctx, `SELECT `+prijavaColumns+` FROM prijave WHERE id = ?`, id))
	if err != nil {
		return smijeSePrepisati(nil, err, "prijave")
	}
	return smijeSePrepisati(p.Necitljivo, nil, "prijave")
}

// Nacrt je između čitanja i upisa promijenjen ili obrisan, odnosno objavljen,
// u drugoj kartici ili razmjenom; ništa se ne upisuje
var (
	ErrPrijavaIzmijenjena = errors.New("nacrt je u međuvremenu promijenjen")
	ErrPrijavaObjavljena  = errors.New("prijava je u međuvremenu objavljena i više se ne mijenja")
)

// vratiVrijemeIzmjene vraća prijavi vrijeme izmjene kad upis nije uspio, da se
// ponovljeni pokušaj usporedi s onim što je pročitano
func vratiVrijemeIzmjene(p *models.PrijavaSTerena, zateceno time.Time, err *error) {
	if *err != nil {
		p.UpdatedAt = zateceno
	}
}

// nacrtKakavJeProcitan odbija upis preko nacrta koji nije onakav kakav je
// pročitan u trenutku zateceno (nula: nov nacrt). Čita ga naredbom upisa koja
// ga ne mijenja, pa ga do kraja transakcije nitko drugi ne mijenja.
func nacrtKakavJeProcitan(ctx context.Context, tx *sql.Tx, id string, zateceno time.Time) error {
	var objavljena bool
	var izmijenjeno time.Time
	err := tx.QueryRowContext(ctx, `UPDATE prijave SET updated_at = updated_at WHERE id = ? RETURNING objavljeno_at IS NOT NULL, updated_at`, id).
		Scan(&objavljena, &izmijenjeno)
	if errors.Is(err, sql.ErrNoRows) && zateceno.IsZero() {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("čitanje prijave prije upisa: %w", err)
	}
	if objavljena {
		return ErrPrijavaObjavljena
	}
	if err != nil || !izmijenjeno.Equal(zateceno) {
		return ErrPrijavaIzmijenjena
	}
	return nil
}

// Save sprema prijavu, s verzijom u knjizi. Nacrt koji je poslije čitanja
// promijenjen ili objavljen ne prepisuje (nacrtKakavJeProcitan).
func (r *PrijavaRepository) Save(ctx context.Context, p *models.PrijavaSTerena) (err error) {
	if err := r.smijeSeSpremiti(ctx, p.ID); err != nil {
		return err
	}
	zateceno := p.UpdatedAt
	defer vratiVrijemeIzmjene(p, zateceno, &err)
	now := time.Now().UTC()
	if p.ID == "" {
		p.ID = uuid.Must(uuid.NewV7()).String()
	}
	if p.CreatedAt.IsZero() { // nova prijava s fotografijama oznaku ima i prije upisa
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisi(ctx, tx, p, zateceno); err != nil {
		return err
	}
	return tx.Commit()
}

// upisi upisuje prijavu i njezinu verziju u transakciji tx; zateceno je
// vrijeme izmjene s kojim je nacrt pročitan
func (r *PrijavaRepository) upisi(ctx context.Context, tx *sql.Tx, p *models.PrijavaSTerena, zateceno time.Time) error {
	if p.ObjavljenoAt != nil {
		return r.izmijeniObjavljenu(ctx, tx, p, nil)
	}
	if err := nacrtKakavJeProcitan(ctx, tx, p.ID, zateceno); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, prijavaUpsert, prijavaArgs(p)...); err != nil {
		return fmt.Errorf("upis prijave: %w", err)
	}
	_, err := r.rec.RecordIn(ctx, tx, prijavaChannel(p), EntityPrijave, p.ID, p)
	return err
}

// smijeSeObjaviti odbija objavu kad se zatečeni zapis ne da pročitati ili
// izvornik nije PDF
func (r *PrijavaRepository) smijeSeObjaviti(ctx context.Context, id string, pdf []byte) error {
	if err := r.smijeSeSpremiti(ctx, id); err != nil {
		return err
	}
	if len(pdf) < 8 || string(pdf[:4]) != "%PDF" {
		return fmt.Errorf("izvornik nije PDF")
	}
	return nil
}

// Objavi sprema objavljenu prijavu i njezin potpisani izvornik u jednoj
// transakciji: ili oboje, ili ništa. Nacrt promijenjen dok se izrađivao PDF
// ne objavljuje se (nacrtKakavJeProcitan): u PDF-u bi ostao stari tekst.
func (r *PrijavaRepository) Objavi(ctx context.Context, p *models.PrijavaSTerena, pdf []byte, sazetak string) (err error) {
	if err := r.smijeSeObjaviti(ctx, p.ID, pdf); err != nil {
		return err
	}
	zateceno := p.UpdatedAt
	defer vratiVrijemeIzmjene(p, zateceno, &err)
	now := time.Now().UTC()
	p.UpdatedAt = now
	// bajtovi prvo u spremište (po otisku, ponovljivo), pa glavna baza u
	// jednoj transakciji; ako ona ne prođe, sadržaj ostaje siroče koje
	// pospremanje počisti, a prijava nije napola objavljena
	iz, err := spremiPDF(ctx, EntityPrijave, p.ID, prijavaChannel(p), pdf, sazetak, now)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := nacrtKakavJeProcitan(ctx, tx, p.ID, zateceno); err != nil {
		return err
	}
	// Broj se provjerava u istoj naredbi kojom se prijava objavljuje.
	// Transakcija od čitanja nacrta drži bazu za upis, pa druga objava između
	// provjere i upisa ne može uzeti isti broj.
	res, err := tx.ExecContext(ctx, `UPDATE prijave SET broj = ?, godina = ?, status = ?, podaci = ?, objavljeno_at = ?, updated_at = ?
		WHERE id = ? AND objavljeno_at IS NULL AND NOT EXISTS (`+brojPrijaveZauzet+`)`,
		p.Broj, p.Godina, p.Status, prijavaArgs(p)[12], p.ObjavljenoAt.UTC(), now, p.ID,
		p.Sektor, p.Godina, p.Broj, p.ID)
	if err != nil {
		return fmt.Errorf("objava prijave: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return zastoNijeObjavljena(ctx, tx, p)
	}
	if _, err := r.rec.RecordIn(ctx, tx, prijavaChannel(p), EntityPrijave, p.ID, p); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, prijavaIzvornikUpsert, p.ID, iz.Otisak, iz.Bajtova, iz.Vrsta, sazetak, now); err != nil {
		return fmt.Errorf("upis izvornika: %w", err)
	}
	if _, err := r.rec.RecordIn(ctx, tx, prijavaChannel(p), EntityPrijaveIzvornici, p.ID, iz); err != nil {
		return err
	}
	return tx.Commit()
}

// izmijeniObjavljenu upisuje izmjenu objavljene prijave p, s verzijom u
// knjizi. Izmjena se tiče samo dijela mijenja; ostale dijelove uzima s
// površine, jer ih je netko mogao upisati otkad je prijava pročitana. Kad je
// površina spojena iz izmjena s dva računala, a zadnja verzija u knjizi to
// nije, spojeno se stanje prije izmjene upiše kao zasebna verzija
// (apply_prijave.go).
func (r *PrijavaRepository) izmijeniObjavljenu(ctx context.Context, tx *sql.Tx, p *models.PrijavaSTerena, mijenja *dioPrijave) error {
	// upis bez izmjene drži bazu do kraja transakcije, pa površinu između
	// čitanja i upisa ne mijenja nitko drugi
	if _, err := tx.ExecContext(ctx, `UPDATE prijave SET updated_at = updated_at WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("upis prijave: %w", err)
	}
	zatecena, err := scanPrijava(tx.QueryRowContext(ctx, `SELECT `+prijavaColumns+` FROM prijave WHERE id = ?`, p.ID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("čitanje prijave prije upisa: %w", err)
	}
	if err == nil && zatecena.Objavljena() {
		if err := r.zabiljeziSpojenu(ctx, tx, zatecena); err != nil {
			return err
		}
		zadrziOstaleDijelove(p, zatecena, mijenja)
	}
	if _, err := tx.ExecContext(ctx, prijavaUpsert, prijavaArgs(p)...); err != nil {
		return fmt.Errorf("upis prijave: %w", err)
	}
	_, err = r.rec.RecordIn(ctx, tx, prijavaChannel(p), EntityPrijave, p.ID, p)
	return err
}

// zadrziOstaleDijelove vraća prijavi p dijelove sa zatečene, osim onoga koji
// ova izmjena mijenja; bez zadanog dijela p ostaje kakva jest
func zadrziOstaleDijelove(p, zatecena *models.PrijavaSTerena, mijenja *dioPrijave) {
	for _, d := range dijeloviPrijave {
		if mijenja != nil && d != mijenja {
			d.prepisi(p, zatecena)
		}
	}
}

// zabiljeziSpojenu upisuje u knjigu prijavu kakva je na površini kad je
// zadnja verzija nema takvu: urudžba ili rješenje stigli su s drugog
// računala, a zadnja verzija za njih nije znala. Nosi vrijeme izmjene koje
// prijava već ima, pa se po njemu zna da nije ničija izmjena (zapisSpajanja).
func (r *PrijavaRepository) zabiljeziSpojenu(ctx context.Context, tx *sql.Tx, zatecena *models.PrijavaSTerena) error {
	var sadrzaj string
	err := tx.QueryRowContext(ctx, `SELECT payload FROM record_versions WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id DESC LIMIT 1`,
		EntityPrijave, zatecena.ID).Scan(&sadrzaj)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var zadnja models.PrijavaSTerena
	if err == nil {
		err = json.Unmarshal([]byte(sadrzaj), &zadnja)
	}
	if err != nil {
		return fmt.Errorf("čitanje zadnje verzije prijave: %w", err)
	}
	if dioUrudzba.jednak(&zadnja, zatecena) && dioRjesenje.jednak(&zadnja, zatecena) {
		return nil
	}
	_, err = r.rec.RecordIn(ctx, tx, prijavaChannel(zatecena), EntityPrijave, zatecena.ID, zatecena)
	return err
}

// Rijesi sprema rješenje objavljene prijave: tko ju je i kad riješio. Klasa i
// urudžbeni broj koje je netko upisao otkad je prijava pročitana ostaju.
func (r *PrijavaRepository) Rijesi(ctx context.Context, p *models.PrijavaSTerena) (err error) {
	if err := r.smijeSeSpremiti(ctx, p.ID); err != nil {
		return err
	}
	defer vratiVrijemeIzmjene(p, p.UpdatedAt, &err)
	p.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.izmijeniObjavljenu(ctx, tx, p, dioRjesenje); err != nil {
		return err
	}
	return tx.Commit()
}

// Urudzbiraj sprema klasu i urbroj na objavljenu prijavu i, kad je zadan,
// izvornik dopunjen bilješkom urudžbe, u jednoj transakciji. Rješenje upisano
// otkad je prijava pročitana ostaje.
func (r *PrijavaRepository) Urudzbiraj(ctx context.Context, p *models.PrijavaSTerena, pdf []byte, sazetak string) error {
	if err := r.smijeSeSpremiti(ctx, p.ID); err != nil {
		return err
	}
	now := time.Now().UTC()
	p.UpdatedAt = now
	var iz models.IzvornikLista
	if len(pdf) > 0 {
		var err error
		if iz, err = spremiPDF(ctx, EntityPrijave, p.ID, prijavaChannel(p), pdf, sazetak, now); err != nil {
			return err
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.izmijeniObjavljenu(ctx, tx, p, dioUrudzba); err != nil {
		return err
	}
	if len(pdf) > 0 {
		if _, err := tx.ExecContext(ctx, prijavaIzvornikUpsert, p.ID, iz.Otisak, iz.Bajtova, iz.Vrsta, sazetak, now); err != nil {
			return fmt.Errorf("upis izvornika: %w", err)
		}
		if _, err := r.rec.RecordIn(ctx, tx, prijavaChannel(p), EntityPrijaveIzvornici, p.ID, iz); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PoIzvoru nalazi prijavu prenesenu iz ranije evidencije po oznaci izvora
func (r *PrijavaRepository) PoIzvoru(ctx context.Context, izvor string) (*models.PrijavaSTerena, error) {
	oznaka, _ := json.Marshal(izvor)
	p, err := scanPrijava(r.db.QueryRowContext(ctx, `SELECT `+prijavaColumns+` FROM prijave WHERE podaci LIKE ? LIMIT 1`, `%"izvor":`+string(oznaka)+`%`))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// SpremiPrenesenu sprema prijavu prenesenu iz ranije evidencije, s
// fotografijama (po oznaci) i izvornikom kad ga ima. Bajtovi idu prvi u
// spremište, po otisku, pa se smiju upisati i više puta. Prijava i izvornik
// zatim idu u jednoj transakciji. Kad upis stane, prijave nema, pa je
// ponovni uvoz prenese cijelu, a ne preskoči je bez fotografije ili
// izvornika (Odluke (13. 10. 2026.)). Kanal se zato računa iz same prijave,
// a ne iz retka u bazi.
func (r *PrijavaRepository) SpremiPrenesenu(ctx context.Context, p *models.PrijavaSTerena, slike map[string][]byte, izvornik []byte, sazetak string) error {
	now := time.Now().UTC()
	kanal := prijavaChannel(p)
	for id, jpg := range slike {
		if _, err := spremiSadrzaj(ctx, "image/jpeg", jpg, sadrzaj.Veza{
			Entitet: EntityPrijave, EntitetID: p.ID, Uloga: ulogaSlike(id), Kanal: kanal}); err != nil {
			return fmt.Errorf("slika: %w", err)
		}
	}
	var iz *models.IzvornikLista
	if len(izvornik) > 0 {
		x, err := spremiPDF(ctx, EntityPrijave, p.ID, kanal, izvornik, sazetak, now)
		if err != nil {
			return fmt.Errorf("izvornik: %w", err)
		}
		iz = &x
	}
	p.UpdatedAt = now
	return r.upisiPrenesenu(ctx, p, kanal, iz)
}

// upisiPrenesenu upisuje prenesenu prijavu i njezin izvornik, kad ga ima,
// s verzijama u knjizi, u jednoj transakciji
func (r *PrijavaRepository) upisiPrenesenu(ctx context.Context, p *models.PrijavaSTerena, kanal string, iz *models.IzvornikLista) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, prijavaUpsert, prijavaArgs(p)...); err != nil {
		return fmt.Errorf("upis prijave: %w", err)
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityPrijave, p.ID, p); err != nil {
		return err
	}
	if iz != nil {
		if _, err := tx.ExecContext(ctx, prijavaIzvornikUpsert, p.ID, iz.Otisak, iz.Bajtova, iz.Vrsta, iz.Sazetak, iz.UpdatedAt); err != nil {
			return fmt.Errorf("upis izvornika: %w", err)
		}
		if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityPrijaveIzvornici, p.ID, iz); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SpremiIzvornik sprema PDF kao izvornik prijave (sken potpisanog ispisa
// pri uvozu), s verzijom u knjizi
func (r *PrijavaRepository) SpremiIzvornik(ctx context.Context, id string, pdf []byte, sazetak string) error {
	now := time.Now().UTC()
	kanal := kanalPrijaveIz(ctx, r.db, id)
	iz, err := spremiPDF(ctx, EntityPrijave, id, kanal, pdf, sazetak, now)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, prijavaIzvornikUpsert, id, iz.Otisak, iz.Bajtova, iz.Vrsta, sazetak, now); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityPrijaveIzvornici, id, iz); err != nil {
		return err
	}
	return tx.Commit()
}

// Get čita prijavu; nil kad je nema
func (r *PrijavaRepository) Get(ctx context.Context, id string) (*models.PrijavaSTerena, error) {
	p, err := scanPrijava(r.db.QueryRowContext(ctx, `SELECT `+prijavaColumns+` FROM prijave WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// FiltarPrijava sužava popis
type FiltarPrijava struct {
	Sektor string
	AreaID int
	UserID string
	Status string
	Godina int
	Trazi  string
	Limit  int
}

// List vraća prijave, najnovije prvo
func (r *PrijavaRepository) List(ctx context.Context, f FiltarPrijava) ([]models.PrijavaSTerena, error) {
	q := `SELECT ` + prijavaColumns + ` FROM prijave WHERE 1 = 1`
	var args []any
	if f.Sektor != "" {
		q += ` AND sektor = ?`
		args = append(args, f.Sektor)
	}
	if f.AreaID > 0 {
		q += ` AND area_id = ?`
		args = append(args, f.AreaID)
	}
	if f.UserID != "" {
		q += ` AND user_id = ?`
		args = append(args, f.UserID)
	}
	if f.Status != "" {
		// staro stanje traži se kao što se i čita: kao riješena
		q += ` AND CASE status WHEN ? THEN ? ELSE status END = ?`
		args = append(args, prijavaArhivirana, models.PrijavaRijesena, f.Status)
	}
	if f.Godina > 0 {
		q += ` AND substr(datum, 1, 4) = ?`
		args = append(args, fmt.Sprint(f.Godina))
	}
	if t := strings.TrimSpace(f.Trazi); t != "" {
		q += ` AND (mala_slova(naslov) LIKE ? OR mala_slova(opis) LIKE ? OR mala_slova(podaci) LIKE ?)`
		like := uzorakPretrage(t)
		args = append(args, like, like, like)
	}
	q += ` ORDER BY datum DESC, created_at DESC`
	if f.Limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, f.Limit)
	}
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.PrijavaSTerena
	for rows.Next() {
		p, err := scanPrijava(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// ErrBrojPrijaveZauzet: broj s kojim se prijava objavljivala u međuvremenu je
// dobila druga prijava istog sektora i godine
var ErrBrojPrijaveZauzet = errors.New("prijava nije objavljena: njezin broj u međuvremenu je dobila druga prijava; pokušaj ponovno")

// brojPrijaveZauzet nalazi drugu prijavu s istim brojem u sektoru i godini
// (args: sektor, godina, broj, id prijave)
const brojPrijaveZauzet = `SELECT 1 FROM prijave WHERE sektor = ? AND godina = ? AND broj = ? AND id <> ?`

// zastoNijeObjavljena kaže zašto objava nije upisala prijavu: broj je u
// međuvremenu dobila druga prijava, ili je prijava već objavljena ili je nema
func zastoNijeObjavljena(ctx context.Context, tx *sql.Tx, p *models.PrijavaSTerena) error {
	var zauzet bool
	_ = tx.QueryRowContext(ctx, `SELECT EXISTS (`+brojPrijaveZauzet+`)`, p.Sektor, p.Godina, p.Broj, p.ID).Scan(&zauzet) // bez odgovora ostaje opća greška, a transakcija se vraća
	if zauzet {
		return ErrBrojPrijaveZauzet
	}
	return errors.New("prijava je već objavljena ili ne postoji")
}

// SljedeciBroj daje sljedeći redni broj prijave u godini po sektoru. Broj
// je samo prijedlog: objava (Objavi) ga odbija s ErrBrojPrijaveZauzet ako ga
// je u međuvremenu dobila druga prijava.
func (r *PrijavaRepository) SljedeciBroj(ctx context.Context, sektor string, godina int) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(broj), 0) + 1 FROM prijave WHERE sektor = ? AND godina = ?`, sektor, godina).Scan(&n)
	return n, err
}

// Delete briše nacrt, sa spomenikom u knjizi u kanalu prijave, kao i upis, i
// u svakom drugom kanalu u kojem nacrt ima verzija; fotografije se uklanjaju
// tek nakon uspješnog spremanja brisanja.
func (r *PrijavaRepository) Delete(ctx context.Context, id string) error {
	p, err := r.Get(ctx, id)
	if err != nil || p == nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM prijave WHERE id = ?`, id); err != nil {
		return err
	}
	if err := arhivirajUKanalimaZapisa(ctx, tx, r.rec, prijavaChannel(p), EntityPrijave, id, p); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.obrisiSlikePrijave(ctx, p)
	return nil
}

// obrisiSlikePrijave uklanja fotografije već obrisanog nacrta iz lokalnog
// spremišta; kvar brisanja fotografije samo se zapisuje u dnevnik programa.
func (r *PrijavaRepository) obrisiSlikePrijave(ctx context.Context, p *models.PrijavaSTerena) {
	for _, sl := range p.Slike {
		if err := r.DeleteSlika(ctx, p.ID, sl.ID); err != nil {
			log.Printf("prijava %s: brisanje fotografije %s: %v", p.ID, sl.ID, err)
		}
	}
}

// arhivirajUKanalimaZapisa bilježi brisanje u kanalu u kojem je zapis sada i
// u svakom drugom kanalu u kojem ima verzija. Nacrt prijave kojem je dan
// događaja premješten u drugu godinu ima verzije u dva kanala, pa računalo
// koje prati samo stari kanal inače ne bi dobilo brisanje.
func arhivirajUKanalimaZapisa(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, kanal, entitet, id string, zapis any) error {
	stari, err := idsOf(ctx, tx, `SELECT DISTINCT channel FROM record_versions WHERE entity = ? AND entity_id = ? AND channel <> ? ORDER BY channel`, entitet, id, kanal)
	if err != nil {
		return err
	}
	for _, k := range append(stari, kanal) {
		if _, err := rec.ArchiveIn(ctx, tx, k, entitet, id, zapis); err != nil {
			return err
		}
	}
	return nil
}

// ---- slike: lokalno, s rokom ----

// SaveSlika sprema smanjenu fotografiju u spremište sadržaja, vezanu uz
// prijavu, koja još ne mora biti u bazi. Otisak je otisak samih bajtova, pa
// ga pozivatelj zna i unaprijed.
func (r *PrijavaRepository) SaveSlika(ctx context.Context, id string, p *models.PrijavaSTerena, jpg []byte) error {
	_, err := spremiSadrzaj(ctx, "image/jpeg", jpg, sadrzaj.Veza{
		Entitet: EntityPrijave, EntitetID: p.ID, Uloga: ulogaSlike(id), Kanal: prijavaChannel(p)})
	return err
}

// ulogaSlike je oznaka veze pod kojom fotografija stoji u spremištu
func ulogaSlike(id string) string { return "slika:" + id }

// Slika čita jednu fotografiju; nil kad je nema (otpuštena nakon roka ili
// je ovaj čvor nikad nije dohvatio)
func (r *PrijavaRepository) Slika(ctx context.Context, id string) ([]byte, error) {
	if spremiste == nil {
		return nil, nil
	}
	otisak := spremiste.OtisakPoUlozi(ctx, EntityPrijave, ulogaSlike(id))
	if otisak == "" {
		return nil, nil
	}
	return ucitajSadrzaj(ctx, otisak), nil
}

// ukloniSlikuPrijave skida vezu jedne fotografije uz prijavu i briše njezinu
// datoteku ako je nijedan drugi zapis ne drži; javlja je li datoteka stvarno
// uklonjena s diska.
func (r *PrijavaRepository) ukloniSlikuPrijave(ctx context.Context, prijavaID, id string) (bool, error) {
	if spremiste == nil {
		return false, nil
	}
	otisak := spremiste.OtisakZapisaPoUlozi(ctx, EntityPrijave, prijavaID, ulogaSlike(id))
	if otisak == "" {
		return false, nil
	}
	bilaNaDisku := spremiste.Ima(ctx, otisak)
	if err := spremiste.OdveziUlogu(ctx, EntityPrijave, prijavaID, ulogaSlike(id)); err != nil {
		return false, err
	}
	uklonjeno := spremiste.Ukloni(ctx, otisak) == nil // drži li je još koja prijava, ostaje
	return bilaNaDisku && uklonjeno, nil
}

// DeleteSlika miče jednu fotografiju prijave s ovog računala; veza iste
// fotografije uz drugu prijavu ostaje
func (r *PrijavaRepository) DeleteSlika(ctx context.Context, prijavaID, id string) error {
	_, err := r.ukloniSlikuPrijave(ctx, prijavaID, id)
	return err
}

type slikePrijave struct {
	id    string
	slike []models.SlikaPrijave
}

// slikeStarihPrijava čita popise fotografija objavljenih prijava starijih od roka.
func slikeStarihPrijava(ctx context.Context, db *sql.DB, prije time.Time) ([]slikePrijave, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, podaci FROM prijave WHERE objavljeno_at IS NOT NULL AND objavljeno_at < ?`, prije.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var svi []slikePrijave
	for rows.Next() {
		var id, pod string
		if err := rows.Scan(&id, &pod); err != nil {
			return nil, err
		}
		var x podaciPrijave
		if json.Unmarshal([]byte(pod), &x) == nil && len(x.Slike) > 0 {
			svi = append(svi, slikePrijave{id, x.Slike})
		}
	}
	return svi, rows.Err()
}

// ObrisiStareSlike miče fotografije objavljenih prijava starijih od roka;
// PDF ih nosi dalje. Vraća koliko je fotografija stvarno uklonjeno s diska.
func (r *PrijavaRepository) ObrisiStareSlike(ctx context.Context, prije time.Time) (int64, error) {
	if spremiste == nil {
		return 0, nil
	}
	svi, err := slikeStarihPrijava(ctx, r.db, prije)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, sp := range svi {
		for _, sl := range sp.slike {
			obrisano, err := r.ukloniSlikuPrijave(ctx, sp.id, sl.ID)
			if err != nil {
				return n, err
			}
			if obrisano {
				n++
			}
		}
	}
	return n, nil
}

// Izvornik čita potpisani PDF prijave; nil kad ga nema. Zapis s otiskom a
// bez bajtova znači da izvornik postoji, ali ga ovaj čvor još nije dohvatio.
func (r *PrijavaRepository) Izvornik(ctx context.Context, id string) (*models.IzvornikLista, error) {
	iz := models.IzvornikLista{ListID: id}
	err := r.db.QueryRowContext(ctx, `SELECT otisak, bajtova, vrsta, sazetak, updated_at FROM prijave_izvornici WHERE prijava_id = ?`, id).Scan(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, &iz.Sazetak, &iz.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ucitajPDF(ctx, &iz)
	return &iz, nil
}
