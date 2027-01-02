package svjeza

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"gocop/internal/arhiva"
)

// Obrisana očitanja uređaja. Ulaganje stablo samo dopunjuje, pa vrijednost
// koja je već uložena ostane u njemu i kad se očitanje u bazi poslije obriše,
// kad mu se vodostaj ili protok makne kao kvar ili kad dobije lošu kakvoću.
// Iz stabla se ne miče, jer se ono što je izvor rekao ne prepisuje, nego je
// popis kvarova programa izdvaja u niz kvara.

// napomenaObrisanog stoji u popisu uz sate čijih vrijednosti u bazi više
// nema i uz protok koji je izvor dao uz vodostaj koji je poslije ispravljen.
const napomenaObrisanog = "očitanje je u bazi obrisano, ostalo bez te vrijednosti, nije pouzdano ili mu je ispravljen vodostaj"

// napomenaPremjestenog stoji u popisu uz sate očitanja premještenih na drugu
// letvu; takav redak ne prenosi se na datoteke drugih izvora u stablu stare
// letve.
const napomenaPremjestenog = "očitanje je u bazi premješteno na drugu letvu"

// retciObrisanih su retci za uložene vrijednosti živih izvora kojih u bazi
// više nema. Pišu se iznova svaki put, bez obzira na starost i na to je li
// letva noćas uložena: kad izvor istu vrijednost ponovno da, ili je operater
// potvrdi, redak nestane i sat se vrati u arhivu. Upisani redak ostaje dok
// baza za njegov sat nema vrijednost, i kad joj o tome više nema traga: letva
// je obrisana iz registra, kanal se više ne prati ili je knjiga očišćena.
// Očitanje koje je baza samo zaboravila, jer ga arhiva drži, ostaje u arhivi
// (zaboravljeno). Kad se baza ne da pročitati, ostaju svi stari retci, a kad
// se stablo letve ne da pročitati, njezini; greška se javi. Uz to iz stabla
// miče ispravljene vodostaje istih očitanja (makniIspravljeneObrisanih).
func (u *Ulagac) retciObrisanih(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	m, err := u.maknuta(stari)
	if err != nil {
		return stariObrisani(stari, ""), fmt.Errorf("obrisana očitanja: %w", err)
	}
	var out []arhiva.KvarPrograma
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(m)) {
		retci, err := u.retciObrisanihLetve(letva, m[letva])
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("obrisana očitanja letve %s: %w", letva, err))
			retci = stariObrisani(stari, letva)
		}
		out = append(out, retci...)
	}
	return out, errors.Join(greske, u.makniIspravljeneObrisanih(m))
}

// makniIspravljeneObrisanih miče iz stabla ispravljene vodostaje kojima u
// bazi više nema očitanja, ili je nepouzdano. Ispravljeni vodostaj nije
// podatak izvora, nego naš račun iz tog očitanja, pa ne vrijedi bez njega. Ne
// pomaže što popis izdvaja vrijednost uređaja: služba u isti niz zna dati
// svoju, redak tada nestane, a ispravljeni bi u spoju stajao ispred
// službene.
func (u *Ulagac) makniIspravljeneObrisanih(m maknuta) error {
	stablo, greske := arhiva.LetveStabla(u.Koren)
	for _, letva := range slices.Sorted(maps.Keys(m)) {
		for _, n := range poredani(m[letva]) {
			if n.velicina != "vodostaj" || stablo[letva] == "" {
				continue
			}
			if err := u.makniIspravljeneNiza(stablo[letva], n, m[letva][n]); err != nil {
				greske = errors.Join(greske, fmt.Errorf("ispravljeni vodostaj obrisanih očitanja letve %s: %w", letva, err))
			}
		}
	}
	return greske
}

// makniIspravljeneNiza je makniIspravljeneObrisanih za jedan niz. Sat za koji
// baza ima drugo pouzdano očitanje istog izvora ostaje, kao i vrijednost iz
// datoteke u stablu koja ne pripada premještenom očitanju.
func (u *Ulagac) makniIspravljeneNiza(sliv string, n niz, m *maknutiNiz) error {
	izvor := arhiva.Ispravljeni(n.izvor)
	redci, err := arhiva.PostojeciRedci(u.Koren, sliv, n.letva, izvor, n.velicina, "satni")
	redci = slices.DeleteFunc(redci, func(r arhiva.Redak) bool {
		_, maknuto := m.maknuto(n.velicina, false, r.Vrijeme.Unix())
		return !maknuto
	})
	if err != nil || len(redci) == 0 {
		return err
	}
	poVremenu := func(a, b arhiva.Redak) int { return a.Vrijeme.Compare(b.Vrijeme) }
	od, do := slices.MinFunc(redci, poVremenu).Vrijeme, slices.MaxFunc(redci, poVremenu).Vrijeme
	uBazi, err := u.vrijednostiBaze(n.letva, od, do.Add(time.Second))
	if err != nil {
		return err
	}
	makni, err := u.satiIspravljenogZaMicanje(n, m, redci, uBazi[n])
	if err != nil {
		return err
	}
	return arhiva.PrepisiSate(u.Koren, sliv, n.letva, izvor, n.velicina, "satni",
		func(t time.Time) bool { return makni[t.Unix()] }, nil)
}

