package pdfw

import "strings"

// Celija je ćelija tablice; Redaka i Stupaca su raspon ćelije (0 je 1)
type Celija struct {
	Tekst      string
	Redaka     int
	Stupaca    int
	Podebljano bool
}

// unutarCelije je razmak teksta od ruba ćelije
const unutarCelije = 3.0

// mjestoCelije je ćelija na svom mjestu u mreži: redak, stupac i raspon
type mjestoCelije struct {
	Celija
	redak, stupac int
	retci         []string
}

// rasporediCelije stavlja ćelije u mrežu: ćelija ide u prvi stupac retka
// koji nije zauzet ćelijom iz redaka iznad; raspon redaka ne prelazi kraj
// tablice. Vraća i broj stupaca mreže.
func rasporediCelije(retci [][]Celija) ([]mjestoCelije, int) {
	zauzeto := map[[2]int]bool{}
	var out []mjestoCelije
	stupaca := 0
	for r, red := range retci {
		s := 0
		for _, c := range red {
			for zauzeto[[2]int{r, s}] {
				s++
			}
			c.Redaka = min(max(c.Redaka, 1), len(retci)-r)
			c.Stupaca = max(c.Stupaca, 1)
			for i := r; i < r+c.Redaka; i++ {
				for j := s; j < s+c.Stupaca; j++ {
					zauzeto[[2]int{i, j}] = true
				}
			}
			out = append(out, mjestoCelije{Celija: c, redak: r, stupac: s})
			s += c.Stupaca
			stupaca = max(stupaca, s)
		}
	}
	return out, stupaca
}

// visineRedaka su visine redaka mreže: redak je visok kao najviša ćelija
// koja počinje i završava u njemu, a ćelija preko više redaka po potrebi
// produži zadnji svoj redak
func visineRedaka(mjesta []mjestoCelije, redaka int, size float64) []float64 {
	visine := make([]float64, redaka)
	visina := func(m mjestoCelije) float64 { return float64(len(m.retci))*size*1.25 + 2*unutarCelije }
	for _, m := range mjesta {
		if m.Redaka == 1 {
			visine[m.redak] = max(visine[m.redak], visina(m))
		}
	}
	for _, m := range mjesta {
		ukupno := 0.0
		for _, v := range visine[m.redak : m.redak+m.Redaka] {
			ukupno += v
		}
		if h := visina(m); h > ukupno {
			visine[m.redak+m.Redaka-1] += h - ukupno
		}
	}
	return visine
}

// skupineRedaka dijele retke na skupine koje se ne smiju razdvojiti na dvije
// stranice: redak s ćelijom preko više redaka drži i retke ispod nje
func skupineRedaka(mjesta []mjestoCelije, redaka int) [][2]int {
	kraj := make([]int, redaka)
	for r := range kraj {
		kraj[r] = r + 1
	}
	for _, m := range mjesta {
		kraj[m.redak] = max(kraj[m.redak], m.redak+m.Redaka)
	}
	var out [][2]int
	for od := 0; od < redaka; {
		do := kraj[od]
		for r := od; r < do; r++ {
			do = max(do, kraj[r])
		}
		out = append(out, [2]int{od, do})
		od = do
	}
	return out
}

// Tablica crta tablicu kao mrežu jednakih stupaca u stupcu zadanog lijevog
// ruba i širine, od kursora nadolje, i miče kursor. Kad riječ ne stane u
// svoju ćeliju ili je skupina redaka viša od stranice, ne crta ništa i
// vraća false, pa pozivatelj ispisuje nešto drugo umjesto odrezane tablice.
func (d *Doc) Tablica(x, sirina float64, retci [][]Celija, size float64) bool {
	mjesta, stupaca := rasporediCelije(retci)
	if stupaca == 0 {
		return true
	}
	sirinaStupca := sirina / float64(stupaca)
	if !prelomiCelije(mjesta, sirinaStupca, size) {
		return false
	}
	visine := visineRedaka(mjesta, len(retci), size)
	skupine := skupineRedaka(mjesta, len(retci))
	for _, sk := range skupine {
		if zbrojVisina(visine[sk[0]:sk[1]]) > d.H-d.Gore-d.Dolje {
			return false
		}
	}
	for _, sk := range skupine {
		d.Osiguraj(zbrojVisina(visine[sk[0]:sk[1]]))
		vrh := d.Y
		for _, m := range mjesta {
			if m.redak >= sk[0] && m.redak < sk[1] {
				cx := x + sirinaStupca*float64(m.stupac)
				cy := vrh + zbrojVisina(visine[sk[0]:m.redak])
				d.crtajCeliju(m, cx, cy, sirinaStupca*float64(m.Stupaca), zbrojVisina(visine[m.redak:m.redak+m.Redaka]), size)
			}
		}
		d.Y = vrh + zbrojVisina(visine[sk[0]:sk[1]])
	}
	return true
}

// prelomiCelije prelama tekst svake ćelije na njezinu širinu; javlja false
// kad neka riječ ne stane u svoju ćeliju
func prelomiCelije(mjesta []mjestoCelije, sirinaStupca, size float64) bool {
	for i := range mjesta {
		m := &mjesta[i]
		w := sirinaStupca*float64(m.Stupaca) - 2*unutarCelije
		for _, rijec := range strings.Fields(m.Tekst) {
			if SirinaTeksta(rijec, size, m.Podebljano) > w {
				return false
			}
		}
		m.retci = Prelomi(m.Tekst, w, size, m.Podebljano)
	}
	return true
}

// crtajCeliju crta rub ćelije i njezin tekst od gornjeg lijevog kuta (x, y)
func (d *Doc) crtajCeliju(m mjestoCelije, x, y, w, h, size float64) {
	d.Crta(x, y, x+w, y)
	d.Crta(x, y+h, x+w, y+h)
	d.Crta(x, y, x, y+h)
	d.Crta(x+w, y, x+w, y+h)
	for i, redak := range m.retci {
		d.Tekst(x+unutarCelije, y+unutarCelije+size+float64(i)*size*1.25, size, m.Podebljano, redak)
	}
}

func zbrojVisina(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}
