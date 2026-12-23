package web

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Popis zapisa s neispravnim vremenom na Održavanju baze vidi samo globalni
// administrator, dok ne potvrdi da ga je pregledao
func TestOdrzavanjeBazePopravljenaVremena(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := NewDBMaintHandler(func() *sql.DB { return baza }, rec, ps, func() string { return "" }, predlozakStranice(t, "baza.html"))
	for _, upit := range []string{
		`INSERT INTO users (id, username, password_hash, full_name, org_type, created_at, updated_at) VALUES ('r1', 'iva', '-', 'Iva Ivić', 'HRVATSKE_VODE', '2026-01-01', '2026-01-01')`,
		`INSERT INTO duties (id, user_id, title, role, scope_type, created_at, expires_at, is_active) VALUES
			('d1', 'r1', 'Zamjena', 'X', 'X', '2026-01-01', '2026-01-02T00:00:00Z', 1), ('d2', 'r1', 'Stalna', 'X', 'X', '2026-01-01', NULL, 1), ('d3', 'r1', 'Ukinuta', 'X', 'X', '2026-01-01', NULL, 0)`,
		`INSERT INTO popravljena_vremena (tablica, zapis, letva, vrijednost, tko, vrijeme, kad) VALUES
			('users', 'r1', '', '', 'r1', '', '2026-01-01'), ('users', 'r2', '', '', 'r2', '', '2026-01-01'),
			('duties', 'd1', '', 'Zamjena', 'r1', '', '2026-01-01'), ('duties', 'd2', '', 'Stalna', 'r1', '', '2026-01-01'),
			('duties', 'd3', '', 'Ukinuta', 'r1', '', '2026-01-01'),
			('readings', 'o1', 'Izmišljena letva', 'vodostaj 142 cm', 'Ana', '10000-01-01 04:30:00', '2026-01-01')`,
	} {
		if _, err := baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	stranica := func(u uvjetiZahtjeva) string {
		var b bytes.Buffer
		w := httptest.NewRecorder()
		w.Body = &b
		h.ShowMaintenance(w, zahtjevPostavki(http.MethodGet, "/administracija/baza", nil, u))
		return b.String()
	}
	html := stranica(kaoAdmin)
	for _, mora := range []string{
		`<a href="/users/r1">Iva Ivić</a>`, "Prava i lozinka su isti.", "Račun je u međuvremenu obrisan.",
		"Dužnost: Zamjena", `<a href="/users/duties/d1/edit">upiši novi rok</a>. To može globalni administrator.`,
		"Dužnost vrijedi.", "Dužnost je u međuvremenu ukinuta.",
		"Izmišljena letva: vodostaj 142 cm", "10000-01-01 04:30:00", "Zapis je maknut.",
		`action="/administracija/baza/popravljena-vremena"`,
	} {
		if !strings.Contains(html, mora) {
			t.Errorf("na stranici nema %q", mora)
		}
	}
	obican := kaoAdmin
	obican.perms = &models.UserPermissions{}
	if strings.Contains(stranica(obican), "Izmišljena letva") {
		t.Error("popis vidi i korisnik koji nije globalni administrator")
	}

	potvrdi := func() (uspjeh, greska string) {
		w := httptest.NewRecorder()
		h.HandlePopravljenoPregledano(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/popravljena-vremena", nil, kaoAdmin))
		_, upit := preusmjerenje(t, w)
		return upit.Get("success"), upit.Get("error")
	}
	if uspjeh, _ := potvrdi(); uspjeh == "" || strings.Contains(stranica(kaoAdmin), "popravljena-vremena") {
		t.Errorf("nakon potvrde popis je ostao (%q)", uspjeh)
	}
	if _, err := baza.Exec(`DROP TABLE popravljena_vremena`); err != nil {
		t.Fatal(err)
	}
	if _, greska := potvrdi(); !strings.HasPrefix(greska, "Potvrda nije spremljena") {
		t.Errorf("greška potvrde: %q", greska)
	}
	if !strings.Contains(stranica(kaoAdmin), "Popis zapisa s neispravnim vremenom nije pročitan") {
		t.Error("greška čitanja popisa nije na stranici")
	}
}
