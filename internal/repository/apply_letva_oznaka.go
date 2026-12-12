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

// najviseKorakaSifre ograničava praćenje uzastopnih promjena šifre
const najviseKorakaSifre = 8

// letvaNaPovrsini vraća oznaku pod kojom je letva na površini ovog računala.
// id je oznaka iz verzije, a sifra šifra letve kad je verzija nosi (verzija
// letve; za očitanje, objekt ili dionicu prazno). Letvu koje nema ni pod
// jednom oznakom vraća nepromijenjenu: možda još nije stigla.
func letvaNaPovrsini(ctx context.Context, tx *sql.Tx, id, sifra string) (string, error) {
	if id == "" {
		return id, nil
	}
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM stations WHERE id = ?)`, id).Scan(&ima); err != nil || ima {
		return id, err
	}
	// šifra je jedinstvena, pa letva s istom šifrom je ista letva
	if nadjena, err := letvaSaSifrom(ctx, tx, sifra); err != nil || nadjena != "" {
		return izbor(nadjena, id), err
	}
	// stalna oznaka letve koju ovo računalo još nije prekodiralo
	if u, err := uuid.Parse(id); err == nil && u.Version() == 5 {
		if nadjena, err := letvaPoStalnojOznaci(ctx, tx, id); err != nil || nadjena != "" {
			return izbor(nadjena, id), err
		}
	}
	nadjena, err := letvaPoPovijestiSifara(ctx, tx, id)
	return izbor(nadjena, id), err
}

// izbor vraća nadjenu oznaku, a bez nje izvornu
func izbor(nadjena, id string) string {
	if nadjena != "" {
		return nadjena
	}
	return id
}

// letvaSaSifrom vraća oznaku letve sa šifrom na površini; prazno kad je nema
func letvaSaSifrom(ctx context.Context, tx *sql.Tx, sifra string) (string, error) {
	if sifra == "" {
		return "", nil
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, sifra).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// letvaPoStalnojOznaci traži letvu na površini čija bi stalna oznaka iz šifre
// bila id: verzija je nastala na računalu koje je letvu već prekodiralo
func letvaPoStalnojOznaci(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, code FROM stations`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var oznaka, sifra string
		if err := rows.Scan(&oznaka, &sifra); err != nil {
			return "", err
		}
		if db.StableID("station", sifra).String() == id {
			return oznaka, nil
		}
	}
	return "", rows.Err()
}

// letvaPoPovijestiSifara traži letvu po šifri iz zadnje verzije letve pod
// oznakom id. Kad letve s tom šifrom nema, šifra je promijenjena poslije,
// pod stalnom oznakom iz nje, pa se traži dalje odande. Ide se samo prema
// novijim verzijama: šifra koju je kasnije dobila druga letva ne vodi na nju.
func letvaPoPovijestiSifara(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	oznaka, nakon := id, ""
	for range najviseKorakaSifre {
		sifra, verzija, err := zadnjaSifraLetve(ctx, tx, oznaka)
		if err != nil || sifra == "" || verzija <= nakon {
			return "", err
		}
		if nadjena, err := letvaSaSifrom(ctx, tx, sifra); err != nil || nadjena != "" {
			return nadjena, err
		}
		sljedeca := db.StableID("station", sifra).String()
		if sljedeca == oznaka {
			return "", nil
		}
		oznaka, nakon = sljedeca, verzija
	}
	return "", nil
}

// zadnjaSifraLetve vraća šifru iz zadnje verzije letve pod oznakom i oznaku
// te verzije; prazno kad verzije nema ili ne nosi šifru
func zadnjaSifraLetve(ctx context.Context, tx *sql.Tx, oznaka string) (sifra, verzija string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(CASE WHEN json_valid(payload) THEN json_extract(payload, '$.code') END, ''), version_id
		FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC LIMIT 1`,
		EntityStations, oznaka).Scan(&sifra, &verzija)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return sifra, verzija, err
}

// letvaZaVerziju vraća letvu na površini na koju ide verzija letve s oznakom
// id i šifrom. preskoci je istina kad bi verzija išla na letvu pod drugom
// oznakom koja u knjizi već ima noviju verziju: starija verzija koja stigne
// kasno ne vraća površinu unatrag, ni pod drugom oznakom.
func letvaZaVerziju(ctx context.Context, tx *sql.Tx, v ledger.Version, id, sifra string) (cilj string, preskoci bool, err error) {
	cilj, err = letvaNaPovrsini(ctx, tx, id, sifra)
	if err != nil || cilj == id {
		return cilj, false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM record_versions
		WHERE entity = ? AND version_id > ? AND (entity_id = ?
			OR CASE WHEN json_valid(payload) THEN json_extract(payload, '$.code') END = (SELECT code FROM stations WHERE id = ?)))`,
		EntityStations, v.VersionID, cilj, cilj).Scan(&preskoci)
	return cilj, preskoci, err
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
