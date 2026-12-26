package web

import (
	"bytes"
	"context"
	"errors"
	"html"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

var rePoljeOznake = regexp.MustCompile(`name="oznaka_obrasca" value="([0-9a-f-]{36})" data-zadrzi( data-potroseno="([0-9a-f-]{36})")?>`)

// oznakaNaStranici je jednokratna oznaka obrasca na stranici i ona koju
// vraćeno upisano ne smije donijeti
func oznakaNaStranici(t *testing.T, w *httptest.ResponseRecorder) (oznaka, potrosena string) {
	t.Helper()
	m := rePoljeOznake.FindStringSubmatch(w.Body.String())
	if m == nil {
		t.Fatalf("obrazac nema jednokratnu oznaku (odgovor %d)", w.Code)
	}
	return m[1], m[3]
}

func sa(v url.Values, polja ...string) url.Values {
	out := url.Values{}
	for k, x := range v {
		out[k] = x
	}
	for i := 0; i < len(polja); i += 2 {
		out.Set(polja[i], polja[i+1])
	}
	return out
}

func (o *okolinaTerena) broj(t *testing.T, upit string, args ...any) (n float64) {
	t.Helper()
	if err := o.baza.QueryRow(upit, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func uspjeh(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	_, q := preusmjerenje(t, w)
	if q.Get("success") == "" {
		t.Fatalf("odgovor nije uspjeh: %v", q)
	}
	return q.Get("success")
}

// istodobno šalje isto osam puta u isti čas
func istodobno(posalji func() *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
	odgovori := make([]*httptest.ResponseRecorder, 8)
	var svi sync.WaitGroup
	for i := range odgovori {
		svi.Go(func() { odgovori[i] = posalji() })
	}
	svi.Wait()
	return odgovori
}

// Zahvat poslan dvaput iz istog obrasca u knjigu ide jednom, i kad drugo
// slanje stigne u isti čas ili kad robe više nema. Dva obrasca s istim
// brojkama dva su zahvata.
func TestZahvatIzIstogObrascaUpisujeSeJednom(t *testing.T) {
	o := novaOkolinaTerena(t)
	ana, put := o.sesija(t, "rukovoditelj"), "/sredstva/skladista/"+o.skladiste.ID+"/promet"
	stanje := func() float64 {
		return o.broj(t, `SELECT COALESCE(SUM(kolicina), 0) FROM mts_promet WHERE skladiste_id = ?`, o.skladiste.ID)
	}
	otvori := func() string {
		oznaka, _ := oznakaNaStranici(t, o.posalji(ana, put+"/novo", nil))
		return oznaka
	}
	primka := url.Values{"vrsta": {models.PrometPrimka}, "sredstvo": {o.sredstvoBezOblika(t)}, "datum": {time.Now().In(models.Zagreb).Format("2006-01-02")}, "kolicina": {"40"}}
	prvi := sa(primka, "oznaka_obrasca", otvori())
	if s := uspjeh(t, o.posalji(ana, put, prvi)); !strings.Contains(s, " je upisano.") {
		t.Errorf("prvo slanje: %s", s)
	}
	if s := uspjeh(t, o.posalji(ana, put, prvi)); !strings.Contains(s, " je već upisano.") {
		t.Errorf("drugo slanje: %s", s)
	}
	if n := stanje(); n != 40 {
		t.Fatalf("stanje poslije dvaput poslane primke: %v", n)
	}
	uspjeh(t, o.posalji(ana, put, sa(primka, "oznaka_obrasca", otvori())))
	uspjeh(t, o.posalji(ana, put, primka)) // obrazac otvoren prije nadogradnje nema oznaku
	if n := stanje(); n != 120 {
		t.Fatalf("tri različite primke: %v", n)
	}

	otpis := sa(primka, "vrsta", models.PrometOtpis, "kolicina", "120", "oznaka_obrasca", otvori())
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(ana, put, otpis) }) {
		uspjeh(t, w)
	}
	if n := stanje(); n != 0 {
		t.Errorf("stanje poslije otpisa svega: %v", n)
	}
}

// Isti obrazac s promijenjenom količinom ne upisuje se ni kao prvi zahvat ni
// kao drugi: osoba vidi što je već upisano, a idući pritisak upisuje novo
func TestZahvatIzUpisanogObrascaSDrugomKolicinom(t *testing.T) {
	o := novaOkolinaTerena(t)
	ana, put := o.sesija(t, "rukovoditelj"), "/sredstva/skladista/"+o.skladiste.ID+"/promet"
	oznaka, _ := oznakaNaStranici(t, o.posalji(ana, put+"/novo", nil))
	primka := url.Values{"vrsta": {models.PrometPrimka}, "sredstvo": {o.sredstvoBezOblika(t)}, "datum": {time.Now().In(models.Zagreb).Format("2006-01-02")},
		"kolicina": {"40"}, "oznaka_obrasca": {oznaka}}
	uspjeh(t, o.posalji(ana, put, primka))
	w := o.posalji(ana, put, sa(primka, "kolicina", "55"))
	nova, _ := oznakaNaStranici(t, w)
	if s := html.UnescapeString(w.Body.String()); !strings.Contains(s, "Ovaj obrazac je već upisan: Primka, 40 ") || !strings.Contains(s, `value="55"`) || nova == oznaka {
		t.Errorf("obrazac ne kaže što je upisano, izgubio je upisano ili ima istu oznaku")
	}
	if n := o.broj(t, `SELECT COUNT(*) FROM mts_promet`); n != 1 {
		t.Fatalf("redaka u knjizi: %v", n)
	}
	// greška u podacima ne troši oznaku
	w = o.posalji(ana, put, sa(primka, "kolicina", "", "oznaka_obrasca", nova))
	if ista, _ := oznakaNaStranici(t, w); ista != nova {
		t.Errorf("poslije greške obrazac ima drugu oznaku")
	}
	uspjeh(t, o.posalji(ana, put, sa(primka, "kolicina", "55", "oznaka_obrasca", nova)))
	if n := o.broj(t, `SELECT SUM(kolicina) FROM mts_promet`); n != 95 {
		t.Errorf("stanje: %v", n)
	}
}

func (o *okolinaTerena) sredstvoBezOblika(t *testing.T) string {
	t.Helper()
	vrste, err := o.mts.Vrste(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vrste {
		if len(v.Oblici) == 0 {
			return v.ID
		}
	}
	t.Fatal("katalog nema sredstva bez oblika")
	return ""
}

// Očitanje poslano dvaput iz istog obrasca upiše se jednom, a obrisano se
// ponovnim slanjem ne vraća pod starom oznakom, nego se upiše novo, i ono jednom
func TestOcitanjeIzIstogObrascaUpisujeSeJednom(t *testing.T) {
	o := novaOkolinaTerena(t)
	marko, obrazac := o.sesija(t, "vodočuvar"), "/readings/new?station="+o.letva.ID.String()
	otvori := func() string {
		oznaka, _ := oznakaNaStranici(t, o.posalji(marko, obrazac, nil))
		return oznaka
	}
	broj := func() float64 { return o.broj(t, `SELECT COUNT(*) FROM readings`) }
	ocitanje := url.Values{"station_id": {o.letva.ID.String()}, "level_cm": {"12"}, "temp_c": {"7,5"}, "note": {" mirno "},
		"measured_at": {time.Now().Add(-10 * time.Minute).In(models.Zagreb).Format("2006-01-02T15:04")}}
	prvo := sa(ocitanje, "oznaka_obrasca", otvori())
	poruke := map[string]int{}
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(marko, "/readings/create", prvo) }) {
		poruke[uspjeh(t, w)]++
	}
	if broj() != 1 || poruke["Očitanje je upisano."] != 1 || poruke["Očitanje je već upisano."] != 7 {
		t.Fatalf("osam istih slanja: %v očitanja, %v", broj(), poruke)
	}
	uspjeh(t, o.posalji(marko, "/readings/create", sa(ocitanje, "oznaka_obrasca", otvori())))
	uspjeh(t, o.posalji(marko, "/readings/create", ocitanje))
	if n := broj(); n != 3 {
		t.Fatalf("tri različita očitanja: %v", n)
	}

	id := models.ZapisIzObrasca("ocitanje", o.osobe["vodočuvar"].ID.String(), prvo.Get("oznaka_obrasca"))
	if _, err := o.readings.Delete(t.Context(), models.NewUserPermissions(*o.osobe["uprava"]), id); err != nil {
		t.Fatal(err)
	}
	for i, zeli := range []string{"Očitanje je upisano.", "Očitanje je već upisano."} {
		if s := uspjeh(t, o.posalji(marko, "/readings/create", prvo)); s != zeli {
			t.Errorf("slanje %d poslije brisanja: %s", i+1, s)
		}
	}
	if rd, err := o.readings.Get(t.Context(), id); err != nil || rd != nil || broj() != 3 {
		t.Errorf("obrisano očitanje: %v %v, ukupno %v", rd, err, broj())
	}
}

