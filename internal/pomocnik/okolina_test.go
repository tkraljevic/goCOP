package pomocnik

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolina je baza čvora s izmišljenim sektorom P i dva branjena područja,
// pravi servisi vidljivosti modula i ustroja (isti kao web) i znanje
type okolina struct {
	baza   *sql.DB
	moduli *service.ModuleService
	ustroj *service.OrgService
	znanje *Znanje
}

func novaOkolina(t *testing.T) *okolina {
	t.Helper()
	dir := t.TempDir()
	baza, err := db.OpenDB(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P — izmišljeni', 'VGO P', 'COP Ravnica')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (91, 'P', 'Mali sliv Ravnica', 'VGI Ravnica'),
			(92, 'P', 'Mali sliv Brdo', 'VGI Brdo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	knjiga := ledger.New(baza, "cvor-p")
	z, err := PripremiZnanje(context.Background(), filepath.Join(dir, "sjemenke.db"), pomocIzmisljena, "0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = z.Zatvori() // probna baza; test je već odlučio
	})
	return &okolina{baza: baza, znanje: z,
		moduli: service.NewModuleService(repository.NewModuleRepository(baza, knjiga)),
		ustroj: service.NewOrgService(repository.NewOrgRepository(baza, knjiga), nil)}
}

// izmisljeni je djelatnik s jednom dužnošću; račun i ovlasti istog računa
func izmisljeni(ime string, duznosti ...models.Duty) Korisnik {
	u := models.User{ID: uuid.New(), Username: ime, FullName: "Ana Anić", PasswordHash: "tajni-sazetak",
		Email: "aanic@primjer.test", MobilePhone: "000-000", IsActive: true, OrgName: "VGI Ravnica", Duties: duznosti}
	p := &models.UserPermissions{User: u}
	return Korisnik{User: &p.User, Perms: p}
}

func tekstPtr(s string) *string { return &s }
func brojPtr(n int) *int        { return &n }

// vodocuvar dionice P.91.1
func vodocuvar() models.Duty {
	return models.Duty{ID: uuid.New(), Title: "Vodočuvar dionice P.91.1", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection,
		SectorID: tekstPtr("P"), AreaID: brojPtr(91), SectionCodes: "P.91.1", IsActive: true, IsPrimary: true}
}

// lazneVidljivosti vraćaju zadani skup ili grešku
type lazneVidljivosti struct {
	v   models.Visibility
	err error
}

func (l lazneVidljivosti) Visibility(context.Context, *models.User, *models.UserPermissions) (models.Visibility, error) {
	return l.v, l.err
}

// lazniZapis pamti pozive ili javlja grešku
type lazniZapis struct {
	pozivi []Poziv
	err    error
}

func (l *lazniZapis) Zapisi(_ context.Context, p Poziv) error {
	l.pozivi = append(l.pozivi, p)
	return l.err
}

var errIzmisljena = errors.New("izmišljena greška")

// alatModula je alat zadanog modula koji broji izvedbe
func alatModula(ime, modul string, izvedeno *int) Alat {
	return Alat{Ime: ime, Opis: "probni alat", Modul: modul, SamoCita: true, Ulaz: []byte(`{"type":"object"}`),
		Izvedi: func(_ context.Context, k Korisnik, _ json.RawMessage) (any, error) {
			*izvedeno++
			return k.User.Username, nil
		}}
}

// stalniSat je sat koji svakim čitanjem ide sekundu naprijed
func stalniSat() func() time.Time {
	t := time.Date(2026, 3, 10, 7, 30, 0, 0, time.UTC)
	return func() time.Time {
		t = t.Add(time.Second)
		return t
	}
}

// pomocIzmisljena je mali predložak Pomoći u obliku pravoga
const pomocIzmisljena = `{{define "content"}}
<h2 class="pomoc-ulaz-naslov">Česti zadaci</h2>
<h3>Početak</h3><p>kazalo tema, ne ide u znanje</p>
<section class="detail-section" id="sections">
  <h2>{{icon "file-text"}} Dionice</h2>
  <details class="pomoc-podnaslovi"><summary>U ovom poglavlju</summary>
    <nav><a href="#dionica-obrana">Proglašavanje obrane</a></nav></details>
  <p>Dionica je dio nasipa koji brani jedno područje.</p>
  <h3 id="dionica-obrana">Proglašavanje obrane</h3>
  <p>Stadij obrane na dionici proglašava rukovoditelj područja &amp; zamjenik.</p>
  <h3>Bez vlastitog sidra</h3>
  <p>Odlomak bez sidra vodi na poglavlje.</p>
  {{template "pomocPoglavljeNav" (list "" "" "Letve" "#stations")}}
</section>
<section class="detail-section" id="stations">
  <h2>Letve</h2>
  <h3 id="letva-prazna"></h3>
  <h3 id="letva-kota">Kota nule</h3>
  <p>Očitanje letve u centimetrima iznad kote nule.</p>
</section>
<section class="detail-section" id="pojmovi">
  <h3 id="pojam-dionica">Dionica</h3>
  <p>Dio nasipa.</p>
</section>
{{end}}`
