package web

import (
	"bytes"
	"context"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad preveliki zahtjev dolazi iz obrasca u pregledniku, odgovor je stranica
// programa s izbornikom, porukom i sigurnom poveznicom natrag (status 413),
// bez čitanja cijelog tijela. Skripta i alat dobivaju običan tekst kao dosad.
func TestPrevelikoTijeloIzObrascaVracaStranicuSIzbornikom(t *testing.T) {
	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /obicna", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(s.rokovi(s.mux))
	defer srv.Close()

	// 1. Zahtjev iz obrasca u pregledniku s istog poslužitelja
	veliko := bytes.Repeat([]byte("a"), najveceTijelo+64)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/obicna", bytes.NewReader(veliko))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Referer", srv.URL+"/stations/new")
	odg, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	tijelo, err := io.ReadAll(odg.Body)
	if err != nil {
		t.Fatal(err)
	}
	odg.Body.Close()
	html := string(tijelo)
	if odg.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, želim 413", odg.StatusCode)
	}
	if !strings.Contains(odg.Header.Get("Content-Type"), "text/html") {
		t.Errorf("Content-Type %q, želim text/html", odg.Header.Get("Content-Type"))
	}
	for _, mora := range []string{`id="main-nav"`, "Zahtjev je prevelik: najviše 2 MB.", `href="/stations/new"`} {
		if !strings.Contains(html, mora) {
			t.Errorf("stranica 413 nema %q", mora)
		}
	}

	// 2. Vanjski Referer nikad ne smije ući u poveznicu natrag
	reqVanjski, err := http.NewRequest(http.MethodPost, srv.URL+"/obicna", bytes.NewReader(veliko))
	if err != nil {
		t.Fatal(err)
	}
	reqVanjski.Header.Set("Accept", "text/html")
	reqVanjski.Header.Set("Sec-Fetch-Mode", "navigate")
	reqVanjski.Header.Set("Referer", "https://zlo.example/zamka")
	odgV, err := http.DefaultClient.Do(reqVanjski)
	if err != nil {
		t.Fatal(err)
	}
	bV, err := io.ReadAll(odgV.Body)
	if err != nil {
		t.Fatal(err)
	}
	odgV.Body.Close()
	if strings.Contains(string(bV), "zlo.example") {
		t.Errorf("vanjska adresa prošla je u poveznicu natrag: %s", bV)
	}

	// 3. Zahtjev skripte (fetch) dobiva običan tekst kao dosad
	reqFetch, err := http.NewRequest(http.MethodPost, srv.URL+"/obicna", bytes.NewReader(veliko))
	if err != nil {
		t.Fatal(err)
	}
	reqFetch.Header.Set("Accept", "*/*")
	reqFetch.Header.Set("Sec-Fetch-Mode", "same-origin")
	odgF, err := http.DefaultClient.Do(reqFetch)
	if err != nil {
		t.Fatal(err)
	}
	bF, err := io.ReadAll(odgF.Body)
	if err != nil {
		t.Fatal(err)
	}
	odgF.Body.Close()
	if odgF.StatusCode != http.StatusRequestEntityTooLarge || strings.Contains(odgF.Header.Get("Content-Type"), "text/html") {
		t.Errorf("fetch: status %d, ct %q, tijelo %q", odgF.StatusCode, odgF.Header.Get("Content-Type"), bF)
	}
}

// brojacCitaca mjeri koliko je bajtova poslužitelj stvarno pročitao iz tijela
type brojacCitaca struct {
	preostalo int64
	procitano atomic.Int64
}

func (b *brojacCitaca) Read(p []byte) (int, error) {
	if b.preostalo <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > b.preostalo {
		n = b.preostalo
	}
	for i := int64(0); i < n; i++ {
		p[i] = 'x'
	}
	b.preostalo -= n
	b.procitano.Add(n)
	return int(n), nil
}

// Kad je tijelo preveliko, poslužitelj ga ne smije pročitati do kraja.
func TestPrevelikoTijeloSeNeCitaDoKraja(t *testing.T) {
	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /obicna", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// S poznatim Content-Length: 0 pročitanih bajtova
	citac := &brojacCitaca{preostalo: najveceTijelo + 4<<20}
	r := httptest.NewRequest(http.MethodPost, "http://example.test/obicna", citac)
	r.ContentLength = najveceTijelo + 4<<20
	r.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	s.rokovi(s.mux).ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, želim 413", w.Code)
	}
	if citac.procitano.Load() != 0 {
		t.Errorf("poslužitelj je pročitao %d bajtova umjesto 0", citac.procitano.Load())
	}

	// Bez poznatog Content-Length (MaxBytesReader): zaustavlja se na granici
	citac2 := &brojacCitaca{preostalo: najveceTijelo + 4<<20}
	r2 := httptest.NewRequest(http.MethodPost, "http://example.test/obicna", citac2)
	r2.ContentLength = -1
	w2 := httptest.NewRecorder()
	s.rokovi(s.mux).ServeHTTP(w2, r2)
	if citac2.procitano.Load() > najveceTijelo+1024 {
		t.Errorf("poslužitelj je pročitao %d bajtova (preko granice %d)", citac2.procitano.Load(), najveceTijelo)
	}
}

