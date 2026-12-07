package web

import (
	"context"
	"database/sql"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"reflect"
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

// okolinaDnevnika je vodočuvarski dnevnik kroz rute, s izmišljenim osobama:
// Pero Perić je vodočuvar, Ana Anić rukovoditeljica branjenog područja 1.
type okolinaDnevnika struct {
	vod       *service.VodocuvarService
	repo      *repository.VodocuvarRepository
	mux       *http.ServeMux
	users     *service.UserService
	vodocuvar *models.User
	rukovodi  *models.User
	baza      *sql.DB
	rec       *ledger.Recorder
	vodH      *VodocuvarHandler
	tmpl      func(stranica string) *template.Template
}

func novaOkolinaDnevnika(t *testing.T) *okolinaDnevnika {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dnevnik.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, address, phone, email) VALUES ('P', 'Sektor P', 'VGO Primjerica', 'COP Primjerica', 'Primjerska 1', '01/000-000', 'cop@primjer.hr')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Primjerica', 'VGI Primjerica', 'Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'd.o. r. Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-primjer")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	p, bp := "P", 1
	osoba := func(korisnik, ime string, d models.Duty) *models.User {
		t.Helper()
		u := &models.User{ID: uuid.New(), Username: korisnik, FullName: ime, IsActive: true}
		d.SectorID, d.IsPrimary = &p, true
		if err := userRepo.CreateUser(u, &d); err != nil {
			t.Fatal(err)
		}
		return u
	}
	o := &okolinaDnevnika{users: users, baza: baza, rec: rec}
	o.vodocuvar = osoba("pperic", "Pero Perić", models.Duty{Title: "Vodočuvar Primjerica", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, AreaID: &bp, SectionCodes: "P.1.1"})
	o.rukovodi = osoba("aanic", "Ana Anić", models.Duty{Title: "Rukovoditeljica BP 1", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, AreaID: &bp})

	orgRepo := repository.NewOrgRepository(baza, rec)
	o.repo = repository.NewVodocuvarRepository(baza, rec)
	o.vod = service.NewVodocuvarService(o.repo, users, "cop-primjer")
	o.vod.SetOrg(orgRepo)
	o.vod.SetWeather(nil)

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewVodocuvarHandler(func() *service.VodocuvarService { return o.vod }, users, func() *repository.OrgRepository { return orgRepo }, tmpl("vodocuvar.html"), tmpl("vodocuvar_list.html"))
	h.SetOpcije(func(context.Context) models.Opcije { return models.Opcije{} })
	o.vodH, o.tmpl = h, tmpl
	o.mux = http.NewServeMux()
	o.mux.HandleFunc("GET /vodocuvar", h.ShowPopis)
	o.mux.HandleFunc("GET /vodocuvar/dan", h.ShowDan)
	o.mux.HandleFunc("POST /vodocuvar/spremi", h.HandleSpremi)
	o.mux.HandleFunc("POST /vodocuvar/upis", h.HandleUpis)
	o.mux.HandleFunc("GET /vodocuvar/{id}", h.ShowList)
	return o
}

// zovi šalje zahtjev u ime osobe, s dužnostima kako ih vidi prijava
func (o *okolinaDnevnika) zovi(t *testing.T, u *models.User, metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if forma != nil {
		r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(metoda, putanja, nil)
	}
	cijeli, err := o.users.GetUserByID(u.ID)
	if err != nil || cijeli == nil {
		t.Fatalf("%s: %v", u.FullName, err)
	}
	c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, models.NewUserPermissions(*cijeli))
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(c))
	return w
}

func danZaTest(pomak int) string {
	return time.Now().In(models.Zagreb).AddDate(0, 0, pomak).Format("2006-01-02")
}

