package web

import (
	"context"
	"database/sql"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	webassets "gocop/web"

	"gocop/internal/db"
	"gocop/internal/kisomjeri"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/oborine"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func kisomjerPredlozak(t *testing.T) func(string) *template.Template {
	t.Helper()
	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("kisomjer.html")...)
	if err != nil {
		t.Fatal(err)
	}
	return func(string) *template.Template { return tp }
}

func kisomjerZahtjev(h http.HandlerFunc, put, code string) string {
	req := httptest.NewRequest("GET", put, nil)
	req.SetPathValue("code", code)
	req = req.WithContext(context.WithValue(req.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	w := httptest.NewRecorder()
	h(w, req)
	return w.Body.String()
}

// Bez zadanog sata stranica gleda pravi: testovi stranice sat uvijek zadaju, pa
// ovo provjerava da u radu ne stoji.
func TestSatStraniceKisomjera(t *testing.T) {
	h := &KisomjerStranicaHandler{}
	prije := time.Now()
	sad := h.sad()
	if poslije := time.Now(); sad.Before(prije) || sad.After(poslije) {
		t.Errorf("sat stranice %v, a mora biti između %v i %v", sad, prije, poslije)
	}
}

// Stranica kišomjera: Orahovica javlja i sate i 12-satne termine, pa se isto
// razdoblje ne smije zbrojiti dvaput; prognoza stvarnog kišomjera dolazi s
// najbliže izvedene točke i to piše; historijat zbraja godine i mjesece.
func TestStranicaKisomjera(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	svc := service.NewKisomjerService(repository.NewKisomjerRepository(baza, ledger.New(baza, "test")))
	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('orah-id', 'orahovica', 'Orahovica letva', ?, ?)`, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []models.Kisomjer{
		{Code: "dhmz-orahovica", Naziv: "Orahovica", Vrsta: models.KisomjerStvarni, Izvor: "dhmz", IzvorSifra: "1", Korak: "satni", Letva: "orahovica",
			Latitude: 45.54, Longitude: 17.88, Aktivan: true},
		{Code: "k-e-pobrde", Naziv: "Papuk pobrđe", Sliv: "E", Latitude: 45.6, Longitude: 17.8, Aktivan: true},
		{Code: "k-a-daleko", Naziv: "Koruška", Sliv: "A", Latitude: 46.7, Longitude: 13.8, Aktivan: true},
	} {
		k := k
		if err := svc.CreateKisomjer(ctx, admin, &k); err != nil {
			t.Fatal(err)
		}
	}

	ob, err := oborine.Otvori(filepath.Join(dir, "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ob.Close()
	sp := &kisomjeri.Spremiste{DB: ob}
	if err := sp.Pripremi(); err != nil {
		t.Fatal(err)
	}
	// Test i stranica gledaju isti, zadani sat. Sa stvarnim bi test pao kad
	// puni sat prođe između upisa kiše i otvaranja stranice.
	sada := time.Date(2026, 11, 21, 12, 59, 59, 0, models.Zagreb)
	zadnji := sada.Truncate(time.Hour)
	var m []kisomjeri.Mjerenje
	for i := 0; i < 30; i++ { // 30 sati po 1 mm
		m = append(m, kisomjeri.Mjerenje{Kisomjer: "dhmz-orahovica", Kraj: zadnji.Add(-time.Duration(i) * time.Hour), Sati: 1, Oborina: 1, Izvor: "kisomjer-dhmz"})
	}
	// isti sati još jednom kao 12-satni termini — ne smiju se pribrojiti
	m = append(m, kisomjeri.Mjerenje{Kisomjer: "dhmz-orahovica", Kraj: zadnji.Add(-2 * time.Hour), Sati: 12, Oborina: 12, Izvor: "kisomjer-dhmz"})
	if _, err := sp.Upisi(ctx, m); err != nil {
		t.Fatal(err)
	}
	sat := sada.Unix() / 3600
	for i := int64(1); i <= 30; i++ { // prognoza: 0,5 mm na sat
		if _, err := ob.Exec(`INSERT INTO satne (kisomjer, sat, oborina, prognoza, preuzeto) VALUES ('k-e-pobrde', ?, 0.5, 1, ?)`, sat+i, sada.Unix()); err != nil {
			t.Fatal(err)
		}
	}

	arhPut := filepath.Join(dir, "vodostaji.db")
	a, err := sql.Open("sqlite", arhPut)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'drava',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL,
			vrijednost REAL NOT NULL, PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID;
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'srednjak', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;
		INSERT INTO nizovi (letva, izvor, velicina, vrsta, zapisa) VALUES ('dhmz-orahovica', 'kisomjer-dhmz', 'oborina', 'dnevni', 730);`); err != nil {
		t.Fatal(err)
	}
	// 2024. i 2025.: svaki deseti dan 10 mm
	for d := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() < 2026; d = d.AddDate(0, 0, 1) {
		v := 0.0
		if d.YearDay()%10 == 0 {
			v = 10
		}
		if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES ('dhmz-orahovica','oborina','dnevni',?,?,'kisomjer-dhmz')`, d.Unix(), v); err != nil {
			t.Fatal(err)
		}
	}
	a.Close()
	arh, err := repository.OpenArhiva(arhPut)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	defer arh.Close()

	h := &KisomjerStranicaHandler{svc: func() *service.KisomjerService { return svc },
		arhiva: func() *repository.ArhivaRepository { return arh }, mjerenja: func() *kisomjeri.Spremiste { return sp },
		tmpl: kisomjerPredlozak(t), sat: func() time.Time { return sada }}

	s := kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/dhmz-orahovica", "dhmz-orahovica")
	for _, zeli := range []string{
		"Zadnja 24 h", ">24,0 <small>mm</small>", // 24 sata po 1 mm, bez 12-satnog termina
		`<dt>Uz letvu</dt><dd><a href="/readings/station/orah-id">Orahovica letva</a>.`, "Kiša se upisuje uz očitanje letve.",
		"Prognoza 24 h", ">12,0 <small>mm</small>", // 24 sata po 0,5 mm
		"najbližu izvedenu\n    točku <strong>Papuk pobrđe</strong>",
		`class="graf-kise"`, "kišomjer DHMZ-a",
	} {
		if !strings.Contains(s, zeli) {
			t.Errorf("očitanja: nema %q", zeli)
		}
	}
	if strings.Contains(s, ">36,0 <small>mm</small>") || strings.Contains(s, ">42,0 <small>mm</small>") {
		t.Error("12-satni termin pribrojen satima")
	}

	s = kisomjerZahtjev(h.ShowHistorijat, "/slivovi/kisomjer/dhmz-orahovica/historijat?god=2024", "dhmz-orahovica")
	for _, zeli := range []string{"Po godinama", "Po mjesecima 2024.", ">360,0<", "Prosječna godina", "dnevni zbroj", "najkišniji prvo"} {
		if !strings.Contains(s, zeli) {
			t.Errorf("historijat: nema %q", zeli)
		}
	}

	// izvedena točka: piše da je procjena, prognoza je njezina
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/k-e-pobrde", "k-e-pobrde")
	if !strings.Contains(s, "Izvedena točka ne mjeri") || strings.Contains(s, "najbližu izvedenu") {
		t.Error("izvedena točka: nema napomene o procjeni ili prognoza nije njezina")
	}
}

// Kad prognoze kiše nema ili se ne da pročitati, stranica kišomjera ne smije
// pisati 0,0 mm nego crticu i kratko objašnjenje; kad je pročitano manje od
// 24 ili 72 sata, mora napisati koliko sati nedostaje.
func TestStranicaKisomjeraPrognozaBezPodatakaINepotpuna(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	svc := service.NewKisomjerService(repository.NewKisomjerRepository(baza, ledger.New(baza, "test")))
	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	for _, k := range []models.Kisomjer{
		{Code: "k-prazna", Naziv: "Prazna točka", Sliv: "E", Latitude: 45.6, Longitude: 17.8, Aktivan: true},
		{Code: "k-djelomicna", Naziv: "Djelomična točka", Sliv: "E", Latitude: 45.7, Longitude: 17.9, Aktivan: true},
		{Code: "stvarni-daleko", Naziv: "Daleki kišomjer", Vrsta: models.KisomjerStvarni, Izvor: "dhmz", IzvorSifra: "9",
			Latitude: 46.8, Longitude: 13.5, Aktivan: true},
	} {
		k := k
		if err := svc.CreateKisomjer(ctx, admin, &k); err != nil {
			t.Fatal(err)
		}
	}

	ob, err := oborine.Otvori(filepath.Join(dir, "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ob.Close()
	sp := &kisomjeri.Spremiste{DB: ob}
	if err := sp.Pripremi(); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 11, 21, 12, 0, 0, 0, models.Zagreb)
	sat := sada.Unix() / 3600
	// Djelomična prognoza: 10 sati u prvih 24 h (nedostaje 14 sati) + 20 sati u 25..72 h (ukupno 30 od 72 -> nedostaju 42 sata)
	for i := int64(1); i <= 10; i++ {
		if _, err := ob.Exec(`INSERT INTO satne (kisomjer, sat, oborina, prognoza, preuzeto) VALUES ('k-djelomicna', ?, 1.0, 1, ?)`, sat+i, sada.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	for i := int64(25); i <= 44; i++ {
		if _, err := ob.Exec(`INSERT INTO satne (kisomjer, sat, oborina, prognoza, preuzeto) VALUES ('k-djelomicna', ?, 0.5, 1, ?)`, sat+i, sada.Unix()); err != nil {
			t.Fatal(err)
		}
	}

	h := &KisomjerStranicaHandler{
		svc:      func() *service.KisomjerService { return svc },
		arhiva:   func() *repository.ArhivaRepository { return nil },
		mjerenja: func() *kisomjeri.Spremiste { return sp },
		tmpl:     kisomjerPredlozak(t),
		sat:      func() time.Time { return sada },
	}

	// 1. Nema nijednog budućeg sata -> crtica i objašnjenje, nikad 0,0 mm u pločicama prognoze
	s := kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/k-prazna", "k-prazna")
	plocice := izmedju(s, `<div class="kisa-plocice">`, `</section>`)
	prog24 := izmedju(plocice, "Prognoza 24 h", "Prognoza 72 h")
	if strings.Contains(prog24, "0,0") {
		t.Errorf("bez budućih sati Prognoza 24 h piše 0,0: %s", prog24)
	}
	if !strings.Contains(prog24, "—") || !strings.Contains(prog24, "nema prognoze") {
		t.Errorf("bez budućih sati Prognoza 24 h nema crticu i napomenu: %s", prog24)
	}
	if !strings.Contains(plocice, "budućih sati prognoze") {
		t.Errorf("bez budućih sati nema kratkog objašnjenja ispod pločica: %s", plocice)
	}

	// 2. Djelomična prognoza -> prikazuje zbroj i koliko sati nedostaje
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/k-djelomicna", "k-djelomicna")
	plocice = izmedju(s, `<div class="kisa-plocice">`, `</section>`)
	for _, zeli := range []string{">10,0 <small>mm</small>", "nedostaje 14 sati", ">20,0 <small>mm</small>", "nedostaju 42 sata"} {
		if !strings.Contains(plocice, zeli) {
			t.Errorf("djelomična prognoza: nedostaje %q u %s", zeli, plocice)
		}
	}

	// 3. Stvarni kišomjer bez izvedene točke u 60 km -> crtica i razlog, nikad 0,0
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/stvarni-daleko", "stvarni-daleko")
	plocice = izmedju(s, `<div class="kisa-plocice">`, `</section>`)
	if !strings.Contains(plocice, "u krugu od 60 km nema izvedene točke") {
		t.Errorf("daleki kišomjer nema objašnjenje o 60 km: %s", plocice)
	}
	if !strings.Contains(izmedju(plocice, "Prognoza 24 h", "Prognoza 72 h"), "—") {
		t.Errorf("daleki kišomjer nema crticu za Prognozu 24 h: %s", plocice)
	}

	// 4. Prognoza se ne da pročitati (oštećena/nedostajuća tablica satne) -> crtica i objašnjenje, nikad 0,0
	if _, err := ob.Exec(`DROP TABLE satne`); err != nil {
		t.Fatal(err)
	}
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/k-djelomicna", "k-djelomicna")
	plocice = izmedju(s, `<div class="kisa-plocice">`, `</section>`)
	prog24 = izmedju(plocice, "Prognoza 24 h", "Prognoza 72 h")
	if strings.Contains(prog24, "0,0") {
		t.Errorf("pri grešci čitanja Prognoza 24 h piše 0,0: %s", prog24)
	}
	if !strings.Contains(prog24, "—") || !strings.Contains(plocice, "ne može pročitati") {
		t.Errorf("pri grešci čitanja nema crtice ili objašnjenja: %s", plocice)
	}

	// 5. Bez spremišta oborina -> crtica i poruka da prognoza trenutačno nije dostupna
	hBez := &KisomjerStranicaHandler{
		svc:      func() *service.KisomjerService { return svc },
		arhiva:   func() *repository.ArhivaRepository { return nil },
		mjerenja: func() *kisomjeri.Spremiste { return nil },
		tmpl:     kisomjerPredlozak(t),
		sat:      func() time.Time { return sada },
	}
	sBez := kisomjerZahtjev(hBez.ShowOcitanja, "/slivovi/kisomjer/k-prazna", "k-prazna")
	plociceBez := izmedju(sBez, `<div class="kisa-plocice">`, `</section>`)
	if !strings.Contains(plociceBez, "Prognoza trenutačno nije dostupna.") {
		t.Errorf("bez baze oborina nedostaje objašnjenje: %s", plociceBez)
	}
	if strings.Contains(izmedju(plociceBez, "Prognoza 24 h", "Prognoza 72 h"), "0,0") {
		t.Errorf("bez baze oborina Prognoza 24 h piše 0,0")
	}
}

// NedostajeSati vraća prazan niz za n <= 0 i pravilnu hrvatsku množinu za n > 0.
func TestNedostajeSati(t *testing.T) {
	var p KisomjerStranica
	for _, s := range []struct {
		n    int
		want string
	}{
		{-2, ""},
		{0, ""},
		{1, "nedostaje 1 sat"},
		{2, "nedostaju 2 sata"},
		{5, "nedostaje 5 sati"},
		{21, "nedostaje 21 sat"},
		{22, "nedostaju 22 sata"},
	} {
		if got := p.NedostajeSati(s.n); got != s.want {
			t.Errorf("NedostajeSati(%d) = %q, očekivano %q", s.n, got, s.want)
		}
	}
}

// Pločice „Zadnja 24 h” i „Zadnja 72 h” moraju reći koliko sati nedostaje kad
// nisu stigli svi sati, a kad su svi stigli te napomene nema.
func TestStranicaKisomjeraZadnjih24I72NedostajuSati(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	svc := service.NewKisomjerService(repository.NewKisomjerRepository(baza, ledger.New(baza, "test")))
	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	for _, k := range []models.Kisomjer{
		{Code: "kis-rupe", Naziv: "S rupama", Vrsta: models.KisomjerStvarni, Izvor: "dhmz", IzvorSifra: "1", Korak: "satni",
			Latitude: 45.5, Longitude: 18.0, Aktivan: true},
		{Code: "kis-pun", Naziv: "Pun", Vrsta: models.KisomjerStvarni, Izvor: "dhmz", IzvorSifra: "2", Korak: "satni",
			Latitude: 45.5, Longitude: 18.1, Aktivan: true},
		{Code: "kis-12h", Naziv: "Dvanaestosatni", Vrsta: models.KisomjerStvarni, Izvor: "dhmz", IzvorSifra: "3", Korak: "12-satni",
			Latitude: 45.5, Longitude: 18.2, Aktivan: true},
	} {
		k := k
		if err := svc.CreateKisomjer(ctx, admin, &k); err != nil {
			t.Fatal(err)
		}
	}

	ob, err := oborine.Otvori(filepath.Join(dir, "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ob.Close()
	sp := &kisomjeri.Spremiste{DB: ob}
	if err := sp.Pripremi(); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 11, 21, 12, 30, 0, 0, models.Zagreb)
	zadnji := sada.Truncate(time.Hour)
	var m []kisomjeri.Mjerenje
	// kis-rupe: 18 sati u zadnja 24 h (nedostaje 6) + 12 sati u 25..72 h (ukupno 30 -> nedostaju 42)
	for i := 0; i < 18; i++ {
		m = append(m, kisomjeri.Mjerenje{Kisomjer: "kis-rupe", Kraj: zadnji.Add(-time.Duration(i) * time.Hour), Sati: 1, Oborina: 1, Izvor: "kisomjer-dhmz"})
	}
	for i := 24; i < 36; i++ {
		m = append(m, kisomjeri.Mjerenje{Kisomjer: "kis-rupe", Kraj: zadnji.Add(-time.Duration(i) * time.Hour), Sati: 1, Oborina: 1, Izvor: "kisomjer-dhmz"})
	}
	// kis-pun: svih 72 sata
	for i := 0; i < 72; i++ {
		m = append(m, kisomjeri.Mjerenje{Kisomjer: "kis-pun", Kraj: zadnji.Add(-time.Duration(i) * time.Hour), Sati: 1, Oborina: 0.5, Izvor: "kisomjer-dhmz"})
	}
	// kis-12h: samo 1 dvanaestosatni termin u zadnja 24 h (nedostaje 12 sati)
	m = append(m, kisomjeri.Mjerenje{Kisomjer: "kis-12h", Kraj: zadnji, Sati: 12, Oborina: 4, Izvor: "kisomjer-dhmz"})
	if _, err := sp.Upisi(ctx, m); err != nil {
		t.Fatal(err)
	}

	h := &KisomjerStranicaHandler{
		svc:      func() *service.KisomjerService { return svc },
		arhiva:   func() *repository.ArhivaRepository { return nil },
		mjerenja: func() *kisomjeri.Spremiste { return sp },
		tmpl:     kisomjerPredlozak(t),
		sat:      func() time.Time { return sada },
	}

	// 1. Kišomjer s rupama: piše koliko sati nedostaje za 24 h i 72 h
	s := kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/kis-rupe", "kis-rupe")
	z24 := izmedju(s, "Zadnja 24 h", "Zadnja 72 h")
	z72 := izmedju(s, "Zadnja 72 h", "Zadnjih 7 dana")
	if !strings.Contains(z24, ">18,0 <small>mm</small>") || !strings.Contains(z24, "nedostaje 6 sati") {
		t.Errorf("Zadnja 24 h s rupama: %s", z24)
	}
	if !strings.Contains(z72, ">30,0 <small>mm</small>") || !strings.Contains(z72, "nedostaju 42 sata") {
		t.Errorf("Zadnja 72 h s rupama: %s", z72)
	}

	// 2. Pun kišomjer (svih 72 h): nema napomene da sati nedostaju
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/kis-pun", "kis-pun")
	z24 = izmedju(s, "Zadnja 24 h", "Zadnja 72 h")
	z72 = izmedju(s, "Zadnja 72 h", "Zadnjih 7 dana")
	if strings.Contains(z24, "nedostaj") || strings.Contains(z72, "nedostaj") {
		t.Errorf("pun kišomjer ne smije pisati da sati nedostaju: 24h=%s 72h=%s", z24, z72)
	}

	// 3. 12-satni kišomjer s jednim terminom u 24 h: nedostaje 12 sati (ne 23!)
	s = kisomjerZahtjev(h.ShowOcitanja, "/slivovi/kisomjer/kis-12h", "kis-12h")
	z24 = izmedju(s, "Zadnja 24 h", "Zadnja 72 h")
	if !strings.Contains(z24, "nedostaje 12 sati") {
		t.Errorf("12-satni kišomjer s 1 terminom: očekivano „nedostaje 12 sati”, dobiveno: %s", z24)
	}
}

// Poruka preskočene probe kaže da proba treba stvarne baze čvora iz data/ i
// da ništa ne provjerava, da se ne broji među provjere koje samo čekaju
// varijablu okoline (Odluke (8. 10. 2026.), pitanje 13)
func TestPorukaProbeKisomjeraKazeStoTreba(t *testing.T) {
	for _, zeli := range []string{"GOCOP_KISA_PROBA", "data/", "gocop.db", "oborine.db", "vodostaji.db", "pregled okom", "ne provjerava"} {
		if !strings.Contains(porukaProbeKisomjera, zeli) {
			t.Errorf("poruka ne kaže %q: %s", zeli, porukaProbeKisomjera)
		}
	}
}

// porukaProbeKisomjera kaže što ručnoj probi stranice kišomjera treba
const porukaProbeKisomjera = "ručna proba: iscrta stranice kišomjera na stvarnim bazama čvora u data/ " +
	"(gocop.db, oborine.db, vodostaji.db) u mapu GOCOP_KISA_PROBA=<mapa za HTML>, za pregled okom; " +
	"ništa ne provjerava, pa se bez te varijable preskače"

// TestStranicaKisomjeraNaPravimPodacima iscrta stranice na pravim bazama
// čvora, za pregled okom. Pokreće se samo s GOCOP_KISA_PROBA=<mapa za HTML>.
func TestStranicaKisomjeraNaPravimPodacima(t *testing.T) {
	izlaz := os.Getenv("GOCOP_KISA_PROBA")
	if izlaz == "" {
		t.Skip(porukaProbeKisomjera)
	}
	podaci := "../../data/"
	baza, err := sql.Open("sqlite", podaci+"gocop.db?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	svc := service.NewKisomjerService(repository.NewKisomjerRepository(baza, nil))
	ob, err := sql.Open("sqlite", podaci+"oborine.db?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	arh, _ := repository.OpenArhiva(podaci + "vodostaji.db")
	h := &KisomjerStranicaHandler{svc: func() *service.KisomjerService { return svc },
		arhiva: func() *repository.ArhivaRepository { return arh }, mjerenja: func() *kisomjeri.Spremiste { return &kisomjeri.Spremiste{DB: ob} },
		tmpl: kisomjerPredlozak(t)}
	for _, z := range []struct{ ime, put, code string }{
		{"orahovica", "/slivovi/kisomjer/dhmz-orahovica", "dhmz-orahovica"},
		{"orahovica30", "/slivovi/kisomjer/dhmz-orahovica?pogled=30", "dhmz-orahovica"},
		{"osijek", "/slivovi/kisomjer/dhmz-osijek", "dhmz-osijek"},
		{"pljusak", "/slivovi/kisomjer/pljusak-belisce", "pljusak-belisce"},
		{"izvedena", "/slivovi/kisomjer/k-a-pobrde-1", "k-a-pobrde-1"},
		{"hist", "/slivovi/kisomjer/dhmz-varazdin/historijat?god=2023", "dhmz-varazdin"},
		{"histmj", "/slivovi/kisomjer/dhmz-varazdin/historijat?god=2023&mj=5", "dhmz-varazdin"},
	} {
		f := kisomjerZahtjev(h.ShowOcitanja, z.put, z.code)
		if strings.Contains(z.put, "historijat") {
			f = kisomjerZahtjev(h.ShowHistorijat, z.put, z.code)
		}
		if err := os.WriteFile(filepath.Join(izlaz, z.ime+".html"), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