// Drugi vodostaj iz već upisanog obrasca ne upisuje se šutke: poruka kaže što
// je upisano, a obrazac se vraća s novom oznakom
func TestOcitanjeIzUpisanogObrascaSDrugimVodostajem(t *testing.T) {
	o := novaOkolinaTerena(t)
	marko := o.sesija(t, "vodočuvar")
	kad := time.Now().Add(-10 * time.Minute).In(models.Zagreb)
	oznaka, _ := oznakaNaStranici(t, o.posalji(marko, "/readings/new?station="+o.letva.ID.String(), nil))
	ocitanje := url.Values{"station_id": {o.letva.ID.String()}, "level_cm": {"12"}, "measured_at": {kad.Format("2006-01-02T15:04")}, "back": {"/vodocuvar"}, "oznaka_obrasca": {oznaka}}
	uspjeh(t, o.posalji(marko, "/readings/create", ocitanje))
	w := o.posalji(marko, "/readings/create", sa(ocitanje, "level_cm", "21"))
	_, q := preusmjerenje(t, w)
	if want := "Ovaj obrazac je već upisan: 12 cm, " + kad.Format("2. 1. 2006. u 15:04") + "."; !strings.HasPrefix(q.Get("error"), want) {
		t.Errorf("poruka: %q", q.Get("error"))
	}
	stranica := o.posalji(marko, w.Header().Get("Location"), nil)
	nova, potrosena := oznakaNaStranici(t, stranica)
	if potrosena != oznaka || nova == oznaka || !strings.Contains(stranica.Body.String(), `value="21"`) || !strings.Contains(stranica.Body.String(), `name="back" value="/vodocuvar"`) {
		t.Errorf("obrazac: nova %s, potrošena %s", nova, potrosena)
	}
	uspjeh(t, o.posalji(marko, "/readings/create", sa(ocitanje, "level_cm", "21", "oznaka_obrasca", nova)))
	if n := o.broj(t, `SELECT SUM(level_cm) FROM readings`); n != 33 {
		t.Errorf("zbroj upisanih vodostaja: %v", n)
	}
	// vodostaj koji nije broj ne troši oznaku
	w = o.posalji(marko, "/readings/create", sa(ocitanje, "level_cm", "x"))
	if _, q := preusmjerenje(t, w); q.Get("error") == "" || q.Has("potrosena") || q.Get("back") != "/vodocuvar" {
		t.Errorf("krivi unos: %v", q)
	}
}

