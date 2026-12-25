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

// Novo izvješće dionice za drugi dan: gumb „Novo izvješće” na popisu nosi
// odabrani dan, promjena dana učitava vodostaje toga dana, budući dan se ne
// otvara, a izmjena postojećeg ostavlja dan nepromjenjivim. Podaci su izmišljeni.
func TestIzvjesceNovoZaDrugiDan(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv-dan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	letvaID := uuid.New()
	dijelovi := `[{"seq":1,"station_ids":["` + letvaID.String() + `"]}]`
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
		`INSERT INTO sections (code, area_id, sector_id, description, parts, created_at, updated_at) VALUES ('P.71.1', 71, 'P', 'Primjerica, lijeva obala', '` + dijelovi + `', '2026-01-01', '2026-01-01')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.71.2', 71, 'P', 'Primjerica, desna obala', '2026-01-01', '2026-01-01')`,
		`INSERT INTO stations (id, code, name, watercourse, created_at, updated_at) VALUES ('` + letvaID.String() + `', 'gornji-most', 'Gornji Most', 'Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "test")
	readingsRepo := repository.NewReadingRepository(baza, rec)
	svc := service.NewIzvjescaService(
		repository.NewIzvjescaRepository(baza, rec),
		repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec),
		readingsRepo,
		repository.NewEpisodeRepository(baza, rec),
		repository.NewJournalRepository(baza, rec),
		nil,
	)

	sad := time.Now().In(models.Zagreb)
	danas := ponocDana(sad)
	jucer := danas.AddDate(0, 0, -1)
	prek := danas.AddDate(0, 0, -2)
	sutra := danas.AddDate(0, 0, 1)

	danasStr := danas.Format("2006-01-02")
	jucerStr := jucer.Format("2006-01-02")
	prekStr := prek.Format("2006-01-02")
	sutraStr := sutra.Format("2006-01-02")

	// Očitanja u 07:00: jučer +245 cm, danas +380 cm.
	vJucer, vDanas := 245, 380
	for _, r := range []*models.Reading{
		{StationID: letvaID.String(), MeasuredAt: jucer.Add(7 * time.Hour).UTC(), LevelCm: &vJucer, Source: models.ReadingSourceManual},
		{StationID: letvaID.String(), MeasuredAt: danas.Add(7 * time.Hour).UTC(), LevelCm: &vDanas, Source: models.ReadingSourceManual},
	} {
		if err := readingsRepo.Create(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}

	rukovoditelj := &models.User{ID: uuid.New(), FullName: "Marko Markić"}
	prava := pravaDuznosti(models.RoleSectionLeader, models.ScopeSection, "P", 71, "P.71.1,P.71.2")

	// Postojeće izvješće od prekjučer.
	sec, err := svc.Dionica("P.71.1")
	if err != nil {
		t.Fatal(err)
	}
	postojece := &models.DnevnoIzvjesce{
		SectionCode: "P.71.1",
		Dan:         prek,
		Stadij:      models.PhaseNormal,
		Sadrzaj:     models.IzvjesceSadrzaj{Pregled: "Redovan obilazak."},
	}
	if err := svc.Spremi(context.Background(), rukovoditelj, prava, sec, postojece); err != nil {
		t.Fatal(err)
	}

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
	mux := http.NewServeMux()
	mux.HandleFunc("GET /izvjesca", h.ShowPopis)
	mux.HandleFunc("GET /izvjesca/novo", h.ShowNovo)
	mux.HandleFunc("POST /izvjesca", h.HandleSpremi)
	mux.HandleFunc("GET /izvjesca/{id}/uredi", h.ShowUredi)

	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, rukovoditelj), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	// 1. Gumb „Novo izvješće” na popisu nosi odabrani dan; bez dana radi kao dosad.
	for _, tc := range []struct {
		putanja, ocekivano string
	}{
		{"/izvjesca", `href="/izvjesca/novo"`},
		{"/izvjesca?dionica=P.71.1", `href="/izvjesca/novo?dionica=P.71.1"`},
		{"/izvjesca?prikaz=dan&dan=" + jucerStr, `href="/izvjesca/novo?dan=` + jucerStr + `"`},
		{"/izvjesca?dan=" + jucerStr, `href="/izvjesca/novo?dan=` + jucerStr + `"`},
		{"/izvjesca?dan=" + jucerStr + "&dionica=P.71.1", `href="/izvjesca/novo?dionica=P.71.1&amp;dan=` + jucerStr + `"`},
	} {
		w := zovi(http.MethodGet, tc.putanja, nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.ocekivano) {
			t.Errorf("%s: nema %s (status %d)", tc.putanja, tc.ocekivano, w.Code)
		}
	}

	// 2. Otvaranje za jučerašnji dan učitava jučerašnji vodostaj (+245), a ne današnji (+380),
	// i učitava skriptu izvjesce-form.js bez izravnog onchange na dionici.
	wJucer := zovi(http.MethodGet, "/izvjesca/novo?dionica=P.71.1&dan="+jucerStr, nil)
	if wJucer.Code != http.StatusOK {
		t.Fatalf("novo za jučer: %d", wJucer.Code)
	}
	bodyJucer := wJucer.Body.String()
	if !strings.Contains(bodyJucer, `value="`+jucerStr+`"`) || !strings.Contains(bodyJucer, `value="&#43;245"`) || strings.Contains(bodyJucer, `value="&#43;380"`) {
		t.Errorf("obrazac za jučer nema očekivani dan/vodostaj")
	}
	if !strings.Contains(bodyJucer, "js/izvjesce-form.js") || strings.Contains(bodyJucer, `onchange="odziv.idi`) {
		t.Errorf("obrazac novog izvješća mora učitati js/izvjesce-form.js bez izravnog onchange na dionici")
	}

	// 3. Prazan dan otvara obrazac za danas (+380).
	wPrazno := zovi(http.MethodGet, "/izvjesca/novo?dionica=P.71.1&dan=", nil)
	if wPrazno.Code != http.StatusOK || !strings.Contains(wPrazno.Body.String(), `value="`+danasStr+`"`) || !strings.Contains(wPrazno.Body.String(), `value="&#43;380"`) {
		t.Errorf("prazan dan mora otvoriti danas (+380): status %d", wPrazno.Code)
	}

	// 4. Dan poslije današnjeg ne otvara budući obrazac, nego javlja grešku.
	wBuduci := zovi(http.MethodGet, "/izvjesca/novo?dionica=P.71.1&dan="+sutraStr, nil)
	locBuduci, err := url.QueryUnescape(wBuduci.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if wBuduci.Code != http.StatusSeeOther || !strings.Contains(locBuduci, "error=") || !strings.Contains(locBuduci, "ne unaprijed") {
		t.Errorf("budući dan: status %d location %q", wBuduci.Code, locBuduci)
	}

	// 5. Dan za koji izvješće već postoji vodi na njegovo uređivanje.
	wPost := zovi(http.MethodGet, "/izvjesca/novo?dionica=P.71.1&dan="+prekStr, nil)
	if wPost.Code != http.StatusSeeOther || wPost.Header().Get("Location") != "/izvjesca/"+postojece.ID+"/uredi" {
		t.Errorf("postojeći dan: status %d location %q", wPost.Code, wPost.Header().Get("Location"))
	}

	// 6. Izmjena postojećeg izvješća ima readonly dan i ne učitava izvjesce-form.js.
	wUredi := zovi(http.MethodGet, "/izvjesca/"+postojece.ID+"/uredi", nil)
	if wUredi.Code != http.StatusOK || !strings.Contains(izmedju(wUredi.Body.String(), `id="dan"`, ">"), "readonly") || strings.Contains(wUredi.Body.String(), "js/izvjesce-form.js") {
		t.Errorf("uređivanje postojećeg mora imati readonly dan bez izvjesce-form.js")
	}

	// 7. Vraćeni obrazac poslije odbijene površine označen je s data-upisano="1".
	wOdbij := zovi(http.MethodPost, "/izvjesca", url.Values{
		"dan": {danasStr}, "dionica": {"P.71.1"}, "stadij": {"NORMALNO"}, "popl_sumske": {"1.500"},
	})
	if wOdbij.Code != http.StatusOK || !strings.Contains(wOdbij.Body.String(), `data-upisano="1"`) {
		t.Errorf("vraćeni obrazac poslije odbijenog spremanja nema data-upisano=\"1\": status %d", wOdbij.Code)
	}
}

