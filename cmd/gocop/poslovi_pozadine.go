package main

// Manji poslovi u pozadini koji su bili bezimene petlje u run(). Imenovani
// su da se u snimci potrošnje resursa vide pod svojim imenom.

import (
	"context"
	"log"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
)

// razmaci petlji
const (
	razmakCiscenjaSesija      = time.Hour
	razmakBrisanjaFotografija = 24 * time.Hour
)

// cekaj čeka razmak; vraća netočno kad ctx završi prije
func cekaj(ctx context.Context, razmak time.Duration) bool {
	t := time.NewTimer(razmak)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// cistacSesija briše istekle sesije i istekle drugi korak prijave
type cistacSesija interface{ CleanExpiredSessions() error }

type cistacDrugogKoraka interface {
	Ocisti(ctx context.Context) (int, error)
}

// cistiSesije svaki razmak briše istekle sesije i drugi korak prijave,
// dok ctx traje
func cistiSesije(ctx context.Context, sesije cistacSesija, drugiKorak cistacDrugogKoraka, razmak time.Duration) {
	for cekaj(ctx, razmak) {
		potrosnja.Radi(ctx, potrosnja.CiscenjeSesija, func(ctx context.Context) {
			_ = sesije.CleanExpiredSessions() // istekla sesija ionako ne vrijedi; idući sat opet
			if _, err := drugiKorak.Ocisti(ctx); err != nil {
				log.Printf("čišćenje drugog koraka prijave: %v", err)
			}
		})
	}
}

type opcijeCuvanja interface {
	ProcitajOpcije(ctx context.Context) (models.Opcije, error)
}

type brisacFotografija interface {
	ObrisiStareSlike(ctx context.Context, dani int) (int64, error)
}

// brisiStareFotografije odmah i zatim svaki razmak briše izvorne
// fotografije s terena starije od roka iz opcija (PDF ih nosi trajno), dok
// ctx traje. Kad se rok ne da pročitati, tog se prolaza ne briše ništa:
// zadani rok može biti kraći od postavljenog, a obrisana fotografija se ne
// vraća.
func brisiStareFotografije(ctx context.Context, opcije opcijeCuvanja, prijave brisacFotografija, razmak time.Duration) {
	for {
		potrosnja.Radi(ctx, potrosnja.BrisanjeFotografija, func(ctx context.Context) {
			o, err := opcije.ProcitajOpcije(ctx)
			if err != nil {
				log.Printf("brisanje starih fotografija: rok čuvanja nije pročitan, pa se danas ne briše ništa: %v", err)
				return
			}
			dani := o.CuvanjeSlika()
			if n, err := prijave.ObrisiStareSlike(ctx, dani); err != nil {
				log.Printf("brisanje starih fotografija: %v", err)
			} else if n > 0 {
				log.Printf("obrisano %d fotografija s terena starijih od %d dana (PDF ih nosi)", n, dani)
			}
		})
		if !cekaj(ctx, razmak) {
			return
		}
	}
}

type glasnikLAN interface {
	Announce(ctx context.Context) error
}

// pronalazenjeNaLAN odgovara na probe s lokalne mreže dok ctx traje
func pronalazenjeNaLAN(ctx context.Context, g glasnikLAN) error {
	var err error
	potrosnja.Stalno(ctx, potrosnja.PronalazenjeLAN, func(ctx context.Context) { err = g.Announce(ctx) })
	return err
}
