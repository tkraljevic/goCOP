package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Zakašnjele promjene prava (apply_potvrda_kasne.go): računalo koje dugo nije
// bilo na mreži javi se s promjenom o kojoj je računalo s ključem u međuvremenu
// odlučilo ne znajući za nju.

// mrezaSUpravom je mreža triju računala u kojoj i osnovni račun ima upravu, pa
// oduzimanje na drugom računu nije oduzimanje zadnjem administratoru
func mrezaSUpravom(t *testing.T, jos ...string) (m mrezaRacunala, k, laptop, ured *cvor) {
	t.Helper()
	m = novaMreza(t, append([]string{laptopMreze, treceRacunalo}, jos...)...)
	for _, c := range m.sva() {
		uBazi(t, c, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
	}
	return m, m.kljucem, m.ostala[0], m.ostala[1]
}

func (m mrezaRacunala) sva() []*cvor { return append([]*cvor{m.kljucem}, m.ostala...) }

// stupciSvugdje: račun na svim računalima ima zadane vrijednosti
func (m mrezaRacunala) stupciSvugdje(t *testing.T, kada string, u models.User, treba map[string]string) {
	t.Helper()
	for _, c := range m.sva() {
		for stupac, vrijednost := range treba {
			if ima := stupacRacuna(t, c, u.ID, stupac); ima != vrijednost {
				t.Errorf("%s, %s: %s = %q, a treba %q", kada, c.ime, stupac, ima, vrijednost)
			}
		}
	}
}

// novaMilisekunda odvaja izmjene u redoslijedu
func novaMilisekunda() { time.Sleep(3 * time.Millisecond) }

// izmijeniNa mijenja račun na jednom računalu, bez razmjene
func (m mrezaRacunala) izmijeniNa(t *testing.T, c *cvor, id uuid.UUID, f func(*models.User)) {
	t.Helper()
	novaMilisekunda()
	u, err := m.racuni(c).GetUserByID(id)
	nuzno(t, err)
	f(u)
	nuzno(t, m.racuni(c).UpdateUser(u))
	novaMilisekunda()
}

// potvrdiSve na računalu s ključem potvrđuje sve s popisa
func (m mrezaRacunala) potvrdiSve(t *testing.T) {
	t.Helper()
	for _, p := range cekaju(t, m.kljucem) {
		novaMilisekunda()
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, p.VersionID, tkoOdlucuje))
	}
	novaMilisekunda()
}

// jednaKasna traži da na računalu s ključem čeka jedna zakašnjela promjena s
// opisom, a na ostalima nijedna
func (m mrezaRacunala) jednaKasna(t *testing.T, opis string, provediva bool) PromjenaPrava {
	t.Helper()
	for _, c := range m.ostala {
		if n := len(cekaju(t, c)); n != 0 {
			t.Errorf("na računalu %s bez ključa mreže stoji %d promjena", c.ime, n)
		}
	}
	return m.jednaKasnaUzKljuc(t, opis, provediva)
}

// jednaKasnaUzKljuc je jednaKasna kad se gleda samo računalo s ključem: opoziv
// dužnosti do odluke čeka na svima
func (m mrezaRacunala) jednaKasnaUzKljuc(t *testing.T, opis string, provediva bool) PromjenaPrava {
	t.Helper()
	cc := cekaju(t, m.kljucem)
	if len(cc) != 1 || !cc[0].Kasna || cc[0].Promjene != opis || cc[0].Potvrdiva != provediva {
		t.Fatalf("na popisu %+v, a treba jedna zakašnjela promjena „%s” (provediva %v)", cc, opis, provediva)
	}
	return cc[0]
}

// kasnoOduzimanje: ured promijeni lozinku, laptop bez veze poslije toga (ili
// prije) oduzme, na K se upiše telefon i lozinka se potvrdi; laptop stigne zadnji
func kasnoOduzimanje(t *testing.T, prije bool, oduzmi func(*models.User)) (mrezaRacunala, models.User) {
	t.Helper()
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviAdmin("iva.ivic")
	u.PasswordHash = "stara"
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	if prije {
		m.izmijeniNa(t, laptop, u.ID, oduzmi)
	}
	nuzno(t, m.racuni(ured).ChangePassword(u.ID, "nova"))
	if !prije {
		m.izmijeniNa(t, laptop, u.ID, oduzmi)
	}
	novaMilisekunda()
	m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.Phone = telefon })
	razmijeniKanalom(t, []*cvor{k, ured})
	m.potvrdiSve(t)
	razmijeniKanalom(t, m.sva())
	m.pokreni(t)
	razmijeniKanalom(t, m.sva())
	return m, u
}

