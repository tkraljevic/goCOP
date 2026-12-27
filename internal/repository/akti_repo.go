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
	"gocop/internal/sadrzaj"
)

// Entiteti akata u knjizi verzija
const (
	EntityAkti       = "akti"
	EntityPrimatelji = "primatelji"
	EntitySprance    = "akti_sprance"
	// EntityRjesenjaOznaka su rješenja sukoba oznaka (Odluke (8. 10.
	// 2026.), pitanje 4); čvor sa starijim programom ih čuva u knjizi i
	// prenosi, a javlja da je stiglo nešto što ne poznaje
	EntityRjesenjaOznaka = "akti_rjesenja_oznaka"
)

// AktiRepository čuva akte i registar primatelja. Sve ide knjigom verzija:
// akt ovjeren u jednom uredu moraju vidjeti svi, a registar primatelja se
// uređuje jednom, ne na svakom čvoru.
type AktiRepository struct {
	db  *sql.DB
	rec *ledger.Recorder
}

func NewAktiRepository(db *sql.DB, rec *ledger.Recorder) *AktiRepository {
	return &AktiRepository{db: db, rec: rec}
}

const aktUpsert = `INSERT INTO akti (id, sektor, area_id, broj, godina, radnja, stupanj, station_id, station_name, watercourse,
	vodostaj_cm, vodostaj_kad, tendencija, prognoza, uvod, zavrsno, poveznice, prekida_akt_id, izvan_snage, rucno, storno, dionice, vrijedi, napomena, potpisnik, primatelji,
	status, izradio_id, izradio, izradeno_at, ovjerio_id, ovjerio, ovjereno_at, ovjera_kod, u_zamjeni, potpis, kljuc_cvora, cvor, created_at, updated_at,
	potvrde, upozorenja_primatelja, zamjene_skena, led, vodostaj_napomena)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET sektor = excluded.sektor, area_id = excluded.area_id, broj = excluded.broj, godina = excluded.godina,
		radnja = excluded.radnja, stupanj = excluded.stupanj, station_id = excluded.station_id, station_name = excluded.station_name,
		watercourse = excluded.watercourse, vodostaj_cm = excluded.vodostaj_cm, vodostaj_kad = excluded.vodostaj_kad,
		tendencija = excluded.tendencija, prognoza = excluded.prognoza, uvod = excluded.uvod, zavrsno = excluded.zavrsno, poveznice = excluded.poveznice, prekida_akt_id = excluded.prekida_akt_id, izvan_snage = excluded.izvan_snage, rucno = excluded.rucno, storno = excluded.storno, dionice = excluded.dionice, vrijedi = excluded.vrijedi,
		napomena = excluded.napomena, potpisnik = excluded.potpisnik, primatelji = excluded.primatelji, status = excluded.status,
		izradio_id = excluded.izradio_id, izradio = excluded.izradio, izradeno_at = excluded.izradeno_at,
		ovjerio_id = excluded.ovjerio_id, ovjerio = excluded.ovjerio, ovjereno_at = excluded.ovjereno_at,
		ovjera_kod = excluded.ovjera_kod, u_zamjeni = excluded.u_zamjeni, potpis = excluded.potpis, kljuc_cvora = excluded.kljuc_cvora, cvor = excluded.cvor, created_at = excluded.created_at, updated_at = excluded.updated_at,
		potvrde = excluded.potvrde, upozorenja_primatelja = excluded.upozorenja_primatelja, zamjene_skena = excluded.zamjene_skena, led = excluded.led,
		vodostaj_napomena = excluded.vodostaj_napomena`

const aktColumns = `id, sektor, area_id, broj, godina, radnja, stupanj, station_id, station_name, watercourse,
	vodostaj_cm, vodostaj_kad, tendencija, prognoza, uvod, zavrsno, poveznice, prekida_akt_id, izvan_snage, rucno, storno, dionice, vrijedi, napomena, potpisnik, primatelji,
	status, izradio_id, izradio, izradeno_at, ovjerio_id, ovjerio, ovjereno_at, ovjera_kod, u_zamjeni, potpis, kljuc_cvora, cvor, created_at, updated_at,
	potvrde, upozorenja_primatelja, zamjene_skena, led, vodostaj_napomena`

func aktArgs(a *models.Akt) []any {
	dionice, _ := json.Marshal(a.Dionice)
	primatelji, _ := json.Marshal(a.Primatelji)
	rucno, storno := "", ""
	if a.Rucno != nil {
		b, _ := json.Marshal(a.Rucno)
		rucno = string(b)
	}
	if a.Storno != nil {
		b, _ := json.Marshal(a.Storno)
		storno = string(b)
	}
	var vodostajKad, ovjerenoAt any
	if !a.VodostajKad.IsZero() {
		vodostajKad = a.VodostajKad.UTC()
	}
	if a.OvjerenoAt != nil {
		ovjerenoAt = a.OvjerenoAt.UTC()
	}
	return []any{a.ID, a.Sektor, a.AreaID, a.Broj, a.Godina, a.Radnja, string(a.Stupanj), a.StationID, a.StationName, a.Watercourse,
		a.VodostajCm, vodostajKad, a.Tendencija, a.Prognoza, a.Uvod, a.Zavrsno, a.Poveznice, a.PrekidaAktID, a.IzvanSnage, rucno, storno, string(dionice), a.Vrijedi.UTC(), a.Napomena, a.Potpisnik, string(primatelji),
		a.Status, a.IzradioID, a.Izradio, a.IzradenoAt.UTC(), a.OvjerioID, a.Ovjerio, ovjerenoAt, a.OvjeraKod, boolInt(a.UZamjeni), a.Potpis, a.KljucCvora, a.Cvor, a.CreatedAt.UTC(), a.UpdatedAt.UTC(),
		jsonIliPrazno(a.Potvrde), jsonIliPrazno(a.UpozorenjaPrimatelja), jsonIliPrazno(a.ZamjeneSkena), boolInt(a.Led), a.VodostajNapomena}
}

// jsonIliPrazno je vrijednost kao JSON za stupac teksta; prazno kad je nema
// (nil ili prazan popis), da se stupac ne puni s "null"
func jsonIliPrazno(v any) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" || string(b) == "[]" {
		return ""
	}
	return string(b)
}

// citajJSON čita JSON stupca u v; prazan stupac ostavlja v kakav jest
func citajJSON(s string, v any) {
	if s != "" {
		_ = json.Unmarshal([]byte(s), v)
	}
}

