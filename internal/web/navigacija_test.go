package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/web"
)

// iscrtajSkoljku iscrta stranicu registara s danim podacima školjke
// (izbornik, gornja i donja traka iz base.html)
func iscrtajSkoljku(t *testing.T, data DashboardViewData) string {
	t.Helper()
	predlosci, err := fs.Sub(web.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska("registri.html")...)
	if err != nil {
		t.Fatal(err)
	}
	var izlaz bytes.Buffer
	if err := tmpl.ExecuteTemplate(&izlaz, "registri.html", data); err != nil {
		t.Fatal(err)
	}
	return izlaz.String()
}

// dio je dio HTML-a od oznake do njezina kraja
func dio(t *testing.T, html, od, do string) string {
	t.Helper()
	i := strings.Index(html, od)
	if i < 0 {
		t.Fatalf("stranica nema %q", od)
	}
	j := strings.Index(html[i:], do)
	if j < 0 {
		t.Fatalf("%q nema kraja %q", od, do)
	}
	return html[i : i+j]
}

// sadrzajStranice je samo glavni sadržaj, bez izbornika i traka: natpisi
// izbornika (Teren, Dokumenti…) ne smiju zadovoljiti provjeru sadržaja
func sadrzajStranice(html string) string {
	i := strings.Index(html, "<main")
	j := strings.LastIndex(html, "</main>")
	if i < 0 || j < i {
		return html
	}
	return html[i:j]
}

func prikaziNavigaciju(t *testing.T, moduli models.Visibility) string {
	t.Helper()
	html := iscrtajSkoljku(t, DashboardViewData{ActiveNav: "users", ViewAsBanner: ViewAsBanner{Modules: moduli}})
	return dio(t, html, `<nav class="main-nav"`, `</nav>`)
}

// Djelatnici su vlastita stavka glavnog izbornika (Odluke (30. 10. 2026.)), a
// Registri jedna stavka koja vodi na ulaz s popisom registara (Odluke
// (10. 11. 2026.)). Isti izbornik je i na mobitelu, otvoren gumbom „Više”.
func TestDjelatniciSuVlastitaStavkaIzbornika(t *testing.T) {
	nav := prikaziNavigaciju(t, models.Visibility{
		models.ModuleRegisters: true,
		models.ModuleUsers:     true,
	})
	if !strings.Contains(nav, `<a href="/users" class="nav-link active"`) {
		t.Error("Djelatnici nisu istaknuta stavka glavnog izbornika")
	}
	if strings.Count(nav, `href="/users"`) != 1 {
		t.Error("Djelatnici su u izborniku više puta")
	}
	if !strings.Contains(nav, `<a href="/registri" class="nav-link ">`) || strings.Contains(nav, `href="/organizacija"`) {
		t.Error("Registri nisu jedna stavka izbornika, ili su istaknuti dok je otvoren imenik djelatnika")
	}
}

func TestDjelatniciBezRegistaraIRegistriBezDjelatnika(t *testing.T) {
	nav := prikaziNavigaciju(t, models.Visibility{models.ModuleUsers: true})
	if !strings.Contains(nav, `<a href="/users" class="nav-link`) {
		t.Error("korisnik s imenikom nema stavku Djelatnici")
	}
	if strings.Contains(nav, `href="/registri"`) {
		t.Error("korisniku bez modula Registri ponuđeni su Registri")
	}
	nav = prikaziNavigaciju(t, models.Visibility{models.ModuleRegisters: true})
	if strings.Contains(nav, `href="/users"`) {
		t.Error("korisniku bez modula Djelatnici ponuđeni su Djelatnici")
	}
	if !strings.Contains(nav, `href="/registri"`) {
		t.Error("korisnik s Registrima nema Registre")
	}
}

// Sredstva za obranu su vlastita stavka izbornika, a ne dio Registara
// (sustav dizajna, Odluke (31. 10. 2026.)); vidi ih tko vidi registre
func TestSredstvaSuVlastitaStavkaIzbornika(t *testing.T) {
	nav := prikaziNavigaciju(t, models.Visibility{models.ModuleRegisters: true})
	if !strings.Contains(nav, `<a href="/sredstva" class="nav-link`) {
		t.Error("Sredstva nisu stavka glavnog izbornika")
	}
	if strings.Count(nav, `href="/sredstva"`) != 1 {
		t.Error("Sredstva su u izborniku više puta")
	}
	if strings.Contains(prikaziNavigaciju(t, models.Visibility{models.ModuleUsers: true}), `href="/sredstva"`) {
		t.Error("korisniku bez modula Registri ponuđena su Sredstva")
	}
}

