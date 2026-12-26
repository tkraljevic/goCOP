package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// krajnostiLetve su najviši i najniži vodostaj letve id; provjera pada kad
// ih nema.
func krajnostiLetve(t *testing.T, rs *ReadingService, id string) (najvisi, najnizi int) {
	t.Helper()
	k, err := rs.Krajnosti(context.Background(), id)
	if err != nil || len(k) != 2 || k[0].Kind != models.ExtremeMax || k[1].Kind != models.ExtremeMin {
		t.Fatalf("krajnosti: %+v, %v", k, err)
	}
	return k[0].LevelCm, k[1].LevelCm
}

// Primjerovu je mjerni uređaj 60 sati javljao 1400 cm, a operater je to
// označio kao kvar. Označeni sati nisu ni najviši ni najniži vodostaj, i kad
// ih je više nego što se odjednom pročita (KandidataKrajnosti). Očitanje
// dvadeset minuta prije oznake pripada njezinu prvom satu, a pola sata poslije
// zadnjeg više ne. Ručno očitanje pod oznakom ostaje mjerenje. Brojevi su
// izmišljeni.
func TestKrajnostiBezOznacenihSati(t *testing.T) {
	o := novaOkolinaCitanja(t)
	id := o.primjerovo.ID.String()
	od := time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)
	do := od.Add(59 * time.Hour)
	uredjaj := func(kad time.Time, cm int) {
		t.Helper()
		o.upisi(t, models.Reading{StationID: id, MeasuredAt: kad, LevelCm: cmP(cm), Source: models.ReadingSourceImport})
	}
	for h := range 60 {
		uredjaj(od.Add(time.Duration(h)*time.Hour), 1400)
	}
	uredjaj(od.Add(-20*time.Minute), 1390)
	uredjaj(do.Add(30*time.Minute), 130)
	uredjaj(do.Add(2*time.Hour), 110)

	if v, _ := krajnostiLetve(t, o.rs, id); v != 1400 {
		t.Fatalf("bez oznaka najviši %d; proba ne pokazuje kvar", v)
	}
	citanja := 0
	oznaka := models.KvarUredjaja{Letva: "primjerovo", Od: od, Do: &do}
	o.rs.SetOznakeKvara(func(_ context.Context, letva string) ([]models.KvarUredjaja, error) {
		if citanja++; letva != "primjerovo" {
			t.Errorf("oznake letve %q", letva)
		}
		return []models.KvarUredjaja{oznaka}, nil
	})
	if v, n := krajnostiLetve(t, o.rs, id); v != 130 || n != 110 {
		t.Errorf("uz oznaku najviši %d i najniži %d, želim 130 i 110", v, n)
	}
	if citanja != 1 {
		t.Errorf("oznake se čitaju %d puta za jedan prikaz, želim jednom", citanja)
	}

	o.upisi(t, models.Reading{StationID: id, MeasuredAt: od.Add(3*time.Hour + 10*time.Minute), LevelCm: cmP(420)})
	if v, _ := krajnostiLetve(t, o.rs, id); v != 420 {
		t.Errorf("ručno očitanje pod oznakom: najviši %d, želim 420", v)
	}

	oznaka.Do = nil // uređaj je još u kvaru, pa je i sve poslije pod oznakom
	if v, n := krajnostiLetve(t, o.rs, id); v != 420 || n != 420 {
		t.Errorf("oznaka bez kraja: najviši %d i najniži %d, želim samo ručnih 420", v, n)
	}
}

