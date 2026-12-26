package plato

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"gocop/internal/models"
)

// Izmišljene letve i brojke.

// Uz prag skoka od 30 cm pad je nagao kad je veći od 60 cm u satu.
func TestPadovi(t *testing.T) {
	sv := svojstva()
	sv.Prag = 30
	sv.Susjedi = []Susjed{{Letva: "gornja", Prag: 20, Raspon: &Raspon{Od: -200, Do: 900}}}
	visoka := isto(520, 6)
	for ime, c := range map[string]struct {
		t      []Tocka
		susjed []Tocka
		od, do int // sat početka i kraja pada; do −1 kad pada nema
		traje  bool
	}{
		"stoji nisko, susjed raste":   {niz(0, spoji(visoka, isto(20, 5))...), niz(0, od(500, 8, 11)...), 6, 10, true},
		"nema susjeda":                {niz(0, spoji(visoka, isto(20, 5))...), nil, 6, 10, true},
		"poskakuje nisko":             {niz(0, spoji(visoka, []float64{20, 60, 15, 70, 30})...), nil, 6, 10, true},
		"vratio se":                   {niz(0, spoji(visoka, isto(20, 5), isto(470, 3))...), nil, 6, 10, false},
		"susjed je i sam pao":         {niz(0, spoji(visoka, isto(420, 5))...), niz(0, spoji(isto(500, 6), od(480, -12, 5))...), 0, -1, false},
		"susjed u kvaru ne govori":    {niz(0, spoji(visoka, isto(420, 5))...), niz(0, spoji(isto(500, 6), isto(math.NaN(), 5))...), 6, 10, true},
		"susjed izvan raspona":        {niz(0, spoji(visoka, isto(420, 5))...), niz(0, spoji(isto(1200, 6), isto(300, 5))...), 6, 10, true},
		"pad od dva praga nije nagao": {niz(0, spoji(visoka, isto(460, 5))...), nil, 0, -1, false},
		"polako pada":                 {niz(0, od(520, -30, 16)...), nil, 0, -1, false},
	} {
		p := padovi(c.t, sv, map[string][]Tocka{"gornja": c.susjed})
		if c.do < 0 {
			if len(p) != 0 {
				t.Errorf("%s: %+v", ime, p)
			}
			continue
		}
		if len(p) != 1 || !p[0].Od.Equal(sat(c.od)) || !p[0].Do.Equal(sat(c.do)) || p[0].Prije != 520 || p[0].Traje != c.traje {
			t.Errorf("%s: %+v", ime, p)
		}
	}
}

// Kroz rupu u očitanjima voda smije pasti za prag po satu, i pad se ne
// pamti dulje od ProzorStanja.
func TestPadKrozRupuIRok(t *testing.T) {
	a := Tocka{Kad: sat(0), Cm: 520}
	if b := (Tocka{Kad: sat(10), Cm: 200}); nagliPad(a, b, 30) {
		t.Error("320 cm u deset sati nije nagli pad")
	}
	if b := (Tocka{Kad: sat(10), Cm: 20}); !nagliPad(a, b, 30) {
		t.Error("500 cm u deset sati je nagli pad")
	}
	p := padovi(niz(0, spoji(isto(520, 3), isto(20, 400))...), svojstva(), nil)
	if len(p) != 1 || p[0].Traje || p[0].Do.Sub(p[0].Od) != ProzorStanja {
		t.Errorf("dugi pad %+v", p)
	}
	if x := (Pad{Prije: 520, Cm: 20}); !x.krozPrag([]float64{600, 520}) || x.krozPrag([]float64{600, 20}) {
		t.Error("prag kroz koji je pala")
	}
}

