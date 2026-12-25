package web

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func tekstIzXLSX(t *testing.T, podaci []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(podaci), int64(len(podaci)))
	if err != nil {
		t.Fatalf("čitanje xlsx zipa: %v", err)
	}
	var sve strings.Builder
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		sve.Write(b)
	}
	return sve.String()
}

// Kad je koeficijent za redovno radno vrijeme na terenu promijenjen u
// postavkama (npr. na 0,35), napomena ispod tablice u Excelu obračuna mora
// pisati taj koeficijent po hrvatski, a ne ugrađenih 0,2.
func TestIzvoziObracunPiseStvarniKoeficijent(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obracun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	obrRepo := repository.NewObracunRepository(baza, rec)
	ctx := context.Background()
	if err := obrRepo.Osiguraj(ctx); err != nil {
		t.Fatal(err)
	}
	obrSvc := service.NewObracunService(obrRepo)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	poc := time.Date(2026, 3, 2, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 3, 10, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{
		Kind:         models.JournalKindDefense,
		CentarSektor: "F",
		CentarNaziv:  "COP Primjerovo",
		Title:        "Dnevnik COP F",
		Year:         2026,
		StartedAt:    &poc,
		EndedAt:      &kraj,
	}
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	potvrdeno := time.Date(2026, 3, 2, 13, 0, 0, 0, models.Zagreb)
	d := &models.Dezurstvo{
		JournalID:   j.ID,
		UserID:      u.ID.String(),
		UserName:    u.FullName,
		Od:          time.Date(2026, 3, 2, 8, 0, 0, 0, models.Zagreb),
		Do:          time.Date(2026, 3, 2, 12, 0, 0, 0, models.Zagreb),
		Opis:        "Obilazak nasipa",
		Mjesto:      models.MjestoTeren,
		Potvrdio:    "Ana Anić",
		PotvrdenoAt: &potvrdeno,
	}
	if err := journalRepo.SaveDezurstvo(ctx, d); err != nil {
		t.Fatal(err)
	}
	koef := obrSvc.Koeficijenti(ctx)
	koef[obracun.Teren][obracun.RRV] = 0.35
	if err := obrSvc.SpremiKoeficijente(ctx, koef); err != nil {
		t.Fatal(err)
	}

	jh := &JournalsHandler{
		journals: journals,
		users:    users,
		obracun:  func() *service.ObracunService { return obrSvc },
	}
	req := httptest.NewRequest(http.MethodGet, "/dnevnici/"+j.ID+"/obracun.xlsx?od=2026-03-02&do=2026-03-02", nil)
	req.SetPathValue("id", j.ID)
	req = req.WithContext(context.WithValue(context.WithValue(req.Context(), contextKeyUser, u), contextKeyPerms, admin))
	w := httptest.NewRecorder()
	jh.IzvoziObracun(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, tijelo: %s", w.Code, w.Body.String())
	}
	tekst := tekstIzXLSX(t, w.Body.Bytes())
	if !strings.Contains(tekst, "koeficijentom 0,35.") {
		t.Errorf("Excel obračuna ne sadrži stvarni koeficijent „koeficijentom 0,35.”")
	}
	if strings.Contains(tekst, "koeficijentom 0,2.") {
		t.Errorf("Excel obračuna i dalje piše ugrađeni „koeficijentom 0,2.”")
	}
}
