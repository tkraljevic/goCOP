package propisi

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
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
//
// Odluke (30. 11. 2026.) uz potvrde: potvrda pamti otisak uputa izmjene i
// otisak teksta dijela u prethodnom stanju (OtisciPotvrde). Kad se upute
// izmjene ili prethodni tekst dijela poslije promijene, potvrda je
// zastarjela: ne ide na stanje, a dio opet čeka potvrdu, uz staru potvrdu.
// Uputu za cijeli tekst koju program nije primijenio čovjek mora provesti
// sam, pa čekaju svi dijelovi u kojima se pojavljuju stare riječi te upute
// (svi dijelovi, kad uputa starih riječi nema).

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
	Napomene  []string           // napomene uz upute koje program nije primijenio ili koje treba provjeriti
	Provjere  []string           // napomene iz Napomene uz odredbe koje je program već primijenio

	// otisci za potvrdu ovog prijedloga (models.PotvrdaClanka)
	OtisakIzmjene, OtisakPrije string

	Zastarjela   bool                  // dio ima potvrdu, ali izmjena ili prethodni tekst su se poslije promijenili
	StaraPotvrda *models.PotvrdaClanka // zastarjela potvrda; nil kad je nema
}

// JeProvjera javlja je li napomena uz odredbu koju je program već primijenio
// (u cijelosti ili djelomice), a samo traži provjeru.
func (c CekaPotvrdu) JeProvjera(napomena string) bool {
	return slices.Contains(c.Provjere, napomena)
}

// StanjePropisa je tekst propisa nakon jedne izmjene, složen iz potvrda.
type StanjePropisa struct {
	Izmjena   *models.IzmjenaPropisa // izmjena nakon koje stanje vrijedi; nil za izvorni tekst
	VrijediOd string                 // "2026-06-09": stupanje izmjene (ili propisa) na snagu
	Dijelovi  []DioStanja
	Potvrdeno bool          // nijedan dio izmjena do ove ne čeka potvrdu
	Cekaju    []CekaPotvrdu // redom izmjena, pa redom kojim dijelovi stoje u tekstu
	// Izmjene su izmjene do ove, redom stupanja, sa svim dijelovima koje
	// diraju (potvrđenima i onima koji čekaju), za slaganje po članku
	Izmjene []StanjeIzmjene
}

// StanjeIzmjene je jedna izmjena pri slaganju stanja: dijelovi koje dira,
// redom kao u tekstu propisa, svaki s prethodnim tekstom, prijedlogom
// programa i potvrdom kad je ima.
type StanjeIzmjene struct {
	Izmjena *models.IzmjenaPropisa
	Clanci  []ClanakIzmjene
}

// Potvrdjeno je broj dijelova izmjene s važećom potvrdom
func (s StanjeIzmjene) Potvrdjeno() int {
	n := 0
	for _, c := range s.Clanci {
		if c.Potvrda != nil {
			n++
		}
	}
	return n
}

// Zadnja je zadnja važeća potvrda izmjene; nil kad je nema
func (s StanjeIzmjene) Zadnja() *models.PotvrdaClanka {
	var z *models.PotvrdaClanka
	for _, c := range s.Clanci {
		if c.Potvrda != nil && (z == nil || c.Potvrda.Potvrdjeno.After(z.Potvrdjeno)) {
			z = c.Potvrda
		}
	}
	return z
}

// ClanakIzmjene je dio propisa koji izmjena dira. Potvrda je nil dok dio
// čeka; tada je u CekaPotvrdu isti dio.
type ClanakIzmjene struct {
	CekaPotvrdu
	Prije   *models.DioPropisa    // dio u stanju prije izmjene; nil kad ga izmjena dodaje
	Potvrda *models.PotvrdaClanka // važeća potvrda; nil kad dio čeka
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
	s := izvornoStanje(p)
	poIzmjeni := potvrdePoIzmjeni(p.ID, potvrde)
	for i := range k {
		s.dodajIzmjenu(&red[i], poIzmjeni[red[i].ID])
	}
	return s
}

