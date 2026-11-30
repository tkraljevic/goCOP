package propisi

import (
	"cmp"
	"encoding/json"
	"slices"

	"gocop/internal/models"
)

// Izvedba stanja (30. 11. 2026., korak 1 faze 2): sprema se samo potvrda
// članka, a stanje propisa nakon izmjene k slaže se iz izvornog teksta i
// potvrda izmjena do k, redom stupanja na snagu. Ništa od stanja se ne
// sprema posebno.
//
// Za svaku izmjenu program iz prethodnog stanja i uputa izmjene složi
// prijedlog (Primijeni). Dijelovi koje izmjena dira su oni koje je neka
// uputa promijenila ili brisala, oni na koje se odnosi uputa koju program
// nije primijenio, dijelovi koje je izmjena dodala i, kod uputa za cijeli
// tekst, dijelovi koje je prijedlog promijenio. Na stanje ide samo potvrđen tekst:
// dio koji čeka potvrdu ostaje kakav je bio u prethodnom stanju, a stanje
// nije potvrđeno dok ijedan dio izmjena do k čeka.

// DioStanja je dio propisa u jednom stanju. Brisan dio ostaje u stanju kao
// redak „brisan NN …” (Odluke 29. 11. 2026.), s oznakom, vrstom i brojem, a
// bez teksta.
type DioStanja struct {
	Dio       models.DioPropisa
	Brisan    bool
	Izmjena   models.IzdanjeNN // zadnja izmjena koja je dio promijenila, dodala ili brisala; prazno za izvorni tekst
	IzmjenaID string
}

// Natpis je „brisan NN 47/23” za brisan dio, a prazno za ostale.
func (d DioStanja) Natpis() string {
	if !d.Brisan {
		return ""
	}
	return "brisan " + d.Izmjena.Kratko()
}

// CekaPotvrdu je dio koji izmjena dira, a administrator ga još nije
// potvrdio.
type CekaPotvrdu struct {
	IzmjenaID string
	Izmjena   models.IzdanjeNN
	Oznaka    string
	Prijedlog *models.DioPropisa // tekst koji predlaže program; nil kad dijela u prijedlogu nema (brisan je)
	Napomene  []string           // zašto program neku uputu za taj dio nije primijenio
}

// StanjePropisa je tekst propisa nakon jedne izmjene, složen iz potvrda.
type StanjePropisa struct {
	Izmjena   *models.IzmjenaPropisa // izmjena nakon koje stanje vrijedi; nil za izvorni tekst
	VrijediOd string                 // "2026-06-09": stupanje izmjene (ili propisa) na snagu
	Dijelovi  []DioStanja
	Potvrdeno bool          // nijedan dio izmjena do ove ne čeka potvrdu
	Cekaju    []CekaPotvrdu // redom izmjena, pa redom prijedloga
}

