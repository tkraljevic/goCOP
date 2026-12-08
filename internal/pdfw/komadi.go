package pdfw

import (
	"fmt"
	"strings"
)

// Komad je dio odlomka sa svojim izgledom: običan tekst, izbrisano
// (prekriženo), dodano (podcrtano isprekidanom crtom) ili sitna oznaka
// izmjene „NN 47/23”, svaki u svojoj boji. Prazna boja je crna.
type Komad struct {
	Tekst      string
	Boja       Boja
	Podebljano bool
	Prekrizeno bool // crta kroz sredinu slova
	Podcrtano  bool // isprekidana crta ispod retka
	Sitno      bool // manja slova, za oznaku izmjene
}

// sitnije je omjer veličine sitnog komada prema ostalom tekstu odlomka
const sitnije = 0.8

// velicina je veličina slova komada u odlomku veličine size
func (k Komad) velicina(size float64) float64 {
	if k.Sitno {
		return size * sitnije
	}
	return size
}

// sirina je širina teksta s izgledom komada
func (k Komad) sirina(s string, size float64) float64 {
	return SirinaTeksta(s, k.velicina(size), k.Podebljano)
}

// odsjecak je dio jednog komada u jednom retku; x je pomak od lijevog ruba
// retka
type odsjecak struct {
	komad int
	tekst string
	x     float64
}

// atom je riječ ili razmak jednog komada
type atom struct {
	komad  int
	tekst  string
	razmak bool
}

// atomi dijele komade na riječi i razmake. Prelama se samo na običnom
// razmaku, pa oznaka „NN 47/23” s tvrdim razmakom ostaje u jednom retku,
// a riječ sastavljena od dvaju komada ostaje cijela.
func atomi(komadi []Komad) []atom {
	var out []atom
	for i, k := range komadi {
		tekst := strings.NewReplacer("\r\n", " ", "\n", " ", "\t", " ").Replace(k.Tekst)
		for j, rijec := range strings.Split(tekst, " ") {
			if j > 0 {
				out = append(out, atom{komad: i, tekst: " ", razmak: true})
			}
			if rijec != "" {
				out = append(out, atom{komad: i, tekst: rijec})
			}
		}
	}
	return out
}

// rijeci skupljaju atome u riječi; svaka riječ nosi razmak ispred sebe
// (nil na početku), a više razmaka zaredom je jedan
func rijeci(as []atom) (out [][]atom, razmaci []*atom) {
	var razmak *atom
	for i := 0; i < len(as); i++ {
		if as[i].razmak {
			if razmak == nil {
				razmak = &as[i]
			}
			continue
		}
		j := i
		for j < len(as) && !as[j].razmak {
			j++
		}
		out, razmaci = append(out, as[i:j]), append(razmaci, razmak)
		razmak, i = nil, j-1
	}
	return out, razmaci
}

// slaziKomade dijeli komade na retke širine sirina. Redak se prelama na
// razmaku, i usred komada; razmak na prijelomu otpada. Riječ šira od retka
// stoji sama u svom retku.
func slaziKomade(komadi []Komad, sirina, size float64) [][]odsjecak {
	sirinaAtoma := func(a atom) float64 { return komadi[a.komad].sirina(a.tekst, size) }
	var retci [][]atom
	var redak []atom
	x := 0.0
	rr, razmaci := rijeci(atomi(komadi))
	for i, r := range rr {
		w := 0.0
		for _, a := range r {
			w += sirinaAtoma(a)
		}
		if len(redak) > 0 && razmaci[i] != nil {
			if x+sirinaAtoma(*razmaci[i])+w > sirina {
				retci, redak, x = append(retci, redak), nil, 0
			} else {
				redak = append(redak, *razmaci[i])
				x += sirinaAtoma(*razmaci[i])
			}
		}
		redak = append(redak, r...)
		x += w
	}
	if len(redak) > 0 {
		retci = append(retci, redak)
	}
	out := make([][]odsjecak, len(retci))
	for i, as := range retci {
		out[i] = spojiAtome(as, sirinaAtoma)
	}
	return out
}

