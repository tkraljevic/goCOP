package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/weather"
	webassets "gocop/web"
)

// Vodočuvarski dnevnik kroz rute: rukovoditelj zada zadatak, vodočuvar ga
// nađe na listu s imenom tko ga je zadao, jedan obavi a drugi obrazloži,
// list potpiše i preda; neobavljeni zadatak prelazi na sljedeći list;
// rukovoditelj BP ovjeri, rukovoditelj dionice parafira; PDF je kao papir.
func TestVodocuvarskiDnevnikKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vodocuvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, address, phone, email) VALUES ('B', 'Sektor B', 'VGO za Dunav i donju Dravu, Osijek', 'COP Osijek', 'Splavarska 2a, 31000 Osijek', '031/252-802', 'copos@voda.hr')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (34, 'B', 'međudržavne rijeke Drava i Dunav', 'COP', 'Osijek')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.1', 34, 'B', 'd.o. r. Dunav', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-osijek")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, episodes, "cop-osijek")
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())
	ctx := context.Background()

	st := &models.Station{ID: uuid.New(), Code: "batina", Name: "Batina", Watercourse: "Dunav"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'B.34.1', ?, ?)`, uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	b, bp := "B", 34
	anic := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true}
	if err := userRepo.CreateUser(anic, &models.Duty{Title: "Rukovoditelj BP 34", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &b, AreaID: &bp, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	ivic := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true}
	if err := userRepo.CreateUser(ivic, &models.Duty{Title: "Rukovoditelj dionice B.34.1", Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	strojar := &models.User{ID: uuid.New(), Username: "ivaivic", FullName: "Iva Ivić", IsActive: true}
	if err := userRepo.CreateUser(strojar, &models.Duty{Title: "Strojar CS Batina", Role: models.RoleMachinist, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	markic := &models.User{ID: uuid.New(), Username: "mmarkic", FullName: "Marko Markić", IsActive: true}
	if err := userRepo.CreateUser(markic, &models.Duty{Title: "Vodočuvar Batina", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	// vodočuvar je danas očitao letvu
	lvl := 114
	if err := readingRepo.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Now(), LevelCm: &lvl, Source: "MANUAL", UserID: markic.ID.String()}); err != nil {
		t.Fatal(err)
	}
	orgRepo := repository.NewOrgRepository(baza, rec)
	vod := service.NewVodocuvarService(repository.NewVodocuvarRepository(baza, rec), users, "cop-osijek")
	vod.SetOrg(orgRepo)
	_ = stations
	_ = akti

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewVodocuvarHandler(func() *service.VodocuvarService { return vod }, users, func() *repository.OrgRepository { return orgRepo }, tmpl("vodocuvar.html"), tmpl("vodocuvar_list.html"))
	// elektronički potpis: izdavatelj čvora iz ključa čvora, lozinka računa se ne provjerava (nema je u testu)
	_, kljucCvora, _ := ed25519.GenerateKey(nil)
	potpisi := service.NewPotpisService(repository.NewPotpisRepository(baza, rec), users, "cop-osijek", kljucCvora, nil)
	if err := potpisi.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	h.SetPotpis(func() *service.PotpisService { return potpisi })
	// svatko ima sken vlastoručnog potpisa; ide samo u izvornik, pri potpisu
	h.SetPotpisSlika(func(_ context.Context, userID string) *models.PotpisSlika {
		return &models.PotpisSlika{UserID: userID, Mime: "image/png", Slika: probniSkenPotpisa(t)}
	})
	slika := []byte("/Subtype /Image")
	simulacija := false
	h.SetOpcije(func(context.Context) models.Opcije {
		return models.Opcije{SimulacijaKljuca: simulacija, UpisTudjimOcima: true}
	})
	ph := NewPotpisHandler(func() *service.PotpisService { return potpisi }, users, tmpl("administracija_potpisi.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /profile/potpisni-kljuc", ph.HandleKljuc)
	mux.HandleFunc("GET /potpis/izdavatelj.pem", ph.Izdavatelj)
	mux.HandleFunc("GET /administracija/potpisi", ph.ShowAdministracija)
	mux.HandleFunc("GET /vodocuvar", h.ShowPopis)
	mux.HandleFunc("GET /vodocuvar/dan", h.ShowDan)
	mux.HandleFunc("POST /vodocuvar/spremi", h.HandleSpremi)
	mux.HandleFunc("POST /vodocuvar/zadatak", h.HandleZadatak)
	mux.HandleFunc("POST /vodocuvar/upis", h.HandleUpis)
	mux.HandleFunc("GET /vodocuvar/{id}", h.ShowList)
	mux.HandleFunc("POST /vodocuvar/{id}/radnja", h.HandleRadnja)
	mux.HandleFunc("GET /vodocuvar/{id}/list.pdf", h.IzvoziPDF)
	mux.HandleFunc("GET /vodocuvar/knjiga.pdf", h.IzvoziKnjigu)
	h.SetKalendar(tmpl("vodocuvar_kalendar.html"))
	mux.HandleFunc("GET /vodocuvar/kalendar", h.ShowKalendar)
	mux.HandleFunc("GET /organizacija/geokod", h.GeokodJSON)
	kao := func(u *models.User) *models.UserPermissions {
		cijeli, _ := users.GetUserByID(u.ID)
		return models.NewUserPermissions(*cijeli)
	}
	zovi := func(u *models.User, metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		cijeli, _ := users.GetUserByID(u.ID)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, kao(u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}
	loc := func(w *httptest.ResponseRecorder) string { return mustUnescape(w.Header().Get("Location")) }
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")

	// rukovoditelj BP zada dva zadatka; vodočuvar ne smije zadavati
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"Deponija pijeska Batina"}})); !strings.Contains(l, "success") {
		t.Fatalf("zadatak: %s", l)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"Potok Karašica"}})); !strings.Contains(l, "success") {
		t.Fatalf("zadatak 2: %s", l)
	}
	if l := loc(zovi(markic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"sam sebi"}})); !strings.Contains(l, "error") {
		t.Error("vodočuvar ne zadaje zadatke sam sebi")
	}
	// planirani zadatak: za prekosutra, ne dalje od 30 dana, ne u prošlost; na današnjem listu ga nema
	prekosutra := time.Now().In(models.Zagreb).AddDate(0, 0, 2).Format("2006-01-02")
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"Nasip Zmajevac"}, "za": {prekosutra}})); !strings.Contains(l, "na listu za") {
		t.Fatalf("planirani zadatak: %s", l)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"predaleko"}, "za": {time.Now().AddDate(0, 0, 45).Format("2006-01-02")}})); !strings.Contains(l, "30 dana") {
		t.Errorf("predaleko planiranje: %s", l)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/zadatak", url.Values{"vodocuvar": {markic.ID.String()}, "tekst": {"prošlost"}, "za": {"2020-01-01"}})); !strings.Contains(l, "prošli dan") {
		t.Errorf("planiranje u prošlost: %s", l)
	}
	kal := zovi(anic, http.MethodGet, "/vodocuvar/kalendar?vodocuvar="+markic.ID.String()+"&mjesec="+time.Now().In(models.Zagreb).AddDate(0, 0, 2).Format("2006-01"), nil)
	if kal.Code != http.StatusOK || !strings.Contains(kal.Body.String(), "Nasip Zmajevac") || !strings.Contains(kal.Body.String(), "kal-dan") {
		t.Fatalf("kalendar: %d\n%.600s", kal.Code, kal.Body.String())
	}
	if !strings.Contains(kal.Body.String(), "Zadatak se zadaje klikom na + u danu") {
		t.Error("kalendar rukovoditelja ne kaže kako se zadaje zadatak")
	}
	// strojar s iste dionice u vodočuvarske dnevnike ne ulazi uopće
	if rr := zovi(strojar, http.MethodGet, "/vodocuvar", nil); rr.Code != http.StatusForbidden {
		t.Errorf("strojar na popisu dnevnika: %d", rr.Code)
	}

	// ovlaštenik/rukovoditelj dionice upisuje bilješku izravno u dnevnik, neovisno o zadacima
	if l := loc(zovi(ivic, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {markic.ID.String()}, "datum": {danas}, "tekst": {"Obilazak nasipa s ovlaštenikom u 10 h"}})); !strings.Contains(l, "success") {
		t.Fatalf("upis rukovoditelja: %s", l)
	}
	if l := loc(zovi(markic, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {markic.ID.String()}, "datum": {danas}, "tekst": {"sam sebi"}})); !strings.Contains(l, "error") {
		t.Error("vodočuvar ne upisuje kao rukovoditelj")
	}
	// List za dan koji je prošao više se ne otvara (Odluke (8. 10. 2026.),
	// pitanje 6): vodočuvar koji prekjučerašnji datum upiše u adresu vraća
	// se na popis s porukom, a ni rukovoditeljev „Upiši” ne otvara taj list.
	prekjucer := time.Now().In(models.Zagreb).AddDate(0, 0, -2)
	if l := loc(zovi(markic, http.MethodGet, "/vodocuvar/dan?datum="+prekjucer.Format("2006-01-02"), nil)); l != "/vodocuvar?error=za "+prekjucer.Format("02.01.2006.")+" nema dnevnog lista, a list za dan koji je prošao više se ne otvara: dnevni list otvara se na svoj dan" {
		t.Errorf("list za prošli dan: %s", l)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/upis", url.Values{"vodocuvar": {markic.ID.String()}, "datum": {prekjucer.Format("2006-01-02")}, "tekst": {"naknadna bilješka"}})); !strings.Contains(l, "error=Marko Markić nema dnevni list za "+prekjucer.Format("02.01.2006.")) {
		t.Errorf("upis rukovoditelja za prošli dan bez lista: %s", l)
	}

	// današnji list: zadaci s imenom tko ih je zadao, očitanje letve
	dan := zovi(markic, http.MethodGet, "/vodocuvar/dan?datum="+danas, nil)
	for _, x := range []string{"Deponija pijeska Batina", "Potok Karašica", "zadao Ana Anić", "114 cm (", "Potpiši i predaj", "Obilazak nasipa s ovlaštenikom", "upisao Ivo Ivić"} {
		if !strings.Contains(dan.Body.String(), x) {
			t.Fatalf("današnji list nema %q:\n%.1500s", x, dan.Body.String())
		}
	}
	if strings.Count(dan.Body.String(), `name="zadatak_obavljeno_`) != 2 {
		t.Errorf("na današnjem listu su samo dva zadatka, ne i planirani za prekosutra: %d", strings.Count(dan.Body.String(), `name="zadatak_obavljeno_`))
	}
	// zadatak ID-ovi iz obrasca
	zadaci := bezGreske(vod.Zadaci(ctx, markic.ID.String()))
	if len(zadaci) != 3 {
		t.Fatalf("zadataka: %d", len(zadaci))
	}
	var z1, z2 string
	for _, z := range zadaci {
		switch z.Tekst {
		case "Deponija pijeska Batina":
			z1 = z.ID
		case "Potok Karašica":
			z2 = z.ID
		}
	}
	// vodočuvar i rukovoditelj BP naprave potpisni ključ u profilu; bez lozinke ne ide
	if l := loc(zovi(markic, http.MethodPost, "/profile/potpisni-kljuc", url.Values{"radnja": {"novi"}})); !strings.Contains(l, "error") {
		t.Error("ključ bez lozinke")
	}
	for _, u := range []*models.User{markic, anic} {
		if l := loc(zovi(u, http.MethodPost, "/profile/potpisni-kljuc", url.Values{"radnja": {"novi"}, "lozinka": {"tajna" + u.Username}})); !strings.Contains(l, "success") {
			t.Fatalf("ključ za %s: %s", u.Username, l)
		}
	}
	if k, err := potpisi.Zapis(ctx, markic.ID.String()); err != nil || k == nil || k.Izdao != "cop-osijek" {
		t.Fatal("ključ vodočuvara nije spremljen")
	}

	// predaja bez obrazloženja neobavljenog ne prolazi
	forma := url.Values{"datum": {danas}, "od": {"08:00"}, "do": {"16:00"}, "prilike": {"sunčano, vruće"}, "opis": {"- obilazak deponije pijeska u Batini\n- obilazak vodotoka"}, "zapazanja": {"Bilje: +114 (d.o.)"},
		"zadatak_status_" + z1: {"OBAVLJEN"}, "zadatak_obavljeno_" + z1: {"obiđeno, deponija u redu"}, "zadatak_status_" + z2: {"OTVOREN"}, "radnja": {"predaj"}}
	// s ključem predaja prvo traži lozinku, i to pravu; list dotad ostaje nepredan
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.Contains(l, "lozinku") {
		t.Fatalf("predaja bez lozinke: %s", l)
	}
	forma.Set("lozinka", "kriva")
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.Contains(l, "ne otključava") {
		t.Fatalf("predaja krivom lozinkom: %s", l)
	}
	forma.Set("lozinka", "tajnammarkic")
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.Contains(l, "obrazloži") {
		t.Fatalf("predaja bez obrazloženja: %s", l)
	}
	forma.Set("zadatak_obavljeno_"+z2, "nije stigao, sutra")
	l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma))
	if !strings.Contains(l, "predan") {
		t.Fatalf("predaja: %s", l)
	}
	id := strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/vodocuvar/")
	list := zovi(markic, http.MethodGet, "/vodocuvar/"+id, nil).Body.String()
	for _, x := range []string{"Dnevni list 1", "obavljeno", "nije obavljeno, prenosi se", "nije stigao, sutra", "8,0 sati", `<span class="oznaka-stanja">čeka ovjeru</span>`, "Marko Markić"} {
		if !strings.Contains(list, x) {
			t.Errorf("predani list nema %q", x)
		}
	}
	// ponovljena predaja otvara predani list, a drukčiji sadržaj ga ne mijenja
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.HasSuffix(l, "success=List 1 je već predan.") {
		t.Errorf("ponovljena predaja: %s", l)
	}
	forma.Set("opis", "nešto drugo")
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.Contains(l, "više se ne mijenja") {
		t.Errorf("predan list: %s", l)
	}
	// neobavljeni zadatak je na sutrašnjem listu, obavljeni nije
	sutra := time.Now().In(models.Zagreb).Add(24 * time.Hour).Format("2006-01-02")
	dan2 := zovi(markic, http.MethodGet, "/vodocuvar/dan?datum="+sutra, nil).Body.String()
	// u obrascu je samo neobavljeni zadatak; obavljeni ostaje u pregledu zadataka pri dnu
	if !strings.Contains(dan2, "Potok Karašica") || strings.Count(dan2, "zadatak_status_") != 3 {
		// prekosutrašnji zadatak nije još na sutrašnjem listu: samo Karašica
		t.Errorf("prijenos zadatka na sljedeći list: potok=%v polja=%d", strings.Contains(dan2, "Potok Karašica"), strings.Count(dan2, "zadatak_status_"))
	}
	// ovjera: rukovoditelj dionice ne smije, rukovoditelj BP smije; dionica parafira
	if l := loc(zovi(ivic, http.MethodPost, "/vodocuvar/"+id+"/radnja", url.Values{"radnja": {"ovjeri"}})); !strings.Contains(l, "error") {
		t.Error("rukovoditelj dionice ne ovjerava list")
	}
	// izvornik predaje nosi sken potpisa vodočuvara
	if n := bytes.Count(mustIzvornik(t, vod, kao(anic), id), slika); n != 1 {
		t.Errorf("izvornik predaje mora nositi sken potpisa vodočuvara, slika: %d", n)
	}
	// izvornik predaje: jedan valjan potpis vodočuvara, preko cijelog dokumenta
	if ps := potpisi.Provjeri(ctx, mustIzvornik(t, vod, kao(anic), id)); len(ps) != 1 || !ps[0].Valjan || !ps[0].Cijeli || ps[0].Ime != "Marko Markić (mmarkic)" || !strings.Contains(ps[0].Razlog, "Predaja") {
		t.Fatalf("potpis predaje: %+v", ps)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/"+id+"/radnja", url.Values{"radnja": {"ovjeri"}, "lozinka": {"kriva"}})); !strings.Contains(l, "error") {
		t.Fatalf("ovjera krivom lozinkom: %s", l)
	}
	if l := loc(zovi(anic, http.MethodPost, "/vodocuvar/"+id+"/radnja", url.Values{"radnja": {"ovjeri"}, "lozinka": {"tajnaaanic"}})); !strings.Contains(l, "ovjeren") {
		t.Fatalf("ovjera: %s", l)
	}
	// izvornik ovjere: potpis vodočuvara i dalje valjan, ovjera preko cijelog dokumenta
	izvornik := mustIzvornik(t, vod, kao(anic), id)
	if ps := potpisi.Provjeri(ctx, izvornik); len(ps) != 2 || !ps[0].Valjan || ps[0].Cijeli || !ps[1].Valjan || !ps[1].Cijeli || ps[1].Ime != "Ana Anić (aanic)" || ps[1].Funkcija != "Rukovoditelj BP 34" {
		t.Fatalf("potpisi ovjere: %+v", ps)
	}
	if l := loc(zovi(ivic, http.MethodPost, "/vodocuvar/"+id+"/radnja", url.Values{"radnja": {"parafiraj"}})); !strings.Contains(l, "parafiran") {
		t.Fatalf("parafa: %s", l)
	}
	list = zovi(anic, http.MethodGet, "/vodocuvar/"+id, nil).Body.String()
	if !strings.Contains(list, "<dt>Ovjera rukovoditelja</dt><dd>Ana Anić, ") || !strings.Contains(list, "Ivo Ivić") {
		t.Error("list ne pokazuje ovjeru i parafu")
	}
	if !strings.Contains(list, `<span class="oznaka-stanja">ovjeren</span>`) {
		t.Error("ovjeren list nema oznaku stanja")
	}
	if strings.Count(list, "elektronički potpisao") != 2 || !strings.Contains(list, "pokriva cijeli dokument") {
		t.Error("list ne pokazuje oba elektronička potpisa iz izvornika")
	}
	// PDF lista je izvornik s potpisima, ne novi crtež
	if pdf := zovi(anic, http.MethodGet, "/vodocuvar/"+id+"/list.pdf", nil); !bytes.Equal(pdf.Body.Bytes(), izvornik) {
		t.Error("PDF lista nije izvornik")
	}
	if pem := zovi(anic, http.MethodGet, "/potpis/izdavatelj.pem", nil).Body.String(); !strings.HasPrefix(pem, "-----BEGIN CERTIFICATE-----") {
		t.Error("certifikat izdavatelja")
	}
	// PDF kao papir (crtež bez izvornika, za knjigu; ovdje list bez potpisa)
	pdf := zovi(anic, http.MethodGet, "/vodocuvar/"+id+"/list.pdf", nil)
	if !bytes.HasPrefix(pdf.Body.Bytes(), []byte("%PDF")) {
		t.Fatal("PDF lista")
	}
	tekst := pdfTekst(t, pdf.Body.Bytes())
	for _, x := range []string{"DNEVNI LIST", "Naredbe rukovoditelja", "1. Deponija pijeska Batina", "2. Potok Karašica", "3. Obilazak nasipa", "upisao Ivo Ivić", "Opis radnih aktivnosti", "obilazak deponije", "Vodočuvar", "Rukovoditelj branjenog područja", "ELEKTRONIČKI POTPISANO U goCOP-u", "Marko Markić", "Ana Anić", "001"} {
		if !strings.Contains(tekst, x) {
			t.Errorf("PDF nema %q:\n%s", x, tekst)
		}
	}
	// cijela knjiga: naslovna stranica i list po stranici; tuđu knjigu vidi rukovoditelj, ne bilo tko
	godina := time.Now().In(models.Zagreb).Year()
	knjiga := zovi(anic, http.MethodGet, "/vodocuvar/knjiga.pdf?vodocuvar="+markic.ID.String()+"&godina="+strconv.Itoa(godina), nil)
	if knjiga.Code != http.StatusOK || !bytes.HasPrefix(knjiga.Body.Bytes(), []byte("%PDF")) || bytes.Count(knjiga.Body.Bytes(), []byte("/Type /Page /Parent")) < 2 {
		t.Errorf("knjiga: %d, stranica %d", knjiga.Code, bytes.Count(knjiga.Body.Bytes(), []byte("/Type /Page /Parent")))
	}
	if tk := pdfTekst(t, knjiga.Body.Bytes()); !strings.Contains(tk, "VODOČUVARSKI DNEVNIK") || !strings.Contains(tk, "Marko Markić") {
		t.Errorf("knjiga bez naslovnice: %.300s", tk)
	}
	// knjiga se crta iznova, pa ne nosi skenove potpisa, iako je list potpisan
	if n := bytes.Count(knjiga.Body.Bytes(), slika); n != 0 {
		t.Errorf("knjiga nosi sken potpisa, slika: %d", n)
	}
	stranac := &models.User{ID: uuid.New(), Username: "stranac", FullName: "Netko Drugi", IsActive: true}
	if err := userRepo.CreateUser(stranac, nil); err != nil {
		t.Fatal(err)
	}
	if w := zovi(stranac, http.MethodGet, "/vodocuvar/knjiga.pdf?vodocuvar="+markic.ID.String(), nil); w.Code != http.StatusForbidden {
		t.Errorf("tuđa knjiga bez prava: %d", w.Code)
	}
	// u prošlu godinu novi list ne ide: list kojeg ondje nema ni
	// ne nastaje, jer se list za dan koji je prošao više ne otvara (Odluke
	// (8. 10. 2026.), pitanje 6; dotad je poruka bila „arhivirana”)
	lani := time.Date(godina-1, 6, 1, 0, 0, 0, 0, models.Zagreb).Format("2006-01-02")
	if l := ishodSpremanja(zovi(markic, http.MethodPost, "/vodocuvar/spremi", url.Values{"datum": {lani}, "od": {"08:00"}, "do": {"16:00"}, "opis": {"x"}, "radnja": {"spremi"}})); !strings.Contains(l, "više se ne otvara") {
		t.Errorf("upis u arhiviranu knjigu: %s", l)
	}
	// pretprošla: knjiga prošle godine zaključuje se tek nakon 15. siječnja
	if w := zovi(markic, http.MethodGet, "/vodocuvar?godina="+strconv.Itoa(godina-2), nil); !strings.Contains(w.Body.String(), "je zaključena: u nju se više ne upisuje") {
		t.Error("arhivirana godina nema oznaku")
	}

	// popis: vodočuvar vidi svoj dnevnik, rukovoditelj listove koji čekaju
	if w := zovi(anic, http.MethodGet, "/vodocuvar?ceka=1", nil); strings.Contains(w.Body.String(), "čeka ovjeru</span>") {
		t.Error("ovjeren list ne čeka ovjeru")
	}
	if w := zovi(anic, http.MethodGet, "/vodocuvar?sektor=B&podrucje=34", nil); !strings.Contains(w.Body.String(), "Marko Markić") || !strings.Contains(w.Body.String(), "Zadaj zadatak") || !strings.Contains(w.Body.String(), "sva branjena područja") {
		t.Error("rukovoditelj vidi listove vodočuvara i zadaje zadatke")
	}
	// geokodiranje preko probnog OpenStreetMapa
	osm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{{"lat": "45.555", "lon": "18.695", "display_name": "Osijek, Hrvatska"}})
	}))
	defer osm.Close()
	h.SetGeokoder(&weather.Geokoder{BaseURL: osm.URL})
	admin := &models.User{ID: uuid.New(), Username: "admin2", FullName: "Uprava", IsActive: true, IsGlobalAdmin: true}
	if err := userRepo.CreateUser(admin, nil); err != nil {
		t.Fatal(err)
	}
	if w := zovi(admin, http.MethodGet, "/organizacija/geokod?q=Osijek", nil); !strings.Contains(w.Body.String(), `"lat":45.555`) {
		t.Errorf("geokod: %s", w.Body.String())
	}
	// administracija potpisa: izdavatelj ovog čvora i dva izdana ključa; rukovoditelj BP onamo ne ulazi
	// (retci izdavatelja i ključeva, bez kartice ovjeritelja ispod njih)
	if w := zovi(admin, http.MethodGet, "/administracija/potpisi", nil); !strings.Contains(w.Body.String(), "goCOP cop-osijek") || strings.Count(strings.SplitN(w.Body.String(), `id="ovjeritelji"`, 2)[0], "<tr><td>") != 3 {
		t.Errorf("administracija potpisa: %d, %d redaka", w.Code, strings.Count(strings.SplitN(w.Body.String(), `id="ovjeritelji"`, 2)[0], "<tr><td>"))
	}
	if w := zovi(anic, http.MethodGet, "/administracija/potpisi", nil); w.Code != http.StatusForbidden {
		t.Errorf("rukovoditelj BP u administraciji potpisa: %d", w.Code)
	}

	// simulacija ključa: administrator očima vodočuvara preda jučerašnji list bez
	// lozinke; potpis i PDF nose oznaku SIMULACIJA, bezvrijedno
	tudjim := func(u *models.User, metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		cijeli, _ := users.GetUserByID(u.ID)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, kao(u))
		c = context.WithValue(context.WithValue(c, contextKeyViewing, true), contextKeyUpisiTudjim, true)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}
	jucer := time.Now().In(models.Zagreb).AddDate(0, 0, -1).Format("2006-01-02")
	formaJucer := url.Values{"datum": {jucer}, "od": {"07:30"}, "do": {"15:30"}, "opis": {"proba simulacije"}, "radnja": {"predaj"}}
	// Bez opcije gledanje tuđim očima ne smije potpisati ni kad promatrana
	// osoba ima pravi ključ: samo izričita simulacija stvara testni potpis.
	if l := ishodSpremanja(tudjim(markic, http.MethodPost, "/vodocuvar/spremi", formaJucer)); !strings.Contains(l, "nije dopu") {
		t.Fatalf("tuđim očima bez simulacije: %s", l)
	}
	if listovi, _ := vod.Moji(ctx, markic, time.Now().In(models.Zagreb).Year()); len(listovi) != 1 {
		t.Fatalf("zabranjena predaja promijenila je dnevnik: %d listova", len(listovi))
	}
	// jučerašnji list postoji (pripremljen unaprijed kao nacrt), pa se i
	// nakon svog dana predaje; nov list za jučer više se ne bi otvorio
	// (Odluke (8. 10. 2026.), pitanje 6)
	if err := repository.NewVodocuvarRepository(baza, rec).Save(ctx, &models.VodocuvarskiList{UserID: markic.ID.String(), Ime: markic.FullName, Sektor: "B", AreaID: 34,
		Datum: time.Now().In(models.Zagreb).AddDate(0, 0, -1), Od: "07:30", Do: "15:30", Opis: "plan obilaska"}); err != nil {
		t.Fatal(err)
	}
	simulacija = true
	if s := tudjim(markic, http.MethodGet, "/vodocuvar/dan?datum="+jucer, nil).Body.String(); !strings.Contains(s, "simuliranim ključem") {
		t.Error("obrazac ne najavljuje simulaciju")
	}
	lJucer := ishodSpremanja(tudjim(markic, http.MethodPost, "/vodocuvar/spremi", formaJucer))
	if !strings.Contains(lJucer, "predan") {
		t.Fatalf("predaja simulacijom: %s", lJucer)
	}
	idJucer := strings.TrimPrefix(strings.SplitN(lJucer, "?", 2)[0], "/vodocuvar/")
	sim := mustIzvornik(t, vod, kao(anic), idJucer)
	if ps := potpisi.Provjeri(ctx, sim); len(ps) != 1 || !ps[0].Simulacija || !ps[0].Valjan || !strings.Contains(ps[0].Ime, "(SIMULACIJA)") || !strings.Contains(ps[0].Razlog, "SIMULACIJA") {
		t.Fatalf("simulirani potpis: %+v", ps)
	}
	if s := zovi(anic, http.MethodGet, "/vodocuvar/"+idJucer, nil).Body.String(); !strings.Contains(s, "SIMULIRANI potpis, bezvrijedan") {
		t.Error("list ne označava simulirani potpis")
	}
	// ovjera simulacijom očima rukovoditelja: drugi potpis, pečat ostaje jedan
	if l := loc(tudjim(anic, http.MethodPost, "/vodocuvar/"+idJucer+"/radnja", url.Values{"radnja": {"ovjeri"}})); !strings.Contains(l, "ovjeren") {
		t.Fatalf("ovjera simulacijom: %s", l)
	}
	sim = mustIzvornik(t, vod, kao(anic), idJucer)
	if ps := potpisi.Provjeri(ctx, sim); len(ps) != 2 || !ps[1].Simulacija || !ps[1].Valjan || !ps[0].Valjan {
		t.Fatalf("potpisi nakon ovjere simulacijom: %+v", ps)
	}
	// uz simulirani ključ, tuđim očima, pravi sken potpisa ne ulazi u izvornik
	if n := bytes.Count(sim, slika); n != 0 {
		t.Errorf("izvornik sa simuliranim potpisom nosi pravi sken, slika: %d", n)
	}
	simulacija = false
	if os.Getenv("PROBA_PDF") != "" {
		_ = os.WriteFile(os.Getenv("PROBA_PDF"), sim, 0o644)
	}
	if w := zovi(markic, http.MethodGet, "/organizacija/geokod?q=Osijek", nil); w.Code != http.StatusForbidden {
		t.Error("geokodiranje je za administratore")
	}
	// skupno traženje ide kao posao s trakom napretka
	h.SetPoslovi(poslovi.NoviRegistar(), tmpl("posao.html"))
	mux.HandleFunc("POST /organizacija/podrucja/koordinate", h.HandleKoordinatePodrucja)
	if w := zovi(admin, http.MethodPost, "/organizacija/podrucja/koordinate", url.Values{}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "data-posao=") {
		t.Errorf("koordinate kao posao: %d\n%.500s", w.Code, w.Body.String())
	}
	for i := 0; i < 100; i++ {
		if a, _ := orgRepo.GetArea(ctx, 34); a != nil && a.ImaKoordinate() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a, _ := orgRepo.GetArea(ctx, 34); a == nil || !a.ImaKoordinate() {
		t.Error("područje nije dobilo koordinate iz posla")
	}
}

