package repository

// Opoziv je konačan i za dužnosti opozvane prije nadogradnje (apply_duznost_opoziv.go).
// Kad ovo računalo prvi put krene s tim pravilom, obnova površine zato ugasi dužnosti
// koje su nakon opoziva opet vrijedile, jer ih je vratila izmjena s drugog računala.
// Administrator mora vidjeti kome je dužnost prestala: osoba je možda s njom radila, a
// ako je treba, dodijeli joj novu. Popis je samo na ovom računalu. Isti se popis
// prije nadogradnje dobije iz kopije baze (DuznostiZaOpoziv), koja se samo čita.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// oznakaOpozvanih je ime pod kojim data_fixups pamti da je popis složen
const oznakaOpozvanih = "duznosti-opoziv-konacan"

// bezDuznosti stoji umjesto nove glavne dužnosti kad osobi nijedna nije ostala
const bezDuznosti = "nema više nijedne dužnosti"

// OpozvanaDuznost je dužnost koja je vrijedila iako je opozvana
type OpozvanaDuznost struct {
	ID       string
	Ime      string // osoba
	Duznost  string // naziv i mjesto
	Opozvano time.Time
	Glavna   string // nova glavna dužnost osobe; prazno kad se nije promijenila
	Kad      time.Time
}

// ObnoviDuznostiPrviPut je obnova površine (obnovi) pri pokretanju. Prvi put prije nje
// složi popis dužnosti koje će ugasiti i upiše ga; kasnije samo obnovi. Kad obnova
// javi grešku, popis se pri sljedećem pokretanju dopuni.
func ObnoviDuznostiPrviPut(ctx context.Context, db *sql.DB, obnovi func() error) ([]OpozvanaDuznost, error) {
	popis, prviPut, err := prviPopisOpozvanih(ctx, db)
	greska := obnovi()
	if err == nil && prviPut {
		err = zapisiOpozvane(ctx, db, popis, greska == nil)
	}
	return popis, errors.Join(greska, err)
}

