package web

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

type csvOkruzenje struct {
	baza  *sql.DB
	org   *service.OrgService
	ter   *service.TerritoryService
	oh    *OrgHandler
	th    *TerritoriesHandler
	u     *models.User
	perms *models.UserPermissions
	zup1  *models.County
	zup2  *models.County
	opc1  *models.Municipality
	opc2  *models.Municipality
	nas1  *models.Settlement
	nas2  *models.Settlement
}

func novoCSVOkruzenje(t *testing.T) *csvOkruzenje {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "csv-tablice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	sse := service.NewSSEBroker()
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), sse)
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), sse)
	ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)
	th := NewTerritoriesHandler(ter, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()

	for _, s := range []*models.Sector{
		{ID: "P", Name: "Sektor P — Primjerica", VgoName: "VGO Primjerovo", CenterCop: "COP Primjerovo", Address: "Ulica 1", Phone: "000111222", Email: "p@primjer.hr", Level: 2, VgoPhone: "000111223"},
		{ID: "Q", Name: "Sektor Q — Oglednica", VgoName: "VGO Ogledovo", CenterCop: "COP Ogledovo", Address: "Ulica 2", Phone: "000111333", Email: "q@primjer.hr", Level: 2, VgoPhone: "000111334"},
	} {
		if err := org.SaveSector(ctx, perms, s, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []*models.Area{
		{ID: 1, SectorID: "P", Name: "Mali sliv Primjerica", VgiName: "VGI Primjerica", Subcenter: "Podcentar Primjerovo", VgiPhone: "000222111", DirectToSector: false},
		{ID: 2, SectorID: "Q", Name: "Mali sliv Oglednica", VgiName: "", Subcenter: "", VgiPhone: "", DirectToSector: true},
	} {
		if err := org.SaveArea(ctx, perms, a, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		firma models.Contractor
		gdje  []models.ContractorAssignment
	}{
		{
			firma: models.Contractor{Name: "Primjer gradnja d.o.o.", ShortName: "Primjer", OIB: "11111111111", Address: "Ulica 3", Phone: "000333111", Email: "f1@primjer.hr", Contact: "Ivan", Active: true, Notes: "Napomena 1"},
			gdje:  []models.ContractorAssignment{{AreaID: 1}, {SectorID: "P"}},
		},
		{
			firma: models.Contractor{Name: "Ogled radovi d.o.o.", ShortName: "Ogled", OIB: "22222222222", Address: "Ulica 4", Phone: "000333222", Email: "f2@primjer.hr", Contact: "Marko", Active: false, Notes: "Napomena 2"},
			gdje:  []models.ContractorAssignment{{AreaID: 2}},
		},
	} {
		f := c.firma
		if err := org.SaveContractor(ctx, perms, &f, c.gdje); err != nil {
			t.Fatal(err)
		}
	}

	zup1 := &models.County{Code: "PR", Name: "Primjerska županija", Seat: "Primjerovo", Prefect: "Ana Anić", AreaSqKm: 1200, Population: 50000, Email: "z1@primjer.hr", Phone: "000444111", Website: "https://z1.primjer.hr"}
	zup2 := &models.County{Code: "OG", Name: "Ogledna županija", Seat: "Ogledovo", Prefect: "Ivo Ivić", AreaSqKm: 900, Population: 35000, Email: "z2@primjer.hr", Phone: "000444222", Website: "https://z2.primjer.hr"}
	for _, z := range []*models.County{zup1, zup2} {
		if err := ter.CreateCounty(ctx, perms, z); err != nil {
			t.Fatal(err)
		}
	}
	opc1 := &models.Municipality{CountyID: zup1.ID, Name: "Primjerovo", Type: "GRAD", HeadTitle: "Gradonačelnik", HeadName: "Pero Perić", PostalCode: "31000", AreaSqKm: 123.45, Population: 12000, Email: "o1@primjer.hr", Phone: "000555111", Website: "https://o1.primjer.hr"}
	opc2 := &models.Municipality{CountyID: zup2.ID, Name: "Oglednica", Type: "OPCINA", HeadTitle: "Općinski načelnik", HeadName: "Maja Majić", PostalCode: "32000", AreaSqKm: 67.8, Population: 3400, Email: "o2@primjer.hr", Phone: "000555222", Website: "https://o2.primjer.hr"}
	for _, o := range []*models.Municipality{opc1, opc2} {
		if err := ter.CreateMunicipality(ctx, perms, o); err != nil {
			t.Fatal(err)
		}
	}
	nas1 := &models.Settlement{MunicipalityID: opc1.ID, CountyID: zup1.ID, Name: "Primjerovo", PostalCode: "31000", Population: 10000}
	nas2 := &models.Settlement{MunicipalityID: opc2.ID, CountyID: zup2.ID, Name: "Probno Selo", PostalCode: "32001", Population: 450}
	for _, n := range []*models.Settlement{nas1, nas2} {
		if err := ter.CreateSettlement(ctx, perms, n); err != nil {
			t.Fatal(err)
		}
	}

	return &csvOkruzenje{
		baza: baza, org: org, ter: ter, oh: oh, th: th, u: u, perms: perms,
		zup1: zup1, zup2: zup2, opc1: opc1, opc2: opc2, nas1: nas1, nas2: nas2,
	}
}

func brojVerzijaUKnjizi(t *testing.T, baza *sql.DB) int {
	t.Helper()
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *csvOkruzenje) izvoziSvihSest(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"zupanije": izveziCSVZaTest(t, e.th.ExportCountiesCSV, "/territories/zupanije.csv"),
		"opcine":   izveziCSVZaTest(t, e.th.ExportMunicipalitiesCSV, "/territories/gradovi-i-opcine.csv"),
		"naselja":  izveziCSVZaTest(t, e.th.ExportSettlementsCSV, "/territories/naselja.csv"),
		"sektori":  izveziCSVZaTest(t, e.oh.ExportSectorsCSV, "/organizacija/sektori.csv"),
		"podrucja": izveziCSVZaTest(t, e.oh.ExportAreasCSV, "/organizacija/podrucja.csv"),
		"firme":    izveziCSVZaTest(t, e.oh.ExportContractorsCSV, "/firme.csv"),
	}
}

func (e *csvOkruzenje) uvozRukovatelj(vrsta string) (http.HandlerFunc, string, string) {
	switch vrsta {
	case "zupanije", "opcine", "naselja":
		return e.th.HandleImportTerritoriesCSV, "/territories/uvoz", vrsta
	case "sektori", "podrucja":
		return e.oh.HandleImportCSV, "/organizacija/uvoz", vrsta
	default:
		return e.oh.HandleImportContractorsCSV, "/firme/uvoz", ""
	}
}

// Svaka od izvezenih tablica vraćena bez izmjene ne smije upisati nijednu novu
// verziju u knjigu izmjena, a poruka navodi koliko je redaka nepromijenjeno.
func TestCSVTabliceIzvozIUvozBezIzmjeneNulaUpisa(t *testing.T) {
	e := novoCSVOkruzenje(t)
	izvozi := e.izvoziSvihSest(t)

	for _, vrsta := range []string{"zupanije", "opcine", "naselja", "sektori", "podrucja", "firme"} {
		t.Run(vrsta, func(t *testing.T) {
			prije := brojVerzijaUKnjizi(t, e.baza)
			h, put, kind := e.uvozRukovatelj(vrsta)
			loc := posaljiCSVZaTest(t, h, put, kind, izvozi[vrsta], e.u, e.perms)
			poslije := brojVerzijaUKnjizi(t, e.baza)

			if !strings.Contains(loc, "success=") {
				t.Fatalf("očekivan success, dobiveno: %s", loc)
			}
			if !strings.Contains(loc, "novih 0, osvježenih 0, nepromijenjenih 2.") {
				t.Errorf("poruka ne javlja 2 nepromijenjena retka: %s", loc)
			}
			if poslije != prije {
				t.Errorf("knjiga izmjena narasla s %d na %d za uvoz bez izmjene", prije, poslije)
			}
		})
	}
}

// Sve krive kombinacije izbora i izvezene datoteke moraju biti odbijene bez
// upisa, s jasnom porukom što je u datoteci, a što je izabrano.
func TestCSVTabliceSveKriveKombinacije(t *testing.T) {
	e := novoCSVOkruzenje(t)
	izvozi := e.izvoziSvihSest(t)
	vrste := []string{"zupanije", "opcine", "naselja", "sektori", "podrucja", "firme"}

	nazivUDatoteci := map[string]string{
		"zupanije": "su županije",
		"opcine":   "su gradovi i općine",
		"naselja":  "su naselja",
		"sektori":  "su sektori",
		"podrucja": "su branjena područja",
		"firme":    "su licencirane firme",
	}
	nazivIzabrano := map[string]string{
		"zupanije": "izabrane su županije",
		"opcine":   "izabrani su gradovi i općine",
		"naselja":  "izabrana su naselja",
		"sektori":  "izabrani su sektori",
		"podrucja": "izabrana su branjena područja",
		"firme":    "izabrane su licencirane firme",
	}

	for _, izabrano := range vrste {
		for _, uDatoteci := range vrste {
			if izabrano == uDatoteci {
				continue
			}
			t.Run(izabrano+"_sa_"+uDatoteci, func(t *testing.T) {
				prije := brojVerzijaUKnjizi(t, e.baza)
				h, put, kind := e.uvozRukovatelj(izabrano)
				loc := posaljiCSVZaTest(t, h, put, kind, izvozi[uDatoteci], e.u, e.perms)
				poslije := brojVerzijaUKnjizi(t, e.baza)

				ocekivano := fmt.Sprintf("U datoteci %s, a %s. Ništa nije upisano.", nazivUDatoteci[uDatoteci], nazivIzabrano[izabrano])
				if !strings.Contains(loc, "error=") || !strings.Contains(loc, ocekivano) {
					t.Errorf("očekivana poruka %q, dobiveno: %s", ocekivano, loc)
				}
				if poslije != prije {
					t.Errorf("knjiga izmjena narasla s %d na %d za krivu tablicu", prije, poslije)
				}
			})
		}
	}
}

// Excel zna promijeniti velika i mala slova te dodati razmake u zaglavlju;
// prepoznavanje vrste i odbijanje krive datoteke mora i tada raditi.
func TestCSVTabliceZaglavljeExcelRazmaciIVelicinaSlova(t *testing.T) {
	e := novoCSVOkruzenje(t)
	prije := brojVerzijaUKnjizi(t, e.baza)

	// Zaglavlje naselja s velikim slovima i razmacima predano pod županije -> odbijeno
	krivo := fmt.Sprintf("  BROJ ;  GRAD/OPĆINA   BROJ ; Grad/općina ; Županija broj ; Županija ; Naziv\n%d;%d;Primjerovo;%d;Primjerska županija;Primjerovo\n",
		e.nas1.ID, e.opc1.ID, e.zup1.ID)
	loc := posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", krivo, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "U datoteci su naselja, a izabrane su županije. Ništa nije upisano.") {
		t.Fatalf("očekivano odbijanje krive datoteke s Excel razmacima: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Fatalf("knjiga se promijenila nakon odbijene datoteke")
	}

	// Ispravno zaglavlje naselja s velikim slovima i razmacima -> prolazi bez upisa
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", krivo, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "nepromijenjenih 1.") {
		t.Fatalf("očekivan success s 1 nepromijenjenim retkom: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Fatalf("knjiga se promijenila pri ponovnom uvozu istog naselja")
	}
}

// Datoteka bez zaglavlja prolazi kad odgovara izabranoj tablici, a odbija se
// kad redak očito nije te vrste (previše stupaca ili tekst umjesto broja).
func TestCSVTabliceBezZaglavlja(t *testing.T) {
	e := novoCSVOkruzenje(t)
	ctx := context.Background()

	// 1. Valjana datoteka bez zaglavlja za županije (1 nepromijenjena, 1 nova)
	prije := brojVerzijaUKnjizi(t, e.baza)
	csvZup := fmt.Sprintf("%d;PR;Primjerska županija;Primjerovo;Ana Anić;1200;50000;z1@primjer.hr;000444111;https://z1.primjer.hr\n"+
		";NO;Nova županija;Novo Mjesto;Iva Ivić;500;12000;n@primjer.hr;000444999;https://n.primjer.hr\n", e.zup1.ID)
	loc := posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZup, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 1, osvježenih 0, nepromijenjenih 1.") {
		t.Fatalf("županije bez zaglavlja: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan točno 1 novi zapis u knjizi, dobiveno %d", poslije-prije)
	}

	// 2. Valjana datoteka bez zaglavlja za sektore (malo slovo šifre -> nepromijenjeno)
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvSek := "p;Sektor P — Primjerica;VGO Primjerovo;COP Primjerovo;Ulica 1;000111222;p@primjer.hr;2;000111223\n"
	loc = posaljiCSVZaTest(t, e.oh.HandleImportCSV, "/organizacija/uvoz", "sektori", csvSek, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 0, nepromijenjenih 1.") {
		t.Fatalf("sektori bez zaglavlja s malim slovom šifre: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Errorf("sektor s malim slovom šifre ne smije upisati novu verziju")
	}

	// 3. Datoteka općina (13 stupaca) bez zaglavlja predana kao županije (najviše 10) -> odbijeno
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvPrevise := fmt.Sprintf("%d;%d;Primjerska županija;Primjerovo;GRAD;Gradonačelnik;Pero Perić;31000;123,45;12000;o1@primjer.hr;000555111;https://o1.primjer.hr\n",
		e.opc1.ID, e.zup1.ID)
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvPrevise, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Ništa nije upisano.") {
		t.Fatalf("općine bez zaglavlja pod županije moraju biti odbijene: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Errorf("odbijena datoteka bez zaglavlja promijenila je knjigu")
	}

	// 4. Datoteka sektora (9 stupaca) bez zaglavlja predana kao područja (najviše 8) -> odbijeno
	loc = posaljiCSVZaTest(t, e.oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", csvSek, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Ništa nije upisano.") {
		t.Fatalf("sektori bez zaglavlja pod područja moraju biti odbijeni: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Errorf("odbijena datoteka sektora promijenila je knjigu")
	}

	// 5. Datoteka sektora bez zaglavlja (prvi stupac tekst "P") predana kao županije -> odbijeno
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", "P;Sektor P;VGO\n", e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Ništa nije upisano.") {
		t.Fatalf("tekst u stupcu Broj bez zaglavlja mora biti odbijen: %s", loc)
	}
	if z, err := e.ter.ListCounties(ctx); err != nil || len(z) != 3 {
		t.Errorf("broj županija promijenjen nakon odbijene datoteke: %d (%v)", len(z), err)
	}
}

// Kraća tablica bez zadnjih stupaca: nepromijenjeni redci se ne upisuju, a
// jedan promijenjen redak upiše točno jednu verziju i čuva izostavljene stupce.
func TestCSVTabliceKracaIJedanPromijenjenRedak(t *testing.T) {
	e := novoCSVOkruzenje(t)
	ctx := context.Background()

	// Općine: redak 1 nepromijenjen (uz „općina” umjesto „OPCINA” i web bez https://),
	// redak 2 mijenja samo broj stanovnika; zadnji stupci izostavljeni.
	prije := brojVerzijaUKnjizi(t, e.baza)
	csvOpc := fmt.Sprintf("Broj;Županija broj;Županija;Naziv;Vrsta;Titula čelnika;Čelnik;Poštanski broj;Površina km2;Stanovnika\n"+
		"%d;%d;Primjerska županija;Primjerovo;grad;Gradonačelnik;Pero Perić;31000;123,45;12000\n"+
		"%d;%d;Ogledna županija;Oglednica;općina;Općinski načelnik;Maja Majić;32000;67,8;3500\n",
		e.opc1.ID, e.zup1.ID, e.opc2.ID, e.zup2.ID)
	loc := posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine", csvOpc, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 1, nepromijenjenih 1.") {
		t.Fatalf("očekivano 1 osvježena i 1 nepromijenjena općina: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan 1 novi zapis u knjizi za općine, dobiveno %d", poslije-prije)
	}
	o2, err := e.ter.GetMunicipalityByID(ctx, e.opc2.ID)
	if err != nil || o2.Population != 3500 || o2.Website != "https://o2.primjer.hr" {
		t.Errorf("općina 2 nije uredno osvježena: %+v (%v)", o2, err)
	}

	// Naselja: 1 nepromijenjeno, 1 promijenjen broj stanovnika
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvNas := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv;Poštanski broj;Stanovnika\n"+
		"%d;%d;Primjerovo;%d;Primjerska županija;Primjerovo;31000;10000\n"+
		"%d;%d;Oglednica;%d;Ogledna županija;Probno Selo;32001;480\n",
		e.nas1.ID, e.opc1.ID, e.zup1.ID, e.nas2.ID, e.opc2.ID, e.zup2.ID)
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csvNas, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 1, nepromijenjenih 1.") {
		t.Fatalf("očekivano 1 osvježeno i 1 nepromijenjeno naselje: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan 1 novi zapis u knjizi za naselja, dobiveno %d", poslije-prije)
	}

	// Područja: redak 1 malo slovo sektora (nepromijenjeno), redak 2 mijenja naziv
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvPod := "Sektor;BP;Naziv\np;1;Mali sliv Primjerica\nQ;2;Mali sliv Oglednica II\n"
	loc = posaljiCSVZaTest(t, e.oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", csvPod, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 1, nepromijenjenih 1.") {
		t.Fatalf("očekivano 1 osvježeno i 1 nepromijenjeno područje: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan 1 novi zapis u knjizi za područja, dobiveno %d", poslije-prije)
	}

	// Županije: web bez https:// (sredi se pri spremanju) -> nepromijenjeno, druga mijenja sjedište
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvZup := fmt.Sprintf("Broj;Šifra;Naziv;Sjedište;Župan;Površina km2;Stanovnika;E-pošta;Telefon;Web\n"+
		"%d;PR;Primjerska županija;Primjerovo;Ana Anić;1200;50000;z1@primjer.hr;000444111;z1.primjer.hr\n"+
		"%d;OG;Ogledna županija;Novo Ogledovo;Ivo Ivić;900;35000;z2@primjer.hr;000444222;https://z2.primjer.hr\n",
		e.zup1.ID, e.zup2.ID)
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZup, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 1, nepromijenjenih 1.") {
		t.Fatalf("očekivana 1 osvježena i 1 nepromijenjena županija: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan 1 novi zapis u knjizi za županije, dobiveno %d", poslije-prije)
	}

	// Firme: 1 nepromijenjena, 1 mijenja telefon
	prije = brojVerzijaUKnjizi(t, e.baza)
	csvFir := "Naziv;Kratki naziv;OIB;Adresa;Telefon\n" +
		"Primjer gradnja d.o.o.;Primjer;11111111111;Ulica 3;000333111\n" +
		"Ogled radovi d.o.o.;Ogled;22222222222;Ulica 4;000333999\n"
	loc = posaljiCSVZaTest(t, e.oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvFir, e.u, e.perms)
	if !strings.Contains(loc, "success=") || !strings.Contains(loc, "novih 0, osvježenih 1, nepromijenjenih 1.") {
		t.Fatalf("očekivana 1 osvježena i 1 nepromijenjena firma: %s", loc)
	}
	if poslije := brojVerzijaUKnjizi(t, e.baza); poslije != prije+1 {
		t.Errorf("očekivan 1 novi zapis u knjizi za firme, dobiveno %d", poslije-prije)
	}
}