// Zakašnjelo oduzimanje stoji na popisu, a provođenje oduzima samo to: lozinka
// koja je u međuvremenu promijenjena ostaje.
func TestKasnoOduzimanjeSeProvodi(t *testing.T) {
	bezZastavice := func(u *models.User) { u.IsGlobalAdmin = false }
	iskljucen := func(u *models.User) { u.IsActive = false }
	oboje := func(u *models.User) { u.IsGlobalAdmin, u.IsActive = false, false }
	for ime, s := range map[string]struct {
		prije               bool
		oduzmi              func(*models.User)
		opis                string
		zastavica, ukljucen string
	}{
		"zastavica":               {false, bezZastavice, opisOduzetaZastavica, "0", "1"},
		"isključen račun":         {false, iskljucen, opisIskljucen, "1", "0"},
		"oboje":                   {false, oboje, opisOduzetaZastavica + razmakPromjena + opisIskljucen, "0", "0"},
		"zastavica prije lozinke": {true, bezZastavice, opisOduzetaZastavica, "0", "1"},
		"zastavica i lozinka": {false, func(u *models.User) { u.IsGlobalAdmin, u.PasswordHash = false, "s laptopa" },
			opisOduzetaZastavica + razmakPromjena + opisLozinke, "0", "1"},
	} {
		t.Run(ime, func(t *testing.T) {
			m, u := kasnoOduzimanje(t, s.prije, s.oduzmi)
			m.stupciSvugdje(t, "prije odluke", u, map[string]string{"is_global_admin": "1", "is_active": "1", "password_hash": "nova"})
			p := m.jednaKasna(t, s.opis, true)
			prije := brojVerzijaUKnjizi(t, m.kljucem)
			nuzno(t, PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, p.VersionID, tkoOdlucuje))
			if brojVerzijaUKnjizi(t, m.kljucem) == prije {
				t.Error("provođenje nije zapisalo novu izmjenu")
			}
			if !slices.ContainsFunc(potvrdeUKnjizi(t, m.kljucem, u.ID.String()), func(d razmjena.PotvrdaPrava) bool {
				return d.Potvrdio == tkoOdlucuje && d.Nacin == razmjena.NacinIzmjena
			}) {
				t.Error("u potvrdi izmjene ne piše tko je odlučio")
			}
			razmijeniKanalom(t, m.sva())
			m.pokreni(t)
			razmijeniKanalom(t, m.sva())
			m.istoNaSvima(t, "poslije odluke", u, map[string]string{"is_global_admin": s.zastavica, "is_active": s.ukljucen, "password_hash": "nova"})
		})
	}
}

// Odbijeno zakašnjelo oduzimanje nestaje s popisa, a prava ostaju kakva jesu.
func TestKasnoOduzimanjeSeOdbije(t *testing.T) {
	m, u := kasnoOduzimanje(t, false, func(u *models.User) { u.IsGlobalAdmin = false })
	p := m.jednaKasna(t, opisOduzetaZastavica, true)
	nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, p.VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	m.pokreni(t)
	m.istoNaSvima(t, "poslije odbijanja", u, map[string]string{"is_global_admin": "1", "is_active": "1", "password_hash": "nova"})
	if e := PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, p.VersionID, tkoOdlucuje); !errors.Is(e, ErrNemaPromjenePrava) {
		t.Errorf("odbijena promjena se još može provesti: %v", e)
	}
}

