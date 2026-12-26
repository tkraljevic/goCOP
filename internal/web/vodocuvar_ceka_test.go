package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Naslovna kaže koliko listova čeka ovjeru, parafu ili predaju, a poveznica
// otvara baš toliko listova, i kad su iz dvije godine. Osobe su izmišljene.
func TestNaslovnaIPopisImajuJednakoListova(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	sad := time.Date(2025, 1, 10, 9, 0, 0, 0, models.Zagreb)
	o.vod.SetSat(func() time.Time { return sad })
	p, bp := "P", 1
	dionicar := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true}
	if err := repository.NewUserRepository(o.baza, o.rec).CreateUser(dionicar, &models.Duty{Title: "Rukovoditelj dionice", Role: models.RoleSectionLeader,
		ScopeType: models.ScopeSection, SectorID: &p, AreaID: &bp, SectionCodes: "P.1.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	list := func(dan time.Time, izmijeni func(*models.VodocuvarskiList)) {
		t.Helper()
		l, predan := o.nacrtLista(t, dan), dan.Add(16*time.Hour)
		l.PredanoAt = &predan
		izmijeni(l)
		if err := o.repo.Save(t.Context(), l); err != nil {
			t.Fatal(err)
		}
	}
	dan := func(mjesec time.Month, d int) time.Time {
		return time.Date(sad.Year(), mjesec, d, 0, 0, 0, 0, models.Zagreb)
	}
	// šest predanih, od njih jedan iz prošle godine i jedan već parafiran
	list(dan(1, -1), func(*models.VodocuvarskiList) {}) // 30. 12.
	for d := 2; d <= 5; d++ {
		list(dan(1, d), func(*models.VodocuvarskiList) {})
	}
	list(dan(1, 6), func(l *models.VodocuvarskiList) {
		l.Parafe = []models.Parafa{{UserID: dionicar.ID.String(), Ime: dionicar.FullName, Kad: sad}}
	})
	// tri nepredana, od njih jedan iz prošle godine
	for _, d := range []int{0, 7, 8} {
		list(dan(1, d), func(l *models.VodocuvarskiList) { l.PredanoAt = nil })
	}
	// ovjeren i prenesen iz ranije evidencije ne čekaju ništa
	list(dan(1, 9), func(l *models.VodocuvarskiList) { l.PotvrdenoAt, l.Potvrdio = &sad, "Ana Anić" })
	list(dan(-3, 5), func(l *models.VodocuvarskiList) { l.Rekonstrukcija = true })

	s := &Server{vodocuvar: o.vod}
	h := &DashboardHandler{izvori: IzvoriNaslovne{Listovi: s.listoviNaslovne, CekajuParafu: s.cekajuParafuNaslovne, Nepredani: s.nepredaniUSektoru}}
	podrucje := h.zaRijesitiPodrucja(t.Context(), dozvole(t, o, o.rukovodi), models.Duty{SectorID: &p, AreaID: &bp}, sad).Redovi
	nepredani, err := s.nepredaniUSektoru(t.Context(), dozvole(t, o, o.rukovodi), "P")
	if err != nil || len(podrucje) != 2 {
		t.Fatalf("kartica područja %+v, nepredani %v", podrucje, err)
	}
	parafa, _ := h.zaRijesitiNaPodrucju(t.Context(), dozvole(t, o, dionicar), "P", 1, sad)
	for _, c := range []struct {
		sto    string
		redak  RedakKartice
		osoba  *models.User
		glavno string
		listova,
		uProsloj int
		natpis string
	}{
		{"ovjera", podrucje[0], o.rukovodi, "6 dnevnih listova čeka ovjeru", 6, 1, "samo listovi koji čekaju ovjeru"},
		{"nepredani područja", podrucje[1], o.rukovodi, "3 dnevna lista nisu predana", 3, 1, "samo listovi koji nisu predani"},
		{"nepredani sektora", redoviNepredanih(map[string][]models.VodocuvarskiList{"P": nepredani})[0], o.rukovodi, "3 dnevna lista nisu predana", 3, 1, "samo listovi koji nisu predani"},
		{"parafa", parafa[0], dionicar, "5 dnevnih listova čeka parafu", 5, 1, "samo listovi koji čekaju tvoju parafu"},
	} {
		t.Run(c.sto, func(t *testing.T) {
			if c.redak.Glavno != c.glavno || strings.Contains(c.redak.URL, "godina") {
				t.Errorf("redak %q → %s, želim %q bez godine", c.redak.Glavno, c.redak.URL, c.glavno)
			}
			listova := func(dodatak string) int {
				return strings.Count(o.stranica(t, c.osoba, c.redak.URL+dodatak), `<li><a class="moj-list`)
			}
			if n := listova(""); n != c.listova {
				t.Errorf("na popisu %d listova, a na Naslovnoj %d", n, c.listova)
			}
			if n := listova("&godina=2024"); n != c.uProsloj {
				t.Errorf("uz godinu 2024. na popisu %d listova, želim %d", n, c.uProsloj)
			}
			ocekuj(t, c.sto, o.stranica(t, c.osoba, c.redak.URL), []string{`<option value="" selected>sve godine</option>`, `" checked onchange="this.form.submit()"> ` + c.natpis}, nil)
			if n := listova("&podrucje=2"); strings.HasPrefix(c.sto, "nepredani sektora") && n != 0 {
				t.Errorf("na drugom području %d listova", n)
			}
		})
	}
	// bez odabira popis je kao i dosad: tekuća godina, bez „sve godine”
	ocekuj(t, "bez odabira", o.stranica(t, o.rukovodi, "/vodocuvar?sektor=P&ceka=nesto"),
		[]string{`name="ceka" value="1"  onchange`, "samo listovi koji čekaju ovjeru"}, []string{"sve godine", `<li><a class="moj-list`})
}

