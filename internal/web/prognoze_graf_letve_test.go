package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// izvuciAtribut vraća vrijednost atributa d prvog elementa s traženim razredom.
func izvuciPut(t *testing.T, html, razred string) string {
	t.Helper()
	re := regexp.MustCompile(`<path class="` + regexp.QuoteMeta(razred) + `" d="([^"]+)"`)
	m := re.FindStringSubmatch(html)
	if m == nil {
		t.Fatalf("u HTML-u nema puta za razred %q", razred)
	}
	return m[1]
}

// okolinaGrafaPrognoze stvara letvu Primjerovo s očitanjima u zadnjih 7 dana,
// starijim očitanjima unutar 30 dana (15 dana unatrag), jednom procjenom
// (izvan računa), pragovima i prognozom.
func okolinaGrafaPrognoze(t *testing.T) (*okolinaPrava, string) {
	t.Helper()
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("GET /readings/station/{id}/graf", o.h.ShowGraf)
	ctx := context.Background()

	o.st.Prep = models.Threshold{Cm: cmPtr(220)}
	o.st.Regular = models.Threshold{Cm: cmPtr(280)}
	if err := o.stanice.UpdateStation(ctx, o.st); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().UTC().Truncate(time.Hour)
	upisi := func(prije time.Duration, cm int, vrsta string) {
		t.Helper()
		v := cm
		rd := models.Reading{
			ID: uuid.New(), StationID: o.st.ID.String(),
			MeasuredAt: sad.Add(-prije), LevelCm: &v,
			Source: models.ReadingSourceManual, VrstaBiljeske: vrsta, UserID: o.pero.ID.String(),
		}
		if err := o.ocitanja.Create(ctx, &rd); err != nil {
			t.Fatal(err)
		}
	}
	// Stara očitanja (15 i 14 dana unatrag) vide se samo u 30-dnevnom grafu
	upisi(15*24*time.Hour, 140, "")
	upisi(14*24*time.Hour, 155, "")
	// Svježa očitanja unutar 7 dana
	upisi(36*time.Hour, 180, "")
	upisi(24*time.Hour, 195, "")
	upisi(12*time.Hour, 210, "")
	// Procjena ne smije ući na crtu ni na stranici letve ni na grafu prognoza
	upisi(6*time.Hour, 490, models.BiljeskaProcjena)

	o.h.SetPrikazPrognoze(func(_ context.Context, letva, velicina string) *PrognozaNiza {
		if letva != o.st.Code || velicina != "vodostaj" {
			return nil
		}
		return nizPrognoze(sad, 72)
	})
	return o, o.st.ID.String()
}

// Putanja /readings/station/{id}/graf vraća graf s očitanjima i prognozom,
// zadano 7 dana, bez izbornika i zaglavlja stranice, s Cache-Control kao
// ostale stranice s podacima.
func TestGrafLetveZadanoIBezSkoljke(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("zadani graf: %d %s", w.Code, w.Body.String())
	}
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q, želim private, no-store", cc)
	}
	tijelo := w.Body.String()
	for _, zeli := range []string{
		`data-graf-izvadak`, `href="/readings/station/` + id + `?pogled=7"`, `href="/readings/station/` + id + `?pogled=30"`,
		`data-pogled="7" aria-pressed="true"`, `data-pogled="30" aria-pressed="false"`,
		`class="prognoza-crta"`, `class="prognoza-pojas"`, `class="graf-natpis"`, fmt.Sprintf("raspon %d %%</span>", nizPrognoze(time.Now(), 1).Udio),
	} {
		if !strings.Contains(tijelo, zeli) {
			t.Errorf("zadani graf nema %q", zeli)
		}
	}
	for _, ne := range []string{"<!DOCTYPE", "<html", `<header class="vrh"`, `<aside class="izbornik"`, `<nav class="donja-traka"`} {
		if strings.Contains(tijelo, ne) {
			t.Errorf("izvadak grafa sadrži dio školjke %q", ne)
		}
	}
}

