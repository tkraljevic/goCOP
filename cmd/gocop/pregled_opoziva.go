package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// pregledOpoziva je naredba -pregled-opoziva: na kopiji baze, prije nadogradnje, ispiše
// dužnosti koje će nakon nje prestati vrijediti jer su već opozvane. To je popis koji
// program upiše pri prvom pokretanju. Bazu samo čita. Vraća izlazni kod programa.
func pregledOpoziva(put string, izlaz io.Writer) int {
	popis, vracene, err := citajPregledOpoziva(put)
	if err != nil {
		log.Printf("Pregled opoziva: %v", err)
		return 1
	}
	ispisiPregledOpoziva(izlaz, popis, vracene)
	return 0
}

// citajPregledOpoziva čita popis i broj dužnosti koje bi opet vrijedile
func citajPregledOpoziva(put string) ([]repository.OpozvanaDuznost, int, error) {
	if _, err := os.Stat(put); err != nil {
		return nil, 0, fmt.Errorf("baza %s: %w", put, err)
	}
	baza, err := sql.Open("sqlite", db.SamoZaCitanje(put)+"&_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, 0, err
	}
	defer baza.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	ctx := context.Background()
	popis, err := repository.DuznostiZaOpoziv(ctx, baza)
	if err != nil {
		return nil, 0, err
	}
	vracene, err := repository.BrojVracenihDuznosti(ctx, baza)
	return popis, vracene, err
}

func ispisiPregledOpoziva(w io.Writer, popis []repository.OpozvanaDuznost, vracene int) {
	reci := []string{"Nakon nadogradnje nikome neće prestati dužnost."}
	if len(popis) > 0 {
		reci[0] = fmt.Sprintf("Ove su dužnosti već opozvane, pa će nakon nadogradnje prestati vrijediti (ukupno %d):", len(popis))
	}
	for _, d := range popis {
		reci = append(reci, "  "+opisOpozvane(d))
	}
	if vracene > 0 {
		reci = append(reci, fmt.Sprintf("UPOZORENJE: opozvanih dužnosti koje bi opet vrijedile ima %d. Ne nadograđuj dok se to ne razjasni.", vracene))
	}
	if _, err := fmt.Fprintln(w, strings.Join(reci, "\n")); err != nil {
		log.Printf("Pregled opoziva: ispis nije uspio: %v", err)
	}
}

// opisOpozvane je redak popisa: osoba, dužnost, dan opoziva i nova glavna dužnost
func opisOpozvane(d repository.OpozvanaDuznost) string {
	opis := fmt.Sprintf("%s: %s, opozvana %s", d.Ime, d.Duznost, d.Opozvano.In(models.Zagreb).Format("2. 1. 2006."))
	if d.Glavna != "" {
		opis += "; nova glavna dužnost: " + d.Glavna
	}
	return opis
}

// javiOpozvaneDuznosti upisuje u dnevnik dužnosti koje je prvo pokretanje ugasilo. Isti
// popis je na Održavanju baze.
func javiOpozvaneDuznosti(popis []repository.OpozvanaDuznost) {
	for _, d := range popis {
		log.Printf("Dužnosti: već opozvana dužnost više ne vrijedi. %s", opisOpozvane(d))
	}
}
