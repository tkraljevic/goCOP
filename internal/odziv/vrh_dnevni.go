package odziv

import (
	"errors"
	"math"
	"slices"
)

// srednjaciDana daje srednjak vrha za svaki dan dosega, ili nil kad dnevnog
// dijela nema ili mu nedostaju podaci. Prognoza tada ostaje na satnom dijelu.
func (q polaziste) srednjaciDana(d *Dnevni) []float64 {
	if d == nil {
		return nil
	}
	sat := q.r.satNiza(q.mjesto) % danSati
	s := d.PoSatu[slices.IndexFunc(d.PoSatu, func(s DnevniSata) bool { return s.SatUTC == sat })]
	x, razlog := q.znacajke(d.Znacajke, s.Dopune)
	if razlog != "" {
		return nil
	}
	razina := x[slices.IndexFunc(d.Znacajke, func(z Znacajka) bool { return z.Ime == d.Razina })]
	koeficijenti := s.Ispod
	if razina > s.Granica {
		koeficijenti = s.Iznad
	}
	o := make([]float64, len(koeficijenti))
	for i, k := range koeficijenti {
		o[i] = math.Pow(max(razina+linearno(k, x), 0), 2)
	}
	return o
}

// privuci popravlja satni dio od drugog dana dalje: srednjak svakog dana pomiče
// se prema srednjaku dnevnog dijela za zadani udio, a između dana popravak
// prelazi bez skoka.
func (d *Dnevni) privuci(satni, dani, tezine []float64) {
	pomak := make([]float64, len(tezine))
	for i, w := range tezine {
		srednjak := 0.0
		for _, v := range satni[(i+1)*danSati : (i+2)*danSati] {
			srednjak += v / danSati
		}
		pomak[i] = w * (dani[i+1] - srednjak)
	}
	for h, udjeli := range d.hod {
		for i, u := range udjeli {
			satni[h] += u * pomak[i]
		}
	}
}

// hodPopravka vraća za svaki sat dosega koliko u njemu sudjeluje pomak srednjaka
// svakog dana od drugog nadalje. Popravak je izlomljen pravac s lomovima u
// zadanim satima, a visine lomova takve su da je srednjak svakog dana točan.
func hodPopravka(lomovi []int, doseg int) ([][]float64, error) {
	dana := len(lomovi) - 1
	pravci := make([][]float64, doseg) // sat × udio visine svakog loma
	srednji := nule(dana, dana)        // dan × isti udio, srednjak dana
	for h := range pravci {
		pravci[h] = udjeliLomova(lomovi, h+1)
		if dan := h/danSati - 1; dan >= 0 {
			for j, u := range pravci[h] {
				srednji[dan][j] += u / danSati
			}
		}
	}
	visine, err := inverz(srednji)
	if err != nil {
		return nil, err
	}
	o := nule(doseg, dana)
	for h, u := range pravci {
		for j, red := range visine {
			for i, v := range red {
				o[h][i] += u[j] * v
			}
		}
	}
	return o, nil
}

// udjeliLomova kaže koliko u satu h vrijedi visina svakog loma poslije prvog.
func udjeliLomova(lomovi []int, h int) []float64 {
	o := make([]float64, len(lomovi)-1)
	i, _ := slices.BinarySearch(lomovi, h) // prvi lom koji nije prije h
	switch {
	case i == 0:
	case i == len(lomovi):
		o[i-2] = 1
	default:
		w := float64(h-lomovi[i-1]) / float64(lomovi[i]-lomovi[i-1])
		o[i-1] = w
		if i > 1 {
			o[i-2] = 1 - w
		}
	}
	return o
}

func nule(redaka, stupaca int) [][]float64 {
	o := make([][]float64, redaka)
	for i := range o {
		o[i] = make([]float64, stupaca)
	}
	return o
}

// inverz računa inverznu matricu Gauss-Jordanovim postupkom; ulaz se troši.
func inverz(m [][]float64) ([][]float64, error) {
	o := nule(len(m), len(m))
	for i := range o {
		o[i][i] = 1
	}
	for i := range m {
		najveci := i
		for j := i + 1; j < len(m); j++ {
			if math.Abs(m[j][i]) > math.Abs(m[najveci][i]) {
				najveci = j
			}
		}
		if math.Abs(m[najveci][i]) < 1e-9 {
			return nil, errors.New("lomovi ne određuju popravak svih dana")
		}
		m[i], m[najveci], o[i], o[najveci] = m[najveci], m[i], o[najveci], o[i]
		podijeli(m[i], o[i], m[i][i])
		for j := range m {
			if j != i {
				oduzmi(m[j], o[j], m[i], o[i], m[j][i])
			}
		}
	}
	return o, nil
}

func podijeli(a, b []float64, s float64) {
	for k := range a {
		a[k], b[k] = a[k]/s, b[k]/s
	}
}

func oduzmi(a, b, odA, odB []float64, puta float64) {
	for k := range a {
		a[k] -= puta * odA[k]
		b[k] -= puta * odB[k]
	}
}
