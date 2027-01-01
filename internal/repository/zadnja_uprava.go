package repository

// Netko uvijek mora stalno imati prava globalnog administratora: bez njega ta prava
// više nitko ne može dodijeliti (Odluke (1. 1. 2027.), 4). Provjera je jedna za sve
// izmjene koje ih mogu oduzeti: izmjenu i brisanje računa, izmjenu i opoziv dužnosti,
// odlazak iz službe i potvrdu promjene s drugog računala. Gleda stanje poslije izmjene,
// u istoj transakciji. Opoziv koji je računalo s ključem mreže već potpisalo ne odbija
// se, jer bi se računala razišla; tada NemaStalneUprave daje upozorenje.

import (
	"context"
	"database/sql"
	"errors"
)

// Što se nije dogodilo jer bi izmjena oduzela zadnja stalna prava; početak poruke
const (
	duznostNijeOpozvana    = "Dužnost nije opozvana"
	duznostNijeIzmijenjena = "Dužnost nije promijenjena"
	oznakaNijeSkinuta      = "Oznaka nije skinuta"
	racunNijeIskljucen     = "Račun nije isključen"
	racunNijeObrisan       = "Račun nije obrisan"
	odlazakNijeUpisan      = "Odlazak iz službe nije upisan"
)

// zadnjaUprava je ErrZadnjiAdministrator za izmjenu s ovog računala, s porukom koja
// kaže što se nije dogodilo i što učiniti
type zadnjaUprava string

func (z zadnjaUprava) Error() string {
	return string(z) + ": nitko drugi nema trajna prava globalnog administratora. Najprije ih dodijeli još nekome."
}

func (z zadnjaUprava) Is(target error) bool { return target == ErrZadnjiAdministrator }

// ostajeUprava izvede izmjenu i vrati ErrZadnjiAdministrator kad poslije nje stalnu
// upravu više nema nitko, a prije nje je netko imao. Gdje je ni prije nije bilo, izmjena
// prolazi.
func ostajeUprava(ctx context.Context, tx *sql.Tx, izmijeni func() error) error {
	prije, err := imaAdministratora(ctx, tx)
	if err == nil {
		err = izmijeni()
	}
	if err == nil && prije {
		err = ostajeAdministrator(ctx, tx)
	}
	return err
}

// uzUpravu izvede izmjenu u transakciji tx i potvrdi je; kad bi oduzela zadnja stalna
// prava, ne upiše se ništa, a poruka počinje s nije
func uzUpravu(ctx context.Context, tx *sql.Tx, nije string, izmijeni func() error) error {
	err := ostajeUprava(ctx, tx, izmijeni)
	if errors.Is(err, ErrZadnjiAdministrator) {
		return zadnjaUprava(nije)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// NemaStalneUprave: na ovom računalu ima uključenih računa, a nijedan nema stalna prava
// globalnog administratora. Računalo na koje računi još nisu stigli ne broji se.
func NemaStalneUprave(ctx context.Context, db *sql.DB) (bool, error) {
	racuna, ima := 0, false
	err := uCitanju(ctx, db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_active = 1`).Scan(&racuna)
		if err == nil {
			ima, err = imaAdministratora(ctx, tx)
		}
		return err
	})
	return err == nil && racuna > 0 && !ima, err
}
