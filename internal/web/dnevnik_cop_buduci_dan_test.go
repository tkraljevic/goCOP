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

// Dnevnik COP-a odbija zapis za budući dan, dok danas (i s kasnijim satom istog dana) i raniji dani prolaze. Obrazac
// čuva upisano kad poslužitelj odbije zapis. Podaci su izmišljeni.
func TestDnevnikCOPBuduciDan(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-dan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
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
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}", h.ShowJournal)
	mux.HandleFunc("POST /dnevnici/{id}/zapisi", h.HandleAddCOPEntry)

	sad := time.Now().In(models.Zagreb)
	pocetak := ponocDana(sad).AddDate(0, 0, -5)
	dnevnik := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a Primjerovo", Year: sad.Year(), StartedAt: &pocetak}
	if err := journalRepo.SaveJournal(context.Background(), dnevnik); err != nil {
		t.Fatal(err)
	}

	voditelj := &models.User{ID: uuid.New(), FullName: "Marko Markić"}
	prava := &models.UserPermissions{AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}
	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	danasStr := ponocDana(sad).Format("2006-01-02")
	jucerStr := ponocDana(sad).AddDate(0, 0, -1).Format("2006-01-02")
	sutraStr := ponocDana(sad).AddDate(0, 0, 1).Format("2006-01-02")
	zaMjesecStr := ponocDana(sad).AddDate(0, 0, 30).Format("2006-01-02")

	// 1. Polje date nudi današnji dan. Bez max: stranica je otvorena i preko
	// ponoći, pa bi preglednik odbio novi dan; budući dan odbija poslužitelj.
	wGet := zovi(http.MethodGet, "/dnevnici/"+dnevnik.ID, nil)
	if wGet.Code != http.StatusOK {
		t.Fatalf("GET dnevnik: %d", wGet.Code)
	}
	body := wGet.Body.String()
	poljeDatuma := izmedju(body, `id="z-date"`, ">")
	if strings.Contains(poljeDatuma, "max=") || !strings.Contains(poljeDatuma, `value="`+danasStr+`"`) {
		t.Errorf("polje datuma mora imati value=%s i ne smije imati max: %s", danasStr, poljeDatuma)
	}
	obrazac := izmedju(body, `id="novi-zapis"`, ">")
	if !strings.Contains(obrazac, "data-zadrzi-upisano") {
		t.Errorf("obrazac novog zapisa mora imati data-zadrzi-upisano: %s", obrazac)
	}

	// 2. Sutra i daleka budućnost: poslužitelj odbija i ne upisuje zapis.
	for _, dan := range []string{sutraStr, zaMjesecStr} {
		w := zovi(http.MethodPost, "/dnevnici/"+dnevnik.ID+"/zapisi", url.Values{
			"kind": {models.EntryKindReport}, "date": {dan}, "time": {"10:00"}, "text": {"Dojava za " + dan},
		})
		if w.Code != http.StatusSeeOther {
			t.Fatalf("budući dan %s: status %d", dan, w.Code)
		}
		loc, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(loc, "error=") || !strings.Contains(loc, "budući dan") {
			t.Errorf("budući dan %s: neočekivan odgovor %q", dan, loc)
		}
	}
	if zapisi, err := journals.EntriesForJournal(context.Background(), dnevnik.ID); err != nil || len(zapisi) != 0 {
		t.Fatalf("budući zapisi nisu smjeli biti upisani: len=%d err=%v", len(zapisi), err)
	}

	// 3. Prazan dan: odbija s „Upiši dan zapisa”.
	wPrazno := zovi(http.MethodPost, "/dnevnici/"+dnevnik.ID+"/zapisi", url.Values{
		"kind": {models.EntryKindReport}, "date": {""}, "text": {"Bez dana"},
	})
	locPrazno, err := url.QueryUnescape(wPrazno.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(locPrazno, "Upiši dan zapisa") {
		t.Errorf("prazan dan: %q", locPrazno)
	}

	// 4. Danas s kasnijim satom istog dana (23:59) i jučer (obrazac preko ponoći) prolaze.
	for _, sc := range []struct{ ime, dan, sat, tekst string }{
		{"danas s kasnijim vremenom", danasStr, "23:59", "Obilazak nasipa navečer."},
		{"jučer", jucerStr, "23:55", "Zapis s obrasca otvorenog prije ponoći."},
	} {
		w := zovi(http.MethodPost, "/dnevnici/"+dnevnik.ID+"/zapisi", url.Values{
			"kind": {models.EntryKindReport}, "date": {sc.dan}, "time": {sc.sat}, "text": {sc.tekst},
		})
		loc, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusSeeOther || !strings.Contains(loc, "success=") {
			t.Errorf("%s: status %d location %q", sc.ime, w.Code, loc)
		}
	}
	if zapisi, err := journals.EntriesForJournal(context.Background(), dnevnik.ID); err != nil || len(zapisi) != 2 {
		t.Fatalf("danas i jučer moraju biti upisani: len=%d err=%v", len(zapisi), err)
	}
}

