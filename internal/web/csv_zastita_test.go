package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Izvoz očitanja u CSV štiti slobodan tekst koji počinje znakom formule
// (=, +, -, @, tabulator, novi redak) jednostrukim navodnikom, a brojeve
// (uključujući negativan vodostaj i temperaturu) i datume ne dira.
// Povratni uvoz iste datoteke skida samo zaštitu koju je izvoz stavio:
// napomena koja stvarno počinje jednostrukim navodnikom ostaje ista, i
// nijedno očitanje ne javlja izmjenu. Podaci su izmišljeni.
func TestOcitanjaCSVZastitaIPovratniUvoz(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	cm := func(v int) *int { return &v }
	temp := func(v float64) *float64 { return &v }

	slucajevi := []struct {
		sat      int
		level    int
		tC       *float64
		observer string
		note     string
		izvozObs string
		izvozNot string
	}{
		{0, -118, temp(-2.5), "=Ana", "=SUM(A1:A2)", "'=Ana", "'=SUM(A1:A2)"},
		{1, 120, nil, "+Pero", "+5 cm iznad nule", "'+Pero", "'+5 cm iznad nule"},
		{2, -5, nil, "-Marko", "-10 cm bilješka", "'-Marko", "'-10 cm bilješka"},
		{3, 0, nil, "@Ivana", "@vodocuvar provjeri", "'@Ivana", "'@vodocuvar provjeri"},
		{4, 15, nil, "\tIvo", "\tuvučena napomena", "'\tIvo", "'\tuvučena napomena"},
		{5, 25, nil, "\nMaja", "\nnovi redak", "'\nMaja", "'\nnovi redak"},
		{6, 35, nil, "\rLuka", "\rpovratak", "'\rLuka", "'\rpovratak"},
		{7, 45, nil, "'Navodnik", "'obična napomena s navodnikom", "'Navodnik", "'obična napomena s navodnikom"},
		{8, 55, nil, "'=NavodnikJednako", "'=1+1 stvarni navodnik", "''=NavodnikJednako", "''=1+1 stvarni navodnik"},
		{9, 65, nil, "''+Dva", "'", "'''+Dva", "'"},
		{10, 75, nil, "Petar Perić", "Obična napomena", "Petar Perić", "Obična napomena"},
	}

	postojeca := map[uuid.UUID]models.Reading{}
	for _, s := range slucajevi {
		rd := models.Reading{
			ID: uuid.New(), StationID: p.letva.ID.String(),
			MeasuredAt: time.Date(2026, 9, 7, s.sat, 0, 0, 0, models.Zagreb).UTC(),
			LevelCm:    cm(s.level), TempC: s.tC,
			Observer: s.observer, Note: s.note,
			Source: models.ReadingSourceManual, UserID: p.osobe["uprava"].ID.String(),
		}
		if err := p.ocitanja.Create(ctx, &rd); err != nil {
			t.Fatal(err)
		}
		postojeca[rd.ID] = rd
	}

	w := p.posalji("uprava", http.MethodGet, "/readings/station/"+p.letva.ID.String()+"/ocitanja.csv?pogled=sve", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz: %d %s", w.Code, w.Body.String())
	}
	redci := citajCSV(t, w.Body.String())
	if len(redci) != len(slucajevi)+1 {
		t.Fatalf("redaka = %d, očekivano %d", len(redci), len(slucajevi)+1)
	}
	for i, s := range slucajevi {
		r := redci[i+1]
		if strings.HasPrefix(r[1], "'") {
			t.Errorf("redak %d: datum ne smije imati navodnik: %q", i, r[1])
		}
		if strings.HasPrefix(r[2], "'") {
			t.Errorf("redak %d: vodostaj ne smije imati navodnik: %q", i, r[2])
		}
		if i == 0 && (r[2] != "-118" || r[4] != "-2,5") {
			t.Errorf("redak 0: negativni brojevi promijenjeni: vodostaj=%q temp=%q", r[2], r[4])
		}
		if r[6] != s.izvozObs || r[7] != s.izvozNot {
			t.Errorf("redak %d: izvoz ocitao=%q (želim %q), napomena=%q (želim %q)", i, r[6], s.izvozObs, r[7], s.izvozNot)
		}
	}

	// povratni uvoz iste datoteke ne mijenja ništa
	ucitano, err := citajOcitanja(w.Body.Bytes(), postojeca)
	if err != nil {
		t.Fatalf("citajOcitanja: %v", err)
	}
	if len(ucitano) != len(slucajevi) {
		t.Fatalf("učitano %d, očekivano %d", len(ucitano), len(slucajevi))
	}
	for _, r := range ucitano {
		if r.Greska != "" || r.Mijenja() || len(r.Izmjene) != 0 {
			t.Errorf("redak %d (%s): greška=%q izmjene=%+v", r.Redak, r.ID, r.Greska, r.Izmjene)
		}
		staro := postojeca[r.ID]
		if r.Novo.Observer != staro.Observer || r.Novo.Note != staro.Note {
			t.Errorf("redak %d: ocitao=%q (bilo %q), napomena=%q (bilo %q)", r.Redak, r.Novo.Observer, staro.Observer, r.Novo.Note, staro.Note)
		}
	}
}

