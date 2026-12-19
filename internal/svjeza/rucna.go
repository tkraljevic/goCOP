package svjeza

import (
	"database/sql"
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
// starost. Iz stabla miče samo retke koje je svježa sama upisala
// (svjeza_rucna), a u bazi ih više nema, i to samo zadnjih prepisRucnih
// dana; retke iz pospremanja i uvoza ne dira. Niz koji u stablu nema
// datoteku, a arhiva ga drži, ne dira se. Javlja je li promijenila stablo.
func (u *Ulagac) uloziRucna(sliv, letva string, kraj time.Time, iz *Ishod, ostaci *error) (bool, error) {
	rucna, err := u.rucna(letva, kraj)
	if err != nil {
		return false, err
	}
	upisana, err := u.upisanaRucna(letva)
	if err != nil {
		return false, err
	}
	p := promjeneRucnih(rucna, upisana, kraj.AddDate(0, 0, -prepisRucnih), kraj)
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
// upisala. Upisano kojeg u bazi više nema miče se iz stabla samo od
// trenutka prepis do kraja; starije se samo zaboravlja.
func promjeneRucnih(rucna, upisana map[int64]float64, prepis, kraj time.Time) rucnaPromjene {
	p := rucnaPromjene{upisi: noviRucni(rucna, upisana)}
	for t := range upisana {
		switch _, ima := rucna[t]; {
		case ima || t >= kraj.Unix():
		case t >= prepis.Unix():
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

// rucna su ručna očitanja vodostaja letve prije kraja, po trenutku:
// izvor RUČNO, bez sumnjivih i preračunatih (kao pri pospremanju,
// ulaganje.razvrstaj), bilo da su već uložena ili ne. Kad dva stoje u
// istom trenutku, vrijedi zadnje upisano.
func (u *Ulagac) rucna(letva string, kraj time.Time) (map[int64]float64, error) {
	r, err := u.Baza.Query(`SELECT r.measured_at, r.level_cm FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.quality NOT IN (?, ?) AND r.level_cm IS NOT NULL AND r.measured_at < ?
		ORDER BY r.measured_at, r.updated_at, r.id`,
		letva, models.ReadingSourceManual, models.QualityUncertain, models.QualityReconstructed, kraj.UTC())
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[int64]float64{}
	for r.Next() {
		var kad time.Time
		var cm float64
		if err := r.Scan(&kad, &cm); err != nil {
			return nil, err
		}
		if arhiva.MogucaVrijednost("vodostaj", cm) {
			out[kad.Unix()] = cm
		}
	}
	return out, r.Err()
}

// upisanaRucna su ručna očitanja letve koja je svježa upisala u stablo.
func (u *Ulagac) upisanaRucna(letva string) (map[int64]float64, error) {
	r, err := u.Baza.Query(`SELECT trenutak, vrijednost FROM svjeza_rucna WHERE letva = ?`, letva)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[int64]float64{}
	for r.Next() {
		var t int64
		var v float64
		if err := r.Scan(&t, &v); err != nil {
			return nil, err
		}
		out[t] = v
	}
	return out, r.Err()
}

// zapamtiRucna upiše u popis upisanih ono što je svježa upisala u stablo, a
// makne ono što je maknula ili zaboravila.
func (u *Ulagac) zapamtiRucna(letva string, p rucnaPromjene) error {
	if len(p.upisi)+len(p.makni)+len(p.zaboravi) == 0 {
		return nil
	}
	tx, err := u.Baza.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // nakon Commit ne radi ništa
	for _, r := range p.upisi {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO svjeza_rucna (letva, trenutak, vrijednost) VALUES (?, ?, ?)`,
			letva, r.Vrijeme.Unix(), r.Vrijednost); err != nil {
			return err
		}
	}
	if err := makniUpisana(tx, letva, slices.Concat(p.makni, p.zaboravi)); err != nil {
		return err
	}
	return tx.Commit()
}

// makniUpisana makne trenutke iz popisa upisanih ručnih očitanja letve.
func makniUpisana(tx *sql.Tx, letva string, trenuci []int64) error {
	for _, t := range trenuci {
		if _, err := tx.Exec(`DELETE FROM svjeza_rucna WHERE letva = ? AND trenutak = ?`, letva, t); err != nil {
			return err
		}
	}
	return nil
}

// uloziSamoRucne uloži ručna očitanja letava koje nemaju živi izvor (zive),
// a mapu u stablu već imaju; letvi bez mape mapu ne pravi, nego je samo
// broji (Ishod.RucneBezMape). Obilazi i letvu kojoj su sva ručna obrisana,
// a svježa ih je upisala, da ih makne. Letva s greškom ide u
// Ishod.Preskocene.
func (u *Ulagac) uloziSamoRucne(stablo map[string]string, zive []string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	letve, err := stupac(u.Baza, `SELECT s.code FROM readings r JOIN stations s ON s.id = r.station_id WHERE r.source = ?
		UNION SELECT letva FROM svjeza_rucna ORDER BY 1`, models.ReadingSourceManual)
	if err != nil {
		return err
	}
	for _, letva := range letve {
		switch sliv := stablo[letva]; {
		case slices.Contains(zive, letva):
		case sliv == "":
			iz.RucneBezMape = append(iz.RucneBezMape, letva)
		default:
			if err := u.uloziSamoRucnu(letva, sliv, kraj, sada, iz, ostaci); err != nil {
				iz.Preskocene = append(iz.Preskocene, Preskok{Kljuc: letva, Greska: err})
			}
		}
	}
	return nil
}

// uloziSamoRucnu uloži ručna očitanja letve bez živog izvora i zabilježi
// letvu za gradnju i paket samo kad se stablo promijenilo.
func (u *Ulagac) uloziSamoRucnu(letva, sliv string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	promijenjeno, err := u.uloziRucna(sliv, letva, kraj, iz, ostaci)
	if err != nil || !promijenjeno {
		return err
	}
	return u.zabiljezi(iz, letva, VrstaLetva, kraj, sada, false)
}
