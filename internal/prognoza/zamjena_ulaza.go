package prognoza

// Zamjena ulaza dnevnog modela preko protoka susjeda.
//
// Botovo je ulaz dnevnog modela Terezinom Polju, Donjem Miholjcu, Belišću i
// Osijeku, a imala ga je i svaka njihova rezerva. Kad je mjerni uređaj
// Botova u prosincu 2026. stao i program ga prepoznao kao kvar, dnevni
// model nije računao ni za njih ni za samo Botovo. Te četiri letve sad
// imaju i rezervu s Donjom Dubravom umjesto Botova (DnevneRezerve), ali
// zamjena je prva: s njom računa glavni model. Rekonstrukcija iz
// promjena susjeda (Rekonstrukcije) Botovu ne pomaže, jer ga vode
// elektrane, a i popunjava najviše dva dana.
//
// Zato dnevni model Botovu dugu rupu popuni preko protoka: satni vodostaj
// susjeda kroz njegovu krivulju postane protok, protoci se zbroje i kroz
// krivulju Botova vrate u centimetre. Razlika prema Botovu uzima se iz zadnja
// 24 sata prije rupe i doda svakom satu. Kad načina ima više, sat je prosjek
// onih koji ga mogu dati; Novo Virje zadnjih pet sati još nema, pa ih daju
// Donja Dubrava i Goričan.
//
// Izmjereno na arhivi 18. 12. 2026. (zastoji naučeni na 2013.–2021.,
// provjera na 2022.–2026.), 95 % grešaka dnevnog srednjaka kroz rupu od
// deset dana: prvi dan ±6 cm, deseti ±11. Pri visokoj vodi samo Novo Virje
// griješi ±35, samo Donja Dubrava i Goričan ±22, a prosjek ±12. Dan izdanja,
// kojem zadnjih pet sati daju samo Donja Dubrava i Goričan, ±13. Zadržano
// zadnje mjerenje griješi ±76.
//
// Zamjena je samo za dnevni model, i to u centimetrima letve, pa postojeći
// modeli računaju bez novog učenja. Satni lanac ima svoje rezerve (Rezerve),
// a zamijenjeni sati ne pokazuju se kao mjerenje. Uz izdanje stoji napomena
// kao za rekonstrukciju.

import (
	"context"
	"slices"
	"sort"
	"time"

	"gocop/internal/models"
)

// DioZamjene je letva čiji protok ulazi u zamjenu: letva koja se zamjenjuje u
// satu t uzima njezin protok u satu t − Zastoj (uzvodna je iznad nule,
// nizvodna ispod).
type DioZamjene struct {
	Letva  string
	Zastoj int64
}

// ZamjenaUlaza su načini kojima se letvi popuni duga rupa; svaki je zbroj
// protoka svojih dijelova. Tocnost je u cm: 95 % grešaka dnevnog srednjaka.
type ZamjenaUlaza struct {
	Nacini  [][]DioZamjene
	Tocnost int
}

// ZamjeneUlaza su letve kojima dnevni model dugu rupu popuni preko protoka.
// Letva mora biti karika satnog lanca: inače bi sidro dnevnog modela
// zamijenjeni sat pokazalo kao mjerenje.
var ZamjeneUlaza = map[string]ZamjenaUlaza{
	"botovo": {Nacini: [][]DioZamjene{
		{{Letva: "novo-virje", Zastoj: -5}},
		{{Letva: "donja-dubrava", Zastoj: 1}, {Letva: "gorican", Zastoj: 10}},
	}, Tocnost: 13},
}

// rupaNiza su prvi i zadnji sat slijeda bez vrijednosti.
type rupaNiza struct{ od, do int64 }

// rupeNiza su slijedovi sati od od do sada u kojima niz nema vrijednosti ni
// premošćene (Niz.U), dulji od RekonstrukcijaOd; kraće prognoza premosti
// sama.
func rupeNiza(n Niz, od, sada int64) []rupaNiza {
	var out []rupaNiza
	for t := od; t <= sada; t++ {
		if imaSat(n, t) {
			continue
		}
		kraj := t
		for kraj < sada && !imaSat(n, kraj+1) {
			kraj++
		}
		if kraj-t+1 > RekonstrukcijaOd {
			out = append(out, rupaNiza{t, kraj})
		}
		t = kraj
	}
	return out
}

