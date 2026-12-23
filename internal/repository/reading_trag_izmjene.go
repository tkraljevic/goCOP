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
	prvi.Ocitanje, prvi.Upisano = o.Ocitanje, o.Upisano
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

// VratiUpisano vraća preuzetim očitanjima letve vodostaj koji je upisao
// čovjek, a program ga je poslije prepisao: na računalu koje izmjenu još nije
// primilo ili sa starijim programom, koji trag ne gleda. Vraća koliko ih je
// bilo.
func (r *ReadingRepository) VratiUpisano(ctx context.Context, stationID string) (int, error) {
	prepisana, err := prepisanaUpisana(ctx, r.db, stationID)
	if err != nil || len(prepisana) == 0 {
		return 0, err
	}
	return r.vratiPrepisana(ctx, stationID)
}

// vratiPrepisana vraća upisano u jednoj transakciji; popis se u njoj čita
// ponovno, jer je čovjek u međuvremenu mogao upisati drugi broj.
func (r *ReadingRepository) vratiPrepisana(ctx context.Context, stationID string) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	prepisana, err := prepisanaUpisana(ctx, tx, stationID)
	if err != nil {
		return 0, err
	}
	for _, o := range prepisana {
		if err := r.vratiUpisano(ctx, tx, o); err != nil {
			return 0, err
		}
	}
	return len(prepisana), tx.Commit()
}

// vratiUpisano upisuje na očitanje vodostaj koji je upisao čovjek.
func (r *ReadingRepository) vratiUpisano(ctx context.Context, tx *sql.Tx, o uzTragIzmjene) error {
	rd, err := getReadingTx(ctx, tx, o.id)
	if err != nil {
		return err
	}
	rd.LevelCm, rd.SirovoCm = o.upisano.Cm, nil
	return r.isprazniUTx(ctx, tx, rd.BezRacunatogProtoka(), time.Now())
}

// uzTragIzmjene je preuzeto očitanje i ono što je na njega upisao čovjek;
// upisano je nil kad trag to ne kaže.
type uzTragIzmjene struct {
	id         string
	cm, sirovo *int
	upisano    *models.UpisaniVodostaj
}

func (o *uzTragIzmjene) procitaj(rows *sql.Rows) error {
	var sadrzaj []byte
	if err := rows.Scan(&o.id, &o.cm, &o.sirovo, &sadrzaj); err != nil {
		return err
	}
	var trag models.OdbacenaVrijednost
	err := json.Unmarshal(sadrzaj, &trag)
	o.upisano = trag.Upisano
	return err
}

// prepisano javlja da na očitanju nije ono što je upisao čovjek.
func (o uzTragIzmjene) prepisano() bool {
	return o.upisano != nil && (o.sirovo != nil || !istiBroj(o.cm, o.upisano.Cm))
}

// prepisanaUpisana su preuzeta očitanja letve kojima je program prepisao
// vodostaj koji je upisao čovjek. Upis programa se poznaje po vrijednosti
// mjernog uređaja: stoji uz vodostaj ili je sama vodostaj. Drugi broj bez nje
// upisao je čovjek starijim programom, pa ostaje.
func prepisanaUpisana(ctx context.Context, q interface {
	QueryContext(ctx context.Context, upit string, args ...any) (*sql.Rows, error)
}, stationID string) ([]uzTragIzmjene, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.level_cm, r.sirovo_cm,
			COALESCE((SELECT payload FROM record_versions WHERE entity = ? AND entity_id = t.id ORDER BY version_id DESC LIMIT 1), '{}')
		FROM odbacena_ocitanja t JOIN readings r ON r.id = t.ocitanje
		WHERE t.letva = ? AND t.polje = ? AND t.vraceno = 0 AND r.source = ?
			AND (r.sirovo_cm IS NOT NULL OR r.level_cm = t.sirovo_cm)`,
		EntityOdbacena, models.Reading{StationID: stationID}.GaugeKey(), models.PoljeIspravakVodostaja, models.ReadingSourceImport)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uzTragIzmjene
	for err == nil && rows.Next() {
		var o uzTragIzmjene
		if err = o.procitaj(rows); o.prepisano() {
			out = append(out, o)
		}
	}
	return procitano(out, rows, err)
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
