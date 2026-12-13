package propisi

import (
	"slices"
	"testing"
)

// Istoznačnice službe: korijen sa svojom skupinom, a kraći korijen samo
// cijeli, da „pravilnik” ne postane „ovlast”
func TestIstoznacnice(t *testing.T) {
	if g := Istoznacnice("obvez"); !slices.Equal(g, []string{"obvez", "duznost", "zadac", "zadat"}) {
		t.Errorf("obveze: %v", g)
	}
	if g := Istoznacnice("ovlastenj"); !slices.Equal(g, []string{"ovlastenj", "prav"}) {
		t.Errorf("ovlaštenja: %v", g)
	}
	if g := Istoznacnice("pravilnik"); !slices.Equal(g, []string{"pravilnik"}) {
		t.Errorf("pravilnik: %v", g)
	}
	grupe := GrupeKorijena(Korijeni("dužnosti rukovoditelja"))
	if len(grupe) != 2 || grupe[0][0] != "duznost" || len(grupe[1]) != 1 {
		t.Fatalf("grupe: %v", grupe)
	}
	if svi := SviKorijeni(grupe); len(svi) != 5 || svi[4] != grupe[1][0] {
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
