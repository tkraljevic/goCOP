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

// zabiljeziTrag upisuje trag izmjene vodostaja; novo je očitanje kako će se
// upisati. Kad uz očitanje već stoji trag koji nije vraćen, ostaju njegova
// stara vrijednost i vrijednost mjernog uređaja: one su od prije prve
// izmjene. Čovjek koji sam upiše taj stari vodostaj izmjenu je vratio, pa
// novo dobije natrag i vrijednost uređaja.
func zabiljeziTrag(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, o models.OdbacenaVrijednost, novo *models.Reading, sada time.Time) error {
	prvi, err := tragIzmjene(ctx, tx, o)
	if err != nil {
		return err
	}
	if prvi == nil {
		o.ID, o.Kad, o.Zabiljezeno = idOdbacene(o), o.Kad.UTC(), sada.UTC()
		return zapisiTrag(ctx, tx, rec, o)
	}
	prvi.Ocitanje, prvi.Upisano = o.Ocitanje, o.Upisano
	if prvi.VracaVodostaj(*novo) {
		*novo, prvi.Vraceno, prvi.Upisano = novo.SVrijednoscuUredjaja(*prvi.SirovoCm), true, nil
	}
	return zapisiTrag(ctx, tx, rec, *prvi)
}

// ponovnoPreuzeto označi vraćenim trag očitanja koje je čovjek promijenio pa
// obrisao, kad preuzimanje isti sat upiše iznova: na letvi je opet vrijednost
// s izvora. Trag koji ne kaže što je upisano ostaje: to je očitanje obrisano
// ispravkom preuzetih, ili trag starijeg programa.
func (r *ReadingRepository) ponovnoPreuzeto(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	if rd.LevelCm == nil || !rd.JePreuzeto() {
		return nil
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM odbacena_ocitanja
		WHERE letva = ? AND kad = ? AND polje = ? AND izvor = ? AND vraceno = 0
			AND (ocitanje = ? OR NOT EXISTS (SELECT 1 FROM readings WHERE id = ocitanje))`,
		rd.GaugeKey(), rd.MeasuredAt.UTC(), models.PoljeIspravakVodostaja, rd.Origin, rd.ID.String()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	trag, err := procitajTrag(ctx, tx, id)
	if err != nil || trag.Upisano == nil {
		return err
	}
	return r.oznaciVraceno(ctx, tx, *trag)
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
	return procitajTrag(ctx, tx, id)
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

// vratiUpisano upisuje na očitanje vodostaj koji je upisao čovjek (kao
// automatski ispravak programa nad starijim izdanjem).
func (r *ReadingRepository) vratiUpisano(ctx context.Context, tx *sql.Tx, o uzTragIzmjene) error {
	rd, err := getReadingTx(ctx, tx, o.id)
	if err != nil {
		return err
	}
	rd.LevelCm, rd.SirovoCm = o.upisano.Cm, nil
	return r.isprazniProgramUTx(ctx, tx, rd.BezRacunatogProtoka(), time.Now())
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
	var err error
	o.upisano, err = procitajUpisano(sadrzaj)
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
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.level_cm, r.sirovo_cm, `+upisanoUTragu+`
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

// procitajTrag je trag s letve, s onim što je čovjek upisao iz zadnje verzije
// u knjizi. Verzije nema kad je kanal obrisan, a trag ostao; tada se ne zna
// što je upisano.
func procitajTrag(ctx context.Context, tx *sql.Tx, id string) (*models.OdbacenaVrijednost, error) {
	o := models.OdbacenaVrijednost{ID: id}
	var sadrzaj []byte
	if err := tx.QueryRowContext(ctx, `SELECT letva, kad, polje, izvor, opis, zabiljezeno, vrijednost, ispravak, ocitanje, sirovo_cm, vraceno, `+upisanoUTragu+`
		FROM odbacena_ocitanja t WHERE id = ?`, EntityOdbacena, id).
		Scan(&o.Letva, &o.Kad, &o.Polje, &o.Izvor, &o.Opis, &o.Zabiljezeno, &o.Vrijednost, &o.Ispravak, &o.Ocitanje, &o.SirovoCm, &o.Vraceno, &sadrzaj); err != nil {
		return nil, err
	}
	var err error
	o.Upisano, err = procitajUpisano(sadrzaj)
	return &o, err
}

// upisanoUTragu je stupac upita sa zadnjom verzijom traga t u knjizi.
var upisanoUTragu = `COALESCE((SELECT payload FROM record_versions WHERE entity = ? AND entity_id = t.id AND ` + ledger.UvjetVremena("created_at") + ` ORDER BY version_id DESC LIMIT 1), '{}')`

// procitajUpisano čita iz verzije traga što je čovjek upisao; nil kad trag to
// ne kaže.
func procitajUpisano(sadrzaj []byte) (*models.UpisaniVodostaj, error) {
	var trag struct {
		Upisano *models.UpisaniVodostaj `json:"upisano"`
	}
	err := json.Unmarshal(sadrzaj, &trag)
	return trag.Upisano, err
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
