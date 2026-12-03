package main

// Brisanje javnih očitanja starijih od 90 dana iz glavne baze i knjige
// (plan optimizacije diska, korak 4, Odluke (3. 12. 2026.)): jednom dnevno,
// samo ono što arhiva ovog računala drži (repository.ZaboraviJavna), i ne
// dok traje obrana.

import (
	"context"
	"log"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/repository"
)

// DrziJavnaDana je koliko dana se javna očitanja živih izvora drže u bazi.
const DrziJavnaDana = 90

// Prvo brisanje čeka da program nakon pokretanja odradi svoje, a poslije se
// svaki sat gleda je li novi dan.
var (
	odgodaBrisanjaJavnih = 20 * time.Minute
	razmakBrisanjaJavnih = time.Hour
)

// brisanjeJavnih je dnevni posao brisanja; testovi zamjenjuju funkcije
type brisanjeJavnih struct {
	zaboravi func(context.Context, time.Time) (repository.IshodZaborava, error)
	obrana   func(context.Context) (string, bool)
	dan      string // dan zadnjeg uspješnog brisanja
}

// granicaJavnih je ponoć dana prije DrziJavnaDana dana, po zagrebačkom
// vremenu.
func granicaJavnih(sad time.Time) time.Time {
	l := sad.In(models.Zagreb).AddDate(0, 0, -DrziJavnaDana)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, models.Zagreb)
}

// jednomDnevno briše ako danas još nije i ne traje obrana; greška se
// ponovi idući sat
func (b *brisanjeJavnih) jednomDnevno(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	if b.dan == dan {
		return
	}
	if akti, traje := b.obrana(ctx); traje {
		log.Printf("brisanje starih javnih očitanja: traje obrana (%s), danas se ne briše", akti)
		b.dan = dan
		return
	}
	potrosnja.Radi(ctx, potrosnja.BrisanjeJavnih, func(ctx context.Context) {
		iz, err := b.zaboravi(ctx, granicaJavnih(sad))
		if err != nil {
			log.Printf("brisanje starih javnih očitanja: %v", err)
			return
		}
		b.dan = dan
		if iz.Obrisano+iz.Biljeska+iz.Kvar+iz.BezArhive > 0 {
			log.Printf("brisanje starih javnih očitanja: obrisano %d (%d verzija u knjizi); ostalo %d s bilješkom ili nije izmjereno, %d u kvaru, %d bez arhive",
				iz.Obrisano, iz.Verzija, iz.Biljeska, iz.Kvar, iz.BezArhive)
		}
	})
}

// pokreniBrisanjeJavnih vrti brisanje u pozadini: prvi put malo nakon
// pokretanja, pa svaki novi dan
func pokreniBrisanjeJavnih(ctx context.Context, b *brisanjeJavnih) {
	cekaj := time.NewTimer(odgodaBrisanjaJavnih)
	defer cekaj.Stop()
	select {
	case <-ctx.Done():
		return
	case <-cekaj.C:
	}
	t := time.NewTicker(razmakBrisanjaJavnih)
	defer t.Stop()
	for {
		b.jednomDnevno(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
