package odziv

import (
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	satIzdanja = 24 * 1000 // ponoć UTC
	povijest   = 40        // sati u nizovima; izdanje je na 39. mjestu
)

// Na 39. mjestu je izdanje. Gornja raste 2 u satu, a pritok 1. Srednja je
// gornja prije 2 sata + kiša + 30, a donja srednja prije sat + pola pritoka − 10.
func gornja(i int) float64  { return 100 + 2*float64(i) }
func pritok(i int) float64  { return 50 + float64(i) }
func kisa(i int) float64    { return float64((satIzdanja-39+i)/24 - 998) } // danas 2, sutra 3
func srednja(i int) float64 { return gornja(i-2) + kisa(i) + 30 }
func donja(i int) float64   { return srednja(i-1) + 0.5*pritok(i) - 10 }

// model su parametri primjera bez dnevnog dijela, s regresijama vrhova koje na
// tim nizovima daju upravo njihov rast: 3 sata prije vrh je bio za 3 rasta
// niži, a sutrašnja kiša je za jedan veća od sredine.
func model(t *testing.T, kvari func(p *Parametri)) *Model {
	t.Helper()
	p := primjer()
	p.Tlo = nil
	for i, rast := range []float64{2, 1} {
		v := &p.Vrhovi[i]
		*v = Vrh{Letva: v.Letva, Dno: v.Dno, Satni: primjerRegresije(v.Letva)}
		k := v.Satni.PoSatu[0].Koeficijenti
		for h := range k {
			r := rast * float64(h+1)
			k[h] = []float64{0.5 * r, 0.3 * r / (3 * rast / 5), 0.2 * r / (1. / 3)}
		}
	}
	if kvari != nil {
		kvari(p)
	}
	m, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// bezPopune ostavlja samo glavne čvorove.
func bezPopune(p *Parametri) {
	p.Popuna, p.RezervniVrhovi, p.Lanac[0].Rezerve = nil, nil, nil
}

func ulaz() Ulaz {
	u := Ulaz{Sat: satIzdanja, Nizovi: map[string][]float64{}, Kisa: map[string][]float64{"kisa_x": {3, (4. - 1) / 0.8}}}
	for ime, f := range map[string]func(i int) float64{"gornja": gornja, "srednja": srednja, "donja": donja, "pritok": pritok, "kisa_x": kisa} {
		y := make([]float64, povijest)
		for i := range y {
			y[i] = f(i)
		}
		u.Nizovi[ime] = y
	}
	return u
}

func racunaj(t *testing.T, m *Model, u Ulaz) map[string]Ishod {
	t.Helper()
	ishodi, err := m.Racunaj(u)
	if err != nil {
		t.Fatal(err)
	}
	o := map[string]Ishod{}
	for _, x := range ishodi {
		if len(x.Vrijednosti) != m.Doseg()+1 {
			t.Fatalf("%s ima %d sati prognoze", x.Letva, len(x.Vrijednosti))
		}
		o[x.Letva] = x
	}
	return o
}

func prati(t *testing.T, x Ishod, treba func(sat int) float64) {
	t.Helper()
	for h, v := range x.Vrijednosti {
		if math.Abs(v-treba(39+h)) > 1e-9 {
			t.Fatalf("%s, %d. sat: %g, a treba %g", x.Letva, h, v, treba(39+h))
		}
	}
	if x.Razlog != "" {
		t.Errorf("%s ima cijelu prognozu, a razlog je %q", x.Letva, x.Razlog)
	}
}

func TestLanacNosiValINepromijenjenPomak(t *testing.T) {
	m := model(t, nil)
	o := racunaj(t, m, ulaz())
	for ime, f := range map[string]func(i int) float64{"gornja": gornja, "pritok": pritok, "srednja": srednja, "donja": donja} {
		prati(t, o[ime], f)
	}
	if d, g := o["donja"].Izvor, o["gornja"].Izvor; len(d) != 49 || d[48] != "donja" || g[48] != IzvorVrh {
		t.Errorf("donja je iz %q, a gornja iz %q", d, g)
	}
}

func TestLetvaKojaKratkoSuti(t *testing.T) {
	m := model(t, nil)
	u := ulaz()
	for s := 35; s < 40; s++ {
		u.Nizovi["srednja"][s] = nan
	}
	u.Nizovi["srednja"][20] = nan // zatvorena rupa ne smije smetati nizvodnoj
	o := racunaj(t, m, u)
	prati(t, o["srednja"], srednja) // sat izdanja dolazi iz plohe
	prati(t, o["donja"], donja)
}

func TestKadPrognozeNema(t *testing.T) {
	m := model(t, func(p *Parametri) { bezPopune(p); p.Cvorovi[0].Uvjetni = nil })
	for ime, x := range map[string]struct {
		kvari          func(u Ulaz)
		razlog         string
		ima, imaDonja  int // sati koji imaju vrijednost
		razlogNizvodne string
	}{
		"letva šuti predugo":       {func(u Ulaz) { prazni(u.Nizovi["srednja"], 34, 40) }, "letva nema mjerenja u zadnjih 5 h", 0, 1, "prognoza ulaza nije potpuna"},
		"letva nikad nije mjerila": {func(u Ulaz) { prazni(u.Nizovi["srednja"], 0, 40) }, "letva nema mjerenja", 0, 0, "ulaz čvora ima rupu"},
		"ulaz ima dugu rupu":       {func(u Ulaz) { prazni(u.Nizovi["gornja"], 27, 40) }, "zadnjih 10 h nema ostatka", 0, 1, "prognoza ulaza nije potpuna"},
		"kiše nema za drugi dan":   {func(u Ulaz) { u.Kisa["kisa_x"][1] = nan }, "prognoza ulaza nije potpuna", 48, 48, "prognoza ulaza nije potpuna"},
	} {
		u := ulaz()
		x.kvari(u)
		o := racunaj(t, m, u)
		if s := o["srednja"]; !strings.Contains(s.Razlog, x.razlog) || koliko(s.Vrijednosti) != x.ima {
			t.Errorf("%s: %d sati, razlog %q", ime, koliko(s.Vrijednosti), s.Razlog)
		}
		if d := o["donja"]; !strings.Contains(d.Razlog, x.razlogNizvodne) || koliko(d.Vrijednosti) != x.imaDonja {
			t.Errorf("%s: donja %d sati, razlog %q", ime, koliko(d.Vrijednosti), d.Razlog)
		}
	}
}

func TestVrhBezPrognozeDrziZadnjuVrijednost(t *testing.T) {
	for napomena, kvari := range map[string]func(u *Ulaz){
		"prognoza kiše nije potpuna":               func(u *Ulaz) { u.Kisa = nil },
		"zadnja vrijednost vrha stara je 2 h":      func(u *Ulaz) { prazni(u.Nizovi["pritok"], 38, 40) },
		"model vrha nije učen za prognozu od 12 h": func(u *Ulaz) { u.Sat += 12 },
		"niz pritok ima rupu u zadnjim danima":     func(u *Ulaz) { prazni(u.Nizovi["pritok"], 32, 39) },
	} {
		u := ulaz()
		kvari(&u)
		o := racunaj(t, model(t, nil), u)
		x, zadnje := o["pritok"], u.Nizovi["pritok"][zadnjeMjerenje(u.Nizovi["pritok"])]
		if x.Vrijednosti[0] != zadnje || x.Vrijednosti[48] != zadnje || x.Razlog != "" || !strings.Contains(x.Napomena, "vrh pritok drži zadnju vrijednost: "+napomena) {
			t.Errorf("%s: %v, razlog %q, napomena %q", napomena, x.Vrijednosti, x.Razlog, x.Napomena)
		}
		if n := o["donja"].Napomena; !strings.Contains(n, "drži zadnju vrijednost") {
			t.Errorf("%s: donja ne kaže da vrh drži zadnju vrijednost, nego %q", napomena, n)
		}
	}
	u := ulaz()
	prazni(u.Nizovi["pritok"], 0, 40)
	if x := racunaj(t, model(t, nil), u)["pritok"]; koliko(x.Vrijednosti) != 0 || x.Razlog != "vrh nema nijedno mjerenje" || x.Napomena != "" {
		t.Errorf("vrh bez mjerenja: razlog %q, napomena %q", x.Razlog, x.Napomena)
	}
}

func TestVrhNeIdeIspodDna(t *testing.T) {
	m := model(t, func(p *Parametri) {
		p.Vrhovi[1].Satni.PoSatu[0].Koeficijenti = jednaka(48, 3, -100)
	})
	if v := racunaj(t, m, ulaz())["pritok"].Vrijednosti; v[1] != 0 || v[0] != 89 {
		t.Errorf("pritok kreće od %g i ide na %g, a dno je 0", v[0], v[1])
	}
}

func TestZnacajkeUzvodnePostaje(t *testing.T) {
	m := model(t, func(p *Parametri) {
		v := &p.Vrhovi[1]
		v.Uzvodne = []Uzvodna{{Niz: "izvor"}, {Niz: "elektrana"}}
		v.Satni.Znacajke = []Znacajka{
			{Ime: "sad", Mjerilo: 10, Sredina: 4, Clanovi: []Clan{{Niz: "pritok", SrednjakSat: 1, Tezina: 1}}},
			{Ime: "izvor", Skupina: "izvor", Mjerilo: 1, Clanovi: []Clan{{Niz: "izvor", PomakSat: 1, SrednjakSat: 4, Korijen: true, Tezina: 2}}},
			{Ime: "elektrana", Skupina: "elektrana", Mjerilo: 1, Clanovi: []Clan{{Niz: "elektrana", PomakSat: 30, SrednjakSat: 1, Tezina: 1}}},
			{Ime: "kisa", Mjerilo: 1, Clanovi: []Clan{{Niz: "kisa_x", PomakSat: -48, SrednjakSat: 48, Tezina: 1}}},
		}
		v.Satni.PoSatu = []RegresijaSata{{SatUTC: 0, Sredine: make([]float64, 4), Odstupanja: []float64{1, 1, 1, 1}, Koeficijenti: jednaka(48, 5, 0),
			Dopune: []Dopuna{{Skupina: "izvor", Postoje: []string{"elektrana"}, Iz: []string{"sad", "elektrana"}, Koeficijenti: [][]float64{{1, 2, 3}}}}}}
	})
	v := m.p.Vrhovi[1].Satni
	x := func(kvari func(u Ulaz)) ([]float64, string) {
		u := ulaz()
		u.Nizovi["izvor"], u.Nizovi["elektrana"] = make([]float64, povijest), make([]float64, povijest)
		for i := range povijest {
			u.Nizovi["izvor"][i], u.Nizovi["elektrana"][i] = 9, 7
		}
		kvari(u)
		r, err := m.noviRacun(u)
		if err != nil {
			t.Fatal(err)
		}
		return polaziste{r: r, letva: "pritok", y: r.niz["pritok"], mjesto: povijest - 1}.znacajke(v.Znacajke, v.PoSatu[0].Dopune)
	}
	sad := (89. - 4) / 10
	kisaDvaDana := (23*2 + 24*3 + 4) / 48.                  // od sata poslije izdanja do 48. sata
	z, _ := x(func(u Ulaz) { u.Nizovi["izvor"][39] = nan }) // podatak kasni sat
	usporedi(t, "sve postoji", z, []float64{sad, 6, 7, kisaDvaDana})
	z, _ = x(func(u Ulaz) { prazni(u.Nizovi["izvor"], 30, 40) })
	usporedi(t, "izvor iz dopune", z, []float64{sad, 1 + 2*sad + 3*7, 7, kisaDvaDana})
	if _, razlog := x(func(u Ulaz) { prazni(u.Nizovi["elektrana"], 0, 40) }); razlog != "uzvodna postaja elektrana nema podatke u satu izdanja" {
		t.Errorf("bez dopune razlog je %q", razlog)
	}
}

func prazni(y []float64, od, do int) {
	for i := od; i < do; i++ {
		y[i] = nan
	}
}

func koliko(y []float64) int {
	n := 0
	for _, v := range y {
		if !math.IsNaN(v) {
			n++
		}
	}
	return n
}

func TestNepotpunUlaz(t *testing.T) {
	m := model(t, nil)
	for _, x := range []struct {
		poruka string
		kvari  func(u Ulaz)
	}{
		{"nema niza pritok", func(u Ulaz) { delete(u.Nizovi, "pritok") }},
		{"a svi trebaju biti jednako dugi", func(u Ulaz) { u.Nizovi["donja"] = u.Nizovi["donja"][1:] }},
		{"dulji od 8 sati", func(u Ulaz) {
			for k, y := range u.Nizovi {
				u.Nizovi[k] = y[:8]
			}
		}},
		{"prognoza kiše kisa_x ima 1 dana, a treba ih 2", func(u Ulaz) { u.Kisa["kisa_x"] = []float64{1} }},
		{"niz gornja ima beskonačan broj", func(u Ulaz) { u.Nizovi["gornja"][12] = math.Inf(1) }},
		{"niz kisa_x ima beskonačan broj", func(u Ulaz) { u.Nizovi["kisa_x"][39] = math.Inf(-1) }},
		{"prognoza kiše kisa_x ima beskonačan broj", func(u Ulaz) { u.Kisa["kisa_x"][1] = math.Inf(1) }},
	} {
		u := ulaz()
		x.kvari(u)
		if _, err := m.Racunaj(u); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("treba %q, a javlja: %v", x.poruka, err)
		}
	}
}

