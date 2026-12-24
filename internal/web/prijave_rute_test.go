package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/service"
	webassets "gocop/web"
)

func probnaSlika(w, h int, boja color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, boja)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// provjeriObrazacPrijave čuva ono o čemu ovise spremanje, karta i dokaz na fotografijama:
// imena polja, polje za kameru i uputu o GPS-u, koja ne smije u sklopljeni dio.
func provjeriObrazacPrijave(t *testing.T, s string) {
	t.Helper()
	for _, zeli := range []string{
		`action="/prijave" enctype="multipart/form-data"`, `name="id"`, `name="datum"`, `name="naslov"`, `name="opis"`,
		`name="vodotok" list="vode"`, `name="objekt" list="objekti"`, `name="element" list="elementi"`, `name="vaznost" list="vaznosti"`,
		`name="dionica"`, `name="stacionaza"`, `id="lat" name="lat"`, `id="lon" name="lon"`, `id="gps"`, `id="ocisti-tocku"`,
		`name="slike" accept="image/jpeg,image/png" multiple capture="environment"`, "Snimi fotografiju",
		`class="karta-izbor"`, "karta-platno", "data-plocice", "karta-bez-mreze", "koordinate možeš upisati i ručno",
	} {
		if !strings.Contains(s, zeli) {
			t.Errorf("obrazac prijave bez %q", zeli)
		}
	}
	// Okvir stranice ima svoj obrazac za prijavu greške, s istim imenom polja.
	if _, vrste, _ := strings.Cut(s, `class="vrste-prijave"`); strings.Count(strings.SplitN(vrste, "</fieldset>", 2)[0], `type="radio" name="vrsta"`) != len(models.VrstePrijava) {
		t.Errorf("obrazac prijave mora imati %d izbora vrste", len(models.VrstePrijava))
	}
	if strings.Contains(s, "Snimi ili dodaj") {
		t.Error("na telefonu polje otvara kameru, natpis ne smije nuditi dodavanje")
	}
	gps, sklopljeno := strings.Index(s, "Snimaj s uključenim GPS-om"), strings.Index(s, "</details>")
	if gps < 0 || sklopljeno < 0 || gps < sklopljeno {
		t.Error("uputa o GPS-u mora biti vidljiva, izvan sklopljenog dijela")
	}
}

