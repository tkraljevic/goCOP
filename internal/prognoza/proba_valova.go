package prognoza

// Proba dnevnog bloka na velikim valovima. Proba po danu mjeri zadnje dvije
// godine arhive, a u njima velikog vala često nema. Ova proba nauči model na
// arhivi do prije petnaest godina i mjeri ga na najvećim valovima poslije,
// sadašnji model i nacrt na istim izdanjima, istom mjerom kojom je u prosincu
// 2026. biran porast uzvodnih letvi: greška vrha, greška svih dana i lažni
// porasti. Letvi koja ima ispravak po uzvodnim letvama on se dodaje kao uživo.

import (
	"database/sql"
	"errors"
	"math"
	"sort"
	"time"
)

// ProbaValova je usporedba sadašnjeg modela i nacrta na velikim valovima.
// Parovi su redom: sada, s nacrtom.
type ProbaValova struct {
	Od     string     `json:"od"` // prvi dan na kojem se mjeri
	Valova int        `json:"valova"`
	Prag   float64    `json:"prag"`  // porast (cm) od kojeg se broji lažni porast
	Vrh    [2]float64 `json:"vrh"`   // prosječna greška vrha vala, 1.–6. dan unaprijed (cm)
	Svi    [2]float64 `json:"svi"`   // prosječna greška svih dana (cm)
	Lazni  [2]int     `json:"lazni"` // izdanja koja su najavila porast koji nije došao
}

// godineValova su koliko godina unatrag proba valova mjeri; kraća arhiva
// pokušava s manje.
var godineValova = []int64{15, 10, 5}

// valovaUProbi je koliko najvećih valova proba gleda.
const valovaUProbi = 12

// pragLaznogPorasta je porast (cm) od kojeg se izdanje broji kao lažni porast,
// isti kao pri mjerenju u prosincu 2026.; ostale letve imaju 30 cm.
var pragLaznogPorasta = map[string]float64{"komarom": 50, "budapest": 50, "batina": 40, "aljmas": 40, "vukovar": 40, "ilok": 40}

func pragPorasta(letva string) float64 {
	if p, ima := pragLaznogPorasta[letva]; ima {
		return p
	}
	return 30
}

// prognozeDana su prognozirane razine 1.–6. dana po danu izdanja.
type prognozeDana map[int64][DnevniDosezi + 1]float64

// probaValova mjeri sadašnji model i nacrt na velikim valovima; nil kad se
// ne da izmjeriti (kratka arhiva, letva bez valova), jer proba po danu
// svejedno vrijedi.
func probaValova(arhiva *sql.DB, tocke []OborinskaTocka, sada, novi DnevniCilj) *ProbaValova {
	nizSada, nizNovi, err := nizoviProbe(arhiva, tocke, sada, novi)
	if err != nil {
		return nil
	}
	satni := uzvodniIzArhive(arhiva, sada.Letva)
	kraj := zadnjiDan(nizSada[sada.Letva]) + 1
	for _, g := range godineValova {
		if p, err := mjeriValove(nizSada, nizNovi, sada, novi, satni, kraj-g*365, kraj); err == nil {
			return p
		}
	}
	return nil
}

// nizoviProbe su dnevni nizovi sadašnjeg modela i nacrta; isti kad nacrt
// ima iste ulaze i slivove.
func nizoviProbe(arhiva *sql.DB, tocke []OborinskaTocka, sada, novi DnevniCilj) (a, b map[string]DnevniNiz, err error) {
	if a, err = DnevniNizoviCilja(arhiva, tocke, sada); err != nil || istiRacun(sada, novi) {
		return a, a, err
	}
	b, err = DnevniNizoviCilja(arhiva, tocke, novi)
	return a, b, err
}

// uzvodniIzArhive su satni nizovi uzvodnih letvi kad letva ima ispravak po
// njima; letva koja se ne da pročitati ostaje bez niza, kao i uživo.
func uzvodniIzArhive(arhiva *sql.DB, letva string) map[string]Niz {
	if _, ima := uzvodniSkupovi[0].koef[letva]; !ima {
		return nil
	}
	satni := map[string]Niz{}
	for _, l := range UzvodneLetve {
		if v, err := NizIzArhive(arhiva, l, "vodostaj"); err == nil {
			satni[l] = NoviNiz(v)
		}
	}
	return satni
}

