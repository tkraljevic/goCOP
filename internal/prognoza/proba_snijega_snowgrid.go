package prognoza

// Proba postavki snijega uz vodostaj mjeri i sam snijeg: koliko zaliha
// snijega modela na točki prati SNOWGRID (GeoSphere Austria, 1 km) za istu
// točku, dan po dan kroz cijelu arhivu. SNOWGRID je također model, ali drži
// snijeg po visini kako ga naš model ne vidi, pa pokazuje gdje zaliha raste
// previše ili kopni prerano. Mjeri se po visinskom pojasu točaka, jer se
// postavke koje dolaze (temperatura po visini, podpojasi) tiču pojedinih
// pojasa. SNOWGRID pokriva samo Austriju; točka bez njegova niza se ne mjeri.

import (
	"database/sql"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/oborine"
)

// MjeraSnijega kaže kako zaliha modela prati SNOWGRID na točkama jednog
// pojasa. Brojevi su srednjaci po točki.
type MjeraSnijega struct {
	Tocaka int `json:"tocaka"`
	// Odstupanje je srednja apsolutna razlika zalihe modela i SNOWGRID-a,
	// u mm vode; po njemu se ocjenjuje.
	Odstupanje float64 `json:"odstupanje"`
	// R je korelacija zalihe modela i SNOWGRID-a iz dana u dan.
	R float64 `json:"r"`
	// Omjer je srednja zaliha modela prema srednjoj SNOWGRID-ovoj.
	Omjer float64 `json:"omjer"`
	// Kopni je za koliko dana snijeg modela u proljeće nestane prije (−) ili
	// poslije (+) SNOWGRID-ovog; ImaKopni je false kad nijedna zima nema oba.
	Kopni    float64 `json:"kopni"`
	ImaKopni bool    `json:"ima_kopni"`
}

// ProbaSnijegaPojasa je mjera snijega jednog pojasa s primijenjenim
// postavkama i s nacrtom.
type ProbaSnijegaPojasa struct {
	Pojas  string       `json:"pojas"`
	Sada   MjeraSnijega `json:"sada"`
	Nacrt  MjeraSnijega `json:"nacrt"`
	Ocjena StanjeMjere  `json:"ocjena"`
}

// najmanjeDanaSnowgrida je koliko dana SNOWGRID-a točka treba da bi se
// mjerila: jedna godina.
const najmanjeDanaSnowgrida = 365

// kopnjeno je zaliha (mm vode) ispod koje se snijeg smatra nestalim.
const kopnjeno = 5.0

// snijegPremaSnowgridu mjeri zalihu snijega modela prema SNOWGRID-u po
// pojasu, s postavkama sada i nacrt, na istim danima. Pojasi idu redom
// registra; točke bez pojasa skupljaju se pod „bez pojasa”.
func snijegPremaSnowgridu(arhiva *sql.DB, tocke []OborinskaTocka, sada, nacrt PostavkeSnijega) ([]ProbaSnijegaPojasa, error) {
	po := map[string]*mjerePojasa{}
	for _, t := range tocke {
		if err := mjeriTockuSnowgrida(arhiva, t, sada, nacrt, po); err != nil {
			return nil, err
		}
	}
	var out []ProbaSnijegaPojasa
	for _, pojas := range redPojasa(po) {
		if p, ima := po[pojas].proba(pojas); ima {
			out = append(out, p)
		}
	}
	return out, nil
}

// dodajSnijeg doda probi mjeru snijega po pojasu. Kad se ne da izmjeriti,
// proba vodostaja ostaje, a razlog ide u natpise ispod nje.
func (p *ProbaSnijega) dodajSnijeg(arhiva *sql.DB, tocke []OborinskaTocka, sada, nacrt PostavkeSnijega) {
	var err error
	if p.Snijeg, err = snijegPremaSnowgridu(arhiva, tocke, sada, nacrt); err != nil {
		p.Natpisi = append(p.Natpisi, "Snijeg prema SNOWGRID-u nije izmjeren: "+err.Error())
	}
}

// mjerePojasa su mjere točaka jednog pojasa s obje postavke.
type mjerePojasa struct{ sada, nacrt []mjeraTocke }

