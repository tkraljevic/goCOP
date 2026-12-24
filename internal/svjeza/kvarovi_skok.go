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
// poslije ispravljeno (bezIspravljenih). Kad se popis ne da pročitati, ni ne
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
// iznova, a stariji pregledani zbog ispravljenih očitanja.
func (u *Ulagac) noviSkokoviLetve(letva string, ulaze []ocitanje, od, sada time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	novi, err := u.skokoviLetve(letva, od, sada)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, k := range stari {
		if !k.Od.Before(od.Add(-pola)) {
			continue
		}
		dijelovi, err := u.bezIspravljenih(k, ulaze, sada)
		if err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	for _, k := range novi {
		out = produlji(out, k)
	}
	return out, nil
}

// bezIspravljenih su dijelovi starog retka skoka bez sati za koje se noćas
// ulaže drugi vodostaj (promijenjeniSati), a prognoza ga uzima. Bez toga bi
// ispravljen vodostaj ostao izvan arhive.
func (u *Ulagac) bezIspravljenih(k arhiva.KvarPrograma, ulaze []ocitanje, sada time.Time) ([]arhiva.KvarPrograma, error) {
	sati, err := u.promijenjeniSati(k, ulaze)
	if err != nil {
		return nil, err
	}
	var uzima []time.Time
	for _, sat := range sati {
		skokovi, err := u.skokoviLetve(k.Letva, sat, minVrijeme(sada, sat.AddDate(0, 0, preklop)))
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(skokovi, func(s arhiva.KvarPrograma) bool {
			return s.Izvor == k.Izvor && s.Velicina == k.Velicina && s.Od.Equal(sat.Add(-pola))
		}) {
			uzima = append(uzima, sat)
		}
	}
	return izrezi(k, uzima), nil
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

// promijenjeniSati su puni sati retka za koje se noćas ulaže drukčiji
// vodostaj od onoga koji stablo već drži (mijenjaVodostaj), ili u kojima
// stablo drži službenu vrijednost. Ostali se ne pregledavaju ponovno: uz isti
// vodostaj, a dopisanu napomenu, odluka mora ostati ista, a danas se više ne
// bi dala donijeti, jer su očitanja oko tog sata možda izbrisana iz baze.
func (u *Ulagac) promijenjeniSati(k arhiva.KvarPrograma, ulaze []ocitanje) ([]time.Time, error) {
	stablo := satiStabla{u: u, od: k.Od, do: *k.Do, nizovi: map[niz]map[int64]float64{}}
	var out []time.Time
	for _, o := range ulaze {
		if !pokriva(k, o) {
			continue
		}
		pregled, err := stablo.trebaPregled(o, k.Velicina)
		if err != nil {
			return nil, err
		}
		if pregled {
			out = append(out, o.punSat())
		}
	}
	return slices.CompactFunc(out, time.Time.Equal), nil
}

// pokriva javlja je li očitanje s vodostajem iz izvora i razdoblja retka.
func pokriva(k arhiva.KvarPrograma, o ocitanje) bool {
	sat := o.punSat()
	return o.izvor == k.Izvor && o.vodostaj != nil && !sat.Before(k.Od) && !sat.After(*k.Do)
}

// skokoviLetve su retci skokova jedne letve od od do sada, za svako
// očitanje koje prognoza ne bi uzela: njegov niz vodostaja i protok uz njega.
// Drugi izvori istog sata ostaju, svaki prema svojoj vrijednosti, a ostaje i
// uvezena službena vrijednost koju stablo drži umjesto tog očitanja. Redak
// pokriva pola sata prije i poslije punog sata, kao i uz kvar.
func (u *Ulagac) skokoviLetve(letva string, od, sada time.Time) ([]arhiva.KvarPrograma, error) {
	sud, err := u.Skokovi(letva, od, sada)
	if err != nil {
		return nil, err
	}
	ocitanja, err := u.ocitanja(letva, od.Add(-pola), sada)
	if err != nil {
		return nil, err
	}
	stablo := satiStabla{u: u, od: od.Add(-pola), do: sada, nizovi: map[niz]map[int64]float64{}}
	var out []arhiva.KvarPrograma
	for _, o := range ocitanjaSata(ocitanja) {
		if o.punSat().Before(od) || !sud.Odbacuje(o.kad, o.upisaniVodostaj()) {
			continue
		}
		retci, err := retciSkoka(o, stablo)
		if err != nil {
			return nil, err
		}
		out = append(out, retci...)
	}
	return out, nil
}

// retciSkoka su retci jednog očitanja koje prognoza ne uzima: vodostaj i
// protok uz njega, osim onoga umjesto kojeg stablo drži službenu vrijednost.
func retciSkoka(o ocitanje, stablo satiStabla) ([]arhiva.KvarPrograma, error) {
	sat := o.punSat()
	do := sat.Add(pola - time.Minute)
	var out []arhiva.KvarPrograma
	for _, velicina := range []string{"vodostaj", "protok"} {
		if o.vrijednost(velicina) == nil {
			continue
		}
		sluzbena, err := stablo.drziSluzbenu(o, velicina)
		if err != nil {
			return nil, err
		}
		if !sluzbena {
			out = append(out, arhiva.KvarPrograma{Letva: o.letva, Izvor: o.izvor, Velicina: velicina, Od: sat.Add(-pola), Do: &do,
				Napomena: napomenaSkoka, Razlog: arhiva.RazlogSkok}.KaoUPopisu())
		}
	}
	return out, nil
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