// Što administrator poslije dolaska zakašnjele promjene odluči sam vrijedi: ni
// oduzimanje pa ponovno davanje ne vraća zakašnjelu na popis.
func TestKasnaNakonVlastiteIzmjeneNijeNaPopisu(t *testing.T) {
	m, u := kasnoOduzimanje(t, false, func(u *models.User) { u.IsGlobalAdmin = false })
	m.jednaKasna(t, opisOduzetaZastavica, true)
	m.izmijeniNa(t, m.kljucem, u.ID, func(u *models.User) { u.Phone = "1" })
	m.jednaKasna(t, opisOduzetaZastavica, true) // telefon nije odluka o pravima
	for _, ima := range []bool{false, true} {
		m.izmijeniNa(t, m.kljucem, u.ID, func(u *models.User) { u.IsGlobalAdmin = ima })
		if c := cekaju(t, m.kljucem); len(c) != 0 {
			t.Errorf("poslije vlastite izmjene (zastavica %v) na popisu je %+v", ima, c)
		}
	}
}

// Zadnjem administratoru ni zakašnjelo oduzimanje ne oduzima upravu.
func TestKasnoOduzimanjeZadnjem(t *testing.T) {
	m, u := kasnoOduzimanje(t, false, func(u *models.User) { u.IsGlobalAdmin = false })
	uBazi(t, m.kljucem, `UPDATE users SET is_global_admin = 0 WHERE id = ?`, osnovaKorisnik.String())
	p := m.jednaKasna(t, opisOduzetaZastavica, true)
	if e := PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, p.VersionID, tkoOdlucuje); !errors.Is(e, ErrZadnjiAdministrator) {
		t.Errorf("zadnjem administratoru oduzeta uprava: %v", e)
	}
	if z := stupacRacuna(t, m.kljucem, u.ID, "is_global_admin"); z != "1" {
		t.Errorf("zastavica %q poslije odbijene odluke", z)
	}
	m.jednaKasna(t, opisOduzetaZastavica, true)
}

// Davanje s laptopa stigne preko ureda i potvrdi se, a laptop ga je dotad već
// sam oduzeo: njegovo oduzimanje stoji na popisu.
func TestKasnoOduzimanjePoslijeDavanja(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	razmijeniKanalom(t, []*cvor{laptop, ured})
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.Phone = telefon })
	razmijeniKanalom(t, []*cvor{k, ured})
	m.potvrdiSve(t)
	razmijeniKanalom(t, m.sva())
	m.pokreni(t)
	razmijeniKanalom(t, m.sva())
	m.jednaKasna(t, opisOduzetaZastavica, true)
}

// Zakašnjelo brisanje i opoziv dužnosti provode se kao brisanje i opoziv na
// računalu s ključem.
func TestKasnoBrisanjeIOpoziv(t *testing.T) {
	t.Run("brisanje", func(t *testing.T) {
		m, k, laptop, ured := mrezaSUpravom(t)
		u := noviAdmin("iva.ivic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		razmijeniKanalom(t, m.sva())
		novaMilisekunda()
		nuzno(t, m.racuni(laptop).DeleteUser(u.ID))
		novaMilisekunda()
		nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
		novaMilisekunda()
		razmijeniKanalom(t, []*cvor{k, ured, laptop})
		p := m.jednaKasna(t, opisObrisan, true)
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
		razmijeniKanalom(t, m.sva())
		m.pokreni(t)
		for _, c := range m.sva() {
			if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM users WHERE id = ?`, u.ID.String()); n != 0 || len(cekaju(t, c)) != 0 {
				t.Errorf("%s: računa %d, čeka %d", c.ime, n, len(cekaju(t, c)))
			}
		}
	})
	t.Run("opoziv dužnosti", func(t *testing.T) {
		m, k, laptop, ured := mrezaSUpravom(t)
		u := noviRacun("ana.anic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		do := time.Now().Add(24 * time.Hour)
		d.ExpiresAt = &do
		nuzno(t, m.racuni(k).AddDuty(&d))
		razmijeniKanalom(t, m.sva())
		novaMilisekunda()
		nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
		novaMilisekunda()
		dulje := time.Now().Add(48 * time.Hour)
		d.ExpiresAt = &dulje
		nuzno(t, m.racuni(ured).UpdateDuty(&d))
		novaMilisekunda()
		razmijeniKanalom(t, []*cvor{k, ured})
		m.potvrdiSve(t)
		razmijeniKanalom(t, m.sva())
		cc := cekaju(t, k)
		if len(cc) != 1 || !cc[0].Kasna || !cc[0].Potvrdiva || !oduzimanje(cc[0].Promjene) {
			t.Fatalf("na popisu %+v", cc)
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cc[0].VersionID, tkoOdlucuje))
		razmijeniKanalom(t, m.sva())
		m.pokreni(t)
		for _, c := range m.sva() {
			if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE id = ? AND is_active = 0 AND expires_at IS NOT NULL`, d.ID.String()); n != 1 || len(cekaju(t, c)) != 0 {
				t.Errorf("%s: opozvanih %d, čeka %d", c.ime, n, len(cekaju(t, c)))
			}
		}
	})
}

