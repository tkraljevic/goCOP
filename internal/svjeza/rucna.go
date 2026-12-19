package svjeza

import (
	"fmt"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// IzvorRucnog je arhivski izvor ručnih očitanja s letve, isti pod kojim ih
// ulaže i pospremanje (ulaganje.IzvorRucnog).
const IzvorRucnog = "cop-rucno"

// prepisRucnih je koliko se dana unatrag ručna očitanja svaki put iznova
// upisuju: tako u arhivu stigne i ispravak ili brisanje ručnog očitanja iz
// tih dana. Pospremanje ručno očitanje mlađe od toga ne briše iz baze
// (ulaganje.NeZaboravljajRucnoDana), pa ga prepis ne može izgubiti.
const prepisRucnih = 12

// uloziRucna upiše ručna očitanja vodostaja letve pod IzvorRucnog: prvi put
// sva starija iz baze, a zatim svaki put iznova zadnjih prepisRucnih dana do
// kraja. Ulažu se onakva kakva su očitana na letvi, bez sumnjivih i
// preračunatih, bez obzira jesu li već uložena pospremanjem. Niz koji u
// stablu nema datoteku, a arhiva ga drži, ne dira se (prepisujeSe).
func (u *Ulagac) uloziRucna(sliv, letva string, kraj, sada time.Time, iz *Ishod, ostaci *error) error {
	kljuc := letva + "/" + IzvorRucnog
	prepis := kraj.AddDate(0, 0, -prepisRucnih)
	od, err := u.odRucnih(kljuc, prepis)
	if err != nil {
		return err
	}
	rucna, err := u.rucna(letva, od, kraj)
	if err != nil {
		return err
	}
	if ide, err := u.prepisujeSe(sliv, niz{letva, IzvorRucnog, "vodostaj"}, rucna, iz); err != nil || !ide {
		return err
	}
	if err := u.upisiRucna(sliv, letva, prepis, kraj, rucna, ostaci); err != nil {
		return fmt.Errorf("%s/vodostaj: %w", IzvorRucnog, err)
	}
	_, err = u.Baza.Exec(`INSERT OR IGNORE INTO svjeza_starije (kljuc, ulozeno) VALUES (?, ?)`, kljuc, sada.Unix())
	return err
}

// odRucnih je prvi trenutak ručnih očitanja koji se ulaže: prvi put sve što
// baza ima, a poslije od trenutka prepis.
func (u *Ulagac) odRucnih(kljuc string, prepis time.Time) (time.Time, error) {
	var ulozena int
	if err := u.Baza.QueryRow(`SELECT count(*) FROM svjeza_starije WHERE kljuc = ?`, kljuc).Scan(&ulozena); err != nil {
		return prepis, err
	}
	if ulozena > 0 {
		return prepis, nil
	}
	return time.Unix(0, 0).UTC(), nil
}

// upisiRucna dopuni stablo ručnim očitanjima prije trenutka prepis, a od
// njega do kraja niz prepiše.
func (u *Ulagac) upisiRucna(sliv, letva string, prepis, kraj time.Time, rucna []arhiva.Redak, ostaci *error) error {
	starija, zadnja := razdvojiRucna(rucna, prepis)
	if len(starija) > 0 {
		_, err := arhiva.Dopuni(u.Koren, sliv, letva, IzvorRucnog, "vodostaj", "satni", starija)
		if err = arhiva.SkupiOstatak(err, ostaci); err != nil {
			return err
		}
	}
	err := arhiva.PrepisiRazdoblje(u.Koren, sliv, letva, IzvorRucnog, "vodostaj", "satni", prepis.UTC(), kraj.UTC(), zadnja)
	return arhiva.SkupiOstatak(err, ostaci)
}

// rucna su ručna očitanja vodostaja letve od trenutka od do kraja, redom
// mjerenja: izvor RUČNO, bez sumnjivih i preračunatih (kao pri pospremanju,
// ulaganje.razvrstaj), bilo da su već uložena ili ne.
func (u *Ulagac) rucna(letva string, od, kraj time.Time) ([]arhiva.Redak, error) {
	r, err := u.Baza.Query(`SELECT r.measured_at, r.level_cm FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.quality NOT IN (?, ?) AND r.level_cm IS NOT NULL
			AND r.measured_at >= ? AND r.measured_at < ?
		ORDER BY r.measured_at`,
		letva, models.ReadingSourceManual, models.QualityUncertain, models.QualityReconstructed, od.UTC(), kraj.UTC())
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []arhiva.Redak
	for r.Next() {
		var kad time.Time
		var cm float64
		if err := r.Scan(&kad, &cm); err != nil {
			return nil, err
		}
		if arhiva.MogucaVrijednost("vodostaj", cm) {
			out = append(out, arhiva.Redak{Vrijeme: kad.UTC(), Vrijednost: cm})
		}
	}
	return out, r.Err()
}

// razdvojiRucna dijeli ručna očitanja na ona prije trenutka prepis i ona od
// njega.
func razdvojiRucna(rucna []arhiva.Redak, prepis time.Time) (starija, zadnja []arhiva.Redak) {
	for _, r := range rucna {
		if r.Vrijeme.Before(prepis) {
			starija = append(starija, r)
		} else {
			zadnja = append(zadnja, r)
		}
	}
	return starija, zadnja
}