// Naslov u gornjoj traci je stavka izbornika kojoj stranica pripada; registri
// objekata (objekti-*) pripadaju Registrima. Inicijali su prvo slovo prvog i
// zadnjeg imena.
func TestNaslovGornjeTrakeIInicijali(t *testing.T) {
	for nav, zeli := range map[string]string{
		"": "Naslovna", "dashboard": "Naslovna", "readings": "Očitanja", "prognoze": "Prognoze",
		"journals": "Dokumenti", "sredstva": "Sredstva",
		"sections": "Registri", "firme": "Registri", navObjekta("nasip"): "Registri", navObjekta("crpna-stanica"): "Registri",
		"sync": "Administracija", "moduli": "Administracija", "users": "Djelatnici i dežurstva",
		"pomoc": "Pomoć", "profile": "Profil", "posta": "Sandučić", "nepoznato": "goCOP",
	} {
		if got := navNaslov(nav); got != zeli {
			t.Errorf("navNaslov(%q) = %q, želi %q", nav, got, zeli)
		}
	}
	for ime, zeli := range map[string]string{
		"Marko Marić": "MM", "Ana Marija Horvat": "AH", "ivana kovač": "IK", "  Pero  Perić  ": "PP",
		"Đuro": "Đ", "šime šarić": "ŠŠ", "": "?", "   ": "?",
	} {
		if got := inicijali(ime); got != zeli {
			t.Errorf("inicijali(%q) = %q, želi %q", ime, got, zeli)
		}
	}
}

// Gornja traka: naslov stavke, krug s inicijalima prijavljene osobe i oznaka
// razmjene; bez prijavljene osobe (npr. stranica prijave) nema ni kruga ni
// oznake. Registar objekata ističe Registre u izborniku.
func TestGornjaTraka(t *testing.T) {
	html := iscrtajSkoljku(t, DashboardViewData{
		ActiveNav:    navObjekta("nasip"),
		CurrentUser:  &models.User{FullName: "Ana Marija Horvat"},
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleRegisters: true, models.ModuleJournals: true}},
	})
	vrh := dio(t, html, `<header class="vrh"`, `</header>`)
	for _, zeli := range []string{`<h1 class="vrh-naslov">Registri</h1>`, `>AH</a>`, `id="vrh-razmjena"`, `data-stanje="nema"`, `href="/dogadjanja"`} {
		if !strings.Contains(vrh, zeli) {
			t.Errorf("gornja traka nema %q:\n%s", zeli, vrh)
		}
	}
	nav := dio(t, html, `<nav class="main-nav"`, `</nav>`)
	if !strings.Contains(nav, `<a href="/registri" class="nav-link active">`) {
		t.Error("registar objekata ne ističe Registre u izborniku")
	}
	vrh = dio(t, iscrtajSkoljku(t, DashboardViewData{}), `<header class="vrh"`, `</header>`)
	if strings.Contains(vrh, "vrh-osoba") || strings.Contains(vrh, "vrh-razmjena") {
		t.Errorf("bez prijavljene osobe gornja traka ima osobu ili razmjenu:\n%s", vrh)
	}
}

// Oznaka razmjene vodi na Stanje razmjene samo onoga tko ima Administraciju.
// Ostalima je ikona samo oznaka, jer ih je poveznica vodila na stranicu koju
// ne smiju otvoriti (Odluke (27. 11. 2026.)).
func TestOznakaRazmjenePoPravu(t *testing.T) {
	traka := func(moduli models.Visibility) string {
		return dio(t, iscrtajSkoljku(t, DashboardViewData{
			CurrentUser:  &models.User{FullName: "Ana Marija Horvat"},
			ViewAsBanner: ViewAsBanner{Modules: moduli},
		}), `<header class="vrh"`, `</header>`)
	}
	uprava := traka(models.Visibility{models.ModuleAdmin: true})
	if !strings.Contains(uprava, `<a href="/sinkronizacija" class="vrh-gumb" id="vrh-razmjena"`) {
		t.Errorf("uz Administraciju oznaka razmjene ne vodi na Stanje razmjene:\n%s", uprava)
	}
	obicni := traka(models.Visibility{models.ModuleRegisters: true})
	if !strings.Contains(obicni, `<span class="vrh-gumb vrh-oznaka" id="vrh-razmjena"`) {
		t.Errorf("bez Administracije oznaka razmjene nije samo oznaka:\n%s", obicni)
	}
	for _, ne := range []string{`href="/sinkronizacija"`, `href="/administracija"`} {
		if strings.Contains(obicni, ne) {
			t.Errorf("bez Administracije gornja traka ima poveznicu %s:\n%s", ne, obicni)
		}
	}
}

// Zvono vodi na Događanja, a ona su dio Dokumenata. Vodočuvara i skladištara
// zvono je vodilo na stranicu koju ne smiju otvoriti.
func TestZvonoSamoUzDokumente(t *testing.T) {
	ima := func(moduli models.Visibility) bool {
		return strings.Contains(dio(t, iscrtajSkoljku(t, DashboardViewData{
			CurrentUser:  &models.User{FullName: "Ana Marija Horvat"},
			ViewAsBanner: ViewAsBanner{Modules: moduli},
		}), `<header class="vrh"`, `</header>`), `href="/dogadjanja"`)
	}
	if !ima(models.Visibility{models.ModuleJournals: true}) {
		t.Error("uz Dokumente nema zvona")
	}
	if ima(models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true}) {
		t.Error("bez Dokumenata zvono vodi na zabranjenu stranicu")
	}
}

