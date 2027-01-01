package repository

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// racunUzSat je račun na jednom računalu, s izmjenama i prijavama koje se
// pišu dok sat ide naprijed za zadani pomak. Pomak je i vrijeme koje je u
// međuvremenu prošlo. Imena su izmišljena.
type racunUzSat struct {
	t  *testing.T
	c  *cvor
	id uuid.UUID
}

func (r racunUzSat) repo() *UserRepository { return NewUserRepository(r.c.db, r.c.rec) }

func (r racunUzSat) preimenuj(pomak time.Duration, ime string) {
	r.t.Helper()
	uzSat(pomak, func() {
		u, err := r.repo().GetUserByID(r.id)
		nuzno(r.t, err)
		u.FullName = ime
		nuzno(r.t, r.repo().UpdateUser(u))
	})
}

func (r racunUzSat) prijava(pomak time.Duration) {
	r.t.Helper()
	uzSat(pomak, func() { nuzno(r.t, r.repo().MarkLogin(r.id, time.Now().Add(pomak))) })
}

// provjeri uspoređuje ime na površini nakon pokretanja i imena iz ispravaka na
// popisu nestalih
func (r racunUzSat) provjeri(kad, ime string, nestali ...string) {
	r.t.Helper()
	obnovi(r.t, r.c)
	if i := stupacRacuna(r.t, r.c, r.id, "full_name"); i != ime {
		r.t.Errorf("%s: na površini %q, očekivano %q", kad, i, ime)
	}
	var naPopisu []string
	for _, n := range nestaliNa(r.t, r.c) {
		naPopisu = append(naPopisu, teret[models.User](r.t, n.Ispravak.Payload).FullName)
	}
	if !slices.Equal(naPopisu, nestali) {
		r.t.Errorf("%s: na popisu nestalih %q, očekivano %q", kad, naPopisu, nestali)
	}
}

// Račun je izmijenjen dok je sat išao 30 sati naprijed, a nakon popravka sata
// ispravljen. Ispravak ostaje na popisu nestalih dok netko račun ponovno ne
// izmijeni iza te verzije.
func TestNestaoIspravakRacunaIspredSata(t *testing.T) {
	novi := func(t *testing.T) (racunUzSat, *cvor) {
		c, drugo := noviCvor(t, "laptop-b"), noviCvor(t, "laptop-a")
		u := noviRacun("ana.anic")
		nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&u, nil))
		posalji(t, c, drugo)
		return racunUzSat{t, c, u.ID}, drugo
	}
	t.Run("nova izmjena", func(t *testing.T) {
		r, _ := novi(t)
		r.preimenuj(30*time.Hour, "Kriva")
		r.preimenuj(0, "Prava")
		r.provjeri("nakon ispravka", "Kriva", "Prava")
		r.preimenuj(time.Hour, "Druga") // ni ova ne može stati iza
		r.provjeri("nakon izmjene ispod", "Kriva", "Druga", "Prava")
		r.preimenuj(31*time.Hour, "Treća")
		r.provjeri("nakon izmjene iza", "Treća")
	})

	// prijava nije izmjena, pa ispravak uz nju ostaje na popisu
	t.Run("prijava iza", func(t *testing.T) {
		r, _ := novi(t)
		r.preimenuj(30*time.Hour, "Kriva")
		r.preimenuj(0, "Prava")
		r.provjeri("nakon ispravka", "Kriva", "Prava")
		r.prijava(time.Hour)
		r.provjeri("nakon prijave ispod", "Kriva", "Prava")
		r.prijava(31 * time.Hour)
		r.provjeri("nakon prijave iza", "Kriva", "Prava")
	})
	t.Run("zastarjela prijava iza", func(t *testing.T) {
		r, drugo := novi(t)
		r.preimenuj(30*time.Hour, "Kriva")
		r.preimenuj(0, "Prava")
		racunUzSat{t, drugo, r.id}.prijava(31 * time.Hour)
		posalji(t, drugo, r.c)
		r.provjeri("nakon prijave s računala bez izmjene", "Kriva", "Prava")
	})

	// ispred sata je samo prijava, pa izmjena poslije nje vrijedi i nije
	// nestala ni kad je zamijeni nova
	t.Run("ispred sata je prijava", func(t *testing.T) {
		r, _ := novi(t)
		r.prijava(30 * time.Hour)
		r.preimenuj(0, "Prava")
		r.provjeri("nakon izmjene", "Prava")
		r.preimenuj(time.Hour, "Druga")
		r.provjeri("nakon druge izmjene", "Druga")
	})
}

