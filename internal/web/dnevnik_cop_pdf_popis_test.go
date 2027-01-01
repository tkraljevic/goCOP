package web

import (
	"context"
	"crypto/ed25519"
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

// Zapis nastao prije ovjere na drugom računalu i primljen razmjenom nakon
// ovjere dnevnika COP-a nosi oznaku „nije u ovjerenom PDF-u” na stranici i
// u izvozu, dok zapis koji je ušao u potpisani PDF tu oznaku nema.
func TestZapisPrimljenNakonOvjereOznacenKaoIzvanPDFa(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ovjera-popis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })
	spremisteZaDnevnik(t)
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-primjerovo")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	_, kljucCvora, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	potpisi := service.NewPotpisService(repository.NewPotpisRepository(baza, rec), users, "cop-primjerovo", kljucCvora, nil)
	if err := potpisi.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}

	sektor := "P"
	duznost := models.Duty{Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}
	voditelj := &models.User{ID: uuid.New(), Username: "iva", FullName: "Iva Ivić", IsActive: true, Duties: []models.Duty{duznost}}
	if err := userRepo.CreateUser(voditelj, &duznost); err != nil {
		t.Fatal(err)
	}
	if _, err := potpisi.Novi(ctx, voditelj, "tajna-lozinka"); err != nil {
		t.Fatal(err)
	}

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
	h := NewJournalsHandler(journals, users, nil, nil, nil,
		tmpl("dnevnici_izbor.html"), tmpl("dnevnici.html"), tmpl("dnevnik_form.html"), tmpl("dnevnik.html"),
		tmpl("dnevnik_cop.html"), tmpl("dnevnik_cop_form.html"), tmpl("dnevnik_list.html"), nil, tmpl("dnevnik_obracun.html"), tmpl("dnevnik_dezurstva.html"), tmpl("dnevnik_iors.html"))
	h.SetPotpis(func() *service.PotpisService { return potpisi })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}", h.ShowJournal)
	mux.HandleFunc("POST /dnevnici/{id}/ovjera", h.HandleOvjeraCOP)

	sad := time.Now().UTC().Truncate(time.Minute)
	pocetak, kraj := sad.Add(-48*time.Hour), sad.Add(-2*time.Hour)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2027.", Year: pocetak.In(models.Zagreb).Year(), StartedAt: &pocetak, EndedAt: &kraj}
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	uPDF := &models.JournalEntry{ID: uuid.NewString(), JournalID: j.ID, Number: 1, Date: kraj.Add(-4 * time.Hour),
		Kind: models.EntryKindNote, Text: "zapis u potpisanom izvorniku", UserID: voditelj.ID.String(), UserName: voditelj.FullName}
	if err := journalRepo.SaveEntry(ctx, uPDF); err != nil {
		t.Fatal(err)
	}

	zovi := func(metoda, put string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var tijelo *strings.Reader
		if forma != nil {
			tijelo = strings.NewReader(forma.Encode())
		} else {
			tijelo = strings.NewReader("")
		}
		r := httptest.NewRequest(metoda, put, tijelo)
		if forma != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, models.NewUserPermissions(*voditelj))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	w := zovi(http.MethodPost, "/dnevnici/"+j.ID+"/ovjera", url.Values{"radnja": {"zakljuci"}, "lozinka": {"tajna-lozinka"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("ovjera nije uspjela: %d %s", w.Code, w.Header().Get("Location"))
	}

	// zapis upisan sat prije ovjere na drugom računalu, primljen tek nakon ovjere
	prijeOvjere := sad.Add(-time.Hour)
	naknadni := models.JournalEntry{ID: uuid.NewString(), JournalID: j.ID, Number: 2, Date: prijeOvjere,
		Kind: models.EntryKindNote, Text: "naknadno primljen zapis", UserID: "u-drugi", UserName: "Marko Marić",
		CreatedAt: prijeOvjere, UpdatedAt: prijeOvjere}
	if _, err := baza.Exec(`INSERT INTO journal_entries (id, journal_id, number, date, kind, text, user_id, user_name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		naknadni.ID, naknadni.JournalID, naknadni.Number, naknadni.Date.In(models.Zagreb).Format("2006-01-02"),
		naknadni.Kind, naknadni.Text, naknadni.UserID, naknadni.UserName, naknadni.CreatedAt, naknadni.UpdatedAt); err != nil {
		t.Fatal(err)
	}

	stranica := zovi(http.MethodGet, "/dnevnici/"+j.ID, nil).Body.String()
	if n := strings.Count(stranica, "nije u ovjerenom PDF-u"); n != 1 {
		t.Errorf("oznaka „nije u ovjerenom PDF-u” stoji %d puta, očekivano 1", n)
	}
	if strings.Contains(stranica, "nastao nakon ovjere") {
		t.Error("zapis upisan prije ovjere ne smije tvrditi da je nastao nakon ovjere")
	}

	ovjeren, err := journalRepo.GetJournal(ctx, j.ID)
	if err != nil || ovjeren == nil {
		t.Fatalf("čitanje ovjerenog dnevnika: %+v (%v)", ovjeren, err)
	}
	zapisi, err := journalRepo.EntriesForJournal(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	var izvan, unutra string
	for _, red := range KnjigaDnevnika(ovjeren, zapisi, nil, ZaglavljeIzvoza{Potpisnici: []PotpisnikIzvoza{{}}}, nil, "").Listovi[0].Redci {
		for _, c := range red {
			if strings.HasPrefix(c.Tekst, naknadni.Text) {
				izvan = c.Tekst
			}
			if strings.HasPrefix(c.Tekst, uPDF.Text) {
				unutra = c.Tekst
			}
		}
	}
	if !strings.Contains(izvan, "[nije u ovjerenom PDF-u]") {
		t.Errorf("izvoz za naknadno primljen zapis nema oznaku: %q", izvan)
	}
	if strings.Contains(unutra, "nije u ovjerenom PDF-u") || strings.Contains(unutra, "nakon ovjere") {
		t.Errorf("izvoz za zapis iz PDF-a ne smije imati oznaku: %q", unutra)
	}

	// rubovi HandleOvjeraCOP: nepoznat dnevnik, nepoznata radnja i ponovna ovjera
	if w := zovi(http.MethodPost, "/dnevnici/nepostojeci/ovjera", url.Values{"radnja": {"zakljuci"}}); w.Code != http.StatusNotFound {
		t.Errorf("nepostojeći dnevnik: %d", w.Code)
	}
	if w := zovi(http.MethodPost, "/dnevnici/"+j.ID+"/ovjera", url.Values{"radnja": {"nepoznata"}, "lozinka": {"tajna-lozinka"}}); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("nepoznata radnja: %d %s", w.Code, w.Header().Get("Location"))
	}
	// kvar upisa ovjere vraća poruku greške
	j2 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a 2", Year: pocetak.In(models.Zagreb).Year(), StartedAt: &pocetak, EndedAt: &kraj}
	if err := journalRepo.SaveJournal(ctx, j2); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`CREATE TRIGGER kvar_ovjere BEFORE INSERT ON journal_izvornici BEGIN SELECT RAISE(ABORT, 'disk'); END`); err != nil {
		t.Fatal(err)
	}
	if w := zovi(http.MethodPost, "/dnevnici/"+j2.ID+"/ovjera", url.Values{"radnja": {"zakljuci"}, "lozinka": {"tajna-lozinka"}}); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("kvar pri spremanju ovjere: %d %s", w.Code, w.Header().Get("Location"))
	}
}
