package prognoza

import (
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// uzPostavke postavi postavke s kojima prognoza računa do kraja testa.
func uzPostavke(t *testing.T, p PostavkeSnijega) {
	t.Helper()
	stare := postavkeSnijega.Load()
	postavkeSnijega.Store(&p)
	t.Cleanup(func() { postavkeSnijega.Store(stare) })
}

func vrijednostSliva(v float64) *float64 { return &v }

// Točka dobiva postavke svog međusliva: prag i brzinu topljenja kad su
// upisani, a gradijent zatim pomakne prag za razliku srednje visine i visine
// točke. Drugi međusliv i točka bez visina ne dobivaju pomak.
func TestZaTockuPoSlivu(t *testing.T) {
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0, PoSlivu: map[string]PostavkeSliva{
		"K": {Prag: vrijednostSliva(1), Gradijent: vrijednostSliva(0.5)}, "A": {Topljenje: vrijednostSliva(4)}}}
	for _, s := range []struct {
		ime             string
		t               OborinskaTocka
		prag, topljenje float64
	}{
		{"viši sliv", OborinskaTocka{Sliv: "K", Visina: 400, SrednjaVisina: 1400}, 6, 3},
		{"niži sliv", OborinskaTocka{Sliv: "K", Visina: 1000, SrednjaVisina: 800}, 0, 3},
		{"bez visine", OborinskaTocka{Sliv: "K", SrednjaVisina: 1400}, 1, 3},
		{"bez srednje visine", OborinskaTocka{Sliv: "K", Visina: 400}, 1, 3},
		{"samo brzina", OborinskaTocka{Sliv: "A", Visina: 400, SrednjaVisina: 1400}, 0, 4},
		{"bez postavki međusliva", OborinskaTocka{Sliv: "H", Visina: 400, SrednjaVisina: 1400}, 0, 3},
	} {
		got := p.ZaTocku(s.t)
		if math.Abs(got.Prag-s.prag) > 1e-9 || got.Topljenje != s.topljenje || got.PoSlivu != nil {
			t.Errorf("%s: prag %v, topljenje %v, po međuslivu %v; želim %v, %v", s.ime, got.Prag, got.Topljenje, got.PoSlivu, s.prag, s.topljenje)
		}
	}
	if p.Prag != 0 || *p.PoSlivu["K"].Prag != 1 {
		t.Error("ZaTocku je promijenio postavke")
	}
}

// Svako polje međusliva ima svoje granice i treba oznaku međusliva.
func TestProvjeraPoSlivu(t *testing.T) {
	osnova := PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0}
	for _, s := range []struct {
		sliv   string
		p      PostavkeSliva
		greska string
	}{
		{"K", PostavkeSliva{Gradijent: vrijednostSliva(-0.1)}, "gradijent temperature za K mora biti od 0 do 1 °C na 100 m"},
		{"K", PostavkeSliva{Gradijent: vrijednostSliva(1.2)}, "gradijent temperature za K"},
		{"K", PostavkeSliva{Gradijent: vrijednostSliva(math.NaN())}, "gradijent temperature za K"},
		{"A", PostavkeSliva{Prag: vrijednostSliva(3.5)}, "temperatura topljenja za A mora biti od −2 do 3 °C"},
		{"A", PostavkeSliva{Topljenje: vrijednostSliva(0.5)}, "brzina topljenja za A mora biti od 1 do 8 mm vode po °C na dan"},
		{"", PostavkeSliva{Prag: vrijednostSliva(1)}, "oznaku međusliva"},
	} {
		p := osnova
		p.PoSlivu = map[string]PostavkeSliva{s.sliv: s.p}
		if err := p.Provjeri(); err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s %+v: %v, želim %q", s.sliv, s.p, err, s.greska)
		}
	}
	p := osnova
	p.PoSlivu = map[string]PostavkeSliva{"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}, "L": {Gradijent: vrijednostSliva(1)}, "A": {Topljenje: vrijednostSliva(8)}}
	if err := p.Provjeri(); err != nil {
		t.Errorf("ispravne postavke: %v", err)
	}
}

