package svjeza

import (
	"fmt"
	"slices"
	"time"

	"gocop/internal/arhiva"
)

// napomenaSkoka stoji u popisu uz sate koje prognoza ne uzima zbog pravila
// skoka. Uvijek je ista, da se letva ne gradi samo zbog drukčijeg opisa.
const napomenaSkoka = "prognoza ne uzima vrijednost: skok, iznad gornje granice letve ili prva očitanja poslije ispada"

// SudSkoka kaže ne uzima li prognoza vodostaj koji je izvor javio za
// trenutak kad (prognoza.SudSkoka).
type SudSkoka interface {
	Odbacuje(kad time.Time, cm float64) bool
}

// retciSkokova su retci za sate koje prognoza ne uzima zbog pravila skoka.
// Noćas uložena letva dobije retke izračunate prije upisa u stablo
// (izracunajSkokove). Ostaju svi retci letve koja noćas nije uložena i letve
// za koju skokovi nisu računati.
func retciSkokova(letve []string, stari []arhiva.KvarPrograma, noci map[string][]arhiva.KvarPrograma) []arhiva.KvarPrograma {
	out := slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		_, izracunato := noci[k.Letva]
		return !redakSkoka(k) || (izracunato && slices.Contains(letve, k.Letva))
	})
	for _, letva := range letve {
		out = append(out, noci[letva]...)
	}
	return out
}

// redakSkoka javlja je li redak popisa skok živog niza.
func redakSkoka(k arhiva.KvarPrograma) bool { return k.Razlog == arhiva.RazlogSkok && ziv(k.Izvor) }

// izracunajSkokove izračuna retke skokova letve i spremi ih u iz, za popis
// koji se piše poslije ulaganja; ulaze su očitanja koja se noćas ulažu. Zove
// se prije upisa u stablo: kad se
// registar, granica ili prag letve ne daju pročitati, krive vrijednosti te
// noći ne bi bile u popisu, pa se letva tada ne ulaže nego čeka iduću noć.
//
// Zadnjih DanaKvarova dana piše se iznova, jer se odluka smije promijeniti:
// vrijednost koja je noćas čekala iduće očitanje sutra je potvrđena, pa se
// sat vrati u arhivu. Stariji retci ostaju, osim sati kojima je očitanje
// poslije ispravljeno (pregledan). Kad se popis ne da pročitati, ni ne
// piše se iznova (popisiKvarove).
func (u *Ulagac) izracunajSkokove(letva string, ulaze []ocitanje, sada time.Time, iz *Ishod) error {
	if u.Skokovi == nil {
		return nil
	}
	popis, err := arhiva.CitajKvarovePrograma(u.Koren)
	if err != nil {
		return nil
	}
	stari := slices.DeleteFunc(popis, func(k arhiva.KvarPrograma) bool { return k.Letva != letva || !redakSkoka(k) })
	retci, err := u.noviSkokoviLetve(letva, ulaze, sada.AddDate(0, 0, -DanaKvarova), sada, stari)
	if err != nil {
		return fmt.Errorf("skokovi: %w", err)
	}
	if iz.skokovi == nil {
		iz.skokovi = map[string][]arhiva.KvarPrograma{}
	}
	iz.skokovi[letva] = retci
	return nil
}

// noviSkokoviLetve su retci skokova letve: oni od trenutka od napisani
// iznova, a stariji pregledani zbog vrijednosti koje se noćas ulažu.
func (u *Ulagac) noviSkokoviLetve(letva string, ulaze []ocitanje, od, sada time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	novi, err := u.skokoviLetve(letva, od, sada)
	if err != nil {
		return nil, err
	}
	var ranije []arhiva.KvarPrograma
	for _, k := range stari {
		if !k.Od.Before(od.Add(-pola)) {
			continue
		}
		dijelovi, err := u.sRasponom(k)
		if err != nil {
			return nil, err
		}
		ranije = append(ranije, dijelovi...)
	}
	retci, err := u.pregledani(ranije, ulaze, sada)
	return sloziSkokove(append(retci, novi...)), err
}

