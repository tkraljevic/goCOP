package arhiva

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDojava(t *testing.T) {
	for izvor, want := range map[string]bool{
		"letva-hv": true, "geolux": true, "geolux-radar": true, "hv-uzivo": true,
		"his2000": false, "danubehis": false, "cop-rucno": false, "preracun-bezdan": false,
		"kisomjer-pljusak": false, "hv-uzivo-ispravljeno": false, "letva-hv-kvar": false, "nepoznat": false,
	} {
		if Dojava(izvor) != want {
			t.Errorf("Dojava(%q) = %t, želim %t", izvor, !want, want)
		}
	}
}

// stabloSDojavama: Aljmaš 1. 3. 2025. sa živim izvorom koji je u 2 i 3 h
// javljao krivo (91 i 92), s uvezenim nizom istog uređaja koji ima istu
// krivu vrijednost u 2 h i drugu u 3 h, s ispravnim drugim uređajem i s
// ovjerenim nizom. Brojevi su izmišljeni.
func stabloSDojavama(t *testing.T) (koren, baza string) {
	t.Helper()
	koren = t.TempDir()
	baza = filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "dunav", "aljmas")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for ime, sati := range map[string]string{
		"hv-uzivo_vodostaj":   "01;87 02;91 03;92 04;84",
		"letva-dhmz_vodostaj": "01;87 02;91 03;97 04;84",
		"geolux_vodostaj":     "02;86 03;85",
		"his2000_vodostaj":    "02;91 03;92",
		"letva-hv_vodostaj":   "05;80",
		"geolux_protok":       "02;91 03;92",
	} {
		var b strings.Builder
		b.WriteString("vrijeme;vrijednost\n")
		for _, s := range strings.Fields(sati) {
			b.WriteString("2025-03-01 " + strings.Replace(s, ";", ":00:00;", 1) + "\n")
		}
		if err := os.WriteFile(filepath.Join(d, "aljmas_"+ime+"_satni_2025.csv"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return koren, baza
}

func samoZivi(izvor string) bool { return izvor == "hv-uzivo" || izvor == "geolux-uzivo" }

func satAljmasa(h int) time.Time { return time.Date(2025, 3, 1, h, 0, 0, 0, Zagreb) }

// S drugog izvora odlazi samo ista kriva vrijednost, sat po sat: uvezeni
// niz istog uređaja ima istu krivu vrijednost u 2 h i drugu u 3 h, pa dobije
// redak samo za 2 h, a ispravan drugi uređaj ne dobije ništa. Gradnja iz
// uvezenog niza odvoji samo tu vrijednost.
func TestPreneseniRetci(t *testing.T) {
	koren, baza := stabloSDojavama(t)
	do := satAljmasa(3)
	zivi := []KvarPrograma{
		{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do,
			Napomena: NapomenaSusjeda + "bilje", Razlog: RazlogSusjed},
		{Letva: "aljmas", Izvor: "geolux-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do, Razlog: RazlogSusjed},
	}
	preneseni, err := PreneseniRetci(koren, "aljmas", zivi, Prijenos{Ziv: samoZivi})
	if err != nil || len(preneseni) != 1 {
		t.Fatalf("preneseni: %+v %v", preneseni, err)
	}
	if k := preneseni[0]; k.Izvor != "letva-dhmz" || !k.Od.Equal(satAljmasa(2)) || k.Do == nil || !k.Do.Equal(satAljmasa(2)) ||
		BrojUPopisu(k.Najmanje) != "90" || BrojUPopisu(k.Najvise) != "92" || k.Susjed() != "bilje" {
		t.Errorf("prenesen redak %+v", k)
	}

	if err := PisiKvarovePrograma(koren, append(zivi[:1], preneseni...)); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db := otvoriArhivu(t, baza)
	for izvor, want := range map[string][]float64{
		"letva-dhmz-kvar": {91}, "letva-dhmz": {87, 97, 84},
		"hv-uzivo-kvar": {91, 92}, "geolux": {86, 85}, "geolux-kvar": nil, "his2000": {91, 92},
	} {
		if v := vrijednostiNiza(t, db, izvor); !slices.Equal(v, want) {
			t.Errorf("%s: %v, želim %v", izvor, v, want)
		}
	}
}

// Krivih 500 cm živog izvora u stablu je zamijenila službena vrijednost, a
// redak s rasponom je ostao. Ista službena vrijednost drugog izvora je dobra,
// pa ne dobiva preneseni redak.
func TestPreneseniUzRaspon(t *testing.T) {
	koren, _ := stabloSDojavama(t)
	do, kriva := satAljmasa(2), 500.0
	k := KvarPrograma{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do,
		Najmanje: &kriva, Najvise: &kriva, Razlog: RazlogSkok}
	if preneseni, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{k}, Prijenos{Ziv: samoZivi}); err != nil || len(preneseni) > 0 {
		t.Errorf("preneseni: %+v %v", preneseni, err)
	}
}

// Uz oznaku koja traje zadnji preneseni redak nema kraja kad je i zadnji
// zapis drugog izvora isti; inače ima kraj.
func TestPreneseniRetciOznakeKojaTraje(t *testing.T) {
	koren, _ := stabloSDojavama(t)
	oznaka := KvarPrograma{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(3), Napomena: "stoji", Razlog: RazlogOznaka}
	preneseni, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
	if err != nil || len(preneseni) != 1 {
		t.Fatalf("oznaka koja traje: %+v %v", preneseni, err)
	}
	if k := preneseni[0]; k.Izvor != "letva-dhmz" || !k.Od.Equal(satAljmasa(4)) || k.Do != nil ||
		BrojUPopisu(k.Najmanje) != "83" || BrojUPopisu(k.Najvise) != "85" || k.Razlog != RazlogOznaka {
		t.Errorf("prenesena oznaka %+v", k)
	}
	// živi izvor bez zapisa u tim satima nema što prenijeti
	oznaka.Od = satAljmasa(5)
	if preneseni, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi}); err != nil || len(preneseni) != 0 {
		t.Errorf("bez zapisa živog izvora: %+v %v", preneseni, err)
	}
}

