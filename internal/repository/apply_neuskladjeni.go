package repository

// Računi koji se nisu dali uskladiti s odlukama: uprava im je istekla, ili ih se ne da
// ni pročitati (UskladiIstekleUprave, PotpisiStanjePrava).
// Promjena koja na takvom računu čeka odluku prošla bi bez nje čim se on ponovno
// izračuna iz knjige. Obnova i primjena ga zato preskaču (BezNeuskladjenih): na
// površini ostaje kakav je bio, promjena i dalje čeka, a ostali računi rade dalje.
// Preskočen račun čeka među nedovršenima, za prvu primjenu poslije usklađivanja.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"gocop/internal/ledger"
)

// NeuskladjenRacun je račun koji se nije dao uskladiti
type NeuskladjenRacun struct {
	ID, Ime string
	Razlog  error
}

// NeuskladjeniRacuni je greška usklađivanja kad se neki računi nisu dali uskladiti, a
// sve ostalo je napravljeno i spremljeno
type NeuskladjeniRacuni struct{ Racuni []NeuskladjenRacun }

func (n *NeuskladjeniRacuni) Error() string {
	var opisi []string
	for _, r := range n.Racuni {
		opisi = append(opisi, r.Ime+": "+r.Razlog.Error())
	}
	return "nisu usklađeni računi: " + strings.Join(opisi, "; ")
}

// dodaj dodaje račun r, kad ga ima i kad već nije na popisu
func (n *NeuskladjeniRacuni) dodaj(r *NeuskladjenRacun) {
	if r != nil && !slices.ContainsFunc(n.Racuni, func(x NeuskladjenRacun) bool { return x.ID == r.ID }) {
		n.Racuni = append(n.Racuni, *r)
	}
}

// greska je n, a kad na popisu nema nijednog računa, nil
func (n *NeuskladjeniRacuni) greska() error {
	if len(n.Racuni) == 0 {
		return nil
	}
	return n
}

// Imena su imena računa, za poruku korisniku
func (n *NeuskladjeniRacuni) Imena() []string {
	var out []string
	for _, r := range n.Racuni {
		out = append(out, r.Ime)
	}
	return out
}

// preskoceniRacuni su u kontekstu računi koje obnova i primjena preskaču
type preskoceniRacuni struct {
	svi    bool
	oznake []string
}

type kljucPreskocenih struct{}

// BezNeuskladjenih je kontekst uz koji obnova i primjena preskaču račune koje
// usklađivanje s ishodom err nije uskladilo. Uz NeuskladjeniRacuni to su oni koje
// greška nabraja, a uz svaku drugu grešku svi, jer se ne zna koji bi od njih bez
// odluke dobio prava.
func BezNeuskladjenih(ctx context.Context, err error) context.Context {
	if err == nil {
		return ctx
	}
	p := preskoceniRacuni{svi: true}
	if n := (*NeuskladjeniRacuni)(nil); errors.As(err, &n) {
		p.svi = false
		for _, r := range n.Racuni {
			p.oznake = append(p.oznake, r.ID)
		}
	}
	return context.WithValue(ctx, kljucPreskocenih{}, p)
}

// preskoceno: zapis je račun koji se uz ovaj kontekst preskače
func preskoceno(ctx context.Context, entitet, id string) bool {
	p, _ := ctx.Value(kljucPreskocenih{}).(preskoceniRacuni)
	return entitet == EntityUsers && (p.svi || slices.Contains(p.oznake, id))
}

// brojPreskocenih je koliko je među verzijama onih računa koji se preskaču
func brojPreskocenih(ctx context.Context, verzije []ledger.Version) int {
	n := 0
	for _, v := range verzije {
		if preskoceno(ctx, v.Entity, v.EntityID) {
			n++
		}
	}
	return n
}

// bezPreskocenih su zapisi (entitet, oznaka) bez računa koji se preskaču
func bezPreskocenih(ctx context.Context, zapisi [][2]string) [][2]string {
	return slices.DeleteFunc(zapisi, func(z [2]string) bool { return preskoceno(ctx, z[0], z[1]) })
}

// odvojiPreskoceno dijeli ishod potpisivanja na ono što je samo preskočeno, a ostalo
// vrijedi (ErrSatOdluke i NeuskladjeniRacuni), i na grešku koja zaustavlja sve
func odvojiPreskoceno(err error) (samo, greska error) {
	n := (*NeuskladjeniRacuni)(nil)
	if errors.Is(err, ErrSatOdluke) || errors.As(err, &n) {
		return err, nil
	}
	return nil, err
}

// uskladiOdvojeno zove uskladi za račun id u vlastitom savepointu. Kad se račun ne da
// uskladiti, sve njegovo se vrati i razlog se javi kao NeuskladjenRacun, a greška same
// baze (greskaBaze) vraća se kao err.
func uskladiOdvojeno(ctx context.Context, tx *sql.Tx, id string, uskladi func() error) (*NeuskladjenRacun, error) {
	var razlog error
	err := uSavepointu(ctx, tx, uskladi, func(e error) { razlog = e })
	if err != nil || razlog == nil {
		return nil, err
	}
	if greskaBaze(ctx, razlog) {
		return nil, razlog
	}
	return &NeuskladjenRacun{ID: id, Ime: imeZaPopis(ctx, tx, id), Razlog: razlog}, nil
}

// imeZaPopis je ime računa s površine, a kad ga ondje nema, ono s popisa promjena koje
// čekaju. Kad se ni ono ne da pročitati, ostaje oznaka: zbog imena se ne staje.
func imeZaPopis(ctx context.Context, tx *sql.Tx, id string) string {
	var ime string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT iif(full_name = '', username, full_name || ' (' || username || ')') FROM users WHERE id = ?1),
		(SELECT racun FROM prava_na_potvrdi WHERE entity = ?2 AND entity_id = ?1 ORDER BY version_id DESC LIMIT 1), ?1)`,
		id, EntityUsers).Scan(&ime); err != nil {
		return id
	}
	return ime
}

// greskaBaze: greška nije do zapisa, nego do baze ili prekida, pa nema smisla
// nastaviti s ostalima. Do zapisa je ono što baza odbije zbog njegova sadržaja.
func greskaBaze(ctx context.Context, err error) bool {
	if s := (*sqlite.Error)(nil); errors.As(err, &s) {
		osnovni := s.Code() & 0xff
		return osnovni != sqlite3.SQLITE_CONSTRAINT && osnovni != sqlite3.SQLITE_MISMATCH
	}
	prekid := []error{sql.ErrTxDone, sql.ErrConnDone, driver.ErrBadConn}
	return ctx.Err() != nil || slices.ContainsFunc(prekid, func(p error) bool { return errors.Is(err, p) })
}
