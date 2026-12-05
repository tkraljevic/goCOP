package web

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// uhvatiDnevnik preusmjeri dnevnik u međuspremnik do kraja testa
func uhvatiDnevnik(t *testing.T) *bytes.Buffer {
	t.Helper()
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	return &dnevnik
}

// Preglednik ode sa stranice Očitanja ili stranice letve prije nego što se
// učita: zahtjev je prekinut, a slanje stranice ne uspije. Zaglavlje se ne
// piše drugi put i u dnevniku nema ništa (na kućnom serveru stajala su tri
// retka: skokovi letvi, ispravci telemetrije i „superfluous
// response.WriteHeader call”).
func TestOcitanjaKadPreglednikOde(t *testing.T) {
	mux, donji, _, _ := stranicaKvara(t, nil)
	dnevnik := uhvatiDnevnik(t)
	admin := &models.User{ID: uuid.New(), Username: "uprava", FullName: "Uprava", IsGlobalAdmin: true, IsActive: true}
	ctx, prekini := context.WithCancel(context.Background())
	ctx = context.WithValue(ctx, contextKeyUser, admin)
	ctx = context.WithValue(ctx, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true, User: *admin})
	prekini()

	for _, putanja := range []string{"/readings", "/readings/station/" + donji.ID.String()} {
		dnevnik.Reset()
		w := &prekinutaVeza{zaglavlje: http.Header{}}
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, putanja, nil).WithContext(ctx))
		if w.statusa != 1 || dnevnik.Len() != 0 {
			t.Errorf("%s: zaglavlje poslano %d puta, dnevnik %q", putanja, w.statusa, dnevnik.String())
		}
	}
}

// Predložak koji padne usred iscrtavanja daje grešku 500 s porukom za
// čovjeka, bez pola stranice, i redak u dnevniku; ispravan ide cijeli, kao
// HTML.
func TestPosaljiStranicu(t *testing.T) {
	tmpl := template.Must(template.New("s").
		Funcs(template.FuncMap{"padni": func() (string, error) { return "", errors.New("namjerno pao") }}).
		Parse(`{{define "dobra"}}<p>{{.}}</p>{{end}}{{define "losa"}}<p>Početak</p>{{padni}}{{end}}`))
	dnevnik := uhvatiDnevnik(t)

	w := &zaglavljaOdgovora{ResponseRecorder: httptest.NewRecorder()}
	posaljiStranicu(w, tmpl, "losa", nil, "probna stranica")
	if w.Code != http.StatusInternalServerError || w.suvisno != 0 || strings.Contains(w.Body.String(), "Početak") ||
		!strings.Contains(w.Body.String(), porukaStraniceNeIde) || !strings.Contains(dnevnik.String(), "probna stranica: ") {
		t.Errorf("kod %d, suvišnih %d, tijelo %q, dnevnik %q", w.Code, w.suvisno, w.Body.String(), dnevnik.String())
	}

	w = &zaglavljaOdgovora{ResponseRecorder: httptest.NewRecorder()}
	posaljiStranicu(w, tmpl, "dobra", "Dalj", "probna stranica")
	if w.Code != http.StatusOK || w.Body.String() != "<p>Dalj</p>" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("kod %d, tijelo %q, vrsta %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
}
