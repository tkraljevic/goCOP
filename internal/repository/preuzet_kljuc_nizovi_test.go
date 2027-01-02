package repository

// Slučajni nizovi izmjena jednog računa s upravom na tri računala, između kojih usput
// prelazi i ključ mreže. Svaki niz ima stalno sjeme. Lozinka koju je računalo s ključem
// zamijenilo ili odbilo ne smije se vratiti ni na jednom računalu, isključen račun smije
// uključiti samo tko za isključenje zna, a na kraju svi imaju isto i račun se može mijenjati.
// Imena i lozinke su izmišljeni.

import (
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/models"
)

type nizRacuna struct {
	gubitak
	t    *testing.T
	r    *rand.Rand
	trag []string
	broj int
	// zabranjene su lozinke koje je računalo s ključem zamijenilo ili odbilo
	zabranjene map[string]bool
	// iskljucen: račun je uz ključ isključen dok je imao upravu, a otad ga nitko nije uključio
	iskljucen bool
	prelazi   int
}

func (n *nizRacuna) pisi(oblik string, args ...any) {
	n.trag = append(n.trag, fmt.Sprintf(oblik, args...))
}

// drugo je slučajno računalo bez ključa mreže
func (n *nizRacuna) drugo() *cvor { return n.m.ostala[n.r.Intn(len(n.m.ostala))] }

func (n *nizRacuna) lozinkaNa(c *cvor) string { return stupacRacuna(n.t, c, n.u.ID, "password_hash") }

// imaUpravu: na računalu s ključem dužnost uprave vrijedi
func (n *nizRacuna) imaUpravu() bool { return vrijediNa(n.t, n.m.kljucem, n.d.ID) }

// izmijeni mijenja račun na računalu c kao obrazac; dok mu izmjena čeka, ne može
func (n *nizRacuna) izmijeni(c *cvor, opis string, kako func(u *models.User)) bool {
	r := n.m.racuni(c)
	u, err := r.GetUserByID(n.u.ID)
	nuzno(n.t, err)
	kako(u)
	err = r.UpdateUser(u)
	n.pisi("%s %s: %v", c.ime, opis, err)
	return err == nil
}

// uzKljuc je izmjena na računalu s ključem. Dok račun ima upravu, ona se potpiše, pa se
// lozinka koju je zamijenila ne smije vratiti.
func (n *nizRacuna) uzKljuc(opis string, kako func(u *models.User)) bool {
	prije := n.lozinkaNa(n.m.kljucem)
	if !n.imaUpravu() || !n.izmijeni(n.m.kljucem, opis, kako) {
		return false
	}
	n.zabranjene[prije] = true
	delete(n.zabranjene, n.lozinkaNa(n.m.kljucem))
	return true
}

func (n *nizRacuna) nova() string {
	n.broj++
	return fmt.Sprintf("lozinka-%d", n.broj)
}

func (n *nizRacuna) posalji(a, b *cvor) {
	n.pisi("%s -> %s", a.ime, b.ime)
	posaljiKanalom(n.t, a, b, "")
}

// odluci odbija sve što čeka, ili potvrđuje najstarije
func (n *nizRacuna) odluci(odbij bool) {
	k := n.m.kljucem
	for _, p := range cekaju(n.t, k) {
		lozinka := n.lozinkaVerzije(k, p.VersionID)
		prije := n.lozinkaNa(k)
		if odbij {
			n.pisi("odbijeno %s: %v", p.Promjene, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, n.m.potpis, p.VersionID, tkoOdlucuje))
			n.zabranjene[lozinka] = n.zabranjene[lozinka] || lozinka != prije
			continue
		}
		n.pisi("potvrđeno %s: %v", p.Promjene, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, n.m.potpis, p.VersionID, tkoOdlucuje))
		n.zabranjene[prije], n.iskljucen = true, false
		delete(n.zabranjene, n.lozinkaNa(k))
		return
	}
}

// lozinkaVerzije je lozinka u verziji računa; prazno za verziju dužnosti
func (n *nizRacuna) lozinkaVerzije(c *cvor, versionID string) (lozinka string) {
	nuzno(n.t, c.db.QueryRow(`SELECT COALESCE(payload ->> '$.password_hash', '') FROM record_versions WHERE version_id = ?`, versionID).Scan(&lozinka))
	return lozinka
}

// predaj: ključ dobije drugo računalo, koje zna sve što i dotadašnje. Program nekad stane
// prije nego što išta potpiše.
func (n *nizRacuna) predaj() {
	c := n.drugo()
	n.posalji(n.m.kljucem, c)
	n.pisi("ključ dobiva %s", c.ime)
	n.prelazi++
	n.m.predajKljuc(c)
	if n.r.Intn(2) == 0 {
		pokreniIznova(n.t, c)
	}
	n.potpisi()
}

func (n *nizRacuna) potpisi() {
	_, err := PotpisiStanjePrava(ctxRaz, n.m.kljucem.db, n.m.kljucem.rec, n.m.potpis)
	nuzno(n.t, err)
}