// Kad se oznake ili očitanja ne daju pročitati, krajnosti nema, a greška kaže
// i zašto. Letva bez šifre nema oznaka, pa joj je svako očitanje mjerenje.
// Servis koji nije postavljen oznake ne prima, ali se ne ruši.
func TestKrajnostiKadSeOznakeNeDajuProcitati(t *testing.T) {
	o := novaOkolinaCitanja(t)
	id := o.primjerovo.ID.String()
	o.upisi(t, models.Reading{StationID: id, MeasuredAt: time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC), LevelCm: cmP(120), Source: models.ReadingSourceImport})
	zakljucano := errors.New("baza je zaključana")
	oznake := func(context.Context, string) ([]models.KvarUredjaja, error) { return nil, zakljucano }
	o.rs.SetOznakeKvara(oznake)
	if k, err := o.rs.Krajnosti(context.Background(), id); k != nil || !errors.Is(err, ErrKrajnostiNeCitaju) || !errors.Is(err, zakljucano) {
		t.Errorf("krajnosti %+v, %v", k, err)
	}

	if _, err := o.baza.Exec(`UPDATE stations SET code = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if v, n := krajnostiLetve(t, o.rs, id); v != 120 || n != 120 {
		t.Errorf("letva bez šifre: najviši %d, najniži %d", v, n)
	}

	// ni sama očitanja se ne daju pročitati: ni stranica letve nema krajnosti
	if _, err := o.baza.Exec(`ALTER TABLE readings RENAME TO nema_readings`); err != nil {
		t.Fatal(err)
	}
	if k, err := o.rs.Krajnosti(context.Background(), id); k != nil || !errors.Is(err, ErrKrajnostiNeCitaju) {
		t.Errorf("bez očitanja: %+v, %v", k, err)
	}
	if k, kvar, cekaju, najmanje, err := o.rs.KrajnostiBezKvara(context.Background(), id); k != nil || kvar != 0 || cekaju != 0 || najmanje || !errors.Is(err, ErrKrajnostiNeCitaju) {
		t.Errorf("bez očitanja uz sito: %+v, %d, %d, %v, %v", k, kvar, cekaju, najmanje, err)
	}

	var prazan *ReadingService
	prazan.SetOznakeKvara(oznake)
	if k, err := prazan.Krajnosti(context.Background(), id); k != nil || err != nil {
		t.Errorf("servis koji nije postavljen: %+v, %v", k, err)
	}
}

// Oznaka se zatvara i usred sata, klikom „Uređaj opet radi”. Krivo očitanje
// prije klika tada nije najviši vodostaj, ni kad je bliže idućem punom satu, a
// prvo očitanje poslije klika jest mjerenje. Isto vrijedi u prognozi.
func TestKrajnostiUzOznakuZatvorenuUsredSata(t *testing.T) {
	od := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		ime          string
		kraj, uredaj time.Duration
		najvisi      int
	}{
		{"krivo prije zatvaranja", 2*time.Hour + 45*time.Minute, 2*time.Hour + 40*time.Minute, 200},
		{"dobro poslije zatvaranja", 2*time.Hour + 15*time.Minute, 2*time.Hour + 20*time.Minute, 950},
		{"zatvoreno na puni sat", 2 * time.Hour, 2*time.Hour + 20*time.Minute, 200},
	} {
		t.Run(s.ime, func(t *testing.T) {
			o := novaOkolinaCitanja(t)
			id, do := o.primjerovo.ID.String(), od.Add(s.kraj)
			for kad, cm := range map[time.Time]int{od.Add(-2 * time.Hour): 150, od.Add(-time.Hour): 200, od.Add(s.uredaj): 950} {
				o.upisi(t, models.Reading{StationID: id, MeasuredAt: kad, LevelCm: cmP(cm), Source: models.ReadingSourceImport})
			}
			o.rs.SetOznakeKvara(func(context.Context, string) ([]models.KvarUredjaja, error) {
				return []models.KvarUredjaja{{Letva: "primjerovo", Od: od, Do: &do}}, nil
			})
			if v, n := krajnostiLetve(t, o.rs, id); v != s.najvisi || n != 150 {
				t.Errorf("najviši %d i najniži %d, želim %d i 150", v, n, s.najvisi)
			}
		})
	}
}
