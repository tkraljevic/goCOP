package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// bivsiVodocuvar je pravi poslužitelj, sa svim rutama i provjerom prijave, i
// Pero Perić kojem je zaduženje vodočuvara prestalo prekjučer. Osobe su
// izmišljene.
type bivsiVodocuvar struct {
	baza   *sql.DB
	users  *repository.UserRepository
	moduli *repository.ModuleRepository
	repo   *repository.VodocuvarRepository
	srv    http.Handler
	danas  time.Time
	sesije map[string]string
	ids    map[string]uuid.UUID
}

func noviBivsiVodocuvar(t *testing.T) *bivsiVodocuvar {
	t.Helper()
	o := novaOkolinaPrijave(t)
	rec := ledger.New(o.baza, "test")
	if _, err := o.baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`); err != nil {
		t.Fatal(err)
	}
	b := &bivsiVodocuvar{baza: o.baza, users: o.repo, moduli: repository.NewModuleRepository(o.baza, rec), repo: repository.NewVodocuvarRepository(o.baza, rec),
		danas: danIzObrasca(""), sesije: map[string]string{}, ids: map[string]uuid.UUID{}}
	users := service.NewUserService(o.repo, o.auth, service.NewSSEBroker())
	s, err := NewServer("", o.auth, users, nil, nil, nil, nil, nil, nil, nil, service.NewModuleService(b.moduli), nil,
		service.NewJournalService(repository.NewJournalRepository(o.baza, rec), nil, nil), nil, SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	org := repository.NewOrgRepository(o.baza, rec)
	vod := service.NewVodocuvarService(b.repo, users, "test")
	vod.SetOrg(org)
	s.SetVodocuvar(vod, org)
	b.srv = s.Handler()
	for _, ime := range []string{"pperic", "aanic"} {
		hash, err := o.auth.HashPassword(ime + "-lozinka")
		if err != nil {
			t.Fatal(err)
		}
		sektor, podrucje := "P", 1
		u := &models.User{Username: ime, FullName: ime, PasswordHash: hash, IsActive: true, OrgType: models.OrgHrvatskeVode}
		if err := o.repo.CreateUser(u, &models.Duty{Role: models.RoleWaterGuard, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsActive: true, IsPrimary: true}); err != nil {
			t.Fatal(err)
		}
		sesija, _, err := o.auth.Login(ime, ime+"-lozinka", "192.168.1.50", "test")
		if err != nil {
			t.Fatal(err)
		}
		b.sesije[ime], b.ids[ime] = sesija.ID.String(), u.ID
	}
	mjesecDana := b.danas.AddDate(0, 0, -30).UTC()
	b.exec(t, `UPDATE record_versions SET created_at = ? WHERE entity = 'duties'`, mjesecDana)
	b.exec(t, `UPDATE duties SET created_at = ?`, mjesecDana)
	b.exec(t, `UPDATE duties SET is_temporary = 1, expires_at = ? WHERE user_id = ?`, b.dan(-2).Add(12*time.Hour).UTC(), b.ids["pperic"].String())
	return b
}

func (b *bivsiVodocuvar) dan(pomak int) time.Time { return b.danas.AddDate(0, 0, pomak) }

func (b *bivsiVodocuvar) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := b.baza.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// list upisuje nacrt osobe za dan, pomaknut od danas
func (b *bivsiVodocuvar) list(t *testing.T, ime string, pomak int, izmjena func(*models.VodocuvarskiList)) string {
	t.Helper()
	l := &models.VodocuvarskiList{ID: uuid.NewString(), Broj: 40 + pomak, UserID: b.ids[ime].String(), Ime: ime, Sektor: "P", AreaID: 1, Datum: b.dan(pomak), Od: "07:00", Do: "15:00", Opis: "obilazak nasipa " + ime,
		Prijave: []models.PrijavaNaListu{{ID: "prijava-1", Naslov: "odron uz rampu", Kad: b.dan(pomak)}}}
	if izmjena != nil {
		izmjena(l)
	}
	if err := b.repo.Save(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	return l.ID
}

func (b *bivsiVodocuvar) zovi(ime, metoda, put string, forma url.Values) *httptest.ResponseRecorder {
	r := izravno(httptest.NewRequest(metoda, put, strings.NewReader(forma.Encode())))
	if forma != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: b.sesije[ime]})
	w := httptest.NewRecorder()
	b.srv.ServeHTTP(w, r)
	return w
}

func (b *bivsiVodocuvar) unos(pomak int, radnja, opis string) url.Values {
	return url.Values{"datum": {b.dan(pomak).Format("2006-01-02")}, "od": {"07:00"}, "do": {"15:00"}, "opis": {opis}, "radnja": {radnja}}
}

func (b *bivsiVodocuvar) ocekujKod(t *testing.T, sto string, w *httptest.ResponseRecorder, kod int) string {
	t.Helper()
	if w.Code != kod {
		t.Errorf("%s: %d %s, a treba %d", sto, w.Code, w.Header().Get("Location"), kod)
	}
	return w.Body.String()
}

// Vodočuvar kojem je zaduženje prestalo sam otvara, dopunjuje i predaje svoje
// stare nepredane listove. Kad preda zadnji, dnevnik mu je opet zatvoren.
func TestBivsiVodocuvarPredajeStareListove(t *testing.T) {
	b := noviBivsiVodocuvar(t)
	b.exec(t, `INSERT INTO vodocuvarski_zadaci (id, user_id, sektor, area_id, tekst, zadao, zadano_at, status, updated_at) VALUES ('z-1', ?, 'P', 1, 'pregledati ustavu', 'Ana Anić', ?, 'OBAVLJEN', ?)`, b.ids["pperic"].String(), b.dan(-9).UTC(), b.dan(-8).UTC())
	slika := models.PrilogLista{ID: "slika-1", Naziv: "rampa.jpg", Vrsta: "image/jpeg"}
	prvi := b.list(t, "pperic", -4, func(l *models.VodocuvarskiList) { l.Prilozi = []models.PrilogLista{slika} })
	drugi := b.list(t, "pperic", -3, nil)

	naslovna := b.ocekujKod(t, "Naslovna", b.zovi("pperic", http.MethodGet, "/", nil), http.StatusOK)
	ocekuj(t, "Naslovna", naslovna, []string{`href="/vodocuvar/` + prvi + `"`, `href="/vodocuvar/` + drugi + `"`, "ove listove još možeš otvoriti"}, []string{"Javi se"})
	stranica := b.ocekujKod(t, "list", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+prvi, nil), http.StatusOK)
	ocekuj(t, "list", stranica, []string{"obilazak nasipa pperic", "Potpiši i predaj", `data-stranica="/vodocuvar/` + prvi + `"`, "← Naslovna", "odron uz rampu"},
		[]string{`value="obrisi"`, "Moja knjiga", "Današnji list", `href="/prijave/`, "pregledati ustavu"})
	if w := b.zovi("pperic", http.MethodGet, "/vodocuvar/"+prvi+"/list.pdf", nil); w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "%PDF") {
		t.Errorf("PDF nacrta: %d", w.Code)
	}
	// sadržaja slike u testu nema, pa je 404 odgovor stranice, a ne odbijenica
	b.ocekujKod(t, "fotografija", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+prvi+"/prilog/slika-1", nil), http.StatusNotFound)

	w := b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(-4, "spremi", "obilazak nasipa i rampe"))
	if b.ocekujKod(t, "spremanje", w, http.StatusSeeOther); !strings.HasPrefix(w.Header().Get("Location"), "/vodocuvar/"+prvi) {
		t.Errorf("poslije spremanja: %s", w.Header().Get("Location"))
	}
	krivo := b.unos(-4, "spremi", "obilazak nasipa i rampe")
	krivo.Set("od", "sedam")
	ocekuj(t, "greška", b.ocekujKod(t, "krivi sat", b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", krivo), http.StatusUnprocessableEntity), []string{"obilazak nasipa i rampe", "← Naslovna"}, nil)

	predaj := func(pomak int) *httptest.ResponseRecorder {
		return b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(pomak, "predaj", "obilazak nasipa i rampe"))
	}
	naNaslovnu := func(sto string, w *httptest.ResponseRecorder, poruka string) {
		t.Helper()
		b.ocekujKod(t, sto, w, http.StatusSeeOther)
		cilj, err := url.Parse(w.Header().Get("Location"))
		if err != nil || cilj.Path != "/" || !strings.Contains(cilj.Query().Get("success"), poruka) {
			t.Errorf("%s vodi na %s", sto, w.Header().Get("Location"))
			return
		}
		ocekuj(t, sto, b.zovi("pperic", http.MethodGet, cilj.String(), nil).Body.String(), []string{poruka}, nil)
	}
	naNaslovnu("predaja", predaj(-4), "je potpisan i predan")
	naNaslovnu("drugi pritisak", predaj(-4), "je već predan")
	b.ocekujKod(t, "predan list", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+prvi, nil), http.StatusForbidden)
	b.ocekujKod(t, "PDF predanog lista", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+prvi+"/list.pdf", nil), http.StatusForbidden)
	if iz, err := b.repo.GetIzvornik(t.Context(), prvi); err != nil || iz == nil || len(iz.PDF) == 0 {
		t.Errorf("PDF predanog lista nije nastao: %v", err)
	}
	naNaslovnu("zadnja predaja", predaj(-3), "je potpisan i predan")
	naNaslovnu("drugi pritisak zadnje predaje", predaj(-3), "je već predan")
	// drukčiji tekst iz druge kartice se ne sprema, ali ostaje na stranici
	for pomak, razlog := range map[int]string{-3: "List nije spremljen: već je predan i više se ne mijenja.", -5: "Možeš predati samo ranije spremljene listove"} {
		s := b.ocekujKod(t, razlog, b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(pomak, "predaj", "tekst iz druge kartice")), http.StatusUnprocessableEntity)
		ocekuj(t, razlog, s, []string{razlog, "tekst iz druge kartice", `data-stranica="/"`}, []string{"obilazak nasipa"})
	}
	b.ocekujKod(t, "zadnji list", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+drugi, nil), http.StatusForbidden)
	for _, id := range []string{prvi, drugi} {
		if l, err := b.repo.Get(t.Context(), id); err != nil || l == nil || !l.Predan() || l.Opis != "obilazak nasipa i rampe" {
			t.Errorf("list u bazi: %+v %v", l, err)
		}
	}
}

