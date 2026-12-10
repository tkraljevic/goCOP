package javnivodostaji

import (
	"strings"
	"testing"
)

// Brojevi s razmakom između tisućica (izmišljeni): običan, nelomljivi i uski
// razmak te &nbsp; daju isti broj; jedinica iza broja se zanemaruje.
func TestBrojSDecimalnimZarezom(t *testing.T) {
	for ulaz, want := range map[string]float64{
		"1 001,2":                  1001.2,
		"12 345":                   12345,
		"990,5":                    990.5,
		"832,00 m<sup>3</sup>/s":   832,
		"1 001,20 m<sup>3</sup>/s": 1001.2,
		"1 001,2 m³/s":             1001.2,
		"1 001,2":                  1001.2,
		"12&nbsp;345,0":            12345,
		" 7 ":                      7,
	} {
		if got, ok := brojSDecimalnimZarezom(ulaz); !ok || got != want {
			t.Errorf("%q: %v (%v), želim %v", ulaz, got, ok, want)
		}
	}
	for _, ulaz := range []string{"", "-", "m3/s", "–"} {
		if got, ok := brojSDecimalnimZarezom(ulaz); ok {
			t.Errorf("%q nije broj, a pročitano je %v", ulaz, got)
		}
	}
}

// Protok mađarske letve iznad 1.000 m³/s: prije popravka upisivao se kao 1.
func TestVizugyProtokIznadTisucu(t *testing.T) {
	html := strings.NewReplacer("'832,00", "'1 001,20", "'840,50", "'12 345,00", "'846,70", "'990,50").Replace(ispisVizugy)
	r, err := CitajVizugy(html)
	if err != nil {
		t.Fatal(err)
	}
	if r[0].FlowM3s == nil || *r[0].FlowM3s != 1001.2 || r[2].FlowM3s == nil || *r[2].FlowM3s != 12345 ||
		r[4].FlowM3s == nil || *r[4].FlowM3s != 990.5 {
		t.Fatalf("protoci %v %v %v", r[0].FlowM3s, r[2].FlowM3s, r[4].FlowM3s)
	}
}

// Vodostaj slovačke i srpske stranice iznad 999 cm s razmakom između
// tisućica čita se cijeli, a ne kao 1 (izmišljeni brojevi).
func TestVodostajIznadTisucuSRazmakom(t *testing.T) {
	sk := `<tbody><tr> <td headers="h_datum_cas" >21.9.2026 07:00</td> <td headers="h_vodny_stav" >1` + " " + `034</td><td headers="h_teplota_vody" >18.8</td></tr>`
	r, err := CitajSHMU(sk)
	if err != nil || len(r) != 1 || *r[0].LevelCm != 1034 {
		t.Fatalf("shmu: %+v (%v)", r, err)
	}
	rs := strings.Replace(ispisHidmet, "-115</td>", "1 012</td>", 1)
	r, err = CitajHidmet(rs)
	if err != nil {
		t.Fatal(err)
	}
	nasao := false
	for _, x := range r {
		nasao = nasao || *x.LevelCm == 1012
	}
	if !nasao {
		t.Fatalf("hidmet: %+v", r)
	}
}

// Broj koji ne stane u cijeli broj nije vodostaj: redak se preskače.
func TestVodostajPrevelikBrojSePreskace(t *testing.T) {
	prevelik := "99 999 999 999 999 999 999"
	sk := `<tbody><tr> <td headers="h_datum_cas" >21.9.2026 07:00</td> <td headers="h_vodny_stav" >` + prevelik + `</td></tr>` +
		`<tr> <td headers="h_datum_cas" >21.9.2026 06:00</td> <td headers="h_vodny_stav" >265</td></tr>`
	if r, err := CitajSHMU(sk); err != nil || len(r) != 1 || *r[0].LevelCm != 265 {
		t.Fatalf("shmu: %+v (%v)", r, err)
	}
	rs := strings.Replace(ispisHidmet, "-115</td>", prevelik+"</td>", 1)
	r, err := CitajHidmet(rs)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range r {
		if *x.LevelCm == 0 || *x.LevelCm > 100000 {
			t.Fatalf("hidmet: %+v", r)
		}
	}
	if len(r) != 2 {
		t.Fatalf("hidmet redaka %d", len(r))
	}
}
