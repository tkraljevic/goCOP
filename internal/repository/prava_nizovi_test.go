package repository

// Slučajni nizovi izmjena prava na tri računala: jedno drži ključ mreže, a
// jedno se dugo ne javlja. Svaki niz ima stalno sjeme. Provjerava se da na
// kraju svi imaju isto, i novo računalo koje sve dobije odjednom, i da je
// svako oduzimanje s drugog računala bilo na popisu računala s ključem.
// Imena su izmišljena.

import (
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// oduzetoDrugdje je oduzimanje napisano na računalu bez ključa mreže
type oduzetoDrugdje struct {
	verzija, pravo, cvor string
}

type nizPrava struct {
	t        *testing.T
	m        mrezaRacunala
	r        *rand.Rand
	svi      []*cvor // prvo drži ključ mreže, drugo se dugo ne javlja
	racuni   []uuid.UUID
	trag     []string
	oduzeto  map[string]oduzetoDrugdje // zadnje po pravu
	vidjeno  map[string]bool           // verzije koje su bile na popisu računala s ključem
	obicni   map[string]bool           // isključenje računa koji pri primitku na računalu s ključem nije bio uprava
	izricito map[string]string         // pravo → zadnja verzija s njim koju je računalo s ključem napisalo ili potvrdilo
}

func (n *nizPrava) pisi(f string, a ...any) { n.trag = append(n.trag, fmt.Sprintf(f, a...)) }

func (n *nizPrava) greska(f string, a ...any) {
	n.t.Helper()
	n.t.Errorf(f+"\n%s", append(a, strings.Join(n.trag, "\n"))...)
}

// redci su redci upita, stupci kao tekst
func (n *nizPrava) redci(c *cvor, upit string, args ...any) [][]string {
	n.t.Helper()
	rows, err := c.db.Query(upit, args...)
	nuzno(n.t, err)
	defer rows.Close()
	stupci, err := rows.Columns()
	nuzno(n.t, err)
	var out [][]string
	for rows.Next() {
		v, p := make([]any, len(stupci)), make([]any, len(stupci))
		for i := range v {
			p[i] = &v[i]
		}
		nuzno(n.t, rows.Scan(p...))
		redak := make([]string, len(v))
		for i := range v {
			redak[i] = fmt.Sprint(v[i])
			if kad, ok := v[i].(time.Time); ok {
				redak[i] = kad.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)
			}
		}
		out = append(out, redak)
	}
	nuzno(n.t, rows.Err())
	return out
}

// prava su prava uprave na površini računala c: zastavica i uključenost
// računa („users/oznaka/zastavica”) i dužnosti uprave
func (n *nizPrava) prava(c *cvor) map[string]bool {
	out := map[string]bool{}
	for _, x := range n.redci(c, `SELECT id, is_global_admin = 1, is_active = 1 FROM users`) {
		out["users/"+x[0]+"/zastavica"], out["users/"+x[0]+"/ukljucen"] = x[1] == "1", x[2] == "1"
	}
	for _, x := range n.redci(c, `SELECT id, role, is_active = 1 FROM duties`) {
		out["duties/"+x[0]+"/uprava"] = x[2] == "1" && models.Role(x[1]).RazinaUprave() == 1
	}
	return out
}

// uprava javlja ima li račun na računalu c upravu, zastavicom ili dužnošću
func (n *nizPrava) uprava(c *cvor, racun string) bool {
	for _, x := range n.redci(c, `SELECT u.is_global_admin = 1, COALESCE(d.role, '') FROM users u
		LEFT JOIN duties d ON d.user_id = u.id AND d.is_active = 1 WHERE u.id = ?`, racun) {
		if x[0] == "1" || models.Role(x[1]).RazinaUprave() == 1 {
			return true
		}
	}
	return false
}

// zapamtiPopis pamti što je dosad bilo na popisu računala s ključem
func (n *nizPrava) zapamtiPopis() {
	k := n.svi[0]
	for _, p := range cekaju(n.t, k) {
		n.vidjeno[p.VersionID] = true
	}
	for _, x := range n.redci(k, `SELECT version_id FROM prava_na_potvrdi WHERE stanje IN (?, ?, ?)`, PravaCeka, PravaPotvrdeno, PravaOdbijeno) {
		n.vidjeno[x[0]] = true
	}
}

