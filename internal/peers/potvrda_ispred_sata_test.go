package peers

import (
	"crypto/ed25519"
	"sync/atomic"
	"testing"
	"time"
	_ "unsafe" // go:linkname

	"gocop/internal/ledger"
	"gocop/internal/repository"
)

//go:linkname satOznaka github.com/google/uuid.timeNow
var satOznaka func() time.Time

//go:linkname zadnjaOznaka github.com/google/uuid.lastV7time
var zadnjaOznaka int64

//go:linkname zadnjaKnjige gocop/internal/ledger.zadnjaMs
var zadnjaKnjige atomic.Int64

//go:linkname satOdluke gocop/internal/repository.satOdluke
var satOdluke func() time.Time

// uzSat pokreće f kao da sat ide pomak naprijed. Prije i poslije program
// kreće kao iznova pokrenut, pa ne pamti zadnju oznaku.
func uzSat(pomak time.Duration, f func()) {
	iznova := func() { zadnjaOznaka = 0; zadnjaKnjige.Store(0) }
	iznova()
	satOznaka = func() time.Time { return time.Now().Add(pomak) }
	satOdluke = satOznaka
	defer func() { satOznaka, satOdluke = time.Now, time.Now; iznova() }()
	f()
}

// Računalo s ključem mreže dalo je upravu dok mu je sat išao naprijed. Drugo
// računalo tu odluku ne uzima ni iz poruke u kojoj je stigla, pa se nakon
// popravka sata i brisanja neispravnih zapisa prava opet mogu mijenjati.
func TestOdlukaIspredSataNeUlaziUMrezu(t *testing.T) {
	for _, pomak := range []time.Duration{2 * time.Hour, 365 * 24 * time.Hour} {
		cv := mrezaSKljucem(t, nil, "cop-osijek", "laptop-baranja")
		k, b := cv[0], cv[1]
		nuzno := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatalf("sat %s naprijed: %v", pomak, err)
			}
		}
		for _, s := range cv {
			nuzno(s.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(s.db)))
		}
		drugi, u := adminRacun("mmarkic"), adminRacun("ppetric")
		u.IsGlobalAdmin = false
		nuzno(racuniNa(k).CreateUser(&drugi, nil))
		nuzno(racuniNa(k).CreateUser(&u, nil))
		razgovaraj(t, b, k)
		uprava := func(ima bool) {
			t.Helper()
			x, err := racuniNa(k).GetUserByID(u.ID)
			nuzno(err)
			x.IsGlobalAdmin = ima
			nuzno(racuniNa(k).UpdateUser(x))
		}
		var stiglo []ledger.Version
		uzSat(pomak, func() {
			uprava(true)
			granica, err := b.rec.Frontier(ctxRub)
			nuzno(err)
			stiglo, err = k.rec.Delta(ctxRub, granica, nil, 0)
			nuzno(err)
		})
		if len(stiglo) != 2 {
			t.Fatalf("računalo s ključem šalje %d verzija, a trebaju račun i odluka", len(stiglo))
		}
		ispravne, _, _ := b.preskociNeispravne(ctxRub, prijem{put: "razmjena", od: k.node.key.Public().(ed25519.PublicKey)}, stiglo)
		nuzno(b.upisiPotvrdeIzPoruke(ctxRub, stiglo, ispravne, b.uzmiBravu))
		_, err := k.rec.ObrisiNeispravne(ctxRub, time.Now())
		nuzno(err)
		_, err = repository.ReplaySurface(ctxRub, k.db, k.rec)
		nuzno(err)
		for range 2 {
			razgovaraj(t, b, k)
		}
		uprava(true)
		uprava(false)
		razgovaraj(t, b, k)
		if zastavica(t, k, u.ID) || zastavica(t, b, u.ID) {
			t.Errorf("sat %s naprijed: uprava nije oduzeta na oba računala", pomak)
		}
	}
}
