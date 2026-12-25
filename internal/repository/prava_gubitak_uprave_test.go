package repository

// Račun gubi upravu dok na njemu nešto čeka odluku računala s ključem mreže.
// Imena su izmišljena.

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// gubitak je mreža u kojoj na računu osobe s upravom čeka promjena s laptopa
type gubitak struct {
	m               mrezaRacunala
	k, laptop, ured *cvor
	u               models.User
	d               models.Duty
}

// opisPristupa je promjena koja u gubitku čeka
const opisPristupa = "mijenja lozinku; uključuje račun globalnog administratora"

// cekaPristup: račun je na računalu s ključem isključen, a laptop ga uključi i
// postavi lozinku
func cekaPristup(t *testing.T) gubitak {
	t.Helper()
	m, k, laptop, ured := mrezaSUpravom(t)
	g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: noviRacun("ana.anic")}
	g.u.PasswordHash = "prava"
	nuzno(t, m.racuni(k).CreateUser(&g.u, nil))
	g.d = upravaZa(g.u.ID)
	nuzno(t, m.racuni(k).AddDuty(&g.d))
	m.izmijeniNa(t, k, g.u.ID, func(u *models.User) { u.IsActive = false })
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = true, "s-laptopa" })
	return g
}

// potvrdi na računalu s ključem potvrđuje promjene entiteta
func (g gubitak) potvrdi(t *testing.T, entitet string, kasna bool) {
	t.Helper()
	n := 0
	for _, p := range g.m.cekajuUzKljuc(t, g.k) {
		if p.Entitet == entitet && p.Kasna == kasna {
			nuzno(t, PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, p.VersionID, tkoOdlucuje))
			n++
		}
	}
	if n != 1 {
		t.Fatalf("potvrđeno %d promjena (%s, zakašnjela %v), a treba jedna", n, entitet, kasna)
	}
	novaMilisekunda()
}

// odbijeno su promjene računa koje na računalu c stoje među odlukama kao odbijene,
// po abecedi: odbijene su u istoj sekundi, pa im red na popisu nije stalan
func odbijeno(t *testing.T, c *cvor, u models.User) []string {
	t.Helper()
	_, odluke, err := PromjenePrava(ctxRaz, c.db, c.rec, nil, 50)
	nuzno(t, err)
	var out []string
	for _, p := range odluke {
		if p.Zapis == u.ID.String() && p.Stanje == PravaOdbijeno {
			out = append(out, p.Promjene)
		}
	}
	slices.Sort(out)
	return out
}

// ostajeSvugdje: račun na svim računalima i na novom ima treba, ništa ne čeka, a
// odbijena promjena stoji među odlukama, odmah i poslije pokretanja
func (g gubitak) ostajeSvugdje(t *testing.T, treba string, odbijene ...string) {
	t.Helper()
	razmijeniKanalom(t, g.m.sva())
	novo := noviCvor(t, "novo-racunalo")
	uMrezu(t, novo, g.m.potpis.kljuc.Public)
	posaljiKanalom(t, g.k, novo, "")
	for _, kada := range []string{"odmah", "poslije pokretanja"} {
		for _, c := range append(g.m.sva(), novo) {
			if ima, o := lozinkaIUkljucen(t, c, g.u), odbijeno(t, c, g.u); ima != treba || len(cekaju(t, c)) != 0 || !slices.Equal(o, odbijene) {
				t.Errorf("%s, %s: račun %q, čeka %d, odbijeno %q; treba %q, 0, %q", kada, c.ime, ima, len(cekaju(t, c)), o, treba, odbijene)
			}
		}
		pokreniIznova(t, append(g.m.sva(), novo)...)
	}
}

