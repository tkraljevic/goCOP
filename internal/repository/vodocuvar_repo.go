package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// EntityVodocuvarski su listovi vodočuvarskog dnevnika u knjizi verzija
const EntityVodocuvarski = "vodocuvarski_listovi"

const vodocuvarskiColumns = `id, user_id, ime, sektor, area_id, datum, broj, od, do_, prilike, naredbe, opis, zapazanja, ocitanja, zadaci, upisi, prijave, parafe,
	predano_at, potvrdio_id, potvrdio, potvrdeno_at, cvor, created_at, updated_at, rekonstrukcija, izvor, prilozi, napisano_at`

const vodocuvarskiUpsert = `INSERT INTO vodocuvarski_listovi (` + vodocuvarskiColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	` + vodocuvarskiNaSukob

// vodocuvarskiNaSukob je izmjena postojećeg lista u upisu
const vodocuvarskiNaSukob = `ON CONFLICT(id) DO UPDATE SET user_id = excluded.user_id, ime = excluded.ime, sektor = excluded.sektor, area_id = excluded.area_id,
	datum = excluded.datum, broj = excluded.broj, od = excluded.od, do_ = excluded.do_, prilike = excluded.prilike, naredbe = excluded.naredbe,
	opis = excluded.opis, zapazanja = excluded.zapazanja, ocitanja = excluded.ocitanja, zadaci = excluded.zadaci, upisi = excluded.upisi, prijave = excluded.prijave, parafe = excluded.parafe, predano_at = excluded.predano_at,
	potvrdio_id = excluded.potvrdio_id, potvrdio = excluded.potvrdio, potvrdeno_at = excluded.potvrdeno_at, cvor = excluded.cvor, updated_at = excluded.updated_at,
	rekonstrukcija = excluded.rekonstrukcija, izvor = excluded.izvor, prilozi = excluded.prilozi, napisano_at = excluded.napisano_at`

// vodocuvarskiPredaja je upis predaje i nacrta: list se upisuje samo dok ni on ni
// drugi list vodočuvara za isti dan nije predan. Uz stupce lista traži još
// user_id, datum i id lista za provjeru drugih listova dana.
const vodocuvarskiPredaja = `INSERT INTO vodocuvarski_listovi (` + vodocuvarskiColumns + `)
	SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
	WHERE NOT EXISTS (SELECT 1 FROM vodocuvarski_listovi WHERE user_id = ? AND datum = ? AND id <> ? AND predano_at IS NOT NULL)
	` + vodocuvarskiNaSukob + `
	WHERE vodocuvarski_listovi.predano_at IS NULL`

func vodocuvarskiArgs(l *models.VodocuvarskiList) []any {
	parafe, _ := json.Marshal(l.Parafe)
	prilozi, _ := json.Marshal(l.Prilozi)
	zadaci, _ := json.Marshal(l.Zadaci)
	upisi, _ := json.Marshal(l.Upisi)
	prijave, _ := json.Marshal(l.Prijave)
	return []any{l.ID, l.UserID, l.Ime, l.Sektor, l.AreaID, l.Datum.In(models.Zagreb).Format("2006-01-02"), l.Broj, l.Od, l.Do, l.Prilike, l.Naredbe, l.Opis, l.Zapazanja, l.Ocitanja, string(zadaci), string(upisi), string(prijave), string(parafe),
		utcIliNil(l.PredanoAt), l.PotvrdioID, l.Potvrdio, utcIliNil(l.PotvrdenoAt), l.Cvor, l.CreatedAt.UTC(), l.UpdatedAt.UTC(), boolToInt(l.Rekonstrukcija), l.Izvor, string(prilozi), utcIliNil(l.NapisanoAt)}
}

// utcIliNil je vrijeme za upis u bazu: u UTC-u, a bez vremena NULL
func utcIliNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

// vrijemeIliNil je vrijeme pročitano iz baze; nil kad je NULL
func vrijemeIliNil(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func scanVodocuvarski(sc interface{ Scan(...any) error }) (models.VodocuvarskiList, error) {
	var l models.VodocuvarskiList
	var datum, parafe, zadaci, upisi, prijave, prilozi string
	var predano, potvrdeno, napisano sql.NullTime
	var rekonstrukcija int
	err := sc.Scan(&l.ID, &l.UserID, &l.Ime, &l.Sektor, &l.AreaID, &datum, &l.Broj, &l.Od, &l.Do, &l.Prilike, &l.Naredbe, &l.Opis, &l.Zapazanja, &l.Ocitanja, &zadaci, &upisi, &prijave, &parafe,
		&predano, &l.PotvrdioID, &l.Potvrdio, &potvrdeno, &l.Cvor, &l.CreatedAt, &l.UpdatedAt, &rekonstrukcija, &l.Izvor, &prilozi, &napisano)
	if err != nil {
		return l, err
	}
	l.Rekonstrukcija = rekonstrukcija != 0
	l.Datum, _ = time.ParseInLocation("2006-01-02", datum[:10], models.Zagreb)
	citajDio(&l.Necitljivo, parafe, "parafe", &l.Parafe)
	citajDio(&l.Necitljivo, zadaci, "zadaci", &l.Zadaci)
	citajDio(&l.Necitljivo, upisi, "bilješke i naredbe", &l.Upisi)
	citajDio(&l.Necitljivo, prijave, "prijave s terena", &l.Prijave)
	citajDio(&l.Necitljivo, prilozi, "prilozi", &l.Prilozi)
	l.PredanoAt, l.PotvrdenoAt, l.NapisanoAt = vrijemeIliNil(predano), vrijemeIliNil(potvrdeno), vrijemeIliNil(napisano)
	zapamtiProcitano(&l)
	return l, nil
}

// VodocuvarRepository čuva listove vodočuvarskog dnevnika
type VodocuvarRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewVodocuvarRepository(db *sql.DB, rec *ledger.Recorder) *VodocuvarRepository {
	return &VodocuvarRepository{db: db, rec: rec}
}

// listChannel je kanal vodočuvarskog lista: vrsta, branjeno područje i
// godina. Dnevnik jednog područja tako putuje samo čvorovima koji to
// područje prate, kao očitanja i prijave.
func listChannel(l *models.VodocuvarskiList) string {
	return ledger.ChannelFor(ledger.ChannelVodocuvar, l.AreaID, l.Datum.In(models.Zagreb).Year())
}

// zadatakChannel je kanal zadatka: dan za koji je planiran, inače dan
// zadavanja
func zadatakChannel(z *models.Zadatak) string {
	dan := z.Za
	if dan.IsZero() {
		dan = z.ZadanoAt
	}
	return ledger.ChannelFor(ledger.ChannelVodocuvar, z.AreaID, dan.In(models.Zagreb).Year())
}

// zapisIzvornika daje kanal i zapis u knjizi za izvornik lista, iz lista u
// tablici: izvornik ide u zapis lista (zapisLista), a kad nema potpis lista
// (PredanoAt), dobiva potpis lista kakav je sada. Tako izvornik drugog
// predanog lista iste oznake stoji uz potpis kojemu pripada
// (apply_vodocuvarski_izvornici.go). Bez lista nema kanala, a zapis je
// oznaka lista iz izvornika.
func (r *VodocuvarRepository) zapisIzvornika(ctx context.Context, iz *models.IzvornikLista) (kanal, zapis string) {
	l, err := r.Get(ctx, iz.ListID)
	if err != nil || l == nil {
		return "", iz.ListID
	}
	if iz.PredanoAt == nil {
		iz.PredanoAt = l.PredanoAt
	}
	return listChannel(l), zapisLista(ctx, r.db, EntityVodocuvarskiIzvornici, l)
}

// Save upisuje list, s verzijom u knjizi. Nepredan list (nacrt, upis
// rukovoditelja u nacrt) upisuje se samo dok ni on ni drugi list vodočuvara
// za isti dan nije predan: list koji je druga kartica predala nakon što je
// ovaj pročitan ne vraća se u nacrt, nego se upis odbija s
// ErrListPredanUMedjuvremenu, bez upisa i bez verzije u knjizi. Predan list
// (ovjera, parafa, upis na predan list) upisuje se kako je pročitan. Oba
// zadržavaju ono što je na list u međuvremenu dodano mimo ove kopije
// (dopuniSPovrsine).
func (r *VodocuvarRepository) Save(ctx context.Context, l *models.VodocuvarskiList) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := dopuniSPovrsine(ctx, tx, l); err != nil {
		return err
	}
	if err := r.upisiListStanja(ctx, tx, l); err != nil {
		return err
	}
	zapamtiProcitano(l)
	return tx.Commit()
}

func (r *VodocuvarRepository) upisiListStanja(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList) error {
	if l.PredanoAt == nil {
		return r.upisiNepredan(ctx, tx, l, ErrListPredanUMedjuvremenu)
	}
	return r.upisiList(ctx, tx, l)
}

// upisiList upisuje list i njegovu verziju u knjizi, unutar transakcije.
// Nov list dobiva oznaku izvedenu iz osobe i dana (models.IDListaVodocuvara).
func (r *VodocuvarRepository) upisiList(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList) error {
	now := time.Now().UTC()
	if l.ID == "" {
		l.ID = models.IDListaVodocuvara(l.UserID, l.Datum)
		l.CreatedAt = now
	}
	l.UpdatedAt = now
	if _, err := tx.ExecContext(ctx, vodocuvarskiUpsert, vodocuvarskiArgs(l)...); err != nil {
		return fmt.Errorf("upis lista: %w", err)
	}
	_, err := r.rec.RecordIn(ctx, tx, listChannel(l), EntityVodocuvarski, zapisLista(ctx, tx, EntityVodocuvarski, l), l)
	return err
}

// zapisLista je oznaka zapisa entiteta (list ili izvornik) u knjizi u koji
// se list upisuje: drugi predani list iste oznake (models.IDDvostrukogLista)
// upisuje se u zapis lista od kojeg je izveden, svaki drugi list u svoj
// (apply_vodocuvarski_dvojnici.go). Iznimka je drugi list koji već ima svoj
// zapis tog entiteta (upisao ga je čvor 0.0.34, koji drugi list prima kao
// zadnju verziju zapisa lista): površina ga tada slaže iz tog zapisa
// (upisiDvojnika, upisiIzvornikLista), pa i upis ide u njega.
func zapisLista(ctx context.Context, q citacRedaka, entitet string, l *models.VodocuvarskiList) string {
	x := models.IDListaVodocuvara(l.UserID, l.Datum)
	if !l.Predan() || l.ID != models.IDDvostrukogLista(x, *l.PredanoAt) || imaVlastitiZapis(ctx, q, entitet, l.ID) {
		return l.ID
	}
	return x
}

// imaVlastitiZapis javlja ima li zapis entiteta pod oznakom svoje verzije u
// knjizi; kad se to ne može pročitati, javlja da nema
func imaVlastitiZapis(ctx context.Context, q citacRedaka, entitet, id string) bool {
	ima, err := vlastitiZapis(ctx, q, entitet, id)
	return err == nil && ima
}

// vlastitiZapis javlja ima li zapis entiteta pod oznakom u knjizi ijednu
// verziju koja ide na površinu
func vlastitiZapis(ctx context.Context, q citacRedaka, entitet, id string) (bool, error) {
	return imaIspravnu(ctx, q, `entity = ? AND entity_id = ?`, entitet, id)
}

// upisiNepredan je upisiList za predaju i nacrt: list se upisuje samo dok ni
// on ni drugi list vodočuvara za isti dan nije predan (predaja iz druge
// kartice, s istim nacrtom ili bez njega); inače greška odbijeno s datumom
// lista, bez upisa i bez verzije u knjizi. Provjera je u samom upisu, pa
// transakcija odmah drži bazu za upis.
func (r *VodocuvarRepository) upisiNepredan(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList, odbijeno error) error {
	now := time.Now().UTC()
	if l.ID == "" {
		l.ID = models.IDListaVodocuvara(l.UserID, l.Datum)
		l.CreatedAt = now
	}
	l.UpdatedAt = now
	args := append(vodocuvarskiArgs(l), l.UserID, l.Datum.In(models.Zagreb).Format("2006-01-02"), l.ID)
	res, err := tx.ExecContext(ctx, vodocuvarskiPredaja, args...)
	if err != nil {
		return fmt.Errorf("upis lista: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("upis lista: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("list od %s %w", l.Datum.In(models.Zagreb).Format("02.01.2006."), odbijeno)
	}
	_, err = r.rec.RecordIn(ctx, tx, listChannel(l), EntityVodocuvarski, zapisLista(ctx, tx, EntityVodocuvarski, l), l)
	return err
}

// dopuniSPovrsine dopunjuje list koji se upisuje onim što je na njega u
// bazi upisano mimo ove kopije: bilješkama i naredbama, prijavama, parafama
// i ovjerom, istim pravilom kao pri razmjeni (spojiZive), a kad ne piše
// vodočuvar, i njegovim novijim tekstom (preuzmiNovijiTekst). Upis koji je druga
// kartica spremila između čitanja ove kopije i njezina upisa tako se ne
// gubi. List se čita naredbom upisa koja ga ne mijenja, pa transakcija od
// tog čitanja drži bazu za upis i list do njezina kraja nitko ne mijenja.
func dopuniSPovrsine(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList) error {
	id := l.ID
	if id == "" {
		id = models.IDListaVodocuvara(l.UserID, l.Datum)
	}
	p, err := scanVodocuvarski(tx.QueryRowContext(ctx, `UPDATE vodocuvarski_listovi SET upisi = upisi WHERE id = ? RETURNING `+vodocuvarskiColumns, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("čitanje lista prije upisa: %w", err)
	}
	if len(p.Necitljivo) > 0 {
		return p.Necitljivo.Greska("dnevnog lista")
	}
	if prepisaoBiTekst(l, &p) {
		return ErrListIzmijenjen
	}
	preuzmiNovijiTekst(l, &p)
	povrsina := []verzijaLista{{list: p}}
	l.Upisi = spojiUpise(l.Upisi, p.Upisi)
	l.Prijave = spojiPrijave(l.Prijave, p.Prijave)
	l.Parafe = parafeVerzija(l.Parafe, povrsina)
	ovjeraIzVerzija(l, povrsina)
	return nil
}

// preuzmiNovijiTekst: objava prijave, upis rukovoditelja i akt spremaju i
// tekst lista kakav su pročitali. Ako se na površini u međuvremenu
// promijenilo vrijeme vodočuvarova upisa — pa i na računalu kojem sat
// kasni — ostaje tekst s površine. Vodočuvarov obrazac (ZatekaoNapisano ili
// promijenjeno NapisanoAt od čitanja) piše svoj tekst, a drukčiji odbija
// prepisaoBiTekst.
func preuzmiNovijiTekst(l, p *models.VodocuvarskiList) {
	if !trebaPreuzetiTekst(l, p) {
		return
	}
	l.Od, l.Do, l.Prilike, l.Naredbe, l.Opis, l.Zapazanja = p.Od, p.Do, p.Prilike, p.Naredbe, p.Opis, p.Zapazanja
	l.Zadaci, l.NapisanoAt = p.Zadaci, p.NapisanoAt
	if p.Broj != 0 {
		l.Broj = p.Broj
	}
}

// trebaPreuzetiTekst javlja treba li list l preuzeti vodočuvarov tekst s
// površine p: kad l ne mijenja vodočuvarov tekst, a na površini je drukčije
// vrijeme upisa nego što ga je l zatekao pri čitanju.
func trebaPreuzetiTekst(l, p *models.VodocuvarskiList) bool {
	if l.ZatekaoNapisano != nil {
		return false
	}
	if l.ProcitanoNapisano != nil {
		return napisano(*l).Equal(*l.ProcitanoNapisano) && !napisano(*p).Equal(*l.ProcitanoNapisano)
	}
	return napisano(*p).After(napisano(*l))
}

// zapamtiProcitano bilježi na listu koje je vrijeme vodočuvarova upisa imao
// pri čitanju ili zadnjem spremanju.
func zapamtiProcitano(l *models.VodocuvarskiList) {
	t := napisano(*l)
	l.ProcitanoNapisano = &t
}

// ErrListIzmijenjen: vodočuvar je na listu u međuvremenu spremio drukčiji
// tekst, na drugom računalu ili u drugoj kartici, pa ga stariji obrazac ne
// prepisuje
var ErrListIzmijenjen = errors.New("na listu je u međuvremenu spremljen drukčiji tekst")

// prepisaoBiTekst javlja je li na površini tekst koji vodočuvar nije vidio kad
// je otvorio obrazac. Isti tekst nije sukob: gumb je pritisnut dvaput. Predan
// list odbija upis sam, svojom porukom.
func prepisaoBiTekst(l, povrsina *models.VodocuvarskiList) bool {
	if l.ZatekaoNapisano == nil || povrsina.NapisanoAt == nil || povrsina.Predan() || povrsina.NapisanoAt.Equal(*l.ZatekaoNapisano) {
		return false
	}
	return tekstLista(l) != tekstLista(povrsina) || !slices.EqualFunc(l.Zadaci, povrsina.Zadaci, istiOdgovor)
}

func tekstLista(l *models.VodocuvarskiList) [6]string {
	return [6]string{l.Od, l.Do, l.Prilike, l.Naredbe, l.Opis, l.Zapazanja}
}

func istiOdgovor(a, b models.ZadatakNaListu) bool {
	return a.ID == b.ID && a.Status == b.Status && a.Obavljeno == b.Obavljeno
}

// ErrListPredan: list je u međuvremenu predan (istodobna predaja iz druge
// kartice); predaja se ne upisuje. Greška kaže i datum lista („list od
// 10.03.2026. je već predan…”), kao kod predaje predanog lista.
var ErrListPredan = errors.New("je već predan i više se ne mijenja")

// ErrListPredanUMedjuvremenu: list koji se upisuje bez predaje (nacrt, upis
// rukovoditelja) u međuvremenu je predan (druga kartica); upisano se ne
// sprema, da nacrt ne vrati predan list u nepredan. Greška kaže i datum
// lista („list od 10.03.2026. je u međuvremenu predan…”).
var ErrListPredanUMedjuvremenu = errors.New("je u međuvremenu predan; upisano nije spremljeno")

// ErrListPredanNijeObrisan: nacrt koji se briše u međuvremenu je predan
// (druga kartica); ni list ni njegov izvornik ne brišu se. Greška kaže i
// datum lista („list od 10.03.2026. je u međuvremenu predan i nije
// obrisan”).
var ErrListPredanNijeObrisan = errors.New("je u međuvremenu predan i nije obrisan")

// ErrZadatakZakljucen: zadatak koji predaja lista zaključuje u međuvremenu
// je zaključio drugi list (istodobna predaja); predaja se ne upisuje
var ErrZadatakZakljucen = errors.New("zadatak je u međuvremenu zaključen drugim listom")

// Predaj upisuje predan list i zadatke koje on zaključuje u jednoj
// transakciji: ili je list predan i zadaci zaključeni u evidenciji (i u
// knjizi verzija), ili se ne mijenja ništa. Zadaci dobivaju oznaku lista.
// List koji je u međuvremenu predan (druga kartica) ne predaje se ponovno:
// predaja se odbija s ErrListPredan.
// Zadatak se zaključuje samo ako je u evidenciji još otvoren; inače se
// predaja odbija s ErrZadatakZakljucen, a evidencija ostaje kako ju je
// zaključio drugi list.
func (r *VodocuvarRepository) Predaj(ctx context.Context, l *models.VodocuvarskiList, zadaci []*models.Zadatak) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// čitanje lista za dopunu prvo drži bazu za upis, pa stanje lista i
	// zadataka pročitano nakon njega nitko više ne mijenja do kraja
	// transakcije
	if err := dopuniSPovrsine(ctx, tx, l); err != nil {
		return err
	}
	if err := r.upisiNepredan(ctx, tx, l, ErrListPredan); err != nil {
		return err
	}
	for _, z := range zadaci {
		if err := zadatakJosOtvoren(ctx, tx, z.ID); err != nil {
			return err
		}
		z.ListID = l.ID
		if err := r.upisiZadatak(ctx, tx, z); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// zadatakJosOtvoren unutar transakcije provjerava je li zadatak u
// evidenciji još otvoren; zadatak kojeg nema (prazno stanje) ne smeta
func zadatakJosOtvoren(ctx context.Context, tx *sql.Tx, id string) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM vodocuvarski_zadaci WHERE id = ?`, id).Scan(&status)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("stanje zadatka: %w", err)
	}
	if !(models.Zadatak{Status: status}).Otvoren() {
		return fmt.Errorf("%w (%s)", ErrZadatakZakljucen, id)
	}
	return nil
}

