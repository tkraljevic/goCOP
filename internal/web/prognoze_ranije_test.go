package web

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	webassets "gocop/web"
)

// Sati dvaju izdanja u bazi za izvoz ranije prognoze: 5. 10. 2026. u 10 h
// i 9. 10. 2026. u 19 h po mjesnom vremenu, te 3. 10. u 10 h za izdanje
// starije od zapisa o izdanjima (samo satne vrijednosti).
var (
	satStarog    = time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC).Unix() / 3600
	satNovog     = time.Date(2026, 10, 9, 17, 0, 0, 0, time.UTC).Unix() / 3600
	satPrastarog = time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC).Unix() / 3600
)

// bazaDvaIzdanja: postojeća fikstura s izdanjem 5. 10. (vrijednosti 30 +
// sat) i novije izdanje 9. 10. s drugim brojkama (500 + sat). Svako ima svoj
// zapis s kišom, dnevnu prognozu (77 i 777) i mađarsku prognozu koju je
// izdavač tada imao (222 i 333); staro izdanje nosi upozorenje, novo nijedno.
func bazaDvaIzdanja(t *testing.T) string {
	t.Helper()
	put := bazaPrognoza(t, satStarog)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var izdane []prognoza.Izdana
	for _, letva := range []string{"belisce", "donji-miholjac"} {
		for sat := int64(0); sat <= 72; sat++ {
			v := 500 + float64(sat)
			izdane = append(izdane, prognoza.Izdana{Letva: letva, Velicina: "vodostaj", Izdano: satNovog, Ciljni: satNovog + sat,
				Vrijednost: v, Dolje: v - 2, Gore: v + 2, Model: "proba"})
		}
	}
	if err := prognoza.SpremiIzdane(db, izdane); err != nil {
		t.Fatal(err)
	}
	for _, iz := range []struct {
		sat    int64
		cm, hu float64
	}{{satStarog, 77, 222}, {satNovog, 777, 333}} {
		var dnevne []prognoza.DnevnaIzdana
		for dan := 0; dan <= 6; dan++ {
			dnevne = append(dnevne, prognoza.DnevnaIzdana{Letva: "belisce", Izdano: iz.sat, Dan: dan,
				Ciljni: iz.sat + int64(24*dan), Vrijednost: iz.cm, Dolje: iz.cm - 5, Gore: iz.cm + 5, Model: prognoza.ModelDnevni})
		}
		if err := prognoza.SpremiDnevne(db, dnevne); err != nil {
			t.Fatal(err)
		}
		_, ciljevi := daniPregleda(satOdEpohe(iz.sat))
		if _, err := db.Exec(`INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?, 'belisce', ?, ?, ?, 0)`,
			prognoza.Podrijetlo, iz.sat-2, ciljevi[0], iz.hu); err != nil {
			t.Fatal(err)
		}
	}
	upozorenja := map[int64][]prognoza.Upozorenje{
		satStarog: {{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "moslavina", Zadnje: satStarog - 11,
			Upitno: []prognoza.Upitno{{Letva: "belisce", OdSata: 7}}}},
		satNovog: {},
	}
	for _, sat := range []int64{satStarog, satNovog} {
		if _, err := prognoza.SpremiZapisIzdanja(db, prognoza.ZapisIzdanja{Izdano: sat, Cvor: "cvor-izdavac",
			Nastalo: satOdEpohe(sat).Add(20 * time.Minute), Upozorenja: upozorenja[sat],
			Kisa: map[string]prognoza.DnevniNiz{prognoza.OborinaKljuc("Z"): {0: 11}}}); err != nil {
			t.Fatal(err)
		}
	}
	return put
}

// rukovateljRanijih je rukovatelj prognoza nad bazom s dva izdanja.
func rukovateljRanijih(t *testing.T) *PrognozeHandler {
	t.Helper()
	return rukovateljBaze(t, bazaDvaIzdanja(t))
}

// rukovateljBaze je rukovatelj prognoza nad zadanom bazom; kiša po
// slivovima javlja iz kojeg je izdanja tražena, a izdanje bez zapisa nema je,
// kao na čvoru.
func rukovateljBaze(t *testing.T, put string) *PrognozeHandler {
	t.Helper()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	h.kisa = func() KisaSlivovaFunc {
		return func(ctx context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
			palo := 99.0
			sat, ranije := IzdanjeZahtjeva(ctx)
			switch {
			case ranije && sat == satStarog:
				palo = 11
			case ranije && sat < satStarog:
				return nil, nil, errors.New("uz izdanje kiša po međuslivovima nije zapisana")
			}
			return []prognoza.StanjeSliva{{Sliv: "Z", Razina: 1, Palo72: palo, Dolazi48: 1, ImaPalo72: true, ImaDolazi48: true}}, nil, nil
		}
	}
	return h
}

// izvezi poziva izvoz s upitom i vraća odgovor.
func izvezi(h *PrognozeHandler, upit string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.IzvoziPrognoze(w, httptest.NewRequest(http.MethodGet, "/prognoze.xlsx"+upit, nil))
	return w
}

