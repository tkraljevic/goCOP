package web

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/models"
)

// Popis opozvanih dužnosti koje je nadogradnja ugasila vidi samo globalni
// administrator, i samo kad popisa ima. Osobe su izmišljene.
func TestOpozvaneDuznostiNaOdrzavanjuBaze(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "duznosti.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // samo testna baza
	if _, err := baza.Exec(`INSERT INTO opozvane_duznosti (id, ime, duznost, opozvano, glavna, kad) VALUES
		('1', 'Ana Anić', 'Vodočuvar, sektor B, BP 16', '2026-12-24 08:00:00+00:00', 'Strojar', '2027-01-21 08:00:00+00:00'),
		('2', 'Iva Ivić', 'Skladištar', '2026-11-02 08:00:00+00:00', '', '2027-01-21 08:00:00+00:00')`); err != nil {
		t.Fatal(err)
	}
	stranica := predlozakStranice(t, "baza.html")
	iscrtaj := func(perms *models.UserPermissions) string {
		t.Helper()
		var b bytes.Buffer
		if err := stranica.ExecuteTemplate(&b, "baza.html", DBMaintPageData{CurrentUser: adminIvic, Permissions: perms,
			Opozvane: opozvaneDuznosti(context.Background(), baza, perms)}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := iscrtaj(admin)
	for _, treba := range []string{`id="opozvane-duznosti"`, "<td>Ana Anić</td><td>Vodočuvar, sektor B, BP 16</td><td>24. 12. 2026.</td><td>Strojar</td>",
		"<td>Iva Ivić</td><td>Skladištar</td><td>2. 11. 2026.</td><td>ista kao prije</td>"} {
		if !strings.Contains(html, treba) {
			t.Errorf("na stranici nema %q", treba)
		}
	}
	if strings.Contains(iscrtaj(&models.UserPermissions{}), "Ana Anić") || opozvaneDuznosti(context.Background(), baza, nil) != nil {
		t.Error("popis vidi i tko nije globalni administrator")
	}
	if _, err := baza.Exec(`DELETE FROM opozvane_duznosti`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(iscrtaj(admin), "opozvane-duznosti") {
		t.Error("prazan popis ne smije stajati na stranici")
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if popis := opozvaneDuznosti(context.Background(), baza, admin); len(popis) != 0 {
		t.Errorf("popis iz zatvorene baze: %+v", popis)
	}
}