// Nečitljiv obrazac na rutama letve i vodnog tijela pregledniku vraća
// stranicu programa s izbornikom, porukom i poveznicom natrag (status 400),
// a skripti običan tekst.
func TestNecitljivObrazacLetveIVodeVracaStranicu(t *testing.T) {
	admin := &models.User{ID: uuid.New(), FullName: "Admin", IsGlobalAdmin: true, IsActive: true}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *admin}
	stH := &StationsHandler{}
	wH := &WatercoursesHandler{}

	for _, s := range []struct {
		ime    string
		fn     http.HandlerFunc
		put    string
		ref    string
		tijelo string
	}{
		{"nova letva nečitljiv obrazac", stH.HandleCreateStationAPI, "/api/stations/create", "/stations/new", "name=%zz"},
		{"izmjena letve nečitljiv obrazac", stH.HandleUpdateStationAPI, "/api/stations/update", "/stations/abc/edit", "id=%zz"},
		{"izmjena letve loš id", stH.HandleUpdateStationAPI, "/api/stations/update", "/stations/abc/edit", "id=nije-uuid"},
		{"nova voda nečitljiv obrazac", wH.HandleCreateWatercourseAPI, "/api/watercourses/create", "/watercourses/new", "name=%zz"},
		{"izmjena vode nečitljiv obrazac", wH.HandleUpdateWatercourseAPI, "/api/watercourses/update", "/watercourses/drava/edit", "code=%zz"},
		{"izmjena vode bez šifre", wH.HandleUpdateWatercourseAPI, "/api/watercourses/update", "/watercourses/drava/edit", "name=Drava"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://example.test"+s.put, strings.NewReader(s.tijelo))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Accept", "text/html")
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r.Header.Set("Referer", "http://example.test"+s.ref)
			r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, admin), contextKeyPerms, perms))
			w := httptest.NewRecorder()
			s.fn(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status %d, želim 400", w.Code)
			}
			if !strings.Contains(w.Header().Get("Content-Type"), "text/html") {
				t.Errorf("Content-Type %q, želim text/html", w.Header().Get("Content-Type"))
			}
			html := w.Body.String()
			if !strings.Contains(html, `id="main-nav"`) || !strings.Contains(html, `href="`+s.ref+`"`) {
				t.Errorf("nedostaje izbornik ili poveznica natrag %q", s.ref)
			}

			// Skripta dobiva običan tekst 400
			rAPI := httptest.NewRequest(http.MethodPost, "http://example.test"+s.put, strings.NewReader(s.tijelo))
			rAPI.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rAPI = rAPI.WithContext(context.WithValue(context.WithValue(rAPI.Context(), contextKeyUser, admin), contextKeyPerms, perms))
			wAPI := httptest.NewRecorder()
			s.fn(wAPI, rAPI)
			if wAPI.Code != http.StatusBadRequest || strings.Contains(wAPI.Header().Get("Content-Type"), "text/html") {
				t.Errorf("skripta: status %d ct %q", wAPI.Code, wAPI.Header().Get("Content-Type"))
			}
		})
	}
}

// Kad MaxBytesReader prekine čitanje obrasca letve ili vode (tijelo bez
// Content-Length koje prelazi granicu), preglednik dobije stranicu 413.
func TestMaxBytesErrorUObrascuLetveIVode(t *testing.T) {
	admin := &models.User{ID: uuid.New(), FullName: "Admin", IsGlobalAdmin: true, IsActive: true}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *admin}
	stH := &StationsHandler{}
	wH := &WatercoursesHandler{}

	for _, s := range []struct {
		ime string
		fn  http.HandlerFunc
		put string
	}{
		{"letva", stH.HandleCreateStationAPI, "/api/stations/create"},
		{"voda", wH.HandleCreateWatercourseAPI, "/api/watercourses/create"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			tijelo := "name=" + strings.Repeat("a", 512)
			r := httptest.NewRequest(http.MethodPost, "http://example.test"+s.put, strings.NewReader(tijelo))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Accept", "text/html")
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, admin), contextKeyPerms, perms))
			w := httptest.NewRecorder()
			r.Body = http.MaxBytesReader(w, r.Body, 128)
			s.fn(w, r)
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d, želim 413", w.Code)
			}
			if w.Header().Get("Connection") != "close" {
				t.Errorf("Connection %q, želim close", w.Header().Get("Connection"))
			}
			if !strings.Contains(w.Body.String(), `id="main-nav"`) {
				t.Error("stranica 413 nema izbornik")
			}
		})
	}
}