// Opoziv dužnosti ostaje na popisu i kad je računalo s ključem u međuvremenu
// toj dužnosti promijenilo ulogu unutar uprave organizacije. Na popisu piše
// uloga koja se sad oduzima.
func TestKasniOpozivUzPromjenuUloge(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	d.Role = models.RoleNationalDeputy
	kraj := time.Now().Add(24 * time.Hour)
	d.ExpiresAt = &kraj
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
	novaMilisekunda()
	dulje := time.Now().Add(48 * time.Hour)
	d.Role, d.ExpiresAt = models.RoleGlobalAdmin, &dulje
	nuzno(t, m.racuni(k).UpdateDuty(&d))
	razmijeniKanalom(t, m.sva())
	m.pokreni(t)
	if cc := cekaju(t, ured); len(cc) != 1 || cc[0].Kasna || cc[0].Promjene != opisOduzetaDuznost+models.RoleGlobalAdmin.Label() {
		t.Errorf("na računalu %s na popisu %+v, a treba opoziv koji čeka", ured.ime, cc)
	}
	p := m.jednaKasnaUzKljuc(t, opisOduzetaDuznost+models.RoleGlobalAdmin.Label(), true)
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if stoji(t, c, d) || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: dužnost vrijedi %v, čeka %d", c.ime, stoji(t, c, d), len(cekaju(t, c)))
		}
	}
}

// Sva zakašnjela oduzimanja istog računa, i njegovih dužnosti, provode se
// zajedno. Ishod je isti koji god redak s popisa bio odabran, a svaki kaže što
// će se sve provesti.
func TestKasnaOduzimanjaRacunaZajedno(t *testing.T) {
	for odabrana := range 3 {
		m, k, laptop, _ := mrezaSUpravom(t)
		u := noviAdmin("iva.ivic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(k).AddDuty(&d))
		razmijeniKanalom(t, m.sva())
		m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
		m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsActive = false })
		nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
		novaMilisekunda()
		nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
		d.IsTemporary, d.IsticeSObranom = true, true
		nuzno(t, m.racuni(k).UpdateDuty(&d))
		novaMilisekunda()
		razmijeniKanalom(t, m.sva())
		cc := cekaju(t, k)
		if len(cc) != 3 {
			t.Fatalf("na popisu %+v", cc)
		}
		for _, p := range cc {
			for _, opis := range []string{opisOduzetaZastavica, opisIskljucen, opisOduzetaDuznost + d.Role.Label()} {
				if !p.Kasna || p.Provodi != cc[0].Provodi || strings.Count(p.Provodi, opis) != 1 {
					t.Errorf("„%s” uz „%s” ne kaže da se provodi i „%s”", p.Provodi, p.Promjene, opis)
				}
			}
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cc[odabrana].VersionID, tkoOdlucuje))
		razmijeniKanalom(t, m.sva())
		m.istoNaSvima(t, "odabrano „"+cc[odabrana].Promjene+"”", u, map[string]string{"is_global_admin": "0", "is_active": "0", "password_hash": "nova"})
		for _, c := range m.sva() {
			if stoji(t, c, d) {
				t.Errorf("odabrano „%s”, %s: dužnost i dalje vrijedi", cc[odabrana].Promjene, c.ime)
			}
		}
	}
}