// Rubni slučajevi: prazna datoteka, redak s jednim stupcem, neispravni redci
// pri dodavanju/osvježavanju, prilagođeni nazivi razina te uprava područja
// s nepromijenjenom svojom i tuđom firmom.
func TestCSVTabliceRuboviIGreske(t *testing.T) {
	e := novoCSVOkruzenje(t)

	// Prazna datoteka -> 0 novih, 0 osvježenih
	if redci, errMsg := pripremiRedkeCSV(nil, csvZupanije); errMsg != "" || len(redci) != 0 {
		t.Fatalf("prazan CSV: redci=%v err=%q", redci, errMsg)
	}
	// Jednostupčani redak ne prepoznaje se kao zaglavlje
	if v, ok := prepoznajZaglavlje([]string{"Broj"}); ok || v != "" {
		t.Fatalf("jedan stupac ne smije biti zaglavlje: %q %v", v, ok)
	}
	// Stari naziv stupca "BP" prolazi i kad je oznaka u postavkama drukčija
	if !odgovaraStupcuZaglavlja("BP", "Podr.", csvPodrucja, 1) {
		t.Error("BP mora proći kao drugi stupac područja")
	}

	// Neispravna web adresa pri osvježavanju županije i općine te nepostojeći ID
	if zupanijaIsta(&models.County{ID: 999, Name: "X"}, nil) {
		t.Error("nil postojeća županija ne može biti ista")
	}
	if opcinaIsta(&models.Municipality{ID: 999, Name: "X"}, nil) {
		t.Error("nil postojeća općina ne može biti ista")
	}
	csvLosZup := fmt.Sprintf("Broj;Šifra;Naziv;Sjedište;Župan;Površina km2;Stanovnika;E-pošta;Telefon;Web\n%d;PR;Primjerska županija;Primjerovo;Ana Anić;1200;50000;z1@primjer.hr;000444111;javascript:alert(1)\n", e.zup1.ID)
	loc := posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvLosZup, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "web stranica") {
		t.Fatalf("neispravna web adresa županije nije odbijena: %s", loc)
	}
	csvLoseOpc := fmt.Sprintf("Broj;Županija broj;Županija;Naziv;Vrsta;Titula čelnika;Čelnik;Poštanski broj;Površina km2;Stanovnika;E-pošta;Telefon;Web\n"+
		"%d;%d;;Primjerovo;GRAD;;;;;;o1@primjer.hr;000555111;javascript:alert(1)\n"+
		";%d;;;OPCINA;;;;;;;;\n", e.opc1.ID, e.zup1.ID, e.zup1.ID)
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine", csvLoseOpc, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "web stranica") || !strings.Contains(loc, "obavezan") {
		t.Fatalf("neispravne općine nisu odbijene: %s", loc)
	}
	csvLoseNas := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv\n;%d;;%d;;\n", e.opc1.ID, e.zup1.ID)
	loc = posaljiCSVZaTest(t, e.th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csvLoseNas, e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "obavezan") {
		t.Fatalf("naselje bez naziva nije odbijeno: %s", loc)
	}
	loc = posaljiCSVZaTest(t, e.oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", "Sektor;BP;Naziv\nNEPOSTOJI;9;Područje\n", e.u, e.perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "ne postoji") {
		t.Fatalf("područje s nepostojećim sektorom nije odbijeno: %s", loc)
	}

	// Uprava područja 1: njena firma bez izmjene -> nepromijenjena (0 upisa),
	// tuđa firma (radi samo na području 2) -> odbijena zbog ovlasti.
	prije := brojVerzijaUKnjizi(t, e.baza)
	uprava := &models.UserPermissions{User: *e.u, AdminAreas: map[int]bool{1: true}}
	csvUprava := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Primjer gradnja d.o.o.;Primjer;11111111111;Ulica 3;000333111;f1@primjer.hr;Ivan;;da;Napomena 1\n" +
		"Ogled radovi d.o.o.;Ogled;22222222222;Ulica 4;000333222;f2@primjer.hr;Marko;;ne;Napomena 2\n"
	loc = posaljiCSVZaTest(t, e.oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvUprava, e.u, uprava)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "nepromijenjenih 1.") || !strings.Contains(loc, "Ogled radovi") {
		t.Fatalf("uprava područja: neočekivana poruka: %s", loc)
	}
	if brojVerzijaUKnjizi(t, e.baza) != prije {
		t.Errorf("knjiga izmjena narasla za nepromijenjenu + odbijenu firmu")
	}
}