// Stranica otvorena prije ponoći (23:55) i poslana poslije ponoći (00:05)
// nosi jučerašnji dan i mora proći, dok sutrašnji dan pada.
func TestDanZapisaCOPPrekoPonoci(t *testing.T) {
	poslijePonoci := time.Date(2026, 12, 26, 0, 5, 0, 0, models.Zagreb)
	if d, err := danZapisaCOP("2026-12-25", poslijePonoci); err != nil || d.Format("2006-01-02") != "2026-12-25" {
		t.Errorf("prije ponoći poslano poslije ponoći: %v %v", d, err)
	}
	if d, err := danZapisaCOP("2026-12-26", poslijePonoci); err != nil || d.Format("2006-01-02") != "2026-12-26" {
		t.Errorf("danas: %v %v", d, err)
	}
	if _, err := danZapisaCOP("2026-12-27", poslijePonoci); err == nil || !strings.Contains(err.Error(), "budući dan") {
		t.Errorf("sutra: %v", err)
	}
	if _, err := danZapisaCOP("krivo", poslijePonoci); err == nil || !strings.Contains(err.Error(), "Upiši dan zapisa") {
		t.Errorf("neispravan dan: %v", err)
	}
}

// Kad poslužitelj odbije zapis u dnevniku COP-a, initZadrziUpisano vraća
// upisano u #novi-zapis, otvara sklopljeni odjeljak dana i dnevnik-dani.js
// osvježava sažetak dana.
func TestDnevnikCOPZadrzavaUpisanoJS(t *testing.T) {
	bApp, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	bDani, err := fs.ReadFile(webassets.Files, "static/js/dnevnik-dani.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(bApp)
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]

	kod := `
Date.prototype.toLocaleString = () => '2026-12-25 22:20:00';
class Event { constructor(type) { this.type = type; } }
class CustomEvent extends Event { constructor(type, opts) { super(type); this.detail = opts && opts.detail; } }
const spremljeno = new Map();
const kolacici = new Map();
const sessionStorage = new Proxy({
  getItem: (k) => (spremljeno.has(k) ? spremljeno.get(k) : null),
  setItem: (k, v) => spremljeno.set(k, String(v)),
  removeItem: (k) => spremljeno.delete(k),
}, { ownKeys: () => [...spremljeno.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) });

function polje(id, name, value, vise) {
  const slusaci = {};
  const p = Object.assign({
    id, name, value, type: 'text', checked: false, files: [], dataset: {}, atributi: {}, details: null,
    closest(s) { return s === 'details' ? this.details : null; },
    hasAttribute(a) { return a in this.atributi; },
    getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    addEventListener(v, s) { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent(e) { (slusaci[e.type] || []).forEach((s) => s(e)); },
  }, vise);
  return Object.assign(p, { defaultValue: p.defaultValue === undefined ? p.value : p.defaultValue, defaultChecked: p.checked });
}

function obrazac(action, elements) {
  const slusaci = {}, atributi = { action };
  const javi = (v, e) => (slusaci[v] || []).forEach((s) => s(e));
  return {
    elements, dataset: {}, contains: () => false,
    hasAttribute: (a) => a in atributi,
    getAttribute: (a) => (a in atributi ? atributi[a] : null),
    setAttribute: (a, v) => { atributi[a] = v; },
    addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent: (e) => javi(e.type, e),
    posalji(kod) {
      javi('submit', { defaultPrevented: false, submitter: null });
      const slanje = new URL(atributi.action, 'http://127.0.0.1').searchParams.get('slanje');
      if (slanje) kolacici.set('gocop_slanje_' + slanje, kod);
    },
  };
}

let window = {}, document = {}, location = {};
function napraviStranicu(danas) {
  const det = { open: false, parentElement: { closest: () => null } };
  const natpis = { textContent: 'danas' };
  const p = {
    text: polje('z-text', 'text', '', { type: 'textarea' }),
    time: polje('z-time', 'time', '10:00', { type: 'time' }),
    reported: polje('z-reported', 'reported_by', ''),
    date: polje('z-date', 'date', danas, { type: 'date', details: det }),
  };
  return { det, natpis, p, f: obrazac('/dnevnici/d1/zapisi', Object.values(p)) };
}

function pokreni(put, st) {
  const [pathname, upit] = put.split('?');
  const domSlusaci = [];
  location = { hash: '' };
  window = {
    sessionStorage, history: { state: null, replaceState() {} }, confirm: () => true, crypto: globalThis.crypto,
    setTimeout: (s) => s(), setInterval() {}, addEventListener() {},
    location: { href: 'http://127.0.0.1' + put, protocol: 'http:', pathname, search: upit ? '?' + upit : '', replace() {} },
  };
  document = {
    readyState: 'complete', activeElement: null,
    get cookie() { return [...kolacici].map(([k, v]) => k + '=' + v).join('; '); },
    set cookie(v) { if (/Max-Age=0/.test(v)) kolacici.delete(v.split('=')[0]); },
    body: { dataset: { osoba: 'marko' } },
    querySelectorAll: () => [st.f],
    querySelector: (s) => {
      if (s === '.unos-dan-vrijednost') return st.natpis;
      if (/alert-danger/.test(s)) return upit && /error/.test(upit) ? { textContent: 'Greška', after() {}, append() {} } : null;
      if (/naziv-stranice|bez-obrasca/.test(s)) return null;
      return { prepend() {} };
    },
    createElement: () => ({ append() {}, addEventListener() {}, remove() {}, scrollIntoView() {} }),
    getElementById: (id) => ({ 'z-date': st.p.date, 'z-time': st.p.time, 'z-text': st.p.text }[id] || null),
    addEventListener: (v, s) => { if (v === 'DOMContentLoaded') domSlusaci.push(s); },
  };
  (function () { ` + pamti + "\n" + `initZadrziUpisano(); })();
  (function () { ` + string(bDani) + ` })();
  domSlusaci.forEach((s) => s());
}

const prvi = napraviStranicu('2026-12-25');
pokreni('/dnevnici/d1', prvi);
prvi.p.text.value = 'Dojava s nasipa kod Primjerova.';
prvi.p.time.value = '22:15';
prvi.p.reported.value = 'Iva Ivić';
prvi.p.date.value = '2026-12-26';
prvi.f.posalji('0');

const vraceno = napraviStranicu('2026-12-25');
pokreni('/dnevnici/d1?error=buduci', vraceno);
console.log([vraceno.p.text.value, vraceno.p.time.value, vraceno.p.reported.value, vraceno.p.date.value, vraceno.det.open, vraceno.natpis.textContent].join('|'));
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"Dojava s nasipa kod Primjerova.|22:15|Iva Ivić|2026-12-26|true|26. 12. 2026.",
	})
}

// Dnevnik otvoren prije ponoći: nezapočet zapis iza ponoći dobije novi dan i
// sat, a započet ostaje na svom danu i uz njega više ne piše „danas”. Dan ili
// sat koji je osoba upisala program ne mijenja.
func TestDnevnikCOPDanIzaPonoci(t *testing.T) {
	bDani, err := fs.ReadFile(webassets.Files, "static/js/dnevnik-dani.js")
	if err != nil {
		t.Fatal(err)
	}
	kod := `
let sada = '', krug = null, spremi = null;
Date.prototype.toLocaleString = (jezik, izbor) => (izbor.timeZone === 'Europe/Zagreb' ? sada : 'krivo vrijeme');
const window = { addEventListener() {}, setInterval(s) { krug = s; } }, location = { hash: '' };
let polja = {}, natpis = {}, document = {};
const polje = (value) => ({ value, defaultValue: value, slusaci: {}, addEventListener(v, s) { this.slusaci[v] = s; } });
function proba(ime, mijenjaj) {
  sada = '2026-12-30 23:50:07';
  polja = { 'z-date': polje('2026-12-30'), 'z-time': polje('23:50'), 'z-text': polje('') };
  natpis = { textContent: 'danas' };
  document = {
    addEventListener(v, s) { spremi = s; },
    getElementById: (id) => polja[id] || null,
    querySelector: () => natpis,
  };
  (function () { ` + string(bDani) + ` })();
  spremi();
  const prije = natpis.textContent;
  mijenjaj(polja);
  sada = '2026-12-31 00:20:31';
  krug();
  console.log([ime, prije, polja['z-date'].value, polja['z-time'].value, natpis.textContent].join('|'));
}
proba('nezapočet', () => {});
proba('započet', (p) => { p['z-text'].value = 'Dojava s nasipa'; });
proba('upisan sat', (p) => { p['z-time'].value = '23:40'; });
proba('upisan dan', (p) => { p['z-date'].value = '2026-12-29'; p['z-date'].slusaci.change(); });
delete polja['z-time'];
spremi();
console.log('bez obrasca prolazi');
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"nezapočet|danas|2026-12-31|00:20|danas",
		"započet|danas|2026-12-30|23:50|30. 12. 2026.",
		"upisan sat|danas|2026-12-30|23:40|30. 12. 2026.",
		"upisan dan|danas|2026-12-29|23:50|29. 12. 2026.",
		"bez obrasca prolazi",
	})
}
