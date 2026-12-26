package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"

	"github.com/google/uuid"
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
	(&PrognozeHandler{}).PosluziMjereR(rec, zahtjevKao(httptest.NewRequest("GET", "/prognoze/mjere.R", nil), preglednik))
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

// Razina intervala u skripti prati udio u rasponu koji program cilja.
func TestMjereRAlfaPratiRaspon(t *testing.T) {
	m := regexp.MustCompile(`(?m)^alfa <- ([0-9.]+)$`).FindSubmatch(webassets.MjereR)
	if m == nil {
		t.Fatal("u mjere.R nema retka alfa <- …")
	}
	alfa, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(alfa-(1-prognoza.UdioURasponu)) > 1e-9 {
		t.Errorf("alfa u mjere.R je %v, a program cilja %v u rasponu", alfa, prognoza.UdioURasponu)
	}
}

// izvozIzdanja je izdanja.csv kakav program šalje, izvezen u izvezeno (UTC):
// zaglavlje i redci, svaki do stupca razlog uključivo.
func izvozIzdanja(t *testing.T, izvezeno string, redci ...string) string {
	t.Helper()
	out := zaglavljeIzdanja(t) + "\n"
	for _, r := range redci {
		out += r + ";" + izvezeno + "\n"
	}
	return out
}

