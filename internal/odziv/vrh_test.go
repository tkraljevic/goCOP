package odziv

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// samoPritok je model u kojem pritok ima zadani vrh, a ostali vrhovi rastu kao
// u model. Satni dio bez posebnih koeficijenata drži zadnju vrijednost, 89.
func samoPritok(t *testing.T, v Vrh) *Model {
	t.Helper()
	v.Letva = "pritok"
	if v.Satni.PoSatu == nil {
		v.Satni = stalniPomak(0, len(v.dnevneTezine()))
	}
	return model(t, func(p *Parametri) {
		p.Tlo = primjer().Tlo
		p.Vrhovi[1] = v
	})
}

func (v Vrh) dnevneTezine() []float64 {
	if v.Dnevni == nil {
		return nil
	}
	return []float64{1}
}

// stalniPomak je satni dio bez značajki, koji svaki sat dosega diže za isto. Uz
// dnevni dio srednjak drugog dana posve prelazi na njega.
func stalniPomak(pomak float64, dnevnih int) Regresija {
	s := RegresijaSata{Sredine: []float64{}, Odstupanja: []float64{}, Koeficijenti: jednaka(48, 1, pomak)}
	if dnevnih > 0 {
		s.Tezine = []float64{1}
	}
	return Regresija{PoSatu: []RegresijaSata{s}}
}

func srednjakSati(y []float64, od, do int) float64 {
	z := 0.0
	for _, v := range y[od : do+1] {
		z += v / float64(do-od+1)
	}
	return z
}

// Zadnja 24 sata pritoka idu od 66 do 89, pa im je srednjak 77,5.
const srednjakPritoka = 77.5

func TestOblikDanaProduljujeDnevniHod(t *testing.T) {
	g := stalniPomak(0, 0)
	g.OblikDana, g.PoSatu[0].Oblik = 2, jednaka(1, 48, 1)[0]
	m := samoPritok(t, Vrh{Satni: g})
	val := func(i int) float64 { return 60 + float64((i+5)%24) }
	u := ulaz()
	for i := range povijest {
		u.Nizovi["pritok"][i] = val(i)
	}
	prati(t, racunaj(t, m, u)["pritok"], val)
	// Dva sata bez ijedne vrijednosti u oba dana nemaju hoda.
	prazni(u.Nizovi["pritok"], 20, 22)
	r, err := m.noviRacun(u)
	if err != nil {
		t.Fatal(err)
	}
	r.niz["pritok"][20], r.niz["pritok"][21] = nan, nan
	hod := polaziste{r: r, letva: "pritok", y: r.niz["pritok"], mjesto: povijest - 1}.oblikDana(2)
	if hod[4] != 0 || hod[5] != 0 || hod[6] != val(22)-val(39) || hod[23] != 0 {
		t.Errorf("hod je %v", hod)
	}
}

func dnevniPrimjer(ispod, iznad float64) *Dnevni {
	z := func(stalno float64) [][]float64 { return [][]float64{{stalno, 0, 0}, {stalno, 0, 0}} }
	return &Dnevni{Razina: "z", LomoviSat: []int{24, 36},
		Znacajke: []Znacajka{
			{Ime: "z", Mjerilo: 1, Clanovi: []Clan{{Niz: "pritok", SrednjakSat: 24, Korijen: true, Tezina: 1}}},
			{Ime: "gore", Skupina: "izvor", Mjerilo: 1, Clanovi: []Clan{{Niz: "izvor", SrednjakSat: 1, Tezina: 1}}},
		},
		PoSatu: []DnevniSata{{Granica: 9, Ispod: z(ispod), Iznad: z(iznad)}}}
}

func ulazSUzvodnima() Ulaz {
	u := ulaz()
	u.Nizovi["izvor"], u.Nizovi["elektrana"] = jednaka(1, povijest, 9)[0], jednaka(1, povijest, 7)[0]
	return u
}

