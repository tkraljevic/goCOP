package web

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// Stupac "Gdje radi" izvoz piše kao "BP 34, Sektor B"; uvoz ga mora pročitati
// natrag, s nazivima razina kako ih organizacija zove.
func TestParseWhereCitaIzvoz(t *testing.T) {
	got := parseWhere("BP 34, Sektor B, bp 16, nešto nepoznato")
	if len(got) != 3 {
		t.Fatalf("mjesta rada: %v, očekivano 3", got)
	}
	if got[0].AreaID != 34 || got[1].SectorID != "B" || got[2].AreaID != 16 {
		t.Errorf("mjesta rada krivo pročitana: %+v", got)
	}
	if len(parseWhere("")) != 0 {
		t.Error("prazan stupac mora dati prazan popis")
	}
}

// Izvoz OIB oblaže s ="…" zbog Excela; uvoz ga mora skinuti.
func TestCsvPlainTextSkidaOmot(t *testing.T) {
	for in, want := range map[string]string{`="01020304058"`: "01020304058", "01020304058": "01020304058", ` ="1" `: "1", `=""`: ""} {
		if got := csvPlainText(in); got != want {
			t.Errorf("csvPlainText(%q) = %q, očekivano %q", in, got, want)
		}
	}
}

// Spremanje obrasca područja (npr. promjena telefona) ne smije obrisati
// ugovornu pravnu osobu koja je već upisana u bazi.
func TestHandleSaveAreaCuvaUgovornuOsobu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "area.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{
		ID: 41, SectorID: "F", Name: "Mali sliv Primjerica",
		ContractorName: "Ugovorna Primjer d.o.o.", SubcenterPhone: "031/000-001",
	}, true); err != nil {
		t.Fatal(err)
	}

	form := url.Values{
		"id":              {"41"},
		"sector_id":       {"F"},
		"name":            {"Mali sliv Primjerica"},
		"subcenter_phone": {"031/000-099"},
	}
	r := httptest.NewRequest(http.MethodPost, "/organizacija/podrucja/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
	w := httptest.NewRecorder()
	oh.HandleSaveArea(w, r)
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, "success") {
		t.Fatalf("spremanje obrasca nije uspjelo: %d %s", w.Code, loc)
	}
	a, err := org.GetArea(ctx, 41)
	if err != nil || a == nil {
		t.Fatalf("područje 41: %v", err)
	}
	if a.ContractorName != "Ugovorna Primjer d.o.o." {
		t.Errorf("ugovorna pravna osoba je nestala nakon obrasca: %q", a.ContractorName)
	}
	if a.SubcenterPhone != "031/000-099" {
		t.Errorf("telefon nije ažuriran: %q", a.SubcenterPhone)
	}
}

func posaljiCSVZaTest(t *testing.T, handler http.HandlerFunc, putanja, vrsta, sadrzaj string, u *models.User, perms *models.UserPermissions) string {
	t.Helper()
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	if vrsta != "" {
		if err := mw.WriteField("kind", vrsta); err != nil {
			t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile("csv", "test.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(sadrzaj)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, putanja, &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
	w := httptest.NewRecorder()
	handler(w, r)
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// Uvoz firmi mora prepoznati BP1 i Područje 1, prazan stupac kod postojeće
// firme ostaviti bez promjene, a nepoznato mjesto rada javiti i ne mijenjati firmu.
func TestUvozFirmiMjestoRada(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "firme.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 1, SectorID: "F", Name: "Mali sliv Jedan"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 2, SectorID: "F", Name: "Mali sliv Dva"}, true); err != nil {
		t.Fatal(err)
	}

	// 1. Zapisi BP1 i Područje 2 prepoznaju se kao BP 1 i BP 2
	csv1 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-010;a@primjer.hr;Ivan;BP1, Područje 2;da;\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv1, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz s BP1 i Područje 2 nije uspio: %s", loc)
	}
	firme, err := org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 {
		t.Fatalf("očekivana 1 firma s 2 područja, dobiveno: %+v (%v)", firme, err)
	}

	// 2. Prazan stupac „Gdje radi” kod postojeće firme ne briše postojeća mjesta rada
	csv2 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-020;a@primjer.hr;Ivan;;da;\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv2, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz s praznim stupcem Gdje radi nije uspio: %s", loc)
	}
	firme, err = org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 || firme[0].Phone != "031/000-020" {
		t.Fatalf("prazan stupac obrisao je mjesta rada ili nije osvježio telefon: %+v (%v)", firme, err)
	}

	// 3. Nepoznato mjesto rada javlja se uz broj retka, a firma ostaje nepromijenjena
	csv3 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-099;a@primjer.hr;Ivan;BP1, Nepoznato X;da;\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv3, u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Nepoznato X") {
		t.Fatalf("nepoznato mjesto rada nije javljeno: %s", loc)
	}
	firme, err = org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 || firme[0].Phone != "031/000-020" {
		t.Fatalf("firma s nepoznatim mjestom rada ipak je promijenjena: %+v (%v)", firme, err)
	}
}

