package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// ErrDuznostBezRacuna: dužnost ne može na površinu jer na njoj nema računa
var ErrDuznostBezRacuna = errors.New("računa kojem ova dužnost pripada na ovom računalu nema, jer je obrisan ili još nije stigao razmjenom")

// bezRacuna zamjenjuje grešku upisa dužnosti s ErrDuznostBezRacuna kad
// računa userID nema na površini; ostale greške idu dalje. Baza sama kaže
// samo da oslonca nema.
func bezRacuna(ctx context.Context, tx *sql.Tx, userID string, greska error) error {
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)`, userID).Scan(&ima); err != nil || ima {
		return greska
	}
	return ErrDuznostBezRacuna
}

// potvrdaBezRacuna je bezRacuna za potvrdu primljene verzije v: kaže i što
// administrator može
func potvrdaBezRacuna(ctx context.Context, tx *sql.Tx, v ledger.Version, greska error) error {
	var d models.Duty
	if greska == nil || v.Entity != EntityDuties || json.Unmarshal(v.Payload, &d) != nil {
		return greska
	}
	greska = bezRacuna(ctx, tx, d.UserID.String(), greska)
	if errors.Is(greska, ErrDuznostBezRacuna) {
		greska = fmt.Errorf("%w. Dok ga nema, promjenu možeš samo odbiti", greska)
	}
	return greska
}

// obnoviUzRacun je obnoviZapis pri potpisu stanja prava, koji preskače dužnost
// bez računa: jedna takva ne smije zaustaviti potpis ostalih. Ona ide među
// nedovršene i dolazi na površinu kad račun stigne, a dotle je na stranici
// (DuznostiBezRacuna). Ostale greške idu dalje.
func obnoviUzRacun(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	var greska error
	err := uSavepointu(ctx, tx, func() error { return obnoviZapis(ctx, tx, entitet, id) }, func(e error) { greska = e })
	if err != nil || greska == nil || entitet != EntityDuties {
		return errors.Join(greska, err)
	}
	if d, err := duznostBezRacuna(ctx, tx, id); err != nil || d == nil {
		return greska
	}
	log.Printf("razmjena: dužnost %.80q preskočena je pri potpisu stanja prava, jer nema računa kojem pripada ili računa koji ju je dodijelio", id)
	cekaOslonac(ledger.Version{Entity: entitet, EntityID: id})
	return nil
}

// duznostBezRacuna je dužnost koja po potpisanim odlukama vrijedi, a na
// površinu ne može jer na njoj nema računa kojem pripada ili računa koji ju je
// dodijelio; nil kad to nije tako. Dužnost obrisanog računa ne vrijedi, a ona
// čiji račun čeka potvrdu dolazi s njim, pa se ne broje.
func duznostBezRacuna(ctx context.Context, tx *sql.Tx, id string) (*models.Duty, error) {
	o := ogradePrava[EntityDuties]
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, o, EntityDuties, id)
	if err != nil || !mjerodavno {
		return nil, err
	}
	v, ide, err := naPovrsiniPoStanju(ctx, tx, o, EntityDuties, id, s)
	var d models.Duty
	if err != nil || !ide || json.Unmarshal(v.Payload, &d) != nil {
		return nil, err
	}
	if nema, err := nemaRacuna(ctx, tx, d); err != nil || !nema {
		return nil, err
	}
	return &d, nil
}

// nemaRacuna: na površini nema računa kojem dužnost pripada ili računa koji ju
// je dodijelio, a nije obrisan
func nemaRacuna(ctx context.Context, tx *sql.Tx, d models.Duty) (bool, error) {
	obrisan, err := zapisObrisan(ctx, tx, EntityUsers, d.UserID.String())
	if err != nil || obrisan {
		return false, err
	}
	dodijelio, err := dodjelitelj(ctx, tx, d)
	if err != nil {
		return false, err
	}
	var nema bool
	err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users WHERE id = ?1) OR ?2 IS NOT NULL AND NOT EXISTS (SELECT 1 FROM users WHERE id = ?2)`,
		d.UserID.String(), dodijelio).Scan(&nema)
	return nema, err
}

// DuznostiBezRacuna su, na računalu s ključem mreže, dužnosti koje je potpis
// stanja prava preskočio jer ovdje nema njihova računa (duznostBezRacuna):
// naziv i dan dodjele. Prazno kad takvih nema i na računalu bez ključa mreže.
func DuznostiBezRacuna(ctx context.Context, baza *sql.DB, potpis PotpisMreze) ([]string, error) {
	if !drziKljuc(potpis) {
		return nil, nil
	}
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, err := duznostiSNepoznatimRacunom(ctx, tx)
	var out []string
	for _, id := range ids {
		var d *models.Duty
		if err == nil {
			d, err = duznostBezRacuna(ctx, tx, id)
		}
		if d != nil {
			out = append(out, nazivDuznosti(*d))
		}
	}
	slices.Sort(out)
	return out, err
}

// duznostiSNepoznatimRacunom su dužnosti iz knjige kojih na površini nema, a u
// nekoj verziji navode račun kojeg na površini nema
func duznostiSNepoznatimRacunom(ctx context.Context, tx *sql.Tx) ([]string, error) {
	var out []string
	err := citajRedove(ctx, tx, `SELECT DISTINCT entity_id FROM record_versions
		WHERE entity = ? AND entity_id NOT IN (SELECT id FROM duties)
			AND CASE WHEN json_valid(payload) THEN json_extract(payload, '$.user_id') NOT IN (SELECT id FROM users)
				OR json_extract(payload, '$.assigned_by') NOT IN (SELECT id FROM users) END`,
		[]any{EntityDuties}, func(rows *sql.Rows) error {
			var id string
			err := rows.Scan(&id)
			out = append(out, id)
			return err
		})
	return out, err
}

// nazivDuznosti je dužnost za stranicu: naziv, ili uloga kad naziva nema, i
// dan dodjele
func nazivDuznosti(d models.Duty) string {
	naziv := d.Title
	if naziv == "" {
		naziv = d.Role.Label()
	}
	return naziv + ", dodijeljena " + d.CreatedAt.In(models.Zagreb).Format("2. 1. 2006.")
}
