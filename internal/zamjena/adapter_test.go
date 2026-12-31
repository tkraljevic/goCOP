package zamjena

import (
	"math"
	"strings"
	"testing"
)

func TestMjerenjeOstajeKakvoJest(t *testing.T) {
	u := mirna(40)
	o := srednja(t, probni(), u)
	for s, v := range u.Nizovi["srednja"] {
		if o.Vrijednosti[s] != v || o.Pogreska[s] != 0 || o.Izvor[s] != Izmjereno {
			t.Fatalf("sat %d: %v ± %v, %q", s, o.Vrijednosti[s], o.Pogreska[s], o.Izvor[s])
		}
	}
	if o.SutiSat != 0 {
		t.Errorf("letva mjeri, a piše da šuti %d h", o.SutiSat)
	}
}

func TestRupaSePopunjavaOdPrvogSata(t *testing.T) {
	u := mirna(40)
	brisi(u, "srednja", 30, 40)
	o := srednja(t, probni(), u)
	for s := 30; s < 40; s++ {
		blizu(t, "vrijednost", o.Vrijednosti[s], 100+float64(s))
	}
	if o.Izvor[30] != "nasuprotna" || o.Pogreska[30] != 1 || o.SutiSat != 10 {
		t.Errorf("izvor %q ± %v, šuti %d h", o.Izvor[30], o.Pogreska[30], o.SutiSat)
	}
	if !math.IsNaN(u.Nizovi["srednja"][30]) {
		t.Error("ulazni niz je promijenjen")
	}
}

// Zadnji izmjereni sat je 8 cm iznad onoga što zamjena kaže, a prosjek zadnjeg
// dana trećinu centimetra. Niz kreće od zadnjeg mjerenja i približava se
// prosjeku.
func TestNastavljaBezSkoka(t *testing.T) {
	u := mirna(40)
	u.Nizovi["srednja"][29] += 8
	brisi(u, "srednja", 30, 40)
	o := srednja(t, probni(), u)
	dan := 8.0 / 24
	blizu(t, "prvi sat", o.Vrijednosti[30], 130+dan+(8-dan)*0.5)
	blizu(t, "deseti sat", o.Vrijednosti[39], 139+dan+(8-dan)*math.Pow(0.5, 10))
}

func TestSljedecaZamjenaNastavljaOdPrethodne(t *testing.T) {
	p := probni()
	p.Prigusenje = 0.9
	u := mirna(60)
	brisi(u, "srednja", 30, 60)
	for s := 30; s < 60; s++ {
		u.Nizovi["nasuprotna"][s] += 6 // od početka šutnje nasuprotna je 6 cm viša
	}
	brisi(u, "nasuprotna", 40, 60)
	o := srednja(t, p, u)
	blizu(t, "zadnji sat nasuprotne", o.Vrijednosti[39], 139+6)
	blizu(t, "prvi sat sljedeće", o.Vrijednosti[40], 140+6*0.9)
	blizu(t, "drugi sat sljedeće", o.Vrijednosti[41], 141+6*0.81)
	if o.Izvor[39] != "nasuprotna" || o.Izvor[40] != "gornja i donja" || o.Pogreska[40] != 3 {
		t.Errorf("izvori %q i %q, ± %v", o.Izvor[39], o.Izvor[40], o.Pogreska[40])
	}
}

func TestZamjenaSamoKadJeTocnijaOdZadnjegMjerenja(t *testing.T) {
	p := probni()
	p.Letve[0].Zadrzano = []float64{0.5, 5, 50} // drugi sat 1, treći 1,5
	p.Letve[0].Zamjene = p.Letve[0].Zamjene[:1]
	u := mirna(40)
	brisi(u, "srednja", 30, 40)
	o := srednja(t, p, u)
	if !math.IsNaN(o.Vrijednosti[31]) || o.Izvor[31] != "" || !math.IsNaN(o.Pogreska[31]) {
		t.Errorf("drugi sat je popunjen: %v, %q", o.Vrijednosti[31], o.Izvor[31])
	}
	blizu(t, "treći sat", o.Vrijednosti[32], 132)
}

func TestZaNuzduSamoKadNemaDruge(t *testing.T) {
	u := mirna(50)
	brisi(u, "srednja", 30, 50)
	brisi(u, "nasuprotna", 30, 50)
	brisi(u, "donja", 40, 50)
	o := srednja(t, probni(), u)
	if o.Izvor[39] != "gornja i donja" || o.Izvor[40] != "pritoka" {
		t.Errorf("izvori %q i %q", o.Izvor[39], o.Izvor[40])
	}
	p := probni()
	p.Letve[0].Zamjene[1].Pogreska = jednaka(1000) // mjeri, ali griješi više od zadnjeg mjerenja
	if o := srednja(t, p, u); o.Izvor[39] != "" {
		t.Errorf("zamjena za nuždu uzeta je dok druga mjeri: %q", o.Izvor[39])
	}
}