// Oduzimanje na drugom računu ne provodi se zajedno s odabranim, a odbijeno se
// više ne provodi.
func TestKasnaOduzimanjaSamoIstogRacuna(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	a, b := noviAdmin("iva.ivic"), noviAdmin("mato.matic")
	for _, u := range []*models.User{&a, &b} {
		nuzno(t, m.racuni(k).CreateUser(u, nil))
	}
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, a.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	m.izmijeniNa(t, laptop, a.ID, func(u *models.User) { u.IsActive = false })
	m.izmijeniNa(t, laptop, b.ID, func(u *models.User) { u.IsActive = false })
	for _, u := range []models.User{a, b} {
		nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
	}
	novaMilisekunda()
	razmijeniKanalom(t, m.sva())
	odluci := func(racun, opis string, odluka func(context.Context, *sql.DB, *ledger.Recorder, PotpisMreze, string, string) error) {
		t.Helper()
		for _, p := range cekaju(t, k) {
			if p.Zapis == racun && strings.Contains(p.Promjene, opis) {
				nuzno(t, odluka(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
				return
			}
		}
		t.Fatalf("na popisu nema „%s”", opis)
	}
	odluci(a.ID.String(), opisIskljucen, OdbijPromjenuPrava)
	odluci(a.ID.String(), opisOduzetaZastavica, PotvrdiPromjenuPrava)
	razmijeniKanalom(t, m.sva())
	m.stupciSvugdje(t, "poslije odluka", a, map[string]string{"is_global_admin": "0", "is_active": "1"})
	m.stupciSvugdje(t, "poslije odluka", b, map[string]string{"is_global_admin": "1", "is_active": "1"})
	if cc := cekaju(t, k); len(cc) != 1 || cc[0].Zapis != b.ID.String() {
		t.Errorf("na popisu %+v", cc)
	}
}

// Zakašnjela lozinka stoji na popisu, ali se ne može provesti: vratila bi
// staro. Može se odbiti.
func TestKasnaLozinkaSamoSeOdbije(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviAdmin("iva.ivic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.PasswordHash = "s laptopa" })
	m.izmijeniNa(t, ured, u.ID, func(u *models.User) { u.IsActive = false })
	razmijeniKanalom(t, []*cvor{k, ured})
	m.potvrdiSve(t)
	razmijeniKanalom(t, m.sva())
	p := m.jednaKasna(t, opisLozinke, false)
	if e := PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje); !errors.Is(e, ErrNemaPromjenePrava) {
		t.Errorf("zakašnjela lozinka provedena: %v", e)
	}
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	m.istoNaSvima(t, "poslije odbijanja", u, map[string]string{"is_active": "0", "password_hash": u.PasswordHash})
}

// Promjena koja je bila na popisu kad je odlučeno o novijoj izmjeni nije
// zakasnila: administrator ju je vidio. Ni ranije odbijena izmjena to ne mijenja.
func TestVidjenaPromjenaNijeKasna(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviAdmin("iva.ivic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	nuzno(t, m.racuni(ured).ChangePassword(u.ID, "prva"))
	novaMilisekunda()
	razmijeniKanalom(t, []*cvor{k, ured})
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaCeka(t, k, zadnjaVerzijaRacuna(t, ured, u.ID)).VersionID, tkoOdlucuje))
	razmijeniKanalom(t, []*cvor{k, ured})
	nuzno(t, m.racuni(ured).ChangePassword(u.ID, "druga"))
	razmijeniKanalom(t, m.sva())
	druga := zadnjaVerzijaRacuna(t, ured, u.ID)
	if n := len(cekaju(t, k)); n != 2 {
		t.Fatalf("na popisu %d promjena, a trebaju oduzimanje i lozinka", n)
	}
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, druga.VersionID, tkoOdlucuje))
	if c := cekaju(t, k); len(c) != 0 {
		t.Errorf("promjena koja je bila na popisu prikazuje se kao zakašnjela: %+v", c)
	}
}

