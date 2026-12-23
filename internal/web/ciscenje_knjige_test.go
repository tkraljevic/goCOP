package web

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Neispravne zapise iz knjige briše samo globalni administrator, svojim
// očima, s ovog računala ili iz lokalne mreže (Odluke (30. 10. 2026.));
// ostali dobivaju 403, a knjiga ostaje ista
func TestCiscenjeKnjigeSamoNaRacunalu(t *testing.T) {
	p, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: p}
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
			if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("success"), "Iz knjige je obrisano 1 neispravna verzija") {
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
	if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("error"), "Knjiga nije očišćena") {
		t.Errorf("zatvorena baza: %v", upit)
	}
}

// Zapis s nemogućim datumom koji je u bazi stoji na popisu odbijenog svojim
// opisom, a nakon čišćenja ga odmah nema
func TestCiscenjeKnjigeOsvjeziPopisOdbijenog(t *testing.T) {
	p, rec, baza := cvorZaUvoz(t, "cop-primjer")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: p}
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('0190a000-0000-7000-8000-000000000151', 'stations', 's1', 'laptop-a', '', 0, '{}', '10000-01-01T04:30:00Z', 1, '')`); err != nil {
		t.Fatal(err)
	}
	p.PripremiRupe(t.Context())
	popis := func() []RedakOdbijenog {
		t.Helper()
		redovi, err := NewSyncHandler(p, nil).odbijenoZaStranicu(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return redovi
	}
	if r := popis(); len(r) != 1 || r[0].Sto != "zapis ostaje samo na ovom računalu" || r[0].Razlog != "zapis ima nemoguć datum nastanka" || r[0].Broj != 1 {
		t.Errorf("prije čišćenja: %+v", r)
	}
	w := httptest.NewRecorder()
	h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
	if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("success"), "Iz knjige je obrisano 1 neispravna verzija") {
		t.Errorf("čišćenje: %v", upit)
	}
	if r := popis(); len(r) != 0 {
		t.Errorf("poslije čišćenja: %+v", r)
	}
}

// Zapisi iz budućnosti s dva računala znače da prije kasni ovaj sat: gumb ne
// briše ništa, a poruka kaže što sat pokazuje i što treba napraviti
func TestCiscenjeKnjigeUzSatKojiKasni(t *testing.T) {
	_, rec, baza := cvorZaUvoz(t, "cop-primjer")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec}
	for i, autor := range []string{"laptop-a", "laptop-b"} {
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'stations', 's1', ?, '', 0, '{}', '2026-10-30T10:00:00Z', 1, '')`, "fffffffe-0000-7000-8000-00000000000"+string(rune('1'+i)), autor); err != nil {
			t.Fatal(err)
		}
	}
	prije := satRacunala(time.Now())
	w := httptest.NewRecorder()
	h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
	_, upit := preusmjerenje(t, w)
	poruka := upit.Get("error")
	if !strings.HasPrefix(poruka, "Ništa nije obrisano. ") || !strings.HasSuffix(poruka, " zatim ponovno pokreni program.") ||
		!strings.Contains(poruka, prije) && !strings.Contains(poruka, satRacunala(time.Now())) {
		t.Errorf("poruka %q", poruka)
	}
	if n, _, err := rec.NeispravneUKnjizi(t.Context(), time.Now(), 0); err != nil || n != 2 {
		t.Errorf("u knjizi je ostalo %d neispravnih (%v), očekivano 2", n, err)
	}
}

// Uz broj neispravnih zapisa i u potvrdi brisanja piše što pokazuje sat ovog
// računala; bez neispravnih nema ni gumba ni upozorenja
func TestBazaPokazujeSatUzNeispravneZapise(t *testing.T) {
	baza := predlozakStranice(t, "baza.html")
	const sat = "5. 10. 2026. u 10:00"
	for neispravnih, puta := range map[int]int{3: 2, 0: 0} {
		var b strings.Builder
		if err := baza.ExecuteTemplate(&b, "baza.html", DBMaintPageData{CurrentUser: adminIvic, Neispravnih: neispravnih, SatRacunala: sat,
			Permissions: &models.UserPermissions{User: *adminIvic, IsGlobalAdmin: true}}); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(b.String(), sat); n != puta {
			t.Errorf("uz %d neispravnih sat piše %d puta, očekivano %d", neispravnih, n, puta)
		}
	}
}

func TestSatRacunala(t *testing.T) {
	if got := satRacunala(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)); got != "5. 10. 2026. u 10:00" {
		t.Errorf("sat %q", got)
	}
}