// Odluke (8. 10. 2026.), pitanja 5 i 6, kroz rute: rukovoditeljica upisuje
// bilješku na list za budući dan (nacrt bez broja), najviše 30 dana
// unaprijed; vodočuvar takav nacrt vidi kao „Nacrt bez broja”, s gumbom
// „Potpiši i predaj” koji se ne može pritisnuti, a predaja izravnim POST-om
// se odbija i upisano ostaje nacrt.
func TestBuduciDanKrozRute(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	prekosutra := danZaTest(2)
	dan, _ := time.ParseInLocation("2006-01-02", prekosutra, models.Zagreb)

	l := mustUnescape(o.zovi(t, o.rukovodi, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {o.vodocuvar.ID.String()}, "datum": {prekosutra}, "tekst": {"ophodnja nasipa svaka 2 sata"}}).Header().Get("Location"))
	if !strings.Contains(l, "na nacrtu lista bez broja od "+dan.Format("02.01.2006.")+" (broj dobiva prvim spremanjem kad taj dan počne)") {
		t.Fatalf("upis na budući dan: %s", l)
	}
	l = mustUnescape(o.zovi(t, o.rukovodi, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {o.vodocuvar.ID.String()}, "datum": {danZaTest(40)}, "tekst": {"predaleko"}}).Header().Get("Location"))
	if !strings.Contains(l, "error") || !strings.Contains(l, "najviše 30 dana unaprijed") {
		t.Errorf("upis dalje od 30 dana: %s", l)
	}

	// popis godine nacrta: 30. i 31. prosinca to je iduća godina
	godinaNacrta := "/vodocuvar?godina=" + dan.Format("2006")
	popis := o.zovi(t, o.rukovodi, http.MethodGet, godinaNacrta, nil).Body.String()
	for _, x := range []string{`max="` + danZaTest(30) + `"`, "Nacrt bez broja"} {
		if !strings.Contains(popis, x) {
			t.Errorf("knjige vodočuvara bez %q", x)
		}
	}
	if moj := o.zovi(t, o.vodocuvar, http.MethodGet, godinaNacrta, nil).Body.String(); !strings.Contains(moj, "Nacrt bez broja") || strings.Contains(moj, "(nepredan)") {
		t.Error("moj dnevnik: budući nacrt mora pisati „Nacrt bez broja”")
	}

	list := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+prekosutra, nil).Body.String()
	for _, x := range []string{"nacrt bez broja", "ophodnja nasipa svaka 2 sata", "potpisuje i predaje tek od 00:00 " + dan.Format("02.01.2006."), "disabled"} {
		if !strings.Contains(list, x) {
			t.Errorf("budući list bez %q", x)
		}
	}
	if strings.Contains(list, `value="predaj"`) {
		t.Error("budući list ne smije imati gumb predaje koji šalje obrazac")
	}
	// točka iza datuma završava i rečenicu
	if strings.Contains(list, dan.Format("02.01.2006.")+".") || !strings.Contains(list, "od 00:00 "+dan.Format("02.01.2006.")+" Broj dobiva") {
		t.Error("napomena o budućem danu: datum s dvije točke ili bez nastavka rečenice")
	}
	forma := url.Values{"datum": {prekosutra}, "od": {"07:00"}, "do": {"15:00"}, "opis": {"plan obilaska"}, "radnja": {"predaj"}}
	l = mustUnescape(o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma).Header().Get("Location"))
	if !strings.Contains(l, "error") || !strings.Contains(l, "tek kad taj dan počne") {
		t.Errorf("predaja budućeg lista: %s", l)
	}
	if spremljen, err := o.repo.ZaDan(context.Background(), o.vodocuvar.ID.String(), dan); err != nil || spremljen == nil || spremljen.Predan() || spremljen.Broj != 0 || spremljen.Opis != "plan obilaska" {
		t.Errorf("nakon odbijene predaje: %+v %v", spremljen, err)
	}

	// današnji list ima gumb predaje
	if danas := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+danZaTest(0), nil).Body.String(); !strings.Contains(danas, `value="predaj"`) || strings.Contains(danas, "nacrt bez broja") {
		t.Error("današnji list mora imati gumb „Potpiši i predaj”")
	}
	// dalje od 30 dana list se ne otvara
	if l := mustUnescape(o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+danZaTest(40), nil).Header().Get("Location")); !strings.Contains(l, "najviše 30 dana unaprijed") {
		t.Errorf("list dalje od 30 dana: %s", l)
	}
}

