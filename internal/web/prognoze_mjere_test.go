package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	webassets "gocop/web"
)

// zaglavljeIzdanja je prvi redak izdanja.csv kakav program stvarno šalje
func zaglavljeIzdanja(t *testing.T) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "p.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(db, []prognoza.Izdana{
		{Letva: "izmisljena", Velicina: "vodostaj", Izdano: 496832, Ciljni: 496856, Vrijednost: 10, Dolje: 5, Gore: 15, Model: "lanac-1"},
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := &PrognozeHandler{citac: func() *CitacPrognoza { return c }}
	rec := httptest.NewRecorder()
	h.IzvoziIzdanja(rec, httptest.NewRequest("GET", "/prognoze/izdanja.csv?od=2026-09-01&do=2026-09-30", nil))
	prvi, _, _ := strings.Cut(rec.Body.String(), "\n")
	return prvi
}

// R skripta se poslužuje kao datoteka za preuzimanje, ista kao ugrađena.
func TestMjereRSePosluzuje(t *testing.T) {
	rec := httptest.NewRecorder()
	(&PrognozeHandler{}).PosluziMjereR(rec, httptest.NewRequest("GET", "/prognoze/mjere.R", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(webassets.MjereR) {
		t.Fatalf("mjere.R: %d, %d bajtova", rec.Code, rec.Body.Len())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), `filename="mjere.R"`) {
		t.Errorf("zaglavlje: %q", rec.Header().Get("Content-Disposition"))
	}
	if !strings.HasPrefix(rec.Body.String(), "# Mjere točnosti prognoze") {
		t.Errorf("skripta ne počinje opisom: %.80q", rec.Body.String())
	}
}

// Stupci koje skripta čita postoje u zaglavlju izdanja.csv: kad se izvoz
// promijeni, test pada prije nego što skripta prestane raditi.
func TestMjereRCitaStupceIzdanja(t *testing.T) {
	m := regexp.MustCompile(`(?m)^stupci_izdanja <- c\(([^)]*)\)`).FindSubmatch(webassets.MjereR)
	if m == nil {
		t.Fatal("u mjere.R nema popisa stupci_izdanja")
	}
	stupci := regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(m[1], -1)
	if len(stupci) < 8 {
		t.Fatalf("popis stupaca je prekratak: %s", m[1])
	}
	zaglavlje := strings.Split(strings.TrimPrefix(zaglavljeIzdanja(t), "\ufeff"), ";")
	for _, s := range stupci {
		ime := string(s[1])
		if !strings.Contains(";"+strings.Join(zaglavlje, ";")+";", ";"+ime+";") {
			t.Errorf("skripta čita stupac %q kojeg izdanja.csv nema (%v)", ime, zaglavlje)
		}
	}
}

// Skripta se izvrši na izmišljenom izdanja.csv i sažetku valova i ispiše
// mjere izračunate na ruke. Treba Rscript, pa se bez njega preskače.
func TestMjereRRacunaNaIzmisljenimPodacima(t *testing.T) {
	rscript, err := exec.LookPath("Rscript")
	if err != nil {
		t.Skip("nema Rscripta")
	}
	dir := t.TempDir()
	// Pogreške na 24 h: −2 i +4 → pomak 1, RMSE √10 = 3,2. Postojanost
	// (voda u satu izdanja) griješi −12 i −4 → RMSE √80 = 8,9, vještina 65 %.
	// Prva vrijednost je u rasponu, druga 1 cm ispod → pokrivenost 50 %,
	// interval score (12 + 6 + 1/0,15) / 2 = 12,3.
	izdanja := zaglavljeIzdanja(t) + "\n" +
		"2026-09-05 08:00;izmisljena;vodostaj;2026-09-05 08:00;0;100;100;100;lanac-1;ne;100\n" +
		"2026-09-05 08:00;izmisljena;vodostaj;2026-09-06 08:00;24;110;104;116;lanac-1;ne;112\n" +
		"2026-09-06 08:00;izmisljena;vodostaj;2026-09-06 08:00;0;112;112;112;lanac-1;ne;112\n" +
		"2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;116\n" +
		"2026-09-06 08:00;izmisljena;vodostaj;2026-09-08 08:00;48;125;;;lanac-1;ne;\n"
	// Vrh 300 cm, najviša najava 296 → promašaj −4; postojanost 280 → 20.
	valovi := "\ufeffvrsta;val;letva;doseg_h;izmjereno;prognoza;vrh_prognoze;postojanost\n" +
		"vrh;Rijeka-2020-01-01;izmisljena;24;300;290;296;280\n"
	for ime, sadrzaj := range map[string]string{
		"izdanja_2026-09-01_2026-09-30.csv": izdanja, "hindcast_valovi_sazetak.csv": valovi, "mjere.R": string(webassets.MjereR),
	} {
		if err := os.WriteFile(filepath.Join(dir, ime), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	izlaz, err := exec.Command(rscript, filepath.Join(dir, "mjere.R"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("Rscript: %v\n%s", err, izlaz)
	}
	sazeto := strings.Join(strings.Fields(string(izlaz)), " ")
	for _, ocekivano := range []string{
		"vodostaj lanac-1 24 2 1 3.2 8.9 65",
		"pokrivenost_posto interval_score 50 12.3",
		"Rijeka 24 1 -4 4 4 20",
	} {
		if !strings.Contains(sazeto, ocekivano) {
			t.Errorf("u izlazu nema %q:\n%s", ocekivano, izlaz)
		}
	}
}

// s Gostom ili djelatnikom u kontekstu zahtjeva
func zahtjevKao(r *http.Request, uloga models.Role) *http.Request {
	p := &models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: uloga, IsActive: true}}}}
	return r.WithContext(context.WithValue(r.Context(), contextKeyPerms, p))
}

