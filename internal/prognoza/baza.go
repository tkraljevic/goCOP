// Baza prognoza stoji odvojeno od operativne i od arhive.
//
// Prognoza nije zapis nego račun: izgubi li se, ponovno se izračuna iz istih
// ulaza. Zato ne ide kroz knjigu verzija, gdje bi svaki redak stajao kilobajt
// i gdje bi se versionirala povijest nečega što je nema. Ni u arhivu ne ide —
// ondje stoji izmjereno, a razlika između izmjerenog i prognoziranog je upravo
// ono što pogrešnik mjeri.
//
// Ali izdana prognoza jest zapis. Ono što smo rekli u 14 h za sutra u 14 h ne
// može se poslije rekonstruirati ako se model u međuvremenu promijenio — pa se
// pamti svaka, s trenutkom izdavanja.
package prognoza

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	gocopdb "gocop/internal/db"
	"gocop/internal/hydro"
	"gocop/internal/models"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const shema = `
-- Jedan pojas vodnosti jedne letve: što se u njemu očekuje i koliko se na to
-- može osloniti. Pojas postoji jer se ponašanje mijenja s razinom — na Batini
-- → Aljmaš val putuje 4 sata pri maloj vodi i 38 pri velikoj, jer se Kopački
-- rit puni i val uspori. Jedan pomak za sve vode dao bi prognozu koja je pri
-- velikoj vodi — kad je jedino važna — sustavno preuranjena.
--
-- Granice pojasa mjere se u prvom ulazu, onom na glavnom toku, i u njegovoj
-- veličini — koja ne mora biti ista kao ciljeva: Vrbovka se vodi u
-- centimetrima, a pojasi su joj u kubicima Terezina Polja.
CREATE TABLE IF NOT EXISTS pojasi (
	letva      TEXT NOT NULL,          -- ona koja se prognozira
	velicina   TEXT NOT NULL,          -- vodostaj | protok
	pojas_od   REAL NOT NULL,
	pojas_do   REAL NOT NULL,
	odsjecak   REAL NOT NULL,
	r          REAL NOT NULL,          -- koliko veza drži
	rasap      REAL NOT NULL,          -- standardno odstupanje ostatka
	sati       INTEGER NOT NULL,       -- na koliko je sati namješteno
	nepovezan  INTEGER NOT NULL DEFAULT 0, -- u tom pojasu letva ne slijedi ulaz, pa se ne prognozira (Tikveš pri maloj vodi)
	-- Inačica računa: 0 je glavna, 1, 2, … rezerve s drugim ulazima, za
	-- slučaj da glavni ulaz zakaže. Svaka je namještena zasebno.
	inacica    INTEGER NOT NULL DEFAULT 0,
	namjesteno TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (letva, velicina, inacica, pojas_od)
) WITHOUT ROWID;

-- Ulazi jednog pojasa. Letva ih može imati više: Botovo bez Mure drži svega
-- R² 0,24–0,45 po pojasu, a s njom 0,83–0,87. Bez drugog ulaza regresija
-- Murin doprinos pripiše Dravi, pa Donjoj Dubravi ispadne nagib 2,07 — protok
-- koji se na dvadeset kilometara udvostruči.
CREATE TABLE IF NOT EXISTS ulazi (
	letva       TEXT NOT NULL,
	velicina    TEXT NOT NULL,
	pojas_od    REAL NOT NULL,
	redni       INTEGER NOT NULL,      -- 0 je glavni tok; po njemu je pojas
	uzvodna     TEXT NOT NULL,
	uz_velicina TEXT NOT NULL,         -- ne mora biti ista: Letenye daje cm, Botovo m³/s
	pomak_h     INTEGER NOT NULL,
	-- Koliko sati unatrag se ulaz prosječi prije nego uđe u račun. Rijeka
	-- kratke valove guši: dnevni val hidroelektrane nosi na Donjoj Dubravi
	-- 21,6 m³/s promjene po satu, a Belišće se nikad nije pomaknulo više od 9
	-- cm. Bez prozora pomak i množenje val samo prenesu, pa prognoza poskakuje
	-- kako ta letva ne poznaje.
	sirina_h    INTEGER NOT NULL DEFAULT 1,
	nagib       REAL NOT NULL,
	inacica     INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (letva, velicina, inacica, pojas_od, redni)
) WITHOUT ROWID;

-- Koja je inačica računa uzeta za koju letvu pri izdavanju: rezerva ulazi u
-- igru kad glavni ulaz zakaže, a dežurni mora vidjeti da prognoza ne ide
-- uobičajenim putem.
CREATE TABLE IF NOT EXISTS izbor (
	izdano  INTEGER NOT NULL,
	letva   TEXT NOT NULL,
	inacica INTEGER NOT NULL,
	opis    TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (izdano, letva)
) WITHOUT ROWID;

-- Svaka izdana prognoza. Ključ nosi i trenutak izdavanja jer se ista ciljna
-- ura prognozira iznova sa svakim novim satom očitanja — a pogrešnik treba
-- znati što smo mislili kad.
CREATE TABLE IF NOT EXISTS izdane (
	letva      TEXT NOT NULL,
	-- Ista letva stoji u obje veličine: model radi u jednoj, a krivulja daje
	-- drugu. Gornja Drava se računa u protoku jer joj vodostaj kroz desetljeća
	-- mijenja značenje (pomiče se odnos vodostaja i protoka), a dežurni ipak
	-- čita centimetre. Gdje krivulje nema, stoji samo ona u kojoj se računa.
	velicina   TEXT NOT NULL,         -- vodostaj | protok
	izdano     INTEGER NOT NULL,      -- sat kad je prognoza izdana, UTC
	ciljni     INTEGER NOT NULL,      -- sat na koji se odnosi, UTC
	vrijednost REAL NOT NULL,
	-- Granice raspona, a ne jedna simetrična brojka: kroz krivulju se raspon
	-- prenosi rubovima, a krivulja je zakrivljena, pa u drugoj veličini
	-- ispadne nesimetričan. Raspored se pritom ne mijenja — granica od 68 %
	-- ostaje granica od 68 % i nakon rastuće preslike.
	dolje      REAL NOT NULL,
	gore       REAL NOT NULL,
	racunata   INTEGER NOT NULL DEFAULT 0, -- 1 kad je dobivena iz krivulje
	izvan      INTEGER NOT NULL DEFAULT 0, -- 1 kad je krivulja produljena preko ruba
	model      TEXT NOT NULL,
	PRIMARY KEY (letva, velicina, izdano, ciljni)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS izdane_ciljni ON izdane(letva, ciljni);

-- Dnevna prognoza za 1.–6. dan, uz satnu. Stoji zasebno jer se ne odnosi na
-- sat nego na 24 sata koja završavaju u satu ciljni; u istoj tablici sudarala
-- bi se sa satnom na istom ciljnom satu. Dan 0 je izmjereni srednjak zadnjih
-- 24 sata, od kojeg prognoza kreće.
CREATE TABLE IF NOT EXISTS dnevne (
	letva      TEXT NOT NULL,
	izdano     INTEGER NOT NULL,      -- sat izdavanja, UTC
	dan        INTEGER NOT NULL,      -- 0 … 6
	ciljni     INTEGER NOT NULL,      -- sat kojim dan završava, UTC
	vrijednost REAL NOT NULL,         -- cm
	dolje      REAL NOT NULL,
	gore       REAL NOT NULL,
	-- Protok iz krivulje letve, s granicama provučenima kroz nju; NULL gdje
	-- krivulje nema.
	protok       REAL,
	protok_dolje REAL,
	protok_gore  REAL,
	model      TEXT NOT NULL,
	PRIMARY KEY (letva, izdano, dan)
) WITHOUT ROWID;

-- Koliko prognoza promašuje, izmjereno puštanjem unatrag po arhivi. Raspon uz
-- izdanu prognozu dolazi odavde, a ne iz rasapa namještanja: ispravak prema
-- mjerenju u trenutku izdavanja ukloni velik dio te pogreške, pa bi rasap
-- namještanja obećavao lošije nego što doista jest — pokrivenost je bila 100 %
-- ondje gdje bi trebala biti oko 68.
--
-- Uz svaki doseg stoji i promašaj postojanosti, prognoze da se ništa neće
-- promijeniti. Ondje gdje je naš veći, prognozu ne treba izdavati.
CREATE TABLE IF NOT EXISTS promasaji (
	letva       TEXT NOT NULL,
	velicina    TEXT NOT NULL,
	doseg_h     INTEGER NOT NULL,
	pomak       REAL NOT NULL,     -- sustavni, prosječni promašaj
	rasap       REAL NOT NULL,     -- standardno odstupanje promašaja
	postojanost REAL NOT NULL,     -- promašaj prognoze da se ništa ne mijenja
	slucaja     INTEGER NOT NULL,
	mjereno     TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (letva, velicina, doseg_h)
) WITHOUT ROWID;

-- Tuđe prognoze, radi usporedbe. Nikad ne ulaze u naš račun (Odluke (22. 10.
-- 2026.)): prognoza koja se oslanja na tuđu ne može biti provjera tuđoj. Iz
-- njih namjerno računa samo pričuvni izračun u Excelu, za dan kad naša
-- prognoza ne radi (PricuvniUlazi).
CREATE TABLE IF NOT EXISTS tude (
	izvor      TEXT NOT NULL,         -- hydroinfo.hu …
	letva      TEXT NOT NULL,
	izdano     INTEGER NOT NULL,
	ciljni     INTEGER NOT NULL,
	vrijednost REAL NOT NULL,
	raspon     REAL NOT NULL DEFAULT 0,
	PRIMARY KEY (izvor, letva, izdano, ciljni)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS tude_ciljni ON tude(letva, ciljni);
-- Model ispuštanja elektrane (operater): po režimu i dosegu koeficijenti
-- regresije i je li u provjeri pobijedio postojanost.
CREATE TABLE IF NOT EXISTS operateri (
	letva      TEXT PRIMARY KEY,
	ulazi      TEXT NOT NULL,
	prag       REAL NOT NULL,
	namjesteno INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS operater (
	letva    TEXT NOT NULL,
	rezim    INTEGER NOT NULL,
	doseg    INTEGER NOT NULL,
	koef     TEXT NOT NULL,
	koristi  INTEGER NOT NULL,
	mae      REAL,
	mae_post REAL,
	PRIMARY KEY (letva, rezim, doseg)
) WITHOUT ROWID;
-- Zapis o svakom izdanju, za kalibraciju poslije: kad je nastalo, kojim
-- modelom i što je tada bilo u rukama. Isti sat izdaje se i više puta
-- (Generiraj, priprema modela), pa svaka verzija ima svoj redak.
CREATE TABLE IF NOT EXISTS izdanja (
	izdano     INTEGER NOT NULL,          -- sat izdanja, UTC
	verzija    INTEGER NOT NULL,          -- 1, 2, … za isti sat
	nastalo    INTEGER NOT NULL,          -- unix sekunde kad je izračunato
	model      TEXT NOT NULL DEFAULT '',  -- kad su namješteni pojasi lanca
	operateri  TEXT NOT NULL DEFAULT '',  -- kad su namješteni modeli ispuštanja
	tude       TEXT NOT NULL DEFAULT '{}',-- izvor → sat izdanja zadnje tuđe prognoze tada
	izbor      TEXT NOT NULL DEFAULT '{}',-- letva → inačica i opis, kako je izdano
	cvor       TEXT NOT NULL DEFAULT '',  -- čvor koji je izdao
	knjiga     TEXT NOT NULL DEFAULT '',  -- verzija u knjizi kad je izdanje stiglo razmjenom
	upozorenja TEXT NOT NULL DEFAULT '',  -- JSON upozorenja izdavača; '' kad ih izdavač ne bilježi
	PRIMARY KEY (izdano, verzija)
) WITHOUT ROWID;
-- Tjedna priprema lanca (tjedna.go): svaki subotnji pokušaj, ishod, srednji
-- promašaj staroga i novog lanca, letve na kojima je novi lošiji i razlog.
-- Lokalno: ne ide uz izdanje.
CREATE TABLE IF NOT EXISTS tjedna_priprema (
	kad      INTEGER PRIMARY KEY,         -- termin, unix sekunde
	ishod    TEXT NOT NULL,
	razlog   TEXT NOT NULL DEFAULT '',
	prije    REAL NOT NULL DEFAULT 0,
	poslije  REAL NOT NULL DEFAULT 0,
	losije   TEXT NOT NULL DEFAULT '[]',  -- JSON popis letvi
	slabi    INTEGER NOT NULL DEFAULT 0,
	osnovica REAL NOT NULL DEFAULT 0,
	lanac_od INTEGER NOT NULL DEFAULT 0
);
-- Promašaj lanca kad je primijenjen, uz otisak modela: prema njemu se mjeri
-- slabi li lanac. Lokalno.
CREATE TABLE IF NOT EXISTS tjedna_osnovica (
	id       INTEGER PRIMARY KEY CHECK (id = 1),
	otisak   TEXT NOT NULL,
	promasaj REAL NOT NULL
);
-- Kiša po međuslivovima kakvu je dnevni model imao pri izdavanju: dan 0 je
-- 24 sata do sata izdanja, negativni dani pala kiša, pozitivni prognoza.
-- Baza oborina prognozu poslije prepiše analizom, pa bez ovoga nestaje.
CREATE TABLE IF NOT EXISTS kisa_izdanja (
	izdano  INTEGER NOT NULL,
	verzija INTEGER NOT NULL,
	sliv    TEXT NOT NULL,
	dan     INTEGER NOT NULL,
	mm      REAL NOT NULL,
	PRIMARY KEY (izdano, verzija, sliv, dan)
) WITHOUT ROWID;
-- Ranije verzije istog sata izdanja, kad se sat izda iznova.
CREATE TABLE IF NOT EXISTS izdane_ranije (
	letva      TEXT NOT NULL,
	velicina   TEXT NOT NULL,
	izdano     INTEGER NOT NULL,
	verzija    INTEGER NOT NULL,
	ciljni     INTEGER NOT NULL,
	vrijednost REAL NOT NULL,
	dolje      REAL NOT NULL,
	gore       REAL NOT NULL,
	racunata   INTEGER NOT NULL DEFAULT 0,
	izvan      INTEGER NOT NULL DEFAULT 0,
	model      TEXT NOT NULL,
	PRIMARY KEY (letva, velicina, izdano, verzija, ciljni)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS dnevne_ranije (
	letva        TEXT NOT NULL,
	izdano       INTEGER NOT NULL,
	verzija      INTEGER NOT NULL,
	dan          INTEGER NOT NULL,
	ciljni       INTEGER NOT NULL,
	vrijednost   REAL NOT NULL,
	dolje        REAL NOT NULL,
	gore         REAL NOT NULL,
	protok       REAL,
	protok_dolje REAL,
	protok_gore  REAL,
	model        TEXT NOT NULL,
	PRIMARY KEY (letva, izdano, verzija, dan)
) WITHOUT ROWID;
-- Model po letvi, kako ga je stručnjak složio i primijenio (ZapisLetve). Letva
-- bez retka radi kao dosad. Pripremi model ovu tablicu ne dira.
CREATE TABLE IF NOT EXISTS model_letve (
	letva   TEXT PRIMARY KEY,
	proba   TEXT NOT NULL DEFAULT '',  -- otisak definicije i brojeva koje je Probaj mjerio
	sadrzaj TEXT NOT NULL              -- JSON
) WITHOUT ROWID;
-- Primijenjene postavke modela, po ključu (zasad samo „snijeg”, ZapisSnijega).
-- Bez retka vrijede postavke iz programa. Putuje s modelom, kao model_letve.
CREATE TABLE IF NOT EXISTS model_postavke (
	kljuc   TEXT PRIMARY KEY,
	kad     TEXT NOT NULL DEFAULT '',  -- kad je primijenjeno, kako stoji uz promjenu
	sadrzaj TEXT NOT NULL              -- JSON
) WITHOUT ROWID;
-- Dani događaja (dani_dogadaja.go): dani koji pri prorjeđivanju izdanja
-- ostaju sa svim izdanjima. Lokalno; svako računalo ih prepoznaje samo.
CREATE TABLE IF NOT EXISTS dani_dogadaja (
	dan   TEXT NOT NULL,                  -- 2006-01-02, po našem vremenu
	vrsta TEXT NOT NULL,                  -- obrana, akt, prag, prognoza-praga
	izvor TEXT NOT NULL DEFAULT '',       -- dionica, akt ili letva
	PRIMARY KEY (dan, vrsta, izvor)
) WITHOUT ROWID;
-- Dokle je koja vrsta prepoznavanja došla, da se iduće noći ne čita sve
-- iznova (npr. zadnji pregledani sat izdanja).
CREATE TABLE IF NOT EXISTS dani_dogadaja_do (
	vrsta TEXT PRIMARY KEY,
	dokle INTEGER NOT NULL
) WITHOUT ROWID;
-- Nacrt računa letve, dok ga stručnjak slaže (NacrtLetve). Ostaje na ovom
-- računalu: nije među tablicama modela, pa ne putuje i izdanje ga ne čita.
CREATE TABLE IF NOT EXISTS model_nacrt (
	letva   TEXT PRIMARY KEY,
	sadrzaj TEXT NOT NULL              -- JSON
) WITHOUT ROWID;
`

