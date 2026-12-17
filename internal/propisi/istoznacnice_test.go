package propisi

import (
	"slices"
	"strings"
	"testing"
)

// Istoznačnice službe: korijen sa svojom skupinom, a kraći korijen samo
// cijeli, da „pravilnik” ne postane „ovlast”
func TestIstoznacnice(t *testing.T) {
	if g := Istoznacnice("obvez"); !slices.Equal(g, []string{"obvez", "obavez", "duznost",
		"duzan$", "duzna$", "duzni$", "duzno$", "duzne$", "zadac", "zadat"}) {
		t.Errorf("obveze: %v", g)
	}
	if g := Istoznacnice("obavez"); len(g) != 10 || g[1] != "obvez" {
		t.Errorf("obaveze: %v", g)
	}
	if g := Istoznacnice("ovlastenj"); !slices.Equal(g, []string{"ovlastenj", "pravo$", "prava$", "pravu$", "pravom$", "pravima$"}) {
		t.Errorf("ovlaštenja: %v", g)
	}
	if g := Istoznacnice("prav"); !slices.Equal(g, []string{"prav", "ovlast"}) {
		t.Errorf("prava: %v", g)
	}
	if g := Istoznacnice("pravilnik"); !slices.Equal(g, []string{"pravilnik"}) {
		t.Errorf("pravilnik: %v", g)
	}
	grupe := GrupeKorijena(Korijeni("dužnosti rukovoditelja"))
	if len(grupe) != 2 || grupe[0][0] != "duznost" || len(grupe[1]) != 1 {
		t.Fatalf("grupe: %v", grupe)
	}
	if svi := SviKorijeni(grupe); len(svi) != 11 || svi[10] != grupe[1][0] {
		t.Errorf("svi korijeni: %v", svi)
	}
}

// Riječ se broji samo kad korijen počinje riječ, ne usred nje
func TestImaSveGrupe(t *testing.T) {
	grupe := [][]string{{"obvez", "duznost"}, {"rukovodit"}}
	if !ImaSveGrupe(Svedi("Dužnosti rukovoditelja dionice"), grupe) {
		t.Error("istoznačnica nije prepoznata")
	}
	if ImaSveGrupe(Svedi("Rukovoditelj ima prava"), grupe) {
		t.Error("bez obveza prošlo")
	}
	if ImaNekiKorijen(Svedi("neobvezno"), []string{"obvez"}) {
		t.Error("korijen usred riječi prošao")
	}
}

// Svaka istoznačnica kraća od pet slova ima svoje cijele oblike, inače bi
// se u tekstu tražila kao početak riječi
func TestKratkeIstoznacniceImajuOblike(t *testing.T) {
	for _, s := range skupineIstoznacnica {
		for _, a := range s {
			if len(a) < 5 && len(obliciKratkih[a]) == 0 {
				t.Errorf("%q nema cijelih oblika", a)
			}
		}
	}
}

// Oblik s oznakom cijele riječi ne nalazi pravilnik ni pravovremeno, a
// isječak ističe samo cijelu riječ
func TestCijeliOblik(t *testing.T) {
	g := Istoznacnice("ovlast")
	for _, tekst := range []string{"Pravilnik donosi ministar.", "Javlja se pravovremeno.", "pravne osobe"} {
		if ImaNekiKorijen(Svedi(tekst), g) {
			t.Errorf("%q prošlo uz ovlasti", tekst)
		}
	}
	if !ImaNekiKorijen(Svedi("Vodočuvar ima prava i dužnosti."), g) || !ImaNekiKorijen(Svedi("po pravu"), g) {
		t.Error("cijeli oblik nije nađen")
	}
	if k, cijela := BezOznake("pravo$"); k != "pravo" || !cijela {
		t.Errorf("bez oznake: %q %v", k, cijela)
	}
	kk := Isjecak("Pravovremeno javi, to je tvoje pravo.", g, 200)
	var istaknuto []string
	for _, k := range kk {
		if k.Istaknuto {
			istaknuto = append(istaknuto, k.Tekst)
		}
	}
	if !slices.Equal(istaknuto, []string{"pravo"}) {
		t.Errorf("istaknuto %v", istaknuto)
	}
}

// I provjera „sve riječi upita” (središte isječka, ImaSveKorijene) traži
// oblik s oznakom kao cijelu riječ: „pravovremeno” nije „pravo”
func TestSviKorijeniCijelaRijec(t *testing.T) {
	if ImaSveKorijene(Svedi("Vodočuvar javlja pravovremeno."), []string{"vodocuvar", "pravo$"}) {
		t.Error("pravovremeno prošlo kao pravo")
	}
	if !ImaSveKorijene(Svedi("Vodočuvar ima pravo javiti."), []string{"vodocuvar", "pravo$"}) {
		t.Error("cijela riječ nije nađena")
	}
	if !ImaSveKorijene(Svedi("vodočuvari"), []string{"vodocuvar"}) {
		t.Error("korijen bez oznake mora biti početak riječi")
	}
}

// Prozor blizine ne reže riječ: „pravovremeno” odmah iza granice od 80
// znakova nije cijela riječ „pravo”
func TestKrajBlizineNeRezeRijec(t *testing.T) {
	sv := []rune(Svedi("obveza " + strings.Repeat("a", 67) + " pravovremeno"))
	if sviUnutar(sv, []string{"obvez", "pravo$"}, 0, blizina) != true {
		t.Fatal("primjer ne reže riječ na granici")
	}
	kraj := krajBlizine(sv, 0)
	if kraj != len(sv) || sviUnutar(sv, []string{"obvez", "pravo$"}, 0, kraj) {
		t.Errorf("kraj %d od %d", kraj, len(sv))
	}
	if k := krajBlizine([]rune("ab\ncd"), 0); k != 2 {
		t.Errorf("preko retka: %d", k)
	}
}
