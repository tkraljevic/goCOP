package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kad se spremljene opcije ne daju pročitati, obrazac pokazuje zadano. Tko bi
// ga tada spremio, svim računalima bi ugasio uključene opcije i vratio rok
// čuvanja fotografija na zadanih 180 dana, a obrisana fotografija se ne vraća.
// Zato obje stranice to jasno kažu, a dok je sve u redu, poruke nema.
func TestStraniceKazuDaOpcijeNisuProcitane(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	if err := o.akti.SpremiOpcije(t.Context(), uprava, models.Opcije{UpisTudjimOcima: true, CuvanjeSlikaDana: 3650}); err != nil {
		t.Fatal(err)
	}
	opcijeH := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, nil, nil, nil, nil, nil)
	opcijeH.SetOpcije(predlozakStranice(t, "administracija_opcije.html"))
	s := &Server{akti: o.akti}
	bazaH := &DBMaintHandler{}
	bazaH.SetOpcije(s.procitajOpcije)
	bazaTmpl := predlozakStranice(t, "baza.html")

	stranice := func() (opcije, baza string) {
		t.Helper()
		w := odgovor(opcijeH.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, uprava)
		if w.Code != http.StatusOK {
			t.Fatalf("Opcije: %d %s", w.Code, w.Body)
		}
		var b bytes.Buffer
		r := zahtjevSKorisnikom(httptest.NewRequest(http.MethodGet, "/administracija/baza", nil), adminIvic, uprava)
		if err := bazaTmpl.ExecuteTemplate(&b, "baza.html", bazaH.pageData(r)); err != nil {
			t.Fatal(err)
		}
		return w.Body.String(), b.String()
	}

	opcije, baza := stranice()
	if strings.Contains(opcije, "Opcije nisu pročitane") || !strings.Contains(opcije, "Upisi tuđim očima. U operativnom radu je isključi.") {
		t.Error("pročitane Opcije: poruka o grešci ili nema uključene opcije")
	}
	if strings.Contains(baza, "nije pročitan") || !strings.Contains(baza, `value="3650"`) {
		t.Error("pročitana Pohrana: poruka o grešci ili krivi rok")
	}

	if _, err := o.baza.Exec(`ALTER TABLE postavke RENAME TO postavke_nema`); err != nil {
		t.Fatal(err)
	}
	opcije, baza = stranice()
	if !strings.Contains(opcije, "Opcije nisu pročitane, pa ovdje možda piše isključeno i ono što je uključeno.") {
		t.Error("Opcije ne kažu da nisu pročitane")
	}
	if !strings.Contains(baza, "Rok čuvanja fotografija nije pročitan, pa ovdje piše zadani rok") {
		t.Error("Pohrana ne kaže da rok nije pročitan")
	}
	if bazaH.brisanjePovijesti(t.Context()) {
		t.Error("nepročitana opcija dopustila je brisanje povijesti verzija")
	}
}

// Dok servis akata nije spojen, opcije su zadane i to nije greška
func TestOpcijeBezServisaAkataNisuGreska(t *testing.T) {
	if o, err := (&Server{}).procitajOpcije(t.Context()); o != (models.Opcije{}) || err != nil {
		t.Errorf("bez servisa akata: %+v %v", o, err)
	}
}