// Get čita list; nil kad ga nema
func (r *VodocuvarRepository) Get(ctx context.Context, id string) (*models.VodocuvarskiList, error) {
	l, err := scanVodocuvarski(r.db.QueryRowContext(ctx, `SELECT `+vodocuvarskiColumns+` FROM vodocuvarski_listovi WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// FiltarListova sužava popis
type FiltarListova struct {
	UserID      string
	Sektor      string
	AreaID      int
	Godina      int
	CekaPotvrdu bool // predani, a neovjereni; preneseni iz ranije evidencije ne čekaju ništa
	Limit       int
}

// List vraća listove, najnoviji prvo
func (r *VodocuvarRepository) List(ctx context.Context, f FiltarListova) ([]models.VodocuvarskiList, error) {
	where, args := []string{"1=1"}, []any{}
	if f.UserID != "" {
		where, args = append(where, "user_id = ?"), append(args, f.UserID)
	}
	if f.Sektor != "" {
		where, args = append(where, "sektor = ?"), append(args, f.Sektor)
	}
	if f.AreaID > 0 {
		where, args = append(where, "area_id = ?"), append(args, f.AreaID)
	}
	if f.Godina > 0 {
		where, args = append(where, "substr(datum, 1, 4) = ?"), append(args, fmt.Sprint(f.Godina))
	}
	if f.CekaPotvrdu {
		where = append(where, "predano_at IS NOT NULL AND potvrdeno_at IS NULL AND rekonstrukcija = 0")
	}
	q := `SELECT ` + vodocuvarskiColumns + ` FROM vodocuvarski_listovi WHERE ` + strings.Join(where, " AND ") + ` ORDER BY datum DESC, broj DESC`
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	return r.upitListova(ctx, q, args...)
}

// upitListova čita listove koje vraća upit
func (r *VodocuvarRepository) upitListova(ctx context.Context, q string, args ...any) ([]models.VodocuvarskiList, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VodocuvarskiList
	for rows.Next() {
		l, err := scanVodocuvarski(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// redDvojnika slaže listove iste osobe za isti dan: predan prvi, a od dva
// jednaka stariji (Odluke (8. 10. 2026.), pitanje 7)
const redDvojnika = `(predano_at IS NULL), created_at, id`

// ListoviDana vraća sve listove vodočuvara za zadani dan: predan prvi, a od
// dva jednaka stariji. Više od jednog ima samo dvostruki list, nastao na
// dva čvora prije jedinstvene oznake lista ili na čvoru starijeg programa.
func (r *VodocuvarRepository) ListoviDana(ctx context.Context, userID string, dan time.Time) ([]models.VodocuvarskiList, error) {
	return r.upitListova(ctx, `SELECT `+vodocuvarskiColumns+` FROM vodocuvarski_listovi WHERE user_id = ? AND datum = ? ORDER BY `+redDvojnika,
		userID, dan.In(models.Zagreb).Format("2006-01-02"))
}

// ZaDan vraća list vodočuvara za zadani dan; nil kad ga nema. Kad za dan
// postoje dva lista, „Današnji list” i spremanje uzimaju predan, a od dva
// jednaka stariji.
func (r *VodocuvarRepository) ZaDan(ctx context.Context, userID string, dan time.Time) (*models.VodocuvarskiList, error) {
	listovi, err := r.ListoviDana(ctx, userID, dan)
	if err != nil || len(listovi) == 0 {
		return nil, err
	}
	return &listovi[0], nil
}

// Dvojnici vraća listove kojima za isti dan postoji još jedan list iste
// osobe, po danu (najnoviji prvo) i osobi; unutar dana predan prvi, a od dva
// jednaka stariji. Dvojnici se samo prijavljuju, ne brišu.
func (r *VodocuvarRepository) Dvojnici(ctx context.Context) ([]models.VodocuvarskiList, error) {
	return r.upitListova(ctx, `SELECT `+vodocuvarskiColumns+` FROM vodocuvarski_listovi l
		WHERE EXISTS (SELECT 1 FROM vodocuvarski_listovi d WHERE d.user_id = l.user_id AND d.datum = l.datum AND d.id <> l.id)
		ORDER BY datum DESC, user_id, `+redDvojnika)
}

// upitIstihBrojeva prvo grupiranjem nalazi knjige i brojeve koji se ponavljaju,
// a zatim indeksiranim traženjem (idx_vodocuvarski_user) čita samo njihove listove
const upitIstihBrojeva = `WITH skupine AS (
	SELECT user_id AS u, substr(datum, 1, 4) AS g, broj AS b
	FROM vodocuvarski_listovi
	WHERE broj > 0
	GROUP BY user_id, substr(datum, 1, 4), broj
	HAVING COUNT(*) > 1
)
SELECT ` + vodocuvarskiColumns + `
FROM skupine
CROSS JOIN vodocuvarski_listovi
	ON user_id = u AND datum >= g || '-01-01' AND datum < g || '-99' AND broj = b
ORDER BY g DESC, user_id, broj, datum, ` + redDvojnika

// IstiBrojevi vraća listove kojima u istoj knjizi (ista osoba i godina)
// postoji još jedan list s istim rednim brojem (broj > 0), poredane po
// godini, osobi, broju i danu. Brojevi se ne mijenjaju.
func (r *VodocuvarRepository) IstiBrojevi(ctx context.Context) ([]models.VodocuvarskiList, error) {
	return r.upitListova(ctx, upitIstihBrojeva)
}

// ListoviSBrojem vraća sve listove osobe u zadanoj godini s rednim brojem broj
func (r *VodocuvarRepository) ListoviSBrojem(ctx context.Context, userID string, godina, broj int) ([]models.VodocuvarskiList, error) {
	if broj <= 0 {
		return nil, nil
	}
	return r.upitListova(ctx, `SELECT `+vodocuvarskiColumns+` FROM vodocuvarski_listovi
		WHERE user_id = ? AND substr(datum, 1, 4) = ? AND broj = ?
		ORDER BY datum, `+redDvojnika, userID, fmt.Sprint(godina), broj)
}

// SljedeciBroj daje sljedeći redni broj lista vodočuvara u godini
func (r *VodocuvarRepository) SljedeciBroj(ctx context.Context, userID string, godina int) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(broj), 0) + 1 FROM vodocuvarski_listovi WHERE user_id = ? AND substr(datum, 1, 4) = ?`, userID, fmt.Sprint(godina)).Scan(&n)
	return n, err
}

// NajstarijaGodina je godina najstarijeg lista; 0 kad listova nema
func (r *VodocuvarRepository) NajstarijaGodina(ctx context.Context) int {
	var datum sql.NullString
	if err := r.db.QueryRowContext(ctx, `SELECT min(datum) FROM vodocuvarski_listovi`).Scan(&datum); err != nil || !datum.Valid || len(datum.String) < 4 {
		return 0
	}
	g, _ := strconv.Atoi(datum.String[:4])
	return g
}

// Delete briše nacrt i njegov izvornik, ako ga ima, u jednoj transakciji,
// sa spomenikom u knjizi za oboje, u kanalu lista. List se briše samo dok
// nije predan: nacrt koji je druga kartica predala nakon što je pročitan ne
// briše se, nego se brisanje odbija s ErrListPredanNijeObrisan, bez brisanja
// i bez verzije u knjizi. Nacrt koji je druga kartica u međuvremenu obrisala
// nema što obrisati.
func (r *VodocuvarRepository) Delete(ctx context.Context, id string) error {
	l, err := r.Get(ctx, id)
	if err != nil || l == nil {
		return err
	}
	iz, err := r.GetIzvornik(ctx, id)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// uvjetno brisanje prvo drži bazu za upis, pa list do kraja transakcije
	// nitko ne preda
	res, err := tx.ExecContext(ctx, `DELETE FROM vodocuvarski_listovi WHERE id = ? AND predano_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nacrtNijeObrisan(ctx, tx, l, err)
	}
	if _, err := r.rec.ArchiveIn(ctx, tx, listChannel(l), EntityVodocuvarski, id, l); err != nil {
		return err
	}
	if err := r.obrisiIzvornik(ctx, tx, l, iz); err != nil {
		return err
	}
	return tx.Commit()
}

// nacrtNijeObrisan kaže zašto uvjetno brisanje nacrta nije obrisalo ništa:
// nacrt koji je u međuvremenu obrisan (druga kartica) nema što obrisati, a
// list koji je u međuvremenu predan ne briše se
func nacrtNijeObrisan(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList, err error) error {
	if err != nil {
		return err
	}
	var ima int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM vodocuvarski_listovi WHERE id = ?`, l.ID).Scan(&ima); err != nil || ima == 0 {
		return err
	}
	return fmt.Errorf("list od %s %w", l.Datum.In(models.Zagreb).Format("02.01.2006."), ErrListPredanNijeObrisan)
}

// OcitanjeDana je vodostaj koji je vodočuvar očitao tog dana
type OcitanjeDana struct {
	Postaja  string // ime letve ili objekta
	Vrsta    string // vrsta objekta (USTAVA, CRPNA_STANICA…); prazno za letvu
	Kad      time.Time
	Vodostaj *int
	// Vodostaj2 je drugi vodostaj objekta: nizvodni na ustavi, vanjska
	// strana na crpnoj stanici
	Vodostaj2 *int
	// Kota i Kota2: vodostaj je kota vode u cm, a ne vodostaj na letvi
	Kota, Kota2 bool
}

// OcitanjaDana vraća vodostaje koje je korisnik upisao tog dana, po postajama
func (r *VodocuvarRepository) OcitanjaDana(ctx context.Context, userID string, dan time.Time) ([]OcitanjeDana, error) {
	od := time.Date(dan.In(models.Zagreb).Year(), dan.In(models.Zagreb).Month(), dan.In(models.Zagreb).Day(), 0, 0, 0, 0, models.Zagreb)
	// Očitanje objekta nosi ime i vrstu objekta, a vodostaje s letava na
	// koje je upisan preko objekta. Očitanja letava upisana preko objekta i
	// odrazi (source_ref „objekt:…”) se preskaču, da isto ne stoji dvaput.
	rows, err := r.db.QueryContext(ctx, `SELECT r.id, r.structure_id,
		CASE WHEN r.structure_id != '' THEN COALESCE(o.name, '') ELSE COALESCE(s.name, '') END,
		CASE WHEN r.structure_id != '' THEN COALESCE(o.kind, '') ELSE '' END, r.measured_at, r.level_cm, r.kota_cm, r.level2_cm
		FROM readings r LEFT JOIN stations s ON s.id = r.station_id LEFT JOIN structures o ON o.id = r.structure_id
		WHERE r.user_id = ? AND r.measured_at >= ? AND r.measured_at < ? AND (r.level_cm IS NOT NULL OR r.structure_id != '')
			AND r.source_ref NOT LIKE 'objekt:%' AND r.preko_objekta = ''
		ORDER BY r.measured_at`, userID, od.UTC(), od.AddDate(0, 0, 1).UTC())
	if err != nil {
		return nil, err
	}
	rds, imena, err := procitajOcitanjaDana(rows)
	if err != nil {
		return nil, err
	}
	if err := dopuniSLetava(ctx, r.db, rds); err != nil {
		return nil, err
	}
	var out []OcitanjeDana
	for i, rd := range rds {
		if rd.LevelCm != nil {
			imena[i].Vodostaj, imena[i].Vodostaj2 = rd.LevelCm, rd.Level2Cm
			imena[i].Kota, imena[i].Kota2 = rd.JeKota(), rd.Jedinica2 == models.JedinicaM && rd.Level2Cm != nil && models.JeKota(*rd.Level2Cm)
			out = append(out, imena[i])
		}
	}
	return out, nil
}

// idOcitanja je identifikator očitanja iz baze; neispravan (stari zapis)
// ostaje prazan, pa očitanje nema vodostaja s letava
func idOcitanja(s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil
	}
	return id
}