// Zahtjev ?pogled=30 daje 30 dana, ostale vrijednosti vraćaju 7 dana, a
// procjena (izvan računa) ne ulazi na crtu ni u jednom razdoblju.
func TestGrafLetveIzborRazdobljaIProcjena(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	zovi := func(upit string) string {
		t.Helper()
		w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf"+upit, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("graf %q: %d", upit, w.Code)
		}
		return w.Body.String()
	}

	for _, upit := range []string{"?pogled=90", "?pogled=sve", "?pogled=abc", "?pogled=-5"} {
		if !strings.Contains(zovi(upit), `data-pogled="7" aria-pressed="true"`) {
			t.Errorf("pogled %q nije vratio 7 dana", upit)
		}
	}
	tijelo7, tijelo30 := zovi(""), zovi("?pogled=30")
	if !strings.Contains(tijelo30, `data-pogled="30" aria-pressed="true"`) || !strings.Contains(tijelo30, "140 cm") {
		t.Error("30-dnevni graf nema odabir 30 dana ili starije očitanje (140 cm)")
	}
	if strings.Contains(tijelo7, "140 cm") {
		t.Error("7-dnevni graf ne smije sadržavati očitanje od prije 15 dana")
	}
	if strings.Contains(tijelo7, "490 cm") || strings.Contains(tijelo30, "490 cm") {
		t.Error("procjena (VodostajURacunu == false) ušla je u graf")
	}
}

// Crta vodostaja, crta prognoze, pojas i natpis ispod grafa moraju biti isti
// na stranici letve i na putanji /graf za isto razdoblje (7 i 30 dana).
func TestGrafLetveIstiKaoNaStraniciLetve(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	for _, pogled := range []string{"7", "30"} {
		ws := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"?pogled="+pogled, nil))
		wg := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf?pogled="+pogled, nil))
		if ws.Code != http.StatusOK || wg.Code != http.StatusOK {
			t.Fatalf("pogled %s: stranica=%d graf=%d", pogled, ws.Code, wg.Code)
		}
		stranica, graf := ws.Body.String(), wg.Body.String()
		for _, razred := range []string{"line", "prognoza-crta", "prognoza-pojas"} {
			a, b := izvuciPut(t, stranica, razred), izvuciPut(t, graf, razred)
			if a != b {
				t.Errorf("pogled %s, %s se razlikuje:\nstranica: %s\ngraf:     %s", pogled, razred, a, b)
			}
		}
		natpisRe := regexp.MustCompile(`<p class="graf-natpis">([^<]+)</p>`)
		ns, ng := natpisRe.FindStringSubmatch(stranica), natpisRe.FindStringSubmatch(graf)
		if ns == nil || ng == nil || ns[1] != ng[1] {
			t.Errorf("pogled %s: natpis se razlikuje: stranica=%v graf=%v", pogled, ns, ng)
		}
	}
}

// Letva bez očitanja daje poruku „U ovom razdoblju nema očitanja.” (uz gumbe za
// razdoblje), a nepoznata oznaka letve vraća 404.
func TestGrafLetveBezOcitanjaINepoznata(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("GET /readings/station/{id}/graf", o.h.ShowGraf)
	prazna := &models.Station{ID: uuid.New(), Code: "prazna", Name: "Prazna Letva", Watercourse: "Primjerica"}
	if err := o.stanice.CreateStation(context.Background(), prazna); err != nil {
		t.Fatal(err)
	}

	w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+prazna.ID.String()+"/graf", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("prazna letva: %d", w.Code)
	}
	tijelo := w.Body.String()
	if !strings.Contains(tijelo, "U ovom razdoblju nema očitanja.") {
		t.Errorf("prazna letva nema poruku: %s", tijelo)
	}
	if !strings.Contains(tijelo, `href="/readings/station/`+prazna.ID.String()+`?pogled=30"`) {
		t.Error("prazna letva mora zadržati izbor 30 dana")
	}

	for _, los := range []string{uuid.NewString(), "nepostojeca"} {
		w404 := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+los+"/graf", nil))
		if w404.Code != http.StatusNotFound {
			t.Errorf("nepoznata letva %q: status %d, želim 404", los, w404.Code)
		}
	}
}

