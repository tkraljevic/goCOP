package ledger

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

var errPrekidRedova = errors.New("prekid čitanja na pola")

// prekidKonektor omata SQLite vezu tako da upit koji sadrži dio nakon prvog
// retka prekine čitanje greškom (driver.Rows.Next -> rows.Err).
type prekidKonektor struct {
	drv driver.Driver
	dsn string
	dio string
}

func (k prekidKonektor) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := k.drv.Open(k.dsn)
	if err != nil {
		return nil, err
	}
	return &prekidVeza{Conn: c, dio: k.dio}, nil
}

func (k prekidKonektor) Driver() driver.Driver { return k.drv }

type prekidVeza struct {
	driver.Conn
	dio string
}

func (v *prekidVeza) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := v.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	rows, err := qc.QueryContext(ctx, query, args)
	if err != nil || !strings.Contains(query, v.dio) {
		return rows, err
	}
	return &prekidRedovi{Rows: rows}, nil
}

type prekidRedovi struct {
	driver.Rows
	procitano int
}

func (r *prekidRedovi) Next(dest []driver.Value) error {
	if r.procitano >= 1 {
		return errPrekidRedova
	}
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	r.procitano++
	return nil
}

// TestUcitajNovostiStajeKodPrekidaCitanja provjerava da UcitajNovosti vraća
// grešku i ne bilježi nepotpun broj zapisa kad čitanje redova pukne na pola.
func TestUcitajNovostiStajeKodPrekidaCitanja(t *testing.T) {
	ctx := context.Background()

	otvoriSKvarom := func(t *testing.T, dio string) (*sql.DB, *sql.DB) {
		t.Helper()
		dsn := filepath.Join(t.TempDir(), "k.db")
		pravi, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pravi.Close() })
		if _, err := pravi.Exec(Schema); err != nil {
			t.Fatal(err)
		}
		kvarDB := sql.OpenDB(prekidKonektor{drv: pravi.Driver(), dsn: dsn, dio: dio})
		t.Cleanup(func() { kvarDB.Close() })
		return pravi, kvarDB
	}

	t.Run("prekid čitanja novijih shema", func(t *testing.T) {
		pravi, kvarDB := otvoriSKvarom(t, "WHERE schema_version > 1")
		rec := New(pravi, "cvor-a")
		novijaVerzija(t, rec, "readings", "r-1", `{"cm":1}`, 2)
		novijaVerzija(t, rec, "z-nepoznati", "n-1", `{"a":1}`, 2)

		rec2 := New(kvarDB, "cvor-a")
		err := rec2.UcitajNovosti(ctx)
		if !errors.Is(err, errPrekidRedova) {
			t.Fatalf("UcitajNovosti err = %v, očekivano %v (novosti=%v)", err, errPrekidRedova, rec2.Novosti())
		}
		if len(rec2.Novosti()) != 0 {
			t.Fatalf("zabilježene su nepotpune novosti: %v", rec2.Novosti())
		}
	})

	t.Run("prekid čitanja nepoznatih entiteta", func(t *testing.T) {
		pravi, kvarDB := otvoriSKvarom(t, "GROUP BY entity")
		rec := New(pravi, "cvor-a")
		novijaVerzija(t, rec, "a-nepoznati", "a-1", `{"a":1}`, 1)
		novijaVerzija(t, rec, "z-nepoznati", "z-1", `{"a":1}`, 1)

		rec2 := New(kvarDB, "cvor-a")
		err := rec2.UcitajNovosti(ctx)
		if !errors.Is(err, errPrekidRedova) {
			t.Fatalf("UcitajNovosti err = %v, očekivano %v (novosti=%v)", err, errPrekidRedova, rec2.Novosti())
		}
		if len(rec2.Novosti()) != 0 {
			t.Fatalf("zabilježene su nepotpune novosti: %v", rec2.Novosti())
		}
	})

	t.Run("greške upita u pomoćnim čitačima", func(t *testing.T) {
		db := openTestDB(t)
		db.Close()
		if _, err := citajNovijeSheme(ctx, db); err == nil {
			t.Error("citajNovijeSheme na zatvorenoj bazi: očekivana greška")
		}
		if _, err := citajNepoznateEntitete(ctx, db); err == nil {
			t.Error("citajNepoznateEntitete na zatvorenoj bazi: očekivana greška")
		}
	})
}
