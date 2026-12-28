package led

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
)

var zagreb = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zagreb")
	if err != nil {
		panic(err)
	}
	return l
}()

// niz slaže dane od datuma redom s danim temperaturama.
func niz(od time.Time, temp ...float64) []Dan {
	out := make([]Dan, len(temp))
	for i, t := range temp {
		out[i] = Dan{Datum: od.AddDate(0, 0, i), Temp: t}
	}
	return out
}

func dan(g int, m time.Month, d int) time.Time { return time.Date(g, m, d, 0, 0, 0, 0, zagreb) }

// Izmišljena zima: srednje dnevne temperature od 26. 12. 2025. do 28. 1.
// 2026., složene za pravila zbrajanja. Zbroj počinje 4. 1., do 13. 1. naraste
// na 27,3, a 14. 1. (+2,3) ga ne mijenja. Najviši je 22. 1. (52,6), a dva
// dana zaredom s +2 °C ili više (24. i 25. 1.) vraćaju ga na nulu.
var zima2026 = []float64{
	3.4, 1.8, 0.6, 1.2, -0.8, -2.4, 1.3, 3.6, 2.7, // 26. 12. – 3. 1.
	-1.2, -2.6, -4.1, -6.3, -3.5, -1.9, -0.7, 1.4, -2.2, // 4. – 12. 1.
	-4.8, 2.3, 0.9, -1.6, -3.3, -4.4, -6.0, -2.8, -0.5, -6.7, // 13. – 22. 1.
	1.7, 3.1, 2.4, 4.6, 3.9, 5.2, // 23. – 28. 1.
}

func TestFDDZima2026(t *testing.T) {
	d := niz(dan(2025, time.December, 26), zima2026...)
	f := FDD(d)
	ocekivano := map[time.Time]float64{
		dan(2026, time.January, 3):  0,
		dan(2026, time.January, 4):  1.2,
		dan(2026, time.January, 13): 27.3,
		dan(2026, time.January, 14): 27.3,
		dan(2026, time.January, 22): 52.6,
		dan(2026, time.January, 24): 52.6,
		dan(2026, time.January, 25): 0,
	}
	for i, x := range d {
		if want, ima := ocekivano[x.Datum]; ima && math.Abs(f[i]-want) > 0.05 {
			t.Errorf("%s: FDD %.1f, želim %.1f", x.Datum.Format("2. 1."), f[i], want)
		}
	}
	// 30. i 31. 12. su dva hladna dana, a 1. 1. je topao: niz nije počeo
	if f[4] != 0 || f[5] != 0 {
		t.Errorf("zbroj krenuo bez tri hladna dana: %v", f[3:7])
	}
}

func TestFDDPravilaZatopljenja(t *testing.T) {
	od := dan(2026, time.January, 1)
	slucajevi := []struct {
		ime  string
		temp []float64
		want float64 // zbroj zadnjeg dana
	}{
		{"dan od 0 do +2 ne mijenja zbroj", []float64{-2, -2, -2, 1.5, -1}, 7},
		{"jedan dan +3 ne vraća na nulu", []float64{-2, -2, -2, 3, -1}, 7},
		{"dva dana +2 vraćaju na nulu", []float64{-2, -2, -2, 2, 2.5, -1}, 0},
		{"+2, pa dan ispod +2, pa +2 ne vraća", []float64{-2, -2, -2, 2, 1, 2, -1}, 7},
		{"jedan dan +4 vraća na nulu", []float64{-2, -2, -2, 4, -1, -1, -1}, 3},
		{"nakon nule čeka novi niz od tri dana", []float64{-2, -2, -2, 5, -1, -1, 0.5}, 0},
	}
	for _, s := range slucajevi {
		f := FDD(niz(od, s.temp...))
		if got := f[len(f)-1]; math.Abs(got-s.want) > 1e-9 {
			t.Errorf("%s: zbroj %v, želim %v (%v)", s.ime, got, s.want, f)
		}
	}
}