// Ispis knjige: preneseni listovi prvi, zatim po broju, a nacrti bez broja
// na kraju, po danu.
func TestRedoslijedUKnjizi(t *testing.T) {
	d := func(dan int) time.Time { return time.Date(2026, time.March, dan, 0, 0, 0, 0, models.Zagreb) }
	prenesen := models.VodocuvarskiList{ID: "p", Datum: d(20), Rekonstrukcija: true}
	prvi := models.VodocuvarskiList{ID: "a", Datum: d(10), Broj: 1}
	drugi := models.VodocuvarskiList{ID: "b", Datum: d(9), Broj: 2}
	nacrt := models.VodocuvarskiList{ID: "n", Datum: d(1)}
	kasniji := models.VodocuvarskiList{ID: "k", Datum: d(5)}
	for _, s := range []struct {
		a, b  models.VodocuvarskiList
		prije bool
	}{
		{prenesen, prvi, true},
		{prvi, drugi, true},
		{drugi, prvi, false},
		{drugi, nacrt, true},
		{nacrt, drugi, false},
		{prenesen, nacrt, true},
		{nacrt, kasniji, true},
		{kasniji, nacrt, false},
	} {
		if got := prijeUKnjizi(s.a, s.b); got != s.prije {
			t.Errorf("%s prije %s: %v, očekivano %v", s.a.ID, s.b.ID, got, s.prije)
		}
	}
}

// Prijava upisana na list bez broja to kaže, umjesto broja 000.
func TestListPrijaveBezBroja(t *testing.T) {
	p := &models.PrijavaSTerena{ListBroj: 7, Godina: 2026, Datum: time.Date(2026, time.March, 10, 9, 0, 0, 0, models.Zagreb)}
	if got := listPrijave(p); got != "007/2026" {
		t.Errorf("list s brojem: %q", got)
	}
	p.ListBroj = 0
	if got := listPrijave(p); got != "od 10.03.2026. (nacrt bez broja)" {
		t.Errorf("list bez broja: %q", got)
	}
}

// Popis nudi godine od godine najdaljeg dana za koji se list smije
// pripremiti unaprijed (30 dana) do najstarijeg lista: od 2. prosinca nacrt
// smije biti za siječanj iduće godine, pa popis nudi i tu godinu, inače
// takav nacrt (i rukovoditeljev „Upiši” na njega) ne bi bio ni u jednom
// popisu.
func TestGodineKnjigaSIducomGodinom(t *testing.T) {
	sat := func(mjesec time.Month, dan, sat int) time.Time {
		return time.Date(2026, mjesec, dan, sat, 0, 0, 0, models.Zagreb)
	}
	for _, s := range []struct {
		sad        time.Time
		najstarija int
		godine     []int
	}{
		{sat(time.December, 1, 23), 2025, []int{2026, 2025}},
		{sat(time.December, 2, 0), 2025, []int{2027, 2026, 2025}},
		{sat(time.December, 31, 23), 2026, []int{2027, 2026}},
		{sat(time.March, 10, 12), 2026, []int{2026}},
	} {
		if got := godineKnjiga(s.sad, s.najstarija); !reflect.DeepEqual(got, s.godine) {
			t.Errorf("%s: godine %v, očekivano %v", s.sad.Format("02.01.2006. 15:04"), got, s.godine)
		}
	}
}

// Predan list za dan koji još nije počeo (predan na čvoru 0.0.34) nema gumb
// „Ovjeri list”; današnji predan list ga ima
func TestBuduciPredanListBezGumbaOvjere(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	predan := func(pomak int) string {
		t.Helper()
		dan, _ := time.ParseInLocation("2006-01-02", danZaTest(pomak), models.Zagreb)
		kad := time.Now()
		l := &models.VodocuvarskiList{UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: dan, Broj: 5 + pomak,
			Od: "07:00", Do: "15:00", Opis: "obilazak nasipa", PredanoAt: &kad}
		if err := o.repo.Save(context.Background(), l); err != nil {
			t.Fatal(err)
		}
		return l.ID
	}
	if s := o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar/"+predan(1), nil).Body.String(); strings.Contains(s, "Ovjeri list") {
		t.Error("sutrašnji predan list ima gumb ovjere")
	}
	if s := o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar/"+predan(0), nil).Body.String(); !strings.Contains(s, "Ovjeri list") {
		t.Error("današnji predan list nema gumb ovjere")
	}
}

