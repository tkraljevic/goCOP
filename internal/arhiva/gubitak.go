package arhiva

// Što bi nestalo iz arhive kad bi paket zamijenio letvu.
//
// Paket je cjelovita izjava o letvi: ugradnja briše sve što je o njoj bilo i
// upisuje paket (Ugradi). Kad uloge prijeđu na računalo čije je stablo
// zastarjelo, ulaganje na njemu niz gradi iznova iz vlastitih datoteka, pa u
// paketu nedostaje razdoblje koje je prethodni izdavatelj već objavio, a broj
// izdanja je ipak veći. Usporedba vremena očitanja to pokaže prije ugradnje i
// prije objave.
//
// Uspoređuje se po skupini niza: izvor zajedno sa svojim -kvar nizom, ista
// veličina i vrsta. Odvajanje kvarova očitanje samo seli u -kvar niz, pa iz
// skupine ništa ne nestaje. Skupinu koje u paketu nema uopće namjerno je
// maknuo izdavatelj (Makni), jer gradnja niz bez datoteke ne briše, ali samo
// kad je paket izdao isti izdavatelj čije podatke arhiva drži. Kad je
// izdavatelj drugi, ili je letva sagrađena ovdje, skupina koje nema broji se
// cijela: drugi izdavatelj ne zna za tuđi niz, pa ga ne može namjerno
// maknuti. Izvedeni nizovi se ne gledaju: spoj se slaže iz ostalih nizova, a
// -ispravljeno je izračunat prema ručnim očitanjima, dok izmjereno ostaje u
// izvornom nizu.

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// NajviseZaredom je koliko očitanja zaredom smije nedostajati, a da se to ne
// smatra gubitkom: čišćenje ispada zna maknuti pojedinačno očitanje.
const NajviseZaredom = 2

// Gubitak je ono što bi nestalo: očitanja u rupama duljim od NajviseZaredom i
// razdoblje od prvog do zadnjeg od njih. Nizovi su skupine kojih u paketu
// nema uopće, riječima („hv-uzivo (vodostaj)”), abecedom; njihova su
// očitanja uključena u broj i razdoblje.
type Gubitak struct {
	Ocitanja int
	Od, Do   time.Time
	Nizovi   []string
}

// Ima javlja bi li išta nestalo.
func (g Gubitak) Ima() bool { return g.Ocitanja > 0 }

// Razdoblje je razdoblje gubitka riječima, po danima u zoni z: „za 15. 12. 2026.”
// ili „od 15. 12. 2026. do 20. 12. 2026.”. Uvijek završava točkom datuma.
func (g Gubitak) Razdoblje(z *time.Location) string {
	od, do := g.Od.In(z).Format("2. 1. 2006."), g.Do.In(z).Format("2. 1. 2006.")
	if od == do {
		return "za " + od
	}
	return "od " + od + " do " + do
}

// skupinaNiza je izvor sa svojim -kvar nizom, veličina i vrsta.
type skupinaNiza struct{ izvor, velicina, vrsta string }

func skupinaZa(izvor, velicina, vrsta string) skupinaNiza {
	return skupinaNiza{strings.TrimSuffix(izvor, nastavakKvara), velicina, vrsta}
}

// String je skupina riječima: izvor i veličina, a vrsta samo kad nije satna.
func (s skupinaNiza) String() string {
	if s.vrsta == "satni" {
		return s.izvor + " (" + s.velicina + ")"
	}
	return s.izvor + " (" + s.velicina + ", " + s.vrsta + ")"
}

// izvedeni javlja je li niz izveden iz drugih (spoj, ispravljeni), pa se ne
// uspoređuje
func izvedeni(izvor string) bool {
	return izvor == "spoj" || strings.HasSuffix(izvor, NastavakIspravljeno)
}

// vremenaSkupina su vremena očitanja po skupini, poredana i bez dvojnika.
type vremenaSkupina map[skupinaNiza][]int64

func (v vremenaSkupina) dodaj(izvor, velicina, vrsta string, t ...int64) {
	if izvedeni(izvor) {
		return
	}
	k := skupinaZa(izvor, velicina, vrsta)
	v[k] = append(v[k], t...)
}

func (v vremenaSkupina) sredi() vremenaSkupina {
	for k, t := range v {
		slices.Sort(t)
		v[k] = slices.Compact(t)
	}
	return v
}

// vremena su vremena očitanja paketa po skupini
func (s *Sadrzaj) vremena() vremenaSkupina {
	v := vremenaSkupina{}
	for i, n := range s.nizovi {
		v.dodaj(n.Izvor, n.Velicina, n.Vrsta, s.vrijeme[i]...)
	}
	return v.sredi()
}

