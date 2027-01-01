package repository

// Promjena prava s drugog računala ostaje na popisu i kad je isti račun
// poslije nje spremljen na računalu s ključem mreže. Imena su izmišljena.

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// izmijeniRacun mijenja račun id na računalu c
func (m mrezaRacunala) izmijeniRacun(t *testing.T, c *cvor, id uuid.UUID, izmjena func(*models.User)) {
	t.Helper()
	x, err := m.racuni(c).GetUserByID(id)
	nuzno(t, err)
	izmjena(x)
	nuzno(t, m.racuni(c).UpdateUser(x))
}

// pokreni je ponovno pokretanje: površina iz knjige, pa potpis na računalu s
// ključem
func (m mrezaRacunala) pokreni(t *testing.T) {
	t.Helper()
	for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
		c.istekle(t)
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
	}
	_, err := PotpisiStanjePrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis)
	nuzno(t, err)
}

func TestPromjenaPravaCekaUzVerzijuSKljucem(t *testing.T) {
	naKljucu := map[string]func(t *testing.T, m mrezaRacunala, id uuid.UUID){
		"prijava": func(t *testing.T, m mrezaRacunala, id uuid.UUID) {
			nuzno(t, m.racuni(m.kljucem).MarkLogin(id, time.Now()))
		},
		"telefon": func(t *testing.T, m mrezaRacunala, id uuid.UUID) {
			m.izmijeniRacun(t, m.kljucem, id, func(x *models.User) { x.Phone = "031 2" })
		},
		"lozinka": func(t *testing.T, m mrezaRacunala, id uuid.UUID) {
			nuzno(t, m.racuni(m.kljucem).ChangePassword(id, "nova"))
		},
	}
	for ime, spremi := range naKljucu {
		for _, prijePotpisa := range []bool{false, true} {
			t.Run(ime, func(t *testing.T) {
				m := novaMreza(t, laptopMreze, treceRacunalo)
				k, b := m.kljucem, m.ostala[0]
				u := noviRacun("aanic")
				nuzno(t, m.racuni(k).CreateUser(&u, nil))
				m.razmijeniSve(t)
				m.izmijeniRacun(t, b, u.ID, func(x *models.User) { x.IsGlobalAdmin = true })
				spremi(t, m, u.ID)
				if prijePotpisa { // verzija zapisana prije nego što se pamtilo da je napisana uz ključ
					_, err := k.db.Exec(`UPDATE prava_vlastite SET kljucem = 0`)
					nuzno(t, err)
				}
				m.razmijeniSve(t)
				if prijePotpisa {
					m.pokreni(t)
				}
				ceka := cekajuVerzije(t, k)
				if len(ceka) != 1 || len(cekaju(t, m.ostala[1])) != 1 || stupacRacuna(t, k, u.ID, "is_global_admin") != "0" {
					t.Fatalf("na računalu s ključem čeka %v, zastavica %q", ceka, stupacRacuna(t, k, u.ID, "is_global_admin"))
				}
				nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], tkoOdlucuje))
				m.razmijeniSve(t)
				m.pokreni(t)
				for _, c := range append([]*cvor{k}, m.ostala...) {
					if z := stupacRacuna(t, c, u.ID, "is_global_admin"); z != "0" || len(cekaju(t, c)) != 0 {
						t.Errorf("%s nakon odbijanja: zastavica %q, čeka %+v", c.ime, z, cekaju(t, c))
					}
				}
			})
		}
	}
}

// Lozinka promijenjena na računalu s ključem prije nego što je račun dobio
// upravu dobiva potpis pri pokretanju i vrijedi svugdje
func TestLozinkaSKljucemPrijeUprave(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k := m.kljucem
	u := noviRacun("aanic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
	m.razmijeniSve(t)
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).AddDuty(&d))
	m.pokreni(t)
	m.razmijeniSve(t)
	for _, c := range append([]*cvor{k}, m.ostala...) {
		if l := stupacRacuna(t, c, u.ID, "password_hash"); l != "nova" || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: lozinka %q, čeka %+v", c.ime, l, cekaju(t, c))
		}
	}
}

// Kad se vlastite verzije ne daju označiti, potpis stanja javlja grešku i
// ništa se ne mijenja
func TestPotpisStanjaBezOznakeVlastitih(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k := m.kljucem
	x := noviAdmin("xxanic")
	nuzno(t, NewUserRepository(k.db, k.rec).CreateUser(&x, nil))
	prije := brojVerzijaUKnjizi(t, k)
	_, err := k.db.Exec(`CREATE TRIGGER kvar BEFORE UPDATE ON prava_vlastite BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	nuzno(t, err)
	if n, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis); err == nil || n != 0 || brojVerzijaUKnjizi(t, k) != prije {
		t.Errorf("potpisano %d, greška %v, verzija %d od %d", n, err, brojVerzijaUKnjizi(t, k), prije)
	}
}
