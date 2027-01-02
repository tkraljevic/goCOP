package web

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/xlsxw"
)

// upisiNevaljano upisuje ručna očitanja oko zadanog trenutka koja ne smiju u
// račun: procjenu, vodu preko letve i nepouzdano.
func (o *obalaProbe) upisiNevaljano(kad time.Time, cm int) {
	o.t.Helper()
	for i, rd := range []models.Reading{
		{MeasuredAt: kad, VrstaBiljeske: models.BiljeskaProcjena},
		{MeasuredAt: kad.Add(10 * time.Minute), VrstaBiljeske: models.BiljeskaIznad},
		{MeasuredAt: kad.Add(-10 * time.Minute), Quality: models.QualityUncertain},
	} {
		v := cm + 10*i
		rd.StationID, rd.LevelCm, rd.Source = o.postaje["s-donja"].ID.String(), &v, models.ReadingSourceManual
		if err := o.ocitanja.Create(context.Background(), &rd); err != nil {
			o.t.Fatal(err)
		}
	}
}

// slucajnaMjerenja upisuje do tri valjana ručna očitanja do 3 h od zadanog
// trenutka, svako u svom satu, i vraća najbliže; ako ih nema, ima je false.
func (o *obalaProbe) slucajnaMjerenja(rng *rand.Rand, kad time.Time, osnova int) (najblize int, ima bool) {
	naj := time.Duration(0)
	for _, sat := range rng.Perm(7)[:rng.IntN(4)] {
		pomak := time.Duration(max(-180, min(180, (sat-3)*60+rng.IntN(59)-29))) * time.Minute
		cm := osnova + rng.IntN(31) - 15
		o.upisi("s-donja", kad.Add(pomak), cm, models.ReadingSourceManual)
		if d := pomak.Abs() - naj.Abs(); !ima || d < 0 || d == 0 && pomak < naj {
			najblize, naj, ima = cm, pomak, true
		}
	}
	return najblize, ima
}

// Pomak je uvijek razlika između najbližeg valjanog mjerenja do 3 h od jutra i
// vodostaja koji služba navodi uz izdanje. Brojevi su slučajni, uvijek isti.
func TestPomakPreracunateIzSlucajnihMjerenja(t *testing.T) {
	rng := rand.New(rand.NewPCG(20270102, 62001)) // #nosec G404 -- izmišljeni brojevi za probu
	jutro := satOdEpohe(jutroNovog)
	for i := range 30 {
		sidro, osnova := float64(rng.IntN(400)-50), 100+rng.IntN(200)
		strane := []float64{sidro + float64(rng.IntN(160)-80), sidro + float64(rng.IntN(160)-80)}
		t.Run(fmt.Sprintf("%02d", i), func(t *testing.T) {
			o := novaObala(t)
			o.satno("s-donja", jutro.Add(-20*time.Hour), jutro.Add(-5*time.Hour), mirno(osnova))
			o.upisiNevaljano(jutro, osnova+95)
			o.upisi("s-donja", jutro.Add(185*time.Minute), osnova+12, models.ReadingSourceManual)
			nase, ima := o.slucajnaMjerenja(rng, jutro, osnova)
			o.tuda(prognoza.PodrijetloHidmet, "s-preko", satNovog-7, sidro, strane...)
			var dobiveno, zeli []float64
			for _, x := range o.naGrafu() {
				dobiveno = append(dobiveno, vrijednosti(x)...)
			}
			if ima {
				zeli = []float64{strane[0] + float64(nase) - sidro, strane[1] + float64(nase) - sidro}
			}
			if !slices.Equal(dobiveno, zeli) {
				t.Errorf("naše %d, uz izdanje %v, strane %v: dobiveno %v, želim %v", nase, sidro, strane, dobiveno, zeli)
			}
		})
	}
}

