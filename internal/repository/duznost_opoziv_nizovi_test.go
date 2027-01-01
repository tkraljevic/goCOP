package repository

// Slučajni nizovi izmjena i opoziva dužnosti, odluka, razmjena i sažimanja na četiri
// računala; prvo drži ključ mreže. Svaki niz ima stalno sjeme. Na kraju svi imaju
// isto, i novo računalo koje sve dobije odjednom, a opozvana dužnost nigdje ne
// vrijedi. Nizovi su nizPrava (prava_nizovi_test.go). Imena su izmišljena.

import (
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// nizDuznosti je nizPrava u kojem se većinom mijenjaju dužnosti
type nizDuznosti struct {
	nizPrava
	uprava    map[string]bool // dužnosti kojima je igdje dana uprava
	potpisano map[string]bool // dužnosti kojima je opoziv potpisan ključem mreže
}

// slucajnaDuznost je nova dužnost: obična, uprava, ili privremena do zadanog dana i
// dok traje obrana
func (n *nizDuznosti) slucajnaDuznost(korisnik uuid.UUID) models.Duty {
	d := obicnaZa(korisnik)
	d.Title, d.IsPrimary = fmt.Sprintf("Dužnost %d", n.r.Intn(1000)), n.r.Intn(2) == 0
	if n.r.Intn(3) == 0 {
		d.Role, d.ScopeType, d.SectorID = models.RoleNationalDeputy, models.ScopeAll, nil
	}
	if n.r.Intn(2) == 0 {
		rok := n.dan()
		d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt, d.IsticeSObranom = true, "ispomoć", &rok, &rok, n.r.Intn(3) > 0
	}
	return d
}

// dan je zadani rok, koji je nekad već prošao
func (n *nizDuznosti) dan() time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, n.r.Intn(12)-2)
}

// promijeni mijenja dužnost koja na računalu c vrijedi, kao obrazac
func (n *nizDuznosti) promijeni(c *cvor, d *models.Duty) {
	opis := "naziv"
	switch n.r.Intn(4) {
	case 0:
		d.Title = fmt.Sprintf("Dužnost %d", n.r.Intn(1000))
	case 1:
		d.IsPrimary, opis = true, "glavna"
	case 2:
		d.Role, opis = []models.Role{models.RoleNationalDeputy, models.RoleSectorLeader}[n.r.Intn(2)], "uloga"
	case 3:
		rok := n.dan()
		d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt, opis = true, "ispomoć", &rok, &rok, "rok"
	}
	n.zabiljezi(d)
	n.izmijeni(c, fmt.Sprintf("%s dužnosti %s: %s", opis, d.ID, d.Role), func() error { return n.m.racuni(c).UpdateDuty(d) })
}

func (n *nizDuznosti) zabiljezi(d *models.Duty) {
	if d.Role.RazinaUprave() == 1 {
		n.uprava[d.ID.String()] = true
	}
}

// duznost je slučajna dužnost koja na računalu c nije opozvana; nil kad takve nema
func (n *nizDuznosti) duznost(c *cvor) *models.Duty {
	ids := n.redci(c, `SELECT id FROM duties WHERE is_active = 1 AND user_id <> ? ORDER BY created_at, id`, osnovaKorisnik.String())
	if len(ids) == 0 {
		return nil
	}
	d, err := n.m.racuni(c).GetDuty(uuid.MustParse(ids[n.r.Intn(len(ids))][0]))
	nuzno(n.t, err)
	return d
}

func (n *nizDuznosti) opozovi(c *cvor, d *models.Duty) {
	var err error
	n.izmijeni(c, "opoziv "+d.ID.String(), func() error {
		err = n.m.racuni(c).RevokeDuty(d.ID)
		return err
	})
	n.potpisano[d.ID.String()] = n.potpisano[d.ID.String()] || err == nil && c == n.svi[0]
}

