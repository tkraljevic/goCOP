package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/hydro"
)

// kmPrimjer je jedan zapis kilometra i ono što iz njega mora proizaći. Ista
// tablica provjerava Go (hydro.ParseKm) i JavaScript (mjera.citajKm), pa se
// pravilo ne smije razići. „12+044”, „1234+500” i slični su oblici koje
// km3 sprema na kartu, a „1.234,5” i „12+44” su ono što operater upiše u polje.
var kmPrimjeri = []struct {
	raw  string
	want float64
	ok   bool
}{
	{"271+900", 271.9, true},
	{"1.424,85", 1424.85, true},
	{"1424,85", 1424.85, true},
	{"19,10", 19.1, true},
	{"0+000", 0, true},
	{"19.1", 19.1, true},
	{"271.9", 271.9, true},
	{"1424.85", 1424.85, true},
	{"1.424", 1424, true},
	{"12.500", 12500, true},
	{"0.620", 0.62, true},
	{"1.424+850", 1424.85, true},
	{"1,424.85", 1424.85, true},
	{"271+900.", 271.9, true},
	{"19,55.", 19.55, true},
	{"12+044", 12.044, true},
	{"1234+500", 1234.5, true},
	{"12+000", 12, true},
	{"12+44", 12.044, true},
	{"1.234,5", 1234.5, true},
	{"", 0, false},
	{".", 0, false},
	{"+", 0, false},
	{"abc", 0, false},
	{"12.5+100", 0, false},
	{"12.50,5", 0, false},
	{"1.2.3", 0, false},
	{"12+", 0, false},
	{"+500", 0, false},
	{"12+a", 0, false},
}

// izvrsiMjeru učita mjera.js u Nodeu, izvede izraz nad njim i vrati ispis
// bez završnog prijeloma. Bez Nodea test se preskače.
func izvrsiMjeru(t *testing.T, izraz string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; mjera.js se ne izvodi")
	}
	b, err := os.ReadFile("../../web/static/js/mjera.js")
	if err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, "-e", string(b)+"\n;"+izraz).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	return strings.TrimSpace(string(izlaz))
}

// Ista tablica kilometara u Go i JavaScriptu: oba čitaju isto.
func TestKartaKmIstaTablica(t *testing.T) {
	provjeriKmUGo(t)
	provjeriKmUJS(t)
}

func provjeriKmUGo(t *testing.T) {
	for _, p := range kmPrimjeri {
		got, ok := hydro.ParseKm(p.raw)
		if ok != p.ok || ok && got != p.want {
			t.Errorf("ParseKm(%q) = %v, %v; očekivano %v, %v", p.raw, got, ok, p.want, p.ok)
		}
	}
}

func provjeriKmUJS(t *testing.T) {
	upisi := make([]string, len(kmPrimjeri))
	for i, p := range kmPrimjeri {
		upisi[i] = strconv.Quote(p.raw)
	}
	izlaz := izvrsiMjeru(t, `const m = module.exports;
const rez = [`+strings.Join(upisi, ", ")+`].map(function (t) {
  var v = m.citajKm(t);
  return v === null ? null : v;
});
console.log(JSON.stringify(rez));`)
	var got []*float64
	if err := json.Unmarshal([]byte(izlaz), &got); err != nil {
		t.Fatalf("izlaz mjera.js: %s, %v", izlaz, err)
	}
	if len(got) != len(kmPrimjeri) {
		t.Fatalf("mjera.js vratila %d rezultata, a treba %d", len(got), len(kmPrimjeri))
	}
	for i, p := range kmPrimjeri {
		if (got[i] != nil) != p.ok {
			t.Errorf("citajKm(%q) = %v; očekivano ok=%v", p.raw, got[i], p.ok)
			continue
		}
		if p.ok && *got[i] != p.want {
			t.Errorf("citajKm(%q) = %v, očekivano %v", p.raw, *got[i], p.want)
		}
	}
}

// Dvosmislen zapis „12.500” polje ne prima: mjera ponudi oba zapisa, kao što
// hydro.DvosmislenKm radi uz oznaku.
func TestKartaKmDvosmislen(t *testing.T) {
	izlaz := izvrsiMjeru(t, `const m = module.exports;
console.log(JSON.stringify(["12.500", "1.424", "12.000", "0.620", "19.1", "12+500", "1.424,85", ""].map(function (t) {
  var d = m.dvosmislenKm(t);
  return d ? [d.tisuce, d.decimalno] : null;
})));`)
	const zeli = `[["12500","12,5"],["1424","1,424"],["12000","12"],null,null,null,null,null]`
	if izlaz != zeli {
		t.Errorf("dvosmislenKm: %s, očekivano %s", izlaz, zeli)
	}
}

// Kilometar se čita na jednom mjestu: uređivač više nema svoj citajKm, nego
// zove mjeru.
func TestKartaKmNaJednomMjestu(t *testing.T) {
	b, err := os.ReadFile("../../web/static/js/karta-uredjivanje.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "function citajKm") {
		t.Error("karta-uredjivanje.js ima vlastiti citajKm")
	}
	if !strings.Contains(s, "window.mjera.citajKm") || !strings.Contains(s, "window.mjera.dvosmislenKm") {
		t.Error("karta-uredjivanje.js ne čita kilometar kroz window.mjera")
	}
}
