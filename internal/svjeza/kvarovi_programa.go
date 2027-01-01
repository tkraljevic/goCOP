package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Popis kvarova programa (Odluke (19. 12. 2026.)): sate za koje program zna
// da su krivi svježa arhiva prije gradnje upiše u kvarovi-programa.csv u
// stablu, pa ih gradnja odvoji u isključen niz -kvar i ne uđu ni u arhivu ni
// u učenje. Ručne oznake kvara mjernog uređaja pišu se iznova svaki put:
// obrisana oznaka nestane i gradnja vrati sate. Kvar koji je potvrdila
// susjedna letva ostaje upisan i kad ga prepoznavanje više ne vidi, a dok
// traje, kraj mu se pomiče do zadnjeg sata u kvaru, nikad unaprijed.
// Vrijednosti uređaja koje čekaju ručno očitanje (models.CekanjeRucnog)
// pišu se iznova kao ručne oznake, samo za žive nizove: ispravljeni
// vodostaj (-ispravljeno) ulazi u spojeni niz samo uz vrijednost uređaja u
// istom satu, pa s njom i izađe, a vlastiti redak bi zaustavio objavu
// paketa kad letvu izda drugo računalo. Kad ručno stigne, redak nestane, a
// gradnja iduće noći vrati sate s vrijednošću uređaja: novi ispravak vrijedi
// od ručnog očitanja dalje i ranije sate ne ispravlja.

// DanaKvarova je koliko dana unatrag svježa arhiva traži kvar koji je
// potvrdila susjedna letva; stariji kvar ide u ručni popis kvarova.
const DanaKvarova = 30

// KvarLetve su sati u kojima mjerni uređaj letve nije mjerio vodu: prvo i
// zadnje očitanje.
type KvarLetve struct {
	Od, Do time.Time
	Susjed string // šifra susjedne letve koja je kvar potvrdila
}

// popisiKvarove napiše popis kvarova programa iznova: ručne oznake iz baze
// čvora, vrijednosti koje čekaju ručno očitanje, upisane kvarove koje je
// potvrdila susjedna letva, nove kvarove letvi koje su sad uložene, sate
// koje prognoza ne uzima zbog pravila skoka (retciSkokova), uložene
// vrijednosti kojih u bazi više nema (retciObrisanih) i ručna očitanja koja
// ne ulaze u račun (retciBiljeski). Letva kojoj se popis
// promijenio ide u iz.Kvarovi i gradi se iste noći; veliku promjenu, pa i
// paket iste noći, dobije samo kad se promijenilo što je već izdano, osim
// letve koja još nije izdana: ona je dobije uz svaku promjenu. Kvar letve
// koji se ne da provjeriti ne zaustavlja ostale. Nečitljiv popis upisanih
// ručnih ide u ostatke samo jednom po ulaganju (javiPopisRucnih).
func (u *Ulagac) popisiKvarove(sada time.Time, letve []string, iz *Ishod, ostaci *error) error {
	stari, err := arhiva.CitajKvarovePrograma(u.Koren)
	if err != nil {
		return err // preko pokvarenog popisa se ne piše; gradnja na njemu ionako staje
	}
	novi, grOznaka, err := u.retciOznakaICekanja(sada, stari)
	if err != nil {
		return err
	}
	potvrdjeni, greske := u.retciPotvrdjenih(sada, letve, stari)
	skokovi := retciSkokova(letve, stari, iz.skokovi)
	obrisani, grObrisanih := u.retciObrisanih(stari)
	zivi := slices.Concat(novi, potvrdjeni, skokovi, obrisani)
	preneseni, gr := u.preneseni(zaPrijenos(zivi), stari)
	biljeske, grBiljeski := u.retciBiljeski(sada, stari)
	if errors.Is(grBiljeski, errPopisRucnih) {
		javiPopisRucnih(ostaci, grBiljeski)
		grBiljeski = nil
	}
	ostali, grOstalih := retciBezRazloga(stari)
	return errors.Join(grOznaka, greske, grObrisanih, gr, grBiljeski, grOstalih,
		u.zamijeniPopis(stari, slices.Concat(zivi, preneseni, biljeske, ostali), iz))
}

