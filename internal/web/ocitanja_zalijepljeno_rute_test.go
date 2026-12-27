package web

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// bezPrava je prijavljena osoba bez ijedne dužnosti: Iva Ivić ne upisuje
// očitanja ni na jednoj letvi
func bezPrava() (*models.User, *models.UserPermissions) {
	u := models.User{ID: uuid.New(), FullName: "Iva Ivić", IsActive: true}
	return &u, models.NewUserPermissions(u)
}

// naLetvi zove rukovatelja letve iz putanje /readings/station/{id}/…
func naLetvi(h http.HandlerFunc, r *http.Request, id string, u *models.User, p *models.UserPermissions) *httpOdgovor {
	r.SetPathValue("id", id)
	w := odgovor(h, r, u, p)
	return &httpOdgovor{w.Code, w.Header().Get("Location"), htmlUTekst(w.Body.String())}
}

// httpOdgovor je status, preusmjerenje i stranica bez HTML zapisa znakova
type httpOdgovor struct {
	status   int
	location string
	html     string
}

// poruka vraća putanju preusmjerenja i poruku iz njezina upita
func (o *httpOdgovor) poruka(t *testing.T, kljuc string) (string, string) {
	t.Helper()
	if o.status != http.StatusSeeOther {
		t.Fatalf("očekivano preusmjerenje, dobiveno %d", o.status)
	}
	u, err := url.Parse(o.location)
	if err != nil {
		t.Fatal(err)
	}
	return u.Path, u.Query().Get(kljuc)
}

// zagreb je trenutak po našem satu
func zagreb(g int, m time.Month, d, h int) time.Time {
	return time.Date(g, m, d, h, 0, 0, 0, models.Zagreb)
}

const ispisLetve = "Vodostaj (cm) - satni podaci za razdoblje 07.09.2026. - 07.09.2026.\n" +
	"Primjerica - Primjerovo (DHMZ)\n" +
	"07.09.2026. 00 h    -118\n" +
	"07.09.2026. 01 h    -118\n" +
	"07.09.2026. 02 h    -119\n" +
	"07.09.2026. 03 h    x119\n"

// Zalijepljeni ispis s letve uspoređuje se s onim što letva već ima: koliko
// je novih, koliko istih, koliko s drugom vrijednošću i koliko nečitljivih.
// Isto se dobije iz obrasca, iz višedijelnog obrasca i iz Excel ispisa, a
// ništa se ne upisuje.
func TestZalijepljenaOcitanjaPregled(t *testing.T) {
	o := novaOkolinaPrava(t)
	ctx := context.Background()
	for sat, cm := range map[int]int{0: -118, 1: -100} {
		v := cm
		if err := o.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.st.ID.String(),
			MeasuredAt: zagreb(2026, 9, 7, sat).UTC(), LevelCm: &v, Source: models.ReadingSourceManual, UserID: o.pero.ID.String()}); err != nil {
			t.Fatal(err)
		}
	}
	prije, _, _, _ := o.ocitanja.Stats(ctx)
	id := o.st.ID.String()
	putanja := "/readings/station/" + id + "/zalijepi"
	excel := napraviXLSX(t, [][]string{
		{"Vodostaj za razdoblje 07.09.2026. - 07.09.2026."},
		{"Vrijeme očitanja", "Rbr.", "Primjerica - Primjerovo (DHMZ)"},
		{"07.09.2026. 00:00 ", "0", "-118"}, {"07.09.2026. 01:00 ", "1", "-118"}, {"07.09.2026. 02:00 ", "2", "-119"},
	})
	for _, s := range []struct {
		opis   string
		r      *http.Request
		greska string
	}{
		{"običan obrazac", obicniObrazac(putanja, url.Values{"tekst": {ispisLetve}}.Encode()), "<strong>1</strong><span>ne upisuje se</span>"},
		{"višedijelni obrazac", viseDijelni(t, putanja, map[string]string{"tekst": ispisLetve}), "<strong>1</strong><span>ne upisuje se</span>"},
		{"tekstna datoteka s BOM-om", viseDijelni(t, putanja, nil, datotekaObrasca{"datoteka", "ispis.txt", "\ufeff" + ispisLetve}), "<strong>1</strong><span>ne upisuje se</span>"},
		{"Excel ispis", viseDijelni(t, putanja, map[string]string{"tekst": "zanemaruje se"}, datotekaObrasca{"datoteka", "ispis.xlsx", string(excel)}), "<strong>0</strong><span>ne upisuje se</span>"},
	} {
		t.Run(s.opis, func(t *testing.T) {
			odg := naLetvi(o.h.HandleZalijepiPregled, s.r, id, o.pero, o.peroOvl)
			if odg.status != http.StatusOK {
				t.Fatalf("pregled: %d %s", odg.status, odg.location)
			}
			for _, treba := range []string{"Primjerovo · satna očitanja", "<strong>1</strong><span>novo</span>", "<strong>1</strong><span>već upisano</span>",
				"<strong>1</strong><span>s drugom vrijednošću</span>", s.greska} {
				if !strings.Contains(odg.html, treba) {
					t.Errorf("pregled nema %q", treba)
				}
			}
		})
	}
	if poslije, _, _, _ := o.ocitanja.Stats(ctx); poslije != prije {
		t.Errorf("pregled je upisao očitanja: %d → %d", prije, poslije)
	}
}

