package web

import (
	"database/sql"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	webassets "gocop/web"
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
	p, rec, baza := cvorZaUvoz(t, "cop-osijek")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: p}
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
		{0, "Iz povijesti izmjena obrisano je 0 neispravnih verzija."},
		{1, "Iz povijesti izmjena obrisana je 1 neispravna verzija."},
		{2, "Iz povijesti izmjena obrisane su 2 neispravne verzije."},
		{5, "Iz povijesti izmjena obrisano je 5 neispravnih verzija."},
	} {
		ubaci(c.n)
		w := httptest.NewRecorder()
		h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
		_, upit := preusmjerenje(t, w)
		if got := upit.Get("success"); !strings.HasPrefix(got, c.zelim) {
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
	hKvar := &DBMaintHandler{db: func() *sql.DB { return zatvorena }, rec: rec, peers: p}
	w := httptest.NewRecorder()
	hKvar.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", nil, kaoAdmin))
	_, upit := preusmjerenje(t, w)
	if got := upit.Get("error"); !strings.HasPrefix(got, "Obrisana je 1 neispravna verzija, ali zapisi nisu obnovljeni iz povijesti izmjena. Razlog je u dnevniku programa. Pokreni Obnovi zapise iz povijesti.") {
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
	if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get("success"), "Iz povijesti izmjena obrisana je 1 neispravna verzija") {
		t.Errorf("čišćenje: %v", upit)
	}
	if r := popis(); len(r) != 0 {
		t.Errorf("poslije čišćenja: %+v", r)
	}
}

// Kad sat ovog računala možda kasni, prvi klik ne briše ništa, nego uputi na
// podatke za provjeru sata. Briše tek zasebna potvrda da je sat točan.
func TestCiscenjeKnjigeUzSatKojiKasni(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "cop-primjer")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps, dbPath: func() string { return "" }, tmpl: predlozakStranice(t, "baza.html")}
	for i, autor := range []string{"laptop-a", "laptop-b"} {
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'stations', 's1', ?, '', 0, '{}', '2026-10-30T10:00:00Z', 1, '')`, "fffffffe-0000-7000-8000-00000000000"+string(rune('1'+i)), autor); err != nil {
			t.Fatal(err)
		}
	}
	klik := func(polja url.Values) url.Values {
		w := httptest.NewRecorder()
		h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", polja, kaoAdmin))
		put, upit := preusmjerenje(t, w)
		if put != "/administracija/baza" {
			t.Errorf("put %q", put)
		}
		return upit
	}
	stranica := func(upit url.Values, u uvjetiZahtjeva) string {
		w := httptest.NewRecorder()
		h.ShowMaintenance(w, zahtjevPostavki(http.MethodGet, "/administracija/baza?"+upit.Encode(), nil, u))
		return html.UnescapeString(w.Body.String())
	}
	ostalo := func(zelim int) {
		t.Helper()
		if n, _, err := rec.NeispravneUKnjizi(t.Context(), time.Now(), 0); err != nil || n != zelim {
			t.Errorf("u knjizi je %d neispravnih (%v), očekivano %d", n, err, zelim)
		}
	}
	const potvrda = `name="sat" value="tocan"`
	if strings.Contains(stranica(nil, kaoAdmin), potvrda) {
		t.Error("druga potvrda stoji i prije prvog klika")
	}
	upit := klik(nil)
	if e := upit.Get("error"); !strings.HasPrefix(e, "Ništa nije obrisano. ") || !strings.HasSuffix(e, "Što treba provjeriti, piše niže, u dijelu Povijest izmjena.") {
		t.Errorf("prvi klik: %v", upit)
	}
	ostalo(2)
	s := stranica(upit, kaoAdmin)
	b, err := rec.VerzijeIzBuducnosti(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, dio := range []string{potvrda, "Provjerio sam, sat je točan", "poslije toga: 2, od " + satRacunala(b.Od) + " do " + satRacunala(b.Do), "na računalima: laptop-a, laptop-b.",
		"Brisanjem nestaje i ono što je u njima upisano"} {
		if !strings.Contains(s, dio) {
			t.Errorf("na stranici nema %q", dio)
		}
	}
	if strings.Contains(stranica(upit, uvjetiZahtjeva{perms: &models.UserPermissions{}, adresa: adresaLokalno, korisnik: adminIvic}), "laptop-b") {
		t.Error("podatke vidi i tko nije globalni administrator")
	}
	for _, p := range []*models.UserPermissions{nil, {}} {
		var data DBMaintPageData
		data.Permissions = p
		if h.dodajProvjeruSata(httptest.NewRequest(http.MethodGet, "/administracija/baza?provjera=sat", nil), time.Now(), &data); data.ProvjeraSata != nil {
			t.Error("podaci za provjeru sata pripremljeni su i za nekoga tko nije globalni administrator")
		}
	}
	if upit := klik(url.Values{"sat": {"1"}}); upit.Get("error") == "" {
		t.Errorf("nepoznata potvrda: %v", upit)
	}
	ostalo(2)
	if upit := klik(url.Values{"sat": {"tocan"}}); !strings.HasPrefix(upit.Get("success"), "Iz povijesti izmjena obrisane su 2 neispravne verzije") {
		t.Errorf("drugi klik: %v", upit)
	}
	ostalo(0)
	if strings.Contains(stranica(upit, kaoAdmin), potvrda) {
		t.Error("potvrda stoji i kad nema što obrisati")
	}
	if _, err := baza.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stranica(upit, kaoAdmin), "Zapisi s vremenom iz budućnosti sada se ne mogu prikazati: "+popisSeNeCita) {
		t.Error("greška čitanja se ne vidi")
	}
}

// Kad je sat vraćen unatrag, a program nije ponovno pokrenut, stranica traži
// ponovno pokretanje: ne nudi brisanje, a zahtjev ne briše ništa ni uz
// potvrdu da je sat točan. Do pet minuta razlike ne smeta.
func TestCiscenjeKnjigeTraziPonovnoPokretanje(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "cop-primjer")
	var ispred time.Duration
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps, dbPath: func() string { return "" }, tmpl: predlozakStranice(t, "baza.html"),
		knjiga: func() time.Time { return time.Now().Add(ispred) }}
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('fffffffe-0000-7000-8000-000000000001', 'stations', 's1', 'laptop-a', '', 0, '{}', '2026-10-30T10:00:00Z', 1, '')`); err != nil {
		t.Fatal(err)
	}
	stranica := func() string {
		w := httptest.NewRecorder()
		h.ShowMaintenance(w, zahtjevPostavki(http.MethodGet, "/administracija/baza?provjera=sat", nil, kaoAdmin))
		return html.UnescapeString(w.Body.String())
	}
	brisi := func() url.Values {
		w := httptest.NewRecorder()
		h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", url.Values{"sat": {"tocan"}}, kaoAdmin))
		_, upit := preusmjerenje(t, w)
		return upit
	}
	const gumb, trazi = `action="/administracija/baza/ocisti-knjigu"`, "Najprije ponovno pokreni program."
	ispred = time.Hour
	if s := stranica(); strings.Contains(s, gumb) || !strings.Contains(s, trazi) {
		t.Error("stranica nudi brisanje ili ne traži ponovno pokretanje")
	}
	if upit := brisi(); !strings.Contains(upit.Get("error"), "ponovno pokreni program") {
		t.Errorf("brisanje prije ponovnog pokretanja: %v", upit)
	}
	if n, _, err := rec.NeispravneUKnjizi(t.Context(), time.Now(), 0); err != nil || n != 1 {
		t.Errorf("u knjizi je %d neispravnih (%v), očekivano 1", n, err)
	}
	ispred = 4 * time.Minute
	if s := stranica(); strings.Count(s, gumb) != 2 || strings.Contains(s, trazi) {
		t.Error("uz malu razliku stranica ne nudi brisanje i potvrdu")
	}
	if upit := brisi(); !strings.HasPrefix(upit.Get("success"), "Iz povijesti izmjena obrisana je 1 neispravna verzija. ") {
		t.Errorf("brisanje uz malu razliku: %v", upit)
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