// upisiDatoteke upisuje datoteke u mapu dir, uz skriptu mjere.R.
func upisiDatoteke(t *testing.T, dir string, datoteke map[string]string) {
	t.Helper()
	datoteke["mjere.R"] = string(webassets.MjereR)
	for ime, sadrzaj := range datoteke {
		if err := os.WriteFile(filepath.Join(dir, ime), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Skripta se izvrši na izmišljenom izdanja.csv i sažetku valova i ispiše
// mjere izračunate na ruke. Treba Rscript (trebaRscript).
func TestMjereRRacunaNaIzmisljenimPodacima(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	// Pogreške na 24 h: −2 i +4 → pristranost 1, RMSE √10 = 3,2. Postojanost
	// (voda u satu izdanja) griješi −12 i −4 → RMSE √80 = 8,9, vještina 65 %.
	// Prva vrijednost je u rasponu, druga 1 cm ispod → pokrivenost 50 %,
	// interval score (12 + 6 + 1/0,15) / 2 = 12,3.
	novije := "2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;116;"
	redci := []string{
		"2026-09-05 08:00;izmisljena;vodostaj;2026-09-05 08:00;0;100;100;100;lanac-1;ne;100;",
		"2026-09-05 08:00;izmisljena;vodostaj;2026-09-06 08:00;24;110;104;116;lanac-1;ne;112;",
		"2026-09-06 08:00;izmisljena;vodostaj;2026-09-06 08:00;0;112;112;112;lanac-1;ne;112;", novije,
		"2026-09-06 08:00;izmisljena;vodostaj;2026-09-08 08:00;48;125;;;lanac-1;ne;;",
		"2026-09-09 08:00;izmisljena;vodostaj;2026-09-09 08:00;0;125;125;125;lanac-1;ne;125;",
	}
	uz := func(staro, novo string) []string {
		out := slices.Clone(redci)
		out[3] = strings.Replace(novije, staro, novo, 1)
		return out
	}
	// Vrh 300 cm, najviša najava 296 → promašaj −4; postojanost 280 → 20.
	valovi := "\ufeffvrsta;val;letva;doseg_h;izmjereno;prognoza;vrh_prognoze;postojanost\n" +
		"vrh;Rijeka-2020-01-01;izmisljena;24;300;290;296;280\n"
	// Četiri preuzimanja izdanja koja se preklapaju; za svaki sat odlučuje
	// najnoviji izvoz (10. 9.), s izmjerenih 116 cm u 8 h 7. 9.
	//   - Starije je izvezeno 8. 9., a ime mu ide iza ostalih. U njemu je
	//     7. 9. izmjereno 118, poslije ispravljeno. U 8 h 8. 9. ima
	//     izmjerenih 119 uz izdanje od 5. 9., a najnoviji izvoz taj sat ima
	//     prazan (kvar označen poslije), pa ni doseg 72 h ne smije ući.
	//   - Kopija je izvezena 9. 9., a ime joj ide ispred najnovijeg. U njoj je
	//     7. 9. izmjereno 114.
	//   - Zadnja je izvezena 9. 9. u podne, a ime joj ide iza najnovijeg. U
	//     njoj je 7. 9. izmjereno 112.
	datoteke := map[string]string{
		"izdanja_2026-09-01_2026-09-30.csv": izvozIzdanja(t, "2026-09-10 08:00", redci...),
		"hindcast_valovi_sazetak.csv":       valovi,
		// isti sažetak preuzet dvaput broji se jednom
		"hindcast_valovi_sazetak (1).csv": valovi,
		"izdanja_2026-09-05_2026-09-10.csv": izvozIzdanja(t, "2026-09-08 09:00",
			"2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;118;",
			"2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 14:00;30;121;117;125;lanac-1;ne;117;",
			"2026-09-05 08:00;izmisljena;vodostaj;2026-09-08 08:00;72;130;120;140;lanac-1;ne;119;"),
		"izdanja_2026-08-01_kopija.csv": izvozIzdanja(t, "2026-09-09 08:00", uz(";116;", ";114;")...),
		"izdanja_2026-09-01_zadnja.csv": izvozIzdanja(t, "2026-09-09 12:00", uz(";116;", ";112;")...),
	}
	upisiDatoteke(t, dir, datoteke)
	izlaz := pokreniMjereR(t, rscript, dir)
	sazeto := strings.Join(strings.Fields(string(izlaz)), " ")
	for _, ocekivano := range []string{
		"vodostaj lanac-1 24 2 1 3.2 2 8.9 65 50 12.3",
		"Rijeka 24 1 -4 4 4 1 20",
		"Nije nađeno: provjera unatrag, nizovi valova",
		"Čitam izdanja_2026-09-05_2026-09-10.csv (3 retka)",
		"Preskačem hindcast_valovi_sazetak.csv: ista je kao hindcast_valovi_sazetak (1).csv.",
		// 7. 9. i 8. 9. u 8 h imaju sva četiri, 5., 6. i 9. 9. tri; razlikuju se 7. i 8. 9.
		"Sati koje ima više izvoza: 5; u 2 se razlikuju, a odlučio je najnoviji izvoz.",
	} {
		if !strings.Contains(sazeto, ocekivano) {
			t.Errorf("u izlazu nema %q:\n%s", ocekivano, izlaz)
		}
	}
	for _, krivo := range []string{"lanac-1 72", "Upozorenje", "Bez vremena izvoza"} {
		if strings.Contains(sazeto, krivo) {
			t.Errorf("u izlazu je %q:\n%s", krivo, izlaz)
		}
	}
}

// Mjesečna preuzimanja preuzeta obrnutim redom. Prosinac je izvezen 9. 12.,
// dok kvar od 3. 12. u 8 h još nije bio označen (999 cm do kraja repa), a
// studeni 15. 12., kad su ti sati već prazni, iako poslije njih studeni
// nema mjerenja. Najnoviji izvoz odlučuje, pa 999 ne ulazi ni u jedan doseg
// ni u postojanost. Sat 1. 12. u 8 h u prosincu je bio prazan, a studeni ga
// ima, pa se ne gubi. Treći izvoz, od 20. 12., letvu ima uz razlog, a drugu
// letvu bez ijednog izmjerenog sata: ni za jednu ne odlučuje. Sat 7. 12. u
// 8 h prazan je u oba izvoza, pa je isti; sat 9. 12. u 8 h je dvaput samo u
// prosincu i ne broji se kao sat više izvoza.
func TestMjereRNajnovijiIzvozOdlucuje(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	upisiDatoteke(t, dir, map[string]string{
		"izdanja_2026-12.csv": izvozIzdanja(t, "2026-12-09 10:00",
			"2026-12-01 08:00;izmisljena;vodostaj;2026-12-01 08:00;0;100;100;100;lanac-1;ne;;",
			"2026-12-01 08:00;izmisljena;vodostaj;2026-12-02 08:00;24;108;102;114;lanac-1;ne;106;",
			"2026-12-01 08:00;izmisljena;vodostaj;2026-12-03 08:00;48;110;100;120;lanac-1;ne;999;",
			"2026-12-03 08:00;izmisljena;vodostaj;2026-12-03 08:00;0;999;999;999;lanac-1;ne;999;",
			"2026-12-03 08:00;izmisljena;vodostaj;2026-12-04 08:00;24;114;108;120;lanac-1;ne;999;",
			"2026-12-05 08:00;izmisljena;vodostaj;2026-12-06 08:00;24;118;112;124;lanac-1;ne;117;",
			"2026-12-05 08:00;izmisljena;vodostaj;2026-12-07 08:00;48;119;109;129;lanac-1;ne;;",
			"2026-12-08 08:00;izmisljena;vodostaj;2026-12-09 08:00;24;120;114;126;lanac-1;ne;121;",
			"2026-12-09 08:00;izmisljena;vodostaj;2026-12-09 08:00;0;121;121;121;lanac-1;ne;121;",
			"2026-12-10 08:00;druga;protok;2026-12-11 08:00;24;82;76;88;lanac-1;ne;83;"),
		"izdanja_2026-11.csv": izvozIzdanja(t, "2026-12-15 10:00",
			"2026-11-30 08:00;izmisljena;vodostaj;2026-11-30 08:00;0;95;95;95;lanac-1;ne;95;",
			"2026-11-30 08:00;izmisljena;vodostaj;2026-12-01 08:00;24;98;92;104;lanac-1;ne;100;",
			"2026-11-30 08:00;izmisljena;vodostaj;2026-12-02 08:00;48;104;94;114;lanac-1;ne;106;",
			"2026-11-30 08:00;izmisljena;vodostaj;2026-12-03 08:00;72;111;101;121;lanac-1;ne;;",
			"2026-11-30 08:00;izmisljena;vodostaj;2026-12-04 08:00;96;112;102;122;lanac-1;ne;;",
			"2026-12-03 08:00;izmisljena;vodostaj;2026-12-07 08:00;96;119;109;129;lanac-1;ne;;"),
		"izdanja_2026-12-kratko.csv": izvozIzdanja(t, "2026-12-20 10:00",
			"2026-12-01 08:00;izmisljena;vodostaj;2026-12-02 08:00;24;108;102;114;lanac-1;ne;;"+RazlogBezProvjere,
			"2026-12-10 08:00;druga;protok;2026-12-11 08:00;24;82;76;88;lanac-1;ne;;"),
	})
	izlaz := strings.Join(strings.Fields(pokreniMjereR(t, rscript, dir)), " ")
	// 24 h: 108 − 106, 118 − 117, 120 − 121 i 98 − 100 → pristranost 0, RMSE
	// √2,5 = 1,6. Postojanost za izdanja od 1. 12. (100 iz studenog) i 30. 11.
	// (95) griješi −6 i −5 → RMSE √30,5 = 5,5; prognoza na tim dvama 2 →
	// vještina 64 %. 48 h: samo 104 − 106 iz studenog, postojanost 95 − 106.
	// Protok druge letve: 82 − 83 iz prosinca.
	for _, ocekivano := range []string{
		"vodostaj lanac-1 24 4 0 1.6 2 5.5 64 100 12",
		"vodostaj lanac-1 48 1 -2 2.0 1 11.0 82 100 20",
		"protok lanac-1 24 1 -1 1.0 0 NA NA 100 12",
		"U izdanja_2026-12-kratko.csv letva izmisljena nema izmjerenog: " + RazlogBezProvjere + ".",
		"Sati koje ima više izvoza: 5; u 3 se razlikuju, a odlučio je najnoviji izvoz.",
	} {
		if !strings.Contains(izlaz, ocekivano) {
			t.Errorf("u izlazu nema %q:\n%s", ocekivano, izlaz)
		}
	}
	for _, krivo := range []string{"lanac-1 72", "lanac-1 96", "Upozorenje"} {
		if strings.Contains(izlaz, krivo) {
			t.Errorf("u izlazu je %q:\n%s", krivo, izlaz)
		}
	}
}

// Dva preuzimanja s istim vremenom izvoza kažu različito za isti sat:
// skripta ne zna koje je novije i kaže to. Druga dva s istim vremenom za
// iste sate kažu isto, pa za njih upozorenja nema.
func TestMjereRUpozoravaKadSeNeZnaKojeJeNovije(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	redak := "2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;"
	drugi := "2026-09-06 08:00;izmisljena;vodostaj;2026-09-08 08:00;48;125;115;135;lanac-1;ne;"
	upisiDatoteke(t, dir, map[string]string{
		"izdanja_a.csv": izvozIzdanja(t, "2026-09-10 08:00", redak+"116;"),
		"izdanja_b.csv": izvozIzdanja(t, "2026-09-10 08:00", redak+"118;"),
		"izdanja_c.csv": izvozIzdanja(t, "2026-09-11 08:00", drugi+";"),
		"izdanja_d.csv": izvozIzdanja(t, "2026-09-11 08:00", drugi+";",
			"2026-09-07 08:00;izmisljena;vodostaj;2026-09-08 08:00;24;124;118;130;lanac-1;ne;;"),
	})
	izlaz := strings.Join(strings.Fields(pokreniMjereR(t, rscript, dir)), " ")
	if !strings.Contains(izlaz, "Upozorenje: izdanja_a.csv, izdanja_b.csv imaju isto vrijeme izvoza, a za 1 sat kažu različito. Uzimam izdanja_a.csv.") ||
		strings.Count(izlaz, "Upozorenje") != 1 {
		t.Errorf("upozorenja:\n%s", izlaz)
	}
}

// Izvoz u kojem nijedna letva nema izmjerenog: skripta kaže zašto nema mjera.
// Datoteka iz starijeg programa nema vremena izvoza ni razloga.
func TestMjereRBezIzmjerenog(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	staro := "\ufeffizdano_utc;letva;velicina;ciljni_utc;doseg_h;prognoza;dolje;gore;model;iz_krivulje;izmjereno\n" +
		"2026-09-06 08:00;druga;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;\n"
	upisiDatoteke(t, dir, map[string]string{
		"izdanja_novo.csv": izvozIzdanja(t, "2026-09-10 08:00",
			"2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;120;117;123;lanac-1;ne;;"+RazlogBezProvjere),
		"izdanja_staro.csv": staro,
	})
	izlaz := strings.Join(strings.Fields(pokreniMjereR(t, rscript, dir)), " ")
	for _, ocekivano := range []string{
		"U izdanjima nema nijednog izmjerenog sata",
		"U izdanja_novo.csv letva izmisljena nema izmjerenog: " + RazlogBezProvjere + ".",
		"Bez vremena izvoza (preuzeto starijim programom): izdanja_staro.csv.",
	} {
		if !strings.Contains(izlaz, ocekivano) {
			t.Errorf("u izlazu nema %q:\n%s", ocekivano, izlaz)
		}
	}
}

// Kad voda ostane točno kakva je bila u satu izdanja, postojanost nema
// pogreške i s njom se nema što usporediti: vještina je NA, a ne −Inf.
func TestMjereRVjestinaBezPogreskePostojanosti(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	upisiDatoteke(t, dir, map[string]string{
		"izdanja.csv": izvozIzdanja(t, "2026-09-10 08:00",
			"2026-09-06 08:00;izmisljena;vodostaj;2026-09-06 08:00;0;100;100;100;lanac-1;ne;100;",
			"2026-09-06 08:00;izmisljena;vodostaj;2026-09-07 08:00;24;102;96;108;lanac-1;ne;100;"),
	})
	izlaz := strings.Join(strings.Fields(pokreniMjereR(t, rscript, dir)), " ")
	if !strings.Contains(izlaz, "vodostaj lanac-1 24 1 2 2 1 0 NA 100 12") {
		t.Errorf("vještina uz postojanost bez pogreške:\n%s", izlaz)
	}
}

// pokreniMjereR izvrši mjere.R iz mape dir nad CSV-ovima u njoj.
func pokreniMjereR(t *testing.T, rscript, dir string) string {
	t.Helper()
	// Široki ispis, da tablica stane u jedan redak kao u RStudiju na širokom zaslonu.
	skripta := strings.ReplaceAll(filepath.Join(dir, "mjere.R"), `'`, `\'`)
	izlaz, err := exec.Command(rscript, "--vanilla", "-e", "options(width = 500); source('"+skripta+"')", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("Rscript: %v\n%s", err, izlaz)
	}
	return string(izlaz)
}

// trebaRscript daje put do Rscripta. Bez njega test se preskače, osim u
// CI-u, gdje je R postavljen i test mora proći.
func trebaRscript(t *testing.T) string {
	t.Helper()
	rscript, err := exec.LookPath("Rscript")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatal("u CI-u nema Rscripta, a testovi skripte mjere.R ga trebaju")
		}
		t.Skip("nema Rscripta")
	}
	return rscript
}

// zahtjevKao stavi u kontekst zahtjeva račun sa zadanim dužnostima
func zahtjevKao(r *http.Request, duznosti ...models.Duty) *http.Request {
	p := &models.UserPermissions{User: models.User{Duties: duznosti}}
	return r.WithContext(context.WithValue(r.Context(), contextKeyPerms, p))
}

// Na stranici „O prognozi” R skriptu i opis modela vide samo djelatnici, a
// Gostu ih adresa ne da, po Odlukama od 19. 12. 2026. Podaci su za sve.
func TestRSkriptaIOpisModelaSamoZaDjelatnike(t *testing.T) {
	dir := t.TempDir()
	for _, ime := range []string{"opis-modela.pdf", "hindcast_2023-2025.csv"} {
		if err := os.WriteFile(filepath.Join(dir, ime), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := &PrognozeHandler{}
	h.SetPodaciDir(func() string { return dir })
	izvodjac := models.Duty{Role: models.RoleContractorAreaLeader, IsActive: true}
	for ime, sl := range map[string]struct {
		duznosti  []models.Duty
		djelatnik bool
	}{
		"Gost": {[]models.Duty{gostDuznost}, false}, "Gost s isteklom dužnošću": {[]models.Duty{istekaoGost}, false},
		"bez dužnosti": {nil, false}, "preglednik": {[]models.Duty{preglednik}, true},
		"rukovoditelj izvođača": {[]models.Duty{izvodjac}, true},
	} {
		m := h.metoda(zahtjevKao(httptest.NewRequest("GET", "/prognoze/metoda", nil), sl.duznosti...))
		var nazivi []string
		for _, d := range m.Izvozi {
			nazivi = append(nazivi, d.Naziv)
		}
		if slices.Contains(nazivi, "mjere.R") != sl.djelatnik || slices.Contains(nazivi, "opis-modela.pdf") != sl.djelatnik ||
			!slices.Contains(nazivi, "izdanja.csv") || !slices.Contains(nazivi, "hindcast_2023-2025.csv") {
			t.Errorf("%s: na popisu %v", ime, nazivi)
		}
		rec := httptest.NewRecorder()
		h.PosluziMjereR(rec, zahtjevKao(httptest.NewRequest("GET", "/prognoze/mjere.R", nil), sl.duznosti...))
		if ocekivano := map[bool]int{true: http.StatusOK, false: http.StatusForbidden}[sl.djelatnik]; rec.Code != ocekivano {
			t.Errorf("%s: mjere.R %d, očekivano %d", ime, rec.Code, ocekivano)
		}
		if !sl.djelatnik && !strings.Contains(rec.Body.String(), samoZaDjelatnike) {
			t.Errorf("%s: poruka %.60q", ime, rec.Body.String())
		}
	}
}

// dužnosti za testove opisa modela
var (
	prosla       = time.Now().Add(-24 * time.Hour)
	gostDuznost  = models.Duty{Role: models.RoleGuest, IsActive: true}
	istekaoGost  = models.Duty{Role: models.RoleGuest, IsActive: true, ExpiresAt: &prosla}
	preglednik   = models.Duty{Role: models.RoleViewer, IsActive: true}
	istekaoDrugi = models.Duty{Role: models.RoleViewer, IsActive: true, ExpiresAt: &prosla}
)

// Opis modela (PDF iz mape podataka) vidi i preuzima samo djelatnik. Gost,
// Gost kojem je dužnost istekla i račun bez važeće dužnosti ga ne vide na
// popisu i dobiju 403. Ime izvan uzorka se ne poslužuje.
func TestOpisModelaSamoZaDjelatnike(t *testing.T) {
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
	if iz := h.izvozi(true); len(iz) != 4 {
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
	posluzi := func(ime string, duznosti ...models.Duty) *httptest.ResponseRecorder {
		req := zahtjevKao(httptest.NewRequest("GET", "/prognoze/podaci/x", nil), duznosti...)
		req.SetPathValue("ime", ime)
		rec := httptest.NewRecorder()
		h.PosluziPodatke(rec, req)
		return rec
	}
	for ime, duznosti := range map[string][]models.Duty{
		"Gost": {gostDuznost}, "Gost s isteklom dužnošću": {istekaoGost}, "bez važeće dužnosti": {istekaoDrugi}, "bez dužnosti": nil,
	} {
		if imaOpis(h.izvozi(vidiOpisModelaZahtjev(zahtjevKao(httptest.NewRequest("GET", "/", nil), duznosti...)))) {
			t.Errorf("%s vidi opis modela na popisu", ime)
		}
		if rec := posluzi("opis-modela-2026.pdf", duznosti...); rec.Code != http.StatusForbidden ||
			!strings.Contains(rec.Body.String(), "Ovaj dokument je samo za djelatnike.") {
			t.Errorf("%s: %d %q", ime, rec.Code, rec.Body.String())
		}
		if rec := posluzi("hindcast_2025.csv", duznosti...); rec.Code != http.StatusOK {
			t.Errorf("%s ne dobiva provjeru unatrag: %d", ime, rec.Code)
		}
	}
	if !imaOpis(h.izvozi(true)) {
		t.Errorf("djelatnik ne vidi opis modela: %+v", h.izvozi(true))
	}
	rec := posluzi("opis-modela-2026.pdf", preglednik)
	if rec.Code != http.StatusOK || rec.Body.String() != string(pdf) || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("djelatnik: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	for _, ime := range []string{"opis_modela.pdf", "../opis-modela-2026.pdf", "opis-modela-2026.pdf.exe", "opis-modela-nema.pdf"} {
		if rec := posluzi(ime, preglednik); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, očekivano 404", ime, rec.Code)
		}
	}
}

// Djelatnik je globalni administrator ili račun s barem jednom važećom
// dužnošću koja nije Gost (i analitičar); samo on vidi opis modela.
func TestVidiOpisModela(t *testing.T) {
	for ime, slucaj := range map[string]struct {
		p    *models.UserPermissions
		vidi bool
	}{
		"samo gost":             {&models.UserPermissions{User: models.User{Duties: []models.Duty{gostDuznost}}}, false},
		"gost i druga":          {&models.UserPermissions{User: models.User{Duties: []models.Duty{gostDuznost, preglednik}}}, true},
		"globalni admin":        {&models.UserPermissions{IsGlobalAdmin: true, User: models.User{Duties: []models.Duty{gostDuznost}}}, true},
		"bez dužnosti":          {&models.UserPermissions{}, false},
		"istekao gost":          {&models.UserPermissions{User: models.User{Duties: []models.Duty{istekaoGost}}}, false},
		"neaktivna dužnost":     {&models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: models.RoleViewer}}}}, false},
		"prazna uloga":          {&models.UserPermissions{User: models.User{Duties: []models.Duty{{IsActive: true}}}}, false},
		"nepoznata uloga":       {&models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: "NEPOZNATA", IsActive: true}}}}, false},
		"rukovoditelj izvođača": {&models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: models.RoleContractorAreaLeader, IsActive: true}}}}, true},
		"analitičar":            {&models.UserPermissions{User: models.User{Duties: []models.Duty{{Role: models.RoleAnalyst, IsActive: true}}}}, true},
		"istekla druga":         {&models.UserPermissions{User: models.User{Duties: []models.Duty{istekaoDrugi}}}, false},
		"bez prava":             {nil, false},
	} {
		if v := vidiOpisModela(slucaj.p, time.Now()); v != slucaj.vidi {
			t.Errorf("%s: %v, očekivano %v", ime, v, slucaj.vidi)
		}
	}
}