// procitajOcitanjaDana čita retke upita OcitanjaDana: očitanja (identitet,
// objekt i vodostaji, za dopunu s letava) i uz njih ime, vrstu i vrijeme
func procitajOcitanjaDana(rows *sql.Rows) ([]models.Reading, []OcitanjeDana, error) {
	defer rows.Close()
	var rds []models.Reading
	var imena []OcitanjeDana
	for rows.Next() {
		var rd models.Reading
		var o OcitanjeDana
		var id string
		var v, kota, v2 sql.NullInt64
		if err := rows.Scan(&id, &rd.StructureID, &o.Postaja, &o.Vrsta, &o.Kad, &v, &kota, &v2); err != nil {
			return nil, nil, err
		}
		rd.ID = idOcitanja(id)
		rd.LevelCm, rd.KotaCm, rd.Level2Cm = nullInt(v), nullInt(kota), nullInt(v2)
		rds, imena = append(rds, rd), append(imena, o)
	}
	return rds, imena, rows.Err()
}

// ---- zadaci ----

// EntityZadaci su zadaci vodočuvarima u knjizi verzija
const EntityZadaci = "vodocuvarski_zadaci"

const zadatakUpsert = `INSERT INTO vodocuvarski_zadaci (id, user_id, sektor, area_id, tekst, zadao_id, zadao, zadano_at, za, status, obavljeno, obavljeno_at, list_id, cvor, updated_at, izvor, obilazak)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET user_id = excluded.user_id, sektor = excluded.sektor, area_id = excluded.area_id, tekst = excluded.tekst,
	zadao_id = excluded.zadao_id, zadao = excluded.zadao, zadano_at = excluded.zadano_at, za = excluded.za, status = excluded.status, obavljeno = excluded.obavljeno,
	obavljeno_at = excluded.obavljeno_at, list_id = excluded.list_id, cvor = excluded.cvor, updated_at = excluded.updated_at, izvor = excluded.izvor, obilazak = excluded.obilazak`

