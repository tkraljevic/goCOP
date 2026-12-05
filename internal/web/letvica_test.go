package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
)

// modelLetvice odgovara zadanim porukama redom; blok zadrži prvi odgovor
// dok test ne pusti
type modelLetvice struct {
	mu       sync.Mutex
	odgovori []pomocnik.Poruka
	err      error
	blok     chan struct{}
	krenuo   chan struct{}
}

func (m *modelLetvice) Odgovori(context.Context, []pomocnik.Poruka, []pomocnik.OpisAlata) (pomocnik.Poruka, error) {
	if m.blok != nil {
		m.krenuo <- struct{}{}
		<-m.blok
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return pomocnik.Poruka{}, m.err
	}
	o := m.odgovori[0]
	m.odgovori = m.odgovori[1:]
	return o, nil
}

func (m *modelLetvice) Naziv() string { return "Probni" }
func (m *modelLetvice) Vanjski() bool { return false }

type vidiOcitanja struct{}

func (vidiOcitanja) Visibility(context.Context, *models.User, *models.UserPermissions) (models.Visibility, error) {
	return models.Visibility{models.ModuleReadings: true}, nil
}

type bezZapisaLetvice struct{}

func (bezZapisaLetvice) Zapisi(context.Context, pomocnik.Poziv) error { return nil }

