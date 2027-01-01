package repository

// Potvrđena verzija s oznakom iz budućnosti koju je jedno računalo obrisalo
// kao neispravnu, a drugo je zadržalo i poslije vrati. Imena su izmišljena.

import (
	"database/sql"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Kad vrijeme iz oznake dođe, verzija više nije neispravna i razmjena je vrati
// na računalo koje je očistilo knjigu. Prava oduzeta u međuvremenu ne smiju
// oživjeti ni na jednom računalu.
func TestVracenaVerzijaIzBuducnostiNeVracaPrava(t *testing.T) {
	oduzmi := map[string]func(m mrezaRacunala, u *models.User) error{
		"oduzeta zastavica": func(m mrezaRacunala, u *models.User) error {
			u.IsGlobalAdmin = false
			return m.racuni(m.kljucem).UpdateUser(u)
		},
		"isključen račun": func(m mrezaRacunala, u *models.User) error {
			u.IsActive = false
			return m.racuni(m.kljucem).UpdateUser(u)
		},
		"obrisan račun": func(m mrezaRacunala, u *models.User) error {
			return m.racuni(m.kljucem).DeleteUser(u.ID)
		},
	}
	stupci := map[string][2]string{"oduzeta zastavica": {"is_global_admin", "0"}, "isključen račun": {"is_active", "0"}, "obrisan račun": {"is_active", ""}}
	for ime, promijeni := range oduzmi {
		t.Run(ime, func(t *testing.T) {
			m := novaMreza(t, laptopMreze)
			k, b := m.kljucem, m.ostala[0]
			uzDrugogAdministratora(t, k)
			u := noviRacun("ppetric")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			posalji(t, k, b)

			u.IsGlobalAdmin = true
			dolazi := time.Now().Add(ledger.NajviseIzaPrethodne + 10*time.Second)
			v := verzijaZa(t, EntityUsers, u.ID.String(), oznakaU(dolazi, 1), versionOfUser(u))
			primi(t, k, []ledger.Version{v})
			primi(t, b, []ledger.Version{v})
			novaSekunda()
			odlukaRanijegPrograma(t, m, v)
			posalji(t, k, b)

			uBazi(t, k, `DELETE FROM record_versions WHERE version_id = ?`, v.VersionID) // samo k čisti knjigu
			pokreniIznova(t, k)
			novaSekunda()
			zapis, err := m.racuni(k).GetUserByID(u.ID)
			nuzno(t, err)
			nuzno(t, promijeni(m, zapis))
			var zadnja string
			nuzno(t, k.db.QueryRow(`SELECT MAX(version_id) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityUsers, u.ID.String()).Scan(&zadnja))
			if zadnja >= v.VersionID {
				t.Fatal("oduzimanje mora imati raniju oznaku od vraćene verzije")
			}
			posalji(t, k, b)
			provjeri := func(kada string) {
				t.Helper()
				for _, c := range []*cvor{k, b} {
					if s := stupacRacuna(t, c, u.ID, stupci[ime][0]); s != stupci[ime][1] {
						t.Errorf("%s, %s: %s = %q", kada, c.ime, stupci[ime][0], s)
					}
				}
			}
			provjeri("prije nego što joj dođe vrijeme")

			zadnjaKnjige.Store(dolazi.UnixMilli()) // vrijeme iz oznake je došlo (ledger.Sada)
			defer noviProces()
			pokreniIznova(t, b)
			posalji(t, b, k)
			provjeri("vraćena verzija")
			pokreniIznova(t, k, b)
			provjeri("vraćena verzija i pokretanje")
		})
	}
}

// Računala se razlikuju samo po tome koje su odlučene verzije iz budućnosti
// zadržala: prava, mjesto zadnje potvrde i ishod ostalih verzija moraju biti
// isti, a ostali podaci uzimaju se iz verzije s najvećom oznakom.
func TestStanjePravaNeOvisiOZadrzanojVerziji(t *testing.T) {
	c := novaMreza(t, laptopMreze).ostala[0]
	pocetak := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	uklonjenih := 0
	for sjeme := range uint64(400) {
		r := rand.New(rand.NewPCG(sjeme, 303))
		u := noviRacun("ppetric")
		odluke := odlukeZapisa{potvrde: map[string]razmjena.PotvrdaPrava{}, odbijanja: map[string]razmjena.PotvrdaPrava{}}
		var sve, zadrzane []ledger.Version
		for i := range 8 {
			kad := pocetak.Add(time.Duration(i) * time.Minute)
			izBuducnosti := i > 0 && r.IntN(3) == 0
			oznaka := oznakaU(kad, i)
			if izBuducnosti {
				oznaka = oznakaU(kad.Add(time.Duration(6+r.IntN(20))*time.Minute), i)
			}
			u.IsGlobalAdmin, u.IsActive, u.Phone = r.IntN(2) == 0, r.IntN(3) > 0, "099 "+strconv.Itoa(i)
			v := verzijaZa(t, EntityUsers, u.ID.String(), oznaka, versionOfUser(u))
			v.Archived = i > 0 && r.IntN(8) == 0
			prava, _ := ogradePrava[EntityUsers].prava(v)
			odlucena := i == 0 || r.IntN(2) == 0
			if odlucena {
				p := razmjena.PotvrdaPrava{VersionID: oznaka, Odluka: razmjena.OdlukaPotvrdeno, Prava: prava, Kad: kad.Add(time.Second),
					Otisak: razmjena.OtisakVerzije(v.Archived, v.Payload)}
				if i > 0 && r.IntN(3) == 0 {
					p.Odluka = razmjena.OdlukaOdbijeno
				}
				odluke.dodaj(p)
			}
			sve = append(sve, v)
			if odlucena && izBuducnosti && r.IntN(3) > 0 {
				uklonjenih++
			} else {
				zadrzane = append(zadrzane, v)
			}
		}
		stanje := func(verzije []ledger.Version) (s stanjePrava) {
			uBazi(t, c, `DELETE FROM record_versions WHERE entity = ?`, EntityUsers)
			n, err := c.rec.Apply(ctxRaz, verzije)
			nuzno(t, err)
			if n != len(verzije) {
				t.Fatalf("u knjizi je %d od %d verzija", n, len(verzije))
			}
			nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) (err error) {
				s, err = izracunajStanje(ctxRaz, tx, ogradePrava[EntityUsers], EntityUsers, u.ID.String(), odluke, nil, nil)
				return err
			}))
			return s
		}
		a, b := stanje(sve), stanje(zadrzane)
		if a.prava != b.prava || a.tocka != b.tocka {
			t.Fatalf("sjeme %d: prava\n%s (%s)\n%s (%s)", sjeme, a.prava, a.tocka, b.prava, b.tocka)
		}
		for _, i := range b.verzije {
			if j, ima := a.ishod(i.v.VersionID); !ima || i.stanje != j.stanje {
				t.Fatalf("sjeme %d: verzija %s je %q i %q", sjeme, i.v.VersionID, j.stanje, i.stanje)
			}
		}
		zadnja := ""
		for _, v := range sve {
			if !v.Archived {
				zadnja = max(zadnja, v.VersionID)
			}
		}
		if a.zadnja == nil || a.zadnja.VersionID != zadnja {
			t.Fatalf("sjeme %d: ostali podaci nisu iz zadnje verzije", sjeme)
		}
	}
	if uklonjenih < 100 {
		t.Fatalf("uklonjeno je samo %d verzija", uklonjenih)
	}
}

// Odbijanje o drugom sadržaju iste oznake ne odbija ni verziju iz knjige ni
// druge s istim pravima.
func TestOdbijanjeDrugogSadrzajaNeVrijedi(t *testing.T) {
	v := ledger.Version{VersionID: oznakaU(time.Now(), 1), Payload: []byte(`{}`)}
	for otisak, ima := range map[string]bool{razmjena.OtisakVerzije(false, v.Payload): true, "drugi": false} {
		p := razmjena.PotvrdaPrava{VersionID: v.VersionID, Otisak: otisak, Prava: "a", Kad: time.Now()}
		z := izracun{odluke: odlukeZapisa{odbijanja: map[string]razmjena.PotvrdaPrava{v.VersionID: p}}}
		z.pripremi([]ledger.Version{v})
		if _, u := z.odbijenja[0]["a"]; u != ima {
			t.Errorf("otisak %.8s: odbijanje se prenosi %v", otisak, u)
		}
	}
}

// Izvor prava je uvijek oznaka verzije, i kad potvrda o njoj zbog krivog sata
// stoji na drugom mjestu u redoslijedu, i kad vlastita verzija računala s
// ključem još čeka potpis: po njemu se zna je li dužnost s nečitljivim
// istekom u međuvremenu ponovno odlučena (uzIstekPopravkom).
func TestIzvorPravaJeOznakaVerzije(t *testing.T) {
	c := novaMreza(t, laptopMreze).ostala[0]
	sad := time.Now().UTC().Truncate(time.Second)
	d := models.Duty{ID: uuid.New(), Role: models.RoleNationalDeputy, IsActive: true}
	v := verzijaZa(t, EntityDuties, d.ID.String(), oznakaU(sad.Add(3*ledger.NajviseIzaPrethodne), 1), d)
	potvrda := razmjena.PotvrdaPrava{VersionID: v.VersionID, Odluka: razmjena.OdlukaPotvrdeno, Prava: pravaDuznosti(d), Kad: sad,
		Otisak: razmjena.OtisakVerzije(false, v.Payload)}
	odluke := odlukeZapisa{potvrde: map[string]razmjena.PotvrdaPrava{v.VersionID: potvrda}}
	provjeri := func(opis string, odluke odlukeZapisa, kljucem *vlastitaPrava, mjesto string) {
		t.Helper()
		nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
			s, err := izracunajStanje(ctxRaz, tx, ogradePrava[EntityDuties], EntityDuties, d.ID.String(), odluke, nil, kljucem)
			if s.prava != potvrda.Prava || s.izvor != v.VersionID || s.tocka != mjesto {
				t.Errorf("%s: prava %q, izvor %s, mjesto %s", opis, s.prava, s.izvor, s.tocka)
			}
			return err
		}))
	}
	provjeri("potvrda bez verzije u knjizi", odluke, nil, mjestoOdluke(potvrda))
	izravnoUKnjigu(t, c.db, v)
	provjeri("potvrda verzije iz knjige", odluke, nil, mjestoOdluke(potvrda))
	provjeri("vlastita verzija koja čeka potpis", odlukeZapisa{}, &vlastitaPrava{v: &v, prava: potvrda.Prava}, "")
	if mjestoOdluke(potvrda) == v.VersionID {
		t.Error("mjesto odluke jednako je oznaci, pa test ništa ne provjerava")
	}
}