// Nasuprotna u satu izdanja uvijek kasni sat. Taj sat daje sljedeća zamjena, od
// zadnjeg sata koji je stigao, a pogreška je zajednička.
func TestSatKojiJosNijeStigao(t *testing.T) {
	u := mirna(40)
	brisi(u, "srednja", 30, 40)
	for s := 30; s < 40; s++ {
		u.Nizovi["nasuprotna"][s] += 6
	}
	brisi(u, "nasuprotna", 39, 40)
	o := srednja(t, probni(), u)
	blizu(t, "predzadnji sat", o.Vrijednosti[38], 138+6)
	blizu(t, "sat izdanja", o.Vrijednosti[39], 139+3)
	blizu(t, "pogreška", o.Pogreska[39], math.Hypot(1, 3))
	if o.Izvor[39] != "gornja i donja" {
		t.Errorf("izvor %q", o.Izvor[39])
	}
}

// Za jedan sat točnije je ostaviti vrijednost, pa sat ostaje prazan: druga
// zamjena ne upada samo zato što prva kasni.
func TestSatKojiJosNijeStigaoOstajePrazan(t *testing.T) {
	p := probni()
	p.Letve[0].Zadrzano = []float64{2, 50, 500}
	u := mirna(40)
	brisi(u, "srednja", 30, 40)
	brisi(u, "nasuprotna", 39, 40)
	if o := srednja(t, p, u); !math.IsNaN(o.Vrijednosti[39]) {
		t.Errorf("sat izdanja je popunjen: %v iz %q", o.Vrijednosti[39], o.Izvor[39])
	}
}

// Šutnja je počela tek u satu koji nasuprotnoj još nije stigao.
func TestSutnjaPocinjeDokZamjenaKasni(t *testing.T) {
	u := mirna(40)
	brisi(u, "srednja", 39, 40)
	brisi(u, "nasuprotna", 39, 40)
	o := srednja(t, probni(), u)
	blizu(t, "sat izdanja", o.Vrijednosti[39], 139)
	if o.Izvor[39] != "gornja i donja" || o.Pogreska[39] != 3 {
		t.Errorf("izvor %q ± %v", o.Izvor[39], o.Pogreska[39])
	}
}

// Nasuprotna kasni dva sata, a letva je u zadnjem satu prije šutnje bila 8 cm
// viša: nastavlja se od tog mjerenja, ne od sata koji je nasuprotnoj stigao.
func TestSutnjaKracaOdKasnjenja(t *testing.T) {
	p := probni()
	p.Nizovi[1].KasniSat = 2
	u := mirna(40)
	u.Nizovi["srednja"][38] += 8
	brisi(u, "srednja", 39, 40)
	brisi(u, "nasuprotna", 38, 40)
	dan := 8.0 / 24
	blizu(t, "sat izdanja", srednja(t, p, u).Vrijednosti[39], 139+dan+(8-dan)*0.5)
}

// Između dva popunjena dijela zamjene nema, pa se drugi put ne može nastaviti
// od popunjenog niza nego ponovno od zadnjeg mjerenja.
func TestZamjenaPoslijePrekida(t *testing.T) {
	p := probni()
	p.Prigusenje, p.Letve[0].Zamjene = 0.99, p.Letve[0].Zamjene[:2]
	u := mirna(60)
	brisi(u, "srednja", 30, 60)
	for s := 30; s < 60; s++ {
		u.Nizovi["nasuprotna"][s] += 6
	}
	brisi(u, "nasuprotna", 35, 60)
	brisi(u, "donja", 40, 50)
	o := srednja(t, p, u)
	if o.Vrijednosti[39] < 139+5 || o.Izvor[45] != "" {
		t.Errorf("prije prekida %v, u prekidu %q", o.Vrijednosti[39], o.Izvor[45])
	}
	blizu(t, "poslije prekida", o.Vrijednosti[50], 150)
}

func TestSutnjaPocinjeDokSveZamjeneKasne(t *testing.T) {
	p := probni()
	p.Letve[0].Zamjene = p.Letve[0].Zamjene[:1]
	u := mirna(40)
	brisi(u, "srednja", 39, 40)
	brisi(u, "nasuprotna", 39, 40)
	if o := srednja(t, p, u); !math.IsNaN(o.Vrijednosti[39]) || o.Izvor[39] != "" {
		t.Errorf("sat izdanja je popunjen: %v iz %q", o.Vrijednosti[39], o.Izvor[39])
	}
}