// Greška pri čitanju očitanja iz baze daje 500 s jasnom porukom, bez panike.
func TestGrafLetveGreskaCitanjaOcitanja(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("GET /readings/station/{id}/graf", o.h.ShowGraf)
	if _, err := o.baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+o.st.ID.String()+"/graf", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), porukaStraniceNeIde) {
		t.Errorf("greška čitanja očitanja: %d %q", w.Code, w.Body.String())
	}
}

// Korisnik bez prijave ili bez prava (modula Očitanja) na /readings/station/{id}/graf
// dobije isto što i na stranici letve (/readings/station/{id}).
func TestGrafLetvePravaIstaKaoStranicaLetve(t *testing.T) {
	o := novaOkolinaPrijave(t)
	moduliRepo := repository.NewModuleRepository(o.baza, ledger.New(o.baza, "test"))
	s, err := NewServer("", o.auth, nil, nil, nil, nil, nil, nil, nil, nil, service.NewModuleService(moduliRepo), nil, nil, nil, SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	putStranica, putGraf := "/readings/station/"+id, "/readings/station/"+id+"/graf"

	// Neprijavljen: oboje vode na /login
	zovi := func(put string, kolacic *http.Cookie) *httptest.ResponseRecorder {
		r := izravno(httptest.NewRequest(http.MethodGet, put, nil))
		if kolacic != nil {
			r.AddCookie(kolacic)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	ws, wg := zovi(putStranica, nil), zovi(putGraf, nil)
	if ws.Code != wg.Code || ws.Header().Get("Location") != wg.Header().Get("Location") || wg.Header().Get("Location") != "/login" {
		t.Errorf("neprijavljen: stranica=%d(%q) graf=%d(%q)", ws.Code, ws.Header().Get("Location"), wg.Code, wg.Header().Get("Location"))
	}

	// Prijavljen bez modula Očitanja: oboje vraćaju 403
	bez := o.osoba("mmarkovic", "markova-lozinka", "mmarkovic@example.com", false)
	if err := moduliRepo.SetUserOverride(context.Background(), bez.ID.String(), nil, []string{models.ModuleReadings}); err != nil {
		t.Fatal(err)
	}
	sesija, _, err := o.auth.Login("mmarkovic", "markova-lozinka", "192.168.1.50", "test")
	if err != nil {
		t.Fatal(err)
	}
	kol := &http.Cookie{Name: imeKolacicaSesije, Value: sesija.ID.String()}
	ws, wg = zovi(putStranica, kol), zovi(putGraf, kol)
	if ws.Code != http.StatusForbidden || wg.Code != ws.Code {
		t.Errorf("bez modula Očitanja: stranica=%d graf=%d (želim 403 za oboje)", ws.Code, wg.Code)
	}
}

// Na stranici Prognoze kartica letve s adresom ima gumb „Prikaži graf” (kao
// poveznicu bez skripte, s aria-expanded i aria-controls), a kartica bez
// adrese ga nema.
func TestKarticaPrognozeGumbZaGraf(t *testing.T) {
	urlLetve := "/readings/station/" + uuid.NewString()
	html := iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "Ana Anić"},
		ActiveNav:   "prognoze",
		Tablice: []TablicaPrognoza{{
			Naslov: "Primjerica",
			Letve: []LetvaPrognoze{
				{Kod: "s-adresom", Naziv: "Primjerovo", URL: urlLetve},
				{Kod: "bez-adrese", Naziv: "Strana Letva"},
			},
		}},
	})
	kartice := strings.Split(html, `<article class="prog-kartica`)
	if len(kartice) != 3 {
		t.Fatalf("očekujem 2 kartice, dobio %d", len(kartice)-1)
	}
	sAdresom, bezAdrese := kartice[1], kartice[2]
	for _, zeli := range []string{
		`href="` + urlLetve + `"`,
		`data-graf-url="` + urlLetve + `/graf"`,
		`aria-expanded="false"`,
		`aria-controls="graf-0-0"`,
		`id="graf-0-0"`,
		`Prikaži graf`,
	} {
		if !strings.Contains(sAdresom, zeli) {
			t.Errorf("kartica s adresom nema %q", zeli)
		}
	}
	for _, ne := range []string{"Prikaži graf", "prog-graf-gumb", "data-graf-url"} {
		if strings.Contains(bezAdrese, ne) {
			t.Errorf("kartica bez adrese ima %q", ne)
		}
	}
}