// Kad se postojeći zapisi u bazi ne daju pročitati, uvoz mora odmah stati s
// porukom i ne smije upisivati duplikate niti prešutjeti grešku čitanja.
func TestUvozGreskaCitanjaZaustavljaUvoz(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "greska-citanja.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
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
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 1, SectorID: "F", Name: "Mali sliv Jedan"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveContractor(ctx, perms, &models.Contractor{Name: "Probna Gradnja d.o.o.", OIB: "11111111111", Active: true}, []models.ContractorAssignment{{AreaID: 1}}); err != nil {
		t.Fatal(err)
	}
	// Pokvarimo drugi redak u contractors da ListContractors vrati grešku,
	// dok SaveContractor za prvu firmu i dalje može upisati novi redak.
	if _, err := baza.Exec(`INSERT INTO contractors (id, name, active, updated_at) VALUES ('los-red', 'Kvarna', 'nije-broj', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	csvFirme := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-010;a@primjer.hr;Ivan;BP 1;da;\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvFirme, u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Uvoz je zaustavljen") {
		t.Fatalf("uvoz firmi nije zaustavljen pri grešci čitanja: %s", loc)
	}
	var brojFirmi int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM contractors WHERE oib = '11111111111'`).Scan(&brojFirmi); err != nil || brojFirmi != 1 {
		t.Fatalf("firma je upisana dvaput: broj=%d (%v)", brojFirmi, err)
	}

	// Područja i sektori: greška čitanja postojećeg zaustavlja uvoz
	if _, err := baza.Exec(`ALTER TABLE areas RENAME TO areas_priv`); err != nil {
		t.Fatal(err)
	}
	loc = posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", "Sektor;BP;Naziv\nF;1;Mali sliv\n", u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Uvoz je zaustavljen") {
		t.Fatalf("uvoz područja nije zaustavljen pri grešci čitanja: %s", loc)
	}
	if _, err := baza.Exec(`ALTER TABLE sectors RENAME TO sectors_priv`); err != nil {
		t.Fatal(err)
	}
	loc = posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori", "Oznaka;Naziv\nF;Sektor F\n", u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Uvoz je zaustavljen") {
		t.Fatalf("uvoz sektora nije zaustavljen pri grešci čitanja: %s", loc)
	}

	// Naselja: greška čitanja općine zaustavlja uvoz
	if _, err := baza.Exec(`ALTER TABLE municipalities RENAME TO municipalities_priv`); err != nil {
		t.Fatal(err)
	}
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", "Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv\n;1;Opcina;0;;Novo Selo\n", u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Uvoz je zaustavljen") {
		t.Fatalf("uvoz naselja nije zaustavljen pri grešci čitanja općine: %s", loc)
	}
}