func TestDnevniDioPrivlaciSrednjakDana(t *testing.T) {
	v := Vrh{Uzvodne: []Uzvodna{{Niz: "izvor"}}, Dnevni: dnevniPrimjer(1, -100)}
	m := samoPritok(t, v)
	x := racunaj(t, m, ulazSUzvodnima())["pritok"].Vrijednosti
	treba := math.Pow(math.Sqrt(srednjakPritoka)+1, 2) // ispod granice
	if a, b := srednjakSati(x, 1, 24), srednjakSati(x, 25, 48); math.Abs(a-89) > 1e-9 || math.Abs(b-treba) > 1e-9 {
		t.Errorf("srednjaci dana su %g i %g, a trebaju 89 i %g", a, b, treba)
	}
	if k := x[48]; k != x[36] || math.Abs(x[30]-(89+k)/2) > 1e-9 {
		t.Errorf("između 24. i 36. sata popravak nije pravac: %g %g %g", x[24], x[30], k)
	}
	u := ulazSUzvodnima() // iznad granice pada na nulu
	for i := range povijest {
		u.Nizovi["pritok"][i] += 30
	}
	if b := srednjakSati(racunaj(t, m, u)["pritok"].Vrijednosti, 25, 48); math.Abs(b) > 1e-9 {
		t.Errorf("iznad granice srednjak drugog dana je %g, a treba 0", b)
	}
	u = ulazSUzvodnima() // bez uzvodne i dopune ostaje satni dio
	prazni(u.Nizovi["izvor"], 0, povijest)
	if o := racunaj(t, m, u)["pritok"]; o.Vrijednosti[48] != 89 || o.Napomena != "vrh pritok računa se bez podataka uzvodnih postaja: izvor" {
		t.Errorf("bez dnevnog dijela zadnji sat je %g, napomena %q", o.Vrijednosti[48], o.Napomena)
	}
}

func TestLomoviMorajuOdreditiSveDane(t *testing.T) {
	if _, err := hodPopravka([]int{0, 1, 2}, 72); err == nil || !strings.Contains(err.Error(), "ne određuju popravak svih dana") {
		t.Errorf("greška je %v", err)
	}
	hod, err := hodPopravka([]int{24, 36, 60}, 72)
	if err != nil {
		t.Fatal(err)
	}
	for dan, zeljeni := range [][]float64{{1, 0}, {0, 1}} {
		for j, treba := range zeljeni {
			z := 0.0
			for h := (dan + 1) * 24; h < (dan+2)*24; h++ {
				z += hod[h][j] / 24
			}
			if math.Abs(z-treba) > 1e-12 {
				t.Errorf("srednjak %d. dana za pomak %d je %g, a treba %g", dan+2, j, z, treba)
			}
		}
	}
}

func TestVelikaVodaPrelaziNaDrugiRacun(t *testing.T) {
	uz := func(niz string, pomak float64) Regresija {
		g := stalniPomak(pomak, 0)
		g.Znacajke = []Znacajka{{Ime: niz, Skupina: niz, Mjerilo: 1, Clanovi: []Clan{{Niz: niz, SrednjakSat: 1, Tezina: 1}}}}
		g.PoSatu[0].Sredine, g.PoSatu[0].Odstupanja, g.PoSatu[0].Koeficijenti = []float64{0}, []float64{1}, jednaka(48, 2, 0)
		for h := range 48 {
			g.PoSatu[0].Koeficijenti[h][0] = pomak
		}
		return g
	}
	for ime, x := range map[string]struct {
		od       float64
		kvari    func(u Ulaz)
		treba    float64
		napomena string
	}{
		"obična voda":             {80, func(Ulaz) {}, 89, ""},
		"prijelaz":                {srednjakPritoka - 2.5, func(Ulaz) {}, 89 + 0.25*10, "bez izvor, jer"},
		"velika voda":             {60, func(Ulaz) {}, 99, "bez izvor, jer"},
		"elektrana javlja nule":   {60, func(u Ulaz) { copy(u.Nizovi["elektrana"], make([]float64, povijest)) }, 109, ""},
		"kratka rupa drži zadnju": {60, func(u Ulaz) { prazni(u.Nizovi["elektrana"], 34, 40); prazni(u.Nizovi["izvor"], 0, 40) }, 99, ""},
		"nijedna ne mjeri":        {60, func(u Ulaz) { prazni(u.Nizovi["elektrana"], 0, 40); prazni(u.Nizovi["izvor"], 0, 40) }, 89, ""},
	} {
		m := samoPritok(t, Vrh{Uzvodne: []Uzvodna{{Niz: "izvor", RitamElektrane: true}, {Niz: "elektrana", RitamElektrane: true}},
			VelikaVoda: &VelikaVoda{Od: x.od, Do: x.od + 10, Racuni: []Regresija{uz("elektrana", 10), uz("izvor", 20)}}})
		u := ulazSUzvodnima()
		x.kvari(u)
		o := racunaj(t, m, u)
		if v := o["pritok"].Vrijednosti; math.Abs(v[48]-x.treba) > 1e-9 {
			t.Errorf("%s: %g, a treba %g", ime, v[48], x.treba)
		}
		if n := o["pritok"].Napomena; !strings.Contains(n, x.napomena) || (n == "") != (x.napomena == "") || o["donja"].Napomena != "" {
			t.Errorf("%s: napomena %q, donja %q", ime, n, o["donja"].Napomena)
		}
	}
}

