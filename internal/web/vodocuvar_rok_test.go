package web

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Listovi iz prosinca predaju se do 15. siječnja (Odluke (23. 12. 2026.)):
// stranice kažu do kada, a od 16. siječnja da je knjiga zaključena. Osobe su
// izmišljene: vodočuvar Pero Perić, rukovoditeljica Ana Anić. Godine su
// prošle, jer stranica lista budući dan prepoznaje po stvarnom satu.

var (
	silvestrovo24 = time.Date(2024, time.December, 31, 0, 0, 0, 0, models.Zagreb)
	uRoku         = time.Date(2025, time.January, 15, 23, 59, 0, 0, models.Zagreb)
	poslijeRoka   = time.Date(2025, time.January, 16, 0, 1, 0, 0, models.Zagreb)
)

func (o *okolinaDnevnika) nacrtLista(t *testing.T, dan time.Time) *models.VodocuvarskiList {
	t.Helper()
	l := &models.VodocuvarskiList{ID: uuid.Must(uuid.NewV7()).String(), UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1,
		Datum: dan, Broj: dan.YearDay(), Od: "07:00", Do: "15:00", Opis: "obilazak nasipa", CreatedAt: dan.Add(8 * time.Hour)}
	if err := o.repo.Save(context.Background(), l); err != nil {
		t.Fatal(err)
	}
	return l
}

func (o *okolinaDnevnika) stranica(t *testing.T, u *models.User, putanja string) string {
	t.Helper()
	return o.zovi(t, u, http.MethodGet, putanja, nil).Body.String()
}

func ocekuj(t *testing.T, sto, html string, ima, nema []string) {
	t.Helper()
	for _, x := range ima {
		if !strings.Contains(html, x) {
			t.Errorf("%s: nema %q", sto, x)
		}
	}
	for _, x := range nema {
		if strings.Contains(html, x) {
			t.Errorf("%s: ne smije pisati %q", sto, x)
		}
	}
}

const (
	gumbSpremi  = `name="radnja" value="spremi">Spremi</button>`
	gumbPredaj  = `name="radnja" value="predaj"`
	gumbObrisi  = `name="radnja" value="obrisi"`
	rokNaListu  = "List je iz prošle godine. Možeš ga dopuniti i predati do 15. siječnja 2025.</div>"
	prosaoRok   = "Ovaj list više ne možeš spremiti ni predati. Knjiga za 2024. zaključena je nakon 15. siječnja 2025.</div>"
	zakljucena  = "Knjiga za 2024. je zaključena: u nju se više ne upisuje, a predane listove rukovoditelji i dalje mogu parafirati i ovjeriti."
	oznakaArhiv = `<span class="oznaka-stanja">arhiva</span>`
)

func TestStranicaListaIzProsleGodine(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	list := o.nacrtLista(t, silvestrovo24)
	putanja := "/vodocuvar/" + list.ID

	o.vod.SetSat(func() time.Time { return silvestrovo24.Add(20 * time.Hour) })
	ocekuj(t, "31. prosinca", o.stranica(t, o.vodocuvar, putanja), []string{gumbSpremi, gumbPredaj}, []string{"List je iz prošle godine", "Ovaj list više ne možeš"})

	o.vod.SetSat(func() time.Time { return poslijeRoka })
	ocekuj(t, "16. siječnja", o.stranica(t, o.vodocuvar, putanja), []string{prosaoRok, `value="spremi" disabled`, gumbObrisi}, []string{gumbSpremi, gumbPredaj, rokNaListu})

	o.vod.SetSat(func() time.Time { return uRoku })
	ocekuj(t, "15. siječnja", o.stranica(t, o.vodocuvar, putanja), []string{rokNaListu, gumbSpremi, gumbPredaj}, []string{prosaoRok})
	ocekuj(t, "rukovoditeljica", o.stranica(t, o.rukovodi, putanja), nil, []string{rokNaListu, prosaoRok})

	// predaja kroz obrazac, do kraja; predan list više nema obavijest o roku
	odgovor := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", url.Values{"datum": {"2024-12-31"}, "od": {"07:00"}, "do": {"15:00"},
		"opis": {"obilazak nasipa"}, "radnja": {"predaj"}})
	if kamo := mustUnescape(odgovor.Header().Get("Location")); !strings.Contains(kamo, "je potpisan i predan") {
		t.Fatalf("predaja 15. siječnja u 23:59: %d %s", odgovor.Code, kamo)
	}
	ocekuj(t, "predan list", o.stranica(t, o.vodocuvar, putanja), []string{"List je predan i više se ne mijenja."}, []string{rokNaListu, prosaoRok})
}

