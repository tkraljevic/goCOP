package web

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"html/template"
	"io"
	"io/fs"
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
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

func tekstXLSXArhive(t *testing.T, tijelo []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(tijelo), int64(len(tijelo)))
	if err != nil {
		t.Fatalf("nije valjan xlsx: %v", err)
	}
	var sb strings.Builder
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".xml") {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			_ = rc.Close()
			sb.Write(b)
		}
	}
	return sb.String()
}

// Kad letva ima zaboravljena razdoblja, a arhiva nije otvorena: stranica
// očitanja pokazuje ono iz baze i rečenicu o nedostupnoj arhivi bez rušenja,
// Excel izvoz nosi istu rečenicu, a bez zaboravljenih razdoblja rečenice nema.
func TestStranicaIIzvozOcitanjaUzZatvorenuArhivu(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ocit-arh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), baza); err != nil {
			t.Error(err)
		}
		baza.Close()
	})
	rec := ledger.New(baza, "test")
	sRepo := repository.NewStationRepository(baza, rec)
	rRepo := repository.NewReadingRepository(baza, rec)
	rRepo.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return nil }, map[string]string{"hv-javno": "hv-uzivo"})
	zero := 80.5
	st := &models.Station{ID: uuid.New(), Code: "primjer-arh", Name: "Primjerovo", Watercourse: "Primjerica", ZeroDatum: &zero}
	if err := sRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().UTC().Truncate(time.Hour)
	cm, cm2, temp := 234, 190, 12.5
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: sad.Add(-2 * time.Hour),
		LevelCm: &cm, Level2Cm: &cm2, TempC: &temp, Source: models.ReadingSourceManual, Observer: "Ana Anić",
	}); err != nil {
		t.Fatal(err)
	}
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: sad.Add(-3 * time.Hour),
		TempC: &temp, Source: models.ReadingSourceManual, Observer: "Ana Anić",
	}); err != nil {
		t.Fatal(err)
	}
	stBezSifre := &models.Station{ID: uuid.New(), Name: "Bez Šifre"}
	if err := sRepo.CreateStation(ctx, stBezSifre); err != nil {
		t.Fatal(err)
	}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmplHist, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("reading_history.html")...)
	if err != nil {
		t.Fatal(err)
	}
	secSvc := service.NewSectionService(repository.NewSectionRepository(baza, rec), nil)
	stSvc := service.NewStationService(sRepo, secSvc, nil)
	rdSvc := service.NewReadingService(rRepo, sRepo, repository.NewStructureRepository(baza, rec), secSvc, nil)
	h := NewReadingsHandler(rdSvc, stSvc, nil, nil, nil, tmplHist, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readings/station/{id}", h.ShowHistory)
	mux.HandleFunc("GET /readings/station/{id}/graf", h.ShowGraf)
	mux.HandleFunc("GET /readings/station/{id}/izvjesce.xlsx", h.IzvjesceOcitanjaXLSX)
	mux.HandleFunc("GET /readings/station/{id}/izvoz.csv", h.HandleOcitanjaIzvoz)

	admin := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true}
	perms := &models.UserPermissions{User: *admin, IsGlobalAdmin: true}
	zovi := func(put string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, put, nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, admin), contextKeyPerms, perms))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	// 1. Bez arhive i bez zaboravljenih razdoblja: rečenice nema ni na stranici ni u Excelu.
	w0 := zovi("/readings/station/" + st.ID.String() + "?pogled=sve")
	if w0.Code != http.StatusOK {
		t.Fatalf("ShowHistory bez zaborava: %d", w0.Code)
	}
	if strings.Contains(w0.Body.String(), "data-arhiva-nedostupna") {
		t.Error("bez zaborava ne smije biti napomene o arhivi")
	}
	wX0 := zovi("/readings/station/" + st.ID.String() + "/izvjesce.xlsx?pogled=sve")
	if wX0.Code != http.StatusOK {
		t.Fatalf("XLSX bez zaborava: %d", wX0.Code)
	}
	if strings.Contains(tekstXLSXArhive(t, wX0.Body.Bytes()), "arhiva vodostaja") {
		t.Error("XLSX bez zaborava ne smije spominjati nedostupnu arhivu")
	}

	// 2. Dodaj zaboravljeno razdoblje (arhiva zatvorena): stranica pokazuje bazu i napomenu.
	if err := rRepo.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{
		StationID: st.ID.String(), Origin: "hv-javno",
		Od: sad.AddDate(0, 0, -20), Do: sad.AddDate(0, 0, -5),
	}); err != nil {
		t.Fatal(err)
	}
	w1 := zovi("/readings/station/" + st.ID.String() + "?pogled=sve")
	if w1.Code != http.StatusOK {
		t.Fatalf("ShowHistory uz zatvorenu arhivu: %d", w1.Code)
	}
	html := w1.Body.String()
	if !strings.Contains(html, "234 cm") {
		t.Error("stranica ne prikazuje očitanje iz baze")
	}
	if !strings.Contains(html, "data-arhiva-nedostupna") || !strings.Contains(html, "Starija očitanja") {
		t.Error("stranica nema rečenicu da starija očitanja sad nisu dostupna")
	}
	// Excel izvoz nosi istu rečenicu i očitanje iz baze.
	wX1 := zovi("/readings/station/" + st.ID.String() + "/izvjesce.xlsx?pogled=sve")
	if wX1.Code != http.StatusOK {
		t.Fatalf("XLSX uz zatvorenu arhivu: %d", wX1.Code)
	}
	xlsxTxt := tekstXLSXArhive(t, wX1.Body.Bytes())
	if !strings.Contains(xlsxTxt, "Starija očitanja") || !strings.Contains(xlsxTxt, "234") {
		t.Error("Excel izvoz nema i rečenicu o nedostupnoj arhivi i očitanje iz baze")
	}

	// 3. Graf fragment (ShowGraf) ne ruši se uz zatvorenu arhivu (pogled=30 pokriva zaborav).
	wG := zovi("/readings/station/" + st.ID.String() + "/graf?pogled=30")
	if wG.Code != http.StatusOK {
		t.Fatalf("ShowGraf uz zatvorenu arhivu: %d", wG.Code)
	}
	if !strings.Contains(wG.Body.String(), "Starija očitanja") {
		t.Error("ShowGraf nema rečenicu o nedostupnoj arhivi")
	}

	// 4. Kad u bazi nema nijednog očitanja, stranica i Excel ne smiju reći da očitanja nema.
	if _, err := baza.Exec(`DELETE FROM readings WHERE station_id = ?`, st.ID.String()); err != nil {
		t.Fatal(err)
	}
	w2 := zovi("/readings/station/" + st.ID.String() + "?pogled=sve")
	if w2.Code != http.StatusOK {
		t.Fatalf("ShowHistory bez baze i bez arhive: %d", w2.Code)
	}
	if strings.Contains(w2.Body.String(), "Još nema očitanja na ovoj letvi.") {
		t.Error("stranica tvrdi da nema očitanja iako ih drži zatvorena arhiva")
	}
	wX2 := zovi("/readings/station/" + st.ID.String() + "/izvjesce.xlsx?pogled=sve")
	if wX2.Code != http.StatusOK {
		t.Fatalf("XLSX bez baze i bez arhive: %d", wX2.Code)
	}
	xlsxTxt2 := tekstXLSXArhive(t, wX2.Body.Bytes())
	if !strings.Contains(xlsxTxt2, "Starija očitanja") || strings.Contains(xlsxTxt2, "nema upisanih očitanja") {
		t.Error("Excel bez baze i bez arhive treba napomenu o arhivi, a ne 'nema upisanih očitanja'")
	}

	// 5. CSV izvoz staje s jasnom porukom (503) kad arhiva nije otvorena, a uvodOcitanja pokriva i DOCX.
	wCSV := zovi("/readings/station/" + st.ID.String() + "/izvoz.csv")
	if wCSV.Code != http.StatusServiceUnavailable || !strings.Contains(wCSV.Body.String(), "starija očitanja čuva arhiva vodostaja, a ona sad nije otvorena") {
		t.Errorf("CSV izvoz uz zatvorenu arhivu: %d %q", wCSV.Code, wCSV.Body.String())
	}
	if wCSV404 := zovi("/readings/station/" + uuid.NewString() + "/izvoz.csv"); wCSV404.Code != http.StatusNotFound {
		t.Errorf("CSV izvoz nepostojeće letve: %d", wCSV404.Code)
	}
	if wCSVBez := zovi("/readings/station/" + stBezSifre.ID.String() + "/izvoz.csv"); wCSVBez.Code != http.StatusOK {
		t.Errorf("CSV izvoz letve bez šifre: %d", wCSVBez.Code)
	}
	wErr := httptest.NewRecorder()
	greskaIzvozaOcitanja(wErr, errors.New("kvar baze"))
	if wErr.Code != http.StatusInternalServerError {
		t.Errorf("greskaIzvozaOcitanja za drugi kvar: %d", wErr.Code)
	}
	if doc := (IzvjesceLetve{Station: *st, Dio: izvjesceOcitanja, NapomenaArhive: porukaArhivaNedostupna}).Sastavi(); doc == nil {
		t.Error("DOCX izvješće očitanja s napomenom arhive vratilo nil")
	}
	if doc2 := (IzvjesceLetve{
		Station: *st, Dio: izvjesceOcitanja, NapomenaArhive: porukaArhivaNedostupna,
		Ocitanja: []models.Reading{
			{MeasuredAt: sad.Add(-2 * time.Hour), LevelCm: &cm, Level2Cm: &cm2, TempC: &temp, Source: models.ReadingSourceManual},
			{MeasuredAt: sad.Add(-3 * time.Hour), TempC: &temp, Source: models.ReadingSourceManual},
		},
	}).Sastavi(); doc2 == nil {
		t.Error("DOCX izvješće s očitanjima i napomenom arhive vratilo nil")
	}
	if w404 := zovi("/readings/station/" + uuid.NewString() + "/izvjesce.xlsx"); w404.Code != http.StatusNotFound {
		t.Errorf("XLSX nepostojeće letve: %d", w404.Code)
	}
	// Greška baze (tablica zaborava obrisana) u ShowGraf i podaciOcitanja
	if _, err := baza.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if wGErr := zovi("/readings/station/" + st.ID.String() + "/graf?pogled=7"); wGErr.Code != http.StatusInternalServerError {
		t.Errorf("ShowGraf uz kvar baze: %d", wGErr.Code)
	}
	if wHErr := zovi("/readings/station/" + st.ID.String()); wHErr.Code != http.StatusOK || !strings.Contains(wHErr.Body.String(), "trenutačno ne daju pročitati") {
		t.Errorf("ShowHistory uz kvar baze: %d", wHErr.Code)
	}
	// Vrati tablicu kako bi t.Cleanup prošao čisto
	if _, err := baza.Exec(`CREATE TABLE zaboravljena_javna (station_id TEXT, origin TEXT, od DATETIME, do_ DATETIME)`); err != nil {
		t.Fatal(err)
	}
}