// Pad iz baze čvora: Donji Brod padne s 520 na 20 cm, a Gornji Brod raste.
func TestPadoviStadija(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godisnjiSvakih(2020, 300, 250, 8, 100),
		"gornji-brod": godisnji(2020, 320, 1, 0),
	})
	upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji(od(500, 5, 5), isto(20, 6))...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, od(300, 2, 11)...)
	p := Novi(baza, arhiva, nil, nil)
	p.sada = func() time.Time { return sat(10) }
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	padoviSada := func() []Pad {
		t.Helper()
		p.stanice = nil // pragovi se mijenjaju u testu
		x, err := p.PadoviStadija(ctx, "donji-brod", sat(6), sat(10))
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if x := padoviSada(); x != nil {
		t.Errorf("letva bez pragova %+v", x)
	}
	pragovi := func(cm int) {
		t.Helper()
		if _, err := baza.Exec(`UPDATE stations SET prep_cm = ?`, cm); err != nil {
			t.Fatal(err)
		}
	}
	pragovi(600)
	if x := padoviSada(); len(x) != 0 {
		t.Errorf("nije bila u obrani %+v", x)
	}
	pragovi(450)
	if x := padoviSada(); len(x) != 1 || !x[0].Od.Equal(sat(5)) || !x[0].Do.Equal(sat(10)) || !x[0].Traje || x[0].Prije != 520 || x[0].Cm != 20 {
		t.Fatalf("pad %+v", x)
	}
	// prognoza pad ne vidi kao kvar
	tocke, err := p.Ocitanja(ctx, "donji-brod", sat(0), sat(10))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := p.Kvarovi(ctx, "donji-brod", tocke); err != nil || len(k) != 0 {
		t.Errorf("pad je ušao u kvarove %+v %v", k, err)
	}
	if x, err := p.PadoviStadija(ctx, "ustava-brod", sat(0), sat(10)); err != nil || x != nil {
		t.Errorf("izuzeta letva %+v %v", x, err)
	}
	if _, err := p.PadoviStadija(ctx, "gornji-brod", sat(0), sat(10)); !errors.Is(err, ErrNijeNauceno) {
		t.Errorf("nenaučena letva %v", err)
	}
	// nepouzdano ručno pad ne završava, pouzdano da
	upisi(t, baza, "d", models.ReadingSourceManual, 7, 25)
	if _, err := baza.Exec(`UPDATE readings SET vrsta_biljeske = ? WHERE source = ?`, models.BiljeskaNepouzdano, models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	if x := padoviSada(); len(x) != 1 || !x[0].Traje {
		t.Errorf("uz nepouzdano ručno %+v", x)
	}
	upisi(t, baza, "d", models.ReadingSourceManual, 8, 25)
	if x := padoviSada(); len(x) != 1 || x[0].Traje || !x[0].Do.Equal(sat(7)) {
		t.Errorf("uz ručno %+v", x)
	}
	// baza se ne da pročitati
	if _, err := baza.Exec(`ALTER TABLE readings RENAME TO readings_x`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.doRucnog(ctx, "d", []Pad{{Od: sat(5), Do: sat(10)}}, nil); err == nil {
		t.Error("greška čitanja ručnih očitanja nije javljena")
	}
	if _, err := p.PadoviStadija(ctx, "donji-brod", sat(6), sat(10)); err == nil {
		t.Error("greška čitanja nije javljena")
	}
}

// Ručno očitanje uz pad u 5 h, s 520 na 20 cm, kroz prag od 450 cm: nisko
// ga završava, i kad je iz istog sata (od pola sata prije punog), a visoko
// ne, jer uređaj i dalje javlja nisko.
func TestRucnoUzPad(t *testing.T) {
	ctx := context.Background()
	type rucno struct {
		min int // minuta od 5 h
		cm  int
	}
	for ime, c := range map[string]struct {
		rucno []rucno
		do    int // zadnji sat pada; −1 kad pada nema
		traje bool
	}{
		"prije sata pada":                 {[]rucno{{-31, 20}}, 10, true},
		"pola sata prije punog":           {[]rucno{{-30, 20}}, -1, false},
		"u punom satu":                    {[]rucno{{0, 20}}, -1, false},
		"kraj istog sata":                 {[]rucno{{29, 22}}, -1, false},
		"idući sat":                       {[]rucno{{30, 22}}, 5, false},
		"poslije punog sata":              {[]rucno{{200, 22}}, 7, false},
		"visoko u istom satu":             {[]rucno{{0, 515}}, 10, true},
		"visoko poslije":                  {[]rucno{{120, 505}}, 10, true},
		"ispod praga, ali iznad polovice": {[]rucno{{0, 440}}, 10, true},
		"najprije visoko, pa nisko":       {[]rucno{{0, 515}, {180, 25}}, 7, false},
	} {
		baza := probnaBaza(t)
		upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji(od(500, 5, 5), isto(20, 6))...)
		if _, err := baza.Exec(`UPDATE stations SET prep_cm = 450`); err != nil {
			t.Fatal(err)
		}
		for i, r := range c.rucno {
			upisi(t, baza, "d", models.ReadingSourceManual, 50+i, float64(r.cm))
			if _, err := baza.Exec(`UPDATE readings SET measured_at = ? WHERE measured_at = ?`, sat(5).Add(time.Duration(r.min)*time.Minute).UTC(), sat(50+i).UTC()); err != nil {
				t.Fatal(err)
			}
		}
		p := Novi(baza, nil, nil, nil)
		p.sada = func() time.Time { return sat(10) }
		p.zapamti(p.svojstva, "donji-brod", Svojstva{Prag: 30})
		x, err := p.PadoviStadija(ctx, "donji-brod", sat(6), sat(10))
		if err != nil {
			t.Fatal(err)
		}
		if c.do < 0 {
			if len(x) != 0 {
				t.Errorf("%s: %+v", ime, x)
			}
			continue
		}
		if len(x) != 1 || !x[0].Do.Equal(sat(c.do)) || x[0].Traje != c.traje {
			t.Errorf("%s: %+v", ime, x)
		}
	}
}

// Vodostaj ispod kojeg ručno očitanje potvrđuje pad: polovica pada ili niži
// prag kroz koji je uređaj pao. Pragovi ispod pada ne broje se.
func TestPotvrdaPada(t *testing.T) {
	for _, c := range []struct{ prije, cm, granica float64 }{{520, 20, 270}, {520, 440, 450}, {620, 460, 500}} {
		if g := (Pad{Prije: c.prije, Cm: c.cm}).potvrda([]float64{450, 500}); g != c.granica {
			t.Errorf("%v → %v: %v", c.prije, c.cm, g)
		}
	}
}

// Povratak iz prepoznatog kvara nije pad: uređaj je sat-dva javljao 1100 cm,
// pa se vratio na vodu.
func TestPovratakIzKvaraNijePad(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godisnjiSvakih(2020, 400, 30, 8, 100),
		"gornji-brod": godisnji(2020, 320, 1, 0),
	})
	upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji(isto(410, 5), []float64{1100, 1120, 1105}, isto(412, 4))...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, od(300, 2, 12)...)
	if _, err := baza.Exec(`UPDATE stations SET prep_cm = 450`); err != nil {
		t.Fatal(err)
	}
	p := Novi(baza, arhiva, nil, nil)
	p.sada = func() time.Time { return sat(11) }
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if x, err := p.PadoviStadija(ctx, "donji-brod", sat(0), sat(11)); err != nil || len(x) != 0 {
		t.Errorf("povratak iz kvara %+v %v", x, err)
	}
}