// Bez mape podataka, ili kad se mapa ne da pročitati, popis nema datoteka
// iz nje; opis datoteke provjere ovisi o imenu.
func TestDatotekeIzMape(t *testing.T) {
	if d := datotekeIzMape("", true); d != nil {
		t.Errorf("bez mape: %+v", d)
	}
	if d := datotekeIzMape(filepath.Join(t.TempDir(), "nema"), true); d != nil {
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

// upisiSat upisuje automatsko očitanje Srednje s vodostajem cm, protokom q
// i kvalitetom.
func upisiSat(r *rijekaSKvarom, kad time.Time, cm int, q float64, kvaliteta string) {
	r.t.Helper()
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
		MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q, Quality: kvaliteta, Source: models.ReadingSourceImport}); err != nil {
		r.t.Fatal(err)
	}
}

// izvozSrednje izveze izdanja.csv s izdanjem Srednje u satu izdano, za
// vodostaj i protok i dosege od 1 do 8 h, i vraća izmjereno po veličini i
// dosegu.
func izvozSrednje(t *testing.T, r *rijekaSKvarom, izdano time.Time) map[string]map[string]string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "p.db")
	pdb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	var izdane []prognoza.Izdana
	for _, velicina := range []string{"vodostaj", "protok"} {
		for h := 1; h <= 8; h++ {
			izdane = append(izdane, prognoza.Izdana{Letva: "srednja", Velicina: velicina, Izdano: izdano.Unix() / 3600,
				Ciljni: izdano.Unix()/3600 + int64(h), Vrijednost: 121, Dolje: 115, Gore: 127, Model: "lanac-1"})
		}
	}
	if err := prognoza.SpremiIzdane(pdb, izdane); err != nil {
		t.Fatal(err)
	}
	pdb.Close()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r.h.citac = func() *CitacPrognoza { return c }
	r.h.stations = service.NewStationService(repository.NewStationRepository(r.baza, ledger.New(r.baza, "test")), nil, service.NewSSEBroker())
	w := httptest.NewRecorder()
	dan := func(t time.Time) string { return t.In(models.Zagreb).Format("2006-01-02") }
	r.h.IzvoziIzdanja(w, httptest.NewRequest("GET", "/prognoze/izdanja.csv?od="+dan(izdano.Add(-24*time.Hour))+
		"&do="+dan(izdano.Add(24*time.Hour)), nil))
	// izmjereno po veličini i dosegu, a pod „razlog” razlog po veličini i dosegu
	izmjereno := map[string]map[string]string{"vodostaj": {}, "protok": {}, "razlog": {}}
	retci := strings.Split(strings.TrimSpace(w.Body.String()), "\n")[1:]
	for _, redak := range retci {
		polja := strings.Split(redak, ";")
		izmjereno[polja[2]][polja[4]] = polja[10]
		izmjereno["razlog"][polja[2]+" "+polja[4]] = polja[11]
	}
	if len(retci) != 16 {
		t.Fatalf("očekivano 16 redaka, izvoz:\n%s", w.Body.String())
	}
	return izmjereno
}