// izmijeni radi izmjenu na računalu c i pamti koja je prava promijenila.
// Izmjena smije biti odbijena, npr. dok o računu nešto čeka.
func (n *nizPrava) izmijeni(c *cvor, opis string, f func() error) {
	prije := n.prava(c)
	zadnji := n.redci(c, `SELECT COALESCE(MAX(rowid), 0) FROM record_versions`)[0][0]
	err := f()
	n.pisi("%s %s: %v", c.ime, opis, err)
	poslije := n.prava(c)
	for _, v := range n.redci(c, `SELECT version_id, entity || '/' || entity_id || '/' FROM record_versions
		WHERE rowid > CAST(? AS INTEGER) AND entity IN ('users', 'duties') ORDER BY version_id`, zadnji) {
		for pravo, ima := range poslije {
			switch {
			case !strings.HasPrefix(pravo, v[1]) || prije[pravo] == ima:
			case c == n.svi[0]:
				n.izricito[pravo] = v[0]
			case !ima:
				n.oduzeto[pravo] = oduzetoDrugdje{verzija: v[0], pravo: pravo, cvor: c.ime}
			default:
				delete(n.oduzeto, pravo)
			}
		}
	}
	n.zapamtiPopis()
}

func (n *nizPrava) razmijeni(a, b *cvor) {
	n.pisi("%s → %s", a.ime, b.ime)
	posaljiKanalom(n.t, a, b, "")
	n.zapamtiPopis()
	for pravo, o := range n.oduzeto {
		if _, zna := n.obicni[o.verzija]; !zna && b == n.svi[0] && strings.HasSuffix(pravo, "/ukljucen") &&
			brojRedaka(n.t, b.db, `SELECT COUNT(*) FROM record_versions WHERE version_id = ?`, o.verzija) == 1 {
			n.obicni[o.verzija] = !n.uprava(b, strings.Split(pravo, "/")[1])
		}
	}
}

func (n *nizPrava) razmijeniSve() {
	for range 2 {
		for _, a := range n.svi {
			for _, b := range n.svi {
				if a != b {
					n.razmijeni(a, b)
				}
			}
		}
	}
}

// pokreni je novo pokretanje programa na računalu c
func (n *nizPrava) pokreni(c *cvor) {
	n.pisi("%s pokretanje", c.ime)
	pokreniIznova(n.t, c)
	if c == n.svi[0] {
		_, err := PotpisiStanjePrava(ctxRaz, c.db, c.rec, n.m.potpis)
		nuzno(n.t, err)
	}
	n.zapamtiPopis()
}

// odluci odlučuje o najviše koliko promjena s popisa, redom koji odredi
// sjeme. Zakašnjela se ne može provesti dok o istom računu čeka druga.
func (n *nizPrava) odluci(koliko int) {
	k := n.svi[0]
	popis := cekaju(n.t, k)
	n.r.Shuffle(len(popis), func(i, j int) { popis[i], popis[j] = popis[j], popis[i] })
	for _, p := range popis[:min(koliko, len(popis))] {
		novaMilisekunda()
		potvrdi := n.r.Intn(2) == 0 && p.Potvrdiva
		odluka := OdbijPromjenuPrava
		if potvrdi {
			odluka = PotvrdiPromjenuPrava
		}
		err := odluka(ctxRaz, k.db, k.rec, n.m.potpis, p.VersionID, tkoOdlucuje)
		n.pisi("odluka, potvrda %v, kasna %v, %s/%s [%s]: %v", potvrdi, p.Kasna, p.Entitet, p.Zapis, p.Promjene, err)
		for _, pravo := range []string{"zastavica", "ukljucen", "uprava"} {
			if x := p.Entitet + "/" + p.Zapis + "/" + pravo; err == nil && potvrdi {
				n.izricito[x] = max(n.izricito[x], p.VersionID)
			}
		}
		n.zapamtiPopis()
	}
}

