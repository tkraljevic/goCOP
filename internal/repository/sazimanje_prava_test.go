package repository

// Sažimanje knjige uz promjenu prava koja čeka ili je odbijena. Imena su
// izmišljena.

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Račun i dužnost o čijoj se promjeni prava još odlučuje, ili je odbijena,
// ostaju na svakom računalu i nakon sažimanja i ponovnog pokretanja. Običan
// račun nema potpisanu potvrdu, pa mu prava nosi samo prva verzija.
func TestSazimanjeUzPromjenuPrava(t *testing.T) {
	for _, odbijena := range []bool{false, true} {
		m := novaMreza(t, laptopMreze, treceRacunalo)
		k, b := m.kljucem, m.ostala[0]
		svi := append([]*cvor{k}, m.ostala...)
		u, x := noviRacun("aanic"), noviRacun("bbanic")
		for _, r := range []*models.User{&u, &x} {
			nuzno(t, m.racuni(k).CreateUser(r, nil))
		}
		d, dx := upravaZa(x.ID), upravaZa(u.ID)
		for _, r := range []*models.Duty{&d, &dx} {
			r.Role, r.ScopeType, r.Title = models.RoleGuest, models.ScopeAll, "Gost"
			nuzno(t, m.racuni(k).AddDuty(r))
		}
		m.razmijeniSve(t)
		for _, c := range svi {
			_, err := c.db.Exec(`UPDATE record_versions SET created_at = ? WHERE entity IN (?, ?)`,
				time.Now().UTC().AddDate(0, 0, -200), EntityUsers, EntityDuties)
			nuzno(t, err)
		}
		r, err := m.racuni(b).GetUserByID(u.ID)
		nuzno(t, err)
		r.IsGlobalAdmin = true
		nuzno(t, m.racuni(b).UpdateUser(r))
		nd, err := m.racuni(b).GetDuty(d.ID)
		nuzno(t, err)
		nd.Role = models.RoleGlobalAdmin
		nuzno(t, m.racuni(b).UpdateDuty(nd))
		m.razmijeniSve(t)
		if odbijena {
			for _, id := range cekajuVerzije(t, k) {
				nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, id, tkoOdlucuje))
			}
			m.razmijeniSve(t)
		}
		for _, c := range svi { // drugi rad, da stara verzija nije zadnja u kanalu
			y := noviRacun("drugi-" + c.ime)
			nuzno(t, m.racuni(c).CreateUser(&y, nil))
		}
		m.razmijeniSve(t)
		for _, c := range svi {
			n, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().AddDate(0, 0, -90))
			nuzno(t, err)
			_, err = ReplaySurface(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			zastavica, uloga := "0", string(models.RoleGuest)
			if c == b && !odbijena {
				zastavica, uloga = "1", string(models.RoleGlobalAdmin)
			}
			if z := stupacRacuna(t, c, u.ID, "is_global_admin"); z != zastavica || ulogaDuznosti(t, c, d.ID) != uloga ||
				!duznostUPovrsini(t, c, dx.ID) {
				t.Errorf("odbijena %v, %s: sažeto %d, zastavica %q, uloga %s, dužnost računa %v",
					odbijena, c.ime, n, z, ulogaDuznosti(t, c, d.ID), duznostUPovrsini(t, c, dx.ID))
			}
		}
	}
}

