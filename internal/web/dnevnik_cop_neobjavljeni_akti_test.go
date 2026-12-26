package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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

func TestDnevnikCOPNeobjavljeniAkti(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-akti.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo'), (72, 'P', 'Donja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "test")
	broker := service.NewSSEBroker()
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), broker)
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	aktiSvc := service.NewAktService(aktiRepo, nil, nil, nil, nil, users, nil, "cop-primjerovo")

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
	h := NewJournalsHandler(journals, users, nil, nil, nil,
		tmpl("dnevnici_izbor.html"), tmpl("dnevnici.html"), tmpl("dnevnik_form.html"), tmpl("dnevnik.html"),
		tmpl("dnevnik_cop.html"), tmpl("dnevnik_cop_form.html"), tmpl("dnevnik_list.html"), nil, tmpl("dnevnik_obracun.html"), tmpl("dnevnik_dezurstva.html"), tmpl("dnevnik_iors.html"))
	h.SetAkti(func() *service.AktService { return aktiSvc })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}", h.ShowJournal)
	mux.HandleFunc("POST /dnevnici/{id}/zapisi", h.HandleAddCOPEntry)

	ctx := context.Background()
	sad := time.Now().In(models.Zagreb)
	danas := ponocDana(sad)
	jucer := danas.AddDate(0, 0, -1)
	prije3 := danas.AddDate(0, 0, -3)

	// Zaključeni stari dnevnik (prije 3 dana – jučer) i novi otvoreni (danas)
	stari := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Stari COP", Year: jucer.Year(), StartedAt: &prije3, EndedAt: &jucer}
	novi := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Novi COP", Year: danas.Year(), StartedAt: &danas}
	for _, j := range []*models.Journal{stari, novi} {
		if err := journalRepo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	spremiAkt := func(id string, broj int, areaID int, vrijedi time.Time) *models.Akt {
		a := &models.Akt{
			ID: id, Sektor: "P", AreaID: areaID, Broj: broj, Godina: vrijedi.Year(),
			Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
			StationName: "Primjerovo", Vrijedi: vrijedi, Status: models.AktOvjeren,
			Ovjerio: "Ana Anić", OvjerenoAt: &vrijedi,
			Dionice: []models.AktDionica{{Code: "P.1.1"}},
		}
		if err := aktiRepo.SaveAkt(ctx, a); err != nil {
			t.Fatal(err)
		}
		return a
	}

	// Akt 1: vrijedi od jučer, obavijest je u starom dnevniku -> NE upozorava u novom
	aStari := spremiAkt("akt-stari", 1, 71, jucer.Add(10*time.Hour))
	bp71 := 71
	if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{
		JournalID: stari.ID, Date: jucer, Kind: models.EntryKindNotice, Podrucje: &bp71,
		ReportedBy: "goCOP, akt " + aStari.Oznaka(), UserName: "Ana Anić", Text: service.TekstObjave(aStari),
	}); err != nil {
		t.Fatal(err)
	}

	// Akt 2: vrijedi od danas, ovjeren bez mreže -> obavijest je u STAROM dnevniku, nema je u novom -> MORA upozoriti!
	aOffline := spremiAkt("akt-offline", 2, 71, danas.Add(8*time.Hour+30*time.Minute))
	if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{
		JournalID: stari.ID, Date: danas, Kind: models.EntryKindNotice, Podrucje: &bp71,
		ReportedBy: "goCOP, akt " + aOffline.Oznaka(), UserName: "Ana Anić", Text: service.TekstObjave(aOffline),
	}); err != nil {
		t.Fatal(err)
	}

	// Akt 3: vrijedi od danas, ima obavijest u novom dnevniku (za BP 72) -> NE upozorava ni kad se filtrira ?podrucje=71
	aUpisan := spremiAkt("akt-upisan", 3, 72, danas.Add(9*time.Hour))
	bp72 := 72
	if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{
		JournalID: novi.ID, Date: danas, Kind: models.EntryKindNotice, Podrucje: &bp72,
		ReportedBy: "goCOP, akt " + aUpisan.Oznaka(), UserName: "Ana Anić", Text: service.TekstObjave(aUpisan),
	}); err != nil {
		t.Fatal(err)
	}

	voditelj := &models.User{ID: uuid.New(), FullName: "Marko Markić"}
	prava := &models.UserPermissions{AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}
	zovi := func(u *models.User, p *models.UserPermissions, metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		reqCtx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, p)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(reqCtx))
		return w
	}

	// 1. Otvoreni dnevnik pokazuje upozorenje samo za aOffline (i kad je ?podrucje=71, aUpisan nije lažno upozorenje)
	w := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID+"?podrucje=71", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET novi dnevnik: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `href="/akti/`+aOffline.ID+`"`) || !strings.Contains(body, aOffline.Oznaka()) {
		t.Errorf("očekivana poveznica na %s u upozorenju", aOffline.Oznaka())
	}
	if !strings.Contains(body, "cop-akt-gumb") || !strings.Contains(body, `data-akt-javio="goCOP, akt `+aOffline.Oznaka()+`"`) {
		t.Errorf("očekivan gumb za predpopunu zapisa za %s", aOffline.Oznaka())
	}
	if strings.Contains(body, `href="/akti/`+aStari.ID+`"`) || strings.Contains(body, `href="/akti/`+aUpisan.ID+`"`) {
		t.Errorf("objavljeni akti ne smiju biti u upozorenju")
	}

	// 2. Zaključeni dnevnik nema upozorenja
	wStari := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+stari.ID, nil)
	if wStari.Code != http.StatusOK || strings.Contains(wStari.Body.String(), "cop-akti-upozorenje") {
		t.Errorf("zaključeni dnevnik ne smije imati upozorenje akata")
	}

	// 3. Osoba bez prava pisanja za BP 71 (rukovoditelj samo BP 72) ili bez prava pisanja uopće vidi upozorenje, ali ne gumb
	for _, p := range []*models.UserPermissions{
		{AllowedAreas: map[int]bool{72: true}},
		{},
	} {
		wBez := zovi(voditelj, p, http.MethodGet, "/dnevnici/"+novi.ID+"?akt="+aOffline.ID, nil)
		if wBez.Code != http.StatusOK || !strings.Contains(wBez.Body.String(), aOffline.Oznaka()) || strings.Contains(wBez.Body.String(), "cop-akt-gumb") {
			t.Errorf("osoba bez prava pisanja za BP 71 smije vidjeti upozorenje, ali ne gumb")
		}
	}

	// 4. Nepostojeći ?akt= ne ruši stranicu i ne predpopunjava obrazac; postojeći ?akt= predpopunjava obrazac (bez JS) i slanje uklanja upozorenje
	wNepost := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID+"?akt=ne-postoji", nil)
	if wNepost.Code != http.StatusOK || strings.Contains(wNepost.Body.String(), `value="goCOP, akt `) {
		t.Errorf("nepostojeći ?akt= ne smije predpopuniti obrazac")
	}
	wPred := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID+"?akt="+aOffline.ID, nil)
	if wPred.Code != http.StatusOK {
		t.Fatalf("GET ?akt=: %d", wPred.Code)
	}
	predBody := wPred.Body.String()
	if !strings.Contains(predBody, service.TekstObjave(aOffline)) || !strings.Contains(predBody, `value="goCOP, akt `+aOffline.Oznaka()+`"`) {
		t.Errorf("obrazac nije predpopunjen tekstom i poljem Javio")
	}
	wPost := zovi(voditelj, prava, http.MethodPost, "/dnevnici/"+novi.ID+"/zapisi", url.Values{
		"kind":        {models.EntryKindNotice},
		"podrucje":    {"71"},
		"reported_by": {"goCOP, akt " + aOffline.Oznaka()},
		"date":        {danas.Format("2006-01-02")},
		"time":        {"08:30"},
		"text":        {service.TekstObjave(aOffline)},
	})
	if wPost.Code != http.StatusSeeOther || !strings.Contains(wPost.Header().Get("Location"), "success=") {
		t.Fatalf("POST zapis: %d %s", wPost.Code, wPost.Header().Get("Location"))
	}
	wPoslije := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID, nil)
	if strings.Contains(wPoslije.Body.String(), "cop-akti-upozorenje") {
		t.Errorf("nakon upisa obavijesti upozorenje mora nestati")
	}

	// 5. Kad SetAkti vraća nil, stranica radi bez upozorenja
	h.SetAkti(func() *service.AktService { return nil })
	wNil := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID, nil)
	if wNil.Code != http.StatusOK || strings.Contains(wNil.Body.String(), "cop-akti-upozorenje") {
		t.Errorf("uz nil AktService ne smije biti upozorenja")
	}

	// 6. Kad se akti ne daju pročitati (zatvorena baza za AktService), stranica se učita i kaže da se ne zna
	baza2, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	pokvareniAkti := service.NewAktService(repository.NewAktiRepository(baza2, ledger.New(baza2, "t")), nil, nil, nil, nil, nil, nil, "t")
	baza2.Close()
	h.SetAkti(func() *service.AktService { return pokvareniAkti })
	wErr := zovi(voditelj, prava, http.MethodGet, "/dnevnici/"+novi.ID, nil)
	if wErr.Code != http.StatusOK {
		t.Fatalf("uz grešku čitanja akata stranica mora ostati 200, dobiveno %d", wErr.Code)
	}
	errBody := wErr.Body.String()
	if !strings.Contains(errBody, "Ne zna se") || strings.Contains(errBody, "database is closed") {
		t.Errorf("uz grešku čitanja akata mora pisati da se ne zna, bez teksta greške baze")
	}
}

