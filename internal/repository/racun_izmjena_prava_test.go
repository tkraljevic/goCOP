package repository

// Prijava sa starim podacima o računu i odluke o pravima, nestali ispravci i
// brisanje neispravnih verzija. Osobe su izmišljene.

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// odlucujeO je verzija koja odlučuje o računu
func odlucujeO(t *testing.T, c *cvor, u models.User) ledger.Version {
	t.Helper()
	v, err := vazecaVerzija(ctxRaz, c.rec, EntityUsers, u.ID.String())
	nuzno(t, err)
	return *v
}

// Promjena prava koju je zamijenila verzija iz budućnosti opet čeka kad se ta
// obriše, i kad je iza nje u knjizi prijava sa starim podacima. Tako je i kad
// program stane između brisanja i obnove.
func TestPromjenaPravaIspodPrijaveOpetCeka(t *testing.T) {
	for naziv, obnovi := range map[string]func(t *testing.T, c *cvor){
		"poslije brisanja": func(t *testing.T, c *cvor) { ocisti(t, c, 1) },
		"pri pokretanju": func(t *testing.T, c *cvor) {
			_, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
			nuzno(t, err)
			_, err = ReplaySurface(ctxRaz, c.db, c.rec)
			nuzno(t, err)
		},
	} {
		t.Run(naziv, func(t *testing.T) {
			c, u := uredSRacunom(t, false)
			novaMilisekunda()
			stari := u
			podignut := u
			podignut.IsGlobalAdmin, podignut.UpdatedAt = true, time.Now().Add(time.Second)
			prava := tudjiRacun(t, podignut)
			primi(t, c, []ledger.Version{prava})
			novaMilisekunda()
			kad := time.Now()
			stari.LastLoginAt = &kad
			prijava := tudjiRacun(t, stari)
			primi(t, c, []ledger.Version{prijava})
			if v := odlucujeO(t, c, u); v.VersionID != prava.VersionID || prijava.VersionID < prava.VersionID {
				t.Fatalf("odlučuje %s, a treba izmjena %s ispred prijave %s", v.VersionID, prava.VersionID, prijava.VersionID)
			}
			podignut.Phone, podignut.UpdatedAt = "099 3", time.Now().Add(100*time.Hour)
			primi(t, c, []ledger.Version{izBuducnosti(t, EntityUsers, u.ID.String(), 1, versionOfUser(podignut))})
			obnovi(t, c)
			jedinaCeka(t, c, prava)
			if zast := stupacRacuna(t, c, u.ID, "is_global_admin"); zast != "0" {
				t.Errorf("zastavica %q vrijedi bez potvrde", zast)
			}
		})
	}
}

// izmjenaIspredSata je izmjena računa s računala kojem je sat pet minuta ispred
func izmjenaIspredSata(t *testing.T, u models.User) ledger.Version {
	t.Helper()
	kad := time.Now().Add(5 * time.Minute).Truncate(time.Millisecond)
	v := verzijaRacuna(t, u, kad, kad, 1, func(u *models.User) { u.Phone = telefon })
	v.NodeID = laptopMreze
	return v
}

// Kad sat računala s ključem kasni za primljenom izmjenom, verzija kojom ono
// isključen račun ostavlja isključenim svejedno odlučuje o računu.
func TestVerzijaKljucaIzaIzmjeneIspredSata(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.iskljuci(t, g.k)
	g.opozovi(t)
	izmjena := izmjenaIspredSata(t, *korisnikNa(t, g.laptop, g.u.ID))
	izmjena.Supersedes = zadnjaVerzijaRacuna(t, g.laptop, g.u.ID).VersionID
	primi(t, g.k, []ledger.Version{izmjena})
	nuzno(t, OdbijZastarjele(ctxRaz, g.k.db, g.k.rec, g.m.potpis, []ledger.Version{izmjena}))
	if v := odlucujeO(t, g.k, g.u); v.NodeID != racunaloSKljucem || v.VersionID < izmjena.VersionID {
		t.Errorf("o računu odlučuje verzija %s s računala %s", v.VersionID, v.NodeID)
	}
	if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "prava/0" {
		t.Errorf("na računalu s ključem %q, a treba isključen", ima)
	}
}

// Oduzimanje prava na računalu kojem sat kasni za primljenom izmjenom računa
// vrijedi i poslije obnove iz knjige.
func TestOduzimanjeIzaIzmjeneIspredSata(t *testing.T) {
	c, u := uredSRacunom(t, false)
	izmjena := izmjenaIspredSata(t, u)
	primi(t, c, []ledger.Version{izmjena})
	r := NewUserRepository(c.db, c.rec)
	nuzno(t, uTransakciji2(c, func(tx *sql.Tx) error { return r.oduzmiRacunu(ctxRaz, tx, u.ID.String(), true, true) }))
	pokreniIznova(t, c)
	if ukljucen, broj := stupacRacuna(t, c, u.ID, "is_active"), stupacRacuna(t, c, u.ID, "phone"); ukljucen != "0" || broj != telefon {
		t.Errorf("uključen %q, telefon %q", ukljucen, broj)
	}
	if v := odlucujeO(t, c, u); v.VersionID <= izmjena.VersionID {
		t.Errorf("odlučuje i dalje primljena izmjena")
	}
}

// Ispravak računa iza kojeg u knjizi stoji samo prijava sa starim podacima nije
// nestao: program ga pokazuje, pa ga nitko ne mora pregledati.
func TestIspravakRacunaIspodPrijaveVrijedi(t *testing.T) {
	c, u := uredSRacunom(t, false)
	sad := time.Now()
	prijava := verzijaRacuna(t, u, sad.Add(2*time.Hour), u.UpdatedAt, 1, func(u *models.User) { u.LastLoginAt = &sad })
	ispravak := verzijaRacuna(t, u, sad.Add(time.Second), sad.Add(time.Second), 2, func(u *models.User) { u.Phone = telefon })
	ispravak.Supersedes = prijava.VersionID
	primi(t, c, []ledger.Version{prijava, ispravak})
	noviUpisAutora(t, c)
	if broj := stupacRacuna(t, c, u.ID, "phone"); broj != telefon {
		t.Fatalf("telefon %q", broj)
	}
	if n := nestaliNa(t, c); len(n) != 0 {
		t.Errorf("na popisu %+v", n)
	}
	if n, err := c.rec.NepregledaniIspravci(ctxRaz); len(n) != 0 || err != nil {
		t.Errorf("nepregledani %+v: %v", n, err)
	}
	if err := c.rec.OznaciPregledanim(ctxRaz, ispravak.VersionID, "Ana Anić"); !errors.Is(err, ledger.ErrNijeNestao) {
		t.Errorf("oznaka pregledanog: %v", err)
	}
}
