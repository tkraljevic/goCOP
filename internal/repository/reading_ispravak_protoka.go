package repository

// Jednokratni ispravak protoka mađarskih letvi (Odluke (10. 12. 2026.)).
// Čitač vizugy.hu do #941 rezao je protok na razmaku između tisućica, pa je
// „1 001,20 m³/s” upisan kao 1, a „12 345” kao 12. Takav protok je uvijek
// cijeli broj manji od NajveciKrivProtok. Protok se zamjenjuje ispravnim ili
// briše verzijom u knjizi, pa ispravak razmjenom stiže na sva računala.
// Vodostaj i ostala polja očitanja ostaju.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gocop/internal/models"
)

// NajveciKrivProtok: krivo pročitan protok je cijeli broj ispod ovoga (m³/s).
const NajveciKrivProtok = 20

// KrivProtok je preuzeto očitanje s krivo pročitanim protokom.
type KrivProtok struct {
	ID  string
	Kad time.Time // UTC
}

// ZamjenaProtoka je novi protok očitanja; Q nil briše protok.
type ZamjenaProtoka struct {
	ID       string
	Q        *float64
	Biljeska string
}

// KriviProtoci vraća preuzeta očitanja letve s podrijetla u razdoblju (od i
// do uključivo) čiji je protok cijeli broj manji od NajveciKrivProtok,
// redom vremena. Letva koje nema u registru je greška.
func (r *ReadingRepository) KriviProtoci(ctx context.Context, letva, podrijetlo string, od, do time.Time) ([]KrivProtok, error) {
	var stanica string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ?`, letva).Scan(&stanica)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("letve %q nema u registru", letva)
	}
	var rows *sql.Rows
	if err == nil {
		rows, err = r.db.QueryContext(ctx, `SELECT id, measured_at FROM readings
			WHERE station_id = ? AND source = ? AND origin = ? AND measured_at >= ? AND measured_at <= ?
				AND flow_m3s IS NOT NULL AND flow_m3s < ? AND flow_m3s = CAST(flow_m3s AS INTEGER)
			ORDER BY measured_at`, stanica, models.ReadingSourceImport, podrijetlo, od.UTC(), do.UTC(), NajveciKrivProtok)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KrivProtok
	for err == nil && rows.Next() {
		var k KrivProtok
		err = rows.Scan(&k.ID, &k.Kad)
		k.Kad = k.Kad.UTC()
		out = append(out, k)
	}
	return procitano(out, rows, err)
}

// ZamijeniProtoke upisuje nove protoke u jednoj transakciji, svaki s novom
// verzijom očitanja u njegovu kanalu. Zamjena dobiva metodu krivulje (protok
// službe preračunat iz vodostaja), a brisanje miče i metodu i bilješku.
func (r *ReadingRepository) ZamijeniProtoke(ctx context.Context, zamjene []ZamjenaProtoka, sada time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, z := range zamjene {
		if err := r.zamijeniProtok(ctx, tx, z, sada); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *ReadingRepository) zamijeniProtok(ctx context.Context, tx *sql.Tx, z ZamjenaProtoka, sada time.Time) error {
	rd, err := getReadingTx(ctx, tx, z.ID)
	if err == nil && rd == nil {
		err = fmt.Errorf("očitanja %s više nema", z.ID)
	}
	if err != nil {
		return err
	}
	rd.FlowM3s, rd.FlowMethod, rd.FlowNote = z.Q, models.FlowMethodKrivulja, z.Biljeska
	if z.Q == nil {
		rd.FlowMethod, rd.FlowNote = "", ""
	}
	// isti upis kao kod uklanjanja kvarova: očitanje i verzija u istoj transakciji
	return r.isprazniUTx(ctx, tx, *rd, sada)
}
