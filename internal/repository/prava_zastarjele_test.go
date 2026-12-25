package repository

// Izmjena računa s računala kojem odluka računala s ključem mreže nije stigla, a
// uprave na računu više nema. Imena i lozinke su izmišljeni.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

const (
	opisUkljucen         = "uključuje račun globalnog administratora"
	opisLozinkeIUkljucen = opisLozinke + razmakPromjena + opisUkljucen
	telefon              = "031 2"
)

// odbijSLaptopa: osoba na laptopu promijeni lozinku, a računalo s ključem je odbije;
// odbijanje laptopu još ne stigne
func (g gubitak) odbijSLaptopa(t *testing.T) {
	t.Helper()
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	posaljiKanalom(t, g.laptop, g.k, "")
	nuzno(t, OdbijPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, cekaju(t, g.k)[0].VersionID, tkoOdlucuje))
	novaMilisekunda()
}

func (g gubitak) iskljuci(t *testing.T, c *cvor) {
	t.Helper()
	g.m.izmijeniNa(t, c, g.u.ID, func(u *models.User) { u.IsActive = false })
}

func (g gubitak) novaLozinka(t *testing.T, c *cvor, lozinka string) {
	t.Helper()
	novaMilisekunda()
	nuzno(t, g.m.racuni(c).ChangePassword(g.u.ID, lozinka))
	novaMilisekunda()
}

func (g gubitak) opozovi(t *testing.T) {
	t.Helper()
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	novaMilisekunda()
}

// odlukePrijeOpoziva je što računalo s ključem napravi na računu prije opoziva
// uprave, i kakav račun poslije toga mora ostati
var odlukePrijeOpoziva = map[string]struct {
	radi     func(t *testing.T, g gubitak)
	treba    string
	odbijene []string // dotad
	vraca    string   // što bi izmjena s laptopa vratila
}{
	"odbijena lozinka, pa isključen": {func(t *testing.T, g gubitak) {
		g.odbijSLaptopa(t)
		g.iskljuci(t, g.k)
	}, "prava/0", []string{opisLozinke}, opisLozinkeIUkljucen},
	"odbijena lozinka, isključen iz ureda": {func(t *testing.T, g gubitak) {
		g.odbijSLaptopa(t)
		g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "iz-ureda" })
		posaljiKanalom(t, g.ured, g.k, "")
	}, "prava/0", []string{opisLozinke, opisLozinkeIIskljucenja}, opisLozinkeIUkljucen},
	"odbijena lozinka, pa nova": {func(t *testing.T, g gubitak) {
		g.odbijSLaptopa(t)
		g.novaLozinka(t, g.k, "s-kljuca")
	}, "s-kljuca/1", []string{opisLozinke}, opisLozinke},
	"samo isključen": {func(t *testing.T, g gubitak) { g.iskljuci(t, g.k) }, "prava/0", nil, opisUkljucen},
	"isključenje iz ureda čeka": {func(t *testing.T, g gubitak) {
		g.iskljuci(t, g.ured)
		posaljiKanalom(t, g.ured, g.k, "")
	}, "prava/0", nil, opisUkljucen},
	"samo nova lozinka": {func(t *testing.T, g gubitak) {
		g.novaLozinka(t, g.k, "s-kljuca")
	}, "s-kljuca/1", nil, opisLozinke},
}

// Prijava ili novi telefon s laptopa kojem odluka još nije stigla, a na računalo s
// ključem dođu poslije opoziva, ne vrate ni odbijenu ni zamijenjenu lozinku i ne
// uključe isključen račun. Telefon ostaje, a odbijeno se vidi među odlukama; prijava
// nije izmjena, pa se uz nju nema što odbiti. Tako ostane i kad se uprava opet
// dodijeli.
func TestZastarjelaIzmjenaPoslijeOpoziva(t *testing.T) {
	for ime, x := range odlukePrijeOpoziva {
		for sto, izmjena := range map[string]func(t *testing.T, g gubitak){
			"prijava": func(t *testing.T, g gubitak) { nuzno(t, g.m.racuni(g.laptop).MarkLogin(g.u.ID, time.Now())) },
			"telefon": func(t *testing.T, g gubitak) {
				g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
			},
		} {
			t.Run(ime+", "+sto, func(t *testing.T) {
				g := saUpravom(t, noviRacun("ana.anic"))
				x.radi(t, g)
				g.opozovi(t)
				izmjena(t, g)
				posaljiKanalom(t, g.laptop, g.k, "")
				if ima := lozinkaIUkljucen(t, g.k, g.u); ima != x.treba {
					t.Errorf("računalo s ključem odmah: %q, a treba %q", ima, x.treba)
				}
				odbijene := slices.Clone(x.odbijene)
				if sto == "telefon" {
					odbijene = append(odbijene, x.vraca)
				}
				slices.Sort(odbijene)
				g.ostajeSvugdje(t, x.treba, odbijene...)
				if sto == "telefon" {
					g.m.stupciSvugdje(t, sto, g.u, map[string]string{"phone": telefon})
				}
				nova := upravaZa(g.u.ID)
				nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
				g.ostajeSvugdje(t, x.treba, odbijene...)
			})
		}
	}
}

