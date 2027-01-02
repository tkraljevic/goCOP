package repository

// Uprava prestane sama, kad joj prođe rok, a na računu nešto čeka odluku računala s
// ključem mreže. Imena su izmišljena.

import (
	"database/sql"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// postaviKraj mijenja kraj dužnosti, kao administrator u obrascu
func postaviKraj(t *testing.T, r *UserRepository, id uuid.UUID, kraj *time.Time) {
	t.Helper()
	d, err := r.GetDuty(id)
	nuzno(t, err)
	d.ExpiresAt = kraj
	nuzno(t, r.UpdateDuty(d))
}

// istekni: upravi se postavi rok i pošalje svima, a zatim prođe. Računalo s ključem
// pritom ništa ne radi, pa promjene na njemu i dalje čekaju.
func (g gubitak) istekni(t *testing.T) {
	t.Helper()
	g.dajRok(t)
	g.prodjeRok(t)
}

func (g gubitak) dajRok(t *testing.T) {
	t.Helper()
	rok := time.Now().Add(time.Hour)
	postaviKraj(t, g.m.racuni(g.k), g.d.ID, &rok)
	razmijeniKanalom(t, g.m.sva())
}

func (g gubitak) prodjeRok(t *testing.T) {
	t.Helper()
	if n := len(cekaju(t, g.k)); n == 0 {
		t.Fatal("prije isteka ništa ne čeka")
	}
	pomakniSat(t, 2)
}

// pomakniSat: istek se do kraja testa gleda po satu koji ide toliko sati naprijed
func pomakniSat(t *testing.T, sati int) {
	t.Helper()
	t.Cleanup(func() { satIsteka = time.Now })
	satIsteka = func() time.Time { return time.Now().Add(time.Duration(sati) * time.Hour) }
}

// Što god računalo s ključem poslije isteka prvo napravi, promjena koja je čekala ne
// prođe sama: odbije se kao uz opoziv, i to se vidi među odlukama
func TestIstekUpraveOdbijaStoCeka(t *testing.T) {
	for sto, radi := range map[string]func(t *testing.T, g gubitak){
		"pokretanje": func(t *testing.T, g gubitak) { pokreniIznova(t, g.k) },
		"razmjena":   func(t *testing.T, g gubitak) { posaljiKanalom(t, g.ured, g.k, "") },
		"redovni krug": func(t *testing.T, g gubitak) {
			nuzno(t, g.m.racuni(g.k).UskladiIstekle(ctxRaz))
		},
		"potpis stanja": func(t *testing.T, g gubitak) {
			_, err := PotpisiStanjePrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis)
			nuzno(t, err)
		},
		"opoziv istekle": func(t *testing.T, g gubitak) { nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID)) },
	} {
		t.Run(sto, func(t *testing.T) {
			g := cekaPristup(t)
			g.istekni(t)
			radi(t, g)
			if ima, o := lozinkaIUkljucen(t, g.k, g.u), odbijeno(t, g.k, g.u); ima != "prava/0" || len(o) != 1 || len(cekaju(t, g.k)) != 0 {
				t.Errorf("odmah: račun %q, odbijeno %q, čeka %d; treba prava/0, jedna, 0", ima, o, len(cekaju(t, g.k)))
			}
			g.ostajeSvugdje(t, "prava/0", opisPristupa)
			novaMilisekunda()
			nova := upravaZa(g.u.ID)
			nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
			g.ostajeSvugdje(t, "prava/0", opisPristupa)
		})
	}
}

// Kad se uprava poslije isteka produlji ili ponovno dodijeli, promjena samo čeka
// dalje, i o njoj odlučuje administrator. Odlučiti može i dok je uprava istekla.
func TestIstekUpravePromjenaCekaOdluku(t *testing.T) {
	kasnije := time.Now().Add(100 * time.Hour)
	for sto, radi := range map[string]func(t *testing.T, g gubitak){
		"produljenje": func(t *testing.T, g gubitak) { postaviKraj(t, g.m.racuni(g.k), g.d.ID, &kasnije) },
		"nova dodjela": func(t *testing.T, g gubitak) {
			nova := upravaZa(g.u.ID)
			nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
		},
		"odluka poslije isteka": func(*testing.T, gubitak) {},
	} {
		t.Run(sto, func(t *testing.T) {
			g := cekaPristup(t)
			g.istekni(t)
			radi(t, g)
			if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "prava/0" || len(cekaju(t, g.k)) != 1 {
				t.Errorf("račun %q, čeka %d; treba prava/0 i 1", ima, len(cekaju(t, g.k)))
			}
			novaMilisekunda()
			g.potvrdi(t, EntityUsers, false)
			g.ostajeSvugdje(t, "s-laptopa/1")
		})
	}
}

