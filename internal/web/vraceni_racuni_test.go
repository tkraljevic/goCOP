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

// Popis računa kojima je nadogradnja vratila izmjenu vidi samo globalni
// administrator, i samo kad popisa ima
func TestVraceniRacuniNaOdrzavanjuBaze(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "racuni.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // samo testna baza
	if _, err := baza.Exec(`INSERT INTO vracene_izmjene_racuna (racun, ime, vraceno, pregledati, kad) VALUES
		('1', 'Ana Anić', 'osoba više nije globalni administrator, ostali podaci', 0, '2026-12-24 08:00:00+00:00'), ('2', 'Iva Ivić', '', 1, '2026-12-24 08:00:00+00:00')`); err != nil {
		t.Fatal(err)
	}
	stranica := predlozakStranice(t, "baza.html")
	iscrtaj := func(perms *models.UserPermissions, popis bool) string {
		t.Helper()
		podaci := DBMaintPageData{CurrentUser: adminIvic, Permissions: perms}
		if popis {
			podaci.Vraceni = vraceniRacuni(context.Background(), baza, perms)
		}
		var b bytes.Buffer
		if err := stranica.ExecuteTemplate(&b, "baza.html", podaci); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := iscrtaj(admin, true)
	for _, treba := range []string{`id="vraceni-racuni"`, "<td>24. 12. 2026.</td><td>Ana Anić</td><td>osoba više nije globalni administrator, ostali podaci</td>", "<td>Iva Ivić</td><td>Prava su potvrđena prema starijim podacima."} {
		if !strings.Contains(html, treba) {
			t.Errorf("na stranici nema %q", treba)
		}
	}
	if strings.Contains(iscrtaj(admin, false), "vraceni-racuni") {
		t.Error("prazan popis ne smije stajati na stranici")
	}
	if strings.Contains(iscrtaj(&models.UserPermissions{}, true), "Ana Anić") || vraceniRacuni(context.Background(), baza, nil) != nil {
		t.Error("popis vidi i tko nije globalni administrator")
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if popis := vraceniRacuni(context.Background(), baza, admin); len(popis) != 0 {
		t.Errorf("popis iz zatvorene baze: %+v", popis)
	}
}
