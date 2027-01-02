package repository

// Odluka o promjeni s drugog računala vrijedi i kad je isti zapis poslije te
// promjene spremljen na računalu s ključem mreže. Imena su izmišljena.

import (
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// istoNaSvima: na svim računalima stupci računa su kakvi trebaju i ništa ne
// čeka
func (m mrezaRacunala) istoNaSvima(t *testing.T, kada string, u models.User, treba map[string]string) {
	t.Helper()
	for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
		for stupac, vrijednost := range treba {
			if ima := stupacRacuna(t, c, u.ID, stupac); ima != vrijednost {
				t.Errorf("%s, %s: %s = %q, a treba %q", kada, c.ime, stupac, ima, vrijednost)
			}
		}
		if ceka := cekaju(t, c); len(ceka) != 0 {
			t.Errorf("%s, %s: čeka %+v", kada, c.ime, ceka)
		}
	}
}

func TestPotvrdaOstajeNakonPokretanja(t *testing.T) {
	prijava := func(m mrezaRacunala, u models.User) error { return m.racuni(m.kljucem).MarkLogin(u.ID, time.Now()) }
	for ime, s := range map[string]struct {
		admin    bool
		promjena func(r *UserRepository, u *models.User) error
		naKljucu func(m mrezaRacunala, u models.User) error
		treba    map[string]string
	}{
		"dodjela": {false, func(r *UserRepository, u *models.User) error { u.IsGlobalAdmin = true; return r.UpdateUser(u) },
			prijava, map[string]string{"is_global_admin": "1", "password_hash": "pocetna"}},
		"oduzimanje": {true, func(r *UserRepository, u *models.User) error { u.IsGlobalAdmin = false; return r.UpdateUser(u) },
			prijava, map[string]string{"is_global_admin": "0", "is_active": "1"}},
		"isključenje": {true, func(r *UserRepository, u *models.User) error { u.IsActive = false; return r.UpdateUser(u) },
			prijava, map[string]string{"is_active": "0", "is_global_admin": "1"}},
		"brisanje": {true, func(r *UserRepository, u *models.User) error { return r.DeleteUser(u.ID) },
			prijava, map[string]string{"username": ""}},
		"lozinka": {true, func(r *UserRepository, u *models.User) error { return r.ChangePassword(u.ID, "nova") },
			prijava, map[string]string{"password_hash": "nova", "is_global_admin": "1"}},
		"lozinka, a telefon promijenjen uz ključ": {true, func(r *UserRepository, u *models.User) error { return r.ChangePassword(u.ID, "nova") },
			func(m mrezaRacunala, u models.User) error {
				u.Phone = "12"
				return m.racuni(m.kljucem).UpdateUser(&u)
			}, map[string]string{"password_hash": "nova", "phone": "12", "is_global_admin": "1"}},
		"dodjela, a lozinka promijenjena uz ključ": {false,
			func(r *UserRepository, u *models.User) error { u.IsGlobalAdmin = true; return r.UpdateUser(u) },
			func(m mrezaRacunala, u models.User) error {
				if err := m.racuni(m.kljucem).ChangePassword(u.ID, "kasnija"); err != nil {
					return err
				}
				time.Sleep(3 * time.Millisecond)
				return prijava(m, u)
			}, map[string]string{"is_global_admin": "1", "password_hash": "kasnija"}},
		"dodjela, a račun isključen uz ključ": {false,
			func(r *UserRepository, u *models.User) error { u.IsGlobalAdmin = true; return r.UpdateUser(u) },
			func(m mrezaRacunala, u models.User) error {
				u.IsActive = false
				return m.racuni(m.kljucem).UpdateUser(&u)
			}, map[string]string{"is_global_admin": "1", "is_active": "0"}},
		"dodjela, a račun obrisan uz ključ": {false,
			func(r *UserRepository, u *models.User) error { u.IsGlobalAdmin = true; return r.UpdateUser(u) },
			func(m mrezaRacunala, u models.User) error { return m.racuni(m.kljucem).DeleteUser(u.ID) },
			map[string]string{"username": ""}},
	} {
		t.Run(ime, func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k, b := m.kljucem, m.ostala[0]
			svi := append([]*cvor{k}, m.ostala...)
			uzDrugogAdministratora(t, k)
			uzDrugogAdministratora(t, b)
			u := noviRacun("aanic")
			u.IsGlobalAdmin, u.PasswordHash = s.admin, "pocetna"
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, svi)
			x, err := m.racuni(b).GetUserByID(u.ID)
			nuzno(t, err)
			nuzno(t, s.promjena(m.racuni(b), x))
			time.Sleep(3 * time.Millisecond)
			y, err := m.racuni(k).GetUserByID(u.ID)
			nuzno(t, err)
			nuzno(t, s.naKljucu(m, *y))
			razmijeniKanalom(t, svi)
			ceka := cekajuVerzije(t, k)
			if len(ceka) != 1 {
				t.Fatalf("čeka %v", ceka)
			}
			nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], tkoOdlucuje))
			razmijeniKanalom(t, svi)
			m.istoNaSvima(t, "nakon potvrde", u, s.treba)
			m.pokreni(t)
			razmijeniKanalom(t, svi)
			m.istoNaSvima(t, "nakon pokretanja", u, s.treba)
		})
	}
}