// proba je mjera pojasa; ima je false kad nijedna točka nije izmjerena.
func (m *mjerePojasa) proba(pojas string) (ProbaSnijegaPojasa, bool) {
	s, n := srednjaMjera(m.sada), srednjaMjera(m.nacrt)
	return ProbaSnijegaPojasa{Pojas: pojas, Sada: s, Nacrt: n, Ocjena: ocijeniSnijeg(s.Odstupanje, n.Odstupanje)}, s.Tocaka > 0
}

// mjeriTockuSnowgrida dodaje mjeru točke njezinu pojasu. Točka bez godine
// SNOWGRID-a se ne mjeri.
func mjeriTockuSnowgrida(arhiva *sql.DB, t OborinskaTocka, sada, nacrt PostavkeSnijega, po map[string]*mjerePojasa) error {
	sg, errS := dnevniNizTocke(arhiva, oborine.LetvaSnijega(t.Code), oborine.VelicinaSnijega, prviDanArhive, zadnjiDanArhive)
	dani, errD := daniTockeIzArhive(arhiva, t.Code, prviDanArhive, zadnjiDanArhive)
	if err := errors.Join(errS, errD); err != nil || len(sg) < najmanjeDanaSnowgrida {
		return err
	}
	pojas := imePojasa(t.Pojas)
	m := po[pojas]
	if m == nil {
		m = &mjerePojasa{}
		po[pojas] = m
	}
	if x, ima := izmjeriTocku(zalihaPoDanu(dani, sg, sada.ZaTocku(t)), sg); ima {
		m.sada = append(m.sada, x)
	}
	if x, ima := izmjeriTocku(zalihaPoDanu(dani, sg, nacrt.ZaTocku(t)), sg); ima {
		m.nacrt = append(m.nacrt, x)
	}
	return nil
}

// PojasiTocaka upiše točkama visinski pojas iz registra. Registar bez
// stupca pojasa ostavlja točke bez njega.
func PojasiTocaka(registar *sql.DB, tocke []OborinskaTocka) error {
	pojas, err := pojasiIzRegistra(registar)
	for i := range tocke {
		tocke[i].Pojas = pojas[tocke[i].Code]
	}
	return err
}

// pojasiIzRegistra je pojas po šifri točke; prazno bez stupca pojasa.
func pojasiIzRegistra(registar *sql.DB) (map[string]string, error) {
	pojas := map[string]string{}
	r, err := registar.Query(`SELECT code, pojas FROM kisomjeri`)
	if err != nil {
		if strings.Contains(err.Error(), "no such column") {
			return pojas, nil
		}
		return pojas, err
	}
	defer r.Close()
	for r.Next() {
		var code, p string
		if err := r.Scan(&code, &p); err != nil {
			return pojas, err
		}
		pojas[code] = p
	}
	return pojas, r.Err()
}

// imePojasa je pojas bez zagrade s granicama, kao na karti
func imePojasa(p string) string {
	ime, _, _ := strings.Cut(strings.TrimSpace(p), " (")
	if ime == "" {
		return "bez pojasa"
	}
	return ime
}

// redPojasa poreda pojase kao u registru (od ravnice prema vrhovima), a
// nepoznate iza njih po abecedi.
func redPojasa[V any](po map[string]V) []string {
	mjesto := map[string]int{}
	for i, p := range models.KisomjerPojasi {
		mjesto[imePojasa(p)] = i
	}
	out := make([]string, 0, len(po))
	for p := range po {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		mi, ii := mjesto[out[i]]
		mj, ij := mjesto[out[j]]
		switch {
		case ii && ij:
			return mi < mj
		case ii != ij:
			return ii
		}
		return out[i] < out[j]
	})
	return out
}

// zalihaPoDanu vodi zalihu snijega točke dan po dan postavkama p, od nule na
// početku svake sezone (1. kolovoza), kao živi rad; uz poravnanje prema
// SNOWGRID-u (sg). Vrijednost dana je zaliha na kraju dana; dan bez podataka
// zalihu ne mijenja.
func zalihaPoDanu(dani map[int64]DanOborine, sg map[int64]float64, p PostavkeSnijega) map[int64]float64 {
	poredani := poredaniDani(dani)
	out := make(map[int64]float64, len(poredani))
	if len(poredani) == 0 {
		return out
	}
	zaliha := 0.0
	for d := poredani[0]; d <= poredani[len(poredani)-1]; d++ {
		if danUSezoni(d) == d {
			zaliha = 0
		}
		if x, ima := dani[d]; ima {
			zaliha, _, _ = p.Korak(p.Poravnaj(zaliha, sg, d), x)
		}
		out[d] = zaliha
	}
	return out
}