// danNovogIzvjesca: prazan i neispravan unos daje danas, protekli i današnji
// dan prolaze, a budući javlja buduci=true — uključujući i prijelaz preko ponoći.
func TestDanNovogIzvjesca(t *testing.T) {
	prijePonoci := time.Date(2026, 12, 25, 23, 55, 0, 0, models.Zagreb)
	poslijePonoci := time.Date(2026, 12, 26, 0, 5, 0, 0, models.Zagreb)
	for _, tc := range []struct {
		ime, ulaz, zeli string
		sada            time.Time
		buduci          bool
	}{
		{"prazno", "", "2026-12-25", prijePonoci, false},
		{"neispravno", "krivo", "2026-12-25", prijePonoci, false},
		{"jučer", "2026-12-24", "2026-12-24", prijePonoci, false},
		{"danas", "2026-12-25", "2026-12-25", prijePonoci, false},
		{"sutra prije ponoći", "2026-12-26", "2026-12-25", prijePonoci, true},
		{"novi dan poslije ponoći", "2026-12-26", "2026-12-26", poslijePonoci, false},
		{"sutra poslije ponoći", "2026-12-27", "2026-12-26", poslijePonoci, true},
	} {
		dan, buduci := danNovogIzvjesca(tc.ulaz, tc.sada)
		if dan.Format("2006-01-02") != tc.zeli || buduci != tc.buduci {
			t.Errorf("%s: (%s, %v), želim (%s, %v)", tc.ime, dan.Format("2006-01-02"), buduci, tc.zeli, tc.buduci)
		}
	}
}

