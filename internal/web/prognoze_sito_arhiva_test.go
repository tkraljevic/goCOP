package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/repository"
)

// Izdanje je starije od granice zaborava: očitanja oko njega drži samo
// arhiva. U njima se Srednja 5. 3. dizala do 300 cm pod ručnom oznakom
// kvara. Sito je gledalo samo bazu, pa očitanja iz arhive nije ni vidjelo, a
// označena vrijednost prošla je kao mjerenje („sada”, srednjak dana, jutro
// profila). Sad sito tada prosijava očitanja iz baze i arhive. Brojevi i
// osobe su izmišljeni.
func TestMjerenjaIzArhiveKrozSito(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	st := r.postaje["srednja"]
	od, do := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC)
	oznaka := time.Date(2026, 3, 5, 6, 0, 0, 0, time.UTC)
	arh := arhivaSrednje(t, od, do, func(kad time.Time) int {
		if !kad.Before(oznaka) && kad.Before(oznaka.Add(9*time.Hour)) {
			return 120 + 20*(int(kad.Sub(oznaka)/time.Hour)+1)
		}
		return 120
	})
	r.satno("gornja", od, do, mirno(60))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: st.ID.String(),
		Origin: "hv-javno", Od: od, Do: do}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, oznaka.Add(10*time.Hour), oznaka, oznaka); err != nil {
		t.Fatal(err)
	}
	izdano := oznaka.Add(8 * time.Hour)
	rs, err := r.h.mjerenja(ctx, st, izdano.Add(-12*time.Hour), izdano)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) == 0 {
		t.Fatal("bez mjerenja iz arhive")
	}
	for _, rd := range rs {
		if *rd.LevelCm != 120 {
			t.Errorf("označeno %s: %d cm prošlo kao mjerenje", rd.MeasuredAt.Format(time.DateTime), *rd.LevelCm)
		}
	}
}

// Sito stranice koje ne zna prosijati zadana očitanja (samo Prosij) ostaje
// pri odgovoru iz baze i kad dio očitanja drži arhiva: kvar Srednje iz
// baze ne prolazi kao mjerenje. Brojevi su izmišljeni.
func TestMjerenjaUzArhivuSitoBezProsijavanjaOcitanja(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	st := r.postaje["srednja"]
	od, granica := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC)
	arh := arhivaSrednje(t, od, granica.Add(-time.Hour), mirno(120))
	r.satno("srednja", granica, granica.Add(40*time.Hour), uKvaru(granica.Add(10*time.Hour), granica.Add(21*time.Hour)))
	r.satno("gornja", od, granica.Add(40*time.Hour), mirno(60))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: st.ID.String(),
		Origin: "hv-javno", Od: od, Do: granica}); err != nil {
		t.Fatal(err)
	}
	b := &brojiSito{s: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	rs, err := r.h.mjerenja(ctx, st, granica.Add(-6*time.Hour), granica.Add(36*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) < 20 {
		t.Fatalf("mjerenja %d", len(rs))
	}
	for _, rd := range rs {
		if *rd.LevelCm != 120 {
			t.Errorf("kvar %s: %d cm prošao kao mjerenje", rd.MeasuredAt.Format(time.DateTime), *rd.LevelCm)
		}
	}
}