// Kroz rute: obrazac otvoren na Staru godinu prije ponoći sprema se u
// siječnju, a list kaže do kada se predaje. Poslije roka se odbija.
func TestObrazacOtvorenNaStaruGodinuKrozRute(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	forma := url.Values{"datum": {"2024-12-31"}, "od": {"07:30"}, "do": {"15:30"}, "opis": {"obilazak nasipa do ponoći"},
		"otvoreno": {o.vodH.otvaranje.oznaka(o.vodocuvar.ID.String(), silvestrovo24, silvestrovo24.Add(23*time.Hour+50*time.Minute))}}
	spremi := func(sada time.Time) string {
		o.vod.SetSat(func() time.Time { return sada })
		return ishodSpremanja(o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma))
	}
	if kamo := spremi(poslijeRoka); !strings.Contains(kamo, "List nije spremljen: knjiga za 2024. zaključena je nakon 15. siječnja 2025.") {
		t.Errorf("16. siječnja: %s", kamo)
	}
	if kamo := spremi(silvestrovo24.Add(24*time.Hour + 20*time.Minute)); !strings.Contains(kamo, "List je spremljen") {
		t.Fatalf("1. siječnja u 0:20: %s", kamo)
	}
	l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), silvestrovo24)
	if err != nil || l == nil || l.Opis != "obilazak nasipa do ponoći" || l.Broj != 1 {
		t.Fatalf("list za 31. prosinca: %+v %v", l, err)
	}
	ocekuj(t, "spremljen list", o.stranica(t, o.vodocuvar, "/vodocuvar/"+l.ID), []string{rokNaListu, gumbPredaj}, []string{prosaoRok})
}

func TestPopisKnjigeProsleGodine(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	o.nacrtLista(t, silvestrovo24)
	const (
		zaVodocuvara = "Nepredane listove iz 2024. možeš dopuniti i predati do 15. siječnja 2025. Novi list za 2024. više se ne otvara."
		zaOstale     = "Nepredani listovi iz 2024. mogu se dopuniti i predati do 15. siječnja 2025. Novi list za 2024. više se ne otvara."
	)
	for _, c := range []struct {
		sad     time.Time
		godina  string
		moja    []string
		tudje   []string
		nemaNit []string
	}{
		{silvestrovo24.Add(20 * time.Hour), "2024", nil, nil, []string{zaVodocuvara, zaOstale, zakljucena, oznakaArhiv}},
		{uRoku, "2024", []string{zaVodocuvara}, []string{zaOstale}, []string{zakljucena, oznakaArhiv}},
		{uRoku, "2025", nil, nil, []string{zaVodocuvara, zaOstale, "je zaključena"}},
		{poslijeRoka, "2024", []string{zakljucena, oznakaArhiv}, []string{zakljucena}, []string{zaVodocuvara, zaOstale}},
	} {
		o.vod.SetSat(func() time.Time { return c.sad })
		sto := c.sad.Format("2. 1. 2006. 15:04") + ", knjiga " + c.godina
		ocekuj(t, "vodočuvar, "+sto, o.stranica(t, o.vodocuvar, "/vodocuvar?godina="+c.godina), c.moja, c.nemaNit)
		ocekuj(t, "rukovoditeljica, "+sto, o.stranica(t, o.rukovodi, "/vodocuvar?sektor=P&godina="+c.godina), c.tudje, c.nemaNit)
	}
}

// Upozorenje na nepredane listove kaže do kada se predaju listovi iz prošle
// godine, a poveznica na ostale dane vodi u knjigu te godine
func TestUpozorenjeNepredanihIzProsleGodine(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	list := o.nacrtLista(t, silvestrovo24)
	o.vod.SetSat(func() time.Time { return uRoku })
	jedan := `Nije potpisan i predan dnevni list za <a href="/vodocuvar/` + list.ID + `">utorak, 31. 12.</a> Otvori list, provjeri ga i predaj. Listove iz 2024. možeš predati do 15. siječnja 2025.</div>`
	ocekuj(t, "jedan list", o.stranica(t, o.vodocuvar, "/vodocuvar"), []string{jedan}, nil)

	for d := 1; d <= 6; d++ {
		o.nacrtLista(t, silvestrovo24.AddDate(0, 0, -d))
	}
	ocekuj(t, "sedam listova", o.stranica(t, o.vodocuvar, "/vodocuvar"), []string{`i još <a href="/vodocuvar?godina=2024">2 dana</a>. Otvori list`}, nil)

	o.vod.SetSat(func() time.Time { return poslijeRoka })
	ocekuj(t, "poslije roka", o.stranica(t, o.vodocuvar, "/vodocuvar"), nil, []string{"nepredani-listovi"})
}

