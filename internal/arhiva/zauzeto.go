package arhiva

import (
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// JeZauzeta javlja da posao nije uspio samo zato što arhivu upravo drži
// drugi posao, pa ga vrijedi ponoviti. Drži je ili bravom (Zauzeto) ili
// upisom u bazu koji traje dulje nego što SQLite čeka: UgradiPaket u bazu
// piše i prije nego što uzme bravu.
func JeZauzeta(err error) bool {
	if z := (*Zauzeto)(nil); errors.As(err, &z) {
		return true
	}
	var s *sqlite.Error
	return errors.As(err, &s) && s.Code()&0xff == sqlite3.SQLITE_BUSY
}