// vremenaUArhivi su vremena očitanja letve u arhivi, po skupini
func vremenaUArhivi(db Izvrsitelj, letva string) (vremenaSkupina, error) {
	rows, err := db.Query(`SELECT n.izvor, n.velicina, n.vrsta, o.vrijeme
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id WHERE n.letva = ?`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	v := vremenaSkupina{}
	for rows.Next() {
		var izvor, velicina, vrsta string
		var t int64
		if err := rows.Scan(&izvor, &velicina, &vrsta, &t); err != nil {
			return nil, err
		}
		v.dodaj(izvor, velicina, vrsta, t)
	}
	return v.sredi(), rows.Err()
}

// GubitakUArhivi kaže što bi iz arhive nestalo kad bi se paket s ugradio
// umjesto onoga što arhiva o toj letvi ima.
func GubitakUArhivi(db Izvrsitelj, s *Sadrzaj) (Gubitak, error) {
	imamo, err := vremenaUArhivi(db, s.Manifest.Letva)
	if err != nil {
		return Gubitak{}, fmt.Errorf("očitanja letve %s u arhivi: %w", s.Manifest.Letva, err)
	}
	drugi, err := drugiIzdavatelj(db, s)
	if err != nil {
		return Gubitak{}, fmt.Errorf("izdavatelj letve %s u arhivi: %w", s.Manifest.Letva, err)
	}
	return nestaje(imamo, s.vremena(), drugi), nil
}

// drugiIzdavatelj javlja drži li arhiva o letvi paketa s nešto što nije
// izdao izdavatelj tog paketa: zadnji primljeni paket letve izdao je netko
// drugi, ili je letva sagrađena ovdje, bez primljenog paketa ili poslije
// njega.
func drugiIzdavatelj(db Izvrsitelj, s *Sadrzaj) (bool, error) {
	p, _ := Primljeno(db, s.Manifest.Letva) // stara arhiva bez tablice: kao da paket nije primljen
	if p == nil || p.Izdao != s.Manifest.Izdao {
		return true, nil
	}
	return SagradenoNakonPrimanja(db, s.Manifest.Letva)
}

// GubitakPremaPaketu kaže koja očitanja paketa prije nedostaju u paketu novi.
func GubitakPremaPaketu(prije, novi *Sadrzaj) Gubitak {
	return nestaje(prije.vremena(), novi.vremena(), prije.Manifest.Izdao != novi.Manifest.Izdao)
}

// nestaje zbraja očitanja iz imamo kojih u stize nema, u rupama duljim od
// NajviseZaredom. Skupinu koje u stize nema uopće broji cijelu kad stize
// dolazi od drugog izdavatelja (drugi); inače je izdavatelj sam maknuo.
func nestaje(imamo, stize vremenaSkupina, drugi bool) Gubitak {
	var g Gubitak
	for k, ima := range imamo {
		switch st := stize[k]; {
		case len(st) > 0:
			g.rupe(ima, st)
		case drugi && len(ima) > 0:
			g.upisi(ima)
			g.Nizovi = append(g.Nizovi, k.String())
		}
	}
	slices.Sort(g.Nizovi)
	return g
}

// rupe dodaje u g nizove očitanja iz ima (poredano) kojih u st (poredano)
// nema
func (g *Gubitak) rupe(ima, st []int64) {
	pocetak, j := 0, 0
	for i, t := range ima {
		if sadrzi(st, &j, t) {
			g.dodaj(ima[pocetak:i])
			pocetak = i + 1
		}
	}
	g.dodaj(ima[pocetak:])
}

// sadrzi javlja je li t u poredanom st, tražeći od indeksa *j dalje, koji
// pomiče
func sadrzi(st []int64, j *int, t int64) bool {
	for *j < len(st) && st[*j] < t {
		*j++
	}
	return *j < len(st) && st[*j] == t
}

// dodaj upisuje rupu (poredana vremena) u gubitak, kad je dulja od
// NajviseZaredom
func (g *Gubitak) dodaj(rupa []int64) {
	if len(rupa) > NajviseZaredom {
		g.upisi(rupa)
	}
}

// upisi upisuje očitanja (poredana vremena, barem jedno) u gubitak, bez
// obzira na duljinu
func (g *Gubitak) upisi(rupa []int64) {
	od, do := time.Unix(rupa[0], 0).UTC(), time.Unix(rupa[len(rupa)-1], 0).UTC()
	if g.Ocitanja == 0 || od.Before(g.Od) {
		g.Od = od
	}
	if g.Ocitanja == 0 || do.After(g.Do) {
		g.Do = do
	}
	g.Ocitanja += len(rupa)
}
