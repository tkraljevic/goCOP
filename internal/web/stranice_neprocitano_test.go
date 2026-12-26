package web

import (
	"context"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad se prijave s terena, branjena područja, općine, naselja ili službe ne
// daju pročitati, stranica to kaže i poziva da se pokuša ponovno, umjesto da
// pokaže prazan popis. Ostatak stranice se i dalje prikaže. Podaci su izmišljeni.
func TestCetiriStraniceKazuStoNijeProcitano(t *testing.T) {
	t.Run("prijave", func(t *testing.T) {
		o := novaOkolinaDnevnika(t)
		prijave := service.NewPrijavaService(o.prijaveOkoline(t), o.users, o.vod, "ured")
		h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH,
			o.tmpl("prijave.html"), o.tmpl("prijava_form.html"), o.tmpl("prijava.html"))
		o.mux.HandleFunc("GET /prijave", h.ShowPopis)

		const (
			poruka = "Prijave s terena trenutačno se ne daju pročitati. Pokušaj ponovno."
			prazno = "Još nemaš prijava."
			izbor  = "Nema prijava za odabrani izbor."
		)
		ocekuj(t, "prijave prazno", o.stranica(t, o.vodocuvar, "/prijave"), []string{prazno}, []string{poruka})
		o.preimenuj(t, "prijave")
		s := o.stranica(t, o.vodocuvar, "/prijave")
		ocekuj(t, "prijave nepročitane", s, []string{"Prijave i obavijesti s terena", poruka}, []string{prazno, izbor, "no such table"})
	})

	t.Run("organizacija", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "org-neprocitano.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('P', 'Sektor P — Primjerica', 'VGO Primjerica', 'COP Primjerica', 2)`); err != nil {
			t.Fatal(err)
		}
		rec := ledger.New(baza, "test")
		org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
		templatesFS, err := fs.Sub(webassets.Files, "templates")
		if err != nil {
			t.Fatal(err)
		}
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("organizacija.html")...)
		if err != nil {
			t.Fatal(err)
		}
		h := NewOrgHandler(org, tp, nil, nil, nil, nil, nil, nil)
		u := &models.User{ID: uuid.New(), FullName: "Iva Ivić"}
		perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
		zovi := func() string {
			r := httptest.NewRequest(http.MethodGet, "/organizacija", nil)
			r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
			w := httptest.NewRecorder()
			h.ShowOrganization(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("organizacija: %d", w.Code)
			}
			return w.Body.String()
		}
		const (
			poruka = "Branjena područja trenutačno se ne daju pročitati. Pokušaj ponovno."
			prazno = "Još bez ijednog:"
		)
		ocekuj(t, "organizacija prazna područja", zovi(), []string{"Primjerica", prazno}, []string{poruka})
		if _, err := baza.Exec(`ALTER TABLE areas RENAME TO areas_nema`); err != nil {
			t.Fatal(err)
		}
		ocekuj(t, "organizacija nepročitana područja", zovi(), []string{"Primjerica", poruka}, []string{prazno, "no such table"})
	})

	t.Run("zupanija i opcina", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ter-neprocitano.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		for _, q := range []string{
			`INSERT INTO counties (id, code, name, seat) VALUES (91, 'PR', 'Primjerska županija', 'Primjerovo')`,
			`INSERT INTO municipalities (id, county_id, name, type) VALUES (901, 91, 'Probnik', 'OPCINA')`,
		} {
			if _, err := baza.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		rec := ledger.New(baza, "test")
		sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
		ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)
		templatesFS, err := fs.Sub(webassets.Files, "templates")
		if err != nil {
			t.Fatal(err)
		}
		tmpl := func(stranica string) *template.Template {
			t.Helper()
			tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
			if err != nil {
				t.Fatal(err)
			}
			return tp
		}
		h := NewTerritoriesHandler(ter, tmpl("territories.html"))
		h.SetPageTemplates(tmpl("county_form.html"), tmpl("municipality_form.html"), tmpl("municipality_detail.html"))
		h.SetCountyTemplate(tmpl("county_detail.html"))
		mux := http.NewServeMux()
		mux.HandleFunc("GET /territories/counties/{id}", h.ShowCounty)
		mux.HandleFunc("GET /territories/municipalities/{id}", h.ShowMunicipality)
		u := &models.User{ID: uuid.New(), FullName: "Iva Ivić"}
		perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
		zovi := func(putanja string) string {
			r := httptest.NewRequest(http.MethodGet, putanja, nil)
			r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d", putanja, w.Code)
			}
			return w.Body.String()
		}

		const (
			pSluzbeZup = "Službe za obranu trenutačno se ne daju pročitati. Pokušaj ponovno."
			pOpcine    = "Gradovi i općine trenutačno se ne daju pročitati. Pokušaj ponovno."
			pNaselja   = "Naselja se trenutačno ne daju pročitati. Pokušaj ponovno."
			pSluzbeOpc = "Službe županije trenutačno se ne daju pročitati. Pokušaj ponovno."
		)
		// Normalno stanje
		ocekuj(t, "županija normalno", zovi("/territories/counties/91"),
			[]string{"Primjerska županija", "Još nije upisana nijedna služba.", "Probnik"}, []string{pSluzbeZup, pOpcine})
		ocekuj(t, "općina normalno", zovi("/territories/municipalities/901"),
			[]string{"Općina Probnik", "Nema upisanih naselja.", "Za ovu županiju nije upisana nijedna služba."}, []string{pNaselja, pSluzbeOpc})

		// Nepostojeća općina vraća 404
		rNema := httptest.NewRequest(http.MethodGet, "/territories/municipalities/999999", nil)
		rNema = rNema.WithContext(context.WithValue(context.WithValue(rNema.Context(), contextKeyUser, u), contextKeyPerms, perms))
		wNema := httptest.NewRecorder()
		mux.ServeHTTP(wNema, rNema)
		if wNema.Code != http.StatusNotFound {
			t.Errorf("nepostojeća općina: %d, želim 404", wNema.Code)
		}

		// Službe nedostupne
		if _, err := baza.Exec(`ALTER TABLE sluzbe RENAME TO sluzbe_nema`); err != nil {
			t.Fatal(err)
		}
		ocekuj(t, "županija bez službi", zovi("/territories/counties/91"),
			[]string{"Primjerska županija", pSluzbeZup, "Probnik"}, []string{"Još nije upisana nijedna služba.", "no such table"})
		ocekuj(t, "općina bez službi", zovi("/territories/municipalities/901"),
			[]string{"Općina Probnik", pSluzbeOpc, "Nema upisanih naselja."}, []string{"Za ovu županiju nije upisana nijedna služba.", "no such table"})
		if _, err := baza.Exec(`ALTER TABLE sluzbe_nema RENAME TO sluzbe`); err != nil {
			t.Fatal(err)
		}

		// Naselja nedostupna
		if _, err := baza.Exec(`ALTER TABLE settlements RENAME TO settlements_nema`); err != nil {
			t.Fatal(err)
		}
		ocekuj(t, "općina bez naselja", zovi("/territories/municipalities/901"),
			[]string{"Općina Probnik", pNaselja, "Za ovu županiju nije upisana nijedna služba."}, []string{"Nema upisanih naselja.", "no such table"})
		if _, err := baza.Exec(`ALTER TABLE settlements_nema RENAME TO settlements`); err != nil {
			t.Fatal(err)
		}

		// Općine nedostupne na kartici županije
		if _, err := baza.Exec(`ALTER TABLE municipalities RENAME TO municipalities_nema`); err != nil {
			t.Fatal(err)
		}
		ocekuj(t, "županija bez općina", zovi("/territories/counties/91"),
			[]string{"Primjerska županija", pOpcine}, []string{"Još nema upisanih gradova ni općina.", "no such table"})
	})

	t.Run("pomocne funkcije", func(t *testing.T) {
		msg := "Ranija poruka."
		if zabiljeziNeprocitano(&msg, "proba", "Nova poruka.", nil) || msg != "Ranija poruka." {
			t.Errorf("bez greške: %q", msg)
		}
		if !zabiljeziNeprocitano(&msg, "proba", "Nova poruka.", errors.New("kvar")) || msg != "Ranija poruka. Nova poruka." {
			t.Errorf("prva greška: %q", msg)
		}
		if !zabiljeziNeprocitano(&msg, "proba", "Nova poruka.", errors.New("kvar")) || msg != "Ranija poruka. Nova poruka." {
			t.Errorf("ponovljena greška: %q", msg)
		}
		got := sluzbeZaOpcinu([]models.Sluzba{
			{ID: "1", MunicipalityID: 0},
			{ID: "2", MunicipalityID: 901},
			{ID: "3", MunicipalityID: 902},
		}, 901)
		if len(got) != 2 || got[0].ID != "1" || got[1].ID != "2" {
			t.Errorf("sluzbeZaOpcinu: %+v", got)
		}
	})
}