// Otvori otvara bazu prognoza i slaže shemu ako je nema.
func Otvori(put string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", gocopdb.ZaPisanje(put, "_pragma=journal_mode(WAL)"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(shema); err != nil {
		db.Close()
		return nil, fmt.Errorf("shema baze prognoza: %w", err)
	}
	if err := uskladi(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// uskladi dograđuje tablice koje su nastale prije nego što su dobile sve
// stupce. CREATE TABLE IF NOT EXISTS zatečenu tablicu ne dira, pa bi inače
// baza nastala jučer danas pucala na upisu.
func uskladi(db *sql.DB) error {
	// Stupci dodani zapisu o izdanjima: on se ne odbacuje, samo dograđuje.
	for _, stupac := range []string{"cvor", "knjiga", "upozorenja"} {
		ima, err := imaStupac(db, "izdanja", stupac)
		if err != nil {
			return err
		}
		if !ima {
			if _, err := db.Exec(`ALTER TABLE izdanja ADD COLUMN ` + stupac + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("izdanja.%s: %w", stupac, err)
			}
		}
	}
	// Pojasi i ulazi su izračunati podaci: namjesti-prognozu ih izgradi iznova.
	for tablica, stupac := range map[string]string{
		"izdane": "gore", "tude": "vrijednost", "ulazi": "inacica", "dnevne": "protok", "pojasi": "inacica"} {
		ima, err := imaStupac(db, tablica, stupac)
		if err != nil {
			return err
		}
		if ima {
			continue
		}
		// Prognoza je račun, ne zapis: izgubi li se, ponovno se izračuna iz
		// istih ulaza. Zato se stara tablica smije jednostavno odbaciti.
		odbaci := []string{tablica}
		switch tablica {
		case "ulazi":
			odbaci = append(odbaci, "pojasi") // idu zajedno; bez ulaza pojas ništa ne znači
		case "pojasi":
			odbaci = append(odbaci, "ulazi")
		}
		for _, x := range odbaci {
			if _, err := db.Exec(`DROP TABLE IF EXISTS ` + x); err != nil {
				return fmt.Errorf("uklanjanje stare tablice %s: %w", x, err)
			}
		}
		if _, err := db.Exec(shema); err != nil {
			return fmt.Errorf("ponovna gradnja %s: %w", tablica, err)
		}
	}
	return uvediNeuredne(db)
}

func imaStupac(db *sql.DB, tablica, stupac string) (bool, error) {
	r, err := db.Query(`SELECT name FROM pragma_table_info(?)`, tablica)
	if err != nil {
		return false, err
	}
	defer r.Close()
	for r.Next() {
		var ime string
		if err := r.Scan(&ime); err != nil {
			return false, err
		}
		if ime == stupac {
			return true, nil
		}
	}
	return false, r.Err()
}

// Ulaz je jedna uzvodna letva koja ulazi u račun, s vlastitim kašnjenjem.
type Ulaz struct {
	Letva    string
	Velicina string
	PomakH   int
	Sirina   int // koliko sati unatrag se prosječi; 1 je bez glačanja
	Nagib    float64
}

// Pojas je namješten račun za jednu letvu u jednom pojasu vodnosti.
type Pojas struct {
	Letva    string
	Velicina string
	Od, Do   float64
	Ulazi    []Ulaz
	Odsjecak float64
	R, Rasap float64
	Sati     int
	// Nepovezan kaže da u tom pojasu letva ne slijedi glavni ulaz, pa se
	// prognoza ne izdaje: Tikveš u Kopačkom ritu živi svoj život dok uspor
	// Dunava ne uđe u rit. Namještanje ga označi po slaganju (r).
	Nepovezan bool
	// Inacica je 0 za glavni račun, a 1, 2, … za rezerve s drugim ulazima.
	Inacica int
}

// Izbor je koja je inačica računa uzeta za letvu pri izdavanju.
type Izbor struct {
	Inacica int
	Opis    string // npr. „rezerva: bezdan + belisce umjesto batina + belisce”
}

// Vrijedi javlja pripada li vrijednost glavnog ulaza ovom pojasu. Vrijednost
// se mjeri u veličini glavnog ulaza, ne cilja.
func (p Pojas) Vrijedi(vrijednost float64) bool {
	return vrijednost >= p.Od && vrijednost <= p.Do
}

// Racunaj zbraja doprinose ulaza. Vrijednosti idu redom kojim stoje Ulazi,
// svaka već očitana u svojem satu.
func (p Pojas) Racunaj(vrijednosti []float64) (float64, error) {
	if len(vrijednosti) != len(p.Ulazi) {
		return 0, fmt.Errorf("%s: %d vrijednosti za %d ulaza", p.Letva, len(vrijednosti), len(p.Ulazi))
	}
	v := p.Odsjecak
	for i, u := range p.Ulazi {
		v += u.Nagib * vrijednosti[i]
	}
	return v, nil
}

// Spremi zapisuje namještene pojase, zamjenjujući zatečene za iste letve.
func Spremi(db *sql.DB, pojasi []Pojas, kad string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Zatečeno stanje odlazi u cijelosti, jer pojasi su jedna cjelina: ono
	// što u novom namještanju nema svoj račun nema ga ni u bazi.
	//
	// Brisalo se najprije po letvi i veličini zajedno, pa su Aljmašu, Dalju i
	// Vukovaru pri prelasku s protoka na vodostaj ostali visjeti protočni
	// pojasi. Brisanje po letvi to je riješilo, ali ne i teži slučaj: izbaci
	// li se karika iz lanca, njezini pojasi ostaju jer ih novi skup više ne
	// spominje. Tako je Vidovićev Mlin nakon probe s Plitvicom ostao u bazi s
	// Krkancem kao vrhom lanca, a Krkanec očitanja nije imao — i cijela
	// prognoza je pala na "nijedna ulazna letva nema svježa očitanja".
	for _, t := range []string{"pojasi", "ulazi"} {
		if _, err := tx.Exec(`DELETE FROM ` + t); err != nil {
			return fmt.Errorf("čišćenje %s: %w", t, err)
		}
	}
	for _, p := range pojasi {
		if _, err := tx.Exec(`INSERT INTO pojasi
			(letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, nepovezan, inacica, namjesteno)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			p.Letva, p.Velicina, p.Od, p.Do, p.Odsjecak, p.R, p.Rasap, p.Sati, p.Nepovezan, p.Inacica, kad); err != nil {
			return fmt.Errorf("pojas %s %.0f: %w", p.Letva, p.Od, err)
		}
		for i, u := range p.Ulazi {
			if _, err := tx.Exec(`INSERT INTO ulazi
				(letva, velicina, pojas_od, redni, uzvodna, uz_velicina, pomak_h, sirina_h, nagib, inacica)
				VALUES (?,?,?,?,?,?,?,?,?,?)`,
				p.Letva, p.Velicina, p.Od, i, u.Letva, u.Velicina, u.PomakH, u.Sirina, u.Nagib, p.Inacica); err != nil {
				return fmt.Errorf("ulaz %s ← %s: %w", p.Letva, u.Letva, err)
			}
		}
	}
	return tx.Commit()
}

// ZaLetvu čita namještene pojase glavnog računa jedne letve, po granicama.
func ZaLetvu(db Citac, letva string) ([]Pojas, error) { return inacicaLetve(db, letva, 0) }

// Citac je baza ili transakcija iz koje se samo čita. Paket za analizu tako
// čita model iz iste snimke baze kao izdanja.
type Citac interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// InaciceLetve čita sve inačice računa jedne letve: na indeksu 0 glavna, dalje
// rezerve redom. Letva bez računa vraća prazno.
func InaciceLetve(db Citac, letva string) ([][]Pojas, error) {
	r, err := db.Query(`SELECT DISTINCT inacica FROM pojasi WHERE letva = ? ORDER BY inacica`, letva)
	if err != nil {
		return nil, err
	}
	var redni []int
	for r.Next() {
		var i int
		if err := r.Scan(&i); err != nil {
			r.Close()
			return nil, err
		}
		redni = append(redni, i)
	}
	r.Close()
	if err := r.Err(); err != nil {
		return nil, err
	}
	var out [][]Pojas
	for _, i := range redni {
		ps, err := inacicaLetve(db, letva, i)
		if err != nil {
			return nil, err
		}
		if len(ps) > 0 {
			out = append(out, ps)
		}
	}
	return out, nil
}

// SveInacice čita inačice računa glavnog lanca. Odvojeni računi stoje u istim
// tablicama, a ovdje ih nema: ono što izdanje odavde pročita smije mu odrediti
// sat, a odvojena letva ne smije.
func SveInacice(db Citac) (map[string][][]Pojas, error) {
	out, err := sveNamjesteno(db)
	if err != nil {
		return nil, err
	}
	for _, r := range OdvojeniRacuni {
		delete(out, r.Letva)
	}
	return out, nil
}

// sveNamjesteno čita inačice svih namještenih računa, i odvojenih. Treba ga
// provjera unatrag, koja promašaje mjeri i za odvojene letve.
func sveNamjesteno(db Citac) (map[string][][]Pojas, error) {
	glavne, err := SviPojasi(db)
	if err != nil {
		return nil, err
	}
	out := make(map[string][][]Pojas, len(glavne))
	for l := range glavne {
		in, err := InaciceLetve(db, l)
		if err != nil {
			return nil, err
		}
		out[l] = in
	}
	return out, nil
}

func inacicaLetve(db Citac, letva string, inacica int) ([]Pojas, error) {
	r, err := db.Query(`SELECT letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, nepovezan, inacica
		FROM pojasi WHERE letva = ? AND inacica = ? ORDER BY pojas_od`, letva, inacica)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []Pojas
	for r.Next() {
		var p Pojas
		if err := r.Scan(&p.Letva, &p.Velicina, &p.Od, &p.Do,
			&p.Odsjecak, &p.R, &p.Rasap, &p.Sati, &p.Nepovezan, &p.Inacica); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		u, err := ulaziPojasa(db, out[i])
		if err != nil {
			return nil, err
		}
		out[i].Ulazi = u
	}
	return out, nil
}

func ulaziPojasa(db Citac, p Pojas) ([]Ulaz, error) {
	r, err := db.Query(`SELECT uzvodna, uz_velicina, pomak_h, sirina_h, nagib FROM ulazi
		WHERE letva = ? AND velicina = ? AND inacica = ? AND pojas_od = ? ORDER BY redni`,
		p.Letva, p.Velicina, p.Inacica, p.Od)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []Ulaz
	for r.Next() {
		var u Ulaz
		if err := r.Scan(&u.Letva, &u.Velicina, &u.PomakH, &u.Sirina, &u.Nagib); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, r.Err()
}

// SpremiIzbor zapisuje koja je inačica uzeta za koju letvu u izdanju; glavna
// (0) se ne zapisuje, jer je ona pravilo.
func SpremiIzbor(db *sql.DB, izdano int64, izbor map[string]Izbor) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for letva, i := range izbor {
		if i.Inacica == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO izbor (izdano, letva, inacica, opis) VALUES (?,?,?,?)`,
			izdano, letva, i.Inacica, i.Opis); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// IzborIzdanja čita rezerve uzete u zadanom izdanju, po letvi.
func IzborIzdanja(db *sql.DB, izdano int64) (map[string]Izbor, error) {
	r, err := db.Query(`SELECT letva, inacica, opis FROM izbor WHERE izdano = ?`, izdano)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string]Izbor{}
	for r.Next() {
		var l string
		var i Izbor
		if err := r.Scan(&l, &i.Inacica, &i.Opis); err != nil {
			return nil, err
		}
		out[l] = i
	}
	return out, r.Err()
}

// SpremiIzdane zapisuje izdane prognoze. Ista ciljna ura prognozira se iznova
// sa svakim novim satom očitanja, pa se zapisi ne gaze: ključ nosi i trenutak
// izdavanja, a pogrešnik poslije uspoređuje što smo mislili kad.
func SpremiIzdane(db *sql.DB, izdane []Izdana) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, i := range izdane {
		if _, err := tx.Exec(`INSERT INTO izdane
			(letva, velicina, izdano, ciljni, vrijednost, dolje, gore, racunata, izvan, model)
			VALUES (?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(letva, velicina, izdano, ciljni) DO UPDATE SET
				vrijednost=excluded.vrijednost, dolje=excluded.dolje, gore=excluded.gore,
				racunata=excluded.racunata, izvan=excluded.izvan, model=excluded.model`,
			i.Letva, i.Velicina, i.Izdano, i.Ciljni, i.Vrijednost, i.Dolje, i.Gore,
			i.Racunata, i.Izvan, i.Model); err != nil {
			return fmt.Errorf("izdana %s za %d: %w", i.Letva, i.Ciljni, err)
		}
	}
	return tx.Commit()
}

// ObrisiIzdanje skida s površine sve što je za taj sat izdavanja zapisano
// (satno, dnevno i izbor), da ponovno izdavanje ne ostavi za sobom letve koje
// se više ne računaju — nakon namještanja lanca letva može ostati bez
// prognoze. Satne i dnevne vrijednosti prije toga sele u izdane_ranije i
// dnevne_ranije pod verzijom koju su imale, pa se za kalibraciju zna i što je
// bilo izdano prije ponovnog računa.
func ObrisiIzdanje(db *sql.DB, izdano int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Izdanje nastalo prije zapisa o izdanjima nema svoj redak; dobiva
	// verziju 0, da se ne pobrka s prvom zapisanom.
	var verzija int
	if err := tx.QueryRow(`SELECT coalesce(max(verzija), 0) FROM izdanja WHERE izdano = ?`, izdano).Scan(&verzija); err != nil {
		return err
	}
	// izdane se traže kroz ključ (uSatuIzdanja): goli uvjet po satu izdanja
	// prolazi cijelu tablicu, a brisanje tako traje i desetak sekundi
	for _, q := range []string{
		LetveIVelicine + `
		INSERT OR REPLACE INTO izdane_ranije (letva, velicina, izdano, verzija, ciljni, vrijednost, dolje, gore, racunata, izvan, model)
			SELECT letva, velicina, izdano, ?, ciljni, vrijednost, dolje, gore, racunata, izvan, model FROM izdane WHERE ` + uSatuIzdanja,
		`INSERT OR REPLACE INTO dnevne_ranije (letva, izdano, verzija, dan, ciljni, vrijednost, dolje, gore, protok, protok_dolje, protok_gore, model)
			SELECT letva, izdano, ?, dan, ciljni, vrijednost, dolje, gore, protok, protok_dolje, protok_gore, model FROM dnevne WHERE izdano = ?`,
	} {
		if _, err := tx.Exec(q, verzija, izdano); err != nil {
			return err
		}
	}
	for _, q := range []string{LetveIVelicine + ` DELETE FROM izdane WHERE ` + uSatuIzdanja,
		`DELETE FROM dnevne WHERE izdano = ?`, `DELETE FROM izbor WHERE izdano = ?`} {
		if _, err := tx.Exec(q, izdano); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ZapisIzdanja je ono što se uz izdanje pamti za kalibraciju.
type ZapisIzdanja struct {
	Izdano  int64
	Verzija int
	Nastalo time.Time
	Model   string               // kad su namješteni pojasi lanca
	Operat  string               // kad su namješteni modeli ispuštanja elektrana
	Tude    map[string]int64     // izvor → sat izdanja zadnje tuđe prognoze u rukama
	Izbor   map[string]Izbor     // letva → inačica, kako je izdano
	Kisa    map[string]DnevniNiz // sliv → dan → mm, kako ju je imao dnevni model
	Cvor    string               // čvor koji je izdao
	Knjiga  string               // verzija u knjizi, kad je izdanje stiglo razmjenom
	// Upozorenja su što izdavaču pri izdavanju nije radilo. Putuju s
	// izdanjem, pa ih svaki čvor pokazuje kakva su bila; nil je izdavač
	// koji ih ne bilježi (0.0.34), prazan popis izdanje bez upozorenja.
	Upozorenja []Upozorenje
}

// SpremiZapisIzdanja upisuje novu verziju zapisa za sat izdanja: verzija je
// za jedan veća od zadnje zapisane. Model, operateri i tuđe prognoze čitaju
// se iz iste baze u trenutku upisa, dakle onakvi kakvi su upravo korišteni.
func SpremiZapisIzdanja(db *sql.DB, z ZapisIzdanja) (int, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT coalesce(max(verzija), 0) + 1 FROM izdanja WHERE izdano = ?`, z.Izdano).Scan(&z.Verzija); err != nil {
		return 0, err
	}
	if z.Knjiga == "" {
		// izdanje primljeno razmjenom nosi model izdavača
		var model, operat sql.NullString
		_ = tx.QueryRow(`SELECT max(namjesteno) FROM pojasi`).Scan(&model)
		_ = tx.QueryRow(`SELECT max(namjesteno) FROM operateri`).Scan(&operat)
		z.Model, z.Operat = model.String, operat.String
	}
	if z.Tude == nil {
		var err error
		z.Tude, err = zadnjeTudeDo(tx, z.Izdano)
		if err != nil {
			return 0, err
		}
	}
	if z.Izbor == nil {
		z.Izbor = map[string]Izbor{}
	}
	tude, err := json.Marshal(z.Tude)
	izbor, errIzbora := json.Marshal(z.Izbor)
	if err := errors.Join(err, errIzbora); err != nil {
		return 0, err
	}
	if z.Nastalo.IsZero() {
		z.Nastalo = time.Now()
	}
	if _, err := tx.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo, model, operateri, tude, izbor, cvor, knjiga, upozorenja) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		z.Izdano, z.Verzija, z.Nastalo.Unix(), z.Model, z.Operat, string(tude), string(izbor), z.Cvor, z.Knjiga, zapisUpozorenja(z.Upozorenja)); err != nil {
		return 0, err
	}
	for sliv, dani := range z.Kisa {
		for dan, mm := range dani {
			if _, err := tx.Exec(`INSERT INTO kisa_izdanja (izdano, verzija, sliv, dan, mm) VALUES (?,?,?,?,?)`,
				z.Izdano, z.Verzija, sliv, dan, mm); err != nil {
				return 0, err
			}
		}
	}
	return z.Verzija, tx.Commit()
}

// zadnjeTudeDo čita zadnje izdanje svakog tuđeg izvora do zadanog sata.
func zadnjeTudeDo(tx *sql.Tx, izdano int64) (map[string]int64, error) {
	out := map[string]int64{}
	rows, err := tx.Query(`SELECT izvor, max(izdano) FROM tude WHERE izdano <= ? GROUP BY izvor`, izdano)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var izvor string
		var sat int64
		if err := rows.Scan(&izvor, &sat); err != nil {
			return nil, err
		}
		out[izvor] = sat
	}
	return out, rows.Err()
}

// zapisUpozorenja je stupac upozorenja: prazan za izdavača koji ih ne
// bilježi (nil), inače JSON, pa i prazan popis („[]”), da se „provjereno,
// ništa” razlikuje od „nije bilježeno”.
func zapisUpozorenja(u []Upozorenje) string {
	if u == nil {
		return ""
	}
	b, _ := json.Marshal(u)
	return string(b)
}

// UpozorenjaIzdanja čita upozorenja zadnje verzije sata izdanja. zapisano je
// false kad izdanja nema ili ga je izdao čvor koji upozorenja ne bilježi.
func UpozorenjaIzdanja(db *sql.DB, izdano int64) (u []Upozorenje, zapisano bool, err error) {
	var s string
	err = db.QueryRow(`SELECT upozorenja FROM izdanja WHERE izdano = ? ORDER BY verzija DESC LIMIT 1`, izdano).Scan(&s)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	case s == "":
		return nil, false, nil
	}
	if err := json.Unmarshal([]byte(s), &u); err != nil {
		return nil, false, fmt.Errorf("upozorenja izdanja %d: %w", izdano, err)
	}
	return u, true, nil
}

// SpremiDnevne zapisuje dnevnu prognozu.
func SpremiDnevne(db *sql.DB, dnevne []DnevnaIzdana) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range dnevne {
		var q, qd, qg any
		if d.ImaQ {
			q, qd, qg = d.Q, d.QDolje, d.QGore
		}
		if _, err := tx.Exec(`INSERT INTO dnevne
			(letva, izdano, dan, ciljni, vrijednost, dolje, gore, protok, protok_dolje, protok_gore, model)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(letva, izdano, dan) DO UPDATE SET ciljni=excluded.ciljni,
				vrijednost=excluded.vrijednost, dolje=excluded.dolje, gore=excluded.gore,
				protok=excluded.protok, protok_dolje=excluded.protok_dolje,
				protok_gore=excluded.protok_gore, model=excluded.model`,
			d.Letva, d.Izdano, d.Dan, d.Ciljni, d.Vrijednost, d.Dolje, d.Gore, q, qd, qg, d.Model); err != nil {
			return fmt.Errorf("dnevna %s, %d. dan: %w", d.Letva, d.Dan, err)
		}
	}
	return tx.Commit()
}

// ZadnjeDnevno čita najnovije dnevno izdanje, složeno po letvi i danu.
func ZadnjeDnevno(db *sql.DB) (int64, map[string][]DnevnaIzdana, error) {
	var izdano sql.NullInt64
	if err := db.QueryRow(`SELECT max(izdano) FROM dnevne`).Scan(&izdano); err != nil || !izdano.Valid {
		return 0, nil, err
	}
	out, err := DnevneIzdanja(db, izdano.Int64)
	if err != nil {
		return 0, nil, err
	}
	return izdano.Int64, out, nil
}

// DnevneIzdanja čita dnevnu prognozu zadanog sata izdanja, složenu po letvi
// i danu. Izdanje u kojem dnevni model nije računao nema je, i tada se ne
// uzima starija: njezini dani stajali bi uz satnu prognozu novijeg izdanja
// kao da su iz istog, a upozorenje izdanja kaže da dnevne nema.
func DnevneIzdanja(db *sql.DB, izdano int64) (map[string][]DnevnaIzdana, error) {
	r, err := db.Query(`SELECT letva, izdano, dan, ciljni, vrijednost, dolje, gore,
		protok, protok_dolje, protok_gore, model
		FROM dnevne WHERE izdano = ? ORDER BY letva, dan`, izdano)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string][]DnevnaIzdana{}
	for r.Next() {
		var d DnevnaIzdana
		var q, qd, qg sql.NullFloat64
		if err := r.Scan(&d.Letva, &d.Izdano, &d.Dan, &d.Ciljni, &d.Vrijednost,
			&d.Dolje, &d.Gore, &q, &qd, &qg, &d.Model); err != nil {
			return nil, err
		}
		if q.Valid {
			d.Q, d.QDolje, d.QGore, d.ImaQ = q.Float64, qd.Float64, qg.Float64, true
		}
		out[d.Letva] = append(out[d.Letva], d)
	}
	return out, r.Err()
}

// PolazistaIzdanja vraća vodostaj svake letve u satu izdanja, točku iz koje
// kreće satna prognoza. Letve kojima se vodostaj ne računa nema.
//
// Ključ tablice izdane počinje letvom, pa upit samo po satu izdanja prolazi
// cijelu tablicu (milijuni redaka, sekunde na svakoj Naslovnoj). Zato se
// letve preskaču kroz ključ (LetveIVelicine), a za svaku se polazište čita
// izravno po ključu.
func PolazistaIzdanja(db *sql.DB, izdano int64) (map[string]float64, error) {
	r, err := db.Query(LetveIVelicine+`
		SELECT i.letva, i.vrijednost FROM velicine v JOIN izdane i
			ON i.letva = v.letva AND i.velicina = v.velicina AND i.izdano = ? AND i.ciljni = ?
		WHERE v.velicina = 'vodostaj'`, izdano, izdano)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string]float64{}
	for r.Next() {
		var letva string
		var v float64
		if err := r.Scan(&letva, &v); err != nil {
			return nil, err
		}
		out[letva] = v
	}
	return out, r.Err()
}

// bezStranihZnakova svodi mađarska i srpska slova na osnovna, da šifra strane
// postaje bude čitljiva: „Gönyű” → „Gonyu”, „Bačka Palanka” → „Backa Palanka”.
var straniZnakovi = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ő", "o", "ú", "u", "ü", "u", "ű", "u",
	"Á", "A", "É", "E", "Í", "I", "Ó", "O", "Ö", "O", "Ő", "O", "Ú", "U", "Ü", "U", "Ű", "U",
	"č", "c", "ć", "c", "š", "s", "ž", "z", "đ", "dj", "Č", "C", "Ć", "C", "Š", "S", "Ž", "Z", "Đ", "Dj")

func bezStranihZnakova(s string) string { return straniZnakovi.Replace(s) }

// SpremiTude zapisuje tuđu prognozu za sve postaje iz njihove tablice: naše
// letve pod našom šifrom, ostale kao „strana-naziv”. Svako njihovo izdanje
// ostaje zapisano uz naša, za usporedbu i kalibraciju. Isto izdanje dolazi sa
// svakim satom dok ne izađe novo, pa se ponovljeni zapis preskače; kad se
// novo čitanje istog izdanja razlikuje (služba ga je ispravila, ili ga je
// starija inačica čitala krivo), ono zamijeni što je za tu postaju bilo
// zapisano. Unutar jednog izdanja postaje sati moraju ići naprijed: dva
// dana s istim satom ne bi se razlikovala, pa se takva postaja preskače, a
// ostale se zapišu uz grešku *PreskocenePostaje. Vraća koliko je novih ili
// promijenjenih vrijednosti.
func SpremiTude(db *sql.DB, izvor string, letve []Letva, sifra func(string) string) (int, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	novih := 0
	var preskoceno []error
	for _, l := range letve {
		if l.Izdano.IsZero() {
			continue
		}
		// Postaja koje nemamo u registru pamti se pod svojim nazivom, s
		// oznakom „strana-”: i ona je dio njihove prognoze, a jednog dana
		// može postati naša letva ili ulaz lanca.
		kod := sifra(l.Naziv)
		if kod == "" {
			if slug := hydro.Slug(bezStranihZnakova(l.Naziv)); slug != "" {
				kod = "strana-" + slug
			}
		}
		if kod == "" {
			continue
		}
		izdano := l.Izdano.UTC().Unix() / 3600
		dani := daniSJutrom(l)
		if err := satiNaprijed(dani); err != nil {
			preskoceno = append(preskoceno, fmt.Errorf("%s %s: %w", izvor, kod, err))
			continue
		}
		n, err := zapisiIzdanjePostaje(tx, izvor, kod, izdano, dani)
		if err != nil {
			return 0, fmt.Errorf("%s %s: %w", izvor, kod, err)
		}
		novih += n
	}
	return novih, cmp.Or(tx.Commit(), preskocene(preskoceno))
}

// PreskocenePostaje su postaje tuđe prognoze koje SpremiTude nije zapisao,
// a ostale jest.
type PreskocenePostaje struct{ Greske []error }

func (e *PreskocenePostaje) Error() string { return errors.Join(e.Greske...).Error() }

// preskocene je greška preskočenih postaja; nil kad ih nema.
func preskocene(g []error) error {
	if len(g) == 0 {
		return nil
	}
	return &PreskocenePostaje{Greske: g}
}

// zapisiIzdanjePostaje zapiše dane jednog izdanja postaje tako da ono što
// je za to izdanje zapisano bude isto kao novo čitanje: sati kojih u njemu
// nema brišu se, a promijenjene vrijednosti se ispravljaju. Postaja bez
// dana ne dira ništa. Vraća koliko je vrijednosti novo ili promijenjeno.
func zapisiIzdanjePostaje(tx *sql.Tx, izvor, kod string, izdano int64, dani []Dan) (int, error) {
	if len(dani) == 0 {
		return 0, nil
	}
	sati := make([]any, 0, len(dani)+3)
	sati = append(sati, izvor, kod, izdano)
	for _, d := range dani {
		sati = append(sati, d.Kad.UTC().Unix()/3600)
	}
	if _, err := tx.Exec(`DELETE FROM tude WHERE izvor = ? AND letva = ? AND izdano = ? AND ciljni NOT IN (?`+
		strings.Repeat(",?", len(dani)-1)+`)`, sati...); err != nil {
		return 0, err
	}
	novih := 0
	for _, d := range dani {
		r, err := tx.Exec(`INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?,?,?,?,?,?)
			ON CONFLICT (izvor, letva, izdano, ciljni) DO UPDATE SET vrijednost = excluded.vrijednost, raspon = excluded.raspon
			WHERE vrijednost != excluded.vrijednost OR raspon != excluded.raspon`,
			izvor, kod, izdano, d.Kad.UTC().Unix()/3600, d.Cm, d.PlusMin)
		if err != nil {
			return 0, err
		}
		n, _ := r.RowsAffected() // SQLite ga uvijek zna
		novih += int(n)
	}
	return novih, nil
}

// daniSJutrom su dani tuđe prognoze letve s jutarnjim mjerenjem iz njihove
// tablice ispred: ono stoji uz prognozu kao sidro. Ciljni sat mu je 07 h
// dana izdanja, dakle prije izdanja, pa se po tome i razlikuje od prognoze.
// Hod tuđe prognoze od sata izdanja računa se od njega.
func daniSJutrom(l Letva) []Dan {
	if !l.ImaDanas {
		return l.Dani
	}
	lok := l.Izdano.In(models.Zagreb)
	jutro := time.Date(lok.Year(), lok.Month(), lok.Day(), 7, 0, 0, 0, models.Zagreb)
	return append([]Dan{{Kad: jutro, Cm: l.Danas}}, l.Dani...)
}

// satiNaprijed javi kad sat jednog izdanja ne ide naprijed: dva dana s
// istim satom ne bi se razlikovala, pa se ne zna kojem pripada vrijednost.
func satiNaprijed(dani []Dan) error {
	for i := 1; i < len(dani); i++ {
		if !dani[i].Kad.After(dani[i-1].Kad) {
			return fmt.Errorf("sat %s dolazi iza %s, pa se ne zna kojem pripada vrijednost; ta postaja nije zapisana",
				dani[i].Kad.In(models.Zagreb).Format("2. 1. u 15 h"), dani[i-1].Kad.In(models.Zagreb).Format("2. 1. u 15 h"))
		}
	}
	return nil
}

// TudaPrognoza vraća najnoviju tuđu prognozu letve izdanu u zadanom
// razdoblju, satno pravocrtno između njezinih točaka; ok je netočno kad je
// nema.
func TudaPrognoza(db *sql.DB, izvor, letva string, od, do int64) (Niz, bool, error) {
	var izdano sql.NullInt64
	if err := db.QueryRow(`SELECT max(izdano) FROM tude WHERE izvor = ? AND letva = ?
		AND izdano BETWEEN ? AND ?`, izvor, letva, od, do).Scan(&izdano); err != nil || !izdano.Valid {
		return Niz{}, false, err
	}
	r, err := db.Query(`SELECT ciljni, vrijednost FROM tude WHERE izvor = ? AND letva = ? AND izdano = ?`,
		izvor, letva, izdano.Int64)
	if err != nil {
		return Niz{}, false, err
	}
	defer r.Close()
	tocke := map[int64]float64{}
	for r.Next() {
		var t int64
		var v float64
		if err := r.Scan(&t, &v); err != nil {
			return Niz{}, false, err
		}
		tocke[t] = v
	}
	if len(tocke) < 2 {
		return Niz{}, false, r.Err()
	}
	return NizIzTocaka(tocke), true, r.Err()
}

// NizIzTocaka slaže satni niz iz rijetkih točaka, pravocrtno između njih.
func NizIzTocaka(tocke map[int64]float64) Niz {
	sati := make([]int64, 0, len(tocke))
	for t := range tocke {
		sati = append(sati, t)
	}
	sort.Slice(sati, func(i, j int) bool { return sati[i] < sati[j] })
	v := map[int64]float64{}
	for i := 0; i+1 < len(sati); i++ {
		a, b := sati[i], sati[i+1]
		for t := a; t <= b; t++ {
			v[t] = tocke[a] + (tocke[b]-tocke[a])*float64(t-a)/float64(b-a)
		}
	}
	if len(sati) == 1 {
		v[sati[0]] = tocke[sati[0]]
	}
	return NoviNiz(v)
}

// SviPojasi čita namještene pojase svih letvi, složene po letvi.
func SviPojasi(db Citac) (map[string][]Pojas, error) {
	r, err := db.Query(`SELECT DISTINCT letva FROM pojasi`)
	if err != nil {
		return nil, err
	}
	var imena []string
	for r.Next() {
		var l string
		if err := r.Scan(&l); err != nil {
			r.Close()
			return nil, err
		}
		imena = append(imena, l)
	}
	r.Close()
	if err := r.Err(); err != nil {
		return nil, err
	}
	out := make(map[string][]Pojas, len(imena))
	for _, l := range imena {
		p, err := ZaLetvu(db, l)
		if err != nil {
			return nil, err
		}
		out[l] = p
	}
	return out, nil
}

// ZadnjeIzdanje vraća sat najnovijeg izdanja.
func ZadnjeIzdanje(db *sql.DB) (int64, bool, error) {
	var sat sql.NullInt64
	if err := db.QueryRow(zadnjeIzdanjeSQL).Scan(&sat); err != nil {
		return 0, false, err
	}
	return sat.Int64, sat.Valid, nil
}

// zadnjeIzdanjeSQL je najkasniji sat izdanja u tablici izdane. Goli
// max(izdano) prolazi cijelu tablicu (milijuni redaka, pola sekunde, a traži
// ga gotovo svaka stranica s prognozom), pa se sat čita kroz ključ.
var zadnjeIzdanjeSQL = satKrozKljuc("max", "")

// satKrozKljuc je upit za najveći ili najmanji sat izdanja (agregat max ili
// min) uz dodatni uvjet na izdano, npr. " AND izdano <= ?". Ključ tablice
// izdane počinje letvom i veličinom, pa se za svaki par (LetveIVelicine)
// sat čita izravno iz ključa, a od tih se uzme najveći ili najmanji.
func satKrozKljuc(agregat, uvjet string) string {
	return LetveIVelicine + `
	SELECT ` + agregat + `((SELECT ` + agregat + `(izdano) FROM izdane
		WHERE letva = velicine.letva AND velicina = velicine.velicina` + uvjet + `))
	FROM velicine WHERE velicina IS NOT NULL`
}

// Izdanje čita sve prognoze jednog izdanja, složene po letvi i poredane po
// ciljnom satu.
//
// Ključ tablice izdane je (letva, velicina, izdano, ciljni), pa upit samo po
// satu izdanja prolazi cijelu tablicu (milijuni redaka, pola sekunde na
// svakoj stranici s prognozom). Zato se letve i veličine preskaču kroz ključ
// (LetveIVelicine), a izdanje svakog para čita se izravno po ključu.
func Izdanje(db *sql.DB, izdano int64) (map[string][]Izdana, error) {
	r, err := db.Query(LetveIVelicine+`
		SELECT i.letva, i.velicina, i.izdano, i.ciljni, i.vrijednost, i.dolje, i.gore, i.racunata, i.izvan, i.model
		FROM velicine v JOIN izdane i ON i.letva = v.letva AND i.velicina = v.velicina AND i.izdano = ?
		WHERE v.velicina IS NOT NULL
		ORDER BY i.letva, i.velicina, i.ciljni`, izdano)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string][]Izdana{}
	for r.Next() {
		var i Izdana
		if err := r.Scan(&i.Letva, &i.Velicina, &i.Izdano, &i.Ciljni,
			&i.Vrijednost, &i.Dolje, &i.Gore, &i.Racunata, &i.Izvan, &i.Model); err != nil {
			return nil, err
		}
		out[i.Letva] = append(out[i.Letva], i)
	}
	return out, r.Err()
}

// IzdaneURazdoblju čita sve izdane vrijednosti čiji je sat izdanja u zadanom
// razdoblju (sati od epohe, uključivo), redom izdanja — za izvoz podataka.
// Razdoblje svakog para letve i veličine čita se kroz ključ, ne prolaskom
// kroz cijelu tablicu.
func IzdaneURazdoblju(db *sql.DB, od, do int64) ([]Izdana, error) {
	r, err := db.Query(LetveIVelicine+`
		SELECT i.letva, i.velicina, i.izdano, i.ciljni, i.vrijednost, i.dolje, i.gore, i.racunata, i.izvan, i.model
		FROM velicine v JOIN izdane i ON i.letva = v.letva AND i.velicina = v.velicina AND i.izdano BETWEEN ? AND ?
		WHERE v.velicina IS NOT NULL
		ORDER BY i.izdano, i.letva, i.velicina, i.ciljni`, od, do)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []Izdana
	for r.Next() {
		var i Izdana
		if err := r.Scan(&i.Letva, &i.Velicina, &i.Izdano, &i.Ciljni,
			&i.Vrijednost, &i.Dolje, &i.Gore, &i.Racunata, &i.Izvan, &i.Model); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, r.Err()
}

// Redom slaže letve tako da uzvodne idu prije nizvodnih. Popis se time čita kao
// lanac, onako kako voda i teče, a ne po abecedi.
func Redom(pojasi map[string][]Pojas) []string {
	gotovo := map[string]bool{}
	var out []string
	var stavi func(string)
	stavi = func(l string) {
		if gotovo[l] || len(pojasi[l]) == 0 {
			return
		}
		gotovo[l] = true
		for _, u := range pojasi[l][0].Ulazi {
			stavi(u.Letva)
		}
		out = append(out, l)
	}
	imena := make([]string, 0, len(pojasi))
	for l := range pojasi {
		imena = append(imena, l)
	}
	sort.Strings(imena)
	for _, l := range imena {
		stavi(l)
	}
	return out
}

// ModelLanac je oznaka pod kojom se prognoza zapisuje, da se poslije zna po
// čemu je izdana. Mijenja se kad se promijeni oblik računa, ne kad se samo
// osvježe koeficijenti.
const ModelLanac = "lanac-1"

// UdioURasponu je koliki dio promašaja mora stati u raspon koji uz prognozu
// piše. Raspon se po njemu mjeri brojanjem, pa tvrdnja "ostaje unutar raspona
// u 70 % slučajeva" vrijedi kao izmjerena činjenica, a ne kao pretpostavka o
// rasporedu pogrešaka. Isti udio navodi mađarska služba uz svoj graf, pa dva
// raspona znače isto. Do 24. 9. 2026. bilo je 68 % (jedno standardno
// odstupanje); 70 % je raspon širi za 5 %, a živi rasponi od 68 % izvan
// razdoblja mjerenja (siječanj–rujan 2026.) pokrivali su 66–75 %, pa promjena
// ne traži drugo mjerenje nego samo drugu kvantilu. Nakon promjene rasponi se
// računaju iznova: provjeri-prognozu -od … -do … -zapisi.
const UdioURasponu = 0.70

// Promasaj je izmjereno koliko prognoza promašuje na jednom dosegu.
type Promasaj struct {
	Letva       string
	Velicina    string
	DosegH      int
	Pomak       float64
	Rasap       float64
	Postojanost float64
	Slucaja     int
}

// BoljaOdPostojanosti javlja isplati li se prognoza na tom dosegu.
func (p Promasaj) BoljaOdPostojanosti() bool {
	return p.Postojanost > 0 && p.Rasap < p.Postojanost
}

// SpremiPromasaje zapisuje izmjerene promašaje, zamjenjujući sve zatečene.
// Provjera unatrag mjeri sve letve s računom odjednom, pa ono što nova
// provjera nije zapisala (doseg s premalo slučaja, druga veličina, letva bez
// računa) ne smije ostati iz stare: pomak izmjeren drugim računom ili na
// drugom razdoblju ispravljao bi prognozu kojoj ne pripada. Isto radi i
// primatelj modela razmjenom (PrimiModel).
func SpremiPromasaje(db *sql.DB, promasaji []Promasaj, kad string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM promasaji`); err != nil {
		return fmt.Errorf("brisanje zatečenih promašaja: %w", err)
	}
	for _, p := range promasaji {
		if _, err := tx.Exec(`INSERT INTO promasaji
			(letva, velicina, doseg_h, pomak, rasap, postojanost, slucaja, mjereno)
			VALUES (?,?,?,?,?,?,?,?)`,
			p.Letva, p.Velicina, p.DosegH, p.Pomak, p.Rasap, p.Postojanost,
			p.Slucaja, kad); err != nil {
			return fmt.Errorf("promašaj %s na %d h: %w", p.Letva, p.DosegH, err)
		}
	}
	return tx.Commit()
}

// Promasaji čita izmjerene promašaje: letva i veličina → doseg u satima →
// promašaj. Veličina je dio ključa kao i u tablici: promašaj u kubicima ne
// smije ispraviti prognozu u centimetrima.
func Promasaji(db Citac) (map[Izvor]map[int]Promasaj, error) {
	r, err := db.Query(`SELECT letva, velicina, doseg_h, pomak, rasap, postojanost, slucaja
		FROM promasaji ORDER BY letva, velicina, doseg_h`)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[Izvor]map[int]Promasaj{}
	for r.Next() {
		var p Promasaj
		if err := r.Scan(&p.Letva, &p.Velicina, &p.DosegH, &p.Pomak, &p.Rasap,
			&p.Postojanost, &p.Slucaja); err != nil {
			return nil, err
		}
		iz := Izvor{Letva: p.Letva, Velicina: p.Velicina}
		if out[iz] == nil {
			out[iz] = map[int]Promasaj{}
		}
		out[iz][p.DosegH] = p
	}
	return out, r.Err()
}

// ZaVrijednost bira pojas kojem vrijednost glavnog ulaza pripada. Izvan svih
// pojasa vraća najbliži rub: prognoza pri vodi kakvu nismo vidjeli nije
// pouzdana, ali šutjeti o njoj bilo bi gore — rasap uz nju to i kaže.
func ZaVrijednost(pojasi []Pojas, vrijednost float64) (Pojas, bool) {
	if len(pojasi) == 0 {
		return Pojas{}, false
	}
	for _, p := range pojasi {
		if p.Vrijedi(vrijednost) {
			return p, true
		}
	}
	if vrijednost < pojasi[0].Od {
		return pojasi[0], true
	}
	return pojasi[len(pojasi)-1], true
}

// LetveIVelicine je početak upita koji preskače kroz ključ tablice izdane:
// tablica velicine ima svaki par (letva, velicina) jednom, a nađe ga skokom
// po ključu (rekurzivni min(x) > prethodni), bez prolaska kroz retke. Ključ
// tablice je (letva, velicina, izdano, ciljni), pa svaki upit samo po satu
// izdanja prolazi milijune redaka; s ovim početkom sat izdanja traži se
// izravno u ključu svakog para.
const LetveIVelicine = `WITH RECURSIVE
	letve(letva) AS (
		SELECT min(letva) FROM izdane
		UNION ALL
		SELECT (SELECT min(letva) FROM izdane WHERE letva > letve.letva) FROM letve WHERE letve.letva IS NOT NULL),
	velicine(letva, velicina) AS (
		SELECT letva, (SELECT min(velicina) FROM izdane WHERE letva = letve.letva) FROM letve WHERE letva IS NOT NULL
		UNION ALL
		SELECT letva, (SELECT min(velicina) FROM izdane WHERE letva = velicine.letva AND velicina > velicine.velicina)
			FROM velicine WHERE velicina IS NOT NULL)`

// uSatuIzdanja je uvjet nad tablicom izdane za retke jednog sata izdanja
// (parametar ?), uz početak upita LetveIVelicine: svaki par letve i veličine
// traži se izravno po ključu.
const uSatuIzdanja = `(letva, velicina, izdano) IN (SELECT letva, velicina, ? FROM velicine WHERE velicina IS NOT NULL)`

// izdaneIzdanjaSQL su svi stupci izdanih vrijednosti jednog sata izdanja,
// poredani po ključu, za paket izdanja. Spoj s parovima, a ne uvjet
// uSatuIzdanja: uz poredak SQLite bi uvjet provjeravao redom kroz cijelu
// tablicu.
const izdaneIzdanjaSQL = LetveIVelicine + `
	SELECT i.* FROM velicine v JOIN izdane i ON i.letva = v.letva AND i.velicina = v.velicina AND i.izdano = ?
	WHERE v.velicina IS NOT NULL
	ORDER BY i.letva, i.velicina, i.ciljni`
