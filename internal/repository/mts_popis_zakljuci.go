package repository

import (
	"context"
	"database/sql"
	"errors"

	"gocop/internal/models"
)

// Zakljucenje je ono o čemu ovisi zaključenje inventure: nacrt, cijeli
// katalog i knjižno stanje skladišta na dan inventure i sada
type Zakljucenje struct {
	Popis       *models.Popis
	Vrste       []models.VrstaSredstva
	NaDan, Sada []models.Stanje
}

// ZakljuciPopis zaključuje inventuru: uskladi iz pročitanog stanja slaže
// usklađenja, ili grešku kad se inventura ne smije zaključiti. Čitanje i upis
// idu u jednoj transakciji, pa se stanje između njih ne može promijeniti, a
// usklađenja ne mogu ostati upisana uz nacrt. Inventura koju je netko u
// međuvremenu zaključio ostaje kakva jest.
func (r *MtsRepository) ZakljuciPopis(ctx context.Context, id string, uskladi func(z *Zakljucenje) ([]models.Promet, error)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	z, err := procitajZakljucenje(ctx, tx, id)
	if err != nil || z.Popis.Zakljucen() {
		return err
	}
	redci, err := uskladi(z)
	if err != nil {
		return err
	}
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	if err := r.upisiPopis(ctx, tx, z.Popis); err != nil {
		return err
	}
	return tx.Commit()
}

// procitajZakljucenje čita nacrt, katalog i stanje u zadanoj transakciji
func procitajZakljucenje(ctx context.Context, tx *sql.Tx, id string) (*Zakljucenje, error) {
	z := &Zakljucenje{}
	var err error
	if z.Popis, err = scanPopis(tx.QueryRowContext(ctx, `SELECT `+popisColumns+popisFrom+` WHERE p.id = ?`, id)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("Inventura nije pronađena.")
		}
		return nil, err
	}
	if z.Vrste, err = listVrste(ctx, tx, true); err != nil {
		return nil, err
	}
	if z.NaDan, err = stanjeSkladista(ctx, tx, z.Popis.SkladisteID, "", &z.Popis.Dan); err != nil {
		return nil, err
	}
	z.Sada, err = stanjeSkladista(ctx, tx, z.Popis.SkladisteID, "", nil)
	return z, err
}
