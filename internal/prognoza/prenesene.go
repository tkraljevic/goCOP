package prognoza

// Prenesena prognoza srpskih letvi. Bezdan, Apatin, Bogojevo i Bačka Palanka
// stoje nasuprot ili između naših letvi, pa im prognozu ne treba učiti
// lancem — za Apatin i Bačku Palanku satne povijesti ni nema — nego se prenosi
// s naše prognoze pravcem izmjerenim na dnevnim vrijednostima:
//
//	Bezdan   ← Batina             (740 m, druga obala; ±4 cm)
//	Apatin   ← Batina i Aljmaš    (između njih; ±7 cm)
//	Bogojevo ← Aljmaš i Dalj      (između njih; ±5 cm)
//	B. Palanka ← Ilok             (nasuprot)
//
// Odnos je manji od pogreške same prognoze, pa je prenesena prognoza gotovo
// jednako dobra kao naša na izvornim letvama — i može se mjeriti prema
// prognozi srpske službe za isti termin.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gocop/internal/arhiva"
)

// PreneseneLetve su letve s prenesenom prognozom i letve s kojih se prenosi.
var PreneseneLetve = []struct {
	Letva  string
	Izvori []string
}{
	{"bezdan", []string{"batina"}},
	{"apatin", []string{"batina", "aljmas"}},
	{"bogojevo", []string{"aljmas", "dalj"}},
	{"backa-palanka", []string{"ilok"}},
}

// PrijenosGodina je koliko godina dnevnih vrijednosti ulazi u odnos: korito se
// mijenja, pa stari odnos ne vrijedi zauvijek.
const PrijenosGodina = 10

// PrijenosNajmanjeDana je koliko zajedničkih dana odnos traži. Letva bez
// vlastitog niza u arhivi uči se iz evidencije očitanja, koja je kratka.
const PrijenosNajmanjeDana = 7

// PrijenosNagibDana je koliko dana treba da se uči i nagib: kraći niz pokriva
// samo trenutnu vodu (Bačka Palanka je prije niza RHMZ-a imala 11 dana male
// vode), pa bi nagib naučen na njemu pri velikoj vodi odlutao. Tada se uči samo pomak, uz nagib 1 — za
// letvu nasuprot našoj to je i fizikalno točno.
const PrijenosNagibDana = 180

// PrijenosIzEvidencijeDana je koliko dana operativnih očitanja dopunjuje arhivu
// (arhiva kasni za živim očitanjima nekoliko tjedana).
const PrijenosIzEvidencijeDana = 90

// SatiProslogDana je koliko sati nakon sita treba prošlom danu iz
// evidencije da dobije srednjak; s manje sati srednjak nosi doba dana, a ne
// vodu. Današnji dan smije s dva sata, ali ne ulazi u učenje odnosa.
const SatiProslogDana = 20

// Prijenos je naučen odnos letve prema izvorima: Koef[0] je odsječak, a
// Koef[i] nagib po Izvori[i-1].
type Prijenos struct {
	Letva  string
	Izvori []string
	Koef   []float64
	Rasap  float64 // standardno odstupanje ostatka, cm
	Dana   int
	Od     string // prvi dan u odnosu
}

// U računa vrijednost letve iz vrijednosti izvora.
func (p Prijenos) U(izvori []float64) float64 {
	v := p.Koef[0]
	for i, x := range izvori {
		v += p.Koef[i+1] * x
	}
	return v
}

// sirina je pola širine raspona prenesene vrijednosti: polovine raspona
// izvora kroz nagibe odnosa i rasap odnosa za udio UdioURasponu.
func (p Prijenos) sirina(polovine []float64) float64 {
	z := math.Sqrt2 * math.Erfinv(UdioURasponu)
	s := 0.0
	for i, h := range polovine {
		s += math.Abs(p.Koef[i+1]) * h
	}
	return math.Sqrt(s*s + z*z*p.Rasap*p.Rasap)
}

// Opis je rečenica za karticu: odakle se prenosi i koliko odnos drži.
func (p Prijenos) Opis(imena map[string]string) string {
	var iz []string
	for _, l := range p.Izvori {
		if ime, ima := imena[l]; ima {
			l = ime
		}
		iz = append(iz, l)
	}
	return fmt.Sprintf("prognoza prenesena s naše (%s), odnos ±%.0f cm na %d dana", strings.Join(iz, " i "), p.Rasap, p.Dana)
}

