package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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
		"ne mogu spremiti dok se ne daju pročitati",
		"Učitaj stranicu ponovno",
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