// sloziSkokove poreda retke po početku i spoji one koji se dodiruju
// (produlji).
func sloziSkokove(retci []arhiva.KvarPrograma) []arhiva.KvarPrograma {
	slices.SortStableFunc(retci, func(a, b arhiva.KvarPrograma) int { return a.Od.Compare(b.Od) })
	var out []arhiva.KvarPrograma
	for _, k := range retci {
		out = produlji(out, k)
	}
	return out
}

// sRasponom je stari redak skoka kakav se danas piše. Redak službenog niza
// bez raspona izdvajao bi i vrijednost koju služba da poslije, pa dobije
// raspon onoga što stablo sada drži.
func (u *Ulagac) sRasponom(k arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	if k.Najmanje != nil || !arhiva.Sluzbeni(k.Izvor) {
		return []arhiva.KvarPrograma{k}, nil
	}
	var out []arhiva.KvarPrograma
	_, err := arhiva.DijeloviNiza(u.Koren, k, func(t int64, v float64) bool {
		out = append(out, redakSata(ocitanje{letva: k.Letva, izvor: k.Izvor, kad: time.Unix(t, 0)}, k.Velicina, v))
		return false
	})
	return out, err
}

// pregledani su stari retci skokova poslije vrijednosti koje se noćas ulažu.
func (u *Ulagac) pregledani(stari []arhiva.KvarPrograma, ulaze []ocitanje, sada time.Time) ([]arhiva.KvarPrograma, error) {
	var out []arhiva.KvarPrograma
	for _, k := range stari {
		dijelovi, err := u.pregledan(k, stari, ulaze, sada)
		if err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	return out, nil
}

// pregledan je stari redak skoka poslije vrijednosti koje se noćas ulažu u
// njegove sate. O satu kojem se vodostaj promijenio (mijenjaVodostaj) sudi se
// ponovno, pa ispravljen vodostaj uđe u arhivu. Uz isti vodostaj odluka
// ostaje, i kad je dopisana napomena ili promijenjen protok: danas se više ne
// bi dala donijeti, jer su očitanja oko tog sata možda izbrisana iz baze.
// Nova vrijednost sata koji ostaje izdvojen dobije svoj redak, jer je raspon
// starog ne pokriva.
func (u *Ulagac) pregledan(k arhiva.KvarPrograma, stari []arhiva.KvarPrograma, ulaze []ocitanje, sada time.Time) ([]arhiva.KvarPrograma, error) {
	stablo := satiStabla{u: u, od: k.Od, do: *k.Do, nizovi: map[niz]map[int64]float64{}}
	var out []arhiva.KvarPrograma
	var promijenjeni []time.Time
	for _, o := range ulaze {
		if !pokriva(k, o) {
			continue
		}
		mijenja, err := stablo.mijenjaVodostaj(o, stari)
		if err != nil {
			return nil, err
		}
		sat, retci := o.punSat(), retciSkoka(o)
		if mijenja {
			promijenjeni = append(promijenjeni, sat)
			if retci, err = u.skokoviLetve(k.Letva, sat, minVrijeme(sada, sat.AddDate(0, 0, preklop))); err != nil {
				return nil, err
			}
		}
		out = append(out, istogSata(retci, k, sat)...)
	}
	return append(out, izrezi(k, slices.CompactFunc(promijenjeni, time.Time.Equal))...), nil
}

// istogSata su retci istog niza kao k za puni sat.
func istogSata(retci []arhiva.KvarPrograma, k arhiva.KvarPrograma, sat time.Time) []arhiva.KvarPrograma {
	return slices.DeleteFunc(retci, func(r arhiva.KvarPrograma) bool {
		return r.Izvor != k.Izvor || r.Velicina != k.Velicina || !r.Od.Equal(sat.Add(-pola))
	})
}

// izrezi su dijelovi retka koji ostanu kad se iz njega maknu puni sati,
// zadani redom.
func izrezi(k arhiva.KvarPrograma, sati []time.Time) []arhiva.KvarPrograma {
	var out []arhiva.KvarPrograma
	for _, sat := range sati {
		if pocetak := sat.Add(-pola); k.Od.Before(pocetak) {
			prije, do := k, pocetak.Add(-time.Minute)
			prije.Do = &do
			out = append(out, prije)
		}
		k.Od = sat.Add(pola)
	}
	if k.Od.Before(*k.Do) {
		out = append(out, k)
	}
	return out
}

// pokriva javlja je li očitanje s vodostajem iz izvora i razdoblja retka.
func pokriva(k arhiva.KvarPrograma, o ocitanje) bool {
	sat := o.punSat()
	return o.izvor == k.Izvor && o.vodostaj != nil && !sat.Before(k.Od) && !sat.After(*k.Do)
}

// skokoviLetve su retci skokova jedne letve od od do sada, za svako
// očitanje koje prognoza ne bi uzela: njegov niz vodostaja i protok uz njega.
// Drugi izvori istog sata ostaju, svaki prema svojoj vrijednosti.
func (u *Ulagac) skokoviLetve(letva string, od, sada time.Time) ([]arhiva.KvarPrograma, error) {
	sud, err := u.Skokovi(letva, od, sada)
	if err != nil {
		return nil, err
	}
	ocitanja, err := u.ocitanja(letva, od.Add(-pola), sada)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, o := range ocitanjaSata(ocitanja) {
		if !o.punSat().Before(od) && sud.Odbacuje(o.kad, o.upisaniVodostaj()) {
			out = append(out, retciSkoka(o)...)
		}
	}
	return out, nil
}

// retciSkoka su retci jednog očitanja koje prognoza ne uzima: vodostaj i
// protok uz njega.
func retciSkoka(o ocitanje) []arhiva.KvarPrograma {
	var out []arhiva.KvarPrograma
	for _, velicina := range []string{"vodostaj", "protok"} {
		if v := o.vrijednost(velicina); v != nil {
			out = append(out, redakSata(o, velicina, *v))
		}
	}
	return out
}

// redakSata je redak skoka za sat i izvor očitanja i njegovu vrijednost v.
// Pokriva pola sata prije i poslije punog sata, kao i uz kvar. U nizu koji
// drži i službene vrijednosti (arhiva.Sluzbeni) izdvaja samo v, da ona koju
// služba da za isti sat uđe u arhivu. Zato se tamo sati različitih
// vrijednosti ne spajaju u jedan redak.
func redakSata(o ocitanje, velicina string, v float64) arhiva.KvarPrograma {
	sat := o.punSat()
	do := sat.Add(pola - time.Minute)
	k := arhiva.KvarPrograma{Letva: o.letva, Izvor: o.izvor, Velicina: velicina, Od: sat.Add(-pola), Do: &do,
		Napomena: napomenaSkoka, Razlog: arhiva.RazlogSkok}
	if arhiva.Sluzbeni(o.izvor) {
		v = arhiva.KakoUStablu(v)
		k.Najmanje, k.Najvise = &v, &v
	}
	return k.KaoUPopisu()
}

// punSat je puni sat kojem očitanje pripada; ono u pola sata ide idućem.
func (o ocitanje) punSat() time.Time { return o.kad.Add(pola).Truncate(time.Hour) }

// upisaniVodostaj je vodostaj kakav stoji u bazi i kakav uzima prognoza:
// ispravljen po ručnom očitanju, a bez ispravka onaj s uređaja.
func (o ocitanje) upisaniVodostaj() float64 {
	if o.ispravljeno != nil {
		return *o.ispravljeno
	}
	return *o.vodostaj
}

// ocitanjaSata su očitanja s vodostajem po kojima se sudi o satu: kad izvor
// ima očitanje u puni sat, samo ono, jer se samo ono i ulaže (zaUlaganje).
func ocitanjaSata(ocitanja []ocitanje) []ocitanje {
	puni := map[satIzvora]bool{}
	for _, o := range ocitanja {
		if punSat(o.kad) {
			puni[satIzvora{o.izvor, o.kad.Unix()}] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(ocitanja), func(o ocitanje) bool {
		return o.vodostaj == nil || (!punSat(o.kad) && puni[satIzvora{o.izvor, o.punSat().Unix()}])
	})
}
