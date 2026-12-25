package web

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"

	"gocop/internal/models"
)

// stalnaPrognoza je prognoza koja stoji na cm, s rasponom ± raspon.
func stalnaPrognoza(izdano time.Time, sati int, cm, raspon float64) *PrognozaNiza {
	p := nizPrognoze(izdano, sati)
	for i := range p.Tocke {
		p.Tocke[i].Vrijednost, p.Tocke[i].Dolje, p.Tocke[i].Gore = cm, cm-raspon, cm+raspon
	}
	return p
}

// mirnaOcitanja su satna očitanja koja stoje na cm, uz jedan stari vrh i jedno
// staro dno, da os bude visoka.
func mirnaOcitanja(kraj time.Time, sati int, cm, dno, vrh float64) []models.SpojenaVrijednost {
	niz := nizOcitanja(kraj, sati)
	for i := range niz {
		niz[i].Vrijednost = cm
	}
	niz[5].Vrijednost, niz[30].Vrijednost = dno, vrh
	return niz
}

// provjeriBrojeveGrafa vraća što na grafu ne valja: broj koji nije cijeli s iste
// strane praga kao njegova točka, koji izlazi iz slike ili stoji preko drugog.
// „sada” se ne izostavlja, pa smije stajati preko praga ako je točno u visini
// točke (jer drugog mjesta nema).
func provjeriBrojeveGrafa(c *Chart) []string {
	var lose []string
	font := fontOznakePrognoze(c.Uzak)
	type broj struct {
		ime    string
		tockaY float64
		okvir  okvirSVG
	}
	brojevi := []broj{{"sada " + c.Zadnje.Vrijednost, c.Zadnje.Y, c.Zadnje.mjesto(c.Uzak).okvir(fontZadnjeg(c.Uzak))}}
	for _, o := range c.Prognoza7h {
		if o.uz && o.mjesto(font).x0 <= c.Zadnje.X {
			lose = append(lose, "u 7 h "+o.Tekst+" stoji uz točku, ali preko crte „sada”")
		}
		brojevi = append(brojevi, broj{"u 7 h " + o.Tekst, o.Y, o.mjesto(font).okvir(font)})
	}
	for i, b := range brojevi {
		uVisini := i == 0 && math.Abs((b.okvir.y0+b.okvir.y1)/2-b.tockaY) < 0.1
		for _, p := range c.PragoviGrafa {
			if uVisini {
				break
			}
			if b.tockaY <= p.Y && b.okvir.y1 > p.Y || b.tockaY > p.Y && b.okvir.y0 < p.Y {
				lose = append(lose, fmt.Sprintf("%s: točka na %.0f, broj %.0f–%.0f, prag %.0f", b.ime, b.tockaY, b.okvir.y0, b.okvir.y1, p.Y))
			}
		}
		if b.okvir.x0 < 0 || b.okvir.x1 > float64(c.Width) || b.okvir.y0 < 0 || b.okvir.y1 > c.OsX1()-visinaBroja*fontDana(c.Uzak) {
			lose = append(lose, fmt.Sprintf("%s izlazi iz slike: %+v", b.ime, b.okvir))
		}
		for _, d := range brojevi[:i] {
			if preklapaOkvir(b.okvir, d.okvir) {
				lose = append(lose, fmt.Sprintf("%s je preko %s", b.ime, d.ime))
			}
		}
	}
	return lose
}

var oblikeGrafa = map[string]func([]models.SpojenaVrijednost, string, *models.Station, []models.HQKrivulja, *PrognozaNiza) *Chart{
	"široki": crtajNizSPrognozom, "uski": crtajNizUzakSPrognozom}

// Voda stoji između dva praga koji su na slici blizu: broju nema mjesta ni iznad
// ni ispod točke, pa stoji uz nju, u njezinoj visini, a ne preko praga.
func TestBrojIzmedjuBliskihPragovaStojiUzTocku(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 12, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := stSPragovima(cmPtr(300), cmPtr(345), nil, nil)
	for oblik, crtaj := range oblikeGrafa {
		c := crtaj(mirnaOcitanja(izdano, 48, 322, 100, 700), "vodostaj", st, nil, stalnaPrognoza(izdano, 72, 322, 60))
		if len(c.Prognoza7h) != 3 || c.Zadnje.Vrijednost != "322" {
			t.Fatalf("%s: vrijednosti u 7 h %d, sada %q", oblik, len(c.Prognoza7h), c.Zadnje.Vrijednost)
		}
		for _, l := range provjeriBrojeveGrafa(c) {
			t.Errorf("%s: %s", oblik, l)
		}
		for _, o := range c.Prognoza7h {
			if !o.uz || math.Abs(o.TekstX-o.X) < sirinaBroja(o.Tekst, fontOznakePrognoze(c.Uzak))/2+krugTocke {
				t.Errorf("%s: broj nije uz točku: %+v", oblik, o)
			}
		}
	}
}

// Između pragova koji su bliži nego što je broj visok nema mjesta ni u visini
// točke: vrijednost u 7 h izostaje, a „sada” ostaje, u visini točke.
func TestBrojBezMjestaIzostaje(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 12, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	st := stSPragovima(cmPtr(300), cmPtr(306), nil, nil)
	for oblik, crtaj := range oblikeGrafa {
		c := crtaj(mirnaOcitanja(izdano, 48, 303, 100, 700), "vodostaj", st, nil, stalnaPrognoza(izdano, 72, 303, 60))
		if len(c.Prognoza7h) != 0 {
			t.Errorf("%s: broj stoji preko praga: %+v", oblik, c.Prognoza7h)
		}
		m := c.Zadnje.mjesto(c.Uzak).okvir(fontZadnjeg(c.Uzak))
		if c.Zadnje.Vrijednost != "303" || math.Abs((m.y0+m.y1)/2-c.Zadnje.Y) > 1 {
			t.Errorf("%s: „sada” %+v nije u visini točke", oblik, c.Zadnje)
		}
	}
}