// staraIzmjena: na računalu c, kojem odluka još nije stigla, promijeni se samo broj mobitela
func (g gubitak) staraIzmjena(t *testing.T, c *cvor) {
	t.Helper()
	g.m.izmijeniNa(t, c, g.u.ID, func(u *models.User) { u.MobilePhone = "091 1" })
}

// Kad izmjena s laptopa bude odbijena, tko za to zna može račun s bilo kojeg računala
// opet uključiti. Ured koji je izmjenu dobio izravno s laptopa, prije odluke, i na nju
// dodao svoju, račun time ne uključi.
func TestZastarjelaIzmjenaNeSmetaKasnijoj(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.iskljuci(t, g.k)
	g.opozovi(t)
	g.staraIzmjena(t, g.laptop)
	posaljiKanalom(t, g.laptop, g.ured, "")
	posaljiKanalom(t, g.laptop, g.k, "")
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.Phone = telefon })
	g.ostajeSvugdje(t, "prava/0", opisUkljucen, opisUkljucen)
	g.m.stupciSvugdje(t, "ured", g.u, map[string]string{"phone": telefon})

	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = true })
	g.ostajeSvugdje(t, "prava/1", opisUkljucen, opisUkljucen)
}

// Račun koji je poslije opoziva isključen običnom izmjenom, bez potpisa, može se opet
// uključiti i kad su ispred toga odbijene zastarjele izmjene s istog računala.
func TestZastarjelaIzmjenaPaObicnoIskljucenje(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	odlukePrijeOpoziva["samo nova lozinka"].radi(t, g)
	g.opozovi(t)
	g.staraIzmjena(t, g.ured)
	posaljiKanalom(t, g.ured, g.k, "")
	g.iskljuci(t, g.k)
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.Phone = telefon })
	g.ostajeSvugdje(t, "s-kljuca/0", opisLozinke)
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = true })
	g.ostajeSvugdje(t, "s-kljuca/1", opisLozinke)
}

// izlaziUprave su načini na koje uprava ode, a računalo s ključem to uskladi
var izlaziUprave = map[string]func(t *testing.T, g gubitak){
	"opoziv": func(t *testing.T, g gubitak) { g.opozovi(t) },
	"istek": func(t *testing.T, g gubitak) {
		g.prodjeRok(t)
		nuzno(t, g.m.racuni(g.k).UskladiIstekle(ctxRaz))
		novaMilisekunda()
	},
}

// Račun koji je s odlaskom uprave isključen ostaje isključen i poslije iduće izmjene s
// laptopa koji za to ne zna. Tako je i kad su ranije izmjene s tog laptopa odbijene, i
// kad je zadnje što je laptop dobio prijava zapisana na računalu s ključem.
func TestZastarjelaIzmjenaPoslijeRanijih(t *testing.T) {
	uredIskljuci := func(t *testing.T, g gubitak) {
		g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "iz-ureda" })
	}
	for ime, x := range map[string]struct {
		prije    func(t *testing.T, g gubitak)
		odbijene []string
	}{
		"dvije izmjene s laptopa odbijene": {func(t *testing.T, g gubitak) {
			g.iskljuci(t, g.k)
			for _, broj := range []string{"031 3", "031 4"} {
				g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = broj })
			}
			razmijeniKanalom(t, []*cvor{g.laptop, g.ured})
			uredIskljuci(t, g)
			razmijeniKanalom(t, []*cvor{g.ured, g.k})
		}, []string{opisLozinke, opisUkljucen, opisUkljucen}},
		"prijava na računalu s ključem": {func(t *testing.T, g gubitak) {
			g.iskljuci(t, g.ured)
			nuzno(t, g.m.racuni(g.k).MarkLogin(g.u.ID, time.Now()))
			posaljiKanalom(t, g.k, g.laptop, "")
			posaljiKanalom(t, g.ured, g.k, "")
		}, []string{opisUkljucen}},
	} {
		for izlaz, izadji := range izlaziUprave {
			t.Run(ime+", "+izlaz, func(t *testing.T) {
				g := saUpravom(t, noviRacun("ana.anic"))
				if izlaz == "istek" {
					g.dajRok(t)
				}
				x.prije(t, g)
				izadji(t, g)
				g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
				g.ostajeSvugdje(t, "prava/0", x.odbijene...)
				g.m.stupciSvugdje(t, izlaz, g.u, map[string]string{"phone": telefon})
			})
		}
	}
}