// Osim starih nepredanih listova bivši vodočuvar u dnevniku ne otvara ništa i
// ništa ne mijenja
func TestBivsiVodocuvarNeOtvaraNistaDrugo(t *testing.T) {
	b := noviBivsiVodocuvar(t)
	svoj := b.list(t, "pperic", -4, nil)
	b.exec(t, `INSERT INTO vodocuvarski_zadaci (id, user_id, sektor, area_id, tekst, zadao, zadano_at, status, updated_at) VALUES ('z-1', ?, 'P', 1, 'zadatak poslije prestanka', 'Ana Anić', ?, 'OTVOREN', ?)`, b.ids["pperic"].String(), b.dan(-1).UTC(), b.dan(-1).UTC())
	predano := b.dan(-5).Add(16 * time.Hour)
	zatvoreni := map[string]string{
		"tuđi list":              b.list(t, "aanic", -4, nil),
		"predan list":            b.list(t, "pperic", -5, func(l *models.VodocuvarskiList) { l.PredanoAt = &predano }),
		"prenesen list":          b.list(t, "pperic", -6, func(l *models.VodocuvarskiList) { l.Rekonstrukcija = true }),
		"list poslije prestanka": b.list(t, "pperic", -1, nil),
		"list prije zaduženja":   b.list(t, "pperic", -40, nil),
		"današnji list":          b.list(t, "pperic", 0, nil),
	}
	for sto, id := range zatvoreni {
		for _, dio := range []string{"", "/list.pdf", "/prilog/slika-1"} {
			b.ocekujKod(t, sto+dio, b.zovi("pperic", http.MethodGet, "/vodocuvar/"+id+dio, nil), http.StatusForbidden)
		}
	}
	for _, put := range []string{"/vodocuvar", "/vodocuvar/", "/vodocuvar/dan", "/vodocuvar/dan?datum=" + b.dan(-4).Format("2006-01-02"), "/vodocuvar/kalendar", "/vodocuvar/knjiga.pdf?vodocuvar=" + b.ids["pperic"].String(), "/vodocuvar/" + svoj + "/nesto"} {
		if w := b.zovi("pperic", http.MethodGet, put, nil); w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", put, w.Code)
		}
	}
	b.ocekujKod(t, "zadatak", b.zovi("pperic", http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {b.ids["aanic"].String()}, "tekst": {"obići nasip"}}), http.StatusForbidden)
	b.ocekujKod(t, "bilješka", b.zovi("pperic", http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {b.ids["pperic"].String()}, "tekst": {"bilješka"}}), http.StatusForbidden)
	for _, radnja := range []string{"obrisi", "ovjeri", "parafiraj", "potpisi-ponovno"} {
		b.ocekujKod(t, radnja, b.zovi("pperic", http.MethodPost, "/vodocuvar/"+svoj+"/radnja", url.Values{"radnja": {radnja}}), http.StatusForbidden)
	}
	// spremanje prolazi putanju jer ima svoj stari list, a dan odbija servis:
	// tuđi tekst ni spremljeni list se ne pokazuju
	for sto, pomak := range map[string]int{"nov list": -2, "predan": -5, "prenesen": -6, "poslije prestanka": -1, "danas": 0, "sutra": 1} {
		for _, radnja := range []string{"spremi", "predaj"} {
			s := b.ocekujKod(t, sto, b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(pomak, radnja, "nov tekst")), http.StatusUnprocessableEntity)
			razlog := "Možeš predati samo ranije spremljene listove"
			if sto == "predan" {
				razlog = "već je predan i više se ne mijenja"
			}
			ocekuj(t, sto, s, []string{razlog, "nov tekst"}, []string{"obilazak nasipa", "odron uz rampu", "zadatak poslije prestanka"})
		}
	}
	listovi, err := b.repo.List(t.Context(), repository.FiltarListova{Limit: 100})
	if err != nil || len(listovi) != len(zatvoreni)+1 {
		t.Errorf("listova je %d, a bilo ih je %d: %v", len(listovi), len(zatvoreni)+1, err)
	}
	for _, l := range listovi {
		if !strings.HasPrefix(l.Opis, "obilazak nasipa") {
			t.Errorf("promijenjen list od %s: %s", l.Datum, l.Opis)
		}
	}
}

