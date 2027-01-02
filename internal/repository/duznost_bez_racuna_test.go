package repository

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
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

// Dužnosti bez računa ne zaustavljaju prijelaz mreže: računalo s ključem
// potpiše sve ostalo, a njih navede na stranici. Kad računi stignu, dužnosti
// dođu na površinu na svim računalima, pa popisa više nema.
func TestPrijelazUzDuznostiBezRacuna(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	k, laptop := m.kljucem, m.ostala[0]
	iva := noviAdmin("iva.ivic")
	nuzno(t, NewUserRepository(k.db, k.rec).CreateUser(&iva, nil))

	pero, mato, obrisan, ceka := noviRacun("pero.peric"), noviRacun("mato.matic"), noviRacun("ana.anic"), noviAdmin("luka.lukic")
	duznost := func(racun uuid.UUID, naziv string) models.Duty {
		d := upravaZa(racun)
		d.Role, d.Title, d.CreatedAt = models.RoleGuest, naziv, time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
		return d
	}
	bezRacuna, bezDodjele, bezNaziva := duznost(pero.ID, "Gost na sastanku"), duznost(iva.ID, "Gost iz uprave"), duznost(pero.ID, "")
	bezDodjele.AssignedBy = &mato.ID
	odObrisanog, uzCekanje := duznost(obrisan.ID, "Gost obrisanog računa"), duznost(ceka.ID, "Gost koji čeka")
	var stiglo []ledger.Version
	for _, d := range []models.Duty{bezRacuna, bezDodjele, bezNaziva, odObrisanog, uzCekanje} {
		stiglo = append(stiglo, tudja(t, EntityDuties, d.ID.String(), d))
	}
	spomenik := tudja(t, EntityUsers, obrisan.ID.String(), obrisan)
	spomenik.Archived = true
	stiglo = append(stiglo, spomenik, tudja(t, EntityUsers, ceka.ID.String(), ceka))
	for _, c := range []*cvor{k, laptop} {
		_, err := c.rec.Apply(ctxRaz, stiglo)
		nuzno(t, err)
		_ = ApplyVersions(c.prijePrimjene(t, stiglo), c.db, c.rec, stiglo) // dužnosti bez računa ostaju među nedovršenima
	}

	_, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
	nuzno(t, err)
	if n := len(potvrdeUKnjizi(t, k, "%")); n == 0 {
		t.Fatal("prijelaz nije potpisan")
	}
	popis := func(kada string, treba ...string) {
		t.Helper()
		ima, err := DuznostiBezRacuna(ctxRaz, k.db, m.potpis)
		nuzno(t, err)
		if !slices.Equal(ima, treba) {
			t.Errorf("%s: %q, a treba %q", kada, ima, treba)
		}
	}
	popis("bez računa", "Gost iz uprave, dodijeljena 3. 11. 2026.", "Gost na sastanku, dodijeljena 3. 11. 2026.", models.RoleGuest.Label()+", dodijeljena 3. 11. 2026.")
	if ima, err := DuznostiBezRacuna(ctxRaz, laptop.db, nil); err != nil || len(ima) != 0 {
		t.Errorf("računalo bez ključa mreže: %q %v", ima, err)
	}

	nuzno(t, primiPaket(t, k, tudja(t, EntityUsers, pero.ID.String(), pero), tudja(t, EntityUsers, mato.ID.String(), mato)))
	popis("računi su stigli")
	razmijeniKanalom(t, m.sva())
	pokreniIznova(t, laptop) // popis nedovršenih u testu je zajednički, pa ga je prvo računalo ispraznilo
	for _, c := range []*cvor{k, laptop} {
		for _, d := range []models.Duty{bezRacuna, bezDodjele, bezNaziva} {
			if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE id = ?`, d.ID.String()); n != 1 {
				t.Errorf("%s: dužnost „%s” nije stigla s računom", c.ime, d.Title)
			}
		}
	}
}

// Greška koja nije zbog računa i dalje zaustavlja potpis
func TestPrijelazUzGreskuDuznosti(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	k := m.kljucem
	u := noviAdmin("iva.ivic")
	nuzno(t, NewUserRepository(k.db, k.rec).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	d.Role = models.RoleGuest
	_, err := k.rec.Apply(ctxRaz, []ledger.Version{tudja(t, EntityDuties, d.ID.String(), d)})
	nuzno(t, err)
	uBazi(t, k, `CREATE TRIGGER kvar BEFORE INSERT ON duties BEGIN SELECT RAISE(ABORT, 'izmišljeni kvar'); END`)
	if _, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis); err == nil || !strings.Contains(err.Error(), "izmišljeni kvar") {
		t.Errorf("potpis uz grešku upisa: %v", err)
	}
}

// Kad se popis dužnosti bez računa ne da pročitati, to se javlja
func TestDuznostiBezRacunaGreska(t *testing.T) {
	for ime, kvar := range map[string]string{
		"mreža":   `ALTER TABLE network RENAME COLUMN public_key TO x`,
		"knjiga":  `ALTER TABLE record_versions RENAME COLUMN channel TO x`,
		"računi":  `ALTER TABLE users RENAME TO x`,
		"čekanje": `ALTER TABLE prava_na_potvrdi RENAME COLUMN stanje TO x`,
	} {
		m := novaMreza(t, laptopMreze)
		k := m.kljucem
		d := upravaZa(uuid.New())
		d.Role = models.RoleGuest
		_, err := k.rec.Apply(ctxRaz, []ledger.Version{tudja(t, EntityDuties, d.ID.String(), d)})
		nuzno(t, err)
		uBazi(t, k, kvar)
		if ima, err := DuznostiBezRacuna(ctxRaz, k.db, m.potpis); err == nil {
			t.Errorf("%s: %q bez greške", ime, ima)
		}
	}
	m := novaMreza(t, laptopMreze)
	nuzno(t, m.kljucem.db.Close())
	if _, err := DuznostiBezRacuna(ctxRaz, m.kljucem.db, m.potpis); err == nil {
		t.Error("zatvorena baza bez greške")
	}
}
