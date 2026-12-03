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