// prijavaSFotografijama šalje obrazac nove prijave s fotografijama
func (o *okolinaTerena) prijavaSFotografijama(t *testing.T, sesija string, polja url.Values, slike ...[]byte) *httptest.ResponseRecorder {
	t.Helper()
	var tijelo bytes.Buffer
	m, greske := multipart.NewWriter(&tijelo), []error{}
	for k, v := range polja {
		greske = append(greske, m.WriteField(k, v[0]))
	}
	for _, s := range slike {
		dio, err := m.CreateFormFile("slike", "rampa.png")
		if err == nil {
			_, err = dio.Write(s)
		}
		greske = append(greske, err)
	}
	if err := errors.Join(append(greske, m.Close())...); err != nil {
		t.Error(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/prijave", &tijelo)
	r.Header.Set("Content-Type", m.FormDataContentType())
	return o.primi(sesija, r)
}

// Nova prijava poslana dvaput iz istog obrasca jedan je nacrt, s fotografijama
// jednom. Fotografija koja prvi put nije poslana dodaje se tom nacrtu.
func TestPrijavaIzIstogObrascaSpremaSeJednom(t *testing.T) {
	o := novaOkolinaTerena(t)
	marko, osoba := o.sesija(t, "vodočuvar"), o.osobe["vodočuvar"]
	prijave := func() []models.PrijavaSTerena {
		sve, err := repository.NewPrijavaRepository(o.baza, o.rec).List(context.Background(), repository.FiltarPrijava{UserID: osoba.ID.String()})
		if err != nil {
			t.Fatal(err)
		}
		return sve
	}
	oznaka, _ := oznakaNaStranici(t, o.posalji(marko, "/prijave/nova", nil))
	rampa := url.Values{"id": {""}, "vrsta": {models.PrijavaObavijest}, "naslov": {"Oštećena rampa"}, "opis": {"Savijena je."}, "oznaka_obrasca": {oznaka},
		"datum": {time.Now().In(models.Zagreb).Format("2006-01-02")}}
	crvena, plava := probnaSlika(40, 30, color.RGBA{200, 0, 0, 255}), probnaSlika(40, 30, color.RGBA{0, 0, 200, 255})
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.prijavaSFotografijama(t, marko, rampa, crvena) }) {
		uspjeh(t, w)
	}
	if p := prijave(); len(p) != 1 || len(p[0].Slike) != 1 {
		t.Fatalf("osam istih slanja: %d prijava", len(p))
	}
	if s := uspjeh(t, o.prijavaSFotografijama(t, marko, rampa)); s != "Prijava je već spremljena." {
		t.Errorf("ponovno bez fotografije: %s", s)
	}
	uspjeh(t, o.prijavaSFotografijama(t, marko, rampa, crvena, plava))
	if p := prijave(); len(p) != 1 || len(p[0].Slike) != 2 {
		t.Fatalf("dodana fotografija: %d prijava, %d fotografija", len(p), len(p[0].Slike))
	}

	// drugi tekst iz istog obrasca ne prepisuje prvu prijavu
	w := o.prijavaSFotografijama(t, marko, sa(rampa, "naslov", "Otpad u kanalu"))
	if _, q := preusmjerenje(t, w); !strings.HasPrefix(q.Get("error"), "Nacrt nije spremljen jer je iz ovog obrasca već spremljena prijava „Oštećena rampa”") {
		t.Errorf("poruka: %q", q.Get("error"))
	}
	nova, potrosena := oznakaNaStranici(t, o.posalji(marko, w.Header().Get("Location"), nil))
	if potrosena != oznaka || nova == oznaka || len(prijave()) != 1 {
		t.Errorf("obrazac: nova %s, potrošena %s", nova, potrosena)
	}
	uspjeh(t, o.prijavaSFotografijama(t, marko, sa(rampa, "naslov", "Otpad u kanalu", "oznaka_obrasca", nova)))
	uspjeh(t, o.prijavaSFotografijama(t, marko, sa(rampa, "oznaka_obrasca", uuid.NewString()))) // drugi otvoreni obrazac
	uspjeh(t, o.prijavaSFotografijama(t, marko, sa(rampa, "oznaka_obrasca", "")))
	if n := len(prijave()); n != 4 {
		t.Errorf("prijava: %d", n)
	}
}