// Voda raste kroz dva bliska praga, a sutrašnja vrijednost ima mjesta samo uz
// točku: ne smije stati lijevo preko crte „sada”, iznad današnje točke, jer bi se
// čitala kao sadašnji vodostaj.
func TestSutrasnjaVrijednostNijePrekoCrteSada(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	niz := nizOcitanja(zadnje, 7*24)
	for i := range niz {
		niz[i].Vrijednost = math.Round(322 - 1.1*float64(len(niz)-1-i))
	}
	prog := nizPrognoze(zadnje.Add(-9*time.Hour), 144)
	for i := range prog.Tocke {
		v, d := 312+58*math.Sin(float64(i)/75), 2+0.3*float64(i)
		prog.Tocke[i].Vrijednost, prog.Tocke[i].Dolje, prog.Tocke[i].Gore = v, v-d, v+d
	}
	for oblik, crtaj := range oblikeGrafa {
		c := crtaj(niz, "vodostaj", stSPragovima(cmPtr(330), cmPtr(352), cmPtr(450), nil), nil, prog)
		if lose := provjeriBrojeveGrafa(c); len(lose) > 0 || len(c.Prognoza7h) < 4 {
			t.Errorf("%s: vrijednosti u 7 h %d, %v", oblik, len(c.Prognoza7h), lose)
		}
	}
}

// „sada” u satima pred 7 h stoji tik do prve vrijednosti prognoze: ona izostaje
// kad bi stala preko „sada”, a kad ima mjesta, ostaje.
func TestVrijednostU7hNeIdePrekoSada(t *testing.T) {
	for oblik, crtaj := range oblikeGrafa {
		for sat := 0; sat < 7; sat++ {
			zadnje := time.Date(2026, 12, 25, sat, 0, 0, 0, models.Zagreb)
			sVremenomGrafa(t, zadnje)
			c := crtaj(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, nizPrognoze(zadnje, 144))
			if lose := provjeriBrojeveGrafa(c); len(lose) > 0 {
				t.Errorf("%s, sada %d h: %v", oblik, sat, lose)
			}
			if c.Zadnje.Vrijednost != "300" || len(c.Prognoza7h) < 5 {
				t.Errorf("%s, sada %d h: sada %q, vrijednosti u 7 h %d", oblik, sat, c.Zadnje.Vrijednost, len(c.Prognoza7h))
			}
			if prva := c.Prognoza7h[0].X-c.Zadnje.X < 30; sat == 0 && oblik == "široki" && !prva {
				t.Errorf("%s: vrijednost u 7 h izostala je iako ima mjesta", oblik)
			}
		}
	}
}

// slucajanGraf je graf izmišljene letve sa slučajnom vodom, prognozom, rasponom i
// pragovima.
func slucajanGraf(r *rand.Rand, uzak bool, kraj time.Time) *Chart {
	razina, hod := 100+r.Float64()*500, 5+r.Float64()*150
	faza := r.Float64() * 6
	niz := nizOcitanja(kraj, 24*(2+r.Intn(8)))
	for i := range niz {
		niz[i].Vrijednost = math.Round(razina + hod*math.Sin(faza+float64(i)/30))
	}
	prog := nizPrognoze(kraj.Add(-time.Duration(r.Intn(8))*time.Hour), 144)
	zadnja, nagib, raspon := niz[len(niz)-1].Vrijednost, r.Float64()*3-1.5, r.Float64()
	for i := range prog.Tocke {
		v := zadnja + nagib*float64(i)
		prog.Tocke[i].Vrijednost, prog.Tocke[i].Dolje, prog.Tocke[i].Gore = v, v-raspon*float64(i), v+raspon*float64(i)
	}
	prvi := int(razina-hod) + r.Intn(int(2*hod)+1)
	drugi := prvi + 15 + r.Intn(120)
	treci := drugi + 15 + r.Intn(120)
	st := stSPragovima(&prvi, &drugi, &treci, nil)
	if uzak {
		return crtajNizUzakSPrognozom(niz, "vodostaj", st, nil, prog)
	}
	return crtajNizSPrognozom(niz, "vodostaj", st, nil, prog)
}

// Na slučajnim grafovima nijedan broj nije s krive strane praga, preko drugog
// broja ni izvan slike.
func TestBrojeviNaSlucajnimGrafovima(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 5, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, kraj)
	r := rand.New(rand.NewSource(7))
	brojeva := 0
	for i := 0; i < 400; i++ {
		c := slucajanGraf(r, i%2 == 1, kraj.Add(time.Duration(r.Intn(24))*time.Hour))
		brojeva += len(c.Prognoza7h) + 1
		if lose := provjeriBrojeveGrafa(c); len(lose) > 0 {
			t.Errorf("graf %d (uzak: %v): %v", i, c.Uzak, lose)
		}
	}
	if brojeva < 1500 {
		t.Errorf("na 400 grafova samo %d brojeva", brojeva)
	}
}
