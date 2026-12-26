package web

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

type okolinaObrazaca struct {
	*okolinaTerena
	journals *service.JournalService
}

func novaOkolinaObrazaca(t *testing.T) *okolinaObrazaca {
	t.Helper()
	ot := novaOkolinaTerena(t)
	sectionRepo := repository.NewSectionRepository(ot.baza, ot.rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(ot.baza, ot.rec)
	readingRepo := repository.NewReadingRepository(ot.baza, ot.rec)
	journalRepo := repository.NewJournalRepository(ot.baza, ot.rec)
	journals := service.NewJournalService(journalRepo, stationRepo, readingRepo)
	ustroj := repository.NewOrgRepository(ot.baza, ot.rec)
	srv, err := NewServer("", ot.auth, ot.users, sections, nil, ot.stations, nil, ot.structures, ot.readings, nil, ot.moduli, nil, journals,
		service.NewOrgService(ustroj, service.NewSSEBroker()), SupportContact{}, nil, nil, nil, nil, service.NewSSEBroker())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetAkti(ot.akti)
	ot.posluzitelj = srv
	return &okolinaObrazaca{okolinaTerena: ot, journals: journals}
}

func (o *okolinaObrazaca) otvoriCOPDnevnik(t *testing.T) *models.Journal {
	t.Helper()
	zamjenik := o.osobe["zamjenik"]
	perms := models.NewUserPermissions(*zamjenik)
	pocetak := time.Now().In(models.Zagreb).AddDate(0, 0, -2)
	j := &models.Journal{CentarSektor: "P", Title: "Obrana Primjerica", StartedAt: &pocetak}
	if err := o.journals.SpremiCOPDnevnik(context.Background(), zamjenik, perms, j); err != nil {
		t.Fatal(err)
	}
	return j
}

// Zapis u dnevniku COP-a poslan dvaput ili u isti čas iz istog obrasca upiše
// se jednom bez drugog rednog broja; drugi tekst iz istog obrasca i zapis
// poništen u međuvremenu se odbiju s objašnjenjem i novom oznakom.
func TestZapisCOPIzIstogObrascaUpisujeSeJednom(t *testing.T) {
	o := novaOkolinaObrazaca(t)
	j := o.otvoriCOPDnevnik(t)
	iva := o.sesija(t, "dežurni")
	putDnevnika := "/dnevnici/" + j.ID
	putZapisa := putDnevnika + "/zapisi"
	otvori := func(urlPut string) (string, string) {
		t.Helper()
		w := o.posalji(iva, urlPut, nil)
		_, dio, ima := strings.Cut(w.Body.String(), `id="novi-zapis"`)
		if !ima {
			t.Fatalf("%s nema obrazac novi-zapis (kod %d)", urlPut, w.Code)
		}
		m := rePoljeOznake.FindStringSubmatch(dio)
		if m == nil {
			t.Fatalf("%s: obrazac novi-zapis nema jednokratnu oznaku", urlPut)
		}
		return m[1], m[3]
	}
	broj := func() float64 {
		return o.broj(t, `SELECT COUNT(*) FROM journal_entries WHERE journal_id = ?`, j.ID)
	}

	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	oznaka, _ := otvori(putDnevnika)
	zapis := url.Values{"kind": {models.EntryKindReport}, "text": {"Vodostaj u porastu kod Primjerova"}, "date": {danas}, "time": {"08:15"}, "reported_by": {"Marko"}}
	prvi := sa(zapis, "oznaka_obrasca", oznaka)
	poruke := map[string]int{}
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(iva, putZapisa, prvi) }) {
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if u.Fragment != "zapis-1" || u.Query().Get("success") == "" {
			t.Fatalf("očekivan skok na zapis-1 uz uspjeh, dobiveno %q", w.Header().Get("Location"))
		}
		poruke[u.Query().Get("success")]++
	}
	if broj() != 1 || poruke["Zapis br. 1 je upisan."] != 1 || poruke["Zapis br. 1 je već upisan."] != 7 {
		t.Fatalf("osam istih slanja: %v zapisa, %v", broj(), poruke)
	}

	// Dva posebno otvorena obrasca i obrazac bez oznake upisuju se svaki za sebe
	druga, _ := otvori(putDnevnika)
	uspjeh(t, o.posalji(iva, putZapisa, sa(zapis, "oznaka_obrasca", druga)))
	uspjeh(t, o.posalji(iva, putZapisa, zapis))
	if n := broj(); n != 3 {
		t.Fatalf("tri različita zapisa: %v", n)
	}
	var maxBroj int
	if err := o.baza.QueryRow(`SELECT MAX(number) FROM journal_entries WHERE journal_id = ?`, j.ID).Scan(&maxBroj); err != nil || maxBroj != 3 {
		t.Fatalf("najveći redni broj %d (err %v), želim 3", maxBroj, err)
	}

	// Drugi tekst pod potrošenom oznakom ne upisuje se tiho; ?potrosena= ide prije #novi-zapis
	w := o.posalji(iva, putZapisa, sa(prvi, "text", "Druga dojava iz istog obrasca"))
	loc := w.Header().Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	if u.Fragment != "novi-zapis" || u.Query().Get("potrosena") != oznaka || !strings.Contains(u.Query().Get("error"), "Ovaj obrazac je već upisan") {
		t.Fatalf("drugi tekst: location=%q", loc)
	}
	nova, potrosena := otvori(u.RequestURI())
	if potrosena != oznaka || nova == oznaka || broj() != 3 {
		t.Fatalf("nakon drugog teksta: nova=%s potrosena=%s zapisa=%v", nova, potrosena, broj())
	}
	// Greška u podacima (prazan tekst) ne troši novu oznaku
	wPrazan := o.posalji(iva, putZapisa, sa(zapis, "text", "", "oznaka_obrasca", nova))
	if _, q := preusmjerenje(t, wPrazan); q.Get("error") == "" || q.Has("potrosena") {
		t.Errorf("prazan tekst: %v", q)
	}
	uspjeh(t, o.posalji(iva, putZapisa, sa(zapis, "text", "Druga dojava iz istog obrasca", "oznaka_obrasca", nova)))
	if n := broj(); n != 4 {
		t.Fatalf("novi zapis s novom oznakom: %v", n)
	}

	// Zapis poništen u međuvremenu ne smije se ni vratiti ni prešutjeti
	prviID := models.ZapisIzObrasca("cop-zapis", o.osobe["dežurni"].ID.String(), j.ID+"|"+oznaka).String()
	opseg := models.OpsegDnevnika(*j, nil, []models.Area{{ID: 1, SectorID: "P"}})
	if err := o.journals.VoidEntry(context.Background(), o.osobe["dežurni"], models.NewUserPermissions(*o.osobe["dežurni"]), opseg, j, prviID, "krivi podatak"); err != nil {
		t.Fatal(err)
	}
	wPonisten := o.posalji(iva, putZapisa, prvi)
	uPon, err := url.Parse(wPonisten.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if uPon.Query().Get("potrosena") != oznaka || !strings.Contains(uPon.Query().Get("error"), "poništen") {
		t.Fatalf("poništen zapis ponovno poslan: %q", wPonisten.Header().Get("Location"))
	}
	e, err := o.journals.GetEntry(context.Background(), prviID)
	if err != nil || e == nil || !e.Voided || broj() != 4 {
		t.Fatalf("poništen zapis je promijenjen ili dodan novi: voided=%v zapisa=%v", e != nil && e.Voided, broj())
	}
	novaPon, potrosenaPon := otvori(uPon.RequestURI())
	if potrosenaPon != oznaka || novaPon == oznaka {
		t.Fatalf("nakon poništenog: nova=%s potrosena=%s", novaPon, potrosenaPon)
	}
	uspjeh(t, o.posalji(iva, putZapisa, sa(zapis, "oznaka_obrasca", novaPon)))
	if n := broj(); n != 5 {
		t.Fatalf("novi zapis nakon poništenja: %v", n)
	}
}