// dnevneVrijednosti čita dnevne vodostaje letve: arhivu (izmjereno, bez
// preračuna) zadnjih PrijenosGodina godina, dopunjenu srednjacima operativnih
// očitanja zadnjih PrijenosIzEvidencijeDana dana (dnevneIzEvidencije).
func (o *Osvjezivac) dnevneVrijednosti(ctx context.Context, letva string, sada time.Time) map[string]float64 {
	out := dnevneIzArhive(ctx, o.Arhiva, letva, sada)
	for d, v := range o.dnevneIzEvidencije(ctx, letva, sada) {
		if _, ima := out[d]; !ima {
			out[d] = v
		}
	}
	return out
}

// dnevneIzArhive su dnevne vrijednosti spoja letve zadnjih PrijenosGodina
// godina, bez preračuna.
func dnevneIzArhive(ctx context.Context, arhiva *sql.DB, letva string, sada time.Time) map[string]float64 {
	out := map[string]float64{}
	if arhiva == nil {
		return out
	}
	od := sada.AddDate(-PrijenosGodina, 0, 0).Unix()
	rows, err := arhiva.QueryContext(ctx, `SELECT date(vrijeme, 'unixepoch'), vrijednost FROM spoj
		WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'dnevni' AND izvor NOT LIKE 'preracun-%'
		AND vrijeme >= ?`, letva, od)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		var v float64
		if rows.Scan(&d, &v) == nil {
			out[d] = v
		}
	}
	if rows.Err() != nil {
		return map[string]float64{}
	}
	return out
}

// dnevneIzEvidencije su srednjaci dana (UTC) iz operativnih očitanja letve
// zadnjih PrijenosIzEvidencijeDana dana, po satima kakve uzima satni lanac
// (ucitajSirovo): bez lažnih skokova i bez sati kvara mjernog uređaja. Ne
// ulaze ni sati koje arhiva drži u nizu kvarova (nalaz pregleda #1117):
// kvar uređaja odnosi dojavu, a ne ručno očitanje, i obrnuto. Kad se oni iz
// arhive ne daju pročitati, evidencija ne dopunjuje ništa.
// Bez arhive nema ni sati kvara u njoj, pa dani ulaze (čvor smije raditi
// bez arhive, nalaz ponovnog pregleda #1117). Prošli dan
// treba barem SatiProslogDana sati, a današnji dva. Kvarovi i skokovi
// pročitani ovdje ne idu u napomene izdanja (bezBiljezenja): za danas ih
// ondje već bilježi lanac.
func (o *Osvjezivac) dnevneIzEvidencije(ctx context.Context, letva string, sada time.Time) map[string]float64 {
	if o.Ocitanja == nil {
		return nil
	}
	od := sada.AddDate(0, 0, -PrijenosIzEvidencijeDana).UTC().Truncate(24 * time.Hour)
	kvar, err := satiKvaraUArhivi(ctx, o.Arhiva, o.ArhivaPut, letva, od)
	o.javiArhivu(err)
	if err != nil {
		return nil
	}
	sati, _ := o.ucitajSirovo(bezBiljezenja{ctx}, letva, od) // kad čitanje stane, vrijedi pročitano; prije se dan tada samo preskočio
	zbroj, broj := map[string]float64{}, map[string]int{}
	for sat, s := range sati {
		if s.cm.Valid && !kvar[satKvara{sat, s.rucno}] {
			d := time.Unix(sat*3600, 0).UTC().Format("2006-01-02")
			zbroj[d] += float64(s.cm.Int64)
			broj[d]++
		}
	}
	return srednjaciDana(zbroj, broj, sada.UTC().Format("2006-01-02"))
}

// srednjaciDana su srednjaci dana koji imaju dosta sati: prošli dan barem
// SatiProslogDana, a današnji barem dva.
func srednjaciDana(zbroj map[string]float64, broj map[string]int, danas string) map[string]float64 {
	out := map[string]float64{}
	for d, n := range broj {
		if n >= SatiProslogDana || (d == danas && n >= 2) {
			out[d] = zbroj[d] / float64(n)
		}
	}
	return out
}