// mjeriValove nauči oba modela do granice i usporedi ih od granice do kraja.
func mjeriValove(nizSada, nizNovi map[string]DnevniNiz, sada, novi DnevniCilj, satni map[string]Niz, granica, kraj int64) (*ProbaValova, error) {
	ps, err := prognozeOdGranice(nizSada, sada, satni, granica, kraj)
	if err != nil {
		return nil, err
	}
	pn, err := prognozeOdGranice(nizNovi, novi, satni, granica, kraj)
	if err != nil {
		return nil, err
	}
	ps, pn = istaIzdanja(ps, pn)
	cilj := nizSada[sada.Letva]
	valovi := najveciValovi(cilj, granica, kraj, valovaUProbi)
	if len(valovi) == 0 || len(ps) == 0 {
		return nil, errors.New("u arhivi nema valova za probu")
	}
	out := &ProbaValova{Od: time.Unix(granica*86400, 0).UTC().Format(time.DateOnly), Valova: len(valovi), Prag: pragPorasta(sada.Letva)}
	for i, pr := range []prognozeDana{ps, pn} {
		out.Vrh[i] = greskaVrha(pr, valovi)
		out.Svi[i], out.Lazni[i] = greskaSvihDana(pr, cilj, out.Prag)
	}
	return out, nil
}

// prognozeOdGranice nauči model cilja do granice i izda prognozu za svaki dan
// od granice do kraja, s ispravkom po uzvodnim letvama kad on cilju vrijedi.
func prognozeOdGranice(nizovi map[string]DnevniNiz, c DnevniCilj, satni map[string]Niz, granica, kraj int64) (prognozeDana, error) {
	m, err := NamjestiDnevni(nizovi, c, granica)
	if err != nil {
		return nil, err
	}
	ispravak := len(satni) > 0 && uzvodniVrijedi(c)
	out := prognozeDana{}
	for t := granica; t < kraj; t++ {
		if r, ok := izdanjeDana(m, nizovi, satni, ispravak, t); ok {
			out[t] = r
		}
	}
	return out, nil
}

// izdanjeDana su razine koje bi model izdao na dan t, 1.–6. dan unaprijed;
// false kad tog dana nema značajki.
func izdanjeDana(m *DnevniModel, nizovi map[string]DnevniNiz, satni map[string]Niz, ispravak bool, t int64) ([DnevniDosezi + 1]float64, bool) {
	var r [DnevniDosezi + 1]float64
	x, ok := DnevneZnacajke(m.Cilj, nizovi, t)
	if !ok {
		return r, false
	}
	p, _ := m.Prognoziraj(x)
	var pomak [DnevniDosezi + 1]float64
	if ispravak {
		pomak, _ = UzvodniIspravak(m.Cilj.Letva, satni, (t+1)*24+6, x[2])
	}
	for k := 1; k <= DnevniDosezi; k++ {
		r[k] = nizovi[m.Cilj.Letva][t] + p[k] + pomak[k]
	}
	return r, true
}

// uzvodniVrijedi javlja bi li cilju uživo vrijedio ispravak po uzvodnim
// letvama: naučen je na modelu iz programa, pa drugim ulazima ne pripada.
func uzvodniVrijedi(c DnevniCilj) bool {
	_, ima := uzvodniSkupovi[0].koef[c.Letva]
	iz, _ := ciljIzPrograma(c.Letva)
	return ima && istiRacun(c, iz)
}

// istaIzdanja ostavlja samo dane izdanja koje imaju oba modela.
func istaIzdanja(a, b prognozeDana) (prognozeDana, prognozeDana) {
	for t := range a {
		if _, ima := b[t]; !ima {
			delete(a, t)
		}
	}
	for t := range b {
		if _, ima := a[t]; !ima {
			delete(b, t)
		}
	}
	return a, b
}

// val je vrh vala: dan i dnevna razina.
type val struct {
	dan    int64
	razina float64
}