// preracunaj upisuje istek privremenih dužnosti na računalu c, kao redovni krug
func (n *nizDuznosti) preracunaj(c *cvor, kraj time.Time) {
	prije := brojVerzijaUKnjizi(n.t, c)
	duznosti, err := n.m.racuni(c).PrivremeneSIstekom()
	nuzno(n.t, err)
	for _, d := range duznosti {
		nuzno(n.t, n.m.racuni(c).PostaviIstek(d.ID, ranijiKraj(&kraj, d.Rok)))
	}
	if ima := brojVerzijaUKnjizi(n.t, c); ima != prije {
		n.greska("%s: preračun je u knjigu upisao %d verzija", c.ime, ima-prije)
	}
}

// korak je jedna slučajna radnja; dok ne sudjeluju sva, zadnje računalo radi samo za
// sebe
func (n *nizDuznosti) korak(sva bool) {
	novaMilisekunda()
	c, racun := n.svi[n.r.Intn(4)], n.racuni[n.r.Intn(len(n.racuni))]
	d := n.duznost(c)
	switch q := n.r.Intn(20); {
	case q < 3 || d == nil:
		nova := n.slucajnaDuznost(racun)
		n.zabiljezi(&nova)
		n.izmijeni(c, fmt.Sprintf("nova dužnost %s: %s", nova.ID, nova.Role), func() error { return n.m.racuni(c).AddDuty(&nova) })
	case q < 7:
		n.promijeni(c, d)
	case q < 10:
		n.opozovi(c, d)
	case q < 12:
		n.pisi("%s preračun", c.ime)
		n.preracunaj(c, n.dan())
	case q < 17:
		if e := n.svi[n.r.Intn(4)]; e != c && (sva || e != n.svi[3] && c != n.svi[3]) {
			n.razmijeni(c, e)
			n.razmijeni(e, c)
		}
	case q == 17:
		_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
		nuzno(n.t, err)
		n.pisi("%s sažimanje", c.ime)
	case q == 18:
		n.pokreni(c)
	default:
		n.odluci(1)
	}
}

// dvaOpoziva: uz ključ mreže promijeni se trajanje uprave, dva je računala opozovu, a
// prvo od njih za promjenu ne zna. Uz ključ se odbije samo opoziv s drugog, pa onaj s
// prvog, koji stigne poslije, ne smije nigdje vratiti staro trajanje.
func (n *nizDuznosti) dvaOpoziva(racun uuid.UUID) {
	k, prvo, drugo := n.svi[0], n.svi[1], n.svi[2]
	d := upravaZa(racun)
	if n.r.Intn(2) == 0 {
		d = upravaSRokom(racun, n.dan())
	}
	n.zabiljezi(&d)
	n.izmijeni(k, "uprava "+d.ID.String(), func() error { return n.m.racuni(k).AddDuty(&d) })
	n.razmijeni(k, prvo)
	n.razmijeni(k, drugo)
	rok := n.dan().AddDate(0, 0, 20)
	d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt, d.IsticeSObranom = true, "ispomoć", &rok, &rok, n.r.Intn(2) == 0
	novaMilisekunda()
	n.izmijeni(k, "trajanje uprave "+d.ID.String(), func() error { return n.m.racuni(k).UpdateDuty(&d) })
	if n.r.Intn(2) == 0 {
		n.razmijeni(k, drugo)
	}
	novaMilisekunda()
	n.opozovi(prvo, &d)
	n.opozovi(drugo, &d)
	n.razmijeni(drugo, k)
	novaSekunda() // vrijeme odluke u potpisu je na sekundu
	opoziv := jedinaDuznostCeka(n.t, k, d)
	n.pisi("odbijen opoziv s drugog računala: %v", OdbijPromjenuPrava(ctxRaz, k.db, k.rec, n.m.potpis, opoziv, tkoOdlucuje))
	n.zapamtiPopis()
}

