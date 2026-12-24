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
// se prije upisa u stablo, jer se nova vrijednost uspoređuje s onom koju
// stablo još drži. Kad se registar, granica ili prag letve ne daju pročitati,
// krive vrijednosti te noći ne bi bile u popisu, pa se letva tada ne ulaže
// nego čeka iduću noć.
//
// Zadnjih DanaKvarova dana piše se iznova, jer se odluka smije promijeniti:
// vrijednost koja je noćas čekala iduće očitanje sutra je potvrđena, pa se
// sat vrati u arhivu. Stariji retci ostaju, osim sati kojima je vodostaj
// poslije promijenjen (pregledan), a stari sat bez retka dobije ga kad mu
// novi vodostaj nije dobar (skokoviPromijenjenih). Popis koji se ne da
// pročitati ne piše se iznova (popisiKvarove), pa se skokovi ni ne računaju.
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
// iznova, stariji pregledani zbog vrijednosti koje se noćas ulažu, i stari
// sati bez retka kojima se vodostaj noćas promijenio na krivi.
func (u *Ulagac) noviSkokoviLetve(letva string, ulaze []ocitanje, od, sada time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	novi, err := u.skokoviLetve(letva, od, sada, func(o ocitanje) bool { return !o.punSat().Before(od) })
	if err != nil {
		return nil, err
	}
	ranije := slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return !k.Od.Before(od.Add(-pola)) })
	retci, err := u.pregledani(ranije, ulaze, sada)
	if err != nil {
		return nil, err
	}
	promijenjeni, err := u.skokoviPromijenjenih(letva, bezRetkaSkoka(ulaze, ranije, od), sada)
	return sloziSkokove(slices.Concat(retci, novi, promijenjeni)), err
}

// bezRetkaSkoka su očitanja s vodostajem iz sati prije trenutka od koja ne
// pokriva nijedan redak skoka.
func bezRetkaSkoka(ulaze []ocitanje, retci []arhiva.KvarPrograma, od time.Time) []ocitanje {
	return slices.DeleteFunc(slices.Clone(ulaze), func(o ocitanje) bool {
		return o.vodostaj == nil || !o.punSat().Before(od) || slices.ContainsFunc(retci, func(k arhiva.KvarPrograma) bool { return pokriva(k, o) })
	})
}

// skokoviPromijenjenih su retci skokova za stara očitanja bez retka. Sudi se
// samo o onima kojima se vodostaj razlikuje od onoga u stablu: dobar sat koji
// je izvor poslije promijenio u krivi ne smije ući u arhivu, a o
// nepromijenjenom je već presuđeno.
func (u *Ulagac) skokoviPromijenjenih(letva string, ocitanja []ocitanje, sada time.Time) ([]arhiva.KvarPrograma, error) {
	if len(ocitanja) == 0 {
		return nil, nil
	}
	poVremenu := func(a, b ocitanje) int { return a.kad.Compare(b.kad) }
	od, do := slices.MinFunc(ocitanja, poVremenu).punSat(), slices.MaxFunc(ocitanja, poVremenu).punSat()
	stablo := satiStabla{u: u, od: od.Add(-pola), do: do.Add(pola), nizovi: map[niz]map[int64]float64{}}
	promijenjeni := map[satIzvora]bool{}
	for _, o := range ocitanja {
		mijenja, _, err := stablo.drukcijiVodostaj(o)
		if err != nil {
			return nil, err
		}
		if mijenja {
			promijenjeni[o.satIzvora()] = true
		}
	}
	if len(promijenjeni) == 0 {
		return nil, nil
	}
	return u.skokoviLetve(letva, od, minVrijeme(sada, do.AddDate(0, 0, preklop)), func(o ocitanje) bool { return promijenjeni[o.satIzvora()] })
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
// Sat koji ostaje izdvojen dobije retke za obje svoje vrijednosti: novu
// raspon starog retka ne pokriva, a protok je mogao stići tek noćas. Retci
// koji se ponove spoje se poslije (sloziSkokove).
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
			retci, err = u.skokoviLetve(k.Letva, sat, minVrijeme(sada, sat.AddDate(0, 0, preklop)), func(x ocitanje) bool { return x.satIzvora() == o.satIzvora() })
			if err != nil {
				return nil, err
			}
		}
		out = append(out, retci...)
	}
	return append(out, izrezi(k, slices.CompactFunc(promijenjeni, time.Time.Equal))...), nil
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

// skokoviLetve su retci skokova jedne letve od od do sada, za očitanja za
// koja uzmi javlja istinu i koja prognoza ne bi uzela: njihov niz vodostaja i
// protok uz njega. Drugi izvori istog sata ostaju, svaki prema svojoj
// vrijednosti.
func (u *Ulagac) skokoviLetve(letva string, od, sada time.Time, uzmi func(ocitanje) bool) ([]arhiva.KvarPrograma, error) {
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
		if uzmi(o) && sud.Odbacuje(o.kad, o.upisaniVodostaj()) {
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

// satIzvora je puni sat očitanja i njegov izvor.
func (o ocitanje) satIzvora() satIzvora { return satIzvora{o.izvor, o.punSat().Unix()} }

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
		return o.vodostaj == nil || (!punSat(o.kad) && puni[o.satIzvora()])
	})
}