// Skripta za promjenu dana i dionice na novom izvješću: provjerava prazan i
// popunjen obrazac, odustajanje, tipkanje datuma, prazan i budući dan, ponoć,
// povratak gumbom Natrag, readonly obrazac i vraćeno upisano (data-zadrzi-upisano).
func TestIzvjesceFormPromjenaDanaJS(t *testing.T) {
	bForm, err := fs.ReadFile(webassets.Files, "static/js/izvjesce-form.js")
	if err != nil {
		t.Fatal(err)
	}
	bApp, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(bApp)
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]

	kod := `
let sada = '2026-12-25 10:00:00';
Date.prototype.toLocaleString = (jezik, izbor) => (izbor && izbor.timeZone === 'Europe/Zagreb' ? sada : '2026-12-25 10:00:00');
class Event { constructor(type) { this.type = type; this.defaultPrevented = false; } preventDefault() { this.defaultPrevented = true; } }
class CustomEvent extends Event { constructor(type, opts) { super(type); this.detail = opts && opts.detail; } }

const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ': ' + JSON.stringify(je) + ', želim ' + JSON.stringify(zeli));
};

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
    id, name, value, type: 'text', checked: false, readOnly: false, files: [], dataset: {}, atributi: {},
    validity: { badInput: false },
    closest() { return null; },
    hasAttribute(a) { return a in this.atributi; },
    getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    addEventListener(v, s) { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent(e) { (slusaci[e.type] || []).forEach((s) => s(e)); },
  }, vise);
  if (p.options) {
    p.options.forEach((o) => { if (o.defaultSelected === undefined) o.defaultSelected = o.value === p.value; });
  }
  return Object.assign(p, { defaultValue: p.defaultValue === undefined ? p.value : p.defaultValue, defaultChecked: p.checked });
}

function napraviObrazac(danVal, dionicaVal, opcije) {
  const opt = opcije || {};
  const dan = polje('dan', 'dan', danVal, { type: 'date', max: opt.max || '2026-12-25', readOnly: Boolean(opt.readOnly) });
  const dionica = opt.bezDionice ? null : polje('dionica', 'dionica', dionicaVal, {
    type: 'select-one',
    options: [{ value: 'P.71.1', defaultSelected: dionicaVal === 'P.71.1' }, { value: 'P.71.2', defaultSelected: dionicaVal === 'P.71.2' }],
  });
  const pregled = polje('pregled', 'pregled', opt.pregled || '', { type: 'textarea' });
  const tendencija = polje('t1', 'tendencija', 'PORAST', { type: 'radio', checked: false });
  const skriveno = polje('hid', 'vodostaj_station', 'st-1', { type: 'hidden' });
  const elements = [dan, dionica, pregled, tendencija, skriveno].filter(Boolean);
  const slusaci = {}, atributi = Object.assign({ action: '/izvjesca' }, opt.atributi);
  const f = {
    elements, dataset: Object.assign({}, opt.dataset), contains: () => false,
    hasAttribute: (a) => a in atributi,
    getAttribute: (a) => (a in atributi ? atributi[a] : null),
    setAttribute: (a, v) => { atributi[a] = v; },
    addEventListener: (v, s) => { (slusaci[v] = slusaci[v] || []).push(s); },
    dispatchEvent: (e) => (slusaci[e.type] || []).forEach((s) => s(e)),
    posalji(kod) {
      (slusaci.submit || []).forEach((s) => s({ defaultPrevented: false, submitter: null }));
      const slanje = new URL(atributi.action, 'http://127.0.0.1').searchParams.get('slanje');
      if (slanje) kolacici.set('gocop_slanje_' + slanje, kod);
    },
  };
  elements.forEach((p) => { p.form = f; p.closest = (s) => (s === 'form' ? f : null); });
  return { f, dan, dionica, pregled, tendencija };
}

let window = {}, document = {}, odziv = {};
function pokreniStranicu(put, o, opts) {
  const opt = opts || {};
  const [pathname, upit] = put.split('?');
  const domSlusaci = [], winSlusaci = {}, intervali = [];
  const navigacije = [], pitanja = [];
  let potvrdi = opt.potvrdi !== undefined ? opt.potvrdi : true;
  odziv = { idi: (u) => navigacije.push(u) };
  window = {
    sessionStorage, history: { state: null, replaceState() {} }, crypto: globalThis.crypto,
    confirm: (m) => { pitanja.push(m); return potvrdi; },
    setTimeout: (s) => s(),
    setInterval: (s) => intervali.push(s),
    addEventListener: (v, s) => { (winSlusaci[v] = winSlusaci[v] || []).push(s); },
    location: { href: 'http://127.0.0.1' + put, protocol: 'http:', pathname, search: upit ? '?' + upit : '', replace() {} },
  };
  document = {
    readyState: 'complete', activeElement: null,
    get cookie() { return [...kolacici].map(([k, v]) => k + '=' + v).join('; '); },
    set cookie(v) { if (/Max-Age=0/.test(v)) kolacici.delete(v.split('=')[0]); },
    body: { dataset: { osoba: 'marko' } },
    querySelectorAll: () => [o.f],
    querySelector: (s) => {
      if (/alert-danger/.test(s)) return upit && /error/.test(upit) ? { textContent: 'Greška', after() {}, append() {} } : null;
      if (/naziv-stranice|bez-obrasca/.test(s)) return null;
      return { prepend() {} };
    },
    createElement: () => ({ append() {}, addEventListener() {}, remove() {}, scrollIntoView() {} }),
    getElementById: (id) => ({ dan: o.dan, dionica: o.dionica }[id] || null),
    addEventListener: (v, s) => { if (v === 'DOMContentLoaded') domSlusaci.push(s); },
  };
  if (opt.zadrziPrvo) {
    (function () { ` + pamti + ` document.addEventListener('DOMContentLoaded', () => initZadrziUpisano()); })();
  }
  (function () { ` + string(bForm) + ` })();
  if (opt.zadrziPoslije) {
    (function () { ` + pamti + ` document.addEventListener('DOMContentLoaded', () => initZadrziUpisano()); })();
  }
  domSlusaci.forEach((s) => s());
  return {
    navigacije, pitanja, intervali,
    postaviPotvrdu: (v) => { potvrdi = v; },
    pageshow: (persisted) => (winSlusaci.pageshow || []).forEach((s) => s({ persisted })),
  };
}

// 1. Prazan obrazac: promjena dana otvara obrazac za taj dan bez pitanja.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o);
  o.dan.value = '2026-12-24';
  o.dan.dispatchEvent(new Event('change'));
  jednako('prazan obrazac dan', [r.pitanja.length, r.navigacije], [0, ['/izvjesca/novo?dionica=P.71.1&dan=2026-12-24']]);
}

// 2. Prazan obrazac: promjena dionice otvara novu dionicu bez pitanja.
{
  const o = napraviObrazac('2026-12-24', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo?dionica=P.71.1&dan=2026-12-24', o);
  o.dionica.value = 'P.71.2';
  o.dionica.dispatchEvent(new Event('change'));
  jednako('prazan obrazac dionica', [r.pitanja.length, r.navigacije], [0, ['/izvjesca/novo?dionica=P.71.2&dan=2026-12-24']]);
}

// 3. Popunjen obrazac: odustajanje vraća prijašnji dan, potvrda otvara novi.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o, { potvrdi: false });
  o.pregled.value = 'Nasip uredan.';
  o.dan.value = '2026-12-24';
  o.dan.dispatchEvent(new Event('change'));
  jednako('odustajanje dan', [r.pitanja.length, r.navigacije.length, o.dan.value], [1, 0, '2026-12-25']);
  r.postaviPotvrdu(true);
  o.dan.value = '2026-12-24';
  o.dan.dispatchEvent(new Event('change'));
  jednako('potvrda dan', [r.pitanja.length, r.navigacije], [2, ['/izvjesca/novo?dionica=P.71.1&dan=2026-12-24']]);
}

// 4. Popunjen obrazac (radio ili tekst): promjena dionice pita; odustajanje vraća prijašnju.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o, { potvrdi: false });
  o.tendencija.checked = true;
  o.dionica.value = 'P.71.2';
  o.dionica.dispatchEvent(new Event('change'));
  jednako('odustajanje dionica', [r.pitanja.length, r.navigacije.length, o.dionica.value], [1, 0, 'P.71.1']);
  r.postaviPotvrdu(true);
  o.dionica.value = 'P.71.2';
  o.dionica.dispatchEvent(new Event('change'));
  jednako('potvrda dionica', [r.pitanja.length, r.navigacije], [2, ['/izvjesca/novo?dionica=P.71.2&dan=2026-12-25']]);
}

// 5. Vraćeni obrazac s poslužitelja (data-upisano="1") također pita.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1', { pregled: 'Upisano ranije', atributi: { 'data-upisano': '1' } });
  const r = pokreniStranicu('/izvjesca', o, { potvrdi: false });
  o.dan.value = '2026-12-24';
  o.dan.dispatchEvent(new Event('change'));
  jednako('data-upisano pita', [r.pitanja.length, o.dan.value], [1, '2026-12-25']);
}

// 6. Tipkanje datuma ne otvara obrazac prije kraja; blur i Enter otvaraju.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o);
  o.dan.dispatchEvent(Object.assign(new Event('keydown'), { key: '2' }));
  o.dan.value = '0002-12-25';
  o.dan.dispatchEvent(new Event('change'));
  o.dan.dispatchEvent(Object.assign(new Event('keydown'), { key: '5' }));
  o.dan.value = '2025-12-25';
  o.dan.dispatchEvent(new Event('change'));
  jednako('dok se tipka nema otvaranja', r.navigacije.length, 0);
  o.dan.dispatchEvent(new Event('blur'));
  jednako('poslije blur otvara', r.navigacije, ['/izvjesca/novo?dionica=P.71.1&dan=2025-12-25']);

  const o2 = napraviObrazac('2026-12-25', 'P.71.1');
  const r2 = pokreniStranicu('/izvjesca/novo', o2);
  o2.dan.dispatchEvent(Object.assign(new Event('keydown'), { key: 'ArrowDown' }));
  o2.dan.value = '2026-12-24';
  o2.dan.dispatchEvent(new Event('change'));
  jednako('strelica čeka potvrdu', r2.navigacije.length, 0);
  const ent = Object.assign(new Event('keydown'), { key: 'Enter' });
  o2.dan.dispatchEvent(ent);
  jednako('Enter otvara bez slanja obrasca', [ent.defaultPrevented, r2.navigacije], [true, ['/izvjesca/novo?dionica=P.71.1&dan=2026-12-24']]);
  o2.dan.dispatchEvent(new Event('pointerdown'));
  o2.dan.dispatchEvent(new Event('blur'));
  jednako('blur bez tipkanja ne ponavlja', r2.navigacije.length, 1);
}

// 7. Prazan, nepotpun, nevaljan i budući dan ne otvaraju obrazac.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o);
  for (const los of ['', '2026-12-2', '0002-12-25', '2026-02-31', '2026-12-26', '2026-12-25']) {
    o.dan.value = los;
    o.dan.dispatchEvent(new Event('change'));
  }
  o.dan.value = '2026-12-24';
  o.dan.validity.badInput = true;
  o.dan.dispatchEvent(new Event('change'));
  jednako('loši datumi ne otvaraju', r.navigacije.length, 0);
}

// 8. Stranica otvorena preko ponoći: dan u polju ostaje jučerašnji, max se
// pomakne na novi dan, novi dan se može otvoriti, a sutrašnji i dalje ne.
{
  sada = '2026-12-25 23:55:00';
  const o = napraviObrazac('2026-12-25', 'P.71.1', { max: '2026-12-25' });
  const r = pokreniStranicu('/izvjesca/novo', o);
  sada = '2026-12-26 00:05:00';
  r.intervali.forEach((fn) => fn());
  jednako('iza ponoći max raste, upisani dan ostaje', [o.dan.max, o.dan.value], ['2026-12-26', '2026-12-25']);
  o.dan.value = '2026-12-27';
  o.dan.dispatchEvent(new Event('change'));
  jednako('sutra iza ponoći ne prolazi', r.navigacije.length, 0);
  o.dan.value = '2026-12-26';
  o.dan.dispatchEvent(new Event('change'));
  jednako('novi dan iza ponoći prolazi', r.navigacije, ['/izvjesca/novo?dionica=P.71.1&dan=2026-12-26']);
  sada = '2026-12-25 10:00:00';
}

// 9. Povratak gumbom Natrag (bfcache pageshow): polja se vraćaju na dan i
// dionicu učitane stranice bez ponovnog otvaranja.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o);
  o.dan.value = '2026-12-24';
  o.dionica.value = 'P.71.2';
  r.pageshow(true);
  jednako('Natrag vraća izvorne vrijednosti', [o.dan.value, o.dionica.value, r.navigacije.length], ['2026-12-25', 'P.71.1', 0]);
}

// 10. Izmjena postojećeg (readonly): ništa se ne događa.
{
  const o = napraviObrazac('2026-12-24', 'P.71.1', { readOnly: true, bezDionice: true });
  const r = pokreniStranicu('/izvjesca/id1/uredi', o);
  o.dan.value = '2026-12-23';
  o.dan.dispatchEvent(new Event('change'));
  jednako('readonly ne otvara', r.navigacije.length, 0);
}

// 11. Vraćeno upisano poslije odbijenog spremanja (data-zadrzi-upisano): oba
// redoslijeda pokretanja čuvaju upisano, ne otvaraju stranicu ponovno, a kasnija
// ručna promjena dana pita prije odbacivanja.
for (const red of ['zadrziPrvo', 'zadrziPoslije']) {
  spremljeno.clear();
  kolacici.clear();
  const prvi = napraviObrazac('2026-12-25', 'P.71.1', { atributi: { 'data-zadrzi-upisano': '' } });
  pokreniStranicu('/izvjesca/novo', prvi, { [red]: true });
  prvi.pregled.value = 'Procjeđivanje kod mosta.';
  prvi.f.posalji('0');

  const vracen = napraviObrazac('2026-12-25', 'P.71.1', { atributi: { 'data-zadrzi-upisano': '' } });
  const r = pokreniStranicu('/izvjesca/novo?error=x', vracen, { [red]: true, potvrdi: false });
  jednako(red + ': vraćeno bez ponovnog otvaranja', [vracen.pregled.value, r.navigacije.length], ['Procjeđivanje kod mosta.', 0]);
  vracen.dan.value = '2026-12-24';
  vracen.dan.dispatchEvent(new Event('change'));
  jednako(red + ': kasnija promjena dana pita', [r.pitanja.length, vracen.dan.value, r.navigacije.length], [1, '2026-12-25', 0]);
}

// 12. Dan upisan tipkovnicom, pa odmah „Spremi”: vodostaji prijašnjeg dana ne
// odlaze pod upisanim danom, nego se otvara obrazac za njega. Bez promjene dana
// obrazac se šalje.
{
  const o = napraviObrazac('2026-12-25', 'P.71.1');
  const r = pokreniStranicu('/izvjesca/novo', o);
  const bez = new Event('submit');
  o.f.dispatchEvent(bez);
  jednako('slanje bez promjene dana', [bez.defaultPrevented, r.navigacije.length], [false, 0]);
  o.dan.dispatchEvent(Object.assign(new Event('keydown'), { key: '4' }));
  o.dan.value = '2026-12-24';
  o.dan.dispatchEvent(new Event('change'));
  const uz = new Event('submit');
  o.f.dispatchEvent(uz);
  jednako('slanje uz upisan drugi dan', [uz.defaultPrevented, r.navigacije], [true, ['/izvjesca/novo?dionica=P.71.1&dan=2026-12-24']]);
}

console.log(greske.length ? greske.join('\n') : 'sve u redu');
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{"sve u redu"})
}
