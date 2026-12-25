package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kad upis na dnevni list ne uspije, poruka ne kaže da je prijava upisana
func TestPorukaObjavePrijave(t *testing.T) {
	for _, c := range []struct {
		potpisana bool
		razlog    string
		want      string
	}{
		{false, "", "Prijava je objavljena i upisana na tvoj dnevni list."},
		{true, "", "Prijava je objavljena, elektronički potpisana tvojim ključem i upisana na tvoj dnevni list."},
		{false, "disk je pun.", "Prijava je objavljena, ali nije upisana na tvoj dnevni list. Upiši je na list pod „Posebna zapažanja”, a prijavu ne objavljuj ponovno. Razlog: disk je pun."},
		{true, "disk je pun", "Prijava je objavljena i elektronički potpisana tvojim ključem, ali nije upisana na tvoj dnevni list. Upiši je na list pod „Posebna zapažanja”, a prijavu ne objavljuj ponovno. Razlog: disk je pun."},
		{false, service.ListPrijavePredan, "Prijava je objavljena, ali nije upisana na tvoj dnevni list. List je već predan. Prijavu ne objavljuj ponovno, a rukovoditelja zamoli da je upiše u dnevnik."},
	} {
		if got := porukaObjavePrijave(c.potpisana, c.razlog); got != c.want {
			t.Errorf("%v %q:\n%s", c.potpisana, c.razlog, got)
		}
	}
}

// Letva koja se ne da vezati ne sakrije da je voda spremljena, a ostale letve
// se vežu. Poruka stoji na kartici vode, ne na obrascu.
func TestLetvaKojaSeNeDaVezatiUzSpremljenuVodu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "voda.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec, sse := ledger.New(baza, "proba"), service.NewSSEBroker()
	repo, letve := repository.NewWatercourseRepository(baza, rec), repository.NewStationRepository(baza, rec)
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, rec), sse)
	h := NewWatercoursesHandler(service.NewWatercourseService(repo), dionice, nil)
	h.stationService = service.NewStationService(letve, dionice, sse)
	bg := t.Context()
	for _, kod := range []string{"potok-prvi", "potok-drugi"} {
		if err := repo.CreateWatercourse(bg, &models.Watercourse{Code: kod, OfficialName: kod, Name: kod}); err != nil {
			t.Fatal(err)
		}
	}
	slobodna := &models.Station{ID: uuid.New(), Code: "slobodna", Name: "Slobodna"}
	tudja := &models.Station{ID: uuid.New(), Code: "zauzeta", Name: "Zauzeta", Watercourse: "potok-drugi", WatercourseCode: "potok-drugi"}
	for _, s := range []*models.Station{slobodna, tudja} {
		if err := letve.CreateStation(bg, s); err != nil {
			t.Fatal(err)
		}
	}
	spremi := func(naziv, ids string) string {
		r := httptest.NewRequest(http.MethodPost, "/api/watercourses/update", strings.NewReader(url.Values{"code": {"potok-prvi"}, "official_name": {naziv}, "name": {naziv}, "link_station_ids": {ids}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.HandleUpdateWatercourseAPI(w, r.WithContext(context.WithValue(bg, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})))
		return mustUnescape(w.Header().Get("Location"))
	}
	nema := uuid.NewString()
	const poruka = "/watercourses/potok-prvi?error=Izmjene vode su spremljene"
	if l := spremi("Novi naziv", `["`+tudja.ID.String()+`","`+slobodna.ID.String()+`"]`); l != poruka+" i na nju je vezana 1 letva, ali ova letva nije vezana: Zauzeta (već stoji na drugoj vodi; u izmjeni vode dodaj je ponovno)." {
		t.Error(l)
	}
	if v, err := repo.GetWatercourse(bg, "potok-prvi"); err != nil || v.Name != "Novi naziv" {
		t.Errorf("voda: %+v %v", v, err)
	}
	if s, err := letve.GetStationByID(bg, slobodna.ID); err != nil || s.WatercourseCode != "potok-prvi" {
		t.Errorf("letva poslije one koja nije vezana: %+v %v", s, err)
	}
	if l := spremi("Novi naziv", `["`+nema+`"]`); l != poruka+", ali ova letva nije vezana: jedna izabrana letva (program je ne može pročitati ili je više nema u registru)." {
		t.Error(l)
	}
	if l := spremi("Novi naziv", `["`+slobodna.ID.String()+`"]`); !strings.Contains(l, "success=") {
		t.Error(l)
	}
}
