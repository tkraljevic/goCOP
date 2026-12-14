package web

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/potrosnja"
)

const mb = 1 << 20

// ulazZaProbu su izmišljene brojke s crteža: Windows, 412 MB na računalu
func ulazZaProbu() ulazPotrosnje {
	sad := time.Date(2026, 12, 2, 14, 50, 30, 0, models.Zagreb)
	stupci := make([]potrosnja.Stupac, 40)
	for i := range stupci {
		stupci[i] = potrosnja.Stupac{Kraj: sad.Add(time.Duration(i-39) * 15 * time.Second), Udio: 0.04}
	}
	// u 14:46 satni krug, najviše 41 %
	stupci[22] = potrosnja.Stupac{Kraj: time.Date(2026, 12, 2, 14, 46, 15, 0, models.Zagreb), Udio: 0.41, SatniKrug: true}
	return ulazPotrosnje{
		sad: sad, pokrenut: sad.Add(-(3*24 + 4) * time.Hour),
		proces: potrosnja.Proces{Procesor: 2*time.Hour + 41*time.Minute, ZnaProcesor: true, Memorija: 412 * mb, ZnaMemoriju: true},
		memorija: potrosnja.MemorijaPrograma{Podaci: 142 * mb, Rezerva: 61 * mb, Zadaci: 9 * mb, OstaloGo: 34 * mb, UkupnoGo: 246 * mb,
			CiljCiscenja: 284 * mb, Gorutina: 214, UdioCiscenja: 0.018},
		minuta: 0.06, znaMinutu: true, stupci: stupci,
		poslovi: []potrosnja.StanjePosla{
			{Ime: potrosnja.PosaoWeb, Pokretanja: 900, ZadnjiPocetak: sad, ZadnjeTrajanje: 40 * time.Millisecond, Prosjek: 55 * time.Millisecond, RadiSada: 3},
			{Ime: potrosnja.NadzorDiska, Pokretanja: 400, ZadnjiPocetak: sad.Add(-30 * time.Second), ZadnjeTrajanje: 200 * time.Millisecond, Prosjek: 200 * time.Millisecond},
			{Ime: peers.PosaoSlanje, Pokretanja: 800, ZadnjiPocetak: sad.Add(-4 * time.Second), ZadnjeTrajanje: 4 * time.Second, Prosjek: 6 * time.Second, RadiSada: 1},
			{Ime: potrosnja.SvjezaArhiva, Pokretanja: 3, ZadnjiPocetak: time.Date(2026, 12, 2, 2, 10, 0, 0, models.Zagreb), ZadnjeTrajanje: 6*time.Minute + 12*time.Second, Prosjek: 6*time.Minute + 5*time.Second},
			{Ime: potrosnja.SatniKrug, Pokretanja: 76, ZadnjiPocetak: time.Date(2026, 12, 2, 14, 45, 0, 0, models.Zagreb), ZadnjeTrajanje: 3*time.Minute + 52*time.Second, Prosjek: 3*time.Minute + 40*time.Second},
		},
	}
}