func (n *nizPrava) izmijeniRacun(c *cvor, id uuid.UUID, korak int) {
	racuni := n.m.racuni(c)
	u, err := racuni.GetUserByID(id)
	nuzno(n.t, err)
	opis := "telefon"
	switch n.r.Intn(5) {
	case 0:
		u.Phone = strconv.Itoa(korak)
	case 1:
		u.IsActive = !u.IsActive
		opis = fmt.Sprintf("uključen %v", u.IsActive)
	case 2, 3:
		u.IsGlobalAdmin = !u.IsGlobalAdmin
		opis = fmt.Sprintf("zastavica %v", u.IsGlobalAdmin)
	case 4:
		u.PasswordHash, u.MustChangePassword = fmt.Sprintf("p%d", korak), true
		opis = "nova lozinka"
	}
	n.izmijeni(c, opis+" "+u.Username, func() error { return racuni.UpdateUser(u) })
}

func (n *nizPrava) izmijeniDuznost(c *cvor, id uuid.UUID) {
	racuni := n.m.racuni(c)
	uloga := []models.Role{models.RoleGuest, models.RoleGlobalAdmin, models.RoleSectionLeader, models.RoleNationalDeputy}[n.r.Intn(4)]
	duznosti := n.redci(c, `SELECT id FROM duties WHERE user_id = ? ORDER BY created_at, id`, id.String())
	if len(duznosti) == 0 || n.r.Intn(4) == 0 {
		d := upravaZa(id)
		d.Role = uloga
		n.izmijeni(c, "nova dužnost "+string(uloga), func() error { return racuni.AddDuty(&d) })
		return
	}
	d, err := racuni.GetDuty(uuid.MustParse(duznosti[n.r.Intn(len(duznosti))][0]))
	nuzno(n.t, err)
	if n.r.Intn(2) == 0 {
		n.izmijeni(c, "opoziv dužnosti "+string(d.Role), func() error { return racuni.RevokeDuty(d.ID) })
		return
	}
	d.Role = uloga
	n.izmijeni(c, "uloga dužnosti "+string(uloga), func() error { return racuni.UpdateDuty(d) })
}

// korak je jedna slučajna radnja; dok ne sudjeluju sva, drugo računalo radi
// samo za sebe
func (n *nizPrava) korak(broj int, sva bool) {
	novaMilisekunda()
	c, id := n.svi[n.r.Intn(3)], n.racuni[n.r.Intn(3)]
	racuni := n.m.racuni(c)
	switch q := n.r.Intn(24); {
	case q < 2:
		n.izmijeni(c, "lozinka", func() error { return racuni.ChangePassword(id, fmt.Sprintf("l%d", broj)) })
	case q < 8:
		n.izmijeniRacun(c, id, broj)
	case q < 10:
		n.izmijeni(c, "prijava", func() error { return racuni.MarkLogin(id, time.Now()) })
	case q < 14:
		n.izmijeniDuznost(c, id)
	case q < 20:
		if e := n.svi[n.r.Intn(3)]; e != c && (sva || e != n.svi[1] && c != n.svi[1]) {
			n.razmijeni(c, e)
			n.razmijeni(e, c)
		}
	case q == 20:
		_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
		nuzno(n.t, err)
		n.pisi("%s sažimanje", c.ime)
	case q == 21:
		n.pokreni(c)
	default:
		n.odluci(1)
	}
}

// povrsina su računi, dužnosti i popis promjena koje čekaju. Vrijeme prijave i
// primitka smije se razlikovati, a ime na popisu je ono koje računalo zna.
func (n *nizPrava) povrsina(c *cvor) []string {
	var out []string
	for _, upit := range []string{
		`SELECT 'račun', id, username, is_global_admin, is_active, password_hash, must_change_password, phone FROM users ORDER BY id`,
		`SELECT 'dužnost', id, user_id, role, is_active, title, is_primary, expires_at FROM duties ORDER BY id`,
		`SELECT 'čeka', version_id, promjene, node_id FROM prava_na_potvrdi WHERE stanje = 'ceka' ORDER BY version_id`,
	} {
		for _, x := range n.redci(c, upit) {
			out = append(out, strings.Join(x, " "))
		}
	}
	return out
}

