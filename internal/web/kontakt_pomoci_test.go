package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolinaKontakta su rukovatelji koji dijele jedan kontakt za pomoć: Nazivi
// ga upisuju, a prijava i Pomoć ga pokazuju.
type okolinaKontakta struct {
	t        *testing.T
	uprava   *models.UserPermissions
	naziviH  *OrgHandler
	prijavaH *AuthHandler
	pomocH   *PomocHandler
}

func novaOkolinaKontakta(t *testing.T) *okolinaKontakta {
	t.Helper()
	prije := models.Terms()
	t.Cleanup(func() { models.SetTerms(prije) })
	b := novaOkolinaSastavljaca(t)
	o := &okolinaKontakta{t: t, uprava: &models.UserPermissions{IsGlobalAdmin: true}}
	org := service.NewOrgService(repository.NewOrgRepository(b.baza, ledger.New(b.baza, "test")), service.NewSSEBroker())
	o.naziviH = &OrgHandler{org: org, tmplTerms: predlozakStranice(t, "nazivi.html")}
	o.prijavaH = NewAuthHandler(nil, predlozakStranice(t, "login.html"))
	o.prijavaH.SetAdminContact(func() (string, string, string, bool) { return "Pero Perić", "098 765 4321", "", true })
	o.prijavaH.SetKontaktPomoci(func() models.KontaktPomoci { return models.Terms().Pomoc })
	o.pomocH = NewPomocHandler(predlozakStranice(t, "pomoc.html"))
	return o
}

func (o *okolinaKontakta) spremi(prava *models.UserPermissions, forma map[string]string) string {
	o.t.Helper()
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	for k, v := range forma {
		if err := mw.WriteField(k, v); err != nil {
			o.t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		o.t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/administracija/nazivi", &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return mustUnescape(odgovor(o.naziviH.HandleSaveTerms, r, adminIvic, prava).Header().Get("Location"))
}

func (o *okolinaKontakta) pomoc() string {
	return odgovor(o.pomocH.ShowPomoc, httptest.NewRequest(http.MethodGet, "/pomoc", nil), adminIvic, o.uprava).Body.String()
}

func (o *okolinaKontakta) prijava() string {
	w := httptest.NewRecorder()
	o.prijavaH.prikaziPrijavu(w, httptest.NewRequest(http.MethodGet, "/login", nil), http.StatusOK, "")
	return w.Body.String()
}

func (o *okolinaKontakta) sadrzi(gdje, html string, zeli ...string) {
	o.t.Helper()
	for _, z := range zeli {
		if !strings.Contains(html, z) {
			o.t.Errorf("%s: nema %q", gdje, z)
		}
	}
}

// Kontakt upisan u Nazivima vidi se na prijavi i u Pomoći umjesto
// administratora iz registra, a prazan ga vraća.
func TestKontaktPomociIzNaziva(t *testing.T) {
	o := novaOkolinaKontakta(t)
	if strings.Contains(o.pomoc(), "pomoc-kontakt") {
		t.Error("Pomoć bez izvora kontakta ipak ima redak")
	}
	o.pomocH.SetKontakt(o.prijavaH.supportNow)
	o.sadrzi("prijava iz registra", o.prijava(), "Početnu lozinku daje:", "Pero Perić", "administrator centra")
	o.sadrzi("Pomoć iz registra", o.pomoc(), "Pero Perić", `href="tel:&#43;385987654321"`)

	loc := o.spremi(o.uprava, map[string]string{"login_info": "Upiši svoje korisničko ime.",
		"pomoc_ime": " Ana Anić ", "pomoc_telefon": "031 000 222", "pomoc_eposta": "pomoc@primjer.test"})
	if !strings.Contains(loc, "success=") {
		t.Fatalf("spremanje: %s", loc)
	}
	o.sadrzi("prijava", o.prijava(), "Upiši svoje korisničko ime.", "Za početnu lozinku i pomoć javi se:", "Ana Anić",
		`href="tel:&#43;38531000222"`, "pomoc@primjer.test", "pomoć korisnicima")
	if strings.Contains(o.prijava(), "Pero Perić") {
		t.Error("uz upisani kontakt prijava pokazuje i administratora iz registra")
	}
	o.sadrzi("Pomoć", o.pomoc(), "Ana Anić", `href="mailto:pomoc@primjer.test"`)
	stranica := odgovor(o.naziviH.ShowTerms, httptest.NewRequest(http.MethodGet, "/administracija/nazivi", nil), adminIvic, o.uprava).Body.String()
	o.sadrzi("Nazivi", stranica, `value="Ana Anić"`, `value="031 000 222"`, `value="pomoc@primjer.test"`)

	if loc := o.spremi(o.uprava, nil); !strings.Contains(loc, "success=") {
		t.Errorf("pražnjenje: %s", loc)
	}
	o.sadrzi("prijava poslije pražnjenja", o.prijava(), "Pero Perić")
}

// Neispravan kontakt i osoba bez prava ne mijenjaju ništa spremljeno.
func TestKontaktPomociOdbijen(t *testing.T) {
	o := novaOkolinaKontakta(t)
	if loc := o.spremi(o.uprava, map[string]string{"org_name": "Primjer vode", "pomoc_ime": "Ana Anić", "pomoc_telefon": "031 000 222"}); !strings.Contains(loc, "success=") {
		t.Fatal(loc)
	}
	for opis, s := range map[string]struct {
		prava *models.UserPermissions
		forma map[string]string
		zeli  string
	}{
		"bez imena": {o.uprava, map[string]string{"org_name": "Drugo", "pomoc_telefon": "031 000 333"}, "upiši ime osobe ili službe"},
		"bez prava": {&models.UserPermissions{}, map[string]string{"org_name": "Drugo", "pomoc_ime": "Pero Perić", "pomoc_telefon": "031 000 333"}, "error="},
	} {
		if loc := o.spremi(s.prava, s.forma); !strings.Contains(loc, "error=") || !strings.Contains(loc, s.zeli) {
			t.Errorf("%s: %s", opis, loc)
		}
		n, err := o.naziviH.org.Terms(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if n.OrgName != "Primjer vode" || n.Pomoc != (models.KontaktPomoci{Ime: "Ana Anić", Telefon: "031 000 222"}) {
			t.Errorf("%s: spremljeno %q, %+v", opis, n.OrgName, n.Pomoc)
		}
	}
}

// Administracija upozorava samo kad nema ni upisanog kontakta ni
// administratora s kontaktom.
func TestAdministracijaZnaZaKontaktPomoci(t *testing.T) {
	o := novaOkolinaKontakta(t)
	h := &AdminHandler{users: novaOkolinaSastavljaca(t).users}
	if h.imaKontaktPomoci() {
		t.Error("registar bez administratora s kontaktom, a kontakt postoji")
	}
	if loc := o.spremi(o.uprava, map[string]string{"pomoc_ime": "Ana Anić", "pomoc_eposta": "ana@primjer.test"}); !strings.Contains(loc, "success=") {
		t.Fatal(loc)
	}
	if !h.imaKontaktPomoci() {
		t.Error("upisan kontakt nije prepoznat")
	}
}
