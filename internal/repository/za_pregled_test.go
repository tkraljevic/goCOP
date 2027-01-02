package repository

// Zastarjela izmjena računa stigne na računalo s ključem mreže baš kad je ono ne može
// usporediti s odlukama. Imena i lozinke su izmišljeni.

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"modernc.org/sqlite"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// zastarjelaSLaptopa: lozinka Anina računa zamijenjena je na računalu s ključem, a uprava
// opozvana. Laptop za to ne zna i promijeni telefon, pa bi s njim došla i stara lozinka.
func zastarjelaSLaptopa(t *testing.T) gubitak {
	t.Helper()
	g := saUpravom(t, noviRacun("ana.anic"))
	g.novaLozinka(t, g.k, "s-kljuca")
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
	g.opozovi(t)
	return g
}

// uKnjigu upisuje u knjigu računala b ono što od računala a nema, a ne primijeni ništa,
// kao da je program tada stao
func uKnjigu(t *testing.T, a, b *cvor) []ledger.Version {
	t.Helper()
	granica, err := b.rec.Frontier(ctxRaz)
	nuzno(t, err)
	verzije, err := a.rec.Delta(ctxRaz, granica, func(kanal string) bool { return kanal == "" }, 0)
	nuzno(t, err)
	_, err = b.rec.Apply(ctxRaz, verzije)
	nuzno(t, err)
	return verzije
}

// zakljucaj drži bazu računala c zauzetom, kao drugi upis, a računalo na nju ne čeka dugo;
// vraća otključavanje
func zakljucaj(t *testing.T, c *cvor) (otkljucaj func()) {
	t.Helper()
	var put string
	c.db.SetMaxOpenConns(1)
	nuzno(t, c.db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&put))
	uBazi(t, c, `PRAGMA busy_timeout = 20`)
	druga, err := sql.Open("sqlite", put)
	nuzno(t, err)
	druga.SetMaxOpenConns(1)
	_, err = druga.Exec(`BEGIN IMMEDIATE`)
	nuzno(t, err)
	return func() {
		_, err := druga.Exec(`ROLLBACK`)
		nuzno(t, errors.Join(err, druga.Close()))
		uBazi(t, c, `PRAGMA busy_timeout = 5000`)
		c.db.SetMaxOpenConns(0)
	}
}

// ostajeNeprimijenjen: na računalu s ključem račun je kakav je bio, izmjena s laptopa nije
// ni odbijena ni na površini, a čeka usporedbu
func (g gubitak) ostajeNeprimijenjen(t *testing.T, kada string) {
	t.Helper()
	ceka := brojRedaka(t, g.k.db, `SELECT COUNT(*) FROM racuni_za_pregled WHERE racun = ?`, g.u.ID.String())
	if ima, tel := lozinkaIUkljucen(t, g.k, g.u), stupacRacuna(t, g.k, g.u.ID, "phone"); ima != "s-kljuca/1" || tel == telefon || ceka == 0 || len(odbijeno(t, g.k, g.u)) != 0 {
		t.Errorf("%s: račun %q, telefon %q, čeka usporedbu %d, odbijeno %q", kada, ima, tel, ceka, odbijeno(t, g.k, g.u))
	}
}

// odbijenaZastarjela: stara lozinka je svugdje odbijena, a telefon s laptopa vrijedi
func (g gubitak) odbijenaZastarjela(t *testing.T) {
	t.Helper()
	g.ostajeSvugdje(t, "s-kljuca/1", opisLozinke)
	g.m.stupciSvugdje(t, "na kraju", g.u, map[string]string{"phone": telefon})
	if n := brojRedaka(t, g.k.db, `SELECT COUNT(*) FROM racuni_za_pregled`); n != 0 {
		t.Errorf("usporedbu još čeka %d izmjena", n)
	}
}

// Kad usporedba s odlukama ne uspije, račun se ne primijeni, a ostalo iz paketa da. Tako
// ostane i poslije ponovnog pokretanja i idućih primjena. Čim kvar prođe, kojim god putem
// program opet pogleda račun, zastarjela se izmjena odbije kao i inače.
func TestZastarjelaIzmjenaUzKvar(t *testing.T) {
	for kvar, pokvari := range kvaroviRacuna {
		for put, radi := range putoviUskladjivanja {
			t.Run(kvar+", "+put, func(t *testing.T) {
				g := zastarjelaSLaptopa(t)
				nova := noviRacun("nova.novic")
				nuzno(t, g.m.racuni(g.laptop).CreateUser(&nova, nil))
				popravi := pokvari(t, g.k, g.u.ID.String())
				g.k.neuskladjeni = true
				posaljiKanalom(t, g.laptop, g.k, "")
				g.ostajeNeprimijenjen(t, "odmah")
				if ima := lozinkaIUkljucen(t, g.k, nova); ima != nova.PasswordHash+"/1" {
					t.Errorf("drugi račun iz paketa: %q", ima)
				}
				javljaNeuskladjen(t, UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, g.m.potpis), g.u)
				for iducePutem, opet := range putoviUskladjivanja {
					_ = opet(t, g) // račun i dalje nije usklađen
					g.ostajeNeprimijenjen(t, iducePutem)
				}
				popravi()
				g.k.neuskladjeni = false
				nuzno(t, radi(t, g))
				nuzno(t, ApplyVersions(ctxRaz, g.k.db, g.k.rec, nil))
				g.odbijenaZastarjela(t)
			})
		}
	}
}