func (n *nizPrava) usporedi(kada string, c *cvor) {
	n.t.Helper()
	a, b := n.povrsina(n.svi[0]), n.povrsina(c)
	if slices.Equal(a, b) {
		return
	}
	samo := func(a, b []string) []string {
		return slices.DeleteFunc(slices.Clone(a), func(x string) bool { return slices.Contains(b, x) })
	}
	n.greska("%s: %s nema isto što i računalo s ključem\nsamo na njemu: %q\nsamo ovdje: %q", kada, c.ime, samo(a, b), samo(b, a))
}

// provjeriOduzeto: oduzimanje s drugog računala koje na računalu s ključem ne
// vrijedi moralo je biti na popisu, ili je pravo ondje poslije njega netko
// izričito dao. Isključenje računa koji za računalo s ključem tada nije bio
// uprava nije promjena prava, pa se ne očekuje na popisu.
func (n *nizPrava) provjeriOduzeto() {
	n.t.Helper()
	k := n.svi[0]
	prava := n.prava(k)
	redom := make([]string, 0, len(n.oduzeto))
	for pravo := range n.oduzeto {
		redom = append(redom, pravo)
	}
	sort.Strings(redom)
	for _, pravo := range redom {
		o := n.oduzeto[pravo]
		if !prava[pravo] || n.vidjeno[o.verzija] || n.izricito[pravo] > o.verzija {
			continue
		}
		if strings.HasSuffix(pravo, "/ukljucen") && (n.obicni[o.verzija] || !n.uprava(k, strings.Split(pravo, "/")[1]) ||
			brojRedaka(n.t, k.db, `SELECT COUNT(*) FROM prava_na_potvrdi WHERE version_id = ? AND promjene LIKE '%' || ? || '%'`, o.verzija, opisIskljucen) == 0) {
			continue
		}
		n.greska("oduzimanje s računala %s nije provedeno, a nije bilo ni na popisu: %s, verzija %s", o.cvor, pravo, o.verzija)
	}
}

func noviNiz(t *testing.T, sjeme int64) *nizPrava {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	n := &nizPrava{t: t, m: m, r: rand.New(rand.NewSource(sjeme)), svi: append([]*cvor{m.kljucem}, m.ostala...),
		oduzeto: map[string]oduzetoDrugdje{}, vidjeno: map[string]bool{}, obicni: map[string]bool{}, izricito: map[string]string{}}
	for _, c := range n.svi {
		uBazi(t, c, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String()) // uprava uvijek ostaje
	}
	for _, u := range []models.User{noviRacun("ana.anic"), noviRacun("mato.matic"), noviAdmin("iva.ivic")} {
		nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
		n.racuni = append(n.racuni, u.ID)
	}
	n.razmijeniSve()
	return n
}

func (n *nizPrava) odigraj() {
	for i := range 35 {
		n.korak(i, false)
	}
	n.pisi("--- %s se javlja", n.svi[1].ime)
	n.razmijeni(n.svi[1], n.svi[n.r.Intn(2)*2])
	for i := range 12 {
		n.korak(100+i, true)
	}
	n.pisi("--- kraj")
	for range 12 {
		n.razmijeniSve()
		if len(cekaju(n.t, n.svi[0])) == 0 {
			break
		}
		n.odluci(100)
	}
}

func TestNizoviPrava(t *testing.T) {
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	for _, sjeme := range []int64{3, 12, 36, 44, 51, 78, 91, 97} {
		t.Run(strconv.FormatInt(sjeme, 10), func(t *testing.T) {
			n := noviNiz(t, sjeme)
			n.odigraj()
			if ceka := cekaju(t, n.svi[0]); len(ceka) != 0 {
				n.greska("na kraju još čeka %+v", ceka)
			}
			for _, kada := range []string{"prije pokretanja", "poslije pokretanja"} {
				for _, c := range n.svi[1:] {
					n.usporedi(kada, c)
				}
				for _, c := range n.svi {
					n.pokreni(c)
				}
				n.razmijeniSve()
			}
			novo := noviCvor(t, "novo-racunalo")
			uMrezu(t, novo, n.m.potpis.kljuc.Public)
			uBazi(t, novo, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
			posaljiKanalom(t, n.svi[0], novo, "")
			n.usporedi("sve odjednom", novo)
			n.provjeriOduzeto()
		})
	}
}
