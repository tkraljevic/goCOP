package prognoza

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gocop/internal/oborine"
)

// Uz poravnanje zaliha na početku dana je SNOWGRID prethodnog dana; bez
// njega, ili kad SNOWGRID-a za taj dan nema, ostaje zaliha modela.
func TestPoravnajPremaSnowgridu(t *testing.T) {
	sg := map[int64]float64{9: 12, 10: -1}
	uz := PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true}
	for _, s := range []struct {
		p    PostavkeSnijega
		dan  int64
		zeli float64
	}{
		{ZadanePostavkeSnijega, 10, 40}, // bez poravnanja
		{uz, 10, 12},                    // SNOWGRID dana prije
		{uz, 11, 0},                     // SNOWGRID ispod nule
		{uz, 13, 40},                    // SNOWGRID-a za dan prije nema
	} {
		if v := s.p.Poravnaj(40, sg, s.dan); v != s.zeli {
			t.Errorf("dan %d, poravnanje %v: %v, želim %v", s.dan, s.p.PoravnajSnowgrid, v, s.zeli)
		}
	}
	if uz.ZaTocku(OborinskaTocka{Sliv: "K"}).Poravnaj(40, sg, 10) != 12 {
		t.Error("točka je izgubila poravnanje")
	}
}

// Postavke bez poravnanja zapisuju se kao prije; poravnanje se zapisuje,
// čita i mijenja jednakost.
func TestZapisPoravnanja(t *testing.T) {
	if b, err := json.Marshal(ZadanePostavkeSnijega); err != nil || string(b) != `{"ukljucen":true,"topljenje":3,"prag":0}` {
		t.Errorf("bez poravnanja zapisano %s, %v", b, err)
	}
	p := ZadanePostavkeSnijega
	p.PoravnajSnowgrid = true
	b, err := json.Marshal(p)
	if err != nil || string(b) != `{"ukljucen":true,"topljenje":3,"prag":0,"poravnaj_snowgrid":true}` {
		t.Errorf("s poravnanjem zapisano %s, %v", b, err)
	}
	z, err := procitajZapisSnijega(`{"postavke":` + string(b) + `}`)
	if err != nil || !z.Postavke.Jednake(p) || z.Postavke.Jednake(ZadanePostavkeSnijega) {
		t.Errorf("pročitano %+v, %v", z.Postavke, err)
	}
}

// U učenju točka sa SNOWGRID-om kreće od njegova snijega, a točka bez
// njega ide kako je vodi model.
func TestDnevneOborineSPoravnanjem(t *testing.T) {
	arhiva, _ := arhivaUDatoteci(t)
	ob := []float64{10, 0, 0}
	te := []float64{-5, 2, 2}
	for _, tocka := range []string{"a", "b"} {
		upisiDnevne(t, arhiva, tocka, "oborina", 3, func(d int64) float64 { return ob[d] })
		upisiDnevne(t, arhiva, tocka, "snijeg", 3, func(d int64) float64 { return ob[d] })
		upisiDnevne(t, arhiva, tocka, "temperatura-zraka", 3, func(d int64) float64 { return te[d] })
	}
	// SNOWGRID je na dan 0 izmjerio samo 2 mm
	upisiDnevne(t, arhiva, oborine.LetvaSnijega("a"), oborine.VelicinaSnijega, 1, func(int64) float64 { return 2 })
	tocke := []OborinskaTocka{{Code: "a", Sliv: "A", Tezina: 1}, {Code: "b", Sliv: "B", Tezina: 1}}
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true}
	got, err := dnevneOborine(arhiva, tocke, p)
	if err != nil {
		t.Fatal(err)
	}
	// a: zaliha 10 → 2 (SNOWGRID), dan 1 otopi 2; b: otopi 6 pa 4
	want := map[string]DnevniNiz{OborinaKljuc("A"): {0: 0, 1: 2, 2: 0}, OborinaKljuc("B"): {0: 0, 1: 6, 2: 4}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("s poravnanjem %v, želim %v", got, want)
	}
	p.PoravnajSnowgrid = false
	if got, err := dnevneOborine(arhiva, tocke, p); err != nil || !reflect.DeepEqual(got[OborinaKljuc("A")], want[OborinaKljuc("B")]) {
		t.Errorf("bez poravnanja %v, %v", got, err)
	}
}

