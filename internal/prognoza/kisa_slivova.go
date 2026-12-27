package prognoza

// Kiša po slivovima za naslovnu: koliko je palo na kojem međuslivu i koliko
// se još očekuje, prema onome što je za taj međusliv uobičajeno, i na kojim
// će letvama zbog toga porasti voda. Uobičajeno je ERA5 od 1990. (isti niz
// na kojem dnevni model uči); uživo su zadnja 24 i 72 sata do sada i
// prognoza sljedećih 48 sati s Open-Meteo, kao u dnevnom modelu.
//
// Najveća vrijednost u provjeri dnevnog modela je kiša koja tek dolazi, pa
// upozorenje gleda i palo i palo s prognozom zajedno.

import (
	"cmp"
	"database/sql"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"sort"
	"sync"
	"time"
)

// RazineKise su koliko dana godišnje u prosjeku padne toliko kiše ili više:
// žuto, narančasto, crveno.
var RazineKise = [3]float64{3, 1, 0.2}

// PragoviKise su pragovi jednog međusliva u mm za zbroj jednog i triju dana,
// po razinama RazineKise.
type PragoviKise struct {
	Dan1, Dan3 [3]float64
	Godina     int // koliko je godina niza iza pragova
}

// Ima javlja postoje li pragovi s kojima se kiša međusliva može usporediti.
func (p PragoviKise) Ima() bool {
	for i := range p.Dan1 {
		if p.Dan1[i] > 0 || p.Dan3[i] > 0 {
			return true
		}
	}
	return false
}

// StanjeSliva je kiša jednog međusliva sada.
type StanjeSliva struct {
	Sliv                     string
	Palo24, Palo72, Dolazi48 float64
	Ima                      bool // ima li uopće podataka uživo (zadnja 24 h)
	ImaPalo72                bool // zna li se potpun zbroj zadnja 72 h (dani -2, -1, 0)
	ImaDolazi48              bool // zna li se potpun zbroj sljedećih 48 h (dani 1, 2)
	Razina                   int  // 0 ništa neuobičajeno, 1 žuto, 2 narančasto, 3 crveno
	Zasto                    string
	Ucestalost               string // koliko je to rijetko, riječima
	Letve                    []string
	Pragovi                  PragoviKise
	// Dani je kiša po danima od prekjučer do prekosutra (ključevi -2…2 niza,
	// na desetinku), a ImaDan kaže koji dan niz ima
	Dani   [5]float64
	ImaDan [5]bool
	// Poslije48 je kiša od 48. do 72. sata unaprijed (ključ 3 niza): ne ulazi
	// u razinu, ali kartica je spominje, da „0 mm u 48 h” ne sakrije kišu
	// koja dolazi odmah iza toga
	Poslije48    float64
	ImaPoslije48 bool
	// Dolazi6 je kiša očekivana u idućih DaniKiseUnaprijed dana: s tolikom
	// kišom računa porast vode. ImaDolazi6 je laž kad izdanju fali neki od
	// tih dana, jer tada model porast i ne računa.
	Dolazi6    float64
	ImaDolazi6 bool
	// Zadrzano: kiša je sad ispod praga razine, ali razina se drži jer je
	// bila iznad u nekom od zadnjih IzdanjaZadrzavanja izdanja
	Zadrzano bool
}

// NepotpunaOcjena javlja nedostaje li međuslivu dan kiše u 72 h ili 48 h zbog
// kojeg se na temelju poznatih pragova ne može isključiti viša razina kiše.
func (s StanjeSliva) NepotpunaOcjena() bool {
	if !s.Ima || (s.ImaPalo72 && s.ImaDolazi48) {
		return false
	}
	for i := s.Razina; i < len(s.Pragovi.Dan3); i++ {
		if s.Pragovi.Dan3[i] > 0 {
			return true
		}
	}
	return false
}

// DaniKiseUnaprijed je koliko dana prognozirane kiše model zbraja za porast
// vode (najdulji od OborinskiDaniUnaprijed)
var DaniKiseUnaprijed = OborinskiDaniUnaprijed[len(OborinskiDaniUnaprijed)-1]

// IzdanjaZadrzavanja: upaljena razina kiše spušta se tek kad je kiša toliko
// izdanja (sati) zaredom ispod praga, da upozorenje ne treperi kad se
// prognoza kiše oko praga mijenja iz sata u sat (Odluke (10. 12. 2026.)).
const IzdanjaZadrzavanja = 6