// Ispravak računa nestao je samo dok o računu odlučuje izmjena koju je
// zamijenio. Vremena su minute iza polazne, izmjena je updated_at.
func TestPraviloNestalogIspravkaRacuna(t *testing.T) {
	polazno := time.Now().Add(-48 * time.Hour).Truncate(time.Millisecond)
	id := uuid.New()
	verzija := func(oznaka, izmjena int, brisanje bool) ledger.Version {
		u := noviRacun("ana.anic")
		u.ID, u.UpdatedAt = id, polazno.Add(time.Duration(izmjena)*time.Minute)
		sadrzaj, err := json.Marshal(versionOfUser(u))
		nuzno(t, err)
		return ledger.Version{VersionID: oznakaU(polazno.Add(time.Duration(oznaka)*time.Minute), oznaka), Entity: EntityUsers,
			EntityID: id.String(), Archived: brisanje, Payload: sadrzaj}
	}
	necitljiva := func(oznaka int) ledger.Version {
		v := verzija(oznaka, 0, false)
		v.Payload = json.RawMessage(`{"id":"` + id.String() + `","updated_at":"danas"}`)
		return v
	}
	for ime, x := range map[string]struct {
		zamijenjena, ispravak ledger.Version
		poslije               []ledger.Version // od najnovije
		nestao                bool
	}{
		"izmjena ispred sata":             {verzija(30, 30, false), verzija(10, 10, false), nil, true},
		"pa prijava":                      {verzija(30, 30, false), verzija(10, 10, false), []ledger.Version{verzija(40, 30, false)}, true},
		"pa prijava sa starim podacima":   {verzija(30, 30, false), verzija(10, 10, false), []ledger.Version{verzija(40, 1, false)}, true},
		"pa nova izmjena":                 {verzija(30, 30, false), verzija(10, 10, false), []ledger.Version{verzija(40, 40, false)}, false},
		"pa brisanje":                     {verzija(30, 30, false), verzija(10, 10, false), []ledger.Version{verzija(40, 40, true)}, false},
		"prijava ispred sata":             {verzija(30, 1, false), verzija(10, 10, false), nil, false},
		"brisanje iza prijave":            {verzija(30, 1, false), verzija(10, 10, true), nil, true},
		"brisanje iza prijave, pa druge":  {verzija(30, 1, false), verzija(10, 10, true), []ledger.Version{verzija(40, 1, false)}, true},
		"brisanje iza izmjene":            {verzija(30, 30, false), verzija(10, 10, true), nil, true},
		"vraćanje iza brisanja":           {verzija(30, 30, true), verzija(10, 10, false), nil, true},
		"vraćanje iza dva brisanja":       {verzija(30, 30, true), verzija(10, 10, false), []ledger.Version{verzija(40, 30, true)}, false},
		"oba brisanja":                    {verzija(30, 30, true), verzija(10, 10, true), nil, false},
		"bez čitljivog vremena":           {necitljiva(30), verzija(10, 10, false), nil, true},
		"bez čitljivog vremena, pa druga": {necitljiva(30), verzija(10, 10, false), []ledger.Version{necitljiva(40)}, false},
	} {
		x.ispravak.Supersedes = x.zamijenjena.VersionID
		povijest := append(slices.Clone(x.poslije), x.zamijenjena, x.ispravak, verzija(0, 0, false))
		if ima := nestaoIspravakRacuna(x.ispravak, povijest); ima != x.nestao {
			t.Errorf("%s: nestao %v, a treba %v", ime, ima, x.nestao)
		}
		if nestaoIspravakRacuna(x.ispravak, povijest[len(povijest)-2:]) {
			t.Errorf("%s: zamijenjene u knjizi nema, a ispravak je nestao", ime)
		}
	}
}