// Kako god uprava ode, promjena koja daje pristup, a čekala je, ne prođe sama:
// računalo s ključem je odbije, i to se vidi među odlukama. Nova dodjela uprave
// ne vrati ni lozinku ni pristup.
func TestGubitakUpraveOdbijaStoCeka(t *testing.T) {
	for put, makni := range map[string]func(t *testing.T, g gubitak){
		"opoziv": func(t *testing.T, g gubitak) { nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID)) },
		"druga uloga": func(t *testing.T, g gubitak) {
			g.d.Role = models.RoleGuest
			nuzno(t, g.m.racuni(g.k).UpdateDuty(&g.d))
		},
		"istek dužnosti": func(t *testing.T, g gubitak) {
			prosao := time.Now().Add(-time.Hour)
			nuzno(t, g.m.racuni(g.k).PostaviIstek(g.d.ID, &prosao))
		},
		"potvrda opoziva s drugog računala": func(t *testing.T, g gubitak) {
			nuzno(t, g.m.racuni(g.ured).RevokeDuty(g.d.ID))
			razmijeniKanalom(t, []*cvor{g.k, g.ured})
			g.potvrdi(t, EntityDuties, false)
		},
		"zakašnjeli opoziv s popisa": func(t *testing.T, g gubitak) {
			istek, dulje := time.Now().Add(time.Hour), time.Now().Add(2*time.Hour)
			nuzno(t, g.m.racuni(g.k).PostaviIstek(g.d.ID, &istek))
			razmijeniKanalom(t, []*cvor{g.k, g.ured})
			nuzno(t, g.m.racuni(g.ured).RevokeDuty(g.d.ID))
			novaMilisekunda()
			nuzno(t, g.m.racuni(g.k).PostaviIstek(g.d.ID, &dulje)) // produljenje se potpisuje
			razmijeniKanalom(t, []*cvor{g.k, g.ured})
			g.potvrdi(t, EntityDuties, true)
		},
	} {
		t.Run(put, func(t *testing.T) {
			g := cekaPristup(t)
			posaljiKanalom(t, g.laptop, g.k, "")
			if p := cekaju(t, g.k); len(p) != 1 || p[0].Promjene != opisPristupa {
				t.Fatalf("čeka %+v, a treba „%s”", p, opisPristupa)
			}
			makni(t, g)
			g.ostajeSvugdje(t, "prava/0", opisPristupa)
			novaMilisekunda()
			nova := upravaZa(g.u.ID)
			nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
			g.ostajeSvugdje(t, "prava/0", opisPristupa)
		})
	}
}

// Opoziv napravljen na računalu koje ključ dobije tek poslije vrijedi od potpisa,
// pa se i promjena koja čeka odbije tada
func TestGubitakUpraveUzPreuzetKljuc(t *testing.T) {
	g := cekaPristup(t)
	posaljiKanalom(t, g.laptop, g.ured, "")
	nuzno(t, g.m.racuni(g.ured).RevokeDuty(g.d.ID))
	_, err := PotpisiStanjePrava(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis)
	nuzno(t, err)
	if ima := lozinkaIUkljucen(t, g.ured, g.u); ima != "prava/0" || len(cekaju(t, g.ured)) != 0 {
		t.Errorf("odmah nakon preuzimanja: račun %q, čeka %d", ima, len(cekaju(t, g.ured)))
	}
	g.ostajeSvugdje(t, "prava/0", opisPristupa)
}