// retciOznakaICekanja su retci ručnih oznaka i vrijednosti koje čekaju
// ručno očitanje. Kad se oznake ili čekanje ne daju pročitati ni za jednu
// letvu, vraća grešku err i popis se ne piše; letva kojoj se oznaka ili
// čekanje ne da upisati zadrži stare retke, a greška se samo javlja (gr).
func (u *Ulagac) retciOznakaICekanja(sada time.Time, stari []arhiva.KvarPrograma) (retci []arhiva.KvarPrograma, gr, err error) {
	oznake, lose, err := u.oznakeKvara()
	if err != nil {
		return nil, nil, err
	}
	novi, gr := u.retciOznaka(oznake, lose, stari)
	cekanja, grCekanja, err := u.retciCekanja(sada, stari)
	return slices.Concat(novi, cekanja), errors.Join(gr, grCekanja), err
}

// razlogPrograma javlja je li razlog retka jedan od onih koje program
// piše sam i prenosi na ostale dojave letve: ručna oznaka, susjedna letva,
// skok, obrisano očitanje ili čekanje ručnog očitanja. Retke bilješki program isto piše sam
// (retciBiljeski), ali ih ne prenosi, pa ovdje nisu.
func razlogPrograma(razlog string) bool {
	return slices.Contains([]string{arhiva.RazlogOznaka, arhiva.RazlogSusjed, arhiva.RazlogSkok, arhiva.RazlogObrisano}, razlog) || models.JeCekanje(razlog)
}

// piseProgram javlja piše li program redak s tim razlogom iznova svaki
// put: razlog programa (razlogPrograma) ili bilješka.
func piseProgram(razlog string) bool {
	return razlogPrograma(razlog) || razlog == arhiva.RazlogBiljeska
}

// retciBezRazloga su retci popisa kojima razlog program ne piše sam
// (piseProgram): redak bez devetog stupca ili s razlogom koji ovaj
// program ne zna.
// Program ih ne zna napisati iznova, pa ostaju kakvi jesu, da se njihovi
// sati ne vrate tiho u arhivu, a greška u dnevniku kaže koliko ih je
// (nalaz pregleda #1117).
func retciBezRazloga(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	out := slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return piseProgram(k.Razlog)
	})
	if len(out) == 0 {
		return nil, nil
	}
	return out, fmt.Errorf("retci bez razloga koji program zna ostaju kakvi jesu (%d); popis piše program, a ručni kvar ide u kvarovi.csv", len(out))
}

// ziv javlja je li izvor živ: njegove retke svježa arhiva piše sama, a
// ostale dojave letve dobivaju ih prenesene.
func ziv(izvor string) bool {
	return slices.Contains(slices.Collect(maps.Values(IzvoriUzivo)), izvor)
}

// sirovi su uvezeni nizovi mjernih uređaja Hrvatskih voda. Nose vrijednost
// uređaja prije umjerenja letve, jer se umjerava samo pri preuzimanju, a
// živi izvori iste letve nose preračunatu (Station.Umjeri).
var sirovi = []string{"letva-hv", "geolux", "geolux-seba", "geolux-radar"}

// prijenos su pravila prijenosa kvara za letvu: živi izvori i umjerenje
// letve za vodostaj uvezenih nizova istog uređaja.
func (u *Ulagac) prijenos(letva string) (arhiva.Prijenos, error) {
	var st models.Station
	err := u.Baza.QueryRow(`SELECT umjerenje_odsjecak, umjerenje_nagib FROM stations WHERE code = ?`, letva).
		Scan(&st.UmjerenjeOdsjecak, &st.UmjerenjeNagib)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return arhiva.Prijenos{}, err
	}
	p := arhiva.Prijenos{Ziv: ziv}
	if st.ImaUmjerenje() {
		p.UJedinicama = func(izvor string, v float64) float64 {
			if !slices.Contains(sirovi, izvor) {
				return v
			}
			return float64(st.Umjeri(int(math.Round(v))))
		}
	}
	return p, nil
}

