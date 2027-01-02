package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/novilanac"
)

// usporedbaLanca je naredba -usporedba-lanca: ispiše promašaje i pojaseve stare
// prognoze i novog lanca na probi u zadnjih toliko dana, i koja izdanja novi lanac
// nije dao i zašto, pa završi. Radi i dok program radi.
func usporedbaLanca(z zastavice, sada time.Time, izlaz io.Writer) int {
	redci, err := redciUsporedbe(z, sada)
	if err == nil {
		_, err = fmt.Fprintln(izlaz, strings.Join(redci, "\n"))
	}
	if err != nil {
		log.Printf("Usporedba prognoza: %v", err)
		return 1
	}
	return 0
}

func redciUsporedbe(z zastavice, sada time.Time) ([]string, error) {
	if z.usporedbaLanca < 1 {
		return nil, fmt.Errorf("-usporedba-lanca %d: broj dana mora biti barem 1", z.usporedbaLanca)
	}
	cfg, _, _, err := odrediPostavke(&z)
	if err != nil {
		return nil, err
	}
	mapa := filepath.Dir(cfg.DB)
	baza, err := postojecaBaza(filepath.Join(mapa, novilanac.ImeBaze))
	if err != nil {
		return nil, err
	}
	if baza == nil {
		return nil, fmt.Errorf("novi lanac na ovom računalu još nije računat (u mapi %s nema %s)", mapa, novilanac.ImeBaze)
	}
	defer baza.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	prognoze, err := postojecaBaza(filepath.Join(mapa, "prognoze.db"))
	if err != nil {
		return nil, err
	}
	if prognoze != nil {
		defer prognoze.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	}
	danas := sada.In(models.Zagreb)
	p, err := novilanac.ProcitajPregled(context.Background(), baza, prognoze, danas.AddDate(0, 0, -z.usporedbaLanca).Format(time.DateOnly), danas.Format(time.DateOnly), true)
	if err != nil {
		return nil, err
	}
	return p.Tekst(), nil
}

// postojecaBaza otvara bazu samo za čitanje, a nil vraća kad je nema.
func postojecaBaza(put string) (*sql.DB, error) {
	if _, err := os.Stat(put); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return sql.Open("sqlite", db.SamoZaCitanje(put)+"&_pragma=busy_timeout(5000)")
}
