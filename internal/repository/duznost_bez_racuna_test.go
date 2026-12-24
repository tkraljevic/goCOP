package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
)

// Dužnost čijeg računa na računalu nema ne može se ni dodati ni potvrditi, a
// poruka kaže zašto. Odbiti se može.
func TestDuznostBezRacuna(t *testing.T) {
	razumljiva := func(kada string, err error) {
		t.Helper()
		if !errors.Is(err, ErrDuznostBezRacuna) || strings.Contains(err.Error(), "FOREIGN KEY") {
			t.Errorf("%s: %v", kada, err)
		}
	}
	m := novaMreza(t, laptopMreze)
	k, sam := m.kljucem, noviCvor(t, treceRacunalo)
	d := upravaZa(uuid.New())
	razumljiva("dodavanje", m.racuni(k).AddDuty(&d))

	v := verzijaZa(t, EntityDuties, d.ID.String(), uuid.Must(uuid.NewV7()).String(), d)
	for _, c := range []*cvor{k, sam} {
		nuzno(t, primiPaket(t, c, v))
		jedinaCeka(t, c, v)
		var potpis PotpisMreze
		if c == k {
			potpis = m.potpis
		}
		err := PotvrdiPromjenuPrava(ctxRaz, c.db, c.rec, potpis, v.VersionID, tkoOdlucuje)
		razumljiva("potvrda", err)
		if err != nil && !strings.Contains(err.Error(), "možeš samo odbiti") {
			t.Errorf("poruka ne kaže što se može: %v", err)
		}
		nuzno(t, OdbijPromjenuPrava(ctxRaz, c.db, c.rec, potpis, v.VersionID, tkoOdlucuje))
	}
}

// Druge greške upisa ostaju kakve jesu
func TestPotvrdaBezRacunaDrugeGreske(t *testing.T) {
	c := noviCvor(t, laptopMreze)
	u := noviRacun("ana.anic")
	nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&u, nil))
	druga := errors.New("druga greška")
	verzija := func(entitet string, sadrzaj any) ledger.Version { return verzijaZa(t, entitet, "z", "v", sadrzaj) }
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		for _, x := range []struct {
			ime    string
			v      ledger.Version
			greska error
			treba  error
		}{
			{"nema greške", verzija(EntityDuties, upravaZa(uuid.New())), nil, nil},
			{"račun postoji", verzija(EntityDuties, upravaZa(u.ID)), druga, druga},
			{"nije dužnost", verzija(EntityUsers, u), druga, druga},
			{"nečitljiva", verzija(EntityDuties, 5), druga, druga},
			{"računa nema", verzija(EntityDuties, upravaZa(uuid.New())), druga, ErrDuznostBezRacuna},
		} {
			if err := potvrdaBezRacuna(ctxRaz, tx, x.v, x.greska); !errors.Is(err, x.treba) || x.treba == druga && err != druga {
				t.Errorf("%s: %v, a treba %v", x.ime, err, x.treba)
			}
		}
		prekinut, prekini := context.WithCancel(ctxRaz)
		prekini()
		if err := bezRacuna(prekinut, tx, uuid.NewString(), druga); err != druga {
			t.Errorf("kad se računi ne daju pročitati: %v", err)
		}
		return nil
	}))
}