// Kad je zapis općih opcija oštećen, stranica Opcije ne smije upućivati osobu
// da ih postavi iznova i spremi (jer IzmijeniOpcije to odbija), nego jasno
// kaže da se opcije ne mogu spremiti dok se ne daju pročitati, da učita
// stranicu ponovno i prijavi grešku putem obrasca na zaslonu; zaštita
// spremanja pritom ostaje aktivna.
func TestOpcijeOstecenZapisUputaIZastita(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	if err := o.akti.SpremiOpcije(t.Context(), uprava, models.Opcije{UpisTudjimOcima: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`UPDATE postavke SET vrijednost = ? WHERE id = ?`, "{osteceno", repository.PostavkaOpcije); err != nil {
		t.Fatal(err)
	}

	opcijeH := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, nil, nil, nil, nil, nil)
	opcijeH.SetOpcije(predlozakStranice(t, "administracija_opcije.html"))

	w := odgovor(opcijeH.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, uprava)
	if w.Code != http.StatusOK {
		t.Fatalf("ShowOpcije: %d %s", w.Code, w.Body.String())
	}
	html := w.Body.String()
	if strings.Contains(html, "postavi sve opcije iznova") {
		t.Error("stranica Opcije i dalje upućuje da se opcije postave iznova i spreme")
	}
	for _, mora := range []string{
		"Obično spremanje zato ne radi",
		"označi potvrdu na dnu stranice i spremi",
		"Prijavi grešku, prijedlog ili pitanje",
	} {
		if !strings.Contains(html, mora) {
			t.Errorf("stranica Opcije bez očekivane upute %q", mora)
		}
	}

	// Zaštita pri spremanju ostaje na snazi: oštećeni zapis se ne pregazi.
	req := httptest.NewRequest(http.MethodPost, "/administracija/opcije", strings.NewReader(url.Values{"upis_tudjim_ocima": {"1"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wPost := odgovor(opcijeH.HandleOpcije, req, adminIvic, uprava)
	if loc := wPost.Header().Get("Location"); !strings.Contains(loc, "error=") {
		t.Errorf("spremanje preko oštećenog zapisa nije odbijeno: status %d Location=%q", wPost.Code, loc)
	}
	var sirovo string
	if err := o.baza.QueryRow(`SELECT vrijednost FROM postavke WHERE id = ?`, repository.PostavkaOpcije).Scan(&sirovo); err != nil {
		t.Fatal(err)
	}
	if sirovo != "{osteceno" {
		t.Errorf("oštećeni zapis je pregažen: %q", sirovo)
	}
}

// Kad je spremljeni zapis općih opcija oštećen, globalni administrator može ga
// zamijeniti novim uz izričitu potvrdu na stranici, a stari zapis ostaje u
// povijesti izmjena; bez potvrde, bez ovlasti ili nad zdravim zapisom zamjena
// se odbija, a kvar upisa baze ide u dnevnik programa
func TestOpcijeZamjenaOstecenogZapisaUzPotvrdu(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := t.Context()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	obicni := &models.UserPermissions{IsGlobalAdmin: false}
	pocetne := models.Opcije{UpisTudjimOcima: true, CuvanjeSlikaDana: 365}
	if err := o.akti.SpremiOpcije(ctx, uprava, pocetne); err != nil {
		t.Fatal(err)
	}

	opcijeH := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, nil, nil, nil, nil, nil)
	opcijeH.SetOpcije(predlozakStranice(t, "administracija_opcije.html"))

	posalji := func(perms *models.UserPermissions, v url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/administracija/opcije", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return odgovor(opcijeH.HandleOpcije, req, adminIvic, perms)
	}

	// zdrav zapis: potvrda zamjene se odbija i ne mijenja spremljeno
	if w := posalji(uprava, url.Values{"zamijeni_ostecene": {"da"}}); !strings.Contains(w.Header().Get("Location"), "nije+o%C5%A1te%C4%87en") {
		t.Errorf("zamjena nad zdravim zapisom: %q", w.Header().Get("Location"))
	}
	if got, err := o.akti.ProcitajOpcije(ctx); err != nil || got != pocetne {
		t.Fatalf("zdrav zapis promijenjen: %+v %v", got, err)
	}

	// otvori obrazac, ništa ne mijenjaj, pošalji točno ono što je u poljima:
	// zapis ostaje jednak prije i poslije
	if w := posalji(uprava, url.Values{"upis_tudjim_ocima": {"1"}}); !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("redovno spremanje bez izmjena: %q", w.Header().Get("Location"))
	}
	if got, err := o.akti.ProcitajOpcije(ctx); err != nil || got != pocetne {
		t.Fatalf("spremanje bez izmjena promijenilo zapis: %+v (prije %+v), err=%v", got, pocetne, err)
	}

	// ošteti zapis u bazi i knjizi
	if err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "proba")).SavePostavka(ctx, repository.PostavkaOpcije, "{osteceno"); err != nil {
		t.Fatal(err)
	}

	// običan korisnik ne vidi potvrdu zamjene i ne može zamijeniti zapis
	wObicni := odgovor(opcijeH.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, obicni)
	if strings.Contains(wObicni.Body.String(), `name="zamijeni_ostecene"`) {
		t.Error("običan korisnik vidio je potvrdu zamjene oštećenog zapisa")
	}
	if w := posalji(obicni, url.Values{"zamijeni_ostecene": {"da"}}); !strings.Contains(w.Header().Get("Location"), "samo+globalni+administrator") {
		t.Errorf("običan korisnik nije odbijen: %q", w.Header().Get("Location"))
	}

	// globalni administrator vidi potvrdu zamjene i uputu što se dogodilo, zašto i što sad može
	w := odgovor(opcijeH.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, uprava)
	if w.Code != http.StatusOK {
		t.Fatalf("ShowOpcije: %d %s", w.Code, w.Body.String())
	}
	html := w.Body.String()
	for _, mora := range []string{`name="zamijeni_ostecene"`, `id="opcije-zamjena"`, "povijesti izmjena"} {
		if !strings.Contains(html, mora) {
			t.Errorf("stranica Opcije bez %q", mora)
		}
	}

	// kvar upisa u bazu pri zamjeni: sirova greška ide u dnevnik programa, ne u URL
	dnevnik := hvatajDnevnik(t)
	if _, err := o.baza.Exec(`CREATE TRIGGER blokiraj_upis_opcija BEFORE UPDATE ON postavke BEGIN SELECT RAISE(ABORT, 'disk_blokiran_test'); END`); err != nil {
		t.Fatal(err)
	}
	wKvar := posalji(uprava, url.Values{"zamijeni_ostecene": {"da"}, "upis_tudjim_ocima": {"1"}})
	locKvar := wKvar.Header().Get("Location")
	if !strings.Contains(locKvar, "dnevniku+programa") || strings.Contains(locKvar, "disk_blokiran_test") {
		t.Errorf("kvar upisa u preusmjeravanju: %q", locKvar)
	}
	if !strings.Contains(dnevnik.String(), "disk_blokiran_test") {
		t.Errorf("kvar upisa nije zapisan u dnevnik programa: %q", dnevnik.String())
	}
	if _, err := o.baza.Exec(`DROP TRIGGER blokiraj_upis_opcija`); err != nil {
		t.Fatal(err)
	}

	// stvarna zamjena uz izričitu potvrdu: opcije postaju čitljive, stari zapis ostaje u povijesti
	wPost := posalji(uprava, url.Values{"zamijeni_ostecene": {"da"}, "upis_tudjim_ocima": {"1"}})
	if loc := wPost.Header().Get("Location"); !strings.Contains(loc, "success=") {
		t.Fatalf("zamjena uz potvrdu nije uspjela: status %d Location=%q", wPost.Code, loc)
	}
	got, err := o.akti.ProcitajOpcije(ctx)
	if err != nil || !got.UpisTudjimOcima {
		t.Fatalf("nakon zamjene opcije nisu čitljive ili nemaju odabrani prekidač: %+v %v", got, err)
	}
	var imaStari int
	if err := o.baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ? AND payload LIKE '%{osteceno%'`,
		repository.EntityPostavke, repository.PostavkaOpcije).Scan(&imaStari); err != nil || imaStari == 0 {
		t.Errorf("stari oštećeni zapis nije ostao u povijesti izmjena: %d %v", imaStari, err)
	}

	// kvar čitanja tablice (nije oštećen JSON): potvrda zamjene ne smije se nuditi
	if _, err := o.baza.Exec(`ALTER TABLE postavke RENAME TO postavke_nema`); err != nil {
		t.Fatal(err)
	}
	wBaza := odgovor(opcijeH.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, uprava)
	if strings.Contains(wBaza.Body.String(), `name="zamijeni_ostecene"`) {
		t.Error("kod kvara čitanja baze ponuđena je zamjena oštećenog zapisa")
	}

	// bez spojenog servisa akata rukovatelji se uredno vrate bez panike
	bezServisa := NewAktiHandler(func() *service.AktService { return nil }, o.users, nil, nil, nil, nil, nil)
	if wNil := odgovor(bezServisa.ShowOpcije, httptest.NewRequest(http.MethodGet, "/administracija/opcije", nil), adminIvic, uprava); wNil.Code != http.StatusServiceUnavailable {
		t.Errorf("ShowOpcije bez servisa: %d", wNil.Code)
	}
	if wNil := odgovor(bezServisa.HandleOpcije, httptest.NewRequest(http.MethodPost, "/administracija/opcije", nil), adminIvic, uprava); wNil.Code != http.StatusServiceUnavailable {
		t.Errorf("HandleOpcije bez servisa: %d", wNil.Code)
	}
}