func satProbe(h int) time.Time { return time.Date(2025, 3, 1, h, 0, 0, 0, Zagreb) }

// pisiNiz upiše satni niz letve „proba” od ponoći 1. 3. 2025., sat po sat.
func pisiNiz(t *testing.T, koren, izvor string, vrijednosti ...float64) {
	t.Helper()
	d := filepath.Join(koren, "dunav", "proba")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("vrijeme;vrijednost\n")
	for h, v := range vrijednosti {
		if math.IsNaN(v) {
			continue // sat bez zapisa
		}
		b.WriteString(satProbe(h).Format("2006-01-02 15:04:05") + ";" +
			strconv.FormatFloat(v, 'f', -1, 64) + "\n")
	}
	if err := os.WriteFile(filepath.Join(d, "proba_"+izvor+"_vodostaj_satni_2025.csv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Odluke (19. 12. 2026.), nalaz pregleda #1110: uz ručnu oznaku za uređaj
// koji ima pomak (svaka vrijednost za 20 viša) ispravan drugi uređaj ne
// gubi nijedan sat, a uvezeni niz uređaja koji stoji zaglavljen izgubi samo
// zaglavljene sate.
func TestPreneseniPomakIZaglavljen(t *testing.T) {
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 120, 125, 130, 150, 150, 150, 150)
	pisiNiz(t, koren, "geolux", 100, 105, 110, 115, 120, 125, 130)
	pisiNiz(t, koren, "letva-dhmz", 120, 124, 140, 150, 150, 150, 150)
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0), Razlog: RazlogOznaka}
	preneseni, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
	if err != nil || len(preneseni) != 2 {
		t.Fatalf("preneseni: %+v %v", preneseni, err)
	}
	prvi, drugi := preneseni[0], preneseni[1]
	if prvi.Izvor != "letva-dhmz" || !prvi.Od.Equal(satProbe(0)) || prvi.Do == nil || !prvi.Do.Equal(satProbe(1)) ||
		BrojUPopisu(prvi.Najmanje) != "119" || BrojUPopisu(prvi.Najvise) != "125" {
		t.Errorf("prvi odsječak %+v", prvi)
	}
	if drugi.Izvor != "letva-dhmz" || !drugi.Od.Equal(satProbe(3)) || drugi.Do != nil ||
		BrojUPopisu(drugi.Najmanje) != "149" || BrojUPopisu(drugi.Najvise) != "151" {
		t.Errorf("zaglavljeni odsječak %+v", drugi)
	}
}