func TestNizoviPrije1970(t *testing.T) {
	u := ulaz()
	u.Sat = povijest - 2 // prvi sat niza pada u 31. 12. 1969.
	if _, err := model(t, nil).Racunaj(u); err == nil || !strings.Contains(err.Error(), "prije 1. 1. 1970.") {
		t.Errorf("greška je %v", err)
	}
}

func kopijaMape(m map[string][]float64) map[string][]float64 {
	o := make(map[string][]float64, len(m))
	for k, v := range m {
		o[k] = slices.Clone(v)
	}
	return o
}

func istiIshod(a, b Ishod) bool {
	return a.Letva == b.Letva && a.Razlog == b.Razlog && a.Napomena == b.Napomena &&
		slices.EqualFunc(a.Vrijednosti, b.Vrijednosti, isto) && slices.EqualFunc(a.Raspon.Gore, b.Raspon.Gore, isto)
}

func TestIstiModelIzViseGorutina(t *testing.T) {
	p := primjer()
	sRasponom(p)
	m, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}
	u1 := ulazSUzvodnima()
	u2 := ulazSUzvodnima()
	prazni(u2.Nizovi["srednja"], 35, 40)
	prazni(u2.Nizovi["izvor"], 30, 40)
	u3 := ulazSUzvodnima()
	u3.Nizovi["elektrana"][37] = 0
	u3.Kisa["kisa_x"] = []float64{1, 5}
	ulazi := []Ulaz{u1, u2, u3}
	treba := make([][]Ishod, len(ulazi))
	for i, u := range ulazi {
		if treba[i], err = m.Racunaj(u); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := range 10 {
				idx := (g + k) % len(ulazi)
				imam, err := m.Racunaj(ulazi[idx])
				if err != nil || !slices.EqualFunc(imam, treba[idx], istiIshod) {
					t.Errorf("gorutina %d, korak %d: rezultat se razlikuje od slijednog (greška %v)", g, k, err)
				}
			}
		}(g)
	}
	wg.Wait()
}