// Ured koji za isključenje zna može račun uključiti i dati mu novu lozinku, i kad je
// prije odlaska uprave odbijena izmjena s laptopa koji za isključenje nije znao.
func TestZastarjelaIzmjenaNeSmetaUkljucenju(t *testing.T) {
	for izlaz, izadji := range izlaziUprave {
		t.Run(izlaz, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			if izlaz == "istek" {
				g.dajRok(t)
			}
			g.iskljuci(t, g.k)
			g.staraIzmjena(t, g.laptop)
			posaljiKanalom(t, g.laptop, g.k, "")
			izadji(t, g)
			g.ostajeSvugdje(t, "prava/0", opisUkljucen)
			g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = true, "nova" })
			g.ostajeSvugdje(t, "nova/1", opisUkljucen)
		})
	}
}

// Od izmjene s računala koje za odluku nije znalo odbija se samo ono staro: nova
// lozinka vrijedi, a isključenje se provede i kad je uz staru lozinku.
func TestZastarjelaIzmjenaNovoOstaje(t *testing.T) {
	iskljuci := func(t *testing.T, g gubitak) { g.iskljuci(t, g.laptop) }
	for ime, x := range map[string]struct {
		prije, izmjena func(t *testing.T, g gubitak)
		treba          string
		odbijene       []string
	}{
		"nova lozinka": {odlukePrijeOpoziva["samo nova lozinka"].radi, func(t *testing.T, g gubitak) {
			g.novaLozinka(t, g.laptop, "druga")
		}, "druga/1", nil},
		"isključenje uz zamijenjenu lozinku": {odlukePrijeOpoziva["samo nova lozinka"].radi, iskljuci,
			"s-kljuca/0", []string{opisLozinkeIIskljucenja}},
		"isključenje uz odbijenu lozinku, bez novog potpisa": {func(t *testing.T, g gubitak) { g.odbijSLaptopa(t) }, iskljuci,
			"prava/0", []string{opisLozinke, opisLozinkeIIskljucenja}},
		"obična izmjena uz novi telefon": {func(*testing.T, gubitak) {}, func(t *testing.T, g gubitak) {
			g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone, u.PasswordHash = telefon, "druga" })
		}, "druga/1", nil},
	} {
		t.Run(ime, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			x.prije(t, g)
			g.opozovi(t)
			x.izmjena(t, g)
			g.ostajeSvugdje(t, x.treba, x.odbijene...)
		})
	}
}

// Račun obrisan odlukom računala s ključem ne vrati izmjena s laptopa koji za to ne
// zna. Opis odbijene je prazan, jer se nema s čime usporediti.
func TestZastarjelaIzmjenaObrisanogRacuna(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	nuzno(t, g.m.racuni(g.ured).DeleteUser(g.u.ID))
	posaljiKanalom(t, g.ured, g.k, "")
	for len(cekaju(t, g.k)) > 0 {
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, cekaju(t, g.k)[0].VersionID, tkoOdlucuje))
	}
	novaMilisekunda()
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
	g.ostajeSvugdje(t, "/", "")
}

// Zahtjev za zastavicu globalnog administratora koji na računu čeka odbije se kad
// računalo s ključem mora potpisati svoju verziju, i vidi se među odlukama.
func TestZastarjelaIzmjenaUzZahtjevKojiCeka(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.iskljuci(t, g.k)
	g.opozovi(t)
	razmijeniKanalom(t, []*cvor{g.k, g.ured})
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	posaljiKanalom(t, g.ured, g.k, "")
	if p := cekaju(t, g.k); len(p) != 1 {
		t.Fatalf("čeka %+v", p)
	}
	g.staraIzmjena(t, g.laptop)
	posaljiKanalom(t, g.laptop, g.k, "")
	if n := len(odbijeno(t, g.k, g.u)); n != 2 {
		t.Errorf("odbijeno %d, a treba 2: %q", n, odbijeno(t, g.k, g.u))
	}
	razmijeniKanalom(t, g.m.sva())
	g.m.stupciSvugdje(t, "zahtjev", g.u, map[string]string{"is_active": "0", "is_global_admin": "0", "password_hash": "prava"})
}

