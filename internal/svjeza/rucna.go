package svjeza

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// IzvorRucnog je arhivski izvor ručnih očitanja s letve, isti pod kojim ih
// ulaže i pospremanje (ulaganje.IzvorRucnog).
const IzvorRucnog = "cop-rucno"

// prepisRucnih je koliko dana unatrag svježa iz stabla miče ručno očitanje
// koje je sama upisala, a u bazi ga više nema (obrisano u programu ili
// premješteno na drugo vrijeme). Pospremanje ručno očitanje mlađe od toga
// ne briše iz baze (ulaganje.NeZaboravljajRucnoDana), pa svježa ne može
// maknuti ono što je samo pospremljeno.
const prepisRucnih = 12

// rucnaPromjene su ručna očitanja letve koja treba upisati u stablo (nova
// i ispravljena), trenuci koje treba maknuti iz stabla i trenuci koje
// popis upisanih zaboravlja, a stablo ih zadrži.
type rucnaPromjene struct {
	upisi    []arhiva.Redak
	makni    []int64
	zaboravi []int64
}

// mijenjaStablo javlja hoće li se stablo promijeniti.
func (p rucnaPromjene) mijenjaStablo() bool { return len(p.upisi)+len(p.makni) > 0 }

// uloziRucna upiše u stablo ručna očitanja vodostaja letve, onakva kakva
// su očitana: svako novo ili ispravljeno očitanje iz baze, bez obzira na
// starost. Iz stabla miče samo retke koje je svježa sama upisala (popis
// upisanih, rucna_popis.go): one kojih u bazi više nema samo zadnjih
// prepisRucnih dana, a one koje su u bazi, a više ne ulaze (rucnaUBazi),
// bez obzira na starost. Retke iz pospremanja i uvoza ne dira. Niz koji u
// stablu nema datoteku, a arhiva ga drži, ne dira se. Javlja je li
// promijenila stablo.
func (u *Ulagac) uloziRucna(sliv, letva string, kraj time.Time, iz *Ishod, ostaci *error) (bool, error) {
	rucna, err := u.rucna(letva, kraj)
	if err != nil {
		return false, err
	}
	p := promjeneRucnih(rucna, citajPopisRucnih(u.Koren)[letva], kraj.AddDate(0, 0, -prepisRucnih), kraj)
	if !p.mijenjaStablo() {
		return false, u.zapamtiRucna(letva, p)
	}
	vrsta, ide, err := u.nizRucnih(sliv, letva, p, iz)
	if err != nil || !ide {
		return false, err
	}
	if err := u.upisiRucna(sliv, letva, vrsta, p, ostaci); err != nil {
		return false, fmt.Errorf("%s/vodostaj: %w", IzvorRucnog, err)
	}
	return true, u.zapamtiRucna(letva, p)
}

// promjeneRucnih uspoređuje ručna očitanja iz baze s onima koje je svježa
// upisala. Upisano koje je u bazi, a više ne ulazi, miče se iz stabla uvijek.
// Upisano kojeg u bazi više nema miče se samo od trenutka prepis do kraja;
// starije se samo zaboravlja.
func promjeneRucnih(rucna rucnaUBazi, upisana map[int64]float64, prepis, kraj time.Time) rucnaPromjene {
	p := rucnaPromjene{upisi: noviRucni(rucna.vrijede, upisana)}
	for t := range upisana {
		switch _, ima := rucna.vrijede[t]; {
		case ima || t >= kraj.Unix():
		case rucna.iskljucena[t] || t >= prepis.Unix():
			p.makni = append(p.makni, t)
		default:
			p.zaboravi = append(p.zaboravi, t)
		}
	}
	slices.Sort(p.makni)
	return p
}

// noviRucni su ručna očitanja iz baze kojih u popisu upisanih nema ili
// imaju drugu vrijednost, po vremenu.
func noviRucni(rucna, upisana map[int64]float64) []arhiva.Redak {
	var out []arhiva.Redak
	for t, v := range rucna {
		if s, ok := upisana[t]; !ok || s != v {
			out = append(out, arhiva.Redak{Vrijeme: time.Unix(t, 0).UTC(), Vrijednost: v})
		}
	}
	slices.SortFunc(out, func(a, b arhiva.Redak) int { return a.Vrijeme.Compare(b.Vrijeme) })
	return out
}