// Nasuprotna ne mjeri već tri sata, dakle ne kasni nego šuti.
func TestSutnjaZamjeneNijeKasnjenje(t *testing.T) {
	u := mirna(40)
	brisi(u, "srednja", 30, 40)
	brisi(u, "nasuprotna", 37, 40)
	o := srednja(t, probni(), u)
	if o.Izvor[39] != "gornja i donja" || o.Pogreska[39] != 3 {
		t.Errorf("izvor %q ± %v", o.Izvor[39], o.Pogreska[39])
	}
}

func TestSatVidiSamoOnoPrijeSebe(t *testing.T) {
	dulji, kraci := mirna(60), mirna(45)
	for _, u := range []Ulaz{dulji, kraci} {
		brisi(u, "srednja", 30, len(u.Nizovi["srednja"]))
	}
	a, b := srednja(t, probni(), dulji), srednja(t, probni(), kraci)
	for s := range b.Vrijednosti {
		blizu(t, "isti sat u duljem i kraćem nizu", a.Vrijednosti[s], b.Vrijednosti[s])
	}
}

func TestStareRupeOstaju(t *testing.T) {
	p := probni()
	p.PuniOd = "2020-02-12" // 1008. sat 2020. godine, a ulaz počinje u 1000.
	u := mirna(20)
	brisi(u, "srednja", 5, 20)
	o := srednja(t, p, u)
	if !math.IsNaN(o.Vrijednosti[7]) || math.IsNaN(o.Vrijednosti[8]) {
		t.Errorf("prije zadanog dana %v, od njega %v", o.Vrijednosti[7], o.Vrijednosti[8])
	}
}

func TestLetvaBezIjednogMjerenja(t *testing.T) {
	u := mirna(20)
	brisi(u, "srednja", 0, 20)
	if o := srednja(t, probni(), u); o.SutiSat != -1 || !math.IsNaN(o.Vrijednosti[19]) {
		t.Errorf("šuti %d h, vrijednost %v", o.SutiSat, o.Vrijednosti[19])
	}
}

func TestNulaKojaZnaciRupu(t *testing.T) {
	p := probni()
	p.Nizovi[0].NulaJeRupa = true
	u := mirna(40)
	u.Nizovi["srednja"][39] = 0
	blizu(t, "sat s nulom", srednja(t, p, u).Vrijednosti[39], 139)
}

// Nasuprotna je u rukavcu koji pri niskoj vodi ostane na suhom.
func TestIspodNajnizeRazineLetvaNeMjeri(t *testing.T) {
	granica := 165.0
	p := probni()
	p.Nizovi[1].NajnizaRazina = &granica
	u := mirna(40)
	brisi(u, "srednja", 34, 40)
	o := srednja(t, p, u)
	if o.Izvor[34] != "gornja i donja" {
		t.Errorf("na 164 cm uzeta je %q", o.Izvor[34])
	}
	p.Letve[0].Zamjene[0].Naziv = "viša voda"
	u = mirna(80)
	brisi(u, "srednja", 70, 80)
	if o := srednja(t, p, u); o.Izvor[70] != "viša voda" {
		t.Errorf("na 200 cm uzeta je %q", o.Izvor[70])
	}
}

func TestPogreskaPoTrajanju(t *testing.T) {
	trajanja, pogreska := []int{2, 4, 10}, []float64{1, 3, 6}
	for sati, treba := range map[int]float64{1: 1, 2: 1, 3: 2, 4: 3, 6: 4, 10: 6, 500: 6} {
		blizu(t, "pogreška", poTrajanju(trajanja, pogreska, sati), treba)
	}
}

func TestPremosti(t *testing.T) {
	n := math.NaN()
	o := premosti([]float64{n, 1, n, n, 4, n, n, n, 8, n}, 3)
	for i, v := range []float64{n, 1, 2, 3, 4, n, n, n, 8, n} {
		blizu(t, "premošćeni niz", o[i], v)
	}
}

func TestUlazMoraBitiPotpun(t *testing.T) {
	for ime, x := range map[string]struct {
		kvari  func(Ulaz)
		poruka string
	}{
		"nema niza":  {func(u Ulaz) { delete(u.Nizovi, "donja") }, "nema niza donja"},
		"kraći niz":  {func(u Ulaz) { u.Nizovi["donja"] = u.Nizovi["donja"][1:] }, "niz donja ima 39 sati"},
		"beskonačan": {func(u Ulaz) { u.Nizovi["donja"][3] = math.Inf(1) }, "beskonačan"},
		"prazni": {func(u Ulaz) {
			for ime := range u.Nizovi {
				u.Nizovi[ime] = nil
			}
		}, "prazni"},
	} {
		t.Run(ime, func(t *testing.T) {
			u := mirna(40)
			x.kvari(u)
			if _, err := adapter(t, probni()).Popuni(u); err == nil || !strings.Contains(err.Error(), x.poruka) {
				t.Fatalf("greška je %v, a treba spomenuti %q", err, x.poruka)
			}
		})
	}
}
