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
		_, err := k.rec.ObrisiNeispravne(ctxRub, time.Now(), true)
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
// programom takvu verziju ne uzimaju, a kad je već imaju, miče je „Obriši
// neispravne zapise”. Prava se opet mogu mijenjati.
//
// Ne uzimaju je ni kad vrijeme odluke dođe. Prije je tada stigla i stala iza
// oduzimanja koje je u međuvremenu doneseno, pa se oduzeto pravo vratilo, a gdje
// je granica razmjene već prešla preko nje, nije stigla nikad, pa računala nisu
// bila ista. Zato se gleda razmak do vremena u oznaci, a ne sat računala.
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
		obrisane, err := s.rec.ObrisiNeispravne(ctxRub, time.Now(), true)
		nuzno(err)
		_, err = repository.ReplaySurface(ctxRub, s.db, s.rec)
		nuzno(err)
		return len(obrisane)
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
	if n, err := k.rec.Apply(ctxRub, tudja); err != nil || n != 0 {
		t.Errorf("knjiga je upisala %d takvih verzija, %v", n, err)
	}
	for _, v := range tudja {
		_, err := k.db.Exec(`INSERT OR IGNORE INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, ?, ?, ?, '', 0, ?, ?, 1, '')`, v.VersionID, v.Entity, v.EntityID, v.NodeID, string(v.Payload), time.Now().UTC())
		nuzno(err)
	}
	if n := ocisti(k); n != 3 || odlukaIspredSata(t, k) {
		t.Errorf("obrisano %d zapisa, a treba račun, odluka i ista odluka u verziji drugog računala", n)
	}
	razmijeni := func() {
		t.Helper()
		for range 2 {
			razgovaraj(t, novi, stari)
			razgovaraj(t, k, novi)
			razgovaraj(t, k, stari)
		}
	}
	bezOdluke := func(kada string, cvorovi ...*Service) {
		t.Helper()
		for _, s := range cvorovi {
			ispravne, _, cekaju := s.preskociNeispravne(ctxRub, prijem{put: "razmjena"}, tudja)
			if len(ispravne)+len(cekaju) != 0 {
				t.Errorf("%s: %s prima verziju starijeg programa (ispravnih %d, čeka %d)", kada, s.node.ID, len(ispravne), len(cekaju))
			}
			if odlukaIspredSata(t, s) || zastavica(t, s, u.ID) {
				t.Errorf("%s: na %s odluka %v, uprava %v", kada, s.node.ID, odlukaIspredSata(t, s), zastavica(t, s, u.ID))
			}
		}
	}
	razmijeni()
	uprava(true)
	uprava(false)
	razmijeni()
	bezOdluke("dok vrijeme odluke nije došlo", k, novi)

	zadnjaKnjige.Store(time.Now().Add(pomak + time.Hour).UnixMilli())
	defer zadnjaKnjige.Store(0)
	razmijeni()
	bezOdluke("kad je vrijeme odluke došlo", k, novi)

	// i starije računalo, kad dobije novi program i očisti knjigu
	if n := ocisti(stari); n != 1 {
		t.Errorf("na računalu koje je imalo stariji program obrisano %d zapisa, a treba jedan", n)
	}
	stari.samostalni = nil
	nuzno(stari.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(stari.db)))
	razmijeni()
	bezOdluke("poslije nadogradnje", k, novi, stari)
}
