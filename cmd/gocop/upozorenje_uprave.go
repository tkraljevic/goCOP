package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	"gocop/internal/repository"
	"gocop/internal/web"
)

const porukaBezUprave = "Nitko nema trajna prava globalnog administratora, pa ih nitko ne može ni dodijeliti. Odmah se javi administratoru programa."

// upozorenjeUprave je upozorenje pločice razmjene kad stalnih prava globalnog
// administratora više nema nitko. Program takvu izmjenu odbija, ali opoziv koji je
// računalo s ključem mreže već potpisalo vrijedi na svim računalima. Dok podaci s drugih
// računala još stižu, upozorenja nema (razmjenaZavrsena). Greška čitanja ide samo u
// dnevnik.
func upozorenjeUprave(ctx context.Context, baza *sql.DB, cvorovi []web.CvorRazmjene) []string {
	if !razmjenaZavrsena(cvorovi) {
		return nil
	}
	nema, err := repository.NemaStalneUprave(ctx, baza)
	if err != nil {
		log.Printf("razmjena: provjera ima li tko stalna prava globalnog administratora: %v", err)
	}
	if !nema {
		return nil
	}
	return []string{porukaBezUprave}
}

// nijeNaMrezi je vrijeme od zadnje razmjene nakon kojeg se ono što računalo još ima za
// poslati više ne čeka: ugašeno računalo inače bi upozorenje skrivalo dok se ne javi
const nijeNaMrezi = 24 * time.Hour

// razmjenaZavrsena: s barem jednim računalom razmjena je prošla, a ni od jednog koje se
// javlja (nijeNaMrezi) više se ništa ne prima. Jedan razgovor nosi ograničen broj verzija,
// pa na novo računalo računi mogu stići prije potpisanih odluka o njihovim pravima.
// Računalo koje nema s kim razmjenjivati nema što ni čekati.
func razmjenaZavrsena(cvorovi []web.CvorRazmjene) bool {
	prosla := len(cvorovi) == 0
	for _, c := range cvorovi {
		if c.Zadnja == nil {
			continue
		}
		if c.JosPrima && time.Since(*c.Zadnja) <= nijeNaMrezi {
			return false
		}
		prosla = true
	}
	return prosla
}