func TestBrojkePotrosnjeKaoNaCrtezu(t *testing.T) {
	b := slozBrojke(ulazZaProbu())
	for _, x := range []struct{ ime, got, want string }{
		{"procesor", b.Procesor, "6 %"},
		{"memorija", b.Memorija, "412 MB"},
		{"natpis memorije", b.MemorijaNatpis, "memorija programa na računalu"},
		{"zadataka", b.Zadataka, "214"},
		{"čišćenje", b.Ciscenje, "1,8 %"},
		{"radi", b.Radi, "radi 3 dana i 4 h"},
		{"ukupno", b.MemorijaUkupno, "Ukupno na računalu 412 MB. Sljedeće čišćenje memorije počinje kod 284 MB podataka."},
		{"procesor rečenica", b.ProcesorRecenica, "Prosjek 4,9 %, najviše 41 % u 14:46. Od pokretanja program je potrošio 2 h 41 min procesorskog vremena."},
	} {
		if x.got != x.want {
			t.Errorf("%s: %q, želim %q", x.ime, x.got, x.want)
		}
	}
	dijelovi := []DioMemorije{
		{"Podaci programa", "142 MB", 34}, {"Rezerva za nove podatke", "61 MB", 15}, {"Zadaci (gorutine)", "9 MB", 2},
		{"Ostalo u Go-u", "34 MB", 8}, {"Baza SQLite i ostalo izvan Go-a", "166 MB", 40},
	}
	if !reflect.DeepEqual(b.Dijelovi, dijelovi) {
		t.Errorf("dijelovi %+v", b.Dijelovi)
	}
	if len(b.Stupci) != 40 || b.Stupci[22].Visina != 100 || !b.Stupci[22].SatniKrug || b.Stupci[0].Visina != 10 ||
		b.Stupci[22].Naslov != "14:46:15 · 41 %" {
		t.Errorf("stupci %+v … %+v", b.Stupci[0], b.Stupci[22])
	}
	redci := []RedakPosla{
		{"Satni krug (vodostaji i prognoza)", "14:45", "3 min 52 s", "3 min 40 s", "—", false},
		{"Nadzor diska", "14:50", "0,2 s", "0,2 s", "—", false},
		{"Razmjena s računalima, slanje", "sada", "4 s do sada", "6 s", "radi", true},
		{"Svježa arhiva", "02:10", "6 min 12 s", "6 min 5 s", "—", false},
		{"Web zahtjevi", "sada", "40 ms", "55 ms", "3", true},
	}
	if !reflect.DeepEqual(b.Poslovi, redci) {
		t.Errorf("poslovi:\n%+v\nželim\n%+v", b.Poslovi, redci)
	}
	// jedan web zahtjev (ovo osvježavanje) piše broj, ne „do sada”
	jedan := redciPoslova([]potrosnja.StanjePosla{{Ime: potrosnja.PosaoWeb, Pokretanja: 2, ZadnjiPocetak: time.Now(),
		ZadnjeTrajanje: 40 * time.Millisecond, Prosjek: 40 * time.Millisecond, RadiSada: 1}}, time.Now())
	if jedan[0].Sada != "1" || jedan[0].Trajanje != "40 ms" {
		t.Errorf("jedan web zahtjev: %+v", jedan[0])
	}
}

// macOS javlja samo najviše od pokretanja: nema trake za bazu, a natpis to kaže
func TestBrojkeKadSustavZnaSamoNajvise(t *testing.T) {
	u := ulazZaProbu()
	u.proces.MemorijaNajvise = true
	b := slozBrojke(u)
	if b.MemorijaNatpis != "memorija programa na računalu, najviše od pokretanja" || len(b.Dijelovi) != 4 {
		t.Fatalf("%q, %d dijelova", b.MemorijaNatpis, len(b.Dijelovi))
	}
	if !strings.HasPrefix(b.MemorijaUkupno, "Na računalu najviše od pokretanja 412 MB; Go sada drži 246 MB.") {
		t.Fatalf("%q", b.MemorijaUkupno)
	}
	// trake se mjere prema onome što drži Go
	if b.Dijelovi[0].Postotak != 58 {
		t.Fatalf("podaci %d %%", b.Dijelovi[0].Postotak)
	}
}

// Sustav koji ništa ne javlja: crtica, rečenica umjesto grafa, i ništa ne pada
func TestBrojkeKadSustavNistaNeZna(t *testing.T) {
	u := ulazZaProbu()
	u.proces, u.znaMinutu, u.stupci, u.poslovi = potrosnja.Proces{}, false, nil, nil
	u.memorija = potrosnja.MemorijaPrograma{}
	b := slozBrojke(u)
	if b.Procesor != "—" || b.Memorija != "—" || b.Stupci != nil || len(b.Poslovi) != 0 {
		t.Fatalf("%+v", b)
	}
	if b.ProcesorRecenica != "Ovaj sustav ne javlja koliko procesora program troši." ||
		!strings.Contains(b.MemorijaUkupno, "ovaj sustav ne javlja") || b.Dijelovi[0].Postotak != 0 {
		t.Fatalf("%q / %q / %+v", b.ProcesorRecenica, b.MemorijaUkupno, b.Dijelovi)
	}
	u.proces = potrosnja.Proces{Procesor: 3 * time.Second, ZnaProcesor: true}
	if r := slozBrojke(u).ProcesorRecenica; !strings.HasPrefix(r, "Prvi stupac stiže 15 sekundi") {
		t.Fatalf("%q", r)
	}
}