// Provjera skripte, ispisa i Pomoći za graf na stranici Prognoze.
func TestGrafPrognozeSkriptaIspisIPomoc(t *testing.T) {
	css, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`@media print\s*\{[^}]*\.prog-graf-gumb[^}]*display:\s*none`).Match(css) {
		t.Error("u style.css gumb .prog-graf-gumb nije skriven u ispisu")
	}

	jsBytes, err := webassets.Files.ReadFile("static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(jsBytes)
	for _, zeli := range []string{
		"Učitavam graf…",
		"Graf se sada ne može učitati. Pokušaj ponovno.",
		"Sakrij graf",
		"r.redirected",
		"data-graf-izvadak",
		"prostor.querySelectorAll('.graf-niza').forEach(postavi)",
	} {
		if !strings.Contains(js, zeli) {
			t.Errorf("app.js nema %q", zeli)
		}
	}
	// Slušatelj scroll u bloku grafa mora biti jedan za cijelu stranicu, bez gomilanja
	blok := dioDatoteke(t, "../../web/static/js/app.js", "function postavi(box)", "document.querySelectorAll('.prog-graf-gumb')")
	if strings.Contains(blok, "window.addEventListener('scroll', sakrij,") || !strings.Contains(blok, "if (!slusaScroll)") {
		t.Error("postavi ne štiti scroll slušatelj od gomilanja")
	}

	pomoc := pomocHTML(t)
	if !strings.Contains(pomoc, "Prikaži graf") {
		t.Error("Pomoć u odlomku o Prognozama ne spominje gumb „Prikaži graf”")
	}
}

// Izvadak grafa nosi vrijeme izdanja prognoze (data-graf-izdano) ili oznaku
// zašto prognoze na grafu nema, a gumb „Prikaži graf” nosi izdanje kartice i
// ima li kartica našu prognozu.
func TestGrafIzvadakNosiIzdanje(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	sad := time.Now().UTC().Truncate(time.Hour)
	ocekivanoIzdano := sad.In(models.Zagreb).Format("2.1.2006. u 15:04")

	w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("graf s prognozom: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `data-graf-izdano="`+ocekivanoIzdano+`"`) {
		t.Errorf("izvadak s prognozom nema data-graf-izdano=%q", ocekivanoIzdano)
	}

	o.h.SetPrikazPrognoze(func(context.Context, string, string) *PrognozaNiza {
		return &PrognozaNiza{NeProcitano: porukaGrafaBezPrognoze}
	})
	wErr := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil))
	if !strings.Contains(wErr.Body.String(), `data-graf-bez-prognoze="greska"`) || strings.Contains(wErr.Body.String(), `data-graf-izdano=`) {
		t.Error("izvadak uz kvar čitanja prognoze mora imati data-graf-bez-prognoze=\"greska\"")
	}

	o.h.SetPrikazPrognoze(func(context.Context, string, string) *PrognozaNiza { return nil })
	wBez := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil))
	if !strings.Contains(wBez.Body.String(), `data-graf-bez-prognoze="nema"`) || strings.Contains(wBez.Body.String(), `data-graf-izdano=`) {
		t.Error("izvadak bez prognoze mora imati data-graf-bez-prognoze=\"nema\"")
	}

	urlLetve := "/readings/station/" + id
	html := iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "Ana Anić"}, ActiveNav: "prognoze",
		Izdano: "16.12.2026. u 14:00",
		Tablice: []TablicaPrognoza{{Naslov: "Primjerica", Letve: []LetvaPrognoze{
			{Kod: "s-prognozom", Naziv: "Primjerovo", URL: urlLetve, ImaTermina: true, Vrijednosti: []VrijednostPrognoze{{DosegH: 6, Ima: true, Cm: "210"}}},
			{Kod: "samo-dani", Naziv: "Donje Polje", URL: urlLetve, ImaTermina: true, Dani: []CelijaDana{{Naslov: "pet", Cm: "220"}}},
			{Kod: "pregledna", Naziv: "Gornji Vir", URL: urlLetve, Pregledna: true, Dani: []CelijaDana{{Naslov: "pet", Tude: []TudaCelija{{Oznaka: "HU", Cm: "200"}}}}},
		}}},
	})
	kartice := strings.Split(html, `<article class="prog-kartica`)
	if len(kartice) != 4 {
		t.Fatalf("očekujem 3 kartice, dobio %d", len(kartice)-1)
	}
	provjeriGumbIzdanja(t, "satna", kartice[1], "16.12.2026. u 14:00", true)
	provjeriGumbIzdanja(t, "dnevna", kartice[2], "16.12.2026. u 14:00", true)
	provjeriGumbIzdanja(t, "pregledna", kartice[3], "16.12.2026. u 14:00", false)
}

