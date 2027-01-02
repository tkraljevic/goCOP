package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"

	"github.com/google/uuid"
)

// pregazen je račun kakav je ostavio stariji program: u knjizi je iza izmjene
// prijava sa starim podacima, a na površini stoje podaci iz prijave
func pregazen(t *testing.T, c *cvor, ime string, n int, izmjena func(*models.User), brisanje bool) {
	t.Helper()
	u := noviRacun(ime)
	u.FullName, u.PasswordHash = ime, "stara"
	pregaziRacun(t, c, u, n, izmjena, brisanje)
}

func pregaziRacun(t *testing.T, c *cvor, u models.User, n int, izmjena func(*models.User), brisanje bool) ledger.Version {
	t.Helper()
	sat := time.Now().Add(-time.Hour)
	nova := verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(time.Minute), n+1, izmjena)
	nova.Archived = brisanje
	prijava := verzijaRacuna(t, u, sat.Add(2*time.Minute), sat.Add(-time.Minute), n+2, nil)
	_, err := c.rec.Apply(ctxRaz, []ledger.Version{verzijaRacuna(t, u, sat, sat, n, nil), nova, prijava})
	nuzno(t, err)
	uBazi(t, c, `DELETE FROM racuni_za_pregled`) // primio ih je stariji program, koji tu tablicu nije imao
	tx, err := c.db.Begin()
	nuzno(t, err)
	defer tx.Rollback()
	nuzno(t, primijeniKorisnika(ctxRaz, tx, prijava))
	nuzno(t, tx.Commit())
	return prijava
}

func obnoviPrviPut(c *cvor) ([]VracenaIzmjena, error) {
	return ObnoviRacunePrviPut(ctxRaz, c.db, func() error {
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		return err
	})
}