// Opis modela (PDF iz mape podataka) Gost ne vidi na popisu i ne može ga
// preuzeti; svi ostali prijavljeni ga vide i preuzmu. Ime izvan uzorka se
// ne poslužuje.
func TestOpisModelaNijeZaGosta(t *testing.T) {
	dir := t.TempDir()
	pdf := []byte("%PDF-1.4 izmisljeno")
	for ime, sadrzaj := range map[string][]byte{
		"opis-modela-2026.pdf": pdf, "opis_modela.pdf": pdf, "hindcast_2025.csv": []byte("a;b\n"),
	} {
		if err := os.WriteFile(filepath.Join(dir, ime), sadrzaj, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// mapa s imenom kao datoteka provjere ne ide na popis
	if err := os.Mkdir(filepath.Join(dir, "hindcast_mapa.csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := &PrognozeHandler{}
	h.SetPodaciDir(func() string { return dir })
	if iz := h.izvozi(false); len(iz) != 4 {
		t.Errorf("popis: očekivano izdanja.csv, mjere.R, opis modela i jedna provjera, a ima %+v", iz)
	}

	imaOpis := func(iz []IzvozDatoteka) bool {
		for _, d := range iz {
			if d.Naziv == "opis-modela-2026.pdf" {
				return d.URL == "/prognoze/podaci/opis-modela-2026.pdf" &&
					strings.HasPrefix(d.Opis, "Opis modela za stručnjake (PDF): kako model radi, gdje griješi i otvorena pitanja (zapisano ")
			}
		}
		return false
	}
	if imaOpis(h.izvozi(true)) {
		t.Error("Gost vidi opis modela na popisu")
	}
	if !imaOpis(h.izvozi(false)) {
		t.Errorf("djelatnik ne vidi opis modela: %+v", h.izvozi(false))
	}

	posluzi := func(ime string, uloga models.Role) *httptest.ResponseRecorder {
		req := zahtjevKao(httptest.NewRequest("GET", "/prognoze/podaci/x", nil), uloga)
		req.SetPathValue("ime", ime)
		rec := httptest.NewRecorder()
		h.PosluziPodatke(rec, req)
		return rec
	}
	if rec := posluzi("opis-modela-2026.pdf", models.RoleGuest); rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), "Ovaj dokument je samo za djelatnike.") {
		t.Errorf("Gost: %d %q", rec.Code, rec.Body.String())
	}
	if rec := posluzi("hindcast_2025.csv", models.RoleGuest); rec.Code != http.StatusOK {
		t.Errorf("Gost ne dobiva provjeru unatrag: %d", rec.Code)
	}
	rec := posluzi("opis-modela-2026.pdf", models.RoleViewer)
	if rec.Code != http.StatusOK || rec.Body.String() != string(pdf) || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("djelatnik: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	for _, ime := range []string{"opis_modela.pdf", "../opis-modela-2026.pdf", "opis-modela-2026.pdf.exe", "opis-modela-nema.pdf"} {
		if rec := posluzi(ime, models.RoleViewer); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, očekivano 404", ime, rec.Code)
		}
	}
}

// Gost je račun kojem su sve važeće dužnosti Gost; tko uz Gosta ima i drugu
// dužnost, globalni administrator i račun bez dužnosti nisu gosti. Bez
// podataka o pravima račun se smatra gostom.
func TestSamoGost(t *testing.T) {
	gost := models.Duty{Role: models.RoleGuest, IsActive: true}
	for ime, slucaj := range map[string]struct {
		p    *models.UserPermissions
		gost bool
	}{
		"samo gost":      {&models.UserPermissions{User: models.User{Duties: []models.Duty{gost}}}, true},
		"gost i druga":   {&models.UserPermissions{User: models.User{Duties: []models.Duty{gost, {Role: models.RoleViewer, IsActive: true}}}}, false},
		"globalni admin": {&models.UserPermissions{IsGlobalAdmin: true, User: models.User{Duties: []models.Duty{gost}}}, false},
		"bez dužnosti":   {&models.UserPermissions{}, false},
		"istekao gost":   {&models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: models.RoleGuest}}}}, false},
		"bez prava":      {nil, true},
	} {
		if g := samoGost(slucaj.p, time.Now()); g != slucaj.gost {
			t.Errorf("%s: %v, očekivano %v", ime, g, slucaj.gost)
		}
	}
}

// Bez mape podataka, ili kad se mapa ne da pročitati, popis nema datoteka
// iz nje; opis datoteke provjere ovisi o imenu.
func TestDatotekeIzMape(t *testing.T) {
	if d := datotekeIzMape("", false); d != nil {
		t.Errorf("bez mape: %+v", d)
	}
	if d := datotekeIzMape(filepath.Join(t.TempDir(), "nema"), false); d != nil {
		t.Errorf("mapa koje nema: %+v", d)
	}
	for ime, pocetak := range map[string]string{
		"hindcast_valovi_nizovi.zip":  "provjera na poplavnim valovima: za svaki val",
		"hindcast_valovi_sazetak.csv": "provjera na poplavnim valovima, sažetak",
		"hindcast_2025.csv":           "provjera unatrag:",
	} {
		if o := opisProvjere(ime); !strings.HasPrefix(o, pocetak) {
			t.Errorf("%s: %q", ime, o)
		}
	}
}
