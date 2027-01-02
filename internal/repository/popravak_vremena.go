package repository

// Vremena koja se ne daju pročitati u već upisanim redcima. Program koji
// vremena nije provjeravao mogao je primiti zapis s godinom prije 1. ili
// nakon 9999. (ledger.IspravnoVrijeme). Takav se redak ne da pročitati, a
// zbog računa ili dužnosti s takvim vremenom stane cijela primjena
// primljenog. Popravak ide pri pokretanju, prije obnove iz knjige (očitanja
// jednom, ostale tablice svaki put):
//
//   - mijenja se samo nečitljivo vrijeme, u istom retku i bez nove verzije
//     (tablicaVremena.stupci): dobiva ga iz zadnje ispravne verzije zapisa, a
//     bez nje iz oznake zadnje verzije ili trenutka popravka;
//   - istek dužnosti (istek) ne vraća se odavde iz knjige, jer nosi prava:
//     dužnost je odmah istekla, bez čekanja potvrde. Kad je istek nečitljiv i
//     u zadnjoj verziji, to pamti istek_popravkom, pa je ni obnova ni
//     kasnija primjena ne vrate (uzIstekPopravkom); inače ispravna verzija
//     iz knjige ide svojim putem i čeka potvrdu gdje je treba;
//   - očitanje, ispravak, bilješka i oznaka kvara bez trenutka na koji se
//     odnose nemaju smisla (trenutak): redak se miče, a obnova pri
//     pokretanju ga složi iz zadnje ispravne verzije, ako je ima. Kvar kojem
//     je nečitljiv samo kraj ostaje, bez kraja;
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
	"log"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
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
	kraj     string // kraj zapisa: isprazni se, a redak ostaje
	slaze    bool   // redak se slaže iz povijesti (primijeniListIzPovijesti)

	nikadPrazno bool  // vrijeme kojeg nema ni u ispravnoj verziji nije prazno
	trag        *trag // što o popravljenom ili maknutom retku ide u popravljena_vremena
}

// trag su izrazi nad retkom prije popravka; uvjet kaže koji se redci bilježe
type trag struct{ uvjet, letva, vrijednost, tko string }

// nazivSQL je izraz koji oznaku iz stupca pretvara u naziv za prikaz; NULL
// kad oznaka nema naziva
func nazivSQL(stupac string, oznake []string, naziv func(string) string) string {
	izraz := "CASE " + stupac
	for _, o := range oznake {
		izraz += " WHEN '" + o + "' THEN '" + naziv(o) + "'"
	}
	return izraz + " END"
}

// vodostajSQL je SQL izraz za prikaz vodostaja očitanja: kotu ispisuje u
// m n. J. m. (kao models.KotaTekst), a običan vodostaj u cm.
func vodostajSQL(oznaka, stupac, uvjetKote string) string {
	return fmt.Sprintf("COALESCE('%s ' || CASE WHEN %s IS NOT NULL THEN "+
		"CASE WHEN %s THEN replace(printf('%%.2f', %s / 100.0), '.', ',') || ' %s' ELSE %s || ' cm' END "+
		"END || '; ', '')",
		oznaka, stupac, uvjetKote, stupac, models.JedinicaKote, stupac)
}

// vrijednostOcitanja je izraz za sve što je u očitanju upisano, riječima
var vrijednostOcitanja = strings.Join([]string{
	vodostajSQL("vodostaj", "level_cm",
		fmt.Sprintf("((kota_cm IS NOT NULL AND kota_cm = level_cm) OR (jedinica = '%s' AND level_cm BETWEEN %d AND %d))",
			models.JedinicaM, models.KotaNajmanjeCm, models.KotaNajviseCm)),
	vodostajSQL("nizvodno", "level2_cm",
		fmt.Sprintf("level2_cm BETWEEN %d AND %d", models.KotaNajmanjeCm, models.KotaNajviseCm)),
	`COALESCE('temperatura ' || replace(temp_c, '.', ',') || ' °C; ', '')`,
	`COALESCE('protok ' || replace(flow_m3s, '.', ',') || ' m³/s; ', '')`,
	`COALESCE('kiša ' || replace(rain_mm, '.', ',') || ' mm; ', '')`,
	`COALESCE(` + nazivSQL("led", append([]string{models.LedNeodredjen}, models.LedenePojave...), models.NazivLeda) + ` || COALESCE(' ' || led_posto || ' %', '') || '; ', '')`,
	`COALESCE('stanje: ' || ` + nazivSQL("structure_state", models.StructureStates, models.StructureStateLabel) + ` || '; ', '')`,
	`COALESCE('zapornica ' || ` + nazivSQL("gate", append([]string{models.GatePartial}, models.Gates...), models.GateLabel) + ` || COALESCE(' ' || gate_pct || ' %', '') || '; ', '')`,
	`COALESCE('agregat 1: ' || ag_hours_1 || ' h; ', '')`,
	`COALESCE('agregat 2: ' || ag_hours_2 || ' h; ', '')`,
	`COALESCE('agregat 3: ' || ag_hours_3 || ' h; ', '')`,
	`COALESCE((SELECT group_concat('agregat ' || (s.key + 4) || ': ' || s.value || ' h; ', '')
		FROM json_each(CASE WHEN json_valid(ag_hours_dalje) THEN ag_hours_dalje END) s WHERE s.value IS NOT NULL), '')`,
	`note`}, " || ")

