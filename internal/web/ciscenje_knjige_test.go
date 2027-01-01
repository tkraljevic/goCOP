package web

import (
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Neispravne zapise iz knjige briše samo globalni administrator, svojim
// očima, s ovog računala ili iz lokalne mreže (Odluke (30. 10. 2026.));
// ostali dobivaju 403, a knjiga ostaje ista
func TestCiscenjeKnjigeSamoNaRacunalu(t *testing.T) {
	_, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
	ruta := samoNaCvoru(zaKnjigu, http.HandlerFunc(h.HandleOcistiKnjigu))
	ubaciNeispravnu := func() {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES ('~', 'stations', 's1', 'drugi', '', 0, '{}', '2026-10-30T10:00:00Z', 1, '')`); err != nil {
			t.Fatal(err)
		}
	}
	brojNeispravnih := func() int {
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE version_id = '~'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ubaciNeispravnu()
	for _, x := range uvjetiRacunala(zaKnjigu) {
		w := httptest.NewRecorder()
		ruta.ServeHTTP(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, x.u))
		if x.poruka == "" {
			if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("success"), "Iz povijesti izmjena obrisana je 1 neispravna verzija") {
				t.Errorf("%s: %v", x.opis, upit)
			}
			if brojNeispravnih() != 0 {
				t.Errorf("%s: neispravna verzija je ostala", x.opis)
			}
			ubaciNeispravnu()
			continue
		}
		if w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != x.poruka {
			t.Errorf("%s: %d %q", x.opis, w.Code, w.Body.String())
		}
		if brojNeispravnih() != 1 {
			t.Errorf("%s: knjiga je promijenjena", x.opis)
		}
	}
	// zatvorena baza: greška se javlja, ništa se ne tvrdi da je obrisano
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	ruta.ServeHTTP(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
	if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("error"), "Povijest izmjena nije očišćena") {
		t.Errorf("zatvorena baza: %v", upit)
	}
}

// Poruka nakon brisanja neispravnih verzija mora slagati glagol i imenicu uz
// broj (1: obrisana je, 2–4: obrisane su, 0/5+: obrisano je), i kad obnova
// površine uspije i kad ne uspije.
func TestCiscenjeKnjigePorukePoBroju(t *testing.T) {
	_, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
	ubaci := func(n int) {
		t.Helper()
		for i := range n {
			if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
				VALUES (?, 'stations', ?, 'drugi', '', 0, '{}', '2026-10-30T10:00:00Z', 1, '')`,
				fmt.Sprintf("~%d", i), fmt.Sprintf("s%d", i)); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, c := range []struct {
		n     int
		zelim string
	}{
		{0, "Iz povijesti izmjena obrisano je 0 neispravnih verzija, a zapisi su obnovljeni."},
		{1, "Iz povijesti izmjena obrisana je 1 neispravna verzija, a zapisi su obnovljeni."},
		{2, "Iz povijesti izmjena obrisane su 2 neispravne verzije, a zapisi su obnovljeni."},
		{5, "Iz povijesti izmjena obrisano je 5 neispravnih verzija, a zapisi su obnovljeni."},
	} {
		ubaci(c.n)
		w := httptest.NewRecorder()
		h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
		_, upit := preusmjerenje(t, w)
		if got := upit.Get("success"); got != c.zelim {
			t.Errorf("n=%d: dobiveno %q, želim %q", c.n, got, c.zelim)
		}
	}

	// Kad ReplaySurface padne nakon brisanja 1 verzije, poruka greške također
	// slaže glagol s brojem.
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('019a0000-0000-7000-8000-000000000001', 'stations', 's-valjana', 'cop-osijek', '', 0, '{"code":"S1"}', '2026-10-30T10:00:00Z', 1, '')`); err != nil {
		t.Fatal(err)
	}
	ubaci(1)
	_, _, zatvorena := cvorZaUvoz(t, "cop-kvar")
	if err := zatvorena.Close(); err != nil {
		t.Fatal(err)
	}
	hKvar := &DBMaintHandler{db: func() *sql.DB { return zatvorena }, rec: rec}
	w := httptest.NewRecorder()
	hKvar.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
	_, upit := preusmjerenje(t, w)
	if got := upit.Get("error"); !strings.HasPrefix(got, "Obrisana je 1 neispravna verzija, ali zapisi se nisu obnovili iz povijesti izmjena:") {
		t.Errorf("greška obnove za n=1: %q", got)
	}
}

// Gumbi u podnožju kartica Administracije (.adm-dno) na uskim zaslonima
// (375 i 320 px) smiju prelomiti tekst u više redaka i ne smiju izlaziti iz
// okvira kartice.
func TestAdmDnoGumbiPrijelomNaMobitelu(t *testing.T) {
	css, err := fs.ReadFile(webassets.Files, "static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	for _, zeli := range []string{
		".adm-dno form { margin: 0; max-width: 100%; }",
		".adm-dno .btn { max-width: 100%; white-space: normal; text-align: center; }",
		".adm-dno .btn .icon { flex: none; }",
	} {
		if !strings.Contains(s, zeli) {
			t.Errorf("style.css nema pravilo %q", zeli)
		}
	}
}