// zaPrijenos su retci živih izvora koji se prenose na ostale dojave letve.
// Premješteno očitanje nije kvar uređaja stare letve, pa se ne prenosi na
// datoteke drugih izvora u njezinu stablu.
func zaPrijenos(zivi []arhiva.KvarPrograma) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(zivi), func(k arhiva.KvarPrograma) bool {
		return k.Razlog == arhiva.RazlogObrisano && k.Napomena == napomenaPremjestenog
	})
}

// preneseni su retci živih izvora preneseni na ostale dojave iste letve
// (arhiva.PreneseniRetci). Pišu se iznova svaki put iz redaka živih
// izvora, uz dijelove starih redaka koje novi izračun više ne daje, a
// zadnja ih je gradnja odvojila (zadrzaniPreneseni). Uz grešku letva ipak
// dobije retke (preneseniLetve), pa sati ne bi ušli u arhivu samo zato što
// stablo ili arhiva nisu bili čitljivi.
func (u *Ulagac) preneseni(zivi, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	poLetvi := map[string][]arhiva.KvarPrograma{}
	for _, k := range zivi {
		poLetvi[k.Letva] = append(poLetvi[k.Letva], k)
	}
	var out []arhiva.KvarPrograma
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(poLetvi)) {
		retci, err := u.preneseniLetve(letva, poLetvi[letva], stari)
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("preneseni kvar letve %s: %w", letva, err))
		}
		out = append(out, retci...)
	}
	return out, greske
}

// stariPreneseni su upisani preneseni retci letve: retci s razlogom
// programa (razlogPrograma) pod izvorom koji nije živ. Ostale stare retke čuva retciBezRazloga, pa ne
// smiju ući dvaput.
func stariPreneseni(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Letva != letva || ziv(k.Izvor) || !razlogPrograma(k.Razlog)
	})
}

// preneseniLetve su preneseni retci jedne letve: novi izračun i stari
// retci izdanih sati koje on više ne daje. Kad se stablo, umjerenje ili
// evidencija ulaganja ne da pročitati, ostaju stari preneseni retci. Kad se
// ne da pročitati arhiva, ostaju novi retci i svi stari (nalaz pregleda
// #1117): bez novih bi sati koje uređaj sad krivo javlja ušli u arhivu.
func (u *Ulagac) preneseniLetve(letva string, zivi, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	novi, err := u.noviPreneseni(letva, zivi)
	if err != nil {
		return stariPreneseni(stari, letva), err
	}
	zadrzani, err := u.zadrzaniPreneseni(letva, zivi, stari, novi)
	if err != nil {
		return sStarima(novi, stariPreneseni(stari, letva)), err
	}
	return append(novi, zadrzani...), nil
}

// noviPreneseni su preneseni retci letve iz današnjeg stabla i umjerenja.
func (u *Ulagac) noviPreneseni(letva string, zivi []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	p, err := u.prijenos(letva)
	if err != nil {
		return nil, err
	}
	return arhiva.PreneseniRetci(u.Koren, letva, zivi, p)
}

// sStarima su novi retci i stari koje novi izračun ne ponavlja, da isti
// redak ne bude dvaput u popisu.
func sStarima(novi, stari []arhiva.KvarPrograma) []arhiva.KvarPrograma {
	out := slices.Clone(novi)
	for _, s := range stari {
		if !slices.ContainsFunc(out, s.IstiUPopisu) {
			out = append(out, s)
		}
	}
	return out
}

// oznaka je ručna oznaka kvara mjernog uređaja letve.
type oznaka struct {
	letva, razlog string
	od            time.Time
	do            *time.Time // nil dok uređaj nije proradio
}