// spojiAtome spaja susjedne atome istog komada u odsječke retka
func spojiAtome(as []atom, sirinaAtoma func(atom) float64) []odsjecak {
	var out []odsjecak
	x := 0.0
	for _, a := range as {
		if n := len(out); n > 0 && out[n-1].komad == a.komad {
			out[n-1].tekst += a.tekst
		} else {
			out = append(out, odsjecak{komad: a.komad, tekst: a.tekst, x: x})
		}
		x += sirinaAtoma(a)
	}
	return out
}

// OdlomakKomada ispisuje odlomak od komada u stupcu zadanog lijevog ruba i
// širine, poravnat lijevo ili na sredinu, od kursora nadolje, i miče kursor;
// prelama i na nove stranice. Prekriženi i podcrtani komad dobiva crtu u
// svojoj boji samo ispod ili kroz svoj tekst, i kad ga prijelom retka
// razdvoji.
func (d *Doc) OdlomakKomada(x, sirina float64, komadi []Komad, size float64, poravnanje int) {
	visina := size * 1.32
	for _, redak := range slaziKomade(komadi, sirina, size) {
		d.Osiguraj(visina)
		d.Y += size
		pomak := 0.0
		if poravnanje == Sredina {
			zadnji := redak[len(redak)-1]
			pomak = (sirina - zadnji.x - komadi[zadnji.komad].sirina(zadnji.tekst, size)) / 2
		}
		for _, o := range redak {
			d.crtajOdsjecak(x+pomak, komadi[o.komad], o, size)
		}
		d.Y += visina - size
	}
}

// crtajOdsjecak ispisuje odsječak komada na crti d.Y, s crtom kroz tekst ili
// ispod njega; crta ne prelazi razmake na rubu odsječka
func (d *Doc) crtajOdsjecak(x float64, k Komad, o odsjecak, size float64) {
	vel := k.velicina(size)
	d.TekstBoja(x+o.x, d.Y, vel, k.Podebljano, o.tekst, k.Boja)
	tekst := strings.TrimLeft(o.tekst, " ")
	x1 := x + o.x + k.sirina(o.tekst[:len(o.tekst)-len(tekst)], size)
	x2 := x1 + k.sirina(strings.TrimRight(tekst, " "), size)
	if x2 <= x1 {
		return
	}
	if k.Prekrizeno {
		d.CrtaBoja(x1, d.Y-vel*0.3, x2, d.Y-vel*0.3, 0.6, k.Boja)
	}
	if k.Podcrtano {
		d.CrtaIsprekidana(x1, d.Y+vel*0.2, x2, d.Y+vel*0.2, 0.6, k.Boja)
	}
}

// CrtaIsprekidana povlači isprekidanu crtu zadane debljine i boje (crtica
// 3, razmak 2); koordinate od vrha
func (d *Doc) CrtaIsprekidana(x1, y1, x2, y2, debljina float64, c Boja) {
	fmt.Fprintf(d.tok(), "q %.2f w %.3f %.3f %.3f RG [3 2] 0 d %.2f %.2f m %.2f %.2f l S Q\n", debljina, c.R, c.G, c.B, x1, d.pdfY(y1), x2, d.pdfY(y2))
}

// bojeIzmjena su boje izmjena kao u stilu stranice (.boja-izmjene-1…4 u
// svijetloj temi): tercijarna, sekundarna, primarna i boja upozorenja
var bojeIzmjena = [4]Boja{
	{0x00 / 255.0, 0x2E / 255.0, 0x34 / 255.0},
	{0x21 / 255.0, 0x6B / 255.0, 0x42 / 255.0},
	{0x00 / 255.0, 0x28 / 255.0, 0x56 / 255.0},
	{0x85 / 255.0, 0x4D / 255.0, 0x0E / 255.0},
}

// BojaIzmjene je boja izmjene 1…4; nepromijenjen tekst (0) je crn, a peta
// izmjena opet dobiva prvu boju
func BojaIzmjene(n int) Boja {
	if n <= 0 {
		return Boja{}
	}
	return bojeIzmjena[(n-1)%len(bojeIzmjena)]
}
