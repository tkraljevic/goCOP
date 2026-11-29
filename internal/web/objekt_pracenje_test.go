package web

import (
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"

	"github.com/google/uuid"
)

// Sektori i područja koji objekt prate uz matično područje (Odluke
// (29. 11. 2026.), 3): obrazac objekta ih nosi kvačicama kao obrazac
// letve, kartica ih pokazuje nazivima. Izmišljeni sektori P i Q.

func TestPracenjeObjektaIzObrasca(t *testing.T) {
	staro := &models.Structure{PrateSektori: []string{"E"}, PratePodrucja: []int{2}}
	st := &models.Structure{}
	pracenjeObjektaIzObrasca(url.Values{"prate_obrazac": {"1"}, "prate_sektor": {"P"}, "prate_podrucje": {"3"}}, st, staro)
	if !reflect.DeepEqual(st.PrateSektori, []string{"P"}) || !reflect.DeepEqual(st.PratePodrucja, []int{3}) {
		t.Errorf("kvačice obrasca: %v %v", st.PrateSektori, st.PratePodrucja)
	}
	// obrazac bez polja praćenja zadržava ono što je objekt imao
	st = &models.Structure{}
	pracenjeObjektaIzObrasca(url.Values{"name": {"CS Proba"}}, st, staro)
	if !reflect.DeepEqual(st.PrateSektori, []string{"E"}) || !reflect.DeepEqual(st.PratePodrucja, []int{2}) {
		t.Errorf("obrazac bez praćenja: %v %v", st.PrateSektori, st.PratePodrucja)
	}
	// novi objekt bez polja praćenja nema praćenja
	st = &models.Structure{}
	pracenjeObjektaIzObrasca(url.Values{}, st, nil)
	if st.ImaPracenje() {
		t.Errorf("novi objekt: %v %v", st.PrateSektori, st.PratePodrucja)
	}
}

func TestPracenjeObjektaNaKartici(t *testing.T) {
	st := &models.Structure{PrateSektori: []string{"Q"}, PratePodrucja: []int{3}}
	if got := (&StructuresHandler{}).pracenjeObjekta(st); got != nil {
		t.Errorf("bez registra korisnika: %q", got)
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "objekt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP'), ('Q', 'Sektor Q', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI'), (3, 'Q', 'Mali sliv Drugdje', 'VGI')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	h := &StructuresHandler{userService: service.NewUserService(repository.NewUserRepository(baza, ledger.New(baza, "test")), nil, service.NewSSEBroker())}
	if got := h.pracenjeObjekta(st); !reflect.DeepEqual(got, []string{"Sektor Q", "BP 3 Mali sliv Drugdje"}) {
		t.Errorf("nazivi praćenja: %q", got)
	}
	if got := h.pracenjeObjekta(&models.Structure{}); got != nil {
		t.Errorf("objekt bez praćenja: %q", got)
	}
}

func TestPracenjeNaObrascuIKarticiObjekta(t *testing.T) {
	st := &models.Structure{ID: uuid.New(), Name: "Ustava Proba", Code: "ustava-proba", Kind: models.StructureKindSluice,
		SectorID: "P", AreaID: 1, PratePodrucja: []int{3}}
	izbor := izborPracenja([]models.Sector{{ID: "P", Name: "Sektor P"}, {ID: "Q", Name: "Sektor Q"}},
		[]models.Area{{ID: 1, SectorID: "P", Name: "Mali sliv Primjerica"}, {ID: 3, SectorID: "Q", Name: "Mali sliv Drugdje"}})
	data := StructurePageData{CurrentUser: &models.User{FullName: "Ivo Ivić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Structure: st, IsEdit: true, CanEdit: true, Kinds: models.StructureKinds, IzborPracenja: izbor}
	html := iscrtaj(t, "structure_form.html", data)
	for _, dio := range []string{"Sektori i područja koji objekt prate", `name="prate_obrazac"`, `name="prate_sektor" value="Q" >`,
		`name="prate_podrucje" value="3" checked`, `name="prate_podrucje" value="1" >`, "BP 3 Mali sliv Drugdje"} {
		if !strings.Contains(html, dio) {
			t.Errorf("obrazac objekta nema %s", dio)
		}
	}
	// bez registra obrazac ne nosi polja praćenja, pa spremanje ne briše upisano
	data.IzborPracenja = nil
	if html := iscrtaj(t, "structure_form.html", data); strings.Contains(html, "prate_obrazac") {
		t.Error("obrazac bez izbora nosi oznaku praćenja")
	}

	data.Pracenje = []string{"BP 3 Mali sliv Drugdje"}
	if html := iscrtaj(t, "structure_detail.html", data); !strings.Contains(html, "Prate ga: BP 3 Mali sliv Drugdje") {
		t.Error("kartica objekta ne pokazuje tko ga prati")
	}
	data.Pracenje = nil
	if html := iscrtaj(t, "structure_detail.html", data); strings.Contains(html, "Prate ga:") {
		t.Error("kartica objekta bez praćenja")
	}
}

// Obrazac dionice nudi objekt koji prati područje dionice među objektima
// tog područja
func TestObrazacDioniceZnaPracenjeObjekta(t *testing.T) {
	d := SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section: models.Section{Code: "Q.3.1", AreaID: 3, SectorID: "Q"}, IsEdit: true,
		Structures: []models.Structure{{ID: uuid.New(), Name: "Ustava Proba", Kind: models.StructureKindSluice, AreaID: 1, PratePodrucja: []int{3, 4}}},
	}
	html := iscrtaj(t, "section_form.html", d)
	for _, dio := range []string{"prate:[ 3 , 4 ]", "function uPodrucju(x, area)", "uPodrucju(x, area)"} {
		if !strings.Contains(html, dio) {
			t.Errorf("obrazac dionice nema %s", dio)
		}
	}
}