// Kad tablici nedostaju zadnji stupci, već upisani podaci (telefon, e-pošta...)
// moraju ostati. Kad stupac postoji, a polje je prazno, podatak se briše.
func TestUvozBezZadnjihStupacaNeBrisePodatke(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kratki-stupci.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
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

	// Pripremi postojeće zapise s popunjenim zadnjim stupcima
	if err := org.SaveSector(ctx, perms, &models.Sector{
		ID: "F", Name: "Sektor F", Phone: "031/000-001", Email: "f@primjer.hr", Level: 2, VgoPhone: "031/000-002",
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{
		ID: 1, SectorID: "F", Name: "Mali sliv Jedan", VgiName: "VGI Jedan", DirectToSector: true, VgiPhone: "031/000-003",
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveContractor(ctx, perms, &models.Contractor{
		Name: "Probna Gradnja d.o.o.", OIB: "11111111111", Phone: "031/000-004", Email: "firma@primjer.hr", Active: true, Notes: "stara napomena",
	}, []models.ContractorAssignment{{AreaID: 1}}); err != nil {
		t.Fatal(err)
	}
	zup := &models.County{Code: "99", Name: "Probna županija", Email: "zup@primjer.hr", Phone: "031/000-005", Website: "https://zup.primjer.hr"}
	if err := ter.CreateCounty(ctx, perms, zup); err != nil {
		t.Fatal(err)
	}
	opc := &models.Municipality{CountyID: zup.ID, Name: "Probna općina", Type: "općina", Email: "opc@primjer.hr", Phone: "031/000-006", Website: "https://opc.primjer.hr"}
	if err := ter.CreateMunicipality(ctx, perms, opc); err != nil {
		t.Fatal(err)
	}
	nas := &models.Settlement{MunicipalityID: opc.ID, CountyID: zup.ID, Name: "Probno Selo", PostalCode: "31000", Population: 500}
	if err := ter.CreateSettlement(ctx, perms, nas); err != nil {
		t.Fatal(err)
	}

	// 1. Sektor bez zadnjih stupaca (bez telefona odjela i e-pošte) -> čuva stare
	posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori",
		"Oznaka;Naziv\nF;Sektor F novi\n", u, perms)
	sec, err := org.GetSector(ctx, "F")
	if err != nil || sec.Name != "Sektor F novi" || sec.Phone != "031/000-001" || sec.Email != "f@primjer.hr" || sec.VgoPhone != "031/000-002" {
		t.Errorf("sektor bez zadnjih stupaca izgubio je podatke: %+v (%v)", sec, err)
	}
	// Sektor sa zadnjim stupcem ali praznim -> briše telefon odjela
	posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori",
		"Oznaka;Naziv;VGO;COP;Adresa;Telefon;E-pošta;Razina;Telefon odjela\nF;Sektor F novi;;;;031/000-001;f@primjer.hr;2;\n", u, perms)
	sec, err = org.GetSector(ctx, "F")
	if err != nil || sec.VgoPhone != "" {
		t.Errorf("prazan stupac nije obrisao telefon odjela: %q (%v)", sec.VgoPhone, err)
	}

	// 2. Područje bez zadnja 2 stupca -> čuva DirectToSector i VgiPhone
	posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "podrucja",
		"Sektor;BP;Naziv\nF;1;Mali sliv Jedan novi\n", u, perms)
	ar, err := org.GetArea(ctx, 1)
	if err != nil || ar.Name != "Mali sliv Jedan novi" || !ar.DirectToSector || ar.VgiPhone != "031/000-003" {
		t.Errorf("područje bez zadnjih stupaca izgubilo je podatke: %+v (%v)", ar, err)
	}

	// 3. Firma bez zadnjih stupaca -> čuva telefon, e-poštu i napomenu
	posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "",
		"Naziv;Kratki naziv;OIB\nProbna Gradnja d.o.o.;Probna2;11111111111\n", u, perms)
	firme, err := org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || firme[0].ShortName != "Probna2" || firme[0].Phone != "031/000-004" || firme[0].Email != "firma@primjer.hr" || firme[0].Notes != "stara napomena" {
		t.Errorf("firma bez zadnjih stupaca izgubila je podatke: %+v (%v)", firme, err)
	}

	// 4. Županija, općina i naselje bez zadnjih stupaca -> čuvaju postojeće
	posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije",
		"Broj;Šifra;Naziv\n"+strconvItoa(zup.ID)+";99;Probna županija nova\n", u, perms)
	z2, err := ter.GetCountyByID(ctx, zup.ID)
	if err != nil || z2.Name != "Probna županija nova" || z2.Email != "zup@primjer.hr" || z2.Phone != "031/000-005" || z2.Website != "https://zup.primjer.hr" {
		t.Errorf("županija bez zadnjih stupaca izgubila je podatke: %+v (%v)", z2, err)
	}
	posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine",
		"Broj;Županija broj;Županija;Naziv;Vrsta\n"+strconvItoa(opc.ID)+";"+strconvItoa(zup.ID)+";;Probna općina nova;općina\n", u, perms)
	o2, err := ter.GetMunicipalityByID(ctx, opc.ID)
	if err != nil || o2.Name != "Probna općina nova" || o2.Email != "opc@primjer.hr" || o2.Phone != "031/000-006" || o2.Website != "https://opc.primjer.hr" {
		t.Errorf("općina bez zadnjih stupaca izgubila je podatke: %+v (%v)", o2, err)
	}
	posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja",
		"Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv\n"+strconvItoa(nas.ID)+";"+strconvItoa(opc.ID)+";;"+strconvItoa(zup.ID)+";;Probno Selo novo\n", u, perms)
	naselja, err := ter.ListSettlements(ctx, opc.ID, 0, "")
	if err != nil || len(naselja) != 1 || naselja[0].Name != "Probno Selo novo" || naselja[0].PostalCode != "31000" || naselja[0].Population != 500 {
		t.Errorf("naselje bez zadnjih stupaca izgubilo je podatke: %+v (%v)", naselja, err)
	}
}

func strconvItoa(n int) string { return strings.TrimSpace(fmt.Sprint(n)) }

