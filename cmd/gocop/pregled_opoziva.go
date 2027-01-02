package main

import (
	"context"
	"database/sql"
	"errors"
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
	p, err := citajPregledOpoziva(put)
	if err != nil {
		log.Printf("Pregled opoziva: %v", err)
		return 1
	}
	p.ispisi(izlaz)
	return 0
}

// nalazOpoziva je što će se s dužnostima dogoditi pri nadogradnji
type nalazOpoziva struct {
	popis     []repository.OpozvanaDuznost
	vracene   int  // dužnosti koje bi opet vrijedile; treba biti nula
	bezUprave bool // nakon nadogradnje trajna prava globalnog administratora ne bi imao nitko
}

func citajPregledOpoziva(put string) (nalazOpoziva, error) {
	var p nalazOpoziva
	if _, err := os.Stat(put); err != nil {
		return p, fmt.Errorf("baza %s: %w", put, err)
	}
	baza, err := sql.Open("sqlite", db.SamoZaCitanje(put)+"&_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return p, err
	}
	defer baza.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	ctx := context.Background()
	if err = traziNovijuKopiju(ctx, baza); err == nil {
		p.popis, err = repository.DuznostiZaOpoziv(ctx, baza)
	}
	if err == nil {
		p.vracene, err = repository.BrojVracenihDuznosti(ctx, baza)
	}
	if err == nil {
		p.bezUprave, err = repository.NitkoNakonOpoziva(ctx, baza, p.popis)
	}
	return p, err
}

// traziNovijuKopiju odbija kopiju koju još nije otvorio 0.0.101-alfa. Ondje nema stupca
// po kojem se odluke o pravima razlikuju, pa se popis ne može složiti.
func traziNovijuKopiju(ctx context.Context, baza *sql.DB) error {
	var stupaca int
	err := baza.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('prava_vlastite') WHERE name = 'kljucem'`).Scan(&stupaca)
	if err != nil {
		return err
	}
	if stupaca == 0 {
		return errors.New("kopija je iz izdanja starijeg od 0.0.101-alfa, pa se popis iz nje ne može složiti. Nakon nadogradnje popis je u Održavanju baze, pod „Opozvane dužnosti koje više ne vrijede”")
	}
	return nil
}

func (p nalazOpoziva) ispisi(w io.Writer) {
	reci := []string{"Nakon nadogradnje nikome neće prestati dužnost."}
	if len(p.popis) > 0 {
		reci[0] = fmt.Sprintf("Ove su dužnosti već opozvane, pa će nakon nadogradnje prestati vrijediti (ukupno %d):", len(p.popis))
	}
	for _, d := range p.popis {
		reci = append(reci, "  "+opisOpozvane(d))
	}
	if p.bezUprave {
		reci = append(reci, "UPOZORENJE: nakon nadogradnje nitko ne bi imao trajna prava globalnog administratora. Prije nadogradnje ih dodijeli još nekome.")
	}
	if p.vracene > 0 {
		reci = append(reci, fmt.Sprintf("UPOZORENJE: opozvanih dužnosti koje bi opet vrijedile ima %d. Ne nadograđuj dok se to ne razjasni.", p.vracene))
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
