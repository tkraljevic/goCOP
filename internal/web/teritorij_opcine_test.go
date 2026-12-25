package web

import (
	"os"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Popis gradova i općina: tablica bez čelnika, e-pošte i telefona; filtri, pager i
// brisanje s potvrdom ostaju, a Uredi i Obriši vidi samo globalni administrator.
func TestTeritorijPopisOpcinaKaoTablica(t *testing.T) {
	opcine := []models.Municipality{{ID: 302, CountyID: 14, CountyName: "Primjerska županija", Name: "Primjerovo", Type: "OPCINA",
		PostalCode: "31300", AreaSqKm: 61.7, Population: 1446, HeadTitle: "načelnica", HeadName: "Iva Izmišljenić", Email: "opcina@primjer.hr", Phone: "031/000-003"}}
	for _, admin := range []bool{true, false} {
		html := iscrtajStranicu(t, "territories.html", TerritoriesPageData{
			Permissions: &models.UserPermissions{IsGlobalAdmin: admin}, ActiveTab: "municipalities",
			Municipalities: opcine, Pager: Pager{Total: 1}, SearchQuery: "Prim",
		})
		for _, mora := range []string{
			`data-listanje="popis"`, `<a href="/territories/municipalities/302" class="dl-poveznica">Primjerovo</a>`,
			`<td data-stupac="Vrsta">općina</td>`, `<a href="/territories/counties/14">Primjerska županija</a>`,
			`<td data-stupac="Poštanski broj">31300</td>`, `<td data-stupac="km²" class="text-right">61,7</td>`,
			`name="county_id"`, `name="type"`, `name="q" value="Prim"`, `href="/territories?tab=municipalities" class="btn btn-link">Poništi</a>`,
		} {
			if !strings.Contains(html, mora) {
				t.Errorf("admin=%v: nema %q", admin, mora)
			}
		}
		for _, s := range []string{`href="/territories/municipalities/302/edit"`, `action="/territories/municipality/delete"`, `name="county_id" value="14"`} {
			if strings.Contains(html, s) != admin {
				t.Errorf("admin=%v: %q vidljivo %v", admin, s, !admin)
			}
		}
		for _, osobno := range []string{"Izmišljenić", "opcina@primjer.hr", "031/000-003"} {
			if strings.Contains(html, osobno) {
				t.Errorf("admin=%v: popis pokazuje %q", admin, osobno)
			}
		}
	}
}

// Na stranici Teritorij oba gumba preklopnika (Popis i Karta) moraju biti u
// iscrtanom predlošku, a pravilo za uski zaslon (.dio-glava) ne smije širiti
// aktivni .btn-primary unutar .prikaz-preklopnik na 100 % i time odrezati drugi gumb.
func TestTeritorijPreklopnikNaUskomZaslonu(t *testing.T) {
	for _, nacin := range []string{"list", "map"} {
		html := iscrtajStranicu(t, "territories.html", TerritoriesPageData{
			Permissions: &models.UserPermissions{},
			ViewMode:    nacin,
			ListURL:     "/territories",
			MapURL:      "/territories?view=map",
		})
		for _, mora := range []string{
			`<div class="prikaz-preklopnik">`,
			`href="/territories"`,
			`Popis</a>`,
			`href="/territories?view=map"`,
			`Karta</a>`,
		} {
			if !strings.Contains(html, mora) {
				t.Errorf("prikaz %q: u iscrtanoj stranici nedostaje %q", nacin, mora)
			}
		}
	}
	cssBytes, err := os.ReadFile("../../web/static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	if strings.Contains(css, ".dio-glava .btn-primary {") {
		t.Error("stilovi i dalje sadrže široko pravilo .dio-glava .btn-primary koje unutar .prikaz-preklopnik gura drugi gumb izvan ruba")
	}
	if !strings.Contains(css, ".dio-glava .page-actions > .btn-primary {") {
		t.Error("u stilovima nedostaje ograničeno pravilo .dio-glava .page-actions > .btn-primary")
	}
	if !strings.Contains(css, ".dio-glava .prikaz-preklopnik .btn {") {
		t.Error("u stilovima nedostaje pravilo za gumbe preklopnika .dio-glava .prikaz-preklopnik .btn na uskom zaslonu")
	}
}

// Izbornik CSV na Teritoriju mora se otvarati prema unutra (right: 0) da ne
// izlazi preko desnog ruba ni kad je zadnji ni kad iza njega stoji drugi gumb;
// kartice na Novom očitanju moraju imati pravilo za uski zaslon da kartica
// „Protok” ne bude odrezana na 375 px.
func TestIzbornikCSVIUskiObrazacOcitanja(t *testing.T) {
	for _, admin := range []bool{false, true} {
		html := iscrtajStranicu(t, "territories.html", TerritoriesPageData{
			Permissions: &models.UserPermissions{IsGlobalAdmin: admin},
		})
		for _, mora := range []string{`<details class="ocitanja-izbor org-csv">`, `<div class="org-csv-ploca">`, `Županije</a>`} {
			if !strings.Contains(html, mora) {
				t.Errorf("Teritorij (admin=%v): nema %q", admin, mora)
			}
		}
	}
	ocitanjeHTML := iscrtaj(t, "reading_form.html", ReadingFormData{
		CurrentUser: &models.User{FullName: "Pero Perić"},
		Permissions: &models.UserPermissions{},
		Reading:     &models.Reading{},
		GaugeName:   "Primjerovo",
	})
	for _, mora := range []string{`<div class="kartice"`, `Vodostaj</button>`, `Temperatura</button>`, `Protok</button>`} {
		if !strings.Contains(ocitanjeHTML, mora) {
			t.Errorf("Novo očitanje: nema %q", mora)
		}
	}

	cssBytes, err := os.ReadFile("../../web/static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	if strings.Contains(css, ".org-csv-ploca { position: absolute; top: 100%; left: 0;") {
		t.Error("izbornik CSV i dalje je usidren ulijevo (.org-csv-ploca { ... left: 0; }) pa izlazi preko desnog ruba")
	}
	for _, pravilo := range []string{
		".org-csv-ploca { position: absolute; top: 100%; right: 0; left: auto;",
		".dio-glava .page-actions { position: relative; }",
		".dio-glava .org-csv { position: static; }",
		".dio-glava .org-csv-ploca { left: 0; right: 0; width: auto; }",
		".kartice { flex-wrap: wrap;",
		".kartica-gumb { flex: 1 1 auto;",
	} {
		if !strings.Contains(css, pravilo) {
			t.Errorf("u stilovima nedostaje pravilo %q", pravilo)
		}
	}
}