// Donja traka na mobitelu: Naslovna, Očitanja, Prognoze i Dokumenti, pa
// „Više” koje otvara izbornik. Stranica Teren je ukinuta (Odluke
// (14. 11. 2026.)), pa je nema ni u traci ni u izborniku.
func TestDonjaTrakaNaMobitelu(t *testing.T) {
	traka := dio(t, iscrtajSkoljku(t, DashboardViewData{
		ActiveNav:    "readings",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true, models.ModuleJournals: true, models.ModuleField: true}},
	}), `<nav class="donja-traka"`, `</nav>`)
	for _, zeli := range []string{`href="/" class="donja-stavka "`, `href="/readings" class="donja-stavka active"`, `href="/prognoze"`, `href="/dnevnici"`, `aria-controls="izbornik"`, "Više"} {
		if !strings.Contains(traka, zeli) {
			t.Errorf("donja traka nema %q:\n%s", zeli, traka)
		}
	}
	vodocuvar := iscrtajSkoljku(t, DashboardViewData{ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleField: true, models.ModuleReadings: true}}})
	traka = dio(t, vodocuvar, `<nav class="donja-traka"`, `</nav>`)
	if !strings.Contains(traka, `href="/readings"`) || strings.Contains(traka, `href="/dnevnici"`) {
		t.Errorf("vodočuvaru bez dokumenata donja traka ne vodi na Očitanja:\n%s", traka)
	}
	if strings.Contains(vodocuvar, `href="/teren"`) {
		t.Error("izbornik još vodi na ukinutu stranicu Teren")
	}
}

// Ulaz u Registre (17a, 1): skupine s retcima kao ulaz Dokumenata, svaki
// redak vodi na svoj registar; Djelatnici i Sredstva imaju svoje stavke
// izbornika, pa ih na ulazu nema (Odluke (10. 11. 2026.), 18).
func TestUlazURegistrePoSkupinama(t *testing.T) {
	html := sadrzajStranice(iscrtajSkoljku(t, DashboardViewData{ActiveNav: "registri"}))
	for _, zeli := range []string{`data-naziv-stranice="Registri"`, "<h3>Ustroj</h3>", "<h3>Mjerenja</h3>", "<h3>Objekti</h3>", "<h3>Vode</h3>", "<h3>Ostalo</h3>",
		`href="/organizacija"`, `href="/sections"`, `href="/stations"`, `href="/slivovi"`, `href="/nasipi"`, `href="/ostali-objekti"`,
		`href="/registri/povezanost-objekata"`, `href="/watercourses"`, `href="/territories"`, `href="/firme"`, `href="/odrzavanje"`} {
		if !strings.Contains(html, zeli) {
			t.Errorf("ulaz u Registre nema %q", zeli)
		}
	}
	for _, ne := range []string{`href="/users"`, `href="/sredstva"`, "Otvori registar"} {
		if strings.Contains(html, ne) {
			t.Errorf("ulaz u Registre ima %q", ne)
		}
	}
}

// Natpisi u donjoj traci na mobitelu („Očitanja”, „Prognoze”) ne smiju ostati
// bez donjeg dijela slova j i g: visina trake ostaje 80 px, natpis ima nižu
// visinu retka i i dalje se skraćuje s tri točke.
func TestDonjaTrakaNatpisStaneCijeli(t *testing.T) {
	css, err := web.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	tekst := string(css)
	if !strings.Contains(tekst, "--donja-visina: 80px;") {
		t.Error("visina donje trake (--donja-visina) mora ostati 80px")
	}
	m := regexp.MustCompile(`\.donja-stavka span\s*\{([^}]+)\}`).FindStringSubmatch(tekst)
	if m == nil {
		t.Fatal("u style.css nema pravila .donja-stavka span")
	}
	pravilo := m[1]
	for _, zeli := range []string{"overflow: hidden", "text-overflow: ellipsis", "white-space: nowrap"} {
		if !strings.Contains(pravilo, zeli) {
			t.Errorf(".donja-stavka span nema %q: %s", zeli, pravilo)
		}
	}
	lh := regexp.MustCompile(`line-height:\s*([0-9.]+)`).FindStringSubmatch(pravilo)
	if lh == nil {
		t.Fatalf(".donja-stavka span nema line-height (nasljeđuje 1.5 pa reže slova): %s", pravilo)
	}
	visina, err := strconv.ParseFloat(lh[1], 64)
	if err != nil || visina <= 1.0 || visina > 1.25 {
		t.Errorf(".donja-stavka span line-height = %q, očekujem između 1.05 i 1.25", lh[1])
	}
}
