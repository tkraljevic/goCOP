package repository

// Popis dužnosti koje prvo pokretanje ugasi, jer su već bile opozvane. Imena su
// izmišljena.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// ozivjela dodaje osobi dužnost kakvu je ostavio raniji program: opozvanu, a izmjena s
// računala koje za opoziv nije znalo vratila ju je na površinu. Vraća dan opoziva.
func ozivjela(t *testing.T, c *cvor, racuni *UserRepository, d models.Duty) time.Time {
	t.Helper()
	nuzno(t, racuni.AddDuty(&d))
	opozvana := d
	opozvana.IsActive = false
	opoziv := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), opozvana)
	novaMilisekunda()
	_, err := c.rec.Apply(ctxRaz, []ledger.Version{opoziv, verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d)})
	nuzno(t, err)
	kad, _ := ledger.VrijemeOznake(opoziv.VersionID)
	return kad
}

func obnoviDuznostiPrviPut(c *cvor) ([]OpozvanaDuznost, error) {
	return ObnoviDuznostiPrviPut(ctxRaz, c.db, func() error {
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		return err
	})
}

// osobeSOpozvanim su Ana (glavna dužnost opozvana, ostaje joj druga), Berta (jedina
// opozvana), Cvita (opozvana nije glavna) i Dora (ništa nije opozvano)
func osobeSOpozvanim(t *testing.T, c *cvor) (treba []string) {
	t.Helper()
	racuni := NewUserRepository(c.db, c.rec)
	podrucje := 16
	for _, s := range []struct {
		ime              string
		opozvana, glavna bool
		druga            bool
		treba            string
	}{
		{"Ana Anić", true, true, true, "Ana Anić (Ana Anić)|Rukovoditelj dionice, sektor B, BP 16|Vodočuvar, sektor B"},
		{"Berta Bertić", true, true, false, "Berta Bertić (Berta Bertić)|Rukovoditelj dionice, sektor B, BP 16|" + bezDuznosti},
		{"Cvita Cvitić", true, false, true, "Cvita Cvitić (Cvita Cvitić)|Rukovoditelj dionice, sektor B, BP 16|"},
		{"Dora Dorić", false, true, true, ""},
	} {
		u := noviRacun(s.ime)
		u.FullName = s.ime
		nuzno(t, racuni.CreateUser(&u, nil))
		d, druga := obicnaZa(u.ID), obicnaZa(u.ID)
		d.Title, d.Role, d.AreaID, d.IsPrimary = "", models.RoleSectionLeader, &podrucje, s.glavna
		druga.Title, druga.IsPrimary = "Vodočuvar", !s.glavna
		if s.druga {
			nuzno(t, racuni.AddDuty(&druga))
		}
		if !s.opozvana {
			nuzno(t, racuni.AddDuty(&d))
			continue
		}
		dan := ozivjela(t, c, racuni, d)
		treba = append(treba, s.treba+"|"+dan.Format(time.RFC3339Nano))
	}
	return treba
}

func opisPopisa(popis []OpozvanaDuznost) (out []string) {
	for _, d := range popis {
		out = append(out, strings.Join([]string{d.Ime, d.Duznost, d.Glavna, d.Opozvano.UTC().Format(time.RFC3339Nano)}, "|"))
	}
	return out
}