// Isto vrijedi za dužnost: dobila je upravu na drugom računalu, a poslije je
// na računalu s ključem promijenjen samo njezin naziv
func TestPotvrdaDuznostiOstajeNakonPokretanja(t *testing.T) {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	k, b := m.kljucem, m.ostala[0]
	svi := append([]*cvor{k}, m.ostala...)
	u := noviRacun("aanic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	uloga := d.Role
	d.Role = models.RoleGuest
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, svi)
	e := d
	e.Role = uloga
	nuzno(t, m.racuni(b).UpdateDuty(&e))
	time.Sleep(3 * time.Millisecond)
	f := d
	f.Title = "Drugi naziv"
	nuzno(t, m.racuni(k).UpdateDuty(&f))
	razmijeniKanalom(t, svi)
	ceka := cekajuVerzije(t, k)
	if len(ceka) != 1 {
		t.Fatalf("čeka %v", ceka)
	}
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], tkoOdlucuje))
	m.pokreni(t)
	razmijeniKanalom(t, svi)
	for _, c := range svi {
		if ima := ulogaDuznosti(t, c, d.ID); ima != string(uloga) || len(cekajuVerzije(t, c)) != 0 {
			t.Errorf("%s: uloga %q, čeka %d", c.ime, ima, len(cekajuVerzije(t, c)))
		}
	}
}

// Dvije promjene s dvaju računala čekaju, a poslije njih je spremljen račun na
// računalu s ključem. Potvrda prve ne miče drugu s popisa, ni nakon
// pokretanja, a kad je i druga riješena, prva i dalje vrijedi.
func TestPotvrdaNeMiceDrugaKojaCeka(t *testing.T) {
	for _, potvrdi := range []bool{false, true} {
		m := novaMreza(t, laptopMreze, treceRacunalo)
		k := m.kljucem
		svi := append([]*cvor{k}, m.ostala...)
		uzDrugogAdministratora(t, k)
		uzDrugogAdministratora(t, m.ostala[1])
		u := noviAdmin("aanic")
		u.PasswordHash = "pocetna"
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		razmijeniKanalom(t, svi)
		nuzno(t, m.racuni(m.ostala[0]).ChangePassword(u.ID, "nova"))
		time.Sleep(3 * time.Millisecond)
		m.izmijeniRacun(t, m.ostala[1], u.ID, func(x *models.User) { x.IsActive = false })
		time.Sleep(3 * time.Millisecond)
		nuzno(t, m.racuni(k).MarkLogin(u.ID, time.Now()))
		razmijeniKanalom(t, svi)
		ceka := cekajuVerzije(t, k)
		if len(ceka) != 2 {
			t.Fatalf("čeka %v", ceka)
		}
		prva, druga := min(ceka[0], ceka[1]), max(ceka[0], ceka[1])
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, prva, tkoOdlucuje))
		m.pokreni(t)
		if ceka := cekajuVerzije(t, k); len(ceka) != 1 || ceka[0] != druga || stupacRacuna(t, k, u.ID, "password_hash") != "nova" {
			t.Fatalf("nakon potvrde prve čeka %v, lozinka %q", ceka, stupacRacuna(t, k, u.ID, "password_hash"))
		}
		odluka, treba := OdbijPromjenuPrava, map[string]string{"password_hash": "nova", "is_active": "1"}
		if potvrdi {
			odluka, treba = PotvrdiPromjenuPrava, map[string]string{"password_hash": "pocetna", "is_active": "0"}
		}
		nuzno(t, odluka(ctxRaz, k.db, k.rec, m.potpis, druga, tkoOdlucuje))
		m.pokreni(t)
		razmijeniKanalom(t, svi)
		m.istoNaSvima(t, "nakon obje odluke", u, treba)
	}
}