func TestRazrediIRecenice(t *testing.T) {
	p := ZadanePostavke()
	dunav, drava := p.Postaje[2], p.Postaje[7]
	if dunav.Kod != "batina" || drava.Kod != "osijek" {
		t.Fatalf("redoslijed postaja: %s, %s", dunav.Kod, drava.Kod)
	}
	for _, s := range []struct {
		po   Postaja
		fdd  float64
		want int
	}{{dunav, 0, 0}, {dunav, 9.9, 0}, {dunav, 10, 1}, {dunav, 24.9, 1}, {dunav, 41.0, 2}, {dunav, 60, 3}, {dunav, 100, 4},
		{drava, 14.9, 0}, {drava, 15, 1}, {drava, 46.5, 2}, {drava, 70, 3}, {drava, 99.9, 3}, {drava, 130, 4}} {
		if got := s.po.Razred(s.fdd); got != s.want {
			t.Errorf("%s FDD %v: razred %d, želim %d", s.po.Kod, s.fdd, got, s.want)
		}
	}
	if !strings.Contains(drava.Recenica(3), "Donjeg Miholjca") || strings.Contains(dunav.Recenica(3), "Donjeg Miholjca") {
		t.Error("dodatak o Donjem Miholjcu samo za Dravu u razredu 3")
	}
	if drava.Recenica(2) != Razredi[2].Recenica || !strings.Contains(Razredi[0].Recenica, "kašasti led (frazil)") {
		t.Error("rečenice razreda")
	}
}

func TestSezona(t *testing.T) {
	p := ZadanePostavke()
	for _, s := range []struct {
		d    time.Time
		want bool
	}{{dan(2025, time.November, 30), false}, {dan(2025, time.December, 1), true}, {dan(2026, time.January, 15), true},
		{dan(2026, time.March, 31), true}, {dan(2026, time.April, 1), false}, {dan(2026, time.July, 1), false}} {
		if got := p.USezoni(s.d); got != s.want {
			t.Errorf("%s u sezoni %v, želim %v", s.d.Format("2. 1."), got, s.want)
		}
	}
	p.SezonaOd, p.SezonaDo = MjesecDan{time.January, 10}, MjesecDan{time.February, 10}
	if !p.USezoni(dan(2026, time.January, 20)) || p.USezoni(dan(2026, time.March, 1)) {
		t.Error("sezona unutar godine")
	}
	if got := ZadanePostavke().PocetakCitanja(dan(2026, time.January, 22)); !got.Equal(dan(2025, time.November, 1)) {
		t.Errorf("čitanje od %s, želim 1. 11. 2025.", got)
	}
	if got := ZadanePostavke().PocetakCitanja(dan(2025, time.December, 5)); !got.Equal(dan(2025, time.November, 1)) {
		t.Errorf("čitanje od %s, želim 1. 11. 2025.", got)
	}
}

func TestDnevneTemperature(t *testing.T) {
	ponoc := dan(2026, time.January, 10) // lokalna ponoć, 23 h UTC dan prije
	sati := map[int64]float64{}
	for h := range 24 {
		sati[ponoc.Add(time.Duration(h)*time.Hour).Unix()/3600] = float64(h) - 12 // prosjek −0,5
	}
	for h := range 17 { // idući dan samo 17 sati: ne broji se
		sati[ponoc.Add(time.Duration(24+h)*time.Hour).Unix()/3600] = -5
	}
	sada := ponoc.Add(20*time.Hour).Unix() / 3600
	d := DnevneTemperature(sati, zagreb, sada)
	if len(d) != 1 || !d[0].Datum.Equal(ponoc) || math.Abs(d[0].Temp+0.5) > 1e-9 || !d[0].Prognoza {
		t.Fatalf("dani: %+v", d)
	}
	if d := DnevneTemperature(sati, zagreb, ponoc.Add(48*time.Hour).Unix()/3600); d[0].Prognoza {
		t.Error("prošli dan označen kao prognoza")
	}
}

