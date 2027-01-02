package repository

// Račun koji je nekome dodijelio dužnost: kad je odbijen, ostaje isključen i bez
// uprave dok ta dužnost postoji, a kad je obrisan, odlazi, a dužnost ostaje bez
// dodjelitelja. Imena su izmišljena.

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// iskljucenBezUprave: račun je na površini, isključen, bez zastavice i bez
// dužnosti
func iskljucenBezUprave(t *testing.T, c *cvor, id uuid.UUID, kada string) {
	t.Helper()
	aktivan, zastavica := stupacRacuna(t, c, id, "is_active"), stupacRacuna(t, c, id, "is_global_admin")
	if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE user_id = ?`, id.String()); aktivan != "0" || zastavica != "0" || n != 0 {
		t.Errorf("%s, %s: aktivan %q, zastavica %q, dužnosti %d", kada, c.ime, aktivan, zastavica, n)
	}
}

func TestOdbijenRacunKojiJeDodijelioDuznost(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	n := noviAdmin("nnovi")
	nuzno(t, m.racuni(b).CreateUser(&n, nil))
	uprava := upravaZa(n.ID)
	nuzno(t, m.racuni(b).AddDuty(&uprava))
	g := noviRacun("ggost")
	nuzno(t, m.racuni(b).CreateUser(&g, nil))
	gost := models.Duty{UserID: g.ID, Role: models.RoleGuest, ScopeType: models.ScopeAll, Title: "Gost", AssignedBy: &n.ID}
	nuzno(t, m.racuni(b).AddDuty(&gost))
	sve, err := b.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	_, err = k.rec.Apply(ctxRaz, sve)
	nuzno(t, err)
	// dužnost koju je dodijelio račun koji čeka na računalu s ključem čeka njega
	var ceka *greskaNedovrsenih
	if err := ApplyVersions(k.prijePrimjene(t, sve), k.db, k.rec, sve); !errors.As(err, &ceka) || ceka.prva.EntityID != gost.ID.String() {
		t.Fatalf("primjena na računalu s ključem: %v", err)
	}
	for _, p := range cekaju(t, k) {
		if p.Zapis == n.ID.String() {
			nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
		}
	}
	posalji(t, k, b)
	iskljucenBezUprave(t, b, n.ID, "nakon odbijanja")
	if !duznostUPovrsini(t, b, gost.ID) {
		t.Error("dodijeljena dužnost je nestala")
	}
	_, err = ReplaySurface(ctxRaz, b.db, b.rec)
	nuzno(t, err)
	iskljucenBezUprave(t, b, n.ID, "nakon pokretanja")

	nuzno(t, m.racuni(b).DeleteUser(g.ID))
	_, err = ReplaySurface(ctxRaz, b.db, b.rec)
	nuzno(t, err)
	if stupacRacuna(t, b, n.ID, "id") != "" {
		t.Error("račun je ostao i kad dužnosti više nema")
	}
}

func TestBrisanjeStigneZaRacunKojiJeDodijelioDuznost(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	uzDrugogAdministratora(t, k)
	n := noviAdmin("nnovi")
	nuzno(t, m.racuni(k).CreateUser(&n, nil))
	posalji(t, k, b)
	gost := models.Duty{UserID: osnovaKorisnik, Role: models.RoleGuest, ScopeType: models.ScopeAll, Title: "Gost", AssignedBy: &n.ID}
	nuzno(t, m.racuni(b).AddDuty(&gost))
	nuzno(t, m.racuni(k).DeleteUser(n.ID))
	posalji(t, k, b)
	bezDodjelitelja(t, b, n.ID, gost.ID, "nakon brisanja")
	if n := brojRedaka(t, b.db, `SELECT COUNT(*) FROM users WHERE id = ? AND is_active = 1`, osnovaKorisnik.String()); n != 1 {
		t.Error("isključen je i račun koji nitko nije brisao")
	}
}

// bezDodjelitelja: dužnost je na površini bez dodjelitelja, a računa koji ju je
// dodijelio nema
func bezDodjelitelja(t *testing.T, c *cvor, racun, duznost uuid.UUID, kada string) {
	t.Helper()
	if !duznostUPovrsini(t, c, duznost) || dodijelioNaPovrsini(t, c, duznost) != "" || stupacRacuna(t, c, racun, "id") != "" {
		t.Errorf("%s, %s: dužnost je na površini %v, dodjelitelj %q, račun %q", kada, c.ime,
			duznostUPovrsini(t, c, duznost), dodijelioNaPovrsini(t, c, duznost), stupacRacuna(t, c, racun, "id"))
	}
}

// dodijelioNaPovrsini je dodjelitelj dužnosti na površini; prazno kad ga nema
func dodijelioNaPovrsini(t *testing.T, c *cvor, duznost uuid.UUID) string {
	t.Helper()
	var id sql.NullString
	if err := c.db.QueryRow(`SELECT assigned_by FROM duties WHERE id = ?`, duznost.String()).Scan(&id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return id.String
}

// Laptop obriše račun koji je na računalu s ključem u međuvremenu dodijelio
// upravu. Dužnost vrijedi svugdje jednako, i na laptopu koji za nju nije znao i
// na računalu koje tek dolazi, a ne čeka račun koji više neće stići.
func TestDuznostKojuJeDodijelioObrisanRacun(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u, dodijelio := noviRacun("ana.anic"), noviRacun("mato.matic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).CreateUser(&dodijelio, nil))
	razmijeniKanalom(t, m.sva())
	d := upravaZa(u.ID)
	d.AssignedBy = &dodijelio.ID
	nuzno(t, m.racuni(k).AddDuty(&d))
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).DeleteUser(dodijelio.ID))
	razmijeniKanalom(t, m.sva())
	novo := noviCvor(t, "novo")
	uMrezu(t, novo, m.potpis.kljuc.Public)
	posaljiKanalom(t, k, novo, "")
	svi := append(m.sva(), novo)
	for _, kada := range []string{"odmah", "nakon pokretanja"} {
		for _, c := range svi {
			bezDodjelitelja(t, c, dodijelio.ID, d.ID, kada)
		}
		if ima, err := DuznostiBezRacuna(ctxRaz, k.db, m.potpis); err != nil || len(ima) != 0 {
			t.Errorf("%s: na stranici stoji da dužnost čeka račun: %q, %v", kada, ima, err)
		}
		pokreniIznova(t, svi...)
	}
}

// Brisanje računa uprave s laptopa čeka odluku. Dok čeka, na laptopu je dužnost
// koju je taj račun dodijelio bez dodjelitelja, a novo računalo ga ima, jer ondje
// račun stoji. Kad je brisanje odbijeno, račun se vrati, a s njim i dodjelitelj.
func TestDodjeliteljSeVracaSRacunom(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u, dodijelio := noviRacun("ana.anic"), noviAdmin("mato.matic")
	nuzno(t, m.racuni(k).CreateUser(&dodijelio, nil))
	razmijeniKanalom(t, m.sva())
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	d.Role, d.AssignedBy = models.RoleOperator, &dodijelio.ID
	nuzno(t, m.racuni(k).AddDuty(&d))
	nuzno(t, m.racuni(laptop).DeleteUser(dodijelio.ID))
	razmijeniKanalom(t, m.sva())
	bezDodjelitelja(t, laptop, dodijelio.ID, d.ID, "dok brisanje čeka")
	novoRacunalo := func(ime string) *cvor {
		c := noviCvor(t, ime)
		uMrezu(t, c, m.potpis.kljuc.Public)
		posaljiKanalom(t, k, c, "")
		return c
	}
	svi := []*cvor{k, novoRacunalo("novo-dok-ceka")}
	sDodjeliteljem := func(kada string) {
		t.Helper()
		for _, c := range svi {
			if ima := dodijelioNaPovrsini(t, c, d.ID); ima != dodijelio.ID.String() {
				t.Errorf("%s, %s: dodjelitelj %q", kada, c.ime, ima)
			}
		}
	}
	sDodjeliteljem("dok brisanje čeka")
	ceka := cekaju(t, k)
	if len(ceka) != 1 {
		t.Fatalf("na popisu %+v", ceka)
	}
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0].VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	svi = append(m.sva(), novoRacunalo("novo-poslije-odluke"))
	sDodjeliteljem("poslije odbijanja")
	pokreniIznova(t, svi...)
	sDodjeliteljem("nakon pokretanja")
}

// Kad se knjiga ili mreža ne daju pročitati, ni primjena dužnosti ni odlazak i
// povratak računa ne prolaze prešutno
func TestDodjeliteljGreskeBaze(t *testing.T) {
	c := noviCvor(t, "ured")
	racun, osnova := uuid.New(), osnovaKorisnik
	d := upravaZa(osnova)
	d.AssignedBy = &racun
	nuzno(t, NewUserRepository(c.db, c.rec).AddDuty(&models.Duty{UserID: osnova, Role: models.RoleGuest, ScopeType: models.ScopeAll, AssignedBy: &osnova}))
	for _, x := range []struct {
		ime, tablica string
		radnja       func(tx *sql.Tx) error
	}{
		{"primjena dužnosti", "record_versions", func(tx *sql.Tx) error {
			return primijeniDuznost(ctxRaz, tx, tudja(t, EntityDuties, d.ID.String(), d))
		}},
		{"dužnost bez računa", "record_versions", func(tx *sql.Tx) error {
			_, err := nemaRacuna(ctxRaz, tx, d)
			return err
		}},
		{"odlazak računa", "record_versions", func(tx *sql.Tx) error {
			_, err := odvojiDodjele(ctxRaz, tx, racun.String())
			return err
		}},
		{"povratak računa", "record_versions", func(tx *sql.Tx) error { return vratiDodjele(ctxRaz, tx, osnova.String()) }},
		{"povratak dodjelitelja", "network", func(tx *sql.Tx) error { return vratiDodjele(ctxRaz, tx, osnova.String()) }},
	} {
		if err := uTransakciji(t, c, func(tx *sql.Tx) error {
			for _, upit := range []string{`UPDATE duties SET assigned_by = NULL`, `DROP TABLE ` + x.tablica} {
				_, err := tx.ExecContext(ctxRaz, upit)
				nuzno(t, err)
			}
			return x.radnja(tx)
		}); err == nil {
			t.Errorf("%s: greška nije javljena", x.ime)
		}
	}
}
