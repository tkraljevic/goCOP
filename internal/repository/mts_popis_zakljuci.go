package repository

import (
	"context"
	"database/sql"
	"errors"

	"gocop/internal/models"
)

// Zakljucenje je ono o čemu ovisi zaključenje inventure: nacrt, cijeli
// katalog i knjižno stanje skladišta na dan inventure i sada, bez njezinih
// usklađenja
type Zakljucenje struct {
	Popis       *models.Popis
	Vrste       []models.VrstaSredstva
	NaDan, Sada []models.Stanje
	// Upisana su usklađenja koja ova inventura već ima, iako je nacrt: drugo
	// računalo ju je zaključilo, a nacrt je spremljen poslije toga. U stanju ih
	// nema (StanjeZaPopis), a novo zaključenje ih zamjenjuje.
	Upisana []models.Promet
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
	nova := map[string]bool{}
	for i := range redci {
		redci[i].ID = models.IDUskladjenja(z.Popis.ID, redci[i].VrstaID, redci[i].Oblik)
		nova[redci[i].ID] = true
	}
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	if err := r.arhivirajRetke(ctx, tx, bezUskladjenja(z.Popis, z.Upisana, nova)); err != nil {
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
	if z.NaDan, err = stanjeSkladista(ctx, tx, z.Popis.SkladisteID, "", &z.Popis.Dan, id); err != nil {
		return nil, err
	}
	if z.Sada, err = stanjeSkladista(ctx, tx, z.Popis.SkladisteID, "", nil, id); err != nil {
		return nil, err
	}
	z.Upisana, err = uskladjenjaPopisa(ctx, tx, id)
	return z, err
}

// bezUskladjenja su redci koje inventura više nema, za brisanje: upisana
// usklađenja kojih među novima nema i stavke bez razlike. Stavka se briše i kad
// usklađenja ovdje nikad nije imala, jer ga je drugo računalo moglo upisati po
// drukčijem broju, pa bi poslije razmjene ostalo uz ovu inventuru. Uz stavku
// bez oblika briše se i usklađenje za napunjeno, jer drugo računalo istu vrstu
// može već voditi prazno i napunjeno.
func bezUskladjenja(p *models.Popis, upisana []models.Promet, nova map[string]bool) []models.Promet {
	var out []models.Promet
	vidjeno := map[string]bool{}
	dodaj := func(x models.Promet) {
		if !nova[x.ID] && !vidjeno[x.ID] {
			vidjeno[x.ID] = true
			out = append(out, x)
		}
	}
	for _, x := range upisana {
		dodaj(x)
	}
	for _, st := range p.Stavke {
		dodaj(redakBrisanjaUskladjenja(p, st.VrstaID, st.Oblik))
		if st.Oblik == models.OblikOsnovni {
			dodaj(redakBrisanjaUskladjenja(p, st.VrstaID, models.OblikPunjeno))
		}
	}
	return out
}

func redakBrisanjaUskladjenja(p *models.Popis, vrstaID, oblik string) models.Promet {
	return models.Promet{ID: models.IDUskladjenja(p.ID, vrstaID, oblik), Datum: p.Dan, VrstaID: vrstaID, Oblik: oblik,
		Vrsta: models.PrometPopis, Sektor: p.Sektor, SkladisteID: p.SkladisteID, PopisID: p.ID}
}
