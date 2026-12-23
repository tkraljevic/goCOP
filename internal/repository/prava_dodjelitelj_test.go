package repository

// Račun koji je nekome dodijelio dužnost ne da se maknuti dok ta dužnost
// postoji. Kad mu prava ne vrijede, ostaje isključen i bez uprave. Imena su
// izmišljena.

import (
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
	if err := ApplyVersions(ctxRaz, k.db, k.rec, sve); !errors.As(err, &ceka) || ceka.prva.EntityID != gost.ID.String() {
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
	n := noviAdmin("nnovi")
	nuzno(t, m.racuni(k).CreateUser(&n, nil))
	posalji(t, k, b)
	gost := models.Duty{UserID: osnovaKorisnik, Role: models.RoleGuest, ScopeType: models.ScopeAll, Title: "Gost", AssignedBy: &n.ID}
	nuzno(t, m.racuni(b).AddDuty(&gost))
	nuzno(t, m.racuni(k).DeleteUser(n.ID))
	posalji(t, k, b)
	iskljucenBezUprave(t, b, n.ID, "nakon brisanja")
	if n := brojRedaka(t, b.db, `SELECT COUNT(*) FROM users WHERE id = ? AND is_active = 1`, osnovaKorisnik.String()); n != 1 {
		t.Error("isključen je i račun koji nitko nije brisao")
	}
}