// Pregled zalijepljenog ne otvara se za letvu koje nema ni bez prava, a
// prazan unos, stari Excel, Excel koji to nije ili nije ispis s letve i tekst
// bez ijednog retka s datumom vraćaju na letvu s porukom.
func TestZalijepljenaOcitanjaPregledOdbija(t *testing.T) {
	o := novaOkolinaPrava(t)
	id := o.st.ID.String()
	iva, ivaOvl := bezPrava()
	if odg := naLetvi(o.h.HandleZalijepiPregled, obicniObrazac("/", "tekst=x"), uuid.NewString(), o.pero, o.peroOvl); odg.status != http.StatusNotFound {
		t.Errorf("letva koje nema: %d", odg.status)
	}
	datoteka := func(ime, sadrzaj string) *http.Request {
		return viseDijelni(t, "/", nil, datotekaObrasca{"datoteka", ime, sadrzaj})
	}
	for _, s := range []struct {
		opis   string
		u      *models.User
		p      *models.UserPermissions
		r      *http.Request
		poruka string
	}{
		{"bez prava", iva, ivaOvl, obicniObrazac("/", "tekst="+url.QueryEscape(ispisLetve)), "Nemaš pravo upisivati očitanja na Primjerovo"},
		{"prazno", o.pero, o.peroOvl, viseDijelni(t, "/", map[string]string{"tekst": "  "}, datotekaObrasca{"datoteka", "prazno.txt", ""}),
			"Zalijepi očitanja ili odaberi datoteku"},
		{"stari Excel", o.pero, o.peroOvl, datoteka("ispis.xls", "\xd0\xcf\x11\xe0ostatak"),
			"Ovo je stari Excel oblik (.xls). Spremi datoteku kao .xlsx pa je ponovno pošalji."},
		{"Excel koji to nije", o.pero, o.peroOvl, datoteka("ispis.xlsx", "PK nije zip"), "zip"},
		{"Excel koji nije ispis s letve", o.pero, o.peroOvl, datoteka("ispis.xlsx", string(napraviXLSX(t, [][]string{{"nešto"}, {"1", "2"}}))),
			"u tablici nema stupca „Vrijeme očitanja“"},
		{"bez ijednog retka", o.pero, o.peroOvl, obicniObrazac("/", "tekst=Vodostaj+%28cm%29"), "nijedan redak nije prepoznat"},
		{"prevelika datoteka", o.pero, o.peroOvl, datoteka("ispis.txt", strings.Repeat("x", 16<<20+1)), "datoteka je veća od 16 MB"},
	} {
		t.Run(s.opis, func(t *testing.T) {
			odg := naLetvi(o.h.HandleZalijepiPregled, s.r, id, s.u, s.p)
			putanja, poruka := odg.poruka(t, "error")
			if putanja != "/readings/station/"+id+"/uvoz-izvoz" || !strings.Contains(poruka, s.poruka) {
				t.Errorf("%s: %s %q", s.opis, putanja, poruka)
			}
		})
	}
}

