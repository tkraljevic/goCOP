package repository

// Odbijena promjena prava ne vrijedi ni na računalu koje ju je napravilo, i
// kad je ondje isti zapis spremljen više puta. Imena su izmišljena.

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// zapisPrava je račun ili dužnost u testu: promijeni na računalu c mijenja
// prava, vrati ih vraća, spremi sprema zapis kakav jest, a vrijedi javlja
// vrijede li na računalu c promijenjena prava
type zapisPrava struct {
	promijeni, vrati, spremi func(c *cvor)
	vrijedi                  func(c *cvor) bool
}

func zapisiPravaZaTest(t *testing.T, m mrezaRacunala) map[string]zapisPrava {
	t.Helper()
	for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
		uzDrugogAdministratora(t, c)
	}
	u := noviRacun("aanic")
	nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	d.Role, d.ScopeType, d.Title = models.RoleGuest, models.ScopeAll, "Gost"
	nuzno(t, m.racuni(m.kljucem).AddDuty(&d))
	racun := func(c *cvor, izmjena func(*models.User)) {
		t.Helper()
		x, err := m.racuni(c).GetUserByID(u.ID)
		nuzno(t, err)
		izmjena(x)
		nuzno(t, m.racuni(c).UpdateUser(x))
	}
	duznost := func(c *cvor, izmjena func(*models.Duty)) {
		t.Helper()
		x, err := m.racuni(c).GetDuty(d.ID)
		nuzno(t, err)
		izmjena(x)
		nuzno(t, m.racuni(c).UpdateDuty(x))
	}
	prijava := time.Now()
	return map[string]zapisPrava{
		"račun": {
			promijeni: func(c *cvor) { racun(c, func(x *models.User) { x.IsGlobalAdmin = true }) },
			vrati:     func(c *cvor) { racun(c, func(x *models.User) { x.IsGlobalAdmin = false }) },
			spremi: func(c *cvor) {
				prijava = prijava.Add(48 * time.Hour)
				nuzno(t, m.racuni(c).MarkLogin(u.ID, prijava))
			},
			vrijedi: func(c *cvor) bool { return stupacRacuna(t, c, u.ID, "is_global_admin") == "1" },
		},
		"dužnost": {
			promijeni: func(c *cvor) { duznost(c, func(x *models.Duty) { x.Role = models.RoleGlobalAdmin }) },
			vrati:     func(c *cvor) { duznost(c, func(x *models.Duty) { x.Role = models.RoleGuest }) },
			spremi:    func(c *cvor) { duznost(c, func(x *models.Duty) { x.Title += "." }) },
			vrijedi:   func(c *cvor) bool { return ulogaDuznosti(t, c, d.ID) == string(models.RoleGlobalAdmin) },
		},
	}
}

func ulogaDuznosti(t *testing.T, c *cvor, id uuid.UUID) string {
	t.Helper()
	var uloga string
	nuzno(t, c.db.QueryRow(`SELECT role FROM duties WHERE id = ?`, id.String()).Scan(&uloga))
	return uloga
}

// razmijeniSve: svako računalo dobije sve što ostala imaju
func (m mrezaRacunala) razmijeniSve(t *testing.T) {
	t.Helper()
	for range 2 {
		for _, c := range m.ostala {
			posalji(t, c, m.kljucem)
			posalji(t, m.kljucem, c)
		}
	}
}

// uzOdbijanje prođe račun i dužnost, svaki u svojoj mreži od tri računala
func uzOdbijanje(t *testing.T, f func(t *testing.T, m mrezaRacunala, z zapisPrava)) {
	t.Helper()
	for _, ime := range []string{"račun", "dužnost"} {
		t.Run(ime, func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			z := zapisiPravaZaTest(t, m)[ime]
			m.razmijeniSve(t)
			f(t, m, z)
		})
	}
}

// nigdje provjerava da promijenjena prava ne vrijede ni na jednom računalu i
// da nijedno ne čeka odluku; svugdje da vrijede na svima
func (m mrezaRacunala) nigdje(t *testing.T, z zapisPrava, kada string) {
	t.Helper()
	for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
		if z.vrijedi(c) || len(cekaju(t, c)) != 0 {
			t.Errorf("%s, %s: vrijedi %v, čeka %+v", kada, c.ime, z.vrijedi(c), cekaju(t, c))
		}
	}
}

func (m mrezaRacunala) svugdje(t *testing.T, z zapisPrava, kada string) {
	t.Helper()
	for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
		if !z.vrijedi(c) {
			t.Errorf("%s, %s: ne vrijedi", kada, c.ime)
		}
	}
}

// Promjena spremljena dvaput: odbijanje prve ili druge verzije ukine je i na
// računalu koje ju je napravilo
func TestOdbijanjeUkidaSveVlastiteVerzije(t *testing.T) {
	for i, koja := range []string{"prva", "druga"} {
		t.Run(koja, func(t *testing.T) {
			uzOdbijanje(t, func(t *testing.T, m mrezaRacunala, z zapisPrava) {
				b := m.ostala[0]
				z.promijeni(b)
				z.spremi(b)
				m.razmijeniSve(t)
				if !z.vrijedi(b) || z.vrijedi(m.kljucem) || z.vrijedi(m.ostala[1]) {
					t.Fatal("polazno: promjena treba vrijediti samo na računalu koje ju je napravilo")
				}
				ceka := cekajuVerzije(t, m.kljucem)
				if len(ceka) != 2 {
					t.Fatalf("polazno: čeka %v", ceka)
				}
				nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, ceka[i], tkoOdlucuje))
				m.razmijeniSve(t)
				m.nigdje(t, z, "nakon odbijanja")
			})
		})
	}
}