// TekstZadrzano kartica piše uz razinu koja se drži. Ne kaže da je kiša
// malo ispod praga: u šest sati iz zbroja zadnja 24 h može ispasti i jaka
// kiša. „Ovog” praga: kiša zna i dalje biti iznad nižeg.
const TekstZadrzano = "sad ispod ovog praga, oznaka ostaje najviše 6 sati"

// PragoviIzNiza računa pragove iz dnevnog niza međusliva. Prag koji se iz
// niza ne da odrediti ostaje 0 mm, a to znači da praga nema (vidi prijeden).
func PragoviIzNiza(n DnevniNiz) (PragoviKise, bool) {
	if len(n) < 3650 {
		return PragoviKise{}, false
	}
	jedan, tri := zbrojeviKise(n)
	p := PragoviKise{Godina: int(math.Round(float64(len(jedan)) / 365.25))}
	for i, r := range RazineKise {
		p.Dan1[i] = pragUcestalosti(jedan, r)
		p.Dan3[i] = pragUcestalosti(tri, r)
	}
	return p, true
}

// zbrojeviKise vraća kišu svakog dana niza i zbroj triju dana za svaki dan
// kojem niz ima i oba dana prije.
func zbrojeviKise(n DnevniNiz) (jedan, tri []float64) {
	dani := make([]int64, 0, len(n))
	for d := range n {
		dani = append(dani, d)
	}
	sort.Slice(dani, func(a, b int) bool { return dani[a] < dani[b] })
	jedan = make([]float64, 0, len(dani))
	tri = make([]float64, 0, len(dani))
	for _, d := range dani {
		jedan = append(jedan, n[d])
		a, ok1 := n[d-1]
		b, ok2 := n[d-2]
		if ok1 && ok2 {
			tri = append(tri, n[d]+a+b)
		}
	}
	return jedan, tri
}

// pragUcestalosti vraća kišu koju niz dosegne u prosjeku puta godišnje, a
// najmanje jednom u cijelom nizu. Niz bez nijednog zbroja triju dana (npr.
// kad fali svaki drugi dan) prag ne daje, pa ostaje 0 mm.
func pragUcestalosti(v []float64, puta float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	k := max(int(math.Round(puta*float64(len(s))/365.25)), 1)
	return s[len(s)-k]
}

// rokPraznihPragova je koliko dugo se pamti prazan rezultat PragoviSlivova
// prije novog čitanja arhive, da svako otvaranje stranice ne čita cijelu
// povijest kad arhiva još nema dovoljno dug niz.
var rokPraznihPragova = 10 * time.Minute

// sadaPragova i citajDnevneOborine zamjenjuju se u testovima.
var (
	sadaPragova        = time.Now
	citajDnevneOborine = UkupneDnevneOborine
)

type pozivPragova struct {
	gotovo  chan struct{}
	pragovi map[string]PragoviKise
	err     error
}

// pragoviPredmemorija drži pragove jedan dan: arhiva se mijenja rijetko.
// Prazan rezultat drži se kratko (rokPraznihPragova), a istodobni zahtjevi
// dijele jedno čitanje arhive (uTijeku).
var pragoviPredmemorija struct {
	sync.Mutex
	dan      string
	pragovi  map[string]PragoviKise
	praznoDo time.Time
	uTijeku  *pozivPragova
}

func zapamceniPragovi(sad time.Time, danas string) (map[string]PragoviKise, bool) {
	if pragoviPredmemorija.dan == danas && len(pragoviPredmemorija.pragovi) > 0 {
		return pragoviPredmemorija.pragovi, true
	}
	if sad.Before(pragoviPredmemorija.praznoDo) {
		return map[string]PragoviKise{}, true
	}
	return nil, false
}

func spremiPragove(sad time.Time, out map[string]PragoviKise) {
	if len(out) > 0 {
		pragoviPredmemorija.dan = sad.Format("2006-01-02")
		pragoviPredmemorija.pragovi = out
		pragoviPredmemorija.praznoDo = time.Time{}
		return
	}
	pragoviPredmemorija.dan, pragoviPredmemorija.pragovi = "", nil
	pragoviPredmemorija.praznoDo = sad.Add(rokPraznihPragova)
}

func racunajPragove(arhiva *sql.DB, tocke []OborinskaTocka) (map[string]PragoviKise, error) {
	ob, err := citajDnevneOborine(arhiva, tocke)
	if err != nil {
		return nil, err
	}
	out := map[string]PragoviKise{}
	for s := range SlivoviUPrognozi() {
		if p, ok := PragoviIzNiza(ob[OborinaKljuc(s)]); ok {
			out[s] = p
		}
	}
	return out, nil
}