// prviPopisOpozvanih je DuznostiZaOpoziv; false kad je popis na ovom računalu već složen
func prviPopisOpozvanih(ctx context.Context, db *sql.DB) ([]OpozvanaDuznost, bool, error) {
	var slozen int
	err := stvoriPopisPopravaka(ctx, db)
	if err == nil {
		err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM data_fixups WHERE name = ?`, oznakaOpozvanih).Scan(&slozen)
	}
	if err != nil || slozen > 0 {
		return nil, false, err
	}
	popis, err := DuznostiZaOpoziv(ctx, db)
	return popis, err == nil, err
}

// DuznostiZaOpoziv su dužnosti koje na površini sada vrijede, a po knjizi su opozvane,
// po osobi. Bazu samo čita.
func DuznostiZaOpoziv(ctx context.Context, db *sql.DB) ([]OpozvanaDuznost, error) {
	var out []OpozvanaDuznost
	err := uCitanju(ctx, db, func(tx *sql.Tx) error {
		osobe, err := idsOf(ctx, tx, `SELECT id FROM users ORDER BY full_name, id`)
		for i := 0; err == nil && i < len(osobe); i++ {
			var njezine []OpozvanaDuznost
			njezine, err = opozvaneOsobe(ctx, tx, osobe[i])
			out = append(out, njezine...)
		}
		return err
	})
	return out, err
}

// NitkoNakonOpoziva: kad prestanu vrijediti dužnosti s popisa, trajna prava globalnog
// administratora nema više nitko. Bazu samo čita.
func NitkoNakonOpoziva(ctx context.Context, db *sql.DB, popis []OpozvanaDuznost) (bool, error) {
	bez := map[string]bool{}
	for _, d := range popis {
		bez[d.ID] = true
	}
	ima := false
	err := uCitanju(ctx, db, func(tx *sql.Tx) (err error) {
		ima, err = imaAdministratoraBez(ctx, tx, bez)
		return err
	})
	return err == nil && !ima, err
}

// BrojVracenihDuznosti je koliko bi dužnosti koje su sada opozvane, a rok im nije
// prošao, po knjizi opet vrijedilo. Treba biti nula: pravilo o opozivu nikome ne daje
// dužnost. Bazu samo čita.
func BrojVracenihDuznosti(ctx context.Context, db *sql.DB) (int, error) {
	n := 0
	err := uCitanju(ctx, db, func(tx *sql.Tx) error {
		ids, err := idsOf(ctx, tx, `SELECT id FROM duties WHERE is_active = 0 AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)`)
		for i := 0; err == nil && i < len(ids); i++ {
			var s stanjePrava
			var mjerodavno bool
			s, mjerodavno, err = stanjeIzKnjige(ctx, tx, ogradePrava[EntityDuties], EntityDuties, ids[i])
			if mjerodavno && zivaPrava(s.prava) && !jeOpozvana(s.prava) {
				n++
			}
		}
		return err
	})
	return n, err
}

// uCitanju zove f u transakciji koja samo čita
func uCitanju(ctx context.Context, db *sql.DB, f func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return f(tx)
}

// opozvaneOsobe su dužnosti računa id koje vrijede, a po knjizi su opozvane
func opozvaneOsobe(ctx context.Context, tx *sql.Tx, id string) ([]OpozvanaDuznost, error) {
	osoba := models.User{}
	ids, err := idsOf(ctx, tx, `SELECT id FROM duties WHERE user_id = ? AND is_active = 1
		AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP) ORDER BY is_primary DESC, created_at, id`, id)
	opozivi := map[uuid.UUID]string{}
	for i := 0; err == nil && i < len(ids); i++ {
		var d models.Duty
		if d, err = getDutyTx(ctx, tx, ids[i]); err != nil {
			continue
		}
		osoba.Duties = append(osoba.Duties, d)
		var opoziv string
		if opoziv, err = opozivVazece(ctx, tx, ids[i]); opoziv != "" {
			opozivi[d.ID] = opoziv
		}
	}
	if err != nil || len(opozivi) == 0 {
		return nil, err
	}
	osoba.FullName, err = imeVlasnika(ctx, tx, id)
	return popisOsobe(osoba, opozivi, time.Now().UTC()), err
}

// opozivVazece je oznaka opoziva po kojem dužnost id, koja na površini vrijedi, više ne
// vrijedi; prazna kad ostaje
func opozivVazece(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityDuties], EntityDuties, id)
	if err != nil || mjerodavno {
		return s.opoziv, err
	}
	return opozivBezOdluka(ctx, tx, id)
}

// popisOsobe je popis opozvanih dužnosti osobe. Nova glavna dužnost piše uz onu koja je
// dotad bila glavna.
func popisOsobe(osoba models.User, opozivi map[uuid.UUID]string, kad time.Time) []OpozvanaDuznost {
	glavna := osoba.PrimaryDuty()
	var out []OpozvanaDuznost
	poslije := models.User{}
	for _, d := range osoba.Duties {
		opoziv, opozvana := opozivi[d.ID]
		if !opozvana {
			poslije.Duties = append(poslije.Duties, d)
			continue
		}
		opozvano, _ := ledger.VrijemeOznake(opoziv)
		out = append(out, OpozvanaDuznost{ID: d.ID.String(), Ime: osoba.FullName, Duznost: duznostIMjesto(d), Opozvano: opozvano, Kad: kad})
	}
	for i := range out {
		if glavna == nil || out[i].ID != glavna.ID.String() {
			continue
		}
		out[i].Glavna = bezDuznosti
		if nova := poslije.PrimaryDuty(); nova != nil {
			out[i].Glavna = duznostIMjesto(*nova)
		}
	}
	return out
}

// duznostIMjesto je naziv dužnosti s mjestom, npr. „Vodočuvar, sektor B, BP 16”
func duznostIMjesto(d models.Duty) string {
	naziv := d.Title
	if naziv == "" {
		naziv = d.Role.Label()
	}
	if d.SectorID != nil {
		naziv += ", sektor " + *d.SectorID
	}
	if d.AreaID != nil {
		naziv += fmt.Sprintf(", BP %d", *d.AreaID)
	}
	return naziv
}

// zapisiOpozvane upisuje popis za Održavanje baze; dovrseno: popis se više ne slaže
func zapisiOpozvane(ctx context.Context, db *sql.DB, popis []OpozvanaDuznost, dovrseno bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range popis {
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO opozvane_duznosti (id, ime, duznost, opozvano, glavna, kad) VALUES (?, ?, ?, ?, ?, ?)`,
				d.ID, d.Ime, d.Duznost, d.Opozvano, d.Glavna, d.Kad)
		}
	}
	if err == nil && dovrseno {
		_, err = tx.ExecContext(ctx, `INSERT INTO data_fixups (name, applied_at, changed) VALUES (?, ?, ?)`, oznakaOpozvanih, time.Now().UTC(), len(popis))
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// OpozvaneDuznosti je popis dužnosti koje je prvo pokretanje ugasilo, po osobi
func OpozvaneDuznosti(ctx context.Context, db *sql.DB) ([]OpozvanaDuznost, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, ime, duznost, opozvano, glavna, kad FROM opozvane_duznosti ORDER BY ime, opozvano, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpozvanaDuznost
	for err == nil && rows.Next() {
		var d OpozvanaDuznost
		err = rows.Scan(&d.ID, &d.Ime, &d.Duznost, &d.Opozvano, &d.Glavna, &d.Kad)
		out = append(out, d)
	}
	return out, errors.Join(err, rows.Err())
}
