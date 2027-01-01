package repository

// Rubovi pravila o opozivu: što odluka pokriva, uprava koja je postala obična dužnost
// i greške baze. Imena su izmišljena.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Dva računala opozovu istu dužnost uprave, a uz ključ mreže je prvi opoziv odbijen
// prije nego što drugi stigne. Odluka pokriva i njega, jer je napisan prije nje:
// dužnost vrijedi svugdje i ništa ne čeka.
func TestOdbijenOpozivPokrivaRaniji(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
	nuzno(t, m.racuni(ured).RevokeDuty(d.ID))
	novaSekunda()
	posaljiKanalom(t, laptop, k, "")
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
	for _, kada := range []string{"nakon odluke", "nakon pokretanja"} {
		razmijeniKanalom(t, m.sva())
		for _, c := range m.sva() {
			if cc := cekaju(t, c); !vrijediNa(t, c, d.ID) || len(cc) != 0 {
				t.Errorf("%s, %s: vrijedi %v, čeka %+v", kada, c.ime, vrijediNa(t, c, d.ID), cc)
			}
		}
		m.pokreni(t)
	}
}

// Uz ključ mreže promijeni se trajanje uprave, a laptop to ne zna i opozove je. Opozove
// je i ured, a uz ključ se odbije samo taj opoziv. Odluka pokriva i opoziv s laptopa, pa
// ni ondje ne smije vrijediti trajanje koje on nosi: svi imaju ono potvrđeno uz ključ.
func TestPokrivenOpozivNeVracaTrajanje(t *testing.T) {
	sutra := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	poslije := sutra.Add(72 * time.Hour)
	for opis, prijeOpoziva := range map[string]func(*models.Duty){
		"trajna uprava": func(*models.Duty) {},
		"uprava s rokom": func(d *models.Duty) {
			d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt = true, "zamjena", &poslije, &poslije
		},
	} {
		t.Run(opis, func(t *testing.T) {
			m, k, laptop, ured := mrezaSUpravom(t)
			u := noviRacun("iva.ivic")
			d := upravaZa(u.ID)
			prijeOpoziva(&d)
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			nuzno(t, m.racuni(k).AddDuty(&d))
			razmijeniKanalom(t, m.sva())
			novaMilisekunda()
			d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt = true, "zamjena", &sutra, &sutra
			nuzno(t, m.racuni(k).UpdateDuty(&d))
			novaMilisekunda()
			nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
			posaljiKanalom(t, k, ured, "")
			novaMilisekunda()
			nuzno(t, m.racuni(ured).RevokeDuty(d.ID))
			posaljiKanalom(t, ured, k, "")
			novaSekunda()
			nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
			for _, kada := range []string{"nakon odluke", "nakon pokretanja"} {
				razmijeniKanalom(t, m.sva())
				for _, c := range m.sva() {
					ima, err := m.racuni(c).GetDuty(d.ID)
					nuzno(t, err)
					if !ima.IsActive || !ima.IsTemporary || ima.Rok == nil || !ima.Rok.Equal(sutra) || ima.ExpiresAt == nil || !ima.ExpiresAt.Equal(sutra) {
						t.Errorf("%s, %s: %+v", kada, c.ime, ima)
					}
					if cc := cekaju(t, c); len(cc) != 0 {
						t.Errorf("%s, %s: čeka %+v", kada, c.ime, cc)
					}
				}
				m.pokreni(t)
			}
		})
	}
}