// PragoviSlivova vraća pragove za međuslivove iz arhive (ERA5), računate
// jednom dnevno, na ukupnoj oborini (kiša i snijeg), bez modela snijega.
// Prazan rezultat pamti se samo kratko, a istodobni zahtjevi dijele jedno
// čitanje arhive.
func PragoviSlivova(arhiva *sql.DB, tocke []OborinskaTocka) (map[string]PragoviKise, error) {
	sad := sadaPragova()
	danas := sad.Format("2006-01-02")
	pragoviPredmemorija.Lock()
	if p, ok := zapamceniPragovi(sad, danas); ok {
		pragoviPredmemorija.Unlock()
		return p, nil
	}
	if poziv := pragoviPredmemorija.uTijeku; poziv != nil {
		pragoviPredmemorija.Unlock()
		<-poziv.gotovo
		return poziv.pragovi, poziv.err
	}
	poziv := &pozivPragova{gotovo: make(chan struct{})}
	pragoviPredmemorija.uTijeku = poziv
	pragoviPredmemorija.Unlock()

	out, err := racunajPragove(arhiva, tocke)

	pragoviPredmemorija.Lock()
	poziv.pragovi, poziv.err = out, err
	if err == nil {
		spremiPragove(sadaPragova(), out)
	}
	pragoviPredmemorija.uTijeku = nil
	close(poziv.gotovo)
	pragoviPredmemorija.Unlock()
	return out, err
}

// StanjeSlivova uspoređuje kišu oko sada (OborineOkoSada: ključ 0 su 24 sata
// do sada, -1 i -2 dani prije, 1 i 2 sljedeća 24 i 48 sati, 3 treći dan) s
// pragovima.
// Međuslivovi idu redom kako se pojavljuju u dnevnom modelu (A, B, C…), a
// letve redom niz tok.
func StanjeSlivova(oborine map[string]DnevniNiz, pragovi map[string]PragoviKise) []StanjeSliva {
	letve := SlivoviUPrognozi()
	slivovi := make([]string, 0, len(letve))
	for s := range letve {
		slivovi = append(slivovi, s)
	}
	sort.Strings(slivovi)
	var out []StanjeSliva
	for _, s := range slivovi {
		p, imaP := pragovi[s]
		st := kisaSliva(oborine[OborinaKljuc(s)])
		st.Sliv, st.Letve, st.Pragovi = s, letve[s], p
		if imaP && st.Ima {
			st.Razina, st.Zasto, st.Ucestalost = razinaKiseStanja(p, st)
		}
		out = append(out, st)
	}
	return out
}

// ZadrziRazine diže razinu međusliva na najvišu iz ranijih stanja kad je
// sada niža: tako se razina drži dok kiša nije ispod praga u svim ranijim
// izdanjima. Razlog i učestalost dolaze iz stanja koje je razinu dalo, a kad
// ih je više, iz prvoga u popisu.
func ZadrziRazine(stanja []StanjeSliva, ranija ...[]StanjeSliva) {
	for i := range stanja {
		st := &stanja[i]
		if !st.Ima {
			continue
		}
		for _, r := range ranija {
			for _, p := range r {
				if p.Sliv == st.Sliv && p.Razina > st.Razina {
					st.Razina, st.Zasto, st.Ucestalost, st.Zadrzano = p.Razina, p.Zasto, p.Ucestalost, true
				}
			}
		}
	}
}

// StanjeSlivovaSZadrzavanjem je StanjeSlivova uz razine zadnjih
// IzdanjaZadrzavanja izdanja do sata izdano (uključivo), iz kiše koju su
// ta izdanja imala. Kad se ranija izdanja ne daju pročitati, razine su
// samo od sada, a uzrok ide u dnevnik programa.
func StanjeSlivovaSZadrzavanjem(db *sql.DB, izdano int64, oborine map[string]DnevniNiz, pragovi map[string]PragoviKise) []StanjeSliva {
	stanja := StanjeSlivova(oborine, pragovi)
	ranija, err := kisaRanijihIzdanja(db, izdano-IzdanjaZadrzavanja+1, izdano)
	if err != nil {
		log.Printf("kiša po slivovima: razine ranijih izdanja: %v", err)
	}
	// od najnovijeg: kad je istu razinu dalo više izdanja, razlog je uvijek isti
	for _, sat := range slices.Backward(slices.Sorted(maps.Keys(ranija))) {
		ZadrziRazine(stanja, StanjeSlivova(ranija[sat], pragovi))
	}
	return stanja
}