// Novi akt poslan dvaput ili u isti čas iz istog obrasca stvara jedan nacrt
// (i jedno ručno očitanje); obrisan nacrt i ovjeren akt u međuvremenu ne
// stvaraju drugi nacrt niti se prešućuju.
func TestAktIzIstogObrascaSastavljaSeJednom(t *testing.T) {
	o := novaOkolinaObrazaca(t)
	o.otvoriCOPDnevnik(t)
	ana := o.sesija(t, "rukovoditelj")
	ivo := o.osobe["zamjenik"]
	ivoPerms := models.NewUserPermissions(*ivo)
	putObrasca := "/akti/novi?station=" + o.letva.ID.String()
	otvori := func(urlPut string) (string, string) {
		t.Helper()
		return oznakaNaStranici(t, o.posalji(ana, urlPut, nil))
	}
	brojAkata := func() float64 { return o.broj(t, `SELECT COUNT(*) FROM akti`) }
	brojOcitanja := func() float64 { return o.broj(t, `SELECT COUNT(*) FROM readings`) }

	sada := time.Now().In(models.Zagreb)
	oznaka, _ := otvori(putObrasca)
	forma := url.Values{
		"station_id":     {o.letva.ID.String()},
		"radnja":         {models.AktUspostava},
		"stupanj":        {string(models.PhasePrep)},
		"podrucje":       {"1"},
		"dionice":        {"1"},
		"dionica":        {"P.1.1"},
		"vrijedi":        {sada.Format("2006-01-02T15:04")},
		"vodostaj_rucno": {"412"},
		"vodostaj_kad":   {sada.Add(-15 * time.Minute).Format("2006-01-02T15:04")},
		"napomena":       {"prvi nacrt"},
	}
	prvi := sa(forma, "oznaka_obrasca", oznaka)
	poruke := map[string]int{}
	var prviPut string
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(ana, "/akti/novi", prvi) }) {
		put, q := preusmjerenje(t, w)
		if !strings.HasPrefix(put, "/akti/") || q.Get("success") == "" {
			t.Fatalf("očekivan nacrt, dobiveno %s %v", put, q)
		}
		prviPut = put
		if strings.HasPrefix(q.Get("success"), "Nacrt je već sastavljen.") {
			poruke["vec"]++
		} else if strings.HasPrefix(q.Get("success"), "Nacrt je sastavljen.") {
			poruke["nov"]++
		}
	}
	if brojAkata() != 1 || brojOcitanja() != 1 || poruke["nov"] != 1 || poruke["vec"] != 7 {
		t.Fatalf("osam istih slanja: %v akata, %v očitanja, poruke %v", brojAkata(), brojOcitanja(), poruke)
	}

	// Dva otvorena obrasca i obrazac bez oznake stvaraju nove nacrte
	bezRucnog := sa(forma, "vodostaj_rucno", "", "vodostaj_kad", "", "prognoza", "porast do 450 cm")
	druga, _ := otvori(putObrasca)
	uspjeh(t, o.posalji(ana, "/akti/novi", sa(bezRucnog, "oznaka_obrasca", druga)))
	uspjeh(t, o.posalji(ana, "/akti/novi", bezRucnog))
	if n := brojAkata(); n != 3 {
		t.Fatalf("tri nacrta: %v", n)
	}

	// Druga napomena pod potrošenom oznakom odbija se s objašnjenjem i novom oznakom
	w := o.posalji(ana, "/akti/novi", sa(prvi, "napomena", "drugi nacrt"))
	_, q := preusmjerenje(t, w)
	if q.Get("potrosena") != oznaka || !strings.Contains(q.Get("error"), "Ovaj obrazac je već upisan") {
		t.Fatalf("drugi sadržaj: %v", q)
	}
	nova, potrosena := otvori(w.Header().Get("Location"))
	if potrosena != oznaka || nova == oznaka || brojAkata() != 3 {
		t.Fatalf("potrošena: nova=%s potrosena=%s akata=%v", nova, potrosena, brojAkata())
	}
	// Greška u podacima (bez dionice) ne troši oznaku
	wBezDionForm := sa(bezRucnog, "oznaka_obrasca", nova)
	wBezDionForm.Del("dionica")
	wBezDion := o.posalji(ana, "/akti/novi", wBezDionForm)
	if _, qBez := preusmjerenje(t, wBezDion); qBez.Get("error") == "" || qBez.Has("potrosena") {
		t.Errorf("bez dionice: %v", qBez)
	}
	uspjeh(t, o.posalji(ana, "/akti/novi", sa(bezRucnog, "napomena", "drugi nacrt", "oznaka_obrasca", nova)))
	if n := brojAkata(); n != 4 {
		t.Fatalf("novi nacrt s novom oznakom: %v", n)
	}

	// Obrisan nacrt ne smije se vratiti ni prešutjeti
	oznObrisi, _ := otvori(putObrasca)
	putObrisi, _ := preusmjerenje(t, o.posalji(ana, "/akti/novi", sa(bezRucnog, "oznaka_obrasca", oznObrisi)))
	obrisiID := strings.TrimPrefix(putObrisi, "/akti/")
	if err := o.akti.Obrisi(context.Background(), models.NewUserPermissions(*o.osobe["rukovoditelj"]), o.osobe["rukovoditelj"], obrisiID); err != nil {
		t.Fatal(err)
	}
	wObr := o.posalji(ana, "/akti/novi", sa(bezRucnog, "oznaka_obrasca", oznObrisi))
	_, qObr := preusmjerenje(t, wObr)
	if qObr.Get("potrosena") != oznObrisi || !strings.Contains(qObr.Get("error"), "obrisan") {
		t.Fatalf("obrisan nacrt ponovno poslan: %v", qObr)
	}
	if a, err := o.akti.Get(context.Background(), obrisiID); err != nil || a != nil || brojAkata() != 4 {
		t.Fatalf("obrisan nacrt se vratio ili je stvoren novi: %v %v, akata=%v", a, err, brojAkata())
	}

	// Ovjeren akt iz prvog nacrta: ponovno slanje istog obrasca vodi na ovjereni akt
	ruk := o.osobe["rukovoditelj"]
	rukPerms := models.NewUserPermissions(*ruk)
	prviID := strings.TrimPrefix(prviPut, "/akti/")
	prviAkt, err := o.akti.Get(context.Background(), prviID)
	if err != nil || prviAkt == nil {
		t.Fatalf("prvi akt: %v %v", prviAkt, err)
	}
	pregled := o.akti.PregledPrimatelja(context.Background(), prviAkt)
	ovjeren, _, err := o.akti.Ovjeri(context.Background(), rukPerms, ruk, prviID, service.PotvrdaOvjere{Otisak: pregled.Otisak, Primatelji: true, Vrijedi: true})
	if err != nil {
		t.Fatal(err)
	}
	putOvj, qOvj := preusmjerenje(t, o.posalji(ana, "/akti/novi", prvi))
	if putOvj != "/akti/"+prviID || !strings.Contains(qOvj.Get("success"), "ovjeren") || brojAkata() != 4 {
		t.Fatalf("ponovno slanje nakon ovjere: %s %v, akata=%v", putOvj, qOvj, brojAkata())
	}
	// Drugi sadržaj nakon ovjere javlja da je akt ovjeren i daje novu oznaku
	_, qOvjDr := preusmjerenje(t, o.posalji(ana, "/akti/novi", sa(prvi, "napomena", "nešto novo")))
	if qOvjDr.Get("potrosena") != oznaka || !strings.Contains(qOvjDr.Get("error"), ovjeren.Oznaka()) {
		t.Fatalf("drugi sadržaj nakon ovjere: %v", qOvjDr)
	}
	// Prekid koji je u međuvremenu ovjeren (uspostava više ne traje): ponovno slanje istog vodi na taj prekid
	oznPrekid, _ := otvori(putObrasca)
	prekidForma := sa(bezRucnog, "radnja", models.AktPrekid, "prekida_akt_id", prviID, "vrijedi", sada.Add(5*time.Minute).Format("2006-01-02T15:04"), "oznaka_obrasca", oznPrekid)
	putPrek, _ := preusmjerenje(t, o.posalji(ana, "/akti/novi", prekidForma))
	prekID := strings.TrimPrefix(putPrek, "/akti/")
	prekAkt, err := o.akti.Get(context.Background(), prekID)
	if err != nil || prekAkt == nil {
		t.Fatalf("prekid akt: %v %v", prekAkt, err)
	}
	pregledPrek := o.akti.PregledPrimatelja(context.Background(), prekAkt)
	if _, _, err := o.akti.Ovjeri(context.Background(), rukPerms, ruk, prekID, service.PotvrdaOvjere{Otisak: pregledPrek.Otisak, Primatelji: true, Vrijedi: true}); err != nil {
		t.Fatal(err)
	}
	putPrekOpet, qPrekOpet := preusmjerenje(t, o.posalji(ana, "/akti/novi", prekidForma))
	if putPrekOpet != "/akti/"+prekID || !strings.Contains(qPrekOpet.Get("success"), "ovjeren") || brojAkata() != 5 {
		t.Fatalf("ponovno slanje ovjerenog prekida: %s %v, akata=%v", putPrekOpet, qPrekOpet, brojAkata())
	}
	// Ovjeren pa poništen (storniran) akt: ne prešućuje se nego javlja što je s njim
	if _, _, err := o.akti.Storniraj(context.Background(), rukPerms, ruk, prekID, "greška u datumu"); err != nil {
		t.Fatal(err)
	}
	_, qStorno := preusmjerenje(t, o.posalji(ana, "/akti/novi", prekidForma))
	if qStorno.Get("potrosena") != oznPrekid || !strings.Contains(qStorno.Get("error"), "poništen") || brojAkata() != 5 {
		t.Fatalf("ponovno slanje poništenog akta: %v, akata=%v", qStorno, brojAkata())
	}
	_ = ivoPerms
}

