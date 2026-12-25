package web

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
)

// poredanNiz je kopija niza poredana po vremenu.
func poredanNiz(vals []models.SpojenaVrijednost) []models.SpojenaVrijednost {
	red := append([]models.SpojenaVrijednost(nil), vals...)
	sort.Slice(red, func(i, j int) bool { return red[i].Kad.Before(red[j].Kad) })
	return red
}

// dioniceNiza dijeli poredani niz na neprekinute dionice. Rupa u nizu ne smije
// se povući ravnom crtom: to bi tvrdilo da podatak postoji ondje gdje ga nema.
// Dijeli se prije prorjeđivanja: rijetke točke imaju veće razmake, pa bi po
// njima rupa od nekoliko sati izgledala kao uobičajen razmak.
func dioniceNiza(pts []models.SpojenaVrijednost) [][]models.SpojenaVrijednost {
	prag := prazninaPrag(pts)
	var out [][]models.SpojenaVrijednost
	od := 0
	for i := 1; i < len(pts); i++ {
		if prag > 0 && pts[i].Kad.Sub(pts[i-1].Kad) > prag {
			out, od = append(out, pts[od:i]), i
		}
	}
	return append(out, pts[od:])
}

// prorijediDionice svodi dionice dugačkog niza na oko ciljBroj točaka ukupno.
func prorijediDionice(dionice [][]models.SpojenaVrijednost, ciljBroj int) [][]models.SpojenaVrijednost {
	ukupno := 0
	for _, d := range dionice {
		ukupno += len(d)
	}
	if ciljBroj < 4 || ukupno <= ciljBroj {
		return dionice
	}
	kosara := ukupno * 2 / ciljBroj
	if kosara < 2 {
		return dionice
	}
	out := make([][]models.SpojenaVrijednost, 0, len(dionice))
	for _, d := range dionice {
		out = append(out, prorijediDionicu(d, kosara))
	}
	return out
}

// prorijediDionicu iz svake košare uzima najnižu i najvišu vrijednost. Vrh vala
// tako ostaje; uzimanje svake n-te izgubilo bi ga. Prva i zadnja točka ostaju
// uvijek: zadnja je na grafu „sada”, pa ondje ne smije stajati vrh od prije
// nekoliko sati, a rubovi dionice kažu gdje rupa počinje i gdje završava.
func prorijediDionicu(d []models.SpojenaVrijednost, kosara int) []models.SpojenaVrijednost {
	zadnja := len(d) - 1
	out := []models.SpojenaVrijednost{d[0]}
	uzeta := 0
	dodaj := func(i int) {
		if i > uzeta {
			out, uzeta = append(out, d[i]), i
		}
	}
	for i := 0; i < len(d); i += kosara {
		naj, nis := i, i
		for j := i; j < min(i+kosara, len(d)); j++ {
			if d[j].Vrijednost > d[naj].Vrijednost {
				naj = j
			}
			if d[j].Vrijednost < d[nis].Vrijednost {
				nis = j
			}
		}
		dodaj(min(naj, nis))
		dodaj(max(naj, nis))
	}
	dodaj(zadnja)
	return out
}

// nacrtajDionice crta izmjereno: svaku dionicu svojom crtom i plohom, a
// dionicu od jednog očitanja točkom, jer se crta od jedne točke ne vidi.
func nacrtajDionice(c *Chart, dionice [][]models.SpojenaVrijednost, xOf func(time.Time) float64,
	yOf func(float64) float64, oznaka func(float64) string) {
	var crta, ploha strings.Builder
	dno := c.DnoY()
	for _, d := range dionice {
		prva := len(c.Points)
		potez := " M"
		for _, p := range d {
			t := ChartPoint{X: xOf(p.Kad), Y: yOf(p.Vrijednost), Level: int(math.Round(p.Vrijednost)), At: p.Kad,
				Vrijednost: p.Vrijednost, Oznaka: oznaka(p.Vrijednost)}
			c.Points = append(c.Points, t)
			fmt.Fprintf(&crta, "%s%.1f %.1f", potez, t.X, t.Y)
			fmt.Fprintf(&ploha, "%s%.1f %.1f", potez, t.X, t.Y)
			potez = " L"
		}
		zadnja := c.Points[len(c.Points)-1]
		c.mjereno = append(c.mjereno, [2]time.Time{d[0].Kad, zadnja.At})
		fmt.Fprintf(&ploha, " L%.1f %.1f L%.1f %.1f Z", zadnja.X, dno, c.Points[prva].X, dno)
		if len(d) == 1 {
			c.Osamljene = append(c.Osamljene, zadnja)
		}
	}
	c.Praznina = len(dionice) - 1
	c.Path, c.Area = strings.TrimSpace(crta.String()), strings.TrimSpace(ploha.String())
}

// imaIzmjereno javlja pada li vrijeme u neku dionicu izmjerenog, a ne u rupu
// ili iza zadnjeg očitanja.
func (c *Chart) imaIzmjereno(kad time.Time) bool {
	return slices.ContainsFunc(c.mjereno, func(d [2]time.Time) bool { return !kad.Before(d[0]) && !kad.After(d[1]) })
}