// Klik na gumb uz nedostajući akt popunjava obrazac novog zapisa bez
// ponovnog učitavanja stranice i otvara odjeljak dana za raniji dan.
func TestDnevnikCOPGumbAktaJS(t *testing.T) {
	bDani, err := fs.ReadFile(webassets.Files, "static/js/dnevnik-dani.js")
	if err != nil {
		t.Fatal(err)
	}
	kod := `
Date.prototype.toLocaleString = () => '2026-12-16 10:00:00';
class Event { constructor(type) { this.type = type; } }
let spremi = null, fokus = false, skrol = false, sprijeceno = false;
const det = { open: false };
const polje = (value, vise) => Object.assign({
  value, defaultValue: value, slusaci: {},
  addEventListener(v, s) { (this.slusaci[v] = this.slusaci[v] || []).push(s); },
  dispatchEvent(e) { (this.slusaci[e.type] || []).forEach((s) => s(e)); },
  closest(s) { return s === 'details' ? det : null; },
}, vise);
const polja = {
  'z-text': polje('', { focus() { fokus = true; } }),
  'z-time': polje('10:00'),
  'z-kind': polje('DOJAVA'),
  'z-podrucje': polje(''),
  'z-reported': polje(''),
  'z-date': polje('2026-12-16'),
  'novi-zapis': { scrollIntoView() { skrol = true; } },
};
const natpis = { textContent: 'danas' };
const gumb = {
  dataset: {
    aktTekst: 'Redovna obrana (P-5/2026), vrijedi od 15.12.2026. u 08:15.',
    aktJavio: 'goCOP, akt P-5/2026',
    aktVrsta: 'OBAVIJEST',
    aktPodrucje: '71',
    aktDan: '2026-12-15',
    aktSat: '08:15',
  },
  addEventListener(v, s) { if (v === 'click') this.klik = s; },
};
let pitanja = 0, odgovor = false;
const window = { addEventListener() {}, setInterval() {}, confirm() { pitanja++; return odgovor; } }, location = { hash: '' };
const document = {
  addEventListener(v, s) { if (v === 'DOMContentLoaded') spremi = s; },
  getElementById: (id) => polja[id] || null,
  querySelector: (s) => (s === '.unos-dan-vrijednost' ? natpis : null),
  querySelectorAll: (s) => (s === '.cop-akt-gumb' ? [gumb] : []),
};
(function () { ` + string(bDani) + ` })();
spremi();
if (!gumb.klik) { console.log('NEMA_SLUSACA'); process.exit(0); }
gumb.klik.call(gumb, { preventDefault() { sprijeceno = true; } });
console.log([
  sprijeceno, fokus, skrol, det.open,
  polja['z-kind'].value, polja['z-podrucje'].value, polja['z-reported'].value,
  polja['z-date'].value, polja['z-time'].value, natpis.textContent,
  polja['z-text'].value,
].join('|'));
// drugi klik smije zamijeniti ponuđeni tekst bez pitanja, a započet zapis
// tek kad osoba potvrdi
gumb.dataset.aktTekst = 'Drugi akt.';
gumb.klik.call(gumb, { preventDefault() {} });
console.log(pitanja + '|' + polja['z-text'].value);
polja['z-text'].value = 'Pukao nasip';
gumb.klik.call(gumb, { preventDefault() {} });
console.log(pitanja + '|' + polja['z-text'].value);
odgovor = true;
gumb.klik.call(gumb, { preventDefault() {} });
console.log(pitanja + '|' + polja['z-text'].value);
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"true|true|true|true|OBAVIJEST|71|goCOP, akt P-5/2026|2026-12-15|08:15|15. 12. 2026.|Redovna obrana (P-5/2026), vrijedi od 15.12.2026. u 08:15.",
		"0|Drugi akt.",
		"1|Pukao nasip",
		"2|Drugi akt.",
	})
}