// zapamtiPotpisane pamti opozive koje je računalo s ključem mreže dosad potpisalo
func (n *nizDuznosti) zapamtiPotpisane() {
	for _, x := range n.redci(n.svi[0], `SELECT json_extract(payload, '$.zapis') FROM record_versions WHERE entity = ? AND json_extract(payload, '$.odluka') = 'potvrdeno'
		AND json_extract(payload, '$.entitet') = ? AND json_extract(payload, '$.prava') LIKE '%"aktivna":false%'`, EntityPotvrdePrava, EntityDuties) {
		n.potpisano[x[0]] = true
	}
}

// provjeriOpozvane: obična dužnost s ijednim opozivom i svaka s potpisanim opozivom
// opozvana je na računalu c
func (n *nizDuznosti) provjeriOpozvane(kada string, c *cvor) {
	n.t.Helper()
	for _, x := range n.redci(c, `SELECT id FROM duties WHERE is_active = 1 AND id IN
		(SELECT entity_id FROM record_versions WHERE version_id IN (`+verzijeOpoziva+`))`) {
		if !n.uprava[x[0]] || n.potpisano[x[0]] {
			n.greska("%s, %s: opozvana dužnost %s vrijedi", kada, c.ime, x[0])
		}
	}
}

func TestNizoviOpozivaDuznosti(t *testing.T) {
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	kraj := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 3)
	opozvano := 0
	for sjeme := range int64(brojNizovaOpoziva) {
		t.Run(strconv.FormatInt(sjeme, 10), func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo, "laptop-sljuka")
			n := &nizDuznosti{nizPrava: nizPrava{t: t, m: m, r: rand.New(rand.NewSource(sjeme)), svi: m.sva(),
				oduzeto: map[string]oduzetoDrugdje{}, vidjeno: map[string]bool{}, obicni: map[string]bool{}, izricito: map[string]string{}},
				uprava: map[string]bool{}, potpisano: map[string]bool{}}
			for _, c := range n.svi {
				uBazi(t, c, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
			}
			for _, u := range []models.User{noviRacun("ana.anic"), noviRacun("mato.matic")} {
				nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
				n.racuni = append(n.racuni, u.ID)
			}
			n.razmijeniSve()
			for range 30 {
				n.korak(false)
			}
			for range 15 {
				n.korak(true)
			}
			if sjeme%4 == 0 {
				n.dvaOpoziva(n.racuni[0])
			}
			n.pisi("--- kraj")
			for range 8 {
				n.razmijeniSve()
				if len(cekaju(t, n.svi[0])) == 0 {
					break
				}
				n.odluci(100)
			}
			n.zapamtiPotpisane()
			novo := noviCvor(t, "novo-racunalo")
			uMrezu(t, novo, m.potpis.kljuc.Public)
			uBazi(t, novo, `UPDATE users SET is_global_admin = 1, is_active = 1 WHERE id = ?`, osnovaKorisnik.String())
			posaljiKanalom(t, n.svi[0], novo, "")
			for _, kada := range []string{"prije pokretanja", "poslije pokretanja"} {
				sva := append(m.sva(), novo)
				for _, c := range sva {
					n.preracunaj(c, kraj)
				}
				for _, c := range sva {
					n.usporedi(kada, c)
					n.provjeriOpozvane(kada, c)
				}
				for _, c := range sva {
					n.pokreni(c)
				}
				n.razmijeniSve()
			}
			opozvano += brojRedaka(t, m.kljucem.db, `SELECT COUNT(*) FROM duties WHERE is_active = 0`)
			if t.Failed() && testing.Verbose() {
				t.Log(strings.Join(n.trag, "\n"))
			}
		})
	}
	if opozvano < brojNizovaOpoziva {
		t.Errorf("u %d nizova opozvano je samo %d dužnosti, pa test malo provjerava", brojNizovaOpoziva, opozvano)
	}
}

// brojNizovaOpoziva je koliko nizova test odigra
const brojNizovaOpoziva = 12
