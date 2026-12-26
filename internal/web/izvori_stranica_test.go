package web

import (
	"database/sql"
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
