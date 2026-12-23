package repository

// Vremena koja se ne daju pročitati u već upisanim redcima. Program koji
// vremena nije provjeravao mogao je primiti zapis s godinom prije 1. ili
// nakon 9999. (ledger.IspravnoVrijeme). Takav se redak ne da pročitati, a
// zbog računa ili dužnosti s takvim vremenom stane cijela primjena
// primljenog. Popravak ide jednom, pri pokretanju, prije obnove iz knjige:
//
//   - mijenja se samo nečitljivo vrijeme, u istom retku i bez nove verzije
//     (tablicaVremena.stupci): dobiva ga iz zadnje ispravne verzije zapisa, a
//     bez nje iz oznake zadnje verzije ili trenutka popravka;
//   - istek dužnosti (istek) ne vraća se odavde iz knjige, jer nosi prava:
//     dužnost se pokaže kao istekla, a ispravna verzija iz knjige ide svojim
//     putem i čeka potvrdu gdje je treba (apply_ograda_prava.go);
//   - očitanje, ispravak, bilješka i oznaka kvara bez trenutka na koji se
//     odnose nemaju smisla (trenutak): redak se miče, a obnova pri
//     pokretanju ga složi iz zadnje ispravne verzije, ako je ima;
//   - dnevni list slaže se iznova iz povijesti (slaze).
//
// Računi, dužnosti i ono što je čovjek upisao ostaju zapisani u
// popravljena_vremena, za obavijest na Održavanju baze.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
)

// tablicaVremena su stupci s vremenom jedne tablice površine i što se radi
// kad se neko od njih ne da pročitati. Popisi stupaca su odvojeni razmakom.
type tablicaVremena struct {
	tablica string
	entitet string // entitet u knjizi; prazno znači isti naziv kao tablica
	kljuc   string // stupac s oznakom zapisa; prazno znači id

	stupci   string // vrijeme se zamjenjuje
	mjesni   string // oni od stupaca koji se čuvaju u mjesnom vremenu (vrijemeZaBazu)
	istek    string // istek prava: dobiva vrijeme koje je prošlo
	trenutak string // trenutak na koji se zapis odnosi: bez njega se redak miče
	slaze    bool   // redak se slaže iz povijesti (primijeniListIzPovijesti)

	nikadPrazno bool  // vrijeme kojeg nema ni u ispravnoj verziji nije prazno
	trag        *trag // što o popravljenom ili maknutom retku ide u popravljena_vremena
}

// trag su izrazi nad retkom prije popravka; uvjet kaže koji se redci bilježe
type trag struct{ uvjet, letva, vrijednost, tko string }

