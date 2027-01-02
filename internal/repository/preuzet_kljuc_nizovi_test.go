package repository

// Slučajni nizovi izmjena jednog računa s upravom na tri računala, između kojih usput
// prelazi i ključ mreže, a računalo s ključem vrati se i iz starije kopije. Svaki niz ima stalno sjeme. Lozinka koju je računalo s ključem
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
	// kopija je računalo s ključem otprije, a vraceno je broj vraćanja iz nje. Dok vraćeno
	// računalo svoje odluke ne dobije od svjedoka, ne odlučuje.
	kopija  *cvor
	svjedok *cvor
	vraceno int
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
	posaljiKojihNema(n.t, a, b)
	if a == n.svjedok && b == n.m.kljucem {
		n.svjedok = nil
	}
}

// razmijeni je razmjena svakog računala sa svakim, dvaput
func (n *nizRacuna) razmijeni() {
	for range 2 {
		for _, a := range n.m.sva() {
			for _, b := range n.m.sva() {
				if a != b {
					n.posalji(a, b)
				}
			}
		}
	}
}

// prepisiIliVrati prvi put prepiše računalo s ključem kakvo je sad, a drugi ga put vrati iz
// te kopije. Što je dotad odlučilo, zna svjedok.
func (n *nizRacuna) prepisiIliVrati() {
	if n.kopija == nil {
		n.pisi("kopija")
		n.kopija = kopija(n.t, n.m.kljucem)
		return
	}
	svjedok := n.drugo()
	n.posalji(n.m.kljucem, svjedok)
	n.pisi("vraćeno iz kopije")
	n.gubitak = n.gubitak.vrati(n.t, n.kopija)
	n.kopija, n.svjedok = nil, svjedok
	n.vraceno++
	for _, c := range n.m.ostala { // često mu se prije svjedoka javi drugo računalo
		if c != svjedok && n.r.Intn(3) > 0 {
			n.posalji(c, n.m.kljucem)
		}
	}
}

