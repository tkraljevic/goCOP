package web

import (
	"strings"
	"testing"
	"time"
)

func pf(v float64) *float64 { return &v }

// Rečenica rijeke: pada/raste/stabilna, jedna točka na kraju, novi zabilježeni
// vodostaj samo kad se razlikuje i zaokružen.
func TestRecenicaRijeke(t *testing.T) {
	naslovi := []string{"pet 2.10.", "sub 3.10.", "ned 4.10.", "pon 5.10.", "uto 6.10."}
	osijek := postajaSazetka{Ime: "Osijek", Sada: pf(-193), Naslovi: naslovi,
		Dani: []*float64{pf(-196), pf(-197), pf(-199), pf(-200), pf(-200.6)}, Min: &Krajnost{Cm: -201, Godina: 2026}}
	s := recenicaRijeke("Drava", []postajaSazetka{osijek})
	if !strings.HasPrefix(s, "Drava pada: Osijek s −193 na −201 cm do 6. 10.") || strings.Contains(s, "..") {
		t.Errorf("rečenica: %q", s)
	}
	if strings.Contains(s, "novi zabilježeni") {
		t.Errorf("−200,6 zaokruženo je −201, isto kao dosadašnji minimum: %q", s)
	}
	batina := postajaSazetka{Ime: "Batina", Sada: pf(-131), SadaQ: pf(539), Naslovi: naslovi,
		Dani: []*float64{pf(-143), pf(-145), pf(-148), pf(-149), pf(-148)}, DaniQ: []*float64{nil, nil, nil, nil, pf(454)},
		Min: &Krajnost{Cm: -147, Godina: 2026}}
	s = recenicaRijeke("Dunav", []postajaSazetka{batina})
	for _, zeli := range []string{"Dunav pada", "protok s 539 na 454 m³/s", "novi zabilježeni vodostaj: Batina (−149 cm 5. 10., dosad najniže −147 cm, 2026.)"} {
		if !strings.Contains(s, zeli) {
			t.Errorf("nema %q u %q", zeli, s)
		}
	}
	if s := recenicaRijeke("Mura", []postajaSazetka{{Ime: "Goričan", Sada: pf(73), Naslovi: naslovi, Dani: []*float64{pf(72)}}}); s != "Mura je stabilna." {
		t.Errorf("mirna Mura: %q", s)
	}
}

// Natpisi dana su „pet 13. 11.” s razmakom; sažetak je od njih uzimao samo
// mjesec pa je u Excelu svugdje pisalo „11.”.
func TestDanSOblici(t *testing.T) {
	for ulaz, treba := range map[string]string{
		"pet 13. 11.": "13. 11.",
		"pet 2.10.":   "2. 10.",
		"18. 11.":     "18. 11.",
		"":            "",
	} {
		if s := danS(ulaz); s != treba {
			t.Errorf("danS(%q) = %q, treba %q", ulaz, s, treba)
		}
	}
	if d, _ := daniPregleda(time.Date(2026, 11, 12, 22, 0, 0, 0, time.UTC)); danS(d[0]) != "13. 11." || danS(d[5]) != "18. 11." {
		t.Errorf("dani pregleda %v daju %q i %q", d, danS(d[0]), danS(d[5]))
	}
}

// Letvi kojoj u „Sada” nije mjerenje (nije izmjereno) Sažetak ne računa
// kretanje, ni u stupcu ni u rečenici rijeke. Brojevi su izmišljeni.
func TestSazetakBezKretanjaOdNeizmjerenog(t *testing.T) {
	naslovi := []string{"pet 2. 10."}
	izmjerena := postajaSazetka{Ime: "Izmišljena Greda", Sada: pf(100), Naslovi: naslovi, Dani: []*float64{pf(150)}}
	bez := postajaSazetka{Ime: "Izmišljeni Brod", Sada: pf(1400), Naslovi: naslovi, Dani: []*float64{pf(130)}, NijeIzmjereno: true}
	if g := izmjerena.kretanje(); g != "↑ raste 50 cm" {
		t.Errorf("izmjerena: %q", g)
	}
	for _, s := range []struct {
		kraj  float64
		zelim string
	}{{60, "↓ pada 40 cm"}, {102, "→ stagnacija"}, {98, "→ stagnacija"}, {97, "↓ pada 3 cm"}, {103, "↑ raste 3 cm"}} {
		p := izmjerena
		p.Dani = []*float64{pf(s.kraj)}
		if g := p.kretanje(); g != s.zelim {
			t.Errorf("kraj %v: %q, želim %q", s.kraj, g, s.zelim)
		}
	}
	if g := (postajaSazetka{Sada: pf(100)}).kretanje(); g != "—" {
		t.Errorf("bez prognoze: %q", g)
	}
	if g := bez.kretanje(); g != "—" {
		t.Errorf("nije izmjereno: %q", g)
	}
	if s := recenicaRijeke("Primjerica", []postajaSazetka{bez}); s != "" {
		t.Errorf("rečenica samo od neizmjerene: %q", s)
	}
	if s := recenicaRijeke("Primjerica", []postajaSazetka{izmjerena, bez}); !strings.Contains(s, "Izmišljena Greda s 100 na 150 cm") {
		t.Errorf("rečenica: %q", s)
	}
	// izmjereni uz neizmjereni: stabilan Dunav, a protok vlastite krivulje
	s := recenicaRijeke("Dunav", []postajaSazetka{bez, {Ime: "Izmišljena Greda", Sada: pf(100), SadaQ: pf(12),
		Naslovi: naslovi, Dani: []*float64{pf(110)}, DaniQ: []*float64{pf(15)}}, {Ime: "Izmišljeni Gaj", Sada: pf(100),
		Naslovi: naslovi, Dani: []*float64{pf(90)}}})
	if !strings.HasPrefix(s, "Dunav je stabilan: Izmišljena Greda s 100 na 110 cm do 2. 10. (protok s 12 na 15 m³/s)") {
		t.Errorf("Dunav: %q", s)
	}
	if p := postajaIzLetve(LetvaPrognoze{Naziv: "Izmišljeni Brod", SadaRazlogDugi: BezMjerenjaKvar}); !p.NijeIzmjereno {
		t.Error("postaja iz letve bez mjerenja")
	}
}
