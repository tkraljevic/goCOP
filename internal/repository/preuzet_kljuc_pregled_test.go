package repository

// Računalo koje tek dobije ključ mreže ima izmjene računa koje dotad nije uspoređivalo s
// odlukama. Imena i lozinke su izmišljeni.

import (
	"errors"
	"testing"

	"gocop/internal/db"
	"gocop/internal/models"
)

// zastarjelaUUredu su načini na koje ured, koji ključ još nema, uz odluku ima i izmjenu
// napisanu bez znanja o njoj
var zastarjelaUUredu = map[string]func(t *testing.T, g gubitak){
	"primijenjena": func(t *testing.T, g gubitak) {
		g.noviTelefon(t, g.laptop)
		posaljiKanalom(t, g.k, g.ured, "")
		posaljiKanalom(t, g.laptop, g.ured, "")
	},
	"primijenjena prije odluke": func(t *testing.T, g gubitak) {
		g.noviTelefon(t, g.laptop)
		posaljiKanalom(t, g.laptop, g.ured, "")
		posaljiKanalom(t, g.k, g.ured, "")
	},
	"samo u knjizi": func(t *testing.T, g gubitak) {
		g.noviTelefon(t, g.laptop)
		posaljiKanalom(t, g.k, g.ured, "")
		uKnjigu(t, g.laptop, g.ured)
	},
	"iza nje izmjena iz ureda": func(t *testing.T, g gubitak) {
		g.noviTelefon(t, g.laptop)
		posaljiKanalom(t, g.k, g.ured, "")
		posaljiKanalom(t, g.laptop, g.ured, "")
		g.staraIzmjena(t, g.ured)
	},
	"napisana u uredu": func(t *testing.T, g gubitak) {
		g.noviTelefon(t, g.ured)
		posaljiKanalom(t, g.k, g.ured, "")
	},
}

// prvoSKljucem je što ured prvo napravi kad dobije ključ mreže
var prvoSKljucem = map[string]func(t *testing.T, g gubitak) error{
	"potpis stanja": func(*testing.T, gubitak) error { return nil },
	"ponovno pokretanje": func(t *testing.T, g gubitak) error {
		pokreniIznova(t, g.ured)
		return nil
	},
	"izmjena računa": func(_ *testing.T, g gubitak) error {
		u, err := g.m.racuni(g.ured).GetUserByID(g.u.ID)
		if err == nil {
			u.FullName = "Ana Horvat"
			err = g.m.racuni(g.ured).UpdateUser(u)
		}
		return err
	},
	"nova uprava": func(_ *testing.T, g gubitak) error {
		d := upravaZa(g.u.ID)
		return g.m.racuni(g.ured).AddDuty(&d)
	},
	"prijava": func(_ *testing.T, g gubitak) error { return g.m.racuni(g.ured).MarkLogin(g.u.ID, satOdluke()) },
	"razmjena": func(t *testing.T, g gubitak) error {
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.FullName = "Ana Marić" })
		posaljiKanalom(t, g.laptop, g.ured, "")
		return nil
	},
}

func (g gubitak) noviTelefon(t *testing.T, c *cvor) {
	t.Helper()
	g.m.izmijeniNa(t, c, g.u.ID, func(u *models.User) { u.Phone = telefon })
}

// svugdjeJe: račun svugdje ima treba, ništa ne čeka ni odluku ni usporedbu, i poslije
// pokretanja i novog potpisa stanja
func (g gubitak) svugdjeJe(t *testing.T, treba string) {
	t.Helper()
	for _, kada := range []string{"odmah", "poslije pokretanja"} {
		razmijeniKanalom(t, g.m.sva())
		for _, c := range g.m.sva() {
			if ima := lozinkaIUkljucen(t, c, g.u); ima != treba || len(cekaju(t, c)) != 0 {
				t.Errorf("%s, %s: račun %q, čeka %d; treba %q, 0", kada, c.ime, ima, len(cekaju(t, c)), treba)
			}
		}
		if n := brojRedaka(t, g.m.kljucem.db, `SELECT COUNT(*) FROM (SELECT 1 FROM racuni_za_pregled UNION ALL SELECT 1 FROM racuni_bez_usporedbe)`); n != 0 {
			t.Errorf("%s: na računalu s ključem usporedbu čeka %d", kada, n)
		}
		pokreniIznova(t, g.m.sva()...)
		if n, err := PotpisiStanjePrava(ctxRaz, g.m.kljucem.db, g.m.kljucem.rec, g.m.potpis); n != 0 || err != nil {
			t.Errorf("%s: novi potpis stanja: %d, %v", kada, n, err)
		}
	}
}