// imaSat javlja ima li niz vrijednost u satu t, i premošćenu.
func imaSat(n Niz, t int64) bool {
	_, ima := n.U(t)
	return ima
}

// Zamijeni popunjava letvi rupe od sata od do sada (rupeNiza) načinima z;
// protoci su satni protoci dijelova, odrezani na sada, a krivulje su
// krivulje letve. Vraća niz sa zamijenjenim satima i rupe za napomenu;
// vlastito mjerenje se ne dira.
func Zamijeni(letva Niz, z ZamjenaUlaza, protoci map[string]Niz, krivulje []models.HQKrivulja, od, sada int64) (Niz, []RekonstruiranaRupa) {
	vrijednosti := make(map[int64]float64, len(letva.Sati))
	for i, t := range letva.Sati {
		vrijednosti[t] = letva.Iznosi[i]
	}
	var rupe []RekonstruiranaRupa
	for _, g := range rupeNiza(letva, od, sada) {
		if r, ok := popuniZamjenom(letva, g, sada, z, protoci, krivulje, vrijednosti); ok {
			rupe = append(rupe, r)
		}
	}
	if len(rupe) == 0 {
		return letva, nil
	}
	return NoviNiz(vrijednosti), rupe
}

// popuniZamjenom popunjava jednu rupu. Svaki način dobiva razliku prema
// letvi iz zadnja 24 sata prije rupe; sat je prosjek načina koji ga mogu dati.
func popuniZamjenom(letva Niz, g rupaNiza, sada int64, z ZamjenaUlaza, protoci map[string]Niz,
	krivulje []models.HQKrivulja, vrijednosti map[int64]float64) (RekonstruiranaRupa, bool) {
	r := RekonstruiranaRupa{Zadnje: g.od - 1, Sljedece: sljedeciSat(letva, g.do, sada), Tocnost: z.Tocnost}
	if zadnje, ima := letva.ZadnjiSatDo(g.od); ima {
		r.Zadnje = zadnje
	}
	razlike := make([]float64, len(z.Nacini))
	for i, nacin := range z.Nacini {
		razlike[i] = razlikaPrije(letva, g.od, nacin, protoci, krivulje)
	}
	uzet := make([]bool, len(z.Nacini))
	for t := g.od; t <= g.do; t++ {
		if v, ok := satZamjene(t, z, razlike, protoci, krivulje, uzet); ok {
			vrijednosti[t] = v
			r.Sati++
			r.Do = t
		}
	}
	r.Iz = izvoriZamjene(z, uzet)
	return r, r.Sati > 0
}

// satZamjene je prosjek načina koji daju sat t, svaki sa svojom razlikom;
// uzet bilježi koji su načini dali barem jedan sat.
func satZamjene(t int64, z ZamjenaUlaza, razlike []float64, protoci map[string]Niz, krivulje []models.HQKrivulja, uzet []bool) (float64, bool) {
	var zbroj float64
	n := 0
	for i, nacin := range z.Nacini {
		if v, ok := procjenaZamjene(t, nacin, protoci, krivulje); ok {
			zbroj += v + razlike[i]
			n++
			uzet[i] = true
		}
	}
	return zbroj / float64(max(n, 1)), n > 0
}

// izvoriZamjene su dijelovi načina koji su dali barem jedan sat, za
// napomenu.
func izvoriZamjene(z ZamjenaUlaza, uzet []bool) []Susjed {
	var out []Susjed
	for i, nacin := range z.Nacini {
		for _, d := range nacin {
			if uzet[i] {
				out = append(out, Susjed{Letva: d.Letva, Zastoj: d.Zastoj})
			}
		}
	}
	return out
}

// sljedeciSat je prvo mjerenje iza rupe koja završava u satu do; 0 kad rupa
// traje do sada.
func sljedeciSat(n Niz, do, sada int64) int64 {
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] > do })
	if do >= sada || i == len(n.Sati) {
		return 0
	}
	return n.Sati[i]
}

