package main

import (
	"database/sql"

	"gocop/internal/peers"
	"gocop/internal/pretplate"
)

// postaviPretplate daje razmjeni goCOP-ove pretplate nad bazom računala i
// vraća ih za stranicu Pretplate. Bez njih razmjena ne zna vlastita pravila
// i tuđa pravila čita kao samo zajednički kanal.
func postaviPretplate(s *peers.Service, db *sql.DB) *pretplate.Tablica {
	t := pretplate.NovaTablica(db, s.PretplatePromijenjene)
	s.PostaviPretplate(t)
	return t
}
