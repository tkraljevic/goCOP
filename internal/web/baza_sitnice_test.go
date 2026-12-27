package web

import (
	"context"
	"database/sql"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/vektorskakarta"
	webassets "gocop/web"
)

// humanBytes piše decimalni zarez („99,0 MB”, „1,50 GB”), pa prijenos karte
// i Održavanje baze dijele isti zapis bez posebne zamjene.
func TestHumanBytesDecimalniZarez(t *testing.T) {
	for _, s := range []struct {
		n    int64
		ocek string
	}{
		{512, "512 B"},
		{2048, "2 KB"},
		{99 * (1 << 20), "99,0 MB"},
		{3 * (1 << 29), "1,50 GB"},
	} {
		if got := humanBytes(s.n); got != s.ocek {
			t.Errorf("humanBytes(%d) = %q, očekivano %q", s.n, got, s.ocek)
		}
	}
	sad := time.Now()
	tekst := prijenosKarteRijecima(vektorskakarta.Stanje{
		Prenosi: true, Bajtova: 99 * (1 << 20), Ukupno: 3 * (1 << 29),
		Dijelova: 1, Svih: 10, Od: sad, Zadnji: sad,
	}, sad)
	if !strings.Contains(tekst, "99,0 MB od 1,50 GB") {
		t.Errorf("prijenosKarteRijecima: %q", tekst)
	}
}

// Neispravan broj dana u „Sažmi povijest” ne smije šutke uzeti 90 i sažeti
// knjigu: vraća poruku koji broj prima i ništa ne briše. Prazno polje i dalje
// znači zadani rok (90 dana), a 0 prolazi samo uz uključeno brisanje povijesti.
func TestSazimanjeOdbijaNeispravanBrojDana(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sazmi-rok.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test-cvor")
	ctx := context.Background()
	for i := range 3 {
		if _, err := rec.Record(ctx, baza, "stations", "st-1", map[string]any{"id": "st-1", "v": i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := baza.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}

	brisanje := false
	h := NewDBMaintHandler(func() *sql.DB { return baza }, rec, nil, nil, nil)
	h.SetOpcije(func(context.Context) (models.Opcije, error) {
		return models.Opcije{BrisanjePovijestiVerzija: brisanje}, nil
	})
	posalji := func(days string) string {
		r := httptest.NewRequest(http.MethodPost, "/administracija/baza/sazmi", strings.NewReader(url.Values{"days": {days}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
		w := httptest.NewRecorder()
		h.HandleCompact(w, r)
		return w.Header().Get("Location")
	}
	brojVerzija := func() int {
		h, err := rec.History(ctx, "stations", "st-1")
		if err != nil {
			t.Fatal(err)
		}
		return len(h)
	}

	// Neispravni unosi kad brisanje povijesti nije uključeno: ništa se ne briše.
	for _, los := range []string{"mjesec", "30.5", "-5", "0"} {
		loc := posalji(los)
		u, err := url.Parse(loc)
		if err != nil {
			t.Fatal(err)
		}
		if errMsg := u.Query().Get("error"); errMsg == "" || !strings.Contains(errMsg, "1 ili više") {
			t.Errorf("days=%q: očekivana poruka s rasponom, dobiveno %q", los, loc)
		}
		if n := brojVerzija(); n != 3 {
			t.Fatalf("days=%q saželo je knjigu bez dopuštenja: ostalo %d verzija", los, n)
		}
	}

	// Uključeno brisanje povijesti: negativan i tekst i dalje se odbijaju.
	brisanje = true
	for _, los := range []string{"abc", "-1"} {
		loc := posalji(los)
		u, err := url.Parse(loc)
		if err != nil {
			t.Fatal(err)
		}
		if errMsg := u.Query().Get("error"); errMsg == "" || !strings.Contains(errMsg, "0 ili više") {
			t.Errorf("brisanje=true days=%q: očekivana poruka s rasponom 0 ili više, dobiveno %q", los, loc)
		}
		if n := brojVerzija(); n != 3 {
			t.Fatalf("brisanje=true days=%q saželo je knjigu: ostalo %d verzija", los, n)
		}
	}

	// Prazno polje i dalje uzima zadani rok (90 dana) i sažima stare verzije.
	brisanje = false
	if loc := posalji(""); !strings.Contains(loc, "success=") {
		t.Fatalf("prazno polje nije uzelo zadani rok: %s", loc)
	}
	if n := brojVerzija(); n != 1 {
		t.Errorf("nakon sažimanja s praznim poljem treba ostati 1 zadnja verzija, ostalo %d", n)
	}

	// Uz uključeno brisanje povijesti i svježu verziju, rok 0 prolazi.
	if _, err := rec.Record(ctx, baza, "stations", "st-1", map[string]any{"id": "st-1", "v": 99}); err != nil {
		t.Fatal(err)
	}
	brisanje = true
	if loc := posalji("0"); !strings.Contains(loc, "success=") {
		t.Fatalf("days=0 uz uključeno brisanje nije prošlo: %s", loc)
	}
	if n := brojVerzija(); n != 1 {
		t.Errorf("nakon sažimanja s rokom 0 treba ostati 1 zadnja verzija, ostalo %d", n)
	}

	// Ne-administrator dobiva 403, neispravan zahtjev i otkazani kontekst vraćaju grešku.
	r403 := httptest.NewRequest(http.MethodPost, "/administracija/baza/sazmi", nil)
	w403 := httptest.NewRecorder()
	h.HandleCompact(w403, r403)
	if w403.Code != http.StatusForbidden {
		t.Errorf("ne-administrator na HandleCompact: %d", w403.Code)
	}
	rLos := httptest.NewRequest(http.MethodPost, "/administracija/baza/sazmi", strings.NewReader("days=%ZZ"))
	rLos.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rLos = rLos.WithContext(context.WithValue(rLos.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	wLos := httptest.NewRecorder()
	h.HandleCompact(wLos, rLos)
	if !strings.Contains(wLos.Header().Get("Location"), "error=") {
		t.Errorf("neispravan ParseForm: %s", wLos.Header().Get("Location"))
	}
	otkazan, cancel := context.WithCancel(ctx)
	cancel()
	rOtk := httptest.NewRequest(http.MethodPost, "/administracija/baza/sazmi", strings.NewReader("days=90"))
	rOtk.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rOtk = rOtk.WithContext(context.WithValue(otkazan, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	wOtk := httptest.NewRecorder()
	h.HandleCompact(wOtk, rOtk)
	if !strings.Contains(wOtk.Header().Get("Location"), "error=") {
		t.Errorf("otkazani kontekst na HandleCompact: %s", wOtk.Header().Get("Location"))
	}
}

// Na stranici Održavanje baze ukrasna crta .form-page::before ne smije ići
// preko natpisa „Čuvanje fotografija s terena” u #pohrana, dok ostale
// stranice zadržavaju svoj .form-page::before.
func TestPohranaBezUkrasneCrteNaFormPage(t *testing.T) {
	css, err := fs.ReadFile(webassets.Files, "static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	if !strings.Contains(s, "#pohrana .form-page::before { display: none; }") {
		t.Error("style.css nema pravilo #pohrana .form-page::before { display: none; }")
	}
	if !strings.Contains(s, ".form-page::before,") {
		t.Error("opće pravilo .form-page::before ne smije se micati")
	}
}