// ZadanoStanje je redni broj stanja (redom RedIzmjena; 0 je izvorni tekst)
// koje stranica propisa pokazuje kad čitatelj ništa ne izabere: zadnje
// potvrđeno koje danas („2026-12-04”) već vrijedi. Stanja slaže jednim
// prolazom i staje na prvoj izmjeni s dijelom koji čeka potvrdu, jer tada
// nijedno kasnije stanje nije potvrđeno.
func ZadanoStanje(p models.Propis, izmjene []models.IzmjenaPropisa, potvrde []models.PotvrdaClanka, danas string) int {
	red := RedIzmjena(izmjene)
	s := izvornoStanje(p)
	poIzmjeni := potvrdePoIzmjeni(p.ID, potvrde)
	zadano := 0
	for i := range red {
		s.dodajIzmjenu(&red[i], poIzmjeni[red[i].ID])
		if !s.Potvrdeno {
			break
		}
		if MozeBitiZadano(s, danas) {
			zadano = i + 1
		}
	}
	return zadano
}

// MozeBitiZadano javlja može li stanje biti zadano čitatelju: potvrđeno je
// i danas („2026-12-04”) već vrijedi
func MozeBitiZadano(s StanjePropisa, danas string) bool {
	return s.Potvrdeno && (s.VrijediOd == "" || s.VrijediOd <= danas)
}

// izvornoStanje je izvorni tekst propisa kao stanje
func izvornoStanje(p models.Propis) StanjePropisa {
	s := StanjePropisa{VrijediOd: cmp.Or(p.StupaNaSnagu, p.DatumObjave), Potvrdeno: true}
	for _, d := range p.Dijelovi {
		s.Dijelovi = append(s.Dijelovi, DioStanja{Dio: d})
	}
	return s
}

// potvrdePoIzmjeni su potvrde propisa propisID po izmjeni
func potvrdePoIzmjeni(propisID string, potvrde []models.PotvrdaClanka) map[string][]models.PotvrdaClanka {
	out := map[string][]models.PotvrdaClanka{}
	for _, pt := range potvrde {
		if pt.PropisID == propisID {
			out[pt.IzmjenaID] = append(out[pt.IzmjenaID], pt)
		}
	}
	return out
}

// dodajIzmjenu stavlja izmjenu na stanje: njezine važeće potvrde, dijelove
// koji čekaju i dan od kojeg stanje vrijedi
func (s *StanjePropisa) dodajIzmjenu(iz *models.IzmjenaPropisa, potvrde []models.PotvrdaClanka) {
	si := s.primijeniIzmjenu(iz, potvrde)
	for _, c := range si.Clanci {
		if c.Potvrda == nil {
			s.Cekaju = append(s.Cekaju, c.CekaPotvrdu)
		}
	}
	s.Izmjene = append(s.Izmjene, si)
	s.Izmjena, s.VrijediOd = iz, danIzmjene(*iz)
	s.Potvrdeno = len(s.Cekaju) == 0
}

// primijeniIzmjenu stavlja na stanje potvrde jedne izmjene i vraća sve
// dijelove koje izmjena dira, redom kao u tekstu: s važećom potvrdom, bez
// nje i postojeće dijelove čija je potvrda zastarjela, a izmjena ih ne dira.
func (s *StanjePropisa) primijeniIzmjenu(iz *models.IzmjenaPropisa, potvrde []models.PotvrdaClanka) StanjeIzmjene {
	prije := s.zivi()
	prijedlog := Primijeni(prije, iz.Upute)
	otisak := OtisakUputa(iz.Upute)
	vazece, zastarjele := razvrstajPotvrde(potvrde, otisak, prije)
	for _, o := range redPotvrda(prijedlog.Dijelovi, vazece) {
		s.potvrdi(vazece[o], iz, prijedlog.Dijelovi)
	}
	diraju, napomene, provjere := dira(prije, prijedlog, iz.Upute)
	diraju = dodajZastarjele(diraju, zastarjele, prije)
	for o := range vazece {
		if !slices.Contains(diraju, o) {
			diraju = append(diraju, o)
		}
	}
	si := StanjeIzmjene{Izmjena: iz}
	for _, o := range redomTeksta(diraju, prije, prijedlog.Dijelovi) {
		c := ClanakIzmjene{CekaPotvrdu: cekaPotvrdu(iz, o, otisak, prije, prijedlog, napomene[o], provjere[o], zastarjele)}
		if i := indeksDijela(prije, o); i >= 0 {
			c.Prije = &prije[i]
		}
		if pt, ok := vazece[o]; ok {
			c.Potvrda, c.Zastarjela, c.StaraPotvrda = &pt, false, nil
		}
		si.Clanci = append(si.Clanci, c)
	}
	return si
}

