package repository

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Zapis kojem se dio u bazi ne da pročitati i dalje se vidi i kaže što
// nedostaje, a ne da se spremiti: prazno bi se upisalo preko starog sadržaja.
func TestNecitljivZapisSeNePrepisuje(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "necitljivo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	db.KoristiIzmisljenePodatke(t)
	if _, err := db.SeedInitialData(baza); err != nil {
		t.Fatal(err)
	}
	ctx, rec := t.Context(), ledger.New(baza, "cop-probni")
	letve, vode, dionice := NewStationRepository(baza, rec), NewWatercourseRepository(baza, rec), NewSectionRepository(baza, rec)
	akti, listovi, prijave := NewAktiRepository(baza, rec), NewVodocuvarRepository(baza, rec), NewPrijavaRepository(baza, rec)

	letva := &models.Station{ID: uuid.New(), Code: "probna-letva", Name: "Probna", Watercourse: "Izmišljenica"}
	voda := &models.Watercourse{Code: "potok-probni", OfficialName: "potok Probni", Name: "Probni"}
	dionica := &models.Section{Code: "E.3.9", AreaID: 3, Parts: []models.SectionPart{{Description: "probna poddionica"}}}
	akt := &models.Akt{Sektor: "E", AreaID: 3, Godina: 2026, Status: models.AktNacrt, Vrijedi: time.Now(), IzradenoAt: time.Now()}
	list := &models.VodocuvarskiList{UserID: uuid.NewString(), Ime: "Ivo Izmišljeni", Sektor: "E", AreaID: 3, Datum: time.Now()}
	prijava := &models.PrijavaSTerena{UserID: list.UserID, Ime: list.Ime, Sektor: "E", AreaID: 3, Naslov: "Proba", Datum: time.Now(), Status: models.PrijavaNacrt}

	for _, x := range []struct {
		tablica, kljuc string
		stupci         string // stupci složenog zapisa
		spremi         func() error
		id             func() string
		procitaj       func(id string) (models.Necitljivo, error)
		prvi           func() error // prvi upis, kad nije isti kao spremi
	}{
		{"stations", "id", "zero_datum_history ograde_niza extremes return_levels", func() error { return letve.UpdateStation(ctx, letva) },
			func() string { return letva.ID.String() },
			func(id string) (models.Necitljivo, error) {
				st, err := letve.GetStationByID(ctx, uuid.MustParse(id))
				return st.Necitljivo, err
			}, func() error { return letve.CreateStation(ctx, letva) }},
		{"stations", "id", "extremes", func() error {
			return vode.SetStationWatercourse(ctx, letva.ID.String(), voda.Code, voda.Name, "ručno")
		}, func() string { return letva.ID.String() }, nil, func() error { return vode.CreateWatercourse(ctx, voda) }},
		{"watercourses", "code", "extra_station_ids", func() error { return vode.UpdateWatercourse(ctx, voda) },
			func() string { return voda.Code },
			func(id string) (models.Necitljivo, error) {
				w, err := vode.GetWatercourse(ctx, id)
				return w.Necitljivo, err
			}, nil},
		{"sections", "code", "parts", func() error { return dionice.SaveSection(ctx, dionica) },
			func() string { return dionica.Code },
			func(id string) (models.Necitljivo, error) {
				sve, err := dionice.ListSections("E", 3, "")
				for _, s := range sve {
					if s.Code == id {
						return s.Necitljivo, err
					}
				}
				return nil, err
			}, nil},
		{"akti", "id", "rucno storno dionice primatelji potvrde upozorenja_primatelja zamjene_skena", func() error { return akti.SaveAkt(ctx, akt) },
			func() string { return akt.ID },
			func(id string) (models.Necitljivo, error) { a, err := akti.GetAkt(ctx, id); return a.Necitljivo, err }, nil},
		{"akti", "id", "dionice", func() error { return akti.SaveNacrt(ctx, akt) }, func() string { return akt.ID }, nil, nil},
		{"akti", "id", "dionice", func() error { return akti.OvjeriAkt(ctx, akt, nil) }, func() string { return akt.ID }, nil, func() error { return nil }},
		{"vodocuvarski_listovi", "id", "parafe zadaci upisi prijave prilozi", func() error { return listovi.Save(ctx, list) },
			func() string { return list.ID },
			func(id string) (models.Necitljivo, error) { l, err := listovi.Get(ctx, id); return l.Necitljivo, err }, nil},
		{"prijave", "id", "podaci", func() error { return prijave.Save(ctx, prijava) },
			func() string { return prijava.ID },
			func(id string) (models.Necitljivo, error) { p, err := prijave.Get(ctx, id); return p.Necitljivo, err }, nil},
	} {
		prvi := x.prvi
		if prvi == nil {
			prvi = x.spremi
		}
		if err := prvi(); err != nil {
			t.Fatalf("%s: prvi upis: %v", x.tablica, err)
		}
		for _, stupac := range strings.Fields(x.stupci) {
			const osteceno = `[{"vrijedno":"ost`
			var prije string
			mjesto := ` FROM ` + x.tablica + ` WHERE ` + x.kljuc + ` = ?`
			if err := baza.QueryRow(`SELECT `+stupac+mjesto, x.id()).Scan(&prije); err != nil {
				t.Fatalf("%s.%s: %v", x.tablica, stupac, err)
			}
			upisi := func(v string) {
				if _, err := baza.Exec(`UPDATE `+x.tablica+` SET `+stupac+` = ? WHERE `+x.kljuc+` = ?`, v, x.id()); err != nil {
					t.Fatal(err)
				}
			}
			upisi(osteceno)
			if x.procitaj != nil {
				if n, err := x.procitaj(x.id()); err != nil || len(n) != 1 {
					t.Errorf("%s.%s: nečitljivo %q, greška %v", x.tablica, stupac, n, err)
				}
			}
			if err := x.spremi(); err == nil || !strings.Contains(err.Error(), "ne da se pročitati") {
				t.Errorf("%s.%s: spremanje preko oštećenog zapisa: %v", x.tablica, stupac, err)
			}
			var poslije string
			if err := baza.QueryRow(`SELECT `+stupac+mjesto, x.id()).Scan(&poslije); err != nil || poslije != osteceno {
				t.Errorf("%s.%s: stari sadržaj je prepisan: %q %v", x.tablica, stupac, poslije, err)
			}
			upisi(prije)
		}
		if err := x.spremi(); err != nil {
			t.Errorf("%s: ispravan zapis se ne sprema: %v", x.tablica, err)
		}
	}
}