// Kad su dani iza nabrojanih već u tekućoj knjizi, poveznica ostaje bez
// godine; bez listova iz prošle godine nema ni roka.
func TestRokUUpozorenju(t *testing.T) {
	prosla := func(g int) bool { return g == 2024 }
	list := func(dani ...int) []models.VodocuvarskiList {
		var out []models.VodocuvarskiList
		for _, d := range dani {
			out = append(out, models.VodocuvarskiList{ID: uuid.NewString(), Datum: silvestrovo24.AddDate(0, 0, d)})
		}
		return out
	}
	for _, c := range []struct {
		sto               string
		listovi           []models.VodocuvarskiList
		godina, josGodina int
		rok               string
	}{
		{"ostali u tekućoj", list(-4, -3, -2, -1, 0, 2), 2024, 0, "15. siječnja 2025."},
		{"ostali u prošloj", list(-5, -4, -3, -2, -1, 0, 2), 2024, 2024, "15. siječnja 2025."},
		{"samo tekuća", list(1, 2, 3, 4, 5, 6, 7), 0, 0, ""},
	} {
		u := upozorenjeNepredanih(c.listovi)
		u.dodajRok(c.listovi, prosla)
		if u.Godina != c.godina || u.JosGodina != c.josGodina || u.Rok != c.rok {
			t.Errorf("%s: %+v", c.sto, u)
		}
	}
	var bez *UpozorenjeNepredanih
	bez.dodajRok(nil, prosla) // bez nepredanih listova ništa
}

// Poruka poslije spremanja: današnji i budući list predaju se kad dan bude
// gotov, list za dan koji je prošao samo se još predaje, a onaj iz prošle
// godine do 15. siječnja
func TestPorukaSpremljenogLista(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	o.nacrtLista(t, silvestrovo24)
	navecer := silvestrovo24.Add(20 * time.Hour)
	const kadBudeGotov = "List je spremljen; predaj ga kad je dan gotov."
	for _, c := range []struct {
		sto    string
		sad    time.Time
		poruka string
	}{
		{"budući dan", navecer.AddDate(0, 0, -1), kadBudeGotov},
		{"današnji dan", navecer, kadBudeGotov},
		{"prošla godina", silvestrovo24.Add(24 * time.Hour), "List je spremljen; predaj ga do 15. siječnja 2025."},
		{"zadnji dan roka", uRoku, "List je spremljen; predaj ga do 15. siječnja 2025."},
	} {
		o.spremiIPogledaj(t, c.sto, silvestrovo24, c.sad, c.poruka)
	}
	jucer := silvestrovo24.AddDate(0, 0, -1)
	o.nacrtLista(t, jucer)
	o.spremiIPogledaj(t, "jučerašnji dan", jucer, navecer, "List je spremljen; još ga trebaš predati.")
}

// spremiIPogledaj sprema list za dan u trenutku sad i traži točnu poruku
func (o *okolinaDnevnika) spremiIPogledaj(t *testing.T, sto string, dan, sad time.Time, poruka string) {
	t.Helper()
	o.vod.SetSat(func() time.Time { return sad })
	w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", url.Values{"datum": {dan.Format("2006-01-02")}, "od": {"07:00"}, "do": {"15:00"},
		"opis": {"obilazak nasipa"}, "radnja": {"spremi"}})
	if _, ishod, _ := strings.Cut(mustUnescape(w.Header().Get("Location")), "?"); ishod != "success="+poruka {
		t.Errorf("%s: %d %q, a treba %q", sto, w.Code, ishod, poruka)
	}
}

// Nacrt prijave iz prošle godine kaže do kada se može objaviti, a kad se ne
// može, umjesto gumba stoji zašto
func TestNacrtPrijaveKazeRok(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	repo := repository.NewPrijavaRepository(o.baza, ledger.New(o.baza, "cop-primjer"))
	prijave := service.NewPrijavaService(repo, o.users, o.vod, "cop-primjer")
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH, o.tmpl("prijave.html"), o.tmpl("prijava_form.html"), o.tmpl("prijava.html"))
	o.mux.HandleFunc("GET /prijave/{id}", h.ShowPrijava)
	nacrt := func(napisan time.Time) string {
		p := &models.PrijavaSTerena{ID: uuid.Must(uuid.NewV7()).String(), UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1,
			Vrsta: models.PrijavaObavijest, Naslov: "Oštećena rampa", Opis: "odrezana brava", Datum: silvestrovo24, Status: models.PrijavaNacrt, CreatedAt: napisan}
		if err := repo.Save(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		return "/prijave/" + p.ID
	}
	uProsincu, uSijecnju := nacrt(silvestrovo24.Add(9*time.Hour)), nacrt(silvestrovo24.Add(33*time.Hour))
	const (
		rok         = "Prijava je iz prošle godine. Možeš je objaviti do 15. siječnja 2025.</p>"
		zakljucenaJ = ">Prijava se ne može objaviti: knjiga za 2024. zaključena je nakon 15. siječnja 2025. i u nju se više ne upisuje.</p>"
		tekSad      = ">Prijava se ne može objaviti: događaj je iz 2024., a prijava je napisana tek 2025. Do 15. siječnja objavljuju se samo prijave napisane u godini događaja.</p>"
		objavi      = `name="radnja" value="objavi"`
	)
	for _, c := range []struct {
		sto, putanja string
		sad          time.Time
		ima, nema    []string
	}{
		{"u roku", uProsincu, uRoku, []string{rok, objavi, "Objavi i potpiši", "Obriši nacrt"}, []string{"Prijava se ne može objaviti"}},
		{"poslije roka", uProsincu, poslijeRoka, []string{zakljucenaJ, "Obriši nacrt"}, []string{objavi, "Objavi i potpiši", "Možeš je objaviti do", "Objavom prijava dobiva broj"}},
		{"napisana u siječnju", uSijecnju, uRoku, []string{tekSad, "Obriši nacrt"}, []string{objavi, "Objavi i potpiši", "Možeš je objaviti do"}},
	} {
		o.vod.SetSat(func() time.Time { return c.sad })
		ocekuj(t, c.sto, o.stranica(t, o.vodocuvar, c.putanja), c.ima, c.nema)
	}
}

