package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// servisOkoline je servis s osnovnim alatima nad pravim servisima okoline
func servisOkoline(t *testing.T, o *okolina, sat func() time.Time) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: o.moduli, Znanje: o.znanje, Sat: sat})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// whoami: valjane dužnosti, sektori i područja s nazivom iz registra i
// moduli kao u izborniku; bez lozinke, e-pošte i telefona.
func TestWhoami(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	sad := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	s := servisOkoline(t, o, func() time.Time { return sad })
	istekla := vodocuvar()
	istekla.Title, istekla.AreaID, istekla.IsPrimary = "Istekla ispomoć", brojPtr(92), false
	istekla.ExpiresAt = new(sad.Add(-time.Hour))
	privremena := models.Duty{ID: uuid.New(), Title: "Rukovoditelj područja (ispomoć)", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: tekstPtr("P"), AreaID: brojPtr(91), IsActive: true, IsTemporary: true,
		ExpiresAt: new(sad.Add(48 * time.Hour))}
	k := izmisljeni("aanic", vodocuvar(), istekla, privremena)

	rez, err := s.Pozovi(ctx, k, "whoami", json.RawMessage(`{}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	ja := rez.(Ja)
	if ja.Username != "aanic" || ja.FullName != "Ana Anić" || ja.Organization != "VGI Ravnica" || ja.GlobalAdmin {
		t.Errorf("korisnik %+v", ja)
	}
	if ja.Role != models.RoleWaterGuard.Label() || len(ja.Duties) != 2 || !ja.Duties[1].Temporary || ja.Duties[1].ExpiresAt == nil {
		t.Errorf("uloga %q, dužnosti %+v", ja.Role, ja.Duties)
	}
	if d := ja.Duties[0]; d.Scope != string(models.ScopeSection) || strings.Join(d.Sections, ",") != "P.91.1" || d.AreaID != 91 || d.SectorID != "P" ||
		d.Covers != "dionica P.91.1" {
		t.Errorf("dužnost vodočuvara %+v", d)
	}
	// dužnost na cijelom području nema dionicu, i to piše riječima
	if c := ja.Duties[1].Covers; c != "cijelo branjeno područje 91 (Mali sliv Ravnica), bez zasebne dionice" {
		t.Errorf("obuhvat dužnosti na području %q", c)
	}
	if len(ja.Sectors) != 1 || ja.Sectors[0].Name != "Sektor P — izmišljeni" {
		t.Errorf("sektori %+v", ja.Sectors)
	}
	if len(ja.Areas) != 1 || ja.Areas[0].Name != "Mali sliv Ravnica" || ja.Areas[0].SectorID != "P" {
		t.Errorf("područja %+v (istekla dužnost ne daje područje 92)", ja.Areas)
	}
	var moduli []string
	for _, m := range ja.Modules {
		moduli = append(moduli, m.ID+"="+m.Label)
		if m.ID == models.ModuleReadings && !strings.Contains(m.Contains, "prognoze") {
			t.Errorf("Očitanja bez prognoza u contains: %q", m.Contains)
		}
	}
	ocekivani, err := o.moduli.Visibility(ctx, k.User, k.Perms)
	if err != nil {
		t.Fatal(err)
	}
	if len(moduli) != len(ocekivani.List()) || !strings.Contains(strings.Join(moduli, ","), models.ModuleReadings+"=Očitanja") {
		t.Errorf("moduli %v, izbornik %v", moduli, ocekivani.List())
	}
	b, err := json.Marshal(ja)
	if err != nil {
		t.Fatal(err)
	}
	for _, tajno := range []string{"tajni-sazetak", "aanic@primjer.test", "000-000"} {
		if strings.Contains(string(b), tajno) {
			t.Errorf("whoami vraća %q", tajno)
		}
	}

	// dužnost bez sektora i područja, i sektor kojeg nema u registru
	nepoznat := izmisljeni("iivic", models.Duty{Title: "Preglednik", Role: models.RoleViewer, ScopeType: models.ScopeAll, IsActive: true},
		models.Duty{Title: "Vodočuvar drugog sektora", Role: models.RoleWaterGuard, SectorID: tekstPtr("Q"), AreaID: brojPtr(99), IsActive: true})
	rez, err = s.Pozovi(ctx, nepoznat, "whoami", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	ja = rez.(Ja)
	if len(ja.Sectors) != 1 || ja.Sectors[0].ID != "Q" || ja.Sectors[0].Name != "" || len(ja.Areas) != 1 || ja.Areas[0].Name != "" {
		t.Errorf("nepoznata mjesta %+v %+v", ja.Sectors, ja.Areas)
	}
	if c := ja.Duties[0].Covers; c != "gleda sve sektore i branjena područja, ne upisuje" {
		t.Errorf("obuhvat preglednika %q", c)
	}

	// globalni administrator s užom dužnošću upisuje svugdje
	admin := izmisljeni("aadmin", models.Duty{Title: "Vodočuvar dionice P.91.1", Role: models.RoleWaterGuard,
		ScopeType: models.ScopeSection, SectorID: tekstPtr("P"), AreaID: brojPtr(91), SectionCodes: "P.91.1", IsActive: true})
	admin.User.IsGlobalAdmin = true
	rez, err = s.Pozovi(ctx, admin, "whoami", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	if ja = rez.(Ja); !ja.GlobalAdmin || ja.Duties[0].Covers != "dionica P.91.1; kao globalni administrator upisuje svugdje" {
		t.Errorf("globalni administrator: %v, %q", ja.GlobalAdmin, ja.Duties[0].Covers)
	}
}

// obuhvatDuznosti: sektor s imenom i bez njega, dužnost na dionicama bez
// upisanih dionica i dužnost bez ikakvog dosega
func TestObuhvatDuznosti(t *testing.T) {
	cuvar := string(models.RoleWaterGuard)
	sektori := []models.Sector{{ID: "P", Name: "Sektor P — izmišljeni"}, {ID: "R", Name: "Ravna i Brdo"}, {ID: "S", Name: "Sektor S"}}
	podrucja := []models.Area{{ID: 91, SectorID: "P", Name: "Mali sliv Ravnica"}}
	for _, c := range []struct {
		d    DuznostJa
		want string
	}{
		{DuznostJa{RoleID: cuvar, Sections: []string{"P.91.1", "P.91.2"}}, "dionice P.91.1, P.91.2"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSector), SectorID: "P"}, "cijeli sektor P (izmišljeni), bez zasebne dionice"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSector), SectorID: "Q"}, "cijeli sektor Q, bez zasebne dionice"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeArea), AreaID: 99}, "cijelo branjeno područje 99, bez zasebne dionice"},
		// terenska dužnost bez dionica pokriva cijelo područje, kao u pravima
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSection), AreaID: 91}, "cijelo branjeno područje 91 (Mali sliv Ravnica), bez zasebne dionice"},
		// dužnost područja pokriva cijelo područje i kad uz nju stoje dionice
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeArea), AreaID: 91, Sections: []string{"P.91.1"}}, "cijelo branjeno područje 91 (Mali sliv Ravnica), bez zasebne dionice"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSection), AreaID: 91, Sections: []string{"P.91.1"}}, "dionica P.91.1"},
		{DuznostJa{RoleID: string(models.RoleNationalLeader), Scope: string(models.ScopeAll)}, "svi sektori i branjena područja, bez zasebne dionice"},
		// gost i preglednik ne upisuju
		{DuznostJa{RoleID: string(models.RoleGuest), Scope: string(models.ScopeAll)}, "gleda sve sektore i branjena područja, ne upisuje"},
		{DuznostJa{RoleID: string(models.RoleViewer), Scope: string(models.ScopeArea), AreaID: 91}, "samo gleda, ne upisuje"},
		// ime sektora bez ponovljenog „Sektor R”
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSector), SectorID: "R"}, "cijeli sektor R (Ravna i Brdo), bez zasebne dionice"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSector), SectorID: "S"}, "cijeli sektor S, bez zasebne dionice"},
		{DuznostJa{RoleID: cuvar, Scope: string(models.ScopeSection)}, "doseg nije upisan"},
	} {
		if got := obuhvatDuznosti(c.d, sektori, podrucja); got != c.want {
			t.Errorf("%+v: %q, a treba %q", c.d, got, c.want)
		}
	}
}

// s pravima kakva program slaže iz dužnosti (NewUserPermissions)
func sPravima(k Korisnik) Korisnik {
	k.Perms = models.NewUserPermissions(*k.User)
	k.User = &k.Perms.User
	return k
}

// whoami: can_write uz modul po pravu upisa, ne po popisu modula. Gost i
// Preglednik vide Teren i Očitanja, ali ondje samo čitaju; vodočuvar
// upisuje na Terenu i u Očitanjima.
func TestWhoamiPravoUpisa(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	s := servisOkoline(t, o, time.Now)
	upisi := func(k Korisnik) map[string]bool {
		t.Helper()
		rez, err := s.Pozovi(ctx, k, "whoami", nil, "test")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, m := range rez.(Ja).Modules {
			out[m.ID] = m.CanWrite
		}
		return out
	}
	for _, uloga := range []models.Role{models.RoleGuest, models.RoleViewer} {
		k := sPravima(izmisljeni("bbabic", models.Duty{ID: uuid.New(), Title: uloga.Label(), Role: uloga,
			ScopeType: models.ScopeAll, SectorID: tekstPtr("P"), IsActive: true, IsPrimary: true}))
		moduli := upisi(k)
		for _, m := range []string{models.ModuleField, models.ModuleReadings} {
			if upisuje, vidi := moduli[m]; !vidi || upisuje {
				t.Errorf("%s, modul %s: vidi %v, can_write %v (treba vidjeti i samo čitati)", uloga, m, vidi, upisuje)
			}
		}
		for m, upisuje := range moduli {
			if upisuje {
				t.Errorf("%s upisuje u modulu %s", uloga, m)
			}
		}
	}

	moduli := upisi(sPravima(izmisljeni("aanic", vodocuvar())))
	if !moduli[models.ModuleField] || !moduli[models.ModuleReadings] {
		t.Errorf("vodočuvar ne upisuje na Terenu ili u Očitanjima: %v", moduli)
	}
	if upisuje, vidi := moduli[models.ModuleUsers]; vidi && upisuje {
		t.Error("vodočuvar ne upravlja djelatnicima")
	}

	// polje can_write je u JSON-u i kad je false, uz stara polja
	b, err := json.Marshal(ModulJa{ID: models.ModuleField, Label: "Teren", Contains: "obilazak"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"can_write":false`) || !strings.Contains(string(b), `"contains":"obilazak"`) {
		t.Errorf("modul u JSON-u: %s", b)
	}
}

// upisujeU: Administracija samo globalni administrator, Djelatnici samo
// uprava, ostalo svatko s pravom upisa; bez ovlasti nigdje
func TestUpisujeU(t *testing.T) {
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	uprava := &models.UserPermissions{AdminAreas: map[int]bool{91: true}}
	dionica := &models.UserPermissions{AllowedSections: map[string]bool{"P.91.1": true}}
	for _, c := range []struct {
		modul string
		perms *models.UserPermissions
		treba bool
	}{
		{models.ModuleAdmin, admin, true}, {models.ModuleAdmin, uprava, false},
		{models.ModuleUsers, uprava, true}, {models.ModuleUsers, dionica, false},
		{models.ModuleRegisters, dionica, true}, {models.ModuleJournals, &models.UserPermissions{}, false},
		{models.ModuleField, nil, false}, {models.ModuleUsers, nil, false}, {models.ModuleAdmin, nil, false},
	} {
		if got := upisujeU(c.modul, c.perms); got != c.treba {
			t.Errorf("upisujeU(%s, %+v) = %v", c.modul, c.perms, got)
		}
	}
}

// lazniUstroj javlja grešku sektora ili područja
type lazniUstroj struct{ sektori, podrucja error }

func (l lazniUstroj) ListSectors(context.Context) ([]models.Sector, error) { return nil, l.sektori }
func (l lazniUstroj) ListAreas(context.Context, string) ([]models.Area, error) {
	return nil, l.podrucja
}

func TestWhoamiGreske(t *testing.T) {
	ctx := context.Background()
	k := izmisljeni("aanic", vodocuvar())
	for ime, iz := range map[string]Izvori{
		"moduli":   {Moduli: lazneVidljivosti{err: errIzmisljena}, Ustroj: lazniUstroj{}, Sat: time.Now},
		"sektori":  {Moduli: lazneVidljivosti{}, Ustroj: lazniUstroj{sektori: errIzmisljena}, Sat: time.Now},
		"područja": {Moduli: lazneVidljivosti{}, Ustroj: lazniUstroj{podrucja: errIzmisljena}, Sat: time.Now},
	} {
		if _, err := iz.whoami(ctx, k, nil); err == nil {
			t.Errorf("%s: greška se izgubila", ime)
		}
	}
}

// search_knowledge vraća sjemenke i Pomoć s izvorom; prazan ili neispravan
// upit je greška, a broj pogodaka je od 1 do 10.
func TestSearchKnowledge(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	s := servisOkoline(t, o, nil)
	k := izmisljeni("aanic", vodocuvar())
	rez, err := s.Pozovi(ctx, k, "search_knowledge", json.RawMessage(`{"query":"proglašavanje obrane"}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	p := rez.(OdgovorZnanja).Results
	if len(p) == 0 || p[0].Link != "/pomoc#dionica-obrana" || p[0].Kind != kindPomoc || p[0].Text == "" || p[0].Snippet != "" {
		t.Fatalf("pogoci %+v", p)
	}
	for _, x := range p[1:] {
		if x.Text != "" || x.Snippet == "" || x.Link == "" {
			t.Errorf("drugi pogodak nije isječak s poveznicom: %+v", x)
		}
	}
	rez, err = s.Pozovi(ctx, k, "search_knowledge", json.RawMessage(`{"query":"whoami"}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	if p := rez.(OdgovorZnanja).Results; !slices.ContainsFunc(p, func(x PogodakJa) bool {
		return strings.HasPrefix(x.Link, "uputa:kako-raditi-s-gocopom#") && x.Kind == kindUputa
	}) {
		t.Errorf("opća sjemenka nije nađena: %+v", p)
	}
	rez, err = s.Pozovi(ctx, k, "search_knowledge", json.RawMessage(`{"query":"nepostojeći pojam"}`), "test")
	if err != nil || rez.(OdgovorZnanja).Results == nil {
		t.Errorf("bez pogodaka: %v, %v", rez, err)
	}
	for _, los := range []string{`{"query":"   "}`, `{"query":5}`, `nije json`} {
		if _, err := s.Pozovi(ctx, k, "search_knowledge", json.RawMessage(los), "test"); err == nil {
			t.Errorf("ulaz %s prošao", los)
		}
	}
	for ulaz, n := range map[string]int{`{"query":"a"}`: zadanoPogodaka, `{"query":"a","limit":0}`: zadanoPogodaka,
		`{"query":"a","limit":3}`: 3, `{"query":"a","limit":50}`: najvisePogodaka} {
		u, err := procitajUpitZnanja(json.RawMessage(ulaz))
		if err != nil || u.Limit != n {
			t.Errorf("%s: broj %d, želim %d (%v)", ulaz, u.Limit, n, err)
		}
	}
	if err := o.znanje.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pozovi(ctx, k, "search_knowledge", json.RawMessage(`{"query":"obrana"}`), "test"); err == nil {
		t.Error("pretraga zatvorenog znanja prošla")
	}
}