// Usporedba gleda vrijednost s kojom međusliv računa: gradijent 0 i prag
// jednak zajedničkom isto su što i prazno polje.
func TestJednakePoSlivu(t *testing.T) {
	osnova := PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0}
	isto := osnova
	isto.PoSlivu = map[string]PostavkeSliva{"K": {Gradijent: vrijednostSliva(0), Prag: vrijednostSliva(0)}, "L": {}}
	if !osnova.Jednake(isto) || !isto.Jednake(osnova) {
		t.Error("prazna polja po međuslivu nisu jednaka postavkama bez njih")
	}
	p := osnova
	p.PoSlivu = map[string]PostavkeSliva{"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}}
	if osnova.Jednake(p) || p.Jednake(osnova) {
		t.Error("postavke po međuslivu jednake su postavkama bez njih")
	}
	for _, q := range []PostavkeSliva{{Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.65)}, {Prag: vrijednostSliva(1.5), Gradijent: vrijednostSliva(0.8)},
		{Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8), Topljenje: vrijednostSliva(4)}} {
		r := osnova
		r.PoSlivu = map[string]PostavkeSliva{"K": q}
		if p.Jednake(r) {
			t.Errorf("različito na K jednako: %+v", q)
		}
	}
	if osnova.Jednake(PostavkeSnijega{Ukljucen: true, Topljenje: 4}) {
		t.Error("različito topljenje je jednako")
	}
}

