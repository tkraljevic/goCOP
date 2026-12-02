package prognoza

import (
	"database/sql"
	"fmt"
	"time"

	"gocop/internal/models"
)

// StanjeDana je kako prorjeđivanje vidi jedan dan, za redak dana u
// odjeljku „Ranija prognoza” (plan optimizacije diska, korak 3d)
type StanjeDana struct {
	Izdanja     int  // izdanja toga dana koja su sad u bazi
	Dogadaj     bool // dan je u pojasu nekog događaja; oznaka rukom se ne broji
	NiskaVoda   bool // od dana ostaju četiri izdanja
	Prorijedjen bool // prorjeđivanje je dan već obradilo; obrisana se ne vraćaju
}

// CuvaSeDo je zadnji dan na koji izdanja dana ostaju sva bez obzira na
// događaje i oznaku
func CuvaSeDo(dan time.Time) time.Time { return dan.AddDate(0, 0, DrziSvaIzdanjaDana) }

// StanjeDanaZa čita stanje dana (2006-01-02, naš)
func StanjeDanaZa(db *sql.DB, dan string) (StanjeDana, error) {
	d, err := time.ParseInLocation(time.DateOnly, dan, models.Zagreb)
	if err != nil {
		return StanjeDana{}, fmt.Errorf("stanje dana: %w", err)
	}
	od, do := d.Unix()/3600, d.AddDate(0, 0, 1).Unix()/3600
	var s StanjeDana
	if err := db.QueryRow(`SELECT count(DISTINCT izdano) FROM izdanja WHERE izdano >= ? AND izdano < ?`, od, do).Scan(&s.Izdanja); err != nil {
		return StanjeDana{}, fmt.Errorf("stanje dana: %w", err)
	}
	dokle, err := doklePosla(db, posaoProrjedjivanja)
	if err != nil {
		return StanjeDana{}, err
	}
	s.Prorijedjen = dokle >= od
	if s.Dogadaj, err = uPojasuDogadaja(db, d); err != nil {
		return StanjeDana{}, err
	}
	err = db.QueryRow(`SELECT count(*) > 0 FROM dani_dogadaja WHERE vrsta = ? AND dan = ?`, DogadajNiskaVoda, dan).Scan(&s.NiskaVoda)
	if err != nil {
		return StanjeDana{}, fmt.Errorf("stanje dana: %w", err)
	}
	return s, nil
}

// najsiriPojas je najveći PojasDogadaja: dalje od toga nijedan događaj ne
// čuva dan
const najsiriPojas = 7

// uPojasuDogadaja: neki događaj (osim niske vode i oznake rukom) čuva dan
func uPojasuDogadaja(db *sql.DB, d time.Time) (bool, error) {
	rows, err := db.Query(`SELECT dan, vrsta FROM dani_dogadaja WHERE vrsta NOT IN (?, ?) AND dan BETWEEN ? AND ?`,
		DogadajNiskaVoda, DogadajRucno, d.AddDate(0, 0, -najsiriPojas).Format(time.DateOnly), d.AddDate(0, 0, najsiriPojas).Format(time.DateOnly))
	if err != nil {
		return false, fmt.Errorf("stanje dana: %w", err)
	}
	defer rows.Close()
	cuva := false
	for rows.Next() {
		var dan, vrsta string
		if err := rows.Scan(&dan, &vrsta); err != nil {
			return false, err
		}
		cuva = cuva || unutarPojasa(d, dan, PojasDogadaja(vrsta))
	}
	return cuva, rows.Err()
}

// unutarPojasa: dan događaja je najviše pojas dana od d
func unutarPojasa(d time.Time, dan string, pojas int) bool {
	e, err := time.ParseInLocation(time.DateOnly, dan, models.Zagreb)
	if err != nil {
		return false // dan koji nije datum ne čuva ništa; ne zapisuje ga ovaj program
	}
	for i := -pojas; i <= pojas; i++ {
		if d.AddDate(0, 0, i).Equal(e) {
			return true
		}
	}
	return false
}