// Uvoz naselja ne smije premjestiti naselje u drugu općinu: za takav redak
// mora javiti da se općina uvozom ne mijenja i ne brojiti ga među osvježene
// kad se ništa drugo nije promijenilo.
func TestUvozNaseljaNeMijenjaOpcinu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "naselja-opcina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	sse := service.NewSSEBroker()
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), sse)
	ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)
	th := NewTerritoriesHandler(ter, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()

	zup := &models.County{Code: "99", Name: "Probna županija"}
	if err := ter.CreateCounty(ctx, perms, zup); err != nil {
		t.Fatal(err)
	}
	opc1 := &models.Municipality{CountyID: zup.ID, Name: "Prva općina", Type: "općina"}
	opc2 := &models.Municipality{CountyID: zup.ID, Name: "Druga općina", Type: "općina"}
	if err := ter.CreateMunicipality(ctx, perms, opc1); err != nil {
		t.Fatal(err)
	}
	if err := ter.CreateMunicipality(ctx, perms, opc2); err != nil {
		t.Fatal(err)
	}
	nas := &models.Settlement{MunicipalityID: opc1.ID, CountyID: zup.ID, Name: "Probno Selo", PostalCode: "31000", Population: 500}
	if err := ter.CreateSettlement(ctx, perms, nas); err != nil {
		t.Fatal(err)
	}

	// 1. Promijenjena samo općina -> javlja poruku, 0 osvježenih, ostaje u prvoj općini
	csv1 := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv;Poštanski broj;Stanovnika\n%d;%d;Druga općina;%d;Probna županija;Probno Selo;31000;500\n",
		nas.ID, opc2.ID, zup.ID)
	loc := posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csv1, u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "osvježenih 0") || !strings.Contains(loc, "općina") {
		t.Fatalf("očekivana poruka o općini i 0 osvježenih, dobiveno: %s", loc)
	}
	lista, err := ter.ListSettlements(ctx, 0, 0, "")
	if err != nil || len(lista) != 1 || lista[0].MunicipalityID != opc1.ID {
		t.Fatalf("naselje je premješteno ili nestalo: %+v (%v)", lista, err)
	}

	// 2. Promijenjena općina + promijenjen broj stanovnika -> osvježi stanovnike,
	// ali svejedno javi da se općina uvozom ne mijenja i ostavi u prvoj općini
	csv2 := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv;Poštanski broj;Stanovnika\n%d;%d;Druga općina;%d;Probna županija;Probno Selo;31000;600\n",
		nas.ID, opc2.ID, zup.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csv2, u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "osvježenih 1") || !strings.Contains(loc, "općina") {
		t.Fatalf("očekivana poruka o općini uz 1 osvježeno, dobiveno: %s", loc)
	}
	lista, err = ter.ListSettlements(ctx, 0, 0, "")
	if err != nil || len(lista) != 1 || lista[0].MunicipalityID != opc1.ID || lista[0].Population != 600 {
		t.Fatalf("naselje nakon djelomičnog osvježenja: %+v (%v)", lista, err)
	}
}

// Broj retka u poruci o preskočenom retku mora biti isti kao u Excelu:
// broji zaglavlje, prazne retke usred tablice i ćelije s prijelomom retka
// kao jedan redak.
func TestUvozBrojRetkaKaoUExcelu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "brojevi-redaka.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	sse := service.NewSSEBroker()
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), sse)
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), sse)
	ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)
	th := NewTerritoriesHandler(ter, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}

	// 1. Sektori:
	// redak 1: zaglavlje
	// redak 2: valjani sektor s prijelomom retka u nazivu (u Excelu jedan redak)
	// redak 3: potpuno prazan redak
	// redak 4: prazan redak sa samo točka-zarezima
	// redak 5: neispravan sektor (prazan naziv) -> mora javiti „redak 5”
	csvSektori := "Oznaka;Naziv\n" +
		"F;\"Sektor F\ndrugi red\"\n" +
		"\n" +
		";\n" +
		"G;\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori", csvSektori, u, perms)
	if !strings.Contains(loc, "redak 5:") {
		t.Fatalf("sektori: očekivan „redak 5:”, dobiveno: %s", loc)
	}

	// 2. Firme:
	// redak 1: zaglavlje
	// redak 2: valjana firma s prijelomom retka u napomeni
	// redak 3: prazan redak
	// redak 4: firma s krivim OIB-om -> mora javiti „redak 4”
	csvFirme := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Dobra d.o.o.;Dobra;11111111111;;;;;;da;\"prvi\ndrugi\"\n" +
		"\n" +
		"Kriva d.o.o.;Kriva;123;;;;;;da;\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvFirme, u, perms)
	if !strings.Contains(loc, "redak 4 (Kriva d.o.o.):") {
		t.Fatalf("firme: očekivan „redak 4 (Kriva d.o.o.):”, dobiveno: %s", loc)
	}

	// 3. Teritoriji (županije):
	// redak 1: zaglavlje
	// redak 2: valjana županija s prijelomom retka u adresi/sjedištu
	// redak 3: prazan redak
	// redak 4: županija bez naziva -> mora javiti „redak 4”
	csvZup := "Broj;Šifra;Naziv;Sjedište\n" +
		";99;Probna županija;\"Grad\nCentar\"\n" +
		"\n" +
		";98;;\n"
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZup, u, perms)
	if !strings.Contains(loc, "redak 4:") {
		t.Fatalf("županije: očekivan „redak 4:”, dobiveno: %s", loc)
	}
}