// Zaliha za živi rad uzima SNOWGRID iz NaTlu (arhiva i baza oborina), a bez
// njega iz arhive.
func TestZalihaSnijegaSPoravnanjem(t *testing.T) {
	postaviSnijeg(t, PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true})
	arhiva, _ := arhivaUDatoteci(t)
	ob := []float64{10, 0, 0}
	te := []float64{-5, 2, -1}
	for _, v := range []struct {
		velicina string
		niz      []float64
	}{{"oborina", ob}, {"snijeg", ob}, {"temperatura-zraka", te}} {
		upisiDnevne(t, arhiva, "a", v.velicina, 3, func(d int64) float64 { return v.niz[d] })
	}
	// bez SNOWGRID-a kao bez poravnanja: 10, 4, 4
	if v, err := (&ZalihaSnijega{Arhiva: arhiva}).NaPocetku("a", 3); err != nil || v != 4 {
		t.Errorf("bez SNOWGRID-a zaliha %v, %v; želim 4", v, err)
	}
	var trazeno [2]int64
	z := &ZalihaSnijega{Arhiva: arhiva, NaTlu: func(tocka string, od, do int64) (map[int64]float64, error) {
		trazeno = [2]int64{od, do}
		return map[int64]float64{1: 1}, nil
	}}
	if v, err := z.NaPocetku("a", 3); err != nil || v != 1 {
		t.Errorf("uz SNOWGRID zaliha %v, %v; želim 1", v, err)
	}
	if trazeno[1] != 3 {
		t.Errorf("SNOWGRID tražen za %v", trazeno)
	}
	if sg, err := z.SnijegNaTlu("a", 0, 3); err != nil || sg[1] != 1 {
		t.Errorf("SnijegNaTlu %v, %v", sg, err)
	}
}

// Uživo i prozor zadnjih dana prati SNOWGRID gdje ga ima, kao učenje.
func TestOborineOkoSadaSPoravnanjem(t *testing.T) {
	postaviSnijeg(t, PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true})
	const dan = int64(20000)
	const sada = dan*24 + 23
	iz := &OborinskiIzvor{
		Tocke: []OborinskaTocka{{Code: "a", Sliv: "S", Tezina: 1}},
		Satne: func(od, do int64) (map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{"a": spoji(satiDana(dan-1, 1), satiDana(dan, 0), satiDana(dan+1, 0.5))}, nil
		},
		Snijeg: func(od, do int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{"a": spoji(satiDana(dan-1, 1), satiDana(dan, 0), satiDana(dan+1, 0))},
				map[string]map[int64]float64{"a": spoji(satiDana(dan-1, -5), satiDana(dan, 3), satiDana(dan+1, 10))}, nil
		},
		ZalihaSnijega: func(string, int64) (float64, error) { return 2, nil },
		// SNOWGRID na dan -1 vidi samo 5 mm, a za dan 0 još ga nema
		SnijegNaTlu: func(string, int64, int64) (map[int64]float64, error) { return map[int64]float64{dan - 1: 5}, nil },
	}
	got, err := OborineOkoSada(iz, sada, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	// dan 0 kreće od 5 i otopi 5; dan +1 nema snijega, samo 12 mm kiše
	if want := (map[string]DnevniNiz{OborinaKljuc("S"): {-1: 0, 0: 5, 1: 12}}); !reflect.DeepEqual(zaokruzeno(got), want) {
		t.Errorf("s poravnanjem %v, želim %v", got, want)
	}
}

// SNOWGRID koji se ne da pročitati je greška u učenju i u zalihi, a uživo
// oborina tada ide bez modela snijega, kao i kad snijega nema.
func TestPoravnanjeSGreskomSnowgrida(t *testing.T) {
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true}
	postaviSnijeg(t, p)
	arhiva, _ := arhivaUDatoteci(t)
	for _, v := range []string{"oborina", "snijeg", "temperatura-zraka"} {
		upisiDnevne(t, arhiva, "a", v, 3, func(int64) float64 { return 1 })
	}
	upisiDnevne(t, arhiva, oborine.LetvaSnijega("a"), oborine.VelicinaSnijega, 3, func(int64) float64 { return 1 })
	zamijeniStupac(t, arhiva, "spoj", "vrijednost", pucaNa("velicina = '"+oborine.VelicinaSnijega+"'", "vrijednost"), "letva", "vrijeme")
	if got, err := dnevneOborine(arhiva, []OborinskaTocka{{Code: "a", Sliv: "A", Tezina: 1}}, p); err == nil {
		t.Errorf("učenje bez greške: %v", got)
	}

	kvar := errors.New("SNOWGRID se ne da pročitati")
	z := &ZalihaSnijega{NaTlu: func(string, int64, int64) (map[int64]float64, error) { return nil, kvar }}
	if _, err := z.NaPocetku("a", 3); !errors.Is(err, kvar) {
		t.Errorf("zaliha: %v", err)
	}

	const dan = int64(20000)
	iz := &OborinskiIzvor{
		Tocke: []OborinskaTocka{{Code: "a", Sliv: "S", Tezina: 1}},
		Satne: func(od, do int64) (map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{"a": spoji(satiDana(dan-1, 1), satiDana(dan, 1))}, nil
		},
		Snijeg: func(od, do int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{}, map[string]map[int64]float64{}, nil
		},
		SnijegNaTlu: func(string, int64, int64) (map[int64]float64, error) { return nil, kvar },
	}
	got, err := OborineOkoSada(iz, dan*24+23, 1, 0)
	bez, errBez := OborineOkoSada(iz.BezSnijega(), dan*24+23, 1, 0)
	if err != nil || errBez != nil || !reflect.DeepEqual(got, bez) {
		t.Errorf("uživo %v, %v; želim bez snijega %v, %v", got, err, bez, errBez)
	}
}
