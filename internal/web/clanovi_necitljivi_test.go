package web

// Popis članova kad se članstva ne daju pročitati: jedno računalo s
// pokvarenim zapisom ostaje na popisu i piše zašto ne vrijedi, a kad se ne da
// pročitati cijeli popis, stranica to kaže umjesto da bude prazna.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
)

func TestPostavkeKadSeClanstvaNeCitaju(t *testing.T) {
	put := filepath.Join(t.TempDir(), "ured.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	cvor, err := peers.LoadNode(put, "cop-osijek", "Ured", "test")
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-osijek")
	ured, err := peers.NewService(baza, rec, cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ured.CreateNetwork(context.Background(), "Probna"); err != nil {
		t.Fatal(err)
	}
	h := NewSettingsHandler(ured, rec, predlozakStranice(t, "settings.html"))
	stranica := func() string {
		t.Helper()
		ctx := context.WithValue(context.Background(), contextKeyUser, adminIvic)
		ctx = context.WithValue(ctx, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})
		w := httptest.NewRecorder()
		h.ShowSettings(w, httptest.NewRequest(http.MethodGet, "/settings", nil).WithContext(ctx))
		if w.Code != http.StatusOK {
			t.Fatalf("stranica: %d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	const (
		cijeli = "Popis članova mreže se ne da pročitati."
		jedan  = "zapis njegova članstva se ne da pročitati; ako se ne može spojiti, ponovno ga primi u mrežu"
	)
	for _, x := range []struct {
		upit string
		ima  []string
		bez  []string
	}{
		{`SELECT 1`, []string{"(ovo računalo)"}, []string{cijeli, jedan}},
		{`INSERT INTO memberships (node_id, public_key, network, issued_by, issued_at, expires_at, signature, created_at)
			VALUES ('laptop-x', 'k', 'n', 'i', 'jučer', 'jučer', 's', 'jučer')`, []string{"(ovo računalo)", "laptop-x", jedan}, []string{cijeli}},
		{`DROP TABLE memberships`, []string{cijeli}, []string{jedan}},
	} {
		if _, err := baza.Exec(x.upit); err != nil {
			t.Fatal(err)
		}
		html := stranica()
		for _, s := range x.ima {
			if !strings.Contains(html, s) {
				t.Errorf("%.40s: nema %q", x.upit, s)
			}
		}
		for _, s := range x.bez {
			if strings.Contains(html, s) {
				t.Errorf("%.40s: piše %q", x.upit, s)
			}
		}
	}
}