// Novi dnevnik poslan dvaput ili u isti čas iz istog obrasca otvara se jednom;
// izmjena postojeće naslovnice nema jednokratnu oznaku; obrisan dnevnik se ne
// vraća ni ne prešućuje.
func TestDnevnikIzIstogObrascaOtvaraSeJednom(t *testing.T) {
	o := novaOkolinaObrazaca(t)
	ana := o.sesija(t, "rukovoditelj")
	otvori := func(urlPut string) (string, string) {
		t.Helper()
		return oznakaNaStranici(t, o.posalji(ana, urlPut, nil))
	}
	broj := func() float64 {
		return o.broj(t, `SELECT COUNT(*) FROM journals WHERE kind = ?`, models.JournalKindMaintenanceA02)
	}

	oznaka, _ := otvori("/dnevnici/new?area=1")
	forma := url.Values{
		"area":       {"1"},
		"kind":       {models.JournalKindMaintenanceA02},
		"year":       {"2026"},
		"title":      {"A.02. Kanali Primjerice"},
		"contractor": {"Odvodnja Primjerovo d.o.o."},
		"started_at": {"2026-03-01"},
		"latitude":   {"45,55"},
		"longitude":  {"18,69"},
	}
	prvi := sa(forma, "oznaka_obrasca", oznaka)
	poruke := map[string]int{}
	var prviPut string
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(ana, "/dnevnici", prvi) }) {
		put, q := preusmjerenje(t, w)
		if !strings.HasPrefix(put, "/dnevnici/") || q.Get("success") == "" {
			t.Fatalf("očekivan dnevnik, dobiveno %s %v", put, q)
		}
		prviPut = put
		poruke[q.Get("success")]++
	}
	if broj() != 1 || poruke["Naslovnica dnevnika je spremljena."] != 1 || poruke["Naslovnica dnevnika je već spremljena."] != 7 {
		t.Fatalf("osam istih slanja: %v dnevnika, %v", broj(), poruke)
	}

	// Uređivanje postojeće naslovnice nema jednokratnu oznaku
	wEdit := o.posalji(ana, prviPut+"/edit", nil)
	if wEdit.Code != http.StatusOK || strings.Contains(wEdit.Body.String(), `name="oznaka_obrasca"`) {
		t.Errorf("uređivanje naslovnice ne smije imati oznaka_obrasca (kod %d)", wEdit.Code)
	}

	// Dva otvorena obrasca i obrazac bez oznake otvaraju nove dnevnike
	druga, _ := otvori("/dnevnici/new?area=1")
	uspjeh(t, o.posalji(ana, "/dnevnici", sa(forma, "oznaka_obrasca", druga)))
	uspjeh(t, o.posalji(ana, "/dnevnici", forma))
	if n := broj(); n != 3 {
		t.Fatalf("tri dnevnika: %v", n)
	}

	// Drugi naziv pod potrošenom oznakom odbija se s objašnjenjem i novom oznakom
	w := o.posalji(ana, "/dnevnici", sa(prvi, "title", "A.02. Drugi nasip"))
	_, q := preusmjerenje(t, w)
	if q.Get("potrosena") != oznaka || !strings.Contains(q.Get("error"), "Ovaj obrazac je već upisan") {
		t.Fatalf("drugi naziv: %v", q)
	}
	nova, potrosena := otvori(w.Header().Get("Location"))
	if potrosena != oznaka || nova == oznaka || broj() != 3 {
		t.Fatalf("potrošena: nova=%s potrosena=%s dnevnika=%v", nova, potrosena, broj())
	}
	// Greška u podacima (kriva širina) ne troši oznaku
	if _, qLos := preusmjerenje(t, o.posalji(ana, "/dnevnici", sa(forma, "latitude", "xyz", "oznaka_obrasca", nova))); qLos.Get("error") == "" || qLos.Has("potrosena") {
		t.Errorf("kriva širina: %v", qLos)
	}
	uspjeh(t, o.posalji(ana, "/dnevnici", sa(forma, "title", "A.02. Drugi nasip", "oznaka_obrasca", nova)))
	if n := broj(); n != 4 {
		t.Fatalf("novi dnevnik s novom oznakom: %v", n)
	}

	// Obrisan dnevnik ne smije se vratiti ni prešutjeti
	prviID := strings.TrimPrefix(prviPut, "/dnevnici/")
	dnevnik, err := o.journals.GetJournal(context.Background(), prviID)
	if err != nil || dnevnik == nil {
		t.Fatalf("dnevnik %s: %v %v", prviID, dnevnik, err)
	}
	ivo := o.osobe["zamjenik"]
	if _, err := o.journals.ObrisiDnevnik(context.Background(), ivo, models.NewUserPermissions(*ivo), models.OpsegPodrucja(models.Area{ID: 1, SectorID: "P"}), dnevnik); err != nil {
		t.Fatal(err)
	}
	_, qObr := preusmjerenje(t, o.posalji(ana, "/dnevnici", prvi))
	if qObr.Get("potrosena") != oznaka || !strings.Contains(qObr.Get("error"), "obrisan") {
		t.Fatalf("obrisan dnevnik ponovno poslan: %v", qObr)
	}
	if d, err := o.journals.GetJournal(context.Background(), prviID); err != nil || d != nil || broj() != 3 {
		t.Fatalf("obrisan dnevnik se vratio ili je otvoren novi: %v %v, dnevnika=%v", d, err, broj())
	}
	_ = uuid.Nil
}

