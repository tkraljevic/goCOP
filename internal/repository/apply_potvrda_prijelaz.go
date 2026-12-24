package repository

// Prijelaz mreže koji čeka. Računalo s ključem mreže pri pokretanju potpisuje
// zatečena prava, pa prijelaz (PotpisiStanjePrava). Zapis kojem vrijeme ne
// odgovara satu preskoči, a prijelaz tada čeka. To je dosad pisalo samo u
// dnevniku programa, pa stranica Stanje razmjene kaže o čijim se računima radi.

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// PrijelazCeka su računi zbog kojih računalo s ključem mreže još nije
// potpisalo prijelaz: u povijesti računa ili njegove dužnosti stoji zapis s
// vremenom koje još nije došlo (provjeriSatOdluke). Prazno kad je prijelaz
// potpisan, kad takvih računa nema i na računalu bez ključa mreže.
func PrijelazCeka(ctx context.Context, baza *sql.DB, potpis PotpisMreze) ([]string, error) {
	if !drziKljuc(potpis) {
		return nil, nil
	}
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	kljuc, err := kljucMreze(ctx, tx)
	gotov := false
	if err == nil {
		gotov, err = prijelazGotov(ctx, tx, kljuc)
	}
	if err != nil || gotov {
		return nil, err
	}
	return racuniIspredSata(ctx, tx)
}

// racuniIspredSata su imena računa kojima u povijesti, ili u povijesti neke
// njihove dužnosti, stoji zapis zbog kojeg se odluka ne potpisuje
func racuniIspredSata(ctx context.Context, tx *sql.Tx) ([]string, error) {
	zapisi, err := zapisiPrava(ctx, tx)
	var out []string
	for _, z := range zapisi {
		if err == nil {
			err = provjeriSatOdluke(ctx, tx, z[0], z[1], satOdluke())
		}
		if errors.Is(err, ErrSatOdluke) {
			var ime string
			ime, err = imeRacunaZapisa(ctx, tx, z[1])
			out = append(out, ime)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), err
}

// imeRacunaZapisa je ime računa s oznakom id, ili računa kojemu pripada
// dužnost s tom oznakom
func imeRacunaZapisa(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var racun string
	err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = ? OR id = (SELECT user_id FROM duties WHERE id = ?)`, id, id).Scan(&racun)
	if errors.Is(err, sql.ErrNoRows) {
		return "račun kojeg na ovom računalu više nema", nil
	}
	if err != nil {
		return "", err
	}
	u, err := getUserTx(ctx, tx, racun)
	return imeRacuna(u), err
}
