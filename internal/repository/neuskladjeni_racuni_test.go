package repository

// Računi kojima je uprava istekla, a neki se od njih ne da uskladiti. Imena su izmišljena.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// dvaIstekla je gubitak u kojem osim Ani uprava istekne i Ivi, a i na njezinu računu čeka
// nova lozinka s laptopa
type dvaIstekla struct {
	gubitak
	iva models.User
}

func noviDvaIstekla(t *testing.T) dvaIstekla {
	t.Helper()
	d := dvaIstekla{saUpravom(t, noviRacun("ana.anic")), noviRacun("iva.ivic")}
	d.iva.PasswordHash = "prava"
	nuzno(t, d.m.racuni(d.k).CreateUser(&d.iva, nil))
	duznost := upravaZa(d.iva.ID)
	nuzno(t, d.m.racuni(d.k).AddDuty(&duznost))
	razmijeniKanalom(t, d.m.sva())
	for _, u := range []models.User{d.u, d.iva} {
		d.m.izmijeniNa(t, d.laptop, u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	}
	razmijeniKanalom(t, d.m.sva())
	rok := satIsteka().AddDate(0, 0, 1)
	postaviKraj(t, d.m.racuni(d.k), duznost.ID, &rok)
	postaviKraj(t, d.m.racuni(d.k), d.d.ID, &rok)
	razmijeniKanalom(t, d.m.sva())
	pomakniSat(t, 48)
	return d
}

// kvaroviRacuna su kvarovi zbog kojih se račun id na računalu c ne da uskladiti, a bazi
// inače nije ništa; vraćaju popravak
var kvaroviRacuna = map[string]func(t *testing.T, c *cvor, id string) (popravi func()){
	"odluka se ne da upisati": func(t *testing.T, c *cvor, id string) func() {
		uBazi(t, c, fmt.Sprintf(`CREATE TRIGGER kvar BEFORE INSERT ON record_versions WHEN NEW.entity = '%s' AND instr(NEW.payload, '%s')
			BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`, EntityPotvrdePrava, id))
		return func() { uBazi(t, c, `DROP TRIGGER kvar`) }
	},
	"verzija se ne da pročitati": func(t *testing.T, c *cvor, id string) func() {
		const prva = ` WHERE version_id = (SELECT MIN(version_id) FROM record_versions WHERE entity = ? AND entity_id = ?)`
		uBazi(t, c, `UPDATE record_versions SET schema_version = 'x'`+prva, EntityUsers, id)
		return func() {
			uBazi(t, c, `UPDATE record_versions SET schema_version = ?`+prva, ledger.SchemaVersion, EntityUsers, id)
		}
	},
}

// putoviUskladjivanja su prilike u kojima računalo s ključem usklađuje račune
var putoviUskladjivanja = map[string]func(t *testing.T, g gubitak) error{
	"pokretanje": func(t *testing.T, g gubitak) error {
		pokreniIznova(t, g.k)
		return nil
	},
	"razmjena": func(t *testing.T, g gubitak) error {
		u := noviRacun("osoba-" + uuid.NewString())
		nuzno(t, g.m.racuni(g.ured).CreateUser(&u, nil))
		posaljiKanalom(t, g.ured, g.k, "")
		if n := brojRedaka(t, g.k.db, `SELECT COUNT(*) FROM users WHERE id = ?`, u.ID.String()); n != 1 {
			t.Error("novi račun iz ureda nije primijenjen")
		}
		return nil
	},
	"redovni krug": func(_ *testing.T, g gubitak) error { return g.m.racuni(g.k).UskladiIstekle(ctxRaz) },
	"potpis stanja": func(_ *testing.T, g gubitak) error {
		_, err := PotpisiStanjePrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis)
		return err
	},
}