// TestNatragOznakaZapisaUNodeu provjerava u programu node sa stvarnim app.js
// slijed za sva tri nova obrasca (zapis COP-a, novi akt, novi dnevnik):
// upis tipkovnicom bez izlaska iz polja -> odmah slanje -> Natrag (zadržava
// staru oznaku) -> promjena tipkovnicom bez izlaska -> slanje -> povrat s
// ?potrosena=... (vraća novi tekst, a drži novu oznaku).
func TestNatragOznakaZapisaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	appJS, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(appJS)
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]

	proba := `
const greske = [];
const jednako = (s, a, b) => { if (a !== b) greske.push(s + ": " + a + " != " + b); };
class Event { constructor(t, o) { this.type = t; this.bubbles = Boolean(o && o.bubbles); } }
class CustomEvent extends Event { constructor(t, o) { super(t, o); this.detail = o && o.detail; } }
globalThis.confirm = () => true;
function novaKartica() {
  const m = new Map(), c = new Map();
  return { m, c, historyState: null, ss: new Proxy({ getItem: k => m.has(k) ? m.get(k) : null, setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k) },
    { ownKeys: () => [...m.keys()], getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }) }) };
}
let kartica, window, document;
function polje(name, value, extra) {
  const sl = {};
  const p = Object.assign({ name, value, type: "text", checked: false, files: [], dataset: {}, atributi: {}, form: null, closest: () => null,
    hasAttribute(a) { return a in this.atributi; }, getAttribute(a) { return a in this.atributi ? this.atributi[a] : null; },
    addEventListener(v, fn) { (sl[v] = sl[v] || []).push(fn); },
    dispatchEvent(e) { (sl[e.type] || []).forEach(fn => fn(e)); if (e.bubbles && this.form) this.form._javi(e.type, e); } }, extra);
  p.defaultValue = p.defaultValue === undefined ? p.value : p.defaultValue;
  p.defaultChecked = p.defaultChecked === undefined ? p.checked : p.defaultChecked;
  return p;
}
function obrazac(action, els, atr) {
  const sl = {}, javi = (v, e) => (sl[v] || []).forEach(fn => fn(e));
  const a = Object.assign({ action }, atr);
  const f = { elements: els, dataset: {}, contains: () => false, _javi: javi,
    hasAttribute: k => k in a, getAttribute: k => k in a ? a[k] : null, setAttribute: (k, v) => { a[k] = v; },
    addEventListener: (v, fn) => { (sl[v] = sl[v] || []).push(fn); }, dispatchEvent: e => javi(e.type, e),
    upisi(p, v) { p.value = v; p.dispatchEvent(new Event("input", { bubbles: true })); },
    posalji() {
      const ev = { defaultPrevented: false, submitter: null, preventDefault() { this.defaultPrevented = true; } };
      javi("submit", ev);
      const slanje = new URL(f.getAttribute("action"), "http://127.0.0.1").searchParams.get("slanje");
      if (slanje) kartica.c.set("gocop_slanje_" + slanje, "1");
    } };
  els.forEach(p => { p.form = f; });
  return f;
}
function otvori(urlStr, obrasci, state) {
  const u = new URL(urlStr, "http://127.0.0.1");
  kartica.historyState = state;
  window = { location: { href: u.href, pathname: u.pathname, search: u.search, replace() {} }, sessionStorage: kartica.ss,
    crypto: globalThis.crypto,
    history: { get state() { return kartica.historyState; }, replaceState(s) { kartica.historyState = s; } },
    addEventListener() {}, setTimeout: fn => fn() };
  document = { readyState: "complete", activeElement: null, body: { dataset: { osoba: "ana" } },
    get cookie() { return [...kartica.c.entries()].map(([k, v]) => k + "=" + v).join("; "); },
    set cookie(v) { const [kv] = v.split(";"); const i = kv.indexOf("="); kartica.c.set(kv.slice(0, i).trim(), kv.slice(i + 1).trim()); },
    querySelectorAll: s => s === "form[data-zadrzi-upisano]" ? obrasci : [],
    querySelector: s => s === "main.main-content" ? { prepend() {} } : null,
    createElement: () => ({ append() {}, addEventListener() {}, remove() {}, scrollIntoView() {} }) };
  SKRIPTA();
}
for (const sc of [
  { ime: "dnevnik COP", url: "/dnevnici/cop-1", action: "/dnevnici/cop-1/zapisi", poljeIme: "text", v1: "Vodostaj 310", v2: "Vodostaj 325", atr: {}, skrivena: [] },
  { ime: "novi akt", url: "/akti/novi?station=s1", action: "/akti/novi", poljeIme: "napomena", v1: "Prva napomena", v2: "Druga napomena", atr: { "data-novi-zapis": "" }, skrivena: [["station_id", "s1"], ["otvoren", "station=s1"]] },
  { ime: "novi dnevnik", url: "/dnevnici/new?area=1", action: "/dnevnici", poljeIme: "title", v1: "Kanali I", v2: "Kanali II", atr: { "data-novi-zapis": "" }, skrivena: [["area", "1"]] },
]) {
  kartica = novaKartica();
  const napravi = (ozn, potroseno) => {
    const o = polje("oznaka_obrasca", ozn, { type: "hidden", atributi: Object.assign({ "data-zadrzi": "" }, potroseno ? { "data-potroseno": potroseno } : {}) });
    const t = polje(sc.poljeIme, "", { defaultValue: "" });
    const skr = sc.skrivena.map(([k, v]) => polje(k, v, { type: "hidden" }));
    return { o, t, f: obrazac(sc.action, [o, ...skr, t], sc.atr) };
  };
  const prvi = napravi("o1", "");
  otvori(sc.url, [prvi.f], null);
  prvi.f.upisi(prvi.t, sc.v1); // upis tipkovnicom bez izlaska iz polja pa odmah slanje
  prvi.f.posalji();
  const stanje = structuredClone(kartica.historyState);
  otvori("/ok", [], null);

  // Natrag: poslužitelj bi dao novu oznaku o2, a app.js vrati staru o1 i upisani tekst
  const natrag = napravi("o2", "");
  otvori(sc.url, [natrag.f], stanje);
  jednako(sc.ime + " Natrag oznaka", natrag.o.value, "o1");
  jednako(sc.ime + " Natrag tekst", natrag.t.value, sc.v1);

  // Promjena tipkovnicom bez izlaska pa slanje -> server odbija s ?potrosena=o1&error=vec
  natrag.f.upisi(natrag.t, sc.v2);
  natrag.f.posalji();
  const greska = napravi("o3", "o1");
  const sep = sc.url.includes("?") ? "&" : "?";
  otvori(sc.url + sep + "potrosena=o1&error=vec", [greska.f], null);
  jednako(sc.ime + " potrosena cuva novu oznaku", greska.o.value, "o3");
  jednako(sc.ime + " potrosena vraca novi tekst", greska.t.value, sc.v2);
}
console.log(greske.length ? greske.join("\n") : "sve u redu");
`
	sadrzaj := proba + "\nfunction SKRIPTA() {\n" + pamti + "\ninitZadrziUpisano();\n}\n"
	put := filepath.Join(t.TempDir(), "obrazac_jednom_zapisi.js")
	if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}