// Potvrda upisuje samo retke s čitljivim vremenom i brojem, pod podrijetlom
// koje je stiglo ili zadanim; ista potvrda drugi put ne udvostručuje ništa i
// to kaže.
func TestZalijepljenaOcitanjaPotvrda(t *testing.T) {
	o := novaOkolinaPrava(t)
	id := o.st.ID.String()
	forma := url.Values{
		"kad":        {"2026-09-06T22:00:00Z", "nije vrijeme", "2026-09-06T23:00:00Z", "2026-09-07T00:00:00Z"},
		"vrijednost": {"-118", "5", "x", "-120,0"},
	}
	potvrdi := func(f url.Values) *httpOdgovor {
		return naLetvi(o.h.HandleZalijepiPotvrda, obicniObrazac("/", f.Encode()), id, o.pero, o.peroOvl)
	}
	// nakon upisa natrag u karticu Uvoz i izvoz, gdje je i obrazac
	if put, p := potvrdi(forma).poruka(t, "success"); p != "Upisano 2 od 2 očitanja." || put != "/readings/station/"+id+"/uvoz-izvoz" {
		t.Errorf("prva potvrda: %s %q", put, p)
	}
	if _, p := potvrdi(forma).poruka(t, "success"); p != "Upisano 0 od 2 očitanja. Ostala su već bila upisana." {
		t.Errorf("ponovljena potvrda: %q", p)
	}
	popis, err := o.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: id})
	if err != nil {
		t.Fatal(err)
	}
	upisano := map[string]models.Reading{}
	for _, rd := range popis {
		if rd.Source == models.ReadingSourceImport {
			upisano[rd.MeasuredAt.UTC().Format(time.RFC3339)] = rd
		}
	}
	prvo, drugo := upisano["2026-09-06T22:00:00Z"], upisano["2026-09-07T00:00:00Z"]
	if len(upisano) != 2 || prvo.LevelCm == nil || *prvo.LevelCm != -118 || drugo.LevelCm == nil || *drugo.LevelCm != -120 {
		t.Fatalf("upisano: %+v", upisano)
	}
	if prvo.Origin != "letva.voda.hr — zalijepljeno" || prvo.SourceRef != "letva.voda.hr — zalijepljeno:2026-09-06T22:00:00Z" ||
		prvo.UserID != o.pero.ID.String() {
		t.Errorf("podrijetlo upisanog: %+v", prvo)
	}

	forma.Set("podrijetlo", " HIS-2000 — ispis ")
	forma["kad"], forma["vrijednost"] = []string{"2026-09-07T01:00:00Z"}, []string{"-121"}
	potvrdi(forma)
	popis, _ = o.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: id})
	nadjeno := false
	for _, rd := range popis {
		nadjeno = nadjeno || rd.Origin == "HIS-2000 — ispis" && rd.SourceRef == "HIS-2000 — ispis:2026-09-07T01:00:00Z"
	}
	if !nadjeno {
		t.Error("zadano podrijetlo nije zapisano uz očitanje")
	}
}

// Potvrda za letvu koje nema je 404; bez prijave ili s neispravnim obrascem,
// bez ijednog čitljivog retka i bez prava vraća na letvu s greškom.
func TestZalijepljenaOcitanjaPotvrdaOdbija(t *testing.T) {
	o := novaOkolinaPrava(t)
	id := o.st.ID.String()
	iva, ivaOvl := bezPrava()
	if odg := naLetvi(o.h.HandleZalijepiPotvrda, obicniObrazac("/", ""), uuid.NewString(), o.pero, o.peroOvl); odg.status != http.StatusNotFound {
		t.Errorf("letva koje nema: %d", odg.status)
	}
	for _, s := range []struct {
		opis   string
		u      *models.User
		p      *models.UserPermissions
		tijelo string
		poruka string
	}{
		{"bez prijave", nil, o.peroOvl, "kad=2026-09-06T22:00:00Z&vrijednost=1", "Neispravan zahtjev"},
		{"neispravan obrazac", o.pero, o.peroOvl, "kad=%zz", "Neispravan zahtjev"},
		{"ništa čitljivo", o.pero, o.peroOvl, "kad=jucer&vrijednost=1", "Nijedno očitanje nije potvrđeno"},
		{"bez prava", iva, ivaOvl, "kad=2026-09-06T22:00:00Z&vrijednost=1", "nemaš pravo upisivati očitanja na Primjerovo"},
	} {
		t.Run(s.opis, func(t *testing.T) {
			putanja, poruka := naLetvi(o.h.HandleZalijepiPotvrda, obicniObrazac("/", s.tijelo), id, s.u, s.p).poruka(t, "error")
			if putanja != "/readings/station/"+id+"/uvoz-izvoz" || poruka != s.poruka {
				t.Errorf("%s %q", putanja, poruka)
			}
		})
	}
	if n, _, _, _ := o.ocitanja.Stats(context.Background()); n != 2 {
		t.Errorf("odbijena potvrda upisala je očitanja: %d", n)
	}
}