// Zaliha je na početku 26. 9. bila 50 mm. Tog je dana palo 2 mm, a tlo je bilo
// puno četvrtinu (0,5²), pa je upilo 1,5 mm; isparilo je 2 mm puta 51,5/70.
func TestStanjeTla(t *testing.T) {
	danas := math.Pow((51.5-2*51.5/70)/100, 2)
	z := func(ime string, prije int, clanovi ...Clan) Znacajka {
		return Znacajka{Ime: ime, Mjerilo: 1, Clanovi: clanovi, Tlo: &TloZnacajke{Niz: "kisa_x", PrijeDana: prije, Sredina: 0.1}}
	}
	g := stalniPomak(0, 0)
	g.Znacajke = []Znacajka{z("sad", 0), z("jucer", 1), z("uz_kisu", 0, Clan{Niz: "kisa_x", PomakSat: -24, SrednjakSat: 1, Tezina: 2})}
	g.PoSatu[0].Sredine, g.PoSatu[0].Odstupanja, g.PoSatu[0].Koeficijenti = make([]float64, 3), []float64{1, 1, 1}, jednaka(48, 4, 0)
	m := samoPritok(t, Vrh{Satni: g})
	r, err := m.noviRacun(ulaz())
	if err != nil {
		t.Fatal(err)
	}
	q := polaziste{r: r, letva: "pritok", y: r.niz["pritok"], mjesto: povijest - 1}
	x, _ := q.znacajke(g.Znacajke, nil)
	usporedi(t, "tlo", x, []float64{danas - 0.1, 0.25 - 0.1, (danas - 0.1) * 2 * 3})

	u := ulaz()
	u.ProsjecnoTlo = true
	if q.r, err = m.noviRacun(u); err != nil {
		t.Fatal(err)
	}
	x, _ = q.znacajke(g.Znacajke, nil)
	usporedi(t, "prosječno tlo", x, []float64{0, 0, 0})
	q.r = r

	g.Znacajke = []Znacajka{z("prerano", 2)}
	if _, razlog := q.znacajke(g.Znacajke, nil); razlog != "stanje tla (kisa_x) nije poznato" {
		t.Errorf("razlog je %q", razlog)
	}
	for _, od := range []string{"1972-09-20", "1972-10-20"} {
		m := model(t, func(p *Parametri) { p.Tlo = primjer().Tlo; p.Tlo[0].Od = od })
		if _, err := m.Racunaj(ulaz()); err == nil || !strings.Contains(err.Error(), "a nizovi taj dan ne pokrivaju") {
			t.Errorf("tlo od %s: greška je %v", od, err)
		}
	}
}

func TestTloOstajeUGranicama(t *testing.T) {
	r := &racun{sat: 24 * 1002, n: 96, mjereno: map[string][]float64{"k": jednaka(1, 96, 500)[0]}}
	z, err := r.stanjeTla(tlo{Tlo: Tlo{Niz: "k", Kapacitet: 100, Zaliha: 10, Isparavanje: jednaka(1, 366, 1)[0]}, od: 999})
	if err != nil || len(z.puno) != 4 || z.puno[3] != 1 {
		t.Errorf("tlo je puno %v, greška %v", z.puno, err)
	}
	r.mjereno["k"][47] = nan // kiša je poznata tek od drugog sata dana
	z, err = r.stanjeTla(tlo{Tlo: Tlo{Niz: "k", Kapacitet: 100, Zaliha: 10, Isparavanje: jednaka(1, 366, 1)[0]}, od: 999})
	if err != nil || z.puno[1] != 1 {
		t.Errorf("poslije dana s kišom tlo je puno %v, greška %v", z.puno, err)
	}
	r.mjereno["k"] = praznine(96) // bez podatka o kiši dan je suh
	z, err = r.stanjeTla(tlo{Tlo: Tlo{Niz: "k", Kapacitet: 100, Zaliha: 10, Isparavanje: jednaka(1, 366, 700)[0]}, od: 999})
	if err != nil || z.puno[1] != 0 {
		t.Errorf("tlo se nije isušilo: %v, greška %v", z.puno, err)
	}
}