func scanAkt(sc interface{ Scan(...any) error }) (models.Akt, error) {
	var a models.Akt
	var stupanj, dionice, primatelji, rucno, storno, potvrde, upozorenja, zamjene string
	var vodostaj sql.NullInt64
	var vodostajKad, ovjerenoAt sql.NullTime
	var uZamjeni, led int
	err := sc.Scan(&a.ID, &a.Sektor, &a.AreaID, &a.Broj, &a.Godina, &a.Radnja, &stupanj, &a.StationID, &a.StationName, &a.Watercourse,
		&vodostaj, &vodostajKad, &a.Tendencija, &a.Prognoza, &a.Uvod, &a.Zavrsno, &a.Poveznice, &a.PrekidaAktID, &a.IzvanSnage, &rucno, &storno, &dionice, &a.Vrijedi, &a.Napomena, &a.Potpisnik, &primatelji,
		&a.Status, &a.IzradioID, &a.Izradio, &a.IzradenoAt, &a.OvjerioID, &a.Ovjerio, &ovjerenoAt, &a.OvjeraKod, &uZamjeni, &a.Potpis, &a.KljucCvora, &a.Cvor, &a.CreatedAt, &a.UpdatedAt,
		&potvrde, &upozorenja, &zamjene, &led, &a.VodostajNapomena)
	if err != nil {
		return a, err
	}
	a.UZamjeni, a.Led = uZamjeni != 0, led != 0
	a.Stupanj = models.DefensePhase(stupanj)
	if vodostaj.Valid {
		v := int(vodostaj.Int64)
		a.VodostajCm = &v
	}
	if vodostajKad.Valid {
		a.VodostajKad = vodostajKad.Time
	}
	if ovjerenoAt.Valid {
		t := ovjerenoAt.Time
		a.OvjerenoAt = &t
	}
	if rucno != "" {
		a.Rucno = &models.RucniPotpis{}
	}
	if storno != "" {
		a.Storno = &models.StornoAkta{}
	}
	citajDio(&a.Necitljivo, rucno, "ručni potpis", a.Rucno)
	citajDio(&a.Necitljivo, storno, "poništenje", a.Storno)
	citajDio(&a.Necitljivo, dionice, "dionice", &a.Dionice)
	citajDio(&a.Necitljivo, primatelji, "primatelji", &a.Primatelji)
	citajDio(&a.Necitljivo, potvrde, "potvrde primitka", &a.Potvrde)
	citajDio(&a.Necitljivo, upozorenja, "upozorenja uz primatelje", &a.UpozorenjaPrimatelja)
	citajDio(&a.Necitljivo, zamjene, "zamjene skena", &a.ZamjeneSkena)
	return a, nil
}

// smijeSeSpremiti odbija upis akta kojem se dio u bazi ne da pročitati
func (r *AktiRepository) smijeSeSpremiti(ctx context.Context, id string) error {
	a, err := scanAkt(r.db.QueryRowContext(ctx, `SELECT `+aktColumns+` FROM akti WHERE id = ?`, id))
	return smijeSePrepisati(a.Necitljivo, err, "akta")
}

// SaveAkt upisuje akt, nov ili izmijenjen, s verzijom u knjizi
func (r *AktiRepository) SaveAkt(ctx context.Context, a *models.Akt) error {
	return r.uzCitljivAkt(ctx, a.ID, func(tx *sql.Tx) error {
		return r.upisiAkt(ctx, tx, a)
	})
}