// Prijava s terena kroz rute: vodočuvar sastavi nacrt s fotografijama i
// mjestom, objavi ga i potpiše svojim ključem; prijava dobije broj, potpisani
// PDF s ugrađenim slikama postaje izvornik, upis ide na njegov dnevni list;
// rukovoditelj je vidi tek objavljenu i označi riješenom; izvorne slike se brišu
// nakon roka, a PDF ih zadrži; strojar u prijave ne ulazi.
func TestPrijaveSTerenaKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prijave.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	spremiste, err := sadrzaj.Otvori(filepath.Join(t.TempDir(), "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer spremiste.Zatvori()
	prijasnje := repository.Spremiste()
	repository.SetSpremiste(spremiste)
	defer repository.SetSpremiste(prijasnje)
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, address, phone, email) VALUES ('B', 'Sektor B', 'VGO za Dunav i donju Dravu, Osijek', 'COP Osijek', 'Splavarska 2a, 31000 Osijek', '031/252-802', 'copos@voda.hr')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter, latitude, longitude) VALUES (34, 'B', 'međudržavne rijeke Drava i Dunav', 'VGI Baranja', 'Osijek', 45.7, 18.8)`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.1', 34, 'B', 'd.o. r. Dunav', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-osijek")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	ctx := context.Background()
	b, bp := "B", 34
	anic := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true}
	if err := userRepo.CreateUser(anic, &models.Duty{Title: "Rukovoditelj BP 34", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &b, AreaID: &bp, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	ivic := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true}
	if err := userRepo.CreateUser(ivic, &models.Duty{Title: "Vodočuvar Batina", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	strojar := &models.User{ID: uuid.New(), Username: "ivaivic", FullName: "Iva Ivić", IsActive: true}
	if err := userRepo.CreateUser(strojar, &models.Duty{Title: "Strojar", Role: models.RoleMachinist, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	operater := &models.User{ID: uuid.New(), Username: "pperic", FullName: "Pero Perić", IsActive: true}
	if err := userRepo.CreateUser(operater, &models.Duty{Title: "Dežurni operater", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &b, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	poslovodja := &models.User{ID: uuid.New(), Username: "mmarkic", FullName: "Marko Markić", IsActive: true, OrgType: models.OrgPravnaOsoba}
	if err := userRepo.CreateUser(poslovodja, &models.Duty{Title: "Poslovođa izvođača", Role: models.RoleServiceLeaderForeman, ScopeType: models.ScopeArea, SectorID: &b, AreaID: &bp, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	orgRepo := repository.NewOrgRepository(baza, rec)
	vod := service.NewVodocuvarService(repository.NewVodocuvarRepository(baza, rec), users, "cop-osijek")
	vod.SetOrg(orgRepo)
	prijaveRepo := repository.NewPrijavaRepository(baza, rec)
	prijave := service.NewPrijavaService(prijaveRepo, users, vod, "cop-osijek")
	_, kljucCvora, _ := ed25519.GenerateKey(nil)
	potpisi := service.NewPotpisService(repository.NewPotpisRepository(baza, rec), users, "cop-osijek", kljucCvora, nil)
	if err := potpisi.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	vodH := NewVodocuvarHandler(func() *service.VodocuvarService { return vod }, users, func() *repository.OrgRepository { return orgRepo }, tmpl("vodocuvar.html"), tmpl("vodocuvar_list.html"))
	vodH.SetPotpis(func() *service.PotpisService { return potpisi })
	vodH.SetOpcije(func(context.Context) models.Opcije { return models.Opcije{} })
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, users, vodH, tmpl("prijave.html"), tmpl("prijava_form.html"), tmpl("prijava.html"))
	// pločice karte s probnog poslužitelja: svaka je ista zelena pločica
	plocica := probnaSlika(256, 256, color.RGBA{120, 170, 110, 255})
	plocice := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ".png") || r.Header.Get("Referer") == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(plocica)
	}))
	defer plocice.Close()
	h.SetKarta(func() KartaPostavke {
		return KartaPostavke{Plocice: plocice.URL + "/{z}/{x}/{y}.png", Zasluge: "probne pločice", NajviseZ: 17}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /prijave", h.ShowPopis)
	mux.HandleFunc("GET /prijave/nova", h.ShowForm)
	mux.HandleFunc("POST /prijave", h.HandleSpremi)
	mux.HandleFunc("GET /prijave/{id}", h.ShowPrijava)
	mux.HandleFunc("GET /prijave/{id}/uredi", h.ShowForm)
	mux.HandleFunc("POST /prijave/{id}/radnja", h.HandleRadnja)
	mux.HandleFunc("GET /prijave/{id}/slika/{sid}", h.Slika)
	mux.HandleFunc("GET /prijave/{id}/prijava.pdf", h.IzvoziPDF)
	mux.HandleFunc("GET /vodocuvar/{id}", vodH.ShowList)
	kao := func(u *models.User) *models.UserPermissions {
		cijeli, _ := users.GetUserByID(u.ID)
		return models.NewUserPermissions(*cijeli)
	}
	zovi := func(u *models.User, r *http.Request) *httptest.ResponseRecorder {
		cijeli, _ := users.GetUserByID(u.ID)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, kao(u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}
	forma := func(u *models.User, metoda, putanja string, v url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(metoda, putanja, strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return zovi(u, r)
	}
	get := func(u *models.User, putanja string) *httptest.ResponseRecorder {
		return zovi(u, httptest.NewRequest(http.MethodGet, putanja, nil))
	}
	loc := func(w *httptest.ResponseRecorder) string {
		l, _ := url.QueryUnescape(w.Header().Get("Location"))
		return l
	}

	// strojar u prijave ne ulazi; vodočuvar otvara obrazac
	if w := get(strojar, "/prijave"); w.Code != http.StatusForbidden {
		t.Errorf("strojar na prijavama: %d", w.Code)
	}
	nova := get(ivic, "/prijave/nova").Body.String()
	if !strings.Contains(nova, "data-naziv-stranice>Nova prijava</h1>") || !strings.Contains(nova, "karta-izbor") {
		t.Fatal("obrazac nove prijave")
	}
	provjeriObrazacPrijave(t, nova)
	// Oznaka izabranog ide preko input:checked + span, pa natpis mora odmah slijediti polje.
	if !strings.Contains(nova, `value="OBAVIJEST" required checked><span>`+models.VrstaPrijaveLabel(models.VrstePrijava[0])+`</span>`) {
		t.Error("nova prijava: zadana vrsta mora ostati Obavijest, s natpisom odmah iza polja")
	}
	if !strings.Contains(nova, `<details class="vise-o-mjestu" >`) {
		t.Error("nova prijava: Više o mjestu mora biti sklopljeno dok ništa nije upisano")
	}
	if s := get(ivic, "/prijave/nova?error=Nacrt+nije+spremljen").Body.String(); strings.Count(s, "Nacrt nije spremljen") != 1 {
		t.Error("poruka o grešci mora se ispisati jednom, u okviru stranice")
	}

	// nacrt s dvije fotografije i mjestom
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	for k, v := range map[string]string{"vrsta": "PRIJAVA", "naslov": "Oštećena rampa na dravskom nasipu", "opis": "Rampa na st. 25+500 je odrezana brava; prolaz vozila slobodan.", "datum": danas,
		"vodotok": "Drava", "dionica": "B.34.1", "stacionaza": "25+500", "lat": "45.6512", "lon": "18.7734", "element": "nasip", "vaznost": "HRVATSKE VODE – JVD"} {
		_ = mw.WriteField(k, v)
	}
	for i, boja := range []color.RGBA{{200, 30, 30, 255}, {30, 30, 200, 255}} {
		fw, _ := mw.CreateFormFile("slike", []string{"rampa.png", "brava.png"}[i])
		_, _ = fw.Write(probnaSlika(2400, 1800, boja))
	}
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/prijave", &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	l := loc(zovi(ivic, r))
	if !strings.Contains(l, "success") || !strings.Contains(l, "2 fotografije") {
		t.Fatalf("nacrt: %s", l)
	}
	id := strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/prijave/")
	p, _ := prijave.Get(ctx, kao(ivic), id)
	if p == nil || p.Status != models.PrijavaNacrt || len(p.Slike) != 2 || p.Slike[0].Sirina != 1000 || p.Slike[0].Visina != 750 || p.Slike[0].Bajtova > 300<<10 || !p.ImaKoordinate() || p.AreaID != 34 {
		t.Fatalf("nacrt: %+v", p)
	}
	// fotografija koja u zaglavlju ima previše točaka ne prilaže se nacrtu
	tijelo.Reset()
	mw = multipart.NewWriter(&tijelo)
	for k, v := range map[string]string{"id": id, "vrsta": "PRIJAVA", "naslov": "Oštećena rampa na dravskom nasipu", "opis": "Rampa na st. 25+500 je odrezana brava; prolaz vozila slobodan.", "datum": danas,
		"vodotok": "Drava", "dionica": "B.34.1", "stacionaza": "25+500", "lat": "45.6512", "lon": "18.7734", "element": "nasip", "vaznost": "HRVATSKE VODE – JVD"} {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	// ni dobra fotografija uz nju
	fw, err := mw.CreateFormFile("slike", "dobra.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(probnaSlika(40, 30, color.RGBA{30, 200, 30, 255})); err != nil {
		t.Fatal(err)
	}
	fw, err = mw.CreateFormFile("slike", "golema.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(pngSMjerama(t, 50000, 50000)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest(http.MethodPost, "/prijave", &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if l := loc(zovi(ivic, r)); !strings.Contains(l, "error") || !strings.HasPrefix(l, "/prijave/"+id+"/uredi") || !strings.Contains(l, "Nacrt nije spremljen: fotografija golema.png ne može se dodati: slika je prevelika (previše točaka)") {
		t.Errorf("fotografija s previše točaka: %s", l)
	}
	if p, err = prijave.Get(ctx, kao(ivic), id); err != nil || p == nil || len(p.Slike) != 2 {
		t.Fatalf("nacrt nakon odbijene fotografije: %v %+v", err, p)
	}
	uredi := get(ivic, "/prijave/"+id+"/uredi").Body.String()
	provjeriObrazacPrijave(t, uredi)
	for _, zeli := range []string{"data-naziv-stranice>Nacrt prijave</h1>", "Fotografije (2)", `value="PRIJAVA" required checked`, `<details class="vise-o-mjestu" open>`, `value="B.34.1"`} {
		if !strings.Contains(uredi, zeli) {
			t.Errorf("obrazac nacrta bez %q", zeli)
		}
	}
	// Ukloni ostaje na pregledu nacrta, na obrascu bi se izgubilo neupisano.
	if strings.Contains(uredi, "obrisi-sliku") {
		t.Error("obrazac nacrta ne smije imati uklanjanje fotografije")
	}
	if s := get(ivic, "/prijave/"+id).Body.String(); !strings.Contains(s, "Oštećena rampa") || !strings.Contains(s, "Objavi i potpiši") || strings.Count(s, "/slika/") < 2 || !strings.Contains(s, "karta-letve") {
		t.Error("stranica nacrta")
	}
	if w := get(ivic, "/prijave/"+id+"/slika/"+p.Slike[0].ID); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("slika: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	// nacrt vidi samo vodočuvar
	if w := get(anic, "/prijave/"+id); w.Code != http.StatusNotFound {
		t.Errorf("rukovoditelj vidi tuđi nacrt: %d", w.Code)
	}
	if w := forma(anic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"objavi"}}); !strings.Contains(loc(w), "error") {
		t.Error("rukovoditelj objavio tuđi nacrt")
	}

	// dok fotografija nije na ovom računalu, stranica umjesto gumba kaže koja
	// nedostaje, a objava ne prolazi
	drugaSlika, err := prijaveRepo.Slika(ctx, p.Slike[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := prijaveRepo.DeleteSlika(ctx, id, p.Slike[1].ID); err != nil {
		t.Fatal(err)
	}
	const bezDruge = "na ovom računalu nema fotografije 2 (brava.png)"
	if s := get(ivic, "/prijave/"+id).Body.String(); !strings.Contains(s, "Prijava se još ne može objaviti: "+bezDruge) || strings.Contains(s, `value="objavi"`) {
		t.Error("nacrt bez fotografije: stranica nudi objavu ili ne kaže zašto je nema")
	}
	if l := loc(forma(ivic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"objavi"}})); !strings.Contains(l, "error=Prijava nije objavljena: "+bezDruge) {
		t.Errorf("objava bez fotografije: %s", l)
	}
	if err := prijaveRepo.SaveSlika(ctx, p.Slike[1].ID, p, drugaSlika); err != nil {
		t.Fatal(err)
	}

	// objava: s ključem traži lozinku; potpisani PDF je izvornik, upis na listu
	if _, err := potpisi.Novi(ctx, ivic, "tajnaiivic"); err != nil {
		t.Fatal(err)
	}
	if l := loc(forma(ivic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"objavi"}})); !strings.Contains(l, "lozinku") {
		t.Fatalf("objava bez lozinke: %s", l)
	}
	if l := loc(forma(ivic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"objavi"}, "lozinka": {"tajnaiivic"}})); !strings.Contains(l, "potpisana") {
		t.Fatalf("objava: %s", l)
	}
	p, _ = prijave.Get(ctx, kao(ivic), id)
	if p == nil || !p.Objavljena() || p.Broj != 1 || p.Oznaka() != "B-T-1/"+danas[:4] || p.ListID == "" || p.ListBroj != 1 {
		t.Fatalf("objavljena prijava: %+v", p)
	}
	iz, _ := prijaveRepo.Izvornik(ctx, id)
	if iz == nil || len(iz.PDF) < 20<<10 {
		t.Fatalf("izvornik: %v", iz != nil)
	}
	if put := os.Getenv("PROBA_PDF"); put != "" {
		_ = os.WriteFile(put, iz.PDF, 0o644)
	}
	if ps := potpisi.Provjeri(ctx, iz.PDF); len(ps) != 1 || !ps[0].Valjan || !ps[0].Cijeli || ps[0].Ime != "Ivo Ivić (iivic)" || !strings.Contains(ps[0].Razlog, "B-T-1") {
		t.Fatalf("potpis izvornika: %+v", ps)
	}
	// dokument kao dosadašnja tiskana prijava: zaglavlje, štambilj, podaci,
	// opis, potpis; pa karta i po jedna stranica za svaku fotografiju
	if !bytes.Contains(iz.PDF, []byte("/Count 2 >>")) {
		t.Error("izvornik nema 2 stranice (prijava s kartom, pa dvije fotografije)")
	}
	if tekst := pdfTekst(t, iz.PDF); !strings.Contains(tekst, "DNEVNI LIST") && (!strings.Contains(tekst, "OŠTEĆENA RAMPA") || !strings.Contains(tekst, "Klasifikacijska oznaka") || !strings.Contains(tekst, "Naziv vodotoka:") || !strings.Contains(tekst, "NASIP") || !strings.Contains(tekst, "Lokacija na karti") || !strings.Contains(tekst, "Fotografija 2 od 2") || !strings.Contains(tekst, "dnevni list vodočuvara 001") || !strings.Contains(tekst, "provjera u goCOP-u")) {
		t.Errorf("tekst PDF-a: %.600s", tekst)
	}
	listovi, _ := vod.Moji(ctx, ivic, time.Now().In(models.Zagreb).Year())
	if len(listovi) != 1 || len(listovi[0].Prijave) != 1 || listovi[0].Prijave[0].Oznaka != p.Oznaka() || listovi[0].Broj != 1 {
		t.Fatalf("dnevni list nakon objave: %+v", listovi)
	}
	if s := get(ivic, "/vodocuvar/"+listovi[0].ID).Body.String(); !strings.Contains(s, "Prijava s terena B-T-1") {
		t.Error("list ne pokazuje prijavu")
	}
	// objavljena se ne mijenja; PDF s rute je izvornik
	if l := loc(get(ivic, "/prijave/"+id+"/uredi")); !strings.Contains(l, "error") {
		t.Error("objavljena prijava se uređuje")
	}
	// spremanje iz obrasca otvorenog prije objave: obrasca više nema, pa
	// popis uz poruku pokaže upisano; tko bez zaduženja ne otvara ni popis,
	// to vidi na početnoj
	posalji := func(u *models.User, id string) string {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		for k, v := range map[string]string{"id": id, "vrsta": "PRIJAVA", "naslov": "Oštećena rampa", "opis": "dopisano poslije objave"} {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/prijave", &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		return loc(zovi(u, r))
	}
	if l := posalji(ivic, id); l != "/prijave?nesacuvano=1&error=Nacrt nije spremljen: "+zastoBezObrasca(service.ErrNijeNacrt) {
		t.Errorf("spremanje objavljene prijave: %s", l)
	}
	if l := posalji(strojar, ""); l != "/?nesacuvano=1&error=Nacrt nije spremljen: "+zastoBezObrasca(service.ErrNijeVodocuvar) {
		t.Errorf("nova prijava bez zaduženja: %s", l)
	}
	r = httptest.NewRequest(http.MethodPost, "/prijave", nil)
	r.Header.Set("Referer", "https://primjer.hr/prijave/01a2a75d-e69b-7269-85ce-8533b17d879d/uredi")
	if l := loc(zovi(ivic, r)); l != "/prijave?nesacuvano=1&error=Nacrt nije spremljen: "+errNacrtObrisan.Error() {
		t.Errorf("spremanje obrisanog nacrta: %s", l)
	}
	if l := loc(forma(ivic, http.MethodPost, "/prijave", url.Values{})); l != "/prijave/nova?error=Nacrt nije spremljen: "+errFotografijeNisuStigle.Error() {
		t.Errorf("obrazac koji nije stigao cijeli: %s", l)
	}
	if w := get(anic, "/prijave/"+id+"/prijava.pdf"); !bytes.Equal(w.Body.Bytes(), iz.PDF) {
		t.Error("PDF s rute nije izvornik")
	}

	// rukovoditelj sad vidi prijavu, na popisu i pojedinačno, i označi je riješenom
	if s := get(anic, "/prijave").Body.String(); !strings.Contains(s, "B-T-1") || !strings.Contains(s, "Oštećena rampa") {
		t.Error("popis rukovoditelja")
	}
	if s := get(anic, "/prijave/"+id).Body.String(); !strings.Contains(s, "Pregledano, riješeno") || !strings.Contains(s, "elektronički potpisao") {
		t.Error("stranica objavljene prijave za rukovoditelja")
	}
	// bez Dokumentacije poveznica na dnevni list ne vodi na 403: rukovoditelj
	// je ne vidi, a vodočuvar svoj list otvara i bez nje
	bezDnevnika := func(u *models.User) string {
		r := httptest.NewRequest(http.MethodGet, "/prijave/"+id, nil)
		return zovi(u, r.WithContext(context.WithValue(r.Context(), contextKeyModules, models.Visibility{models.ModuleField: true}))).Body.String()
	}
	if s := bezDnevnika(anic); strings.Contains(s, `href="/vodocuvar/`) || !strings.Contains(s, "list 001/") {
		t.Error("bez Dokumentacije rukovoditelj vidi poveznicu na dnevni list, ili ne vidi broj lista")
	}
	if s := bezDnevnika(ivic); !strings.Contains(s, `href="/vodocuvar/`) {
		t.Error("vodočuvar bez Dokumentacije ne vidi poveznicu na svoj dnevni list")
	}
	// prijave idu s dnevnikom: po Odlukama (8. 10. 2026.), pitanje 1,
	// dežurni operater sektora vidi dnevnik pa i objavljene prijave, na
	// popisu i pojedinačno, a voditelj usluga / poslovođa izvođača na istom
	// području ne vidi ni jedno
	if w := get(operater, "/prijave"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "B-T-1") {
		t.Errorf("operater na popisu prijava: %d", w.Code)
	}
	if w := get(operater, "/prijave/"+id); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Oštećena rampa") {
		t.Errorf("operater na objavljenoj prijavi: %d", w.Code)
	}
	if w := get(poslovodja, "/prijave"); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "B-T-1") {
		t.Errorf("poslovođa na popisu prijava: %d", w.Code)
	}
	// i pojedinačna prijava mu daje zabranu s objašnjenjem, kao popis
	if w := get(poslovodja, "/prijave/"+id); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "izvođači dnevnike usluga") || strings.Contains(w.Body.String(), "Oštećena rampa") {
		t.Errorf("poslovođa na objavljenoj prijavi: %d %.200s", w.Code, w.Body.String())
	}
	if l := loc(forma(ivic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"rijesi"}})); !strings.Contains(l, "error") {
		t.Error("vodočuvar riješio")
	}
	// urudžba: pisarnica dala klasu i urbroj; upisuju se naknadno kao bilješka
	// preko štambilja na potpisanom PDF-u, bez parafa: potpis vodočuvara i dalje vrijedi
	if l := loc(forma(anic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"urudzbiraj"}, "klasa": {"325-02/26-01/0000513"}, "urbroj": {"374-26-274"}, "primljeno": {danas}})); !strings.Contains(l, "upisani") {
		t.Fatalf("urudžba: %s", l)
	}
	if p, _ = prijave.Get(ctx, kao(anic), id); p.Klasa != "325-02/26-01/0000513" || p.Urbroj != "374-26-274" || p.PrimljenoAt == nil || p.Rijesena() {
		t.Fatalf("urudžba: %+v", p)
	}
	iz2, _ := prijaveRepo.Izvornik(ctx, id)
	if iz2 == nil || !bytes.HasPrefix(iz2.PDF, iz.PDF) || !bytes.Contains(iz2.PDF, []byte("/Name /goCOPUrudzba")) || bytes.Contains(iz.PDF, []byte("goCOPUrudzba")) {
		t.Fatal("bilješka urudžbe nije dopisana na potpisani izvornik kao dodatak")
	}
	if ps := potpisi.Provjeri(ctx, iz2.PDF); len(ps) != 1 || !ps[0].Valjan || ps[0].Cijeli {
		t.Fatalf("potpis vodočuvara nakon urudžbe: %+v", ps)
	}
	if l := loc(forma(anic, http.MethodPost, "/prijave/"+id+"/radnja", url.Values{"radnja": {"rijesi"}})); !strings.Contains(l, "rije") {
		t.Fatalf("rješavanje: %s", l)
	}
	if p, _ = prijave.Get(ctx, kao(anic), id); !p.Rijesena() {
		t.Fatalf("riješena: %+v", p)
	}
	iz = iz2
	if s := get(anic, "/prijave/"+id).Body.String(); !strings.Contains(s, "URBROJ 374-26-274") {
		t.Error("stranica ne pokazuje urudžbu")
	}

	// izvorne slike se brišu nakon roka; PDF ih zadrži, stranica to kaže
	if n, _ := prijave.ObrisiStareSlike(ctx, 0); n != 0 {
		t.Errorf("rok 180 dana obrisao svježe slike: %d", n)
	}
	if n, _ := prijaveRepo.ObrisiStareSlike(ctx, time.Now().Add(time.Hour)); n != 2 {
		t.Errorf("brisanje nakon roka: %d", n)
	}
	if w := get(anic, "/prijave/"+id+"/slika/"+p.Slike[0].ID); w.Code != http.StatusNotFound {
		t.Errorf("obrisana slika još služi: %d", w.Code)
	}
	if iz2, _ := prijaveRepo.Izvornik(ctx, id); iz2 == nil || !bytes.Equal(iz2.PDF, iz.PDF) {
		t.Error("PDF promijenjen brisanjem slika")
	}
	if s := get(anic, "/prijave/"+id).Body.String(); !strings.Contains(s, "nema-slike") {
		t.Error("stranica bez napomene o slikama u PDF-u")
	}
}