// Racunaj ne smije mijenjati ni Nizovi ni Kisa, ni kad premošćuje rupe, drži
// zadnju vrijednost, pretvara nule u rupe, popunjava ili umjerava kišu.
func TestRacunajNeMijenjaUlaz(t *testing.T) {
	p := primjer()
	sRasponom(p)
	m, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}
	u := ulazSUzvodnima()
	u.Nizovi["gornja"][20] = nan
	prazni(u.Nizovi["srednja"], 36, 40)
	u.Nizovi["izvor"][38] = nan
	u.Nizovi["elektrana"][38] = 0
	u.Kisa["kisa_x"] = []float64{2, 5}

	prijeNiz := kopijaMape(u.Nizovi)
	prijeKisa := kopijaMape(u.Kisa)
	ishodi := racunaj(t, m, u)
	ishodi["gornja"].Vrijednosti[0] += 999
	ishodi["donja"].Razine[0] += 999

	if len(u.Nizovi) != len(prijeNiz) || len(u.Kisa) != len(prijeKisa) {
		t.Fatalf("promijenjen broj ključeva u ulazu: nizovi %d/%d, kiša %d/%d", len(u.Nizovi), len(prijeNiz), len(u.Kisa), len(prijeKisa))
	}
	for k, v := range prijeNiz {
		usporedi(t, "Nizovi["+k+"]", u.Nizovi[k], v)
	}
	for k, v := range prijeKisa {
		usporedi(t, "Kisa["+k+"]", u.Kisa[k], v)
	}
}
