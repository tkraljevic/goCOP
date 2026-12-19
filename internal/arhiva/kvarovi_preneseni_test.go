package arhiva

import (
	"os"
	"path/filepath"
	"slices"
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

// Redak živog izvora prenese se na ostale dojave letve iste veličine koje
// u tim satima imaju zapis, s rasponom krivih vrijednosti živog izvora.
// Gradnja iz uvezenog niza odvoji samo istu krivu vrijednost, a druga
// vrijednost istog niza u tim satima i ispravan drugi uređaj ostaju.
func TestPreneseniRetci(t *testing.T) {
	koren, baza := stabloSDojavama(t)
	do := satAljmasa(3)
	zivi := []KvarPrograma{
		{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do,
			Napomena: NapomenaSusjeda + "bilje", Razlog: RazlogSusjed},
		{Letva: "aljmas", Izvor: "geolux-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do, Razlog: RazlogSusjed},
	}
	preneseni, err := PreneseniRetci(koren, "aljmas", zivi, samoZivi)
	if err != nil {
		t.Fatal(err)
	}
	var izvori []string
	for _, k := range preneseni {
		izvori = append(izvori, k.Izvor+"/"+k.Velicina)
		if !k.Od.Equal(satAljmasa(2)) || k.Do == nil || !k.Do.Equal(do) || BrojUPopisu(k.Najmanje) != "90" ||
			BrojUPopisu(k.Najvise) != "93" || k.Susjed() != "bilje" {
			t.Errorf("prenesen redak %+v", k)
		}
	}
	if want := []string{"geolux/vodostaj", "letva-dhmz/vodostaj"}; !slices.Equal(izvori, want) {
		t.Errorf("preneseno na %v, želim %v", izvori, want)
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

// Oznaka koja traje prenese se bez kraja, s rasponom svega što je živi
// izvor javio od početka oznake.
func TestPreneseniRetciOznakeKojaTraje(t *testing.T) {
	koren, _ := stabloSDojavama(t)
	oznaka := KvarPrograma{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(3), Napomena: "stoji", Razlog: RazlogOznaka}
	preneseni, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{oznaka}, samoZivi)
	if err != nil || len(preneseni) != 3 {
		t.Fatalf("oznaka koja traje: %+v %v", preneseni, err)
	}
	for _, k := range preneseni {
		if k.Do != nil || BrojUPopisu(k.Najmanje) != "83" || BrojUPopisu(k.Najvise) != "93" || k.Razlog != RazlogOznaka {
			t.Errorf("prenesena oznaka %+v", k)
		}
	}
	// živi izvor bez zapisa u tim satima nema što prenijeti
	oznaka.Od = satAljmasa(5)
	if preneseni, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{oznaka}, samoZivi); err != nil || len(preneseni) != 0 {
		t.Errorf("bez zapisa živog izvora: %+v %v", preneseni, err)
	}
}

func TestPreneseniRetciGreske(t *testing.T) {
	if _, err := PreneseniRetci(filepath.Join(t.TempDir(), "nema"), "aljmas", nil, samoZivi); err == nil {
		t.Error("stablo kojeg nema prošlo je bez greške")
	}
	do := satAljmasa(3)
	k := KvarPrograma{Letva: "aljmas", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: satAljmasa(2), Do: &do}
	for _, kvaran := range []string{"aljmas_hv-uzivo_vodostaj_satni_2025.csv", "aljmas_letva-dhmz_vodostaj_satni_2025.csv"} {
		koren, _ := stabloSDojavama(t)
		if err := os.WriteFile(filepath.Join(koren, "dunav", "aljmas", kvaran), []byte("vrijeme;vrijednost\nnije vrijeme;91\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := PreneseniRetci(koren, "aljmas", []KvarPrograma{k}, samoZivi); err == nil {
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
	} {
		if g := godinaURazdoblju(c.ime, satAljmasa(2), c.do); g != c.want {
			t.Errorf("godinaURazdoblju(%s, do %v) = %t", c.ime, c.do, g)
		}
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
