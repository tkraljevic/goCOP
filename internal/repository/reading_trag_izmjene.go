package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Trag izmjene vodostaja preuzetog očitanja (Odluke (23. 12. 2026.)). Isti
// sat mogu prije razmjene mijenjati dva računala, a vrijede zadnja verzija
// očitanja i zadnja verzija traga. Zato svaka izmjena vodostaja piše obje,
// pa obje potječu iz iste radnje, kojim god redom stigle.

// zabiljeziTrag upisuje trag izmjene vodostaja. Kad uz očitanje već stoji
// trag koji nije vraćen, ostaju njegova stara vrijednost i vrijednost
// mjernog uređaja: one su od prije prve izmjene.
func zabiljeziTrag(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, o models.OdbacenaVrijednost, sada time.Time) error {
	prvi, err := tragIzmjene(ctx, tx, o)
	if err != nil {
		return err
	}
	if prvi == nil {
		o.ID, o.Kad, o.Zabiljezeno = idOdbacene(o), o.Kad.UTC(), sada.UTC()
		return zapisiTrag(ctx, tx, rec, o)
	}
	prvi.Ocitanje = o.Ocitanje
	return zapisiTrag(ctx, tx, rec, *prvi)
}

// tragIzmjene je trag koji stoji uz očitanje iz o, a nije vraćen; nil kad ga
// nema. Traži se po očitanju, kojem je vrijeme moglo biti promijenjeno, a
// stariji trag, bez očitanja, po letvi, trenutku i izvoru.
func tragIzmjene(ctx context.Context, tx *sql.Tx, o models.OdbacenaVrijednost) (*models.OdbacenaVrijednost, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM odbacena_ocitanja
		WHERE polje = ? AND vraceno = 0 AND (ocitanje = ? OR (letva = ? AND kad = ? AND izvor = ?))
		ORDER BY ocitanje = ? DESC, kad DESC LIMIT 1`, o.Polje, o.Ocitanje, o.Letva, o.Kad.UTC(), o.Izvor, o.Ocitanje).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return tragIzKnjige(ctx, tx, id)
}

// tragIzKnjige je trag kako stoji u zadnjoj verziji u knjizi; nil kad ga ondje
// nema.
func tragIzKnjige(ctx context.Context, tx *sql.Tx, id string) (*models.OdbacenaVrijednost, error) {
	var sadrzaj []byte
	err := tx.QueryRowContext(ctx, `SELECT payload FROM record_versions WHERE entity = ? AND entity_id = ?
		ORDER BY version_id DESC LIMIT 1`, EntityOdbacena, id).Scan(&sadrzaj)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o models.OdbacenaVrijednost
	return &o, json.Unmarshal(sadrzaj, &o)
}

// zapisiTrag upisuje trag kakav jest, s novom verzijom u knjizi.
func zapisiTrag(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, o models.OdbacenaVrijednost) error {
	if _, err := tx.ExecContext(ctx, prepisiOdbacenu, odbacenaArgs(o)...); err != nil {
		return err
	}
	kanal := readingChannel(ctx, tx, ocitanjeLetve(o.Letva, o.Kad))
	_, err := rec.RecordIn(ctx, tx, kanal, EntityOdbacena, o.ID, o)
	return err
}