// Kad ključ mreže drže dva računala, zakašnjela promjena stoji na oba, i na onom
// koje nije odlučilo: odluku je moglo donijeti i računalo koje ključ više nema.
// Bez ključa stoji samo na onom koje je odlučilo. Kad jedno provede isto
// oduzimanje, nestane i na drugom.
func TestKasnaUzDvaKljuca(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t, "laptop-sljuka")
	cetvrto := m.ostala[2]
	u := noviAdmin("iva.ivic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	nuzno(t, m.racuni(cetvrto).ChangePassword(u.ID, "nova"))
	novaMilisekunda()
	razmijeniKanalom(t, []*cvor{ured, cetvrto})
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, ured.db, ured.rec, m.potpis, zadnjaVerzijaRacuna(t, cetvrto, u.ID).VersionID, tkoOdlucuje))
	razmijeniKanalom(t, []*cvor{k, ured, cetvrto})
	razmijeniKanalom(t, m.sva())
	if c := cekaju(t, ured); len(c) != 1 || !c[0].Kasna {
		t.Errorf("na računalu koje je odlučilo stoji %+v", c)
	}
	if c := cekaju(t, k); len(c) != 0 {
		t.Errorf("na računalu koje nije odlučilo stoji %+v", c)
	}
	if naUredu, naK := m.cekajuUzKljuc(t, ured), m.cekajuUzKljuc(t, k); len(naUredu) != 1 || len(naK) != 1 {
		t.Errorf("uz ključ na oba računala: na onom koje je odlučilo %d, na drugom %d, a treba po jedna", len(naUredu), len(naK))
	}
	m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	razmijeniKanalom(t, m.sva())
	if naUredu, naK := m.cekajuUzKljuc(t, ured), m.cekajuUzKljuc(t, k); len(naUredu)+len(naK) != 0 {
		t.Errorf("poslije oduzimanja: na onom koje je odlučilo %+v, na drugom %+v", naUredu, naK)
	}
	m.istoNaSvima(t, "poslije oduzimanja", u, map[string]string{"is_global_admin": "0", "password_hash": "nova"})
}

// cekajuUzKljuc su promjene koje čekaju na računalu c dok ono drži ključ mreže
func (m mrezaRacunala) cekajuUzKljuc(t *testing.T, c *cvor) []PromjenaPrava {
	t.Helper()
	ceka, _, err := PromjenePrava(ctxRaz, c.db, c.rec, m.potpis, 10)
	nuzno(t, err)
	return ceka
}

