package repository

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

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

	// Poznato, čeka odluku: prijava nije izmjena, a ispravak ipak nestane s
	// popisa, jer uvjet nestao gleda samo je li zamijenjena verzija zadnja po
	// oznaci. Kad se to popravi, na popisu treba ostati „Prava”.
	t.Run("prijava iza", func(t *testing.T) {
		r, _ := novi(t)
		r.preimenuj(30*time.Hour, "Kriva")
		r.preimenuj(0, "Prava")
		r.provjeri("nakon ispravka", "Kriva", "Prava")
		r.prijava(time.Hour)
		r.provjeri("nakon prijave ispod", "Kriva", "Prava")
		r.prijava(31 * time.Hour)
		r.provjeri("nakon prijave iza", "Kriva")
	})
	t.Run("zastarjela prijava iza", func(t *testing.T) {
		r, drugo := novi(t)
		r.preimenuj(30*time.Hour, "Kriva")
		r.preimenuj(0, "Prava")
		racunUzSat{t, drugo, r.id}.prijava(31 * time.Hour)
		posalji(t, drugo, r.c)
		r.provjeri("nakon prijave s računala bez izmjene", "Kriva")
	})

	// Poznato, čeka odluku: ispred sata je samo prijava, pa izmjena poslije nje
	// vrijedi. Kad je zamijeni nova, ona dođe na popis kao da je nestala. Kad
	// se to popravi, popis treba biti prazan.
	t.Run("ispred sata je prijava", func(t *testing.T) {
		r, _ := novi(t)
		r.prijava(30 * time.Hour)
		r.preimenuj(0, "Prava")
		r.provjeri("nakon izmjene", "Prava")
		r.preimenuj(time.Hour, "Druga")
		r.provjeri("nakon druge izmjene", "Druga", "Prava")
	})
}