// Nacrt za dan koji još nije počeo i u PDF-u piše „nacrt bez broja”, i
// sam i u ispisu cijele knjige, da se ne zamijeni s nepotpisanom stranicom
// knjige; list s brojem i prenesen list tu oznaku nemaju (Odluke
// (8. 10. 2026.), pitanja 5 i 6)
func TestNacrtBezBrojaUPDFu(t *testing.T) {
	dan := time.Date(2026, time.March, 10, 0, 0, 0, 0, models.Zagreb)
	list := func(id string, broj int) models.VodocuvarskiList {
		return models.VodocuvarskiList{ID: id, UserID: "pero", Ime: "Pero Perić", Datum: dan, Broj: broj, Od: "07:00", Do: "15:00", Opis: "plan obilaska"}
	}
	nacrt, s := list("n", 0), list("a", 41)
	prenesen := list("p", 0)
	prenesen.Rekonstrukcija = true
	// PDF-ovi se crtaju uvijek (i na stroju CI-ja bez pdftotexta, da se kod
	// oznake izvede i izmjeri), a tekst se provjerava gdje ga se da pročitati
	nacrtPDF := PDFVodocuvarskiList(&nacrt, models.OrgTerms{}, nil, models.OtisciLista{})
	sPDF := PDFVodocuvarskiList(&s, models.OrgTerms{}, nil, models.OtisciLista{})
	knjigaPDF := PDFVodocuvarskaKnjiga([]models.VodocuvarskiList{s, nacrt, prenesen}, "Pero Perić", 2026, models.OrgTerms{}, nil, models.OtisciLista{}, nil)
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; PDF je nacrtan, a tekst se ne može provjeriti")
	}
	if tekst := pdfTekst(t, nacrtPDF); !strings.Contains(tekst, "nacrt bez broja") {
		t.Errorf("PDF nacrta bez broja: %s", tekst)
	}
	if tekst := pdfTekst(t, sPDF); strings.Contains(tekst, "nacrt bez broja") {
		t.Error("list s brojem ne smije nositi oznaku nacrta bez broja")
	}
	knjiga := pdfTekst(t, knjigaPDF)
	if strings.Count(knjiga, "nacrt bez broja") != 1 {
		t.Errorf("oznaka nacrta bez broja u knjizi %d puta, očekivano jednom", strings.Count(knjiga, "nacrt bez broja"))
	}
}

