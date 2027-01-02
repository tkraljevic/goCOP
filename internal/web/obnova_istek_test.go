package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// istekUprave je računalo s ključem mreže na kojem je osobi istekla privremena
// uprava dok je nova lozinka s laptopa čekala odluku
type istekUprave struct {
	h     *DBMaintHandler
	baza  *sql.DB
	racun string
}

// istekUpraveZaWeb: na računu osobe čeka nova lozinka, a uprava joj istječe u rok
func istekUpraveZaWeb(t *testing.T, rok time.Time) istekUprave {
	t.Helper()
	ctx := context.Background()
	s, rec, baza := cvorZaUvoz(t, "cop-osijek")
	if err := s.CreateNetwork(ctx, "Probna mreža"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.PotpisiStanjePrava(ctx, baza, rec, s); err != nil {
		t.Fatal(err)
	}
	racuni := repository.NewUserRepository(baza, rec)
	racuni.PostaviPotpisMreze(s)
	u := models.User{ID: uuid.New(), Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "prava", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := racuni.CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	d := models.Duty{ID: uuid.New(), UserID: u.ID, Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll, IsActive: true, IsTemporary: true, ExpiresAt: &rok}
	if err := racuni.AddDuty(&d); err != nil {
		t.Fatal(err)
	}
	u.PasswordHash = "s-laptopa"
	v := []ledger.Version{verzijaRacunaZaWeb(t, u)}
	if _, err := rec.Apply(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, baza, rec, v); err != nil {
		t.Fatal(err)
	}
	i := istekUprave{h: &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: s}, baza: baza, racun: u.ID.String()}
	if stanje, lozinka := i.stanje(t); stanje != repository.PravaCeka || lozinka != "prava" {
		t.Fatalf("prije isteka: promjena %q, lozinka %q", stanje, lozinka)
	}
	return i
}

// stanje je što je s promjenom lozinke i koja lozinka vrijedi
func (i istekUprave) stanje(t *testing.T) (promjena, lozinka string) {
	t.Helper()
	if err := i.baza.QueryRow(`SELECT COALESCE((SELECT stanje FROM prava_na_potvrdi WHERE entity = ? AND entity_id = u.id), ''), password_hash
		FROM users u WHERE id = ?`, repository.EntityUsers, i.racun).Scan(&promjena, &lozinka); err != nil {
		t.Fatal(err)
	}
	return promjena, lozinka
}

// Obnova zapisa i čišćenje knjige na stranici Održavanje baze ne provode promjenu
// koja je čekala odluku na računu kojem je u međuvremenu istekla privremena uprava:
// računalo s ključem je prije obnove odbije. Račun koji se ne da uskladiti obnova
// preskoči, a stranica ga navede. Kad zapne sama baza, obnove nema.
func TestObnovaNakonIstekaUpraveNePropustaPromjenu(t *testing.T) {
	rok := time.Now().Add(1500 * time.Millisecond)
	putovi := map[string]func(h *DBMaintHandler) http.HandlerFunc{
		"obnova zapisa":   func(h *DBMaintHandler) http.HandlerFunc { return h.HandleReplay },
		"čišćenje knjige": func(h *DBMaintHandler) http.HandlerFunc { return h.HandleOcistiKnjigu },
	}
	racunala := map[string]istekUprave{}
	for put := range putovi {
		racunala[put] = istekUpraveZaWeb(t, rok)
	}
	time.Sleep(time.Until(rok.Add(10 * time.Millisecond)))
	for put, radnja := range putovi {
		i := racunala[put]
		posalji := func(vrsta string) string {
			t.Helper()
			w := httptest.NewRecorder()
			radnja(i.h)(w, zahtjevPostavki(http.MethodPost, "/administracija/baza", nil, kaoAdmin))
			_, upit := preusmjerenje(t, w)
			if upit.Get(vrsta) == "" {
				t.Errorf("%s: nema poruke %q: %v", put, vrsta, upit)
			}
			return upit.Get(vrsta)
		}
		kvar := func(upit string) {
			t.Helper()
			if _, err := i.baza.Exec(upit); err != nil {
				t.Fatal(err)
			}
		}
		obnovljen := func(treba bool) {
			t.Helper()
			var ima bool
			if err := i.baza.QueryRow(`SELECT EXISTS (SELECT 1 FROM sluzbe WHERE naziv = 'iz povijesti')`).Scan(&ima); err != nil || ima != treba {
				t.Errorf("%s: služba iz povijesti je vraćena %v, %v; treba %v", put, ima, err, treba)
			}
		}
		sluzba := models.Sluzba{ID: uuid.NewString(), CountyID: 14, Vrsta: "112", Naziv: "iz povijesti"}
		if _, err := i.h.rec.Record(t.Context(), i.baza, repository.EntitySluzbe, sluzba.ID, sluzba); err != nil {
			t.Fatal(err)
		}
		kvar(`ALTER TABLE prava_na_potvrdi RENAME TO sklonjeno`)
		if p := posalji("error"); !strings.Contains(p, "u dnevniku programa") || strings.Contains(p, "no such table") {
			t.Errorf("%s: %q", put, p)
		}
		obnovljen(false)
		kvar(`ALTER TABLE sklonjeno RENAME TO prava_na_potvrdi`)
		kvar(`CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`)
		if p := posalji("error"); !strings.HasSuffix(p, " Račun Ana Anić (ana.anic) nije se dao uskladiti, pa nije obnovljen. "+
			"Odluči o promjeni na stranici Stanje razmjene, a ako ni to ne prođe, razlog je u dnevniku programa.") {
			t.Errorf("%s: %q", put, p)
		}
		if stanje, lozinka := i.stanje(t); stanje != repository.PravaCeka || lozinka != "prava" {
			t.Errorf("%s uz kvar: promjena %q, lozinka %q", put, stanje, lozinka)
		}
		obnovljen(true)
		kvar(`DROP TRIGGER kvar`)
		posalji("success")
		if stanje, lozinka := i.stanje(t); stanje != repository.PravaOdbijeno || lozinka != "prava" {
			t.Errorf("%s: promjena %q, lozinka %q; treba %q i prava", put, stanje, lozinka, repository.PravaOdbijeno)
		}
	}
}

// Zapis kojem je obrisana neispravna verzija, a usklađivanje računa stalo je zbog kvara
// baze, vrati se na stanje iz knjige sa sljedećom primjenom
func TestObnovaNakonBrisanjaCekaPrimjenu(t *testing.T) {
	ctx := context.Background()
	rok := time.Now().Add(1500 * time.Millisecond)
	i := istekUpraveZaWeb(t, rok)
	zapis := uuid.NewString()
	verzija := func(oznaka, naziv string) ledger.Version {
		return ledger.Version{VersionID: oznaka, Entity: repository.EntitySluzbe, EntityID: zapis, NodeID: "laptop-baranja", CreatedAt: time.Now(),
			SchemaVersion: ledger.SchemaVersion, Payload: []byte(`{"id":"` + zapis + `","county_id":14,"vrsta":"112","naziv":"` + naziv + `"}`)}
	}
	primi := func(v ...ledger.Version) {
		t.Helper()
		if _, err := i.h.rec.Apply(ctx, v); err != nil {
			t.Fatal(err)
		}
		if err := repository.ApplyVersions(ctx, i.baza, i.h.rec, v); err != nil {
			t.Fatal(err)
		}
	}
	naziv := func() (n string) {
		t.Helper()
		if err := i.baza.QueryRow(`SELECT naziv FROM sluzbe WHERE id = ?`, zapis).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	primi(verzija(uuid.Must(uuid.NewV7()).String(), "ispravan"))
	primi(verzija("0fffffff-ffff-7000-8000-000000000001", "iz budućnosti"))
	if n := naziv(); n != "iz budućnosti" {
		t.Fatalf("prije brisanja: %q", n)
	}
	time.Sleep(time.Until(rok.Add(10 * time.Millisecond)))
	if _, err := i.baza.Exec(`ALTER TABLE prava_na_potvrdi RENAME TO sklonjeno`); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	i.h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza", url.Values{"sat": {"tocan"}}, kaoAdmin))
	if _, upit := preusmjerenje(t, w); !strings.Contains(upit.Get("error"), "Obrisana je 1") {
		t.Errorf("poruka: %v", upit)
	}
	if _, err := i.baza.Exec(`ALTER TABLE sklonjeno RENAME TO prava_na_potvrdi`); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, i.baza, i.h.rec, nil); err != nil {
		t.Fatal(err)
	}
	if n := naziv(); n != "ispravan" {
		t.Errorf("nakon sljedeće primjene: %q", n)
	}
}

// Bez razmjene nema ni ključa mreže, pa se nema što uskladiti.
func TestUskladiIstekleBezRazmjene(t *testing.T) {
	if err := NewDBMaintHandler(nil, nil, nil, nil, nil).uskladiIstekle(t.Context()); err != nil {
		t.Errorf("računalo bez razmjene: %v", err)
	}
}

// Poruka navodi sve preskočene račune
func TestUzPreskocene(t *testing.T) {
	for _, x := range []struct {
		racuni        []string
		vrsta, poruka string
	}{
		{nil, "success", "Obnovljeno."},
		{[]string{"Ana Anić (ana.anic)"}, "error", "Obnovljeno. Račun Ana Anić (ana.anic) nije se dao uskladiti, pa nije obnovljen. " +
			"Odluči o promjeni na stranici Stanje razmjene, a ako ni to ne prođe, razlog je u dnevniku programa."},
		{[]string{"Ana Anić (ana.anic)", "Iva Ivić (iva.ivic)"}, "error",
			"Obnovljeno. Računi Ana Anić (ana.anic), Iva Ivić (iva.ivic) nisu se dali uskladiti, pa nisu obnovljeni. " +
				"Odluči o promjenama na stranici Stanje razmjene, a ako ni to ne prođe, razlog je u dnevniku programa."},
	} {
		if vrsta, poruka := uzPreskocene("success", "Obnovljeno.", x.racuni); vrsta != x.vrsta || poruka != x.poruka {
			t.Errorf("%v: %s %q", x.racuni, vrsta, poruka)
		}
	}
}