func zadatakArgs(z *models.Zadatak) []any {
	var ob any
	if z.ObavljenoAt != nil {
		ob = z.ObavljenoAt.UTC()
	}
	status := z.Status
	if status == "" {
		status = models.ZadatakOtvoren
	}
	za := ""
	if !z.Za.IsZero() {
		za = z.Za.In(models.Zagreb).Format("2006-01-02")
	}
	obilazak, _ := json.Marshal(struct {
		Od         string  `json:"od,omitempty"`
		Do         string  `json:"do,omitempty"`
		Udaljenost float64 `json:"udaljenost,omitempty"`
		Obuhvat    string  `json:"obuhvat,omitempty"`
	}{z.Od, z.Do, z.Udaljenost, z.Obuhvat})
	return []any{z.ID, z.UserID, z.Sektor, z.AreaID, z.Tekst, z.ZadaoID, z.Zadao, z.ZadanoAt.UTC(), za, status, z.Obavljeno, ob, z.ListID, z.Cvor, z.UpdatedAt.UTC(), z.Izvor, string(obilazak)}
}

const zadatakColumns = `id, user_id, sektor, area_id, tekst, zadao_id, zadao, zadano_at, za, status, obavljeno, obavljeno_at, list_id, cvor, updated_at, izvor, obilazak`

