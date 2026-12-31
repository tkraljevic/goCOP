package odziv

import (
	"math"
	"strings"
	"testing"
)

// zamijeni letvi daje zamjenu od sata od nadalje i u tim satima briše mjerenje.
func zamijeni(u *Ulaz, letva string, od int, pogreska float64, vrijednost func(sat int) float64) {
	z := Zamjena{Vrijednosti: praznine(povijest), Pogreska: praznine(povijest), Izvor: make([]string, povijest)}
	for t := range povijest {
		z.Vrijednosti[t], z.Pogreska[t], z.Izvor[t] = u.Nizovi[letva][t], 0, "izmjereno"
		if t >= od {
			z.Vrijednosti[t], z.Pogreska[t], z.Izvor[t] = vrijednost(t), pogreska, "druga obala"
		}
	}
	prazni(u.Nizovi[letva], od, povijest)
	if u.Zamjene == nil {
		u.Zamjene = map[string]Zamjena{}
	}
	u.Zamjene[letva] = z
}

// visa je niz koji je pomak viši od zadanog.
func visa(f func(int) float64, pomak float64) func(int) float64 {
	return func(t int) float64 { return f(t) + pomak }
}

// Čvor poslije 6 h šutnje griješi 1, zamjena 0,5: četiri petine težine nosi
// zamjena, koja je 10 viša od čvora.
func TestZamjenaICvorZajedno(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 39, 0.5, visa(srednja, 10))
	o := racunaj(t, model(t, func(p *Parametri) { p.Cvorovi[2].Filtar.SumMjerenja = 1e-12 }), u)["srednja"]
	if v := o.Vrijednosti[0]; math.Abs(v-srednja(39)-8) > 1e-6 {
		t.Errorf("vrijednost je %g viša od čvora, a treba 8", v-srednja(39))
	}
	if !isto(o.PolaznaPogreska, math.Sqrt(0.2)) || o.Zamjena != "druga obala" || o.SutiSat != 1 {
		t.Errorf("pogreška %g, zamjena %q, šuti %d h", o.PolaznaPogreska, o.Zamjena, o.SutiSat)
	}
}

func TestTocnijaZamjenaVisePomiceLetvu(t *testing.T) {
	pomak := func(pogreska float64) float64 {
		u := ulaz()
		zamijeni(&u, "srednja", 34, pogreska, visa(srednja, 10))
		return racunaj(t, model(t, nil), u)["srednja"].Vrijednosti[0] - srednja(39)
	}
	if a, b, c := pomak(0.1), pomak(1), pomak(20); !(a > 9 && a > b && b > c && c > 0 && c < 0.5) {
		t.Errorf("uz pogrešku 0,1 pomak je %g, uz 1 je %g, a uz 20 je %g", a, b, c)
	}
}

// Bez gornje čvor nema plohu od 34. sata nadalje, pa srednju daje sama zamjena.
func TestZamjenaKadCvorNemaUlaz(t *testing.T) {
	u := ulaz()
	prazni(u.Nizovi["gornja"], 28, 40)
	zamijeni(&u, "srednja", 32, 3, visa(srednja, 10))
	o := racunaj(t, model(t, nil), u)["srednja"]
	usporedi(t, "vrijednost i pogreška", []float64{o.Vrijednosti[0], o.PolaznaPogreska}, []float64{srednja(39) + 10, 3})
}

func TestSatBezZamjeneRacunaCvor(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 30, 0.5, visa(srednja, 0))
	z := u.Zamjene["srednja"]
	z.Vrijednosti[39], z.Pogreska[39], z.Izvor[39] = nan, nan, ""
	o := racunaj(t, model(t, nil), u)["srednja"]
	prati(t, o, srednja)
	if !isto(o.PolaznaPogreska, 1+4./6) || o.Zamjena != "" {
		t.Errorf("pogreška %g, zamjena %q", o.PolaznaPogreska, o.Zamjena)
	}
}