// Obrisan nacrt ponovnim slanjem istog obrasca ne oživi, nego nastane nov, i
// kad je obrisano više njih. Nov nacrt poslan dvaput i dalje je jedan.
// Krivo upisano i kod ponovnog slanja javlja što ne valja.
func TestPrijavaIzObrascaObrisanogNacrta(t *testing.T) {
	o := novaOkolinaTerena(t)
	marko, spremiste := o.sesija(t, "vodočuvar"), repository.NewPrijavaRepository(o.baza, o.rec)
	oznaka, _ := oznakaNaStranici(t, o.posalji(marko, "/prijave/nova", nil))
	rampa := url.Values{"vrsta": {models.PrijavaObavijest}, "naslov": {"Oštećena rampa"}, "opis": {"Savijena je."}, "oznaka_obrasca": {oznaka}}
	kamo := func(polja url.Values) (string, url.Values) {
		return preusmjerenje(t, o.prijavaSFotografijama(t, marko, polja))
	}
	if _, q := kamo(sa(rampa, "opis", "")); !strings.Contains(q.Get("error"), "upiši opis") || q.Has("potrosena") {
		t.Errorf("prvo slanje bez opisa: %v", q)
	}
	prvi, _ := kamo(rampa)
	if _, q := kamo(sa(rampa, "opis", "")); !strings.Contains(q.Get("error"), "upiši opis") {
		t.Errorf("ponovno slanje bez opisa: %v", q)
	}
	bila := map[string]bool{prvi: true}
	for zadnji, i := prvi, 0; i < 2; i++ {
		if err := spremiste.Delete(t.Context(), strings.TrimPrefix(zadnji, "/prijave/")); err != nil {
			t.Fatal(err)
		}
		nov, _ := kamo(rampa)
		opet, q := kamo(rampa)
		if n := o.broj(t, `SELECT COUNT(*) FROM prijave`); bila[nov] || opet != nov || n != 1 || q.Get("success") != "Prijava je već spremljena." {
			t.Errorf("poslije %d. brisanja: %s, ponovno %s %v, prijava %v", i+1, nov, opet, q, n)
		}
		bila[nov], zadnji = true, nov
	}
}