// nizRucnih je vrsta ručnog niza letve u stablu i smije li se u njega
// pisati. Vrijedi zatečena vrsta, kao pri pospremanju, da ne nastanu dva
// niza; bez datoteke u stablu satni. Niz koji u stablu nema datoteku, a
// arhiva ga drži, ne dira se (Ishod.Zateceni).
func (u *Ulagac) nizRucnih(sliv, letva string, p rucnaPromjene, iz *Ishod) (string, bool, error) {
	vrste, err := vrsteUStablu(u.Koren, sliv, letva, IzvorRucnog)
	if err != nil || len(vrste) > 0 {
		return prvaVrsta(vrste), err == nil, err
	}
	if len(p.upisi) == 0 || u.Arhiva == nil {
		return "satni", true, nil
	}
	var drzi bool
	if err := u.Arhiva.QueryRow(`SELECT EXISTS (SELECT 1 FROM nizovi WHERE letva = ? AND izvor = ? AND velicina = 'vodostaj')`,
		letva, IzvorRucnog).Scan(&drzi); err != nil {
		return "", false, err
	}
	if drzi {
		iz.Zateceni = append(iz.Zateceni, letva+" "+IzvorRucnog+"/vodostaj")
	}
	return "satni", !drzi, nil
}

// vrsteUStablu su vrste vodostaja izvora koje letva ima u stablu, po imenu
// datoteke (<letva>_<izvor>_vodostaj_<vrsta>_<razdoblje>.csv).
func vrsteUStablu(koren, sliv, letva, izvor string) ([]string, error) {
	prefiks := strings.Join([]string{letva, izvor, "vodostaj"}, "_") + "_"
	puts, err := filepath.Glob(filepath.Join(koren, sliv, letva, prefiks+"*_*.csv"))
	var vrste []string
	for _, put := range puts {
		vrsta, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(put), prefiks), "_")
		if !slices.Contains(vrste, vrsta) {
			vrste = append(vrste, vrsta)
		}
	}
	return vrste, err
}

// prvaVrsta je satni kad ga letva ima, a inače prva zatečena vrsta.
func prvaVrsta(vrste []string) string {
	if len(vrste) == 0 || slices.Contains(vrste, "satni") {
		return "satni"
	}
	slices.Sort(vrste)
	return vrste[0]
}

// upisiRucna dopuni ručni niz novim i ispravljenim očitanjima, pa iz njega
// makne očitanja kojih u bazi više nema.
func (u *Ulagac) upisiRucna(sliv, letva, vrsta string, p rucnaPromjene, ostaci *error) error {
	if len(p.upisi) > 0 {
		_, err := arhiva.Dopuni(u.Koren, sliv, letva, IzvorRucnog, "vodostaj", vrsta, p.upisi)
		if err = arhiva.SkupiOstatak(err, ostaci); err != nil {
			return err
		}
	}
	if len(p.makni) == 0 {
		return nil
	}
	trenuci := make([]time.Time, len(p.makni))
	for i, t := range p.makni {
		trenuci[i] = time.Unix(t, 0).UTC()
	}
	err := arhiva.MakniRetke(u.Koren, sliv, letva, IzvorRucnog, "vodostaj", vrsta, trenuci)
	return arhiva.SkupiOstatak(err, ostaci)
}

// rucnaUBazi su ručna očitanja vodostaja letve u bazi: ona koja ulaze u
// arhivu (vrijede, po trenutku) i trenuci očitanja koja su u bazi, a ne
// ulaze (iskljucena, ulaziURucni). Kad dva stoje u istom trenutku, vrijedi
// zadnje upisano.
type rucnaUBazi struct {
	vrijede    map[int64]float64
	iskljucena map[int64]bool
}

// dodaj upiše očitanje iz trenutka t; ono zamjenjuje ranije upisano.
func (b rucnaUBazi) dodaj(t int64, cm float64, ulazi bool) {
	if ulazi {
		b.vrijede[t] = cm
		delete(b.iskljucena, t)
		return
	}
	delete(b.vrijede, t)
	b.iskljucena[t] = true
}

// ulaziURucni javlja ide li ručno očitanje u arhivu: samo stvarno očitanje
// s letve. Ne ide sumnjivo ni preračunato (kao pri pospremanju,
// ulaganje.razvrstaj), ni očitanje uz koje je bilješka „procjena”,
// „nepouzdano”, „voda preko letve” ili „letva na suhom”
// (ArhivaBiljeska.Pouzdana), ni vrijednost koja ne može biti vodostaj.
func ulaziURucni(kvaliteta, vrsta string, cm float64) bool {
	return kvaliteta != models.QualityUncertain && kvaliteta != models.QualityReconstructed &&
		models.ArhivaBiljeska{Vrsta: vrsta}.Pouzdana() && arhiva.MogucaVrijednost("vodostaj", cm)
}

