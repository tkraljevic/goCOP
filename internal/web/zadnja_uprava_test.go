package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

const nitkoDrugi = "nitko drugi nema trajna prava globalnog administratora. Najprije ih dodijeli još nekome."

// okolinaUprave je okolina u kojoj stalna prava globalnog administratora ima samo Ana,
// oznakom na računu. Osobe su izmišljene.
func okolinaUprave(t *testing.T) (*okolinaIzvana, *models.User) {
	t.Helper()
	o := novaOkolinaIzvana(t)
	o.mux.HandleFunc("POST /users/duty/revoke", o.usersH.HandleRevokeDuty)
	o.mux.HandleFunc("POST /users/delete", o.usersH.HandleDeleteUser)
	if _, err := o.baza.Exec(`UPDATE users SET is_global_admin = 0`); err != nil {
		t.Fatal(err)
	}
	return o, racunUprave(t, o, "ana", "Ana Anić", true, nil)
}

// racunUprave otvara račun, po želji s dužnošću globalnog administratora do zadanog dana
func racunUprave(t *testing.T, o *okolinaIzvana, ime, puno string, oznaka bool, rok *time.Time) *models.User {
	t.Helper()
	u := &models.User{Username: ime, FullName: puno, PasswordHash: "x", Email: ime + "@voda.hr", IsActive: true, IsGlobalAdmin: oznaka, OrgType: models.OrgHrvatskeVode}
	var d *models.Duty
	if rok != nil {
		d = &models.Duty{Title: "Zamjena", Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll, IsTemporary: true, Rok: rok, ExpiresAt: rok}
	}
	if err := o.repo.CreateUser(u, d); err != nil {
		t.Fatal(err)
	}
	return u
}

func obrazacRacuna(u *models.User, oznaka, ukljucen string) url.Values {
	return url.Values{"id": {u.ID.String()}, "username": {u.Username}, "full_name": {u.FullName}, "email": {u.Email},
		"org_type": {string(u.OrgType)}, "is_active": {ukljucen}, "is_global_admin": {oznaka}}
}

// Vlastiti račun nitko ne isključuje, ni kad ima drugih administratora. Vlastita oznaka
// ne skida se kad stalna prava nema nitko drugi, a skida se kad ih ima.
func TestVlastitiRacunGlobalnogAdministratora(t *testing.T) {
	o, ana := okolinaUprave(t)
	posalji := func(oznaka, ukljucen string) string {
		t.Helper()
		return greskaPreusmjerenja(t, posaljiKaoUprava(o, ana, http.MethodPost, "/users/update", obrazacRacuna(ana, oznaka, ukljucen)))
	}
	stanje := func() (bool, bool) {
		t.Helper()
		u, err := o.repo.GetUserByID(ana.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u.IsGlobalAdmin, u.IsActive
	}
	if g := posalji("0", "1"); g != "Oznaka nije skinuta: "+nitkoDrugi {
		t.Errorf("skidanje jedine oznake: %q", g)
	}
	racunUprave(t, o, "iva", "Iva Ivić", true, nil)
	if g := posalji("1", "0"); g != "Svoj račun ne možeš ni uključiti ni isključiti." {
		t.Errorf("isključenje vlastitog računa: %q", g)
	}
	if oznaka, ukljucen := stanje(); !oznaka || !ukljucen {
		t.Errorf("odbijena izmjena je upisana: oznaka %v, uključen %v", oznaka, ukljucen)
	}
	if g := posalji("0", "1"); g != "" {
		t.Errorf("skidanje oznake kad je ima još netko: %q", g)
	}
	if oznaka, _ := stanje(); oznaka {
		t.Error("oznaka nije skinuta")
	}
}

// Račun koji se nikad nije prijavio: privremena uprava ne briše račun stalne, ni kad
// stalnih ima više, a stalna ga smije. Obična dužnost i dalje se opoziva.
func TestBrisanjeRacunaStalneUprave(t *testing.T) {
	o, ana := okolinaUprave(t)
	sutra := time.Now().Add(24 * time.Hour)
	iva := racunUprave(t, o, "iva", "Iva Ivić", true, nil)
	pero := racunUprave(t, o, "pero", "Pero Perić", false, &sutra)
	obrisi := func(tko, koga *models.User) string {
		t.Helper()
		return greskaPreusmjerenja(t, posaljiKaoUprava(o, tko, http.MethodPost, "/users/delete", url.Values{"user_id": {koga.ID.String()}}))
	}
	if g := obrisi(pero, iva); !strings.Contains(g, "briše samo stalna uprava organizacije") {
		t.Errorf("privremena uprava briše stalnu: %q", g)
	}
	if u, err := o.repo.GetUserByID(iva.ID); err != nil || u == nil {
		t.Fatalf("račun je obrisan: %v", err)
	}
	if g := obrisi(ana, iva); g != "" {
		t.Errorf("stalna uprava briše račun: %q", g)
	}
	if u, err := o.repo.GetUserByID(iva.ID); err == nil && u != nil {
		t.Error("račun nije obrisan")
	}
}

// Jedina stalna dužnost uprave ne opoziva se, a poruka kaže što učiniti
func TestOpozivZadnjeDuznostiUprave(t *testing.T) {
	o, ana := okolinaUprave(t)
	d := models.Duty{UserID: ana.ID, Title: "Globalni administrator", Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll}
	if err := o.repo.AddDuty(&d); err != nil {
		t.Fatal(err)
	}
	opozovi := func() string {
		t.Helper()
		return greskaPreusmjerenja(t, posaljiKaoUprava(o, ana, http.MethodPost, "/users/duty/revoke",
			url.Values{"duty_id": {d.ID.String()}, "user_id": {ana.ID.String()}}))
	}
	if g := greskaPreusmjerenja(t, posaljiKaoUprava(o, ana, http.MethodPost, "/users/update", obrazacRacuna(ana, "0", "1"))); g != "" {
		t.Errorf("oznaka uz vlastitu stalnu dužnost uprave: %q", g)
	}
	if g := opozovi(); g != "Dužnost nije opozvana: "+nitkoDrugi {
		t.Errorf("opoziv zadnje uprave: %q", g)
	}
	racunUprave(t, o, "iva", "Iva Ivić", true, nil)
	if g := opozovi(); g != "" {
		t.Errorf("opoziv kad stalna prava ima još netko: %q", g)
	}
}