// Popis iz kopije baze je isti kao onaj koji prvo pokretanje upiše, a dužnosti s njega
// poslije toga ne vrijede. Čitanje ne mijenja ništa. Drugo pokretanje popis ne slaže.
func TestPopisOpozvanihDuznosti(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	treba := osobeSOpozvanim(t, c)
	vrijedi := func() int { return brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE is_active = 1`) }
	prije := vrijedi()
	popis, err := DuznostiZaOpoziv(ctxRaz, c.db)
	nuzno(t, err)
	if ima := opisPopisa(popis); !slices.Equal(ima, treba) {
		t.Errorf("unaprijed:\n%q\na treba\n%q", ima, treba)
	}
	if n, err := BrojVracenihDuznosti(ctxRaz, c.db); err != nil || n != 0 || vrijedi() != prije {
		t.Errorf("opet bi vrijedilo %d dužnosti (%v), a čitanje je promijenilo broj onih koje vrijede: %d → %d", n, err, prije, vrijedi())
	}
	popis, err = obnoviDuznostiPrviPut(c)
	nuzno(t, err)
	upisani, err := OpozvaneDuznosti(ctxRaz, c.db)
	nuzno(t, err)
	if a, b := opisPopisa(popis), opisPopisa(upisani); !slices.Equal(a, treba) || !slices.Equal(b, treba) {
		t.Errorf("pri pokretanju:\n%q\nupisano:\n%q\na treba\n%q", a, b, treba)
	}
	if n := vrijedi(); n != prije-len(treba) {
		t.Errorf("vrijedi %d dužnosti, a prije %d", n, prije)
	}
	u := noviRacun("Ema Emić")
	nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&u, nil))
	ozivjela(t, c, NewUserRepository(c.db, c.rec), obicnaZa(u.ID))
	if popis, err = obnoviDuznostiPrviPut(c); err != nil || len(popis) != 0 {
		t.Errorf("drugo pokretanje: %+v, %v", popis, err)
	}
	if upisani, err = OpozvaneDuznosti(ctxRaz, c.db); err != nil || len(upisani) != len(treba) {
		t.Errorf("poslije drugog pokretanja upisano %+v, %v", upisani, err)
	}
}

// Dužnost uprave s opozivom koji čeka potpis ostaje i nije na popisu, ni u mreži ni
// izvan nje
func TestPopisOpozvanihBezUpraveKojaCeka(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	izvan := noviCvor(t, "izvan-mreze")
	for _, c := range []*cvor{m.kljucem, izvan} {
		u := noviRacun("iva.ivic")
		nuzno(t, m.racuni(c).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		ozivjela(t, c, m.racuni(c), d)
		for _, kada := range []string{"prije", "poslije"} {
			popis, err := DuznostiZaOpoziv(ctxRaz, c.db)
			if err != nil || len(popis) != 0 || !vrijediNa(t, c, d.ID) {
				t.Errorf("%s, %s: %+v, %v, dužnost vrijedi %v", c.ime, kada, popis, err, vrijediNa(t, c, d.ID))
			}
			_, err = obnoviDuznostiPrviPut(c)
			nuzno(t, err)
		}
	}
}

// Dužnost koja je na površini opozvana, a po knjizi vrijedi, broji se: to bi bila
// dužnost koju bi program nekome vratio
func TestBrojVracenihDuznosti(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	u := noviRacun("iva.ivic")
	d := obicnaZa(u.ID)
	nuzno(t, m.racuni(m.kljucem).CreateUser(&u, &d))
	uBazi(t, m.kljucem, `UPDATE duties SET is_active = 0 WHERE id = ?`, d.ID.String())
	if n, err := BrojVracenihDuznosti(ctxRaz, m.kljucem.db); err != nil || n != 1 {
		t.Errorf("opet bi vrijedilo %d dužnosti (%v), a treba jedna", n, err)
	}
}

// Jedinoj osobi s trajnom upravom dužnost je uz ključ mreže opozvana, a raniji program
// je novijom potpisanom izmjenom vratio. Prvo pokretanje je ugasi, pa se unaprijed mora
// reći da trajnu upravu tada neće imati nitko. Kad je ima još netko, nije tako.
func TestNitkoNakonOpoziva(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k := m.kljucem
	u := noviRacun("iva.ivic")
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	uzDrugogAdministratora(t, k)
	novaMilisekunda()
	nuzno(t, m.racuni(k).RevokeDuty(d.ID))
	novaSekunda()
	v := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d)
	_, err := k.rec.Apply(ctxRaz, []ledger.Version{v})
	nuzno(t, err)
	tx, err := k.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	nuzno(t, potpisiSPravima(ctxRaz, tx, k.rec, m.potpis, v, pravaDuznosti(d), razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, ""))
	nuzno(t, tx.Commit())
	uBazi(t, k, `UPDATE duties SET is_active = 1 WHERE id = ?`, d.ID.String())

	popis, err := DuznostiZaOpoziv(ctxRaz, k.db)
	nuzno(t, err)
	if len(popis) != 1 || popis[0].ID != d.ID.String() {
		t.Fatalf("na popisu %+v, a treba opozvana uprava", popis)
	}
	for _, drugi := range []bool{true, false} {
		if !drugi {
			uBazi(t, k, `UPDATE users SET is_global_admin = 0`)
		}
		if nitko, err := NitkoNakonOpoziva(ctxRaz, k.db, popis); err != nil || nitko == drugi {
			t.Errorf("uz drugog administratora %v: nitko %v, %v", drugi, nitko, err)
		}
	}
	if nema, err := NemaStalneUprave(ctxRaz, k.db); err != nil || nema {
		t.Errorf("prije prvog pokretanja uprava na površini još vrijedi: %v, %v", nema, err)
	}
	_, err = obnoviDuznostiPrviPut(k)
	nuzno(t, err)
	if nema, err := NemaStalneUprave(ctxRaz, k.db); err != nil || !nema {
		t.Errorf("poslije prvog pokretanja: %v, %v", nema, err)
	}
}

// Kad obnova javi grešku, popis se upiše, a pri sljedećem pokretanju dopuni. Greška
// baze se vrati, a obnova se svejedno zove.
func TestPopisOpozvanihGreske(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	treba := osobeSOpozvanim(t, c)
	proba := errors.New("proba")
	popis, err := ObnoviDuznostiPrviPut(ctxRaz, c.db, func() error { return proba })
	if !errors.Is(err, proba) || len(popis) != len(treba) {
		t.Errorf("uz grešku obnove: %d dužnosti, %v", len(popis), err)
	}
	if popis, err = obnoviDuznostiPrviPut(c); err != nil || len(popis) != len(treba) {
		t.Errorf("sljedeće pokretanje: %d dužnosti, %v", len(popis), err)
	}
	if upisani, err := OpozvaneDuznosti(ctxRaz, c.db); err != nil || len(upisani) != len(treba) {
		t.Errorf("upisano %d dužnosti, %v", len(upisani), err)
	}

	for ime, kvar := range map[string]string{
		"dužnosti": `ALTER TABLE duties RENAME TO duznosti`,
		"računi":   `ALTER TABLE users RENAME TO racuni`,
		"knjiga":   `ALTER TABLE record_versions RENAME TO knjiga`,
		"popis":    `DROP TABLE opozvane_duznosti`,
		"popravci": `DROP TABLE data_fixups; CREATE TABLE data_fixups (name TEXT); CREATE TRIGGER kvar BEFORE INSERT ON data_fixups BEGIN SELECT RAISE(ABORT, 'kvar'); END`,
	} {
		c := noviCvor(t, "ured-proba")
		osobeSOpozvanim(t, c)
		uBazi(t, c, `CREATE TABLE IF NOT EXISTS data_fixups (name TEXT PRIMARY KEY, applied_at DATETIME NOT NULL, changed INTEGER NOT NULL DEFAULT 0)`)
		uBazi(t, c, `PRAGMA foreign_keys = OFF`)
		uBazi(t, c, kvar)
		zvano := false
		if _, err := ObnoviDuznostiPrviPut(ctxRaz, c.db, func() error { zvano = true; return nil }); err == nil || !zvano {
			t.Errorf("%s: greška %v, obnova zvana %v", ime, err, zvano)
		}
	}
	c = noviCvor(t, "ured-proba")
	u := noviRacun("iva.ivic")
	d := obicnaZa(u.ID)
	nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&u, &d))
	nuzno(t, c.db.Close())
	_, err1 := ObnoviDuznostiPrviPut(ctxRaz, c.db, func() error { return nil })
	_, err2 := DuznostiZaOpoziv(ctxRaz, c.db)
	_, err3 := BrojVracenihDuznosti(ctxRaz, c.db)
	_, err4 := OpozvaneDuznosti(ctxRaz, c.db)
	nitko, err5 := NitkoNakonOpoziva(ctxRaz, c.db, nil)
	if err1 == nil || err2 == nil || err3 == nil || err4 == nil || err5 == nil || nitko {
		t.Errorf("zatvorena baza bez greške: %v, %v, %v, %v, %v, %v", err1, err2, err3, err4, err5, nitko)
	}
}

// Osobi kojoj je glavna dužnost istekla dok se popis slaže nova se ne navodi
func TestPopisOsobeBezGlavne(t *testing.T) {
	jucer := time.Now().Add(-24 * time.Hour)
	d := obicnaZa(uuid.New())
	d.ExpiresAt = &jucer
	popis := popisOsobe(models.User{FullName: "Iva Ivić", Duties: []models.Duty{d}}, map[uuid.UUID]string{d.ID: noviVid(t)}, time.Now())
	if len(popis) != 1 || popis[0].Glavna != "" {
		t.Errorf("popis %+v", popis)
	}
}