// Prvo pokretanje vrati izmjene koje je prijava pregazila i kaže kome se što
// vratilo; drugo ne slaže popis iznova
func TestPrvoPokretanjeVracaPregazeneIzmjene(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	pregazen(t, c, "Ana", 10, func(u *models.User) { u.PasswordHash = "nova" }, false)
	pregazen(t, c, "Berta", 20, func(u *models.User) { u.IsActive = false }, false)
	pregazen(t, c, "Cvita", 30, func(u *models.User) { u.Phone, u.MustChangePassword = "2", true }, false)
	pregazen(t, c, "Dora", 40, nil, true)
	pregazen(t, c, "Ema", 50, nil, false) // izmjena bez razlike
	uredan := noviRacun("Franka")
	nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&uredan, nil))

	vracene, err := obnoviPrviPut(c)
	nuzno(t, err)
	treba := map[string][]string{"Ana": {vracenaLozinka}, "Berta": {"račun je opet isključen"}, "Cvita": {vracenaLozinka, "ostali podaci"},
		"Dora": {"račun je opet obrisan"}}
	provjeri := func(popis []VracenaIzmjena) {
		t.Helper()
		if len(popis) != len(treba) {
			t.Fatalf("popis %+v", popis)
		}
		for _, v := range popis {
			if !slices.Equal(v.Vraceno, treba[v.Ime]) || v.Pregledati || v.Kad.IsZero() {
				t.Errorf("%+v, a treba %v", v, treba[v.Ime])
			}
		}
	}
	provjeri(vracene)
	upisane, err := VraceneIzmjene(ctxRaz, c.db)
	nuzno(t, err)
	provjeri(upisane)

	pregazen(t, c, "Goga", 60, func(u *models.User) { u.PasswordHash = "nova" }, false)
	if vracene, err = obnoviPrviPut(c); err != nil || len(vracene) != 0 {
		t.Errorf("drugo pokretanje: %+v, %v", vracene, err)
	}
	upisane, err = VraceneIzmjene(ctxRaz, c.db)
	nuzno(t, err)
	provjeri(upisane)
	if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM users WHERE username = 'Goga' AND password_hash = 'nova'`); n != 1 {
		t.Error("drugo pokretanje nije obnovilo račun")
	}
}

// Promjena uprave i uključenosti piše se zasebno i u oba smjera, a ne kao
// „ostali podaci”
func TestStoSeVratilo(t *testing.T) {
	racun := noviRacun("ana")
	iskljucen, uprava := racun, racun
	iskljucen.IsActive, uprava.IsGlobalAdmin = false, true
	for _, s := range []struct {
		prije, poslije models.User
		treba          string
	}{
		{iskljucen, racun, "račun je opet uključen"},
		{racun, iskljucen, "račun je opet isključen"},
		{uprava, racun, "osoba više nije globalni administrator"},
		{racun, uprava, "osoba je opet globalni administrator"},
	} {
		if ima := stoSeVratilo(s.prije, s.poslije); !slices.Equal(ima, []string{s.treba}) {
			t.Errorf("%v, a treba %q", ima, s.treba)
		}
	}
}

// Prijava s oduzetim pravima o kojoj je ključ mreže već odlučio: prava ostaju
// po odluci. Kad je prijava potvrđena, administrator račun mora pregledati, a
// kad je odbijena, vrijedi zadnja izmjena i nema se što pregledati.
func TestPotpisanaPrijavaIdeNaPregled(t *testing.T) {
	for odluka, uprava := range map[string]string{razmjena.OdlukaPotvrdeno: "1", razmjena.OdlukaOdbijeno: "0"} {
		pregledati := odluka == razmjena.OdlukaPotvrdeno
		m := novaMreza(t, laptopMreze)
		k := m.kljucem
		u := noviAdmin("ana.anic")
		prijava := pregaziRacun(t, k, u, 10, func(u *models.User) { u.IsGlobalAdmin = false }, false)
		tx, err := k.db.Begin()
		nuzno(t, err)
		nuzno(t, potpisiOdluku(ctxRaz, tx, k.rec, m.potpis, prijava, odluka, razmjena.NacinIzmjena, ""))
		nuzno(t, tx.Commit())
		vracene, err := obnoviPrviPut(k)
		nuzno(t, err)
		if len(vracene) != 1 || vracene[0].Pregledati != pregledati || vracene[0].Ime != u.FullName {
			t.Errorf("%s: %+v", odluka, vracene)
		}
		if upisane, err := VraceneIzmjene(ctxRaz, k.db); err != nil || len(upisane) != 1 || upisane[0].Pregledati != pregledati ||
			!slices.Equal(upisane[0].Vraceno, vracene[0].Vraceno) {
			t.Errorf("%s, upisano: %+v, %v", odluka, upisane, err)
		}
		if ima := stupacRacuna(t, k, u.ID, "is_global_admin"); ima != uprava {
			t.Errorf("%s: uprava %q, a treba %q", odluka, ima, uprava)
		}
	}
}

// Na pregled ide samo račun kojem su prava poslije obnove drukčija nego u
// verziji koja odlučuje. Kad su ista, nema se što pregledati ni uz potvrđenu
// prijavu. Kad je poslije potvrđene prijave stigla još jedna, s točnim
// podacima, prava su i dalje po potvrđenoj. Kad je odbijena sama izmjena,
// prava su drukčija jer je tako odlučeno.
func TestNaPregledSamoDrugaPrava(t *testing.T) {
	bezUprave := func(u *models.User) { u.IsGlobalAdmin = false }
	for ime, s := range map[string]struct {
		izmjena     func(*models.User)
		jos, odbije bool // poslije prijave stigne prijava s točnim podacima; izmjena je odbijena
		pregledati  bool
	}{
		"ista prava":          {izmjena: func(u *models.User) { u.Phone = "2" }},
		"druga prava":         {izmjena: bezUprave, pregledati: true},
		"stigla je i točna":   {izmjena: bezUprave, jos: true, pregledati: true},
		"izmjena je odbijena": {izmjena: bezUprave, odbije: true},
		"druga lozinka":       {izmjena: func(u *models.User) { u.PasswordHash = "nova" }, pregledati: true},
	} {
		m := novaMreza(t, laptopMreze)
		k := m.kljucem
		u := noviAdmin("ana.anic")
		prijava := pregaziRacun(t, k, u, 10, s.izmjena, false)
		povijest, err := k.rec.History(ctxRaz, EntityUsers, u.ID.String())
		nuzno(t, err)
		izmjena := povijest[1]
		if s.jos {
			kad := time.Now().Add(-57 * time.Minute)
			_, err := k.rec.Apply(ctxRaz, []ledger.Version{verzijaRacuna(t, u, kad, vrijemeIzmjene(izmjena), 13, s.izmjena)})
			nuzno(t, err)
		}
		tx, err := k.db.Begin()
		nuzno(t, err)
		nuzno(t, potpisiOdluku(ctxRaz, tx, k.rec, m.potpis, prijava, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, ""))
		if s.odbije {
			nuzno(t, potpisiOdluku(ctxRaz, tx, k.rec, m.potpis, izmjena, razmjena.OdlukaOdbijeno, razmjena.NacinOdluka, "ana"))
		}
		nuzno(t, tx.Commit())
		vracene, err := obnoviPrviPut(k)
		nuzno(t, err)
		ima := false
		for _, v := range vracene {
			ima = ima || v.Pregledati
		}
		if ima != s.pregledati {
			t.Errorf("%s: na pregledu %v, a treba %v: %+v, račun %s", ime, ima, s.pregledati, vracene, stupacRacuna(t, k, u.ID, "is_global_admin"))
		}
	}
}

// Izmjena s laptopa stigla je prije prijave na uredskom računalu, a poslije
// nje je upisana prijava koja izmjenu ima. Na površini su stari podaci iako
// zadnja verzija nije zastarjela, pa se račun vrati i ide na popis.
func TestVracenRacunKojemZadnjaVerzijaVrijedi(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	u := noviRacun("ana.anic")
	u.PasswordHash = "stara"
	sat := time.Now().Add(-time.Hour)
	nova := func(u *models.User) { u.PasswordHash = "nova" }
	prijava := verzijaRacuna(t, u, sat.Add(2*time.Minute), sat, 3, nil)
	_, err := c.rec.Apply(ctxRaz, []ledger.Version{verzijaRacuna(t, u, sat, sat, 1, nil), verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(time.Minute), 2, nova),
		prijava, verzijaRacuna(t, u, sat.Add(3*time.Minute), sat.Add(time.Minute), 4, nova)})
	nuzno(t, err)
	tx, err := c.db.Begin()
	nuzno(t, err)
	defer tx.Rollback()
	nuzno(t, primijeniKorisnika(ctxRaz, tx, prijava))
	nuzno(t, tx.Commit())
	vracene, err := obnoviPrviPut(c)
	nuzno(t, err)
	if len(vracene) != 1 || len(vracene[0].Vraceno) != 1 || vracene[0].Pregledati {
		t.Errorf("popis %+v", vracene)
	}
	if ima := stupacRacuna(t, c, u.ID, "password_hash"); ima != "nova" {
		t.Errorf("lozinka %q", ima)
	}
}

// Kad je poslije potpisane prijave račun opet mijenjan, na njemu nema što
// pregledati
func TestPotpisanaStaraPrijavaNijeNaPopisu(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k := m.kljucem
	u := noviRacun("ana.anic")
	prijava := pregaziRacun(t, k, u, 10, nil, false)
	tx, err := k.db.Begin()
	nuzno(t, err)
	nuzno(t, potpisiOdluku(ctxRaz, tx, k.rec, m.potpis, prijava, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, ""))
	nuzno(t, tx.Commit())
	nuzno(t, m.racuni(k).ChangePassword(u.ID, "zadnja"))
	if vracene, err := obnoviPrviPut(k); err != nil || len(vracene) != 0 {
		t.Errorf("popis %+v, %v", vracene, err)
	}
}

// Kad obnova javi grešku, popis se pri sljedećem pokretanju slaže iznova, a
// greška baze ne prolazi tiho
func TestPopisVracenihUzGresku(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	pregazen(t, c, "Ana", 10, func(u *models.User) { u.PasswordHash = "nova" }, false)
	pala := errors.New("obnova je pala")
	if vracene, err := ObnoviRacunePrviPut(ctxRaz, c.db, func() error { return pala }); !errors.Is(err, pala) || len(vracene) != 0 {
		t.Errorf("greška obnove: %+v, %v", vracene, err)
	}
	if vracene, err := obnoviPrviPut(c); err != nil || len(vracene) != 1 {
		t.Errorf("sljedeće pokretanje: %+v, %v", vracene, err)
	}

	for naziv, kvar := range map[string]string{
		"popis popravaka": `ALTER TABLE data_fixups RENAME COLUMN name TO naziv`,
		"knjiga":          `ALTER TABLE record_versions RENAME TO nema_knjige`,
		"popis":           `DROP TABLE vracene_izmjene_racuna`,
	} {
		c := noviCvor(t, "ured-proba")
		pregazen(t, c, "Ana", 10, func(u *models.User) { u.PasswordHash = "nova" }, false)
		nuzno(t, stvoriPopisPopravaka(ctxRaz, c.db))
		obnovljeno := false
		uBazi(t, c, kvar)
		_, err := ObnoviRacunePrviPut(ctxRaz, c.db, func() error {
			obnovljeno = true
			uBazi(t, c, `UPDATE users SET password_hash = 'nova'`)
			return nil
		})
		if err == nil || !obnovljeno {
			t.Errorf("%s: greška %v, obnova pokrenuta %v", naziv, err, obnovljeno)
		}
	}
	otkazan, stani := context.WithCancel(ctxRaz)
	stani()
	if _, err := usporediRacune(otkazan, c.db, []pregazenRacun{{id: uuid.NewString()}}); err == nil {
		t.Error("usporedba bez baze ne javlja grešku")
	}
	if err := zapisiVracene(otkazan, c.db, nil, true); err == nil {
		t.Error("upis bez baze ne javlja grešku")
	}
	if _, _, err := pregazeniRacuni(otkazan, c.db); err == nil {
		t.Error("čitanje bez baze ne javlja grešku")
	}
	uBazi(t, c, `DROP TABLE vracene_izmjene_racuna`)
	if _, err := VraceneIzmjene(ctxRaz, c.db); err == nil {
		t.Error("popis bez tablice ne javlja grešku")
	}
}