// Ured zna za novu lozinku ili isključenje, a ima i izmjenu napisanu bez znanja o tome,
// koju računalo s ključem nije vidjelo. Kad ured dobije ključ, što god s njim prvo radio,
// stara se lozinka ne vrati ni na jednom računalu, niti se isključen račun uključi.
func TestPreuzetKljucOdbijaZastarjelu(t *testing.T) {
	for _, odluka := range []string{"samo nova lozinka", "samo isključen", "odbijena lozinka, pa isključen"} {
		for ima, primi := range zastarjelaUUredu {
			for prvo, radi := range prvoSKljucem {
				if odluka != "samo nova lozinka" && prvo != "potpis stanja" {
					continue // redoslijed ne ovisi o tome što je odlučeno
				}
				t.Run(odluka+", "+ima+", "+prvo, func(t *testing.T) {
					x := odlukePrijeOpoziva[odluka]
					g := saUpravom(t, noviRacun("ana.anic"))
					x.radi(t, g)
					g.opozovi(t)
					primi(t, g)
					novaMilisekunda()
					g.m.predajKljuc(g.ured)
					err := radi(t, g)
					_, potpis := PotpisiStanjePrava(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis)
					nuzno(t, potpis)
					if errors.Is(err, ErrRacunNijePregledan) { // račun je složen prema zastarjelom, pa treba ponoviti
						err = radi(t, g)
					}
					nuzno(t, err)
					g.svugdjeJe(t, x.treba)
				})
			}
		}
	}
}

// Isto i dok račun ima upravu: svoju izmjenu napisanu prije nego što mu je odluka stigla
// ured ne potpiše, a ona s laptopa čeka odluku kao i inače. Izmjena čija je lozinka nova
// potpiše se.
func TestPreuzetKljucUzUpravu(t *testing.T) {
	for ime, x := range map[string]struct {
		prije, poslije func(t *testing.T, g gubitak) // u uredu, prije nego što mu odluke stignu i poslije toga
		odluka         string
		treba          string
		ceka           int
	}{
		"stara lozinka iz ureda":    {prije: func(t *testing.T, g gubitak) { g.noviTelefon(t, g.ured) }, odluka: "samo nova lozinka", treba: "s-kljuca/1"},
		"uključen u uredu":          {prije: func(t *testing.T, g gubitak) { g.noviTelefon(t, g.ured) }, odluka: "samo isključen", treba: "prava/0"},
		"nova lozinka prije odluke": {prije: func(t *testing.T, g gubitak) { g.novaLozinka(t, g.ured, "iz-ureda") }, odluka: "samo nova lozinka", treba: "iz-ureda/1"},
		"nova lozinka poslije":      {poslije: func(t *testing.T, g gubitak) { g.novaLozinka(t, g.ured, "iz-ureda") }, odluka: "samo nova lozinka", treba: "iz-ureda/1"},
		"opet uključen u uredu":     {poslije: func(t *testing.T, g gubitak) { g.ukljuci(t, g.ured) }, odluka: "samo isključen", treba: "prava/1"},
		"stara lozinka s laptopa":   {poslije: func(t *testing.T, g gubitak) { g.sLaptopaUUred(t) }, odluka: "samo nova lozinka", treba: "s-kljuca/1", ceka: 1},
	} {
		t.Run(ime, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			odlukePrijeOpoziva[x.odluka].radi(t, g)
			novaMilisekunda()
			if x.prije != nil {
				x.prije(t, g)
			}
			posaljiKanalom(t, g.k, g.ured, "")
			if x.poslije != nil {
				x.poslije(t, g)
			}
			_, err := g.m.preuzmiKljuc(g.ured)
			nuzno(t, err)
			razmijeniKanalom(t, g.m.sva())
			for _, c := range []*cvor{g.ured, g.k} {
				if ima := lozinkaIUkljucen(t, c, g.u); ima != x.treba || len(cekaju(t, c)) != x.ceka {
					t.Errorf("%s: račun %q, čeka %d; treba %q, %d", c.ime, ima, len(cekaju(t, c)), x.treba, x.ceka)
				}
			}
		})
	}
}