// satKvara je puni sat od epohe, kao u satnom lancu, i je li u njemu u kvaru
// ručno očitanje ili dojava uređaja.
type satKvara struct {
	sat   int64
	rucno bool
}

// rucniKvar javlja je li niz kvarova izdvojen iz ručnih očitanja.
func rucniKvar(izvor string) bool {
	return arhiva.RucniIzvor(strings.TrimSuffix(izvor, arhiva.Kvarni("")))
}

// satiKvaraUArhivi su sati od od nadalje u kojima arhiva drži koji vodostaj
// letve odvojen u niz kvarova.
// Bez arhive ih nema: kad je nema u postavkama ili njezine datoteke nema
// (arhivaNema), mapa je prazna. Svaka druga greška, i datoteka koja postoji
// a ne da se otvoriti, vraća se: tada se kvarovi ne znaju.
func satiKvaraUArhivi(ctx context.Context, arhiva *sql.DB, put, letva string, od time.Time) (map[satKvara]bool, error) {
	out := map[satKvara]bool{}
	if arhiva == nil || arhivaNema(put) {
		return out, nil
	}
	rows, err := arhiva.QueryContext(ctx, `SELECT o.vrijeme, n.izvor FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor LIKE '%-kvar' AND n.velicina = 'vodostaj' AND o.vrijeme >= ?`, letva, od.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kad int64
		var izvor string
		if err := rows.Scan(&kad, &izvor); err != nil {
			return nil, err
		}
		s := satKvara{satOcitanja(kad), rucniKvar(izvor)}
		out[s] = true
		if kad-s.sat*3600 == -1800 {
			s.sat-- // pola sata ide i satu prije, kao u lancu
			out[s] = true
		}
	}
	return out, rows.Err()
}

// bezBiljezenja je kontekst u kojem se kvarovi mjernog uređaja i lažni
// skokovi izbacuju, ali ne bilježe za napomene izdanja.
type bezBiljezenja struct{ context.Context }

func (c bezBiljezenja) Value(k any) any {
	switch k.(type) {
	case kljucKvarova, kljucSkokova:
		return nil
	}
	return c.Context.Value(k)
}

// NamjestiPrijenos uči odnos letve prema izvorima najmanjim kvadratima na
// danima kad su sve mjerene. Današnji dan ne ulazi: još nije gotov, a
// srednjak mu nosi samo sate do sada.
func (o *Osvjezivac) NamjestiPrijenos(ctx context.Context, letva string, izvori []string, sada time.Time) (Prijenos, error) {
	cilj := o.dnevneVrijednosti(ctx, letva, sada)
	delete(cilj, sada.UTC().Format("2006-01-02")) // današnji dan još nije gotov
	iz := make([]map[string]float64, len(izvori))
	for i, l := range izvori {
		iz[i] = o.dnevneVrijednosti(ctx, l, sada)
	}
	dani := zajednickiDani(cilj, iz)
	switch {
	case len(dani) < PrijenosNajmanjeDana:
		return Prijenos{}, fmt.Errorf("%s: premalo zajedničkih dana s %s (%d)", letva, strings.Join(izvori, ", "), len(dani))
	case len(dani) >= PrijenosNagibDana:
		return pravacPrijenosa(letva, izvori, cilj, iz, dani)
	case len(izvori) != 1:
		return Prijenos{}, fmt.Errorf("%s: za dva izvora treba barem %d dana (%d)", letva, PrijenosNagibDana, len(dani))
	}
	return pomakPrijenosa(letva, izvori, cilj, iz, dani), nil
}

// zajednickiDani su dani letve koje imaju i svi izvori, redom.
func zajednickiDani(cilj map[string]float64, iz []map[string]float64) []string {
	var dani []string
	for d := range cilj {
		if uSvima(d, iz) {
			dani = append(dani, d)
		}
	}
	sort.Strings(dani)
	return dani
}

// uSvima javlja imaju li svi izvori dan d.
func uSvima(d string, iz []map[string]float64) bool {
	for _, m := range iz {
		if _, ima := m[d]; !ima {
			return false
		}
	}
	return true
}

