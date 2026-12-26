package pomocnik

import (
	"fmt"
	"math"
	"strings"
	"testing"

	geom "gocop/internal/geometrija"
)

func geoNasip(dijelovi [][][2]float64, tocke []struct {
	km  float64
	lon float64
	lat float64
}) string {
	var f []string
	if len(dijelovi) == 1 {
		f = append(f, fmt.Sprintf(`{"type":"Feature","geometry":{"type":"LineString","coordinates":%s}}`, koordJSON(dijelovi[0])))
	} else {
		var parts []string
		for _, d := range dijelovi {
			parts = append(parts, koordJSON(d))
		}
		f = append(f, fmt.Sprintf(`{"type":"Feature","geometry":{"type":"MultiLineString","coordinates":[%s]}}`, strings.Join(parts, ",")))
	}
	for _, t := range tocke {
		f = append(f, fmt.Sprintf(`{"type":"Feature","properties":{"tip":"km","km":%g},"geometry":{"type":"Point","coordinates":[%g,%g]}}`, t.km, t.lon, t.lat))
	}
	return `{"type":"FeatureCollection","features":[` + strings.Join(f, ",") + `]}`
}

func koordJSON(c [][2]float64) string {
	var p []string
	for _, t := range c {
		p = append(p, fmt.Sprintf("[%g,%g]", t[0], t[1]))
	}
	return "[" + strings.Join(p, ",") + "]"
}

