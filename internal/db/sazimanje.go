package db

// Sažimanje baze (plan optimizacije diska, korak 7). SQLite prostor
// obrisanih redaka ne vraća sam: datoteka ostaje iste veličine, a prazne
// stranice čekaju nove zapise. Kad je praznog dosta, VACUUM prepiše bazu
// bez njih.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	// NajmanjaZaSazimanje: manju bazu ne vrijedi sažimati
	NajmanjaZaSazimanje int64 = 100 << 20
	// UdioPraznog: baza se sažme kad je prazno barem toliko nje
	UdioPraznog = 0.25
)

// Zauzece je veličina baze i koliko je u njoj praznih stranica, u bajtovima
type Zauzece struct {
	Ukupno, Prazno int64
}

// ZauzeceBaze čita veličinu baze i praznog u njoj
func ZauzeceBaze(ctx context.Context, baza *sql.DB) (Zauzece, error) {
	var z Zauzece
	err := baza.QueryRowContext(ctx, `SELECT c.page_count * s.page_size, f.freelist_count * s.page_size
		FROM pragma_page_count() c, pragma_page_size() s, pragma_freelist_count() f`).Scan(&z.Ukupno, &z.Prazno)
	if err != nil {
		return Zauzece{}, fmt.Errorf("zauzeće baze: %w", err)
	}
	return z, nil
}

// TrebaSazeti: baza je dovoljno velika i dovoljno prazna
func (z Zauzece) TrebaSazeti() bool {
	return z.Ukupno >= NajmanjaZaSazimanje && float64(z.Prazno) >= UdioPraznog*float64(z.Ukupno)
}

// PotrebnoMjesta je koliko slobodnog diska sažimanje privremeno treba:
// VACUUM piše novu bazu u privremenu datoteku i zatim kroz dnevnik (-wal)
// u pravu, pa dvaput onoliko koliko je u bazi podataka
func (z Zauzece) PotrebnoMjesta() uint64 {
	return uint64(2 * max(z.Ukupno-z.Prazno, 0))
}

// ErrDnevnikNijeSkracen: baza je sažeta, ali dnevnik (-wal) nije skraćen
// jer je bazu u tom trenutku netko čitao. Dnevnik je tada velik otprilike
// koliko i baza, jer VACUUM cijelu novu bazu piše kroz njega.
var ErrDnevnikNijeSkracen = errors.New("WAL nije skraćen, baza je bila zauzeta")

// Sazmi prepiše bazu bez praznih stranica i isprazni dnevnik, da se
// datoteka stvarno smanji. Dok traje, upis u bazu čeka. Kad je baza sažeta,
// a dnevnik nije skraćen, vraća ErrDnevnikNijeSkracen. Pragma tada ne javlja
// grešku nego samo oznaku u retku koji vraća.
func Sazmi(ctx context.Context, baza *sql.DB) error {
	if _, err := baza.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("sažimanje baze: %w", err)
	}
	var zauzeta, stranica, prepisano int
	if err := baza.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&zauzeta, &stranica, &prepisano); err != nil {
		return fmt.Errorf("sažimanje baze, dnevnik: %w", err)
	}
	if zauzeta != 0 {
		return ErrDnevnikNijeSkracen
	}
	return nil
}