// Običnoj dužnosti laptop sam da upravu, pa je prije potvrde opozove. Opoziv je odmah
// konačan, a uprava nikad nije potvrđena, pa je dužnost i na laptopu zapisana s ulogom i
// rokom kakve imaju svi. Isto je kad osoba ode iz službe.
func TestOpozvanaOstajeSPotvrdjenomUlogom(t *testing.T) {
	for opis, opozovi := range map[string]func(r *UserRepository, d models.Duty) error{
		"opoziv": func(r *UserRepository, d models.Duty) error { return r.RevokeDuty(d.ID) },
		"odlazak iz službe": func(r *UserRepository, d models.Duty) error {
			_, err := r.OdlazakIzSluzbe(d.UserID, models.OdlazakMirovina, time.Now())
			return err
		},
	} {
		t.Run(opis, func(t *testing.T) {
			m, k, laptop, _ := mrezaSUpravom(t)
			u := noviRacun("iva.ivic")
			d := obicnaZa(u.ID)
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			nuzno(t, m.racuni(k).AddDuty(&d))
			razmijeniKanalom(t, m.sva())
			novaMilisekunda()
			rok := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
			uprava := d
			uprava.Role, uprava.IsTemporary, uprava.Reason, uprava.Rok, uprava.ExpiresAt = models.RoleNationalDeputy, true, "zamjena", &rok, &rok
			nuzno(t, m.racuni(laptop).UpdateDuty(&uprava))
			novaMilisekunda()
			nuzno(t, opozovi(m.racuni(laptop), d))
			razmijeniKanalom(t, m.sva())
			m.opozvanaSvugdje(t, "nakon razmjene", d.ID)
			for _, c := range m.sva() {
				ima, err := m.racuni(c).GetDuty(d.ID)
				nuzno(t, err)
				if ima.Role != d.Role || ima.Rok != nil || ima.ExpiresAt != nil {
					t.Errorf("%s: %s, rok %v, istek %v", c.ime, ima.Role, ima.Rok, ima.ExpiresAt)
				}
			}
		})
	}
}

// Dužnost koju je računalo s ključem mreže s uprave spustilo na običnu ulogu opoziva
// se kao svaka obična: odmah i bez potpisa.
func TestOpozivSpusteneUprave(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	d.Role = models.RoleOperator
	nuzno(t, m.racuni(k).UpdateDuty(&d))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon razmjene", d.ID)
	for _, c := range m.sva() {
		if cc := cekaju(t, c); len(cc) != 0 {
			t.Errorf("%s: čeka %+v", c.ime, cc)
		}
	}
}

// Obrisana dužnost koja je već opozvana ne čeka potvrdu brisanja
func TestBrisanjeOpozvaneDuznosti(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	nuzno(t, m.racuni(k).RevokeDuty(d.ID))
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon opoziva", d.ID)
	novaMilisekunda()
	brisanje := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d)
	brisanje.Archived = true
	primi(t, laptop, []ledger.Version{brisanje})
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if cc := cekaju(t, c); duznostUPovrsini(t, c, d.ID) || len(cc) != 0 {
			t.Errorf("%s: dužnost je na površini %v, čeka %+v", c.ime, duznostUPovrsini(t, c, d.ID), cc)
		}
	}
}

// Greške baze i zapisi koji se ne daju pročitati vraćaju se ili ne mijenjaju ništa
func TestOpozivGreske(t *testing.T) {
	m, k, _, _ := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, &d))
	necitljiva := ledger.Version{Entity: EntityDuties, EntityID: d.ID.String(), Payload: json.RawMessage(`{"role": 1}`)}
	tx, err := k.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx.Rollback()
	if p, err := promjenaZiveDuznosti(ctxRaz, tx, "", "", necitljiva, nil); err != nil || len(p.promjene) != 0 {
		t.Errorf("nečitljiva verzija: %+v, %v", p, err)
	}
	opozvana := opozvanaDuznost(pravaDuznosti(d))
	p, err := promjenaOpoziva(ctxRaz, tx, pravaObrisanog, opozvana)
	if err != nil || len(p.promjene) != 1 || p.promjene[0] != opisOduzetaDuznost+models.RoleGlobalAdmin.Label() {
		t.Errorf("opoziv dužnosti koja nije vrijedila: %+v, %v", p, err)
	}

	o := ogradePrava[EntityDuties]
	verzija := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d)
	_, err = tx.ExecContext(ctxRaz, `DROP TABLE users`)
	nuzno(t, err)
	// prvi izračun ide uz vlastitu promjenu, drugi bez nje: greška se vrati i iz njega
	z := izracun{o: o, kljucem: &vlastitaPrava{v: &verzija, prava: pravaDuznosti(d)}}
	if _, err := z.stanjeDuznosti(ctxRaz, tx, []ledger.Version{verzija}); err == nil {
		t.Error("izračun bez tablice računa")
	}

	zatvoren := noviCvor(t, "ured-proba")
	r := NewUserRepository(zatvoren.db, zatvoren.rec)
	nuzno(t, zatvoren.db.Close())
	if _, ima, err := r.VrijemeOpoziva(d.ID); err == nil || ima {
		t.Errorf("vrijeme opoziva iz zatvorene baze: %v, %v", ima, err)
	}
}