// oznakeKvara su ručne oznake kvara u bazi čvora, po letvi. Obrisana
// oznaka u tablici više ne stoji. Oznaka koja se ne da pročitati ne
// zaustavlja ostale: njezina letva ide u lose, uz grešku.
func (u *Ulagac) oznakeKvara() (oznake map[string][]oznaka, lose map[string]error, err error) {
	r, err := u.Baza.Query(`SELECT letva, od, do_, razlog FROM kvarovi_uredjaja ORDER BY letva, od`)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	oznake, lose = map[string][]oznaka{}, map[string]error{}
	for r.Next() {
		var o oznaka
		var od, do any
		if err := r.Scan(&o.letva, &od, &do, &o.razlog); err != nil {
			return nil, nil, err
		}
		if err := o.vremena(od, do); err != nil {
			lose[o.letva] = errors.Join(lose[o.letva], err)
			continue
		}
		oznake[o.letva] = append(oznake[o.letva], o)
	}
	return oznake, lose, r.Err()
}

// vremena upiše od i do oznake kako ih je dala baza; do je prazan dok
// uređaj nije proradio.
func (o *oznaka) vremena(od, do any) error {
	t, ok := od.(time.Time)
	if !ok {
		return fmt.Errorf("oznaka od %v se ne da pročitati", od)
	}
	o.od = t
	if do == nil {
		return nil
	}
	d, ok := do.(time.Time)
	if !ok {
		return fmt.Errorf("oznaka do %v se ne da pročitati", do)
	}
	o.do = &d
	return nil
}

// retciOznaka su retci za ručne oznake: po jedan za svaki živi niz letve u
// stablu, jer oznaka kaže da je kriv mjerni uređaj letve, a ne jedan izvor.
// Letvi s oznakom koja se ne da pročitati, ili sa stablom koje se ne da
// pročitati, ostaju stari retci oznaka, a greška se javi; ostale letve idu
// dalje.
func (u *Ulagac) retciOznaka(oznake map[string][]oznaka, lose map[string]error, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	var out []arhiva.KvarPrograma
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(oznake)) {
		retci, err := u.retciOznakaLetve(letva, oznake[letva])
		if err == nil && lose[letva] == nil {
			out = append(out, retci...)
			continue
		}
		greske = errors.Join(greske, fmt.Errorf("oznaka letve %s: %w", letva, errors.Join(lose[letva], err)))
		out = append(out, stareOznake(stari, letva)...)
		delete(lose, letva)
	}
	for _, letva := range slices.Sorted(maps.Keys(lose)) {
		greske = errors.Join(greske, fmt.Errorf("oznaka letve %s: %w", letva, lose[letva]))
		out = append(out, stareOznake(stari, letva)...)
	}
	return out, greske
}

// retciOznakaLetve su retci oznaka jedne letve.
func (u *Ulagac) retciOznakaLetve(letva string, oznake []oznaka) ([]arhiva.KvarPrograma, error) {
	nizovi, err := u.ziviNizovi(letva)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, o := range oznake {
		for _, n := range nizovi {
			out = append(out, arhiva.KvarPrograma{Letva: o.letva, Izvor: n.Izvor, Velicina: n.Velicina, Od: o.od, Do: o.do,
				Napomena: strings.Join(strings.Fields(o.razlog), " "), Razlog: arhiva.RazlogOznaka}.KaoUPopisu())
		}
	}
	return out, nil
}

