package novilanac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	gocopdb "gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// ImeBaze je datoteka uz bazu prognoza u koju idu izdanja novog lanca dok je na
// probi. Odvojena je da ih stranice, alati i razmjena ne zamijene za prava.
const ImeBaze = "prognoze-proba.db"

// Vodostaji su u milimetrima, kao cijeli brojevi: baza je tako upola manja nego s
// centimetrima na decimale. Protok (m³/s) imaju letve koje se računaju u protoku.
const shemaProbe = `
CREATE TABLE IF NOT EXISTS izdanja (
	izdano           INTEGER PRIMARY KEY, -- sat izdanja od 1. 1. 1970.
	spremljeno       INTEGER NOT NULL,    -- sekunda zapisa
	lanac            TEXT NOT NULL,       -- inačica i otisak datoteke parametara
	lanac_otisak     TEXT NOT NULL,
	zamjena          TEXT NOT NULL,
	zamjena_otisak   TEXT NOT NULL,
	trajanje_ms      INTEGER NOT NULL,
	napomena         TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS letve (
	izdano              INTEGER NOT NULL,
	letva               TEXT NOT NULL,
	suti_h              INTEGER NOT NULL, -- sati od zadnjeg mjerenja; −1 kad ga nema
	zamjena             TEXT NOT NULL,    -- čime je popunjen sat izdanja
	polazna_pogreska    REAL,             -- koliko u prosjeku griješi ta zamjena
	raspon_neprovjeren  INTEGER NOT NULL,
	razlog              TEXT NOT NULL,    -- zašto prognoze nema ili je nepotpuna
	napomena            TEXT NOT NULL,
	PRIMARY KEY (izdano, letva)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS vrijednosti (
	izdano       INTEGER NOT NULL,
	letva        TEXT NOT NULL,
	doseg        INTEGER NOT NULL, -- sati od izdanja; 0 je sat izdanja
	vodostaj_mm  INTEGER,
	dolje_mm     INTEGER,
	gore_mm      INTEGER,
	protok       REAL,
	protok_dolje REAL,
	protok_gore  REAL,
	izvor        TEXT NOT NULL,
	PRIMARY KEY (izdano, letva, doseg)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS kisa (
	izdano  INTEGER NOT NULL,
	sliv    TEXT NOT NULL,
	dan     INTEGER NOT NULL, -- dan UTC od 1. 1. 1970.
	ulaz    REAL,             -- kiša i otopljeni snijeg (mm), kako je ušlo u račun
	ukupno  REAL,             -- sva oborina
	PRIMARY KEY (izdano, sliv, dan)
) WITHOUT ROWID;
`

// tablice su sve tablice s podacima izdanja. Među njima je i zapis da izdanja
// nema, pa nestane kad se izdanje spremi.
var tablice = []string{"izdanja", "letve", "vrijednosti", "kisa", "preskocena"}

// najduljeCekanje je koliko se čeka kad bazu probe drži netko drugi.
const najduljeCekanje = 5 * time.Second

// OtvoriBazu otvara bazu probnih izdanja i složi je ako je nema. Kad je baza
// zauzeta, upis čeka najviše do roka iz konteksta: SQLite čekanje ne prekida kad
// rok prođe, pa se mora skratiti unaprijed.
func OtvoriBazu(ctx context.Context, put string) (*sql.DB, error) {
	cekanje := najduljeCekanje
	if rok, ima := ctx.Deadline(); ima {
		cekanje = max(0, min(cekanje, time.Until(rok)))
	}
	adresa := gocopdb.Adresa(put, "_pragma=journal_mode(WAL)", fmt.Sprintf("_pragma=busy_timeout(%d)", cekanje.Milliseconds()),
		gocopdb.TrajniUpis, gocopdb.UpisOdPocetka)
	db, err := sql.Open("sqlite", adresa)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, shemaProbe+shemaPreskocenih+shemaUsporedbe); err != nil {
		return nil, errors.Join(fmt.Errorf("baza probnih izdanja: %w", err), db.Close())
	}
	return db, nil
}