// dodajZastarjele dodaje oznake zastarjelih potvrda koje izmjena više ne
// dira, ali samo ako dio još postoji u tekstu prije izmjene. Zastarjela
// potvrda dijela kojeg više nema (npr. nakon ponovnog učitavanja propisa)
// ne vraća stanje na čekanje.
func dodajZastarjele(diraju []string, zastarjele map[string]models.PotvrdaClanka, prije []models.DioPropisa) []string {
	for _, o := range redPotvrda(nil, zastarjele) {
		if !slices.Contains(diraju, o) && indeksDijela(prije, o) >= 0 {
			diraju = append(diraju, o)
		}
	}
	return diraju
}

// redomTeksta slaže oznake redom kojim dijelovi stoje u tekstu: redom
// prijedloga, a dio koji je izmjena brisala na svom mjestu iz prethodnog
// teksta. Oznake kojih nema ni u jednom idu na kraj, redom kako su došle.
func redomTeksta(oznake []string, prije, prijedlog []models.DioPropisa) []string {
	var red []string
	dodaj := func(o string) {
		if slices.Contains(oznake, o) && !slices.Contains(red, o) {
			red = append(red, o)
		}
	}
	i := 0
	for _, d := range prijedlog {
		if j := indeksDijela(prije, d.Oznaka); j >= 0 {
			for ; i < j; i++ {
				if indeksDijela(prijedlog, prije[i].Oznaka) < 0 {
					dodaj(prije[i].Oznaka)
				}
			}
		}
		dodaj(d.Oznaka)
	}
	for _, d := range prije {
		dodaj(d.Oznaka)
	}
	for _, o := range oznake {
		dodaj(o)
	}
	return red
}

// razvrstajPotvrde dijeli potvrde izmjene na važeće (otisak uputa i dijela
// prije izmjene se slažu) i zastarjele
func razvrstajPotvrde(potvrde []models.PotvrdaClanka, otisak string, prije []models.DioPropisa) (vazece, zastarjele map[string]models.PotvrdaClanka) {
	vazece, zastarjele = map[string]models.PotvrdaClanka{}, map[string]models.PotvrdaClanka{}
	for _, pt := range potvrde {
		if pt.OtisakIzmjene == otisak && pt.OtisakPrije == otisakUStanju(prije, pt.Oznaka) {
			vazece[pt.Oznaka] = pt
		} else {
			zastarjele[pt.Oznaka] = pt
		}
	}
	return vazece, zastarjele
}

// cekaPotvrdu je dio o koji čeka potvrdu: prijedlog programa ako ga ima i
// stara potvrda kad je zastarjela
func cekaPotvrdu(iz *models.IzmjenaPropisa, o, otisak string, prije []models.DioPropisa, prijedlog Primjena,
	napomene, provjere []string, zastarjele map[string]models.PotvrdaClanka) CekaPotvrdu {
	c := CekaPotvrdu{IzmjenaID: iz.ID, Izmjena: iz.NN, Oznaka: o, Napomene: napomene, Provjere: provjere,
		OtisakIzmjene: otisak, OtisakPrije: otisakUStanju(prije, o)}
	if i := indeksDijela(prijedlog.Dijelovi, o); i >= 0 {
		c.Prijedlog = &prijedlog.Dijelovi[i]
	}
	if z, ok := zastarjele[o]; ok {
		c.Zastarjela, c.StaraPotvrda = true, &z
	}
	return c
}

// OtisciPotvrde su otisci koje nosi potvrda dijela oznaka nakon izmjene
// izmjenaID: otisak uputa izmjene i otisak dijela u stanju prije te
// izmjene, složenom iz danih potvrda. ok je false kad izmjene nema.
func OtisciPotvrde(p models.Propis, izmjene []models.IzmjenaPropisa, potvrde []models.PotvrdaClanka,
	izmjenaID, oznaka string) (otisakIzmjene, otisakPrije string, ok bool) {
	red := RedIzmjena(izmjene)
	k := slices.IndexFunc(red, func(iz models.IzmjenaPropisa) bool { return iz.ID == izmjenaID })
	if k < 0 {
		return "", "", false
	}
	s := SloziStanje(p, red, potvrde, k)
	return OtisakUputa(red[k].Upute), otisakUStanju(s.zivi(), oznaka), true
}

// OtisakUputa je sha256 JSON-a uputa izmjene, heksadecimalno
func OtisakUputa(upute []models.UputaIzmjene) string {
	return otisak(upute)
}

// OtisakDijela je sha256 JSON-a dijela, heksadecimalno; dio kojeg nema
// (nil) ima svoj stalni otisak
func OtisakDijela(d *models.DioPropisa) string {
	return otisak(d)
}

