package main

import (
	"context"
	"database/sql"
	"log"

	"gocop/internal/repository"
)

const porukaBezUprave = "Nitko nema trajna prava globalnog administratora, pa ih nitko ne može ni dodijeliti. Odmah se javi administratoru programa."

// upozorenjeUprave je upozorenje pločice razmjene kad stalnih prava globalnog
// administratora više nema nitko. Program takvu izmjenu odbija, ali opoziv koji je
// računalo s ključem mreže već potpisalo vrijedi na svim računalima. Greška čitanja ide
// samo u dnevnik.
func upozorenjeUprave(ctx context.Context, baza *sql.DB) []string {
	nema, err := repository.NemaStalneUprave(ctx, baza)
	if err != nil {
		log.Printf("razmjena: provjera ima li tko stalna prava globalnog administratora: %v", err)
	}
	if !nema {
		return nil
	}
	return []string{porukaBezUprave}
}