// Kad čitanje postojećih zapisa pukne usred tablice, poruka mora navesti broj
// retka, koliko je do tada upisano i točnu uputu za ponovni uvoz (obećanje da
// se redci neće udvostručiti smije pisati samo za sektore i područja, ne za
// teritorije gdje redak bez broja pri ponovnom uvozu može nastati još jednom).
func TestUvozZaustavljenUsredTablicePoruka(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "stao-usred.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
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

	// Pripremi postojeći sektor E i pokvareni sektor K (level nije broj)
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "E", Name: "Sektor E"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "K", Name: "Kvarni"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE sectors SET level = 'nije-broj' WHERE id = 'K'`); err != nil {
		t.Fatal(err)
	}
	csvSektori := "Oznaka;Naziv\nF;Sektor F\nE;Sektor E novi\nK;Sektor K\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori", csvSektori, u, perms)
	for _, dio := range []string{"kod retka 4", "novih 1, osvježenih 1", "neće se udvostručiti"} {
		if !strings.Contains(loc, dio) {
			t.Errorf("sektori: nedostaje %q u poruci: %s", dio, loc)
		}
	}

	// Područja: redak 2 novo područje 2, redak 3 pokvareno područje 99
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 99, SectorID: "E", Name: "Kvarno"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE areas SET direct_to_sector = 'nije-broj' WHERE id = 99`); err != nil {
		t.Fatal(err)
	}
	csvPodrucja := "Sektor;BP;Naziv\nE;2;Mali sliv Dva\nE;99;Mali sliv Kvarno\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", csvPodrucja, u, perms)
	for _, dio := range []string{"kod retka 3", "novih 1, osvježenih 0", "neće se udvostručiti"} {
		if !strings.Contains(loc, dio) {
			t.Errorf("područja: nedostaje %q u poruci: %s", dio, loc)
		}
	}

	// Županije (dodana nova bez broja): redak 2 nova bez broja, redak 3 pokvarena županija
	kvarnaZup := &models.County{Code: "77", Name: "Kvarna", Seat: "Grad"}
	if err := ter.CreateCounty(ctx, perms, kvarnaZup); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE counties SET area_sqkm = 'nije-broj' WHERE id = ?`, kvarnaZup.ID); err != nil {
		t.Fatal(err)
	}
	csvZup := fmt.Sprintf("Broj;Šifra;Naziv;Sjedište\n;99;Probna županija;Probni Grad\n%d;77;Kvarna;Grad\n", kvarnaZup.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZup, u, perms)
	for _, dio := range []string{"kod retka 3", "novih 1, osvježenih 0", "retke bez broja"} {
		if !strings.Contains(loc, dio) {
			t.Errorf("županije (nova): nedostaje %q u poruci: %s", dio, loc)
		}
	}
	if strings.Contains(loc, "neće se udvostručiti") {
		t.Errorf("županije ne smiju obećati da se redci bez broja neće udvostručiti: %s", loc)
	}

	// Županije (samo osvježena): redak 2 osvježava postojeću, redak 3 pokvarena
	zup := &models.County{Code: "95", Name: "Dobra županija", Seat: "Dobar Grad"}
	if err := ter.CreateCounty(ctx, perms, zup); err != nil {
		t.Fatal(err)
	}
	csvZupOsv := fmt.Sprintf("Broj;Šifra;Naziv;Sjedište\n%d;95;Dobra županija nova;Dobar Grad\n%d;77;Kvarna;Grad\n", zup.ID, kvarnaZup.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZupOsv, u, perms)
	for _, dio := range []string{"kod retka 3", "novih 0, osvježenih 1", "Pokušaj ponovno."} {
		if !strings.Contains(loc, dio) {
			t.Errorf("županije (osvježena): nedostaje %q u poruci: %s", dio, loc)
		}
	}

	// Općine: redak 2 nova bez broja (ne čita postojeće), redak 3 traži postojeću kad je tablica pokvarena
	opc := &models.Municipality{CountyID: zup.ID, Name: "Dobra općina", Type: "općina"}
	if err := ter.CreateMunicipality(ctx, perms, opc); err != nil {
		t.Fatal(err)
	}
	kvarnaOpc := &models.Municipality{CountyID: zup.ID, Name: "Kvarna", Type: "općina"}
	if err := ter.CreateMunicipality(ctx, perms, kvarnaOpc); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE municipalities SET population = 'nije-broj' WHERE id = ?`, kvarnaOpc.ID); err != nil {
		t.Fatal(err)
	}
	csvOpc := fmt.Sprintf("Broj;Županija broj;Županija;Naziv;Vrsta\n;%d;;Nova općina;općina\n%d;%d;;Kvarna;općina\n", zup.ID, kvarnaOpc.ID, zup.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine", csvOpc, u, perms)
	for _, dio := range []string{"kod retka 3", "novih 1, osvježenih 0", "retke bez broja"} {
		if !strings.Contains(loc, dio) {
			t.Errorf("općine: nedostaje %q u poruci: %s", dio, loc)
		}
	}
	if strings.Contains(loc, "neće se udvostručiti") {
		t.Errorf("općine ne smiju obećati da se redci bez broja neće udvostručiti: %s", loc)
	}

	// Naselja: redak 2 ima zadanu županiju (upisuje se), redak 3 nema županiju pa čita pokvarenu tablicu općina
	csvNas := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv\n;%d;;%d;;Novo Selo\n;%d;;0;;Drugo Selo\n", opc.ID, zup.ID, kvarnaOpc.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csvNas, u, perms)
	for _, dio := range []string{"kod retka 3", "novih 1, osvježenih 0", "retke bez broja"} {
		if !strings.Contains(loc, dio) {
			t.Errorf("naselja: nedostaje %q u poruci: %s", dio, loc)
		}
	}
	if strings.Contains(loc, "neće se udvostručiti") {
		t.Errorf("naselja ne smiju obećati da se redci bez broja neće udvostručiti: %s", loc)
	}
}