// Preimenovan drugi stupac zaglavlja ne smije zaglavlje pretvoriti u podatak:
// redak se preskoči kad prvi stupac jasno kaže koja je tablica, inače se
// datoteka odbije.
func TestCSVPreimenovanDrugiStupacZaglavlja(t *testing.T) {
	for _, c := range []struct {
		vrsta     vrstaCSV
		zaglavlje []string
		prolazi   bool
	}{
		{csvSektori, []string{"Oznaka", "Ime sektora"}, true},
		{csvSektori, []string{"Sektor", "Naziv"}, false},
		{csvPodrucja, []string{"Sektor", "Broj BP"}, true},
		{csvPodrucja, []string{"Oznaka", "Ime"}, false},
		{csvFirme, []string{"Naziv", "Skraćeno"}, true},
		{csvFirme, []string{"Naziv"}, true},
		{csvZupanije, []string{"Broj", "Kod"}, false},
		{csvNaselja, []string{"Naziv", "Broj"}, false},
	} {
		redci := []csvRedak{{Broj: 1, Polja: c.zaglavlje}, {Broj: 2, Polja: []string{"1", "x"}}}
		ostaje, poruka := pripremiRedkeCSV(redci, c.vrsta)
		if c.prolazi && (poruka != "" || len(ostaje) != 1 || ostaje[0].Broj != 2) {
			t.Errorf("%s %q: ostaje %v, poruka %q; očekivan samo redak 2", c.vrsta, c.zaglavlje, ostaje, poruka)
		}
		if !c.prolazi && (poruka != porukaNejasnoZaglavlje || len(ostaje) != 0) {
			t.Errorf("%s %q: ostaje %v, poruka %q; očekivano odbijanje", c.vrsta, c.zaglavlje, ostaje, poruka)
		}
	}
}

// Kad se registar ne da pročitati, izvoz javi grešku umjesto prazne tablice:
// prazna bi se tablica mogla spremiti kao da registra nema.
func TestCSVIzvozKadSeRegistarNeCita(t *testing.T) {
	e := novoCSVOkruzenje(t)
	if err := e.baza.Close(); err != nil {
		t.Fatal(err)
	}
	for ime, izvoz := range map[string]http.HandlerFunc{
		"županije": e.th.ExportCountiesCSV, "općine": e.th.ExportMunicipalitiesCSV, "naselja": e.th.ExportSettlementsCSV,
		"sektori": e.oh.ExportSectorsCSV, "područja": e.oh.ExportAreasCSV, "firme": e.oh.ExportContractorsCSV,
	} {
		w := httptest.NewRecorder()
		izvoz(w, httptest.NewRequest(http.MethodGet, "/izvoz.csv", nil))
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Header().Get("Content-Type"), "csv") ||
			strings.Contains(w.Body.String(), "sql:") || !strings.Contains(w.Body.String(), "dnevniku programa") {
			t.Errorf("%s: status %d, vrsta %q, tijelo %q; očekivana kratka greška 500 bez teksta baze", ime, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
}