func TestIzracunaj(t *testing.T) {
	p := ZadanePostavke()
	batina := niz(dan(2025, time.December, 26), zima2026...)
	temperature := map[string][]Dan{"batina": batina, "mohacs": batina}
	st := Izracunaj(p, temperature, dan(2026, time.January, 18))
	if len(st) != len(p.Postaje) {
		t.Fatalf("%d stanja", len(st))
	}
	var b, m, v Stanje
	for _, s := range st {
		switch s.Postaja.Kod {
		case "batina":
			b = s
		case "mohacs":
			m = s
		case "vukovar":
			v = s
		}
	}
	if !b.Ima || math.Abs(b.FDD-36.6) > 0.05 || b.Razred != 2 || b.PLed != .45 || b.PLedostaj != .03 {
		t.Errorf("Batina 18. 1.: %+v", b)
	}
	if math.Abs(b.Najvise-52.6) > 0.05 || !b.DanNajvise.Equal(dan(2026, time.January, 22)) {
		t.Errorf("najviše %.1f %s, želim 52,6 22. 1.", b.Najvise, b.DanNajvise)
	}
	if !b.Motrenje || !b.DanMotrenja.Equal(dan(2026, time.January, 18)) || b.Uzbuna || !b.Hladno || !b.Vazno() {
		t.Errorf("Batina poruke: %+v", b)
	}
	if len(b.Put) != len(batina) {
		t.Errorf("put %d dana", len(b.Put))
	}
	if m.PLed != 0 || !m.Ima || m.FDD != b.FDD {
		t.Errorf("uzvodna postaja bez vjerojatnosti: %+v", m)
	}
	if v.Ima || v.Vazno() {
		t.Errorf("postaja bez temperatura: %+v", v)
	}
}

func TestMotrenjeIUzbunaIzPrognoze(t *testing.T) {
	p := ZadanePostavke()
	od := dan(2026, time.January, 1)
	// tri dana po −6: 6, 12, 18 → danas 18, sutra 24 (motrenje sutra);
	// zatim po −15 do 99 i 114 (uzbuna)
	temp := []float64{-6, -6, -6, -6, -15, -15, -15, -15, -15, 1}
	st := Izracunaj(Postavke{Postaje: p.Postaje[2:3], PragMotrenja: 20, DanaMotrenja: 3, PragUzbune: 100},
		map[string][]Dan{"batina": niz(od, temp...)}, od.AddDate(0, 0, 2))[0]
	if st.FDD != 18 || !st.Motrenje || !st.DanMotrenja.Equal(od.AddDate(0, 0, 3)) {
		t.Errorf("motrenje: %+v", st)
	}
	// najviše u 8 dana: od danas (indeks 2) do indeksa 9 je 99, ispod 100
	if st.Uzbuna || st.Najvise != 99 {
		t.Errorf("najviše %v, uzbuna %v; želim 99 bez uzbune", st.Najvise, st.Uzbuna)
	}
	nizi := Izracunaj(Postavke{Postaje: p.Postaje[2:3], PragMotrenja: 20, DanaMotrenja: 3, PragUzbune: 90},
		map[string][]Dan{"batina": niz(od, temp...)}, od.AddDate(0, 0, 2))[0]
	if !nizi.Uzbuna {
		t.Error("prognoza prelazi prag uzbune 90, a uzbune nema")
	}
	daleko := Izracunaj(Postavke{Postaje: p.Postaje[2:3], PragMotrenja: 20, DanaMotrenja: 0, PragUzbune: 200},
		map[string][]Dan{"batina": niz(od, temp...)}, od)[0]
	if daleko.Motrenje || daleko.Uzbuna {
		t.Errorf("prag motrenja nije dosegnut danas: %+v", daleko)
	}
}