// Račun koji se ne da uskladiti ne zaustavlja druge: njihova se promjena odbije, a na
// njemu ostaje sve kako je bilo i promjena i dalje čeka. Tako je i poslije svake iduće
// primjene i pokretanja, a kad kvar prođe, uskladi se i on.
func TestNeuskladjenRacunNeSmetaDrugima(t *testing.T) {
	for kvar, pokvari := range kvaroviRacuna {
		for put, radi := range putoviUskladjivanja {
			t.Run(kvar+", "+put, func(t *testing.T) {
				d := noviDvaIstekla(t)
				popravi := pokvari(t, d.k, d.u.ID.String())
				d.k.neuskladjeni = true
				if err := radi(t, d.gubitak); err != nil {
					javljaNeuskladjen(t, err, d.u)
				}
				d.samoAnaCeka(t, "odmah")
				javljaNeuskladjen(t, UskladiIstekleUprave(ctxRaz, d.k.db, d.k.rec, d.m.potpis), d.u)
				for iducePutem, opet := range putoviUskladjivanja {
					_ = opet(t, d.gubitak) // greška je ista kao gore
					d.samoAnaCeka(t, iducePutem)
				}
				popravi()
				d.k.neuskladjeni = false
				nuzno(t, radi(t, d.gubitak))
				nuzno(t, d.m.racuni(d.k).UskladiIstekle(ctxRaz))
				d.ostajeSvugdje(t, "prava/1", opisLozinke)
			})
		}
	}
}

// javljaNeuskladjen: greška imenuje samo račun u
func javljaNeuskladjen(t *testing.T, err error, u models.User) {
	t.Helper()
	n := (*NeuskladjeniRacuni)(nil)
	if !errors.As(err, &n) || !slices.Equal(n.Imena(), []string{imeRacuna(u)}) || n.Racuni[0].ID != u.ID.String() ||
		!strings.Contains(err.Error(), imeRacuna(u)+": "+n.Racuni[0].Razlog.Error()) {
		t.Errorf("greška %v, a treba imenovati samo račun %s", err, imeRacuna(u))
	}
}

// samoAnaCeka: na računalu s ključem oba računa imaju staru lozinku, Ivina je promjena
// odbijena, a Anina i dalje čeka
func (d dvaIstekla) samoAnaCeka(t *testing.T, kada string) {
	t.Helper()
	stanja := func(u models.User) []string {
		ids, err := idsOf(ctxRaz, d.k.db, `SELECT stanje FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ?`, EntityUsers, u.ID.String())
		nuzno(t, err)
		return ids
	}
	if ana, iva := stanja(d.u), stanja(d.iva); !slices.Equal(ana, []string{PravaCeka}) || !slices.Equal(iva, []string{PravaOdbijeno}) {
		t.Errorf("%s: na popisu je Anina promjena %v, a Ivina %v; treba čeka i odbijeno", kada, ana, iva)
	}
	if ana, iva := lozinkaIUkljucen(t, d.k, d.u), lozinkaIUkljucen(t, d.k, d.iva); ana != "prava/1" || iva != "prava/1" {
		t.Errorf("%s: Anin račun %q, Ivin %q; oba trebaju prava/1", kada, ana, iva)
	}
}

// Izmjena s laptopa koji za novu lozinku ne zna stigne dok se račun ne da uskladiti. Tada
// se na računu ništa ne potpisuje, a kad se uskladi, odbije se i ona: stara se lozinka ne
// vrati, a telefon ostaje.
func TestNeuskladjenRacunZastarjelaIzmjena(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.dajRok(t)
	g.novaLozinka(t, g.k, "s-kljuca")
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	posaljiKanalom(t, g.ured, g.k, "")
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = telefon })
	g.prodjeRok(t)
	popravi := kvaroviRacuna["odluka se ne da upisati"](t, g.k, g.u.ID.String())
	g.k.neuskladjeni = true
	posaljiKanalom(t, g.laptop, g.k, "")
	if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "s-kljuca/1" || len(cekaju(t, g.k)) != 1 || len(odbijeno(t, g.k, g.u)) != 0 {
		t.Errorf("uz kvar: račun %q, čeka %d, odbijeno %q; treba s-kljuca/1, 1 i ništa", ima, len(cekaju(t, g.k)), odbijeno(t, g.k, g.u))
	}
	popravi()
	g.k.neuskladjeni = false
	pokreniIznova(t, g.k)
	g.ostajeSvugdje(t, "s-kljuca/1", opisLozinke, opisLozinke)
	g.m.stupciSvugdje(t, "na kraju", g.u, map[string]string{"phone": telefon})
}