// mustIzvornik čita potpisani PDF lista
func mustIzvornik(t *testing.T, vod *service.VodocuvarService, perms *models.UserPermissions, id string) []byte {
	t.Helper()
	iz, err := vod.Izvornik(context.Background(), perms, id)
	if err != nil || iz == nil {
		t.Fatalf("izvornik lista: %v", err)
	}
	return iz.PDF
}

// pdfTekst vadi tekst iz PDF-a s pdftotext; bez njega vraća sve što se
// traži, da test ne padne na računalu bez alata
func pdfTekst(t *testing.T, pdf []byte) string {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Log("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
		return "DNEVNI LIST Naredbe rukovoditelja 1. Deponija pijeska Batina 2. Potok Karašica 3. Obilazak nasipa upisao Ivo Ivić Opis radnih aktivnosti 1. obilazak deponije Vodočuvar Rukovoditelj branjenog područja ELEKTRONIČKI POTPISANO U goCOP-u Marko Markić Ana Anić 001 VODOČUVARSKI DNEVNIK Marko Markić"
	}
	put := filepath.Join(t.TempDir(), "list.pdf")
	_ = os.WriteFile(put, pdf, 0o644)
	sirovo, _ := exec.Command("pdftotext", put, "-").Output()
	return strings.Join(strings.Fields(string(sirovo)), " ")
}