// Upis koji baza odbije ne troši oznaku: isti obrazac poslan ponovno upiše se
func TestOdbijenUpisNeTrosiOznakuObrasca(t *testing.T) {
	o := novaOkolinaTerena(t)
	marko, ana := o.sesija(t, "vodočuvar"), o.sesija(t, "rukovoditelj")
	danas := time.Now().In(models.Zagreb)
	put := "/sredstva/skladista/" + o.skladiste.ID + "/promet"
	salji := map[string]func() *httptest.ResponseRecorder{}
	primka := url.Values{"vrsta": {models.PrometPrimka}, "sredstvo": {o.sredstvoBezOblika(t)}, "datum": {danas.Format("2006-01-02")}, "kolicina": {"40"}, "oznaka_obrasca": {uuid.NewString()}}
	salji["mts_promet"] = func() *httptest.ResponseRecorder { return o.posalji(ana, put, primka) }
	ocitanje := url.Values{"station_id": {o.letva.ID.String()}, "level_cm": {"12"}, "measured_at": {danas.Add(-time.Hour).Format("2006-01-02T15:04")}, "oznaka_obrasca": {uuid.NewString()}}
	salji["readings"] = func() *httptest.ResponseRecorder { return o.posalji(marko, "/readings/create", ocitanje) }
	rampa := url.Values{"vrsta": {models.PrijavaObavijest}, "naslov": {"Oštećena rampa"}, "opis": {"Savijena je."}, "vodotok_code": {"Primjerica"}, "oznaka_obrasca": {uuid.NewString()}}
	salji["prijave"] = func() *httptest.ResponseRecorder { return o.prijavaSFotografijama(t, marko, rampa) }
	for tablica, posalji := range salji {
		if _, err := o.baza.Exec(`CREATE TRIGGER odbij BEFORE INSERT ON ` + tablica + ` BEGIN SELECT RAISE(ABORT, 'odbijeno'); END`); err != nil {
			t.Fatal(err)
		}
		if w := posalji(); w.Code != http.StatusOK { // zahvat odmah pokaže obrazac s porukom
			if _, q := preusmjerenje(t, w); q.Get("error") == "" || q.Has("potrosena") {
				t.Errorf("%s: odbijen upis javlja %v", tablica, q)
			}
		}
		if _, err := o.baza.Exec(`DROP TRIGGER odbij`); err != nil {
			t.Fatal(err)
		}
		uspjeh(t, posalji())
		if s := uspjeh(t, posalji()); !strings.Contains(s, "već ") || o.broj(t, `SELECT COUNT(*) FROM `+tablica) != 1 {
			t.Errorf("%s: treće slanje: %s", tablica, s)
		}
	}
	// tko nije vodočuvar, ne piše prijavu ni s oznakom
	if _, q := preusmjerenje(t, o.prijavaSFotografijama(t, ana, rampa)); q.Get("error") == "" {
		t.Errorf("prijavu je spremio rukovoditelj: %v", q)
	}
}