// rucna su ručna očitanja vodostaja letve prije kraja (rucnaUBazi), izvor
// RUČNO, bilo da su već uložena ili ne. Ručno bez vodostaja ne broji se.
func (u *Ulagac) rucna(letva string, kraj time.Time) (rucnaUBazi, error) {
	out := rucnaUBazi{vrijede: map[int64]float64{}, iskljucena: map[int64]bool{}}
	r, err := u.Baza.Query(`SELECT r.measured_at, r.level_cm, r.quality, r.vrsta_biljeske
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.level_cm IS NOT NULL AND r.measured_at < ?
		ORDER BY r.measured_at, r.updated_at, r.id`, letva, models.ReadingSourceManual, kraj.UTC())
	if err != nil {
		return out, err
	}
	defer r.Close()
	for r.Next() {
		var kad time.Time
		var cm float64
		var kvaliteta, vrsta string
		if err := r.Scan(&kad, &cm, &kvaliteta, &vrsta); err != nil {
			return out, err
		}
		out.dodaj(kad.Unix(), cm, ulaziURucni(kvaliteta, vrsta, cm))
	}
	return out, r.Err()
}

// zapamtiRucna upiše u popis upisanih ono što je svježa upisala u stablo, a
// makne ono što je maknula ili zaboravila.
func (u *Ulagac) zapamtiRucna(letva string, p rucnaPromjene) error {
	if len(p.upisi)+len(p.makni)+len(p.zaboravi) == 0 {
		return nil
	}
	popis := citajPopisRucnih(u.Koren)
	for _, r := range p.upisi {
		popis.upisi(letva, r.Vrijeme.Unix(), r.Vrijednost)
	}
	for _, t := range slices.Concat(p.makni, p.zaboravi) {
		delete(popis[letva], t)
	}
	if len(popis[letva]) == 0 {
		delete(popis, letva)
	}
	return popis.zapisi(u.Koren)
}

// uloziSamoRucne uloži ručna očitanja letava koje ulaganje živih izvora
// nije obradilo (obradjene): letve bez živog izvora, i letve čiji mjerni
// uređaj od zadnjeg ulaganja nije javio ništa, pa ispravak ili bilješka uz
// ručno ne čeka da se uređaj vrati. Letvi bez mape mapu ne pravi, nego je
// samo broji (Ishod.RucneBezMape), osim letve sa živim izvorom (zive), kojoj
// mapu pravi ulaganje uređaja. Obilazi i letvu kojoj su sva ručna obrisana,
// a svježa ih je upisala, da ih makne. Letva s greškom ide u
// Ishod.Preskocene, a greška pri izboru letava u ostaci, da ulaganje
// oborinskih točaka ide dalje.
func (u *Ulagac) uloziSamoRucne(stablo map[string]string, zive, obradjene []string, kraj, sada time.Time, iz *Ishod, ostaci *error) {
	letve, err := u.letveSRucnima()
	if err != nil {
		*ostaci = errors.Join(*ostaci, fmt.Errorf("letve sa samo ručnim očitanjima: %w", err))
		return
	}
	for _, letva := range letve {
		if slices.Contains(obradjene, letva) {
			continue
		}
		if err := u.uloziSamoRucnu(letva, stablo[letva], slices.Contains(zive, letva), kraj, sada, iz, ostaci); err != nil {
			iz.Preskocene = append(iz.Preskocene, Preskok{Kljuc: letva, Greska: err})
		}
	}
}

// obradjene su letve koje je ulaganje živih izvora već obradilo: uložene,
// s njihovim ručnim očitanjima, i preskočene zbog greške.
func obradjene(iz *Ishod) []string {
	out := slices.Clone(iz.Letve)
	for _, p := range iz.Preskocene {
		out = append(out, p.Kljuc)
	}
	return out
}

// letveSRucnima su letve koje u bazi imaju ručna očitanja ili ih ima popis
// upisanih, redom.
func (u *Ulagac) letveSRucnima() ([]string, error) {
	letve, err := stupac(u.Baza, `SELECT DISTINCT s.code FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.source = ?`, models.ReadingSourceManual)
	for letva := range citajPopisRucnih(u.Koren) {
		if !slices.Contains(letve, letva) {
			letve = append(letve, letva)
		}
	}
	slices.Sort(letve)
	return letve, err
}

// uloziSamoRucnu uloži ručna očitanja letve koju ulaganje živih izvora nije
// obradilo i zabilježi letvu za gradnju i paket samo kad se stablo
// promijenilo. Letvu bez mape (sliv) samo broji, a letvu sa živim izvorom
// (ziva) bez mape preskoči.
func (u *Ulagac) uloziSamoRucnu(letva, sliv string, ziva bool, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	switch {
	case sliv == "" && !ziva:
		iz.RucneBezMape = append(iz.RucneBezMape, letva)
		return nil
	case sliv == "":
		return nil
	}
	promijenjeno, err := u.uloziRucna(sliv, letva, kraj, iz, ostaci)
	if err != nil || !promijenjeno {
		return err
	}
	return u.zabiljezi(iz, letva, VrstaLetva, kraj, sada, false)
}