// kisaRanijihIzdanja vraća kišu po međuslivovima svakog izdanja od sata od
// do sata do (uključivo), u zadnjoj verziji izdanja kao KisaIzdanja.
func kisaRanijihIzdanja(db *sql.DB, od, do int64) (map[int64]map[string]DnevniNiz, error) {
	r, err := db.Query(`SELECT k.izdano, k.sliv, k.dan, k.mm FROM kisa_izdanja k
		JOIN (SELECT izdano, max(verzija) AS verzija FROM izdanja WHERE izdano BETWEEN ? AND ? GROUP BY izdano) z
		ON k.izdano = z.izdano AND k.verzija = z.verzija`, od, do)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[int64]map[string]DnevniNiz{}
	for err == nil && r.Next() {
		var sat, dan int64
		var sliv string
		var mm float64
		if err = r.Scan(&sat, &sliv, &dan, &mm); err == nil {
			if out[sat] == nil {
				out[sat] = map[string]DnevniNiz{}
			}
			if out[sat][sliv] == nil {
				out[sat][sliv] = DnevniNiz{}
			}
			out[sat][sliv][dan] = mm
		}
	}
	return out, cmp.Or(err, r.Err())
}

// kisaSliva vraća kišu međusliva oko sada: palo u zadnja 24 i 72 sata i što
// se očekuje u sljedećih 48 sati, na desetinku milimetra.
func kisaSliva(n DnevniNiz) StanjeSliva {
	v0, ok0 := n[0]
	v1, ok1 := n[-1]
	v2, ok2 := n[-2]
	f1, okf1 := n[1]
	f2, okf2 := n[2]
	st := StanjeSliva{Ima: ok0, Palo24: math.Round(v0*10) / 10}
	for i := range st.Dani {
		v, ok := n[int64(i-2)]
		st.Dani[i], st.ImaDan[i] = math.Round(v*10)/10, ok
	}
	if ok0 && ok1 && ok2 {
		st.Palo72 = math.Round((v0+v1+v2)*10) / 10
		st.ImaPalo72 = true
	}
	st.Poslije48, st.ImaPoslije48 = naDesetinku(n, 3)
	st.Dolazi6, st.ImaDolazi6 = zbrojUnaprijed(n, DaniKiseUnaprijed)
	if okf1 && okf2 {
		st.Dolazi48 = math.Round((f1+f2)*10) / 10
		st.ImaDolazi48 = true
	}
	return st
}

// razinaKiseStanja računa razinu kiše iz zbroja poznatih dana (za 72 h
// unatrag i za 48 h unaprijed, uvijek uz današnji dan), gdje dan koji
// nedostaje vrijedi kao 0: poznati dani su donja granica stvarnog zbroja, pa
// već poznata jaka kiša diže upozorenje i kad jedan dan nedostaje.
func razinaKiseStanja(p PragoviKise, st StanjeSliva) (int, string, string) {
	return razinaKise(p, st.Palo24, st.BaremPalo72(), st.Palo24+st.BaremDolazi48())
}

// BaremPalo72 je kiša u zadnja 72 h koja se zna: cijeli zbroj, a kad neki
// dan nedostaje, zbroj ostalih.
func (s StanjeSliva) BaremPalo72() float64 {
	if s.ImaPalo72 {
		return s.Palo72
	}
	return poznatiZbrojDana(s, 0, 2)
}

// BaremDolazi48 je kiša u sljedećih 48 h koja se zna, kao BaremPalo72.
func (s StanjeSliva) BaremDolazi48() float64 {
	if s.ImaDolazi48 {
		return s.Dolazi48
	}
	return poznatiZbrojDana(s, 3, 4)
}

// poznatiZbrojDana zbraja poznate dane u st.Dani[od..do], brojeći dan koji
// nedostaje kao 0, zaokruženo na desetinku milimetra.
func poznatiZbrojDana(st StanjeSliva, od, do int) float64 {
	var z float64
	for i := od; i <= do; i++ {
		if st.ImaDan[i] {
			z += st.Dani[i]
		}
	}
	return math.Round(z*10) / 10
}

// zbrojUnaprijed je kiša idućih dana dana na desetinku milimetra; nema je
// kad niz nema svih tih dana
func zbrojUnaprijed(n DnevniNiz, dana int) (float64, bool) {
	var zbroj float64
	for d := int64(1); d <= int64(dana); d++ {
		v, ok := n[d]
		if !ok {
			return 0, false
		}
		zbroj += v
	}
	return math.Round(zbroj*10) / 10, true
}