// uzCitljivAkt izvodi upis akta u jednoj transakciji, ali samo kad se
// zatečeni zapis da pročitati
func (r *AktiRepository) uzCitljivAkt(ctx context.Context, id string, upis func(tx *sql.Tx) error) error {
	if err := r.smijeSeSpremiti(ctx, id); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upis(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiAkt upisuje akt na površinu i njegovu verziju u knjigu, unutar
// zadane transakcije; nov akt dobiva identitet
func (r *AktiRepository) upisiAkt(ctx context.Context, tx *sql.Tx, a *models.Akt) error {
	oznaciUpis(a)
	if _, err := tx.ExecContext(ctx, aktUpsert, aktArgs(a)...); err != nil {
		return fmt.Errorf("upis akta: %w", err)
	}
	_, err := r.rec.Record(ctx, tx, EntityAkti, a.ID, a)
	return err
}

// oznaciUpis daje novom aktu identitet i vrijeme nastanka, aktu s
// identitetom bez vremena nastanka to vrijeme, a svakom vrijeme izmjene. Identitet se daje kao drugdje u repozitoriju
// (uuid.Must): bez slučajnih brojeva sustava upis ionako ne može dalje.
func oznaciUpis(a *models.Akt) {
	now := time.Now().UTC()
	if a.ID == "" {
		a.ID = uuid.Must(uuid.NewV7()).String()
		a.CreatedAt = now
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
}

// aktNacrtUpsert upisuje nacrt kao aktUpsert, ali zatečeni redak mijenja
// samo dok je i sam nacrt bez broja
const aktNacrtUpsert = aktUpsert + ` WHERE akti.status = '` + models.AktNacrt + `' AND akti.broj = 0`

// ErrNijeNacrt: akt je u međuvremenu ovjeren, pa se nacrt ne upisuje preko
// njega
var ErrNijeNacrt = errors.New("akt je u međuvremenu ovjeren i ne mijenja se; ispravak je novi akt")

// SaveNacrt upisuje nacrt, nov ili izmijenjen, s verzijom u knjizi. Zatečeni
// akt mijenja samo dok je u bazi nacrt bez broja, i to provjerava u istom
// koraku u kojem upisuje: nacrt pročitan prije ovjere ne vraća ovjeren akt u
// nacrt i ne oslobađa njegov broj (Odluke (8. 10. 2026.), pitanje 4). Tada
// vraća ErrNijeNacrt i ništa ne upisuje.
func (r *AktiRepository) SaveNacrt(ctx context.Context, a *models.Akt) error {
	if a.Status != models.AktNacrt || a.Broj != 0 {
		return fmt.Errorf("upis nacrta: akt %s nije nacrt", a.Oznaka())
	}
	return r.uzCitljivAkt(ctx, a.ID, func(tx *sql.Tx) error {
		oznaciUpis(a)
		res, err := tx.ExecContext(ctx, aktNacrtUpsert, aktArgs(a)...)
		if err != nil {
			return fmt.Errorf("upis nacrta: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return ErrNijeNacrt
		}
		_, err = r.rec.Record(ctx, tx, EntityAkti, a.ID, a)
		return err
	})
}

// sljedeciBrojAkta je sljedeći redni broj akta u godini po sektoru (args:
// sektor i godina, triput): iza najvećeg broja među aktima koje čvor vidi,
// najvećeg koji je čvor ikad dao (akti_brojac; ne pada kad se akt trajno
// obriše) i najvećeg koji nosi bilo koja verzija akta u knjizi (akt obrisan
// prije brojača, ovjera koju je na površini nadjačala novija verzija)
const sljedeciBrojAkta = `1 + MAX(
	(SELECT COALESCE(MAX(broj), 0) FROM akti WHERE sektor = ? AND godina = ?),
	(SELECT COALESCE(MAX(zadnji), 0) FROM akti_brojac WHERE sektor = ? AND godina = ?),
	(SELECT COALESCE(MAX(CAST(json_extract(payload, '$.broj') AS INTEGER)), 0) FROM record_versions
		WHERE entity = '` + EntityAkti + `' AND json_extract(payload, '$.sektor') = ? AND json_extract(payload, '$.godina') = ?))`

// OvjeriAkt upisuje ovjeren akt i u istom mu koraku dodjeljuje redni broj u
// godini po sektoru (Odluke (8. 10. 2026.), pitanje 4). Dodjela broja prvi je
// upis transakcije, pa transakcija od tada drži pravo pisanja u bazu: druga
// ovjera na ovom čvoru čeka da se ova upiše i dobiva sljedeći broj, a isti
// broj čvor ne može dati dvaput, ni kad se akt poslije trajno obriše
// (sljedeciBrojAkta). Akt mora biti spremljen kao nacrt (broj 0);
// drugi pokušaj ovjere istog nacrta ne prolazi. dovrsi dovršava akt kad je
// broj poznat: potpis ključem čvora pokriva i oznaku.
func (r *AktiRepository) OvjeriAkt(ctx context.Context, a *models.Akt, dovrsi func(*models.Akt)) error {
	return r.OvjeriAktSaSkenom(ctx, a, dovrsi, nil, "")
}

// ErrNacrtPromijenjen: nacrt akta promijenio se otkad ga je osoba otvorila,
// pa ovjera ne prolazi dok ga ponovno ne pročita.
var ErrNacrtPromijenjen = errors.New("nacrt se u međuvremenu promijenio; pročitaj ga ponovno pa onda ovjeri")

// OvjeriAktSaSkenom ovjerava akt kao OvjeriAkt, a sken potpisanog akta (kad
// ga ima) sprema kao izvornik u istoj transakciji: sken postaje izvornik
// samo ako ovjera uspije, a ovjera skenom uspijeva samo sa skenom. Kad je
// zadan otisakNacrta, u istoj transakciji provjerava da se sadržaj nacrta u
// međuvremenu nije promijenio.
func (r *AktiRepository) OvjeriAktSaSkenom(ctx context.Context, a *models.Akt, dovrsi func(*models.Akt), sken *Izvornik, otisakNacrta string) error {
	if err := r.smijeSeSpremiti(ctx, a.ID); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := istiOtisakNacrta(ctx, tx, a.ID, otisakNacrta); err != nil {
		return err
	}
	if err := dodijeliBrojAkta(ctx, tx, a); err != nil {
		return err
	}
	if dovrsi != nil {
		dovrsi(a)
	}
	if sken != nil {
		if err := r.upisiIzvornik(ctx, tx, sken); err != nil {
			return err
		}
	}
	if err := r.upisiAkt(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}

// istiOtisakNacrta uzima pravo pisanja u bazu i provjerava da sadržaj nacrta
// (OtisakNacrta) odgovara onome što je osoba vidjela. Usporedba i upis teku u
// istoj transakciji.
func istiOtisakNacrta(ctx context.Context, tx *sql.Tx, id, ocekivani string) error {
	if ocekivani == "" {
		return nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE akti SET updated_at = updated_at WHERE id = ? AND broj = 0`, id)
	if err != nil {
		return fmt.Errorf("provjera nacrta akta: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("akt nije nacrt: već je ovjeren ili ga nema")
	}
	sada, err := scanAkt(tx.QueryRowContext(ctx, `SELECT `+aktColumns+` FROM akti WHERE id = ?`, id))
	if err != nil {
		return fmt.Errorf("provjera nacrta akta: %w", err)
	}
	if sada.OtisakNacrta() != ocekivani {
		return ErrNacrtPromijenjen
	}
	return nil
}

// dodijeliBrojAkta daje nacrtu sljedeći broj u sektoru i godini i pomiče
// brojač; akt koji više nije nacrt bez broja ne dobiva broj
func dodijeliBrojAkta(ctx context.Context, tx *sql.Tx, a *models.Akt) error {
	res, err := tx.ExecContext(ctx, `UPDATE akti SET broj = `+sljedeciBrojAkta+` WHERE id = ? AND broj = 0`,
		a.Sektor, a.Godina, a.Sektor, a.Godina, a.Sektor, a.Godina, a.ID)
	if err != nil {
		return fmt.Errorf("dodjela broja akta: %w", err)
	}
	n, _ := res.RowsAffected() // SQLite uvijek zna broj promijenjenih redaka
	if n != 1 {
		return fmt.Errorf("akt nije nacrt: već je ovjeren ili ga nema")
	}
	if err := tx.QueryRowContext(ctx, `SELECT broj FROM akti WHERE id = ?`, a.ID).Scan(&a.Broj); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO akti_brojac (sektor, godina, zadnji) VALUES (?, ?, ?)
		ON CONFLICT(sektor, godina) DO UPDATE SET zadnji = MAX(zadnji, excluded.zadnji)`, a.Sektor, a.Godina, a.Broj); err != nil {
		return fmt.Errorf("brojač akata: %w", err)
	}
	return nil
}

// drugeOvjereAkata su verzije akata u knjizi koje nose drugu ovjeru od one
// na površini: isti nacrt ovjeren je i na drugom čvoru, dok među njima nije
// bilo veze. Kod ovjere nastaje pri svakoj ovjeri (zakljuciOvjeru), pa drugi
// kod znači drugu ovjeru; kasnija verzija iste ovjere (npr. poništenje)
// nosi isti kod. Na površini stoji jedna ovjera (aktNaPovrsini), a obje
// ostaju valjane i potpisane (Odluke (8. 10. 2026.), pitanje 4).
var drugeOvjereAkata = `SELECT v.version_id, v.entity_id, v.payload FROM record_versions v JOIN akti p ON p.id = v.entity_id
	WHERE v.entity = '` + EntityAkti + `' AND json_extract(v.payload, '$.status') = '` + models.AktOvjeren + `'
		AND COALESCE(json_extract(v.payload, '$.ovjera_kod'), '') <> p.ovjera_kod AND ` + ledger.UvjetVremena("v.created_at")

// aktiIsteOznakeUpit: druge ovjere i oznake u sukobu slažu se jednom
// (MATERIALIZED, GROUP BY), a ne posebno za svaki akt, pa vrijeme raste s
// brojem akata i verzija u knjizi, a ne s njihovim umnoškom
var aktiIsteOznakeUpit = `WITH druge AS MATERIALIZED (SELECT d.entity_id, json_extract(d.payload, '$.sektor') AS sektor,
		json_extract(d.payload, '$.godina') AS godina, json_extract(d.payload, '$.broj') AS broj FROM (` + drugeOvjereAkata + `) d),
	oznake AS MATERIALIZED (SELECT sektor, godina, broj FROM akti WHERE broj > 0 GROUP BY sektor, godina, broj HAVING COUNT(*) > 1
		UNION SELECT sektor, godina, broj FROM druge)
	SELECT ` + aktColumns + ` FROM akti a WHERE a.broj > 0 AND (a.id IN (SELECT entity_id FROM druge)
		OR (a.sektor, a.godina, a.broj) IN (SELECT sektor, godina, broj FROM oznake))
	ORDER BY a.sektor, a.godina, a.broj, a.created_at`

// AktiIsteOznake su akti s brojem čiju oznaku (sektor, broj, godina) nosi
// još koji akt ili druga ovjera drugog akta, i akti s drugom ovjerom: u
// pravilu ovjere dvaju čvorova bez veze, koje je razmjena spojila (Odluke
// (8. 10. 2026.), pitanje 4)
func (r *AktiRepository) AktiIsteOznake(ctx context.Context) ([]models.Akt, error) {
	rows, err := r.db.QueryContext(ctx, aktiIsteOznakeUpit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Akt
	for rows.Next() {
		a, err := scanAkt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DrugeOvjereAkata su druge ovjere akata iz knjige verzija (drugeOvjereAkata),
// svaka u svojoj najnovijoj verziji, npr. poništena na čvoru koji ju je dao
func (r *AktiRepository) DrugeOvjereAkata(ctx context.Context) ([]models.Akt, error) {
	rows, err := r.db.QueryContext(ctx, drugeOvjereAkata+` ORDER BY v.version_id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Akt
	vidjena := map[string]bool{}
	for rows.Next() {
		var verzija, id, payload string
		var a models.Akt
		if err := rows.Scan(&verzija, &id, &payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(payload), &a); err != nil {
			return nil, fmt.Errorf("verzija %s akta %s: %w", verzija, id, err)
		}
		if k := a.ID + "|" + a.OvjeraKod; !vidjena[k] {
			vidjena[k] = true
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

const rjesenjeOznakeUpsert = `INSERT INTO akti_rjesenja_oznaka (id, sektor, oznaka, akti, kodovi, napomena, rijesio_id, rijesio, kad)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET sektor = excluded.sektor, oznaka = excluded.oznaka, akti = excluded.akti, kodovi = excluded.kodovi,
		napomena = excluded.napomena, rijesio_id = excluded.rijesio_id, rijesio = excluded.rijesio, kad = excluded.kad`

func rjesenjeOznakeArgs(x *models.RjesenjeOznake) []any {
	akti, _ := json.Marshal(x.Akti)
	return []any{x.ID, x.Sektor, x.Oznaka, string(akti), jsonIliPrazno(x.Kodovi), x.Napomena, x.RijesioID, x.Rijesio, x.Kad.UTC()}
}

// SaveRjesenjeOznake upisuje rješenje sukoba oznake kao zaseban zapis s
// verzijom u knjizi: akte iste oznake ne dira, pa rješenje ne prepisuje
// izmjenu akta (npr. storno) napravljenu na drugom čvoru (Odluke
// (8. 10. 2026.), pitanje 4)
func (r *AktiRepository) SaveRjesenjeOznake(ctx context.Context, x *models.RjesenjeOznake) error {
	if x.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		x.ID = id.String()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, rjesenjeOznakeUpsert, rjesenjeOznakeArgs(x)...); err != nil {
		return fmt.Errorf("upis rješenja oznake: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityRjesenjaOznaka, x.ID, x); err != nil {
		return err
	}
	return tx.Commit()
}

// ListRjesenjaOznaka su sva rješenja sukoba oznaka, najstarije prvo
func (r *AktiRepository) ListRjesenjaOznaka(ctx context.Context) ([]models.RjesenjeOznake, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, sektor, oznaka, akti, kodovi, napomena, rijesio_id, rijesio, kad
		FROM akti_rjesenja_oznaka ORDER BY kad, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.RjesenjeOznake
	for rows.Next() {
		var x models.RjesenjeOznake
		var akti, kodovi string
		if err := rows.Scan(&x.ID, &x.Sektor, &x.Oznaka, &akti, &kodovi, &x.Napomena, &x.RijesioID, &x.Rijesio, &x.Kad); err != nil {
			return nil, err
		}
		citajJSON(akti, &x.Akti)
		citajJSON(kodovi, &x.Kodovi)
		out = append(out, x)
	}
	return out, rows.Err()
}

// GetAkt čita jedan akt
func (r *AktiRepository) GetAkt(ctx context.Context, id string) (*models.Akt, error) {
	a, err := scanAkt(r.db.QueryRowContext(ctx, `SELECT `+aktColumns+` FROM akti WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// FiltarAkata sužava popis; prazno polje ne filtrira
type FiltarAkata struct {
	Sektor    string
	AreaID    int
	StationID string
	Stupanj   models.DefensePhase
	Radnja    string
	Status    string
	Godina    int
	Trazi     string // dio naziva postaje, šifre dionice ili teksta
	Limit     int
}

// ListAkti vraća akte po filtru, najnoviji prvo
func (r *AktiRepository) ListAkti(ctx context.Context, f FiltarAkata) ([]models.Akt, error) {
	where := []string{"1=1"}
	var args []any
	if f.Sektor != "" {
		where, args = append(where, "sektor = ?"), append(args, f.Sektor)
	}
	if f.AreaID > 0 {
		where, args = append(where, "area_id = ?"), append(args, f.AreaID)
	}
	if f.StationID != "" {
		where, args = append(where, "station_id = ?"), append(args, f.StationID)
	}
	if f.Stupanj != "" {
		where, args = append(where, "stupanj = ?"), append(args, string(f.Stupanj))
	}
	if f.Radnja != "" {
		where, args = append(where, "radnja = ?"), append(args, f.Radnja)
	}
	if f.Status != "" {
		where, args = append(where, "status = ?"), append(args, f.Status)
	}
	if f.Godina > 0 {
		where, args = append(where, "godina = ?"), append(args, f.Godina)
	}
	if t := strings.TrimSpace(f.Trazi); t != "" {
		like := uzorakPretrage(t)
		// kod ovjere nalazi akt i po drugoj ovjeri, koja je samo u knjizi
		// verzija (drugeOvjereAkata)
		where = append(where, "(mala_slova(station_name) LIKE ? OR mala_slova(dionice) LIKE ? OR mala_slova(napomena) LIKE ? OR mala_slova(ovjerio) LIKE ? OR mala_slova(izradio) LIKE ? OR mala_slova(ovjera_kod) LIKE ?"+
			" OR id IN (SELECT entity_id FROM record_versions WHERE entity = '"+EntityAkti+"' AND mala_slova(json_extract(payload, '$.ovjera_kod')) LIKE ? AND "+ledger.UvjetVremena("created_at")+"))")
		args = append(args, like, like, like, like, like, like, like)
	}
	q := `SELECT ` + aktColumns + ` FROM akti WHERE ` + strings.Join(where, " AND ") + ` ORDER BY vrijedi DESC, created_at DESC`
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Akt
	for rows.Next() {
		a, err := scanAkt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ErrNijeNacrtZaBrisanje: akt je između čitanja i brisanja ovjeren, pa se ne
// briše
var ErrNijeNacrtZaBrisanje = errors.New("nacrt nije obrisan: u međuvremenu je ovjeren, a ovjeren akt se poništava")

// prijeBrisanjaNacrta se poziva između čitanja nacrta i brisanja; probe tu
// upisuju ovjeru koja stigne u međuvremenu
var prijeBrisanjaNacrta = func() {}

// DeleteAkt briše nacrt; ovjeren akt se ne briše. Da je redak još nacrt bez
// broja provjerava se u samom brisanju, pa ovjera koja se upiše između
// čitanja i brisanja ostaje (ErrNijeNacrtZaBrisanje).
func (r *AktiRepository) DeleteAkt(ctx context.Context, id string) error {
	a, err := r.GetAkt(ctx, id)
	if err != nil {
		return err
	}
	if a == nil {
		return nil
	}
	if a.Ovjeren() {
		return fmt.Errorf("ovjeren akt se ne briše")
	}
	prijeBrisanjaNacrta()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if obrisan, err := obrisiRedakNacrta(ctx, tx, id); err != nil || !obrisan {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityAkti, id, a); err != nil {
		return err
	}
	return tx.Commit()
}

// obrisiRedakNacrta briše redak akta samo dok je nacrt bez broja. Redak
// koji je u međuvremenu ovjeren ostaje (ErrNijeNacrtZaBrisanje); redak
// kojeg više nema (dvostruki klik, brisanje stiglo s drugog računala) nije
// greška, ali se ne briše ni ne arhivira drugi put (false).
func obrisiRedakNacrta(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM akti WHERE id = ? AND status = '`+models.AktNacrt+`' AND broj = 0`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected() // SQLite uvijek zna broj promijenjenih redaka
	if n == 1 {
		return true, nil
	}
	var ima int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM akti WHERE id = ?`, id).Scan(&ima); err != nil {
		return false, err
	}
	if ima > 0 {
		return false, ErrNijeNacrtZaBrisanje
	}
	return false, nil
}

// ---- registar primatelja ----

const primateljUpsert = `INSERT INTO primatelji (id, sektor, area_id, naziv, email, skupina, od_stupnja, redoslijed, aktivan, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET sektor = excluded.sektor, area_id = excluded.area_id, naziv = excluded.naziv, email = excluded.email,
		skupina = excluded.skupina, od_stupnja = excluded.od_stupnja, redoslijed = excluded.redoslijed, aktivan = excluded.aktivan,
		updated_at = excluded.updated_at`

func primateljArgs(p *models.Primatelj) []any {
	return []any{p.ID, p.Sektor, p.AreaID, p.Naziv, p.Email, p.Skupina, string(p.OdStupnja), p.Redoslijed, boolInt(p.Aktivan), p.UpdatedAt.UTC()}
}

// SavePrimatelj upisuje primatelja u registar
func (r *AktiRepository) SavePrimatelj(ctx context.Context, p *models.Primatelj) error {
	if p.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		p.ID = id.String()
	}
	p.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, primateljUpsert, primateljArgs(p)...); err != nil {
		return fmt.Errorf("upis primatelja: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityPrimatelji, p.ID, p); err != nil {
		return err
	}
	return tx.Commit()
}

// ListPrimatelji vraća primatelje sektora, po skupini i redoslijedu
func (r *AktiRepository) ListPrimatelji(ctx context.Context, sektor string) ([]models.Primatelj, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, sektor, area_id, naziv, email, skupina, od_stupnja, redoslijed, aktivan, updated_at
		FROM primatelji WHERE sektor = ? ORDER BY area_id, skupina, redoslijed, naziv`, sektor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Primatelj
	for rows.Next() {
		var p models.Primatelj
		var od string
		var aktivan int
		if err := rows.Scan(&p.ID, &p.Sektor, &p.AreaID, &p.Naziv, &p.Email, &p.Skupina, &od, &p.Redoslijed, &aktivan, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.OdStupnja, p.Aktivan = models.DefensePhase(od), aktivan != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPrimatelj čita jednog primatelja
func (r *AktiRepository) GetPrimatelj(ctx context.Context, id string) (*models.Primatelj, error) {
	var p models.Primatelj
	var od string
	var aktivan int
	err := r.db.QueryRowContext(ctx, `SELECT id, sektor, area_id, naziv, email, skupina, od_stupnja, redoslijed, aktivan, updated_at
		FROM primatelji WHERE id = ?`, id).Scan(&p.ID, &p.Sektor, &p.AreaID, &p.Naziv, &p.Email, &p.Skupina, &od, &p.Redoslijed, &aktivan, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.OdStupnja, p.Aktivan = models.DefensePhase(od), aktivan != 0
	return &p, nil
}

// DeletePrimatelj briše primatelja iz registra
func (r *AktiRepository) DeletePrimatelj(ctx context.Context, id string) error {
	p, err := r.GetPrimatelj(ctx, id)
	if err != nil || p == nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM primatelji WHERE id = ?`, id); err != nil {
		return err
	}
	p.Archived = true
	if _, err := r.rec.Archive(ctx, tx, EntityPrimatelji, id, p); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- špranca ----

const sprancaUpsert = `INSERT INTO akti_sprance (sektor, podaci, updated_at) VALUES (?, ?, ?)
	ON CONFLICT(sektor) DO UPDATE SET podaci = excluded.podaci, updated_at = excluded.updated_at`

func sprancaArgs(sp *models.Spranca) []any {
	b, _ := json.Marshal(sp)
	return []any{sp.Sektor, string(b), sp.UpdatedAt.UTC()}
}

// GetSpranca čita šprancu sektora; zadana kad je nitko nije uredio.
// Pri grešci čitanja ili zapisa vraća praznu strukturu i grešku.
func (r *AktiRepository) GetSpranca(ctx context.Context, sektor string) (models.Spranca, error) {
	var podaci string
	err := r.db.QueryRowContext(ctx, `SELECT podaci FROM akti_sprance WHERE sektor = ?`, sektor).Scan(&podaci)
	if err == sql.ErrNoRows {
		return models.ZadanaSpranca(sektor), nil
	}
	if err != nil {
		return models.Spranca{}, err
	}
	sp := models.ZadanaSpranca(sektor)
	if err := json.Unmarshal([]byte(podaci), &sp); err != nil {
		return models.Spranca{}, err
	}
	return sp, nil
}

// SaveSpranca upisuje šprancu sektora s verzijom u knjizi
func (r *AktiRepository) SaveSpranca(ctx context.Context, sp *models.Spranca) error {
	sp.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, sprancaUpsert, sprancaArgs(sp)...); err != nil {
		return fmt.Errorf("upis špranče: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntitySprance, sp.Sektor, sp); err != nil {
		return err
	}
	return tx.Commit()
}

// UgovorneFirme su licencirane pravne osobe za obranu na branjenom
// području, iz registra firmi, s e-poštom
func (r *AktiRepository) UgovorneFirme(ctx context.Context, areaID int) ([]models.AktPrimatelj, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.name, c.email FROM contractors c
		JOIN contractor_assignments a ON a.contractor_id = c.id
		WHERE a.area_id = ? AND c.active = 1 ORDER BY c.name`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.AktPrimatelj
	for rows.Next() {
		var p models.AktPrimatelj
		if err := rows.Scan(&p.Naziv, &p.Email); err != nil {
			return nil, err
		}
		p.Skupina = models.SkupinaIspostava
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- izvornici ----

// EntityIzvornici su potpisani izvornici akata u knjizi verzija
const EntityIzvornici = "akti_izvornici"

// Izvornik je potpisani PDF akta; bajtovi žive u spremištu sadržaja, a
// zapis nosi otisak po kojem se čitaju
type Izvornik struct {
	AktID     string    `json:"akt_id"`
	PDF       []byte    `json:"pdf,omitempty"`
	Otisak    string    `json:"otisak,omitempty"`
	Bajtova   int       `json:"bajtova,omitempty"`
	Vrsta     string    `json:"vrsta,omitempty"`
	Sazetak   string    `json:"sazetak"`
	CreatedAt time.Time `json:"created_at"`
}

// NijeOvdje javlja da izvornik akta postoji, ali njegov PDF nije na ovom
// računalu: zapis je stigao razmjenom, a PDF još nije. Takav akt se ne smije
// crtati ni slati iznova umjesto izvornika, jer crtež nije PDF kakav je
// ovjeren (kod ručno potpisanog akta nema ni skena s potpisom i žigom).
func (iz *Izvornik) NijeOvdje() bool {
	return iz != nil && iz.Otisak != "" && len(iz.PDF) == 0
}

const izvornikUpsert = `INSERT INTO akti_izvornici (akt_id, otisak, bajtova, vrsta, sazetak, created_at) VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT(akt_id) DO UPDATE SET otisak = excluded.otisak, bajtova = excluded.bajtova, vrsta = excluded.vrsta,
		sazetak = excluded.sazetak, created_at = excluded.created_at`

// SaveIzvornik sprema potpisani PDF uz akt, s verzijom u knjizi
func (r *AktiRepository) SaveIzvornik(ctx context.Context, iz *Izvornik) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiIzvornik(ctx, tx, iz); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiIzvornik sprema PDF u spremište, a opis izvornika na površinu i u
// knjigu, unutar zadane transakcije
func (r *AktiRepository) upisiIzvornik(ctx context.Context, tx *sql.Tx, iz *Izvornik) error {
	if iz.CreatedAt.IsZero() {
		iz.CreatedAt = time.Now().UTC()
	}
	pdf := iz.PDF
	opis, err := spremiPDF(ctx, EntityAkti, iz.AktID, "", pdf, iz.Sazetak, iz.CreatedAt.UTC())
	if err != nil {
		return err
	}
	iz.Otisak, iz.Bajtova, iz.Vrsta, iz.PDF = opis.Otisak, opis.Bajtova, opis.Vrsta, nil
	if _, err := tx.ExecContext(ctx, izvornikUpsert, iz.AktID, iz.Otisak, iz.Bajtova, iz.Vrsta, iz.Sazetak, iz.CreatedAt.UTC()); err != nil {
		return fmt.Errorf("upis izvornika: %w", err)
	}
	if _, err := r.rec.Record(ctx, tx, EntityIzvornici, iz.AktID, iz); err != nil {
		return err
	}
	iz.PDF = pdf // pozivatelj je dao bajtove, neka ih i dalje ima
	return nil
}

// ErrAktPromijenjen: ovjeren akt promijenio se otkad je pročitan (drugo
// poništenje, zamjena skena ili verzija s drugog računala), pa se izmjena
// ne upisuje preko njega
var ErrAktPromijenjen = errors.New("akt se u međuvremenu promijenio; otvori ga ponovno i ponovi radnju")

// istaVerzija uzima pravo pisanja u bazu i provjerava da akt ima isto
// vrijeme izmjene kao kad je pročitan (procitano): tako se poništenje i
// zamjena skena istog akta ne pregaze. Pravo pisanja uzima prvi upis
// transakcije, pa se akt do kraja transakcije ne mijenja.
func istaVerzija(ctx context.Context, tx *sql.Tx, id string, procitano time.Time) error {
	res, err := tx.ExecContext(ctx, `UPDATE akti SET updated_at = updated_at WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("provjera verzije akta: %w", err)
	}
	n, _ := res.RowsAffected() // SQLite uvijek zna broj promijenjenih redaka
	if n != 1 {
		return ErrAktPromijenjen
	}
	var sada time.Time
	if err := tx.QueryRowContext(ctx, `SELECT updated_at FROM akti WHERE id = ?`, id).Scan(&sada); err != nil {
		return fmt.Errorf("provjera verzije akta: %w", err)
	}
	if !sada.Equal(procitano) {
		return ErrAktPromijenjen
	}
	return nil
}

// SaveAktIstuVerziju upisuje izmjenu ovjerenog akta (poništenje) samo ako se
// akt nije promijenio otkad je pročitan; procitano je njegov UpdatedAt iz
// tog čitanja. Inače vraća ErrAktPromijenjen i ništa ne upisuje.
func (r *AktiRepository) SaveAktIstuVerziju(ctx context.Context, a *models.Akt, procitano time.Time) error {
	return r.uzCitljivAkt(ctx, a.ID, func(tx *sql.Tx) error {
		if err := istaVerzija(ctx, tx, a.ID, procitano); err != nil {
			return err
		}
		return r.upisiAkt(ctx, tx, a)
	})
}

// UlogaZamijenjenogSkena je uloga u kojoj akt drži sken koji je zamijenjen:
// tako stari sken ostaje na čvoru i putuje drugim čvorovima
const UlogaZamijenjenogSkena = "zamijenjeni sken"

// ZamijeniSken upisuje novi sken kao izvornik i akt sa zapisom zamjene u
// istoj transakciji. Stari sken ostaje u spremištu, vezan uz akt. Kao
// SaveAktIstuVerziju, ništa ne upisuje kad se akt promijenio otkad je
// pročitan (procitano).
func (r *AktiRepository) ZamijeniSken(ctx context.Context, a *models.Akt, iz *Izvornik, procitano time.Time) error {
	if err := r.smijeSeSpremiti(ctx, a.ID); err != nil {
		return err
	}
	n := len(a.ZamjeneSkena)
	if n == 0 {
		return fmt.Errorf("zamjena skena: akt %s nema zapis zamjene", a.Oznaka())
	}
	if spremiste == nil {
		return errBezSpremista
	}
	if err := spremiste.Vezi(ctx, a.ZamjeneSkena[n-1].StariSazetak, sadrzaj.Veza{Entitet: EntityAkti, EntitetID: a.ID, Uloga: UlogaZamijenjenogSkena}); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := istaVerzija(ctx, tx, a.ID, procitano); err != nil {
		return err
	}
	if err := r.upisiIzvornik(ctx, tx, iz); err != nil {
		return err
	}
	if err := r.upisiAkt(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}

// ZamijenjeniSken vraća bajtove skena po sažetku; nil kad ga ovaj čvor
// (još) nema
func (r *AktiRepository) ZamijenjeniSken(ctx context.Context, sazetak string) []byte {
	return ucitajSadrzaj(ctx, sazetak)
}

// GetIzvornik čita potpisani PDF akta; nil kad ga nema. Kad zapis postoji, a
// PDF nije na ovom računalu, zapis se vraća bez bajtova (NijeOvdje). PDF
// koji je ovdje, a ne da se pročitati, greška je: inače bi izgledao kao
// PDF koji još nije stigao, a takav se ne traži ponovno.
func (r *AktiRepository) GetIzvornik(ctx context.Context, aktID string) (*Izvornik, error) {
	iz, err := r.ZapisIzvornika(ctx, aktID)
	if err != nil || iz == nil {
		return nil, err
	}
	if iz.PDF, err = pdfIzvornika(ctx, iz.Otisak); err != nil {
		return nil, fmt.Errorf("izvornik akta %s: %w", aktID, err)
	}
	return iz, nil
}

// ZapisIzvornika čita zapis izvornika akta bez PDF-a; nil kad ga nema. Za
// pitanja na koja PDF ne treba (postoji li izvornik, koliko je velik).
func (r *AktiRepository) ZapisIzvornika(ctx context.Context, aktID string) (*Izvornik, error) {
	iz := Izvornik{AktID: aktID}
	err := r.db.QueryRowContext(ctx, `SELECT otisak, bajtova, vrsta, sazetak, created_at FROM akti_izvornici WHERE akt_id = ?`, aktID).
		Scan(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, &iz.Sazetak, &iz.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &iz, nil
}

// pdfIzvornika čita PDF izvornika iz spremišta: nil bez greške kad ga ovo
// računalo nema, a greška kad spremište nije otvoreno ili se PDF koji je
// ovdje ne da pročitati
func pdfIzvornika(ctx context.Context, otisak string) ([]byte, error) {
	if otisak == "" {
		return nil, nil
	}
	if spremiste == nil {
		return nil, errBezSpremista
	}
	b, _, err := spremiste.Citaj(ctx, otisak)
	if errors.Is(err, sadrzaj.ErrNema) {
		return nil, nil
	}
	return b, err
}

// ---- slanje na znanje ----

// EntitySlanja su zapisi slanja akata e-poštom u knjizi verzija
const EntitySlanja = "akti_slanja"

const slanjeUpsert = `INSERT INTO akti_slanja (id, akt_id, adresa, naziv, skupina, poslao_id, poslao, posiljatelj, kad, uspjelo, greska, cvor)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET akt_id = excluded.akt_id, adresa = excluded.adresa, naziv = excluded.naziv, skupina = excluded.skupina,
	poslao_id = excluded.poslao_id, poslao = excluded.poslao, posiljatelj = excluded.posiljatelj, kad = excluded.kad,
	uspjelo = excluded.uspjelo, greska = excluded.greska, cvor = excluded.cvor`

func slanjeArgs(x *models.SlanjeAkta) []any {
	return []any{x.ID, x.AktID, x.Adresa, x.Naziv, x.Skupina, x.PoslaoID, x.Poslao, x.Posiljatelj, x.Kad.UTC(), boolInt(x.Uspjelo), x.Greska, x.Cvor}
}

// SaveSlanja upisuje zapise slanja, s verzijama u knjizi
func (r *AktiRepository) SaveSlanja(ctx context.Context, slanja []models.SlanjeAkta) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range slanja {
		x := &slanja[i]
		if x.ID == "" {
			x.ID = uuid.Must(uuid.NewV7()).String()
		}
		if _, err := tx.ExecContext(ctx, slanjeUpsert, slanjeArgs(x)...); err != nil {
			return fmt.Errorf("upis slanja: %w", err)
		}
		if _, err := r.rec.Record(ctx, tx, EntitySlanja, x.ID, x); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListSlanja vraća slanja akta, najstarije prvo
func (r *AktiRepository) ListSlanja(ctx context.Context, aktID string) ([]models.SlanjeAkta, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, akt_id, adresa, naziv, skupina, poslao_id, poslao, posiljatelj, kad, uspjelo, greska, cvor
		FROM akti_slanja WHERE akt_id = ? ORDER BY kad, adresa`, aktID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.SlanjeAkta
	for rows.Next() {
		var x models.SlanjeAkta
		var uspjelo int
		if err := rows.Scan(&x.ID, &x.AktID, &x.Adresa, &x.Naziv, &x.Skupina, &x.PoslaoID, &x.Poslao, &x.Posiljatelj, &x.Kad, &uspjelo, &x.Greska, &x.Cvor); err != nil {
			return nil, err
		}
		x.Uspjelo = uspjelo == 1
		out = append(out, x)
	}
	return out, rows.Err()
}

// RacunPoste je korisnikov račun e-pošte na ovom čvoru
type RacunPoste struct {
	UserID   string
	Korisnik string
	Lozinka  []byte // šifrirana
	// OtisakLozinke je otisak sažetka lozinke računa u goCOP-u kad je
	// lozinka e-pošte spremljena (HMAC ključem čvora); prazan kod zapisa
	// otprije otiska. Kad se lozinka računa promijeni, i razmjenom s drugog
	// čvora, otisak se više ne slaže i spremljena lozinka ne vrijedi.
	OtisakLozinke []byte
	// Posluzitelj je otisak poslužitelja e-pošte za koji je lozinka
	// spremljena (posta.Postavke.Otisak); prazan kod zapisa otprije otiska
	Posluzitelj string
	// SazetakLozinke je trenutni sažetak lozinke računa (users.password_hash),
	// pročitan uz zapis za usporedbu s otiskom; ne sprema se
	SazetakLozinke string
	UpdatedAt      time.Time
}

// SaveRacunPoste sprema račun; samo lokalno, bez knjige verzija
func (r *AktiRepository) SaveRacunPoste(ctx context.Context, x *RacunPoste) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO posta_racuni (user_id, korisnik, lozinka, otisak_lozinke, posluzitelj, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET korisnik = excluded.korisnik, lozinka = excluded.lozinka,
			otisak_lozinke = excluded.otisak_lozinke, posluzitelj = excluded.posluzitelj, updated_at = excluded.updated_at`,
		x.UserID, x.Korisnik, x.Lozinka, x.OtisakLozinke, x.Posluzitelj, time.Now().UTC())
	return err
}

// GetRacunPoste čita račun s trenutnim sažetkom lozinke računa; nil kad ga nema
func (r *AktiRepository) GetRacunPoste(ctx context.Context, userID string) (*RacunPoste, error) {
	x := RacunPoste{UserID: userID}
	err := r.db.QueryRowContext(ctx, `SELECT p.korisnik, p.lozinka, p.otisak_lozinke, p.posluzitelj, COALESCE(u.password_hash, ''), p.updated_at
		FROM posta_racuni p LEFT JOIN users u ON u.id = p.user_id WHERE p.user_id = ?`, userID).
		Scan(&x.Korisnik, &x.Lozinka, &x.OtisakLozinke, &x.Posluzitelj, &x.SazetakLozinke, &x.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// SazetakLozinkeRacuna je trenutni sažetak lozinke računa; prazno kad
// računa nema
func (r *AktiRepository) SazetakLozinkeRacuna(ctx context.Context, userID string) (string, error) {
	var h string
	err := r.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&h)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return h, err
}

// KorisniciSRacunomPoste su računi kojima je na ovom čvoru spremljena
// lozinka sandučića
func (r *AktiRepository) KorisniciSRacunomPoste(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id FROM posta_racuni ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// VeziRacunePostePosluzitelju upisuje otisak poslužitelja zapisima koji ga
// još nemaju (spremljeni prije otiska); zapise s otiskom ne dira. Uz prazan
// otisak (pošta nije podešena) takve zapise briše. Javlja koliko je zapisa
// vezano, odnosno obrisano.
func (r *AktiRepository) VeziRacunePostePosluzitelju(ctx context.Context, otisak string) (vezano, obrisano int64, err error) {
	if otisak == "" {
		res, err := r.db.ExecContext(ctx, `DELETE FROM posta_racuni WHERE posluzitelj = ''`)
		if err != nil {
			return 0, 0, err
		}
		obrisano, err = res.RowsAffected()
		return 0, obrisano, err
	}
	res, err := r.db.ExecContext(ctx, `UPDATE posta_racuni SET posluzitelj = ? WHERE posluzitelj = ''`, otisak)
	if err != nil {
		return 0, 0, err
	}
	vezano, err = res.RowsAffected()
	return vezano, 0, err
}

// DeleteRacunPoste briše račun s ovog čvora; javlja je li ga bilo
func (r *AktiRepository) DeleteRacunPoste(ctx context.Context, userID string) (bool, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM posta_racuni WHERE user_id = ?`, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PopuniOtiskeRacunaPoste daje otisak lozinke računa zapisima spremljenima
// prije nego što je otisak postojao, jednom pri pokretanju čvora. Otisak
// se računa iz trenutnog sažetka lozinke, ali samo kad knjiga verzija
// pokazuje da je taj sažetak vrijedio već kad je lozinka e-pošte spremljena;
// inače se lozinka računa poslije mijenjala (sama ili poništenjem, i na
// drugom čvoru) i zapis se briše, pa osoba lozinku e-pošte upiše ponovno.
// Isto i kad računa više nema ili se vrijeme ne da utvrditi.
func (r *AktiRepository) PopuniOtiskeRacunaPoste(ctx context.Context, otisak func(sazetak string) []byte) (popunjeno, obrisano int, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.user_id, COALESCE(u.password_hash, ''), p.updated_at
		FROM posta_racuni p LEFT JOIN users u ON u.id = p.user_id
		WHERE p.otisak_lozinke IS NULL OR length(p.otisak_lozinke) = 0`)
	if err != nil {
		return 0, 0, err
	}
	type zapis struct {
		userID, sazetak string
		spremljen       time.Time
	}
	var zapisi []zapis
	for rows.Next() {
		var z zapis
		if err := rows.Scan(&z.userID, &z.sazetak, &z.spremljen); err != nil {
			rows.Close()
			return 0, 0, err
		}
		zapisi = append(zapisi, z)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	for _, z := range zapisi {
		var ot []byte
		if z.sazetak != "" {
			od, ok, err := r.sazetakVrijediOd(ctx, z.userID, z.sazetak)
			if err != nil {
				return popunjeno, obrisano, err
			}
			if ok && !od.After(z.spremljen) {
				ot = otisak(z.sazetak)
			}
		}
		if len(ot) > 0 {
			if _, err := r.db.ExecContext(ctx, `UPDATE posta_racuni SET otisak_lozinke = ? WHERE user_id = ?`, ot, z.userID); err != nil {
				return popunjeno, obrisano, err
			}
			popunjeno++
			continue
		}
		if _, err := r.DeleteRacunPoste(ctx, z.userID); err != nil {
			return popunjeno, obrisano, err
		}
		obrisano++
	}
	return popunjeno, obrisano, nil
}

// sazetakVrijediOd je vrijeme najstarije verzije računa u knjizi koja nosi
// zadani sažetak lozinke; ok=false kad takve verzije nema
func (r *AktiRepository) sazetakVrijediOd(ctx context.Context, userID, sazetak string) (time.Time, bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT payload, created_at FROM record_versions WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at"), EntityUsers, userID)
	if err != nil {
		return time.Time{}, false, err
	}
	defer rows.Close()
	var od time.Time
	ok := false
	for rows.Next() {
		var payload []byte
		var kad time.Time
		if err := rows.Scan(&payload, &kad); err != nil {
			return time.Time{}, false, err
		}
		var v struct {
			PasswordHash string `json:"password_hash"`
		}
		if json.Unmarshal(payload, &v) != nil || v.PasswordHash != sazetak {
			continue
		}
		if !ok || kad.Before(od) {
			od, ok = kad, true
		}
	}
	return od, ok, rows.Err()
}

// ---- opće postavke ----

// EntityPostavke su opće postavke organizacije u knjizi verzija
const EntityPostavke = "postavke"

// PostavkaPosta je ključ postavki poslužitelja e-pošte (JSON)
const PostavkaPosta = "posta"

const opcaPostavkaUpsert = `INSERT INTO postavke (id, vrijednost, updated_at) VALUES (?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET vrijednost = excluded.vrijednost, updated_at = excluded.updated_at`

// GetPostavka čita opću postavku; prazno kad je nema
func (r *AktiRepository) GetPostavka(ctx context.Context, id string) (string, error) {
	var v string
	err := r.db.QueryRowContext(ctx, `SELECT vrijednost FROM postavke WHERE id = ?`, id).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SavePostavka sprema opću postavku, s verzijom u knjizi
func (r *AktiRepository) SavePostavka(ctx context.Context, id, vrijednost string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, opcaPostavkaUpsert, id, vrijednost, time.Now().UTC()); err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityPostavke, id, Postavka{ID: id, Vrijednost: vrijednost}); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- potpis e-pošte ----

// EntityPotpisi su potpisi e-pošte korisnika u knjizi verzija
const EntityPotpisi = "posta_potpisi"

// PotpisPoste je potpis kojim korisnik završava pisma
type PotpisPoste struct {
	UserID string `json:"user_id"`
	HTML   string `json:"html"`
}

const potpisUpsert = `INSERT INTO posta_potpisi (user_id, html, updated_at) VALUES (?, ?, ?)
	ON CONFLICT(user_id) DO UPDATE SET html = excluded.html, updated_at = excluded.updated_at`

// GetPotpis čita potpis korisnika; prazno kad ga nema
func (r *AktiRepository) GetPotpis(ctx context.Context, userID string) (string, error) {
	var h string
	err := r.db.QueryRowContext(ctx, `SELECT html FROM posta_potpisi WHERE user_id = ?`, userID).Scan(&h)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return h, err
}

// SavePotpis sprema potpis, s verzijom u knjizi
func (r *AktiRepository) SavePotpis(ctx context.Context, p *PotpisPoste) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, potpisUpsert, p.UserID, p.HTML, time.Now().UTC()); err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityPotpisi, p.UserID, p); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- žig centra ----

// EntityZigovi su skenirani žigovi centara u knjizi verzija
const EntityZigovi = "zigovi"

const zigUpsert = `INSERT INTO zigovi (sektor, mime, slika, uredio, updated_at) VALUES (?, ?, ?, ?, ?)
	ON CONFLICT(sektor) DO UPDATE SET mime = excluded.mime, slika = excluded.slika, uredio = excluded.uredio, updated_at = excluded.updated_at`

// GetZig čita žig sektora; nil kad ga nema
func (r *AktiRepository) GetZig(ctx context.Context, sektor string) (*models.Zig, error) {
	z := models.Zig{Sektor: sektor}
	err := r.db.QueryRowContext(ctx, `SELECT mime, slika, uredio, updated_at FROM zigovi WHERE sektor = ?`, sektor).Scan(&z.Mime, &z.Slika, &z.Uredio, &z.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &z, nil
}

// SaveZig sprema žig, s verzijom u knjizi
func (r *AktiRepository) SaveZig(ctx context.Context, z *models.Zig) error {
	z.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, zigUpsert, z.Sektor, z.Mime, z.Slika, z.Uredio, z.UpdatedAt); err != nil {
		return err
	}
	if _, err := r.rec.Record(ctx, tx, EntityZigovi, z.Sektor, z); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteZig briše žig sektora
func (r *AktiRepository) DeleteZig(ctx context.Context, sektor string) error {
	z, err := r.GetZig(ctx, sektor)
	if err != nil || z == nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM zigovi WHERE sektor = ?`, sektor); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityZigovi, sektor, z); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- sken vlastoručnog potpisa ----

// Sken potpisa ostaje samo na čvoru na kojem je učitan, šifriran ključem
// čvora: ne ide u knjigu verzija ni drugim čvorovima. Na PDF akta dolazi
// pri ovjeri, a PDF s otiskom se sprema kao izvornik i on se dijeli.

const potpisSlikaUpsert = `INSERT INTO potpisi_slike (user_id, mime, slika, updated_at) VALUES (?, ?, ?, ?)
	ON CONFLICT(user_id) DO UPDATE SET mime = excluded.mime, slika = excluded.slika, updated_at = excluded.updated_at`

// GetPotpisSlika čita sken potpisa korisnika; nil kad ga nema
func (r *AktiRepository) GetPotpisSlika(ctx context.Context, userID string) (*models.PotpisSlika, error) {
	z := models.PotpisSlika{UserID: userID}
	err := r.db.QueryRowContext(ctx, `SELECT mime, slika, updated_at FROM potpisi_slike WHERE user_id = ?`, userID).Scan(&z.Mime, &z.Slika, &z.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &z, nil
}

// SavePotpisSlika sprema šifrirani sken potpisa, samo lokalno
func (r *AktiRepository) SavePotpisSlika(ctx context.Context, z *models.PotpisSlika) error {
	z.UpdatedAt = time.Now().UTC()
	_, err := r.db.ExecContext(ctx, potpisSlikaUpsert, z.UserID, z.Mime, z.Slika, z.UpdatedAt)
	return err
}

// DeletePotpisSlika briše sken potpisa korisnika s ovog čvora
func (r *AktiRepository) DeletePotpisSlika(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM potpisi_slike WHERE user_id = ?`, userID)
	return err
}

// PostavkaOpcije je ključ općih prekidača programa (JSON models.Opcije)
const PostavkaOpcije = "opcije"

// PostavkaTema je ključ boja programa iz Administracije › Tema (JSON models.Tema)
const PostavkaTema = "tema"

// PostavkaKarta je ključ izgleda objekata i podloga iz Administracije › Karte
// (JSON models.PostavkeKarte)
const PostavkaKarta = "karta"

// PostavkaKartaBezInterneta je ključ opisa zadane karte bez interneta (JSON
// models.VektorskaKarta); prazna vrijednost znači da karte nema. Zaseban je
// od PostavkaKarta, jer 0.0.45 pri spremanju postavki karata prepiše cijeli
// zapis i tako bi opis maknuo svim čvorovima.
const PostavkaKartaBezInterneta = "karta_bez_interneta"

// PostavkaLed je ključ sezone leda iz Postavki prognoze › Led (JSON
// led.Sezona): vrijedi u cijeloj mreži, jer o njoj ovise i izdavač
// (kad preuzima temperature) i ostala računala (kad pokazuju led).
const PostavkaLed = "led"

// PostavkaNapomenaPodataka je ključ napomene administratora na vrhu stranice
// Prognoze (obični tekst); prazna vrijednost znači da napomene nema.
const PostavkaNapomenaPodataka = "napomena_podataka"

// DeleteAktTrajno briše akt bez obzira na stanje, s izvornikom i dnevnikom
// slanja; svako brisanje ostaje zabilježeno u knjizi verzija
func (r *AktiRepository) DeleteAktTrajno(ctx context.Context, id string) error {
	a, err := r.GetAkt(ctx, id)
	if err != nil || a == nil {
		return err
	}
	slanja, _ := r.ListSlanja(ctx, id)
	iz, err := r.ZapisIzvornika(ctx, id)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, sl := range slanja {
		if _, err := tx.ExecContext(ctx, `DELETE FROM akti_slanja WHERE id = ?`, sl.ID); err != nil {
			return err
		}
		if _, err := r.rec.Archive(ctx, tx, EntitySlanja, sl.ID, sl); err != nil {
			return err
		}
	}
	if err := r.obrisiIzvornik(ctx, tx, iz); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM akti WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := r.rec.Archive(ctx, tx, EntityAkti, id, a); err != nil {
		return err
	}
	return tx.Commit()
}

// obrisiIzvornik briše zapis izvornika akta i bilježi brisanje u knjizi;
// ništa kad akt izvornika nema
func (r *AktiRepository) obrisiIzvornik(ctx context.Context, tx *sql.Tx, iz *Izvornik) error {
	if iz == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM akti_izvornici WHERE akt_id = ?`, iz.AktID); err != nil {
		return err
	}
	_, err := r.rec.Archive(ctx, tx, EntityIzvornici, iz.AktID, iz)
	return err
}
