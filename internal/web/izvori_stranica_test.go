package web

import (
	"bytes"
	"database/sql"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	webassets "gocop/web"
	_ "modernc.org/sqlite"
)

func arhivaZaStranicu(t *testing.T) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := arhiva.PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	// vituki ima podatke i uključen je; his2000-cs ih ima a isključen je
	for _, n := range []struct {
		izvor, letva string
		zapisa       int
	}{
		{"vituki", "paks", 263615}, {"vituki", "baja", 110827},
		{"his2000-cs", "donji-miholjac", 271721},
	} {
		if _, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa)
			VALUES ('dunav',?,?,'vodostaj','satni',?)`, n.letva, n.izvor, n.zapisa); err != nil {
			t.Fatal(err)
		}
	}
	return put
}

// Stranica mora pokazati koliko podataka stoji iza svakog izvora i, još važnije,
// koliko ih leži neiskorišteno — jer se upravo to prije nije vidjelo nigdje.
func TestStranicaIzvoraBrojiNeiskoristeno(t *testing.T) {
	izvori, zanemareno, err := citajIzvoreZaStranicu(arhivaZaStranicu(t), "vodostaji")
	if err != nil {
		t.Fatal(err)
	}
	nadi := func(naziv string) IzvorURedu {
		for _, i := range izvori {
			if i.Naziv == naziv {
				return i
			}
		}
		t.Fatalf("izvora %q nema na popisu", naziv)
		return IzvorURedu{}
	}
	v := nadi("vituki")
	if v.Zapisa != 374442 || v.Nizova != 2 || len(v.Letve) != 2 {
		t.Errorf("vituki: %d zapisa, %d nizova, letve %v", v.Zapisa, v.Nizova, v.Letve)
	}
	if v.Neiskoristen() {
		t.Error("vituki je uključen, a označen je kao neiskorišten")
	}
	if cs := nadi("his2000-cs"); !cs.Neiskoristen() {
		t.Error("his2000-cs je isključen i ima podatke — mora se vidjeti da leži neiskorišten")
	}
	if zanemareno != 271721 {
		t.Errorf("zanemareno %d, očekivano 271721", zanemareno)
	}
	// Izvor bez ijednog niza je zapis o odluci, ne o podacima, i ne broji se.
	if p := nadi("his2000-ukinuto"); p.ImaPodatke() || p.Neiskoristen() {
		t.Error("izvor bez podataka ne smije se voditi kao neiskorišten")
	}
}

// Redoslijed na stranici mora biti red povjerenja, jer o njemu ovisi koja
// vrijednost ulazi u spoj kad su dva izvora jednako točna.
func TestStranicaIzvoraSlazePoRedu(t *testing.T) {
	izvori, _, err := citajIzvoreZaStranicu(arhivaZaStranicu(t), "vodostaji")
	if err != nil {
		t.Fatal(err)
	}
	if len(izvori) < 2 || izvori[0].Naziv != "his2000" {
		t.Fatalf("prvi mora biti his2000: %v", izvori)
	}
	for i := 1; i < len(izvori); i++ {
		if izvori[i-1].Red > izvori[i].Red {
			t.Errorf("%s (red %d) stoji prije %s (red %d)",
				izvori[i-1].Naziv, izvori[i-1].Red, izvori[i].Naziv, izvori[i].Red)
		}
	}
}

// Promjena napomene ne mijenja nijedan broj, pa ne smije pokrenuti ponovno
// spajanje — na Batini bi to bilo 626.065 redaka zbog ispravka tipfelera.
func TestNapomenaNePokreceSpajanje(t *testing.T) {
	put := arhivaZaStranicu(t)
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	letve, err := arhiva.PostaviIzvor(db, arhiva.Izvor{
		Naziv: "vituki", Tocnost: 5, Red: 10, Ukljucen: true, Napomena: "dopisano objašnjenje"})
	if err != nil {
		t.Fatal(err)
	}
	if len(letve) != 0 {
		t.Errorf("zbog napomene se ponovno spaja: %v", letve)
	}
	// A promjena točnosti mora javiti obje letve tog izvora.
	letve, err = arhiva.PostaviIzvor(db, arhiva.Izvor{
		Naziv: "vituki", Tocnost: 8, Red: 10, Ukljucen: true, Napomena: "dopisano objašnjenje"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(letve, ",") != "baja,paks" {
		t.Errorf("letve za ponovno spajanje: %v", letve)
	}
}

// Vrijednosti u obrascu moraju stvarno doći do preglednika. Prva izvedba bila
// je tablica s <form> unutar <tr> — preglednik takav obrazac izbaci iz tablice
// pri raščlambi, pa je stupac "red" ostajao prazan iako ga je predložak ispisao.
func TestObrazacIzvoraNemaFormeUTablici(t *testing.T) {
	html := iscrtaj(t, "izvori.html", IzvoriPageData{
		Izvori: []IzvorURedu{{Izvor: arhiva.Izvor{Naziv: "his2000", Tocnost: 0, Red: 10,
			Ukljucen: true, Napomena: "referenca"}, Nizova: 44, Zapisa: 4542315, Letve: []string{"batina"}}},
	})
	for _, treba := range []string{`name="red" value="10"`, `name="tocnost" value="0"`,
		`name="naziv" value="his2000"`, `name="napomena" value="referenca"`} {
		if !strings.Contains(html, treba) {
			t.Errorf("obrazac nema %s", treba)
		}
	}
	if i := strings.Index(html, "<form"); i >= 0 {
		prije := html[:i]
		if strings.Count(prije, "<table") > strings.Count(prije, "</table>") {
			t.Error("obrazac stoji unutar tablice — preglednik će ga izbaciti i polja će ostati prazna")
		}
	}
}

// Upozorenje o zapisima koji leže neiskorišteni slaže sve glagole s brojem.
// Prije je za dva zapisa pisalo „2 zapisa leže u arhivi a ne ulazi”.
func TestUpozorenjeONeiskoristenimSlazeGlagole(t *testing.T) {
	for n, zeli := range map[int]string{
		1: "1 zapis</strong> leži u arhivi, a ne ulazi u spojeni niz, pa se nigdje ne vidi.",
		2: "2 zapisa</strong> leže u arhivi, a ne ulaze u spojeni niz, pa se nigdje ne vide.",
		5: "5 zapisa</strong> leži u arhivi, a ne ulazi u spojeni niz, pa se nigdje ne vidi.",
	} {
		if html := iscrtaj(t, "izvori.html", IzvoriPageData{Zanemareno: n}); !strings.Contains(html, zeli) {
			t.Errorf("%d: nema %q", n, zeli)
		}
	}
}

// Izvor mora znati gdje mu datoteke stoje. Bez toga se s ove stranice vidi da
// izvor postoji, ali ne i je li mu išta novo stiglo — ni je li disk otkvačen.
func TestIzvorZnaSvojuMapuNaDisku(t *testing.T) {
	stablo := t.TempDir()
	dunav := filepath.Join(stablo, "dunav", "batina")
	if err := os.MkdirAll(dunav, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ime := range []string{
		"batina_his2000_vodostaj_satni_2001-2026.csv",
		"batina_his2000_protok_satni_2001-2025.csv",
		"batina_letva-dhmz_vodostaj_satni_2013.csv",
	} {
		if err := os.WriteFile(filepath.Join(dunav, ime), []byte("vrijeme_utc;vodostaj_cm\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	izvori, _, err := citajIzvoreZaStranicu(arhivaZaStranicu(t), stablo)
	if err != nil {
		t.Fatal(err)
	}
	nadi := func(naziv string) IzvorURedu {
		for _, i := range izvori {
			if i.Naziv == naziv {
				return i
			}
		}
		t.Fatalf("izvora %q nema", naziv)
		return IzvorURedu{}
	}
	h := nadi("his2000")
	if !h.Dostupno || h.Datoteka != 2 || h.Vlastito {
		t.Errorf("his2000: dostupno=%v datoteka=%d vlastito=%v", h.Dostupno, h.Datoteka, h.Vlastito)
	}
	// Ime izvora u nazivu datoteke je ugovor: letva-dhmz ne smije pokupiti
	// his2000 datoteke ni obrnuto.
	if d := nadi("letva-dhmz"); d.Datoteka != 1 {
		t.Errorf("letva-dhmz je pokupio %d datoteka umjesto jedne", d.Datoteka)
	}
	if h.Stablo != stablo {
		t.Errorf("stablo %q, očekivano %q", h.Stablo, stablo)
	}
}

// Otkvačen disk ili preimenovana mapa ne smiju izgledati kao "nema podataka".
func TestNedostupnaMapaSeVidiKaoNedostupna(t *testing.T) {
	izvori, _, err := citajIzvoreZaStranicu(arhivaZaStranicu(t), filepath.Join(t.TempDir(), "nema-ovoga"))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range izvori {
		if i.Dostupno {
			t.Errorf("izvor %s javlja dostupnu mapu koje nema", i.Naziv)
		}
		if i.GreskaPut == "" {
			t.Errorf("izvor %s ne kaže zašto mapa nije dostupna", i.Naziv)
		}
	}
}

// Kartica Svježa arhiva: na računalu koje ulaže zadnje ulaganje i pravilo
// paketa, a na ostalima zadnji primljeni paket. Brojevi su izmišljeni.
func TestKarticaSvjezeArhive(t *testing.T) {
	kad := time.Date(2026, 11, 25, 0, 15, 0, 0, models.Zagreb)
	html := iscrtaj(t, "izvori.html", IzvoriPageData{Svjeza: &SvjezaArhiva{Ulaze: true, Ulozeno: kad, Letvi: 63, Tocaka: 70,
		Izdano: kad.AddDate(0, 0, -2), Paketa: 63}})
	for _, zeli := range []string{"Svježa arhiva", "Zadnje ulaganje", "25. 11. 2026. u 00:15 · 63 letve, 70 točaka",
		"najviše jednom tjedno po letvi", "zadnji 23. 11. 2026. (63 paketa)"} {
		if !strings.Contains(html, zeli) {
			t.Errorf("nema %q", zeli)
		}
	}
	if strings.Contains(html, "ne preuzima izvore") {
		t.Error("računalo koje ulaže piše da ne preuzima")
	}
	if strings.Contains(html, "Čekaju dopunu") {
		t.Error("kad nijedna letva ne čeka dopunu, redak Čekaju dopunu ne smije se prikazati")
	}
	html = iscrtaj(t, "izvori.html", IzvoriPageData{Svjeza: &SvjezaArhiva{Primljeno: kad.AddDate(0, 0, -2), PrimljenoLetvi: 63}})
	for _, zeli := range []string{"Zadnji paket", "23. 11. 2026. · 63 letve", "Ovo računalo ne preuzima izvore; svježa arhiva stiže paketima."} {
		if !strings.Contains(html, zeli) {
			t.Errorf("nema %q", zeli)
		}
	}
	if html := iscrtaj(t, "izvori.html", IzvoriPageData{}); strings.Contains(html, "Svježa arhiva") {
		t.Error("kartica bez stanja")
	}
}

// Kartica Svježa arhiva prikazuje letve koje čekaju dopunu datoteka (koliko ih
// je, najviše pet naziva po abecedi pa „i još N” i kratka uputa), a kad ih
// nema ne piše ništa.
func TestKarticaSvjezeArhiveCekajuDopunu(t *testing.T) {
	if got := (SvjezaArhiva{}).CekajuDopunuTekst(); got != "" {
		t.Errorf("prazan popis dao je %q", got)
	}

	html1 := iscrtaj(t, "izvori.html", IzvoriPageData{
		Svjeza: &SvjezaArhiva{Ulaze: true, CekajuDopunu: []string{"alfa"}},
	})
	for _, zeli := range []string{"Čekaju dopunu", "1 letva (alfa). Dopuni datoteke u stablu ili pri uvozu niza odaberi zamjenu."} {
		if !strings.Contains(html1, zeli) {
			t.Errorf("jedna letva: nema %q", zeli)
		}
	}
	if strings.Contains(html1, "i još") {
		t.Error("za jednu letvu ne smije pisati „i još”")
	}

	html5 := iscrtaj(t, "izvori.html", IzvoriPageData{
		Svjeza: &SvjezaArhiva{Ulaze: true, CekajuDopunu: []string{"gama", "alfa", "epsilon", "beta", "delta"}},
	})
	if zeli := "5 letvi (alfa, beta, delta, epsilon, gama). Dopuni datoteke u stablu ili pri uvozu niza odaberi zamjenu."; !strings.Contains(html5, zeli) {
		t.Errorf("pet letvi: nema %q", zeli)
	}
	if strings.Contains(html5, "i još") {
		t.Error("za točno pet letvi ne smije pisati „i još”")
	}

	html7 := iscrtaj(t, "izvori.html", IzvoriPageData{
		Svjeza: &SvjezaArhiva{Ulaze: true, CekajuDopunu: []string{"letva-g", "letva-e", "letva-c", "letva-a", "letva-f", "letva-d", "letva-b"}},
	})
	if zeli := "7 letvi (letva-a, letva-b, letva-c, letva-d, letva-e i još 2). Dopuni datoteke u stablu ili pri uvozu niza odaberi zamjenu."; !strings.Contains(html7, zeli) {
		t.Errorf("sedam letvi: nema %q", zeli)
	}
	for _, skrivena := range []string{"letva-f", "letva-g"} {
		if strings.Contains(html7, skrivena) {
			t.Errorf("šesta/sedma letva %q ne smije biti ispisana", skrivena)
		}
	}

	// Na računalu koje ne ulaže redak Čekaju dopunu ne prikazuje se.
	htmlBez := iscrtaj(t, "izvori.html", IzvoriPageData{
		Svjeza: &SvjezaArhiva{Ulaze: false, CekajuDopunu: []string{"alfa"}},
	})
	if strings.Contains(htmlBez, "Čekaju dopunu") {
		t.Error("računalo koje ne ulaže ne smije prikazati redak Čekaju dopunu")
	}
}

// Stanje svježe arhive stiže od programa; bez njega kartice nema, a prazno
// stanje kaže da još ničega nije bilo.
func TestStanjeSvjezeArhiveSPosluzitelja(t *testing.T) {
	s := &Server{}
	if s.stanjeSvjezeArhive() != nil || (&IzvoriHandler{}).stanjeSvjeze() != nil {
		t.Error("bez programa kartica postoji")
	}
	s.SetSvjezaArhiva(func() SvjezaArhiva { return SvjezaArhiva{Ulaze: true} })
	h := &IzvoriHandler{svjeza: s.stanjeSvjezeArhive}
	st := h.stanjeSvjeze()
	if st == nil || !st.Ulaze {
		t.Fatalf("stanje %+v", st)
	}
	if st.ZadnjeUlaganje() != "još nije bilo" || !strings.HasSuffix(st.PaketiOstalima(), "; još nijedan") || st.ZadnjiPaket() != "još nije stigao" {
		t.Errorf("prazno stanje: %q, %q, %q", st.ZadnjeUlaganje(), st.PaketiOstalima(), st.ZadnjiPaket())
	}
}

// Polje Točnost na stranici Izvori arhive mora prikazati točnost sa svim
// decimalama koje ima, pa spremanje bez izmjene točnosti ne zaokruži broj.
func TestIzvoriTocnostCuvaDecimale(t *testing.T) {
	html := iscrtaj(t, "izvori.html", IzvoriPageData{
		Izvori: []IzvorURedu{
			{Izvor: arhiva.Izvor{Naziv: "izvor-dec", Tocnost: 2.75, Red: 10, Ukljucen: true}},
			{Izvor: arhiva.Izvor{Naziv: "izvor-pola", Tocnost: 0.5, Red: 10, Ukljucen: true}},
			{Izvor: arhiva.Izvor{Naziv: "izvor-cijeli", Tocnost: 5, Red: 10, Ukljucen: true}},
		},
	})
	for _, zeli := range []string{`name="tocnost" value="2,75"`, `name="tocnost" value="0,5"`, `name="tocnost" value="5"`} {
		if !strings.Contains(html, zeli) {
			t.Errorf("obrazac izvora nema %s", zeli)
		}
	}

	// Kroz SpremiIzvor: vrijednost koju obrazac ispiše za 2,75 mora se spremiti nezaokružena
	m := regexp.MustCompile(`name="tocnost" value="([^"]*)"`).FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("nisam našao polje tocnost u HTML-u")
	}
	var spremljen arhiva.Izvor
	h := NewIzvoriHandler(nil, nil, func(i arhiva.Izvor) ([]string, error) {
		spremljen = i
		return nil, nil
	}, nil)
	form := url.Values{
		"naziv":    {"izvor-dec"},
		"tocnost":  {m[1]},
		"red":      {"10"},
		"ukljucen": {"1"},
		"napomena": {"nova napomena"},
	}
	r := zahtjevPostavki(http.MethodPost, "/administracija/izvori", form, kaoAdmin)
	w := httptest.NewRecorder()
	h.SpremiIzvor(w, r)
	if w.Code != http.StatusSeeOther || spremljen.Tocnost != 2.75 {
		t.Errorf("spremljena točnost = %v (status %d), očekivano 2.75 (ispisano %q)", spremljen.Tocnost, w.Code, m[1])
	}
}