func scanZadatak(sc interface{ Scan(...any) error }) (models.Zadatak, error) {
	var z models.Zadatak
	var ob sql.NullTime
	var za string
	var obilazak string
	err := sc.Scan(&z.ID, &z.UserID, &z.Sektor, &z.AreaID, &z.Tekst, &z.ZadaoID, &z.Zadao, &z.ZadanoAt, &za, &z.Status, &z.Obavljeno, &ob, &z.ListID, &z.Cvor, &z.UpdatedAt, &z.Izvor, &obilazak)
	if obilazak != "" {
		var x struct {
			Od, Do     string
			Udaljenost float64
			Obuhvat    string
		}
		if json.Unmarshal([]byte(obilazak), &x) == nil {
			z.Od, z.Do, z.Udaljenost, z.Obuhvat = x.Od, x.Do, x.Udaljenost, x.Obuhvat
		}
	}
	if za != "" {
		z.Za, _ = time.ParseInLocation("2006-01-02", za, models.Zagreb)
	}
	if ob.Valid {
		t := ob.Time
		z.ObavljenoAt = &t
	}
	return z, err
}

// SaveZadatak upisuje zadatak, s verzijom u knjizi
func (r *VodocuvarRepository) SaveZadatak(ctx context.Context, z *models.Zadatak) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiZadatak(ctx, tx, z); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiZadatak upisuje zadatak i njegovu verziju u knjizi, unutar transakcije
func (r *VodocuvarRepository) upisiZadatak(ctx context.Context, tx *sql.Tx, z *models.Zadatak) error {
	if z.ID == "" {
		z.ID = uuid.Must(uuid.NewV7()).String()
	}
	if z.ZadanoAt.IsZero() {
		z.ZadanoAt = time.Now()
	}
	z.UpdatedAt = time.Now().UTC()
	if _, err := tx.ExecContext(ctx, zadatakUpsert, zadatakArgs(z)...); err != nil {
		return fmt.Errorf("upis zadatka: %w", err)
	}
	_, err := r.rec.RecordIn(ctx, tx, zadatakChannel(z), EntityZadaci, z.ID, z)
	return err
}

