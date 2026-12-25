package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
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
// računalo s ključem je prije obnove odbije. Kad usklađivanje ne uspije, stranica to
// javi, a obnove nema.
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
		kvar(`CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`)
		if p := posalji("error"); !strings.Contains(p, "istekla privremena uprava nisu usklađeni") || !strings.Contains(p, "disk je pun") {
			t.Errorf("%s: %q", put, p)
		}
		if stanje, lozinka := i.stanje(t); stanje != repository.PravaCeka || lozinka != "prava" {
			t.Errorf("%s uz kvar: promjena %q, lozinka %q", put, stanje, lozinka)
		}
		kvar(`DROP TRIGGER kvar`)
		posalji("success")
		if stanje, lozinka := i.stanje(t); stanje != repository.PravaOdbijeno || lozinka != "prava" {
			t.Errorf("%s: promjena %q, lozinka %q; treba %q i prava", put, stanje, lozinka, repository.PravaOdbijeno)
		}
	}
}