// Ranija oznaka i raniji kraj, i kad jednog nema
func TestRanijaOznakaIKraj(t *testing.T) {
	if ranijaOznaka("", "b") != "b" || ranijaOznaka("a", "b") != "a" || ranijaOznaka("c", "b") != "b" {
		t.Error("ranija oznaka")
	}
	a, b := time.Unix(1, 0), time.Unix(2, 0)
	if ranijiKraj(nil, &b) != &b || ranijiKraj(&a, nil) != &a || ranijiKraj(&a, &b) != &a || ranijiKraj(&b, &a) != &a {
		t.Error("raniji kraj")
	}
}

// Kad greška baze zaustavi izmjenu ili opoziv dužnosti, ne mijenja se ništa
func TestIzmjenaDuznostiGreskeBaze(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	racuni := NewUserRepository(c.db, c.rec)
	u := noviRacun("iva.ivic")
	glavna, druga := obicnaZa(u.ID), obicnaZa(u.ID)
	glavna.IsPrimary = true
	nuzno(t, racuni.CreateUser(&u, nil))
	nuzno(t, racuni.AddDuty(&glavna))
	nuzno(t, racuni.AddDuty(&druga))
	uBazi(t, c, `CREATE TRIGGER kvar BEFORE UPDATE OF is_primary ON duties WHEN NEW.is_primary = 0 BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	druga.IsPrimary = true
	if err := racuni.UpdateDuty(&druga); err == nil || !strings.Contains(err.Error(), "kvar") {
		t.Errorf("nova glavna uz grešku baze: %v", err)
	}
	if ima, err := racuni.GetDuty(druga.ID); err != nil || ima.IsPrimary {
		t.Errorf("nakon greške: %+v, %v", ima, err)
	}
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	nuzno(t, tx.Rollback())
	if err := obnoviOpozvane(ctxRaz, tx, []string{glavna.ID.String()}); err == nil {
		t.Error("obnova u završenoj transakciji prošla je bez greške")
	}
}

// Opoziv jedne dužnosti traži se samo među verzijama i promjenama te dužnosti: upit se
// pri pokretanju zove za svaku, pa ne smije svaki put čitati sve dužnosti iz knjige
func TestUpitOpozivaCitaJednuDuznost(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	rows, err := c.db.Query(`EXPLAIN QUERY PLAN `+upitPrviOpoziv, EntityDuties, "a", EntityDuties, "a", PravaOdbijeno)
	nuzno(t, err)
	defer rows.Close()
	tablica := 0
	for rows.Next() {
		var a, b, n int
		var korak string
		nuzno(t, rows.Scan(&a, &b, &n, &korak))
		if !strings.Contains(korak, "record_versions") && !strings.Contains(korak, "prava_na_potvrdi") {
			continue
		}
		tablica++
		if !strings.Contains(korak, "entity_id=?") {
			t.Errorf("korak upita čita više od jedne dužnosti: %s", korak)
		}
	}
	nuzno(t, rows.Err())
	if tablica != 2 {
		t.Errorf("upit čita %d tablica, a treba 2", tablica)
	}
}