// Računalo koje je preuzelo ključ mreže vidi zakašnjelo oduzimanje i kad je
// prije njega odlučilo drugo računalo, i smije ga provesti ili odbiti.
func TestKasnaNakonSelidbeKljuca(t *testing.T) {
	for naziv, s := range map[string]struct {
		odluka    func(context.Context, *sql.DB, *ledger.Recorder, PotpisMreze, string, string) error
		zastavica string
	}{"provedi": {PotvrdiPromjenuPrava, "0"}, "odbij": {OdbijPromjenuPrava, "1"}} {
		t.Run(naziv, func(t *testing.T) {
			m, k, laptop, ured := mrezaSUpravom(t)
			u := noviAdmin("iva.ivic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, m.sva())
			m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
			nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
			novaMilisekunda()
			razmijeniKanalom(t, []*cvor{k, ured})
			_, err := PotpisiStanjePrava(ctxRaz, ured.db, ured.rec, m.potpis) // ured je preuzeo ključ
			nuzno(t, err)
			razmijeniKanalom(t, []*cvor{laptop, ured})
			pokreniIznova(t, ured)
			if n := len(cekaju(t, ured)); n != 0 {
				t.Errorf("bez ključa mreže na popisu stoji %d promjena", n)
			}
			cc := m.cekajuUzKljuc(t, ured)
			if len(cc) != 1 || !cc[0].Kasna || cc[0].Provodi != opisOduzetaZastavica {
				t.Fatalf("na računalu koje je preuzelo ključ stoji %+v", cc)
			}
			nuzno(t, s.odluka(ctxRaz, ured.db, ured.rec, m.potpis, cc[0].VersionID, tkoOdlucuje))
			if cc = m.cekajuUzKljuc(t, ured); len(cc) != 0 {
				t.Errorf("poslije odluke još stoji %+v", cc)
			}
			razmijeniKanalom(t, m.sva())
			m.istoNaSvima(t, naziv, u, map[string]string{"is_global_admin": s.zastavica, "password_hash": "nova"})
		})
	}
}

// Zakašnjelo oduzimanje vidi se na računalu koje sad drži ključ i kad je to
// računalo prije zadnje odluke starog već nešto upisalo ili potpisalo, i kad se
// ključ vratio na staro.
func TestKasnaUzPovijestSelidbe(t *testing.T) {
	for ime, naUredu := range map[string]func(t *testing.T, m mrezaRacunala, ured *cvor, drugi models.User){
		"tuđa odluka upisana kao svoja": func(t *testing.T, _ mrezaRacunala, ured *cvor, _ models.User) {
			var id, sadrzaj string
			nuzno(t, ured.db.QueryRow(`SELECT entity_id, payload FROM record_versions WHERE entity = ? LIMIT 1`, EntityPotvrdePrava).Scan(&id, &sadrzaj))
			nuzno(t, uTransakciji2(ured, func(tx *sql.Tx) error {
				_, err := ured.rec.RecordPotpisan(ctxRaz, tx, EntityPotvrdePrava, id, json.RawMessage(sadrzaj))
				return err
			}))
		},
		"svoj potpis prije zadnje razmjene": func(t *testing.T, m mrezaRacunala, ured *cvor, drugi models.User) {
			m.izmijeniNa(t, ured, drugi.ID, func(u *models.User) { u.IsActive = false })
			_, err := PotpisiStanjePrava(ctxRaz, ured.db, ured.rec, m.potpis)
			nuzno(t, err)
		},
	} {
		t.Run(ime, func(t *testing.T) {
			m, k, laptop, ured := mrezaSUpravom(t)
			u, drugi := noviAdmin("iva.ivic"), noviAdmin("mato.matic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			nuzno(t, m.racuni(k).CreateUser(&drugi, nil))
			razmijeniKanalom(t, m.sva())
			naUredu(t, m, ured, drugi)
			m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
			nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
			razmijeniKanalom(t, []*cvor{k, ured})
			_, err := PotpisiStanjePrava(ctxRaz, ured.db, ured.rec, m.potpis)
			nuzno(t, err)
			razmijeniKanalom(t, m.sva())
			if cc := m.cekajuUzKljuc(t, ured); len(cc) != 1 || !cc[0].Kasna || cc[0].Provodi != opisOduzetaZastavica {
				t.Errorf("na računalu koje je preuzelo ključ stoji %+v", cc)
			}
		})
	}
	t.Run("ključ se vrati", func(t *testing.T) {
		m, k, laptop, ured := mrezaSUpravom(t)
		u := noviAdmin("iva.ivic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		razmijeniKanalom(t, m.sva())
		m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsActive = false })
		r := NewUserRepository(ured.db, ured.rec)
		r.PostaviPotpisMreze(m.potpis)
		nuzno(t, r.ChangePassword(u.ID, "nova"))
		razmijeniKanalom(t, []*cvor{k, ured})
		razmijeniKanalom(t, m.sva())
		if cc := m.cekajuUzKljuc(t, k); len(cc) != 1 || !cc[0].Kasna || cc[0].Provodi != opisIskljucen {
			t.Errorf("na računalu kojem se ključ vratio stoji %+v", cc)
		}
	})
}

// Računalo koje poslije preuzme ključ dobilo je promjenu s laptopa prije izmjene
// na starom, koje za nju nije znalo. Promjena je ipak na popisu. Nema je kad je
// staro za nju znalo.
func TestKasnaStiglaBuducemPrije(t *testing.T) {
	for ime, znalo := range map[string]bool{"staro nije znalo": false, "staro je znalo": true} {
		t.Run(ime, func(t *testing.T) {
			m, k, laptop, ured := mrezaSUpravom(t)
			u := noviRacun("iva.ivic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, m.sva())
			d := upravaZa(u.ID)
			if !znalo {
				nuzno(t, m.racuni(k).AddDuty(&d))
				razmijeniKanalom(t, m.sva())
			}
			m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsActive = false })
			posaljiKanalom(t, laptop, ured, "")
			if znalo {
				posaljiKanalom(t, laptop, k, "")
			}
			m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = true, "nova" })
			if znalo { // račun tek sad dobije upravu, a isključenje je već poništeno
				nuzno(t, m.racuni(k).AddDuty(&d))
			}
			posaljiKanalom(t, k, ured, "")
			razmijeniKanalom(t, m.sva())
			_, err := PotpisiStanjePrava(ctxRaz, ured.db, ured.rec, m.potpis)
			nuzno(t, err)
			cc := m.cekajuUzKljuc(t, ured)
			if znalo && len(cc) != 0 || !znalo && (len(cc) != 1 || !cc[0].Kasna || cc[0].Provodi != opisIskljucen) {
				t.Fatalf("na računalu koje je preuzelo ključ stoji %+v", cc)
			}
			if !znalo {
				nuzno(t, PotvrdiPromjenuPrava(ctxRaz, ured.db, ured.rec, m.potpis, cc[0].VersionID, tkoOdlucuje))
				razmijeniKanalom(t, m.sva())
				m.istoNaSvima(t, "poslije provedbe", u, map[string]string{"is_active": "0", "password_hash": "nova"})
			}
		})
	}
}