// Kad se listovi ne daju pročitati, popis to kaže. Prije su knjige bile prazne
// bez ikakve poruke, kao da nijedan list ne čeka ovjeru.
func TestPopisKazeDaListoviNisuProcitani(t *testing.T) {
	const poruka = "Dnevni listovi vodočuvara nisu pročitani, pa ih u knjigama nema, ni onih koji čekaju ovjeru."
	o := novaOkolinaDnevnika(t)
	o.nacrtLista(t, time.Date(2025, 1, 9, 0, 0, 0, 0, models.Zagreb))
	odabiri := []string{"", "?ceka=1", "?ceka=parafa", "?ceka=predaja"}
	for _, odabir := range odabiri {
		ocekuj(t, "pročitani "+odabir, o.stranica(t, o.rukovodi, "/vodocuvar"+odabir), nil, []string{poruka})
	}
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_listovi RENAME TO vodocuvarski_listovi_nema`); err != nil {
		t.Fatal(err)
	}
	for _, odabir := range odabiri {
		ocekuj(t, "nepročitani "+odabir, o.stranica(t, o.rukovodi, "/vodocuvar"+odabir), []string{poruka}, nil)
	}
	ocekuj(t, "uz drugu poruku", o.stranica(t, o.rukovodi, "/vodocuvar?error=zadatak+nije+zadan"), []string{"zadatak nije zadan " + poruka}, nil)
}

// Vlastiti listovi i područja u filtru koji se ne daju pročitati ne izgledaju
// kao da ih nema
func TestPopisKazeDaVlastitiListoviIPodrucjaNisuProcitani(t *testing.T) {
	const (
		listovi  = "Tvoji dnevni listovi sada se ne mogu prikazati. To ne znači da su obrisani."
		podrucja = "Branjena područja za filtar nisu pročitana."
		prazno   = "još nema listova"
		pocetna  = "/vodocuvar?sektor=P&podrucje=1"
	)
	o := novaOkolinaDnevnika(t)
	ocekuj(t, "prazna knjiga", o.stranica(t, o.vodocuvar, pocetna), []string{prazno}, []string{listovi, podrucja})
	preimenuj := func(iz, u string) {
		t.Helper()
		if _, err := o.baza.Exec(`ALTER TABLE ` + iz + ` RENAME TO ` + u); err != nil {
			t.Fatal(err)
		}
	}
	preimenuj("vodocuvarski_listovi", "listovi_nema")
	ocekuj(t, "nepročitani listovi", o.stranica(t, o.vodocuvar, pocetna), []string{listovi}, []string{prazno, podrucja, "Dnevni listovi vodočuvara nisu pročitani"})
	preimenuj("listovi_nema", "vodocuvarski_listovi")
	r := httptest.NewRequest(http.MethodGet, pocetna, nil)
	perms := dozvole(t, o, o.vodocuvar)
	preimenuj("duties", "duties_nema")
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, &perms.User), contextKeyPerms, perms)))
	ocekuj(t, "račun se ne da ponovno pročitati", w.Body.String(), []string{"Današnji list"}, nil)
	preimenuj("duties_nema", "duties")
	preimenuj("areas", "areas_nema")
	ocekuj(t, "vodočuvar bez filtra", o.stranica(t, o.vodocuvar, pocetna), []string{prazno}, []string{podrucja})
	ocekuj(t, "nepročitana područja", o.stranica(t, o.rukovodi, pocetna),
		[]string{podrucja, `<option value="1" selected>područja nisu pročitana</option>`}, []string{listovi, `name="podrucje" onchange="this.form.submit()" disabled`})
}

// dozvole su prava osobe, kako ih vidi prijava
func dozvole(t *testing.T, o *okolinaDnevnika, u *models.User) *models.UserPermissions {
	t.Helper()
	cijeli, err := o.users.GetUserByID(u.ID)
	if err != nil || cijeli == nil {
		t.Fatalf("%s: %v", u.FullName, err)
	}
	return models.NewUserPermissions(*cijeli)
}
