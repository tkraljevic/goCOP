package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var tehnickeGreskeBaze = []error{
	sql.ErrConnDone,
	sql.ErrTxDone,
	sql.ErrNoRows,
	driver.ErrBadConn,
	context.DeadlineExceeded,
	context.Canceled,
}

var tehnickiTekstBaze = []string{
	"sql: ",
	"SQL logic error",
	"database is locked",
}

// JeZauzetaBaza javlja da upis ili čitanje nije uspjelo jer je baza
// trenutačno zauzeta (SQLITE_BUSY ili „database is locked”).
func JeZauzetaBaza(err error) bool {
	if err == nil {
		return false
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code()&0xff == sqlite3.SQLITE_BUSY
	}
	return strings.Contains(err.Error(), "database is locked")
}

// JeTehnickaGreskaBaze javlja je li greška tehnički kvar baze ili upita
// (SQLite, zatvorena baza, istek vremena), a ne naša poruka za korisnika.
func JeTehnickaGreskaBaze(err error) bool {
	if err == nil {
		return false
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		return true
	}
	for _, g := range tehnickeGreskeBaze {
		if errors.Is(err, g) {
			return true
		}
	}
	return sadrziTehnickiTekst(err.Error())
}

func sadrziTehnickiTekst(s string) bool {
	for _, t := range tehnickiTekstBaze {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}