func TestZamjenaNeDiraIzmjereno(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 40, 1, srednja)
	for i := range povijest {
		u.Zamjene["srednja"].Vrijednosti[i] += 50
	}
	o := racunaj(t, model(t, nil), u)["srednja"]
	prati(t, o, srednja)
	if o.PolaznaPogreska != 0 || o.Zamjena != "" {
		t.Errorf("pogreška %g, zamjena %q", o.PolaznaPogreska, o.Zamjena)
	}
}

func TestZamjenaSePrenosiNizvodno(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 20, 0.01, visa(srednja, 10))
	// Donja 20 sati mjeri kao da je srednja niža, pa joj ostatak nosi razliku.
	x := racunaj(t, model(t, nil), u)["donja"]
	if x.Zamjena != "" || x.PolaznaPogreska != 0 || !isto(x.Vrijednosti[0], donja(39)) {
		t.Errorf("donja mjeri, a javlja %q, ± %g, %g", x.Zamjena, x.PolaznaPogreska, x.Vrijednosti[0])
	}
	if d := x.Vrijednosti[1] - donja(40); d < 0 || d > 1 {
		t.Errorf("sat poslije donja je %g viša", d)
	}
}

// Pritok je vrh, u protoku koji je tri puta veći od razine. Zadnji izmjereni
// protok ne pristaje uz krivulju, pa se prenosi samo promjena.
func TestZamjenaVrhaUProtoku(t *testing.T) {
	sada := func(kvari func(*Ulaz)) Ishod {
		m := model(t, func(p *Parametri) {
			p.Nizovi = append(p.Nizovi, Niz{Ime: "pritok_cm", Mjera: MjeraVodostaj})
			p.Popuna.Letve = append(p.Popuna.Letve, PopunaLetve{Letva: "pritok", Razina: "pritok_cm"})
		})
		u := ulaz()
		u.Krivulje = putaTri{}
		u.Nizovi["pritok_cm"] = jednaka(1, povijest, 7)[0]
		zamijeni(&u, "pritok_cm", 36, 2, func(t int) float64 { return float64(7 + t - 35) })
		prazni(u.Nizovi["pritok"], 36, 40)
		kvari(&u)
		return racunaj(t, m, u)["pritok"]
	}
	x := sada(func(*Ulaz) {})
	usporedi(t, "protok i pogreška", []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{pritok(35) + 3*4, 3 * 2})
	if x.Napomena != "" || koliko(x.Vrijednosti) != 49 || x.Zamjena != "druga obala" {
		t.Errorf("sati %d, napomena %q, zamjena %q", koliko(x.Vrijednosti), x.Napomena, x.Zamjena)
	}
	x = sada(func(u *Ulaz) { u.Krivulje = nil })
	usporedi(t, "bez krivulje", []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{pritok(35), nan})
	if x.Napomena == "" {
		t.Error("ne piše da pritok drži zadnju vrijednost")
	}
	x = sada(func(u *Ulaz) { u.Krivulje = doJedanaest{} })
	usporedi(t, "pri vrhu krivulje", []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{pritok(35) + 3*4, 3 * 2})
	x = sada(func(u *Ulaz) { prazni(u.Nizovi["pritok"], 0, 40) })
	usporedi(t, "bez zadnjeg protoka", []float64{x.Vrijednosti[0]}, []float64{3 * 11})
	x = sada(func(u *Ulaz) { u.Zamjene["pritok_cm"].Vrijednosti[39] = -100 })
	usporedi(t, "protok nije negativan", []float64{x.Vrijednosti[0]}, []float64{0})
}

// Elektrana nema krivulju ni razinu, pa joj zamjena stiže odmah u protoku.
func TestZamjenaKojaJeVecProtok(t *testing.T) {
	sada := func(v float64) Ishod {
		u := ulaz()
		zamijeni(&u, "pritok", 36, 4, func(int) float64 { return v })
		return racunaj(t, model(t, nil), u)["pritok"]
	}
	a, b := sada(80), sada(-3)
	usporedi(t, "protok i pogreška", []float64{a.Vrijednosti[0], a.PolaznaPogreska, b.Vrijednosti[0]}, []float64{80, 4, 0})
}