// Postavke bez ičega po međuslivu zapisuju se bajt za bajt kao u 0.0.83, a
// zapis s postavkama po međuslivu čita se natrag i provjerava.
func TestZapisPoSlivu(t *testing.T) {
	for _, p := range []PostavkeSnijega{ZadanePostavkeSnijega, {Ukljucen: true, Topljenje: 3, PoSlivu: map[string]PostavkeSliva{}}} {
		if b, err := json.Marshal(p); err != nil || string(b) != `{"ukljucen":true,"topljenje":3,"prag":0}` {
			t.Errorf("postavke bez međuslivova zapisane %s, %v", b, err)
		}
	}
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoSlivu: map[string]PostavkeSliva{"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}}}
	b, err := json.Marshal(p)
	if err != nil || string(b) != `{"ukljucen":true,"topljenje":3,"prag":0,"po_slivu":{"K":{"prag":2,"gradijent":0.8}}}` {
		t.Errorf("postavke po međuslivu zapisane %s, %v", b, err)
	}
	z, err := procitajZapisSnijega(`{"postavke":` + string(b) + `}`)
	if err != nil || !z.Postavke.Jednake(p) {
		t.Errorf("zapis po međuslivu pročitan %+v, %v", z, err)
	}
	if _, err := procitajZapisSnijega(`{"postavke":{"ukljucen":true,"topljenje":3,"prag":0,"po_slivu":{"K":{"gradijent":2}}}}`); err == nil {
		t.Error("zapis s gradijentom izvan granica je prošao")
	}
}

// Oborinske točke dobiju visinu i srednju visinu iz registra; registar bez
// tih stupaca ih ostavlja na nuli.
func TestOborinskeTockeVisine(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE kisomjeri (code TEXT PRIMARY KEY, sliv TEXT NOT NULL DEFAULT '', tezina REAL,
		aktivan INTEGER NOT NULL DEFAULT 1, vrsta TEXT NOT NULL DEFAULT 'izvedeni', visina REAL, srednja_visina REAL);
		INSERT INTO kisomjeri (code, sliv, tezina, visina, srednja_visina) VALUES ('k-1', 'K', 1, 600, 1300), ('k-2', 'K', 1, NULL, NULL)`); err != nil {
		t.Fatal(err)
	}
	tocke, err := OborinskeTocke(db)
	if err != nil {
		t.Fatal(err)
	}
	visine := map[string][2]float64{}
	for _, x := range tocke {
		visine[x.Code] = [2]float64{x.Visina, x.SrednjaVisina}
	}
	if want := map[string][2]float64{"k-1": {600, 1300}, "k-2": {0, 0}}; !reflect.DeepEqual(visine, want) {
		t.Errorf("visine %v, želim %v", visine, want)
	}
	stari := registarKisomjera(t)
	if _, err := stari.Exec(`INSERT INTO kisomjeri (code, sliv, tezina) VALUES ('k-1', 'K', 1)`); err != nil {
		t.Fatal(err)
	}
	if tocke, err := OborinskeTocke(stari); err != nil || len(tocke) != 1 || tocke[0].Visina != 0 {
		t.Errorf("registar bez visina: %+v, %v", tocke, err)
	}
	if _, err := stari.Exec(`DROP TABLE kisomjeri; CREATE TABLE kisomjeri (code TEXT, sliv TEXT, tezina REAL, aktivan INTEGER,
		vrsta TEXT, visina TEXT, srednja_visina REAL); INSERT INTO kisomjeri VALUES ('k-1', 'K', 1, 1, 'izvedeni', 'visoko', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := OborinskeTocke(stari); err == nil {
		t.Error("nečitljiva visina nije greška")
	}
	if _, err := stari.Exec(`DROP TABLE kisomjeri`); err != nil {
		t.Fatal(err)
	}
	if err := dopuniVisine(stari, tocke); err == nil {
		t.Error("registar bez tablice kišomjera nije greška")
	}
}

// Uživo i u zalihi točka međusliva s gradijentom topi kao na srednjoj visini:
// na 3 °C uz prag pomaknut za 6,5 °C snijeg ostaje, a drugdje se topi.
// Prag međusliva vrijedi i za točku bez visina.
func TestGradijentUZaliziISatima(t *testing.T) {
	const dan = int64(20000)
	uzPostavke(t, PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0, PoSlivu: map[string]PostavkeSliva{"K": {Gradijent: vrijednostSliva(0.65)}, "A": {Prag: vrijednostSliva(1)}}})
	tocke := []OborinskaTocka{{Code: "a", Sliv: "K", Tezina: 1, Visina: 500, SrednjaVisina: 1500},
		{Code: "b", Sliv: "A", Tezina: 1, Visina: 500, SrednjaVisina: 1500}}
	ob := spoji(satiDana(dan-1, 1), satiDana(dan, 0))
	sn := spoji(satiDana(dan-1, 1), satiDana(dan, 0))
	te := spoji(satiDana(dan-1, -4), satiDana(dan, 3))
	satne := func(od, do int64) (map[string]map[int64]float64, error) {
		return map[string]map[int64]float64{"a": ob, "b": ob}, nil
	}
	snijeg := func(od, do int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
		return map[string]map[int64]float64{"a": sn, "b": sn}, map[string]map[int64]float64{"a": te, "b": te}, nil
	}
	z := &ZalihaSnijega{Satne: satne, Snijeg: snijeg}
	z.PostaviTocke(tocke)
	for code, want := range map[string]float64{"a": 24, "b": 18} {
		if got, err := z.NaPocetku(code, dan+1); err != nil || got != want {
			t.Errorf("zaliha %s: %v, %v; želim %v", code, got, err, want)
		}
		sezona, err := z.Sezona(code, dan+1)
		if err != nil || sezona[dan] != want {
			t.Errorf("sezona %s: %v, %v; želim %v", code, sezona, err, want)
		}
	}
	// bez visina točka a topi sa zajedničkim pragom; promjena točaka briše zapamćeno
	z.PostaviTocke([]OborinskaTocka{{Code: "a", Sliv: "K"}, {Code: "b", Sliv: "A"}})
	if got, err := z.NaPocetku("a", dan+1); err != nil || got != 15 {
		t.Errorf("zaliha a bez visina: %v, %v; želim 15", got, err)
	}
	iz := &OborinskiIzvor{Tocke: tocke, Satne: satne, Snijeg: snijeg,
		ZalihaSnijega: func(string, int64) (float64, error) { return 24, nil }}
	got, err := OborineOkoSada(iz, dan*24+23, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]DnevniNiz{OborinaKljuc("K"): {-1: 0, 0: 0}, OborinaKljuc("A"): {-1: 0, 0: 6}}
	if !reflect.DeepEqual(zaokruzeno(got), want) {
		t.Errorf("uživo %v, želim %v", got, want)
	}
}

// Polje se upisuje i briše kroz popis: gradijent 0 se ne pamti, prag 0 se
// pamti, a međusliv bez ijednog polja je prazan. Prazno polje računa sa
// zajedničkom vrijednošću.
func TestPoljaSlivaUpisIZajednicka(t *testing.T) {
	polje := map[string]PoljeSliva{}
	for _, f := range PoljaSliva {
		polje[f.Kljuc] = f
	}
	var s PostavkeSliva
	if !s.Prazne() {
		t.Error("nove postavke međusliva nisu prazne")
	}
	polje["gradijent"].Postavi(&s, 0)
	if !s.Prazne() {
		t.Error("gradijent 0 se zapamtio")
	}
	polje["prag"].Postavi(&s, 0)
	if v, ima := polje["prag"].Uzmi(s); !ima || v != 0 || s.Prazne() {
		t.Errorf("prag 0: %v, %v", v, ima)
	}
	polje["gradijent"].Postavi(&s, 0.8)
	polje["gradijent"].Postavi(&s, 0)
	if _, ima := polje["gradijent"].Uzmi(s); ima {
		t.Error("gradijent 0 nije obrisao upisani gradijent")
	}
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3.5, Prag: -1, PoSlivu: map[string]PostavkeSliva{"K": s}}
	for kljuc, want := range map[string]float64{"prag": -1, "topljenje": 3.5, "gradijent": 0} {
		if got := polje[kljuc].Zajednicka(p); got != want {
			t.Errorf("zajednička %s: %v, želim %v", kljuc, got, want)
		}
	}
	if got := polje["prag"].ZaSliv(p, "K"); got != 0 {
		t.Errorf("prag K: %v, želim 0", got)
	}
	if got := polje["prag"].ZaSliv(p, "L"); got != -1 {
		t.Errorf("prag L: %v, želim −1", got)
	}
}