// naDesetinku je kiša dana k niza na desetinku milimetra i ima li je niz
func naDesetinku(n DnevniNiz, k int64) (float64, bool) {
	v, ok := n[k]
	return math.Round(v*10) / 10, ok
}

// razinaKise vraća najvišu razinu čiji je prag prijeđen (0 kad nijedan nije),
// zašto i koliko je takva kiša rijetka. Prvo se gleda 24 sata, pa 72 sata
// palo, pa palo s onim što dolazi.
func razinaKise(p PragoviKise, palo24, palo72, ukupno float64) (int, string, string) {
	for i := len(RazineKise) - 1; i >= 0; i-- {
		var zasto string
		switch {
		case prijeden(palo24, p.Dan1[i]):
			zasto = "palo u zadnja 24 sata"
		case prijeden(palo72, p.Dan3[i]):
			zasto = "palo u zadnja 72 sata"
		case prijeden(ukupno, p.Dan3[i]):
			zasto = "palo i očekuje se u 72 sata"
		default:
			continue
		}
		return i + 1, zasto, ucestalostKise(RazineKise[i])
	}
	return 0, "", ""
}

// Dolazi72 je kiša sljedeća 72 sata (Dolazi48 i Poslije48) i razina koju bi
// ta kiša dala pragovima triju dana. Bez sva tri dana prognoze razine nema.
//
// Boja međusliva gleda kišu do 48 sati unaprijed, a kartica posebnim retkom
// kaže kad bi 72 sata dala višu razinu (Odluke (22. 12. 2026.)): dežurni
// tako vidi kišu dan ranije, a boja ne skače svaki dan s prognozom za treći
// dan, koja se jako mijenja.
func Dolazi72(st StanjeSliva) (int, float64) {
	if !st.ImaDan[3] || !st.ImaDan[4] || !st.ImaPoslije48 {
		return 0, 0
	}
	mm := math.Round((st.Dolazi48+st.Poslije48)*10) / 10
	for i := len(RazineKise) - 1; i >= 0; i-- {
		if prijeden(mm, st.Pragovi.Dan3[i]) {
			return i + 1, mm
		}
	}
	return 0, mm
}

// pragoviRijecima su pragovi razina u rečenici retka za 72 sata, istim
// riječima kao ključ i crtice kartice Jače oborine
var pragoviRijecima = [3]string{"tri puta godišnje", "jednom godišnje", "jednom u pet godina"}

// NapomenaDolazi72 je redak kartice Jače oborine kad bi kiša sljedeća 72
// sata dala višu razinu od boje međusliva: „U sljedeća 72 h dolazi 70 mm,
// više nego što ondje prosječno padne tri puta godišnje.” Inače je prazna. Boja je razina sa zadržavanjem, kakva
// stoji na kartici.
func NapomenaDolazi72(st StanjeSliva) string {
	r, mm := Dolazi72(st)
	if r <= st.Razina {
		return ""
	}
	return fmt.Sprintf("U sljedeća 72 h dolazi %.0f mm, više nego što ondje prosječno padne %s.", mm, pragoviRijecima[r-1])
}

// prijeden kaže je li kiša dosegla prag. Prag od 0 mm znači da praga nema
// (Odluke (13. 10. 2026.)): ispadne u suhom ili nepotpunom nizu, npr. prag
// triju dana kad niz nema nijedna tri uzastopna dana, a dizao bi razinu i
// kad nije palo ništa.
func prijeden(kisa, prag float64) bool {
	return prag > 0 && kisa >= prag
}

// PocetakUcestalosti je početak rečenice o učestalosti kiše; kratki natpisi
// ga odrežu i ostave samo „jednom godišnje”.
const PocetakUcestalosti = "ovoliko kiše padne prosječno "

// ucestalostKise kaže riječima koliko je kiša rijetka
func ucestalostKise(puta float64) string {
	switch {
	case puta >= 2:
		return PocetakUcestalosti + map[bool]string{true: "tri", false: "dva"}[puta >= 3] + " puta godišnje"
	case puta >= 1:
		return PocetakUcestalosti + "jednom godišnje"
	default:
		return PocetakUcestalosti + "jednom u " + map[bool]string{true: "pet", false: "nekoliko"}[math.Abs(1/puta-5) < 0.5] + " godina"
	}
}