// Verzija nastala nakon potpisa odbijanja, a prije nego što je odbijanje
// stiglo, ne vraća odbijena prava
func TestOdbijanjeUkidaVlastituVerzijuNakonPotpisa(t *testing.T) {
	uzOdbijanje(t, func(t *testing.T, m mrezaRacunala, z zapisPrava) {
		b := m.ostala[0]
		z.promijeni(b)
		m.razmijeniSve(t)
		nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, cekajuVerzije(t, m.kljucem)[0], tkoOdlucuje))
		z.spremi(b)
		m.razmijeniSve(t)
		m.nigdje(t, z, "nakon odbijanja")
	})
}

// Ista prava vraćena pa opet dana na istom računalu, bez potvrde između,
// ostaju odbijena, kao i na ostalim računalima. Nakon kasnije potvrde ista
// promjena opet vrijedi ondje gdje je napravljena, a drugdje čeka.
func TestPonovnaPromjenaNakonOdbijanja(t *testing.T) {
	uzOdbijanje(t, func(t *testing.T, m mrezaRacunala, z zapisPrava) {
		b, c := m.ostala[0], m.ostala[1]
		z.promijeni(b)
		m.razmijeniSve(t)
		nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, cekajuVerzije(t, m.kljucem)[0], tkoOdlucuje))
		z.vrati(b)
		z.promijeni(b)
		m.razmijeniSve(t)
		m.nigdje(t, z, "ista promjena bez potvrde")

		z.promijeni(m.kljucem)
		m.razmijeniSve(t)
		m.svugdje(t, z, "potvrda")
		z.vrati(m.kljucem)
		m.razmijeniSve(t)
		m.nigdje(t, z, "oduzeto")

		z.promijeni(b)
		m.razmijeniSve(t)
		if !z.vrijedi(b) || z.vrijedi(c) || len(cekaju(t, c)) != 1 || len(cekaju(t, m.kljucem)) != 1 {
			t.Fatalf("nakon kasnije potvrde: ovdje %v, drugdje %v, čeka %+v", z.vrijedi(b), z.vrijedi(c), cekaju(t, c))
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, cekajuVerzije(t, m.kljucem)[0], tkoOdlucuje))
		m.razmijeniSve(t)
		m.svugdje(t, z, "potvrđena nova promjena")
	})
}

// Vlastita promjena koju još nitko nije odlučio ne dijeli razdoblje
// odbijanja: popis promjena isti je kao na ostalim računalima
func TestOdbijanjeUzDruguVlastituPromjenu(t *testing.T) {
	uzOdbijanje(t, func(t *testing.T, m mrezaRacunala, z zapisPrava) {
		b, c := m.ostala[0], m.ostala[1]
		z.promijeni(c)
		m.razmijeniSve(t)
		nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, cekajuVerzije(t, m.kljucem)[0], tkoOdlucuje))
		m.razmijeniSve(t)
		z.spremi(b) // vlastita verzija bez promjene prava
		z.promijeni(c)
		m.razmijeniSve(t)
		m.nigdje(t, z, "ponovljena tuđa promjena")
	})
}

// Potvrda dijeli razdoblja i kad njezine verzije više nema u knjizi (npr.
// nakon sažimanja): ista promjena poslije nje čeka, a nije odbijena
func TestOdbijanjeStajeNaPotvrdiBezVerzije(t *testing.T) {
	uzOdbijanje(t, func(t *testing.T, m mrezaRacunala, z zapisPrava) {
		b, c := m.ostala[0], m.ostala[1]
		z.promijeni(b)
		m.razmijeniSve(t)
		odbijena := cekajuVerzije(t, m.kljucem)[0]
		nuzno(t, OdbijPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, odbijena, tkoOdlucuje))
		z.promijeni(m.kljucem)
		z.vrati(m.kljucem)
		m.razmijeniSve(t)
		_, err := c.db.Exec(`DELETE FROM record_versions WHERE entity IN (?, ?) AND node_id = ? AND version_id > ?`,
			EntityUsers, EntityDuties, racunaloSKljucem, odbijena)
		nuzno(t, err)
		z.promijeni(b)
		nove := verzijeZapisa(t, b, func(v ledger.Version) bool { return v.NodeID == laptopMreze && v.VersionID > odbijena })
		if len(nove) != 1 {
			t.Fatalf("nove promjene: %d", len(nove))
		}
		primi(t, c, nove)
		if ceka := cekajuVerzije(t, c); z.vrijedi(c) || len(ceka) != 1 || ceka[0] != nove[0].VersionID {
			t.Errorf("nakon potvrde bez verzije: vrijedi %v, čeka %v", z.vrijedi(c), ceka)
		}
	})
}