// Prijavljena osoba na 413 iz sloja rokova (prije authMiddlewarea) dobije
// svoj izbornik na temelju sesijskog kolačića.
func TestPrevelikoTijeloCuvaIzbornikPrijavljenog(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "greska.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	korisnici := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(korisnici, repository.NewSessionRepository(baza))
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	hash, err := auth.HashPassword("lozinka-proba-123")
	if err != nil {
		t.Fatal(err)
	}
	u := &models.User{Username: "pperic", FullName: "Pero Perić", PasswordHash: hash, IsActive: true, IsGlobalAdmin: true, OrgType: models.OrgHrvatskeVode}
	if err := korisnici.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	sesija, _, err := auth.Login("pperic", "lozinka-proba-123", "192.168.1.50", "test")
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{
		mux:           http.NewServeMux(),
		authService:   auth,
		moduleService: moduli,
	}
	s.mux.HandleFunc("POST /api/stations/create", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	citac := &brojacCitaca{preostalo: najveceTijelo + 64}
	req := httptest.NewRequest(http.MethodPost, "http://example.test/api/stations/create", citac)
	req.ContentLength = najveceTijelo + 64
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Referer", "http://example.test/stations/new")
	req.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija.ID.String()})
	w := httptest.NewRecorder()
	s.rokovi(s.mux).ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, želim 413", w.Code)
	}
	html := w.Body.String()
	for _, mora := range []string{`id="main-nav"`, `action="/logout"`, `href="/stations/new"`} {
		if !strings.Contains(html, mora) {
			t.Errorf("stranica 413 za prijavljenog nema %q", mora)
		}
	}

	// Nevaljani ili odsutni kolačići vraćaju zahtjev bez prijave, bez greške
	for _, c := range []*http.Cookie{
		nil,
		{Name: imeKolacicaSesije, Value: "nije-uuid"},
		{Name: imeKolacicaSesije, Value: uuid.NewString()},
	} {
		r2 := httptest.NewRequest(http.MethodPost, "http://example.test/api/stations/create", nil)
		if c != nil {
			r2.AddCookie(c)
		}
		if got := s.kontekstIzKolacica(r2); got.Context().Value(contextKeyUser) != nil {
			t.Errorf("kolačić %v ne smije dati korisnika", c)
		}
	}

	// Server bez moduleService i dalje napuni korisnika iz kolačića
	sBezModula := &Server{authService: auth}
	if got := sBezModula.kontekstIzKolacica(req); got.Context().Value(contextKeyUser) == nil {
		t.Error("kontekstIzKolacica bez moduleService mora postaviti korisnika")
	}

	// Server s unaprijed učitanim predloškom vraća taj predložak
	tGreska := zadaniPredlozakGreske()
	s.templates = map[string]*template.Template{"greska_zahtjeva.html": tGreska}
	if s.predlozakGreske() != tGreska {
		t.Error("predlozakGreske nije vratio predložak iz mape poslužitelja")
	}
}

// obrazacUPregledniku odbija nil, JSON i XHR zahtjeve; posaljiGreskuZahtjeva
// pada natrag na običan tekst kad zahtjev nije iz obrasca ili predložak zakaže.
func TestObrazacUPreglednikuIFallbackGreske(t *testing.T) {
	if obrazacUPregledniku(nil) {
		t.Error("nil ne smije biti obrazac u pregledniku")
	}
	rJSON := httptest.NewRequest(http.MethodPost, "/obicna", nil)
	rJSON.Header.Set("Content-Type", "application/json")
	rJSON.Header.Set("Accept", "text/html")
	if obrazacUPregledniku(rJSON) {
		t.Error("JSON zahtjev ne smije biti obrazac u pregledniku")
	}
	rXHR := httptest.NewRequest(http.MethodPost, "/obicna", nil)
	rXHR.Header.Set("X-Requested-With", "XMLHttpRequest")
	rXHR.Header.Set("Accept", "text/html")
	if obrazacUPregledniku(rXHR) {
		t.Error("XHR zahtjev ne smije biti obrazac u pregledniku")
	}

	// Non-browser zahtjev kroz posaljiGreskuZahtjeva dobiva običan tekst
	wPlain := httptest.NewRecorder()
	posaljiGreskuZahtjeva(wPlain, rXHR, nil, http.StatusBadRequest, "Naslov", "Poruka.", "", "/")
	if wPlain.Code != http.StatusBadRequest || strings.Contains(wPlain.Header().Get("Content-Type"), "text/html") {
		t.Errorf("XHR fallback: status %d ct %q", wPlain.Code, wPlain.Header().Get("Content-Type"))
	}

	// Neispravan predložak (bez base.html) pada na običan tekst
	rForm := httptest.NewRequest(http.MethodPost, "/obicna", nil)
	rForm.Header.Set("Accept", "text/html")
	rForm.Header.Set("Sec-Fetch-Mode", "navigate")
	wKvar := httptest.NewRecorder()
	pokvaren := template.Must(template.New("drugi").Parse("x"))
	posaljiGreskuZahtjeva(wKvar, rForm, pokvaren, http.StatusRequestEntityTooLarge, "Naslov", "Preveliko.", "", "/")
	if wKvar.Code != http.StatusRequestEntityTooLarge || !strings.Contains(wKvar.Body.String(), "Preveliko.") {
		t.Errorf("kvar predloška: status %d tijelo %q", wKvar.Code, wKvar.Body.String())
	}
}