func (g gubitak) ukljuci(t *testing.T, c *cvor) {
	t.Helper()
	g.m.izmijeniNa(t, c, g.u.ID, func(u *models.User) { u.IsActive = true })
}

func (g gubitak) sLaptopaUUred(t *testing.T) {
	t.Helper()
	g.noviTelefon(t, g.laptop)
	posaljiKanalom(t, g.laptop, g.ured, "")
}

// Ono što je netko napisao znajući za odluku, i svaka nova lozinka, vrijedi i kad ured
// dobije ključ, a ništa se ne odbije
func TestPreuzetKljucIspravnoOstaje(t *testing.T) {
	for ime, x := range map[string]struct {
		odluka string
		radi   func(t *testing.T, g gubitak)
		treba  string
	}{
		"nova lozinka iz ureda":             {"samo nova lozinka", func(t *testing.T, g gubitak) { g.novaLozinka(t, g.ured, "iz-ureda") }, "iz-ureda/1"},
		"nova lozinka s laptopa bez odluke": {"samo nova lozinka", func(t *testing.T, g gubitak) { g.novaLozinka(t, g.laptop, "s-laptopa") }, "s-laptopa/1"},
		"opet uključen u uredu":             {"samo isključen", func(t *testing.T, g gubitak) { g.ukljuci(t, g.ured) }, "prava/1"},
		"opet uključen na laptopu": {"samo isključen", func(t *testing.T, g gubitak) {
			posaljiKanalom(t, g.k, g.laptop, "")
			g.ukljuci(t, g.laptop)
		}, "prava/1"},
		"uključen pa telefon": {"samo isključen", func(t *testing.T, g gubitak) {
			g.ukljuci(t, g.ured)
			posaljiKanalom(t, g.k, g.laptop, "")
			posaljiKanalom(t, g.ured, g.laptop, "")
			g.noviTelefon(t, g.laptop)
		}, "prava/1"},
		"isključen u uredu": {"samo nova lozinka", func(t *testing.T, g gubitak) { g.iskljuci(t, g.ured) }, "s-kljuca/0"},
	} {
		t.Run(ime, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			odlukePrijeOpoziva[x.odluka].radi(t, g)
			g.opozovi(t)
			posaljiKanalom(t, g.k, g.ured, "")
			x.radi(t, g)
			posaljiKanalom(t, g.laptop, g.ured, "")
			novaMilisekunda()
			_, err := g.m.preuzmiKljuc(g.ured)
			nuzno(t, err)
			g.svugdjeJe(t, x.treba)
			if o := odbijeno(t, g.ured, g.u); len(o) != 0 {
				t.Errorf("odbijeno %q", o)
			}
		})
	}
}