// provjeriIzmjereno javlja svaki doseg veličine čije izmjereno nije
// očekivano (prazno za sat u kvaru).
func provjeriIzmjereno(t *testing.T, izmjereno map[string]map[string]string, velicina, ocekivano string, dosezi ...string) {
	t.Helper()
	for _, doseg := range dosezi {
		if v := izmjereno[velicina][doseg]; v != ocekivano {
			t.Errorf("%s %s h nakon izdanja: izmjereno %q, očekivano %q", velicina, doseg, v, ocekivano)
		}
	}
}

// Srednjoj je operater ručno označio kvar mjernog uređaja od trećeg do
// petog sata nakon izdanja. Sedmi sat je noćna arhiva izdvojila u niz
// kvarova vodostaja, a šesti u niz kvarova protoka (popis kvarova
// programa). Očitanje u drugom satu je označeno kao sumnjivo, a ispravno u
// 20 minuta poslije ne stoji umjesto njega; ono u osmom je rekonstruirano. Uređaj je javljao uvjerljivih
// 118 cm, pa nijedan sat ne izbacuje pravilo skoka. U izdanja.csv je u tim
// satima izmjereno prazno; kvar samo protoka ostavlja vodostaj, a kvar
// vodostaja odnosi i protok.
func TestIzvozIzdanjaBezSatiUKvaru(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	for kad := sat(-24); !kad.After(sat(10)); kad = kad.Add(time.Hour) {
		cm, kvaliteta := 120, ""
		if !kad.Before(sat(3)) && !kad.After(sat(5)) {
			cm = 118
		}
		switch {
		case kad.Equal(sat(2)):
			kvaliteta = models.QualityUncertain
		case kad.Equal(sat(8)):
			kvaliteta = models.QualityReconstructed
		}
		upisiSat(r, kad, cm, 50, kvaliteta)
	}
	upisiSat(r, sat(2).Add(20*time.Minute), 120, 50, "")
	r.satno("gornja", sat(-24), sat(10), mirno(60))
	oznake := repository.NewKvarUredjajaRepository(r.baza, ledger.New(r.baza, "test"))
	k := models.KvarUredjaja{Letva: "srednja", Od: sat(3), Oznacio: "Ana Anić"}
	if err := oznake.Oznaci(ctx, &k, sat(3)); err != nil {
		t.Fatal(err)
	}
	if _, err := oznake.Zatvori(ctx, k.ID, "Ana Anić", "aanic", sat(5)); err != nil {
		t.Fatal(err)
	}
	arh := arhivaBrojki(t, []nizBrojki{
		{letva: "srednja", izvor: arhiva.Kvarni("hv-uzivo"), velicina: "vodostaj", vrsta: "satni"},
		{letva: "srednja", izvor: arhiva.Kvarni("hv-uzivo"), velicina: "protok", vrsta: "satni"},
	}, fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 118), (2, %d, 50)`, sat(7).Unix(), sat(6).Unix()))
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })

	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "2", "3", "4", "5", "7", "8")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "1", "6")
	provjeriIzmjereno(t, izmjereno, "razlog", "", "vodostaj 3", "protok 6")
	provjeriIzmjereno(t, izmjereno, "protok", "", "2", "3", "4", "5", "6", "7", "8")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "1")
}

// Srednjoj mjerni uređaj od deset sati prije izdanja do petog sata poslije
// javlja 1400 cm, a nijedna susjedna letva kvar ne potvrđuje. Lanac ta
// očitanja uzima, ali u mjere točnosti ne smiju: izmjereno je prazno.
func TestIzvozIzdanjaBezKvaraKojiSusjedNePotvrdjuje(t *testing.T) {
	izmisljeniSusjedi(t)
	r := novaRijekaSKvarom(t)
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	r.satno("srednja", sat(-71), sat(10), uKvaru(sat(-10), sat(5)))
	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "1", "2", "3", "4", "5")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "6", "7", "8")
}

// Izdanje je od prije sto dana, pa su javna očitanja Srednje oko njega već
// obrisana iz baze i stoje samo u arhivi (120 cm). U bazi je ostalo jedno, u
// četvrtom satu: lažni skok na 900 cm, kojeg arhiva nema. Sito ga prepoznaje
// samo uz očitanja iz arhive oko njega, pa i izmjereno u tom satu mora biti
// prazno.
func TestIzvozIzdanjaSOcitanjimaIzArhive(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-100 * 24 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	srednja := r.postaje["srednja"].ID.String()
	cm, q := 900, 50.0
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: srednja, MeasuredAt: sat(4), LevelCm: &cm, FlowM3s: &q,
		Source: models.ReadingSourceImport, Origin: "hv-javno"}); err != nil {
		t.Fatal(err)
	}
	var vrijednosti []string
	for h := -48; h <= 10; h++ {
		if h != 4 {
			vrijednosti = append(vrijednosti, fmt.Sprintf("(1, %d, 120), (2, %d, 50)", sat(h).Unix(), sat(h).Unix()))
		}
	}
	arh := arhivaBrojki(t, []nizBrojki{
		{letva: "srednja", izvor: "hv-uzivo", velicina: "vodostaj", vrsta: "satni"},
		{letva: "srednja", izvor: "hv-uzivo", velicina: "protok", vrsta: "satni"},
	}, `INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES `+strings.Join(vrijednosti, ", "))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	t.Cleanup(func() {
		// razdoblja zaborava pamte se u paketu; drugi testovi kreću bez njih
		if _, err := r.baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), r.baza); err != nil {
			t.Error(err)
		}
	})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: srednja, Origin: "hv-javno",
		Od: sat(-72), Do: sat(11)}); err != nil {
		t.Fatal(err)
	}
	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "4")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "1", "2", "3", "5", "6", "7", "8")
	provjeriIzmjereno(t, izmjereno, "protok", "", "4")
}

// Srednjoj je operater u četvrtom satu nakon izdanja upisao procjenu od
// 540 cm uz uređaj koji javlja 120 cm, a u šestom, kad uređaj nije javio
// ništa, procjenu i preračunato ručno s protokom. Procjena nije mjerenje:
// u četvrtom je izmjereno ono s uređaja, a u šestom ništa. Pouzdano ručno
// u sedmom satu ostaje. Izmjereni protok uz procjenu ulazi kao u lancu:
// u drugom satu, bez uređaja, ostaje, a u petom ga istisne uređaj, iako
// je ručno bliže punom satu.
func TestIzvozIzdanjaBezRucneProcjene(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	for kad := sat(-24); !kad.After(sat(10)); kad = kad.Add(time.Hour) {
		if !kad.Equal(sat(2)) && !kad.Equal(sat(5)) && !kad.Equal(sat(6)) && !kad.Equal(sat(7)) {
			upisiSat(r, kad, 120, 50, "")
		}
	}
	upisiSat(r, sat(5).Add(20*time.Minute), 120, 50, "")
	rucno := func(kad time.Time, cm *int, q *float64, kvaliteta, vrsta string) {
		if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
			LevelCm: cm, FlowM3s: q, Quality: kvaliteta, VrstaBiljeske: vrsta, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	procjena, pouzdano, protok, mjereni := 540, 121, 80.0, 75.0
	rucno(sat(2), &procjena, &mjereni, "", models.BiljeskaProcjena)
	rucno(sat(5), &procjena, &mjereni, "", models.BiljeskaProcjena)
	rucno(sat(4).Add(5*time.Minute), &procjena, nil, "", models.BiljeskaProcjena)
	rucno(sat(6), &procjena, nil, "", models.BiljeskaProcjena)
	rucno(sat(6).Add(10*time.Minute), nil, &protok, models.QualityReconstructed, "")
	rucno(sat(7), &pouzdano, nil, "", "")
	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "3", "4", "5", "8")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "2", "6")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "121", "7")
	provjeriIzmjereno(t, izmjereno, "protok", "", "6")
	provjeriIzmjereno(t, izmjereno, "protok", "75", "2")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "5")
}

// Noćna arhiva je ručno očitanje Srednje u četvrtom i preračunato u
// šestom satu nakon izdanja izdvojila u niz kvarova ručnih očitanja, a
// uređaj je u tim satima javio 120 cm deset minuta poslije punog sata.
// Ručni kvar odnosi samo ručnu vrijednost: izmjereno je ono s uređaja, a
// ne prazno (nalaz pregleda #1123). Pouzdano ručno u sedmom satu ostaje.
func TestIzvozIzdanjaRucniKvarOstavljaUredjaj(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	for kad := sat(-24); !kad.After(sat(10)); kad = kad.Add(time.Hour) {
		switch {
		case kad.Equal(sat(4)), kad.Equal(sat(6)):
			upisiSat(r, kad.Add(10*time.Minute), 120, 50, "")
		case !kad.Equal(sat(7)):
			upisiSat(r, kad, 120, 50, "")
		}
	}
	for kad, cm := range map[time.Time]int{sat(4): 125, sat(6): 126, sat(7): 121} {
		if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
			LevelCm: &cm, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	arh := arhivaBrojki(t, []nizBrojki{
		{letva: "srednja", izvor: arhiva.Kvarni("cop-rucno"), velicina: "vodostaj", vrsta: "satni"},
		{letva: "srednja", izvor: arhiva.Kvarni(arhiva.IzvorPreracunaRucnog), velicina: "vodostaj", vrsta: "satni"},
	}, fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 125), (2, %d, 126)`, sat(4).Unix(), sat(6).Unix()))
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })

	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "3", "4", "5", "6", "8")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "121", "7")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "4", "6")
}