// Sakriven modul, isključen račun i istekao rok zatvaraju i stare listove, a
// tko vodočuvar nikad nije bio, nema ih
func TestStariListoviZatvoreni(t *testing.T) {
	provjeri := func(t *testing.T, b *bivsiVodocuvar, id string, kod int) {
		t.Helper()
		for _, put := range []string{"/vodocuvar/" + id, "/vodocuvar/" + id + "/list.pdf"} {
			b.ocekujKod(t, put, b.zovi("pperic", http.MethodGet, put, nil), kod)
		}
		b.ocekujKod(t, "spremanje", b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(-4, "predaj", "nov tekst")), kod)
		if l, err := b.repo.Get(t.Context(), id); err != nil || l.Predan() || l.Opis != "obilazak nasipa pperic" {
			t.Errorf("list je promijenjen: %+v %v", l, err)
		}
	}
	t.Run("sakriven modul", func(t *testing.T) {
		b := noviBivsiVodocuvar(t)
		id := b.list(t, "pperic", -4, nil)
		if err := b.moduli.SetUserOverride(context.Background(), b.ids["pperic"].String(), nil, []string{models.ModuleJournals}); err != nil {
			t.Fatal(err)
		}
		provjeri(t, b, id, http.StatusForbidden)
		ocekuj(t, "Naslovna", b.zovi("pperic", http.MethodGet, "/", nil).Body.String(), []string{"Javi se administratoru programa"}, []string{`href="/vodocuvar/` + id})
	})
	t.Run("isključen račun", func(t *testing.T) {
		b := noviBivsiVodocuvar(t)
		id := b.list(t, "pperic", -4, nil)
		b.exec(t, `UPDATE users SET is_active = 0 WHERE id = ?`, b.ids["pperic"].String())
		provjeri(t, b, id, http.StatusSeeOther) // na prijavu
	})
	t.Run("nikad vodočuvar", func(t *testing.T) {
		b := noviBivsiVodocuvar(t)
		id := b.list(t, "pperic", -4, nil)
		b.exec(t, `DELETE FROM duties WHERE user_id = ?`, b.ids["pperic"].String())
		b.exec(t, `DELETE FROM record_versions WHERE entity = 'duties'`)
		provjeri(t, b, id, http.StatusForbidden)
	})
}

