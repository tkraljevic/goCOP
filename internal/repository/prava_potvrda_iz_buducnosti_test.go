package repository

// Potvrda prava za verziju s oznakom iz budućnosti koja je poslije obrisana
// kao neispravna. Imena su izmišljena.

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// uBuducnost pomakne zadnju verziju računa tri dana ispred sata, kao da ju je
// napisalo računalo s krivim satom; vraća njezinu novu oznaku
func uBuducnost(t *testing.T, c *cvor, id uuid.UUID) string {
	t.Helper()
	oznaka := oznakaU(time.Now().Add(72*time.Hour), 1)
	uBazi(t, c, `UPDATE record_versions SET version_id = ? WHERE version_id =
		(SELECT MAX(version_id) FROM record_versions WHERE entity = 'users' AND entity_id = ?)`, oznaka, id.String())
	return oznaka
}

func uBazi(t *testing.T, c *cvor, upit string, args ...any) {
	t.Helper()
	_, err := c.db.Exec(upit, args...)
	nuzno(t, err)
}

// pokreniIznova obnovi površinu iz knjige, kao pokretanje programa
func pokreniIznova(t *testing.T, racunala ...*cvor) {
	t.Helper()
	for _, c := range racunala {
		c.istekle(t)
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
	}
}

// novaSekunda čeka početak sljedeće sekunde: vrijeme odluke je u potpisu na
// sekundu, pa ono što je napisano u istoj sekundi stoji iza nje
func novaSekunda() { time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second))) }

