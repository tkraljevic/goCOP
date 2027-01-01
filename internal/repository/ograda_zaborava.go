package repository

// Ograda zaborava: javno očitanje obrisano iz ove baze jer ga drži arhiva
// (zaboravljena_javna) ne smije se vratiti, ni razmjenom ni ponovnim
// preuzimanjem ili uvozom. Razdoblja se drže u memoriji jer ih KeepVersion
// pita za svaku primljenu verziju očitanja.
//
// Granicu knjige ova ograda ne dira. Brisanje čuva najveću verziju svakog
// autora u svakom kanalu, kao prorjeđivanje (ledger.Prorijedi), pa druga
// računala obrisano ne šalju natrag. Ograda pokriva ono što ipak stigne:
// arhivu knjige, COP paket, obnovu površine i ručni uvoz.

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"time"

	"gocop/internal/models"
)

// zaborav su razdoblja po letvi i podrijetlu.
type zaborav map[string][]ZaboravljenoRazdoblje

var zaboravljenaJavna atomic.Pointer[zaborav]

func kljucZaborava(stationID, origin string) string { return stationID + "|" + origin }

// UcitajZaboravljeno čita sva zaboravljena razdoblja u memoriju. Zove se pri
// pokretanju, prije obnove površine i razmjene, i nakon svakog upisa.
func UcitajZaboravljeno(ctx context.Context, baza *sql.DB) error {
	rows, err := baza.QueryContext(ctx, `SELECT station_id, origin, od, do_ FROM zaboravljena_javna`)
	if err != nil {
		return err
	}
	defer rows.Close()
	z := zaborav{}
	for rows.Next() {
		var r ZaboravljenoRazdoblje
		if err := rows.Scan(&r.StationID, &r.Origin, &r.Od, &r.Do); err != nil {
			return err
		}
		k := kljucZaborava(r.StationID, r.Origin)
		z[k] = append(z[k], r)
	}
	err = rows.Err()
	if err == nil {
		zaboravljenaJavna.Store(z.zaPamcenje())
	}
	return err
}

// zaPamcenje je ono što se pamti: bez razdoblja ništa, pa primanje zbog
// ograde zaborava ne čita sadržaj očitanja.
func (z zaborav) zaPamcenje() *zaborav {
	if len(z) == 0 {
		return nil
	}
	return &z
}

// uZaboravu javlja pada li očitanje u razdoblje u kojem su javna očitanja
// njegove letve i podrijetla obrisana. Ručno očitanje i očitanje drugog
// podrijetla nikad ne padaju.
func uZaboravu(stationID, origin, source string, kad time.Time) bool {
	z := zaboravljenaJavna.Load()
	if z == nil || source != models.ReadingSourceImport {
		return false
	}
	for _, r := range (*z)[kljucZaborava(stationID, origin)] {
		if !kad.Before(r.Od) && kad.Before(r.Do) {
			return true
		}
	}
	return false
}

// ImaZaboravljenih javlja ima li letva ijedno razdoblje zaborava koje siječe
// [od, do], bilo kojeg podrijetla. Čita ogradu u memoriji, bez upita bazi.
func ImaZaboravljenih(stationID string, od, do time.Time) bool {
	z := zaboravljenaJavna.Load()
	if z == nil {
		return false
	}
	for _, razdoblja := range *z {
		for _, r := range razdoblja {
			if r.StationID == stationID && r.Do.After(od) && !r.Od.After(do) {
				return true
			}
		}
	}
	return false
}

// tragCovjeka javlja nosi li očitanje trag čovjeka: bilješku, tvrdnju ili
// kakvoću različitu od izmjerenog. Takvo očitanje ne briše ni brisanje
// (kandidatiZaborava). Ono ne briše ni očitanje kojem je čovjek promijenio
// vodostaj, a to se ovdje ne vidi: piše u odbacena_ocitanja, ne u verziji
// očitanja.
func tragCovjeka(rd models.Reading) bool {
	return rd.Note != "" || rd.VrstaBiljeske != "" || !rd.IsMeasured()
}

// tragCovjekaSQL je tragCovjeka kao izraz nad retkom očitanja
var tragCovjekaSQL = `(note <> '' OR vrsta_biljeske <> '' OR quality NOT IN (` + popisSQL(models.PouzdaneKvalitete) + `))`

