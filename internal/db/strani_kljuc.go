package db

import (
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// BezRoditelja javlja je li upis pao na stranom ključu: zapis na koji se
// oslanja u bazi ne postoji
func BezRoditelja(err error) bool {
	var g *sqlite.Error
	return errors.As(err, &g) && g.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}
