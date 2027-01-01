package web

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/mletva"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/ulogecvora"
)

// okolinaAdministracije je ulazna stranica Administracije nad pravom bazom
type okolinaAdministracije struct {
	h        *AdminHandler
	baza     *sql.DB
	peers    *peers.Service
	org      *repository.OrgRepository
	korisnci *repository.UserRepository
}

func novaOkolinaAdministracije(t *testing.T) *okolinaAdministracije {
	t.Helper()
	p, baza := cvorIBazaZaWeb(t, "cop-osijek")
	rec := ledger.New(baza, "cop-osijek")
	orgRepo := repository.NewOrgRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(userRepo, repository.NewSessionRepository(baza))
	users := service.NewUserService(userRepo, auth, service.NewSSEBroker())
	h := NewAdminHandler(service.NewOrgService(orgRepo, service.NewSSEBroker()), users, p, predlozakStranice(t, "administracija.html"), nil)
	return &okolinaAdministracije{h: h, baza: baza, peers: p, org: orgRepo, korisnci: userRepo}
}

// prikazi iscrtava ulaznu stranicu za osobu s tim pravima i modulima
func (o *okolinaAdministracije) prikazi(t *testing.T, perms *models.UserPermissions, moduli models.Visibility) string {
	t.Helper()
	u := perms.User
	r := zahtjevSKorisnikom(httptest.NewRequest(http.MethodGet, "/administracija", nil), &u, perms)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyModules, moduli))
	w := httptest.NewRecorder()
	o.h.ShowAdmin(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("ulazna stranica: %d %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

// skupinaNaStranici je odjeljak skupine; prazno kad ga nema
func skupinaNaStranici(html, id string) string {
	i := strings.Index(html, `id="`+id+`"`)
	if i < 0 {
		return ""
	}
	kraj := strings.Index(html[i:], "</section>")
	return html[i : i+kraj]
}

var (
	administrator = &models.UserPermissions{User: models.User{FullName: "Pero Perić", IsGlobalAdmin: true}, IsGlobalAdmin: true}
	samoModulAdm  = models.Visibility{models.ModuleAdmin: true}
)

// Odluke (30. 10. 2026.), 1: šest skupina, tim redom, s karticama iz analize
// administracije; Postavke prognoze u skupini vodostaja, žig u aktima.
func TestAdministracijaSkupineRedom(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	o.h.SetIzvoriStanja(func(context.Context) models.Opcije {
		return models.Opcije{UpisTudjimOcima: true, SimulacijaKljuca: true, SlikeOdmah: true}
	}, nil, nil)
	html := o.prikazi(t, administrator, nil)

	redom := []string{"prvi-koraci", "skupina-ustroj", "skupina-mreza", "skupina-vodostaji", "skupina-akti", "skupina-izgled", "skupina-testni"}
	prije := -1
	for _, id := range redom {
		i := strings.Index(html, `id="`+id+`"`)
		if i < 0 || i < prije {
			t.Fatalf("%s nije na svom mjestu (%d, prethodna %d)", id, i, prije)
		}
		prije = i
	}
	kartice := map[string][]string{
		"skupina-ustroj":    {"/organizacija", "/users", "/administracija/prijava-izvana", "/administracija/sudionici", "/moduli", "/administracija/nazivi"},
		"skupina-mreza":     {"/settings", "/sinkronizacija", "/pretplate", "/administracija/baza", "/administracija/prijave-gresaka", "/administracija/potrosnja"},
		"skupina-vodostaji": {"/administracija/telemetrija", "/administracija/izvori", "/administracija/uvoz-niza", "/prognoze/postavke"},
		"skupina-akti":      {"/administracija/posta", "/administracija/zig", "/administracija/potpisi", "/administracija/obracun"},
		"skupina-izgled":    {"/administracija/tema", "/administracija/karte"},
		"skupina-testni":    {"/administracija/opcije"},
	}
	for id, hrefovi := range kartice {
		s := skupinaNaStranici(html, id)
		if n := strings.Count(s, `class="dash-card-header"`); n != len(hrefovi) {
			t.Errorf("%s: %d kartica, a treba %d", id, n, len(hrefovi))
		}
		for _, href := range hrefovi {
			if !strings.Contains(s, `href="`+href+`" class="btn btn-link dash-btn"`) {
				t.Errorf("%s nema kartice %s", id, href)
			}
		}
	}
	mreza := skupinaNaStranici(html, "skupina-mreza")
	for _, naslov := range []string{">Ovo računalo i mreža</h2>", ">Stanje razmjene</h2>"} {
		if !strings.Contains(mreza, naslov) {
			t.Errorf("skupina mreže nema naslova %q", naslov)
		}
	}
	if !strings.Contains(skupinaNaStranici(html, "skupina-testni"), "2 uključena") {
		t.Error("Testni prekidači ne kažu koliko ih je uključeno")
	}
	vodostaji := skupinaNaStranici(html, "skupina-vodostaji")
	if !strings.Contains(vodostaji, `class="dash-doseg" title="Vrijedi samo na ovom računalu i ne ide razmjenom."><span aria-hidden="true">R</span><span class="sr-only">ovo računalo<`) {
		t.Error("Telemetrija nema oznake da vrijedi samo za ovo računalo")
	}
	if !strings.Contains(skupinaNaStranici(html, "skupina-ustroj"), ">cijela mreža<") {
		t.Error("Nazivi nemaju oznake da vrijede u cijeloj mreži")
	}
}

// Oznaka dosega stoji samo gdje to sigurno slijedi iz spremanja.
func TestDosegKartica(t *testing.T) {
	_, _, doseg := rasporedKartica(pravaKartice{perms: administrator}, false)
	for kljuc, zeli := range map[string]DosegKartice{
		"telemetrija": DosegRacunalo, "izvori": DosegRacunalo, "pretplate": DosegRacunalo,
		"nazivi": DosegMreza, "organizacija": DosegMreza, "opcije": DosegMreza, "zig": DosegMreza,
		"racunalo": DosegOboje, "karte": DosegOboje, "posta": DosegOboje, "baza": DosegOboje,
		"prognoza": DosegMreza, "razmjena": "", "unos": "", "potrosnja": DosegRacunalo,
	} {
		if doseg[kljuc] != zeli {
			t.Errorf("%s: %q, a treba %q", kljuc, doseg[kljuc], zeli)
		}
	}
	for _, d := range []DosegKartice{DosegRacunalo, DosegMreza, DosegOboje} {
		if d.Opis() == "" {
			t.Errorf("%s nema objašnjenja", d)
		}
	}
	if DosegKartice("").Opis() != "" {
		t.Error("prazna oznaka ima objašnjenje")
	}
	// Postavke prognoze i Opcije spremaju isti zapis (models.Opcije), pa
	// moraju imati istu oznaku; da taj zapis ide razmjenom, provjerava
	// TestSpremanjeJedneStraniceOpcijaCuvaDrugu
	if doseg["prognoza"] != doseg["opcije"] {
		t.Errorf("Postavke prognoze %q, Opcije %q", doseg["prognoza"], doseg["opcije"])
	}
}

// Tko ima modul Administracija, a nije globalni administrator, ne vidi
// kartice stranica koje ne smije otvoriti, ni skupine bez ijedne kartice.
func TestAdministracijaKarticePratePrava(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	ana := &models.UserPermissions{User: models.User{FullName: "Ana Anić"}}
	html := o.prikazi(t, ana, samoModulAdm)
	for _, href := range []string{"/administracija/telemetrija", "/administracija/izvori", "/administracija/uvoz-niza", "/moduli",
		"/administracija/nazivi", "/administracija/sudionici", "/administracija/opcije", "/administracija/tema", "/administracija/karte",
		"/administracija/posta", "/administracija/obracun", "/administracija/potpisi", "/administracija/zig", "/administracija/uvozi",
		"/prognoze/postavke", "/organizacija", "/users", "/administracija/prijava-izvana", "/administracija/potrosnja", "/administracija/baza"} {
		if strings.Contains(html, `href="`+href+`"`) {
			t.Errorf("Ana vidi karticu %s", href)
		}
	}
	for _, id := range []string{"prvi-koraci", "skupina-ustroj", "skupina-vodostaji", "skupina-akti", "skupina-izgled", "skupina-testni"} {
		if strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("Ana vidi skupinu %s bez ijedne kartice", id)
		}
	}
	if n := strings.Count(skupinaNaStranici(html, "skupina-mreza"), `class="dash-card"`); n != 3 {
		t.Errorf("Ana u skupini mreže vidi %d kartica, a treba 3", n)
	}

	// s modulom Registri vidi Administrativnu organizaciju, i samo nju u Ustroju
	ustroj := skupinaNaStranici(o.prikazi(t, ana, models.Visibility{models.ModuleAdmin: true, models.ModuleRegisters: true}), "skupina-ustroj")
	if !strings.Contains(ustroj, `href="/organizacija"`) || strings.Count(ustroj, `class="dash-card"`) != 1 {
		t.Errorf("Ana s modulom Registri:\n%s", ustroj)
	}

	// dežurni vidi Postavke prognoze, uprava sektora žig
	sektor := "P"
	dezurni := &models.UserPermissions{User: models.User{FullName: "Iva Ivić", Duties: []models.Duty{{Role: models.RoleOperator,
		ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}}
	if v := skupinaNaStranici(o.prikazi(t, dezurni, samoModulAdm), "skupina-vodostaji"); !strings.Contains(v, `href="/prognoze/postavke"`) || strings.Count(v, `class="dash-card"`) != 1 {
		t.Errorf("dežurni u skupini vodostaja:\n%s", v)
	}
	uprava := &models.UserPermissions{User: models.User{FullName: "Petra Pavić"}, AdminSectors: map[string]bool{"P": true}}
	sRegistrima := models.Visibility{models.ModuleAdmin: true, models.ModuleRegisters: true}
	if a := skupinaNaStranici(o.prikazi(t, uprava, sRegistrima), "skupina-akti"); !strings.Contains(a, `href="/administracija/zig"`) || strings.Count(a, `class="dash-card"`) != 1 {
		t.Errorf("uprava sektora u skupini akata:\n%s", a)
	}
	// stranica sektora je pod Registrima: bez njih kartica bi vodila na 403
	if html := o.prikazi(t, uprava, samoModulAdm); strings.Contains(html, `href="/administracija/zig"`) || strings.Contains(html, `id="skupina-akti"`) {
		t.Error("uprava sektora bez modula Registri vidi karticu žiga")
	}
}

// Prvi koraci stoje iznad skupina dok ustroj nije gotov, s kvačicom uz ono
// što je napravljeno, a nestanu kad je gotovo sve što se da provjeriti.
// Tada Uvozi podataka ostaju kao poveznica u Ustroju i ljudima.
func TestPrviKoraciDokUstrojNijeGotov(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	ctx := context.Background()
	telemetrija, posta := false, false
	o.h.SetIzvoriStanja(nil, func(context.Context) (bool, error) { return telemetrija, nil }, func(context.Context) (bool, error) { return posta, nil })
	if err := ulogecvora.Postavi(ctx, o.peers, ulogecvora.Uloge{Preuzima: true}); err != nil {
		t.Fatal(err)
	}

	koraci := skupinaNaStranici(o.prikazi(t, administrator, nil), "prvi-koraci")
	if strings.Count(koraci, `<li class="dash-korak`) != 8 || strings.Contains(koraci, "dash-korak gotov") {
		t.Fatalf("svjež čvor, Prvi koraci:\n%s", koraci)
	}
	for _, href := range []string{"/administracija/nazivi", "/organizacija", "/users", "/administracija/uvozi", "/settings#uloge",
		"/administracija/telemetrija", "/administracija/posta", "/uparivanje"} {
		if !strings.Contains(koraci, `href="`+href+`"`) {
			t.Errorf("Prvi koraci nemaju %s", href)
		}
	}
	if strings.Count(koraci, "bez-provjere") != 2 || strings.Count(koraci, "pogledaj</span>") != 2 {
		t.Error("Uvozi i Uloge moraju stajati bez kvačice, uz „pogledaj”")
	}

	// nazivi spremljeni: kvačica samo uz njih
	if err := o.org.SaveTerms(ctx, models.DefaultTerms()); err != nil {
		t.Fatal(err)
	}
	html := o.prikazi(t, administrator, nil)
	koraci = skupinaNaStranici(html, "prvi-koraci")
	if strings.Count(koraci, "dash-korak gotov") != 1 || !strings.Contains(koraci, `<li class="dash-korak gotov">
        <span class="dash-korak-oznaka">`) {
		t.Errorf("nakon spremanja naziva:\n%s", koraci)
	}
	if strings.Contains(html, `id="poveznica-uvozi"`) {
		t.Error("Uvozi stoje i u Prvim koracima i u Ustroju")
	}

	// sve ostalo: sektor, djelatnik, telemetrija, e-pošta, upareno računalo
	if _, err := o.baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	sektor := "P"
	if err := o.korisnci.CreateUser(&models.User{ID: uuid.New(), Username: "iivic", FullName: "Iva Ivić", MustChangePassword: true}, nil); err != nil {
		t.Fatal(err)
	}
	if err := o.korisnci.CreateUser(&models.User{ID: uuid.New(), Username: "mmarkic", FullName: "Marko Markić", IsActive: true},
		&models.Duty{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	kljuc, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.peers.SavePeer(ctx, peers.Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: razmjena.PublicKeyString(kljuc)}); err != nil {
		t.Fatal(err)
	}
	telemetrija = true
	if strings.Contains(o.prikazi(t, administrator, nil), `id="poveznica-uvozi"`) {
		t.Error("Prvi koraci su nestali prije nego što je upisana e-pošta")
	}
	posta = true
	html = o.prikazi(t, administrator, nil)
	if !strings.Contains(html, `>1 račun čeka</a> promjenu lozinke`) || !strings.Contains(html, `>1 je isključen</a>`) {
		t.Error("kartica Djelatnici ne broji račune koji čekaju lozinku i isključene")
	}
	if strings.Contains(html, `id="prvi-koraci"`) {
		t.Errorf("ustroj je gotov, a Prvi koraci stoje:\n%s", skupinaNaStranici(html, "prvi-koraci"))
	}
	if !strings.Contains(skupinaNaStranici(html, "skupina-ustroj"), `id="poveznica-uvozi"`) {
		t.Error("nakon Prvih koraka Uvozi podataka nisu u Ustroju i ljudima")
	}
}

// Stavka čiji se izvor ne zna ostaje bez kvačice i ne drži popis otvorenim.
func TestPrviKoraciBezIzvora(t *testing.T) {
	da, ne := true, false
	k := prviKoraci(stanjeUstroja{nazivi: &da, sektori: &da, djelatnici: &da, uparen: &da})
	if !ustrojGotov(k) {
		t.Error("bez izvora telemetrije i e-pošte popis ostaje otvoren")
	}
	for _, x := range k {
		if (x.Naslov == "Telemetrija" || x.Naslov == "E-pošta") && (x.Zna || x.Gotov) {
			t.Errorf("%s: zna %v, gotov %v", x.Naslov, x.Zna, x.Gotov)
		}
	}
	if ustrojGotov(prviKoraci(stanjeUstroja{nazivi: &da, sektori: &da, djelatnici: &da, uparen: &da, posta: &ne})) {
		t.Error("neupisana e-pošta, a ustroj je gotov")
	}
	if izvorStanja(context.Background(), "nešto", nil) != nil {
		t.Error("izvor bez funkcije nije nil")
	}
	if izvorStanja(context.Background(), "nešto", func(context.Context) (bool, error) { return true, errBezBaze }) != nil {
		t.Error("izvor koji se nije dao pročitati nije nil")
	}
}

// Računalo koje ne preuzima vodostaje s izvora ne treba račune telemetrije
// (stranica Telemetrija to i kaže), pa ga korak Telemetrija ne drži u Prvim
// koracima. Kad uloga stoji, isti nedostatak drži popis otvorenim.
func TestPrviKoraciNaRacunaluKojeNePreuzima(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	ctx := context.Background()
	o.h.SetIzvoriStanja(nil, func(context.Context) (bool, error) { return false, nil }, func(context.Context) (bool, error) { return true, nil })
	gotovUstroj(t, o)

	html := o.prikazi(t, administrator, nil)
	if strings.Contains(html, `id="prvi-koraci"`) {
		t.Errorf("računalo ne preuzima vodostaje, a Telemetrija drži Prve korake:\n%s", skupinaNaStranici(html, "prvi-koraci"))
	}
	if err := ulogecvora.Postavi(ctx, o.peers, ulogecvora.Uloge{Preuzima: true}); err != nil {
		t.Fatal(err)
	}
	koraci := skupinaNaStranici(o.prikazi(t, administrator, nil), "prvi-koraci")
	if !strings.Contains(koraci, `href="/administracija/telemetrija"`) || !strings.Contains(koraci, "Trebaju samo računalu koje preuzima vodostaje") {
		t.Errorf("računalo preuzima vodostaje bez računa telemetrije:\n%s", koraci)
	}
}

// gotovUstroj upiše sve što Prvi koraci provjeravaju, osim telemetrije i
// e-pošte: nazive, sektor, djelatnika i upareno računalo
func gotovUstroj(t *testing.T, o *okolinaAdministracije) {
	t.Helper()
	ctx := context.Background()
	if err := o.org.SaveTerms(ctx, models.DefaultTerms()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	if err := o.korisnci.CreateUser(&models.User{ID: uuid.New(), Username: "mmarkic", FullName: "Marko Markić", IsActive: true}, nil); err != nil {
		t.Fatal(err)
	}
	kljuc, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.peers.SavePeer(ctx, peers.Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: razmjena.PublicKeyString(kljuc)}); err != nil {
		t.Fatal(err)
	}
}

// Kad se baza ne da pročitati, Prvi koraci se ne vrate na postavljenom
// računalu: nepročitano nije isto što i nenapravljeno.
func TestPrviKoraciKadCitanjeNeUspije(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	ctx := context.Background()
	kljuc, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.peers.SavePeer(ctx, peers.Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: razmjena.PublicKeyString(kljuc)}); err != nil {
		t.Fatal(err)
	}
	krnja := bazaUpita(t) // baza bez tablica: ni sektori, ni računi, ni nazivi
	orgRepo, userRepo := repository.NewOrgRepository(krnja, ledger.New(krnja, "cop-osijek")), repository.NewUserRepository(krnja, ledger.New(krnja, "cop-osijek"))
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(krnja)), service.NewSSEBroker())
	o.h = NewAdminHandler(service.NewOrgService(orgRepo, service.NewSSEBroker()), users, o.peers, predlozakStranice(t, "administracija.html"), nil)
	o.h.SetIzvoriStanja(nil, func(ctx context.Context) (bool, error) { return imaRacunTelemetrije(ctx, krnja) }, nil)
	if err := ulogecvora.Postavi(ctx, o.peers, ulogecvora.Uloge{Preuzima: true}); err != nil {
		t.Fatal(err)
	}
	if html := o.prikazi(t, administrator, nil); strings.Contains(html, `id="prvi-koraci"`) {
		t.Errorf("greška čitanja vratila je Prve korake:\n%s", skupinaNaStranici(html, "prvi-koraci"))
	}
	s := o.h.stanjeUstroja(ctx, &AdminPageData{}, greskeUstroja{sektori: errBezBaze, racuni: errBezBaze, razmjena: errBezBaze})
	for ime, b := range map[string]*bool{"nazivi": s.nazivi, "sektori": s.sektori, "djelatnici": s.djelatnici, "uparen": s.uparen, "telemetrija": s.telemetrija} {
		if b != nil {
			t.Errorf("%s: %v, a čitanje nije uspjelo", ime, *b)
		}
	}
}

func TestUkljucenihTestnih(t *testing.T) {
	if n := ukljucenihTestnih(models.Opcije{}); n != 0 {
		t.Errorf("sve isključeno: %d", n)
	}
	sve := models.Opcije{BrisanjeOvjerenihAkata: true, BrisanjePovijestiVerzija: true, BrisanjeSOglasnePloce: true,
		UpisTudjimOcima: true, SimulacijaKljuca: true, SlikeOdmah: true, CuvanjeSlikaDana: 30}
	if n := ukljucenihTestnih(sve); n != 5 {
		t.Errorf("svih pet uključeno: %d", n)
	}
}

// Izvori Prvih koraka na poslužitelju bez akata i baze: ništa uključeno,
// e-pošta nije upisana, a telemetrija se ne zna.
func TestIzvoriPrvihKorakaBezServisa(t *testing.T) {
	ctx := context.Background()
	s := &Server{}
	if o := s.opcijeAdministracije(ctx); o != (models.Opcije{}) {
		t.Errorf("opcije bez akata: %+v", o)
	}
	if ima, err := s.postaPodesena(ctx); ima || err != nil {
		t.Errorf("e-pošta bez akata: %v %v", ima, err)
	}
	if _, err := s.racunTelemetrije(ctx); err == nil {
		t.Error("telemetrija bez baze nema greške")
	}
}

func TestImaRacunTelemetrije(t *testing.T) {
	ctx := context.Background()
	if _, err := imaRacunTelemetrije(ctx, nil); err == nil {
		t.Error("bez baze nema greške")
	}
	_, baza := cvorIBazaZaWeb(t, "cop-osijek")
	ima := func() bool {
		t.Helper()
		v, err := imaRacunTelemetrije(ctx, baza)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if ima() {
		t.Error("prazna baza ima račun")
	}
	// račun koji šalje PIN je u istoj tablici, ali nije račun telemetrije
	sustavi := repository.NewRacuniSustavaRepository(baza)
	if err := sustavi.Spremi(ctx, &repository.RacunSustava{Sustav: service.SustavPostaPIN, Korisnik: "cop", Lozinka: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if ima() {
		t.Error("upisan samo račun za PIN, a Telemetrija ima kvačicu")
	}
	if err := sustavi.Spremi(ctx, &repository.RacunSustava{Sustav: mletva.Podrijetlo, Korisnik: "cop", Lozinka: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if !ima() {
		t.Error("upisan račun za mobilnu stranicu Hrvatskih voda se ne vidi")
	}
	if err := sustavi.Obrisi(ctx, mletva.Podrijetlo); err != nil {
		t.Fatal(err)
	}
	if err := repository.NewHidroViewRepository(baza).Spremi(ctx, &repository.RacunHidroView{Korisnik: "cop", Lozinka: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if !ima() {
		t.Error("upisan račun HydroView se ne vidi")
	}
	if _, err := imaRacunTelemetrije(ctx, bazaUpita(t)); err == nil {
		t.Error("baza bez tablica: nema greške")
	}
}

// Odluke (30. 10. 2026.), 3: Razmijeni sa svima, Pretraži lokalnu mrežu,
// razmjena s jednim računalom i Provjeri vezu stoje samo na Stanju
// razmjene; Ovo računalo i mreža do njih vodi poveznicom.
func TestGumbiRazmjeneSamoNaStanjuRazmjene(t *testing.T) {
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	var b strings.Builder
	if err := predlozakStranice(t, "settings.html").ExecuteTemplate(&b, "settings.html", SettingsPageData{CurrentUser: adminIvic, Permissions: admin,
		Peers: []peers.Peer{{NodeID: "laptop-baranja", Name: "Laptop Baranja"}}}); err != nil {
		t.Fatal(err)
	}
	racunalo := b.String()
	for _, nema := range []string{`onclick="syncAll()"`, `onclick="refresh(true)"`, "syncNow(", "discover(", "/api/peers/discover", `action="/settings/provjeri-vezu"`} {
		if strings.Contains(racunalo, nema) {
			t.Errorf("Ovo računalo i mreža ima %q", nema)
		}
	}
	for _, ima := range []string{"<title>goCOP — Ovo računalo i mreža", `<a class="adm-natrag" href="/administracija">`, `id="poveznica-stanje-razmjene"`,
		"get('upari')", "getElementById('pair-addr').value = upari"} {
		if !strings.Contains(racunalo, ima) {
			t.Errorf("Ovo računalo i mreža nema %q", ima)
		}
	}

	b.Reset()
	if err := predlozakStranice(t, "sinkronizacija.html").ExecuteTemplate(&b, "sinkronizacija.html", SyncPageData{CurrentUser: adminIvic, Permissions: admin}); err != nil {
		t.Fatal(err)
	}
	stanje := b.String()
	for _, ima := range []string{"<title>goCOP — Stanje razmjene", `<a class="adm-natrag" href="/administracija">`, "Razmijeni sa svima</button>", "Pretraži lokalnu mrežu", "syncOne(", `href="/settings"`} {
		if !strings.Contains(stanje, ima) {
			t.Errorf("Stanje razmjene nema %q", ima)
		}
	}
	// nepoznato računalo iz lokalne mreže administrator uparuje jednim klikom:
	// poveznica nosi njegovu adresu u čarobnjak za uparivanje (Odluke
	// (18. 11. 2026.): uparivanje na jednom mjestu)
	if !strings.Contains(stanje, `IS_ADMIN && f.addr ? ' · <a href="/uparivanje?adresa=' + encodeURIComponent(f.addr) + '">Upari</a>'`) ||
		!strings.Contains(stanje, "nije upareno' + upariPoveznica(f)") {
		t.Error("uz nepoznato računalo u lokalnoj mreži nema poveznice Upari")
	}
}

// S5: WEB sync ima jedan odjeljak (Razmjena na ovom računalu), s postavkama
// iz gocop.toml i ponovnim uključivanjem, a ne više u karticama Ovo računalo
// i Mreža. Provjera veze je
// na Stanju razmjene (Odluke (30. 10. 2026.), 3).
func TestWebSyncImaSvojOdjeljak(t *testing.T) {
	s, _ := cvorSPostavkama(t, sadrzajPostavk, nil)
	s.SetProvjeraVeze(func(context.Context) ProvjeraVeze { return ProvjeraVeze{} }, func() *ProvjeraVeze { return nil })
	html := iscrtajPostavke(t, s, "/settings", kaoAdmin)
	odjeljak := strings.Index(html, `id="web-sync"`)
	if odjeljak < 0 {
		t.Fatal("nema odjeljka WEB sync i dohvatljivost")
	}
	if strings.Contains(html, `id="provjera-veze"`) || strings.Contains(html, `action="/settings/provjeri-vezu"`) {
		t.Error("gumb Provjeri vezu je i na stranici Ovo računalo i mreža")
	}
	for _, id := range []string{`id="postavke-websync"`, `data-postavka="povezivost.web_sync"`} {
		if i := strings.Index(html, id); i < odjeljak {
			t.Errorf("%s nije u odjeljku WEB sync (%d < %d)", id, i, odjeljak)
		}
	}
	// po crtežu 18b · 1 razmjena na ovom računalu stoji u lijevom stupcu, ispod
	// Uloga, a prije Adresa u desnom
	uloge, adrese := strings.Index(html, `id="uloge"`), strings.Index(html, "<h2>Adrese")
	if i := strings.Index(html, `data-postavka="povezivost.web_sync"`); i < uloge || i > adrese {
		t.Error("Razmjena na ovom računalu nije u stupcu ovog računala, ispod Uloga")
	}
	i := strings.Index(html, `id="postavke-mreza"`)
	if i < 0 {
		t.Fatal("nema bloka postavki mreže")
	}
	if blok := html[i : i+strings.Index(html[i:], "</details>")]; strings.Contains(blok, `data-postavka="povezivost.`) {
		t.Error("postavke WEB synca stoje i u kartici Mreža")
	}
}

// Čip dosega je kratak (R, M, R+M), a puni opis je uz njega za čitač zaslona.
func TestDosegKratko(t *testing.T) {
	for d, k := range map[DosegKartice]string{DosegRacunalo: "R", DosegMreza: "M", DosegOboje: "R+M", "": ""} {
		if got := d.Kratko(); got != k {
			t.Errorf("%q: %q, a treba %q", d, got, k)
		}
	}
}

// Traka napretka broji samo korake koje program zna provjeriti.
func TestNapredakKoraka(t *testing.T) {
	n := napredakKoraka([]KorakUstroja{{Zna: true, Gotov: true}, {Zna: true}, {Zna: false}, {Zna: true}})
	if n != (NapredakKoraka{Gotovo: 1, Ukupno: 3, Postotak: 33}) {
		t.Errorf("napredak: %+v", n)
	}
	if n := napredakKoraka([]KorakUstroja{{Zna: false}}); n != (NapredakKoraka{}) {
		t.Errorf("bez koraka koje program zna: %+v", n)
	}
}

// Kartica organizacije broji sektore bez krovne jedinice (Direkcije) i slaže
// riječ s brojem.
func TestKarticaOrganizacijeBezKrovneJedinice(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	if _, err := o.baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES
		('DIREKCIJA', 'Direkcija', 'Direkcija Primjer', 'GCOP', 1), ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo', 2)`); err != nil {
		t.Fatal(err)
	}
	if ustroj := skupinaNaStranici(o.prikazi(t, administrator, nil), "skupina-ustroj"); !strings.Contains(ustroj, ">1 sektor · ") {
		t.Errorf("kartica organizacije:\n%s", ustroj)
	}
}

// Čip dosega na Sudionicima obrane: svaka vrsta dosega ima svoju riječ.
func TestDosegUloge(t *testing.T) {
	for s, r := range map[models.ScopeType]string{models.ScopeAll: "cijela organizacija", models.ScopeSector: "sektor",
		models.ScopeArea: "područje", models.ScopeSection: "dionica", "": ""} {
		if got := dosegUloge(s); got != r {
			t.Errorf("%q: %q, a treba %q", s, got, r)
		}
	}
	for _, r := range roleRows() {
		if r.Doseg == "" {
			t.Errorf("uloga %s nema dosega", r.Role)
		}
	}
}

// Vidljivost modula: svaki stupac ima ikonu, a retci idu pod međunaslove
// skupina redom iz kataloga uloga.
func TestVidljivostModulaStupciISkupine(t *testing.T) {
	for _, s := range stupciModula() {
		if s.Ikona == "" {
			t.Errorf("modul %s nema ikone", s.ID)
		}
	}
	var rows []service.RoleRow
	for _, d := range models.RoleCatalog {
		rows = append(rows, service.RoleRow{Role: d.Role})
	}
	sk := skupineUloga(rows)
	if len(sk) < 3 || sk[0].Group != models.RoleCatalog[0].Group {
		t.Fatalf("skupine: %+v", sk)
	}
	n := 0
	for _, s := range sk {
		n += len(s.Rows)
	}
	if n != len(rows) {
		t.Errorf("u skupinama %d redaka, a uloga je %d", n, len(rows))
	}
}

// Kad pri prvom postavljanju mreža nije osnovana, Administracija globalnom
// administratoru pokazuje poruku s razlogom i poveznicom na osnivanje mreže;
// ne-administratoru, za nepoznatu oznaku i kad je mreža već osnovana poruke
// nema
func TestAdministracijaMrezaNijeOsnovana(t *testing.T) {
	o := novaOkolinaAdministracije(t)
	prikaziUpit := func(perms *models.UserPermissions, moduli models.Visibility, upit string) string {
		t.Helper()
		u := perms.User
		r := zahtjevSKorisnikom(httptest.NewRequest(http.MethodGet, "/administracija"+upit, nil), &u, perms)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyModules, moduli))
		w := httptest.NewRecorder()
		o.h.ShowAdmin(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("ulazna stranica %s: %d %s", upit, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	html := prikaziUpit(administrator, nil, "?mreza_greska=kljuc-upis")
	for _, dio := range []string{
		`id="mreza-nije-osnovana"`,
		"Mreža nije osnovana pri prvom postavljanju.",
		"Ključ mreže nije se dao zapisati na disk",
		"dnevniku programa",
		`href="/settings#mreza"`,
	} {
		if !strings.Contains(html, dio) {
			t.Errorf("stranici nedostaje %q", dio)
		}
	}

	if html := prikaziUpit(administrator, nil, "?mreza_greska=izmisljeno"); strings.Contains(html, `id="mreza-nije-osnovana"`) {
		t.Error("nepoznata oznaka greške prikazala je traku")
	}

	obicni := &models.UserPermissions{User: models.User{FullName: "Ana Anić"}}
	if html := prikaziUpit(obicni, samoModulAdm, "?mreza_greska=kljuc-upis"); strings.Contains(html, `id="mreza-nije-osnovana"`) {
		t.Error("običan korisnik vidio je poruku o neosnovanoj mreži")
	}

	if err := o.peers.CreateNetwork(context.Background(), "Probna mreža"); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(o.baza, "cop-osijek")
	dk := service.NewDrugiKorak(repository.NewDrugiKorakRepository(o.baza), repository.NewRacuniSustavaRepository(o.baza),
		o.korisnci, repository.NewAktiRepository(o.baza, rec))
	o.h.SetDrugiKorak(func() *service.DrugiKorak { return dk })
	if html := prikaziUpit(administrator, nil, "?mreza_greska=kljuc-upis"); strings.Contains(html, `id="mreza-nije-osnovana"`) {
		t.Error("poruka ostaje i nakon što je mreža osnovana")
	}
}