// Dok o istom računu čeka druga promjena, zakašnjelo oduzimanje se ne provodi.
func TestKasnaDokDrugaCeka(t *testing.T) {
	m, u := kasnoOduzimanje(t, false, func(u *models.User) { u.IsGlobalAdmin = false })
	k, ured := m.kljucem, m.ostala[1]
	kasna := m.jednaKasna(t, opisOduzetaZastavica, true)
	nuzno(t, m.racuni(ured).ChangePassword(u.ID, "novija"))
	razmijeniKanalom(t, m.sva())
	if e := PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, kasna.VersionID, tkoOdlucuje); !errors.Is(e, ErrRacunCekaPotvrdu) {
		t.Errorf("oduzimanje provedeno dok čeka druga promjena: %v", e)
	}
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, zadnjaVerzijaRacuna(t, ured, u.ID).VersionID, tkoOdlucuje))
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, kasna.VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	m.istoNaSvima(t, "poslije obje odluke", u, map[string]string{"is_global_admin": "0", "password_hash": "nova"})
}

// zadnjaVerzijaRacuna je zadnja verzija računa u knjizi računala c
func zadnjaVerzijaRacuna(t *testing.T, c *cvor, id uuid.UUID) ledger.Version {
	t.Helper()
	v, err := c.rec.Latest(ctxRaz, EntityUsers, id.String())
	nuzno(t, err)
	return *v
}

// Greška pri čitanju ili upisu ide dalje: popis nije prazan samo zato što se
// ne da pročitati
func TestKasnaGreskaIdeDalje(t *testing.T) {
	m, u := kasnoOduzimanje(t, false, func(u *models.User) { u.IsGlobalAdmin = false })
	k := m.kljucem
	m.jednaKasna(t, opisOduzetaZastavica, true)
	r := &UserRepository{rec: k.rec, potpis: m.potpis}
	nuzno(t, uTransakciji(t, k, func(tx *sql.Tx) error {
		if err := r.oduzmiRacunu(ctxRaz, tx, uuid.NewString(), true, false); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("oduzimanje računu kojeg nema: %v", err)
		}
		return nil
	}))
	uBazi(t, k, `ALTER TABLE users RENAME COLUMN updated_at TO x`)
	nuzno(t, uTransakciji(t, k, func(tx *sql.Tx) error {
		if err := r.oduzmiRacunu(ctxRaz, tx, u.ID.String(), true, false); err == nil {
			t.Error("oduzimanje bez greške, a računi se ne daju mijenjati")
		}
		return nil
	}))
	if ceka, _, err := PromjenePrava(ctxRaz, k.db, k.rec, nil, 10); err == nil {
		t.Errorf("popis bez greške, a računi se ne daju pročitati: %+v", ceka)
	}
	nuzno(t, k.db.Close())
	if _, err := kasnePromjeneBaze(ctxRaz, k.db, k.rec, nil, m.potpis.kljuc.Public); err == nil {
		t.Error("popis bez greške, a baza je zatvorena")
	}
}
