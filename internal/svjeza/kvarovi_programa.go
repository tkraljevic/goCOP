package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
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
// vodostaj (-ispravljeno) još ne ulazi u spojeni niz, a njegov redak bi
// zaustavio objavu paketa kad letvu izda drugo računalo. Kad ručno
// stigne, redak nestane, a gradnja iduće noći vrati sate onakve kakve je
// dao uređaj, uz novi ispravak.

// DanaKvarova je koliko dana unatrag svježa arhiva traži kvar koji je
// potvrdila susjedna letva; stariji kvar ide u ručni popis kvarova.
const DanaKvarova = 30

// KvarLetve je kvar mjernog uređaja letve koji je potvrdila susjedna letva:
// prvo i zadnje očitanje u kvaru.
type KvarLetve struct {
	Od, Do time.Time
	Susjed string // šifra susjedne letve
}

// popisiKvarove napiše popis kvarova programa iznova: ručne oznake iz baze
// čvora, vrijednosti koje čekaju ručno očitanje, upisane kvarove
// koje je potvrdila susjedna letva i nove kvarove letvi koje su sad
// uložene. Letva kojoj se popis promijenio ide u iz.Kvarovi i dobije
// veliku promjenu, pa se gradi i izdaje iste noći.
// Kvar letve koji se ne da provjeriti ne zaustavlja ostale.
func (u *Ulagac) popisiKvarove(sada time.Time, letve []string, iz *Ishod) error {
	stari, err := arhiva.CitajKvarovePrograma(u.Koren)
	if err != nil {
		return err // preko pokvarenog popisa se ne piše; gradnja na njemu ionako staje
	}
	novi, err := u.retciOznaka()
	if err != nil {
		return err
	}
	cekanja, err := u.retciCekanja(sada)
	if err != nil {
		return err
	}
	potvrdjeni, greske := u.retciPotvrdjenih(sada, letve, stari)
	zivi := slices.Concat(novi, cekanja, potvrdjeni)
	preneseni, gr := u.preneseni(zivi, stari)
	return errors.Join(greske, gr, u.zamijeniPopis(stari, append(zivi, preneseni...), iz))
}

// ziv javlja je li izvor živ: njegove retke svježa arhiva piše sama, a
// ostale dojave letve dobivaju ih prenesene.
func ziv(izvor string) bool {
	return slices.Contains(slices.Collect(maps.Values(IzvoriUzivo)), izvor)
}

// preneseni su retci živih izvora preneseni na ostale dojave iste letve
// (arhiva.PreneseniRetci). Pišu se iznova svaki put iz redaka živih
// izvora. Letvi kojoj se stablo ne da pročitati ostaju stari preneseni
// retci, pa sati ne bi ušli u arhivu samo zato što stablo nije bilo čitljivo.
func (u *Ulagac) preneseni(zivi, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	poLetvi := map[string][]arhiva.KvarPrograma{}
	for _, k := range zivi {
		poLetvi[k.Letva] = append(poLetvi[k.Letva], k)
	}
	var out []arhiva.KvarPrograma
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(poLetvi)) {
		retci, err := arhiva.PreneseniRetci(u.Koren, letva, poLetvi[letva], ziv)
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("preneseni kvar letve %s: %w", letva, err))
			retci = slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Letva != letva || ziv(k.Izvor) })
		}
		out = append(out, retci...)
	}
	return out, greske
}

// oznaka je ručna oznaka kvara mjernog uređaja letve.
type oznaka struct {
	letva, razlog string
	od            time.Time
	do            *time.Time // nil dok uređaj nije proradio
}

// oznakeKvara su sve ručne oznake kvara u bazi čvora. Obrisana oznaka u
// tablici više ne stoji.
func (u *Ulagac) oznakeKvara() ([]oznaka, error) {
	r, err := u.Baza.Query(`SELECT letva, od, do_, razlog FROM kvarovi_uredjaja ORDER BY letva, od`)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []oznaka
	for r.Next() {
		var o oznaka
		var do sql.NullTime
		if err := r.Scan(&o.letva, &o.od, &do, &o.razlog); err != nil {
			return nil, err
		}
		if do.Valid {
			o.do = &do.Time
		}
		out = append(out, o)
	}
	return out, r.Err()
}

// retciOznaka su retci za ručne oznake: po jedan za svaki živi niz letve u
// stablu, jer oznaka kaže da je kriv mjerni uređaj letve, a ne jedan izvor.
func (u *Ulagac) retciOznaka() ([]arhiva.KvarPrograma, error) {
	oznake, err := u.oznakeKvara()
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, o := range oznake {
		nizovi, err := u.ziviNizovi(o.letva)
		if err != nil {
			return nil, err
		}
		for _, n := range nizovi {
			out = append(out, arhiva.KvarPrograma{Letva: o.letva, Izvor: n.Izvor, Velicina: n.Velicina, Od: o.od, Do: o.do,
				Napomena: strings.Join(strings.Fields(o.razlog), " "), Razlog: arhiva.RazlogOznaka}.KaoUPopisu())
		}
	}
	return out, nil
}