// Višedijelni nasip: svaki dio ima svoju kalibraciju po svojim točkama km.
// Provjeravaju se: razmak među dijelovima, km u razmaku, obrnuti smjer,
// dio bez točke, dio s jednom točkom, zajednička dodirna točka i jedan dio.
func TestCrtaNasipaViseDijelova(t *testing.T) {
	// 1. Razmak među dijelovima: dio A (0..4 km) na lon 18.00..18.05,
	//    razmak, dio B (6..10 km) na lon 18.08..18.14 (dulji dio!)
	dioA := [][2]float64{{18.00, 45.0}, {18.05, 45.0}}
	dioB := [][2]float64{{18.08, 45.0}, {18.14, 45.0}}
	nRazmak := citajNasip(geoNasip([][][2]float64{dioA, dioB}, []struct{ km, lon, lat float64 }{
		{0, 18.00, 45.0}, {4, 18.05, 45.0},
		{6, 18.08, 45.0}, {10, 18.14, 45.0},
	}))
	if !nRazmak.valjano || nRazmak.min != 0 || nRazmak.max != 10 {
		t.Fatalf("razmak: valjano=%v min=%v max=%v", nRazmak.valjano, nRazmak.min, nRazmak.max)
	}
	a, b, razlog := nRazmak.krajevi(new(1.0), new(8.0))
	if razlog != "" {
		t.Fatalf("krajevi(1, 8) na višedijelnom nasipu: %q", razlog)
	}
	// km 1 je na 1/4 dijela A (18.0125), km 8 na 1/2 dijela B (18.11)
	if math.Abs(a[0]-18.0125) > 0.001 || math.Abs(b[0]-18.11) > 0.001 {
		t.Errorf("krajevi(1, 8): a=%v b=%v, očekivano lon ~18.0125 i ~18.11", a, b)
	}
	// Kilometar koji pada u razmak (5.0 između 4 i 6)
	if _, _, razlog := nRazmak.krajevi(new(1.0), new(5.0)); razlog != "km po nasipu su izvan km ucrtanih na nasipu" {
		t.Errorf("km u razmaku (5.0): %q", razlog)
	}
	// Mjerenje km točke na kraćem dijelu A i na duljem dijelu B
	if kA, ok := nRazmak.km([2]float64{18.025, 45.0}); !ok || math.Abs(kA-2.0) > 0.05 {
		t.Errorf("km na dijelu A: %v %v, želi ~2.0", kA, ok)
	}
	if kB, ok := nRazmak.km([2]float64{18.11, 45.0}); !ok || math.Abs(kB-8.0) > 0.05 {
		t.Errorf("km na dijelu B: %v %v, želi ~8.0", kB, ok)
	}

	// 2. Dijelovi obrnutog smjera: dio A ide zapad->istok (0..3), dio B ide istok->zapad (7..4)
	dioBObrnuto := [][2]float64{{18.14, 45.0}, {18.08, 45.0}}
	nObrnuto := citajNasip(geoNasip([][][2]float64{dioA, dioBObrnuto}, []struct{ km, lon, lat float64 }{
		{0, 18.00, 45.0}, {3, 18.05, 45.0},
		{7, 18.14, 45.0}, {4, 18.08, 45.0},
	}))
	if !nObrnuto.valjano {
		t.Fatal("obrnuti smjer: nije valjano")
	}
	a, b, razlog = nObrnuto.krajevi(new(1.5), new(6.25))
	if razlog != "" {
		t.Fatalf("obrnuti smjer krajevi: %q", razlog)
	}
	// km 1.5 na sredini dijela A (18.025); km 6.25 je 1/4 od istoka na dijelu B (18.125)
	if math.Abs(a[0]-18.025) > 0.001 || math.Abs(b[0]-18.125) > 0.001 {
		t.Errorf("obrnuti smjer krajevi(1.5, 6.25): a=%v b=%v, želi ~18.025 i ~18.125", a, b)
	}
	if kB, ok := nObrnuto.km([2]float64{18.125, 45.0}); !ok || math.Abs(kB-6.25) > 0.05 {
		t.Errorf("obrnuti smjer km na dijelu B: %v %v, želi ~6.25", kB, ok)
	}

	// 3. Dio bez ijedne točke + dio s valjanim točkama
	nBez := citajNasip(geoNasip([][][2]float64{dioA, dioB}, []struct{ km, lon, lat float64 }{
		{6, 18.08, 45.0}, {10, 18.14, 45.0},
	}))
	if !nBez.valjano {
		t.Fatal("dio bez točke uz valjani dio: nije valjano")
	}
	if _, _, razlog := nBez.krajevi(new(7.0), new(9.0)); razlog != "" {
		t.Errorf("dio bez točke, krajevi na valjanom dijelu: %q", razlog)
	}
	// Točka koja stoji na nekalibriranom dijelu A ne smije dobiti lažni km dijela B
	if kA, ok := nBez.km([2]float64{18.025, 45.0}); ok {
		t.Errorf("točka na nekalibriranom dijelu dobila km %v", kA)
	}

	// 4. Dio s jednom točkom + dio s valjanim točkama
	nJedna := citajNasip(geoNasip([][][2]float64{dioA, dioB}, []struct{ km, lon, lat float64 }{
		{2, 18.025, 45.0},
		{6, 18.08, 45.0}, {10, 18.14, 45.0},
	}))
	if !nJedna.valjano {
		t.Fatal("dio s jednom točkom uz valjani dio: nije valjano")
	}
	if _, _, razlog := nJedna.krajevi(new(7.0), new(9.0)); razlog != "" {
		t.Errorf("dio s jednom točkom, krajevi na valjanom dijelu: %q", razlog)
	}
	if _, _, razlog := nJedna.krajevi(new(2.0), new(9.0)); razlog != "km po nasipu su izvan km ucrtanih na nasipu" {
		t.Errorf("km na dijelu s jednom točkom: %q", razlog)
	}

	// 5. Oba dijela s po jednom točkom -> nijedan dio nije kalibriran
	nDvaPoJednu := citajNasip(geoNasip([][][2]float64{dioA, dioB}, []struct{ km, lon, lat float64 }{
		{2, 18.025, 45.0},
		{8, 18.11, 45.0},
	}))
	if nDvaPoJednu.valjano {
		t.Error("dva dijela s po jednom točkom ne smiju biti valjani")
	}
	if _, _, razlog := nDvaPoJednu.krajevi(new(2.0), new(8.0)); !strings.Contains(razlog, "nisu ucrtani km") {
		t.Errorf("dva dijela s po jednom točkom: %q", razlog)
	}

	// 6. Dodirni dijelovi s jednom zajedničkom točkom km na spoju (kao tockeKm karte)
	dioDodirB := [][2]float64{{18.05, 45.0}, {18.07, 45.0}}
	nDodir := citajNasip(geoNasip([][][2]float64{dioA, dioDodirB}, []struct{ km, lon, lat float64 }{
		{0, 18.00, 45.0}, {4, 18.05, 45.0}, {5.5, 18.07, 45.0},
	}))
	if !nDodir.valjano {
		t.Fatal("dodirni dijelovi: nisu valjani")
	}
	a, b, razlog = nDodir.krajevi(new(2.0), new(4.75))
	if razlog != "" {
		t.Fatalf("dodirni dijelovi krajevi(2, 4.75): %q", razlog)
	}
	if math.Abs(a[0]-18.025) > 0.001 || math.Abs(b[0]-18.06) > 0.001 {
		t.Errorf("dodirni dijelovi: a=%v b=%v, želi ~18.025 i ~18.06", a, b)
	}

	// 7. Nasip u jednom dijelu daje isti ishod kao dosad (uključujući od/do nil)
	nJedan := citajNasip(geoNasip([][][2]float64{dioA}, []struct{ km, lon, lat float64 }{
		{0, 18.00, 45.0}, {4, 18.05, 45.0},
	}))
	if !nJedan.valjano || nJedan.min != 0 || nJedan.max != 4 {
		t.Fatalf("jedan dio: %+v", nJedan)
	}
	if a, b, razlog := nJedan.krajevi(nil, nil); razlog != "" || a != dioA[0] || b != dioA[1] {
		t.Errorf("jedan dio bez km: %v %v %q", a, b, razlog)
	}
	if a, b, razlog := nJedan.krajevi(new(1.0), new(3.0)); razlog != "" || math.Abs(a[0]-18.0125) > 0.001 || math.Abs(b[0]-18.0375) > 0.001 {
		t.Errorf("jedan dio krajevi(1, 3): %v %v %q", a, b, razlog)
	}

	// 8. Dodir kalibriranog i nekalibriranog dijela: točka na samom spoju bira kalibrirani dio
	nSpoj := citajNasip(geoNasip([][][2]float64{dioA, dioDodirB}, []struct{ km, lon, lat float64 }{
		{4, 18.05, 45.0}, {5.5, 18.07, 45.0},
	}))
	if kSpoj, ok := nSpoj.km([2]float64{18.05, 45.0}); !ok || math.Abs(kSpoj-4.0) > 0.05 {
		t.Errorf("spoj nekalibriranog i kalibriranog dijela: %v %v, želi ~4.0", kSpoj, ok)
	}
}

// Dio nasipa od jedne točke nema duljinu ni km: točke km idu ostalim
// dijelovima, a kad ni jedan dio nije crta, nema ih kome pripasti.
func TestSidraPreskacuDioOdJedneTocke(t *testing.T) {
	tocka := [][2]float64{{18.00, 45.0}}
	crta := [][2]float64{{18.00, 45.0}, {18.05, 45.0}}
	sidra := []geom.Sidro{{Rkm: 0, Tocka: [2]float64{18.00, 45.0}}, {Rkm: 4, Tocka: [2]float64{18.05, 45.0}}}

	if po := raspodijeliSidra([][][2]float64{tocka, crta}, sidra); len(po[0]) != 0 || len(po[1]) != 2 {
		t.Errorf("točke km uz dio od jedne točke: %v", po)
	}
	if po := raspodijeliSidra([][][2]float64{tocka, tocka}, sidra); len(po[0]) != 0 || len(po[1]) != 0 {
		t.Errorf("nijedan dio nije crta, a točke km su raspodijeljene: %v", po)
	}
	if po := raspodijeliSidra(nil, sidra); po != nil {
		t.Errorf("bez dijelova: %v", po)
	}
}