// Nalaz pregleda #1117: sat bez vrijednosti živog izvora ne prekida
// usporedbu. Drugi izvor u rupi uspoređuje se s najbližim krivim
// vrijednostima prije i poslije, najviše tri sata daleko, pa zaglavljena
// vrijednost ostaje jedan redak. Rupa dulja od toga prekida redak, a
// vrijednost izvan krivih vrijednosti oko rupe nije ista.
func TestPreneseniPrekoRupeZivog(t *testing.T) {
	n := math.NaN()
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0), Razlog: RazlogOznaka}
	for _, c := range []struct {
		ime         string
		ziv, drugi  []float64
		odsjecaka   int
		od, drugiOd int
	}{
		{"rupa od dva sata", []float64{150, 150, n, n, 150}, []float64{150, 150, 150, 150, 150}, 1, 0, 0},
		{"predugačka rupa", []float64{150, n, n, n, n, n, n, n, 150}, []float64{150, 150, 150, 150, 150, 150, 150, 150, 150}, 2, 0, 5},
		{"između prije i poslije", []float64{140, n, 160}, []float64{140, 150, 160}, 1, 0, 0},
		{"izvan prije i poslije", []float64{140, n, 160}, []float64{140, 170, 160}, 2, 0, 2},
		// granica od 1 cm vrijedi i u rupi (nalaz ponovnog pregleda #1117)
		{"1 cm iza poslije", []float64{140, n, 160}, []float64{140, 161, 160}, 1, 0, 0},
		{"2 cm iza poslije", []float64{140, n, 160}, []float64{140, 162, 160}, 2, 0, 2},
		{"1 cm ispod prije", []float64{140, n, 160}, []float64{140, 139, 160}, 1, 0, 0},
		{"2 cm ispod prije", []float64{140, n, 160}, []float64{140, 138, 160}, 2, 0, 2},
		{"samo prije", []float64{150, 150, n}, []float64{150, 150, 150}, 1, 0, 0},
		{"rupa na početku", []float64{n, 150, 150}, []float64{150, 150, 150}, 1, 0, 0},
	} {
		t.Run(c.ime, func(t *testing.T) {
			koren := t.TempDir()
			pisiNiz(t, koren, "hv-uzivo", c.ziv...)
			pisiNiz(t, koren, "letva-hv", c.drugi...)
			preneseni, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
			if err != nil || len(preneseni) != c.odsjecaka {
				t.Fatalf("preneseni: %+v %v", preneseni, err)
			}
			if !preneseni[0].Od.Equal(satProbe(c.od)) || !preneseni[len(preneseni)-1].Od.Equal(satProbe(c.drugiOd)) ||
				preneseni[len(preneseni)-1].Do != nil {
				t.Errorf("retci: %+v", preneseni)
			}
		})
	}
}

