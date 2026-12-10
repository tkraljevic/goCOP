package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Obrazac firme kroz pravi poslužitelj. Administrator vidi sve sektore s kvačicom
// „cijeli sektor”; uprava područja vidi samo svoj sektor i svoje područje, bez te
// kvačice. Firmu smije otvoriti tko vodi barem jedno njezino mjesto rada ili ako
// mjesta rada nema; tuđu firmu ne smije, kao ni firmu upisanu na cijeli sektor.
// Tko ne vodi ništa, obrazac ne otvara. Sve firme i osobe su izmišljene.
func TestObrazacFirmeKrozRute(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('Q', 'Sektor Q', 'VGO Drugo', 'COP Drugo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (2, 'Q', 'Drugi sliv', 'VGI Drugo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (3, 'P', 'Treći sliv', 'VGI Treće')`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	org := service.NewOrgService(repository.NewOrgRepository(o.baza, ledger.New(o.baza, "test")), service.NewSSEBroker())
	firme := map[string]*models.Contractor{
		"svoja":  {Name: "Primjer gradnja d.o.o.", Notes: "ugovor 2024.–2028.", Active: true},
		"tudja":  {Name: "Drugi nasip d.o.o.", Active: true},
		"sektor": {Name: "Sektorska d.d.", Active: false},
		"nigdje": {Name: "Bez mjesta j.d.o.o.", Active: true},
	}
	mjesta := map[string][]models.ContractorAssignment{
		"svoja": {{SectorID: "P", AreaID: 1}}, "tudja": {{SectorID: "Q", AreaID: 2}}, "sektor": {{SectorID: "P"}},
	}
	for k, c := range firme {
		if err := org.SaveContractor(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, c, mjesta[k]); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	s, err := NewServer("", o.auth, o.users, nil, nil, o.stations, nil, o.structures, o.readings, nil, o.moduli, nil, nil, org,
		SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	o.osobe["administrator"] = &models.User{ID: uuid.New(), Username: "aadmin", FullName: "Ante Antić", IsGlobalAdmin: true, IsActive: true}
	if err := o.userRepo.CreateUser(o.osobe["administrator"], nil); err != nil {
		t.Fatal(err)
	}
	otvori := func(tko, staza string) (int, string) {
		t.Helper()
		sesija := &models.Session{UserID: o.osobe[tko].ID, IPAddress: "192.168.1.50", UserAgent: "test", ExpiresAt: time.Now().Add(time.Hour)}
		if err := o.sesije.CreateSession(sesija); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, staza, nil)
		r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija.ID.String()})
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	uredi := func(k string) string { return "/firme/" + firme[k].ID + "/edit" }
	// kvacice vraća potvrdne okvire mjesta rada onako kako stoje na stranici:
	// „sector=P”, „area=1”, a označeni sa zvjezdicom na kraju.
	kvacice := func(html string) string {
		var van []string
		for _, m := range regexp.MustCompile(`<input type="checkbox" name="(sector|area)" value="([^"]+)" (checked)?>`).FindAllStringSubmatch(html, -1) {
			oznaka := m[1] + "=" + m[2]
			if m[3] != "" {
				oznaka += "*"
			}
			van = append(van, oznaka)
		}
		return strings.Join(van, " ")
	}

	for _, c := range []struct {
		tko, staza, kvacice string
		mora                []string
	}{
		{"administrator", "/firme/new", "sector=P area=1 area=3 sector=Q area=2",
			[]string{`data-naziv-stranice>Nova firma</h1>`, `name="active" value="1" checked>`, `>Upiši</button>`}},
		{"administrator", uredi("svoja"), "sector=P area=1* area=3 sector=Q area=2",
			[]string{`data-naziv-stranice>Uredi firmu</h1>`, `value="Primjer gradnja d.o.o."`, `>ugovor 2024.–2028.</textarea>`,
				`<input type="hidden" name="id" value="` + firme["svoja"].ID + `">`, `action="/firme/delete"`}},
		{"administrator", uredi("sektor"), "sector=P* area=1 area=3 sector=Q area=2",
			[]string{`value="Sektorska d.d."`, `name="active" value="1" >`}},
		{"administrator", uredi("tudja"), "sector=P area=1 area=3 sector=Q area=2*", []string{`value="Drugi nasip d.o.o."`}},
		{"rukovoditelj", "/firme/new", "area=1", []string{`data-naziv-stranice>Nova firma</h1>`, `<details class="fir-sektor" open>`}},
		{"rukovoditelj", uredi("svoja"), "area=1*", []string{`value="Primjer gradnja d.o.o."`}},
		{"rukovoditelj", uredi("nigdje"), "area=1", []string{`value="Bez mjesta j.d.o.o."`}},
	} {
		kod, html := otvori(c.tko, c.staza)
		if kod != http.StatusOK {
			t.Errorf("%s %s: %d", c.tko, c.staza, kod)
			continue
		}
		if dobio := kvacice(html); dobio != c.kvacice {
			t.Errorf("%s %s: mjesta rada %q, želi %q", c.tko, c.staza, dobio, c.kvacice)
		}
		for _, mora := range c.mora {
			if !strings.Contains(html, mora) {
				t.Errorf("%s %s: nema %q", c.tko, c.staza, mora)
			}
		}
	}

	for _, c := range []struct {
		tko, staza string
		kod        int
		poruka     string
	}{
		{"rukovoditelj", uredi("tudja"), http.StatusForbidden, "Ovu firmu smije uređivati samo tko vodi barem jedno od njenih mjesta rada"},
		{"rukovoditelj", uredi("sektor"), http.StatusForbidden, "Ovu firmu smije uređivati samo tko vodi barem jedno od njenih mjesta rada"},
		{"dežurni", "/firme/new", http.StatusForbidden, "Licencirane firme uređuje globalni administrator"},
		{"dežurni", uredi("svoja"), http.StatusForbidden, "Licencirane firme uređuje globalni administrator"},
		{"administrator", "/firme/nema-takve/edit", http.StatusNotFound, "404"},
		{"rukovoditelj", "/firme/nema-takve/edit", http.StatusNotFound, "404"},
	} {
		kod, tijelo := otvori(c.tko, c.staza)
		if kod != c.kod || !strings.Contains(tijelo, c.poruka) {
			t.Errorf("%s %s: %d %q, želi %d i %q", c.tko, c.staza, kod, strings.TrimSpace(tijelo), c.kod, c.poruka)
		}
	}
}