// U drugom i petom satu nakon izdanja uređaj nije javio ništa, a operater
// je upisao procjenu vodostaja s izmjerenim protokom. Noćna arhiva je ručni
// protok iz drugog sata izdvojila u niz kvarova ručnih očitanja: on ne
// ulazi u izmjereno, a onaj iz petog ulazi kao u lancu. Brojevi su
// izmišljeni.
func TestIzvozIzdanjaRucniProtokUKvaru(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	for kad := sat(-24); !kad.After(sat(10)); kad = kad.Add(time.Hour) {
		if !kad.Equal(sat(2)) && !kad.Equal(sat(5)) {
			upisiSat(r, kad, 120, 50, "")
		}
	}
	procjena, mjereni := 540, 75.0
	for _, kad := range []time.Time{sat(2), sat(5)} {
		if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
			LevelCm: &procjena, FlowM3s: &mjereni, VrstaBiljeske: models.BiljeskaProcjena,
			Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	arh := arhivaBrojki(t, []nizBrojki{
		{letva: "srednja", izvor: arhiva.Kvarni("cop-rucno"), velicina: "protok", vrsta: "satni"},
	}, fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 75)`, sat(2).Unix()))
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })

	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "protok", "", "2")
	provjeriIzmjereno(t, izmjereno, "protok", "75", "5")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "3", "4")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "2", "5")
}

// Noćna arhiva je vrijednosti uređaja izdvojila u drugom, trećem, petom i
// sedmom satu nakon izdanja. U drugom je operater upisao vodostaj i protok
// umjesto obrisanog očitanja, u trećem uz krivo koje je ostalo u bazi, a u
// sedmom procjenu vodostaja s izmjerenim protokom. Ručno ostaje u
// izmjerenom, kao u spojenom nizu arhive. Peti sat bez ručnog je prazan, a
// u četvrtom, koji nije izdvojen, i dalje vrijedi uređaj. Šesti sat ima
// izdvojen samo protok uređaja: vodostaj ostaje, a protok je ručni.
func TestIzvozIzdanjaRucnoUzIzdvojenUredjaj(t *testing.T) {
	r := novaRijekaSKvarom(t)
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	for h := -24; h <= 10; h++ {
		if h != 2 && h != 7 {
			upisiSat(r, sat(h), 120, 50, "")
		}
	}
	rucni, procjena := 61.0, 540
	for h, cm := range map[int]int{2: 124, 3: 125, 4: 126, 6: 127, 7: procjena} {
		rd := models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: sat(h).Add(5 * time.Minute), LevelCm: &cm, FlowM3s: &rucni, Source: models.ReadingSourceManual}
		if cm == procjena {
			rd.VrstaBiljeske = models.BiljeskaProcjena
		}
		if err := r.ocitanja.Create(context.Background(), &rd); err != nil {
			t.Fatal(err)
		}
	}
	arh := arhivaBrojki(t, []nizBrojki{
		{letva: "srednja", izvor: arhiva.Kvarni("hv-uzivo"), velicina: "vodostaj", vrsta: "satni"},
		{letva: "srednja", izvor: arhiva.Kvarni("hv-uzivo"), velicina: "protok", vrsta: "satni"},
	}, fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 9), (1, %d, 9), (1, %d, 9), (1, %d, 9), (2, %d, 9)`,
		sat(2).Unix(), sat(3).Unix(), sat(5).Unix(), sat(7).Unix(), sat(6).Unix()))
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })

	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "124", "2")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "125", "3")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "1", "4", "6", "8")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "5", "7")
	provjeriIzmjereno(t, izmjereno, "protok", "61", "2", "3", "6", "7")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "1", "4", "8")
	provjeriIzmjereno(t, izmjereno, "protok", "", "5")
}