// Nalaz ponovnog pregleda #1117: ista kriva vrijednost je ona najviše 1 cm
// od vrijednosti živog izvora u istom satu, s obje strane i uključivo; već
// malo dalje nije ista i prekida redak. Brojevi su izmišljeni.
func TestPreneseniUzJedanCm(t *testing.T) {
	krivo := map[int64]float64{10: 150}
	for v, isti := range map[float64]bool{150: true, 151: true, 149: true, 151.01: false, 148.99: false} {
		if g := istaKriva(krivo, 10, v); g != isti {
			t.Errorf("%v uz krivu 150: %v, želim %v", v, g, isti)
		}
	}
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 150, 150, 150, 150)
	pisiNiz(t, koren, "letva-hv", 151, 149, 151.5, 150)
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0), Razlog: RazlogOznaka}
	p, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
	if err != nil || len(p) != 2 || !p[0].Od.Equal(satProbe(0)) || p[0].Do == nil || !p[0].Do.Equal(satProbe(1)) ||
		BrojUPopisu(p[0].Najmanje) != "148" || BrojUPopisu(p[0].Najvise) != "152" || !p[1].Od.Equal(satProbe(3)) {
		t.Errorf("preneseni uz granicu od 1 cm: %+v %v", p, err)
	}
}

// Uvezeni niz istog uređaja nosi vrijednost uređaja prije umjerenja letve,
// a živi izvor preračunatu: uspoređuju se u istim jedinicama.
func TestPreneseniUmjerenje(t *testing.T) {
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 150, 150, 150)
	pisiNiz(t, koren, "letva-hv", 310, 310, 310) // uređaj = 2 × letva + 10
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0), Razlog: RazlogOznaka}
	bez, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
	if err != nil || len(bez) != 0 {
		t.Fatalf("bez umjerenja: %+v %v", bez, err)
	}
	umjereno := Prijenos{Ziv: samoZivi, UJedinicama: func(izvor string, v float64) float64 {
		if izvor != "letva-hv" {
			return v
		}
		return (v - 10) / 2
	}}
	s, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, umjereno)
	if err != nil || len(s) != 1 || BrojUPopisu(s[0].Najmanje) != "309" || BrojUPopisu(s[0].Najvise) != "311" {
		t.Errorf("s umjerenjem: %+v %v", s, err)
	}
}

// Nalaz pregleda #1117: umjerenje letve promijenilo se usred oznake. Prije
// promjene uvezeni niz istog uređaja nosio je isti broj kao živi izvor, a
// poslije vrijednost prije preračuna. Zapis je isti u oba slučaja, pa
// zaglavljena vrijednost ostaje jedan redak.
func TestPreneseniUmjerenjeUsredOznake(t *testing.T) {
	koren := t.TempDir()
	pisiNiz(t, koren, "hv-uzivo", 150, 150, 150, 150)
	pisiNiz(t, koren, "letva-hv", 150, 150, 310, 310) // od 2. sata uređaj = 2 × letva + 10
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satProbe(0), Razlog: RazlogOznaka}
	umjereno := Prijenos{Ziv: samoZivi, UJedinicama: func(izvor string, v float64) float64 {
		if izvor != "letva-hv" {
			return v
		}
		return (v - 10) / 2
	}}
	s, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, umjereno)
	if err != nil || len(s) != 1 || !s[0].Od.Equal(satProbe(0)) || s[0].Do != nil ||
		BrojUPopisu(s[0].Najmanje) != "149" || BrojUPopisu(s[0].Najvise) != "311" {
		t.Errorf("promjena umjerenja usred oznake: %+v %v", s, err)
	}
}

// Odsječak koji preko prelaska na zimsko vrijeme u zoni izvora završava
// prije nego što počinje (isti sat na satu dvaput) postane redak koji
// gradnja prima; kraj sa sekundama zaokruži se na minutu prema gore.
func TestOdsjecakKaoRedak(t *testing.T) {
	k := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Razlog: RazlogOznaka}
	o := odsjecak{od: time.Date(2025, 10, 26, 0, 30, 0, 0, time.UTC).Unix(), do: time.Date(2025, 10, 26, 1, 10, 0, 0, time.UTC).Unix(),
		najmanja: 100, najveca: 100}
	r := o.redak(k, "letva-dhmz")
	if r.Do == nil || r.Do.Before(r.Od) {
		t.Errorf("redak preko zimskog vremena: %+v", r)
	}
	if err := PisiKvarovePrograma(t.TempDir(), []KvarPrograma{r}); err != nil {
		t.Errorf("popis ga ne prima: %v", err)
	}
	o = odsjecak{od: time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC).Unix(), do: time.Date(2025, 3, 1, 3, 0, 30, 0, time.UTC).Unix()}
	if r := o.redak(k, "letva-dhmz"); !r.Do.Equal(time.Date(2025, 3, 1, 3, 1, 0, 0, time.UTC)) {
		t.Errorf("kraj sa sekundama: %v", r.Do)
	}
}

