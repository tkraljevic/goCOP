package web

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Popis zapisa s neispravnim vremenom na Održavanju baze vidi samo globalni
// administrator, dok ne potvrdi da ga je pregledao
func TestOdrzavanjeBazePopravljenaVremena(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := NewDBMaintHandler(func() *sql.DB { return baza }, rec, ps, func() string { return "" }, predlozakStranice(t, "baza.html"))
	for _, upit := range []string{
		`INSERT INTO users (id, username, password_hash, full_name, org_type, created_at, updated_at) VALUES ('r1', 'iva', '-', 'Iva Ivić', 'HRVATSKE_VODE', '2026-01-01', '2026-01-01')`,
		`INSERT INTO duties (id, user_id, title, role, scope_type, created_at, expires_at, is_active) VALUES
			('d1', 'r1', 'Zamjena', 'X', 'X', '2026-01-01', '2026-01-02T00:00:00Z', 1), ('d2', 'r1', 'Stalna', 'X', 'X', '2026-01-01', NULL, 1), ('d3', 'r1', 'Ukinuta', 'X', 'X', '2026-01-01', NULL, 0),
			('d4', 'r1', 'Čeka', 'X', 'X', '2026-01-01', '2026-01-02T00:00:00Z', 1), ('d5', 'r1', 'Čeka drugo', 'X', 'X', '2026-01-01', '2026-01-02T00:00:00Z', 1)`,
		`INSERT INTO prava_na_potvrdi (version_id, entity, entity_id, node_id, racun, promjene, otisak, stanje, stiglo) VALUES
			('v4', 'duties', 'd4', 'x', 'Iva', 'x', '', 'ceka', '2026-01-01'), ('v5', 'duties', 'd5', 'x', 'Iva', 'x', '', 'ceka', '2026-01-01')`,
		`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at) VALUES ('k1', 'x', '2026-01-01', 'nema napajanja', '2026-01-01', '2026-01-01')`,
		`INSERT INTO popravljena_vremena (tablica, zapis, letva, vrijednost, tko, vrijeme, kad) VALUES
			('users', 'r1', '', '', 'r1', '', '2026-01-01'), ('users', 'r2', '', '', 'r2', '', '2026-01-01'),
			('duties', 'd1', '', 'Zamjena', 'r1', '', '2026-01-01'), ('duties', 'd2', '', 'Stalna', 'r1', '', '2026-01-01'),
			('duties', 'd3', '', 'Ukinuta', 'r1', '', '2026-01-01'),
			('duties', 'd4', '', 'Čeka', 'r1', '10000-01-01', '2026-01-01'), ('duties', 'd5', '', 'Čeka drugo', 'r1', '', '2026-01-01'),
			('kvarovi_uredjaja', 'k1', 'Izmišljena letva', 'kvar uređaja: nema napajanja', 'Ana', '10000-01-01', '2026-01-01'),
			('vodocuvarski_listovi', 'l1', '', 'dnevni list za 10. 3. 2026.', 'Ana', '10000-01-01', '2026-01-01'),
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
		`<a href="/users/r1">Iva Ivić</a>`, "Otvori račun i provjeri je li aktivan", "Račun je u međuvremenu obrisan.",
		"Dužnost: Zamjena", `<a href="/users/duties/d1/edit">upiši novi rok</a>. To može globalni administrator.`,
		"Dužnost vrijedi.", "Dužnost je u međuvremenu ukinuta.",
		"Izmišljena letva: vodostaj 142 cm", "10000-01-01 04:30:00", "Zapis je maknut.",
		"Potvrdi prestanak na stranici", `<a href="/users/duties/d4/edit">upiši novi rok</a>`, "Promjena čeka potvrdu na stranici",
		"Kvar je i dalje označen, bez kraja.", "„Oznaka je pogrešna” i označi kvar ponovno", "<td>dnevni list za 10. 3. 2026.</td>", "Dnevni list je maknut. Vodočuvar ga treba ponovno upisati.",
		`action="/administracija/baza/popravljena-vremena"`,
	} {
		if !strings.Contains(html, mora) {
			t.Errorf("na stranici nema %q", mora)
		}
	}
	if strings.Contains(html, "Prava i lozinka su isti") || strings.Contains(html, `/users/duties/d5/edit`) {
		t.Error("stranica tvrdi što provjera nije pokazala")
	}
	// račun koji je kao u knjizi
	u := models.User{ID: uuid.New(), Username: "isti", FullName: "Isti Račun", PasswordHash: "h", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := repository.NewUserRepository(baza, rec).CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO popravljena_vremena (tablica, zapis, letva, vrijednost, tko, vrijeme, kad) VALUES ('users', ?, '', '', ?, '', '2026-01-01')`, u.ID.String(), u.ID.String()); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(stranica(kaoAdmin), "Popravljeno je samo vrijeme. Prava i lozinka su isti."); n != 1 {
		t.Errorf("rečenica o istim pravima stoji %d puta", n)
	}
	obican := kaoAdmin
	obican.perms = &models.UserPermissions{}
	if strings.Contains(stranica(obican), "Izmišljena letva") {
		t.Error("popis vidi i korisnik koji nije globalni administrator")
	}

	// dužnost koja je istekla samo na ovom računalu
	var b bytes.Buffer
	if err := predlozakStranice(t, "baza.html").Execute(&b, DBMaintPageData{Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Popravljeno: []repository.PopravljenZapis{
		{Tablica: "duties", Zapis: "d9", Vrijednost: "Zamjena", Stanje: repository.PopravljenoIsteklo, Drugdje: true}}}); err != nil {
		t.Fatal(err)
	}
	if html := b.String(); !strings.Contains(html, "na drugima može još vrijediti") || !strings.Contains(html, `<a href="/users/duties/d9/edit">upiši novi rok</a>`) {
		t.Error("na stranici ne piše da dužnost drugdje može još vrijediti")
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