// Četvrti sat nakon izdanja nema očitanja u punom satu, nego jedno deset
// minuta prije (120 cm) i jedno deset minuta poslije (900 cm). Sito sudi
// ranije, pa i izmjereno mora biti ranije, a ne kasnije koje sito nije ni
// pogledalo.
func TestIzvozIzdanjaJednakoUdaljenaOcitanja(t *testing.T) {
	r := novaRijekaSKvarom(t)
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	for kad := izdano.Add(-24 * time.Hour); !kad.After(izdano.Add(10 * time.Hour)); kad = kad.Add(time.Hour) {
		if !kad.Equal(izdano.Add(4 * time.Hour)) {
			upisiSat(r, kad, 120, 50, "")
		}
	}
	upisiSat(r, izdano.Add(3*time.Hour+50*time.Minute), 120, 50, "")
	upisiSat(r, izdano.Add(4*time.Hour+10*time.Minute), 900, 70, "")
	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "3", "4", "5")
	provjeriIzmjereno(t, izmjereno, "protok", "50", "4")
}

// Sita spojena kao na čvoru: stranica ima sito koje ne čeka učenje letve
// (plato.BezCekanja) i dok svojstva nisu naučena vidi samo ručne oznake, a
// izvoz svoje, koje čeka. Kvar koji susjed ne potvrđuje izvoz zato ne uzima
// ni odmah nakon pokretanja.
func TestIzvozIzdanjaSaSitimaKaoNaCvoru(t *testing.T) {
	izmisljeniSusjedi(t)
	r := novaRijekaSKvarom(t)
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	r.satno("srednja", sat(-71), sat(10), uKvaru(sat(-10), sat(5)))
	p := plato.Novi(r.baza, nil, nil, nil)
	stranica := prognoza.NovoSito(r.baza, nil, plato.BezCekanja{P: p})
	izvoz := prognoza.NovoSito(r.baza, nil, p)
	r.h.SetSito(func() SitoOcitanja { return stranica })
	r.h.SetSitoIzvoza(func() SitoIzvoza { return izvoz })
	izmjereno := izvozSrednje(t, r, izdano)
	provjeriIzmjereno(t, izmjereno, "vodostaj", "", "1", "2", "3", "4", "5")
	provjeriIzmjereno(t, izmjereno, "vodostaj", "120", "6", "7", "8")
}