// Izvor s nastavkom -kvar na stranici Izvori ne nudi kvačicu, a izravno
// poslan zahtjev za uključivanje odbija se s porukom zašto; napomena se
// smije spremiti.
func TestIzvorKvaraNaStraniciIzvora(t *testing.T) {
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := arhiva.PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	kvar := arhiva.Kvarni("mjerilo-proba")
	if _, err := db.Exec(`INSERT INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES (?, 20, 20, 0, 'sati mjernog uređaja u kvaru; ne ulazi u račun')`, kvar); err != nil {
		t.Fatal(err)
	}

	html := iscrtaj(t, "izvori.html", IzvoriPageData{
		Izvori: []IzvorURedu{{Izvor: arhiva.Izvor{Naziv: kvar, Tocnost: 20, Red: 20, Napomena: "sati mjernog uređaja u kvaru; ne ulazi u račun"}}},
	})
	if strings.Contains(html, `name="ukljucen"`) {
		t.Errorf("izvor -kvar ne smije nuditi kvačicu:\n%s", html)
	}
	if !strings.Contains(html, "Sati mjernog uređaja u kvaru") || !strings.Contains(html, `name="napomena"`) {
		t.Errorf("izvor -kvar mora pokazati objašnjenje i polje napomene:\n%s", html)
	}

	h := NewIzvoriHandler(nil, nil, func(i arhiva.Izvor) ([]string, error) {
		return arhiva.PostaviIzvor(db, i)
	}, nil)
	r := zahtjevPostavki(http.MethodPost, "/administracija/izvori", url.Values{
		"naziv": {kvar}, "tocnost": {"20"}, "red": {"20"}, "ukljucen": {"1"}, "napomena": {"test"},
	}, kaoAdmin)
	w := httptest.NewRecorder()
	h.SpremiIzvor(w, r)
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusSeeOther || !strings.Contains(loc, "error=") || !strings.Contains(loc, "kvar") {
		t.Errorf("izravno uključivanje -kvar izvora mora vratiti grešku s razlogom, lokacija: %q", loc)
	}

	r2 := zahtjevPostavki(http.MethodPost, "/administracija/izvori", url.Values{
		"naziv": {kvar}, "tocnost": {"20"}, "red": {"20"}, "napomena": {"ručno upisano"},
	}, kaoAdmin)
	w2 := httptest.NewRecorder()
	h.SpremiIzvor(w2, r2)
	loc2, err := url.QueryUnescape(w2.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if w2.Code != http.StatusSeeOther || !strings.Contains(loc2, "success=") {
		t.Errorf("spremanje napomene bez kvačice mora uspjeti, lokacija: %q", loc2)
	}
}

// Na računalu bez arhive (ili s praznom datotekom) stranica Izvori arhive ne
// javlja grešku nego pokazuje rečenicu da će se popis pojaviti kad stigne paket.
// Kad je arhiva oštećena ili spremanje padne na bazi, osoba vidi običnu
// rečenicu bez tehničkog teksta baze, a uzrok ide u dnevnik programa.
func TestStranicaIzvoraBezArhiveIOstecenaArhiva(t *testing.T) {
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska("izvori.html")...)
	if err != nil {
		t.Fatal(err)
	}

	otvori := func(put string) (string, string) {
		t.Helper()
		var dnevnik bytes.Buffer
		stari := log.Writer()
		log.SetOutput(&dnevnik)
		defer log.SetOutput(stari)

		h := NewIzvoriHandler(func() string { return put }, func() string { return "" }, nil, tmpl)
		r := zahtjevPostavki(http.MethodGet, "/administracija/izvori", nil, kaoAdmin)
		w := httptest.NewRecorder()
		h.ShowIzvori(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /administracija/izvori (%s): status %d", put, w.Code)
		}
		return w.Body.String(), dnevnik.String()
	}

	// 1. Datoteke arhive još nema
	nemaPut := filepath.Join(t.TempDir(), "vodostaji.db")
	html, logTxt := otvori(nemaPut)
	if !strings.Contains(html, "Pojavit će se čim se arhiva izgradi ili ugradi paket.") {
		t.Errorf("bez arhive nedostaje postojeća rečenica")
	}
	if strings.Contains(html, "Arhiva se ne čita") || strings.Contains(html, "unable to open") || strings.Contains(html, `class="alert alert-danger">`) {
		t.Errorf("bez arhive ne smije biti crvene greške: %s", logTxt)
	}

	// 2. Prazna datoteka (0 bajtova)
	praznaPut := filepath.Join(t.TempDir(), "prazna.db")
	if err := os.WriteFile(praznaPut, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	htmlPrazna, _ := otvori(praznaPut)
	if !strings.Contains(htmlPrazna, "Pojavit će se čim se arhiva izgradi ili ugradi paket.") || strings.Contains(htmlPrazna, `class="alert alert-danger">`) {
		t.Errorf("prazna datoteka arhive ne smije javiti grešku")
	}

	// 3. Oštećena datoteka arhive: kratka poruka bez tehničkog teksta, uzrok u dnevniku
	ostecenaPut := filepath.Join(t.TempDir(), "ostecena.db")
	if err := os.WriteFile(ostecenaPut, []byte("nije sqlite baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	htmlOst, logOst := otvori(ostecenaPut)
	if !strings.Contains(htmlOst, "Arhiva vodostaja se trenutačno ne da pročitati.") {
		t.Errorf("oštećena arhiva mora pokazati običnu poruku")
	}
	for _, tehnicki := range []string{"file is not a database", "unable to open", "SQL logic error", ostecenaPut} {
		if strings.Contains(htmlOst, tehnicki) {
			t.Errorf("oštećena arhiva otkriva tehnički tekst %q na stranici", tehnicki)
		}
	}
	if !strings.Contains(logOst, "izvori arhive:") {
		t.Errorf("uzrok oštećene arhive nije zapisan u dnevnik: %q", logOst)
	}

	// 4. Ispravna arhiva i dalje radi
	htmlIspravna, _ := otvori(arhivaZaStranicu(t))
	if !strings.Contains(htmlIspravna, "his2000") || strings.Contains(htmlIspravna, `class="alert alert-danger">`) {
		t.Errorf("ispravna arhiva nije prikazala izvore")
	}

	// 5. SpremiIzvor pri kvaru baze ne prikazuje tehnički tekst baze
	var dnevnikSpremi bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnikSpremi)
	defer log.SetOutput(stari)

	lokacija := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		s, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	hKvar := NewIzvoriHandler(nil, nil, func(arhiva.Izvor) ([]string, error) {
		return nil, errors.New("unable to open database file (14)")
	}, tmpl)
	rKvar := zahtjevPostavki(http.MethodPost, "/administracija/izvori", url.Values{
		"naziv": {"his2000"}, "tocnost": {"1"}, "red": {"1"}, "ukljucen": {"1"},
	}, kaoAdmin)
	wKvar := httptest.NewRecorder()
	hKvar.SpremiIzvor(wKvar, rKvar)
	loc := lokacija(wKvar)
	if wKvar.Code != http.StatusSeeOther || !strings.Contains(loc, "Izvor se trenutačno ne da promijeniti.") || strings.Contains(loc, "unable to open") {
		t.Errorf("SpremiIzvor pri kvaru baze: %q", loc)
	}
	if !strings.Contains(dnevnikSpremi.String(), "unable to open database file (14)") {
		t.Errorf("uzrok greške spremanja nije u dnevniku: %q", dnevnikSpremi.String())
	}

	// 6. Nepostojeća mapa i dalje odbija unos jasnom porukom
	rMapa := zahtjevPostavki(http.MethodPost, "/administracija/izvori", url.Values{
		"naziv": {"his2000"}, "tocnost": {"1"}, "red": {"1"}, "mapa": {filepath.Join(t.TempDir(), "nema-mape")},
	}, kaoAdmin)
	wMapa := httptest.NewRecorder()
	hKvar.SpremiIzvor(wMapa, rMapa)
	if locMapa := lokacija(wMapa); !strings.Contains(locMapa, "nema, ili nije mapa") {
		t.Errorf("nepostojeća mapa: %q", locMapa)
	}

	// 7. Prazan put arhive i zabrana za ne-administratora (ShowIzvori i SpremiIzvor)
	htmlPrazanPut, _ := otvori("")
	if !strings.Contains(htmlPrazanPut, "Nije poznato gdje arhiva stoji.") {
		t.Errorf("prazan put arhive nema očekivanu poruku")
	}
	w403 := httptest.NewRecorder()
	hKvar.ShowIzvori(w403, httptest.NewRequest(http.MethodGet, "/administracija/izvori", nil))
	if w403.Code != http.StatusForbidden {
		t.Errorf("ShowIzvori bez admina: %d", w403.Code)
	}
	w403Post := httptest.NewRecorder()
	hKvar.SpremiIzvor(w403Post, httptest.NewRequest(http.MethodPost, "/administracija/izvori", nil))
	if w403Post.Code != http.StatusForbidden {
		t.Errorf("SpremiIzvor bez admina: %d", w403Post.Code)
	}

	// 8. Neispravni unosi u SpremiIzvor i uspjeh s ponovno spojenim letvama
	for _, polja := range []url.Values{
		{"naziv": {""}, "tocnost": {"1"}, "red": {"1"}},
		{"naziv": {"his2000"}, "tocnost": {"-1"}, "red": {"1"}},
		{"naziv": {"his2000"}, "tocnost": {"1"}, "red": {"0"}},
	} {
		rr := httptest.NewRecorder()
		hKvar.SpremiIzvor(rr, zahtjevPostavki(http.MethodPost, "/administracija/izvori", polja, kaoAdmin))
		if rr.Code != http.StatusSeeOther || !strings.Contains(rr.Header().Get("Location"), "error=") {
			t.Errorf("neispravan unos %v: %d %q", polja, rr.Code, rr.Header().Get("Location"))
		}
	}
	hSpoj := NewIzvoriHandler(nil, nil, func(arhiva.Izvor) ([]string, error) {
		return []string{"primjerovo"}, nil
	}, tmpl)
	wSpoj := httptest.NewRecorder()
	hSpoj.SpremiIzvor(wSpoj, zahtjevPostavki(http.MethodPost, "/administracija/izvori", url.Values{
		"naziv": {"his2000"}, "tocnost": {"1"}, "red": {"1"}, "ukljucen": {"1"},
	}, kaoAdmin))
	if locSpoj := lokacija(wSpoj); !strings.Contains(locSpoj, "ponovno spojena 1 letva: primjerovo") {
		t.Errorf("uspjeh sa spajanjem: %q", locSpoj)
	}
}