// pomakPrijenosa je odnos prema jednom izvoru na kratkom nizu: nagib 1 i
// srednja razlika. Kratak niz ne smije obećati više od 2 cm.
func pomakPrijenosa(letva string, izvori []string, cilj map[string]float64, iz []map[string]float64, dani []string) Prijenos {
	var zbroj float64
	for _, d := range dani {
		zbroj += cilj[d] - iz[0][d]
	}
	p := Prijenos{Letva: letva, Izvori: izvori, Koef: []float64{zbroj / float64(len(dani)), 1}, Dana: len(dani), Od: dani[0]}
	p.Rasap = math.Max(rasapPrijenosa(p, cilj, iz, dani), 2)
	return p
}

// pravacPrijenosa je odnos najmanjim kvadratima: slobodni član i nagib po
// svakom izvoru.
func pravacPrijenosa(letva string, izvori []string, cilj map[string]float64, iz []map[string]float64, dani []string) (Prijenos, error) {
	koef, err := rijesi(normalneJednadzbe(cilj, iz, dani))
	if err != nil {
		return Prijenos{}, fmt.Errorf("%s: %w", letva, err)
	}
	p := Prijenos{Letva: letva, Izvori: izvori, Koef: koef, Dana: len(dani), Od: dani[0]}
	p.Rasap = rasapPrijenosa(p, cilj, iz, dani)
	return p, nil
}

// normalneJednadzbe su (XᵀX) b = Xᵀy za pravac kroz zajedničke dane.
func normalneJednadzbe(cilj map[string]float64, iz []map[string]float64, dani []string) ([][]float64, []float64) {
	n := len(iz) + 1
	a := make([][]float64, n)
	for i := range a {
		a[i] = make([]float64, n)
	}
	b := make([]float64, n)
	red := make([]float64, n)
	for _, d := range dani {
		red[0] = 1
		for i, m := range iz {
			red[i+1] = m[d]
		}
		for i := range n {
			for j := range n {
				a[i][j] += red[i] * red[j]
			}
			b[i] += red[i] * cilj[d]
		}
	}
	return a, b
}

// rasapPrijenosa je standardno odstupanje letve od odnosa na danima.
func rasapPrijenosa(p Prijenos, cilj map[string]float64, iz []map[string]float64, dani []string) float64 {
	var ss float64
	vr := make([]float64, len(iz))
	for _, d := range dani {
		for i, m := range iz {
			vr[i] = m[d]
		}
		e := cilj[d] - p.U(vr)
		ss += e * e
	}
	return math.Sqrt(ss / float64(len(dani)))
}

// rijesi rješava mali linearni sustav Gaussovom eliminacijom.
func rijesi(a [][]float64, b []float64) ([]float64, error) {
	n := len(b)
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		if math.Abs(a[p][c]) < 1e-9 {
			return nil, fmt.Errorf("izvori su linearno ovisni")
		}
		a[c], a[p] = a[p], a[c]
		b[c], b[p] = b[p], b[c]
		for r := 0; r < n; r++ {
			if r == c {
				continue
			}
			f := a[r][c] / a[c][c]
			for k := c; k < n; k++ {
				a[r][k] -= f * a[c][k]
			}
			b[r] -= f * b[c]
		}
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = b[i] / a[i][i]
	}
	return out, nil
}

// prijenosi drži naučene odnose do kraja zagrebačkog dana, kao dnevni
// modeli. Letva čiji se odnos nije dao naučiti (npr. arhiva je bila zauzeta)
// pokušava se opet idući sat; dosad je ostajala bez prognoze do ponoći po
// UTC-u.
var prijenosi struct {
	sync.Mutex
	dan    string              // zagrebački dan učenja
	sat    int64               // sat zadnjeg učenja: neuspjelo se ponavlja tek idući sat
	odnosi map[string]Prijenos // naučeni; letve kojih nema nisu se dale naučiti
	// javljeno je, po letvi, dan i greška koja je zadnja otišla u dnevnik:
	// ista greška ide jednom na dan, iako se učenje ponavlja svaki sat.
	javljeno map[string]string
}

// sadaPrijenosa je sat po kojem se zna dan i sat učenja odnosa; testovi ga
// pomiču. Odvojen je od sadaUcenja, koji broji traženja dnevnih modela.
var sadaPrijenosa = time.Now