// Izvoz ranijeg izdanja nosi brojke, dnevnu prognozu, upozorenja, kišu i
// mađarsku prognozu toga izdanja, a ne zadnjega; bez dana i sata izvoz je
// kao dosad.
func TestIzvozRanijegIzdanja(t *testing.T) {
	h := rukovateljRanijih(t)
	w := izvezi(h, "?dan=2026-10-05&sat=10")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if d := w.Header().Get("Content-Disposition"); !strings.Contains(d, "prognoza_izdanje_2026-10-05_10h.xlsx") {
		t.Errorf("ime datoteke: %s", d)
	}
	staro := tekstZipa(t, w.Body.Bytes())
	for _, want := range []string{"izdano 5.10.2026. u 10:00 (ranije izdanje)", "Ranije izdanje, izvezeno",
		"Prognoza izdana 5.10.2026. u 10:00, izračunata u 10:20.", ">36<", ">42<", ">77<", ">222<", "nema mjerenja", "u zadnja tri dana palo je 11 mm"} {
		if !strings.Contains(staro, want) {
			t.Errorf("u izvozu ranijeg izdanja nema %q", want)
		}
	}
	for _, nema := range []string{">506<", ">777<", ">333<", "nije izdana;", "Zadnja prognoza je za"} {
		if strings.Contains(staro, nema) {
			t.Errorf("u izvozu ranijeg izdanja je %q", nema)
		}
	}

	w = izvezi(h, "")
	if w.Code != http.StatusOK {
		t.Fatalf("zadnje izdanje: status %d: %s", w.Code, w.Body.String())
	}
	if d := w.Header().Get("Content-Disposition"); strings.Contains(d, "izdanje") {
		t.Errorf("ime datoteke zadnjeg izdanja: %s", d)
	}
	zadnje := tekstZipa(t, w.Body.Bytes())
	for _, want := range []string{">506<", ">777<", ">333<", "u zadnja tri dana palo je 99 mm"} {
		if !strings.Contains(zadnje, want) {
			t.Errorf("u izvozu zadnjeg izdanja nema %q", want)
		}
	}
	for _, nema := range []string{"ranije izdanje", ">222<", "nema mjerenja"} {
		if strings.Contains(zadnje, nema) {
			t.Errorf("u izvozu zadnjeg izdanja je %q", nema)
		}
	}
}

// Sat bez izdanja daje najbliže ranije, s napomenom koliko je ranije. Ono
// se ne proglašava zastarjelim pod „Upozorenja uz izdanje”: to upozorenje
// izdanje nije imalo, a vrijednosti nisu upitne zato što je traženi sat
// kasniji. Prije prvog izdanja i uz krivi upit izvoza nema.
func TestIzvozRanijegBezIzdanjaUSatu(t *testing.T) {
	h := rukovateljRanijih(t)
	w := izvezi(h, "?dan=2026-10-05&sat=15")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if d := w.Header().Get("Content-Disposition"); !strings.Contains(d, "prognoza_izdanje_2026-10-05_10h.xlsx") {
		t.Errorf("ime datoteke: %s", d)
	}
	txt := tekstZipa(t, w.Body.Bytes())
	for _, want := range []string{"Za 5.10.2026. u 15:00 prognoza nije izdana; najbliže ranije izdanje je 5.10.2026. u 10:00 (5 h ranije), izračunato u 10:20.",
		">36<"} {
		if !strings.Contains(txt, want) {
			t.Errorf("u izvozu nema %q", want)
		}
	}
	for _, nema := range []string{">506<", "Zadnja prognoza je za", "sve vrijednosti upitne"} {
		if strings.Contains(txt, nema) {
			t.Errorf("u izvozu je %q", nema)
		}
	}

	w = izvezi(h, "?dan=2026-10-01&sat=9")
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "najstarije izdanje u bazi je 5.10.2026. u 10:00") {
		t.Errorf("prije prvog izdanja: %d %s", w.Code, w.Body.String())
	}
	for _, upit := range []string{"?dan=5.10.2026.&sat=9", "?dan=2026-10-05&sat=24", "?dan=2026-10-05"} {
		if w := izvezi(h, upit); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", upit, w.Code)
		}
	}
	prazan := NewPrognozeHandler(nil, nil, nil)
	if w := izvezi(prazan, "?dan=2026-10-05&sat=10"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Nijedna prognoza još nije izdana.") {
		t.Errorf("bez baze: %d %s", w.Code, w.Body.String())
	}
}