func TestJSONBrojkiImaSvaPolja(t *testing.T) {
	h := &potrosnjaStranica{ulaz: ulazZaProbu, snimac: bezSnimaca, sad: time.Now}
	w := httptest.NewRecorder()
	h.brojke(w, httptest.NewRequest(http.MethodGet, "/administracija/potrosnja/brojke", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
	}
	var polja map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &polja); err != nil {
		t.Fatal(err)
	}
	for _, ime := range []string{"procesor", "memorija", "memorijaNatpis", "zadataka", "ciscenje", "dijelovi", "memorijaUkupno",
		"memorijaBaza", "stupci", "procesorRecenica", "poslovi", "radi", "snimka"} {
		if len(polja[ime]) == 0 {
			t.Errorf("JSON nema polja %s", ime)
		}
	}
	if len(polja) != 13 {
		t.Errorf("JSON ima %d polja", len(polja))
	}
	// pravi ulaz ovog procesa ne smije pasti
	w = httptest.NewRecorder()
	(&potrosnjaStranica{ulaz: ulazSada, snimac: bezSnimaca, sad: time.Now}).brojke(w, httptest.NewRequest(http.MethodGet, "/administracija/potrosnja/brojke", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("pravi ulaz: %d", w.Code)
	}
}

// uvjetiPotrosnje: tko smije na Potrošnju resursa. Globalni administrator
// svojim očima smije i izvana kroz tunel (Odluke (13. 12. 2026.)); tuđim
// očima i bez prava administratora ne smije, ni s ovog računala ni izvana.
func uvjetiPotrosnje() []struct {
	opis   string
	u      uvjetiZahtjeva
	poruka string
} {
	izvana, tunel, tudjim, tudjimTunel := kaoAdmin, kaoAdmin, kaoAdmin, kaoAdmin
	izvana.adresa = adresaIzvana
	tunel.adresa, tunel.tunel = adresaTunela, true
	tudjim.tudjim = true
	tudjimTunel.adresa, tudjimTunel.tunel, tudjimTunel.tudjim = adresaTunela, true, true
	obican := uvjetiZahtjeva{perms: &models.UserPermissions{}, adresa: adresaLokalno, korisnik: adminIvic}
	obicanTunel := obican
	obicanTunel.adresa, obicanTunel.tunel = adresaTunela, true
	return []struct {
		opis   string
		u      uvjetiZahtjeva
		poruka string
	}{
		{"administrator iz lokalne mreže", kaoAdmin, ""},
		{"administrator izvana", izvana, ""},
		{"administrator kroz tunel", tunel, ""},
		{"bez prava", uvjetiZahtjeva{adresa: adresaLokalno}, zabranaNijeAdmin.potrosnja},
		{"obični korisnik", obican, zabranaNijeAdmin.potrosnja},
		{"obični korisnik kroz tunel", obicanTunel, zabranaNijeAdmin.potrosnja},
		{"tuđim očima", tudjim, zabranaTudjimOcima.potrosnja},
		{"tuđim očima kroz tunel", tudjimTunel, zabranaTudjimOcima.potrosnja},
	}
}

// Stranicu i brojke vidi samo globalni administrator, svojim očima, i
// izvana kroz tunel (Odluke (13. 12. 2026.))
func TestPotrosnjaSamoAdministratoruSvojimOcima(t *testing.T) {
	h := &potrosnjaStranica{tmpl: predlozakStranice(t, "administracija_potrosnja.html"), snimac: bezSnimaca, sad: time.Now, imeRacunala: func() string { return "Laptop za probu" },
		ulaz: ulazZaProbu}
	for _, ruta := range []struct {
		putanja string
		f       http.HandlerFunc
		sadrzi  string
	}{
		{"/administracija/potrosnja", h.prikazi, "Laptop za probu"},
		{"/administracija/potrosnja/brojke", h.brojke, `"procesor":"6 %"`},
	} {
		for _, x := range uvjetiPotrosnje() {
			w := httptest.NewRecorder()
			ogradaPotrosnje(ruta.f).ServeHTTP(w, zahtjevPostavki(http.MethodGet, ruta.putanja, nil, x.u))
			if x.poruka == "" {
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ruta.sadrzi) {
					t.Errorf("%s, %s: %d", ruta.putanja, x.opis, w.Code)
				}
				continue
			}
			if w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != x.poruka {
				t.Errorf("%s, %s: %d %q", ruta.putanja, x.opis, w.Code, w.Body.String())
			}
		}
	}
	if strings.Contains(zabranaNijeAdmin.potrosnja, "lokalne mreže") {
		t.Error("poruka za ne-administratora i dalje kaže da stranica radi samo iz lokalne mreže")
	}
}