// razlikaPrije je srednja razlika letve i načina u zadnja 24 sata prije
// rupe; bez barem satiZaDan sati s oboje nula.
func razlikaPrije(letva Niz, od int64, nacin []DioZamjene, protoci map[string]Niz, krivulje []models.HQKrivulja) float64 {
	var zbroj float64
	n := 0
	for t := od - 24; t < od; t++ {
		l, ima := letva.U(t)
		v, ok := procjenaZamjene(t, nacin, protoci, krivulje)
		if ima && ok {
			zbroj += l - v
			n++
		}
	}
	if n < satiZaDan {
		return 0
	}
	return zbroj / float64(n)
}

// procjenaZamjene je vodostaj letve u satu t iz zbroja protoka dijelova,
// kroz krivulju letve koja tada vrijedi.
func procjenaZamjene(t int64, nacin []DioZamjene, protoci map[string]Niz, krivulje []models.HQKrivulja) (float64, bool) {
	var q float64
	for _, d := range nacin {
		v, ima := protoci[d.Letva].U(t - d.Zastoj)
		if !ima {
			return 0, false
		}
		q += v
	}
	k := KrivuljaZa(krivulje, time.Unix(t*3600, 0).UTC())
	if k == nil {
		return 0, false
	}
	cm, _, ok := k.Vodostaj(q)
	return float64(cm), ok
}

// zamjeneDnevnog bilježi rupe ulaza koje je dnevni model popunio zamjenom:
// opis u izbor, za karticu letve, a rupe za upozorenja izdanja.
type zamjeneDnevnog struct {
	izbor map[string]Izbor
	rupe  map[string][]RekonstruiranaRupa
}

// zabiljezi pamti rupe koje sežu u zadnja četiri dana prije sada, kao
// rekonstrukcija (rekonstrukcijaDo).
func (z zamjeneDnevnog) zabiljezi(letva string, rupe []RekonstruiranaRupa, sada int64) {
	rupe = slices.DeleteFunc(rupe, func(r RekonstruiranaRupa) bool {
		return r.Do < sada-RekonstrukcijaNapomena || r.Zadnje >= sada
	})
	if len(rupe) == 0 {
		return
	}
	z.rupe[letva] = rupe
	z.izbor["rekonstrukcija:"+letva] = Izbor{Opis: OpisRekonstrukcije(rupe)}
}

// uzZamjenu popunjava ulazu dnevnog modela dugu rupu (ZamjeneUlaza) i
// bilježi je za napomenu. Letva bez zamjene ili bez duge rupe ostaje kakva
// jest.
func (o *Osvjezivac) uzZamjenu(ctx context.Context, letva string, n Niz, od time.Time, sada int64, zam zamjeneDnevnog) Niz {
	z, ima := ZamjeneUlaza[letva]
	pocetak := (od.Unix() + 3599) / 3600
	if !ima || len(rupeNiza(n, pocetak, sada)) == 0 {
		return n
	}
	krivulje, err := o.ucitajKrivulje(ctx, letva)
	if err != nil {
		return n
	}
	out, rupe := Zamijeni(n, z, o.protociZamjene(ctx, z, od, sada), krivulje, pocetak, sada)
	kvaroviRupa(ctx, letva, rupe)
	zam.zabiljezi(letva, rupe, sada)
	return out
}

// protociZamjene su satni protoci dijelova zamjene do sada; dio bez
// protoka izostaje, pa njegov način ne daje sate.
func (o *Osvjezivac) protociZamjene(ctx context.Context, z ZamjenaUlaza, od time.Time, sada int64) map[string]Niz {
	protoci := map[string]Niz{}
	for _, nacin := range z.Nacini {
		for _, d := range nacin {
			if p, err := o.ucitajNiz(ctx, Izvor{Letva: d.Letva, Velicina: "protok"}, od); err == nil {
				protoci[d.Letva] = p.DoSata(sada)
			}
		}
	}
	return protoci
}

// dodajRekonstruirano dodaje rupe koje je popunio dnevni model.
func (i *Ishod) dodajRekonstruirano(rupe map[string][]RekonstruiranaRupa) {
	for l, r := range rupe {
		if i.Rekonstruirano == nil {
			i.Rekonstruirano = map[string][]RekonstruiranaRupa{}
		}
		i.Rekonstruirano[l] = append(i.Rekonstruirano[l], r...)
	}
}