// cutAreaPrefix preskače prazne oznake i odbija zapise u kojima nakon oznake
// slijedi slovo umjesto razmaka ili znamenke.
func TestCutAreaPrefixRubovi(t *testing.T) {
	if id, ok := cutAreaPrefix("bp 7", []string{"", "bp"}); !ok || id != 7 {
		t.Errorf("prazan predmetak nije preskočen: id=%d ok=%v", id, ok)
	}
	if id, ok := cutAreaPrefix("bpx 7", []string{"bp"}); ok || id != 0 {
		t.Errorf("slovo iza predmetka ne smije proći: id=%d ok=%v", id, ok)
	}
	if id, ok := cutAreaPrefix("bp 0", []string{"bp"}); ok || id != 0 {
		t.Errorf("nulti broj područja ne smije proći: id=%d ok=%v", id, ok)
	}
}

// Ponovni uvoz firme bez upisanog OIB-a pronalazi postojeću firmu po nazivu
// (neovisno o veličini slova) i osvježava je umjesto stvaranja duplikata.
func TestUvozFirmiPronalaziPoNazivuBezOIBa(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "firme-naziv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()
	if err := org.SaveContractor(ctx, perms, &models.Contractor{
		Name: "Bistra Gradnja d.o.o.", OIB: "22222222222", Phone: "031/100-100", Active: true,
	}, nil); err != nil {
		t.Fatal(err)
	}

	csvBezOIBa := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"BISTRA GRADNJA D.O.O.;Bistra;;Ulica 2;031/200-200;;;;da;\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvBezOIBa, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz po nazivu bez OIB-a nije uspio: %s", loc)
	}
	firme, err := org.ListContractors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(firme) != 1 || firme[0].Phone != "031/200-200" {
		t.Errorf("očekivana 1 osvježena firma, dobiveno: %+v", firme)
	}
}

// Uvoz novog naselja bez broja županije dopunjuje županiju iz odabrane općine,
// a redak s nepostojećim brojem naselja javlja grešku bez tvrdnje o promjeni općine.
func TestUvozNaseljaDopunaZupanijeINepoznatiID(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "naselja-dopuna.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	sse := service.NewSSEBroker()
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), sse)
	ter := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)
	th := NewTerritoriesHandler(ter, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()

	zup := &models.County{Code: "91", Name: "Bistra županija"}
	if err := ter.CreateCounty(ctx, perms, zup); err != nil {
		t.Fatal(err)
	}
	opc := &models.Municipality{CountyID: zup.ID, Name: "Bistra općina", Type: "općina"}
	if err := ter.CreateMunicipality(ctx, perms, opc); err != nil {
		t.Fatal(err)
	}

	// 1. Novo naselje bez županije (0) -> županija se preuzima iz općine
	csvDopuna := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv;Poštanski broj;Stanovnika\n;%d;;0;;Novo Bistrice;31200;120\n", opc.ID)
	loc := posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csvDopuna, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz naselja s dopunom županije nije uspio: %s", loc)
	}
	lista, err := ter.ListSettlements(ctx, opc.ID, 0, "")
	if err != nil || len(lista) != 1 || lista[0].CountyID != zup.ID || lista[0].Name != "Novo Bistrice" {
		t.Fatalf("županija naselja nije dopunjena iz općine: %+v (%v)", lista, err)
	}

	// 2. Redak s nepostojećim brojem naselja (99999) ne pada na provjeri promjene općine
	csvNepoznat := fmt.Sprintf("Broj;Grad/općina broj;Grad/općina;Županija broj;Županija;Naziv;Poštanski broj;Stanovnika\n99999;%d;;%d;;Nepostojeće Selo;31200;50\n", opc.ID, zup.ID)
	loc = posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "naselja", csvNepoznat, u, perms)
	if strings.Contains(loc, "općina naselja ne mijenja se uvozom") {
		t.Errorf("nepostojeći ID naselja ne smije javiti promjenu općine: %s", loc)
	}
}

func izveziCSVZaTest(t *testing.T, handler http.HandlerFunc, putanja string) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, putanja, nil)
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz %s: status %d (%s)", putanja, w.Code, w.Body.String())
	}
	return w.Body.String()
}

