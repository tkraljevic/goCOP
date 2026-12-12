package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Redak dana uz nađeno ranije izdanje: dežurni označi dan s razlogom, dan
// tada nosi čip, tko i zašto, i „Makni oznaku”; tko ne smije pokretati
// prognozu vidi samo stanje. Dan uz događaj i prorijeđen dan nemaju gumba.
// Osobe su izmišljene.
func TestCuvanjeDanaNaPostavkama(t *testing.T) {
	put := bazaDvaIzdanja(t)
	h := rukovateljBaze(t, put)
	h.SetPostavke(predlozakPostavki(t))
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "glavna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // test je gotov
	oznake := repository.NewCuvaniDaniRepository(baza, ledger.New(baza, "probni"))
	h.SetCuvaniDani(func() *repository.CuvaniDaniRepository { return oznake })
	dezurni := &models.UserPermissions{IsGlobalAdmin: true}
	ana := &models.User{FullName: "Ana Anić"}
	sPravima := func(r *http.Request, p *models.UserPermissions) *http.Request {
		ctx := context.WithValue(r.Context(), contextKeyUser, ana)
		return r.WithContext(context.WithValue(ctx, contextKeyPerms, p))
	}
	stranica := func(upit string, p *models.UserPermissions) string {
		w := httptest.NewRecorder()
		h.ShowPostavke(w, sPravima(httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil), p))
		return w.Body.String()
	}
	posalji := func(rukovatelj http.HandlerFunc, obrazac url.Values) (string, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(obrazac.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rukovatelj(w, sPravima(r, dezurni))
		loc, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatalf("preusmjerenje: %v", err)
		}
		return loc.Path + "?" + loc.RawQuery, loc.Query().Get("success") + loc.Query().Get("error")
	}
	ima := func(html string, trebaju ...string) {
		t.Helper()
		for _, s := range trebaju {
			if !strings.Contains(html, s) {
				t.Errorf("stranica nema %q", s)
			}
		}
	}
	nema := func(html string, ne ...string) {
		t.Helper()
		for _, s := range ne {
			if strings.Contains(html, s) {
				t.Errorf("stranica ima %q", s)
			}
		}
	}
	const upit = "?dan=2026-10-05&sat=12"

	html := stranica(upit, dezurni)
	ima(html, "Dan 5. 10. 2026. · bez događaja", "Poslije ostaje jedno, osim ako dan označiš.",
		`href="/prognoze/postavke?dan=2026-10-05&amp;razlog=1&amp;sat=12#ranije"`, "Čuvaj cijeli dan")
	nema(html, "Dani označeni rukom", `action="/prognoze/postavke/cuvaj-dan"`)
	nema(stranica("", dezurni), `id="cuvanje-dana"`)

	html = stranica(upit+"&razlog=1", dezurni)
	ima(html, `action="/prognoze/postavke/cuvaj-dan"`, "Upiši zašto dan treba ostati cijeli; razlog vide svi.", `name="razlog"`,
		`href="/prognoze/postavke?dan=2026-10-05&amp;sat=12#ranije" class="btn btn-link">Odustani`)
	nema(stranica(upit+"&razlog=1", &models.UserPermissions{}), `action="/prognoze/postavke/cuvaj-dan"`, "Čuvaj cijeli dan")

	kamo, poruka := posalji(h.CuvajDan, url.Values{"dan": {"2026-10-05"}, "sat": {"12"}, "razlog": {"  "}})
	if !strings.Contains(kamo, "razlog=1") || poruka != "Dan nije označen: upiši zašto dan treba ostati cijeli." {
		t.Errorf("prazan razlog: %s %q", kamo, poruka)
	}
	kamo, poruka = posalji(h.CuvajDan, url.Values{"dan": {"2026-10-05"}, "sat": {"12"}, "razlog": {"usporedba s mađarskom prognozom"}})
	if kamo != "/prognoze/postavke?dan=2026-10-05&sat=12&success="+url.QueryEscape(poruka) || poruka != "Dan 5. 10. 2026. ostaje cijeli i nakon 90 dana, na svim računalima." {
		t.Errorf("oznaka: %s %q", kamo, poruka)
	}
	if o, err := oznake.Dan(context.Background(), "2026-10-05"); err != nil || o == nil || o.Oznacio != "Ana Anić" {
		t.Fatalf("oznaka nije upisana: %+v %v", o, err)
	}

	html = stranica(upit, dezurni)
	ima(html, `<span class="prog-dan-cip">označen rukom</span>`, "Označio Ana Anić",
		": usporedba s mađarskom prognozom. Jedino izdanje toga dana ostaje i nakon 90 dana, na svim računalima.",
		`action="/prognoze/postavke/makni-oznaku"`, "Dani označeni rukom (1)", "tko je označio i zašto; oznaku se može maknuti")
	nema(html, "Čuvaj cijeli dan")
	html = stranica(upit, &models.UserPermissions{})
	ima(html, "označen rukom", "Dani označeni rukom (1)")
	nema(html, "Makni oznaku", "oznaku se može maknuti")

	kamo, poruka = posalji(h.MakniOznakuDana, url.Values{"dan": {"2026-10-05"}})
	if !strings.HasPrefix(kamo, "/prognoze/postavke?") || poruka != "Oznaka dana 5. 10. 2026. je maknuta." {
		t.Errorf("micanje: %s %q", kamo, poruka)
	}
	if o, err := oznake.Dan(context.Background(), "2026-10-05"); err != nil || o != nil {
		t.Errorf("oznaka nije maknuta: %+v %v", o, err)
	}

	pdb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	if _, err := pdb.Exec(`INSERT INTO dani_dogadaja (dan, vrsta, izvor) VALUES ('2026-10-05', ?, '')`, prognoza.DogadajNiskaVoda); err != nil {
		t.Fatal(err)
	}
	ima(stranica(upit, dezurni), "Dan 5. 10. 2026. · niska voda", "Poslije ostaju četiri, osim ako dan označiš.")
	if _, err := pdb.Exec(`INSERT INTO dani_dogadaja_do (vrsta, dokle) VALUES ('prorjedjivanje', ?)`, satNovog); err != nil {
		t.Fatal(err)
	}
	html = stranica(upit, dezurni)
	ima(html, "Dan 5. 10. 2026. · prorijeđen", "Od dana je ostalo jedno izdanje; obrisana se ne vraćaju.")
	nema(html, "Čuvaj cijeli dan")
	if _, err := pdb.Exec(`INSERT INTO dani_dogadaja (dan, vrsta, izvor) VALUES ('2026-10-07', ?, '')`, prognoza.DogadajAkt); err != nil {
		t.Fatal(err)
	}
	html = stranica(upit, dezurni)
	ima(html, "Dan 5. 10. 2026. · uz događaj", "Jedino izdanje toga dana ostaje i nakon 90 dana.")
	nema(html, "Čuvaj cijeli dan")

	// Stanje dana koje se ne da pročitati: bez retka, a stranica radi.
	if _, err := pdb.Exec(`DROP TABLE dani_dogadaja`); err != nil {
		t.Fatal(err)
	}
	html = stranica(upit, dezurni)
	ima(html, "Pronađi izdanje")
	nema(html, `id="cuvanje-dana"`)
	_ = baza.Close() // glavna baza više ne radi
	nema(stranica(upit, dezurni), `id="cuvanje-dana"`, "Dani označeni rukom")
	if _, poruka := posalji(h.CuvajDan, url.Values{"dan": {"2026-10-06"}, "razlog": {"proba"}}); poruka != "Dan nije označen: greška u bazi. Pokušaj ponovno." {
		t.Errorf("oznaka na zatvorenoj bazi: %q", poruka)
	}
	if _, poruka := posalji(h.MakniOznakuDana, url.Values{"dan": {"2026-10-06"}}); poruka != "Oznaka nije maknuta zbog greške u bazi. Pokušaj ponovno." {
		t.Errorf("micanje na zatvorenoj bazi: %q", poruka)
	}

	if (&Server{}).cuvaniDani() != nil || (&Server{db: baza}).cuvaniDani() == nil {
		t.Error("oznake dana ne slijede glavnu bazu")
	}
	bez := NewPrognozeHandler(nil, nil, nil)
	if kamo, poruka := posalji(bez.CuvajDan, url.Values{"dan": {"2026-10-05"}, "razlog": {"proba"}}); kamo != "/prognoze/postavke?error="+url.QueryEscape(poruka) || !strings.Contains(poruka, "nema baze za oznake") {
		t.Errorf("bez baze oznaka: %s %q", kamo, poruka)
	}
	if _, poruka := posalji(bez.MakniOznakuDana, url.Values{"dan": {"2026-10-05"}}); !strings.Contains(poruka, "nema baze za oznake") {
		t.Errorf("micanje bez baze oznaka: %q", poruka)
	}
	if c := bez.cuvanjeDana(httptest.NewRequest(http.MethodGet, "/", nil), RanijiIzvoz{URL: "x"}, dezurni); c.Redak != nil || c.Oznaceni != nil {
		t.Errorf("bez baze oznaka: %+v", c)
	}
	bezCitaca := NewPrognozeHandler(nil, func() *CitacPrognoza { return nil }, nil)
	if red := bezCitaca.redakDana(context.Background(), oznake, RanijiIzvoz{Dan: "2026-10-05"}, true, false); red != nil {
		t.Errorf("bez baze prognoza: %+v", red)
	}
}