func TestIzvor(t *testing.T) {
	sada := time.Date(2026, time.January, 18, 9, 0, 0, 0, zagreb)
	sati := map[int64]float64{}
	pocetak := dan(2025, time.December, 26)
	for i, temp := range zima2026 {
		for h := range 24 {
			sati[pocetak.AddDate(0, 0, i).Add(time.Duration(h)*time.Hour).Unix()/3600] = temp
		}
	}
	var od, do int64
	iz := &Izvor{Postavke: ZadanePostavke, Lokacija: zagreb, Sada: func() time.Time { return sada },
		Temperature: func(a, b int64) (map[string]map[int64]float64, error) {
			od, do = a, b
			return map[string]map[int64]float64{"led-batina": sati}, nil
		}}
	st, err := iz.Stanja()
	if err != nil {
		t.Fatal(err)
	}
	if od != dan(2025, time.November, 1).Unix()/3600 || do != sada.Add(8*24*time.Hour).Unix()/3600 {
		t.Errorf("čita od %d do %d", od, do)
	}
	for _, s := range st {
		if s.Postaja.Kod == "batina" && (math.Abs(s.FDD-36.6) > 0.05 || !s.Ima) {
			t.Errorf("Batina iz izvora: %+v", s)
		}
	}

	ljeto := &Izvor{Postavke: ZadanePostavke, Lokacija: zagreb, Sada: func() time.Time { return sada.AddDate(0, 6, 0) },
		Temperature: func(int64, int64) (map[string]map[int64]float64, error) {
			t.Error("čita izvan sezone")
			return nil, nil
		}}
	if st, err := ljeto.Stanja(); st != nil || err != nil {
		t.Errorf("izvan sezone: %v %v", st, err)
	}
	iskljucen := &Izvor{Lokacija: zagreb, Sada: func() time.Time { return sada },
		Postavke: func() Postavke { p := ZadanePostavke(); p.Ukljucen = false; return p }}
	if st, err := iskljucen.Stanja(); st != nil || err != nil {
		t.Errorf("isključen: %v %v", st, err)
	}
	los := &Izvor{Postavke: ZadanePostavke, Lokacija: zagreb, Sada: func() time.Time { return sada },
		Temperature: func(int64, int64) (map[string]map[int64]float64, error) { return nil, errors.New("baza") }}
	if _, err := los.Stanja(); err == nil || !strings.Contains(err.Error(), "baza") {
		t.Errorf("greška izvora: %v", err)
	}
	if (&Izvor{}).sada().IsZero() {
		t.Error("bez Sada vrijeme je sada")
	}
}