// Cijeli primjer, sa svim dijelovima odjednom, mora dati potpunu prognozu i
// točne brojčane vrijednosti na stalnom ulazu.
//
// Za stalni ulaz (gornja=100, kisa_x=36, izvor=0, elektrana=1, Kisa={2,0}):
//   - umjerena prognoza kiše je {2, 1}, a tlo 27. 9. ima zalihu 50+36×0,75−2=75
//     pa je puno = 0,75² = 0,5625 (tlo − 0,2 = 0,3625)
//   - gornja: (0−0)/5=0, (2−2)/3=0 → stalno 100 + 0,1 = 100,1 (h=1..48)
//   - srednja (u povijesti 136): 136 (h=0..2), 136,1 (h=3..23), 102,1 (h=24..47), 101,1 (h=48)
//   - obična voda (pritok=36, donja=154): satni pritok je 36+0,1×(1+2)=36,3 (h=1..24),
//     dnevni dio (ispod granice 7) daje (6+0,02×(1+6+1+0,3625))² = 38,0349725625, pa je
//     srednjak 2. dana uz težinu 0,5 jednak 37,16748628125; donja je 154,25 (h=4..24),
//     a srednjak 2. dana donje je 102,1 + 0,5×37,16748628125 = 120,683743140625
//   - velika voda (pritok=100): uključuje elektranu, pa je satni pritok 100+0,1×(1+2+1)=100,4,
//     a dnevni dio (iznad 7) daje (10+0,03×(1+10+1+0,3625))² = 107,555048265625 → srednjak 103,9775241328125
func TestCijeliPrimjer(t *testing.T) {
	m, err := pripremi(primjer())
	if err != nil {
		t.Fatal(err)
	}
	for ime, x := range racunaj(t, m, ulazSUzvodnima()) {
		if x.Razlog != "" || x.Napomena != "" || koliko(x.Vrijednosti) != 49 {
			t.Errorf("%s: %d sati, razlog %q, napomena %q", ime, koliko(x.Vrijednosti), x.Razlog, x.Napomena)
		}
	}

	stalniUlaz := func(pritokV float64) Ulaz {
		u := Ulaz{Sat: satIzdanja, Nizovi: map[string][]float64{}, Kisa: map[string][]float64{"kisa_x": {2, 0}}}
		for ime, v := range map[string]float64{
			"gornja": 100, "srednja": 136, "donja": 136 + 0.5*pritokV,
			"pritok": pritokV, "izvor": 0, "elektrana": 1, "kisa_x": 36,
		} {
			u.Nizovi[ime] = jednaka(1, povijest, v)[0]
		}
		return u
	}

	o := racunaj(t, m, stalniUlaz(36))
	usporedi(t, "gornja", []float64{o["gornja"].Vrijednosti[0], o["gornja"].Vrijednosti[1], o["gornja"].Vrijednosti[48]}, []float64{100, 100.1, 100.1})
	usporedi(t, "srednja", []float64{o["srednja"].Vrijednosti[2], o["srednja"].Vrijednosti[3], o["srednja"].Vrijednosti[24], o["srednja"].Vrijednosti[47], o["srednja"].Vrijednosti[48]},
		[]float64{136, 136.1, 102.1, 102.1, 101.1})
	usporedi(t, "pritok (obična voda)", []float64{o["pritok"].Vrijednosti[1], o["pritok"].Vrijednosti[24], srednjakSati(o["pritok"].Vrijednosti, 25, 48)},
		[]float64{36.3, 36.3, 37.16748628125})
	usporedi(t, "donja", []float64{o["donja"].Vrijednosti[1], o["donja"].Vrijednosti[4], o["donja"].Vrijednosti[24], srednjakSati(o["donja"].Vrijednosti, 25, 48)},
		[]float64{154.15, 154.25, 154.25, 120.683743140625})

	vel := racunaj(t, m, stalniUlaz(100))["pritok"].Vrijednosti
	usporedi(t, "pritok (velika voda)", []float64{vel[1], vel[24], srednjakSati(vel, 25, 48)}, []float64{100.4, 100.4, 103.9775241328125})
}

