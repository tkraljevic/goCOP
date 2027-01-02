package kisomjeri

import (
	"context"
	"database/sql"
	"errors"
)

// kljucMjerenja jedinstveno označava jedan redak u tablici izmjerene.
type kljucMjerenja struct {
	kisomjer string
	kraj     int64
	sati     int
}

const (
	sqlTablicaIzvora = `CREATE TABLE IF NOT EXISTS izmjerene_izvori (
		kisomjer TEXT NOT NULL,
		kraj INTEGER NOT NULL,
		sati INTEGER NOT NULL,
		izvor TEXT NOT NULL,
		oborina REAL NOT NULL,
		preuzeto INTEGER NOT NULL,
		PRIMARY KEY (kisomjer, kraj, sati, izvor)
	)`
	sqlKazaloIzvora        = `CREATE INDEX IF NOT EXISTS idx_izmjerene_izvori_izvor ON izmjerene_izvori(izvor)`
	sqlPrenesiIzIzmjerenih = `INSERT INTO izmjerene_izvori (kisomjer, kraj, sati, izvor, oborina, preuzeto)
		SELECT kisomjer, kraj, sati, izvor, oborina, preuzeto FROM izmjerene WHERE 1
		ON CONFLICT(kisomjer, kraj, sati, izvor) DO UPDATE
			SET oborina = excluded.oborina, preuzeto = excluded.preuzeto
			WHERE excluded.preuzeto > izmjerene_izvori.preuzeto`
)

// pripremiIzvoreTx stvara pomoćnu tablicu po izvorima i u nju prenosi postojeće
// retke iz tablice izmjerene s izvorom koji već stoji u retku.
func pripremiIzvoreTx(ctx context.Context, tx *sql.Tx) error {
	for _, q := range []string{sqlTablicaIzvora, sqlKazaloIzvora, sqlPrenesiIzIzmjerenih} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// osigurajIzvoreTx stvara pomoćnu tablicu po izvorima ako još ne postoji u bazi
// na kojoj Pripremi nije prethodno pozvan.
func osigurajIzvoreTx(ctx context.Context, tx *sql.Tx) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'izmjerene_izvori'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return pripremiIzvoreTx(ctx, tx)
}

// kljuceviIzvoraTx vraća sve ključeve mjerenja koja u pomoćnoj tablici ili u
// tablici izmjerene pripadaju zadanom izvoru.
func kljuceviIzvoraTx(ctx context.Context, tx *sql.Tx, izvor string) (map[kljucMjerenja]struct{}, error) {
	rows, err := tx.QueryContext(ctx, `SELECT kisomjer, kraj, sati FROM izmjerene_izvori WHERE izvor = ?
		UNION SELECT kisomjer, kraj, sati FROM izmjerene WHERE izvor = ?`, izvor, izvor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[kljucMjerenja]struct{}{}
	for rows.Next() {
		var k kljucMjerenja
		if err := rows.Scan(&k.kisomjer, &k.kraj, &k.sati); err != nil {
			return nil, err
		}
		out[k] = struct{}{}
	}
	return out, rows.Err()
}

// obrisiIzvorTx skuplja ključeve zadanog izvora iz obje tablice i briše
// njegove retke iz pomoćne tablice izmjerene_izvori.
func obrisiIzvorTx(ctx context.Context, tx *sql.Tx, izvor string) (map[kljucMjerenja]struct{}, error) {
	kljucevi, err := kljuceviIzvoraTx(ctx, tx, izvor)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM izmjerene_izvori WHERE izvor = ?`, izvor); err != nil {
		return nil, err
	}
	return kljucevi, nil
}

// sacuvajDrugiIzvorTx čuva u pomoćnu tablicu redak drugog izvora koji stoji
// u tablici izmjerene, npr. primljen razmjenom ili upisan starijim programom.
func sacuvajDrugiIzvorTx(ctx context.Context, tx *sql.Tx, k kljucMjerenja, izvor string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO izmjerene_izvori (kisomjer, kraj, sati, izvor, oborina, preuzeto)
		SELECT kisomjer, kraj, sati, izvor, oborina, preuzeto FROM izmjerene
		WHERE kisomjer = ? AND kraj = ? AND sati = ? AND izvor <> ?
		ON CONFLICT(kisomjer, kraj, sati, izvor) DO UPDATE
			SET oborina = excluded.oborina, preuzeto = excluded.preuzeto
			WHERE excluded.preuzeto > izmjerene_izvori.preuzeto`,
		k.kisomjer, k.kraj, k.sati, izvor)
	return err
}

// upisiUIzvoreTx upisuje mjerenja u pomoćnu tablicu po izvorima i bilježi
// ključeve kojima treba ponovno izračunati redak u tablici izmjerene.
func upisiUIzvoreTx(ctx context.Context, tx *sql.Tx, m []Mjerenje, zadaniIzvor string, sada int64, kljucevi map[kljucMjerenja]struct{}) error {
	for _, x := range m {
		iz := x.Izvor
		if zadaniIzvor != "" {
			iz = zadaniIzvor
		}
		k := kljucMjerenja{kisomjer: x.Kisomjer, kraj: x.Kraj.Unix(), sati: x.Sati}
		if err := sacuvajDrugiIzvorTx(ctx, tx, k, iz); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO izmjerene_izvori (kisomjer, kraj, sati, izvor, oborina, preuzeto)
			VALUES (?, ?, ?, ?, ?, ?)`, k.kisomjer, k.kraj, k.sati, iz, x.Oborina, sada); err != nil {
			return err
		}
		kljucevi[k] = struct{}{}
	}
	return nil
}

// uskladiIzmjerenaTx za svaki promijenjeni ključ u tablicu izmjerene upisuje
// pobjednički izvor ili briše redak kad više nema nijednog izvora.
func uskladiIzmjerenaTx(ctx context.Context, tx *sql.Tx, kljucevi map[kljucMjerenja]struct{}) error {
	for k := range kljucevi {
		if err := uskladiJednoIzmjerenoTx(ctx, tx, k); err != nil {
			return err
		}
	}
	return nil
}

// uskladiJednoIzmjerenoTx ažurira ili briše jedan redak tablice izmjerene
// prema izvorima u izmjerene_izvori, dajući prednost ručnoj kiši uz očitanje.
func uskladiJednoIzmjerenoTx(ctx context.Context, tx *sql.Tx, k kljucMjerenja) error {
	var oborina float64
	var izvor string
	var preuzeto int64
	err := tx.QueryRowContext(ctx, `SELECT oborina, izvor, preuzeto FROM izmjerene_izvori
		WHERE kisomjer = ? AND kraj = ? AND sati = ?
		ORDER BY (izvor = ?) DESC, preuzeto DESC, rowid DESC LIMIT 1`,
		k.kisomjer, k.kraj, k.sati, IzvorOcitanja).Scan(&oborina, &izvor, &preuzeto)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `DELETE FROM izmjerene WHERE kisomjer = ? AND kraj = ? AND sati = ?`,
			k.kisomjer, k.kraj, k.sati)
		return err
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO izmjerene (kisomjer, kraj, sati, oborina, izvor, preuzeto)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(kisomjer, kraj, sati) DO UPDATE SET oborina = excluded.oborina, izvor = excluded.izvor,
			preuzeto = excluded.preuzeto`,
		k.kisomjer, k.kraj, k.sati, oborina, izvor, preuzeto)
	return err
}