// Rute su upisane s ogradom samoAdmin; bez prijave nitko ne dobiva stranicu
func TestRutePotrosnjeTrazePrijavu(t *testing.T) {
	s := &Server{mux: http.NewServeMux(), templates: map[string]*template.Template{}}
	s.rutePotrosnje()
	for _, x := range []struct{ metoda, putanja, uzorak string }{
		{http.MethodGet, "/administracija/potrosnja", "/administracija/potrosnja"},
		{http.MethodGet, "/administracija/potrosnja/brojke", "/administracija/potrosnja/brojke"},
		{http.MethodPost, "/administracija/potrosnja/snimi", "/administracija/potrosnja/snimi"},
		{http.MethodPost, "/administracija/potrosnja/prekini", "/administracija/potrosnja/prekini"},
		{http.MethodGet, "/administracija/potrosnja/snimke/2026-12-02-144500", "/administracija/potrosnja/snimke/{ime}"},
		{http.MethodGet, "/administracija/potrosnja/snimke/2026-12-02-144500/cpu.pb.gz", "/administracija/potrosnja/snimke/{ime}/{datoteka}"},
		{http.MethodPost, "/administracija/potrosnja/snimke/2026-12-02-144500/sacuvaj", "/administracija/potrosnja/snimke/{ime}/sacuvaj"},
		{http.MethodPost, "/administracija/potrosnja/snimke/2026-12-02-144500/obrisi", "/administracija/potrosnja/snimke/{ime}/obrisi"},
	} {
		r := httptest.NewRequest(x.metoda, x.putanja, nil)
		if _, uzorak := s.mux.Handler(r); uzorak != x.metoda+" "+x.uzorak {
			t.Errorf("%s %s: uzorak %q", x.metoda, x.putanja, uzorak)
		}
	}
}

func TestStranicaPotrosnjeIscrtana(t *testing.T) {
	html := iscrtaj(t, "administracija_potrosnja.html", PotrosnjaPageData{
		CurrentUser: adminIvic, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, ActiveNav: "admin",
		Racunalo: "Laptop za probu", Izdanje: "0.0.99-alfa", Sustav: sustavHR("windows", 8), Brojke: slozBrojke(ulazZaProbu()),
	})
	for _, dio := range []string{
		">Potrošnja resursa</h1>", "R · samo ovo računalo", "Laptop za probu", "radi 3 dana i 4 h", "0.0.99-alfa", "Windows · 8 jezgri",
		"Za kućni server otvori ovu stranicu na njegovoj adresi.",
		`data-polje="procesor">6 %<`, `data-polje="memorija">412 MB<`, `data-polje="zadataka">214<`, `data-polje="ciscenje">1,8 %<`,
		"Baza SQLite i ostalo izvan Go-a", `class="pot-stupac krug" style="height: 100%"`,
		"Satni krug (vodostaji i prognoza)", "4 s do sada", `href="/administracija/baza#prostor"`,
		"/administracija/potrosnja/brojke", "document.visibilityState",
	} {
		if !strings.Contains(html, dio) {
			t.Errorf("stranica nema %q", dio)
		}
	}
}

// Gumb Potrošnja resursa na Ovom računalu i mreži vidi samo administrator
func TestGumbPotrosnjeNaOvomRacunalu(t *testing.T) {
	for _, admin := range []bool{true, false} {
		html := iscrtaj(t, "settings.html", SettingsPageData{CurrentUser: adminIvic, Permissions: &models.UserPermissions{IsGlobalAdmin: admin}})
		if strings.Contains(html, `href="/administracija/potrosnja"`) != admin {
			t.Errorf("administrator %v: gumb %v", admin, !admin)
		}
	}
}