// Spremi zapisuje cijelo izdanje odjednom. Izdanje istog sata zamijeni novim.
func Spremi(ctx context.Context, db *sql.DB, iz *Izdanje, kad time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	z := zapis{ctx: ctx, tx: tx}
	z.brisi(`izdano = ?`, iz.Sat)
	p := iz.Parametri
	z.pisi(`INSERT INTO izdanja VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, iz.Sat, kad.Unix(),
		p.Lanac.Inacica(), p.OtisakLanca, p.Zamjena.Inacica(), p.OtisakZamjene, iz.Trajanje.Milliseconds(), iz.Napomena)
	for _, k := range iz.Kisa {
		z.pisi(`INSERT INTO kisa VALUES (?, ?, ?, ?, ?)`, iz.Sat, k.Sliv, k.Dan, broj(k.Ulaz, 100), broj(k.Ukupno, 100))
	}
	z.letve(iz)
	if z.err != nil {
		return fmt.Errorf("zapis probnog izdanja: %w", z.err)
	}
	return tx.Commit()
}

// zapis pamti prvu grešku; poslije nje ne piše ništa.
type zapis struct {
	ctx context.Context
	tx  *sql.Tx
	err error
}

func (z *zapis) pisi(upit string, arg ...any) {
	if z.err == nil {
		_, z.err = z.tx.ExecContext(z.ctx, upit, arg...)
	}
}

func (z *zapis) brisi(uvjet string, arg ...any) {
	for _, t := range tablice {
		z.pisi(`DELETE FROM `+t+` WHERE `+uvjet, arg...)
	}
}

func (z *zapis) letve(iz *Izdanje) {
	if z.err != nil {
		return
	}
	upis, err := z.tx.PrepareContext(z.ctx, `INSERT INTO vrijednosti VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		z.err = err
		return
	}
	defer upis.Close()
	for _, o := range iz.Ishodi {
		z.pisi(`INSERT INTO letve VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, iz.Sat, o.Letva, o.SutiSat, o.Zamjena,
			broj(o.PolaznaPogreska, 100), o.RasponNeprovjeren, o.Razlog, o.Napomena)
		uProtoku := iz.Parametri.uProtoku(o.Letva)
		for h := range o.Vrijednosti {
			red := []any{iz.Sat, o.Letva, h, milimetri(o.Razine, h), milimetri(o.RasponRazina.Dolje, h), milimetri(o.RasponRazina.Gore, h), nil, nil, nil, o.Izvor[h]}
			if uProtoku {
				red[6], red[7], red[8] = broj(o.Vrijednosti[h], 100), broj(vrijednost(o.Raspon.Dolje, h), 100), broj(vrijednost(o.Raspon.Gore, h), 100)
			}
			if z.err == nil {
				_, z.err = upis.ExecContext(z.ctx, red...)
			}
		}
	}
}

// uProtoku kaže računa li se letva u protoku.
func (p *Parametri) uProtoku(letva string) bool {
	i := slices.IndexFunc(p.nizovi, func(n niz) bool { return n.ime == letva })
	return i >= 0 && p.nizovi[i].protok
}

// milimetri je y[h] iz centimetara, a NULL kad vrijednosti nema ili nije konačna.
func milimetri(y []float64, h int) any {
	v := vrijednost(y, h)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return int64(math.Round(v * 10))
}

// broj zaokruži na zadani dio jedinice, a NULL je kad vrijednosti nema ili nije konačna.
func broj(v, dio float64) any {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return math.Round(v*dio) / dio
}

// Prorijedi od izdanja starijih od prognoza.DrziSvaIzdanjaDana ostavlja samo
// jutarnje, kao i kod pravih izdanja.
func Prorijedi(ctx context.Context, db *sql.DB, sada time.Time) error {
	granica := sada.AddDate(0, 0, -prognoza.DrziSvaIzdanjaDana).Unix() / 3600
	stara, err := staraIzdanja(ctx, db, granica)
	if err != nil {
		return err
	}
	for _, sat := range stara {
		if time.Unix(sat*3600, 0).In(models.Zagreb).Hour() == prognoza.JutarnjiSat {
			continue
		}
		if err := obrisiIzdanje(ctx, db, sat); err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, `DELETE FROM preskocena WHERE izdano < ?`, granica)
	return err
}

func staraIzdanja(ctx context.Context, db *sql.DB, granica int64) ([]int64, error) {
	r, err := db.QueryContext(ctx, `SELECT izdano FROM izdanja WHERE izdano < ? ORDER BY izdano`, granica)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var o []int64
	for r.Next() {
		var sat int64
		if err := r.Scan(&sat); err != nil {
			return nil, err
		}
		o = append(o, sat)
	}
	return o, r.Err()
}

func obrisiIzdanje(ctx context.Context, db *sql.DB, sat int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	z := zapis{ctx: ctx, tx: tx}
	z.brisi(`izdano = ?`, sat)
	if z.err != nil {
		return z.err
	}
	return tx.Commit()
}