func (o *Osvjezivac) prijenosiZaDanas(ctx context.Context) map[string]Prijenos {
	prijenosi.Lock()
	defer prijenosi.Unlock()
	sada := sadaPrijenosa()
	dan, sat := danUcenja(sada), sada.Unix()/3600
	if prijenosi.dan != dan {
		prijenosi.dan, prijenosi.odnosi = dan, nil
	} else if prijenosi.sat == sat {
		return prijenosi.odnosi
	}
	prijenosi.sat = sat
	// Mapa je nova, jer staru još čita tko ju je dobio prošli put.
	odnosi := map[string]Prijenos{}
	for _, pl := range PreneseneLetve {
		nauciPrijenos(ctx, o, odnosi, dan, sada, pl.Letva, pl.Izvori)
	}
	for _, u := range UnatragLetve {
		nauciPrijenos(ctx, o, odnosi, dan, sada, u.Letva, []string{u.Izvor})
	}
	prijenosi.odnosi = odnosi
	return odnosi
}

// nauciPrijenos stavlja u odnosi odnos letve naučen danas, ili ga uči sada.
// Zove se pod bravom prijenosi.
func nauciPrijenos(ctx context.Context, o *Osvjezivac, odnosi map[string]Prijenos, dan string, sada time.Time, letva string, izvori []string) {
	if p, ima := prijenosi.odnosi[letva]; ima {
		odnosi[letva] = p
		return
	}
	p, err := o.NamjestiPrijenos(ctx, letva, izvori, sada)
	if err != nil {
		javiPrijenos(dan, letva, err)
		return
	}
	odnosi[letva] = p
}

// javiPrijenos zapisuje u dnevnik zašto se odnos letve nije dao naučiti, istu
// grešku jednom na dan. Zove se pod bravom prijenosi.
func javiPrijenos(dan, letva string, err error) {
	z := dan + " " + err.Error()
	if prijenosi.javljeno[letva] == z {
		return
	}
	if prijenosi.javljeno == nil {
		prijenosi.javljeno = map[string]string{}
	}
	prijenosi.javljeno[letva] = z
	log.Printf("prenesena prognoza: %v; pokušava se opet idući sat", err)
}

// PrijenosiZaDanas vraća naučene odnose, za opis na stranici.
func PrijenosiZaDanas() map[string]Prijenos {
	prijenosi.Lock()
	defer prijenosi.Unlock()
	out := map[string]Prijenos{}
	for k, v := range prijenosi.odnosi {
		out[k] = v
	}
	return out
}

// PomakPrijenosaNajvise je koliko rasapa odnosa smije iznositi pomak na
// startu: veće odstupanje mjerenja od odnosa je vjerojatnije kvar nego voda.
const PomakPrijenosaNajvise = 4.0