// Računalo s poviješću osnuje mrežu: odluka još nema, pa ništa nije zastarjelo i računi
// ostaju kakvi jesu, i kad im je lozinka opet stara ili su opet uključeni
func TestOsnivanjeMrezeNeDiraRacune(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	c := m.kljucem
	uBazi(t, c, `DELETE FROM network`)
	uBazi(t, c, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
	c.potpis = nil
	pokreniIznova(t, c)
	r := NewUserRepository(c.db, c.rec)
	u := noviRacun("ana.anic")
	u.PasswordHash = "prva"
	nuzno(t, r.CreateUser(&u, nil))
	for _, korak := range []func(u *models.User){
		func(u *models.User) { u.PasswordHash = "druga" },
		func(u *models.User) { u.IsActive = false },
		func(u *models.User) { u.IsActive, u.PasswordHash = true, "prva" },
	} {
		novaMilisekunda()
		x, err := r.GetUserByID(u.ID)
		nuzno(t, err)
		korak(x)
		nuzno(t, r.UpdateUser(x))
	}
	uMrezu(t, c, m.potpis.kljuc.Public)
	c.potpis = m.potpis
	_, err := PotpisiStanjePrava(ctxRaz, c.db, c.rec, m.potpis)
	nuzno(t, err)
	gubitak{m: m, k: c, u: u}.svugdjeJe(t, "prva/1")
	if o := odbijeno(t, c, u); len(o) != 0 {
		t.Errorf("odbijeno %q", o)
	}
}

// Računalo koje ključ već drži pri nadogradnji ne gleda što je primilo prije nje. Kad ključ
// izgubi, pa ga opet dobije, nadoknadi sve.
func TestKljucIzgubljenPaVracen(t *testing.T) {
	g := zastarjelaSLaptopa(t)
	uKnjigu(t, g.laptop, g.k)
	uBazi(t, g.k, `DELETE FROM racuni_za_pregled`) // primio ju je stariji program
	uBazi(t, g.k, `DROP TABLE racuni_bez_usporedbe`)
	nuzno(t, db.InitSchema(g.k.db))
	pokreniIznova(t, g.k)
	if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "prava/1" {
		t.Errorf("poslije nadogradnje %q, a ništa se ne popravlja", ima)
	}
	g.k.potpis = nil
	pokreniIznova(t, g.k)
	g.k.potpis = g.m.potpis
	pokreniIznova(t, g.k)
	g.odbijenaZastarjela(t)
}

// Kad se usporedba ne da pripremiti, računalo s ključem ne potpiše ništa i javi grešku
// baze, a kad kvar prođe, sve nadoknadi
func TestPreuzetKljucUzGreskuBaze(t *testing.T) {
	for ime, kvar := range map[string]string{
		"oznaka se ne da pročitati": `ALTER TABLE racuni_bez_usporedbe RENAME TO sklonjeno`,
		"oznaka ostaje":             `CREATE TRIGGER kvar BEFORE DELETE ON racuni_bez_usporedbe BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
		"popis se ne da upisati":    `CREATE TRIGGER kvar BEFORE INSERT ON racuni_za_pregled BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
		"vlastite ostaju":           `CREATE TRIGGER kvar BEFORE UPDATE ON prava_vlastite BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
	} {
		t.Run(ime, func(t *testing.T) {
			g := zastarjelaSLaptopa(t)
			posaljiKanalom(t, g.k, g.ured, "")
			posaljiKanalom(t, g.laptop, g.ured, "")
			g.staraIzmjena(t, g.ured)
			paket, err := g.laptop.rec.History(ctxRaz, EntityUsers, g.u.ID.String())
			nuzno(t, err)
			uBazi(t, g.ured, kvar)
			prije := brojVerzijaUKnjizi(t, g.ured)
			n, err := g.m.preuzmiKljuc(g.ured)
			for sto, err := range map[string]error{
				"potpis stanja": err,
				"usklađivanje":  UskladiIstekleUprave(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis),
				"usporedba":     OdbijZastarjele(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis, paket),
				"lokalno":       g.m.racuni(g.ured).ChangePassword(g.u.ID, "najnovija"),
			} {
				if err == nil {
					t.Errorf("%s: bez greške", sto)
				}
			}
			if n != 0 || brojVerzijaUKnjizi(t, g.ured) != prije {
				t.Errorf("potpisano %d, u knjizi %d novih verzija", n, brojVerzijaUKnjizi(t, g.ured)-prije)
			}
			if ime == "oznaka se ne da pročitati" {
				uBazi(t, g.ured, `ALTER TABLE sklonjeno RENAME TO racuni_bez_usporedbe`)
			} else {
				uBazi(t, g.ured, `DROP TRIGGER kvar`)
			}
			pokreniIznova(t, g.ured)
			g.svugdjeJe(t, "s-kljuca/1")
		})
	}
}