// Tekst retka dana ne ovisi o današnjem danu u testu: do kada se čuva i
// što se kaže kad je taj dan prošao, a prorjeđivanje dan još nije obradilo.
func TestTekstRetkaDana(t *testing.T) {
	sad := time.Date(2026, 12, 3, 9, 0, 0, 0, models.Zagreb)
	for _, x := range []struct {
		s            prognoza.StanjeDana
		dan          string
		smije, upis  bool
		stanje, opis string
	}{
		{prognoza.StanjeDana{Izdanja: 24}, "2026-10-28", true, false, "bez događaja",
			"Sva 24 izdanja čuvaju se do 26. 1. 2027. Poslije ostaje jedno, osim ako dan označiš."},
		{prognoza.StanjeDana{Izdanja: 25}, "2026-10-28", false, false, "bez događaja",
			"Svih 25 izdanja čuva se do 26. 1. 2027. Poslije ostaje jedno."},
		{prognoza.StanjeDana{Izdanja: 23, NiskaVoda: true}, "2026-08-01", true, true, "niska voda",
			"Sva 23 izdanja su još u bazi. Upiši zašto dan treba ostati cijeli; razlog vide svi."},
		{prognoza.StanjeDana{Izdanja: 4, NiskaVoda: true, Prorijedjen: true}, "2026-08-01", true, false, "prorijeđen",
			"Od dana je ostalo 4 izdanja; obrisana se ne vraćaju."},
	} {
		stanje, opis := opisRanijegDana(x.s, x.dan, sad, x.smije, x.upis)
		if stanje != x.stanje || opis != x.opis {
			t.Errorf("%+v: %q %q", x.s, stanje, opis)
		}
	}
	for n, treba := range map[int]string{1: "Jedino izdanje toga dana ostaje", 12: "Svih 12 izdanja ostaje", 22: "Sva 22 izdanja ostaju", 14: "Svih 14 izdanja ostaje"} {
		if got := izdanjaDana(n, "ostaje", "ostaju"); got != treba {
			t.Errorf("%d: %q", n, got)
		}
	}
	if datumDana("nije") != "nije" {
		t.Error("dan koji nije datum mijenja se")
	}
	if got := opisOznake(&models.CuvaniDan{Razlog: "val.", Oznaceno: sad}); got != "Označio netko 3. 12. 2026.: val." {
		t.Errorf("oznaka bez imena: %q", got)
	}
	if got := porukaOznake(models.ErrDugRazlog); got != "razlog je predug; najviše 500 znakova." {
		t.Errorf("dug razlog: %q", got)
	}
	if got := porukaOznake(errors.New("disk")); got != "greška u bazi. Pokušaj ponovno." {
		t.Errorf("nepoznata greška: %q", got)
	}
	for _, obrazac := range []url.Values{{"dan": {"nije"}, "sat": {"3"}}, {"dan": {"2026-10-05"}, "sat": {"24"}}, {"dan": {"2026-10-05"}, "sat": {"x"}}} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(obrazac.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if got := povratakIzObrasca(r, ""); got != "/prognoze/postavke#ranije" {
			t.Errorf("%v: %s", obrazac, got)
		}
	}
}