// Preuzimanje s javne stranice na zahtjev: letva koje nema je 404, bez prava
// i bez veze s javnom stranicom ne kreće, a neuspjelo preuzimanje kaže zašto.
func TestPreuzimanjeSJavneStraniceOdbija(t *testing.T) {
	o := novaOkolinaPrava(t)
	iva, ivaOvl := bezPrava()
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: *o.pero}
	if odg := naLetvi(o.h.HandlePreuzmiJavno, obicniObrazac("/", ""), "nije-uuid", o.pero, o.peroOvl); odg.status != http.StatusNotFound {
		t.Errorf("letva koje nema: %d", odg.status)
	}
	id := o.st.ID.String()
	if _, p := naLetvi(o.h.HandlePreuzmiJavno, obicniObrazac("/", ""), id, iva, ivaOvl).poruka(t, "error"); p != "Nemaš pravo upisivati očitanja na Primjerovo" {
		t.Errorf("bez prava: %q", p)
	}
	if _, p := naLetvi(o.h.HandlePreuzmiJavno, obicniObrazac("/", ""), id, o.pero, o.peroOvl).poruka(t, "error"); p !=
		"Letva nije povezana ni s javnom stranicom ni s telemetrijom; poveži je u obrascu letve" {
		t.Errorf("bez uvoznika: %q", p)
	}
	uvoznik := javnivodostaji.NoviUvoznik(repository.NewJavniSpremiste(o.baza, o.ocitanja), nil)
	o.h.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return uvoznik })
	st := &models.Station{ID: uuid.New(), Code: "nepoznatovo", Name: "Nepoznatovo", JavniURL: "https://nepoznato.primjer.test/letva"}
	if err := o.stanice.CreateStation(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	putanja, p := naLetvi(o.h.HandlePreuzmiJavno, obicniObrazac("/", ""), st.ID.String(), o.pero, admin).poruka(t, "error")
	if putanja != "/readings/station/"+st.ID.String() || p != "Preuzimanje s javne stranice nije uspjelo: nijedan čitač ne prepoznaje adresu https://nepoznato.primjer.test/letva" {
		t.Errorf("neuspjelo preuzimanje: %s %q", putanja, p)
	}
	if s, ok := uvoznik.Stanje(st.ID.String()); !ok || s.Greska == "" {
		t.Error("neuspjelo preuzimanje nije zapisano u stanje letve")
	}
}

// Pregled zalijepljenog koji se ne da iscrtati je greška poslužitelja.
func TestZalijepljenaOcitanjaPregledBezPredloska(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.h.tmplHistory = template.Must(template.New("prazan").Parse(""))
	odg := naLetvi(o.h.HandleZalijepiPregled, obicniObrazac("/", url.Values{"tekst": {ispisLetve}}.Encode()), o.st.ID.String(), o.pero, o.peroOvl)
	if odg.status != http.StatusInternalServerError {
		t.Errorf("pregled bez predloška: %d", odg.status)
	}
}