// Računalo na kojem je promjena prava nastala sažme knjigu prije odluke, a
// administrator promjenu zatim odbije. Računu ostaje ranije promijenjena
// lozinka, a dužnosti ranija uloga, na oba računala. Razmjena ide po granici,
// jer bi slanje cijele knjige vratilo ono što je sažimanje obrisalo.
func TestSazimanjePrijeOdlukeNaIzvoru(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	razmijeni := func() {
		posaljiKanalom(t, b, k, "")
		posaljiKanalom(t, k, b, "")
	}
	u, x := noviRacun("aanic"), noviRacun("bbanic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).CreateUser(&x, nil))
	d := upravaZa(x.ID)
	d.Role, d.Title = models.RoleGuest, "Gost"
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeni()
	nd, err := m.racuni(b).GetDuty(d.ID)
	nuzno(t, err)
	for _, uprava := range []bool{false, true} {
		m.izmijeniRacun(t, b, u.ID, func(r *models.User) { r.PasswordHash, r.IsGlobalAdmin = "nova", uprava })
		nd.Role = map[bool]models.Role{false: models.RoleSectionLeader, true: models.RoleGlobalAdmin}[uprava]
		nuzno(t, m.racuni(b).UpdateDuty(nd))
	}
	y := noviRacun("drugi") // da zadnja verzija u kanalu nije od ovih zapisa
	nuzno(t, m.racuni(b).CreateUser(&y, nil))
	razmijeni()
	_, err = SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	ceka := cekajuVerzije(t, k)
	if len(ceka) != 2 {
		t.Fatalf("čeka %d promjena, treba 2", len(ceka))
	}
	for _, id := range ceka {
		nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, id, tkoOdlucuje))
	}
	razmijeni()
	for _, c := range []*cvor{k, b} {
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		z, l, r := stupacRacuna(t, c, u.ID, "is_global_admin"), stupacRacuna(t, c, u.ID, "password_hash"), ulogaDuznosti(t, c, d.ID)
		if z != "0" || l != "nova" || r != string(models.RoleSectionLeader) {
			t.Errorf("%s: zastavica %q, lozinka promijenjena %v, uloga %q", c.ime, z, l == "nova", r)
		}
	}
}

// Knjiga je sažeta dok je račun još bio običan, a tek poslije dobije upravu.
// Ranija promjena lozinke tada počne čekati odluku. Kako god administrator
// odluči, račun i dužnost ostaju i lozinka je ista na sva tri računala, i kad
// je knjigu saželo računalo s ključem.
func TestSazimanjePrijeUprave(t *testing.T) {
	for sazima := range 3 {
		for _, potvrdi := range []bool{false, true} {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k, b := m.kljucem, m.ostala[0]
			svi := append([]*cvor{k}, m.ostala...)
			u := noviRacun("aanic")
			u.PasswordHash = "pocetna"
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, svi)
			nuzno(t, m.racuni(b).ChangePassword(u.ID, "nova"))
			for _, c := range []*cvor{k, b} { // da ta verzija nije zadnja u kanalu
				y := noviRacun("drugi-" + c.ime)
				nuzno(t, m.racuni(c).CreateUser(&y, nil))
			}
			razmijeniKanalom(t, svi)
			c, rok := svi[sazima], time.Now().Add(time.Hour)
			najava, err := ZaSazimanje(ctxRaz, c.db, c.rec, rok)
			nuzno(t, err)
			obrisano, err := SazmiKnjigu(ctxRaz, c.db, c.rec, rok)
			if err != nil || obrisano != 0 || najava != 0 {
				t.Errorf("%s: najavljeno %d, obrisano %d, %v", c.ime, najava, obrisano, err)
			}
			d := upravaZa(u.ID)
			nuzno(t, m.racuni(k).AddDuty(&d))
			razmijeniKanalom(t, svi)
			m.pokreni(t)
			razmijeniKanalom(t, svi)
			for _, id := range cekajuVerzije(t, k) {
				if potvrdi {
					nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, id, tkoOdlucuje))
				} else {
					nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, id, tkoOdlucuje))
				}
			}
			razmijeniKanalom(t, svi)
			m.pokreni(t)
			lozinka := stupacRacuna(t, k, u.ID, "password_hash")
			for _, x := range svi {
				l, uloga := stupacRacuna(t, x, u.ID, "password_hash"), ulogaDuznosti(t, x, d.ID)
				if l == "" || l != lozinka || uloga != string(d.Role) || len(cekajuVerzije(t, x)) != 0 {
					t.Errorf("sažeo %s, potvrđeno %v, %s: lozinka %q, uloga %q, čeka %d", c.ime, potvrdi, x.ime, l, uloga, len(cekajuVerzije(t, x)))
				}
			}
		}
	}
}

// razmijeniKanalom šalje svakom računalu samo ono što po granici još nema
func razmijeniKanalom(t *testing.T, svi []*cvor) {
	t.Helper()
	for range 2 {
		for _, a := range svi {
			for _, b := range svi {
				if a != b {
					posaljiKanalom(t, a, b, "")
				}
			}
		}
	}
}