// prenesene računa prenesenu prognozu srpskih letvi iz izdane prognoze
// njihovih izvora: satne vrijednosti lanca i dnevne vrijednosti dnevnog
// modela. Prognoza kreće od stvarnog očitanja letve: odstupanje mjerenja od
// odnosa u satu izdanja drži se kroz cijelu prognozu.
func (o *Osvjezivac) prenesene(ctx context.Context, ishod *Ishod, od time.Time) ([]Izdana, []DnevnaIzdana, map[string]Izbor) {
	sada := ishod.Sada
	odnosi := o.prijenosiZaDanas(ctx)
	satne := map[string]map[int64]Izdana{}
	for _, i := range ishod.Izdane {
		if i.Velicina != "vodostaj" || i.Ciljni <= sada {
			continue
		}
		if satne[i.Letva] == nil {
			satne[i.Letva] = map[int64]Izdana{}
		}
		satne[i.Letva][i.Ciljni] = i
	}
	dnevne := map[string]map[int]DnevnaIzdana{}
	for _, d := range ishod.Dnevne {
		if dnevne[d.Letva] == nil {
			dnevne[d.Letva] = map[int]DnevnaIzdana{}
		}
		dnevne[d.Letva][d.Dan] = d
	}
	mjereno := func(letva string) (float64, bool) { return o.mjerenoDo(ctx, letva, sada, od, true) }
	var izdane []Izdana
	var dnevneOut []DnevnaIzdana
	izbor := map[string]Izbor{}
	for _, pl := range PreneseneLetve {
		p, ima := odnosi[pl.Letva]
		if !ima {
			continue
		}
		// Pomak na startu: stvarno očitanje letve prema odnosu iz izvora.
		pomak := 0.0
		vt, imaT := mjereno(pl.Letva)
		izv := make([]float64, len(pl.Izvori))
		sviMjereni := imaT
		for i, l := range pl.Izvori {
			v, ok := mjereno(l)
			izv[i], sviMjereni = v, sviMjereni && ok
		}
		if sviMjereni {
			if d := vt - p.U(izv); math.Abs(d) <= PomakPrijenosaNajvise*p.Rasap {
				pomak = d
			}
		}
		if imaT {
			izdane = append(izdane, Izdana{Letva: pl.Letva, Velicina: "vodostaj", Izdano: sada, Ciljni: sada,
				Vrijednost: vt, Dolje: vt, Gore: vt, Model: o.Model})
		}
		// Satno: sati u kojima svi izvori imaju prognozu.
		if prvi := satne[pl.Izvori[0]]; prvi != nil {
			for ciljni := range prvi {
				v := make([]float64, len(pl.Izvori))
				h := make([]float64, len(pl.Izvori))
				ok := true
				for i, l := range pl.Izvori {
					x, ima := satne[l][ciljni]
					if !ima {
						ok = false
						break
					}
					v[i], h[i] = x.Vrijednost, x.Raspon()
				}
				if !ok {
					continue
				}
				c := p.U(v) + pomak
				w := p.sirina(h)
				izdane = append(izdane, Izdana{Letva: pl.Letva, Velicina: "vodostaj", Izdano: sada, Ciljni: ciljni,
					Vrijednost: c, Dolje: c - w, Gore: c + w, Model: o.Model})
			}
		}
		// Dnevno: dani u kojima svi izvori imaju dnevnu prognozu.
		if prvi := dnevne[pl.Izvori[0]]; prvi != nil {
			for dan, d0 := range prvi {
				v := make([]float64, len(pl.Izvori))
				h := make([]float64, len(pl.Izvori))
				ok := true
				for i, l := range pl.Izvori {
					x, ima := dnevne[l][dan]
					if !ima {
						ok = false
						break
					}
					v[i], h[i] = x.Vrijednost, x.Raspon()
				}
				if !ok {
					continue
				}
				c := p.U(v) + pomak
				w := p.sirina(h)
				dnevneOut = append(dnevneOut, DnevnaIzdana{Letva: pl.Letva, Izdano: d0.Izdano, Dan: dan, Ciljni: d0.Ciljni,
					Vrijednost: c, Dolje: c - w, Gore: c + w, Model: d0.Model})
			}
		}
		// Inačica 1: zapisuje se samo izbor koji nije glavni račun, a
		// prenesena prognoza to i jest — stranica po njemu piše odakle je.
		izbor["preneseno:"+pl.Letva] = Izbor{Inacica: 1, Opis: fmt.Sprintf("%s|%.1f|%d|%.0f",
			strings.Join(pl.Izvori, ","), p.Rasap, p.Dana, pomak)}
	}
	return izdane, dnevneOut, izbor
}

// arhivaNema javlja da datoteke arhive na stazi put nema: čvor smije
// raditi bez arhive, pa u njoj nema ni sati kvara. Datoteka koja postoji, a
// ne da se otvoriti (prava, zaključan disk, krivi vlasnik nakon
// nadogradnje), nije to: tada se kvarovi ne znaju (nalaz pregleda #1117).
func arhivaNema(put string) bool {
	if put == "" {
		return false
	}
	_, err := os.Stat(put)
	return errors.Is(err, fs.ErrNotExist)
}

// javiArhivu jednom zapiše da se sati kvara ne daju pročitati iz arhive, pa
// evidencija ne dopunjuje dnevne vrijednosti; ponovno tek kad se arhiva
// između opet pročita.
func (o *Osvjezivac) javiArhivu(err error) {
	if err == nil {
		atomic.StoreInt32(&o.arhivaJavljena, 0)
		return
	}
	if atomic.CompareAndSwapInt32(&o.arhivaJavljena, 0, 1) {
		log.Printf("prognoza: sati kvara nisu pročitani iz arhive, pa evidencija ne dopunjuje dnevne vrijednosti: %v", err)
	}
}