// Poruka kaže kad je izvezeno izdanje izračunato, s danom kad to nije dan
// izdanja; bez zapisa o izdanju to ne zna.
func TestPorukaRanijegIzdanja(t *testing.T) {
	iz := RanijeIzdanje{Trazeno: satOdEpohe(satStarog), Izdano: satOdEpohe(satStarog),
		Nastalo: time.Date(2026, 10, 5, 8, 41, 0, 0, time.UTC), Zapis: true, Dnevna: true, Upozorenja: true, Kisa: true}
	if got, want := iz.Poruka(), "Prognoza izdana 5.10.2026. u 10:00, izračunata u 10:41."; got != want {
		t.Errorf("%q\nželim\n%q", got, want)
	}
	kasnije := iz
	kasnije.Trazeno, kasnije.Nastalo = satOdEpohe(satStarog+5), time.Date(2026, 10, 6, 6, 12, 0, 0, time.UTC)
	if got, want := kasnije.Poruka(), "Za 5.10.2026. u 15:00 prognoza nije izdana; najbliže ranije izdanje je "+
		"5.10.2026. u 10:00 (5 h ranije), izračunato 6.10.2026. u 08:12."; got != want {
		t.Errorf("%q\nželim\n%q", got, want)
	}
	if got := (RanijeIzdanje{Trazeno: iz.Trazeno, Izdano: iz.Izdano}).Poruka(); !strings.HasPrefix(got,
		"Prognoza izdana 5.10.2026. u 10:00. Izvoz nema ono što uz to izdanje nije zapisano: dnevna prognoza;") {
		t.Errorf("bez zapisa: %q", got)
	}
	if !strings.Contains(iz.Napomena(satOdEpohe(satNovog)), "Ranije izdanje, izvezeno 9.10.2026. u 19:00. Prognoza izdana") {
		t.Errorf("napomena: %q", iz.Napomena(satOdEpohe(satNovog)))
	}
	var nema *CitacPrognoza
	if nema.Na(satStarog) != nil {
		t.Error("prikovan čitač bez baze")
	}
	if _, ima := nema.OpisIzdanja(satOdEpohe(satStarog)); ima {
		t.Error("opis izdanja bez baze")
	}
	if _, ima, err := nema.PocetciZapisa(); ima || err != nil {
		t.Error("početci zapisa bez baze")
	}
	if ima, err := nema.KisaZapisana(satOdEpohe(satStarog)); ima || err != nil {
		t.Error("kiša bez baze")
	}
	if _, ranije := IzdanjeZahtjeva(context.Background()); ranije {
		t.Error("zahtjev bez ranijeg izdanja ga ima")
	}
	if sat, ranije := IzdanjeZahtjeva(UzRanijeIzdanje(context.Background(), iz)); !ranije || sat != satStarog {
		t.Errorf("sat ranijeg izdanja %d %v", sat, ranije)
	}
}

// Postavke nude izvoz ranije prognoze svakome tko može izvoziti: kažu od kad
// baza čuva izdanja, a za traženi sat koje se izdanje izvozi.
func TestPostavkeRanijaPrognoza(t *testing.T) {
	h := rukovateljRanijih(t)
	h.SetPostavke(predlozakPostavki(t))
	stranica := func(upit string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
		h.ShowPostavke(w, r)
		return w.Code, w.Body.String()
	}
	kod, html := stranica("")
	if kod != http.StatusOK {
		t.Fatalf("postavke bez kruga preuzimanja: %d — izvoz ranije prognoze mora biti dostupan", kod)
	}
	for _, want := range []string{`id="ranije"`, "Najstarije izdanje u bazi je od 5.10.2026. u 10:00", `min="2026-10-05"`, `name="sat"`, "23:00"} {
		if !strings.Contains(html, want) {
			t.Errorf("odjeljak nema %q", want)
		}
	}
	if strings.Contains(html, "prog-ranije-ishod") {
		t.Error("ishod stoji, a ništa nije traženo")
	}
	_, html = stranica("?dan=2026-10-05&sat=12")
	for _, want := range []string{"Za 5.10.2026. u 12:00 prognoza nije izdana; najbliže ranije izdanje je 5.10.2026. u 10:00 (2 h ranije), izračunato u 10:20.",
		`href="/prognoze.xlsx?dan=2026-10-05&amp;izdanje=` + oznakaIzdanja(satStarog, satOdEpohe(satStarog).Add(20*time.Minute)) + `&amp;sat=12"`,
		`value="2026-10-05"`, `<option value="12" selected>`} {
		if !strings.Contains(html, want) {
			t.Errorf("ishod nema %q", want)
		}
	}
	_, html = stranica("?dan=2026-10-01&sat=9")
	if !strings.Contains(html, "ni ranije nema sačuvane prognoze") || strings.Contains(html, "/prognoze.xlsx?") {
		t.Error("prije prvog izdanja nudi se izvoz")
	}
	_, html = stranica("?dan=nije&sat=9")
	if !strings.Contains(html, "Ranije izdanje: dan nije ispravan datum.") {
		t.Error("krivi dan bez poruke")
	}

	// Gumb Postavke stoji na pregledu čim ima prognoze, i bez kruga preuzimanja.
	pregled := iscrtaj(t, "prognoze.html", PrognozePageData{CurrentUser: &models.User{FullName: "Ana Anić"}, ActiveNav: "prognoze",
		Izdano: "5.10.2026. u 10:00", Tablice: []TablicaPrognoza{{Naslov: "Pritoke", Letve: []LetvaPrognoze{{Kod: "gornja", Naziv: "Gornji Brod"}}}}})
	if !strings.Contains(pregled, `href="/prognoze/postavke"`) {
		t.Error("na pregledu s prognozom nema gumba Postavke")
	}

	prazan := NewPrognozeHandler(nil, nil, nil)
	prazan.SetPostavke(predlozakPostavki(t))
	w := httptest.NewRecorder()
	prazan.ShowPostavke(w, httptest.NewRequest(http.MethodGet, "/prognoze/postavke", nil))
	if w.Code != http.StatusSeeOther {
		t.Errorf("bez izdanja i bez kruga postavke ne vode na pregled: %d", w.Code)
	}
}