// Koje naše očitanje određuje pomak kad uređaj naglo skoči ili mu ručno očitanje
// proturječi. Služba je ujutro imala 50 cm, a prognozira 55 i 60.
func TestPomakPreracunateKadUredajSkoci(t *testing.T) {
	jutro := satOdEpohe(jutroNovog)
	for ime, k := range map[string]struct {
		upisi func(*obalaProbe)
		zeli  []float64
	}{
		"skok koji još nije potvrđen ne vrijedi": {func(o *obalaProbe) {
			o.satno("s-donja", jutro.Add(-12*time.Hour), jutro.Add(-time.Hour), mirno(120))
			o.upisi("s-donja", jutro, 470, models.ReadingSourceImport)
		}, []float64{125, 130}},
		"ručno iz istog sata opovrgava uređaj": {func(o *obalaProbe) {
			o.satno("s-donja", jutro.Add(-4*time.Hour), jutro, mirno(350))
			o.upisi("s-donja", jutro.Add(10*time.Minute), 120, models.ReadingSourceManual)
		}, []float64{125, 130}},
		"uređaj koji se s ručnim slaže ostaje": {func(o *obalaProbe) {
			o.satno("s-donja", jutro.Add(-4*time.Hour), jutro, mirno(120))
			o.upisi("s-donja", jutro.Add(10*time.Minute), 122, models.ReadingSourceManual)
		}, []float64{125, 130}},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaObala(t)
			k.upisi(o)
			o.tuda(prognoza.PodrijetloHidmet, "s-preko", satNovog-7, 50, 55, 60)
			if tude := o.naGrafu(); len(tude) != 1 || !slices.Equal(vrijednosti(tude[0]), k.zeli) {
				t.Errorf("na grafu %+v, želim %v", tude, k.zeli)
			}
		})
	}
}

// Nagli skok u satu izdanja program potvrdi tek idućim očitanjem. Poslije toga i
// ranije izdanje računa iz njega. To je namjerno: potvrđen skok je stvaran
// vodostaj, a pokazuje ga i izmjerena crta na istom grafu. Da preračun ostane na
// vodostaju prije skoka, počeo bi daleko od te crte.
func TestPotvrdenSkokVrijediIZaRanijeIzdanje(t *testing.T) {
	o := novaObala(t)
	izdano := satOdEpohe(satNovog)
	_, ciljevi := daniPregleda(izdano)
	upisiTudu(t, o.put, prognoza.PodrijetloHidmet, "s-preko", satNovog, append([]int64{satNovog}, ciljevi...), 50, 55)
	o.satno("s-donja", izdano.Add(-12*time.Hour), izdano.Add(-time.Hour), mirno(120))
	o.satno("s-donja", izdano, izdano.Add(time.Hour), mirno(470))
	p := o.h.prikazLetve(context.Background(), o.h.citacBaze().Na(satNovog), "s-donja", "vodostaj")
	if p == nil || len(p.Tude) != 1 || !slices.Equal(vrijednosti(p.Tude[0]), []float64{475}) {
		t.Errorf("ranije izdanje: %+v", p)
	}
}

// Letva kojoj u imenu stoji samo država nema što pisati, pa uz preračunatu stoji
// njezina šifra. Bez oznake bi prognoza izgledala kao izdana za našu letvu i
// ušla bi u izvoz.
func TestPreracunataOznacenaIKadLetvaNemaIme(t *testing.T) {
	o := novaObala(t)
	if _, err := o.baza.Exec(`UPDATE stations SET name = ' (Srbija)' WHERE code = 's-preko'`); err != nil {
		t.Fatal(err)
	}
	o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
	o.tuda(prognoza.Podrijetlo, "s-preko", satNovog-10, 50, 55, 60)
	if tude := o.naGrafu(); len(tude) != 1 || tude[0].Za != "s-preko" {
		t.Fatalf("na grafu: %+v", tude)
	}
	data := podaciRanijeg(o.h, 0)
	data.Letve = slices.DeleteFunc(data.Letve, func(l LetvaPrognoze) bool { return l.Kod != "s-donja" })
	k := &xlsxw.Knjiga{}
	listPrognoze(k, ZaglavljeIzvoza{}, data, TablicaPrognoza{Naslov: "Primjerica", Letve: data.Letve})
	if list := tekstKnjige(t, k); strings.Contains(list, ">HU<") || !strings.Contains(list, "Primjerovo") {
		t.Error("preračunata je u izvozu, ili letve u njemu nema")
	}
}

