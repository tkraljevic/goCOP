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
	pojas, args := pojasPoVrsti()
	args = append([]any{DogadajNiskaVoda, DogadajRucno, dan}, args...)
	args = append(args, DogadajNiskaVoda, dan, d.AddDate(0, 0, -najsiriPojas).Format(time.DateOnly), d.AddDate(0, 0, najsiriPojas).Format(time.DateOnly))
	err = db.QueryRow(`SELECT coalesce(max(vrsta NOT IN (?, ?) AND abs(julianday(dan) - julianday(?)) <= `+pojas+`), 0),
		coalesce(max(vrsta = ? AND dan = ?), 0) FROM dani_dogadaja WHERE dan BETWEEN ? AND ?`, args...).Scan(&s.Dogadaj, &s.NiskaVoda)
	if err != nil {
		return StanjeDana{}, fmt.Errorf("stanje dana: %w", err)
	}
	return s, nil
}

// najsiriPojas je najveći PojasDogadaja: dalje od toga nijedan događaj ne
// čuva dan
const najsiriPojas = 7

// pojasPoVrsti je izraz CASE s pojasom (PojasDogadaja) svake poznate vrste
// događaja i njegovi parametri; nepoznata vrsta dobiva pojas prazne
func pojasPoVrsti() (string, []any) {
	izraz, args := "CASE vrsta", []any{}
	for _, v := range []string{DogadajObrana, DogadajAkt, DogadajPrag, DogadajPrognozaPraga, DogadajPorast} {
		izraz += " WHEN ? THEN ?"
		args = append(args, v, PojasDogadaja(v))
	}
	return izraz + " ELSE ? END", append(args, PojasDogadaja(""))
}
