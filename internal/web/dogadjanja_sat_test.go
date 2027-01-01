package web

import (
	"context"
	"encoding/json"
	"html"
	"html/template"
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

// Zapis napisan 5. 10. s oznakom 20 sati ispred (iza zapisa s računala kojem
// je sat bio naprijed) stoji pod 5. 10.: u razdoblju i izvozu za taj dan ga
// ima, za 6. 10. ga nema, a redci idu po vremenu koje uz njih piše.
func TestDogadjanjaPoVremenuKojePise(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-sat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	stations := repository.NewStationRepository(baza, rec)
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Prep: models.Threshold{Cm: cmP(300)}}
	if err := stations.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	ocitanje := func(sat, cm int, ispred time.Duration) ledger.Version {
		kad := time.Date(2026, 10, 5, sat, 0, 0, 0, models.Zagreb)
		oznaka := uuid.Must(uuid.NewV7())
		ms := uint64(kad.Add(ispred).UnixMilli())
		for i := range 6 {
			oznaka[i] = byte(ms >> (40 - 8*i))
		}
		rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: cmP(cm), Source: models.ReadingSourceManual, CreatedAt: kad}
		b, err := json.Marshal(rd)
		if err != nil {
			t.Fatal(err)
		}
		return ledger.Version{VersionID: oznaka.String(), Entity: repository.EntityReadings, EntityID: rd.ID.String(), NodeID: "teren",
			Payload: b, CreatedAt: kad.UTC(), SchemaVersion: ledger.SchemaVersion}
	}
	if _, err := rec.Apply(ctx, []ledger.Version{ocitanje(9, 409, 0), ocitanje(10, 410, 20*time.Hour), ocitanje(12, 412, 0)}); err != nil {
		t.Fatal(err)
	}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dogadjanja.html")...)
	if err != nil {
		t.Fatal(err)
	}
	ana := &models.User{ID: uuid.New(), FullName: "Ana Anić"}
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	zid := service.NewZidService(rec, nil, nil, nil, userRepo, stations, nil)
	h := NewDogadjanjaHandler(func() *service.ZidService { return zid }, users, tp)
	zovi := func(f http.HandlerFunc, putanja string) []byte {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, ana), contextKeyPerms, &models.UserPermissions{User: *ana, IsGlobalAdmin: true}))
		w := httptest.NewRecorder()
		f(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d\n%s", putanja, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	stranica := func(putanja string) string {
		t.Helper()
		return html.UnescapeString(string(zovi(h.ShowDogadjanja, putanja)))
	}
	izvoz := func(putanja string) string {
		t.Helper()
		redci, err := procitajXLSX(zovi(h.IzvoziDogadjanja, putanja))
		if err != nil {
			t.Fatal(err)
		}
		var sve []string
		for _, x := range redci {
			sve = append(sve, strings.Join(x, "|"))
		}
		return strings.Join(sve, "\n")
	}
	const dan, sutra = "?modul=ocitanja&od=2026-10-05&do=2026-10-05", "?modul=ocitanja&od=2026-10-06&do=2026-10-06"
	for opis, tekst := range map[string]string{
		"stranica": stranica("/dogadjanja" + dan), "izvoz": izvoz("/dogadjanja.xlsx" + dan),
		"stranica bez razdoblja": stranica("/dogadjanja?modul=ocitanja"),
	} {
		mjesto := []int{strings.Index(tekst, "+412 cm"), strings.Index(tekst, "+410 cm"), strings.Index(tekst, "+409 cm")}
		if mjesto[0] < 0 || mjesto[0] >= mjesto[1] || mjesto[1] >= mjesto[2] {
			t.Errorf("%s: redci za 5. 10. nisu 412, 410, 409 (mjesta %v)", opis, mjesto)
		}
	}
	for opis, tekst := range map[string]string{
		"stranica": stranica("/dogadjanja" + sutra), "izvoz": izvoz("/dogadjanja.xlsx" + sutra),
	} {
		if strings.Contains(tekst, "+410 cm") {
			t.Errorf("%s za 6. 10. ima zapis napisan 5. 10.", opis)
		}
	}
}
