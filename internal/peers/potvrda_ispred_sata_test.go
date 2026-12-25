package peers

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
	_ "unsafe" // go:linkname

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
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

// provjeraStarogPrograma je ProvjeraPotvrde iz starijeg izdanja: vrijeme
// odluke ne gleda
func provjeraStarogPrograma(s *Service) ProvjeraZapisa {
	return func(_ context.Context, v ledger.Version) (json.RawMessage, bool) {
		var p razmjena.PotvrdaPrava
		if json.Unmarshal(v.Payload, &p) != nil || p.ID != v.EntityID || !p.Vrijedi(s.network.Public) {
			return nil, false
		}
		b, err := json.Marshal(p.UIzdanomObliku())
		return b, err == nil
	}
}

// odlukaIspredSata: u knjizi računala s stoji odluka s vremenom koje još nije
// došlo
func odlukaIspredSata(t *testing.T, s *Service) bool {
	t.Helper()
	for _, v := range verzijeEntiteta(t, s, repository.EntityPotvrdePrava) {
		var p razmjena.PotvrdaPrava
		if err := json.Unmarshal(v.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Kad.After(time.Now().Add(time.Hour)) {
			return true
		}
	}
	return false
}

// Računalo sa starijim programom uzelo je odluku s vremenom iz budućnosti i
// upisalo je u svoju verziju, kojoj je oznaka ispravna. Računala s novim
// programom takvu verziju ne uzimaju dok joj ne dođe vrijeme, a kad je već
// imaju, miče je „Obriši neispravne zapise”. Prava se opet mogu mijenjati.
func TestOdlukaIspredSataPrekoStarijegPrograma(t *testing.T) {
	const pomak = 48 * time.Hour
	cv := mrezaSKljucem(t, nil, "cop-osijek", "laptop-stari", "laptop-novi")
	k, stari, novi := cv[0], cv[1], cv[2]
	nuzno := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	nuzno(k.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(k.db)))
	nuzno(stari.PrijaviSamostalne(repository.EntityPotvrdePrava, provjeraStarogPrograma(stari)))
	nuzno(novi.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(novi.db)))
	drugi, u := adminRacun("mmarkic"), adminRacun("ppetric")
	u.IsGlobalAdmin = false
	nuzno(racuniNa(k).CreateUser(&drugi, nil))
	nuzno(racuniNa(k).CreateUser(&u, nil))
	uprava := func(ima bool) {
		t.Helper()
		x, err := racuniNa(k).GetUserByID(u.ID)
		nuzno(err)
		x.IsGlobalAdmin = ima
		nuzno(racuniNa(k).UpdateUser(x))
	}
	ocisti := func(s *Service) int {
		t.Helper()
		n, err := s.rec.ObrisiNeispravne(ctxRub, time.Now())
		nuzno(err)
		_, err = repository.ReplaySurface(ctxRub, s.db, s.rec)
		nuzno(err)
		return n
	}
	razgovaraj(t, stari, k)
	razgovaraj(t, novi, k)
	var stiglo []ledger.Version
	uzSat(pomak, func() {
		uprava(true)
		granica, err := stari.rec.Frontier(ctxRub)
		nuzno(err)
		stiglo, err = k.rec.Delta(ctxRub, granica, nil, 0)
		nuzno(err)
	})
	ispravne, _, _ := stari.preskociNeispravne(ctxRub, prijem{put: "razmjena", od: k.node.key.Public().(ed25519.PublicKey)}, stiglo)
	nuzno(stari.upisiPotvrdeIzPoruke(ctxRub, stiglo, ispravne, stari.uzmiBravu))
	if !odlukaIspredSata(t, stari) {
		t.Fatal("stariji program nije upisao odluku, pa test ne provjerava ništa")
	}

	// verzija starijeg programa kakva je prije ove provjere ušla u knjigu
	var tudja []ledger.Version
	for _, v := range verzijeEntiteta(t, stari, repository.EntityPotvrdePrava) {
		if v.NodeID == stari.node.ID {
			tudja = append(tudja, v)
		}
	}
	_, err := k.rec.Apply(ctxRub, tudja)
	nuzno(err)
	if n := ocisti(k); n != 3 || odlukaIspredSata(t, k) {
		t.Errorf("obrisano %d zapisa, a treba račun, odluka i ista odluka u verziji drugog računala", n)
	}
	for range 2 {
		razgovaraj(t, novi, stari)
		razgovaraj(t, k, novi)
		razgovaraj(t, k, stari)
	}
	for _, s := range []*Service{k, novi} {
		if odlukaIspredSata(t, s) {
			t.Errorf("%s je uzeo odluku kojoj vrijeme još nije došlo", s.node.ID)
		}
	}
	uprava(true)
	uprava(false)
	razgovaraj(t, novi, k)
	if zastavica(t, k, u.ID) || zastavica(t, novi, u.ID) {
		t.Error("uprava nije oduzeta na računalima s novim programom")
	}

	// kad joj dođe vrijeme, verzija stigne, i kad je granica već prešla preko nje
	zadnjaKnjige.Store(time.Now().Add(pomak + time.Hour).UnixMilli())
	defer zadnjaKnjige.Store(0)
	razgovaraj(t, novi, stari)
	if !odlukaIspredSata(t, novi) {
		t.Error("odluka kojoj je došlo vrijeme nije stigla")
	}
}
