package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// PDF novog akta kaže „ključem računala” i „računalo …”, a ne „čvor”
// (Odluke (4. 12. 2026.))
func TestPDFAktaKljucemRacunala(t *testing.T) {
	kad := time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)
	a := &models.Akt{Cvor: "cop-osijek", KljucCvora: "javni-kljuc", Potpis: "potpis", OvjeraKod: "AB12", OvjerenoAt: &kad, Ovjerio: "Ana Anić"}
	if r := redakKljuca(a); r != "računalo cop-osijek · ključ "+a.OtisakKljuca() {
		t.Errorf("redak ključa: %q", r)
	}
	if r := redakKljuca(&models.Akt{Cvor: "cop-osijek"}); r != "računalo cop-osijek" {
		t.Errorf("redak bez ključa: %q", r)
	}
	tekst := tekstOvjere(a, models.DefaultTerms(), nil)
	if !strings.Contains(tekst, "potpisan je ključem računala cop-osijek (Ed25519, otisak ključa "+a.OtisakKljuca()+")") || strings.Contains(tekst, "čvor") {
		t.Errorf("tekst ovjere: %q", tekst)
	}
}

// izvornikOstajeBajtPoBajt: izvornik akta ovjerenog prije promjene teksta
// (s „ključem čvora”) program daje bajt po bajt kakav je spremljen, a ne
// crta ga iznova s novim tekstom
func izvornikOstajeBajtPoBajt(t *testing.T, ctx context.Context, repo *repository.AktiRepository, id string,
	zovi func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	iz, err := repo.GetIzvornik(ctx, id)
	if err != nil || iz == nil || len(iz.PDF) == 0 {
		t.Fatalf("ovjera nije spremila izvornik: %+v, %v", iz, err)
	}
	stari := []byte("%PDF-1.4\n% Sadržaj akta potpisan je ključem čvora cop-osijek\n%%EOF\n")
	if err := repo.SaveIzvornik(ctx, &repository.Izvornik{AktID: id, PDF: stari, Sazetak: iz.Sazetak, CreatedAt: iz.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	if w := zovi(http.MethodGet, "/akti/"+id+"/akt.pdf", nil); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), stari) {
		t.Errorf("PDF starog akta nije njegov izvornik: %d, %d bajtova", w.Code, w.Body.Len())
	}
	// pravi izvornik natrag, za provjere koje slijede
	if err := repo.SaveIzvornik(ctx, iz); err != nil {
		t.Fatal(err)
	}
}