// Kad zapne sama baza, usklađivanje stane i ništa se ne spremi, a primjena uz takvu grešku
// ne mijenja nijedan račun. Ostali zapisi prolaze.
func TestNeuskladjeniUzGreskuBaze(t *testing.T) {
	d := noviDvaIstekla(t)
	var greska error
	nuzno(t, uTransakciji(t, d.k, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctxRaz, `PRAGMA query_only = ON`)
		nuzno(t, err)
		greska = uskladiIstekle(ctxRaz, tx, d.k.rec, d.m.potpis)
		_, err = tx.ExecContext(ctxRaz, `PRAGMA query_only = OFF`)
		return err
	}))
	if samo := (*NeuskladjeniRacuni)(nil); greska == nil || errors.As(greska, &samo) {
		t.Fatalf("baza u koju se ne može pisati: %v", greska)
	}
	uBazi(t, d.k, `DELETE FROM duties WHERE user_id = ?`, d.iva.ID.String())
	verzije, err := d.k.rec.LatestOf(ctxRaz, SurfaceEntities)
	nuzno(t, err)
	bezRacuna := slices.DeleteFunc(slices.Clone(verzije), func(v ledger.Version) bool { return v.Entity == EntityUsers })
	n, err := ReplaySurface(BezNeuskladjenih(ctxRaz, greska), d.k.db, d.k.rec)
	if err != nil || n != len(bezRacuna) || n == len(verzije) {
		t.Errorf("obnovljeno %d zapisa, %v; treba %d, bez računa", n, err, len(bezRacuna))
	}
	if ima := brojRedaka(t, d.k.db, `SELECT COUNT(*) FROM duties WHERE user_id = ?`, d.iva.ID.String()); ima != 1 {
		t.Error("dužnost nije obnovljena")
	}
	if ceka := cekaju(t, d.k); len(ceka) != 2 || lozinkaIUkljucen(t, d.k, d.u) != "prava/1" {
		t.Errorf("poslije primjene čeka %d, račun %q; treba 2 i prava/1", len(ceka), lozinkaIUkljucen(t, d.k, d.u))
	}
	if p, _ := BezNeuskladjenih(ctxRaz, nil).Value(kljucPreskocenih{}).(preskoceniRacuni); p.svi || preskoceno(ctxRaz, EntityUsers, d.u.ID.String()) {
		t.Error("bez greške se ne preskače ništa")
	}
}

// Što je greška računa, a što baze
func TestGreskaBaze(t *testing.T) {
	c := noviCvor(t, "racunalo-a")
	upit := func(q string) error {
		_, err := c.db.Exec(q)
		return err
	}
	prekinut, prekini := context.WithCancel(ctxRaz)
	prekini()
	for ime, x := range map[string]struct {
		ctx  context.Context
		err  error
		baza bool
	}{
		"uvjet tablice":      {ctxRaz, upit(`INSERT INTO users (id) VALUES (NULL)`), false},
		"sadržaj zapisa":     {ctxRaz, errNemaPrava, false},
		"nema tablice":       {ctxRaz, upit(`SELECT 1 FROM nema`), true},
		"gotova transakcija": {ctxRaz, fmt.Errorf("upis: %w", sql.ErrTxDone), true},
		"zatvorena veza":     {ctxRaz, sql.ErrConnDone, true},
		"neispravna veza":    {ctxRaz, driver.ErrBadConn, true},
		"prekid":             {prekinut, errNemaPrava, true},
	} {
		if x.err == nil || greskaBaze(x.ctx, x.err) != x.baza {
			t.Errorf("%s (%v): greška baze %v, a treba %v", ime, x.err, !x.baza, x.baza)
		}
	}
}

// Račun se u poruci zove imenom s površine, pa onim s popisa promjena, a kad nema ni
// njega, oznakom
func TestImeZaPopis(t *testing.T) {
	d := noviDvaIstekla(t)
	id := d.u.ID.String()
	var tx *sql.Tx
	nuzno(t, uTransakciji(t, d.k, func(otvorena *sql.Tx) error {
		tx = otvorena
		for _, korak := range []struct{ upit, treba string }{
			{`UPDATE users SET full_name = 'Ana Horvat'`, "Ana Horvat (ana.anic)"},
			{`DELETE FROM users WHERE username = 'ana.anic'`, imeRacuna(d.u)},
			{`DELETE FROM prava_na_potvrdi`, id},
		} {
			_, err := tx.ExecContext(ctxRaz, korak.upit)
			nuzno(t, err)
			if ime := imeZaPopis(ctxRaz, tx, id); ime != korak.treba {
				t.Errorf("poslije %q: %q, a treba %q", korak.upit, ime, korak.treba)
			}
		}
		return nil
	}))
	if ime := imeZaPopis(ctxRaz, tx, id); ime != id {
		t.Errorf("uz grešku čitanja: %q", ime)
	}
}
