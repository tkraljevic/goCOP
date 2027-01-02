package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// EntityUsers i EntityDuties su nazivi entiteta u knjizi verzija
const (
	EntityUsers  = "users"
	EntityDuties = "duties"
)

type UserRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
	// potpis: na računalu s ključem mreže izmjena računa ili dužnosti
	// dobiva potvrdu potpisanu ključem mreže (apply_potvrda_prava.go)
	potpis PotpisMreze
	// tko je osoba koja mijenja (Kao); verzije računa i zaduženja to nose u
	// knjizi, za Događanja. Prazno kad mijenja program sam (istek roka).
	tko uuid.UUID
	// potvrdio je osoba koja provodi zakašnjelo oduzimanje prava s popisa
	// promjena; ide u potpisanu potvrdu (apply_potvrda_kasne.go)
	potvrdio string
	// cekaDuznost javlja grešku kad dužnost čeka potvrdu, pa se ne smije mijenjati;
	// nil znači cekaPotvrdu
	cekaDuznost func(ctx context.Context, tx *sql.Tx, entitet, id string) error
}

// Kao vraća repozitorij čije verzije računa i zaduženja nose da ih je
// napisala osoba tko (models.IzmjenaZapisa)
func (r *UserRepository) Kao(tko uuid.UUID) *UserRepository {
	k := *r
	k.tko = tko
	return &k
}

// NewUserRepository traži Recorder: korisnici i zaduženja se sinkroniziraju
// između čvorova, pa svaki upis ostavlja verziju
func NewUserRepository(database *sql.DB, rec *ledger.Recorder) *UserRepository {
	return &UserRepository{db: database, rec: rec}
}

// PostaviPotpisMreze zadaje čime se potpisuju potvrde promjena prava na
// računalu s ključem mreže. Postavlja se pri pokretanju, prije prvog upisa.
func (r *UserRepository) PostaviPotpisMreze(p PotpisMreze) { r.potpis = p }

// zapisi upisuje verziju računa ili dužnosti i bilježi da je vlastita; na
// računalu s ključem mreže izmjena prava u istoj transakciji dobiva potvrdu
// potpisanu ključem mreže (potvrdiIzmjenu), pa vrijedi na svim računalima
// čim do njih stigne
func (r *UserRepository) zapisi(ctx context.Context, tx *sql.Tx, entitet, id string, sadrzaj any) (string, error) {
	return r.uKnjigu(ctx, tx, r.rec.Record, entitet, id, sadrzaj)
}

// arhiviraj je zapisi za spomenik
func (r *UserRepository) arhiviraj(ctx context.Context, tx *sql.Tx, entitet, id string, sadrzaj any) (string, error) {
	return r.uKnjigu(ctx, tx, r.rec.Archive, entitet, id, sadrzaj)
}

func (r *UserRepository) uKnjigu(ctx context.Context, tx *sql.Tx, upis func(context.Context, ledger.Execer, string, string, any) (string, error),
	entitet, id string, sadrzaj any) (string, error) {
	oznaka, err := upis(ctx, tx, entitet, id, r.sIzmjenom(sadrzaj))
	if err == nil {
		err = zapamtiVlastitu(ctx, tx, oznaka, drziKljuc(r.potpis))
	}
	if err == nil {
		err = potvrdiIzmjenu(ctx, tx, r.rec, r.potpis, oznaka, r.potvrdio)
	}
	return oznaka, err
}

