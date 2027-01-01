package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Stranica objekta prikazuje upozorenje kad je objekt upisan na dva računala
// (pod istom ili različitom oznakom), samo korisniku koji ga smije uređivati,
// a kad se provjera ne da pročitati prikazuje kratku poruku i zapisuje uzrok
// u dnevnik programa.
func TestStranicaObjektaPrikazujeSukob(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "objekt-sukob.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "ured")
	structRepo := repository.NewStructureRepository(baza, rec)
	structSvc := service.NewStructureService(structRepo)
	broker := service.NewSSEBroker()
	secSvc := service.NewSectionService(repository.NewSectionRepository(baza, rec), broker)
	stationSvc := service.NewStationService(repository.NewStationRepository(baza, rec), secSvc, broker)
	userRepo := repository.NewUserRepository(baza, rec)
	userSvc := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), broker)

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
	h := NewStructuresHandler(structSvc, stationSvc, secSvc, userSvc,
		tmpl("structures.html"), tmpl("structure_detail.html"), tmpl("structure_form.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /crpne-stanice/{id}", h.ShowStructure)
	mux.HandleFunc("GET /structures/{id}", h.ShowStructure)

	idA, idB := uuid.New(), uuid.New()
	st := &models.Structure{ID: idA, Code: "bp1-cs-kamen", Name: "CS Kamen", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1}
	if err := structRepo.CreateStructure(ctx, st); err != nil {
		t.Fatal(err)
	}
	// upis s drugog računala pod drugom oznakom i istom šifrom
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
		VALUES ('01a00000-0000-7000-8000-000000000099', 'structures', ?, 'teren', '{"id":"`+idB.String()+`","code":"bp1-cs-kamen","name":"CS Kamen teren"}', '2026-10-01 09:00:00')`,
		idB.String()); err != nil {
		t.Fatal(err)
	}

	otvori := func(admin bool) string {
		t.Helper()
		u := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: admin}
		r := httptest.NewRequest(http.MethodGet, "/crpne-stanice/"+idA.String(), nil)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: admin, User: *u})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		if w.Code != http.StatusOK {
			t.Fatalf("odgovor %d", w.Code)
		}
		return w.Body.String()
	}

	// urednik vidi upozorenje o paru s drugom oznakom i kako ga ugasiti
	html := otvori(true)
	if !strings.Contains(html, "pod drugom oznakom") || !strings.Contains(html, "teren") || !strings.Contains(html, "poruka nestaje kad ostane jedan") {
		t.Errorf("upozorenje za par objekata nedostaje u stranici")
	}
	// korisnik bez prava uređivanja ne vidi upozorenje
	if htmlBez := otvori(false); strings.Contains(htmlBez, "pod drugom oznakom") {
		t.Error("korisnik bez prava uređivanja ne smije vidjeti upozorenje")
	}

	// prikaz predloška i za više parova te za sukob iste oznake (2 i 3 računala)
	t1 := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	d := StructurePageData{
		CurrentUser: &models.User{FullName: "Ana Anić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Structure: st, CanEdit: true, Register: models.StructureRegisters[0],
		SukobNovogObjekta: &models.SukobNovogObjekta{StructureID: idA.String(), Code: st.Code, RazliciteOznake: true,
			Upisi: []models.UpisObjektaNaDrugom{{NodeID: "teren-1", Name: "CS 1", CreatedAt: t1}, {NodeID: "", Name: "CS 2", CreatedAt: t1}}},
	}
	if out := iscrtaj(t, "structure_detail.html", d); !strings.Contains(out, "na drugim računalima") || !strings.Contains(out, "drugo računalo") {
		t.Error("upozorenje za više parova ne prikazuje očekivani tekst")
	}
	d.SukobNovogObjekta = &models.SukobNovogObjekta{StructureID: idA.String(), Code: st.Code,
		Upisi: []models.UpisObjektaNaDrugom{{NodeID: "ured", Name: "CS Starija", CreatedAt: t1}, {NodeID: "teren", Name: "CS Novija", CreatedAt: t1.Add(time.Hour)}}}
	if out := iscrtaj(t, "structure_detail.html", d); !strings.Contains(out, "dva računala") || !strings.Contains(out, "Provjeri podatke i spremi objekt; poruka tada nestaje.") {
		t.Error("upozorenje za isti objekt s dva računala ne prikazuje očekivani tekst")
	}

	// kvar čitanja record_versions javlja poruku na stranici i piše u dnevnik programa
	dnevnik := hvatajDnevnik(t)
	if _, err := baza.Exec(`ALTER TABLE record_versions RENAME TO nema_knjige`); err != nil {
		t.Fatal(err)
	}
	htmlKvar := otvori(true)
	if !strings.Contains(htmlKvar, "Program trenutačno nije mogao provjeriti") {
		t.Error("greška provjere sukoba nije prikazana na stranici")
	}
	if !strings.Contains(dnevnik.String(), "provjera nezavisnih upisa") {
		t.Errorf("greška provjere sukoba nije zapisana u dnevnik programa: %q", dnevnik.String())
	}

	// nepoznat objekt daje 404, a stara adresa /structures/{id} preusmjerava
	w404 := httptest.NewRecorder()
	mux.ServeHTTP(w404, httptest.NewRequest(http.MethodGet, "/crpne-stanice/ne-postoji", nil))
	if w404.Code != http.StatusNotFound {
		t.Errorf("očekivan 404 za nepoznat objekt, dobiven %d", w404.Code)
	}
	w301 := httptest.NewRecorder()
	mux.ServeHTTP(w301, httptest.NewRequest(http.MethodGet, "/structures/"+idA.String(), nil))
	if w301.Code != http.StatusMovedPermanently {
		t.Errorf("očekivano preusmjeravanje sa stare adrese, dobiven %d", w301.Code)
	}
}
