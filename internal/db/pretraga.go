package db

import (
	"database/sql/driver"
	"strings"

	"modernc.org/sqlite"
)

// init prijavljuje SQL funkciju mala_slova za svaku novu SQLite vezu u
// procesu (otvorenu preko OpenDB, BazaIzPredloska ili izravno sql.Open).
// Zove se samo u upitima, nikad u shemi (indeks, pogled, okidač), jer
// datoteku baze otvaraju i drugi programi.
func init() {
	if err := sqlite.RegisterDeterministicScalarFunction("mala_slova", 1, malaSlovaSQL); err != nil {
		panic("prijava funkcije mala_slova u sqlite: " + err.Error())
	}
}

func malaSlovaSQL(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	if len(args) == 0 || args[0] == nil {
		return nil, nil
	}
	switch v := args[0].(type) {
	case string:
		return strings.ToLower(v), nil
	case []byte:
		return strings.ToLower(string(v)), nil
	default:
		return v, nil
	}
}
