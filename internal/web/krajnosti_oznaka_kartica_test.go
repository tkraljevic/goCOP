package web

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Srednjoj je mjerni uređaj 12 sati javljao 1400 cm umjesto 120, a vodočuvar
// je to vrijeme ručno označio kao kvar. Kartica Prognoze i stranica očitanja
// ne pitaju sito, ali označenu vrijednost ne smiju pokazati ni kao najviši ni
// kao najniži vodostaj. Očitanje dvadeset minuta prije prvog označenog sata
// pripada tom satu, a zadnji označeni sat još je pod oznakom. Ručno upisano
// očitanje pod oznakom ostaje mjerenje. Brojevi i osobe su izmišljeni.
func TestKarticaBezOznacenogKvara(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	od, do := kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, uKvaru(od, do))
	r.upisi("srednja", od.Add(-20*time.Minute), 1450, models.ReadingSourceImport)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, od, do, od, od); err != nil {
		t.Fatal(err)
	}
	rs := r.h.readings
	st := r.postaje["srednja"]
	id := st.ID.String()
	krajnosti := func() (najvisi, najnizi int) {
		t.Helper()
		k, err := rs.Krajnosti(ctx, id)
		if err != nil || len(k) != 2 || k[0].Kind != models.ExtremeMax {
			t.Fatalf("krajnosti: %+v, %v", k, err)
		}
		return k[0].LevelCm, k[1].LevelCm
	}
	najvisi := func() int {
		t.Helper()
		v, _ := krajnosti()
		return v
	}
	if v := najvisi(); v != 1450 {
		t.Fatalf("bez oznaka najviši %d, proba ne pokazuje kvar", v)
	}

	rs.SetOznakeKvara(repository.NewKvarUredjajaRepository(r.baza, nil).ZaLetvu)
	if v, n := krajnosti(); v != 120 || n != 120 {
		t.Errorf("uz oznaku najviši %d i najniži %d, želim 120", v, n)
	}
	popis := map[string]models.Station{st.Code: st}
	if got := r.h.opisiLetve(popis, []PregledLetve{{Letva: st.Code}}); len(got) != 1 || len(got[0].Pragovi) != 2 ||
		got[0].Pragovi[0].Oznaka != "MAX" || !strings.HasPrefix(got[0].Pragovi[0].Vrijednost, "+120 cm") || got[0].KrajnostiNeCitaju != "" {
		t.Errorf("kartica Prognoze: %+v", got)
	}
	rh := &ReadingsHandler{readingService: rs}
	if _, mx, neCitaju := rh.krajnostiOcitanja(ctx, &st); mx == nil || mx.Cm != 120 || neCitaju != "" {
		t.Errorf("stranica očitanja: %+v, %q", mx, neCitaju)
	}

	// Otvorena oznaka nema kraja.
	if _, err := r.baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = NULL WHERE id = 'o1'`); err != nil {
		t.Fatal(err)
	}
	if v := najvisi(); v != 120 {
		t.Errorf("uz otvorenu oznaku najviši %d", v)
	}

	r.upisi("srednja", kraj.Add(-5*time.Hour), 1500, models.ReadingSourceManual)
	if v := najvisi(); v != 1500 {
		t.Errorf("ručno upisano pod oznakom: najviši %d, želim 1500", v)
	}
}

// Kad se oznake kvara ili sama očitanja ne daju pročitati, kartica Prognoze,
// stranica očitanja i stranica letve ne ostaju prazne niti pokazuju samo dio
// povijesti, nego kažu da se najviši i najniži vodostaj sad ne daju
// pročitati. Greška se vraća, pa je rukovatelj može zapisati.
func TestKarticaKadSeKrajnostiNeDajuProcitati(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, mirno(120))
	rs := r.h.readings
	st := r.postaje["srednja"]
	popis := map[string]models.Station{st.Code: st}
	rh := &ReadingsHandler{readingService: rs}
	provjeri := func(sto string) {
		t.Helper()
		if k, err := rs.Krajnosti(ctx, st.ID.String()); k != nil || !errors.Is(err, service.ErrKrajnostiNeCitaju) {
			t.Errorf("%s: krajnosti %+v, greška %v", sto, k, err)
		}
		if got := r.h.opisiLetve(popis, []PregledLetve{{Letva: st.Code}}); len(got) != 1 || got[0].KrajMax != nil ||
			len(got[0].Pragovi) != 0 || got[0].KrajnostiNeCitaju != KrajnostiNeCitaju {
			t.Errorf("%s: kartica Prognoze %+v", sto, got)
		}
		if mn, mx, neCitaju := rh.krajnostiOcitanja(ctx, &st); mn != nil || mx != nil || neCitaju != KrajnostiNeCitaju {
			t.Errorf("%s: stranica očitanja %+v %+v, %q", sto, mn, mx, neCitaju)
		}
	}

	rs.SetOznakeKvara(func(context.Context, string) ([]models.KvarUredjaja, error) {
		return nil, errors.New("oznake se ne daju pročitati")
	})
	provjeri("oznake")

	rs.SetOznakeKvara(nil)
	if _, err := r.baza.Exec(`ALTER TABLE readings RENAME TO nema_readings`); err != nil {
		t.Fatal(err)
	}
	provjeri("očitanja")
	sh := &StationsHandler{readingService: rs}
	if k, izost := sh.krajnostiLetve(ctx, st, nil); k != nil || izost != KrajnostiNeCitaju {
		t.Errorf("stranica letve: %+v, %q", k, izost)
	}
}