func otisak(x any) string {
	b, _ := json.Marshal(x) // strukture bez mapa, kanala i funkcija: ne može pasti
	z := sha256.Sum256(b)
	return hex.EncodeToString(z[:])
}

// otisakUStanju je otisak dijela s oznakom među dijelovima d
func otisakUStanju(d []models.DioPropisa, oznaka string) string {
	if i := indeksDijela(d, oznaka); i >= 0 {
		return OtisakDijela(&d[i])
	}
	return OtisakDijela(nil)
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

// dira su oznake dijelova koje izmjena dira, redom uputa, s napomenama
// uputa koje program nije primijenio: dio iz cilja upute koju program nije
// primijenio ili koja je dio promijenila ili brisala (članak iza kojeg se
// dodaje novi ostaje isti, pa ne čeka); kod upute za cijeli tekst dijelovi
// koje je prijedlog promijenio, a kad je program nije primijenio, dijelovi
// sa starim riječima upute; i na kraju dijelovi koje je izmjena dodala.
func dira(prije []models.DioPropisa, prijedlog Primjena, upute []models.UputaIzmjene) ([]string, map[string][]string, map[string][]string) {
	d := diranje{prije: prije, prijedlog: prijedlog, napomene: map[string][]string{}, provjere: map[string][]string{}, stari: map[int]string{}}
	for _, u := range upute {
		d.stari[u.Redni] = u.Stari
	}
	for _, is := range prijedlog.Ishodi {
		d.ishod(is)
	}
	for _, dio := range prijedlog.Dijelovi {
		if indeksDijela(prije, dio.Oznaka) < 0 {
			d.dodaj(dio.Oznaka, "", false)
		}
	}
	return d.out, d.napomene, d.provjere
}

// diranje skuplja dijelove koje izmjena dira, s napomenama uputa
type diranje struct {
	prije     []models.DioPropisa
	prijedlog Primjena
	out       []string
	napomene  map[string][]string
	provjere  map[string][]string
	stari     map[int]string // stare riječi upute po rednom broju
}

func (d *diranje) dodaj(o, napomena string, provjera bool) {
	if !slices.Contains(d.out, o) {
		d.out = append(d.out, o)
	}
	d.dodajNapomenu(o, napomena, provjera)
}

// dodajNapomenu bilježi napomenu uz dio i pamti je li odredba primijenjena.
func (d *diranje) dodajNapomenu(o, napomena string, provjera bool) {
	if napomena == "" {
		return
	}
	if !slices.Contains(d.napomene[o], napomena) {
		d.napomene[o] = append(d.napomene[o], napomena)
	}
	if provjera && !slices.Contains(d.provjere[o], napomena) {
		d.provjere[o] = append(d.provjere[o], napomena)
	}
}

// dodajUzProvjeru dodaje dio i napomenu upute, označavajući napomenu kao
// provjeru kad je uputa primijenjena i promijenila taj dio.
func (d *diranje) dodajUzProvjeru(o string, is IshodUpute) {
	d.dodaj(o, is.Napomena, is.Provjera && d.promijenjen(o))
}

// promijenjen: dio je u prijedlogu drukčiji ili ga više nema
func (d *diranje) promijenjen(o string) bool {
	i, j := indeksDijela(d.prije, o), indeksDijela(d.prijedlog.Dijelovi, o)
	return i >= 0 && (j < 0 || !isti(d.prije[i], d.prijedlog.Dijelovi[j]))
}

// ishod dodaje dijelove jedne upute: iz njezina cilja, a kod upute za cijeli
// tekst promijenjene dijelove i, kad je program nije primijenio, dijelove sa
// starim riječima (bez starih riječi sve)
func (d *diranje) ishod(is IshodUpute) {
	for _, o := range is.Dijelovi {
		if !is.Primijenjena || d.promijenjen(o) {
			d.dodajUzProvjeru(o, is)
		}
	}
	if len(is.Dijelovi) > 0 {
		return
	}
	korijeni := Korijeni(d.stari[is.Redni])
	for _, dio := range d.prije {
		if d.promijenjen(dio.Oznaka) || !is.Primijenjena && (len(korijeni) == 0 || ImaSveKorijene(Svedi(TekstDijela(dio)), korijeni)) {
			d.dodajUzProvjeru(dio.Oznaka, is)
		}
	}
}

// isti javlja imaju li dva dijela isti sadržaj
func isti(a, b models.DioPropisa) bool {
	return otisak(a) == otisak(b)
}
