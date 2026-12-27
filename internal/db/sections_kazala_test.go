package db

import (
	"context"
	"slices"
	"testing"

	"gocop/internal/models"
)

// Pokretanje programa na napunjenoj bazi vraća u kazalo letvu koju dionica
// navodi, a letvu koje na dionici nema ne veže po nazivu iz Plana. Dionici
// koja se ne da pročitati kazalo ostaje.
func TestPokretanjeObnavljaKazalaDionicaBezNovihVeza(t *testing.T) {
	database, _ := bazaKazala(t)
	ctx := context.Background()
	sec := dionicaKazala([]string{"letva-ziva"}, []string{"objekt-zivi"})
	if err := upisiDionicu(database, sec); err != nil {
		t.Fatal(err)
	}
	// u Planu stoji letva, a s dionice je maknuta
	bezLetve := dionicaKazala(nil, nil)
	bezLetve.Code = "P.61.2"
	bezLetve.Parts[0].Gauges = []models.GaugeItem{{StationName: "Probna letva"}}
	if err := upisiDionicu(database, bezLetve); err != nil {
		t.Fatal(err)
	}
	ostecena := dionicaKazala([]string{"letva-ziva"}, nil)
	ostecena.Code = "P.61.3"
	if err := upisiDionicu(database, ostecena); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM section_stations WHERE section_code = 'P.61.1'`,
		`DELETE FROM section_structures WHERE section_code = 'P.61.1'`,
		`UPDATE sections SET parts = '[{"station_ids":' WHERE code = 'P.61.3'`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	if err := uskladiDionice(ctx, database, false); err != nil {
		t.Fatal(err)
	}
	if got := kazalo(t, database, `SELECT section_code || ' ' || station_id FROM section_stations`); !slices.Equal(got, []string{"P.61.1 letva-ziva", "P.61.3 letva-ziva"}) {
		t.Errorf("kazalo letvi: %v", got)
	}
	if got := kazalo(t, database, `SELECT structure_id FROM section_structures`); !slices.Equal(got, []string{"objekt-zivi"}) {
		t.Errorf("kazalo objekata: %v", got)
	}

	// pri prvom punjenju redak iz Plana veže svoju letvu
	if err := uskladiDionice(ctx, database, true); err != nil {
		t.Fatal(err)
	}
	if got := kazalo(t, database, `SELECT station_id FROM section_stations WHERE section_code = 'P.61.2'`); !slices.Equal(got, []string{"letva-ziva"}) {
		t.Errorf("prvo punjenje nije vezalo letvu: %v", got)
	}
}

// Greška baze pri obnovi kazala zaustavlja pokretanje i ništa ne mijenja.
func TestObnovaKazalaDionicaJavljaGresku(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ ime, kvar string }{
		{"dionice se ne daju pročitati", `ALTER TABLE sections RENAME COLUMN parts TO dijelovi`},
		{"dužina nije broj", `UPDATE sections SET length_km = 'dva'`},
		{"kazala nema", `DROP TABLE section_territories`},
	} {
		t.Run(c.ime, func(t *testing.T) {
			database, _ := bazaKazala(t)
			if err := upisiDionicu(database, dionicaKazala([]string{"letva-ziva"}, nil)); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(c.kvar); err != nil {
				t.Fatal(err)
			}
			if err := obnoviKazalaDionica(ctx, database); err == nil {
				t.Error("obnova kazala nije javila grešku")
			}
			if got := kazalo(t, database, `SELECT station_id FROM section_stations`); !slices.Equal(got, []string{"letva-ziva"}) {
				t.Errorf("kazalo poslije greške: %v", got)
			}
		})
	}
	database, _ := bazaKazala(t)
	database.Close()
	if err := obnoviKazalaDionica(ctx, database); err == nil {
		t.Error("zatvorena baza: obnova nije javila grešku")
	}
}