// Zadatak poslan dvaput iz istog obrasca (ili u isti čas) upiše se jednom i
// daje odgovor kao da je prošlo prvi put. Dva otvorena obrasca s istim
// tekstom daju dva zadatka. Obrisan zadatak ponovnim slanjem istog obrasca
// ne oživljava pod starom oznakom.
func TestZadatakIzIstogObrascaUpisujeSeJednom(t *testing.T) {
	o := novaOkolinaTerena(t)
	ana := o.sesija(t, "rukovoditelj")
	markoID := o.osobe["vodočuvar"].ID.String()
	otvori := func(put string) (string, string) {
		return oznakaNaStranici(t, o.posalji(ana, put, nil))
	}
	broj := func() float64 { return o.broj(t, `SELECT COUNT(*) FROM vodocuvarski_zadaci`) }

	oznaka, _ := otvori("/vodocuvar")
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	zadatak := url.Values{"vodocuvar": {markoID}, "tekst": {"Obići ustavu Primjerovo"}, "za": {danas}, "natrag": {"/vodocuvar"}}
	prvi := sa(zadatak, "oznaka_obrasca", oznaka)
	poruke := map[string]int{}
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(ana, "/vodocuvar/zadatak", prvi) }) {
		poruke[uspjeh(t, w)]++
	}
	if broj() != 1 || len(poruke) != 2 {
		t.Fatalf("osam istih slanja: %v zadataka, poruke %v", broj(), poruke)
	}
	// Dva otvorena obrasca s istim tekstom ostaju dva zadatka; obrazac bez oznake također
	druga, _ := otvori("/vodocuvar")
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", sa(zadatak, "oznaka_obrasca", druga)))
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", zadatak))
	if n := broj(); n != 3 {
		t.Fatalf("tri različita zadatka: %v", n)
	}

	// Isti obrazac s promijenjenim tekstom ne upisuje se šutke, nego vraća novu oznaku
	w := o.posalji(ana, "/vodocuvar/zadatak", sa(prvi, "tekst", "Pregledati propust"))
	_, q := preusmjerenje(t, w)
	if !strings.HasPrefix(q.Get("error"), "Ovaj obrazac je već upisan: „Obići ustavu Primjerovo”.") {
		t.Errorf("drugi tekst: %q", q.Get("error"))
	}
	nova, potrosena := otvori(w.Header().Get("Location"))
	if potrosena != oznaka || nova == oznaka || broj() != 3 {
		t.Errorf("nakon drugog teksta: nova %s, potrošena %s, zadataka %v", nova, potrosena, broj())
	}
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", sa(zadatak, "tekst", "Pregledati propust", "oznaka_obrasca", nova)))
	if n := broj(); n != 4 {
		t.Fatalf("novi zadatak s novom oznakom: %v", n)
	}

	// Kalendar zadataka također nosi jednokratnu oznaku i potrošenu oznaku
	kalOznaka, _ := otvori("/vodocuvar/kalendar?vodocuvar=" + markoID)
	kalZad := sa(zadatak, "tekst", "Kalendarski obilazak", "oznaka_obrasca", kalOznaka, "natrag", "/vodocuvar/kalendar?vodocuvar="+markoID)
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", kalZad))
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", kalZad))
	if n := broj(); n != 5 {
		t.Fatalf("kalendar dvaput: %v", n)
	}
	wKal := o.posalji(ana, "/vodocuvar/zadatak", sa(kalZad, "tekst", "Drugi kalendarski"))
	if novaKal, potrosenaKal := otvori(wKal.Header().Get("Location")); potrosenaKal != kalOznaka || novaKal == kalOznaka {
		t.Errorf("kalendar potrošena: nova %s, potrošena %s", novaKal, potrosenaKal)
	}
	if s := porukaZadatka(&models.Zadatak{Tekst: "proba"}, false); !strings.Contains(s, "na sljedećem listu") {
		t.Errorf("poruka bez dana: %q", s)
	}

	// Zadatak koji je u međuvremenu obrisan ne smije se vratiti pod starom oznakom
	prviID := models.ZapisIzObrasca("zadatak", o.osobe["rukovoditelj"].ID.String(), oznaka).String()
	if _, err := o.baza.Exec(`DELETE FROM vodocuvarski_zadaci WHERE id = ?`, prviID); err != nil {
		t.Fatal(err)
	}
	if _, err := o.rec.Archive(t.Context(), o.baza, repository.EntityZadaci, prviID, &models.Zadatak{ID: prviID}); err != nil {
		t.Fatal(err)
	}
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", prvi))
	uspjeh(t, o.posalji(ana, "/vodocuvar/zadatak", prvi))
	if n := o.broj(t, `SELECT COUNT(*) FROM vodocuvarski_zadaci WHERE id = ?`, prviID); n != 0 {
		t.Errorf("obrisani zadatak %s vratio se na površinu", prviID)
	}
	if n := broj(); n != 5 {
		t.Errorf("poslije brisanja i dva slanja: %v zadataka, želim 5", n)
	}
}