// presijeciZaborav makne trenutak očitanja vraćenog na površinu iz
// razdoblja zaborava, u bazi u istoj transakciji i u ogradi u memoriji.
// Tako prolaze i sljedeće verzije tog očitanja, i one bez bilješke.
// Razdoblja su lokalna i ne idu u razmjenu.
//
// Ograda u memoriji presiječe se odmah. Ako se transakcija poništi, ograda
// do sljedećeg učitavanja propušta samo taj jedan trenutak, a njegova
// verzija ionako prolazi jer nosi trag čovjeka.
func presijeciZaborav(ctx context.Context, tx *sql.Tx, rd models.Reading) error {
	if !uZaboravu(rd.StationID, rd.Origin, rd.Source, rd.MeasuredAt) {
		return nil
	}
	kad := rd.MeasuredAt.UTC()
	rows, err := tx.QueryContext(ctx, `SELECT od, do_ FROM zaboravljena_javna
		WHERE station_id = ? AND origin = ? AND od <= ? AND do_ > ?`, rd.StationID, rd.Origin, kad, kad)
	var stara []ZaboravljenoRazdoblje
	err = zaRedove(rows, err, func() error {
		z := ZaboravljenoRazdoblje{StationID: rd.StationID, Origin: rd.Origin}
		stara = append(stara, z)
		return rows.Scan(&stara[len(stara)-1].Od, &stara[len(stara)-1].Do)
	})
	if err != nil {
		return fmt.Errorf("presijecanje razdoblja zaborava: %w", err)
	}
	type upit struct {
		sql  string
		args []any
	}
	upiti := make([]upit, 0, 2*len(stara)+1)
	for _, z := range stara {
		upiti = append(upiti, upit{`DELETE FROM zaboravljena_javna WHERE station_id = ? AND origin = ? AND od = ?`,
			[]any{z.StationID, z.Origin, z.Od}})
	}
	for _, z := range izrezi(stara, kad) {
		upiti = append(upiti, upit{`INSERT INTO zaboravljena_javna (station_id, origin, od, do_) VALUES (?, ?, ?, ?)`,
			[]any{z.StationID, z.Origin, z.Od, z.Do}})
	}
	for _, u := range upiti {
		if _, err := tx.ExecContext(ctx, u.sql, u.args...); err != nil {
			return fmt.Errorf("presijecanje razdoblja zaborava: %w", err)
		}
	}
	izreziUMemoriji(rd.StationID, rd.Origin, kad)
	return nil
}

// izrezi vraća razdoblja bez sekunde [kad, kad+1s): razdoblje koje je
// sadrži podijeli se na dio prije i dio poslije.
func izrezi(razdoblja []ZaboravljenoRazdoblje, kad time.Time) []ZaboravljenoRazdoblje {
	out := make([]ZaboravljenoRazdoblje, 0, len(razdoblja)+1)
	kraj := kad.Add(time.Second)
	for _, z := range razdoblja {
		if kad.Before(z.Od) || !kad.Before(z.Do) {
			out = append(out, z)
			continue
		}
		if z.Od.Before(kad) {
			out = append(out, ZaboravljenoRazdoblje{StationID: z.StationID, Origin: z.Origin, Od: z.Od, Do: kad})
		}
		if kraj.Before(z.Do) {
			out = append(out, ZaboravljenoRazdoblje{StationID: z.StationID, Origin: z.Origin, Od: kraj, Do: z.Do})
		}
	}
	return out
}

// izreziUMemoriji presiječe razdoblja letve i podrijetla u ogradi u
// memoriji; ostale letve ostaju iste.
func izreziUMemoriji(stationID, origin string, kad time.Time) {
	k := kljucZaborava(stationID, origin)
	for {
		staro := zaboravljenaJavna.Load()
		if staro == nil {
			return
		}
		novo := make(zaborav, len(*staro))
		for kk, r := range *staro {
			novo[kk] = r
		}
		if r := izrezi((*staro)[k], kad); len(r) > 0 {
			novo[k] = r
		} else {
			delete(novo, k)
		}
		if zaboravljenaJavna.CompareAndSwap(staro, novo.zaPamcenje()) {
			return
		}
	}
}
