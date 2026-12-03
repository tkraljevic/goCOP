package web

// Zapamćen ishod provjere stare zajedničke početne lozinke na disku ovog
// računala, u tablici stara_lozinka_ishod. Bez njega bi pregled pri svakom
// pokretanju za svaki uključeni račun ponovno radio bcrypt (na pravoj bazi
// oko 20 s procesora). Tablica je lokalna: ne ide u knjigu ni u razmjenu.
// Ključ je otisak sažetka lozinke, ne sam sažetak, uz oznaku inačice stare
// lozinke (service.OznakaStareLozinke).

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"maps"
)

// ishodNaDisku čita i piše zapamćen ishod provjere
type ishodNaDisku struct {
	baza    func() *sql.DB // bez baze ishod se pamti samo u memoriji
	inacica string         // service.OznakaStareLozinke
}

// zapamceno je ono što je u tablici: ishod po otisku za sadašnju inačicu
// stare lozinke i broj svih redaka, i onih druge inačice
type zapamceno struct {
	otvara map[string]bool
	redaka int
}

// otisakSazetka je ključ zapisa: SHA-256 sažetka lozinke
func otisakSazetka(sazetak string) string {
	otisak := sha256.Sum256([]byte(sazetak))
	return hex.EncodeToString(otisak[:])
}

func (d *ishodNaDisku) db() *sql.DB {
	if d == nil || d.baza == nil {
		return nil
	}
	return d.baza()
}

// procitaj vraća zapamćen ishod; bez baze prazan
func (d *ishodNaDisku) procitaj(ctx context.Context) (zapamceno, error) {
	baza := d.db()
	if baza == nil {
		return zapamceno{}, nil
	}
	rows, err := baza.QueryContext(ctx, `SELECT otisak, inacica, otvara FROM stara_lozinka_ishod`)
	if err != nil {
		return zapamceno{}, err
	}
	defer rows.Close()
	z := zapamceno{otvara: map[string]bool{}}
	for rows.Next() {
		var otisak, inacica string
		var otvara bool
		if err := rows.Scan(&otisak, &inacica, &otvara); err != nil {
			return zapamceno{}, err
		}
		z.redaka++
		if inacica == d.inacica {
			z.otvara[otisak] = otvara
		}
	}
	if err := rows.Err(); err != nil {
		return zapamceno{}, err
	}
	return z, nil
}

// zapisi zamijeni zapamćeno ishodom pregleda (otisak → otvara). Kad je ishod
// isti kao zapamćen, ne piše ništa. Otisci kojih u ishodu nema i reci druge
// inačice brišu se.
func (d *ishodNaDisku) zapisi(ctx context.Context, staro zapamceno, otvara map[string]bool) error {
	baza := d.db()
	if baza == nil || (staro.redaka == len(staro.otvara) && maps.Equal(staro.otvara, otvara)) {
		return nil
	}
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM stara_lozinka_ishod`); err != nil {
		return err
	}
	for otisak, da := range otvara {
		if _, err := tx.ExecContext(ctx, `INSERT INTO stara_lozinka_ishod (otisak, inacica, otvara) VALUES (?, ?, ?)`,
			otisak, d.inacica, da); err != nil {
			return err
		}
	}
	return tx.Commit()
}