// provjeriGumbIzdanja potvrđuje da gumb grafa nosi izdanje stranice i oznaku
// ima li kartica našu prognozu.
func provjeriGumbIzdanja(t *testing.T, naziv, kartica, izdano string, imaPrognozu bool) {
	t.Helper()
	if !strings.Contains(kartica, `data-izdanje="`+izdano+`"`) {
		t.Errorf("%s: gumb nema data-izdanje=%q", naziv, izdano)
	}
	if strings.Contains(kartica, `data-ima-prognozu="1"`) != imaPrognozu {
		t.Errorf("%s: data-ima-prognozu, očekivano %v", naziv, imaPrognozu)
	}
}

// Skripta gumba „Prikaži graf” uspoređuje izdanje grafa s izdanjem kartice:
// za isto izdanje nema upozorenja, za novije, ranije ili obrisano izdanje
// ispisuje iz kojeg je izdanja graf i nudi osvježavanje stranice, a za kvar
// čitanja ili preglednu letvu bez prognoze ne dodaje lažnu poruku.
func TestGrafNaPrognozamaRazlicitoIzdanje(t *testing.T) {
	type slucaj struct {
		Naziv        string `json:"naziv"`
		Stranica     string `json:"stranica"`
		ImaNaKartici string `json:"imaNaKartici"`
		GrafIzdano   string `json:"grafIzdano"`
		BezPrognoze  string `json:"bezPrognoze"`
	}
	type ishod struct {
		Naziv     string `json:"naziv"`
		Poruka    string `json:"poruka"`
		ImaGumb   bool   `json:"imaGumb"`
		Osvjezeno int    `json:"osvjezeno"`
	}
	slucajevi := []slucaj{
		{Naziv: "isto izdanje", Stranica: "16.12.2026. u 15:00", ImaNaKartici: "1", GrafIzdano: "16.12.2026. u 15:00"},
		{Naziv: "novije izdanje", Stranica: "16.12.2026. u 14:00", ImaNaKartici: "1", GrafIzdano: "16.12.2026. u 15:00"},
		{Naziv: "ranije izdanje", Stranica: "5.10.2026. u 10:00 (ranije izdanje)", ImaNaKartici: "1", GrafIzdano: "16.12.2026. u 15:00"},
		{Naziv: "obrisano starije je zadnje", Stranica: "16.12.2026. u 15:00", ImaNaKartici: "1", GrafIzdano: "16.12.2026. u 14:00"},
		{Naziv: "obrisano nema prognoze", Stranica: "16.12.2026. u 15:00", ImaNaKartici: "1", BezPrognoze: "nema"},
		{Naziv: "kvar citanja prognoze", Stranica: "16.12.2026. u 15:00", ImaNaKartici: "1", BezPrognoze: "greska"},
		{Naziv: "pregledna bez prognoze", Stranica: "16.12.2026. u 15:00", ImaNaKartici: "", BezPrognoze: "nema"},
	}
	const proba = `
let osvjezeno = 0;
window.location = { pathname: '/prognoze', search: '?dan=2', hash: '#profil-drava', assign(u) { if (u === '/prognoze?dan=2') osvjezeno++; } };
document.createElement = (tag) => {
  const slusaci = {}, atributi = {};
  return {
    tagName: tag, className: '', type: '', textContent: '', djeca: [],
    setAttribute: (k, v) => { atributi[k] = String(v); },
    append(...n) { this.djeca.push(...n); },
    addEventListener: (tip, f) => (slusaci[tip] = slusaci[tip] || []).push(f),
    javi: (tip, ev) => (slusaci[tip] || []).forEach((f) => f(ev || {})),
  };
};
const mir = () => new Promise((r) => setTimeout(r, 0));
(async () => {
  const ishodi = [];
  for (let i = 0; i < ulaz.length; i++) {
    const s = ulaz[i];
    osvjezeno = 0;
    const prostor = Object.assign(element(), { hidden: true });
    const gumb = Object.assign(element(), {
      dataset: { grafUrl: '/graf', izdanje: s.stranica, ...(s.imaNaKartici ? { imaPrognozu: s.imaNaKartici } : {}) },
      getAttribute: () => 'graf-' + i,
    });
    poId['graf-' + i] = prostor;
    popisi['.prog-graf-gumb'] = [gumb];
    let ubaceno = null;
    const izvadak = Object.assign(element(), {
      dataset: { ...(s.grafIzdano ? { grafIzdano: s.grafIzdano } : {}), ...(s.bezPrognoze ? { grafBezPrognoze: s.bezPrognoze } : {}) },
      prepend(n) { ubaceno = n; },
    });
    globalThis.fetch = () => Promise.resolve({ ok: true, text: () => Promise.resolve('<div></div>') });
    globalThis.DOMParser = class { parseFromString() { return { body: { querySelector: () => izvadak } }; } };
    pokreni.forEach((f) => f());
    gumb.javi('click', { preventDefault() {} });
    await mir();
    let poruka = '', imaGumb = false;
    if (ubaceno) {
      poruka = ubaceno.djeca.map((d) => (typeof d === 'string' ? d : d.textContent)).join('');
      const b = ubaceno.djeca.find((d) => typeof d === 'object' && d.tagName === 'button');
      if (b) { imaGumb = b.textContent === 'Osvježi stranicu'; b.javi('click', {}); }
    }
    ishodi.push({ naziv: s.naziv, poruka, imaGumb, osvjezeno });
  }
  console.log(JSON.stringify(ishodi));
})();
`
	var ishodi []ishod
	izvediSkriptuGrafa(t, slucajevi, proba, &ishodi)
	ocekivano := map[string]struct {
		sadrzi   []string
		osvjezi  bool
		praznoOk bool
	}{
		"isto izdanje":               {praznoOk: true},
		"novije izdanje":             {sadrzi: []string{"16.12.2026. u 15:00", "16.12.2026. u 14:00"}, osvjezi: true},
		"ranije izdanje":             {sadrzi: []string{"16.12.2026. u 15:00", "5.10.2026. u 10:00"}, osvjezi: true},
		"obrisano starije je zadnje": {sadrzi: []string{"16.12.2026. u 14:00", "16.12.2026. u 15:00"}, osvjezi: true},
		"obrisano nema prognoze":     {sadrzi: []string{"nema prognoze", "16.12.2026. u 15:00"}, osvjezi: true},
		"kvar citanja prognoze":      {praznoOk: true},
		"pregledna bez prognoze":     {praznoOk: true},
	}
	for _, x := range ishodi {
		z := ocekivano[x.Naziv]
		provjeriIshodIzdanjaGrafa(t, x.Naziv, x.Poruka, x.ImaGumb, x.Osvjezeno, z.sadrzi, z.osvjezi, z.praznoOk)
	}
}

// provjeriIshodIzdanjaGrafa provjerava jedan scenarij usporedbe izdanja grafa i kartice.
func provjeriIshodIzdanjaGrafa(t *testing.T, naziv, poruka string, imaGumb bool, osvjezeno int, sadrzi []string, osvjezi, prazno bool) {
	t.Helper()
	if prazno {
		if poruka != "" || imaGumb {
			t.Errorf("%s: ne smije imati poruku ni gumb, dobio %q (gumb=%v)", naziv, poruka, imaGumb)
		}
		return
	}
	for _, s := range sadrzi {
		if !strings.Contains(poruka, s) {
			t.Errorf("%s: poruka %q nema %q", naziv, poruka, s)
		}
	}
	if osvjezi && (!imaGumb || osvjezeno != 1) {
		t.Errorf("%s: gumb osvježavanja nije radio (imaGumb=%v, osvjezeno=%d)", naziv, imaGumb, osvjezeno)
	}
}
