package web

import (
	"bytes"
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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

// Obrazac akta kad zadnje očitanje nije potvrđeno (mjerni uređaj je
// vjerojatno u kvaru): na vrhu je odabran prazan izbor, obrazac šalje
// bez_ocitanja, a uz očitanje piše da nije potvrđeno. Pod ručnom oznakom
// kvara bez dobrog očitanja od danas obrazac to kaže, a kartica ne pokazuje
// vrijednost uređaja. Izbor „— bez očitanja —” ostaje i nakon pitanja o
// „Vrijedi od”. Bez kvara je zadano zadnje, kao i prije. Letva i brojevi su
// izmišljeni.
func TestObrazacAktaKadZadnjeNijePotvrdeno(t *testing.T) {
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("akt_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	cm1, cm2 := 390, 320
	b := service.StanjeOcitanja{Slucaj: service.KvarNepotvrden, Razlog: service.RazlogVjerojatnogKvara}
	a := service.StanjeOcitanja{Slucaj: service.KvarOznacen, Razlog: service.RazlogKvaraOperatera}
	kvarno := service.OcitanjeZaAkt{Reading: models.Reading{ID: uuid.New(), LevelCm: &cm1, MeasuredAt: time.Now().Add(-30 * time.Minute)}, Stanje: b}
	dobro := service.OcitanjeZaAkt{Reading: models.Reading{ID: uuid.New(), LevelCm: &cm2, MeasuredAt: time.Now().Add(-26 * time.Hour)}}
	obrazac := func(izbor service.IzborAkta, unos UnosObrasca) string {
		t.Helper()
		d := AktiPageData{Station: &models.Station{ID: uuid.New(), Name: "Primjerovo"}, Stupnjevi: models.StupnjeviAkta,
			Radnja: models.AktUspostava, Ocitanja: izbor.Ocitanja, Izbor: izbor, IzborUcitan: true, Unos: unos}
		var b bytes.Buffer
		if err := tp.ExecuteTemplate(&b, "akt_form.html", d); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	ima := func(ime, s string, dijelovi ...string) {
		t.Helper()
		for _, d := range dijelovi {
			if !strings.Contains(s, d) {
				t.Errorf("%s: nema %q", ime, d)
			}
		}
	}
	odabrano := func(s string, o service.OcitanjeZaAkt) bool {
		return strings.Contains(s, `value="`+o.ID.String()+`" selected`)
	}

	s := obrazac(service.IzborAkta{Ocitanja: []service.OcitanjeZaAkt{kvarno, dobro}, Zadano: -1, BezZadanog: b}, UnosObrasca{})
	ima("B", s, `<option value="" selected>— bez očitanja —</option>`, `name="bez_ocitanja" value="1"`,
		`390 cm · nije potvrđeno</option>`, "Zadnje očitanje nije potvrđeno: mjerni uređaj je vjerojatno u kvaru.",
		`<strong>390 cm</strong>`, `nije potvrđeno</span>`)
	if odabrano(s, kvarno) || odabrano(s, dobro) {
		t.Error("u kvaru je unaprijed odabrano očitanje")
	}

	// A: zadnje dobro očitanje je od jučer, pa nije zadano
	s = obrazac(service.IzborAkta{Ocitanja: []service.OcitanjeZaAkt{dobro}, Zadano: -1, BezZadanog: a}, UnosObrasca{})
	ima("A sa starijim", s, `<option value="" selected>— bez očitanja —</option>`,
		"Mjerni uređaj je u kvaru, a zadnje dobro očitanje nije od danas.")
	if odabrano(s, dobro) {
		t.Error("A: odabrano očitanje koje nije od dana akta")
	}
	// A bez ijednog dobrog očitanja: obrazac ne kaže da letva nema očitanja
	s = obrazac(service.IzborAkta{Zadano: -1, BezZadanog: a}, UnosObrasca{})
	ima("A bez dobrog", s, "Mjerni uređaj je u kvaru, a dobrog očitanja nema. Upiši vodostaj ili prognozu.",
		`<span>mjerni uređaj je u kvaru</span>`)
	if strings.Contains(s, "Letva nema očitanja s vodostajem") {
		t.Error("A bez dobrog očitanja kaže da letva nema očitanja")
	}

	// izbor se nije dao pročitati: nijedno očitanje nije zadano, a kad jest,
	// zadano je ono koje kaže izbor
	if i := (AktiPageData{}).ZadanoOcitanje(); i != -1 {
		t.Errorf("bez pročitanog izbora zadano je očitanje %d", i)
	}
	if i := (AktiPageData{IzborUcitan: true, Izbor: service.IzborAkta{Zadano: 1}}).ZadanoOcitanje(); i != 1 {
		t.Errorf("zadano je očitanje %d, želim 1", i)
	}

	s = obrazac(service.IzborAkta{Ocitanja: []service.OcitanjeZaAkt{dobro}}, UnosObrasca{})
	if strings.Contains(s, ">— bez očitanja —<") || strings.Contains(s, `name="bez_ocitanja"`) || !odabrano(s, dobro) {
		t.Error("bez kvara zadano nije zadnje očitanje")
	}
	// povratak s pitanjem: „— bez očitanja —” ostaje odabran i kad kvara više nema
	s = obrazac(service.IzborAkta{Ocitanja: []service.OcitanjeZaAkt{dobro}}, unosObrasca(url.Values{"vraceno": {"1"}, "potvrdi": {"vrijedi"}, "bez_ocitanja": {"1"}}))
	ima("povratak bez očitanja", s, `<option value="" selected>— bez očitanja —</option>`, `name="bez_ocitanja" value="1"`)
	if odabrano(s, dobro) {
		t.Error("povratak bez očitanja odabrao je zadnje")
	}
	// povratak s odabranim očitanjem: bez_ocitanja ne vrijedi
	s = obrazac(service.IzborAkta{Ocitanja: []service.OcitanjeZaAkt{kvarno, dobro}, Zadano: -1, BezZadanog: b},
		unosObrasca(url.Values{"vraceno": {"1"}, "potvrdi": {"vrijedi"}, "bez_ocitanja": {"1"}, "ocitanje_id": {dobro.ID.String()}}))
	if !odabrano(s, dobro) || strings.Contains(s, `<option value="" selected>`) {
		t.Error("povratak s odabranim očitanjem")
	}
}

// Traka uz nacrt kaže napomenu uz vodostaj; ovjereni akt je nema, a ni nacrt
// bez napomene. Akt je izmišljen.
func TestTrakaNapomeneVodostajaNaNacrtu(t *testing.T) {
	cm := 390
	napomena := "Vodostaj u aktu nije potvrđen: mjerni uređaj je vjerojatno u kvaru."
	a := models.Akt{ID: "n-1", Sektor: "B", AreaID: 16, Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Status: models.AktNacrt,
		VodostajCm: &cm, VodostajKad: time.Date(2026, 12, 23, 6, 0, 0, 0, models.Zagreb), VodostajNapomena: napomena}
	stranica := func(a models.Akt) string {
		return iscrtaj(t, "akt.html", AktiPageData{CurrentUser: &models.User{FullName: "Ana Anić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Akt: &a})
	}
	if s := stranica(a); !strings.Contains(s, "<strong>"+napomena+"</strong> Provjeri vodostaj prije ovjere.") {
		t.Error("nacrt nema traku s napomenom uz vodostaj")
	}
	a.Status = models.AktOvjeren
	if strings.Contains(stranica(a), napomena) {
		t.Error("ovjereni akt ima traku s napomenom")
	}
	a.Status, a.VodostajNapomena = models.AktNacrt, ""
	if strings.Contains(stranica(a), "Provjeri vodostaj prije ovjere") {
		t.Error("nacrt bez napomene ima traku")
	}
}

// Obrazac šalje „— bez očitanja —” poljem bez_ocitanja; zahtjev ga nosi do
// servisa samo kad očitanje nije izabrano.
func TestZahtjevAktaBezOcitanja(t *testing.T) {
	zahtjev := func(f url.Values) service.ZahtjevAkta {
		t.Helper()
		z, err := zahtjevIzObrasca(poslanObrazac(f), nil)
		if err != nil {
			t.Fatal(err)
		}
		return z
	}
	if z := zahtjev(url.Values{"station_id": {"letva-1"}, "bez_ocitanja": {"1"}}); !z.BezOcitanja || z.OcitanjeID != "" {
		t.Errorf("bez očitanja: %+v", z)
	}
	if z := zahtjev(url.Values{"station_id": {"letva-1"}}); z.BezOcitanja {
		t.Errorf("obrazac bez polja: %+v", z)
	}
	if z := zahtjev(url.Values{"ocitanje_id": {"o-1"}, "bez_ocitanja": {"1"}, "vrijedi": {"2026-12-23T08:00"}}); z.OcitanjeID != "o-1" || z.Vrijedi.IsZero() {
		t.Errorf("izabrano očitanje: %+v", z)
	}
}

// Nacrt odbijen zbog obične greške, a ne zbog pitanja o „Vrijedi od”, vrati
// obrazac s istim izborom očitanja, pa se ispravljen akt ne pozove na zadnje.
func TestOdbijenNacrtZadrziBezOcitanja(t *testing.T) {
	o := novaOkolinaObrasca(t)
	f := o.polja("USPOSTAVA", 1, "P.1.1")
	f.Set("bez_ocitanja", "1")
	f.Set("vodostaj_rucno", "305,5")
	l := o.posalji(f).Header().Get("Location")
	if !strings.Contains(mustUnescape(l), "nije cijeli broj centimetara") {
		t.Fatalf("nacrt nije odbijen: %s", mustUnescape(l))
	}
	if s := o.otvori(l); !strings.Contains(s, `<option value="" selected>— bez očitanja —</option>`) || !strings.Contains(s, `name="bez_ocitanja" value="1"`) {
		t.Error("vraćeni obrazac ne drži „— bez očitanja —”")
	}
}

// Kad istekne prijava, upisano vraća preglednik, a kvar mjernog uređaja se
// dotad mogao promijeniti. Upisano se zato ne traži po polju bez_ocitanja, a
// izbor kojeg na popisu više nema ne ostane prazan.
func TestVraceniIzborOcitanjaKojegViseNema(t *testing.T) {
	const obrazac = "../../web/templates/akt_form.html"
	if s := dioDatoteke(t, obrazac, `name="bez_ocitanja"`, ">"); !strings.Contains(s, "data-nije-zapis") {
		t.Error("po polju bez_ocitanja upisano se ne nađe kad se kvar promijeni")
	}
	kod := `
let ocitanje, vrati;
const document = {getElementById: () => ocitanje, createElement: () => ({})};
class Option { constructor(text, value, zadan, selected) { Object.assign(this, {text, value, selected}); } }
const obrazac = {addEventListener: (v, s) => { vrati = s; }};
obrazac.addEventListener('upisano-vraceno', ` + dioDatoteke(t, obrazac, "obrazac.addEventListener('upisano-vraceno', ", "\n  }\n") + `
for (const [izbor, polja] of [[0, {ocitanje_id: 'o-1'}], [-1, {ocitanje_id: ''}], [-1, {ocitanje_id: 'o-2'}], [-1, {}]]) {
  const dodano = [];
  ocitanje = {selectedIndex: izbor, add: (o, gdje) => dodano.push(gdje, o.text, o.value, o.selected), after: p => dodano.push(p.type, p.name, p.value)};
  vrati({detail: polja});
  console.log(JSON.stringify(dodano));
}`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		`[]`,
		`[0,"— bez očitanja —","",true,"hidden","bez_ocitanja","1"]`,
		`[0,"izabrano očitanje više se ne nudi","o-2",true]`,
		`[]`,
	})
}

// poslanObrazac je zahtjev s pročitanim poljima obrasca f.
func poslanObrazac(f url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/akti/novi", nil)
	r.Form, r.PostForm = f, f
	return r
}

// Obrazac koji se ne da pročitati vraća na novi akt s porukom i ne sastavlja
// ništa; dok akti nisu dostupni, program to kaže i ne ruši se.
func TestNacrtAktaIzNeispravnogObrasca(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obrazac.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	userRepo := repository.NewUserRepository(baza, ledger.New(baza, "cop"))
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	zovi := func(akti *service.AktService) *httptest.ResponseRecorder {
		h := NewAktiHandler(func() *service.AktService { return akti }, users, nil, nil, nil, nil, nil)
		r := httptest.NewRequest(http.MethodPost, "/akti/novi", strings.NewReader("station_id=%zz"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ctx := context.WithValue(r.Context(), contextKeyUser, &models.User{ID: uuid.New(), FullName: "Dežurni Primjer"})
		w := httptest.NewRecorder()
		h.HandleCreate(w, r.WithContext(context.WithValue(ctx, contextKeyPerms, &models.UserPermissions{})))
		return w
	}
	w := zovi(&service.AktService{})
	if l := w.Header().Get("Location"); !strings.HasPrefix(l, "/akti/novi?") || !strings.Contains(l, "error=Neispravan") {
		t.Errorf("neispravan obrazac: %d, %q", w.Code, l)
	}
	if w := zovi(nil); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "akti nisu dostupni") {
		t.Errorf("bez servisa akata: %d, %q", w.Code, w.Body)
	}
}