// najveciValovi su najviši vrhovi niza od do kraja, međusobno barem 30 dana
// razmaknuti; vrh je dan viši od svih deset dana prije i poslije.
func najveciValovi(n DnevniNiz, od, kraj int64, koliko int) []val {
	vrhovi := vrhoviNiza(n, od, kraj)
	sort.Slice(vrhovi, func(i, j int) bool { return visiPrije(vrhovi[i], vrhovi[j]) })
	var out []val
	for _, v := range vrhovi {
		if len(out) < koliko && daleko(out, v.dan) {
			out = append(out, v)
		}
	}
	return out
}

// vrhoviNiza su svi vrhovi niza od do kraja.
func vrhoviNiza(n DnevniNiz, od, kraj int64) []val {
	var vrhovi []val
	for d, v := range n {
		if d >= od && d < kraj && jeVrh(n, d, v) {
			vrhovi = append(vrhovi, val{d, v})
		}
	}
	return vrhovi
}

// visiPrije redom slaže vrhove od najvišeg; od jednako visokih prvi je raniji.
func visiPrije(a, b val) bool {
	if a.razina != b.razina {
		return a.razina > b.razina
	}
	return a.dan < b.dan
}

// jeVrh javlja je li dan d viši od svih dana deset dana oko njega; od dva
// jednako visoka vrh je raniji.
func jeVrh(n DnevniNiz, d int64, v float64) bool {
	for j := d - 10; j <= d+10; j++ {
		if w, ima := n[j]; ima && j != d && (w > v || (w == v && j < d)) {
			return false
		}
	}
	return true
}

// daleko javlja je li dan barem 30 dana od svakog već izabranog vala.
func daleko(valovi []val, dan int64) bool {
	for _, v := range valovi {
		if math.Abs(float64(v.dan-dan)) < 30 {
			return false
		}
	}
	return true
}

// greskaVrha je prosječna apsolutna greška prognoze razine vrha iz izdanja
// jedan do šest dana prije njega.
func greskaVrha(pr prognozeDana, valovi []val) float64 {
	var zbroj float64
	var n int
	for _, v := range valovi {
		for k := 1; k <= DnevniDosezi; k++ {
			if r, ima := pr[v.dan-int64(k)]; ima {
				zbroj += math.Abs(r[k] - v.razina)
				n++
			}
		}
	}
	return zbroj / float64(max(n, 1))
}

// greskaSvihDana je prosjek prosječnih apsolutnih grešaka 1.–6. dana i broj
// izdanja koja su najavila porast od barem praga, a voda je narasla manje od
// pola praga.
func greskaSvihDana(pr prognozeDana, cilj DnevniNiz, prag float64) (float64, int) {
	var z zbrojGresaka
	lazni := 0
	for t, r := range pr {
		if z.dodaj(r, cilj, t, prag) {
			lazni++
		}
	}
	return z.prosjek(), lazni
}

// zbrojGresaka zbraja apsolutne greške i broj izmjerenih dana po dosegu.
type zbrojGresaka struct {
	ae [DnevniDosezi + 1]float64
	n  [DnevniDosezi + 1]int
}

// dodaj dodaje izdanje dana t i javlja je li ono lažni porast.
func (z *zbrojGresaka) dodaj(r [DnevniDosezi + 1]float64, cilj DnevniNiz, t int64, prag float64) bool {
	najavljeno, izmjereno, dana := -math.MaxFloat64, -math.MaxFloat64, 0
	for k := 1; k <= DnevniDosezi; k++ {
		najavljeno = math.Max(najavljeno, r[k]-cilj[t])
		if v, ima := cilj[t+int64(k)]; ima {
			z.ae[k] += math.Abs(r[k] - v)
			z.n[k]++
			izmjereno = math.Max(izmjereno, v-cilj[t])
			dana++
		}
	}
	return dana >= 4 && najavljeno >= prag && izmjereno < prag/2
}

// prosjek je prosjek prosječnih grešaka 1.–6. dana.
func (z *zbrojGresaka) prosjek() float64 {
	var svi float64
	for k := 1; k <= DnevniDosezi; k++ {
		svi += z.ae[k] / float64(max(z.n[k], 1))
	}
	return svi / DnevniDosezi
}