// Isto kad je baza zauzeta, pa se ne zna ni koji račun ne valja: ne primijeni se nijedan
// iz paketa. Primjena poslije toga prođe, a račun i dalje čeka, i bez konteksta koji bi
// ga preskočio.
func TestZastarjelaIzmjenaUzZauzetuBazu(t *testing.T) {
	g := zastarjelaSLaptopa(t)
	nova := noviRacun("nova.novic")
	nuzno(t, g.m.racuni(g.laptop).CreateUser(&nova, nil))
	d := obicnaZa(osnovaKorisnik)
	nuzno(t, g.m.racuni(g.laptop).AddDuty(&d))
	paket := uKnjigu(t, g.laptop, g.k)
	otkljucaj := zakljucaj(t, g.k)
	err := OdbijZastarjele(ctxRaz, g.k.db, g.k.rec, g.m.potpis, paket)
	if !greskaBaze(ctxRaz, err) || !greskaBaze(ctxRaz, UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, g.m.potpis)) {
		t.Errorf("zauzeta baza: %v", err)
	}
	otkljucaj()
	nuzno(t, ApplyVersions(ctxRaz, g.k.db, g.k.rec, paket))
	g.ostajeNeprimijenjen(t, "poslije primjene")
	if n := brojRedaka(t, g.k.db, `SELECT COUNT(*) FROM users WHERE id = ?`, nova.ID.String()); n != 0 || !vrijediNa(t, g.k, d.ID) {
		t.Errorf("drugi račun iz paketa je na površini %d puta, a dužnost vrijedi %v; treba 0 i da", n, vrijediNa(t, g.k, d.ID))
	}
	_, err = ReplaySurface(ctxRaz, g.k.db, g.k.rec)
	nuzno(t, err)
	g.ostajeNeprimijenjen(t, "poslije obnove")
	pokreniIznova(t, g.k)
	g.odbijenaZastarjela(t)
	if ima := lozinkaIUkljucen(t, g.k, nova); ima != nova.PasswordHash+"/1" {
		t.Errorf("drugi račun na kraju: %q", ima)
	}
}

// Program stane kad je izmjena u knjizi, a prije usporedbe. Pokretanje je odbije, stigla
// ona izravno s laptopa ili preko ureda, koji ju je dotad već primijenio.
func TestZastarjelaIzmjenaPrijePokretanja(t *testing.T) {
	for put, stigne := range map[string]func(t *testing.T, g gubitak){
		"s laptopa": func(t *testing.T, g gubitak) { uKnjigu(t, g.laptop, g.k) },
		"preko ureda": func(t *testing.T, g gubitak) {
			posaljiKanalom(t, g.laptop, g.ured, "")
			uKnjigu(t, g.ured, g.k)
		},
		"odluke uredu prije izmjene": func(t *testing.T, g gubitak) {
			posaljiKanalom(t, g.k, g.ured, "")
			posaljiKanalom(t, g.laptop, g.ured, "")
			uKnjigu(t, g.ured, g.k)
		},
	} {
		t.Run(put, func(t *testing.T) {
			g := zastarjelaSLaptopa(t)
			stigne(t, g)
			g.ostajeNeprimijenjen(t, "prije pokretanja")
			pokreniIznova(t, g.k)
			g.odbijenaZastarjela(t)
		})
	}
}