func TestIspisBrojevaPotrosnje(t *testing.T) {
	for _, x := range []struct{ got, want string }{
		{trajanjeHR(300 * time.Microsecond), "manje od 1 ms"},
		{trajanjeHR(40 * time.Millisecond), "40 ms"},
		{trajanjeHR(200 * time.Millisecond), "0,2 s"},
		{trajanjeHR(4 * time.Second), "4 s"},
		{trajanjeHR(38 * time.Second), "38 s"},
		{trajanjeHR(3 * time.Minute), "3 min"},
		{trajanjeHR(3*time.Minute + 52*time.Second), "3 min 52 s"},
		{trajanjeHR(2*time.Hour + 41*time.Minute), "2 h 41 min"},
		{trajanjeHR(5 * time.Hour), "5 h"},
		{bajtoviHR(512 * 1024), "512 kB"},
		{bajtoviHR(412 * mb), "412 MB"},
		{bajtoviHR(1536 * mb), "1,5 GB"},
		{bajtoviHR(12 * 1024 * mb), "12 GB"},
		{postotakHR(0.06), "6 %"},
		{postotakHR(0.018), "1,8 %"},
		{postotakHR(0.41), "41 %"},
		{postotakHR(0), "0 %"},
		{grupirajHR(1214), "1.214"},
		{dugoHR(12 * time.Minute), "12 min"},
		{dugoHR(5 * time.Hour), "5 h"},
		{dugoHR(5*time.Hour + 12*time.Minute), "5 h i 12 min"},
		{dugoHR(24 * time.Hour), "1 dan"},
		{dugoHR(76 * time.Hour), "3 dana i 4 h"},
		{sustavHR("linux", 2), "Linux · 2 jezgre"},
		{sustavHR("darwin", 1), "macOS · 1 jezgra"},
		{sustavHR("plan9", 5), "plan9 · 5 jezgri"},
		{nazivPosla("snijeg na tlu"), "Snijeg na tlu"},
		{nazivPosla(""), ""},
		{kadHR(time.Time{}, time.Now()), "—"},
		{kadHR(time.Date(2026, 12, 1, 21, 12, 0, 0, models.Zagreb), time.Date(2026, 12, 2, 9, 0, 0, 0, models.Zagreb)), "1. 12. u 21:12"},
	} {
		if x.got != x.want {
			t.Errorf("%q, želim %q", x.got, x.want)
		}
	}
}

// bezSnimaca je računalo na kojem se ne snima
func bezSnimaca() *potrosnja.Snimac { return nil }

func TestRedoslijedPoslova(t *testing.T) {
	poredak := []string{potrosnja.SatniKrug, potrosnja.SatniKrugRucno, "javni izvori", potrosnja.PosaoWeb}
	for i, ime := range poredak {
		if got := redoslijedPosla(ime); got != i {
			t.Errorf("%s: %d, želim %d", ime, got, i)
		}
	}
}

func TestBrojkeKadVezaPadne(t *testing.T) {
	w := &pisacKojiPada{zaglavlja: http.Header{}}
	(&potrosnjaStranica{ulaz: ulazZaProbu, snimac: bezSnimaca, sad: time.Now}).brojke(w, httptest.NewRequest(http.MethodGet, "/administracija/potrosnja/brojke", nil))
	if w.kod != http.StatusInternalServerError {
		t.Fatalf("%d", w.kod)
	}
	w = &pisacKojiPada{zaglavlja: http.Header{}}
	h := &potrosnjaStranica{tmpl: predlozakStranice(t, "administracija_potrosnja.html"), imeRacunala: func() string { return "Laptop za probu" }, ulaz: ulazZaProbu, snimac: bezSnimaca, sad: time.Now}
	h.prikazi(w, httptest.NewRequest(http.MethodGet, "/administracija/potrosnja", nil))
	if w.kod != http.StatusInternalServerError {
		t.Fatalf("stranica: %d", w.kod)
	}
}

// Ime računala je ime čvora; bez razmjene ime koje daje sustav
func TestImeRacunalaNaPotrosnji(t *testing.T) {
	ime, err := os.Hostname()
	if err != nil {
		t.Skip("sustav ne daje ime računala")
	}
	if (&Server{}).imeOvogRacunala() != ime {
		t.Error("bez razmjene nije ime od sustava")
	}
	p, _, _ := cvorZaUvoz(t, "laptop-za-probu")
	if got := (&Server{peersService: p}).imeOvogRacunala(); got == "" || got != p.Node().Name {
		t.Errorf("ime čvora %q, želim %q", got, p.Node().Name)
	}
}

// Stranica iz programa čita brojke ovog procesa
func TestStranicaPotrosnjeIzPrograma(t *testing.T) {
	h := (&Server{templates: map[string]*template.Template{}}).stranicaPotrosnje()
	if h.ulaz == nil || h.imeRacunala == nil || h.imeRacunala() == "" {
		t.Fatal("stranica nema ulaz ili ime računala")
	}
	if b := slozBrojke(h.ulaz()); b.Procesor == "" {
		t.Fatalf("%+v", b)
	}
	if h.snimac() != nil || h.uObrani(context.Background()) || h.sad().IsZero() {
		t.Fatal("bez snimača i zida nema snimanja ni obrane")
	}
	s := &Server{templates: map[string]*template.Template{}}
	sn := potrosnja.NoviSnimac(t.TempDir(), func() string { return "Laptop za probu" }, "0.0.99-alfa")
	s.SetSnimacPotrosnje(sn)
	if s.stranicaPotrosnje().snimac() != sn {
		t.Fatal("stranica ne snima snimačem programa")
	}
}
