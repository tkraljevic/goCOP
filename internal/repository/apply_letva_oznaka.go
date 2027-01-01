package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
)

// Letva ima stalnu oznaku iz šifre (db.StableID). Letvu koju je stariji
// program otvorio s nasumičnom oznakom, i letvu kojoj je promijenjena šifra,
// pokretanje programa prekodira na površini (db.rekeySeedIdentities), a
// potpisane verzije u knjizi ostaju pod oznakom pod kojom su nastale. Druga
// računala letvu prekodiraju tek pri svom pokretanju. Zato verzija letve, i
// sve što na letvu pokazuje, može stići pod oznakom koje na površini ovog
// računala nema, dok je letva tu pod drugom.
//
// Knjiga se ne prepisuje. Primjena oznaku preslikava na letvu koja je na
// površini (letvaNaPovrsini), a verzija ostaje kakva je stigla.

// tragoviLetve su načini traženja letve na površini, redom: pod istom
// oznakom; po šifri iz verzije letve (šifra je jedinstvena, pa letva s istom
// šifrom je ista letva); po stalnoj oznaci, kad je verzija nastala na
// računalu koje je letvu već prekodiralo; po šiframa iz povijesti letve u
// knjizi
var tragoviLetve = []func(ctx context.Context, tx *sql.Tx, id, sifra string) (string, error){
	letvaPodOznakom, letvaPoSifriVerzije, letvaPoStalnojOznaci, letvaPoPovijestiSifara,
}

// letvaNaPovrsini vraća oznaku pod kojom je letva na površini ovog računala.
// id je oznaka iz verzije, a sifra šifra letve kad je verzija nosi (verzija
// letve; za očitanje, objekt ili dionicu prazno). Letvu koje nema ni pod
// jednom oznakom vraća nepromijenjenu: možda još nije stigla.
func letvaNaPovrsini(ctx context.Context, tx *sql.Tx, id, sifra string) (string, error) {
	if id == "" {
		return id, nil
	}
	for _, trazi := range tragoviLetve {
		nadjena, err := trazi(ctx, tx, id, sifra)
		if err != nil {
			return id, err
		}
		if nadjena != "" {
			return nadjena, nil
		}
	}
	return id, nil
}

// jednaLetva vraća oznaku ili šifru letve koju nađe upit; prazno kad je nema
func jednaLetva(ctx context.Context, tx *sql.Tx, upit, arg string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, upit, arg).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func letvaPodOznakom(ctx context.Context, tx *sql.Tx, id, _ string) (string, error) {
	return jednaLetva(ctx, tx, `SELECT id FROM stations WHERE id = ?`, id)
}

func letvaPoSifriVerzije(ctx context.Context, tx *sql.Tx, _, sifra string) (string, error) {
	return letvaSaSifrom(ctx, tx, sifra)
}

// letvaSaSifrom vraća oznaku letve sa šifrom na površini; prazno kad je nema
func letvaSaSifrom(ctx context.Context, tx *sql.Tx, sifra string) (string, error) {
	if sifra == "" {
		return "", nil
	}
	return jednaLetva(ctx, tx, `SELECT id FROM stations WHERE code = ?`, sifra)
}

// letvaPoStalnojOznaci traži letvu na površini čija bi stalna oznaka iz šifre
// bila id
func letvaPoStalnojOznaci(ctx context.Context, tx *sql.Tx, id, _ string) (string, error) {
	if u, err := uuid.Parse(id); err != nil || u.Version() != 5 {
		return "", nil // stalna oznaka je uvijek inačice 5
	}
	sifre, err := idsOf(ctx, tx, `SELECT code FROM stations`)
	if err != nil {
		return "", err
	}
	for _, sifra := range sifre {
		if db.StableID("station", sifra).String() == id {
			return letvaSaSifrom(ctx, tx, sifra)
		}
	}
	return "", nil
}

// letvaPoPovijestiSifara traži letvu po šiframa iz povijesti letve u knjizi
// (db.LetvaPoPovijestiSifara); isto pravilo pokretanje programa primijeni na
// sve što pokazuje na oznaku bez letve
func letvaPoPovijestiSifara(ctx context.Context, tx *sql.Tx, id, _ string) (string, error) {
	return db.LetvaPoPovijestiSifara(ctx, tx, id)
}

// Uvjeti za verzije letve novije od zadane: pod zadanom oznakom, i sa zadanom
// šifrom pod oznakom koja na površini nije zasebna letva. To su dva upita jer
// SQLite uz „ili” kazala ne koristi. Entitet je upisan u uvjet da vrijedi
// kazalo po šifri (db.SifraVerzijeLetve).
const (
	novijaPodOznakom = `entity = '` + EntityStations + `' AND entity_id = ? AND version_id > ?`
	novijaPoSifri    = `entity = '` + EntityStations + `' AND ` + db.SifraVerzijeLetve + ` = ? AND version_id > ?
		AND entity_id NOT IN (SELECT id FROM stations)`
)

// letvaZaVerziju vraća letvu na površini na koju ide verzija letve s oznakom
// id i šifrom. preskoci je istina kad letva na površini u knjizi već ima
// noviju verziju koja ide na površinu, pod svojom ili pod drugom oznakom iste
// šifre: starija verzija koja stigne kasno ne vraća površinu unatrag.
func letvaZaVerziju(ctx context.Context, tx *sql.Tx, v ledger.Version, id, sifra string) (cilj string, preskoci bool, err error) {
	cilj, err = letvaNaPovrsini(ctx, tx, id, sifra)
	if err != nil {
		return cilj, false, err
	}
	preskoci, err = imaIspravnu(ctx, tx, novijaPodOznakom, cilj, v.VersionID)
	if err != nil || preskoci {
		return cilj, preskoci, err
	}
	trazi, err := sifraZaTrazenje(ctx, tx, cilj, id, sifra)
	if err != nil || trazi == "" {
		return cilj, false, err
	}
	preskoci, err = imaIspravnu(ctx, tx, novijaPoSifri, trazi, v.VersionID)
	return cilj, preskoci, err
}

// sifraZaTrazenje je šifra po kojoj se traži novija verzija letve cilj za
// verziju s oznakom id i šifrom. Prazna je kad letva na površini ima drugu
// šifru od one iz verzije: verzija joj šifru tek mijenja, pa novija verzija s
// tom šifrom još nije na površini i ovu mora čekati. Ni zasebna letva koja tu
// šifru preuzima ne zaustavlja brisanje letve koja ju je dotad imala.
func sifraZaTrazenje(ctx context.Context, tx *sql.Tx, cilj, id, sifra string) (string, error) {
	naPovrsini, err := jednaLetva(ctx, tx, `SELECT code FROM stations WHERE id = ?`, cilj)
	if err != nil || cilj != id {
		return naPovrsini, err
	}
	if naPovrsini != "" && naPovrsini != sifra {
		return "", nil
	}
	return sifra, nil
}

// letveNaPovrsini preslika oznake letava iz sadržaja verzije na letve koje
// su na površini ovog računala
func letveNaPovrsini(ctx context.Context, tx *sql.Tx, oznake ...*string) error {
	for _, o := range oznake {
		cilj, err := letvaNaPovrsini(ctx, tx, *o, "")
		if err != nil {
			return err
		}
		*o = cilj
	}
	return nil
}