// Lozinka običnog računa promijenjena na računalu s ključem vrijedi ondje i
// kad račun poslije dobije upravu, a s drugog računala stigne prijava
func TestLozinkaSKljucemVrijediIPrijePotpisa(t *testing.T) {
	for _, izmedju := range []bool{false, true} {
		lozinkaPrijePotpisa(t, izmedju)
	}
}

func lozinkaPrijePotpisa(t *testing.T, izmedju bool) {
	t.Helper()
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	svi := []*cvor{k, b}
	u := noviRacun("ppetric")
	u.PasswordHash = "pocetna"
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, svi)
	nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
	razmijeniKanalom(t, svi)
	prijava := func(c *cvor) {
		nuzno(t, m.racuni(c).MarkLogin(u.ID, time.Now()))
		time.Sleep(3 * time.Millisecond)
	}
	if izmedju { // prijava s laptopa između dviju vlastitih verzija
		prijava(b)
		prijava(k)
		razmijeniKanalom(t, svi)
	}
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, svi)
	if !izmedju {
		prijava(b)
		razmijeniKanalom(t, svi)
	}
	_, err := ReplaySurface(ctxRaz, k.db, k.rec)
	nuzno(t, err)
	if l, ceka := stupacRacuna(t, k, u.ID, "password_hash"), cekajuVerzije(t, k); l != "nova" || len(ceka) != 0 {
		t.Errorf("na računalu s ključem lozinka %q, čeka %v", l, ceka)
	}
	m.pokreni(t)
	razmijeniKanalom(t, svi)
	m.istoNaSvima(t, "nakon pokretanja", u, map[string]string{"password_hash": "nova"})
}

// Od kasnije vlastite verzije vrijedi samo ono što je sama promijenila. Račun
// i uloga dužnosti ne miješaju se iz dviju verzija.
func TestPravaVlastite(t *testing.T) {
	r := func(p pravaRacuna) string { return uJSON(p) }
	d := func(p pravaDuznostiZapis) string { return uJSON(p) }
	s := func(n int64) *int64 { return &n }
	osoba := pravaDuznostiZapis{Racun: "a", Uloga: "GUEST", Aktivna: true}
	uprava := pravaDuznostiZapis{Racun: "a", Uloga: "GLOBAL_ADMIN", Aktivna: true, Istek: s(5)}
	drugi := pravaDuznostiZapis{Racun: "b", Uloga: "GUEST", Aktivna: true}
	drugaUloga := pravaDuznostiZapis{Racun: "a", Uloga: "SECTION_LEADER", Aktivna: true}
	ovisi := "z"
	ispomoc := pravaDuznostiZapis{Racun: "a", Uloga: "GUEST", Aktivna: true, Privremena: true, Rok: s(7), SObranom: true, OvisiO: &ovisi}
	ispomocUprave := ispomoc
	ispomocUprave.Uloga = "GLOBAL_ADMIN"
	stalnaUprava := uprava
	stalnaUprava.Istek = nil
	for ime, x := range map[string]struct{ entitet, prije, potvrdjeno, kasnije, treba string }{
		"račun, ništa promijenjeno": {EntityUsers, r(pravaRacuna{Lozinka: "1"}), r(pravaRacuna{Lozinka: "2", Zastavica: true}), r(pravaRacuna{Lozinka: "1"}),
			r(pravaRacuna{Lozinka: "2", Zastavica: true})},
		"račun, lozinka s obaveznom promjenom": {EntityUsers, r(pravaRacuna{Lozinka: "1"}), r(pravaRacuna{Lozinka: "2", Zastavica: true}),
			r(pravaRacuna{Lozinka: "3", ObaveznaPromjena: true}), r(pravaRacuna{Lozinka: "3", ObaveznaPromjena: true, Zastavica: true})},
		"račun, skinuta zastavica": {EntityUsers, r(pravaRacuna{Lozinka: "1", Zastavica: true}), r(pravaRacuna{Lozinka: "2", Zastavica: true}),
			r(pravaRacuna{Lozinka: "1"}), r(pravaRacuna{Lozinka: "2"})},
		"dužnost, ništa promijenjeno": {EntityDuties, d(osoba), d(uprava), d(osoba), d(uprava)},
		"dužnost, ugašena i s rokom": {EntityDuties, d(osoba), d(uprava), d(pravaDuznostiZapis{Racun: "a", Uloga: "GUEST", Istek: s(3)}),
			d(pravaDuznostiZapis{Racun: "a", Uloga: "GLOBAL_ADMIN", Istek: s(3)})},
		"dužnost, drugi račun":       {EntityDuties, d(osoba), d(uprava), d(drugi), d(drugi)},
		"dužnost, druga uloga":       {EntityDuties, d(osoba), d(uprava), d(drugaUloga), d(drugaUloga)},
		"dužnost, privremena na rok": {EntityDuties, d(osoba), d(stalnaUprava), d(ispomoc), d(ispomocUprave)},
		"prije nije bilo":            {EntityDuties, "", d(uprava), d(osoba), d(uprava)},
		"potvrđeno brisanje":         {EntityDuties, d(osoba), pravaObrisanog, d(drugi), pravaObrisanog},
		"kasnije obrisano":           {EntityDuties, d(osoba), d(uprava), pravaObrisanog, pravaObrisanog},
	} {
		if ima := ogradePrava[x.entitet].pravaVlastite(x.prije, x.potvrdjeno, x.kasnije); ima != x.treba {
			t.Errorf("%s: %s, a treba %s", ime, ima, x.treba)
		}
	}
}