// granicaDatoteke čita broj iz jedinog izvora (pravilaRuta), i za točne puteve
// i za uzorke s promjenjivim segmentima ({id}).
func TestGranicaDatotekeIzPravilaRuta(t *testing.T) {
	for _, s := range []struct {
		put  string
		zeli int64
	}{
		{"/administracija/karte/ikona", models.NajvecaIkonaSVG},
		{"/administracija/nazivi", models.LogoMaxBytes},
		{"/prijava-greske", models.NajvecaSlikaPrijave},
		{"/organizacija/uvoz?vrsta=1#vrh", 4 << 20},
		{"/akti/1234/sken", 32 << 20},
		{"/akti/{id}/zamjena-skena", 32 << 20},
		{"/readings/station/abc/ocitanja/uvoz", 32 << 20},
		{"/readings/structure/abc/ocitanja/uvoz", 32 << 20},
		{"/stations/abc/paket/pregled", najveciPaket},
		{"/profile/potpis", 10 << 20},
		{"/administracija/baza/uvoz/ugradi", najveceTijelo},
		{"/postavljanje/potvrda", najveceTijelo},
	} {
		if got := granicaDatoteke(s.put); got != s.zeli {
			t.Errorf("granicaDatoteke(%q) = %d, želim %d", s.put, got, s.zeli)
		}
	}
}

var reMultipartObrazac = regexp.MustCompile(`(?s)<form\b[^>]*enctype="multipart/form-data"[^>]*>.*?</form>`)

// Svaki obrazac koji šalje datoteku mora nositi data-max-datoteka iz
// granicaDatoteke, da granica stoji na jednom mjestu.
func TestObrasciSDatotekomImajuGranicu(t *testing.T) {
	unosi, err := fs.ReadDir(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	pronadjeno := 0
	for _, u := range unosi {
		if u.IsDir() || !strings.HasSuffix(u.Name(), ".html") {
			continue
		}
		b, err := fs.ReadFile(webassets.Files, "templates/"+u.Name())
		if err != nil {
			t.Fatal(err)
		}
		sadrzaj := string(b)
		for _, obrazac := range reMultipartObrazac.FindAllString(sadrzaj, -1) {
			if !strings.Contains(obrazac, `type="file"`) {
				continue
			}
			pronadjeno++
			otvaranje, _, _ := strings.Cut(obrazac, ">")
			if !strings.Contains(otvaranje, `data-max-datoteka="{{granicaDatoteke`) {
				t.Errorf("%s: obrazac s datotekom nema data-max-datoteka iz granicaDatoteke: %s", u.Name(), otvaranje)
			}
		}
	}
	if pronadjeno < 20 {
		t.Errorf("pronađeno samo %d obrazaca s datotekom, očekujem bar 20", pronadjeno)
	}
	base, err := fs.ReadFile(webassets.Files, "templates/base.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(base), `class="pg-slika-ulaz" type="file" name="slika" accept="image/png,image/jpeg,image/webp" data-max-datoteka="{{granicaDatoteke "/prijava-greske"}}"`) {
		t.Error("base.html: .pg-slika-ulaz mora čitati granicu preko granicaDatoteke")
	}
}

// Provjera veličine datoteke u pregledniku (provjera-datoteke.js) mora raditi
// pod Nodeom na lažnom DOM-u.
func TestProvjeraDatotekeUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	skripta, err := fs.ReadFile(webassets.Files, "static/js/provjera-datoteke.js")
	if err != nil {
		t.Fatal(err)
	}
	proba, err := os.ReadFile("testdata/provjera_datoteke_proba.js")
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "provjera_proba.js")
	if err := os.WriteFile(put, []byte(string(proba)+"\nfunction SKRIPTA() {\n"+string(skripta)+"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}