// retciCekanja su retci za letve kojima vrijednosti uređaja čekaju ručno
// očitanje: od prvog očitanja koje čeka, bez kraja, za svaki živi niz
// letve, s razlogom po stanju čekanja.
func (u *Ulagac) retciCekanja(sada time.Time) ([]arhiva.KvarPrograma, error) {
	if u.CekanjaRucnog == nil {
		return nil, nil
	}
	cekanja, err := u.CekanjaRucnog(sada)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, letva := range slices.Sorted(maps.Keys(cekanja)) {
		nizovi, err := u.ziviNizovi(letva)
		if err != nil {
			return nil, err
		}
		c := cekanja[letva]
		for _, n := range nizovi {
			out = append(out, arhiva.KvarPrograma{Letva: letva, Izvor: n.Izvor, Velicina: n.Velicina, Od: c.Od,
				Napomena: c.Stanje.Napomena(), Razlog: string(c.Stanje)}.KaoUPopisu())
		}
	}
	return out, nil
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
	ocitanja, err := u.ocitanja(letva, od, sada)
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

// produlji spoji novi redak s upisanim kvarom istog niza koji se s njim
// preklapa ili ga dodiruje, a inače ga doda.
func produlji(retci []arhiva.KvarPrograma, novi arhiva.KvarPrograma) []arhiva.KvarPrograma {
	for i, r := range retci {
		if r.Letva == novi.Letva && r.Izvor == novi.Izvor && r.Velicina == novi.Velicina && dodiruje(r, novi) {
			do := maxVrijeme(*r.Do, *novi.Do)
			retci[i].Od, retci[i].Do = minVrijeme(r.Od, novi.Od), &do
			return retci
		}
	}
	return append(retci, novi)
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

// zamijeniPopis napiše novi popis kad se razlikuje od starog. Letvi kojoj se
// promijenio koji redak (a ne samo kraj kvara koji je potvrdio susjed)
// zapamti veliku promjenu i doda je u iz.Kvarovi. Velika promjena se
// zapamti prije upisa: iduću noć stari je popis već jednak novom, pa bi se
// izgubila kad bi upis prošao, a pamćenje ne. Paket koji ode bez promjene ne
// smeta.
func (u *Ulagac) zamijeniPopis(stari, novi []arhiva.KvarPrograma, iz *Ishod) error {
	arhiva.PoredajKvarovePrograma(novi)
	if slices.EqualFunc(stari, novi, istiRedak) {
		return nil
	}
	promijenjene := promijenjeneLetve(stari, novi)
	for _, letva := range promijenjene {
		if _, err := u.Baza.Exec(`UPDATE svjeza_arhiva SET ceka = 1, velika = 1 WHERE kljuc = ?`, letva); err != nil {
			return err
		}
	}
	if err := arhiva.PisiKvarovePrograma(u.Koren, novi); err != nil {
		return err
	}
	iz.Kvarovi = append(iz.Kvarovi, promijenjene...)
	return nil
}

func istiRedak(a, b arhiva.KvarPrograma) bool {
	return kljucRetka(a) == kljucRetka(b) && a.Napomena == b.Napomena && kraj(a) == kraj(b)
}

// kljucRetka je redak bez kraja kvara koji je potvrdio susjed: niz, početak,
// razlog, je li kvar zatvoren, raspon i kraj zatvorene oznake. Kraj kvara
// koji je potvrdio susjed samo raste dok kvar traje (produlji), pa to nije
// velika promjena. Kraj zatvorene oznake može se i skratiti (oznaku su
// zatvorila dva računala bez veze), a skraćeni sati se vraćaju u arhivu.
// Novi raspon prenesenog retka mijenja i sate koji su već bili u kvaru.
func kljucRetka(k arhiva.KvarPrograma) string {
	kljuc := fmt.Sprintf("%s|%s|%s|%d|%s|%t|%s|%s", k.Letva, k.Izvor, k.Velicina, k.Od.Unix(), k.Razlog, k.Do == nil,
		arhiva.BrojUPopisu(k.Najmanje), arhiva.BrojUPopisu(k.Najvise))
	if k.Razlog == arhiva.RazlogOznaka {
		kljuc += fmt.Sprintf("|%d", kraj(k))
	}
	return kljuc
}

func kraj(k arhiva.KvarPrograma) int64 {
	if k.Do == nil {
		return 0
	}
	return k.Do.Unix()
}

// promijenjeneLetve su letve kojima se skup ključeva redaka razlikuje,
// poredane.
func promijenjeneLetve(stari, novi []arhiva.KvarPrograma) []string {
	s, n := kljuceviLetvi(stari), kljuceviLetvi(novi)
	var out []string
	for letva := range n {
		if s[letva] != n[letva] {
			out = append(out, letva)
		}
	}
	for letva := range s {
		if _, ima := n[letva]; !ima {
			out = append(out, letva)
		}
	}
	slices.Sort(out)
	return out
}

// kljuceviLetvi su ključevi redaka po letvi, poredani i spojeni.
func kljuceviLetvi(retci []arhiva.KvarPrograma) map[string]string {
	po := map[string][]string{}
	for _, r := range retci {
		po[r.Letva] = append(po[r.Letva], kljucRetka(r))
	}
	out := make(map[string]string, len(po))
	for letva, k := range po {
		slices.Sort(k)
		out[letva] = strings.Join(k, ",")
	}
	return out
}
