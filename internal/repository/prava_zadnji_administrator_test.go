package repository

// Potvrda promjene prava nakon koje nitko ne bi imao upravu. Imena su
// izmišljena.

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// cekaZa je promjena računa ili dužnosti zapis koja na računalu c čeka
func cekaZa(t *testing.T, c *cvor, zapis uuid.UUID) string {
	t.Helper()
	for _, p := range cekaju(t, c) {
		if p.Zapis == zapis.String() {
			return p.VersionID
		}
	}
	t.Fatalf("%s: za %s ništa ne čeka", c.ime, zapis)
	return ""
}

// uzDrugogAdministratora: na računalu c upravu ima i netko drugi, pa se
// oduzimanje smije potvrditi. Račun je mimo knjige, kao i ostali oslonac.
func uzDrugogAdministratora(t *testing.T, c *cvor) {
	t.Helper()
	uBazi(t, c, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
}

func TestZadnjiAdministratorOstaje(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	uBazi(t, k, `UPDATE users SET is_global_admin = 0`)
	a := noviAdmin("aadmin")
	nuzno(t, m.racuni(k).CreateUser(&a, nil))
	posalji(t, k, b)
	n := noviAdmin("nnovi")
	nuzno(t, m.racuni(b).CreateUser(&n, nil))
	x, err := m.racuni(b).GetUserByID(a.ID)
	nuzno(t, err)
	x.IsGlobalAdmin = false
	nuzno(t, m.racuni(b).UpdateUser(x))
	posalji(t, b, k)

	oduzimanje, davanje := cekaZa(t, k, a.ID), cekaZa(t, k, n.ID)
	potvrdi := func(verzija string) error {
		return PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, verzija, tkoOdlucuje)
	}
	potvrda := func() int {
		return brojRedaka(t, k.db, `SELECT COUNT(*) FROM record_versions WHERE entity = ?`, EntityPotvrdePrava)
	}
	prije := potvrda()
	if err := potvrdi(oduzimanje); !errors.Is(err, ErrZadnjiAdministrator) {
		t.Fatalf("oduzimanje zadnjem administratoru: %v", err)
	}
	if z := stupacRacuna(t, k, a.ID, "is_global_admin"); z != "1" || potvrda() != prije || cekaZa(t, k, a.ID) != oduzimanje {
		t.Errorf("odbijena potvrda ostavila je trag: zastavica %q, potvrda %d, bilo %d", z, potvrda(), prije)
	}

	nuzno(t, potvrdi(davanje))
	nuzno(t, potvrdi(oduzimanje))
	if z, nova := stupacRacuna(t, k, a.ID, "is_global_admin"), stupacRacuna(t, k, n.ID, "is_global_admin"); z != "0" || nova != "1" {
		t.Errorf("nakon predaje uprave: stari %q, novi %q", z, nova)
	}
}

func TestTkoStalnoImaUpravu(t *testing.T) {
	za := time.Now().Add(time.Hour)
	for ime, sl := range map[string]struct {
		uloga      models.Role
		rok        *time.Time
		zastavica  bool
		iskljucen  bool
		opozvana   bool
		privremena bool
		ima        bool
	}{
		"zastavica":              {uloga: models.RoleGuest, zastavica: true, ima: true},
		"isključen račun":        {uloga: models.RoleNationalLeader, zastavica: true, iskljucen: true},
		"dužnost uprave":         {uloga: models.RoleNationalLeader, ima: true},
		"dužnost uprave s rokom": {uloga: models.RoleNationalLeader, rok: &za},
		"opozvana dužnost":       {uloga: models.RoleNationalLeader, opozvana: true},
		"privremena bez roka":    {uloga: models.RoleNationalLeader, privremena: true},
		"dužnost bez uprave":     {uloga: models.RoleGuest},
	} {
		t.Run(ime, func(t *testing.T) {
			c := noviCvor(t, laptopMreze)
			uBazi(t, c, `UPDATE users SET is_global_admin = 0`)
			racuni := NewUserRepository(c.db, c.rec)
			u := noviRacun("ppetric")
			u.IsGlobalAdmin = sl.zastavica
			nuzno(t, racuni.CreateUser(&u, nil))
			d := models.Duty{UserID: u.ID, Role: sl.uloga, ScopeType: models.ScopeAll, Title: "Dužnost", ExpiresAt: sl.rok, IsTemporary: sl.privremena}
			nuzno(t, racuni.AddDuty(&d))
			if sl.opozvana {
				uBazi(t, c, `UPDATE duties SET is_active = 0 WHERE id = ?`, d.ID.String())
			}
			if sl.iskljucen {
				uBazi(t, c, `UPDATE users SET is_active = 0 WHERE id = ?`, u.ID.String())
			}
			tx, err := c.db.Begin()
			nuzno(t, err)
			defer tx.Rollback()
			if ima, err := imaAdministratora(ctxRaz, tx); err != nil || ima != sl.ima {
				t.Errorf("ima upravu %v, očekivano %v (%v)", ima, sl.ima, err)
			}
			err = ostajeAdministrator(ctxRaz, tx)
			if errors.Is(err, ErrZadnjiAdministrator) == sl.ima {
				t.Errorf("ostaje administrator: %v", err)
			}
		})
	}
}

// Kad upravu ni prije odluke nitko nije imao stalno, promjena se potvrđuje.
func TestPotvrdaBezStalnogAdministratora(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	uBazi(t, k, `UPDATE users SET is_global_admin = 0`)
	u := noviRacun("ppetric")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	posalji(t, k, b)
	sutra := time.Now().Add(24 * time.Hour)
	d := upravaZa(u.ID)
	d.IsTemporary, d.ExpiresAt = true, &sutra
	nuzno(t, m.racuni(b).AddDuty(&d))
	posalji(t, b, k)
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cekaZa(t, k, d.ID), tkoOdlucuje))
	if !aktivnaDuznost(t, k, d.ID, u.ID) {
		t.Error("potvrđena dužnost nije na površini")
	}
}