// retciCekanja su retci za letve kojima vrijednosti uređaja čekaju ručno
// očitanje: od prvog očitanja koje čeka, bez kraja, za svaki živi niz
// letve, s razlogom po stanju čekanja. Kad se čekanje ne da pročitati ni
// za jednu letvu, vraća grešku err. Letva kojoj se ne da pročitati čekanje
// ili stablo zadrži stare retke čekanja, a greška se samo javlja (gr), kao
// kod oznaka.
func (u *Ulagac) retciCekanja(sada time.Time, stari []arhiva.KvarPrograma) (retci []arhiva.KvarPrograma, gr, err error) {
	if u.CekanjaRucnog == nil {
		return nil, nil, nil
	}
	cekanja, err := u.CekanjaRucnog(sada)
	var lose models.GreskeCekanja
	if err != nil && !errors.As(err, &lose) {
		return nil, nil, err
	}
	for _, letva := range slices.Sorted(maps.Keys(cekanja)) {
		r, err := u.retciCekanjaLetve(letva, cekanja[letva])
		if err != nil {
			gr = errors.Join(gr, fmt.Errorf("čekanje letve %s: %w", letva, err))
			r = stareCekanja(stari, letva)
		}
		retci = append(retci, r...)
	}
	stare, grLosih := stareCekanjaLosih(stari, lose)
	return append(retci, stare...), errors.Join(gr, grLosih), nil
}

// retciCekanjaLetve su retci čekanja jedne letve, za svaki živi niz.
func (u *Ulagac) retciCekanjaLetve(letva string, c models.CekanjeRucnog) ([]arhiva.KvarPrograma, error) {
	nizovi, err := u.ziviNizovi(letva)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, n := range nizovi {
		out = append(out, arhiva.KvarPrograma{Letva: letva, Izvor: n.Izvor, Velicina: n.Velicina, Od: c.Od,
			Napomena: c.Stanje.Napomena(), Razlog: string(c.Stanje)}.KaoUPopisu())
	}
	return out, nil
}

// stareCekanjaLosih su upisani retci čekanja letvi kojima se čekanje ne da
// pročitati, uz grešku svake.
func stareCekanjaLosih(stari []arhiva.KvarPrograma, lose models.GreskeCekanja) (retci []arhiva.KvarPrograma, gr error) {
	for _, letva := range slices.Sorted(maps.Keys(lose)) {
		gr = errors.Join(gr, fmt.Errorf("čekanje letve %s: %w", letva, lose[letva]))
		retci = append(retci, stareCekanja(stari, letva)...)
	}
	return retci, gr
}

// stareCekanja su upisani retci čekanja živih izvora letve.
func stareCekanja(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Letva != letva || !models.JeCekanje(k.Razlog) || !ziv(k.Izvor)
	})
}

// stareOznake su upisani retci oznaka živih izvora letve.
func stareOznake(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Letva != letva || k.Razlog != arhiva.RazlogOznaka || !ziv(k.Izvor)
	})
}

// ziviNizovi su nizovi vodostaja i protoka živih izvora letve u stablu.
func (u *Ulagac) ziviNizovi(letva string) ([]arhiva.NizLetve, error) {
	svi, err := arhiva.SatniNizoviLetve(u.Koren, letva)
	return slices.DeleteFunc(svi, func(n arhiva.NizLetve) bool {
		return !ziv(n.Izvor) || (n.Velicina != "vodostaj" && n.Velicina != "protok")
	}), err
}

// retciPotvrdjenih su upisani kvarovi živih izvora koje je potvrdila
// susjedna letva, produljeni i dopunjeni onim što prepoznavanje sad nađe u
// uloženim letvama. Preneseni retci se ne čuvaju, nego nastaju iznova.
func (u *Ulagac) retciPotvrdjenih(sada time.Time, letve []string, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	out := slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Razlog != arhiva.RazlogSusjed || !ziv(k.Izvor) })
	if u.Kvarovi == nil {
		return out, nil
	}
	var greske error
	for _, letva := range letve {
		novi, err := u.potvrdjeniLetve(letva, sada)
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("kvar letve %s: %w", letva, err))
		}
		for _, k := range novi {
			out = produlji(out, k)
		}
	}
	return out, greske
}

// pola je pola sata.
const pola = 30 * time.Minute