// oznakaIzdanja je oznaka izdanja u poveznici s postavki: sat izdanja i kad
// je izračunato (0 bez zapisa).
func oznakaIzdanja(sat int64, nastalo time.Time) string {
	n := int64(0)
	if !nastalo.IsZero() {
		n = nastalo.Unix()
	}
	return strconv.FormatInt(sat, 10) + "-" + strconv.FormatInt(n, 10)
}

// predlozakPostavki učitava stranicu „Postavke prognoze” kao poslužitelj.
func predlozakPostavki(t *testing.T) *template.Template {
	t.Helper()
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("base.html").Funcs(templateFuncs()).
		ParseFS(templatesFS, DijeloviPredloska("prognoze_postavke.html")...)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

// Isto izdanje piše se jednako na izdavaču i na čvoru koji ga je primio
// nadoknadom (samo zadnju verziju sata): ni jedan ne broji koliko je puta
// sat izdan, jer primatelj to ne zna, nego kaže kad je izvezeno izdanje
// izračunao izdavač.
func TestPorukaRanijegIstaNaSvimCvorovima(t *testing.T) {
	sat := satStarog
	prvi, drugi := time.Date(2026, 10, 5, 8, 12, 0, 0, time.UTC), time.Date(2026, 10, 5, 8, 41, 0, 0, time.UTC)
	izdane := []prognoza.Izdana{{Letva: "belisce", Velicina: "vodostaj", Izdano: sat, Ciljni: sat + 1,
		Vrijednost: 40, Dolje: 38, Gore: 42, Model: "proba"}}
	otvori := func(t *testing.T) (string, *sql.DB) {
		put := filepath.Join(t.TempDir(), "prognoze.db")
		db, err := prognoza.Otvori(put)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return put, db
	}
	putIzdavaca, izdavac := otvori(t)
	for _, nastalo := range []time.Time{prvi, drugi} {
		if err := prognoza.SpremiIzdane(izdavac, izdane); err != nil {
			t.Fatal(err)
		}
		if _, err := prognoza.SpremiZapisIzdanja(izdavac, prognoza.ZapisIzdanja{Izdano: sat, Nastalo: nastalo, Cvor: "cvor-izdavac"}); err != nil {
			t.Fatal(err)
		}
	}
	putPrimatelja, primatelj := otvori(t)
	if _, err := prognoza.PrimiIzdanje(primatelj, "v9", prognoza.PaketIzdanja{Zapis: prognoza.ZapisIzdanja{Izdano: sat, Verzija: 2,
		Nastalo: drugi, Cvor: "cvor-izdavac"}}); err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(primatelj, izdane); err != nil {
		t.Fatal(err)
	}
	poruka := func(put string) string {
		c, err := OtvoriPrognoze(put)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		iz, ok, err := nadjiRanije(c, satOdEpohe(sat))
		if err != nil || !ok {
			t.Fatalf("izdanja nema: %v", err)
		}
		return iz.Poruka()
	}
	naIzdavacu, naPrimatelju := poruka(putIzdavaca), poruka(putPrimatelja)
	if naIzdavacu != naPrimatelju {
		t.Errorf("izdavač: %q\nprimatelj: %q", naIzdavacu, naPrimatelju)
	}
	if want := "Prognoza izdana 5.10.2026. u 10:00, izračunata u 10:41."; !strings.HasPrefix(naIzdavacu, want) {
		t.Errorf("%q\nželim\n%q", naIzdavacu, want)
	}
}

// Sat koji još nije došao nema izdanja ni ranijeg ni zadnjeg: izvoz ga ne
// daje kao „najbliže ranije” zadnje izdanje (koje bi tada izgledalo
// zastarjelo, sa svim vrijednostima upitnima), nego kaže da sat nije došao.
func TestRanijeIzdanjeSatKojiNijeDosao(t *testing.T) {
	h := rukovateljRanijih(t)
	h.SetPostavke(predlozakPostavki(t))
	buduci := time.Now().In(models.Zagreb).Add(6 * time.Hour)
	upit := "?dan=" + buduci.Format("2006-01-02") + "&sat=" + strconv.Itoa(buduci.Hour())
	w := izvezi(h, upit)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "još nije došao") {
		t.Errorf("izvoz za sat koji nije došao: %d %s", w.Code, w.Header().Get("Content-Disposition"))
	}
	r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
	wp := httptest.NewRecorder()
	h.ShowPostavke(wp, r)
	html := wp.Body.String()
	if !strings.Contains(html, "još nije došao") || strings.Contains(html, "/prognoze.xlsx?") || strings.Contains(html, "nije izdana;") {
		t.Errorf("postavke za sat koji nije došao nude izvoz ili ne kažu zašto")
	}
	// Tekući sat je dopušten: izdanje mu je zadnje ili najbliže ranije.
	sada := time.Now().In(models.Zagreb)
	if w := izvezi(h, "?dan="+sada.Format("2006-01-02")+"&sat="+strconv.Itoa(sada.Hour())); w.Code != http.StatusOK {
		t.Errorf("tekući sat: %d %s", w.Code, w.Body.String())
	}
}