// Program poslužitelju daje glavnu bazu tek nakon što složi rute (NewServer,
// pa SetDatabase, kao u main.go). Uz nađeno izdanje ipak se vidi redak dana
// s „Čuvaj cijeli dan”, a dan se da označiti. Prije su oznake ostale bez baze.
func TestCuvanjeDanaKadBazaStigneNakonRuta(t *testing.T) {
	glavna, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "glavna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = glavna.Close() }) // test je gotov
	knjiga := ledger.New(glavna, "probni")
	userRepo := repository.NewUserRepository(glavna, knjiga)
	auth := service.NewAuthService(userRepo, repository.NewSessionRepository(glavna))
	users := service.NewUserService(userRepo, auth, service.NewSSEBroker())
	s, err := NewServer("", auth, users, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, SupportContact{}, nil, nil, nil, knjiga, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.SetDatabase(glavna, filepath.Join(t.TempDir(), "glavna.db"))
	c, err := OtvoriPrognoze(bazaDvaIzdanja(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	s.SetPrognoze(c)

	dezurni := &models.UserPermissions{IsGlobalAdmin: true}
	sPravima := func(r *http.Request) *http.Request {
		ctx := context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"})
		return r.WithContext(context.WithValue(ctx, contextKeyPerms, dezurni))
	}
	w := httptest.NewRecorder()
	s.prognozeH.ShowPostavke(w, sPravima(httptest.NewRequest(http.MethodGet, "/prognoze/postavke?dan=2026-10-05&sat=12", nil)))
	for _, treba := range []string{`id="cuvanje-dana"`, "Dan 5. 10. 2026. · bez događaja", "Čuvaj cijeli dan"} {
		if !strings.Contains(w.Body.String(), treba) {
			t.Errorf("stranica nema %q", treba)
		}
	}

	obrazac := url.Values{"dan": {"2026-10-05"}, "sat": {"12"}, "razlog": {"usporedba s mađarskom prognozom"}}
	r := httptest.NewRequest(http.MethodPost, "/prognoze/postavke/cuvaj-dan", strings.NewReader(obrazac.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	s.prognozeH.CuvajDan(w, sPravima(r))
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "success=") {
		t.Errorf("dan nije označen: %s", loc)
	}
	o, err := repository.NewCuvaniDaniRepository(glavna, knjiga).Dan(context.Background(), "2026-10-05")
	if err != nil || o == nil || o.Oznacio != "Ana Anić" {
		t.Errorf("oznaka nije u glavnoj bazi: %+v %v", o, err)
	}
}