// ZadatakPoIzvoru nalazi zadatak prenesen iz ranije evidencije po oznaci
// izvora; nil kad ga nema. Po njemu je ponovni uvoz bezopasan.
func (r *VodocuvarRepository) ZadatakPoIzvoru(ctx context.Context, izvor string) (*models.Zadatak, error) {
	z, err := scanZadatak(r.db.QueryRowContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE izvor = ?`, izvor))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &z, nil
}

// GetZadatak čita zadatak; nil kad ga nema
func (r *VodocuvarRepository) GetZadatak(ctx context.Context, id string) (*models.Zadatak, error) {
	z, err := scanZadatak(r.db.QueryRowContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &z, nil
}

// OtvoreniZadaci vraća otvorene zadatke vodočuvara zadane do kraja dana
func (r *VodocuvarRepository) OtvoreniZadaci(ctx context.Context, userID string, doDana time.Time) ([]models.Zadatak, error) {
	d := doDana.In(models.Zagreb)
	dan := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, models.Zagreb)
	// planirani zadatak stoji na listu od planiranog dana; bez plana od dana zadavanja
	rows, err := r.db.QueryContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE user_id = ? AND status = ?
		AND ((za <> '' AND za <= ?) OR (za = '' AND zadano_at < ?)) ORDER BY za, zadano_at`, userID, models.ZadatakOtvoren, dan.Format("2006-01-02"), dan.AddDate(0, 0, 1).UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Zadatak
	for rows.Next() {
		z, err := scanZadatak(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// ZadaciPodrucja vraća zadatke vodočuvara na području koji su još otvoreni
// ili su obavljeni ili odbačeni od trenutka od, najstariji prvo
func (r *VodocuvarRepository) ZadaciPodrucja(ctx context.Context, area int, od time.Time) ([]models.Zadatak, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE area_id = ?
		AND (status = ? OR (status IN (?, ?) AND obavljeno_at >= ?)) ORDER BY zadano_at`,
		area, models.ZadatakOtvoren, models.ZadatakObavljen, models.ZadatakOdbacen, od.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Zadatak
	for rows.Next() {
		z, err := scanZadatak(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// ZadaciZaList vraća zadatke zaključene na listu, za karte obuhvata
func (r *VodocuvarRepository) ZadaciZaList(ctx context.Context, listID string) ([]models.Zadatak, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE list_id = ? ORDER BY zadano_at`, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Zadatak
	for rows.Next() {
		z, err := scanZadatak(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// ZadaciVodocuvara vraća zadatke vodočuvara, najnoviji prvo: sve otvorene i
// najviše limit zaključenih. Granica drži kratkim popis zadataka na stranici
// lista; otvoreni zadatak nikad ne smije izostati, pa nje se ne tiče.
func (r *VodocuvarRepository) ZadaciVodocuvara(ctx context.Context, userID string, limit int) ([]models.Zadatak, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE user_id = ?
		AND (status IN ('', ?) OR id IN (SELECT id FROM vodocuvarski_zadaci WHERE user_id = ? AND status NOT IN ('', ?)
			ORDER BY zadano_at DESC LIMIT ?))
		ORDER BY zadano_at DESC`, userID, models.ZadatakOtvoren, userID, models.ZadatakOtvoren, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Zadatak
	for rows.Next() {
		z, err := scanZadatak(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// ZadaciUMjesecu vraća zadatke vodočuvara čiji dan pada u razdoblje, sve statuse
func (r *VodocuvarRepository) ZadaciURazdoblju(ctx context.Context, userID string, od, do time.Time) ([]models.Zadatak, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+zadatakColumns+` FROM vodocuvarski_zadaci WHERE user_id = ? ORDER BY za, zadano_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Zadatak
	for rows.Next() {
		z, err := scanZadatak(rows)
		if err != nil {
			return nil, err
		}
		if dan := z.Dan(); !dan.Before(od) && dan.Before(do) {
			out = append(out, z)
		}
	}
	return out, rows.Err()
}

// ---- prilozi lista ----

// SavePrilog sprema prilog lista (fotografiju) u spremište sadržaja; opis
// priloga stoji na samom listu, a bajtovi se nalaze po otisku. Fotografija
// ide u kanal lista, pa na drugim čvorovima razina i rok pretplate vrijede
// za nju kao za list.
func (r *VodocuvarRepository) SavePrilog(ctx context.Context, listID, prilogID string, b []byte) error {
	_, err := spremiSadrzaj(ctx, "image/jpeg", b, sadrzaj.Veza{
		Entitet: EntityVodocuvarski, EntitetID: listID, Uloga: ulogaPriloga(prilogID), Kanal: r.kanalLista(ctx, listID)})
	return err
}

// kanalLista je kanal lista s površine; prazan kad lista nema
func (r *VodocuvarRepository) kanalLista(ctx context.Context, id string) string {
	l, err := r.Get(ctx, id)
	if err != nil || l == nil {
		return ""
	}
	return listChannel(l)
}

// ulogaPriloga je oznaka veze pod kojom prilog stoji u spremištu
func ulogaPriloga(id string) string { return "prilog:" + id }

// Prilog čita bajtove priloga; nil kad ih ovaj čvor nema
func (r *VodocuvarRepository) Prilog(ctx context.Context, prilogID string) ([]byte, error) {
	if spremiste == nil {
		return nil, nil
	}
	otisak := spremiste.OtisakPoUlozi(ctx, EntityVodocuvarski, ulogaPriloga(prilogID))
	if otisak == "" {
		return nil, nil
	}
	return ucitajSadrzaj(ctx, otisak), nil
}

// ---- izvornici ----

// GetIzvornik čita potpisani PDF lista; nil kad ga nema
func (r *VodocuvarRepository) GetIzvornik(ctx context.Context, listID string) (*models.IzvornikLista, error) {
	iz := models.IzvornikLista{ListID: listID}
	err := r.db.QueryRowContext(ctx, `SELECT otisak, bajtova, vrsta, sazetak, updated_at FROM vodocuvarski_izvornici WHERE list_id = ?`, listID).
		Scan(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, &iz.Sazetak, &iz.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ucitajPDF(ctx, &iz)
	return &iz, nil
}

// SaveIzvornik sprema potpisani PDF lista, s verzijom u knjizi
func (r *VodocuvarRepository) SaveIzvornik(ctx context.Context, iz *models.IzvornikLista) error {
	iz.UpdatedAt = time.Now().UTC()
	pdf := iz.PDF
	kanal, zapis := r.zapisIzvornika(ctx, iz)
	opis, err := spremiPDF(ctx, EntityVodocuvarski, iz.ListID, kanal, pdf, iz.Sazetak, iz.UpdatedAt)
	if err != nil {
		return err
	}
	iz.Otisak, iz.Bajtova, iz.Vrsta, iz.PDF = opis.Otisak, opis.Bajtova, opis.Vrsta, nil
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, izvornikListaUpsert, iz.ListID, iz.Otisak, iz.Bajtova, iz.Vrsta, iz.Sazetak, iz.UpdatedAt); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, kanal, EntityVodocuvarskiIzvornici, zapis, iz); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	iz.PDF = pdf
	return nil
}

// obrisiIzvornik briše izvornik lista u transakciji brisanja lista, ako ga
// ima, sa spomenikom u kanalu lista: kanal se ne čita iz tablice, jer lista
// u njoj više nema
func (r *VodocuvarRepository) obrisiIzvornik(ctx context.Context, tx *sql.Tx, l *models.VodocuvarskiList, iz *models.IzvornikLista) error {
	if iz == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM vodocuvarski_izvornici WHERE list_id = ?`, l.ID); err != nil {
		return err
	}
	_, err := r.rec.ArchiveIn(ctx, tx, listChannel(l), EntityVodocuvarskiIzvornici, l.ID, iz)
	return err
}