// potvrdjeniLetve su retci za kvarove letve u zadnjih DanaKvarova dana: po
// jedan za svaki niz čija su očitanja bila u kvaru.
func (u *Ulagac) potvrdjeniLetve(letva string, sada time.Time) ([]arhiva.KvarPrograma, error) {
	od := sada.AddDate(0, 0, -DanaKvarova)
	kvarovi, err := u.Kvarovi(letva, od, sada)
	if err != nil || len(kvarovi) == 0 {
		return nil, err
	}
	ocitanja, err := u.ocitanja(letva, od.Add(-pola), sada)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, k := range kvarovi {
		// Sat kvara pokriva očitanja do pola sata prije i poslije punog sata,
		// jer ih prepoznavanje tako svodi na sat (plato.PoSatu).
		k.Od, k.Do = k.Od.Add(-pola), k.Do.Add(pola-time.Minute)
		for _, n := range nizoviUKvaru(ocitanja, k) {
			out = append(out, arhiva.KvarPrograma{Letva: letva, Izvor: n.izvor, Velicina: n.velicina, Od: k.Od, Do: &k.Do,
				Napomena: arhiva.NapomenaSusjeda + k.Susjed, Razlog: arhiva.RazlogSusjed}.KaoUPopisu())
		}
	}
	return out, nil
}

// nizoviUKvaru su nizovi vodostaja i protoka s očitanjem unutar kvara.
func nizoviUKvaru(ocitanja []ocitanje, k KvarLetve) []niz {
	nadjeni := map[niz][]arhiva.Redak{}
	for _, o := range ocitanja {
		if o.kad.Before(k.Od) || o.kad.After(k.Do) {
			continue
		}
		if o.vodostaj != nil {
			nadjeni[niz{o.letva, o.izvor, "vodostaj"}] = nil
		}
		if o.protok != nil {
			nadjeni[niz{o.letva, o.izvor, "protok"}] = nil
		}
	}
	return poredani(nadjeni)
}

// produlji spoji novi redak s upisanim kvarom istog niza i raspona koji se s
// njim preklapa ili ga dodiruje, a inače ga doda.
func produlji(retci []arhiva.KvarPrograma, novi arhiva.KvarPrograma) []arhiva.KvarPrograma {
	for i, r := range retci {
		if r.Letva == novi.Letva && r.Izvor == novi.Izvor && r.Velicina == novi.Velicina && istiRaspon(r, novi) && dodiruje(r, novi) {
			do := maxVrijeme(*r.Do, *novi.Do)
			retci[i].Od, retci[i].Do = minVrijeme(r.Od, novi.Od), &do
			return retci
		}
	}
	return append(retci, novi)
}

// istiRaspon javlja izdvajaju li dva retka iste vrijednosti.
func istiRaspon(a, b arhiva.KvarPrograma) bool {
	return arhiva.BrojUPopisu(a.Najmanje) == arhiva.BrojUPopisu(b.Najmanje) && arhiva.BrojUPopisu(a.Najvise) == arhiva.BrojUPopisu(b.Najvise)
}

// dodiruje: novi kvar počinje najkasnije sat nakon kraja upisanog i završava
// najranije sat prije njegova početka.
func dodiruje(upisan, novi arhiva.KvarPrograma) bool {
	return upisan.Do != nil && !novi.Od.After(upisan.Do.Add(time.Hour)) && !novi.Do.Before(upisan.Od.Add(-time.Hour))
}