// tabliceVremena su sve tablice koje putuju razmjenom i imaju vrijeme.
// Tablica s vremenom koje ovdje nema mora biti među obrazloženim iznimkama
// (TestTabliceVremenaPotpune).
var tabliceVremena = []tablicaVremena{
	// prava: redak uvijek ostaje
	{tablica: EntityUsers, stupci: "last_login_at created_at updated_at pin_adresa_potvrdena_kad odlazak_dan", nikadPrazno: true,
		trag: &trag{uvjet: "1", letva: "''", vrijednost: "''", tko: "id"}},
	{tablica: EntityDuties, stupci: "created_at", istek: "expires_at rok",
		trag: &trag{uvjet: "1", letva: "''", vrijednost: "title", tko: "user_id"}},

	// zapis o jednom trenutku
	{tablica: EntityReadings, trenutak: "measured_at", stupci: "created_at updated_at", trag: &trag{
		uvjet: "source = 'RUČNO' OR user_id <> ''",
		letva: "CASE WHEN structure_id <> '' THEN structure_id ELSE station_id END",
		vrijednost: `COALESCE('vodostaj ' || level_cm || ' cm; ', '') || COALESCE('nizvodno ' || level2_cm || ' cm; ', '')
			|| COALESCE('temperatura ' || replace(temp_c, '.', ',') || ' °C; ', '') || COALESCE('protok ' || replace(flow_m3s, '.', ',') || ' m³/s; ', '')
			|| COALESCE('kiša ' || replace(rain_mm, '.', ',') || ' mm; ', '') || note`,
		tko: "CASE WHEN user_id <> '' THEN user_id ELSE observer END"}},
	{tablica: EntityOdbacena, trenutak: "kad", stupci: "zabiljezeno", trag: &trag{
		uvjet: "ispravak <> ''", letva: "replace(replace(letva, 'station:', ''), 'structure:', '')",
		vrijednost: "'prije ispravka: ' || opis", tko: "''"}},
	{tablica: EntityIspravci, trenutak: "vrijeme", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'ispravak ' || velicina || ': ' || replace(vrijednost, '.', ',') || '; ' || razlog", tko: "ispravio"}},
	{tablica: EntityBiljeske, trenutak: "vrijeme", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'bilješka: ' || tekst", tko: "tko"}},
	{tablica: EntityKvaroviUredjaja, trenutak: "od do_", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'kvar uređaja: ' || razlog", tko: "oznacio"}},

	{tablica: EntityVodocuvarski, slaze: true, trenutak: "datum napisano_at predano_at potvrdeno_at created_at updated_at"},

	// ostalo: zamjenjuje se samo vrijeme
	{tablica: EntityAkti, stupci: "vodostaj_kad vrijedi izradeno_at ovjereno_at created_at updated_at"},
	{tablica: EntityIzvornici, kljuc: "akt_id", stupci: "created_at"},
	{tablica: EntityRjesenjaOznaka, stupci: "kad"},
	{tablica: EntitySlanja, stupci: "kad"},
	{tablica: EntitySprance, kljuc: "sektor", stupci: "updated_at"},
	{tablica: EntityBlagdani, stupci: "updated_at"},
	{tablica: EntityContractorAssignments, stupci: "updated_at"},
	{tablica: EntityContractors, stupci: "updated_at"},
	{tablica: EntityCuvaniDani, kljuc: "dan", stupci: "oznaceno"},
	{tablica: EntityEpisodes, stupci: "started_at ended_at peak_at threshold_at created_at updated_at"},
	{tablica: EntityDezurstva, stupci: "od do_ potvrdeno_at created_at updated_at"},
	{tablica: EntityDnevnaIzvjesca, stupci: "izradeno_at predano_at created_at updated_at"},
	{tablica: EntitySektorskaIzvjesca, stupci: "izradeno_at predano_at created_at updated_at"},
	{tablica: EntityJournalEntries, stupci: "happened_at odgovor_at created_at updated_at", mjesni: "happened_at odgovor_at"},
	{tablica: EntityJournalSheets, stupci: "contractor_confirmed_at supervisor_confirmed_at created_at updated_at"},
	{tablica: EntityJournals, stupci: "started_at ended_at created_at updated_at dezurni_od zakljuceno_at", mjesni: "started_at ended_at dezurni_od"},
	{tablica: EntityJournalIzvornici, kljuc: "journal_id", stupci: "updated_at"},
	{tablica: EntityKisomjeri, kljuc: "code", stupci: "created_at updated_at"},
	{tablica: EntityKoeficijenti, stupci: "updated_at"},
	{tablica: EntityMaintainedWaters, stupci: "created_at updated_at"},
	{tablica: EntityMtsPopisi, stupci: "izradeno_at zakljuceno_at created_at updated_at"},
	{tablica: EntityMtsPotrebe, stupci: "updated_at"},
	{tablica: EntityMtsPromet, stupci: "created_at updated_at"},
	{tablica: EntityMtsSkladista, stupci: "created_at updated_at"},
	{tablica: EntityMtsVrste, stupci: "updated_at"},
	{tablica: EntityObracunPostavke, stupci: "updated_at"},
	{tablica: EntityOrgTerms, stupci: "updated_at"},
	{tablica: EntityPotpisi, kljuc: "user_id", stupci: "updated_at"},
	{tablica: EntityPostavke, stupci: "updated_at"},
	{tablica: EntityPotpisniIzdavatelji, kljuc: "cvor", stupci: "created_at"},
	{tablica: EntityPotpisniKljucevi, kljuc: "user_id", stupci: "created_at updated_at"},
	{tablica: EntityPrijave, stupci: "objavljeno_at created_at updated_at"},
	{tablica: EntityPrijaveIzvornici, kljuc: "prijava_id", stupci: "updated_at"},
	{tablica: EntityPrijaveGresaka, stupci: "created_at updated_at objavljeno_at"},
	{tablica: EntityPrijaveGresakaOdgovori, stupci: "created_at"},
	{tablica: EntityPrimatelji, stupci: "updated_at"},
	{tablica: EntityPropisi, stupci: "created_at updated_at"},
	{tablica: EntityPropisiIzmjene, stupci: "created_at updated_at"},
	{tablica: EntityPropisiPotvrde, stupci: "potvrdjeno created_at"},
	{tablica: EntityRoleModules, kljuc: "role", stupci: "updated_at"},
	{tablica: EntityUserModules, kljuc: "user_id", stupci: "updated_at"},
	{tablica: EntitySections, kljuc: "code", stupci: "created_at updated_at"},
	{tablica: "section_stations", entitet: EntitySections, kljuc: "section_code", stupci: "created_at"},
	{tablica: "section_structures", entitet: EntitySections, kljuc: "section_code", stupci: "created_at"},
	{tablica: "section_territories", entitet: EntitySections, kljuc: "section_code", stupci: "created_at"},
	{tablica: EntitySluzbe, stupci: "updated_at"},
	{tablica: EntityStations, stupci: "created_at updated_at"},
	{tablica: EntityStructures, stupci: "created_at updated_at"},
	{tablica: EntityVodocuvarskiIzvornici, kljuc: "list_id", stupci: "updated_at"},
	{tablica: EntityZadaci, stupci: "zadano_at obavljeno_at updated_at"},
	{tablica: EntityWorkItems, stupci: "created_at updated_at"},
	{tablica: EntityZigovi, kljuc: "sektor", stupci: "updated_at"},
}

func (t tablicaVremena) imeEntiteta() string {
	if t.entitet != "" {
		return t.entitet
	}
	return t.tablica
}

func (t tablicaVremena) stupacKljuca() string {
	if t.kljuc != "" {
		return t.kljuc
	}
	return "id"
}

// sviStupci su svi stupci s vremenom, najprije oni koji odlučuju o retku
func (t tablicaVremena) sviStupci() []string {
	return strings.Fields(t.trenutak + " " + t.istek + " " + t.stupci)
}

// necitljivo je uvjet da se bar jedan od stupaca ne da pročitati; prazan
// stupac (NULL) se ne broji
func necitljivo(stupci []string) string {
	uvjeti := make([]string, len(stupci))
	for i, s := range stupci {
		uvjeti[i] = "NOT (" + ledger.UvjetVremena(s) + ")"
	}
	return "(" + strings.Join(uvjeti, " OR ") + ")"
}

// PopravakVremena je što je popravak napravio, za dnevnik: po tablici broj
// zapisa, a oznake samo za račune, dužnosti i ručno upisano
type PopravakVremena struct{ redci []string }

// String je opis za dnevnik; prazan kad nije bilo što popraviti
func (p PopravakVremena) String() string { return strings.Join(p.redci, "; ") }

// popravakVremena je oznaka obavljenog popravka u data_fixups
const popravakVremena = "vremena-izvan-godina"

// PopraviNecitljivaVremena popravi vremena na površini koja se ne daju
// pročitati. Ide jednom po bazi, jer nova takva vremena knjiga i primjena
// više ne primaju. Svaka tablica ide u svojoj transakciji: greška u jednoj ne
// zaustavlja ostale, a popravak se tada ponovi pri sljedećem pokretanju.
func PopraviNecitljivaVremena(ctx context.Context, baza *sql.DB) (PopravakVremena, error) {
	var p PopravakVremena
	gotovo, err := popravakObavljen(ctx, baza, popravakVremena)
	if err != nil || gotovo {
		return p, err
	}
	var greske []error
	sad := time.Now().UTC()
	for _, t := range tabliceVremena {
		opis, err := popraviTablicu(ctx, baza, t, sad)
		if err != nil {
			greske = append(greske, fmt.Errorf("vremena u %s: %w", t.tablica, err))
		}
		if opis != "" {
			p.redci = append(p.redci, opis)
		}
	}
	if len(greske) == 0 {
		_, err = baza.ExecContext(ctx, `INSERT INTO data_fixups (name, applied_at, changed) VALUES (?, ?, ?)`, popravakVremena, sad, len(p.redci))
		greske = append(greske, err)
	}
	return p, errors.Join(greske...)
}

// popraviTablicu popravi redke jedne tablice u jednoj transakciji
func popraviTablicu(ctx context.Context, baza *sql.DB, t tablicaVremena, sad time.Time) (string, error) {
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	redci, err := necitljiviRedci(ctx, tx, t)
	if err != nil || len(redci) == 0 {
		return "", err
	}
	zabiljezeni, err := popraviRedke(ctx, tx, t, redci, sad)
	if err != nil {
		return "", err
	}
	opis := fmt.Sprintf("%s %d", t.tablica, len(redci))
	if len(zabiljezeni) > 0 {
		opis += " (" + strings.Join(zabiljezeni, ", ") + ")"
	}
	return opis, tx.Commit()
}

// popraviRedke popravi redke jedne tablice; vraća oznake zabilježenih
func popraviRedke(ctx context.Context, tx *sql.Tx, t tablicaVremena, redci []necitljivRedak, sad time.Time) ([]string, error) {
	var zabiljezeni []string
	for _, r := range redci {
		zabiljezen, err := popraviRedak(ctx, tx, t, r, sad)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.id, err)
		}
		if zabiljezen {
			zabiljezeni = append(zabiljezeni, r.id)
		}
	}
	return zabiljezeni, nil
}

// necitljivRedak je redak površine s bar jednim vremenom koje se ne da
// pročitati: oznaka zapisa i ta vremena kako u bazi pišu, po stupcu
type necitljivRedak struct {
	id      string
	vremena map[string]string
}

// ima javlja je li neki od stupaca nečitljiv i prvi takav kako piše
func (r necitljivRedak) ima(stupci string) (string, bool) {
	for _, s := range strings.Fields(stupci) {
		if v, los := r.vremena[s]; los {
			return v, true
		}
	}
	return "", false
}

func necitljiviRedci(ctx context.Context, tx *sql.Tx, t tablicaVremena) ([]necitljivRedak, error) {
	stupci := t.sviStupci()
	izrazi := make([]string, len(stupci))
	for i, s := range stupci {
		izrazi[i] = "CASE WHEN " + necitljivo([]string{s}) + " THEN CAST(" + s + " AS TEXT) END"
	}
	var out []necitljivRedak
	// veza dionice ima više redaka s istom oznakom; popravljaju se zajedno
	err := citajRedove(ctx, tx, `SELECT DISTINCT CAST(`+t.stupacKljuca()+` AS TEXT), `+strings.Join(izrazi, ", ")+` FROM `+t.tablica+
		` WHERE `+necitljivo(stupci), nil, func(rows *sql.Rows) error {
		r := necitljivRedak{vremena: map[string]string{}}
		tekst := make([]sql.NullString, len(stupci))
		adrese := []any{&r.id}
		for i := range tekst {
			adrese = append(adrese, &tekst[i])
		}
		err := rows.Scan(adrese...)
		for i, s := range stupci {
			if tekst[i].Valid {
				r.vremena[s] = tekst[i].String
			}
		}
		out = append(out, r)
		return err
	})
	return out, err
}

// popraviRedak popravi jedan redak; javlja je li zabilježen za obavijest
func popraviRedak(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak, sad time.Time) (bool, error) {
	if t.slaze {
		return false, primijeniListIzPovijesti(ctx, tx, r.id)
	}
	kako, bezTrenutka := r.ima(t.trenutak)
	if t.trenutak != "" && !bezTrenutka {
		// redak ostaje, pa o njemu nema što javiti
		return false, zamijeniVremena(ctx, tx, t, r, sad)
	}
	zabiljezen, err := zabiljezi(ctx, tx, t, r.id, kako, sad)
	switch {
	case err != nil:
	case bezTrenutka:
		_, err = tx.ExecContext(ctx, `DELETE FROM `+t.tablica+` WHERE id = ?`, r.id)
	default:
		err = errors.Join(istekni(ctx, tx, t, r, sad), zamijeniVremena(ctx, tx, t, r, sad))
	}
	return zabiljezen, err
}

// zabiljezi upisuje trag retka prije popravka; javlja je li ga trebalo. Što
// je upisao čovjek bilježi se i kad knjiga ima raniju ispravnu verziju, jer
// je ono što je zadnje upisao s površine nestalo.
func zabiljezi(ctx context.Context, tx *sql.Tx, t tablicaVremena, id, kako string, sad time.Time) (bool, error) {
	if t.trag == nil {
		return false, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO popravljena_vremena (tablica, zapis, letva, vrijednost, tko, vrijeme, kad)
		SELECT ?, id, COALESCE(`+t.trag.letva+`, ''), rtrim(COALESCE(`+t.trag.vrijednost+`, ''), '; '), COALESCE(`+t.trag.tko+`, ''), ?, ?
		FROM `+t.tablica+` WHERE id = ? AND (`+t.trag.uvjet+`)`, t.tablica, kako, sad, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// istekni upisuje dužnosti istek koji je prošao, u oba stupca: istek se
// privremenoj dužnosti računa i iz zadanog dana, pa bi je dan koji je ostao
// čitljiv ili prazan vratio na snagu. Minuta unatrag je zato što se
// usporedba s bazom radi na sekundu.
func istekni(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak, sad time.Time) error {
	if _, los := r.ima(t.istek); !los {
		return nil
	}
	stupci := strings.Fields(t.istek)
	_, err := tx.ExecContext(ctx, `UPDATE `+t.tablica+` SET (`+strings.Join(stupci, ", ")+`) = (`+
		strings.Join(slices.Repeat([]string{"?1"}, len(stupci)), ", ")+`) WHERE id = ?2`, sad.Add(-time.Minute), r.id)
	return err
}

// zamijeniVremena upisuje novo vrijeme u nečitljive stupce retka
func zamijeniVremena(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak, sad time.Time) error {
	if _, los := r.ima(t.stupci); !los {
		return nil
	}
	i, err := izvorVremena(ctx, tx, t, r.id, sad)
	for _, s := range strings.Fields(t.stupci) {
		if _, los := r.vremena[s]; !los || err != nil {
			continue
		}
		_, err = tx.ExecContext(ctx, `UPDATE `+t.tablica+` SET `+s+` = COALESCE(?,
			CASE WHEN ? OR (SELECT "notnull" FROM pragma_table_info(?) WHERE name = ?) THEN ? END)
			WHERE `+t.stupacKljuca()+` = ? AND `+necitljivo([]string{s}),
			i.vrijeme(s, t.mjesni), i.polja == nil || t.nikadPrazno, t.tablica, s, i.zamjena.UTC(), r.id)
	}
	return err
}

// izvor je otkud redak dobiva vrijeme: polja zadnje ispravne verzije (nil kad
// je nema) i vrijeme kad ga ondje nema
type izvor struct {
	polja   map[string]json.RawMessage
	zamjena time.Time
}

// izvorVremena traži zadnju živu verziju zapisa koja ide na površinu. Bez nje
// vrijeme je iz oznake zadnje verzije, a bez ikakve verzije ili uz oznaku iz
// budućnosti trenutak popravka.
func izvorVremena(ctx context.Context, tx *sql.Tx, t tablicaVremena, id string, sad time.Time) (izvor, error) {
	i := izvor{zamjena: sad}
	verzije, err := verzijeZapisaTx(ctx, tx, t.imeEntiteta(), id)
	if err != nil {
		return i, err
	}
	for j := len(verzije) - 1; j >= 0; j-- {
		if v := verzije[j]; !v.Archived {
			i.zamjena = v.CreatedAt
			return i, json.Unmarshal(v.Payload, &i.polja)
		}
	}
	var oznaka sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT MAX(version_id) FROM record_versions WHERE entity = ? AND entity_id = ?`, t.imeEntiteta(), id).Scan(&oznaka)
	if v, los := uuid.Parse(oznaka.String); los == nil && v.Version() == 7 {
		if kad := time.Unix(v.Time().UnixTime()); kad.Before(sad) {
			i.zamjena = kad
		}
	}
	return i, err
}

// vrijeme je vrijeme stupca iz ispravne verzije, u zoni u kojoj ga stupac
// čuva; nil kad ga ondje nema
func (i izvor) vrijeme(stupac, mjesni string) any {
	var v *time.Time
	// polje koje nije vrijeme isto je što i polje kojeg nema
	if json.Unmarshal(i.polja[strings.TrimSuffix(stupac, "_")], &v) != nil || v == nil {
		return nil
	}
	if strings.Contains(" "+mjesni+" ", " "+stupac+" ") {
		return vrijemeZaBazu(*v)
	}
	return v.UTC()
}

// ---- obavijest na Održavanju baze ----

// Stanja popravljenog zapisa u trenutku prikaza
const (
	PopravljenoVrijedi = "vrijedi" // račun postoji, dužnost vrijedi, očitanje je vraćeno na raniji upis
	PopravljenoIsteklo = "isteklo" // dužnost je istekla i treba novi rok
	PopravljenoCeka    = "ceka"    // dužnost čeka potvrdu promjene prava
	PopravljenoNema    = "nema"    // zapisa više nema
)

// PopravljenZapis je račun, dužnost ili ručni zapis kojem se vrijeme nije
// dalo pročitati, za globalnog administratora
type PopravljenZapis struct {
	Tablica, Zapis string
	Tko            string // čiji je račun ili dužnost, ili tko je zapis upisao
	RacunID        string // račun te osobe; prazno kad ga nema
	Letva          string
	Vrijednost     string // naziv dužnosti, ili što je pisalo u ručnom zapisu
	Vrijeme        string // nečitljivo vrijeme ručnog zapisa kako je pisalo
	Stanje         string // Popravljeno*
}

// Racun: popravljen je račun
func (p PopravljenZapis) Racun() bool { return p.Tablica == EntityUsers }

// Duznost: popravljena je dužnost
func (p PopravljenZapis) Duznost() bool { return p.Tablica == EntityDuties }

// PopravljenaVremena su zapisi koje globalni administrator još nije
// potvrdio da je pregledao: računi, dužnosti, pa ručni zapisi
func PopravljenaVremena(ctx context.Context, baza *sql.DB) ([]PopravljenZapis, error) {
	postoji := `CASE p.tablica`
	for _, t := range tabliceVremena {
		if t.trag != nil {
			postoji += ` WHEN '` + t.tablica + `' THEN EXISTS (SELECT 1 FROM ` + t.tablica + ` WHERE id = p.zapis)`
		}
	}
	var out []PopravljenZapis
	err := citajRedove(ctx, baza, `SELECT p.tablica, p.zapis, COALESCE(u.full_name, p.tko), COALESCE(u.id, ''),
			COALESCE((SELECT name FROM stations WHERE code = p.letva OR id = p.letva), (SELECT name FROM structures WHERE id = p.letva), p.letva),
			p.vrijednost, p.vrijeme,
			CASE WHEN EXISTS (SELECT 1 FROM prava_na_potvrdi WHERE entity = p.tablica AND entity_id = p.zapis AND stanje = ?) THEN ?
				WHEN NOT `+postoji+` END OR d.is_active = 0 THEN ?
				WHEN datetime(substr(d.expires_at, 1, 19)) <= CURRENT_TIMESTAMP THEN ?
				ELSE ? END
		FROM popravljena_vremena p
		LEFT JOIN users u ON u.id = p.tko
		LEFT JOIN duties d ON p.tablica = ? AND d.id = p.zapis
		WHERE p.pregledano IS NULL
		ORDER BY p.tablica = ? DESC, p.tablica = ? DESC, p.tablica, p.letva, p.zapis`,
		[]any{PravaCeka, PopravljenoCeka, PopravljenoNema, PopravljenoIsteklo, PopravljenoVrijedi, EntityDuties, EntityUsers, EntityDuties},
		func(rows *sql.Rows) error {
			var p PopravljenZapis
			err := rows.Scan(&p.Tablica, &p.Zapis, &p.Tko, &p.RacunID, &p.Letva, &p.Vrijednost, &p.Vrijeme, &p.Stanje)
			out = append(out, p)
			return err
		})
	return out, err
}

// PotvrdiPopravljenaVremena bilježi da je globalni administrator pregledao
// popis; zapisi ostaju u bazi, ali se više ne prikazuju
func PotvrdiPopravljenaVremena(ctx context.Context, baza *sql.DB) error {
	_, err := baza.ExecContext(ctx, `UPDATE popravljena_vremena SET pregledano = ? WHERE pregledano IS NULL`, time.Now().UTC())
	return err
}