// dajIliOpozovi: račun dobije upravu, ili mu je računalo s ključem opozove
func (n *nizRacuna) dajIliOpozovi() {
	r := n.m.racuni(n.m.kljucem)
	if n.imaUpravu() {
		n.pisi("opoziv: %v", r.RevokeDuty(n.d.ID))
		return
	}
	d := upravaZa(n.u.ID)
	err := r.AddDuty(&d)
	n.pisi("nova uprava: %v", err)
	if err == nil {
		n.d = d
	}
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
	n.kopija = nil // ono što ključ više nema ne vraća se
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

// uzOdluke su koraci računala s ključem koji dolaze u obzir samo dok svoje odluke zna
func (n *nizRacuna) uzOdluke(q int) {
	switch {
	case n.svjedok != nil:
	case q < 2:
		n.uzKljuc("nova lozinka", func(u *models.User) { u.PasswordHash = n.nova() })
	case q == 2:
		n.iskljucen = n.uzKljuc("isključen", func(u *models.User) { u.IsActive = false }) || n.iskljucen
	case q == 3:
		n.dajIliOpozovi()
	case q == 4:
		n.odluci(n.r.Intn(2) == 0)
	case q == 5:
		n.predaj()
	case q > 5:
		n.prepisiIliVrati()
	}
}

func (n *nizRacuna) korak() {
	novaMilisekunda()
	switch q := n.r.Intn(22); {
	case q < 8:
		n.uzOdluke(q)
	case q < 11:
		n.izmijeni(n.drugo(), "telefon", func(u *models.User) { u.Phone = n.nova() })
	case q == 11:
		n.izmijeni(n.drugo(), "nova lozinka", func(u *models.User) { u.PasswordHash = n.nova() })
	case q == 12:
		n.izmijeni(n.m.kljucem, "mobitel", func(u *models.User) { u.MobilePhone = n.nova() })
	case q == 13:
		c := n.m.sva()[n.r.Intn(3)]
		if stupacRacuna(n.t, c, n.u.ID, "is_active") == "0" && (c != n.m.kljucem || n.svjedok == nil) && n.izmijeni(c, "uključen", func(u *models.User) { u.IsActive = true }) {
			n.iskljucen = false
		}
	case q == 14:
		c := n.m.sva()[n.r.Intn(3)]
		n.pisi("%s pokretanje", c.ime)
		pokreniIznova(n.t, c)
	default:
		n.razmjena()
	}
}

// koraci su broj slučajnih koraka, poslije kojih računalo s ključem zna svoje odluke
func (n *nizRacuna) koraci(broj int) {
	for range broj {
		n.korak()
	}
	if n.svjedok != nil {
		n.posalji(n.svjedok, n.m.kljucem)
	}
}

// vracanje: kad sva računala imaju isto, računalo s ključem se prepiše. Do vraćanja iz te
// kopije promijeni račun s upravom, pa je opozove, a druga računala usto mijenjaju telefon i
// razmjenjuju, slučajnim redom.
func (n *nizRacuna) vracanje() {
	if !n.imaUpravu() {
		n.dajIliOpozovi()
	}
	n.smiri()
	n.kopija = nil
	n.prepisiIliVrati()
	odluke := []func(){func() { n.uzOdluke(n.r.Intn(3)) }, n.dajIliOpozovi}
	odluka := func() {
		odluke[0]()
		odluke = odluke[1:]
	}
	telefon := func(c *cvor) func() {
		return func() { n.izmijeni(c, "telefon", func(u *models.User) { u.Phone = n.nova() }) }
	}
	koraci := []func(){odluka, odluka, telefon(n.m.ostala[0]), telefon(n.m.ostala[1]), n.razmjena, n.razmjena}
	for _, i := range n.r.Perm(len(koraci)) {
		novaMilisekunda()
		koraci[i]()
	}
	n.prepisiIliVrati()
	for range 3 {
		novaMilisekunda()
		n.razmjena()
	}
}

// razmjena je jedan smjer razmjene između dva slučajna računala
func (n *nizRacuna) razmjena() {
	p := n.r.Perm(3)
	n.posalji(n.m.sva()[p[0]], n.m.sva()[p[1]])
}

// smiri razmjenjuje i odbija što čeka dok se sva računala ne slože
func (n *nizRacuna) smiri() {
	n.pisi("--- smirivanje")
	for range 4 {
		n.razmijeni()
		if len(cekaju(n.t, n.m.kljucem)) == 0 {
			break
		}
		novaMilisekunda()
		n.odluci(true)
		novaMilisekunda()
	}
	pokreniIznova(n.t, n.m.sva()...)
	n.potpisi()
	n.razmijeni()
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
		n.razmijeni()
		novaMilisekunda()
	}
	if !n.izmijeni(n.drugo(), "zadnja", func(u *models.User) { u.PasswordHash, u.IsActive = "zadnja", true }) {
		n.t.Error("račun se ne može mijenjati")
	}
	n.razmijeni()
	for _, c := range n.m.sva() {
		if ima := lozinkaIUkljucen(n.t, c, n.u); ima != "zadnja/1" {
			n.t.Errorf("%s: račun %q, a treba zadnja/1", c.ime, ima)
		}
	}
}

// brojNizovaRacuna je koliko nizova test odigra
const brojNizovaRacuna = 24

func TestNizoviRacunaUzKljuc(t *testing.T) {
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	prelazi, vraceno, zabranjene := 0, 0, 0
	for sjeme := range int64(brojNizovaRacuna) {
		t.Run(strconv.FormatInt(sjeme, 10), func(t *testing.T) {
			n := &nizRacuna{gubitak: saUpravom(t, noviRacun("ana.anic")), t: t, r: rand.New(rand.NewSource(sjeme)), zabranjene: map[string]bool{}}
			if sjeme%2 == 0 {
				n.koraci(40)
				n.predaj()
			} else { // bez predaje: novo računalo s ključem pregledalo bi i ono što je vraćeno propustilo
				n.koraci(15)
				n.vracanje()
			}
			n.smiri()
			n.provjeri()
			n.mozeSeMijenjati()
			prelazi, vraceno, zabranjene = prelazi+n.prelazi, vraceno+n.vraceno, zabranjene+len(n.zabranjene)
			if t.Failed() && testing.Verbose() {
				t.Log(strings.Join(n.trag, "\n"))
			}
		})
	}
	if prelazi < brojNizovaRacuna || vraceno < brojNizovaRacuna/2 || zabranjene < brojNizovaRacuna {
		t.Errorf("ključ je prešao %d puta, iz kopije se vratio %d puta, a zamijenjeno je %d lozinki, pa test malo provjerava", prelazi, vraceno, zabranjene)
	}
}