// Zna li se za odluku vidi se po prethodnicama verzije. Kad koje nema, ili ne idu
// unatrag, uzima se da se nije znalo; bez potpisane odluke nema se što znati.
func TestZnaZaOdluku(t *testing.T) {
	ishod := func(id, prethodna string, aktivan bool) ishodVerzije {
		return ishodVerzije{v: ledger.Version{VersionID: id, Supersedes: prethodna}, prava: uJSON(pravaRacuna{Aktivan: aktivan})}
	}
	s := stanjePrava{tocka: "3", verzije: []ishodVerzije{ishod("1", "", true), ishod("3", "1", false),
		ishod("4", "1", true), ishod("5", "4", true), ishod("6", "3", true), ishod("7", "1", false), ishod("8", "8", true)}}
	for prethodna, treba := range map[string]bool{"": false, "1": false, "3": true, "4": false, "5": false, "6": true,
		"7": true, "8": false, "9": false} {
		if ima := s.znaZaOdluku(ledger.Version{Supersedes: prethodna}); ima != treba {
			t.Errorf("poslije %q: %v, a treba %v", prethodna, ima, treba)
		}
	}
	// lanac ide i kroz prijave sa starim podacima, koje same ne odlučuju
	for _, v := range [][2]string{{"a", "3"}, {"b", "1"}, {"c", "a"}} {
		s.zastarjele = append(s.zastarjele, ledger.Version{VersionID: v[0], Supersedes: v[1], Payload: []byte(`{"is_active":true}`)})
	}
	for prethodna, treba := range map[string]bool{"a": true, "b": false, "c": true, "d": false} {
		if ima := s.znaZaOdluku(ledger.Version{Supersedes: prethodna}); ima != treba {
			t.Errorf("poslije prijave %q: %v, a treba %v", prethodna, ima, treba)
		}
	}
	s.tocka = ""
	if !s.znaZaOdluku(ledger.Version{Supersedes: "9"}) {
		t.Error("bez potpisane odluke")
	}
}

// Greška na jednom računu vraća se s njegovom oznakom, ništa se ne upiše napola, a
// ostali računi se usklade. Bez ključa mreže ne radi se ništa.
func TestZastarjelaIzmjenaGreske(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	drugi := noviRacun("iva.ivic")
	drugi.PasswordHash = "prava"
	nuzno(t, g.m.racuni(g.k).CreateUser(&drugi, nil))
	d := upravaZa(drugi.ID)
	nuzno(t, g.m.racuni(g.k).AddDuty(&d))
	razmijeniKanalom(t, g.m.sva())
	var paket []ledger.Version
	for _, id := range []uuid.UUID{g.u.ID, drugi.ID} {
		g.m.izmijeniNa(t, g.k, id, func(u *models.User) { u.IsActive = false })
		g.m.izmijeniNa(t, g.laptop, id, func(u *models.User) { u.Phone = telefon })
		paket = append(paket, zadnjaVerzijaRacuna(t, g.laptop, id))
	}
	g.opozovi(t)
	nuzno(t, g.m.racuni(g.k).RevokeDuty(d.ID))
	_, err := g.k.rec.Apply(ctxRaz, paket)
	nuzno(t, err)
	odbij := func(potpis PotpisMreze) (string, int) {
		t.Helper()
		prije := brojVerzijaUKnjizi(t, g.k)
		err := OdbijZastarjele(ctxRaz, g.k.db, g.k.rec, potpis, paket)
		return fmt.Sprint(err), brojVerzijaUKnjizi(t, g.k) - prije
	}
	if err, n := odbij(nil); err != "<nil>" || n != 0 {
		t.Errorf("bez ključa: %s, upisano %d", err, n)
	}
	uvjet := `WHEN NEW.entity = '` + EntityUsers + `' AND NEW.entity_id = '` + g.u.ID.String() + `'`
	for sto, okidac := range map[string]string{
		"odbijanje": `CREATE TRIGGER kvar BEFORE INSERT ON record_versions WHEN NEW.entity_id LIKE '%` + g.u.ID.String() + `%' AND NEW.entity = '` + EntityPotvrdePrava + `'`,
		"verzija":   `CREATE TRIGGER kvar BEFORE INSERT ON record_versions ` + uvjet,
	} {
		uBazi(t, g.k, okidac+` BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
		// drugi račun usklađen je u prvom krugu, pa u drugom nema što upisati
		if err, _ := odbij(g.m.potpis); !strings.Contains(err, "kvar") || !strings.Contains(err, g.u.ID.String()) || strings.Contains(err, drugi.ID.String()) {
			t.Errorf("%s: %s", sto, err)
		}
		uBazi(t, g.k, `DROP TRIGGER kvar`)
		if a, b := odbijeno(t, g.k, g.u), odbijeno(t, g.k, drugi); len(a) != 0 || len(b) != 1 {
			t.Errorf("%s: odbijeno %q i %q", sto, a, b)
		}
	}
	if err, n := odbij(g.m.potpis); err != "<nil>" || n == 0 {
		t.Errorf("poslije kvara: %s, upisano %d", err, n)
	}
	if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "prava/0" {
		t.Errorf("račun %q", ima)
	}
	nuzno(t, g.k.db.Close())
	if err := OdbijZastarjele(ctxRaz, g.k.db, g.k.rec, g.m.potpis, paket); err == nil {
		t.Error("zatvorena baza: greška nije javljena")
	}
}
