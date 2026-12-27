package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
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

// Dnevno izvješće rukovoditelja dionice kroz rute: popis, prazan obrazac s
// vodotokom iz dionice, spremanje nacrta, dokument, predaja, pa isti dan
// vodi na uređivanje umjesto na novi obrazac.
func TestDnevnaIzvjescaKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Osijek', 'COP Osijek')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (16, 'B', 'Baranja', 'VGI Baranja', 'Osijek')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.3', 16, 'B', 'Dunav, lijeva obala', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec), repository.NewEpisodeRepository(baza, rec),
		repository.NewJournalRepository(baza, rec), nil)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /izvjesca", h.ShowPopis)
	mux.HandleFunc("GET /izvjesca/novo", h.ShowNovo)
	mux.HandleFunc("POST /izvjesca", h.HandleSpremi)
	mux.HandleFunc("GET /izvjesca/{id}", h.ShowIzvjesce)
	mux.HandleFunc("GET /izvjesca/{id}/uredi", h.ShowUredi)
	mux.HandleFunc("POST /izvjesca/{id}", h.HandleSpremi)
	mux.HandleFunc("POST /izvjesca/{id}/predaj", h.HandlePredaj)
	mux.HandleFunc("POST /izvjesca/{id}/obrisi", h.HandleObrisi)
	mux.HandleFunc("GET /izvjesca/{id}/izvjesce.xlsx", h.IzvoziIzvjesce)
	h.SetZaglavlje(func(sektor string) ZaglavljeIzvoza {
		return ZaglavljeIzvoza{Organizacija: "Hrvatske vode", Odjel: "VGO Osijek", Centar: "COP Osijek", Sektor: sektor, Mjesto: "Osijek", Datum: time.Now()}
	})

	rukovoditelj := &models.User{ID: uuid.New(), FullName: "Rukovoditelj Dionice"}
	prava := pravaDuznosti(models.RoleSectionLeader, models.ScopeSection, "B", 16, "B.16.3")
	zovi := func(metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if obrazac != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(obrazac.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(r.Context(), contextKeyUser, rukovoditelj)
		ctx = context.WithValue(ctx, contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}
	mora := func(w *httptest.ResponseRecorder, kod int, sto string, dijelovi ...string) {
		t.Helper()
		if w.Code != kod {
			t.Fatalf("%s: %d, a mora biti %d\n%s", sto, w.Code, kod, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "template:") {
			t.Errorf("%s: predložak puknuo: %s", sto, w.Body.String()[strings.Index(w.Body.String(), "template:"):])
		}
		for _, d := range dijelovi {
			if !strings.Contains(w.Body.String(), d) {
				t.Errorf("%s: nema %q", sto, d)
			}
		}
	}

	mora(zovi(http.MethodGet, "/izvjesca", nil), http.StatusOK, "popis", "Nema izvješća", `href="/izvjesca/novo"`)
	mora(zovi(http.MethodGet, "/izvjesca/novo", nil), http.StatusOK, "obrazac",
		`name="dan"`, `<option value="B.16.3" selected>`, "Stadij obrane", "nagli porast", "Spremi i predaj")

	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	obrazac := url.Values{
		"dan": {danas}, "dionica": {"B.16.3"}, "stadij": {"REDOVNA"}, "vodotok": {"Dunav"}, "tendencija": {"PORAST"},
		"vodostaj_station": {"", ""}, "vodostaj_postaja": {"Ravna – Primjerovo", ""}, "vodostaj_sat": {"07:00", ""},
		"vodostaj_vrijednost": {"437", ""}, "vodostaj_jedinica": {"cm", "cm"}, "vodostaj_napomena": {"mjerni uređaj je u kvaru", ""},
		"pregled": {"Nasip pregledan, bez oštećenja."}, "radnje": {"Nadvišenje nasipa 120 m."}, "vrece": {"1500"},
		"pravne_ljudi": {"12"}, "pravne_kamioni": {"2"}, "ostali_vatrogasci": {"8"},
		"popl_naselja": {"Primjerovo"}, "popl_ljudi": {"0"}, "popl_sumske": {"12,5"}, "popl_poljoprivredne": {"1500"}, "popl_ostale": {"0,25"},
	}
	w := zovi(http.MethodPost, "/izvjesca", obrazac)
	mora(w, http.StatusSeeOther, "spremanje")
	kamo := w.Header().Get("Location")
	if !strings.HasPrefix(kamo, "/izvjesca/") || strings.Contains(kamo, "error=") {
		t.Fatalf("spremanje vodi na %q", kamo)
	}
	id := strings.SplitN(strings.TrimPrefix(kamo, "/izvjesca/"), "?", 2)[0]
	mora(zovi(http.MethodGet, "/izvjesca/"+id, nil), http.StatusOK, "dokument",
		"Ravna – Primjerovo", "437", "(mjerni uređaj je u kvaru)", "porast", "Nasip pregledan", "Primjerovo", "12,5", "Rukovoditelj Dionice", "nacrt", `action="/izvjesca/`+id+`/predaj"`)

	// Isti dan i dionica: novi obrazac vodi na uređivanje postojećeg.
	w = zovi(http.MethodGet, "/izvjesca/novo?dionica=B.16.3&dan="+danas, nil)
	mora(w, http.StatusSeeOther, "ponovno novo")
	if w.Header().Get("Location") != "/izvjesca/"+id+"/uredi" {
		t.Errorf("ponovno novo vodi na %q", w.Header().Get("Location"))
	}
	if p := os.Getenv("GOCOP_DUMP"); p != "" {
		_ = os.WriteFile(p, zovi(http.MethodGet, "/izvjesca/"+id+"/uredi", nil).Body.Bytes(), 0o644)
	}
	mora(zovi(http.MethodGet, "/izvjesca/"+id+"/uredi", nil), http.StatusOK, "uređivanje", `value="Dunav"`, `value="mjerni uređaj je u kvaru" maxlength="200"`, `value="1500"`, `value="12"`, `checked> porast`)

	mora(zovi(http.MethodPost, "/izvjesca/"+id+"/predaj", url.Values{}), http.StatusSeeOther, "predaja")
	mora(zovi(http.MethodGet, "/izvjesca/"+id, nil), http.StatusOK, "predano", "predano u podcentar")
	// Obrazac predanog izvješća poslan natrag bez ijedne izmjene ostavlja ga
	// predanim (Odluke (8. 10. 2026.), pitanje 12): svako polje, i površina
	// u hektarima, vraća se onakvo kakvo je spremljeno.
	natrag := poljaObrasca(t, zovi(http.MethodGet, "/izvjesca/"+id+"/uredi", nil).Body.String(), "/izvjesca/"+id)
	w = zovi(http.MethodPost, "/izvjesca/"+id, natrag)
	if l, _ := url.QueryUnescape(w.Header().Get("Location")); !strings.Contains(l, "success=Izvješće nije mijenjano i ostaje predano") {
		t.Errorf("obrazac predanog izvješća poslan natrag bez izmjene: %q\n%v", l, natrag)
	}
	if iz, _ := svc.Get(context.Background(), id); !iz.Predano() || iz.Sadrzaj.Poplavljeno.SumskeHa != 12.5 || iz.Sadrzaj.Poplavljeno.PoljoprivredneHa != 1500 || iz.Sadrzaj.Poplavljeno.OstaleHa != 0.25 {
		t.Errorf("nakon obrasca poslanog natrag: predano %v, površine %+v", iz.Predano(), iz.Sadrzaj.Poplavljeno)
	}
	mora(zovi(http.MethodGet, "/izvjesca?dionica=B.16.3", nil), http.StatusOK, "popis poslije", "B.16.3", "Dunav", ">Redovna obrana<", "predano")

	// Izvoz je valjana .xlsx datoteka s obrascem.
	w = zovi(http.MethodGet, "/izvjesca/"+id+"/izvjesce.xlsx", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "dnevno-izvjesce-B-16-3-"+danas) {
		t.Fatalf("izvoz: %d %s", w.Code, w.Header().Get("Content-Disposition"))
	}
	if p := os.Getenv("GOCOP_IZVOZ_IZVJESCE"); p != "" {
		_ = os.WriteFile(p, w.Body.Bytes(), 0o644)
	}
	redci, err := procitajXLSX(w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var sve []string
	for _, r := range redci {
		sve = append(sve, strings.Join(r, "|"))
	}
	list := strings.Join(sve, "\n")
	for _, want := range []string{"DNEVNO IZVJEŠĆE RUKOVODITELJA DIONICE", "B.16.3", "Ravna – Primjerovo", "07:00", "napomena: mjerni uređaj je u kvaru", "☒ porast", "☒ R", "Nasip pregledan", "Nadvišenje nasipa 120 m.", "Primjerovo", "Rukovoditelj Dionice"} {
		if !strings.Contains(list, want) {
			t.Errorf("izvoz nema %q", want)
		}
	}

	// Predano rukovoditelj ne briše.
	w = zovi(http.MethodPost, "/izvjesca/"+id+"/obrisi", url.Values{})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("brisanje predanog: %d %s", w.Code, w.Header().Get("Location"))
	}
}

// Sektorsko izvješće kroz rute: s popisa se sastavi za dan, obrazac nudi
// izvješća dionica i zapise dnevnika, spremi se sa snimkom, dokument i
// izvoz nose zbrojeve; isti dan vodi na uređivanje.
func TestSektorskoIzvjesceKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sekt.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Osijek', 'COP Osijek')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (16, 'B', 'Baranja', 'VGI Baranja', 'Darda')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.1', 16, 'B', 'Dunav l.o.', '2026-01-01', '2026-01-01')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.2', 16, 'B', 'Drava l.o.', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	journals := repository.NewJournalRepository(baza, rec)
	sections := repository.NewSectionRepository(baza, rec)
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), sections, nil, nil, nil, journals, nil)
	svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	h.SetZaglavlje(func(sektor string) ZaglavljeIzvoza {
		return ZaglavljeIzvoza{Organizacija: "Hrvatske vode", Odjel: "VGO Osijek", Centar: "COP Osijek", Sektor: sektor, Mjesto: "Osijek", Datum: time.Now(),
			Potpisnici: []PotpisnikIzvoza{{Funkcija: "voditelj Centra", Ime: "V"}, {Funkcija: "rukovoditelj obrane od poplava sektora B", Ime: "Rukovoditelj Sektora"}}}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /izvjesca", h.ShowPopis)
	mux.HandleFunc("GET /sektorsko-izvjesce/novo", h.ShowSektorskoNovo)
	mux.HandleFunc("POST /sektorsko-izvjesce", h.HandleSektorskoSpremi)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}", h.ShowSektorsko)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}/uredi", h.ShowSektorskoUredi)
	mux.HandleFunc("POST /sektorsko-izvjesce/{id}", h.HandleSektorskoSpremi)
	mux.HandleFunc("POST /sektorsko-izvjesce/{id}/predaj", h.HandleSektorskoPredaj)
	mux.HandleFunc("POST /sektorsko-izvjesce/{id}/obrisi", h.HandleSektorskoObrisi)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}/izvjesce.xlsx", h.IzvoziSektorsko)

	voditelj := &models.User{ID: uuid.New(), FullName: "Voditelj Centra"}
	uprava := &models.UserPermissions{AdminSectors: map[string]bool{"B": true}, AllowedSectors: map[string]bool{"B": true}}
	// izvješća dionica piše zamjenik rukovoditelja dionica područja 16
	zamjenik := pravaDuznosti(models.RoleSectionDeputy, models.ScopeSection, "B", 16, "")
	zovi := func(metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if obrazac != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(obrazac.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(r.Context(), contextKeyUser, voditelj)
		ctx = context.WithValue(ctx, contextKeyPerms, uprava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}
	mora := func(w *httptest.ResponseRecorder, kod int, sto string, dijelovi ...string) {
		t.Helper()
		if w.Code != kod {
			t.Fatalf("%s: %d, a mora biti %d\n%s", sto, w.Code, kod, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "template:") {
			t.Errorf("%s: predložak puknuo: %s", sto, w.Body.String()[strings.Index(w.Body.String(), "template:"):])
		}
		for _, d := range dijelovi {
			if !strings.Contains(w.Body.String(), d) {
				t.Errorf("%s: nema %q", sto, d)
			}
		}
	}

	// dnevnik s jednim zapisom i dva izvješća dionica (jedno nacrt)
	ctx := context.Background()
	dan := time.Now().In(models.Zagreb)
	dan = time.Date(dan.Year(), dan.Month(), dan.Day(), 0, 0, 0, 0, models.Zagreb)
	danas := dan.Format("2006-01-02")
	pocetak := dan.AddDate(0, 0, -1)
	obrana := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a", Year: dan.Year(), StartedAt: &pocetak}
	if err := journals.SaveJournal(ctx, obrana); err != nil {
		t.Fatal(err)
	}
	js := service.NewJournalService(journals, nil, nil)
	pod := 16
	h1 := dan.Add(6*time.Hour + 40*time.Minute)
	if err := js.DodajZapisCOP(ctx, voditelj, uprava, models.Opseg{Sektor: "B", Podrucja: []int{16}}, obrana,
		&models.JournalEntry{JournalID: obrana.ID, Date: dan.Add(7 * time.Hour), HappenedAt: &h1, Kind: models.EntryKindReport, Text: "Procjeđivanje kod Zmajevca.", ReportedBy: "vodočuvar", Podrucje: &pod}); err != nil {
		t.Fatal(err)
	}
	sec1, _ := sections.GetSectionByCode("B.16.1")
	sec2, _ := sections.GetSectionByCode("B.16.2")
	iz1 := &models.DnevnoIzvjesce{SectionCode: "B.16.1", Dan: dan, Stadij: models.PhaseEmergency, Sadrzaj: models.IzvjesceSadrzaj{Vodotok: "Dunav", Tendencija: models.TendencijaPorast,
		Pregled: "Procjeđivanje kod Zmajevca.", Radnje: "Kontranasip 45 m.", Vrece: "1 800", Pravne: models.SudioniciPravne{Ljudi: 14, Kamioni: 3}, Ostali: models.SudioniciOstali{Vatrogasci: 12},
		Evakuacija: models.Evakuacija{Naselja: "Zmajevac", Ljudi: 1, Kucanstava: 1}}}
	if err := svc.Spremi(ctx, voditelj, zamjenik, sec1, iz1); err != nil {
		t.Fatal(err)
	}
	if err := svc.Predaj(ctx, voditelj, zamjenik, sec1, iz1.ID); err != nil {
		t.Fatal(err)
	}
	iz2 := &models.DnevnoIzvjesce{SectionCode: "B.16.2", Dan: dan, Stadij: models.PhaseRegular, Sadrzaj: models.IzvjesceSadrzaj{Vodotok: "Drava", Pregled: "Bez oštećenja.", Pravne: models.SudioniciPravne{Ljudi: 6}}}
	if err := svc.Spremi(ctx, voditelj, zamjenik, sec2, iz2); err != nil {
		t.Fatal(err)
	}

	// popis nudi sastavljanje; obrazac nudi oba izvješća (nacrt neoznačen) i zapis
	mora(zovi(http.MethodGet, "/izvjesca", nil), http.StatusOK, "popis", "Izvješće sektora", `action="/sektorsko-izvjesce/novo"`, "Sastavi za dan", "nije sastavljeno")
	w := zovi(http.MethodGet, "/sektorsko-izvjesce/novo?sektor=B&dan="+danas, nil)
	mora(w, http.StatusOK, "obrazac", `value="`+iz1.ID+`" checked`, `value="`+iz2.ID+`">`, "Procjeđivanje kod Zmajevca.", "vodočuvar", "Baranja — B.16.1 (Dunav): Procjeđivanje", "[vreće 1 800]")
	zapisID := ""
	if i := strings.Index(w.Body.String(), `name="zapis" value="`); i >= 0 {
		rest := w.Body.String()[i+len(`name="zapis" value="`):]
		zapisID = rest[:strings.Index(rest, `"`)]
	}
	if zapisID == "" {
		t.Fatal("obrazac ne nudi zapis dnevnika")
	}

	w = zovi(http.MethodPost, "/sektorsko-izvjesce", url.Values{"sektor": {"B"}, "dan": {danas}, "hidrometeo": {"Kiša na cijelom sektoru."},
		"ostecenja": {"Baranja — B.16.1: procjeđivanje."}, "mjere": {"Kontranasip 45 m."}, "izvjesce": {iz1.ID, iz2.ID}, "zapis": {zapisID}, "napomena": {"Vodostaj raste, sutra izvanredna."}})
	mora(w, http.StatusSeeOther, "spremanje")
	kamo := w.Header().Get("Location")
	if !strings.HasPrefix(kamo, "/sektorsko-izvjesce/") || strings.Contains(kamo, "error=") {
		t.Fatalf("spremanje vodi na %q", kamo)
	}
	id := strings.SplitN(strings.TrimPrefix(kamo, "/sektorsko-izvjesce/"), "?", 2)[0]
	mora(zovi(http.MethodGet, "/sektorsko-izvjesce/"+id, nil), http.StatusOK, "dokument",
		"Kiša na cijelom sektoru.", "Baranja", "B.16.1", "B.16.2", ">20<", ">12<", "Procjeđivanje kod Zmajevca.", "Izvanredna obrana", "Vodostaj raste", "nacrt", "Predaj GCOP-u",
		"Zmajevac: 1 čovjek, 1 kućanstvo", ">1 čovjek, 1 kućanstvo<")
	w = zovi(http.MethodGet, "/sektorsko-izvjesce/novo?sektor=B&dan="+danas, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/sektorsko-izvjesce/"+id+"/uredi" {
		t.Errorf("ponovno novo: %d %s", w.Code, w.Header().Get("Location"))
	}
	mora(zovi(http.MethodGet, "/sektorsko-izvjesce/"+id+"/uredi", nil), http.StatusOK, "uređivanje", "Kiša na cijelom sektoru.", `value="`+iz2.ID+`" checked`, `value="`+zapisID+`" checked`)
	// nečitljivi zapisi ne izgledaju kao dan bez zapisa i ne nude spremanje
	for _, x := range []struct{ naredba, natpis string }{
		{`ALTER TABLE journal_entries RENAME TO probni_kvar`, "Trenutačno se ne daju pročitati: zapisi dnevnika COP-a. Otvori stranicu ponovno malo kasnije."},
		{`ALTER TABLE probni_kvar RENAME TO journal_entries`, `value="` + zapisID + `" checked`},
	} {
		if _, err := baza.Exec(x.naredba); err != nil {
			t.Fatal(err)
		}
		mora(zovi(http.MethodGet, "/sektorsko-izvjesce/"+id+"/uredi", nil), http.StatusOK, x.naredba, x.natpis)
	}
	mora(zovi(http.MethodPost, "/sektorsko-izvjesce/"+id+"/predaj", url.Values{}), http.StatusSeeOther, "predaja")
	mora(zovi(http.MethodGet, "/izvjesca", nil), http.StatusOK, "popis poslije", `href="/sektorsko-izvjesce/`+id+`"`, "predano")
	// kartica Dan: izvješće sektora toga dana i izvješća dionica, s danom prije
	mora(zovi(http.MethodGet, "/izvjesca?prikaz=dan&dan="+danas, nil), http.StatusOK, "dan", `aria-current="page">Dan<`,
		"Izvješće sektora B", `href="/sektorsko-izvjesce/`+id+`"`, "B.16.1", "B.16.2", "Rok 08:00", "Dan prije")
	// samo izvješća dionica: redak sektora otpada
	if b := zovi(http.MethodGet, "/izvjesca?vrsta=dionice", nil).Body.String(); strings.Contains(b, `class="izv-sektor"`) || !strings.Contains(b, "B.16.2") {
		t.Error("čip Dionice ne skriva izvješće sektora")
	}
	if b := zovi(http.MethodGet, "/izvjesca?vrsta=sektor", nil).Body.String(); !strings.Contains(b, `class="izv-sektor"`) || strings.Contains(b, `href="/izvjesca/`+iz2.ID+`"`) {
		t.Error("čip Sektor ne skriva izvješća dionica")
	}

	w = zovi(http.MethodGet, "/sektorsko-izvjesce/"+id+"/izvjesce.xlsx", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "dnevno-izvjesce-sektor-B-"+danas) {
		t.Fatalf("izvoz: %d %s", w.Code, w.Header().Get("Content-Disposition"))
	}
	if p := os.Getenv("GOCOP_IZVOZ_SEKTORSKO"); p != "" {
		_ = os.WriteFile(p, w.Body.Bytes(), 0o644)
	}
	redci, err := procitajXLSX(w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var sve []string
	for _, r := range redci {
		sve = append(sve, strings.Join(r, "|"))
	}
	list := strings.Join(sve, "\n")
	for _, want := range []string{"DNEVNO IZVJEŠĆE RUKOVODITELJA SEKTORA", "Kiša na cijelom sektoru.", "Dunav|I — Izvanredna obrana", "UKUPNO SEKTOR|20|3", "Procjeđivanje kod Zmajevca.", "Rukovoditelj Sektora", "Voditelj Centra"} {
		if !strings.Contains(list, want) {
			t.Errorf("izvoz nema %q", want)
		}
	}
}

func TestIzvjesceCuvaOznakuIzOcitanjaDokSeNePromijeni(t *testing.T) {
	iz := &models.DnevnoIzvjesce{
		SectionCode: "P.1.1",
		Dan:         time.Date(2026, 3, 10, 0, 0, 0, 0, models.Zagreb),
		Stadij:      models.PhaseRegular,
		Sadrzaj: models.IzvjesceSadrzaj{
			Vodostaji: []models.VodostajUIzvjescu{
				{Postaja: "Primjerica – Donja Letva", StationID: "st-1", Sat: "07:00", Vrijednost: "+320", Jedinica: "cm", Izvor: "očitanja"},
			},
		},
	}
	html := iscrtaj(t, "izvjesce_form.html", IzvjescaPageData{
		CurrentUser: &models.User{FullName: "Proba"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Izvjesce:    iz,
		Dionica:     &models.Section{Code: "P.1.1"},
		Stadiji:     models.StadijiObrane,
		Tendencije:  models.Tendencije,
		IsEdit:      true,
	})
	for _, mora := range []string{
		`· iz očitanja`,
		`name="vodostaj_izvor" value="očitanja"`,
		`name="vodostaj_izvor_vrijednost" value="&#43;320"`,
	} {
		if !strings.Contains(html, mora) {
			t.Errorf("obrazac izvješća nema %q", mora)
		}
	}

	citaj := func(vals url.Values) []models.VodostajUIzvjescu {
		r := httptest.NewRequest(http.MethodPost, "/izvjesca", strings.NewReader(vals.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		return izvjesceIzObrasca(r).Sadrzaj.Vodostaji
	}
	osnova := func() url.Values {
		return url.Values{
			"dionica":                   {"P.1.1"},
			"dan":                       {"2026-03-10"},
			"vodostaj_station":          {"st-1", ""},
			"vodostaj_postaja":          {"Primjerica – Donja Letva", "Gornja Letva"},
			"vodostaj_sat":              {"07:00", "08:00"},
			"vodostaj_vrijednost":       {"+320", "140"},
			"vodostaj_jedinica":         {"cm", "cm"},
			"vodostaj_izvor":            {"očitanja", ""},
			"vodostaj_izvor_postaja":    {"Primjerica – Donja Letva", ""},
			"vodostaj_izvor_sat":        {"07:00", ""},
			"vodostaj_izvor_vrijednost": {"+320", ""},
			"vodostaj_izvor_jedinica":   {"cm", ""},
		}
	}
	// nepromijenjen redak čuva oznaku „očitanja”, ručno dodani nema oznaku
	v := citaj(osnova())
	if len(v) != 2 || v[0].Izvor != "očitanja" || v[1].Izvor != "" {
		t.Fatalf("nepromijenjen vodostaj: %+v", v)
	}
	// ručna izmjena bilo kojeg polja uklanja oznaku
	for polje, nova := range map[string]string{
		"vodostaj_vrijednost": "+325",
		"vodostaj_sat":        "08:00",
		"vodostaj_jedinica":   "m n.m.",
		"vodostaj_postaja":    "Primjerica – Druga Letva",
	} {
		f := osnova()
		f[polje][0] = nova
		got := citaj(f)
		if got[0].Izvor != "" {
			t.Errorf("promjena %s na %q nije uklonila oznaku izvora: %q", polje, nova, got[0].Izvor)
		}
	}
	// bez skrivenog polja izvora oznaka je prazna
	bez := osnova()
	delete(bez, "vodostaj_izvor")
	if got := citaj(bez); got[0].Izvor != "" {
		t.Errorf("bez polja izvora ostala oznaka: %q", got[0].Izvor)
	}
}

// Površine u dnevnom izvješću (šumske, poljoprivredne, ostale): „12 ha” prima
// se kao 12, prazno je 0, „1.500” traži pojašnjenje (1 500 ili 1,5), a
// neispravan ili negativan upis ne sprema izvješće nego vraća popunjen obrazac
// s porukom koje polje ne valja — jednako za Spremi i za Predaj.
func TestIzvjescePovrsineProvjera(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv-povrsine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Primjer', 'COP Primjer')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (41, 'F', 'Područje 41', 'VGI Primjer', 'Primjer')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('F.41.1', 41, 'F', 'Primjerica, lijeva obala', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec), repository.NewEpisodeRepository(baza, rec),
		repository.NewJournalRepository(baza, rec), nil)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("izvjesce_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, nil, tp, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /izvjesca", h.HandleSpremi)
	mux.HandleFunc("POST /izvjesca/{id}", h.HandleSpremi)

	rukovoditelj := &models.User{ID: uuid.New(), FullName: "Ana Anić"}
	prava := pravaDuznosti(models.RoleSectionLeader, models.ScopeSection, "F", 41, "F.41.1")
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")

	posalji := func(putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, putanja, strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, rukovoditelj), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	osnova := func(sumske, polj, ostale string, predaj bool) url.Values {
		v := url.Values{
			"dan": {danas}, "dionica": {"F.41.1"}, "stadij": {"REDOVNA"}, "vodotok": {"Primjerica"},
			"pregled": {"Nasip je uredan."}, "popl_naselja": {"Gornje Selo"},
			"popl_sumske": {sumske}, "popl_poljoprivredne": {polj}, "popl_ostale": {ostale},
		}
		if predaj {
			v.Set("predaj", "1")
		}
		return v
	}

	// 1. Dvosmislen „1.500” i neispravni unosi odbijaju se bez spremanja za Spremi i za Predaj.
	for _, tc := range []struct {
		ime                  string
		sumske, polj, ostale string
		predaj               bool
		moraPoruka, moraUnos string
	}{
		{"dvosmisleno spremi", "12 ha", "1.500", "", false, "poljoprivredne (ha)", `value="1.500"`},
		{"dvosmisleno predaj", "1.500", "", "", true, "šumske površine (ha)", `value="1.500"`},
		{"dvosmisleno s ha", "", "", "1.500 ha", false, "ostale površine (ha)", `value="1.500 ha"`},
		{"samo ha", "ha", "", "", false, "šumske površine (ha)", `value="ha"`},
		{"slova", "", "puno", "", true, "poljoprivredne (ha)", `value="puno"`},
		{"negativno", "", "", "-5", false, "ostale površine (ha)", `value="-5"`},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			w := posalji("/izvjesca", osnova(tc.sumske, tc.polj, tc.ostale, tc.predaj))
			if w.Code != http.StatusOK {
				t.Fatalf("očekivan ponovni prikaz obrasca (200), dobiveno %d (Location: %q)", w.Code, w.Header().Get("Location"))
			}
			body := w.Body.String()
			for _, dio := range []string{tc.moraPoruka, tc.moraUnos, "Nasip je uredan.", "Gornje Selo", `aria-invalid="true"`, `<details class="izv-dodaj" open>`} {
				if !strings.Contains(body, dio) {
					t.Errorf("u vraćenom obrascu nedostaje %q", dio)
				}
			}
			if strings.Contains(tc.ime, "dvosmisleno") && (!strings.Contains(body, "1 500") || !strings.Contains(body, "1,5")) {
				t.Errorf("poruka za dvosmislen broj ne pita za 1 500 ili 1,5")
			}
			sva, err := svc.List(context.Background(), "", "F.41.1", "", nil)
			if err != nil || len(sva) != 0 {
				t.Errorf("izvješće se nije smjelo spremiti: %d (%v)", len(sva), err)
			}
		})
	}

	// 2. „12 ha”, „12,5 HA” i prazno spremaju se ispravno (12, 12.5, 0).
	w := posalji("/izvjesca", osnova("12 ha", "12,5 HA", "", false))
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatalf("spremanje s 12 ha nije uspjelo: %d %q", w.Code, w.Header().Get("Location"))
	}
	id := strings.SplitN(strings.TrimPrefix(w.Header().Get("Location"), "/izvjesca/"), "?", 2)[0]
	iz, err := svc.Get(context.Background(), id)
	if err != nil || iz == nil {
		t.Fatalf("spremljeno izvješće: %v", err)
	}
	if iz.Sadrzaj.Poplavljeno.SumskeHa != 12 || iz.Sadrzaj.Poplavljeno.PoljoprivredneHa != 12.5 || iz.Sadrzaj.Poplavljeno.OstaleHa != 0 {
		t.Errorf("površine: %+v, očekivano 12, 12.5, 0", iz.Sadrzaj.Poplavljeno)
	}

	// 3. Izmjena postojećeg s neispravnom površinom ne mijenja spremljeno i čuva putanju izmjene.
	w = posalji("/izvjesca/"+id, osnova("12 ha", "1.500", "2,5 ha", true))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `action="/izvjesca/`+id+`"`) || !strings.Contains(w.Body.String(), `value="1.500"`) {
		t.Fatalf("izmjena s neispravnim brojem: %d %q", w.Code, w.Header().Get("Location"))
	}
	iz2, err := svc.Get(context.Background(), id)
	if err != nil || iz2.Sadrzaj.Poplavljeno.PoljoprivredneHa != 12.5 || iz2.Predano() {
		t.Errorf("postojeće izvješće je promijenjeno ili predano unatoč grešci: %+v predano=%v (%v)", iz2.Sadrzaj.Poplavljeno, iz2.Predano(), err)
	}

	// 4. Izmjena s „1.500,0”, „1 234,5” i „0,25 ha” uz Predaj prolazi.
	w = posalji("/izvjesca/"+id, osnova("1.500,0", "1 234,5", "0,25 ha", true))
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatalf("predaja s ispravnim površinama nije uspjela: %d %q", w.Code, w.Header().Get("Location"))
	}
	iz3, err := svc.Get(context.Background(), id)
	if err != nil || !iz3.Predano() || iz3.Sadrzaj.Poplavljeno.SumskeHa != 1500 || iz3.Sadrzaj.Poplavljeno.PoljoprivredneHa != 1234.5 || iz3.Sadrzaj.Poplavljeno.OstaleHa != 0.25 {
		t.Errorf("predano izvješće: predano=%v, površine=%+v (%v)", iz3.Predano(), iz3.Sadrzaj.Poplavljeno, err)
	}

	// 5. Kad servis odbije spremanje, osoba se vraća na izmjenu istog izvješća, a predano ostaje predano.
	kriva := osnova("7", "", "", true)
	kriva.Set("tendencija", "NEPOZNATA")
	w = posalji("/izvjesca/"+id, kriva)
	if lok := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.HasPrefix(lok, "/izvjesca/"+id+"/uredi?error=") {
		t.Errorf("odbijeno spremanje izmjene: %d %q", w.Code, lok)
	}
	if iz4, err := svc.Get(context.Background(), id); err != nil || !iz4.Predano() || iz4.Sadrzaj.Poplavljeno.SumskeHa != 1500 {
		t.Errorf("odbijeno spremanje promijenilo je izvješće: %+v (%v)", iz4, err)
	}

	// 6. Ispražnjeno izvješće ostaje nacrt i ne predaje se.
	w = posalji("/izvjesca/"+id, url.Values{"dan": {danas}, "dionica": {"F.41.1"}, "stadij": {"REDOVNA"}, "predaj": {"1"}})
	lok := mustUnescape(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(lok, "/izvjesca/"+id+"/uredi?error=Spremljeno kao nacrt; ") {
		t.Errorf("predaja praznog izvješća: %d %q", w.Code, lok)
	}
	if iz5, err := svc.Get(context.Background(), id); err != nil || iz5.Predano() {
		t.Errorf("prazno izvješće je predano (%v)", err)
	}

	// 7. Neovlašten korisnik dobiva 403 i pri neispravnoj površini.
	rNeovl := httptest.NewRequest(http.MethodPost, "/izvjesca", strings.NewReader(osnova("1.500", "", "", false).Encode()))
	rNeovl.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctxNeovl := context.WithValue(context.WithValue(rNeovl.Context(), contextKeyUser, rukovoditelj), contextKeyPerms, &models.UserPermissions{})
	wNeovl := httptest.NewRecorder()
	mux.ServeHTTP(wNeovl, rNeovl.WithContext(ctxNeovl))
	if wNeovl.Code != http.StatusForbidden {
		t.Errorf("neovlašten korisnik dobio %d umjesto 403", wNeovl.Code)
	}
}

func TestSektorskoRuteNaknadniDnevnikIPregled(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sekt_naknadni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Osijek', 'COP Osijek')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (16, 'B', 'Baranja', 'VGI Baranja', 'Darda')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.1', 16, 'B', 'Dunav l.o.', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	sections := repository.NewSectionRepository(baza, rec)
	journals := repository.NewJournalRepository(baza, rec)
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), sections, nil, nil, nil, journals, nil)
	svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}", h.ShowSektorsko)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}/uredi", h.ShowSektorskoUredi)
	mux.HandleFunc("POST /sektorsko-izvjesce/{id}", h.HandleSektorskoSpremi)

	voditelj := &models.User{ID: uuid.New(), FullName: "Voditelj Centra"}
	uprava := &models.UserPermissions{AdminSectors: map[string]bool{"B": true}, AllowedSectors: map[string]bool{"B": true}}
	zovi := func(metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if obrazac != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(obrazac.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, uprava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	ctx := context.Background()
	dan := time.Now().In(models.Zagreb).AddDate(0, 0, -1)
	dan = time.Date(dan.Year(), dan.Month(), dan.Day(), 0, 0, 0, 0, models.Zagreb)
	danStr := dan.Format("2006-01-02")

	// Nacrt spremljen prije otvaranja dnevnika COP-a.
	nacrt := &models.SektorskoIzvjesce{Sektor: "B", Dan: dan, Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Kiša."}}
	if err := svc.SpremiSektorsko(ctx, voditelj, uprava, nacrt, nil, nil); err != nil {
		t.Fatal(err)
	}
	prijeUpdated := nacrt.UpdatedAt

	// Naknadno je otvoren prazan dnevnik COP-a za sektor.
	obrana := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a", Year: dan.Year(), StartedAt: &dan}
	if err := journals.SaveJournal(ctx, obrana); err != nil {
		t.Fatal(err)
	}

	// Samo pregled ne upisuje ništa u bazu.
	if w := zovi(http.MethodGet, "/sektorsko-izvjesce/"+nacrt.ID, nil); w.Code != http.StatusOK {
		t.Fatalf("pregled: %d", w.Code)
	}
	if g, err := svc.GetSektorsko(ctx, nacrt.ID); err != nil || g.JournalID != "" || !g.UpdatedAt.Equal(prijeUpdated) {
		t.Fatalf("pregled je promijenio bazu: JournalID=%q updated=%v err=%v", g.JournalID, g.UpdatedAt, err)
	}

	// Otvaranje obrasca za uređivanje prepoznaje otvoren dnevnik (ne piše da ga nema),
	// ali ništa ne upisuje u bazu.
	w := zovi(http.MethodGet, "/sektorsko-izvjesce/"+nacrt.ID+"/uredi", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("uređivanje: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Dnevnik COP-a nema zapisa za taj dan.") ||
		strings.Contains(w.Body.String(), "Nema otvorenog dnevnika COP-a za sektor") {
		t.Errorf("obrazac još piše da dnevnika nema:\n%s", w.Body.String())
	}
	if g, err := svc.GetSektorsko(ctx, nacrt.ID); err != nil || g.JournalID != "" || !g.UpdatedAt.Equal(prijeUpdated) {
		t.Fatalf("otvaranje obrasca je upisalo u bazu: JournalID=%q updated=%v err=%v", g.JournalID, g.UpdatedAt, err)
	}

	// Kad se doda zapis u dnevnik, obrazac ga nudi, a spremanje ga preuzme.
	h1 := dan.Add(7 * time.Hour)
	e := &models.JournalEntry{JournalID: obrana.ID, Date: dan.Add(8 * time.Hour), HappenedAt: &h1, Kind: models.EntryKindReport, Text: "Naknadna dojava.", UserName: "Ana Anić"}
	if err := journals.SaveEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	w = zovi(http.MethodGet, "/sektorsko-izvjesce/"+nacrt.ID+"/uredi", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Naknadna dojava.") {
		t.Fatalf("obrazac ne nudi naknadni zapis: %d", w.Code)
	}
	w = zovi(http.MethodPost, "/sektorsko-izvjesce/"+nacrt.ID, url.Values{"sektor": {"B"}, "dan": {danStr}, "hidrometeo": {"Kiša."}, "zapis": {e.ID}})
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatalf("spremanje: %d %q", w.Code, w.Header().Get("Location"))
	}
	if g, err := svc.GetSektorsko(ctx, nacrt.ID); err != nil || g.JournalID != "" || len(g.Sadrzaj.Zapisi) != 1 || g.Sadrzaj.Zapisi[0].ID != e.ID {
		t.Fatalf("nakon spremanja u bazi: JournalID=%q zapisi=%+v err=%v", g.JournalID, g.Sadrzaj.Zapisi, err)
	}

	// Nepostojeće izvješće i osoba bez uprave sektora dobivaju 404 odnosno 403.
	if w := zovi(http.MethodGet, "/sektorsko-izvjesce/"+uuid.NewString()+"/uredi", nil); w.Code != http.StatusNotFound {
		t.Errorf("uređivanje nepostojećeg: %d", w.Code)
	}
	rBez := httptest.NewRequest(http.MethodGet, "/sektorsko-izvjesce/"+nacrt.ID+"/uredi", nil)
	ctxBez := context.WithValue(context.WithValue(rBez.Context(), contextKeyUser, voditelj), contextKeyPerms, &models.UserPermissions{AllowedSectors: map[string]bool{"B": true}})
	wBez := httptest.NewRecorder()
	mux.ServeHTTP(wBez, rBez.WithContext(ctxBez))
	if wBez.Code != http.StatusForbidden {
		t.Errorf("uređivanje bez uprave: %d", wBez.Code)
	}
}