// Regresija pritoka u satu u kojem stane daje njegov pravi rast, pa i izdanje bez
// zadnjih sati mora dati isto što i potpuno.
func TestVrhKojiKasniKreceOdZadnjegSata(t *testing.T) {
	kasni := func(p *Parametri) {
		v := &p.Vrhovi[1]
		v.StarostSat = 3
		v.Satni = stalniPomak(0, 0)
		s := v.Satni.PoSatu[0]
		v.Satni.PoSatu = nil
		for sat := range danSati {
			x := s
			x.SatUTC, x.Koeficijenti = sat, jednaka(48, 1, 0)
			for h := range x.Koeficijenti {
				x.Koeficijenti[h][0] = float64(h + 1)
			}
			v.Satni.PoSatu = append(v.Satni.PoSatu, x)
		}
	}
	m := model(t, kasni)
	for sati := range 4 {
		u := ulaz()
		prazni(u.Nizovi["pritok"], povijest-sati, povijest)
		o := racunaj(t, m, u)
		prati(t, o["pritok"], pritok)
		prati(t, o["donja"], donja)
		if n := o["pritok"].Napomena + o["donja"].Napomena; n != "" || o["pritok"].SutiSat != sati {
			t.Errorf("bez %d h: napomena %q, šuti %d h", sati, n, o["pritok"].SutiSat)
		}
	}
	u := ulaz()
	prazni(u.Nizovi["pritok"], povijest-4, povijest)
	o := racunaj(t, m, u)
	if x := o["pritok"]; x.Vrijednosti[48] != pritok(35) || !strings.Contains(x.Napomena, "drži zadnju vrijednost: zadnja vrijednost vrha stara je 4 h") || o["donja"].Napomena != x.Napomena {
		t.Errorf("prestar podatak: %g, napomena %q, donja %q", x.Vrijednosti[48], x.Napomena, o["donja"].Napomena)
	}
}

// Polazni sat je u danu prije izdanja: kiša koja je dotad u nizu već pala, prvi je
// dan značajke, a prognoza dolazi tek za njim.
func TestPolazakIzPrethodnogDana(t *testing.T) {
	g := stalniPomak(0, 0)
	g.Znacajke = []Znacajka{
		{Ime: "danas", Mjerilo: 1, Clanovi: []Clan{{Niz: "kisa_x", PomakSat: -24, SrednjakSat: 1, Tezina: 1}}},
		{Ime: "sutra", Mjerilo: 1, Clanovi: []Clan{{Niz: "kisa_x", PomakSat: -48, SrednjakSat: 1, Tezina: 1}}},
	}
	g.PoSatu[0].SatUTC, g.PoSatu[0].Sredine, g.PoSatu[0].Odstupanja, g.PoSatu[0].Koeficijenti = 22, []float64{0, 0}, []float64{1, 1}, jednaka(48, 3, 0)
	for h := range 48 {
		g.PoSatu[0].Koeficijenti[h] = []float64{0, 1, 100}
	}
	m := samoPritok(t, Vrh{Satni: g, StarostSat: 2})
	u := ulaz()
	prazni(u.Nizovi["pritok"], povijest-2, povijest)
	x := racunaj(t, m, u)["pritok"]
	if treba := pritok(37) + kisa(39) + 100*3; x.Vrijednosti[0] != treba || x.Vrijednosti[48] != treba {
		t.Errorf("prognoza je %g i %g, a treba %g", x.Vrijednosti[0], x.Vrijednosti[48], treba)
	}
	u.Sat += 5 // polazni sat tada nije onaj za koji je model učen
	if n := racunaj(t, m, u)["pritok"].Napomena; !strings.Contains(n, "nije učen za prognozu od 3 h") {
		t.Errorf("napomena je %q", n)
	}
}

func TestProdulji(t *testing.T) {
	y := make([]float64, 26)
	for i := range y {
		y[i] = float64(i + (i%24)*(i%24))
	}
	o := produlji(slices.Clone(y), 3)
	usporedi(t, "produljenje", o, append(y, 26+4, 27+9, 28+16))
}

