package db

import (
	"fmt"
	"testing"

	"gocop/internal/models"
)

// Poddionici kojoj je promijenjena voda zatečeni redak bez veze ostaje bez
// veze; poddionica se prepoznaje po oznaci, obali i kilometrima. Vode,
// letve i oznake su izmišljene.
func TestLinkNewGaugesPromjenaVode(t *testing.T) {
	database, _ := bazaKazala(t)
	for _, q := range []string{
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES
			('voda-bistra', 'rijeka Bistra', 'Bistra', 'rijeka'), ('voda-crna', 'potok Crni', 'Crni', 'potok')`,
		`INSERT INTO stations (id, code, name, stationing, watercourse_code, created_at, updated_at) VALUES
			('st-a', 'sa', 'Gornja Magla', 'km 1,0', 'voda-bistra', '2026-01-01', '2026-01-01'),
			('st-b', 'sb', 'Donji Ključ', 'km 2,0', 'voda-bistra', '2026-01-01', '2026-01-01'),
			('st-c', 'sc', 'Srednji Brod', 'km 3,0', 'voda-bistra', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := linkerKazala(t, database)
	km := func(v float64) *float64 { return &v }
	dio := func(voda, opis string, od float64, imena []string, letve ...string) models.SectionPart {
		p := models.SectionPart{WatercourseCode: voda, Bank: "lijeva", Extent: opis, KmFrom: km(od), StationIDs: letve}
		for _, ime := range imena {
			p.Gauges = append(p.Gauges, models.GaugeItem{StationName: ime})
		}
		return p
	}
	gm, dk := []string{"Gornja Magla"}, []string{"Donji Ključ"}
	for _, p := range []struct {
		ime        string
		prije, sad []models.SectionPart
		zelim      string
	}{
		{"promjena vode uz maknutu letvu",
			[]models.SectionPart{dio("voda-crna", "nulti", 0, gm), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			[]models.SectionPart{dio("voda-bistra", "nulti", 0, gm), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			"[[] [st-b]]"},
		{"promjena vode uz vezanu letvu",
			[]models.SectionPart{dio("voda-crna", "nulti", 0, gm, "st-a"), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			[]models.SectionPart{dio("voda-bistra", "nulti", 0, gm, "st-a"), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			"[[st-a] [st-b]]"},
		{"promjena vode i novi redak u istom spremanju",
			[]models.SectionPart{dio("voda-crna", "nulti", 0, gm), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			[]models.SectionPart{dio("voda-bistra", "nulti", 0, []string{"Gornja Magla", "Srednji Brod"}), dio("voda-bistra", "prvi", 1, dk, "st-b")},
			"[[st-c] [st-b]]"},
		{"dvije poddionice iste obale, maknuta promijeni vodu",
			[]models.SectionPart{dio("voda-crna", "gornji", 0, gm), dio("voda-crna", "donji", 5, gm, "st-a")},
			[]models.SectionPart{dio("voda-bistra", "gornji", 0, gm), dio("voda-crna", "donji", 5, gm, "st-a")},
			"[[] [st-a]]"},
		{"dvije poddionice iste obale, vezana promijeni vodu",
			[]models.SectionPart{dio("voda-crna", "gornji", 0, gm), dio("voda-crna", "donji", 5, gm, "st-a")},
			[]models.SectionPart{dio("voda-crna", "gornji", 0, gm), dio("voda-bistra", "donji", 5, gm, "st-a")},
			"[[] [st-a]]"},
		{"nova poddionica na drugoj vodi s nazivom letve veže se",
			[]models.SectionPart{dio("voda-crna", "nulti", 0, gm)},
			[]models.SectionPart{dio("voda-crna", "nulti", 0, gm), dio("voda-bistra", "novi", 9, gm)},
			"[[] [st-a]]"},
	} {
		sec := dionicaPodrucja61(p.sad...)
		l.LinkNewGauges(sec, dionicaPodrucja61(p.prije...))
		var veze [][]string
		for _, d := range sec.Parts {
			veze = append(veze, d.StationIDs)
		}
		if got := fmt.Sprint(veze); got != p.zelim {
			t.Errorf("%s: %s, želim %s", p.ime, got, p.zelim)
		}
	}
}