func TestPreneseniRetciGreske(t *testing.T) {
	if _, err := PreneseniRetci(filepath.Join(t.TempDir(), "nema"), "aljmas", nil, Prijenos{Ziv: samoZivi}); err == nil {
		t.Error("stablo kojeg nema prošlo je bez greške")
	}
	do := satAljmasa(3)
	k := KvarPrograma{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do}
	for _, kvaran := range []string{"aljmas_hv-uzivo_vodostaj_satni_2025.csv", "aljmas_letva-dhmz_vodostaj_satni_2025.csv"} {
		koren, _ := stabloSDojavama(t)
		if err := os.WriteFile(filepath.Join(koren, "dunav", "aljmas", kvaran), []byte("vrijeme;vrijednost\nnije vrijeme;91\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{k}, Prijenos{Ziv: samoZivi}); err == nil {
			t.Errorf("nečitljiv %s prošao je bez greške", kvaran)
		}
	}
}

// Čitaju se samo datoteke godina koje razdoblje dodiruje.
func TestZapisiURazdoblju(t *testing.T) {
	d := t.TempDir()
	stara := filepath.Join(d, "aljmas_letva-dhmz_vodostaj_satni_2019.csv")
	if err := os.WriteFile(stara, []byte("nije datoteka niza"), 0o644); err != nil {
		t.Fatal(err)
	}
	n := &niz{izvor: "letva-dhmz", velicina: "vodostaj", vrsta: "satni", datoteke: []string{stara}}
	do := satAljmasa(3)
	if z, err := zapisiURazdoblju(n, satAljmasa(2), &do); err != nil || len(z) != 0 {
		t.Errorf("datoteka 2019. pročitana je za 2025.: %v %v", z, err)
	}
	for _, c := range []struct {
		ime  string
		do   *time.Time
		want bool
	}{
		{"aljmas_letva-dhmz_vodostaj_satni_2025.csv", &do, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2024.csv", &do, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2027.csv", &do, false},
		{"aljmas_letva-dhmz_vodostaj_satni_2027.csv", nil, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2019.csv", nil, false},
		{"bez-godine.csv", &do, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2008-2026.csv", &do, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2008-2020.csv", &do, false},
		{"aljmas_letva-dhmz_vodostaj_satni_2026-2027.csv", &do, true},
		{"aljmas_letva-dhmz_vodostaj_satni_2008-x.csv", &do, true},
	} {
		if g := godinaURazdoblju(c.ime, satAljmasa(2), c.do); g != c.want {
			t.Errorf("godinaURazdoblju(%s, do %v) = %t", c.ime, c.do, g)
		}
	}
}

// Nalaz pregleda #1117: niz u dvije datoteke, kasnija godina prva na
// popisu. Zapisi se slože po vremenu, pa zaglavljena vrijednost preko
// Nove godine ostane jedan redak.
func TestPreneseniIzDvijeDatoteke(t *testing.T) {
	koren := t.TempDir()
	d := filepath.Join(koren, "dunav", "proba")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	sat := func(h int) time.Time {
		return time.Date(2025, 12, 31, 22, 0, 0, 0, Zagreb).Add(time.Duration(h) * time.Hour)
	}
	pisi := func(ime string, od, do int) {
		var b strings.Builder
		b.WriteString("vrijeme;vrijednost\n")
		for h := od; h <= do; h++ {
			b.WriteString(sat(h).Format("2006-01-02 15:04:05") + ";150\n")
		}
		if err := os.WriteFile(filepath.Join(d, ime), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pisi("proba_hv-uzivo_vodostaj_satni_2025-2026.csv", 0, 4)
	pisi("proba_letva-hv_vodostaj_satni_2025.csv", 0, 1)
	pisi("proba_letva-hv_vodostaj_satni_2026.csv", 2, 4)
	n := &niz{izvor: "letva-hv", velicina: "vodostaj", vrsta: "satni", datoteke: []string{
		filepath.Join(d, "proba_letva-hv_vodostaj_satni_2026.csv"), filepath.Join(d, "proba_letva-hv_vodostaj_satni_2025.csv")}}
	z, err := zapisiURazdoblju(n, sat(0), nil)
	if err != nil || len(z) != 5 || !slices.IsSortedFunc(z, func(a, b zapis) int { return int(a.t - b.t) }) {
		t.Fatalf("zapisi nisu poredani: %v %v", z, err)
	}
	oznaka := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(0), Razlog: RazlogOznaka}
	preneseni, err := PreneseniRetci(koren, "proba", []KvarPrograma{oznaka}, Prijenos{Ziv: samoZivi})
	if err != nil || len(preneseni) != 1 || !preneseni[0].Od.Equal(sat(0)) || preneseni[0].Do != nil {
		t.Errorf("preneseni preko Nove godine: %+v %v", preneseni, err)
	}
}

// Raspon se piše u popis i čita natrag; kriva granica je greška retka.
func TestRasponUPopisuPrograma(t *testing.T) {
	koren := t.TempDir()
	dolje, gore := 90.5, 93.0
	do := satAljmasa(3)
	k := KvarPrograma{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do,
		Najmanje: &dolje, Najvise: &gore, Razlog: RazlogSusjed}
	if err := PisiKvarovePrograma(koren, []KvarPrograma{k}); err != nil {
		t.Fatal(err)
	}
	p, err := CitajKvarovePrograma(koren)
	if err != nil || len(p) != 1 || BrojUPopisu(p[0].Najmanje) != "90.5" || BrojUPopisu(p[0].Najvise) != "93" {
		t.Errorf("raspon iz popisa: %+v %v", p, err)
	}
	if BrojUPopisu(nil) != "" {
		t.Error("granica bez broja nije prazna")
	}
	for _, redak := range []string{"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;;x;;;oznaka\n", "aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;;;y;;oznaka\n"} {
		pisiPopisPrograma(t, koren, glavaPrograma+redak)
		if _, err := CitajKvarovePrograma(koren); err == nil || !strings.Contains(err.Error(), "naj") {
			t.Errorf("kriva granica %q: %v", redak, err)
		}
	}
}

// Čitač nizova čita razdoblje od najranijeg početka do najkasnijeg kraja
// redaka, a redak bez kraja ostavlja razdoblje bez kraja.
func TestNoviCitac(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2025, 3, 1, h, 0, 0, 0, time.UTC) }
	r := func(od, do int) KvarPrograma {
		d := sat(do)
		return KvarPrograma{Od: sat(od), Do: &d}
	}
	c := noviCitac([]KvarPrograma{r(5, 8), r(3, 10), r(4, 6)})
	if !c.od.Equal(sat(3)) || c.do == nil || !c.do.Equal(sat(10)) {
		t.Errorf("razdoblje %v–%v, želim 3–10 h", c.od, c.do)
	}
	if c := noviCitac([]KvarPrograma{r(5, 8), {Od: sat(6)}, r(4, 9)}); !c.od.Equal(sat(4)) || c.do != nil {
		t.Errorf("uz redak bez kraja razdoblje %v–%v", c.od, c.do)
	}
}

// Ručni izvori su očitanja s letve upisana u programu i njihov preračun;
// ostali preračuni i dojave nisu.
func TestRucniIzvor(t *testing.T) {
	for izvor, want := range map[string]bool{
		"cop-rucno": true, IzvorPreracunaRucnog: true, "preracun-bezdan": false, "hv-uzivo": false, "cop-rucno-kvar": false,
	} {
		if g := RucniIzvor(izvor); g != want {
			t.Errorf("RucniIzvor(%q) = %v, želim %v", izvor, g, want)
		}
	}
}