// Upis (bilješka/naredba) poslan dvaput iz istog obrasca upiše se jednom i
// daje odgovor kao da je prošlo prvi put; dva posebno otvorena obrasca daju
// dva upisa, a drugi tekst pod potrošenom oznakom se odbija.
func TestUpisIzIstogObrascaUpisujeSeJednom(t *testing.T) {
	o := novaOkolinaTerena(t)
	ana := o.sesija(t, "rukovoditelj")
	markoID := o.osobe["vodočuvar"].ID.String()
	oznakaUpisa := func(put string) (string, string) {
		t.Helper()
		w := o.posalji(ana, put, nil)
		_, dio, ima := strings.Cut(w.Body.String(), `action="/vodocuvar/upis"`)
		if !ima {
			t.Fatalf("%s nema obrazac /vodocuvar/upis (kod %d)", put, w.Code)
		}
		m := rePoljeOznake.FindStringSubmatch(dio)
		if m == nil {
			t.Fatalf("%s: obrazac /vodocuvar/upis nema jednokratnu oznaku", put)
		}
		return m[1], m[3]
	}
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	listRepo := repository.NewVodocuvarRepository(o.baza, o.rec)
	brojUpisa := func(listID string) int {
		t.Helper()
		l, err := listRepo.Get(t.Context(), listID)
		if err != nil || l == nil {
			t.Fatalf("list %s: %v", listID, err)
		}
		return len(l.Upisi)
	}

	oznaka, _ := oznakaUpisa("/vodocuvar")
	upis := url.Values{"vodocuvar": {markoID}, "datum": {danas}, "tekst": {"Pregledati nasip kod Primjerova"}, "natrag": {"/vodocuvar"}}
	prvi := sa(upis, "oznaka_obrasca", oznaka)
	poruke := map[string]int{}
	var listPut string
	for _, w := range istodobno(func() *httptest.ResponseRecorder { return o.posalji(ana, "/vodocuvar/upis", prvi) }) {
		put, q := preusmjerenje(t, w)
		if q.Get("success") == "" {
			t.Fatalf("neuspjeh: %v", q)
		}
		listPut = put
		poruke[q.Get("success")]++
	}
	listID := strings.TrimPrefix(listPut, "/vodocuvar/")
	if n := brojUpisa(listID); n != 1 || len(poruke) != 2 {
		t.Fatalf("osam istih slanja: %d upisa, poruke %v", n, poruke)
	}

	// Na stranici samog lista obrazac /vodocuvar/upis također ima jednokratnu oznaku
	listOznaka, _ := oznakaUpisa(listPut)
	saLista := sa(upis, "list", listID, "tekst", "Bilješka sa stranice lista", "natrag", listPut, "oznaka_obrasca", listOznaka)
	uspjeh(t, o.posalji(ana, "/vodocuvar/upis", saLista))
	uspjeh(t, o.posalji(ana, "/vodocuvar/upis", saLista))
	if n := brojUpisa(listID); n != 2 {
		t.Fatalf("dvaput sa stranice lista: %d upisa", n)
	}

	// Novi otvoreni obrazac s istim tekstom i stari obrazac bez oznake dodaju nove upise
	drugaOznaka, _ := oznakaUpisa(listPut)
	uspjeh(t, o.posalji(ana, "/vodocuvar/upis", sa(saLista, "oznaka_obrasca", drugaOznaka)))
	uspjeh(t, o.posalji(ana, "/vodocuvar/upis", sa(upis, "list", listID, "tekst", "Bez oznake")))
	if n := brojUpisa(listID); n != 4 {
		t.Fatalf("četiri različita upisa: %d", n)
	}

	// Drugi tekst pod već potrošenom oznakom se odbija i vraća novu oznaku s data-potroseno
	w := o.posalji(ana, "/vodocuvar/upis", sa(saLista, "tekst", "Drugačiji tekst"))
	_, q := preusmjerenje(t, w)
	if !strings.HasPrefix(q.Get("error"), "Ovaj obrazac je već upisan: „Bilješka sa stranice lista”.") {
		t.Errorf("drugi tekst: %q", q.Get("error"))
	}
	nova, potrosena := oznakaUpisa(w.Header().Get("Location"))
	if potrosena != listOznaka || nova == listOznaka || brojUpisa(listID) != 4 {
		t.Errorf("potrošena: nova %s, potrošena %s, upisa %d", nova, potrosena, brojUpisa(listID))
	}
	uspjeh(t, o.posalji(ana, "/vodocuvar/upis", sa(saLista, "tekst", "Drugačiji tekst", "oznaka_obrasca", nova)))
	if n := brojUpisa(listID); n != 5 {
		t.Errorf("upis s novom oznakom: %d", n)
	}
}