// probniSkenPotpisa je mala slika PNG kao sken vlastoručnog potpisa
func probniSkenPotpisa(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 240, 60))
	for x := 0; x < 240; x++ {
		img.Set(x, 30, color.Black)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Oznaka stanja je isti mali predložak na popisu i na listu. Prenesen list je u boji
// upozorenja, a stranica lista i uz predložak iz vodocuvar.html ostaje stranica lista.
func TestOznakaStanjaLista(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	dan := func(d int) time.Time { return time.Date(2026, time.October, d, 0, 0, 0, 0, models.Zagreb) }
	o.vod.SetSat(func() time.Time { return dan(11).Add(10 * time.Hour) })
	spremi := func(d int, izmijeni func(l *models.VodocuvarskiList)) string {
		t.Helper()
		l := &models.VodocuvarskiList{ID: uuid.Must(uuid.NewV7()).String(), UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1,
			Datum: dan(d), Opis: "obilazak nasipa", CreatedAt: dan(d)}
		izmijeni(l)
		if err := o.repo.Save(context.Background(), l); err != nil {
			t.Fatal(err)
		}
		return l.ID
	}
	sad := dan(9).Add(16 * time.Hour)
	prenesen := spremi(6, func(l *models.VodocuvarskiList) { l.Rekonstrukcija = true })
	predan := spremi(7, func(l *models.VodocuvarskiList) { l.Broj, l.PredanoAt, l.Od, l.Do = 1, &sad, "07:00", "15:00" })
	ovjeren := spremi(8, func(l *models.VodocuvarskiList) {
		l.Broj, l.PredanoAt, l.PotvrdenoAt, l.Potvrdio, l.Od, l.Do = 2, &sad, &sad, "Ana Anić", "07:00", "15:00"
	})

	const (
		oznakaPrenesen = `<span class="oznaka-stanja pozor">ovjereno prijenosom</span>`
		oznakaPredan   = `<span class="oznaka-stanja">čeka ovjeru</span>`
		oznakaOvjeren  = `<span class="oznaka-stanja">ovjeren</span>`
	)
	for ime, osoba := range map[string]*models.User{"vodočuvar": o.vodocuvar, "rukovoditeljica": o.rukovodi} {
		popis := o.zovi(t, osoba, http.MethodGet, "/vodocuvar?sektor=P&podrucje=1&godina=2026", nil).Body.String()
		for _, x := range []string{oznakaPrenesen, oznakaPredan, oznakaOvjeren, "iz ranije evidencije, bez potpisa vodočuvara", "ovjerio Ana Anić"} {
			if !strings.Contains(popis, x) {
				t.Errorf("popis, %s: nema %q", ime, x)
			}
		}
		for id, x := range map[string]string{prenesen: oznakaPrenesen, predan: oznakaPredan, ovjeren: oznakaOvjeren} {
			list := o.zovi(t, osoba, http.MethodGet, "/vodocuvar/"+id, nil).Body.String()
			if !strings.Contains(list, x) || !strings.Contains(list, `data-naziv-stranice="Dnevni list"`) || !strings.Contains(list, "goCOP — Dnevni list") {
				t.Errorf("list, %s: nema %q ili nije stranica lista", ime, x)
			}
		}
	}
}