// Uz vlastitu izmjenu gleda se tuđa promjena koja stoji ispred nje i čeka, a
// prava su joj drukčija. Kad su ista, izmjena je već nosi, pa ne čeka zbog nje.
func TestPrvaTudjaCeka(t *testing.T) {
	ishod := func(oznaka, stanje, prava string) ishodVerzije {
		return ishodVerzije{v: ledger.Version{VersionID: oznaka}, stanje: stanje, prava: prava}
	}
	s := stanjePrava{verzije: []ishodVerzije{ishod("1", PravaPotvrdeno, "a"), ishod("2", PravaCeka, "b"), ishod("3", PravaCeka, "c"),
		ishod("4", PravaCeka, "d"), ishod("6", PravaCeka, "e")}}
	for _, x := range []struct {
		ime, versionID, osim, treba string
		vlastite                    map[string]bool
	}{
		{"prva koja čeka", "5", "", "2", nil},
		{"ista prava ne smetaju", "5", "b", "3", nil},
		{"vlastita se preskače", "5", "b", "4", map[string]bool{"3": true}},
		{"ona iza se ne gleda", "2", "", "", nil},
	} {
		ima := ""
		if i := s.prvaTudjaCeka(x.versionID, x.vlastite, x.osim); i != nil {
			ima = i.v.VersionID
		}
		if ima != x.treba {
			t.Errorf("%s: verzija %q, a treba %q", x.ime, ima, x.treba)
		}
	}
}

// Potpis treba samo vlastita izmjena koja čeka ili je odbijena, a o njoj nema
// potpisane odluke. O onoj koju je administrator odbio ne odlučuje se ponovno.
func TestBezOdluke(t *testing.T) {
	odluka := &razmjena.PotvrdaPrava{}
	for _, x := range []struct {
		ime   string
		i     ishodVerzije
		treba bool
	}{
		{"čeka", ishodVerzije{stanje: PravaCeka}, true},
		{"odbijena bez odluke", ishodVerzije{stanje: PravaOdbijeno}, true},
		{"odbijena odlukom", ishodVerzije{stanje: PravaOdbijeno, odluka: odluka}, false},
		{"potvrđena odlukom", ishodVerzije{stanje: PravaPotvrdeno, odluka: odluka}, false},
		{"ne mijenja prava", ishodVerzije{}, false},
	} {
		if ima := x.i.bezOdluke() != nil; ima != x.treba {
			t.Errorf("%s: %v, a treba %v", x.ime, ima, x.treba)
		}
	}
}