// Uz istek vrijedi isto što i uz opoziv: isključenje se provede i kad se s njim
// odbije lozinka, a vlastita izmjena bez potpisa ne vraća staru lozinku
func TestIstekUpraveKaoOpoziv(t *testing.T) {
	t.Run("isključenje", func(t *testing.T) {
		g := saUpravom(t, noviRacun("ana.anic"))
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" })
		g.istekni(t)
		pokreniIznova(t, g.k)
		g.ostajeSvugdje(t, "prava/0", opisLozinkeIIskljucenja)
	})
	t.Run("lozinka prije i poslije isključenja", func(t *testing.T) {
		g := saUpravom(t, noviRacun("ana.anic"))
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
		g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = false })
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
		g.istekni(t)
		pokreniIznova(t, g.k)
		g.ostajeSvugdje(t, "prava/0", opisLozinke, opisPristupa)
	})
	t.Run("vlastita izmjena", func(t *testing.T) {
		g := uzVlastitu(t, lozinkaIzUreda, nil)
		g.istekni(t)
		pokreniIznova(t, g.k)
		g.ostajeSvugdje(t, "s-laptopa/1", opisLozinke)
		g.m.stupciSvugdje(t, "poslije isteka", g.u, map[string]string{"full_name": "Ana Horvat"})
	})
}

// Isključenje i brisanje koje su sva računala već primila, a čekali su odluku, poslije
// isteka vrijede svugdje i bez pokretanja programa
func TestIstekUpraveIskljucenjeVrijediSvugdje(t *testing.T) {
	iskljuci := func(t *testing.T, g gubitak) {
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive = false })
	}
	for sto, x := range map[string]struct {
		radi func(t *testing.T, g gubitak)
		ima  [][]string
	}{
		"isključenje": {iskljuci, [][]string{{"0"}}},
		"isključenje pa ime": {func(t *testing.T, g gubitak) {
			iskljuci(t, g)
			novaMilisekunda()
			g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
		}, [][]string{{"0"}}},
		"brisanje": {func(t *testing.T, g gubitak) { nuzno(t, g.m.racuni(g.laptop).DeleteUser(g.u.ID)) }, nil},
	} {
		t.Run(sto, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			g.dajRok(t)
			x.radi(t, g)
			razmijeniKanalom(t, g.m.sva())
			g.prodjeRok(t)
			nuzno(t, g.m.racuni(g.k).UskladiIstekle(ctxRaz))
			razmijeniKanalom(t, g.m.sva())
			for _, c := range g.m.sva() {
				n := nizPrava{t: t}
				if ima := n.redci(c, `SELECT is_active = 1 FROM users WHERE id = ?`, g.u.ID.String()); !reflect.DeepEqual(ima, x.ima) {
					t.Errorf("%s: račun uključen %v, treba %v", c.ime, ima, x.ima)
				}
				if ceka := n.redci(c, `SELECT version_id FROM prava_na_potvrdi WHERE entity = ? AND stanje = ?`, EntityUsers, PravaCeka); len(ceka) != 0 {
					t.Errorf("%s: o računu još čeka %v", c.ime, ceka)
				}
			}
		})
	}
}

// Greška baze pri usklađivanju javlja se i ništa se ne spremi
func TestIstekUpraveGreskeBaze(t *testing.T) {
	g := cekaPristup(t)
	g.istekni(t)
	for sto, upit := range map[string]string{"knjiga": `DROP TABLE record_versions`, "popis": `DROP TABLE prava_na_potvrdi`} {
		if err := uTransakciji(t, g.k, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctxRaz, upit)
			nuzno(t, err)
			return uskladiIstekle(ctxRaz, tx, g.k.rec, g.m.potpis)
		}); err == nil {
			t.Errorf("%s: greška nije javljena", sto)
		}
	}
	uBazi(t, g.k, `ALTER TABLE record_versions RENAME TO knjiga`)
	if err := UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, g.m.potpis); err == nil {
		t.Error("greška čitanja knjige nije javljena")
	}
	uBazi(t, g.k, `DROP TABLE prava_na_potvrdi`)
	if err := UskladiIstekleUprave(ctxRaz, g.k.db, g.k.rec, g.m.potpis); err == nil {
		t.Error("greška čitanja popisa nije javljena")
	}
}