// Izdanje starije od zapisa o izdanjima izvozi se s onim što ima: izvoz i
// postavke kažu što uz njega nije zapisano, a napomena ne tvrdi da su
// upozorenja, dnevna prognoza i kiša iz njega. Postavke kažu od kad baza
// ima koji dio izdanja.
func TestIzvozRanijegBezZapisa(t *testing.T) {
	put := bazaDvaIzdanja(t)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	var izdane []prognoza.Izdana
	for _, letva := range []string{"belisce", "donji-miholjac"} {
		for sat := int64(0); sat <= 72; sat++ {
			v := 900 + float64(sat)
			izdane = append(izdane, prognoza.Izdana{Letva: letva, Velicina: "vodostaj", Izdano: satPrastarog, Ciljni: satPrastarog + sat,
				Vrijednost: v, Dolje: v - 2, Gore: v + 2, Model: "proba"})
		}
	}
	if err := prognoza.SpremiIzdane(db, izdane); err != nil {
		t.Fatal(err)
	}
	db.Close()
	h := rukovateljBaze(t, put)
	w := izvezi(h, "?dan=2026-10-03&sat=10")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	txt := tekstZipa(t, w.Body.Bytes())
	nezapisano := "Izvoz nema ono što uz to izdanje nije zapisano: dnevna prognoza; upozorenja (inačica programa koja je " +
		"izdala prognozu nije ih bilježila, pa se ne vidi je li pri izdavanju sve radilo); kiša po međuslivovima; koje je " +
		"tuđe prognoze izdavač tada imao (uzete su one izdane do sata izdanja)."
	for _, want := range []string{"Prognoza izdana 3.10.2026. u 10:00. " + nezapisano, ">906<",
		"Iz tog izdanja (iz zadnjeg, kad je sat izdan više puta) su brojke; mjerenja na grafovima"} {
		if !strings.Contains(txt, want) {
			t.Errorf("u izvozu nema %q", want)
		}
	}
	for _, nema := range []string{"upozorenja, dnevna prognoza", "su brojke, dnevna prognoza", "u zadnja tri dana palo je"} {
		if strings.Contains(txt, nema) {
			t.Errorf("u izvozu je %q", nema)
		}
	}

	// Izdanje sa svim zapisima ne nabraja ništa nezapisano.
	staro := tekstZipa(t, izvezi(h, "?dan=2026-10-05&sat=10").Body.Bytes())
	if !strings.Contains(staro, "su brojke, dnevna prognoza, upozorenja, kiša po međuslivovima i tuđe prognoze koje je izdavač tada imao;") ||
		strings.Contains(staro, "nije zapisano") {
		t.Error("izvoz izdanja sa svim zapisima ne kaže da je sve iz njega")
	}

	h.SetPostavke(predlozakPostavki(t))
	stranica := func(upit string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
		h.ShowPostavke(w, r)
		return w.Body.String()
	}
	html := stranica("")
	for _, want := range []string{"Najstarije izdanje u bazi je od 3.10.2026. u 10:00",
		"Uz starija izdanja nije zapisano sve: dnevna prognoza od 5.10.2026. u 10:00; kiša po međuslivovima i tuđe " +
			"prognoze koje je izdavač imao od 5.10.2026. u 10:00; upozorenja od 5.10.2026. u 10:00."} {
		if !strings.Contains(html, want) {
			t.Errorf("postavke nemaju %q", want)
		}
	}
	if html := stranica("?dan=2026-10-03&sat=10"); !strings.Contains(html, "Izvoz nema ono što uz to izdanje nije zapisano: dnevna prognoza;") {
		t.Error("postavke za izdanje bez zapisa ne kažu što nije zapisano")
	}
}

// Izdanje inačice koja upozorenja nije bilježila (0.0.34): zapis, dnevna i
// kiša postoje, a upozorenja ne; napomena ne tvrdi da su iz izdanja.
func TestNapomenaIzdanjaBezUpozorenja(t *testing.T) {
	iz := RanijeIzdanje{Trazeno: satOdEpohe(satStarog), Izdano: satOdEpohe(satStarog),
		Nastalo: satOdEpohe(satStarog).Add(5 * time.Minute), Zapis: true, Dnevna: true, Kisa: true}
	if got, want := iz.Poruka(), "Prognoza izdana 5.10.2026. u 10:00, izračunata u 10:05. Izvoz nema ono što uz to izdanje "+
		"nije zapisano: upozorenja (inačica programa koja je izdala prognozu nije ih bilježila, pa se ne vidi je li pri "+
		"izdavanju sve radilo)."; got != want {
		t.Errorf("%q\nželim\n%q", got, want)
	}
	if n := iz.Napomena(satOdEpohe(satNovog)); !strings.Contains(n, "su brojke, dnevna prognoza, kiša po međuslivovima i "+
		"tuđe prognoze koje je izdavač tada imao;") {
		t.Errorf("napomena: %q", n)
	}
}

// Ograničenje imenuje samo dijelove koji ne sežu do prvog izdanja, a dio
// kojeg nema nijedno izdanje kaže se tako; kad sve seže do prvog, ništa.
func TestOgranicenjeZapisa(t *testing.T) {
	if got := ogranicenjeZapisa(prognoza.Pocetci{Izdane: satStarog, Dnevne: satStarog, Zapis: satNovog}); got !=
		"Uz starija izdanja nije zapisano sve: kiša po međuslivovima i tuđe prognoze koje je izdavač imao od "+
			"9.10.2026. u 19:00; upozorenja još ni uz jedno izdanje." {
		t.Errorf("%q", got)
	}
	if got := ogranicenjeZapisa(prognoza.Pocetci{Izdane: 7, Dnevne: 7, Zapis: 7, Upozorenja: 7}); got != "" {
		t.Errorf("sve od prvog izdanja: %q", got)
	}
}