// Izmjena ili odluka na računalu s ključem dok stigla izmjena čeka usporedbu: najprije se
// ona usporedi, pa nova odluka ne sakrije zastarjelu. Kad usporedba ne uspije, ne spremi
// se ništa, a prijava u program se samo ne zabilježi.
func TestIzmjenaDokCekaUsporedba(t *testing.T) {
	const odlukaODuznosti = "odluka o dužnosti"
	for ime, x := range map[string]struct {
		radi  func(r *UserRepository, g gubitak, obicna models.Duty) error
		treba string
	}{
		"nova uprava": {func(r *UserRepository, g gubitak, _ models.Duty) error {
			d := upravaZa(g.u.ID)
			return r.AddDuty(&d)
		}, "s-kljuca/1"},
		"izmjena dužnosti": {func(r *UserRepository, _ gubitak, d models.Duty) error {
			d.Role, d.ScopeType, d.SectorID = models.RoleGlobalAdmin, models.ScopeAll, nil
			return r.UpdateDuty(&d)
		}, "s-kljuca/1"},
		"opoziv dužnosti": {func(r *UserRepository, _ gubitak, d models.Duty) error { return r.RevokeDuty(d.ID) }, "s-kljuca/1"},
		"nova lozinka":    {func(r *UserRepository, g gubitak, _ models.Duty) error { return r.ChangePassword(g.u.ID, "najnovija") }, "najnovija/1"},
		"isključenje": {func(r *UserRepository, g gubitak, _ models.Duty) error {
			u, err := r.GetUserByID(g.u.ID)
			if err == nil {
				u.IsActive, u.Phone = false, telefon
				err = r.UpdateUser(u)
			}
			return err
		}, "s-kljuca/0"},
		"prijava": {func(r *UserRepository, g gubitak, _ models.Duty) error { return r.MarkLogin(g.u.ID, satOdluke()) }, "s-kljuca/1"},
		odlukaODuznosti: {func(_ *UserRepository, g gubitak, _ models.Duty) error {
			ceka, _, err := PromjenePrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, 0) // uprava iz ureda
			if err != nil || len(ceka) != 1 {
				return fmt.Errorf("čeka %d promjena, %w", len(ceka), err)
			}
			return PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, ceka[0].VersionID, tkoOdlucuje)
		}, "s-kljuca/1"},
	} {
		t.Run(ime, func(t *testing.T) {
			g := zastarjelaSLaptopa(t)
			obicna := obicnaZa(g.u.ID)
			nuzno(t, g.m.racuni(g.k).AddDuty(&obicna))
			if ime == odlukaODuznosti {
				posaljiKanalom(t, g.k, g.ured, "")
				izUreda := upravaZa(g.u.ID)
				nuzno(t, g.m.racuni(g.ured).AddDuty(&izUreda))
				posaljiKanalom(t, g.ured, g.k, "")
			}
			uKnjigu(t, g.laptop, g.k)
			uBazi(t, g.k, `CREATE TRIGGER kvar BEFORE INSERT ON record_versions WHEN NEW.entity = '`+EntityPotvrdePrava+`'
				AND json_extract(NEW.payload, '$.odluka') = '`+razmjena.OdlukaOdbijeno+`' BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`)
			prije := brojVerzijaUKnjizi(t, g.k)
			err := x.radi(g.m.racuni(g.k), g, obicna)
			if razlog := (*sqlite.Error)(nil); ime == "prijava" {
				nuzno(t, err)
			} else if !errors.Is(err, ErrRacunNijePregledan) || err.Error() != ErrRacunNijePregledan.Error() || !errors.As(err, &razlog) {
				t.Errorf("uz kvar: %v", err)
			}
			if n := brojVerzijaUKnjizi(t, g.k); n != prije {
				t.Errorf("uz kvar je upisano %d verzija", n-prije)
			}
			g.ostajeNeprimijenjen(t, "uz kvar")
			uBazi(t, g.k, `DROP TRIGGER kvar`)
			nuzno(t, x.radi(g.m.racuni(g.k), g, obicna))
			novaMilisekunda()
			nuzno(t, ApplyVersions(ctxRaz, g.k.db, g.k.rec, nil))
			g.ostajeSvugdje(t, x.treba, opisLozinke)
			g.m.stupciSvugdje(t, "na kraju", g.u, map[string]string{"phone": telefon})
		})
	}
}

// Potvrda zakašnjelog oduzimanja zastavice dok na istom računu izmjena čeka usporedbu: s
// ovlastima bi račun izgubio i zaštitu, pa se najprije mora odlučiti o toj izmjeni
func TestOduzimanjeDokCekaUsporedba(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: noviAdmin("ana.anic")}
	g.u.PasswordHash = "prava"
	nuzno(t, m.racuni(k).CreateUser(&g.u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, ured, g.u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	g.novaLozinka(t, k, "s-kljuca")
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
	posaljiKanalom(t, ured, k, "")
	kasna := m.jednaKasna(t, opisOduzetaZastavica, true)
	uKnjigu(t, g.laptop, g.k)
	potvrdi := func() error {
		return PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, kasna.VersionID, tkoOdlucuje)
	}
	if err := potvrdi(); !errors.Is(err, ErrRacunCekaPotvrdu) {
		t.Errorf("prije odluke o izmjeni s laptopa: %v", err)
	}
	g.ostajeNeprimijenjen(t, "prije usporedbe")
	pokreniIznova(t, k)
	for _, p := range cekaju(t, k) {
		if !p.Kasna {
			nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
		}
	}
	novaMilisekunda()
	nuzno(t, potvrdi())
	novaMilisekunda()
	g.ostajeSvugdje(t, "s-kljuca/1", opisLozinke)
	m.stupciSvugdje(t, "na kraju", g.u, map[string]string{"phone": telefon, "is_global_admin": "0"})
}