// Izvor nije letva lanca, nego postaja koju čita vrh pritoka. Kad šuti, pritok
// računa iz njegove zamjene, a kad ni nje nema, drži zadnju vrijednost.
func TestZamjenaUzvodnePostaje(t *testing.T) {
	g := stalniPomak(0, 0)
	g.Znacajke = []Znacajka{{Ime: "izvor", Skupina: "izvor", Mjerilo: 1, Clanovi: []Clan{{Niz: "izvor", PomakSat: 1, SrednjakSat: 4, Tezina: 1}}}}
	g.PoSatu = []RegresijaSata{{Sredine: []float64{0}, Odstupanja: []float64{1}, Koeficijenti: jednaka(48, 2, 1)}}
	v := Vrh{Letva: "srednja", Satni: g, Uzvodne: []Uzvodna{{Niz: "izvor"}}}
	for ime, m := range map[string]*Model{
		"pritok":  samoPritok(t, v),
		"srednja": model(t, func(p *Parametri) { p.RezervniVrhovi = []Vrh{v} }),
	} {
		dalje := func(uz bool) float64 {
			u := ulazSUzvodnima()
			zamijeni(&u, "izvor", 30, 2, func(int) float64 { return 5 })
			if !uz {
				u.Zamjene = nil
			}
			if ime == "srednja" { // bez ulaza čvora srednju daje rezervni vrh
				prazni(u.Nizovi["gornja"], 0, povijest)
			}
			o := racunaj(t, m, u)[ime]
			return o.Vrijednosti[48] - o.Vrijednosti[0]
		}
		if a, b := dalje(true), dalje(false); !isto(a, 1+5) || b == a {
			t.Errorf("%s: uz zamjenu izvora ide za %g gore, a treba 6; bez nje za %g", ime, a, b)
		}
	}
}

// Zamjena bez pogreške je sat koji je izmjeren u drugom nizu; modelu on ne
// smije zamijeniti rupu.
func TestZamjenaBezPogreskeSeNeKoristi(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 34, 0, visa(srednja, 10))
	o := racunaj(t, model(t, nil), u)["srednja"]
	prati(t, o, srednja)
	if o.PolaznaPogreska != 1 || o.Zamjena != "" {
		t.Errorf("pogreška je %g, a čvor poslije 6 h griješi 1; zamjena %q", o.PolaznaPogreska, o.Zamjena)
	}
}

// Srednja je u protoku, a krivulje nema: zamjenu u centimetrima nije moguće
// upotrijebiti, pa se uz prognozu ne smije ni spomenuti.
func TestZamjenaKojuNijeMogucePreracunati(t *testing.T) {
	m := model(t, func(p *Parametri) {
		p.Nizovi[1].Mjera = MjeraProtok
		p.Nizovi = append(p.Nizovi, Niz{Ime: "srednja_cm", Mjera: MjeraVodostaj})
		p.Popuna.Letve[0].Razina = "srednja_cm"
	})
	u := ulaz()
	u.Nizovi["srednja_cm"] = jednaka(1, povijest, 50)[0]
	zamijeni(&u, "srednja_cm", 34, 2, func(int) float64 { return 60 })
	prazni(u.Nizovi["srednja"], 34, 40)
	if o := racunaj(t, m, u)["srednja"]; o.Zamjena != "" || o.PolaznaPogreska != 1 {
		t.Errorf("zamjena %q, pogreška %g", o.Zamjena, o.PolaznaPogreska)
	}
}

// Srednja nikad nije mjerila. Zamjena je stala pet sati prije izdanja, pa se na
// njezinu pogrešku dodaje ona čvora za pet sati.
func TestLetvaKojaNikadNijeMjerila(t *testing.T) {
	u := ulaz()
	zamijeni(&u, "srednja", 0, 2, srednja)
	z := u.Zamjene["srednja"]
	prazni(z.Vrijednosti, 35, 40)
	o := racunaj(t, model(t, nil), u)["srednja"]
	if o.SutiSat != -1 || o.Zamjena != "" || koliko(o.Vrijednosti) != 49 || !isto(o.PolaznaPogreska, math.Hypot(2, 1)) {
		t.Errorf("šuti %d h, zamjena %q, sati %d, pogreška %g", o.SutiSat, o.Zamjena, koliko(o.Vrijednosti), o.PolaznaPogreska)
	}
}