// Ostali CSV izvozi u paketu web (organizacija, firme, teritoriji, arhiva)
// također štite slobodan tekst, a brojeve i csvText za OIB/telefon ne diraju.
func TestOstaliCSVIzvoziStiteSlobodanTekst(t *testing.T) {
	p := posluziteljArhive(t)
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")

	// 1. Arhiva s opasnim nazivom izvora i negativnim vodostajem
	p.s.SetArhiva(arhivaBrojki(t, nil,
		spojArhive("primjerovo", "vodostaj", "dnevni", danArhive1, -120, "=vanjski", 1),
	))
	w := p.posalji("dežurni", http.MethodGet, "/readings/station/"+p.letva.ID.String()+"/izvoz.csv?god=2014", nil, "")
	redci := citajCSV(t, w.Body.String())
	if len(redci) != 2 || redci[1][1] != "-120" || redci[1][2] != "'=vanjski" {
		t.Errorf("arhiva CSV: %q", redci)
	}

	// 2. Organizacija i firme
	orgSvc := service.NewOrgService(repository.NewOrgRepository(p.baza, rec), service.NewSSEBroker())
	orgH := NewOrgHandler(orgSvc, nil, nil, nil, nil, nil, nil, nil)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	if err := orgSvc.SaveContractor(ctx, admin, &models.Contractor{
		Name: "=Firma d.o.o.", ShortName: "+Firma", OIB: "01020304058",
		Address: "-Ulica 1", Phone: "031123456", Email: "@firma.primjer", Contact: "=Ivo", Notes: "+Napomena", Active: true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	rw := httptest.NewRecorder()
	orgH.ExportContractorsCSV(rw, httptest.NewRequest(http.MethodGet, "/firme.csv", nil))
	firme := citajCSV(t, rw.Body.String())
	if len(firme) < 2 || firme[1][0] != "'=Firma d.o.o." || firme[1][1] != "'+Firma" ||
		firme[1][2] != `="01020304058"` || firme[1][3] != "'-Ulica 1" ||
		firme[1][4] != `="031123456"` || firme[1][5] != "'@firma.primjer" ||
		firme[1][6] != "'=Ivo" || firme[1][9] != "'+Napomena" {
		t.Errorf("firme CSV: %q", firme)
	}

	if _, err := p.baza.Exec(`UPDATE sectors SET name = '=Sektor P', email = '+s@primjer' WHERE id = 'P'`); err != nil {
		t.Fatal(err)
	}
	rw = httptest.NewRecorder()
	orgH.ExportSectorsCSV(rw, httptest.NewRequest(http.MethodGet, "/organizacija/sektori.csv", nil))
	sektori := citajCSV(t, rw.Body.String())
	if len(sektori) < 2 || sektori[1][1] != "'=Sektor P" || sektori[1][6] != "'+s@primjer" {
		t.Errorf("sektori CSV: %q", sektori)
	}

	if _, err := p.baza.Exec(`UPDATE areas SET name = '-Područje 1' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	rw = httptest.NewRecorder()
	orgH.ExportAreasCSV(rw, httptest.NewRequest(http.MethodGet, "/organizacija/podrucja.csv", nil))
	podrucja := citajCSV(t, rw.Body.String())
	if len(podrucja) < 2 || podrucja[1][1] != "1" || podrucja[1][2] != "'-Područje 1" {
		t.Errorf("područja CSV: %q", podrucja)
	}

	// 3. Teritoriji (županija, općina, naselje)
	terrSvc := service.NewTerritoryService(repository.NewTerritoryRepository(p.baza, rec), nil)
	terrH := NewTerritoriesHandler(terrSvc, nil)
	zupObj := &models.County{
		Code: "=Z1", Name: "+Županija", Seat: "-Sjedište", Prefect: "@Župan",
		AreaSqKm: 100, Population: 5000, Email: "=z@primjer", Phone: "031999888", Website: "https://primjer.test",
	}
	if err := terrSvc.CreateCounty(ctx, admin, zupObj); err != nil {
		t.Fatal(err)
	}
	rw = httptest.NewRecorder()
	terrH.ExportCountiesCSV(rw, httptest.NewRequest(http.MethodGet, "/territories/zupanije.csv", nil))
	zup := citajCSV(t, rw.Body.String())
	zadnja := zup[len(zup)-1]
	if zadnja[1] != "'=Z1" || zadnja[2] != "'+Županija" || zadnja[3] != "'-Sjedište" ||
		zadnja[4] != "'@Župan" || zadnja[5] != "100" || zadnja[7] != "'=z@primjer" ||
		zadnja[8] != `="031999888"` || zadnja[9] != "https://primjer.test" {
		t.Errorf("županije CSV: %q", zadnja)
	}

	opcObj := &models.Municipality{
		CountyID: zupObj.ID, Name: "=Općina", Type: "OPCINA", HeadTitle: "-Načelnik",
		HeadName: "@Marko", PostalCode: "31000", AreaSqKm: 12.5, Population: 900,
	}
	if err := terrSvc.CreateMunicipality(ctx, admin, opcObj); err != nil {
		t.Fatal(err)
	}
	rw = httptest.NewRecorder()
	terrH.ExportMunicipalitiesCSV(rw, httptest.NewRequest(http.MethodGet, "/territories/gradovi-i-opcine.csv", nil))
	opcine := citajCSV(t, rw.Body.String())
	zOpc := opcine[len(opcine)-1]
	if zOpc[2] != "'+Županija" || zOpc[3] != "'=Općina" || zOpc[5] != "'-Načelnik" || zOpc[6] != "'@Marko" || zOpc[8] != "12,5" {
		t.Errorf("općine CSV: %q", zOpc)
	}

	if err := terrSvc.CreateSettlement(ctx, admin, &models.Settlement{
		CountyID: zupObj.ID, MunicipalityID: opcObj.ID, Name: "-Naselje", PostalCode: "31000", Population: 100,
	}); err != nil {
		t.Fatal(err)
	}
	rw = httptest.NewRecorder()
	terrH.ExportSettlementsCSV(rw, httptest.NewRequest(http.MethodGet, "/territories/naselja.csv", nil))
	naselja := citajCSV(t, rw.Body.String())
	zNas := naselja[len(naselja)-1]
	if zNas[2] != "'=Općina" || zNas[4] != "'+Županija" || zNas[5] != "'-Naselje" {
		t.Errorf("naselja CSV: %q", zNas)
	}

	// rubni slučaj za poljeTeksta izvan granica
	if got := poljeTeksta([]string{"a"}, -1); got != "" {
		t.Errorf("poljeTeksta(-1) = %q", got)
	}
	if got := poljeTeksta([]string{"a"}, 5); got != "" {
		t.Errorf("poljeTeksta(5) = %q", got)
	}
}

// Popis tvrtki, sektora, područja i teritorija izvezen pa vraćen u program ne
// mijenja podatke: zaštitni navodnik ostaje u tablici.
func TestVracenCSVOrganizacijeBezZastite(t *testing.T) {
	tvrtka := models.Contractor{Name: "-Primjer d.o.o.", ShortName: "=PR", Address: "+Ulica 1", Email: "@pr.example", Contact: "'Ivo'", Notes: "- radi vikendom"}
	c := firmaIzCSV([]string{csvSiguran(tvrtka.Name), csvSiguran(tvrtka.ShortName), "", csvSiguran(tvrtka.Address), "", csvSiguran(tvrtka.Email),
		csvSiguran(tvrtka.Contact), "", "da", csvSiguran(tvrtka.Notes)}, &tvrtka)
	if c.Name != tvrtka.Name || c.ShortName != tvrtka.ShortName || c.Address != tvrtka.Address || c.Email != tvrtka.Email ||
		c.Contact != tvrtka.Contact || c.Notes != tvrtka.Notes {
		t.Errorf("tvrtka nakon povratka: %+v", c)
	}
	for _, izvorno := range []string{"-Područje", "'=x", "'Ivo'", "Primjerovo", "", "-"} {
		red := []string{csvSiguran(izvorno)}
		if got := cell(red, 0); got != izvorno {
			t.Errorf("cell(%q) = %q", red[0], got)
		}
		if got := polje(red, 0, "staro"); got != izvorno {
			t.Errorf("polje(%q) = %q", red[0], got)
		}
	}
	if got := polje(nil, 0, "staro"); got != "staro" || cell(nil, 0) != "" {
		t.Errorf("stupca nema: %q %q", got, cell(nil, 0))
	}
}