func (n *nizRacuna) korak() {
	novaMilisekunda()
	switch q := n.r.Intn(20); {
	case q < 4:
		n.izmijeni(n.drugo(), "telefon", func(u *models.User) { u.Phone = n.nova() })
	case q == 4:
		n.izmijeni(n.drugo(), "nova lozinka", func(u *models.User) { u.PasswordHash = n.nova() })
	case q < 7:
		n.uzKljuc("nova lozinka", func(u *models.User) { u.PasswordHash = n.nova() })
	case q == 7:
		n.iskljucen = n.uzKljuc("isključen", func(u *models.User) { u.IsActive = false }) || n.iskljucen
	case q == 8:
		c := n.m.sva()[n.r.Intn(3)]
		if stupacRacuna(n.t, c, n.u.ID, "is_active") == "0" && n.izmijeni(c, "uključen", func(u *models.User) { u.IsActive = true }) {
			n.iskljucen = false
		}
	case q == 9 && n.imaUpravu():
		n.pisi("opoziv: %v", n.m.racuni(n.m.kljucem).RevokeDuty(n.d.ID))
	case q == 10:
		n.odluci(n.r.Intn(2) == 0)
	case q == 11:
		n.predaj()
	case q == 12:
		c := n.m.sva()[n.r.Intn(3)]
		n.pisi("%s pokretanje", c.ime)
		pokreniIznova(n.t, c)
	default:
		p := n.r.Perm(3)
		n.posalji(n.m.sva()[p[0]], n.m.sva()[p[1]])
	}
}

// smiri razmjenjuje i odbija što čeka dok se sva računala ne slože
func (n *nizRacuna) smiri() {
	n.pisi("--- kraj")
	for range 4 {
		razmijeniKanalom(n.t, n.m.sva())
		if len(cekaju(n.t, n.m.kljucem)) == 0 {
			break
		}
		novaMilisekunda()
		n.odluci(true)
		novaMilisekunda()
	}
	pokreniIznova(n.t, n.m.sva()...)
	n.potpisi()
	razmijeniKanalom(n.t, n.m.sva())
}

func (n *nizRacuna) provjeri() {
	n.t.Helper()
	novo := noviCvor(n.t, "novo-racunalo")
	uMrezu(n.t, novo, n.m.potpis.kljuc.Public)
	posaljiKanalom(n.t, n.m.kljucem, novo, "")
	treba := lozinkaIUkljucen(n.t, n.m.kljucem, n.u)
	for _, c := range append(n.m.sva(), novo) {
		ima := lozinkaIUkljucen(n.t, c, n.u)
		lozinka, ukljucen, _ := strings.Cut(ima, "/")
		switch {
		case ima != treba:
			n.t.Errorf("%s: račun %q, a na računalu s ključem %q", c.ime, ima, treba)
		case n.zabranjene[lozinka]:
			n.t.Errorf("%s: vratila se stara lozinka %q", c.ime, lozinka)
		case n.iskljucen && ukljucen != "0":
			n.t.Errorf("%s: isključen račun opet je uključen", c.ime)
		}
	}
	if x := brojRedaka(n.t, n.m.kljucem.db, `SELECT COUNT(*) FROM racuni_za_pregled`); x != 0 {
		n.t.Errorf("usporedbu još čeka %d izmjena", x)
	}
}

// mozeSeMijenjati: kad uprave nema, novu lozinku i uključenje s bilo kojeg računala svi prime
func (n *nizRacuna) mozeSeMijenjati() {
	n.t.Helper()
	novaMilisekunda()
	if n.imaUpravu() {
		nuzno(n.t, n.m.racuni(n.m.kljucem).RevokeDuty(n.d.ID))
		razmijeniKanalom(n.t, n.m.sva())
		novaMilisekunda()
	}
	if !n.izmijeni(n.drugo(), "zadnja", func(u *models.User) { u.PasswordHash, u.IsActive = "zadnja", true }) {
		n.t.Error("račun se ne može mijenjati")
	}
	razmijeniKanalom(n.t, n.m.sva())
	for _, c := range n.m.sva() {
		if ima := lozinkaIUkljucen(n.t, c, n.u); ima != "zadnja/1" {
			n.t.Errorf("%s: račun %q, a treba zadnja/1", c.ime, ima)
		}
	}
}

// brojNizovaRacuna je koliko nizova test odigra
const brojNizovaRacuna = 25

func TestNizoviRacunaUzKljuc(t *testing.T) {
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	prelazi, zabranjene := 0, 0
	for sjeme := range int64(brojNizovaRacuna) {
		t.Run(strconv.FormatInt(sjeme, 10), func(t *testing.T) {
			n := &nizRacuna{gubitak: saUpravom(t, noviRacun("ana.anic")), t: t, r: rand.New(rand.NewSource(sjeme)), zabranjene: map[string]bool{}}
			for range 40 {
				n.korak()
			}
			n.predaj()
			n.smiri()
			n.provjeri()
			n.mozeSeMijenjati()
			prelazi, zabranjene = prelazi+n.prelazi, zabranjene+len(n.zabranjene)
			if t.Failed() && testing.Verbose() {
				t.Log(strings.Join(n.trag, "\n"))
			}
		})
	}
	if prelazi < 2*brojNizovaRacuna || zabranjene < brojNizovaRacuna {
		t.Errorf("ključ je prešao samo %d puta, a zamijenjeno je %d lozinki, pa test malo provjerava", prelazi, zabranjene)
	}
}
