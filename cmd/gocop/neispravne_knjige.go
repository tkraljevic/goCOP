package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gocop/internal/ledger"
)

// primjeraNeispravnih je koliko neispravnih verzija pokretanje navede u
// dnevniku; ostale samo broji
const primjeraNeispravnih = 5

// javiNeispravneUKnjizi pri pokretanju zapiše u dnevnik programa ima li u
// knjizi verzija koje razmjena danas ne bi primila: oznaka nije ispravnog
// oblika, vrijeme u njoj je više od jednog dana u budućnosti, ime autora ima
// znak | ili je vrijeme nastanka izvan godina od 1. do 9999. Mogle su ući
// prije nego što je razmjena to provjeravala. Knjigu ne mijenja; bez takvih
// verzija ne piše ništa. Čita cijelu knjigu, pa ide u svojoj gorutini, pod
// kontekstom programa: kad program stane prije nego što završi, ne piše ništa.
func javiNeispravneUKnjizi(ctx context.Context, rec *ledger.Recorder, sada time.Time) {
	if poruka := neispravneUKnjizi(ctx, rec, sada); poruka != "" && ctx.Err() == nil {
		log.Print(poruka)
	}
}

// neispravneUKnjizi je redak za dnevnik, ili prazno kad nema što javiti
func neispravneUKnjizi(ctx context.Context, rec *ledger.Recorder, sada time.Time) string {
	broj, primjeri, err := rec.NeispravneUKnjizi(ctx, sada, primjeraNeispravnih)
	if err != nil {
		return fmt.Sprintf("Knjiga verzija: provjera oznaka nije prošla: %v", err)
	}
	if broj == 0 {
		return ""
	}
	opisi := make([]string, len(primjeri))
	for i, v := range primjeri {
		razlog := ledger.ProvjeriPrimljenu(v, "", sada)
		if razlog == nil {
			razlog = ledger.ErrVrijemeIzvan // oznaka je ispravna, pa ne valja vrijeme nastanka
		}
		opisi[i] = fmt.Sprintf("%.80q (entitet %.80q, autor %.80q: %v)", v.VersionID, v.Entity, v.NodeID, razlog)
	}
	return fmt.Sprintf("Knjiga verzija: %d verzija ima oznaku ili vrijeme koje razmjena ne bi primila; razmjena ih ne šalje dalje i ne broji u granici, a knjiga ih čuva. Sat ovog računala: %s. Prve: %s",
		broj, sada.Format(time.RFC3339), strings.Join(opisi, "; "))
}