func maxVrijeme(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// zamijeniPopis napiše novi popis kad bi u datoteci stajao drukčije od
// starog, i kad se prenesenom retku promijene samo početak ili raspon (nalaz
// pregleda #1117). Svaku letvu kojoj se retci promijenili doda u
// iz.Kvarovi, da se izgradi iste noći i kad joj ništa nije uloženo, a
// promjena samo u neizdanim satima inače bi čekala iduće ulaganje (nalaz
// ponovnog pregleda #1117). Letvi kojoj se promijenilo što je već izdano
// (velikePromjene) zapamti i veliku promjenu, i to prije upisa: iduću noć
// stari je popis već jednak novom, pa bi se izgubila kad bi upis prošao, a
// pamćenje ne. Paket koji ode bez promjene ne smeta.
func (u *Ulagac) zamijeniPopis(stari, novi []arhiva.KvarPrograma, iz *Ishod) error {
	arhiva.PoredajKvarovePrograma(novi)
	if slices.EqualFunc(stari, novi, arhiva.KvarPrograma.IstiUPopisu) {
		return nil
	}
	s, n := retciPoLetvi(stari), retciPoLetvi(novi)
	promijenjene := promijenjeneLetve(s, n)
	velike, greske, err := u.velikePromjene(s, n, promijenjene)
	if err != nil {
		return err
	}
	for _, letva := range velike {
		if _, err := u.Baza.Exec(`UPDATE svjeza_arhiva SET ceka = 1, velika = 1 WHERE kljuc = ?`, letva); err != nil {
			return err
		}
	}
	if err := arhiva.PisiKvarovePrograma(u.Koren, novi); err != nil {
		return errors.Join(greske, err)
	}
	iz.Kvarovi = append(iz.Kvarovi, promijenjene...)
	return greske
}

// promijenjeneLetve su letve, poredane, kojima novi popis ima drukčije
// retke od starog.
func promijenjeneLetve(s, n map[string][]arhiva.KvarPrograma) []string {
	letve := append(slices.Collect(maps.Keys(s)), slices.Collect(maps.Keys(n))...)
	slices.Sort(letve)
	return slices.DeleteFunc(slices.Compact(letve), func(letva string) bool {
		return slices.EqualFunc(s[letva], n[letva], arhiva.KvarPrograma.IstiUPopisu)
	})
}

// velikePromjene su promijenjene letve kojima novi popis (n) izdvaja
// drukčije zapise od starog (s) u već izdanim satima, do kraja podataka zadnjeg paketa
// letve (izdaniDo; nalaz pregleda #1117). Kraj kvara koji raste na nove
// sate nije velika promjena, a skraćena oznaka, raniji početak ili raspon
// koji pogodi već izdan zapis jest. Letva koja još nije izdana nema izdanih
// sati koje bi trebalo čuvati, pa joj je svaka promjena popisa velika: gradi
// se iste noći, a prvi paket ionako ide. Letva čije se stablo ne da
// pročitati uzima se kao velika promjena, a greška se vrati u greske; err je
// greška baze.
func (u *Ulagac) velikePromjene(s, n map[string][]arhiva.KvarPrograma, promijenjene []string) (velike []string, greske, err error) {
	for _, letva := range promijenjene {
		do, izdana, err := u.izdaniDo(letva)
		if err != nil {
			return nil, nil, err
		}
		if !izdana {
			velike = append(velike, letva)
			continue
		}
		isti, gr := arhiva.IstiIzdvojeni(u.Koren, letva, s[letva], n[letva], do)
		if gr != nil {
			greske = errors.Join(greske, fmt.Errorf("izdani sati letve %s, uzeta je velika promjena: %w", letva, gr))
		}
		if !isti {
			velike = append(velike, letva)
		}
	}
	return velike, greske, nil
}

// retciPoLetvi su retci popisa po letvi, redom kojim stoje.
func retciPoLetvi(retci []arhiva.KvarPrograma) map[string][]arhiva.KvarPrograma {
	out := map[string][]arhiva.KvarPrograma{}
	for _, k := range retci {
		out[k.Letva] = append(out[k.Letva], k)
	}
	return out
}

// izdaniDo je zadnji trenutak podataka u zadnjem paketu letve: svježa
// arhiva ulaže samo završene dane, pa paket nosi podatke do ponoći dana u
// kojem je izdan. Letva koja nikad nije izdana nema ga.
func (u *Ulagac) izdaniDo(letva string) (time.Time, bool, error) {
	var izdano int64
	err := u.Baza.QueryRow(`SELECT izdano FROM svjeza_arhiva WHERE kljuc = ?`, letva).Scan(&izdano)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && izdano == 0) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	l := time.Unix(izdano, 0).In(models.Zagreb)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, models.Zagreb).Add(-time.Second), true, nil
}