// Naslovna stranica ispisane knjige kaže kad se knjiga zaključuje
func TestIspisKnjigeKazeRok(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
	}
	o := novaOkolinaDnevnika(t)
	o.nacrtLista(t, silvestrovo24)
	o.mux.HandleFunc("GET /vodocuvar/knjiga.pdf", o.vodH.IzvoziKnjigu)
	w := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/knjiga.pdf?godina=2024", nil)
	if tekst := pdfTekst(t, w.Body.Bytes()); !strings.Contains(tekst, "Knjiga se zaključuje nakon 15. siječnja iduće godine i čuva se u goCOP-u;") {
		t.Errorf("naslovna stranica knjige: %d %.400s", w.Code, tekst)
	}
}

// Nacrt prijave koji se neće moći objaviti kaže to već pri spremanju, s
// razlogom, a ne tek pri objavi. Nacrt ostaje spremljen.
func TestNacrtPrijaveKojiSeNeceObjaviti(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	repo := repository.NewPrijavaRepository(o.baza, o.rec)
	prijave := service.NewPrijavaService(repo, o.users, o.vod, "cop-primjer")
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH, o.tmpl("prijave.html"), o.tmpl("prijava_form.html"), o.tmpl("prijava.html"))
	o.mux.HandleFunc("POST /prijave", h.HandleSpremi)
	const (
		uvod   = "error=Nacrt je spremljen, ali se neće moći objaviti: "
		savjet = ". Ako dan događaja nije točan, ispravi ga."
	)
	tekSad := fmt.Sprintf("događaj je iz 2024., a prijava je napisana tek %d. Do 15. siječnja objavljuju se samo prijave napisane u godini događaja", time.Now().In(models.Zagreb).Year())
	for _, c := range []struct {
		sad    time.Time
		datum  string
		poruka string
	}{
		{uRoku, "2024-12-31", uvod + tekSad + savjet},
		{poslijeRoka, "2024-12-31", uvod + "knjiga za 2024. zaključena je nakon 15. siječnja 2025. i u nju se više ne upisuje" + savjet},
		{time.Now(), danZaTest(0), "success=Nacrt je spremljen; pregledaj ga, pa objavi i potpiši."},
	} {
		o.vod.SetSat(func() time.Time { return c.sad })
		var tijelo bytes.Buffer
		m := multipart.NewWriter(&tijelo)
		for polje, v := range map[string]string{"vrsta": models.PrijavaObavijest, "naslov": "Oštećena rampa", "opis": "odrezana brava", "datum": c.datum} {
			if err := m.WriteField(polje, v); err != nil {
				t.Fatal(err)
			}
		}
		_ = m.Close()
		r := httptest.NewRequest(http.MethodPost, "/prijave", &tijelo)
		r.Header.Set("Content-Type", m.FormDataContentType())
		cijeli, err := o.users.GetUserByID(o.vodocuvar.ID)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		o.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKeyUser, cijeli)))
		putanja, poruka, _ := strings.Cut(mustUnescape(w.Header().Get("Location")), "?")
		if poruka != c.poruka {
			t.Errorf("%s:\n%s\nželim:\n%s", c.datum, poruka, c.poruka)
		}
		p, err := repo.Get(t.Context(), strings.TrimPrefix(putanja, "/prijave/"))
		if err != nil || p == nil || p.Naslov != "Oštećena rampa" {
			t.Fatalf("nacrt nije spremljen: %+v %v", p, err)
		}
		if _, s := porukaNacrta(prijave, p, 2); !strings.HasPrefix(s, "Nacrt je spremljen s 2 fotografije (smanjene su za dokument)") {
			t.Errorf("s fotografijama: %s", s)
		}
	}
}