// satiIspravljenogZaMicanje su trenuci u kojima ispravljeni vodostaj treba
// maknuti iz stabla; za premješteno očitanje miče se samo vrijednost koju je
// to očitanje stvarno imalo.
func (u *Ulagac) satiIspravljenogZaMicanje(n niz, m *maknutiNiz, redci []arhiva.Redak, uBazi map[int64][]float64) (map[int64]bool, error) {
	makni := map[int64]bool{}
	for _, r := range redci {
		t := r.Vrijeme.Unix()
		if len(uBazi[t]) > 0 {
			continue
		}
		if !m.samoPremjesteno(t) {
			makni[t] = true
			continue
		}
		oznake, _ := m.maknuto(n.velicina, false, t)
		tko, err := u.odakle("ispravljeno", t, r.Vrijednost, oznake, m)
		if err != nil {
			return nil, err
		}
		makni[t] = tko == izZivog
	}
	return makni, nil
}

// stariObrisani su upisani retci obrisanih očitanja živih izvora letve;
// prazna letva znači sve letve.
func stariObrisani(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Razlog != arhiva.RazlogObrisano || !ziv(k.Izvor) || k.Do == nil || (letva != "" && k.Letva != letva)
	})
}

// retciObrisanihLetve su retci jedne letve: po jedan za svaki neprekinut dio
// niza u stablu čijih vrijednosti u bazi više nema.
func (u *Ulagac) retciObrisanihLetve(letva string, nizovi map[niz]*maknutiNiz) ([]arhiva.KvarPrograma, error) {
	var od, do time.Time
	for _, m := range nizovi {
		o, d := m.razdoblje()
		if od.IsZero() || o.Before(od) {
			od = o
		}
		do = maxVrijeme(do, d)
	}
	uBazi, err := u.vrijednostiBaze(letva, od, do.Add(time.Second))
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, n := range poredani(nizovi) {
		dijelovi, err := u.retciObrisanihNiza(n, nizovi[n], uBazi[n])
		if err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	return out, nil
}

// retciObrisanihNiza su retci jednog niza: odvojeno za obrisana/ispražnjena
// očitanja i za premještena, da premještena nose svoju napomenu i ne prenose
// se na druge izvore u stablu.
func (u *Ulagac) retciObrisanihNiza(n niz, m *maknutiNiz, uBazi map[int64][]float64) ([]arhiva.KvarPrograma, error) {
	obrisani, err := u.dijeloviObrisanih(n, m, uBazi, napomenaObrisanog, false)
	if err != nil || !m.imaPremjestenih() {
		return obrisani, err
	}
	premjesteni, err := u.dijeloviObrisanih(n, m, uBazi, napomenaPremjestenog, true)
	return append(obrisani, premjesteni...), err
}

// dijeloviObrisanih izdvajaju iz stabla neprekinute dijelove niza koji su
// obrisani (samoPremjestena=false) ili premješteni (samoPremjestena=true).
func (u *Ulagac) dijeloviObrisanih(n niz, m *maknutiNiz, uBazi map[int64][]float64, napomena string, samoPremjestena bool) ([]arhiva.KvarPrograma, error) {
	var greske error
	od, do := m.razdoblje()
	dijelovi, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina,
		Od: od, Do: &do, Napomena: napomena, Razlog: arhiva.RazlogObrisano},
		func(t int64, v float64) bool {
			if m.samoPremjesteno(t) != samoPremjestena {
				return false
			}
			maknuta, err := u.jeMaknuta(n, m, len(uBazi[t]) > 0, t, v)
			greske = errors.Join(greske, err)
			return maknuta
		})
	return dijelovi, errors.Join(err, greske)
}

// vrijednostiBaze su pouzdane vrijednosti izvora koje baza ima za letvu od
// trenutka od do trenutka do, koji ne ulazi: po nizu i trenutku.
func (u *Ulagac) vrijednostiBaze(letva string, od, do time.Time) (map[niz]map[int64][]float64, error) {
	ocitanja, err := u.ocitanja(letva, od, do)
	redci := map[niz][]arhiva.Redak{}
	for _, o := range ocitanja {
		dodajOcitanje(redci, o)
	}
	out := map[niz]map[int64][]float64{}
	for n, r := range redci {
		out[n] = map[int64][]float64{}
		for _, x := range r {
			t := x.Vrijeme.Unix()
			out[n][t] = append(out[n][t], x.Vrijednost)
		}
	}
	return out, err
}

// jeMaknuta javlja je li vrijednost v iz stabla u trenutku t ona koje u bazi
// više nema; uBazi kaže ima li baza za taj trenutak pouzdanu vrijednost, bez
// obzira na oznaku zapisa očitanja. Protok, vrijednost službenog niza i
// premješteno očitanje ne moraju biti jedini u tom satu (u isti niz ulaze i
// uvezene datoteke u stablu), pa se izdvaja samo ono što je izvor dao uz
// očitanje (odakle).
func (u *Ulagac) jeMaknuta(n niz, m *maknutiNiz, uBazi bool, t int64, v float64) (bool, error) {
	oznake, maknuto := m.maknuto(n.velicina, uBazi, t)
	if !maknuto || (!m.samoPremjesteno(t) && n.velicina != "protok" && !arhiva.Sluzbeni(n.izvor)) {
		return maknuto, nil
	}
	tko, err := u.odakle(n.velicina, t, v, oznake, m)
	return tko == izZivog, err
}

// istiZapis je najveća razlika do koje su dva zapisa iste vrijednosti
// jednaka: stablo i bilješka protoka izvora drže šest decimala.
const istiZapis = 1e-5