// Prelazak na zimsko i ljetno vrijeme: jesenski sat 02:00 dolazi dvaput i
// zadano je kasniji (zimsko vrijeme), a ljetno=1 raniji; poruke uz takav sat
// kažu koje vrijeme. Proljetni sat 02:00 ne postoji i ne postaje tiho 03:00.
func TestTrazeniSatPrelazakVremena(t *testing.T) {
	sada := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	utc := func(d, h int, m time.Month, g int) time.Time { return time.Date(g, m, d, h, 0, 0, 0, time.UTC) }
	for _, x := range []struct {
		upit string
		want time.Time
	}{
		{"dan=2026-10-25&sat=1", utc(24, 23, time.October, 2026)},
		{"dan=2026-10-25&sat=2", utc(25, 1, time.October, 2026)},
		{"dan=2026-10-25&sat=2&ljetno=1", utc(25, 0, time.October, 2026)},
		{"dan=2026-10-25&sat=3", utc(25, 2, time.October, 2026)},
		{"dan=2026-10-25&sat=3&ljetno=1", utc(25, 2, time.October, 2026)},
		{"dan=2026-03-29&sat=1", utc(29, 0, time.March, 2026)},
		{"dan=2026-03-29&sat=3", utc(29, 1, time.March, 2026)},
	} {
		q, _ := url.ParseQuery(x.upit)
		if got, err := trazeniSat(q, sada); err != nil || !got.Equal(x.want) {
			t.Errorf("%s: %v %v, želim %v", x.upit, got.UTC(), err, x.want)
		}
	}
	q, _ := url.ParseQuery("dan=2026-03-29&sat=2")
	if got, err := trazeniSat(q, sada); err == nil || !strings.Contains(err.Error(), "ne postoji") {
		t.Errorf("proljetni 02:00: %v %v", got.UTC(), err)
	}
	for sat, want := range map[time.Time]string{
		utc(25, 0, time.October, 2026):  "25.10.2026. u 02:00 (ljetno vrijeme)",
		utc(25, 1, time.October, 2026):  "25.10.2026. u 02:00 (zimsko vrijeme)",
		utc(25, 2, time.October, 2026):  "25.10.2026. u 03:00",
		utc(24, 23, time.October, 2026): "25.10.2026. u 01:00",
	} {
		if got := satRanijeg(sat); got != want {
			t.Errorf("%v: %q, želim %q", sat, got, want)
		}
	}
}

// Dok traje prvi jesenski sat 02:00–02:59 (ljetno vrijeme), upit za 02:00
// bez ljetno=1 bira ljetni sat jer zimski još nije došao; prije 02:00 oba
// se odbijaju, a čim dođe zimski 02:00, zadano je zimski.
func TestTrazeniSatTijekomPonovljenogSata(t *testing.T) {
	ljetni := time.Date(2028, time.October, 29, 0, 0, 0, 0, time.UTC)
	zimski := time.Date(2028, time.October, 29, 1, 0, 0, 0, time.UTC)
	q := url.Values{"dan": {"2028-10-29"}, "sat": {"2"}}
	qLjetno := url.Values{"dan": {"2028-10-29"}, "sat": {"2"}, "ljetno": {"1"}}

	if got, err := trazeniSat(q, ljetni.Add(30*time.Minute)); err != nil || !got.Equal(ljetni) {
		t.Errorf("tijekom ljetnog 02:30 bez ljetno=1: %v (%v), želim %v", got.UTC(), err, ljetni)
	}
	if got, err := trazeniSat(q, zimski.Add(30*time.Minute)); err != nil || !got.Equal(zimski) {
		t.Errorf("tijekom zimskog 02:30 bez ljetno=1: %v (%v), želim %v", got.UTC(), err, zimski)
	}
	if got, err := trazeniSat(qLjetno, zimski.Add(30*time.Minute)); err != nil || !got.Equal(ljetni) {
		t.Errorf("tijekom zimskog 02:30 s ljetno=1: %v (%v), želim %v", got.UTC(), err, ljetni)
	}
	if got, err := trazeniSat(q, ljetni.Add(-30*time.Minute)); err == nil || !strings.Contains(err.Error(), "još nije došao") {
		t.Errorf("prije ljetnog 02:00: %v (%v)", got.UTC(), err)
	}
	if d := drugiSat(ljetni, ljetni.Add(30*time.Minute)); d.URL != "" {
		t.Errorf("poveznica na zimski sat prije nego što je došao: %+v", d)
	}
	if d := drugiSat(zimski, zimski.Add(30*time.Minute)); !strings.Contains(d.URL, "ljetno=1") {
		t.Errorf("u zimskom satu nema poveznice na ljetni: %+v", d)
	}
	if d := drugiSat(ljetni, zimski.Add(30*time.Minute)); d.URL == "" || strings.Contains(d.URL, "ljetno=1") {
		t.Errorf("s ljetnog u zimskom satu nema poveznice na zimski: %+v", d)
	}
}