// RedIzmjena su izmjene redom stupanja na snagu (bez dana stupanja: dan
// objave), pa izdanja u Narodnim novinama. Ulazni popis ostaje isti.
func RedIzmjena(izmjene []models.IzmjenaPropisa) []models.IzmjenaPropisa {
	out := slices.Clone(izmjene)
	slices.SortStableFunc(out, func(a, b models.IzmjenaPropisa) int {
		return cmp.Or(cmp.Compare(danIzmjene(a), danIzmjene(b)), cmp.Compare(a.NN.Godina, b.NN.Godina),
			cmp.Compare(a.NN.Broj, b.NN.Broj), cmp.Compare(a.NN.Akt, b.NN.Akt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func danIzmjene(iz models.IzmjenaPropisa) string {
	return cmp.Or(iz.StupaNaSnagu, iz.DatumObjave)
}

// SloziStanje slaže stanje propisa p nakon k-te izmjene (redom RedIzmjena;
// 0 je izvorni tekst, a k izvan raspona je najbliže stanje) iz izvornog
// teksta i potvrda. Potvrde drugih propisa i izmjena kojih nema ne
// računaju se.
func SloziStanje(p models.Propis, izmjene []models.IzmjenaPropisa, potvrde []models.PotvrdaClanka, k int) StanjePropisa {
	red := RedIzmjena(izmjene)
	k = min(max(k, 0), len(red))
	s := StanjePropisa{VrijediOd: cmp.Or(p.StupaNaSnagu, p.DatumObjave)}
	for _, d := range p.Dijelovi {
		s.Dijelovi = append(s.Dijelovi, DioStanja{Dio: d})
	}
	poIzmjeni := map[string][]models.PotvrdaClanka{}
	for _, pt := range potvrde {
		if pt.PropisID == p.ID {
			poIzmjeni[pt.IzmjenaID] = append(poIzmjeni[pt.IzmjenaID], pt)
		}
	}
	for i := range k {
		iz := &red[i]
		s.Cekaju = append(s.Cekaju, s.primijeniIzmjenu(iz, poIzmjeni[iz.ID])...)
		s.Izmjena, s.VrijediOd = iz, danIzmjene(*iz)
	}
	s.Potvrdeno = len(s.Cekaju) == 0
	return s
}

// primijeniIzmjenu stavlja na stanje potvrde jedne izmjene i vraća dijelove
// koje izmjena dira, a nemaju potvrdu.
func (s *StanjePropisa) primijeniIzmjenu(iz *models.IzmjenaPropisa, potvrde []models.PotvrdaClanka) []CekaPotvrdu {
	prije := s.zivi()
	prijedlog := Primijeni(prije, iz.Upute)
	potvrdjeno := map[string]models.PotvrdaClanka{}
	for _, pt := range potvrde {
		potvrdjeno[pt.Oznaka] = pt
	}
	for _, o := range redPotvrda(prijedlog.Dijelovi, potvrdjeno) {
		s.potvrdi(potvrdjeno[o], iz, prijedlog.Dijelovi)
	}
	var cekaju []CekaPotvrdu
	for _, o := range dira(prije, prijedlog) {
		if _, ok := potvrdjeno[o]; ok {
			continue
		}
		c := CekaPotvrdu{IzmjenaID: iz.ID, Izmjena: iz.NN, Oznaka: o, Napomene: napomeneZa(o, prijedlog.Ishodi)}
		if i := indeksDijela(prijedlog.Dijelovi, o); i >= 0 {
			c.Prijedlog = &prijedlog.Dijelovi[i]
		}
		cekaju = append(cekaju, c)
	}
	return cekaju
}

// zivi su dijelovi stanja koji nisu brisani: tekst na koji se primjenjuje
// sljedeća izmjena.
func (s *StanjePropisa) zivi() []models.DioPropisa {
	var out []models.DioPropisa
	for _, d := range s.Dijelovi {
		if !d.Brisan {
			out = append(out, d.Dio)
		}
	}
	return out
}

// potvrdi stavlja jednu potvrdu na stanje: brisan dio ostaje kao redak bez
// teksta, potvrđen tekst zamjenjuje dio s istom oznakom, a dio kojeg u
// stanju nema dolazi iza dijela koji mu u prijedlogu prethodi.
func (s *StanjePropisa) potvrdi(pt models.PotvrdaClanka, iz *models.IzmjenaPropisa, prijedlog []models.DioPropisa) {
	novi := DioStanja{Dio: pt.Dio, Brisan: pt.Brisan, Izmjena: iz.NN, IzmjenaID: iz.ID}
	novi.Dio.Oznaka = pt.Oznaka
	i := s.indeks(pt.Oznaka)
	if pt.Brisan {
		if i < 0 {
			return
		}
		stari := s.Dijelovi[i].Dio
		novi.Dio = models.DioPropisa{Oznaka: stari.Oznaka, Vrsta: stari.Vrsta, Broj: stari.Broj, Roditelj: stari.Roditelj}
	}
	if i >= 0 {
		s.Dijelovi[i] = novi
		return
	}
	s.Dijelovi = slices.Insert(s.Dijelovi, s.mjestoZa(pt.Oznaka, prijedlog), novi)
}

// mjestoZa je mjesto u stanju za novi dio: iza najbližeg dijela koji mu u
// prijedlogu prethodi, a na početku kad takvog nema. Dio kojeg nema ni u
// prijedlogu ide na kraj.
func (s *StanjePropisa) mjestoZa(oznaka string, prijedlog []models.DioPropisa) int {
	j := indeksDijela(prijedlog, oznaka)
	if j < 0 {
		return len(s.Dijelovi)
	}
	for j--; j >= 0; j-- {
		if i := s.indeks(prijedlog[j].Oznaka); i >= 0 {
			return i + 1
		}
	}
	return 0
}

func (s *StanjePropisa) indeks(oznaka string) int {
	return slices.IndexFunc(s.Dijelovi, func(d DioStanja) bool { return d.Dio.Oznaka == oznaka })
}

func indeksDijela(d []models.DioPropisa, oznaka string) int {
	return slices.IndexFunc(d, func(x models.DioPropisa) bool { return x.Oznaka == oznaka })
}

// redPotvrda su oznake potvrđenih dijelova redom prijedloga, pa ostale
// abecedno: novi dijelovi tako dolaze na stanje redom kojim ih je izmjena
// dodala.
func redPotvrda(prijedlog []models.DioPropisa, potvrdjeno map[string]models.PotvrdaClanka) []string {
	var out, ostale []string
	for _, d := range prijedlog {
		if _, ok := potvrdjeno[d.Oznaka]; ok {
			out = append(out, d.Oznaka)
		}
	}
	for o := range potvrdjeno {
		if !slices.Contains(out, o) {
			ostale = append(ostale, o)
		}
	}
	slices.Sort(ostale)
	return append(out, ostale...)
}

// dira su oznake dijelova koje izmjena dira, redom uputa: dio iz cilja
// upute koju program nije primijenio ili koja je dio promijenila ili
// brisala (članak iza kojeg se dodaje novi ostaje isti, pa ne čeka), kod
// upute za cijeli tekst dijelovi koje je prijedlog promijenio, i na kraju
// dijelovi koje je izmjena dodala.
func dira(prije []models.DioPropisa, prijedlog Primjena) []string {
	var out []string
	dodaj := func(o string) {
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	promijenjen := func(o string) bool {
		i, j := indeksDijela(prije, o), indeksDijela(prijedlog.Dijelovi, o)
		return i >= 0 && (j < 0 || !isti(prije[i], prijedlog.Dijelovi[j]))
	}
	for _, is := range prijedlog.Ishodi {
		for _, o := range is.Dijelovi {
			if !is.Primijenjena || promijenjen(o) {
				dodaj(o)
			}
		}
		if len(is.Dijelovi) == 0 {
			for _, d := range prije {
				if promijenjen(d.Oznaka) {
					dodaj(d.Oznaka)
				}
			}
		}
	}
	for _, d := range prijedlog.Dijelovi {
		if indeksDijela(prije, d.Oznaka) < 0 {
			dodaj(d.Oznaka)
		}
	}
	return out
}

// isti javlja imaju li dva dijela isti sadržaj
func isti(a, b models.DioPropisa) bool {
	x, _ := json.Marshal(a) // strukture bez mapa, kanala i funkcija: ne može pasti
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// napomeneZa su napomene uputa koje se odnose na dio, a program ih nije
// primijenio; uputa za cijeli tekst odnosi se na svaki dio.
func napomeneZa(oznaka string, ishodi []IshodUpute) []string {
	var out []string
	for _, is := range ishodi {
		if is.Napomena != "" && (len(is.Dijelovi) == 0 || slices.Contains(is.Dijelovi, oznaka)) && !slices.Contains(out, is.Napomena) {
			out = append(out, is.Napomena)
		}
	}
	return out
}