// Kad izvoz nema svoje sito (a stranica ima), kad prepoznavač kvarova pada
// ili kad se arhiva ne da pročitati, ne zna se koji su sati u kvaru, pa
// letva ostaje bez izmjerenog, i uz ispravna očitanja.
func TestIzvozIzdanjaBezIzmjerenogKadSeKvarNeZna(t *testing.T) {
	for ime, pokvari := range map[string]func(r *rijekaSKvarom){
		"izvoz bez svog sita": func(r *rijekaSKvarom) { r.h.SetSitoIzvoza(func() SitoIzvoza { return nil }) },
		"prepoznavač kvarova pada": func(r *rijekaSKvarom) {
			s := prognoza.NovoSito(r.baza, nil, prepoznavacKojiPada{})
			r.h.SetSitoIzvoza(func() SitoIzvoza { return s })
		},
		"zatvorena arhiva": func(r *rijekaSKvarom) {
			arh := arhivaBrojki(t, nil)
			arh.Close()
			r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
		},
	} {
		t.Run(ime, func(t *testing.T) {
			r := novaRijekaSKvarom(t)
			izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
			for kad := izdano.Add(-24 * time.Hour); !kad.After(izdano.Add(10 * time.Hour)); kad = kad.Add(time.Hour) {
				upisiSat(r, kad, 120, 50, "")
			}
			pokvari(r)
			izmjereno := izvozSrednje(t, r, izdano)
			for _, velicina := range []string{"vodostaj", "protok"} {
				provjeriIzmjereno(t, izmjereno, velicina, "", "1", "2", "3", "4", "5", "6", "7", "8")
				provjeriIzmjereno(t, izmjereno, "razlog", RazlogBezProvjere, velicina+" 1", velicina+" 8")
			}
		})
	}
}