// Jesenski dan s izdanjima u oba sata 02:00: zadano se izvozi kasniji, uz
// poveznicu na raniji, a ljetno=1 izvozi raniji. Bez kasnijeg je raniji
// najbliže ranije izdanje, imenovan svojim vremenom.
func TestRanijeIzdanjeDvaSata(t *testing.T) {
	ljetni := time.Date(2025, 10, 26, 0, 0, 0, 0, time.UTC).Unix() / 3600
	zimski := ljetni + 1
	put := bazaPrognoza(t, ljetni)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(db, []prognoza.Izdana{{Letva: "belisce", Velicina: "vodostaj", Izdano: zimski,
		Ciljni: zimski + 1, Vrijednost: 444, Dolje: 440, Gore: 448, Model: "proba"}}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	h := rukovateljBaze(t, put)
	h.SetPostavke(predlozakPostavki(t))
	stranica := func(upit string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
		h.ShowPostavke(w, r)
		return w.Body.String()
	}
	html := stranica("?dan=2025-10-26&sat=2")
	for _, want := range []string{"Prognoza izdana 26.10.2025. u 02:00 (zimsko vrijeme).",
		`href="/prognoze.xlsx?dan=2025-10-26&amp;izdanje=` + oznakaIzdanja(zimski, time.Time{}) + `&amp;sat=2"`,
		`href="/prognoze/postavke?dan=2025-10-26&amp;ljetno=1&amp;sat=2#ranije"`} {
		if !strings.Contains(html, want) {
			t.Errorf("postavke za kasniji 02:00 nemaju %q", want)
		}
	}
	html = stranica("?dan=2025-10-26&sat=2&ljetno=1")
	for _, want := range []string{"Prognoza izdana 26.10.2025. u 02:00 (ljetno vrijeme).",
		`href="/prognoze.xlsx?dan=2025-10-26&amp;izdanje=` + oznakaIzdanja(ljetni, time.Time{}) + `&amp;ljetno=1&amp;sat=2"`,
		`href="/prognoze/postavke?dan=2025-10-26&amp;sat=2#ranije"`} {
		if !strings.Contains(html, want) {
			t.Errorf("postavke za raniji 02:00 nemaju %q", want)
		}
	}
	w := izvezi(h, "?dan=2025-10-26&sat=2&ljetno=1")
	if w.Code != http.StatusOK || !strings.Contains(tekstZipa(t, w.Body.Bytes()), "Prognoza izdana 26.10.2025. u 02:00 (ljetno vrijeme).") {
		t.Errorf("izvoz ranijeg 02:00: %d", w.Code)
	}

	db, err = prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.ObrisiIzdanje(db, zimski); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if html := stranica("?dan=2025-10-26&sat=2"); !strings.Contains(html, "Za 26.10.2025. u 02:00 (zimsko vrijeme) prognoza "+
		"nije izdana; najbliže ranije izdanje je 26.10.2025. u 02:00 (ljetno vrijeme) (1 h ranije).") {
		t.Error("bez kasnijeg 02:00 raniji nije najbliže ranije imenovan svojim vremenom")
	}
}

// Izdanje je označeno satom najnovijeg mjerenja, pa zna nastati i prije
// punog sata kojim je označeno; Prognoze ga tada već pokazuju. Taj se sat
// smije tražiti i prije nego što dođe, a postavke ga zadano nude. Sat iza
// zadnjeg izdanja koji još nije došao i dalje se odbija.
func TestRanijeIzdanjeOznacenoSatomKojiNijeDosao(t *testing.T) {
	sljedeci := time.Now().Truncate(time.Hour).Add(time.Hour)
	h := rukovateljBaze(t, bazaPrognoza(t, sljedeci.Unix()/3600))
	h.SetPostavke(predlozakPostavki(t))
	w := izvezi(h, "?"+upitSata(sljedeci).Encode())
	if w.Code != http.StatusOK {
		t.Fatalf("sat zadnjeg izdanja prije punog sata: %d %s", w.Code, w.Body.String())
	}
	if txt := tekstZipa(t, w.Body.Bytes()); !strings.Contains(txt, "Prognoza izdana "+satRanijeg(sljedeci)+".") {
		t.Error("izvoz ne daje zadnje izdanje za njegov sat")
	}
	kasnije := sljedeci.Add(time.Hour)
	if w := izvezi(h, "?"+upitSata(kasnije).Encode()); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "još nije došao") {
		t.Errorf("sat iza zadnjeg izdanja: %d %s", w.Code, w.Body.String())
	}

	r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke", nil)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
	wp := httptest.NewRecorder()
	h.ShowPostavke(wp, r)
	l := sljedeci.In(models.Zagreb)
	for _, want := range []string{`value="` + l.Format("2006-01-02") + `"`, `max="` + l.Format("2006-01-02") + `"`,
		`<option value="` + strconv.Itoa(l.Hour()) + `" selected>`} {
		if !strings.Contains(wp.Body.String(), want) {
			t.Errorf("postavke zadano ne nude sat zadnjeg izdanja: nema %q", want)
		}
	}
}

