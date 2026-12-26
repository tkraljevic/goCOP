package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

var reZatekao = regexp.MustCompile(`name="zatekao" value="([^"]*)"`)

func zatekaoSaStranice(t *testing.T, stranica string) string {
	t.Helper()
	m := reZatekao.FindStringSubmatch(stranica)
	if m == nil {
		t.Fatal("obrazac izvješća nema skriveno polje zatekao")
	}
	return m[1]
}

// Kad dvije osobe istodobno uređuju isto dnevno ili sektorsko izvješće,
// drugo spremanje ne smije pregaziti prvo: vraća obrazac s upisanim tekstom,
// pokazuje spremljeni tekst iznad obrasca i dopušta novo spremanje bez
// prepisivanja rukom.
func TestIstodobnoUredjivanjeIzvjescaKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv-istodobno.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec), repository.NewEpisodeRepository(baza, rec),
		repository.NewJournalRepository(baza, rec), nil)
	svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /izvjesca/novo", h.ShowNovo)
	mux.HandleFunc("POST /izvjesca", h.HandleSpremi)
	mux.HandleFunc("GET /izvjesca/{id}/uredi", h.ShowUredi)
	mux.HandleFunc("POST /izvjesca/{id}", h.HandleSpremi)
	mux.HandleFunc("GET /sektorsko-izvjesce/novo", h.ShowSektorskoNovo)
	mux.HandleFunc("POST /sektorsko-izvjesce", h.HandleSektorskoSpremi)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}/uredi", h.ShowSektorskoUredi)
	mux.HandleFunc("POST /sektorsko-izvjesce/{id}", h.HandleSektorskoSpremi)

	p, bp := "P", 1
	duznosti := []models.Duty{
		{Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &p, AreaID: &bp, SectionCodes: "P.1.1", IsActive: true},
		{Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &p, IsActive: true},
	}
	ana := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true, Duties: duznosti}
	marko := &models.User{ID: uuid.New(), FullName: "Marko Markić", IsActive: true, Duties: duznosti}
	perms := func(u *models.User) *models.UserPermissions {
		return models.NewUserPermissions(*u)
	}
	zovi := func(u *models.User, metoda, put string, forma url.Values) *httptest.ResponseRecorder {
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, put, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, put, nil)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms(u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	dan := time.Now().In(models.Zagreb).Format("2006-01-02")

	// 1. Dnevno izvješće: obje osobe otvore prazan obrazac za isti dan
	wAnaNovo := zovi(ana, http.MethodGet, "/izvjesca/novo?dionica=P.1.1&dan="+dan, nil)
	wMarkoNovo := zovi(marko, http.MethodGet, "/izvjesca/novo?dionica=P.1.1&dan="+dan, nil)
	zAna := zatekaoSaStranice(t, wAnaNovo.Body.String())
	zMarko := zatekaoSaStranice(t, wMarkoNovo.Body.String())

	// Ana spremi prva
	w := zovi(ana, http.MethodPost, "/izvjesca", url.Values{
		"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"},
		"pregled": {"Anin pregled stanja"}, "vrece": {"350 kom"}, "zatekao": {zAna},
	})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("Ana sprema prazan obrazac: %d %s", w.Code, w.Header().Get("Location"))
	}
	id := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/izvjesca/")

	// Marko spremi svoj prazan obrazac za isti dan: ne smije pregaziti Anu,
	// vidi Anin tekst iznad obrasca, a svoj tekst ostaje u obrascu
	wSukob := zovi(marko, http.MethodPost, "/izvjesca", url.Values{
		"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"},
		"pregled": {"Markov pregled stanja"}, "zatekao": {zMarko},
	})
	if wSukob.Code != http.StatusUnprocessableEntity {
		t.Fatalf("očekivan 422 za sukob praznog obrasca, dobiveno %d (%s)", wSukob.Code, wSukob.Header().Get("Location"))
	}
	tijelo := wSukob.Body.String()
	for _, ocek := range []string{"Ana Anić", "Anin pregled stanja", "Markov pregled stanja", "Ugrađene vreće", "350 kom", `action="/izvjesca/` + id + `"`} {
		if !strings.Contains(tijelo, ocek) {
			t.Errorf("vraćeni obrazac nema %q", ocek)
		}
	}
	// U bazi je još Anin tekst
	uBazi, err := svc.Get(context.Background(), id)
	if err != nil || uBazi.Sadrzaj.Pregled != "Anin pregled stanja" {
		t.Fatalf("Anin tekst je pregažen: %+v %v", uBazi, err)
	}

	// Marko iz vraćenog obrasca spremi bez prepisivanja rukom (s novim zatekao)
	svjeziZ := zatekaoSaStranice(t, tijelo)
	wMarkoOpet := zovi(marko, http.MethodPost, "/izvjesca/"+id, url.Values{
		"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"},
		"pregled": {"Markov pregled stanja"}, "zatekao": {svjeziZ},
	})
	if wMarkoOpet.Code != http.StatusSeeOther || !strings.Contains(wMarkoOpet.Header().Get("Location"), "success=") {
		t.Fatalf("Marko sprema nakon pregleda: %d %s", wMarkoOpet.Code, wMarkoOpet.Header().Get("Location"))
	}

	// 2. Uređivanje postojećeg izvješća: obje otvore isto, Ana spremi, Marko dobije sukob
	wUrediAna := zovi(ana, http.MethodGet, "/izvjesca/"+id+"/uredi", nil)
	wUrediMarko := zovi(marko, http.MethodGet, "/izvjesca/"+id+"/uredi", nil)
	zA2 := zatekaoSaStranice(t, wUrediAna.Body.String())
	zM2 := zatekaoSaStranice(t, wUrediMarko.Body.String())

	w = zovi(ana, http.MethodPost, "/izvjesca/"+id, url.Values{
		"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"},
		"pregled": {"Anina druga izmjena"}, "zatekao": {zA2},
	})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("Ana uređuje: %d %s", w.Code, w.Header().Get("Location"))
	}
	wSukob2 := zovi(marko, http.MethodPost, "/izvjesca/"+id, url.Values{
		"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"},
		"pregled": {"Markova druga izmjena"}, "zatekao": {zM2},
	})
	if wSukob2.Code != http.StatusUnprocessableEntity {
		t.Fatalf("očekivan 422 kod istodobnog uređivanja, dobiveno %d", wSukob2.Code)
	}
	if !strings.Contains(wSukob2.Body.String(), "Anina druga izmjena") || !strings.Contains(wSukob2.Body.String(), "Markova druga izmjena") {
		t.Error("vraćeni obrazac uređivanja ne pokazuje oba teksta")
	}

	// 3. Sektorsko izvješće: obje otvore prazan obrazac, pa istodobno uređivanje
	wSektAna := zovi(ana, http.MethodGet, "/sektorsko-izvjesce/novo?sektor=P&dan="+dan, nil)
	wSektMarko := zovi(marko, http.MethodGet, "/sektorsko-izvjesce/novo?sektor=P&dan="+dan, nil)
	zSA := zatekaoSaStranice(t, wSektAna.Body.String())
	zSM := zatekaoSaStranice(t, wSektMarko.Body.String())

	w = zovi(ana, http.MethodPost, "/sektorsko-izvjesce", url.Values{
		"sektor": {"P"}, "dan": {dan}, "napomena": {"Anina sektorska ocjena"}, "zatekao": {zSA},
	})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("Ana sprema sektorsko: %d %s", w.Code, w.Header().Get("Location"))
	}
	sid := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/sektorsko-izvjesce/")

	wSSukob := zovi(marko, http.MethodPost, "/sektorsko-izvjesce", url.Values{
		"sektor": {"P"}, "dan": {dan}, "napomena": {"Markova sektorska ocjena"},
		"izvjesce": {id}, "zapis": {"z-1"}, "zatekao": {zSM},
	})
	if wSSukob.Code != http.StatusUnprocessableEntity {
		t.Fatalf("očekivan 422 za sukob sektorskog, dobiveno %d (%s)", wSSukob.Code, wSSukob.Header().Get("Location"))
	}
	stijelo := wSSukob.Body.String()
	for _, ocek := range []string{"Ana Anić", "Anina sektorska ocjena", "Markova sektorska ocjena", `action="/sektorsko-izvjesce/` + sid + `"`} {
		if !strings.Contains(stijelo, ocek) {
			t.Errorf("vraćeni sektorski obrazac nema %q", ocek)
		}
	}
	svjeziSZ := zatekaoSaStranice(t, stijelo)
	wSMarkoOpet := zovi(marko, http.MethodPost, "/sektorsko-izvjesce/"+sid, url.Values{
		"sektor": {"P"}, "dan": {dan}, "napomena": {"Markova sektorska ocjena"}, "zatekao": {svjeziSZ},
	})
	if wSMarkoOpet.Code != http.StatusSeeOther || !strings.Contains(wSMarkoOpet.Header().Get("Location"), "success=") {
		t.Fatalf("Marko sprema sektorsko nakon pregleda: %d %s", wSMarkoOpet.Code, wSMarkoOpet.Header().Get("Location"))
	}

	// 4. Nulto vrijeme u verzijaIzvjesca i povrat kad zatečeno izvješće više ne postoji
	if got := verzijaIzvjesca(time.Time{}); got != "" {
		t.Errorf("verzijaIzvjesca(nula) = %q, očekivano prazno", got)
	}
	rReq := httptest.NewRequest(http.MethodPost, "/izvjesca", nil)
	rCtx := context.WithValue(context.WithValue(rReq.Context(), contextKeyUser, marko), contextKeyPerms, perms(marko))
	rReq = rReq.WithContext(rCtx)
	wNestalo := httptest.NewRecorder()
	h.vratiSukobIzvjesca(wNestalo, rReq, svc, &models.Section{Code: "P.1.1"}, &models.DnevnoIzvjesce{}, &repository.ErrIzvjescePromijenjeno{ID: "nema-ga"})
	if wNestalo.Code != http.StatusSeeOther || !strings.Contains(wNestalo.Header().Get("Location"), "/izvjesca?error=") {
		t.Errorf("očekivan povrat na popis kad dnevnog nema: %d %s", wNestalo.Code, wNestalo.Header().Get("Location"))
	}
	wSNestalo := httptest.NewRecorder()
	h.vratiSukobSektorskog(wSNestalo, rReq, svc, &models.SektorskoIzvjesce{Sektor: "P"}, nil, nil, &repository.ErrIzvjescePromijenjeno{ID: "nema-ga"})
	if wSNestalo.Code != http.StatusSeeOther || !strings.Contains(wSNestalo.Header().Get("Location"), "/izvjesca?error=") {
		t.Errorf("očekivan povrat na popis kad sektorskog nema: %d %s", wSNestalo.Code, wSNestalo.Header().Get("Location"))
	}

	// 5. Pokrivenost grana ShowSektorskoUredi i HandleSektorskoSpremi
	bezUprave := &models.User{
		ID: uuid.New(), FullName: "Petra Petrić", IsActive: true,
		Duties: []models.Duty{{Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &p, AreaID: &bp, SectionCodes: "P.1.1", IsActive: true}},
	}
	if w404 := zovi(ana, http.MethodGet, "/sektorsko-izvjesce/nema-ga/uredi", nil); w404.Code != http.StatusNotFound {
		t.Errorf("očekivan 404 za nepostojeće sektorsko: %d", w404.Code)
	}
	if w403 := zovi(bezUprave, http.MethodGet, "/sektorsko-izvjesce/"+sid+"/uredi", nil); w403.Code != http.StatusForbidden {
		t.Errorf("očekivan 403 za sektorsko bez uprave: %d", w403.Code)
	}
	// Zabrana pisanja (ne-sukob greška) za novo i postojeće sektorsko
	if wErrN := zovi(bezUprave, http.MethodPost, "/sektorsko-izvjesce", url.Values{"sektor": {"P"}, "dan": {dan}}); wErrN.Code != http.StatusSeeOther || !strings.Contains(wErrN.Header().Get("Location"), "/sektorsko-izvjesce/novo?") {
		t.Errorf("očekivan povrat na novo uz grešku: %d %s", wErrN.Code, wErrN.Header().Get("Location"))
	}
	if wErrU := zovi(bezUprave, http.MethodPost, "/sektorsko-izvjesce/"+sid, url.Values{"sektor": {"P"}, "dan": {dan}}); wErrU.Code != http.StatusSeeOther || !strings.Contains(wErrU.Header().Get("Location"), "/sektorsko-izvjesce/"+sid+"/uredi?error=") {
		t.Errorf("očekivan povrat na uredi uz grešku: %d %s", wErrU.Code, wErrU.Header().Get("Location"))
	}
	// Spremanje i predaja u jednom potezu
	wSektUredi := zovi(ana, http.MethodGet, "/sektorsko-izvjesce/"+sid+"/uredi", nil)
	if wSektUredi.Code != http.StatusOK {
		t.Fatalf("ShowSektorskoUredi: %d", wSektUredi.Code)
	}
	zPredaj := zatekaoSaStranice(t, wSektUredi.Body.String())
	if wPred := zovi(ana, http.MethodPost, "/sektorsko-izvjesce/"+sid, url.Values{
		"sektor": {"P"}, "dan": {dan}, "napomena": {"Za predaju"}, "predaj": {"1"}, "zatekao": {zPredaj},
	}); wPred.Code != http.StatusSeeOther || !strings.Contains(wPred.Header().Get("Location"), "success=") {
		t.Errorf("spremanje i predaja sektorskog: %d %s", wPred.Code, wPred.Header().Get("Location"))
	}
}