// sIzmjenom dodaje verziji računa ili zaduženja tko ju je napisao. Polje
// ide i u verziju bez osobe (prazno), da ga knjiga zna kao poznato i ne
// prepiše iz prethodne verzije (ledger.spojiNepoznata).
func (r *UserRepository) sIzmjenom(sadrzaj any) any {
	var izmjena *models.IzmjenaZapisa
	if r.tko != uuid.Nil {
		izmjena = &models.IzmjenaZapisa{Tko: r.tko, Kad: time.Now().UTC()}
	}
	switch x := sadrzaj.(type) {
	case userVersion:
		x.Izmjena = izmjena
		return x
	case models.Duty:
		return dutyVersion{Duty: x, Izmjena: izmjena}
	case *models.Duty:
		return dutyVersion{Duty: *x, Izmjena: izmjena}
	}
	return sadrzaj
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// userColumns su stupci matičnog računa u stalnom redoslijedu. Jedan popis za
// sva čitanja: stupac dodan tablici ne može promaknuti jednom od njih.
const userColumns = `id, username, password_hash, full_name, title, is_global_admin,
	must_change_password, org_type, org_name, phone, mobile_phone, short_phone, short_mobile, email,
	is_active, last_login_at, created_at, updated_at,
	pin_adresa_potvrdena, pin_adresa_potvrdio, pin_adresa_potvrdena_kad, odlazak, odlazak_dan`

// userColumnsOf vraća isti popis s prefiksom tablice, za upite sa spajanjem
func userColumnsOf(prefix string) string {
	parts := strings.Split(userColumns, ",")
	for i, c := range parts {
		parts[i] = prefix + "." + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}

type rowScanner interface {
	Scan(dest ...any) error
}

// scanUser čita jedan red u redoslijedu userColumns
func scanUser(row rowScanner) (models.User, error) {
	var u models.User
	var idStr, orgType string
	var title, orgName, phone, mobile, short, shortMobile, email sql.NullString
	var isAdmin, mustChange, isActive int
	var lastLogin, potvrdeno, odlazakDan sql.NullTime
	var odlazak string

	err := row.Scan(
		&idStr, &u.Username, &u.PasswordHash, &u.FullName, &title, &isAdmin,
		&mustChange, &orgType, &orgName, &phone, &mobile, &short, &shortMobile, &email,
		&isActive, &lastLogin, &u.CreatedAt, &u.UpdatedAt,
		&u.PINAdresaPotvrdena, &u.PINAdresuPotvrdio, &potvrdeno, &odlazak, &odlazakDan)
	if err != nil {
		return u, err
	}
	u.ID, _ = uuid.Parse(idStr)
	u.Title, u.OrgName, u.Phone = title.String, orgName.String, phone.String
	u.MobilePhone, u.ShortPhone, u.Email = mobile.String, short.String, email.String
	u.ShortMobile = shortMobile.String
	u.OrgType = models.OrgType(orgType)
	u.IsGlobalAdmin, u.MustChangePassword, u.IsActive = isAdmin != 0, mustChange != 0, isActive != 0
	if lastLogin.Valid {
		t := lastLogin.Time.UTC()
		u.LastLoginAt = &t
	}
	if potvrdeno.Valid {
		t := potvrdeno.Time.UTC()
		u.PINAdresaPotvrdenaKad = &t
	}
	u.Odlazak = models.RazlogOdlaska(odlazak)
	if odlazakDan.Valid {
		t := odlazakDan.Time.UTC()
		u.OdlazakDan = &t
	}
	return u, nil
}

// userVersion je oblik korisnika u knjizi verzija.
//
// Lozinka nikad ne ide u JSON prema pregledniku, pa je models.User skriva.
// Između čvorova ipak mora putovati: svaki je čvor puna kopija i osoba se
// mora moći prijaviti na bilo koji od njih, pa i kad središnji padne. Putuje
// bcrypt sažetak, kroz uzajamno autenticiran kanal između članova mreže.
type userVersion struct {
	models.User
	PasswordHash string `json:"password_hash"`
	// Izmjena je tko je napisao ovu verziju (models.IzmjenaZapisa)
	Izmjena *models.IzmjenaZapisa `json:"izmjena,omitempty"`
}

// dutyVersion je oblik zaduženja u knjizi verzija: zaduženje i tko je
// napisao verziju
type dutyVersion struct {
	models.Duty
	Izmjena *models.IzmjenaZapisa `json:"izmjena,omitempty"`
}

func versionOfUser(u models.User) userVersion {
	return userVersion{User: u, PasswordHash: u.PasswordHash}
}

// getUserTx čita korisnika (bez zaduženja) unutar transakcije — za verziju
func getUserTx(ctx context.Context, q rowQuerier, id string) (models.User, error) {
	return scanUser(q.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id = ?", id))
}

// getDutyTx čita jedno zaduženje unutar transakcije — za verziju
func getDutyTx(ctx context.Context, q rowQuerier, id string) (models.Duty, error) {
	var d models.Duty
	var idStr, userID, role, scope string
	var sectorID, sectionCodes, reason, assignedBy sql.NullString
	var areaID sql.NullInt64
	var expiresAt sql.NullTime
	var isPrimary, isTemp, isActive, sObranom int
	var ovisiO string

	err := q.QueryRowContext(ctx, `
		SELECT id, user_id, title, role, scope_type, sector_id, area_id, section_codes,
		       is_primary, is_temporary, reason, assigned_by, created_at, expires_at, is_active,
		       rok, istece_s_obranom, ovisi_o
		FROM duties WHERE id = ?`, id).Scan(
		&idStr, &userID, &d.Title, &role, &scope, &sectorID, &areaID, &sectionCodes,
		&isPrimary, &isTemp, &reason, &assignedBy, &d.CreatedAt, &expiresAt, &isActive,
		&d.Rok, &sObranom, &ovisiO)
	if err != nil {
		return d, err
	}
	d.ID, _ = uuid.Parse(idStr)
	d.UserID, _ = uuid.Parse(userID)
	d.Role, d.ScopeType = models.Role(role), models.ScopeType(scope)
	if sectorID.Valid {
		v := sectorID.String
		d.SectorID = &v
	}
	if areaID.Valid {
		v := int(areaID.Int64)
		d.AreaID = &v
	}
	d.SectionCodes = sectionCodes.String
	d.Reason = reason.String
	if assignedBy.Valid {
		if parsed, err := uuid.Parse(assignedBy.String); err == nil {
			d.AssignedBy = &parsed
		}
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		d.ExpiresAt = &t
	}
	d.IsPrimary, d.IsTemporary, d.IsActive = isPrimary != 0, isTemp != 0, isActive != 0
	d.IsticeSObranom, d.OvisiO = sObranom != 0, ovisiOIzZapisa(ovisiO)
	return d, nil
}

// GetDuty čita jedno zaduženje, aktivno ili opozvano
func (r *UserRepository) GetDuty(id uuid.UUID) (*models.Duty, error) {
	d, err := getDutyTx(context.Background(), r.db, id.String())
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// zapisiDuznost ostavlja verziju zaduženja id i onih kojima je zbog njega
// prestala primarna dužnost, i usklađuje račun; prije je taj račun prije izmjene
func (r *UserRepository) zapisiDuznost(ctx context.Context, tx *sql.Tx, id string, demoted []string, prije racuniPrije) error {
	err := r.recordDuties(ctx, tx, append(demoted, id))
	if err == nil {
		err = uskladiRacune(ctx, tx, r.rec, r.potpis, id, prije)
	}
	return err
}

// recordDuties ostavlja verziju za svako navedeno zaduženje, kakvo je na
// površini. Zaduženje za koje čeka potvrda promjene prava ne mijenja se.
func (r *UserRepository) recordDuties(ctx context.Context, tx *sql.Tx, ids []string) error {
	ceka := r.cekaDuznost
	if ceka == nil {
		ceka = cekaPotvrdu
	}
	for _, id := range ids {
		if err := ceka(ctx, tx, EntityDuties, id); err != nil {
			return err
		}
		d, err := getDutyTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := r.zapisi(ctx, tx, EntityDuties, id, d); err != nil {
			return err
		}
	}
	return nil
}

func idsOf(ctx context.Context, q db.Execer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetUserByID dohvaća korisnika po ID-u zajedno sa svim njegovim funkcijama (duties)
func (r *UserRepository) GetUserByID(id uuid.UUID) (*models.User, error) {
	u, err := scanUser(r.db.QueryRow("SELECT "+userColumns+" FROM users WHERE id = ?", id.String()))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("greška pri dohvatu korisnika: %w", err)
	}

	// Učitaj sve funkcije i zaduženja. Prava se odlučuju i po dužnostima
	// osobe, pa račun bez pročitanih dužnosti ne vraća se kao da ih nema.
	duties, err := r.GetDutiesForUser(u.ID)
	if err != nil {
		return nil, fmt.Errorf("greška pri dohvatu dužnosti korisnika: %w", err)
	}
	u.Duties = duties

	return &u, nil
}

// normalizirajIme svodi ime i prezime na mala slova s po jednim razmakom;
// slova s kvačicama ostaju različita.
func normalizirajIme(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// RacuniPoPunomImenu vraća postojeće (aktivne i isključene, bez obrisanih)
// račune čije se ime i prezime poklapa sa zadanim bez obzira na velika slova
// i višestruke razmake; slova s kvačicama su različita.
func (r *UserRepository) RacuniPoPunomImenu(fullName string) ([]models.User, error) {
	cilj := normalizirajIme(fullName)
	if cilj == "" {
		return nil, nil
	}
	rows, err := r.db.Query(`SELECT id, username, full_name, is_active FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("provjera imena korisnika: %w", err)
	}
	defer rows.Close()
	var out []models.User
	for rows.Next() {
		var u models.User
		var aktivan int
		if err := rows.Scan(&u.ID, &u.Username, &u.FullName, &aktivan); err != nil {
			return nil, fmt.Errorf("čitanje korisnika pri provjeri imena: %w", err)
		}
		if normalizirajIme(u.FullName) != cilj {
			continue
		}
		u.IsActive = aktivan != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

// GetUserByUsername dohvaća korisnika po korisničkom imenu
func (r *UserRepository) GetUserByUsername(username string) (*models.User, error) {
	u, err := scanUser(r.db.QueryRow(
		"SELECT "+userColumns+" FROM users WHERE username = ? COLLATE NOCASE", username))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("greška pri dohvatu korisnika: %w", err)
	}

	duties, err := r.GetDutiesForUser(u.ID)
	if err == nil {
		u.Duties = duties
	}

	return &u, nil
}

// PodrucjeDuznosti vraća branjeno područje iz dužnosti osobe, i kad je
// dužnost neaktivna. Umirovljenom vodočuvaru dužnosti stoje ugašene, a
// njegova povijest i dalje pripada području na kojem ju je stekao; popis
// korisnika učitava samo aktivne dužnosti, pa se ovdje čita izravno.
func (r *UserRepository) PodrucjeDuznosti(ctx context.Context, userID string) int {
	var area int
	err := r.db.QueryRowContext(ctx, `SELECT area_id FROM duties WHERE user_id = ? AND area_id IS NOT NULL AND area_id > 0
		ORDER BY is_primary DESC, is_active DESC, created_at LIMIT 1`, userID).Scan(&area)
	if err != nil {
		return 0
	}
	return area
}

// StanjeBezEposte je filtar popisa djelatnika uz stanja računa: aktivni
// računi kojima PIN za prijavu izvana nema kamo ići — bez adrese e-pošte,
// s adresom izvan dopuštene domene koju administrator nije potvrdio
// (ListUsersDomena) ili s adresom koju ima još jedan aktivni račun
const StanjeBezEposte models.AccountState = "BEZ_EPOSTE"

// StanjeUkljucen je filtar svih računa koji se smiju prijaviti, i onih koji
// se još nisu prijavili: sve osim isključenih (AccountDisabled)
const StanjeUkljucen models.AccountState = "UKLJUCEN"

// StanjeCekaLozinku je filtar računa koji pri sljedećoj prijavi moraju
// promijeniti lozinku (kartica Djelatnici na ulazu u Administraciju)
const StanjeCekaLozinku models.AccountState = "CEKA_LOZINKU"

// ListUsers vraća korisnike, opcionalno filtrirane po sektoru, području,
// ulozi, stanju računa (ili StanjeBezEposte) ili tekstu pretrage. Uz
// StanjeBezEposte domena se ne provjerava; za to je ListUsersDomena.
func (r *UserRepository) ListUsers(sectorID string, areaID int, role, search, status string) ([]models.User, error) {
	return r.ListUsersDomena(sectorID, areaID, role, search, status, "")
}

// ListUsersDomena je ListUsers u kojem filtar StanjeBezEposte hvata i
// aktivne račune čija adresa nije u domeni na koju ide PIN (domena bez @,
// npr. voda.hr; prazno = ne provjerava se)
func (r *UserRepository) ListUsersDomena(sectorID string, areaID int, role, search, status, domena string) ([]models.User, error) {
	query := `
		SELECT DISTINCT ` + userColumnsOf("u") + `
		FROM users u
		LEFT JOIN duties d ON u.id = d.user_id AND d.is_active = 1
			AND (d.expires_at IS NULL OR d.expires_at > CURRENT_TIMESTAMP)
		WHERE 1=1
	`
	var args []any

	if sectorID != "" {
		if sectorID == "DIREKCIJA" {
			query += " AND (d.sector_id = 'DIREKCIJA' OR u.org_name LIKE '%Direkcija%' OR d.role IN ('NATIONAL_LEADER', 'NATIONAL_DEPUTY', 'GLOBAL_ADMIN'))"
		} else {
			query += " AND d.sector_id = ?"
			args = append(args, sectorID)
		}
	}
	if areaID > 0 {
		query += " AND d.area_id = ?"
		args = append(args, areaID)
	}
	if role != "" {
		if role == "GLOBAL_ADMIN" {
			query += " AND (u.is_global_admin = 1 OR d.role = 'GLOBAL_ADMIN')"
		} else {
			query += " AND d.role = ?"
			args = append(args, role)
		}
	}
	uvjet, argumenti := uvjetStanja(models.AccountState(status), domena)
	query += uvjet
	args = append(args, argumenti...)
	if s := strings.TrimSpace(search); s != "" {
		searchLike := uzorakPretrage(s)
		query += ` AND (
			mala_slova(u.full_name) LIKE ? OR
			mala_slova(u.username) LIKE ? OR
			mala_slova(u.title) LIKE ? OR
			mala_slova(u.org_name) LIKE ? OR
			mala_slova(u.phone) LIKE ? OR
			mala_slova(u.mobile_phone) LIKE ? OR
			mala_slova(u.short_phone) LIKE ? OR
			mala_slova(u.short_mobile) LIKE ? OR
			mala_slova(u.email) LIKE ? OR
			mala_slova(d.title) LIKE ? OR
			mala_slova(d.section_codes) LIKE ?
		)`
		for i := 0; i < 11; i++ {
			args = append(args, searchLike)
		}
	}

	query += " ORDER BY u.full_name ASC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("greška pri listanju korisnika: %w", err)
	}
	defer rows.Close()

	var users []models.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("greška pri čitanju reda: %w", err)
		}

		duties, _ := r.GetDutiesForUser(u.ID)
		u.Duties = duties

		users = append(users, u)
	}
	poAbecedi(users)
	return users, rows.Err()
}

// uvjetStanja je uvjet SQL-a za filtar stanja računa: isti izraz kao
// models.User.AccountState, uz StanjeBezEposte i StanjeUkljucen
func uvjetStanja(status models.AccountState, domena string) (string, []any) {
	if u, ok := uvjetiStanja[status]; ok {
		return u, nil
	}
	if status == StanjeBezEposte {
		// isti uvjeti kao DrugiKorak.adresaZaPIN: prazna, tuđa domena bez
		// potvrde administratora, zajednička s drugim aktivnim računom
		dom := strings.ToLower(strings.TrimSpace(domena))
		return ` AND u.is_active = 1 AND (
			TRIM(COALESCE(u.email, '')) = ''
			OR (? <> '' AND substr(lower(trim(u.email)), -(length(?) + 1)) <> '@' || ?
				AND lower(trim(u.pin_adresa_potvrdena)) <> lower(trim(u.email)))
			OR EXISTS (SELECT 1 FROM users o WHERE o.id <> u.id AND o.is_active = 1
				AND lower(trim(o.email)) = lower(trim(u.email))))`, []any{dom, dom, dom}
	}
	return "", nil
}

// uvjetiStanja su uvjeti SQL-a za stanja računa bez parametara
var uvjetiStanja = map[models.AccountState]string{
	models.AccountDisabled: " AND u.is_active = 0",
	StanjeIzvanSluzbe:      " AND u.is_active = 0 AND u.odlazak <> ''",
	StanjeUkljucen:         " AND u.is_active = 1",
	models.AccountPending:  " AND u.is_active = 1 AND u.last_login_at IS NULL",
	models.AccountActive:   " AND u.is_active = 1 AND u.last_login_at IS NOT NULL",
	StanjeCekaLozinku:      " AND u.must_change_password = 1",
}

// poAbecedi slaže osobe po hrvatskoj abecedi: SQLite slaže po bajtovima, pa
// bi Čačić, Šimić i Živković došli iza Zorića
func poAbecedi(users []models.User) {
	c := collate.New(language.Croatian)
	sort.SliceStable(users, func(i, j int) bool { return c.CompareString(users[i].FullName, users[j].FullName) < 0 })
}

// stalniIdentitetKorisnika daje novom korisniku isti identifikator koji bi
// mu dao seed: iz korisničkog imena, pa ista osoba upisana na dva čvora
// ima jedan identitet i ništa je poslije ne treba prekodirati. Kad je taj
// identifikator već nečiji — u tablici ili u knjizi verzija (obrisan račun,
// račun preimenovan s tog imena) — dobije nasumični: tuđa povijest se ne
// smije probuditi pod novom osobom.
func stalniIdentitetKorisnika(ctx context.Context, tx *sql.Tx, username string) (uuid.UUID, error) {
	id := db.StableID("user", username)
	var zauzeto int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE id = ?) +
		(SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ?)`,
		id.String(), EntityUsers, id.String()).Scan(&zauzeto); err != nil {
		return uuid.Nil, fmt.Errorf("provjera identiteta korisnika: %w", err)
	}
	if zauzeto == 0 {
		return id, nil
	}
	return uuid.NewV7()
}

// CreateUser sprema korisnika i njegovu početnu funkciju. Korisnik bez
// identifikatora dobije stalni, iz korisničkog imena.
func (r *UserRepository) CreateUser(u *models.User, initialDuty *models.Duty) error {
	now := time.Now().UTC()
	u.CreatedAt = now
	u.UpdatedAt = now

	isActiveInt := 0
	if u.IsActive {
		isActiveInt = 1
	}
	isAdminInt := 0
	if u.IsGlobalAdmin {
		isAdminInt = 1
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if u.ID == uuid.Nil {
		if u.ID, err = stalniIdentitetKorisnika(context.Background(), tx, u.Username); err != nil {
			return err
		}
	}

	mustChangeInt := 1
	if !u.MustChangePassword {
		mustChangeInt = 0
	}

	_, err = tx.Exec(`
		INSERT INTO users (
			id, username, password_hash, full_name, title, is_global_admin,
			must_change_password, org_type, org_name, phone, mobile_phone, short_phone, short_mobile, email,
			is_active, created_at, updated_at,
			pin_adresa_potvrdena, pin_adresa_potvrdio, pin_adresa_potvrdena_kad, odlazak, odlazak_dan
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		u.ID.String(), u.Username, u.PasswordHash, u.FullName, u.Title, isAdminInt,
		mustChangeInt, string(u.OrgType), u.OrgName, u.Phone, u.MobilePhone, u.ShortPhone, u.ShortMobile, u.Email,
		isActiveInt, u.CreatedAt, u.UpdatedAt,
		u.PINAdresaPotvrdena, u.PINAdresuPotvrdio, nullTime(u.PINAdresaPotvrdenaKad), string(u.Odlazak), nullTime(u.OdlazakDan),
	)
	if err != nil {
		return fmt.Errorf("greška pri unosu korisnika: %w", err)
	}

	if initialDuty != nil {
		if initialDuty.ID == uuid.Nil {
			initialDuty.ID, _ = uuid.NewV7()
		}
		initialDuty.UserID = u.ID
		initialDuty.CreatedAt = now
		initialDuty.IsActive = true

		_, err = tx.Exec(`
			INSERT INTO duties (
				id, user_id, title, role, scope_type, sector_id, area_id, section_codes,
				is_primary, is_temporary, reason, assigned_by, created_at, expires_at, is_active,
				rok, istece_s_obranom, ovisi_o
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, 1, ?, ?, ?)
		`,
			initialDuty.ID.String(), initialDuty.UserID.String(), initialDuty.Title,
			string(initialDuty.Role), string(initialDuty.ScopeType), initialDuty.SectorID,
			initialDuty.AreaID, initialDuty.SectionCodes, initialDuty.IsTemporary, initialDuty.Reason,
			initialDuty.AssignedBy, initialDuty.CreatedAt, nullTime(initialDuty.ExpiresAt),
			nullTime(initialDuty.Rok), boolInt(initialDuty.IsticeSObranom), ovisiOZapis(initialDuty.OvisiO),
		)
		if err != nil {
			return fmt.Errorf("greška pri unosu funkcije: %w", err)
		}
	}

	ctx := context.Background()
	if _, err := r.zapisi(ctx, tx, EntityUsers, u.ID.String(), versionOfUser(*u)); err != nil {
		return err
	}
	if initialDuty != nil {
		if _, err := r.zapisi(ctx, tx, EntityDuties, initialDuty.ID.String(), initialDuty); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// UpdateUser ažurira profil korisnika. Zadnja stalna uprava ne može se ni skinuti ni
// isključiti (ErrZadnjiAdministrator).
func (r *UserRepository) UpdateUser(u *models.User) error {
	ctx := context.Background()
	tx, err := r.pocniIzmjenu(ctx, EntityUsers, u.ID.String())
	if err != nil {
		return err
	}
	defer tx.Rollback()
	nije := oznakaNijeSkinuta
	if !u.IsActive {
		nije = racunNijeIskljucen
	}
	return uzUpravu(ctx, tx, nije, func() error { return r.izmijeniRacun(ctx, tx, u) })
}

// izmijeniRacun je UpdateUser u transakciji pozivatelja
func (r *UserRepository) izmijeniRacun(ctx context.Context, tx *sql.Tx, u *models.User) error {
	isActiveInt, isAdminInt := boolToInt(u.IsActive), boolToInt(u.IsGlobalAdmin)
	// Oznaka obavezne promjene ide sa zapisom: lozinku tuđeg računa
	// postavljenu u obrascu osoba mora zamijeniti, kao i poništenu
	mustChangeInt := boolToInt(u.MustChangePassword)
	var err error
	if u.UpdatedAt, err = vrijemeNoveIzmjene(ctx, tx, u.ID.String()); err != nil {
		return err
	}

	var query string
	var args []any

	if u.PasswordHash != "" {
		query = `
			UPDATE users SET
				username = ?, password_hash = ?, full_name = ?, title = ?,
				is_global_admin = ?, org_type = ?, org_name = ?, phone = ?,
				mobile_phone = ?, short_phone = ?, short_mobile = ?, email = ?, is_active = ?, updated_at = ?,
				pin_adresa_potvrdena = ?, pin_adresa_potvrdio = ?, pin_adresa_potvrdena_kad = ?,
				must_change_password = ?, odlazak = ?, odlazak_dan = ?
			WHERE id = ?
		`
		args = []any{
			u.Username, u.PasswordHash, u.FullName, u.Title,
			isAdminInt, string(u.OrgType), u.OrgName, u.Phone,
			u.MobilePhone, u.ShortPhone, u.ShortMobile, u.Email, isActiveInt, u.UpdatedAt,
			u.PINAdresaPotvrdena, u.PINAdresuPotvrdio, nullTime(u.PINAdresaPotvrdenaKad),
			mustChangeInt, string(u.Odlazak), nullTime(u.OdlazakDan), u.ID.String(),
		}
	} else {
		query = `
			UPDATE users SET
				username = ?, full_name = ?, title = ?,
				is_global_admin = ?, org_type = ?, org_name = ?, phone = ?,
				mobile_phone = ?, short_phone = ?, short_mobile = ?, email = ?, is_active = ?, updated_at = ?,
				pin_adresa_potvrdena = ?, pin_adresa_potvrdio = ?, pin_adresa_potvrdena_kad = ?,
				must_change_password = ?, odlazak = ?, odlazak_dan = ?
			WHERE id = ?
		`
		args = []any{
			u.Username, u.FullName, u.Title,
			isAdminInt, string(u.OrgType), u.OrgName, u.Phone,
			u.MobilePhone, u.ShortPhone, u.ShortMobile, u.Email, isActiveInt, u.UpdatedAt,
			u.PINAdresaPotvrdena, u.PINAdresuPotvrdio, nullTime(u.PINAdresaPotvrdenaKad),
			mustChangeInt, string(u.Odlazak), nullTime(u.OdlazakDan), u.ID.String(),
		}
	}

	_, err = tx.Exec(query, args...)
	if err != nil {
		return err
	}

	// Verzija nosi stanje s površine (uključivo lozinku koja se nije mijenjala)
	return r.zapisiRacun(ctx, tx, u.ID.String())
}

// RacunObrisan javlja je li račun obrisan: nema ga među računima, a zadnja
// verzija u knjizi ga briše. Račun koji još nije stigao s drugog računala,
// ili je u knjizi, a još nije među računima, nije obrisan.
func (r *UserRepository) RacunObrisan(id uuid.UUID) (bool, error) {
	ctx := context.Background()
	obrisan := false
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // ne čeka tuđi upis
	if err == nil {
		defer tx.Rollback()
		obrisan, err = zapisObrisan(ctx, tx, EntityUsers, id.String())
	}
	if err != nil {
		return false, fmt.Errorf("greška pri provjeri brisanja korisnika: %w", err)
	}
	return obrisan, nil
}

// DeleteUser uklanja korisnika i sva zaduženja s površine; u knjizi ostaju
// arhivirani. Sesije su lokalne i ne sinkroniziraju se, pa se samo brišu.
func (r *UserRepository) DeleteUser(id uuid.UUID) error {
	ctx := context.Background()
	tx, err := r.pocniIzmjenu(ctx, EntityUsers, id.String())
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return uzUpravu(ctx, tx, racunNijeObrisan, func() error { return r.obrisiKorisnika(ctx, tx, id) })
}

// obrisiKorisnika je DeleteUser u transakciji pozivatelja
func (r *UserRepository) obrisiKorisnika(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	current, err := getUserTx(ctx, tx, id.String())
	if err == sql.ErrNoRows {
		return fmt.Errorf("korisnik nije pronađen")
	}
	if err != nil {
		return err
	}

	if err := r.spomeniciDuznosti(ctx, tx, id.String()); err != nil {
		return err
	}

	_, _ = tx.Exec("DELETE FROM duties WHERE user_id = ?", id.String())
	_, _ = tx.Exec("DELETE FROM sessions WHERE user_id = ?", id.String())
	if _, err := tx.Exec("DELETE FROM users WHERE id = ?", id.String()); err != nil {
		return fmt.Errorf("greška pri brisanju korisnika: %w", err)
	}

	_, err = r.arhiviraj(ctx, tx, EntityUsers, id.String(), versionOfUser(current))
	return err
}

// spomeniciDuznosti bilježi brisanje svih dužnosti korisnika: onih na
// površini, s retkom s površine, i onih koje su u knjizi žive, a na površini
// ih nema, s njihovom zadnjom verzijom. Inače bi dužnost koja je samo u
// knjizi ostala živa, a drugi čvorovi i obnova površine čekali bi joj
// korisnika zauvijek.
func (r *UserRepository) spomeniciDuznosti(ctx context.Context, tx *sql.Tx, korisnik string) error {
	dutyIDs, err := idsOf(ctx, tx, "SELECT id FROM duties WHERE user_id = ?", korisnik)
	for _, dutyID := range dutyIDs {
		var d models.Duty
		if err == nil {
			d, err = getDutyTx(ctx, tx, dutyID)
		}
		if err == nil {
			_, err = r.arhiviraj(ctx, tx, EntityDuties, dutyID, d)
		}
	}
	if err != nil {
		return err
	}
	return arhivirajSamoUKnjizi(ctx, tx, r.rec, vezaDuznostiKorisnika, korisnik)
}

// AddDuty dodaje novu funkciju ili zaduženje (stalno ili privremena ispomoć)
func (r *UserRepository) AddDuty(d *models.Duty) error {
	if d.ID == uuid.Nil {
		newID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		d.ID = newID
	}
	d.CreatedAt = time.Now().UTC()
	d.IsActive = true

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ctx := context.Background()
	prije := procitajPrije(ctx, tx, r.rec, r.potpis, d.UserID.String())
	demoted, err := skiniPrimarne(ctx, tx, d)
	if err == nil {
		err = upisiNovuDuznost(ctx, tx, d)
	}
	if err == nil {
		err = r.zapisiDuznost(ctx, tx, d.ID.String(), demoted, prije)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// skiniPrimarne: kad je zaduženje d primarno, ostala zaduženja istog računa to
// više nisu. Vraća ona kojima se stanje promijenilo, jer im treba nova verzija.
// Opozvana se ne diraju: ne prikazuju se kao primarna, a o njima nema što zapisati.
// Istekla da, jer se mogu produžiti.
func skiniPrimarne(ctx context.Context, tx *sql.Tx, d *models.Duty) ([]string, error) {
	if !d.IsPrimary {
		return nil, nil
	}
	demoted, err := idsOf(ctx, tx, "SELECT id FROM duties WHERE user_id = ? AND is_primary = 1 AND is_active = 1 AND id IS NOT ?", d.UserID.String(), d.ID.String())
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE duties SET is_primary = 0 WHERE user_id = ? AND is_active = 1 AND id IS NOT ?", d.UserID.String(), d.ID.String())
	}
	return demoted, err
}

// upisiNovuDuznost stavlja novo zaduženje na površinu
func upisiNovuDuznost(ctx context.Context, tx *sql.Tx, d *models.Duty) error {
	var byStr *string
	if d.AssignedBy != nil {
		s := d.AssignedBy.String()
		byStr = &s
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO duties (
			id, user_id, title, role, scope_type, sector_id, area_id, section_codes,
			is_primary, is_temporary, reason, assigned_by, created_at, expires_at, is_active,
			rok, istece_s_obranom, ovisi_o
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)
	`,
		d.ID.String(), d.UserID.String(), d.Title, string(d.Role), string(d.ScopeType),
		d.SectorID, d.AreaID, d.SectionCodes, boolInt(d.IsPrimary), boolInt(d.IsTemporary),
		d.Reason, byStr, d.CreatedAt, nullTime(d.ExpiresAt),
		nullTime(d.Rok), boolInt(d.IsticeSObranom), ovisiOZapis(d.OvisiO),
	)
	if err != nil {
		return fmt.Errorf("greška pri spremanju dužnosti: %w", bezRacuna(ctx, tx, d.UserID.String(), err))
	}
	return nil
}

// UpdateDuty mijenja postojeće zaduženje u mjestu: naziv, ulogu, doseg,
// dionice, trajanje. Zaduženje zadržava ID i tko ga je dodijelio, a svaka
// izmjena ostavlja verziju u knjizi.
func (r *UserRepository) UpdateDuty(d *models.Duty) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ctx := context.Background()
	return uzUpravu(ctx, tx, duznostNijeIzmijenjena, func() error { return r.izmijeniDuznost(ctx, tx, d) })
}

// izmijeniDuznost je UpdateDuty u transakciji pozivatelja
func (r *UserRepository) izmijeniDuznost(ctx context.Context, tx *sql.Tx, d *models.Duty) error {
	prije := procitajPrijeDuznosti(ctx, tx, r.rec, r.potpis, d.ID.String())
	demoted, err := skiniPrimarne(ctx, tx, d)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`
		UPDATE duties SET title = ?, role = ?, scope_type = ?, sector_id = ?, area_id = ?, section_codes = ?,
		       is_primary = ?, is_temporary = ?, reason = ?, expires_at = ?,
		       rok = ?, istece_s_obranom = ?, ovisi_o = ?
		WHERE id = ?`,
		d.Title, string(d.Role), string(d.ScopeType), d.SectorID, d.AreaID, d.SectionCodes,
		boolInt(d.IsPrimary), boolInt(d.IsTemporary), d.Reason, nullTime(d.ExpiresAt),
		nullTime(d.Rok), boolInt(d.IsticeSObranom), ovisiOZapis(d.OvisiO), d.ID.String())
	if err != nil {
		return fmt.Errorf("greška pri spremanju dužnosti: %w", err)
	}
	return r.zapisiDuznost(ctx, tx, d.ID.String(), demoted, prije)
}

// RevokeDuty opoziva funkciju ili privremenu ispomoć
func (r *UserRepository) RevokeDuty(id uuid.UUID) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ctx := context.Background()
	return uzUpravu(ctx, tx, duznostNijeOpozvana, func() error { return r.opozoviDuznost(ctx, tx, id) })
}

// opozoviDuznost je RevokeDuty u transakciji pozivatelja
func (r *UserRepository) opozoviDuznost(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	prije := procitajPrijeDuznosti(ctx, tx, r.rec, r.potpis, id.String())
	_, err := tx.ExecContext(ctx, "UPDATE duties SET is_active = 0 WHERE id = ?", id.String())
	if err == nil {
		err = r.zapisiDuznost(ctx, tx, id.String(), nil, prije)
	}
	if err == nil {
		err = obnoviOpozvane(ctx, tx, []string{id.String()})
	}
	return err
}

// obnoviOpozvane stavlja na površinu upravo opozvane dužnosti kakve su po knjizi. Kad je
// opoziv konačan, izmjene s ovog računala koje su dotad čekale potvrdu više ne vrijede,
// pa dužnost ostaje zapisana s istom ulogom i rokom kao na drugim računalima.
func obnoviOpozvane(ctx context.Context, tx *sql.Tx, ids []string) error {
	for _, id := range ids {
		if err := obnoviZapis(ctx, tx, EntityDuties, id); err != nil {
			return err
		}
	}
	return nil
}

// GetDutiesForUser dohvaća sve aktivne funkcije korisnika
func (r *UserRepository) GetDutiesForUser(userID uuid.UUID) ([]models.Duty, error) {
	return r.dutiesForUser(userID, `is_active = 1 AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)`, `is_primary DESC, created_at ASC`)
}

// danOpoziva je VrijemeOpoziva za prikaz: bez njega (nil) zaduženje se i dalje prikaže
func (r *UserRepository) danOpoziva(id uuid.UUID) *time.Time {
	t, zna, err := r.VrijemeOpoziva(id)
	if err != nil {
		log.Printf("dužnosti: vrijeme opoziva dužnosti %s: %v", id, err)
	}
	if !zna {
		return nil
	}
	return &t
}

// GetPastDutiesForUser dohvaća opozvana i istekla zaduženja, najnovije prvo:
// povijest koja ostaje kad se zaduženje makne s profila
func (r *UserRepository) GetPastDutiesForUser(userID uuid.UUID) ([]models.PrijasnjeZaduzenje, error) {
	duties, err := r.dutiesForUser(userID, `(is_active = 0 OR (expires_at IS NOT NULL AND expires_at <= CURRENT_TIMESTAMP))`, `created_at DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]models.PrijasnjeZaduzenje, 0, len(duties))
	for _, d := range duties {
		pz := models.PrijasnjeZaduzenje{Duty: d}
		if !d.IsActive {
			pz.OpozvanoAt = r.danOpoziva(d.ID)
		}
		out = append(out, pz)
	}
	return out, nil
}

func (r *UserRepository) dutiesForUser(userID uuid.UUID, uvjet, redoslijed string) ([]models.Duty, error) {
	rows, err := r.db.Query(`
		SELECT id, user_id, title, role, scope_type, sector_id, area_id, section_codes,
		       is_primary, is_temporary, reason, assigned_by, created_at, expires_at, is_active,
		       rok, istece_s_obranom, ovisi_o
		FROM duties
		WHERE user_id = ? AND `+uvjet+`
		ORDER BY `+redoslijed, userID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var duties []models.Duty
	for rows.Next() {
		var d models.Duty
		var idStr, userStr, sectorStr, sectionStr, byStr, reasonStr sql.NullString
		var areaInt sql.NullInt64
		var isPrimaryInt, isTempInt, isActiveInt, sObranomInt int
		var ovisiO string

		err := rows.Scan(
			&idStr, &userStr, &d.Title, &d.Role, &d.ScopeType, &sectorStr, &areaInt,
			&sectionStr, &isPrimaryInt, &isTempInt, &reasonStr, &byStr,
			&d.CreatedAt, &d.ExpiresAt, &isActiveInt,
			&d.Rok, &sObranomInt, &ovisiO,
		)
		if err != nil {
			return nil, err
		}

		d.ID, _ = uuid.Parse(idStr.String)
		d.UserID, _ = uuid.Parse(userStr.String)
		d.IsPrimary = isPrimaryInt == 1
		d.IsTemporary = isTempInt == 1
		d.IsActive = isActiveInt == 1
		d.IsticeSObranom, d.OvisiO = sObranomInt == 1, ovisiOIzZapisa(ovisiO)
		if reasonStr.Valid {
			d.Reason = reasonStr.String
		}
		if sectorStr.Valid {
			s := sectorStr.String
			d.SectorID = &s
		}
		if areaInt.Valid {
			a := int(areaInt.Int64)
			d.AreaID = &a
		}
		if sectionStr.Valid {
			d.SectionCodes = sectionStr.String
		}
		if byStr.Valid {
			byID, _ := uuid.Parse(byStr.String)
			d.AssignedBy = &byID
		}

		duties = append(duties, d)
	}

	return duties, rows.Err()
}

// GetUserPermissions izračunava ukupne ovlasti korisnika iz svih njegovih dužnosti
func (r *UserRepository) GetUserPermissions(userID uuid.UUID) (*models.UserPermissions, error) {
	u, err := r.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, fmt.Errorf("korisnik ne postoji")
	}

	return models.NewUserPermissions(*u), nil
}

// ListSectors vraća sve sektore
// GlobalAdminContact vraća ime, telefon i e-poštu glavnog administratora
// koji ima bar jedan kontakt; on na stranici prijave pomaže oko prijave i
// početne lozinke. Prednost ima onaj s mobitelom i e-poštom, pa najstariji račun.
// AktivnihSAdresom broji druge aktivne račune s istom adresom e-pošte (bez
// obzira na velika slova i razmake)
func (r *UserRepository) AktivnihSAdresom(adresa string, osim uuid.UUID) (int, error) {
	var n int
	err := r.db.QueryRow(`SELECT COUNT(*) FROM users
		WHERE lower(trim(email)) = lower(trim(?)) AND is_active = 1 AND id <> ?`, adresa, osim.String()).Scan(&n)
	return n, err
}

// GlobalniAdministratori su aktivni globalni administratori (računom ili
// dužnošću), primatelji obavijesti o roku članstva u mreži
// (service.DrugiKorak.PrimateljiObavijesti)
func (r *UserRepository) GlobalniAdministratori() ([]models.User, error) {
	svi, err := r.ListUsers("", 0, "GLOBAL_ADMIN", "", "")
	if err != nil {
		return nil, err
	}
	out := svi[:0]
	for _, u := range svi {
		if u.IsActive {
			out = append(out, u)
		}
	}
	return out, nil
}

func (r *UserRepository) GlobalAdminContact() (name, phone, email string, ok bool) {
	err := r.db.QueryRow(`
		SELECT full_name, CASE WHEN mobile_phone <> '' THEN mobile_phone ELSE phone END, email
		FROM users
		WHERE is_global_admin = 1 AND is_active = 1
		  AND (mobile_phone <> '' OR phone <> '' OR email <> '')
		ORDER BY (mobile_phone <> '') DESC, (email <> '') DESC, created_at ASC
		LIMIT 1`).Scan(&name, &phone, &email)
	if err != nil {
		return "", "", "", false
	}
	return name, phone, email, true
}

func (r *UserRepository) ListSectors() ([]models.Sector, error) {
	// Adresa, telefon i e-mail smiju biti prazni: sektor bez njih je i dalje
	// sektor, a NULL u string ruši cijeli popis.
	rows, err := r.db.Query("SELECT id, name, vgo_name, center_cop, COALESCE(address, ''), COALESCE(phone, ''), COALESCE(email, ''), level, COALESCE(vgo_phone, '') FROM sectors ORDER BY CASE WHEN id = 'DIREKCIJA' THEN 0 ELSE 1 END, id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sectors []models.Sector
	for rows.Next() {
		var s models.Sector
		if err := rows.Scan(&s.ID, &s.Name, &s.VgoName, &s.CenterCop, &s.Address, &s.Phone, &s.Email, &s.Level, &s.VgoPhone); err != nil {
			return nil, err
		}
		sectors = append(sectors, s)
	}
	return sectors, rows.Err()
}

// ListAreas vraća branjena područja
func (r *UserRepository) ListAreas(sectorID string) ([]models.Area, error) {
	// sa svim poljima, kao OrgRepository.ListAreas: zaglavlje akta treba i
	// ispostavu i podcentar
	query := areaSelect
	var args []any
	if sectorID != "" {
		query += " WHERE sector_id = ?"
		args = append(args, sectorID)
	}
	query += " ORDER BY id ASC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var areas []models.Area
	for rows.Next() {
		a, err := scanArea(rows)
		if err != nil {
			return nil, err
		}
		areas = append(areas, a)
	}
	return areas, rows.Err()
}

// ChangePassword ažurira lozinku korisnika i postavlja must_change_password na 0
func (r *UserRepository) ChangePassword(userID uuid.UUID, newPasswordHash string) error {
	return r.upisiLozinku(userID, newPasswordHash, false)
}

// ResetPassword upisuje privremenu lozinku i zaključava račun na promjenu:
// osoba koja se njome prijavi mora odmah postaviti svoju. Suprotno od
// ChangePassword, koji oznaku gasi jer je lozinku postavio sam korisnik.
func (r *UserRepository) ResetPassword(userID uuid.UUID, newPasswordHash string) error {
	return r.upisiLozinku(userID, newPasswordHash, true)
}

// upisiLozinku upisuje novu lozinku računa i mora li je osoba promijeniti.
// Lozinka mora stići i na druge čvorove — korisnik se prijavljuje bilo gdje.
func (r *UserRepository) upisiLozinku(userID uuid.UUID, sazetak string, promijeniti bool) error {
	ctx := context.Background()
	id := userID.String()
	tx, err := r.pocniIzmjenu(ctx, EntityUsers, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sad, err := vrijemeNoveIzmjene(ctx, tx, id)
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = ?, updated_at = ? WHERE id = ?`,
			sazetak, boolToInt(promijeniti), sad, id)
	}
	if err != nil {
		return fmt.Errorf("greška pri ažuriranju lozinke u bazi: %w", err)
	}
	if err := r.zapisiRacun(ctx, tx, id); err != nil {
		return err // npr. račun je izmijenio noviji program: poruka je potpuna i bez uvoda
	}
	return tx.Commit()
}

// MarkLogin bilježi prijavu korisnika, ali samo jednom dnevno.
//
// Prijava je česta, a knjiga verzija je zajednička svim čvorovima: kad bi
// svaka prijava pisala verziju, sinkronizacija bi prenosila stotine zapisa
// dnevno bez ijednog novog podatka. Točnost na dan je dovoljna za pitanje
// zbog kojeg se ovo bilježi — tko je preuzeo račun i tko program stvarno
// koristi. Prijava ranija od poznate ne bilježi se: računalu kasni sat.
func (r *UserRepository) MarkLogin(userID uuid.UUID, at time.Time) error {
	at = at.UTC()
	ctx := context.Background()

	// dok za račun čeka potvrda promjene prava, prijava se ne bilježi:
	// verzija s ovog računala odlučila bi umjesto administratora
	tx, err := r.pocniIzmjenu(ctx, EntityUsers, userID.String())
	if err != nil {
		return bezCekanja(err)
	}
	defer tx.Rollback()

	var last sql.NullTime
	if err := tx.QueryRow("SELECT last_login_at FROM users WHERE id = ?", userID.String()).Scan(&last); err != nil {
		return err
	}
	if last.Valid && (sameDay(last.Time.UTC(), at) || at.Before(last.Time)) {
		return nil
	}

	if _, err := tx.Exec("UPDATE users SET last_login_at = ? WHERE id = ?", at, userID.String()); err != nil {
		return fmt.Errorf("greška pri bilježenju prijave: %w", err)
	}
	if err := r.zapisiRacun(ctx, tx, userID.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// bezCekanja: zapis za koji čeka potvrda prava, ili mu primljene izmjene još nisu
// uspoređene s odlukama, preskače se bez greške
func bezCekanja(err error) error {
	if errors.Is(err, ErrRacunCekaPotvrdu) || errors.Is(err, ErrRacunNijePregledan) {
		err = nil
	}
	return err
}

// pocniIzmjenu otvara transakciju lokalne izmjene zapisa. Zapis za koji na
// ovom računalu čeka potvrda promjene prava ne mijenja se (cekaPotvrdu), kao
// ni račun kojem se primljene izmjene ne daju usporediti s odlukama
// (pregledajPrijeIzmjene).
func (r *UserRepository) pocniIzmjenu(ctx context.Context, entitet, id string) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return tx, err
	}
	err = pregledajPrijeIzmjene(ctx, tx, r.rec, r.potpis, id)
	if err == nil {
		err = cekaPotvrdu(ctx, tx, entitet, id)
	}
	if err != nil {
		_ = tx.Rollback() // ništa još nije spremljeno
	}
	return tx, err
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// DashboardStats sadrži zbirne brojače za početni ekran
type DashboardStats struct {
	TotalUsers        int
	TotalDuties       int
	TotalSectors      int
	TotalAreas        int
	TotalSections     int
	TotalStations     int
	TotalWatercourses int
	StationLinks      int
}

// GetDashboardStats dohvaća agregirane operativne podatke za dashboard
func (r *UserRepository) GetDashboardStats() (DashboardStats, error) {
	var s DashboardStats
	err := r.db.QueryRow(`
		SELECT 
			(SELECT COUNT(*) FROM users),
			(SELECT COUNT(*) FROM duties WHERE is_active = 1),
			(SELECT COUNT(*) FROM sectors),
			(SELECT COUNT(*) FROM areas),
			(SELECT COUNT(*) FROM sections),
			(SELECT COUNT(*) FROM stations),
			(SELECT COUNT(*) FROM watercourses),
			(SELECT COUNT(*) FROM section_stations)
	`).Scan(&s.TotalUsers, &s.TotalDuties, &s.TotalSectors, &s.TotalAreas,
		&s.TotalSections, &s.TotalStations, &s.TotalWatercourses, &s.StationLinks)
	return s, err
}