// Obrazac dnevnog lista po crtežu: povratak u Moju knjigu, „Današnji” samo na
// listu drugog dana, ista imena polja i Spremi kao prvi gumb u kodu, jer Enter u
// polju pritišće prvi gumb pa ne smije predati list. Tuđi nepredani list se samo
// čita, bez obrasca.
func TestObrazacListaPoCrtezu(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	ctx := t.Context()
	cijeli, err := o.users.GetUserByID(o.rukovodi.ID)
	if err != nil || cijeli == nil {
		t.Fatalf("rukovoditeljica: %v", err)
	}
	z, err := o.vod.ZadajZadatak(ctx, models.NewUserPermissions(*cijeli), cijeli, o.vodocuvar.ID.String(), "Obiđi nasip kod Primjerice", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if l := mustUnescape(o.zovi(t, o.rukovodi, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {o.vodocuvar.ID.String()}, "datum": {danZaTest(0)}, "tekst": {"Javi ako se nasip procijedi"}}).Header().Get("Location")); !strings.Contains(l, "success") {
		t.Fatalf("upis rukovoditeljice: %s", l)
	}

	danas := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+danZaTest(0), nil).Body.String()
	for _, x := range []string{
		`class="povratna-poveznica">← Moja knjiga`, `>u pisanju</span>`, `data-naziv-stranice="Dnevni list"`,
		`action="/vodocuvar/spremi"`, `name="datum"`, `name="od"`, `name="do"`, `name="prilike"`, `name="naredbe"`, `id="opis" name="opis"`, `name="zapazanja"`,
		`name="zadatak_status_` + z.ID + `"`, `name="zadatak_obavljeno_` + z.ID + `"`, `for="zadatak_obavljeno_` + z.ID + `"`,
		"Što je napravljeno ili zašto nije", "Ostale naredbe", "npr. što je primijećeno", "upisao Ana Anić",
	} {
		if !strings.Contains(danas, x) {
			t.Errorf("obrazac za danas nema %q", x)
		}
	}
	for _, x := range []string{`class="breadcrumb"`, ">Današnji list</a>", `name="lozinka"`} {
		if strings.Contains(danas, x) {
			t.Errorf("obrazac za danas ne smije imati %q", x)
		}
	}
	spremi, predaj := strings.Index(danas, `value="spremi"`), strings.Index(danas, `value="predaj"`)
	if spremi < 0 || predaj < spremi {
		t.Errorf("Spremi mora biti prvi gumb u kodu: spremi %d, predaj %d", spremi, predaj)
	}

	// list drugog dana vodi na današnji; budući dan i dalje ne predaje
	sutra := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+danZaTest(1), nil).Body.String()
	if !strings.Contains(sutra, `>Današnji list</a>`) || !strings.Contains(sutra, "disabled") || strings.Contains(sutra, `value="predaj"`) {
		t.Error("list za sutra mora imati „Današnji” i onemogućenu predaju")
	}

	// spremanje s obrasca i dalje upisuje odgovor na zadatak
	forma := url.Values{"datum": {danZaTest(0)}, "od": {"07:00"}, "do": {"15:00"}, "opis": {"obilazak nasipa"}, "radnja": {"spremi"},
		"zadatak_status_" + z.ID: {"OBAVLJEN"}, "zadatak_obavljeno_" + z.ID: {"obiđeno, bez oštećenja"}}
	w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
	if l := mustUnescape(w.Header().Get("Location")); !strings.Contains(l, "success") {
		t.Fatalf("spremanje: %s", l)
	}
	dan, err := time.ParseInLocation("2006-01-02", danZaTest(0), models.Zagreb)
	if err != nil {
		t.Fatal(err)
	}
	l, err := o.repo.ZaDan(ctx, o.vodocuvar.ID.String(), dan)
	if err != nil || l == nil {
		t.Fatalf("spremljen list: %v", err)
	}
	moj := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/"+l.ID, nil).Body.String()
	for _, x := range []string{"obiđeno, bez oštećenja", "/vodocuvar/" + l.ID + "/list.pdf", `value="obrisi"`, `class="btn btn-link">PDF lista`} {
		if !strings.Contains(moj, x) {
			t.Errorf("spremljen list nema %q", x)
		}
	}

	// rukovoditeljica isti list samo čita, bez obrasca
	tudji := o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar/"+l.ID, nil).Body.String()
	if !strings.Contains(tudji, `class="povratna-poveznica">← Vodočuvarski dnevnik`) || strings.Contains(tudji, `class="breadcrumb"`) || strings.Contains(tudji, `action="/vodocuvar/spremi"`) {
		t.Error("tuđi list za čitanje vodi natrag u knjige i nema obrazac")
	}

	// lozinka samo uz ključ, a uz simulaciju umjesto nje upozorenje
	iscrtaj := func(d VodocuvarPageData) string {
		t.Helper()
		var b strings.Builder
		d.List, d.Moj, d.Danas = l, true, danZaTest(0)
		if err := o.tmpl("vodocuvar_list.html").ExecuteTemplate(&b, "vodocuvar_list.html", d); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if s := iscrtaj(VodocuvarPageData{ImaKljuc: true}); !strings.Contains(s, `name="lozinka"`) || !strings.Contains(s, "Lozinka ga otključava i ne sprema se.") {
		t.Error("s ključem obrazac traži lozinku")
	}
	if s := iscrtaj(VodocuvarPageData{ImaKljuc: true, Simulacija: true}); strings.Contains(s, `name="lozinka"`) || !strings.Contains(s, "simuliranim ključem") || !strings.Contains(s, "BEZVRIJEDNO") {
		t.Error("uz simulaciju ključa nema lozinke, a ima upozorenje")
	}
}
