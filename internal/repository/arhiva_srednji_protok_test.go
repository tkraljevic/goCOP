package repository

import (
	"context"
	"database/sql"
	"testing"

	"gocop/internal/arhiva"
)

// danaSpoja su dnevni protoci izmišljene letve od do (uključivo) s jednom
// vrijednošću i izvorom
func danaSpoja(od, do, vrijednost, izvor string) string {
	return `WITH RECURSIVE d(dan) AS (SELECT date('` + od + `') UNION ALL SELECT date(dan, '+1 day') FROM d WHERE dan < '` + do + `')
		INSERT INTO spoj SELECT 'izmisljena', 'protok', 'dnevni', CAST(strftime('%s', dan) AS INTEGER), ` + vrijednost + `, '` + izvor + `', 'srednjak', 1 FROM d`
}

// Srednji protok uzima samo vlastita mjerenja: preračun sa susjedne letve i
// odsječak kvara ne ulaze, ni u godine ni u siječanj.
func TestSrednjiProtokIzArhive(t *testing.T) {
	r := slozArhivu(t, arhiva.PripremiPraznu,
		danaSpoja("2015-01-01", "2020-12-31", "200", "cop"),
		danaSpoja("2009-01-01", "2014-12-31", "9999", "preracun-susjedna"),
		danaSpoja("2021-01-01", "2021-01-31", "9999", "cop-kvar"),
	)
	ctx := context.Background()
	for range 2 { // drugi put iz zapamćenog
		s, err := r.SrednjiProtokZapamcen(ctx, "izmisljena")
		if err != nil {
			t.Fatal(err)
		}
		g, sij := s.Godisnji, s.Mjesecni[0]
		if g.Godina != 6 || g.Od != 2015 || g.Do != 2020 || g.Srednjak != 200 {
			t.Errorf("godišnji: %+v", g)
		}
		if sij.Godina != 6 || sij.Do != 2020 || sij.Srednjak != 200 {
			t.Errorf("siječanj: %+v", sij)
		}
	}
	if s, err := r.SrednjiProtokZapamcen(ctx, "nema"); err != nil || s.Dana != 0 {
		t.Errorf("letva bez protoka: %+v %v", s, err)
	}
	var nema *ArhivaRepository
	if s, err := nema.SrednjiProtokZapamcen(ctx, "izmisljena"); err != nil || s.Dana != 0 {
		t.Errorf("bez arhive: %+v %v", s, err)
	}
}

// Arhiva bez spojenog niza javlja grešku, a ne prazan srednji protok
func TestSrednjiProtokKvarArhive(t *testing.T) {
	r := slozArhivu(t, arhiva.PripremiPraznu)
	pis, err := sql.Open("sqlite", r.put)
	if err != nil {
		t.Fatal(err)
	}
	defer pis.Close()
	if _, err := pis.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SrednjiProtokZapamcen(context.Background(), "izmisljena"); err == nil {
		t.Error("bez tablice spoja nema greške")
	}
}
