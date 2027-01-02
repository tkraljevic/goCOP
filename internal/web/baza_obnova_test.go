package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Obnova zapisa na stranici Održavanje baze ima tri različite poruke:
// obnovljeno sve, obnovljen dio (koliko i što je preskočeno), i nije obnovljeno
// ništa uz razlog — tada poruka ne smije tvrditi da su „neki zapisi preskočeni”.
func TestHandleReplayTriIshoda(t *testing.T) {
	pozovi := func(h *DBMaintHandler, admin bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/administracija/baza/obnovi", nil)
		if admin {
			r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
		}
		w := httptest.NewRecorder()
		h.HandleReplay(w, r)
		return w
	}

	t.Run("ne-administrator dobiva 403", func(t *testing.T) {
		_, rec, baza := cvorZaUvoz(t, "cop-proba-403")
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
		if w := pozovi(h, false); w.Code != http.StatusForbidden {
			t.Errorf("ne-administrator: kod %d, očekivano 403", w.Code)
		}
	})

	t.Run("obnovljeno sve", func(t *testing.T) {
		_, rec, baza := cvorZaUvoz(t, "cop-proba-sve")
		if _, err := rec.Record(context.Background(), baza, repository.EntitySectors, "SP-1",
			models.Sector{ID: "SP-1", Name: "Sektor Proba", Level: 2}); err != nil {
			t.Fatal(err)
		}
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
		w := pozovi(h, true)
		_, upit := preusmjerenje(t, w)
		if got, want := upit.Get("success"), "Zapisi su obnovljeni iz povijesti izmjena: 1 zapis."; got != want {
			t.Errorf("uspjeh: dobiveno %q, očekivano %q", got, want)
		}
		if errMsg := upit.Get("error"); errMsg != "" {
			t.Errorf("neočekivana greška: %q", errMsg)
		}
	})

	t.Run("obnovljen dio", func(t *testing.T) {
		dnevnik := dnevnikPrograma(t)
		_, rec, baza := cvorZaUvoz(t, "cop-proba-dio")
		if _, err := rec.Record(context.Background(), baza, repository.EntitySectors, "SP-1",
			models.Sector{ID: "SP-1", Name: "Sektor Proba", Level: 2}); err != nil {
			t.Fatal(err)
		}
		if _, err := rec.Record(context.Background(), baza, repository.EntitySettlements, "991001",
			models.Settlement{ID: 991001, MunicipalityID: 991999, CountyID: 991998, Name: "Proba Selo"}); err != nil {
			t.Fatal(err)
		}
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
		w := pozovi(h, true)
		_, upit := preusmjerenje(t, w)
		got := upit.Get("error")
		if !strings.HasPrefix(got, "Obnovljeno iz povijesti izmjena: 1 zapis, a neki su zapisi preskočeni. Razlog je u dnevniku programa.") ||
			!strings.Contains(dnevnik.String(), "settlements/991001") {
			t.Errorf("djelomična obnova: dobiveno %q", got)
		}
	})

	t.Run("stane prije prvog zapisa — zatvorena baza", func(t *testing.T) {
		_, rec, baza := cvorZaUvoz(t, "cop-proba-zatvorena")
		if err := baza.Close(); err != nil {
			t.Fatal(err)
		}
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
		w := pozovi(h, true)
		_, upit := preusmjerenje(t, w)
		got := upit.Get("error")
		if !strings.HasPrefix(got, "Nijedan zapis nije obnovljen iz povijesti izmjena. Razlog je u dnevniku programa.") {
			t.Errorf("ništa nije obnovljeno: dobiveno %q", got)
		}
		if strings.Contains(got, "neki su zapisi preskočeni") {
			t.Errorf("poruka ne smije tvrditi da su neki preskočeni: %q", got)
		}
	})

	t.Run("stane nakon čitanja knjige — kvar baze za upis", func(t *testing.T) {
		_, rec, baza := cvorZaUvoz(t, "cop-proba-knjiga")
		if _, err := rec.Record(context.Background(), baza, repository.EntitySectors, "SP-1",
			models.Sector{ID: "SP-1", Name: "Sektor Proba", Level: 2}); err != nil {
			t.Fatal(err)
		}
		_, _, zatvorena := cvorZaUvoz(t, "cop-proba-kvar")
		if err := zatvorena.Close(); err != nil {
			t.Fatal(err)
		}
		h := &DBMaintHandler{db: func() *sql.DB { return zatvorena }, rec: rec}
		w := pozovi(h, true)
		_, upit := preusmjerenje(t, w)
		got := upit.Get("error")
		if !strings.HasPrefix(got, "Nijedan zapis nije obnovljen iz povijesti izmjena. Razlog je u dnevniku programa.") {
			t.Errorf("kvar pri upisu: dobiveno %q", got)
		}
		if strings.Contains(got, "neki su zapisi preskočeni") {
			t.Errorf("poruka ne smije tvrditi da su neki preskočeni: %q", got)
		}
	})

	t.Run("jedini zapis ne prođe na površinu", func(t *testing.T) {
		dnevnik := dnevnikPrograma(t)
		_, rec, baza := cvorZaUvoz(t, "cop-proba-jedini")
		if _, err := rec.Record(context.Background(), baza, repository.EntitySettlements, "991001",
			models.Settlement{ID: 991001, MunicipalityID: 991999, CountyID: 991998, Name: "Proba Selo"}); err != nil {
			t.Fatal(err)
		}
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
		w := pozovi(h, true)
		_, upit := preusmjerenje(t, w)
		got := upit.Get("error")
		if !strings.HasPrefix(got, "Nijedan zapis nije obnovljen iz povijesti izmjena. Razlog je u dnevniku programa.") ||
			!strings.Contains(dnevnik.String(), "settlements/991001") {
			t.Errorf("jedini neuspjeli zapis: dobiveno %q", got)
		}
		if strings.Contains(got, "neki su zapisi preskočeni") || strings.Contains(got, "ostale jesu") {
			t.Errorf("poruka tvrdi da je dio prošao kad nije ništa: %q", got)
		}
	})
}
