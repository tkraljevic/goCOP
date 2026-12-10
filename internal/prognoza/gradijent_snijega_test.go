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

// Gradijent pomiče prag topljenja točke za razliku srednje visine i visine
// točke; bez gradijenta međusliva ili bez visina prag ostaje.
func TestGradijentZaTocku(t *testing.T) {
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0, Gradijent: map[string]float64{"K": 0.5}}
	for _, s := range []struct {
		ime  string
		t    OborinskaTocka
		prag float64
	}{
		{"viši sliv", OborinskaTocka{Sliv: "K", Visina: 400, SrednjaVisina: 1400}, 5},
		{"niži sliv", OborinskaTocka{Sliv: "K", Visina: 1000, SrednjaVisina: 800}, -1},
		{"drugi međusliv", OborinskaTocka{Sliv: "A", Visina: 400, SrednjaVisina: 1400}, 0},
		{"bez visine", OborinskaTocka{Sliv: "K", SrednjaVisina: 1400}, 0},
		{"bez srednje visine", OborinskaTocka{Sliv: "K", Visina: 400}, 0},
	} {
		if got := p.ZaTocku(s.t).Prag; math.Abs(got-s.prag) > 1e-9 {
			t.Errorf("%s: prag %v, želim %v", s.ime, got, s.prag)
		}
	}
	if p.Prag != 0 {
		t.Error("ZaTocku je promijenio postavke")
	}
}

// Gradijent je od 0 do 1 °C na 100 m i uz međusliv; 0 je isto što i bez
// gradijenta, a postavke bez njega zapisuju se kao i prije.
func TestGradijentProvjeraIJednakost(t *testing.T) {
	osnova := PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0}
	for _, g := range []map[string]float64{{"K": -0.1}, {"K": 1.2}, {"K": math.NaN()}, {"": 0.5}} {
		p := osnova
		p.Gradijent = g
		if err := p.Provjeri(); err == nil || !strings.Contains(err.Error(), "gradijent temperature") {
			t.Errorf("gradijent %v: %v", g, err)
		}
	}
	p := osnova
	p.Gradijent = map[string]float64{"K": 0.65, "L": 1}
	if err := p.Provjeri(); err != nil {
		t.Errorf("ispravan gradijent: %v", err)
	}
	if !osnova.Jednake(PostavkeSnijega{Ukljucen: true, Topljenje: 3, Gradijent: map[string]float64{"K": 0}}) {
		t.Error("gradijent 0 nije isto što i bez gradijenta")
	}
	if osnova.Jednake(p) || p.Jednake(osnova) {
		t.Error("postavke s gradijentom jednake su postavkama bez njega")
	}
	q := p
	q.Gradijent = map[string]float64{"K": 0.65, "L": 0.9}
	if p.Jednake(q) {
		t.Error("različit gradijent na L je jednak")
	}
	if osnova.Jednake(PostavkeSnijega{Ukljucen: true, Topljenje: 4}) {
		t.Error("različito topljenje je jednako")
	}
	b, err := json.Marshal(osnova)
	if err != nil || strings.Contains(string(b), "gradijent") {
		t.Errorf("postavke bez gradijenta zapisane %s, %v", b, err)
	}
	z, err := procitajZapisSnijega(`{"postavke":{"ukljucen":true,"topljenje":3,"prag":0,"gradijent":{"K":0.65}}}`)
	if err != nil || z.Postavke.Gradijent["K"] != 0.65 {
		t.Errorf("zapis s gradijentom pročitan %+v, %v", z, err)
	}
	if _, err := procitajZapisSnijega(`{"postavke":{"ukljucen":true,"topljenje":3,"prag":0,"gradijent":{"K":2}}}`); err == nil {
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
func TestGradijentUZaliziISatima(t *testing.T) {
	const dan = int64(20000)
	uzPostavke(t, PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0, Gradijent: map[string]float64{"K": 0.65}})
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
	for code, want := range map[string]float64{"a": 24, "b": 15} {
		if got, err := z.NaPocetku(code, dan+1); err != nil || got != want {
			t.Errorf("zaliha %s: %v, %v; želim %v", code, got, err, want)
		}
		sezona, err := z.Sezona(code, dan+1)
		if err != nil || sezona[dan] != want {
			t.Errorf("sezona %s: %v, %v; želim %v", code, sezona, err, want)
		}
	}
	// bez visina točka a topi kao i b; promjena točaka briše zapamćeno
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
	want := map[string]DnevniNiz{OborinaKljuc("K"): {-1: 0, 0: 0}, OborinaKljuc("A"): {-1: 0, 0: 9}}
	if !reflect.DeepEqual(zaokruzeno(got), want) {
		t.Errorf("uživo %v, želim %v", got, want)
	}
}