// Od dva nacrta istog dana upozorenje vodi na onaj na kojem je vodočuvar
// pisao, a spremanje uzima stariji: list se ipak preda, a dan je time gotov
func TestBivsiVodocuvarDvaNacrtaIstogDana(t *testing.T) {
	b := noviBivsiVodocuvar(t)
	b.list(t, "pperic", -4, func(l *models.VodocuvarskiList) { l.Opis, l.Prijave, l.CreatedAt = "", nil, b.dan(-4) })
	pisan := b.list(t, "pperic", -4, func(l *models.VodocuvarskiList) {
		napisano := b.dan(-4).Add(9 * time.Hour)
		l.CreatedAt, l.NapisanoAt = napisano, &napisano
	})
	b.ocekujKod(t, "list iz upozorenja", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+pisan, nil), http.StatusOK)
	if w := b.zovi("pperic", http.MethodPost, "/vodocuvar/spremi", b.unos(-4, "predaj", "obilazak nasipa")); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/?success=") {
		t.Errorf("predaja: %d %s", w.Code, w.Header().Get("Location"))
	}
	b.ocekujKod(t, "poslije predaje", b.zovi("pperic", http.MethodGet, "/vodocuvar/"+pisan, nil), http.StatusForbidden)
}

// Tko poslije vodočuvara dobije drugu dužnost po kojoj dnevnik gleda, a modul
// joj je isključen, poslije predaje ide na Naslovnu, a ne na zatvoren list
func TestBivsiVodocuvarBezModulaPoslijePredaje(t *testing.T) {
	podrucje := 1
	u := &models.User{IsActive: true, Duties: []models.Duty{{Role: models.RoleAreaLeader, AreaID: &podrucje, IsActive: true}}}
	l := &models.VodocuvarskiList{ID: "list-1"}
	r := httptest.NewRequest(http.MethodPost, "/vodocuvar/spremi", nil)
	uz := func(v models.Visibility) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), contextKeyModules, v))
	}
	if put := poslijePredaje(uz(models.Visibility{}), u, l); put != "/" {
		t.Errorf("bez modula: %s", put)
	}
	if put := poslijePredaje(uz(models.Visibility{models.ModuleJournals: true}), u, l); put != "/vodocuvar/list-1" {
		t.Errorf("uz modul: %s", put)
	}
	if s := porukaPredajeBezPDF(uz(models.Visibility{}), u); !strings.Contains(s, "Javi rukovoditelju") {
		t.Errorf("bez modula: %s", s)
	}
}