// serverLetvice je poslužitelj s Letvicom nad jednim alatom Očitanja
func serverLetvice(t *testing.T, m *modelLetvice) *Server {
	t.Helper()
	s, err := pomocnik.Novi(pomocnik.Postavke{Moduli: vidiOcitanja{}, Zapis: bezZapisaLetvice{}, Alati: []pomocnik.Alat{{
		Ime: "get_readings", Opis: "očitanja", Modul: models.ModuleReadings, SamoCita: true, Ulaz: []byte(`{"type":"object"}`),
		Izvedi: func(context.Context, pomocnik.Korisnik, json.RawMessage) (any, error) {
			return map[string]int{"cm": 312}, nil
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{mux: http.NewServeMux()}
	srv.SetPomocnik(Pomocnik{Letvica: pomocnik.NoviRazgovor(s, m, nil)})
	srv.ogranicenjeLetvice = novoOgranicenjeUpita(pitanjaPoKorisniku, pitanjaUkupno, prozorUpita)
	return srv
}

// pitanje je zahtjev s prijavljenim korisnikom u kontekstu
func pitanje(u *models.User, tijelo string, tudjim bool) *http.Request {
	r := httptest.NewRequest(http.MethodPost, PutLetvice, strings.NewReader(tijelo))
	ctx := context.WithValue(r.Context(), contextKeyUser, u)
	ctx = context.WithValue(ctx, contextKeyPerms, &models.UserPermissions{User: *u})
	ctx = context.WithValue(ctx, contextKeyViewing, tudjim)
	return r.WithContext(ctx)
}

func procitajLetvicu(t *testing.T, w *httptest.ResponseRecorder) odgovorLetvice {
	t.Helper()
	var o odgovorLetvice
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatalf("odgovor nije JSON: %s", w.Body)
	}
	return o
}

func izmisljenaOsoba() *models.User {
	return &models.User{ID: uuid.New(), Username: "aanic", IsActive: true}
}

// Letvica pozove alat i odgovori; korisnik vidi tekst, što je pogledala
// (riječima) i model.
func TestPitajLetvicu(t *testing.T) {
	srv := serverLetvice(t, &modelLetvice{odgovori: []pomocnik.Poruka{
		{Role: "assistant", ToolCalls: []pomocnik.PozivAlat{{ID: "1", Type: "function",
			Function: pomocnik.FunkcijaPoziv{Name: "get_readings", Arguments: "{}"}}}},
		{Role: "assistant", Content: "Voda je 312 cm."},
	}})
	w := httptest.NewRecorder()
	srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"Koliko je voda?","povijest":[{"uloga":"user","tekst":"bok"}]}`, false))
	o := procitajLetvicu(t, w)
	if w.Code != http.StatusOK || o.Tekst != "Voda je 312 cm." || strings.Join(o.Pogledala, ",") != "očitanja" || o.Model != "Probni" {
		t.Errorf("%d %+v", w.Code, o)
	}
	if !letvicaUkljucena() {
		t.Error("značka se ne bi pokazala")
	}
}

// Bez modela, tuđim očima, prazno pitanje i greška modela daju poruku
// korisniku, a ne grešku programa.
func TestPitajLetvicuGreske(t *testing.T) {
	osoba := izmisljenaOsoba()
	bez := &Server{mux: http.NewServeMux()}
	bez.SetPomocnik(Pomocnik{})
	w := httptest.NewRecorder()
	bez.pitajLetvicu(w, pitanje(osoba, `{"pitanje":"a"}`, false))
	if w.Code != http.StatusServiceUnavailable || procitajLetvicu(t, w).Greska != porukaLetvicaIskljucena || letvicaUkljucena() {
		t.Errorf("bez modela: %d %s", w.Code, w.Body)
	}
	for ime, c := range map[string]struct {
		model  *modelLetvice
		tijelo string
		tudjim bool
		status int
		poruka string
	}{
		"tuđim očima": {&modelLetvice{}, `{"pitanje":"a"}`, true, http.StatusForbidden, porukaLetvicaTudjim},
		"prazno":      {&modelLetvice{}, `{"pitanje":"  "}`, false, http.StatusBadRequest, porukaLetvicaPrazno},
		"nije JSON":   {&modelLetvice{}, `{`, false, http.StatusBadRequest, porukaLetvicaPrazno},
		"model":       {&modelLetvice{err: context.Canceled}, `{"pitanje":"a"}`, false, 499, porukaLetvicaRok},
		"rok":         {&modelLetvice{err: context.DeadlineExceeded}, `{"pitanje":"a"}`, false, http.StatusGatewayTimeout, porukaLetvicaRok},
		"ne javlja":   {&modelLetvice{err: http.ErrHandlerTimeout}, `{"pitanje":"a"}`, false, http.StatusBadGateway, porukaLetvicaModel},
		"bez odgovora": {&modelLetvice{odgovori: []pomocnik.Poruka{{Role: "assistant", Content: " "}}}, `{"pitanje":"a"}`, false,
			http.StatusBadGateway, porukaLetvicaBezOdgovora},
	} {
		srv := serverLetvice(t, c.model)
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, pitanje(osoba, c.tijelo, c.tudjim))
		if o := procitajLetvicu(t, w); w.Code != c.status || o.Greska != c.poruka {
			t.Errorf("%s: %d %+v", ime, w.Code, o)
		}
	}
}

// Greška koja nije od modela (npr. baza) ne kaže da se model ne javlja.
func TestGreskaLetviceNijeModel(t *testing.T) {
	if status, poruka := greskaLetvice(errors.New("baza je zaključana")); status != http.StatusInternalServerError ||
		poruka != porukaLetvicaGreska {
		t.Errorf("%d %s", status, poruka)
	}
}

// Dok Letvica odgovara, drugo pitanje istog korisnika dobije poruku, a
// pitanje drugog korisnika čeka red i do modela dođe tek kad prvo završi.
func TestPitajLetvicuJednoPoJedno(t *testing.T) {
	m := &modelLetvice{blok: make(chan struct{}), krenuo: make(chan struct{}, 2),
		odgovori: []pomocnik.Poruka{{Role: "assistant", Content: "prvi"}, {Role: "assistant", Content: "drugi"}}}
	srv := serverLetvice(t, m)
	osoba := izmisljenaOsoba()
	gotovo := make(chan int)
	go func() {
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, pitanje(osoba, `{"pitanje":"a"}`, false))
		gotovo <- w.Code
	}()
	<-m.krenuo
	w := httptest.NewRecorder()
	srv.pitajLetvicu(w, pitanje(osoba, `{"pitanje":"b"}`, false))
	if w.Code != http.StatusConflict || procitajLetvicu(t, w).Greska != porukaLetvicaZauzeta {
		t.Errorf("drugo pitanje: %d %s", w.Code, w.Body)
	}
	drugi := make(chan *httptest.ResponseRecorder)
	go func() {
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"c"}`, false))
		drugi <- w
	}()
	cekajRed(t, srv, 1)
	select {
	case <-m.krenuo:
		t.Fatal("drugi korisnik je došao do modela prije kraja prvog pitanja")
	default:
	}
	m.blok <- struct{}{}
	if a := <-gotovo; a != http.StatusOK {
		t.Errorf("prvi odgovor %d", a)
	}
	<-m.krenuo
	m.blok <- struct{}{}
	if w := <-drugi; w.Code != http.StatusOK || procitajLetvicu(t, w).Tekst != "drugi" {
		t.Errorf("drugi odgovor %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	m.blok = nil
	m.odgovori = []pomocnik.Poruka{{Role: "assistant", Content: "treći"}}
	srv.pitajLetvicu(w, pitanje(osoba, `{"pitanje":"d"}`, false))
	if w.Code != http.StatusOK {
		t.Errorf("nakon odgovora: %d %s", w.Code, w.Body)
	}
}

// cekajRed čeka da u redu pred modelom bude n pitanja
func cekajRed(t *testing.T, srv *Server, n int) {
	t.Helper()
	for rok := time.Now().Add(5 * time.Second); srv.redLetvice.cekaju() != n; {
		if time.Now().After(rok) {
			t.Fatalf("u redu je %d pitanja, a treba %d", srv.redLetvice.cekaju(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// Dok model odgovara, tri pitanja čekaju red, a četvrto odmah dobije
// poruku i Retry-After. Red ide redom kojim su pitanja stigla.
func TestRedLetvice(t *testing.T) {
	m := &modelLetvice{blok: make(chan struct{}), krenuo: make(chan struct{}, 5)}
	for i := 1; i <= 4; i++ {
		m.odgovori = append(m.odgovori, pomocnik.Poruka{Role: "assistant", Content: strconv.Itoa(i)})
	}
	srv := serverLetvice(t, m)
	odgovori := make(chan *httptest.ResponseRecorder, 4)
	pitaj := func() {
		go func() {
			w := httptest.NewRecorder()
			srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"Koliko je voda?"}`, false))
			odgovori <- w
		}()
	}
	pitaj()
	<-m.krenuo
	for i := 1; i <= najviseURedu; i++ {
		pitaj()
		cekajRed(t, srv, i)
	}
	w := httptest.NewRecorder()
	srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"Koliko je voda?"}`, false))
	if w.Code != http.StatusServiceUnavailable || procitajLetvicu(t, w).Greska != porukaLetvicaRedPun || w.Header().Get("Retry-After") != "60" {
		t.Errorf("pitanje uz pun red: %d %s %v", w.Code, w.Body, w.Header())
	}
	for i := 1; i <= 4; i++ {
		if i > 1 {
			<-m.krenuo
		}
		m.blok <- struct{}{}
		if w := <-odgovori; w.Code != http.StatusOK || procitajLetvicu(t, w).Tekst != strconv.Itoa(i) {
			t.Errorf("odgovor %d: %d %s", i, w.Code, w.Body)
		}
	}
	if srv.redLetvice.radi || srv.redLetvice.cekaju() != 0 {
		t.Error("red nije prazan")
	}
}

// Tko odustane dok čeka (zatvori stranicu, istekne rok), izlazi iz reda,
// a red ide dalje
func TestRedLetviceOdustao(t *testing.T) {
	m := &modelLetvice{blok: make(chan struct{}), krenuo: make(chan struct{}, 2),
		odgovori: []pomocnik.Poruka{{Role: "assistant", Content: "prvi"}, {Role: "assistant", Content: "drugi"}}}
	srv := serverLetvice(t, m)
	prvi := make(chan int)
	go func() {
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"a"}`, false))
		prvi <- w.Code
	}()
	<-m.krenuo
	r := pitanje(izmisljenaOsoba(), `{"pitanje":"b"}`, false)
	ctx, odustani := context.WithCancel(r.Context())
	odustao := make(chan *httptest.ResponseRecorder)
	go func() {
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, r.WithContext(ctx))
		odustao <- w
	}()
	cekajRed(t, srv, 1)
	odustani()
	if w := <-odustao; w.Code != 499 || procitajLetvicu(t, w).Greska != porukaLetvicaRok {
		t.Errorf("odustao: %d %s", w.Code, w.Body)
	}
	if srv.redLetvice.cekaju() != 0 {
		t.Error("odustali je ostao u redu")
	}
	m.blok <- struct{}{}
	if c := <-prvi; c != http.StatusOK {
		t.Errorf("prvi: %d", c)
	}
	m.blok = nil
	w := httptest.NewRecorder()
	srv.pitajLetvicu(w, pitanje(izmisljenaOsoba(), `{"pitanje":"c"}`, false))
	if w.Code != http.StatusOK || procitajLetvicu(t, w).Tekst != "drugi" {
		t.Errorf("poslije odustajanja: %d %s", w.Code, w.Body)
	}
}

// Svaki alat pomoćnika ima naziv za korisnika; nepoznat ostaje kako jest,
// a isti naziv se ne ponavlja.
func TestNaziviAlata(t *testing.T) {
	got := naziviAlata([]string{"search_knowledge", "read_help", "get_forecast", "novi_alat"})
	if strings.Join(got, ",") != "Pomoć,prognoza,novi_alat" || !ImaNazivAlata("whoami") || ImaNazivAlata("novi_alat") {
		t.Errorf("%v", got)
	}
}

// Oznaka u oknu je tekst iz jednog mjesta u kodu.
func TestOznakaLetvice(t *testing.T) {
	if letvicaOznaka() != OznakaLetvice || OznakaLetvice == "" {
		t.Errorf("%q", letvicaOznaka())
	}
}

// Bez prijave nema pitanja; preko granice u minuti pitanje čeka, uz
// Retry-After.
func TestPitajLetvicuPrijavaIGranica(t *testing.T) {
	srv := serverLetvice(t, &modelLetvice{odgovori: []pomocnik.Poruka{{Role: "assistant", Content: "prvi"}}})
	w := httptest.NewRecorder()
	srv.pitajLetvicu(w, httptest.NewRequest(http.MethodPost, PutLetvice, strings.NewReader(`{"pitanje":"a"}`)))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("bez prijave: %d", w.Code)
	}
	srv.ogranicenjeLetvice = novoOgranicenjeUpita(1, 10, prozorUpita)
	osoba := izmisljenaOsoba()
	for i, ocekujem := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w := httptest.NewRecorder()
		srv.pitajLetvicu(w, pitanje(osoba, `{"pitanje":"a"}`, false))
		if w.Code != ocekujem || (i == 1 && (w.Header().Get("Retry-After") == "" || procitajLetvicu(t, w).Greska != porukaLetvicaPrevise)) {
			t.Errorf("pitanje %d: %d %s", i+1, w.Code, w.Body)
		}
	}
}

// Odgovor koji se ne da poslati ne ruši poslužitelj.
func TestPisiLetvicuVezaZatvorena(t *testing.T) {
	p := &pisacKojiPada{zaglavlja: http.Header{}}
	pisiLetvicu(p, http.StatusOK, odgovorLetvice{Tekst: "a"})
	if p.kod != http.StatusOK {
		t.Errorf("status %d", p.kod)
	}
}

// Kad model (adapter) nije učen za ovo izdanje, administrator to vidi u
// oknu razgovora, ispod crvene oznake; ostali ne vide ništa.
func TestUpozorenjeLetviceAdministratoru(t *testing.T) {
	t.Cleanup(func() { (&Server{}).SetPomocnik(Pomocnik{}) })
	m := &modelLetvice{}
	for stanje, tekst := range map[pomocnik.StanjeOtiska]string{
		pomocnik.OtisakIsti: "", pomocnik.OtisakDrugi: upozorenjeOtisakDrugi, pomocnik.OtisakNepoznat: upozorenjeOtisakNepoznat,
	} {
		srv := serverLetvice(t, m)
		srv.SetPomocnik(Pomocnik{Letvica: srv.pomocnik.Letvica, OtisakLetvice: stanje})
		if letvicaUpozorenje() != tekst {
			t.Errorf("%v: %q", stanje, letvicaUpozorenje())
		}
		for _, admin := range []bool{true, false} {
			moduli := models.Visibility{models.ModuleReadings: true, models.ModuleAdmin: admin}
			okno := dio(t, iscrtajSkoljku(t, DashboardViewData{CurrentUser: izmisljenaOsoba(),
				ViewAsBanner: ViewAsBanner{Modules: moduli}}), `id="letvica-razgovor"`, `id="letvica-poruke"`)
			ima := strings.Contains(okno, "letvica-upozorenje")
			if ima != (admin && tekst != "") || (ima && !strings.Contains(okno, tekst)) {
				t.Errorf("%v, administrator %v: %s", stanje, admin, okno)
			}
		}
	}
}

// Verzija modela (adaptera) stoji u zaglavlju razgovora za sve; bez nje
// piše da je nema.
func TestVerzijaLetviceUZaglavlju(t *testing.T) {
	t.Cleanup(func() { (&Server{}).SetPomocnik(Pomocnik{}) })
	for verzija, tekst := range map[string]string{"0.1": "model (adapter) 0.1", "": "model (adapter) bez oznake verzije"} {
		srv := serverLetvice(t, &modelLetvice{})
		srv.SetPomocnik(Pomocnik{Letvica: srv.pomocnik.Letvica, VerzijaLetvice: verzija})
		zaglavlje := dio(t, iscrtajSkoljku(t, DashboardViewData{CurrentUser: izmisljenaOsoba(),
			ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}}}),
			`id="letvica-naslov"`, `</div>`)
		if !strings.Contains(zaglavlje, `<span class="letvica-verzija">`+tekst+`</span>`) {
			t.Errorf("%q: %s", verzija, zaglavlje)
		}
	}
}