// Pregled letve koje u međuvremenu nema javlja da je nema, a ne praznu karticu.
func TestPregledUnosaLetveKojeNema(t *testing.T) {
	o := novaOkolinaPrava(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/readings/station/x/zalijepi", nil)
	r.SetPathValue("id", uuid.NewString())
	o.h.pokaziPregledUnosa(w, r, &PregledUvoza{})
	if w.Code != http.StatusNotFound {
		t.Errorf("letva koje nema: %d", w.Code)
	}
}

// Pregled ispravaka letve koje u međuvremenu nema javlja da je nema, a
// stranica koja se ne da iscrtati je greška poslužitelja.
func TestPregledIspravakaBezLetveIPredloska(t *testing.T) {
	o := novaOkolinaPrava(t)
	pregled := func(id string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/readings/station/x/ocitanja/uvoz", nil)
		r.SetPathValue("id", id)
		o.h.pokaziPregledIspravaka(w, r, &PregledOcitanja{})
		return w.Code
	}
	if k := pregled(uuid.NewString()); k != http.StatusNotFound {
		t.Errorf("letva koje nema: %d", k)
	}
	o.h.tmplHistory = template.Must(template.New("prazan").Parse(""))
	if k := pregled(o.st.ID.String()); k != http.StatusInternalServerError {
		t.Errorf("bez predloška: %d", k)
	}
}

// Redak s vremenom u budućnosti ili vodostajem izvan raspona vidi se u
// pregledu s razlogom i ne šalje se na upis, a ostali se upisuju (Odluke
// (15. 11. 2026.), 4). Prije je jedan takav redak nakon potvrde odbio sve.
func TestPregledUnosaPreskaceLoseRetke(t *testing.T) {
	o := novaOkolinaPrava(t)
	id := o.st.ID.String()
	sutra := time.Now().In(models.Zagreb).AddDate(0, 0, 2).Format("02.01.2006.")
	ispis := "07.09.2026. 00 h  -118\n07.09.2026. 01 h  9999\n" + sutra + " 07 h  -117\n"
	odg := naLetvi(o.h.HandleZalijepiPregled, obicniObrazac("/readings/station/"+id+"/zalijepi", url.Values{"tekst": {ispis}}.Encode()), id, o.pero, o.peroOvl)
	if odg.status != http.StatusOK {
		t.Fatalf("pregled: %d %s", odg.status, odg.location)
	}
	for _, treba := range []string{"<strong>1</strong><span>novo</span>", "<strong>2</strong><span>ne upisuje se</span>",
		"vodostaj je izvan razumnog raspona, od -500 do 3000 cm", "<strong>9.999</strong> cm", "vrijeme očitanja ne može biti u budućnosti", "Upiši 1 očitanje"} {
		if !strings.Contains(odg.html, treba) {
			t.Errorf("pregled nema %q", treba)
		}
	}
	if n := strings.Count(odg.html, `name="kad"`); n != 1 {
		t.Errorf("na upis ide %d redaka, a treba 1", n)
	}
}

// Kad se postojeća očitanja letve ne daju pročitati, pregled skupnog unosa se
// ne prikazuje (ne smije označiti sve retke kao nove), nego vraća na istu
// karticu s kratkom porukom bez teksta greške baze; obrazac pamti zalijepljeni
// tekst da osobi ne nestane.
func TestZalijepljenaOcitanjaPregledGreskaCitanja(t *testing.T) {
	o := novaOkolinaPrava(t)
	id := o.st.ID.String()
	// očitanje bez vodostaja (samo temperatura) preskače se pri usporedbi
	temp := 12.5
	if err := o.ocitanja.Create(context.Background(), &models.Reading{
		ID: uuid.New(), StationID: id, MeasuredAt: zagreb(2026, 9, 7, 0).UTC(),
		TempC: &temp, Source: models.ReadingSourceManual, UserID: o.pero.ID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	if m, err := o.h.postojecaOcitanjaZaPregled(context.Background(), o.st, zagreb(2026, 9, 1, 0), time.Now()); err != nil || len(m) != 2 {
		t.Fatalf("postojeća očitanja s jednim bez vodostaja: len=%d err=%v", len(m), err)
	}
	if _, err := o.baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	r := obicniObrazac("/readings/station/"+id+"/zalijepi", url.Values{"tekst": {ispisLetve}}.Encode())
	odg := naLetvi(o.h.HandleZalijepiPregled, r, id, o.pero, o.peroOvl)
	putanja, poruka := odg.poruka(t, "error")
	if putanja != "/readings/station/"+id+"/uvoz-izvoz" {
		t.Errorf("putanja = %q, očekivano /readings/station/%s/uvoz-izvoz", putanja, id)
	}
	if !strings.Contains(poruka, "Postojeća očitanja trenutačno se ne daju pročitati") || !strings.Contains(poruka, "Pokušaj ponovno") {
		t.Errorf("neočekivana poruka: %q", poruka)
	}
	for _, zabranjeno := range []string{"no such table", "SQL", "sql", "readings"} {
		if strings.Contains(poruka, zabranjeno) {
			t.Errorf("poruka sadrži tehnički tekst baze (%q): %q", zabranjeno, poruka)
		}
	}
	obrazac := dioDatoteke(t, "../../web/templates/reading_history.html", `action="/readings/station/{{.Station.ID}}/zalijepi"`, "</form>")
	if !strings.Contains(obrazac, "data-zadrzi-upisano") {
		t.Errorf("obrazac skupnog unosa nema data-zadrzi-upisano")
	}
}