// Bez arhive, i dok arhiva još nije otvorena, nijedan sat nije izdvojen.
// Kad su očitanja letve u tom razdoblju samo u arhivi, ne zna se koji su
// sati u kvaru, pa izvoz za tu letvu ne piše izmjereno, nego razlog.
func TestIzdvojeniUArhiviBezArhive(t *testing.T) {
	h := &PrognozeHandler{}
	srednja := models.Station{ID: uuid.New(), Code: "srednja"}
	od := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
	if sati, err := h.izdvojeniUArhivi(context.Background(), srednja, "vodostaj", od, od.Add(time.Hour)); err != nil || sati != nil {
		t.Errorf("bez arhive: %v (%v)", sati, err)
	}
	h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	if sati, err := h.izdvojeniUArhivi(context.Background(), srednja, "vodostaj", od, od.Add(time.Hour)); err != nil || sati != nil {
		t.Errorf("arhiva nije otvorena: %v (%v)", sati, err)
	}

	r := novaRijekaSKvarom(t)
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	for kad := izdano.Add(-24 * time.Hour); !kad.After(izdano.Add(10 * time.Hour)); kad = kad.Add(time.Hour) {
		upisiSat(r, kad, 120, 50, "")
	}
	ctx := context.Background()
	st := r.postaje["srednja"]
	t.Cleanup(func() {
		// razdoblja zaborava pamte se u paketu; drugi testovi kreću bez njih
		if _, err := r.baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), r.baza); err != nil {
			t.Error(err)
		}
	})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: st.ID.String(), Origin: "hv-javno",
		Od: izdano.Add(-72 * time.Hour), Do: izdano.Add(11 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.izdvojeniUArhivi(ctx, st, "vodostaj", izdano.Add(-48*time.Hour), izdano); !errors.Is(err, repository.ErrArhivaZaboravljenih) {
		t.Errorf("zaboravljeno bez arhive: %v", err)
	}
	if sati, err := h.izdvojeniUArhivi(ctx, st, "vodostaj", izdano.Add(11*time.Hour), izdano.Add(12*time.Hour)); err != nil || sati != nil {
		t.Errorf("izvan zaboravljenog: %v (%v)", sati, err)
	}
	izmjereno := izvozSrednje(t, r, izdano)
	for _, velicina := range []string{"vodostaj", "protok"} {
		provjeriIzmjereno(t, izmjereno, velicina, "", "1", "8")
		provjeriIzmjereno(t, izmjereno, "razlog", RazlogBezProvjere, velicina+" 1", velicina+" 8")
	}
}

// prepoznavacKojiPada je prepoznavač kvarova mjernog uređaja koji se ne da
// pročitati.
type prepoznavacKojiPada struct{}

func (prepoznavacKojiPada) Kvarovi(context.Context, string, []plato.Tocka) ([]plato.Kvar, error) {
	return nil, errors.New("arhiva zauzeta")
}

// Broj sati u ispisu skripte ima pravi oblik riječi.
func TestMjereRSatiRijecima(t *testing.T) {
	rscript := trebaRscript(t)
	dir := t.TempDir()
	put := filepath.Join(dir, "mjere.R")
	if err := os.WriteFile(put, webassets.MjereR, 0o644); err != nil {
		t.Fatal(err)
	}
	// samo funkcija, bez računa skripte
	izraz := `src <- readLines('` + strings.ReplaceAll(put, `'`, `\'`) + `', encoding = "UTF-8"); ` +
		`i <- grep("^sati_rijecima <- ", src); j <- i + which(src[(i + 1):length(src)] == "}")[1]; ` +
		`eval(parse(text = src[i:j])); cat(sapply(c(1, 2, 4, 5, 11, 12, 14, 21, 22, 25, 101, 111), sati_rijecima), sep = "|")`
	izlaz, err := exec.Command(rscript, "--vanilla", "-e", izraz).CombinedOutput()
	if err != nil {
		t.Fatalf("Rscript: %v\n%s", err, izlaz)
	}
	zeli := "1 sat|2 sata|4 sata|5 sati|11 sati|12 sati|14 sati|21 sat|22 sata|25 sati|101 sat|111 sati"
	if string(izlaz) != zeli {
		t.Errorf("oblici %q, želi %q", izlaz, zeli)
	}
}
