package web

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Obrazac novog računa pri istom imenu i prezimenu ne otvara račun nego vraća
// obrazac s upisanim podacima (bez lozinke), korisničkim imenom postojećeg
// računa i kvačicom „To je druga osoba”; s kvačicom otvara račun.
func TestNoviRacunIstoImeVracaObrazacIKvacicu(t *testing.T) {
	o := novaOkolinaIzvana(t)
	o.mux.HandleFunc("POST /users/create", o.usersH.HandleCreateUser)

	admin := o.racun("uprava", "upravina-lozinka", "uprava@voda.hr", true)
	postojeci := o.racun("mhorvat", "prva-lozinka-1", "mhorvat@voda.hr", false)
	postojeci.FullName = "Marko Horvat"
	postojeci.IsActive = false
	if err := o.repo.UpdateUser(postojeci); err != nil {
		t.Fatal(err)
	}

	forma := func(drugaOsoba bool) url.Values {
		v := url.Values{
			"username":             {"mhorvat2"},
			"password":             {"TajnaLozinka999!"},
			"full_name":            {"  MARKO   HORVAT "},
			"title":                {"dipl. ing."},
			"org_type":             {string(models.OrgPravnaOsoba)},
			"org_name":             {"Bistra d.o.o."},
			"phone":                {"031-111-222"},
			"mobile_phone":         {"099-111-2222"},
			"short_phone":          {"1111"},
			"short_mobile":         {"2222"},
			"email":                {"mhorvat2@bistra.hr"},
			"pin_adresa_potvrdena": {"1"},
			"duty_title":           {"Rukovoditelj dionice"},
			"role":                 {string(models.RoleWaterGuard)},
			"sector_id":            {"B"},
			"area_id":              {"5"},
			"section_codes":        {"B.5.1"},
			"is_global_admin":      {"1"},
		}
		if drugaOsoba {
			v.Set("druga_osoba", "1")
		}
		return v
	}
	for _, q := range []string{
		`INSERT OR IGNORE INTO sectors (id, name, vgo_name, center_cop, level, vgo_phone) VALUES ('B', 'Sektor B', 'VGO B', 'COP B', 2, '')`,
		`INSERT OR IGNORE INTO areas (id, sector_id, name, vgi_name, subcenter, direct_to_sector, latitude, longitude, vgi_phone) VALUES (5, 'B', 'BP 5', 'VGI 5', '', 0, 45.5, 18.6, '')`,
		`INSERT OR IGNORE INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.5.1', 5, 'B', 'Dionica', datetime('now'), datetime('now'))`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Bez kvačice: 422, račun nije otvoren, svi upisani podaci osim lozinke vraćeni.
	w := o.posalji(zahtjevIzvana{stvarni: admin}, http.MethodPost, "/users/create", forma(false))
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, očekivano 422 (Location=%q)", w.Code, w.Header().Get("Location"))
	}
	if u, err := o.repo.GetUserByUsername("mhorvat2"); err != nil || u != nil {
		t.Fatalf("račun ne smije biti otvoren bez kvačice: %v %v", u, err)
	}
	html := w.Body.String()
	for _, mora := range []string{
		`value="mhorvat2"`,
		`value="  MARKO   HORVAT "`,
		`value="dipl. ing."`,
		`value="Bistra d.o.o."`,
		`value="031-111-222"`,
		`value="099-111-2222"`,
		`value="1111"`,
		`value="2222"`,
		`value="mhorvat2@bistra.hr"`,
		`value="Rukovoditelj dionice"`,
		`value="WATER_GUARD" selected`,
		`value="B" selected`,
		`value="5" data-sector="B" selected`,
		`value="B.5.1"`,
		`id="is_global_admin" name="is_global_admin" value="1" checked`,
		`id="pin_adresa_potvrdena" name="pin_adresa_potvrdena" value="1" checked`,
		`<code>mhorvat</code>, isključen`,
		`name="druga_osoba" value="1"`,
		`To je druga osoba`,
	} {
		if !strings.Contains(html, mora) {
			t.Errorf("vraćeni obrazac nema %q", mora)
		}
	}
	if strings.Contains(html, "TajnaLozinka999!") {
		t.Error("lozinka se ne smije vratiti u obrazac")
	}

	// 2. S kvačicom „To je druga osoba”: račun se otvara i preusmjerava na stranicu djelatnika.
	w2 := o.posalji(zahtjevIzvana{stvarni: admin}, http.MethodPost, "/users/create", forma(true))
	if w2.Code != http.StatusSeeOther || !strings.HasPrefix(w2.Header().Get("Location"), "/users/") || strings.Contains(w2.Header().Get("Location"), "error=") {
		t.Fatalf("otvaranje s kvačicom: %d Location=%q", w2.Code, w2.Header().Get("Location"))
	}
	if u, err := o.repo.GetUserByUsername("mhorvat2"); err != nil || u == nil {
		t.Fatalf("račun nije otvoren s kvačicom: %v", err)
	}

	// 3. Osoba bez ovlasti otvaranja računa ne smije vidjeti postojeće korisničko ime.
	obican := o.racun("obican", "obicna-lozinka-1", "obican@voda.hr", false)
	w3 := o.posalji(zahtjevIzvana{stvarni: obican}, http.MethodPost, "/users/create", forma(false))
	if strings.Contains(w3.Body.String(), "mhorvat") || strings.Contains(w3.Header().Get("Location"), "mhorvat") {
		t.Errorf("korisnik bez ovlasti ne smije vidjeti postojeći račun: code=%d loc=%q", w3.Code, w3.Header().Get("Location"))
	}

	// 4. Zahtjev s kontekstom bez modula Djelatnici odbija se sa 403 bez otkrivanja računa.
	req := httptest.NewRequest(http.MethodPost, "/users/create", strings.NewReader(forma(false).Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(req.Context(), contextKeyUser, admin)
	ctx = context.WithValue(ctx, contextKeyPerms, models.NewUserPermissions(*admin))
	ctx = context.WithValue(ctx, contextKeyModules, models.Visibility{models.ModuleReadings: true})
	w4 := httptest.NewRecorder()
	o.usersH.HandleCreateUser(w4, req.WithContext(ctx))
	if w4.Code != http.StatusForbidden || strings.Contains(w4.Body.String(), "mhorvat") {
		t.Errorf("bez modula Djelatnici očekujem 403 bez imena: %d %q", w4.Code, w4.Body.String())
	}

	// 5. Kvar predloška pri iscrtavanju vraćenog obrasca ne ruši poslužitelj.
	o.usersH.tmplForm = template.Must(template.New("user_form.html").Parse(`{{.NepostojecePolje}}`))
	w5 := o.posalji(zahtjevIzvana{stvarni: admin}, http.MethodPost, "/users/create", url.Values{
		"username": {"mhorvat3"}, "password": {"TajnaLozinka999!"}, "full_name": {"Marko Horvat"},
		"org_type": {string(models.OrgHrvatskeVode)},
	})
	if w5.Code != http.StatusUnprocessableEntity {
		t.Errorf("kvar predloška: status %d", w5.Code)
	}

	// 6. Neispravno tijelo zahtjeva preusmjerava s greškom.
	reqBad := httptest.NewRequest(http.MethodPost, "/users/create", strings.NewReader("%zz"))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w6 := httptest.NewRecorder()
	o.usersH.HandleCreateUser(w6, reqBad)
	if w6.Code != http.StatusSeeOther || !strings.Contains(w6.Header().Get("Location"), "Neispravan") {
		t.Errorf("neispravan zahtjev: %d %q", w6.Code, w6.Header().Get("Location"))
	}
}