func TestTockeIzRegistra(t *testing.T) {
	d, err := db.OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE stations (code TEXT, latitude REAL, longitude REAL);
		INSERT INTO stations VALUES ('batina', 45.8458, 18.8547), ('osijek', NULL, NULL);`); err != nil {
		t.Fatal(err)
	}
	tocke, err := TockeIzRegistra(d, ZadanePostavke)()
	if err != nil {
		t.Fatal(err)
	}
	if len(tocke) != 1 || tocke[0].Code != "led-batina" || tocke[0].Lat != 45.8458 {
		t.Errorf("točke: %+v", tocke)
	}
	if _, err := d.Exec(`DROP TABLE stations`); err != nil {
		t.Fatal(err)
	}
	if _, err := TockeIzRegistra(d, ZadanePostavke)(); err == nil {
		t.Error("bez tablice nema greške")
	}
}

// Temperature se preuzimaju u sezoni i 30 dana prije nje, a isključena
// procjena ne preuzima ništa.
func TestPreuzima(t *testing.T) {
	p := ZadanePostavke()
	for _, s := range []struct {
		d    time.Time
		want bool
	}{{dan(2025, time.October, 31), false}, {dan(2025, time.November, 1), true}, {dan(2026, time.January, 10), true},
		{dan(2026, time.April, 2), false}} {
		if got := p.Preuzima(s.d); got != s.want {
			t.Errorf("%s: preuzima %v, želim %v", s.d.Format("2. 1."), got, s.want)
		}
	}
	p.Ukljucen = false
	if p.Preuzima(dan(2026, time.January, 10)) {
		t.Error("isključena procjena preuzima")
	}
}

// Toplo bez zbroja: postaja nije važna, a u prognozi nema hladnoće.
func TestToploNijeVazno(t *testing.T) {
	od := dan(2026, time.February, 1)
	s := Izracunaj(Postavke{Postaje: ZadanePostavke().Postaje[2:3]}, map[string][]Dan{"batina": niz(od, 3, 4, 2, 5)}, od)[0]
	if !s.Ima || s.Hladno || s.Vazno() || s.FDD != 0 {
		t.Errorf("toplo: %+v", s)
	}
}

// Dan-dva ispod nule ne pokreću zbroj, pa ni karticu; tri zaredom je
// pokreću, i kad su tek u prognozi. Zbroj koji se zaokruži na nulu nije
// važan, jer bi na kartici pisala nula.
func TestVaznoTekKadZbrojKrene(t *testing.T) {
	od := dan(2026, time.February, 1)
	for _, p := range []struct {
		ime    string
		temp   []float64
		hladno bool
		vazno  bool
	}{
		{"jedan dan malo ispod nule", []float64{4, 5, 4, 9, 7, 7, 3, -0.2}, true, false},
		{"dva dana ispod nule", []float64{4, 5, 4, 9, 7, 7, -3, -4}, true, false},
		{"tri dana ispod nule u prognozi", []float64{4, 5, 4, 9, 7, -2, -3, -4}, true, true},
		{"tri dana jedva ispod nule", []float64{4, 5, 4, 9, 7, -0.1, -0.1, -0.1}, true, false},
	} {
		s := Izracunaj(Postavke{Postaje: ZadanePostavke().Postaje[2:3]}, map[string][]Dan{"batina": niz(od, p.temp...)}, od)[0]
		if s.Hladno != p.hladno || s.Vazno() != p.vazno {
			t.Errorf("%s: hladno %v, važno %v (najviše %.1f)", p.ime, s.Hladno, s.Vazno(), s.Najvise)
		}
	}
}

func TestOtapanje(t *testing.T) {
	// −10 tri dana (zbroj 30), danas je treći; zatim +5: pravila zbroj
	// vraćaju na nulu, a postupno otapanje skida 5 na dan do nule
	dani := niz(dan(2026, time.January, 1), -10, -10, -10, 5, 5, 5, 5, 5, 5, 5)
	p := ZadanePostavke()
	s := Izracunaj(Postavke{Postaje: p.Postaje[1:2]}, map[string][]Dan{p.Postaje[1].Kod: dani}, dan(2026, time.January, 3))[0]
	zeli := []float64{10, 20, 30, 25, 20, 15, 10, 5, 0, 0}
	for j, tp := range s.Put {
		if tp.Otapanje != zeli[j] {
			t.Errorf("dan %d: otapanje %.1f, želim %.1f", j, tp.Otapanje, zeli[j])
		}
	}
	if s.Put[3].FDD != 0 {
		t.Errorf("pravila: %.1f, želim 0 nakon +5", s.Put[3].FDD)
	}
}

// Topli dani u tablici: prvi dan od +2 °C je „1 od 2”, drugi zaredom vraća
// zbroj na nulu, a dan od +4 °C odmah. Hladan dan između prekida niz, a
// topao dan prije početka zbrajanja se ne broji.
func TestTopliDani(t *testing.T) {
	dani := niz(dan(2026, time.January, 1), 3, -2, -2, -2, 2.5, -1, 1.96, 2.1, 2.2, -3, -3, -3, 4.5)
	f, topli := zbroji(dani)
	zeli := []Topao{NijeTopao, NijeTopao, NijeTopao, NijeTopao, TopaoPrvi, NijeTopao, NijeTopao, TopaoPrvi, TopaoDrugi,
		NijeTopao, NijeTopao, NijeTopao, TopaoVrlo}
	for i := range zeli {
		if topli[i] != zeli[i] {
			t.Errorf("dan %d (%v °C): %v, želim %v", i+1, dani[i].Temp, topli[i], zeli[i])
		}
	}
	if f[7] != 7 || f[8] != 0 || f[11] != 9 || f[12] != 0 {
		t.Errorf("zbroj: %v", f)
	}
	s := stanjePostaje(ZadanePostavke(), ZadanePostavke().Postaje[2], dani, dani[8].Datum)
	if s.Put[7].Topao != TopaoPrvi || s.Put[8].Topao != TopaoDrugi {
		t.Errorf("put ne nosi tople dane: %+v", s.Put[7:9])
	}
}
