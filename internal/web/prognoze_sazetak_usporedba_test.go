package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/prognoza"
	"gocop/internal/xlsxw"
)

// Sažetak uz mađarsku ima i usporedbu sa srpskom prognozom na srpskim
// letvama. Srpska seže četiri dana, pa drugi stupac je zadnji dan koji ima
// obje. Letva bez srpske prognoze ne ulazi, a bez ijedne tablice nema.
// Brojevi su izmišljeni.
func TestUsporedbaSaSrpskomPrognozom(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	dani := func(nase []float64, rs map[int]float64) []CelijaDana {
		naslovi := []string{"pet 25.9.", "sub 26.9.", "ned 27.9.", "pon 28.9.", "uto 29.9.", "sri 30.9."}
		var out []CelijaDana
		for i, n := range nase {
			d := CelijaDana{CmV: v(n), Naslov: naslovi[i]}
			if r, ima := rs[i]; ima {
				d.Tude = []TudaCelija{{Oznaka: "RS", CmV: r}}
			}
			out = append(out, d)
		}
		return out
	}
	data := PrognozePageData{Tablice: []TablicaPrognoza{{Naslov: "Dunav", Letve: []LetvaPrognoze{
		{Kod: "batina", Naziv: "Batina", Dani: dani([]float64{100, 101, 102, 103, 104, 105}, nil)},
		{Kod: "gornje-selo", Naziv: "Gornje Selo (Srbija)", Dani: dani([]float64{200, 201, 202, 203, 204, 205}, map[int]float64{2: 199, 3: 215})},
		{Kod: "donje-selo", Naziv: "Donje Selo (Srbija)", Dani: dani([]float64{300, 301, 302, 303, 304, 305}, nil)},
	}}}}
	rs := srpskeZaUsporedbu(data)
	if len(rs) != 2 || rs[0].Ime != "Gornje Selo" {
		t.Fatalf("srpske letve %+v: trebaju Gornje i Donje Selo", rs)
	}
	if z := zadnjiTude(rs, 5); z != 3 {
		t.Errorf("zadnji dan s objema prognozama %d, treba 3", z)
	}

	k := &xlsxw.Knjiga{}
	l := k.NoviList("Sažetak")
	var naslovi, odlomci []string
	naslov := func(s string) { naslovi = append(naslovi, s); l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
	odlomak := func(s string, stil int) { odlomci = append(odlomci, s); l.Dodaj(xlsxw.T(s, stil)) }
	dodajUsporedbu(l, naslov, odlomak, "RS", "Usporedba sa srpskom prognozom (hidmet.gov.rs)", "RS je srpska prognoza.", rs, zadnjiTude(rs, 5), 0)
	txt := tekstKnjige(t, k)
	for _, want := range []string{">Gornje Selo<", "Za 3 dana (27. 9.)", "Za 4 dana (28. 9.)", ">202<", ">199<", ">203<", ">215<", ">RS<", ">razlika<"} {
		if !strings.Contains(txt, want) {
			t.Errorf("u usporedbi nema %q", want)
		}
	}
	if strings.Contains(txt, "Donje Selo") || len(naslovi) != 1 || len(odlomci) != 1 {
		t.Errorf("Donje Selo nema srpske prognoze, a tablica je jedna: naslovi %v", naslovi)
	}

	// Bez srpskih letvi s prognozom tablice nema.
	prazna := &xlsxw.Knjiga{}
	l = prazna.NoviList("Sažetak")
	naslovi = nil
	dodajUsporedbu(l, naslov, odlomak, "RS", "x", "y", rs[1:], zadnjiTude(rs[1:], 5), 0)
	dodajUsporedbu(l, naslov, odlomak, "RS", "x", "y", rs, 1, 0)
	if len(naslovi) != 0 {
		t.Errorf("tablica bez ijedne srpske vrijednosti: %v", naslovi)
	}
}

// Srpska prognoza preračunava se na naše postaje prvim putom pričuvnog
// izračuna kojemu su svi ulazi srpske letve; put preko mađarske letve se
// preskače, a postaja bez srpskog puta ne ulazi. Brojevi su izmišljeni.
func TestPreracunSrpskeNaNase(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	pocetak := time.Date(2026, 9, 25, 5, 0, 0, 0, time.UTC) // 7 h po našem
	var ciljevi []int64
	dani := []time.Time{pocetak.Add(-24 * time.Hour)}
	for d := 0; d < 6; d++ {
		t := pocetak.AddDate(0, 0, d)
		ciljevi = append(ciljevi, t.Unix()/3600)
		dani = append(dani, t)
	}
	p := prognoza.PricuvniPodaci{Dani: dani,
		Veze: map[string][]prognoza.PricuvnaVeza{
			"batina": {{Izvori: []string{"bezdan"}, Koef: []float64{20, 1}, Pomak: -2}, {Izvori: []string{"mohacs"}, Koef: []float64{0, 1}}},
			"aljmas": {{Izvori: []string{"mohacs"}, Koef: []float64{5, 1}}, {Izvori: []string{"apatin", "bogojevo"}, Koef: []float64{3, 0.5, 0.5}}},
			"ilok":   {{Izvori: []string{"backa-palanka"}, Greska: "premalo dana"}},
		},
		Ulazi: map[string][prognoza.PricuvniDana + 1]*float64{
			"bezdan":   {nil, v(-60), v(-58), v(-55), v(-50), nil, nil},
			"apatin":   {nil, v(10), v(12), nil, nil, nil, nil},
			"bogojevo": {nil, v(20), v(22), v(24), nil, nil, nil},
			"mohacs":   {nil, v(1), v(2), v(3), v(4), v(5), v(6)},
		}}
	nase := []postajaSazetka{
		{Kod: "batina", Ime: "Batina", Dani: []*float64{v(-40), v(-38)}},
		{Kod: "aljmas", Ime: "Aljmaš", Dani: []*float64{v(10)}},
		{Kod: "ilok", Ime: "Ilok", Dani: []*float64{v(5)}},
		{Kod: "vukovar", Ime: "Vukovar"},
	}
	out := preracunSrpske(p, ciljevi, nase)
	if len(out) != 2 {
		t.Fatalf("preračun %+v: trebaju Batina i Aljmaš", out)
	}
	if out[0].Ime != "Batina" {
		t.Errorf("ime %q", out[0].Ime)
	}
	if got := out[0].Tuda; got[0] == nil || *got[0] != -42 || *got[3] != -32 || got[4] != nil {
		t.Errorf("Batina iz Bezdana: %v", got)
	}
	if got := out[1].Tuda; out[1].Ime != "Aljmaš" || got[0] == nil || *got[0] != 18 || got[2] != nil {
		t.Errorf("Aljmaš iz Apatina i Bogojeva: %q %v", out[1].Ime, got)
	}
}

// Sažetak uzima srpski preračun iz pričuvnog izračuna kad ga poslužitelj ima;
// bez njega ili kad izračun ne radi preračuna nema. Kratak niz dana daje nil.
func TestSrpskaNaNaseIzPricuvnog(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	izdano := time.Date(2026, 9, 24, 18, 0, 0, 0, time.UTC)
	_, ciljevi := daniPregleda(izdano)
	dani := []time.Time{time.Unix(ciljevi[0]*3600, 0).Add(-24 * time.Hour)}
	for _, c := range ciljevi {
		dani = append(dani, time.Unix(c*3600, 0))
	}
	data := PrognozePageData{IzdanoSat: izdano.Unix() / 3600}
	nase := []postajaSazetka{{Kod: "batina", Ime: "Batina", Dani: []*float64{v(1)}}}
	h := &PrognozeHandler{}
	if out := h.srpskaNaNase(context.Background(), data, nase); out != nil {
		t.Errorf("bez pričuvnog izračuna: %+v", out)
	}
	h.pricuvno = func(context.Context) (prognoza.PricuvniPodaci, bool) { return prognoza.PricuvniPodaci{}, false }
	if out := h.srpskaNaNase(context.Background(), data, nase); out != nil {
		t.Errorf("izračun ne radi: %+v", out)
	}
	h.pricuvno = func(context.Context) (prognoza.PricuvniPodaci, bool) {
		return prognoza.PricuvniPodaci{Dani: dani,
			Veze:  map[string][]prognoza.PricuvnaVeza{"batina": {{Izvori: []string{"bezdan"}, Koef: []float64{20, 1}}}},
			Ulazi: map[string][prognoza.PricuvniDana + 1]*float64{"bezdan": {nil, v(-60)}}}, true
	}
	out := h.srpskaNaNase(context.Background(), data, nase)
	if len(out) != 1 || out[0].Tuda[0] == nil || *out[0].Tuda[0] != -40 {
		t.Errorf("Batina iz Bezdana: %+v", out)
	}
	if out[0].u(out[0].Nasa, 3) != nil || out[0].u(out[0].Nasa, 0) == nil {
		t.Error("dan izvan niza mora biti nil, a prvi dan vrijednost")
	}
}

// Kad tuđa prognoza seže jedan ili dva dana tablice usporedbe nema; kad seže
// tri dana piše se samo treći dan (četiri stupca i dva spojena zaglavlja),
// bez ponavljanja istog dana; za četiri dana idu 3. i 4. dan, a mađarska
// prognoza od 5 ili 6 dana ostaje nepromijenjena. Brojevi i imena su izmišljeni.
func TestUsporedbaBezPonavljanjaDana(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	nasloviDana := []string{"pet 25. 9.", "sub 26. 9.", "ned 27. 9.", "pon 28. 9.", "uto 29. 9.", "sri 30. 9."}
	nase := []*float64{v(200), v(201), v(202), v(203), v(204), v(205)}
	tudaDo := func(dana int) []*float64 {
		out := make([]*float64, 6)
		for i := 0; i < dana; i++ {
			out[i] = v(float64(197 + i))
		}
		return out
	}

	// 1 i 2 dana: tablice nema.
	for _, dana := range []int{1, 2} {
		rs := []usporedbaPostaje{{Ime: "Izmišljeno Polje", Nasa: nase, Tuda: tudaDo(dana), Naslovi: nasloviDana}}
		z := zadnjiTude(rs, 5)
		if z != dana-1 {
			t.Fatalf("%d dana: zadnjiTude=%d, želim %d", dana, z, dana-1)
		}
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Sažetak")
		var naslovi []string
		naslov := func(s string) { naslovi = append(naslovi, s); l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
		odlomak := func(s string, stil int) { l.Dodaj(xlsxw.T(s, stil)) }
		dodajUsporedbu(l, naslov, odlomak, "RS", "Usporedba sa srpskom prognozom", "napomena", rs, z, 0)
		if len(naslovi) != 0 || len(l.Redci) != 0 {
			t.Errorf("%d dana: ne smije biti tablice, dobio naslove=%v redaka=%d", dana, naslovi, len(l.Redci))
		}
	}

	// 3 dana: jedan stupac dana (Za 3 dana), 4 stupca ukupno, 2 spojena zaglavlja.
	t.Run("tri dana", func(t *testing.T) {
		rs := []usporedbaPostaje{{Ime: "Izmišljeno Polje", Nasa: nase, Tuda: tudaDo(3), Naslovi: nasloviDana}}
		z := zadnjiTude(rs, 5)
		if z != 2 {
			t.Fatalf("3 dana: zadnjiTude=%d, želim 2", z)
		}
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Sažetak")
		naslov := func(s string) { l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
		odlomak := func(s string, stil int) { l.Dodaj(xlsxw.T(s, stil)) }
		dodajUsporedbu(l, naslov, odlomak, "RS", "Usporedba sa srpskom prognozom", "napomena", rs, z, 0)
		txt := tekstKnjige(t, k)
		if got := strings.Count(txt, "Za 3 dana (27. 9.)"); got != 1 {
			t.Errorf("Za 3 dana (27. 9.) javlja se %d puta, smije samo jednom", got)
		}
		// Redci: 0=naslov, 1=zaglavlje1, 2=zaglavlje2, 3=postaja, 4=napomena
		if len(l.Redci) != 5 {
			t.Fatalf("redaka=%d, želim 5", len(l.Redci))
		}
		for _, r := range []int{1, 2, 3} {
			if len(l.Redci[r]) != 4 {
				t.Errorf("redak %d ima %d stupaca, želim 4", r, len(l.Redci[r]))
			}
		}
		for _, want := range []string{`ref="A2:A3"`, `ref="B2:D2"`, ">202<", ">199<"} {
			if !strings.Contains(txt, want) {
				t.Errorf("nedostaje %q u Excelu", want)
			}
		}
		if strings.Contains(txt, `ref="E2:G2"`) {
			t.Errorf("ne smije biti drugog spojenog zaglavlja E2:G2")
		}
	})

	// 4 dana: dva različita dana (Za 3 dana i Za 4 dana), 7 stupaca, 3 spojena zaglavlja.
	// Druga postaja ima tuđu prognozu samo za 3. dan, pa za 4. dan piše crtica.
	t.Run("cetiri dana", func(t *testing.T) {
		rs := []usporedbaPostaje{
			{Ime: "Izmišljeno Polje", Nasa: nase, Tuda: tudaDo(4), Naslovi: nasloviDana},
			{Ime: "Izmišljeni Sprud", Nasa: nase, Tuda: tudaDo(3), Naslovi: nasloviDana},
		}
		z := zadnjiTude(rs, 5)
		if z != 3 {
			t.Fatalf("4 dana: zadnjiTude=%d, želim 3", z)
		}
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Sažetak")
		naslov := func(s string) { l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
		odlomak := func(s string, stil int) { l.Dodaj(xlsxw.T(s, stil)) }
		dodajUsporedbu(l, naslov, odlomak, "RS", "Usporedba sa srpskom prognozom", "napomena", rs, z, 0)
		txt := tekstKnjige(t, k)
		if strings.Count(txt, "Za 3 dana (27. 9.)") != 1 || strings.Count(txt, "Za 4 dana (28. 9.)") != 1 {
			t.Errorf("trebaju po jednom Za 3 dana i Za 4 dana")
		}
		for _, r := range []int{1, 2, 3, 4} {
			if len(l.Redci[r]) != 7 {
				t.Errorf("redak %d ima %d stupaca, želim 7", r, len(l.Redci[r]))
			}
		}
		for _, want := range []string{`ref="A2:A3"`, `ref="B2:D2"`, `ref="E2:G2"`, ">202<", ">199<", ">203<", ">200<", ">Izmišljeni Sprud<", ">—<"} {
			if !strings.Contains(txt, want) {
				t.Errorf("nedostaje %q u Excelu", want)
			}
		}
	})

	// Kad nijedna postaja nema tuđu prognozu u traženim danima (npr. HU bez vrijednosti), tablice nema.
	t.Run("bez tude u trazenim danima", func(t *testing.T) {
		hu := []usporedbaPostaje{{Ime: "Izmišljena Skela", Nasa: nase, Tuda: make([]*float64, 6), Naslovi: nasloviDana}}
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Sažetak")
		var naslovi []string
		naslov := func(s string) { naslovi = append(naslovi, s); l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
		odlomak := func(s string, stil int) { l.Dodaj(xlsxw.T(s, stil)) }
		dodajUsporedbu(l, naslov, odlomak, "HU", "Usporedba s mađarskom prognozom", "napomena", hu, 4, 0)
		if len(naslovi) != 0 || len(l.Redci) != 0 {
			t.Errorf("bez tuđe vrijednosti ne smije biti tablice: naslovi=%v", naslovi)
		}
	})

	// Mađarska prognoza (5 i 6 dana) ostaje nepromijenjena: 3. dan i zadnji dan, 7 stupaca, 3 spojena zaglavlja.
	for _, sc := range []struct {
		zadnji int
		oznaka string
		huZad  string
	}{
		{4, "Za 5 dana (29. 9.)", ">201<"},
		{5, "Za 6 dana (30. 9.)", ">202<"},
	} {
		hu := []usporedbaPostaje{{Ime: "Izmišljena Skela", Nasa: nase, Tuda: tudaDo(6), Naslovi: nasloviDana}}
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Sažetak")
		naslov := func(s string) { l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov)) }
		odlomak := func(s string, stil int) { l.Dodaj(xlsxw.T(s, stil)) }
		dodajUsporedbu(l, naslov, odlomak, "HU", "Usporedba s mađarskom prognozom", "napomena", hu, sc.zadnji, 0)
		txt := tekstKnjige(t, k)
		if strings.Count(txt, "Za 3 dana (27. 9.)") != 1 || strings.Count(txt, sc.oznaka) != 1 {
			t.Errorf("HU zadnji=%d: trebaju Za 3 dana i %s", sc.zadnji, sc.oznaka)
		}
		for _, r := range []int{1, 2, 3} {
			if len(l.Redci[r]) != 7 {
				t.Errorf("HU zadnji=%d redak %d ima %d stupaca, želim 7", sc.zadnji, r, len(l.Redci[r]))
			}
		}
		for _, want := range []string{`ref="A2:A3"`, `ref="B2:D2"`, `ref="E2:G2"`, ">HU<", ">199<", sc.huZad} {
			if !strings.Contains(txt, want) {
				t.Errorf("HU zadnji=%d: nedostaje %q", sc.zadnji, want)
			}
		}
	}
}