// Telefoni upisani samo znamenkama izvoze se u omotu ="…" kao OIB da im Excel
// ne skine vodeću nulu, a uvoz taj omot skida; krug izvoz → uvoz vraća točno
// isti telefon za sve oblike, i uvoz stare datoteke bez omota i dalje radi.
func TestCSVIzvozIUvozTelefona(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "telefoni-csv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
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

	// 1. Sektori: samo znamenke (oba stupca), s razmacima, +385, prazno, dva broja
	sektori := []*models.Sector{
		{ID: "S1", Name: "Sektor Jedan", Phone: "031123456", VgoPhone: "014567890", Level: 2},
		{ID: "S2", Name: "Sektor Dva", Phone: "031 123 456", VgoPhone: "+385 31 123 456", Level: 2},
		{ID: "S3", Name: "Sektor Tri", Phone: "", VgoPhone: "031123456, 098123456", Level: 2},
	}
	for _, s := range sektori {
		if err := org.SaveSector(ctx, perms, s, true); err != nil {
			t.Fatal(err)
		}
	}
	csvSektori := izveziCSVZaTest(t, oh.ExportSectorsCSV, "/organizacija/izvoz-sektori")
	for _, want := range []string{`"=""031123456"""`, `"=""014567890"""`} {
		if !strings.Contains(csvSektori, want) {
			t.Errorf("izvoz sektora ne štiti znamenke telefona (%s): %s", want, csvSektori)
		}
	}
	if loc := posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori", csvSektori, u, perms); !strings.Contains(loc, "success") {
		t.Fatalf("uvoz sektora nije uspio: %s", loc)
	}
	for _, want := range sektori {
		got, err := org.GetSector(ctx, want.ID)
		if err != nil || got.Phone != want.Phone || got.VgoPhone != want.VgoPhone {
			t.Errorf("sektor %s nakon kruga: (%q, %q), očekivano (%q, %q)", want.ID, got.Phone, got.VgoPhone, want.Phone, want.VgoPhone)
		}
	}
	// Stari format bez omota
	csvStariSektor := "Oznaka;Naziv;VGO;COP;Adresa;Telefon;E-pošta;Razina;Telefon odjela\nS1;Sektor Jedan;;;;031999888;;2;01999888\n"
	posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "sektori", csvStariSektor, u, perms)
	if got, err := org.GetSector(ctx, "S1"); err != nil || got.Phone != "031999888" || got.VgoPhone != "01999888" {
		t.Errorf("stari CSV sektora: (%q, %q) (%v)", got.Phone, got.VgoPhone, err)
	}

	// 2. Područja: Telefon ispostave
	podrucja := []*models.Area{
		{ID: 11, SectorID: "S1", Name: "Područje 11", VgiPhone: "031222333"},
		{ID: 12, SectorID: "S1", Name: "Područje 12", VgiPhone: "031 222 333"},
		{ID: 13, SectorID: "S1", Name: "Područje 13", VgiPhone: "+385 31 222 333"},
		{ID: 14, SectorID: "S1", Name: "Područje 14", VgiPhone: ""},
		{ID: 15, SectorID: "S1", Name: "Područje 15", VgiPhone: "031222333, 099222333"},
	}
	for _, a := range podrucja {
		if err := org.SaveArea(ctx, perms, a, true); err != nil {
			t.Fatal(err)
		}
	}
	csvPodrucja := izveziCSVZaTest(t, oh.ExportAreasCSV, "/organizacija/izvoz-podrucja")
	if !strings.Contains(csvPodrucja, `"=""031222333"""`) {
		t.Errorf("izvoz područja ne štiti znamenke telefona: %s", csvPodrucja)
	}
	if loc := posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", csvPodrucja, u, perms); !strings.Contains(loc, "success") {
		t.Fatalf("uvoz područja nije uspio: %s", loc)
	}
	for _, want := range podrucja {
		got, err := org.GetArea(ctx, want.ID)
		if err != nil || got.VgiPhone != want.VgiPhone {
			t.Errorf("područje %d nakon kruga: %q, očekivano %q", want.ID, got.VgiPhone, want.VgiPhone)
		}
	}
	csvStaroPodrucje := "Sektor;BP;Naziv;VGI;Podcentar;Licencirane firme;Izravno pod razinom 2;Telefon ispostave\nS1;11;Područje 11;;;;;031888777\n"
	posaljiCSVZaTest(t, oh.HandleImportCSV, "/organizacija/uvoz", "podrucja", csvStaroPodrucje, u, perms)
	if got, err := org.GetArea(ctx, 11); err != nil || got.VgiPhone != "031888777" {
		t.Errorf("stari CSV područja: %q (%v)", got.VgiPhone, err)
	}

	// 3. Licencirane firme: Telefon
	firme := []*models.Contractor{
		{Name: "Firma Jedan d.o.o.", OIB: "11111111111", Phone: "031333444", Active: true},
		{Name: "Firma Dva d.o.o.", OIB: "22222222222", Phone: "031 333 444", Active: true},
		{Name: "Firma Tri d.o.o.", OIB: "33333333333", Phone: "+385 31 333 444", Active: true},
		{Name: "Firma Četiri d.o.o.", OIB: "44444444444", Phone: "", Active: true},
		{Name: "Firma Pet d.o.o.", OIB: "55555555555", Phone: "031333444, 098333444", Active: true},
	}
	for _, c := range firme {
		if err := org.SaveContractor(ctx, perms, c, []models.ContractorAssignment{{AreaID: 11}}); err != nil {
			t.Fatal(err)
		}
	}
	csvFirme := izveziCSVZaTest(t, oh.ExportContractorsCSV, "/firme/izvoz")
	if !strings.Contains(csvFirme, `"=""031333444"""`) {
		t.Errorf("izvoz firmi ne štiti znamenke telefona: %s", csvFirme)
	}
	if loc := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvFirme, u, perms); !strings.Contains(loc, "success") {
		t.Fatalf("uvoz firmi nije uspio: %s", loc)
	}
	gotFirme, err := org.ListContractors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	poOIB := map[string]string{}
	for _, c := range gotFirme {
		poOIB[c.OIB] = c.Phone
	}
	for _, want := range firme {
		if poOIB[want.OIB] != want.Phone {
			t.Errorf("firma %s nakon kruga: %q, očekivano %q", want.OIB, poOIB[want.OIB], want.Phone)
		}
	}
	csvStaraFirma := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\nFirma Jedan d.o.o.;;11111111111;;031777666;;;;da;\n"
	posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csvStaraFirma, u, perms)
	gotFirme, err = org.ListContractors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range gotFirme {
		if c.OIB == "11111111111" && c.Phone != "031777666" {
			t.Errorf("stari CSV firme: %q", c.Phone)
		}
	}

	// 4. Županije: Telefon
	zupanije := []*models.County{
		{Code: "51", Name: "Županija 1", Phone: "031444555"},
		{Code: "52", Name: "Županija 2", Phone: "031 444 555"},
		{Code: "53", Name: "Županija 3", Phone: "+385 31 444 555"},
		{Code: "54", Name: "Županija 4", Phone: ""},
		{Code: "55", Name: "Županija 5", Phone: "031444555, 098444555"},
	}
	for _, z := range zupanije {
		if err := ter.CreateCounty(ctx, perms, z); err != nil {
			t.Fatal(err)
		}
	}
	csvZup := izveziCSVZaTest(t, th.ExportCountiesCSV, "/territories/export/counties")
	if !strings.Contains(csvZup, `"=""031444555"""`) {
		t.Errorf("izvoz županija ne štiti znamenke telefona: %s", csvZup)
	}
	if loc := posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvZup, u, perms); !strings.Contains(loc, "success") {
		t.Fatalf("uvoz županija nije uspio: %s", loc)
	}
	for _, want := range zupanije {
		got, err := ter.GetCountyByID(ctx, want.ID)
		if err != nil || got.Phone != want.Phone {
			t.Errorf("županija %d nakon kruga: %q, očekivano %q", want.ID, got.Phone, want.Phone)
		}
	}
	csvStaraZup := fmt.Sprintf("Broj;Šifra;Naziv;Sjedište;Župan;Površina km2;Stanovnika;E-pošta;Telefon;Web\n%d;51;Županija 1;;;0;0;;031666555;\n", zupanije[0].ID)
	posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "zupanije", csvStaraZup, u, perms)
	if got, err := ter.GetCountyByID(ctx, zupanije[0].ID); err != nil || got.Phone != "031666555" {
		t.Errorf("stari CSV županije: %q (%v)", got.Phone, err)
	}

	// 5. Gradovi i općine: Telefon
	opcine := []*models.Municipality{
		{CountyID: zupanije[0].ID, Name: "Općina 1", Type: "općina", Phone: "031555666"},
		{CountyID: zupanije[0].ID, Name: "Općina 2", Type: "općina", Phone: "031 555 666"},
		{CountyID: zupanije[0].ID, Name: "Općina 3", Type: "općina", Phone: "+385 31 555 666"},
		{CountyID: zupanije[0].ID, Name: "Općina 4", Type: "općina", Phone: ""},
		{CountyID: zupanije[0].ID, Name: "Općina 5", Type: "općina", Phone: "031555666, 098555666"},
	}
	for _, m := range opcine {
		if err := ter.CreateMunicipality(ctx, perms, m); err != nil {
			t.Fatal(err)
		}
	}
	csvOpc := izveziCSVZaTest(t, th.ExportMunicipalitiesCSV, "/territories/export/municipalities")
	if !strings.Contains(csvOpc, `"=""031555666"""`) {
		t.Errorf("izvoz općina ne štiti znamenke telefona: %s", csvOpc)
	}
	if loc := posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine", csvOpc, u, perms); !strings.Contains(loc, "success") {
		t.Fatalf("uvoz općina nije uspio: %s", loc)
	}
	for _, want := range opcine {
		got, err := ter.GetMunicipalityByID(ctx, want.ID)
		if err != nil || got.Phone != want.Phone {
			t.Errorf("općina %d nakon kruga: %q, očekivano %q", want.ID, got.Phone, want.Phone)
		}
	}
	csvStaraOpc := fmt.Sprintf("Broj;Županija broj;Županija;Naziv;Vrsta;Titula čelnika;Čelnik;Poštanski broj;Površina km2;Stanovnika;E-pošta;Telefon;Web\n%d;%d;;Općina 1;općina;;;;0;0;;031555444;\n", opcine[0].ID, zupanije[0].ID)
	posaljiCSVZaTest(t, th.HandleImportTerritoriesCSV, "/territories/uvoz", "opcine", csvStaraOpc, u, perms)
	if got, err := ter.GetMunicipalityByID(ctx, opcine[0].ID); err != nil || got.Phone != "031555444" {
		t.Errorf("stari CSV općine: %q (%v)", got.Phone, err)
	}
}