// Dulja rupa u prošlosti vrha premošćuje se samo za značajke.
func TestDugaRupaPremosceneSamoZaZnacajke(t *testing.T) {
	for premosti, ima := range map[int]bool{0: false, 5: false, 6: true} {
		m := model(t, func(p *Parametri) { p.Vrhovi[1].PremostiSat = premosti })
		u := ulaz()
		prazni(u.Nizovi["pritok"], 34, 39) // razmak mjerenja je 6 h, a niz premošćuje 4 h
		x := racunaj(t, m, u)["pritok"]
		if ima != (x.Napomena == "") || ima != (x.Vrijednosti[48] == pritok(87)) {
			t.Errorf("premošćivanje %d h: zadnji sat %g, napomena %q", premosti, x.Vrijednosti[48], x.Napomena)
		}
		if y := m; y.nizovi["pritok"].PremostiSat != 4 {
			t.Error("niz u ostatku lanca ne smije se mijenjati")
		}
	}
}

// Učen je samo račun za obje elektrane, a mjeri jedna: ostaje prvi račun, uz
// napomenu. Isto vrijedi i kad je vrh rezervni.
func TestSkupElektranaKojiNijeUcen(t *testing.T) {
	g := stalniPomak(10, 0)
	for _, niz := range []string{"izvor", "elektrana"} {
		g.Znacajke = append(g.Znacajke, Znacajka{Ime: niz, Skupina: niz, Mjerilo: 1, Clanovi: []Clan{{Niz: niz, SrednjakSat: 1, Tezina: 1}}})
	}
	g.PoSatu[0].Sredine, g.PoSatu[0].Odstupanja, g.PoSatu[0].Koeficijenti = []float64{0, 0}, []float64{1, 1}, jednaka(48, 3, 0)
	v := Vrh{Letva: "srednja", Satni: stalniPomak(0, 0), Uzvodne: []Uzvodna{{Niz: "izvor", RitamElektrane: true}, {Niz: "elektrana", RitamElektrane: true}},
		VelikaVoda: &VelikaVoda{Od: 1, Do: 2, Racuni: []Regresija{g}}}
	m := model(t, func(p *Parametri) {
		p.RezervniVrhovi = []Vrh{v}
		v.Letva = "pritok"
		p.Vrhovi[1] = v
	})
	u := ulazSUzvodnima()
	prazni(u.Nizovi["izvor"], 0, 40)
	prazni(u.Nizovi["gornja"], 0, 40) // srednja tada nema čvor, nego vrh
	o := racunaj(t, m, u)
	for _, ime := range []string{"pritok", "srednja"} {
		x := o[ime]
		if treba := "velika voda na vrhu " + ime + " računa se bez elektrana, jer"; !strings.Contains(x.Napomena, treba) || x.Vrijednosti[48] != x.Vrijednosti[0] {
			t.Errorf("%s: napomena %q, prognoza %g", ime, x.Napomena, x.Vrijednosti[48])
		}
	}

	// Kad istu elektranu čita i dnevni dio, obje napomene stoje jedna za drugom.
	m = model(t, func(p *Parametri) {
		dnevni := v
		dnevni.Dnevni = dnevniPrimjer(1, -100)
		dnevni.Satni = stalniPomak(0, len(dnevni.dnevneTezine()))
		velika := g
		velika.PoSatu = slices.Clone(g.PoSatu)
		velika.PoSatu[0].Tezine = []float64{1}
		dnevni.VelikaVoda = &VelikaVoda{Od: 1, Do: 2, Racuni: []Regresija{velika}}
		p.Vrhovi[1], p.Tlo = dnevni, primjer().Tlo
	})
	if n := racunaj(t, m, u)["pritok"].Napomena; !strings.HasPrefix(n, "vrh pritok računa se bez podataka uzvodnih postaja: izvor; velika voda na vrhu pritok") {
		t.Errorf("napomena je %q", n)
	}

	// Elektrana koju ne čita nijedan račun nije izostavljena, pa napomene nema.
	m = model(t, func(p *Parametri) {
		v.VelikaVoda = &VelikaVoda{Od: 1, Do: 2, Racuni: []Regresija{stalniPomak(3, 0)}}
		p.Vrhovi[1] = v
	})
	if n := racunaj(t, m, u)["pritok"].Napomena; n != "" {
		t.Errorf("napomena je %q, a treba biti prazna", n)
	}
}
