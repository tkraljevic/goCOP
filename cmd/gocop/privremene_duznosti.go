package main

import (
	"context"
	"log"
	"slices"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/potrosnja"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// preracunajIstek računa istek privremenih dužnosti na ovom računalu. U knjizi ga
// nema (repository.PostaviIstek), pa se pri pokretanju računa prije nego što web
// počne raditi: dotad bi vrijedila i dužnost kojoj je obrana prestala dok program
// nije radio. Greška ide u dnevnik, a redovni krug pokušava ponovno.
func preracunajIstek(uskladi func() error) {
	if err := uskladi(); err != nil {
		log.Printf("privremena imenovanja: %v", err)
	}
}

// oIsteku su zapisi o kojima ovisi istek privremenih dužnosti: same dužnosti, odluke
// o njima, računi s kojima se dužnosti vraćaju i akti koji kažu traje li obrana
var oIsteku = []string{repository.EntityDuties, repository.EntityPotvrdePrava, repository.EntityUsers, repository.EntityAkti}

// istekNakonPrimjene je preracunajIstek poslije primjene primljenog, kad je u njemu
// zapis o kojem istek ovisi. uskladi je nil dok program još nije spreman; pri
// pokretanju se istek računa i bez toga.
func istekNakonPrimjene(primljeno []ledger.Version, uskladi func() error) {
	if uskladi != nil && slices.ContainsFunc(primljeno, func(v ledger.Version) bool { return slices.Contains(oIsteku, v.Entity) }) {
		preracunajIstek(uskladi)
	}
}

// pratiPrivremeneDuznosti preračunava istek privremenih imenovanja odmah i
// zatim u krugu (svakih deset minuta), jer istek dužnosti iz koje su dodijeljene
// može proći bez ičije izmjene. Ovjera i opoziv na ovom računalu i razmjena
// preračunavaju ga i sami. Staje kad stane program.
func pratiPrivremeneDuznosti(ctx context.Context, us *service.UserService, svaki time.Duration) {
	t := time.NewTicker(svaki)
	defer t.Stop()
	for {
		potrosnja.Radi(ctx, potrosnja.PrivremeneDuznosti, func(context.Context) {
			if err := us.UskladiPrivremene(); err != nil {
				log.Printf("privremena imenovanja: %v", err)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
