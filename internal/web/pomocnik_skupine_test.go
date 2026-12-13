package web

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Skupine se slažu iz parova obala i prenesenih letava: par samo kad bar
// jedna strana ima tuđu prognozu, prenesena u skupinu prvog izvora koji u
// skupini jest, a bez njega u svoju; ostale letve s tuđom prognozom same.
func TestSlaziSkupine(t *testing.T) {
	ima := map[string]bool{"p-b": true, "p-x": true, "p-t": true, "p-s": true, "p-z": true}
	parovi := [][2]string{{"p-a", "p-b"}, {"p-c", "p-d"}}
	prenesene := map[string][]string{"p-x": {"p-q", "p-a"}, "p-z": {"p-nema"}, "p-b": {"p-a"}}
	got := slaziSkupine(ima, parovi, prenesene, []string{"p-b", "p-s", "p-t", "p-x", "p-z"})
	want := []skupinaKodova{{"p-a", "p-b", "p-x"}, {"p-s"}, {"p-t"}, {"p-z"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skupine %v, želim %v", got, want)
	}
}

// Skupine poslužitelja: Batina i Bezdan su par s druge obale, s razlikom
// nula na izmjerenim satima (izmišljenih +21 cm), Apatin s prenesenom
// prognozom ide uz Batinu, a Mohács s mađarskom prognozom sam. Šifre letava
// su prave, jer se popisi uzimaju iz paketa prognoze; brojevi su izmišljeni.
func TestSkupineZaPomocnika(t *testing.T) {
	ctx := context.Background()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	pdb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	sat := izdanoPomocnika.Unix() / 3600
	for _, x := range []struct{ izvor, letva string }{{prognoza.PodrijetloHidmet, "bezdan"},
		{prognoza.PodrijetloHidmet, "apatin"}, {prognoza.Podrijetlo, "mohacs"}, {prognoza.Podrijetlo, "nema-u-registru"}} {
		if _, err := pdb.Exec(`INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?, ?, ?, ?, 100, 0)`,
			x.izvor, x.letva, sat-2, sat+24); err != nil {
			t.Fatal(err)
		}
	}
	_ = pdb.Close() // otvara je čitač ispod
	s := posluziteljPomocnika(t, put)

	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cvor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // privremena baza testa
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	postaje := map[string]models.Station{}
	for _, kod := range []string{"batina", "bezdan", "apatin", "aljmas", "mohacs"} {
		st := models.Station{ID: uuid.New(), Code: kod, Name: "Letva " + kod, Watercourse: "Primjerica"}
		if err := stanice.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		postaje[kod] = st
	}
	for h := 1; h <= 30; h++ {
		kad := izdanoPomocnika.Add(-time.Duration(h) * time.Hour)
		for kod, cm := range map[string]int{"batina": 150 + h%3, "bezdan": 129 + h%3} {
			if err := ocitanja.Create(ctx, &models.Reading{StationID: postaje[kod].ID.String(), MeasuredAt: kad,
				LevelCm: &cm, Source: models.ReadingSourceImport}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// mjerenja poslije izdanja ne ulaze u razliku za to izdanje
	for h := 0; h < 40; h++ {
		kad := izdanoPomocnika.Add(time.Duration(h)*time.Hour + time.Minute)
		for kod, cm := range map[string]int{"batina": 150, "bezdan": 50} {
			if err := ocitanja.Create(ctx, &models.Reading{StationID: postaje[kod].ID.String(), MeasuredAt: kad,
				LevelCm: &cm, Source: models.ReadingSourceImport}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.prognozeH.stations = service.NewStationService(stanice, nil, nil)
	s.prognozeH.readings = service.NewReadingService(ocitanja, stanice, nil, nil, nil)

	skupine, err := s.PrognozePomocnika().Skupine(ctx, izdanoPomocnika)
	if err != nil || len(skupine) != 2 {
		t.Fatalf("skupine %+v, %v", skupine, err)
	}
	b := skupine[0].Letve
	if len(b) != 3 || b[0].Letva != "batina" || b[1].Letva != "bezdan" || b[2].Letva != "apatin" {
		t.Fatalf("Batina: %+v", b)
	}
	if b[1].DrugaObala != "batina" || b[1].ImeDruge != "Letva batina" || !b[1].NaDrugu.Ima || b[1].NaDrugu.Cm != 21 ||
		b[1].NaDrugu.Sati != 30 || b[1].NaDrugu.Rasap != 0 || !b[1].NaDrugu.Do.Equal(izdanoPomocnika.Add(-time.Hour)) ||
		b[0].NaDrugu.Cm != -21 || len(b[1].PrenesenoS) != 1 || b[1].PrenesenoS[0] != "Letva batina" {
		t.Errorf("par obala: %+v / %+v", b[0], b[1])
	}
	if b[2].DrugaObala != "" || len(b[2].PrenesenoS) != 2 || b[2].PrenesenoS[1] != "Letva aljmas" {
		t.Errorf("prenesena: %+v", b[2])
	}
	if m := skupine[1].Letve; len(m) != 1 || m[0].Letva != "mohacs" {
		t.Errorf("Mohács: %+v", m)
	}

	// bez očitanja razlike nema, pa ni preračuna
	s.prognozeH.readings = nil
	skupine, err = s.PrognozePomocnika().Skupine(ctx, izdanoPomocnika)
	if err != nil || skupine[0].Letve[1].NaDrugu.Ima || skupine[0].Letve[1].NaDrugu.Sati != 0 {
		t.Errorf("bez očitanja: %+v, %v", skupine, err)
	}
	// bez baze prognoza greška
	if _, err := (&Server{}).PrognozePomocnika().Skupine(ctx, izdanoPomocnika); err == nil {
		t.Error("skupine bez baze prognoza")
	}
}

// Sati koje sito izbaci kao kvar mjernog uređaja ne ulaze u razliku obala:
// Srednjoj uređaj 12 sati javlja 1400 cm umjesto 120, a Gornja miruje na
// 100. Bez sita ti sati ulaze u razliku i dižu rasap. Brojevi su izmišljeni.
func TestRazlikaObalaBezKvara(t *testing.T) {
	r := novaRijekaSKvarom(t)
	izdano := time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)
	r.satno("srednja", izdano.Add(-60*time.Hour), izdano.Add(-time.Hour), uKvaru(izdano.Add(-14*time.Hour), izdano.Add(-3*time.Hour)))
	r.satno("gornja", izdano.Add(-60*time.Hour), izdano.Add(-time.Hour), mirno(100))
	ctx := context.Background()

	bezSita := &PrognozeHandler{readings: r.h.readings}
	if d := bezSita.razlikaObala(ctx, r.postaje, "srednja", "gornja", izdano); !d.Ima || d.Sati != 60 || d.Rasap < 100 {
		t.Fatalf("bez sita %+v, želim kvar u razlici (proba ne pokazuje grešku)", d)
	}
	if d := r.h.razlikaObala(ctx, r.postaje, "srednja", "gornja", izdano); !d.Ima || d.Cm != 20 || d.Sati != 48 || d.Rasap != 0 {
		t.Errorf("sa sitom %+v, želim 20 cm na 48 sati bez kvara", d)
	}
}
