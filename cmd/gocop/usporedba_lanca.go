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
// prognoze i novog lanca na probi u zadnjih toliko dana i završi. Radi i dok
// program radi.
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
	cfg, _, _, err := odrediPostavke(&z)
	if err != nil {
		return nil, err
	}
	put := filepath.Join(filepath.Dir(cfg.DB), novilanac.ImeBaze)
	if _, err := os.Stat(put); errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("novi lanac na ovom računalu još nema nijedno izdanje (nema %s)", put)
	}
	baza, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		return nil, err
	}
	defer baza.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	danas := sada.In(models.Zagreb)
	p, err := novilanac.ProcitajPregled(context.Background(), baza, danas.AddDate(0, 0, -z.usporedbaLanca).Format(time.DateOnly), danas.Format(time.DateOnly), true)
	if err != nil {
		return nil, err
	}
	return p.Tekst(), nil
}