// Račun kojem je uprava istekla, a nije usklađen, lokalna izmjena ne dovrši sama: promjena
// koja na njemu čeka najprije se mora odbiti, kao i inače u redovnom krugu
func TestIzmjenaDokIstekaoRacunCeka(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.dajRok(t)
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	posaljiKanalom(t, g.ured, g.k, "")
	g.prodjeRok(t)
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
	uKnjigu(t, g.laptop, g.k)
	nova := upravaZa(g.u.ID)
	if err := g.m.racuni(g.k).AddDuty(&nova); !errors.Is(err, ErrRacunNijePregledan) || !errors.Is(err, errCekaUskladjivanje) {
		t.Errorf("dužnost dok račun nije usklađen: %v", err)
	}
	nuzno(t, g.m.racuni(g.k).UskladiIstekle(ctxRaz))
	nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
	g.ostajeSvugdje(t, "prava/1", opisLozinke)
}

// Računalo bez ključa mreže ne uspoređuje ništa, pa kod njega ništa i ne čeka: ni ono što
// stigne, ni ono što je ostalo od dok je ključ imalo
func TestBezKljucaNistaNeCekaUsporedbu(t *testing.T) {
	g := zastarjelaSLaptopa(t)
	posaljiKanalom(t, g.k, g.ured, "")
	paket := uKnjigu(t, g.laptop, g.ured)
	if n := brojRedaka(t, g.ured.db, `SELECT COUNT(*) FROM racuni_za_pregled`); n != 0 {
		t.Errorf("bez ključa čeka %d izmjena", n)
	}
	uBazi(t, g.ured, `INSERT INTO racuni_za_pregled (version_id, racun) VALUES (?, ?)`, paket[len(paket)-1].VersionID, g.u.ID.String())
	nuzno(t, ApplyVersions(g.ured.prijePrimjene(t, paket), g.ured.db, g.ured.rec, paket))
	if tel := stupacRacuna(t, g.ured, g.u.ID, "phone"); tel != telefon {
		t.Errorf("račun bez ključa ostaje neprimijenjen: telefon %q", tel)
	}
}

// Kad se tablica ne da čitati ni pisati, ne primijeni se ništa o računu: paket se ne upiše
// u knjigu, usklađivanje i usporedba jave grešku, a račun se ne mijenja
func TestZaPregledUzGreskuBaze(t *testing.T) {
	g := zastarjelaSLaptopa(t)
	paket := uKnjigu(t, g.laptop, g.k)
	nova := noviRacun("nova.novic")
	nuzno(t, g.m.racuni(g.laptop).CreateUser(&nova, nil))
	uBazi(t, g.k, `ALTER TABLE racuni_za_pregled RENAME TO sklonjeno`)
	prije := brojVerzijaUKnjizi(t, g.k)
	noviRacun, err := g.laptop.rec.History(ctxRaz, EntityUsers, nova.ID.String())
	nuzno(t, err)
	_, err = g.k.rec.Apply(ctxRaz, noviRacun)
	greske := map[string]error{
		"upis u knjigu": err,
		"usklađivanje":  UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, g.m.potpis),
		"bez ključa":    UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, nil),
		"usporedba":     OdbijZastarjele(ctxRaz, g.k.db, g.k.rec, g.m.potpis, paket),
		"lokalno":       g.m.racuni(g.k).ChangePassword(g.u.ID, "najnovija"),
	}
	nuzno(t, uTransakciji(t, g.k, func(tx *sql.Tx) error {
		greske["površina"] = obnoviZapis(ctxRaz, tx, EntityUsers, g.u.ID.String())
		greske["pregled"] = pregledajZaostale(ctxRaz, tx, g.k.rec, g.m.potpis, g.u.ID.String())
		_, greske["brisanje"] = pregledaj(ctxRaz, tx, g.k.rec, g.m.potpis, g.u.ID.String(), uSkupu(nil))
		return nil
	}))
	for sto, err := range greske {
		if err == nil || !greskaBaze(ctxRaz, err) {
			t.Errorf("%s: %v, a treba greška baze", sto, err)
		}
	}
	if n := brojVerzijaUKnjizi(t, g.k); n != prije {
		t.Errorf("u knjigu je ušlo %d verzija", n-prije)
	}
	uBazi(t, g.k, `ALTER TABLE sklonjeno RENAME TO racuni_za_pregled`)
	g.ostajeNeprimijenjen(t, "uz grešku baze")
	pokreniIznova(t, g.k)
	g.odbijenaZastarjela(t)
}
