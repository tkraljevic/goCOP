package web

import (
	"context"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Prikaz prognoze po satu (Odluke (22. 10. 2026.)): tablica, uzdužni profil,
// graf u Excelu i graf na stranici letve čitaju isti niz, pa pokazuju isto. U
// satima stupaca tablice niz je točno ono što stupac pokazuje. Između dvaju
// stupaca dana koje daju različiti modeli — jedan satni lanac, drugi dnevni
// model ili susjedi — crta postupno prelazi s jednoga na drugi, umjesto da
// skoči na kraju satnog lanca.

// SatiPrikaza je dokle niz ide: do kraja šestog dana dnevnog modela.
const SatiPrikaza = prognoza.DnevniDosezi * 24

// izvorDana kaže koji model daje vrijednost stupca dana.
type izvorDana int

const (
	bezIzvora izvorDana = iota
	izSatnog
	izDnevnog
	izSusjeda
)

// izvorStupca je pravilo stupca dana k (0 je prvi dan): dnevni model od dana
// odDana gdje ga ima, inače satni lanac dokle seže, a iza njega dnevni model.
func izvorStupca(k, odDana int, imaSatni, imaDnevni bool) izvorDana {
	switch {
	case imaDnevni && odDana > 0 && k+1 >= odDana:
		return izDnevnog
	case imaSatni:
		return izSatnog
	case imaDnevni:
		return izDnevnog
	}
	return bezIzvora
}

// tockaPrikaza je vrijednost niza u jednom satu. Dnevni je udio dnevnog
// modela u njoj (0 satni lanac, 1 dnevni model), a Susjedi udio vrijednosti
// iz susjeda; između stupaca s različitim modelom udio raste postupno.
type tockaPrikaza struct {
	PregledVrijednost
	Ima     bool
	Dnevni  float64
	Susjedi float64
}

// nizPrikaza je niz jedne letve po satu od izdanja (indeks je sat, 0 je sat
// izdanja i ostaje prazan) u vodostaju i protoku.
type nizPrikaza struct {
	Cm, Q   []tockaPrikaza
	Ugodjen bool // satni lanac i dnevni model zajedno (prognoza.UgadjanjeLetve, prognoza.UgadjanjeCvorova)
	// OdSada: letva nema satnog lanca, pa dnevni model u nizu kreće od
	// izmjerenog u satu izdanja (dnevniOdSada); prvi dan tablice uzima se
	// iz niza, da pokazuje isto što i graf
	OdSada bool
}

// izvorSata daje vrijednost jednog modela u satu h od izdanja. drzi kaže da je
// to zadnja vrijednost satnog lanca zadržana iza njegova kraja: smije ući samo
// u prijelaz prema drugom modelu, sama se ne crta.
type izvorSata func(h int) (v tockaPrikaza, ok, drzi bool)

// satniIzvor je satni lanac; iza zadnjeg sata drži zadnju vrijednost.
func satniIzvor(satno map[int64]PregledVrijednost, izdanoH int64) izvorSata {
	kraj := 0
	for t := range satno {
		kraj = max(kraj, int(t-izdanoH))
	}
	return func(h int) (tockaPrikaza, bool, bool) {
		if v, ima := satno[izdanoH+int64(h)]; ima {
			return tockaPrikaza{PregledVrijednost: v, Ima: true}, true, false
		}
		if v, ima := satno[izdanoH+int64(kraj)]; ima && h > kraj {
			return tockaPrikaza{PregledVrijednost: v, Ima: true}, true, true
		}
		return tockaPrikaza{}, false, false
	}
}

// dnevniIzvor je dnevni model, vodostaj ili protok (u je dnevniU ili dnevniQU).
func dnevniIzvor(u func([]prognoza.DnevnaIzdana, int64) (PregledVrijednost, bool),
	dnevne []prognoza.DnevnaIzdana, izdanoH int64) izvorSata {
	return func(h int) (tockaPrikaza, bool, bool) {
		v, ima := u(dnevne, izdanoH+int64(h))
		return tockaPrikaza{PregledVrijednost: v, Ima: ima, Dnevni: 1}, ima, false
	}
}

// spojiStupce slaže niz od 1. do zadnjeg sata. sidra su sati stupaca dana od
// izdanja (sidra[0] = 0), izvori[k] model koji daje stupac k, a izvori[0]
// model od kojeg niz kreće. Između dvaju stupaca s istim modelom ide taj
// model; između različitih udio drugoga raste pravocrtno od 0 do 1, pa je u
// satu stupca niz točno ono što stupac pokazuje. Iza zadnjeg stupca ide
// njegov model.
func spojiStupce(sidra []int, izvori []izvorDana, fje map[izvorDana]izvorSata, doSata int) []tockaPrikaza {
	out := make([]tockaPrikaza, doSata+1)
	bez := func(int) (tockaPrikaza, bool, bool) { return tockaPrikaza{}, false, false }
	fja := func(i izvorDana) izvorSata {
		if f, ima := fje[i]; ima {
			return f
		}
		return bez
	}
	k := 1
	for h := 1; h <= doSata; h++ {
		for k < len(sidra) && h > sidra[k] {
			k++
		}
		if k >= len(sidra) {
			if v, ok, drzi := fja(izvori[len(izvori)-1])(h); ok && !drzi {
				out[h] = v
			}
			continue
		}
		out[h] = prijelaz(h, sidra[k-1], sidra[k], izvori[k-1], izvori[k], fja)
	}
	return out
}

// prijelaz je sat h između stupaca u satima s0 i s1 kojima vrijednost daju
// modeli ia i ib. Kad jedan model u tom satu nema vrijednosti, ide drugi; u
// satu stupca samo model stupca, jer je to broj iz tablice.
func prijelaz(h, s0, s1 int, ia, ib izvorDana, fja func(izvorDana) izvorSata) tockaPrikaza {
	a := uSatu(fja(ia), h)
	if ia == ib {
		return a.prava()
	}
	b := uSatu(fja(ib), h)
	switch {
	case h == s1:
		return b.prava()
	case a.ok && b.ok && !(a.drzi && b.drzi):
		return pomijesaj(a.v, b.v, float64(h-s0)/float64(s1-s0))
	case a.ok && !a.drzi:
		return a.v
	}
	return b.prava()
}

// vrijednostIzvora je ono što je model dao u jednom satu.
type vrijednostIzvora struct {
	v        tockaPrikaza
	ok, drzi bool
}

func uSatu(f izvorSata, h int) vrijednostIzvora {
	v, ok, drzi := f(h)
	return vrijednostIzvora{v: v, ok: ok, drzi: drzi}
}

// prava je vrijednost koja se smije crtati sama: postoji i nije zadržana iza
// kraja satnog lanca.
func (x vrijednostIzvora) prava() tockaPrikaza {
	if x.ok && !x.drzi {
		return x.v
	}
	return tockaPrikaza{}
}

// pomijesaj je udio u od b i 1-u od a, u vrijednosti i rasponu.
func pomijesaj(a, b tockaPrikaza, u float64) tockaPrikaza {
	ip := func(x, y float64) float64 { return x + u*(y-x) }
	return tockaPrikaza{
		PregledVrijednost: PregledVrijednost{Vrijednost: ip(a.Vrijednost, b.Vrijednost),
			Dolje: ip(a.Dolje, b.Dolje), Gore: ip(a.Gore, b.Gore),
			BoljaOdPostojanosti: a.BoljaOdPostojanosti || b.BoljaOdPostojanosti},
		Ima: true, Dnevni: ip(a.Dnevni, b.Dnevni), Susjedi: ip(a.Susjedi, b.Susjedi),
	}
}

// sidraDana su sati stupaca dana od izdanja, sa satom izdanja na početku.
func sidraDana(ciljevi []int64, izdanoH int64) []int {
	sidra := []int{0}
	for _, t := range ciljevi {
		sidra = append(sidra, int(t-izdanoH))
	}
	return sidra
}

// izvoriSDnevnim su modeli stupaca dana letve po pravilu tablice, s modelom od
// kojeg niz kreće na početku: satni lanac gdje ga ima, inače dnevni model.
// Dnevni je model onaj koji ide u niz: na letvi bez satnog lanca ima
// vrijednost već od sata izdanja (dnevniOdSada), pa i stupac prvog jutra
// dobiva broj.
func izvoriSDnevnim(odDana int, l PregledLetve, dnevni izvorSata, ciljevi []int64, izdanoH int64) []izvorDana {
	return izvoriPo(odDana, l.Satno, func(t int64) bool { _, ok, _ := dnevni(int(t - izdanoH)); return ok }, ciljevi)
}

// izvoriPo je isto pravilo za bilo koji dnevni izvor: imaDnevni javlja ima
// li ga u satu t.
func izvoriPo(odDana int, satno map[int64]PregledVrijednost, imaDnevni func(int64) bool, ciljevi []int64) []izvorDana {
	prvi := izDnevnog
	if len(satno) > 0 {
		prvi = izSatnog
	}
	izvori := []izvorDana{prvi}
	for k, t := range ciljevi {
		_, imaSatni := satno[t]
		izvori = append(izvori, izvorStupca(k, odDana, imaSatni, imaDnevni(t)))
	}
	return izvori
}

// SatiPolazista je koliko sati razlika između izmjerenog u satu izdanja i
// dnevnog modela postupno nestaje, na letvi koja nema satnog lanca.
const SatiPolazista = 24

// dnevniOdSada je dnevni model letve bez satnog lanca, pomaknut tako da kreće
// od izmjerenog u satu izdanja. Dnevni model radi s dnevnim srednjacima i ne
// vidi ono što se dogodilo u noći prije izdanja, pa je crta iz izmjerenog
// skakala na njegov dan (Bračevci 23. 11. 2026.: izmjereno 54 cm, dnevni model
// 12 cm). Razlika se smanjuje pravocrtno i nakon SatiPolazista sati niza je
// opet čisti dnevni model. Prije prvog sata u kojem dnevni model ima
// vrijednost (podne prvog dana) uzima se ta prva vrijednost.
func dnevniOdSada(d izvorSata, sada float64, imaSada bool) izvorSata {
	if !imaSada {
		return d
	}
	prvi := -1
	for h := 0; h <= SatiPolazista; h++ {
		if _, ok, _ := d(h); ok {
			prvi = h
			break
		}
	}
	if prvi < 0 {
		return d
	}
	v0, _, _ := d(prvi)
	razlika := sada - v0.Vrijednost
	return func(h int) (tockaPrikaza, bool, bool) {
		if h >= SatiPolazista {
			return d(h)
		}
		v, ok, drzi := d(max(h, prvi))
		if !ok {
			return v, ok, drzi
		}
		u := razlika * (1 - float64(h)/SatiPolazista)
		v.Vrijednost, v.Dolje, v.Gore = v.Vrijednost+u, v.Dolje+u, v.Gore+u
		return v, true, drzi
	}
}

// dnevniLetve su dnevni model letve u vodostaju i protoku; gdje letva nema
// satnog lanca, kreću od izmjerenog u satu izdanja (dnevniOdSada).
func dnevniLetve(l PregledLetve, dnevne []prognoza.DnevnaIzdana, izdanoH int64) (cm, q izvorSata) {
	cm, q = dnevniIzvor(dnevniU, dnevne, izdanoH), dnevniIzvor(dnevniQU, dnevne, izdanoH)
	if len(l.Satno) == 0 {
		sada, ima := l.Sada["vodostaj"]
		cm = dnevniOdSada(cm, sada, ima)
	}
	if len(l.SatnoQ) == 0 {
		sada, ima := l.Sada["protok"]
		q = dnevniOdSada(q, sada, ima)
	}
	return cm, q
}

// prikazLetve je niz letve iz njezinih modela, bez susjeda.
func prikazLetve(odDana int, l PregledLetve, dnevne []prognoza.DnevnaIzdana, ciljevi []int64, izdanoH int64) nizPrikaza {
	dCm, dQ := dnevniLetve(l, dnevne, izdanoH)
	sidra, izvori := sidraDana(ciljevi, izdanoH), izvoriSDnevnim(odDana, l, dCm, ciljevi, izdanoH)
	cm := map[izvorDana]izvorSata{izSatnog: satniIzvor(l.Satno, izdanoH), izDnevnog: dCm}
	q := map[izvorDana]izvorSata{izSatnog: satniIzvor(l.SatnoQ, izdanoH), izDnevnog: dQ}
	return nizPrikaza{Cm: spojiStupce(sidra, izvori, cm, SatiPrikaza), Q: spojiStupce(sidra, izvori, q, SatiPrikaza),
		OdSada: len(l.Satno) == 0}
}

// ugodjeniNiz je niz letve s ugađanjem: u svakom satu dnevni model i satni
// lanac s težinom prognoza.TezinaLanca, a gdje je samo jedan od njih, on.
func ugodjeniNiz(l PregledLetve, dnevne []prognoza.DnevnaIzdana, izdanoH int64) nizPrikaza {
	return nizPrikaza{
		Cm:      ugodi(satniIzvor(l.Satno, izdanoH), dnevniIzvor(dnevniU, dnevne, izdanoH)),
		Q:       ugodi(satniIzvor(l.SatnoQ, izdanoH), dnevniIzvor(dnevniQU, dnevne, izdanoH)),
		Ugodjen: true,
	}
}

func ugodi(satni, dnevni izvorSata) []tockaPrikaza {
	out := make([]tockaPrikaza, SatiPrikaza+1)
	for h := 1; h <= SatiPrikaza; h++ {
		c, d := uSatu(satni, h), uSatu(dnevni, h)
		switch {
		case c.ok && !c.drzi && d.ok:
			out[h] = pomijesaj(c.v, d.v, 1-prognoza.TezinaLanca(h))
		case c.ok && !c.drzi:
			out[h] = c.v
		default:
			out[h] = d.prava()
		}
	}
	return out
}

// ugodjenULancu je niz karike s ugađanjem u samom lancu
// (prognoza.UgadjanjeCvorova): satni lanac je već dnevni model i lanac
// zajedno, pa se ne miješa još jednom, nego mu se samo upiše udio dnevnog
// modela; gdje satnog lanca nema, dnevni model. Kad karika u izdanju nema
// dnevnog modela, lanac je nije ugodio, pa je to čisti satni lanac
// (Budimpešta 5. 12. 2026. stajala je kao „zajedno” bez dnevnog).
func ugodjenULancu(l PregledLetve, dnevne []prognoza.DnevnaIzdana, izdanoH int64) nizPrikaza {
	ugodjen := len(dnevne) > 0
	return nizPrikaza{
		Cm:      izLancaCvora(l.Letva, satniIzvor(l.Satno, izdanoH), dnevniIzvor(dnevniU, dnevne, izdanoH), ugodjen),
		Q:       izLancaCvora(l.Letva, satniIzvor(l.SatnoQ, izdanoH), dnevniIzvor(dnevniQU, dnevne, izdanoH), ugodjen),
		Ugodjen: true,
	}
}

func izLancaCvora(letva string, satni, dnevni izvorSata, ugodjen bool) []tockaPrikaza {
	out := make([]tockaPrikaza, SatiPrikaza+1)
	for h := 1; h <= SatiPrikaza; h++ {
		if c := uSatu(satni, h); c.ok && !c.drzi {
			out[h] = c.v
			if w, _ := prognoza.TezinaCvora(letva, h); ugodjen {
				out[h].Dnevni = 1 - w
			}
			continue
		}
		out[h] = uSatu(dnevni, h).prava()
	}
	return out
}

// celijeIzNiza upisuje iz niza stupce dana koje tablica sama ne zna složiti:
// letvama s ugađanjem oznakom ds gdje su satni lanac i dnevni model zajedno,
// letvama bez satnog lanca dnevni model pomaknut od izmjerenog (dnevniOdSada),
// a vrijednostima iz susjeda oznakom p, s rasponom i protokom iz niza. Gdje
// niz ima samo satni lanac (dnevne u izdanju nema), stupci ostaju kakve ih je
// složila tablica.
func celijeIzNiza(letve []LetvaPrognoze, prikaz map[string]nizPrikaza, ciljevi []int64, izdanoH int64,
	postaje map[string]models.Station) {
	for i := range letve {
		if n, ima := prikaz[letve[i].Kod]; ima {
			celijeLetveIzNiza(&letve[i], n, ciljevi, izdanoH, postaje[letve[i].Kod])
		}
	}
}

func celijeLetveIzNiza(x *LetvaPrognoze, n nizPrikaza, ciljevi []int64, izdanoH int64, st models.Station) {
	for k := 0; k < len(x.Dani) && k < len(ciljevi); k++ {
		h := int(ciljevi[k] - izdanoH)
		if h > SatiPrikaza || !n.Cm[h].Ima {
			continue
		}
		if t := n.Cm[h]; t.Susjedi > 0 || (n.Ugodjen || n.OdSada) && t.Dnevni > 0 {
			upisiIzNiza(&x.Dani[k], t, n.Q[h], st)
		}
	}
}

// upisiIzNiza stavlja u dan vrijednost niza, s oznakom po tome iz čega je.
func upisiIzNiza(c *CelijaDana, cm, q tockaPrikaza, st models.Station) {
	c.Cm, c.CmV, c.Raspon = cmPrognoze(cm.Vrijednost), ptr(cm.Vrijednost, true), rasponUz(cm.Vrijednost, cm.Dolje, cm.Gore)
	c.Q, c.QV, c.QRaspon = "", nil, ""
	if q.Ima {
		c.Q, c.QV, c.QRaspon = brojProtoka(q.Vrijednost), ptr(q.Vrijednost, true), rasponProtoka(q.Vrijednost, q.Dolje, q.Gore)
	}
	c.IzSusjeda = cm.Susjedi > 0
	c.Dnevna, c.Kombinacija = !c.IzSusjeda && cm.Dnevni == 1, !c.IzSusjeda && cm.Dnevni < 1
	c.IzSatne, c.BezDnevne, c.Slabija = false, false, false
	c.Razina, c.Moguce = razinaIMoguca(st, cm.Vrijednost, cm.Gore)
}

// oznakaTocke je oznaka vrijednosti niza: p kad u njoj ima susjeda, inače po
// udjelu dnevnog modela.
func oznakaTocke(t tockaPrikaza) OznakaModela {
	if t.Susjedi > 0 {
		return oznakaSusjeda
	}
	return oznakaUdjela(t.Dnevni)
}

// oznakaUdjela je oznaka vrijednosti po udjelu dnevnog modela u njoj.
func oznakaUdjela(dnevni float64) OznakaModela {
	switch {
	case dnevni <= 0:
		return oznakaSatnog
	case dnevni >= 1:
		return oznakaDnevnog
	}
	return oznakaKombinacije
}

// nizLetve je niz letve iz njezinih modela: uz kombinaciju na letvi s
// ugađanjem oba zajedno, inače po pravilu tablice.
func (u ulazPrikaza) nizLetve(l PregledLetve) nizPrikaza {
	if u.nacin == models.PrognozaKombinacija && prognoza.Ugadja(l.Letva) {
		if _, cvor := prognoza.UgadjanjeCvorova[l.Letva]; cvor {
			return ugodjenULancu(l, u.dnevne[l.Letva], u.izdanoH)
		}
		return ugodjeniNiz(l, u.dnevne[l.Letva], u.izdanoH)
	}
	return prikazLetve(odDanaZa(l.Letva, u.nacin, l), l, u.dnevne[l.Letva], u.ciljevi, u.izdanoH)
}

// ulazPrikaza je sve iz čega se slažu nizovi izdanja.
type ulazPrikaza struct {
	pregled  []PregledLetve
	dnevne   map[string][]prognoza.DnevnaIzdana
	postaje  map[string]models.Station
	ciljevi  []int64
	izdanoH  int64
	nacin    string
	susjedi  bool                           // dani iz susjeda uključeni (Postavke prognoze)
	srednjak map[string]float64             // izmjereni srednjak 24 sata do izdanja, letvama iz susjeda
	krivulje map[string][]models.HQKrivulja // krivulje protoka letvi iz susjeda, za protok uz p
}

// prikazIzdanja slaže niz svake letve izdanja, s danima iz susjeda gdje su
// uključeni, istim pravilom kao tablica.
func prikazIzdanja(u ulazPrikaza) map[string]nizPrikaza {
	out := map[string]nizPrikaza{}
	po := map[string]PregledLetve{}
	for _, l := range u.pregled {
		po[l.Letva] = l
		out[l.Letva] = u.nizLetve(l)
	}
	if !u.susjedi {
		return out
	}
	u.dodajMedjuletve(po, out)
	for _, s := range LetveIzSusjeda {
		l, imaX := po[s.Letva]
		w, imaW := tezinaSusjeda(u.postaje, s)
		if !imaX || !imaW || l.Nepovezana {
			continue
		}
		gore, imaG := u.susjedPrikaza(po, out, s.Uzvodna)
		dolje, imaD := u.susjedPrikaza(po, out, s.Nizvodna)
		if !imaG || !imaD {
			continue
		}
		sada, imaSada := l.Sada["vodostaj"]
		srednjak, imaSrednjak := u.srednjak[s.Letva]
		p := polazisteLetve{srednjak: srednjak, sada: sada, imaSrednjak: imaSrednjak, imaSada: imaSada}
		out[s.Letva] = u.prikazIzSusjeda(l, out[s.Letva], w, p, gore, dolje)
	}
	u.protokIzKrivulja(out)
	return out
}

// susjedPrikaza je niz susjeda s onim što treba za promjenu od polazišta.
type susjedPrikaza struct {
	niz     []tockaPrikaza
	sada    float64
	imaSada bool
	nula    float64
	imaNulu bool
	dnevne  []prognoza.DnevnaIzdana
}

func (u ulazPrikaza) susjedPrikaza(po map[string]PregledLetve, nizovi map[string]nizPrikaza, kod string) (susjedPrikaza, bool) {
	l, ima := po[kod]
	if !ima {
		return susjedPrikaza{}, false
	}
	s := susjedPrikaza{niz: nizovi[kod].Cm, dnevne: u.dnevne[kod]}
	s.sada, s.imaSada = l.polazisteLanca("vodostaj")
	s.nula, s.imaNulu = danNula(s.dnevne)
	return s, true
}

// vrijednostIz je vrijednost letve po jednom susjedu u satu h: polazište letve
// i promjena susjeda od njegova polazišta, oboje vagnuto udjelom dnevnog
// modela u nizu susjeda. U satu stupca udio je 0 ili 1, pa je to isto što
// tablica računa za dan (dopuniLetvu).
func (s susjedPrikaza) vrijednostIz(h int, izdanoH int64, p polazisteLetve) (float64, bool) {
	if h >= len(s.niz) || !s.niz[h].Ima {
		return 0, false
	}
	if _, ima := dnevniU(s.dnevne, izdanoH+int64(h)); !ima {
		return 0, false
	}
	d := s.niz[h].Dnevni
	var polaziste, nas float64
	if d < 1 {
		pl, imaP := p.za(false)
		if !s.imaSada || !imaP {
			return 0, false
		}
		polaziste, nas = (1-d)*s.sada, (1-d)*pl
	}
	if d > 0 {
		pl, imaP := p.za(true)
		if !s.imaNulu || !imaP {
			return 0, false
		}
		polaziste, nas = polaziste+d*s.nula, nas+d*pl
	}
	return nas + s.niz[h].Vrijednost - polaziste, true
}

// prikazIzSusjeda je niz letve kojoj od DanIzSusjeda dane daju susjedi: stupac
// koji tablica računa iz susjeda i ovdje dolazi iz njih, a između stupaca ide
// postupni prijelaz. Vrijednost iz susjeda nema raspona ni protoka.
func (u ulazPrikaza) prikazIzSusjeda(l PregledLetve, vlastiti nizPrikaza, w float64, p polazisteLetve,
	gore, dolje susjedPrikaza) nizPrikaza {
	susjedi := func(h int) (tockaPrikaza, bool, bool) {
		vg, okG := gore.vrijednostIz(h, u.izdanoH, p)
		vd, okD := dolje.vrijednostIz(h, u.izdanoH, p)
		if !okG || !okD {
			return tockaPrikaza{}, false, false
		}
		// Raspon je raspon susjeda, utegnut po kilometru kao i vrijednost;
		// procijenjen je, a ne izmjeren za ovaj račun.
		g, d := gore.niz[h], dolje.niz[h]
		v := w*vg + (1-w)*vd
		dl := w*(g.Dolje-g.Vrijednost) + (1-w)*(d.Dolje-d.Vrijednost)
		gr := w*(g.Gore-g.Vrijednost) + (1-w)*(d.Gore-d.Vrijednost)
		return tockaPrikaza{PregledVrijednost: PregledVrijednost{Vrijednost: v, Dolje: v + dl, Gore: v + gr}, Ima: true, Susjedi: 1}, true, false
	}
	sidra := sidraDana(u.ciljevi, u.izdanoH)
	dCm, dQ := dnevniLetve(l, u.dnevne[l.Letva], u.izdanoH)
	izvori := izvoriSDnevnim(odDanaZa(l.Letva, u.nacin, l), l, dCm, u.ciljevi, u.izdanoH)
	for k := DanIzSusjeda; k < len(sidra); k++ {
		if u.nacin == models.PrognozaSatni && vlastiti.Cm[min(sidra[k], SatiPrikaza)].Ima {
			continue // u satnom načinu susjedi daju samo dane do kojih satni lanac ne seže
		}
		if _, ok, _ := susjedi(sidra[k]); ok {
			izvori[k] = izSusjeda
		}
	}
	cm := map[izvorDana]izvorSata{izSatnog: satniIzvor(l.Satno, u.izdanoH), izDnevnog: dCm, izSusjeda: susjedi}
	q := map[izvorDana]izvorSata{izSatnog: satniIzvor(l.SatnoQ, u.izdanoH), izDnevnog: dQ}
	return nizPrikaza{Cm: spojiStupce(sidra, izvori, cm, SatiPrikaza), Q: spojiStupce(sidra, izvori, q, SatiPrikaza),
		OdSada: len(l.Satno) == 0}
}

// satniStupci upisuje stupce +6 h i +12 h iz niza, da tablica ondje pokazuje
// isto što i graf: kad dnevni model daje već prvi dan, crta prema njemu kreće
// od sata izdanja, pa i ti stupci nose dio dnevnog modela.
func satniStupci(letve []LetvaPrognoze, prikaz map[string]nizPrikaza, postaje map[string]models.Station) {
	for i := range letve {
		n, ima := prikaz[letve[i].Kod]
		if !ima {
			continue
		}
		for j := range letve[i].Vrijednosti {
			v := &letve[i].Vrijednosti[j]
			d := v.DosegH
			if d >= len(n.Cm) {
				continue
			}
			*v = VrijednostPrognoze{DosegH: d}
			if cm := n.Cm[d]; cm.Ima {
				v.Ima, v.Cm, v.CmRaspon, v.CmV = true, cmPrognoze(cm.Vrijednost), granice(cm.PregledVrijednost), ptr(cm.Vrijednost, true)
				v.Slabija, v.Oznaka = !cm.BoljaOdPostojanosti, oznakaTocke(cm)
				v.Razina, v.Moguce = razinaIMoguca(postaje[letve[i].Kod], cm.Vrijednost, cm.Gore)
			}
			if q := n.Q[d]; q.Ima {
				v.Q, v.QRaspon, v.QV = brojProtoka(q.Vrijednost), rasponProtoka(q.Vrijednost, q.Dolje, q.Gore), ptr(q.Vrijednost, true)
				if !v.Ima {
					v.Slabija, v.Oznaka = !q.BoljaOdPostojanosti, oznakaTocke(q)
				}
				v.Ima = true
			}
		}
	}
}

// porukaGrafaBezPrognoze je kratka rečenica ispod grafa letve kad se izdanje
// prognoze trenutačno ne da pročitati.
const porukaGrafaBezPrognoze = "Prognoza se trenutačno ne da pročitati."

// ucitajPregledZaLetvu čita zadnje izdanje za graf letve; pri grešci čitanja
// bilježi uzrok u dnevnik i vraća poruku bez točaka prognoze. Letva koju
// prognoza ne čita poruku ne dobiva: prognoze za nju ionako nema.
func (h *PrognozeHandler) ucitajPregledZaLetvu(c *CitacPrognoza, letva string) (time.Time, []PregledLetve, *PrognozaNiza) {
	izdano, letve, err := c.Pregled()
	if err == nil {
		return izdano, letve, nil
	}
	h.greske.zapisi(time.Now(), "izdanje", "prognoze: čitanje izdanja: %v", err)
	if !prognoza.LetvaUlaziUPrognozu(letva) {
		return time.Time{}, nil, nil
	}
	return time.Time{}, nil, &PrognozaNiza{NeProcitano: porukaGrafaBezPrognoze}
}

// PrikazZaLetvu je prognoza letve za graf na stranici letve, iz najnovijeg
// izdanja: isti niz koji pokazuje tablica na stranici prognoza, od sata
// izdanja do kraja šestog dana.
func (h *PrognozeHandler) PrikazZaLetvu(ctx context.Context, letva, velicina string) *PrognozaNiza {
	return h.prikazLetve(ctx, h.citacBaze(), letva, velicina)
}

// prikazLetve je prognoza letve iz izdanja koje čitač služi, zadnjeg ili
// ranijeg, s mađarskom i srpskom koje su uz to izdanje tada bile poznate.
func (h *PrognozeHandler) prikazLetve(ctx context.Context, c *CitacPrognoza, letva, velicina string) *PrognozaNiza {
	if c == nil || letva == "" {
		return nil
	}
	izdano, letve, greska := h.ucitajPregledZaLetvu(c, letva)
	if greska != nil || len(letve) == 0 {
		return greska
	}
	// Niz ovisi o zadnjem mjerenju (sadaIzdanja), a točka u satu izdanja
	// ostaje iz izdanja: starije mjerenje ondje bi bilo na krivom satu.
	sada, postaje := sadaLetve(letve, letva, velicina), h.postaje(ctx)
	h.sadaIzdanja(ctx, postaje, letve, c, izdano)
	n := h.nizoviIzdanja(ctx, c, izdano, letve, postaje)
	niz, ima := n.nizovi[letva]
	if !ima {
		return nil
	}
	p := prognozaIzNiza(izdano, sada, niz.uVelicini(velicina))
	if p == nil {
		return nil
	}
	p.Upitno = c.upozorenjaLetve(izdano, letva)
	if n.bezDnevnih && ocekujeDnevnu(letva) {
		p.Upitno = strings.Join(neprazno(p.Upitno, "Dnevna prognoza trenutačno se ne da pročitati, pa je pokazana samo satna"), ". ")
	}
	if velicina == "vodostaj" {
		p.Tude, p.TudeNeProcitane = h.tudeNaGrafu(ctx, c, izdano, letva, postaje)
	}
	return p
}

// nizoviIzdanja su nizovi letava jednog izdanja kako ih pokazuju tablica,
// grafovi i stranica letve, uz dnevni model i stupce dana iz kojih su
// složeni.
type nizoviIzdanja struct {
	nizovi  map[string]nizPrikaza
	dnevne  map[string][]prognoza.DnevnaIzdana
	naslovi []string // naslovi stupaca dana
	ciljevi []int64  // sati stupaca dana od epohe
	// bezDnevnih: dnevne prognoze izdanja nisu se dale pročitati
	bezDnevnih bool
}

// nizoviIzdanja slaže nizove izdanja istim pravilom kao tablica (način
// prikaza, susjedi, krivulje susjeda); bez dnevne prognoze niz ide satnim
// lancem, kao i tablica, a kad se dnevna nije dala pročitati, to i javlja.
func (h *PrognozeHandler) nizoviIzdanja(ctx context.Context, c *CitacPrognoza, izdano time.Time, letve []PregledLetve,
	postaje map[string]models.Station) nizoviIzdanja {
	dnevne, err := c.DnevnoZa(izdano)
	if err != nil {
		h.greske.zapisi(time.Now(), "dnevne", "prognoze: čitanje dnevnih prognoza: %v", err)
	}
	naslovi, ciljevi := daniPregleda(izdano)
	susjedi, srednjaci := h.susjediIzdanja(ctx, postaje, izdano)
	return nizoviIzdanja{dnevne: dnevne, bezDnevnih: err != nil, naslovi: naslovi, ciljevi: ciljevi,
		nizovi: prikazIzdanja(ulazPrikaza{pregled: letve, dnevne: dnevne, postaje: postaje, ciljevi: ciljevi,
			izdanoH: izdano.Unix() / 3600, nacin: h.nacini(ctx).PrognozaPrikaz, susjedi: susjedi, srednjak: srednjaci,
			krivulje: h.krivuljeSusjeda(ctx)})}
}

// uVelicini je niz u vodostaju ili protoku.
func (n nizPrikaza) uVelicini(velicina string) []tockaPrikaza {
	if velicina == "protok" {
		return n.Q
	}
	return n.Cm
}

// sadaLetve je vrijednost letve u satu izdanja, kad je ima.
func sadaLetve(letve []PregledLetve, letva, velicina string) *float64 {
	for _, l := range letve {
		if v, ima := l.Sada[velicina]; ima && l.Letva == letva {
			return &v
		}
	}
	return nil
}

// prognozaIzNiza je niz kakav ide na graf: od vrijednosti u satu izdanja
// dalje; manje od dvije točke nije crta.
func prognozaIzNiza(izdano time.Time, sada *float64, niz []tockaPrikaza) *PrognozaNiza {
	p := &PrognozaNiza{Izdano: izdano, Udio: int(math.Round(prognoza.UdioURasponu * 100))}
	if sada != nil {
		p.Tocke = append(p.Tocke, TockaPrognoze{Kad: izdano, Vrijednost: *sada, Dolje: *sada, Gore: *sada})
	}
	for sat := 1; sat < len(niz); sat++ {
		if t := niz[sat]; t.Ima {
			p.Tocke = append(p.Tocke, TockaPrognoze{Kad: izdano.Add(time.Duration(sat) * time.Hour),
				Vrijednost: t.Vrijednost, Dolje: t.Dolje, Gore: t.Gore})
		}
	}
	if len(p.Tocke) < 2 {
		return nil
	}
	return p
}
