package bp16

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
)

// redciUpita su retci upita, stupci spojeni s „ | ”
func redciUpita(t *testing.T, baza *sql.DB, upit string) []string {
	t.Helper()
	rows, err := baza.Query(upit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const (
	sveLokacije = `SELECT m.name || ' | ' || m.watercourse_code || ' | ' || COALESCE(s.code, '') FROM maintained_waters m
		LEFT JOIN structures s ON s.id = m.structure_id ORDER BY m.name`
	sveVode      = `SELECT code || ' | ' || official_name FROM watercourses ORDER BY code`
	upisiIMjesta = `SELECT e.text || ' | ' || m.name FROM journal_entries e JOIN maintained_waters m ON m.id = e.maintained_water_id ORDER BY e.text`
)

// Uvoz dnevnika koji stane kad je nova voda upisana, a lokacija nije,
// ponovljen završi isto kao uvoz bez prekida. Prije je vodu upisao još
// jednom, a kad je šifra već bila zauzeta, više se nije mogao dovršiti.
func TestPrekinutUvozDnevnikaNastaviIstomVodom(t *testing.T) {
	ctx := context.Background()
	predlozak, _ := bazaDnevnika(t)
	cijela := kopijaBaze(t, predlozak)
	if _, err := RunJournals(ctx, izvorRadova(), depsDnevnika(cijela)); err != nil {
		t.Fatal(err)
	}
	for _, naziv := range []string{"Potok Mali", "Kanal Probni", "Nasip Novi"} {
		baza := kopijaBaze(t, predlozak)
		deps := depsDnevnika(baza)
		if _, err := baza.Exec(`CREATE TRIGGER pun_disk BEFORE INSERT ON maintained_waters WHEN NEW.name = '` + naziv + `' BEGIN SELECT RAISE(ABORT, 'disk pun'); END`); err != nil {
			t.Fatal(err)
		}
		if _, err := RunJournals(ctx, izvorRadova(), deps); err == nil {
			t.Fatalf("%s: uvoz nije stao", naziv)
		}
		if _, err := baza.Exec(`DROP TRIGGER pun_disk`); err != nil {
			t.Fatal(err)
		}
		if _, err := RunJournals(ctx, izvorRadova(), deps); err != nil {
			t.Fatalf("%s: nastavak: %v", naziv, err)
		}
		for _, upit := range []string{sveLokacije, sveVode, upisiIMjesta} {
			if a, b := redciUpita(t, cijela, upit), redciUpita(t, baza, upit); !slices.Equal(a, b) {
				t.Errorf("%s: bez prekida\n%s\nposlije prekida\n%s", naziv, strings.Join(a, "\n"), strings.Join(b, "\n"))
			}
		}
	}
}

// izvorDvijuVoda je evidencija u kojoj se dvije vode razlikuju samo tekstom u
// zagradi, svaka sa svojim radovima
func izvorDvijuVoda(prva, druga string) probniIzvor {
	src := izvorRadova()
	src.zbirke["vode"] = raw(`{"id":1,"voda":"`+prva+`","vrsta":"kanal"}`, `{"id":2,"voda":"`+druga+`","vrsta":"kanal"}`)
	src.zbirke["a02_stavke"] = raw(`{"id_stavke":1,"voda":1}`, `{"id_stavke":2,"voda":2}`, `{"id_stavke":3,"voda":2}`)
	src.zbirke["a03_stavke"], src.zbirke["a03_evidencija_radova"] = nil, nil
	src.zbirke["a02_evidencija_radova"] = raw(
		`{"id":1,"datum":"2025-05-10","naziv_vode":1,"upis":"Košnja 1","user_created":"u-izv"}`,
		`{"id":2,"datum":"2025-05-10","naziv_vode":2,"upis":"Košnja 2","user_created":"u-izv"}`,
		`{"id":3,"datum":"2025-05-11","naziv_vode":3,"upis":"Košnja 3","user_created":"u-izv"}`)
	return src
}

// Vode koje se razlikuju samo tekstom u zagradi ostaju dvije lokacije, i kad
// goCOP već ima treću bez zagrade. Prije su radovi na drugoj upisani na prvu,
// a pregled to nije rekao. Jedna takva voda i dalje ide na postojeću
// lokaciju, ali se to ispiše.
func TestVodeRazliciteUZagradi(t *testing.T) {
	ctx := context.Background()
	for _, s := range []struct {
		ime, prva, druga string
		postoje          []string
		upisi, spojene   []string
		novih            int
	}{
		{"dvije nove", "Kanal Uzorak (Istok)", "Kanal Uzorak (Zapad)", nil,
			[]string{"Košnja 1 | Kanal Uzorak (Istok)", "Košnja 2 | Kanal Uzorak (Zapad)", "Košnja 3 | Kanal Uzorak (Zapad)"}, nil, 2},
		{"uz lokaciju bez zagrade", "Kanal Uzorak", "Kanal Uzorak (Zapad)", []string{"Kanal Uzorak"},
			[]string{"Košnja 1 | Kanal Uzorak", "Košnja 2 | Kanal Uzorak (Zapad)", "Košnja 3 | Kanal Uzorak (Zapad)"}, nil, 1},
		{"jedna sa zagradom", "Kanal Uzorak (Istok)", "Drugi kanal", []string{"Kanal Uzorak", "Drugi Kanal"},
			[]string{"Košnja 1 | Kanal Uzorak", "Košnja 2 | Drugi Kanal", "Košnja 3 | Drugi Kanal"},
			[]string{"Kanal Uzorak (Istok) → Kanal Uzorak", "Drugi kanal → Drugi Kanal"}, 0},
		{"druga zagrada", "Kanal Uzorak (Istok)", "Kanal Uzorak ( istok )", []string{"Kanal Uzorak (Sjever)"},
			[]string{"Košnja 1 | Kanal Uzorak (Istok)", "Košnja 2 | Kanal Uzorak (Istok)", "Košnja 3 | Kanal Uzorak (Istok)"},
			[]string{"Kanal Uzorak ( istok ) → Kanal Uzorak (Istok)"}, 1},
		{"dvije moguće", "Kanal Uzorak", "Drugi Kanal", []string{"Kanal Uzorak (Sjever)", "Kanal Uzorak (Jug)", "Drugi Kanal"},
			[]string{"Košnja 1 | Kanal Uzorak", "Košnja 2 | Drugi Kanal", "Košnja 3 | Drugi Kanal"}, nil, 1},
	} {
		baza, deps := bazaDnevnika(t)
		for _, naziv := range s.postoje {
			if err := deps.Maintenance.UpsertWater(ctx, &models.MaintainedWater{AreaID: 16, Program: models.ProgramA02, Name: naziv, Source: "ugovor"}); err != nil {
				t.Fatal(err)
			}
		}
		for _, suho := range []bool{true, false} {
			deps.DryRun = suho
			rep, err := RunJournals(ctx, izvorDvijuVoda(s.prva, s.druga), deps)
			if err != nil || len(rep.NewLocations) != s.novih || !slices.Equal(rep.Spojene, s.spojene) {
				t.Errorf("%s, suho %v: nove %q, spojene %q, %v", s.ime, suho, rep.NewLocations, rep.Spojene, err)
			}
			for _, r := range s.spojene {
				if !strings.Contains(rep.Ispis(), "Lokacija u goCOP-u ima drukčiji naziv: "+r+"\n") {
					t.Errorf("%s: ispis bez %q:\n%s", s.ime, r, rep.Ispis())
				}
			}
		}
		if got := redciUpita(t, baza, upisiIMjesta); !slices.Equal(got, s.upisi) {
			t.Errorf("%s: %q", s.ime, got)
		}
	}
}

// Zauzeta šifra dobije područje, a zauzeta i s njim još i broj.
func TestSlobodnaSifraVode(t *testing.T) {
	l := &lokacijeRadova{deps: JournalDeps{AreaID: 16}, sifre: map[string]bool{}}
	for _, zelim := range []string{"kanal-uzorak", "kanal-uzorak-bp16", "kanal-uzorak-bp16-2", "kanal-uzorak-bp16-3"} {
		if got := l.slobodnaSifra("Kanal Uzorak"); got != zelim {
			t.Errorf("šifra %s, a treba %s", got, zelim)
		}
		l.sifre[zelim] = true
	}
}
