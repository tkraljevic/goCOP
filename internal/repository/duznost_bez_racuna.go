package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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