// danListaSQL je dan dnevnog lista za prikaz; prazno kad se ne da pročitati
var danListaSQL = `CASE WHEN ` + ledger.UvjetVremena("datum") + ` THEN ' za ' || ltrim(substr(datum, 9, 2), '0') || '. ' ||
	ltrim(substr(datum, 6, 2), '0') || '. ' || substr(datum, 1, 4) || '.' ELSE '' END`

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
		uvjet:      "source = 'RUČNO' OR user_id <> '' OR " + tragCovjekaSQL + " OR " + models.UvjetZamijenjenog("readings"),
		letva:      "CASE WHEN structure_id <> '' THEN structure_id ELSE station_id END",
		vrijednost: vrijednostOcitanja,
		tko:        "CASE WHEN user_id <> '' THEN user_id ELSE observer END"}},
	{tablica: EntityOdbacena, trenutak: "kad", stupci: "zabiljezeno", trag: &trag{
		uvjet: "ispravak <> ''", letva: "replace(replace(letva, 'station:', ''), 'structure:', '')",
		vrijednost: "'prije ispravka: ' || opis", tko: "''"}},
	{tablica: EntityIspravci, trenutak: "vrijeme", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'ispravak ' || velicina || ': ' || replace(vrijednost, '.', ',') || '; ' || razlog", tko: "ispravio"}},
	{tablica: EntityBiljeske, trenutak: "vrijeme", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'bilješka: ' || tekst", tko: "tko"}},
	{tablica: EntityKvaroviUredjaja, trenutak: "od", kraj: "do_", stupci: "created_at updated_at", trag: &trag{
		uvjet: "1", letva: "letva", vrijednost: "'kvar uređaja: ' || razlog", tko: "oznacio"}},

	{tablica: EntityVodocuvarski, slaze: true, trenutak: "datum napisano_at predano_at potvrdeno_at created_at updated_at", trag: &trag{
		uvjet: "1", letva: "''", vrijednost: "'dnevni list' || " + danListaSQL,
		tko: "CASE WHEN EXISTS (SELECT 1 FROM users u WHERE u.id = user_id) THEN user_id ELSE ime END"}},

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
	return strings.Fields(t.trenutak + " " + t.kraj + " " + t.istek + " " + t.stupci)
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

// popravakVremena je oznaka obavljenog popravka očitanja u data_fixups
const popravakVremena = "vremena-izvan-godina"

// ErrNastanakNijePopravljen: u knjizi su ostale verzije računa ili dužnosti s
// nemogućim vremenom nastanka
var ErrNastanakNijePopravljen = errors.New("promjene računa i dužnosti s nemogućim vremenom nisu popravljene")

// PopraviNecitljivaVremena popravi vremena na površini koja se ne daju
// pročitati. Očitanja, kojih je najviše, pregledaju se jednom po bazi, jer
// nova takva vremena knjiga i primjena više ne primaju. Ostale su tablice
// male i pregledaju se pri svakom pokretanju, za slučaj da ih je u
// međuvremenu upisao stariji program. Svaka tablica ide u svojoj transakciji:
// greška u jednoj ne zaustavlja ostale, a popravak se ponovi pri sljedećem
// pokretanju.
//
// Najprije se u knjizi popravi vrijeme nastanka verzija računa i dužnosti
// (ledger.Recorder.PopraviNastanak), jer se iz njih slaže sve ostalo. Kad to
// ne uspije, tablice se ne diraju i vraća se ErrNastanakNijePopravljen:
// obnova iz takve knjige vratila bi ranije stanje računa i dužnosti, pa se s
// pokretanjem ne smije nastaviti.
func PopraviNecitljivaVremena(ctx context.Context, baza *sql.DB, rec *ledger.Recorder) (PopravakVremena, error) {
	var p PopravakVremena
	if err := p.popraviNastanak(ctx, rec); err != nil {
		return p, fmt.Errorf("%w: %w", ErrNastanakNijePopravljen, err)
	}
	ocitanjaGotova, err := popravakObavljen(ctx, baza, popravakVremena)
	if err != nil {
		return p, err
	}
	err = p.popraviTablice(ctx, baza, ocitanjaGotova)
	return p, err
}

// popraviTablice popravi sve tablice površine redom, a očitanja samo dok
// nisu pregledana. Greška u jednoj ne zaustavlja ostale.
func (p *PopravakVremena) popraviTablice(ctx context.Context, baza *sql.DB, ocitanjaGotova bool) error {
	sad := time.Now().UTC()
	var greske []error
	for _, t := range tabliceVremena {
		if ocitanjaGotova && t.tablica == EntityReadings {
			continue
		}
		opis, err := popraviTablicu(ctx, baza, t, sad)
		if err != nil {
			greske = append(greske, fmt.Errorf("vremena u %s: %w", t.tablica, err))
		}
		if opis != "" {
			p.redci = append(p.redci, opis)
		}
	}
	return errors.Join(greske...)
}

// popraviNastanak popravi vrijeme nastanka verzija računa i dužnosti u knjizi
func (p *PopravakVremena) popraviNastanak(ctx context.Context, rec *ledger.Recorder) error {
	n, bezPotpisa, err := rec.PopraviNastanak(ctx, EntitetiPrava()...)
	if n > 0 {
		p.redci = append(p.redci, fmt.Sprintf("vrijeme nastanka verzija računa i dužnosti u knjizi %d", n))
	}
	if len(bezPotpisa) > 0 {
		p.redci = append(p.redci, "bez potpisa autora nakon popravka ostale su verzije "+strings.Join(bezPotpisa, ", "))
	}
	return err
}

// oznaciOcitanja bilježi, u transakciji popravka očitanja, da su pregledana
func oznaciOcitanja(ctx context.Context, tx *sql.Tx, t tablicaVremena, redaka int, sad time.Time) error {
	if t.tablica != EntityReadings {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO data_fixups (name, applied_at, changed) VALUES (?, ?, ?)`, popravakVremena, sad, redaka)
	return err
}

// popraviTablicu popravi redke jedne tablice u jednoj transakciji. Redak
// koji se ni nakon popravka ne da pročitati javlja se kao greška, a popravak
// ostalih ostaje.
func popraviTablicu(ctx context.Context, baza *sql.DB, t tablicaVremena, sad time.Time) (string, error) {
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	redci, err := necitljiviRedci(ctx, tx, t)
	if err != nil {
		return "", err
	}
	zabiljezeni, ostali, err := popraviRedke(ctx, tx, t, redci, sad)
	if err == nil {
		err = oznaciOcitanja(ctx, tx, t, len(redci), sad)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return "", err
	}
	return t.opis(len(redci), zabiljezeni), greskaOstalih(ostali)
}

// opis je opis popravka tablice za dnevnik: broj redaka i oznake
// zabilježenih; za dnevne listove koliko je složeno iznova, a koji su maknuti
func (t tablicaVremena) opis(redaka int, zabiljezeni []string) string {
	if redaka == 0 {
		return ""
	}
	var dijelovi []string
	if t.slaze && redaka > len(zabiljezeni) {
		dijelovi = append(dijelovi, fmt.Sprintf("složeno iznova %d", redaka-len(zabiljezeni)))
	}
	if popis := strings.Join(zabiljezeni, ", "); popis != "" {
		if t.slaze {
			popis = "maknuto " + popis
		}
		dijelovi = append(dijelovi, popis)
	}
	opis := fmt.Sprintf("%s %d", t.tablica, redaka)
	if len(dijelovi) > 0 {
		opis += " (" + strings.Join(dijelovi, "; ") + ")"
	}
	return opis
}

// greskaOstalih javlja redke kojima je vrijeme i nakon popravka nečitljivo
func greskaOstalih(redci []necitljivRedak) error {
	if len(redci) == 0 {
		return nil
	}
	return fmt.Errorf("vrijeme se ni nakon popravka ne da pročitati u %d zapisa, prvi je %s", len(redci), redci[0].id)
}

// popraviRedke popravi redke jedne tablice; vraća oznake zabilježenih i
// redke koji su i dalje nečitljivi
func popraviRedke(ctx context.Context, tx *sql.Tx, t tablicaVremena, redci []necitljivRedak, sad time.Time) (zabiljezeni []string, ostali []necitljivRedak, err error) {
	for _, r := range redci {
		zabiljezen, err := popraviRedak(ctx, tx, t, r, sad)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", r.id, err)
		}
		if zabiljezen {
			zabiljezeni = append(zabiljezeni, r.id)
		}
	}
	if len(redci) > 0 {
		ostali, err = necitljiviRedci(ctx, tx, t)
	}
	return zabiljezeni, ostali, err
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
		return popraviList(ctx, tx, t, r, sad)
	}
	zabiljezen := false
	kako, treba, err := zaObavijest(ctx, tx, t, r)
	if err == nil && treba {
		zabiljezen, err = zabiljezi(ctx, tx, t, r.id, kako, sad)
	}
	if err != nil {
		return false, err
	}
	if _, bezTrenutka := r.ima(t.trenutak); bezTrenutka {
		// oznaka odbačenog očitanja nije jedinstvena, pa ispravan redak ostaje
		_, err = tx.ExecContext(ctx, `DELETE FROM `+t.tablica+` WHERE id = ? AND `+necitljivo(strings.Fields(t.trenutak)), r.id)
		return zabiljezen, err
	}
	return zabiljezen, errors.Join(isprazniKraj(ctx, tx, t, r), istekni(ctx, tx, t, r, sad), zamijeniVremena(ctx, tx, t, r, sad))
}

// zaObavijest javlja treba li redak zabilježiti i nečitljivo vrijeme kako
// piše: račun i dužnost uvijek, zapis o trenutku kad se miče ili ostaje bez
// kraja, i kad će ga obnova vratiti na raniji upis
func zaObavijest(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak) (string, bool, error) {
	if t.trenutak == "" {
		kako, _ := r.ima(t.istek)
		return kako, true, nil
	}
	if kako, los := r.ima(t.trenutak + " " + t.kraj); los {
		return kako, true, nil
	}
	kako, _ := r.ima(t.stupci)
	raniji, err := vracaRaniji(ctx, tx, t.imeEntiteta(), r.id)
	return kako, raniji, err
}

// vracaRaniji: iza zadnje ispravne verzije zapisa u knjizi stoji novija koja
// se ne da pročitati, pa obnova na površinu vraća raniji upis
func vracaRaniji(ctx context.Context, tx *sql.Tx, entitet, id string) (bool, error) {
	ispravna, err := zadnjaIspravnaTx(ctx, tx, entitet, id)
	if err != nil {
		return false, osimNemaVerzije(err)
	}
	var zadnja string
	err = tx.QueryRowContext(ctx, `SELECT MAX(version_id) FROM record_versions WHERE entity = ? AND entity_id = ? AND archived = 0`, entitet, id).Scan(&zadnja)
	return zadnja > ispravna.VersionID, err
}

// osimNemaVerzije je greška čitanja verzije; zapis bez verzije nije greška
func osimNemaVerzije(err error) error {
	if errors.Is(err, ledger.ErrNoVersion) {
		return nil
	}
	return err
}

// isprazniKraj briše nečitljiv kraj zapisa koji ostaje
func isprazniKraj(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak) error {
	if _, los := r.ima(t.kraj); !los {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE `+t.tablica+` SET `+t.kraj+` = NULL WHERE id = ?`, r.id)
	return err
}

// popraviList slaže dnevni list iznova iz povijesti; javlja je li maknut jer
// se nijedna njegova verzija ne da pročitati
func popraviList(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak, sad time.Time) (bool, error) {
	kako, _ := r.ima(t.trenutak)
	_, err := zabiljezi(ctx, tx, t, r.id, kako, sad)
	if err == nil {
		err = primijeniListIzPovijesti(ctx, tx, r.id)
	}
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM popravljena_vremena WHERE tablica = ? AND zapis = ?
		AND EXISTS (SELECT 1 FROM `+t.tablica+` WHERE id = ?)`, t.tablica, r.id, r.id)
	if err != nil {
		return false, err
	}
	slozen, err := res.RowsAffected()
	return slozen == 0, err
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
// čitljiv ili prazan vratio na snagu. Istek je iz oznake zadnje verzije
// (istekPoOznaci), a trenutak popravka samo kad verzije nema; minuta unatrag
// je zato što se usporedba s bazom radi na sekundu.
func istekni(ctx context.Context, tx *sql.Tx, t tablicaVremena, r necitljivRedak, sad time.Time) error {
	if _, los := r.ima(t.istek); !los {
		return nil
	}
	istek, err := istekZaPopravak(ctx, tx, r.id, sad)
	if err != nil {
		return err
	}
	stupci := strings.Fields(t.istek)
	_, err = tx.ExecContext(ctx, `UPDATE `+t.tablica+` SET (`+strings.Join(stupci, ", ")+`) = (`+
		strings.Join(slices.Repeat([]string{"?1"}, len(stupci)), ", ")+`) WHERE id = ?2`, istek, r.id)
	return err
}

// istekZaPopravak je istek za dužnost kojoj se onaj na površini ne da
// pročitati. Kad se ne da pročitati ni onaj u zadnjoj živoj verziji, ostavlja
// trag, da dužnost ostane istekla (uzIstekPopravkom).
func istekZaPopravak(ctx context.Context, tx *sql.Tx, id string, sad time.Time) (time.Time, error) {
	verzije, err := verzijeZapisaTx(ctx, tx, EntityDuties, id)
	if err != nil {
		return sad, err
	}
	for j := len(verzije) - 1; j >= 0; j-- {
		var d models.Duty
		if v := verzije[j]; !v.Archived && json.Unmarshal(v.Payload, &d) == nil {
			if necitljivIstek(d) {
				err = zapamtiIstekPopravkom(ctx, tx, id, v.VersionID)
			}
			return istekPoOznaci(v.VersionID), err
		}
	}
	return sad.Add(-time.Minute), nil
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

// izvorVremena traži zadnju živu verziju zapisa koja ide na površinu; onu
// čiji sadržaj nije zapis preskače i to piše u dnevnik. Bez takve verzije
// vrijeme je iz oznake zadnje verzije, a bez ikakve verzije ili uz oznaku iz
// budućnosti trenutak popravka.
func izvorVremena(ctx context.Context, tx *sql.Tx, t tablicaVremena, id string, sad time.Time) (izvor, error) {
	i := izvor{zamjena: sad}
	verzije, err := verzijeZapisaTx(ctx, tx, t.imeEntiteta(), id)
	if err != nil {
		return i, err
	}
	for j := len(verzije) - 1; j >= 0; j-- {
		if verzije[j].Archived {
			continue
		}
		v, err := sIspravnimVremenima(verzije[j])
		if err == nil {
			err = json.Unmarshal(v.Payload, &i.polja)
		}
		if err == nil {
			i.zamjena = v.CreatedAt
			return i, nil
		}
		log.Printf("popravak vremena: verzija %s (%s) preskočena, sadržaj se ne da pročitati", v.VersionID, v.Entity)
	}
	zamjena, err := vrijemeZadnjeOznake(ctx, tx, t, id, sad)
	return izvor{zamjena: zamjena}, err
}

// vrijemeZadnjeOznake je vrijeme iz oznake zadnje verzije zapisa; sad kad
// verzije nema ili joj oznaka nema vremena koje je prošlo
func vrijemeZadnjeOznake(ctx context.Context, tx *sql.Tx, t tablicaVremena, id string, sad time.Time) (time.Time, error) {
	var oznaka sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT MAX(version_id) FROM record_versions WHERE entity = ? AND entity_id = ?`, t.imeEntiteta(), id).Scan(&oznaka)
	if kad, ima := ledger.VrijemeOznake(oznaka.String); ima && kad.Before(sad) {
		return kad, err
	}
	return sad, err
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
	PopravljenoVrijedi  = "vrijedi"  // račun postoji, dužnost vrijedi, očitanje je vraćeno na raniji upis
	PopravljenoIsteklo  = "isteklo"  // dužnost je istekla i treba novi rok
	PopravljenoCeka     = "ceka"     // dužnost čeka potvrdu promjene prava
	PopravljenoNema     = "nema"     // zapisa više nema
	PopravljenoBezKraja = "bezkraja" // kvar uređaja je i dalje označen, bez kraja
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
	PravaIsta      bool   // račun: prava i lozinka su kao u zadnjoj verziji u knjizi
	Drugdje        bool   // dužnost je istekla samo ovdje, a na drugim računalima može još vrijediti
}

// Racun: popravljen je račun
func (p PopravljenZapis) Racun() bool { return p.Tablica == EntityUsers }

// Duznost: popravljena je dužnost
func (p PopravljenZapis) Duznost() bool { return p.Tablica == EntityDuties }

// List: maknut je dnevni list vodočuvara
func (p PopravljenZapis) List() bool { return p.Tablica == EntityVodocuvarski }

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
				WHEN k.id IS NOT NULL AND k.do_ IS NULL THEN ?
				ELSE ? END
		FROM popravljena_vremena p
		LEFT JOIN users u ON u.id = p.tko
		LEFT JOIN duties d ON p.tablica = ? AND d.id = p.zapis
		LEFT JOIN kvarovi_uredjaja k ON p.tablica = ? AND k.id = p.zapis
		WHERE p.pregledano IS NULL
		ORDER BY p.tablica = ? DESC, p.tablica = ? DESC, p.tablica, p.letva, p.zapis`,
		[]any{PravaCeka, PopravljenoCeka, PopravljenoNema, PopravljenoIsteklo, PopravljenoBezKraja, PopravljenoVrijedi,
			EntityDuties, EntityKvaroviUredjaja, EntityUsers, EntityDuties},
		func(rows *sql.Rows) error {
			var p PopravljenZapis
			err := rows.Scan(&p.Tablica, &p.Zapis, &p.Tko, &p.RacunID, &p.Letva, &p.Vrijednost, &p.Vrijeme, &p.Stanje)
			out = append(out, p)
			return err
		})
	for i := range out {
		if err == nil {
			err = usporediSKnjigom(ctx, baza, &out[i])
		}
	}
	return out, err
}

// usporediSKnjigom dopunjuje zapis s popisa onim što se vidi tek iz knjige
func usporediSKnjigom(ctx context.Context, baza *sql.DB, p *PopravljenZapis) (err error) {
	switch {
	case p.Racun() && p.Stanje == PopravljenoVrijedi:
		p.PravaIsta, err = pravaKaoUKnjizi(ctx, baza, p.Zapis)
	case p.Duznost() && p.Stanje == PopravljenoIsteklo:
		p.Drugdje, err = duznostVrijediDrugdje(ctx, baza, p.Zapis)
	}
	return err
}

// duznostVrijediDrugdje javlja vrijedi li po knjizi i potpisanim odlukama
// dužnost koja je na ovom računalu istekla. Tako je kad je popravku ostao samo
// trag (tragIsteka), a verzije s nečitljivim istekom u knjizi više nema: druga
// računala za njega ne znaju, a ništa ne čeka odluku. Izvan mreže drugih
// računala nema.
func duznostVrijediDrugdje(ctx context.Context, baza *sql.DB, id string) (bool, error) {
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	kljuc, err := kljucMreze(ctx, tx)
	if err != nil || kljuc == nil {
		return false, err
	}
	s, err := stanjeDrugdje(ctx, tx, ogradePrava[EntityDuties], EntityDuties, id)
	d := duznostIzPrava(s.prava)
	if d == nil || !d.IsActive {
		return false, err
	}
	istek := istekZaPovrsinu(models.Duty{}, *d)
	return istek == nil || istek.After(time.Now()), err
}

// pravaKaoUKnjizi javlja jesu li prava i lozinka računa isti kao u njegovoj
// zadnjoj verziji u knjizi; bez verzije se to ne zna
func pravaKaoUKnjizi(ctx context.Context, baza *sql.DB, id string) (bool, error) {
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	v, err := zadnjaIspravnaTx(ctx, tx, EntityUsers, id)
	if err != nil {
		return false, osimNemaVerzije(err)
	}
	uKnjizi, citljivo := pravaVerzijeRacuna(v)
	povrsina, _, err := pravaRacunaSPovrsine(ctx, tx, id)
	return citljivo && povrsina == uKnjizi, err
}

// PotvrdiPopravljenaVremena bilježi da je globalni administrator pregledao
// popis; zapisi ostaju u bazi, ali se više ne prikazuju
func PotvrdiPopravljenaVremena(ctx context.Context, baza *sql.DB) error {
	_, err := baza.ExecContext(ctx, `UPDATE popravljena_vremena SET pregledano = ? WHERE pregledano IS NULL`, time.Now().UTC())
	return err
}