// uTransakciji2 upisuje ono što f napravi (uTransakciji sve vrati)
func uTransakciji2(c *cvor, f func(tx *sql.Tx) error) error {
	tx, err := c.db.BeginTx(ctxRaz, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiOdlukuRanijegPrograma upisuje potvrdu verzije v kakvu je potpisivao
// program koji vrijeme zapisa nije uspoređivao sa satom
func upisiOdlukuRanijegPrograma(m mrezaRacunala, tx *sql.Tx, v ledger.Version) error {
	prava, _ := ogradePrava[v.Entity].prava(v)
	p, _ := m.potpis.PotpisiPotvrdu(razmjena.PotvrdaPrava{Odluka: razmjena.OdlukaPotvrdeno, VersionID: v.VersionID, Entitet: v.Entity,
		Zapis: v.EntityID, Otisak: razmjena.OtisakVerzije(v.Archived, v.Payload), Prava: prava, Nacin: razmjena.NacinOdluka})
	_, err := m.kljucem.rec.RecordPotpisan(ctxRaz, tx, EntityPotvrdePrava, p.ID, p)
	return err
}

// stanjeRanijegPrograma je njegovo prvo pokretanje: potvrda verzije oznaka i
// prijelaz
func stanjeRanijegPrograma(t *testing.T, m mrezaRacunala, oznaka string) {
	t.Helper()
	nuzno(t, uTransakciji2(m.kljucem, func(tx *sql.Tx) error {
		v, err := verzijaTx(ctxRaz, tx, oznaka)
		if err == nil {
			err = upisiOdlukuRanijegPrograma(m, tx, v)
		}
		kljuc, e := kljucMreze(ctxRaz, tx)
		return errors.Join(err, e, potpisiPrijelaz(ctxRaz, tx, m.kljucem.rec, m.potpis, kljuc))
	}))
}

func odlukaRanijegPrograma(t *testing.T, m mrezaRacunala, v ledger.Version) {
	t.Helper()
	nuzno(t, uTransakciji2(m.kljucem, func(tx *sql.Tx) error { return upisiOdlukuRanijegPrograma(m, tx, v) }))
	pokreniIznova(t, m.kljucem)
}

func TestPotvrdaObrisaneVerzijeIzBuducnosti(t *testing.T) {
	priprema := map[string]func(t *testing.T) (mrezaRacunala, uuid.UUID, string){
		"promjena koja je čekala": func(t *testing.T) (mrezaRacunala, uuid.UUID, string) {
			m := novaMreza(t, laptopMreze)
			u := noviRacun("ppetric")
			nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
			posalji(t, m.kljucem, m.ostala[0])
			u.IsGlobalAdmin = true
			v := verzijaZa(t, EntityUsers, u.ID.String(), oznakaU(time.Now().Add(72*time.Hour), 1), versionOfUser(u))
			primi(t, m.kljucem, []ledger.Version{v})
			if err := PotvrdiPromjenuPrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis, v.VersionID, tkoOdlucuje); !errors.Is(err, ErrSatOdluke) {
				t.Fatalf("odluka o verziji iz budućnosti: %v", err)
			}
			novaSekunda()
			odlukaRanijegPrograma(t, m, v)
			return m, u.ID, v.VersionID
		},
		"zatečeno stanje": func(t *testing.T) (mrezaRacunala, uuid.UUID, string) {
			m := novaMrezaBezPrijelaza(t, laptopMreze)
			u := noviAdmin("ppetric")
			racuni := NewUserRepository(m.kljucem.db, m.kljucem.rec)
			nuzno(t, racuni.CreateUser(&u, nil))
			u.Phone = "099 1"
			nuzno(t, racuni.UpdateUser(&u))
			oznaka := uBuducnost(t, m.kljucem, u.ID)
			novaSekunda()
			if n, err := PotpisiStanjePrava(ctxRaz, m.kljucem.db, m.kljucem.rec, m.potpis); n != 0 || !errors.Is(err, ErrSatOdluke) {
				t.Fatalf("potpis stanja uz verziju iz budućnosti: %d, %v", n, err)
			}
			stanjeRanijegPrograma(t, m, oznaka)
			return m, u.ID, oznaka
		},
	}
	for ime, pripremi := range priprema {
		t.Run(ime, func(t *testing.T) {
			m, id, oznaka := pripremi(t)
			k, b := m.kljucem, m.ostala[0]
			uzDrugogAdministratora(t, k)
			posalji(t, k, b)
			for _, c := range []*cvor{k, b} {
				uBazi(t, c, `DELETE FROM record_versions WHERE version_id = ?`, oznaka)
			}
			pokreniIznova(t, k, b)
			zastavice := func(kada, zeljena string) {
				t.Helper()
				for _, c := range []*cvor{k, b} {
					if z := stupacRacuna(t, c, id, "is_global_admin"); z != zeljena {
						t.Errorf("%s, %s: zastavica %q, očekivano %q", kada, c.ime, z, zeljena)
					}
				}
			}
			zastavice("nakon čišćenja", "1")

			u, err := m.racuni(k).GetUserByID(id)
			nuzno(t, err)
			u.IsGlobalAdmin = false
			novaSekunda()
			nuzno(t, m.racuni(k).UpdateUser(u))
			posalji(t, k, b)
			zastavice("nakon oduzimanja", "0")
			pokreniIznova(t, k, b)
			zastavice("nakon oduzimanja i pokretanja", "0")

			nuzno(t, m.racuni(k).DeleteUser(id))
			posalji(t, k, b)
			pokreniIznova(t, k, b)
			zastavice("nakon brisanja", "")
		})
	}
}

func TestMjestoOdluke(t *testing.T) {
	kad := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	mjesto := func(oznaka string, kad time.Time) string {
		return mjestoOdluke(razmjena.PotvrdaPrava{VersionID: oznaka, Kad: kad})
	}
	for _, oznaka := range []string{oznakaU(kad.Add(-time.Hour), 1), oznakaU(kad.Add(ledger.NajviseIzaPrethodne+999*time.Millisecond), 1), "nije oznaka"} {
		if m := mjesto(oznaka, kad); m != oznaka {
			t.Errorf("%s: mjesto %s", oznaka, m)
		}
	}
	buduca := oznakaU(kad.Add(ledger.NajviseIzaPrethodne+time.Second), 1)
	m := mjesto(buduca, kad)
	if m < oznakaU(kad, 9) || m >= oznakaU(kad.Add(time.Millisecond), 0) {
		t.Errorf("mjesto %s nije na vremenu odluke", m)
	}
	if drugo := mjesto(buduca, kad.Add(900*time.Millisecond)); drugo != m {
		t.Errorf("dio sekunde nije u potpisu, a mijenja mjesto: %s i %s", drugo, m)
	}
}

// Dvije odluke iste sekunde imaju isto mjesto; redoslijed im je po oznaci
// verzije, uvijek isti, a odbijanje pada u razdoblje svog vremena.
func TestOdlukeIsteSekunde(t *testing.T) {
	kad := time.Now().UTC().Truncate(time.Second)
	prva, druga, treca := oznakaU(kad.Add(25*time.Hour), 1), oznakaU(kad.Add(26*time.Hour), 1), oznakaU(kad.Add(27*time.Hour), 1)
	poslije := ledger.Version{VersionID: oznakaU(kad.Add(time.Minute), 1), Payload: []byte(`{}`)}
	z := izracun{odluke: odlukeZapisa{
		potvrde: map[string]razmjena.PotvrdaPrava{
			prva: {VersionID: prva, Kad: kad, Prava: "a"}, druga: {VersionID: druga, Kad: kad, Prava: "b"}},
		odbijanja: map[string]razmjena.PotvrdaPrava{treca: {VersionID: treca, Kad: kad.Add(-time.Minute), Prava: "c"}}}}
	z.pripremi([]ledger.Version{poslije})
	if _, u := z.odbijenja[0]["c"]; !u {
		t.Errorf("odbijanje nije u razdoblju svog vremena: %v", z.odbijenja)
	}
	if r := z.razdoblje(poslije.VersionID); r != 2 {
		t.Errorf("verzija nakon obje potvrde u razdoblju je %d", r)
	}
	for i := 0; i < 50; i++ {
		d := z.dogadjaji([]ledger.Version{poslije})
		if d[0].potvrda.VersionID != prva || d[1].potvrda.VersionID != druga || d[2].v == nil {
			t.Fatalf("redoslijed: %+v", d)
		}
	}
}

// Izmjena upisana bez ključa nakon takve potvrde potpiše se pri sljedećem
// pokretanju računala s ključem, pa vrijedi i drugdje.
func TestIzmjenaNakonPotvrdeIzBuducnostiSePotpise(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	uzDrugogAdministratora(t, k)
	u := noviAdmin("ppetric")
	bezKljuca := NewUserRepository(k.db, k.rec)
	nuzno(t, bezKljuca.CreateUser(&u, nil))
	oznaka := uBuducnost(t, k, u.ID)
	stanjeRanijegPrograma(t, m, oznaka)
	posalji(t, k, b)
	for _, c := range []*cvor{k, b} {
		uBazi(t, c, `DELETE FROM record_versions WHERE version_id = ?`, oznaka)
	}
	novaSekunda()
	u.IsGlobalAdmin = false
	nuzno(t, bezKljuca.UpdateUser(&u))
	_, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
	nuzno(t, err)
	posalji(t, k, b)
	if z := stupacRacuna(t, b, u.ID, "is_global_admin"); z != "0" || len(cekaju(t, b)) != 0 {
		t.Errorf("zastavica %q, čeka %d", z, len(cekaju(t, b)))
	}
}