// Izvoz s postavki daje izdanje koje je stranica najavila. Kad se izdanje
// između pretrage i preuzimanja promijeni — stigne izdanje za traženi sat
// ili se sat izda iznova — izvoz se ne preuzima, nego se postavke otvore s
// novim nalazom i kažu zašto.
func TestIzvozSPostavkiDajeNajavljenoIzdanje(t *testing.T) {
	put := bazaDvaIzdanja(t)
	h := rukovateljBaze(t, put)
	h.SetPostavke(predlozakPostavki(t))
	stranica := func(upit string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/prognoze/postavke"+upit, nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{FullName: "Ana Anić"}))
		h.ShowPostavke(w, r)
		return w.Body.String()
	}
	poveznica := func(upit string) string {
		t.Helper()
		m := regexp.MustCompile(`href="/prognoze\.xlsx(\?[^"]*)"`).FindStringSubmatch(stranica(upit))
		if m == nil {
			t.Fatalf("postavke za %s ne nude izvoz", upit)
		}
		return html.UnescapeString(m[1])
	}
	pisi := func(f func(*sql.DB) error) {
		t.Helper()
		pb, err := prognoza.Otvori(put)
		if err != nil {
			t.Fatal(err)
		}
		defer pb.Close()
		if err := f(pb); err != nil {
			t.Fatal(err)
		}
	}

	link := poveznica("?dan=2026-10-05&sat=12")
	w := izvezi(h, link)
	if w.Code != http.StatusOK || !strings.Contains(tekstZipa(t, w.Body.Bytes()),
		"Za 5.10.2026. u 12:00 prognoza nije izdana; najbliže ranije izdanje je 5.10.2026. u 10:00") {
		t.Fatalf("izvoz najavljenog izdanja: %d", w.Code)
	}

	// Za traženi sat stiglo je izdanje: izvoz ga ne daje umjesto najavljenog.
	sat := satStarog + 2
	pisi(func(pb *sql.DB) error {
		return prognoza.SpremiIzdane(pb, []prognoza.Izdana{{Letva: "belisce", Velicina: "vodostaj", Izdano: sat,
			Ciljni: sat + 1, Vrijednost: 640, Dolje: 638, Gore: 642, Model: "proba"}})
	})
	w = izvezi(h, link)
	kamo := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(kamo, "/prognoze/postavke?") || !strings.HasSuffix(kamo, "#ranije") {
		t.Fatalf("izvoz nakon promjene: %d %q", w.Code, kamo)
	}
	nalaz := stranica(strings.TrimSuffix(strings.TrimPrefix(kamo, "/prognoze/postavke"), "#ranije"))
	for _, want := range []string{"Izvoz nije preuzet: od pretrage je stiglo ili izračunato novije izdanje.",
		"Prognoza izdana 5.10.2026. u 12:00."} {
		if !strings.Contains(nalaz, want) {
			t.Errorf("postavke nakon promjene nemaju %q", want)
		}
	}
	if w := izvezi(h, poveznica("?dan=2026-10-05&sat=12")); w.Code != http.StatusOK ||
		!strings.Contains(tekstZipa(t, w.Body.Bytes()), ">640<") {
		t.Errorf("nova poveznica ne daje novo izdanje: %d", w.Code)
	}

	// Sat izdan iznova: najavljena verzija više nije zadnja.
	link = poveznica("?dan=2026-10-05&sat=10")
	pisi(func(pb *sql.DB) error {
		_, err := prognoza.SpremiZapisIzdanja(pb, prognoza.ZapisIzdanja{Izdano: satStarog, Cvor: "cvor-izdavac",
			Nastalo: satOdEpohe(satStarog).Add(40 * time.Minute)})
		return err
	})
	if w := izvezi(h, link); w.Code != http.StatusSeeOther {
		t.Errorf("izvoz sata izdanog iznova nakon pretrage: %d", w.Code)
	}
	// Upit bez oznake izdanja (ručno upisan) daje zadnju verziju, kao dosad.
	if w := izvezi(h, "?dan=2026-10-05&sat=10"); w.Code != http.StatusOK ||
		!strings.Contains(tekstZipa(t, w.Body.Bytes()), "izračunata u 10:40") {
		t.Errorf("izvoz bez oznake izdanja: %d", w.Code)
	}
}

// Koji dan daje satni, a koji dnevni model, uz izdanje se ne pamti: ranije
// izdanje izvozi se po današnjem odabiru „Izvoz u Excel” i današnjoj
// provjeri modela, pa napomena to kaže, a brojke ostaju iz izdanja.
func TestNapomenaModelPoDanimaPremaDanasnjem(t *testing.T) {
	want := "Prema današnjem stanju su: koji dan daje satni, a koji dnevni model (odabir „Izvoz u Excel” u " +
		"Postavkama prognoze i, uz kombinaciju, dani koje je odredila provjera), godišnji vodostaji, zabilježene " +
		"krajnosti i list „O prognozi”."
	h := rukovateljRanijih(t)
	w := izvezi(h, "?dan=2026-10-05&sat=10")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if txt := tekstZipa(t, w.Body.Bytes()); !strings.Contains(txt, "mjerenja na grafovima sežu do sata izdanja. "+want) {
		t.Errorf("napomena izvoza ne kaže da odabir modela po danima slijedi današnje postavke")
	}
}