// mjeraTocke je mjera jedne točke; kopni je nil kad ga nema.
type mjeraTocke struct {
	odstupanje, r, omjer float64
	kopni                *float64
}

// izmjeriTocku uspoređuje zalihu modela sa SNOWGRID-om na danima koje imaju
// oba; ima je false kad zajedničkih dana nema dovoljno.
func izmjeriTocku(model, sg map[int64]float64) (mjeraTocke, bool) {
	var x, y []float64
	for d, v := range sg {
		if m, ima := model[d]; ima {
			x, y = append(x, m), append(y, v)
		}
	}
	if len(x) < najmanjeDanaSnowgrida {
		return mjeraTocke{}, false
	}
	var zx, zy, zr float64
	for i := range x {
		zx += x[i]
		zy += y[i]
		zr += math.Abs(x[i] - y[i])
	}
	n := float64(len(x))
	m := mjeraTocke{odstupanje: zr / n, r: korelacija(x, y)}
	if zy > 0 {
		m.omjer = zx / zy
	}
	m.kopni = pomakKopnjenja(model, sg)
	return m, true
}

// pomakKopnjenja je srednji pomak kopnjenja u danima preko zima u kojima
// snijeg nestane i u modelu i u SNOWGRID-u: prvi dan od 1. ožujka do
// 31. srpnja sa zalihom ispod kopnjeno. Bez ijedne takve zime nil.
func pomakKopnjenja(model, sg map[int64]float64) *float64 {
	godine := map[int]bool{}
	for d := range sg {
		godine[time.Unix(d*86400, 0).UTC().Year()] = true
	}
	var zbroj float64
	k := 0
	for g := range godine {
		od := time.Date(g, time.March, 1, 0, 0, 0, 0, time.UTC).Unix() / 86400
		do := time.Date(g, time.August, 1, 0, 0, 0, 0, time.UTC).Unix() / 86400
		a, imaA := prviKopni(model, sg, od, do)
		b, imaB := prviKopni(sg, model, od, do)
		if imaA && imaB {
			zbroj += float64(a - b)
			k++
		}
	}
	if k == 0 {
		return nil
	}
	v := zbroj / float64(k)
	return &v
}

// prviKopni je prvi dan od–do (isključivo) koji imaju oba niza, a niz na
// njemu ima zalihu ispod kopnjeno.
func prviKopni(niz, drugi map[int64]float64, od, do int64) (int64, bool) {
	for d := od; d < do; d++ {
		v, ima := niz[d]
		if _, imaDrugi := drugi[d]; ima && imaDrugi && v < kopnjeno {
			return d, true
		}
	}
	return 0, false
}

// srednjaMjera je srednjak mjera točaka jednog pojasa.
func srednjaMjera(t []mjeraTocke) MjeraSnijega {
	if len(t) == 0 {
		return MjeraSnijega{}
	}
	out := MjeraSnijega{Tocaka: len(t)}
	kopni := 0
	for _, m := range t {
		out.Odstupanje += m.odstupanje
		out.R += m.r
		out.Omjer += m.omjer
		if m.kopni != nil {
			out.Kopni += *m.kopni
			kopni++
		}
	}
	n := float64(len(t))
	out.Odstupanje /= n
	out.R /= n
	out.Omjer /= n
	if kopni > 0 {
		out.Kopni /= float64(kopni)
		out.ImaKopni = true
	}
	return out
}

// ocijeniSnijeg uspoređuje promašaj (ili odstupanje) nacrta i sadašnjih
// postavki: razlika unutar 2 % sadašnjeg je „kao sada”, a bez sadašnjeg
// nema ocjene. Isto pravilo vrijedi za vodostaj i za snijeg.
func ocijeniSnijeg(sada, nacrt float64) StanjeMjere {
	switch razlika := nacrt - sada; {
	case sada == 0:
		return MjeraNijeProvjereno
	case razlika < -istoKaoSada*sada:
		return SnijegBolje
	case razlika > istoKaoSada*sada:
		return SnijegLosije
	}
	return SnijegIsto
}