// Upravu daje zastavica: potvrda da se skida ne pušta kasniju lozinku s istog
// računala, a potvrda brisanja ne vraća račun kasnijom promjenom s drugoga
func TestGubitakZastaviceIBrisanje(t *testing.T) {
	novi := func(t *testing.T) gubitak {
		m, k, laptop, ured := mrezaSUpravom(t)
		g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: noviAdmin("iva.ivic")}
		g.u.PasswordHash = "prava"
		nuzno(t, m.racuni(k).CreateUser(&g.u, nil))
		razmijeniKanalom(t, m.sva())
		return g
	}
	potvrdiNajstariju := func(t *testing.T, g gubitak) {
		razmijeniKanalom(t, g.m.sva())
		p := cekaju(t, g.k) // najnovija prva
		if len(p) != 2 {
			t.Fatalf("čeka %+v, a trebaju dvije", p)
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, p[1].VersionID, tkoOdlucuje))
	}
	t.Run("zastavica", func(t *testing.T) {
		g := novi(t)
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
		g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
		potvrdiNajstariju(t, g)
		g.ostajeSvugdje(t, "prava/1", opisLozinke)
	})
	t.Run("brisanje", func(t *testing.T) {
		g := novi(t)
		novaMilisekunda()
		nuzno(t, g.m.racuni(g.laptop).DeleteUser(g.u.ID))
		g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsGlobalAdmin, u.PasswordHash = false, "s-ureda" })
		potvrdiNajstariju(t, g)
		razmijeniKanalom(t, g.m.sva())
		pokreniIznova(t, g.m.sva()...)
		for _, c := range g.m.sva() {
			if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM users WHERE id = ?`, g.u.ID.String()); n != 0 || len(cekaju(t, c)) != 0 {
				t.Errorf("%s: računa %d, čeka %d, a treba 0 i 0", c.ime, n, len(cekaju(t, c)))
			}
		}
	})
}

// Isključenje koje je čekalo samo oduzima pristup, pa se s opozivom provede. Od
// više promjena s laptopa odbiju se sve koje daju pristup.
func TestGubitakUpraveProvodiOduzimanje(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: noviRacun("ana.anic")}
	g.u.PasswordHash = "prava"
	nuzno(t, m.racuni(k).CreateUser(&g.u, nil))
	g.d = upravaZa(g.u.ID)
	nuzno(t, m.racuni(k).AddDuty(&g.d))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.IsActive = false })
	m.izmijeniNa(t, ured, g.u.ID, func(u *models.User) { u.PasswordHash = "s-ureda" })
	m.izmijeniNa(t, ured, g.u.ID, func(u *models.User) { u.PasswordHash = "opet-s-ureda" })
	razmijeniKanalom(t, m.sva())
	if n := len(cekaju(t, k)); n != 3 {
		t.Fatalf("čeka %d, a trebaju tri", n)
	}
	nuzno(t, m.racuni(k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, "prava/0", opisPristupa, opisPristupa)
}

// Opoziv ne zapne ni kad promjena koja čeka nosi vrijeme koje na računalu s
// ključem još nije došlo: odbijanje vrijedi gdje god ona stajala
func TestGubitakUpraveUzSatDrugogRacunala(t *testing.T) {
	for _, pomak := range []time.Duration{2 * time.Hour, 72 * time.Hour} {
		t.Run(pomak.String(), func(t *testing.T) {
			g := cekaPristup(t)
			uzSat(pomak, func() {
				g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-sutra" })
			})
			posaljiKanalom(t, g.laptop, g.k, "")
			if n := len(cekaju(t, g.k)); n != 2 {
				t.Fatalf("čeka %d, a trebaju dvije", n)
			}
			novaSekunda()
			nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
			g.ostajeSvugdje(t, "prava/0", opisPristupa, opisPristupa)
		})
	}
}

// Greška pri odbijanju vraća se, pa se opoziv ne spremi napola
func TestGubitakUpraveGreskeBaze(t *testing.T) {
	g := cekaPristup(t)
	posaljiKanalom(t, g.laptop, g.k, "")
	bezKnjige := func(f func(tx *sql.Tx) error) error {
		return uTransakciji(t, g.k, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctxRaz, `DROP TABLE record_versions`)
			nuzno(t, err)
			return f(tx)
		})
	}
	var prije racuniPrije
	nuzno(t, uTransakciji(t, g.k, func(tx *sql.Tx) error {
		prije = procitajPrije(ctxRaz, tx, g.m.potpis, g.u.ID.String())
		return prije.err
	}))
	if len(prije.racuni) != 1 || !prije.racuni[0].uprava || len(prije.racuni[0].ceka) != 1 {
		t.Fatalf("račun prije opoziva %+v", prije)
	}
	if err := bezKnjige(func(tx *sql.Tx) error { return odbijBezUprave(ctxRaz, tx, g.k.rec, g.m.potpis, prije) }); err == nil {
		t.Error("greška pri odbijanju nije javljena")
	}
	if err := bezKnjige(func(tx *sql.Tx) error {
		return racuniPrijeOdluke(ctxRaz, tx, g.m.potpis, ledger.Version{Entity: EntityDuties, EntityID: g.d.ID.String()}).err
	}); err == nil {
		t.Error("greška pri čitanju računa dužnosti nije javljena")
	}
}

// Odbijanje o drugom sadržaju iste oznake ne tiče se verzije: promjena običnog
// računa i uz njega vrijedi, a ne čeka kao da račun ima upravu
func TestOdbijanjeDrugogSadrzajaNeZadrziObicanRacun(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	v := zadnjaVerzijaRacuna(t, laptop, u.ID)
	druga := v
	druga.Payload = []byte(`{"id":"` + u.ID.String() + `"}`)
	nuzno(t, uTransakciji2(k, func(tx *sql.Tx) error { return potpisiOdbijanje(ctxRaz, tx, k.rec, m.potpis, druga) }))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if ima := lozinkaIUkljucen(t, c, u); ima != "s-laptopa/1" || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: račun %q, čeka %d; treba s-laptopa/1 i 0", c.ime, ima, len(cekaju(t, c)))
		}
	}
}