// Kad novije izdanje službe za letvu ima samo izmjereni vodostaj, a prognoze
// nema, vrijedi prethodno izdanje: i na grafu, i u tablici, i uz ranije izdanje.
// Isto vrijedi za letvu s koje se preračunava, a pomak se tada računa prema
// vodostaju iz tog istog izdanja.
func TestIzdanjeBezPrognozeNePotiskujePrethodno(t *testing.T) {
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	for ime, k := range map[string]struct {
		letva string
		zeli  []float64
		za    string
	}{
		"naša letva":       {"s-donja", []float64{131, 140}, ""},
		"letva preko puta": {"s-preko", []float64{231, 240}, "Primjerovu Palanku"},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaObala(t)
			o.satno("s-donja", satOdEpohe(satNovog-40), satOdEpohe(satNovog), mirno(120))
			// jučer je uz izdanje pisalo 20 cm, a danas piše 90
			upisiTudu(t, o.put, prognoza.Podrijetlo, k.letva, satNovog-24, append([]int64{satNovog - 24}, ciljevi...), 20, 131, 140)
			upisiTudu(t, o.put, prognoza.Podrijetlo, k.letva, satNovog-2, []int64{satNovog - 2}, 90)
			if tude := o.naGrafu(); len(tude) != 1 || tude[0].Za != k.za || !slices.Equal(vrijednosti(tude[0]), k.zeli) {
				t.Errorf("na grafu %+v, želim %v", tude, k.zeli)
			}
			if u := tudeUTablici(o.h, "s-donja", ciljevi); len(u) != 2 {
				t.Errorf("u tablici: %v", u)
			}
			izdano, tude, err := o.h.citacBaze().TudaLetve(prognoza.Podrijetlo, k.letva, satNovog-48, satNovog)
			if err != nil || izdano != satNovog-24 || len(tude) != 2 {
				t.Errorf("jedna letva: izdano %d, %v, %v", izdano, tude, err)
			}
		})
	}
}

// Izravna prognoza vrijedi točno dva dana, a onda je zamjenjuje preračunata.
func TestIzravnaPrognozaVrijediDvaDana(t *testing.T) {
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	for starost, za := range map[int64]string{48: "", 49: "Primjerovu Palanku"} {
		o := novaObala(t)
		o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
		o.tuda(prognoza.Podrijetlo, "s-preko", satNovog-6, 50, 55, 60)
		upisiTudu(t, o.put, prognoza.Podrijetlo, "s-donja", satNovog-starost, ciljevi, 131, 140)
		if tude := o.naGrafu(); len(tude) != 1 || tude[0].Za != za {
			t.Errorf("stara %d h: %+v, želim za %q", starost, tude, za)
		}
	}
}

// Kad su preračunate i mađarska i srpska, nijedna ne ulazi u sažetak ni u izvoz.
func TestObjePreracunateOstajuIzvanIzvoza(t *testing.T) {
	o := novaObala(t)
	o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
	o.tuda(prognoza.Podrijetlo, "s-preko", satNovog-8, 50, 55, 60, 65)
	o.tuda(prognoza.PodrijetloHidmet, "s-preko", satNovog-7, 50, 58, 64, 70)
	data := podaciRanijeg(o.h, 0)
	data.Letve = slices.DeleteFunc(data.Letve, func(l LetvaPrognoze) bool { return l.Kod != "s-donja" })
	if len(data.Letve) != 1 || len(data.Letve[0].Preracunate()) != 2 {
		t.Fatalf("proba ne vrijedi: na kartici nisu dvije preračunate: %+v", data.Letve)
	}
	for _, d := range data.Letve[0].Dani {
		if tudaVrijednost(d, "HU") != nil || tudaVrijednost(d, "RS") != nil {
			t.Errorf("preračunata je u sažetku za %s", d.Naslov)
		}
	}
	k := &xlsxw.Knjiga{}
	listPrognoze(k, ZaglavljeIzvoza{}, data, TablicaPrognoza{Naslov: "Primjerica", Letve: data.Letve})
	if list := tekstKnjige(t, k); strings.Contains(list, ">HU<") || strings.Contains(list, ">RS<") || !strings.Contains(list, "Primjerovo") {
		t.Error("preračunata je u izvozu, ili letve u njemu nema")
	}
}