func TestProtokIzZamjeneNijeNegativan(t *testing.T) {
	r := &racun{m: model(t, nil), n: 1, krivulje: putaTri{}}
	for _, razina := range []string{"", "pritok_cm"} {
		if q, _ := r.uMjeru(PopunaLetve{Letva: "pritok", Razina: razina}, -5, 1, -1, 0); q != 0 {
			t.Errorf("razina %q: protok je %g", razina, q)
		}
	}
}

// Krivulja je kvadrat razine i poznata je samo između nule i sto. Pogreška u
// protoku raste s pogreškom razine i kad ona prelazi rub krivulje.
func TestPogreskaProtokaUzRubKrivulje(t *testing.T) {
	r := &racun{m: model(t, nil), n: 1, krivulje: kvadrat{}}
	for _, x := range [][3]float64{{90, 5, 900}, {90, 11, 1980}, {50, 60, 6000}, {100, 2, 2 * 195}, {0, 2, 2 * 5}} {
		if q, e := r.uMjeru(PopunaLetve{Letva: "pritok", Razina: "pritok_cm"}, x[0], x[1], -1, 0); q != x[0]*x[0] || !isto(e, x[2]) {
			t.Errorf("razina %g ± %g: protok %g ± %g, a treba ± %g", x[0], x[1], q, e, x[2])
		}
	}
	if q, e := r.uMjeru(PopunaLetve{Letva: "pritok", Razina: "pritok_cm"}, 120, 5, -1, 0); !math.IsNaN(q) || !math.IsNaN(e) {
		t.Errorf("izvan krivulje: protok %g ± %g", q, e)
	}
}

type kvadrat struct{ putaTri }

func (kvadrat) Protok(_ string, _ int, h float64) float64 {
	if h < 0 || h > 100 {
		return nan
	}
	return h * h
}

// Pritok u kratkoj rupi drži zadnju vrijednost. Tako ostaje i kad zamjena popuni
// neki drugi sat.
func TestVrhDrziZadnjuVrijednostIUzZamjenu(t *testing.T) {
	m := model(t, func(p *Parametri) {
		p.Nizovi[3].PremostiSat, p.Nizovi[3].DrziSat, p.Vrhovi[1].PremostiSat = 0, 2, 0
	})
	u := ulaz()
	u.Nizovi["pritok"][36] = nan
	zamijeni(&u, "pritok", 39, 1, pritok)
	if o := racunaj(t, m, u)["pritok"]; o.Napomena != "" || koliko(o.Vrijednosti) != 49 {
		t.Errorf("napomena %q, sati %d", o.Napomena, koliko(o.Vrijednosti))
	}
}

// doJedanaest je ista krivulja, poznata samo do razine 11.
type doJedanaest struct{ putaTri }

func (doJedanaest) Protok(l string, s int, h float64) float64 {
	if h > 11 {
		return nan
	}
	return putaTri{}.Protok(l, s, h)
}

func TestZamjenaKojaNeOdgovaraNizovima(t *testing.T) {
	m := model(t, nil)
	for poruka, kvari := range map[string]func(z *Zamjena){
		"nema 40 sati":     func(z *Zamjena) { z.Pogreska = z.Pogreska[1:] },
		"beskonačan broj":  func(z *Zamjena) { z.Vrijednosti[5] = math.Inf(1) },
		"nema 40 sati kao": func(z *Zamjena) { z.Izvor = nil },
	} {
		u := ulaz()
		zamijeni(&u, "srednja", 30, 1, srednja)
		z := u.Zamjene["srednja"]
		kvari(&z)
		u.Zamjene["srednja"] = z
		if _, err := m.Racunaj(u); err == nil || !strings.Contains(err.Error(), poruka) {
			t.Errorf("treba %q, a javlja: %v", poruka, err)
		}
	}
	u := ulaz()
	u.Zamjene = map[string]Zamjena{"nema je": {}}
	if _, err := m.Racunaj(u); err == nil || !strings.Contains(err.Error(), "model nema tog niza") {
		t.Errorf("nepoznata letva je prošla: %v", err)
	}
}
